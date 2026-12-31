// Package draw قرعه قابل ممیزی commit-reveal است؛ دقیقاً همان مشخصات نمونه
// اولیه پایتون (giveaway-prototype/draw.py) تا بسته ممیزی بین زبان‌ها بازاجرا شود:
//
//  1. موقع انتشار: seed تصادفی 32 بایتی ساخته و SHA256(seed) به‌عنوان تعهد منتشر می‌شود.
//  2. موقع بستن: لیست واجدین فریز و هش آن قبل از قرعه منتشر می‌شود.
//  3. برنده‌ها با DRBG قطعی HMAC-SHA256 (کلید=seed، پیام=snapshot|counter|attempt)،
//     وزن‌دار بر اساس بلیت، بدون جایگزینی و با rejection sampling انتخاب می‌شوند.
//  4. seed افشا می‌شود؛ هر کسی با Verify قرعه را بازاجرا می‌کند.
//
// محدودیت صادقانه: commit-reveal ثابت می‌کند seed و لیست بعد از تعهد عوض نشده‌اند،
// نه اینکه seed از اول «خوب» انتخاب شده. چون seed را سرور پلتفرم می‌سازد نه
// برگزارکننده، ریسک عملی پایین است؛ انتروپی بیرونی (هش بلاک TON) کار نسخه بعد است.
package draw

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"sort"

	"github.com/mrjvadi/products/giveaway/internal/domain"
)

// NewSeed یک seed تازه از CSPRNG سیستم می‌سازد.
func NewSeed() ([]byte, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	return b, nil
}

// Commitment تعهد عمومی seed است: SHA256(seed) به صورت hex.
func Commitment(seed []byte) string {
	h := sha256.Sum256(seed)
	return hex.EncodeToString(h[:])
}

// SnapshotHash هش لیست واجدین است: SHA256(JSON فشرده [[telegram_id,tickets],…] مرتب).
// قالب دقیقاً مثل نمونه پایتون است: json.dumps(sorted(entries), separators=(",",":")).
func SnapshotHash(entries []domain.SnapshotEntry) string {
	sorted := sortedPositive(entries)
	pairs := make([][2]int64, len(sorted))
	for i, e := range sorted {
		pairs[i] = [2]int64{e.TelegramID, int64(e.Tickets)}
	}
	canon, _ := json.Marshal(pairs)
	h := sha256.Sum256(canon)
	return hex.EncodeToString(h[:])
}

func sortedPositive(entries []domain.SnapshotEntry) []domain.SnapshotEntry {
	out := make([]domain.SnapshotEntry, 0, len(entries))
	for _, e := range entries {
		if e.Tickets > 0 {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TelegramID < out[j].TelegramID })
	return out
}

var ErrTooManyWinners = errors.New("draw: more winners than eligible participants")

// Draw برنده‌ها را به ترتیب انتخاب می‌کند (وزن‌دار، بدون جایگزینی).
func Draw(seed []byte, entries []domain.SnapshotEntry, winners int) ([]int64, error) {
	pool := sortedPositive(entries)
	if winners < 0 || winners > len(pool) {
		return nil, ErrTooManyWinners
	}
	snap := SnapshotHash(pool)
	out := make([]int64, 0, winners)
	for counter := 0; counter < winners; counter++ {
		total := 0
		for _, e := range pool {
			total += e.Tickets
		}
		r := randBelow(seed, snap, counter, total)
		acc := 0
		for i, e := range pool {
			acc += e.Tickets
			if r < acc {
				out = append(out, e.TelegramID)
				pool = append(pool[:i], pool[i+1:]...)
				break
			}
		}
	}
	return out, nil
}

// randBelow عدد یکنواخت در [0,n) از HMAC(seed, "snap|counter|attempt") با
// rejection sampling می‌سازد تا بایاس modulo نداشته باشیم.
func randBelow(seed []byte, snap string, counter, n int) int {
	bigN := big.NewInt(int64(n))
	limit := new(big.Int).Lsh(big.NewInt(1), 256)
	limit.Sub(limit, new(big.Int).Mod(limit, bigN))
	for attempt := 0; ; attempt++ {
		mac := hmac.New(sha256.New, seed)
		fmt.Fprintf(mac, "%s|%d|%d", snap, counter, attempt)
		x := new(big.Int).SetBytes(mac.Sum(nil))
		if x.Cmp(limit) < 0 {
			return int(new(big.Int).Mod(x, bigN).Int64())
		}
	}
}

// Verify بسته ممیزی را راستی‌آزمایی می‌کند: تعهد با seed می‌خواند و بازاجرای
// قرعه روی همان لیست، همان برنده‌ها را می‌دهد.
func Verify(commitment, seedHex string, entries []domain.SnapshotEntry, claimed []int64) bool {
	seed, err := hex.DecodeString(seedHex)
	if err != nil || Commitment(seed) != commitment {
		return false
	}
	got, err := Draw(seed, entries, len(claimed))
	if err != nil || len(got) != len(claimed) {
		return false
	}
	for i := range got {
		if got[i] != claimed[i] {
			return false
		}
	}
	return true
}
