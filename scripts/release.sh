#!/bin/sh
# scripts/release.sh VERSION — the release, as one command.
#
# Four binaries, each carrying at link time the version it was built as, a
# checksums file, and the plugin zipped with all four inside: what a
# stranger's `/plugin install drawer@drawer` downloads, sha256 checked,
# with no Go, no build and nothing on their machine. `drawer -version` then
# names what they have. The pins for the bare binaries go into
# scripts/drawer, so a checkout that arrived by git — an organisation
# pushing the plugin can only point at git — downloads the same binary the
# zip would have carried and checks it against the same sum.
#
# This repo is its own marketplace: .claude-plugin/marketplace.json names the
# zip by url and sha256, and the release reaches an install when main carries
# it. The last thing printed is the same entry for the house's own shelf,
# Sureffi/cyberware.sh, which is private.
#
# Order matters and is the reason this is a script: the binaries' sums go
# into the wrapper, the wrapper goes into the zip, the zip's sum goes into
# the marketplace, and the commit carries the wrapper and both manifests.
#
#   scripts/release.sh 0.2.0             # build, rewrite, commit, tag, push, release, entry
#   DRAWER_RELEASE_DRY=1 scripts/release.sh 0.2.0   # build, rewrite, entry; no git, no gh
#
# Needs: go, gh (logged in), and a clean tree on main. A dry run leaves the
# rewritten files in the tree for reading; `git checkout` takes them back.
set -e
cd "$(dirname "$0")/.."
v=${1:?usage: scripts/release.sh VERSION}
dry=${DRAWER_RELEASE_DRY:-}
repo=sureffi/drawer
url=https://github.com/$repo/releases/download/v$v

if [ -z "$dry" ]; then
	[ -z "$(git status --porcelain)" ] || { echo "release: the tree is not clean" >&2; exit 1; }
	[ "$(git branch --show-current)" = main ] || { echo "release: not on main" >&2; exit 1; }
	command -v gh >/dev/null 2>&1 || { echo "release: gh is not on the PATH" >&2; exit 1; }
fi
sha256() {
	if command -v sha256sum >/dev/null 2>&1; then sha256sum "$1" | cut -d' ' -f1
	else shasum -a 256 "$1" | cut -d' ' -f1; fi
}

rm -rf dist
mkdir -p dist/plugin/scripts/bin

# The binaries: static, stripped, paths trimmed, the version linked in, one
# per platform the wrapper knows how to name, and no VCS stamp. Go writes the
# commit into a binary by default, and this script commits after it builds,
# so a re-run at the release commit would build different bytes from the ones
# it had pinned and upload them against the old pins — measured, two adjacent
# commits differ with the stamp and are byte-identical without it. The
# version -X links in is the one fact a reader wants from the binary.
for t in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64; do
	os=${t%/*}
	arch=${t#*/}
	CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -buildvcs=false \
		-ldflags="-s -w -X github.com/sureffi/drawer/internal/drawer.version=$v" \
		-o "dist/drawer-$os-$arch" ./cmd/drawer
	echo "built drawer-$os-$arch $(du -h "dist/drawer-$os-$arch" | cut -f1)"
done
# The version, out of the one binary this box can run. -X names a package
# path and a variable, and neither the linker nor the build says a word when
# the name stops matching: every download would then call itself dev and the
# first reader to ask which one they have gets the wrong answer.
host="dist/drawer-$(go env GOOS)-$(go env GOARCH)"
if [ -x "$host" ]; then
	[ "$("$host" -version)" = "drawer $v" ] ||
		{ echo "release: the version did not link in" >&2; exit 1; }
	echo "linked drawer $v"
else
	echo "release: no native build here to ask; the version is unchecked" >&2
fi

(cd dist && for f in drawer-*; do echo "$(sha256 "$f")  $f"; done >checksums.txt)

# The pins, into the wrapper.
sed -i.bak "s|^release=.*|release=$v|" scripts/drawer
for t in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64; do
	os=${t%/*}
	arch=${t#*/}
	sed -i.bak "s|^sha_${os}_${arch}=.*|sha_${os}_${arch}=$(sha256 "dist/drawer-$os-$arch")|" scripts/drawer
done
rm -f scripts/drawer.bak
sed -i.bak "s|\"version\": \"[^\"]*\"|\"version\": \"$v\"|" .claude-plugin/plugin.json
rm -f .claude-plugin/plugin.json.bak

# The zip: the plugin and nothing else, binaries inside, at the zip's root.
cp -r hooks LICENSE NOTICE README.md dist/plugin/
mkdir -p dist/plugin/.claude-plugin
cp .claude-plugin/plugin.json dist/plugin/.claude-plugin/
cp scripts/drawer dist/plugin/scripts/
cp dist/drawer-* dist/plugin/scripts/bin/
if command -v zip >/dev/null 2>&1; then
	(cd dist/plugin && zip -q -r -9 ../drawer-plugin.zip .)
else
	(cd dist/plugin && python3 -c '
import os, zipfile
with zipfile.ZipFile("../drawer-plugin.zip", "w", zipfile.ZIP_DEFLATED, compresslevel=9) as z:
    for d, _, fs in os.walk("."):
        for f in fs:
            p = os.path.join(d, f)
            z.write(p, os.path.relpath(p, "."))
')
fi
echo "zipped drawer-plugin.zip $(du -h dist/drawer-plugin.zip | cut -f1)"

# The marketplace, pointed at the zip. It is not in the zip, so the sum holds.
sed -i.bak -e "s|\"url\": \"[^\"]*\"|\"url\": \"$url/drawer-plugin.zip\"|" \
	-e "s|\"sha256\": \"[^\"]*\"|\"sha256\": \"$(sha256 dist/drawer-plugin.zip)\"|" \
	-e "s|\"version\": \"[^\"]*\"|\"version\": \"$v\"|" .claude-plugin/marketplace.json
rm -f .claude-plugin/marketplace.json.bak

# The shelf entry: drawer in Sureffi/cyberware.sh's marketplace, pointed at
# the zip. Printed last, for the shelf to land.
entry=$(cat <<JSON
    {
      "name": "drawer",
      "source": {
        "source": "archive",
        "url": "$url/drawer-plugin.zip",
        "sha256": "$(sha256 dist/drawer-plugin.zip)"
      },
      "version": "$v",
      "description": "A \`\`\`dot or \`\`\`svg fence in a reply is drawn in place."
    }
JSON
)
shelf() { printf 'the shelf entry, for Sureffi/cyberware.sh .claude-plugin/marketplace.json:\n%s\n' "$entry"; }

if [ -n "$dry" ]; then
	echo "dry: dist/ built; scripts/drawer, plugin.json and marketplace.json rewritten; no git, no gh"
	shelf
	exit 0
fi
# The commit and the tag, unless a run before this one already made them:
# a re-run after a failed upload picks up where it stopped, with the same
# bytes, because the build above is a function of the source alone.
if git rev-parse -q --verify "refs/tags/v$v" >/dev/null; then
	echo "tag v$v exists; uploading to it"
else
	git add .claude-plugin/plugin.json .claude-plugin/marketplace.json scripts/drawer
	git commit -q -m "drawer: release v$v"
	git tag "v$v"
	git push -q origin main "v$v"
fi
# GitHub is where the release stands and nothing mirrors to it: without the
# tag there, gh would make one on whatever commit GitHub's main is at.
git push -q "https://github.com/$repo.git" main "v$v"
# The release, then its assets. Separately, and the upload retried: on this
# repository uploads.github.com has answered 404 to an asset on both releases
# so far — the first release's, minutes after the repository was made, and
# the second's plugin zip, five times in fifty seconds and then not at all a
# quarter of an hour later — and gh takes a half-made release down with the
# first failure. An upload that breaks off leaves an asset behind in GitHub's
# `starter` state under the name the next try wants, and that name is then
# refused, so every try first sweeps what did not finish. The zip is named
# once: dist/drawer-* already matches it, and naming it again after the
# glob uploaded it twice under --clobber, and the second upload of the same
# name was the one uploads.github.com refused, eight times out of eight on
# v0.3.0, while one upload of it by hand went through at once.
gh release view "v$v" >/dev/null 2>&1 || gh release create "v$v" --title "drawer v$v" \
	--notes "\`/plugin marketplace add sureffi/drawer\` then \`/plugin install drawer@drawer\`. The zip is the plugin with every binary inside; the bare binaries are what a git checkout downloads, checked against checksums.txt."
sweep() {
	gh api "repos/$repo/releases/tags/v$v" --jq '.assets[] | select(.state != "uploaded") | .id' |
		while read -r id; do gh api -X DELETE "repos/$repo/releases/assets/$id" >/dev/null; done
}
n=0
until sweep; gh release upload "v$v" dist/drawer-* dist/checksums.txt --clobber; do
	n=$((n + 1))
	[ $n -lt 8 ] || { echo "release: the upload failed eight times" >&2; exit 1; }
	echo "release: upload failed; again in 60s ($n)" >&2
	sleep 60
done
echo "released v$v: $(gh release view "v$v" --json url --jq .url)"
shelf
