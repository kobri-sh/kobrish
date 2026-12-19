// Command licenses writes THIRD-PARTY-LICENSES.txt: the license of every
// third-party module built into the apps (desktop on each OS and, when
// ../kobrish-mobile is there, Android), of Go itself and of the fonts.
// scripts/build.sh puts it next to the app in every package. Run it from the
// repository root after changing dependencies:
//
//	go run ./tools/licenses
package main

import (
	"bytes"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

type mod struct{ path, dir string }

func list(dir, goos string) []mod {
	// Module root, and every package folder that has a license of its own
	// (golang.org/x/exp/shiny/materialdesign/icons: Apache-2.0 in a BSD module).
	cmd := exec.Command("go", "list", "-deps", "-f", "{{with .Module}}{{.Path}}|{{.Dir}}\n{{$.ImportPath}}|{{$.Dir}}|pkg{{end}}", "./cmd/kobrish")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOOS="+goos, "CGO_ENABLED=1")
	out, err := cmd.Output()
	if err != nil {
		log.Fatalf("go list (%s, %s): %v", dir, goos, err)
	}
	var mods []mod
	for _, l := range strings.Split(string(out), "\n") {
		p, d, ok := strings.Cut(l, "|")
		if !ok || p == "github.com/kobri-sh/kobrish" || p == "kobrish-mobile" || strings.HasPrefix(p, "github.com/kobri-sh/kobrish/") || strings.HasPrefix(p, "kobrish-mobile/") {
			continue
		}
		if d, ok = strings.CutSuffix(d, "|pkg"); ok && len(licenseFiles(d)) == 0 {
			continue
		}
		mods = append(mods, mod{p, d})
	}
	return mods
}

func licenseFiles(dir string) []string {
	var out []string
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		n := strings.ToUpper(e.Name())
		if !e.IsDir() && (strings.HasPrefix(n, "LICENSE") || strings.HasPrefix(n, "LICENCE") || strings.HasPrefix(n, "COPYING") || n == "UNLICENSE" || strings.HasPrefix(n, "NOTICE")) {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return out
}

func main() {
	b := collect()
	if err := os.WriteFile("THIRD-PARTY-LICENSES.txt", b, 0o644); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("THIRD-PARTY-LICENSES.txt: %d bytes\n", len(b))
}

// collect builds the file's content.
func collect() []byte {
	seen := map[string]mod{}
	for _, goos := range []string{"linux", "windows", "darwin"} {
		for _, m := range list(".", goos) {
			seen[m.path] = m
		}
	}
	if _, err := os.Stat("../kobrish-mobile/go.mod"); err == nil {
		for _, m := range list("../kobrish-mobile", "android") {
			seen[m.path] = m
		}
	}
	var paths []string
	for p := range seen {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	var b bytes.Buffer
	b.WriteString("KobriSH includes the following software. Each part keeps its own license.\n")
	add := func(name, file string) {
		text, err := os.ReadFile(file)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Fprintf(&b, "\n\n=== %s\n\n%s", name, strings.TrimSpace(string(text)))
	}
	add("Go (standard library and runtime)", filepath.Join(runtime.GOROOT(), "LICENSE"))
	add("Noto fonts", "pkg/assets/fonts/LICENSE-Noto.txt")
	add("gioui.org/x/explorer (vendored in internal/explorer)", "internal/explorer/LICENSE")
	if f := "../kobrish-mobile/internal/billing/LICENSE"; len(licenseFiles(filepath.Dir(f))) > 0 {
		add("Google Play Billing Library and what it needs (Android app)", f)
	}
	for _, p := range paths {
		files := licenseFiles(seen[p].dir)
		if len(files) == 0 {
			log.Fatalf("no license file for %s in %s", p, seen[p].dir)
		}
		for i, f := range files {
			name := p
			if i > 0 {
				name += " (" + filepath.Base(f) + ")"
			}
			add(name, f)
		}
	}
	b.WriteString("\n")
	return b.Bytes()
}
