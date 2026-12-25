# toolhub (명령 `mn`, `mnc`) — HPC 도구 모음 TUI

관리 서버에 있는 도구를 한 곳에 모아 보여 주고, 고른 도구의 폴더로 현재 셸을 이동시키는 도구입니다. 도구마다 추천 작업(질문과 명령)도 보여 주고, "1000대 서버의 ldap 설정파일을 그룹별로 확인하려면?" 같은 일반 질문으로 맞는 작업과 옵션 설명을 찾아 줍니다(AI 없이 코드만으로 동작). HPC·공통 도구 18개의 추천 작업 58개가 바이너리에 내장되어 있습니다. 예전 bash 스크립트 `mn` 을 **대체**합니다. 설치하면 `mn` 은 TUI(화면)이고, `mnc` 는 화면 없이 목록만 출력합니다.

Go 표준 라이브러리만 쓰는 바이너리(`toolhub_os8`) + bash 래퍼(`mn.sh`) 한 쌍입니다. 외부 모듈이 없으므로 `vendor/` 가 없습니다. 대상은 RHEL 8.10 관리 서버(csh/tcsh 로그인, GNOME Terminal, 폐쇄망)입니다.

> 구조: [ARCHITECTURE.md](ARCHITECTURE.md) · 변경 시 점검: [PR_CHECKLIST.md](PR_CHECKLIST.md) · 변경 이력: [CHANGELOG.md](CHANGELOG.md) · 시험 명령 모음: [사용법.txt](사용법.txt) · 계획: [계획서.md](계획서.md)

⚠️ **주의사항 (Disclaimer)**
본 도구는 100% 신뢰하기보다는 참고용(보조 도구)으로 사용하는 것을 권장합니다. 추천 작업의 명령은 예시입니다. toolhub 는 명령을 실행하지 않고 보여 주기만 하므로, 복사해 실행하기 전에 호스트 파일 이름과 옵션이 현재 작업에 맞는지 직접 확인하세요.

## 1. 빌드 및 설치 방법

### 1.1 폐쇄망(회사) 환경 — 빌드 불필요

회사 서버에는 Go 가 없습니다. 빌드된 `toolhub_os8`(linux/amd64 정적 바이너리)을 저장소에 함께 커밋해 두었습니다. 폴더를 통째로 옮기면 됩니다.

```bash
# 인터넷이 되는 환경에서 폴더를 압축 (저장소의 toolhub 브랜치 또는 .claude/HPC/toolhub)
tar czf toolhub.tar.gz toolhub
# 폐쇄망 서버에서
tar xzf toolhub.tar.gz
cd toolhub
chmod +x install.sh mn.sh toolhub_os8      # 실행 권한이 빠졌을 때만
sudo ./install.sh                          # root 로 실행
```

설치가 하는 일:

1. **처음 설치할 때만** 예전 `mn` 파일을 `/usr/local/lib/toolhub/backup-orig/` 로 **옮겨 둡니다**(삭제하지 않습니다).
2. `mn.sh`, `toolhub_os8` 을 `/usr/local/lib/toolhub/` 에 복사합니다.
3. 셸 훅 `mn.csh`, `mn.sh` 를 `/etc/profile.d/` 에 복사합니다(예전 훅과 파일 이름이 같으므로 대체됩니다).
4. `dir.conf` 는 만들지도 바꾸지도 않습니다. 추천 작업은 바이너리에 내장되어 있어 `recommend.conf` 가 없어도 됩니다. `recommend.conf` 는 **없을 때만** 형식 안내 샘플(`recommend.conf.sample`, 전부 주석)을 `/etc/dir/` 에 복사합니다.
5. 끝에 되돌리는 방법을 출력합니다.

이미 열려 있는 셸은 예전 별칭을 그대로 씁니다. **다시 로그인**하거나 아래를 실행하세요.

```csh
source /etc/profile.d/mn.csh      # csh/tcsh
```
```bash
source /etc/profile.d/mn.sh       # bash
```

### 1.2 되돌리기 (예전 `mn` 복원)

```bash
sudo ./install.sh --uninstall
```

- 설치한 파일(`mn.sh`, `toolhub_os8`, toolhub 훅)을 지웁니다. `# toolhub-hook` 표시가 없는 `/etc/profile.d/mn.*` 는 지우지 않습니다.
- `backup-orig/` 의 예전 파일을 제자리로 되돌립니다: `/usr/local/bin/mn`, `/usr/local/bin/mn-restore`, `/etc/profile.d/mn.csh`, `/etc/profile.d/mn.sh`. 제자리에 이미 파일이 있으면 덮어쓰지 않고 건너뜁니다.
- `dir.conf`, `recommend.conf` 는 그대로 둡니다.
- 열려 있는 셸은 로그아웃 후 다시 로그인하면 예전 `mn` 으로 돌아갑니다.

`backup-orig/` 의 모양입니다. 직접 꺼내 되돌려도 됩니다.

```
/usr/local/lib/toolhub/backup-orig/
├── bin/mn
├── bin/mn-restore
├── profile.d/mn.csh
└── profile.d/mn.sh
```

다시 설치하거나 업그레이드할 때는 `backup-orig/` 가 이미 있으므로 건드리지 않고 toolhub 파일만 교체합니다.

### 1.3 root 없이 공유 폴더에 설치 (NFS 계정 폴더 등, v0.4.0)

NFS 에 있는 특정 계정의 폴더에 두고 여러 서버에서 같이 쓰는 방식입니다. `/etc`, `/usr/local` 은 건드리지 않습니다.

```bash
# 그 계정으로 (root 아님). 배포 파일 6개를 푼 폴더에서:
bash install.sh --dir /nfs/계정/toolhub
```

폴더에 `toolhub_os8`, `mn.sh` 를 복사하고(이미 그 폴더면 그대로), 그 폴더 경로가 들어간 훅 `mn.csh`(csh/tcsh), `mn.bash`(bash), `recommend.conf`(샘플, 없을 때만), `mn_stats.log`(666, 만들 수 있을 때만)를 만듭니다. `dir.conf` 는 만들지 않습니다.

각 사용자는 한 줄만 넣으면 됩니다.

```csh
# ~/.cshrc 끝에 (csh/tcsh)
if ( -r /nfs/계정/toolhub/mn.csh ) source /nfs/계정/toolhub/mn.csh
```

```bash
# ~/.bashrc 끝에 (bash)
[ -r '/nfs/계정/toolhub/mn.bash' ] && . '/nfs/계정/toolhub/mn.bash'
```

- `dir.conf` 는 `$MN_CONF` → **바이너리 옆 `dir.conf`(공유 폴더)** → `/etc/dir/dir.conf` 순서로 찾습니다. 모든 서버에 같은 목록을 쓰려면 공유 폴더에 `dir.conf` 를 둡니다.
- 어디에도 없으면 오류로 끝내지 않고 **빈 목록과 안내**로 열립니다. 추천작업 탭과 질문 검색은 그대로 쓸 수 있습니다.
- `mn_stats.log` 를 쓸 수 없으면(권한, NFS root_squash 등) 순위 기록만 조용히 건너뜁니다. 이동은 정상입니다.
- 다른 계정이 쓰려면 폴더와 상위 폴더에 읽기·들어가기 권한(`chmod o+rx`)이 있어야 합니다. `install.sh --dir` 가 알려 줍니다.
- 점검: `bash /nfs/계정/toolhub/mn.sh check`. 업그레이드: 새 파일로 같은 명령을 다시 실행합니다(`dir.conf`, `recommend.conf`, `mn_stats.log` 는 유지).

### 1.4 설치 없이 써 보기

```bash
bash mn.sh tui          # TUI
bash mn.sh list         # 목록 (mnc 와 같음)
```

설치하지 않으면(훅 `mn`/`mnc` 없이 `mn.sh` 나 `./toolhub_os8` 을 직접 부르면) 호출한 셸의 폴더를 바꿀 수 없습니다. 터미널에서 실행했다면 고른 폴더에서 **새 셸**(`$SHELL`, csh 사용자는 csh)을 엽니다(`mn.sh` 는 v0.3.2, `./toolhub_os8` 은 v0.3.3 부터)(`exit` 하면 원래 셸·폴더로 돌아감). 끄려면 `MN_NO_SUBSHELL=1`. 터미널이 아니면(파이프·스크립트) `이동: <경로>` 만 출력하고 `~/.mn_cd` 를 그대로 둡니다.

### 1.5 소스를 고쳐서 다시 빌드할 때 (Go 가 있는 호스트)

```bash
bash build.sh          # go vet + go test 후 toolhub_os8 빌드 (Go 1.26.5 확인, CGO_ENABLED=0)
```

- `go.mod` 는 `go 1.20` 기준입니다. 더 새로운 문법·표준 라이브러리 API 를 쓰지 마세요.
- **소스를 바꿨다면 `toolhub_os8` 을 재빌드해 함께 커밋**해야 합니다. `.gitignore` 로 바이너리를 제외하지 마세요. `vendor/` 는 넣지 않습니다.
- 랩 .58 에서 빌드하고 .60 에서 시험합니다.

## 2. 사용 방법

```bash
mn                 # TUI 시작
mnc                # 도구 목록만 출력 (화면 없음)
mnc 3              # 경로 항목 3 으로 이동
mnc gossh          # 이름·설명에서 검색 (경로 항목이 하나만 맞으면 바로 이동)
mnc -r             # 추천 작업이 있는 도구 목록
mnc -r gossh       # gossh 의 추천 작업 전체
mnc -r gossh 1     # gossh 추천 작업 1 번의 명령만 (복사용)
mnc -q "1000대 서버의 ldap 설정파일을 그룹별로 확인하려면?"   # 질문 검색: 맞는 작업 5개와 명령·옵션 설명
```

`mn 3`, `mn gossh` 처럼 `mn` 에 인자를 주면 `mnc` 와 똑같이 동작합니다(예전 습관 유지). 표준 출력이 터미널이 아니면(파이프 등) `mn` 도 목록을 출력합니다.

이동은 예전 `mn` 과 같은 방식입니다. 프로그램이 `$HOME/.mn_cd` 에 `cd "<경로>"` 한 줄을 쓰고, 별칭(csh) 또는 함수(bash)가 실행 직후 그 파일을 `source` 합니다. 그래서 현재 셸이 옮겨집니다.

### 2.1 키·마우스 요약 (TUI)

화면은 탭 두 개입니다: `툴 목록`(첫 화면)과 `추천작업`(도구마다 탭 하나, 질문과 답변). **키보드만으로 모든 동작**을 할 수 있고, 마우스는 선택 사항입니다.

| 키 | 동작 |
|---|---|
| ↑/↓, `j`/`k` | 이전/다음 행 선택 |
| PgUp/PgDn, Home/End, `g`/`G` | 한 페이지 스크롤, 첫/마지막 행 |
| 숫자, 그다음 Enter | 툴 목록: 그 경로 번호로 이동. 추천작업: 그 Q 번호 선택 후 실행. Backspace 한 자리 지움, Esc 전부 지움 |
| Enter | 선택한 행의 동작 실행 |
| Tab | 메인 탭 전환 (툴 목록 ↔ 추천작업) |
| ←/→ | 추천작업에서 도구 탭 전환 |
| `r` | 선택한 도구의 추천 작업 열기 |
| `/` | 툴 목록: 검색(입력하는 대로 필터). 추천작업: 질문 검색창(2번째 줄). Enter 는 결과 유지, Esc 는 지움 |
| F2 | 검색 중 한/영 전환(처음은 영문). 검색 줄이 `검색[한]: …  (F2: 한/영)` 처럼 보임. 검색창이 비어 있으면 그 자리에 회색 안내(`… (한글 검색은 F2)`)가 보임. 바꾸는 법은 2.3 |
| `?` | 도움말 |
| `q`, Esc | 한 단계 뒤로. 첫 화면에서는 종료 |
| Ctrl+C | 즉시 종료 (터미널은 복원됨) |

| 마우스 | 동작 |
|---|---|
| 탭 이름 클릭 | 그 탭 열기 |
| 행 클릭 | 선택. 선택된 행을 다시 클릭하거나 400 ms 안에 두 번 클릭하면 행 동작 실행(버튼을 뗄 때 실행) |
| 휠 | 한 번에 3행 스크롤 |
| `[ 이동 ]`, `[ 추천 ]` 클릭 | 그 버튼 실행 |

행 동작:

- 경로 항목: 이동 줄을 기록하고 종료합니다. `이동: <경로>` 를 출력합니다.
- 추천 작업이 있는 일반 항목: 추천 탭을 엽니다. 없으면 설명만 보여 줍니다.
- 추천 작업: 종료하면서 명령(과 설명)을 터미널에 출력합니다. 마우스로 복사해 쓰세요.
- 추천 작업이 있는 도구인지는 `r` 또는 `[ 추천 ]` 으로 확인합니다(v0.3.0 부터 목록에 `(★추천 N)` 을 표시하지 않습니다).

**자주 검색됨** (목록 화면 오른쪽 아래, v0.3.0):

```
자주 검색됨  (총 40건)
1. gossh        16건 ████░░░░░░ 40%
2. setup_check  10건 ███░░░░░░░ 25%
```

- 팀 전체가 목록에서 **폴더로 이동한 횟수**를 셉니다(`mn` 이동과 `mnc <번호>` 모두). 추천 작업 명령 출력은 세지 않습니다.
- 막대와 % 는 목록에 있는 경로 항목 전체 이동 횟수 중 그 항목의 몫입니다. 순위 줄을 클릭하면 그 항목을 선택합니다.
- 기록은 `dir.conf` 와 같은 폴더의 `mn_stats.log`(공용, `install.sh` 가 666 으로 만듦)에 한 줄씩 추가합니다. 파일이 없거나 쓸 수 없으면 기록만 건너뛰고 이동은 그대로 됩니다.
- 창이 좁으면(가로 약 120칸 미만) 칸을 그리지 않습니다. 높이가 24줄 미만이면 4위·3위까지만 보입니다.
- 기록을 비우려면 `: > /etc/dir/mn_stats.log` (root).

### 2.2 질문 검색 (추천작업)

추천작업 화면 2번째 줄(도구 탭 위)이 검색창입니다. 비어 있으면 회색으로 `검색할 작업 입력` 이 보입니다. `/` 를 누르거나 검색창을 클릭하고 질문이나 낱말을 입력합니다.

```
 검색[한]: 1000대 서버 ldap 설정파일 그룹별  (F2: 한/영)  3건
 < gossh >  ldap_check  ldap_setting  ...
 1. [gossh] 여러 서버의 설정파일 내용을 결과가 같은 그룹별로 비교하고 싶다
 2. [gossh] 결과가 같은 서버끼리 묶어서 보고 싶다
 3. [ldap_check] 여러 서버의 LDAP 설정을 한꺼번에 점검하고 틀린 서버만 뽑고 싶다
 ...
 gossh -w hosts.txt -b "cat /etc/openldap/ldap.conf /etc/sssd/sssd.conf"
 옵션 -w: 호스트 목록 파일. 한 줄에 하나, 범위 표기 esxi[0001-0020] 가능
 옵션 -b: 결과 본문이 같은 호스트를 한 그룹으로 묶어 보여 준다 (clush 방식)
```

- 작업 목록 1번에서 ↑ 를 누르면 검색창으로 올라갑니다(`/`·클릭과 같음).
- 입력하는 대로 결과가 바뀝니다. ↑/↓ 로 결과를 고르면 그 도구 탭과 명령·설명·옵션 설명이 아래에 보입니다. Enter 는 결과를 유지하고, 다시 Enter 하면 그 명령을 출력하고 끝납니다. Esc 는 검색을 지웁니다.
- 동작 방식: 질문을 낱말(영문 낱말, 한글 두 글자 묶음)로 나누고, 도구 이름·작업 낱말(`K`)·질문(`Q`)·명령(`A`)·설명(`D`)·옵션 설명(`O`)에 무게를 달리 주어 점수를 매깁니다. `1000대`, `N대` 는 "여러 서버" 로 읽습니다. "하려면", "어떻게", "확인" 같은 질문 말투는 무시합니다.
- 명령에 나온 옵션은 상세 창에 `옵션 -x: 설명` 으로 보입니다. 다른 도구 작업이 gossh 를 쓰면 gossh 옵션 설명이 보입니다. 따옴표 안이나 `|` 뒤의 낱말(`"yum -y"`, `sort -u`)은 옵션으로 보지 않습니다.
- 화면 없이: `mnc -q "질문"` 은 위 5개 결과와 명령·옵션 설명을 출력합니다.

### 2.3 검색창 한/영 전환

GNOME Terminal 에서 Shift+Space 로 한/영 전환이 안 되는 서버를 위해, 검색창에 두벌식 한글 입력을 내장했습니다(입력기 필요 없음).

- F2(기본)를 누를 때마다 영문 ↔ 한글이 바뀝니다. 시작은 영문입니다.
- 두벌식 자판 그대로 칩니다: `tjfwjd` → `설정`. Shift 로 쌍자음(`R` → ㄲ), 겹모음(`hk` → ㅘ), 겹받침(`dlfr` → 읽), 받침이 다음 글자로 넘어가는 것(`dkdl` → 아이)까지 됩니다.
- Backspace 는 조합 중인 글자를 자모 하나씩 지웁니다(`설정` → `설저`).
- 숫자·기호·공백은 한글 모드에서도 그대로 들어갑니다. 조합 중인 글자도 바로 검색에 반영됩니다.
- 붙여넣은 한글은 영문·한글 모드 모두에서 그대로 들어갑니다.
- 한글은 검색창에서만 입력됩니다. csh·vi 의 한글 입력, `mn`/`mnc` 명령줄 인자 변환은 하지 않습니다.

전환 키 바꾸기:

| 방법 | 범위 |
|---|---|
| `mn.sh` 맨 위 `HANGUL_KEY="f3"` | 모든 사용자 (설치본이 아닌 소스의 `mn.sh` 를 고쳐 다시 설치) |
| csh: `setenv MN_HANGUL_KEY ctrl-g`, bash: `export MN_HANGUL_KEY=ctrl-g` | 그 사용자 |

쓸 수 있는 값: `f2`~`f9`, `ctrl-space`, `ctrl-영문자`(단 c h i j m 은 Ctrl+C·Backspace·Tab·Enter 와 같은 키라 제외). 틀린 값이면 F2 를 쓰고 상태 줄에 한글로 안내합니다. Shift+Space 는 터미널이 보통 공백과 똑같이 보내므로 쓸 수 없습니다.

### 2.4 설정 파일

| 파일 | 위치 | 설명 |
|---|---|---|
| `dir.conf` | `$MN_CONF` → 바이너리 옆 → `/etc/dir/dir.conf` | 도구 목록. **예전 `mn` 형식 그대로**. toolhub 는 읽기만 하고 바꾸지 않습니다. 편집기로 직접 고칩니다. |
| `recommend.conf` | `dir.conf` 와 같은 폴더 | **선택.** 현장 도구·작업 추가용. 없어도 내장 추천 작업이 보입니다. |

#### dir.conf (예전 `mn` 형식)

```
# 주석
[HPC]
/appl/tools/pm_monitor | OS 설치 모니터링
~/work/config_check    | os 체크 스크립트
   (앞에 공백이 있는 줄은 앞 항목의 설명 줄)

[툴사용법/공통]
gossh | gossh -w a "uptime"
```

- 빈 줄과 `#` 줄은 무시합니다. 줄 끝 CR 은 지웁니다.
- `[섹션]`, `[섹션/하위]` 로 구역을 나눕니다. 첫 구역 앞의 항목은 `기타` 구역입니다.
- 항목은 `이름 | 설명` 이며 첫 번째 `|` 에서 나눕니다.
- `/` 또는 `~` 로 시작하는 이름은 **경로 항목**(이동 가능)입니다. `~` 는 `$HOME` 입니다.
- 경로 항목은 파일 순서대로 모든 구역에 걸쳐 1, 2, 3, … 번호를 받습니다. 이 번호는 예전 `mn` 과 같습니다.
- 그 밖의 항목은 일반 항목(도구 이름, 명령, 메모)입니다.

#### 추천 작업 (내장 `recommend.default.conf` + 선택 `recommend.conf`)

내장 목록은 소스의 `recommend.default.conf` 이며 빌드할 때 바이너리에 들어갑니다(`go:embed`). 그래서 배포 브랜치의 바이너리만으로 추천 작업과 질문 검색이 동작합니다. 내장 목록을 고치면 **다시 빌드해 바이너리를 커밋**해야 합니다. 현장에서만 쓰는 도구는 `/etc/dir/recommend.conf` 에 적으면 내장 목록 위에 합쳐집니다.

```
# 주석
[backup_tool]
K 백업, 백업본, 보관
O -d 백업을 저장할 폴더
Q 서버 설정 파일을 날짜별로 백업하고 싶다
K 설정백업, 날짜별
A backup_tool -d /backup/conf
D /backup/conf/날짜 폴더에 /etc 아래 주요 설정 파일을 복사한다.
```

- `[이름]` 은 도구 구역을 시작합니다.
- `K 낱말, 낱말` 은 검색 낱말입니다. 첫 `Q` 앞이면 도구 전체, `Q` 뒤면 그 작업의 낱말입니다.
- `O -옵션 설명` 은 옵션 설명입니다. 설명이 없는 `O` 줄은 경고하고 건너뜁니다.
- `Q 글` 은 추천 작업(질문) 하나를 시작합니다.
- `A 글` 은 그 작업의 명령 한 줄입니다. `A` 줄이 여러 개이면 여러 줄 명령입니다.
- `D 글` 은 설명 한 줄입니다.
- 빈 줄, `#` 줄은 무시합니다. 그 밖의 줄은 건너뛰고 상태 줄에 줄 번호와 함께 경고합니다.
- `[이름]` 이 `dir.conf` 의 일반 항목 이름과 같거나, 경로 항목의 마지막 폴더 이름과 같으면 연결됩니다(영문은 대소문자 무시). 연결되지 않은 구역도 탭이 생기며 이름 뒤에 `(목록에 없음)` 이 붙습니다.
- 합치기: 이름이 같은 도구는 내장 구역에 더합니다. `Q` 가 내장과 똑같으면 그 작업의 `A`·`D` 를 파일 것으로 바꾸고 `K` 는 합칩니다. `A` 줄 없이 `K`·`D` 만 적으면 명령은 내장 그대로 둡니다. 새 `Q`·새 도구는 끝에 더합니다. 같은 옵션의 `O` 는 파일 설명으로 바꿉니다.
- 파일이 없으면 내장 목록만 씁니다(오류 아님).

## 3. 옵션별 상세 설명

### 3.1 명령

| 명령 | 동작 |
|---|---|
| `mnc`, `mnc -l`, `mnc ls` | 전체 도구 목록 출력. TUI 를 시작하지 않음 |
| `mnc <번호>` | 경로 항목 `<번호>` 로 이동 |
| `mnc <키워드...>` | 이름·설명 검색(영문 대소문자 무시, 부분 일치). 경로 일치가 정확히 하나이고 일반 일치가 없으면 바로 이동, 아니면 일치 목록과 `번호로 이동: mnc <번호>` 안내 |
| `mnc -r` | 추천 작업이 있는 도구를 번호와 함께 출력 (`[1] gossh (6개)`) |
| `mnc -r <도구>` | 그 도구의 Q/A/D 전체를 번호와 함께 출력 (`A` 는 `$ `, `D` 는 `# ` 가 앞에 붙음) |
| `mnc -r <도구> <번호>` | 그 작업의 `A` 줄(명령)만 출력 — 복사용 |
| `mnc -q "질문"` | 질문 검색. 점수 순 5개의 도구·질문·명령·설명·옵션 설명 출력. 일치가 없으면 1 |
| `mnc -h`, `--help`, `help` | 도움말과 설정 파일 경로 |
| `mn` | TUI 시작 (터미널이 아니면 목록) |
| `mn <인자...>` | `mnc <인자...>` 와 같음 |
| `mn --no-mouse` | 마우스 모드 없이 TUI 시작 |
| `mn --hangul-key f3` | 검색창 한/영 전환 키 지정 (보통은 2.3 의 변수로 지정) |

종료 코드: 0 정상(TUI 의 q·Ctrl+C 포함), 1 인자 오류·일치 없음·안전하지 않은 경로(경로를 출력하고 "직접 cd 하세요" 안내), 2 설정 파일 오류·`mn.sh` 가 바이너리를 못 찾음·잘못된 모드, 128+n TUI 가 시그널 n 으로 끝남(SIGINT 130, SIGTERM 143, SIGHUP 129). `recommend.conf` 가 없어도 `-r`, `-q` 는 내장 목록으로 동작합니다.

색은 터미널에 출력할 때만 켜지며 `NO_COLOR` 가 비어 있지 않으면 꺼집니다(예전 `mn` 과 같은 규칙).

### 3.2 설정 경로

`mn.sh` 맨 위의 변수 하나로 `dir.conf` 경로를 고정할 수 있습니다.

```bash
MN_CONF_FILE=""       # 비어 있으면 아래 순서로 찾는다. 고정하려면 경로를 적는다.
```

사용 횟수 기록 파일도 같은 방식입니다: `STATS_FILE=""` → 환경 변수 `MN_STATS` → `<dir.conf 폴더>/mn_stats.log`.

우선순위: `MN_CONF_FILE` → 환경 변수 `MN_CONF` → `toolhub_os8` 과 같은 폴더의 `dir.conf` → `/etc/dir/dir.conf`. 어디에도 없으면 빈 목록과 안내로 열립니다(`mnc` 는 표준 오류에 알림 한 줄, 종료 코드 0). `mn -h` 의 `설정 파일:` 줄이 실제로 쓰는 파일을 보여 줍니다. `recommend.conf` 는 `dir.conf` 와 같은 폴더에서 찾습니다(`dir.conf` 가 없으면 바이너리 옆이나 `/etc/dir` 에 있는 것). 설치한 `/usr/local/lib/toolhub/mn.sh` 를 직접 고치면 다음 `install.sh` 때 덮어써지므로, 고정이 필요하면 소스의 `mn.sh` 를 고쳐서 다시 설치하세요.

### 3.3 설치 스크립트 시험용 환경 변수

`install.sh` 는 아래 변수를 하나라도 지정하면 root 확인을 건너뛰고 지정한 폴더에만 설치합니다(시스템 파일을 건드리지 않고 시험할 때 사용).

| 변수 | 기본값 | 설명 |
|---|---|---|
| `INSTALL_LIB` | `/usr/local/lib/toolhub` | `mn.sh`, `toolhub_os8`, `backup-orig/` |
| `INSTALL_BIN` | `/usr/local/bin` | 예전 `mn`, `mn-restore` 가 있던 곳 |
| `INSTALL_PROFILED` | `/etc/profile.d` | 셸 훅 |
| `INSTALL_CONF_DIR` | `/etc/dir` | `dir.conf`, `recommend.conf` |

### 3.4 데모 (랩 .60)

설치된 `mn` 을 건드리지 않고 `/tmp` 안에서만 체험합니다.

```bash
bash /tmp/test.sh          # 데모 도구 폴더·설정을 만들고 tcsh 를 시작. mn 또는 mnc 를 입력해 보고, 마치면 exit
bash /tmp/test.sh auto     # 자동 점검 + 속도 시험. 항목마다 PASS/FAIL 과 측정값 출력
bash /tmp/test.sh big      # 큰 데이터(항목 1000개, 도구 50개)로 데모 셸 시작 — 속도 체감용
bash /tmp/test.sh clean    # /tmp/toolhub_demo 삭제
```

데모를 되돌리려면 `bash /tmp/test.sh clean; rm -f /tmp/test.sh`.

### 3.5 문제 해결

| 증상 | 조치 |
|---|---|
| 프로그램이 죽은 뒤 터미널이 이상함(마우스를 움직이면 글자가 찍힘, 입력이 안 보임) | `reset` 을 입력하고 Enter. 정상 종료·Ctrl+C·시그널에서는 스스로 복원합니다 |
| tmux/screen 에서 마우스가 안 됨 | tmux: `set -g mouse on`. 키보드는 항상 동작합니다. 또는 `mn --no-mouse` |
| 마우스 모드에서 글자를 복사하고 싶음 | GNOME Terminal 에서 **Shift+드래그** 로 선택. 또는 `mn --no-mouse` |
| 설치했는데 예전 `mn` 이 실행됨 | 열려 있는 셸이 예전 별칭을 쓰는 것입니다. 다시 로그인하거나 `source /etc/profile.d/mn.csh` (bash 는 `mn.sh`) |
| 설치 뒤 `mn` 이 `Command not found` | 지금 셸이 훅을 읽기 전입니다. `source /etc/profile.d/mn.csh` (bash 는 `mn.sh`) 또는 다시 로그인. 새 로그인에서도 없으면 `bash /usr/local/lib/toolhub/mn.sh check` 의 `csh 로그인` 줄을 보고, 사용자 `~/.cshrc` 끝에 `if ( -r /etc/profile.d/mn.csh ) source /etc/profile.d/mn.csh` 를 넣습니다 |
| `mn` 을 입력해도 폴더가 안 바뀜 | `bash /usr/local/lib/toolhub/mn.sh check` 로 설치 파일·훅·`~/.mn_cd` 쓰기·`mn` 을 다시 정의하는 줄을 점검합니다. 지금 셸의 정의는 csh `alias mn`, bash `type mn` 으로 확인합니다(`env MN_HOOK=1 bash /usr/local/lib/toolhub/mn.sh tui … ; source $HOME/.mn_cd` 이어야 함). 다르면 다시 로그인하거나 `source /etc/profile.d/mn.csh` (bash 는 `mn.sh`) |
| 목록이 비고 `dir.conf 가 없어 빈 목록입니다` 안내 | 찾아본 곳(안내에 표시) 중 한 곳에 `dir.conf` 를 만들거나 `setenv MN_CONF /경로/dir.conf`. v0.3.3 까지는 `오류: 설정 파일을 읽을 수 없습니다`(종료 코드 2)로 끝났습니다 |
| 공유 폴더 설치에서 `mn` 이 `Command not found` | `~/.cshrc` 에 1.3 의 한 줄이 있는지, 지금 셸이면 `source /nfs/계정/toolhub/mn.csh`. `bash /nfs/계정/toolhub/mn.sh check` 의 `~/.cshrc` 줄을 봅니다 |
| `오류: toolhub_os8 실행 파일을 찾을 수 없습니다` | `mn.sh` 와 같은 폴더에 `toolhub_os8` 이 없음. `install.sh` 로 다시 설치 |
| 추천 탭 이름 뒤에 `(목록에 없음)` | 그 도구가 `dir.conf` 에 없는 것입니다. 추천 작업과 질문 검색은 그대로 됩니다. 연결하려면 `dir.conf` 에 같은 이름의 항목이나 그 폴더 경로를 넣습니다 |
| 상태 줄에 `MN_HANGUL_KEY 값 '…' 은(는) 쓸 수 없어 F2 를 씁니다` | 2.3 의 허용 값으로 고칩니다 |
| 검색창에서 F2 를 눌러도 한글이 안 됨 | 터미널이 F2 를 가로채는지 확인(GNOME Terminal 은 기본으로 넘겨 줌). `MN_HANGUL_KEY=f3` 등 다른 키로 바꿉니다 |
| `오류: 경로에 사용할 수 없는 문자` | 경로에 `"` `` ` `` `$` `\` 줄바꿈이 있어 이동하지 않음. 표시된 경로로 직접 `cd` |

## 4. 문서별 설명

| 파일 | 설명 |
|---|---|
| `README.md` | 이 문서 |
| `ARCHITECTURE.md` | 구성 요소, 파일별 역할, 화면 갱신·속도 설계, 터미널 복원, 설계 결정 |
| `PR_CHECKLIST.md` | 코드를 바꾼 뒤 커밋·푸시 전에 확인할 목록 |
| `CHANGELOG.md` | 버전별 변경 이력 |
| `사용법.txt` | 대상 서버에 코드 가져오기부터 설치·사용·복원까지의 명령 모음 |
| `계획서.md`, `계획서.en.md` | 승인된 계획서(한글, 작업용 영문) |
| `mn.sh` | bash 래퍼. 설정 경로 결정, `~/.mn_cd` 비우기, 바이너리 실행 |
| `toolhub_os8` | 빌드된 정적 바이너리(커밋됨) |
| `install.sh` | 설치(예전 `mn` 백업 포함)와 `--uninstall`(복원 포함) |
| `build.sh` | 빌드 호스트에서 `toolhub_os8` 빌드 |
| `profile.d/mn.csh`, `profile.d/mn.sh` | `mn`, `mnc` 별칭/함수. 실행 직후 `~/.mn_cd` 를 source |
| `recommend.default.conf` | 내장 추천 작업(HPC·공통 도구 18개, 작업 58개). 빌드 때 바이너리에 들어감 |
| `recommend.conf.sample` | 현장 추가용 `recommend.conf` 형식 안내(전부 주석) |
| `go.mod`, `*.go`, `*_test.go`, `testdata/` | Go 소스와 단위 시험 (파일별 역할은 ARCHITECTURE.md) |
| `test/parity.sh` | 예전 `mn` 과 출력 비교 |
| `test/install_test.sh` | 설치·제거 시험(임시 폴더에서만 동작) |
| `test/perf_check.py`, `test/gen_big.sh`, `demo/test.sh` | 속도 시험, 큰 시험 데이터, 데모 |
| `test/integ_check.py`, `test/pty_smoke.py` | 통합 점검, TUI PTY 빠른 점검 |
| `demo/make_bundle.sh` | 데모 묶음 만들기(.58) — 배포: `scp toolhub_demo.tar.gz root@192.168.0.60:/root/ && ssh root@192.168.0.60 'tar -C / -xf /root/toolhub_demo.tar.gz'` |

## 5. 전역 명령어로 사용하기

`sudo ./install.sh` 가 곧 전역 설치입니다. 설치 뒤 모든 사용자가 로그인할 때 `/etc/profile.d/mn.csh`(csh/tcsh) 또는 `mn.sh`(bash)가 `mn`, `mnc` 를 정의합니다.

| 설치되는 곳 | 내용 |
|---|---|
| `/usr/local/lib/toolhub/mn.sh`, `toolhub_os8` | 래퍼와 바이너리 |
| `/usr/local/lib/toolhub/backup-orig/` | 예전 `mn` 파일 보관 |
| `/etc/profile.d/mn.csh`, `/etc/profile.d/mn.sh` | `mn`, `mnc` 정의 |
| `/etc/dir/recommend.conf` | 없을 때만 형식 안내 샘플 복사(선택 파일) |

되돌리기는 1.2 를 보세요(`sudo ./install.sh --uninstall`).
