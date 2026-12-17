# 0062 Bez `benoitkugler/pdf`, `pstokenizer` i `hhrutter/lzw`: usunięta ścieżka odczytu PDF

Status: przyjęta · 2026-12-17 (decyzja właściciela: pytanie 31, wariant 2; nowe brzmienie litery „I” zasad ROADIE)

## Kontekst

Od 2026-12-17 litera „I” zasad rodziny (`polestorm/README.md`) dopuszcza zależność od modułów go*go, a obcą
zależność tylko jako uzasadniony wyjątek. `gopdfgo` miał trzy obce moduły z zapisu PDF: `benoitkugler/pdf`
(tabele kodowań, typy metryk Type1, parsery fontów Type1 i CFF, filtry strumieni), `benoitkugler/pstokenizer`
(parser CMap) i pośrednio `hhrutter/lzw` (filtr LZW), oraz `benoitkugler/textlayout` w jednym teście.

Pomiar `deadcode` od `cmd/` i `htmlpdf/` (2026-12-17) pokazał, że wszystko, co ich używało, należy do ścieżki
odczytu istniejących PDF-ów, której `gopdfgo` nie ma: `fonts/encoding.go`, pakiety `fonts/cmaps`
i `fonts/standardfonts`, metody `fonts.simpleFont` i `fonts.compositeFont` oraz dekodowanie filtrów w `model`
(osiągalne tylko przez refleksję). Z `internal/pdflib/fonts` żyją wyłącznie typy `TextSpaced`, `BuiltFont`
i `Font`. Plan w `open-questions.md` (pytanie 31) zakładał odtworzenie tabel kodowań ze specyfikacji; okazało się
zbędne.

## Decyzja

1. Martwy kod usunięty (szczegóły w `../provenance.md`, sekcja `internal/pdflib/`).
2. Testy, które sprawdzały wynik czytnikiem `benoitkugler/pdf`, używają `pdfinfo` z popplera jako czarnej skrzynki
   (bez popplera test jest pomijany, jak w `tests/`), a test zakładek własnego dekodera ciągu tekstowego PDF
   (ISO 32000-1, 7.3.4.2 i 7.9.2.2). `TestLoadFont` używa `go-text/typesetting` zamiast `textlayout`.
   `TestKerning` (bez asercji, na usuniętych metrykach) usunięty.
3. Z `go.mod` znikają `benoitkugler/pdf`, `benoitkugler/pstokenizer`, `benoitkugler/textlayout`, `hhrutter/lzw`;
   z `docs/third-party-notices.txt` noty `pstokenizer` i `lzw`. Nota `benoitkugler/pdf` zostaje, bo zostaje
   przejęty kod w `internal/pdflib`.

## Sprawdzenie (2026-12-17, macOS arm64)

- 170 plików HTML z `testdata` (co czwarty po sortowaniu), każdy zwykle i z `-tagged`, binarka sprzed zmiany
  i po niej (`go build -trimpath ./cmd/gopdfgo`, `-fonts testdata/fonts`): 340 z 340 PDF-ów identycznych bajt
  w bajt;
- `go version -m`: 5 modułów zamiast 8 (README, `../comparison.md`);
- testy jak w CI (`./htmlpdf/... ./sign/... ./cmd/... ./tests/`, `tools/chain`): wszystkie przechodzą;
  `./internal/...`: nie przechodzi pięć testów przejętego kodu (`TestRoundedRect`, `TestTextSubsetComposite`,
  `TestSelectors`, `TestMatchers`, `TestFloats2`), te same na commicie `d0ca9b7` sprzed zmiany.

## Znalezisko

Niezależny czytnik pokazał błąd, który ukrywał czytnik tego samego autora: pliki szyfrowane RC4 (`model`,
`UseStandardEncryptionHandler`) otwierają się hasłem użytkownika, ale **poppler i Ghostscript odrzucają hasło
właściciela**, a `benoitkugler/pdf` je przyjmował. Szyfrowanie nie jest dostępne w API `gopdfgo`, więc użytkowników
to nie dotyczy; test sprawdza tylko hasło użytkownika i hasła błędne. Zapis w pytaniu 31.

## Konsekwencje

+ trzy obce moduły mniej w binarce i w ocenie walidacji (QMS);
+ testy wyniku nie zależą od czytnika tego samego autora co zapis;
− część testów wymaga popplera (był już wymagany przez `tests/` i CI);
− zmiana kodu biblioteki: kandydat do wydania potrzebuje nowej kampanii fuzzingu.
