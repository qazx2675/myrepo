# 관리망 BMC 계정은 어떻게 점검하고 조치하나요? (redfish) {#redfish-guide}

관리망 계정 점검은 모든 BMC 에서 공용 계정으로 실제 로그인되는지 확인하고, 안 되는 서버를 찾아 고치는 기능입니다. `auth_info verify`, `auth_info verify -cron`, `auth_info fix` 세 명령으로 씁니다.

- **바로 확인**: `auth_info verify` 로 지금 로그인되는지 봅니다. 기본은 user1 만 보고, user2 는 `-user2`, 권한은 `-role` 을 붙입니다.
- **매일 점검**: `auth_info verify -cron` 을 crontab 에 넣으면 서버마다 한 달에 한 번씩 읽기 전용으로 확인합니다.
- **조치**: `auth_info fix` 가 문제 서버를 원인별로 묶어 보여 주고, `y` 를 누른 것만 고칩니다.
- **`auth_info` 가 실행합니다**: 예전처럼 `bash bios.sh access`·`fix`·`account`·`passwd` 를 입력해도 `auth_info` 가 실행되고, 이미 넣은 crontab 줄도 그대로 됩니다. `bios.sh` 없이 `auth_info` 만 설치한 서버에서도 똑같이 씁니다. 설치 방법과 결과 화면은 `auth_info` 사용 안내에 있습니다.

@answer scope="auth_info-dist 브랜치 c7d46b7, bios-collect 브랜치 8b08ab8(2026-12-25) 기준 · 터미널 화면은 모의 BMC 에서 실제로 실행한 결과(계정·IP 는 시험값)"
@meta locale=ko
@source readme title="README.md 2.12: 계정 생성, access, cron, fix" path=.claude/HPC/redfish/README.md
@source spec title="ACCOUNT_SPEC.md: 계정 사양" path=.claude/HPC/redfish/ACCOUNT_SPEC.md
@source verify title="auth_info verify: 로그인 확인·cron 래퍼" path=.claude/HPC/redfish/account_verify.sh
@source fix title="auth_info fix: 조치 래퍼" path=.claude/HPC/redfish/account_fix_crontab.sh

## 1. 하려는 일에 맞는 명령은 무엇인가? {#commands}

| 하려는 일 | 명령 | BMC 쓰기 |
| --- | --- | --- |
| 지금 user1 로 로그인되는지 확인한다 | `auth_info verify -no-prompt` | 없음 |
| 확인하고, 없는 계정을 바로 만든다 | `auth_info verify` | `y` 일 때만 |
| user2 도 확인한다 | `auth_info verify -user2` | `y` 일 때만 |
| crontab 에 넣을 줄을 본다 | `auth_info verify -cron-line` | 없음 |
| cron 이 찾은 문제 서버를 고친다 | `auth_info fix` | `y` 일 때만 |
| 고칠 계획만 본다 | `auth_info fix -dry-run` | 없음 |
| cron 이 찾은 서버에 계정을 만든다 | `auth_info create -from mgmt_account_todo.txt` | 확인 질문 후 |
| 서버 1대만 다른 관리자 계정을 쓴다 | `auth_info encrypt rf-host <호스트>` | 없음 (로컬 파일) |

## 2. 관리망 계정 점검은 어떤 순서로 쓰나? {#flow}

@workflow id=acct-flow title="관리망 계정 점검·조치 흐름"
| role backend | 자동 (읽기 전용) |
| role frontend | 사람이 실행 |
| role database | 기록 파일 |
| role external | 결과 |
| lane night | 매일 밤 cron (00~08시) |
| lane file | 남는 파일 |
| lane day | 낮에 사람이 조치 |
| cron | auth_info verify -cron | backend | night |
| state | state/account_check.tsv | database | file |
| log | mgmt_account.log | database | file |
| todo | mgmt_account_todo.txt | database | file |
| fix | auth_info fix | frontend | day |
| ask | 케이스별 목록 → [y/N] | frontend | day |
| act | 생성·권한·비밀번호 조치 | backend | day |
| recheck | 다시 확인 정상일 때만 성공 | external | day |
| cron > state | 마지막 확인 날짜 | |
| cron > log | 정상 외만 기록 | |
| cron > todo | 조치 필요만 | emphasis |
| todo > fix | | |
| fix > ask | | |
| ask > act | y | emphasis |
| act > recheck | | |
| recheck > state | 성공·실패 횟수 | dashed |

@steps id=acct-steps
| a1 | auth_info verify -cron | 상태 파일에 없거나 마지막 확인 날짜가 30일 이상 지난 호스트만 확인합니다. 호스트당 user1 로그인 1회(`-user2` 면 user2 도 1회), BMC 쓰기 0, 질문 0 입니다. | acct-flow | cron |
| a2 | mgmt_account.log | 실행 요약, 툴 부하(CPU·메모리 평균·최대), 정상이 아닌 호스트만 한 줄씩 이어 붙입니다. | acct-flow | log |
| a3 | mgmt_account_todo.txt | 지금 조치가 필요한 호스트(user1없음·로그인실패, `-user2` 면 user2없음, `-role` 이면 권한다름)만 매번 다시 씁니다. 통신불가·확인불가는 log 에만 있습니다. | acct-flow | todo |
| a4 | auth_info fix | 사람이 터미널에서 실행합니다(cron 에 넣지 않음). 먼저 읽기 전용으로 다시 확인해 이미 고쳐진 호스트는 뺍니다. | acct-flow | fix |
| a5 | 케이스별 목록 → [y/N] | 케이스 1~3 은 한 번 묻고, user1 비밀번호 재설정(케이스 4)은 따로 한 번 더 묻습니다. 기본은 N 입니다. | acct-flow | ask |
| a6 | 다시 확인 정상일 때만 성공 | 조치한 호스트를 다시 읽기 전용으로 확인해 정상일 때만 성공으로 셉니다. | acct-flow | recheck |

## 3. 로그인 확인(verify)은 어떻게 하나? {#access}

`bios.conf` 의 1순위 계정(user1)으로 서버마다 실제 로그인해 봅니다. 기본은 user1 이 있고 로그인되는지만 보고, 두 번째 계정(user2)은 `-user2`, 권한은 `-role` 을 줄 때만 봅니다. 접근이 안 되는 서버만 목록으로 보여 주고 `[y/N]` 으로 묻습니다. 확인은 읽기 전용이고 계정마다 호스트당 로그인 1회입니다(재시도 없음, 계정 잠금 방지).[](source:verify)

| 명령 | 하는 일 |
| --- | --- |
| `auth_info verify -dry-run` | 확인하고, 만들거나 재설정할 계획만 출력합니다. BMC 에 쓰지 않습니다. |
| `auth_info verify` | user1 확인 → 목록 → `[y/N]` 없는 user1 생성. user2·권한은 보지 않습니다. |
| `auth_info verify -user2` | user2 도 확인 → `[y/N]` 생성 → `[y/N]` user2 비밀번호 재설정. 이미 있는 user2 의 권한은 보지 않습니다. |
| `auth_info verify -role` | user1 권한이 Administrator 인지 봅니다. 다르면 `권한다름` 보고만 하고 바꾸지 않습니다. |
| `auth_info verify -user2 -role` | user2 권한을 `user2_role` 과 비교해 다르면 바꾸고, user1 권한도 봅니다. |
| `auth_info verify -no-prompt` | 묻지 않고 확인 결과만 남깁니다(`account_verify.tsv`). |
| `auth_info verify -from mgmt_account_todo.txt` | cron 이 남긴 todo 의 호스트만 확인합니다. |

| 상황 | 동작 |
| --- | --- |
| user1 이 안 됨 | `rf.conf` 의 벤더 admin 으로 user1 을 만듭니다(`-user2` 면 user2 도). 그것도 거부되면 관리자 ID·비밀번호를 직접 입력해 만듭니다(최대 3회). |
| user2 가 없음 (`-user2`) | user1 세션으로 user2 만 만듭니다(화면 `생성됨`). |
| user2 로그인 실패 (`-user2`) | 묻고 `y` 이면 user1 세션으로 user2 비밀번호를 `pass2.enc` 값으로 재설정합니다(화면 `비밀번호 재설정됨`). 비활성·잠긴 계정은 `재설정했지만 로그인 안 됨` 입니다. |
| 통신 오류 | 로그인 실패가 아니라 `user2 로그인 확인 안 됨`, `응답 없음` 으로 나옵니다. 재설정 대상에서 뺍니다. |

- **`비밀번호(pass.enc)가 틀렸을 수 있습니다` 경고가 나오면** Enter 로 멈추고 서버 1대에 user1 로 직접 로그인해 확인합니다. 맞으면 다시 실행해 `y` 대신 화면에 나온 서버 수를 입력합니다. 경고가 나오지 않는 경우는 5장의 `fix` 와 같습니다.

@image id=shot-access-user1 path=term_rf_access_user1.png alt="bash bios.sh access 를 입력해 auth_info verify 가 실행된 화면" caption="예전 명령 bash bios.sh access 를 입력한 화면. 첫 줄에 auth_info verify 를 실행한다고 알려 줍니다. 기본은 user1 만 확인합니다."

@image id=shot-access path=term_rf_access.png alt="auth_info verify -user2 실행 화면" caption="-user2 를 줬을 때: 없는 계정은 만들고(4대), 로그인이 안 되는 user2 는 비밀번호를 다시 설정합니다(svr008). svr005 처럼 user1 이 이미 있는데 비밀번호가 다른 서버는 만들지 않고 이유를 보여 줍니다."

## 4. cron 점검은 어떻게 등록하고 무엇을 남기나? {#cron}

수만 대 관리망 BMC 의 user1 접근(옵션을 붙이면 user2·권한도)을 **한 달에 한 번씩** 밤(00:00~08:00)에 읽기 전용으로 확인합니다. 질문이 없으므로 crontab 에 넣을 수 있습니다.

```bash title="cron 관련 명령"
auth_info verify -cron-line      # crontab 에 넣을 줄만 출력 (사람이 crontab -e 로 넣음, user1 만)
auth_info verify -cron-line -user2 -role   # user2·권한까지 보는 줄
auth_info verify -cron           # 한 번 실행 (cron 이 부르는 것과 같음)
auth_info verify -cron -window 06:00   # 시간창 끝 시각 바꾸기 (기본 08:00)
```

| 규칙 | 내용 |
| --- | --- |
| 점검 예정 | 상태 파일에 없거나, 마지막 확인 날짜가 30일 이상 지난 호스트만. `user.txt` 에 새로 넣은 호스트는 다음 밤에 확인합니다. |
| 다시 확인 | 통신불가와 이름 해석 실패는 날짜를 넣지 않아 다음 밤에 다시 봅니다. 로그인실패는 날짜를 넣어 매일 다시 시도하지 않습니다(계정 잠금 방지). |
| 로그 파일 | `mgmt_account.log` 에 이어 쓰고, 달이 바뀌면 지난달 것을 `mgmt_account_YYYYMM.log` 로 나눕니다. 결과와 로그가 100MB 를 넘으면 가장 오래된 것부터 지웁니다. `run_history.txt`(년월일시분 hostname 또는 IP)는 지우지 않습니다. |
| 시간창 | 07:55 이후에는 새 호스트를 시작하지 않습니다. 못 한 호스트는 로그에 `미완료 N대` 로 남고 다음 밤에 먼저 합니다. |
| 동시 수 | 5~30 사이에서 1분마다 자동으로 다시 계산합니다. BMC 한 대에 세션은 1개입니다. |
| 대상과 태그 | 대수는 출력 줄이 아니라 대상 서버 수입니다. `user.txt` 둘째 칸의 태그(`svr` 처럼 숫자가 없는 말)는 호스트 이름으로 쓰지 않습니다. |
| 인증 차단 | 이전에 정상이던 호스트 최대 `auth_fail_stop`(기본 3)대로 user1 을 먼저 확인합니다. 모두 인증 실패면 그날은 멈춥니다(공통 비밀번호가 틀려 수만 대가 잠기는 것을 막음). |
| 중복 실행 | `state/account_cron.lock` 으로 막습니다. 끝난 프로세스의 잠금은 회수합니다. |
| 상태 5종 | `통신불가`, `user1없음`·`user2없음`, `권한다름`, `로그인실패`, `확인불가`. 정상은 로그에 남기지 않습니다. `user2없음` 은 `-user2`, `권한다름` 은 `-role` 일 때만 나옵니다. |
| crontab 줄의 옵션 | 옵션이 없으면 user1 만 봅니다. user2 와 권한도 보려면 줄의 `-cron` 뒤에 `-user2 -role` 을 붙입니다. 옵션을 빼면 user2·`권한다름` 행은 todo 에서 빠집니다. |

@image id=shot-cron path=term_rf_cron.png alt="auth_info verify -cron 실행과 mgmt_account.log, todo" caption="cron: 12대 중 정상 외 8대(통신불가 1 + 조치 필요 7). todo 에는 조치가 필요한 7대만 들어갑니다."

## 5. 조치(fix)는 어떻게 하나? {#fix}

`auth_info fix` 는 `mgmt_account_todo.txt` 와 보류 로그 `mgmt_account_hold.txt` 를 읽어 케이스별로 한 번에 조치합니다. 재부팅·BIOS 변경은 하지 않습니다.[](source:fix)

| # | 상태 | 조치 | 확인 |
| --- | --- | --- | --- |
| 1 | user1 없음 | `rf.conf` 벤더 admin 으로 user1 생성(`-user2` 면 user1+user2) | 목록 보고 한 번 `[y/N]` |
| 2 | user2 없음·권한 다름 (`-user2`, 권한은 `-user2 -role`) | user1 세션으로 user2 생성·권한 변경 | 1과 같은 `[y/N]` |
| 3 | user2 로그인 실패 (`-user2`) | user1 세션으로 user2 비밀번호를 `pass2.enc` 값으로 재설정 | 1과 같은 `[y/N]` |
| 4 | user1 로그인 실패(계정은 있음) | `rf.conf` 벤더 admin 으로 user1 비밀번호를 `pass.enc` 값으로 재설정 | 따로 한 번 더 `[y/N]` {caution:비밀번호 변경} |
| 5 | 통신불가 | 조치 없음 | 결과표에만 |

- 기본 `fix` 는 todo 에 남은 user2 행을 user1 만 다시 확인해 정상이면 `이미 정상` 으로 todo 에서 뺍니다. user2 케이스를 조치하려면 `fix -user2` 를 씁니다.
- `-role` 로 찾은 user1 권한 다름은 자동으로 바꾸지 않고 `user1 권한 다름 (수동)` 안내만 합니다. 안내에 나온 확인 명령은 `-user2`·`-role` 이 붙은 그대로 실행합니다.
- 조치 전에 전에 정상이던 서버 3대까지 user1 로 로그인해 보고, 저장한 비밀번호(`pass.enc`)가 맞는지 확인합니다.
- **`비밀번호(pass.enc)가 틀렸을 수 있습니다` 경고가 나오면** Enter 로 멈추고 서버 1대에 user1 로 직접 로그인해 확인합니다. 틀렸으면 `auth_info encrypt` 로 다시 저장합니다. 맞으면 `fix` 를 다시 실행해 `y` 대신 화면에 나온 서버 수를 입력합니다.
- 전에 정상이던 기록이 없는 첫 실행에서는 거부한 서버가 3대보다 적으면 이 경고가 나오지 않습니다. 비밀번호를 새로 저장했으면 1대는 직접 로그인해 봅니다.
- 케이스 4 에서 `N` 이면 바꾸지 않고 보류 로그에 남깁니다. 다음 `fix` 때 다시 제안합니다.
- 실패가 있으면 `실패 N대만 다시 조치할까요? [y/N]` 을 묻습니다.
- 같은 호스트가 2번 이상 실패하면 제안을 멈출지 묻고, `y` 이면 BMC 웹에서 직접 고치는 방법을 출력합니다. todo 에는 `#muted` 로 남고, 다음 점검에서 정상이면 자동으로 풀립니다.
- `todo` 는 손으로 고쳐도 됩니다. 읽을 수 없는 줄은 그 줄만 건너뜁니다.

| 명령 | 하는 일 |
| --- | --- |
| `auth_info fix -dry-run` | 조치 계획만 출력. BMC·상태·todo·보류 파일을 바꾸지 않습니다. |
| `auth_info fix -no-prompt` | 케이스별 목록만 출력 |
| `auth_info fix -y` | 묻지 않고 조치(user1 재설정 포함). 비밀번호가 틀린 것 같으면 user1 은 만들지도 바꾸지도 않습니다. 2회 실패 제안 중지 질문은 자동으로 답하지 않습니다. |

@image id=shot-fix path=term_rf_fix.png alt="auth_info fix -user2 의 목록과 질문" caption="fix -user2: 케이스별 목록을 보고 답합니다. 이 예는 케이스 1~3 은 y, user1 비밀번호 재설정(케이스 4)은 Enter 로 보류한 화면입니다."

@image id=shot-fix-done path=term_rf_fix_done.png alt="auth_info fix -user2 의 조치 결과" caption="조치가 끝난 뒤: 성공 5대는 다시 확인해 정상인 서버, 보류 1대는 비밀번호를 바꾸지 않은 서버, 미조치 1대는 관리자 계정을 입력하지 않은 서버입니다."

접속하는 동안 진행 줄에 `동시 100/최대 300` 처럼 지금 수와 올릴 수 있는 최대가 나옵니다. `+`·`-` 나 숫자와 `Enter` 로 바꿀 수 있습니다(`verify`·`create`·`passwd` 도 같고, cron 은 키를 받지 않음).

## 5-1. cron 결과로 계정을 만들고, 벤더 계정이 안 되는 서버는 어떻게 하나? {#host-admin}

`auth_info create -from <파일>` 은 cron 점검이 남긴 파일의 호스트만 점검해 없는 계정을 만듭니다. 있는 계정의 비밀번호를 바꿀지는 따로 묻습니다(기본 `N`). `user.txt` 는 필요 없습니다.

| `-from` 에 줄 수 있는 파일 | 읽는 칸 |
| --- | --- |
| `mgmt_account_todo.txt`, `mgmt_account_hold.txt` | 첫 열. `#muted`(제안 중지) 줄은 만들지 않습니다. |
| `mgmt_account.log` | 날짜·시각 다음 열. `===` 요약 줄과 들여 쓴 줄은 무시하고 같은 호스트는 한 번만 봅니다. |

공장 기본값 그대로인 새 서버처럼 `rf.conf` 의 벤더 계정이 안 되는 서버만, 서버별 관리자 계정을 적어 둡니다. 그 서버는 점검·cron·`account`·`fix` 모두에서 그 계정을 씁니다.

```bash title="서버별 관리자 계정 (호스트·계정은 예시 값)"
# 1) rf.conf 에 서버마다 한 줄 (user.txt·todo 에 적힌 이름 그대로, 대소문자 무시)
host:node-a12_user=Administrator
# 2) 그 서버 관리자 비밀번호를 rf.enc 의 host:<호스트> 항목에 저장
auth_info encrypt rf-host node-a12
# 3) cron 결과를 대상으로 다시 만들기
auth_info create -from mgmt_account_todo.txt
```

| 항목 | 내용 |
| --- | --- |
| 우선순위 | 서버별 계정이 있으면 그것만 1회 시도합니다. 벤더 계정으로 다시 시도하지 않습니다(계정 잠금 방지). |
| 비밀번호 없음 | `rf.enc` 에 비밀번호가 없으면 그 서버만 벤더 계정으로 시도하고 `경고:` 한 줄을 남깁니다. cron 은 `mgmt_account.log` 에 남깁니다. {caution:경고 확인} |
| 결과 표시 | 서버별 계정도 안 되면 사유가 `2순위 계정도 실패 (서버별 계정)` 입니다. |
| 생성 순서 | `2순위 계정도 안 됨` 으로 남은 서버는 뒤로 미루고 인증 차단기에 세지 않습니다. 끝에 그런 서버 목록과 서버별 계정 적는 방법을 보여 줍니다. |

## 6. BIOS 점검 화면에서 바로 계정을 만들려면? {#tui-account}

`bash bios.sh`(TUI) 로 BIOS 를 점검하면, 끝날 때 user1 이 없는 서버에 계정을 만들지 묻습니다. 묻는 조건과 질문은 `bios.sh` 화면에 나오고, 만드는 일은 `auth_info` 가 합니다. `auth_info` 가 없으면 점검·비교·수정은 그대로 되고 계정만 만들지 못합니다.

1. 목록을 보고 `y` 나 Enter 를 누르면 벤더 관리자 계정으로 만듭니다. 만들지 않으려면 `n` 을 누릅니다.
2. 벤더 관리자 계정이 거부되면 관리자 ID·비밀번호를 묻습니다. 비밀번호는 `*` 로 보입니다.
3. ID 칸에서 그냥 Enter 를 누르면 그 서버들을 건너뛸지 묻고, 남은 서버를 계속합니다.
4. 만든 서버는 바로 다시 점검해 결과 파일에 합칩니다. 이전 파일은 `*_before.*` 로 남습니다.

`비밀번호(pass.enc)가 틀렸을 수 있습니다` 경고가 나오면 `y`·Enter 대신 서버 수를 입력해야 만듭니다. 입력하지 말고 멈춘 뒤, 서버 1대에 user1 로 직접 로그인해 확인합니다. 틀렸으면 `auth_info encrypt` 로 다시 저장합니다.

기본은 user1 만 봅니다. user2 도 만들려면 `bash bios.sh -user2`, user2 권한까지 맞추려면 `-user2 -role` 을 붙입니다.

## 7. 처음 쓸 때 무엇을 준비하나? {#prepare}

- [ ] `bios.conf` 에 `user`(user1)가 있다. `-user2` 를 쓸 때만 `user2`, `user2_role` 도 있다.
- [ ] `pass.enc`·`key.bin`(`auth_info encrypt`)이 있다. `-user2` 를 쓸 때만 `pass2.enc`(`auth_info encrypt 2`)도 있다.
- [ ] 관리 서버에 `auth_info` 를 설치했다(`bash install.sh`). `bios.sh` 도 쓰면 설치할 때 함께 쓰기로 골라 비밀번호 파일을 같이 쓴다.
- [ ] crontab 줄에 `-user2 -role` 을 붙일지 정했다(붙이지 않으면 user1 만 확인).
- [ ] user1 이 없는 서버를 만들려면 `rf.conf` 와 `rf.enc`(`auth_info encrypt rf`)가 있다.
- [ ] `auth_info verify -dry-run` 과 서버 1대 시험으로 먼저 확인했다.
- [ ] cron 은 `auth_info verify -cron-line` 이 출력한 줄을 사람이 `crontab -e` 로 넣었다.
- [ ] 조치 뒤에는 랜덤한 서버 몇 대에 직접 로그인해 확인한다(도구는 참고용).

## 8. 문제가 생기면? {#trouble}

| 증상 | 확인할 것 |
| --- | --- |
| `조치할 호스트가 없습니다 (mgmt_account.log 확인)` | todo·보류 파일이 비었습니다. 정상입니다. 통신불가는 log 에만 있습니다. |
| `auth_info 를 찾지 못했습니다` 라고 나온다 | `bash bios.sh access`·`fix` 를 실행했는데 `auth_info` 가 없습니다. 메뉴에서 설치 방법을 보거나 폴더를 입력합니다. cron 은 `mgmt_account.log` 에 이유를 남깁니다. |
| fix 가 종료 코드 1 로 바로 끝난다 | cron 점검이 실행 중입니다(같은 잠금). 끝난 뒤 다시 실행합니다. |
| cron 로그에 `실행 안 함: 이유` 한 줄만 있다 | 설정 파일(`bios.conf`, `pass.enc` 등)이 없거나 읽을 수 없습니다. 이유를 보고 고칩니다. |
| 로그에 `미완료 N대` | 시간창 안에 다 못 했습니다. 다음 밤에 먼저 합니다. 계속 남으면 `-window` 끝 시각을 늘립니다. |
| `재설정했지만 로그인 안 됨` (`RESET_FAIL`) | 비활성·잠긴 계정입니다. BMC 에서 직접 확인합니다(도구는 계정을 켜거나 잠금을 풀지 않음). |
| 모든 서버가 `로그인실패` 로 멈춘다 | 인증 차단이 동작했습니다. `pass.enc` 의 공통 비밀번호가 맞는지 먼저 확인합니다. |
| 수동 처리 대상 | 비활성 계정과 대소문자만 다른 계정명은 BMC 에서 직접 조치합니다. 관리자 비밀번호가 벤더 계정과 다른 새 서버는 5-1 의 서버별 관리자 계정으로 만듭니다. |
| user2·권한 문제가 todo 에 안 나온다 | 기본은 user1 만 봅니다. crontab 줄과 `fix` 에 `-user2`(권한까지면 `-user2 -role`)를 붙였는지 확인합니다. 바로 보려면 `auth_info verify -user2` 를 실행합니다. |
| `-user2` 를 줬더니 `user2=` 가 없다며 멈춘다 | `-user2` 일 때만 `bios.conf` 의 `user2=` 와 `pass2.enc` 가 필요합니다. user1 만 볼 때는 옵션을 빼고 실행합니다. |
| 권한이 `확인불가` 로 나온다 | `-role` 에서 user1 권한을 판정하지 못했습니다(계정 목록을 못 읽음, 목록에 user1 이 없음, 벤더 권한 이름을 모름). BMC 에서 직접 확인합니다. |
| `2순위 계정도 실패 (서버별 계정)` | 서버별 관리자 계정도 거부됐습니다. `rf.conf` 의 계정명과 `auth_info encrypt rf-host <호스트>` 로 넣은 비밀번호를 확인합니다. |

## 9. 자주 묻는 질문 (FAQ) {#faq}

| 질문 | 답 |
| --- | --- |
| cron 점검이 BMC 를 바꾸나요? | 아니요. BMC 쓰기 0, 질문 0, 표준입력 읽기 0 입니다. 조치는 사람이 `fix` 로 합니다. |
| 비밀번호가 로그나 결과 파일에 남나요? | 아니요. log·todo·상태 파일·결과 파일에 비밀번호 문자열은 없습니다. 파일 권한은 0600 입니다. |
| 같은 서버를 매일 확인하나요? | 아니요. 정상이면 30일 뒤에 다시 확인합니다. 통신불가·이름 해석 실패만 다음 밤에 다시 봅니다. |
| Cisco UCSM 도 확인하나요? | 아니요. verify·cron 은 Cisco XML 대상(UCSM·CIMC XML)을 뺍니다. |
| RHEL6 관리 서버에서 쓸 수 있나요? | 네. `auth_info` 배포판에는 RHEL6 용 실행 파일도 들어 있고 스스로 고릅니다. `bios.sh` 의 `bin/biostool` 은 RHEL8 용입니다. |
