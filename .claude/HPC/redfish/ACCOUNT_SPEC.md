# ACCOUNT_SPEC.md — 계정 생성/비밀번호 변경 기능 확정 사양 (인터뷰 2026-10-11)

구현 전 합의 사양입니다. 구현 상태는 CHANGELOG.md 를 확인하십시오. 벤더별 API 근거는 `id_json/<벤더>/SUMMARY.md` 입니다.

## 1. 목적과 형태
- 1순위 공용계정(bios.conf id + pass.enc)이 BMC 에 없을 때 만들고(`create`), 비밀번호를 바꾼다(`change`).
- Go 서브커맨드 `biostool account` + bash 래퍼(`account_create.sh`, `account_change.sh`). Go 표준 라이브러리만 사용.
- `bios_check.sh` 는 계정이 없으면(AUTH_FAIL + 2순위 로그인 가능) "만들려면 account_create.sh" 안내만 한다. 쓰기 경로는 분리한다.

## 2. 확정 결정
| 항목 | 결정 |
|---|---|
| 생성할 id/pw | bios.conf 1순위 id + pass.enc 비밀번호 |
| 생성 호출 권한 | rf.conf 벤더 admin (2순위 계정) |
| y/n 단위 | 점검 후 대상 목록(호스트/벤더/모델/만들 id)을 보여주고 한 번에 y/n |
| 벤더 범위 | 모든 벤더: Dell(iDRAC8/9 빈 슬롯 PATCH, iDRAC10 POST), HPE, Lenovo, Supermicro, Cisco CIMC(Redfish), Cisco UCSM(XML), Cray |
| 권한(Role) | Administrator 고정. 같은 id 가 이미 있으면 생성 생략(덮어쓰기 금지) |
| 기본 동작 | 기본 적용(y 입력 시 실행), `-dry-run` 으로 미리보기 |
| 미확인 방식 | verified=N 이어도 y 로 적용 허용, 경고만 표시 (설정 체크의 verified 거부 규칙과 다름) |
| 검증/실패 | 적용 후 새 계정으로 1회 로그인 검증. 실패한 서버만 롤백 + 보고 |
| UCSM | 허용목록에 쓰기(aaaLogin → configConfMo `sys/user-ext/user-<id>` → aaaLogout) 추가해 실제 적용 |
| 비밀번호 정책 | 사전 길이/복잡도 검사 안 함. BMC 응답으로 판단. `@`, `!` 등 특수문자가 JSON/XML/URL 에서 깨지지 않아야 함 |
| change 입력 | 비에코 `*` 표시, 2회 입력, 붙여넣기 감지 시 거부 + "복사·붙여넣기 불가, 직접 입력" 메시지 |
| change 후 pass.enc | 자동 갱신하지 않음. 즉시 실행 가능한 csh 기준 명령을 출력 |
| 결과 | `results/<ts>/account_result.tsv`(0600) + 화면 요약. 비밀번호·해시는 출력/저장 안 함 |
| 동시 실행 | 아래 4절 |

## 3. 구현 시 반드시 지킬 것 (확정 사항에서 파생)
1. **롤백 정의(가정, 구현 전 확인 불필요하나 문서화):** 생성 롤백 = 이번 실행에서 만든 계정만 삭제. 변경 롤백 = 직전 비밀번호(pass.enc) 로 되돌림. 이번 실행이 만들지 않은 계정은 절대 삭제하지 않음. 롤백 자체가 실패하면 "수동 조치 필요" 로 별도 목록에 남김.
2. **쓰기 허용목록 분리:** redfish.go `checkAllowed` 에 계정 쓰기 경로(`AccountService/Accounts*`, `Managers/*/Accounts/*`)만 추가하고, `ModeAccount` 에서만 열린다. BIOS 설정/점검 모드에서는 계정 경로가 계속 막혀야 한다. UCSM 도 읽기 전용 허용목록과 별도로 쓰기 허용 집합을 둔다. TestNoRawHTTPOutsideRedfish 유지.
3. **Dell iDRAC8/9:** 슬롯 2~16 중 UserName 이 빈 슬롯을 조회해 PATCH(UserName, Password, RoleId/Privilege 511, Enabled). 슬롯 1(anonymous) 사용 금지. iDRAC10 은 POST. iDRAC9 POST 지원은 미확인이므로 405 면 PATCH 로 전환.
4. **HPE:** 슬롯 12개, Id 가 `1..12` 또는 `65536` 대이므로 컬렉션 GET 후 UserName 으로 중복 확인. 용어 반전 주의(`UserName`=로그인 ID).
5. **로그인 시도 횟수:** 생성 검증 1회, 롤백 판정 후 재시도 금지. 잠금 정책 때문에 점검 때와 같은 breaker(warm-up) 적용.
6. **비밀번호 취급:** 인자(argv)/환경변수/로그/결과/에러 메시지에 절대 노출 금지(`ps` 에도 보이지 않게 stdin 또는 tty 입력). change 의 새 비밀번호는 메모리에서만, 사용 후 0 으로 채움.
7. **입력 처리(붙여넣기 거부):** tty raw 입력 + 문자 도착 간격/한 번에 읽은 바이트 수로 붙여넣기 판정 + bracketed paste(`ESC[200~`) 거부. 감지 못 하는 환경은 안내 문구만 출력하고 문서에 한계로 명시. 비 tty(파이프)면 change 는 거부.
8. **csh 명령 출력:** change 성공 후 `cd <도구폴더>; bash encrypt.sh` 형태로 출력(비밀번호는 encrypt.sh 가 직접 입력받으므로 명령에 포함되지 않음). `!` 는 csh 히스토리 확장 대상이므로 출력 명령에 비밀번호/`!` 를 넣지 않는다.
9. **일부 실패 시 pass.enc:** 갱신하지 않으므로 전체 성공/부분 실패와 무관하게 안내만 하되, 부분 실패면 "실패 N대는 옛 비밀번호 유지" 를 함께 표시.

## 4. 동시 실행 수 권고
- 근거: 병목은 Go 가 아니라 BMC 의 쓰기 지연(계정 PATCH/POST 는 읽기보다 느림)과 BMC 세션 한도, 계정 잠금이다. gossh 2천 병렬이 가벼웠던 것은 읽기 위주였기 때문이며 쓰기에는 그대로 옮기지 않는다.
- 권고: 기본 `-j 100`, 상한 300. 시작 시 처음 10대는 순차 처리(warm-up)해 이상 징후가 있으면 breaker 로 중단. 만 대 기준 호스트당 6초 가정 시 약 10분(실측 아님).
- UCSM 은 단일 엔드포인트라 순차.
- 모두 실장비 미측정이며 첫 실행 로그로 조정한다.

## 5. 문서 작성 규칙 (설정 체크 스크립트와 동일)
README 순서(빌드/설치 → 사용 → 옵션 → 문서), Disclaimer("설정 변경 후 랜덤 서버 몇 대 확인" 포함), 실제 프롬프트/출력 예시, CI, ARCHITECTURE, WORKFLOW + svg, PR_CHECKLIST, CHANGELOG, setup.sh, 사용법.txt(명령만, 위에 `#` 주석), testcase(mock BMC), os6/os8 바이너리 커밋, 랩(.58/.60)에서만 빌드·테스트.

## 6. 구현 상태와 사양 대비 변경점 (2026-10-11)

구현됨: `cmd/biostool/account*.go`, `redfish.go` `ModeAccount`, `internal/ucsmxml` 계정 모드, `account_create.sh`, mock 계정 서비스, 테스트케이스 시나리오 7~11. 사용법·실제 출력은 README 2.12절.

인터뷰 이후 사용자 지시로 확정된 것:
- **점검 끝(`bios_check.sh`)에서도 기본 Y 로 생성을 제안**합니다(처음 사양의 “점검 스크립트는 안내만”을 대체). 터미널이 아니면 `-stdin-ok` 없이는 묻지 않고, `-no-prompt` 면 안내만 합니다.
- **`change` 는 바이너리를 직접 사용**(래퍼 없음).

구현 중 판단한 것(사용자 확인 필요 없다고 본 것, 바꾸려면 알려 주십시오):
- **change 는 1순위 계정으로 로그인된 호스트만** 바꿉니다. admin(2순위) 세션으로 남의 비밀번호를 바꾸면 이전 비밀번호를 알 수 없어 롤백이 불가능하기 때문입니다(보안 리뷰 반영). 이름은 정확히 일치해야 합니다.
- change 의 최종 확인은 `[y/N]`(기본 N) — 변경은 기존 도구 전체가 쓰는 비밀번호를 바꾸는 작업이라 명시적 `y` 를 요구합니다.
- 빈 슬롯은 `UserName==""`·`Enabled=false`·숫자 Id ≥ 2(Dell ≥ 3) 만 씁니다.
- 생성 롤백: POST 로 만들었으면 DELETE(안 되면 비활성→이름 비우기), 슬롯 PATCH 로 만들었으면 비활성→이름 비우기. 통신 오류로 검증하지 못하면 롤백하지 않습니다(`VERIFY_UNKNOWN`).
- 벤더 `cray` 를 rf.conf 키·벤더 식별에 추가했습니다(`cray_user`/`cray_pass`).
- 붙여넣기 감지: 한 번에 여러 글자·글자 간격 8ms 미만·bracketed paste. 감지하지 못하는 환경은 안내 문구만(완전 차단 불가).

## 7. user2 권한이 설정에 없을 때 (2026-11-12)

- `bios.conf` 에 `user2` 가 있는데 그 호스트 벤더에 쓸 권한(`user2_role_<벤더>` → `user2_role`)이 없으면 오류로 끝내지 않고 계정 생성 확인 질문 앞에서 묻습니다: `1 Administrator`, `2 Operator`, `3 직접 입력`.
- 벤더마다 한 번만 묻고(벤더·호스트 수 표시) 같은 실행의 같은 벤더에는 그 답을 씁니다. 답은 `bios.conf` 에 쓰지 않습니다. 설정이 있으면 질문하지 않고 해석 순서도 그대로입니다.
- 답은 설정 값과 같은 칸(`acctHost.Role`)에 들어가 같은 생성 경로(RoleId 후보, Dell 슬롯, HPE Oem, Cisco)를 지납니다. 직접 입력은 설정과 같은 검증(`Administrator` / `Operator` / `ReadOnly`, RoleId 별칭 허용)을 하고 그 밖의 값은 거절합니다. 계정 쓰기 관문이 그 밖의 권한을 보내지 않기 때문입니다.
- 질문으로 고른 권한은 이미 있는 user2 의 권한을 바꾸지 않습니다.
- 터미널이 아니거나 `-no-prompt` 면 묻지 못하므로 아무것도 만들지 않고 `user2_role_<벤더>` / `user2_role` 을 적으라는 오류로 끝납니다(종료 코드 1).

## 8. 계정 2개 접근 확인 (2026-12-18)

대상 서버마다 `bios.conf` 의 1순위 계정(user1)과 두 번째 계정(user2)으로 실제 로그인되는지 확인하고, 안 되는 서버를 목록으로 보여 준 뒤 `[y/N]` 으로 만들거나(없음) 비밀번호를 재설정(있지만 로그인 실패)합니다. 구현은 `cmd/biostool/account_verify.go`(`probeVerify`·`resetUser2Pass`·`runAccountVerify`), 래퍼 `account_verify.sh`(`bash bios.sh access`), 점검 끝 단계는 `account_check.go` 입니다. 설계 문서: `docs/superpowers/plans/2026-12-18-account-verify.md`.

### 인터뷰 결정 (2026-12-18)

| 항목 | 결정 |
|---|---|
| 실행 형태 | 새 명령 `bash bios.sh access` (= `bin/biostool account verify`) **와** 점검 끝(`bios check`) 둘 다 |
| user1 로그인 실패 | 기존 방식 재사용: rf.conf 2순위로 user1·user2 생성, rf.conf 도 거부(AUTH_FAIL)면 관리자 ID/비밀번호 직접 입력(최대 3회, `manualCreate`) |
| user2 있음 + 로그인 실패 | 먼저 보고(목록·결과 파일), 그다음 "1순위 계정으로 user2 비밀번호를 pass2.enc 값으로 재설정할까요?" `[y/N]` |
| user2 없음 | 기존 생성 경로(1순위 세션으로 user2 만 생성) |
| y/n 방식 | 대상 목록을 보여 주고 한 번에, **기본 N** (빈 입력·n·비터미널 = 아무것도 안 함) |

### 이전 결정과 달라지는 점

- 2026-10-20 에는 "user2 는 로그인 시도 안 함(존재만 목록으로 확인)" 이었으나, 이번 요청으로 **user2 로그인을 호스트당 1회** 시도합니다 (`verifyLogin`, 재시도 0).
- 점검 끝의 기존 생성 질문(`[Y/n]`)은 그대로 두고, 새로 붙는 재설정 질문만 `[y/N]` 입니다.

### 지킬 것

- 로그인 시도는 user1·user2 각 호스트당 1회, 재설정 뒤 검증 1회. 실패해도 다시 시도하지 않습니다 (계정 잠금).
- 통신 오류(타임아웃·TLS)는 `LOGIN_UNKNOWN` 으로 세고 재설정 대상에서 뺍니다. 로그인 실패(`LOGIN_FAIL`)만 재설정 대상입니다.
- user1 이 2순위로만 붙은 호스트는 user2 로그인은 시도·보고하되 재설정하지 않습니다 (재설정은 1순위 세션이 필요) — 1순위 계정을 만든 뒤 다시 실행하도록 안내합니다.
- 쓰기 허용목록(`checkAccountPatchBody`)은 바꾸지 않습니다: 재설정은 허용된 `{"Password": ...}` 만 보냅니다. `Enabled` 변경·잠금 해제는 하지 않습니다. 비활성·잠긴 user2 는 `RESET_FAIL`("비활성·잠금일 수 있음, BMC 에서 확인") 이고 롤백하지 않습니다 (옛 비밀번호는 원래 안 되던 값). 이름이 대소문자만 다른 계정은 재설정하지 않습니다.
- (2026-12-21 부터 user2 확인은 `-user2` 일 때만 — 12절) `-user2` 인데 `bios.conf` 에 user2 가 없으면 `account verify` 는 오류(종료 1)와 `user2=`·`bash encrypt.sh 2` 안내로 끝나고, 점검 끝 단계는 아무것도 하지 않습니다. `rf.conf` 는 없어도 됩니다.
- 비밀번호(pass.enc·pass2.enc·직접 입력)는 화면·로그·결과 파일·에러 메시지·argv 에 남기지 않습니다. 결과 파일은 0600 입니다. Cisco XML 대상은 제외합니다.

## 9. 계정 추가 흐름 수정 · cron 점검 (2026-12-18)

> 2026-12-21: cron 점검은 기본 user1 만 확인합니다. 아래 user2 동작은 `-user2` 일 때만 — 11절.

설계 문서: `docs/superpowers/plans/2026-12-18-account-cron-fix.md`(인터뷰 결정 D1~D14 포함). 구현은 `cmd/biostool/account_state.go`·`account_cron.go`·`account_load_*.go`(cron), `account_prompt*.go`·`tui_flow.go`(TUI 안 진행), 래퍼 `account_verify.sh -cron`.

### 인터뷰 결정 (요약)

| 항목 | 결정 |
|---|---|
| 실행 형태 | 독립 실행(`bash bios.sh access`)과 crontab 둘 다. crontab 에서는 비밀번호 변경 여부를 묻지 않음 |
| 규모·시간 | 7만 대, 00시~08시만, 부하는 보수적으로, 단 8시 전에 모두 수집 |
| 주기 | 한 달(마지막 확인 **날짜**가 30일 이상 전). 리스트에 추가된 대상은 확인 안 된 것만 추려 실행, 새로 추가되면 한 달과 상관없이 다음 점검 주기를 따르고 이후 동일 |
| 동시 수 | 자동 5~30(남은 예정 ÷ 07:30 까지 남은 시간, 실측 처리량으로 매 1분 재계산). BMC 당 세션 1, 계정마다 로그인 1회(재시도 없음), 통신 오류만 1회 재시도, 요청 타임아웃 10초 |
| 시간창 | 07:55 이후 새 호스트 시작 안 함, 진행 중만 마침. 못 한 호스트는 다음 날 먼저, 로그에 `미완료 N대` |
| 쓰기 | cron 모드는 BMC 쓰기 0·질문 0·표준입력 읽기 0 |
| 상태 5종 | `통신불가` / `user1없음`·`user2없음` / `권한다름` / `로그인실패` / `확인불가` |
| 파일 | `mgmt_account.log`(이어 붙이는 이력: 요약·**툴 실행 중 부하 CPU·메모리 평균과 최대 피크**·정상 외 호스트 줄), `mgmt_account_todo.txt`(조치 필요: 계정없음·권한다름·로그인실패, 매번 재작성, 통신불가는 log 에만), `state/account_check.tsv`(호스트별 마지막 확인일·결과·조치 실패 횟수·제안 중지) |
| 날짜 규칙 | 통신불가는 날짜를 넣지 않아 다음 날 재시도, 로그인실패는 날짜를 넣어 매일 재시도하지 않음(잠금 방지). 리스트에서 빠진 호스트는 무시하되 상태에서 지우지 않음 |
| 등록 | `bash bios.sh access -cron-line` 이 crontab 줄만 출력(사람이 넣음). 중복 실행은 잠금 |
| 계정 추가 흐름(D13) | ① 관리자 ID 빈 입력은 바로 끝내지 않고 `user1 없는 호스트 N대를 건너뛸까요? [y/N]` + 남은 케이스 안내 ② user2 권한 질문이 실패해도 user1 없는 호스트 단계·4단계 계속 ③ 수동 입력으로 만든 호스트의 user2 권한 미정 거부 수정 |
| 재점검(D14) | 만들거나 바꾼 호스트 **전부**(user2 만 만든 호스트 포함)를 TUI 안에서 재점검해 결과 탭에 합치고, 원래 결과 폴더 파일도 합친 결과로 갱신(이전 파일은 `*_before`). TUI 가 닫히면 로그 저장 경로 출력. 질문·진행도 TUI 화면에서 |

### 재현 사실 (2026-12-18 랩)

보고된 "user2 추가 후 끝남" 증상은 랩 mock 에서 **그대로 재현되지 않았습니다.** 확인된 결함은 D13-③ 하나였습니다: `account_check.go` 가 벤더를 모르는 상태("")로 user2 권한을 묻고, `account.go` 가 로그인 뒤 실제 벤더로 `setRoles` 를 다시 불러 `e.asked["hpe"]` 가 비어 user2 가 `REJECTED`(권한 미정)로 거부됐습니다. 가장 그럴듯한 증상 경로는 관리자 ID 프롬프트의 빈 Enter(바로 끝냄)와 `askUser2Roles` 오류 시 조용히 `return nil` 이었고, D13 ①②로 흐름 자체를 튼튼하게 고쳤습니다(권한 질문을 벤더 확인 뒤로 이동).

### 지킬 것

- cron 모드는 읽기 전용: `probeVerify`(user1 로그인 → 목록 → user2 로그인 각 1회)만 쓰고 쓰기 허용 목록·본문 검사는 바꾸지 않았습니다.
- 인증 차단(`auth_fail_stop`): 처음 N대를 한 대씩 확인해 모두 인증 실패면 멈추고 그 결과는 상태에 기록하지 않습니다(공통 비밀번호 오류로 수만 대가 잠기는 것을 막음).
- 08:00 에 죽어도 그날 밤 확인분이 남도록 상태를 100대마다(최소 30초 간격, 저장은 사본으로 잠금 밖에서)·종료 시(SIGINT/SIGTERM 포함) 임시 파일+rename 으로 저장합니다. 상태 키는 `Target.Input` 정규화(대소문자·공백)라 중복 입력도 한 번만 점검합니다.
- 비밀번호는 argv·로그·출력·결과·상태 파일 어디에도 남기지 않습니다. 새 파일은 0600, `state/` 는 0700.
- 실장비 미확인: 시간창·동시 수·부하 수치는 mock 으로만 확인했습니다. 처음에는 `user.txt` 일부로 `bash bios.sh access -cron` 을 한 번 손으로 돌려 보십시오.

## 10. 조치 스크립트 `account fix` (2026-12-18)

> 2026-12-21: `fix` 는 기본 user1 케이스(1·4·5)만 다룹니다. 케이스 2·3(user2)은 `-user2` 일 때만 — 11절.

구현은 `cmd/biostool/account_fix.go`, 래퍼 `account_fix_crontab.sh`(= `bash bios.sh fix`).

| 항목 | 결정 |
|---|---|
| 실행 | `bash bios.sh fix` 로 todo·보류 로그를 찾아 케이스별 대응, 최종 결과가 가독성 좋게 보이는 결과표. `rf.conf` 에 벤더별 admin 계정이 있음 |
| 확인 | 케이스별 목록을 보여 주고 한 번 `[y/N]`(기본 N). user1 비밀번호 재설정은 **별도 질문**. `-y` 는 묻지 않고 실행 |
| user1 로그인 실패 | `rf.conf` 벤더 admin 으로 user1 비밀번호를 `pass.enc` 값으로 재설정할 수 있음. 계속할지 따로 묻고 N 이면 `mgmt_account_hold.txt`(보류 로그)에 기록 |
| 보류 로그 | 조치 스크립트가 보류 로그가 있으면 수정을 다시 제안. 전부 정상 변경되면 그 로그로 다시 실행할지 묻지 않고 보류 로그를 비움 |
| 재조치 | 하나라도 실패하면 **실패 대상만** 다시 진행할지 묻고 반복 |
| 제안 중지 | 같은 호스트의 조치가 2회 이상 실패하면 "더 이상 묻지 않을까요? [y/N]" → y 면 케이스별 수동 조치 방법을 출력하고 `#muted`(상태 파일 제안 중지). 다음 cron 점검에서 정상이면 자동 해제 |
| 성공 기준 | 조치가 성공했다고 나온 호스트도 읽기 전용으로 다시 확인해 OK 일 때만 성공으로 침(user1 만들었는데 user2 비밀번호가 다르면 실패로 남김) |

케이스: 1 user1 없음 → user1+user2 생성(rf.conf admin, 거부되면 관리자 직접 입력) / 2 user2 없음·권한 다름 → user1 세션으로 user2 생성·권한 변경 / 3 user2 로그인 실패 → user2 비밀번호를 `pass2.enc` 값으로 재설정 / 4 user1 로그인 실패(계정 있음) → 위 별도 질문 / 5 통신불가 → 조치 없음.

### 지킬 것

- 쓰기 본문은 기존 허용 목록 `checkAccountPatchBody`(`{"Password"}`·생성 본문·비활성·이름 비우기)만 씁니다. 새 본문을 추가하지 않았습니다.
- `todo` 는 손으로 고쳐도 되고, `#` 줄·빈 줄·읽을 수 없는 줄·`user.txt` 에 없는 호스트는 그 줄만 건너뜁니다. 다시 확인 결과 통신불가·확인불가인 호스트는 todo 에서 빠지지 않게 조치 전 상태를 상태 파일에 남깁니다.
- cron 점검과 같은 잠금을 잡아 겹쳐 실행하지 않습니다(점검 중이면 안내 후 종료 코드 1).
- 실장비 미확인: 케이스 4 의 벤더별 비밀번호 PATCH(HPE·Dell·Lenovo·Supermicro)와 잠금 정책은 mock 으로만 확인했습니다. 처음에는 `-dry-run` 과 1대 시험으로 확인하십시오.

## 11. 생성 대상 지정(`account create -from`) · 서버별 관리자 계정 (2026-12-19)

사용자 요청: 계정이 없는 서버는 rf.conf 로 만드는 스크립트(`account_create.sh` = `bash bios.sh account`)에 점검 로그를 그대로 지정해 만들 수 있어야 하고, 생성 계정은 벤더 단위로 처음에는 자동, 나중에는 특정 서버만 설정 파일을 고쳐 수동으로 정할 수 있어야 한다.

| 결정 | 내용 |
|---|---|
| 대상 지정 | `account create -from <파일>`: todo·보류 파일(첫 열) 또는 `mgmt_account.log`(날짜·시각 다음 열; `===` 줄·들여 쓴 줄 무시, 같은 호스트 한 번). `#muted` 줄은 만들지 않음(verify -from 은 읽음). user.txt 확인 생략(래퍼) |
| 벤더 단위(자동) | 기존 그대로 rf.conf `<vendor>_user` + rf.enc `<vendor>` |
| 서버 단위(수동) | rf.conf `host:<호스트>_user=<ID>` + rf.enc `host:<호스트>=<암호문>`(`bash encrypt.sh rf-host <호스트>`). 호스트는 대상 입력·hostname·IP 중 하나와 같으면(대소문자·공백 무시) 그 서버. 있으면 그 계정만 1회(벤더 계정으로 바꿔 재시도 안 함), 벤더 식별 실패 BMC 에도 씀. 점검·cron·create·fix(user1 재설정 포함) 공통 |
| 설정 실수 | 서버별 계정 비밀번호가 없으면 오류로 멈추지 않고 그 서버만 건너뜀 + 경고(cron 은 로그에) — 서버 한 대 때문에 전체가 멈추지 않게. 벤더 계정 비밀번호 없음은 예전처럼 오류 |
| 차단기 | 기록상(todo·로그·상태 파일) "rf.conf 관리자로도 안 됨"(서버별 계정 없음)인 호스트는 create 에서 뒤로 미루고 `auth_fail_stop` 에 세지 않음. cron 첫 실행(카나리 없음)에서 앞 N대가 모두 AUTH_FAIL 이면 목록 뒤쪽에서 고르게 N대를 더 확인해 하나라도 접속되면 계속(모두 실패면 멈춤, 시도 최대 2N대) |
| 생성 실패 표시 | POST/PATCH 가 거부·끊기면 `REJECTED`(끊김은 "만들어졌을 수 있음" 안내). 예전에는 점검 상태 `NEED_CREATE` 로 남아 실패로 세지 않았음 |

## 12. 로그인 확인은 기본 user1 만 — `-user2` (2026-12-21)

요청: "로그인 확인 중 user1 계정만 확인하는 걸 기본값으로 하고 user2 는 옵션을 줘야 조사 가능하도록." 8~10절의 user2 동작은 `-user2` 를 줄 때만 그대로 일어납니다.

| 항목 | 결정 |
|---|---|
| 대상 경로 | `bash bios.sh access`(`account verify`), `account_verify.sh -cron`, `bash bios.sh fix`(`account fix`, `account_fix_crontab.sh`), 점검 끝 계정 단계(`bash bios.sh` TUI·`-plain`, `biostool check`) |
| 기본(옵션 없음) | user1 만 확인. user2 로그인 시도·목록 확인·생성·재설정·권한 질문 없음. 로그·todo·상태·조치 제안·TUI 목록에 user2 케이스(user2없음·권한다름·user2 로그인실패) 없음. `pass2.enc` 를 읽지 않으므로 `user2=`·`pass2.enc` 가 없어도 실행됨 |
| `-user2` | 지금까지와 똑같이 동작(user2=·pass2.enc 필요, 없으면 래퍼·바이너리가 안내하고 끝남) |
| 바뀌지 않음 | `bash bios.sh account`(`account_create.sh`) 는 bios.conf 에 user2 가 있으면 늘 user1+user2 를 만듦. `account create`·`change` 에 `-user2` 를 주면 오류 |
| crontab 줄 | `-cron-line` 은 예전 줄 그대로, `-cron-line -user2` 는 `-cron -user2` 가 든 줄. 이미 넣은 줄은 업데이트 뒤 user1 만 확인하므로 user2 도 보려면 `-user2` 를 붙임 |
| 상태·todo 호환 | `-user2` 없는 cron 은 시작할 때 상태 파일의 user2 관련 행(`user2없음`·`권한다름`·사유가 `user2(` 로 시작하는 `로그인실패`)을 미확인으로 되돌려 그 실행에서 user1 기준으로 다시 확인(todo 에도 남지 않음). user1 행·5열 옛 행은 그대로. `fix` 기본은 todo 의 user2 행을 user1 만 다시 확인해 정상이면 「이미 정상」으로 뺌. 나중에 `-user2` 로 바꾸면 최근(30일 안) 정상 행은 주기가 올 때까지 기다리므로 즉시 확인은 `bash bios.sh access -user2` |

### 지킬 것

- 구현은 bios.conf 의 user2 설정을 지운 실행 문맥(`acctScope`·`acctScopeEnv`)으로 기존 경로를 그대로 탑니다. user2 판정·생성·재설정 로직은 바꾸지 않았습니다.
- user1 만 볼 때 2순위(rf.conf)로만 접속한 호스트는 같은 세션에서 계정 목록을 읽어 `user1없음` / `로그인실패`(user1 비밀번호 다름) / `확인불가`(목록을 못 읽음)를 가릅니다. 로그인 횟수는 늘지 않습니다(1순위 1회 + 필요하면 2순위 1회).
- user1 만 볼 때 `account_verify.tsv` 의 `user2` 열은 `-` 입니다(열 구성은 같음). 단계 표시는 `[1/2]`·`[2/2]` 입니다.
- 비밀번호는 argv·로그·출력·결과·상태 파일 어디에도 남기지 않습니다(변경 없음).

## 13. 권한 비교도 옵션 — `-role` (2026-12-21)

요청: "권한도 일단 기본값으로 제외하고 옵션을 줘야 조사하도록 한다. 기본값 조사는 user1 계정의 여부이다. 그외는 옵션을 넣으면 조사되도록 한다." 12절과 같은 경로(access·`-cron`·fix·점검 끝 계정 단계)에 적용합니다.

| 항목 | 결정 |
|---|---|
| 기본(옵션 없음) | user1 계정이 있고 로그인되는지만 봄. 권한 조회(user1 권한 비교용 계정 목록 GET) 없음, `권한다름` 케이스·권한 질문·권한 변경 제안 없음. user1 없음·로그인실패·통신불가·확인불가를 가르는 데 원래 필요한 목록 읽기는 그대로, 로그인 횟수도 그대로 |
| `-user2` 만 | user2 가 있고 로그인되는지(+ 없으면 생성, 로그인 실패면 pass2.enc 재설정). 이미 있는 user2 의 권한은 비교·변경하지 않음 |
| `-role` 만 | user1 권한을 Administrator 와 비교(1순위로 접속한 세션에서 계정 목록 1회 GET). 다르면 `권한다름` — 사유 `user1(<ID>) 권한 <현재> → Administrator`, access 표 user1 칸 `ROLE(<현재>)`. 자동 변경 없음(fix 는 「user1 권한 다름 (수동)」 안내만). 판정할 수 없으면(목록 못 읽음 — 권한 낮은 user1 에 흔함, 목록에 user1 안 보임, RoleId 모름) 정상이 아니라 `확인불가`(사유 `user1(<ID>) 권한 확인 못 함 — …`, 표 `ROLE(?)`) |
| `-user2 -role` | 2026-12-21 이전 동작 + user1 권한 비교. user2 권한이 `user2_role*` 과 다르면 `권한다름`·권한 변경(PATCH RoleId) |
| crontab 줄 | `-cron-line -user2 -role` 이면 줄에 `-cron -user2 -role` 이 들어감 |
| 상태·todo 호환 | `-role` 없는 cron 은 시작할 때 `권한다름` 행(user1·user2 모두)을 미확인으로 되돌려 권한 없이 다시 확인. `-user2` 없이 `-role` 만이면 user1 권한다름 행(사유 `user1(`)은 user2 행으로 보지 않아 남김 |
| 바뀌지 않음 | `bash bios.sh account`(`account create`) 는 예전 그대로 user2 권한을 맞춤. `account create`·`change` 에 `-role` 을 주면 오류 |

### 가정 (사용자 확인 전)

- user1 의 기대 권한은 Administrator 계열(Administrator 및 벤더별 관리자 RoleId, `acctRoleOf` 후보)로 봤습니다. 후보에 없는 RoleId·빈 값은 다르다고 단정하지 않고 `확인불가` 로 둡니다.
- user1 권한다름은 로그인한 관리자 계정 자신의 권한이라 자동으로 바꾸지 않고 보고·수동 안내만 합니다.
- user1 권한 비교는 access·`-cron`·fix 에만 넣었습니다. 점검 끝 계정 단계(TUI·`-plain`·`check`)의 `-role` 은 `-user2` 와 함께일 때 user2 권한 비교·변경만 켭니다.
- 구현은 실행 문맥(`acctScope`)에 권한 비교 여부를 넣는 방식이라 판정 로직 자체는 바꾸지 않았습니다(`roleOff` 면 `acctNeedRoleUpdate`·`updateRole` 을 건너뜀).
