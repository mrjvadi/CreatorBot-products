package inbox

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Config wires the service. Secret is required (fail-closed: New refuses a
// short secret rather than running with guessable hashes/signatures).
// SnapshotKey, when set (32 bytes), enables encrypted report snapshots;
// without it reports are still filed, just without message context.
type Config struct {
	Store       Store
	Publisher   Publisher // nil = events dropped (host should wire NATS)
	Upgrader    Upgrader  // nil = no upgrade CTA; host wires kit/payments
	Secret      []byte    // >= 32 bytes, from the platform secret store
	SnapshotKey []byte    // optional, exactly 32 bytes for AES-256-GCM
	Now         func() time.Time

	// AbuseThreshold: distinct reports against one sender inside one
	// instance that trigger anon.abuse.threshold_crossed. Default 3.
	AbuseThreshold int
	// ReportSnapshotTTL: how long an encrypted snapshot may live. Default 30d.
	ReportSnapshotTTL time.Duration
	// MetadataTTL: threads/blocks older than this are purged. Default 90d.
	MetadataTTL time.Duration
}

// Service is the anonymous-inbox core. Safe for concurrent use; all state
// lives behind Store, keyed by instance.
type Service struct {
	store     Store
	pub       Publisher
	upgrader  Upgrader
	secret    []byte
	snapKey   []byte
	now       func() time.Time
	limiter   *limiter
	threshold int
	snapTTL   time.Duration
	metaTTL   time.Duration
}

func New(cfg Config) (*Service, error) {
	if cfg.Store == nil {
		return nil, fmt.Errorf("%w: store", ErrNotConfigured)
	}
	if len(cfg.Secret) < 32 {
		return nil, fmt.Errorf("%w: secret must be at least 32 bytes", ErrNotConfigured)
	}
	if cfg.SnapshotKey != nil && len(cfg.SnapshotKey) != 32 {
		return nil, fmt.Errorf("%w: snapshot key must be 32 bytes", ErrNotConfigured)
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	s := &Service{
		store: cfg.Store, pub: cfg.Publisher, upgrader: cfg.Upgrader,
		secret: cfg.Secret, snapKey: cfg.SnapshotKey, now: now,
		// 5 messages burst, then one per 30s, per sender per instance.
		limiter:   newLimiter(1.0/30.0, 5, 100000, now),
		threshold: cfg.AbuseThreshold,
		snapTTL:   cfg.ReportSnapshotTTL,
		metaTTL:   cfg.MetadataTTL,
	}
	if s.threshold <= 0 {
		s.threshold = 3
	}
	if s.snapTTL <= 0 {
		s.snapTTL = 30 * 24 * time.Hour
	}
	if s.metaTTL <= 0 {
		s.metaTTL = 90 * 24 * time.Hour
	}
	return s, nil
}

// --- identity hashing -------------------------------------------------------

// senderHash is the only sender key ever stored or compared: HMAC with a
// per-instance salt derived from the service secret. The same person in two
// instances has unrelated hashes, so customers' data cannot be joined.
func (s *Service) senderHash(inst InstanceID, senderID int64) string {
	saltMac := hmac.New(sha256.New, s.secret)
	saltMac.Write([]byte("anon-inbox-salt|" + string(inst)))
	mac := hmac.New(sha256.New, saltMac.Sum(nil))
	mac.Write([]byte(strconv.FormatInt(senderID, 10)))
	return hex.EncodeToString(mac.Sum(nil))
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

const codeAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789" // no look-alikes

func randomCode(n int) string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	out := make([]byte, n)
	for i := range out {
		out[i] = codeAlphabet[int(b[i])%len(codeAlphabet)]
	}
	return string(out)
}

func (s *Service) publish(ctx context.Context, subject string, inst InstanceID, code, category string) {
	if s.pub == nil {
		return
	}
	// Best-effort by design (see Publisher). No text, no identity, ever.
	_ = s.pub.Publish(ctx, subject, Event{
		EventID: newEventID(), InstanceID: inst, Code: code,
		Category: category, At: s.now(),
	})
}

// --- settings & link --------------------------------------------------------

func (s *Service) settings(inst InstanceID) (*Settings, error) {
	return s.store.GetSettings(inst)
}

// Configure creates or updates an instance's inbox. Only the recorded owner
// may change an existing inbox; the first call claims ownership (the host
// product passes the authenticated owner id from its own session).
func (s *Service) Configure(inst InstanceID, ownerID int64, mutate func(*Settings)) (*Settings, error) {
	cur, err := s.store.GetSettings(inst)
	if err == ErrNotFound {
		cur = &Settings{
			InstanceID: inst, OwnerID: ownerID, Enabled: true,
			Plan: PlanFree, AllowFollowUp: true,
			MonthlyQuota: DefaultFreeQuota, PeriodStart: s.now(),
		}
	} else if err != nil {
		return nil, err
	} else if cur.OwnerID != ownerID {
		return nil, ErrForbidden
	}
	if mutate != nil {
		mutate(cur)
	}
	cur.InstanceID = inst
	cur.OwnerID = ownerID
	if err := s.store.PutSettings(cur); err != nil {
		return nil, err
	}
	return cur, nil
}

// OwnerSettings returns settings to the verified owner (panel/bot settings).
func (s *Service) OwnerSettings(inst InstanceID, ownerID int64) (*Settings, error) {
	st, err := s.settings(inst)
	if err != nil {
		return nil, err
	}
	if st.OwnerID != ownerID {
		return nil, ErrForbidden
	}
	return st, nil
}

// RotateLink mints a fresh personal link token and invalidates the old one.
// The token is returned once; only its hash is stored. ttl<=0 means 90 days.
// Deep link form: t.me/<Bot>?start=ask_<token>
func (s *Service) RotateLink(inst InstanceID, ownerID int64, ttl time.Duration) (token string, expires time.Time, err error) {
	st, err := s.OwnerSettings(inst, ownerID)
	if err != nil {
		return "", time.Time{}, err
	}
	var b [18]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", time.Time{}, err
	}
	token = base64.RawURLEncoding.EncodeToString(b[:])
	if ttl <= 0 {
		ttl = 90 * 24 * time.Hour
	}
	st.LinkHash = hashToken(token)
	st.LinkExpiresAt = s.now().Add(ttl)
	if err := s.store.PutSettings(st); err != nil {
		return "", time.Time{}, err
	}
	return token, st.LinkExpiresAt, nil
}

// StartPayload is the /start parameter for a link token.
func StartPayload(token string) string { return "ask_" + token }

// ParseStartPayload extracts the token from a /start parameter, if any.
func ParseStartPayload(payload string) (string, bool) {
	if strings.HasPrefix(payload, "ask_") && len(payload) > 4 {
		return strings.TrimPrefix(payload, "ask_"), true
	}
	return "", false
}

// resolveLink validates a presented token fail-closed: unknown, expired,
// disabled inbox and blocked sender are indistinguishable (ErrUnavailable).
func (s *Service) resolveLink(inst InstanceID, token string, senderID int64) (*Settings, error) {
	st, err := s.settings(inst)
	if err != nil {
		return nil, ErrUnavailable
	}
	if !st.Enabled || st.LinkHash == "" ||
		!hmac.Equal([]byte(st.LinkHash), []byte(hashToken(token))) ||
		(!st.LinkExpiresAt.IsZero() && s.now().After(st.LinkExpiresAt)) {
		return nil, ErrUnavailable
	}
	if blocked, _ := s.isBlocked(inst, RoleOwner, s.senderHash(inst, senderID)); blocked {
		return nil, ErrUnavailable
	}
	return st, nil
}

// Welcome is what a sender sees on opening the link.
type Welcome struct {
	Text      string
	Rules     string
	AdsLine   string // non-empty only on the free plan (outside conversation)
	AutoReply string
}

func (s *Service) OpenInbox(inst InstanceID, token string, senderID int64, lang string) (*Welcome, error) {
	st, err := s.resolveLink(inst, token, senderID)
	if err != nil {
		return nil, err
	}
	lang = NormalizeLang(lang)
	w := &Welcome{Text: T(lang, "inbox.welcome"), Rules: T(lang, "inbox.rules")}
	if st.Welcome[lang] != "" {
		w.Text = st.Welcome[lang]
	}
	if st.AutoReply[lang] != "" {
		w.AutoReply = st.AutoReply[lang]
	}
	if st.AdsEnabled() {
		w.AdsLine = T(lang, "inbox.ads_line")
	}
	return w, nil
}

// --- quota ------------------------------------------------------------------

func (s *Service) rollPeriod(st *Settings) {
	now := s.now()
	if st.PeriodStart.IsZero() || now.After(st.PeriodStart.AddDate(0, 1, 0)) {
		st.PeriodStart = now
		st.UsedThisPeriod = 0
	}
}

// --- messaging --------------------------------------------------------------

// SubmitResult tells the host what to deliver and what to confirm.
type SubmitResult struct {
	Delivery  Delivery // fresh message for the owner (new message, §1ب)
	Code      string
	AutoReply string // optional immediate reply for the sender
	AdsLine   string // free plan only, on the send receipt
}

// Submit accepts a sender's first message through the personal link and
// opens a thread. Text-only, filtered, rate-limited, quota-checked.
func (s *Service) Submit(ctx context.Context, inst InstanceID, token string, senderID int64, text, lang string) (*SubmitResult, error) {
	st, err := s.resolveLink(inst, token, senderID)
	if err != nil {
		return nil, err
	}
	clean, err := ValidateMessage(text, st.BlockedWords)
	if err != nil {
		return nil, err
	}
	hash := s.senderHash(inst, senderID)
	if err := s.checkRate(inst, hash, clean); err != nil {
		return nil, err
	}
	s.rollPeriod(st)
	if st.MonthlyQuota > 0 && st.UsedThisPeriod >= st.MonthlyQuota {
		return nil, ErrQuota // fail-closed; owner upgrades via host subscription
	}
	// Unique random code inside the instance.
	var thread *Thread
	for tries := 0; tries < 8; tries++ {
		code := randomCode(6)
		if _, err := s.store.GetThread(inst, code); err == ErrNotFound {
			thread = &Thread{
				InstanceID: inst, Code: code, State: ThreadOpen,
				CreatedAt: s.now(), LastAt: s.now(), SenderMsgs: 1,
				senderHash: hash, senderChatID: senderID,
				ring: []ringMsg{{From: RoleSender, Text: clean, At: s.now()}},
			}
			break
		}
	}
	if thread == nil {
		return nil, ErrUnavailable
	}
	if err := s.store.PutThread(thread); err != nil {
		return nil, err
	}
	st.UsedThisPeriod++
	_ = s.store.PutSettings(st)
	s.publish(ctx, SubjectMessageReceived, inst, thread.Code, "")
	res := &SubmitResult{
		Code:     thread.Code,
		Delivery: Delivery{ToChatID: st.OwnerID, Code: thread.Code, Text: clean, FromRole: RoleSender},
	}
	lang = NormalizeLang(lang)
	if st.AutoReply[lang] != "" {
		res.AutoReply = st.AutoReply[lang]
	}
	if st.AdsEnabled() {
		res.AdsLine = T(lang, "inbox.ads_line")
	}
	return res, nil
}

// Continue lets the sender add to an open thread (if the owner allows it).
// The sender is authenticated by matching the stored hash — knowing the
// code alone is not enough.
func (s *Service) Continue(ctx context.Context, inst InstanceID, code string, senderID int64, text string) (*SubmitResult, error) {
	st, err := s.settings(inst)
	if err != nil || !st.Enabled {
		return nil, ErrUnavailable
	}
	t, err := s.threadForSender(inst, code, senderID)
	if err != nil {
		return nil, err
	}
	if !st.AllowFollowUp || t.State != ThreadOpen {
		return nil, ErrUnavailable
	}
	clean, err := ValidateMessage(text, st.BlockedWords)
	if err != nil {
		return nil, err
	}
	if err := s.checkRate(inst, t.senderHash, clean); err != nil {
		return nil, err
	}
	s.rollPeriod(st)
	if st.MonthlyQuota > 0 && st.UsedThisPeriod >= st.MonthlyQuota {
		return nil, ErrQuota
	}
	t.SenderMsgs++
	t.LastAt = s.now()
	t.ring = appendRing(t.ring, ringMsg{RoleSender, clean, s.now()})
	if err := s.store.PutThread(t); err != nil {
		return nil, err
	}
	st.UsedThisPeriod++
	_ = s.store.PutSettings(st)
	s.publish(ctx, SubjectMessageReceived, inst, code, "")
	return &SubmitResult{
		Code:     code,
		Delivery: Delivery{ToChatID: st.OwnerID, Code: code, Text: clean, FromRole: RoleSender},
	}, nil
}

// Reply delivers the owner's answer to the sender, anonymously. Only the
// verified owner of this instance may reply, and only to its own threads.
func (s *Service) Reply(ctx context.Context, inst InstanceID, ownerID int64, code, text string) (*Delivery, error) {
	st, err := s.OwnerSettings(inst, ownerID)
	if err != nil {
		return nil, err
	}
	t, err := s.store.GetThread(inst, code)
	if err != nil {
		return nil, ErrNotFound
	}
	if t.State != ThreadOpen {
		return nil, ErrUnavailable
	}
	// If the sender blocked the owner, replies silently stop (§4.1.6).
	if blocked, _ := s.isBlocked(inst, RoleSender, t.senderHash); blocked {
		return nil, ErrUnavailable
	}
	clean, err := ValidateMessage(text, st.BlockedWords)
	if err != nil {
		return nil, err
	}
	t.OwnerMsgs++
	t.LastAt = s.now()
	t.ring = appendRing(t.ring, ringMsg{RoleOwner, clean, s.now()})
	if err := s.store.PutThread(t); err != nil {
		return nil, err
	}
	s.publish(ctx, SubjectReplied, inst, code, "")
	return &Delivery{ToChatID: t.senderChatID, Code: code, Text: clean, FromRole: RoleOwner}, nil
}

const ringCap = 20

func appendRing(ring []ringMsg, m ringMsg) []ringMsg {
	ring = append(ring, m)
	if len(ring) > ringCap {
		ring = ring[len(ring)-ringCap:]
	}
	return ring
}

func (s *Service) checkRate(inst InstanceID, senderHash, clean string) error {
	key := string(inst) + "|" + senderHash
	sum := sha256.Sum256([]byte(clean))
	if s.limiter.duplicate(key, hex.EncodeToString(sum[:]), 10*time.Minute) {
		return ErrDuplicate
	}
	if !s.limiter.allow(key) {
		return ErrRateLimited
	}
	return nil
}

// threadForSender loads a thread and proves the caller is its sender.
func (s *Service) threadForSender(inst InstanceID, code string, senderID int64) (*Thread, error) {
	t, err := s.store.GetThread(inst, code)
	if err != nil {
		return nil, ErrUnavailable // neutral: do not confirm the code exists
	}
	if !hmac.Equal([]byte(t.senderHash), []byte(s.senderHash(inst, senderID))) {
		return nil, ErrUnavailable
	}
	if blocked, _ := s.isBlocked(inst, RoleOwner, t.senderHash); blocked {
		return nil, ErrUnavailable
	}
	return t, nil
}

// Close ends a thread from either side.
func (s *Service) Close(ctx context.Context, inst InstanceID, role Role, actorID int64, code string) error {
	var t *Thread
	var err error
	if role == RoleOwner {
		if _, err := s.OwnerSettings(inst, actorID); err != nil {
			return err
		}
		t, err = s.store.GetThread(inst, code)
		if err != nil {
			return ErrNotFound
		}
	} else {
		t, err = s.threadForSender(inst, code, actorID)
		if err != nil {
			return err
		}
	}
	t.State = ThreadClosed
	t.ring = nil // context no longer needed once closed
	if err := s.store.PutThread(t); err != nil {
		return err
	}
	s.publish(ctx, SubjectThreadClosed, inst, code, "")
	return nil
}

// Delete removes a thread entirely. Confirmation is mandatory (UX §5);
// the Telegram layer asks first and passes confirmed=true.
func (s *Service) Delete(inst InstanceID, ownerID int64, code string, confirmed bool) error {
	if !confirmed {
		return ErrConfirmRequired
	}
	if _, err := s.OwnerSettings(inst, ownerID); err != nil {
		return err
	}
	return s.store.DeleteThread(inst, code)
}

// --- block & report ---------------------------------------------------------

func (s *Service) isBlocked(inst InstanceID, by Role, senderHash string) (bool, error) {
	blocks, err := s.store.ListBlocks(inst)
	if err != nil {
		return true, err // fail-closed
	}
	for _, b := range blocks {
		if b.By == by && b.senderHash == senderHash {
			return true, nil
		}
	}
	return false, nil
}

// BlockSender blocks a thread's sender from the whole inbox. Silent: the
// sender only ever sees the neutral unavailable message. Confirmation
// mandatory.
func (s *Service) BlockSender(ctx context.Context, inst InstanceID, ownerID int64, code string, confirmed bool) error {
	if !confirmed {
		return ErrConfirmRequired
	}
	if _, err := s.OwnerSettings(inst, ownerID); err != nil {
		return err
	}
	t, err := s.store.GetThread(inst, code)
	if err != nil {
		return ErrNotFound
	}
	if err := s.store.PutBlock(&Block{
		InstanceID: inst, Code: code, By: RoleOwner, At: s.now(),
		senderHash: t.senderHash,
	}); err != nil {
		return err
	}
	t.State = ThreadBlocked
	t.ring = nil
	_ = s.store.PutThread(t)
	s.publish(ctx, SubjectBlockCreated, inst, code, "")
	return nil
}

// BlockOwner lets a sender stop the owner's replies. Confirmation mandatory.
func (s *Service) BlockOwner(ctx context.Context, inst InstanceID, senderID int64, code string, confirmed bool) error {
	if !confirmed {
		return ErrConfirmRequired
	}
	t, err := s.threadForSender(inst, code, senderID)
	if err != nil {
		return err
	}
	if err := s.store.PutBlock(&Block{
		InstanceID: inst, Code: code, By: RoleSender, At: s.now(),
		senderHash: t.senderHash,
	}); err != nil {
		return err
	}
	s.publish(ctx, SubjectBlockCreated, inst, code, "")
	return nil
}

// Unblock removes an owner-side block by thread code (panel). The owner
// never learns who was blocked.
func (s *Service) Unblock(inst InstanceID, ownerID int64, code string) error {
	if _, err := s.OwnerSettings(inst, ownerID); err != nil {
		return err
	}
	blocks, err := s.store.ListBlocks(inst)
	if err != nil {
		return err
	}
	for _, b := range blocks {
		if b.By == RoleOwner && b.Code == code {
			return s.store.DeleteBlock(inst, RoleOwner, b.senderHash)
		}
	}
	return ErrNotFound
}

// Report files a one-tap report from either side, snapshots recent context
// encrypted (when a snapshot key is configured), and escalates severe
// categories and repeat offenders via events.
func (s *Service) Report(ctx context.Context, inst InstanceID, role Role, actorID int64, code string, cat ReportCategory) (*ReportView, error) {
	if !cat.Valid() {
		return nil, ErrBadCallback
	}
	var t *Thread
	var err error
	if role == RoleOwner {
		if _, err := s.OwnerSettings(inst, actorID); err != nil {
			return nil, err
		}
		t, err = s.store.GetThread(inst, code)
		if err != nil {
			return nil, ErrNotFound
		}
	} else {
		t, err = s.threadForSender(inst, code, actorID)
		if err != nil {
			return nil, err
		}
	}
	rep := &Report{
		ID: randomCode(10), InstanceID: inst, Code: code, By: role,
		Category: cat, Severe: cat.Severe(), Status: "open",
		CreatedAt: s.now(), ExpiresAt: s.now().Add(s.snapTTL),
		senderHash: t.senderHash,
	}
	if s.snapKey != nil && len(t.ring) > 0 {
		if enc, err := s.encryptSnapshot(t.ring); err == nil {
			rep.snapshotEnc = enc
		}
	}
	if err := s.store.PutReport(rep); err != nil {
		return nil, err
	}
	s.publish(ctx, SubjectReportCreated, inst, code, string(cat))
	// Repeat-offender threshold inside this instance only (§7.3).
	reports, _ := s.store.ListReports(inst)
	seen := map[string]bool{}
	count := 0
	for _, r := range reports {
		if r.senderHash == t.senderHash && !seen[r.Code] {
			seen[r.Code] = true
			count++
		}
	}
	if count >= s.threshold || rep.Severe {
		s.publish(ctx, SubjectAbuseThreshold, inst, code, string(cat))
	}
	v := rep.view()
	return &v, nil
}

type SnapshotMsg struct {
	From Role      `json:"from"`
	Text string    `json:"text"`
	At   time.Time `json:"at"`
}

func (s *Service) encryptSnapshot(ring []ringMsg) ([]byte, error) {
	msgs := make([]SnapshotMsg, len(ring))
	for i, m := range ring {
		msgs[i] = SnapshotMsg{m.From, m.Text, m.At}
	}
	plain, err := json.Marshal(msgs)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(s.snapKey)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return gcm.Seal(nonce, nonce, plain, nil), nil
}

// ReportSnapshot decrypts a report snapshot for an authorised reviewer.
// The panel must audit-log every call (design §8); identity is not in the
// snapshot — only role-tagged texts.
func (s *Service) ReportSnapshot(inst InstanceID, ownerID int64, reportID string) ([]SnapshotMsg, error) {
	if _, err := s.OwnerSettings(inst, ownerID); err != nil {
		return nil, err
	}
	rep, err := s.store.GetReport(inst, reportID)
	if err != nil {
		return nil, ErrNotFound
	}
	if len(rep.snapshotEnc) == 0 || s.snapKey == nil || s.now().After(rep.ExpiresAt) {
		return nil, ErrNotFound
	}
	block, err := aes.NewCipher(s.snapKey)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(rep.snapshotEnc) < gcm.NonceSize() {
		return nil, ErrNotFound
	}
	plain, err := gcm.Open(nil, rep.snapshotEnc[:gcm.NonceSize()], rep.snapshotEnc[gcm.NonceSize():], nil)
	if err != nil {
		return nil, err
	}
	var msgs []SnapshotMsg
	if err := json.Unmarshal(plain, &msgs); err != nil {
		return nil, err
	}
	return msgs, nil
}

// DecideReport records the owner's review decision: dismiss, warn, or ban
// (ban = block the sender). Severe reports should also be reviewed by the
// platform; the event already escalated them.
func (s *Service) DecideReport(ctx context.Context, inst InstanceID, ownerID int64, reportID, decision string) error {
	if _, err := s.OwnerSettings(inst, ownerID); err != nil {
		return err
	}
	rep, err := s.store.GetReport(inst, reportID)
	if err != nil {
		return ErrNotFound
	}
	switch decision {
	case "dismiss":
		rep.Status = "dismissed"
	case "warn":
		rep.Status = "warned"
	case "ban":
		rep.Status = "banned"
		if err := s.store.PutBlock(&Block{
			InstanceID: inst, Code: rep.Code, By: RoleOwner, At: s.now(),
			senderHash: rep.senderHash,
		}); err != nil {
			return err
		}
		s.publish(ctx, SubjectBlockCreated, inst, rep.Code, "")
	default:
		return ErrBadCallback
	}
	rep.snapshotEnc = nil // decision made: context no longer retained
	return s.store.PutReport(rep)
}

// --- owner listings & stats -------------------------------------------------

// ListForOwner returns one page of owner-safe thread views (newest first).
func (s *Service) ListForOwner(inst InstanceID, ownerID int64, page, perPage int) ([]OwnerView, int, error) {
	if _, err := s.OwnerSettings(inst, ownerID); err != nil {
		return nil, 0, err
	}
	if perPage <= 0 || perPage > 10 {
		perPage = 8
	}
	if page < 0 {
		page = 0
	}
	threads, err := s.store.ListThreads(inst)
	if err != nil {
		return nil, 0, err
	}
	total := len(threads)
	start := page * perPage
	if start >= total {
		return []OwnerView{}, total, nil
	}
	end := min(start+perPage, total)
	views := make([]OwnerView, 0, end-start)
	for _, t := range threads[start:end] {
		views = append(views, t.view())
	}
	return views, total, nil
}

// OwnerThread returns one owner-safe thread view by code (list "open"
// button). No identity and no message text, same as ListForOwner.
func (s *Service) OwnerThread(inst InstanceID, ownerID int64, code string) (OwnerView, error) {
	if _, err := s.OwnerSettings(inst, ownerID); err != nil {
		return OwnerView{}, err
	}
	t, err := s.store.GetThread(inst, code)
	if err != nil {
		return OwnerView{}, ErrNotFound
	}
	return t.view(), nil
}

// ListBlocks returns panel-safe block views for the owner.
func (s *Service) ListBlocks(inst InstanceID, ownerID int64) ([]BlockView, error) {
	if _, err := s.OwnerSettings(inst, ownerID); err != nil {
		return nil, err
	}
	blocks, err := s.store.ListBlocks(inst)
	if err != nil {
		return nil, err
	}
	out := []BlockView{}
	for _, b := range blocks {
		if b.By == RoleOwner {
			out = append(out, BlockView{Code: b.Code, By: b.By, At: b.At})
		}
	}
	return out, nil
}

// ListReports returns panel-safe report views for the owner.
func (s *Service) ListReports(inst InstanceID, ownerID int64) ([]ReportView, error) {
	if _, err := s.OwnerSettings(inst, ownerID); err != nil {
		return nil, err
	}
	reports, err := s.store.ListReports(inst)
	if err != nil {
		return nil, err
	}
	out := make([]ReportView, 0, len(reports))
	for _, r := range reports {
		out = append(out, r.view())
	}
	return out, nil
}

// Stats returns aggregate dashboard data for the verified owner.
func (s *Service) Stats(inst InstanceID, ownerID int64) (*Stats, error) {
	st, err := s.OwnerSettings(inst, ownerID)
	if err != nil {
		return nil, err
	}
	s.rollPeriod(st)
	threads, _ := s.store.ListThreads(inst)
	blocks, _ := s.store.ListBlocks(inst)
	reports, _ := s.store.ListReports(inst)
	stats := &Stats{
		Enabled: st.Enabled, Plan: st.Plan,
		ReceivedPeriod: st.UsedThisPeriod, MonthlyQuota: st.MonthlyQuota,
		LinkExpiresAt: st.LinkExpiresAt,
	}
	for _, t := range threads {
		if t.State == ThreadOpen {
			stats.OpenThreads++
		}
	}
	for _, b := range blocks {
		if b.By == RoleOwner {
			stats.Blocked++
		}
	}
	for _, r := range reports {
		if r.Status == "open" {
			stats.OpenReports++
		}
	}
	return stats, nil
}

// RequestUpgrade delegates to the host's subscription flow (kit/payments →
// botpay). This package never touches money itself.
func (s *Service) RequestUpgrade(ctx context.Context, inst InstanceID, ownerID int64, months int) (string, error) {
	if _, err := s.OwnerSettings(inst, ownerID); err != nil {
		return "", err
	}
	if s.upgrader == nil {
		return "", ErrNotConfigured
	}
	if months <= 0 {
		months = 1
	}
	idem := fmt.Sprintf("anon-inbox-upgrade|%s|%d|%s", inst, months, s.now().Format("2006-01"))
	return s.upgrader.RequestUpgrade(ctx, inst, months, idem)
}

// PurgeExpired enforces retention (design §7.5): report snapshots past
// their TTL are destroyed, and thread/block metadata older than the
// metadata TTL is removed. The host runs this on a schedule.
func (s *Service) PurgeExpired(inst InstanceID) error {
	now := s.now()
	reports, err := s.store.ListReports(inst)
	if err != nil {
		return err
	}
	for _, r := range reports {
		if len(r.snapshotEnc) > 0 && now.After(r.ExpiresAt) {
			r.snapshotEnc = nil
			if err := s.store.PutReport(r); err != nil {
				return err
			}
		}
	}
	threads, err := s.store.ListThreads(inst)
	if err != nil {
		return err
	}
	for _, t := range threads {
		if now.Sub(t.LastAt) > s.metaTTL {
			if err := s.store.DeleteThread(inst, t.Code); err != nil {
				return err
			}
		}
	}
	blocks, err := s.store.ListBlocks(inst)
	if err != nil {
		return err
	}
	for _, b := range blocks {
		if now.Sub(b.At) > s.metaTTL {
			if err := s.store.DeleteBlock(inst, b.By, b.senderHash); err != nil {
				return err
			}
		}
	}
	return nil
}
