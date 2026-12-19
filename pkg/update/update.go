// Package update checks the release page for a newer build. It never
// downloads or replaces anything: the app links to the release page and the
// user installs the update the same way they installed the app.
package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	kver "github.com/kobri-sh/kobrish/pkg/version"
)

// Release is a published version.
type Release struct {
	Version string // "1.0.3", or "1.0.3 Beta-12"
	Build   int    // 12
	URL     string // release page
}

// Tags look like v1.0.3-b12, or v1.0.3-beta-12 for a beta: version and build
// number, as scripts/build.sh names its output folders.
var tagRE = regexp.MustCompile(`^v?(\d+\.\d+\.\d+)-(b|beta-)(\d+)$`)

// ParseTag splits a release tag into version (as shown to people) and build
// number. Betas and final builds share one count, so a final build is newer
// than the betas before it.
func ParseTag(tag string) (version string, build int, ok bool) {
	m := tagRE.FindStringSubmatch(strings.TrimSpace(tag))
	if m == nil {
		return "", 0, false
	}
	b, err := strconv.Atoi(m[3])
	if err != nil || b <= 0 {
		return "", 0, false
	}
	if m[2] == "beta-" {
		return kver.BetaName(m[1], strconv.Itoa(b)), b, true
	}
	return m[1], b, true
}

// LatestURL is the GitHub API address of repo's latest release ("owner/name").
func LatestURL(repo string) string {
	return "https://api.github.com/repos/" + repo + "/releases/latest"
}

// Latest fetches the latest release from url (see LatestURL). It sends no
// information about the user: a plain GET with the app name as User-Agent.
func Latest(ctx context.Context, client *http.Client, url, appVersion string) (Release, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return Release{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "kobrish/"+appVersion)
	resp, err := client.Do(req)
	if err != nil {
		return Release{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Release{}, fmt.Errorf("release check: %s", resp.Status)
	}
	var body struct {
		Tag        string `json:"tag_name"`
		URL        string `json:"html_url"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil {
		return Release{}, fmt.Errorf("release check: %w", err)
	}
	if body.Draft || body.Prerelease {
		return Release{}, errors.New("release check: latest release is not final")
	}
	v, b, ok := ParseTag(body.Tag)
	if !ok {
		return Release{}, fmt.Errorf("release check: unexpected tag %q", body.Tag)
	}
	return Release{Version: v, Build: b, URL: body.URL}, nil
}

// Interval between checks while the app runs; FirstDelay after start so the
// check never competes with startup.
const (
	Interval   = 24 * time.Hour
	FirstDelay = 5 * time.Second
)
