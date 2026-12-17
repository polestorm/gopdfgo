# 0057 Wzory MathML: funkcja „`<math>` → SVG” w `Options.Math`, adapter `gomathgo` w poleceniu

Status: przyjęta · 2026-12-01

## Kontekst

HTML na wejściu niesie wzory jako MathML (`<math>`). Decyzja właściciela z 2026-11-30 (`gomathgo`, ADR 0010,
sekcja „Postać wzoru w HTML i w PDF”, przekaz dla sąsiadów w `gomathgo/docs/notes-from-gomdgo.md`):
HTML niesie domyślnie MathML, a SVG powstaje przy druku do PDF. Zamianę `<math>` → SVG robi `gomathgo`
(`mathsvg.FromMathML`, pakiet jeszcze niestabilny, bez wydania), a gopdfgo rysuje wynik swoim interpreterem
SVG. Do 2026-12-01 gopdfgo nie składał wzorów: `<math>` był elementem w wierszu z tekstem swoich elementów
(`<mi>` jedną literą kursywą matematyczną, ADR brak), bez reguł arkusza UA, a w PDF z tagami był `Formula`
bez tekstu alternatywnego.

Ręczna próba z 2026-11-30 (gopdfgo 0.1.1 bez zmian, SVG z `gomathgo` wstawione w HTML) pokazała, że wzór
w wierszu staje na linii bazowej, rozmiar idzie za rozmiarem pisma, a kolor za kolorem tekstu.

## Decyzje

1. **Funkcja, nie import.** `htmlpdf.Options.Math` typu `MathFunc func(Math) ([]byte, error)`; `Math` niesie
   `MathML` (element `<math>` w XML) i `Display` (`display="block"`), wynik to jeden element `<svg>`. Układ jak
   `Config.Math` w `gomdgo` (jego ADR 0019). Pakiet `htmlpdf` nie importuje `gomathgo` i nie zna MathML poza
   regułami arkusza UA (pkt 4).
2. **Polecenie `gopdfgo` ma adapter wkompilowany domyślnie** (`cmd/gopdfgo/math.go`), a znacznik kompilacji
   `nomath` go usuwa (`math_off.go`), jak w ADR 0019 `gomdgo`, pkt 7. Czcionkę STIX Two Math adapter parsuje przy
   pierwszym wzorze (`sync.OnceValues`), więc dokument bez wzorów nic nie płaci. Moduł dostaje zależność
   `github.com/polestorm/gomathgo` (Apache 2.0, bez własnych zależności). Do wydania `gomathgo` v0.2.0 jest to
   pseudowersja z commita `c2534e3`, potem tag. Program, który używa samego `htmlpdf`, nie kompiluje
   `gomathgo`, ale `go.mod` modułu go wymienia.
3. **Przekazanie elementu.** Funkcja dostaje poddrzewo `<math>` po parsowaniu HTML5, zapisane przez
   `html.Render` (`golang.org/x/net/html`):
   - encje i odwołania znakowe są już rozwinięte do znaków (`&InvisibleTimes;` → U+2062, `&nbsp;` → U+00A0);
   - w tekście i atrybutach są ucieczki `&amp; &lt; &gt; &#34; &#39;`;
   - elementy puste mają postać `<mspace …></mspace>`;
   - przedrostek przestrzeni nazw w XHTML (`<m:math>`) usuwa już `htmlinput` (`stripNamespacePrefixes`).

   `<m:math>` w zwykłym HTML nie jest MathML ani w HTML5, ani w Chrome, więc zostaje zwykłym elementem.
   Wzory zagnieżdżone (`annotation-xml`) idą razem z zewnętrznym. Treść się nie zmienia, co sprawdza
   `TestMathFunctionInput`, a czytnik `gomathgo` przyjmuje taki zapis (strona testowa bez ostrzeżeń).
4. **Kontekst.**
   - Element `<math>` zostaje w drzewie, a jego dzieci zastępuje zwrócony `<svg>`. Dzięki temu działają reguły
     autora dla `math`, kolor (`currentColor`), rozmiar pisma miejsca (SVG ma wymiary w em, `font-size` elementu
     jest dziedziczony) i znacznik `Formula`.
   - Element dostaje `line-height: 0` (doklejone na początku jego `style`). Wzór jest wtedy w wierszu atomowy, jak
     w MathML Core: wiersz rośnie tylko o to, co SVG wystaje poza odstęp akapitu, a wzór wystawiony ma
     wysokość samego wzoru.
   - Arkusz UA dostał reguły MathML Core (dodatek A) dla `math`: `direction`, `text-indent: 0`,
     `letter-spacing`, `word-spacing`, `font-style`, `font-weight`, `text-transform`. Dla
     `math[display="block" i]` dodatkowo `display: block; text-align: center`, czyli wyśrodkowanie z § 3.1.1.
     Reguły działają też bez funkcji: wzór wystawiony bez SVG stoi teraz w osobnym wierszu.
   - Łamanie: wzór jest pudełkiem atomowym, a wiersz łamie się wokół niego według UAX #14. Przed przecinkiem
     za wzorem nie łamiemy (LB13). Chrome łamie tam (pomiar niżej), co uznajemy za odchylenie Chrome.
5. **Błąd wzoru: ostrzeżenie i tekst wzoru, bez przerywania.** Gdy funkcja zwraca błąd albo coś innego niż
   jeden `<svg>`, wzór zostaje jak bez funkcji, czyli tekstem swoich elementów. `Result.Warnings` dostaje
   `MathML formula N ("x + y") shown as text: <powód>`. Uzasadnienie:
   - gopdfgo przyjmuje dowolny HTML i każdą inną niezgodność (CSS, zasób, czcionka) zgłasza ostrzeżeniem;
   - cudzy MathML `gomathgo` przyjmuje tylko częściowo (Temml 88%, treeblood 73%), więc przerwanie odrzucałoby
     całe dokumenty;
   - puste miejsce gubiłoby treść bez śladu.

   Wywołujący, który chce przerwać, zbiera błędy we własnej funkcji i sprawdza je po `Render`. Tym różnimy się
   od `gomdgo` (ADR 0019 pkt 6, tam błąd przerywa), który dostaje tekst od autora, a nie dowolny HTML.
6. **PDF z tagami.** `Formula` dostaje `/Alt` (ISO 14289-1 § 7.7) z `aria-label`, z atrybutu `alttext` (MathML 3
   § 2.2.1) albo z tekstu wzoru bez `<annotation>` i `<annotation-xml>` (`document.FormulaText`). Przed podmianą
   `htmlpdf` wpisuje tekst wzoru do `alttext`, jeśli autor go nie podał. Rysunek SVG wzoru należy do `Formula`:
   nie jest osobnym `Figure` i nie daje ostrzeżenia o obrazie bez tekstu alternatywnego. Poprawka obejmuje też
   wzory bez funkcji, które dotąd były `Formula` bez `/Alt`, czyli wadą PDF/UA.

## Pomiar (2026-12-01)

Strona `testdata/math/formulas.html`: wzory w wierszu przy 9, 12 i 20 pt, w kolorze (akapit niebieski,
zagnieżdżony zielony `span`, `mathcolor` we wzorze), trzy wzory wystawione (całka, suma z granicami, macierz
odwrotna w niebieskim bloku), łamanie w wąskiej kolumnie i akapit z `line-height: 1`. Wzory są MathML
z `formula.MathML` (`gomathgo`), czcionka STIX Two Math wczytana przez `@font-face` w obu przeglądarkach
wyniku (kopia w `testdata/math`), tekst w Noto Sans.

Polecenia (z katalogu repozytorium; stan roboczy na `2fd7108`, Go 1.26.6, Apple M4, macOS 27):

- gopdfgo: `go build -o gopdfgo ./cmd/gopdfgo && ./gopdfgo -in testdata/math/formulas.html -out g.pdf
  -fonts testdata/fonts -root testdata`;
- Chrome 158.0.8127.88: `sh tools/bench/chromium.sh <katalog> testdata/math/formulas.html`;
- folio `29bca95`: `tools/bench/folio-harness` z `-in testdata/math/formulas.html -root testdata/math
  -fonts testdata/fonts`;
- porównanie: `pdftoppm -r 110`, oglądane obok siebie.

| | gopdfgo z `gomathgo` | Chrome 158 | folio |
|---|---|---|---|
| wzór w wierszu na linii bazowej, 9/12/20 pt | tak | tak | tekst elementów w wierszu (`x2+y2=r2`) |
| kolor akapitu, zagnieżdżony, `mathcolor` | tak, tak, tak | tak, tak, tak | kolor akapitu, bez `mathcolor` |
| wzór wystawiony w osobnym wierszu, wyśrodkowany | tak | tak | nie; suma i macierz jako kolumna pojedynczych znaków |
| odstęp wierszy przy `line-height: 1` | jak Chrome (±1 px przy 110 dpi) | wzorzec | — |
| łamanie przed przecinkiem za wzorem | nie (UAX #14 LB13) | tak | — |

Położenie wzorów i wierszy zgadza się z Chrome z dokładnością do piksela przy 110 dpi. Zostały różnice
szerokości zwykłego tekstu, takie same jak w całym korpusie. Jedyna różnica we wzorze: Chrome zostawia
odstęp za `∛x` (przy 20 pt około 0,3 em przed kropką), gomathgo nie. To sprawa składu `mroot` w `gomathgo`
względem Chrome, do zgłoszenia niżej.

Rozmiar polecenia (`go build -trimpath -ldflags="-s -w"`, darwin/arm64): 16,41 MB z adapterem, 15,09 MB
z `-tags nomath`, czyli +1,32 MB (czcionka 0,84 MB i kod składu). Czas całego procesu na stronie testowej:
20 ms w obu wariantach. Liczby w README mierzy `tools/bench/sizes.sh` (`go build` bez `-trimpath`):
22,03 MB (dotąd 20,5 MB), bez tablicy symboli 16,44 MB (dotąd 15,1 MB), commit `d608bb6`
(`docs/benchmarks/2026-12-01-sizes.json`). Porównanie z Chrome i folio powtarza `tools/bench/math.sh`, a surowy
wynik jest w `docs/benchmarks/2026-12-01-math.json`.

Testy: `tests/math25_test.go`.
- `TestMathReplacedLikeInlineSVG`: wzór ze stałym SVG ma te same piksele co to samo SVG wstawione w HTML
  (w wierszu, przy `line-height: 1`, w kolorze i rozmiarze 24 px; wystawiony jako wyśrodkowany blok, także
  pod `text-indent`).
- `TestMathFunctionInput`: zapis przekazywany funkcji.
- `TestMathFallback`: błąd i wynik inny niż jeden `<svg>` dają ostrzeżenie i ten sam tekst co bez funkcji.
- `TestMathTagged`: `Formula` z `/Alt` z SVG i bez niego.
- `TestMathPageWithGomathgo`: strona testowa bez ostrzeżeń; z PDF/UA-1 i PDF/A-2a przechodzi veraPDF.

W korpusie poza `testdata/math` nie ma żadnego `<math>`, więc reguły UA nie zmieniają dotychczasowych wyników.

## Do zgłoszenia `gomathgo` (bez zmian w tamtym repozytorium)

- **Cudzy MathML w naszych dokumentach:** korpus gopdfgo (`testdata/documents`, `testdata/comparison`, WPT)
  nie ma ani jednego `<math>`. Pomiaru `menclose` i długości w px/pt z naszych dokumentów więc nie ma; dowodem
  byłyby dopiero dokumenty odbiorców.
- **`annotation-xml` z treścią HTML** (`encoding="text/html"` albo `application/xhtml+xml`, np. `<b>x</b>`)
  daje `misplaced-text`, choć adnotacji silnik nie rysuje. Propozycja: pomijać treść adnotacji w całości.
  Sprawdzone 2026-12-01 na `c2534e3`.
- `xlink:href` na `<mi>` (odnośnik z MathML 3) daje `unsupported-attribute`. Rzadkie, do wiadomości.
- **`mroot` względem Chrome:** Chrome zostawia za `∛x` odstęp, którego `gomathgo` nie ma (pomiar wyżej). Do
  sprawdzenia, która szerokość wynika z MathML Core.
- **Pola `Image`:** gopdfgo potrzebuje tylko `SVG`, bo rozmiar i przesunięcie linii bazowej są w jego
  atrybutach. `Width`, `Height`, `Depth` i `Display` wystarczają. Tekst alternatywny gopdfgo bierze z MathML.

## Skutki

- + wzory z HTML w PDF bez przeglądarki, z tym samym wyglądem co w Chrome;
- + PDF/UA z wzorami ma `Formula` z `/Alt`;
- + błąd wzoru nie przerywa druku;
- + nowe API: `Options.Math`, `Math`, `MathFunc` (następna wersja z nowym API);
- − polecenie większe o 1,3 MB;
- − moduł zależy od niewydanego `gomathgo` (pseudowersja), do czasu jego v0.2.0 nie wydajemy wersji gopdfgo
  z tą zależnością;
- − wzór w PDF to ścieżki, więc tekstu wzoru nie da się zaznaczyć ani wyszukać; w PDF z tagami czytnik dostaje
  `/Alt`.

## Dalej

- Po wydaniu `gomathgo` v0.2.0: tag w `go.mod` zamiast pseudowersji.
  Zrobione 2026-12-17: `go.mod` przypina podpisany tag v0.1.0, który ma ten sam kod biblioteki co `b46580b`
  (pytanie 31 w `open-questions.md`).
- Gdy odbiorca (`gopressgo`) przyniesie dokumenty z cudzym MathML: zliczyć odrzucane konstrukcje i przekazać
  `gomathgo`.
