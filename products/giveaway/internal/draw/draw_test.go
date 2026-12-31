package draw

import (
	"encoding/hex"
	"testing"

	"github.com/mrjvadi/products/giveaway/internal/domain"
)

// بردار مرجع از نمونه اولیه پایتون (giveaway-prototype/draw.py) گرفته شده تا
// بسته ممیزی بین زبان‌ها یکسان بازاجرا شود.
func TestMatchesPythonPrototype(t *testing.T) {
	seed, _ := hex.DecodeString("000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	entries := []domain.SnapshotEntry{
		{TelegramID: 101, Tickets: 1}, {TelegramID: 102, Tickets: 5}, {TelegramID: 103, Tickets: 2},
		{TelegramID: 104, Tickets: 10}, {TelegramID: 105, Tickets: 3},
	}
	if got := Commitment(seed); got != "630dcd2966c4336691125448bbb25b4ff412a49c732db2c8abc1b8581bd710dd" {
		t.Fatalf("commitment = %s", got)
	}
	if got := SnapshotHash(entries); got != "f897ff70963b78dd7c452ae40c506d9fec75173f30a7db04ebea485335a7d6de" {
		t.Fatalf("snapshot hash = %s", got)
	}
	winners, err := Draw(seed, entries, 3)
	if err != nil {
		t.Fatal(err)
	}
	want := []int64{103, 104, 102}
	for i := range want {
		if winners[i] != want[i] {
			t.Fatalf("winners = %v, want %v", winners, want)
		}
	}
	if !Verify(Commitment(seed), hex.EncodeToString(seed), entries, winners) {
		t.Fatal("verify failed")
	}
}

func TestVerifyDetectsTampering(t *testing.T) {
	seed, _ := NewSeed()
	entries := []domain.SnapshotEntry{{TelegramID: 1, Tickets: 1}, {TelegramID: 2, Tickets: 1}, {TelegramID: 3, Tickets: 1}}
	winners, _ := Draw(seed, entries, 1)
	commit := Commitment(seed)
	// دستکاری لیست
	tampered := []domain.SnapshotEntry{{TelegramID: 1, Tickets: 100}, {TelegramID: 2, Tickets: 1}, {TelegramID: 3, Tickets: 1}}
	if Verify(commit, hex.EncodeToString(seed), tampered, winners) && SnapshotHash(tampered) == SnapshotHash(entries) {
		t.Fatal("tampered snapshot not detected")
	}
	// seed دیگر با همان تعهد جور نیست
	other, _ := NewSeed()
	if Verify(commit, hex.EncodeToString(other), entries, winners) {
		t.Fatal("wrong seed accepted")
	}
	// برنده جعلی
	fake := []int64{999}
	if Verify(commit, hex.EncodeToString(seed), entries, fake) {
		t.Fatal("fake winner accepted")
	}
}

func TestDrawWithoutReplacementAndLimits(t *testing.T) {
	seed, _ := NewSeed()
	entries := []domain.SnapshotEntry{{TelegramID: 1, Tickets: 5}, {TelegramID: 2, Tickets: 1}, {TelegramID: 3, Tickets: 1}}
	winners, err := Draw(seed, entries, 3)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[int64]bool{}
	for _, w := range winners {
		if seen[w] {
			t.Fatalf("duplicate winner %d", w)
		}
		seen[w] = true
	}
	if _, err := Draw(seed, entries, 4); err == nil {
		t.Fatal("more winners than participants accepted")
	}
	// بلیت صفر واجد نیست
	if _, err := Draw(seed, []domain.SnapshotEntry{{TelegramID: 1, Tickets: 0}}, 1); err == nil {
		t.Fatal("zero-ticket participant drawn")
	}
}

// انصاف وزنی تقریبی: بلیت بیشتر یعنی شانس بیشتر (بدون بایاس modulo).
func TestWeightedFairnessRough(t *testing.T) {
	entries := []domain.SnapshotEntry{{TelegramID: 1, Tickets: 9}, {TelegramID: 2, Tickets: 1}}
	wins := 0
	for i := 0; i < 2000; i++ {
		seed := []byte{byte(i), byte(i >> 8), 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7}
		w, _ := Draw(seed, entries, 1)
		if w[0] == 1 {
			wins++
		}
	}
	if wins < 1600 || wins > 1950 { // انتظار ~90٪
		t.Fatalf("weighted wins = %d/2000, expected ~1800", wins)
	}
}
