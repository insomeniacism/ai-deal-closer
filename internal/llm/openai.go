package llm

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Provider adalah layanan dengan API berformat OpenAI Chat Completions.
type Provider struct {
	Name    string
	BaseURL string
	Keys    []string
	Models  []string
	// Extra ditambahkan ke badan permintaan, mis. pengaturan thinking.
	Extra map[string]any
}

// StatusError adalah respons HTTP selain 200 dari provider.
type StatusError struct {
	Code       int
	RetryAfter time.Duration
	Body       string
}

func (e *StatusError) Error() string { return fmt.Sprintf("HTTP %d: %s", e.Code, e.Body) }

// ErrEmpty berarti model menjawab tanpa teks dan tanpa panggilan tool.
var ErrEmpty = errors.New("jawaban model kosong")

type wireMessage struct {
	Role       string     `json:"role"`
	Content    *string    `json:"content"`
	ToolCalls  []wireCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

type wireCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	} `json:"function"`
	Extra *wireExtra `json:"extra_content,omitempty"`
}

type wireExtra struct {
	Google struct {
		ThoughtSignature string `json:"thought_signature"`
	} `json:"google"`
}

// Nilai resmi Gemini untuk panggilan tool yang dibuat model lain.
const foreignSignature = "skip_thought_signature_validator"

var (
	httpClient = &http.Client{}
	thinkRe    = regexp.MustCompile(`(?s)<think>.*?</think>`)
)

func (p Provider) generate(ctx context.Context, model, key string, r Request) (Message, error) {
	body := map[string]any{"model": model, "messages": p.encode(r), "temperature": cmp.Or(r.Temperature, 0.3), "max_tokens": 2048}
	if len(r.Tools) > 0 {
		tools := make([]any, len(r.Tools))
		for i, t := range r.Tools {
			tools[i] = map[string]any{"type": "function", "function": t}
		}
		body["tools"] = tools
	}
	for k, v := range p.Extra {
		body[k] = v
	}
	b, err := json.Marshal(body)
	if err != nil {
		return Message{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.BaseURL+"/chat/completions", bytes.NewReader(b))
	if err != nil {
		return Message{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	res, err := httpClient.Do(req)
	if err != nil {
		return Message{}, err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return Message{}, err
	}
	if res.StatusCode != http.StatusOK {
		secs, _ := strconv.Atoi(res.Header.Get("Retry-After"))
		return Message{}, &StatusError{res.StatusCode, time.Duration(secs) * time.Second, clip(strings.ReplaceAll(string(raw), key, "***"), 300)}
	}
	return p.decode(raw)
}

func (p Provider) encode(r Request) []wireMessage {
	out := []wireMessage{{Role: "system", Content: &r.System}}
	for _, m := range r.Messages {
		w := wireMessage{Role: string(m.Role), Content: &m.Text, ToolCallID: m.CallID}
		if m.Text == "" && len(m.Calls) > 0 {
			w.Content = nil
		}
		for i, c := range m.Calls {
			wc := wireCall{ID: c.ID, Type: "function"}
			wc.Function.Name = c.Name
			args := string(c.Args)
			if !strings.HasPrefix(args, "{") {
				args = "{}" // argumen rusak; pesan errornya ada di hasil tool
			}
			wc.Function.Arguments, _ = json.Marshal(args) // string tidak bisa gagal
			if p.Name == "gemini" {
				wc.Extra = &wireExtra{}
				switch {
				case m.Provider != p.Name && i == 0:
					wc.Extra.Google.ThoughtSignature = foreignSignature
				case m.Provider == p.Name && c.Signature != "":
					wc.Extra.Google.ThoughtSignature = c.Signature
				default:
					wc.Extra = nil // panggilan paralel berikutnya memang tanpa signature
				}
			}
			w.ToolCalls = append(w.ToolCalls, wc)
		}
		out = append(out, w)
	}
	return out
}

func (p Provider) decode(raw []byte) (Message, error) {
	var res struct {
		Choices []struct {
			Message      wireMessage `json:"message"`
			FinishReason string      `json:"finish_reason"`
		} `json:"choices"`
		Usage struct {
			In  int `json:"prompt_tokens"`
			Out int `json:"completion_tokens"`
		} `json:"usage"`
		Error json.RawMessage `json:"error"` // sebagian provider mengirim error dengan HTTP 200
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return Message{}, fmt.Errorf("respons provider bukan JSON yang dikenal: %w", err)
	}
	if len(res.Choices) == 0 {
		if len(res.Error) > 0 && string(res.Error) != "null" {
			return Message{}, fmt.Errorf("error provider: %s", clip(string(res.Error), 300))
		}
		return Message{}, ErrEmpty
	}
	c := res.Choices[0]
	m := Message{Role: Assistant, TokensIn: res.Usage.In, TokensOut: res.Usage.Out}
	if c.Message.Content != nil {
		m.Text = strings.TrimSpace(thinkRe.ReplaceAllString(*c.Message.Content, ""))
	}
	for _, wc := range c.Message.ToolCalls {
		call := Call{ID: wc.ID, Name: wc.Function.Name, Args: normalizeArgs(wc.Function.Arguments)}
		if wc.Extra != nil {
			call.Signature = wc.Extra.Google.ThoughtSignature
		}
		m.Calls = append(m.Calls, call)
	}
	if len(m.Calls) == 0 {
		if m.Text == "" {
			return Message{}, fmt.Errorf("%w (finish_reason %s)", ErrEmpty, c.FinishReason)
		}
		if c.FinishReason == "length" {
			return Message{}, errors.New("jawaban model terpotong batas token")
		}
	}
	return m, nil
}

// normalizeArgs menerima argumen berupa string JSON (standar) atau objek.
// Argumen rusak disimpan sebagai string JSON, sehingga validasi tool menolaknya
// dan model mendapat kesempatan memperbaiki.
func normalizeArgs(raw json.RawMessage) json.RawMessage {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		if len(raw) == 0 {
			return json.RawMessage(`{}`)
		}
		return raw // sudah JSON sah karena lolos decode luar
	}
	if strings.TrimSpace(s) == "" {
		return json.RawMessage(`{}`)
	}
	if json.Valid([]byte(s)) {
		return json.RawMessage(strings.TrimSpace(s))
	}
	b, _ := json.Marshal(s)
	return b
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
