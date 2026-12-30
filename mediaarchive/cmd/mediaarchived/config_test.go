package main

import (
	"strings"
	"testing"
)

func setEnv(t *testing.T, kv map[string]string) {
	t.Helper()
	for _, k := range []string{"MEDIAARCHIVE_DSN", "PLATFORM_PRIVATE_KEY", "PLATFORM_PRIVATE_KEY_FILE", "TGAGENT_CALLER_KEY", "TGAGENT_CALLER_KEY_FILE", "ARCHIVE_GROUP_CHAT_ID"} {
		t.Setenv(k, "")
	}
	for k, v := range kv {
		t.Setenv(k, v)
	}
}

func TestTheConfigNeedsEverySecretAndNeverEchoesOne(t *testing.T) {
	good := map[string]string{
		"MEDIAARCHIVE_DSN":      "postgres://u:dsnsecret@h/db",
		"PLATFORM_PRIVATE_KEY":  strings.Repeat("ab", 32),
		"TGAGENT_CALLER_KEY":    "callersecret",
		"ARCHIVE_GROUP_CHAT_ID": "-1006025973267",
	}
	setEnv(t, good)
	if _, err := loadConfig(); err != nil {
		t.Fatal(err)
	}
	for drop := range good {
		env := map[string]string{}
		for k, v := range good {
			if k != drop {
				env[k] = v
			}
		}
		setEnv(t, env)
		_, err := loadConfig()
		if err == nil {
			t.Errorf("config without %s was accepted", drop)
			continue
		}
		for _, s := range []string{"dsnsecret", "callersecret", strings.Repeat("ab", 8)} {
			if strings.Contains(err.Error(), s) {
				t.Errorf("error echoes a secret: %v", err)
			}
		}
	}
	bad := map[string]string{}
	for k, v := range good {
		bad[k] = v
	}
	bad["PLATFORM_PRIVATE_KEY"] = "nothex"
	setEnv(t, bad)
	if _, err := loadConfig(); err == nil || strings.Contains(err.Error(), "nothex") {
		t.Errorf("bad key: %v", err)
	}
}
