package domain

import (
	"regexp"
	"strconv"
	"strings"
)

// String memformat nominal, mis. Rp470.000.
func (r Rupiah) String() string {
	s := strconv.FormatInt(int64(r), 10)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "." + s[i:]
	}
	if neg {
		return "-Rp" + s
	}
	return "Rp" + s
}

var (
	amountRe = regexp.MustCompile(`(?i)(\d[\d.,]*)\s*(?:(rb|ribu|k|jt|juta|miliar|milyar)(?:an)?)?\b`)
	centsRe  = regexp.MustCompile(`[.,]\d{3},\d{2}$`)
)

// ParseAmounts mengambil nominal uang dari teks bebas, mis. "470rb",
// "Rp470.000", atau "1,2 juta". Angka di bawah Rp10.000 diabaikan karena
// biasanya ukuran atau jumlah barang.
func ParseAmounts(text string) []Rupiah {
	var out []Rupiah
	for _, m := range amountRe.FindAllStringSubmatch(text, -1) {
		num := strings.TrimRight(m[1], ".,")
		if centsRe.MatchString(num) {
			num = num[:len(num)-3]
		}
		scale := 1.0
		switch strings.ToLower(m[2]) {
		case "rb", "ribu", "k":
			scale = 1_000
		case "jt", "juta":
			scale = 1_000_000
		case "miliar", "milyar":
			scale = 1_000_000_000
		}
		if scale == 1 {
			num = strings.NewReplacer(".", "", ",", "").Replace(num)
		} else {
			num = strings.ReplaceAll(num, ",", ".")
		}
		f, err := strconv.ParseFloat(num, 64)
		if err != nil || f*scale < 10_000 || f*scale > 1e12 {
			continue
		}
		out = append(out, Rupiah(f*scale+0.5))
	}
	return out
}
