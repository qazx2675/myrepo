# Ollama + Muse Glimmer 1.5 (RHEL 8.10, 물리 6코어 제한)

Dual Intel Xeon E5-2637 v2 (소켓당 물리 4코어 / 총 물리 8코어·16스레드, GPU 없음, DDR3, TDP 총 260W, Tcase 최대 76°C) 환경에서 **성능 저하는 최소화하면서 발열과 팬 소음을 낮추도록** 구성된 설치·튜닝 스크립트 모음입니다.

폐쇄망이지만 **Red Hat 표준 리포지토리 `dnf install`이 가능한 RHEL 8.10(`root`)** 환경을 기준으로 작성되었습니다.

## 포함된 파일
- `setup_ollama_glimmer.sh`: Ollama·Glimmer 1.5 압축 파일 지정 → 자동 해제 → 설치/업그레이드(`0.40.25+` 검증) → SELinux 컨텍스트 복구 → **물리 6코어 고정** 및 저발열 `systemd` 설정 → `Modelfile` 생성 및 모델 등록.
- `check_ollama_temp.sh`: 상시 데몬 없이 필요할 때만 `ipmitool sensor` / `sensors`로 온도를 확인하는 점검 스크립트 (주의 `70°C` / 경고 `75°C`).
- `tests/test_scripts.sh`: 핵심 파싱·설정 생성·`dry-run` 자동 검증 테스트.

## 빠른 시작 (RHEL 8.10, `root`)

### 1. 미리보기 (`--dry-run`, 실제 변경 없음)
```bash
./setup_ollama_glimmer.sh --dry-run \
  --ollama-file /data/ollama-linux-amd64.tar.zst \
  --model-file  /data/Muse-Glimmer-1.5-30B-Q4_K_M.tar.gz
```

### 2. 전체 설치 및 모델 등록 (인자 지정)
```bash
./setup_ollama_glimmer.sh \
  --ollama-file /data/ollama-linux-amd64.tar.zst \
  --model-file  /data/Muse-Glimmer-1.5-30B-Q4_K_M.tar.gz
```
> 인자를 생략하고 `./setup_ollama_glimmer.sh`만 실행하면 대화형으로 파일 경로를 입력받습니다.

### 3. 이미 Ollama가 설치되어 있을 때 (튜닝 + 모델 등록만)
```bash
./setup_ollama_glimmer.sh --skip-ollama \
  --model-file /data/Muse-Glimmer-1.5-30B-Q4_K_M.gguf
```

## 적용되는 6코어 / 저발열 핵심 설정
최신 Ollama 서버는 과거 가이드에 자주 나오는 `OLLAMA_NUM_THREAD` 환경변수를 실제로 읽지 않습니다. 따라서 아래 두 가지로 **물리 6코어**를 확실하게 제한합니다.

1. **`Modelfile`**: `PARAMETER num_thread 6`, `PARAMETER num_ctx 8192`
2. **`systemd` `CPUAffinity=`**: `lscpu -p=CPU,CORE,SOCKET`에서 HT 형제 스레드를 제외하고 **소켓 0에서 3코어 + 소켓 1에서 3코어**로 균형 배치(두 히트싱크 발열 분산 + 양쪽 DDR3 채널 활용)

함께 적용되는 `systemd` `override.conf` (`/etc/systemd/system/ollama.service.d/override.conf`):
- `OLLAMA_HOST=127.0.0.1:11434` (`--host`로 변경 가능)
- `OLLAMA_NUM_PARALLEL=1` (동시 요청으로 인한 발열·메모리 급증 방지)
- `OLLAMA_MAX_LOADED_MODELS=1` (유휴 모델 중복 적재 방지)
- `OLLAMA_KV_CACHE_TYPE=q8_0` (KV 캐시 메모리 절감, 품질 저하 미미)
- `OLLAMA_KEEP_ALIVE=5m` (미사용 시 메모리 해제)
- `OLLAMA_CONTEXT_LENGTH=8192` (`--num-ctx`로 변경 가능)
- `OLLAMA_NO_CLOUD=1` (폐쇄망 환경 클라우드 기능 비활성화)
- `Nice=10` (OS/SSH/타 서비스 응답성 보호)
- `CPUQuota=`는 기본 꺼짐 (추론 속도 출렁임 방지, 필요 시 `--cpu-quota 600%`로 선택 가능)

## 주요 옵션
- `--model-name NAME`: 등록 모델명 (기본: `muse-glimmer-1.5:local-6c`)
- `--threads N`: 물리 코어 및 `num_thread` 수 (기본: `6`)
- `--num-ctx N`: 컨텍스트 길이 (기본: `8192`)
- `--work-dir DIR`: 압축 해제용 임시 경로 (기본: `/var/tmp`, 작은 `/tmp` tmpfs 회피)
- `--keep-extracted`: 모델 등록 후에도 임시 해제 폴더 유지
- `--skip-dnf`: `dnf install` 자동 제안 건너뛰기
- `--yes`: 확인 프롬프트 자동 승인
- `--no-affinity`: `CPUAffinity` 고정 해제 (`num_thread`만 사용)
- `--cpu-quota PCT`: 선택 사항 `systemd` CPU 상한 (예: `600%`)
- `--force-ollama`: 기존 버전이 `0.40.25+`여도 재설치

> **압축 형식 안내**: `.tar.zst`, `.tar.gz`/`.tgz`, `.tar.xz`, `.tar`, `.zip`, `.gz`, 원본 `.gguf`를 지원합니다. `.7z`는 RHEL 8 표준 리포지토리에 `p7zip`이 없을 수 있으므로(EPEL), 가능하면 `.tar.gz`/`.tar.zst`/`.zip` 또는 원본 `.gguf`로 반입하는 것을 권장합니다.

## 적용 결과 확인
```bash
# systemd 6코어 고정·우선순위·환경변수 확인
systemctl show ollama -p CPUAffinity -p Nice -p Environment

# 실행 중인 ollama 프로세스의 실제 CPU 마스크 확인
taskset -cp "$(pgrep -x ollama | head -n1)"

# 등록된 모델의 num_thread / num_ctx 확인
ollama show muse-glimmer-1.5:local-6c --parameters

# 온도 점검 (1회 / 5초 간격)
./check_ollama_temp.sh
./check_ollama_temp.sh --watch 5
```

## 업무량 3개 `.xlsx` → Glimmer 1.5 → TSV 생성 (`worklog-autofill` 규칙)
상세 프롬프트 규칙과 수동 입력 예시는 [프롬프트.txt](프롬프트.txt)에 정리되어 있습니다.
폐쇄망 RHEL 8.10에서 `openpyxl`/`pandas` 설치 없이 Python 3 표준 라이브러리만으로 동작합니다.

```bash
# 1. 프롬프트 미리보기 (Ollama 호출 없음)
./run_worklog_ai.sh --dry-run \
  --ref /data/기준표.xlsx \
  --history /data/과거업무량.xlsx \
  --incident /data/인시던트목록.xlsx \
  --targets /data/targets.txt

# 2. 규칙 기반 즉시 실행 (AI 미사용 확인용)
./run_worklog_ai.sh --mode rule-only \
  --ref /data/기준표.xlsx \
  --history /data/과거업무량.xlsx \
  --incident /data/인시던트목록.xlsx \
  --targets /data/targets.txt \
  --output /data/result.tsv

# 3. Glimmer 1.5 AI 실행 (물리 6코어, num_ctx 8192, TSV 출력)
./run_worklog_ai.sh \
  --ref /data/기준표.xlsx \
  --history /data/과거업무량.xlsx \
  --incident /data/인시던트목록.xlsx \
  --targets /data/targets.txt \
  --settings /data/업무량_설정.json \
  --output /data/result.tsv
```
- 결과는 UTF-8 BOM 탭 구분(TSV) 파일로 저장되며, 1~9열(A~I)은 `과거업무량.xlsx` 열 순서와 동일합니다(10열 `상태(참고)` 제외 시 `--no-status-col`).
- `--targets`를 생략하면 `인시던트목록.xlsx`의 모든 건을 처리합니다.
- DRM(보안)이 걸린 `.xlsx`는 리눅스에서 열 수 없으므로 해제 후 반입하세요.

## 제거(롤백)
```bash
sudo systemctl stop ollama
sudo systemctl disable ollama
sudo rm -f /etc/systemd/system/ollama.service
sudo rm -rf /etc/systemd/system/ollama.service.d
sudo systemctl daemon-reload
sudo rm -rf /usr/bin/ollama /usr/lib/ollama
# 모델까지 삭제하려면 아래도 실행
sudo rm -rf /usr/share/ollama && sudo userdel ollama
```
