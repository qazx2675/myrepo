# 공용 계정 2개(user1·user2) 접근 확인 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 대상 서버마다 bios.conf 의 1순위 계정(user1)과 두 번째 계정(user2)으로 실제 로그인되는지 확인하고, 접근 안 되는 서버는 목록을 보여 준 뒤 `[y/N]` 으로 물어 만들거나(없음) 비밀번호를 재설정(있지만 로그인 실패)한다.

**Architecture:** 기존 `biostool account` 에 `verify` 동작을 더한다. 점검은 기존 `probeCreateAll`(user1 로그인 → 안 되면 rf.conf 2순위, 같은 세션으로 계정 목록)을 그대로 쓰고, user2 가 목록에 있으면 `verifyLogin` 으로 user2 로그인을 1회 시도한다. 생성은 기존 `createHosts`/`manualCreate`, 재설정은 user1 세션의 `AccountPatch {"Password"}` 를 쓴다. 점검(`bios check`) 끝 계정 단계에도 같은 user2 로그인 확인 + 재설정 질문을 붙인다.

**Tech Stack:** Go 표준 라이브러리만 (go.mod 1.20, os8 go1.26.5 / os6 go1.20.14 빌드), bash 래퍼, `internal/mockbmc` 로 테스트.

**Spec:** 이 문서의 「인터뷰 결정」 절 (2026-12-18 인터뷰) + 기존 `ACCOUNT_SPEC.md`.

## 인터뷰 결정 (2026-12-18)

| 항목 | 결정 |
|---|---|
| 실행 형태 | 새 명령 `bash bios.sh access` (= `bin/biostool account verify`) **와** 점검 끝(`bios check`) 둘 다 |
| user1 로그인 실패 | 기존 방식 재사용: rf.conf 2순위로 user1·user2 생성, rf.conf 도 거부(AUTH_FAIL)면 관리자 ID/비밀번호 직접 입력(최대 3회, `manualCreate`) |
| user2 있음 + 로그인 실패 | 먼저 보고(목록·결과 파일), 그다음 "1순위 계정으로 user2 비밀번호를 pass2.enc 값으로 재설정할까요?" `[y/N]` |
| user2 없음 | 기존 생성 경로(1순위 세션으로 user2 만 생성) |
| y/n 방식 | 대상 목록을 보여 주고 한 번에, **기본 N** (빈 입력·n·비터미널 = 아무것도 안 함) |

이전 결정과 달라지는 점: 2026-10-20 에는 "user2 는 로그인 시도 안 함(존재만 목록으로 확인)" 이었으나, 이번 요청으로 **user2 로그인을 호스트당 1회** 시도한다. 점검 끝 기존 생성 질문(`[Y/n]`)은 그대로 두고, 새로 붙는 재설정 질문만 `[y/N]` 이다.

## Global Constraints

- Go 표준 라이브러리만. go1.20 에서 컴파일되어야 함(os6 바이너리).
- 비밀번호(pass.enc·pass2.enc·직접 입력)는 화면·로그·결과 파일·에러 메시지·argv 에 절대 남기지 않는다. `c.AddSecret` 로 등록.
- 로그인 시도: user2 는 호스트당 **1회**(재시도 0, `verifyLogin`), 재설정 후 검증 1회. 실패해도 다시 시도하지 않음(계정 잠금).
- 쓰기 허용목록(`checkAccountPatchBody`)은 바꾸지 않는다 — 재설정은 이미 허용된 `{"Password": ...}` 만 보낸다. `Enabled` 변경·잠금 해제는 하지 않는다.
- Cisco XML(UCSM/CIMC XML) 대상(`Target.XML`)은 확인·생성 대상에서 뺀다(점검 끝 계정 단계와 같음).
- 화면 문구·문서는 한글. 결과 파일은 0600.
- 상태 문자열(대문자) 은 아래 Task 1 의 상수만 쓴다.

## Review Focus

1. **user2 로그인 통신 오류(타임아웃·TLS)** → 실패(LOGIN_FAIL)로 세지 말고 `LOGIN_UNKNOWN`, 재설정 대상에서 제외. (Task 1 테스트 `TestVerifyUser2LoginUnknownOnNetErr`)
2. **user1 은 2순위로만 붙고 user2 는 있음** → user2 로그인은 시도·보고하되, 재설정은 user1 세션이 필요하므로 대상에서 빼고 "1순위 계정을 만든 뒤 다시 실행" 안내. (Task 3 `TestRunVerifyFallbackHostUser2FailNotReset`)
3. **bios.conf 에 user2 없음** → `account verify` 는 오류(종료 1)와 `user2=`·`bash encrypt.sh 2` 안내. 점검 끝은 아무것도 안 함. (Task 3 `TestRunVerifyRequiresUser2`)
4. **비터미널 stdin / `-no-prompt`** → 묻지 않고 아무것도 쓰지 않음(기본 N). (Task 3 `TestRunVerifyDefaultNo`)
5. **비활성·잠긴 user2** → 비밀번호 PATCH 는 성공해도 로그인 실패 → `RESET_FAIL` + "비활성·잠금일 수 있음, BMC 에서 확인" (롤백 없음: 옛 비밀번호는 원래 안 되던 값). 이름이 대소문자만 다른 계정(`findAccountExact` 없음)은 재설정하지 않음. (Task 2 `TestResetUser2DisabledStillFails`, `TestResetUser2CaseMismatchSkips`)

---

## 파일 구조

| 파일 | 역할 |
|---|---|
| Create `cmd/biostool/account_verify.go` | 상태 상수, `probeVerify`, `resetUser2Pass`, `runAccountVerify`, 결과표·결과 파일 |
| Create `cmd/biostool/account_verify_test.go` | Task 1~3 테스트 |
| Modify `cmd/biostool/account.go` | `acctHost.Login` 필드, `accountFlags.defaultNo`, `confirmCreate` 기본값, `cmdAccount` 의 `verify` 분기·사용법 |
| Modify `cmd/biostool/account_check.go` | 점검 끝 user2 로그인 확인 + 재설정 질문 (Task 4) |
| Create `cmd/biostool/account_check_verify_test.go` | Task 4 테스트 |
| Create `account_verify.sh` | bash 래퍼 (`account_create.sh` 와 같은 구조) |
| Modify `bios.sh` | `access)` 하위 명령 |
| Modify `README.md`, `CHANGELOG.md`, `사용법.txt`, `ACCOUNT_SPEC.md`(8절), `ARCHITECTURE.md` | 문서 |
| Modify `bin/biostool`, `bin/biostool_os6` | 재빌드 |

모든 경로는 `.claude/HPC/redfish/` 기준.

---

### Task 1: user2 로그인 확인 (`probeVerify`)

**Files:**
- Create: `cmd/biostool/account_verify.go`
- Modify: `cmd/biostool/account.go` (`acctHost` 에 필드 추가)
- Test: `cmd/biostool/account_verify_test.go`

**Interfaces:**
- Consumes: `(*acctEnv).probeCreateAll(t Target) []*acctHost`, `(*acctEnv).verifyLogin(t Target, user, pass string) error`, `errStatus(err) (string, ...)`, `errBrief(err) string`, 테스트 헬퍼 `acctMock`, `acctEnvFor`, `acctTarget`, `twoSpecs`.
- Produces:
  - `acctHost.Login string` — user2 칸의 로그인 확인 결과 (`""` = 시도 안 함).
  - 상수: `acctLoginOK = "LOGIN_OK"`, `acctLoginFail = "LOGIN_FAIL"`, `acctLoginUnknown = "LOGIN_UNKNOWN"`, `acctPassReset = "PASS_RESET"`, `acctWouldReset = "WOULD_RESET"`, `acctResetFail = "RESET_FAIL"`.
  - `func (e *acctEnv) probeVerify(t Target) []*acctHost` — `probeCreateAll` 결과에서 user2 칸(`[1]`)의 Status 가 `acctPresent` 또는 `acctNeedRoleUpdate` 면 `verifyLogin(t, spec.User, spec.Pass)` 1회 → `Login` 에 OK / FAIL(errStatus==StatusAuthFail) / UNKNOWN(그 밖, Detail 에 errBrief). user2 가 설정에 없으면(`len(specs)==1`) `probeCreateAll` 과 같음.

- [ ] **Step 1: 실패하는 테스트 작성** (`account_verify_test.go`)

```go
func TestVerifyUser2LoginOK(t *testing.T)            // mock 에 user1·user2(맞는 비번) → hs[0].Status==acctPrimaryOK, hs[1].Login==acctLoginOK
func TestVerifyUser2LoginFail(t *testing.T)          // mock user2 비번 다름 → hs[1].Status==acctPresent, hs[1].Login==acctLoginFail
func TestVerifyUser2Missing(t *testing.T)            // mock 에 user2 없음 → hs[1].Status==acctNeedCreate, hs[1].Login==""
func TestVerifyUser2LoginUnknownOnNetErr(t *testing.T) // 목록 GET 뒤 서버 닫기 → hs[1].Login==acctLoginUnknown, Detail 비지 않음
func TestVerifyUser2TriedOnce(t *testing.T)          // user2 비번 다름 → mock 의 user2 로그인 시도 수 == 1
```

- [ ] **Step 2: 실패 확인** — 랩 .58 에서 `cd /root/rf-verify/.claude/HPC/redfish && /opt/go1.26.5/bin/go test ./cmd/biostool -run 'TestVerifyUser2' -count=1` → `undefined: acctLoginOK` 등으로 FAIL.
- [ ] **Step 3: 구현** — 위 Produces 대로. 상수는 `account.go` 상태 블록 옆이 아니라 `account_verify.go` 에 둔다. (Step 1 의 "시도 수"를 mock 이 세지 못하면 `internal/mockbmc/accounts.go` 에 로그인 실패 카운터 `LoginFails(user string) int` 를 추가.)
- [ ] **Step 4: 통과 확인** — 같은 명령 → PASS. `go vet ./...` 깨끗.
- [ ] **Step 5: 커밋** — `feat(HPC/redfish): user2 실제 로그인 확인(probeVerify)`

### Task 2: user2 비밀번호 재설정 (`resetUser2Pass`)

**Files:**
- Modify: `cmd/biostool/account_verify.go`
- Test: `cmd/biostool/account_verify_test.go`

**Interfaces:**
- Consumes: `NewClient`, `e.opts(t, user, pass, ModeAccount, e.conf.Retries)`, `accountsCollection`, `listAccounts`, `findAccountExact`, `c.AllowAccountTarget`, `c.AccountPatch(path, map[string]interface{}{"Password": p})`, `e.verifyLogin`, `writeBrief`, `lightInfo`.
- Produces: `func (e *acctEnv) resetUser2Pass(h *acctHost)` — `h` 는 user2 칸(`h.spec` = user2 spec). 동작:
  1. user1(`e.conf.User`, `e.password`)로 `ModeAccount` 로그인. 실패 → `h.setErr(err)`, Detail "1순위 계정으로 로그인되지 않아 재설정하지 않음".
  2. `AddSecret(e.password)`, `AddSecret(spec.Pass)`. 목록에서 `findAccountExact(ms, spec.User)`; nil → `Status=acctNoAccount`, Detail "이름이 정확히 같은 계정이 없음 — 재설정하지 않음".
  3. `e.dryRun` → `Status=acctWouldReset`, `Method="PATCH "+path`, Detail `PATCH <path> {"Password":"*****"}`.
  4. PATCH `{"Password": spec.Pass}`. 2xx 인데 응답 중단 → `acctVerifyUnknown`. 거부 → `acctRejected` + writeBrief.
  5. `verifyLogin(t, spec.User, spec.Pass)` 1회: nil → `acctPassReset`; AUTH_FAIL → `acctResetFail` + Detail "재설정했으나 로그인 실패 — 계정이 비활성·잠금일 수 있음, BMC 에서 확인 (옛 비밀번호는 원래 안 되던 값이라 되돌리지 않음)"; 그 밖 → `acctVerifyUnknown`.
  `h.Op = "reset"`, `h.Rollback = "-"`.

- [ ] **Step 1: 실패하는 테스트**

```go
func TestResetUser2Success(t *testing.T)        // user2 비번 다름 → Status==acctPassReset, mock 계정 Password==pass2
func TestResetUser2DryRun(t *testing.T)         // dryRun → Status==acctWouldReset, mock 비번 그대로
func TestResetUser2DisabledStillFails(t *testing.T) // mock user2 Enabled=false → Status==acctResetFail, Detail 에 "비활성"
func TestResetUser2CaseMismatchSkips(t *testing.T)  // mock 이름 "OPERATOR1", spec "operator1" → Status==acctNoAccount, PATCH 없음
func TestResetUser2NoSecretInDetail(t *testing.T)   // 모든 경우 Detail/Method 에 pass2 문자열 없음
```

- [ ] **Step 2: 실패 확인** — `go test ./cmd/biostool -run TestResetUser2 -count=1` → FAIL.
- [ ] **Step 3: 구현** — `changeOnHost` 와 같은 순서(로그인 → 목록 → AllowAccountTarget → AccountPatch → 검증)를 따르되 되돌리기 없음.
- [ ] **Step 4: 통과 확인** → PASS.
- [ ] **Step 5: 커밋** — `feat(HPC/redfish): user2 비밀번호 재설정(resetUser2Pass)`

### Task 3: `biostool account verify` 명령

**Files:**
- Modify: `cmd/biostool/account_verify.go`, `cmd/biostool/account.go`
- Test: `cmd/biostool/account_verify_test.go`

**Interfaces:**
- Consumes: Task 1·2, `sweepHosts`, `needCreateGroups`, `createWhat`, `printAcctTargets`, `createHosts`, `manualCreate`, `env.askUser2Roles`, `writeAcctResult`, `writeAcctReport`, `printAcctDisclaimer`, `askYesNo`, `stdinIsTerminal`, `msgNonInteractive`.
- Produces:
  - `accountFlags.defaultNo bool` — true 면 `confirmCreate` 가 `[y/N]` 로 묻고 `askYesNo(..., false)`. 기존 호출(create·점검 끝)은 false 그대로.
  - `func runAccountVerify(rc *runContext, env *acctEnv, af *accountFlags, dir string, workers int, p painter) error`
  - `func confirmReset(in *os.File, w io.Writer, n int, user2 string, af *accountFlags) (bool, error)` — `[y/N]`, noPrompt/비터미널이면 false.
  - `func writeVerifyResult(dir string, groups [][]*acctHost) (string, error)` → `account_verify.tsv` (0600), 열: `host ip vendor model user1 user2 detail`. user1 칸 값: `OK`(PrimaryOK) / `FALLBACK`(2순위로만) / Status. user2 칸: `OK` / `FAIL` / `MISSING` / `UNKNOWN` / Status.
  - `cmdAccount`: op 허용 `create|change|verify`. verify 는 `rc.Conf.User2 == ""` 면 `errors.New("bios.conf 에 user2 가 없습니다 — user2= 를 적고 bash encrypt.sh 2 로 pass2.enc 를 만드십시오")`. `newAcctEnv` 사용. `af.defaultNo = true`. `-ucsm` 과 함께 쓰면 오류.
- `runAccountVerify` 순서:
  1. `[1/3] 접근 확인` — `sweepHosts` 로 `probeVerify` (XML 대상은 건너뜀, Status `SKIP_XML` 대신 기존 처리와 같게 목록에서 제외).
  2. 요약 한 줄: `user1 접속 OK %d / 2순위로만 %d / 인증 실패 %d / 그 밖 %d`, `user2 로그인 OK %d / 실패 %d / 없음 %d / 미확인 %d`. 접근 안 되는 호스트 목록(최대 `af.listMax`) 출력. `writeVerifyResult`.
  3. `[2/3] 생성` — `needCreateGroups(groups)` 가 있으면 `askUser2Roles` → `printAcctTargets` → `confirmCreate`(defaultNo) → `createHosts`(2순위 대상은 env, user2-only 대상은 `admin=user1` 복사본, `offerAccountCreate` 의 needU2 처리와 동일). AUTH_FAIL 호스트는 `hostCheck{Target, Status, Detail, authVendor}` 로 바꿔 `manualCreate`.
  4. `[3/3] 재설정` — user1 이 PrimaryOK 이고 user2 `Login==acctLoginFail` 인 칸 목록을 보여 주고 `confirmReset` → 예면 `runAcctPool` 로 `resetUser2Pass`. user1 이 2순위로만 붙은 호스트의 user2 실패는 "1순위 계정을 만든 뒤 bash bios.sh access 를 다시 실행" 안내만.
  5. 결과: `writeAcctReport` + `writeAcctResult`(생성·재설정 칸) + `printAcctDisclaimer(w, "create", dryRun)`.

- [ ] **Step 1: 실패하는 테스트**

```go
func TestRunVerifyRequiresUser2(t *testing.T)     // cmdAccount([]string{"verify", ...}) user2 없는 conf → err 에 "user2" 포함
func TestRunVerifyAllOK(t *testing.T)             // 두 계정 다 됨 → 질문 출력 없음, account_verify.tsv 에 "OK\tOK"
func TestRunVerifyDefaultNo(t *testing.T)         // user2 비번 다름 + stdin "\n" (-stdin-ok) → mock 비번 그대로, 출력에 "[y/N]"
func TestRunVerifyResetOnYes(t *testing.T)        // stdin "y\n" → 그 호스트 PASS_RESET, account_result.tsv 에 reset 행
func TestRunVerifyCreateMissingUser2OnYes(t *testing.T) // user2 없음 + "y\n" → CREATED
func TestRunVerifyFallbackHostUser2FailNotReset(t *testing.T) // user1 없음(2순위만)·user2 비번 다름 → 재설정 질문 대상 0, 안내 문구 출력
func TestConfirmCreateDefaultNo(t *testing.T)     // af.defaultNo=true, 입력 "\n" → false; 기존 TestOfferAccountCreateDefaultYes 는 그대로 통과
```

- [ ] **Step 2: 실패 확인** — `go test ./cmd/biostool -run 'TestRunVerify|TestConfirmCreateDefaultNo' -count=1` → FAIL.
- [ ] **Step 3: 구현** — 위 Produces/순서대로. `accountUsage` 에 verify 설명 2줄 추가.
- [ ] **Step 4: 통과 확인** — 위 + 전체 `go test ./... -count=1` PASS (기존 테스트 회귀 없음).
- [ ] **Step 5: 커밋** — `feat(HPC/redfish): account verify — user1·user2 접근 확인 후 [y/N] 생성·재설정`

### Task 4: 점검 끝(`bios check`) 통합

**Files:**
- Modify: `cmd/biostool/account_check.go`
- Test: `cmd/biostool/account_check_verify_test.go`

**Interfaces:**
- Consumes: `offerAccountCreate`, `hostCheck.user2`, `newAcctEnv`, Task 1 `verifyLogin`, Task 2 `resetUser2Pass`, Task 3 `confirmReset`, 테스트 헬퍼 `withUser2`, `feedStdin`.
- Produces: `func verifyUser2Logins(env *acctEnv, hs []*hostCheck, workers int) []*acctHost` — `h.Status=="" && h.CredSource==credPrimary && h.user2==acctPresent` 인 호스트마다 user2 로그인 1회, `Login==acctLoginFail` 인 user2 칸만 돌려줌(UNKNOWN 은 경고 한 줄만).
- 변경: `offerAccountCreate` 에서 `rc.Conf.User2 != ""` 이면 env 를 앞에서 한 번 만들고(실패 시 기존처럼 안내 후 return), 기존 1·2·3 단계 **뒤에** 4단계를 실행: 실패 목록 노란색 출력(최대 10, `account_user2_loginfail.txt` 0600 기록) → dryRun 이면 `WOULD_RESET` 계획만 → 아니면 `confirmReset`(`[y/N]`) → `resetUser2Pass` → `writeAcctReport`, `done` 에 추가. 재설정만 한 호스트는 재점검(`recheckCreated`) 대상이 아님(1순위 계정 변화 없음). `ProbeUser2` 가 꺼진 실행(-auto)은 h.user2 가 비어 자연히 건너뜀.

- [ ] **Step 1: 실패하는 테스트**

```go
func TestOfferAccountUser2LoginFailAsksResetDefaultNo(t *testing.T) // user2 비번 다름, stdin "\n" → 출력에 "[y/N]", mock 비번 그대로
func TestOfferAccountUser2LoginFailResetYes(t *testing.T)          // stdin "y\n" → PASS_RESET, account_user2_loginfail.txt 존재(0600)
func TestOfferAccountUser2LoginOKNoQuestion(t *testing.T)          // user2 정상 → 재설정 질문 없음
```

- [ ] **Step 2: 실패 확인** — `go test ./cmd/biostool -run TestOfferAccountUser2Login -count=1` → FAIL.
- [ ] **Step 3: 구현.**
- [ ] **Step 4: 통과 확인** — 위 + 전체 `go test ./... -count=1` PASS (기존 `TestOfferAccountCreate*` 회귀 없음).
- [ ] **Step 5: 커밋** — `feat(HPC/redfish): 점검 끝 user2 로그인 확인 + [y/N] 비밀번호 재설정`

### Task 5: bash 래퍼·bios.sh·문서·바이너리

**Files:**
- Create: `account_verify.sh`
- Modify: `bios.sh`, `README.md`, `CHANGELOG.md`, `사용법.txt`, `ACCOUNT_SPEC.md`, `ARCHITECTURE.md`, `bin/biostool`, `bin/biostool_os6`

- [ ] **Step 1: `account_verify.sh`** — `account_create.sh` 와 같은 구조(usage, `select_bin`, `opt_val`, 필요한 파일 확인 + **pass2.enc 확인**, rf.conf 는 없어도 경고만 — 없으면 user1 실패 호스트는 보고·수동 입력만), 마지막 `exec "$BIN" account verify "${args[@]}"`. `bash -n account_verify.sh` 통과.
- [ ] **Step 2: `bios.sh`** — `access) shift; exec bash "$script_dir/account_verify.sh" "$@" ;;` 를 `account)` 줄 아래에 추가, 도움말 목록에 `access  공용 계정 2개(user1·user2) 접근 확인 → [y/N] 생성·재설정` 추가.
- [ ] **Step 3: 문서** — README 계정 절에 실제 프롬프트/출력 예시(Task 6 랩 실행 결과를 그대로 붙임), 사용법.txt(`# 계정 2개 접근 확인` 주석 + `bash bios.sh access`, `bash bios.sh access -dry-run`), ACCOUNT_SPEC.md 「8. 접근 확인(2026-12-18)」에 인터뷰 결정 표 요약, ARCHITECTURE.md 계정 흐름에 verify 추가, CHANGELOG 새 항목.
- [ ] **Step 4: 재빌드** — 랩 .58: os8 `/opt/go1.26.5/bin/go build -o bin/biostool ./cmd/biostool`, os6 `/root/go/pkg/mod/golang.org/toolchain@v0.0.1-go1.20.14.linux-amd64/bin/go build -o bin/biostool_os6 ./cmd/biostool` (최근 redfish 커밋 관례대로 둘 다). `sha256sum bin/biostool bin/biostool_os6` 값을 CHANGELOG 에 반영.
- [ ] **Step 5: 커밋** — `feat(HPC/redfish): bash bios.sh access 래퍼·문서·바이너리 재빌드`

### Task 6: 랩 종합 확인과 반영

- [ ] **Step 1: mock 데모** — 랩 .58 에서 `bash testcase/demo_env.sh start` 후 mock 하나는 user2 비밀번호를 다르게, 하나는 user2 없음, 하나는 user1 없음으로 맞추고 `bash bios.sh access` 실행: 요약 줄 수치, `[y/N]` 두 번(생성·재설정), 빈 입력 → 변화 없음, `y` → CREATED·PASS_RESET, `account_verify.tsv`·`account_result.tsv` 권한 0600 을 확인. `bash bios.sh access -dry-run` 은 BMC 쓰기 0건. 끝나면 `bash testcase/demo_env.sh stop`.
- [ ] **Step 2: 전체 테스트** — `go vet ./... && go test ./... -count=1` (go1.26.5), os6 툴체인으로 `go build ./...` 성공.
- [ ] **Step 3: 반영** — bios-collect 에 커밋 후 fetch·ff 확인, `git push origin bios-collect` (force 금지), 원격 해시 = 로컬 해시 확인.
