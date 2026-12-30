// Package botcopy declares every text and button a person using an uploader bot
// sees, and builds the kit/bottext Book they are sent through. Admin screens
// are not here.
package botcopy

import "github.com/mrjvadi/products/kit/bottext"

// The groups of the panel, in its order.
const (
	groupStart    = "شروع"
	groupDelivery = "دریافت فایل"
	groupToast    = "پیام‌های کوتاه"
	groupBrowse   = "جستجو و پوشه‌ها"
	groupUpload   = "ارسال فایل کاربران"
	groupPay      = "اشتراک و پرداخت"
	groupWallet   = "کیف پول"
	groupSeries   = "مجموعه‌ها"
)

// toastMax is what a callback answer can hold.
const toastMax = 200

func msg(group, key, title, when, def string, vars ...bottext.Var) bottext.Text {
	return bottext.Text{Key: key, Group: group, Title: title, When: when, Default: def, Vars: vars}
}

// toast is a short answer to a button press: plain words, no styles.
func toast(key, title, when, def string, vars ...bottext.Var) bottext.Text {
	t := msg(groupToast, key, title, when, def, vars...)
	t.Max, t.NoGlobals = toastMax, true
	return t
}

func require(t bottext.Text, names ...string) bottext.Text {
	t.Required = names
	return t
}

func words(name, label, sample string, limit int) bottext.Var {
	return bottext.Var{Name: name, Label: label, Sample: sample, Kind: bottext.KindText, Max: limit}
}

// line is a whole line the bot writes itself (it may hold a link).
func line(name, label, sample string, limit int) bottext.Var {
	v := words(name, label, sample, limit)
	v.Clickable = true
	return v
}

func money(name, label, sample string) bottext.Var {
	return bottext.Var{Name: name, Label: label, Sample: sample, Kind: bottext.KindMoney}
}

func number(name, label, sample string) bottext.Var {
	return bottext.Var{Name: name, Label: label, Sample: sample, Kind: bottext.KindNumber}
}

func date(name, label, sample string) bottext.Var {
	return bottext.Var{Name: name, Label: label, Sample: sample, Kind: bottext.KindDate}
}

func exact(name, label, sample string, limit int) bottext.Var {
	return bottext.Var{Name: name, Label: label, Sample: sample, Kind: bottext.KindCode, Max: limit}
}

// Registry is everything the uploader declares.
func Registry() bottext.Registry {
	var texts []bottext.Text
	for _, group := range [][]bottext.Text{
		startTexts(), deliveryTexts(), guardianTexts(), toastTexts(), browseTexts(), uploadTexts(), payTexts(), walletTexts(), seriesTexts(), linkTexts(),
	} {
		texts = append(texts, group...)
	}
	return bottext.Registry{Texts: texts, Screens: screens(), Start: "welcome", Globals: bottext.UserVars()}
}
