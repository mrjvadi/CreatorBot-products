package ui

import (
	"strconv"
)

// Navigation texts, from rules/22 section 4.
const (
	TextBack   = "↩️ بازگشت"
	TextHome   = "🏠 منوی اصلی"
	TextCancel = "↩️ لغو"
	TextNo     = "انصراف"

	// TextOn and TextOff are the two states a toggle button shows.
	TextOn  = "روشن"
	TextOff = "خاموش"

	// CancelledText is what «انصراف» says: nothing changed.
	CancelledText = "✅ انصراف داده شد؛ چیزی تغییر نکرد."
)

// Nav is the last row of every screen but the home: «↩️ بازگشت» (one level up,
// data = back) and «🏠 منوی اصلی». back == "" gives only the home button.
func Nav(back string) []Btn {
	if back == "" {
		return []Btn{Cb(TextHome, HomeData)}
	}
	return []Btn{Cb(TextBack, back), Cb(TextHome, HomeData)}
}

// Toggle is a state button: Toggle("🛡", "محافظت", true, d) reads
// «🛡 محافظت: روشن». Pressing it flips the state and edits the same message.
func Toggle(icon, label string, on bool, data string) Btn {
	state := TextOff
	if on {
		state = TextOn
	}
	return Cb(icon+" "+label+": "+state, data)
}

// Value is a button that shows a value and opens a picker or an input:
// Value("🔢", "سقف", "50 دریافت", d) reads «🔢 سقف: 50 دریافت».
func Value(icon, label, value, data string) Btn { return Cb(icon+" "+label+": "+value, data) }

// Chip is a short choice without an icon (a number, a duration). The current
// choice is marked with «✓». Rows of chips may hold three.
func Chip(text string, selected bool, data string) Btn {
	if selected {
		text += " ✓"
	}
	return Cb(text, data)
}

// ChipRows packs chips into rows of at most perRow (1 to 3; anything else
// means 3).
func ChipRows(perRow int, chips ...Btn) [][]Btn {
	if perRow < 1 || perRow > 3 {
		perRow = 3
	}
	var rows [][]Btn
	for i := 0; i < len(chips); i += perRow {
		j := min(i+perRow, len(chips))
		rows = append(rows, chips[i:j])
	}
	return rows
}

// NumberChips are the «1 2 3» buttons under a numbered list: n chips, three
// per row, labelled with the numbers; data(i) is the callback of item i
// (0-based).
func NumberChips(n int, data func(i int) string) [][]Btn {
	chips := make([]Btn, 0, n)
	for i := 0; i < n; i++ {
		chips = append(chips, Cb(strconv.Itoa(i+1), data(i)))
	}
	return ChipRows(3, chips...)
}

// Pager is the «◀ قبلی | بعدی ▶» row for the 0-based page cur of total. The
// callback of page p is prefix+p ("c:l:all:" gives "c:l:all:2"). It returns
// nil when there is nothing to page.
func Pager(cur, total int, prefix string) []Btn {
	if total <= 1 {
		return nil
	}
	var row []Btn
	if cur > 0 {
		row = append(row, Cb("◀ قبلی", prefix+strconv.Itoa(cur-1)))
	}
	if cur < total-1 {
		row = append(row, Cb("بعدی ▶", prefix+strconv.Itoa(cur+1)))
	}
	return row
}

// Pages is the number of pages for n items at perPage (at least 1).
func Pages(n, perPage int) int {
	if perPage < 1 {
		perPage = 1
	}
	return max(1, (n+perPage-1)/perPage)
}

// Clamp keeps a requested 0-based page inside 0..total-1.
func Clamp(page, total int) int {
	return max(0, min(page, total-1))
}

// ConfirmOpts describes a confirmation screen (spec S08b, S21, guide section 5).
type ConfirmOpts struct {
	Icon, Title string
	BodyHTML    string // what will happen, HTML (use Esc/Code)
	Hint        string // plain italic last line, e.g. «این کار برگشت‌پذیر نیست.»
	Yes         Btn    // the coloured button; build it with Danger or Success
	NoData      string // where «انصراف» goes (usually the screen it came from)
}

// Confirm is the confirmation screen: title, what happens, then one row with
// the coloured yes button and «انصراف». Cancelling should answer with
// CancelledText.
func Confirm(o ConfirmOpts) Screen {
	p := NewPage(o.Icon, o.Title)
	if o.BodyHTML != "" {
		p.Blank().Line(o.BodyHTML)
	}
	if o.Hint != "" {
		p.Hint(o.Hint)
	}
	no := o.NoData
	if no == "" {
		no = HomeData
	}
	return p.Screen([]Btn{o.Yes, Cb(TextNo, no)})
}

// ConfirmDanger is Confirm with a red yes button (delete, stop, turn off).
func ConfirmDanger(icon, title, bodyHTML, hint, yesText, yesData, noData string) Screen {
	return Confirm(ConfirmOpts{Icon: icon, Title: title, BodyHTML: bodyHTML, Hint: hint, Yes: Danger(yesText, yesData), NoData: noData})
}

// ConfirmSuccess is Confirm with a green yes button (send, save, create).
func ConfirmSuccess(icon, title, bodyHTML, hint, yesText, yesData, noData string) Screen {
	return Confirm(ConfirmOpts{Icon: icon, Title: title, BodyHTML: bodyHTML, Hint: hint, Yes: Success(yesText, yesData), NoData: noData})
}

// Prompt is the screen that asks for a typed answer (spec section 4): title,
// one sentence, an example in <code>, and «↩️ لغو». line is plain text; example
// may be empty. cancelData is where cancelling goes; for a typed input use
// InputCancel (package bot's AskInput wires it up).
func Prompt(title, line, example, cancelData string) Screen {
	return PromptIcon("✏️", title, line, example, cancelData)
}

// PromptIcon is Prompt with a chosen icon («➕», «🔍»).
func PromptIcon(icon, title, line, example, cancelData string) Screen {
	p := NewPage(icon, title).Blank().Text(line)
	if example != "" {
		p.Line("مثال: " + Code(example))
	}
	if cancelData == "" {
		cancelData = InputCancel
	}
	return p.Screen([]Btn{Cb(TextCancel, cancelData)})
}

// InputCancel is the callback of the cancel button of a typed input. Package
// bot registers the "in:" route: it drops the pending input and returns to the
// screen the input was opened from.
const InputCancel = "in:c"

// Stale answers a button whose screen no longer exists (spec S03).
const (
	StaleToast = "این دکمه قدیمی است. منو را دوباره باز کنید."
	// ExpiredText is E16: a confirmation whose time is over.
	ExpiredText = "⚠️ این درخواست منقضی شده. از اول شروع کنید."
)
