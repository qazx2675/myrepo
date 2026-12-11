# rhel-log-health-check

RHEL/Rocky 다중 호스트 **크리티컬 장애(가중치 판정) + OS 설치일 + 재부팅 + sar 사용량** 점검 도구 (Go + Bash 오케스트레이션, 읽기 전용).

- **크리티컬 장애 전용 탐지(가중치 엔진, 100점 이상 확정)**: `debug:`, 단일 비트 ECC 자동 보정(`Corrected error`), 부팅 초기화(`EDAC MC: Ver`), 온도 정상 복구, `EXT4-fs warning`, 사용자 앱 GPU Xid(`13, 31, 32, 43, 45`), 비치명 커널 `WARNING: CPU:` 추적, 단발성 일시 I/O 등 경고·오탐을 자동 배제합니다.
- **6대 장애 도메인**:
  1. `critical_os`: Kernel panic, `BUG:`, `Oops:`, GPF, Hard/Soft Lockup, Hung Task(`blocked for more than N seconds` 반복), RCU Stall, NMI/Double Fault/Stack Overflow, OOM Killer, `Call Trace:` + `RIP:/Code:` 결합
  2. `hardware`: MCE 치명, EDAC Uncorrected ECC(UE), GHES/BERT 치명, PCIe AER Fatal/Uncorrected, 임계 과열, IPMI/BMC 전원·팬·전압 치명 오류 (`dmesg` 교차확인 +30점)
  3. `storage_fs`: Read-only 리마운트, XFS 강제 셧다운/손상, EXT4/JBD2 오류, NVMe 타임아웃/컨트롤러 다운, RAID/HBA(`megaraid_sas`, `mpt2/3sas`, `smartpqi`, `hpsa`, `aacraid`) 장애, SW RAID(`md/raid`) 디스크 실패, Multipath `all paths down`·경로 반복 실패, LVM Thin-Pool 고갈, `blk_update_request`/SATA/SCSI/NFS 행 반복
  4. `hpc_gpu_ib`: NVIDIA 치명 Xid(`48, 56~64, 74, 79, 92, 94, 95, 119, 120`), `fallen off the bus`, `nvidia-fabricmanager`/`nvswitch` fatal, Mellanox InfiniBand(`mlx4/5_core`) 치명 오류
  5. `network`: Bonding 전체 인터페이스 단절(`now running without any active interface`), `NETDEV WATCHDOG` TX 큐 타임아웃
  6. `system_daemon`: Emergency mode/부팅 실패, `systemd[1]` 코어덤프, `sssd` watchdog 종료, `Authentication token manipulation error`, 핵심 데몬 `segfault` 반복
- **OS 설치일자 추출**: `/var/log/anaconda/anaconda.log` → `/var/log/anaconda.log` → `/root/anaconda.log` → `/root/anaconda-ks.cfg` → `/root/install.log` → `rpm -q basesystem` 순으로 탐색해 `YYYY-MM-DD (출처)` 형식으로 출력
- **로테이션 로그 기본 포함**: 현재 `/var/log/messages` + 직전 로테이션 1개(`messages-*`, `.gz` 포함)를 기본 검사 (`-rotated N`, `-all-logs` 조정 가능)
- **재부팅 클러스터링 & 사전 장애 보너스**: 한 번의 부팅에 찍히는 여러 마커를 1회 재부팅으로 묶고, 재부팅 직전 크리티컬 징후에 `+40` 가중치 부여
- **`gossh` 일괄 실행 + 커스텀 경로 지원**: `gossh -w <호스트파일> -script` 규격을 네이티브 지원하며 `-gossh-bin` / `GOSSH_BIN` / `health_check.sh` 상단 변수로 경로 지정 가능
- **고아 브랜치 사전 빌드 포함(폐쇄망 즉시 실행)**: `rhel-health-check` 정적 바이너리가 저장소에 함께 포함되어 있어 폐쇄망에서 Go 설치 없이 바로 실행 가능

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
- `USER_ROUTE=""` — AWX 스타일 사용자 선택(`info_mn.sh` / `info.sh`) 경로. 채워 넣으면 실행 시 사용자를 고르고 `${HOSTS_DIR}/${user}.txt`를 자동 선택하며, 비어 있으면 생략
- `HOSTS_DIR=""` — 사용자별 호스트 파일 디렉터리
- `DEFAULT_HOSTS="hosts.txt"` — `USER_ROUTE` 미사용 시 기본 호스트 파일
- `CONFIG_FILE=""` — JSON 설정 파일 경로
- `REPORT_DIR="LOG"` — 리포트 저장 경로 (저장 파일에는 ANSI 색상 코드를 자동 제거)

---

## 3. 직접 실행 및 주요 플래그

```bash
# 기본 실행 (현재 + 직전 로테이션 1개, 최근 재부팅 1회, sar 30일)
./rhel-health-check -hosts hosts.txt

# gossh 경로 직접 지정
./rhel-health-check -hosts hosts.txt -gossh-bin /opt/mgmt/bin/gossh

# 보관 로테이션 전체 + 모든 재부팅 + 특정일 검사
./rhel-health-check -hosts hosts.txt -all-logs -all-reboots -date 2026-12-10

# ssh / 로컬 테스트용 per_host 러너 설정 사용
./rhel-health-check -hosts hosts.txt -config config.json
```

| 플래그 | 기본값 | 설명 |
|---|---|---|
| `-hosts` | `hosts.txt` | 대상 호스트 목록(줄바꿈, `#` 주석) |
| `-config` | (내장 기본값) | 설정 JSON |
| `-gossh-bin` | (자동 탐색) | `gossh` 실행 파일 경로 (`GOSSH_BIN` 환경변수 지원) |
| `-rotated` | `1` | 현재 외 추가 검사할 최근 로테이션 파일 개수 |
| `-all-logs` | `false` | 보관 로테이션 로그(`messages-*`) 전체 검사 |
| `-min-score` | `100` | 크리티컬 판정 최소 가중치 점수 |
| `-date` | | 특정일 로그 검사 (`YYYY-MM-DD`) |
| `-reboot-depth` | `300` | 재부팅 전후로 볼 로그 줄 수 |
| `-all-reboots` | `false` | 보관 로그 내 모든 재부팅 확인 |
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
