# 통합관리툴(toolhub, 명령 mn·mnc)은 무엇이고 어떻게 쓰나요? {#toolhub}

통합관리툴 `toolhub` 는 관리 서버의 도구 폴더를 한 화면에 모아 보여 주고, 고른 도구의 폴더로 **지금 쓰는 셸을 바로 이동**시키는 도구입니다. 명령은 `mn`(화면)과 `mnc`(화면 없이 목록)입니다.

- 예전 bash 스크립트 `mn` 을 대체합니다. `dir.conf` 형식과 경로 번호는 예전과 같습니다.[](source:readme)
- 도구마다 **추천 작업**(질문 → 명령 → 설명)을 보여 줍니다. HPC·공통 도구 19개의 추천 작업 60개가 바이너리에 들어 있습니다.
- "1000대 서버의 ldap 설정파일을 그룹별로 확인하려면?" 같은 질문으로 맞는 작업과 옵션 설명을 찾습니다. AI 없이 코드만으로 동작합니다.
- toolhub 는 명령을 **실행하지 않고 보여 주기만** 합니다. 복사해 쓰기 전에 호스트 파일과 옵션을 확인합니다.

@answer scope="toolhub v0.4.0(2026-12-17, toolhub 브랜치 56246bc8) 기준 · RHEL 8.10 관리 서버, csh/tcsh/bash · 화면은 시험용 dir.conf 로 실제 toolhub_os8 를 실행한 결과(이동 횟수는 시험값)"
@meta locale=ko
@source readme title="README.md (master .claude/HPC/toolhub)" path=.claude/HPC/toolhub/README.md
@source install title="install.sh: 설치·되돌리기·--dir 공유 폴더 설치" path=install.sh
@source mnsh title="mn.sh: 래퍼, check 점검" path=mn.sh

## 0. 도구 요약 (핵심 사실) {#summary}

@facts id=th-facts
| 도구 이름 | 통합관리툴 `toolhub` (명령 `mn`, `mnc`) |
| 버전 | v0.4.0 (2026-12-17) |
| 배포 파일 | `toolhub_os8`(정적 바이너리), `mn.sh`(래퍼), `install.sh`, `profile.d/mn.csh`, `profile.d/mn.sh`, `recommend.conf.sample` |
| 하는 일 | `dir.conf` 의 도구 목록을 보여 주고, 고른 경로로 현재 셸을 이동합니다. 도구별 추천 작업과 질문 검색을 제공합니다. |
| 화면 | 탭 2개: `툴 목록`, `추천작업`. 키보드만으로 모든 동작을 합니다. 마우스는 선택입니다. |
| 명령 실행 | 하지 않습니다. 추천 작업의 명령을 터미널에 출력만 합니다. {good:실행 없음} |
| 설정 파일 | `dir.conf`(도구 목록, 예전 `mn` 형식), `recommend.conf`(선택, 현장 추가용) |
| 설치 방법 | root 설치(`sudo ./install.sh`) 또는 root 없이 공유 폴더 설치(`bash install.sh --dir <폴더>`) |

## 1. 어떤 일을 하려면 어떤 명령을 실행하나? (명령 찾기) {#commands}

| 하려는 일 | 명령 |
| --- | --- |
| 화면을 연다 | `mn` |
| 도구 목록만 출력한다 | `mnc` |
| 경로 번호 3 으로 이동한다 | `mnc 3` (또는 `mn 3`) |
| 이름·설명으로 찾아 이동한다 | `mnc gossh` (경로가 하나만 맞으면 바로 이동) |
| 추천 작업이 있는 도구를 본다 | `mnc -r` |
| gossh 의 추천 작업을 모두 본다 | `mnc -r gossh` |
| gossh 추천 작업 1번의 명령만 출력한다 | `mnc -r gossh 1` |
| 질문으로 작업을 찾는다 | `mnc -q "1000대 서버의 ldap 설정파일을 그룹별로 확인하려면?"` |
| 마우스 없이 화면을 연다 | `mn --no-mouse` |
| 설치 상태를 점검한다 | `bash /usr/local/lib/toolhub/mn.sh check` |
| 도움말을 본다 | `mn -h` |

## 2. 처음 사용하기 전에 무엇을 준비하나? (설치) {#install}

설치 방법은 두 가지입니다. 빌드는 필요 없습니다. 배포 파일 6개를 같은 폴더에 둡니다.

| 방법 | 명령 | 하는 일 |
| --- | --- | --- |
| root 설치 | `sudo ./install.sh` | 예전 `mn` 을 `/usr/local/lib/toolhub/backup-orig/` 로 옮기고, 파일을 `/usr/local/lib/toolhub/` 와 `/etc/profile.d/` 에 둡니다. |
| 공유 폴더 설치 (v0.4.0) | `bash install.sh --dir /nfs/계정/toolhub` | root 없이 그 폴더에 파일과 훅(`mn.csh`, `mn.bash`)을 만듭니다. `/etc`, `/usr/local` 은 건드리지 않습니다. |
| 되돌리기 | `sudo ./install.sh --uninstall` | 설치한 파일을 지우고 예전 `mn` 을 제자리로 되돌립니다. `dir.conf` 는 그대로 둡니다. |

@steps id=install-steps
| i1 | 파일 풀기 | 배포 파일을 관리 서버의 한 폴더에 풉니다. 실행 권한이 없으면 `chmod +x install.sh mn.sh toolhub_os8` 를 실행합니다. |
| i2 | 설치 | root 이면 `sudo ./install.sh`, 공유 폴더이면 그 계정으로 `bash install.sh --dir <폴더>` 를 실행합니다. 끝에 되돌리는 방법이 출력됩니다. |
| i3 | 셸에 훅 읽기 | 다시 로그인하거나 `source /etc/profile.d/mn.csh`(bash 는 `mn.sh`)를 실행합니다. 공유 폴더 설치는 각 사용자의 `~/.cshrc` 끝에 한 줄을 넣습니다. |
| i4 | 점검 | `bash <설치폴더>/mn.sh check` 로 설치 파일·훅·`~/.mn_cd` 쓰기를 점검합니다. |

```csh title="공유 폴더 설치 후 각 사용자의 ~/.cshrc 끝에 넣는 줄"
if ( -r /nfs/계정/toolhub/mn.csh ) source /nfs/계정/toolhub/mn.csh
```

`dir.conf` 는 `$MN_CONF` → 바이너리 옆 `dir.conf` → `/etc/dir/dir.conf` 순서로 찾습니다. 어디에도 없으면 오류로 끝내지 않고 빈 목록과 안내로 열립니다(v0.4.0). 이때도 추천작업 탭과 질문 검색은 됩니다.

## 3. 툴 목록 화면은 어떻게 보이나? {#screen-list}

`mn` 을 실행하면 `툴 목록` 탭이 열립니다. 경로 항목에는 번호가 붙고, 번호를 치고 Enter 를 누르면 그 폴더로 이동합니다. 오른쪽 아래 `자주 검색됨` 은 팀 전체가 목록에서 폴더로 이동한 횟수입니다.

@image id=shot-list path=term_toolhub_list.png alt="mn 툴 목록 화면: 경로 번호, 설명, 자주 검색됨" caption="툴 목록: [7] gossh 를 고른 상태. 아래 줄에 [ 이동 ] [ 추천 ] 버튼, 오른쪽 아래에 자주 검색됨 순위"

- 이동은 예전 `mn` 과 같은 방식입니다. `$HOME/.mn_cd` 에 `cd "<경로>"` 를 쓰고, 별칭(csh)이나 함수(bash)가 그 파일을 읽어 현재 셸을 옮깁니다.
- 훅 없이 `mn.sh` 나 `./toolhub_os8` 을 직접 부르면 현재 셸을 옮길 수 없으므로, 고른 폴더에서 새 셸을 엽니다. `exit` 하면 원래 셸로 돌아갑니다.
- `자주 검색됨` 은 창이 가로 약 120칸보다 좁으면 보이지 않습니다. 기록 파일 `mn_stats.log` 에 쓸 수 없으면 기록만 건너뛰고 이동은 됩니다.

## 4. 추천작업 탭과 질문 검색은 어떻게 쓰나? {#screen-rec}

`r` 을 누르거나 `[ 추천 ]` 을 누르면 그 도구의 추천 작업이 열립니다. 작업을 고르면 아래에 명령(`A`), 옵션 설명(`O`), 설명(`D`)이 보입니다. Enter 를 누르면 명령을 터미널에 출력하고 끝납니다.

@image id=shot-rec path=term_toolhub_rec.png alt="mn 추천작업 탭: gossh 추천 작업 10개와 명령·옵션 설명" caption="추천작업: gossh 탭. 1번을 고르면 아래에 명령과 옵션 -w 설명이 보입니다."

`/` 를 누르면 2번째 줄 검색창에 질문이나 낱말을 입력합니다. 입력하는 대로 모든 도구의 작업에서 결과가 바뀝니다. 한글은 F2 로 한/영을 바꿔 입력합니다.

@image id=shot-search path=term_toolhub_search.png alt="추천작업 질문 검색: ldap 입력 결과 7건" caption="질문 검색: ldap 을 입력한 결과. gossh, ldap_check, ldap_setting 의 작업이 함께 나옵니다."

화면 없이 같은 검색을 하려면 `mnc -q "질문"` 을 씁니다. 맞는 작업 5개와 명령·옵션 설명을 출력합니다.

@image id=shot-q path=term_toolhub_q.png alt="mnc -q 질문 검색 출력" caption="mnc -q: 결과 1번이 gossh -b 로 설정 파일을 그룹별로 비교하는 작업입니다."

## 5. 화면에서 쓰는 키는 무엇인가? {#keys}

| 키 | 동작 |
| --- | --- |
| ↑/↓, `j`/`k` | 이전/다음 행 |
| PgUp/PgDn, Home/End, `g`/`G` | 한 페이지, 첫/마지막 행 |
| 숫자 + Enter | 툴 목록: 그 경로 번호로 이동. 추천작업: 그 Q 번호 실행 |
| Enter | 고른 행의 동작 |
| Tab | 툴 목록 ↔ 추천작업 |
| ←/→ | 추천작업에서 도구 탭 바꾸기 |
| `r` | 고른 도구의 추천 작업 열기 |
| `/` | 검색 (툴 목록: 필터, 추천작업: 질문 검색) |
| F2 | 검색 중 한/영 바꾸기 (`MN_HANGUL_KEY=f3` 등으로 바꿀 수 있음) |
| `?` | 도움말 |
| `q`, Esc | 한 단계 뒤로. 첫 화면에서는 종료 |
| Ctrl+C | 바로 종료 (터미널은 되돌림) |

마우스로는 탭 이름 클릭, 행 클릭(다시 클릭하거나 두 번 클릭하면 실행), 휠 스크롤, `[ 이동 ]`·`[ 추천 ]` 버튼을 쓸 수 있습니다. 글자를 복사하려면 GNOME Terminal 에서 Shift+드래그 합니다.

## 6. 설정 파일은 어떻게 적나? {#config}

`dir.conf` 는 예전 `mn` 형식 그대로입니다. toolhub 는 읽기만 하고 바꾸지 않습니다.

```text title="dir.conf 예시 (시험값)"
# 주석
[HPC]
/appl/tools/pm_monitor | OS 설치 모니터링
~/work/config_check    | os 체크 스크립트

[툴사용법/공통]
gossh | gossh -w a "uptime"
```

- `/` 나 `~` 로 시작하는 이름은 경로 항목입니다. 파일 순서대로 1, 2, 3, … 번호를 받습니다.
- 그 밖의 항목은 일반 항목(도구 이름, 명령, 메모)입니다.
- 현장에만 있는 도구의 추천 작업은 `dir.conf` 와 같은 폴더의 `recommend.conf` 에 적습니다. 형식은 `recommend.conf.sample` 에 있습니다. 내장 목록 위에 합쳐집니다.

## 7. 문제가 생기면? {#trouble}

| 증상 | 조치 |
| --- | --- |
| 설치했는데 예전 `mn` 이 실행된다 | 열려 있는 셸이 예전 별칭을 씁니다. 다시 로그인하거나 `source /etc/profile.d/mn.csh` 를 실행합니다. |
| `mn` 이 `Command not found` | 셸이 훅을 아직 읽지 않았습니다. `source /etc/profile.d/mn.csh` 를 실행합니다. 새 로그인에서도 없으면 `mn.sh check` 의 `csh 로그인` 줄을 봅니다. |
| `mn` 을 입력해도 폴더가 안 바뀐다 | `bash /usr/local/lib/toolhub/mn.sh check` 로 훅과 `~/.mn_cd` 쓰기를 점검합니다. |
| 목록이 비고 `dir.conf 가 없어 빈 목록입니다` | 안내에 나온 곳에 `dir.conf` 를 만들거나 `setenv MN_CONF /경로/dir.conf` 를 실행합니다. |
| 프로그램이 죽은 뒤 터미널이 이상하다 | `reset` 을 입력하고 Enter 를 누릅니다. |
| tmux/screen 에서 마우스가 안 된다 | tmux 는 `set -g mouse on`. 키보드는 항상 됩니다. 또는 `mn --no-mouse`. |
| 추천 탭 이름 뒤에 `(목록에 없음)` | 그 도구가 `dir.conf` 에 없습니다. 추천 작업과 검색은 그대로 됩니다. |

## 8. 자주 묻는 질문 (FAQ) {#faq}

| 질문 | 답 |
| --- | --- |
| 예전 mn 의 번호를 그대로 쓸 수 있나요? | 예. `dir.conf` 를 그대로 읽고 경로 번호도 같습니다. `mn 3` 도 예전처럼 동작합니다. |
| 추천 작업의 명령을 대신 실행하나요? | 아니요. 터미널에 출력만 합니다. 복사해 실행하기 전에 호스트 파일과 옵션을 확인합니다. |
| root 권한 없이 쓸 수 있나요? | 예. v0.4.0 의 `bash install.sh --dir <공유폴더>` 로 설치하고 각 사용자가 `~/.cshrc` 에 한 줄을 넣습니다. |
| 예전 mn 으로 되돌릴 수 있나요? | 예. `sudo ./install.sh --uninstall` 이 예전 파일을 `backup-orig/` 에서 되돌립니다. |
| 자주 검색됨 기록을 지우려면? | `: > /etc/dir/mn_stats.log` (root). 공유 폴더 설치는 그 폴더의 `mn_stats.log` 입니다. |
