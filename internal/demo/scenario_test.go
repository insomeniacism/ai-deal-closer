package demo

import (
	"testing"

	"ai-deal-closer/internal/domain"
)

func TestUntungSkenario(t *testing.T) {
	ds := Demands(1)
	for i, want := range []domain.Rupiah{150_000, 135_000, 120_000, 160_000} {
		ds[i].ID = int64(i + 1)
		e := domain.Evaluate(ds[i], COGS, Mandate)
		if e.Contribution != want {
			t.Errorf("%s: untung %d, mau %d", ds[i].Buyer, e.Contribution, want)
		}
		if e.WithinMandate() != (ds[i].Payment != domain.PaymentCOD) { // COD selalu menunggu owner
			t.Errorf("%s: pelanggaran %v", ds[i].Buyer, e.Violations)
		}
	}
}
