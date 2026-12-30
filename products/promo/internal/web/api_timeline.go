package web

import (
	"net/http"
	"strconv"
	"time"

	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/kit/schedule"
	"github.com/mrjvadi/products/promo/internal/admin"
	"github.com/mrjvadi/products/promo/internal/jobs"
)

type entryView struct {
	At       int64  `json:"at"`
	End      int64  `json:"end"`
	State    string `json:"state"`
	Campaign struct {
		ID   int32  `json:"id"`
		Name string `json:"name"`
	} `json:"campaign"`
	Banner struct {
		ID   int32  `json:"id"`
		Name string `json:"name"`
	} `json:"banner"`
	Channel struct {
		ChatID int64  `json:"chat_id"`
		Title  string `json:"title"`
	} `json:"channel"`
}

// timeline answers one day of sends: ?day=YYYY-MM-DD (Tehran, default today),
// &campaign=id, &channel=chat id. State "projected" is a send worked out from
// the campaigns that is not planned yet.
func (h *Handler) timeline(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Banners) {
		return
	}
	if h.Days == nil {
		panelapi.Fail(w, http.StatusServiceUnavailable, "unavailable")
		return
	}
	loc := schedule.Tehran()
	day := h.Now().In(loc)
	if s := r.URL.Query().Get("day"); s != "" {
		d, err := time.ParseInLocation("2006-01-02", s, loc)
		if err != nil {
			panelapi.Reply(w, http.StatusBadRequest, map[string]string{"error": "invalid", "field": "day"})
			return
		}
		day = d
	}
	from := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, loc)
	chat, _ := strconv.ParseInt(r.URL.Query().Get("channel"), 10, 64) // chat ids are negative; absent or bad means all
	campaign := int32(intParam(r, "campaign", 0, 1<<31-1))            //nolint:gosec // intParam bounds the value to int32
	f := jobs.Filter{Campaign: campaign, Chat: chat}
	entries, err := h.Days.Day(r.Context(), from, from.AddDate(0, 0, 1), f)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	out := make([]entryView, len(entries))
	for i, e := range entries {
		v := entryView{At: e.At.UnixMilli(), End: e.End.UnixMilli(), State: e.State}
		v.Campaign.ID, v.Campaign.Name = e.Campaign, e.CampaignName
		v.Banner.ID, v.Banner.Name = e.Banner, e.BannerName
		v.Channel.ChatID, v.Channel.Title = e.Chat, e.ChatTitle
		out[i] = v
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"day": from.Format("2006-01-02"), "items": out})
}
