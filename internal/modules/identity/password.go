package identity

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"
	"sync"

	"golang.org/x/crypto/argon2"
)

// Parameter Argon2id minimum anjuran OWASP: 19 MiB, 2 putaran.
const (
	argonMemory = 19 * 1024
	argonTime   = 2
	argonKey    = 32
)

// hashing membatasi memori yang dipakai login bersamaan.
var hashing = make(chan struct{}, 4)

func derive(password string, salt []byte) []byte {
	hashing <- struct{}{}
	defer func() { <-hashing }()
	return argon2.IDKey([]byte(password), salt, argonTime, argonMemory, 1, argonKey)
}

func hashPassword(password string) string {
	salt := make([]byte, 16)
	rand.Read(salt) // tidak pernah gagal
	b64 := base64.RawStdEncoding.EncodeToString
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=1$%s$%s", argon2.Version, argonMemory, argonTime, b64(salt), b64(derive(password, salt)))
}

func checkPassword(hash, password string) bool {
	prefix := fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=1$", argon2.Version, argonMemory, argonTime)
	rest, ok := strings.CutPrefix(hash, prefix)
	if !ok {
		return false
	}
	s, k, _ := strings.Cut(rest, "$")
	salt, err1 := base64.RawStdEncoding.DecodeString(s)
	want, err2 := base64.RawStdEncoding.DecodeString(k)
	return err1 == nil && err2 == nil && len(want) == argonKey && subtle.ConstantTimeCompare(derive(password, salt), want) == 1
}

// dummyHash dipakai untuk email yang tidak terdaftar.
var dummyHash = sync.OnceValue(func() string { return hashPassword(rand.Text()) })
