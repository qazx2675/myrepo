# gosh 은 어떻게 격리 동작하고, 우리 서버와 공용 서버에서 어떻게 쓰나요? {#gosh-guide}

`gosh` 는 `csh/tcsh` 안에서 `bash` 처럼 입력해 전환하는 Go 기반 PTY 래퍼 셸입니다. 실행 파일 위치(`GOSH_HOME`)를 스스로 계산하므로 우리 서버(`/opt/gosh`)와 공용 서버 NFS 계정(`source /path/.cshrc`)에서 동일하게 동작합니다.

- `/bin/csh`, `/bin/tcsh`, `/etc/vimrc`, `~/.vimrc`, `/etc/profile.d/*` 를 수정하지 않고 `chsh` 도 쓰지 않습니다.
- `PATH="$PATH:<GOSH_HOME>/bin"` 로 시스템 경로를 먼저 찾고 미설치 도구만 폴백으로 실행합니다.
- `ipinfo`, `unzi`, `hl`, `gossh`, `goscp`, `mn`/`mnc` 는 버전 접미사 없는 이름으로 제공합니다.[](source:myrepo)
- `root` 위험 가드와 UI 출력은 `/dev/tty` 로만 나가 스크립트 실행과 `>` 리다이렉션을 오염시키지 않습니다.

@answer scope="설계 확정본 · RHEL 8.10 x86_64 · gosh · csh/tcsh 무수정"
@meta locale=ko
@source myrepo title="qazx2675/myrepo (gossh, goscp, toolhub, vm_verifier DHCP 규격)" url=https://github.com/qazx2675/myrepo

## 어떤 구조로 시스템과 격리하고 도구를 찾나요? {#isolation-arch}

`gosh` 는 `os.Executable()` 과 심링크 해석으로 `<GOSH_HOME>` 을 자동 탐지합니다. `/opt/...` 고정 경로가 없어 폴더째 옮겨도 설정과 도구가 그대로 연결됩니다.

@architecture id=shell-isolation title="gosh 상대 경로 격리 배치와 PATH 폴백 구조"
| role external | 운영자 터미널 |
| role frontend | PTY 래퍼 계층 |
| role backend | 호스트 하위 셸 |
| role database | 격리 도구 및 저장소 |
| role security | 무수정 시스템 경계 |
| term | GNOME Terminal | external |
| wrapper | gosh Go PTY | frontend |
| subshell | csh/tcsh 무수정 | backend |
| bins | GOSH_HOME/bin | database |
| sysbin | 시스템 PATH 우선 | security |
| dhcp | /user/caedhcp | database |
| term > wrapper | 키 입력/화면 | emphasis |
| wrapper > subshell | PTY 중계 | emphasis |
| subshell > sysbin | 1차 탐색 | default |
| sysbin > bins | 미설치 폴백 | dashed |
| bins > dhcp | 3옥텟 조회 | dashed |

@steps id=isolation-steps
| st-term | GNOME Terminal | 기존 터미널에서 `gosh` 만 입력해 진입하고 `exit` 로 즉시 복귀합니다. | shell-isolation | term |
| st-wrap | gosh Go PTY | `VIMINIT`, `PATH`, 하단 1줄 상태바, 히스토리를 세션 안에서만 주입합니다. | shell-isolation | wrapper |
| st-sub | csh/tcsh 무수정 | `/bin/csh` 와 `/bin/tcsh` 를 그대로 하위 프로세스로 띄웁니다. | shell-isolation | subshell |
| st-sys | 시스템 PATH 우선 | `/usr/local/bin` 등 기존 시스템 도구를 먼저 실행해 충돌을 피합니다. | shell-isolation | sysbin |
| st-bin | GOSH_HOME/bin | 멀티콜 심링크 `unzi`, `ipinfo`, `hl` 과 번들 `gossh`, `goscp`, `mn`, `mnc` 를 둡니다. | shell-isolation | bins |
| st-dhcp | /user/caedhcp | `ipinfo -mac` 실행 시 IPv4 앞 3옥텟 파일을 읽어 캐시합니다. | shell-isolation | dhcp |

## 우리 서버와 타 부서 공용 서버(NFS)에서는 각각 어떻게 배포·실행하나요? {#deploy-modes}

공용 서버에서는 시스템 경로나 공용 계정의 기본 `~/.cshrc` 를 절대 수정하지 않습니다. NFS 계정 하위 폴더에 번들을 두고 필요한 작업자만 `source /path/.cshrc` 로 현재 세션에 `gosh` 별칭을 등록합니다.

| 구분 | 배포 경로 및 실행 방법 | 공용 환경 영향 |
| --- | --- | --- |
| 우리 소유 서버 | `/opt/gosh/` 배치 후 `gosh` 직접 실행 (선택: `/usr/local/bin/gosh` 링크) | 기존 `csh` 무수정 {good:단순} |
| 공용 서버 (NFS 계정) | NFS 폴더 배치 후 `source /path/.cshrc` → `gosh` 실행 | 타 사용자 세션 영향 0 {good:완전격리} |

```csh title="공용 서버 NFS 계정 진입 예시 (기본 ~/.cshrc 무수정)"
# 1. 공용 서버 csh 로그인 직후 본인 터미널 세션에만 등록
source /path/.cshrc

# 2. bash 입력하듯 gosh로 전환 (exit 시 기존 csh로 즉시 복귀)
gosh
exit
```

@callout id=nfs-safety-note level=note title="NFS 다중 접속 동시성 안전 규칙"
번들 내부 `/path/.cshrc` 는 `tcsh` 에서 `$_` 로 경로를 자동 판별하고 일반 `csh` 에서는 명시 경로를 폴백으로 씁니다.
`mn`/`mnc` 디렉터리 점프 임시 파일은 NFS 가 아니라 호스트 로컬 `/tmp/gosh_cd_<uid>_<pid>` 를 써 다중 접속 충돌을 막습니다.
히스토리 저장은 `flock`/`fcntl` 잠금을 쓰지 않고 명령 실행 시 단발 `O_APPEND` 로만 기록해 NFS `lockd` D-state 정체를 피합니다.

## 명령 입력부터 출력까지는 어떤 순서로 처리하나요? {#pty-flow}

`gosh` 는 입력 경로에서만 한글 오토마타와 위험 가드, Bash 브리지를 적용합니다. 출력 경로에서는 ANSI 코드를 깨지 않는 강조 필터와 하단 고정 바만 덧붙입니다.

@workflow id=command-pipeline title="입력 처리, 안전 가드 및 출력 필터 흐름"
| lane in | 입력 및 한글 |
| lane check | 검사 및 분기 |
| lane run | 실행 및 표시 |
| ime | 한글/IME 처리 | frontend | in |
| guard | 위험 명령 가드? | security | check |
| bridge | 2단계 Bash 브리지 | backend | check |
| pty | csh/tcsh PTY 실행 | backend | run |
| render | hl 필터와 상태바 | frontend | run |
| ime > guard | 직접 입력 | emphasis |
| guard > bridge | 안전/승인 | default |
| guard > ime | 취소 | dashed |
| bridge > pty | 변환/위임 | emphasis |
| pty > render | ANSI 출력 | default |

@callout id=ime-note level=note title="무소음 IME:SYS 전환, 스크립트 무간섭 및 리다이렉션 무오염"
시작 시 `GTK_IM_MODULE`, `XMODIFIERS`, `QT_IM_MODULE`, `ibus`, `fcitx` 를 점검해 `Ctrl+Space` 충돌 시 `F9` 를 예비 키로 둡니다.
실행 중 완성형 UTF-8 한글이 PTY stdin 으로 들어오면 터미널 출력 없이 자체 두벌식 오토마타를 끄고 하단 배지만 `IME:SYS` 로 바꿉니다.
`[GUARD]`, `[bridge]`, 상태바 메시지는 Go 래퍼가 `/dev/tty` 로만 출력하고 내장 도구는 `isatty(stdout)` 를 검사하므로 `>` 리다이렉션과 `|` 파이프 파일에는 순수 실행 결과만 저장됩니다.
`./deploy.sh`, `bash run.sh`, `csh job.csh` 같은 스크립트 내부 명령은 하위 셸에서 직접 실행되어 프롬프트 가드가 차단하지 않습니다.

## 내장 및 번들 운영 도구는 어떻게 쓰나요? {#tools-ref}

멀티콜 `gosh` 심링크와 `myrepo` 번들 도구는 모두 버전 접미사 없이 제공합니다.[](source:myrepo) `mn` 과 `mnc` 는 `/etc/profile.d` 대신 호스트 로컬 임시 `cd` 파일을 읽어 `gosh` 가 직접 디렉터리를 옮깁니다.

| 명령 | 구분 | 핵심 동작 |
| --- | --- | --- |
| `ipinfo` | 멀티콜 심링크 | DNS 조회로 `hostname ip` 출력 (`-w hosts.txt` 지원) |
| `ipinfo -mac` | 멀티콜 심링크 | `/user/caedhcp/{3옥텟}` 조회로 `hostname ip mac` 출력 |
| `unzi` | 멀티콜 심링크 | 확장자 자동 판별 압축 해제 (`-C` 대상 폴더 자동 생성) |
| `hl` | 멀티콜 심링크 | 세션 전역 고대비 배경색 강조 (활성 시 빈 프롬프트 회색 안내 `실제로 사용하는 툴/스크립트/호스트 텍스트는 색상으로 강조됨` 표시) |
| `gossh` | `myrepo` 번들 | `pdsh` 스타일 `-w hosts.txt "cmd"` 병렬 SSH 실행 |
| `goscp` | `myrepo` 번들 | `-w hosts.txt local remote` 3-way SHA-256 검증 전송 |
| `mn` / `mnc` | `myrepo` 번들 | `toolhub` TUI·목록 선택 후 로컬 임시 `cd` 파일로 점프 |

`hosts.txt` 파싱은 `gossh` 규격과 같습니다. 빈 줄과 `#` 주석을 건너뛰고 `node[01-05]` 범위 확장을 지원하며 오류 때도 줄 순서를 유지합니다.

```bash title="ipinfo 및 ipinfo -mac 사용 예시 (1.1.1.1 → 1.1.1, .0 접미사 없음)"
# DNS 조회 (hosts.txt 범위 확장 포함)
ipinfo -w hosts.txt
# node01 10.10.10.11
# ghost99 - [DNS_FAIL]

# DHCP MAC 매핑 조회 (/user/caedhcp/{3옥텟}, 필요 시 -dhcp-root 변경)
ipinfo -mac -w hosts.txt
# node01 10.10.10.11 00:50:56:aa:10:11
# node03 10.10.10.13 [NO_DHCP]
```

## Vim 격리 설정과 자동 정렬, F1 치트시트는 무엇이 포함되나요? {#vim-panel}

`gosh` 는 `VIMINIT="source <GOSH_HOME>/etc/vimrc"` 만 주입해 `/etc/vimrc` 와 `~/.vimrc` 를 건드리지 않습니다. Vim 진입 시 `hl` 치환을 자동 일시정지하고 `ESC` 복귀 시 영문(`EN`)으로 되돌립니다.

| 기능 묶음 | 단축키 / 명령 | 설명 |
| --- | --- | --- |
| 세로 펴기 | `[N]\v` · `ggVG\v` · `:%Vv` | 공백/탭 항목을 1줄 1항목으로 분해 |
| 가로 합치기 | `[N]\h` · `ggVG\h` · `:%Vh` | 여러 줄 항목을 공백 1칸으로 연결 |
| 표 컬럼 맞춤 | `[N]\t` · `ggVG\t` · `:%Vt` | 공백/탭 다열 텍스트를 `column -t` 형태로 정렬 |
| 외부 필터 | `:%!sort -u`, `:%!column -t` | `:%!grep 키워드`, `:.!ipinfo -mac -w %`, `:.!date` |
| 열·일괄 편집 | `Ctrl+V` + `I`/`A`/`d` | `:g/패턴/d`, `:%s/구/신/gc`, 매크로 `qa...q`·`@a` |

`F1` 키로 여는 치트시트 창에는 저장·종료(`:w`, `:q`, `:wq`, `:q!`), 모드·한영 전환(`i`/`a`/`o`, `ESC` 자동 `EN`, `Ctrl+Space`/`F9`), 위 자동 정렬·외부 필터·열 편집 명령을 한눈에 모아 둡니다.

@callout id=vimdiff-guard level=warning title="vimdiff(&diff) 감지 시 보호 분기 (etc/vimrc)"
`vimdiff`, `vim -d`, `:diffthis` 로 `&diff` 가 켜지면 `colorscheme` 및 `DiffAdd`/`DiffChange`/`DiffDelete`/`DiffText` 하이라이트를 건드리지 않습니다.
`F1` 치트시트는 좌우 분할·`scrollbind` 를 깨지 않도록 세로 스플릿(`vnew`)을 금지하고, Vim 8.2 팝업 또는 하단 수평 창(`botright 8new` + `nodiff` `noscrollbind` `nocursorbind`)으로만 엽니다.
`\v`·`\h`·`\t` (`:Vv`/`:Vh`/`:Vt`) 정렬 매핑은 `if &diff` 에서 즉시 중단해 비교 줄 변형을 막고, `F1` 안내를 `]c`/`[c`(차이 이동), `do`/`dp`(가져오기·보내기), `:diffupdate`, `zo`/`zc`/`zR`/`zM`(접기), `Ctrl+W w`(창 이동), `:wqa`/`:qa!` 로 자동 전환합니다.

```vim title="etc/vimrc 내 &diff 보호 분기 핵심 규칙"
if &diff
  " DiffAdd/DiffChange/DiffDelete/DiffText 무간섭, 세로 스플릿 금지
endif
" 정렬 함수 내부: if &diff | echo '[gosh] vimdiff에서는 정렬이 비활성화됩니다' | return | endif
```

## 커널과 시스템 리소스 사용량에는 안전한가요? {#kernel-resource-test}

다코어 공용 로그인 서버에서도 OS 스레드 폭발, PTY 고갈, NFS 잠금 대기를 막도록 설계했습니다. 아래 기준은 실환경 검증(5단계)의 목표 합격선입니다.

| 검증 항목 | 합격 기준 | 측정 명령 |
| --- | --- | --- |
| 유휴 CPU | `0.0%` (블로킹 `read`/`epoll`, busy-poll 0) | `ps -o pid,pcpu,rss,nlwp,comm -p <pid>` |
| 메모리 RSS | `25 MB` 이하 · `500 MB` 로그 스트림 증가량 `2 MB` 미만 | 32KB 고정 버퍼 + `VmRSS` 전후 비교 |
| 스레드 (`nproc`) | `GOMAXPROCS=2` 기본 · `NLWP` 8 이하 | `ps -o nlwp -p <pid>` |
| PTY / FD 누수 | `gosh`→`exit` 100회 반복 후 잔존 누수 `0` | `/proc/sys/kernel/pty/nr`, `/proc/<pid>/fd` |
| 좀비·커널 로그 | `SIGHUP` 종료 후 `defunct` `0` · `dmesg` 오류 `0` | `ps -ef \| grep defunct`, `dmesg -T` |
| NFS I/O·잠금 | 키 입력당 RPC `0` · `flock` 호출 `0` | `nfsiostat`, `strace -c` |

## 구현 및 배포 전 확인 항목 {#checklist}

- [ ] `<GOSH_HOME>` 외부 시스템 파일(`csh`, `tcsh`, `vimrc`, `profile.d`) 무수정 상태 확인
- [ ] 공용 서버 NFS 계정에서 `source /path/.cshrc` → `gosh` 전환 및 `exit` 복귀 검증
- [ ] `PATH="$PATH:<GOSH_HOME>/bin"` 순서로 `/usr/local/bin` 우선 탐색 검증
- [ ] 모든 바이너리와 심링크에 플랫폼 접미사가 없고 `ipinfo` 에 별칭이 없는지 확인
- [ ] `ipinfo -mac` 이 `/user/caedhcp/{3옥텟}`(.0 없음) ISC DHCP 파일을 캐시·매핑하는지 검증
- [ ] `./deploy.sh` 실행 시 내부 위험 명령이 차단되지 않고 `>` 파일에 `[GUARD]`·`[bridge]`·`hl` ANSI 코드가 저장되지 않는지 검증
- [ ] `hl` 활성 상태에서 빈 프롬프트 회색 안내 문구가 보이고 입력 시작 또는 `hl -c` 시 사라지는지 검증
- [ ] 완성형 UTF-8 한글 유입 시 출력 오염 없이 상태바 배지만 `IME:SYS` 로 바뀌는지 검증
- [ ] Vim 격리 `VIMINIT` 에서 `\v`·`\h`·`\t`, `:%!명령어`, `F1` 치트시트, `ESC` 자동 `EN` 동작 확인
- [ ] `vimdiff` (`&diff`) 실행 시 좌우 분할·diff 색상 유지, 세로 스플릿 금지, 정렬키 차단, diff 단축키 안내 확인
- [ ] 유휴 CPU `0.0%`, `VmRSS` 25 MB 이하, `NLWP` 8 이하, 100회 PTY/FD 누수 `0`, `dmesg`·`defunct`·NFS `flock` `0` 검증
