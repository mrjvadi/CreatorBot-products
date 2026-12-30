package archive

import (
	"context"
	"crypto/ed25519"
	"fmt"
	"time"

	archivev1 "github.com/mrjvadi/platform-contracts/archive/v1"
	"github.com/mrjvadi/platform-sdk-go/natsx"
)

// NATSSource asks mediaarchive over the bus and verifies the answer with the
// platform key before anything in it is believed.
type NATSSource struct {
	Conn     *natsx.Conn
	Key      ed25519.PublicKey
	Instance string
	Now      func() time.Time
}

// Catalog sends one request.
func (n NATSSource) Catalog(ctx context.Context, since int64, limit int) (archivev1.Page, error) {
	reply, err := natsx.Request[archivev1.CatalogRequest, archivev1.PageReply](ctx, n.Conn, archivev1.SubjCatalog,
		archivev1.CatalogRequest{Instance: n.Instance, Since: since, Limit: limit})
	if err != nil {
		return archivev1.Page{}, err
	}
	return Verified(n.Key, reply, n.Instance, since, n.Now())
}

// Verified checks a reply and returns its page, or an error wrapping
// ErrUnverified.
func Verified(key ed25519.PublicKey, reply archivev1.PageReply, instance string, since int64, now time.Time) (archivev1.Page, error) {
	page, err := archivev1.Verify(key, reply, instance, since, now)
	if err != nil {
		return archivev1.Page{}, fmt.Errorf("%w: %v", ErrUnverified, err)
	}
	return page, nil
}
