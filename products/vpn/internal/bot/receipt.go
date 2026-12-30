package bot

import (
	"errors"
	"strings"

	"github.com/mrjvadi/platform-sdk-go/botkit"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/paymsg"
	"github.com/mrjvadi/products/vpn/internal/sales"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/texts"
)

// flowProof holds a picture sent outside the payment step until the question
// about it is answered.
const flowProof = "proof"

func (b *Bot) proofOf(m *tg.Message, fileID, uniqueID, kind string) paymsg.Proof {
	return paymsg.Proof{MessageID: m.MessageID, FileID: fileID, UniqueID: uniqueID, Kind: kind, Album: m.MediaGroupID}
}

// onReceipt takes a picture. In the payment step (the card screen is open) it
// is that payment's receipt. Anywhere else the payer is asked first, so an
// unrelated picture never reaches the admins.
func (b *Bot) onReceipt(r req, proof paymsg.Proof) {
	if b.albums.Taken(r.user, proof.Album) {
		return
	}
	if id, ok := b.paymentStep(r); ok {
		proof.PaymentID = id
		b.albums.Take(r.user, proof.Album)
		b.submitReceipt(r, proof)
		return
	}
	p, err := b.st.AwaitingProof(r.ctx, r.user, b.now().Add(-paymsg.ProofWindow))
	if errors.Is(err, store.ErrNotFound) {
		b.albums.Take(r.user, proof.Album)
		b.show(r, b.homeKb(r.ctx, ""), say("receipt.none"))
		return
	}
	if err != nil {
		b.oops(r, err)
		return
	}
	proof.PaymentID = p.ID
	if err := b.proofs.Set(r.ctx, r.user, flowProof, proof); err != nil {
		b.oops(r, err)
		return
	}
	b.albums.Take(r.user, proof.Album)
	kb := kbOf("receipt_ask", styled(b.btn(r.ctx, "receipt.yes", "rp:y:"+proof.Arg()), botkit.StyleSuccess))
	kb.Row(b.btn(r.ctx, "receipt.no", "rp:n:"+proof.Arg()))
	b.show(r, kb, say("receipt.ask", "payment", p.Code, "amount", texts.Money(r.ctx, p.Amount, p.Currency)))
}

// paymentStep is the payment whose card screen is open and still unproven.
func (b *Bot) paymentStep(r req) (int64, bool) {
	f, err := b.flows.Get(r.ctx, r.user)
	var id int64
	if err != nil || f.Name != flowReceipt || f.Decode(&id) != nil {
		return 0, false
	}
	p, err := b.st.Payment(r.ctx, id)
	return id, err == nil && p.UserID == r.user && p.Status == store.PayPending && p.ReceiptFile == ""
}

// onProofAnswer is «rp:y|n:<payment>:<message>», or «rp:r»: «I do have a
// receipt».
func (b *Bot) onProofAnswer(r req, p []string) {
	if len(p) > 1 && p[1] == "r" {
		if err := b.st.AskProofAgain(r.ctx, r.user); err != nil {
			b.log.Warn("ask proof again", "user", r.user, "err", err)
		}
		b.show(r, b.homeKb(r.ctx, "receipt_send"), say("receipt.send"))
		return
	}
	var held paymsg.Proof
	f, err := b.proofs.Get(r.ctx, r.user)
	if len(p) != 4 || err != nil || f.Decode(&held) != nil || !held.Answers(strings.Join(p[2:], ":")) {
		// the question is old: a newer one took its place, or time ran out
		b.show(r, b.homeKb(r.ctx, "receipt_send"), say("receipt.send"))
		return
	}
	_ = b.proofs.Clear(r.ctx, r.user)
	if p[1] == "y" {
		b.submitReceipt(r, held)
		return
	}
	if err := b.st.DeclineProof(r.ctx, r.user); err != nil {
		b.log.Warn("decline proof", "user", r.user, "err", err)
	}
	kb := kbOf("receipt_declined", b.btn(r.ctx, "receipt.have", "rp:r"))
	kb.Row(b.btn(r.ctx, "nav.home", "h"))
	b.show(r, kb, say("receipt.declined", "payment", b.st.PaymentCode(held.PaymentID)))
}

// submitReceipt sends the picture to the admins and keeps the payer's
// «waiting» message, so the decision can edit it.
func (b *Bot) submitReceipt(r req, proof paymsg.Proof) {
	pay, err := b.sales.SubmitReceipt(r.ctx, proof.PaymentID, r.user, proof.FileID, proof.UniqueID, proof.Kind)
	switch {
	case errors.Is(err, sales.ErrDuplicate):
		b.show(r, nil, say("receipt.duplicate"))
		return
	case errors.Is(err, sales.ErrNotYours):
		b.show(r, b.homeKb(r.ctx, ""), say("pay.closed"))
		return
	case err != nil:
		b.oops(r, err)
		return
	}
	_ = b.flows.Clear(r.ctx, r.user)
	b.receiptReceived(r.ctx, r.chat, r.msg, pay)
}
