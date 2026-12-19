package update

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestParseTag(t *testing.T) {
	for tag, want := range map[string]struct {
		v  string
		b  int
		ok bool
	}{
		"v1.0.3-b12":    {"1.0.3", 12, true},
		"1.2.0-b7":      {"1.2.0", 7, true},
		"v1.0.0-beta-1": {"1.0.0 Beta-1", 1, true},
		"v1.0.0-beta1":  {ok: false},
		"v1.0.0-beta-0": {ok: false},
		"v1.0.3":        {ok: false},
		"v1.0-b3":       {ok: false},
		"v1.0.0-b0":     {ok: false},
		"nightly":       {ok: false},
	} {
		v, b, ok := ParseTag(tag)
		if ok != want.ok || v != want.v || b != want.b {
			t.Errorf("ParseTag(%q) = %q %d %v, want %q %d %v", tag, v, b, ok, want.v, want.b, want.ok)
		}
	}
}

func serve(t *testing.T, status int, body string) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ua := r.Header.Get("User-Agent"); !strings.HasPrefix(ua, "kobrish/") {
			t.Errorf("User-Agent = %q", ua)
		}
		if r.URL.RawQuery != "" || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Error("request carries more than a plain GET")
		}
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestLatest(t *testing.T) {
	ctx := context.Background()
	url := serve(t, 200, `{"tag_name":"v1.0.3-b12","body":"  Fixes\n","html_url":"https://example.com/r/12"}`)
	r, err := Latest(ctx, http.DefaultClient, url, "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if r != (Release{Version: "1.0.3", Build: 12, URL: "https://example.com/r/12"}) {
		t.Fatalf("got %+v", r)
	}

	for name, c := range map[string]struct {
		status int
		body   string
	}{
		"not found":  {404, `{"message":"Not Found"}`},
		"rate limit": {403, `{"message":"API rate limit exceeded"}`},
		"bad json":   {200, `<html>`},
		"bad tag":    {200, `{"tag_name":"latest"}`},
		"prerelease": {200, `{"tag_name":"v2.0.0-b20","prerelease":true}`},
	} {
		if _, err := Latest(ctx, http.DefaultClient, serve(t, c.status, c.body), "1.0.0"); err == nil {
			t.Errorf("%s: no error", name)
		}
	}

	// Offline: an unreachable address fails quickly with the caller's timeout.
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if _, err := Latest(ctx, http.DefaultClient, "http://127.0.0.1:1/", "1.0.0"); err == nil {
		t.Error("offline: no error")
	}
}
