# gosh — csh/tcsh 를 무수정으로 감싸는 Go PTY 래퍼 셸

RHEL 8.10 GNOME Terminal 에서 기존 `csh/tcsh` 와 시스템 설정을 **전혀 수정하지 않고**,
`bash` 치듯 `gosh` 를 입력해 들어가 쓰는 단일 정적 Go 바이너리입니다. `exit` 하면 원래 csh 로 바로 돌아갑니다.

- 입력 줄은 gosh 라인 에디터가 맡습니다: 회색 고스트 제안(→/Tab), Ctrl+R 퍼지 기록 검색, Tab 완성, 명령 색 표시
- 하단 1줄 상태바: `[EN|KR|IME:SYS]` · `hl` 강조 단어 · 단축키 안내 · 사용자@호스트 시각
- 한영 전환(Ctrl+Space / F9, 자체 두벌식), 시스템 입력기 한글이 들어오면 자동 `IME:SYS`
- root 위험 명령(rm -rf /, dd of=/dev/sd*, mkfs …)은 프롬프트에서 직접 입력했을 때만 `yes` 확인
- bash 습관 브리지: `export K=V` → `setenv`, `$(..)`·`2>&1`·`for` 등은 자동으로 bash 실행
- 내장 도구: `ipinfo`(DNS/DHCP MAC 조회), `unzi`(압축 자동 해제), `hl`(강조) + 번들 `gossh`·`goscp`·`mn`·`mnc`
- 격리 Vim 설정(VIMINIT): `\v` `\h` `\t` 정렬, F1 치트시트, vimdiff 보호

작업 흐름은 [WORKFLOW.md](WORKFLOW.md), 폴더별 역할은 [ARCHITECTURE.md](ARCHITECTURE.md), 원래 설계는 [PLAN.md](PLAN.md) 를 참고하세요.

> ⚠️ **주의사항 (Disclaimer)**
> 본 로그 분석 관련 스크립트 및 툴은 100% 신뢰하기보다는 참고용(보조 도구)으로 사용하는 것을 권장합니다.
> gosh 는 시스템 설정을 바꾸지 않지만, gosh 안에서 설정 변경 스크립트를 실행했다면 변경 후 랜덤한 서버 몇 대를 골라
> 실제로 변경되었는지 직접 확인하십시오. 위험 명령 확인(가드)은 실수 방지용 보조 장치이며 모든 위험 명령을 막지는 않습니다.

---

## 1. 빌드 및 설치 방법

이 폴더(브랜치)를 통째로 내려받으면 **인터넷 없이(폐쇄망)** 빌드·설치할 수 있습니다.
의존성은 모두 `vendor/` 에 들어 있고, 바로 쓸 수 있도록 빌드된 묶음이 `dist/gosh/` 에 있습니다.

### 1-1. 내려받기

```bash
# 인터넷이 되는 PC 에서
git clone -b gosh https://github.com/qazx2675/myrepo.git gosh
# 또는 GitHub 웹에서 gosh 브랜치 → Code → Download ZIP
```

폴더째(또는 zip 으로) 폐쇄망 서버에 옮깁니다.

### 1-2. 빌드 (선택 — 미리 빌드된 dist/gosh 를 그대로 써도 됨)

필요: Go 1.20 이상 (`go version`). 빌드는 `vendor/` 만 쓰고 인터넷 접속을 시도하지 않습니다.

```bash
cd gosh
./setup.sh            # → dist/gosh/bin/gosh 생성 (CGO_ENABLED=0, linux/amd64 정적 바이너리)
```

### 1-3. 설치

```bash
# 우리 소유 서버: /opt/gosh 에 설치
sudo ./install.sh
sudo ./install.sh --link       # 선택: /usr/local/bin/gosh 링크도 만들기

# 타 부서·공용 서버(NFS 계정): 본인 폴더에 설치 (root 불필요)
./install.sh /NFS/경로/gosh
```

`install.sh` 는 `dist/gosh` 를 대상 폴더로 복사하고 `.cshrc` 의 폴백 경로만 실제 경로로 바꿉니다.
`/bin/csh`, `/etc/csh.*`, `~/.cshrc`, `/etc/vimrc`, `~/.vimrc`, `/etc/profile.d/*` 는 건드리지 않고 `chsh` 도 쓰지 않습니다.
다시 실행하면 업그레이드되며, 기록 파일(`var/history`)은 그대로 둡니다.

### 1-4. 점검

```bash
/opt/gosh/bin/gosh -doctor      # 설정 파일·번들 도구·입력기 환경 점검
bash test/resource_check.sh /opt/gosh/bin/gosh   # PLAN.md 5장 리소스 기준 점검 (선택)
```

---

## 2. 사용 방법

### 2-1. 들어가기 / 나가기

```csh
# 우리 서버 (/opt/gosh 또는 --link 설치)
gosh                         # 또는 /opt/gosh/bin/gosh

# 공용 서버 NFS 계정 — 본인 터미널 세션에만 별칭 등록 (공용 ~/.cshrc 무수정)
source /NFS/경로/gosh/.cshrc
gosh

exit                         # 원래 csh 로 복귀
```

gosh 는 실행한 csh/tcsh 를 그대로 하위 셸로 띄우므로 `~/.cshrc` 의 alias·setenv·프롬프트가 그대로 적용됩니다.

### 2-2. 입력 편집

| 키 | 동작 |
|---|---|
| → / End / Tab | 회색 고스트 제안 받기 (기록에서 지금 입력으로 시작하는 최근 명령) |
| Alt+F / Ctrl+→ | 고스트 제안에서 한 단어만 받기 |
| Tab | 명령·파일·폴더·호스트 이름 완성 (여러 개면 공통 부분, 그다음 목록) |
| Ctrl+R | 기록 퍼지 검색 — 글자를 순서대로만 맞으면 찾음 (↑↓ 선택 · Enter 넣기 · ESC 취소) |
| ↑ / ↓ | 지금 입력한 앞부분으로 시작하는 기록만 탐색 |
| Ctrl+A / Ctrl+E | 줄 처음 / 끝 |
| Ctrl+W / Ctrl+U / Ctrl+K | 단어 / 앞쪽 / 뒤쪽 지우기 (Ctrl+Y 로 다시 붙이기) |
| Alt+. | 이전 명령의 마지막 인자 넣기 |
| Ctrl+L | 화면 지우기 (입력 중인 내용 유지) |
| Ctrl+C | 입력 취소 / Ctrl+D(빈 줄) gosh 종료 |
| F2 또는 `help` | 치트시트 |

- 첫 단어는 명령이 있으면 **초록**, 없으면 **빨강**으로 표시합니다 (PATH·alias·csh 내장 명령 기준).
- 공백으로 시작한 명령은 기록에 남지 않습니다. `ghist [단어]` 로 gosh 기록을 볼 수 있습니다.
- 여러 줄을 붙여넣으면 한 줄씩 입력한 것처럼 차례로 실행합니다(줄마다 브리지·가드 적용). 마지막 줄이 줄바꿈 없이 끝나면 그 조각은 편집기에 남습니다.
- 명령이 도는 동안 미리 친 글자는 프롬프트가 돌아오면 편집기로 옮겨집니다.

### 2-3. 하단 상태바

```text
[EN] hl: node01 web │ → 제안 수락 · ^R 검색 · F2 도움 · ^Space 한영        root@rhel810 22:50
```

- 터미널 높이 H 중 1..H-1 줄만 하위 셸에 주고(`TIOCSWINSZ`), 마지막 줄에 상태바를 고정합니다(DECSTBM).
- vim·top·less 같은 전체 화면 프로그램은 그대로(Raw PTY 패스스루) 동작하고, 상태바는 Vim 안내로 바뀝니다.

### 2-4. 한영 전환

- **Ctrl+Space** 또는 **F9**: gosh 자체 두벌식 한글 입력 (프롬프트·vim 입력 모드 모두)
- **ESC**: 영문으로 복귀 (vim 에서 일반 모드로 나갈 때 자동 EN)
- 시스템 입력기(ibus/fcitx)로 완성형 한글이 들어오면 자체 오토마타를 끄고 배지만 `IME:SYS` 로 바꿉니다.
- 시스템 입력기가 Ctrl+Space 를 가져가면 F9 를 쓰십시오 (상태바 안내도 F9 로 바뀜).

### 2-5. 강조 hl

```csh
hl node01 web01           # 세션 전체 출력에서 고대비 배경색으로 강조
hl                        # 목록
hl -d web01               # 하나 해제
hl -c                     # 전체 해제
grep ERR app.log | hl ERR # 파이프 필터 (출력이 파일이면 색을 넣지 않음)
```

강조가 켜져 있으면 빈 프롬프트에 흐린 회색으로 `실제로 사용하는 툴/스크립트/호스트 텍스트는 색상으로 강조됨` 이 보이고,
입력을 시작하면 사라집니다. vim 등 전체 화면 프로그램 안에서는 강조를 잠시 멈춥니다.
`>` 리다이렉션·`|` 파이프로 저장한 파일에는 색 코드가 들어가지 않습니다 (gosh 는 터미널 출력만 꾸밈).

### 2-6. bash 습관 브리지

| 입력 | 실제 실행 |
|---|---|
| `export K=V` | `setenv K "V"` (세션 상태 유지) |
| `export D=$(date +%F)` | ``setenv D "`date +%F`"`` |
| `unset K` | `unsetenv K; unset K` |
| `K=V` | `set K="V"` |
| `$(..)`, `2>&1`, `2>/dev/null`, `for/while/if`, `${V:-기본}`, `[[ ]]`, `VAR=x 명령` | `/bin/bash -c '...'` 로 위임 |
| `:b 명령` | 무조건 bash 로 |
| `:c 명령` | 변환 없이 csh 로 |

변환되면 `[bridge] ...` 안내가 한 줄 나옵니다. bash 로 위임한 명령은 자식 프로세스라 `cd` 같은 상태는 남지 않습니다.

### 2-7. root 위험 명령 가드

root 로 프롬프트에서 **직접 입력한** 위험 명령은 실행 전에 `yes` 를 입력해야 합니다.

- 대상: `rm -r(f)` + `/`·`/etc` 등 최상위 폴더·`~`, `--no-preserve-root`, `dd of=/dev/sd*|nvme*|vd*…`, `mkfs*`, `wipefs -a`,
  `fdisk/parted/sfdisk /dev/…`(목록 보기 제외), `> /dev/sdX`, `shutdown/reboot/halt/poweroff`, `init 0|6`, `systemctl reboot…`,
  `chmod/chown -R` + 최상위 폴더, `crontab -r`, `kill … -1`, 포크 폭탄
- `./deploy.sh`, `bash run.sh`, `csh job.csh` 같은 **스크립트 내부 명령은 검사하지 않습니다.**
- `sudo 위험명령` 은 일반 사용자여도 확인합니다. 모든 사용자에게 켜려면 `gosh -guard all`, 끄려면 `-guard off`.

### 2-8. 내장·번들 도구

```bash
ipinfo node01 node02                  # hostname ip
ipinfo -w hosts.txt                   # gossh 형식 파일 (빈 줄·# 제외, node[01-05] 확장, 입력 순서 유지)
ipinfo -mac -w hosts.txt              # /user/caedhcp/{3옥텟} 에서 MAC 까지: hostname ip mac
ipinfo 'node[01-05]'                  # 범위는 따옴표로 (csh 글로브와 겹치지 않게)
unzi a.tar.gz b.zip c.7z              # 형식 자동 판별
unzi -C /tmp/out pkg.tar.xz           # 대상 폴더 (없으면 생성)
unzi -l x.rar                         # 목록만
gossh -w hosts.txt "uptime"           # 번들 (시스템에 설치돼 있으면 그쪽이 먼저)
goscp -w hosts.txt a.tar /tmp/        # 번들
mn / mnc                              # toolhub 디렉터리 점프 — 고르면 gosh 가 cd 해 줌
```

`PATH="$PATH:<GOSH_HOME>/bin"` 순서라 `/usr/local/bin` 등에 설치된 시스템 도구를 먼저 쓰고, 없는 서버에서만 번들로 폴백합니다.

### 2-9. Vim (gosh 안에서 실행한 vim)

gosh 는 `VIMINIT="source <GOSH_HOME>/etc/vimrc"` 만 주입합니다 (`/etc/vimrc`, `~/.vimrc` 무수정).

| 키 / 명령 | 동작 |
|---|---|
| `[N]\v` · `ggVG\v` · `:%Vv` | 세로 펴기: 공백/탭 항목을 1줄 1항목으로 |
| `[N]\h` · `ggVG\h` · `:%Vh` | 가로 합치기: 여러 줄 항목을 공백 1칸으로 이어 한 줄 |
| `[N]\t` · `ggVG\t` · `:%Vt` | 표 컬럼 맞춤 (`column -t`, 한글 폭 2칸 고려) |
| `F1` 또는 `\?` | 치트시트 열기/닫기 (Vim 8.2+ 팝업, 8.0 은 하단 수평 창) |

- `vimdiff` / `vim -d` / `:diffthis` (`&diff`) 에서는 정렬 키를 막고, 치트시트는 세로 분할 없이 하단 창으로 열며 내용이 diff 단축키(`]c` `[c` `do` `dp` …)로 바뀝니다. diff 색상과 colorscheme 은 건드리지 않습니다.
- `~/.vimrc` 도 함께 쓰려면 `setenv GOSH_VIM_USERRC 1`.
- GNOME Terminal 이 F1 을 도움말로 가져가면 `\?` 를 쓰십시오.

---

## 3. 옵션별 상세 설명

### gosh

| 옵션 | 기본값 | 설명 |
|---|---|---|
| `-shell 경로` | 부모 csh/tcsh → `$SHELL` → `/bin/tcsh` → `/bin/csh` | 하위 셸 |
| `-guard root\|all\|off` | `root` | 위험 명령 확인 대상 (root 만 / 모든 사용자 / 끔) |
| `-no-status` | 꺼짐 | 하단 상태바를 쓰지 않음 |
| `-doctor` | | 설치·환경 점검 후 종료 |
| `-links` | | `<GOSH_HOME>/bin` 에 ipinfo/unzi/hl 링크 생성 |
| `-nested` | 꺼짐 | gosh 안에서 gosh 를 또 실행 허용 (기본은 거부) |
| `-debug 파일` | | 내부 디버그 로그 |
| `-version` | | 버전·GOSH_HOME 출력 |

환경변수: `GOSH_SHELL`(하위 셸), `GOSH_GUARD`(가드), `GOSH_HISTORY`(기록 파일), `GOSH_VIM_USERRC=1`(~/.vimrc 도 읽기), `GOMAXPROCS`(기본 2).

### ipinfo

| 옵션 | 기본값 | 설명 |
|---|---|---|
| `-w 파일` | | 호스트 파일 (`-` 는 표준입력) |
| `-mac` | 꺼짐 | DHCP 대역 파일에서 MAC 조회 → `hostname ip mac` |
| `-dhcp-root 폴더` | `/user/caedhcp` | 대역 파일 폴더 (파일명 = IPv4 앞 3옥텟, `.0` 없음) |
| `-all` | 꺼짐 | 모든 주소 출력 (기본: 첫 IPv4) |
| `-c N` | 32 | 동시 조회 수 |
| `-t 시간` | 3s | 호스트당 DNS 제한 시간 |

결과 표시: `[DNS_FAIL]` DNS 실패, `[NO_DHCP]` 대역 파일에 없음, `[NO_DHCP_FILE]` 대역 파일 없음. 하나라도 실패하면 종료 코드 1.
IP 를 넣으면 역방향 조회합니다.

### unzi

| 옵션 | 설명 |
|---|---|
| `-C 폴더` | 대상 폴더 (없으면 생성, 기본 현재 폴더) |
| `-l` | 목록만 |
| `-o` | 이미 있는 파일 덮어쓰기 (기본: 건너뜀) |
| `-v` / `-q` | 파일마다 출력 / 요약도 생략 |

지원: `.tar.gz` `.tgz` `.tar.bz2` `.tbz2` `.tar.xz` `.txz` `.tar.zst` `.tar` `.zip` `.gz` `.bz2` `.xz` `.zst` `.7z` `.rar`.
외부 프로그램 없이 Go 로 처리하고, 확장자가 틀려도 내용으로 판별합니다. 대상 폴더 밖으로 나가는 경로(`../`, 절대 경로, 링크 경유)는 막습니다.

### hl

`hl 단어...` 추가 · `hl` 목록 · `hl -d 단어` 해제 · `hl -c` 전체 해제 · `명령 | hl 단어` 파이프 필터.

---

## 4. 문서별 설명

| 문서 | 내용 |
|---|---|
| [PLAN.md](PLAN.md) | 원래 설계·구현 계획서 (체크리스트 완료 표시) |
| [ARCHITECTURE.md](ARCHITECTURE.md) | 폴더·파일별 역할, 어디를 고치면 되는지 |
| [WORKFLOW.md](WORKFLOW.md) / workflow.svg | 명령 한 줄이 처리되는 흐름도 |
| [CHANGELOG.md](CHANGELOG.md) | 버전별 변경 내역 |
| [PR_CHECKLIST.md](PR_CHECKLIST.md) | 배포·수정 전 확인 목록 |
| [BUNDLE.md](BUNDLE.md) | 번들 도구(gossh, goscp, toolhub)의 출처·버전 |
| [사용법.txt](사용법.txt) | 직접 시험할 명령만 모은 목록 |
| my_shell-*.html | 설계 단계 UI 프로토타입·가이드 (Archify) |
| test/resource_check.sh | 커널·리소스 5단계 기준 점검 스크립트 |

---

## 5. 전역 명령어로 사용하기 (선택 사항)

우리 소유 서버라면 어디서든 `gosh` 만 치도록 링크를 만들 수 있습니다.

```bash
sudo ./install.sh --link        # /usr/local/bin/gosh -> /opt/gosh/bin/gosh
# 또는 직접
sudo ln -s /opt/gosh/bin/gosh /usr/local/bin/gosh
```

공용 서버에서는 링크를 만들지 말고 `source /NFS/경로/gosh/.cshrc` 로 본인 세션에서만 쓰십시오.
매번 쓰고 싶다면 **본인 전용 계정**의 `~/.cshrc` 끝에 직접 `source /NFS/경로/gosh/.cshrc` 한 줄을 넣을 수 있습니다
(공용 계정의 `~/.cshrc` 에는 넣지 마십시오).

---

## 알려진 제한

- 하위 셸의 tcsh 줄 편집(`edit`)을 끄고 gosh 가 입력을 맡습니다. tcsh 의 bindkey·자체 Tab 완성은 gosh 프롬프트에서 쓰이지 않습니다.
- 한 줄 입력은 터미널 규칙상 약 4000바이트까지입니다 (넘으면 안내).
- 사용자 `~/.cshrc` 가 `precmd` alias 를 이미 쓰면 PATH 변경 알림을 받지 못해, 명령 색 표시가 시작 시점 PATH 기준이 됩니다.
- 실제 GNOME Terminal(VTE)·RHEL 8.10 tcsh 6.20·Vim 8.0 에서의 최종 확인은 현장에서 한 번 더 하십시오 (PR_CHECKLIST.md).
