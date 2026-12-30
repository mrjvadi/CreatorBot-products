package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/mrjvadi/products/kit/secretbox"

	"github.com/mrjvadi/memberbot/internal/checker"
)

// config is everything memberbotd reads from the environment (DESIGN §۷,
// G-60). The token is in it and is never logged.
type config struct {
	// BotToken is the old single-bot BOT_TOKEN; Tokens is the pool
	// (MEMBERBOT_TOKENS and MEMBERBOT_TOKENS_FILE). poolTokens() merges them.
	BotToken string
	Tokens   []string
	NATSURL  string
	APIBase  string // validated TELEGRAM_API_BASE, "" = api.telegram.org

	PollUpdates bool
	Checker     checker.Config

	// PublisherStateDir keeps each bot's publisher snapshot (channels, post
	// keys, open asks, attributed users); "" keeps it in memory only.
	PublisherStateDir string

	// DatabaseURL and Box turn on adding bots from the panel: without either
	// the pool is what the environment says.
	DatabaseURL string
	Box         *secretbox.Box

	// PlatformKey and ServiceKey turn on posting through helpers
	// (SPEC-POSTER.md): the panel's public key and this service's creator key.
	PlatformKey ed25519.PublicKey
	ServiceKey  string

	HealthAddr string
	Instance   string
	LogLevel   slog.Level
}

func loadConfig() (config, error) {
	c := config{
		BotToken:   strings.TrimSpace(os.Getenv("BOT_TOKEN")),
		NATSURL:    envOr("NATS_URL", "nats://127.0.0.1:4222"),
		HealthAddr: envOr("HEALTH_ADDR", ":8091"),
		Instance:   os.Getenv("INSTANCE_ID"),

		PublisherStateDir: os.Getenv("PUBLISHER_STATE_DIR"),
		DatabaseURL:       strings.TrimSpace(os.Getenv("DATABASE_URL")),
	}
	var err error
	if err = c.readConnection(); err != nil {
		return config{}, err
	}
	if c.Box, err = secretbox.FromEnv("MEMBERBOT_TOKEN_KEY"); err != nil {
		return config{}, fmt.Errorf("config: MEMBERBOT_TOKEN_KEY: %w", err)
	}
	if c.PlatformKey, c.ServiceKey, err = loadPosterKeys(); err != nil {
		return config{}, err
	}
	if c.PollUpdates, err = envBool("POLL_UPDATES", true); err != nil {
		return config{}, err
	}
	k := &c.Checker
	if k.MemberTTL, err = envDur("CACHE_MEMBER_TTL", 10*time.Minute); err != nil {
		return config{}, err
	}
	if k.NonMemberTTL, err = envDur("CACHE_NONMEMBER_TTL", time.Minute); err != nil {
		return config{}, err
	}
	cacheMax, err := envPositive("CACHE_MAX", 100_000)
	if err != nil {
		return config{}, err
	}
	k.CacheMax = int(cacheMax)
	if k.TGRate, err = envRate("TG_RATE", 20); err != nil {
		return config{}, err
	}
	tgBurst, err := envPositive("TG_BURST", 40)
	if err != nil {
		return config{}, err
	}
	k.TGBurst = int(tgBurst)
	if k.CallerRate, err = envRate("CALLER_RATE", 5); err != nil {
		return config{}, err
	}
	callerBurst, err := envPositive("CALLER_BURST", 20)
	if err != nil {
		return config{}, err
	}
	k.CallerBurst = int(callerBurst)
	if k.CallerRates, err = parseCallerRates(os.Getenv("CALLER_RATES")); err != nil {
		return config{}, err
	}
	if c.LogLevel, err = parseLevel(envOr("LOG_LEVEL", "info")); err != nil {
		return config{}, err
	}
	if c.Instance == "" {
		var b [4]byte
		if _, err := rand.Read(b[:]); err != nil {
			return config{}, fmt.Errorf("config: generate instance id: %w", err)
		}
		c.Instance = "memberbotd-" + hex.EncodeToString(b[:])
	}
	return c, nil
}

// loadPosterKeys reads what posting through helpers needs. Both or neither:
// with only one the feature could not work, and saying so beats a silent off.
func loadPosterKeys() (ed25519.PublicKey, string, error) {
	raw := strings.TrimSpace(os.Getenv("PLATFORM_PUBLIC_KEY"))
	service := strings.TrimSpace(os.Getenv("MEMBERBOT_SERVICE_KEY"))
	if raw == "" && service == "" {
		return nil, "", nil
	}
	key, err := hex.DecodeString(raw)
	if err != nil || len(key) != ed25519.PublicKeySize || service == "" {
		return nil, "", fmt.Errorf("config: posting through helpers needs both PLATFORM_PUBLIC_KEY (hex Ed25519) and MEMBERBOT_SERVICE_KEY")
	}
	return key, service, nil
}

// readConnection reads who the bots are and where Telegram is.
func (c *config) readConnection() error {
	var err error
	if c.Tokens, err = loadTokens(os.Getenv("MEMBERBOT_TOKENS"), os.Getenv("MEMBERBOT_TOKENS_FILE")); err != nil {
		return err
	}
	if c.APIBase, err = parseAPIBase(os.Getenv(EnvTelegramAPIBase)); err != nil {
		return fmt.Errorf("config: %w", err)
	}
	return nil
}

// parseCallerRates reads "name:rate,name:rate". The split is at the LAST colon
// because a caller may itself contain one (creator names instances "inst:<id>").
func parseCallerRates(s string) (map[string]float64, error) {
	out := map[string]float64{}
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part == "" {
			continue
		}
		i := strings.LastIndex(part, ":")
		if i <= 0 || i == len(part)-1 {
			return nil, fmt.Errorf("config: CALLER_RATES entry %q must look like name:rate", part)
		}
		rate, err := strconv.ParseFloat(strings.TrimSpace(part[i+1:]), 64)
		if err != nil || rate <= 0 {
			return nil, fmt.Errorf("config: CALLER_RATES rate for %q must be a positive number", part[:i])
		}
		out[strings.TrimSpace(part[:i])] = rate
	}
	return out, nil
}

func parseLevel(s string) (slog.Level, error) {
	var l slog.Level
	if err := l.UnmarshalText([]byte(s)); err != nil {
		return 0, fmt.Errorf("config: LOG_LEVEL must be debug, info, warn or error")
	}
	return l, nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envPositive(key string, fallback int64) (int64, error) {
	v := os.Getenv(key)
	if v == "" {
		return fallback, nil
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("config: %s must be a positive integer", key)
	}
	return n, nil
}

func envRate(key string, fallback float64) (float64, error) {
	v := os.Getenv(key)
	if v == "" {
		return fallback, nil
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || f <= 0 {
		return 0, fmt.Errorf("config: %s must be a positive number", key)
	}
	return f, nil
}

func envBool(key string, fallback bool) (bool, error) {
	v := os.Getenv(key)
	if v == "" {
		return fallback, nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, fmt.Errorf("config: %s must be true or false", key)
	}
	return b, nil
}

func envDur(key string, fallback time.Duration) (time.Duration, error) {
	v := os.Getenv(key)
	if v == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("config: %s must be a positive duration", key)
	}
	return d, nil
}
