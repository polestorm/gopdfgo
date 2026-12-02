# 0060 Stały test całego łańcucha wzorów DOCX → Markdown → HTML → PDF (`tools/chain`)

Status: przyjęta · 2026-12-02; wdrożona 2026-12-02

## Kontekst

Wzory z dokumentów Worda przechodzą przez cztery projekty: `godocxgo` (Office Math → LaTeX w Markdown),
`gomdgo` (`Config.Math`, ADR 0019 tam), `gomathgo` (LaTeX → MathML, MathML → SVG) i `gopdfgo`
(`Options.Math`, ADR 0057; tekst do kopiowania i MathML w `/AF`, ADR 0059). Każde ogniwo miało własne testy,
całego łańcucha nie sprawdzał żaden. Próba ręczna 2026-12-01 (7 plików z korpusu `godocxgo`, 208 wzorów,
programem poza repozytorium) przeszła, ale wykazała dwie rzeczy:

1. wzory blokowe stoją jeden pod drugim bez odstępu i górna granica sumy dotyka wzoru wyżej. Pomiar: rysunek
   mieści się dokładnie w prostokącie SVG, więc składają dobrze i `gomathgo`, i `gopdfgo`. Odstęp akapitów
   z DOCX ginie w Markdown, a arkusz UA MathML Core nie daje wzorowi blokowemu marginesu (Chrome tak samo);
2. odstęp `\ ` dawał w tekście do kopiowania `" "` (poprawione w `c02b8ac`, ADR 0059).

`godocxgo` stał się publiczny 2026-12-01 (`c2b0f54`), więc test może leżeć w publicznym `gopdfgo` i dać się
powtórzyć z zewnątrz.

## Decyzja

1. **Osobny moduł `tools/chain`** (`github.com/polestorm/gopdfgo/tools/chain`), jak inne narzędzia porównawcze:
   główny moduł `gopdfgo` nie zależy od `godocxgo` ani `gomdgo`. Łańcuch: `docx.Read` → `mdwriter.Write` →
   `markdown.New(Config{Math: formula.MathML})` → strona HTML → `htmlpdf.Render` z adapterem `mathsvg.FromMathML`
   (ten sam co w poleceniu `gopdfgo`). Wzór, którego `gomathgo` nie przyjmie, jest błędem testu, jak w poleceniu
   `gomdgo-full` (ADR 0020 w `gomdgo`).
2. **Wsad**:
   - `testdata/math/chain/formulas.docx`: 9 wzorów Office Math napisanych ręcznie według ECMA-376 część 1 § 22.1
     (ułamek, pierwiastki, suma, całka, macierz, symbol Newtona, granica z funkcją, indeksy, kreska nad,
     odstępy w tekście wzoru, wzór w wierszu). Buduje go `FormulasDOCX()` w stałych bajtach; `TestInputUpToDate`
     pilnuje, że plik w repozytorium jest tym, co buduje funkcja;
   - `06-hard.docx` z korpusu `godocxgo` w trzech wersjach (Word dla Windows, Word dla Maca, LibreOffice),
     brane z katalogu modułu `godocxgo` (`go list -m`), więc z wersji przypiętej w `go.mod`;
   - opcjonalnie każdy plik DOCX z katalogu `GOPDFGO_CHAIN_DOCX`, np. zestawy publiczne pobrane narzędziem
     `godocxgo` (`tools/fetch`, manifest z sumami). Plik bez wzorów kończy się na Markdown.
3. **Co sprawdza** (`TestChain`): liczba wzorów oddanych `Config.Math` równa liczbie `<math>` w HTML, liczbie
   elementów `Formula`, liczbie zakresów `/ActualText`; co najmniej jeden plik MathML w `/AF`; brak ostrzeżeń;
   drugi przebieg daje te same bajty; veraPDF PDF/UA-1 i PDF/A-3a, gdy `verapdf` jest w `PATH`.
   `TestFormulasExpected` porównuje z wzorcami LaTeX każdego wzoru (`formulas.latex.txt`) i, gdy jest
   `pdftotext`, tekst skopiowany z PDF (`formulas.text.txt`). Wzorce przepisuje `-update`.
4. **Odstęp wokół wzoru blokowego daje strona, nie silnik**: `math[display=block]{margin:.6em 0}` w arkuszu
   strony testu. `gopdfgo` trzyma arkusz UA MathML Core (żadnego marginesu), jak przeglądarka. Ten sam wiersz
   CSS powinien dodać ten, kto składa stronę z wyniku `gomdgo`; `gomdgo` daje fragment HTML bez stylów.
5. **Wersje**: `godocxgo`, `gomdgo` i `gomathgo` są przypięte pseudo-wersjami, dopóki nie mają wydań z wzorami
   (`gomathgo` v0.1.0/v0.2.0 po kampanii fuzzingu na `ef86aa5`, `gomdgo` v0.2.0 po 24 h fuzzingu K5 na
   `bc9ca36`). Po wydaniach `go.mod` modułu przechodzi na tagi, tak samo główny `go.mod` dla `gomathgo`.
6. CI uruchamia `tools/chain` w zadaniu `test` (macOS z poppler, bez veraPDF).

## Przy okazji: zapis liniowy

Wsad ujawnił dwie luki w `htmlpdf/mathlinear.go` (ADR 0059), poprawione razem z testem:

- `\overline` w `gomathgo` to `<mrow style="border-top:…">` (MathML Core nie ma `menclose`), więc kreska
  znikała z tekstu do kopiowania. Teraz `mrow` z kreską z CSS nad albo pod pisze to samo co `<mover>` z `¯`
  albo `<munder>` z `_`: `y┴¯`;
- `lim` jako `<mo movablelimits="true">` dawał `lim┬(x→0)`; teraz operator z ruchomymi granicami ma granice
  jak operator wielkości zmiennej: `lim_(x→0)`, tak samo jak `<mi>lim</mi>`.

## Wynik (2026-12-02, `gopdfgo` `c02b8ac` z poprawkami tej rundy, `godocxgo` `c2b0f54`, `gomdgo` `8a86fc8`,
`gomathgo` `b46580b`; veraPDF 1.30.0, pdftotext 26.10.0; Apple M4, macOS)

- wsad wbudowany (`go test ./...` w `tools/chain`): 4 pliki, 12 wzorów, wszystko zgodne, veraPDF PDF/UA-1
  i PDF/A-3a bez błędów, 5 s;
- zestawy publiczne `godocxgo` (`GOPDFGO_CHAIN_DOCX=…/godocxgo/testdata/fetched`, 3000 plików DOCX, 121 s):
  74 pliki z wzorami, 352 wzory, 34 pliki odrzucone przez `godocxgo` (uszkodzone i wrogie archiwa z zestawów
  „tylko odporność” oraz ECMA-376 część 4 ponad domyślnym limitem elementów). 73 z 74 plików przechodzą
  w całości, także veraPDF;
- **jeden błąd łańcucha**: `open-xml-sdk/…/equation/equation.docx` ma w `<m:t>` znak `〖` (U+3016), niewidoczny
  nawias grupujący liniowego zapisu UnicodeMath Worda. `godocxgo` przepisuje go do LaTeX bez zmian, `gomathgo`
  przyjmuje go jako operator, a czcionka STIX Two Math nie ma tego znaku, więc dwa wzory zostają tekstem
  (ostrzeżenie `missing-glyph`). Poprawka należy do `godocxgo` (para `〖…〗` to grupa `{…}`); zgłoszona
  właścicielowi.

## Znalezione przy okazji

Ostrzeżenie `content of element <p> lies below the bottom edge of the page` (`warnContentBelowPage`, nasze,
`internal/webrender/html/layout/layout.go`) padało na każdej stronie trzech dokumentów (druki Sejmu 750
i 979, ECMA-376 Primer), także bez żadnego wzoru, choć wskazane wiersze były widoczne. Przyczyna: te
dokumenty mają wiersze szersze niż strona, więc treść jest pomniejszona (ADR 0014) i ułożona na obszarze
powiększonym 1,5 raza, a ostrzeżenie porównywało pozycje w tych współrzędnych z niepowiększoną wysokością
strony. Poprawione 2026-12-02: dolna krawędź strony jest przeliczana tak samo jak rysowana treść (od
`PageScaleOriginY` w skali `PageScale`). Wynik: 10, 67 i 275 ostrzeżeń przed poprawką, 0 po niej; test
w `tests/content_loss_test.go` (`TestWarningForContentBelowPage`) sprawdza oba kierunki przy pomniejszeniu.
Test łańcucha nadal uznaje za błąd tylko ostrzeżenia o wzorach (obrazy z DOCX nie są podawane).

## Konsekwencje

+ każda zmiana w którymkolwiek z czterech projektów, która psuje wzory w PDF, wychodzi w jednym teście;
+ wsad i narzędzie są publiczne, test da się powtórzyć z zewnątrz;
− moduł `tools/chain` trzeba podnosić razem z wydaniami trzech zależności;
− wsad własny jest napisany według normy, nie zapisany Wordem; pliki z obiegu dają `06-hard` i zestawy
  publiczne `godocxgo`.
