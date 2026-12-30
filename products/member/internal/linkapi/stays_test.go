package linkapi_test

import (
	"context"
	"errors"
	"testing"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"

	"github.com/mrjvadi/products/kit/link"
	"github.com/mrjvadi/products/kit/memberlink"
	"github.com/mrjvadi/products/member/internal/linkapi"
	"github.com/mrjvadi/products/member/internal/settings"
)

type handlers map[string]link.Handler

func (h handlers) Handle(op string, f link.Handler) { h[op] = f }

type fakeStays struct{ claimed, fed []string }

func (f *fakeStays) Claim(_ context.Context, peer string, _ int64, name string) error {
	f.claimed = append(f.claimed, peer+"/"+name)
	return nil
}

func (f *fakeStays) Feed(_ context.Context, peer string, _ int64) (memberlink.StaysResult, error) {
	f.fed = append(f.fed, peer)
	return memberlink.StaysResult{}, nil
}

func TestOnlyAPromoBotClaimsLinksAndReadsStays(t *testing.T) {
	h, st, sw := handlers{}, &fakeStays{}, fakeSwitches{}
	linkapi.RegisterStays(h, &fakeInviter{}, st, sw)
	call := func(op, product, body string) error {
		_, err := h[op](context.Background(), link.Pair{Address: product + "-addr", Product: product}, []byte(body))
		return err
	}
	for _, product := range []string{"uploader", "promo"} {
		if err := call(linkv1.OpMemberInvite, product, `{"chat_id":-100,"name":"p1b1"}`); err != nil {
			t.Fatal(err)
		}
	}
	var coded *link.CodedError
	if err := call(memberlink.OpStays, "uploader", `{"after":0}`); !errors.As(err, &coded) || coded.Code != "forbidden" {
		t.Fatal(err)
	}
	if err := call(memberlink.OpStays, "promo", `{"after":0}`); err != nil {
		t.Fatal(err)
	}
	if len(st.claimed) != 1 || st.claimed[0] != "promo-addr/p1b1" || len(st.fed) != 1 || st.fed[0] != "promo-addr" {
		t.Fatalf("%+v", st)
	}
	sw[settings.FeatureLinkPeople] = true
	if err := call(memberlink.OpStays, "promo", `{"after":0}`); !errors.As(err, &coded) || coded.Code != "feature_off" {
		t.Fatal(err)
	}
}
