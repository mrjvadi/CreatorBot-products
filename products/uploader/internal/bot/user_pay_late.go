package bot

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/mrjvadi/platform-sdk-go/tg"
	"github.com/mrjvadi/products/kit/bottext"
	"github.com/mrjvadi/products/kit/paymsg"

	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/payment"
)

// A receipt or a hash sent outside the payment step: the step is forgotten
// after some minutes, but money already sent must reach the admins. The payer
// is asked first, so an unrelated picture never becomes a claim.

// pendingLateProof keeps what was sent until the question is answered. It takes
// no message itself: whatever else is sent is handled as always.
var pendingLateProof = RegisterPending("pay_late", func(context.Context, *Bot, *tg.Message, pendingState) bool { return false })

// lateProof asks whether a stray photo or hash is the proof of an open payment.
func (b *Bot) lateProof(ctx context.Context, m *tg.Message, text string) bool {
	svc := paySvc()
	if svc == nil {
		return false
	}
	_, _, _, photo := receiptOf(m)
	if !photo && !payment.LooksLikeHash(text) {
		return false
	}
	user := m.From.ID
	if b.albums.Taken(user, m.MediaGroupID) { // an album is one question
		return true
	}
	p, err := svc.AwaitingProof(ctx, user, photo)
	if err != nil {
		if !errors.Is(err, payment.ErrNotFound) {
			b.log.Warn("late payment proof", "user", user, "err", err)
		}
		return false
	}
	proof := lateProofOf(p.ID, m, text)
	b.albums.Take(user, m.MediaGroupID)
	b.setPending(ctx, user, lateProofState(proof))
	id := svc.Code(p.ID)
	kb := rowsKB([]ui.Btn{ui.Cb(b.label(ctx, "btn.proof_yes"), "pay:ly:"+proof.Arg()).Styled(ui.StyleSuccess),
		ui.Cb(b.label(ctx, "btn.proof_no"), "pay:ln:"+proof.Arg())})
	b.say(ctx, m.Chat.ID, 0, "pay.proof_ask", bottext.Values{"id": id, "amount": payment.Money(p.AmountMinor, p.Currency)}, kb, "")
	return true
}

func lateProofOf(payID int64, m *tg.Message, text string) paymsg.Proof {
	fileID, unique, kind, _ := receiptOf(m)
	return paymsg.Proof{PaymentID: payID, MessageID: m.MessageID, FileID: fileID, UniqueID: unique, Kind: kind,
		Hash: strings.TrimSpace(text), Album: m.MediaGroupID}
}

func lateProofState(p paymsg.Proof) pendingState {
	st := pendingState{kind: pendingLateProof}
	for k, v := range p.Map() {
		st = st.With(k, v)
	}
	return st
}

// lateProofAnswer is «yes», «no» or, after a no, «I do have a receipt».
func (b *Bot) lateProofAnswer(ctx context.Context, svc *payment.Service, c CallbackCtx, verb, arg string) CallbackAnswer {
	home := rowsKB(b.userHomeRow(ctx))
	if verb == "lr" {
		if err := svc.AskProofAgain(ctx, c.User); err != nil {
			b.log.Warn("ask proof again", "user", c.User, "err", err)
		}
		b.say(ctx, c.Chat, c.MessageID, "pay.proof_send", nil, home, "")
		return CallbackAnswer{}
	}
	st, ok := b.pendingFor(ctx, c.User)
	proof := paymsg.ProofFrom(st.Map())
	if !ok || st.kind != pendingLateProof || !proof.Answers(arg) {
		// the question is old: a newer one took its place, or time ran out
		b.say(ctx, c.Chat, c.MessageID, "pay.proof_send", nil, home, "")
		return CallbackAnswer{}
	}
	b.clearPending(ctx, c.User)
	if verb == "ly" {
		b.submitLateProof(ctx, svc, c, proof)
		return CallbackAnswer{}
	}
	if err := svc.DeclineProof(ctx, c.User); err != nil {
		b.log.Warn("decline proof", "user", c.User, "err", err)
	}
	kb := rowsKB([]ui.Btn{ui.Cb(b.label(ctx, "btn.proof_have"), "pay:lr")}, b.userHomeRow(ctx))
	b.say(ctx, c.Chat, c.MessageID, "pay.proof_declined", bottext.Values{"id": strconv.FormatInt(proof.PaymentID, 10)}, kb, "")
	return CallbackAnswer{}
}

func (b *Bot) submitLateProof(ctx context.Context, svc *payment.Service, c CallbackCtx, p paymsg.Proof) {
	var err error
	id := p.PaymentID
	if p.FileID != "" {
		_, err = svc.SubmitReceipt(ctx, id, c.User, p.FileID, p.UniqueID, p.Kind)
	} else {
		_, err = svc.Submit(ctx, id, c.User, p.Hash)
	}
	switch {
	case errors.Is(err, payment.ErrNotFound):
		b.payProofDone(ctx, c.Chat, c.MessageID, false)
	case err != nil:
		b.say(ctx, c.Chat, c.MessageID, b.payProofProblem(err), nil, rowsKB(b.userHomeRow(ctx)), "")
	default:
		svc.TrackUserMessage(ctx, id, c.Chat, c.MessageID)
		b.payProofDone(ctx, c.Chat, c.MessageID, true)
	}
}
