package agent

import (
	"testing"

	"ai-deal-closer/internal/domain"
)

// "ya" di akhir pertanyaan bukan persetujuan, walau tanpa tanda tanya.
func TestPertanyaanBukanPersetujuan(t *testing.T) {
	v := dealView{Product: "Sepatu", ListPrice: 500_000, Payments: []domain.PaymentMethod{domain.PaymentTransfer}}
	for text, deals := range map[string]bool{
		"sepatunya warna apa ya": false, "bisa dikirim kapan ya": false, "jadi totalnya berapa": false, "ini ready gak ya": false,
		"mau yang mana ya bagusnya": false, "boleh tau bahannya gimana": false,
		"ya": true, "oke jadi": true, "setuju kak": true, "mau 1 ya": true,
	} {
		m := decide(v, inbound{From: "buyer", Text: text})
		if got := len(m.Calls) > 0; got != deals {
			t.Errorf("%q: membuat pesanan %v, mau %v", text, got, deals)
		}
	}
}
