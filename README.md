# rhel-log-health-check

여러 대의 RHEL·Rocky Linux 서버를 대상으로 치명 장애 로그, OS 설치일자, 재부팅 전후 문맥, CPU와 메모리 90% 이상 고부하 시점을 한 번에 수집해 점검하는 읽기 전용 도구입니다.

정적 바이너리인 `rhel-health-check`와 실행 스크립트 `health_check.sh`가 저장소에 함께 들어 있어 Go 컴파일러가 없는 폐쇄망 환경에서도 곧바로 실행할 수 있습니다.

---

## 어떻게 동작하는지

`health_check.sh`가 점검 대상을 고른 뒤 `rhel-health-check` 바이너리를 호출하면, 관리 서버에서 대상 서버들로 읽기 전용 원격 점검을 세 단계로 실행합니다.

### 1단계: 로그, `dmesg`, 설치일, 재부팅 흔적 일괄 수집

기본 `gossh` 모드에서는 호스트를 100대씩 묶어 배치로 명령을 보냅니다. 각 대상 서버의 `/var/log/messages`와 보관된 로테이션 파일 전체(`messages-YYYYMMDD[.gz]`와 `messages.1`, `messages.2.gz` 같은 숫자형 모두)를 한꺼번에 조회하며, `.gz`, `.xz`, `.bz2` 압축 로그도 바로 풀어서 읽습니다.

전송량을 줄이고 `gossh`의 위험 명령어 차단에 걸리지 않기 위해 원격 필터 정규식에서 일부 예약어를 문자 클래스 형태로 감싸 보냅니다. 특정 일자를 지정하면 해당 날짜가 찍힌 과거 로테이션 파일만 골라 추가로 확인합니다.

### 2단계: 재부팅 서버 전후 1000줄 정밀 확인

1단계에서 부팅 마커가 발견된 호스트만 골라 병렬로 다시 접속합니다. 같은 파일에서 5000줄 안에 몰려 있는 부팅 마커는 한 번의 재부팅으로 묶고(새 `Linux version` 줄이 나오면 다음 부팅으로 나눔), 각 재부팅 시점 앞뒤 1000줄을 읽어 직전·직후 치명 로그가 있었는지 확인합니다.

부팅 마커는 대소문자 구분 없이 찾으며, printk 타임스탬프가 붙은 커널 줄(`kernel: [    0.000000] Linux version`)과 RHEL 6~9의 rsyslogd 시작 줄(`rsyslogd: [origin ...] start`)도 잡습니다. rsyslogd 시작 줄만 있는 묶음은 rsyslog 서비스 재시작일 수 있어 따로 표시합니다. 예전 기본 `boot_markers`가 그대로 든 `config.json`은 실행 시 새 기본값으로 바꿔 씁니다.

### `last` 재부팅 기록 대조

1단계에서 `last -F`(wtmp)의 재부팅 기록도 함께 읽어, 로그에서 찾은 재부팅과 ±15분 안에서 맞춰 봅니다. 리포트의 `last 대조` 줄에서 각 재부팅을 `로그에서 부팅 확인`, `[주의] 검사한 로그 기간 안인데 부팅 마커 없음`(패턴 미탐 또는 로그 유실 의심), `검사 범위 밖`(`-rotated`로 일부만 검사), `로그 보관 기간 밖`으로 나눠 보여 줍니다. 요약 표의 `재부팅` 칸에는 미탐 의심 건수가 `(미탐N)`으로 붙습니다. `-no-last`로 끌 수 있습니다.

### 3단계: 최근 30일 `sar` CPU·메모리 사용률 수집

1단계 접속에 성공한 서버들을 대상으로 `/var/log/sa` 아래의 `saYYYYMMDD` 또는 `saDD` 파일을 읽어 최근 30일치 `sar -u`와 `sar -r` 값을 모읍니다. CPU와 메모리 사용률이 90% 이상 올라간 연속 구간을 추려 시작·종료 시각과 피크 값을 기록합니다. `--no-sar` 옵션을 주면 이 단계는 건너뜁니다.

### 오탐 배제, `dmesg` 연관 연결, 설치일 검증

수집된 로그는 바로 경고로 올리지 않고 두 번 걸러 판정합니다. 먼저 `debug` 메시지, 단일 비트 ECC 보정 로그, 드라이버 초기화 알림, 온도 정상 복구, 사용자 공간 `traps:` GPF나 사용자 GPU Xid, 광학 드라이버 프로브 같은 경고성 문구를 1차에서 덜어냅니다.

남은 로그 가운데 6개 도메인의 치명 규칙에 맞는 항목만 추린 뒤, 내부 가중치로 확정 여부를 가립니다. 리포트 바깥에는 점수 숫자를 노출하지 않고 태그별 의심 확률과 1줄 확인 힌트만 보여 줍니다.

확정된 로그는 파일과 장애 태그 단위로 묶입니다. 같은 태그가 4건 이상 몰리면 최초 로그와 최근 로그만 남기고 발생 시각 범위를 덧붙여 요약합니다. `dmesg` 출력과 장애 태그 또는 장치 식별자가 맞으면 해당 로그 바로 아래에 `↳ [dmesg 연관: ...]` 줄을 이어 붙이고, `messages`에 없는 항목만 `[dmesg 단독 검출]`로 따로 적습니다.

OS 설치일자는 `rpm -q basesystem` 설치 시각과 `/var/log/anaconda/anaconda.log`, `/var/log/anaconda.log`, `/root/anaconda.log`, `/root/anaconda-ks.cfg`, `/root/install.log`의 타임스탬프를 교차 대조해 판별합니다.

정상 상태에서는 출처 파일 경로를 가리고 `YYYY-MM-DD` 날짜만 보여 줍니다. 반대로 참조 파일의 수정일, 생성일, 메타데이터 변경 시각이 기준일과 엇갈려 수정된 정황이 보일 때만 노란색 경고와 함께 의심 파일 경로와 사유를 적습니다. 이 경고는 참고용이며 크리티컬 장애 건수에는 들어가지 않습니다.

### 원격 로그인 셸이 csh·tcsh인 서버

원격 점검 명령은 대상 서버의 로그인 셸(csh·tcsh·bash 무엇이든)에서 `printf '%b' '...' | bash` 형태로 보내 항상 bash가 실행합니다. 예전에는 로그인 셸이 csh·tcsh인 서버에서 bash 문법 스크립트가 돌지 않아 설치일이 `확인 불가`, 재부팅 시점과 요약이 `-`로만 나왔습니다. 대상 서버에는 `/bin/bash`만 있으면 됩니다.

접속 계정이 `/var/log/messages`를 읽을 권한이 없으면(일반 계정으로 접속한 경우) 재부팅 표 위에 노란색 `[주의]` 문구로 계정 이름과 함께 알려 줍니다. 이때는 gossh 설정에서 root로 접속하도록 맞추면 됩니다.

---

## 어떻게 사용하는지

### 1. 폐쇄망 환경에서 바로 실행하기

저장소를 받은 디렉터리에서 바이너리와 스크립트에 실행 권한을 준 뒤 호스트 목록만 준비하면 됩니다.

```bash
chmod +x rhel-health-check health_check.sh
cp hosts.example.txt hosts.txt
vi hosts.txt

# 대화형 메뉴로 실행
./health_check.sh

# 질문 없이 기본값으로 바로 실행
./health_check.sh -y --hosts hosts.txt
```

### 2. `health_check.sh` 상단 변수 맞추기

운영 환경에 맞게 `health_check.sh` 맨 위 변수를 채우면 매번 인자를 넘기지 않아도 됩니다. `USER_ROUTE`를 채우면 실행할 때 `user`를 고르고 해당 이름의 호스트 목록 파일을 자동으로 연결합니다.

| 변수 이름 | 기본값 | 설명 |
|---|---|---|
| `GOSSH_BIN` | 비어 있음 | `PATH`나 `/usr/local/bin`에 `gossh`가 없을 때 넣는 실행 파일 절대 경로 |
| `USER_ROUTE` | 비어 있음 | AWX `awx_node_info.sh` 방식의 `info_mn.sh`와 `info.sh`가 들어 있는 디렉터리 또는 `user` 이름을 출력하는 스크립트 경로 |
| `HOSTS_DIR` | 비어 있음 | `user` 선택 시 `${user}.txt`를 찾을 디렉터리로, 비워 두면 스크립트 위치와 현재 디렉터리 순으로 탐색 |
| `DEFAULT_HOSTS` | `hosts.txt` | `USER_ROUTE`를 쓰지 않을 때 읽는 기본 호스트 파일 이름 |
| `CONFIG_FILE` | 비어 있음 | 사용자 정의 설정 JSON 파일 경로 |
| `REPORT_DIR` | `LOG` | ANSI 색상 코드를 뺀 평문 리포트를 저장할 디렉터리 |

### 3. 실행 시 묻는 질문과 기본값

`./health_check.sh`를 실행하면 `USER_ROUTE`가 지정된 경우 먼저 `user`를 고른 뒤 세 가지만 묻습니다. `USER_ROUTE`와 `--hosts` 옵션이 모두 비어 있을 때만 호스트 목록 파일 경로를 먼저 확인합니다.

1. 로테이션 로그 검사 개수는 기본값 `all`로 보관 파일 전체를 검사합니다. `0`을 입력하면 현재 `messages`만 보고, 숫자를 입력하면 최근 로테이션 그 개수만 봅니다. 일부만 보면 그 이전 재부팅은 리포트에서 빠집니다.
2. 특정일 추가 검사는 `YYYY-MM-DD` 날짜를 입력할 때만 그날 로그를 별도로 뒤집니다. 그냥 Enter를 누르면 건너뜁니다.
3. 사용량 특정 기간 지정 여부는 기본값이 `N`입니다. `y`를 고를 때만 `sar` 시작일과 종료일을 묻고, 그 외에는 최근 30일 범위와 경보 임계값 90%로 조회합니다.

재부팅 검사는 보관 로그 내 모든 재부팅 전후 1000줄을 항상 기본으로 확인하므로 따로 묻지 않습니다. 자동화 배치에서 질문까지 모두 생략하려면 `-y` 플래그나 `HEALTH_USER` 환경변수를 함께 넘기세요.

```bash
HEALTH_USER=prod ./health_check.sh -y
```

### 4. 리포트 읽는 순서

리포트는 위에 호스트별 상세 내용을 두고 맨 아래에 전체 요약을 배치합니다. 긴 출력에서 요약을 먼저 보려면 터미널 끝이나 `LOG/health-report-*.txt` 파일 하단부터 확인하세요.

1. 맨 아래 `[전체 요약]` 줄과 요약 표에서 `CRITICAL`, `OK`, `CONN_ERR` 대수와 `HW연관` 여부, 90% 이상 최신 피크 시점을 훑어봅니다.
2. 바로 아래 `[90%+ 고부하 발생 시점 요약]` 블록에서 CPU와 메모리 사용률이 90%를 넘은 날짜와 시간 구간을 확인합니다.
3. 이상이 잡힌 호스트의 상세 블록으로 올라가 `HW:` 또는 `OS:` 태그, 의심 확률, `↳ [dmesg 연관: ...]` 줄, 1줄 조치 힌트를 대조합니다.
4. 노란색 `[경고] OS 설치일 참조 파일 수정 의심` 문구가 떴다면 해당 참조 파일이 나중에 손대졌는지 따로 점검합니다.

리포트에 나오는 조치 힌트는 로그 패턴을 대조해 추정한 참고 문구입니다. 환경이나 장비 구성에 따라 다를 수 있으므로 실제 교체나 복구 작업 전에 반드시 원문 로그와 장비 상태를 추가로 확인해야 합니다.

---

## 탐지 대상과 오탐 배제

### 6개 치명 장애 도메인

| 도메인 | 대표 태그 | 주요 탐지 패턴 |
|---|---|---|
| 커널과 OS 치명 오류 | `OS:커널패닉`, `OS:커널BUG`, `OS:커널Oops`, `OS:커널GPF`, `OS:CPU락업(Hard)`, `OS:태스크Hang`, `OS:RCU-Stall`, `OS:메모리고갈(OOM)` | `kernel panic`, `BUG:`, `Oops:`, `general protection fault`, `hard/soft lockup`, D-state `blocked` 반복, `detected stall`, OOM Killer 및 `systemd-oomd` 종료 |
| 서버 하드웨어 | `HW:CPU-MCE`, `HW:메모리-ECC(UE)`, `HW:펌웨어-GHES/BERT`, `HW:PCIe-AER`, `HW:임계과열`, `HW:전원/팬-IPMI` | MCE 치명 오류, EDAC 비보정 ECC, APEI GHES 치명 메모리 손상 및 `FRU:` 위치, PCIe AER Fatal/Uncorrected, 온도 임계 초과, IPMI PSU·팬·전압 실패 |
| 물리 스토리지 HW | `HW:디스크-NVMe`, `HW:디스크-SMART`, `HW:디스크-미디어오류`, `HW:RAID컨트롤러`, `HW:SW-RAID`, `HW:디스크-I/O`, `HW:디스크-SATA/SCSI` | NVMe 타임아웃·`Unrecovered Read Error`·`Write Fault`·컨트롤러 다운, `smartd` 치명 경고, `critical medium error`, RAID/HBA(`megaraid_sas`, `mpt3sas`, `mpi3mr`, `smartpqi`, `hpsa`, `aacraid`) Fault, `md/raid` 이탈 |
| SAN 패브릭과 파일시스템 | `OS:Multipath단절`, `OS:SAN-iSCSI단절`, `OS:SAN-FC경로단절`, `OS:파일시스템-RO`, `OS:파일시스템-XFS`, `OS:파일시스템-EXT4`, `OS:LVM공간고갈`, `OS:스토리지-NFS` | Multipath `all paths down`, iSCSI·FC 포트 단절, 읽기전용 리마운트, XFS 강제 셧다운과 `log I/O error`, EXT4/JBD2 저널 중단, Thin-Pool 고갈, NFS 무응답 반복 |
| GPU와 InfiniBand | `HW:GPU-Xid`, `HW:GPU-버스이탈`, `HW:IB-HCA` | NVIDIA 치명 Xid(`48, 56~64, 74, 79, 92, 94, 95, 119, 120`), `fallen off the bus`, `nvidia-fabricmanager`·`nvswitch` 치명 오류, Mellanox `mlx4/5_core` 펌웨어·헬스 오류 |
| 네트워크와 핵심 데몬 | `OS:네트워크-Bonding`, `OS:네트워크-NIC행`, `OS:부팅실패`, `OS:systemd크래시`, `OS:데몬-SSSD`, `OS:루트디스크/인증`, `OS:핵심데몬크래시` | Bonding 전체 슬레이브 단절, `NETDEV WATCHDOG` TX 타임아웃, 응급 셸 진입 및 루트 마운트 실패, `systemd[1]` 코어덤프, `sssd` 비정상 종료, 인증 토큰 오류, 핵심 데몬 `segfault` 반복 |

### 자동으로 거르는 경고와 오탐 항목

- `debug:` 디버그 로그
- 단일 비트 자동 보정 ECC(`Corrected error`, `CMCI`, `single-bit ECC`)와 단발성 APEI 보정 블록
- 부팅 시 `EDAC` 드라이버 초기화, `rasdaemon` 트레이스포인트 활성화, `mcelog` 정상 기동 알림
- 온도 정상 복구(`temperature normal`)와 치명 오류가 동반되지 않은 단순 `EXT4`/`XFS` 경고
- 사용자 애플리케이션에서 유발된 GPU Xid(`13, 31, 32, 43, 45`)와 사용자 공간 `traps:` GPF
- 단독 크래시가 없는 비치명 커널 `WARNING: CPU:` 스택 추적
- 광학·이동식 드라이브(`sr*`, `scd*`, `fd*`, `loop*`)의 미디어 미삽입 프로브
- SAN 경로 단절(`Multipath`, `iSCSI`, `FC`)과 같은 블록 장치에서 파생된 2차 `HW:디스크-I/O` 오류

---

## `rhel-health-check` 직접 실행과 주요 플래그

`health_check.sh`를 거치지 않고 바이너리를 직접 호출해 세부 옵션을 바꿀 수 있습니다.

```bash
# 기본 실행: 현재 + 보관 로테이션 전체, 모든 재부팅 전후 1000줄, last 대조, sar 30일
./rhel-health-check -hosts hosts.txt

# gossh 경로를 직접 넘겨 실행
./rhel-health-check -hosts hosts.txt -gossh-bin /opt/mgmt/bin/gossh

# 보관 로그 전체 + 특정일 추가 검사
./rhel-health-check -hosts hosts.txt -all-logs -date 2026-12-10
```

| 플래그 | 기본값 | 설명 |
|---|---|---|
| `-hosts` | `hosts.txt` | 대상 호스트 목록 파일 경로로 `#` 주석 허용 |
| `-config` | 내장 기본값 | 설정 JSON 파일 경로 |
| `-gossh-bin` | 자동 탐색 | `gossh` 실행 파일 경로로 `GOSSH_BIN` 환경변수 지원 |
| `-rotated` | `-1` | 현재 `messages` 외에 추가로 읽을 최근 로테이션 개수로 `-1`은 보관된 전체, `0`은 현재 파일만 검사 |
| `-all-logs` | `false` | 보관된 로테이션(`messages-*`, `messages.N`) 전체 검사로 `-rotated -1`과 같음 |
| `-min-score` | 내장 기본값 | 내부 판정 임계값 조정용으로 `0`을 주면 기본 설정 적용 |
| `-date` | 비어 있음 | `YYYY-MM-DD` 형식 특정일 로그 존재 여부와 이상 유무 추가 검사 |
| `-reboot-depth` | `1000` | 재부팅 전후로 확인할 로그 줄 수 |
| `-all-reboots` | `true` | 보관 로그 안의 모든 재부팅 확인으로 `-all-reboots=false`는 최근 1회만 확인 |
| `-from` / `-to` | 30일 전 / 오늘 | `YYYY-MM-DD` 형식의 `sar` 조회 기간 |
| `-threshold` | `90` | 고부하 구간으로 기록할 CPU·메모리 임계값, 단위 퍼센트 |
| `-concurrency` | `10` | 재부팅 컨텍스트 및 `per_host` 동시 실행 수 |
| `-batch-size` | `100` | `gossh` 일괄 실행 시 한 번에 묶을 호스트 수로 `0`을 주면 분할 안 함 |
| `-timeout` | `120` | 명령 실행 타임아웃, 단위 초 |
| `-color` | `auto` | 터미널 색상 출력 모드: `auto`, `always`, `never` |
| `-no-sar` | `false` | `sar` 사용량 점검 생략 |
| `-no-last` | `false` | `last`(wtmp) 재부팅 기록과 로그 부팅 마커 대조 생략 |
| `-out` | 자동 생성 | 평문 리포트 저장 경로로 비워 두면 `health-report-<시각>.txt`로 저장 |

---

## 출력을 터미널에 잘못 붙여넣어도 안전하게

리포트(화면 출력과 저장 파일)와 진행 메시지는 모든 줄이 `# `로 시작하는 셸 주석입니다. 로그 원문에 `;`, `|`, `$( )`, 백틱, `>` 같은 셸 문법이 섞여 있어도 터미널에 통째로 붙여넣었을 때 아무 명령도 실행되지 않습니다. 로그에서 온 ESC·CR 같은 제어문자는 `\x1b`처럼 보이는 표기로, 탭은 공백으로 바꿔 출력합니다.

원격 점검 스크립트는 `( ... )` 서브셸로 감싸 보내므로, 그 내용을 붙여넣어도 `exit`가 현재 셸을 닫지 않습니다. 원격 스크립트에는 재부팅·종료 계열 명령이 없습니다(`last` 결과는 `grep '^reb[o]ot'`로 거름). `health_check.sh`도 전체를 서브셸로 감쌌고, 터미널에 붙여넣은 경우를 감지하면 아무것도 실행하지 않고 안내만 출력합니다.

csh·tcsh(와 기본 설정의 zsh)는 터미널에서 직접 입력한 `#` 줄을 주석으로 보지 않고 `#`라는 명령으로 실행하려 합니다. 그래서 리포트에서는 명령을 이어 붙이거나 다시 불러올 수 있는 문자 `;` `|` `&` `<` `>` 백틱 `!`를 전각 문자(`；` `｜` `＆` `＜` `＞` `｀` `！`)로 바꿔 출력합니다. csh에 붙여넣어도 줄마다 `#: Command not found.` 같은 오류만 나고 아무 명령도 실행되지 않습니다. 로그 원문을 그대로 보려면 대상 서버의 원본 로그를 확인하세요.

csh 터미널에 원격 점검 스크립트나 `health_check.sh` 본문을 붙여넣으면 bash 문법이라 줄마다 오류가 나고, `grep`처럼 입력을 기다리는 명령이 있으면 Ctrl-C로 빠져나오면 됩니다. 재부팅·종료 계열 명령은 들어 있지 않습니다.

---

## 소스 코드는 어디에

이 브랜치에는 서버에서 실행하는 데 필요한 파일(`rhel-health-check` 바이너리, `health_check.sh`, 설정·호스트 예시, 이 문서)만 남겨 두었습니다. 바이너리는 Go 표준 라이브러리만으로 만든 정적 실행 파일이라 대상 관리 서버에 Go가 없어도 됩니다.

바이너리를 만든 Go 소스와 단위 테스트는 이 브랜치 이력의 커밋 `595bb74`에 그대로 남아 있습니다. 다시 빌드하려면 그 커밋을 받아서 빌드하세요.

```bash
git checkout 595bb74
go test ./...
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -buildvcs=false -trimpath -ldflags="-s -w" -o rhel-health-check .
```
