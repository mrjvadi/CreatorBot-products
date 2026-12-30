package backup_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mrjvadi/products/kit/sealfile"
	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/vpn/internal/backup"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/testdb"
)

const passphrase = "a long shop passphrase"

type outbox struct {
	mu   sync.Mutex
	sent [][]byte
	fail error
}

func (o *outbox) SendBackup(_ context.Context, _ int64, _ string, data []byte, _ string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.fail != nil {
		return o.fail
	}
	o.sent = append(o.sent, data)
	return nil
}

func setup(t *testing.T) (*store.Store, testdb.DB) {
	t.Helper()
	db := testdb.New(t)
	box, err := secretbox.New(strings.Repeat("ab", 32))
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(context.Background(), db.AppDSN, "inst_bk", box)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	return st, db
}

func service(st *store.Store, out *outbox, now *time.Time) backup.Service {
	return backup.Service{Store: st, Sender: out, Owner: 1, Instance: "inst_bk", Log: slog.New(slog.DiscardHandler),
		Now: func() time.Time { return *now }}
}

func open(t *testing.T, sealed []byte) string {
	t.Helper()
	plain, err := sealfile.Open(passphrase, sealed)
	if err != nil {
		t.Fatal(err)
	}
	zr, err := gzip.NewReader(bytes.NewReader(plain))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestABackupCarriesTheShopAndNoSecret(t *testing.T) {
	ctx := context.Background()
	st, _ := setup(t)
	now := time.Now()
	_ = st.EnsureOwner(ctx, 1)
	p, err := st.CreatePanel(ctx, store.PanelInput{Name: "de-1", Kind: panel.KindXUI, Enabled: true, SubBaseURL: "https://SECRET-subbase.example",
		Secrets: store.Secrets{BaseURL: "https://SECRET-host.example", Username: "SECRET-user", Password: "SECRET-pass", Token: "SECRET-token", WebBasePath: "/SECRET-path/"}})
	if err != nil {
		t.Fatal(err)
	}
	m, _ := st.CreatePanel(ctx, store.PanelInput{Name: "stock", Kind: panel.KindManual, Enabled: true})
	if _, err := st.ImportStock(ctx, m.ID, []string{"vless://SECRET-stock@x:1"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.EnsureUser(ctx, 7007, "buyer_name"); err != nil {
		t.Fatal(err)
	}
	svc, _, err := st.CreateService(ctx, store.NewService{UserID: 7007, ProductTitle: "one month", Currency: "IRT", PanelID: p.ID,
		Username: "vpn_backup1", Status: store.SvcActive, SubURL: "https://x.example/sub/SECRET-suburl"})
	if err != nil {
		t.Fatal(err)
	}
	token, err := st.SubToken(ctx, svc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateAPIToken(ctx, store.NewAPIToken{Name: "n", Prefix: "vpn_SECRETpre", Hash: bytes.Repeat([]byte{0x5a}, 32), CreatedBy: 1}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetBackupConfig(ctx, 0, passphrase); err != nil {
		t.Fatal(err)
	}

	name, sealed, err := service(st, &outbox{}, &now).Make(ctx)
	if err != nil || !strings.HasSuffix(name, ".json.gz.age") {
		t.Fatal(name, err)
	}
	if bytes.Contains(sealed, []byte("buyer_name")) {
		t.Fatal("not encrypted")
	}
	text := open(t, sealed)
	for _, want := range []string{"buyer_name", "vpn_backup1", "one month", `"de-1"`, backup.Format} {
		if !strings.Contains(text, want) {
			t.Error("missing", want)
		}
	}
	hash := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x5a}, 32))
	for _, secret := range []string{"SECRET", token, passphrase, strings.Repeat("5a", 8), hash, "sub_url", "config_sealed"} {
		if strings.Contains(text, secret) {
			t.Error("the backup holds", secret)
		}
	}
}

func TestEveryTableIsInTheBackupOrExcludedWithAReason(t *testing.T) {
	st, _ := setup(t)
	rows, err := st.Pool().Query(context.Background(), `select tablename from pg_tables where schemaname = 'public' and tablename <> 'schema_migrations'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	listed, excluded := store.BackupTables(), store.BackupExcluded()
	for rows.Next() {
		var tb string
		_ = rows.Scan(&tb)
		if in, out := slices.Contains(listed, tb), excluded[tb] != ""; in == out {
			t.Errorf("table %s: in backup %v, excluded %v", tb, in, out)
		}
	}
}

func TestWithoutAPassphraseThereIsNoBackup(t *testing.T) {
	st, _ := setup(t)
	now := time.Now()
	if _, _, err := service(st, &outbox{}, &now).Make(context.Background()); !errors.Is(err, backup.ErrNoPassphrase) {
		t.Fatal(err)
	}
	if err := st.SetBackupConfig(context.Background(), 6, ""); !errors.Is(err, store.ErrInvalid) {
		t.Fatal("scheduled without a passphrase", err)
	}
}

func TestTheAutomaticBackupIsSentOnceWhenDueAndRetriedAfterAFailure(t *testing.T) {
	ctx := context.Background()
	st, _ := setup(t)
	now := time.Now()
	if err := st.SetBackupConfig(ctx, 6, passphrase); err != nil {
		t.Fatal(err)
	}
	out := &outbox{fail: errors.New("down")}
	s := service(st, out, &now)
	s.SendDue(ctx)
	if c, _ := st.BackupConfig(ctx); c.LastError != backup.FailSend || c.LastSentAt != nil {
		t.Fatalf("%+v", c)
	}
	out.fail = nil
	s.SendDue(ctx) // too soon after the failure
	if len(out.sent) != 0 {
		t.Fatal("retried at once")
	}
	now = now.Add(16 * time.Minute)
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() { defer wg.Done(); s.SendDue(ctx) }()
	}
	wg.Wait()
	if len(out.sent) != 1 {
		t.Fatal("sent", len(out.sent))
	}
	if c, _ := st.BackupConfig(ctx); c.LastError != "" || c.LastSentAt == nil {
		t.Fatalf("%+v", c)
	}
	now = now.Add(5 * time.Hour)
	s.SendDue(ctx)
	now = now.Add(2 * time.Hour)
	s.SendDue(ctx)
	if len(out.sent) != 2 {
		t.Fatal("sent", len(out.sent))
	}
}
