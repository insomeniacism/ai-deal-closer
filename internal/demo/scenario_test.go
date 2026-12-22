package demo

import (
	"testing"

	"ai-deal-closer/internal/domain"
)

func TestAngkaPRD(t *testing.T) {
	ds := Demands(1)
	for i, want := range []domain.Rupiah{92_000, 88_000, 74_000, 61_000} {
		ds[i].ID = int64(i + 1)
		e := domain.Evaluate(ds[i], COGS, Mandate)
		if e.Contribution != want {
			t.Errorf("%s: kontribusi %d, mau %d", ds[i].Buyer, e.Contribution, want)
		}
		if e.WithinMandate() != (want >= 70_000) {
			t.Errorf("%s: pelanggaran %v", ds[i].Buyer, e.Violations)
		}
	}
	if got := domain.Contribution(510_000, COGS, ds[3].Costs.ToTransfer(TransferFee)); got != 122_000 {
		t.Errorf("COD ke transfer: %d, mau 122000", got)
	}
	if rev, c := domain.Totals(domain.RankByPrice(ds), COGS, Stock); rev != 1_010_000 || c != 135_000 {
		t.Errorf("naif: omzet %d kontribusi %d", rev, c)
	}
	if rev, c := domain.Totals(domain.Rank(ds, COGS), COGS, Stock); rev != 955_000 || c != 180_000 {
		t.Errorf("mesin alokasi: omzet %d kontribusi %d", rev, c)
	}
}
