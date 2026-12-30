package switches

import (
	"strings"

	"github.com/mrjvadi/products/kit/features"
	"github.com/mrjvadi/products/kit/payments"
)

// What belongs to each switch, and what has none and why. The bot and the panel
// ask FeatureOf before they act, and the coverage test
// (internal/web/coverage_test.go) fails for a command, button, job, route or
// page that is in neither list.

// Surfaces is the commands, button presses, loops, panel routes and pages of
// each switch, one per line.
var Surfaces = map[string]string{
	features.EmojiLibraryKey: `route:GET /api/emoji/search
		route:GET /api/emoji/set
		route:POST /api/emoji/sets
		route:POST /api/emoji/keep`,
	Bot:     `job:b.Run`,
	Welcome: `command:start`,
	Help:    `command:help`,
	Codes: `command:newcode
		command:attach
		command:done
		command:delete
		command:disable
		command:enable
		command:title
		command:caption
		command:rm
		command:move
		command:rename
		command:link
		command:codes
		command:sendme
		command:prefix
		command:info
		callback:c
		callback:n
		callback:dc
		callback:in
		route:POST /api/codes
		route:PUT /api/codes/{slug}
		route:DELETE /api/codes/{slug}
		route:DELETE /api/codes/{slug}/items/attach-request
		route:DELETE /api/codes/{slug}/items/{pos}
		route:POST /api/codes/{slug}/items/attach-request
		route:POST /api/codes/{slug}/items/link
		route:PUT /api/codes/{slug}/items/order
		route:PUT /api/codes/{slug}/items/{pos}
		route:PUT /api/codes/{slug}/slug
		route:PUT /api/codes/{slug}/delivery
		route:POST /api/codes/{slug}/send-me
		route:GET /api/codes
		route:GET /api/codes/{slug}
		route:GET /api/codes/{slug}/attach-status
		route:GET /api/codes/{slug}/delivery
		route:GET /api/settings/code-prefix
		route:PUT /api/settings/code-prefix
		page:/codes
		page:/codes/new`,
	CodeLimits: `command:expire
		command:limit
		command:cap
		command:capabove`,
	Password: `command:password`,
	CodeLinks: `callback:ln
		route:GET /api/codes/{slug}/links
		route:POST /api/codes/{slug}/links
		route:PATCH /api/codes/{slug}/links/{id}
		route:DELETE /api/codes/{slug}/links/{id}
		route:PUT /api/codes/{slug}/links/settings`,
	Folders: `command:folder
		command:folders
		callback:fd
		callback:fo
		route:GET /api/folders
		route:POST /api/folders
		route:PUT /api/folders/{id}
		route:DELETE /api/folders/{id}
		route:PUT /api/folders/order
		route:POST /api/folders/move-codes
		route:GET /api/folders/{id}/codes
		route:GET /api/codes/{slug}/folder
		route:PUT /api/codes/{slug}/folder
		page:/folders
		page:/media`,
	Series: `command:series
		callback:sr
		route:GET /api/series
		route:POST /api/series
		route:GET /api/series/{id}
		route:PUT /api/series/{id}
		route:DELETE /api/series/{id}
		route:PUT /api/series/{id}/episodes/order
		route:POST /api/series/{id}/grant
		route:POST /api/series/{id}/cover
		route:DELETE /api/series/{id}/cover
		page:/series`,
	Intake: `command:import
		callback:im
		route:GET /api/intake
		route:POST /api/intake/import
		route:POST /api/intake/import/{id}/cancel
		page:/intake`,
	AutoGroup:   `job:b.RunIntake`,
	UserUploads: ``,
	AutoDelete: `command:autodel
		route:POST /api/tools/autodelete`,
	WarnNotice: ``,
	Protect: `command:protect
		route:POST /api/tools/protect`,
	Signature:   ``,
	RemoveLinks: ``,
	Preview: `command:preview
		route:GET /api/previews
		route:POST /api/previews
		route:DELETE /api/previews/{chat}
		route:POST /api/codes/{slug}/preview`,
	Cover: `command:cover
		route:POST /api/codes/{slug}/delivery/cover`,
	Search:       `command:search`,
	InlineSearch: ``,
	Lists:        ``,
	Likes: `callback:vu
		callback:vd`,
	FileReport:    `callback:rp`,
	Resend:        `callback:rs`,
	DownloadCount: ``,
	RateLimit:     ``,
	Lock: `command:gl
		command:lock
		command:unlock
		command:setlock
		callback:gl
		route:GET /api/locks
		route:POST /api/locks
		route:PATCH /api/locks/{id}
		route:DELETE /api/locks/{id}
		route:POST /api/locks/check
		route:POST /api/locks/{id}/check
		route:PUT /api/locks/settings
		page:/locks`,
	JoinRequests: ``,
	LeaveNotice:  ``,
	LockLimits: `route:GET /api/limits
		route:PUT /api/limits
		route:POST /api/limits/restart`,
	Reports:     `job:reports.Run`,
	ReportView:  `page:/lock-reports`,
	ReportShare: `route:PUT /api/runs/{id}/share`,
	Guardian: `route:GET /api/guardian
		route:PUT /api/guardian
		route:PATCH /api/guardian/{username}
		route:DELETE /api/guardian/{username}
		page:/guardian`,
	MemberBot: `route:GET /api/member/channels
		job:mb.Hub.Run`,
	Sales: `command:plans
		callback:by`,
	Paywall: `command:paywall
		route:PUT /api/paywall
		route:PUT /api/codes/{slug}/paywall`,
	Wallet: `command:wallet
		callback:wl
		route:GET /api/users/{id}/wallet
		route:POST /api/users/{id}/wallet/adjust`,
	Discounts: ``,
	// The shared engine asks for these itself; no command or route is theirs.
	payments.FeatureOnline: ``,
	payments.FeatureSMS:    ``,
	payments.FeatureAuto:   ``,
	Referral: `command:invite
		callback:rf`,
	Broadcast: `command:bc
		command:broadcast
		callback:bc
		job:b.RunBroadcasts
		route:GET /api/broadcasts
		route:GET /api/broadcasts/{id}
		route:GET /api/broadcasts/codes
		route:POST /api/broadcasts
		route:POST /api/broadcasts/draft
		route:POST /api/broadcasts/{id}/cancel
		route:POST /api/broadcasts/{id}/confirm
		route:POST /api/broadcasts/{id}/delete-messages
		route:POST /api/broadcasts/{id}/pause
		route:POST /api/broadcasts/{id}/resume
		page:/broadcast`,
	UserMessage: `command:msg
		route:POST /api/users/{id}/message`,
	Bans: `command:ban
		command:unban
		route:POST /api/users/{id}/ban
		route:POST /api/users/{id}/unban
		route:POST /api/uploads/bans
		route:DELETE /api/uploads/bans/{telegram_id}`,
	Stats: `command:stats
		command:codestats
		callback:st
		route:GET /api/stats
		route:GET /api/codes/{slug}/stats
		page:/`,
	BulkTools: `command:bulk
		command:resetdl
		route:GET /api/tools
		route:POST /api/tools/delete-all
		route:POST /api/tools/reset-downloads
		route:POST /api/users/{id}/reset-downloads
		page:/tools`,
	Backup: `command:backup
		command:restore
		callback:bk
		callback:rst
		route:GET /api/backup
		route:GET /api/backup/history
		route:POST /api/restore
		route:POST /api/restore/preview
		page:/backup`,
	Storage: `command:storage
		route:GET /api/settings/storage
		route:PUT /api/settings/storage
		route:POST /api/settings/storage/sync
		route:POST /api/settings/storage/forget-missing`,
	SharedArchive: `job:archiveSync.Run`,
	PromoAds: `route:GET /api/promo/active
		route:PUT /api/promo/max
		route:PUT /api/promo/view-cooldown`,
	AdSightings: `job:seen.Run`,
}

// Exempt is what has no switch, by reason.
var Exempt = map[string]string{
	"the emoji already kept stay visible and removable with the library off": `route:GET /api/emoji
		route:DELETE /api/emoji/{id}
		route:GET /api/emoji/file/{id}
		route:GET /api/emoji/kinds`,
	"signing in to the panel and the admins: without them nothing can be switched on again": `command:panel
		command:admin
		command:admins
		callback:ad
		callback:a
		command:cancel
		route:GET /api/me
		route:GET /api/admins
		route:PUT /api/admins/{id}
		route:DELETE /api/admins/{id}
		page:/admins`,
	"the switches themselves, and the pause of the bot that is one of them": `command:pause
		command:resume
		route:GET /api/features
		route:PUT /api/features/{key}
		route:POST /api/status/pause
		page:/features`,
	"the record of what admins did is a security control": `command:audit
		route:GET /api/audit
		page:/audit`,
	"the owner's settings and wording, prepared whether a part is on or off": `command:welcome
		command:text
		command:signature
		command:removelinks
		command:defaults
		command:warn
		command:delivery
		callback:se
		callback:tx
		route:GET /api/settings
		route:PUT /api/settings
		route:GET /api/settings/delivery
		route:PUT /api/settings/delivery
		route:PUT /api/uploads/settings
		route:PUT /api/intake/grouping
		route:GET /api/discounts
		route:POST /api/discounts
		route:PUT /api/discounts/{id}
		route:DELETE /api/discounts/{id}
		route:GET /api/sales/referral
		route:PUT /api/sales/referral
		route:GET /api/sales/referral/totals
		page:/growth
		route:GET /api/shared-archive
		route:PUT /api/shared-archive
		callback:igs
		route:PUT /api/settings/wallet
		route:GET /api/settings/wallet
		route:GET /api/settings/free-quota
		route:PUT /api/settings/free-quota
		route:GET /api/texts
		route:PUT /api/texts
		route:DELETE /api/texts/{key}
		route:GET /api/texts/{key}/history
		route:POST /api/texts/{key}/restore
		route:POST /api/texts/preview
		route:GET /api/lang
		route:PUT /api/lang
		route:GET /api/menu
		route:PUT /api/menu
		route:DELETE /api/menu/{key}
		route:GET /api/report-settings
		route:PUT /api/report-settings/{key}
		page:/settings
		page:/texts
		page:/delivery
		page:/more`,
	"money already paid is always confirmed, refunded and visible": `command:payments
		command:payset
		command:plan
		command:grant
		command:revoke
		command:refund
		command:offer
		command:slots
		callback:pl
		callback:pa
		callback:pay
		job:paySvc.Run
		route:GET /api/plans
		route:POST /api/plans
		route:PUT /api/plans/{id}
		route:DELETE /api/plans/{id}
		route:GET /api/payments/{id}/receipt
		route:POST /api/payments/{id}/refund
		route:POST /api/payments/{id}/refund-wallet
		route:GET /api/subscribers
		route:POST /api/subscribers
		route:DELETE /api/subscribers/{user}/{plan}
		page:/payments
		page:/payment-methods
		page:/payment-deposits`,
	"what is already in a queue, a report or a list stays readable and can be settled": `command:reports
		callback:ra
		callback:uq
		callback:ig
		page:/uploads
		route:GET /api/reports
		route:POST /api/reports/{id}/handle
		route:GET /api/uploads
		route:GET /api/uploads/bans
		route:GET /api/uploads/settings
		route:POST /api/uploads/{id}/approve
		route:POST /api/uploads/{id}/reject
		route:POST /api/uploads/{id}/send-me
		route:GET /api/users
		route:GET /api/users/{id}
		route:GET /api/users/{id}/deliveries
		page:/members
		page:/reports
		route:GET /api/runs
		route:GET /api/runs/{id}
		route:GET /api/runs/{id}/users
		route:GET /api/runs/{id}/users.csv
		route:GET /api/links
		route:GET /api/links/self
		route:POST /api/links
		route:PUT /api/links/{address}
		route:DELETE /api/links/{address}
		route:POST /api/links/{address}/connected
		route:POST /api/links/{address}/rotate`,
	"the bot's health and its replacement, which the platform runs": `job:stat.Run
		job:b.SyncCommands
		route:GET /api/status
		route:GET /api/status/ws
		route:POST /api/botswap/preflight
		page:/status`,
	"a promised deletion is always carried out":                               `job:b.RunAutoDelete`,
	"the platform's ad seats are part of the plan, not the renter's choice":   `job:sp.Run`,
	"keeps the pairing with the promo bot; its buttons are gated where shown": `job:pp.Run`,
	"a button that runs the same checks as typing the code, or a shell press": `callback:dl
		callback:u
		callback:check`,
	"parts of another button's payload or a redis key, not buttons of their own": `callback:e
		callback:g
		callback:gg
		callback:gn
		callback:l
		callback:lr
		callback:ly
		callback:m
		callback:p
		callback:s
		callback:t
		callback:v
		callback:pending
		callback:spam
		callback:plan`,
}

// featureOf is Surfaces the other way round.
var featureOf = func() map[string]string {
	out := map[string]string{}
	for key, surfaces := range Surfaces {
		for _, s := range List(surfaces) {
			out[s] = key
		}
	}
	return out
}()

// List is the surfaces of one entry.
func List(surfaces string) []string {
	var out []string
	for _, line := range strings.Split(surfaces, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}

// FeatureOf is the switch a surface belongs to; "" when it has none.
func FeatureOf(surface string) string { return featureOf[surface] }
