// Package platform رابط‌های وابستگی‌های بیرونی محصول است. هیچ وابستگی واقعی
// (NATS، تلگرام، botpay، member-bot) مستقیم صدا زده نمی‌شود؛ در تست mock و در
// استقرار آداپتور روی kit/platform-sdk سوار می‌شود:
//
//   - Bus: روی platform-sdk-go/natsx (ارتباط داخلی فقط NATS).
//   - Payments: روی kit/payments (ماژول پرداخت مشترک همه ربات‌ها). این محصول
//     هیچ پیاده‌سازی پرداخت جدا ندارد و فقط اشتراک ماهانه ربات را از آن می‌خرد؛
//     پول جایزه/اسپانسر از ما رد نمی‌شود.
//   - Membership: روی kit/membership + kit/forcejoin (ممبر جفت‌شده / خود ربات).
//   - Telegram: روی platform-sdk-go/tg.
package platform

import (
	"context"
	"errors"
	"time"
)

// Bus انتشار رویداد روی NATS است. subjectها قرارداد محصول‌اند؛ مصرف‌کننده
// (CRM، آمار پلتفرم، ads) از آن طرف گوش می‌دهد و ما به دیتابیسش دست نمی‌زنیم.
type Bus interface {
	Publish(ctx context.Context, subject string, payload any) error
}

// Subjects رویدادهای منتشرشده محصول.
const (
	SubjectCampaignPublished = "giveaway.campaign.published"
	SubjectCampaignClosed    = "giveaway.campaign.closed"
	SubjectCampaignDrawn     = "giveaway.campaign.drawn"
	SubjectParticipantJoined = "giveaway.participant.joined"
	SubjectInviteConfirmed   = "giveaway.invite.confirmed"
	SubjectInviteRevoked     = "giveaway.invite.revoked"
	SubjectPrizeClaimed      = "giveaway.prize.claimed"
	SubjectPrizeDelivered    = "giveaway.prize.delivered"
	SubjectPrizeExpired      = "giveaway.prize.expired"
)

// Event بدنه هر رویداد؛ همیشه instance_id دارد تا مصرف‌کننده جداسازی را رعایت کند.
type Event struct {
	EventID    string    `json:"event_id"`
	InstanceID string    `json:"instance_id"`
	CampaignID string    `json:"campaign_id,omitempty"`
	TelegramID int64     `json:"telegram_id,omitempty"`
	InvitedBy  int64     `json:"invited_by,omitempty"`
	At         time.Time `json:"at"`
}

// Payments رابط ماژول پرداخت مشترک kit/payments است؛ فقط برای خرید/تمدید
// اشتراک ماهانه ربات (تکی یا سهمیه عمده). آداپتور استقرار این را به
// Engine.Choices/Open/Check وصل می‌کند. هیچ موجودی‌ای در این محصول نگه داشته نمی‌شود.
type Payments interface {
	// StartSubscription خرید اشتراک را باز می‌کند و مرجع/لینک پرداخت برمی‌گرداند.
	// months تعداد ماه انتخابی کاربر است و مبلغ از همان‌جا محاسبه می‌شود.
	StartSubscription(ctx context.Context, instanceID string, userID int64, plan string, months int) (ref string, err error)
	// SubscriptionPaid وضعیت پرداخت را از botpay می‌پرسد (idempotent با همان ref).
	SubscriptionPaid(ctx context.Context, instanceID, ref string) (bool, error)
}

// Verdict نتیجه چک عضویت. «نامشخص» هرگز یعنی «عضو است» (fail-closed).
type Verdict int

const (
	VerdictUnknown Verdict = iota
	VerdictIn
	VerdictOut
)

// Membership چک عضویت در کانال شرطی است (kit/membership از مسیر member-bot).
type Membership interface {
	Check(ctx context.Context, chatID, userID int64) (Verdict, error)
	// Covers می‌گوید آیا این چت اصلاً قابل چک است (ربات/ممبر در آن ادمین/عضو است).
	// چتی که هیچ‌کس نمی‌تواند چک کند در ساخت کمپین رد می‌شود.
	Covers(ctx context.Context, chatID int64) bool
}

// Button دکمه شیشه‌ای. Style و IconCustomEmojiID قابلیت Premium/Bot API جدیدند؛
// اگر پشتیبانی نشوند با fallback امن حذف می‌شوند و معنا فقط با رنگ/ایموجی منتقل نمی‌شود.
type Button struct {
	Text              string
	CallbackData      string
	URL               string
	Style             string // مثلاً "primary" | "success" | "danger" اگر API پشتیبانی کند
	IconCustomEmojiID string
}

// Message پیام ارسالی/ویرایشی ربات.
type Message struct {
	ChatID  int64
	Text    string
	Buttons [][]Button
}

// ErrUnsupported یعنی Bot API این قابلیت (استایل/ایموجی سفارشی) را قبول نکرد؛
// فرستنده باید خودکار به نسخه عادی برگردد و کاربر خطا نبیند.
var ErrUnsupported = errors.New("platform: telegram feature unsupported")

// Telegram رابط Bot API است. قانون UX: ناوبری/صفحه‌بندی/برگشت با Edit همان پیام،
// نتیجه ماندگار (اعلام برنده، لینک دعوت) با Send پیام جدید.
type Telegram interface {
	Send(ctx context.Context, m Message) (messageID int64, err error)
	Edit(ctx context.Context, chatID, messageID int64, m Message) error
	// AnswerCallback بلافاصله بعد از کلیک صدا زده می‌شود، قبل از هر کار سنگین.
	AnswerCallback(ctx context.Context, callbackID, text string) error
}

// Clock ساعت قابل تزریق برای تست چک‌پوینت‌ها و انقضاها.
type Clock interface{ Now() time.Time }

// RealClock ساعت واقعی.
type RealClock struct{}

func (RealClock) Now() time.Time { return time.Now() }
