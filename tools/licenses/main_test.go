package main

import (
	"bytes"
	"os"
	"testing"
)

// THIRD-PARTY-LICENSES.txt must match the dependencies: run go run ./tools/licenses.
func TestUpToDate(t *testing.T) {
	if testing.Short() {
		t.Skip("runs go list")
	}
	if err := os.Chdir("../.."); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat("../kobrish-mobile/go.mod"); err != nil {
		t.Skip("needs ../kobrish-mobile: the file also covers the Android app")
	}
	have, err := os.ReadFile("THIRD-PARTY-LICENSES.txt")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(have, collect()) {
		t.Fatal("THIRD-PARTY-LICENSES.txt is out of date: run go run ./tools/licenses")
	}
}
