package xui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/mrjvadi/products/vpn/internal/panel"
)

// inboundDoc is the part of an inbound we read. settings is a JSON document
// in a string, as 3x-ui stores it.
type inboundDoc struct {
	ID          int             `json:"id"`
	Remark      string          `json:"remark"`
	Protocol    string          `json:"protocol"`
	Port        int             `json:"port"`
	Enable      bool            `json:"enable"`
	Settings    json.RawMessage `json:"settings"` // a JSON string on classic panels, an object on newer ones
	ClientStats []clientStats   `json:"clientStats"`
	Stream      json.RawMessage `json:"streamSettings"`
}

type clientStats struct {
	Email      string `json:"email"`
	Enable     bool   `json:"enable"`
	Up         int64  `json:"up"`
	Down       int64  `json:"down"`
	Total      int64  `json:"total"`
	ExpiryTime int64  `json:"expiryTime"`
	LastOnline int64  `json:"lastOnline"` // unix milliseconds; 0 = never
}

// clients decodes settings.clients; a document we cannot read has no clients.
func (d inboundDoc) clients() []map[string]any {
	var s struct {
		Clients []map[string]any `json:"clients"`
	}
	raw := []byte(d.Settings)
	var doc string
	if json.Unmarshal(raw, &doc) == nil { // the classic string form
		raw = []byte(doc)
	}
	if json.Unmarshal(raw, &s) != nil {
		return nil
	}
	return s.Clients
}

func (p *Panel) inboundList(ctx context.Context) ([]inboundDoc, error) {
	raw, err := p.call(ctx, http.MethodGet, "/panel/api/inbounds/list", nil)
	if err != nil {
		return nil, err
	}
	var all []inboundDoc
	if err := json.Unmarshal(raw, &all); err != nil {
		return nil, fmt.Errorf("xui inbounds: unreadable reply: %w: %w", panel.ErrUnavailable, err)
	}
	return all, nil
}

// found is one client with the traffic row that goes with it.
type found struct {
	client map[string]any
	key    string // what updateClient addresses it by: the id (vless/vmess) or password (trojan)
	stats  clientStats
	in     []int // the inbounds holding it
}

// accounts are the clients of every inbound, one per e-mail: the traffic row
// is kept with whichever inbound the panel filed it under.
func accounts(all []inboundDoc) []found {
	at, stats := map[string]int{}, map[string]clientStats{}
	out := []found{}
	for _, in := range all {
		for _, st := range in.ClientStats {
			stats[st.Email] = st
		}
		for _, c := range in.clients() {
			email, _ := c["email"].(string)
			if i, ok := at[email]; ok {
				out[i].in = append(out[i].in, in.ID)
				continue
			}
			at[email] = len(out)
			out = append(out, found{client: c, key: keyOf(c), in: []int{in.ID}})
		}
	}
	for i := range out {
		email, _ := out[i].client["email"].(string)
		out[i].stats = stats[email]
	}
	return out
}

func (p *Panel) find(ctx context.Context, email string) (found, error) {
	all, err := p.inboundList(ctx)
	if err != nil {
		return found{}, err
	}
	for _, f := range accounts(all) {
		if e, _ := f.client["email"].(string); e == email {
			return f, nil
		}
	}
	return found{}, fmt.Errorf("xui client %s: %w", email, panel.ErrNotFound)
}

func keyOf(c map[string]any) string {
	for _, k := range []string{"id", "password", "email"} {
		if v, _ := c[k].(string); v != "" {
			return v
		}
	}
	return ""
}

func (p *Panel) toUser(f found, subBase string) *panel.User {
	enabled, _ := f.client["enable"].(bool)
	expiry, _ := f.client["expiryTime"].(float64)
	total, _ := f.client["totalGB"].(float64)
	u := &panel.User{Username: f.stats.Email, DataLimit: int64(total), UsedData: f.stats.Up + f.stats.Down}
	if u.Username == "" {
		u.Username, _ = f.client["email"].(string)
	}
	if expiry > 0 {
		u.ExpiresAt = time.UnixMilli(int64(expiry))
	}
	if f.stats.LastOnline > 0 {
		u.OnlineAt = time.UnixMilli(f.stats.LastOnline)
	}
	if lim, _ := f.client["limitIp"].(float64); lim > 0 {
		u.DeviceLimit = int(lim)
	}
	if sub, _ := f.client["subId"].(string); sub != "" && subBase != "" {
		u.SubURL = subBase + "/" + url.PathEscape(sub)
	}
	u.Status = statusOf(enabled, int64(expiry), u)
	return u
}

// statusOf: a negative expiryTime is 3x-ui's "start counting at first use".
func statusOf(enabled bool, expiry int64, u *panel.User) panel.Status {
	switch {
	case !enabled:
		return panel.StatusDisabled
	case expiry < 0:
		return panel.StatusOnHold
	case expiry > 0 && !time.Now().Before(u.ExpiresAt):
		return panel.StatusExpired
	case u.DataLimit > 0 && u.UsedData >= u.DataLimit:
		return panel.StatusLimited
	default:
		return panel.StatusActive
	}
}
