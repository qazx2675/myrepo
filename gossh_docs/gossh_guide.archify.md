# gossh 는 2026년 11~12월에 무엇이 바뀌었고, 바뀐 기능은 어떻게 쓰나요? {#gossh-guide}

`gossh` 는 여러 서버에 같은 명령을 동시에 SSH 로 실행하는 도구입니다. 2026-11-20 문서 이후 **4가지**가 바뀌었습니다. 기본 사용법(`gossh -w hosts.txt "명령"`)은 그대로입니다.

- `-p` 비밀번호를 `keyboard-interactive` 방식으로도 보냅니다. `password` 인증을 끈 서버에도 비밀번호로 접속됩니다.(2026-12-10)[](source:auth)
- OS6 관리 서버용 실행 파일 `gossh_os6` 을 다시 제공합니다.(2026-12-10)[](source:readme)
- `-sv`·`-lu` 실행 중 Ctrl+C 를 누르면 응답 없는 서버만 빼고 계속하거나, 지금까지의 결과로 표와 파일을 만듭니다.(2026-12-11)[](source:survey)
- 위험 명령 강제 실행의 서버 목록 재입력에 긴 목록·여러 줄 목록을 붙여 넣어도 잘리지 않습니다.(2026-11-27)[](source:danger)

@answer scope="gossh-standalone 브랜치 8b702428(2026-12-11) 기준 · 화면은 gossh -h <옵션> 의 내장 예시(가짜 서버 svr1~svr11)"
@meta locale=ko
@source readme title="README.md: 실행 파일, 3.10 Ctrl+C, 3.16 -sv, 3.17 -lu" path=README.md
@source auth title="main.go getAuthMethods: 키 → password → keyboard-interactive" path=main.go
@source survey title="survey.go: -sv·-lu 실행부 Ctrl+C 처리" path=survey.go
@source danger title="danger.go, term_linux.go: 위험 명령 확인 재입력" path=danger.go
@source changelog title="CHANGELOG.md (2026-11-27 ~ 2026-12-11)" path=CHANGELOG.md

## 1. 무엇이 바뀌었나? {#changes}

| 날짜 | 바뀐 것 | 사용자가 할 일 |
| --- | --- | --- |
| 2026-12-11 | `-sv`·`-lu` 실행 중 Ctrl+C 2번: 걸린 서버만 취소하고 계속. 3번: 지금까지의 결과로 표·파일 생성 | 없음. 응답 없는 서버 때문에 멈추면 Ctrl+C 를 씁니다. {good:결과 보존} |
| 2026-12-10 | `-p` 비밀번호를 `keyboard-interactive` 로도 보냄 | 없음. 예전에 `no supported methods remain` 으로 실패하던 서버에 다시 실행합니다. |
| 2026-12-10 | `gossh_os6` 다시 제공 (OS6 관리 서버에서 실행) | OS6 관리 서버에서는 `gossh_os6` 을 씁니다. OS8 관리 서버는 그대로 `gossh_os8`. |
| 2026-11-27 | 위험 명령 확인의 서버 목록 재입력: 한 줄 길이 제한 없음, CRLF·빈 줄·`#` 주석 처리 | 없음. 호스트 파일 내용을 그대로 붙여 넣으면 됩니다. |

## 2. 비밀번호(-p)는 어떤 순서로 쓰나? {#auth}

`gossh` 는 SSH 키를 항상 먼저 씁니다. 키가 실패한 서버에만 `-p` 비밀번호를 씁니다. 2026-12-10 부터 비밀번호를 두 가지 방식으로 보냅니다.[](source:auth)

@workflow id=auth-flow title="gossh 인증 순서"
| role backend | 자동 시도 |
| role frontend | 판단 |
| role external | 결과 |
| lane key | 1. SSH 키 |
| lane pass | 2. -p 비밀번호 |
| lane res | 결과 |
| key | SSH 키 (ed25519 → ecdsa → rsa) | backend | key |
| keyok | 키로 접속됨? | frontend | key |
| pw | password 인증 | backend | pass |
| ki | keyboard-interactive 인증 | backend | pass |
| ok | 접속 성공 | external | res |
| fail | 접속 불가 (_res_off) | external | res |
| key > keyok | |
| keyok > ok | 예 | emphasis |
| keyok > pw | 아니요, -p 있음 | |
| pw > ok | 서버가 password 허용 | emphasis |
| pw > ki | 서버가 password 거부 | |
| ki > ok | 묻는 항목마다 -p 로 답함 | emphasis |
| ki > fail | 비밀번호 틀림 | security |

- 예전에는 서버가 `password` 인증을 끄고 `keyboard-interactive` 만 열면 `ssh: unable to authenticate, attempted methods [none publickey], no supported methods remain` 으로 실패했습니다. 지금은 같은 비밀번호로 접속됩니다.
- 출력 형식은 `-p` 없이 실행할 때와 같습니다.

@image id=shot-p path=term_gossh_p.png alt="gossh -h -p 출력 예시" caption="gossh -h -p: 키로 안 되는 서버에만 비밀번호를 씁니다."

## 3. OS6 관리 서버에서는 어떤 파일을 쓰나? {#os6}

| 실행 파일 | 실행하는 관리 서버 | 빌드 |
| --- | --- | --- |
| `gossh_os8` | RHEL 8 / Rocky 8 이상 | 정적 링크 |
| `gossh_os6` | RHEL 6 / CentOS 6 (커널 2.6.32) | Go 1.20, 정적 링크. 2026-12-10 다시 추가 |

- OS8 관리 서버의 `gossh_os8` 로도 OS6 서버에 **접속**할 수 있습니다. `gossh_os6` 은 관리 서버 자체가 OS6 일 때만 씁니다.
- `update.sh` 는 지금도 `gossh_os8` 만 `gossh`·`pdsh` 이름으로 복사합니다. OS6 관리 서버에는 `gossh_os6` 을 직접 복사합니다.

## 4. -sv·-lu 실행 중 Ctrl+C 는 어떻게 동작하나? {#ctrlc}

`-sv`(여러 명령 조사)와 `-lu`(접속 user 조회)는 2026-12-11 부터 기본 명령과 같은 Ctrl+C 규칙을 씁니다. 1초 안에 누른 횟수로 동작이 정해집니다.[](source:survey)

@workflow id=ctrlc-flow title="-sv·-lu 실행 중 Ctrl+C"
| role frontend | 사용자 |
| role backend | gossh |
| role external | 결과 |
| lane once | 1번 |
| lane twice | 2번 |
| lane thrice | 3번 |
| c1 | Ctrl+C 1번 | frontend | once |
| show | 진행 중 서버 표시 | backend | once |
| goon | 계속 실행 | external | once |
| c2 | Ctrl+C 2번 | frontend | twice |
| cancel | 걸린 서버만 취소 | backend | twice |
| table2 | 끝나면 표·파일 | external | twice |
| c3 | Ctrl+C 3번 | frontend | thrice |
| stop | 남은 서버 실행 안 함 | backend | thrice |
| table3 | 지금까지 결과로 표·파일 | external | thrice |
| c1 > show | |
| show > goon | |
| c2 > cancel | |
| cancel > table2 | 나머지 계속 | emphasis |
| c3 > stop | |
| stop > table3 | 바로 | emphasis |

| 누른 횟수 (1초 안) | 동작 | 표의 칸 |
| --- | --- | --- |
| 1번 | 진행 중인 서버 목록을 표준에러에 보여 주고 계속합니다. | 변화 없음 |
| 2번 | 지금 걸려 있는 서버만 연결을 끊어 취소하고 나머지를 계속합니다. 이미 끝난 명령 결과는 남깁니다. | 취소한 서버는 `-` |
| 3번 | 남은 서버를 실행하지 않고 지금까지의 결과로 표와 파일을 만듭니다. 다시 입력 질문과 재검증은 하지 않습니다. | 취소·미실행 서버는 `-` |

- 취소·미실행 서버는 표준에러에 `Ctrl+C 취소·미실행 N대` 로 따로 나옵니다. 접속불가 재검증 대상에서는 빠집니다.
- DNS 조회와 TCP 접속 중인 서버도 취소됩니다.
- 질문에 답하는 동안 누른 Ctrl+C 는 바로 종료합니다.
- 예전에는 `-sv`·`-lu` 에서 Ctrl+C 를 누르면 그때까지 끝난 결과도 남기지 않고 바로 종료했습니다.

@image id=shot-sv path=term_gossh_sv.png alt="gossh -h -sv 출력 예시: 명령 입력, 첫 호스트 확인, 전체 실행, 표" caption="gossh -h -sv: 응답 없는 svr4 는 모든 칸이 - 입니다. 결과는 _survey.tsv(탭)과 _survey.txt(|)에 저장됩니다."

## 5. 위험 명령 확인의 재입력은 무엇이 나아졌나? {#danger}

`reboot` 같은 위험 명령은 기본으로 막습니다. 꼭 실행하려면 `-dnlgjawkrdjqghkrdls` 를 붙이고, 대상 서버 목록을 다시 입력한 뒤 `y` 로 확인합니다. 2026-11-27 부터 재입력이 아래처럼 바뀌었습니다.[](source:danger)

| 예전 문제 | 지금 |
| --- | --- |
| 300대를 한 줄로 붙여 넣으면 터미널 한 줄 한계(4095자)에서 잘려 불일치로 취소됨 | 한 줄 길이 제한이 없습니다. |
| CRLF 줄바꿈 목록을 붙여 넣으면 첫 줄 뒤에서 입력이 끝남 | CR·LF·CRLF 를 줄바꿈 하나로 봅니다. |
| 목록 안의 빈 줄에서 입력이 끝남 | 붙여 넣은 목록 안의 빈 줄은 무시합니다. |
| `#` 주석 줄이 대조에 섞임 | `#` 주석 줄은 `-w` 파일처럼 건너뜁니다. |

- 백스페이스와 Ctrl+U 로 고칠 수 있습니다. 빈 줄에서 Ctrl+D 를 누르면 입력이 끝납니다.
- Ctrl+C 는 터미널을 되돌린 뒤 종료 코드 130 으로 취소합니다.
- 대조 규칙, `y/N` 단계, 종료 코드는 예전과 같습니다.

## 6. 문제가 생기면? {#trouble}

| 증상 | 확인할 것 |
| --- | --- |
| `-p` 를 줬는데 `no supported methods remain` | 2026-12-10 이전 실행 파일입니다. `gossh -h -p` 로 판을 확인하고 새 `gossh_os8` 로 바꿉니다. |
| OS6 관리 서버에서 실행하면 바로 죽는다 | `gossh_os8` 을 OS6 에서 실행했습니다. `gossh_os6` 을 씁니다. |
| `-sv` 가 한 서버 때문에 끝나지 않는다 | Ctrl+C 를 1초 안에 2번 눌러 그 서버만 취소합니다. 3번이면 지금까지의 결과로 표를 만듭니다. |
| 재입력에서 `입력에만 있음` / `대상에만 있음` | 붙여 넣은 목록과 `-w` 파일이 다릅니다. 같은 파일 내용을 다시 붙여 넣습니다. |

## 7. 자주 묻는 질문 (FAQ) {#faq}

| 질문 | 답 |
| --- | --- |
| -p 를 주면 키보다 비밀번호를 먼저 쓰나요? | 아니요. 항상 키를 먼저 씁니다. 키가 실패한 서버에만 비밀번호를 씁니다. |
| -sv 에서 Ctrl+C 3번을 누르면 결과 파일이 생기나요? | 예. 지금까지 끝난 결과로 `_survey.tsv`, `_survey.txt` 를 만듭니다. 취소·미실행 서버는 `-` 입니다. |
| -lu 에서도 같나요? | 예. 2번은 걸린 서버만 `호스트\|-\|-` 로 두고 계속하고, 3번은 지금까지의 결과로 `_loginuser.txt` 를 만듭니다. |
| gossh_os6 은 어디에 설치하나요? | OS6 관리 서버에 직접 복사합니다. `update.sh` 는 `gossh_os8` 만 복사합니다. |
