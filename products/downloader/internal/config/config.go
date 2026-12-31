// Package config loads runtime configuration from the environment and
// fails closed: no instance_id, no start; an expired panel token, no
// panel; production mode refuses to start at all in v1 because the real
// resolver / Telegram transport / NATS wiring are deliberately not built
// yet (mock-only build). Secrets are never logged.
package config

import (
	"errors"
	"os"
	"strconv"
	"time"

	"github.com/mrjvadi/products/downloader/internal/domain"
)

// Config is the validated runtime configuration.
type Config struct {
	InstanceID    string
	Plan          domain.InstancePlan
	PanelAddr     string
	PanelToken    string
	PanelCSRF     string
	PanelExpiry   time.Time
	Workers       int
	QueueCapacity int
}

// Load reads and validates the environment.
func Load() (Config, error) {
	if os.Getenv("MODE") == "production" {
		return Config{}, errors.New(
			"production mode refused: v1 is mock-resolver only; " +
				"real resolver/Telegram/NATS wiring is not built yet")
	}
	c := Config{
		InstanceID: os.Getenv("INSTANCE_ID"),
		Plan:       domain.InstancePlan(os.Getenv("INSTANCE_PLAN")),
		PanelAddr:  getenv("PANEL_ADDR", "127.0.0.1:8091"),
		PanelToken: os.Getenv("PANEL_TOKEN"),
		PanelCSRF:  os.Getenv("PANEL_CSRF"),
		Workers:    8, QueueCapacity: 500,
	}
	if c.InstanceID == "" {
		return Config{}, errors.New("INSTANCE_ID is required (fail-closed)")
	}
	switch c.Plan {
	case domain.PlanFree, domain.PlanPro, domain.PlanBusiness:
	case "":
		c.Plan = domain.PlanFree
	default:
		return Config{}, errors.New("INSTANCE_PLAN must be free|pro|business")
	}
	if c.PanelToken != "" {
		exp, err := strconv.ParseInt(os.Getenv("PANEL_TOKEN_EXPIRES"), 10, 64)
		if err != nil || exp == 0 {
			return Config{}, errors.New("PANEL_TOKEN_EXPIRES (unix) is required with PANEL_TOKEN")
		}
		c.PanelExpiry = time.Unix(exp, 0)
		if time.Now().After(c.PanelExpiry) {
			return Config{}, errors.New("panel token already expired (fail-closed)")
		}
		if c.PanelCSRF == "" {
			return Config{}, errors.New("PANEL_CSRF is required with PANEL_TOKEN")
		}
	}
	if v := os.Getenv("WORKERS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 64 {
			return Config{}, errors.New("WORKERS must be 1..64")
		}
		c.Workers = n
	}
	if v := os.Getenv("QUEUE_CAPACITY"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 10 || n > 100000 {
			return Config{}, errors.New("QUEUE_CAPACITY must be 10..100000")
		}
		c.QueueCapacity = n
	}
	return c, nil
}

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
