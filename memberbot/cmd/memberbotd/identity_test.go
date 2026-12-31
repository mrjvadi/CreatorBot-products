package main

import (
	"encoding/base64"
	"testing"

	"github.com/mrjvadi/platform-sdk-go/identity"
	"github.com/mrjvadi/platform-sdk-go/natsx"
)

// Fake per-service identities for this package's tests (LAW-SECCLOSE-01).
var testKeys, testSeeds = func() (map[string]*identity.Signer, map[string][]byte) {
	out := map[string]*identity.Signer{}
	seeds := map[string][]byte{}
	for _, id := range []string{"panel", "memberbot", "creator", "ads", "inst_noisy", "inst_quiet"} {
		sg, seed, _, err := identity.Generate(id)
		if err != nil {
			panic(err)
		}
		out[id], seeds[id] = sg, seed
	}
	return out, seeds
}()

func testRegistry() identity.Registry {
	raw := ""
	for id, sg := range testKeys {
		if raw != "" {
			raw += ","
		}
		raw += id + "=" + base64.StdEncoding.EncodeToString(sg.Public())
	}
	reg, err := identity.ParseRegistry(raw)
	if err != nil {
		panic(err)
	}
	return reg
}

func setServiceIdentity(t *testing.T, id string) {
	t.Helper()
	t.Setenv("SERVICE_IDENTITY_ID", id)
	t.Setenv("SERVICE_SIGNING_KEY", base64.StdEncoding.EncodeToString(testSeeds[id]))
	t.Setenv("SERVICE_PUBLIC_KEYS", testRegistry().Format())
}

func identityOption(id string) natsx.Option {
	return natsx.WithIdentity(testKeys[id], testRegistry())
}
