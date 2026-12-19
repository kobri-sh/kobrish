package i18n

import "testing"

func TestResolve(t *testing.T) {
	for _, c := range []struct{ pref, system, want string }{
		{"", "", English},
		{"", "ar_EG", Arabic},
		{"", "ar:en", Arabic},
		{"", "en-US,ar-EG", English},
		{"", "fr-FR,ar-EG,en-US", Arabic}, // the first one we have
		{"", "arn-CL", English},           // Mapudungun, not Arabic
		{"en", "ar-EG", English},
		{"ar", "en-US", Arabic},
	} {
		if got := Resolve(c.pref, c.system); got != c.want {
			t.Errorf("Resolve(%q, %q) = %q, want %q", c.pref, c.system, got, c.want)
		}
	}
}
