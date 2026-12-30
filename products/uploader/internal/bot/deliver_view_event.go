package bot

import (
	"context"
	"time"

	sponsorv1 "github.com/mrjvadi/platform-contracts/sponsor/v1"

	"github.com/mrjvadi/products/uploader/internal/viewad"
)

// reportView tells the platform a banner was shown. Best effort: a lost event
// costs the advertiser one view, never the user a file.
func (b *Bot) reportView(ctx context.Context, ad viewad.Ad, user, messageID int64, at time.Time) {
	if b.report == nil || b.inst == "" {
		return
	}
	ev := sponsorv1.ViewEvent{Instance: b.inst, CampaignID: ad.CampaignID, UserID: user, MessageID: messageID, At: at}
	if err := b.report.Publish(ctx, sponsorv1.SubjView, ev); err != nil {
		b.log.Warn("view not reported", "campaign", ad.CampaignID, "err", err)
	}
}
