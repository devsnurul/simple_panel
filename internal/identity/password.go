package identity

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

// OWASP's Argon2id baseline: enough memory cost to hurt an attacker while a
// small VPS can still serve logins.
const (
	argonMemory  = 19 * 1024
	argonTime    = 2
	argonThreads = 1
	saltLength   = 16
	keyLength    = 32
)

// hashSlots bounds memory use when many logins arrive together.
var hashSlots = make(chan struct{}, 4)

// dummyHash is verified for unknown accounts so they take as long as real ones.
var dummyHash = hashPassword(rand.Text())

var errMalformedHash = errors.New("malformed password hash")

func hashPassword(password string) string {
	salt := make([]byte, saltLength)
	rand.Read(salt) // never fails: crypto/rand aborts the process instead
	key := derive(password, salt, argonTime, argonMemory, argonThreads)
	enc := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version,
		argonMemory, argonTime, argonThreads, enc.EncodeToString(salt), enc.EncodeToString(key))
}

func verifyPassword(encoded, password string) (bool, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" || parts[2] != fmt.Sprintf("v=%d", argon2.Version) {
		return false, errMalformedHash
	}
	var memory, time uint32
	var threads uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &time, &threads); err != nil {
		return false, errMalformedHash
	}
	salt, saltErr := base64.RawStdEncoding.DecodeString(parts[4])
	want, keyErr := base64.RawStdEncoding.DecodeString(parts[5])
	if saltErr != nil || keyErr != nil || len(want) != keyLength || time < 1 || threads < 1 {
		return false, errMalformedHash
	}
	return subtle.ConstantTimeCompare(derive(password, salt, time, memory, threads), want) == 1, nil
}

func derive(password string, salt []byte, time, memory uint32, threads uint8) []byte {
	hashSlots <- struct{}{}
	defer func() { <-hashSlots }()
	return argon2.IDKey([]byte(password), salt, time, memory, threads, keyLength)
}
