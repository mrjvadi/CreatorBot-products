package webapp_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// launch is initData as Telegram signs it.
func launch(token string, user int64, at time.Time) string {
	f := url.Values{}
	f.Set("auth_date", strconv.FormatInt(at.Unix(), 10))
	f.Set("user", fmt.Sprintf(`{"id":%d,"first_name":"A","username":"u%d"}`, user, user))
	lines := []string{}
	for k := range f {
		lines = append(lines, k+"="+f.Get(k))
	}
	slices.Sort(lines)
	key := hmac.New(sha256.New, []byte("WebAppData"))
	_, _ = key.Write([]byte(token))
	sum := hmac.New(sha256.New, key.Sum(nil))
	_, _ = sum.Write([]byte(strings.Join(lines, "\n")))
	f.Set("hash", hex.EncodeToString(sum.Sum(nil)))
	return f.Encode()
}

type answer struct {
	status int
	body   map[string]any
	raw    string
}

func (a answer) code() string { s, _ := a.body["error"].(string); return s }
