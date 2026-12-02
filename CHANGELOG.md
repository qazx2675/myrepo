# CHANGELOG

## [Unreleased]

### Changed
- **VM 동적 자동 탐색 (`ev01`~수량 무관)**:
  - 고정 `vmPerEsxi = 3` (`ev01~ev03`) 제한을 제거하고 `<esxi>ev01` 부터 배치 단위 병렬 DNS 조회로
    **연속 3회 미등록** 시 해당 ESXi 의 최대 VM 으로 판단하도록 변경 (`ev20` 이상도 자동 인식,
    와일드카드 DNS 무한 루프 방지 상한 200대).
  - 일시적 DNS 지연(타임아웃) 시 1회 재시도 후 미등록 판정.
  - 탐색 중 5초 간격 `[진행] VM 탐색: X/N ESXi 완료 (VM M대 발견, Ts)` 및 완료 요약 로그 출력
    (미등록 VM 개별 로그 제거). VM 수집 단계(`VM 설정값(appl)`, `VM 인프라망`, `VM 재조사`)도 스테이지명 구분 출력.
  - 일반서버와 동일하게 미응답(`!Reached`) VM 은 `CollectInfra` 대상에서 제외하고, VM 타임아웃
    재조사에도 `[gossh].retry_timeout` 을 적용.
- **비정상 지연 방지 상한 및 기본값 조정**:
  - `survey` (`config.go`): `defaultGosshConc` 4000 → 400. `concurrency` 상한 500,
    `timeout` 상한 20초, `retry_timeout` 상한 30초 적용(초과 설정 시 경고 후 상한값 사용).
  - `conf/conf.toml`: 기본 `concurrency = 400`, `retry_timeout = 20`, `[server_a].bin = "survey"` 로 갱신.
  - `run_survey.sh`: 실행 직전 `ulimit -n 8192` 시도, `conf_get` 의 CRLF(`\r`) 제거,
    `$HOME/.ssh` 미존재 시 `/etc/passwd` 홈 자동 보정.
  - `survey` (`collect.go`): `gossh` 무수정으로 동작하도록 `$HOME/.ssh` 키가 없을 때
    `/etc/passwd` 홈(또는 `/`)으로 자식 `HOME` 보정 및 `CollectInfra`/`fallback` 에도 `-c` 상한 적용.
- **OS6(RHEL6) 지원 제거**: `dist/survey-rhel6` 삭제 및 `update.sh` 보존 목록에서 제거.

### Fixed
- **원격 명령 hang 시 survey 전체가 무한 대기하던 문제**: `runGossh` 에 배치 상한 시간
  (`exec.CommandContext`, 기본 `max(120, min(600, timeout*3 + N/2))`초)을 적용해 초과 시
  중단하고 미응답 호스트를 `타임아웃` 으로 처리한다.
- **실패 호스트 중복 조사**: `CollectInfra` 가 1차 `Collect` 에서 미응답(`!Reached`)이었던
  호스트까지 다시 조사하던 문제를 수정해 응답 호스트(`Reached`)만 인프라망 조사에 넘긴다.
- **`detectError` 누락 패턴 보강**: `gossh` 의 `SSH 접속 실패`, `too many open files`,
  `DNS 조회 실패`, `connection reset`, `network is unreachable` 출력을 미응답/에러로
  정확히 분류해 불필요한 `DetectESXi` 진입을 차단한다.
- **`SurveyVMs` 직렬 DNS 병목**: ESXi VM 후보 DNS 조회를 32개 워커 병렬 + 3초 타임아웃으로 변경.

### Added
- **실시간 진행률 및 중간 결과 파일(`result_progress.tsv`)**:
  - `runGossh` (`collect.go`) 가 `gossh` stdout/stderr 를 스트리밍으로 읽으며 5초마다
    `[진행] <단계>: N/M대 응답 (P%, Ts)` 및 완료 시 `[완료]` 요약을 stderr 에 출력한다.
  - 1차 설정값 조사 중(5초 간격)과 각 단계(설정값/ESXi/인프라망/재조사) 직후마다
    원자적 쓰기(`WriteTSVAtomic`)로 `result_progress.tsv` 를 갱신해 실행 중에도 중간
    결과 확인이 가능하다(`run_survey.sh` 실행 시 실행 폴더에 생성, 정상 완료 시 자동 삭제).
- A 재조사 단계에 `========== 4) A 서버 재조사 ==========` 배너와 판정값
  (`enabled` / `host` / 대상 수 / 자산행 수)을 **항상** 출력. 어느 분기로 가든 사유가 보인다.
- 실행 끝에 `A 재조사 반영됨` / `A 재조사 미반영 — ...` 요약 한 줄 추가.
- `--debug` 시 conf 의 `[server_a]` 섹션 **원문**을 그대로 출력 (스크립트가 읽은 값과 대조용).
- A 가 정상 종료했는데 `result_*.tsv` 가 없으면 경고 (기존엔 "0개 수집" 으로 조용히 넘어감).
- `run_survey.sh --debug` (또는 `DEBUG=1`): 읽어들인 conf 값·임시 경로·A 실행 명령을
  `[debug]` 로 출력하고, A 용 임시 conf 의 `[gossh].bin`/`[input].asset_file` 실제 값을
  보여주며, 임시 작업 디렉토리와 A 실행폴더를 지우지 않고 남긴다.
- A 실행 직전 A 서버에 gossh 가 있는지(`test -x`) 점검해 없으면 경고.
- B 조사 후 **특이사항 분포**를 항상 출력. 재조사 대상이 0대일 때 그 이유가 바로 보인다
  (`gossh 실행 실패` 는 타임아웃/접속불가가 아니므로 A 재조사 대상이 아니다).
- `[server_a].gossh_bin` — A 서버의 `gossh` 경로. `run_survey.sh` 가 A 전용 conf 사본을
  만들 때 `[gossh].bin` 을 이 값으로 바꾼다. 비우면 B 의 `[gossh].bin` 을 그대로 쓴다.
  (`survey` 는 조사를 직접 하지 않고 `gossh` 를 exec 하므로 A 에도 gossh 가 있어야 한다)
- `update.sh` 보존 목록에 `survey-rhel6` 추가 (A용 바이너리가 덮이지 않도록).

### Fixed
- **표1 위치에 공백이 있으면 잘리던 문제** (예: `/asdf/qwer/z xcv/g h jk`). 탭이 없는
  (공백 구분) 줄을 `strings.Fields` 로 쪼개 4번째 토큰만 위치로 써서 `/asdf/qwer/z` 만
  남았고, conf `[[mountpoint]].location` 과 달라 `appl설정유무` 가 `X` 가 됐다.
  이제 공백 구분 줄은 **4번째 열부터 줄 끝까지 전부**를 위치로 쓴다 (`splitSpaceCols`).
  위치 비교(`ApplStatus`)도 앞뒤·내부 연속 공백 개수 차이는 무시한다.
  탭 구분 파일은 원래 정상이었고 동작 변경 없음.
- **gossh `-script` 인자가 따옴표 문자(`'`/`"`)로 끝나면** 원격 bash 가
  `unexpected EOF while looking for matching '` 로 죽던 문제. 기본 `config_value`
  (`... | grep -w '/appl'`)가 `'` 로 끝나 **모든 호스트가 `gossh 실행 실패`/설정값 공란**이
  됐다. `runGossh` 가 스크립트 문자열 끝에 공백 한 칸을 붙이도록 수정
  (`sh -c "cmd " == sh -c "cmd"` 이라 정상 명령엔 영향 없음). RHEL6·RHEL9 gossh 공통 버그.
- `run_survey.sh` 가 A 재조사 목록을 만들 때 자산 파일을 **탭 구분으로만** 파싱해,
  공백 구분 자산 파일에서는 목록이 비어 A 조사가 조용히 생략되던 문제.
  이제 `asset.go` 와 동일하게 "탭이 있으면 탭, 없으면 공백" 으로 판단한다.
  대상 수보다 적게 매칭되면 경고를, 0행이면 에러 메시지를 낸다.
- A 조사 생략 사유를 구분해서 출력: 바이너리 없음 / 실행권한 없음(`chmod +x`) / conf 없음.
  (기존엔 셋 다 `A 바이너리/conf 없음` 한 줄이라 원인 파악이 안 됐음)
- ESXi 인데도 `ldap.conf`(인프라 fallback)를 조사하던 경로 제거. 1차 조사에서
  `타임아웃`/`DNS 미등록` 이었던 호스트는 `DetectESXi` 대상(`Reached && 설정값 없음`)에
  들지 못해 ESXi 판별이 안 된 채 재조사 `CollectInfra` 로 들어갔다. 이제 재조사 후
  응답한 호스트에 대해 ESXi 를 **다시 판별**하고, 재조사 인프라 조사에서도 ESXi 를 제외한다.
  (해당 호스트도 이제 정상적으로 `특이사항 = esxi` 행 + VM 조사 대상이 된다)
- VM 2차 조사: 존재하지 않는 VM(`ev03` 등)이 gossh 에러 파싱 실패로 `접속불가` 행으로
  잘못 기록되던 문제. 이제 `survey` 가 VM 이름을 **직접 `net.LookupHost` 로 조회**해
  해석되지 않으면 조사 대상에서 빼고 어떤 행도 남기지 않는다. (`ev01`,`ev02` 만 있으면
  `ev03` 은 파일에 없음). `detectError` 에 Go 스타일 `no such host` 도 DNS 미등록으로 추가.
- VM 결과파일(B): 인프라망이 비어 있어도 사유가 안 보이던 문제. `SurveyVMs` 가 이제
  파일 A 와 동일하게 `인프라 스크립트 없음` 등 인프라 Note 를 `특이사항` 에 표기한다.
- 인프라 출력이 여러 줄일 때(`FAIL ldap_site` + `INFO ldap infra`) 첫 줄만 보고 매칭
  실패하던 문제. 이제 각 줄에 `infra_regex` 를 적용해 **처음 매칭되는 줄**을 쓴다.
- `infra_regex` 매칭 실패 시 fallback(binddn) 결과 처리:
  - binddn 출력이 있으면 `infra_fallback_regex` 로 값을 뽑고, 못 뽑으면 **binddn 원본 줄**을 인프라망에 기록.
  - binddn 응답이 아예 없을 때만 `특이사항` 에 `인프라 확인필요(<원본>)` / `인프라 스크립트 없음`.
- 인프라 스크립트가 대상 호스트에 없을 때(`no such file`)도 `infra_fallback_cmd`(binddn)
  로 재조사하도록 변경 (기존: 바로 포기). VM 에 infra 스크립트를 안 깔아도 ldap.conf 로 대체 가능.

### Changed
- `infra_fallback_regex` 기본값을 `uid=([^,\s]+)` 로 변경 (기존 `(?:uid|ou)=...` 는
  문자열에서 먼저 나오는 쪽을 잡아 `ou` 가 나오곤 했음). 이제 binddn 의 `uid=` 만 뽑는다.
  `uid=` 없는 binddn 은 매칭 실패 → 원본 줄 기록(SDC 자동 분리 안 됨).
- `update.sh`: `conf/conf.toml` 은 계속 보존하되, 새 배포본과 다르면 `diff` 를 출력하고
  "직접 반영 필요" 경고를 낸다 (기존엔 조용히 건너뛰어 conf 변경이 반영 안 된 걸 모름).
- ESXi 물리장비로 판별된 호스트는 인프라·설정값 조사를 **아예 하지 않는다**.
  `설정값`/`인프라망`/`appl설정유무` 모두 `없음`, `특이사항` `esxi` 로만 기록.
  (기존: ESXi 에도 infra gossh 를 날려 `인프라 확인필요(...)` 같은 값이 들어가던 것 제거)

### Added
- **A·B 서버 연동 + 자산 필터링 (`run_survey.sh`, Go 바이너리 불변)**
  - `[asset_filter]` (source/include/exclude): 원본 표1 을 `egrep -E` 로 걸러 `[input].asset_file` 생성.
  - `[server_a]` (enabled/host/user/dir/bin): B 결과에서 `타임아웃`/`접속불가` 호스트만
    (DNS 미등록 제외) A 서버(RHEL6 빌드)에서 재조사 → B·A 결과를 hostname 기준 병합.
    재조사 성공분은 A 행으로 교체. A 실행 실패 시 경고 후 B 결과만으로 진행.
  - 전제: A·B 가 `dir` 을 auto mount 로 공유. B 가 `dir/.resurvey.XXXXXX/` 에 재조사 목록 +
    `[input].asset_file` 만 바꾼 conf 사본을 만들고 `ssh` 로 실행만 A 에서 한다(scp 안 씀).
    A 바이너리 파일명은 `[server_a].bin` 으로 지정(B 것과 겹치지 않게, 예 `survey-rhel6`).
  - 병합 후에도 `result_*.tsv` / `_sdc_` / `_vm_` 간 hostname 중복 없음.
  - 두 섹션 모두 conf.toml 에 있어도 `survey` 바이너리는 무시(미지정 키). 없으면 기존 동작 그대로.
- RHEL 6 지원: `go.mod` 를 `go 1.20` 으로 낮춤. Go 1.21+ 는 런타임이 커널 3.2+ 를
  요구해 RHEL 6(커널 2.6.32)에서 즉시 죽는다. Go 1.20 이 2.6.32 지원 마지막 릴리스.
  코드는 표준 라이브러리만 쓰므로 로직 변경 없음.
  배포용 정적 바이너리: `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w"`
  (glibc 의존 없음 → RHEL 6 glibc 2.12 에서도 동작). `examples/` 참고.
- `[gossh].retry_timeout` — 일반서버(표1, VM 제외) 재조사 시 쓸 긴 타임아웃.
  `DNS 미등록`/`타임아웃` 호스트를 이 타임아웃으로 **1회 더** 조사(답을 더 기다림).
- 인프라망 값 치환: `VIP` → `SLSI_VIP` (`mapInfraValue`).
- `infra_fallback_regex` 기본값을 `(?:uid|ou)=([^,\s]+)` 로 변경 — binddn 의 `uid=` 값도 추출.
- `[gossh].timeout` — gossh 타임아웃 초(`-t`). 설정값·인프라망 두 gossh 호출 모두에 적용.
  비우면 gossh 기본값 사용.
- **ESXi 판별 + VM 2차 조사** (`cmd/survey/vm.go`)
  - `설정값 = 없음` 인 호스트에 `uname` 실행 → `VMkernel` 이면 ESXi. 1차 결과 `특이사항` 에 `esxi`.
  - ESXi 가 1대 이상이면 `<esxi_hostname>ev01~ev03` (규칙 고정)을 만들어 별도 파일로 조사.
    VM 은 1차와 같은 `config_value`/`infra_net`/O·X 로직. 위치·상태·O·X 기준은 소속 ESXi(표1)를 상속.
  - DNS 미등록 VM 은 행 제외. 어떤 ESXi 의 VM 이 모두 실패면 그 ESXi 이름으로 `접속불가` 1행.
  - 타임아웃 VM 만 1회 재조사(무한 루프 방지).
  - 출력 파일: `result_YYYYMMDD_HHMM.tsv` + (ESXi 있을 때만) `result_vm_YYYYMMDD_HHMM.tsv`.
- `detectError` 가 이름 해석 실패를 `DNS 미등록` 으로 별도 분류(기존: `접속불가`).
- **인프라망 fallback**: `infra_regex` 매칭 실패 호스트에 `[scripts].infra_fallback_cmd`
  (기본 `cat /etc/openldap/ldap.conf | grep -i binddn`)를 gossh 로 재조사하고
  `infra_fallback_regex` 로 값 추출. 정상 출력 `INFO⇥LDAP⇥[infra]` → `infra`,
  실패 출력 `FAIL⇥LDAP⇥확인필요`/`undefined` → fallback.
- **SDC 분리 파일**: 인프라망 값이 `SDC` 인 호스트는 A·B 에서 빠지고 `result_sdc_YYYYMMDD_HHMM.tsv`
  로만 기록. A·B·SDC 간 호스트 중복 없음. (출력 파일 최대 3개)
- **`update.sh`**: 폐쇄망 증분 업데이트. 변경/신규 파일만 복사, `conf/conf.toml`·`result_*.tsv`·
  `asset_list.txt` 보존, 대상에만 있는 오래된 `cmd/**/*.go` 제거, 멱등.

## [v0.3.0] - 2026-08-27

### Changed
- **표1 파싱을 탭(`\t`) 구분으로 변경.** 상태·위치에 공백이 들어가도 정상 파싱
  (탭이 있으면 탭으로만 분리, 없으면 공백 폴백). 샘플도 탭 구분으로 교체.
- **인프라망 조사를 gossh 배치로 변경.** 기존: 로컬에서 `bash <script> <hostname>` 을
  호스트마다 실행. 변경: `gossh -w <hosts> -script "bash <infra_net>"` 1회 실행 후
  각 호스트 출력값(`hostname: 뒤`)에 `infra_regex` 적용. `-c` 는 붙지 않음.
  → `infra_net` 은 이제 **조사 대상 호스트에 배포된** 스크립트/명령이다.
- **"설정값 없음" 판정 정정.** 해당 호스트의 gossh 출력이 아예 없으면(또는 `/appl`
  매칭 행이 없으면) 설정값·appl설정유무 = `없음`. 접속 실패(ssh 에러)일 때만 공란 + `접속불가`.
- `extractConfigValue` 는 `/` 로 시작하는 줄만 후보로 삼는다
  (gossh/grep 에러 라인이 `ERROR: ...` 형태로 설정값에 섞여 `X` 로 나오던 문제 해결).

## [v0.2.0] - 2026-08-27

### Changed
- 설정값이 없을 때(응답은 받았으나 auto.appl 매칭 행 없음): 설정값 = `없음`,
  appl설정유무 = `없음` (기존: 공란 + `X` + 특이사항 "설정값 없음"). 특이사항에는 표기하지 않음.
- 접속불가 등으로 조사 자체가 안 된 경우: 설정값·appl설정유무 공란, 사유는 특이사항.
- 인프라망 조사는 gossh 접속 여부와 무관하게 항상 수행됨을 문서에 명시.

### Added
- `[scripts].infra_regex` — 인프라망 스크립트 출력에서 값을 뽑는 정규식(캡처 그룹 1).
  예: `'^\S+:\s+INFO\s+(.+)$'` → `web01: INFO ldap infra site` 에서 `ldap infra site`.
  비우면 첫 줄 전체 사용, 매칭 실패 시 공란(미조사).
- conf 파서가 작은따옴표(`'...'`) 리터럴 문자열도 허용(정규식 입력 편의).
- 인프라 스크립트가 0이 아닌 종료코드여도 stdout 이 있으면 사용.
- 인프라 스크립트는 `bash <경로> <hostname>` 으로 실행 (실행권한/셔뱅 불필요).

## [v0.1.0] - 2026-08-27

### Added
- 초기 구현 (계획서: `.claude/HPC/조사/계획서.md`)
  - `cmd/survey` Go 도구: 표1 파싱 → gossh 병렬 수집 → TSV 결과 파일
  - 표1 hostname 열 전체를 조사 대상으로 자동 사용 (중간 목록 파일 없음)
  - 설정값(auto.appl 마지막 필드) 추출, mountpoint→정상위치→표1위치 비교로 appl설정유무 O/X
  - 설정값 조사: `gossh -c <concurrency> -w file -script` 1회 배치 (기본 동시 4000, `conf` 조정 가능)
  - 인프라망 조사: gossh 와 별개로 로컬 스크립트를 호스트마다 실행
  - 인프라망은 conf 지정 스크립트(`scripts/infra_survey.sh` 샘플)에 위임
  - pdsh 형식(`hostname: 결과`) 출력 파싱 및 접속 실패 감지 → 특이사항
  - 탭 구분 결과 파일 `result_YYYYMMDD_HHMM.tsv` (필드 내 탭·개행 스페이스 치환)
- `run_survey.sh` 실행 래퍼 (인자 없음)
- 설정은 실행 파일 옆 `conf/conf.toml` 하나만 사용 (옵션 지정 없음)
- 문서: `README.md`, `ARCHITECTURE.md`, `PR_CHECKLIST.md`
- `.github/workflows/ci.yml` (build/vet/test)
- 단위 테스트 `cmd/survey/survey_test.go`

### Verified
- Rocky Linux (go 1.26.5) 에서 `go build ./...` / `go vet ./...` / `go test ./...` 통과.
- 가짜 gossh(pdsh 형식 출력) + 접속불가 host 1대 섞은 스모크 테스트:
  3행 모두 출력, 탭 구분, 접속불가 host 는 특이사항만 채워짐, O/X 정상.

### Notes
- 외부 모듈 의존성 없음(표준 라이브러리만) → 폐쇄망에서 `go build` 만으로 빌드.
  이 때문에 계획서의 "TOML 라이브러리 + go mod vendor" 대신 conf 하위집합 자체 파서를 사용.
- 미확정 항목(리스크): 실제 `gossh` 출력 형식(pdsh 가정), 인프라망 판별 실제 규칙(샘플 제공).
