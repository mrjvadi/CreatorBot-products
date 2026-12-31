package resolver

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/mrjvadi/products/downloader/internal/bus"
	"github.com/mrjvadi/products/downloader/internal/domain"
	"github.com/mrjvadi/products/downloader/internal/wiring"
)

func TestCentralFailClosedWithoutLegalApproval(t *testing.T) {
	c := Central{Bus: &bus.Mock{}, Credential: wiring.Credential{InstanceID: "inst-1", BotKind: wiring.BotKind},
		Key: []byte("0123456789abcdef0123"), LegalApproved: false}
	if _, err := c.Resolve(context.Background(), Request{InstanceID: "inst-1", Shortcode: "ABC"}); !errors.Is(err, ErrLegalNotApproved) {
		t.Fatalf("err=%v want legal fail-closed", err)
	}
	if _, err := (Disabled{}).Resolve(context.Background(), Request{InstanceID: "inst-1", Shortcode: "ABC"}); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("disabled err=%v", err)
	}
}

func TestCentralContractPerInstance(t *testing.T) {
	mock := &bus.Mock{Handler: func(subject string, payload []byte) ([]byte, error) {
		if subject != "svc.v1.downloader.inst-1.resolve.request" {
			t.Fatalf("subject=%s", subject)
		}
		return json.Marshal(domain.Media{Source: "instagram", Shortcode: "ABC", Kind: domain.MediaVideo,
			CDNURL: "https://cdn.example.invalid/ABC.mp4", Owner: "demo.owner"})
	}}
	c := Central{Bus: mock, Credential: wiring.Credential{InstanceID: "inst-1", BotKind: wiring.BotKind},
		Key: []byte("0123456789abcdef0123"), LegalApproved: true}
	// Another instance's request under this credential is refused.
	if _, err := c.Resolve(context.Background(), Request{InstanceID: "inst-2", Shortcode: "ABC"}); err == nil {
		t.Fatal("cross-instance resolve accepted")
	}
	m, err := c.Resolve(context.Background(), Request{InstanceID: "inst-1", Source: "instagram", Shortcode: "ABC", IdempotencyKey: "k1"})
	if err != nil || m.Owner != "demo.owner" {
		t.Fatalf("media=%+v err=%v", m, err)
	}
}
