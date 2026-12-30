package store_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/mrjvadi/products/uploader/internal/code"
)

// The columns migration 0005 added must survive a save and a read, in the
// single place that reads and writes them.
func TestSharedOptionColumnsRoundTrip(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()

	c := newCode(t, "o1", "opts", "Options")
	c.ProtectContent = true
	c.SortOrder = 3
	c.Gates.MaxTotalDeliveries = 100
	c.Items[0].Kind = code.KindVideo
	c.Items[0].Caption = "hello"
	c.Items[0].CaptionEntities = []code.Entity{{Type: "bold", Offset: 0, Length: 5}, {Type: "text_link", Offset: 1, Length: 2, URL: "https://t.me/x"}}
	c.Items[0].CaptionAbove = true
	c.Items[0].Cover = code.Cover{FileID: "CF", FileUniqueID: "CU", TokenFingerprint: fp}
	c.Items[0].Storage = code.StorageRef{ChatID: -1001, MessageID: 55}
	if err := s.SaveCode(ctx, c); err != nil {
		t.Fatal(err)
	}
	got, err := s.CodeBySlug(ctx, "opts")
	if err != nil {
		t.Fatal(err)
	}
	if !got.ProtectContent || got.SortOrder != 3 || got.Gates.MaxTotalDeliveries != 100 {
		t.Fatalf("code options lost: %+v", got)
	}
	if !reflect.DeepEqual(got.Items[0].CaptionEntities, c.Items[0].CaptionEntities) ||
		!got.Items[0].CaptionAbove || got.Items[0].Cover != c.Items[0].Cover || got.Items[0].Storage != c.Items[0].Storage {
		t.Fatalf("item options lost: %+v", got.Items[0])
	}

	list, err := s.Codes(ctx, 10)
	if err != nil || len(list) != 1 || !list[0].ProtectContent || list[0].Gates.MaxTotalDeliveries != 100 || len(list[0].Items) != 1 {
		t.Fatalf("listing: %+v %v", list, err)
	}
}

func TestAPlainCodeKeepsPlainDefaults(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	if err := s.SaveCode(ctx, newCode(t, "p1", "plain", "Plain")); err != nil {
		t.Fatal(err)
	}
	got, err := s.CodeBySlug(ctx, "plain")
	if err != nil {
		t.Fatal(err)
	}
	it := got.Items[0]
	if got.ProtectContent || got.SortOrder != 0 || got.Gates.MaxTotalDeliveries != 0 ||
		it.CaptionEntities != nil || it.Cover.IsSet() || it.Storage.IsSet() || it.CaptionAbove {
		t.Fatalf("defaults changed: %+v", got)
	}
}

func TestOptionsOfOneInstanceAreInvisibleToAnother(t *testing.T) {
	a := open(t, "inst_A")
	b := openSecond(t, "inst_B")
	ctx := context.Background()
	c := newCode(t, "x1", "secret-opts", "S")
	c.Items[0].Storage = code.StorageRef{ChatID: -1002, MessageID: 9}
	if err := a.SaveCode(ctx, c); err != nil {
		t.Fatal(err)
	}
	if _, err := b.CodeBySlug(ctx, "secret-opts"); err == nil {
		t.Fatal("instance B read A's code with its storage reference")
	}
}

func TestInvalidOptionsAreRefusedBeforeTheDatabase(t *testing.T) {
	s := open(t, "inst_A")
	c := newCode(t, "v1", "invalid", "V")
	c.Items[0].Storage = code.StorageRef{ChatID: -1}
	if err := s.SaveCode(context.Background(), c); err == nil {
		t.Fatal("a half storage reference must be refused")
	}
	c = newCode(t, "v2", "invalid2", "V")
	c.Items[0].Cover = code.Cover{FileID: "CF"}
	if err := s.SaveCode(context.Background(), c); err == nil {
		t.Fatal("a cover without a fingerprint must be refused")
	}
}
