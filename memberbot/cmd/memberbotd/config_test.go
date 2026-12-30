package main

import (
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestDefaultsAreTheOnesInTheDesign(t *testing.T) {
	for _, k := range []string{"BOT_TOKEN", "MEMBERBOT_TOKENS", "MEMBERBOT_TOKENS_FILE", "NATS_URL", "TELEGRAM_API_BASE", "POLL_UPDATES", "CACHE_MEMBER_TTL", "CACHE_NONMEMBER_TTL",
		"CACHE_MAX", "TG_RATE", "TG_BURST", "CALLER_RATE", "CALLER_BURST", "CALLER_RATES", "HEALTH_ADDR", "INSTANCE_ID", "LOG_LEVEL"} {
		t.Setenv(k, "")
	}
	c, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	k := c.Checker
	if !c.PollUpdates || k.MemberTTL != 10*time.Minute || k.NonMemberTTL != time.Minute || k.CacheMax != 100000 ||
		k.TGRate != 20 || k.TGBurst != 40 || k.CallerRate != 5 || k.CallerBurst != 20 || len(k.CallerRates) != 0 ||
		c.HealthAddr != ":8091" || c.NATSURL != "nats://127.0.0.1:4222" || c.APIBase != "" || c.BotToken != "" ||
		c.LogLevel != slog.LevelInfo {
		t.Fatalf("%+v", c)
	}
	if !strings.HasPrefix(c.Instance, "memberbotd-") {
		t.Fatalf("instance = %q", c.Instance)
	}
}

func TestEveryKnobIsReadFromItsEnvName(t *testing.T) {
	t.Setenv("BOT_TOKEN", " 1:abc ")
	t.Setenv("NATS_URL", "nats://n:4222")
	t.Setenv("TELEGRAM_API_BASE", "http://faketg:8080/")
	t.Setenv("POLL_UPDATES", "false")
	t.Setenv("CACHE_MEMBER_TTL", "30m")
	t.Setenv("CACHE_NONMEMBER_TTL", "5s")
	t.Setenv("CACHE_MAX", "7")
	t.Setenv("TG_RATE", "2.5")
	t.Setenv("TG_BURST", "9")
	t.Setenv("CALLER_RATE", "3")
	t.Setenv("CALLER_BURST", "4")
	t.Setenv("CALLER_RATES", "ads:50, inst:abc:7")
	t.Setenv("HEALTH_ADDR", ":9")
	t.Setenv("INSTANCE_ID", "m1")
	t.Setenv("LOG_LEVEL", "debug")
	c, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	k := c.Checker
	if c.BotToken != "1:abc" || c.NATSURL != "nats://n:4222" || c.APIBase != "http://faketg:8080" || c.PollUpdates ||
		k.MemberTTL != 30*time.Minute || k.NonMemberTTL != 5*time.Second || k.CacheMax != 7 || k.TGRate != 2.5 || k.TGBurst != 9 ||
		k.CallerRate != 3 || k.CallerBurst != 4 || k.CallerRates["ads"] != 50 || k.CallerRates["inst:abc"] != 7 ||
		c.HealthAddr != ":9" || c.Instance != "m1" || c.LogLevel != slog.LevelDebug {
		t.Fatalf("%+v", c)
	}
}

func TestBadValuesAreRefusedAtStartup(t *testing.T) {
	for name, kv := range map[string][2]string{
		"base not a url":         {"TELEGRAM_API_BASE", "ftp://x"},
		"base with credentials":  {"TELEGRAM_API_BASE", "http://u:p@x"},
		"poll flag":              {"POLL_UPDATES", "maybe"},
		"ttl":                    {"CACHE_MEMBER_TTL", "forever"},
		"zero ttl":               {"CACHE_NONMEMBER_TTL", "0s"},
		"cache max":              {"CACHE_MAX", "0"},
		"rate zero":              {"TG_RATE", "0"},
		"burst":                  {"CALLER_BURST", "-1"},
		"caller rates no colon":  {"CALLER_RATES", "ads"},
		"caller rates bad rate":  {"CALLER_RATES", "ads:fast"},
		"caller rates zero rate": {"CALLER_RATES", "ads:0"},
		"log level":              {"LOG_LEVEL", "loud"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(kv[0], kv[1])
			if _, err := loadConfig(); err == nil {
				t.Fatal("accepted")
			}
		})
	}
}

func TestAConfigErrorNeverQuotesTheToken(t *testing.T) {
	t.Setenv("BOT_TOKEN", "123:SECRETVALUE")
	t.Setenv("CACHE_MAX", "x")
	_, err := loadConfig()
	if err == nil || strings.Contains(err.Error(), "SECRETVALUE") {
		t.Fatalf("%v", err)
	}
}
