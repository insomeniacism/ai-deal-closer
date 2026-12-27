package agent

import "testing"

func TestJanjiAdminDikenali(t *testing.T) {
	for text, want := range map[string]bool{
		"Admin akan mengonfirmasinya, ya Kak.":            true,
		"Saya tanyakan dulu ke admin ya, Kak.":            true,
		"Untuk ongkir ke Papua, saya cek dulu ke admin.":  true,
		"Nanti owner yang kabari Kakak.":                  true,
		"Tas Kanvas Krem masih ada, Kak.":                 false,
		"Mau yang ukuran berapa? Nanti saya cek stoknya.": false,
		"Siap, tautan pembayarannya sudah saya kirim.":    false,
	} {
		if got := asksOwnerRe.MatchString(text); got != want {
			t.Errorf("%q: %v, harusnya %v", text, got, want)
		}
	}
}
