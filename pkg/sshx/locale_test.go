package sshx

import "testing"

func TestPickLang(t *testing.T) {
	for _, c := range []struct{ list, own, want string }{
		{"C\nC.utf8\nen_US.utf8\nPOSIX\n", "en_US.UTF-8", "C.utf8"},
		{"C\nC.UTF-8\nPOSIX\n", "", "C.UTF-8"},
		{"C\naa_DJ.utf8\nar_EG.utf8\nen_GB.utf8\nen_US\nen_US.iso88591\nen_US.utf8\n", "ar_EG.UTF-8", "ar_EG.utf8"},
		{"C\naa_DJ.utf8\nen_GB.utf8\nen_US.utf8\n", "de_DE.UTF-8", "en_US.utf8"},
		{"C\nPOSIX\nde_DE.utf8\n", "", "de_DE.utf8"},
		{"C\nPOSIX\n", "en_US.UTF-8", "C.UTF-8"},
		{"", "", "C.UTF-8"},
	} {
		if got := pickLang(c.list, c.own); got != c.want {
			t.Errorf("%q with %q: %s, want %s", c.list, c.own, got, c.want)
		}
	}
}
