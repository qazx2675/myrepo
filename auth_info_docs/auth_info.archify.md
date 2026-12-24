# auth_info 로 BMC 계정을 만들고 확인하려면 어떻게 하나요? {#auth-info}

`auth_info` 는 여러 서버의 BMC(iLO·iDRAC·XCC 등)에 공용 계정 user1·user2 를 만들고, 안 된 서버만 골라 다시 실행하는 도구입니다. **설치 → 대상 적기 → 1대 시험 → 전체 실행 → 남은 서버 처리** 순서로 씁니다.

- 계정은 `bash /opt/auth_info/account_create.sh` 로 만들고, 결과는 `auth_info` 화면에서 보고 이어서 처리합니다.
- BMC 에 쓰기 전에 항상 목록을 보여 주고 묻습니다. 있는 계정의 비밀번호를 바꾸는 질문은 따로 나오고 기본값은 `N` 입니다.
- 재부팅이나 BIOS 변경은 하지 않습니다. RHEL8 과 RHEL6 관리 서버에서 씁니다.

@answer scope="auth_info-dist 브랜치 ad6fa22(2026-12-24) 기준 · 화면은 모의 BMC 에서 실제로 실행한 결과(서버 이름·IP·계정은 시험값)"
@meta locale=ko
@source readme title="auth_info-dist README.md: 설치와 옵션" path=README.md
@source usage title="auth_info-dist 사용법.txt: 명령 모음" path=사용법.txt

## 1. 하려는 일에 맞는 명령은 무엇인가? {#commands}

| 하려는 일 | 명령 |
| --- | --- |
| 계획만 본다 (BMC 에 쓰지 않음) | `bash /opt/auth_info/account_create.sh -dry-run` |
| 계정을 확인하고 만든다 | `bash /opt/auth_info/account_create.sh` |
| 비밀번호까지 맞는지 실제 로그인으로 확인한다 | `bash /opt/auth_info/account_create.sh -verify` |
| 결과를 화면으로 본다 | `auth_info` |
| 안 된 서버만 다시 실행한다 | `auth_info` 에서 `r` |
| 고른 서버 1대만 실행한다 | `auth_info` 오른쪽 목록에서 고르고 `c` |
| 관리자 ID·비밀번호를 고친다 | `auth_info` 에서 `m` |
| 만들지 않고 로그인만 확인한다 | `bash /opt/auth_info/account_verify.sh -user2 -no-prompt` |
| 매일 점검할 crontab 줄을 본다 | `bash /opt/auth_info/account_verify.sh -cron-line` |

## 2. 전체 순서는 어떻게 되나? {#flow}

@workflow id=use-flow title="설치부터 남은 서버 처리까지"
| role frontend | 사람이 하는 일 |
| role backend | 도구가 하는 일 |
| role database | 결과 파일 |
| lane prep | 준비 (처음 한 번) |
| lane run | 실행 |
| lane after | 남은 서버 처리 |
| inst | install.sh ID·비밀번호 입력 | frontend | prep |
| list | user.txt 대상 적기 | frontend | prep |
| one | 1~2대로 시험 | frontend | run |
| all | account_create.sh 전체 실행 | backend | run |
| tsv | account_result.tsv | database | run |
| view | auth_info 결과 보기 | frontend | after |
| fixconf | m: ID·비밀번호 고치기 | frontend | after |
| rerun | r: 안 된 서버만 다시 | backend | after |
| check | 2~3대 직접 로그인 | frontend | after |
| inst > list | | |
| list > one | | |
| one > all | 정상이면 | emphasis |
| all > tsv | | |
| tsv > view | | |
| view > fixconf | 로그인 거부 | |
| view > rerun | 접속불가·건너뜀 | |
| fixconf > rerun | | |
| rerun > check | 남은 서버 없음 | emphasis |

@steps id=use-steps
| s1 | install.sh ID·비밀번호 입력 | 설치하면서 계정 ID 와 비밀번호를 묻습니다. Enter 로 건너뛰고 나중에 넣어도 됩니다. | use-flow | inst |
| s2 | user.txt 대상 적기 | 한 줄에 서버 하나를 적습니다. 처음에는 1~2대만 적습니다. | use-flow | list |
| s3 | 1~2대로 시험 | `-dry-run` 으로 계획을 보고, 실제로 만든 뒤 BMC 웹에 로그인해 봅니다. | use-flow | one |
| s4 | 전체 실행 | `user.txt` 를 전체 목록으로 늘려 다시 실행합니다. 이미 있는 계정은 다시 만들지 않습니다. | use-flow | all |
| s5 | auth_info 결과 보기 | 맨 위 `문제 N대` 와 왼쪽 분류로 무엇이 남았는지 봅니다. | use-flow | view |
| s6 | 남은 서버 처리 | 접속불가는 네트워크를 확인하고 `r`, 로그인 거부는 `m` 으로 고친 뒤 `r` 을 누릅니다. | use-flow | rerun |
| s7 | 2~3대 직접 로그인 | 서버 몇 대를 골라 BMC 웹에 새 계정으로 로그인해 봅니다. | use-flow | check |

## 3. 어떻게 설치하나? {#install}

`auth_info-dist` 브랜치를 폴더째 받아 관리 서버에 복사하고 root 로 실행합니다. Go 나 다른 패키지는 필요 없습니다. RHEL6 이면 RHEL6 용 실행 파일을 스스로 고릅니다.

```bash title="설치 (내려받은 폴더에서 root 로)"
bash install.sh                            # /opt/auth_info 에 설치, auth_info 명령 등록
bash install.sh --prefix /data/auth_info   # 다른 폴더에 설치할 때
```

설치 중에 아래를 차례로 묻습니다. 모두 Enter 로 건너뛸 수 있습니다.

| 질문 | 넣는 값 | 저장 위치 |
| --- | --- | --- |
| user1 ID | 모든 서버에 둘 공용 계정 | `/opt/auth_info/bios.conf` |
| user2 ID, 권한 | 두 번째 계정(없으면 Enter), 1·2·3 중 선택 | `/opt/auth_info/bios.conf` |
| user1·user2 비밀번호 | 만들 계정의 비밀번호 | `pass.enc`, `pass2.enc` (암호문) |
| 벤더별 관리자 ID | BMC 에 이미 있는 관리자 계정. 쓰는 벤더만 | `/etc/rf_tool/rf.conf` |
| 벤더별 관리자 비밀번호 | 키보드로 직접 입력 (붙여넣기 불가) | `rf.enc` (암호문) |

- **새 판으로 바꿀 때**: 새 폴더에서 `bash install.sh` 를 다시 실행합니다. 설정·비밀번호·결과는 그대로 두고 프로그램만 바꿉니다.
- **예전 redfish 폴더를 쓰고 있었다면**: `bios.conf`, `pass.enc`, `pass2.enc`, `rf.enc`, `key.bin` 을 `/opt/auth_info` 로 복사하면 다시 입력하지 않아도 됩니다. 다섯 파일은 한 폴더의 것을 함께 옮깁니다.
- `/etc/rf_tool/rf.conf` 가 이미 있으면 바꾸지 않습니다. 그 안의 벤더 비밀번호가 새 폴더에 없으면 설치 중에 묻습니다. 저장하지 않으면 명령이 오류로 멈춥니다.

## 4. 대상 서버는 어떻게 적나? {#targets}

`/opt/auth_info/user.txt` 에 `접속대상 hostname` 을 한 줄에 하나씩 적습니다. hostname 은 생략할 수 있습니다.

```text title="/opt/auth_info/user.txt 예시"
192.0.2.11 node01
node02-m node02
node03
```

| 적은 값 | 접속하는 곳 | 화면에 나오는 hostname |
| --- | --- | --- |
| `192.0.2.11 node01` | 192.0.2.11 | node01 |
| `node02-m node02` | hosts 파일의 `node02-m` 주소 | node02 |
| `node03` | hosts 파일의 `node03-m` 주소 | node03 |
| `192.0.2.14` | 192.0.2.14 | hosts 파일에서 거꾸로 찾음. 없으면 `-` |

- 이름은 `/etc/hosts` 에서만 찾습니다. DNS 서버에는 묻지 않습니다. 다른 파일을 쓰려면 `-hosts <파일>` 을 붙입니다.
- hostname 은 서버마다 다르게 적습니다. 같은 이름을 적어도 관리 IP 가 다르면 다른 서버로 처리하지만, 실행 화면에는 이름만 나와 구분하기 어렵습니다.
- 같은 서버를 IP 와 이름으로 두 번 적어도 관리 IP 가 같으면 한 번만 처리하고 1대로 셉니다.

## 5. 계정은 어떻게 만드나? {#create}

먼저 1~2대로 시험합니다. 계획을 보고, 만들고, BMC 웹에 로그인해 본 뒤 전체로 늘립니다.

```bash
bash /opt/auth_info/account_create.sh -dry-run   # 1) 계획만 본다
bash /opt/auth_info/account_create.sh            # 2) 목록을 보고 만든다
auth_info                                        # 3) 결과를 본다
```

@image id=shot-create path=term_ai_create.png alt="account_create.sh 실행 화면" caption="만들 계정과 덮어쓸 계정을 먼저 보여 주고 따로 묻습니다. 이 예는 생성은 y, 덮어쓰기는 n 으로 답한 화면입니다."

| 질문 | 뜻 | 답 |
| --- | --- | --- |
| `계정을 만들까요? [Y/n]` | 없는 계정을 새로 만듭니다. | Enter 또는 `y` 면 만듭니다. |
| `비밀번호를 덮어쓸까요? [y/N]` | 이미 있는 계정의 비밀번호를 설정값으로 바꿉니다. 이전 비밀번호로 되돌릴 수 없습니다. {caution:주의} | 확실할 때만 `y`. Enter 는 바꾸지 않음. |
| `서버 수 N 을(를) 입력하십시오` | 저장한 user1 비밀번호가 틀린 것 같다는 경고입니다. {bad:먼저 확인} | Enter 로 멈추고 11장의 순서로 확인합니다. |

@image id=shot-warn path=term_ai_warn.png alt="user1 비밀번호를 잘못 저장했을 때의 경고 화면" caption="user1 로 로그인된 서버가 한 대도 없을 때 나오는 경고. 비밀번호를 잘못 저장했으면 모든 서버가 이렇게 나옵니다. Enter 로 멈추십시오."

- **비밀번호를 새로 저장했으면 서버 1대에 user1 로 직접 로그인해 본 뒤 전체를 실행합니다.** 위 경고는 로그인되는 서버가 1대라도 있거나, 거부한 서버가 3대보다 적으면 나오지 않습니다.
- 만든 계정은 새 비밀번호로 바로 로그인해 봅니다. 로그인이 거부되면 이번에 만든 계정만 지웁니다.
- 옵션 없이 실행하면 user2 는 **있는지만** 봅니다. 비밀번호까지 맞는지 보려면 `-verify` 를 붙입니다.
- 비활성 계정, 대소문자만 다른 계정, 벤더 관리자와 이름이 같은 계정은 건드리지 않습니다.

## 6. auth_info 화면은 어떻게 보나? {#screen}

`auth_info` 는 가장 최근 결과를 엽니다. 어느 폴더에서 실행해도 됩니다. 왼쪽에서 상태를 고르면 오른쪽에 그 서버만 나옵니다.

@image id=shot-main path=term_ai_main.png alt="auth_info 결과 화면" caption="12대 중 문제 3대. 서버 한 대가 한 줄이고, user1·user2 상태를 함께 보여 줍니다."

| 보이는 것 | 뜻 |
| --- | --- |
| 맨 위 `문제 N대`, `정상 N대` | 계정 하나라도 문제면 `문제`, 모두 정상이면 `정상` 입니다. **전체 상황은 이 숫자로 판단합니다.** |
| 왼쪽 `정상 전체` | 정상인 계정이 하나라도 있는 서버입니다. 그래서 맨 위 `정상 N대` 보다 클 수 있습니다. |
| `서비스 IP` | hosts 파일에서 hostname 으로 찾은 주소. 없으면 `-` |
| `관리 IP` | 실제로 접속한 BMC 주소. 대수는 이 주소로 셉니다. |

| 키 | 하는 일 |
| --- | --- |
| `↑` `↓` `←` `→` `Tab` | 이동, 왼쪽·오른쪽 전환 |
| `Enter` | 고른 서버의 계정별 상세(실패 이유) |
| `1`~`7`, `0` | 분류로 바로 이동, 전체 |
| `/` | hostname·서비스 IP·관리 IP·상태 검색. `Esc` 로 지움 |
| `r` | 완료되지 않은 서버만 다시 실행 (7장) |
| `c` | 지금 목록에 계정 생성 1회. 오른쪽에서 고르면 그 1대만 |
| `m` | 관리자 계정·비밀번호 등 설정 (8장) |
| `o` | 다른 결과 파일 열기 |
| `s` / `S` | 지금 목록 저장 / 상태별 파일과 서버별 요약 저장 |
| `?` / `q` | 도움말 / 끝내기 |

`S` 로 저장하면 `/opt/auth_info/auth_info_out/` 에 상태별 `.tsv` 와 `summary.tsv` 가 생깁니다. `summary.tsv` 는 서버마다 한 줄, `hostname 서비스IP 관리IP [상태]` 형식입니다.

## 7. 안 된 서버만 다시 실행하려면? {#rerun}

`auth_info` 에서 `r` 을 누르면 완료되지 않은 서버만 다시 실행합니다. 세 가지를 물은 뒤 시작합니다.

@image id=shot-rerun path=term_ai_rerun.png alt="auth_info 에서 r 을 눌렀을 때의 질문" caption="1 시작, 2 로그인까지 확인, 3 기존 비밀번호 덮어쓰기. 3번은 확실하지 않으면 n 으로 답합니다."

- 서버마다 최대 3번, 로그인 거부(`AUTH_FAIL`)는 2번까지만 시도합니다.
- 끝나면 결과를 화면에 합치고 `/opt/auth_info` 에 완료 목록(`done_<시각>.list`)을, `auth_info_out/` 에 합친 결과(`merged_<시각>.tsv`)를 저장합니다.
- 나중에 전체 결과를 다시 보려면 `o` 를 누르고 `merged_<시각>.tsv` 를 고릅니다. `auth_info` 를 새로 열면 마지막에 실행한 일부 서버만 보일 수 있습니다.
- user1 로 로그인된 서버가 하나도 없고 3대 이상이 `NEED_RESET` 이면 `반복 중지` 라고 나오고 아무것도 바꾸지 않습니다. 비밀번호를 확인한 뒤, 맞으면 `c` 를 누르고 서버 수를 입력합니다.
- 로그인 거부가 이어져 `SKIPPED_AUTH_STOP` 이 나오면 멈춥니다. 계정이 잠기는 것을 막는 동작입니다. 비밀번호를 확인한 뒤 다시 실행합니다.

@image id=shot-done path=term_ai_done.png alt="재실행 결과 요약" caption="끝나면 완료·남음 대수와 저장한 파일 위치를 보여 줍니다."

## 8. 관리자 ID·비밀번호를 고치려면? {#menu}

`auth_info` 에서 `m` 을 누르고 번호를 고릅니다. 파일을 직접 고치지 않아도 됩니다.

@image id=shot-menu path=term_ai_menu.png alt="auth_info 의 m 설정 메뉴" caption="바꿀 내용을 먼저 보여 주고 y 를 누르면 저장합니다."

| 번호 | 언제 쓰나 |
| --- | --- |
| 1 벤더 관리자 계정 | 한 벤더의 서버가 모두 `AUTH_FAIL` 이거나 `NO_ADMIN` 일 때 |
| 2 서버별 관리자 계정 | 그 서버만 관리자 비밀번호가 다를 때(공장 기본값인 새 서버). 서버를 먼저 고르고 `m` 을 누르면 이름이 채워집니다. |
| 3 user1 / user2 계정 | 공용 계정의 ID·권한·비밀번호를 바꿀 때 |
| 4 로그인 확인 | 지금 목록의 서버에 실제로 로그인해 볼 때 |
| 5 문제 서버 조치 | cron 점검이 남긴 서버를 고칠 때 (10장) |
| 6 hosts 파일 | 이름을 찾는 파일을 바꿀 때 |

명령으로 바꾸려면 `bash /opt/auth_info/encrypt.sh`(user1), `encrypt.sh 2`(user2), `encrypt.sh rf dell`(벤더), `encrypt.sh rf-host <호스트>`(서버 1대)를 실행합니다.

## 9. 결과값은 무슨 뜻이고 무엇을 해야 하나? {#results}

| 결과값 | 뜻 | 할 일 |
| --- | --- | --- |
| `PRIMARY_OK` | user1 로 로그인됨 {good:정상} | 없음 |
| `PRESENT` | user2 가 있음. `-verify` 없이 실행했으면 비밀번호는 확인하지 않은 상태 {good:정상} | 비밀번호까지 보려면 `-verify` |
| `CREATED`, `PASS_RESET`, `ROLE_UPDATED` | 새로 만듦, 비밀번호 바꿈, 권한 바꿈 {good:정상} | 몇 대 직접 로그인 |
| `NEED_CREATE` | 계정이 없음. 아직 만들지 않음 {caution:할 일} | `r` 또는 `account_create.sh` |
| `NEED_RESET` | 계정은 있으나 설정한 비밀번호로 로그인되지 않음 {caution:확인} | 설정한 비밀번호가 맞는지 먼저 확인. 맞으면 덮어쓰기 `y` |
| `AUTH_FAIL` | 벤더 관리자 로그인 거부 {bad:실패} | `m` → 1(벤더 전체) 또는 2(그 서버만) |
| `NO_ADMIN` | 그 벤더의 관리자 계정을 넣지 않음 {bad:실패} | `m` → 1 |
| `UNREACHABLE`, `TIMEOUT` | BMC 에 접속되지 않음 {bad:실패} | 관리 IP·네트워크·BMC 전원 확인 뒤 `r` |
| `NO_HOSTS_ENTRY` | hosts 파일에 이름이 없음 {bad:실패} | hosts 파일에 `이름-m` 을 넣거나 `-hosts` 지정 |
| `BMC_ERROR`, `HTTP_ERROR` | BMC 가 오류로 답함. 계정이 있는지 없는지 모름 {caution:확인} | 잠시 뒤 `r`. 계속되면 BMC 상태 확인 |
| `ACCT_DISABLED` | 계정이 비활성 {caution:직접 처리} | BMC 웹에서 활성화한 뒤 `c` |
| `NAME_CASE_DIFF` | 대소문자만 다른 계정이 있음 {caution:직접 처리} | BMC 의 이름이나 `bios.conf` 의 ID 를 맞춤 |
| `SKIP_EXISTS` | 같은 ID 가 있으나 로그인은 확인하지 못함 {caution:확인} | `-verify` 로 다시 실행 |
| `NO_FREE_SLOT` | BMC 에 계정을 더 넣을 자리가 없음 {bad:실패} | 안 쓰는 계정을 BMC 웹에서 지움 |
| `REJECTED` | BMC 가 거부함 {bad:실패} | `Enter` 로 이유 확인. 비밀번호 규칙을 자주 확인 |
| `RESET_FAIL` | 비밀번호를 바꿨지만 로그인되지 않음 {bad:실패} | 계정 잠금 여부를 BMC 에서 확인 |
| `VERIFY_FAIL_ROLLED_BACK` | 만든 뒤 로그인이 안 되어 지움 {bad:실패} | BMC 의 계정 정책 확인 |
| `SKIPPED_AUTH_STOP` | 로그인 거부가 이어져 시도하지 않음 {caution:할 일} | 관리자 비밀번호 확인 뒤 `r` |

`summary.tsv` 에 `[둘 다 없음: BMC_ERROR]` 처럼 오류 이름이 함께 있으면 계정이 없다는 뜻이 아니라 **확인하지 못했다**는 뜻입니다.

## 10. 로그인 확인과 매일 점검은 어떻게 하나? {#verify}

만든 계정이 계속 로그인되는지 확인합니다. `-no-prompt` 를 붙이면 BMC 에 쓰지 않고 결과만 보여 줍니다.

```bash
bash /opt/auth_info/account_verify.sh -user2 -no-prompt   # 지금 바로 두 계정 확인
bash /opt/auth_info/account_verify.sh -cron-line          # crontab 에 넣을 줄 출력 (crontab -e 로 직접 넣음)
bash /opt/auth_info/bios.sh fix -dry-run                  # cron 이 찾은 서버의 조치 계획만 보기
bash /opt/auth_info/bios.sh fix                           # 목록을 보고 y 로 조치
```

- `-no-prompt` 없이 실행하면 user1 이 없는 서버에 계정을 만들지 묻습니다. **이 질문에는 비밀번호 경고가 나오지 않습니다.** 목록에 이미 계정이 있는 서버가 많이 보이면 저장한 비밀번호가 틀린 것일 수 있으니 `N` 으로 답합니다. 계정은 `account_create.sh` 로 만드는 것이 안전합니다.
- cron 점검은 서버마다 한 달에 한 번, 밤(00~08시)에 읽기만 합니다. 문제가 있는 서버는 `/opt/auth_info/mgmt_account_todo.txt` 에 남습니다.
- `fix` 는 전에 정상이던 서버 3대까지 user1 로 로그인해 보고, 저장한 비밀번호가 맞는지 먼저 확인합니다.
- `비밀번호(pass.enc)가 틀렸을 수 있습니다` 경고가 나오면 Enter 로 멈추고 11장의 순서로 확인합니다. 비밀번호가 맞으면 `fix` 를 다시 실행해 화면에 나온 서버 수를 입력합니다. `y` 로는 진행되지 않습니다.

## 11. 문제가 생기면? {#trouble}

모든 서버가 `NEED_RESET` 이거나 `user1 로그인실패` 이면 아래 순서로 확인합니다.

1. 질문에 `y` 를 누르지 않고 Enter 로 멈춥니다.
2. 서버 1대를 골라 BMC 웹에 user1 로 직접 로그인해 봅니다.
3. 로그인되면 저장한 비밀번호가 틀린 것입니다. `bash /opt/auth_info/encrypt.sh` 로 다시 저장합니다.
4. `bash /opt/auth_info/account_create.sh -dry-run` 으로 다시 확인합니다.

| 증상 | 확인할 것 |
| --- | --- |
| `[없음] bios.conf` 또는 `pass.enc` | 설치 때 건너뛴 값입니다. 화면에 나온 명령을 그대로 실행합니다. |
| 벤더 비밀번호가 없다는 오류로 멈춘다 | `rf.conf` 에 ID 만 있고 비밀번호가 없습니다. `bash /opt/auth_info/encrypt.sh rf <벤더>` 를 실행합니다. |
| 비밀번호 입력이 거부된다 | 관리자 비밀번호는 붙여넣을 수 없습니다. 키보드로 직접 입력합니다. |
| `auth_info` 가 결과 파일이 없다고 한다 | `account_create.sh` 를 한 번 실행해야 결과가 생깁니다. |
| `r` 이 `반복 중지` 로 끝나거나, 덮어쓰기에 `y` 를 했는데 `NEED_RESET` 이 남는다 | `r` 이 비밀번호가 틀린 것으로 보고 바꾸지 않은 것입니다. 비밀번호가 맞는지 확인한 뒤 `c` 를 누르고 서버 수를 입력합니다. |
| 화면에 일부 서버만 보인다 | 마지막 실행 결과가 열렸습니다. `o` 를 눌러 `merged_<시각>.tsv` 를 고릅니다. |
| 접속불가 서버가 많다 | 관리 서버에서 관리망으로 가는 길이 막혔는지 확인합니다. 동시 접속을 `-j 30` 처럼 줄여 봅니다. |

## 12. 자주 묻는 질문 (FAQ) {#faq}

| 질문 | 답 |
| --- | --- |
| 실행하면 서버가 재부팅되나요? | 아니요. BMC 계정만 다룹니다. 재부팅·BIOS 변경 기능은 없습니다. |
| 두 번 실행해도 되나요? | 네. 이미 있는 계정은 다시 만들지 않습니다. |
| 묻지 않고 실행할 수 있나요? | `-y` 를 붙이면 없는 계정만 묻지 않고 만듭니다. 있는 비밀번호는 바꾸지 않습니다. user1 비밀번호가 틀린 것 같으면 만들지도 않고 `NEED_CREATE` 로 남깁니다. `-y -overwrite` 는 있는 비밀번호도 묻지 않고 바꾸므로 평소에는 쓰지 않습니다. `fix -y` 도 비밀번호가 틀린 것 같으면 user1 을 바꾸지 않습니다. |
| 비밀번호가 파일에 남나요? | 암호문(`*.enc`)으로만 남습니다. `key.bin` 이 푸는 열쇠이므로 함께 밖으로 내보내지 않습니다. |
| 대수가 user.txt 줄 수와 다릅니다. | 같은 관리 IP 는 1대로 셉니다. 중복으로 뺀 줄은 실행할 때 `알림:` 으로 보여 줍니다. |
| 계정이 잠기지 않나요? | 로그인 거부가 3번(`auth_fail_stop`) 이어지면 새 서버 접속을 멈춥니다. 이 값을 `0` 으로 끄지 마십시오. 비밀번호 오입력 경고도 함께 꺼집니다. |
| 결과를 그대로 믿어도 되나요? | 참고용입니다. 만든 뒤에는 서버 몇 대에 직접 로그인해 확인하십시오. |
