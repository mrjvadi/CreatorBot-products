package texts

import (
	"context"
	"strings"
	"testing"
)

func TestUsageOfAnUnusedServiceIsZeroNotUnlimited(t *testing.T) {
	ctx := context.Background()
	for total, want := range map[int64]string{10 * gib: "0 مگابایت از 10 گیگابایت", 0: "0 مگابایت، بدون سقف"} {
		if got := Usage(ctx, 0, total); !strings.HasPrefix(got, want) {
			t.Errorf("Usage(0, %d) = %q, want %q", total, got, want)
		}
	}
	if got := Volume(ctx, 0); got != "نامحدود" {
		t.Errorf("Volume(0) = %q", got)
	}
}
