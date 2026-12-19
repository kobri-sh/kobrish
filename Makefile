# Thin wrapper around scripts/build.sh. Each build target bumps BUILD_NUMBER
# once; use `make release` to build every platform under one number.
.PHONY: run test vet shots icon linux windows macos release clean-build tag guide-shots print-tag readme-links

TAG = v$(shell cat VERSION)-b$(if $(shell cat CHANNEL),eta-)$(shell cat BUILD_NUMBER)

run:
	go run ./cmd/kobrish

test:
	go test ./...

vet:
	go vet ./...

# Renders screens (phone, tablet, desktop; English/Arabic; light/dark) to build/shots.
shots:
	SHOTS=$(CURDIR)/build/shots go test ./pkg/ui -run TestShots -count=1 -v

guide-shots:
	scripts/guide-shots.sh

icon:
	go run ./tools/appicon -o cmd/kobrish/appicon.png

linux windows macos:
	scripts/build.sh $@

release:
	scripts/build.sh all

clean-build:
	rm -rf build/*/v* build/*/latest build/shots

# Tags the current VERSION/BUILD_NUMBER (e.g. v1.0.0-b2, or v1.0.0-beta-2). Pushing the tag runs
# .github/workflows/release.yml. Raise BUILD_NUMBER and commit first.
tag:
	@grep -q -F "/download/$(TAG)/" README.md && grep -q -F "/download/$(TAG)/" README.ar.md || \
	  { echo "the READMEs link to another version: run make readme-links and commit"; exit 1; }
	git tag -a "$(TAG)" -m "KobriSH $(TAG)"
	@echo "now run: git push origin $(TAG)"

print-tag:
	@echo "$(TAG)"

# Points the READMEs' download links at the current VERSION/CHANNEL/BUILD_NUMBER.
readme-links:
	scripts/readme-links.sh "$(TAG)"
