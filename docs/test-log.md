# Test log

What each release went through before and after it was tagged: fuzzing campaigns and runs over the test
corpora. Entries are appended and never edited; a repeated run gets a new line. Method and tools of the corpus
runs are in [`benchmarks.md`](benchmarks.md); raw results are in [`benchmarks/`](benchmarks/). The format is the
same in every go*go repository (ADR 0058).

Fuzzing time is given as **core-hours**: wall-clock time × fuzzing processes, one process per core. A campaign
of "24 h (6 h × 4)" ran 6 hours on 4 cores; a campaign marked **wall-clock** ran its full time on the clock.
Runs on the slower Synology NAS count wall-clock time only.

## v0.2.1 — 2026-12-27, `08aed7f`

### Fuzzing

`htmlpdf.FuzzRender` (arbitrary HTML, CSS and SVG) is new. It stops at the first failure, so each failure below
ended its run; the input was added to `htmlpdf/testdata/fuzz/FuzzRender/` and the next run started on the fixed
commit. Short local checks are not listed.

| Fuzzer | Where | From – to | Wall-clock | Processes | Core-hours | Executions | New inputs | Failures |
|---|---|---|---|---|---|---|---|---|
| `htmlpdf.FuzzRender` | M5 Pro (Apple M5 Pro, 15 cores), job `gopdfgo-1051dfe` | 2026-12-25 20:47 – 21:07 | 19 min | 12 | 3.9 | 892 569 | 1 393 | panic when several page groups end on one page; fixed in `612b6b0` |
| `htmlpdf.FuzzMathLinear` | M5 Pro (Apple M5 Pro, 15 cores), job `gopdfgo-1051dfe-2` | 2026-12-25 21:07 – 2026-12-26 01:07 | 4 h | 6 | 24.0 | 894 966 375 | 2 421 | none |
| `sign.FuzzArchiveInventory` | M5 Pro (Apple M5 Pro, 15 cores), job `gopdfgo-1051dfe-2` | 2026-12-25 21:07 – 2026-12-26 01:07 | 4 h | 6 | 24.0 | 337 993 036 | 1 674 | none |
| `htmlpdf.FuzzRender` | M6 (Apple M6, 12 cores), job `gopdfgo-612b6b0` | 2026-12-25 21:11 – 21:43 | 31 min | 6 | 3.1 | 826 637 | 1 223 | nested absolute boxes split between pages; fixed in `6ffb7e2` |
| `htmlpdf.FuzzRender` | M6 (Apple M6, 12 cores), job `gopdfgo-6ffb7e2` | 2026-12-25 21:48 – 23:09 | 1 h 21 min | 6 | 8.1 | 2 521 695 | 3 039 | `clear` after a float longer than two pages; fixed in `847df08` |
| `htmlpdf.FuzzRender` | M5 Pro (Apple M5 Pro, 15 cores), job `gopdfgo-847df08` | 2026-12-26 01:07 – 01:33 | 26 min | 12 | 5.2 | 1 212 101 | 1 937 | grid container split between pages; fixed in `4eca4ba` |
| `htmlpdf.FuzzRender` | M5 Pro (Apple M5 Pro, 15 cores), job `gopdfgo-4eca4ba` | 2026-12-26 01:48 – 02:03 | 15 min | 12 | 3.0 | 557 411 | 1 136 | `var()` on the root element; fixed in `aea8bc6` |
| `htmlpdf.FuzzRender` | M5 Pro (Apple M5 Pro, 15 cores), job `gopdfgo-aea8bc6` | 2026-12-26 02:14 – 03:08 | 55 min | 12 | 10.9 | 2 860 480 | 3 847 | flex row that never stopped making pages; fixed in `9bb9dfc` |
| `htmlpdf.FuzzRender` | M5 Pro (Apple M5 Pro, 15 cores), job `gopdfgo-9bb9dfc` | 2026-12-26 03:55 – 04:17 | 22 min | 12 | 4.4 | 1 047 535 | 1 591 | panic in a split `column-reverse` container; fixed in `09a606d` |
| `htmlpdf.FuzzRender` | M5 Pro (Apple M5 Pro, 15 cores), job `gopdfgo-09a606d` | 2026-12-26 04:44 – 05:01 | 16 min | 12 | 3.3 | 720 280 | 1 256 | panic on `rex` on the root element; fixed in `72273ea` |
| `htmlpdf.FuzzRender` | M5 Pro (Apple M5 Pro, 15 cores), job `gopdfgo-72273ea` | 2026-12-26 05:11 – 07:11 | 2 h | 12 | 24.0 | 8 541 715 | 7 339 | none |
| `htmlpdf.FuzzRender` | M5 Pro (Apple M5 Pro, 15 cores), job `gopdfgo-cca206b` | 2026-12-26 12:10 – 14:05 | 1 h 55 min | 12 | 22.9 | 7 868 498 | 7 089 | stack overflow on an SVG pattern that refers to its own ancestor; fixed in `09b4f6b` |
| `htmlpdf.FuzzRender` | M5 Pro (Apple M5 Pro, 15 cores), job `gopdfgo-09b4f6b` | 2026-12-26 14:17 – 15:37 | 1 h 20 min | 12 | 16.0 | 4 473 203 | 5 344 | nested floats that filled hundreds of empty pages (3 s for a small document); fixed in `3ca08bf` |
| `htmlpdf.FuzzRender` | M5 Pro (Apple M5 Pro, 15 cores), job `gopdfgo-3ca08bf` | 2026-12-26 16:07 – 18:07 | 2 h | 12 | 24.0 | 8 344 167 | 7 341 | none reported, but one worker process was stopped after 10 s on a single input while Go was minimizing; Go does not report or save such an input, so the run does not count as clean. The fuzzer now has its own limit of 3 s per rendering, which is reported |
| `htmlpdf.FuzzRender` | M5 Pro (Apple M5 Pro, 15 cores), job `gopdfgo-c7225b1` (library code as in `3ca08bf`) | 2026-12-26 18:22 – 20:22 | 2 h | 12 | 24.0 | 8 391 791 | 7 413 | none; no worker process was stopped |

Between `1051dfe` and `72273ea` no non-test Go file in `htmlpdf` and `sign` changed; the fixes are in `internal/webrender`.
The same holds up to `c7225b1`. The release differs from `c7225b1` only in the `EngineVersion` constant and documents.

### Test corpora

| Date | Commit | Corpus | Result | Raw result |
|---|---|---|---|---|
| 2026-12-26 | `72273ea` | W3C CSS reftests, 11 areas | 9487 of 10962 (9023 exact, 464 edge); 3 gains and no losses against the v0.1.0 baseline | [`2026-12-26-css.tsv`](benchmarks/2026-12-26-css.tsv) |
| 2026-12-26 | `72273ea` | W3C SVG reftests | 194 of 235 (191 exact, 3 edge), same as v0.1.1 | [`2026-12-26-svg.tsv`](benchmarks/2026-12-26-svg.tsv) |
| 2026-12-26 | `3ca08bf` | W3C CSS reftests, 11 areas | 9487 of 10962 (9023 exact, 464 edge); every test as on `72273ea` | identical to [`2026-12-26-css.tsv`](benchmarks/2026-12-26-css.tsv) |
| 2026-12-26 | `3ca08bf` | W3C SVG reftests | 194 of 235 (191 exact, 3 edge); every test as on `72273ea` | identical to [`2026-12-26-svg.tsv`](benchmarks/2026-12-26-svg.tsv) |

## v0.2.0 — 2026-12-22, `a6f8907`

### Fuzzing

| Fuzzer | Where | From – to | Wall-clock | Processes | Core-hours | Executions | New inputs | Failures |
|---|---|---|---|---|---|---|---|---|
| `sign.FuzzArchiveInventory` | Apple M4 laptop, local check | 2026-11-30, 60 s | 1 min | 2 | 0.03 | 18 904 | 84 | none |
| `sign.FuzzArchiveInventory` | M5 Pro (Apple M5 Pro, 15 cores), job `2fd7108` | queued 2026-11-30 23:47 | 2 h planned | 10 | 20 planned | | | |
| `htmlpdf.FuzzMathLinear` | Apple M4 laptop, local check before commit | 2026-12-01, 60 s | 1 min | 2 | 0.03 | 1 408 817 | 358 | none |
| `htmlpdf.FuzzMathLinear` | Apple M4 laptop, local check after the space, overline and limits changes (ADR 0060) | 2026-12-02, 60 s | 1 min | 2 | 0.03 | 152 268 | 28 | none |
| `sign.FuzzArchiveInventory` | M5 Pro (Apple M5 Pro, 15 cores), job `2fd7108` | 2026-12-03 10:50 – 12:50 | 2 h | 10 | 20.0 | 316 561 704 | 1 710 | none |
| `htmlpdf.FuzzMathLinear` | M5 Pro (Apple M5 Pro, 15 cores), job `ded9bec` | 2026-12-04 21:41 – 23:41 | 2 h | 12 | 24.0 | 949 647 283 | 2 406 | none |
| `sign.FuzzArchiveInventory` | M6 (Apple M6, 12 cores), job `gopdfgo-ded9bec` (commit `ded9bec`) | 2026-12-11 08:00 – 12:00 | 4 h | 6 | 24.0 | 417 037 147 | 1 724 | none |
| `htmlpdf.FuzzMathLinear` | M5 Pro (Apple M5 Pro, 15 cores), job `gopdfgo-ddcfc51` (library code as in `b0e84cc`) | queued 2026-12-17 12:20 | 4 h planned | 6 | 24 planned | | | |
| `sign.FuzzArchiveInventory` | M5 Pro (Apple M5 Pro, 15 cores), job `gopdfgo-ddcfc51` (library code as in `b0e84cc`) | queued 2026-12-17 12:20 | 4 h planned | 6 | 24 planned | | | |
| `htmlpdf.FuzzMathLinear` | M5 Pro (Apple M5 Pro, 15 cores), job `gopdfgo-ddcfc51` (library code as in `b0e84cc`) | 2026-12-17 12:45 – 16:45 | 4 h | 6 | 24.0 | 955 154 516 | 2 432 | none |
| `sign.FuzzArchiveInventory` | M5 Pro (Apple M5 Pro, 15 cores), job `gopdfgo-ddcfc51` (library code as in `b0e84cc`) | 2026-12-17 12:45 – 16:45 | 4 h | 6 | 24.0 | 356 685 820 | 1 772 | none |

The job `gopdfgo-ddcfc51` is named after a commit that no longer exists: on 2026-12-17 the history from
`8247053` on was rewritten to remove a binary committed by mistake, and `ddcfc51` became `b0e84cc`, with the
same files.

### Test corpora

| Date | Commit | Corpus | Result | Raw result |
|---|---|---|---|---|
| 2026-12-01 | `d608bb6` | MathML page `testdata/math/formulas.html` against Chrome 158 and folio | same layout as Chrome at 110 dpi except two line-breaking details; folio does not lay out MathML | [`2026-12-01-math.json`](benchmarks/2026-12-01-math.json) |
| 2026-12-02 | `c02b8ac` + this round | formula chain DOCX → godocxgo → gomdgo → gomathgo → gopdfgo (`tools/chain`, ADR 0060): built-in input (4 files, 12 formulas) and the public sets of godocxgo (3000 DOCX files, 74 with formulas, 352 formulas) | built-in: all pass, veraPDF PDF/UA-1 and PDF/A-3a clean; public sets: 73 of 74 files pass, `equation.docx` keeps 2 formulas as text (U+3016 from Word's linear notation, reported to godocxgo); 34 damaged files rejected by godocxgo | [ADR 0060](adr/0060-formula-chain-test.md) |

## v0.1.1 — 2026-11-26, `5de1cdb`

### Fuzzing

None: this version has no fuzzers (the first, `sign.FuzzArchiveInventory`, came after it).

### Test corpora

| Date | Commit | Corpus | Result | Raw result |
|---|---|---|---|---|
| 2026-11-26 | `c228df4` | 40 test documents against Chromium 158 and folio | page count equal to Chromium 38 of 40; words on the same page 92%; median vertical offset 0.2 pt | [`2026-11-26-compare.json`](benchmarks/2026-11-26-compare.json), [`2026-11-26-summary.md`](benchmarks/2026-11-26-summary.md) |
| 2026-11-26 | `c228df4` | W3C SVG reftests | 194 of 235 (191 exact, 3 edge) | [`2026-11-26-svg.tsv`](benchmarks/2026-11-26-svg.tsv) |
| 2026-11-26 | `c0b1a68` → `c109135` | W3C tests, byte reproducibility across the memory-leak fix | 0 differences over 11 689 documents and 46 756 renders | [`2026-11-26-w3cbytes.txt`](benchmarks/2026-11-26-w3cbytes.txt) |

## v0.1.0 — 2026-11-24, `77426a5`

### Fuzzing

None: this version has no fuzzers.

### Test corpora

| Date | Commit | Corpus | Result | Raw result |
|---|---|---|---|---|
| 2026-11-24 | `c0a9f7d` | W3C CSS reftests, 11 areas | 9484 of 10962 (9020 exact, 464 edge) | `tools/verify/baselines/css.tsv` |
| 2026-11-24 | `c0a9f7d` | W3C tests, byte reproducibility | 0 differences over 11 689 documents and 46 756 renders | log not kept |
