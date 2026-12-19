# 레드피시 환경설정 체크툴(bios.sh)은 무엇이 바뀌었고, 관리망 계정은 어떻게 점검하나요? {#redfish-guide}

레드피시 환경설정 체크툴은 BMC Redfish API 로 서버 BIOS 표준값을 점검·비교·설정하는 `bash bios.sh` 도구입니다. 2026-11-18 문서 이후 **관리망 계정 점검** 기능이 새로 생겼고, 계정 추가 흐름과 TUI 가 고쳐졌습니다.

- **관리망 계정 점검**: 모든 BMC 의 공용 계정 2개(user1·user2)로 실제 로그인되는지 확인하고(`access`), 밤마다 cron 으로 한 달에 한 번씩 읽기 전용 점검하고(`access -cron`), 문제 호스트를 케이스별로 한 번에 조치합니다(`fix`).[](source:readme)
- 점검 끝의 계정 추가 질문이 TUI 화면 안에서 진행되고, 계정을 만들거나 바꾼 호스트를 다시 점검해 결과 파일을 갱신합니다.(2026-12-18)
- TUI 버그 7건(설정 기록, 재점검, 대상 입력, 붙여넣기)을 고쳤습니다.(2026-11-29)
- 실행 파일은 OS8 용 `bin/biostool` 만 씁니다. `bin/biostool_os6` 은 더 이상 쓰지 않습니다.

@answer scope="bios-collect 브랜치 HPC/redfish ffe845fa(2026-12-19) 기준 · 터미널 화면은 README 에 기록된 랩 mock BMC 실제 실행 결과(계정·비밀번호·IP 는 mock 시험값)"
@meta locale=ko
@source readme title="README.md 2.12: 계정 생성, access, cron, fix" path=.claude/HPC/redfish/README.md
@source spec title="ACCOUNT_SPEC.md: 계정 사양" path=.claude/HPC/redfish/ACCOUNT_SPEC.md
@source verify title="account_verify.sh: access·cron 래퍼" path=.claude/HPC/redfish/account_verify.sh
@source fix title="account_fix_crontab.sh: fix 래퍼" path=.claude/HPC/redfish/account_fix_crontab.sh

## 1. 무엇이 바뀌었나? {#changes}

| 날짜 | 바뀐 것 | 명령 |
| --- | --- | --- |
| 2026-12-18 | 계정 2개(user1·user2) 실제 로그인 확인과 `[y/N]` 생성·user2 비밀번호 재설정 {good:신규} | `bash bios.sh access` |
| 2026-12-18 | 관리망 계정 월 주기 cron 점검(00~08시, 읽기 전용, 질문 없음) {good:신규} | `bash bios.sh access -cron` |
| 2026-12-18 | cron 이 남긴 todo·보류 로그로 케이스별 조치, 실패만 다시, 2회 실패 시 제안 중지 {good:신규} | `bash bios.sh fix` |
| 2026-12-18 | 점검 끝 계정 추가를 TUI 안에서 진행, 바뀐 호스트 전부 재점검해 결과 갱신 | `bash bios.sh` |
| 2026-12-19 | cron 결과로 계정 만들기 `account -from`, 벤더 계정이 안 되는 서버만 서버별 관리자 계정 {good:신규} | `bash bios.sh account -from mgmt_account_todo.txt`, `bash encrypt.sh rf-host <호스트>` |
| 2026-12-19 | cron 회귀 수정: 맨 앞 새 서버 때문에 매일 멈추던 문제, 7만 대 중간 저장 과부하, 좀비 잠금 등 | (재빌드된 `bin/biostool`) |
| 2026-11-29 | TUI 버그 7건 수정 | `bash bios.sh` |

## 2. 관리망 계정 점검은 어떤 순서로 쓰나? {#flow}

@workflow id=acct-flow title="관리망 계정 점검·조치 흐름"
| role backend | 자동 (읽기 전용) |
| role frontend | 사람이 실행 |
| role database | 기록 파일 |
| role external | 결과 |
| lane night | 매일 밤 cron (00~08시) |
| lane file | 남는 파일 |
| lane day | 낮에 사람이 조치 |
| cron | access -cron 점검 예정 호스트 | backend | night |
| state | state/account_check.tsv | database | file |
| log | mgmt_account.log | database | file |
| todo | mgmt_account_todo.txt | database | file |
| fix | bash bios.sh fix | frontend | day |
| ask | 케이스별 목록 → [y/N] | frontend | day |
| act | 생성·권한·비밀번호 조치 | backend | day |
| recheck | 다시 확인 OK 일 때만 성공 | external | day |
| cron > state | 마지막 확인 날짜 | |
| cron > log | 정상 외만 기록 | |
| cron > todo | 조치 필요만 | emphasis |
| todo > fix | | |
| fix > ask | | |
| ask > act | y | emphasis |
| act > recheck | | |
| recheck > state | 성공·실패 횟수 | dashed |

@steps id=acct-steps
| a1 | access -cron 점검 예정 호스트 | 상태 파일에 없거나 마지막 확인 날짜가 30일 이상 지난 호스트만 확인합니다. 호스트당 user1·user2 로그인 각 1회, BMC 쓰기 0, 질문 0 입니다. | acct-flow | cron |
| a2 | mgmt_account.log | 실행 요약, 툴 부하(CPU·메모리 평균·최대), 정상이 아닌 호스트만 한 줄씩 이어 붙입니다. | acct-flow | log |
| a3 | mgmt_account_todo.txt | 지금 조치가 필요한 호스트(user1없음·user2없음·권한다름·로그인실패)만 매번 다시 씁니다. 통신불가·확인불가는 log 에만 있습니다. | acct-flow | todo |
| a4 | bash bios.sh fix | 사람이 터미널에서 실행합니다(cron 에 넣지 않음). 먼저 읽기 전용으로 다시 확인해 이미 고쳐진 호스트는 뺍니다. | acct-flow | fix |
| a5 | 케이스별 목록 → [y/N] | 케이스 1~3 은 한 번 묻고, user1 비밀번호 재설정(케이스 4)은 따로 한 번 더 묻습니다. 기본은 N 입니다. | acct-flow | ask |
| a6 | 다시 확인 OK 일 때만 성공 | 조치한 호스트를 다시 읽기 전용으로 확인해 OK 일 때만 성공으로 셉니다. | acct-flow | recheck |

## 3. 계정 2개 접근 확인(access)은 어떻게 하나? {#access}

`bios.conf` 의 1순위 계정(user1)과 두 번째 계정(user2)으로 서버마다 실제 로그인해 봅니다. 접근이 안 되는 서버만 목록으로 보여 주고 `[y/N]` 으로 묻습니다. 확인은 읽기 전용이고 계정마다 호스트당 로그인 1회입니다(재시도 없음, 계정 잠금 방지).[](source:verify)

| 명령 | 하는 일 |
| --- | --- |
| `bash bios.sh access -dry-run` | 확인하고, 만들거나 재설정할 계획만 출력합니다. BMC 에 쓰지 않습니다. |
| `bash bios.sh access` | 확인 → 목록 → `[y/N]` 생성 → `[y/N]` user2 비밀번호 재설정 |
| `bash bios.sh access -no-prompt` | 묻지 않고 확인 결과만 남깁니다(`account_verify.tsv`). |
| `bash bios.sh access -from mgmt_account_todo.txt` | cron 이 남긴 todo 의 호스트만 확인합니다. |

| 상황 | 동작 |
| --- | --- |
| user1 이 안 됨 | `rf.conf` 의 벤더 admin 으로 user1·user2 를 만듭니다. 그것도 거부되면 관리자 ID·비밀번호를 직접 입력해 만듭니다(최대 3회). |
| user2 가 없음 | user1 세션으로 user2 만 만듭니다(`CREATED`). |
| user2 로그인 실패 | 묻고 `y` 이면 user1 세션으로 user2 비밀번호를 `pass2.enc` 값으로 재설정합니다(`PASS_RESET`). 비활성·잠긴 계정은 `RESET_FAIL` 입니다. |
| 통신 오류 | 로그인 실패가 아니라 `LOGIN_UNKNOWN`(미확인)입니다. 재설정 대상에서 뺍니다. |

@image id=shot-access path=term_rf_access.png alt="bash bios.sh access 실행 화면" caption="access: 19402 는 user2 생성(CREATED), 19403 은 user2 비밀번호 재설정(PASS_RESET), 19404 는 user1 자체가 안 되는 서버로 남습니다."

## 4. cron 점검은 어떻게 등록하고 무엇을 남기나? {#cron}

수만 대 관리망 BMC 의 user1·user2 접근을 **한 달에 한 번씩** 밤(00:00~08:00)에 읽기 전용으로 확인합니다. 질문이 없으므로 crontab 에 넣을 수 있습니다.

```bash title="cron 관련 명령"
bash bios.sh access -cron-line      # crontab 에 넣을 줄만 출력 (사람이 crontab -e 로 넣음)
bash bios.sh access -cron           # 한 번 실행 (cron 이 부르는 것과 같음)
bash account_verify.sh -cron -window 06:00   # 시간창 끝 시각 바꾸기 (기본 08:00)
```

| 규칙 | 내용 |
| --- | --- |
| 점검 예정 | 상태 파일에 없거나, 마지막 확인 날짜가 30일 이상 지난 호스트만. `user.txt` 에 새로 넣은 호스트는 다음 밤에 확인합니다. |
| 다시 확인 | 통신불가와 이름 해석 실패는 날짜를 넣지 않아 다음 밤에 다시 봅니다. 로그인실패는 날짜를 넣어 매일 다시 시도하지 않습니다(계정 잠금 방지). |
| 시간창 | 07:55 이후에는 새 호스트를 시작하지 않습니다. 못 한 호스트는 로그에 `미완료 N대` 로 남고 다음 밤에 먼저 합니다. |
| 동시 수 | 5~30 사이에서 1분마다 자동으로 다시 계산합니다. BMC 한 대에 세션은 1개입니다. |
| 인증 차단 | 이전에 정상이던 호스트 최대 `auth_fail_stop`(기본 3)대로 user1 을 먼저 확인합니다. 모두 인증 실패면 그날은 멈춥니다(공통 비밀번호가 틀려 수만 대가 잠기는 것을 막음). |
| 중복 실행 | `state/account_cron.lock` 으로 막습니다. 끝난 프로세스의 잠금은 회수합니다. |
| 상태 5종 | `통신불가`, `user1없음`·`user2없음`, `권한다름`, `로그인실패`, `확인불가`. 정상(`OK`)은 로그에 남기지 않습니다. |

@image id=shot-cron path=term_rf_cron.png alt="account_verify.sh -cron 실행과 mgmt_account.log, todo" caption="cron: 200대 중 정상 외 55대(통신불가 20 + 조치 필요 35). todo 에는 조치가 필요한 35대만 들어갑니다."

## 5. 조치(fix)는 어떻게 하나? {#fix}

`bash bios.sh fix` 는 `mgmt_account_todo.txt` 와 보류 로그 `mgmt_account_hold.txt` 를 읽어 케이스별로 한 번에 조치합니다. 재부팅·BIOS 변경은 하지 않습니다.[](source:fix)

| # | 상태 | 조치 | 확인 |
| --- | --- | --- | --- |
| 1 | user1 없음 | `rf.conf` 벤더 admin 으로 user1+user2 생성 | 목록 보고 한 번 `[y/N]` |
| 2 | user2 없음·권한 다름 | user1 세션으로 user2 생성·권한 변경 | 1과 같은 `[y/N]` |
| 3 | user2 로그인 실패 | user1 세션으로 user2 비밀번호를 `pass2.enc` 값으로 재설정 | 1과 같은 `[y/N]` |
| 4 | user1 로그인 실패(계정은 있음) | `rf.conf` 벤더 admin 으로 user1 비밀번호를 `pass.enc` 값으로 재설정 | 따로 한 번 더 `[y/N]` {caution:비밀번호 변경} |
| 5 | 통신불가 | 조치 없음 | 결과표에만 |

- 케이스 4 에서 `N` 이면 바꾸지 않고 보류 로그에 남깁니다. 다음 `fix` 때 다시 제안합니다.
- 실패가 있으면 `실패 N대만 다시 조치할까요? [y/N]` 을 묻습니다.
- 같은 호스트가 2번 이상 실패하면 제안을 멈출지 묻고, `y` 이면 BMC 웹에서 직접 고치는 방법을 출력합니다. todo 에는 `#muted` 로 남고, 다음 점검에서 정상이면 자동으로 풀립니다.
- `todo` 는 손으로 고쳐도 됩니다. 읽을 수 없는 줄은 그 줄만 건너뜁니다.

| 명령 | 하는 일 |
| --- | --- |
| `bash bios.sh fix -dry-run` | 조치 계획만 출력. BMC·상태·todo·보류 파일을 바꾸지 않습니다. |
| `bash bios.sh fix -no-prompt` | 케이스별 목록만 출력 |
| `bash bios.sh fix -y` | 묻지 않고 조치(user1 재설정 포함). 2회 실패 제안 중지 질문은 자동으로 답하지 않습니다. |

@image id=shot-fix path=term_rf_fix.png alt="bash bios.sh fix 실행 화면" caption="fix: 케이스 1~3 은 y, user1 재설정은 n(보류). 성공 25 / 실패 5 / 보류 5"

## 5-1. cron 결과로 계정을 만들고, 벤더 계정이 안 되는 서버는 어떻게 하나? {#host-admin}

`bash bios.sh account -from <파일>` 은 cron 점검이 남긴 파일의 호스트만 점검해 **없는 계정만** 만듭니다. `user.txt` 는 필요 없습니다.(2026-12-19)

| `-from` 에 줄 수 있는 파일 | 읽는 칸 |
| --- | --- |
| `mgmt_account_todo.txt`, `mgmt_account_hold.txt` | 첫 열. `#muted`(제안 중지) 줄은 만들지 않습니다. |
| `mgmt_account.log` | 날짜·시각 다음 열. `===` 요약 줄과 들여 쓴 줄은 무시하고 같은 호스트는 한 번만 봅니다. |

공장 기본값 그대로인 새 서버처럼 `rf.conf` 의 벤더 계정이 안 되는 서버만, 서버별 관리자 계정을 적어 둡니다. 그 서버는 점검·cron·`account`·`fix` 모두에서 그 계정을 씁니다.

```bash title="서버별 관리자 계정 (호스트·계정은 예시 값)"
# 1) /etc/rf_tool/rf.conf 에 서버마다 한 줄 (user.txt·todo 에 적힌 이름 그대로, 대소문자 무시)
host:node-a12_user=Administrator
# 2) 그 서버 관리자 비밀번호를 rf.enc 의 host:<호스트> 항목에 저장
bash encrypt.sh rf-host node-a12
# 3) cron 결과를 대상으로 다시 만들기
bash bios.sh account -from mgmt_account_todo.txt
```

| 항목 | 내용 |
| --- | --- |
| 우선순위 | 서버별 계정이 있으면 그것만 1회 시도합니다. 벤더 계정으로 다시 시도하지 않습니다(계정 잠금 방지). |
| 비밀번호 없음 | `rf.enc` 에 비밀번호가 없으면 그 서버만 벤더 계정으로 시도하고 `경고:` 한 줄을 남깁니다. cron 은 `mgmt_account.log` 에 남깁니다. {caution:경고 확인} |
| 결과 표시 | 서버별 계정도 안 되면 사유가 `2순위 계정도 실패 (서버별 계정)` 입니다. |
| 생성 순서 | `2순위 계정도 안 됨` 으로 남은 서버는 뒤로 미루고 인증 차단기에 세지 않습니다. 끝에 그런 서버 목록과 서버별 계정 적는 방법을 보여 줍니다. |

## 6. 점검 끝 계정 추가는 어떻게 바뀌었나? {#tui-account}

`bash bios.sh`(TUI) 점검이 끝난 뒤의 계정 추가 단계가 2026-12-18 부터 아래처럼 바뀌었습니다.

- 질문·목록·진행이 TUI 화면 안에서 이루어집니다. 관리자 비밀번호는 `*` 로 가려서 입력합니다.
- 관리자 ID 에 빈 입력을 하면 `user1 없는 호스트 N대를 건너뛸까요? [y/N]` 을 묻고, 남은 케이스(user2 만 없는 호스트 등)는 계속합니다.
- 관리자 ID·비밀번호를 직접 입력해 만든 호스트의 user2 가 "권한 미정" 으로 거부되던 결함을 고쳤습니다.
- 만들거나 바꾼 호스트 전부를 TUI 안에서 다시 점검해 결과에 합칩니다. 원래 결과 폴더의 `result.tsv`·`ok.txt`·`fail.tsv`·`retry.txt`·`profile_*.csv` 를 합친 결과로 바꾸고, 이전 파일은 `*_before.*` 로 보관합니다.

## 7. 처음 쓸 때 무엇을 준비하나? {#prepare}

- [ ] `bios.conf` 에 `user`(user1)와 `user2`, `user2_role` 이 있다.
- [ ] `pass.enc`·`key.bin`(`bash bios.sh encrypt`), `pass2.enc`(`bash bios.sh encrypt 2`)가 있다.
- [ ] user1 이 없는 서버를 만들려면 `rf.conf` 와 `rf.enc`(`bash bios.sh encrypt rf`)가 있다.
- [ ] `bash bios.sh access -dry-run` 과 서버 1대 시험으로 먼저 확인했다.
- [ ] cron 은 `bash bios.sh access -cron-line` 이 출력한 줄을 사람이 `crontab -e` 로 넣었다.
- [ ] 조치 뒤에는 랜덤한 서버 몇 대에 직접 로그인해 확인한다(도구는 참고용).

## 8. 문제가 생기면? {#trouble}

| 증상 | 확인할 것 |
| --- | --- |
| `조치할 호스트가 없습니다 (mgmt_account.log 확인)` | todo·보류 파일이 비었습니다. 정상입니다. 통신불가는 log 에만 있습니다. |
| fix 가 종료 코드 1 로 바로 끝난다 | cron 점검이 실행 중입니다(같은 잠금). 끝난 뒤 다시 실행합니다. |
| cron 로그에 `실행 안 함: 이유` 한 줄만 있다 | 설정 파일(`bios.conf`, `pass.enc` 등)이 없거나 읽을 수 없습니다. 이유를 보고 고칩니다. |
| 로그에 `미완료 N대` | 시간창 안에 다 못 했습니다. 다음 밤에 먼저 합니다. 계속 남으면 `-window` 끝 시각을 늘립니다. |
| `RESET_FAIL` | 비활성·잠긴 계정입니다. BMC 에서 직접 확인합니다(도구는 계정을 켜거나 잠금을 풀지 않음). |
| 모든 서버가 `로그인실패` 로 멈춘다 | 인증 차단이 동작했습니다. `pass.enc` 의 공통 비밀번호가 맞는지 먼저 확인합니다. |
| 수동 처리 대상 | 비활성 계정과 대소문자만 다른 계정명은 BMC 에서 직접 조치합니다. 관리자 비밀번호가 벤더 계정과 다른 새 서버는 5-1 의 서버별 관리자 계정으로 만듭니다. |
| `2순위 계정도 실패 (서버별 계정)` | 서버별 관리자 계정도 거부됐습니다. `rf.conf` 의 계정명과 `bash encrypt.sh rf-host <호스트>` 로 넣은 비밀번호를 확인합니다. |

## 9. 자주 묻는 질문 (FAQ) {#faq}

| 질문 | 답 |
| --- | --- |
| cron 점검이 BMC 를 바꾸나요? | 아니요. BMC 쓰기 0, 질문 0, 표준입력 읽기 0 입니다. 조치는 사람이 `fix` 로 합니다. |
| 비밀번호가 로그나 결과 파일에 남나요? | 아니요. log·todo·상태 파일·결과 파일에 비밀번호 문자열은 없습니다. 파일 권한은 0600 입니다. |
| 같은 서버를 매일 확인하나요? | 아니요. 정상이면 30일 뒤에 다시 확인합니다. 통신불가·이름 해석 실패만 다음 밤에 다시 봅니다. |
| Cisco UCSM 도 확인하나요? | 아니요. access·cron 은 Cisco XML 대상(UCSM·CIMC XML)을 뺍니다. |
| OS6 관리 서버에서 쓸 수 있나요? | 지금은 OS8 용 `bin/biostool` 만 씁니다. `biostool_os6` 은 최근 수정이 들어가 있지 않습니다. |
