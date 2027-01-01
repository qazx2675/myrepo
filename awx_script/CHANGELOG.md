# CHANGELOG

## [Unreleased] - 2027-01-01

### 추가
- 02: **dhcp 가 데몬 재시작에서만 실패하면 실제 상태를 확인하고 이어 간다.** 여러 명이 동시에 등록하면 등록은 끝났는데 `Job for dhcpd.service failed` / `journalctl -xe` 안내만 실패로 나와 전체를 재시도해야 했다. 이제 DHCP 서버에 ssh 로 접속해(읽기만) 데몬 실행 중·대상 MAC 등록·등록 뒤 재시작 여부를 보고, 정상이면 묻지 않고 다음 단계로 간다. 정상이 아니면 30초 동안 다시 확인한 뒤 `DHCP 서버 조치가 끝났습니까? (Y | N)` 로 기다린다. 등록 실패 등 다른 실패가 있으면 종전처럼 실패다
- 02 상단 변수: `dhcp_server`(비우면 AWX 출력의 실패 줄에 나온 서버), `dhcp_service`(기본 dhcpd), `dhcp_wait`(기본 30초)
- 테스트: `test/run_tests.sh` 케이스 26a~26i

### 수정
- 02 단독 실행(yml 인자 없음): dhcp 가 실패하면 pxe 를 실행하지 않던 문제. 이제 pxe 는 실행하고 종료코드만 1 로 남긴다 (01 에서 부르는 경우는 원래 동시에 실행됨)

## [Unreleased] - 2026-12-31

### 수정
- 02 파티션 확인: **접속은 되는데 명령에 답이 없는 서버가 1대만 있어도 끝없이 멈추던 문제**. gossh 는 접속에만 시간 제한이 있고 명령에는 없어, 그 서버를 계속 기다렸다. 이제 새 결과가 `part_wait`(02 맨 위, 기본 30초) + 남은 서버 50대마다 15초 동안 없으면 그 서버만 넘어가고 `[!] 응답이 없어 넘어간 서버(직접 확인 필요) : <호스트>` 로 알린다. os6_mgmt 재조사도 같다. `part_wait=0` 이면 종전처럼 끝날 때까지 기다린다
- 02 파티션 확인: 5초가 넘으면 `파티션 확인 중 : 2/3대 완료, 15초 지남, 남은 서버: ...` 를 10초마다 한 줄씩 보여 준다 (남은 서버 이름은 5대 이하일 때). 5초 안에 끝나면 화면은 종전과 같다
- 02 파티션 확인 중 Ctrl+X(auto_setup 에서 실행)·Ctrl+C 가 한 번에 듣는다 (종전에는 gossh 가 받아 버려 안 듣는 것처럼 보였다)
- 테스트: `test/run_tests.sh` 케이스 15-hang

## [Unreleased] - 2026-11-10

### 변경
- **동작 변경 (auto_setup 연동)**: auto 모드(`AWX_AUTO=1`)에서는 01 [12] 접속 확인(LDAP/LACP)과 02 파티션 확인을 **기본으로 건너뜁니다**(이전에는 실행). 두 확인을 돌리려면 `AWX_CHECK=y` 를 함께 줍니다
- 01 [12] `check_servers()`·02 `check_partitions()` 실행 전 질문 추가 — `접속 확인(LDAP/LACP) 실행할까요? [Y/n]`, `파티션 확인 실행할까요? [Y/n]`. Enter/Y = 실행(기존과 같음), n = gossh 를 호출하지 않고 한 줄 안내 후 계속(01 의 AI GPU 안내·후속 단계는 그대로). 입력 EOF 는 실행
- 환경변수 `AWX_CHECK=y|n` — 질문 없이 답함 (01 과 02 모두 적용, 비대화형 실행·시험용). auto 모드의 기본 건너뜀보다 우선
- 문서: README(01 [12] 절·auto 모드 표·파티션 확인), ARCHITECTURE(단계 표·수정 가이드), WORKFLOW(mermaid 의 [12]·파티션 확인 판단 노드), workflow.svg(라벨 "(선택)"), 사용법.txt(Step 8)

## [Unreleased]

### 수정
- 01·02: **gossh 결과 파일(호스트명)이 임시 디렉터리에 남던 문제** — gossh 는 `-w <목록>` 옆에 `<목록>_res_off`(접속불가 — os8_mgmt 에서 안 닿는 서버)·`_os_install`·`_nosvrauto`·`_res_refsed` 를 만드는데 종료 정리가 목록만 지워 `/tmp/tmp.XXXXXXXXXX_res_off` 같은 호스트명 파일이 쌓였다(os6 재조사는 `os6_dir` 의 `.os6_hosts.XXXXXX_res_off`). 이제 등록한 임시물마다 `<경로>_*` 도 지운다
- `setup/update_unreleased_tmp_01.sh`·`update_unreleased_tmp_02.sh`: 현장 사본의 01·02 에 위 두 변경을 앵커 기반으로 적용 (바뀌는 기존 줄은 각 1줄 — 01 `cleanup` 본문, 02 EXIT 트랩; 나머지는 삽입. 0.6.1 이상 사본, CRLF 처리, 현장 값·주석 보존, `--undo` 바이트 복원 — 랩 확인)
- 01·02: **임시 파일 위치** — TMPDIR 이 없으면(직접 실행) `${AUTO_SETUP_DIR:-/tmp/auto_setup}/tmp`(0777+sticky, 못 쓰면 종전대로 `/tmp`) 를 TMPDIR 로 쓴다. auto_setup(w) 에서 실행하면 auto_setup 이 준 TMPDIR 그대로

### 추가
- 01/02: 13번째 레코드(분류 태그, 선택) — `${user}.txt` 줄은 12필드 또는 13필드(13번째는 공백 없는 한 단어, 어떤 문자든 가능, 검증·해석 없음)를 받으며, 그룹 키(infra·nic·disk·용량·os·boot·splunk + 태그)가 같을 때만 같은 yml 로 묶인다(awxkit 의 OS 설치 연도 선택 차이로 나뉜 서버를 분리하기 위한 분류용). 12/13 외 필드 수는 원격 작업 전에 중단. 값 치환(1.1T→1200, 7T→7600, test1234→offchip)은 1~12필드만 적용하고, repohost 로 보내는 yml 은 12필드로 잘라 전송. 01 `ls` 와 02 확인표(마지막 `13번째` 열)에 표시, 02 옵션 `<yml>=<infra>,<os>,<boot>,<splunk>[,<tag>]` 의 5번째 부분으로 전달되며 dhcp/pxe/invsync 호출과 `.job` 줄은 바뀌지 않음. nodeinfo Y 에서는 태그가 없으므로 Y 로 정렬된 파일을 만든 뒤 Ctrl+C 로 중단하고 13번째를 직접 붙여 N 으로 재실행. auto_setup 연동은 별도 작업
- 01: **DNS 점검 `[4-1] dns_check`** — `[4] fix_mac` 다음, `[5]` 대상 출력 전에 `${user}.txt` 의 hostname(4번째)·IP(5번째)를 `/etc/resolv.conf` 의 DNS 서버(최대 3)에 직접 A 질의해 비교한다 (`/etc/hosts`·getent 는 쓰지 않음, 짧은 이름은 search/ndots 를 glibc 와 같은 순서로 붙임). `dig +short +time=2 +tries=1 @서버` 우선, 없으면 `nslookup`, 둘 다 없으면 `DNS 도구 없음 — 점검 생략`. 판정: 일치 / 불일치 / 판단 불가 / 미등록 / 조회 실패, 중복 경고(`⚠ 등록IP x 은 y 의 IP (목록|DNS|PTR)`). 1대라도 A 를 받아야 점검하고 전부 실패하면 `DNS 조회 불가 — 점검 생략` 후 기존대로 진행. 불일치가 있으면 표 + `a 모두 DNS 로 / n 그대로 / s 하나씩 / q 중단`, 교체는 5번째 필드(IP)만 바꾸고 LOG 에 `[DNS] svr0001 1.1.1.1 -> 1.1.1.2`. `xargs -P 32` 병렬, 질의당 2초·재시도 1회(1000대·2코어 약 11초). auto_setup `dnscheck.go` 와 같은 규칙
- 01: **auto 모드(`AWX_AUTO=1`)의 DNS 불일치 질문은 `/dev/tty`** — 표를 출력하고 `등록값 그대로 계속 진행할까요? [y/N]`, `y` 면 진행·그 외이거나 터미널이 없어 물을 수 없으면 중단(exit 1). stdin 은 `/dev/null` 이라 터미널로만 묻는다
- 01: **`AWX_DNS_CHECKED=1`** — auto_setup 신규 설치 양식(w→2 / `auto_setup newhost`)이 이미 DNS 를 점검·결정했으면 표만 출력하고 묻지 않고 진행. 테스트 훅 환경변수 `AWX_RESOLV_CONF`(기본 `/etc/resolv.conf`)·`AWX_TTY`(기본 `/dev/tty`)
- `setup/update_unreleased_dns.sh`: 현장 사본의 01 에 위 변경(DNS 점검, `AWX_AUTO_NODEINFO` 변경)을 앵커 기반으로 추가하는 업데이트 스크립트 (0.6.1 이상 사본 위 증분, 01 만 변경, 현장 값·주석 보존, `--dry`·`--undo`). `vars.manifest` 버전은 올리지 않음(Unreleased, 새 변수 없음)
- 테스트: `test/run_tests.sh` 에 케이스 21~23 (DNS 점검: 일치/불일치/중복 경고(목록·DNS·PTR)/미등록/판단 불가/DNS 없음/auto 모드/`AWX_DNS_CHECKED`, 실제 `dig`·`nslookup` + 가짜 UDP DNS 서버) — PASS=108. `test/fake_dns.py` 는 랩·CI 전용(운영에 배치하지 않음)

### 변경
- 문서: `workflow.svg` 를 처음 보는 사람도 읽기 쉽게 다시 그림 — 4단계(준비·점검·등록·마무리) 구분, 색으로 자동 처리/작업자 입력/중단/완료 구분, 상자마다 쉬운 설명 + 작은 글씨로 단계 번호·함수명, DHCP·PXE 동시 실행·반복·재시도 흐름 표시 (기존 흐름 기준)
- 문서: `workflow.svg` 가 오른쪽·아래가 잘려 보이던 문제 수정(캔버스를 1200x2440 으로 확대, DNS 점검 상자 폭 확대) 및 흐름도에서 "[0] 초기화" 상자 제거(`WORKFLOW.md` 도 동일)
- 문서: 02 흐름도(`workflow.svg`, `WORKFLOW.md` 배치 모드)를 실제 동작에 맞춰 "dhcp ∥ pxe 동시 실행(둘 다 끝나야 다음 yml)" 으로 수정
- 01: `AWX_AUTO_NODEINFO`(y|n)를 **`AWX_AUTO` 없이도** 존중 — 이 변수만 주면 `awx nodeinfo 사용여부` 질문만 자동 답변(`… (auto_setup)` 표시)하고 나머지 질문은 그대로 직접 응답. auto_setup 신규 설치 양식이 프로파일 없이 AWX 를 실행할 때 nodeinfo N 을 넘기는 용도. `AWX_AUTO=1` 일 때의 기존 동작과 변수가 없을 때의 동작은 그대로

### 추가 (이전 미배포 항목)
- 01/02: os6_mgmt 재조사 — 최상단 빈 변수 `os6_host`/`os6_user`/`os6_dir`/`os6_gossh`(01 이 02 로 export, 하나라도 비면 생략). os8_mgmt gossh 가 stderr 로 보고하고 결과가 없는 호스트만 공유 디렉터리(`os6_dir`) 경유 ssh 로 os6_mgmt 의 gossh 에서 다시 조사해 해당 호스트 결과를 교체(01 [12] LDAP/LACP, 02 파티션 확인). os6 에서도 실패하면 `os8/os6 모두 접속 불가` 경고만(진행 계속). 임시 파일은 종료 시 삭제. 테스트 16a~e·17a~c, `test/run_tests.sh` PASS=63
- 01: 최상단 빈 변수 `auto_setup_gossh_pw` 추가 — 채우면 `auto_setup_host` 로의 gossh 전송에 `-p <비밀번호>` 를 붙임(os8_mgmt 에 키 인증이 안 될 때 "전달 실패" 해결). 비우면 기존과 동일. 테스트 7p, `test/run_tests.sh` PASS=55

## [0.6.1] - 2026-10-09

### 추가
- 01: **`AWX_USER` 환경변수** — 값이 `^[A-Za-z0-9._-]+$` 이면 user 메뉴(info_mn.sh)와 번호 입력을 건너뛰고 그 값을 user 로 씁니다 (`user : <값> (auto_setup)` 표시). 형식이 틀리면 노란 경고 `[!] AWX_USER 가 올바르지 않아 메뉴로 진행합니다` 후 기존 메뉴로 진행
- 01: **`AWX_VERIFY_FILE` 환경변수** — 읽을 수 있고 비어 있지 않은 파일이면 `등록 후 확인` 의 붙여넣기 목록을 stdin 대신 그 파일에서 읽습니다 (`붙여넣을 목록: auto_setup 에서 입력한 N대` 표시, 이후 누락/초과 검사는 기존과 동일). 없거나 비어 있으면 기존대로 stdin 입력
- auto_setup TUI `w` 가 user 와 대상 서버 목록을 두 환경변수로 넘겨, `AWX_AUTO=1` 과 함께 stdin 없이(`< /dev/null`) 끝까지 실행됩니다
- 두 변수가 없으면 기존과 100% 동일합니다
- `setup/update_v0.6.1.sh`: 0.6.0 이전 사본도 한 번에 올리는 누적 업데이트(0.6.0 변경 + 0.6.1 변경, 01/02 통합). 0.6.0 을 이미 적용한 사본에는 새 변경만 적용하며 현장 값은 보존. `vars.manifest` 버전 0.6.1(새 변수 없음), `setup_guide.sh` 재생성. `update_v0.6.0.sh` 는 그대로 둡니다
- 테스트: `test/run_tests.sh` 에 20a–20g 추가 (AWX_USER 유효/잘못됨/없음, AWX_VERIFY_FILE 전부 존재/누락 서버/없는·빈 파일, AWX_AUTO+두 변수 stdin 없이 완료) — PASS=78

## [0.6.0] - 2026-10-08

### 추가
- 01: **다른 경로에서 실행 가능** — 시작 시 스크립트 자신의 디렉터리로 `cd`(`readlink -f`). 어느 디렉터리에서 실행해도 `awxkit/`·`LOG/`·02 상대 경로가 스크립트 위치 기준으로 동작합니다. 스크립트 디렉터리에서 실행하면 종전과 같습니다
- 01/02: **`AWX_AUTO` 환경변수 auto 모드**
  - `AWX_AUTO=1` 일 때만 켜집니다. `AWX_AUTO_NODEINFO`(y|n) → 01 `awx nodeinfo 사용여부`, `AWX_AUTO_OS`(2024·2025·2026·2026-OPC_MDP·2026-ECAD_TCAD·default) → 02 `OS 버전 선택`(모든 yml 에 적용, default 는 02 의 기본값)
  - 자동 답변: 01 `작업진행여부` → Y, `AWX 인벤토리 소스` → su / 02 `옵션이 맞습니까` → Y. 답변은 프롬프트 줄에 `값 (auto)` 으로 표시
  - user 메뉴·02 실패 재시도는 사람이 답합니다. `AWX_AUTO_OS` 가 선택지에 없으면 auto 를 끄고 직접 묻습니다(노란 경고)
  - 환경변수가 없으면 기존과 100% 동일합니다
  - auto_setup TUI `w` 의 프로파일 실행이 같은 환경변수를 씁니다
- `setup/`: `vars.manifest`, git-upload-sk 틀로 만든 `setup_guide.sh`(빈 변수 입력 가이드), `update_v0.6.0.sh`(현장 사본 업데이트). 0.6.0 에는 새 변수가 없고, 01/02 의 현장 값·주석은 그대로 둡니다
- 테스트: `test/run_tests.sh` 에 18a–19c 추가 (auto 모드 환경변수 있음/없음, 다른 디렉터리에서 실행, TUI 형태 실행) — PASS=71

## [0.5.0] - 2026-10-03

### 변경
- 01: [14-1] `.job` 에 그룹 줄 추가(`as_group_lines`) — 그룹 yml 이 2개 이상일 때 `yml=<파일명> infra= os= boot= splunk= hosts=<h1,h2,…>` 그룹별 한 줄 + `all=<전체 yml>` (기존 줄·순서 불변, 추가분만)
- 01: 최상단 빈 변수 `auto_setup_host` 추가 — 비어 있으면 기존과 100% 동일(로컬 queue), 채워진 서버(os6_mgmt 등)에서는 로컬 queue 를 만들지 않고 gossh 로 os8_mgmt 의 `${AUTO_SETUP_DIR:-/tmp/auto_setup}/queue/` 에 원자 전송(원격에서 tmp 로 쓰고 mv), 실패해도 경고 1줄만
- 01: os8 gossh 전송 시 base64 를 두 글자마다 `.` 로 나눠 보내고 원격에서 `tr -d .` 로 복원 — base64 가 우연히 gossh 위험어를 만들어 실행 거부되는 것을 회피
- test: 7n(`auto_setup_host` 채움 → 스텁 gossh 로 원격 queue 전송, 로컬 queue 없음, 내용 동일)·7o(전송 실패 → 경고 1줄, 01 정상 종료) 등 추가 (awx 테스트 54건)

## [0.4.0] - 2026-10-02

### 수정
- 02: pxe `-os` 에 2024/2025 같은 숫자 값이 awxkit 에서 선택지 번호로 해석되어 범위 오류가 나던 문제 수정(conf `s4_osver_choices` 순번으로 변환)

### 변경
- 01: LDAP 점검을 `ldap_check_script` 대신 `/etc/openldap/ldap.conf` 의 URI grep 으로 변경(변수 제거)
- 01: `day_print` 추가 — user 가 포함되면 작업 대상을 `날짜 tmp tmp infra hostname ...` 로 출력
- 02: 마지막에 파티션 표준 확인 추가(물리 파티션, sda/nvme0n1, /boot 또는 /boot/efi 500~512M, / 30G, /var 20G, swap, /tmp)
- 01: [14-1] auto_setup 전달 — 02 성공 직후 `/tmp/auto_setup/queue/<epoch>_<user>_<pid>.job` 파일 생성 (user=, time=, 호스트줄들), 프롬프트·옵션 없음, 02 실패 시 전달 없음, 디렉터리 생성 실패는 경고만 출력
- test: 14c·14d·7c·7f·7m 추가, auto_setup queue 생성 확인 (랩 52 PASS)

## [0.3.0] - 2026-10-02

### 변경
- 02: `dhcp_infra_alias` / `pxe_infra_alias` 추가 — dhcp·pxe 호출 시 infra 이름을 각각 치환(`표시infra:넘길값`), 치환 내역 출력
- test: 7k 추가 (랩 44 PASS)

## [0.2.1] - 2026-10-02

### 변경
- 01: `user()` 를 현장 코드(`info_mn.sh` 선택 메뉴 → `info.sh` 로 user 결정, `user_route` 는 빈 값)로 교체

## [0.2.0] - 2026-10-02

### 변경
- 01: `infra_alias` 추가(nodeinfo 의 미등록 infra 이름 치환, `adjfg:infra1`), 최상단 변수 7개
- 02: 그룹 yml 2개 이상이고 모두 성공하면 마지막에 전체 yml 로 invsync(AWX 소스 1단계)만 실행, 1개면 생략. 01 이 `--all=<yml>` 전달
- 02: 최종 수량 출력(On-premise=HPC, Cloud=SDS, `구분 infra OS버전 : N대` + 합계)
- 01: 마지막에 등록 후 확인(붙여넣은 서버가 모두 등록 대상에 있는지) 추가
- test: 7j·12a·12b·13a-c 추가, 전체 invsync 반영

## [0.1.3] - 2026-10-02

### 변경
- 02: 옵션 확인표 출력 전에 OS 버전 선택 추가(1=기본 2026-ECAD_TCAD, 2=yml 별로 2024/2025/2026/2026-OPC_MDP/2026-ECAD_TCAD 중 선택). 01 이 넘긴 os 값은 사용하지 않음
- test: 7i 추가, 02 입력에 OS 모드 응답 반영

## [0.1.2] - 2026-10-02

### 변경
- 01·02: 가독성용 색상 출력 추가(터미널일 때만, NO_COLOR 로 끔, 로그에는 색 코드 제외). LDAP 동일 요약은 LDAP 값만 초록, 메뉴 su=초록 / exit=빨강 / ls=청록
- test: 11a·11b(색상 켜짐/꺼짐, 로그에 색 코드 없음) 추가

## [0.1.1] - 2026-10-02

### 변경
- 02: infra 값을 소문자로 변환해 전달(conf `*_choices` 와 대소문자 불일치 방지)
- 02: dhcp 와 pxe 를 동시 실행하고 둘 다 끝나야 다음 yml 진행(출력은 완료 후 순서대로 표시, 한쪽 실패 시에도 다른 쪽은 완료)
- test: 7h(동시 실행 이벤트 순서) 추가, 호출 순서·infra 소문자 기대값 갱신

## [0.1.0] - 2026-10-02

### 신규
- `01.AWX_nodeinfo_V2.sh` — HPC 서버 노드정보 수집·가공·분할·yml 생성·git 업로드 자동화
- `02.source_dhcp_pxe.sh` — yml 파일별로 인벤토리/DHCP/PXE 자동 반복 등록
- `test/run_tests.sh` — 계획서 §9 검증 기준을 따르는 실제 실행 기반 하네스
- 문서: `README.md`, `CHANGELOG.md`, `ARCHITECTURE.md`, `WORKFLOW.md`, `PR_CHECKLIST.md`
- CI: `.github/workflows/ci.yml` (폴더 안), `.github/workflows/awx-script.yml` (저장소 루트)

### 보정사항 (계획서 §8 결정사항 반영)
- `download_txt()`: nodeinfo 실패 시 입력 파일(${user}.txt)을 덮어쓰지 않고 종료
- `parse_msg()` 함수: 빈 파일 검증 추가
- 입력 EOF 처리: 01 메뉴 / 02 옵션 확인표(Y|N) 에서 stdin 이 끝나면 `[X] 입력이 끝났습니다` 후 exit 1 (무한 루프 방지)
- `ai_server_list` 는 선택(빈 값이면 AI 안내만 건너뜀). 나머지 5개 변수는 작업진행 Y 직후 원격 삭제 전에 선검사
- `02 인자 형식 검증`: `<yml>=<infra>,<os>,<boot>,<splunk>` 형식 확인, 잘못된 형식 시 `[X]` + exit 1
- `inventory_delete 가드`: 작업진행(Y) 전에는 미호출, Y 직후 빈 변수 사전 검사 (`require_var` + `exit 1`)
- `splitdir/hostfile` 임시 파일: `mktemp`/`mktemp -d` + `trap cleanup EXIT` 로 정리
- `yml 수집`: `svr_dir` 전후 목록 비교(`comm -13`) 로 정확히 1개 신규 파일 검증
- 로컬 분할 파일: `mktemp -d` 안에서만 생성, scp 후 자동 삭제 (로컬 잔여 없음)
- `user()` 함수: 빈 본문 유지 (`:` 또는 주석만), 사용자가 현장 코드 직접 삽입
- Shellcheck SC2006/SC2086/SC2116/SC2154/SC2164 git 블록 원문 보존 부분에만 disable
- UTF-8/LF 파일 인코딩 통일

### 주의사항
- 테스트 값은 스크립트 본체에 들어 있지 않으며, `test/` 하네스가 스크래치 복사본에만 sed 로 주입함
- 설정 변경 스크립트이므로 실행 후 랜덤한 서버 몇 대를 확인해 실제로 변경되었는지 검증 필수
- `inventory_delete` 는 원격 삭제 기능이므로 '작업진행 Y' 이후에만 실행되며, 실행 전 최종 확인 권장
- 계획서 §10 알려진 한계(custom_inventory.sh 덮어쓰기, infra/os 문자열 일치 필요, gossh 색상 꺼짐, sed 7T 부작용) 인식 필요
