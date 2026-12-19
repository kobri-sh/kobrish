// Package version holds build metadata. The build script overrides these
// values with -ldflags "-X github.com/kobri-sh/kobrish/pkg/version.Version=... ".
package version

var (
	// Version is the semantic version from the VERSION file.
	Version = "dev"
	// Build is the monotonically increasing build number from BUILD_NUMBER.
	Build = "0"
	// Channel is "beta" while the builds are betas, and empty for final
	// ones (from the CHANNEL file). A beta is named by its build number.
	Channel = ""
	// Date is the UTC build timestamp.
	Date = ""
	// Repo is the GitHub repository ("owner/name") whose releases the app
	// checks for updates. Forks set KOBRISH_REPO when building.
	Repo = "kobri-sh/kobrish"
)

// Site is the website (the kobri-sh.github.io repository).
const Site = "https://kobri-sh.github.io/"

// RepoSet reports whether there is a repository to check for updates.
func RepoSet() bool { return Repo != "" }

// Beta reports whether this is a beta build.
func Beta() bool { return Channel == "beta" }

// BetaName is how beta build b of version v is called: "1.0.0 Beta-1".
func BetaName(v, b string) string { return v + " Beta-" + b }

// Short returns "1.0.0 (7)", or "1.0.0 Beta-7".
func Short() string {
	if Beta() {
		return BetaName(Version, Build)
	}
	return Version + " (" + Build + ")"
}

// String returns "1.0.0 (build 7)", or "1.0.0 Beta-7".
func String() string {
	if Beta() {
		return Short()
	}
	return Version + " (build " + Build + ")"
}
