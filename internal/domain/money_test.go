package domain

import (
	"slices"
	"testing"
)

func TestNominal(t *testing.T) {
	for text, want := range map[string][]Rupiah{
		"ukuran 42 bisa 430rb?":               {430_000},
		"Rp470.000, ya. Atau Rp 1.010.000":    {470_000, 1_010_000},
		"1,2 juta / 1.5jt / 450 ribu / 400k":  {1_200_000, 1_500_000, 450_000, 400_000},
		"rumahnya 1,25 miliar boleh?":         {1_250_000_000},
		"Rp470.000,00 untuk 2 kali kirim":     {470_000},
		"2 pasang ukuran 42, tidak ada harga": nil,
	} {
		if got := ParseAmounts(text); !slices.Equal(got, want) {
			t.Errorf("%q: %v, mau %v", text, got, want)
		}
	}
	if s := Rupiah(1_010_000).String() + Rupiah(500).String() + Rupiah(-45_000).String(); s != "Rp1.010.000Rp500-Rp45.000" {
		t.Error(s)
	}
}

func TestTawaranBalikBertahap(t *testing.T) {
	m := Mandate{ListPrice: 500_000, MinPrice: 450_000, MinContribution: 70_000}
	d := Demand{Price: 430_000, Payment: PaymentTransfer, Costs: Costs{Packing: 28_000}}
	first, last := Counter(d, 350_000, m, 5_000, 0), Counter(d, 350_000, m, 5_000, 1)
	if first.Price != 475_000 || first.Final || last.Price != 450_000 || !last.Final {
		t.Errorf("tawaran %+v lalu %+v", first, last)
	}
}
