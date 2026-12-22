# Test log

What each release went through before and after it was tagged: fuzzing campaigns and runs over the test
corpora. Entries are appended and never edited; a repeated run gets a new line. Method and tools of the corpus
runs are in [`benchmarks.md`](benchmarks.md); raw results are in [`benchmarks/`](benchmarks/). The format is the
same in every go*go repository (ADR 0058).

Fuzzing time is given as **core-hours**: wall-clock time × fuzzing processes, one process per core. A campaign
of "24 h (6 h × 4)" ran 6 hours on 4 cores; a campaign marked **wall-clock** ran its full time on the clock.
Runs on the slower Synology NAS count wall-clock time only.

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
