package web

import (
	"context"
	"net/http"

	"github.com/mrjvadi/products/kit/outgoing"
	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/plainwarn"
)

// Exit is the outgoing server the panels are reached through, when the
// platform sends this instance's requests out through one.
type Exit interface {
	On() bool
	Info(ctx context.Context) (outgoing.Info, error)
	SetStay(ctx context.Context, stay bool) error
}

// outgoingView is what the owner needs to know about their exit: the address
// to allow in their panels, and which panels are not reached encrypted.
type outgoingView struct {
	On      bool     `json:"on"`
	Address string   `json:"address"`
	Stay    bool     `json:"stay"`
	Up      bool     `json:"up"`
	Plain   []string `json:"plain"`
}

func (h *Handler) exitOn() bool { return h.Exit != nil && h.Exit.On() }

func (h *Handler) getOutgoing(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Panels) {
		return
	}
	h.replyOutgoing(w, r)
}

func (h *Handler) putOutgoing(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Stay bool `json:"stay"`
	}
	if !h.require(w, r, admin.Panels) || !decode(w, r, &b) {
		return
	}
	if !h.exitOn() || h.Exit.SetStay(r.Context(), b.Stay) != nil {
		fail(w, http.StatusBadGateway, "no_exit", say(w, lang.M("web.connect.no_exit")))
		return
	}
	h.audit(r, "outgoing.stay", "outgoing", map[string]any{"stay": b.Stay})
	h.replyOutgoing(w, r)
}

// replyOutgoing answers with what is known: an exit that does not answer is
// shown as down, with no address.
func (h *Handler) replyOutgoing(w http.ResponseWriter, r *http.Request) {
	v := outgoingView{On: h.exitOn(), Plain: []string{}}
	if !v.On {
		panelapi.Reply(w, http.StatusOK, v)
		return
	}
	if info, err := h.Exit.Info(r.Context()); err == nil {
		v.Address, v.Stay, v.Up = info.Address, info.Stay, info.Up
	}
	ps, err := h.Store.Panels(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	for _, p := range ps {
		if p.Kind == panel.KindManual {
			continue
		}
		cfg, err := h.Store.PanelConfig(r.Context(), p.ID)
		if err == nil && plainwarn.Plain(cfg.BaseURL) {
			v.Plain = append(v.Plain, p.Name)
		}
	}
	panelapi.Reply(w, http.StatusOK, v)
}

// warnPlain tells the bot's admins that a panel just saved is reached from the
// outgoing server without encryption.
func (h *Handler) warnPlain(ctx context.Context, id int, name, base string) {
	plainwarn.Warner{Store: h.Store, Alert: h.Alert, Log: h.Log}.Tell(context.WithoutCancel(ctx), id, name, base)
}

// warnInsecure tells the admins a self-signed certificate was accepted for
// this panel; it is pinned on first use (LAW-BOT-VPN-08).
func (h *Handler) warnInsecure(ctx context.Context, id int, name, base string) {
	plainwarn.Warner{Store: h.Store, Alert: h.Alert, Log: h.Log}.TellInsecure(context.WithoutCancel(ctx), id, name, base)
}
