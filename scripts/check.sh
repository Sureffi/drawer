#!/bin/sh
# scripts/check.sh — every oracle this repo has, in one command.
#
# None of these is a golden file: the Go tests and the hooks module's are one
# case per rule written into the code.
#
# Every stage reports through `stage`, which is the only thing here that
# may set `fail`. POSIX exempts every non-final command of an AND-OR list
# from `set -e`, so `cmd && say ok` would let a red suite end on "all clear".
set -e
cd "$(dirname "$0")/.."
fail=0
say() { printf '%-34s %s\n' "$1" "$2"; }

# stage LABEL CMD... — run it, keep its output, and speak either way.
stage() {
  label=$1
  shift
  if out=$("$@" 2>&1); then
    say "$label" "ok"
  else
    say "$label" "FAILED"
    printf '%s\n' "$out" | head -30 | sed 's/^/    /'
    fail=1
    return 1
  fi
}

# The layers, and what each of them may import — every package this module
# has, the binary's included, in what it imports for the build and for its
# laws alike: a law reaching sideways is the same edge as any other. A cycle
# is the compiler's to catch; a sideways edge — the picture importing box
# drawing, notice importing cells — compiles fine and is the thing this
# asserts. drawer is the top and may import any of them, and cells from one
# file of its own (wall).
layers_table() {
  cat <<'TABLE'
  grid       (nothing internal)
  term       (nothing internal)
  wasm       (nothing internal)
  svg        wasm
  layout     grid
  theme      layout
  notice     grid layout
  cells      grid layout
  pixel      grid term layout theme svg
  drawer     grid term layout theme notice cells pixel
  cmd/drawer drawer
TABLE
}
# sideways reads the listing on stdin and prints every import that is not
# in the table. A function rather than a loop inside a substitution: the sh
# on macOS is bash 3.2, which cannot parse a case inside $( ), and the
# first push to a Mac runner stopped here with a syntax error.
sideways() {
  while read -r p rest; do
    pkg=${p#github.com/sureffi/drawer/}
    pkg=${pkg#internal/}
    allowed=$(layers_table | awk -v k="$pkg" '$1 == k { $1 = ""; print }')
    for i in $rest; do
      case $i in
      github.com/sureffi/drawer/*) ;;
      *) continue ;;
      esac
      d=${i#github.com/sureffi/drawer/}
      d=${d#internal/}
      case " $allowed " in
      *" $d "*) ;;
      *) echo "$pkg -> $d is not a layer $pkg may import" ;;
      esac
    done
  done
}
layers() {
  # The listing is taken first and on its own. A package that will not load
  # makes go list answer nothing, and nothing reads as no sideways edges —
  # the stage passing on a tree it never saw.
  list=$(go list -f '{{.ImportPath}} {{join .Imports " "}} {{join .TestImports " "}} {{join .XTestImports " "}}' \
    ./cmd/... ./internal/...) || return 1
  bad=$(printf '%s\n' "$list" | sideways | sort -u)
  [ -z "$bad" ] || { printf '%s\n\nthe layers, and what each may import:\n' "$bad"; layers_table; return 1; }
  wall
}
# wall holds box drawing to the one place it is drawn: the places no picture
# reaches (internal/drawer/wall.go). Every other file, laws included, gets
# there through it.
wall() {
  files=$(grep -l '"github.com/sureffi/drawer/internal/cells"' cmd/*/*.go internal/*/*.go | grep -v '^internal/cells/')
  [ "$files" = internal/drawer/wall.go ] || {
    printf 'internal/cells is imported by:\n%s\nand only internal/drawer/wall.go may\n' "$files"
    return 1
  }
}

# The blob is what its SOURCE line says: the line names a blob in its
# package and the sha256 scripts/blobs.sh wrote for it.
sha256() {
  if command -v sha256sum >/dev/null 2>&1; then sha256sum "$1" | cut -d' ' -f1
  else shasum -a 256 "$1" | cut -d' ' -f1; fi
}
blob_sourced() {
  for s in internal/svg/SOURCE; do
    d=$(dirname "$s")
    while read -r name sum rest; do
      [ "sha256:$(sha256 "$d/$name")" = "$sum" ] || { echo "$d/$name is not the blob $s names"; return 1; }
    done <"$s"
  done
}

mkdir -p bin
# A failed build makes every stage below it a lie. Stop rather than report
# on the last binary that happened to compile.
stage "build" go build -o bin/drawer ./cmd/drawer || exit 1
stage "vet" go vet ./... || true
# macOS is a platform this repo ships and nobody here runs. The build-tagged
# files compile on every push or they compile on nobody's machine.
stage "vet: darwin" env GOOS=darwin GOARCH=arm64 go vet ./... || true
stage "layers" layers || true
stage "blob: as sourced" blob_sourced || true
gofmt_clean() { f=$(gofmt -l .); [ -z "$f" ] || { printf '%s\n' "$f"; return 1; }; }
stage "gofmt" gofmt_clean || true
stage "laws (go test -race)" go test -race ./... || true

# A theme file is read by graphviz's parser; the example themes must load
# and paint, and the theme in force — Claude Code's, derived — must print as
# DOT.
for f in themes/tokyonight.dot themes/tokyonight-day.dot; do
  stage "theme: $f" ./bin/drawer -theme $f -dot testdata/chain.dot -png "bin/$(basename "$f" .dot).png" || true
done
stage "show-theme" ./bin/drawer -show-theme || true
stage "context" ./bin/drawer -context || true

# The plugin's manifest and hooks, as Claude Code reads them, and the
# hooks module's laws, run by Claude Code's own kit. Only where claude is on
# the PATH; the files are still in the repo either way.
if command -v claude >/dev/null 2>&1; then
  stage "plugin: validate" claude plugin validate . --strict || true
  stage "plugin: validate, manifest" claude plugin validate .claude-plugin/plugin.json --strict || true
  stage "plugin: module laws" claude plugin test . || true
else
  say "plugin: validate" "skipped (no claude)"
  say "plugin: module laws" "skipped (no claude)"
fi
# The wrapper, on this checkout: a built bin/drawer is linked into a scratch
# data dir and the context line comes back through it.
stage "plugin: sh -n" sh -n scripts/drawer scripts/release.sh scripts/blobs.sh || true
rm -rf bin/pdata
session_speaks() {
  CLAUDE_PLUGIN_ROOT=. CLAUDE_PLUGIN_DATA=bin/pdata ./scripts/drawer session </dev/null |
    grep -q '^drawer: a ```dot fence' &&
    [ "$(readlink bin/pdata/drawer)" = "$PWD/bin/drawer" ]
}
stage "plugin: session" session_speaks || true
# The module's door: no plugin variable in sight, as a hooks module's child
# has none, and the checkout's binary found from where the script is. The
# kind is the place's (elementForm): a picture outside tmux, screen, mosh
# and a background job nobody forced, glyphs behind them, whatever stdout
# is. A notice is text too, and it is no drawing.
drew() {
  el=$(cat) || return 1
  printf '%s\n' "$el" | grep -q -E '"kind":"(text|image)"' &&
    ! printf '%s\n' "$el" | grep -q '"notice":true' || { printf '%.300s\n' "$el"; return 1; }
}
element_draws() {
  printf 'digraph { a -> b }' | env -u CLAUDE_PLUGIN_ROOT -u CLAUDE_PLUGIN_DATA ./scripts/drawer element 80 | drew
}
stage "plugin: element" element_draws || true
# The same door for a fence in another language, which the module names
# last.
element_draws_svg() {
  printf '<svg xmlns="http://www.w3.org/2000/svg" width="200" height="40"><rect width="200" height="40" fill="#264"/></svg>' |
    env -u CLAUDE_PLUGIN_ROOT -u CLAUDE_PLUGIN_DATA ./scripts/drawer element 80 0 svg | drew
}
stage "plugin: element, svg" element_draws_svg || true
# The same door in a plugin installed from git: the wrapper in Claude
# Code's cache with no binary beside it, and the one its session hook
# downloaded, named for its version, in the data directory the cache path
# names — beside an older version's, which draws nothing.
rm -rf bin/pcfg
element_from_data() {
  cached=bin/pcfg/plugins/cache/mk/drawer/0.0.0
  pdata=bin/pcfg/plugins/data/drawer-mk
  rel=$(sed -n 's/^release=//p' scripts/drawer)
  mkdir -p "$cached/scripts" "$pdata" &&
    cp scripts/drawer "$cached/scripts/" &&
    ln -s "$PWD/bin/drawer" "$pdata/drawer-$rel" &&
    printf '#!/bin/sh\necho {\\"kind\\":\\"none\\"}\n' >"$pdata/drawer" && chmod +x "$pdata/drawer" &&
    printf 'digraph { a -> b }' | env -u CLAUDE_PLUGIN_ROOT -u CLAUDE_PLUGIN_DATA "$cached/scripts/drawer" element 80 | drew
}
stage "plugin: element, git install" element_from_data || true

# The picture, to a file: the same cut a reply shows. Nothing gates this —
# the picture is painted in the binary, so a box that can run the laws can
# draw one — and the second draws again in the pens the graph asked for.
stage "png: testdata/chain.dot" ./bin/drawer -dot testdata/chain.dot -png bin/chain.png -width 100 || true
stage "png: testdata/colour.dot" ./bin/drawer -dot testdata/colour.dot -png bin/colour.png -width 100 || true
# An svg fence, through resvg: the SVG as written.
stage "png: testdata/badge.svg" ./bin/drawer -svg testdata/badge.svg -png bin/badge.png -width 100 || true

[ $fail -eq 0 ] && say "" "all clear" || say "" "FAILURES ABOVE"
exit $fail
