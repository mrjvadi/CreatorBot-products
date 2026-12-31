// Package config reads process configuration from the environment.
//
// Fail-closed rule of the platform: a missing required secret stops the
// process instead of running unprotected. Local demo mode is explicit
// (AI_CREDIT_DEMO=1) and uses only fake data and the mock AI provider.
package config

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config is the runtime configuration of one ai-credit instance.
type Config struct {
	InstanceID string
	OwnerID    int64
	Plan       string // free | single | bulk

	// PanelAddr is the listen address of the web panel API.
	PanelAddr string
	// PanelToken authenticates the panel owner. Never logged.
	PanelToken string
	// PanelTokenTTL bounds a panel session token's lifetime.
	PanelTokenTTL time.Duration

	// NATSURL and ServiceSecret are for the platform bus in production.
	// In demo mode an in-process mock bus is used instead.
	NATSURL       string
	ServiceSecret string

	Demo bool
	// LedgerPath is the local persistent ledger snapshot path (demo/sample).
	LedgerPath string
	Production bool
}

// Load reads the environment. In demo mode safe fake defaults are used;
// otherwise instance id and panel token are required.
func Load() (Config, error) {
	c := Config{
		InstanceID:    strings.TrimSpace(os.Getenv("AI_CREDIT_INSTANCE_ID")),
		Plan:          envOr("AI_CREDIT_PLAN", "single"),
		PanelAddr:     envOr("AI_CREDIT_PANEL_ADDR", "127.0.0.1:8091"),
		PanelToken:    os.Getenv("AI_CREDIT_PANEL_TOKEN"),
		PanelTokenTTL: 12 * time.Hour,
		NATSURL:       os.Getenv("NATS_URL"),
		ServiceSecret: os.Getenv("SERVICE_HMAC_SECRET"),
		Demo:          os.Getenv("AI_CREDIT_DEMO") == "1",
		LedgerPath:    os.Getenv("AI_CREDIT_LEDGER_PATH"),
		Production:    os.Getenv("AI_CREDIT_MODE") == "production",
	}
	if v := os.Getenv("AI_CREDIT_OWNER_ID"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return c, errors.New("config: AI_CREDIT_OWNER_ID must be a number")
		}
		c.OwnerID = id
	}
	if c.Demo {
		if c.InstanceID == "" {
			c.InstanceID = "demo-instance"
		}
		return c, nil
	}
	if c.InstanceID == "" {
		return c, errors.New("config: AI_CREDIT_INSTANCE_ID is required (fail-closed)")
	}
	if c.PanelToken == "" {
		return c, errors.New("config: AI_CREDIT_PANEL_TOKEN is required (fail-closed)")
	}
	if c.ServiceSecret == "" {
		return c, errors.New("config: SERVICE_HMAC_SECRET is required (fail-closed)")
	}
	// Production guard: this binary still wires mock AI/botpay/bus in
	// main. Refuse to run outside explicit demo until real central
	// ai-gateway + botpay + persistent ledger adapters are connected.
	// A mock must never look like a sellable production bot.
	return c, errors.New("config: production refused: real ai-gateway/botpay/ledger wiring not connected; mock only in explicit demo (fail-closed)")
}

func envOr(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}
