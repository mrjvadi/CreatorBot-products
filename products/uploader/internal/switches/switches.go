// Package switches is every capability of the uploader that can be switched on
// and off (kit/features). A switch nobody has touched leaves the bot as it was
// before there were switches; a capability that already had a setting is kept in
// that very row. What belongs to each switch is in surfaces.go.
package switches

import (
	"context"
	"log/slog"

	"github.com/mrjvadi/products/kit/features"
	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/kit/referral"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/grouping"
	"github.com/mrjvadi/products/uploader/internal/lang"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/texts"
	"github.com/mrjvadi/products/uploader/internal/upload"
)

// The feature keys.
const (
	Bot           = "bot"
	Welcome       = "welcome"
	Help          = "help"
	Menu          = "menu"
	Codes         = "codes"
	CodeLimits    = "code_limits"
	Password      = "password"
	CodeLinks     = "code_links"
	Folders       = "folders"
	Series        = "series"
	Intake        = "intake"
	AutoGroup     = "auto_group"
	UserUploads   = "user_uploads"
	AutoDelete    = "auto_delete"
	WarnNotice    = "warn_notice"
	Protect       = "protect"
	Signature     = "signature"
	RemoveLinks   = "remove_links"
	Preview       = "preview"
	Cover         = "cover"
	Search        = "search"
	InlineSearch  = "inline_search"
	Lists         = "lists"
	Likes         = "likes"
	FileReport    = "file_report"
	Resend        = "resend"
	DownloadCount = "download_count"
	RateLimit     = "rate_limit"
	Lock          = "lock"
	JoinRequests  = "join_requests"
	LeaveNotice   = "leave_notice"
	Guardian      = "guardian"
	MemberBot     = "member_bot"
	Sales         = "sales"
	Paywall       = "paywall"
	Wallet        = "wallet"
	UserMessage   = "user_message"
	Bans          = "bans"
	Stats         = "stats"
	BulkTools     = "bulk_tools"
	Backup        = "backup"
	Storage       = "storage"
	SharedArchive = "shared_archive"
	PromoAds      = "promo_ads"
	LockLimits    = "lock_limits"
	Reports       = "reports"
	ReportView    = "report_view"
	ReportShare   = "report_share"
	Discounts     = "discounts"
	Referral      = "referral"
	Broadcast     = "broadcast"
	AdSightings   = "ad_sightings"
)

// SettingPaused is the row that holds the pause of the whole bot.
const SettingPaused = "bot.paused"

// keyRateKept remembers the throttle delay while the throttle is switched off.
const keyRateKept = "feature.rate_limit.kept"

// keyUploadsOn stands for the upload settings' own switch, which lives in
// their table rather than in a settings row.
const keyUploadsOn = "uploads.on"

// The sections of the panel's page.
const (
	groupCore     = "feature.group.core"
	groupContent  = "feature.group.content"
	groupDelivery = "feature.group.delivery"
	groupLocks    = "feature.group.locks"
	groupSales    = "feature.group.sales"
	groupUsers    = "feature.group.users"
	groupSystem   = "feature.group.system"
)

// feature is one switch, named and explained in internal/lang.
func feature(group, key string, def bool, parent string, backing features.Backing, warn bool) features.Feature {
	f := features.Feature{Key: key, Group: lang.Own.FA(group), Default: def, Parent: parent, Backing: backing,
		Fa: lang.Own.FA("feature." + key), HelpFa: lang.Own.FA("feature." + key + ".help")}
	if warn {
		f.Warn = lang.Own.FA("feature." + key + ".warn")
	}
	return f
}

// Catalogue is every switch, in the order a panel shows them.
var Catalogue = withPayments(features.Catalogue{
	feature(groupCore, Bot, true, "", inverted(SettingPaused), true),
	feature(groupCore, Welcome, true, "", nil, false),
	feature(groupCore, Help, true, "", nil, false),
	feature(groupCore, Menu, false, "", features.Toggle(texts.KeyMenuOn), false),
	feature(groupContent, Codes, true, "", nil, false),
	feature(groupContent, CodeLimits, true, Codes, nil, false),
	feature(groupContent, Password, true, Codes, nil, false),
	feature(groupContent, CodeLinks, true, Codes, nil, false),
	feature(groupContent, Folders, true, "", nil, false),
	feature(groupContent, Series, true, "", nil, false),
	feature(groupContent, Intake, true, Codes, nil, false),
	feature(groupContent, AutoGroup, false, Codes, features.Toggle(grouping.SettingOn), false),
	feature(groupContent, UserUploads, false, "", features.Toggle(keyUploadsOn), false),
	feature(groupDelivery, AutoDelete, true, "", nil, false),
	feature(groupDelivery, WarnNotice, true, "", inverted(store.SettingWarnOff), false),
	feature(groupDelivery, Protect, true, Codes, nil, false),
	feature(groupDelivery, Signature, false, "", features.Toggle(store.SettingSignatureOn), false),
	feature(groupDelivery, RemoveLinks, false, "", features.Toggle(store.SettingRemoveLinks), false),
	feature(groupDelivery, Preview, true, Codes, nil, false),
	feature(groupDelivery, Cover, true, Codes, nil, false),
	feature(groupDelivery, Search, true, "", nil, false),
	feature(groupDelivery, InlineSearch, true, "", features.Toggle(texts.KeyInlineOn), false),
	feature(groupDelivery, Lists, true, "", nil, false),
	feature(groupDelivery, Likes, false, "", features.Toggle(texts.KeyLike), false),
	feature(groupDelivery, FileReport, false, "", features.Toggle(texts.KeyReport), false),
	feature(groupDelivery, Resend, false, "", features.Toggle(texts.KeyResend), false),
	feature(groupDelivery, DownloadCount, false, "", features.Toggle(texts.KeyShowCount), false),
	feature(groupDelivery, RateLimit, true, "", features.Limit(texts.KeySpamDelay, keyRateKept), true),
	feature(groupLocks, Lock, true, "", nil, true),
	feature(groupLocks, JoinRequests, true, Lock, nil, false),
	feature(groupLocks, LeaveNotice, true, Lock, features.Toggle(store.SettingLeaveNotice), false),
	feature(groupLocks, LockLimits, true, "", nil, false),
	feature(groupLocks, Reports, true, "", nil, false),
	feature(groupLocks, ReportView, true, "", nil, false),
	feature(groupLocks, ReportShare, true, "", nil, false),
	feature(groupLocks, Guardian, true, "", nil, true),
	feature(groupLocks, MemberBot, true, Lock, nil, false),
	feature(groupSales, Sales, true, "", nil, true),
	feature(groupSales, Paywall, true, Sales, nil, false),
	feature(groupSales, Wallet, true, "", nil, false),
	{Key: Discounts, Group: lang.Own.FA(groupSales), Fa: "کد تخفیف", HelpFa: "با خاموش کردن، خریدار دیگر کد تخفیف وارد نمی‌کند.",
		Backing: features.Toggle(store.SettingDiscountsOn)},
	{Key: Referral, Group: lang.Own.FA(groupSales), Fa: "دعوت دوستان", HelpFa: "با خاموش کردن، لینک دعوت و پاداش آن کار نمی‌کند.",
		Backing: features.Toggle(referral.KeyOn)},
	{Key: Broadcast, Group: lang.Own.FA(groupUsers), Fa: "پیام همگانی", Default: true,
		HelpFa: "با خاموش کردن، پیام همگانی تازه ساخته نمی‌شود و ارسال در جریان می‌ماند تا دوباره روشن شود."},
	feature(groupUsers, UserMessage, true, "", nil, false),
	feature(groupUsers, Bans, true, "", nil, false),
	feature(groupUsers, Stats, true, "", nil, false),
	feature(groupUsers, BulkTools, true, Codes, nil, false),
	feature(groupSystem, Backup, true, "", nil, false),
	feature(groupSystem, Storage, true, "", nil, false),
	feature(groupSystem, SharedArchive, false, "", features.Toggle(code.SharedArchiveSetting), false),
	feature(groupSystem, PromoAds, true, "", nil, false),
	feature(groupSystem, AdSightings, true, PromoAds, nil, false),
	features.CustomEmoji(lang.Own.FA(groupSystem)),
	features.EmojiLibrary(lang.Own.FA(groupSystem)),
	features.OwnButtons(lang.Own.FA(groupUsers)),
})

// withPayments adds the shared payment engine's switches (all off by default)
// to the sales group.
func withPayments(c features.Catalogue) features.Catalogue {
	for _, f := range payments.Features(lang.Pay(), lang.Own.FA(groupSales)) {
		f.GroupMsg = ""
		c = append(c, f)
	}
	return c
}

// inverted keeps a feature in a row where "1" means off.
func inverted(key string) features.Backing { return offRow{key} }

type offRow struct{ key string }

func (o offRow) State(rows map[string]string) (on, chosen bool) {
	v := rows[o.key]
	return v != features.ValueOn, v == features.ValueOn || v == features.ValueOff
}

func (o offRow) Writes(_ map[string]string, value string) []features.Write {
	switch value {
	case features.ValueOn:
		value = features.ValueOff
	case features.ValueOff:
		value = features.ValueOn
	}
	return []features.Write{{Key: o.key, Value: value}}
}

// Settings is the part of the store the switches read and write.
type Settings interface {
	SettingsByKeys(ctx context.Context, keys []string) (map[string]string, error)
	SetSetting(ctx context.Context, key, value string) error
}

// uploadSettings is the store of the upload settings; without it the switch of
// users' uploads stays a row of its own.
type uploadSettings interface {
	UploadSettings(ctx context.Context) (upload.Settings, error)
	SaveUploadSettings(ctx context.Context, v upload.Settings, by int64) error
}

// settingKeys is every row a switch is kept in.
func settingKeys() []string {
	out := []string{SettingPaused, store.SettingWarnOff, store.SettingDiscountsOn, referral.KeyOn,
		store.SettingSignatureOn, store.SettingRemoveLinks, store.SettingLeaveNotice, grouping.SettingOn,
		texts.KeyMenuOn, texts.KeyInlineOn, texts.KeyLike, texts.KeyReport, texts.KeyResend, texts.KeyShowCount,
		texts.KeySpamDelay, keyRateKept, code.SharedArchiveSetting}
	for _, f := range Catalogue {
		out = append(out, f.SettingKey())
	}
	return out
}

// Reader is what reading a switch needs.
type Reader interface {
	SettingsByKeys(ctx context.Context, keys []string) (map[string]string, error)
}

// Read is the state of every switch. Unreadable settings give the defaults,
// which is what the bot did before the switches existed.
func Read(ctx context.Context, r Reader, log *slog.Logger) features.Set {
	rows, err := r.SettingsByKeys(ctx, settingKeys())
	if err != nil && log != nil {
		log.Warn("read switches", "err", err)
	}
	return Catalogue.Read(rows)
}

// On reports whether key is on.
func On(ctx context.Context, r Reader, log *slog.Logger, key string) bool {
	return Read(ctx, r, log).On(key)
}

// New builds the service the panel changes switches through; log may be nil.
func New(s Settings, log *slog.Logger) (*features.Service, error) {
	return features.New(Catalogue, rows{s}, log)
}

type rows struct{ s Settings }

func (r rows) Settings(ctx context.Context) (map[string]string, error) {
	out, err := r.s.SettingsByKeys(ctx, settingKeys())
	u, ok := r.s.(uploadSettings)
	if err != nil || !ok {
		return out, err
	}
	v, err := u.UploadSettings(ctx)
	if err != nil {
		return nil, err
	}
	if out == nil {
		out = map[string]string{}
	}
	out[keyUploadsOn] = features.ValueOff
	if v.On {
		out[keyUploadsOn] = features.ValueOn
	}
	return out, nil
}

func (r rows) SetSetting(ctx context.Context, key, value string) error {
	u, ok := r.s.(uploadSettings)
	if key != keyUploadsOn || !ok {
		return r.s.SetSetting(ctx, key, value)
	}
	v, err := u.UploadSettings(ctx)
	if err != nil {
		return err
	}
	v.On = value == features.ValueOn
	return u.SaveUploadSettings(ctx, v, 0)
}

// OwnButtons is bottext.Options.OwnButtons read from the switches in r.
func OwnButtons(r Reader, log *slog.Logger) func(context.Context) bool {
	return func(ctx context.Context) bool { return On(ctx, r, log, features.OwnButtonsKey) }
}
