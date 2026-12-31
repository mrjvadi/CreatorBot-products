package pvme

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ValidateInitData verifies Telegram Mini App initData server-side
// (LAW-BOT-PVME-03): secret = HMAC_SHA256("WebAppData", botToken),
// hash = HMAC_SHA256(secret, data-check-string). initDataUnsafe is
// never trusted. Returns validated user id.
func ValidateInitData(initData, botToken string, maxAge time.Duration, now time.Time) (int64, error) {
	if initData == "" || botToken == "" {
		return 0, errors.New("missing initData or token")
	}
	vals, err := url.ParseQuery(initData)
	if err != nil {
		return 0, err
	}
	hash := vals.Get("hash")
	if hash == "" {
		return 0, errors.New("missing hash")
	}
	keys := []string{}
	for k := range vals {
		if k != "hash" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+vals.Get(k))
	}
	secretMac := hmac.New(sha256.New, []byte("WebAppData"))
	secretMac.Write([]byte(botToken))
	mac := hmac.New(sha256.New, secretMac.Sum(nil))
	mac.Write([]byte(strings.Join(parts, "\n")))
	want := hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(want), []byte(strings.ToLower(hash))) {
		return 0, errors.New("bad hash")
	}
	if maxAge > 0 {
		authDate, err := strconv.ParseInt(vals.Get("auth_date"), 10, 64)
		if err != nil || now.Unix()-authDate > int64(maxAge.Seconds()) || authDate > now.Unix()+300 {
			return 0, errors.New("stale auth_date")
		}
	}
	var user struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal([]byte(vals.Get("user")), &user); err != nil || user.ID == 0 {
		return 0, errors.New("bad user")
	}
	return user.ID, nil
}
