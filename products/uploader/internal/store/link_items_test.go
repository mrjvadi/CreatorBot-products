package store_test

import (
	"context"
	"testing"

	"github.com/mrjvadi/products/uploader/internal/code"
)

func TestALinkItemRoundTripsAndSurvivesSaveCode(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	codeWith(t, s, "c1", "one", 1)
	link, err := code.NewLinkItem("https://youtu.be/abc?si=1", "", "قسمت 1")
	if err != nil {
		t.Fatal(err)
	}
	pos, err := s.AddItem(ctx, "c1", link)
	if err != nil || pos != 1 {
		t.Fatalf("pos=%d err=%v", pos, err)
	}
	c, err := s.Code(ctx, "c1")
	if err != nil {
		t.Fatal(err)
	}
	got := c.Items[1]
	if got.Kind != code.KindLink || got.Link.URL != "https://youtu.be/abc?si=1" || got.Link.Text != code.LinkTextYouTube || got.Caption != "قسمت 1" {
		t.Fatalf("link item: %+v", got)
	}
	if err := c.DeliverableWith("0000000000000001"); err == nil {
		t.Fatal("the file item of another token must still be stale")
	}
	// Saving the whole code again keeps it.
	if err := s.SaveCode(ctx, c); err != nil {
		t.Fatal(err)
	}
	c2, _ := s.Code(ctx, "c1")
	if c2.Items[1].Link != got.Link {
		t.Fatalf("lost on SaveCode: %+v", c2.Items[1])
	}
}

func TestALinkItemWithoutAnHTTPSAddressIsRefusedByTheDatabase(t *testing.T) {
	s := open(t, "inst_A")
	codeWith(t, s, "c1", "one", 0)
	bad := code.Item{Kind: code.KindLink, Link: code.Link{URL: "http://x.com/a", Text: "x"}}
	if _, err := s.AddItem(context.Background(), "c1", bad); err == nil {
		t.Fatal("an http link must not be stored")
	}
}
