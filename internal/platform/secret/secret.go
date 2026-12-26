// Package secret mengenkripsi rahasia yang harus disimpan di database, mis.
// token kanal. Tanpa SECRET_KEY, isi database saja tidak cukup untuk membacanya.
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"errors"
)

// ErrKey: isinya dikunci dengan SECRET_KEY lain, atau rusak.
var ErrKey = errors.New("rahasia tidak bisa dibuka dengan SECRET_KEY sekarang")

// MinKey adalah panjang minimal SECRET_KEY.
const MinKey = 32

type Box struct{ aead cipher.AEAD }

func New(key string) (*Box, error) {
	if len(key) < MinKey {
		return nil, errors.New("SECRET_KEY minimal 32 karakter")
	}
	k := sha256.Sum256([]byte(key))
	block, err := aes.NewCipher(k[:])
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	return &Box{aead}, err
}

// Seal mengunci plain untuk satu tempat (scope), sehingga isinya tidak bisa
// dipindah ke baris toko lain.
func (b *Box) Seal(plain []byte, scope string) []byte {
	nonce := make([]byte, b.aead.NonceSize())
	rand.Read(nonce) // tidak pernah gagal sejak Go 1.24
	return b.aead.Seal(nonce, nonce, plain, []byte(scope))
}

func (b *Box) Open(sealed []byte, scope string) ([]byte, error) {
	n := b.aead.NonceSize()
	if len(sealed) < n {
		return nil, ErrKey
	}
	plain, err := b.aead.Open(nil, sealed[:n], sealed[n:], []byte(scope))
	if err != nil {
		return nil, ErrKey
	}
	return plain, nil
}
