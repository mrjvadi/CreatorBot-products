package code

import (
	"fmt"
	"strings"
	"time"
)

// This file is the pure half of delivery rendering (Lane B of PARITY.md):
// given a code and the instance's delivery settings, decide which Telegram
// messages to send, grouped how, with which captions, entities, covers and
// protection. Nothing here talks to Telegram or a database, so the rules
// (album grouping, caption limits, the signature) are tested without either.

// DeliverySettings are the instance-wide options that shape how files are
// delivered. They live in the settings table; the store reads and writes them
// as one validated unit.
type DeliverySettings struct {
	// Signature is appended to the last caption of every delivery when
	// SignatureOn. Placeholders: {code} {count} {downloads}.
	Signature   string
	SignatureOn bool

	// RemoveLinks strips links and @mentions from captions when a file is
	// uploaded (P-41).
	RemoveLinks bool

	// DefaultProtect and DefaultAutoDeleteSeconds are what a NEW code starts with
	// (P-42, P-43). Existing codes are never touched.
	DefaultProtect           bool
	DefaultAutoDeleteSeconds int

	// WarnText is the notice sent before auto-delete; empty means the default
	// text. Placeholders: {time} {sec} {min}. WarnOff sends no notice at all;
	// WarnKeep leaves the notice in the chat when the files are deleted.
	WarnText string
	WarnOff  bool
	WarnKeep bool
}

// Limits on the free-text settings. Generous for a caption, small enough that
// a bad paste cannot fill a settings row.
const (
	MaxSignatureLen = 500
	MaxWarnTextLen  = 500

	// MaxCaptionUnits is Telegram's caption limit, counted in UTF-16 code
	// units after entity parsing.
	MaxCaptionUnits = 1024
)

// DefaultWarnText is what the notice says when the renter wrote nothing.
const DefaultWarnText = "⚠️ این فایل‌ها {time} دیگر به‌صورت خودکار پاک می‌شوند. اگر لازمشان دارید، الان ذخیره کنید."

// Validate checks the settings can be stored and used.
func (s DeliverySettings) Validate() error {
	switch {
	case utf16Len(s.Signature) > MaxSignatureLen:
		return fmt.Errorf("code: the signature is longer than %d characters", MaxSignatureLen)
	case utf16Len(s.WarnText) > MaxWarnTextLen:
		return fmt.Errorf("code: the warning text is longer than %d characters", MaxWarnTextLen)
	case s.DefaultAutoDeleteSeconds < 0:
		return fmt.Errorf("code: the default auto-delete cannot be negative")
	case s.DefaultAutoDeleteSeconds > MaxAutoDeleteSeconds:
		return fmt.Errorf("code: the default auto-delete cannot exceed 48 hours (Telegram's limit for a bot deleting its own messages)")
	}
	return nil
}

// ApplyDefaults gives a NEW code the instance's defaults. A value the code
// already carries (an explicit auto-delete) wins over the default.
func (s DeliverySettings) ApplyDefaults(c Code) Code {
	if s.DefaultProtect {
		c.ProtectContent = true
	}
	if s.DefaultAutoDeleteSeconds > 0 && c.Gates.AutoDeleteAfter == 0 {
		c.Gates.AutoDeleteAfter = time.Duration(s.DefaultAutoDeleteSeconds) * time.Second
	}
	return c
}

// WarnMessage is the notice text for an auto-delete after d. human is the
// delay in words ("5 دقیقه"), supplied by the caller because the wording is
// the bot's.
func (s DeliverySettings) WarnMessage(d time.Duration, human string) string {
	text := strings.TrimSpace(s.WarnText)
	if text == "" {
		text = DefaultWarnText
	}
	sec := int(d / time.Second)
	return strings.NewReplacer(
		"{time}", human,
		"{sec}", fmt.Sprint(sec),
		"{min}", fmt.Sprint((sec+59)/60),
	).Replace(text)
}

// ── planning ───────────────────────────────────────────────────────────────

// PlanItem is one item as it will be sent.
type PlanItem struct {
	// Src is the stored item, kept so a fallback (Lane G) can address it.
	Src Item

	Kind    Kind
	FileID  string
	Caption string

	// Entities is the caption's formatting; empty means plain text.
	Entities []Entity

	// CaptionAbove is set only for kinds Telegram accepts it on.
	CaptionAbove bool

	// Cover is a video's cover file_id; set only for a video, and only when
	// the cover belongs to the running token.
	Cover string

	// Link is the address and button of a link item.
	Link Link
}

// Plan is one Telegram request: a single message or an album of 2..10.
type Plan struct {
	Album bool
	Items []PlanItem
}

// Rendered is everything one delivery sends.
type Rendered struct {
	Plans []Plan

	// Trailer is a follow-up text message. It carries the signature when the
	// last item cannot hold it (a sticker has no caption; a long caption would
	// overflow Telegram's limit), so the signature is never silently lost.
	Trailer string

	// Protect is protect_content for every request.
	Protect bool
}

// RenderInput is what Render needs.
type RenderInput struct {
	Code     Code
	Settings DeliverySettings

	// Fingerprint is the running token's; a cover uploaded under another
	// token is left out (UP-05) rather than failing the whole delivery.
	Fingerprint string

	// Downloads is the code's total deliveries so far, for {downloads}.
	Downloads int

	// NoSignature renders without the signature (a preview in a channel).
	NoSignature bool
}

// maxAlbum is Telegram's album size.
const maxAlbum = 10

// Render plans one delivery.
//
// Grouping follows sendMediaGroup (BOTAPI_FACTS.md): consecutive items of a
// compatible class share an album of at most 10; photos and videos mix,
// documents group only with documents, audio only with audio; voice, sticker,
// video note and animation are always sent alone. A run of one is a single
// message. Order is the code's order and is never rearranged.
func Render(in RenderInput) Rendered {
	out := Rendered{Protect: in.Code.ProtectContent}
	items := make([]PlanItem, 0, len(in.Code.Items))
	for _, it := range in.Code.Items {
		items = append(items, planItem(it, in.Fingerprint))
	}

	if sig := signatureFor(in); sig != "" && len(items) > 0 {
		last := &items[len(items)-1]
		if canCaption(last.Kind) {
			if joined := joinCaption(last.Caption, sig); utf16Len(joined) <= MaxCaptionUnits {
				last.Caption = joined
			} else {
				out.Trailer = sig
			}
		} else {
			out.Trailer = sig
		}
	}

	for i := 0; i < len(items); {
		class := albumClass(items[i].Kind)
		j := i + 1
		if class != "" {
			for j < len(items) && j-i < maxAlbum && albumClass(items[j].Kind) == class {
				j++
			}
		}
		run := items[i:j]
		out.Plans = append(out.Plans, Plan{Album: len(run) > 1, Items: append([]PlanItem(nil), run...)})
		i = j
	}
	return out
}

func planItem(it Item, fingerprint string) PlanItem {
	p := PlanItem{Src: it, Kind: it.Kind, FileID: it.FileID, Link: it.Link}
	p.Caption, p.Entities = clampCaption(it.Caption, it.CaptionEntities)
	p.CaptionAbove = it.CaptionAbove && supportsCaptionAbove(it.Kind)
	if it.Kind == KindVideo && it.Cover.IsSet() && (fingerprint == "" || it.Cover.TokenFingerprint == fingerprint) {
		p.Cover = it.Cover.FileID
	}
	return p
}

func signatureFor(in RenderInput) string {
	if in.NoSignature || !in.Settings.SignatureOn {
		return ""
	}
	sig := strings.TrimSpace(in.Settings.Signature)
	if sig == "" {
		return ""
	}
	return strings.NewReplacer(
		"{code}", string(in.Code.Slug),
		"{count}", fmt.Sprint(len(in.Code.Items)),
		"{downloads}", fmt.Sprint(in.Downloads),
	).Replace(sig)
}

func joinCaption(caption, sig string) string {
	if caption == "" {
		return sig
	}
	return caption + "\n\n" + sig
}

// albumClass names what an item may share an album with; "" means it cannot
// be in an album.
func albumClass(k Kind) string {
	switch k {
	case KindPhoto, KindVideo:
		return "visual"
	case KindDocument:
		return "document"
	case KindAudio:
		return "audio"
	}
	return ""
}

// canCaption reports whether Telegram accepts a caption on the kind.
func canCaption(k Kind) bool {
	return k != KindSticker && k != KindVideoNote && k != KindRef && k != KindLink
}

// SupportsCaptionAbove reports whether show_caption_above_media is accepted
// on the kind (BOTAPI_FACTS.md: not on documents or audio).
func SupportsCaptionAbove(k Kind) bool { return supportsCaptionAbove(k) }

func supportsCaptionAbove(k Kind) bool {
	return k == KindPhoto || k == KindVideo || k == KindAnimation
}

// clampCaption keeps a caption within Telegram's limit, dropping the entities
// that no longer fit.
func clampCaption(caption string, ents []Entity) (string, []Entity) {
	if utf16Len(caption) > MaxCaptionUnits {
		caption = truncateUTF16(caption, MaxCaptionUnits)
	}
	n := utf16Len(caption)
	var out []Entity
	for _, e := range ents {
		if e.Offset >= n {
			continue
		}
		if e.Offset+e.Length > n {
			e.Length = n - e.Offset
		}
		if e.Length > 0 {
			out = append(out, e)
		}
	}
	return caption, out
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

func truncateUTF16(s string, units int) string {
	n := 0
	for i, r := range s {
		w := 1
		if r >= 0x10000 {
			w = 2
		}
		if n+w > units {
			return s[:i]
		}
		n += w
	}
	return s
}
