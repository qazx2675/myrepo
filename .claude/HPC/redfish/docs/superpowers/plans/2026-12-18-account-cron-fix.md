# 관리망 계정 cron 점검 · 조치 스크립트 · 계정 추가 흐름 수정 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** biostool 이 (A) 점검 끝 계정 추가에서 user2 추가 후에도 user1 없는 호스트까지 처리하고 그 과정·재점검을 TUI 안에서 보여 주며, (B) crontab 으로 7만 대를 00~08시에 읽기 전용으로 월 1회 점검해 정상 외 상태를 로그로 남기고, (C) 그 로그를 `account_fix_crontab.sh` / `bash bios.sh fix` 로 케이스별 조치하게 한다.

**Architecture:** Part A 는 `offerAccountCreate` 의 질문 입출력을 `acctPrompter` 인터페이스(터미널 구현 / TUI 구현) 뒤로 옮기고, TUI 경로는 TUI 를 닫기 전에 계정 단계를 돌린 뒤 기존 `recheckHostsFor` 로 재점검한다. Part B 는 새 `account verify -cron` 모드(파일 `account_cron.go`)가 상태 파일 `state/account_check.tsv` 로 "점검 예정" 호스트를 골라 시간창 안에서만 읽기 전용 확인을 한다. Part C 는 `account fix` 하위 명령(파일 `account_fix.go`)이 todo·보류 로그를 읽어 Part A 의 생성·재설정 경로를 재사용한다.

**Tech Stack:** Go stdlib (go.mod 1.20, os8 go1.26.5 / os6 go1.20.14 빌드), bash 래퍼, `internal/mockbmc` 로 테스트.

**Spec:** 이 문서 "인터뷰 결정" 절 (2026-12-18 사용자 인터뷰, 원문 표현 보존).

## 인터뷰 결정 (스펙)

사용자 원문 요청: 툴은 독립 실행과 crontab 관리가 모두 가능. crontab 에서는 패스워드 변경 여부를 묻지 않는다. 7만 대, 00시~08시만, 부하 없는 보수적 수준, 단 8시 전에 모두 수집. 확인 주기 한 달. 리스트에 추가된 대상은 확인 안 된 것만 추려 실행. 체크된 상태에서 새로 추가되면 한 달 상관없이 다음 체크 주기를 따르고 이후 동일. 결과는 툴 경로에 관리망 계정 로그 파일, 정상 외(통신불가, 계정없음) 기록. 계정 없음/권한 다름은 그 로그 파일을 지정해 툴 단일 실행으로 생성·변경 가능.

| # | 결정 |
|---|---|
| D1 | 매일 00:00 cron 실행, **점검 예정** 호스트만: 상태 파일에 없음, 또는 마지막 확인 **날짜**가 30일 이상 전(달력 날짜 비교 — 시각 비교 금지, 03시 확인분이 30일째 00시에 빠지는 표류 방지). 첫날·30일째는 전부, 다른 날은 새로 추가된 것만. |
| D2 | 동시 수 자동 계산 5~30 (남은 예정 수 ÷ 07:30 까지 남은 시간 기준, 실측 처리량으로 매 1분 재계산). BMC 당 세션 1, 계정마다 로그인 1회(재시도 없음), 통신 오류만 재시도 1회, 처음 실패 몰리면 멈춤(기존 AuthFailStop). cron 모드 요청 타임아웃 10초(대화형 기본 20초는 그대로). |
| D3 | 07:55 이후 새 호스트 시작 안 함, 진행 중만 마치고 종료. 못 한 호스트는 다음 날 먼저(예정일 오래된 순). 로그에 `미완료 N대`. **로그에 툴 실행 중 부하 — CPU·메모리 평균과 최대 피크** 기록 (사용자 추가 요구). |
| D4 | cron 모드는 확인만, BMC 쓰기 0, 질문 0. |
| D5 | 로그 상태 5종: `통신불가` / `user1없음`·`user2없음` / `권한다름` / `로그인실패` / `확인불가`. |
| D6 | 파일(툴 폴더): `mgmt_account.log` = 실행마다 이어 붙이는 이력(실행 요약·부하 포함, 정상 외 호스트 줄), `mgmt_account_todo.txt` = 지금 조치가 필요한 호스트(계정없음·권한다름·로그인실패), 매 실행 재작성. 통신불가는 log 에만. |
| D7 | 단일 조치: `bash bios.sh access -from mgmt_account_todo.txt` 가능 + 오케스트레이션 스크립트 **`account_fix_crontab.sh`** (+ `bash bios.sh fix`). 실행하면 todo·보류 로그를 찾아 케이스별 대응, **최종 결과가 가독성 좋게** 보여야 함. rf.conf 에 벤더별 admin 계정이 있음(사용자 확인). |
| D8 | user1 로그인실패(비밀번호 다름): rf.conf 벤더 admin 으로 user1 비밀번호를 pass.enc 값으로 재설정 가능. **단 이 케이스는 계속 진행할지 따로 묻는다.** 진행 안 하면 보류 로그(`mgmt_account_hold.txt`)에 기록, 조치 스크립트는 보류 로그가 있으면 수정 제안. 수정이 전부 정상 변경되면 그 로그로 다시 실행할지 묻지 않음(보류 로그 비움). 하나라도 실패하면 **실패 대상만** 다음 진행. 같은 호스트 조치 실패 **2회 이상**이면 "더 이상 묻지 않을까요? [y/N]" → y 면 수동 조치 방법 출력, 이후 제안 안 함(다음 cron 점검에서 정상이면 자동 해제). |
| D9 | 조치 확인: 케이스별 목록 보여 주고 한 번 `[y/N]` (D8 user1 재설정은 별도 질문). `-y` 로 묻지 않고 실행 가능. |
| D10 | 상태 파일 `state/account_check.tsv`: 호스트별 마지막 확인일·결과·조치 실패 횟수·제안 중지 여부. 통신불가는 날짜 안 넣음(다음 날 재시도). 로그인실패는 날짜 넣음(매일 재시도→잠금 방지). 리스트에서 빠진 호스트는 무시하되 지우지 않음. |
| D11 | crontab: `bash bios.sh access -cron-line` 이 등록 줄만 출력, 사람이 넣음. 중복 실행은 잠금. |
| D12 | 작업은 모두 이 세션, bios-collect. |
| D13 | 계정 추가 흐름 3가지 수정: ① 관리자 ID 빈 입력 시 바로 끝내지 않고 `user1 없는 호스트 N대를 건너뛸까요? [y/N]` + 남은 케이스 안내 ② user2 권한 질문 실패해도 user1 없는 호스트 단계(3)·4단계 계속 ③ 수동 입력으로 만든 호스트의 user2 권한 미정 거부 버그 수정. |
| D14 | 재점검: 만들거나 바꾼 호스트 **전부**(user2 만 만든 호스트 포함)를 TUI 안에서 재점검해 결과 탭에 합치고, 원래 결과 폴더 결과 파일도 합친 결과로 갱신(이전 파일은 `*_before` 보관). **TUI 가 닫히면 로그가 저장된 경로 출력.** 계정 질문·진행도 TUI 화면에서. |

**재현 사실 (2026-12-18 랩):** 보고된 "user2 추가 후 끝남" 은 그대로 재현되지 않았다. 확인된 결함은 D13-③ 하나 (`account_check.go:418` 에서 벤더 "" 로 권한을 묻고, `account.go:533` 로그인 후 실제 벤더로 `setRoles` 를 다시 불러 `e.asked["hpe"]` 가 비어 user2 REJECTED). 가장 그럴듯한 증상 경로는 관리자 ID 프롬프트에서 빈 Enter (`account_check.go:398-401`) 와 `askUser2Roles` 오류 시 `return nil` (`:166-167`). 최종 보고에도 이 사실을 그대로 적는다.

## Global Constraints

- 외부 의존성 추가 금지 (stdlib 만). go.mod `go 1.20` 유지 — 1.21+ 전용 API(slices, maps, min/max 내장) 금지.
- 빌드·테스트는 랩 .58 에서만 (`labgo.sh`). Windows 에서 go 실행 금지.
- 비밀번호는 argv·로그·출력·결과·상태 파일 어디에도 남기지 않는다. 새 파일은 0600, `state/` 는 0700.
- 쓰기 바디는 기존 허용 목록 `checkAccountPatchBody` 만 (`{"Password"}`, 생성 바디, 비활성, 이름 비우기). 새 바디 추가 금지.
- 사용자 화면 문구는 한글. 파일명은 영문(`mgmt_account.log`, `mgmt_account_todo.txt`, `mgmt_account_hold.txt`, `state/account_check.tsv`).
- Go 구현마다 bash 래퍼: `account_fix_crontab.sh`, `account_verify.sh -cron` 경로, `bios.sh fix`.
- cron 모드는 BMC 쓰기 0, 표준입력 읽기 0.
- 바이너리 `bin/biostool`(os8), `bin/biostool_os6` 는 마지막 Task 에서 `CGO_ENABLED=0 go build -trimpath -ldflags "-s -w"` 로 재빌드·커밋.
- 커밋 끝줄 `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`. push 전 fetch·ff·해시 비어 있지 않음 확인, force 금지.

## Review Focus

1. 통신불가 비율이 높을 때(30%+) 08시 안에 끝나는가 — cron 10초 타임아웃·동시 수 재계산으로 예정 수를 처리하고, 못 하면 `미완료 N대` 를 남기고 07:55 정지. → Task 5 `TestCronHighUnreachableFinishesOrStops`.
2. 08:00 에 프로세스가 죽거나 kill 되어도 그날 밤 확인분이 사라지지 않는다 — 상태는 100대마다·종료 시 임시파일+rename 으로 저장. → Task 4 `TestStateSavePartialAtomic`, Task 5 `TestCronCancelKeepsDoneHosts`.
3. user.txt 에 같은 호스트가 중복·대소문자·공백 차이로 들어와도 한 번만 점검, 상태 키는 `Target.Input` 정규화. → Task 4 `TestDueDedupInputs`.
4. 두 cron 이 겹쳐 뜨면 두 번째는 잠금으로 즉시 종료(종료코드 0, 로그 한 줄), 오래된 잠금(PID 없음)은 회수. → Task 5 `TestCronLockSecondExits`, `TestCronStaleLockReclaimed`.
5. todo 파일을 손으로 고쳐 없는 호스트·빈 줄·주석이 섞여도 조치 스크립트가 그 줄만 건너뛰고 나머지를 처리. → Task 7 `TestFixReadsDirtyTodo`.

---

## File Structure

| 파일 | 책임 |
|---|---|
| `cmd/biostool/account_prompt.go` (새) | `acctPrompter` 인터페이스 + 터미널 구현 `termPrompter` |
| `cmd/biostool/account_prompt_tui.go` (새) | TUI 구현 `tuiPrompter` (`TUI.Ask/Choose/InputLine/InputSecret/Progress`) |
| `cmd/biostool/tui_view.go` | `InputSecret` 추가 (가려진 입력) |
| `cmd/biostool/account_check.go` | D13 흐름 수정, prompter 사용, 바뀐 호스트 목록 반환 |
| `cmd/biostool/account.go` | 권한 질문을 벤더 확인 뒤로 (D13-③) |
| `cmd/biostool/tui_flow.go` | TUI 닫기 전 계정 단계 + `recheckHostsFor` 재점검 + 결과 갱신 + 경로 출력 |
| `cmd/biostool/account_state.go` (새) | 상태 파일 읽기/쓰기, 예정 판정 |
| `cmd/biostool/account_cron.go` (새) | cron 모드: 잠금, 시간창, 동시 수, 부하 측정, 로그·todo 작성 |
| `cmd/biostool/account_load_linux.go` / `account_load_other.go` (새) | `/proc/self` CPU·RSS 샘플 / 비리눅스 0 |
| `cmd/biostool/account_fix.go` (새) | `account fix`: todo·보류 로그 → 케이스별 조치, 실패 횟수, 제안 중지, 최종 결과표 |
| `account_verify.sh`, `account_fix_crontab.sh`(새), `bios.sh` | 래퍼 |
| README.md, 사용법.txt, ACCOUNT_SPEC.md, ARCHITECTURE.md, CHANGELOG.md | 문서 |

---

## Part A — 계정 추가 흐름 수정 · TUI 안 진행

### Task 1: 혼합 케이스 실패 테스트 + D13 ①②③ 수정

**Files:**
- Modify: `cmd/biostool/account_check.go`, `cmd/biostool/account.go`
- Test: `cmd/biostool/account_check_mixed_test.go` (새)

**Interfaces:**
- Produces: `func (e *acctEnv) resolveVendor(t Target) string` — 인증 없는 ServiceRoot(`authVendor` 와 같은 경로)로 벤더 키를 얻는다, 실패 시 "".
- `manualCreate` 는 권한 질문 전에 `resolveVendor` 로 벤더를 정하고, 그래도 ""이면 로그인 직후 `createGroup` 에서 `e.asked[""]` 를 실제 벤더 키로 옮겨 쓴다(답을 다시 묻지 않음).

- [ ] **Step 1: 실패 테스트 작성** (기존 `account_check_verify_test.go` 의 mock 설정 헬퍼 재사용)
  - `TestOfferMixedFallbackProcessesBoth`: A(Dell, user1 OK, user2 없음) + B(HPE, user1 없음, rf.conf hpe admin 유효). 입력 `"\n"` (권한은 bios.conf `user2_role=Operator`). 기대: A 에 user2 생성, B 에 user1·user2 생성.
  - `TestOfferMixedManualCreatesUser2`: rf.conf 없음, B 는 AUTH_FAIL, `user2_role` 없음. 입력: 권한 답(A·B), `y`, 관리자 ID, 비밀번호. 기대: B 의 user2 가 REJECTED 가 아니라 CREATED, 권한 질문은 B 벤더 "HPE" 로 표시.
  - `TestOfferBlankAdminAsksSkip`: 관리자 ID 빈 입력 → 출력에 `user1 없는 호스트 1대를 건너뛸까요? [y/N]`, `n` 후 다시 ID 입력 받음; `y` 면 `건너뜀: 1대 (남은 조치: bash bios.sh fix)` 출력.
  - `TestOfferRoleAskFailStillManual`: 권한 질문에 잘못된 답 5회 → user2 단계는 건너뛰지만 3단계 관리자 입력 프롬프트가 여전히 나옴.
- [ ] **Step 2: 랩에서 실패 확인** — `labgo.sh 'cd cmd/biostool && go test -run "TestOfferMixed|TestOfferBlankAdmin|TestOfferRoleAskFail" -count=1 .'` → 4개 FAIL.
- [ ] **Step 3: 구현** — `askUser2Roles` 오류 시 `return nil` 대신 u2/fb 목록만 비우고 계속(`:166`); 빈 ID 시 건너뛸지 확인(`:398`); `resolveVendor` + `asked` 키 이전.
- [ ] **Step 4: 통과 확인** — 위 명령 PASS, `go test ./... -count=1` 전체 PASS.
- [ ] **Step 5: 커밋** `fix(HPC/redfish): 계정 추가 혼합 케이스 — user2 권한 미정 거부·빈 관리자 ID·권한 질문 실패 시 중단 수정`

### Task 2: `acctPrompter` 추출 + TUI 구현 + 가려진 입력

**Files:**
- Create: `cmd/biostool/account_prompt.go`, `cmd/biostool/account_prompt_tui.go`
- Modify: `cmd/biostool/account_check.go`, `cmd/biostool/tui_view.go`
- Test: `cmd/biostool/account_prompt_test.go` (새)

**Interfaces:**
```go
type acctPrompter interface {
    Out() io.Writer                                   // 목록·진행 문구 (TUI: 텍스트 화면 버퍼)
    Confirm(q string, defaultYes bool) (bool, error)  // [Y/n] / [y/N]
    Choose(title string, items []string) (int, error) // 권한 선택
    Line(prompt string) (string, error)               // 관리자 ID
    Secret(prompt string) (string, error)             // 관리자 비밀번호 (화면 표시 안 함)
    Progress(title string, fn func()) // TUI: ui.Progress, 터미널: 그냥 실행
}
func newTermPrompter(in *os.File, w io.Writer, stdinOK bool) acctPrompter
func newTUIPrompter(ui *TUI) acctPrompter
func (u *TUI) InputSecret(prompt string) (string, bool) // 입력 글자를 '*' 로 표시, 반환값은 원문
func offerAccountCreateP(rc *runContext, run *checkRun, dryRun, noPrompt bool, pr acctPrompter, o reportOpts) (changed []Target, err error)
```
- 기존 `offerAccountCreate(...)` 시그니처는 남기고 내부에서 `newTermPrompter` 로 `offerAccountCreateP` 를 부른다 (`main.go:227`, `unified_cmd.go:266` 무변경). `changed` = CREATED·PASS_RESET·권한 변경된 호스트 전부(user2 만 만든 호스트 포함).

- [ ] **Step 1: 테스트** — `TestTermPrompterSameOutput`: Task 1 혼합 시나리오를 `offerAccountCreate` 로 돌린 출력이 리팩터 전 골든과 같다(골든은 Step 0 에서 현재 코드로 생성해 `testdata/offer_mixed.golden`). `TestTUIInputSecretNoEcho`: 가짜 tty 로 `InputSecret` 에 "abc\r" → 반환 "abc", 렌더 버퍼에 "abc" 없음, "***" 있음. `TestOfferReturnsChangedIncludesUser2Only`: user2 만 만든 호스트도 `changed` 에 있음.
- [ ] **Step 2: 실패 확인** (랩).
- [ ] **Step 3: 구현.** 질문 문구는 그대로 옮긴다.
- [ ] **Step 4: 전체 테스트 PASS.**
- [ ] **Step 5: 커밋** `refactor(HPC/redfish): 계정 추가 질문을 acctPrompter 뒤로 + TUI 가려진 입력`

### Task 3: TUI 안 계정 단계 · 재점검 · 결과 갱신 · 경로 출력

**Files:**
- Modify: `cmd/biostool/tui_flow.go`, `cmd/biostool/account_check.go`
- Test: `cmd/biostool/tui_account_test.go` (새)

**Interfaces:**
- Consumes: `offerAccountCreateP`, `newTUIPrompter` (Task 2), `(*biosFlow).recheckHostsFor(idx []int, profileOnly bool)` (기존 `tui_flow.go:1233`).
- Produces: `func (f *biosFlow) accountStep() (savedPaths []string)` — `run()` 이 끝난 뒤 **TUI 를 닫기 전에** 호출. `runAll` 의 `offerAccountCreate` 호출(`:113-118`) 제거. `func replaceRunResults(dir string, merged []*hostCheck) ([]string, error)` — 원래 결과 폴더의 result.tsv·ok.txt·fail.tsv·profile CSV 를 `<이름>_before.<확장자>` 로 옮기고 합친 결과로 다시 쓴다.
- 비TUI 경로의 `recheckCreated` 도 `changed` 전체를 재점검하고 `replaceRunResults` 로 원래 결과를 갱신(D14).

- [ ] **Step 1: 테스트** — `TestTUIAccountStepRechecksAllChanged`: mock 2대(A user2 없음, B rf.conf fallback), 스크립트된 키 입력 → 재점검 대상에 A·B 둘 다, 결과 탭 카운트가 OK 2. `TestReplaceRunResultsKeepsBefore`: 결과 폴더에 `result.tsv_before`… 대신 `result_before.tsv` 생기고 새 `result.tsv` 에 재점검 행 반영, 0600. `TestRunAllPrintsSavedPaths`: TUI 닫힌 뒤 out 에 `결과 저장: <경로>` 와 `계정 결과: <account_result.tsv 경로>` 줄.
- [ ] **Step 2: 실패 확인.**
- [ ] **Step 3: 구현.**
- [ ] **Step 4: 전체 PASS + 랩 pty 수동 확인** (`script -qc 'bin/biostool bios ...'` 로 mock 2대, 계정 질문이 TUI 화면에 뜨는지, 닫힌 뒤 경로 출력).
- [ ] **Step 5: 커밋** `feat(HPC/redfish): 계정 추가·재점검을 TUI 안에서 + 바뀐 호스트 전부 재점검해 원래 결과 갱신`

---

## Part B — cron 점검

### Task 4: 상태 파일과 예정 판정

**Files:**
- Create: `cmd/biostool/account_state.go`
- Test: `cmd/biostool/account_state_test.go`

**Interfaces:**
```go
type acctState struct {
    Host      string // 정규화 키: strings.ToLower(strings.TrimSpace(Target.Input))
    Checked   string // "2026-12-18" (빈 값 = 확인 안 됨)
    Result    string // OK / 통신불가 / user1없음 / user2없음 / 권한다름 / 로그인실패 / 확인불가
    FixFails  int
    Muted     bool   // 제안 중지 (D8)
}
func loadAcctState(path string) (map[string]*acctState, error) // 없으면 빈 맵
func saveAcctState(path string, m map[string]*acctState) error  // tmp+rename, 0600, 디렉토리 0700, 키 정렬
func dueTargets(ts []Target, m map[string]*acctState, today time.Time, cycleDays int) []Target
```
- 파일 형식: 탭 구분 `host checked result fixfails muted`, 첫 줄 `# biostool account state v1`.
- `dueTargets`: 중복 제거, 상태 없음 또는 `Checked==""` 또는 `today` 날짜 − Checked 날짜 ≥ 30일. 정렬: 확인 안 됨 → Checked 오래된 순. `cycleDays` 기본 30.
- 결과 기록 규칙(D10): 통신불가는 Checked 를 바꾸지 않음, 나머지는 오늘 날짜.

- [ ] **Step 1: 테스트** — `TestDueNewAndExpired` (12-18 기준: 11-18 확인분 예정, 11-19 확인분 아님, 상태 없는 호스트 예정, 순서 확인), `TestDueCalendarNotTimestamp` (11-18 23:59 확인 → 12-18 00:00 에 예정), `TestDueDedupInputs` (" Host1 " 과 "host1" 이 한 번), `TestStateSavePartialAtomic` (저장 중 tmp 만 남으면 원본 그대로 로드), `TestStateKeepsRemovedHosts` (리스트에 없는 호스트 행 저장 후에도 유지), `TestStateUnreachableKeepsDate`.
- [ ] **Step 2: 실패 확인.** **Step 3: 구현.** **Step 4: PASS.**
- [ ] **Step 5: 커밋** `feat(HPC/redfish): account 상태 파일·월 주기 예정 판정`

### Task 5: `account verify -cron` 모드

**Files:**
- Create: `cmd/biostool/account_cron.go`, `cmd/biostool/account_load_linux.go`, `cmd/biostool/account_load_other.go`
- Modify: `cmd/biostool/account.go` (`-cron`, `-cron-line`, `-window`, `-from` 플래그 등록), `account_verify.sh`
- Test: `cmd/biostool/account_cron_test.go`

**Interfaces:**
```go
type cronOpts struct {
    Dir        string           // 툴 폴더 (로그·todo·state 위치)
    Now        func() time.Time // 테스트 주입
    WindowEnd  string           // "08:00"; 새 시작 마감 = WindowEnd-5분, 목표 종료 = WindowEnd-30분
    MinJ, MaxJ int              // 5, 30
    Probe      func(Target) []*acctHost // 기본 env.probeVerify, 테스트 주입
}
type cronSummary struct{ Due, Done, Abnormal, Unfinished int; CPUAvg, CPUPeak float64; MemAvgMB, MemPeakMB float64; Start, End time.Time }
func runAccountCron(rc *runContext, env *acctEnv, o cronOpts) (cronSummary, error)
func acctCronLock(dir string) (release func(), ok bool, err error) // dir/state/account_cron.lock, O_EXCL + PID, PID 죽었으면 회수
func sampleLoad() (cpuSec float64, rssMB float64) // linux: /proc/self/stat utime+stime, /proc/self/status VmRSS; other: 0,0
func classifyVerify(g []*acctHost) string // 5종 상태 또는 "OK"
```
- 동시 수: 매 60초 `need = 남은 예정 ÷ (목표 종료까지 초 ÷ 실측 호스트당 초)`, `[MinJ,MaxJ]` 로 자름. 첫 1분은 MinJ. 구현은 고정 30 고루틴 풀 + 세마포어 크기 조정.
- cron 모드: `rc.Conf.Timeout=10s`, `Retries=1`, 표준입력 열지 않음, 쓰기 함수 호출 0 (테스트로 mock 쓰기 요청 0 확인).
- 상태는 100대마다·종료 시 `saveAcctState`. 부하는 5초마다 샘플, CPU% = Δcpu/Δwall×100.
- `mgmt_account.log` 이어 쓰기 형식:
  ```
  === 2026-12-19 00:00:01 ~ 06:42:10  예정 70000 / 완료 70000 / 정상 외 812 / 미완료 0
      부하: CPU 평균 3.2% 최대 11.0% · 메모리 평균 48MB 최대 61MB · 동시 5~30
  2026-12-19 00:03:12  host123  10.1.2.3  통신불가    connect timeout
  2026-12-19 00:05:40  host456  10.1.2.9  user2없음   -
  ```
- `mgmt_account_todo.txt` 재작성: `# 조치 필요 (bash bios.sh fix)` + 탭 구분 `host ip 상태 detail`, 상태 파일 전체 기준(오늘 안 본 호스트의 이전 이상도 유지, 정상 확인되면 빠짐, Muted 는 `#muted` 주석 줄로).
- `-cron-line`: `0 0 * * * cd <절대경로> && bash account_verify.sh -cron >/dev/null 2>&1` 출력만.
- `-from <파일>`: todo/hold 파일의 첫 열을 대상으로 (`#` 줄·빈 줄 무시, user.txt 에 없는 호스트도 허용).

- [ ] **Step 1: 테스트** (가짜 Now·Probe, 7만 대는 Probe 가 즉시 반환)
  - `TestCronOnlyDueHosts`: 상태에 어제 확인 5대 + 신규 3대 → Probe 3회.
  - `TestCronStopsAt0755`: Now 가 07:55 를 넘기면 새 시작 0, `Unfinished` = 남은 수, 로그에 `미완료 N`.
  - `TestCronHighUnreachableFinishesOrStops`: 7만 대 중 30% Probe 가 10초 걸림(가짜 시계) → 동시 수가 30 까지 오르고 07:55 이전 종료 또는 미완료 기록.
  - `TestCronCancelKeepsDoneHosts`: 중간 취소 → 완료분 Checked 저장.
  - `TestCronNoWritesNoStdin`: mockbmc 3대(user2 없음 포함) → mock 의 PATCH/POST 계정 요청 0, stdin 미사용.
  - `TestCronLockSecondExits`, `TestCronStaleLockReclaimed`.
  - `TestCronLogFormatAndLoad`: log 에 요약줄·`부하: CPU 평균 … 최대 …`·상태 5종 문자열, todo 에 통신불가 없음, 파일 0600.
  - `TestCronLineOutput`, `TestVerifyFromTodo`.
- [ ] **Step 2: 실패 확인.** **Step 3: 구현.** `account_verify.sh` 는 `-cron` 일 때 bios.conf·키 검사 실패를 `mgmt_account.log` 에 한 줄 남기고 종료코드 1.
- [ ] **Step 4: PASS + 랩 확인** — mock 200대(10% 통신불가 포트) 로 `bash account_verify.sh -cron` 실제 실행, log·todo·state 확인, 두 번째 실행은 예정 0(통신불가만 재시도).
- [ ] **Step 5: 커밋** `feat(HPC/redfish): account verify -cron — 00~08시 월 주기 읽기 전용 점검, 관리망 계정 로그·todo·부하 기록`

---

## Part C — 조치 오케스트레이션

### Task 6: `account fix` 케이스별 조치 + user1 비밀번호 재설정 + 보류 로그

**Files:**
- Create: `cmd/biostool/account_fix.go`
- Modify: `cmd/biostool/account.go` (`fix` 동작 등록, `-y`)
- Test: `cmd/biostool/account_fix_test.go`

**Interfaces:**
```go
func runAccountFix(rc *runContext, env *acctEnv, af *accountFlags, dir string, pr acctPrompter) (fixResult, error)
type fixResult struct{ Rows []fixRow } // host ip 케이스 조치 결과 detail
func (e *acctEnv) resetUser1Pass(h *acctHost) // rf.conf 벤더 admin 세션 → user1 {"Password"} = pass.enc → user1 로그인 1회 확인, Op="reset1"
```
- 흐름: todo + `mgmt_account_hold.txt` 읽기 → Muted 제외 → 현재 상태 재확인(probeVerify, 읽기 전용) → 케이스 분류 후 목록:
  1. `user1없음` → rf.conf/수동 관리자로 user1+user2 생성 (기존 `newCreateHosts`/`manualCreate`)
  2. `user2없음`·`권한다름` → user1 세션으로 user2 생성/권한 변경 (기존 경로)
  3. `user2 로그인실패` → `resetUser2Pass`
  4. `user1 로그인실패` → **별도 질문** `user1 비밀번호를 rf.conf 벤더 관리자 계정으로 pass.enc 값에 맞춥니다. 진행할까요? [y/N]` — N 이면 그 호스트를 `mgmt_account_hold.txt` 에 기록.
  5. `통신불가` → 조치 없음, 결과표에만.
- 1~3 은 목록 보여 주고 한 번 `[y/N]` (D9), `-y` 면 묻지 않음(4 도 `-y` 면 진행).
- 결과 반영: 성공 호스트는 상태 파일 Checked=오늘·Result=OK·FixFails=0, todo·hold 에서 제거. 실패는 FixFails++.
- 최종 결과표 (가독성): 케이스별 묶음, 색(OK 초록·실패 빨강·보류 노랑), 열 `호스트 IP 케이스 조치 결과 사유`, 끝에 `성공 N / 실패 N / 보류 N / 통신불가 N` 와 `account_fix_<시각>.tsv` 경로. 비밀번호 없음.

- [ ] **Step 1: 테스트** — `TestFixCasesGrouped` (mock 5대 각 케이스 → 목록 묶음), `TestFixUser1ResetSeparateAsk` (`y`(1~3) + `n`(4) → 4 는 hold 파일에, user1 비밀번호 그대로), `TestFixUser1ResetYes` (rf.conf hpe admin 으로 재설정 후 user1 로그인 OK, PATCH 바디 `{"Password"}` 만), `TestFixSuccessUpdatesState` (todo 에서 빠지고 state OK), `TestFixResultTableReadable` (요약줄·tsv 0600·비밀번호 문자열 없음), `TestFixReadsDirtyTodo`.
- [ ] **Step 2: 실패 확인.** **Step 3: 구현.** **Step 4: PASS.**
- [ ] **Step 5: 커밋** `feat(HPC/redfish): account fix — todo·보류 로그 케이스별 조치, user1 재설정은 따로 확인`

### Task 7: 재실행 규칙 · 2회 실패 제안 중지 · `account_fix_crontab.sh`

**Files:**
- Modify: `cmd/biostool/account_fix.go`, `bios.sh`
- Create: `account_fix_crontab.sh`
- Test: `cmd/biostool/account_fix_test.go`

**Interfaces:**
- `runAccountFix` 끝: 실패 0 이면 "다시 실행할까요" 묻지 않고 종료(hold 비움). 실패 ≥1 이면 `실패 N대만 다시 조치할까요? [y/N]` → y 면 **실패 대상만** 같은 흐름 반복.
- FixFails ≥ 2 인 호스트가 있으면 `다음 호스트는 조치에 2번 이상 실패했습니다. 더 이상 묻지 않을까요? [y/N]` → y 면 호스트별 수동 조치 방법 출력(케이스별 고정 문구: BMC 웹 접속 → 사용자 메뉴 → 계정명·권한·비밀번호 확인, 벤더 기본 admin 으로 로그인 등) 후 Muted=true. Muted 는 다음 cron 점검에서 OK 면 false·FixFails=0.
- `account_fix_crontab.sh`: 래퍼 공통 검사(bios.conf, user/pass.enc/key.bin, user2·pass2.enc, rf.conf 없으면 경고) → todo·hold 둘 다 없거나 비었으면 `조치할 호스트가 없습니다 (mgmt_account.log 확인)` 종료 0 → 있으면 hold 가 있을 때 `보류된 user1 비밀번호 조치 N대가 있습니다` 안내 후 `exec "$BIN" account fix "$@"`. `bios.sh` 에 `fix) shift; exec bash "$script_dir/account_fix_crontab.sh" "$@" ;;` 와 도움말.

- [ ] **Step 1: 테스트** — `TestFixAllOkNoRerunAsk`, `TestFixRetryOnlyFailed` (두 번째 라운드 Probe 대상이 실패 호스트만), `TestFixMuteAfterTwoFails` (FixFails=2 → 질문, y → 출력에 `수동 조치` 블록, state Muted, 다음 실행 목록에서 빠짐), `TestCronUnmutesOnOK` (Task 5 cron 이 OK 확인 → Muted false). bash: 랩에서 `bash account_fix_crontab.sh` 빈 todo → 안내 종료 0.
- [ ] **Step 2: 실패 확인.** **Step 3: 구현.** **Step 4: PASS.**
- [ ] **Step 5: 커밋** `feat(HPC/redfish): account_fix_crontab.sh·bios.sh fix — 실패 대상만 재조치, 2회 실패 시 제안 중지`

---

### Task 8: 문서 · 바이너리 · 종단 확인 · push

**Files:** README.md(2.12 에 cron·fix 절), 사용법.txt, ACCOUNT_SPEC.md(§9 cron, §10 fix), ARCHITECTURE.md, CHANGELOG.md(2026-12-18 항목에 추가), `bin/biostool`, `bin/biostool_os6`.

- [ ] **Step 1:** 랩 `go vet ./... && go test ./... -count=1` (go1.26.5) PASS, go1.20.14 `go build` 성공.
- [ ] **Step 2: 종단 (mock):** ① TUI 혼합 케이스(A user2 없음 + B user1 없음, rf.conf 없음) pty 로 — 계정 질문이 TUI 안, B 의 user1·user2 CREATED, 재점검 OK 2, 닫힌 뒤 경로 출력. ② cron 200대 실행 → log·todo. ③ `bash bios.sh fix` → 케이스별 조치, user1 재설정 N → hold, 재실행 시 hold 제안, 실패 2회 → 제안 중지. 각 출력은 README 예시로 반영.
- [ ] **Step 3:** os8·os6 바이너리 재빌드, sha256 기록.
- [ ] **Step 4: 커밋·push** — `git fetch` → bios-collect ff 확인 → 커밋 → 해시 비어 있지 않음 확인 → `git push origin bios-collect`(force 금지).

---

## Self-Review 메모

- 스펙 D1~D14 → Task: D1·D10 T4, D2·D3·D4·D5·D6·D11 T5, D7·D9 T6·T7, D8 T6·T7, D13 T1, D14 T2·T3, D12 전체.
- 이름 일관: `acctPrompter`, `offerAccountCreateP`, `runAccountCron`, `runAccountFix`, `loadAcctState/saveAcctState/dueTargets`, `resetUser1Pass` — Task 간 동일.
- 열린 위험: 30 동시가 극단적 통신불가 비율에서 부족할 수 있음 → 07:55 정지 + 미완료 이월로 처리(Review Focus 1).
