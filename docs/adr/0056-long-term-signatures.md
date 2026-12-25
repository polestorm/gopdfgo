# ADR 0056: Podpis długoterminowy: PAdES B-LTA z odnowieniem archiwalnym i podpis certyfikujący `/DocMDP`

Status: przyjęta 2026-11-30 (decyzja użytkownika: zacząć od rundy A); runda A i runda B zrobione 2026-11-30. Kontynuacja ADR 0050 i 0051, punkty
„Dalej” z ADR 0050: B-LTA, `/DocMDP`, poszanowanie istniejącego `/DocMDP`, przedłużanie istniejących podpisów.

## Kontekst

Pakiet `sign` (ok. 3,0 tys. linii bez testów, 2026-11-30, `wc -l`) robi PAdES B-B, B-T i B-LT: podpis CMS
w aktualizacji przyrostowej, znacznik czasu podpisu (RFC 3161) i słownik DSS z OCSP i CRL w drugiej aktualizacji.
Walidator EU DSS 6.5.1 rozpoznał wszystkie trzy poziomy (ADR 0050, 2026-11-23). Brakuje dwóch rzeczy:

1. **B-LTA** (ETSI EN 319 142-1 § 6.3, poziom B-LTA): po B-LT dokument dostaje znacznik czasu dokumentu, czyli
   słownik `/Type /DocTimeStamp` z `/SubFilter /ETSI.RFC3161` (ISO 32000-2 § 12.8.5). Ten znacznik obejmuje
   cały plik razem z DSS. Gdy zbliża się wygaśnięcie certyfikatu TSA albo słabnie algorytm, dopisuje się DSS
   z danymi o ważności ostatniego znacznika i kolejny znacznik dokumentu. To odnowienie archiwalne.
2. **Podpis certyfikujący** (ISO 32000-1 § 12.8.2.2, ISO 32000-2 § 12.8.2.2): pierwszy podpis dokumentu
   z `/Reference` (`/TransformMethod /DocMDP`, `/P` 1–3) i wpisem w `/Perms` katalogu. Ustala, jakie zmiany
   wolno potem wprowadzić: 1 – żadnych; 2 – wypełnianie formularzy i podpisy; 3 – to samo i adnotacje.
   Zastosowanie: kopie kontrolowane, których treści nikt nie zmieni bez unieważnienia podpisu. Dziś
   `SignPDF` nie zna `/DocMDP` w ogóle. Podpisanie pliku certyfikowanego z P=1 da plik z podpisem
   certyfikującym unieważnionym w oczach czytników, a `sign` nie zgłosi żadnego błędu.

Weryfikacji cudzych podpisów nie dodajemy (decyzja użytkownika z 2026-11-30). Gdy powstanie, będzie osobnym
modułem. Wtedy kod CMS, klient TSA i zbieranie danych o odwołaniu przejdą do wspólnego pakietu rodziny,
z którego skorzysta też goxadesgo przy XAdES-T: XAdES-T potrzebuje klienta RFC 3161 i OCSP/CRL, nie
potrzebuje natomiast zapisu CMS SignedData.

## Decyzja

### Runda A: `/DocMDP`

1. `Options.Certify` (0 = zwykły podpis; `sign.NoChanges`, `sign.FormFilling`, `sign.Annotations` = P 1, 2, 3).
   Słownik podpisu dostaje `/Reference [<< /Type /SigRef /TransformMethod /DocMDP /TransformParams
   << /Type /TransformParams /P n /V /1.2 >> >>]`, bez `/DigestMethod`, `/DigestValue` i `/DigestLocation`.
   Te pola są opcjonalne, a ETSI EN 319 142-1 ich nie wymaga. Poprawka 2026-11-30: wcześniejsza wersja tego
   punktu mówiła, że ETSI ich zabrania. W tekście V1.2.1 takiego zakazu nie ma; zakaz `/Reference` dotyczy tylko
   słownika znacznika czasu dokumentu (§ 5.4.3). Katalog dostaje `/Perms << /DocMDP ref >>`.
2. Podpis certyfikujący musi być pierwszym podpisem w pliku: plik z już istniejącym podpisem daje
   `ErrCertifyNotFirst`.
3. Poszanowanie istniejącego `/DocMDP` przy każdym podpisie. Przy P=1 nowy podpis daje `ErrCertified`. Przy
   P=2 i 3 wolno podpisać istniejące puste pole (`FieldName`). Nowe pole niewidoczne to nowa adnotacja
   widżetu, więc daje `ErrCertified` z podpowiedzią, żeby użyć pola z HTML (ADR 0051). `/FieldMDP` (`/Lock`)
   na razie tylko odczytujemy: podpis pola zablokowanego zmianą jest błędem.
4. Dopuszczalność DSS i znacznika dokumentu po certyfikacji z P=1 potwierdza tekst ETSI EN 319 142-1 V1.2.1
   (2024-01):
   - § 5.4.2.3: „DocMDP restrictions (see ISO 32000-1 [1], clause 12.8.2.2) shall not apply to incremental
     updates to a PDF document containing a DSS dictionary and associated VRI, Certs, CRLs and OCSPs”;
     uwaga do tego punktu mówi, że P=1 „does not allow any change but allows Document Time-stamps”;
   - § 5.4.3: „When evaluating the DocMDP restrictions […] the presence of a Document Time-stamp dictionary
     item shall be ignored”.

   B-LT i B-LTA działają więc przy każdym P.

### Runda B: znacznik czasu dokumentu i poziom B-LTA

5. `LevelBLTA`: `SignPDF` robi B-LT, potem trzecią aktualizację z nowym niewidocznym polem `SignatureN`
   i słownikiem `/Type /DocTimeStamp /Filter /Adobe.PPKLite /SubFilter /ETSI.RFC3161`. `/Contents` to token
   RFC 3161, a imprint to SHA-256 bajtów `/ByteRange`. Słownik nie ma `/M`, `/Name` ani certyfikatu
   podpisującego. Miejsce na token wyznacza ten sam `TimestampReserve`. `requestTimestamp` dostaje imprint
   zamiast wartości podpisu, więc klient TSA zostaje jeden.
6. Osobne wywołanie `sign.AddDocumentTimestamp(ctx, pdf, sign.ArchiveOptions)` z polami `TSA`, `Revocation`,
   `ValidationData` i `Time`. Najpierw dopisuje DSS z danymi o ważności wszystkiego, co w pliku jest i jeszcze
   ich nie ma: certyfikatów podpisów, tokenów znaczników podpisów i wcześniejszych znaczników dokumentu.
   Potem dopisuje nowy znacznik dokumentu. Jedno wywołanie służy do trzech rzeczy:
   - przejścia z B-LT na B-LTA;
   - odnowienia archiwalnego;
   - po dodaniu DSS bez znacznika (`sign.AddValidationData`) także do przedłużenia cudzego albo starszego
     podpisu B-T do B-LT.

   Odczyt certyfikatów i tokenów z istniejących `/Contents` to tylko parsowanie struktury CMS, żeby wiedzieć,
   o co pytać OCSP i CRL. Nie sprawdzamy przy tym podpisu ani łańcucha zaufania, więc to nie jest weryfikacja.
   Odpowiedzi OCSP i listy CRL są dalej dopasowywane do certyfikatu i wystawcy, jak w B-LT.
7. `sign.ArchiveDeadline(pdf) (time.Time, error)` podaje najwcześniejszy `NotAfter` w łańcuchu TSA
   ostatniego znacznika dokumentu albo znacznika podpisu, gdy znacznika dokumentu jeszcze nie ma. Moment
   odnowienia wybiera wywołujący, np. 90 dni przed tą datą. Biblioteka nie ma zegara ani harmonogramu.
   Algorytm skrótu ustalamy na stałe (SHA-256). Jego słabnięcie jest drugim powodem odnowienia, który
   zostaje decyzją wywołującego.
8. `gopdfgo-sign`: `-level B-LTA` oraz tryb `-timestamp-only`, który wywołuje `AddDocumentTimestamp` na już
   podpisanym pliku, i `-deadline`, który wypisuje datę z pkt 7.

### Sprawdzanie (obie rundy)

9. Testy w Go z testowym urzędem z `sign/pki_test.go` i testowym TSA. Sprawdzamy:
   - imprint tokenu wobec `/ByteRange`;
   - DSS przed każdym znacznikiem;
   - nienaruszone bajty wcześniejszych aktualizacji;
   - `/Perms` i `/Reference`;
   - wszystkie błędy z pkt 2–4.
10. Narzędzia zewnętrzne:
    - `pdfsig` i `openssl ts -verify` na tokenie znacznika dokumentu;
    - veraPDF dla PDF/A-2b i PDF/A-3b po B-LTA i po odnowieniu, test `TestVeraPDFAfterLongTerm` rozszerzony;
    - walidator EU DSS, w tej samej usłudze co 2026-11-23 i tylko na plikach testowych z testową treścią.

    Oczekiwane wyniki w EU DSS:
    - po rundzie B: format `PAdES-BASELINE-LTA`, a po odnowieniu dwa znaczniki archiwalne;
    - po rundzie A: rozpoznany podpis certyfikujący z poziomem P i brak zgłoszonych niedozwolonych zmian po
      DSS i znaczniku.

    Wynik INDETERMINATE z przyczyną NO_CERTIFICATE_CHAIN_FOUND jest oczekiwany, bo testowy urząd jest spoza
    list zaufania UE. Raporty trafiają do `bench/dss/`, poza git.

### Granice pod przyszły wspólny pakiet

11. Pliki `cms.go`, `tsa.go` i `revocation.go` nie dostają typów PDF. `collectValidation` przyjmie listę
    certyfikatów i tokenów zamiast `Options`. Wtedy późniejsze wydzielenie do wspólnego modułu rodziny
    (pkt „Kontekst”) to przeniesienie plików bez przepisywania. Samego wydzielania teraz nie robimy.

## Konsekwencje

- Szacunek (szacunek, nie pomiar): runda A ok. 250 linii i 300 linii testów, runda B ok. 700 linii
  i 500 linii testów. Pakiet `sign` urośnie do ok. 4 tys. linii bez testów. Rdzeń i binarka bez `sign` się
  nie zmieniają.
- Odczyt istniejących podpisów (pkt 6) to pierwszy kod `sign`, który parsuje CMS z pliku. Fuzzer
  (`FuzzReadSignatures`, ziarna z plików testowych) idzie do kolejki na Synology, według reguły globalnej.
- Aplikacja, która archiwizuje podpisane pliki, musi sama pilnować terminów z `ArchiveDeadline`. Bez tego B-LTA
  traci sens po wygaśnięciu certyfikatu TSA.

## Stan rundy A (2026-11-30): `/DocMDP`

Zrobione:
- `sign/mdp.go`:
  - `Permission` z wartościami `NotCertified`, `NoChanges`, `FormFilling`, `Annotations`;
  - odczyt `/Perms /DocMDP`, `/Reference` z `/DocMDP` w podpisanych polach (starszy zapis bez `/Perms`)
    i `/FieldMDP` z `/Action` `/All`, `/Include` i `/Exclude`;
  - nazwa w `/Fields` obejmuje pola potomne.
- `Options.Certify`.
- Błędy `ErrCertifyNotFirst`, `ErrCertified` i `ErrFieldLocked`.
- `walkFields`: wspólne przejście drzewa pól, z którego korzysta też `findField`.
- `gopdfgo-sign -certify 0|1|2|3`.

Puste pola z HTML nie są podpisami, więc nie blokują certyfikacji. `/Lock` niepodpisanego pola, czyli blokada
zakładana dopiero przy jego podpisaniu, nie jest jeszcze zapisywana do `/Reference` z `/FieldMDP`. gopdfgo
takich pól nie tworzy.

Sprawdzenie:
- testy `sign/mdp_test.go`:
  - P 1–3 na PDF zwykłym, PDF/A-2a + PDF/UA-1 i PDF/A-2b, z kontrolą `/Perms`, `/Reference` i `/TransformParams`;
  - P=1 z B-LT, gdzie DSS jest w osobnej aktualizacji, a kolejny podpis daje `ErrCertified`;
  - P=2 i P=3 w polach z HTML: drugie pole wolno podpisać, nowe pole niewidoczne daje `ErrCertified`;
  - certyfikacja po podpisie daje `ErrCertifyNotFirst`;
  - `/FieldMDP` dla `/All`, `/Include` i `/Exclude`, z nazwą w UTF-16 i w Latin-1.
- `pdfsig` (Poppler 26.10.0) i `openssl cms -verify`: każdy podpis ważny. `pdfsig` nie pokazuje poziomu
  certyfikacji.
- veraPDF 1.30.4: zgodne PDF/A-2b po certyfikacji z P=1 i P=3 oraz po P=1 z B-LT, a także PDF/A-2a i PDF/UA-1
  po P=2 i po dwóch podpisach przy P=2 i P=3.
- EU DSS: wyniki w sekcji niżej.

## Walidacja EU DSS, runda A (2026-11-30)

Za zgodą użytkownika z 2026-11-30 pięć plików testowych z treścią testową i kluczami testowego urzędu
z `sign/pki_test.go` wysłano do tej samej usługi co 2026-11-23: wersja demonstracyjna, REST
`validateSignature`, polityka „QES AES/QC AES TL based”. Raporty leżą poza gitem w `bench/dss/`.

| Plik | Format | `DocMDP` w raporcie | Ostrzeżenia poza łańcuchem testowym |
|---|---|---|---|
| PDF/A-2b, P=1 | PAdES-BASELINE-B | NO_CHANGE_PERMITTED | brak |
| PDF/A-2b, P=1 i B-LT | PAdES-BASELINE-LT | NO_CHANGE_PERMITTED | brak; DSS po certyfikacji nie jest zmianą zabronioną |
| zwykły PDF, P=2, drugi podpis w polu z HTML | PAdES-BASELINE-B ×2 | MINIMAL_CHANGES_PERMITTED | brak |
| PDF/A-2b, P=2, drugi podpis w polu z HTML | PAdES-BASELINE-B ×2 | MINIMAL_CHANGES_PERMITTED | brak |
| PDF/A-2a + PDF/UA-1, P=2, drugi podpis w polu z HTML | PAdES-BASELINE-B ×2 | MINIMAL_CHANGES_PERMITTED | `BBB_FC_ISVADMDPD` i `BBB_FC_DSCNUOM` |

Wynik każdego podpisu to INDETERMINATE / NO_CERTIFICATE_CHAIN_FOUND, tak samo jak 2026-11-23, bo urząd
testowy jest spoza list zaufania UE. Poza tym zostają tylko ostrzeżenia znane z B-LT 2026-11-23:
`BSV_IXCVRC` i `QUAL_IS_ADES`.

Wyjątek: PDF z tagami. Drugi podpis zmienia jedynie obiekt pola, czyli dopisuje `/V`. W gopdfgo pole
i widżet to jeden obiekt (ADR 0051), a element `Form` drzewa struktury wskazuje go przez `OBJR`. EU DSS
dochodzi do tego obiektu trzema ścieżkami. Dwie, przez `/Annots` strony i przez `/AcroForm /Fields`,
uznaje za wypełnienie pola. Trzecią, przez `/StructTreeRoot`, uznaje za zmianę nieokreśloną
(„undefined object modifications”), a stąd za zmianę zabronioną przez `/DocMDP`. Ten sam podpis w pliku bez
tagów nie dostaje ostrzeżenia. Według ISO 32000-1 § 12.8.2.2 (P=2) zmiana jest dozwolona, więc to ocena
heurystyki walidatora, a nie błąd w pliku.

Usunięte 2026-11-30 decyzją użytkownika, po próbie. Rdzeń zapisuje pole podpisu z HTML jako osobny obiekt
z widżetem w `/Kids`, a widżet dostaje `/Parent` (ADR 0051 pkt 11, `docs/provenance.md`). `OBJR` wskazuje
niezmieniony widżet, a podpis zmienia tylko pole.

Ponowna walidacja w EU DSS objęła pliki PDF/A-2a + PDF/UA-1 z certyfikacją P=2 i P=3 oraz drugim podpisem.
Ostrzeżeń `BBB_FC_ISVADMDPD` i `BBB_FC_DSCNUOM` już nie ma, a lista zmian „undefined” jest pusta. Zbiór
ostrzeżeń i ograniczeń NOT OK jest taki sam jak dla tego samego podpisu w pliku bez tagów, a wszystkie
wynikają z łańcucha testowego (`BBB_XCV_CCCBB`, `QUAL_CERT_TRUSTED_LIST_REACHED` i pochodne).

Pozostałe sprawdzenia:
- veraPDF: zgodne PDF/A-2b, PDF/A-2a i PDF/UA-1 po podpisaniu obu pól z HTML oraz PDF/A-2b, PDF/A-3b,
  Factur-X, PDF/A-2a i PDF/UA-1 po B-T i B-LT;
- 40 dokumentów korpusu bez pól podpisu ma bajty identyczne z binarką sprzed zmiany.

## Stan rundy B (2026-11-30): B-LTA i odnowienie archiwalne

Zrobione:
- `sign/archive.go`:
  - `AddDocumentTimestamp`, `AddValidationData`, `ArchiveDeadline` i `ArchiveOptions`;
  - błędy `ErrNoSignatures` i `ErrNoTimestamp`;
  - odczyt istniejących podpisów (`/ETSI.CAdES.detached`, `/adbe.pkcs7.detached`), ich znaczników
    (`signature-time-stamp-token`, także kilka wartości), znaczników dokumentu (`/ETSI.RFC3161`) i słownika
    DSS. Odczyt jest strukturalny: certyfikaty, podpisujący według SignerIdentifier, `genTime`. Podpisów
    nie sprawdzamy.
- `LevelBLTA` w `SignPDF`: B-LT, a potem `AddDocumentTimestamp`. DSS po B-LT ma już wszystko, więc trzecia
  aktualizacja to sam znacznik.
- `writeUpdate`: wspólny zapis aktualizacji z `/ByteRange` i skrótem dla podpisu i znacznika. `requestTimestamp`
  dostaje imprint, więc klient TSA zostaje jeden.
- `appendDSS` bez nowego wpisu `/VRI` przy `AddValidationData` i `AddDocumentTimestamp`, zgodnie z ETSI EN 319
  142-1 § 6.3 v, wg którego `/VRI` nie powinien być używany. Wpis `/VRI` przy B-LT z `SignPDF` zostaje jak był.
- `gopdfgo-sign -level B-LTA`, `-timestamp-only` i `-deadline`.

Ustalenie z testów: przy odnowieniu dane o ważności certyfikatu TSA wcześniejszego znacznika dokumentu
są najpierw pobierane (`Revocation`), a dopiero potem brane z DSS pliku. Pierwsza wersja brała je z DSS:
lista CRL urzędu zapisana przy B-LT obejmowała też certyfikat drugiego TSA, ale pochodziła sprzed
znacznika, więc nie dowodzi jego ważności w chwili znacznika. Dla pozostałych certyfikatów (podpisujących
i TSA znaczników podpisów) pierwszeństwo mają dane z DSS. Te certyfikaty mogły od tego czasu wygasnąć,
a responder OCSP przestać odpowiadać.

Sprawdzenie:
- testy `sign/archive_test.go`:
  - B-LTA na PDF zwykłym, PDF/A-2b i PDF/A-2a + PDF/UA-1, RSA i P-256; kolejność aktualizacji podpis, DSS,
    znacznik;
  - słownik znacznika: zakazane i odradzane klucze z § 5.4.3; imprint tokenu jest skrótem `/ByteRange`;
  - odnowienie znacznikiem od innego TSA: DSS między znacznikami ma dane drugiego TSA (jedno żądanie
    OCSP, zero żądań CRL), a `ArchiveDeadline` przed odnowieniem i po nim daje `NotAfter` właściwego TSA;
  - B-T przedłużony do B-LT (`AddValidationData`, powtórzenie bez braków nie zmienia pliku) i do B-LTA,
    na pliku z certyfikacją P=1;
  - błędy, a także sam znacznik dokumentu na pliku bez podpisów.
- uszkodzone pliki (`TestArchiveDamagedInputDoesNotPanic`) i fuzzer `FuzzArchiveInventory` z ziarnami
  w `sign/testdata/fuzz`. Krótki przebieg lokalny 2026-11-30 (60 s, `-parallel 2`) dał 18 904 wykonania,
  84 nowe wejścia i ani jednej paniki.

  Fuzzer wymaga `-fuzzminimizetime` krótszego niż domyślne 60 s. Inaczej każde wejście z nowym pokryciem
  jest minimalizowane przez minutę, a licznik wykonań stoi. To nie było zawieszenie: każde pojedyncze
  wykonanie trwało ułamek sekundy, co sprawdził osobny test ze strażnikiem czasu.
- `openssl ts -verify` na każdym znaczniku dokumentu (dane: bajty `/ByteRange`): „Verification: OK”.
  `pdfsig` (Poppler 26.10.0) nie zna `/SubFilter /ETSI.RFC3161`. Znacznik pokazuje jako „Signature Type:
  unknown” i kończy się kodem 1, a podpisy CAdES w tym samym pliku ocenia jako ważne.
- veraPDF 1.30.4: zgodne PDF/A-2b, PDF/A-3b, Factur-X (3b), PDF/A-2a i PDF/UA-1 po B-LTA z odnowieniem.

## Walidacja EU DSS, runda B (2026-11-30)

Za zgodą użytkownika (prośba z 2026-11-30: „sprawdzone w EU DSS jako PAdES-BASELINE-LTA” i „zaczynaj” dla
rundy B) trzy pliki testowe wysłano do tej samej usługi co w rundzie A. Raporty leżą poza gitem
w `bench/dss/`.

| Plik | Format | Znaczniki w raporcie |
|---|---|---|
| PDF/A-2b, B-LTA (`SignPDF`) | PAdES-BASELINE-LTA | znacznik podpisu i znacznik dokumentu (ArchiveTimestampType PAdES) |
| PDF/A-2b, B-LTA po odnowieniu, drugi TSA | PAdES-BASELINE-LTA | znacznik podpisu i dwa znaczniki dokumentu |
| PDF/A-2a + PDF/UA-1, certyfikacja P=1, B-T → B-LT → B-LTA | PAdES-BASELINE-LTA | znacznik podpisu i znacznik dokumentu; bez ostrzeżenia `/DocMDP` |

Każdy podpis ma wynik INDETERMINATE / NO_CERTIFICATE_CHAIN_FOUND. Ograniczenia NOT OK i ostrzeżenia mają
te same klucze co przy B-LT 2026-11-23, policzone dla każdego znacznika osobno: `BBB_XCV_CCCBB`,
`QUAL_CERT_TRUSTED_LIST_REACHED`, `ADEST_ROBVPIIC`, `ARCH_IRTVBBA`, `LTV_ABSV`, `ARCH_LTVV`, `BSV_IXCVRC`
i `QUAL_IS_ADES`. Wszystkie wynikają z łańcucha testowego spoza list zaufania UE.

## Zmiana 2026-12-25 (przegląd kodu)

- Podpis bez `/SubFilter` albo o nieobsługiwanym formacie (np. `/adbe.x509.rsa_sha1`) daje `ErrUnsupportedSignature`
  w `AddDocumentTimestamp`, `AddValidationData`, `ArchiveDeadline` i przy poziomie B-LTA. Dotąd był pomijany po
  cichu, więc plik dostawał niepełny DSS.
- Odpowiedź OCSP podpisana RSASSA-PSS jest przyjmowana: skrót jest w parametrach algorytmu (RFC 4055 § 3.1).
- Nieczytelne `/Perms`, `/Reference` albo `/TransformParams` to błąd podpisywania, a nie brak ograniczeń.
- Strumień obiektów z `/N` większym od nagłówka jest odrzucany, a rozpakowany strumień struktury ma najwyżej 256 MiB.

## Dalej

- Kampania fuzzera `FuzzArchiveInventory` na M5 Pro, według reguły globalnej. Wynik trafi tu, a nowe ziarna
  do `sign/testdata/fuzz`.
- `/Lock` niepodpisanego pola zapisywany przy podpisie jako `/Reference` z `/FieldMDP` (runda A, uwaga).
