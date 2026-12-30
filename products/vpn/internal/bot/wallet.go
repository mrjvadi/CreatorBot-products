package bot

import (
	"strings"

	"github.com/mrjvadi/platform-sdk-go/botkit"

	"github.com/mrjvadi/products/kit/bottext"
	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/sales"
	"github.com/mrjvadi/products/vpn/internal/texts"
)

// onWallet: w:h home  w:t top-up  w:l ledger.
func (b *Bot) onWallet(r req, p []string) {
	if len(p) < 2 {
		b.walletHome(r)
		return
	}
	switch p[1] {
	case "t":
		b.walletTopup(r)
	case "l":
		b.walletLedger(r)
	default:
		b.walletHome(r)
	}
}

func (b *Bot) walletHome(r req) {
	btn := func(key, data string) bottext.Slot { return b.btn(r.ctx, key, data) }
	kb := kbOf("wallet", styled(btn("wallet.topup", "w:t"), botkit.StylePrimary))
	kb.Row(btn("wallet.history", "w:l"))
	kb.Row(btn("nav.home", "h"))
	b.show(r, kb, say("wallet.home"))
}

func (b *Bot) walletTopup(r req) {
	cfg := b.cfgValues(r.ctx)
	cur, err := b.sales.PrimaryCurrency(r.ctx)
	if err != nil {
		b.oops(r, err)
		return
	}
	if err := b.flows.Set(r.ctx, r.user, flowTopup, struct{}{}); err != nil {
		b.oops(r, err)
		return
	}
	parts := []part{say("wallet.topup_ask", "currency", texts.Unit(r.ctx, cur))}
	if cfg.MinTopup > 0 {
		parts = append(parts, say("wallet.min", "amount", texts.Money(r.ctx, cfg.MinTopup, cur)))
	}
	b.show(r, b.backKb(r.ctx, "topup", "w:h"), parts...)
}

func (b *Bot) walletLedger(r req) {
	rows, err := b.st.WalletLedger(r.ctx, r.user, "", 0, 10)
	if err != nil {
		b.oops(r, err)
		return
	}
	kb := b.backKb(r.ctx, "ledger", "w:h")
	if len(rows) == 0 {
		b.show(r, b.backKb(r.ctx, "", "w:h"), say("wallet.no_ledger"))
		return
	}
	var sb strings.Builder
	for _, x := range rows {
		sign := "+"
		if x.Delta < 0 {
			sign = "−"
		}
		amt := x.Delta
		if amt < 0 {
			amt = -amt
		}
		sb.WriteString("\n" + lang.T(r.ctx, "ledger.line", kitlang.V{"at": lang.Printer(r.ctx).ShortDateTime(x.At), "sign": sign,
			"amount": texts.Money(r.ctx, amt, x.Currency), "reason": texts.Esc(sales.LedgerLabel(r.ctx, x.Reason, x.Ref)),
			"balance": texts.Money(r.ctx, x.BalanceAfter, x.Currency)}))
	}
	b.show(r, kb, say("wallet.ledger"), part{raw: sb.String()})
}
