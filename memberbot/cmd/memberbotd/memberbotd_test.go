package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"
	memberv1 "github.com/mrjvadi/platform-contracts/member/v1"
	servicev1 "github.com/mrjvadi/platform-contracts/service/v1"
	"github.com/mrjvadi/platform-sdk-go/natsx"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/memberbot/internal/checker"
)

const token = "7654321:AAH-super-secret-token"

// refusedToken is a second pool token that Telegram rejects.
const refusedToken = "7000000:AAH-refused-token"

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// ── a fake Bot API ─────────────────────────────────────────────────────────

type botAPI struct {
	srv          *httptest.Server
	memberCalls  atomic.Int64
	mu           sync.Mutex
	pendingFirst string // body of the first getUpdates answer
	sentFirst    bool
	badToken     bool
	sent         []map[string]any
	token        string // the one it knows
	adminOf      int64  // a user who administers every chat (with the bot)
}

// again makes the next getUpdates replay the first answer, as for a new process.
func (b *botAPI) again() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.sentFirst = false
}

func newBotAPI(t *testing.T) *botAPI {
	t.Helper()
	b := &botAPI{pendingFirst: `[]`, token: token}
	b.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/bot"), "/")
		if len(parts) == 2 && parts[0] == refusedToken {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"ok":false,"error_code":401,"description":"Unauthorized"}`))
			return
		}
		if len(parts) != 2 || parts[0] != b.token {
			w.WriteHeader(404)
			return
		}
		var p map[string]any
		_ = json.NewDecoder(r.Body).Decode(&p)
		switch parts[1] {
		case "getMe":
			if b.badToken {
				w.WriteHeader(401)
				_, _ = w.Write([]byte(`{"ok":false,"error_code":401,"description":"Unauthorized"}`))
				return
			}
			_, _ = w.Write([]byte(`{"ok":true,"result":{"id":1,"is_bot":true,"first_name":"B","username":"b"}}`))
		case "getUpdates":
			b.mu.Lock()
			first := !b.sentFirst
			b.sentFirst = true
			body := b.pendingFirst
			b.mu.Unlock()
			if first {
				_, _ = w.Write([]byte(`{"ok":true,"result":` + body + `}`))
				return
			}
			select {
			case <-time.After(300 * time.Millisecond):
			case <-r.Context().Done():
			}
			_, _ = w.Write([]byte(`{"ok":true,"result":[]}`))
		case "getChatMember":
			b.memberCalls.Add(1)
			chat, user := int64(p["chat_id"].(float64)), int64(p["user_id"].(float64))
			switch {
			case b.adminOf != 0 && (user == b.adminOf || user == 1):
				_, _ = fmt.Fprintf(w, `{"ok":true,"result":{"status":"administrator","can_post_messages":true,"can_invite_users":true,"user":{"id":%d}}}`, user)
			case chat == -1009999:
				w.WriteHeader(400)
				_, _ = w.Write([]byte(`{"ok":false,"error_code":400,"description":"Bad Request: member list is inaccessible"}`))
			case user%10 == 2:
				_, _ = fmt.Fprintf(w, `{"ok":true,"result":{"status":"left","user":{"id":%d}}}`, user)
			case user%10 == 3:
				_, _ = fmt.Fprintf(w, `{"ok":true,"result":{"status":"restricted","is_member":false,"user":{"id":%d}}}`, user)
			default:
				_, _ = fmt.Fprintf(w, `{"ok":true,"result":{"status":"member","user":{"id":%d}}}`, user)
			}
		case "getChat":
			_, _ = w.Write([]byte(`{"ok":true,"result":{"id":-1007,"type":"channel","title":"c"}}`))
		case "getChatMemberCount":
			_, _ = w.Write([]byte(`{"ok":true,"result":2500}`))
		case "sendMessage":
			b.mu.Lock()
			b.sent = append(b.sent, p)
			b.mu.Unlock()
			_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":77,"chat":{"id":-1007,"type":"channel"}}}`))
		case "createChatInviteLink":
			_, _ = fmt.Fprintf(w, `{"ok":true,"result":{"invite_link":"https://t.me/+zzz","name":%q,"creator":{"id":1}}}`, p["name"])
		default:
			_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
		}
	}))
	t.Cleanup(b.srv.Close)
	return b
}

// ── a real broker ──────────────────────────────────────────────────────────

func broker(t *testing.T) string {
	t.Helper()
	bin, err := exec.LookPath("nats-server")
	if err != nil {
		t.Skip("nats-server is not on PATH")
	}
	port := freePort(t)
	cmd := exec.Command(bin, "-a", "127.0.0.1", "-p", fmt.Sprint(port))
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	url := fmt.Sprintf("nats://127.0.0.1:%d", port)
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		if c, err := natsx.Connect(url, "probe", quiet()); err == nil {
			c.Close()
			return url
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("nats-server did not come up")
	return ""
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

// ask is the uploader's member client, copied rather than imported: the same
// request, the same CheckRequest, the same reading of the reply.
func ask(conn *natsx.Conn, caller string, chat, user int64) (memberv1.CheckReply, error) {
	req := memberv1.CheckRequest{Caller: caller, ChatID: chat, TelegramID: user}
	if err := req.Validate(); err != nil {
		return memberv1.CheckReply{}, err
	}
	return natsx.Request[memberv1.CheckRequest, memberv1.CheckReply](context.Background(), conn, memberv1.SubjCheck, req)
}

// start runs the real wiring and waits until /readyz answers.
func start(t *testing.T, cfg config) (healthURL string, stop func() error) {
	t.Helper()
	setServiceIdentity(t, "memberbot")
	cfg.HealthAddr = fmt.Sprintf("127.0.0.1:%d", freePort(t))
	cfg.Instance = "test-1"
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serveAll(ctx, cfg, quiet()) }()
	healthURL = "http://" + cfg.HealthAddr
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		select {
		case err := <-done:
			t.Fatalf("run ended early: %v", err)
		default:
		}
		if resp, err := http.Get(healthURL + "/healthz"); err == nil {
			resp.Body.Close()
			break
		}
	}
	var stopped bool
	stop = func() error {
		if stopped {
			return nil
		}
		stopped = true
		cancel()
		select {
		case err := <-done:
			return err
		case <-time.After(10 * time.Second):
			return errors.New("run did not stop")
		}
	}
	t.Cleanup(func() { _ = stop() })
	return healthURL, stop
}

func natsConfig(url, base string) config {
	return config{BotToken: token, NATSURL: url, APIBase: base, PollUpdates: true, Checker: checker.Config{
		CallerRate: 1000, CallerBurst: 1000, TGRate: 1000, TGBurst: 1000,
	}}
}

func dial(t *testing.T, url string) *natsx.Conn { return dialAs(t, url, "ads") }

func dialAs(t *testing.T, url, id string) *natsx.Conn {
	t.Helper()
	c, err := natsx.Connect(url, "caller", quiet(), natsx.WithTimeout(3*time.Second), identityOption(id))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

// ── the tests ──────────────────────────────────────────────────────────────

func TestOverNATSTheMemberBotAnswersInTheContractsEnvelope(t *testing.T) {
	url := broker(t)
	api := newBotAPI(t)
	start(t, natsConfig(url, api.srv.URL))
	conn := dial(t, url)

	for _, tc := range []struct {
		name         string
		chat, user   int64
		member       bool
		status       memberv1.Status
		unverifiable bool
	}{
		{"a member", -1001, 11, true, memberv1.StatusMember, false},
		{"someone who left", -1001, 12, false, memberv1.StatusLeft, false},
		{"a restricted user who has left counts as left", -1001, 13, false, memberv1.StatusLeft, false},
		{"a chat whose member list the bot cannot see", -1009999, 11, false, memberv1.StatusUnknown, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := time.Now().Add(-time.Second)
			got, err := ask(conn, "ads", tc.chat, tc.user)
			if err != nil {
				t.Fatal(err)
			}
			if got.Member != tc.member || got.Status != tc.status || got.Unverifiable != tc.unverifiable {
				t.Fatalf("got %+v", got)
			}
			if got.CheckedAt.Before(before) {
				t.Fatalf("CheckedAt = %v", got.CheckedAt)
			}
		})
	}

	// The second question about the same member is the cache's.
	calls := api.memberCalls.Load()
	if got, err := ask(conn, "ads", -1001, 11); err != nil || !got.Member {
		t.Fatal(got, err)
	}
	if api.memberCalls.Load() != calls {
		t.Fatal("a repeated question must not reach Telegram again")
	}
}

func TestOverNATSABadRequestIsAnsweredWithInvalidArgumentNotLeftToTimeOut(t *testing.T) {
	url := broker(t)
	start(t, natsConfig(url, newBotAPI(t).srv.URL))
	conn := dial(t, url)

	_, err := ask(conn, "ads", -1001, 0) // client-side Validate catches this one
	if err == nil {
		t.Fatal("expected an error")
	}
	// Bypass the client: send what a broken caller would.
	_, err = natsx.Request[map[string]any, memberv1.CheckReply](context.Background(), conn, memberv1.SubjCheck,
		map[string]any{"caller": "", "chat_id": -1, "telegram_id": 1})
	if errorsv1.CodeOf(err) != errorsv1.CodeInvalidArgument {
		t.Fatalf("empty caller: %v", err)
	}
	_, err = natsx.Request[map[string]any, memberv1.CheckReply](context.Background(), conn, memberv1.SubjCheck,
		map[string]any{"caller": "ads", "chat_id": "not a number", "telegram_id": 1})
	if errorsv1.CodeOf(err) != errorsv1.CodeInvalidArgument {
		t.Fatalf("malformed body: %v", err)
	}
}

func TestOverNATSACallerOverItsQuotaGetsResourceExhausted(t *testing.T) {
	url := broker(t)
	cfg := natsConfig(url, newBotAPI(t).srv.URL)
	cfg.Checker.CallerRate, cfg.Checker.CallerBurst = 0.01, 2
	start(t, cfg)
	conn := dialAs(t, url, "inst_noisy")

	var refused error
	for i := 0; i < 5 && refused == nil; i++ {
		_, refused = ask(conn, "inst_noisy", -1001, 11)
	}
	if errorsv1.CodeOf(refused) != errorsv1.CodeResourceExhausted {
		t.Fatalf("got %v", refused)
	}
	if _, err := ask(dialAs(t, url, "inst_quiet"), "inst_quiet", -1001, 11); err != nil {
		t.Fatalf("another caller is unaffected: %v", err)
	}
}

func TestAMyChatMemberUpdateFromTelegramMakesTheChatUnverifiableWithoutACall(t *testing.T) {
	url := broker(t)
	api := newBotAPI(t)
	api.pendingFirst = `[{"update_id":1,"my_chat_member":{"chat":{"id":-1007,"type":"channel"},"from":{"id":9},"date":1,
		"old_chat_member":{"status":"administrator","user":{"id":1}},"new_chat_member":{"status":"kicked","user":{"id":1}}}}]`
	start(t, natsConfig(url, api.srv.URL))
	conn := dial(t, url)

	// The update is applied by the poller shortly after start.
	var got memberv1.CheckReply
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		var err error
		if got, err = ask(conn, "ads", -1007, 11); err != nil {
			t.Fatal(err)
		}
		if got.Unverifiable {
			break
		}
	}
	if !got.Unverifiable {
		t.Fatalf("the bot was removed from that chat: %+v", got)
	}
	n := api.memberCalls.Load()
	if _, err := ask(conn, "ads", -1007, 12); err != nil || api.memberCalls.Load() > n {
		t.Fatal("a chat the bot is known to be out of must not be asked about")
	}
}

func TestWithoutATokenItStartsAndAnswersEverythingUnverifiable(t *testing.T) {
	url := broker(t)
	cfg := natsConfig(url, "")
	cfg.BotToken = ""
	healthURL, _ := start(t, cfg)
	conn := dial(t, url)

	got, err := ask(conn, "ads", -1001, 11)
	if err != nil || !got.Unverifiable || got.Member {
		t.Fatalf("got %+v %v", got, err)
	}
	resp, err := http.Get(healthURL + "/readyz")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("readyz = %d: a member-bot with no token is not ready", resp.StatusCode)
	}
}

func TestReadyzIsOKWithATokenAndNATS(t *testing.T) {
	url := broker(t)
	healthURL, _ := start(t, natsConfig(url, newBotAPI(t).srv.URL))
	resp, err := http.Get(healthURL + "/readyz")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var reply servicev1.HealthReply
	if err := json.NewDecoder(resp.Body).Decode(&reply); err != nil || resp.StatusCode != 200 || reply.Service.Name != "memberbot" {
		t.Fatalf("%d %+v %v", resp.StatusCode, reply, err)
	}
}

func TestATokenTelegramRejectsEndsTheProcessWithoutQuotingIt(t *testing.T) {
	url := broker(t)
	api := newBotAPI(t)
	api.badToken = true
	cfg := natsConfig(url, api.srv.URL)
	cfg.HealthAddr = fmt.Sprintf("127.0.0.1:%d", freePort(t))
	cfg.Instance = "test-1"

	done := make(chan error, 1)
	go func() { done <- serveAll(context.Background(), cfg, quiet()) }()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "401") || strings.Contains(err.Error(), "AAH-super-secret") {
			t.Fatalf("err = %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("a rejected token must stop the process")
	}
}

// ── unit-level ─────────────────────────────────────────────────────────────

type meFn func(context.Context) (tg.User, error)

func (f meFn) GetMe(ctx context.Context) (tg.User, error) { return f(ctx) }

func TestStartupRetriesNetworkErrorsButStopsOn401(t *testing.T) {
	var n int
	err := verifyToken(context.Background(), meFn(func(context.Context) (tg.User, error) {
		n++
		if n < 3 {
			return tg.User{}, fmt.Errorf("tg: getMe: %w", tg.ErrNetwork)
		}
		return tg.User{ID: 1}, nil
	}), time.Millisecond, 4*time.Millisecond, quiet())
	if err != nil || n != 3 {
		t.Fatalf("n=%d err=%v", n, err)
	}

	n = 0
	err = verifyToken(context.Background(), meFn(func(context.Context) (tg.User, error) {
		n++
		return tg.User{}, &tg.APIError{Method: "getMe", Code: 401, Description: "Unauthorized"}
	}), time.Millisecond, time.Millisecond, quiet())
	if err == nil || n != 1 {
		t.Fatalf("a 401 is final: n=%d err=%v", n, err)
	}

	n = 0
	err = verifyToken(context.Background(), meFn(func(context.Context) (tg.User, error) {
		n++
		if n == 1 {
			return tg.User{}, &tg.APIError{Code: 429, RetryAfter: time.Second}
		}
		return tg.User{ID: 1}, nil
	}), time.Millisecond, time.Millisecond, quiet())
	if err != nil || n != 2 {
		t.Fatalf("other API errors are retried: n=%d err=%v", n, err)
	}
}

func TestStartupStopsRetryingWhenTheProcessIsStopped(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- verifyToken(ctx, meFn(func(context.Context) (tg.User, error) {
			return tg.User{}, fmt.Errorf("tg: getMe: %w", tg.ErrNetwork)
		}), time.Millisecond, 2*time.Millisecond, quiet())
	}()
	time.Sleep(10 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("still retrying after shutdown")
	}
}

func TestRefusalsAreLoggedAtWarnAndChecksAtDebugWithoutTheTokenOrNames(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	f := fakeMember{}
	h := handle(checker.New(f, checker.Config{CallerRate: 1, CallerBurst: 1}, nil, log), log)

	body := func(r memberv1.CheckRequest) []byte { b, _ := json.Marshal(r); return b }
	if _, err := h(context.Background(), body(memberv1.CheckRequest{Caller: "ads", ChatID: -1, TelegramID: 5})); err != nil {
		t.Fatal(err)
	}
	if _, err := h(context.Background(), body(memberv1.CheckRequest{Caller: "ads", ChatID: -1, TelegramID: 5})); err != nil { // over quota
		t.Fatal(err)
	}
	if _, err := h(context.Background(), []byte(`{`)); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{`"level":"DEBUG"`, `"msg":"check"`, `"caller":"ads"`, `"level":"WARN"`, `"msg":"check refused"`, `"code":"resource_exhausted"`, `"code":"invalid_argument"`} {
		if !strings.Contains(out, want) {
			t.Errorf("log lacks %s:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Secret Name") {
		t.Error("a user name reached the log")
	}
}

type fakeMember struct{}

func (fakeMember) GetChatMember(_ context.Context, _, user int64) (tg.ChatMember, error) {
	return tg.ChatMember{Status: "member", User: tg.User{ID: user, FirstName: "Secret Name"}}, nil
}

func TestHealthzIsAlwaysOKAndReadyzNeedsNATSAndAToken(t *testing.T) {
	id := servicev1.Identity{Name: "memberbot", Version: "t", Instance: "i"}
	for _, tc := range []struct {
		name  string
		nats  interface{ IsConnected() bool }
		token bool
		want  int
	}{
		{"all up", up{true}, true, 200},
		{"no token", up{true}, false, 503},
		{"nats down", up{false}, true, 503},
		{"no nats at all", nil, true, 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHealth(id, tc.nats, tc.token)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest("GET", "/readyz", nil))
			if rec.Code != tc.want {
				t.Fatalf("readyz = %d", rec.Code)
			}
			rec = httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest("GET", "/healthz", nil))
			if rec.Code != 200 {
				t.Fatalf("healthz = %d", rec.Code)
			}
		})
	}
}

type up struct{ v bool }

func (u up) IsConnected() bool { return u.v }
