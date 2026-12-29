// Package i18n provides the UI string tables (English and Arabic) and
// locale-aware formatting. Arabic switches the whole UI to right-to-left.
package i18n

import (
	"fmt"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
)

// Supported languages.
const (
	English = "en"
	Arabic  = "ar"
)

var current atomic.Value // string

func init() { current.Store(English) }

// Set selects the active language ("en" or "ar"); unknown values select English.
func Set(lang string) {
	if lang != Arabic {
		lang = English
	}
	current.Store(lang)
}

// Lang returns the active language.
func Lang() string { return current.Load().(string) }

// RTL reports whether the active language is written right-to-left.
func RTL() bool { return Lang() == Arabic }

// Resolve maps a preference ("", "en", "ar") and the OS language tag to a
// supported language.
func Resolve(pref, system string) string {
	switch pref {
	case English, Arabic:
		return pref
	}
	for _, tag := range strings.FieldsFunc(system, func(r rune) bool { return r == ',' || r == ':' }) {
		lang := strings.ToLower(tag)
		if i := strings.IndexAny(lang, "-_.@"); i >= 0 {
			lang = lang[:i]
		}
		if lang == English || lang == Arabic {
			return lang
		}
	}
	return English
}

func table() map[string]string {
	if Lang() == Arabic {
		return ar
	}
	return en
}

// T returns the translation of key, falling back to English, then the key.
func T(key string) string {
	if s, ok := table()[key]; ok {
		return s
	}
	if s, ok := en[key]; ok {
		return s
	}
	return key
}

// F formats the translation of key with args.
func F(key string, args ...any) string {
	if RTL() {
		// A path, file name or host inside an Arabic sentence keeps its own left-to-right order
		// ("/var/www" would otherwise show as "var/www/").
		for i, a := range args {
			if s, ok := a.(string); ok {
				args[i] = Keep(s)
			}
		}
	}
	return fmt.Sprintf(T(key), args...)
}

// LTRMark (U+200E LEFT-TO-RIGHT MARK) is invisible; around left-to-right text inside
// right-to-left text it keeps neutral characters at its ends (/, ., brackets) with it.
const LTRMark = "\u200e"

// Keep returns s so that it keeps its own order inside Arabic text.
func Keep(s string) string {
	if s == "" || !RTL() || hasRTL(s) {
		return s
	}
	return LTRMark + s + LTRMark
}

// Dots joins details with " • ", each staying whole and in reading order. A
// plain join in Arabic let a number after a Latin name leave its unit:
// "host • 5 ms" showed the 5 on the host's side.
func Dots(parts ...string) string {
	if !RTL() {
		return strings.Join(parts, " • ")
	}
	const rtlMark = "\u200f"
	kept := make([]string, len(parts))
	for i, p := range parts {
		kept[i] = Keep(p)
	}
	return strings.Join(kept, rtlMark+" • "+rtlMark)
}

func hasRTL(s string) bool {
	for _, r := range s {
		if unicode.In(r, unicode.Arabic, unicode.Hebrew) {
			return true
		}
	}
	return false
}

// Plural picks key+".one" or key+".other" (Arabic adds ".two" and ".few").
func Plural(key string, n int) string {
	form := "other"
	if Lang() == Arabic {
		switch {
		case n == 1:
			form = "one"
		case n == 2:
			form = "two"
		case n%100 >= 3 && n%100 <= 10:
			form = "few"
		case n >= 100 && n%100 < 3: // "1000 خادم", unlike "20 خادمًا"
			form = "hundred"
		}
	} else if n == 1 {
		form = "one"
	}
	k := key + "." + form
	if _, ok := table()[k]; !ok {
		k = key + ".other"
	}
	s := T(k)
	if !strings.Contains(s, "%") { // forms like "عنصران" spell the number out
		return s
	}
	return fmt.Sprintf(s, n)
}

// Size formats a byte count ("1.2 KB").
func Size(n int64) string {
	units := []string{T("unit.b"), T("unit.kb"), T("unit.mb"), T("unit.gb"), T("unit.tb")}
	f := float64(n)
	i := 0
	for f >= 1024 && i < len(units)-1 {
		f /= 1024
		i++
	}
	switch {
	case i == 0:
		return fmt.Sprintf("%d %s", n, units[0])
	case f >= 100:
		return fmt.Sprintf("%.0f %s", f, units[i])
	default:
		return strings.Replace(fmt.Sprintf("%.1f %s", f, units[i]), ".0 ", " ", 1)
	}
}

// Rate formats bytes per second.
func Rate(bps float64) string {
	if bps < 0 {
		return "—"
	}
	return F("unit.persec", Size(int64(bps)))
}

// Duration formats an uptime ("18d 4h", "3h 12m", "45m").
func Duration(d time.Duration) string {
	days := int(d.Hours()) / 24
	hours := int(d.Hours()) % 24
	mins := int(d.Minutes()) % 60
	switch {
	case days > 0:
		return F("dur.dh", days, hours)
	case hours > 0:
		return F("dur.hm", hours, mins)
	default:
		return F("dur.m", mins)
	}
}

// Ago formats a past time relative to now ("2 min ago", "Yesterday").
func Ago(t, now time.Time) string {
	if t.IsZero() {
		return T("time.never")
	}
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return T("time.now")
	case d < time.Hour:
		return Plural("time.minago", int(d.Minutes()))
	case d < 24*time.Hour:
		return Plural("time.hourago", int(d.Hours()))
	case d < 48*time.Hour:
		return T("time.yesterday")
	default:
		return ShortDate(t, now)
	}
}

// ShortDate formats a file time like a file manager: time today,
// "Yesterday", "Dec 14" this year, else "Dec 14, 2024".
func ShortDate(t, now time.Time) string {
	t, now = t.Local(), now.Local()
	y1, m1, d1 := t.Date()
	y2, m2, d2 := now.Date()
	switch {
	case y1 == y2 && m1 == m2 && d1 == d2:
		return Clock(t)
	case y1 == y2 && m1 == m2 && d1 == d2-1:
		return T("time.yesterday")
	case y1 == y2:
		return F("date.md", Month(m1), d1)
	default:
		return F("date.mdy", Month(m1), d1, y1)
	}
}

// Clock formats a time of day ("12:40 PM" / "12:40 م").
func Clock(t time.Time) string {
	h := t.Hour()
	suffix := T("time.am")
	if h >= 12 {
		suffix = T("time.pm")
	}
	h %= 12
	if h == 0 {
		h = 12
	}
	return fmt.Sprintf("%d:%02d %s", h, t.Minute(), suffix)
}

// Month returns the short month name.
func Month(m time.Month) string { return T(fmt.Sprintf("month.%d", int(m))) }

// Keys returns every key in the English table (used by tests).
func Keys() []string {
	out := make([]string, 0, len(en))
	for k := range en {
		out = append(out, k)
	}
	return out
}

// HasArabic reports whether key has an Arabic translation (used by tests).
func HasArabic(key string) bool { _, ok := ar[key]; return ok }

// HasEnglish reports whether key has an English string (used by tests).
func HasEnglish(key string) bool { _, ok := en[key]; return ok }
