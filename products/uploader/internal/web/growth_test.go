package web

import (
	"context"
	"crypto/ed25519"
	"net/http"
	"testing"
	"time"

	"github.com/mrjvadi/products/kit/discount"
	"github.com/mrjvadi/products/kit/referral"
	"github.com/mrjvadi/products/uploader/internal/admin"
)

// growthStore is the fake with what the discount, referral and switch routes
// need.
type growthStore struct{ *fakeStore }

func (growthStore) Discounts(context.Context) ([]discount.Discount, error) { return nil, nil }
func (growthStore) SaveDiscount(_ context.Context, d discount.Discount) (discount.Discount, error) {
	d.ID = 1
	return d, nil
}
func (growthStore) DeleteDiscount(context.Context, int) error { return nil }
func (growthStore) Referrals(context.Context, referral.Filter) ([]referral.Invited, error) {
	return nil, nil
}
func (growthStore) ReferralTotals(context.Context) (map[string]int64, map[string]int64, error) {
	return nil, nil, nil
}
func (growthStore) SettingsByKeys(context.Context, []string) (map[string]string, error) {
	return map[string]string{}, nil
}
func (growthStore) SetSettings(context.Context, map[string]string) error { return nil }

func TestGrowthRoutesNeedTheirPermission(t *testing.T) {
	h := newHarness(t)
	handler, err := New(Options{Store: growthStore{h.st}, Sponsor: h.sp, Key: h.key.Public().(ed25519.PublicKey), Instance: instance,
		TokenFingerprint: "fp-current-token", Now: func() time.Time { return h.now }})
	if err != nil {
		t.Fatal(err)
	}
	h.h = handler
	const none, settings, users, stranger = int64(300), int64(301), int64(302), int64(999)
	h.st.admins[none] = admin.Admin{TelegramID: none, Perms: admin.Perms{ViewStats: true, ManageCodes: true, Broadcast: true, ManageAdmins: true}}
	h.st.admins[settings] = admin.Admin{TelegramID: settings, Perms: admin.Perms{ManageSettings: true}}
	h.st.admins[users] = admin.Admin{TelegramID: users, Perms: admin.Perms{ManageUsers: true}}

	code := map[string]any{"code": "OFF10", "percent": 10, "enabled": true}
	routes := []struct {
		method, path string
		body         any
		allowed      int64
	}{
		{"GET", "/api/discounts", nil, settings},
		{"POST", "/api/discounts", code, settings},
		{"PUT", "/api/discounts/1", code, settings},
		{"DELETE", "/api/discounts/1", nil, settings},
		{"GET", "/api/sales/referral", nil, settings},
		{"PUT", "/api/sales/referral", map[string]any{"enabled": true, "percent": 10}, settings},
		{"GET", "/api/sales/referral/totals", nil, users},
		{"GET", "/api/features", nil, settings},
		{"PUT", "/api/features/discounts", map[string]any{"value": "1"}, settings},
	}
	for _, r := range routes {
		for _, who := range []int64{none, settings, users} {
			got := h.do(who, r.method, r.path, r.body, nil).Code
			if who == r.allowed && got >= 300 {
				t.Errorf("%s %s by its own role: %d", r.method, r.path, got)
			}
			if who != r.allowed && got != http.StatusForbidden {
				t.Errorf("%s %s by %d: %d, want 403", r.method, r.path, who, got)
			}
		}
		for _, who := range []int64{0, stranger} {
			if got := h.do(who, r.method, r.path, r.body, nil).Code; got != http.StatusForbidden && got != http.StatusUnauthorized {
				t.Errorf("%s %s with no session (%d): %d", r.method, r.path, who, got)
			}
		}
	}
}
