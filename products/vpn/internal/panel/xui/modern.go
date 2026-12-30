package xui

import (
	"context"
	"net/http"
	"net/url"
	"strings"
)

// The newer 3x-ui API (docs.sanaei.dev/docs/reference/api/clients) addresses a
// client by e-mail under /panel/api/clients: add takes {"client":{…},
// "inboundIds":[…]}, update/{email} takes the client fields, del/{email}
// removes it. writeModern maps the classic write paths onto those.
func (p *Panel) writeModern(ctx context.Context, inbound int, classicPath string, client map[string]any) error {
	if strings.HasSuffix(classicPath, "/addClient") {
		_, err := p.call(ctx, http.MethodPost, "/panel/api/clients/add",
			map[string]any{"client": client, "inboundIds": []int{inbound}})
		return err
	}
	email, _ := client["email"].(string)
	_, err := p.call(ctx, http.MethodPost, "/panel/api/clients/update/"+url.PathEscape(email), client)
	return err
}
