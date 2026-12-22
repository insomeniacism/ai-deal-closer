// Package channel berisi kontrak kanal penjualan dan simulatornya.
package channel

import (
	"context"
	"sync"
)

// Adapter adalah bagian kontrak ChannelAdapter (PRD bagian 7) yang dipakai
// alur demo. Metode lain ditambahkan bersama pemakainya.
type Adapter interface {
	Name() string
	PushStock(ctx context.Context, externalSKU string, qty int) error
	SendBuyerMessage(ctx context.Context, buyer, text string) error
	// CreateCheckout mengembalikan URL pembayaran untuk token order.
	CreateCheckout(ctx context.Context, token string) (string, error)
	HealthCheck(ctx context.Context) error
}

// Simulator adalah kanal tiruan di memori, bukan integrasi resmi.
type Simulator struct {
	name string
	mu   sync.Mutex
	sku  map[string]int
	down error
}

func NewSimulator(name string) *Simulator {
	return &Simulator{name: name, sku: map[string]int{}}
}

func (s *Simulator) Name() string { return s.name }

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
