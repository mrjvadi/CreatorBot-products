package config

import "testing"

func TestProductionGuardRefusesMock(t *testing.T) {
	t.Setenv("AI_CREDIT_DEMO", "")
	t.Setenv("AI_CREDIT_MODE", "production")
	t.Setenv("AI_CREDIT_INSTANCE_ID", "inst-1")
	t.Setenv("AI_CREDIT_PANEL_TOKEN", "sample-token")
	t.Setenv("SERVICE_HMAC_SECRET", "sample-secret")
	if _, err := Load(); err == nil {
		t.Fatal("production with mock wiring must be refused")
	}
}

func TestDemoExplicitAllowed(t *testing.T) {
	t.Setenv("AI_CREDIT_DEMO", "1")
	cfg, err := Load()
	if err != nil || !cfg.Demo {
		t.Fatalf("demo: cfg=%+v err=%v", cfg, err)
	}
}
