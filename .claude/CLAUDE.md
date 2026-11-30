# gopdfgo — instrukcje dla Claude Code

Projekt: silnik ogólnego użytku HTML + CSS + SVG → PDF w czystym Go, bez JavaScriptu, z obsługą CSS Paged Media.
Cele (`docs/vision.md`): zastąpić Chromium czymś co najmniej 10 razy mniejszym, mieć pełną kontrolę nad kodem,
renderować deterministycznie, pokrywać typowe dokumenty w wybranych ramach bez konkurowania z przeglądarką.
Przy sporze wygrywają rozmiar, przewidywalność, szybkość i czystość kodu, kosztem przypadków brzegowych.
Projekt jest agnostyczny wobec odbiorców; QMS i xml.pro to przyszli użytkownicy, nie źródło wymagań.

Zacznij od `README.md` (indeks), potem `docs/landscape.md` (co już istnieje, z pomiarami) i `docs/adr/open-questions.md`
(decyzje do podjęcia). Etapy 0 (rozpoznanie) i 1 (korpus testowy, `testdata/README.md`) są zamknięte; etap 2 to próba forka i benchmark
(`docs/benchmark.md`, `docs/roadmap.md`). Decyzja o strategii zapadła: ADR 0002, fork webrender w `internal/`,
stan przejętego kodu i testów w `docs/provenance.md`.

Zasady:
- **reguły wspólne rodziny go*go** są w globalnym `~/.claude/CLAUDE.md` (sekcja „Układ repozytoriów go*go”
  oraz sekcje o atrybucji commitów, tagach, języku kodu, porównaniach i fuzzingu) i nie są tu powtarzane; ten
  plik podaje tylko to, co własne dla projektu, oraz odstępstwa, które mają pierwszeństwo;
- wzorcem są normy (W3C, ISO), nie biblioteki: gdy przejęty kod albo jego testy różnią się od specyfikacji,
  poprawiamy według specyfikacji i odnotowujemy to w `docs/provenance.md`;
- **odstępstwo od układu rodziny**: w katalogu głównym jest też `go.sum` (moduł ma zależności, ADR 0052); API to
  pakiet `htmlpdf`, funkcje opcjonalne w osobnych pakietach (ADR 0049);
- kod to moduł `github.com/polestorm/gopdfgo` (jak moduły w `../controls/*`); układ pochodzi z forka webrender
  w `internal/` (ADR 0002), każda zmiana w przejętym kodzie trafia do `docs/provenance.md`;
- liczby (gwiazdki, linie kodu, rozmiary binarek) są datowane i podpisane sposobem pomiaru; szacunki oznaczone jako szacunki;
- kod przejęty do `internal/` jest nasz: wolno go budować, testować i uruchamiać. Innych pobranych repozytoriów
  (folio, go-webengine, cokolwiek nowego) nie uruchamiaj bez zgody użytkownika; ich klony i programy pomiarowe
  trzymamy poza gitem w `bench/`;
- renderowanie w testach i pomiarach czyta zasoby wyłącznie spod `testdata/`, fonty wyłącznie z `testdata/fonts`
  (z podkatalogami; fonty dla rodzin generycznych wskazuje `testdata/fonts/families.json`, ADR 0005);
- zależności tylko na licencjach MIT, BSD, Apache-2.0, OFL (fonty); LGPL/GPL wykluczone, bo binarka jest statyczna;
  zasoby wyłącznie testowe (nie trafiają do binarki) mogą być też w domenie publicznej lub na CC0 (font Ahem);
- porównania z innymi programami (ADR 0055): narzędzia w `tools/bench` i `tools/verify`, metoda
  w `docs/benchmarks.md`, surowy wynik przebiegu w `docs/benchmarks/`; dokumenty prywatne (`compare.py -extra`)
  nie wchodzą do porównania;
- reftesty porównujemy według ADR 0003: zgodność ścisła albo z dokładnością do krawędzi (`pass-edge`), a każda
  podawana liczba zaliczeń rozróżnia obie miary;
- komunikaty programów (`gopdfgo -h`, `gopdfgo-sign`) i ostrzeżenia w `Result.Warnings` po angielsku; publiczne
  API to `htmlpdf/`, `sign/`, `sign/keyfile/`;
- po angielsku są też `docs/overview.md`, `docs/usage.md` i `docs/comparison.md`; historia commitów sprzed
  2026-11-20 zostaje po polsku do decyzji o upublicznieniu repozytorium;
- commit i push po każdej zakończonej rundzie pracy, bez pytania (decyzja użytkownika z 2026-11-13); przed commitem
  muszą przechodzić testy własne (`go test ./tests/`, katalog `tests/`), a wynik testów przejętego kodu nie może się pogorszyć.
