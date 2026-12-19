# Publishing to package managers

`scripts/build.sh` (and the release workflow) writes these next to each build. Each one points at the files of the GitHub release
with the same tag, so publish the release first.

| Manager | File | How to publish |
|---|---|---|
| apt / dnf | `.deb`, `.rpm` | Attached to the release; users install them directly. An apt/dnf repository can come later. |
| winget | `build/windows/<tag>/winget/*.yaml` | Pull request adding them under `manifests/s/KobriSH/KobriSH/<version>/` in github.com/microsoft/winget-pkgs (`wingetcreate submit` does this). |
| Scoop | `build/windows/<tag>/scoop/kobrish.json` | Commit to a bucket repository (e.g. `kobri-sh/scoop-bucket`); users run `scoop bucket add kobrish https://github.com/kobri-sh/scoop-bucket` once. |
| Homebrew | `build/macos/<tag>/kobrish.rb` | Commit to `Casks/` in a tap repository named `kobri-sh/homebrew-tap`; users run `brew install --cask kobri-sh/tap/kobrish`. |

Package names (`kobrish`, winget id `KobriSH.KobriSH`) must stay the same
from release to release so upgrades work. Unsigned builds work but show a warning
on first start (Windows SmartScreen, macOS Gatekeeper).
