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
		"stiker Rp5.000 atau 7rb, 3 pcs":      {5_000, 7_000},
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
	m := Mandate{ListPrice: 500_000, MinPrice: 450_000}
	d := Demand{Price: 430_000, Payment: PaymentTransfer}
	first, last := Counter(d, 350_000, m, 0), Counter(d, 350_000, m, 1)
	if first.Price != 475_000 || first.Final || last.Price != 450_000 || !last.Final {
		t.Errorf("tawaran %+v lalu %+v", first, last)
	}
}

// Harga di bawah batas terendah atau di bawah modal harus lewat owner. Buyer
// yang membayar harga normal tetap dilayani walau modalnya salah isi.
func TestBatasHanyaHargaTerendahDanModal(t *testing.T) {
	m := Mandate{ListPrice: 500_000, MinPrice: 450_000}
	for _, c := range []struct {
		price, cogs Rupiah
		pay         PaymentMethod
		want        []Violation
	}{
		{450_000, 350_000, PaymentTransfer, nil},
		{449_000, 350_000, PaymentTransfer, []Violation{BelowMinPrice}},
		{460_000, 480_000, PaymentTransfer, []Violation{BelowCost}},
		{500_000, 520_000, PaymentTransfer, nil},
		{500_000, 350_000, PaymentCOD, []Violation{CODRequiresApproval}},
	} {
		e := Evaluate(Demand{Price: c.price, Payment: c.pay}, c.cogs, m)
		if !slices.Equal(e.Violations, c.want) || e.Contribution != c.price-c.cogs {
			t.Errorf("%s modal %s %s: %+v, mau %v", c.price, c.cogs, c.pay, e, c.want)
		}
	}
	if o := Counter(Demand{Price: 430_000, Payment: PaymentTransfer}, 480_000, m, 1); o.Price != 480_000 {
		t.Errorf("menawar di bawah modal: %+v", o)
	}
}
