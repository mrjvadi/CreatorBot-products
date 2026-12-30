package marzneshin

import (
	"context"
	"net/http"
)

// SetInbounds implements panel.InboundSetter: the account's service_ids.
func (p *Panel) SetInbounds(ctx context.Context, username string, refs []string) error {
	ids, err := serviceIDs(refs)
	if err != nil {
		return err
	}
	_, err = p.request(ctx, http.MethodPut, userPath(username), map[string]any{"service_ids": ids})
	return err
}
