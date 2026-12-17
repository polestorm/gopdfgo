# gopdfgo, folio and Chromium compared

A side-by-side view of three ways to turn HTML into PDF from a Go program, written to show where gopdfgo is
strong and where it is not. The measured numbers come from one run on 2026-11-26 (gopdfgo `c228df4`, folio at
commit `29bca95` of 2026-11-18, Chrome 158 through `--headless --print-to-pdf`, one Apple M4 laptop, the same
input, fonts and stylesheets for every engine); method, commands and raw results are in
[`benchmarks.md`](benchmarks.md) (ADR 0055).

## The projects

| | Chromium (headless) | folio | gopdfgo |
|---|---|---|---|
| What it is | a web browser that can print a page to PDF | a PDF library for Go with its own layout engine and an HTML converter | an HTML + CSS + SVG to PDF engine in Go, built for paginated documents |
| Started | 2008 (headless mode 2017) | March 2026 | November 2026; the layout core derives from WeasyPrint (2011) through a Go port |
| Maintainers, popularity | Google and a large community; the most used rendering engine | 17 contributors, about 880 GitHub stars, release v0.11 (October 2026) | one maintainer; public since November 2026 (v0.1.0) |
| Licence | BSD-3-Clause (Chromium) | Apache-2.0 | Apache-2.0 |
| Maturity | very high | young, fast-moving (`MIGRATING.md` lists breaking changes) | young; validated mainly on W3C tests and real business documents |

## Size and dependencies

| | Chromium | folio | gopdfgo |
|---|---|---|---|
| Installed size | about 460 MB on Linux plus system libraries (2.2 GB as a macOS app) | 11.7 MB command-line binary (`go build`, macOS arm64) | 22.0 MB command-line binary (`go build`, macOS arm64, 2026-12-01; 1.3 MB of it is the MathML typesetter gomathgo with its font, which `-tags nomath` leaves out, ADR 0057) |
| Dependencies | system libraries (fonts, NSS, graphics), a writable home directory, a browser process to manage | 3 Go modules (`golang.org/x/image`, `x/net`, `x/text`) | 5 Go modules, all pure Go (go-text, `golang.org/x/*`, gomathgo in the command only; `go version -m`, 2026-12-17); no network code |
| cgo / external processes | separate browser process | no / no | no / no |
| Use from Go | through DevTools (e.g. chromedp) or a subprocess | library call | library call or command line |

## Speed and memory

| Document | Chromium | folio | gopdfgo |
|---|---|---|---|
| invoice, 3 pages (`invoice-b-60rows`), whole process | 563 ms (browser started per document) | 24 ms | 42 ms |
| the same invoice inside a running program | not measured | 17 ms | 31 ms; 26 ms with a font cache shared between calls |
| illustrated book, about 255 pages | 2.2 s | 0.49 s | 1.13 s |
| the same book four times, about 1020 pages | 4.7 s | 1.9 s | 4.4 s |
| peak memory, business documents (9) | 718–822 MB (sum over 8–10 browser processes, an upper bound) | 25–49 MB | 44–104 MB |
| peak memory, book | 1.45 GB | 0.28 GB | 0.40 GB |

The folio and gopdfgo rows compare the same work: the book and the business documents have no table of
contents, so gopdfgo lays them out in a single pass. folio does not support `target-counter()` (its issue #222)
or `counter(pages)` in the page content, so documents that need a second layout pass were not compared with
it.

folio is the fastest and the lightest: a median 2.0 times faster than gopdfgo over 42 documents rendered
inside a running program (1.6 times when gopdfgo keeps its fonts parsed with `FontCache`) and up to 5 times on
documents with thousands of inline styles or many small tables; gopdfgo is faster on the SVG report, the
page-break document and the long register table. folio prints the four-times book on 1121 pages and in a
107 MB file, because it writes each repeated image again. Chromium pays for starting a browser: 4.0–21 times
gopdfgo's time on the nine business documents, about the same at a thousand pages. With a table of contents of
page numbers and "page X of Y" in the text, gopdfgo needs further pagination passes over the pages that change
(the 1020-page book takes 5.0 s instead of 4.4 s; ADR 0036); neither of the others fills these in at all (see
Features).

## Output

| | Chromium | folio | gopdfgo |
|---|---|---|---|
| Page count equal to Chromium (40 test documents) | reference | 24 of 40 | 38 of 40 |
| Words on the same page as in Chromium | reference | 50% | 92% |
| Median vertical offset of words | reference | 54 pt | 0.2 pt |
| PDF size, invoices (untagged) | 21–45 kB (`--disable-pdf-tagging`) | 21–49 kB | 21–46 kB |
| PDF size, invoices, default settings | 37–377 kB (tagged) | 21–49 kB | 21–46 kB (untagged by default) |
| PDF size, illustrated book | 26.6 MB (untagged) | 26.7 MB | 26.3 MB |
| Same input gives the same bytes | no: 0 of 40 files equal to its own earlier output | yes, by design | yes: 44 of 44 in separate processes; 46 756 W3C renders on 2026-11-24 |
| Unsupported CSS | developer tools console | ignored silently | reported as warnings |

The invoice sizes are within 10% of each other, so no engine is called smaller here. An earlier measurement with
fonts passed as `data:` URLs found Chromium's invoices 17–26% smaller (`docs/chromium-comparison.md`, 2026-11-20).

## Features

✓ supported, ◐ partly, ✗ not supported. Entries marked “not documented” were not found in the project’s documentation and were not tested.

| | Chromium | folio | gopdfgo |
|---|---|---|---|
| JavaScript | ✓ | ✗ | ✗ |
| CSS layout: flexbox, grid, multi-column | ✓ | ◐ | ✓ (no `subgrid`) |
| W3C CSS reftests passed (11 areas) | reference | not published | 9484 of 10962 (9020 exact, 464 within anti-aliasing edges) |
| `@page` margin boxes | ✓ | ◐ 6 of 16 | ✓ 16 of 16 |
| Named pages, `:first`/`:left`/`:right`/`:blank` | ◐ (no `:blank`) | ◐ (`:first`/`:left`/`:right` only) | ✓ |
| Running headers (`string-set`, `position: running()`) | ✗ | ◐ `string-set` | ✓ |
| Table of contents with page numbers (`target-counter()`) | ✗ | ✗ | ✓ |
| "Page X of Y" in the page content (`counter(pages)`) | ✗ (margin boxes only) | ✗ | ✓ |
| Footnotes (`float: footnote`) | ✗ | ✗ (not documented) | ✓ |
| `widows` / `orphans` as the specification defines them | ◐ | ✓ | ✓ |
| SVG | ✓ | ◐ (basic shapes; text, clipping and filters limited) | ✓ (194 of 235 runnable W3C SVG reftests, 191 exact) |
| MathML formulas | ✓ MathML Core, as text in the PDF | ✗ (the text of the elements, one after another) | ✓ typeset as SVG by a caller's function (`Options.Math`; gomathgo in the `gopdfgo` command), alternative text in tagged PDF; copied and found as linear UnicodeMath text (`(a+b)/c`) and, in tagged PDF, MathML attached to the formula (ADR 0059); a rejected formula stays text with a warning. Same layout as Chrome on `testdata/math/formulas.html` (ADR 0057) |
| Right-to-left and bidirectional text | ✓ | ✓ | ✗ |
| Vertical writing | ✓ | ✗ (not documented) | ✗ |
| Hyphenation | ✓ (system dictionaries) | ◐ English | ✓ 24 languages built in |
| Line breaking by the Unicode rules (UAX #14) | ✓ | ◐ at spaces and between CJK characters | ✓ |
| System fonts | ✓ | ◐ fallback lookup | ◐ only in a separate build (`-tags systemfonts`) |
| PDF/A | ✗ | ✓ | ✓ 2b, 2a, 3b, 3a |
| Tagged PDF / PDF/UA | ◐ tagged by default, PDF/UA not claimed | ◐ tagged | ✓ PDF/UA-1 (veraPDF on all corpus documents) |
| Factur-X / ZUGFeRD e-invoices | ✗ | ✓ | ✓ (veraPDF and Mustang) |
| HTML form elements (`<input>`, `<select>`, `<textarea>`) | printed as they look | printed as they look | printed as they look |
| Fillable PDF form fields | ✗ | ◐ created from Go code at given coordinates (not from HTML); filling and flattening existing PDF forms | ◐ signature fields placed in HTML (`data-pdf-signature`) |
| Barcodes | ✗ | ✓ | ✗ |
| Digital signatures: PAdES levels | ✗ | ✓ B-B, B-T, B-LT, B-LTA | ✓ B-B, B-T, B-LT, B-LTA (optional package `sign`), with archive timestamp renewal (`AddDocumentTimestamp`, `ArchiveDeadline`); checked with `pdfsig`, `openssl`, veraPDF and the EU DSS validator |
| Signing any existing PDF (incremental update, earlier signatures kept) | ✗ | ✓ | ✓ |
| Signature fields placed in HTML (visible signature) | ✗ | ✗ (invisible only) | ✓ `data-pdf-signature`, tagged as `Form` in PDF/UA |
| Signing from the command line | ✗ | ✓ PEM key | ✓ separate command `gopdfgo-sign`, PEM or PKCS#12 key |
| External signers (HSM, smart card, remote signing) | ✗ | ✓ | ✓ any Go `crypto.Signer` |
| Verifying signatures in existing PDF files | ✗ | ✓ | ✗ |
| Certification signatures (`/DocMDP`) | ✗ | ✗ (not documented) | ✓ levels 1–3; signing respects an existing `/DocMDP` and `/FieldMDP` |
| Reading, merging, redacting, encrypting PDF files | ✗ | ✓ | ✗ |
| Other platforms | any OS with Chromium | WASM, C library, Java SDK | Go only |

## Summary

**gopdfgo is strong at** printing HTML documents the way a browser lays them out, and at what browsers do not
do for print: running headers, tables of contents with page numbers, "page X of Y" in text, footnotes, all 16
margin boxes, built-in hyphenation for 24 languages, PDF/A, PDF/UA and Factur-X, all in one dependency-free
binary that gives the same bytes for the same input.

**gopdfgo is weaker at** speed and memory compared with folio, at writing systems (no right-to-left or
vertical text), at everything that is not printing HTML (fillable form fields other than signature fields, verifying signatures, barcodes, editing existing PDF
files), and at running scripts, which only a browser does. It is young (first public release v0.1.0, November 2026), while Chromium is
the reference engine and folio already has users.

**Choose Chromium** for arbitrary web pages, pages that need JavaScript, or right-to-left and vertical text,
when installing and running a browser is acceptable. **Choose folio** to build PDF files from Go code, fill or
sign forms, or process existing PDF files, when the HTML is simple. **Choose gopdfgo** for business documents
written in HTML and CSS (invoices, reports, statements, long paginated documents) that must look like they
do in a browser, meet archival and accessibility standards, and come out the same every time.
