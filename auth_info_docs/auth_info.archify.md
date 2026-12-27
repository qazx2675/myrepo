# auth_info 로 BMC 계정을 만들고 확인하려면 어떻게 하나요? {#auth-info}

`auth_info` 는 여러 서버의 BMC(iLO·iDRAC·XCC 등)에 공용 계정 user1·user2 를 만들고, 안 된 서버만 골라 다시 실행하는 도구입니다. **설치 → 대상 적기 → 1대 시험 → 전체 실행 → 남은 서버 처리** 순서로 씁니다.

- 계정은 `auth_info create` 로 만들고, 결과는 `auth_info` 화면에서 보고 이어서 처리합니다.
- **혼자서도 작동합니다.** BIOS 점검 도구(`bios.sh`)가 없는 서버에 이것만 설치해도 됩니다. 함께 쓰면 비밀번호 파일을 같이 쓰고, `bios.sh` 점검에서 로그인에 실패한 서버의 계정을 `auth_info` 가 만듭니다.
- BMC 에 쓰기 전에 항상 목록을 보여 주고 묻습니다. 있는 계정의 비밀번호를 바꾸는 질문은 따로 나오고 기본값은 `N` 입니다.
- 재부팅이나 BIOS 변경은 하지 않습니다. RHEL8 과 RHEL6 관리 서버에서 씁니다.

@answer scope="auth_info-dist 브랜치 15b36944(2026-12-26) 기준 · 화면은 모의 BMC 에서 실제로 실행한 결과(서버 이름·IP·계정은 시험값)"
@meta locale=ko
@source readme title="auth_info-dist README.md: 설치와 옵션" path=README.md
@source usage title="auth_info-dist 사용법.txt: 명령 모음" path=사용법.txt

## 1. 하려는 일에 맞는 명령은 무엇인가? {#commands}

| 하려는 일 | 명령 |
| --- | --- |
| 계획만 본다 (BMC 에 쓰지 않음) | `auth_info create -dry-run` |
| 계정을 확인하고 만든다 | `auth_info create` |
| 비밀번호까지 맞는지 실제 로그인으로 확인하며 만든다 | `auth_info create -verify` |
| 결과를 화면으로 본다 | `auth_info` |
| 안 된 서버만 다시 실행한다 | `auth_info` 에서 `r` |
| 고른 서버 1대만 실행한다 | `auth_info` 오른쪽 목록에서 고르고 `c` |
| 만들지 않고 로그인만 확인한다 | `auth_info verify -user2 -no-prompt` |
| 매일 점검할 crontab 줄을 본다 | `auth_info verify -cron-line` |
| cron 점검이 찾은 서버를 고친다 | `auth_info fix` |
| user1 비밀번호를 모든 BMC 에서 바꾼다 | `auth_info passwd` (먼저 `-dry-run`) |
| 비밀번호를 저장한다 | `auth_info encrypt` (user2 는 `2`, 벤더는 `rf dell`, 서버 1대는 `rf-host <호스트>`) |
| 관리자 계정 파일(`rf.conf`)을 고른다 | `auth_info rf-conf` |
| 저절로 맞지 않을 때 한글 화면 방식을 고른다 | `auth_info korean` |
| 다른 서버를 거쳐 BMC 에 접속한다 | 모든 명령에 `-J <경유서버>` (`-J` 만 적으면 `REDFISH_SSH_JUMP` 사용, 적지 않으면 직접 접속) |
| 하드웨어 상태를 본다 | `auth_info hw` (별도 툴 `hw_info` 실행) |
| 옵션과 실행 결과 예시를 본다 | `auth_info -h create` (`verify`, `fix`, `passwd`, `encrypt` 도 같음), 스크립트 `-h`/`--help` (도움말만 출력하고 종료) |

`bash bios.sh account`·`access`·`fix`·`passwd` 와 `account_create.sh` 같은 이름으로 실행해도 `auth_info` 가 실행됩니다. 이미 넣은 crontab 줄도 그대로 됩니다.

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
| all | auth_info create 전체 실행 | backend | run |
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
| bios.sh 와 함께 쓸까요? | `bios.sh` 폴더가 있을 때만 나옵니다. 함께 쓰면 두 도구가 같은 설정·비밀번호 파일을 봅니다. | `auth_info.conf` 의 `bios_dir` |
| user1 ID | 모든 서버에 둘 공용 계정 | `/opt/auth_info/bios.conf` |
| user2 ID, 권한 | 두 번째 계정(없으면 Enter), 1·2·3 중 선택 | `/opt/auth_info/bios.conf` |
| user1·user2 비밀번호 | 만들 계정의 비밀번호 | `pass.enc`, `pass2.enc` (암호문) |
| 벤더별 관리자 ID | BMC 에 이미 있는 관리자 계정. 쓰는 벤더만 | `/etc/rf_tool/rf.conf` |
| 벤더별 관리자 비밀번호 | 키보드로 직접 입력 (붙여넣기 불가) | `rf.enc` (암호문) |
| 경유 서버 이름 | `-J` 만 적을 때 거칠 경유 서버 이름 (Enter 로 건너뜀) | `~/.cshrc` 에 `REDFISH_SSH_JUMP` `setenv` 한 줄 추가 (백업을 남김) |

- **새 판으로 바꿀 때**: 새 폴더에서 `bash install.sh` 를 다시 실행합니다. 설정·비밀번호·결과는 그대로 두고 프로그램만 바꿉니다.
- **`bios.sh` 폴더가 있으면**: 설치 중에 함께 쓸지 묻습니다. 함께 쓰면 비밀번호를 다시 입력하지 않아도 되고, 직접 실행할 때와 cron 도 `bios.sh` 폴더의 `bios.conf`·`pass.enc`·`pass2.enc`·`rf.enc`·`key.bin` 을 봅니다. 두 곳에 파일이 있으면 내용이 같은지 비교해 보여 주고, 쓰지 않는 쪽은 이름을 바꿔 보관합니다.
- **관리자 계정 파일(`rf.conf`)**: `/etc/rf_tool/rf.conf` 가 없으면 `bios.sh` 폴더와 바로 아래 폴더에서 찾습니다. 여러 개면 고르는 메뉴가 나오고, `앞으로 이 파일만 사용` 을 고르면 cron 까지 그 파일만 씁니다. 나중에 바꾸려면 `auth_info rf-conf` 를 실행합니다.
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
- **둘째 칸에 `bios.sh` 의 태그가 적혀 있어도 됩니다.** `svr`, `ser` 처럼 숫자가 없는 말은 태그로 읽고 화면에 `svr001 [svr]` 처럼 보여 줍니다. 숫자가 있는데 hosts 파일로 확인되지 않으면 호스트 이름인지 태그인지 한 번 묻고 기억합니다. cron 은 묻지 않고 태그로 봅니다.
- hostname 은 서버마다 다르게 적습니다. 같은 이름을 적어도 관리 IP 가 다르면 다른 서버로 처리하지만, 실행 화면에는 이름만 나와 구분하기 어렵습니다.
- 같은 서버를 IP 와 이름으로 두 번 적어도 관리 IP 가 같으면 한 번만 처리하고 1대로 셉니다.

## 5. 계정은 어떻게 만드나? {#create}

먼저 1~2대로 시험합니다. 계획을 보고, 만들고, BMC 웹에 로그인해 본 뒤 전체로 늘립니다.

```bash
auth_info create -dry-run   # 1) 계획만 본다
auth_info create            # 2) 목록을 보고 만든다
auth_info                   # 3) 결과를 본다
```

@image id=shot-create path=term_ai_create.png alt="auth_info create 실행 화면" caption="만들 계정과 덮어쓸 계정을 먼저 보여 주고 따로 묻습니다. 이 예는 생성은 y, 덮어쓰기는 n 으로 답한 화면입니다."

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

## 5-1. 실행 중에 동시에 접속하는 서버 수를 바꾸려면? {#pace}

실행할 때마다 100 으로 시작합니다. 진행 줄 끝에 지금 수와 올릴 수 있는 최대가 `동시 100/최대 300` 처럼 나옵니다. 서버에 접속하는 동안 아래 키로 바로 바꿉니다. `create`, `verify`, `fix`, `passwd` 모두 같습니다.

| 키 | 하는 일 |
| --- | --- |
| `+` / `-` | 늘리기 / 줄이기 (10 까지는 1, 50 까지는 5, 그 위는 10 씩) |
| 숫자 + `Enter` | 그 수로 바꾸기 (1~300). `Esc` 는 입력 취소 |

- 줄이면 이미 접속한 서버는 끝까지 처리하고 새 서버만 덜 시작합니다.
- 이번 실행에만 적용됩니다. 처음부터 다른 수로 시작하려면 `-j 30` 처럼 실행합니다(300 까지). `bios.conf` 의 `concurrency` 는 100 보다 크게 적어도 100 으로 시작합니다.
- 처음 몇 대는 계정 잠금을 막으려고 한 대씩 확인합니다. 이때는 수를 올려도 한 대씩입니다. cron 은 키를 받지 않습니다.

최대가 300 보다 작게 나오면 이 서버의 열린 파일 수 한도(`ulimit -n`)가 낮은 것입니다. 접속이 실패하지 않게 한도 안에서만 올라가고, 올리는 방법이 화면에 나옵니다. cron 은 낮춰서 실행하고 로그에 한 줄을 남깁니다.

| 하려는 일 | 방법 |
| --- | --- |
| 필요한 값 | 동시 실행 수 × 2 + 40 입니다. 보통 기본값인 1024 이면 최대 300 까지 됩니다. |
| 지금 한도 보기 | bash 는 `ulimit -Hn`, csh 는 `limit -h descriptors` |
| 지금 셸만 올리기 | `sudo prlimit --pid $$ --nofile=4096:4096` 뒤에 다시 실행 |
| 계속 쓰기 (root) | `/etc/security/limits.conf` 끝에 `<ID> soft nofile 4096`, `<ID> hard nofile 4096` 두 줄을 넣고 다시 로그인 |

## 6. auth_info 화면은 어떻게 보나? {#screen}

상태 이름은 한글로 나오고, 결과 파일에는 9장의 영어 코드로 저장됩니다. `auth_info` 는 가장 최근 결과를 엽니다. 어느 폴더에서 실행해도 됩니다. 왼쪽에서 상태를 고르면 오른쪽에 그 서버만 나옵니다.

@image id=shot-main path=term_ai_main.png alt="auth_info 결과 화면" caption="12대 중 문제 3대. 서버 한 대가 한 줄이고, user1·user2 상태를 함께 보여 줍니다."

| 보이는 것 | 뜻 |
| --- | --- |
| 화면의 모든 대수 | 출력 줄 수가 아니라 대상 서버(관리 IP) 수입니다. |
| 오른쪽 아래 `HTTP ...` | 지금 화면에 HTTP 오류가 있을 때만 그 코드의 뜻이 나옵니다. 전체 표는 `?` 에 있습니다. |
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

- 서버마다 최대 3번, `로그인 거부` 는 2번까지만 시도합니다.
- 끝나면 결과를 화면에 합치고 `/opt/auth_info` 에 완료 목록(`done_<시각>.list`)을, `auth_info_out/` 에 합친 결과(`merged_<시각>.tsv`)를 저장합니다.
- 나중에 전체 결과를 다시 보려면 `o` 를 누르고 `merged_<시각>.tsv` 를 고릅니다. `auth_info` 를 새로 열면 마지막에 실행한 일부 서버만 보일 수 있습니다.
- user1 로 로그인된 서버가 하나도 없고 3대 이상이 `비밀번호 재설정 필요` 이면 `반복 중지` 라고 나오고 아무것도 바꾸지 않습니다. 비밀번호를 확인한 뒤, 맞으면 `c` 를 누르고 서버 수를 입력합니다.
- `로그인 거부가 많아 접속하지 않음` 이 나오면 멈춥니다. 계정이 잠기는 것을 막는 동작입니다. 비밀번호를 확인한 뒤 다시 실행합니다.

@image id=shot-done path=term_ai_done.png alt="재실행 결과 요약" caption="끝나면 완료·남음 대수와 저장한 파일 위치를 보여 줍니다."

## 8. 관리자 ID·비밀번호를 고치려면? {#menu}

`auth_info` 에서 `m` 을 누르고 번호를 고릅니다. 파일을 직접 고치지 않아도 됩니다.

@image id=shot-menu path=term_ai_menu.png alt="auth_info 의 m 설정 메뉴" caption="바꿀 내용을 먼저 보여 주고 y 를 누르면 저장합니다."

| 번호 | 언제 쓰나 |
| --- | --- |
| 1 벤더 관리자 계정 | 한 벤더의 서버가 모두 `로그인 거부` 이거나 `rf.conf에 관리자 계정 없음` 일 때 |
| 2 서버별 관리자 계정 | 그 서버만 관리자 비밀번호가 다를 때(공장 기본값인 새 서버). 서버를 먼저 고르고 `m` 을 누르면 이름이 채워집니다. |
| 3 user1 / user2 계정 | 공용 계정의 ID·권한·비밀번호를 바꿀 때 |
| 4 로그인 확인 | 지금 목록의 서버에 실제로 로그인해 볼 때 |
| 5 문제 서버 조치 | cron 점검이 남긴 서버를 고칠 때 (10장) |
| 6 hosts 파일 | 이름을 찾는 파일을 바꿀 때 |

명령으로 바꾸려면 `auth_info encrypt`(user1), `auth_info encrypt 2`(user2), `auth_info encrypt rf dell`(벤더), `auth_info encrypt rf-host <호스트>`(서버 1대)를 실행합니다. `m` 의 3번과 `encrypt` 는 **저장한 값**만 바꿉니다. BMC 에 있는 user1 비밀번호를 바꾸는 명령은 `auth_info passwd` 입니다.

## 9. 결과는 무슨 뜻이고 무엇을 해야 하나? {#results}

| 화면 | 파일의 코드 | 뜻 | 할 일 |
| --- | --- | --- | --- |
| user1 로그인 정상 | `PRIMARY_OK` | user1 로 로그인됨 {good:정상} | 없음 |
| 계정이 이미 있음 | `PRESENT` | user2 가 있음. `-verify` 없이 실행했으면 비밀번호는 확인하지 않은 상태 {good:정상} | 비밀번호까지 보려면 `-verify` |
| 생성됨, 비밀번호 재설정됨, 권한 변경됨 | `CREATED`, `PASS_RESET`, `ROLE_UPDATED` | 이번에 만들거나 바꿈 {good:정상} | 몇 대 직접 로그인 |
| 생성 필요 | `NEED_CREATE` | 계정이 없음. 아직 만들지 않음 {caution:할 일} | `r` 또는 `auth_info create` |
| 비밀번호 재설정 필요 | `NEED_RESET` | 계정은 있으나 설정한 비밀번호로 로그인되지 않음 {caution:확인} | 설정한 비밀번호가 맞는지 먼저 확인. 맞으면 덮어쓰기 `y` |
| 로그인 거부 | `AUTH_FAIL` | 벤더 관리자 로그인 거부 {bad:실패} | `m` → 1(벤더 전체) 또는 2(그 서버만) |
| rf.conf에 관리자 계정 없음 | `NO_ADMIN` | 그 벤더의 관리자 계정을 넣지 않음 {bad:실패} | `m` → 1 |
| 응답 없음, 시간 초과 | `UNREACHABLE`, `TIMEOUT` | BMC 에 접속되지 않음 {bad:실패} | 관리 IP·네트워크·BMC 전원 확인 뒤 `r` |
| hosts에 없음 | `NO_HOSTS_ENTRY` | hosts 파일에 이름이 없음 {bad:실패} | hosts 파일에 `이름-m` 을 넣거나 `-hosts` 지정 |
| BMC 내부 오류, 요청 오류 | `BMC_ERROR`, `HTTP_ERROR` | 계정이 있는지 없는지 모름 {caution:확인} | 화면 오른쪽 아래의 뜻을 보고, 잠시 뒤 `r` |
| 계정이 비활성 | `ACCT_DISABLED` | 계정이 꺼져 있음 {caution:직접 처리} | BMC 웹에서 활성화한 뒤 `c` |
| 대소문자만 다른 계정이 있음 | `NAME_CASE_DIFF` | 이름이 비슷한 다른 계정 {caution:직접 처리} | BMC 의 이름이나 `bios.conf` 의 ID 를 맞춤 |
| 같은 이름이 있어 만들지 않음 | `SKIP_EXISTS` | 로그인은 확인하지 못함 {caution:확인} | `-verify` 로 다시 실행 |
| 계정을 더 만들 자리 없음 | `NO_FREE_SLOT` | BMC 의 계정 자리가 다 참 {bad:실패} | 안 쓰는 계정을 BMC 웹에서 지움 |
| 거부됨 | `REJECTED` | BMC 가 받지 않음 {bad:실패} | `Enter` 로 이유 확인. 비밀번호 규칙을 자주 확인 |
| 재설정했지만 로그인 안 됨 | `RESET_FAIL` | 비밀번호를 바꿨지만 로그인되지 않음 {bad:실패} | 계정 잠금 여부를 BMC 에서 확인 |
| 로그인이 안 돼 되돌림 | `VERIFY_FAIL_ROLLED_BACK` | 만든 뒤 로그인이 안 되어 지움 {bad:실패} | BMC 의 계정 정책 확인 |
| 로그인 거부가 많아 접속하지 않음 | `SKIPPED_AUTH_STOP` | 계정 잠금을 막으려고 멈춤 {caution:할 일} | 관리자 비밀번호 확인 뒤 `r` |

`summary.tsv` 에 `[둘 다 없음: BMC_ERROR]` 처럼 오류 이름이 함께 있으면 계정이 없다는 뜻이 아니라 **확인하지 못했다**는 뜻입니다.

## 10. 로그인 확인과 매일 점검은 어떻게 하나? {#verify}

만든 계정이 계속 로그인되는지 확인합니다. `-no-prompt` 를 붙이면 BMC 에 쓰지 않고 결과만 보여 줍니다.

```bash
auth_info verify -user2 -no-prompt   # 지금 바로 두 계정 확인
auth_info verify -cron-line          # crontab 에 넣을 줄 출력 (crontab -e 로 직접 넣음)
auth_info fix -dry-run               # cron 이 찾은 서버의 조치 계획만 보기
auth_info fix                        # 목록을 보고 y 로 조치
```

- `-no-prompt` 없이 실행하면 user1 이 없는 서버에 계정을 만들지 묻습니다. Enter 는 만들지 않습니다.
- cron 점검은 서버마다 한 달에 한 번, 밤(00~08시)에 읽기만 합니다. 문제가 있는 서버는 `/opt/auth_info/mgmt_account_todo.txt` 에 남습니다.
- 다른 서버를 거쳐 접속할 때는 `-J <경유서버>` 를 붙이며, `-cron-line` 이 만드는 cron 줄에도 들어갑니다. `-J` 만 적으면 `REDFISH_SSH_JUMP` 의 서버를 거치고, 변수가 있어도 `-J` 를 적지 않으면 직접 접속합니다.
- `verify` 와 `fix` 는 계정을 만들거나 바꾸기 전에, 전에 정상이던 서버 3대까지 user1 로 로그인해 보고 저장한 비밀번호가 맞는지 확인합니다.
- `비밀번호(pass.enc)가 틀렸을 수 있습니다` 경고가 나오면 Enter 로 멈추고 11장의 순서로 확인합니다. 비밀번호가 맞으면 다시 실행해 화면에 나온 서버 수를 입력합니다. `y` 로는 진행되지 않습니다.

## 10-1. 로그와 결과 파일은 언제 지워지나? {#logs}

- 실행할 때 `results/` 의 결과 폴더와 `.log` 파일을 합쳐 100MB 를 넘으면, 가장 오래된 것부터 100MB 아래가 될 때까지 지웁니다. 지운 개수를 화면에 알려 줍니다.
- `run_history.txt` 는 지우지 않습니다. 접속한 서버마다 `년월일시분 hostname|IP` 한 줄이 쌓입니다.
- 설정, 비밀번호, 점검 기록(`state/`), `mgmt_account_todo.txt` 도 지우지 않습니다. cron 로그는 달마다 파일이 나뉩니다.

## 11. 문제가 생기면? {#trouble}

모든 서버가 `비밀번호 재설정 필요` 이거나 `user1 로그인실패` 이면 아래 순서로 확인합니다.

1. 질문에 `y` 를 누르지 않고 Enter 로 멈춥니다.
2. 서버 1대를 골라 BMC 웹에 user1 로 직접 로그인해 봅니다.
3. 로그인되면 저장한 비밀번호가 틀린 것입니다. `auth_info encrypt` 로 다시 저장합니다.
4. `auth_info create -dry-run` 으로 다시 확인합니다.

| 증상 | 확인할 것 |
| --- | --- |
| `[없음] bios.conf` 또는 `pass.enc` | 설치 때 건너뛴 값입니다. 화면에 나온 명령을 그대로 실행합니다. |
| 벤더 비밀번호가 없다는 오류로 멈춘다 | `rf.conf` 에 ID 만 있고 비밀번호가 없습니다. `auth_info encrypt rf <벤더>` 를 실행합니다. |
| 비밀번호 입력이 거부된다 | 관리자 비밀번호는 붙여넣을 수 없습니다. 키보드로 직접 입력합니다. |
| `auth_info` 가 결과 파일이 없다고 한다 | `auth_info create` 를 한 번 실행해야 결과가 생깁니다. |
| `r` 이 `반복 중지` 로 끝나거나, 덮어쓰기에 `y` 를 했는데 `비밀번호 재설정 필요` 가 남는다 | `r` 이 비밀번호가 틀린 것으로 보고 바꾸지 않은 것입니다. 비밀번호가 맞는지 확인한 뒤 `c` 를 누르고 서버 수를 입력합니다. |
| 화면에 일부 서버만 보인다 | 마지막 실행 결과가 열렸습니다. `o` 를 눌러 `merged_<시각>.tsv` 를 고릅니다. |
| 접속불가 서버가 많다 | 관리 서버에서 관리망으로 가는 길이 막혔는지 확인합니다. 실행 중에 `-` 를 누르거나 `-j 30` 처럼 동시 접속을 줄여 봅니다. |
| 한글이 네모나 깨진 글자로 보인다 | 터미널에 맞는 방식은 실행할 때 저절로 정해집니다(UTF-8, EUC-KR, 한글을 못 쓰는 콘솔은 로마자). ssh 로 들어온 터미널에 한글 글꼴이 없는 것은 알 수 없으므로, 네모로 보이면 `auth_info korean` 에서 3번을 골라 함께 든 글꼴을 설치하거나 로마자로 바꿉니다. |
| `rf.conf` 를 고르라는 메뉴가 나온다 | 관리자 계정 파일이 여러 개입니다. 쓸 파일을 고르고 `앞으로 이 파일만 사용` 을 선택합니다. |
| `key.bin` 이 없다고 멈춘다 | 비밀번호를 푸는 열쇠가 없습니다. 백업한 `key.bin` 을 되돌리거나, 안내에 나온 파일을 치우고 비밀번호를 모두 다시 저장합니다. |

## 12. 자주 묻는 질문 (FAQ) {#faq}

| 질문 | 답 |
| --- | --- |
| 실행하면 서버가 재부팅되나요? | 아니요. BMC 계정만 다룹니다. 재부팅·BIOS 변경 기능은 없습니다. |
| 두 번 실행해도 되나요? | 네. 이미 있는 계정은 다시 만들지 않습니다. |
| 묻지 않고 실행할 수 있나요? | `-y` 를 붙이면 없는 계정만 묻지 않고 만듭니다. 있는 비밀번호는 바꾸지 않습니다. user1 비밀번호가 틀린 것 같으면 만들지도 않고 `생성 필요` 로 남깁니다. `-y -overwrite` 는 있는 비밀번호도 묻지 않고 바꾸므로 평소에는 쓰지 않습니다. `fix -y` 도 비밀번호가 틀린 것 같으면 user1 을 바꾸지 않습니다. |
| 비밀번호가 파일에 남나요? | 암호문(`*.enc`)으로만 남습니다. `key.bin` 이 푸는 열쇠이므로 함께 밖으로 내보내지 않습니다. |
| `bios.sh` 가 없어도 되나요? | 네. 설치, 확인, 생성, 조치, cron, 결과 화면이 모두 `auth_info` 만으로 됩니다. |
| `bios.sh` 와 비밀번호를 따로 저장해야 하나요? | 함께 쓰기로 설치했으면 한 번만 저장합니다. 어느 도구에서 저장해도 같은 파일입니다. |
| 대수가 user.txt 줄 수와 다릅니다. | 같은 관리 IP 는 1대로 셉니다. 중복으로 뺀 줄은 실행할 때 `알림:` 으로 보여 줍니다. |
| 계정이 잠기지 않나요? | 로그인 거부가 3번(`auth_fail_stop`) 이어지면 새 서버 접속을 멈춥니다. 이 값을 `0` 으로 끄지 마십시오. 비밀번호 오입력 경고도 함께 꺼집니다. |
| 결과를 그대로 믿어도 되나요? | 참고용입니다. 만든 뒤에는 서버 몇 대에 직접 로그인해 확인하십시오. |
