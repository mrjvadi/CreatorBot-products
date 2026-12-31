package inbox

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"strconv"
	"strings"
)

// Callback data is short, signed, and carries no identity: only an action
// and the random thread code (design §7.2). The signature binds instance,
// action and code, so a forged or cross-instance callback is rejected
// before any state is touched; the server still re-checks ownership and
// role on every action (UX standard §6).
//
// Format: ai1.<action>.<code>.<sig>   (code "-" when not thread-scoped)
const callbackPrefix = "ai1"

// Actions used by the Telegram layer.
const (
	ActionCompose       = "compose"
	ActionSend          = "send"
	ActionCancel        = "cancel"
	ActionReply         = "reply"
	ActionContinue      = "cont"
	ActionBlock         = "block"  // ask confirmation
	ActionBlockConfirm  = "blockc" // confirmed
	ActionDelete        = "del"    // ask confirmation
	ActionDeleteConfirm = "delc"   // confirmed
	ActionReport        = "report" // category menu
	ActionReportCat     = "rcat"   // code field is "<code>:<category>"
	ActionClose         = "close"  // ask confirmation
	ActionCloseConfirm  = "closec" // confirmed
	ActionOpen          = "open"   // open a thread from the owner list
	ActionPage          = "page"   // code field is the page number
	ActionBack          = "back"
	ActionHome          = "home"
)

func (s *Service) signCallback(inst InstanceID, action, code string) string {
	if code == "" {
		code = "-"
	}
	mac := hmac.New(sha256.New, s.secret)
	mac.Write([]byte(string(inst) + "|" + action + "|" + code))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil)[:9])
	return callbackPrefix + "." + action + "." + code + "." + sig
}

// SignCallback builds signed callback data for a button.
func (s *Service) SignCallback(inst InstanceID, action, code string) string {
	return s.signCallback(inst, action, code)
}

// SignCallbackForUser binds the signature to the exact user the button
// was minted for: a button forwarded to / pressed by another user fails
// verification before any state is touched (jury defensive-hacker rule).
func (s *Service) SignCallbackForUser(inst InstanceID, userID int64, action, code string) string {
	if code == "" {
		code = "-"
	}
	mac := hmac.New(sha256.New, s.secret)
	mac.Write([]byte(string(inst) + "|" + strconv.FormatInt(userID, 10) + "|" + action + "|" + code))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil)[:9])
	return callbackPrefix + "." + action + "." + code + "." + sig
}

// VerifyCallbackForUser authenticates callback data for this instance
// AND this user.
func (s *Service) VerifyCallbackForUser(inst InstanceID, userID int64, data string) (action, code string, err error) {
	parts := strings.Split(data, ".")
	if len(parts) != 4 || parts[0] != callbackPrefix {
		return "", "", ErrBadCallback
	}
	action, code = parts[1], parts[2]
	want := s.SignCallbackForUser(inst, userID, action, code)
	if !hmac.Equal([]byte(want), []byte(data)) {
		return "", "", ErrBadCallback
	}
	if code == "-" {
		code = ""
	}
	return action, code, nil
}

// VerifyCallback parses and authenticates callback data for this instance.
// Any mismatch — forged, truncated, or minted for another instance —
// returns ErrBadCallback and no action may proceed.
func (s *Service) VerifyCallback(inst InstanceID, data string) (action, code string, err error) {
	parts := strings.Split(data, ".")
	if len(parts) != 4 || parts[0] != callbackPrefix {
		return "", "", ErrBadCallback
	}
	action, code = parts[1], parts[2]
	want := s.signCallback(inst, action, code)
	if !hmac.Equal([]byte(want), []byte(data)) {
		return "", "", ErrBadCallback
	}
	if code == "-" {
		code = ""
	}
	return action, code, nil
}

// PageCode encodes a list page into the code field.
func PageCode(page int) string { return strconv.Itoa(page) }

// ParsePage decodes it; invalid input is page 0.
func ParsePage(code string) int {
	n, err := strconv.Atoi(code)
	if err != nil || n < 0 {
		return 0
	}
	return n
}
