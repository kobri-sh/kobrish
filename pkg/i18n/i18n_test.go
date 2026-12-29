package i18n

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

var (
	callRe  = regexp.MustCompile(`i18n\.(T|F|Plural)\("([^"]+)"`)
	quoteRe = regexp.MustCompile(`"((?:cat|tun\.help)\.[a-z]+)"`)
	verbRe  = regexp.MustCompile(`%(?:\[\d+\])?[-+# 0]*\d*(?:\.\d+)?[a-zA-Z%]`)
)

// usedKeys scans the Go sources of the app for translation keys.
func usedKeys(t *testing.T) (plain, plural map[string]bool) {
	plain, plural = map[string]bool{}, map[string]bool{}
	root := filepath.Join("..", "..")
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "build" || strings.HasPrefix(d.Name(), ".")) && path != root {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range callRe.FindAllStringSubmatch(string(b), -1) {
			key := m[2]
			if strings.HasSuffix(key, ".") { // dynamic suffix, covered below
				continue
			}
			if m[1] == "Plural" {
				plural[key] = true
			} else {
				plain[key] = true
			}
		}
		if strings.Contains(path, filepath.Join("internal", "ui")) {
			for _, m := range quoteRe.FindAllStringSubmatch(string(b), -1) {
				plain[m[1]] = true
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"tun.help.local", "tun.help.remote", "tun.help.dynamic"} {
		plain[k] = true
	}
	for _, k := range []string{"unit.b", "unit.kb", "unit.mb", "unit.gb", "unit.tb", "unit.persec",
		"dur.dh", "dur.hm", "dur.m", "time.never", "time.now", "time.yesterday", "time.am", "time.pm",
		"date.md", "date.mdy", "month.1", "month.12"} {
		plain[k] = true
	}
	plural["time.minago"], plural["time.hourago"] = true, true
	return plain, plural
}

func TestAllKeysTranslated(t *testing.T) {
	plain, plural := usedKeys(t)
	if len(plain) < 200 {
		t.Fatalf("only found %d keys; scanner broken?", len(plain))
	}
	var missing []string
	for k := range plain {
		if !HasEnglish(k) {
			missing = append(missing, "en:"+k)
		}
		if !HasArabic(k) {
			missing = append(missing, "ar:"+k)
		}
	}
	for k := range plural {
		for _, f := range []string{".one", ".other"} {
			if !HasEnglish(k + f) {
				missing = append(missing, "en:"+k+f)
			}
		}
		for _, f := range []string{".one", ".two", ".few", ".other"} {
			if !HasArabic(k + f) {
				missing = append(missing, "ar:"+k+f)
			}
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("missing translations:\n%s", strings.Join(missing, "\n"))
	}
}

func verbs(s string) []string {
	var out []string
	for _, v := range verbRe.FindAllString(s, -1) {
		if v == "%%" {
			continue
		}
		out = append(out, v[len(v)-1:]) // the verb letter only; Arabic may reorder via %[n]
	}
	sort.Strings(out)
	return out
}

func TestFormatVerbsMatch(t *testing.T) {
	for k, e := range en {
		a, ok := ar[k]
		if !ok {
			continue
		}
		ev, av := strings.Join(verbs(e), ","), strings.Join(verbs(a), ",")
		if strings.HasSuffix(k, ".one") || strings.HasSuffix(k, ".two") {
			continue // singular forms often spell the number out
		}
		if ev != av {
			t.Errorf("%s: en verbs %q, ar verbs %q", k, ev, av)
		}
	}
}

func TestNoOrphanArabic(t *testing.T) {
	for k := range ar {
		if HasEnglish(k) {
			continue
		}
		if i := strings.LastIndex(k, "."); i > 0 && (strings.HasSuffix(k, ".two") || strings.HasSuffix(k, ".few") || strings.HasSuffix(k, ".hundred")) && HasEnglish(k[:i]+".other") {
			continue
		}
		t.Errorf("arabic key %q has no English source", k)
	}
}

func TestPluralArabic(t *testing.T) {
	Set(Arabic)
	defer Set(English)
	cases := map[int]string{1: "عنصر واحد", 2: "عنصران", 5: "5 عناصر", 11: "11 عنصرًا", 103: "103 عناصر"}
	for n, want := range cases {
		if got := Plural("files.items", n); got != want {
			t.Errorf("Plural(%d) = %q, want %q", n, got, want)
		}
	}
	if !RTL() {
		t.Error("Arabic should be RTL")
	}
}

func TestFormatting(t *testing.T) {
	Set(English)
	if got := Size(1536); got != "1.5 KB" {
		t.Errorf("Size = %q", got)
	}
	if got := Size(1024 * 1024); got != "1 MB" {
		t.Errorf("Size = %q", got)
	}
	if got := Duration(50*time.Hour + 10*time.Minute); got != "2d 2h" {
		t.Errorf("Duration = %q", got)
	}
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.Local)
	if got := ShortDate(time.Date(2026, 3, 4, 9, 0, 0, 0, time.Local), now); got != "Mar 4" {
		t.Errorf("ShortDate = %q", got)
	}
	Set(Arabic)
	defer Set(English)
	if got := ShortDate(time.Date(2025, 3, 4, 9, 0, 0, 0, time.Local), now); got != "4 مارس 2025" {
		t.Errorf("ShortDate ar = %q", got)
	}
	if got := Clock(time.Date(2026, 1, 1, 13, 5, 0, 0, time.Local)); got != "1:05 م" {
		t.Errorf("Clock ar = %q", got)
	}
}

// TestFormatArgCounts parses every i18n.F call and checks that the number of
// arguments matches the verbs in both translations.
func TestFormatArgCounts(t *testing.T) {
	root := filepath.Join("..", "..")
	fset := token.NewFileSet()
	checked := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "F" {
				return true
			}
			if id, ok := sel.X.(*ast.Ident); !ok || id.Name != "i18n" {
				return true
			}
			lit, ok := call.Args[0].(*ast.BasicLit)
			if !ok {
				return true
			}
			key, _ := strconv.Unquote(lit.Value)
			args := len(call.Args) - 1
			for name, tbl := range map[string]map[string]string{"en": en, "ar": ar} {
				if s, ok := tbl[key]; ok && verbCount(s) != args {
					t.Errorf("%s: %s passes %d args but %s string has %d verbs: %q", fset.Position(call.Pos()), key, args, name, verbCount(s), s)
				}
			}
			checked++
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked < 50 {
		t.Fatalf("only %d calls checked; scanner broken?", checked)
	}
}

// verbCount counts the arguments a format string consumes.
func verbCount(s string) int {
	maxIdx := 0
	for _, m := range regexp.MustCompile(`%\[(\d+)\]`).FindAllStringSubmatch(s, -1) {
		if n, _ := strconv.Atoi(m[1]); n > maxIdx {
			maxIdx = n
		}
	}
	if maxIdx > 0 {
		return maxIdx
	}
	return len(verbs(s))
}
