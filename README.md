# HPE iLO 관리망 다중 서버 RAID 구성 도구 (`iloraid` / `raid0.sh`)

HPE ProLiant **Gen10 / Gen10 Plus / Gen11** 서버들의 iLO 관리망(Redfish HTTPS)에
단일 정적 **Go 바이너리**로 직접 병렬 접속하여, 수백 대(500대+) 규모의 디스크 RAID 구성을 빠르게 일괄 처리하는 도구입니다.

> **외부 도구 불필요 (폐쇄망 즉시 실행)**
> `ilorest`, `pdsh`, `python` 없이도 커널 버전에 맞는 내장 바이너리(`bin/iloraid_os6` 또는 `bin/iloraid`)로 바로 동작하며, Go 표준 라이브러리만 사용하여 폐쇄망 오프라인 빌드도 가능합니다.

---

## 1. 설치 및 실행 방법 (폐쇄망 / 온라인 공통)

저장소 폴더 전체(`raid0.sh`, `bin/` 포함)를 관리서버로 복사하거나 클론합니다.

```bash
# 온라인 클론 시
git clone -b ilo-raid-standalone --single-branch https://github.com/qazx2675/myrepo.git ilo-raid
cd ilo-raid
```

1. `worklist.txt`에 대상 서버의 iLO 관리망 IP를 줄바꿈 단위로 입력합니다.
   ```bash
   cp worklist.txt.example worklist.txt
   vi worklist.txt
   ```
2. 먼저 `--dry-run`으로 실제 변경 없이 조회 및 적용 계획을 확인합니다.
   ```bash
   bash raid0.sh --dry-run
   ```
3. 문제가 없으면 실제 실행합니다. (`raid0.sh`가 RHEL 6이면 `bin/iloraid_os6`, 그 외 Linux면 `bin/iloraid`를 자동 선택 실행합니다.)
   ```bash
   bash raid0.sh
   ```

---

## 2. 주요 CLI 옵션

| 옵션 | 기본값 | 설명 |
|---|---|---|
| `-w, --worklist FILE` | `./worklist.txt` | 대상 iLO IP 목록 파일 경로 |
| `-f, --fanout N` | `64` | 동시 접속 고루틴 수 (500대 기준 64~128 권장) |
| `--dial-timeout SEC` | `4` | TCP/TLS 연결 타임아웃(초) — 죽은 IP 빠른 스킵 |
| `--timeout SEC` | `15` | 개별 Redfish HTTP 요청 타임아웃(초) |
| `--dry-run` | 꺼짐 | 사전 조회·충돌 검사·생성 예정 Redfish 페이로드만 출력 |
| `--force-delete` | 꺼짐 | 선택한 디스크에 기존 볼륨이 있을 때 삭제 후 재생성 허용 (`DELETE` 입력 확인 필수) |
| `--name PREFIX` | 없음 | 생성할 논리 볼륨 이름 접두사 |
| `--stripe BYTES` | 컨트롤러 기본 | 스트라이프 크기(바이트, 예: `65536`, `262144`) |
| `-h, --help` | - | 도움말 출력 |

---

## 3. 대화형 진행 순서

1. **자격증명 입력**: `iLO ID`, `iLO Password` 입력 (비밀번호는 터미널에 표시되지 않으며 로그에도 저장되지 않습니다).
2. **사전 조회 및 인증 보호**:
   - 첫 응답 장비에서 `401/403` 인증 실패가 발생하면 즉시 중단하여 나머지 수백 대의 iLO 계정 잠금을 방지합니다.
   - Redfish `?$expand=.($levels=1)` 및 HTTP Keep-Alive로 빠르게 인벤토리를 수집하며, 실시간 진행률(`[조회] 342/500 진행 중 ...`)을 표시합니다.
   - 30대 초과 대량 실행 시 터미널에는 구성 그룹별 요약표를 출력하고 전체 IP 상세 내역은 `logs/raid_YYYYMMDD_HHMMSS/discovery_summary.txt`에 저장합니다.
3. **컨트롤러 선택**: `auto`(기본값: `NS204i` 등 부트 컨트롤러 제외, 주 RAID 컨트롤러 자동 선택) 또는 목록 번호 입력.
4. **디스크 범위 지정**:
   - **SAS/SATA 순번**: `sda-sdh`, `sda-sdd,sde-sdh` (Bay 정렬 순 1~N번 SAS/SATA 디스크)
   - **NVMe 순번**: `nvme0n1-nvme7n1` 또는 `nvme0-nvme7` (Bay 정렬 순 0~N-1번 NVMe 디스크)
   - **직접 번호**: `1-8`, `1,3,5,7` (출력된 `#` 번호 기준)
   - **물리 슬롯 위치**: `1I:1:1-1I:1:8`, `Bay1-Bay8`
5. **RAID 레벨 및 모드**:
   - 지원 레벨: `0`, `1`, `5`, `6`, `10`, `50`, `60`
   - `0`(RAID 0) 선택 시 선택 가능:
     - `1) 전체 통합 RAID 0` (선택한 디스크 전체를 1개 볼륨으로 묶음)
     - `2) 디스크별 개별 RAID 0` (1디스크 = 1볼륨, 예: 8개 디스크 -> 8개 볼륨)
6. **기존 볼륨 충돌 보호 및 스킵 장비 강제 시도**:
   - `--force-delete` 없이 기존 볼륨이 할당된 디스크를 선택하면 해당 장비를 보호 차단하고, 제외(`SKIPPED`) 진행 / 볼륨 삭제 후 진행 / 중단 중 선택할 수 있습니다.
   - 제외(`SKIPPED`)로 넘긴 장비가 있더라도 `[4/4]` 결과 확인 뒤 **"스킵된 장비 강제 시도"**를 선택해 삭제 없이 시도하거나 삭제 후 재생성할 수 있으며, 거부 시 `FAILED`로 분류되어 실패 목록에 기록됩니다.
7. **결과 리스트 자동 저장 및 선택적 재부팅**:
   - 실행 종료 후 `logs/raid_YYYYMMDD_HHMMSS/` 폴더에 결과별 IP 리스트가 자동 저장됩니다:
     - `success_ips.txt`: RAID 구성 성공 IP (`APPLIED` + `REBOOT_REQUIRED`)
     - `failed_ips.txt`: 실패/실행불가 전체 IP (조회 실패, 계획 오류, 적용 실패)
     - `timeout_unreachable_ips.txt`: 타임아웃(`TIMEOUT`) 및 연결 불가(`UNREACHABLE`) IP (`bash raid0.sh -w ...` 로 재시도 가능)
     - `failed_detail.txt`: 단계/오류코드(`DISCOVERY/TIMEOUT`, `APPLY/HTTP_400` 등) 및 비절단 상세 사유
     - `skipped_ips.txt`: 충돌로 제외된 IP (스킵이 남은 경우 생성)
     - `apply_results.txt` / `discovery_summary.txt`: 전체 상세 표
   - 터미널에서는 실패/오류 항목을 빨간색으로 강조 표시합니다(`NO_COLOR=1`로 비활성화 가능).
   - Gen10(`SmartStorageConfig`) 등 재부팅이 필요한 장비가 있으면 **먼저 재부팅 대상 서버 목록(IP, 모델, 세대)을 출력**한 뒤 일괄 재부팅 여부(`y/N`)를 묻습니다.

---

## 4. Gen10 / Gen10 Plus / Gen11 세대별 동작 방식

| 세대 | 컨트롤러 / API 방식 | 특징 |
|---|---|---|
| **Gen10 (iLO 5)** | Smart Array (`SmartStorageConfig`) | `/redfish/v1/Systems/1/smartstorageconfig/settings/`에 `PUT` 적용. 기존 OS 볼륨 등 미선택 볼륨은 그대로 보존되며 서버 재부팅 후 반영됩니다. |
| **Gen10 Plus (iLO 5)** | MegaRAID / SmartRAID (`MR*`, `SR*`) | 표준 Redfish `/redfish/v1/Systems/1/Storage/{id}/Volumes` `POST`/`DELETE` 사용. `NS204i` 부트 컨트롤러는 `[BOOT - 제외 권장]`으로 분리됩니다. |
| **Gen11 (iLO 6)** | Redfish Storage (PLDM/RDE) | 표준 Redfish `/redfish/v1/Systems/1/Storage/{id}/Volumes` `POST`/`DELETE` 사용. |

---

## 5. 소스 수정 후 폐쇄망/개발 PC에서 재빌드하기

외부 패키지 의존성이 전혀 없으므로(`go.mod` 표준 라이브러리 전용), 소스 폴더만 있으면 인터넷 연결 없이 빌드됩니다.

- **RHEL 6 (커널 2.6.32)용 `bin/iloraid_os6` 빌드** (Go 1.20.x 필요):
  ```bash
  bash build_os6.sh
  ```
- **일반 Linux (RHEL 7/8/9+)용 `bin/iloraid` 빌드**:
  ```bash
  bash build.sh
  ```
- **단위/통합/500대 스케일 테스트**:
  ```bash
  go test -v ./cmd/iloraid
  ```
