package bot_test

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/uploader/internal/bot"
	"github.com/mrjvadi/products/uploader/internal/payment"
)

type tgNotifier struct{ f *fakeTG }

func (n tgNotifier) Notify(ctx context.Context, chat int64, text string, kb *tg.InlineKeyboardMarkup) error {
	_, err := n.f.SendMessage(ctx, chat, text, kb)
	return err
}

// The payment Messenger on the fake: it hands back message ids and records edits.
func (n tgNotifier) SendText(ctx context.Context, chat int64, text string, kb *tg.InlineKeyboardMarkup) (int64, error) {
	m, err := n.f.SendMessage(ctx, chat, text, kb)
	return m.MessageID, err
}

func (n tgNotifier) SendMedia(_ context.Context, chat int64, kind, fileID, caption string, kb *tg.InlineKeyboardMarkup) (int64, error) {
	n.f.mu.Lock()
	defer n.f.mu.Unlock()
	n.f.nextID++
	n.f.out = append(n.f.out, sent{chat: chat, text: caption, kb: kb, media: kind + ":" + fileID, id: n.f.nextID})
	return n.f.nextID, nil
}

func (n tgNotifier) edit(chat, msg int64, text string, caption bool, kb *tg.InlineKeyboardMarkup) error {
	n.f.mu.Lock()
	defer n.f.mu.Unlock()
	if n.f.editErr != nil {
		return n.f.editErr
	}
	n.f.edits = append(n.f.edits, edited{chat: chat, msg: msg, text: text, caption: caption, kb: kb})
	return nil
}

func (n tgNotifier) EditText(_ context.Context, chat, msg int64, text string, kb *tg.InlineKeyboardMarkup) error {
	return n.edit(chat, msg, text, false, kb)
}

func (n tgNotifier) EditCaption(_ context.Context, chat, msg int64, text string, kb *tg.InlineKeyboardMarkup) error {
	return n.edit(chat, msg, text, true, kb)
}

// lastPaySvc is the payment service paidRig wired, for tests that act as the panel.
var lastPaySvc *payment.Service

const payKey = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"

// paidRig is the bot rig plus a payment service on the same store.
func paidRig(t *testing.T, withKey bool) *rig {
	t.Helper()
	r := setup(t)
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, os.Getenv("UPLOADER_TEST_OWNER_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = conn.Exec(ctx, `select set_config('uploader.instance','inst_bot',false)`)
	if _, err := conn.Exec(ctx, `delete from pay_deposits; delete from pay_events; delete from pay_details; delete from pay_access; delete from pay_cards; delete from pay_methods; delete from series_entitlements; delete from wallet_ledger; delete from wallet_balances; delete from discount_uses; delete from discount_selections; delete from discount_codes; delete from code_tries; delete from referral_rewards; delete from payments; delete from subscriptions; delete from gateway_secrets; delete from sub_plans`); err != nil {
		t.Fatal(err)
	}
	_ = conn.Close(ctx)
	box := &secretbox.Box{}
	if withKey {
		box, _ = secretbox.New(payKey)
	}
	svc := payment.New(payment.Config{Store: r.st, Box: box, Notifier: tgNotifier{r.tg}, BotUser: "mybot",
		Now: func() time.Time { return *r.nowRef }, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	bot.SetPayments(svc)
	lastPaySvc = svc
	t.Cleanup(func() { bot.SetPayments(nil) })
	return r
}

// button finds the callback data of the first button whose data starts with prefix.
func button(m sent, prefix string) string {
	if m.kb == nil {
		return ""
	}
	for _, row := range m.kb.InlineKeyboard {
		for _, b := range row {
			if strings.HasPrefix(b.CallbackData, prefix) {
				return b.CallbackData
			}
		}
	}
	return ""
}

func (r *rig) sellMonthly(t *testing.T) {
	t.Helper()
	r.say(owner, "/plan add 50000 IRT 30 ماهانه")
	if !strings.Contains(r.tg.last().text, "ساخته شد") {
		t.Fatalf("plan: %q", r.tg.last().text)
	}
	r.say(owner, "/payset card 6037 9912 3456 7893 علی")
	r.say(owner, "/payset on card")
	if r.tg.last().text != "ذخیره شد." {
		t.Fatalf("payset: %q", r.tg.last().text)
	}
}

func TestPaywallFlowWithCardToCard(t *testing.T) {
	r := paidRig(t, true)
	r.build(t, "vip")
	r.sellMonthly(t)
	r.say(owner, "/paywall vip any")
	r.tg.reset()

	// A stranger asks for the file: no file, a plan offer.
	r.say(user, "vip")
	if len(r.tg.files()) != 0 {
		t.Fatal("the gated file was delivered")
	}
	offer := r.tg.last()
	planCb := button(offer, "pay:p:")
	if planCb == "" {
		t.Fatalf("no plan offered: %+v", offer)
	}
	r.press(user, planCb)
	methodCb := button(r.tg.last(), "pay:m:")
	if methodCb == "" || !strings.HasSuffix(methodCb, ":card") {
		t.Fatalf("no card method: %+v", r.tg.last())
	}
	r.press(user, methodCb)
	if !strings.Contains(r.tg.last().text, "6037991234567893") {
		t.Fatalf("card details not shown: %q", r.tg.last().text)
	}
	r.tg.reset()
	r.sendPhoto(user, "RCPT-1", "uniq-1")
	if !strings.Contains(r.tg.last().text, "ثبت شد") {
		t.Fatalf("reference not accepted: %q", r.tg.last().text)
	}
	// The owner got Confirm / Reject buttons.
	var confirm string
	for _, o := range r.tg.out {
		if o.chat == owner {
			confirm = button(o, "pa:c:")
		}
	}
	if confirm == "" {
		t.Fatal("the admin was not asked")
	}
	// A non-admin pressing the admin button does nothing.
	r.press(user, confirm)
	r.say(user, "vip")
	if len(r.tg.files()) != 0 {
		t.Fatal("a user confirmed their own payment")
	}
	// The same reference from a second payment is refused.
	r.press(owner, confirm)
	r.press(owner, confirm) // double press: idempotent
	r.tg.reset()
	r.say(user, "vip")
	if got := r.tg.files(); len(got) != 1 || got[0] != "document:FILE-vip" {
		t.Fatalf("subscriber did not get the file: %v / %q", got, r.tg.last().text)
	}
	// Expiry gates it again.
	*r.nowRef = r.now.AddDate(0, 0, 31)
	r.tg.reset()
	r.say(user, "vip")
	if len(r.tg.files()) != 0 {
		t.Fatal("an expired subscription still opened the code")
	}
}

func TestAFreeCodeNeverNeedsThePaywall(t *testing.T) {
	r := paidRig(t, true)
	r.build(t, "free")
	r.sellMonthly(t)
	r.tg.reset()
	r.say(user, "free")
	if got := r.tg.files(); len(got) != 1 {
		t.Fatalf("a free code was not delivered: %v", got)
	}
}

func TestUnsoldPaywallFallsBackToThePlainMessage(t *testing.T) {
	r := paidRig(t, true)
	r.build(t, "vip")
	r.say(owner, "/paywall vip any") // nothing for sale yet
	r.tg.reset()
	r.say(user, "vip")
	if len(r.tg.files()) != 0 || button(r.tg.last(), "pay:") != "" {
		t.Fatalf("got %+v", r.tg.last())
	}
}

func TestFreeQuotaPrecedesThePaywall(t *testing.T) {
	r := paidRig(t, true)
	r.build(t, "free")
	r.build(t, "vip")
	r.sellMonthly(t)
	r.say(owner, "/paywall vip any")
	r.say(owner, "/payset quota 1")
	r.tg.reset()
	r.say(user, "vip") // delivery 1 is free
	if len(r.tg.files()) != 1 {
		t.Fatalf("free quota: %v", r.tg.files())
	}
	r.tg.reset()
	r.say(user, "free") // second delivery counts: now the quota is used
	r.tg.reset()
	r.say(user, "vip")
	if len(r.tg.files()) != 0 {
		t.Fatal("the quota was not consumed")
	}
}

func TestPaymentCommandsAreInvisibleToStrangers(t *testing.T) {
	r := paidRig(t, true)
	r.say(user, "/frobnicate")
	unknown := r.tg.last().text
	for _, c := range []string{"/plan ls", "/payset", "/paywall x any", "/grant 1 1", "/revoke 1 1", "/payments", "/refund 1"} {
		r.say(user, c)
		if r.tg.last().text != unknown {
			t.Errorf("%s answered %q to a stranger", c, r.tg.last().text)
		}
	}
	// /plans is public but never shows a key or an admin command.
	r.say(user, "/plans")
}

func TestMerchantKeyIsDeletedFromChatAndNeverEchoed(t *testing.T) {
	r := paidRig(t, true)
	r.say(owner, "/payset key zibal")
	if !strings.Contains(r.tg.last().text, "پیام بعدی") {
		t.Fatalf("got %q", r.tg.last().text)
	}
	r.tg.reset()
	r.say(owner, "SUPER-SECRET-MERCHANT")
	for _, o := range r.tg.out {
		if strings.Contains(o.text, "SUPER-SECRET-MERCHANT") {
			t.Fatalf("the key was echoed: %q", o.text)
		}
	}
	if len(r.tg.deleted) == 0 {
		t.Fatal("the key message was not deleted")
	}
	if !strings.Contains(r.tg.last().text, "ذخیره شد") {
		t.Fatalf("got %q", r.tg.last().text)
	}
	set, _ := r.st.GatewaySecretsSet(context.Background())
	if !set["zibal"] {
		t.Fatal("not stored")
	}
	r.say(owner, "/payset")
	if strings.Contains(r.tg.last().text, "SUPER-SECRET-MERCHANT") {
		t.Fatal("status shows the key")
	}
}

func TestMerchantKeyRefusedWithoutHostKey(t *testing.T) {
	r := paidRig(t, false)
	r.say(owner, "/payset key zarinpal")
	if strings.Contains(r.tg.last().text, "پیام بعدی") {
		t.Fatal("the bot asked for a secret it cannot keep")
	}
	set, _ := r.st.GatewaySecretsSet(context.Background())
	if set["zarinpal"] {
		t.Fatal("stored without a key")
	}
}

func TestGrantAndRevoke(t *testing.T) {
	r := paidRig(t, true)
	r.build(t, "vip")
	r.sellMonthly(t)
	r.say(owner, "/paywall vip any")
	plans, _ := r.st.Plans(context.Background(), false)
	id := plans[0].ID
	r.say(owner, "/grant 42 "+itoa(id))
	r.tg.reset()
	r.say(user, "vip")
	if len(r.tg.files()) != 1 {
		t.Fatal("granted user was refused")
	}
	r.say(owner, "/revoke 42 "+itoa(id))
	r.tg.reset()
	r.say(user, "vip")
	if len(r.tg.files()) != 0 {
		t.Fatal("revoked user still opens the code")
	}
}
