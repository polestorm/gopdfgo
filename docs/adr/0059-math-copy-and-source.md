# 0059 Wzór do kopiowania i wyszukiwania (`/ActualText`) i MathML wzoru jako plik powiązany (`/AF`)

Status: przyjęta, wdrożenie zaplanowane · 2026-12-01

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
