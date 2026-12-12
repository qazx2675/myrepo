# rhel-log-health-check

RHEL/Rocky 다중 호스트 **크리티컬 장애(세부 태그·의심%) + OS 설치일(위변조 의심 감지) + 재부팅 + sar 사용량(고부하 시점 요약)** 점검 도구 (Go + Bash 오케스트레이션, 읽기 전용).

- **크리티컬 장애 전용 탐지(내부 가중치 검증, 점수 비노출 · 의심 % 표시)**:
  - `debug:`, 단일 비트 ECC 자동 보정(`Corrected error`), 부팅 초기화(`EDAC MC: Ver`), 온도 정상 복구, `EXT4-fs warning`, 사용자 앱 GPU Xid(`13, 31, 32, 43, 45`), 사용자 앱 `traps: ... general protection fault`, `mcelog` 정상 기동, 비치명 커널 `WARNING: CPU:` 추적, 단발성 일시 I/O 등 경고·오탐을 자동 배제합니다.
  - 확정된 크리티컬 로그는 **세부 장애 태그(`HW:...`, `OS:...`)**로 분류하고, 내부 점수를 숨긴 채 **의심 %(85%~100%)** 및 **1줄 조치 힌트(추가 확인 필수 안내 포함)**를 출력합니다.
  - 동일 장애 태그가 4건 이상 반복 폭주할 경우 최초·최근 대표 로그와 발생 시각 범위로 자동 압축합니다.
- **6대 장애 도메인**:
  1. `critical_os` (`OS:...`): Kernel panic, `BUG:`, `Oops:`, GPF, Hard/Soft Lockup, Hung Task(`blocked for more than N seconds` 반복), RCU Stall, NMI/Double Fault/Stack Overflow, OOM Killer, `Call Trace:` + `RIP:/Code:`
  2. `hardware` (`HW:...`): MCE 치명, EDAC Uncorrected ECC(UE), GHES/BERT 치명, PCIe AER Fatal/Uncorrected, 임계 과열, IPMI/BMC 전원·팬·전압 치명 오류
  3. `storage_fs` (`HW:디스크-*`, `HW:RAID*`, `OS:파일시스템-*`, `OS:스토리지-NFS`): Read-only 리마운트, XFS 강제 셧다운/손상, EXT4/JBD2 오류, NVMe 타임아웃/컨트롤러 다운, RAID/HBA(`megaraid_sas`, `mpt2/3sas`, `smartpqi`, `hpsa`, `aacraid`) 장애, SW RAID(`md/raid`) 디스크 실패, Multipath `all paths down`·경로 반복 실패, LVM Thin-Pool 고갈, `blk_update_request`/SATA/SCSI/NFS 행 반복
  4. `hpc_gpu_ib` (`HW:GPU-Xid`, `HW:GPU-버스이탈`, `HW:IB-HCA`): NVIDIA 치명 Xid(`48, 56~64, 74, 79, 92, 94, 95, 119, 120`), `fallen off the bus`, `nvidia-fabricmanager`/`nvswitch` fatal, Mellanox InfiniBand(`mlx4/5_core`) 치명 오류
  5. `network` (`OS:네트워크-Bonding`, `OS:네트워크-NIC행`): Bonding 전체 인터페이스 단절(`now running without any active interface`), `NETDEV WATCHDOG` TX 큐 타임아웃
  6. `system_daemon` (`OS:부팅실패`, `OS:systemd크래시`, `OS:데몬-SSSD`, `OS:루트디스크/인증`, `OS:핵심데몬크래시`): Emergency mode/부팅 실패, `systemd[1]` 코어덤프, `sssd` watchdog 종료, `Authentication token manipulation error`, 핵심 데몬 `segfault` 반복
- **`messages` ↔ `dmesg` 인라인 연관 연결**: 장애 태그와 디바이스/식별자(`nvme0`, `MC0`, `Xid 79`, PCI 주소 등)를 대조해 관련 `dmesg` 출력을 해당 로그 바로 아래 `↳ [dmesg 연관: ...]`로 연결하고, `messages`에 없는 항목만 `[dmesg 단독 검출]`로 분리 표시합니다.
- **OS 설치일자 및 참조 파일 수정 의심 경고**:
  - 아나콘다/설치 참조 파일들(`/var/log/anaconda/anaconda.log`, `/var/log/anaconda.log`, `/root/anaconda.log`, `/root/anaconda-ks.cfg`, `/root/install.log`)과 `rpm -q basesystem` 설치시각을 3중 교차 검증해 **출처 파일명 없이 `YYYY-MM-DD`만 깔끔히 출력**합니다.
  - 만약 설치 참조 파일의 날짜·`mtime/ctime/birth`가 시스템 기준일과 어긋나 **수정/변조가 의심**되면 노란색 경고(`YYYY-MM-DD(!)` + 의심 파일 경로·사유)를 표시합니다(경고성으로 크리티컬 판정에는 영향 없음).
- **하단 요약 표 & 90%+ 고부하 시점 요약**: 상단 호스트별 상세 결과 아래의 최종 `[전체 요약]`·요약 표(최신 피크 시점 포함)와 `[90%+ 고부하 발생 시점 요약]` 블록으로 전체 장애와 과부하 시점을 한눈에 마무리 점검할 수 있습니다.
- **로테이션 로그 기본 포함 & `gossh` 일괄 실행**: 현재 `/var/log/messages` + 직전 로테이션 1개(`.gz` 포함) 기본 검사, `gossh -w <호스트파일> -script` 네이티브 지원 및 커스텀 경로(`-gossh-bin` / `GOSSH_BIN`) 지원.
- **고아 브랜치 사전 빌드 포함(폐쇄망 즉시 실행)**: `rhel-health-check` 정적 바이너리가 저장소에 함께 포함되어 있어 폐쇄망에서 Go 설치 없이 바로 실행 가능합니다.

---

## 1. 폐쇄망 실행 및 소스 빌드

### 1.1 폐쇄망(오프라인) 즉시 실행
저장소에 RHEL/Rocky 8+ `linux/amd64` 정적 빌드 바이너리 **`rhel-health-check`**가 포함되어 있습니다.

```bash
chmod +x rhel-health-check health_check.sh
cp hosts.example.txt hosts.txt
# 대화형 오케스트레이션 실행 (권장)
./health_check.sh

# 비대화형 즉시 실행
./health_check.sh -y --hosts hosts.txt
```

### 1.2 소스에서 다시 빌드 (인터넷 또는 Go 1.20+ 환경)
외부 모듈 의존성이 전혀 없는 순수 Go 표준 라이브러리 프로젝트입니다.

```bash
./setup.sh
# 또는 수동 빌드:
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o rhel-health-check .
```

---

## 2. `health_check.sh` 오케스트레이션 설정

`health_check.sh` 상단 변수를 사내 환경에 맞게 비워두거나 채워 사용할 수 있습니다.

- `GOSSH_BIN=""` — `gossh`가 `/usr/local/bin`이나 `PATH`에 없을 때 절대경로 지정
- `USER_ROUTE=""` — `awx_node_info.sh` 방식 사용자 선택(`info_mn.sh`/`info.sh` 디렉터리 또는 user 출력 스크립트) 경로. 채워 넣으면 실행 시 `user`를 선택하고 `${HOSTS_DIR}/${user}.txt`를 자동 선택하여 호스트 파일 입력을 대체하며, 비어 있으면 생략
- `HOSTS_DIR=""` — 사용자별 호스트 파일 디렉터리
- `DEFAULT_HOSTS="hosts.txt"` — `USER_ROUTE` 미사용 시 기본 호스트 파일
- `CONFIG_FILE=""` — JSON 설정 파일 경로
- `REPORT_DIR="LOG"` — 리포트 저장 경로 (저장 파일에는 ANSI 색상 코드를 자동 제거)

---

## 3. 직접 실행 및 주요 플래그

```bash
# 기본 실행 (현재 + 직전 로테이션 1개, 보관 로그 내 모든 재부팅 전후 1000줄, sar 30일)
./rhel-health-check -hosts hosts.txt

# gossh 경로 직접 지정
./rhel-health-check -hosts hosts.txt -gossh-bin /opt/mgmt/bin/gossh

# 보관 로테이션 전체 + 특정일 검사 (재부팅 전후 1000줄 기본 적용)
./rhel-health-check -hosts hosts.txt -all-logs -date 2026-12-10
```

| 플래그 | 기본값 | 설명 |
|---|---|---|
| `-hosts` | `hosts.txt` | 대상 호스트 목록(줄바꿈, `#` 주석) |
| `-config` | (내장 기본값) | 설정 JSON |
| `-gossh-bin` | (자동 탐색) | `gossh` 실행 파일 경로 (`GOSSH_BIN` 환경변수 지원) |
| `-rotated` | `1` | 현재 외 추가 검사할 최근 로테이션 파일 개수 |
| `-all-logs` | `false` | 보관 로테이션 로그(`messages-*`) 전체 검사 |
| `-min-score` | `100` | 내부 가중치 임계값 |
| `-date` | | 특정일 로그 검사 (`YYYY-MM-DD`) |
| `-reboot-depth` | `1000` | 재부팅 전후로 볼 로그 줄 수 |
| `-all-reboots` | `true` | 보관 로그 내 모든 재부팅 확인 (`-all-reboots=false` 시 최근 1회만) |
| `-from` / `-to` | 30일 전 / 오늘 | sar 날짜 범위 |
| `-threshold` | `90` | 사용률 경보 임계값(%) |
| `-concurrency` | `10` | 동시 접속/컨텍스트 수집 수 |
| `-timeout` | `120` | 명령 타임아웃(초) |
| `-color` | `auto` | 터미널 색상 출력 (`auto` \| `always` \| `never`) |
| `-no-sar` | `false` | sar 점검 생략 |
| `-out` | 자동 | 리포트 저장 경로 |

---

## 4. 테스트

```bash
go test -v ./...
```
