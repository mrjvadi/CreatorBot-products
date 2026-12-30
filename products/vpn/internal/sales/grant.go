package sales

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// ErrOnHoldUnsupported: no panel of the location can start counting at the
// first connection.
var ErrOnHoldUnsupported = errors.New("sales: no panel of this location supports on-hold accounts")

// GrantRequest is an admin giving a customer a service without a sale.
type GrantRequest struct {
	User       int64
	ProductID  int
	LocationID int
	// OnHold starts the product's days at the first connection (Caps.OnHold).
	OnHold bool
	Note   string
	// Key makes the request repeatable: the same key gives the same account
	// name, so a retry finds the service it already made.
	Key string
	By  int64
}

// Grant creates the account and its service; created is false for a retry
// that found the service made by the first try. No money moves: the price
// recorded is 0.
func (s *Sales) Grant(ctx context.Context, r GrantRequest) (v store.Service, created bool, err error) {
	prod, err := s.grantInputs(ctx, r)
	if err != nil {
		return store.Service{}, false, err
	}
	cands, err := s.targetsFor(ctx, prod, want{location: r.LocationID, category: categoryOf(prod)}, 0)
	if err != nil {
		return store.Service{}, false, err
	}
	if len(cands) == 0 {
		return store.Service{}, false, ErrNoStock
	}
	name := grantName(r.User, r.Key)
	req := panel.CreateRequest{Username: name, DataLimit: limitBytes(prod.VolumeGB)}
	if r.OnHold {
		req.OnHoldDays = prod.Days
	} else if prod.Days > 0 {
		req.ExpiresAt = s.now().AddDate(0, 0, prod.Days)
	}
	return s.grantOn(ctx, r, prod, cands, req)
}

// grantInputs checks the request against the store and returns its product.
func (s *Sales) grantInputs(ctx context.Context, r GrantRequest) (store.Product, error) {
	if len(r.Key) < 8 {
		return store.Product{}, fmt.Errorf("%w: a key of 8 or more characters is required", store.ErrInvalid)
	}
	prod, err := s.st.Product(ctx, r.ProductID)
	if err != nil {
		return store.Product{}, err
	}
	if r.OnHold && prod.Days <= 0 {
		return store.Product{}, fmt.Errorf("%w: a product without days cannot be on hold", store.ErrInvalid)
	}
	if _, err := s.st.User(ctx, r.User); err != nil {
		return store.Product{}, err
	}
	return prod, nil
}

// grantOn tries the panels in order; an earlier try's service is returned as it is.
func (s *Sales) grantOn(ctx context.Context, r GrantRequest, prod store.Product, cands []target, req panel.CreateRequest) (store.Service, bool, error) {
	var lastErr error
	for _, t := range cands {
		p := t.Panel
		req.Inbounds = t.refs()
		if old, err := s.st.ServiceByRemote(ctx, p.ID, req.Username); err == nil {
			return old, false, nil
		}
		drv, err := s.open(ctx, p)
		if err != nil {
			lastErr = err
			continue
		}
		if r.OnHold && !panel.CapsOf(drv).OnHold {
			lastErr = ErrOnHoldUnsupported
			continue
		}
		acct, err := s.createOn(ctx, p, req)
		if err != nil {
			lastErr = err
			_ = s.discard(ctx, p, req.Username, err)
			continue
		}
		return s.recordGrant(ctx, r, prod, t, req, acct)
	}
	if errors.Is(lastErr, ErrOnHoldUnsupported) {
		return store.Service{}, false, lastErr
	}
	return store.Service{}, false, failed(lastErr)
}

func (s *Sales) recordGrant(ctx context.Context, r GrantRequest, prod store.Product, t target, req panel.CreateRequest, acct *panel.User) (store.Service, bool, error) {
	var exp *time.Time
	switch {
	case !acct.ExpiresAt.IsZero():
		exp = &acct.ExpiresAt
	case !req.ExpiresAt.IsZero():
		exp = &req.ExpiresAt
	}
	status := store.SvcActive
	if r.OnHold {
		status, exp = store.SvcOnHold, nil
	}
	v, created, err := s.st.CreateService(ctx, store.NewService{UserID: r.User, ProductID: prod.ID, ProductTitle: prod.Title,
		PriceMinor: 0, Currency: prod.Currency, PanelID: t.Panel.ID, ConfigIDs: t.ids(), LocationID: r.LocationID, Username: req.Username,
		Status: status, VolumeBytes: req.DataLimit, ExpiresAt: exp, SubURL: acct.SubURL, Note: r.Note})
	if err == nil {
		v = s.join(ctx, v)
	}
	return v, created, err
}

// grantName is a valid panel username made from the customer and the key.
func grantName(user int64, key string) string {
	sum := sha256.Sum256([]byte(strconv.FormatInt(user, 10) + ":" + key))
	return "g" + hex.EncodeToString(sum[:])[:12] + "_" + strconv.FormatInt(user%10000, 10)
}
