package hostcsv

import (
	"bytes"
	"encoding/csv"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Write is the file for rows, which Read gives back as they are; only what it
// refuses, like characters that can't be seen, is left out of names. It starts with
// the mark that Template has. Passwords have no place in it.
func Write(rows []Row, arabic bool) ([]byte, error) {
	if len(rows) == 0 {
		return nil, ErrEmpty
	}
	if len(rows) > maxRows {
		return nil, ErrTooBig
	}
	b := bytes.NewBufferString("\ufeff")
	w := csv.NewWriter(b)
	w.UseCRLF = true
	w.Write(Table(arabic)[0])
	for _, r := range rows {
		port := ""
		if r.Port != 0 {
			port = strconv.Itoa(r.Port)
		}
		w.Write([]string{cell(r.Name), cell(r.Addr), port, cell(r.User), cell(r.Category)})
	}
	if w.Flush(); w.Error() != nil {
		return nil, w.Error()
	}
	if b.Len() > maxSize {
		return nil, ErrTooBig
	}
	return b.Bytes(), nil
}

func cell(s string) string {
	s = strings.TrimSpace(strings.Map(func(c rune) rune {
		if !unicode.IsPrint(c) {
			return -1
		}
		return c
	}, s))
	for len(s) > maxField {
		_, n := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-n]
	}
	if formula(s) {
		s = "'" + s
	}
	return s
}

// formula reports whether a spreadsheet would run s instead of showing it. A '
// before it stops that; one that is there already gets another, so that Read can
// take one away.
func formula(s string) bool {
	s = strings.TrimLeft(s, "'")
	return s != "" && strings.ContainsRune("=+-@", rune(s[0]))
}

func uncell(s string) string {
	if t, ok := strings.CutPrefix(s, "'"); ok && formula(t) {
		return t
	}
	return s
}
