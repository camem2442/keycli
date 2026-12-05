// Package opcsv reads the flat CSV that 1Password 8 exports.
//
// 1Password CSV is not a backup format: it carries Login/Password rows only
// and every field is plaintext. The parser therefore accepts the header
// spellings seen across 1Password releases (Url/Website, OTP/OTPAuth) and
// leaves policy (archived rows, OTP retention, notes) to the caller.
package opcsv

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"strings"
)

// MaxInputBytes bounds the size of a CSV read from a file or stdin.
const MaxInputBytes = 32 << 20

// Row is one 1Password login row.
type Row struct {
	Title    string
	URL      string
	Username string
	Password string
	OTP      string
	Favorite string
	Archived bool
	Tags     string
	Notes    string
}

var headerAliases = map[string]string{
	"title":             "title",
	"url":               "url",
	"website":           "url",
	"website url":       "url",
	"username":          "username",
	"user name":         "username",
	"password":          "password",
	"otp":               "otp",
	"otpauth":           "otp",
	"totp":              "otp",
	"one time password": "otp",
	"one-time password": "otp",
	"favorite":          "favorite",
	"favourite":         "favorite",
	"archived":          "archived",
	"archive":           "archived",
	"tags":              "tags",
	"tag":               "tags",
	"notes":             "notes",
	"note":              "notes",
}

// Parse reads a 1Password CSV export.
func Parse(r io.Reader) ([]Row, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxInputBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxInputBytes {
		return nil, fmt.Errorf("csv larger than %d bytes", MaxInputBytes)
	}
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	reader := csv.NewReader(bytes.NewReader(data))
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = false
	records, err := reader.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("csv: %w", err)
	}
	if len(records) == 0 {
		return nil, fmt.Errorf("csv is empty")
	}
	index, err := headerIndex(records[0])
	if err != nil {
		return nil, err
	}
	if _, ok := index["title"]; !ok {
		return nil, fmt.Errorf("1Password CSV is missing the Title column")
	}
	if _, ok := index["password"]; !ok {
		return nil, fmt.Errorf("1Password CSV is missing the Password column")
	}
	rows := make([]Row, 0, len(records)-1)
	for i, rec := range records[1:] {
		if allEmpty(rec) {
			continue
		}
		row := Row{
			Title:    field(rec, index, "title"),
			URL:      field(rec, index, "url"),
			Username: field(rec, index, "username"),
			Password: rawField(rec, index, "password"),
			OTP:      rawField(rec, index, "otp"),
			Favorite: field(rec, index, "favorite"),
			Tags:     field(rec, index, "tags"),
			Notes:    field(rec, index, "notes"),
		}
		if row.Title == "" {
			return nil, fmt.Errorf("csv row %d has no Title", i+2)
		}
		row.Archived = truthy(field(rec, index, "archived"))
		rows = append(rows, row)
	}
	return rows, nil
}

func headerIndex(head []string) (map[string]int, error) {
	index := make(map[string]int, len(head))
	for i, raw := range head {
		name := normalizeHeader(raw)
		if name == "" {
			continue
		}
		key, ok := headerAliases[name]
		if !ok {
			continue // unknown columns are ignored, not fatal
		}
		if _, dup := index[key]; dup {
			return nil, fmt.Errorf("1Password CSV has duplicate %q columns", key)
		}
		index[key] = i
	}
	if len(index) == 0 {
		return nil, fmt.Errorf("1Password CSV header was not recognised")
	}
	return index, nil
}

func normalizeHeader(h string) string {
	h = strings.ToLower(strings.TrimSpace(h))
	h = strings.ReplaceAll(h, "_", " ")
	h = strings.ReplaceAll(h, "-", " ")
	return strings.Join(strings.Fields(h), " ")
}

func field(rec []string, index map[string]int, key string) string {
	return strings.TrimSpace(rawField(rec, index, key))
}

// rawField keeps the exported bytes verbatim. Passwords and one-time-code
// seeds can start or end with whitespace, and trimming them would silently
// change a credential during a one-way migration.
func rawField(rec []string, index map[string]int, key string) string {
	i, ok := index[key]
	if !ok || i >= len(rec) {
		return ""
	}
	return rec[i]
}

func allEmpty(rec []string) bool {
	for _, v := range rec {
		if strings.TrimSpace(v) != "" {
			return false
		}
	}
	return true
}

func truthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "true", "yes", "1", "y":
		return true
	}
	return false
}
