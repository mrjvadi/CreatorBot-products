package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/mrjvadi/products/promo/internal/banner"
	"github.com/mrjvadi/products/promo/internal/store"
	"github.com/mrjvadi/products/promo/internal/testdb"
)

func TestOneInstanceNeverSeesAnothersHelperKeyPostsOrBanners(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	open := func(instance string) *store.Store {
		s, err := store.Open(ctx, db.AppDSN, instance)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		return s
	}
	a, b := open("inst_A"), open("inst_B")
	if err := a.SaveHelperKey(ctx, []byte("one")); err != nil {
		t.Fatal(err)
	}
	if err := a.SaveHelperKey(ctx, []byte("two")); err != nil {
		t.Fatal(err)
	}
	if k, err := a.HelperKey(ctx); err != nil || string(k) != "two" {
		t.Fatal(string(k), err)
	}
	if k, err := b.HelperKey(ctx); err != nil || k != nil {
		t.Fatal("another instance's key", string(k), err)
	}
	banner1, err := a.CreateBanner(ctx, 7, 100, banner.Spec{Name: "x"}, 1)
	if err != nil {
		t.Fatal(err)
	}
	p := store.HelperPost{Chat: -100, Message: 5_000_000_000, Banner: banner1.ID, Helper: "h"}
	if err := a.SaveHelperPost(ctx, p); err != nil {
		t.Fatal(err)
	}
	if got, err := b.HelperPosts(ctx); err != nil || len(got) != 0 {
		t.Fatal("another instance's posts", got, err)
	}
	if err := b.DeleteHelperPost(ctx, p.Chat, p.Message); err != nil {
		t.Fatal(err)
	}
	if got, err := a.HelperPosts(ctx); err != nil || len(got) != 1 || got[0].Message != p.Message {
		t.Fatal(got, err)
	}
	content := banner.Content{Text: "new", Media: &banner.Media{Kind: "photo", FileID: "f"}}
	if _, err := b.SetBannerContent(ctx, banner1.ID, banner1.Version, 9, 200, banner.Spec{Name: "renamed", Content: content}); err == nil {
		t.Fatal("another instance changed the banner")
	}
	got, err := a.SetBannerContent(ctx, banner1.ID, banner1.Version, 9, 200, banner.Spec{Name: "renamed", Content: content})
	if err != nil || got.Main != 200 || got.Source != 9 || got.Content.Media == nil || got.Version != banner1.Version+1 {
		t.Fatal(got, err)
	}
	if _, err := a.SetBannerContent(ctx, banner1.ID, banner1.Version, 9, 201, banner.Spec{Name: "renamed", Content: content}); !errors.Is(err, store.ErrStale) {
		t.Fatal("a stale save", err)
	}
}
