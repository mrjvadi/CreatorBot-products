package pasarguard

import (
	"context"
	"net/http"

	"github.com/mrjvadi/products/vpn/internal/panel/marzfam"
)

// SetInbounds implements panel.InboundSetter: the account's group_ids.
func (p *Panel) SetInbounds(ctx context.Context, username string, refs []string) error {
	ids, err := groupIDs(refs)
	if err != nil {
		return err
	}
	_, err = p.Request(ctx, http.MethodPut, marzfam.UserPath(username), map[string]any{"group_ids": ids})
	return err
}
