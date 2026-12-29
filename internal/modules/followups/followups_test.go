package followups

import "testing"

func TestPenolakanBuyerDikenali(t *testing.T) {
	t.Parallel()
	for _, s := range []string{"gak jadi deh kak", "Nggak jadi", "gajadi ya", "gak dulu", "ga minat", "batal aja", "dibatalkan saja", "cancel ya", "tidak jadi", "lain kali aja", "tidak usah"} {
		if !refusedRe.MatchString(s) {
			t.Errorf("%q tidak dikenali sebagai penolakan", s)
		}
	}
	for _, s := range []string{"bisa 430rb?", "oke jadi ya", "gak bisa kurang lagi?", "ada warna lain ga", "jadi berapa kak", "saya pikir dulu", "yang batik ada?", "belum jadi transfer"} {
		if refusedRe.MatchString(s) {
			t.Errorf("%q dikira penolakan", s)
		}
	}
}

func TestSapaan(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"Rina Sari": " Kak Rina", "Buyer lama": " Kak", "": " Kak", "+62 812": " Kak", "Pembeli Shopee": " Kak",
		"D'arcy": " Kak D'arcy", "🔥toko": " Kak", "https://spam.id": " Kak", "Kak Rina": " Kak",
	} {
		if got := greet(in); got != want {
			t.Errorf("greet(%q) = %q, mau %q", in, got, want)
		}
	}
}
