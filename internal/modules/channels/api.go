package channels

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// SendError adalah kegagalan yang alasannya bisa ditampilkan ke owner.
type SendError struct {
	Reason    string
	Permanent bool          // mengulang tidak akan membantu
	Wait      time.Duration // jeda yang diminta kanal
}

func (e *SendError) Error() string { return e.Reason }

// request mengirim JSON dan mengembalikan isi jawabannya. Alamatnya tidak
// pernah ikut di error, karena alamat Telegram memuat token bot.
func request(ctx context.Context, client *http.Client, method, address, token string, in any) (int, []byte, error) {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return 0, nil, err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, address, body)
	if err != nil {
		return 0, nil, errors.New("alamat kanal tidak valid")
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := client.Do(req)
	if err != nil {
		var u *url.Error
		if errors.As(err, &u) {
			err = u.Err
		}
		return 0, nil, fmt.Errorf("kanal tidak terjangkau: %w", err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	return res.StatusCode, b, err
}

// Inbound adalah satu pesan buyer dari kanal.
type Inbound struct {
	ID      string // unik di kanal ini, untuk menahan kiriman ulang
	Contact string // alamat balasan
	Name    string
	Text    string // kosong bila bukan pesan teks
}
