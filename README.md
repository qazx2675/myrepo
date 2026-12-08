# goscp

`gossh`의 인증·호스트 범위 확장·진행률·실패 결과파일 규칙을 그대로 따르는 **고속 병렬 SCP 및 단일 SCP 배포 도구**입니다.
외부 `scp`/`sftp` 바이너리에 의존하지 않고 Go SSH 세션 위에서 메모리 캐시 스트리밍(64MB 이하) 및 원자적 교체를 수행하며, 전송 후 **최종 도착 경로·바이트 크기·SHA-256 해시**를 3중 검증합니다.

> 폴더 및 파일별 구조는 [ARCHITECTURE.md](ARCHITECTURE.md), 설계 계획은 [PLAN.md](PLAN.md), 시각적 사용·동작 안내는 [docs/guide/goscp-guide.html](docs/guide/goscp-guide.html)을 참고하세요.

---

## 1. 빌드 및 설치 방법

### 1.1 폐쇄망(오프라인): 사전 빌드 바이너리 사용
저장소에 OS8 이상(Rocky/RHEL 8+) 정적 빌드 바이너리 **`goscp`**가 포함되어 있습니다. 폐쇄망에서는 별도 빌드 없이 그대로 복사해 실행할 수 있습니다.

```bash
chmod +x goscp
./goscp -w hosts.txt ./app.conf /etc/myapp/app.conf
```

### 1.2 소스 빌드 (인터넷이 되는 환경)
```bash
cd ".claude/공통/goscp"
./setup.sh
```

### 1.3 시스템 경로 배포 (`update.sh`)
`update.sh` 상단의 `TARGET_SERVER`를 채운 뒤 해당 서버에서 실행하면 `/usr/local/bin/goscp`로 안전하게 교체 배포됩니다.

---

## 2. 기본 사용 방법

### 2.1 병렬 SCP 모드 (`-w <호스트파일>`)
```bash
# 단일 파일 병렬 배포 (기존 파일이 있으면 자동으로 .bak 백업 생성)
./goscp -w hosts.txt ./app.conf /etc/myapp/app.conf

# 디렉토리(-r) 재귀 병렬 배포 + 비표준 포트(-P) + 동일 결과 묶음(-b)
./goscp -w hosts.txt -r -P 2222 -b ./pkg_dir /opt/pkg_dir

# 키 인증이 안 되는 서버만 비밀번호(-p)로 폴백 접속
./goscp -w hosts.txt -p '비밀번호' ./script.sh /usr/local/bin/
```

### 2.2 단일 표준 `scp` 호환 모드 (`-w` 미지정)
기존 `scp`와 동일한 문법으로 단일 서버에 빠르게 전송할 수 있습니다.
```bash
./goscp ./app.conf hostname:/root
./goscp -P 2222 -r ./mydir admin@192.168.0.60:/tmp/
./goscp a.sh b.sh hostname:
```

### 2.3 옵션표 및 옵션별 실제 사용 예시 (`-h`)
```bash
# 전체 옵션표 확인
./goscp -h

# 특정 옵션의 상세 설명·사용법·실제 출력 예시 확인
./goscp -h -b
./goscp -h r
./goscp -h scp
```

### 2.4 실시간 `scp` 스타일 로딩바
터미널(TTY)에서 실행하면 단일·병렬 모드 모두 표준에러(`stderr`) 맨 아래 줄에 실시간 로딩바(`150ms` 간격 갱신)를 표시합니다.
- **단일 모드**: `파일명  [=========>          ]  50%  128.0MB/256.0MB  45.2MB/s  00:02 ETA`
- **병렬 모드**: `[=========>          ]  50%  5/10대  100.0MB/200.0MB  45.2MB/s  00:02 ETA`
- `-script` 옵션을 주거나 출력이 파일/파이프로 리다이렉션된 경우에는 로딩바가 자동으로 비활성화됩니다.

---

## 3. 인증 및 재시도 규칙 (`gossh` 동일)
1. **SSH 키 최우선**: `-p`를 주더라도 `~/.ssh/id_ed25519` → `id_ecdsa` → `id_rsa` (또는 `-i <키파일>`)를 먼저 시도하고, 키 인증이 실패한 서버에만 비밀번호(`password` / `keyboard-interactive`)로 폴백합니다.
2. **키 실패 서버 대화형 구제**: `-p` 없이 실행했을 때 패스워드가 필요한 서버가 있으면, 작업 말미에 비밀번호를 비표시로 입력받아 해당 서버들만 즉시 재전송합니다.
3. **네트워크 혼잡 재검증**: 1차 실행에서 Timeout/Refused로 분류된 호스트는 낮은 동시성(최대 50, 타임아웃 최대 8초)으로 한 번 더 재검증합니다.

---

## 4. 안전장치 요약
| 안전장치 | 동작 | 우회/해제 옵션 |
|---|---|---|
| **용량별 동시성 자동 제한** | 총 전송 크기별 상한 적용 (`<1MB: 200`, `1~50MB: 50`, `50~500MB: 10`, `500MB+: 3`) 및 로컬 `/user/` 보호 | `-cf <N>` |
| **임시 파일 후 원자적 교체** | `.goscp.<파일>.tmp`로 수신·해시 검증 후 `mv -f` 교체 (실패/취소 시 자동 삭제) | (항상 활성) |
| **기존 파일 자동 `.bak` 백업** | 원격 대상 파일이 이미 존재하면 `<파일>.bak` 백업 후 교체 | `-no-bak` |
| **3중 도착·무결성 검증** | 교체 후 최종 목적지 경로의 존재·타입·크기·SHA-256 해시 일치 확인 | (항상 활성) |
| **원격 디렉토리 부재 감지** | 상위 디렉토리가 없으면 일반 파일로 오생성하지 않고 차단 후 말미에 `mkdir -p` 재전송 질문 | `-mkdir` |
| **원격 디스크 여유 점검** | `df -Pk` 가용량이 `전송크기 + max(50MB, 10%)` 미만이면 차단 | - |
| **공유 스토리지 다중 쓰기 차단** | 다중 호스트 배포 시 원격 `/user/`, `nfs`, `autofs`, `lustre`, `gpfs`, `cifs` 차단 | `-dnlgjawkrdjqghkrdls` |
| **치명 경로 덮어쓰기 가드** | `/`, `/etc/passwd`, `/etc/shadow`, `/boot/*`, `/dev/*` 등 차단 | `-dnlgjawkrdjqghkrdls` |
| **0바이트 빈 파일 차단** | 빈 파일(0 byte)로 원격 설정을 덮어쓰는 실수 차단 | `-allow-empty` |

---

## 5. 결과 파일 안내 (`-w` 병렬 모드)
특이사항이 발생한 호스트가 있을 때만 `-w` 파일명 뒤에 접미사를 붙여 한 줄에 호스트 하나씩 저장됩니다(바로 `-w`에 넣어 재실행 가능).

| 파일명 | 기록 대상 |
|---|---|
| `<hostfile>_res_off` | DNS 실패, 연결 타임아웃, 네트워크 불가, 최종 인증 실패 호스트 |
| `<hostfile>_res_refsed` | Connection Refused (포트 닫힘) 호스트 |
| `<hostfile>_res_fail` | 접속은 됐으나 복사·검증 실패(디스크 부족, 권한 오류, 디렉토리 미생성 거절 등) 호스트 |
| `<hostfile>_res_cancel` | Ctrl+C 2회로 사용자가 취소한 호스트 |
| `<hostfile>_os_install` / `_nosvrauto` | `-pm` 사용 시 OS 설치 중 / `/user/svrauto` 미접근 호스트 |
