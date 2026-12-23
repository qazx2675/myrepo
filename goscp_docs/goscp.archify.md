# goscp 는 무엇이고, 여러 서버에 파일을 어떻게 안전하게 보내나요? {#goscp}

`goscp` 는 파일과 디렉토리를 여러 서버에 동시에 보내는 도구입니다. 보낸 뒤에는 **도착 경로, 크기, SHA-256 해시**가 원본과 같은지 서버마다 다시 확인합니다.

- 호스트 파일(`-w`)을 주면 병렬 배포 모드입니다. 주지 않으면 `scp` 와 같은 문법의 단일 서버 모드입니다.[](source:main)
- 인증 규칙과 결과 파일(`_res_*`) 규칙은 `gossh` 와 같습니다. SSH 키를 먼저 쓰고, 키가 실패한 서버에만 비밀번호(`-p`)를 씁니다.[](source:auth)
- 원격 서버에서는 임시 파일로 먼저 받고, 해시가 맞을 때만 기존 파일을 `.bak` 으로 백업한 뒤 교체합니다.[](source:transfer)
- 2026-12-09 부터 터미널에서 실행하면 `scp` 처럼 진행률 막대(로딩바)가 보입니다.[](source:progress)
- 2026-12-23 판부터 `-r` 이 디렉토리 심볼릭 링크 안의 파일도 보내고, `node[01,03,05-06]` 처럼 쉼표가 든 호스트 표기를 바르게 읽습니다.[](source:hosts)

@answer scope="goscp-standalone 브랜치 9abeb14(2026-12-23) 기준 · Rocky/RHEL 8 이상 정적 바이너리 goscp · 화면은 goscp -h <옵션> 의 내장 예시(가짜 서버 svr1~11)와 시험 폴더에서 실행한 결과"
@meta locale=ko
@source main title="main.go: 옵션 표, 병렬·단일 모드 분기, 요약" path=main.go
@source auth title="auth.go: SSH 키 우선, 비밀번호 폴백" path=auth.go
@source hosts title="hosts.go: 호스트 파일 읽기, 범위 표기 펼치기" path=hosts.go
@source guard title="guard.go: 용량별 동시성 상한, 치명 경로 차단" path=guard.go
@source transfer title="transfer.go: 사전점검, 임시 파일 수신, .bak 백업, 원자적 교체, 3중 검증" path=transfer.go
@source progress title="progress.go: scp 방식 진행률 막대" path=progress.go

## 0. 도구 요약 (핵심 사실) {#summary}

@facts id=goscp-facts
| 도구 이름 | `goscp` (고속 병렬 SCP 및 단일 SCP 배포 도구) |
| 실행 파일 | `goscp` (Rocky/RHEL 8 이상, x86_64 정적 바이너리). 서버에서는 `/usr/local/bin/goscp` 로 설치합니다. |
| 하는 일 | 로컬 파일·디렉토리를 여러 서버의 같은 경로에 복사하고, 도착 경로·크기·SHA-256 을 확인합니다. |
| 방향 | 로컬 → 원격만 합니다. 원격 파일을 가져오는 기능은 없습니다. |
| 인증 순서 | SSH 키(`id_ed25519` → `id_ecdsa` → `id_rsa`, 또는 `-i`)를 먼저 씁니다. 키가 실패한 서버에만 `-p` 비밀번호를 씁니다. |
| 디렉토리 전송 | `-r` 을 줍니다. 디렉토리를 가리키는 심볼릭 링크도 따라가 안의 파일을 보냅니다. 링크가 순환하면 보내지 않고 멈춥니다. |
| 기존 파일 | 덮어쓰기 전에 `<파일>.bak` 으로 백업합니다(`-no-bak` 이면 생략). |
| 결과 파일 | 실패한 서버만 `<호스트파일>_res_off`, `_res_refsed`, `_res_fail`, `_res_cancel` 에 한 줄씩 저장합니다. {good:바로 -w 로 재실행} |
| 진행률 | 터미널이면 표준에러 맨 아래 줄에 진행률 막대가 보입니다. 파일·파이프로 돌리거나 `-script` 를 주면 보이지 않습니다. |

## 1. 어떤 일을 하려면 어떤 명령을 실행하나? (명령 찾기) {#commands}

| 하려는 일 | 명령 |
| --- | --- |
| 여러 서버에 파일 하나를 보낸다 | `goscp -w hosts.txt ./app.conf /etc/myapp/app.conf` |
| 디렉토리를 통째로 보낸다 | `goscp -w hosts.txt -r ./pkg_dir /opt/pkg_dir` |
| 결과가 같은 서버를 묶어서 본다 | `goscp -w hosts.txt -b ./app.conf /etc/myapp/app.conf` |
| 키가 안 되는 서버에 비밀번호로 보낸다 | `goscp -w hosts.txt -p '비밀번호' ./script.sh /usr/local/bin/` |
| 비밀번호를 화면에 보이지 않게 입력한다 | `goscp -w hosts.txt -askpass ./script.sh /usr/local/bin/` |
| 원격 디렉토리가 없으면 만들고 보낸다 | `goscp -w hosts.txt -mkdir ./agent.sh /opt/newdir/` |
| 서버 1대에 scp 처럼 보낸다 | `goscp ./app.conf node001:/root` |
| 포트·계정을 바꿔 1대에 보낸다 | `goscp -P 2222 -r ./pkg_dir admin@node001:/opt/` |
| 실패한 서버만 다시 보낸다 | `goscp -w hosts.txt_res_fail ./app.conf /etc/myapp/app.conf` |
| 옵션 표를 본다 | `goscp -h` |
| 옵션 하나의 설명과 출력 예시를 본다 | `goscp -h -b`, `goscp -h r`, `goscp -h scp` |

## 2. 처음 사용하기 전에 무엇을 준비하나? {#prepare}

1. 관리 서버에 `goscp` 실행 파일을 둡니다. 폐쇄망에서도 빌드 없이 그대로 씁니다. 실행 권한이 없으면 `chmod +x goscp` 를 실행합니다.
2. 호스트 파일을 만듭니다. 한 줄에 서버 하나를 적거나, 쉼표·공백으로 여러 대를 이어 적습니다. `#` 줄은 무시합니다. `svr[01-10]` 같은 범위와 `node[01,03,05-06]` 같은 쉼표 표기를 쓸 수 있습니다.
3. SSH 키로 접속되는지 확인합니다. 키가 안 되는 서버가 있으면 `-p` 또는 `-askpass` 를 준비합니다. `-p` 없이 실행해도 마지막에 비밀번호를 물어 그 서버만 다시 보냅니다.
4. 원격 경로의 상위 디렉토리가 있는지 확인합니다. 없으면 `-mkdir` 을 주거나, 실행 끝의 `(y/N)` 질문에 `y` 로 답합니다.

```text title="hosts.txt 예시 (시험값)"
# 1랙
node[001-020]
node101
# 2랙: 떨어진 번호는 대괄호 안에 쉼표로
node[201,203,205-206]
```

## 3. 기본 실행은 어떻게 하나? (옵션 표와 화면) {#help}

`goscp -h` 는 옵션 표를 보여 줍니다. `goscp -h <옵션>` 은 그 옵션의 설명, 사용법, 출력 예시를 보여 줍니다. 출력 예시는 서버에 접속하지 않고 가짜 서버(`svr1`~`svr11`)로 만든 화면입니다.

@image id=shot-help path=term_goscp_help.png alt="goscp -h 옵션 표" caption="goscp -h: 병렬·단일 모드 사용법과 옵션 표"

아래는 `-b`(결과 묶기)의 예시 화면입니다. 결과가 같은 서버를 `svr[1-5]` 처럼 묶어 한 번만 보여 주고, 끝에 작업 요약이 나옵니다. 응답 없는 `svr11` 은 낮은 동시성으로 한 번 더 확인한 뒤 `_res_off` 에 저장합니다.

@image id=shot-b path=term_goscp_b.png alt="goscp -h -b 출력 예시: 묶음 출력과 작업 요약" caption="goscp -h -b: .bak 백업한 서버, 새로 복사한 서버, 접속불가 서버가 따로 묶입니다."

## 4. 실행하면 내부에서 어떤 순서로 동작하나? {#workflow}

아래 흐름은 `goscp -w` 병렬 실행 기준입니다. 단일 모드는 재검증과 `_res_*` 저장만 하지 않고 나머지는 같습니다.

@workflow id=goscp-flow title="goscp -w 실행 흐름"
| role frontend | 사용자 입력·구제 |
| role security | 안전장치 |
| role backend | 전송·검증 |
| role database | 결과 저장 |
| lane prep | 시작 전 준비 |
| lane conn | 접속·사전점검 |
| lane sync | 전송·교체·검증 |
| lane recover | 구제·결과 |
| cli | 인자·호스트 펼치기 | frontend | prep |
| manifest | 원본 크기·SHA-256 계산 | backend | prep |
| guard | 빈 파일·치명 경로·용량 상한 | security | prep |
| dial | SSH 접속 (키 우선) | backend | conn |
| pre | 경로·디스크·공유 FS 점검 | backend | conn |
| stage | 임시 파일로 수신 | backend | sync |
| swap | .bak 백업 후 교체 | backend | sync |
| verify | 경로·크기·SHA-256 확인 | backend | sync |
| rescue | 재검증·비밀번호·mkdir | frontend | recover |
| files | 요약과 결과 파일 | database | recover |
| cli > manifest | |
| manifest > guard | |
| guard > dial | 통과 |
| dial > pre | 로그인 |
| pre > stage | 이상 없음 |
| stage > swap | 해시 일치 | emphasis |
| swap > verify | |
| verify > rescue | 실패 서버 |
| rescue > files | |

@steps id=goscp-steps
| s1 | 인자·호스트 펼치기 | `-w` 파일의 범위·쉼표 표기를 펼치고 중복을 뺍니다. `-w` 가 없으면 마지막 인자를 `[user@]호스트:경로` 로 읽습니다. | goscp-flow | cli |
| s2 | 원본 크기·SHA-256 계산 | 원본을 한 번만 읽어 해시를 계산합니다. `-r` 이면 디렉토리 링크도 따라갑니다(6절). `64MB` 이하 파일은 메모리에 올려 모든 서버에 다시 씁니다. | goscp-flow | manifest |
| s3 | 빈 파일·치명 경로·용량 상한 | 0바이트 파일과 `/etc/passwd` 같은 경로를 막고, 전송 크기에 맞춰 동시 전송 수를 낮춥니다. | goscp-flow | guard |
| s4 | SSH 접속 (키 우선) | 서버마다 접속은 한 번입니다. 키가 실패하면 `-p` 비밀번호(`password`, `keyboard-interactive`)를 씁니다. | goscp-flow | dial |
| s5 | 경로·디스크·공유 FS 점검 | 보내기 전에 상위 디렉토리, 디스크 여유(`전송크기 + max(50MB, 10%)`), 공유 스토리지 여부를 봅니다. | goscp-flow | pre |
| s6 | 임시 파일로 수신 | 같은 폴더의 `.goscp.<파일>.tmp` 로 받습니다. `-r` 이나 여러 파일은 tar 스트림으로 받습니다. | goscp-flow | stage |
| s7 | .bak 백업 후 교체 | 임시 파일의 크기·해시가 맞을 때만 기존 파일을 `.bak` 으로 복사하고 `mv -f` 로 바꿉니다. | goscp-flow | swap |
| s8 | 경로·크기·SHA-256 확인 | 교체한 최종 경로를 다시 읽어 크기·해시가 같으면 `완료` 로 셉니다. | goscp-flow | verify |
| s9 | 재검증·비밀번호·mkdir | Timeout·Refused 서버는 낮은 동시성으로 한 번 더 봅니다. 키 실패 서버는 비밀번호를, 디렉토리 없는 서버는 `mkdir -p` 를 묻습니다. | goscp-flow | rescue |
| s10 | 요약과 결과 파일 | 작업 요약을 보여 주고 실패한 서버만 결과 파일에 씁니다. | goscp-flow | files |

## 5. 원격 서버에서 파일은 어떻게 교체되나? {#atomic}

@sequence id=scp-seq title="서버 1대 전송과 검증"
| actor cli | 관리 서버 goscp | frontend |
| actor srv | 원격 서버 /bin/sh | backend |
| phase | 1. 접속 |
| cli | srv | SSH 키 인증 (실패하면 -p) |
| srv | cli | 로그인 완료 | return |
| phase | 2. 사전점검 (데이터 0 바이트) |
| cli | srv | 경로·디스크·공유 FS 점검 스크립트 |
| srv | cli | 정상 / 디렉토리 없음 / 디스크 부족 | return |
| phase | 3. 수신·교체·검증 |
| cli | srv | 원본 바이트 또는 tar 스트림 | emphasis |
| srv | cli | .tmp 검증 → .bak → mv → 최종 확인 | return |

- 수신 중 실패하거나 Ctrl+C 로 취소하면 임시 파일을 지웁니다. 반쪽 파일이 목적지에 남지 않습니다.[](source:transfer)
- 원격 계정의 로그인 셸이 `csh`·`tcsh` 여도 스크립트를 `/bin/sh` 로 실행하므로 따옴표 오류가 나지 않습니다.

## 6. 디렉토리를 보낼 때 링크와 경로는 어떻게 처리하나? (2026-12-23 변경) {#dir-links}

`-r` 로 디렉토리를 보내면 전송 전에 원본을 먼저 훑습니다. 문제가 있으면 서버에 접속하지 않고 바로 멈춥니다.[](source:transfer)

| 원본에 있는 것 | 지금 판(2026-12-23)의 동작 | 예전 판(2026-12-09)의 동작 |
| --- | --- | --- |
| 다른 디렉토리를 가리키는 심볼릭 링크 | 링크를 따라가 안의 파일을 보냅니다(`scp -r` 과 같음). {good:고쳐짐} | 링크 안의 파일이 빠졌습니다. |
| 상위 디렉토리를 가리키는 링크(순환) | `심볼릭 링크가 상위 디렉토리를 가리켜 순환합니다` 를 보여 주고 멈춥니다. | 따라가지 않아 오류도 없었습니다. |
| 원본 경로가 `..` (`../..` 포함) | `유효하지 않은 원본 경로입니다` 를 보여 주고 거부합니다. {good:고쳐짐} | 대상의 상위 폴더에 쓸 수 있었습니다. |
| 원본 경로가 `.` | 거부합니다. `./pkg_dir` 처럼 디렉토리 이름을 적습니다. | 같습니다. |

링크를 따라가므로, 링크가 큰 디렉토리를 가리키면 전송 크기도 커집니다. 보내기 전에 `du -shL ./pkg_dir` 로 링크를 포함한 크기를 확인합니다.

@image id=shot-link path=term_goscp_link.png alt="순환 링크와 상위 경로 원본을 거부하는 화면" caption="goscp -r 원본 검사: 순환 링크와 상위 경로(..)는 전송 전에 멈춥니다."

## 6-1. 서버마다 다른 파일을 다른 경로로 보내려면? (2026-12-23 추가) {#joblist}

목록 파일 한 줄에 **서버, 파일, 목적지** 세 칸을 적고 `-w` 만 줍니다. 따로 켜는 옵션은 없습니다. `goscp` 는 어느 서버에 어떤 파일이 어디로 가는지 표로 먼저 보여 주고, 이어서 바로 보냅니다.

@image id=shot-job path=term_goscp_job.png alt="goscp -w joblist 실행 화면" caption="goscp -w joblist: 서버 3대에 서로 다른 파일을 보낸 실행 화면(가짜 서버)"

- 칸은 공백, 탭, 쉼표로 나눕니다. 이름에 공백이 든 파일은 쓸 수 없습니다.
- 서버 칸에는 `svr[01-10],db1` 같은 표기도 씁니다. 디렉토리를 보내려면 `-r` 을 함께 줍니다.
- 틀린 줄이 **하나라도 있으면 아무것도 보내지 않습니다**. 고칠 줄 번호를 모두 알려 줍니다.
- 실패한 줄은 `_res_*` 파일에 세 칸 그대로 남습니다. `goscp -w joblist_res_fail` 로 다시 보냅니다.
- `-r` 이나 여러 파일을 보내면 각 파일의 수정 시각을 원본 그대로 유지합니다.

## 7. 진행률 막대는 어떻게 보이나? (2026-12-09 추가) {#progress}

터미널(TTY)에서 실행하면 단일·병렬 모드 모두 표준에러 맨 아래 줄에 진행률 막대가 150ms 마다 바뀝니다.[](source:progress)

| 모드 | 진행률 줄 모양 |
| --- | --- |
| 단일 | `파일명  [=========>          ]  50%  128.0MB/256.0MB  45.2MB/s  00:02 ETA` |
| 병렬 | `[=========>          ]  50%  5/10대  100.0MB/200.0MB  45.2MB/s  00:02 ETA` |

- `-script` 를 주거나, 출력을 파일·파이프로 돌리면 진행률 막대를 그리지 않습니다. 결과 줄만 나옵니다.
- 진행률은 보낸 바이트 기준입니다. 끝난 뒤의 `완료 -> 경로 (크기, sha256:...)` 줄이 실제 검증 결과입니다.

@image id=shot-scp path=term_goscp_scp.png alt="goscp -h scp 출력 예시: 단일 모드 진행률 막대" caption="goscp -h scp: 단일 모드 예시. 첫 줄이 진행률 막대의 마지막 모양입니다."

## 8. 사고를 막는 안전장치는 무엇인가? {#guards}

전송 크기가 클수록 동시 전송 수 상한이 내려갑니다. 관리 서버 네트워크가 꽉 차서 대량 Timeout 이 나는 것을 막습니다.[](source:guard)

| 전송 원본 합계 | 동시 전송 상한 | 바꾸는 방법 |
| --- | --- | --- |
| `1MB` 미만 | `200` 대 | `-cf <N>` |
| `1MB` ~ `50MB` 미만 | `50` 대 | `-cf <N>` |
| `50MB` ~ `500MB` 미만 | `10` 대 {caution:대역폭 보호} | `-cf <N>` |
| `500MB` 이상 | `3` 대 {caution:대역폭 보호} | `-cf <N>` |

| 안전장치 | 동작 | 끄는 방법 |
| --- | --- | --- |
| 임시 파일 후 원자적 교체 | `.goscp.<파일>.tmp` 로 받고 해시가 맞으면 `mv -f` | 항상 켜짐 |
| 기존 파일 `.bak` 백업 | 원격 파일이 있으면 `<파일>.bak` 을 만든 뒤 교체 | `-no-bak` |
| 원격 디렉토리 없음 감지 | 파일로 잘못 만들지 않고 막은 뒤, 끝에 `mkdir -p` 재전송을 묻습니다 | `-mkdir` |
| 원격 디스크 여유 점검 | 여유가 `전송크기 + max(50MB, 10%)` 보다 작으면 막습니다 | 없음 |
| 공유 스토리지 여러 번 쓰기 차단 | 여러 서버에 보낼 때 `/user/`, `nfs`, `autofs`, `lustre`, `gpfs`, `cifs` 경로를 막습니다 | `-dnlgjawkrdjqghkrdls` |
| 치명 경로 덮어쓰기 차단 | `/`, `/etc/passwd`, `/etc/shadow`, `/boot/*`, `/dev/*` 등을 막습니다 | `-dnlgjawkrdjqghkrdls` |
| 순환 링크·상위 경로 원본 차단 | `-r` 원본의 링크가 순환하거나 원본이 `.`·`..` 이면 전송 전에 멈춥니다 | 없음 |
| 빈 파일 차단 | 0바이트 파일로 덮어쓰는 것을 막습니다 | `-allow-empty` |

## 9. 실패하면 어떤 파일이 남고 어떻게 다시 하나? {#results}

실패한 서버가 있을 때만 `-w` 파일 이름 뒤에 접미사를 붙인 파일이 생깁니다. 이 파일을 그대로 `-w` 에 주면 실패한 서버만 다시 보냅니다.

| 결과 파일 | 들어가는 서버 | 다음 조치 |
| --- | --- | --- |
| `<파일>_res_off` | DNS 실패, Timeout, 최종 인증 실패 | 네트워크·비밀번호를 확인하고 `-w <파일>_res_off -p '<비밀번호>'` |
| `<파일>_res_refsed` | SSH 포트 닫힘(Connection Refused) | sshd·방화벽·포트(`-P`)를 확인 |
| `<파일>_res_fail` | 접속은 됐지만 복사·검증 실패(디스크 부족, 권한, 디렉토리 거절) | 원인을 고치고 `-w <파일>_res_fail` {caution:원인 먼저 확인} |
| `<파일>_res_cancel` | Ctrl+C 2번으로 취소한 서버 | `-w <파일>_res_cancel` |
| `<파일>_os_install`, `_nosvrauto` | `-pm` 을 줬을 때 OS 설치 중, `/user/svrauto` 접근 불가 | 설치가 끝난 뒤 다시 보냄 |

```text title="작업 요약 예시 (디렉토리 없음 구제 포함, 시험값)"
node01: ERROR: 원격 디렉토리가 존재하지 않습니다: /opt/newdir

원격 디렉토리가 없어 실패한 서버가 1대 있습니다 (node01)
  누락 경로: /opt/newdir
디렉토리가 없는 1대 호스트에 디렉토리를 생성(mkdir -p)하고 다시 전송하시겠습니까? (y/N): y
node01: 완료 -> /opt/newdir/app.conf (2.00MB, sha256:ea9a10f79cbe)

================= 작업 요약 =================
총 대상 서버 : 3 대 (소요시간: 261.416276ms)
 동시 전송 수 : 50
 정상 복사·검증 완료 : 3 대
 복사·검증 실패 : 0 대
 접속·인증 불가(Timeout/인증실패 등) : 0 대
 Refused(포트 닫힘) : 0 대
=============================================
```

## 10. 문제가 생기면? {#trouble}

| 증상 | 확인할 것 |
| --- | --- |
| `SSH 인증 설정 오류: 사용 가능한 SSH 키가 없고 -p/-askpass 비밀번호도 지정되지 않았습니다.` | 관리 서버에 SSH 키가 없습니다. `-p` 나 `-askpass` 를 줍니다. |
| `원격 디렉토리가 존재하지 않습니다` | 끝의 질문에 `y` 로 답하거나 `-mkdir` 을 주고 다시 실행합니다. |
| `심볼릭 링크가 상위 디렉토리를 가리켜 순환합니다` | 메시지에 나온 링크를 지우거나, 필요한 하위 디렉토리만 원본으로 줍니다. |
| `유효하지 않은 원본 경로입니다: ..` | `..` 이나 `.` 대신 `/data/pkg_dir` 처럼 디렉토리 이름이 드러나는 경로를 줍니다. |
| `node[01` 이나 `05-06]` 처럼 잘린 이름으로 접속 실패 | 예전 판이 `node[01,03,05-06]` 을 쉼표에서 나눈 것입니다. 2026-12-23 판으로 바꿉니다. |
| 디스크 여유 부족으로 `_res_fail` | 원격 서버의 `df -Pk <경로>` 를 확인하고 공간을 만든 뒤 `_res_fail` 로 다시 보냅니다. |
| 공유 스토리지 차단 메시지 | `/user/` 나 NFS 경로는 여러 서버가 같은 파일을 봅니다. 서버 1대에만 보내면 됩니다. 꼭 필요할 때만 `-dnlgjawkrdjqghkrdls` 를 씁니다. |
| 진행률 막대가 안 보인다 | 출력을 파일·파이프로 돌렸거나 `-script` 를 줬습니다. 정상 동작입니다. |
| 큰 파일을 여러 서버에 보낼 때 느리다 | 용량별 상한(예: 500MB 이상 3대)이 걸렸습니다. 네트워크 여유가 있을 때만 `-cf <N>` 으로 올립니다. |

## 11. 자주 묻는 질문 (FAQ) {#faq}

| 질문 | 답 |
| --- | --- |
| 원격 서버의 파일을 가져올 수 있나요? | 아니요. `goscp` 는 관리 서버에서 원격 서버로 보내기만 합니다. |
| 기존 파일은 어떻게 되나요? | 덮어쓰기 전에 `<파일>.bak` 으로 백업합니다. 백업이 필요 없으면 `-no-bak` 을 줍니다. |
| 디렉토리 안의 링크도 보내나요? | 예. 2026-12-23 판부터 디렉토리를 가리키는 링크 안의 파일도 보냅니다. 링크 자체가 아니라 내용을 보냅니다. |
| 비밀번호를 줘도 키로 먼저 접속하나요? | 예. `gossh` 와 같이 항상 키를 먼저 씁니다. 키가 실패한 서버에만 비밀번호를 씁니다. |
| 실패한 서버만 다시 보내려면? | 결과 파일(`_res_fail`, `_res_off` 등)을 `-w` 에 주고 같은 명령을 다시 실행합니다. |
| 지금 쓰는 파일이 2026-12-23 판인지 어떻게 확인하나요? | `sha256sum goscp` 를 실행합니다. `f362d8480076` 으로 시작하면 2026-12-23 판입니다. |
| 스크립트에서 결과만 받고 싶어요. | `-script` 를 줍니다. 요약, 색상, 질문, 진행률 막대 없이 결과만 나옵니다. |

## 실행 전후 체크리스트 {#checklist}

- [ ] `goscp -h <옵션>` 으로 쓸 옵션(`-r`, `-P`, `-p`, `-mkdir`, `-no-bak`)을 확인했다.
- [ ] 처음 쓰는 경로는 서버 1~2대로 먼저 보내 보았다.
- [ ] 작업 요약에서 `복사·검증 실패` 와 `접속·인증 불가` 가 0 대인지 확인했다. 아니면 `_res_*` 파일을 확인했다.
