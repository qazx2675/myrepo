# CHANGELOG.md — redfish (biostool)

## [Unreleased] (v0.3.1 후보) - 2026-10-16

`bash bios.sh` 한 번에 Redfish 장비와 Cisco 장비(UCSM 블레이드·CIMC 랙서버)를 섞어 점검합니다. Cisco 는 XML API(읽기 전용)로 읽습니다. 아래 v0.3.0 항목과 sha256 표는 그대로 두었습니다(이 변경분의 바이너리 sha256 은 이 절 끝 표).

### 수정 (지정한 대상과 다르게 동작할 수 있던 곳) - 2026-12-26

- **옵션이 아닌 인자는 오류입니다.** 전에는 그 인자와 뒤의 옵션(`-user` 등)을 말없이 버리고 `user.txt` 로 실행했습니다.
- **지정한 상대 경로는 호출한 폴더 기준입니다.** 없으면 도구 폴더의 같은 이름 파일을 대신 읽지 않고 멈춥니다. TUI 에서 친 경로, `all_bios_check.sh` 메뉴, `auth_info` 의 `account_fix_crontab.sh` 도 같습니다.
- **`fix` 는 이름을 못 찾은 서버의 예전 IP 에 접속하기 전에 따로 묻습니다.** `-y` 로는 접속하지 않습니다.
- **`-cron-line`** 에 준 `-user`·`-conf`·`-hosts`·`-from`·`-window` 가 crontab 줄에 들어갑니다. 예전 줄은 다시 뽑으십시오.
- **재시도 목록(`retry.txt`)에 Cisco(XML) 지정이 남습니다**(줄 끝 `#user-xml`, `-retry-from`·`-user` 로 다시 읽어도 적용). `-retry-from` 에 `-user-xml` 을 함께 주면 재시도 목록에 있는 서버에만 적용되고 서버를 더하지 않습니다.
- **비밀번호 변경 전에 대상 목록 파일과 서버 이름·IP 를 보여 줍니다.**
- **`bios -auto`·`-auto-check`** 에 `-user` 를 함께 주면 오류입니다.
- **`bios_export.sh`**: 모르는 옵션은 오류(그 값이 비교 대상이 되지 않게), 대상 인자와 `-user` 를 함께 주면 오류입니다.
- **`bios_check.sh` 가 `-profile`(대시 하나)도 알아듣습니다.** 전에는 번호 메뉴가 불필요하게 떴고(터미널이 아니면 멈춤), 점검에는 지정한 값이 적용됐습니다.
- 시험은 랩(.58)에서 모의 서버로만 했습니다. 실제 BMC 에서는 확인하지 않았습니다.
- `bin/biostool` sha256 `0288eb1e5aa51f4bb34ce9035da64960774bda4bd2b9e56df35feac1b6302fc0`. `bin/biostool_os6` 는 다시 빌드하지 않아 이 수정이 없습니다.

### 추가 (`-J` 만 적으면 `REDFISH_SSH_JUMP` 의 서버) - 2026-12-25

- `-J` 뒤에 이름을 적지 않으면 환경변수 `REDFISH_SSH_JUMP` 에 정한 서버를 거칩니다. 변수가 없거나 `off` 면 멈추고 넣을 줄을 안내합니다. `-J` 를 적지 않으면 변수가 있어도 직접 접속합니다.
- `auth_info` 와 `hw_info` 의 `install.sh` 가 경유 서버 이름을 한 번 묻고 `~/.cshrc` 에 `setenv REDFISH_SSH_JUMP` 한 줄을 넣습니다(백업을 남김, Enter 는 건너뜀, 이미 있으면 묻지 않음).
- 스크립트(`lib.sh`)만 바뀌었고 바이너리는 그대로입니다.

### 추가 (다른 서버를 거쳐 접속 `-J`, 하드웨어 상태 툴 `hw_info`) - 2026-12-25

- **`-J <경유서버>`**: 이 서버에서 BMC 에 직접 닿지 않을 때 SSH 통로로 다른 서버를 거쳐 접속합니다. `bios.sh` 와 `auth_info` 의 BMC 접속 명령 모두에서 씁니다. 적지 않으면 예전과 같습니다. 경유 서버에는 설치할 것도 남는 것도 없습니다. README 2.14절.
- **속도**: 모의 서버 300대(응답 0.1초, 동시 100)에서 직접 8.6초, 경유 9.0초(서버 사이 1ms), 10.3초(20ms). `result.tsv` 는 직접 접속과 같았습니다.
- **`hw_info`**(새 툴, `hw_info-dist` 브랜치): 하드웨어 상태와 BMC 장애 기록을 모읍니다. 읽기 전용입니다. 원본은 `hwdist/` 와 `-tags hwonly` 빌드입니다. 장애 기록 조회는 이 빌드에서만 허용되고 `biostool`·`auth_info` 에서는 예전처럼 막힙니다.
- **넘기기**: `bash bios.sh hw`, `auth_info hw` 는 `hw_info` 로, `hw_info bios|account|log` 는 맡은 툴로 이어집니다. `-J` 도 함께 넘어갑니다. `auth_info` 가 `-J` 를 모르는 예전 판이면 직접 접속하지 않고 멈춥니다.
- **`vendor/` 추가**: SSH 접속용 `golang.org/x/crypto` v0.31.0 과 `golang.org/x/sys` v0.28.0. 인터넷 없이 빌드됩니다.
- 시험은 모의 서버와 이 PC 의 sshd 로 했습니다. 실제 BMC, 회사 경유 서버, ETX, RHEL6 에서는 확인하지 않았습니다.
- `bin/biostool` sha256 `dee7a77bb9b45c1cd28e6a1e69757d3e5a76081ee127b3848fd616196c2ad42d`. `bin/biostool_os6` 는 다시 빌드하지 않아 `-J` 가 없습니다.

### 추가 (한글 화면 자동 맞춤, 열린 파일 수 한도) - 2026-12-25

- **한글 화면이 기본으로 맞춰짐**: `korean` 을 실행하지 않아도 실행할 때 터미널을 재어 UTF-8, EUC-KR, 로마자 가운데 맞는 것을 씁니다. 영문(Latin-1) PuTTY 는 실행하는 동안만 UTF-8 로 바꿉니다. 이 서버에서 연 xterm·VTE·Konsole 창에 한글 글꼴이 없으면 로마자로 나옵니다. ssh 로 들어온 터미널의 글꼴은 알 수 없어 `korean` 으로 고릅니다. 저장한 선택과 `BIOS_SCREEN` 이 먼저이고, cron·파이프·`-auto` 는 그대로입니다.
- **동시 실행 수는 늘 100 으로 시작**: `bios.conf` 의 `concurrency` 를 100 보다 크게 적어도 100 으로 시작하고(낮게 적은 수는 그대로), 올릴 수 있는 최대를 진행 줄에 함께 보여 줍니다(`동시 100/최대 300`). `-j` 는 적은 수로 시작합니다.
- **열린 파일 수 한도**: 한도가 낮으면 동시 실행 수가 그 안의 최대까지만 올라가고, 까닭과 올리는 방법(bash·csh)을 보여 줍니다. 한도가 100 도 허용하지 않거나 `-j` 로 크게 시작할 때도 낮춰서 시작하고, cron·`-auto` 는 로그에 한 줄을 남깁니다. 전에는 한도 256 에서 동시 300 으로 돌리면 모의 서버 400대 가운데 150대가 접속에 실패했습니다.
- 시험은 xterm, mlterm, PuTTY(pterm), xfce4-terminal, tmux, screen 과 모의 서버 400대로 했습니다. 회사 터미널(ETX)과 실제 BMC 에서는 확인하지 않았습니다.
- `bin/biostool` sha256 `85fd6dccb5341209937f9fce0b54b73c7279e6ec1d0c91ad48f8920e1dcbd4ab`.

### 추가 (실행 중에 동시 실행 수 바꾸기) - 2026-12-25

- 서버에 접속하는 동안 `+`·`-`, 또는 숫자+`Enter` 로 동시 실행 수를 바꿉니다(1~300). 두 툴의 화면(TUI)과 줄 단위 명령 모두입니다. 진행 줄 끝에 지금 수가 나옵니다.
- 줄이면 접속 중인 서버는 끝까지 처리합니다. 처음 몇 대를 한 대씩 확인하는 단계는 그대로입니다. cron·`-auto`·터미널이 아닌 실행에는 영향이 없습니다.
- 응답하지 않는 모의 서버 160대로 동시 접속 수가 바로 바뀌는지, Ctrl+C·Ctrl+Z·백그라운드 실행 뒤 터미널이 정상인지 확인했습니다. 실제 BMC 에서는 확인하지 않았습니다.
- 계정 질문·재실행 목록·조치 결과에 남아 있던 영어 코드와 `Pending`(화면에서는 `예약값`)을 한글로 바꿨습니다.
- `bin/biostool` sha256 `70abcca8c16487c572ab857fd564f95e72cb7b9bb448f7d8909f1398d2f0ceba`.

### 변경 (`bios.sh` 와 `auth_info` 분리, 수정 벤더 확대, 화면 한글) - 2026-12-24

- **분리**: `bin/biostool` 은 BIOS 만, 계정 생성·확인·조치·비밀번호 변경은 `auth_info` 만 합니다. 예전 계정 명령(`bash bios.sh account|access|fix|passwd`, `account_*.sh`, crontab 줄)은 그대로 입력해도 `auth_info` 가 실행됩니다. `bin/auth_info` 는 이 폴더에서 빠지고 `auth_info-dist` 브랜치에서 설치합니다.
- **점검 끝 계정 생성**: 질문은 `bios.sh`, 만드는 일은 `auth_info`. 이미 거부된 user1 로 다시 로그인하지 않고, 끝나면 바뀐 서버만 다시 점검합니다.
- **수정(e)**: Supermicro 와, BMC 가 표준 수정 경로·속성 목록을 주는 조립 서버를 추가했습니다. 보호 속성, 사전검증, 재조회, 확인 질문은 같습니다. 재부팅·즉시 적용 요청은 보내지 않습니다. Dell·HPE·Lenovo 의 요청은 바뀌지 않았습니다.
- **비밀번호 파일 공유**, `rf.conf` 찾기·고르기 메뉴(`rf-conf`), 비밀번호 파일을 임시 파일로 쓰고 바꾸기, `key.bin` 보호.
- **로그 100MB 정리**, 지워지지 않는 `run_history.txt`, `apply_result.tsv` 맨 끝 열 `before`(바꾸기 전 값).
- **대수**는 관리 IP 기준, 접속하는 모든 명령에 진행 상황.
- **`user.txt` 둘째 칸**: `auth_info` 가 태그와 호스트 이름을 구별합니다.
- **화면 한글**: 상태·열 이름·접속 오류. 파일과 파이프 출력의 코드는 그대로입니다. 결과에 나온 HTTP 코드의 뜻을 오른쪽 아래에 표시, 기준값 열에 기준 서버 이름.
- **한글이 안 되는 터미널**: `korean` 명령(EUC-KR 변환, 글꼴 설치, 글꼴이 없는 콘솔은 영어 코드와 로마자). 글꼴은 나눔고딕코딩(SIL OFL 1.1, `fonts/OFL.txt`).
- **도움말**: `bash bios.sh -h <명령|옵션>`, `auth_info -h <명령>` 에 모의 서버로 실행한 결과 예시.
- 시험은 모의 서버와 가상 터미널로 했습니다. 실제 BMC, 회사 터미널(ETX, iDRAC 콘솔)에서는 확인하지 않았습니다.
- `bin/biostool` sha256 `688627271efd15ab54ac0623a47b9babbc29ffa014438e7da44cc3b94aeb8e4a`.

### 추가 (재부팅하면 바뀔 값 표시) - 2026-12-24

- 지금은 기대값이라 OK 인데 다른 값이 Pending 에 걸려 있는 항목을 점검 화면에 표시합니다: 비고 `OK (재부팅 후 <값>)`(노랑), 제목 줄과 요약의 `재부팅하면 바뀔 값 N건`, `check` 리포트의 `[재부팅하면 바뀔 값]`. 전에는 `result.tsv` 의 `pending` 열에서만 보였습니다. CSV 의 비고 열에도 같은 글자가 들어갑니다.
- 판정(OK), 건수, `ok.txt`, `result.tsv`, `check.res_<user>`, 설정 대상은 그대로입니다.
- Dell 은 이런 항목이 있을 때 BIOS 설정 Job 을 읽어(GET 만) `적용 Job 없음`·`Job 확인 필요` 를 구분합니다.
- 시험: `reboot_change_test.go`, 모의 BMC 600대(표시 대상 31건)를 정답과 대조(모두 일치). 실장비 시험은 하지 않았습니다.
- `bin/biostool` sha256 `1bda7a1e6aa8ab2c7981c9d3cf5623f69644066d2fb7ae0597efd45e40de8f0e`.

### 수정 (`bios.sh` 전체 검토에서 나온 8건) - 2026-12-24

- 점검 끝 계정 생성 질문(기본 Y): user1 비밀번호를 잘못 저장한 채 Enter 하면 user1 이 없는 서버에 틀린 비밀번호로 계정이 만들어지던 문제. `access`·`fix` 와 같은 판정으로 경고하고 서버 수를 입력받습니다(TUI·`-plain`·`check`, 관리자 ID 직접 입력도 같음).
- `srv1` 과 `srv1-m` 을 함께 적으면 `check.res_<user>`·요약의 difference 건수가 두 배가 되고 같은 줄이 두 번 나오던 문제: 이름이 같은 대상은 처음 줄만 점검합니다.
- `-auto`·`-auto-check` 가 대상 파일·비밀번호 파일이 없어 시작하지 못하면 이전 `check.res_<user>` 의 OK 가 남던 문제: 시작할 때 지웁니다.
- `check -stdin-ok`: 인증 실패 서버가 있으면 파이프로 넣은 `Y` 를 관리자 ID 로 읽어 설정이 늘 취소되던 문제: 터미널이 아니면 관리자 ID 를 묻지 않습니다.
- `allcheck -ref "a b"`: 공백 뒤의 비교서버를 말없이 버리던 문제(`bios.sh -ref` 처럼 공백도 구분자).
- `allcheck -ref`·`export` 의 `summary.tsv` 가 `diff.txt 에 없음` 이라고 적던 문구를 `비교서버 입력 에 없음` 으로.
- `ucsm`·`export` 의 `-conf`·`-user`·`-hosts` 상대경로를 다른 명령처럼 호출한 폴더 기준으로 찾습니다.
- `update -h` 가 사용법 대신 오류를 내던 문제.
- 시험: `testcase/bios_wrapper_case.sh`(래퍼), 모의 BMC 540대에서 점검·전체비교·`check.res` 판정을 정답과 대조(모두 일치), TUI 수정 3가지의 실제 쓰기 대상 확인(재부팅 요청 0건). 실장비 시험은 하지 않았습니다.
- `bin/biostool` sha256 `1f10e517eb439ad0a8fea66b86c0bca35646636e98a1669b3a7d87448e418f0f`.

### 수정 (`access` 의 user1 비밀번호 오입력 방지) - 2026-12-24

- user1 비밀번호를 잘못 저장한 채 `bash bios.sh access`(`account_verify.sh`)의 생성 질문에 `y` 하면 user1 이 없는 서버에 틀린 비밀번호로 계정이 만들어지던 문제: `fix` 와 같은 판정(`passSuspectState`)으로 경고하고 `y` 대신 서버 수를 입력받습니다. 관리자 계정 직접 입력도 같습니다. `-no-prompt` 는 목록에 없는 서버에 로그인해 보지 않습니다.
- `bin/biostool` sha256 `5ac89440150ac2dd12655a61a4256347adbaced36da103bb406d4e4fbe27527d`. `bin/auth_info` 는 그대로입니다. 모의 서버 시험만 했습니다.

### 수정 (`fix` 의 user1 비밀번호 오입력 방지, `summary.tsv` 문구) - 2026-12-24

- user1 비밀번호를 잘못 저장한 채 cron 점검 뒤 `bash bios.sh fix` 에 `y` 나 `-y` 로 답하면 정상 서버의 user1 비밀번호가 모두 틀린 값으로 바뀌던 문제: 전에 정상이던 서버(상태 파일 `OK`, 최근 순 3대)에 먼저 로그인해 보고, 모두 거부하면 경고하고 서버 수를 입력받습니다. 확인할 서버가 없으면 거부가 `auth_fail_stop` 대 이상일 때 같은 경고를 냅니다. `-y` 는 이때 user1 을 만들거나 바꾸지 않습니다(`fixPassSuspect`).
- 한계: 전에 정상이던 기록이 없는 첫 실행에서 거부가 `auth_fail_stop`(3)대보다 적거나 `auth_fail_stop=0` 이면 경고하지 않습니다.
- `auth_info` 의 `summary.tsv`: 접속·인증 오류로 확인하지 못한 서버를 `둘 다 없음` 으로 적던 것을 `둘 다 확인 안됨` 으로 고쳤습니다(없음은 `NEED_CREATE` 일 때만).
- `bin/biostool` sha256 `acd59ff21de5bf0d75a7fa9b2e2969fa7afe76ae860c1f6cb7ee51a34717b816`, `bin/auth_info` sha256 `cef1878b7698667f42ad15a58a446854c2f2920cd1366623faac14d5ebde7294`. 모의 서버 시험만 했습니다.

### 수정 (두 번째 재검증에서 나온 3건) - 2026-12-24
- `bin/biostool` sha256 `2d9ece5f0aea8a8a305ec7fe71e758627b8d283682546ac671c5ef5ac3252589`, `bin/auth_info` sha256 `f05f207d7ec5c30454523fb25538d469ab8d3acee4c29dff39da89f9172224d5`.

- `r` 이 일부 서버만 넘겨 비밀번호 의심 차단을 우회하던 문제: 합친 표 전체로 판정해 멈추고 `c` 를 안내합니다.
- `host:` 관리자 계정이 user.txt 둘째 칸의 임의 값으로 다른 서버에 적용되던 문제, hosts 에 없는 서버가 둘째 칸이 같다고 합쳐지던 문제.
- 거부한 서버가 3대 미만이거나 user1 이 되는 서버가 1대라도 있으면 의심 차단은 작동하지 않습니다. 전체 실행 전에 한 대는 직접 로그인해 확인하십시오.

### 수정 (재검증에서 나온 3건) - 2026-12-24

- user1 비밀번호가 의심되면 `-y` 로는 user1 을 만들지도 않습니다 (두 번 실행해 덮어써지던 문제). `r` 결과에 `c` 로 확인하라는 안내, 서비스 IP 칸의 `-m` 이름 처리.
- `bin/biostool` sha256 `3d9f80d3f542e404e1cfabbbd5852fb16dc7b0e48fba50b9882c5053d5e6a72f`, `bin/auth_info` sha256 `44855bde0bf3b2e58db541c7b650d86a793954dfdb0898c244685a8fb0f64dfd`.

### 수정 (계정 덮어쓰기 안전장치) · 추가 (hosts·서버 단위 표시·배포판) - 2026-12-24

- 점검 중 미리 친 입력이 덮어쓰기 질문의 답이 되던 문제, user1 비밀번호 오입력으로 전체를 덮어쓸 수 있던 문제(성공 0대면 서버 수 입력, `-y -overwrite` 거부), `r` 반복이 로그인 실패 차단을 무력화하던 문제를 고쳤습니다.
- 관리자 계정은 바꾸지 않습니다(`account create`). 비활성·대소문자만 다른 계정은 따로 표시하고 `r` 에서 다시 시도하지 않습니다.
- `auth_info`: 서버 1대 1줄, 대수는 관리망 IP 기준. hosts 파일(`-hosts`)로 이름을 찾고 `호스트이름 서비스IP 관리망IP` 로 표시합니다. `summary.tsv` 형식도 같습니다.
- 배포판: `dist/` 와 `auth_info-dist` 브랜치(`install.sh`, RHEL8·RHEL6 바이너리).
- `bin/biostool` sha256 `fac6a882f5a47d4a99bc9ff1898de8aa658e50ec3006e923161f9fbea4a4c197`, `bin/auth_info` sha256 `4c9fe58eaf4a765c5cea812b41240c07cb0fa2a2a6efcf84282c71a825ce878a`. 모의 서버 시험만 했습니다.

### 고침 (계정 덮어쓰기·재실행 안전장치) - 2026-12-24

- 덮어쓰기·생성 질문 직전에 입력을 비웁니다. 점검 중에 미리 친 `y` 가 덮어쓰기의 답이 되던 문제입니다(`auth_info` 의 질문도 같음).
- user1 비밀번호를 잘못 저장하면 전체 서버를 덮어쓸 수 있던 문제: user1 로그인 0대 + 거부가 `auth_fail_stop` 이상이면 경고하고 대상 대수를 입력받습니다. `-y -overwrite` 는 user1 덮어쓰기를 거부합니다.
- 벤더 admin·서버별 admin 과 이름이 같은 계정(대소문자 무시), 벤더를 모르는 서버의 기존 계정은 비밀번호·권한을 바꾸지 않습니다.
- 새 상태 `ACCT_DISABLED`(비활성 계정), `NAME_CASE_DIFF`(대소문자만 다름). user1 덮어쓰기가 실패하면 user2 는 시도하지 않습니다.
- 서버별 admin 을 `host:이름-m` 으로 적어도 `이름` 으로 실행할 때 찾습니다. Basic 인증만 되는 BMC 에서 틀린 비밀번호가 로그인 성공으로 보이던 문제를 고쳤습니다.
- `auth_info`: `r` 은 `SKIPPED_AUTH_STOP`·`SKIPPED_WARMUP_FAIL` 에서 멈추고 다시 해도 같은 상태는 실행하지 않습니다. user1 의 `SKIP_EXISTS` 는 완료로 세지 않습니다. 계정 이름은 `bios.conf` 를 따르고(`m` 뒤에 다시 읽음), `result_dir` 를 따릅니다. 비밀번호 저장이 실패하면 바꾼 ID 를 되돌리고, 설정 파일은 임시 파일을 거쳐 한 번에 바꿉니다.
- 대수를 계정 행이 아니라 서버(BMC IP) 단위로 셉니다. `auth_info` 의 목록·머리·`o` 화면·저장 파일은 서버당 한 줄이고(저장 파일의 `result` 열은 `status` 로 바뀜), `account create`·`verify` 요약도 같습니다. `account_result.tsv` 형식은 그대로입니다.
- 대상 목록에 같은 서버를 IP·이름·`이름-m`·대소문자·FQDN·다른 이름으로 두 번 적으면 처음 것만 처리합니다(`create`·`change`·`verify`·`-cron`·`fix`·check 의 계정 생성). 한 BMC 에 로그인·생성이 두 번 나가던 문제입니다. FQDN 은 hosts 의 `이름-m.도메인` 도 찾습니다(BIOS 명령도 같음).
- 계정 명령의 `user.txt` 두 번째 칸은 hostname 입니다(BIOS 명령에서는 그대로 태그). 없으면 이름에서 `-m` 을 뗀 것, IP 만 있으면 hosts 파일에서 거꾸로 찾습니다. `-from`·`fix`·`account_retry.txt` 에서도 유지됩니다.
- `auth_info`: 서버를 hostname·서비스 IP·관리 IP 로 보이고, `-hosts <파일>`(`m` → 6)로 hosts 파일을 고릅니다. 저장 파일·`summary.tsv`·`done_*.list` 의 열이 바뀌었습니다. DNS 서버는 쓰지 않습니다.
- `dist/`: `auth_info` 배포판(설치 스크립트·문서)과 이를 만드는 `dist/make_dist.sh`. 계정 전용 빌드 태그 `acctonly`.

### 추가 (`auth_info` 실행·설정, `account create` 자동 실행) - 2026-12-24

- `auth_info`: `r` 자동 재실행(서버별 최대 3회, AUTH_FAIL 2회), `c` 계정 생성 1회, `m` 설정(벤더·서버별 admin, user1·user2, 암호 파일, 로그인 확인, fix), `o` 결과 파일 선택, `?` 도움말, `done_<시각>.list`, `S` 의 `summary.tsv`(`ip<TAB>[상태]`). 6400행에서 키 처리 27~29ms → 0.1ms (랩 측정).
- `account create`: `-y`(묻지 않고 생성), `-y -overwrite`(덮어쓰기까지). admin 계정으로 먼저 점검해 user1 이 없는 서버의 로그인 실패를 없앴습니다. admin 거부가 `auth_fail_stop` 에 이르면 예전 순서로 돌아갑니다. 점검·생성 단계에 고정 진행 바.
- `bin/biostool` sha256 `def0e369a6c120bb8403760f958bde090bc3af0610deafba0d341219a130e8f0`, `bin/auth_info` sha256 `0081ae600459957693f4a55f95145e7984c4bc66177f14875acfef7c04d7b91d`. 랩 모의 서버·가짜 스크립트 시험만 했습니다.

### 바뀜 (`account create` — user1·user2 를 둘 다 맞춤) - 2026-12-24

- 계정이 있으면 완료. 하나라도 없으면 있는 쪽 비밀번호도 설정값으로 덮어씁니다. user1 이 설정 비밀번호로 로그인되지 않으면 `-verify` 없이도 덮어쓸 대상입니다. 덮어쓰기는 따로 `[y/N]`.
- `-verify`: user2 도 실제 로그인까지 확인.
- user1 목록에서 user2 가 안 보이면 관리자 목록으로 다시 확인합니다 (만든 뒤에도 계속 생성 대상으로 남던 경로 중 하나).
- 차단·접속불가 서버를 `account_retry.txt` 로 저장하고 다시 실행하는 명령을 출력합니다.
- `bin/biostool`: go1.26.5, 8896674 바이트, sha256 `2523f3d827062606fe99bf985a19ecb2ec152e28cea94215e76ef6fc0f9d0143`. 랩 모의 서버(iLO4 의 308·400 동작 포함) 테스트만 했고 실제 iLO 에서는 확인하지 않았습니다.

### 추가 (`auth_info` 서버 분류) - 2026-12-24

- 왼쪽 목록에 `서버 분류`: 둘 다 있음 / user1만 있음 / user2만 있음 / 둘 다 확인 안됨 (`7` 키로 이동, 서버 1대 1줄, `s` 저장은 hostname·ip·user1·user2). `SKIP_EXISTS` 는 로그인 확인이 안 된 것이라 "있음"으로 보지 않습니다.
- 분류마다 모음 줄(`접속불가 전체`, `로그인 거부 전체`, `작업 실패 전체`, `미실행 대상 전체`, `정상 전체`): 그 분류의 상태를 한 목록으로 봅니다. `2`~`6` 키가 이 줄로 가고, `s`·`S` 로 파일 저장됩니다.
- `bin/auth_info`: go1.26.5, 1970338 바이트, sha256 `95f0209727f3c514ee5f152a17eb85da8a2028668a20a8a2136b974e30f73719`.

### 고침 (HPE iLO4 — 틀린 로그인이 HTTP 400) - 2026-12-24

- **증상**: `HTTP_ERROR 세션 생성 요청이 실패했습니다 (HTTP 400)`. 현장 진단(`d400.sh`): iLO 4 v2.82 는 user1 로그인에 400 + `UnauthorizedLoginAttempt`, admin 은 201. iLO 5 v3.17 은 둘 다 201.
- **원인**: 401 만 `AUTH_FAIL` 로 보고 있어 벤더 admin 계정으로 넘어가지 않았습니다.
- **수정**(`redfish.go` `statusErr`): 로그인 400 이고 `MessageId` 가 `UnauthorizedLoginAttempt` 면 `AUTH_FAIL`(연속 인증 실패 차단에도 포함). HTTP 400 오류에는 `MessageId` 이름을 문구 앞(로그인은 뒤)에 남깁니다. `MessageArgs` 와 로그인 본문은 싣지 않습니다.
- **시험**: 랩 go1.26.5, LF 소스에서 `go test ./...` 전부 통과. 실제 iLO4 확인은 하지 않았습니다. `REJECTED` 는 user1 로그인이 되는 iLO 5 v3.17 행일 수 있으며 사유는 아직 모릅니다. 이 바이너리는 `HTTP 400: <MessageId> | ...` 로 보여 줍니다.
- `bin/biostool`(os8) 다시 빌드: go1.26.5, 8880290 바이트, sha256 `a4984da7f534f031c3109e542d1c8f3c04c60f81b8ed903c21fc72b45f44fbbf`. os6 바이너리는 다시 빌드하지 않았습니다.

### 고침 (HPE iLO4 — 로그인·계정 작업 HTTP 308) - 2026-12-24

- **증상**: iLO4 서버에서 `HTTP_ERROR 세션 생성 요청이 실패했습니다 (HTTP 308)`. 현장 진단(`d308.sh`) 3094대 중 3088대가 `R=308>/>200 S=308>/>400 A=308>/>401`, 5대는 `R=308>/>000`(조회 응답 없음, POST 는 같음), 1대는 접속불가.
- **원인**: 끝에 `/` 가 없는 주소에 308 을 주는데, 리다이렉트는 GET 만 따라갔습니다.
- **수정**(`cmd/biostool/redfish.go`): POST·PATCH·DELETE 도 307/308 이고 **같은 호스트에서 끝 `/` 만 다른 경우**에 한해 같은 메서드·본문으로 한 번 더 보냅니다. 다른 경로·다른 호스트·http 는 따라가지 않습니다. 3xx 오류 문구에 `→ Location` 을 덧붙입니다.
- **시험**: `mockbmc` 에 `SlashRedirect` 옵션 추가, 점검→계정 생성 전체 흐름과 다른 호스트·경로 거부 시험(랩 go1.26.5). PATCH(권한 변경)·DELETE(되돌리기)를 따로 겨냥한 시험과 **실제 iLO4 확인은 하지 않았습니다.** LF 소스에서 `go test ./...` 전부 통과. 절대 URL `Location` 의 기본 포트 `:443` 도 같은 호스트로 봅니다.
- `bin/biostool`(os8) 다시 빌드: go1.26.5, 8880290 바이트, sha256 `ff144c1aec1c0367ba7b6edec99a5ae99d55a1b9dcb10002c376e1aa24712597`. os6 바이너리는 다시 빌드하지 않았습니다.

### 추가 (계정 결과 보기 TUI — `bin/auth_info`) - 2026-12-24

- **추가**: `cmd/auth_info` → `bin/auth_info` (RHEL8 정적 바이너리, 복사만 해서 실행). `account_result.tsv` 를 상태별로 보고, 검색·상세·저장(`s`/`S`)합니다. 읽기 전용이며 `biostool` 본체는 바꾸지 않았습니다. `build.sh` 에 빌드 한 줄 추가, os6 빌드는 없습니다. 사용법 README 2.13.
- 검증(랩 RHEL8, 가짜 데이터): `go test ./cmd/auth_info`·`go vet`, 실제 바이너리를 pty 에서 키·창 크기·종료·저장 시험. 실제 결과 파일과 사람이 쓰는 터미널 프로그램(PuTTY 등)에서는 확인하지 않았습니다.
- 바이너리(go1.26.5, `CGO_ENABLED=0 -trimpath -ldflags "-s -w"`):

| 파일 | 크기(바이트) | sha256 |
|---|---|---|
| `bin/auth_info` | 1953954 | `3c996cff6ad381c071b4ec61ab4e4456667c9bfd50cc2af8e94758c25c0a1e8f` |

※ [Disclaimer] 본 도구는 참고용(보조 도구)입니다. 랜덤한 서버 몇 대를 직접 확인하십시오.

### 변경 (권한 비교도 옵션 — `-role`, 기본 조사는 user1 계정 유무·로그인뿐) - 2026-12-21

요청: "권한도 일단 기본값으로 제외하고 옵션을 줘야 조사하도록 한다. 기본값 조사는 user1 계정의 여부이다." 아래 `-user2` 변경과 같은 로그인 확인 경로에 `-role` 을 더했습니다. 사양·가정은 [ACCOUNT_SPEC.md](ACCOUNT_SPEC.md) 13절.

- **기본(옵션 없음)**: user1 이 있고 로그인되는지만 봅니다. 권한 조회·비교가 없어 `권한다름` 케이스, 권한 질문(`user2_role` 묻기), 권한 변경 제안·PATCH 가 log·todo·상태·fix·TUI 어디에도 나오지 않습니다. user1 없음·로그인실패·통신불가·확인불가 판정용 목록 읽기와 로그인 횟수는 그대로입니다.
- **`-user2` 만**: user2 유무·로그인(+ 생성·pass2.enc 재설정). 이미 있는 user2 의 권한은 비교·변경하지 않습니다(`updateRole` 건너뜀).
- **`-role` 만**: user1 권한을 Administrator 와 비교합니다(1순위 세션에서 계정 목록 GET 1회, 로그인 추가 없음). 다르면 `권한다름` — 사유 `user1(<ID>) 권한 <현재> → Administrator`, access 표 `ROLE(<현재>)`, 요약 줄 「user1 권한(-role): Administrator 아님 N」. 자동 변경은 하지 않고 fix 는 「user1 권한 다름 (수동)」 안내만 합니다. 권한을 판정할 수 없으면(목록을 못 읽음 — 권한 낮은 user1 에 흔함, 목록에 user1 안 보임, RoleId 를 모름) 정상으로 두지 않고 `확인불가`(`user1(<ID>) 권한 확인 못 함 — …`, 표 `ROLE(?)`, 요약 「확인 못 함 N」)입니다.
- **`-user2 -role`**: 2026-12-21 이전 동작(user2 권한다름·권한 변경) + user1 권한 비교.
- **cron**: `-cron-line -user2 -role` 이면 줄에 `-cron -user2 -role`. `-role` 없는 cron 은 시작할 때 상태 파일의 `권한다름` 행(user1·user2)을 미확인으로 되돌려 다시 확인합니다(`resetScopeStates`). 이미 넣은 crontab 줄은 업데이트 뒤 권한을 보지 않으므로, 예전처럼 보려면 `-cron` 뒤에 `-user2 -role` 을 붙이십시오.
- **fix 안내**: 수동 조치의 「조치 후 확인」 명령에 `-user2`(user2 조치 중일 때)·`-role`(권한 케이스일 때)을 붙여, 기본(user1 만) 확인이 user2·권한 문제를 정상으로 지우지 않게 했습니다.
- **바뀌지 않는 것**: `bash bios.sh account`(`account create`)는 예전 그대로 user2 권한을 맞춥니다. `account create`·`change` 에 `-role` 을 주면 오류.
- **구현**: `Config.roleOff`·`u1Role`(파일 설정 아님) 을 `acctScope(rc, withUser2, withRole)` 가 정하고 `newAcctEnv` 가 `skipRole`·`u1Role` 로 옮깁니다. `probe` 는 `skipRole` 이면 `acctNeedRoleUpdate` 를 만들지 않고, `u1Role` 이면 1순위 접속 세션에서 user1 권한을 봅니다. `account_check.go` 의 점검 끝 권한 제안도 `roleOff` 면 없음. `-role` 플래그: `account verify`·`fix`, `bios`/`check`(점검 끝 계정 단계, TUI `Role`).
- **가정(사용자 확인 전)**: user1 기대 권한은 Administrator 계열(벤더별 관리자 RoleId 포함, RoleId 를 모르면 다르다고 하지 않음). user1 권한은 로그인한 관리자 자신의 권한이라 자동 변경하지 않음. 점검 끝 계정 단계의 `-role` 은 user2 권한(-user2 와 함께)만 켬. 
- 시험: `account_role_opt_test.go`(기본 계정 목록 GET 0회·정상, `-role` 권한다름·세션 1회·자동 변경 없음, `-user2` 만 user2 권한 그대로·`updateRole` 안 함, `-user2 -role` 예전 권한다름, `resetScopeStates` 조합 4가지, 기본 cron 이 권한다름 행 되돌림·todo 에 없음, `syncVerifyOK` user1 만 정상이면 user2 행 정상 처리, crontab 줄 `-role`, `create -role` 오류, `u1RoleCheck` 판정 불가 3가지 → 확인불가, 대화형 `access -role` 질문·BMC 쓰기 없음, 점검 끝 계정 단계 `-user2` 만이면 권한 제안·PATCH 없음·`-user2 -role` 이면 권한 변경 계획). 기존 권한 시험은 옵션을 받지 않는 `newAcctEnv` 문맥(권한 비교 켬)이라 그대로 통과.
- 바이너리: 이 절과 아래 `-user2`·12-19 통합 변경을 모두 담은 소스(HEAD)로 다시 빌드 — `bin/biostool`(os8) go1.26.5, 8876194 바이트, sha256 `96f8b5a09a50c9f4c39af4c49c810a178fda89eeeba2cbc452a2e1072af9580e`; `bin/biostool_os6` go1.20.14, 7471104 바이트, sha256 `009799d8d04c00e15c852090b7067df9a6cefc9d5b4f7748d3035fa9236b9542` (12-19 결정대로 os6 는 쓰지 않지만 옛 소스 바이너리가 os8 과 어긋나지 않게 같은 소스로 맞춤 — 쓰지 않으면 교체하지 않아도 됨). 12-19 빌드는 go1.27.5 였고 이번은 랩 표준 go1.26.5 입니다(차이는 툴체인 버전뿐, 시험·종단 확인은 이 바이너리로 함).
- 랩 종단 확인(mockbmc): user1 권한 Operator 인 mock — 기본 `access` 는 「권한은 비교하지 않았습니다」·할 일 없음(계정 목록 GET 0 은 단위 시험으로 확인), `-role` 은 `user1=ROLE(Operator)`·「Administrator 아님 1」; `-cron -role` 은 상태·todo 에 `권한다름 user1(rfuser) 권한 Operator → Administrator`, 이어서 기본 `-cron` 이 그 행을 되돌려 `OK`·todo 권한다름 0; user2 권한 ReadOnly(설정 Operator) mock — `-cron -user2` 는 OK, `-cron -user2 -role` 은 `권한다름 user2(ops1) 권한 ReadOnly → Operator`; `fix -role -no-prompt` 는 「user1 권한 다름 (수동)」; mock 권한은 바뀌지 않음; `-cron-line -user2 -role` 줄 확인; 기존 기본/`-user2`/서버별 관리자/20대 cron 시험 재확인(로그인 실패 0·쓰기 0); 출력·결과에 비밀번호 없음.

### 변경 (로그인 확인은 기본 user1 만, `-user2` 를 줘야 user2 도 확인) - 2026-12-21

로그인 확인 경로 네 곳이 기본으로 user1(1순위 계정)만 확인합니다. user2 를 보려면 `-user2` 를 줍니다(주면 지금까지와 똑같이 동작). 사양은 [ACCOUNT_SPEC.md](ACCOUNT_SPEC.md) 12절(8~10절 동작은 `-user2` 일 때 그대로).

- **대상**: `bash bios.sh access`(`account verify`), `account_verify.sh -cron`, `bash bios.sh fix`(`account fix`, `account_fix_crontab.sh`), 점검 끝 계정 단계(`bash bios.sh` TUI·`-plain`, `biostool check`).
  `-user2` 가 없으면 user2 로그인 시도·user2 목록 확인·user2 생성·비밀번호 재설정·권한 질문이 모두 빠지고, 로그·todo·상태 파일·조치 제안에 user2 케이스(user2없음·권한다름·user2 로그인실패)가 나오지 않으며, `pass2.enc` 도 읽지 않습니다(`user2=`·`pass2.enc` 가 없어도 실행됨).
- **바뀌지 않는 것**: `bash bios.sh account`(`account_create.sh`, user1+user2 생성)는 그대로입니다.
- **구현**(`account.go` `acctScope`·`acctScopeEnv`): bios.conf 의 user2 설정을 지운 실행 문맥으로 기존 경로를 그대로 탑니다(user2 로직 자체는 손대지 않음). user1 만 볼 때 2순위(rf.conf)로만 접속한 호스트는 같은 세션에서 계정 목록을 읽어 `user1없음` / `로그인실패`(user1 비밀번호 다름) / `확인불가`(목록을 못 읽음)를 가릅니다 — 예전과 같은 판정, 추가 로그인 없음.
- **cron**: `-cron-line` 은 예전 줄 그대로(`-cron`), `-cron-line -user2` 는 `-cron -user2` 가 들어간 줄을 출력합니다. **사내 crontab 에 이미 넣은 줄은 업데이트 뒤 자동으로 user1 만 확인합니다** — 예전처럼 user2 도 보려면 그 줄의 `-cron` 뒤에 `-user2` 를 붙이십시오.
- **상태·todo 호환**: `-user2` 없이 cron 이 돌면 상태 파일(`state/account_check.tsv`)의 user2 관련 행(`user2없음`·`권한다름`·사유가 `user2(` 로 시작하는 `로그인실패`)을 미확인으로 되돌려 그 실행에서 user1 기준으로 다시 확인합니다(todo 에도 남지 않음). user1 관련 행·5열 옛 행은 그대로 읽습니다. `fix` 는 todo 에 남은 user2 행을 user1 만 다시 확인해 정상이면 「이미 정상」으로 todo 에서 뺍니다. 반대로 나중에 `-user2` 로 바꾸면 최근(30일 안) 정상 행은 주기가 돌아올 때까지 기다리므로, 바로 보려면 `bash bios.sh access -user2` 를 쓰십시오.
- **래퍼**: `account_verify.sh`·`account_fix_crontab.sh` 는 `-user2` 일 때만 `user2=`·`pass2.enc` 를 요구합니다. `bios.sh` 도움말·각 래퍼 사용법·`biostool account` 도움말에 `-user2` 추가. `account create`·`change` 에 `-user2` 를 주면 오류.
- 시험: `account_user1only_test.go`(기본 verify 에서 user2 로그인 0회·세션 생성 1회·tsv user2 열 `-`, 기본 생성은 user1 만, 기본 cron 의 2순위 판정·20대 로그에 user2 없음·상태 행 되돌림, fix 기본 케이스·수동 안내, `cmdAccount fix`/`verify` 기본, TUI 기본 계정 단계), user2 를 시험하던 기존 시험은 `-user2`(`User2: true`)를 주도록 고침. `offer_mixed.golden` 은 그대로.
- 랩 종단 확인(mockbmc, user1 있음·user2 없음): 기본 `access -no-prompt` 는 「모든 호스트에서 user1 이 로그인됩니다」, mock 세션 생성 1·로그인 실패 0; `-user2` 는 `user2=MISSING` 과 생성 계획을 보여 줌; 기본 `-cron` 20대는 정상 외 0·로그/todo 에 user2 0줄·쓰기 0; `user2=` 없는 bios.conf 에서 `-user2` 는 래퍼가 거부하고 기본은 실행됨; 출력·결과 파일에 비밀번호 없음.
- **12-19 다른 세션 변경과 통합**(2026-12-21, `origin/bios-collect` 위로 rebase): 계정 cron·fix 수정, 카나리 인증 확인, `#muted`, 비활성 계정, `account create -from`, rf.conf `host:<호스트>_user` 서버별 관리자 계정은 그대로 두고, 그 위에서 로그인 확인 기본 user1 만이 동작합니다. `-cron-line` 은 바꾼 rf.conf 경로(`RF_TOOL_CONF=`)와 `-user2` 를 함께 넣습니다. 서버별 관리자 계정은 user1 만 확인할 때도 2순위 접속·같은 세션 목록 판정에 그대로 쓰입니다(`TestUser1OnlyHostAdmin`, 랩: 공장 기본값 mock 에서 기본 `access` 가 서버별 계정 1회로 접속해 user1 없음 판정, user2 로그인 0회). ACCOUNT_SPEC 의 이 절은 다른 세션의 11절(생성 대상 지정·서버별 관리자 계정) 뒤로 12절이 되었습니다.

### 추가 (계정 생성 대상 지정 `-from` · 서버별 관리자 계정) - 2026-12-19

- **점검 결과를 그대로 생성 대상으로**(`account.go`, `account_cron.go`, `account_create.sh`): `bash bios.sh account -from mgmt_account_todo.txt` 또는 `-from mgmt_account.log` 로 cron 점검이 남긴 호스트만 점검해 없는 계정만 만듭니다(user.txt 불필요, `#muted` 줄 제외, 로그는 날짜·시각 다음 열을 호스트로 읽고 같은 호스트는 한 번). `verify -from` 도 로그 형식을 읽습니다. 래퍼는 `-from`·`-user`·`-conf` 상대경로를 호출한 폴더 기준으로도 찾습니다(`lib.sh fix_path_args`).
- **서버별 관리자 계정**(`fallback.go`, `rfenc.go`, `encrypt.sh`): 처음에는 벤더 단위(`<vendor>_user`)로 자동, 나중에 벤더 계정이 안 되는 서버만 rf.conf 에 `host:<호스트>_user=<ID>` 를 적고 `bash encrypt.sh rf-host <호스트>`(인자 없으면 rf.conf 의 서버를 차례로)로 비밀번호를 rf.enc 에 넣으면 그 서버는 그 계정만 씁니다. 점검·cron·create·fix(user1 재설정 포함) 공통. 서버별 계정 비밀번호가 없으면 그 서버만 건너뛰고 경고(cron 은 `mgmt_account.log` 에 `경고:`)합니다. rf.conf·rf.enc 상한 64KB → 1MB.
- **수정: 공장 기본값 서버가 목록 앞에 몰리면 생성 전체가 멈추던 문제**: todo 는 `로그인실패` 가 앞에 오므로 `-from` 으로 만들면 처음 3대에서 인증 차단기가 걸려 나머지가 모두 `SKIPPED_AUTH_STOP` 이었습니다. 기록상(todo·로그·`state/account_check.tsv`) rf.conf 관리자로도 안 되던 서버(서버별 계정 없음)는 뒤로 미루고 차단기에 세지 않으며, 끝에 그런 서버와 서버별 계정 적는 방법을 보여 줍니다.
- **수정: cron 첫 실행에 새 랙이 목록 앞에 있으면 밤마다 3대씩만 처리하던 문제**: 카나리가 없을 때 앞 N대가 모두 AUTH_FAIL 이면 목록 뒤쪽에서 고르게 N대를 더 확인해 하나라도 접속되면 계속합니다(모두 실패면 예전처럼 멈춤, 시도 최대 2N대). 300대 중 앞 100대가 새 서버여도 하룻밤에 모두 확인.
- **수정: 생성 요청이 거부·끊기면 실패로 세지 않던 문제**: POST/PATCH 실패가 점검 상태 `NEED_CREATE` 로 남았습니다. 이제 `REJECTED`(끊김은 "만들어졌을 수 있음" 안내).
- **수정: cron 이 rf.conf 경고(권한·평문 비밀번호)를 버리던 문제**: cron 은 출력을 버리므로 준비 단계 경고를 로그에 남깁니다(종료 코드는 그대로).
- `bin/biostool`(os8) 다시 빌드: go1.27.5, 9355424 바이트, sha256 `b2569ee4f718198abf9417ff513807315fe0a6e6d103daa3295f7fa447b07fa2`. `bin/biostool_os6` 는 다시 빌드하지 않았습니다.
- 시험: 단위 시험 `account_hostadmin_test.go`(12개), 전체 시험·`-race`. 클라우드 mock 팜 — 19대(정상·공장 기본값·user1/user2 없음·권한·비밀번호 다름·포트 닫힘·무응답) cron → `-from` todo 생성(자동 7건) → 서버별 계정 2대 → 생성 → fix 로 1대 더; 새 서버 8대 추가 → `-from mgmt_account.log` 생성; 300대(앞 100대 공장 기본값, 생성 POST 끊김·500 섞음) 첫 cron 한 번에 완료 → 생성 340건 → 서버별 계정 100줄 일괄 → 생성 200건 → 다음 날 cron 정상 외는 고장 낸 서버뿐. 실제 장비는 확인하지 못했습니다.

### 수정 (계정 cron 점검 — 회귀·반복 시험에서 찾은 문제 6건) - 2026-12-19

- **첫 실행에 목록 맨 앞이 새 서버면 매일 멈추던 문제**(`account_cron.go`): 이전 정상 호스트(카나리)가 없는 첫 실행에서 맨 앞 N대가 1순위·rf.conf 계정이 모두 안 되면 웜업 차단 뒤 그 결과를 기록하지 않아, 다음 밤에도 같은 호스트로 다시 차단되고 카나리도 생기지 않아 계속 0대 처리였습니다. 이제 차단에 걸린 호스트는 `로그인실패`(오늘 날짜)로 기록해 다음 실행은 그다음 호스트로 확인합니다(공통 비밀번호가 틀렸어도 밤마다 N대에 1회씩만 시도).
- **계정 멤버 일부를 읽지 못하면 "없음" 으로 오판하던 문제**(`account.go`): 계정 컬렉션은 읽었지만 멤버 GET 이 끊기거나 실패하면 그 계정을 못 찾은 것을 `user2없음`(2순위 접속이면 `user1없음`)으로 기록해, fix 가 이미 있는 계정을 만들려다 409 로 실패를 반복했습니다. 이제 `확인불가`(계정 목록 일부를 읽지 못함)로 기록합니다.
- **`-cron -from` 실행이 user.txt 에서 뺀 호스트를 todo 에 되살리던 문제**: `-from` 실행은 지금 todo·보류 파일에 있던 호스트 + 이번 대상만 todo 에 씁니다.
- **hosts 항목이 없는 새 서버를 30일 뒤에야 다시 확인하던 문제**: 이름 해석 실패는 BMC 에 접속하지 않은 것이라 통신불가처럼 날짜를 넣지 않고 다음 실행에서 다시 확인합니다.
- **7만 대에서 중간 저장이 과부하를 내던 문제**: 상태 파일(7만 대 약 5MB)을 100대마다 fsync 하며 다시 쓰고, 그동안 잠금을 잡아 모든 워커가 멈췄습니다(빨리 끝나는 호스트 7만 대 기준 38초·CPU 161%). 이제 100대마다이되 최소 30초 간격, 사본으로 잠금 밖에서 저장합니다(같은 시험 0.6초).
- **kill -9 된 cron 의 잠금을 회수하지 못하던 문제**: 끝났지만 부모가 거두지 않은 좀비 프로세스의 PID 를 살아 있는 것으로 봐 다음 실행이 "이미 실행 중" 으로 건너뛰었습니다. 좀비는 살아 있지 않은 것으로 봅니다. 모두 웜업에서 끝난 실행의 로그 `동시 0~0` 은 `동시 1~1` 로 적습니다.
- `bin/biostool`(os8) 다시 빌드: go1.27.5, 9330848 바이트, sha256 `605628dfaf64674dfc2f7b07b6d737e31f4939884a4896dbada1152b73b21037`. `bin/biostool_os6` 는 쓰지 않아 다시 빌드하지 않았습니다.
- 시험: 클라우드 mock 회귀 — 49대(7건 확인), 170대(동시 5→30, 07:30 목표 전 완료), 새 서버 목록 앞·중간·끝 섞기, 첫 실행 맨 앞 새 서버, 서버 한 대 오류 10종(세션 끊김·user2 세션만 끊김·세션 지연·계정 목록 500·깨진 JSON·멤버 GET 끊김·목록 지연·ServiceRoot 503·무응답·포트 닫힘)에서 cron·fix 모두 멈춤 없음. 조치 단계 장애 9종(생성 500·끊김, 비밀번호·권한 PATCH 500·끊김·지연, 세 번째 세션부터 끊김 등)·user2 권한 설정 없음·rf.conf 없음·비대화식 실행·손상된 상태 파일·CRLF·중복·태그·이름 해석 실패·7만 대 규모·강제 종료 잠금·시간창 끝도 확인. 단위 시험 `TestCronFirstRunNewHostsFrontRecovers`, `TestClassifyPartialAccountList`, `TestCronFromListKeepsRemovedOut`, `TestCronNameErrorNotDated`, `TestPidAliveSelfAndMissing`.

### 수정 (계정 cron 점검·조치 — 클라우드 mock 시험에서 찾은 문제) - 2026-12-19

- **새 호스트로 인증 차단이 걸려 밤마다 멈추던 문제**(`account_cron.go`): 예정 호스트 앞쪽 N대(보통 새로 추가한 랙)가 1순위·rf.conf 계정이 모두 안 되면 웜업 차단이 걸리고, 그 결과를 기록하지 않아 다음 밤에도 같은 호스트로 다시 걸려 매일 0대 처리였습니다. 이제 이전에 정상이던 호스트(카나리, 기록하지 않음)로 먼저 비밀번호를 확인하고, 카나리가 접속되면 차단하지 않습니다. 첫 실행에서 차단되면 걸린 호스트 이름을 로그에 남깁니다.
- **`user.txt` 에서 뺀 호스트가 todo·조치에 계속 나오던 문제**: cron 은 지금 `user.txt` 호스트만 todo 에 쓰고, fix·verify -from 은 지금 todo·보류 파일에 있던 호스트만 다시 씁니다(상태 파일 행은 남김, D10).
- **제안 중지(#muted) 호스트를 확인할 수 없던 문제**: 수동 조치 안내의 `bash bios.sh access -from mgmt_account_todo.txt` 가 `#muted` 줄을 건너뛰어 "대상이 없습니다" 로 끝났습니다. 이제 `#muted` 줄도 읽고, `verify -from` 에서 정상으로 확인된 호스트는 상태 파일에 반영(제안 중지 해제·todo·보류에서 뺌)합니다.
- **제안 중지 뒤 보류 안내가 어긋나던 문제**: 제안 중지한 호스트를 보류 파일에서도 뺍니다(래퍼 "보류 N대 다시 제안" 뒤 "조치 대상 0대" 가 나오던 것).
- **비활성 계정을 비밀번호 다름으로 보던 문제**: 계정 목록에 `Enabled=false` 로 있는 user1·user2 는 `계정 비활성` 사유로 기록하고, fix 는 비밀번호를 바꾸지 않고 수동 조치로 남깁니다(user2 는 로그인 시도도 하지 않음). `Enabled` 필드가 없는 BMC 는 예전과 같습니다.
- **cron 이 rf.conf 없이 돌 때 알 수 없던 문제**: 로그에 `경고: rf.conf(2순위 계정)를 읽지 못함` 을 남기고, `-cron-line` 은 `-rf-conf`·`RF_TOOL_CONF` 로 바꾼 경로를 crontab 줄에 `RF_TOOL_CONF=` 로 넣습니다.
- **짧은 실행의 CPU % 가 튀던 문제**(예: 0초 실행 148.9%): 1초 미만 구간은 퍼센트를 계산하지 않습니다.
- 시험: `account_cloudfix_test.go`, 클라우드 mock 팜(49대·170대·6대)으로 cron 환경(`env -i`, `/bin/sh`) 실행. 실제 장비는 확인하지 못했습니다.
- `bin/biostool`(os8) 다시 빌드: go1.27.5, 9330848 바이트, sha256 `40febdad75beac3c9af600494c51a9bc63baeb85fafcba5473754899b07ca122`.
- `bin/biostool_os6` 는 **더 이상 쓰지 않아(사용자 결정, 2026-12-19) 다시 빌드하지 않았습니다** — 이 변경 이전 소스(9171f7b5)의 바이너리 그대로입니다.

### 추가 (공용 계정 2개 접근 확인 `bash bios.sh access` · 점검 끝 user2 로그인 확인) - 2026-12-18

설계·결정은 [docs/superpowers/plans/2026-12-18-account-verify.md](docs/superpowers/plans/2026-12-18-account-verify.md)(인터뷰 결정 포함), 사양은 [ACCOUNT_SPEC.md](ACCOUNT_SPEC.md) 8절.

- **`biostool account verify`**(`account_verify.go`, `account.go`): 서버마다 1순위 계정(user1)과 두 번째 계정(user2)으로 실제 로그인되는지 호스트당 1회씩 확인합니다(재시도 없음). 안 되는 서버를 목록으로 보여 준 뒤 `[y/N]`(기본 N)로 묻습니다 — user2 없음은 생성(`CREATED`), user2 있는데 로그인 실패는 1순위 계정으로 비밀번호를 `pass2.enc` 값으로 재설정(`PASS_RESET`, 비활성·잠금은 `RESET_FAIL`). 통신 오류는 `LOGIN_UNKNOWN` 으로 세고 재설정하지 않습니다. 결과 파일 `account_verify.tsv`·`account_result.tsv`(0600). `bios.conf` 에 `user2` 가 없으면 오류로 끝납니다. 쓰기 허용목록(`checkAccountPatchBody`)은 그대로입니다.
- **점검 끝 user2 로그인 확인**(`account_check.go`): `bash bios.sh`(TUI·`-plain`)·`check` 끝 계정 단계에 4단계가 붙어, `user2` 가 설정에 있으면 같은 로그인 확인 후 로그인이 안 되는 호스트에 재설정 질문(`[y/N]`)을 합니다. 기존 계정 생성 질문(`[Y/n]`)은 그대로입니다.
- **`bash bios.sh access`**(`account_verify.sh`, `bios.sh`): 래퍼. `user2`·`pass2.enc` 가 없으면 어느 파일인지 알려 주고 끝나며, `rf.conf` 가 없으면 경고만 합니다. `-dry-run`·`-no-prompt`·`-stdin-ok` 등 옵션은 그대로 전달합니다.
- 문서: README 2.12절 「계정 2개 접근 확인」(랩 mock 4대의 실제 실행 화면), 사용법.txt, ACCOUNT_SPEC.md 8절, ARCHITECTURE.md.
- 시험: 단위 시험(`account_verify_test.go`, `account_check_verify_test.go`) + 랩 mock 4대(정상·user2 없음·user2 비밀번호 다름·user1 거부) 실행: `-dry-run` 은 BMC 쓰기 0건, 빈 입력은 변화 없음, `y` 는 `CREATED`·`PASS_RESET` 후 재실행 시 user2 로그인 OK 3대, 결과 파일 권한 0600. 실제 장비는 확인하지 못했습니다.
- `bin/biostool`(os8) 다시 빌드: go1.26.5, 8585378 바이트, sha256 `8b6823fcfb415f5fcd21e9f0621a6349c296cb4b0ecb1dd2742b78a035d29264` (원격 TUI 수정 cecda705 와 합쳐 빌드).
- `bin/biostool_os6` 도 이번에는 함께 빌드: go1.20.14, 7184384 바이트, sha256 `51e495ec57e248a84d518ec5253d8ebb883a74f8d95e8fff404884f304f0589c`.

### 추가 (계정 cron 점검 · 조치 스크립트 · TUI 안 계정 단계) - 2026-12-18

설계·결정(D1~D14)은 [docs/superpowers/plans/2026-12-18-account-cron-fix.md](docs/superpowers/plans/2026-12-18-account-cron-fix.md), 사양은 [ACCOUNT_SPEC.md](ACCOUNT_SPEC.md) 9·10절

- **계정 추가 흐름 수정**(`account_check.go`, `account.go`): 관리자 ID 빈 입력은 바로 끝내지 않고 `user1 없는 호스트 N대를 건너뛸까요? [y/N]` 을 묻고 남은 케이스를 이어 갑니다. user2 권한 질문이 실패해도 user1 없는 호스트 단계·4단계는 계속합니다. 수동 입력으로 만든 호스트의 user2 가 "권한 미정" 으로 거부되던 결함(벤더를 모르는 상태에서 권한을 묻고 로그인 뒤 실제 벤더로 다시 정하던 키 불일치)을 권한 질문을 벤더 확인 뒤로 옮겨 고쳤습니다. **보고된 "user2 추가 후 끝남" 증상은 랩에서 그대로 재현되지 않았고**, 확인된 결함은 user2 권한 키 하나였습니다(흐름은 D13 으로 튼튼하게 고침).
- **TUI 안 계정 단계 · 재점검**(`account_prompt.go`·`account_prompt_tui.go`·`tui_view.go`·`tui_flow.go`): 질문 인터페이스 `acctPrompter`(터미널·TUI 두 구현, 가려진 비밀번호 입력 `InputSecret`)로 계정 질문·목록·진행을 TUI 화면 안에서 합니다. 만들거나 바꾼 호스트 전부(user2 만 만든 호스트 포함)를 TUI 안에서 재점검해 결과 탭에 합치고, 원래 결과 폴더 파일을 합친 결과로 갱신하며 이전 파일은 `*_before.*` 로 보관합니다. TUI 가 닫힌 뒤 `결과 저장:`·`계정 결과:` 경로를 찍습니다.
- **cron 점검 `account verify -cron`**(`account_cron.go`, `account_state.go`, `account_load_linux.go`·`account_load_other.go`, `account_verify.sh`): 00~08시 월 1회 주기 읽기 전용 점검(BMC 쓰기·질문·표준입력 0). 상태 파일 `state/account_check.tsv`, 점검 예정 = 없음 또는 마지막 확인 날짜 30일 이상 전, 동시 5~30 자동·07:55 이후 새 시작 없음·`미완료 N대`·잠금·인증 차단, 로그 `mgmt_account.log`(요약·**CPU·메모리 부하 평균·최대**·정상 외 호스트 줄)·조치 필요 `mgmt_account_todo.txt`. `bash bios.sh access -cron-line` 이 crontab 줄만 출력합니다.
- **조치 스크립트**(`account_fix.go`, `account_fix_crontab.sh`, `bios.sh fix`): todo·보류 로그(`mgmt_account_hold.txt`)를 케이스 1~5 로 나눠 한 번에 조치하고 결과표를 보여 줍니다. user1 비밀번호 재설정은 따로 묻고 N 이면 보류, 다음 실행에서 다시 제안합니다. 성공은 다시 확인 OK 일 때만, 실패 대상만 재조치, 같은 호스트 2회 실패면 "더 이상 묻지 않을까요?" → 수동 조치 방법 출력 + `#muted`(다음 cron 점검에서 정상이면 자동 해제). 쓰기 본문은 기존 허용 목록만 씁니다.
- 문서: README 2.12절 「계정 추가 흐름 변경」·「cron 으로 매일 점검」·「조치 스크립트」(랩 mock 의 실제 실행 화면), 사용법.txt, ACCOUNT_SPEC.md 9·10절, ARCHITECTURE.md(새 파일·흐름).
- 시험: 단위 시험 + 랩 종단 확인(mock): ① TUI 혼합 케이스(A user2 없음 + B user1 없음, `rf.conf` 없음)를 pty 로 — 계정 질문이 TUI 안에서 나오고 B 에 user1·user2 가 `CREATED`, 2대 재점검(오류 0), 닫은 뒤 `결과 저장:`·`계정 결과:` 줄, `*_before` 파일 생성 ② mock 200대(10% 포트 닫음)에 `account_verify.sh -cron`: 예정 200 / 완료 200 / 정상 외 55 / 미완료 0, 약 30초, CPU 평균 1.6%·메모리 18MB, 같은 날 다시 실행하면 통신불가 20대만 ③ `bash bios.sh fix`: 케이스별 묶음·결과표, user1 재설정 N → 보류 파일, 재실행 시 보류 제안, 로그인 거부 시험 장비 5대가 2번 실패 → 제안 중지 질문 → 수동 조치 방법·`#muted`, 이후 `조치할 호스트가 없습니다`. 비밀번호 문자열은 log·todo·상태·결과 파일 어디에도 없었습니다. 실장비 미확인.
- `bin/biostool`(os8) 다시 빌드: go1.26.5, 8818850 바이트, sha256 `690a82e7d035e0afa0effe4fefaa9849597bac21eab27a530036b0d674cf91c8`.
- `bin/biostool_os6` 도 함께 빌드: go1.20.14, 7409664 바이트, sha256 `d76cd35e040c65e6fdee6303eaabcc92fb4056a6bb7e757fec10c97759b0bf55`.

### 변경 (user2 권한 질문) - 2026-11-12

- **`user2` 권한이 설정에 없으면 계정 생성 때 묻습니다**(`account_role_ask.go`, `conf.go`, `account.go` `roleFor`, `account_check.go`, `account_ucsm.go`): `bios.conf` 에 `user2` 만 있고 호스트 벤더에 맞는 `user2_role_<벤더>` 도 `user2_role` 도 없으면 확인 질문 앞에서 `1 Administrator` / `2 Operator` / `3 직접 입력`을 묻습니다. 벤더마다 한 번만 묻고(벤더·호스트 수 표시) 같은 실행의 같은 벤더에 그 답을 씁니다. 답은 `bios.conf` 에 쓰지 않습니다. 설정이 있으면 해석 순서(벤더별 → `user2_role`)도 동작도 그대로입니다.
  - 답은 설정 값과 같은 칸(`Role`)에 들어가 같은 생성 경로를 지납니다. 직접 입력은 설정과 같은 검증(`Administrator` / `Operator` / `ReadOnly`, RoleId 별칭 허용)을 하고 그 밖의 값은 다시 묻습니다(계정 쓰기 관문이 다른 권한은 보내지 않음). 질문으로 고른 권한은 이미 있는 user2 의 권한을 바꾸지 않습니다.
  - 터미널이 아니거나 `-no-prompt` 면 만들지 않고 `user2_role_<벤더>` / `user2_role` 을 적으라는 오류로 끝납니다. 권한이 비어 있는 계정은 쓰기 단계(`createOne`·`ucsmCreateOne`)에서도 거부합니다.
  - 호환성: `user2` 만 있고 권한이 없는 `bios.conf` 가 더는 `parseConf` 오류가 아닙니다(예전에는 모든 명령이 시작 전에 실패). 해당 시험(`TestParseConfErrors`, `TestParseConfUser2VendorRoles`)의 “권한 필수” 기대를 “오류 아님”으로 바꿨습니다.
  - 시험: `account_role_ask_test.go`(권한 해석·1/2/3 선택·빈 입력 재질문·벤더별 기억·비대화형·빈 권한 거부·점검 끝 제안 전체 흐름), 랩 pty + mockbmc 로 선택 2·3(ReadOnly)·거절 후 1·설정 있음(질문 없음)·비대화형을 확인했습니다.
  - `bin/biostool`(os8) 다시 빌드: go1.26.5, 8339618 바이트, sha256 `1cdcb59bf2218580016c46eb85db63734a2fa9de26f45c1755153c81f8e58c19`. os6 바이너리는 다시 빌드하지 않았습니다(2026-11-04 이후 os6 빌드 중단).

### 추가·변경 (대표서버 자동 지정 · 대표서버 기준 맞추기 · 프로파일 추가) - 2026-11-17

설계·결정은 [수정계획서_대표서버_기준맞추기.md](수정계획서_대표서버_기준맞추기.md)(인터뷰 확정 사항 포함).

- **대표서버 자동 지정**(`autoref.go`, `unified.go` `compareRef.Auto`): 기준 메뉴 **1번**이 `대표서버 자동 지정`입니다(기존 메뉴는 2번부터: 2 비교서버 hostname 입력, 3.. refs JSON, 마지막 diff.txt). 읽기에 성공한 스냅샷을 태그+모델(태그가 없으면 모델) 묶음으로 나누고 묶음마다 1대를 고릅니다 — 다수결(묶음에서 가장 흔한 값과 가장 많이 일치하는 서버, 동점이면 다수 BIOS 버전 → 프로파일 OK → 입력 순서). 이미 읽은 값만 쓰므로 **추가 접속은 없습니다**. 대표 자신은 `REFERENCE`, 대표 1대뿐인 묶음도 `REFERENCE` 로만 나옵니다. 선정 결과는 안내 줄과 결과 폴더 `compare_refs.tsv`(묶음·대표·대수·BIOS 버전·선정 사유)에 남고, 비교 화면에서 **`c` 키로 묶음별 대표를 다시 고를 수 있습니다**. 비대화형(`-plain`)에는 자동 지정 플래그를 넣지 않았습니다(`-ref`·`-ref-json`·`-diff` 는 지금처럼 메뉴를 건너뜀). `x`(모델이 다른 참고 CSV)는 자동 지정에서는 켜지지 않습니다.
- **수정 방법 3종, 1번 = 대표서버 기준으로 맞추기**(`setalign.go`, `tui_flow.go` `alignStep`, `tui_view.go` `ChooseMulti`): `e` 의 수정 방법이 1 대표서버 기준으로 맞추기 · 2 점검 결과 기준 수정 · 3 BIOS 값 직접 입력 입니다. 맞추기는 태그·모델 묶음별로 대표와 값이 다른 속성만 체크 목록에 보여 주고(처음에는 모두 해제), 체크한 것만 계획에 넣어 **기존 쓰기 경로(`applySetPlan` → `runHost`)** 로 적용합니다. 대표에만 있고 대상에 없는 속성은 강제로 넣지 않고 `[-] (제외: 대표서버에만 있음…)` 로 사유와 함께 제외하며, 보호 속성·고유값은 목록에서 고를 수 없습니다. 대표와 BIOS 버전이 다른 서버는 경고를 붙여 고를 수 있게 하되 기본은 해제입니다. 이 메뉴는 `allcheck_set` 과 무관하게 동작합니다(메뉴 선택 · 체크 · 확인 2번이 명시적 동의). 아무것도 체크하지 않거나 확인에서 n 이면 쓰기는 0회입니다.
- **프로파일 설정 행 추가**(`profile_add.go`, `tui_profadd.go`, `profile_add_cmd.go`, `main.go`, `bios.sh`): `[프로파일 점검]` 화면의 **`p` 키**와 CLI `bash bios.sh profile add`(= `biostool profile add`) 가 프로파일 TSV 의 `[redfish]` 구역 끝에 **모델 지정 행**을 더합니다. 범위는 `-tag`(그 태그 서버가 보고한 모델마다 같은 행, 읽기 전용 1회 접속 또는 `-from-dump`) 또는 `-model "벤더/모델"`(접속 안 함). `-set "속성=값"` 또는 `"std_name:속성=값"`(여러 번). **`verified` 는 항상 `N`**(쓰기 허가 `Y` 는 사람이 파일에서 직접), 보호 속성은 거절, 그 모델에 없는 속성은 그 모델만 건너뜀. 같은 행이 같은 값이면 `이미 있음`, 다른 값이면 충돌 — TUI 는 덮어쓸지 묻고 CLI 는 `-force` 가 없으면 **아무것도 쓰지 않고 종료코드 1** 입니다. 쓰기 전 `<이름>.tsv.bak.<일시>` 백업 + 결과 재검증 + 임시 파일 rename. 모델 지정 행이 생기면 그 std_name 의 `*` 행은 그 모델에 더 쓰이지 않습니다(미리보기에 안내). `-dry-run` 은 미리보기만 합니다.
- **고유값 비교 제외**(`protect.go` `uniqueAttrs`·`looksUnique`, `allcheck.go`): 서버마다 달라야 하는 고유값(서비스태그·시리얼·MAC 주소·IP 등 네트워크 주소·iSCSI/NVMe-oF 식별자·서버 이름 등 — `*SerialNum*`·`*Duid*`·`*ChipId*`·`*HostId*`·`*Wwn*`·`*Guid*`·`Http*Ip` 변형 포함, `*Uuid*` 이름은 성능 속성과 겹쳐 값 모양으로만 거름)은 **`ignore_attrs.txt` 가 있어도 비교에서 항상 제외**하고, 값이 MAC·UUID·IP·`iqn.`/`nqn.` 모양이면 이름과 무관하게 제외합니다(**양쪽 값이 모두** 그 모양일 때만, 한쪽에만 있는 속성은 있는 쪽 값으로; 이름이 `Version`·`Revision`·`Firmware`·`…Ver` 면 `4.1.4.54` 같은 4칸 숫자를 IP 로 보지 않음). 이름 목록은 서버 고유 **식별자**만 담아 설정 보호 목록보다 좁습니다 — iSCSI·PXE·VLAN·DHCP·IPv4 켜고 끄기(`IscsiDev1EnDis`·`PxeDev1VlanEnDis`·`Dhcpv4`·`IPv4PXESupport` 등)는 설정은 보호 속성으로 막히지만 비교에는 다시 나옵니다. 제외된 수는 `ignored` 로만 남습니다. 속성 이름이 고유값인데 이전에는 파일 목록에서 빠져 difference 로 보이던 것들이 사라집니다.
  - **이전 결과와 difference 건수를 비교할 때 주의**: 같은 장비·같은 설정이라도 이 변경 뒤의 `compare_*` CSV 는 difference 건수가 줄어들 수 있습니다(고유값 제외). 건수 차이가 곧 설정 변화는 아닙니다.
  - 제외도 보호도 아닌 장비별 정보성 속성(`DimmInfo*`, `FirmwareVersion*`, `Proc*Id`, `SystemBiosVersion` 등)은 운영 판단이라 목록에 넣지 않았고, `ignore_attrs.txt.example` 에 주석으로 후보만 적었습니다.
- **`test.sh`**: mock BMC 8대(127.0.0.1:18441~18448). 18448 은 gold 태그의 변형 R660 로 `testdata/dell-r660` 사본(`.testenv/trees/dell-r660-b`, `testdata/` 는 그대로)에서 속성 3개 값이 다르고 1개가 빠졌으며 고유값 모양(`NvdimmSerialNum0`)·서비스태그가 다릅니다. `--check` 가 18448 의 difference 3건과 고유값 제외를 확인합니다.
- 시험: `autoref_test.go`·`setalign_test.go`·`profile_add_test.go` 와 `protect_test.go`·`tui_test.go`·`tui_flow_test.go` 갱신(메뉴 번호). 랩 go1.26.5 `gofmt -l`(빈 출력)·`go vet ./...`·`go test ./...` 통과, `bash test.sh --check` 통과, `profile add` CLI 를 임시 프로파일 폴더에서 확인(추가·dry-run·이미 있음·충돌 종료코드 1·`-force`·보호 속성 거절). **TUI 키 시나리오(`c`·`e`→맞추기·`p`)는 사람이 직접 확인해야 하며 이 기록에는 포함하지 않았습니다.** 실장비는 확인하지 않았습니다(mock 만).
- `bin/biostool`(os8) 다시 빌드(`CGO_ENABLED=0 go build -trimpath -ldflags "-s -w"`, go1.26.5): 8532130 바이트, sha256 `5f3a99f0a66b8a2fa8168aa9dd2c4b925c3097b0c3e9d97677c6bea1922a14d3`(바이너리 표 참고). **같은 패키지에서 함께 컴파일되는 다른 작업(계정 생성 user2 권한 질문 등 아직 커밋되지 않은 변경)도 이 바이너리에 포함되어 있으므로 위 `user2` 항목의 sha256 은 이 값으로 대체됩니다.** os6 바이너리는 다시 빌드하지 않았습니다.

### 추가
- **호스트 태그**(`user.txt` 두 번째 칸): `호스트명` 또는 `호스트명 태그`(공백/탭, 태그는 한 단어, 3칸 이상은 오류, 중복 호스트는 처음 줄). 태그가 있는 호스트는 벤더·BMC 모델과 상관없이 태그끼리만 묶여 결과·TUI 에서 최상위 탭 “태그” 아래 태그별 하위 탭으로 나오고(합치지 않음), 태그 없는 호스트는 기존 벤더 → BMC 모델 탭입니다. CSV 는 `*_wide_hosts_tag_<태그>.csv`·`*_wide_attrs_tag_<태그>.csv`(한글 유지, 못 쓰는 글자 `_`, 겹치면 `_2`), `summary`·`long` CSV 는 태그가 있을 때만 끝에 `호스트태그` 열을 붙입니다. `retry.txt`·`merged_retry.txt` 는 태그를 유지하고 `-targets`·`-ref` 에는 태그가 없습니다.
  - **전체비교 태그 모드**(대상 중 태그가 하나라도 있을 때): `diff.txt` 두 번째 칸 = 태그. 태그 대상은 같은 태그의 기준만, 태그 없는 대상은 태그 없는 기준만 쓰고 모델 키는 여전히 같아야 합니다(BIOS 버전 우선 규칙 그대로). 기준이 없거나 모델이 다르면 `NO_REFERENCE`(N/A, 설정 제외) + 특이사항 `태그 <태그> 의 기준이 <diff.txt|비교서버 입력> 에 없음` / `태그 <태그> 기준과 모델이 다름 (대상 모델 키 <키>)`. TUI 비교서버 직접 입력은 한 줄에 `호스트명 태그`(쉼표·세미콜론도 구분). refs JSON 은 기준 한 대를 모든 대상에 쓰며 태그를 무시합니다. 모델이 다른 대상끼리 비교는 그 태그의 읽을 수 있는 기준이 정확히 1대일 때 태그마다 `[태그 X]` 안내 후 x 키로 `compare_xmodel_<태그>_<A>_vs_<B>.csv` 를 씁니다(`-auto` 는 만들지 않음). TUI·`bios.sh` CLI·`all_bios_check.sh`(`-diff`)·`-auto`/`-auto-check` 모두 적용. `user.txt.example`·`diff.txt.example`·README·사용법.txt 에 설명 추가.

### 변경 (TUI 조작감)

- **키 규칙**: Esc = 한 단계 뒤로, Ctrl+X = 작업 취소. 여러 줄 입력(대상·비교서버·BIOS 값 붙여넣기)은 **빈 줄에서 Enter 로 완료**(Ctrl+D 도 가능, 붙여넣는 도중의 빈 줄은 완료가 아님 — 터미널의 bracketed paste 사용). 입력이 있을 때 Esc 는 한 번 더 눌러야 버립니다.
- **입력 유지**: 대상 입력 오류(칸 3개 이상 등)·Cisco(XML) 취소·프로파일에서 뒤로 가도 앞에서 넣은 줄이 그대로 채워져 나옵니다. BIOS 값 직접 입력 오류도 같음.
- **입력 칸 제목은 짧게, 형식·예시는 회색 안내 줄**로 옮겼습니다.
- **미리보기·설정 결과 같은 글 화면은 Enter 로도 닫힙니다.**
- **모델이 다른 대상 비교의 y/N 질문을 없앴습니다.** 비교 직후 안내 줄로 알려 주고 `x` 키를 누를 때만 `compare_xmodel_*` CSV 를 만듭니다(태그마다).
- **벤더가 하나뿐이면 Enter 없이 ←→ 로 태그·관리망 이동**, 재비교(`r`)·재점검 뒤에도 보던 벤더·태그·보기 필터를 유지합니다.
- **화면 가독성**: 맨 위 단계 줄(대상 › 프로파일 › 조회 › 결과 › 수정), 키 안내를 [이동]/[보기]/[작업] 묶음과 키 강조로 정리, 본문과 안내 사이 구분선, `[질문]`·`[입력]`·`[안내]`·`[!]` 표시.
- 시험용 `test.sh`(랩에서 `bash test.sh` — mock BMC 7대·태그 예제로 TUI 시험, `--check`·`--clean`).

### 변경 (호환성)

- **`diff.txt` 모델 메모와 `DIFF_TXT_MODEL_MISMATCH` 경고를 없앴습니다.** `user.txt` 에 태그가 없으면 `diff.txt` 의 두 번째 칸 이후는 무시하므로(옛 모델 메모가 남아 있어도 그대로 동작) 기존 파일은 영향이 없습니다. `user.txt` 에 태그를 쓰면 `diff.txt` 두 번째 칸은 반드시 태그여야 하고(옛 모델 메모는 지울 것) 칸이 3개 이상이면 오류입니다.


- **모델이 다른 대상끼리 비교**(`xmodel.go`, `tui_flow.go` `xmodelStep`): TUI 전체 설정 비교에서 기준(비교서버 1대 또는 refs JSON)과 모델이 다른 대상이 있으면 “모델이 달라도 비교할까요? (y/N)” 를 묻습니다(`diff.txt`·비교서버 여러 대·`-auto`/`-auto-check` 는 묻지 않음 = N). y 면 기존 비교 결과(모델이 다른 대상은 `NO_REFERENCE`)는 그대로 두고, 대상 모델마다 기준과 Attribute 이름 합집합을 비교해 `results/<일시>/compare_xmodel_<A모델>_vs_<B모델>.csv`(`Attribute | 판정 | 기준값 | 대상 관리망 IP 별 값`)를 쓰고 안내 줄에 판정별 개수를 보입니다. 판정은 `같음`/`다름`/`<A모델>에만`/`<B모델>에만`. 내장 보호 목록·`protect_attrs`·`ignore_attrs.txt`·`exclude_attrs` 는 제외하고 개수만 셉니다. 비교만 하며 설정 계획에는 넣지 않습니다.
- **두 번째 계정(user2) 벤더별 권한**(`conf.go`, `account.go` `updateRole`, `account_check.go`, `account_gate.go` `roleCandidates`, `redfish.go` `AllowAccountRoleTarget`): `bios.conf` 에 `user2_role_<벤더>`(dell hpe lenovo supermicro cisco cray, 값 Administrator|Operator|ReadOnly, 모르는 벤더·값은 conf 오류)를 두면 장비 벤더에 맞는 권한으로 user2 를 만듭니다. 없으면 `user2_role`(user2 를 쓰면 여전히 필수). ID·`pass2.enc` 는 하나 그대로. 점검 끝 생성(2순위·user2 만 없음·AUTH_FAIL 수동)·`bash bios.sh account`·UCSM 모두 적용.
  - **이미 있는 user2 의 권한이 다르면 권한만 변경**(`NEED_ROLE_UPDATE` → `ROLE_UPDATED`): user2 슬롯만, 현재·목표 RoleId 모두 허용 범위일 때만, 본문은 정확히 `{"RoleId": R}` 만 허용(그 멤버 전용 게이트), 다시 읽어 확인하고 틀리면 원래 권한으로 되돌림(`ROLE_UPDATE_FAIL`/`ROLLBACK_FAILED`). 비밀번호·Enabled·Locked 는 건드리지 않음. `-dry-run` 은 `WOULD_ROLE_UPDATE`. UCSM(사용자당 여러 역할)·HPE iLO4(Oem 권한)는 바꾸지 않고 `SKIP_EXISTS` 사유로 안내.
  - 확인 질문·대상 목록·보고 줄에 호스트별 실제 권한(`ops1(Administrator)`, `권한 변경 Operator → Administrator`), `account_result.tsv` 끝에 `role` 열 추가(기존 열 순서 그대로).
- **점검 끝 계정 생성 확대**(`account_check.go` `manualCreate`·`probeUser2`, `account.go` `acctEnv.admin`, `account_input.go` `readAdminPassword`):
  - **AUTH_FAIL 호스트**(1순위 거부 + 벤더에 맞는 `rf.conf` 계정도 거부·없음·벤더 미식별): 목록(hostname·IP·벤더·사유)을 보인 뒤 관리자 ID 와 비밀번호(숨김 입력, 붙여넣기 거부, 저장·출력 안 함)를 직접 입력받아, 호스트마다 로그인 1번으로 1순위 계정·user2 중 **없는 것만** 만듭니다(있는 것은 건너뜀). 그래도 실패한 호스트는 다시 나열하고 다른 ID 를 넣거나 빈 입력으로 끝냅니다(최대 3번). 다른 벤더의 `rf.conf` 계정은 시도하지 않습니다(잠금 방지). 웜업 차단(처음 10대 순차, 절반 이상 실패면 중단) 그대로.
  - **1순위로 로그인되지만 user2 가 없는 호스트**(bios.conf 에 user2 가 있을 때): 점검 세션에서 계정 목록을 읽어(읽기 전용 GET, 호스트당 계정 수+2건, 최대 64) 없으면 1순위 계정으로 로그인해 user2 만 만듭니다. 목록 `account_user2_targets.txt`. `-auto`/`-auto-check`·재점검에서는 확인하지 않습니다.
  - 2순위 대상과 user2 대상은 한 번의 [Y/n] 으로 묻고, 수동 입력 단계는 그다음입니다. 1순위 계정을 만든 호스트(수동 입력으로 만든 호스트 포함)만 자동 재점검. `-dry-run` 은 계획만(수동 단계 없음), `-no-prompt`·터미널 아님은 목록만.
- **수정 단계 “BIOS 값 직접 입력”**(`setdirect.go`, `tui_flow.go` `editStep`·`directStep`): 결과 보기에서 `e` 를 누르면 “점검 결과 기준 수정”(기존) / “BIOS 값 직접 입력” 을 고릅니다. 직접 입력은 프로파일과 관계없이 `<Redfish 속성 이름><공백 또는 탭><설정값>` 을 한 줄에 하나씩 붙여 넣고 Ctrl+D 로 끝내면(빈 줄·`#` 줄 무시, 속성 이름 대소문자 무시) 이번에 점검한 Redfish 호스트 전부에 대해 항목별로 판단합니다.
  - 건너뜀(그 항목만, 남은 항목이 없으면 그 호스트만): 보호 속성(`protect.go` + `protect_attrs`, 항상), 그 호스트에 없는 속성(“미지원 속성”), 제외 목록, 현재값 형식과 맞지 않는 값, **이미 같은 값**. Cisco XML 호스트·점검 오류 호스트는 통째로 건너뜀. 나머지는 진행합니다.
  - “직접 입력 미리보기”(`현재값 -> 변경값 (수정대상)` / `(건너뜀: 사유)`) 뒤 “위 수정대상을 적용할까요?”, 남의 Pending 질문은 기존과 같습니다. 적용은 기존 설정 경로(`applySetPlan` → `runHost` → `send`, Dell Job·중복 BMC·AUTH_FAIL 중단 포함)를 그대로 탑니다. 레지스트리의 허용값·ReadOnly·정수 범위는 적용 때 다시 확인해 맞지 않는 항목만 `INVALID_VALUE`/`SKIPPED_READONLY` 로 빼고 나머지는 보냅니다(값은 레지스트리 표기로 보냄). Pending 까지만, 재부팅 없음.
  - 적용 뒤 자동 재점검 후 “직접 입력 확인” 화면에 호스트별로 입력한 속성의 현재값·Pending 을 보입니다.
- **설정 뒤 자동 재점검**(`tui_flow.go` `recheckHosts`, `setOutcome.Tried`): 수정 단계에서 설정(PATCH)을 보낸 호스트만 묻지 않고 다시 점검해 프로파일 점검 화면에 바꿔 끼웁니다(보통 `PENDING_OK`). 결과는 `results/<일시>/recheck/<일시>/` 와 합친 CSV `profile_merged_*`. 전체 설정 비교 결과는 비우고 다음 Tab 에 다시 비교합니다. 재점검이 끝나면 같은 세션에서 다시 `e` 로 수정할 수 있습니다(재점검하지 못한 호스트가 있으면 그때만 막음). 처음 결과 폴더의 `result.tsv`·`retry.txt` 는 설정 전 기록으로 그대로 둡니다.
- **Cisco XML 혼합 대상**(`xmlhost.go`, `resolve.go` `classifyTargets`): hostname(`-m`·포트를 뗀 이름)이 `bios.conf` 의 `xml_host_prefix`(기본 `c`, 쉼표로 여러 개, 대소문자 무시, 비우면 이름 기준 XML 끔)로 시작하는 대상은 Redfish 대신 UCSM/CIMC XML API 로 점검합니다(`aaaLogin`·`configResolveClass`·`aaaLogout` 만, 읽기 전용). 접속 주소는 `hostname-m`. IP 대상은 `-user` 면 Redfish, **`-user-xml <파일>`** 이면 Cisco(XML). `bios.sh` 도움말·`-auto` 도 `-user-xml` 을 받습니다.
- **TUI**: 대상에 IP 가 있으면 Cisco(XML) 대상 파일/붙여넣기를 따로 묻습니다(`targets-xml-file`·`targets-xml-paste` 단계, 안내 “Cisco 장비는 XML 로 점검”). hostname 만 있으면 접두어로 자동 분류되므로 묻지 않고, `xml_host_prefix` 가 비면 hostname 도 묻습니다.
- **서버 선택**: XML 응답에 서버가 1대면 그 호스트, 여러 대면 서비스 프로파일(`lsServer`) 이름이 hostname 과 같은 서버를 고릅니다. 같은 것이 없으면 모든 서버를 `<호스트>/<서버 dn>` 으로 나열하고 비고에 `[XML SP=...]` 를 남깁니다.
- **폴백**: XML 로그인 전에 실패하면(연결 실패·타임아웃·XML 아닌 응답·HTTP 오류) 그 호스트만 Redfish 로 1번 다시 점검하고 비고에 `XML 실패 → Redfish` 를 남깁니다. `AUTH_FAIL` 은 계정 잠금 방지를 위해 다시 시도하지 않습니다.
- **XML 호스트는 점검만**: 전체비교는 `[N/A]` + 비고 `XML 대상 — 비교 제외(읽기 전용)`(내부 상태 `XML_READONLY`, 화면에서 회색), 수정(설정) 계획에서도 제외합니다.
- **mock**: `cmd/mockucsm` + `internal/mockucsm`(UCSM XML API mock, `aaaLogin`·`configResolveClass`·`aaaLogout` 만 응답). `testcase/demo_env.sh` 에 c101(XML 단일)·c201/c202(도메인, 서비스 프로파일 이름으로 선택)·c301(XML 실패 → Redfish)과 `user_xml.txt` 추가. 빌드 완료 `bin/mockucsm`(`_os6`) 커밋.
- **`trs.sh` / `biostool trs`**(`trs.go`): BMC 접속 장애(403 등) 트러블슈팅. `user.txt` 의 관리망 IP(또는 `-targets`)로 TCP/TLS → 비인증 ServiceRoot(403 이면 User-Agent·Accept·슬래시 변형 비교) → 인증(Basic 1회 + 세션 생성 1회, 401 이면 잠금 방지로 중단, 필요 시 rf.conf 2순위 계정 1회 비교) → 인증 후 읽기(Systems·Bios·Managers·NetworkProtocol·내 계정 상태) → 403 경로의 헤더·인증 방식 변형 비교를 하고 원인 추정(`trsDiagnose`)을 출력합니다. 단계별 상태 코드·응답 헤더·Redfish 오류 MessageId 를 그대로 싣고 `results/<일시>_trs/<호스트>.txt` 로 저장합니다(비밀번호·토큰 없음). 읽기 전용(GET/HEAD/OPTIONS + 이번 실행의 세션 생성·삭제). **bios.sh 방식 재현**: 마지막 단계에서 실제 Client 로 bios.sh 와 같은 조회(ServiceRoot `/redfish/v1` → Systems → System → Bios → Settings → 속성 레지스트리)를 해 보고, 실패하면 기본 User-Agent·연결 재사용·끝 슬래시 없는 경로(리다이렉트)·8MB 초과 여부로 원인을 가립니다(trs 는 정상인데 bios.sh 만 HTTP_ERROR 인 경우용). **4xx 전반 대응**: 비인증 ServiceRoot·인증 후 읽기에서 나온 모든 4xx 를 코드별(400~451) 설명·점검 방법과 해당 경로로 정리하고, 4xx 가 난 경로(405 는 OPTIONS Allow 포함)와 세션 생성이 400/405/406/411/415 등일 때는 Accept·OData-Version·Content-Type·User-Agent·슬래시를 바꿔 어떤 모양이 통과하는지 비교합니다(세션 생성 변형이 성공하면 그 세션을 이어 쓰고 끝에 삭제).
- **`bios.sh` 기능별 명령**: `bash bios.sh <명령> [옵션...]` 으로 지금까지의 기능을 한 진입점에서 실행합니다 — `account`(계정 생성 = `account_create.sh`), `passwd`(1순위 비밀번호 변경 = `biostool account change`), `trs`, `dump`(`xml.sh`), `export`(`bios_export.sh`), `ucsm`(`ucsm_check.sh`), `check`(옛 점검: `-retry-from`·`-dry-run`), `allcheck`, `encrypt`, `update`. 각 래퍼를 그대로 실행하므로 옵션·경로 규칙은 기존과 같습니다(`bash bios.sh <명령> -h`). 명령 없이 실행하면 이전과 같은 TUI/평문 점검입니다.
- **`bios.sh` 점검 끝 계정 생성 질문**(`tui_flow.go` `runAll`, `unified_cmd.go`): `bios_check.sh`(옛 check)에만 있던 기능을 `bios.sh`(TUI·`-plain`)에도 넣었습니다. 1순위 계정(`bios.conf` user)이 거부되어 2순위(`rf.conf`) 계정으로 점검한 호스트가 있으면 TUI 를 닫은 뒤(평문은 결과 뒤) "계정을 만들까요? [Y/n]" 을 묻습니다(빈 입력 = Y, 터미널 입력일 때만, 점검 중 눌러 둔 Enter 는 버림). `-auto`/`-auto-check` 는 묻지 않습니다.
- **두 번째 공용 계정**(`bios.conf` `user2`·`user2_role`·`pass2_file`): 권한이 다른 공용 계정을 하나 더 만들 수 있습니다. `user2_role` 은 `Administrator`/`Operator`/`ReadOnly`(user2 를 쓰면 필수, user 와 같은 id 불가), 비밀번호는 **`bash encrypt.sh 2`** 로 `pass2.enc`(같은 `key.bin`) 에 저장합니다. 점검 접속에는 쓰지 않고 계정 생성(`bash bios.sh account`, 점검 끝 질문)에서만 씁니다.
  - 점검 단계는 두 번째 계정으로 로그인해 보지 않고(인증 실패 기록 방지) 계정 목록에서 이름만 확인합니다: 있으면 `PRESENT`, 없으면 생성 대상. 1순위 계정이 있는 호스트도 두 번째 계정이 없으면 대상입니다.
  - 생성은 호스트마다 2순위(admin) 로그인 1회로 두 계정을 차례로 만들고(빈 슬롯은 계정마다 다시 읽어 서로 다른 슬롯), 각각 새 계정으로 로그인해 검증하고 실패한 계정만 롤백합니다.
  - 권한별 RoleId 후보: Operator → `Operator`/`operator`/`user`(Cisco CIMC), ReadOnly → `ReadOnly`/`readonly`/`read-only`. BMC 의 Roles 에서 맞는 이름을 먼저 고릅니다. HPE iLO4(Oem 권한)는 Operator = 로그인·원격 콘솔·가상 미디어·전원, ReadOnly = 로그인만. UCSM 은 `admin`/`operations`/`read-only`.
  - 안전장치(`account_gate.go`, `ucsmxml` gate): 허용 RoleId 를 위 후보로 넓혔습니다(관리자보다 낮은 표준 역할만 추가, 사용자 정의 역할·그 밖의 값은 계속 거부). UCSM 생성 역할도 `admin`·`operations`·`read-only` 만.
  - `account_result.tsv` 맨 끝에 `account` 열(작업한 계정 id) 추가 — 기존 열 순서(result 는 7번째)는 그대로. 요약에서 두 번째 계정은 `호스트(계정)` 로 표시. `.gitignore`·`update.sh` KEEP 에 `pass2.enc` 추가.
- **`update.sh`**(설치 폴더 갱신): `bash update.sh [ZIP|폴더]` 로 `/tmp` 의 가장 최근 redfish ZIP(`lib.sh`+`bios_check.sh` 가 든 것만 고르고 다른 ZIP 은 건너뜀. 또는 지정한 ZIP·압축 푼 폴더)을 풀어 고정 설치 폴더 `/root/server_vm_python/redhfish/V2` 를 갱신합니다. `bios.conf`·`pass.enc`·`key.bin`·`user.txt`·`diff.txt`·`ignore_attrs.txt`·`refs/`·`results/`·`dumps/` 는 그대로 두고 나머지 항목만 바꿉니다. 바꾸기 전 `results/`·`dumps/` 를 뺀 전체를 `../backup/V2_<일시>.tgz` 로 백업합니다. `profiles/` 는 파일별로, 현장에서 고치지 않은 파일만 새 버전으로 바꾸고 고친 파일(`verified=Y` 등)은 두고 새 버전을 `<이름>.new` 로 둡니다(판단 기준 `.update_profiles.sha`, 첫 업데이트는 새 버전과 다르면 모두 고친 것으로 봄). 새 버전에 없는 기존 항목은 지우지 않고 알려 주고, `bios.conf` 에 없는 새 설정 키도 알려 줍니다.

### 변경 (사용성)
- **결과 화면 태그 이동 안내**: 키는 그대로(Tab = 화면 전환, ←→ = 벤더, Enter 후 ←→ = 태그·관리망, q/Esc = 벤더 줄로)이고 안내만 분명히 했습니다. 화면 줄에 `Tab: 화면 전환 (태그 이동은 Enter 후 ←→)`, 벤더 줄에 `Enter: 아래 태그 줄로`, 태그 줄에 들어가면 `←→ 태그 이동 · q/Esc 벤더 줄로`, 하단 키 안내도 태그 그룹이면 `Enter 태그 고르기`·`←→ 태그`. 태그 줄에서 Tab 을 누르면 화면을 바꾸면서 `Tab 은 화면 전환입니다 — 태그 이동은 ←→` 를 띄웁니다.
- **고침 (엑셀 붙여넣기)**: 대상 붙여넣기·Cisco(XML) 대상 붙여넣기·비교서버 직접 입력에서 엑셀의 `IP<Tab>태그` 를 붙여넣으면 Tab 이 화면 전환으로 처리돼 다른 화면으로 가던 문제 — 이제 모든 여러 줄 입력칸에서 Tab 은 공백입니다. 붙여넣은 대상은 `user.txt` 와 같은 줄 형식(`hostname` 또는 `hostname 태그`, 쉼표·세미콜론도 구분, 3칸 이상이면 안내 후 다시 입력)으로 읽어 태그가 유지됩니다(이전에는 공백으로 쪼개 태그가 호스트로 읽힘). 태그 모드가 아닌 비교서버 입력은 줄마다 첫 칸만 hostname(뒤 칸 무시)이라 한 줄에 공백으로 여러 대 적는 방식은 없어졌습니다(쉼표 구분은 됨, `-ref` 플래그는 그대로). `-targets` 플래그는 바뀌지 않았습니다.
- **고침**: 태그 모드에서 전체 설정 비교 기준을 직접 입력할 때 `hostname<Tab>태그` 의 Tab 이 화면 전환으로 처리돼 프로파일 점검으로 넘어가던 문제 — 이제 Tab 은 공백으로 들어갑니다.

- **2순위 계정(`rf.conf`) 비밀번호 암호화**(`rfenc.go`, `fallback.go` `loadRFConfEnc`, `encrypt.sh`): `rf.conf` 에는 `<vendor>_user` 만 두고 비밀번호는 `bash encrypt.sh rf [벤더]`(또는 `bash bios.sh encrypt rf [벤더]`)로 `rf.enc`(bios.conf `rf_enc_file`, 키는 `pass.enc` 와 같은 `key.bin`, 0600)에 벤더별로 암호화해 저장합니다. 한 벤더만 갱신해도 나머지 벤더 줄은 그대로. 평문 `<vendor>_pass` 줄이 남아 있으면 키 이름만 밝히는 경고 후 계속 동작(과도기), 같은 벤더가 `rf.enc` 에도 있으면 `rf.enc` 우선. `rf.enc` 에 항목이 있는데 키가 없거나 다르면 덮어쓰지 않고 오류. `update.sh` 유지 목록·`.gitignore` 에 `rf.enc` 추가.
- **점검 끝 계정 생성: 대상 목록과 자동 재점검**(`account_check.go`): 점검 끝에 `account_targets.txt`(생성 대상)·`account_unfixable.txt`(1순위 인증 실패 + `rf.conf` 계정도 없거나 거부 = 생성 불가)를 결과 폴더에 씁니다(0600, 호스트·IP 만. `-user` 로 다시 쓸 수 있는 형식). [Y/n] 질문은 그대로이고, Y 로 1순위 계정을 새로 만든 호스트만 1순위 계정으로 다시 점검해 원래 결과에 바꿔 끼운 합친 결과 CSV 를 `recheck/` 에 씁니다. `-dry-run` 은 쓰기·재점검 없음.

- **결과 줄의 비고 색**(`lineout.go` `formatLine`, `tui_render.go` `tuiLineRow`): `bios.sh` 결과(TUI·`-plain`)의 비고 칸을 OK 줄은 초록, 그 밖(difference·N/A)은 노랑으로 보입니다. 호스트 오류 줄의 비고는 전과 같이 빨강. 색이 꺼지는 경우(파이프·리다이렉트·`NO_COLOR`)와 CSV·파일은 그대로.

- **전체비교 결과 CSV 의 `wide_hosts` “기준” 행에 기준 호스트 표시**(`csvout.go` `refLabel`, `resultconv.go`, `ResultLine.RefHost`·`RefIP`): 기준 행의 Hostname·IP 칸이 비어 있어 어떤 서버를 기준으로 비교했는지 알 수 없던 문제. 이제 비교에 쓰인 기준 호스트의 hostname·IP 가 들어가고, 한 그룹에 기준이 둘 이상이면 `기준1 / 기준2` 처럼 잇습니다. 기준 JSON(`-ref-json`)이면 JSON 의 host·ip(없으면 파일 이름)이고, 프로파일 점검 결과는 기준 호스트가 없어 전과 같이 빈 칸입니다. 열 순서·개수는 그대로.

- **비교서버 입력 규칙 통일**: 전체비교 비교서버를 TUI 에서 입력 줄 하나(쉼표)가 아니라 대상 입력과 같은 여러 줄 입력(한 줄에 하나 또는 공백 구분, Ctrl+D 완료, 바로 Ctrl+D 면 diff.txt)으로 받습니다. `-ref` 도 쉼표·공백·줄바꿈으로 여러 개. 이 입력 화면에서도 Tab 으로 프로파일 화면으로 돌아갑니다.
- **종료(q 두 번) 때 수정 여부를 묻지 않음**: 수정 단계는 `e` 로만 갑니다. q 두 번은 설정 여부와 관계없이 그대로 끝납니다.

### 변경 (옛 방식도 같은 분류)

- **`bios_check.sh`(옛 옵션 `-no-prompt`·`-dry-run`·`-retry-from` 등 → `biostool check`)·`all_bios_check.sh`(`biostool allcheck`)도 `bios.sh` 와 같이 대상을 Redfish / Cisco XML 로 알아서 나눕니다**(`addXMLRouting`, main.go). hostname 이 `xml_host_prefix`(기본 `c`)로 시작하는 대상과 새 옵션 **`-user-xml <파일>`** 목록이 XML 입니다(`-user-xml` 만 주면 user.txt 는 읽지 않음).
  - `check`: XML 대상은 XML API 로 점검만 합니다. FAIL 은 `[FAIL 상세]` 가 아니라 `[설정 불가]` 에 “XML API 대상 — 점검만, 설정 안 함” 으로 나오고(UNSUPPORTED 항목도), Y/N 설정·`-dry-run` 대상에서 빠집니다. XML 로그인 전 실패면 Redfish 로 1번 폴백(bios 와 같음).
  - `allcheck`: XML 대상은 `xmlProbe`(aaaLogin·aaaLogout 만)로 XML 장비인지 확인해 `XML_READONLY`(리포트 “XML 대상 제외”, 오류 아님)로 비교에서 빼고, 로그인 전에 실패하면 Redfish 로 비교합니다. AUTH_FAIL 은 다시 시도하지 않습니다.

### 고침 (실행 로직 점검)

- **BIOS 를 가진 System 선택**(`inspect.go` `pickSystem`, `allcheck.go`): Dell XE9680 은 Systems 의 첫 멤버가 GPU 베이스보드(`HGX_Baseboard_0`, Manufacturer=NVIDIA, Bios 없음)라서 벤더가 NVIDIA 로 분류되고 비고가 UNSUPPORTED(“System 에 Bios 리소스가 없습니다”)였습니다. 첫 멤버에 Bios 링크가 있으면 그대로(추가 GET 없음), 없으면 나머지(최대 8개)에서 Bios 링크가 있는 첫 System 을 씁니다. 점검·전체비교·시스템 판별 공통.

- **같은 BMC 안의 리다이렉트 따라가기**(`redfish.go` `Client.do`): Lenovo XCC 등이 슬래시 없는 `/redfish/v1` 에 308 을 주면 도구가 따라가지 않아 모든 조회가 HTTP_ERROR 가 되던 문제. GET 에 한해 같은 호스트(상대 경로·같은 host:port 의 https)로의 리다이렉트를 최대 2번 따라갑니다. 다른 호스트·http 로 가는 것과 허용목록 밖(로그/Actions)으로 가는 것은 따르지 않고 3xx 그대로 HTTP_ERROR 입니다. 토큰은 같은 호스트로만 전송됩니다.

- **`bios.sh` 상대경로**: 다른 폴더에서 `bash /경로/bios.sh -user list.txt` 처럼 부르면 스크립트 폴더로 이동한 뒤 경로를 찾아 파일을 못 찾던 문제. 파일 옵션(`-conf`·`-user`·`-user-xml`·`-hosts`·`-ref-json`·`-diff`·`-ignore`·`-from-dump`·`-rf-conf`)의 상대경로는 호출한 폴더에 그 파일이 있으면 호출한 폴더 기준 절대경로로 바꿔 넘깁니다(없으면 예전처럼 스크립트 폴더 기준, `-ref-json` 파일 이름만은 refs_dir).
- **옛 래퍼 상대경로**: `bios_check.sh`·`all_bios_check.sh` 도 `bios.sh` 와 같은 상대경로 규칙(`lib.sh` `fix_path_args`, `-retry-from` 폴더 포함)을 씁니다.
- **TUI 제목**: 수정 미리보기·설정 결과에서 결과 보기로 돌아와도 제목이 “수정 미리보기”로 남고 스크롤이 처음으로 가던 문제 (`SwitchTab` 이 결과 보기 제목·스크롤을 되돌림).
- **TUI 전체비교의 XML 대상 줄**: 벤더·모델이 `-` 라 벤더 탭이 `[-]`, CSV 이름이 `compare_wide_hosts_-_…` 이던 문제 → 점검에서 읽은 벤더(Cisco)·모델로 표시.
- **TUI 글 보기의 e**: 미리보기·설정 결과 화면 안내에 “e 수정 메뉴” 가 보였지만 실제로는 결과 보기로 돌아가기만 하던 문제 → 글 보기에서는 e 를 받지 않고 안내에서도 뺌 (수정 단계는 결과 보기에서 e).
- **`trs_cisco.sh` / `biostool trs-cisco`**(`trs_cisco.go`, `bios.sh trs-cisco`): Cisco 장비(UCSX-210C-M7 등)가 vendor·모델·BIOS 버전은 나오는데 attr 이 비고 `UNSUPPORTED [XML 실패 → Redfish]` 로 나올 때의 원인 진단. 이 비고는 bios.sh 가 Cisco 를 XML API(UCSM/CIMC)로 먼저 읽다가 로그인 전에 실패해 Redfish 로 넘어갔고, Redfish System 에 Bios 리소스가 없다는 뜻입니다. 진단은 ① bios.sh 의 XML/Redfish 분류 ② 네트워크·인증(trs 와 같음) ③ Cisco Redfish 구조(System 제조사·모델·SKU·Bios 링크 유무·Oem 항목·링크 목록, Bios 후보 경로, Chassis·Manager(CIMC 버전), Registries·펌웨어 목록의 BIOS 항목, System 아래·Oem 하위 리소스를 최대 60건·깊이 3 으로 따라가며 BIOS 속성 찾기) ④ bios.sh 방식 재현 ⑤ XML API(`GET /` → 쿠키 없는 확인 요청 1회 → XML API 가 있을 때만 aaaLogin 1회 + 서버·서비스 프로파일·프로파일 클래스 조회)를 보고 `ciscoDiagnose` 가 원인 후보를 종합합니다. XML API 가 없는 주소에는 비밀번호를 보내지 않고, Redfish 에서 401 이면 XML 로그인도 하지 않습니다. 독립 배포본은 `trs-standalone` 브랜치 `cisco/` 폴더. `trs.go` 는 `trsMain`·`newTrsHost` 로 나눠 재사용합니다(동작 변화 없음). 실장비 미확인(mock 시나리오 4종 시험).
- **TUI 렉(전체 설정 비교, 대상 많을 때)**: 키를 누를 때마다(조회 중에는 0.2초마다) 표 전체 줄을 다시 만들어, 50대 × 1,500 속성(7.5만 줄)이면 키 1번에 약 0.28초·115MB 할당 → 누른 키가 밀려 쌓이고 응답이 없다가 쌓인 q 로 끝나는 것처럼 보이던 문제. 행·건수·칸 너비는 벤더·그룹·필터·화면 폭이 바뀔 때만 만들고(`tuiTableCache`), 그릴 때는 보이는 줄만 만듭니다 → 키 1번 약 0.2ms·57KB. mock 50대 시험: 키 663개 처리가 예전 190초 넘게(타임아웃) → 바뀐 뒤 1초 안. 화면 내용·키 동작은 그대로입니다.
- **TUI 화면 전송량(느린 ssh)**: 바뀐 것이 없는 화면은 다시 보내지 않고(조회 중 0.2초마다 같은 화면을 보내던 것), 방향키·PgUp/PgDn 을 누르고 있어 쌓인 스크롤 키는 모아 처리한 뒤 한 번만 그립니다(스크롤이 아닌 키는 예전처럼 키마다 그림). mock 50대 같은 키 입력에서 터미널로 보낸 양 1.86MB → 37KB.
- **평문 출력(`-plain`·파이프·리다이렉트)**: 결과 줄을 한 줄마다 write 하던 것(`writeResultLines`)과 `report.txt` 쓰기를 버퍼로 모음. mock 50대 `-plain | cat` 에서 write 호출 79,701 → 3,843 (strace 아래 15.4초 → 6.6초).

### 변경

- **프로파일 `profiles/*.tsv` 에 구역 `# [redfish]` / `# [xml]` 추가**(`profile.go`): `[xml]` 행의 attribute 는 `클래스.속성`(예: `biosVfCPUPerformance.vpCPUPerformance`), 벤더는 CISCO 만, `*` 모델 불가. `# UNMAPPED` 주석은 `MAPPING_MISSING` 사유. 기존 `bios_json/standard_map/standard_bios_map_xml.tsv` 는 삭제하고 그 행을 `profiles/VM.tsv`·`VM_research.tsv` 의 `# [xml]` 구역으로 옮겼습니다.
- **`ucsm_check.sh` / `biostool ucsm`**: 기대값을 `-profile <이름>`(기본 VM)의 `# [xml]` 구역에서 읽습니다. **`-xml-map` 옵션은 제거**되었습니다. 조회 클래스에 `computeRackUnit`·`lsServer` 가 더해졌습니다(읽기 전용 허용목록 안).
- 문서: README 2.0절 “Cisco(XML) 혼합 대상”·3.3절(`xml_host_prefix`)·3.4절(구역 형식)·3.6절, ARCHITECTURE(`xmlhost.go`·mockucsm), WORKFLOW 7번 mermaid(분류 → XML/Redfish → 폴백), 사용법.txt 3·13절, FIRST_RUN 38~41. `workflow_bios.svg` 다시 렌더링.

### 알려진 제한

- 실제 UCSM/CIMC 에 접속해 본 적이 없습니다(mock 만). 확인 항목은 [FIRST_RUN.md](FIRST_RUN.md) 38~41(와 18~21).

### 바이너리 sha256

| 파일 | Go | 크기 | sha256 |
|---|---|---|---|
| bin/biostool | go1.26.5 | 8532130 | 5f3a99f0a66b8a2fa8168aa9dd2c4b925c3097b0c3e9d97677c6bea1922a14d3 |
| bin/biostool_os6 | go1.20.14 | 6885376 | 37e8de9de182e06893b30305a455de25005f1b6d804f5979cb926c5e36fc3923 |
| bin/mockucsm | go1.26.5 | 6631586 | 58b4b98814a8afb35e9252abe61a62496fdc0053ee5daf1546acc8509146db6e |
| bin/mockucsm_os6 | go1.20.14 | 5197824 | 4c81551e5cfeba14da930d8538d34ad199a80f81629ef078f9bdae5d4b90e55d |

`bin/mockbmc`(`_os6`)는 소스 변경이 없어 그대로입니다(재빌드 sha 동일). 검증: 랩 go1.26.5·go1.20.14 `gofmt`·`go vet`·`go test ./...` 통과, `demo_env.sh` 혼합 실행(c101 XML FAIL 1건, c201/c202 서비스 프로파일 선택, c301 XML 실패 → Redfish, `-user-xml`) 확인.
계정(user2·bios.sh 질문) 변경분 검증: `account_user2_test.go`(두 계정 생성·Dell 슬롯 2개·목록 점검·점검 끝 제안·RoleId 후보), `testcase/rf_fallback_case.sh` 11개 PASS(일반·`RF_FORCE_OS6=1`), mock 으로 `bash bios.sh -plain` → 2순위 점검 → 질문에 Enter → `CREATED` 2건(biosadmin·ops1), 비밀번호 출력 0건, 재실행 시 질문 없음. 실장비 미확인.
TUI 렉·출력 변경분 검증: `tui_bench_test.go`(`go test -bench TUI ./cmd/biostool`), `TestTUISkipsSameFrame`, go1.26.5·go1.20.14 `go test ./...` 통과, mock 50대(속성 1,518개) `bash bios.sh … -ref` → Tab → 키 663개 → qq 로 예전·새 바이너리 비교.

## [Unreleased] (v0.3.0 후보) - 2026-10-15

`bash bios.sh` 하나로 점검·전체비교·수정을 터미널 화면(TUI)에서 진행하는 통합 진입점을 추가했습니다. 확정 사양은 [계획서_v0.2_TUI.md](계획서_v0.2_TUI.md), 사용법은 README 2.0절, 흐름도는 [WORKFLOW.md](WORKFLOW.md) 7·8번입니다. **실제 BMC 에 접속해 본 적은 없습니다**(mock·`-from-dump` 로만 검증).

### 추가

- **통합 진입점 `bios.sh` + `biostool bios`**: 인자 없이 터미널에서 실행하면 TUI(대상 입력 → 프로파일 선택 → 접속·조회 → 프로파일 결과 → (Tab) 기준 선택 → 전체 설정 비교 → 수정 확인 “위 수정대상을 적용할까요?” → 요약). `-profile`·`-user`·`-ref`·`-ref-json`·`-diff`·`-ignore`·`-from-dump`·`-plain` 옵션. TUI 키: Tab 화면 전환 · ←→ 벤더(Enter 로 관리망 그룹) · ↑↓(k j) · PgUp/PgDn · a/o/f/n 필터 · s 요약 · e 수정 · ? 도움말 · q 한 단계 뒤로(벤더 줄에서 q 두 번이면 종료) · **Ctrl+C/Ctrl+Z 무시**(“종료는 q 를 두 번 누르세요”) · **Ctrl+X 진행 중 작업 취소**(접속·조회, 기준 조회, 설정 적용). 구현 `unified_cmd.go`·`tui_flow.go`·`tui_view.go`·`tui_render.go`·`tui_keys.go`·`tui_tty_linux.go`(raw 터미널은 `syscall` 만, 리눅스 외는 `tui_tty_other.go` 가 평문으로 대체).
- **1회 수집(`unified.go`)**: 호스트당 로그인 1회로 BIOS 전체 속성을 읽어 프로파일 판정과 전체비교에 함께 사용합니다(전체비교 때 대상에 다시 접속하지 않음). 기존 결과 파일(`result.tsv` 등)은 그대로 기록합니다.
- **전체비교 기준 3종**: 비교서버 hostname(대상 목록에 없으면 그 서버만 추가 조회, `-ref`), `refs/` 폴더의 JSON(`bios_export.sh` 결과, `-ref-json`·TUI 목록), `diff.txt`(모델별 기준, `-diff`). 같은 모델끼리만 비교하고 BIOS 버전이 달라도 속성 이름 목록이 같으면 허용합니다.
- **색상 줄 출력 + 태그 3종**: `[태그] host↹ip↹vendor↹model↹bios↹attribute↹기준값↹현재값↹비고`. 태그 `[OK]`(초록) / `[difference]`(노랑) / `[N/A]`(회색), 호스트 단위 오류는 빨강, 기준값 칸은 항상 초록, 비고에 원래 상태명. **태그는 상태를 묶은 표시이므로 `[N/A]` 는 “문제 없음”이 아니라 “판정할 수 없음”**(MAPPING_MISSING·NO_DUMP·대상에 속성 없음·접속 실패)이고, 값 없음(`-`)은 `(N/A)` 로 표시합니다(`profiles/*.tsv` 양식은 그대로). `NO_COLOR`·터미널이 아니면 색 없음. 구현 `resultline.go`·`resultconv.go`·`lineout.go`.
- **CSV 4종**(결과 폴더, UTF-8 BOM, 0600; `profile_`/`compare_` 접두어): `summary.csv`(호스트 1줄·불일치 건수·“대상값 / 기준값”), `wide_hosts_<벤더>_<그룹>.csv`, `wide_attrs_<벤더>_<그룹>.csv`, `long.csv`. 그룹은 벤더 안에서 관리 컨트롤러(관리 컨트롤러 모델)별로 나누되 **BIOS 속성 이름 목록이 같으면 하나로 합칩니다**. 구현 `csvout.go`.
- **conf 키 4개**(`bios.conf.example` 갱신): `exclude_attrs`(점검·전체비교 제외 패턴, `ignore_attrs.txt` 와 합침, 프로파일 점검에서도 그 행 제외), `allcheck_set`(전체비교 difference 를 수정 대상에 넣을지, 기본 off), `refs_dir`(기준 JSON 폴더, 기본 `refs`), `auto_profile`(비대화형 기본 프로파일).
- **수정(설정) 단계**(`setplan.go`): 프로파일 difference(**`verified=Y` 행만**)와 `allcheck_set=on` 일 때만 전체비교 difference 를 함께 설정, 같은 속성의 목표값이 다르면 설정하지 않고 `[충돌]`, 제외 목록·위험 속성·N/A·쓰기 불가 벤더 제외, 남의 Pending 이 있는 장비는 목록을 보여 주고 y 포함 / n 제외 / Ctrl+X 취소, **Pending 까지만 설정(재부팅 없음)** 후 Pending 재조회로 반영 여부 표시. 실제 쓰기는 기존 `set.go` 의 안전 경로를 그대로 탑니다.
- **비대화형 `-auto` / `-auto-check <user> <targets>`**(auto_setup 연동): 묻지 않고 프로파일 점검만 하며 **설정은 하지 않습니다**(`-auto` 도 점검만). 결과 `check.res_<user>`(`-auto` 는 `check.res_<user>_postapply` 도)를 호출한 폴더에 만들며(`-res-dir`, `bios.sh` 가 호출 폴더를 넘김) 호스트마다 한 줄(`host: OK` / `host: FAIL difference N건 (…)` / `host: FAIL N/A 접속실패(…)`). 점검을 끝냈으면 FAIL 이 있어도 종료코드 0. 구현 `checkres.go`.
- **진행 표시**(`progress.go`): `[1/4 설정 확인] [2/4 접속·조회 n/N · OK … difference … N/A … 오류 … · 경과 mm:ss] [3/4 CSV 저장] [4/4 TUI]`. 터미널은 제자리 갱신, 비대화형은 10초마다 한 줄, 설정 때는 호스트별 진행 줄.
- **문서**: README 2.0절·표(서브커맨드·플래그·래퍼·conf 키·결과 파일·태그), 사용법.txt 3절, ARCHITECTURE(새 파일·수정 가이드), WORKFLOW 7·8번과 `workflow_bios.svg`·`workflow_auto.svg`, PR_CHECKLIST(TUI·`-auto` 항목).

### 변경

- **`bios_check.sh`·`all_bios_check.sh` 는 호환 래퍼로 남습니다.** `bios_check.sh` 는 옛 전용 옵션(`-retry-from`·`-dry-run`·`-no-prompt`·`-stdin-ok`·`-list-max`·`-fail-max`)이 없고 프로파일을 줬거나 터미널이면 `bios.sh` 로 넘기고, 옵션이 있으면 옛 방식(Y/N 줄 프롬프트)으로 동작합니다. `all_bios_check.sh` 는 인자 없이 터미널에서 실행하면 `bios.sh` TUI 로 넘어가며 **옛 대화형 1.체크/2.전체비교 메뉴는 `-diff-max`·`-list-max`·`-export-attrs` 를 줄 때만** 나옵니다. `-user`·`-diff`·`-ref`·`-from-dump`·`-retry-from` 방식은 그대로입니다.
- 터미널에서 `bash bios_check.sh --profile VM` 은 이제 TUI 로 점검하고 마지막에 수정 여부를 묻습니다(`Y/N` 줄 프롬프트가 아님).
- README 의 주의사항 문구를 “본 스크립트 및 툴은 100% 신뢰하기보다는 참고용(보조 도구)…” 로 맞췄습니다.
- **TUI 이동을 단계식으로**: 벤더 줄에서 ←→ 로 벤더를 고르고 `Enter` 로 들어가면 ←→ 가 관리망(관리 컨트롤러) 그룹을 바꿉니다(Tab 으로 그룹을 넘기지 않음). `q`/`Esc` 는 한 단계 뒤로(그룹 줄 → 벤더 줄)이고 맨 위(벤더 줄)에서만 결과 보기를 마칩니다. 지금 움직이는 줄은 앞에 `>>` 가 붙고 선택 탭이 반전되며, 키 안내 줄도 단계에 맞게 바뀝니다. ↑↓·PgUp/PgDn·Home/End·a/o/f/n/s 는 어느 단계에서나 동작합니다.
- **화면 탭 `[프로파일 점검] [전체 설정 비교]`**: 벤더 줄 위에 화면 탭을 두고 `Tab`(`Shift+Tab`)으로 어느 위치에서나 전환합니다. 옛 “q → 전체비교 결과를 볼까요?” 질문은 없앴고, 처음 `[전체 설정 비교]` 로 넘어갈 때 기준을 고르고(`-ref`/`-ref-json`/`-diff` 를 줬으면 묻지 않음) 비교합니다(진행 표시·Ctrl+X 취소 그대로, 기준 선택을 취소하면 프로파일 화면으로 돌아오고 다음 Tab 에 다시 묻습니다). 그 뒤로는 두 결과를 오가며 화면마다 벤더·그룹·필터·스크롤을 따로 기억하고, `[전체 설정 비교]` 에서 `r` 로 기준을 다시 골라 비교할 수 있습니다(`compare_` CSV 는 새 결과로 덮어씀). 벤더 줄에서 `q` 를 두 번 누르면(설정할 항목이 있을 때) 수정 단계로, `e` 는 어디서든 바로 수정 단계로 갑니다(아래 “수정 확인을 두 단계로” 참고).
- **전체비교의 기준 서버 자신(`REFERENCE`)**: `(N/A) (N/A) REFERENCE` 한 줄 대신 속성마다 기준값 = 현재값 = 자기 값, 태그 `[OK]`, 비고 `REFERENCE` 줄로 보여 줍니다(제외 속성은 빠짐, 화면·`compare_` CSV 공통). 설정 계획은 그대로 이 호스트를 설정하지 않습니다.
- **기준값 칸은 언제나 초록**: 호스트 단위 오류 줄(접속 실패 등)도 기준값은 초록이고 태그·현재값·비고만 빨강입니다(TUI·평문 줄 공통, 이전에는 TUI 에서 그 줄 전체가 빨강).
- **절대 바꾸지 않는 속성(보호 속성, `protect.go`)**: 서버 고유값(IQN·iSCSI·IP·네트워크·ServerName·자산번호·UUID)과 부팅(BootMode·부팅 순서·PXE·URL/HTTP 부팅)·보안(SecureBoot·TPM·비밀번호·인증서)·스토리지(RAID·SATA·NVMe·VMD)·NIC(LOM·OCP·WoL·Option ROM·Slot) 속성은 프로파일이든 전체비교 값이든 설정하지 않습니다. 내장 패턴은 코드에 고정이라 `bios.conf`·`ignore_attrs.txt` 로 끌 수 없고, 새 conf 키 `protect_attrs=A|B|*패턴*` 은 **더하기만** 합니다(`bios.conf.example` 갱신). 겹겹이 막습니다: 설정 계획에서 수정제외 표시 → 적용 단계(`set.go`)에서 하나라도 걸리면 그 호스트는 접속도 하지 않고 통째로 `PROTECTED_ATTR` → PATCH 직전에 본문 속성 재검사 → `redfish.go` `checkAttributes` 가 PATCH 본문 전체 거부. 성능 속성(예: Dell `ProcPwrPerf`)을 잘못 막지 않도록 패턴을 좁혀 두었고 `protect_test.go` 가 `profiles/*.tsv` 의 속성이 막히지 않는지 확인합니다.
- **수정 확인을 두 단계로**: 이전의 “수정할까요?” 한 번을 바꿨습니다. 확인 1 은 차이 항목 전부를 호스트별 `현재값 -> 변경값 (수정대상)` / `(수정제외: 사유)` 로 보이고(값은 자르지 않음) “위 수정대상을 적용할까요?” 를 묻습니다. y 이고 수정제외가 있으면 확인 2 로 수정제외 항목만 “아래 항목은 변경하지 않습니다” 와 함께 다시 보이고 “수정제외 항목을 확인했습니다. 진행할까요?” 를 묻습니다. 그다음 남의 Pending 질문(y 포함 / n 제외 / Ctrl+X 취소). 확인 1·2 에서 `n`·`Esc`·`Ctrl+X` 면 아무것도 쓰지 않고 결과 화면으로 돌아옵니다. 옵션으로 프로파일·대상·기준을 미리 줘도 확인은 항상 묻습니다.
- **수정 계획 규칙 보강**(`setplan.go`): 비교서버와 BIOS 버전이 다른 호스트(`BIOS_VER_DIFF`)의 비교서버 값은 수정제외, 비교서버 값은 적용 때 레지스트리 형식이 Enumeration·Integer·Boolean 일 때만 전송(문자열·형식 불명은 `INVALID_VALUE`), 시스템 프로파일 성격 속성이 한 호스트에 여러 개면 프로파일 행 항목만 보내고 나머지는 수정제외(적용 단계 `DEPENDS_ON_PROFILE`), Dell 은 설정 Job 이 남의 Pending 까지 적용하므로 남의 Pending 이 있는 호스트는 통째로 제외. 설정 중 `Ctrl+X` 로 시작하지 않은 호스트는 `CANCELED` 로 `apply_failed.txt` 에 모입니다. `PROTECTED_ATTR`·`CANCELED` 를 README 3.6절 표에 추가했습니다.
- **종료·되돌아가기 규칙 정리**: `q` 는 어디서나 한 단계 뒤로(관리망 그룹 → 벤더 줄, 미리보기·설정 결과 → 결과 화면, 프로파일 고르기 → 대상 입력), 벤더 줄(맨 위)에서는 `q` 다음에 `q` 를 한 번 더 눌러야 끝나고 `Esc`·`N`·`Ctrl+X` 등 다른 키는 종료 확인만 취소합니다(홈에서 `N`·`Ctrl+X` 로는 끝나지 않음). 끝낼 때 설정할 항목이 있으면(덤프 읽기 제외) 먼저 수정 단계로 가고, 거절한 뒤의 `q` `q` 는 다시 묻지 않고 끝납니다(`r` 로 전체 설정 비교를 새로 하면 다시 묻습니다). 설정을 한 번 적용한 뒤에는 같은 세션에서 다시 설정할 수 없습니다. Ctrl+C 안내는 “종료는 q 를 두 번 누르세요” 입니다.
- **옵션 동작**: `-user` 는 대상, `-profile` 은 프로파일 질문을 건너뛰고, `-ref`/`-ref-json`/`-diff` 를 주면 수집 직후 바로 전체 설정 비교까지 실행합니다(첫 화면은 `[프로파일 점검]`, 실패·취소하면 안내만 남기고 다음 Tab 에 다시 시도). 설정 확인은 항상 묻습니다.
- **견고성**: 흐름 중 패닉이어도 터미널(대체 화면·커서·raw 모드)을 되돌리고, 호스트 하나의 처리 중 패닉은 그 호스트를 `BMC_ERROR` 로 남기고 나머지를 계속합니다(`sweep.go`). 질문 전에 쌓인 키(미리 친 `y`)는 버리고, 취소 후 기다리는 중 종료 시그널을 한 번 더 받으면 터미널을 되돌리고 바로 끝냅니다.
- **출력 안전**: `check.res_<user>`(와 `_postapply`)는 비대화형 실행 시작 때 이전 파일을 먼저 지우고(치명적 오류로 끝나도 auto_setup 이 옛 `OK` 줄을 읽지 않게), 임시 파일 + rename 으로 원자적으로 씁니다. CSV 는 `=` `+` `@` TAB CR 로 시작하는 칸과 음수가 아닌 `-` 로 시작하는 칸 앞에 `'` 를 붙여 엑셀 수식 주입을 막고, 화면·평문 출력·`check.res_<user>` 는 제어 문자(ESC 등)를 공백으로 바꿉니다(`lineSafe`).

- **Tab 으로 기준 고르기 빠져나오기**: 프로파일 화면에서 Tab 으로 넘어가 뜬 전체비교 기준 목록·비교서버 입력 줄에서도 Tab(Shift+Tab)을 누르면 프로파일 화면으로 돌아갑니다(전에는 Tab 이 먹지 않아 Esc/q 로만 나올 수 있었음). 앞서 비교한 결과는 그대로 두고, 접속·조회 중 Tab 은 “끝난 뒤 Tab (취소는 Ctrl+X)” 안내만 합니다.

### 알려진 한계

- 실제 BMC 에서 확인하지 않았습니다. 수정 단계의 반영은 “Pending 에 기대값이 들어간 것을 재조회로 확인”한 것일 뿐이므로 **설정 변경 후 랜덤한 서버 몇 대를 직접 확인**하십시오.
- 리눅스가 아닌 환경(개발용 빌드)에서는 TUI 가 열리지 않고 평문 출력으로 대체됩니다.
- `.gitignore` 에 `refs/` 는 아직 없습니다(실제 호스트 속성 값이 들어갈 수 있으므로 커밋하지 마십시오).

### 바이너리 sha256

| 파일 | Go | 크기 | sha256 |
|---|---|---|---|
| bin/biostool | go1.26.5 | 7852194 | fa2229c5af5cda3668ec8b52d9bc1bd1948b4940c95a8c9ce9416cd8151519af |
| bin/biostool_os6 | go1.20.14 | 6471680 | f207a16679a84edf1e347403983ea289c0f58cff346d0a3f3b93d01b631241d9 |

직접 시험: `bash testcase/demo_env.sh start` (mock BMC 6대·시험용 conf 생성, 따라 할 명령 출력) → `bash testcase/demo_env.sh stop`.

태그(커밋·푸시 후 직접 실행, 아직 만들지 않았습니다):

```bash
git tag -a v0.3.0 -m "redfish bios.sh 통합 점검(TUI)·전체비교·CSV·auto_setup 연동 (CHANGELOG 2026-10-15 항목)"
git push origin v0.3.0
```

## [Unreleased] (v0.2.0 후보) - 2026-10-10

Cisco UCSM 읽기 전용 점검·연구용 프로파일과 2순위(예비) 계정을 추가했습니다. **실제 BMC·UCSM 에 접속해 본 적은 없습니다**(아래 “알려진 한계”, [FIRST_RUN.md](FIRST_RUN.md) 18~25).

### 추가 (설정값 JSON 추출)

- **`bios_export.sh` + `biostool allcheck -export-attrs`**: 비교서버와 대상서버의 BIOS 속성 전체를 호스트별 JSON(`results/<일시>_all/attrs/<호스트>.json`, 0600, 이름 순 정렬, 비밀번호·토큰 없음)으로 저장해 `diff`·`vimdiff` 로 눈으로 비교합니다. 기본 실행은 저장하지 않습니다. 추가 접속은 없고(읽은 값을 저장), 같은 실행의 차이 리포트도 함께 나옵니다. 구현 `cmd/biostool/allexport.go`, 테스트 `TestAllCheckExportAttrs`, 랩 .58 mock BMC 2대 실행으로 확인.

### 변경

- **`all_bios_check.sh` 대화형 모드 + 비교서버(`-ref`)**: 터미널에서 `-user`/`-diff`/`-ref`/`-from-dump`/`-retry-from` 없이 실행하면 `대상 입력 → 1. 체크(bios_check.sh) / 2. 전체비교 → 비교서버 입력` 순으로 묻습니다(대상은 `user.txt` 파일 또는 hostname 직접 입력, 기본 `user.txt`). `biostool allcheck -ref <hostname>` 은 `diff.txt` 없이 비교서버 1대를 직접 받으며(`-diff` 와 동시 사용 불가), 리포트가 "비교서버" 표기로 `비교서버=a → 대상=b`, 한쪽에만 있는 속성은 `(비교서버에만 있음)`/`(대상에만 있음)` 으로 양방향을 말로 보여 주고 모두 같으면 `모두 동일` 한 줄을 냅니다. 화면 리포트 전체를 결과 폴더 `report.txt`(0600, 상한·색 없음)로도 저장합니다. 인자를 주는 기존 사용법(`diff.txt` 방식)과 기존 리포트 문구는 그대로입니다. 테스트 `TestAllCheckRefWordReport`, 랩 .58/.60 mock BMC 3~4대 실행으로 확인.

### 수정

- **`workflow*.svg` 6개가 GitHub 에서 잘려 보이던 문제**: 글자를 `foreignObject`(고정 크기 상자)가 아니라 `<text>` 로 내도록 다시 렌더링(`htmlLabels:false`, 측정 17px → 표시 16px 로 박스 여유). WORKFLOW.md 에 그림별 단계·확인 순서 표 추가, PR_CHECKLIST “흐름도 다시 그리기” 갱신.

### 추가

- **1순위 계정 생성·비밀번호 변경 `biostool account create|change`** + 래퍼 `account_create.sh` (확정 사양 [ACCOUNT_SPEC.md](ACCOUNT_SPEC.md), 사용법·실제 출력 README 2.12절). 1순위 계정(`bios.conf` user + `pass.enc`)이 BMC 에 없으면 rf.conf 의 벤더 admin(2순위)으로 로그인해 **같은 id/pw 의 관리자 계정을 만들고**(같은 id 가 있으면 덮어쓰지 않고 건너뜀), 새 계정으로 1회 로그인해 검증하며, **인증이 거부된 서버만 이번 실행이 만든 계정을 되돌립니다**(롤백). 점검 끝(`bios_check.sh`)에서도 같은 질문을 하며 기본 응답은 Y(빈 입력)입니다. 터미널이 아니면 `-stdin-ok` 없이는 묻지 않습니다. `change` 는 바이너리를 직접 쓰고(래퍼 없음) 새 비밀번호를 터미널에서 `*` 로 2번 입력받으며 붙여넣기를 거부합니다. `pass.enc` 는 자동 갱신하지 않고 `cd <폴더>; bash encrypt.sh` 를 csh 에서 그대로 복사할 수 있게 안내합니다. 결과 `account_result.tsv`(0600, 비밀번호·해시 없음). 구현 `cmd/biostool/account*.go`.
- **쓰기 허용목록 `ModeAccount`** (`redfish.go`): 계정 컬렉션 POST·계정 멤버 PATCH/DELETE 만 열고, PATCH/DELETE 는 이번 실행이 등록한(빈 슬롯·만든 계정·대상 계정) 멤버에만 나갑니다. 본문은 고정 형태만 허용(생성 키 집합, 비밀번호 변경, 슬롯 롤백 2단계). BIOS 점검·설정 모드에서는 계정 경로가 계속 거부됩니다.
- **Cisco UCSM 사용자 생성·변경** (`internal/ucsmxml` 계정 모드): `configConfMo` 로 `sys/user-ext/user-<id>` 의 aaaUser 하나만 생성(`created`, 역할 admin)·비밀번호 변경(`modified`, 허용 등록된 이름)·삭제(`deleted`, 이번에 만든 이름) 합니다. 그 밖의 `configConfMo`·다른 객체·`status="created,modified"` 는 전송 전에 거부됩니다. 읽기 전용 점검기(`biostool ucsm`)는 그대로 쓰기 불가입니다.
- **rf.conf 에 `cray` 벤더 추가**(`cray_user`/`cray_pass`): 비인증 ServiceRoot 의 `Vendor`/`Oem` 에 `cray` 가 들어 있는 BMC 가 대상.
- **mock 계정 서비스**: `mockbmc -accounts [-account-slots N] [-account-slot-style] [-account-deny-new-login]` (AccountService/Accounts/Roles 동적 응답, 슬롯 방식·검증 실패 시험).
- **테스트케이스 시나리오 7~11**: 계정 생성(기본 Y)·중복 건너뜀·슬롯 방식·검증 실패 롤백·변경 dry-run.
- 보안 리뷰(Jev 분류 `security_review`)에서 확신도 7 이하 지적 3건을 반영: 콘솔 출력의 BMC 값 정리, 기본 Y 질문 전에 터미널 입력 버퍼 비움, `change` 를 1순위 로그인 호스트·정확한 이름 일치로 한정(빈 슬롯은 Id 2 이상).
- **Cisco UCSM 읽기 전용 점검**: `biostool ucsm` + 래퍼 `ucsm_check.sh`. 대상은 블레이드 BMC 가 아니라 UCSM(Fabric Interconnect VIP) 주소입니다. 호출은 `POST https://<UCSM>/nuova` 의 `aaaLogin` → `configResolveClass` → `aaaLogout` 뿐이며 전송 직전 관문(`internal/ucsmxml`)이 그 밖의 요청을 막습니다. 기대값은 `bios_json/standard_map/standard_bios_map_xml.tsv`(`-xml-map` 으로 변경). 결과는 `results/<일시>/ucsm_result.tsv`. 판정 OK·FAIL·UNVERIFIED·MAPPING_MISSING·UNSUPPORTED, 호스트 오류 AUTH_FAIL·UNREACHABLE·TIMEOUT·XML_ERROR. 쓰기·재부팅·`-retry-from`·`retry.txt` 는 없습니다. 테스트: `cmd/biostool/ucsm_test.go`, `internal/ucsmxml/ucsmxml_test.go`.
- **연구용 프로파일 `profiles/VM_research.tsv`**: `bios_json/` 조사 데이터에서 만든 Redfish(JSON) 표준값입니다. 모든 행 `verified=N` 이라 점검만 되고 설정은 되지 않습니다. `bash bios_check.sh --profile VM_research`.
- **프로파일 오프라인 검증**: `bios_json/standard_map/validate_profile.ps1` → `profile_validation.md` (120행: OK 89, 허용값 확인 불가 29, Supermicro UI 이름만 2, 오류 0). 데이터와의 대조일 뿐 실장비 확인이 아닙니다.

- **2순위(예비) 계정 `/etc/rf_tool/rf.conf`**: 평문 `key=value`(`<vendor>_user`·`<vendor>_pass`, vendor = dell hpe lenovo supermicro cisco), 경로는 `-rf-conf <경로>` 또는 환경변수 `RF_TOOL_CONF`, 파일이 없으면 기능 꺼짐, 그룹/기타 권한이 열려 있으면 경고. **1순위(`bios.conf` user + `pass.enc`) 로그인이 401 일 때만** 비인증 ServiceRoot 로 벤더를 식별해 그 벤더 예비 계정으로 **1회** 다시 시도하며, 벤더 식별 불가·예비 계정 없음·인증 외 실패(연결 거부·타임아웃·5xx)에는 시도하지 않습니다. 둘 다 실패하면 최종 `AUTH_FAIL`. 결과는 리포트 `[2순위 계정(rf.conf)으로 접속] N대` 구역, 결과 폴더 `fallback_login.txt`(호스트 이름만, 0600), `run_info.txt` 건수 줄. `result.tsv` 열(14열)은 그대로이고 비밀번호는 어디에도 출력되지 않습니다. 한 번 실행(점검+Y 적용)에 같은 BMC 로 인증 시도가 최대 4회(단계마다 2회)입니다. 구현 `cmd/biostool/fallback.go`.
- **테스트케이스 `testcase/rf_fallback_case.sh`**: mock BMC(127.0.0.1:19101~19106)로 1순위 정상·예비 계정 접속·둘 다 실패·접속불가·값 불일치·표기 선택 6개 시나리오를 PASS/FAIL 로 판정합니다. Go 불필요, 실제 BMC 접속 없음, `/etc/rf_tool/rf.conf` 를 건드리지 않습니다(`-rf-conf` 로 임시 파일 지정). `RF_FORCE_OS6=1` 로 `*_os6` 바이너리 강제. 설명 `testcase/README.md`. 시나리오 2 는 mockbmc 에 `-open-serviceroot` 플래그가 있을 때만 활성(없으면 SKIP).
- **mock 서버 바이너리 커밋**: `bin/mockbmc`·`bin/mockbmc_os6`(정적 빌드)를 저장소에 포함해 폐쇄망에서 Go 없이 시험할 수 있습니다(`.gitignore` 의 `/bin/mockbmc` 제외 삭제). `mockbmc.sh` 는 바이너리가 있으면 빌드 없이 그대로 쓰고 없을 때만 go 로 빌드합니다.

### 변경

- **설정 시 허용값 표기 선택**: 프로파일 `value` 가 `Enabled|Enable` 처럼 여러 표기면 점검은 어느 쪽이든 OK 이고, 설정(Y)·`-dry-run` 은 BMC 레지스트리가 받는 표기를 골라 보냅니다(정확히 있는 첫 표기, 없으면 대소문자만 다른 레지스트리 표기). 예: `Enabled|Enable` + Lenovo 레지스트리 `Enable|Disable` → `Enable`.
- **리포트의 오류 구역 분리**: 호스트 오류가 `[접속불가]`(UNREACHABLE·TIMEOUT·BMC_ERROR·HTTP_ERROR, 계정 문제 아님) / `[계정 오류 AUTH_FAIL]` / `[기타 오류]` 로 나뉩니다. 상태 값·`result.tsv`·`retry.txt` 규칙은 그대로입니다.
- `VM_research.tsv` 수동 보정 2건: Lenovo 값 `Enabled|Enable`·`Disabled|Disable` 둘 다 허용, SD650 V3 hyper_threading 대체 후보 `Processors_HyperThreading`. `map_bios_attrs.ps1` 로 재생성하면 덮어써집니다.
- FIRST_RUN 1번(Dell `Performance` ↔ `PerfOptimized`): 조사 데이터의 레지스트리 값이 `PerfOptimized` 이므로 데이터 기준으로 해소했습니다. 실장비 값 대조는 여전히 권장합니다.
- **Redfish `result.tsv`·`fail.tsv`·`merged_result.tsv` 에 `protocol`(항상 `json-redfish`)·`mgmt_version` 열 추가** (`bios_version` 바로 뒤, 12열 → 14열). 점검이 끝난 호스트마다 Manager 리소스를 1회 더 GET 합니다(읽기 전용 허용목록 안). 값은 Manager 의 Model·FirmwareVersion 이며 못 읽으면 `-`. v0.1.0 의 12열 결과는 `-retry-from` 이 읽어 새 형식으로 병합합니다(호환 테스트 포함). **열 위치로 `result.tsv` 를 읽는 외부 스크립트·엑셀은 수정해야 합니다.**
- UCSM system_profile 은 후보 2개(`vpCPUPerformance=hpc`, `vpEnergyPerformance=performance`)를 각각 별도 항목으로 점검합니다(매핑 TSV 에 행 추가, 한 항목에 여러 행 허용).
- 문서: README(VM_research·UCSM 사용법 2.9절, 2순위 계정 2.10절, 테스트케이스 2.11절, 서브커맨드·플래그·래퍼 표), `bios_json/standard_map/README.md`(XML 점검기 존재 반영), FIRST_RUN(확인 항목 18~25, 26~30 추가), ARCHITECTURE(`ucsm` 위치, `fallback.go`, “추후 확장”: 계정 생성 설계 메모), 사용법.txt(UCSM 절, 2순위 계정·테스트케이스 절), PR_CHECKLIST(테스트케이스 항목).

### 검증 (2026-10-10, 랩)

| 항목 | 결과 |
|---|---|
| 랩 .58 (Go 1.26.5) | `go vet ./...`·`go test ./...` 통과. `bash testcase/rf_fallback_case.sh` 통과(6개 시나리오 모두 PASS, SKIP 0) |
| 랩 .60 (Go 1.20.14) | build·vet·test 통과 (Go 1.20 호환 확인). `testcase/rf_fallback_case.sh` 를 기본 바이너리와 `RF_FORCE_OS6=1`(`*_os6`) 로 각각 통과 |
| 바이너리 재빌드 | `bin/biostool` (Go 1.26.5), `bin/biostool_os6` (Go 1.20.14), `bin/mockbmc`, `bin/mockbmc_os6` 를 다시 빌드해 함께 커밋 |
| 실제 UCSM 장비 | 조회하지 않음 (미확인) |

랩으로 소스를 보낼 때 Windows 작업 트리의 Go 파일은 CRLF 이므로 LF 로 바꿔 보내야 `TestModeSetOnlyInSetPath` 가 통과합니다(저장소 blob 은 LF).

빌드 완료 바이너리 (v0.2.0 후보, v0.1.0 항목의 해시와 별도):

| 파일 | 빌드 | 크기(바이트) | sha256 |
|---|---|---|---|
| `bin/biostool` | Go 1.26.5 | 7479458 | `cc1439a4d424ab901368105413e4d4338ce0f3aa21f4ba8ad49d69ccb9612622` |
| `bin/biostool_os6` | Go 1.20.14 | 6111232 | `210249522cd8ee9ede3cc36b10606797724f46310cec4e6010db850467ca5877` |
| `bin/mockbmc` | Go 1.26.5 | 7237794 | `41b6b9a69fbcce12e49ddf09d7823a31cfdcf55f26eeb06ee2988693dab45c97` |
| `bin/mockbmc_os6` | Go 1.20.14 | 5689344 | `8f5e997045fee74b55d71ab88bfa00b2985dcb79561a5235710caacb12c5fc49` |

### 알려진 한계 (2순위 계정)

- **실제 BMC 에서 확인하지 않았습니다.** 비인증 ServiceRoot 가 벤더(`Vendor`·`Oem`)를 돌려주는지, 보안 강화로 ServiceRoot 가 막힌 BMC, 로그인 실패 횟수와 잠금 정책, Basic 인증 BMC 에서의 동작은 [FIRST_RUN.md](FIRST_RUN.md) 26~29 항목입니다. 레지스트리 허용값의 실제 표기(`Enable` 대 `Enabled`)는 30 항목입니다.
- 비인증 ServiceRoot 가 막힌 BMC 는 벤더를 식별하지 못해 예비 계정을 시도하지 않고 `AUTH_FAIL` 로 남습니다(다른 벤더 계정을 돌려가며 넣지 않음).
- 계정 생성·변경의 한계는 아래 “알려진 한계 (계정 생성·변경)” 입니다.
- `mockbmc` 에 `-open-serviceroot` 플래그를 추가했습니다(비인증 ServiceRoot 에 응답, 벤더 식별·2순위 계정 시험용). 기본은 꺼짐(401)이며 실제 BMC 의 설정과는 무관한 mock 전용 옵션입니다.

### 알려진 한계 (계정 생성·변경)

- **실제 BMC·UCSM 에서 확인하지 않았습니다.** 벤더별 생성·변경 방식은 `id_json` 의 문서·공개 스크립트 근거입니다(사양상 미확인 방식도 Y 로 적용되며 결과 `warn` 열에 경고). 첫 실장비는 1대부터 `-dry-run` 으로 본문을 확인하십시오. [FIRST_RUN.md](FIRST_RUN.md) 31~37.
- 관리자 역할 이름은 BMC 의 Roles 컬렉션에서 `Administrator`→`Admin`→`admin` 순으로 고르고, 읽지 못하면 후보를 순서대로 보냅니다. Cray 의 `PasswordChangeRequired` 는 `false` 를 보내지만 실제 동작은 미확인입니다.
- 비밀번호 정책(길이·복잡도)은 사전 검사하지 않고 BMC 응답(`REJECTED`)으로만 압니다. `$ ? =` 처럼 UCSM 이 금지하는 문자도 마찬가지입니다.
- 생성 검증은 로그인 1회입니다. BMC 가 새 계정을 잠시 뒤에 활성화하면 거짓 `VERIFY_FAIL_ROLLED_BACK` 이 날 수 있습니다(다시 실행하면 됨).
- 붙여넣기 거부는 완전하지 않습니다(터미널이 키 입력과 붙여넣기를 구분하지 못하는 환경에서는 안내 문구만 있음).
- 동시 처리 100(최대 300)은 실측 값이 아니며 첫 실행 로그로 조정합니다. RHEL6 커널(2.6.32)·bash 4.1 에서의 동작은 확인하지 못했습니다.
### 알려진 한계 (UCSM 및 프로파일)
- **실 UCSM 미확인.** 응답 형태(outCookie·errorCode), 블레이드 dn·PID 매칭(`ucsmModelKey`), 실효 설정 위치(`<blade dn>/bios/bios-settings/…`)는 [FIRST_RUN.md](FIRST_RUN.md) 18~20 항목입니다.
- BIOS 정책(`bios-prof-*`)은 보지 않고 서버에 실제 적용된 값만 봅니다.
- `biosPlatformDefaults` 를 조회하지 않습니다. 현재값이 `platform-default` 이면 OK 로 추측하지 않고 사유에 확인 안내를 붙입니다.
- 세션 갱신이 없습니다. 긴 실행 중 세션 만료(errorCode 552 등)는 `UNSUPPORTED` 로 보일 수 있습니다.
- 재시도 기능이 없습니다(실패한 UCSM 은 `-user` 로 다시 실행). 랙 서버(computeRackUnit)는 대상이 아닙니다.
- 매핑 TSV 의 모든 행이 `verified=N` 이라 불일치는 `FAIL` 이 아니라 `UNVERIFIED` 로 보입니다.
- `VM_research.tsv` 의 값(Lenovo `Enabled`/`Enable`, HPE iLO6 허용값, SR630/650/SD530 `llc_prefetch`, SR645/675 V3 `sub_numa_cluster`, XE9780 `LogicalProc`, Supermicro 속성명)은 실장비에서 확인하지 않았습니다. FIRST_RUN 19~25 항목입니다.

## [0.1.0] - 2026-10-08

BMC(Redfish)의 BIOS 표준값을 점검하고 승인된 항목만 Pending 으로 설정하는 도구의 첫 릴리스입니다. **실제 BMC 에 접속해 본 적이 없고** 모든 검증은 합성 mock 과 `-from-dump` 로 했습니다(아래 “알려진 제한”, [FIRST_RUN.md](FIRST_RUN.md)).

### 추가 — 단계별 기능

- **골격(단계 1)**: `bios.conf`(알 수 없는 키·conf 안의 비밀번호는 오류)·`user.txt` 파싱, `/etc/hosts` 의 `이름-m` 해석(`IP`/`이름-m`/`이름`, `:포트`), AES-256-GCM 비밀번호 암복호화(`pass.enc`+`key.bin`, 패스워드변경자동화 방식 재사용), bash 래퍼(`bios_check.sh`·`xml.sh`·`all_bios_check.sh`·`encrypt.sh`·`lib.sh`)와 빌드 스크립트. 래퍼는 커널 메이저 버전으로 `bin/biostool`(os8)/`bin/biostool_os6`(RHEL6)을 자동 선택하고 RHEL6 의 bash 4.1 에서 동작.
- **Redfish 클라이언트(단계 2)**: 호스트당 세션 1회·자기 세션만 삭제, **호출 허용목록**(`checkAllowed`/`checkBody`: GET 은 로그·Actions 제외, POST 는 세션과 Dell 설정 Job 만, PATCH 는 `Bios/Settings|Pending` 만, DELETE 는 자기 세션만), 타임아웃·재시도(GET·세션 연결 실패만)·지수 백오프, 401 즉시 중단·재시도 금지, 오류 상태 분류(`UNREACHABLE`·`TIMEOUT`·`BMC_ERROR`·`AUTH_FAIL`·`UNSUPPORTED`·`HTTP_ERROR`), 오류 상세의 비밀번호·토큰 마스킹. 보안 리뷰 지적(F1~F9) 반영.
- **mock BMC(단계 3)**: `internal/mockbmc` + `cmd/mockbmc`(`mockbmc.sh`), `testdata/` 합성 트리 6종(Dell R660, HPE DL360 Gen11/Gen10, Lenovo SR650 V3, Cisco C220 M7, Supermicro X12), 요청 기록(`Writes`·`LogHits`·`Sessions`)·장애 주입.
- **사전조사(단계 4)**: `biostool dump`/`xml.sh` — GET 전용 좁은 순회(호스트당 120경로 상한, LogServices 제외), `dumps/<vendor>/<model>/<biosver>/<host>/…` JSON 저장, `index.tsv`, 사람이 읽고 전달할 짧은 요약(`--compact` 지원).
- **점검(단계 5)**: `biostool check`/`bios_check.sh` — 프로파일 TSV(표준 4항목+추가 항목, `A|B` 허용값, 모델 정규화, `*` 폴백), 병렬 점검, 상태 분류(`OK`·`PENDING_OK`·`FAIL`·`UNVERIFIED`·`PENDING_EXISTS`·`MAPPING_MISSING`·`PENDING_NO_JOB`), 결과 TSV(`result.tsv`·`ok.txt`·`fail.tsv`·`retry.txt`·`run_info.txt`), 터미널 리포트, `-from-dump`, MAPPING_MISSING 모델의 덤프·요약 자동 저장.
- **수천 대 규모(단계 5 확장)**: `mockbmc.Farm`(가상 BMC 수천 대를 한 리스너에), 동시 접속 제어, **AUTH_FAIL 차단기**(`auth_fail_stop`, 기본 3: 처음 N 대 직렬 웜업 → 성공하면 병렬, 누적되면 중단하고 `SKIPPED_AUTH_STOP`).
- **전체 비교(단계 5b)**: `biostool allcheck`/`all_bios_check.sh` — `diff.txt` 기준 호스트와 `user.txt` 대상을 BMC 모델로 자동 분류해 같은 모델끼리 Bios Attributes 전체 비교(`ignore_attrs.txt`·내장 제외 목록), `DIFF`/`ONLY_REF`/`ONLY_HOST`, `NO_REFERENCE`·`REF_UNREACHABLE`·`REFERENCE`, 특이사항(`BIOS_VER_DIFF`·`MULTI_REF`·`DIFF_TXT_MODEL_MISMATCH`), 읽기 전용.
- **설정(단계 6)**: 점검 후 `Y` 일 때만 Pending 설정, `-dry-run`(보낼 PATCH·Job 본문 출력, 읽기 전용 클라이언트), 재조회 후 쓰기(`ALREADY_OK`·`CHANGED`·`PENDING_EXISTS`), 레지스트리 사전검증(`SKIPPED_READONLY`·`INVALID_VALUE`), 시스템 프로파일 종속 처리(`DEPENDS_ON_PROFILE`), Dell 은 BIOS 설정 Job 판별(`PENDING_NO_JOB`)·자동 생성 안 됐을 때만 Job 최대 1회, 반영 재조회(`APPLIED`/`APPLY_UNCONFIRMED`), 같은 BMC 중복 대상 방지(`DUPLICATE_TARGET`), `apply_result.tsv`·`applied.txt`·`apply_failed.txt`·`apply_requests.txt`. 보안 리뷰 지적 반영(`*` 행의 `verified=Y` 금지 등).
- **재시도(단계 7)**: `-retry-from` — 이전 결과의 `retry.txt` 대상만 다시 실행하고 `merged_*` 로 병합(이전 폴더는 읽기만, 재시도 여러 번 연쇄 가능, check·allcheck 공통).
- **빌드·배포(단계 8)**: `bin/biostool`(os8)·`bin/biostool_os6`(RHEL6, Go 1.20.x 정적)를 **저장소에 커밋**(회사 환경에 Go 없음), 두 바이너리의 mock 대상 결과 비교.
- **문서(단계 9)**: README(빌드·설치·사용·옵션·상태 코드·Disclaimer·전역 명령어), ARCHITECTURE, WORKFLOW+`workflow*.svg`, FIRST_RUN, PR_CHECKLIST, CHANGELOG, 사용법.txt, `setup.sh`(오프라인 빌드), 저장소 루트 `.github/workflows/redfish-ci.yml`.

### 안전장치

- 재부팅·즉시 적용(`ApplyTime=Immediate`)·Reset·ClearLog·로그 조회·남의 세션/Job 삭제는 **경로 자체가 허용목록에 없어** 구조적으로 불가능(전송 전 차단).
- 설정은 `set.go` 한 곳뿐이며 프로파일에서 **모델을 지정한 `verified=Y` 행**·Dell/HPE/Lenovo 만, 호스트당 PATCH 1회·재시도 없음. 남의 Pending/Job 은 건드리지 않음(`PENDING_EXISTS`).
- 비대화형 표준입력의 Y 는 N 으로 처리(`-stdin-ok` 로만 예외, 경고 출력).
- 계정 잠금 방지: AUTH_FAIL 재시도 금지 + 차단기. 비밀번호는 인자·로그·TSV 에 남기지 않고 결과 파일은 0600.

### 문서 단계에서 고친 것

- `allcheck.go` 의 `diff.txt`·`ignore_attrs.txt` BOM 제거가 `"\ufeff"` 대신 문자열 `Feff` 로 들어가 있던 버그 수정(윈도우 메모장 BOM 이 붙은 파일의 첫 줄 인식 실패, `Feff` 로 시작하는 호스트명 잘림). 테스트도 같은 오류로 통과하고 있어 함께 바로잡음.
- 내부 버전 문자열 `toolVersion` 을 `0.4.0-dev` → `0.1.0` 으로 정리(`run_info.txt`·`dump_meta.json` 에 기록되는 값).

### 알려진 제한

- **실장비 미검증.** 속성 이름·허용값·Settings 경로·Dell Job 동작은 모두 추정이며 `testdata/` 는 합성 자료입니다. 확인 항목 17건은 [FIRST_RUN.md](FIRST_RUN.md) 에 정리했고, `profiles/VM.tsv` 는 엑셀 표의 시작값(전부 `verified=N`)입니다.
- 엑셀 값 3건(Dell `Performance`↔`PerfOptimized`, HPE `ProHyperthreading` 철자, `HighPerformanceCompute(HPC)` 표기)과 Cisco CIMC/UCSM 구분, Supermicro Settings 경로, Lenovo `Bios/Pending` 은 미확정.
- 쓰기는 Dell·HPE·Lenovo 만. Cisco·Supermicro·Cisco UCSM 관리형·Supermicro X11 이하는 점검만(안 되면 `UNSUPPORTED`).
- 구형 BMC(TLS 1.0/1.1)에는 연결할 수 없습니다(TLS 1.2 이상). `UNREACHABLE` 의 원인(연결 거부·DNS·TLS 실패)은 화면·결과 파일에 나오지 않습니다.
- 실제 RHEL6 커널(2.6.32)에서의 `bin/biostool_os6` 기동은 확인하지 못했습니다(랩 커널 4.18, CentOS 6 userland 컨테이너까지 확인).
- 실제 BMC 응답 지연에서의 소요 시간은 미측정(mock 은 3,000대를 3초대에 처리).

### 검증 현황 (2026-10-08, 랩에서 실행)

| 항목 | 결과 |
|---|---|
| 랩 .58 (Go 1.25.10, Rocky/RHEL8) | `go vet ./...` 통과, `go test ./... -count=1` 통과 (최상위 테스트 210 PASS / 0 FAIL / 0 SKIP, 서브테스트 89 PASS) |
| 랩 .60 (Go 1.20.14) | `go vet ./...`·`go build ./cmd/biostool` 통과, `go test ./... -count=1` 통과 (210 PASS / 0 FAIL / 0 SKIP) → Go 1.20 호환 확인 |
| `bash setup.sh` | .58(Go 1.25.10)·.60(Go 1.20.14) 모두 성공, `vendor/` 없이 `-mod=vendor` 동작 확인. **재빌드 결과가 커밋된 바이너리와 sha256 이 같음**(.58 의 `setup.sh` = `bin/biostool`, .60 의 `build_os6.sh` = `bin/biostool_os6`; .60 에서 `setup.sh` 를 돌린 결과는 `bin/biostool_os6` 와 같음 → os6 바이너리는 Go 1.20.14 산출물). go 가 없으면 안내 후 종료코드 2 |
| 수천 대 규모 | `TestScaleCheckThousands`: mock 3,000대(미등록 30·5xx 30·FAIL 주입 90), 동시 100 — doCheck 3.16초, 힙 최대 36.2 MiB, 고루틴 최대 462 → 종료 후 3, FD 최대 212, 결과 행 수 = 호스트×항목 |
| 허용목록·로그 안전 | 보안 테스트(`redfish_security_test.go`·`set_security_test.go`) 통과, mock 의 `LogHits`=0, 호스트당 세션 생성 1·삭제 1 |
| 바이너리 e2e | 번들된 `bin/biostool` 로 mock 에 대해 점검 → dry-run → Y 적용(`APPLIED`) → 재점검(`PENDING_OK`) → 사전조사 → 전체 비교 → `-from-dump` → `-retry-from` → AUTH_FAIL 차단기를 랩에서 실행, `사용법.txt` 의 mock 연습 블록도 그대로 실행해 성공. os8 ↔ os6 바이너리의 결과 파일 일치 비교는 단계 8 구현 보고 기준이며 이번에 다시 실행하지는 않음 |
| RHEL6 userland | CentOS 6.10 컨테이너(bash 4.1.2)에서 래퍼 5종 `bash -n` 통과, `bin/biostool_os6 help` 동작(커널은 호스트 4.18) |
| **실장비** | **없음 (미검증)** |

빌드 완료 바이너리 (문서 단계에서 발견한 BOM 처리 버그·내부 버전 문자열 수정 후 재빌드한 값; `bin/biostool` = Go 1.25.10 / `bin/biostool_os6` = Go 1.20.14, 둘 다 정적):

| 파일 | 크기(바이트) | sha256 |
|---|---|---|
| `bin/biostool` | 6811832 | `fc7c54e699878f2b0ea322d27077a953396bfd1fb6a904a2e8fbde3f99d0ae67` |
| `bin/biostool_os6` | 5697536 | `258897877b97b78c21ca1e466e9bf883f1847704ea3a2ac8db8deae4d8263546` |

## 버전 태그

배포 시점마다 태그를 남기고, 태그 메시지에 CHANGELOG 의 어느 항목까지 포함하는지 적습니다. (태그는 아직 만들지 않았습니다. 커밋·푸시 후 아래 명령을 실행하십시오.)

```bash
git tag -a v0.1.0 -m "redfish BIOS 표준값 점검·설정 도구 첫 릴리스 (CHANGELOG 2026-10-08 항목)"
git push origin v0.1.0
```
