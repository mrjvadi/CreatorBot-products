package web

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// Series: a folder sold as a multi-episode set (a series, a course). The
// episodes are the codes of the folder and of the folders under it, so adding
// an episode is the ordinary «new code» inside the season folder.
//
//	GET    /api/series                  every series with its numbers (codes, users or settings)
//	POST   /api/series                  mark a folder as a series (codes)
//	GET    /api/series/{id}             one series with its episodes (codes, users or settings)
//	PUT    /api/series/{id}             prices, title, visibility (codes)
//	DELETE /api/series/{id}             only a series nobody paid for (codes)
//	POST   /api/series/{id}/cover        ask the bot for the cover photo (codes)
//	DELETE /api/series/{id}/cover        (codes)
//	PUT    /api/series/{id}/episodes/order  {codes: [id...]} the order inside a season (codes)
//	POST   /api/series/{id}/grant        give a user the series or an episode (users)
//
// Prices are decimal strings in the series' currency; an empty price means
// "not sold that way", and both empty makes the series free.

// ExtSeriesCover is the Options.Ext key of the SeriesCoverRequester.
const ExtSeriesCover = "series.cover_request"

// SeriesCoverRequester starts the «send me the cover photo» conversation in the
// bot for an admin (the panel cannot receive a Telegram photo itself).
type SeriesCoverRequester func(ctx context.Context, admin, seriesID int64) error

type seriesWebStore interface {
	Series(ctx context.Context, id int64) (store.Series, error)
	SeriesList(ctx context.Context, onlyVisible bool) ([]store.Series, error)
	CreateSeries(ctx context.Context, v store.Series) (store.Series, error)
	UpdateSeries(ctx context.Context, v store.Series) (store.Series, error)
	DeleteSeries(ctx context.Context, id int64) error
	SetSeriesCover(ctx context.Context, id int64, c code.Cover) error
	SeriesEpisodes(ctx context.Context, seriesID int64) ([]store.Episode, error)
	SeriesStatsFor(ctx context.Context, id int64) (store.SeriesStats, error)
	GrantSeries(ctx context.Context, user, seriesID int64, codeID string, by int64) error
	SetCodeOrder(ctx context.Context, ids []code.ID) error
}

func init() { registrars = append(registrars, registerSeries) }

type seriesView struct {
	ID           int64  `json:"id"`
	FolderID     string `json:"folder_id"`
	Title        string `json:"title"`
	Description  string `json:"description"`
	HasCover     bool   `json:"has_cover"`
	Currency     string `json:"currency"`
	PriceSeries  string `json:"price_series"`  // "" = not sold as a whole
	PriceEpisode string `json:"price_episode"` // "" = episodes are not sold one by one
	Free         bool   `json:"free"`
	SortOrder    int    `json:"sort_order"`
	Visible      bool   `json:"visible"`
	// the numbers
	Episodes     int    `json:"episodes"`
	WholeBuyers  int    `json:"whole_buyers"`
	EpisodeSales int    `json:"episode_sales"`
	Revenue      string `json:"revenue"`
}

type episodeView struct {
	CodeID      string    `json:"code_id"`
	Slug        string    `json:"slug"`
	Title       string    `json:"title"`
	FolderID    string    `json:"folder_id"`
	FolderTitle string    `json:"folder_title"`
	Items       int       `json:"items"`
	AddedAt     time.Time `json:"added_at"`
}

type seriesDetail struct {
	seriesView
	EpisodeList []episodeView `json:"episode_list"`
}

func priceStr(minor int64, c pay.Currency) string {
	if minor <= 0 {
		return ""
	}
	return pay.FormatPrice(minor, c)
}

func (h *Handler) viewSeries(ctx context.Context, ss seriesWebStore, v store.Series) seriesView {
	out := seriesView{ID: v.ID, FolderID: v.FolderID, Title: v.Title, Description: v.Description, HasCover: v.Cover.IsSet(),
		Currency: string(v.Currency), PriceSeries: priceStr(v.PriceSeries, v.Currency), PriceEpisode: priceStr(v.PriceEpisode, v.Currency),
		Free: v.Free(), SortOrder: v.SortOrder, Visible: v.Visible, Revenue: "0"}
	if st, err := ss.SeriesStatsFor(ctx, v.ID); err == nil {
		out.Episodes, out.WholeBuyers, out.EpisodeSales, out.Revenue = st.Episodes, st.WholeBuyers, st.EpisodeSales, pay.FormatPrice(st.Revenue, v.Currency)
	} else {
		h.log.Warn("series stats", "series", v.ID, "err", err)
	}
	return out
}

type seriesIn struct {
	FolderID     string `json:"folder_id"`
	Title        string `json:"title"`
	Description  string `json:"description"`
	Currency     string `json:"currency"`
	PriceSeries  string `json:"price_series"`
	PriceEpisode string `json:"price_episode"`
	SortOrder    int    `json:"sort_order"`
	Visible      bool   `json:"visible"`
}

func (in seriesIn) series() (store.Series, error) {
	c := pay.Currency(in.Currency)
	v := store.Series{FolderID: in.FolderID, Title: in.Title, Description: strings.TrimSpace(in.Description), Currency: c, SortOrder: in.SortOrder, Visible: in.Visible}
	var err error
	if p := strings.TrimSpace(in.PriceSeries); p != "" {
		if v.PriceSeries, err = pay.ParsePrice(p, c); err != nil {
			return v, err
		}
	}
	if p := strings.TrimSpace(in.PriceEpisode); p != "" {
		if v.PriceEpisode, err = pay.ParsePrice(p, c); err != nil {
			return v, err
		}
	}
	return v, nil
}

func (h *Handler) seriesError(w http.ResponseWriter, op string, err error) {
	switch {
	case errors.Is(err, store.ErrSeriesSold):
		fail(w, http.StatusConflict, "The series has buyers; hide it instead")
	case errors.Is(err, store.ErrNotFound):
		fail(w, http.StatusNotFound, "not found")
	case errors.Is(err, store.ErrConflict):
		fail(w, http.StatusConflict, "This folder is already a series")
	default:
		h.payError(w, op, err)
	}
}

func registerSeries(h *Handler, mux *http.ServeMux) {
	ss, ok := storeAs[seriesWebStore](h)
	if !ok {
		return
	}
	read := func(w http.ResponseWriter, r *http.Request) bool {
		return h.requireAny(w, r, admin.ManageCodes, admin.ManageUsers, admin.ManageSettings)
	}
	mux.HandleFunc("GET /api/series", func(w http.ResponseWriter, r *http.Request) {
		if !read(w, r) {
			return
		}
		list, err := ss.SeriesList(r.Context(), false)
		if err != nil {
			h.seriesError(w, "list series", err)
			return
		}
		out := make([]seriesView, 0, len(list))
		for _, v := range list {
			out = append(out, h.viewSeries(r.Context(), ss, v))
		}
		reply(w, http.StatusOK, map[string]any{"series": out})
	})
	mux.HandleFunc("GET /api/series/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !read(w, r) {
			return
		}
		id, ok := pathID(w, r, "id")
		if !ok {
			return
		}
		v, err := ss.Series(r.Context(), id)
		if err != nil {
			h.seriesError(w, "read series", err)
			return
		}
		eps, err := ss.SeriesEpisodes(r.Context(), id)
		if err != nil {
			h.seriesError(w, "series episodes", err)
			return
		}
		d := seriesDetail{seriesView: h.viewSeries(r.Context(), ss, v), EpisodeList: make([]episodeView, 0, len(eps))}
		for _, e := range eps {
			d.EpisodeList = append(d.EpisodeList, episodeView{CodeID: e.CodeID, Slug: e.Slug, Title: e.Title, FolderID: e.FolderID,
				FolderTitle: e.FolderTitle, Items: e.Items, AddedAt: e.AddedAt})
		}
		reply(w, http.StatusOK, d)
	})
	mux.HandleFunc("POST /api/series", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageCodes) {
			return
		}
		var in seriesIn
		if !decode(w, r, &in) {
			return
		}
		v, err := in.series()
		if err != nil {
			fail(w, http.StatusBadRequest, "Check the values: a price is not a number")
			return
		}
		out, err := ss.CreateSeries(r.Context(), v)
		if err != nil {
			h.seriesError(w, "create series", err)
			return
		}
		reply(w, http.StatusCreated, h.viewSeries(r.Context(), ss, out))
	})
	mux.HandleFunc("PUT /api/series/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageCodes) {
			return
		}
		id, ok := pathID(w, r, "id")
		if !ok {
			return
		}
		var in seriesIn
		if !decode(w, r, &in) {
			return
		}
		v, err := in.series()
		if err != nil {
			fail(w, http.StatusBadRequest, "Check the values: a price is not a number")
			return
		}
		v.ID = id
		out, err := ss.UpdateSeries(r.Context(), v)
		if err != nil {
			h.seriesError(w, "update series", err)
			return
		}
		reply(w, http.StatusOK, h.viewSeries(r.Context(), ss, out))
	})
	mux.HandleFunc("DELETE /api/series/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageCodes) {
			return
		}
		id, ok := pathID(w, r, "id")
		if !ok {
			return
		}
		if err := ss.DeleteSeries(r.Context(), id); err != nil {
			h.seriesError(w, "delete series", err)
			return
		}
		reply(w, http.StatusOK, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/series/{id}/cover", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageCodes) {
			return
		}
		id, ok := pathID(w, r, "id")
		if !ok {
			return
		}
		req, have := ext[SeriesCoverRequester](h, ExtSeriesCover)
		if !have {
			fail(w, http.StatusServiceUnavailable, "Adding a cover from the panel is not available here")
			return
		}
		if _, err := ss.Series(r.Context(), id); err != nil {
			h.seriesError(w, "read series", err)
			return
		}
		if err := req(r.Context(), adminOf(r).TelegramID, id); err != nil {
			h.log.Error("series cover request", "err", err)
			fail(w, http.StatusBadGateway, "Something went wrong")
			return
		}
		reply(w, http.StatusOK, map[string]bool{"waiting": true})
	})
	mux.HandleFunc("DELETE /api/series/{id}/cover", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageCodes) {
			return
		}
		id, ok := pathID(w, r, "id")
		if !ok {
			return
		}
		if err := ss.SetSeriesCover(r.Context(), id, code.Cover{}); err != nil {
			h.seriesError(w, "clear series cover", err)
			return
		}
		reply(w, http.StatusOK, map[string]bool{"ok": true})
	})
	mux.HandleFunc("PUT /api/series/{id}/episodes/order", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageCodes) {
			return
		}
		id, ok := pathID(w, r, "id")
		if !ok {
			return
		}
		var in struct {
			Codes []string `json:"codes"`
		}
		if !decode(w, r, &in) {
			return
		}
		eps, err := ss.SeriesEpisodes(r.Context(), id)
		if err != nil {
			h.seriesError(w, "series episodes", err)
			return
		}
		known := map[string]bool{}
		for _, e := range eps {
			known[e.CodeID] = true
		}
		ids := make([]code.ID, 0, len(in.Codes))
		for _, c := range in.Codes {
			if !known[c] {
				fail(w, http.StatusBadRequest, "Check the values: a code is not an episode of this series")
				return
			}
			ids = append(ids, code.ID(c))
		}
		if err := ss.SetCodeOrder(r.Context(), ids); err != nil {
			h.seriesError(w, "order episodes", err)
			return
		}
		reply(w, http.StatusOK, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/series/{id}/grant", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageUsers) {
			return
		}
		id, ok := pathID(w, r, "id")
		if !ok {
			return
		}
		var in struct {
			TelegramID int64  `json:"telegram_id"`
			CodeID     string `json:"code_id"` // empty: the whole series
		}
		if !decode(w, r, &in) || in.TelegramID <= 0 {
			if in.TelegramID <= 0 {
				fail(w, http.StatusBadRequest, "Check the values: the user is missing")
			}
			return
		}
		if err := ss.GrantSeries(r.Context(), in.TelegramID, id, in.CodeID, adminOf(r).TelegramID); err != nil {
			h.seriesError(w, "grant series", err)
			return
		}
		reply(w, http.StatusOK, map[string]bool{"ok": true})
	})
}
