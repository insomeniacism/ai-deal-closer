// Package identity memiliki toko, pengguna, keanggotaan, dan sesi login.
package identity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/platform/database"
	"ai-deal-closer/internal/platform/httpapi"
)

const (
	SessionTTL = 7 * 24 * time.Hour
	// maxGuests membatasi toko pengunjung yang hidup bersamaan.
	maxGuests   = 500
	minPassword = 12
	maxPassword = 200
)

// Principal adalah pemilik sesi yang sudah terbukti.
type Principal struct {
	UserID    int64
	Store     domain.StoreID
	StoreName string
	Email     string // kosong untuk pengunjung demo
	Guest     bool
}

type Service struct {
	db  *sql.DB
	now func() time.Time
}

// New: now boleh nil (memakai time.Now).
func New(db *sql.DB, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{db, now}
}

// CreateStore membuat toko kosong tanpa anggota.
func CreateStore(ctx context.Context, q database.Querier, name string, guest bool, at time.Time) (domain.StoreID, error) {
	res, err := q.ExecContext(ctx, `INSERT INTO stores (name, guest, created_at) VALUES (?,?,?)`, name, guest, at.UnixMilli())
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	return domain.StoreID(id), err
}

// CreateOwner mendaftarkan pemilik beserta tokonya. Dipanggil dari cmd/owner
// dan dari pendaftaran lewat web bila dibuka.
func (s *Service) CreateOwner(ctx context.Context, email, password, storeName string) (store domain.StoreID, err error) {
	a, err := mail.ParseAddress(email)
	if err != nil || a.Address != email || len(email) > 254 {
		return 0, fmt.Errorf("%w: alamat email tidak benar", domain.ErrInvalidInput)
	}
	if err := validPassword(password); err != nil {
		return 0, err
	}
	if storeName, err = validStoreName(storeName); err != nil {
		return 0, err
	}
	hash := hashPassword(password)
	err = database.Tx(ctx, s.db, func(tx *sql.Tx) (err error) {
		var taken bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE email = ?)`, email).Scan(&taken); err != nil {
			return err
		}
		if taken {
			return fmt.Errorf("%w: email ini sudah terdaftar", domain.ErrInvalidInput)
		}
		store, _, err = s.addMember(ctx, tx, email, hash, storeName, false)
		return err
	})
	return store, err
}

func validPassword(password string) error {
	if len(password) < minPassword || len(password) > maxPassword {
		return fmt.Errorf("%w: password harus %d-%d karakter", domain.ErrInvalidInput, minPassword, maxPassword)
	}
	return nil
}

func validStoreName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 60 {
		return "", fmt.Errorf("%w: nama toko wajib diisi, maksimal 60 karakter", domain.ErrInvalidInput)
	}
	return name, nil
}

// StoreName adalah nama toko yang dilihat buyer.
func (s *Service) StoreName(ctx context.Context, store domain.StoreID) (name string, err error) {
	err = database.One(ctx, s.db, []any{&name}, `SELECT name FROM stores WHERE id = ?`, store)
	return name, err
}

// RenameStore mengganti nama toko dan mengembalikan nama yang tersimpan.
func (s *Service) RenameStore(ctx context.Context, store domain.StoreID, name string) (string, error) {
	name, err := validStoreName(name)
	if err != nil {
		return "", err
	}
	_, err = s.db.ExecContext(ctx, `UPDATE stores SET name = ? WHERE id = ?`, name, store)
	return name, err
}

// ChangePassword mengganti password dan mengakhiri semua sesi lain pemiliknya.
func (s *Service) ChangePassword(ctx context.Context, user int64, token, current, next string) error {
	if len(current) > maxPassword {
		return errWrongPassword
	}
	if err := validPassword(next); err != nil {
		return err
	}
	var old string
	err := database.One(ctx, s.db, []any{&old}, `SELECT password_hash FROM users WHERE id = ? AND password_hash IS NOT NULL`, user)
	if errors.Is(err, domain.ErrNotFound) {
		return fmt.Errorf("%w: toko demo tidak punya password", domain.ErrInvalidState)
	}
	if err != nil {
		return err
	}
	if !checkPassword(old, current) {
		return errWrongPassword
	}
	hash := hashPassword(next)
	return database.Tx(ctx, s.db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE users SET password_hash = ? WHERE id = ?`, hash, user); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ? AND token_hash <> ?`, user, tokenHash(token))
		return err
	})
}

var errWrongPassword = fmt.Errorf("%w: password sekarang salah", domain.ErrInvalidInput)

func (s *Service) addMember(ctx context.Context, tx *sql.Tx, email, hash, storeName string, guest bool) (store domain.StoreID, user int64, err error) {
	if store, err = CreateStore(ctx, tx, storeName, guest, s.now()); err != nil {
		return 0, 0, err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO users (email, password_hash, created_at) VALUES (nullif(?, ''), nullif(?, ''), ?)`,
		email, hash, s.now().UnixMilli())
	if err != nil {
		return 0, 0, err
	}
	if user, err = res.LastInsertId(); err != nil {
		return 0, 0, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO store_members (store_id, user_id) VALUES (?,?)`, store, user)
	return store, user, err
}

// StartGuest membuat toko demo milik satu pengunjung dan sesinya.
func (s *Service) StartGuest(ctx context.Context) (token string, err error) {
	err = database.Tx(ctx, s.db, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM stores WHERE guest`).Scan(&n); err != nil {
			return err
		}
		if n >= maxGuests {
			return fmt.Errorf("%w: demo sedang penuh", httpapi.ErrRateLimited)
		}
		store, user, err := s.addMember(ctx, tx, "", "", "Toko demo", true)
		if err != nil {
			return err
		}
		token, err = s.startSession(ctx, tx, store, user)
		return err
	})
	return token, err
}

// Login memeriksa password. Email yang tidak terdaftar tetap menghitung hash,
// supaya lama jawabannya tidak membocorkan akun mana yang ada.
func (s *Service) Login(ctx context.Context, email, password string) (token string, err error) {
	if len(password) > maxPassword {
		return "", httpapi.ErrBadLogin
	}
	var user int64
	var store domain.StoreID
	hash := dummyHash()
	err = database.One(ctx, s.db, []any{&user, &store, &hash}, `SELECT u.id, m.store_id, u.password_hash
		FROM users u JOIN store_members m ON m.user_id = u.id WHERE u.email = ? ORDER BY m.store_id LIMIT 1`, email)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return "", err
	}
	if !checkPassword(hash, password) || err != nil {
		return "", httpapi.ErrBadLogin
	}
	return s.startSession(ctx, s.db, store, user)
}

func (s *Service) startSession(ctx context.Context, q database.Querier, store domain.StoreID, user int64) (string, error) {
	token := rand.Text() + rand.Text()
	now := s.now()
	_, err := q.ExecContext(ctx, `INSERT INTO sessions (token_hash, store_id, user_id, created_at, expires_at) VALUES (?,?,?,?,?)`,
		tokenHash(token), store, user, now.UnixMilli(), now.Add(SessionTTL).UnixMilli())
	return token, err
}

func tokenHash(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

// Authenticate membuktikan sesi sekaligus keanggotaan tokonya.
func (s *Service) Authenticate(ctx context.Context, token string) (p Principal, err error) {
	if token == "" {
		return p, httpapi.ErrLogin
	}
	err = database.One(ctx, s.db, []any{&p.UserID, &p.Store, &p.StoreName, &p.Email, &p.Guest},
		`SELECT u.id, t.id, t.name, coalesce(u.email, ''), t.guest FROM sessions s
		JOIN store_members m ON m.store_id = s.store_id AND m.user_id = s.user_id
		JOIN stores t ON t.id = m.store_id JOIN users u ON u.id = m.user_id
		WHERE s.token_hash = ? AND s.expires_at > ?`, tokenHash(token), s.now().UnixMilli())
	if errors.Is(err, domain.ErrNotFound) {
		return p, httpapi.ErrLogin
	}
	return p, err
}

func (s *Service) Logout(ctx context.Context, token string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, tokenHash(token))
	return err
}

// Guest melaporkan apakah toko ini milik pengunjung demo, atau domain.ErrNotFound.
func (s *Service) Guest(ctx context.Context, store domain.StoreID) (guest bool, err error) {
	err = database.One(ctx, s.db, []any{&guest}, `SELECT guest FROM stores WHERE id = ?`, store)
	return guest, err
}

// AbandonedGuests menghapus sesi yang habis, lalu mengembalikan toko pengunjung
// yang tidak lagi punya sesi.
func (s *Service) AbandonedGuests(ctx context.Context) ([]domain.StoreID, error) {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, s.now().UnixMilli()); err != nil {
		return nil, err
	}
	return database.List(ctx, s.db, database.Scalar[domain.StoreID],
		`SELECT id FROM stores WHERE guest AND NOT EXISTS (SELECT 1 FROM sessions WHERE store_id = stores.id)`)
}

// DeleteGuest menghapus toko pengunjung beserta penggunanya. Data operasionalnya
// harus sudah dihapus dalam transaksi yang sama.
func DeleteGuest(ctx context.Context, q database.Querier, store domain.StoreID) error {
	users, err := database.List(ctx, q, database.Scalar[int64], `SELECT user_id FROM store_members WHERE store_id = ?`, store)
	if err != nil {
		return err
	}
	if err := database.DeleteStore(ctx, q, store, "sessions", "store_members"); err != nil {
		return err
	}
	for _, u := range users {
		if _, err := q.ExecContext(ctx, `DELETE FROM users WHERE id = ? AND email IS NULL`, u); err != nil {
			return err
		}
	}
	_, err = q.ExecContext(ctx, `DELETE FROM stores WHERE id = ? AND guest`, store)
	return err
}
