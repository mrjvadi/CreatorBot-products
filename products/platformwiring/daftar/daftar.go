// Package daftar is the platform registry office (دفترخانه) for product
// bots (kit copy; the platform daemons use shared/pkg/daftar in the
// platform tree — the two copies must stay byte-identical in behaviour,
// LAW-RUN-01 sync debt recorded in the autonomous-run report): one
// append-only, hash-chained ledger every actor reports every action to.
//
// Law: LAW-DAFTAR-01 (platform_laws/LAWS.md). Rules enforced here:
//   - Records are only ever appended, in order, one after another.
//   - A previous record is never deleted or edited: there is no API
//     for it, and Update/Delete always refuse with ErrImmutable.
//   - Each record carries the SHA-256 hash of itself and of the
//     record before it (hash chain), so editing, deleting, or
//     reordering any earlier record is detected by Verify and by Open.
//   - Every append is written and fsync'd before it is acknowledged,
//     so an acknowledged record survives a restart/crash.
//   - Detail must never carry a secret; secret-looking input is refused.
//   - One writer process at a time (exclusive file lock); concurrent
//     goroutines inside the process are serialized.
//
// Storage is a plain append-only file of JSON lines; no SQL needed.
// Known limit (recorded in the law): silently truncating whole tail
// records cannot be detected from the file alone, so Head() must be
// anchored/reported outside the file periodically.
package daftar

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Errors returned by the registry.
var (
	// ErrImmutable: a previous record can never be deleted or edited.
	ErrImmutable = errors.New("daftar: records are append-only; delete/edit is refused")
	// ErrSecret: detail/fields must never carry a secret.
	ErrSecret = errors.New("daftar: secret-looking value refused; report without secrets")
	// ErrInvalid: empty or oversized actor/action/subject/detail.
	ErrInvalid = errors.New("daftar: invalid record")
	// ErrLocked: another process already holds the registry.
	ErrLocked = errors.New("daftar: registry is held by another process")
	// ErrClosed: use after Close.
	ErrClosed = errors.New("daftar: registry is closed")
)

// TamperError reports a broken chain at a specific sequence number.
type TamperError struct {
	Seq    uint64
	Reason string
}

func (e *TamperError) Error() string {
	return fmt.Sprintf("daftar: chain broken at seq %d: %s", e.Seq, e.Reason)
}

const (
	maxField  = 256  // actor/action/subject bytes
	maxDetail = 4096 // detail bytes
	genesis   = "daftar-genesis-v1"
)

// Entry is one immutable record in the registry.
type Entry struct {
	Seq      uint64 `json:"seq"`
	Time     string `json:"time"` // RFC3339Nano, UTC
	Actor    string `json:"actor"`
	Action   string `json:"action"`
	Subject  string `json:"subject"`
	Detail   string `json:"detail"`
	PrevHash string `json:"prev_hash"`
	Hash     string `json:"hash"`
}

// hashOf computes the record hash over length-prefixed fields, so no
// field-boundary ambiguity can forge a collision between two records.
func hashOf(e *Entry) string {
	h := sha256.New()
	for _, f := range []string{
		strconv.FormatUint(e.Seq, 10), e.Time, e.Actor, e.Action,
		e.Subject, e.Detail, e.PrevHash,
	} {
		fmt.Fprintf(h, "%d:", len(f))
		io.WriteString(h, f)
	}
	return hex.EncodeToString(h.Sum(nil))
}

var secretPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)(password|passwd|secret|private[_ -]?key|api[_ -]?key|access[_ -]?token|auth[_ -]?token|token|bearer\s|seed phrase|mnemonic)\s*[:=]`),
	regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`),
	regexp.MustCompile(`\b\d{6,}:[A-Za-z0-9_-]{30,}\b`), // telegram bot token shape
}

func looksSecret(s string) bool {
	for _, re := range secretPatterns {
		if re.MatchString(s) {
			return true
		}
	}
	return false
}

func validate(actor, action, subject, detail string) error {
	if strings.TrimSpace(actor) == "" || strings.TrimSpace(action) == "" {
		return fmt.Errorf("%w: actor and action are required", ErrInvalid)
	}
	if len(actor) > maxField || len(action) > maxField || len(subject) > maxField {
		return fmt.Errorf("%w: actor/action/subject over %d bytes", ErrInvalid, maxField)
	}
	if len(detail) > maxDetail {
		return fmt.Errorf("%w: detail over %d bytes", ErrInvalid, maxDetail)
	}
	for _, s := range []string{actor, action, subject, detail} {
		if looksSecret(s) {
			return ErrSecret
		}
	}
	return nil
}

// Registry is an open daftar file. Safe for concurrent use.
type Registry struct {
	mu        sync.Mutex
	f         *os.File
	path      string
	entries   []Entry
	headHash  string
	recovered int // torn tail bytes truncated on open (never-acknowledged write)
	closed    bool
	now       func() time.Time
}

// Open creates or opens the registry at path, verifies the whole chain,
// and refuses to open a tampered file. A torn final line (crash during
// a write that was never acknowledged) is truncated; every complete
// record before it is kept and verified.
func Open(path string) (*Registry, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	// Single writer: hold an exclusive lock for the registry's life.
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, ErrLocked
	}
	r := &Registry{f: f, path: path, headHash: genesisHash(), now: time.Now}
	if err := r.load(); err != nil {
		f.Close()
		return nil, err
	}
	// Make the file's own directory entry durable on first creation.
	if d, err := os.Open(dir); err == nil {
		d.Sync()
		d.Close()
	}
	return r, nil
}

func genesisHash() string {
	sum := sha256.Sum256([]byte(genesis))
	return hex.EncodeToString(sum[:])
}

// load reads and verifies every record from disk.
func (r *Registry) load() error {
	if _, err := r.f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	entries, goodEnd, torn, err := scan(r.f)
	if err != nil {
		return err
	}
	if torn > 0 {
		// Only the never-acknowledged partial tail is removed; no
		// complete record is ever touched.
		if err := r.f.Truncate(goodEnd); err != nil {
			return err
		}
		if err := r.f.Sync(); err != nil {
			return err
		}
		r.recovered = torn
	}
	r.entries = entries
	if n := len(entries); n > 0 {
		r.headHash = entries[n-1].Hash
	} else {
		r.headHash = genesisHash()
	}
	return nil
}

// scan parses and chain-verifies all complete lines. It returns the
// entries, the offset just past the last complete line, and the number
// of torn tail bytes (a final line without newline that does not parse).
func scan(rd io.Reader) (entries []Entry, goodEnd int64, torn int, err error) {
	br := bufio.NewReader(rd)
	prev := genesisHash()
	var offset int64
	for {
		line, rerr := br.ReadBytes('\n')
		if len(line) > 0 && line[len(line)-1] == '\n' {
			var e Entry
			if jerr := json.Unmarshal(line, &e); jerr != nil {
				return nil, 0, 0, &TamperError{Seq: uint64(len(entries)) + 1, Reason: "unparseable record"}
			}
			if verr := check(&e, uint64(len(entries))+1, prev); verr != nil {
				return nil, 0, 0, verr
			}
			entries = append(entries, e)
			prev = e.Hash
			offset += int64(len(line))
		} else if len(line) > 0 {
			// Final partial line: a write torn by a crash. It was
			// never fsync-acknowledged, so it is not a record.
			torn = len(line)
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return nil, 0, 0, rerr
		}
	}
	return entries, offset, torn, nil
}

func check(e *Entry, wantSeq uint64, wantPrev string) error {
	if e.Seq != wantSeq {
		return &TamperError{Seq: e.Seq, Reason: fmt.Sprintf("sequence out of order, expected %d", wantSeq)}
	}
	if e.PrevHash != wantPrev {
		return &TamperError{Seq: e.Seq, Reason: "prev_hash does not match previous record"}
	}
	if hashOf(e) != e.Hash {
		return &TamperError{Seq: e.Seq, Reason: "record content does not match its hash (edited)"}
	}
	return nil
}

// Append reports one action to the registry and returns the stored
// record. The record is durable (fsync) before Append returns.
func (r *Registry) Append(actor, action, subject, detail string) (Entry, error) {
	if err := validate(actor, action, subject, detail); err != nil {
		return Entry{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return Entry{}, ErrClosed
	}
	e := Entry{
		Seq:      uint64(len(r.entries)) + 1,
		Time:     r.now().UTC().Format(time.RFC3339Nano),
		Actor:    actor,
		Action:   action,
		Subject:  subject,
		Detail:   detail,
		PrevHash: r.headHash,
	}
	e.Hash = hashOf(&e)
	line, err := json.Marshal(e)
	if err != nil {
		return Entry{}, err
	}
	line = append(line, '\n')
	if _, err := r.f.Write(line); err != nil { // O_APPEND: always at end
		return Entry{}, err
	}
	if err := r.f.Sync(); err != nil {
		return Entry{}, err
	}
	r.entries = append(r.entries, e)
	r.headHash = e.Hash
	return e, nil
}

// Delete always refuses: a previous record is never deleted.
func (r *Registry) Delete(seq uint64) error { return ErrImmutable }

// Update always refuses: a previous record is never edited. A
// correction is a new record that references the old one.
func (r *Registry) Update(seq uint64, detail string) error { return ErrImmutable }

// Filter narrows a Query. Empty fields match everything.
type Filter struct {
	Actor   string // exact
	Action  string // exact
	Subject string // exact
	Text    string // substring of actor/action/subject/detail
	FromSeq uint64 // inclusive; 0 = from the start
	Limit   int    // 0 = no limit; newest matches are kept when limited
}

// Query returns matching records in registry order (oldest first).
func (r *Registry) Query(flt Filter) []Entry {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []Entry
	for _, e := range r.entries {
		if flt.FromSeq > 0 && e.Seq < flt.FromSeq {
			continue
		}
		if flt.Actor != "" && e.Actor != flt.Actor {
			continue
		}
		if flt.Action != "" && e.Action != flt.Action {
			continue
		}
		if flt.Subject != "" && e.Subject != flt.Subject {
			continue
		}
		if flt.Text != "" && !strings.Contains(
			e.Actor+"\n"+e.Action+"\n"+e.Subject+"\n"+e.Detail, flt.Text) {
			continue
		}
		out = append(out, e)
	}
	if flt.Limit > 0 && len(out) > flt.Limit {
		out = out[len(out)-flt.Limit:]
	}
	return out
}

// Verify re-reads the file from disk and checks the full chain:
// sequence continuity, prev-hash links, and every record hash.
// It returns the record count and head hash.
func (r *Registry) Verify() (count int, headHash string, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return 0, "", ErrClosed
	}
	f, err := os.Open(r.path)
	if err != nil {
		return 0, "", err
	}
	defer f.Close()
	entries, _, torn, err := scan(f)
	if err != nil {
		return 0, "", err
	}
	if torn > 0 {
		return 0, "", &TamperError{Seq: uint64(len(entries)) + 1, Reason: "partial record at tail"}
	}
	head := genesisHash()
	if n := len(entries); n > 0 {
		head = entries[n-1].Hash
	}
	return len(entries), head, nil
}

// Head returns the last sequence number and head hash, for anchoring
// outside the file (the only defence against silent tail truncation).
func (r *Registry) Head() (seq uint64, headHash string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return uint64(len(r.entries)), r.headHash
}

// Recovered reports torn tail bytes truncated on Open (0 normally).
func (r *Registry) Recovered() int { return r.recovered }

// Close releases the file lock. Records already appended are durable.
func (r *Registry) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil
	}
	r.closed = true
	syscall.Flock(int(r.f.Fd()), syscall.LOCK_UN)
	return r.f.Close()
}
