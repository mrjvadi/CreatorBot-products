// Package helpertest is a stand-in for the platform's helper service on a real
// broker, for the tests of the product's side of it.
package helpertest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os/exec"
	"sync"
	"testing"
	"time"

	errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"
	posterv1 "github.com/mrjvadi/platform-contracts/poster/v1"
	"github.com/mrjvadi/platform-sdk-go/natsx"
)

// What the stand-in accepts.
const (
	Instance = "inst_H"
	Identity = "signed"
	Key      = "key-given-to-inst-H-0123456789abcdef"
)

// Broker starts a NATS server of its own; without the binary the test skips.
func Broker(t testing.TB) *natsx.Conn {
	t.Helper()
	bin, err := exec.LookPath("nats-server")
	if err != nil {
		t.Skip("nats-server is not on PATH")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().(*net.TCPAddr)
	_ = ln.Close()
	cmd := exec.Command(bin, "-a", "127.0.0.1", "-p", fmt.Sprint(addr.Port))
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if c, err := natsx.Connect(fmt.Sprintf("nats://127.0.0.1:%d", addr.Port), "test", slog.New(slog.DiscardHandler)); err == nil {
			t.Cleanup(c.Close)
			return c
		}
	}
	t.Fatal("nats-server did not come up")
	return nil
}

// Service is the member service's helper side as far as the product sees it.
type Service struct {
	mu       sync.Mutex
	Uploaded []byte
	Posts    []posterv1.PostRequest
	Deleted  []int64
	Refuse   error // the answer to every post, when set
	Enrolled int
}

func answer[Req, Res any](t testing.TB, conn *natsx.Conn, subject string, fn func(Req) (Res, error)) {
	t.Helper()
	err := conn.QueueRespond(subject, "memberbot", func(_ context.Context, body []byte) (any, error) {
		var req Req
		if err := json.Unmarshal(body, &req); err != nil {
			return nil, err
		}
		res, err := fn(req)
		var we *errorsv1.Error
		if errors.As(err, &we) {
			return errorsv1.Fail[Res](we), nil
		}
		return errorsv1.Ok(res), err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func badKey(a posterv1.Auth) error {
	if a.Instance == Instance && a.Key == Key {
		return nil
	}
	return errorsv1.New(errorsv1.CodePermissionDenied, "bad key").WithReason(posterv1.ReasonBadKey)
}

// Serve answers the helper subjects on conn.
func Serve(t testing.TB, conn *natsx.Conn) *Service {
	t.Helper()
	s := &Service{}
	answer(t, conn, posterv1.SubjEnroll, func(r posterv1.EnrollRequest) (posterv1.EnrollReply, error) {
		if r.Identity != Identity || r.Instance != Instance {
			return posterv1.EnrollReply{}, errorsv1.New(errorsv1.CodePermissionDenied, "no").WithReason(posterv1.ReasonBadIdentity)
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		s.Enrolled++
		return posterv1.EnrollReply{Key: Key}, nil
	})
	answer(t, conn, posterv1.SubjStatus, func(r posterv1.StatusRequest) (posterv1.StatusReply, error) {
		return posterv1.StatusReply{Available: true}, badKey(r.Auth)
	})
	answer(t, conn, posterv1.SubjMedia, func(r posterv1.MediaRequest) (posterv1.MediaReply, error) {
		if err := r.Validate(); err != nil {
			return posterv1.MediaReply{}, errorsv1.New(errorsv1.CodeInvalidArgument, err.Error())
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		s.Uploaded = append(s.Uploaded, r.Data...)
		return posterv1.MediaReply{Complete: len(s.Uploaded) == r.Size}, nil
	})
	answer(t, conn, posterv1.SubjPost, func(r posterv1.PostRequest) (posterv1.PostReply, error) {
		if err := badKey(r.Auth); err != nil {
			return posterv1.PostReply{}, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		s.Posts = append(s.Posts, r)
		return posterv1.PostReply{MessageID: int64(500 + len(s.Posts))}, s.Refuse
	})
	answer(t, conn, posterv1.SubjDelete, func(r posterv1.MessageRequest) (posterv1.Done, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.Deleted = append(s.Deleted, r.MessageID)
		return posterv1.Done{OK: true}, badKey(r.Auth)
	})
	return s
}
