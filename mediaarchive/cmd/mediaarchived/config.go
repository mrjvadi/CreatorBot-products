package main

import (
	"crypto/ed25519"
	"encoding/hex"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/mrjvadi/mediaarchive/internal/pipeline"
)

// config is everything mediaarchived reads from the environment. Secrets are
// held in it and never logged.
type config struct {
	DSN         string
	NATSURL     string
	Key         ed25519.PrivateKey
	CallerID    string
	CallerKey   string
	GroupChat   int64
	SeedHandle  string
	SeedAccount string
	HealthAddr  string
	Instance    string
	LogLevel    slog.Level
	Pipeline    pipeline.Config
}

func loadConfig() (config, error) {
	c := config{
		DSN:         os.Getenv("MEDIAARCHIVE_DSN"),
		NATSURL:     envOr("NATS_URL", "nats://127.0.0.1:4222"),
		CallerID:    envOr("TGAGENT_CALLER_ID", "media-archive"),
		SeedHandle:  os.Getenv("SEED_SOURCE_HANDLE"),
		SeedAccount: os.Getenv("SEED_SOURCE_ACCOUNT"),
		HealthAddr:  envOr("HEALTH_ADDR", ":8093"),
		Instance:    envOr("INSTANCE_ID", "mediaarchive-1"),
	}
	if c.DSN == "" {
		return config{}, fmt.Errorf("config: MEDIAARCHIVE_DSN is required")
	}
	var err error
	if c.Key, err = platformKey(); err != nil {
		return config{}, err
	}
	if c.CallerKey, err = secret("TGAGENT_CALLER_KEY"); err != nil {
		return config{}, err
	}
	if c.GroupChat, err = strconv.ParseInt(os.Getenv("ARCHIVE_GROUP_CHAT_ID"), 10, 64); err != nil || c.GroupChat == 0 {
		return config{}, fmt.Errorf("config: ARCHIVE_GROUP_CHAT_ID must be the central group's numeric id")
	}
	if c.LogLevel, err = parseLevel(envOr("LOG_LEVEL", "info")); err != nil {
		return config{}, err
	}
	if c.Pipeline, err = pipelineConfig(c.GroupChat); err != nil {
		return config{}, err
	}
	if (c.SeedHandle == "") != (c.SeedAccount == "") {
		return config{}, fmt.Errorf("config: SEED_SOURCE_HANDLE and SEED_SOURCE_ACCOUNT go together")
	}
	return c, nil
}

func pipelineConfig(group int64) (pipeline.Config, error) {
	var (
		p   = pipeline.Config{GroupChat: group}
		err error
	)
	if p.FlowTimeout, err = envDur("FLOW_TIMEOUT", 0); err != nil {
		return p, err
	}
	if p.PollEvery, err = envDur("POLL_EVERY", 0); err != nil {
		return p, err
	}
	if p.GlobalGap, err = envDur("GLOBAL_GAP", 0); err != nil {
		return p, err
	}
	return p, nil
}

// secret reads NAME, or the file named by NAME_FILE.
func secret(name string) (string, error) {
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		return v, nil
	}
	if path := os.Getenv(name + "_FILE"); path != "" {
		b, err := os.ReadFile(path) //nolint:gosec // path comes from the operator's own environment
		if err != nil {
			return "", fmt.Errorf("config: %s_FILE is not readable", name)
		}
		if v := strings.TrimSpace(string(b)); v != "" {
			return v, nil
		}
	}
	return "", fmt.Errorf("config: %s (or %s_FILE) is required", name, name)
}

// platformKey is the Ed25519 key catalog pages are signed with: the same
// 32-byte seed, hex encoded, that ads signs sponsor slots with.
func platformKey() (ed25519.PrivateKey, error) {
	v, err := secret("PLATFORM_PRIVATE_KEY")
	if err != nil {
		return nil, err
	}
	seed, err := hex.DecodeString(v)
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("config: PLATFORM_PRIVATE_KEY must be %d hex-encoded bytes", ed25519.SeedSize)
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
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

func parseLevel(s string) (slog.Level, error) {
	var l slog.Level
	if err := l.UnmarshalText([]byte(s)); err != nil {
		return 0, fmt.Errorf("config: LOG_LEVEL %q is not a level", s)
	}
	return l, nil
}
