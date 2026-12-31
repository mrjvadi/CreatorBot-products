package main

import (
	"context"
	"errors"
	"testing"

	errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"
	"github.com/mrjvadi/platform-sdk-go/natsx"

	"github.com/mrjvadi/memberbot/internal/outbox"
)

// What counts as "ads has it" over a real broker, with ads of either version.
func TestAnEventIsDoneOnlyWhenAdsAnswersForIt(t *testing.T) {
	url := broker(t)
	connect := func(name string) *natsx.Conn {
		c, err := natsx.Connect(url, name, quiet(), identityOption(name))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(c.Close)
		return c
	}
	send := outbox.Request(connect("memberbot"))
	ctx := context.Background()
	if err := send(ctx, "evt.test.none", []byte(`{}`)); err == nil || errors.Is(err, outbox.ErrLater) {
		t.Fatalf("nobody listening: %v", err)
	}
	ads := connect("ads")
	for subject, reply := range map[string]any{
		"evt.test.stored": errorsv1.Ok(struct{}{}),
		"evt.test.later":  errorsv1.Fail[struct{}](errorsv1.New(errorsv1.CodeUnavailable, "not stored")),
		"evt.test.old":    nil, // an ads that only logged the event answers null
	} {
		if err := ads.QueueRespond(subject, "q", func(context.Context, []byte) (any, error) { return reply, nil }); err != nil {
			t.Fatal(err)
		}
	}
	if err := send(ctx, "evt.test.stored", []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if err := send(ctx, "evt.test.old", []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if err := send(ctx, "evt.test.later", []byte(`{}`)); !errors.Is(err, outbox.ErrLater) {
		t.Fatalf("%v", err)
	}
}
