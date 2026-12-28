# Ollama + Muse Glimmer 1.5 (RHEL 8.10, 6코어 제한) 설치·튜닝 스크립트 설계

## 의도 및 배경
- **대상 환경**: RHEL 8.10, `root` 권한, Dual Intel Xeon E5-2637 v2 (소켓당 물리 4코어 / 총 물리 8코어·논리 16스레드, DDR3, GPU 없음, TDP 각 130W / 총 260W, Tcase 최대 76°C).
- **목적**: 사용자가 직접 내려받은 **Ollama** 및 **Muse Glimmer 1.5 (4-bit GGUF, Hugging Face 등)** 압축 파일을 지정하면, 해제 → 설치/업그레이드 → `systemd`/SELinux 설정 → **물리 6코어 고정** 및 저발열·저부하 튜닝 → 모델 등록까지 한 번에 수행하고, 필요 시 온도만 점검할 수 있는 스크립트를 제공한다.

## 목표 / 비목표 / 방지 대상
- **목표 (Goals)**
  - `--ollama-file`, `--model-file` 인자 또는 대화형 프롬프트로 압축 파일 경로를 지정받아 처리 (기존 설치된 Ollama를 유지하고 모델/튜닝만 재적용하는 것도 가능).
  - 압축 형식 자동 판별: `.tar.zst`, `.tar.gz`/`.tgz`, `.tar.xz`, `.zip`, `.7z`, 그리고 압축되지 않은 `.gguf` 원본 파일 지원.
  - 기존 Ollama 버전 감지 및 `0.40.25` 이상 요구사항 검증(미만이면 업그레이드 안내/수행, 업그레이드 시 공식 가이드대로 기존 `/usr/lib/ollama` 정리 후 설치).
  - **물리 6코어 전용 제한**:
    1. `Modelfile`에 `PARAMETER num_thread 6` 적용(최신 Ollama가 무시하는 `OLLAMA_NUM_THREAD` 환경변수에 의존하지 않음).
    2. `systemd` `CPUAffinity=`에 `lscpu -p=CPU,CORE,SOCKET` 기반으로 중복 물리 코어·HT 형제 스레드를 제외한 **물리 6코어**를 자동 선택해 고정(소켓 간 균형 분산).
  - 저발열·저메모리·저부하 `systemd` `override.conf` 적용 (`OLLAMA_NUM_PARALLEL=1`, `OLLAMA_MAX_LOADED_MODELS=1`, `OLLAMA_KV_CACHE_TYPE=q8_0`, `OLLAMA_KEEP_ALIVE=5m`, `OLLAMA_CONTEXT_LENGTH=8192`, `OLLAMA_NO_CLOUD=1`, `Nice=10`).
  - RHEL 8.10 대응: `zstd -dc | tar -xf - -C /usr`, SELinux `restorecon`, 추출 전 `df` 여유 공간 점검, `/var/tmp` 기반 작업 디렉터리(작은 `/tmp` tmpfs 회피), `ollama create` 성공 후 추출 임시폴더 자동 정리(원본 압축 파일은 절대 변경/삭제하지 않음).
  - 폐쇄망(표준 `dnf` 리포지토리 사용 가능) 대응: 누락된 표준 패키지(`zstd`, `tar`, `gzip`, `xz`, `unzip`, `lm_sensors`, `ipmitool`, `policycoreutils`)는 확인 후 `dnf install -y`로 설치 가능하게 하고(EPEL 의존 `p7zip`은 자동 설치 시도 대신 안내), `--skip-dnf`로 건너뛸 수 있게 함.
  - `--dry-run`, `--skip-dnf`, `--yes`, `--keep-extracted`, `--cpu-quota`, `--no-affinity` 등 안전한 제어 플래그 제공.
  - 상시 부하가 없는 선택 실행형 온도 점검 스크립트 `check_ollama_temp.sh`(`ipmitool sensor` / `sensors`, 70°C 주의 / 75°C 경고) 제공.
- **비목표 (Non-goals)**
  - GPU/CUDA/ROCm 드라이버 설치.
  - 75°C 초과 시 추론을 강제 종료하는 상시 백그라운드 데몬.
  - 인터넷에서 Ollama/모델 자동 다운로드.
  - Ansible 등 다중 서버 오케스트레이션.
- **방지 대상 (Anti-goals)**
  - 효과 없는 `OLLAMA_NUM_THREAD`만 설정해 16스레드가 모두 도는 상황.
  - 16~20GB급 모델을 용량이 작은 `/tmp`에 풀어 실패하는 상황.
  - 사용자 동의 없이 `0.0.0.0` 바인딩이나 방화벽 개방.
  - 기본값으로 `CPUQuota`를 걸어 추론 지연이 들쭉날쭉해지는 상황.
  - 사용자 원본 압축 파일 삭제/변조.

## 제약 조건
- RHEL 8.10 (`bash`, `systemd`, `lscpu`, `tar`, `df`, SELinux Enforcing 가정).
- `root` 권한으로 실행.
- 폐쇄망 환경이나 Red Hat 표준 리포지토리 `dnf install`이 가능하다. 따라서 누락된 표준 패키지(`zstd`, `unzip`, `xz`, `lm_sensors`, `ipmitool`, `policycoreutils`)만 확인 후(또는 `--yes` 시 자동) `dnf install -y`로 설치하고, `--skip-dnf` 지정 시에는 설치 없이 필요한 패키지명만 안내한다. (`p7zip`은 EPEL 의존이므로 자동 설치하지 않는다.)

## 검토한 접근 방식
1. **단일 Bash 스크립트 + 선택 실행형 온도 점검 스크립트 (채택)**
   - 장점: 추가 의존성·상시 부하 없음, 오프라인·재실행에 강함, 6코어 제한을 `num_thread 6` + `CPUAffinity`로 매끄럽게 적용.
   - 단점: 상시 온도 감시·강제 중단 기능은 없음(BMC 팬/CPU 자체 스로틀에 위임).
2. **접근 1 + `CPUQuota` 기본 강제**
   - 장점: CPU 점유율 상한을 CFS 수준에서 강제.
   - 단점: 스로틀링으로 토큰 생성 속도가 출렁일 수 있어 성능 유지 목표에 불리. (→ 기본 꺼짐, `--cpu-quota` 선택 옵션으로만 제공)
3. **Ansible 플레이북**
   - 장점: 다중 서버 배포에 유리.
   - 단점: 단일 서버용으로는 과함.

## 확정된 구성 및 파일
- `/home/antigravity/setup_ollama_glimmer.sh`: 메인 설치·압축해제·`systemd`/SELinux 설정·6코어 고정·`Modelfile` 생성/등록 스크립트.
- `/home/antigravity/check_ollama_temp.sh`: `ipmitool sensor` 및 `sensors` 기반 온도 점검 스크립트(1회성 출력 및 `--watch [초]` 옵션).
- `/home/antigravity/README.md`: RHEL 8.10 실행 예시, 주요 옵션, 6코어 동작 확인 방법(`ollama ps`, `taskset`, `systemctl show`).

## 작성자 임의 결정(변경 가능)
- **소켓 균형 6코어 배치**: Dual E5-2637 v2(소켓당 4물리코어)에서 **소켓 0에서 3코어 + 소켓 1에서 3코어**로 라운드 로빈 선택 → 두 CPU 히트싱크 발열을 고르게 분산하고 양쪽 DDR3 메모리 채널을 모두 활용.
- **기본 컨텍스트 길이**: `OLLAMA_CONTEXT_LENGTH=8192`, `PARAMETER num_ctx 8192` (`--num-ctx`로 변경 가능).
- **기본 바인드 주소**: `127.0.0.1:11434` (`--host`로 변경 가능).
- **기본 모델명**: `muse-glimmer-1.5:local-6c` (`--model-name`으로 변경 가능).
- **압축 해제 작업 경로**: `/var/tmp` 하위 임시 폴더 (`--work-dir`로 변경 가능, 등록 후 자동 삭제).
- **추가 `.gguf` 처리**: 압축 파일 내 `.gguf`가 여러 개(예: 본체 + `mmproj` 비전 프로젝터 / `dflash` 드래프터)면 파일명·크기를 보고 본체 모델을 우선 선택하되, 모호하면 대화형 선택 또는 안내 후 보조 파일 존재를 출력(오류 방지).
- **서비스 우선순위**: `Nice=10` 적용(유휴 서버에서 추론 속도는 거의 유지하면서 OS/SSH/타 서비스 응답성 보호).

## 구현자에게 남겨진 세부 사항
- `lscpu -p=CPU,CORE,SOCKET` 출력 파싱 시 소켓별 중복 제거 및 단일 소켓/코어 수 부족 환경 폴백 처리.
- 버전 비교(`0.40.25` 이상)를 `sort -V` 또는 숫자 분해 함수로 정확히 수행.
- `Modelfile` 생성 시 기존 `FROM` 경로 공백/특수문자 처리, `ollama serve` 기동 대기 루프(`/api/tags` 또는 `ollama list` 헬스체크), `systemd` 서비스 실패 시 `journalctl -u ollama -n 30` 안내.
- 스크립트 구문 검증(`bash -n`, 가능 시 `shellcheck`) 및 `--dry-run` / 단위 동작 검증.
