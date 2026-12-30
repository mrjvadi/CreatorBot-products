package xui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/rest"
)

func inboundIDs(refs []string) ([]int, error) {
	out := make([]int, 0, len(refs))
	for _, ref := range refs {
		id, err := strconv.Atoi(ref)
		if err != nil || id <= 0 {
			return nil, fmt.Errorf("xui: inbound id %q is not a positive number: %w", ref, panel.ErrRejected)
		}
		out = append(out, id)
	}
	return out, nil
}

// targets are the inbounds the new account joins; all must exist.
func (p *Panel) targets(req panel.CreateRequest, all []inboundDoc) ([]int, error) {
	ids := p.inbounds
	if len(req.Inbounds) > 0 {
		var err error
		if ids, err = inboundIDs(req.Inbounds); err != nil {
			return nil, err
		}
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("xui: no inbound to join: %w", panel.ErrRejected)
	}
	for _, id := range ids {
		if !slices.ContainsFunc(all, func(in inboundDoc) bool { return in.ID == id }) {
			return nil, fmt.Errorf("xui: inbound %d does not exist: %w", id, panel.ErrRejected)
		}
	}
	return ids, nil
}

// CreateUser implements panel.Panel. An account left in only some of its
// inbounds by an earlier try is completed and reported as existing.
func (p *Panel) CreateUser(ctx context.Context, req panel.CreateRequest) (*panel.User, error) {
	if err := panel.CheckUsername(req.Username); err != nil {
		return nil, fmt.Errorf("xui create: %w", err)
	}
	all, err := p.inboundList(ctx)
	if err != nil {
		return nil, err
	}
	ids, err := p.targets(req, all)
	if err != nil {
		return nil, err
	}
	for _, f := range accounts(all) {
		if f.client["email"] == req.Username {
			if err := p.attach(ctx, req.Username, missing(ids, f.in)); err != nil {
				return nil, err
			}
			return nil, fmt.Errorf("xui create %s: %w", req.Username, panel.ErrExists)
		}
	}
	client, err := newClient(req)
	if err != nil {
		return nil, fmt.Errorf("xui create: %w", err)
	}
	if err := p.add(ctx, ids, client); err != nil {
		return nil, err
	}
	return p.GetUser(ctx, req.Username)
}

func newClient(req panel.CreateRequest) (map[string]any, error) {
	id, err := newID()
	if err != nil {
		return nil, err
	}
	sub, err := newSubID()
	if err != nil {
		return nil, err
	}
	expiry := expiryMillis(req.ExpiresAt)
	if req.OnHoldDays > 0 {
		expiry = onHoldMillis(req.OnHoldDays)
	}
	return map[string]any{"id": id, "email": req.Username, "enable": true, "subId": sub,
		"expiryTime": expiry, "totalGB": req.DataLimit, "limitIp": 0, "flow": "", "tgId": "", "reset": 0}, nil
}

func missing(want, have []int) []int {
	var out []int
	for _, id := range want {
		if !slices.Contains(have, id) {
			out = append(out, id)
		}
	}
	return out
}

// attach is POST /panel/api/clients/{email}/attach.
func (p *Panel) attach(ctx context.Context, email string, ids []int) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := p.call(ctx, http.MethodPost, "/panel/api/clients/"+url.PathEscape(email)+"/attach",
		map[string]any{"inboundIds": ids})
	return err
}

func (p *Panel) add(ctx context.Context, ids []int, client map[string]any) error {
	if len(ids) == 1 {
		return p.writeClient(ctx, ids[0], "/panel/api/inbounds/addClient", client)
	}
	email, _ := client["email"].(string)
	_, err := p.call(ctx, http.MethodPost, "/panel/api/clients/add", map[string]any{"client": client, "inboundIds": ids})
	if rest.StatusOf(err) == http.StatusNotFound {
		return fmt.Errorf("xui: this version holds a client in one inbound only: %w", panel.ErrRejected)
	}
	if errors.Is(err, panel.ErrExists) {
		return err
	}
	return p.whole(ctx, email, ids, err)
}

// whole proves the client is in every inbound; a half-made account is removed,
// so that nobody pays for it. When it cannot be removed the failure is
// reported as the panel being unreachable, which makes the sale try again.
func (p *Panel) whole(ctx context.Context, email string, ids []int, cause error) error {
	f, err := p.find(ctx, email)
	switch {
	case errors.Is(err, panel.ErrNotFound):
		if cause != nil {
			return cause
		}
		return fmt.Errorf("xui: the account was not made: %w", panel.ErrRejected)
	case err != nil:
		return errors.Join(cause, err)
	case cause == nil && len(missing(ids, f.in)) == 0:
		p.modern.Store(true)
		return nil
	}
	if derr := p.deleteModern(ctx, email); derr != nil {
		return fmt.Errorf("xui: a half-made account could not be removed: %w: %w", panel.ErrUnavailable, derr)
	}
	return fmt.Errorf("xui: the account did not join every inbound: %w", errors.Join(panel.ErrRejected, cause))
}

// update writes a client back to the inbounds that hold it.
func (p *Panel) update(ctx context.Context, f found) error {
	for _, id := range f.in {
		if err := p.writeClient(ctx, id, "/panel/api/inbounds/updateClient/"+url.PathEscape(f.key), f.client); err != nil {
			return err
		}
		if p.modern.Load() { // one call reaches every inbound
			return nil
		}
	}
	return nil
}

// writeClient posts one client in the shape addClient and updateClient want:
// the settings field is a JSON document inside a JSON string.
func (p *Panel) writeClient(ctx context.Context, inbound int, path string, client map[string]any) error {
	if p.modern.Load() {
		return p.writeModern(ctx, inbound, path, client)
	}
	settings, err := json.Marshal(map[string]any{"clients": []any{client}})
	if err != nil {
		return err
	}
	_, err = p.call(ctx, http.MethodPost, path, map[string]any{"id": inbound, "settings": string(settings)})
	if rest.StatusOf(err) == http.StatusNotFound {
		// the classic route is gone: this is a newer panel
		if merr := p.writeModern(ctx, inbound, path, client); !errors.Is(merr, panel.ErrNotFound) || rest.StatusOf(merr) != http.StatusNotFound {
			p.modern.Store(true)
			return merr
		}
	}
	return err
}
