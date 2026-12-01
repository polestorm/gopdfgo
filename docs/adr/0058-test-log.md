# 0058 Dziennik testów wydań (`docs/test-log.md`) i czas fuzzingu w godzinach rdzenia

Status: przyjęta · 2026-12-01

## Kontekst

Decyzja właściciela z 2026-12-01 dla całej rodziny go*go (reguła w globalnym `~/.claude/CLAUDE.md`, sekcja
o fuzzingu). Kampanie fuzzingu czekały w kolejce na M5 Pro po dobie, bo czas każdego fuzzera liczyliśmy tylko
zegarowo. Rdzeń M5 Pro jest wielokrotnie szybszy niż Synology, więc 6 h na czterech jego rdzeniach daje więcej
wykonań niż 24 h na Synology. Brakowało też jednego miejsca, w którym widać, przez co przeszła dana wersja:
fuzzing i przebiegi korpusów były rozproszone po ADR, `docs/benchmarks.md` i `docs/progress.md`.

## Decyzja

1. Czas fuzzingu liczymy w godzinach rdzenia (czas zegarowy × procesy, najwyżej jeden proces na rdzeń).
   Na M5 Pro i M6 zaplanowany czas wolno rozłożyć na rdzenie; na Synology liczy się czas zegarowy. Gdy stacja
   stoi wolna, fuzzery najnowszej wersji biegną co jakiś czas pełny czas zegarowy.
2. `docs/test-log.md` (po angielsku, odsyła do niego README) zbiera dla każdej wersji: datę wydania i commit,
   każdą kampanię fuzzingu (fuzzer, stacja, od–do, czas zegarowy, procesy, godziny rdzenia, wykonania, nowe
   wejścia, błędy) i każdy przebieg korpusów (data, commit, korpus, wynik, surowy wynik). Wpisy się dopisuje,
   nie poprawia.
3. Sekcja „Status” README podaje łączny czas wygrzewania najnowszej wersji i odsyła do dziennika.

## Konsekwencje

- Dziennik założony wstecz dla v0.1.0 i v0.1.1 z liczb już zapisanych w `docs/benchmarks.md` i
  `docs/benchmarks/`; żadnego pomiaru nie powtarzano. Obie wersje nie miały fuzzerów.
- Kampania `FuzzArchiveInventory` w kolejce na M5 Pro (zadanie `2fd7108`, 2 h × 10 procesów) to według
  nowej miary 20 godzin rdzenia. Jej wynik trafi do dziennika i do ADR 0056.
