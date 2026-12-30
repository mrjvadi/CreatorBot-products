package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"testing"
)

func TestConfigTakesThePlatformKeyAsTheProductsDoAndNeedsAnAdmin(t *testing.T) {
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	env := map[string]string{"DATABASE_URL": "d", "NATS_URL": "n", "SERVICE_HMAC_SECRET": "s",
		"PLATFORM_PUBLIC_KEY": hex.EncodeToString(pub), "PLATFORM_ADMINS": "1, 2"}
	get := func(k string) string { return env[k] }
	c, err := loadConfig(get)
	if err != nil || len(c.admins) != 2 || c.adminAddr != ":8099" || c.healthAddr != ":8098" {
		t.Fatalf("%+v %v", c, err)
	}
	for k, bad := range map[string]string{"PLATFORM_ADMINS": "", "PLATFORM_PUBLIC_KEY": "zz", "DATABASE_URL": " "} {
		good := env[k]
		env[k] = bad
		if _, err := loadConfig(get); err == nil {
			t.Errorf("%s=%q was accepted", k, bad)
		}
		env[k] = good
	}
}
