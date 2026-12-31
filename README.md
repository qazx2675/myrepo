# Ollama + Muse Glimmer 1.5 (RHEL 8.10, 물리 6코어 제한)

Dual Intel Xeon E5-2637 v2 (소켓당 물리 4코어 / 총 물리 8코어·16스레드, GPU 없음, DDR3, TDP 총 260W, Tcase 최대 76°C) 환경에서 **성능 저하는 최소화하면서 발열과 팬 소음을 낮추도록** 구성된 설치·튜닝 스크립트 모음입니다.

폐쇄망이지만 **Red Hat 표준 리포지토리 `dnf install`이 가능한 RHEL 8.10(`root`)** 환경을 기준으로 작성되었습니다.

## 포함된 파일
- `setup_ollama_glimmer.sh`: Ollama·Glimmer 1.5 압축 파일 지정 → 자동 해제 → 설치/업그레이드(`0.40.25+` 검증) → SELinux 컨텍스트 복구 → **물리 6코어 고정** 및 저발열 `systemd` 설정 → `RENDERER glimmer-1.5` / `PARSER glimmer` + Meta 권장 샘플링(`temperature=1`, `top_k=64`, `top_p=0.95`) 포함 `Modelfile` 생성 및 `:local-6c-r` 모델 등록.
- `fix_glimmer_thinking.sh`: 이전 방식으로 직접 GGUF 등록한 모델(`:local-6c`)에서 `does not support thinking` 오류가 날 때, 원본은 유지한 채 `RENDERER glimmer-1.5` / `PARSER glimmer` + Meta 권장 샘플링(`temperature=1`, `top_k=64`, `top_p=0.95`)을 새 태그(`:local-6c-r`)로 붙여 `--think=low --verbose` 테스트까지 수행.
- `check_ollama_temp.sh`: 상시 데몬 없이 필요할 때만 `ipmitool sensor` / `sensors`로 온도를 확인하는 점검 스크립트 (주의 `70°C` / 경고 `75°C`).
- `script.sh`: **`bash script.sh` 대화형(`read`) 실행 스크립트** (기준표·과거업무량·**인시던트목록 2개 이상**, 날짜/번호 직접 붙여넣기·`targets.txt` 지원).
- `worklog_ai_tsv.py`: `worklog-autofill` v0.6.3 규칙으로 **기준표·과거 업무량·인시던트 목록(복수 가능)** `.xlsx`를 외부 패키지 없이 파싱해 Ollama(Glimmer 1.5)로 실행하고 결과를 **TSV**로 실시간 저장 (Python 3.6+ 표준 라이브러리만 사용, 대용량 2만+ 셀 최적화 내장).
- `run_worklog_ai.sh`: `script.sh`로 연결되는 호환 래퍼.
- `프롬프트.txt`: `worklog-autofill` 규칙이 반영된 시스템/사용자 프롬프트 템플릿 및 수동 입력 예시.
- `docs_organize`: **텍스트 문서를 Muse Glimmer 1.5(Ollama)로 깔끔한 Markdown(`.md`)으로 정리**하는 단일 실행 스크립트 (`./docs_organize 파일.txt`).
- `laya-go/`: Muse Glimmer 1.5 대신 **Laya (`laya-multilingual`, 322M) FP32 ONNX**로 `id-only` 분류를 수행하는 Go 단일 실행 파일(`laya-runner`), C 브리지, 오프라인 점검 스크립트(`install.sh`), 패치(`worklog_laya_adapter.patch`), 안내(`README.txt`).
- `tests/test_scripts.sh`, `tests/test_worklog_ai_tsv.py`, `tests/test_docs_organize.py`: 설치·온도·xlsx 파싱·대용량 20,020셀·대화형 `script.sh`·AI TSV·Laya 병렬 연동·문서 `.md` 정리 자동 검증 테스트.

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

1. **`Modelfile`**: `RENDERER glimmer-1.5`, `PARSER glimmer`, `PARAMETER num_thread 6`, `PARAMETER num_ctx 8192`, `PARAMETER temperature 1`, `PARAMETER top_k 64`, `PARAMETER top_p 0.95`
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
- `--model-name NAME`: 등록 모델명 (기본: `muse-glimmer-1.5:local-6c-r`)
- `--threads N`: 물리 코어 및 `num_thread` 수 (기본: `6`)
- `--num-ctx N`: 컨텍스트 길이 (기본: `8192`)
- `--work-dir DIR`: 압축 해제용 임시 경로 (기본: `/var/tmp`, 작은 `/tmp` tmpfs 회피)
- `--add-capability-thinking`: `Modelfile`에 `CAPABILITY thinking` 줄도 명시적으로 추가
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

# 등록된 모델의 num_thread / num_ctx / 샘플링 파라미터 확인
ollama show muse-glimmer-1.5:local-6c-r --parameters

# 온도 점검 (1회 / 5초 간격)
./check_ollama_temp.sh
./check_ollama_temp.sh --watch 5

# 기존에 구버전 setup으로 등록한 :local-6c 모델에서 --think=low 가 "does not support thinking" 일 때만 실행
bash fix_glimmer_thinking.sh
```

## 업무량 3단계 파이프라인 (`.xlsx` → `.tsv` 변환 → AI 호출 → 정리/최종 결과)
상세 프롬프트 규칙과 수동 입력 예시는 [프롬프트.txt](프롬프트.txt)에 정리되어 있습니다.
폐쇄망 RHEL 8.10에서 `openpyxl`/`pandas` 설치 없이 Python 3 표준 라이브러리만으로 동작합니다.

`bash script.sh`를 실행하면 최종 결과 TSV(`<output>.tsv`)와 함께 같은 위치의 `<output>_work/` 폴더에 단계별 산출물이 자동 저장됩니다(`--work-dir`로 변경, `--no-work-dir`로 비활성화).
1. **`[1/3]` `.xlsx` → `.tsv` 변환 (`01_converted_tsv/`)**: `targets.txt`(또는 직접 입력) 지정 시 **인시던트 C열 정확 일치 행만 남기고 무관한 행은 모두 폐기**한 뒤 `기준표.tsv`(수식 보존), `인시던트_01_*.tsv`…, `인시던트_병합.tsv` 저장 (`과거업무량`은 기본 제외, CLI `--history` 지정 시에만 `과거업무량.tsv` 추가 생성)
2. **`[2/3]` 하이브리드/AI 프롬프트 호출 (`02_ai_calls/`)**: 기본 `hybrid` 모드는 규칙 점수가 확실한 건(`60점 이상` & 1·2위 격차 `10% 이상`)은 AI를 건너뛰고 즉시 확정하며, 애매한 건만 Ollama를 호출합니다. AI 호출 건은 `system_prompt.txt`, 건별 요청·원본 응답·소요 시간·폴백 여부가 담긴 `ai_log.jsonl`에 기록됩니다(`--dry-run` 시 `prompt_preview.txt`).
3. **`[3/3]` 정리 및 최종 결과 생성**:
   - 최종 결과 TSV(`<output>.tsv`): 셀 개행·탭 정제, 기본 `OO` 보장, 상태 태그 중복 제거, 원본 날짜/요청자/부서/인시던트번호 유지, 수식 행 번호 보정 (중복 `targets` 행도 누락 없이 유지)
   - `03_final_summary/확인필요_목록.tsv`: 검토가 필요한 행만 `원본행` 번호와 함께 별도 추출 (`과거추정시간` 단독 행은 오탐 제외)
   - `03_final_summary/최종요약.txt`: 1/2/3단계 건수, 규칙확정(AI생략)·AI 호출 성공·폴백·오류 집계, 날짜별 처리시간 목표 대비 요약

### 대화형(`read`) 실행 (권장)
```bash
bash script.sh
```
> 실행 모드(`RUN_MODE="hybrid"`), 추론 강도(`THINK_LEVEL="low"`), 프롬프트 모드(`PROMPT_MODE="id-only"`), 후보 수(`TOP_K="6"`), 상세 발췌 길이(`MAX_DETAIL_CHARS="1500"`), 컨텍스트(`NUM_CTX=""` — 비워두면 글 길이에 따라 `2048`/`4096`/`8192` 자동 조정), 기본 모델(`DEFAULT_MODEL="muse-glimmer-1.5:local-6c-r"`), 단계별 폴더 저장 여부(`SAVE_STAGE_FILES="1"`)는 [script.sh](script.sh) 상단 변수에서 직접 수정하거나 CLI 옵션(`--mode`, `--think`, `--adv`, `--prompt-mode`, `--top-k`, `--max-detail-chars`, `--num-ctx`)으로 바꿀 수 있습니다. (Glimmer 1.5 권장 샘플링 `temperature=1`, `top_k=64`, `top_p=0.95`, 건당 타임아웃 `3600초(60분)` 기본 적용)

실행하면 순서대로 자동 감지·질문합니다. (`과거업무량.xlsx` 제외, `업무량_설정.json`은 `--settings` 옵션으로만 지정, 결과 TSV는 `worklog_result_YYYYMMDD_HHMMSS.tsv`로 자동 저장)
1. **기준표**: 현재/스크립트 폴더에 `sabu1.txt`(탭 구분 텍스트, 우선) 또는 `sabu1.xlsx`가 있으면 **자동 선택** 후 `.worklog_ref_cache.json`에 저장합니다. 이후에는 원본 파일이 없어도 저장된 캐시를 자동 재사용하며, 파일이 수정되거나 `--refresh-ref` 지정 시 자동 갱신합니다. (둘 다 없으면 파일명/경로 입력)
2. **인시던트목록**: 현재/스크립트 폴더에 `ICDT_*.xlsx` 파일이 있으면 **전부 자동 선택** (없으면 파일명/경로 입력)
3. **처리 대상**: `[Enter / 1]` `targets.txt` 기본 선택 / `[2]` 직접 붙여넣기 / `[3]` 전체 처리
4. **실행 모드**: `[1]` 하이브리드 기본 / `[2]` 전체 AI / `[3]` `rule-only` / `[4]` `dry-run`
5. **추론 강도**: `[1 / Enter]` `low` 기본 / `[2]` `medium` / `[3]` `high` / `[4]` `adv-medium` (어드바이저) / `[5]` `adv-high` (어드바이저)

### 대량 인시던트 파일(2만+ 셀 / 긴 상세 내용) 최적화
- 인시던트 `.xlsx`는 XML 파싱 단계에서 **`C`(번호)·`H`(이름/부서)·`K`(상세 내용) 3개 열만 읽고** 나머지 열은 즉시 버리며, 1단계 개별 TSV 변환도 **1회 파싱 중 스트리밍 저장**합니다.
- 프롬프트 모드 3종:
  - **`id-only` (기본)**: AI는 `{"candidate_id":정수|-1,"confidence":"sure"|"unsure"}`만 출력하고, 작업내용 문장은 파이썬(`fill_template_from_detail`)이 양식에 맞춰 즉시 치환합니다. (`[인프라]`·`요청자/부서`·빈 섹션·`work`·`infra`·`reason` 생략 및 무시 — 기본 `hybrid`+`id-only`에서는 B열 `인프라구분`이 항상 `OO`로 채워집니다. `업무량_설정.json`의 AI 인프라 자동 판별이 필요하면 `--mode ai --prompt-mode compact` 또는 `full`을 사용하세요.)
  - **`compact`**: 초단축 시스템 프롬프트로 AI가 `work`와 `infra`까지 작성합니다. (`reason`·빈 섹션·`요청자/부서` 생략)
  - **`full`**: 기존 상세 규칙 프롬프트 + `work` + `infra` + `reason` 출력.
- 상세 내용이 매우 길어도 **규칙 채점·슬롯 추출은 전체 원문 기준**으로 하고, AI 프롬프트에는 앞부분 + 후보 키워드 매칭 줄 + 뒷부분만 발췌(`--max-detail-chars`, 기본 `1500자`)해 전달합니다.
- 완료된 행과 AI 호출 로그는 **1건씩 즉시 TSV/`ai_log.jsonl`에 기록·flush**되며 진행률·소요 시간이 표시되므로, 도중에 `Ctrl+C`로 중단해도 완료된 결과·`확인필요_목록.tsv`·`최종요약.txt`가 안전하게 남습니다.

### CLI 인자 직접 실행 예시
```bash
# 인시던트 2개 이상 지정 + 기본 hybrid / id-only 실행
bash script.sh \
  --ref /data/기준표.xlsx \
  --incident /data/인시던트_1.xlsx /data/인시던트_2.xlsx \
  --targets /data/targets.txt \
  --output /data/result.tsv

# 규칙만 빠르게 확인 (AI 미호출)
bash script.sh --mode rule-only \
  --ref /data/기준표.xlsx \
  --incident /data/인시던트_1.xlsx /data/인시던트_2.xlsx \
  --targets /data/targets.txt \
  --output /data/result.tsv

# 어드바이저 모드: 1차 전체 low 실행 -> 애매한 건만 설정 깊이(기본 medium, --think high 지정 시 high)로 재판단 (hybrid·ai 모두 지원)
bash script.sh --adv \
  --ref /data/기준표.xlsx \
  --incident /data/인시던트_1.xlsx /data/인시던트_2.xlsx \
  --targets /data/targets.txt \
  --output /data/result.tsv

# 전체 AI + compact(AI가 work까지 작성) + 추론 강도 변경 예시
bash script.sh --mode ai --prompt-mode compact --think medium \
  --ref /data/기준표.xlsx \
  --incident /data/인시던트_1.xlsx \
  --targets /data/targets.txt
```
- 결과는 UTF-8 BOM 탭 구분(TSV) 파일로 저장되며, 1~9열(A~I)은 `과거업무량.xlsx` 열 순서와 동일하고 10열 `상태`(빈 칸)·11열 `참고`(추정/AI판단/규칙확정/어드바이저 등)가 붙습니다(10~11열 제외 시 `--no-status-col`). `targets.txt`에 날짜만 적힌 줄은 해당 행 전체를 비워 원본 줄 번호를 유지합니다.
- 아직 `muse-glimmer-1.5:local-6c-r` 태그를 만들지 않았다면 먼저 `bash fix_glimmer_thinking.sh`를 실행하세요. (`does not support thinking` 응답 시 스크립트가 경고를 출력하고 해당 요청은 `think` 없이 1회 자동 재시도합니다.)
- DRM(보안)이 걸린 `.xlsx`는 리눅스에서 열 수 없으므로 해제 후 반입하세요.

## 텍스트 문서 Markdown 정리 (`./docs_organize`)
텍스트 파일(`.txt`, `.log`, `.md` 등, UTF-8/CP949 자동 감지)을 Muse Glimmer 1.5(Ollama)로 구조화된 `.md`로 정리합니다.
```bash
# 기본 실행 -> 같은 폴더에 <파일명>.md 생성 (원본이 .md면 <파일명>_organized.md)
./docs_organize memo.txt

# 출력 경로·추론 강도·추가 지시 지정
./docs_organize memo.txt -o manual.md --think medium --prompt "운영 매뉴얼 형식으로 정리"

# 호출 없이 분할·컨텍스트·프롬프트 미리보기
./docs_organize memo.txt --dry-run
```
- 기본 모델 `muse-glimmer-1.5:local-6c-r`, `think=low`, `num_thread=6`, `num_ctx` 자동(`4096`~`32768`), 타임아웃 `10800초(3시간)`, 긴 문서(`12,000자` 초과) 자동 분할 처리, `Ctrl+C` 중단 시 `.partial.md` 임시 저장.

## Laya (`laya-multilingual`, 322M) FP32 ONNX (Go, 선택 사항)
`laya-go/`에는 Go 단일 실행 파일(`laya-runner`), `lib/libonnxruntime.so.1.32.0`, 소스 코드, 패치(`worklog_laya_adapter.patch`)가 포함되어 있습니다. (대용량 `dist/` 분할 모델 압축 파일은 브랜치 용량 관리를 위해 제거되었습니다. 모델이 준비된 경우 `laya-go/models/multilingual/`에 배치 후 `bash install.sh && ./laya-runner`로 실행할 수 있습니다.)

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
