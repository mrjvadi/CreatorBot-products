package hostline

import (
	"strconv"
	"strings"
	"time"

	"github.com/mrjvadi/products/vpn/internal/jalali"
)

// Variables are the names a remark or an address may carry.
func Variables() []string {
	return []string{"USERNAME", "SERVER_IP", "SERVER_IPV6", "PROTOCOL", "TRANSPORT", "DATA_USAGE", "DATA_LIMIT", "DATA_LEFT",
		"DAYS_LEFT", "EXPIRE_DATE", "JALALI_EXPIRE_DATE", "TIME_LEFT", "STATUS_EMOJI", "USAGE_PERCENTAGE"}
}

// Account is what the variables say about one service.
type Account struct {
	Username string
	Status   string
	Used     int64
	Total    int64 // 0 = unlimited
	Expires  *time.Time
	Now      time.Time
}

const unlimited = "∞"

// values are the account's variables; server, protocol and transport come
// from the line being made.
func (a Account) values(protocol, transport, server string) map[string]string {
	v := map[string]string{"USERNAME": a.Username, "PROTOCOL": protocol, "TRANSPORT": transport,
		"DATA_USAGE": size(a.Used), "DATA_LIMIT": unlimited, "DATA_LEFT": unlimited, "USAGE_PERCENTAGE": unlimited,
		"DAYS_LEFT": unlimited, "TIME_LEFT": unlimited, "EXPIRE_DATE": unlimited, "JALALI_EXPIRE_DATE": unlimited,
		"STATUS_EMOJI": emoji(a.Status), "SERVER_IP": "", "SERVER_IPV6": ""}
	if strings.Contains(server, ":") {
		v["SERVER_IPV6"] = server
	} else {
		v["SERVER_IP"] = server
	}
	if a.Total > 0 {
		v["DATA_LIMIT"], v["DATA_LEFT"] = size(a.Total), size(max(a.Total-a.Used, 0))
		v["USAGE_PERCENTAGE"] = strconv.FormatInt(min(a.Used*100/a.Total, 100), 10) + "%"
	}
	a.dates(v)
	return v
}

func (a Account) dates(v map[string]string) {
	if a.Status == "on_hold" {
		v["EXPIRE_DATE"], v["JALALI_EXPIRE_DATE"] = "-", "-"
		return
	}
	if a.Expires == nil {
		return
	}
	left := max(a.Expires.Sub(a.Now), 0)
	days := int(left / (24 * time.Hour))
	v["DAYS_LEFT"] = strconv.Itoa(days)
	v["TIME_LEFT"] = strconv.Itoa(days) + "d " + strconv.Itoa(int(left/time.Hour)%24) + "h"
	v["EXPIRE_DATE"] = a.Expires.Format("2006-01-02")
	y, m, d := jalali.FromGregorian(a.Expires.Year(), int(a.Expires.Month()), a.Expires.Day())
	v["JALALI_EXPIRE_DATE"] = strconv.Itoa(y) + "-" + pad(m) + "-" + pad(d)
}

func pad(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

func size(b int64) string {
	units := []string{"B", "KB", "MB", "GB", "TB"}
	f, i := float64(b), 0
	for f >= 1024 && i < len(units)-1 {
		f, i = f/1024, i+1
	}
	return strings.TrimSuffix(strconv.FormatFloat(f, 'f', 1, 64), ".0") + " " + units[i]
}

func emoji(status string) string {
	switch status {
	case "active":
		return "✅"
	case "expired":
		return "⌛"
	case "limited":
		return "🪫"
	case "on_hold":
		return "🔌"
	}
	return "❌"
}

// Expand replaces {NAME} with its value in one pass: a value is never read
// again, and a name that is not on the list stays as written.
func Expand(template string, values map[string]string) string {
	var b strings.Builder
	for {
		open := strings.IndexByte(template, '{')
		if open < 0 {
			break
		}
		end := strings.IndexByte(template[open:], '}')
		if end < 0 {
			break
		}
		name := template[open+1 : open+end]
		val, ok := values[name]
		if !ok {
			b.WriteString(template[:open+1])
			template = template[open+1:]
			continue
		}
		b.WriteString(template[:open])
		b.WriteString(val)
		template = template[open+end+1:]
	}
	b.WriteString(template)
	return b.String()
}
