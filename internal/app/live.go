package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/modules/channels"
	"ai-deal-closer/internal/modules/conversations"
	"ai-deal-closer/internal/modules/identity"
)

// Kanal sungguhan. Pesan masuk disimpan ke kotak masuk (dari polling Telegram
// atau webhook WhatsApp), lalu Exchange menjawabnya lewat agen yang sama dengan
// simulasi dan mengirim balasannya.

func (t *tenant) connect(r *http.Request, channel string, in channels.ConnectInput) (any, error) {
	if err := ownerOnly(r); err != nil {
		return nil, err
	}
	// Dihubungi di luar Act, supaya kanal yang lambat tidak menahan toko, dan
	// tokennya tidak pernah masuk jejak audit.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 25*time.Second)
	defer cancel()
	var name string
	var err error
	if channel == "whatsapp" {
		name, err = t.app.accounts.ConnectWhatsApp(ctx, t.store, in.PhoneID, in.Token, in.AppSecret)
	} else {
		name, err = t.app.accounts.ConnectTelegram(ctx, t.store, in.Token)
	}
	if err != nil {
		return nil, err
	}
	return t.act(r, "owner", "channel_connected", map[string]string{"channel": channel, "name": name}, func(context.Context) (any, error) { return nil, nil })
}

func (t *tenant) disconnect(r *http.Request, channel string) (any, error) {
	return t.act(r, "owner", "channel_disconnected", map[string]string{"channel": channel}, func(ctx context.Context) (any, error) {
		return nil, t.app.accounts.Disconnect(ctx, t.store, channel)
	})
}

// ownerOnly: toko pengunjung dihapus otomatis, jadi tidak boleh memegang token.
func ownerOnly(r *http.Request) error {
	if identity.From(r.Context()).Guest {
		return fmt.Errorf("%w: masuk dengan akun toko untuk menyambungkan kanal", domain.ErrInvalidState)
	}
	return nil
}

// simulateSay menolak menulis atas nama buyer sungguhan.
func (t *tenant) simulateSay(ctx context.Context, convID int64, text string) error {
	c, err := t.chats.Load(ctx, convID)
	if err != nil {
		return err
	}
	if c.Contact != "" {
		return fmt.Errorf("%w: chat ini dari buyer sungguhan, balas sebagai toko", domain.ErrInvalidState)
	}
	return t.engine.Say(ctx, convID, text)
}

const notText = "Maaf, saya baru bisa membaca pesan teks. Boleh ditulis pesannya, Kak?"

// answer menjawab semua pesan baru dari satu buyer.
func (t *tenant) answer(ctx context.Context, s channels.Sender) error {
	name, text, err := t.app.accounts.Take(ctx, t.store, s)
	if err != nil {
		return err
	}
	if !t.app.buyers.Allow(fmt.Sprintf("%d|%s|%s", t.store, s.Channel, s.Contact)) {
		log.Printf("toko %d: pesan dari satu buyer %s melewati batas per jam, tidak dijawab", t.store, s.Channel)
		return nil
	}
	if text == "" {
		return t.app.accounts.Send(ctx, t.store, s, notText)
	}
	if name == "" {
		name = "Buyer " + s.Channel
	}
	id, err := t.chats.FindContact(ctx, s.Channel, s.Contact)
	if errors.Is(err, domain.ErrNotFound) {
		sku, e := t.catalog.Pick(ctx, 0)
		if e != nil { // banyak produk, atau belum ada: agen yang bertanya
			sku = 0
		}
		id, err = t.chats.OpenContact(ctx, sku, s.Channel, s.Contact, name)
	}
	if err != nil {
		return err
	}
	return t.engine.Say(ctx, id, text)
}

// deliver mengirim balasan yang belum terkirim. Tiap chat dikirim berurutan.
func (t *tenant) deliver(ctx context.Context) error {
	out, err := t.chats.Outgoing(ctx)
	if err != nil {
		return err
	}
	byChat := map[int64][]conversations.Outgoing{}
	for _, m := range out {
		byChat[m.ConversationID] = append(byChat[m.ConversationID], m)
	}
	return parallel(byChat, func(_ int64, ms []conversations.Outgoing) error {
		for _, m := range ms {
			sctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			err := t.app.accounts.Send(sctx, t.store, channels.Sender{Channel: m.Channel, Contact: m.Contact}, m.Text)
			cancel()
			if err == nil {
				if err := errors.Join(t.chats.SetDelivered(ctx, m.ID), t.app.accounts.SetError(ctx, t.store, m.Channel, "")); err != nil {
					return err
				}
				continue
			}
			var e *channels.SendError
			if !errors.As(err, &e) {
				e = &channels.SendError{Reason: err.Error()}
			}
			if err := errors.Join(t.chats.SetUndelivered(ctx, m, e.Reason, e.Permanent, e.Wait), t.app.accounts.SetError(ctx, t.store, m.Channel, e.Reason)); err != nil {
				return err
			}
			if !e.Permanent {
				return nil // pesan berikutnya menunggu, supaya urutannya tidak berubah
			}
		}
		return nil
	})
}

func parallel[K comparable, V any](items map[K]V, f func(K, V) error) error {
	var mu sync.Mutex
	var wg sync.WaitGroup
	var errs []error
	for k, v := range items {
		wg.Go(func() {
			if err := f(k, v); err != nil {
				mu.Lock()
				errs = append(errs, err)
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	return errors.Join(errs...)
}

// Exchange menjawab pesan masuk dan mengirim balasan di semua toko. Aman
// dipanggil bertumpuk: buyer yang sedang dijawab dan toko yang sedang mengirim
// dilewati.
func (a *App) Exchange(ctx context.Context) error {
	inbox, err := channels.StoresWithInbox(ctx, a.db)
	if err != nil {
		return err
	}
	outbox, err := conversations.StoresWithOutgoing(ctx, a.db, a.now())
	if err != nil {
		return err
	}
	return errors.Join(
		a.each(ctx, inbox, func(t *tenant) error {
			waiting, err := a.accounts.Waiting(ctx, t.store)
			if err != nil {
				return err
			}
			todo := map[channels.Sender]*sync.Mutex{}
			for _, s := range waiting {
				m, _ := t.answering.LoadOrStore(s, &sync.Mutex{})
				if m.(*sync.Mutex).TryLock() {
					todo[s] = m.(*sync.Mutex)
				}
			}
			return parallel(todo, func(s channels.Sender, m *sync.Mutex) error {
				defer m.Unlock()
				return t.answer(ctx, s)
			})
		}),
		a.each(ctx, outbox, func(t *tenant) error {
			if !t.sending.TryLock() {
				return nil
			}
			defer t.sending.Unlock()
			return t.deliver(ctx)
		}))
}

// Listen menjaga satu pengambil pesan untuk tiap bot Telegram yang tersambung.
// Dipanggil berkala dari satu goroutine.
func (a *App) Listen(ctx context.Context) error {
	bots, err := a.accounts.Bots(ctx)
	if err != nil {
		return err
	}
	want := map[string]bool{}
	for _, b := range bots {
		key := fmt.Sprintf("%d|%s|%d", b.Store, b.ExternalID, b.ConnectedAt)
		want[key] = true
		if a.listeners[key] == nil {
			lctx, cancel := context.WithCancel(ctx)
			a.listeners[key] = cancel
			go a.listen(lctx, b)
		}
	}
	for key, cancel := range a.listeners {
		if !want[key] {
			cancel()
			delete(a.listeners, key)
		}
	}
	return nil
}

func (a *App) listen(ctx context.Context, b channels.Account) {
	for ctx.Err() == nil {
		err := a.accounts.Poll(ctx, &b)
		if ctx.Err() != nil {
			return
		}
		reason, wait := "", time.Duration(0)
		if err != nil {
			reason, wait = "Telegram tidak terjangkau. Dicoba lagi otomatis.", 5*time.Second
			var e *channels.SendError
			if errors.As(err, &e) {
				reason, wait = e.Reason, max(wait, e.Wait)
				if e.Permanent {
					wait = time.Minute
				}
			}
		}
		if err := a.accounts.SetError(ctx, b.Store, b.Channel, reason); err != nil && ctx.Err() == nil {
			log.Printf("telegram: %v", err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
	}
}
