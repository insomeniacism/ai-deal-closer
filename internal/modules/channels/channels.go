// Package channels berisi kontrak kanal penjualan dan simulatornya.
package channels

import (
	"context"
	"sync"
)

// Policy adalah hal yang boleh dilakukan seller langsung dengan buyer. Di
// marketplace, nego dan pembayaran harus lewat fitur kanal itu sendiri.
type Policy struct {
	DirectNegotiation bool
	DirectPayment     bool
}

// Adapter adalah bagian kontrak ChannelAdapter (PRD bagian 7) yang dipakai
// alur demo. Metode lain ditambahkan bersama pemakainya.
type Adapter interface {
	Name() string
	Policy() Policy
	PushStock(ctx context.Context, externalSKU string, qty int) error
	SendBuyerMessage(ctx context.Context, buyer, text string) error
	// CreateCheckout mengembalikan URL bayar kita, atau "" bila buyer membayar
	// lewat checkout kanal.
	CreateCheckout(ctx context.Context, token string) (string, error)
	HealthCheck(ctx context.Context) error
}

// Simulator adalah kanal tiruan di memori, bukan integrasi resmi.
type Simulator struct {
	name   string
	policy Policy
	mu     sync.Mutex
	sku    map[string]int
	down   error
}

func NewSimulator(name string, p Policy) *Simulator {
	return &Simulator{name: name, policy: p, sku: map[string]int{}}
}

func (s *Simulator) Name() string { return s.name }

func (s *Simulator) Policy() Policy { return s.policy }

func (s *Simulator) PushStock(_ context.Context, sku string, qty int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.down != nil {
		return s.down
	}
	s.sku[sku] = qty
	return nil
}

func (s *Simulator) SendBuyerMessage(ctx context.Context, _, _ string) error {
	return s.HealthCheck(ctx)
}

func (s *Simulator) CreateCheckout(ctx context.Context, token string) (string, error) {
	if !s.policy.DirectPayment {
		return "", s.HealthCheck(ctx)
	}
	return "/pay/" + token, s.HealthCheck(ctx)
}

func (s *Simulator) HealthCheck(context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.down
}

// Stock adalah stok yang terlihat pembeli di kanal ini.
func (s *Simulator) Stock(sku string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sku[sku]
}

// SetDown mensimulasikan gangguan kanal; nil memulihkannya.
func (s *Simulator) SetDown(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.down = err
}
