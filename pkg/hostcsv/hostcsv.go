// Package hostcsv reads servers from a CSV file, as spreadsheets save them, and
// writes such files.
package hostcsv

import (
	"bytes"
	"encoding/binary"
	"encoding/csv"
	"errors"
	"io"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	maxSize  = 2 << 20
	maxRows  = 5000
	maxField = 255
)

var (
	ErrNotCSV   = errors.New("hostcsv: not a CSV file")
	ErrEncoding = errors.New("hostcsv: not UTF-8")
	ErrTooBig   = errors.New("hostcsv: too large")
	ErrEmpty    = errors.New("hostcsv: no servers")
)

// Problem is why a row can't be used.
type Problem int

const (
	OK      Problem = iota
	NoAddr          // no address
	BadAddr         // not a host name or an IP address
	BadPort
	BadText // too long, or with characters that can't be typed
	Example // left from Template
)

// Row is one server of the file. A Port of 0 was left empty.
type Row struct {
	Line                       int
	Name, Addr, User, Category string
	Port                       int
	Problem                    Problem
}

// File is what was read. Password says that there was a column with
// passwords; it is never read.
type File struct {
	Rows     []Row
	Password bool
}

type column int

const (
	colName column = iota
	colAddr
	colPort
	colUser
	colCategory
	colPassword
	columns
)

// titles are the names a column is known by, in small letters.
var titles = map[string]column{
	"name": colName, "server": colName, "server name": colName, "label": colName, "الاسم": colName, "اسم الخادم": colName, "اسم": colName,
	"address": colAddr, "host": colAddr, "hostname": colAddr, "host name": colAddr, "ip": colAddr, "ip address": colAddr, "addr": colAddr, "العنوان": colAddr, "عنوان": colAddr,
	"port": colPort, "ssh port": colPort, "المنفذ": colPort, "منفذ": colPort,
	"user": colUser, "username": colUser, "user name": colUser, "login": colUser, "المستخدم": colUser, "اسم المستخدم": colUser,
	"category": colCategory, "group": colCategory, "folder": colCategory, "التصنيف": colCategory, "تصنيف": colCategory, "المجموعة": colCategory,
	"password": colPassword, "pass": colPassword, "كلمة المرور": colPassword,
}

// The addresses of the examples are reserved for documentation, so they are
// nobody's server.
var examples = [2]string{"192.0.2.10", "db.example"}

// Table is the example file: the titles of the columns and two servers.
func Table(arabic bool) [][]string {
	if arabic {
		return [][]string{{"الاسم", "العنوان", "المنفذ", "المستخدم", "التصنيف"},
			{"مثال 1", examples[0], "22", "root", "العمل"}, {"مثال 2", examples[1], "2222", "deploy", "العمل"}}
	}
	return [][]string{{"name", "address", "port", "user", "category"},
		{"Example 1", examples[0], "22", "root", "Work"}, {"Example 2", examples[1], "2222", "deploy", "Work"}}
}

// Template is Table as a file for a spreadsheet to open: without the mark at
// the start Excel takes Arabic for something else.
func Template(arabic bool) []byte {
	b := "\ufeff"
	for _, r := range Table(arabic) {
		b += strings.Join(r, ",") + "\r\n"
	}
	return []byte(b)
}

// Read reads the servers in r.
func Read(r io.Reader) (File, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxSize+1))
	if err != nil {
		return File{}, err
	}
	if len(b) > maxSize {
		return File{}, ErrTooBig
	}
	text, err := decode(b)
	if err != nil {
		return File{}, err
	}
	sep := rune(0)
	if first, rest, _ := strings.Cut(text, "\n"); strings.HasPrefix(strings.ToLower(first), "sep=") { // Excel's own first line
		if s := strings.TrimRight(first[4:], "\r"); len(s) == 1 && strings.ContainsAny(s, ",;\t") {
			sep = rune(s[0])
		}
		text = rest
	}
	if sep == 0 {
		sep = separator(text)
	}
	cr := csv.NewReader(strings.NewReader(text))
	cr.Comma, cr.FieldsPerRecord, cr.LazyQuotes, cr.TrimLeadingSpace = sep, -1, true, sep != '\t'

	var f File
	var at [columns]int
	first := true
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return File{}, ErrNotCSV
		}
		line, _ := cr.FieldPos(0)
		empty := true
		for i := range rec {
			rec[i] = uncell(strings.TrimSpace(rec[i]))
			empty = empty && rec[i] == ""
		}
		if empty {
			continue
		}
		if first {
			first = false
			var titled bool
			if at, titled = header(rec); titled {
				f.Password = at[colPassword] >= 0
				continue
			}
		}
		if len(f.Rows) == maxRows {
			return File{}, ErrTooBig
		}
		get := func(c column) string {
			if i := at[c]; i >= 0 && i < len(rec) {
				return rec[i]
			}
			return ""
		}
		f.Rows = append(f.Rows, row(line, get))
	}
	if len(f.Rows) == 0 {
		return File{}, ErrEmpty
	}
	return f, nil
}

func decode(b []byte) (string, error) {
	switch {
	case bytes.HasPrefix(b, []byte("PK\x03\x04")), bytes.HasPrefix(b, []byte("\xd0\xcf\x11\xe0")): // .xlsx, .ods and .xls
		return "", ErrNotCSV
	case bytes.HasPrefix(b, []byte("\xff\xfe")), bytes.HasPrefix(b, []byte("\xfe\xff")): // Excel's "Unicode text"
		var order binary.ByteOrder = binary.LittleEndian
		if b[0] == 0xfe {
			order = binary.BigEndian
		}
		u := make([]uint16, 0, len(b)/2)
		for b = b[2:]; len(b) > 1; b = b[2:] {
			u = append(u, order.Uint16(b))
		}
		return string(utf16.Decode(u)), nil
	}
	b = bytes.TrimPrefix(b, []byte("\ufeff"))
	if bytes.IndexByte(b, 0) >= 0 {
		return "", ErrNotCSV
	}
	if !utf8.Valid(b) {
		return "", ErrEncoding
	}
	return string(b), nil
}

// separator is what the first line with one has most of. Where the comma is
// for decimals, spreadsheets write semicolons.
func separator(text string) rune {
	for line := range strings.Lines(text) {
		best, n := ',', 0
		for _, c := range ",;\t" {
			if k := strings.Count(line, string(c)); k > n {
				best, n = c, k
			}
		}
		if n > 0 {
			return best
		}
	}
	return ','
}

// header says which column is where. A file without titles has them in the
// order of Template, or only addresses.
func header(rec []string) (at [columns]int, titled bool) {
	for i := range at {
		at[i] = -1
	}
	for i, s := range rec {
		if c, ok := titles[strings.ToLower(s)]; ok && at[c] < 0 {
			at[c] = i
		}
	}
	if at[colAddr] >= 0 {
		return at, true
	}
	if at[colName] >= 0 && len(rec) > 1 && (at[colPort] >= 0 || at[colUser] >= 0) {
		return at, true // no addresses: every row will say so
	}
	if len(rec) == 1 {
		return [columns]int{-1, 0, -1, -1, -1, -1}, false
	}
	return [columns]int{0, 1, 2, 3, 4, -1}, false
}

func row(line int, get func(column) string) Row {
	r := Row{Line: line, Name: get(colName), Addr: strings.Trim(get(colAddr), "[]"), User: get(colUser), Category: get(colCategory)}
	for _, s := range []*string{&r.Name, &r.Addr, &r.User, &r.Category} {
		if len(*s) > maxField || strings.ContainsFunc(*s, func(c rune) bool { return !unicode.IsPrint(c) }) {
			*s, r.Problem = "", BadText
		}
	}
	port := get(colPort)
	switch n, err := strconv.Atoi(port); {
	case r.Problem != OK:
	case r.Addr == "":
		r.Problem = NoAddr
	case !validHost(r.Addr):
		r.Problem = BadAddr
	case port == "":
	case err != nil || n < 1 || n > 65535:
		r.Problem = BadPort
	default:
		r.Port = n
	}
	if r.Problem == OK && slices.Contains(examples[:], strings.ToLower(r.Addr)) {
		r.Problem = Example
	}
	return r
}

// validHost takes IP addresses and names, without a user or a port.
func validHost(h string) bool {
	if _, err := netip.ParseAddr(h); err == nil {
		return true
	}
	if strings.HasPrefix(h, "-") {
		return false
	}
	return !strings.ContainsFunc(h, func(c rune) bool {
		return !unicode.IsLetter(c) && !unicode.IsDigit(c) && !unicode.IsMark(c) && c != '.' && c != '-' && c != '_'
	})
}
