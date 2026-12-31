package marzneshin_test

import (
	"os"
	"testing"

	productv1 "github.com/mrjvadi/platform-contracts/product/v1"
)

// Test panels live on loopback; the host-only CIDR exception is how the
// SSRF guard is told so, exactly as a host would (LAW-BOT-VPN-08).
func TestMain(m *testing.M) {
	_ = os.Setenv(productv1.EnvOutgoingAllowPrivateCIDRs, "127.0.0.0/8,::1/128")
	os.Exit(m.Run())
}
