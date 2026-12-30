package bot

import (
	"context"
	"errors"
	"strconv"

	"github.com/mrjvadi/platform-sdk-go/tg"
	"github.com/mrjvadi/products/kit/bottext"

	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/payment"
	"github.com/mrjvadi/products/uploader/internal/texts"
)

// The proof of a manual payment: where to pay is shown, then a receipt photo or
// a transaction hash is waited for.

// inPayRef is the manual payment's last step: the payer answers the
// instructions. Card-to-card is proved by a PHOTO of the receipt; TON and TRON
// by the transaction hash as text.
var inPayRef = RegisterInput("pay_ref_in", InputSpec{
	Show: showPayRef,
	Handle: func(ctx context.Context, b *Bot, in InputCtx) InputResult {
		svc := paySvc()
		id, err := strconv.ParseInt(in.Data["pay"], 10, 64)
		if svc == nil || err != nil {
			return InputResult{Err: b.words.HTML(ctx, in.Chat, texts.KeyTryLater, nil)}
		}
		var res InputResult
		if pay.Method(in.Data["m"]) == pay.Card {
			fileID, unique, kind, ok := receiptOf(in.Msg)
			if !ok {
				return InputResult{Err: b.words.HTML(ctx, in.Chat, "pay.need_receipt", nil)}
			}
			b.albums.Take(in.User, in.Msg.MediaGroupID) // the rest of an album is not asked about
			_, err = svc.SubmitReceipt(ctx, id, in.User, fileID, unique, kind)
			res = b.payRefResult(ctx, in.Chat, err)
			res.KeepReply = true // the payer's proof stays in their chat
		} else {
			if in.Text == "" {
				return InputResult{Err: b.words.HTML(ctx, in.Chat, "pay.need_hash", nil)}
			}
			_, err = svc.Submit(ctx, id, in.User, in.Text)
			res = b.payRefResult(ctx, in.Chat, err)
		}
		if err == nil {
			// The decision will edit this very message (the one that now says
			// «waiting for approval»).
			svc.TrackUserMessage(ctx, id, in.Chat, in.MenuMsg)
		}
		return res
	}})

// receiptOf picks the receipt out of a message: the largest photo size, or a
// document (a picture sent "as a file"). ok is false for text and anything else.
func receiptOf(m *tg.Message) (fileID, unique, kind string, ok bool) {
	if m == nil {
		return "", "", "", false
	}
	if n := len(m.Photo); n > 0 {
		best := m.Photo[n-1] // sizes are listed smallest first: the last is the largest
		if best.FileID != "" && best.FileUniqueID != "" {
			return best.FileID, best.FileUniqueID, "photo", true
		}
	}
	if d := m.Document; d != nil && d.FileID != "" && d.FileUniqueID != "" {
		return d.FileID, d.FileUniqueID, "document", true
	}
	return "", "", "", false
}

// payProofProblem is the text of a proof that was not accepted.
func (b *Bot) payProofProblem(err error) string {
	switch {
	case errors.Is(err, payment.ErrDuplicateRef):
		return "pay.duplicate_ref"
	case errors.Is(err, payment.ErrReceiptRequired):
		return "pay.need_receipt"
	case errors.Is(err, pay.ErrInvalid):
		return "pay.bad_ref"
	}
	b.log.Warn("submit payment proof", "err", err)
	return texts.KeyTryLater
}

// payProofDone draws the end of the step: recorded, or the payment is no longer
// open.
func (b *Bot) payProofDone(ctx context.Context, chat, edit int64, recorded bool) {
	if recorded {
		b.say(ctx, chat, edit, "pay.submitted", nil, rowsKB(b.userHomeRow(ctx)), "")
		return
	}
	b.say(ctx, chat, edit, "pay.closed", nil, rowsKB([]ui.Btn{ui.Cb(b.label(ctx, "btn.plans"), "pay:l")}), "")
}

// payRefResult maps what Submit/SubmitReceipt said to what the payer sees.
func (b *Bot) payRefResult(ctx context.Context, chat int64, err error) InputResult {
	if err == nil || errors.Is(err, payment.ErrNotFound) {
		recorded := err == nil
		return InputResult{Show: func(ctx context.Context, b *Bot, chat, menu int64) { b.payProofDone(ctx, chat, menu, recorded) }}
	}
	return InputResult{Err: b.words.HTML(ctx, chat, b.payProofProblem(err), nil)}
}

// showPayRef is the instructions of a manual payment: where to pay, the exact
// amount, and what to send afterwards. note is the problem with the last answer.
func showPayRef(ctx context.Context, b *Bot, chat, edit int64, d map[string]string, note string) int64 {
	key, vals := "pay.card", bottext.Values{"amount": d["amt"], "card": d["card"]}
	var copies []ui.Btn
	switch pay.Method(d["m"]) {
	case pay.TONWal:
		key, vals = "pay.ton", bottext.Values{"amount": d["amt"], "address": d["ton"], "comment": d["comment"]}
		copies = []ui.Btn{ui.CopyBtn(b.label(ctx, "btn.copy_address"), d["ton"]).Styled(ui.StylePrimary), ui.CopyBtn(b.label(ctx, "btn.copy_comment"), d["comment"])}
	case pay.TRONWal:
		key, vals = "pay.tron", bottext.Values{"amount": d["amt"], "address": d["tron"]}
		copies = []ui.Btn{ui.CopyBtn(b.label(ctx, "btn.copy_address"), d["tron"]).Styled(ui.StylePrimary)}
	default:
		if d["holder"] != "" {
			vals["holder"] = "به نام: " + d["holder"]
		}
		copies = []ui.Btn{ui.CopyBtn(b.label(ctx, "btn.copy_card"), d["card"]).Styled(ui.StylePrimary)}
	}
	cancel := []ui.Btn{ui.Cb(b.label(ctx, "btn.cancel"), ui.InputCancel)}
	return b.say(ctx, chat, edit, key, vals, rowsKB(copies, cancel), note)
}
