// Package domain مدل داده محصول قرعه‌کشی است. همه موجودیت‌ها instance_id دارند
// تا جداسازی مشتری در هر لایه (حافظه، پنل، ربات، دیتابیس) قابل اعمال باشد.
//
// نکته مدل درآمد: این محصول واسطه پول مردم نیست. جایزه را برگزارکننده خودش
// تأمین و تحویل می‌دهد؛ هیچ escrow، ودیعه، تسویه یا کمیسیونی در مدل داده نیست.
// تنها پول، اشتراک ماهانه ربات است که از ماژول مشترک kit/payments می‌گذرد.
package domain

import "time"

// Plan پلن اشتراک ربات است (فروش تکی/عمده در پلتفرم؛ اینجا فقط سقف‌ها اعمال می‌شود).
type Plan string

const (
	PlanFree     Plan = "free"
	PlanPro      Plan = "pro"
	PlanBusiness Plan = "business"
)

// Limits سقف‌های هر پلن. نسخه رایگان تبلیغ پلتفرم دارد؛ پولی ندارد مگر با تأیید مالک.
type Limits struct {
	ActiveCampaigns    int  `json:"active_campaigns"`
	ParticipantsPerCmp int  `json:"participants_per_cmp"`
	ChannelsPerCmp     int  `json:"channels_per_cmp"`
	PlatformAds        bool `json:"platform_ads"` // تبلیغ اجباری پلتفرم (بدون برچسب «اجباری» برای کاربر)
	CSVExport          bool `json:"csv_export"`
	CustomBranding     bool `json:"custom_branding"`
}

// LimitsFor سقف پلن را برمی‌گرداند؛ پلن ناشناخته fail-closed یعنی رایگان.
func LimitsFor(p Plan) Limits {
	switch p {
	case PlanPro:
		return Limits{ActiveCampaigns: 10, ParticipantsPerCmp: 10000, ChannelsPerCmp: 5, CSVExport: true}
	case PlanBusiness:
		return Limits{ActiveCampaigns: 50, ParticipantsPerCmp: 50000, ChannelsPerCmp: 10, CSVExport: true, CustomBranding: true}
	default:
		return Limits{ActiveCampaigns: 1, ParticipantsPerCmp: 500, ChannelsPerCmp: 2, PlatformAds: true}
	}
}

// Instance یک ربات مشتری روی پلتفرم است.
type Instance struct {
	ID            string    `json:"id"`
	OwnerID       int64     `json:"owner_id"` // telegram_id مالک ربات
	AdminIDs      []int64   `json:"admin_ids"`
	BotUsername   string    `json:"bot_username"`
	Plan          Plan      `json:"plan"`
	PlanExpiresAt time.Time `json:"plan_expires_at"` // صفر یعنی بدون انقضا (فقط برای تست/داخلی)
	DefaultLang   string    `json:"default_lang"`    // fa یا en
	AdsApproved   bool      `json:"ads_approved"`    // در پلن پولی: مالک تبلیغ شبکه را تأیید کرده؟
	Premium       bool      `json:"premium"`         // اکانت/ربات Premium است؟ (ایموجی سفارشی و استایل دکمه)
	Settings      Settings  `json:"settings"`
}

// EffectivePlan بعد از انقضای اشتراک، پلن به رایگان برمی‌گردد (fail-closed).
func (in *Instance) EffectivePlan(now time.Time) Plan {
	if !in.PlanExpiresAt.IsZero() && now.After(in.PlanExpiresAt) {
		return PlanFree
	}
	return in.Plan
}

// Settings تنظیمات گروه‌بندی‌شده ربات؛ در ربات و پنل وب یک مدل واحد است.
type Settings struct {
	// گروه: ظاهر و متن‌ها
	WelcomeText string `json:"welcome_text"`
	// گروه: کمپین
	AllowAdminsJoin   bool `json:"allow_admins_join"`   // پیش‌فرض false: برگزارکننده و ادمین‌ها در کمپین خودشان شرکت نمی‌کنند
	ClaimWindowHours  int  `json:"claim_window_hours"`  // مهلت ادعای جایزه (پیش‌فرض 72)
	RetentionHours    int  `json:"retention_hours"`     // قطعی‌شدن امتیاز دعوت (پیش‌فرض 72)
	RevokeWindowHours int  `json:"revoke_window_hours"` // پنجره ابطال امتیاز بعد از خروج دعوت‌شده (پیش‌فرض 168)
	// گروه: اعلان‌ها
	NotifyInviter bool `json:"notify_inviter"`
}

// DefaultSettings پیش‌فرض‌های آماده تا ربات از دقیقه اول درست کار کند.
func DefaultSettings() Settings {
	return Settings{ClaimWindowHours: 72, RetentionHours: 72, RevokeWindowHours: 168, NotifyInviter: true}
}

// CampaignStatus چرخه عمر کمپین.
type CampaignStatus string

const (
	StatusDraft     CampaignStatus = "draft"
	StatusActive    CampaignStatus = "active"
	StatusDrawn     CampaignStatus = "drawn"
	StatusSettled   CampaignStatus = "settled" // همه جایزه‌ها تحویل یا منقضی شدند
	StatusCancelled CampaignStatus = "cancelled"
)

// Channel یک کانال/گروه شرط عضویت است. اسپانسر فروشی در این نسخه نیست
// (واسطه پول مردم نمی‌شویم؛ تصمیم لازم از کاربر در گزارش).
type Channel struct {
	ChatID     int64  `json:"chat_id"`
	Title      string `json:"title"`
	InviteLink string `json:"invite_link"`
}

// Campaign یک قرعه‌کشی رایگان/دعوتی. شرکت‌کننده هرگز پول نمی‌دهد.
type Campaign struct {
	ID               string         `json:"id"`
	InstanceID       string         `json:"instance_id"`
	Title            string         `json:"title"`
	Description      string         `json:"description"`
	PrizeText        string         `json:"prize_text"` // توضیح جایزه؛ تحویلش با برگزارکننده است
	WinnersCount     int            `json:"winners_count"`
	Status           CampaignStatus `json:"status"`
	StartsAt         time.Time      `json:"starts_at"`
	EndsAt           time.Time      `json:"ends_at"`
	Timezone         string         `json:"timezone"`
	Channels         []Channel      `json:"channels"`
	BaseTickets      int            `json:"base_tickets"`        // بلیت پایه شرکت
	InvitePoints     int            `json:"invite_points"`       // امتیاز هر دعوت موفق (بلیت اضافه)
	InviteCapPerUser int            `json:"invite_cap_per_user"` // سقف امتیاز دعوت برای هر نفر؛ 0 یعنی بدون سقف
	SeedCommitment   string         `json:"seed_commitment"`
	SeedSealed       []byte         `json:"-"` // seed رمز‌شده؛ فقط موقع قرعه باز می‌شود و بعد افشا می‌شود
	SnapshotHash     string         `json:"snapshot_hash"`
	ExtendedOnce     bool           `json:"extended_once"`
	CreatedBy        int64          `json:"created_by"`
	CreatedAt        time.Time      `json:"created_at"`
	PublishedAt      time.Time      `json:"published_at"`
}

// Participant شرکت‌کننده یک کمپین.
type Participant struct {
	InstanceID  string    `json:"instance_id"`
	CampaignID  string    `json:"campaign_id"`
	TelegramID  int64     `json:"telegram_id"`
	DisplayName string    `json:"display_name"`
	InvitedBy   int64     `json:"invited_by"` // صفر یعنی بدون دعوت‌کننده
	InviteCode  string    `json:"invite_code"`
	JoinedAt    time.Time `json:"joined_at"`
	Status      string    `json:"status"` // active | suspended | disqualified
	RiskScore   int       `json:"risk_score"`
}

// PointKind نوع رویداد دفتر امتیاز.
type PointKind string

const (
	PointBase   PointKind = "base"
	PointInvite PointKind = "invite"
	PointRevoke PointKind = "revoke"
	PointManual PointKind = "manual_adjust"
)

// PointStatus وضعیت رویداد امتیاز. امتیاز قطعی = جمع رویدادهای confirmed.
type PointStatus string

const (
	PointPending   PointStatus = "pending"   // در انتظار ماندگاری
	PointConfirmed PointStatus = "confirmed" // قطعی
	PointRevoked   PointStatus = "revoked"   // باطل‌شده
)

// PointEvent یک ردیف دفتر امتیاز است؛ عدد ذخیره‌شده جدا نداریم که از دفتر جدا بیفتد.
type PointEvent struct {
	ID          string      `json:"id"`
	InstanceID  string      `json:"instance_id"`
	CampaignID  string      `json:"campaign_id"`
	TelegramID  int64       `json:"telegram_id"` // صاحب امتیاز
	Kind        PointKind   `json:"kind"`
	Points      int         `json:"points"`
	RefID       int64       `json:"ref_id"` // دعوت‌شده‌ای که این امتیاز از او آمده
	Status      PointStatus `json:"status"`
	ConfirmAt   time.Time   `json:"confirm_at"`   // زمان قطعی‌شدن (چک‌پوینت ماندگاری)
	RevokeUntil time.Time   `json:"revoke_until"` // تا این زمان خروج دعوت‌شده امتیاز را باطل می‌کند
	Reason      string      `json:"reason"`
	CreatedAt   time.Time   `json:"created_at"`
}

// DrawResult نتیجه قرعه و بسته ممیزی آن.
type DrawResult struct {
	InstanceID   string          `json:"instance_id"`
	CampaignID   string          `json:"campaign_id"`
	Snapshot     []SnapshotEntry `json:"snapshot"`
	SnapshotHash string          `json:"snapshot_hash"`
	Commitment   string          `json:"commitment"`
	SeedRevealed string          `json:"seed_revealed"` // hex؛ بعد از قرعه عمومی است
	Winners      []int64         `json:"winners"`
	Alternates   []int64         `json:"alternates"` // جایگزین‌ها به ترتیب، همان موقع قرعه انتخاب شده‌اند
	DrawnAt      time.Time       `json:"drawn_at"`
}

// SnapshotEntry یک ردیف لیست واجدین فریز‌شده.
type SnapshotEntry struct {
	TelegramID int64 `json:"telegram_id"`
	Tickets    int   `json:"tickets"`
}

// Claim ادعای جایزه برنده. تحویل دستی توسط برگزارکننده ثبت می‌شود.
type Claim struct {
	InstanceID  string    `json:"instance_id"`
	CampaignID  string    `json:"campaign_id"`
	TelegramID  int64     `json:"telegram_id"`
	Rank        int       `json:"rank"`
	Status      string    `json:"status"` // pending | claimed | delivered | expired | replaced
	Deadline    time.Time `json:"deadline"`
	ClaimedAt   time.Time `json:"claimed_at"`
	DeliveredAt time.Time `json:"delivered_at"`
}

// FraudFlag پرچم ضدتقلب برای بازبینی انسانی در پنل.
type FraudFlag struct {
	ID         string    `json:"id"`
	InstanceID string    `json:"instance_id"`
	CampaignID string    `json:"campaign_id"`
	TelegramID int64     `json:"telegram_id"`
	Rule       string    `json:"rule"`
	Detail     string    `json:"detail"`
	Severity   string    `json:"severity"` // low | medium | high
	Status     string    `json:"status"`   // open | dismissed | actioned
	CreatedAt  time.Time `json:"created_at"`
	ReviewedBy int64     `json:"reviewed_by"`
}

// AuditEntry لاگ ممیزی هر تغییر حساس (حذف، قرعه، تحویل، خروجی CSV و…).
type AuditEntry struct {
	InstanceID string    `json:"instance_id"`
	ActorID    int64     `json:"actor_id"`
	Action     string    `json:"action"`
	Target     string    `json:"target"`
	Reason     string    `json:"reason"`
	At         time.Time `json:"at"`
}
