package main

import (
	"context"
	"log/slog"
	"path/filepath"
	"strconv"

	memberv1 "github.com/mrjvadi/platform-contracts/member/v1"
	"github.com/mrjvadi/platform-sdk-go/natsx"

	"github.com/mrjvadi/memberbot/internal/outbox"
)

// openQueue opens the durable queue next to the publisher snapshots. A state
// directory that cannot be used costs durability, not the membership checks.
func openQueue(cfg config, conn *natsx.Conn, log *slog.Logger) *outbox.Outbox {
	o := outbox.Options{Send: outbox.Request(conn.Raw()), Log: log}
	if cfg.PublisherStateDir != "" {
		o.Path = filepath.Join(cfg.PublisherStateDir, "outbox.jsonl")
	}
	q, err := outbox.Open(o)
	if err == nil {
		return q
	}
	log.Error("the state directory cannot be used: joins not yet confirmed by ads will be LOST on a restart", "err", err)
	o.Path = ""
	q, _ = outbox.Open(o) // a queue in memory cannot fail to open
	return q
}

// confirmed publishes the pool's events, keeping the coverage changes until
// ads confirms them: the time of a loss decides which joins and stays count.
type confirmed struct {
	conn  *natsx.Conn
	queue *outbox.Outbox
}

func (c confirmed) Publish(ctx context.Context, subject string, payload any) error {
	if e, ok := payload.(memberv1.StandingChanged); ok && subject == memberv1.SubjStandingChanged {
		return c.queue.Add(subject, "chat:"+strconv.FormatInt(e.ChatID, 10), e, true)
	}
	return c.conn.Publish(ctx, subject, payload)
}
