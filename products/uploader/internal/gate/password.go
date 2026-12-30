package gate

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

// Passwords on codes are short — a renter typically sets a PIN and shares it
// with a group. That is exactly the case where a fast hash is useless: a
// four-digit PIN under SHA-256 falls in milliseconds to anyone holding the
// hash, so an attacker who reads the database once has every password. argon2id
// makes each guess cost real memory and time, which turns ten thousand guesses
// into minutes of a whole machine rather than a blink.
//
// The online rate is limited separately, by Lockout. Both are needed: Lockout
// protects against guessing through the bot, this protects against guessing
// from a stolen hash.
//
// # Why the parameters are the smaller of the RFC's two recommendations
//
// RFC 9106 gives two: 64 MiB / t=1, or 19 MiB / t=2 for memory-constrained
// environments. This bot runs in a container with a memory limit, next to
// other renters' bots, on a server agentmanager sizes tightly. At 64 MiB, two
// users typing a password at the same moment would take 128 MiB — more than
// the whole container may have — and the kernel would kill the bot for
// everyone. 19 MiB, and the semaphore below, bound the worst case at about
// 80 MiB no matter how many people guess at once.
//
// The parameters are recorded in each hash, so raising them later does not
// invalidate what is stored.
const (
	argonTime    = 2
	argonMemory  = 19 * 1024 // KiB — RFC 9106 §4, second recommended option
	argonThreads = 1
	argonKeyLen  = 32
	saltLen      = 16

	// maxConcurrentHashes bounds memory: at most this many argon2 runs at
	// once, the rest wait. Guesses beyond it queue rather than fail, so a
	// burst of legitimate users is slowed by milliseconds, not refused.
	maxConcurrentHashes = 4
)

// hashSlots is the semaphore. A buffered channel, because it needs no
// dependency and blocks exactly the way a semaphore should.
var hashSlots = make(chan struct{}, maxConcurrentHashes)

func derive(password string, salt []byte, iterations, memory uint32, threads uint8, keyLen uint32) []byte {
	hashSlots <- struct{}{}
	defer func() { <-hashSlots }()
	return argon2.IDKey([]byte(password), salt, iterations, memory, threads, keyLen)
}

// HashPassword returns a PHC-format argon2id string, as bytes, ready to store.
func HashPassword(password string) ([]byte, error) {
	if strings.TrimSpace(password) == "" {
		return nil, fmt.Errorf("gate: a password cannot be empty")
	}
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return nil, fmt.Errorf("gate: generating salt: %w", err)
	}
	key := derive(password, salt, argonTime, argonMemory, argonThreads, argonKeyLen)

	enc := base64.RawStdEncoding
	return []byte(fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonTime, argonThreads,
		enc.EncodeToString(salt), enc.EncodeToString(key))), nil
}

// CheckPassword reports whether password matches the stored hash.
//
// The comparison is constant-time. The parameters come from the hash itself,
// so a hash made with older settings still verifies after the constants above
// are raised.
//
// It returns false, not an error, for a hash that does not parse: at the
// boundary where this is called, "the stored hash is corrupt" and "wrong
// password" must look the same to the user, or the difference tells them
// which codes have real passwords.
func CheckPassword(hash []byte, password string) bool {
	parts := strings.Split(string(hash), "$")
	// ["", "argon2id", "v=19", "m=...,t=...,p=...", salt, key]
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false
	}
	var memory, iterations uint32
	var threads uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &iterations, &threads); err != nil {
		return false
	}
	enc := base64.RawStdEncoding
	salt, err := enc.DecodeString(parts[4])
	if err != nil {
		return false
	}
	want, err := enc.DecodeString(parts[5])
	if err != nil {
		return false
	}
	got := derive(password, salt, iterations, memory, threads, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}
