package domain

import "errors"

// Kesalahan bersama. Lapisan HTTP memetakannya ke kode status, dan loop agen
// menyampaikannya ke model sebagai hasil tool.
var (
	ErrNotFound          = errors.New("data tidak ditemukan")
	ErrInsufficientStock = errors.New("stok tersedia tidak cukup")
	ErrOutsideMandate    = errors.New("di luar mandat owner, butuh approval")
	ErrInvalidState      = errors.New("status tidak mengizinkan aksi ini")
	ErrInvalidInput      = errors.New("input tidak valid")
)
