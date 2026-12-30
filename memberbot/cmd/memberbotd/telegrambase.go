package main

import (
	"fmt"
	"net/url"
	"strings"
)

// EnvTelegramAPIBase optionally points memberbot at another Bot API server.
// Unset or empty means api.telegram.org.
//
// Why it exists: a self-hosted Bot API server
// (https://core.telegram.org/bots/api#using-a-local-bot-api-server) is the
// operator's choice, and it lets the dev stack and the tests aim the bot at a
// fake. It is infrastructure, so it comes from the host's env file, never from
// a caller.
const EnvTelegramAPIBase = "TELEGRAM_API_BASE"

// parseAPIBase validates TELEGRAM_API_BASE. Empty (after trimming) returns ""
// meaning "use the default". Otherwise it must be an absolute http or https URL
// with a host and no query or fragment; a trailing slash is tolerated. The
// error never contains the raw value beyond what url.Parse reports, and the
// bot token is not involved at all.
func parseAPIBase(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("%s is not a valid URL", EnvTelegramAPIBase)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("%s must be an absolute http or https URL", EnvTelegramAPIBase)
	}
	if u.Host == "" || u.Hostname() == "" {
		return "", fmt.Errorf("%s must include a host", EnvTelegramAPIBase)
	}
	if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(raw, "#") {
		return "", fmt.Errorf("%s must not have a query or fragment", EnvTelegramAPIBase)
	}
	if u.User != nil {
		return "", fmt.Errorf("%s must not carry credentials", EnvTelegramAPIBase)
	}
	return strings.TrimRight(raw, "/"), nil
}
