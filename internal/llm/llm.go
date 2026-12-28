// Package llm adalah kontrak model bahasa yang tidak bergantung pada provider.
package llm

import (
	"context"
	"encoding/json"
)

type Role string

const (
	User      Role = "user"
	Assistant Role = "assistant"
	Tool      Role = "tool"
)

// Message disimpan apa adanya di database supaya agen bisa dilanjutkan
// setelah jeda approval atau restart.
type Message struct {
	Role   Role   `json:"role"`
	Text   string `json:"text,omitempty"`
	Calls  []Call `json:"calls,omitempty"`   // hanya Assistant
	CallID string `json:"call_id,omitempty"` // hanya Tool
	Name   string `json:"name,omitempty"`    // hanya Tool

	// Diisi untuk jawaban model. Provider ikut disimpan karena Call.Signature
	// hanya sah untuk provider pembuatnya.
	Provider  string    `json:"provider,omitempty"`
	Model     string    `json:"model,omitempty"`
	Attempts  []Attempt `json:"-"`
	TokensIn  int       `json:"-"`
	TokensOut int       `json:"-"`
}

type Call struct {
	ID   string          `json:"id"`
	Name string          `json:"name"`
	Args json.RawMessage `json:"args"`
	// Signature adalah data buram provider (mis. thoughtSignature Gemini) yang
	// wajib dikirim balik saat percakapan dilanjutkan.
	Signature string `json:"signature,omitempty"`
}

type ToolDef struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"` // JSON Schema
}

type Request struct {
	System   string
	Messages []Message
	Tools    []ToolDef
	// Temperature mengatur variasi kalimat; 0 memakai bawaan yang rendah.
	Temperature float64
}

// Model menghasilkan langkah berikutnya: panggilan tool, atau teks jawaban.
type Model interface {
	Name() string
	Generate(ctx context.Context, r Request) (Message, error)
}
