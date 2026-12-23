# 레드햇 log check(rhel-health-check)는 무엇을 점검하고, 리포트는 어떻게 읽나요? {#rhel-log-check}

`rhel-health-check` 는 여러 RHEL·Rocky 서버의 **치명 장애 로그와 경고 로그, 재부팅 전후 로그, OS 설치일, CPU·메모리 90% 이상 고부하 시점**을 한 번에 모아 보는 **읽기 전용** 점검 도구입니다. 실행은 `health_check.sh` 로 합니다.

- 서버에는 아무것도 쓰지 않습니다. `gossh` 로 로그와 `sar`·`last` 결과를 읽기만 합니다.[](source:readme)
- 6개 영역의 치명 로그는 `CRITICAL` 로 올리고, 덜 급한 이상 징후(보정된 ECC, 앱 크래시, 서비스 실패 등)는 `경고` 칸에 횟수로 따로 보여 줍니다. 디버그와 정상 부팅 로그는 걸러 냅니다.[](source:readme)
- 리포트는 위에 호스트별 상세, **맨 아래에 전체 요약**이 있습니다. 긴 출력은 맨 아래부터 읽습니다.
- 2026-12-23 판부터 경고 단계가 생기고, 치명 규칙 23종과 커널 덤프·비정상 종료 확인이 더해졌습니다. 이전 판에서 바꿀 때는 `rhel-health-check` 파일 하나만 바꾸면 됩니다.[](source:plan)
- 대상 서버의 로그인 셸이 `csh`·`tcsh` 여도 점검 스크립트를 `bash` 로 실행합니다(2026-12-17 판부터).[](source:csh)

@answer scope="rhel-log-health-check 브랜치 226254a5(2026-12-24) 기준 · 화면은 가짜 gossh 로 시험 로그 4대(node01~04)를 읽은 실제 실행 결과(--no-sar, hostname·로그·설치일은 시험값)"
@meta locale=ko
@source readme title="README.md: 동작 방식, 플래그, 탐지 영역" path=README.md
@source plan title="탐지확대_계획서.md: 2026-12-23 판에서 바뀐 것과 시험 결과" path=탐지확대_계획서.md
@source wrapper title="health_check.sh: 대화형 실행 스크립트" path=health_check.sh
@source csh title="595bb741: csh/tcsh 로그인 셸에서도 bash 로 실행" path=health_check.sh

## 0. 도구 요약 (핵심 사실) {#summary}

@facts id=rhel-facts
| 도구 이름 | 레드햇 log check (`rhel-health-check` 바이너리 + `health_check.sh` 실행 스크립트) |
| 대상 | RHEL·Rocky Linux 서버 여러 대 (`/bin/bash` 만 있으면 됨) |
| 하는 일 | `/var/log/messages`(보관 로테이션 포함), `dmesg`, `last -F`, 커널 덤프 폴더(`/var/crash`), `sar` 를 읽어 치명 장애·경고·재부팅·고부하 시점을 리포트로 만듭니다. |
| 서버 변경 | 없음. 읽기 전용입니다. {good:읽기 전용} |
| 접속 방법 | 관리 서버의 `gossh` 로 접속합니다. 호스트를 100대씩 묶어 실행합니다. |
| 리포트 저장 | 화면과 같은 내용을 `LOG/health-report-<시각>.txt` 에 평문으로 저장합니다. `rhel-health-check` 를 직접 실행하면 현재 폴더에 `health-report-<시각>.txt` 로 저장합니다. |
| 붙여넣기 안전 | 리포트의 모든 줄은 `# ` 로 시작합니다. 터미널에 잘못 붙여 넣어도 명령이 실행되지 않습니다. |
| 판정 | `CRITICAL`(치명 로그 있음), `WARN`(치명 로그는 없고 경고만 있음), `OK`, `NO_LOG`(로그를 읽지 못해 확인 못 함), `CONN_ERR`(접속 실패) |

## 1. 어떤 일을 하려면 어떤 명령을 실행하나? (명령 찾기) {#commands}

| 하려는 일 | 명령 |
| --- | --- |
| 질문에 답하며 점검한다 | `./health_check.sh` |
| 질문 없이 기본값으로 점검한다 | `./health_check.sh -y --hosts hosts.txt` |
| user 를 지정해 질문 없이 점검한다 | `HEALTH_USER=prod ./health_check.sh -y` |
| 특정 날짜 로그를 더 본다 | `./rhel-health-check -hosts hosts.txt -date 2026-12-10` |
| sar 사용률 점검을 빼고 빨리 본다 | `./health_check.sh -y --hosts hosts.txt --no-sar` |
| sar 기간과 임계값을 바꾼다 | `./health_check.sh -y --hosts hosts.txt --from 2026-12-01 --to 2026-12-15 --threshold 80` |
| 경고를 빼고 치명 장애만 본다 | `./health_check.sh -y --hosts hosts.txt -no-warn` |
| 현재 messages 만 본다 | `./rhel-health-check -hosts hosts.txt -rotated 0` |
| gossh 경로를 직접 준다 | `./health_check.sh --gossh /opt/mgmt/bin/gossh` |
| 사용법을 본다 | `./health_check.sh -h` |

## 2. 처음 사용하기 전에 무엇을 준비하나? {#prepare}

1. 같은 폴더에 `rhel-health-check`, `health_check.sh` 가 있는지 확인합니다. 실행 권한이 없으면 `chmod +x rhel-health-check health_check.sh` 를 실행합니다. 빌드는 필요 없습니다.
2. 관리 서버에 `gossh` 가 있는지 확인합니다. `PATH` 나 `/usr/local/bin` 에 없으면 `health_check.sh` 맨 위의 `GOSSH_BIN` 에 경로를 적습니다.
3. 호스트 목록을 만듭니다. `cp hosts.example.txt hosts.txt` 뒤 한 줄에 서버 하나를 적습니다. `#` 줄은 주석입니다.
4. root 로 접속되는지 확인합니다. 일반 계정이면 `/var/log/messages` 를 읽지 못해 상태가 `NO_LOG` 로 나오고 노란색 `[주의]` 에 계정 이름이 나옵니다.

| `health_check.sh` 맨 위 변수 | 기본값 | 뜻 |
| --- | --- | --- |
| `GOSSH_BIN` | 비어 있음 | `gossh` 실행 파일 절대 경로 |
| `USER_ROUTE` | 비어 있음 | user 선택 스크립트(`info_mn.sh`, `info.sh`) 경로. 채우면 user 를 고르고 `<user>.txt` 를 씁니다. |
| `HOSTS_DIR` | 비어 있음 | `<user>.txt` 를 찾을 폴더 |
| `DEFAULT_HOSTS` | `hosts.txt` | `USER_ROUTE` 를 안 쓸 때 읽는 호스트 파일 |
| `CONFIG_FILE` | 비어 있음 | 설정 JSON 경로 |
| `REPORT_DIR` | `LOG` | 평문 리포트를 저장할 폴더 |

## 3. 실행하면 무엇을 묻나? {#questions}

`USER_ROUTE` 를 채웠으면 user 를 먼저 고릅니다. 채우지 않고 `--hosts` 도 주지 않았으면 0번(호스트 목록 파일)을 묻습니다. 그다음 1~3번을 묻습니다. Enter 만 누르면 기본값입니다.

| 질문 | 기본값 | 뜻 |
| --- | --- | --- |
| 0) 호스트 목록 파일 | `hosts.txt` | 점검할 서버 목록 파일입니다. user 를 골랐거나 `--hosts` 를 줬으면 묻지 않습니다. |
| 1) 로테이션 로그 검사 개수 | `all` | 보관 파일 전체를 봅니다. `0` 은 현재 `messages` 만, 숫자는 최근 그 개수만 봅니다. 일부만 보면 그 이전 재부팅은 리포트에서 빠집니다. |
| 2) 특정일 추가 검사 | 건너뜀 | `YYYY-MM-DD` 를 넣으면 그날 로그를 따로 확인합니다. |
| 3) 사용량 특정 기간 지정 | `N` | `y` 이면 `sar` 시작일·종료일을 묻습니다. `N` 이면 최근 30일, 임계값 90% 입니다. |

@image id=shot-ask path=images/term_rhel_ask.png alt="health_check.sh 가 묻는 0~3번 질문" caption="health_check.sh 질문: 0번과 1번은 Enter(기본값), 2번에 날짜를 넣은 예"

재부팅 전후 1000줄 검사는 항상 하므로 묻지 않습니다. 질문을 모두 건너뛰려면 `-y` 를 줍니다.

## 4. 점검은 어떤 순서로 진행되나? {#flow}

@workflow id=rhel-flow title="rhel-health-check 점검 흐름"
| role frontend | 사용자 |
| role backend | 원격 읽기 |
| role security | 판정 |
| role external | 리포트 |
| lane prep | 준비 |
| lane collect | 수집 (읽기 전용) |
| lane judge | 판정과 리포트 |
| ask | health_check.sh 질문 | frontend | prep |
| hosts | 호스트 목록 | frontend | prep |
| s1 | 1단계 로그·dmesg·설치일 | backend | collect |
| s2 | 2단계 재부팅 전후 1000줄 | backend | collect |
| s3 | 3단계 sar 30일 | backend | collect |
| filter | 정상·안내 로그 걸러냄 | security | judge |
| rule | 6개 영역 치명 규칙 | security | judge |
| warn | 경고 규칙 | security | judge |
| report | 호스트별 상세 | external | judge |
| sum | 전체 요약 표 | external | judge |
| ask > hosts | |
| hosts > s1 | gossh 100대씩 |
| s1 > s2 | 부팅 흔적 서버만 |
| s1 > s3 | 접속 성공 서버 |
| s1 > filter | |
| s2 > filter | 읽은 로그 |
| s3 > report | 90% 이상 구간 |
| filter > rule | |
| filter > warn | |
| rule > report | CRITICAL | emphasis |
| warn > report | WARN |
| report > sum | |

@steps id=rhel-steps
| r1 | 1단계 로그·dmesg·설치일 | `messages` 와 보관 로테이션 전체(`.gz`, `.xz`, `.bz2` 포함), `dmesg`, `last -F`, 커널 덤프, 설치일 참조 파일을 한 번에 읽습니다. 전원이 끊겨 깨진 로그도 끝까지 읽고, 같은 로그가 쏟아지면 개수만 세어 뒤의 장애를 놓치지 않습니다. | rhel-flow | s1 |
| r2 | 2단계 재부팅 전후 1000줄 | 부팅 흔적이 있는 서버만 다시 접속해, 재부팅마다 앞뒤 1000줄에 치명 로그가 있었는지, 앞에 정상 종료 기록이 있는지 봅니다. | rhel-flow | s2 |
| r3 | 3단계 sar 30일 | `/var/log/sa` 의 최근 30일 `sar -u`, `sar -r` 에서 90% 이상 구간의 시작·끝·피크를 기록합니다. `--no-sar` 이면 건너뜁니다. | rhel-flow | s3 |
| r4 | 정상·안내 로그 걸러냄 | 디버그, 드라이버 초기화, 온도 정상 복구 같은 줄을 뺍니다. 보정된 ECC 와 사용자 앱이 낸 GPU Xid 는 치명 판정에서만 빼고 경고로 넘깁니다. | rhel-flow | filter |
| r5 | 6개 영역 치명 규칙 | 남은 로그 중 치명 규칙에 맞는 것만 남기고 내부 가중치로 확정합니다. 점수는 보이지 않고 의심 확률과 1줄 힌트만 보입니다. | rhel-flow | rule |
| r7 | 경고 규칙 | 치명이 아닌 이상 징후를 종류별로 묶어 횟수, 기간, 대상 장치, 최근 로그 한 줄을 남깁니다. `-no-warn` 이면 건너뜁니다. | rhel-flow | warn |
| r6 | 전체 요약 표 | 리포트 맨 아래에 `CRITICAL`·`WARN`·`OK`·`NO_LOG`·`CONN_ERR` 대수와 호스트별 한 줄 표가 나옵니다. | rhel-flow | sum |

## 5. 리포트는 어떻게 읽나? {#read}

맨 아래 `[전체 요약]` 부터 읽고, `CRITICAL` 서버의 상세 블록으로 올라갑니다. `WARN` 서버는 그다음에 봅니다. `NO_LOG` 는 이상이 없다는 뜻이 아니라 로그를 읽지 못했다는 뜻이므로 `[주의]` 의 이유를 먼저 해결합니다.

1. `[전체 요약]` 줄과 표에서 `CRITICAL`, `WARN`, `OK`, `NO_LOG`, `CONN_ERR` 대수, `경고` 종류 수, `HW연관`, `90%+ 최신시점` 을 봅니다.
2. `[90%+ 고부하 발생 시점 요약]` 에서 CPU·메모리가 90% 를 넘은 날짜와 시간대를 봅니다.
3. 상세 블록에서 `HW:`·`OS:` 태그, 의심 확률, `↳ [dmesg 연관: ...]` 줄, 1줄 힌트를 봅니다.
4. `경고` 줄 아래 `(경고)` 묶음에서 횟수와 `대상:` 을 봅니다. 같은 장치에서 횟수가 계속 늘면 점검 대상입니다.
5. 노란색 `[경고] OS 설치일 참조 파일 수정 의심` 은 참고용입니다. 크리티컬 건수와 `경고` 종류 수에 들어가지 않습니다.

@image id=shot-summary path=images/term_rhel_summary.png alt="rhel-health-check 리포트의 전체 요약" caption="전체 요약: node01 CRITICAL 3건, node02 WARN(보정된 PCIe 오류·앱 크래시·자동 마운트), node03 OK, node04 접속 실패"

@image id=shot-detail path=images/term_rhel_detail.png alt="rhel-health-check 리포트의 호스트별 상세" caption="호스트별 상세: 태그별 의심 확률, 원문 로그 줄 번호, 1줄 힌트, 경고 묶음, 재부팅 전후 크리티컬, last 대조"

@callout level=warning title="힌트는 참고용입니다"
| 1줄 힌트는 로그 패턴으로 추정한 문구입니다. 부품 교체나 복구 전에 원본 로그와 장비 상태를 직접 확인합니다. |

## 6. 무엇을 치명 장애로 잡나? {#domains}

| 영역 | 대표 태그 | 2026-12-23 판에 더한 것 |
| --- | --- | --- |
| 커널·OS 치명 오류 | `OS:커널패닉`, `OS:커널BUG`, `OS:커널Oops`, `OS:CPU락업(Hard)`, `OS:태스크Hang`, `OS:메모리고갈(OOM)` | `OS:커널메모리손상`, `OS:스왑-I/O`, `OS:파일핸들고갈`, `OS:커널덤프`, `OS:비정상종료` |
| 서버 하드웨어 | `HW:CPU-MCE`, `HW:메모리-ECC(UE)`, `HW:펌웨어-GHES/BERT`, `HW:PCIe-AER`, `HW:임계과열`, `HW:전원/팬-IPMI` | `HW:NMI-하드웨어`, `HW:PCIe-DPC`, `HW:PCIe-장치응답없음`, `HW:IOMMU오류`, `HW:NIC-하드웨어` |
| 물리 스토리지 | `HW:디스크-NVMe`, `HW:디스크-SMART`, `HW:디스크-미디어오류`, `HW:RAID컨트롤러`, `HW:SW-RAID`, `HW:디스크-I/O` | `HW:디스크-이탈`, 디스크가 빠진 채 조립된 `HW:SW-RAID`, RHEL 9·10 의 I/O 오류 문구 |
| SAN·파일시스템 | `OS:Multipath단절`, `OS:SAN-iSCSI단절`, `OS:SAN-FC경로단절`, `OS:파일시스템-RO`, `OS:파일시스템-XFS`, `OS:파일시스템-EXT4`, `OS:스토리지-NFS` | `OS:마운트실패`(3회 이상), `OS:SAN-NVMeoF단절`, `OS:파일시스템-Lustre`, `OS:파일시스템-GPFS`, `OS:파일시스템-GFS2` |
| GPU·InfiniBand | `HW:GPU-Xid`, `HW:GPU-버스이탈`, `HW:IB-HCA` | Xid 46·54·109·110·136·140·143~150·154~158 등, `HW:GPU-초기화실패`, `OS:GPU-FabricManager`, `HW:IB-링크` |
| 네트워크·핵심 데몬 | `OS:네트워크-Bonding`, `OS:네트워크-NIC행`, `OS:부팅실패`, `OS:systemd크래시`, `OS:데몬-SSSD`, `OS:핵심데몬크래시` | `OS:네트워크-테이블고갈`, `OS:디스크가득참`, 핵심 서비스 실패 반복 |

같은 태그가 4건 이상이면 처음과 마지막 로그만 남기고 시각 범위를 붙입니다. SAN 경로 단절 뒤에 따라 나오는 `HW:디스크-I/O` 같은 2차 오류는 따로 세지 않습니다.

GPFS 와 서버 제조사 관리 프로그램의 로그 문구는 공식 자료로 확인하지 못해 알려진 형태로만 넣었습니다.

## 7. 경고에는 무엇이 나오나? {#warnings}

경고는 종류마다 한 묶음으로 나옵니다. 크리티컬 건수에 들어가지 않으며, 경고만 있는 서버는 상태가 `WARN` 입니다.

| 분야 | 경고로 보여 주는 것 |
| --- | --- |
| 메모리·PCIe | 보정된 메모리 오류 `HW:메모리-ECC(CE)`, 보정된 PCIe 오류 `HW:PCIe-AER(보정)`, 슬롯 링크 끊김, 원인 미상 NMI, BMC 통신 오류 |
| 디스크·RAID | `HW:디스크-SMART경고`, `HW:디스크-SATA링크`, `HW:RAID-이벤트`, `HW:RAID-리셋`, 한두 번뿐인 I/O 오류 |
| GPU·InfiniBand | 앱이 낸 Xid `HW:GPU-Xid(앱)`, 목록에 없는 Xid `HW:GPU-Xid(기타)`, `HW:GPU-SXid`, `HW:IB-경고` |
| 커널·앱 | `OS:커널경고`, `OS:앱크래시`, `OS:메모리할당실패`, `OS:프로세스제한`, `OS:kdump불가`, 따로 분류되지 않은 드라이버 오류 `OS:커널오류(기타)` |
| 파일시스템 | `OS:파일시스템-경고`, `OS:스토리지-NFS경고`, `OS:자동마운트`, 한두 번뿐인 마운트 실패 |
| 네트워크·데몬 | `OS:네트워크-본딩일부`, `OS:네트워크-링크끊김`(5회 이상), `OS:네트워크-IP충돌`, `OS:계정조회(LDAP)`, `OS:시각동기실패`(3회 이상), `OS:서비스실패`, `OS:로그유실` |
| 재부팅 | `OS:비정상종료(의심)`, 보관된 로그보다 오래된 커널 덤프 |

경고가 필요 없으면 `-no-warn` 을 줍니다. 특정 경고만 줄이려면 설정 JSON 의 `warn_rules` 에 쓸 규칙을 모두 적습니다. 규칙마다 `repeat_min` 으로 최소 횟수를 정합니다. `warn_rules` 를 적으면 내장 경고 규칙은 쓰지 않습니다.

## 8. 재부팅과 last 대조는 어떻게 보나? {#reboot}

| `last 대조` 표시 | 뜻 |
| --- | --- |
| 로그에서 부팅 확인 | `last -F` 의 재부팅과 로그의 부팅 흔적이 ±15분 안에서 맞습니다. {good:정상} |
| [주의] 검사한 로그 기간 안인데 부팅 마커 없음 | 패턴을 못 잡았거나 로그가 사라졌을 수 있습니다. 요약 표의 재부팅 칸에 `(미탐N)` 이 붙습니다. {caution:확인 필요} |
| 검사 범위 밖 | `-rotated` 로 일부 로그만 봐서 확인하지 못했습니다. |
| 로그 보관 기간 밖 | 보관된 로그보다 오래된 재부팅입니다. |

`rsyslogd` 시작 줄만 있는 묶음은 재부팅이 아니라 rsyslog 재시작일 수 있어 따로 표시합니다.

꺼진 방식도 함께 봅니다.

| 표시 | 뜻 |
| --- | --- |
| `* 앞에 정상 종료 기록 없음` | 재부팅 앞에 정상 종료 로그가 없습니다. 전원 차단, 강제 리셋, 패닉일 수 있습니다. BMC·SEL 의 전원 기록을 봅니다. {caution:확인 필요} |
| `OS:비정상종료` (크리티컬) | 정상 종료 기록이 없고, 부팅 때 파일시스템 복구 흔적까지 있습니다. {bad:치명} |
| `OS:비정상종료(의심)` (경고) | 정상 종료 기록만 없습니다. {caution:확인 필요} |
| `OS:커널덤프` (크리티컬) | 검사한 로그 기간 안에 커널 덤프가 생겼습니다. 덤프 안의 패닉 원인 줄을 함께 보여 줍니다. {bad:치명} |
| `OS:커널덤프(지난 것)`, `OS:커널덤프(수동 시험)` (경고) | 보관된 로그보다 오래된 덤프이거나 손으로 일으킨 시험 덤프입니다. |

덤프 위치는 `/etc/kdump.conf` 의 `path` 를 따르고, 없으면 `/var/crash` 를 봅니다. 다른 곳이면 설정 JSON 의 `crash_dir` 에 적습니다. 최근 10개만 봅니다.

## 9. 문제가 생기면? {#trouble}

| 증상 | 확인할 것 |
| --- | --- |
| 모든 서버가 `CONN_ERR` | `gossh -w hosts.txt uptime` 으로 접속을 먼저 확인합니다. `gossh` 경로는 `GOSSH_BIN` 이나 `--gossh` 로 줍니다. |
| 재부팅 표 위에 노란색 `[주의]` 와 계정 이름 | 접속 계정이 `/var/log/messages` 를 읽을 수 없습니다. root 로 접속하게 맞춥니다. |
| 설치일 `확인 불가`, 재부팅 `-` (예전 버전) | 대상 서버 로그인 셸이 csh·tcsh 였습니다. 2026-12-17 이후 판으로 바꾸면 해결됩니다. |
| 최신 판에서도 설치일만 `확인 불가` | 그 서버에서 `rpm -q basesystem` 결과와 anaconda 설치 기록 파일을 찾지 못한 것입니다. |
| 리포트의 로그에 `；` `＜` `＞` 같은 넓은 글자가 있다 | csh 에 붙여 넣어도 명령이 실행되지 않게 `;` `<` `>` 와 파이프 등을 넓은 글자로 바꿔 출력한 것입니다. 원문은 대상 서버의 로그에서 봅니다. |
| 경고가 너무 많이 나온다 | `-no-warn` 으로 끄거나, 설정 JSON 의 `warn_rules` 로 필요한 경고만 남깁니다(7절). |
| 상태가 `NO_LOG` 이고 `로그 못 읽음 N대` 가 나온다 | `/var/log/messages` 가 없거나, 비어 있거나, 읽을 권한이 없습니다. 상세 블록의 노란색 `[주의]` 에 이유가 나옵니다. rsyslog 가 실행 중인지, 디스크가 가득 차지 않았는지, root 로 접속하는지 확인합니다. |
| 2026-12-23 까지의 판에서 로그 파일이 없는 서버가 `OK` 로 나왔다 | 그 판까지는 로그를 읽지 못해도 `OK` 로 나왔습니다. 2026-12-24 판으로 바꾸면 `NO_LOG` 로 나옵니다. |
| 오래 걸린다 | `--no-sar` 로 sar 를 빼거나, `-rotated` 로 로테이션 개수를 줄입니다. 일부만 보면 그 이전 재부팅은 빠집니다. |
| 리포트를 터미널에 붙여 넣었다 | 줄마다 `#` 주석이라 명령은 실행되지 않습니다. csh 에서는 `#: Command not found.` 만 나옵니다. |

## 10. 자주 묻는 질문 (FAQ) {#faq}

| 질문 | 답 |
| --- | --- |
| 서버 설정을 바꾸나요? | 아니요. 로그와 명령 결과를 읽기만 합니다. 원격 스크립트에는 재부팅·종료 명령이 없습니다. |
| 보정된(CE) ECC 오류도 잡나요? | 예. 경고 `HW:메모리-ECC(CE)` 로 횟수와 DIMM 위치를 보여 줍니다. 비보정(UE) 오류는 크리티컬 `HW:메모리-ECC(UE)` 입니다. |
| 예전 판에서 OK 이던 서버가 WARN 이나 CRITICAL 로 나옵니다. | 예전 판이 보지 않던 로그까지 보기 때문입니다. 원문 로그의 날짜와 내용을 확인합니다. |
| 의심 확률은 무엇인가요? | 내부 가중치로 계산한 확신 정도입니다. 점수 숫자는 보이지 않습니다. |
| 리포트 파일은 어디에 있나요? | `./health_check.sh` 로 실행하면 `LOG/health-report-<시각>.txt` 입니다. 색상 코드 없이 평문으로 저장합니다. |
| 소스는 어디에 있나요? | `rhel-log-health-check` 브랜치에는 실행에 필요한 파일만 있습니다. Go 소스와 시험은 `master` 브랜치의 `HPC/rhel-log-health-check` 폴더에 있습니다. |
