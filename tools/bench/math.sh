#!/bin/sh
# math.sh <output dir>: the MathML test page (testdata/math/formulas.html) printed by gopdfgo (./cmd/gopdfgo, with
# the gomathgo adapter), Chromium and folio (tools/bench/folio-harness), each page rasterized at 110 dpi with
# pdftoppm for a side-by-side look. Writes <output dir>/math.json with the versions, commands and SHA-256 of
# every PDF. Run from the repository root; method in docs/benchmarks.md (MathML formulas), ADR 0057.
set -eu
OUT=$(mkdir -p "${1:?usage: math.sh <output dir>}" && cd "$1" && pwd)
PAGE=testdata/math/formulas.html
go build -o "$OUT/gopdfgo" ./cmd/gopdfgo
"$OUT/gopdfgo" -in "$PAGE" -out "$OUT/gopdfgo.pdf" -fonts testdata/fonts -root testdata -quiet
sh tools/bench/chromium.sh "$OUT/chromium" "$PAGE" >/dev/null
cp "$OUT/chromium/formulas.pdf" "$OUT/chromium.pdf"
(cd tools/bench/folio-harness && go build -o "$OUT/folio-harness" .)
"$OUT/folio-harness" -in "$PAGE" -root testdata/math -fonts testdata/fonts -out "$OUT/folio.pdf" >/dev/null
for e in gopdfgo chromium folio; do pdftoppm -r 110 -png "$OUT/$e.pdf" "$OUT/$e"; done
sum() { shasum -a 256 "$1" | cut -d' ' -f1; }
printf '{\n "date": "%s",\n "gopdfgo_commit": "%s",\n "go": "%s",\n "gomathgo": "%s",\n "chrome": "%s",\n "folio_version": "%s",\n "commands": {\n  "gopdfgo": "gopdfgo -in %s -out gopdfgo.pdf -fonts testdata/fonts -root testdata",\n  "chromium": "tools/bench/chromium.sh <dir> %s",\n  "folio": "folio-harness -in %s -root testdata/math -fonts testdata/fonts -out folio.pdf"\n },\n "sha256": {"gopdfgo": "%s", "chromium": "%s", "folio": "%s"}\n}\n' \
	"$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$(git rev-parse HEAD)" "$(go version)" \
	"$(go list -m -f '{{.Version}}' github.com/polestorm/gomathgo)" \
	"$(sed -n 's/.*"chrome": "\(.*\)",/\1/p' "$OUT/chromium/chromium.json")" \
	"$(sed -n 's/^require github.com\/carlos7ags\/folio //p' tools/bench/folio-harness/go.mod)" \
	"$PAGE" "$PAGE" "$PAGE" "$(sum "$OUT/gopdfgo.pdf")" "$(sum "$OUT/chromium.pdf")" "$(sum "$OUT/folio.pdf")" > "$OUT/math.json"
cat "$OUT/math.json"
