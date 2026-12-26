package secret

import (
	"bytes"
	"errors"
	"testing"
)

func TestBox(t *testing.T) {
	b, err := New("kunci-yang-cukup-panjang-untuk-uji-1")
	if err != nil {
		t.Fatal(err)
	}
	sealed := b.Seal([]byte("token"), "1|telegram")
	if bytes.Contains(sealed, []byte("token")) {
		t.Error("isi tidak terenkripsi")
	}
	if got, err := b.Open(sealed, "1|telegram"); err != nil || string(got) != "token" {
		t.Errorf("%q %v", got, err)
	}
	other, _ := New("kunci-yang-cukup-panjang-untuk-uji-2")
	if _, err := other.Open(sealed, "1|telegram"); !errors.Is(err, ErrKey) {
		t.Errorf("kunci lain: %v", err)
	}
	if _, err := b.Open(sealed, "2|telegram"); !errors.Is(err, ErrKey) {
		t.Errorf("toko lain: %v", err)
	}
	if _, err := New("pendek"); err == nil {
		t.Error("kunci pendek diterima")
	}
}
