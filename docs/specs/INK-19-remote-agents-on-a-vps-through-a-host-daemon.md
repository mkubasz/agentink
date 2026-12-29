---
id: INK-19
title: Remote agents on a VPS through a host daemon
step: developer
status: doing
mode: session
level: high
branch: main
repo: agentink
vault: Tickets/INK-19-remote-agents-on-a-vps-through-a-host-daemon
created: 2026-12-19
updated: 2026-12-21
tags: [spec/INK-19, step/developer, branch/main, status/doing]
---
<!-- spec-card -->

# INK-19 — Remote agents on a VPS through a host daemon

## Summary
Agenty Claude Code na jednym VPS-ie, prowadzone z lokalnego huba: demon na tamtej maszynie łączy się z hubem, uruchamia misje i przesyła pytania, oś czasu, zmiany, specy i notatki, także po przerwie w połączeniu. Wynik wraca jako gałąź na GitHubie, którą wypycha Mac. Sesje otwarte ręcznie na VPS-ie też są w panelu.

## Plan
**Delivers:** none · **Built by:** one agent to task 4, then two (hub and daemon: 5–8, 10, 11, 13–15 · panel, scripts and documents: 9, 12, 16, 17) · **Extra file:** [contract](INK-19-remote-agents-on-a-vps-through-a-host-daemon.contract.md) · **ADR:** [0022](../adr/0022-host-daemon-dials-the-hub-over-grpc.md) proposed

**Mechanism:** Demon trzyma na dysku wszystko, co ma wysłać, aż hub rozpatrzy numer pozycji (przyjmie albo odrzuci z powodem); hub trzyma na dysku polecenia, aż demon zgłosi wynik. Numer to epoka (start procesu) i kolejna liczba. Polecenie wykonuje się najwyżej raz. gRPC niczego za nas nie zapamiętuje. Brak łączności to stan maszyny, nie misji.

Pliki, wszystkie testy i powody są w notatce architekta, `## Work` §2 i §4; surowe pola, kody i stany w pliku kontraktu. Numery decyzji to numery z `## Work` §1; Q to odpowiedzi właściciela.

**Etap 0**
- [x] 1. Próba na Linuksie: Rex jako usługa, tunel `ssh -R`, strumień gRPC po zerwaniu, hooki, `just gate` w 4 GB. Przebiegła 2026-12-19 i 20 — D24, D28, Q12 · proved by `just qa-host-probe` → `.data/qa/INK-19/linux-<data>.txt`

**Etap 1: misja od startu do gałęzi**
- [x] 2. `host.proto`, osobny port gRPC, rejestracja, token, projekty, cofnięcie — D20, Q1 · proved by `TestHostListener_ServesOnlyHostLink`, `TestEnrollHost_SecondJoinKeepsOneHost`, `TestHostListener_ShutdownWithOpenStream`, `just race`
- [x] 3. Łącze: bufor, `Push`, strumień `Commands`, epoki, pozycje odrzucone — D20 · proved by `TestHostLink_ReplayedBatchAppliesOnce`, `TestHostLink_LostSkippedReplyKeepsItem`, `TestHostLink_RestoredHubStillLaunches`, `TestDaemon_CommandRunsAtMostOnce`, `just race`
- [x] 4. Misja na maszynie od startu do Stop, jeden katalog na spec — D14, Q3, Q4 · proved by `TestE2E_HostMissionLaunchToStop`, `TestHostMission_SlowCloneStaysLaunching`, `TestHostMission_StopWhileCloning`, `TestHostMission_ClonesPublicProjectWithoutKey`, `just race`
- [x] 5. Przerwy: nieznana zamiast failed, restart huba, demona i maszyny, Stop czekający, luka, zegary, pusta powłoka w odtworzonym panelu — Q1 · proved by `TestHostMission_LaunchCutAfterSend`, `TestHostMission_LaunchNeverReceivedEnds`, `TestHostMission_StopOfUnknownMissionEnds`, `TestHostLink_MissionListsAreCompared`, `TestDaemon_RebootEndsLostMissions`, `TestDaemon_RestoredPaneIsNotTheMission`, `TestDaemon_LaunchCutBeforeIdentityIsChecked`, `TestSpool_OverflowLeavesGapAndKeepsQuestions`, `just race`
- [x] 6. Pytania i odpowiedzi, także zadane bez połączenia — Q1 · proved by `TestHostQuestion_AskedOfflineArrivesOnce`, `TestDeliverAnswer_HostQuestionGoesToItsMachine`, `TestDeliverAnswer_HostRoundWakesOnce`, `TestHostInput_NeverTypedIntoAnotherProgram`
- [x] 7. Gałąź na GitHubie: hub pobiera ją z maszyny, sprawdza i wypycha; klucze, pliki CI, commity z terminala, przepuszczenie — D14, D15, D17, D27, D28 · proved by `TestBranch_PushesOnlyItsOwnBranch`, `TestBranch_HostNeverChoosesTheAddress`, `TestBranch_HoldsPushOnKeyInAnyCommit`, `TestBranch_HoldsPushWithWorkflowFile`, `TestBranch_HoldsWorkflowWithAnyName`, `TestBranch_HubRestartContinuesWaiting`, `TestBranch_RestoredHubLearnsBranches`, `TestBranch_InventedMissionIsHeld`, `TestBranch_TerminalCommitWaitsForOwner`, `TestBranch_ReleaseSurvivesRebase`, `TestBranch_MergedMainIsNotChecked`, `TestBranch_WaitsForSleepingMac`, `just race`
- [ ] 8. Zmiany od razu, plik na prośbę — Q5 · proved by `TestMissionChanges_HostMissionNeverReadsMacDir`, `TestHostFile_RefusesGitIgnoredAndOutside`
- [x] 9. Panel etapu 1: maszyna w oknie misji, stany, wstrzymany push, lista maszyn; krok zaufania w `agentink-cli host project add` i "agent się jeszcze nie odezwał" — Q3, DQ4 · proved by `node --test internal/web/tests/hosts.test.mjs`, `TestHostProjectAdd_PrintsTrustStep`

**Etap 2: specy i notatki**
- [ ] 10. Treść speca na hubie: zapis, łączenie trzech wersji, numer — Q6, Q11 · proved by `TestMergeSpec_KeepsBothLogsAndHubWinsOverlap`, `TestApplySpec_FrontmatterNeverComesAsContent`, `TestApplySpec_ForbiddenMoveKeepsStepAndTakesText`, `TestApplySpec_HubAssignsNumber`
- [ ] 11. Specy na VPS-ie: poza gałęzią, zmiana bez połączenia, `merge-main` — Q6, Q11 · proved by `TestHostSpecs_StayOutOfTheBranch`, `TestHostSpecs_OfflineMoveIsReplayed`, `TestHostWhere_BringsHubText`, `TestInkSpecNew_ByTitleOnHost`, `TestHostSpecs_MainChangedTheSpec`, `TestHostSpecs_TwoCopiesBothArrive`, `TestHostSpecs_GitVersionGivesWayToHubText` · follow-up (DQ6 A): `spec_new_title` odrzuca poprawny spec, gdy `SPEC_FLOW_ROOT` kończy się `/` (`flow.sh`, porównanie z `$SPEC_ROOT/${file##*/}`) · follow-up (zadanie 7): wejście `closed` do `daemon/branch.go` nie jest podpięte, więc zamknięcie specu nigdy nie zwalnia jego gałęzi ani katalogu na maszynie
- [x] 12. Spec-flow w trybie folderu, bez Obsidiana — Q9 · proved by `bash .agents/skills/spec-flow/scripts/flow.test.sh`
- [ ] 13. Notatki na hubie, Obsidian, gdy włączony — D18, D19, D26 · proved by `TestSyncNotes_WorksWithObsidianOff`, `TestSyncNotes_NewerVaultNoteIsKept`, `TestSyncNotes_HubNewerThanVaultIsDelivered`, `TestSyncNotes_CutWriteIsRepeated`, `TestHostNotes_ActorStartsWithVaultEdit`

**Etap 3: sesje z terminala, instalacja, dokumenty**
- [ ] 14. Sesje otwarte ręcznie na VPS-ie — Q8, Q10 · proved by `TestHostSession_StopOnlyMarks`, `TestHostSession_ConnectNeverStopsIt`, `TestHostSession_ReopenStartsNothingOnMac`, `TestBranch_TerminalSessionInsideTurnHoldsPush` · follow-up (DQ7 A): przekazanie wznowionej sesji gubione, gdy ps lub `Boot` zawiedzie w trakcie hooka (łańcuch przodków ucięty albo nadpisany; `internal/daemon/missions.go` `follow`, `lineageOf`, `newProgram`), wraz z testem „ps milczy w trakcie hooka” · follow-up (zadanie 7): sesja z terminala w trakcie tury misji nie trafia do `outside` (dziś tylko commity spoza tur)
- [ ] 15. Instalacja, odinstalowanie, tunel pilnowany przez launchd, blok poleceń z `sudo` — D24 · proved by `TestUninstall_LeavesOtherClaudeSettings`, `TestUninstall_RefusesWithUnsentItems`, `TestHostTunnel_WritesLaunchAgent`, `TestInstall_PrintsRootBlock`, `TestHostLaunch_RefusedWithoutLinger`, `TestHostStatus_WarnsWhenMachineCanPush` · follow-up (zadanie 7): ostrzeżenie `can_push` i odinstalowanie nie znają jeszcze gałęzi z `<data>/hosts/branches/`
- [ ] 16. Panel etapów 2 i 3: odrzucone wersje, notatki speca, sesje z terminala — D26, Q8 · proved by `node --test internal/web/tests/hosts.test.mjs`
- [ ] 17. Dokumenty: `security.md`, `remote-host.md`, hook projektu, skill `ink` — D21, D28 · proved by `just gate`

Każdy etap kończy się przeglądem (D22). Miejsca: *local* bez kosztu; *orb* uruchamia właściciel, zużywa limit Claude, prawdziwy GitHub poza G15–G17, G20, G21, G23, G28.

| # | Behaviour | Where | Command | Result |
|---|---|---|---|---|
| G1 | `agentink-cli host add` i `join`: maszyna w panelu jako połączona; drugi `join` nie tworzy drugiej | orb | `just qa-host-join` | — |
| G2 | Na porcie maszyn nie ma panelu, Inboxu, potwierdzania odpowiedzi ani startu misji, a metody bez tokenu odmawiają | local | `just qa-host-local routes` | — |
| G3 | Po `agentink-cli host revoke --stop` hub odrzuca pozycje i nic nie wysyła; misja z panelu się zatrzymuje, a nieosiągalna dostaje wynik zamiast wisieć | local | `just qa-host-local revoke` | — |
| G4 | Misja wybrana w oknie działa na maszynie w katalogu speca; lista Misji pokazuje maszynę | orb | `just qa-host-mission` | — |
| G5 | Przecięty tunel przez 5 minut: misja "nieznana", nie "failed", pracuje dalej; po powrocie oś ma przerwę, każdy wpis raz | orb | `just qa-host-cut` | — |
| G6 | Pytanie zadane w przerwie jest w Inboxie po powrocie | orb | `just qa-host-cut` | — |
| G7 | Odpowiedź potwierdzona w przerwie dociera raz do tej samej sesji | orb | `just qa-host-cut` | — |
| G8 | Przekroczony bufor: luka z liczbą, pytania zostają | local | `just qa-host-local overflow` | — |
| G9 | Stop w przerwie jest pokazany jako czekający, a po powrocie kończy misję na maszynie | orb | `just qa-host-cut` | — |
| G10 | Zmiany względem punktu startu, także po commicie; plik na prośbę; komunikat dla rozłączonej maszyny, dużego i binarnego pliku | orb | `just qa-host-changes` | — |
| G11 | Gałąź `agentink/…`, wypchnięta przez Maca, jest na GitHubie, a jej nazwa w panelu; nieudany push i brak commitów też są powiedziane; agentinkd działa tak, jak uruchamia go właściciel | orb | `just qa-host-branch` | — |
| G12 | Push z atrapą klucza w jednym z dwóch commitów jest wstrzymany, panel podaje plik bez wartości; po "wypchnij mimo to" wychodzi | local | `just qa-host-local push-held` | — |
| G13 | Z konta misji na maszynie nie da się niczego zapisać na GitHubie; gdy właściciel to zmieni, maszyna ma ostrzeżenie | orb | `just qa-host-no-push` | — |
| G14 | Okno misji mówi, ilu commitów z Maca brakuje w punkcie startu | local | `just qa-host-local missing-commits` | — |
| G15 | Misja na niezatwierdzonym specu zaczyna od treści z Maca | orb | `just qa-host-spec` | — |
| G16 | Nowy spec z VPS-a: karta na tablicy, plik w `docs/specs` niezatwierdzony, gałąź go nie ma | orb | `just qa-host-spec` | — |
| G17 | Zmiana kroku i treści speca na VPS-ie jest na tablicy i w pliku; gałąź nie zmienia tego pliku; plik dodatkowy tak samo, ADR jest w gałęzi | orb | `just qa-host-spec` | — |
| G18 | Spec zmieniony po obu stronach: oba wpisy logu zostają, a przy sporze wersja odrzucona jest zapisana i panel mówi gdzie | local | `just qa-host-local spec-conflict` | — |
| G19 | Dwa nowe specy naraz mają różne numery i pliki | local | `just qa-host-local spec-numbers` | — |
| G20 | Spec-flow od analityka do qa, w osobnych misjach, na maszynie bez Obsidiana | orb | `just qa-host-flow` | — |
| G21 | Notatki, podsumowanie i indeks w folderze speca w Obsidianie; przy zamkniętym Obsidianie pojawiają się później | orb | `just qa-host-flow` | — |
| G22 | Zmiana zrobiona w notatce na Macu zostaje także wtedy, gdy po niej przyjdzie wersja z VPS-a; przy sporze panel mówi, gdzie leży druga | local | `just qa-host-local note-conflict` | — |
| G23 | Z włączonym Obsidianem: spec zaczęty na Macu kontynuowany na VPS-ie i odwrotnie; aktor ma notatki poprzednich, razem z poprawką zrobioną w Obsidianie | orb | `just qa-host-flow` | — |
| G24 | Claude Code otwarty ręcznie jest na liście z maszyną i oznaczeniem, z osią, pytaniem, zmianami i plikiem; nie zajmuje miejsca w limicie | orb | `just qa-host-terminal` | — |
| G25 | Sesja poza projektem ma tylko oś czasu, w misjach bez projektu | orb | `just qa-host-terminal` | — |
| G26 | Sesja otwarta w przerwie pojawia się po powrocie z osią od początku | orb | `just qa-host-terminal` | — |
| G27 | Stop sesji z terminala tylko ją oznacza; bezczynna nie jest pokazana jako zakończona; przy zniknionej widać czas ostatniego wpisu | orb | `just qa-host-terminal` | — |
| G28 | Spec zmieniony w sesji z terminala jest na tablicy; bez połączenia dochodzi później; commit z terminala nie wychodzi, także z następnym pushem misji, dopóki go nie przepuścisz | orb | `just qa-host-terminal` | — |
| G29 | Rozłączona maszyna, pełny limit albo brak projektu: błąd w oknie; klon, który nie wyszedł po dłuższym czasie: powód przy misji; nic nie rusza na Macu ani w katalogu domowym maszyny | local | `just qa-host-local launch-refused` | — |
| G30 | Połączenie zerwane po wysłaniu startu: "nieznana", potem jeden agent | local | `just qa-host-local launch-cut` | — |
| G31 | Niezgodny demon jest pokazany jako niezgodny | local | `just qa-host-local old-protocol` | — |
| G32 | Hook na VPS-ie kończy się do 1 s, także bez demona | orb | `just qa-host-hook` | — |
| G33 | `agentink-cli host uninstall` zostawia pozostałe ustawienia Claude bez zmian | orb | `just qa-host-uninstall` | — |
| G34 | Misje i specy na Macu działają jak dziś, także gdy na VPS-ie pełny limit i w projekcie z VPS-em | local | `just gate && just e2e && just qa-host-local mac-unchanged` | — |
| G35 | Plik spoza katalogu, z `.git` i ignorowany nie wychodzi; demon nie odczyta ani nie zmieni cudzej misji, pytania, odpowiedzi, speca ani notatki, a projektu, którego mu nie nadano, w ogóle | local | `just qa-host-local isolation` | — |
| G36 | Tokenu, klucza i zmiennych profilu z Maca nie ma w logach, buforze, briefie ani poleceniach | local | `just qa-host-local no-secrets` | — |
| G37 | To, co przyśle maszyna, nie zmienia na Macu nic poza katalogiem speców, a w sejfie nic poza folderem speca; z sejfu wychodzi tylko ten folder | local | `just qa-host-local boundaries` | — |
| G38 | Zmiany misji z VPS-a nigdy nie pochodzą z katalogu na Macu; sesja otwarta tam w `/` nie otwiera plików Maca, a jej wznowienie niczego na Macu nie startuje | local | `just qa-host-local mac-paths` | — |
| G39 | Hub słucha maszyn tylko na adresie lokalnym, a `join` odmawia każdego innego | local | `just qa-host-local public-address` | — |
| G40 | Pozycja odrzucona przez huba nie wstrzymuje następnych, a agent i panel podają powód | local | `just qa-host-local refused-item` | — |
| G41 | Polecenie przerwane awarią demona jest pokazane jako niepewne i nie startuje drugiego agenta | local | `just qa-host-local uncertain` | — |
| G42 | Przy wyłączonym Obsidianie spec i notatki z VPS-a przechodzą między aktorami przez huba, a panel nie pokazuje błędu; przy specu zaczętym na Macu aktor pisze w logu, że poprzednich notatek nie ma; notatkę widać w oknie speca | local | `just qa-host-local obsidian-off` | — |
| G43 | Hub z innym katalogiem danych nie zatrzymuje misji na maszynie; `agentink-cli host status` mówi, że token jest nieznany | local | `just qa-host-local unknown-token` | — |
| G44 | Krok speca zmieniony na VPS-ie bez połączenia jest po powrocie na tablicy; gdy hub zmienił go w tym czasie, zostaje krok huba i widać komunikat | local | `just qa-host-local offline-move` | — |
| G45 | Po restarcie maszyny, a także samego Rexa, demon działa dalej sam, przerwane misje mają wynik, niewysłane pozycje dochodzą, a odpowiedź nie trafia do pustej powłoki | orb | `just qa-host-reboot` | — |
| G46 | Hub przywrócony ze starszej kopii dalej uruchamia misje na maszynie i przyjmuje z niej nowe wpisy, a misja uruchomiona po zrobieniu kopii wraca na listę razem ze swoją gałęzią | local | `just qa-host-local restored-hub` | — |
| G47 | Po cichym zerwaniu łącza tunel i strumień wracają w ciągu 2 minut od powrotu sieci, bez ręcznego działania | orb | `just qa-host-cut` | — |
| G48 | Gdy `main` na GitHubie zmienił ten sam spec, agent dołącza `main`, treść speca z huba zostaje, a push przechodzi | local | `just qa-host-local merge-main` | — |
| G49 | Stop w trakcie klonowania: misja kończy się dopiero po odpowiedzi maszyny, a agent nie startuje | local | `just qa-host-local stop-clone` | — |
| G50 | Przy kroku speca, którego hub nie przyjmuje, agent widzi powód, a zmieniona treść i tak jest na hubie | local | `just qa-host-local refused-move` | — |
| G51 | Na maszynie, na której sesje giną po wylogowaniu, misja nie startuje, a okno mówi, jakie polecenie to naprawia; brak osłony pamięci jest ostrzeżeniem przy maszynie | local | `just qa-host-local no-linger` | — |
| G52 | Commity zrobione, gdy hub nie działał, są na GitHubie po jego powrocie; maszyna nie wypchnie ani `main`, ani tagu, ani cudzej gałęzi | local | `just qa-host-local relay` | — |
| G53 | Push ze zmianą w `.github/` jest wstrzymany, a panel mówi dlaczego; po "wypchnij mimo to" wychodzi | local | `just qa-host-local ci-file` | — |
| G54 | Po jednym potwierdzeniu zaufania w klonie misja w katalogu speca rusza bez pytania; bez niego panel mówi, że agent się jeszcze nie odezwał | orb | ręcznie na `ink19-vps`: `agentink-cli host project add`, krok z wydruku, potem misja | — |

## Log
- 2026-12-19 14:55 — spec opened on `main`
- 2026-12-19 14:55 — level high — spec: tripwires 1 (new network transport), 3 (credentials for a remote host), 5 (state that outlives a request)
- 2026-12-19 15:04 — analyst started
- 2026-12-19 15:17 — 4 questions waiting on the user
- 2026-12-19 15:26 — answered: Q1 C, Q2 B, Q3 A, Q4 A
- 2026-12-19 15:37 — 4 questions waiting on the user (ink19-an-r2)
- 2026-12-19 15:46 — answered: Q5 A, Q6 A, Q7 A, Q8 B
- 2026-12-19 15:56 — 3 questions waiting on the user (ink19-an-r3)
- 2026-12-19 16:11 — answered: Q9 A, Q10 A, Q11 A
- 2026-12-19 16:18 — analyst done: one VPS, Claude Code, daemon dials the hub; Q1-Q11 answered, Q9's note to confirm at the architect
- 2026-12-19 16:22 — researcher started
- 2026-12-19 16:51 — 2 questions waiting on the user (round ink19-re-r1: Q12, Q13)
- 2026-12-19 17:05 — answered: Q12 B, Q13 B
- 2026-12-19 17:13 — researcher done: Q12 B (Linux probe is task 1), Q13 B (public repository); 5 blocks fixed, none refused
- 2026-12-19 17:20 — architect started
- 2026-12-19 17:52 — 11 questions waiting on the user
- 2026-12-19 18:32 — 12 questions waiting on the user, Q25 (SeaweedFS or own link) first
- 2026-12-19 21:38 — answered
- 2026-12-19 22:14 — 2 questions waiting on the user
- 2026-12-19 22:42 — answered
- 2026-12-19 23:22 — architect done: 17 tasks in three stages, 50 gate rows, contract and ADR 0022 proposed; Q14-Q27 answered; task 1 is the owner-started Linux probe
- 2026-12-19 23:25 — build started
- 2026-12-19 23:32 — 2 questions waiting on the user: start the Linux probe, try the GitHub rule
- 2026-12-19 23:34 — answered: start the Linux probe, try the GitHub rule
- 2026-12-19 23:45 — waiting on the user: DQ3 (GitHub rule let the deploy key through) and the Claude login on ink19-vps
- 2026-12-19 23:58 — GitHub rule stops the deploy key only with no bypass, which stops the owner too; waiting for the Claude login on ink19-vps to finish the probe
- 2026-12-20 00:05 — Linux probe done: a deploy key added by the owner passes every bypass the owner has (Q16); the host also needs linger, a guard for user@.service and GOFLAGS=-p=2
- 2026-12-20 00:23 — 1 question waiting on the user: Q28, who pushes the VPS branches to GitHub
- 2026-12-20 00:28 — Q28 answered: A, the hub on the Mac fetches and pushes the VPS branches
- 2026-12-20 00:41 — architect done: Q28 A, the hub on the Mac fetches, checks and pushes the VPS branches; contract section 8, 34 scenarios, 53 gate rows
- 2026-12-20 12:04 — build started again after Q28 A
- 2026-12-20 15:14 — task 3 committed, three review rounds
- 2026-12-20 17:26 — 2 questions waiting on the user: DQ4 folder trust, DQ5 commit task 4
- 2026-12-20 21:32 — answered: DQ4 A, DQ5 B; task 4 review round 5
- 2026-12-20 22:05 — task 4 done: a mission on a machine from launch to Stop; five review rounds (DQ5 B), gate, race and e2e green
- 2026-12-20 22:08 — checkpoint after tasks 2–4: gate, race, e2e green on c7da7a9
- 2026-12-20 22:08 — tasks 5 (hub+daemon) and 9 (panel) by two agents in worktrees (Q23 A)
- 2026-12-21 00:58 — tasks 5 and 9 built by two agents (Q23 A); review 4 rounds to 0/0/0 open; gate, race, qa-host-local x5, rex rehearsal green
- 2026-12-21 00:59 — tasks 6 and 12 by two agents in worktrees (Q23 A)
- 2026-12-21 10:24 — answered: DQ6 A, DQ7 A; tasks 6 and 12 delta round 4 on tree 5e551fb
- 2026-12-21 10:55 — tasks 6 and 12 committed dfb4a07, dc6998c; round 4 0 blocks, should to tasks 11 and 14 (DQ6 A, DQ7 A)
- 2026-12-21 10:55 — checkpoint after tasks 5, 9, 6, 12: gate, race, e2e green on dc6998c
- 2026-12-21 11:00 — task 7 building (branch through the Mac, D28 A)
- 2026-12-21 14:40 — answered: DQ8 A; task 7 round 4 fixes in progress
- 2026-12-21 16:08 — task 7 committed d824158 (branch through the Mac, DQ8 A); contract §7 §8 amended
- 2026-12-21 16:09 — waits for INK-24 (agent in an OpenShell sandbox as a host), owner's Inbox openshell-r1 A; next here: task 8
- 2026-12-26 — from INK-2: on a host `bump` asks no check and says *not checked: a host has no spec routes*. Once a host moves specs, no result can come from it, so a project with guards (agentink) would refuse each such move; settle that before the route
