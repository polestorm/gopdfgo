# 0059 Wzór do kopiowania i wyszukiwania (`/ActualText`) i MathML wzoru jako plik powiązany (`/AF`)

Status: przyjęta · 2026-12-01; wdrożona 2026-12-01

## Kontekst

Od ADR 0057 wzór MathML jest składany przez funkcję z `Options.Math` w SVG, a `gomathgo` zapisuje znaki wzoru
jako kontury. W PDF wzór jest więc ostry i wygląda jak w Chrome, ale nie da się go zaznaczyć, skopiować ani
wyszukać; czytnik ekranu ma tylko `/Alt` znacznika `Formula` (PDF z tagami).

Przegląd z 2026-12-01 (z wiedzy ogólnej, bez pomiarów): TeX, Word i Chrome piszą znaki wzoru jako tekst
z osadzoną czcionką matematyczną, więc wzór da się zaznaczyć, ale kopia jest rozsypana (ułamek jako „a b”).
MathJax w trybie SVG rysuje kontury jak my. Projekt tagowania LaTeX-a i Well-Tagged PDF / PDF/UA-2 łączą trzy
warstwy: wygląd (znaki z czcionką), tekst do kopiowania (`/ActualText`) i znaczenie (MathML osadzony jako plik
powiązany ze znacznikiem `Formula`, `/AF`).

Właściciel wybrał 2026-12-01 cztery możliwości:

1. `/ActualText` na wzorze — wdrożyć;
2. MathML wzoru jako plik powiązany — wdrożyć;
3. znaki wzoru jako tekst z osadzoną czcionką (wymaga nowego API w `gomathgo`) — kiedyś, pytanie 30
   w `open-questions.md`;
4. proste wzory bez składu, jako zwykły tekst — odrzucone: wygląd niespójny ze wzorami składanymi (inna
   czcionka, odstępy, kursywa zmiennych), a granica „prostego” wzoru byłaby umowna.

## Decyzja

### 1. `/ActualText`: zapis liniowy wzoru

- Rysunek złożonego wzoru leży w treści oznaczonej `/Span <</ActualText (…)>> BDC … EMC` (ISO 32000-1
  § 14.9.4), także w PDF bez tagów. W PDF z tagami ciąg leży wewnątrz treści znacznika `Formula`, tym samym
  mechanizmem co `DrawCopyWithOpacity` (`internal/goweasyprint/pdf/page.go`, `holdMarked`).
- Tekst to **zapis liniowy wzoru** składany przez `gopdfgo` z drzewa MathML, w podzbiorze UnicodeMath
  (Unicode Technical Note #28, specyfikacja publiczna; kodu innych konwerterów nie czytamy): `x^2`, `x_i`,
  `(a+b)/(c+d)`, `√(x)`, `∑_(i=1)^n`, nawiasy tylko wokół argumentu dłuższego niż jeden element, wiersze
  tabeli rozdzielone `@`, komórki `&`. Znaki zostają takie jak w MathML (Unicode). Word wkleja taki zapis do
  edytora równań jako wzór, a dla człowieka jest czytelny.
- `<annotation>` i `<annotation-xml>` nie trafiają do zapisu (jak w `FormulaText`). Zapis z adnotacji TeX
  zamiast UnicodeMath nie jest częścią tej decyzji.
- Wzór, którego funkcja nie złożyła (ostrzeżenie z ADR 0057 pkt 5), zostaje tekstem i `/ActualText` nie
  dostaje.
- Zapis liniowy jest funkcją wewnętrzną z testem tabelarycznym (każdy element MathML Core z listy w ADR
  0057) i z fuzzerem (dowolny MathML: bez paniki, wynik deterministyczny, czas liniowy).

### 2. MathML wzoru jako plik powiązany ze znacznikiem `Formula`

- W PDF z tagami element `Formula` dostaje `/AF` z jednym plikiem osadzonym: wzór w postaci, w jakiej
  przyszedł w HTML (`<math>` z przestrzenią nazw MathML, bez zmian `htmlpdf` takich jak dopisany `alttext`),
  `/Subtype /application#2Fmathml+xml`, `/AFRelationship /Supplement`, nazwa `formula-N.mml` (N to numer
  wzoru w dokumencie). Dokładne wartości (relacja, typ, nazwa) sprawdzamy z Well-Tagged PDF i ISO 32000-2
  § 14.13 przed wdrożeniem; zmiana względem tego punktu trafia tutaj jako uzupełnienie.
- Pliki wzorów nie trafiają do drzewa `/EmbeddedFiles` katalogu, więc nie zaśmiecają panelu załączników.
  Identyczne wzory dzielą jeden strumień.
- Bez tagów nie ma znacznika, do którego plik mógłby należeć, więc PDF bez tagów pliku nie dostaje.
- PDF/A-2 dopuszcza tylko osadzone pliki PDF/A (ISO 19005-2 § 6.8), więc w PDF/A-2 pliku nie ma, bez błędu
  i bez ostrzeżenia. PDF/A-3 i PDF/UA-1 sprawdzamy veraPDF; gdyby `/AF` na elemencie struktury nie
  przechodził walidacji, w danej normie pliku nie ma, a ten ADR dostaje uzupełnienie.
- Nowej opcji nie dodajemy: plik powstaje zawsze, gdy powyższe warunki pozwalają. Opcja wyłączająca
  przyjdzie, jeśli pomiar rozmiaru pokaże, że jest potrzebna.

### Kolejność i sprawdzenie

1. Punkt 1, potem punkt 2 (szacunek: 4–6 h i 3–4 h).
2. Testy w `tests/`: `pdftotext` zwraca zapis liniowy w miejscu wzoru; wzór z błędem bez `/ActualText`;
   bajty powtarzalne; `/AF` przy `Formula` w PDF z tagami, brak w PDF bez tagów i w PDF/A-2b.
3. veraPDF: PDF/UA-1, PDF/A-3a i PDF/A-2a na `testdata/math/formulas.html`.
4. Kopiowanie i wyszukiwanie sprawdzone ręcznie w Acrobat Reader, Podglądzie macOS i Chrome (pdf.js
   w Firefoksie, jeśli dostępny); wynik z datą w tym ADR, bo obsługa `/ActualText` w przeglądarkach PDF jest
   nierówna.
5. Rozmiar PDF przed i po na `testdata/math/formulas.html`, z datą i commitem; wiersz „MathML formulas”
   w `docs/comparison.md` i wpis w `docs/test-log.md` po wdrożeniu.

## Konsekwencje

- Wzór da się skopiować i wyszukać bez zmiany wyglądu i bez zmiany w `gomathgo`. Kopia jest zapisem
  liniowym, nie konturami ani rozsypanymi znakami.
- Programy czytające PDF z tagami dostają pełną budowę wzoru (MathML), czego nie daje sam `/Alt`.
- Zaznaczanie wzoru w przeglądarce PDF zależy od obsługi `/ActualText` przez przeglądarkę; pełne zaznaczanie
  znak po znaku daje dopiero punkt 3 (pytanie 30).
- `gopdfgo` dostaje własny zapis liniowy MathML (kod nowy, pisany ze specyfikacji; wpis w `docs/provenance.md`
  ze źródłami: MathML Core, UTN #28).

## Wdrożenie punktu 1 (2026-12-01)

Zapis liniowy: `htmlpdf/mathlinear.go` (`mathLinear`), test tabelaryczny `TestMathLinear` (29 przypadków),
`TestMathLinearDeep` i fuzzer `FuzzMathLinear` (lokalnie 60 s, 2 procesy: 1 408 817 wykonań, bez błędów;
głębokość ogranicza parser HTML do 512 otwartych elementów). Spacja stoi tylko między nazwą z kilku znaków
a literą albo cyfrą (`sin x`) i po argumencie bez nawiasów (`e^2 x`), bo w UnicodeMath argument indeksu
trwa, dopóki stoją po nim litery; zmienne jednoliterowe stoją obok siebie (`mc^2`, `ad−bc`).

Odstępstwa od planu, wymuszone przez czytniki (sprawdzone 2026-12-01: poppler 26.10 `pdftotext`, Apple
PDFKit z macOS 27, czyli silnik Podglądu, przez `PDFDocument.string`, `findString` i
`PDFPage.selection(from:to:)`, które odpowiada zaznaczeniu myszą):

1. **Niewidoczna warstwa tekstu.** Sam `/ActualText` nad konturami nie wystarcza: poppler przypisuje go
   tylko znakom tekstu, a ciąg wzoru nie ma żadnego; PDFKit przyjmuje tylko `/ActualText` jednoznakowy
   i z wieloma znakami zwraca znaki, które stoją pod spodem. Dlatego pod rysunkiem wzoru stoją niewidoczne
   znaki (tryb 3, ISO 32000-1 § 9.3.6), po jednym na znak zapisu liniowego, równo na szerokości wzoru, na
   linii bazowej wiersza i w rozmiarze jego pisma. Ich czcionka to Type 3 z pustą procedurą znaku i
   z `ToUnicode` dającym znaki zapisu (`goweasyprint/pdf/actualtext.go`); kody przydzielane w kolejności
   rysowania, po 254 na czcionkę, bez kodu 32. Tak robią pliki z OCR; warstwa działa też w czytnikach
   pomijających `/ActualText` (pdf.js), a `/ActualText` zostaje dla czytników, które go czytają.
2. **`overflow` zewnętrznego `<svg>`.** Arkusz UA daje `<svg>` w HTML `overflow: hidden`, a silnik nie czyta
   atrybutu prezentacji `overflow="visible"`, który pisze `gomathgo`. Wzór był więc pudełkiem przycinającym,
   czyli kontekstem nakładania malowanym po całym tekście strony, i PDFKit odrywał tekst wzoru od wiersza
   (osobny wiersz w zaznaczeniu). `htmlpdf` przenosi teraz atrybut `overflow` wyniku funkcji do jego stylu
   (`presentationOverflow`). Skutek uboczny zgodny z zamiarem `gomathgo` i z Chrome: części znaków
   wystające poza pudełko wzoru nie są już obcinane (na `testdata/math/formulas.html` przy 150 dpi różni
   się 6 pikseli na krawędziach znaków).

Wynik na `testdata/math/formulas.html` (19 wzorów):

- `pdftotext` i PDFKit zwracają tekst strony z wzorami w miejscu, np. „the circle x^2+y^2=r^2, the index
  α_i and the fraction (a+b)/c stand on the baseline”; zaznaczenie wiersza w PDFKit obejmuje wzór;
  wyszukiwanie znajduje `x+y`;
- veraPDF: PDF/UA-1, PDF/A-2a i PDF/A-3a bez błędów;
- rozmiar (polecenie `gopdfgo -fonts testdata/fonts`, ta sama strona): bez tagów 19 447 B → 22 350 B
  (+15%), z tagami 20 008 B → 21 065 B (+5%);
- dokumenty bez złożonych wzorów nie przechodzą przez nowy kod.

Chrome (przeglądarka PDF na PDFium), sprawdzone ręcznie przez właściciela 2026-12-01 na pliku z `604be2b`:
kopia pojedynczych wzorów daje zapis liniowy (`∫_0^∞e^(−x^2) dx=√π/2`, `∑_(k=1)^n k=(n(n+1))/2`,
`(■(a&b@c&d))^(−1)=1/(ad−bc)(■(d&−b@−c&a))`), a kopia całej strony daje tekst w kolejności czytania, ze
wzorami w wierszach i bez rozdzielania wierszy (tak samo jak `pdftotext`).

Firefox (pdf.js), sprawdzone ręcznie przez właściciela 2026-12-01 na tym samym pliku: kopia całej strony
identyczna jak w Chrome. W kopii pojedynczego wzoru `∑_(k=1)^n k=(n(n+1))/2` zabrakło pierwszego znaku
(`_(k=1)^n k=…`). Całość strony ma `∑`, więc warstwa tekstu jest poprawna; przyczyną jest zaznaczanie
myszą: niewidoczne znaki dzielą szerokość wzoru po równo (tu 22 części), a duży znak sumy zajmuje na
rysunku znacznie więcej niż 1/22 szerokości, więc zaznaczenie zaczęte na nim łatwo omija pierwszą część.
Znaki rozłożone według położenia na rysunku wymagałyby pozycji z `gomathgo` (pytanie 30); do tego czasu
całość wzoru najpewniej kopiuje się zaznaczeniem zaczętym przed nim.

Szybki podgląd macOS (spacja w Finderze, PDFKit), sprawdzony ręcznie przez właściciela 2026-12-01 na tym
samym pliku: kopie trzech wzorów wystawionych (z `∑`) i kopia całej strony identyczne jak w Chrome.

Niesprawdzone: Acrobat Reader (właściciel go nie używa).

## Wdrożenie punktu 2 (2026-12-01)

Wartości sprawdzone z PDF Association, „Best Practice Guide: Math in PDF” (pdfa.org): plik MathML
powiązany z `Formula` ma `/AFRelationship /Supplement` i typ `application/mathml+xml`; PDF/UA-2 wymaga
powiązania treści matematycznej z MathML (plikiem powiązanym albo elementami struktury w przestrzeni nazw
MathML). Nazwa pliku nie jest tam ustalona; zostaje `formula-N.mml`.

- `htmlpdf` zapisuje przy elemencie `<math>` (atrybuty w przestrzeni nazw `gopdfgo`) ten sam MathML, który
  dostaje funkcja `Options.Math`, z dopisaną przestrzenią nazw MathML, gdy autor jej nie podał (w HTML
  `<math>` ma ją bez atrybutu `xmlns`), i nazwę pliku. Dotyczy to też wzoru, którego funkcja nie złożyła:
  zostaje tekstem, ale `Formula` nadal opisuje wzór. Bez `Options.Math` wzory nie przechodzą przez
  `htmlpdf`, więc pliku nie dostają.
- `tags.go` daje węzłowi `Formula` plik powiązany, a warstwa PDF zapisuje `/AF` przy elemencie struktury
  (nowe pole `model.StructureElement.AF`). Ta sama treść, typ i relacja to jeden obiekt pliku z nazwą
  pierwszego wystąpienia. Pliki nie trafiają do drzewa `/EmbeddedFiles`.
- PDF/A-2 (2a, 2b): bez plików, bez ostrzeżenia. PDF bez tagów: bez plików.

Wynik na `testdata/math/formulas.html` (19 wzorów, 11 różnych treści):

- veraPDF: PDF/UA-1 i PDF/A-3a z plikami powiązanymi, PDF/UA-1 i PDF/A-2a bez nich, bez błędów;
- 11 osadzonych plików to poprawny XML (parser `xml.dom.minidom`);
- rozmiar (polecenie `gopdfgo -fonts testdata/fonts`) wobec `21c671a`: z tagami 21 065 B → 25 352 B
  (+20%, ok. 390 B na różny wzór), PDF/A-3a z PDF/UA-1 25 576 B → 29 853 B, bez tagów bez zmian. Opcja
  wyłączająca nie jest dodana; wróci, jeśli rozmiar okaże się problemem w dokumentach z setkami wzorów.

## Poprawka: odstęp w zapisie liniowym (2026-12-01)

Próba całego łańcucha DOCX → `godocxgo` → `gomdgo` → `gomathgo` → `gopdfgo` na 7 plikach z korpusu `godocxgo`
(208 wzorów) pokazała, że odstęp `\ ` z LaTeX-a, czyli `<mtext>` z samą spacją niełamliwą, dawał w tekście do
kopiowania `" "` (np. `…," "" "−∞<x<∞`). Teraz `<mtext>` z samych odstępów (także niełamliwych) pisze spację
jak `<mspace>`, kilka odstępów z rzędu daje jedną spację, a odstęp na brzegu wzoru znika (`…, −∞<x<∞`). Trzy
nowe przypadki w `TestMathLinear`.
