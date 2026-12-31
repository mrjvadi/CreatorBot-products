//go:build demo

package pvme

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"strconv"
	"strings"
)

// MakeInitData builds signed initData for local tests/demo only.
func MakeInitData(userID int64, botToken string, authDate int64) string {
	user := `{"id":` + strconv.FormatInt(userID, 10) + `,"first_name":"Demo"}`
	vals := url.Values{}
	vals.Set("auth_date", strconv.FormatInt(authDate, 10))
	vals.Set("query_id", "demo")
	vals.Set("user", user)
	keys := []string{"auth_date", "query_id", "user"}
	parts := []string{}
	for _, k := range keys {
		parts = append(parts, k+"="+vals.Get(k))
	}
	secretMac := hmac.New(sha256.New, []byte("WebAppData"))
	secretMac.Write([]byte(botToken))
	mac := hmac.New(sha256.New, secretMac.Sum(nil))
	mac.Write([]byte(strings.Join(parts, "\n")))
	vals.Set("hash", hex.EncodeToString(mac.Sum(nil)))
	return vals.Encode()
}
