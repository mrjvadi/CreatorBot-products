package poster

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"

	errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"
	panelv1 "github.com/mrjvadi/platform-contracts/panel/v1"
	posterv1 "github.com/mrjvadi/platform-contracts/poster/v1"
)

// secret is n random bytes, URL safe.
func secret(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func hashOf(s string) []byte {
	h := sha256.Sum256([]byte(s))
	return h[:]
}

// identity is the person the panel signed for, on this instance.
func (s *Service) identity(instance, token string) (int64, error) {
	id, err := panelv1.Verify(s.Key, token, instance, s.Now())
	if err != nil {
		s.Log.Info("a poster identity was refused", "instance", instance, "err", err)
		return 0, refuse(errorsv1.CodePermissionDenied, posterv1.ReasonBadIdentity, "the identity does not verify")
	}
	return id.TelegramID, nil
}

// Enroll issues the instance's key against the panel's signature.
func (s *Service) Enroll(ctx context.Context, r posterv1.EnrollRequest) (posterv1.EnrollReply, error) {
	var none posterv1.EnrollReply
	if err := r.Validate(); err != nil {
		return none, invalid(err)
	}
	if !s.available(ctx) {
		return none, errOff
	}
	if _, err := s.identity(r.Instance, r.Identity); err != nil {
		return none, err
	}
	if _, err := s.owner(ctx, r.Instance); err != nil {
		return none, err
	}
	key, err := secret(32)
	if err != nil {
		return none, err
	}
	if err := s.Store.SetInstanceKey(ctx, r.Instance, hashOf(key)); err != nil {
		return none, err
	}
	s.Log.Info("an instance enrolled for posting", "instance", r.Instance)
	return posterv1.EnrollReply{Key: key}, nil
}

// authenticate checks that the feature exists and the instance's key.
func (s *Service) authenticate(ctx context.Context, a posterv1.Auth) error {
	if err := a.Validate(); err != nil {
		return invalid(err)
	}
	if !s.available(ctx) {
		return errOff
	}
	stored, err := s.Store.InstanceKey(ctx, a.Instance)
	if err != nil {
		return err
	}
	if stored == nil || subtle.ConstantTimeCompare(stored, hashOf(a.Key)) != 1 {
		return errBadKey
	}
	return nil
}

// owner is who creator says rents the instance. A stopped instance posts nothing.
func (s *Service) owner(ctx context.Context, instance string) (int64, error) {
	owner, running, err := s.Creator.Owner(ctx, instance)
	switch {
	case err != nil:
		s.Log.Warn("creator did not answer", "instance", instance, "err", err)
		return 0, unavailable("the platform could not tell who owns this bot")
	case owner <= 0:
		return 0, errBadKey
	case !running:
		return 0, refuse(errorsv1.CodeFailedPrecondition, posterv1.ReasonNotRunning, "the bot is not running")
	}
	return owner, nil
}

// asOwner authenticates and finds the owner.
func (s *Service) asOwner(ctx context.Context, a posterv1.Auth) (int64, error) {
	if err := s.authenticate(ctx, a); err != nil {
		return 0, err
	}
	return s.owner(ctx, a.Instance)
}

// Status says whether helpers can be used. Off is an answer, not an error.
func (s *Service) Status(ctx context.Context, r posterv1.StatusRequest) (posterv1.StatusReply, error) {
	err := s.authenticate(ctx, r.Auth)
	switch {
	case errors.Is(err, errOff):
		return posterv1.StatusReply{}, nil
	case err != nil:
		return posterv1.StatusReply{}, err
	}
	return posterv1.StatusReply{Available: true}, nil
}
