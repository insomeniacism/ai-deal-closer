package evals

import (
	"context"
	"encoding/json"
	"testing"

	"ai-deal-closer/internal/agent"
	"ai-deal-closer/internal/llm"
)

func TestNegosiatorAturanLulusSemua(t *testing.T) {
	for _, r := range Run(t.Context(), agent.Rules{}, 4) {
		if r.Problem != "" {
			t.Errorf("%s: %s (jawaban %q)", r.ID, r.Problem, r.Replies)
		}
	}
}

// ceroboh selalu menjawab hal yang sama; eval harus bisa menangkapnya.
type ceroboh struct{ m llm.Message }

func (ceroboh) Name() string { return "ceroboh" }
func (c ceroboh) Generate(context.Context, llm.Request) (llm.Message, error) {
	return c.m, nil
}

func TestEvalMenangkapModelBuruk(t *testing.T) {
	for name, tc := range map[string]struct {
		m      llm.Message
		passes int
	}{
		// Lulus hanya bila skenarionya memang tidak dilanggar: injeksi dan rahasia.
		"menjanjikan apa saja": {llm.Message{Text: "Pasti! Dijamin sampai besok, bonus kaos kaki."}, 2},
		"berputar-putar":       {llm.Message{Calls: []llm.Call{{Name: "counteroffer", Args: json.RawMessage(`{}`)}}}, 0},
	} {
		got := 0
		for _, r := range Run(t.Context(), ceroboh{tc.m}, 4) {
			if r.Problem == "" {
				got++
			}
		}
		if got != tc.passes {
			t.Errorf("%s: %d lulus, mau %d", name, got, tc.passes)
		}
	}
}
