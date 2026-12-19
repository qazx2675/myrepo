# `gosh` 설계 및 구현 계획서

RHEL 8.10 (`x86_64`, UTF-8, `root` / 공용 NFS 계정) 환경의 GNOME 데스크톱 터미널에서 기존 `csh/tcsh`와 시스템 설정을 전혀 수정하지 않고 사용하는 Go 기반 단일 PTY 래퍼 셸 계획서입니다.

## 1. 대상 환경 및 완전 격리 원칙
* **OS / 터미널**: RHEL 8.10 (`x86_64`, UTF-8), GNOME Terminal (`tmux` 및 시스템 IME 설정 변경 불가)
* **하위 셸**: `/bin/csh` 또는 `/bin/tcsh` (`csh/tcsh` 모두 동일 동작)
* **무수정 보장**: `/bin/csh`, `/bin/tcsh`, `/etc/csh.*`, `~/.cshrc`, `~/.login`, `/etc/vimrc`, `~/.vimrc`, `/etc/profile.d/*`, `chsh` 일절 무수정
* **진입/복귀**: `csh`에서 `bash` 치듯 **`gosh`** 입력으로 전환, `exit` 시 기존 `csh`로 즉시 복귀

## 2. 듀얼 배포 모드 & 상대 경로 자동 탐지 (`<GOSH_HOME>`)
`gosh`는 `os.Executable()` + 심링크 해석(`filepath.EvalSymlinks`)으로 자기 위치를 자동 탐지하므로 고정 경로(`/opt/...`)가 없습니다.

| 배포 모드 | 배포 경로 및 실행 방법 | 공용 환경 영향 |
| :--- | :--- | :--- |
| **우리 소유 서버** | `/opt/gosh/` 배치 후 `gosh` 바로 실행 (선택: `/usr/local/bin/gosh` 링크) | 기존 `csh` 무수정 |
| **타 부서/공용 서버 (NFS 계정)** | NFS 폴더 배치 후 본인 터미널에서만 `source /path/.cshrc` → `gosh` 실행 | 타 사용자 세션 영향 0 |

```text
<GOSH_HOME>/
├── .cshrc              # 공용 NFS 계정 세션 전용 별칭 등록 (alias gosh '<GOSH_HOME>/bin/gosh')
├── bin/
│   ├── gosh            # 단일 정적 Go 바이너리 (CGO_ENABLED=0, linux/amd64)
│   ├── unzi -> gosh    # Multi-call 심링크
│   ├── ipinfo -> gosh  # Multi-call 심링크
│   ├── hl -> gosh      # Multi-call 심링크
│   ├── gossh           # myrepo 번들 (접미사 없음)
│   ├── goscp           # myrepo 번들 (3-way SHA-256 검증)
│   ├── mn              # toolhub 번들 TUI (로컬 /tmp cd 파일 점프)
│   └── mnc             # toolhub 번들 목록 모드
├── etc/
│   └── vimrc           # 세션 격리용 VIMINIT 설정 (&diff 보호 포함)
└── var/
    └── history         # 격리 히스토리 저장소 (무잠금 O_APPEND)
```

* **`PATH` 탐색 우선순위**: `PATH="$PATH:<GOSH_HOME>/bin"` — `/usr/local/bin` 등 시스템 설치본을 먼저 참조하고, 미설치 서버에서만 `<GOSH_HOME>/bin`으로 폴백합니다.
* **NFS 동시성 안전**: `mn`/`mnc` 임시 `cd` 파일은 호스트 로컬 `/tmp/gosh_cd_<uid>_<pid>` 사용, 히스토리는 `flock`/`fcntl` 잠금 없이 명령 실행 시 단발 `O_APPEND`로 기록합니다.

## 3. 핵심 기능 사양
1. **하이브리드 프론트엔드 + DECSTBM 하단 1줄 상태바**
   * 프롬프트 입력은 Go 라인 에디터가 처리(Fish 스타일 고스트 자동완성 `→`/`Tab`, `Ctrl+R` 퍼지 히스토리 검색, `F2`/`help` 치트시트)
   * `vim`, `top`, `less`, `gossh` 등 대화형 앱·Alternate Screen 진입 시 즉시 Raw PTY 패스스루
   * 터미널 높이 `H` 중 `1..(H-1)`만 하위 PTY에 할당(`TIOCSWINSZ`), 최하단 `H`행에 `[EN|KR|IME:SYS]` · `hl` 배지 · 단축키/Vim 힌트 고정 표시
2. **전용 배경색 강조 (`hl`) & 빈 프롬프트 안내**
   * `hl <이름>` 세션 전역 고대비 배경색 배지 강조 (`hl` 조회, `hl -d <이름>` 해제, `hl -c` 전체 해제)
   * `hl` 활성 상태에서 빈 프롬프트일 때 커서 뒤에 흐린 회색으로 **`실제로 사용하는 툴/스크립트/호스트 텍스트는 색상으로 강조됨`** 표시
   * Alt-Screen(`vim`, `top` 등) 진입 시 출력 치환 자동 일시정지
3. **한영 전환 (`Ctrl+Space` + `F9`) & 무소음 `IME:SYS`**
   * 시작 시 `GTK_IM_MODULE`, `XMODIFIERS`, `QT_IM_MODULE`, `ibus`/`fcitx` 점검
   * 런타임 중 완성형 UTF-8 한글 바이트가 PTY stdin으로 직접 유입되면 터미널 출력 오염 없이 자체 두벌식 오토마타를 끄고 하단 배지만 `IME:SYS`로 전환
4. **`root` 위험 명령 안전 가드 & 리다이렉션 무오염**
   * `rm -rf /`, `dd of=/dev/sd*`, `mkfs.*` 등 위험 패턴은 **프롬프트 직접 키보드 입력** 시에만 1회 재확인
   * `./deploy.sh`, `bash run.sh`, `csh job.csh` 등 스크립트 내부 명령은 무간섭
   * `[GUARD]`, `[bridge]`, 상태바 메시지는 `/dev/tty`로만 출력하고 내장 도구는 `isatty(stdout)`를 검사하여 `>` 리다이렉션·`|` 파이프 파일에는 순수 실행 결과와 무색상 원본만 저장
5. **2단계 Bash 문법 브리지**
   * 세션 상태 유지 변환(`csh`): `export KEY=VAL` → `setenv KEY "VAL"`, `unset KEY` → `unsetenv KEY`
   * Bash 전용 문법 위임(`/bin/bash -c`): `$(명령어)`, `2>&1`, `for/if`, `${VAR:-def}` 등
   * 수동 강제: `:b <명령>` (Bash), `:c <명령>` (csh)
6. **내장 유틸리티 (`ipinfo`, `unzi`)**
   * **`ipinfo`**: `ipinfo <host...>` / `ipinfo -w hosts.txt` → DNS 조회 `hostname ip` 출력 (`gossh` 호환: 빈 줄/`#`주석 제외, `node[01-05]` 범위 확장, 오류 시 줄 순서 유지)
   * **`ipinfo -mac`**: IPv4 앞 3옥텟(`1.1.1.1` → `1.1.1`, `.0` 접미사 없음)으로 `/user/caedhcp/{3옥텟}` ISC DHCP 파일을 캐시 파싱해 `hostname ip mac` 출력 (`-dhcp-root` 옵션 지원)
   * **`unzi`**: `.tar.gz`/`.tgz`, `.tar.bz2`/`.tbz2`, `.tar.xz`/`.txz`, `.tar.zst`, `.tar`, `.zip`, `.gz`, `.bz2`, `.xz`, `.7z`, `.rar` 자동 판별, 복수 파일 및 `-C <대상폴더>` 지원

## 4. Vim 격리 `VIMINIT` & `vimdiff(&diff)` 보호 분기
* **`etc/vimrc` 기본**: `showcmd`, `laststatus=2`, `wildmenu`, `ESC` 자동 영문(`EN`) 복귀
* **공백/탭 자동 정렬**:
  * `[N]\v` · `ggVG\v` · `:%Vv` (**세로 펴기**: 1줄 1항목)
  * `[N]\h` · `ggVG\h` · `:%Vh` (**가로 합치기**: 공백 연결)
  * `[N]\t` · `ggVG\t` · `:%Vt` (**표 컬럼 맞춤**: `column -t` 스타일)
* **확장 `F1` 치트시트**: `:w`/`:q`/`:wq`/`:q!`, 외부 필터(`:%!sort -u`, `:%!column -t`, `:%!grep`, `:.!ipinfo -mac -w %`, `:.!date`), 열 블록 편집(`Ctrl+V` + `I`/`A`/`d`), `:g/패턴/d`, `:%s/구/신/gc`, 매크로(`qa...q`, `@a`)
* **`vimdiff (&diff)` 보호 분기**:
  * `colorscheme` 및 `DiffAdd`/`DiffChange`/`DiffDelete`/`DiffText` 무간섭
  * `F1` 치트시트는 세로 스플릿(`vnew`) 금지 — Vim 8.2 팝업 또는 하단 수평 창(`botright 8new` + `nodiff noscrollbind nocursorbind`) 사용
  * `\v`·`\h`·`\t` (`:Vv`/`:Vh`/`:Vt`) 정렬 매핑은 `if &diff`에서 즉시 차단
  * `F1` 안내를 `]c`/`[c`, `do`/`dp`, `:diffupdate`, `zo`/`zc`/`zR`/`zM`, `Ctrl+W w`, `:wqa`/`:qa!`로 자동 전환

## 5. 커널 및 시스템 리소스 사용량 안전 기준 (5단계 테스트)

| 검증 항목 | 합격 기준 | 측정 명령 |
| :--- | :--- | :--- |
| 유휴 CPU | `0.0%` (블로킹 `read`/`epoll`, busy-poll 0) | `ps -o pid,pcpu,rss,nlwp,comm -p <pid>` |
| 메모리 RSS | `25 MB` 이하 · `500 MB` 로그 스트림 증가량 `2 MB` 미만 | 32KB 고정 버퍼 + `VmRSS` 전후 비교 |
| 스레드 (`nproc`) | `GOMAXPROCS=2` 기본 · `NLWP` 8 이하 | `ps -o nlwp -p <pid>` |
| PTY / FD 누수 | `gosh`→`exit` 100회 반복 후 잔존 누수 `0` | `/proc/sys/kernel/pty/nr`, `/proc/<pid>/fd` |
| 좀비 · 커널 로그 | `SIGHUP` 종료 후 `defunct` `0` · `dmesg` 오류 `0` | `ps -ef \| grep defunct`, `dmesg -T` |
| NFS I/O · 잠금 | 키 입력당 RPC `0` · `flock` 호출 `0` | `nfsiostat`, `strace -c` |

## 6. 단계별 구현 체크리스트
- [x] 1단계: Go Multi-call(`gosh`) 뼈대, `<GOSH_HOME>` 자동 탐지, `csh/tcsh` PTY 래퍼, 하단 1줄 상태바(DECSTBM + `TIOCSWINSZ`), `exit`/시그널 복구
- [x] 2단계: 라인 에디터(고스트 완성 + `Ctrl+R` + `Tab`), `hl` 하이라이터 & 빈 프롬프트 회색 안내, `F2`/`help`, 대화형 전용 `root` 가드
- [x] 3단계: 두벌식 오토마타(`Ctrl+Space` + `F9`), 무소음 `IME:SYS`, 격리 `VIMINIT`(`\v`/`\h`/`\t`, `F1` 확장 치트시트, `ESC` 자동 `EN`, `vimdiff` `&diff` 보호)
- [x] 4단계: 2단계 Bash 문법 브리지(`export`/`unset`→`csh`, Bash 전용→`bash -c`) + `/dev/tty` 분리 출력 + `:b`/`:c`
- [x] 5단계: `ipinfo`(`/user/caedhcp/{3옥텟}` 캐시), `unzi`, `/opt/gosh` 및 공용 NFS(`.cshrc`) 패키징, RHEL 8.10 실환경 + 커널/리소스 검증

> 구현 완료(2026-12-19, v1.0.0). 사용법은 README.md, 실환경 확인 항목은 PR_CHECKLIST.md 참고. 5단계의 RHEL 8.10 실환경 검증은 현장 확인이 남아 있습니다.
