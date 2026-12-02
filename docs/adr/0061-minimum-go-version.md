# 0061 Najniższa wersja Go: 1.26

Status: przyjęta · 2026-12-02 (decyzja właściciela z 2026-11-27 dla całej rodziny go*go); wdrożona 2026-12-02

## Kontekst

Właściciel ustalił 2026-11-27 jedną najniższą wersję Go dla wszystkich repozytoriów rodziny: Go 1.26.
`gopdfgo` spełniał to od początku: główny `go.mod` i moduły w `tools/` (`tools/chain`,
`tools/bench/folio-harness`) mają `go 1.26.0`, tak samo oba wydania (`v0.1.0`, `v0.1.1`). Żaden wcześniejszy
ADR nie ustalał innej wersji (w szczególności 1.22), więc nic nie jest zastępowane. CI brało wersję z `go.mod`
(`go-version-file`), bez macierzy wersji, na akcjach `checkout@v4` i `setup-go@v5`.

## Decyzja

1. Najniższa wersja Go to 1.26: każdy `go.mod` w repozytorium ma `go 1.26` (lub `1.26.x`); obniżenie wymaga
   nowej decyzji.
2. CI zostaje przy `go-version-file: go.mod`; akcje podniesione do `actions/checkout@v7` i
   `actions/setup-go@v7`.
3. README mówi wprost „Requires Go 1.26 or newer”. Starszego wydania dla starszego Go nie ma: każde wymaga 1.26.

## Konsekwencje

+ jedna wersja w całej rodzinie, zgodna z wymaganiami zależności (`godocxgo`, `gomdgo`, `gomathgo`);
− użytkownik na Go starszym niż 1.26 nie zbuduje żadnej wersji `gopdfgo`.
