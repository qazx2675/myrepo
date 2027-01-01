# BUNDLE.md — 번들 도구

`dist/gosh/bin/` 에 함께 넣은 도구입니다. goscp 는 2026-12-31, gossh 는 2026-12-30, cmdpick 은 2026-12-27, toolhub 은 2026-12-26 에 각 원본 소스에서 새로 빌드했고, srv_handover 는 2026-12-30 판입니다 (Go 1.27.5, `CGO_ENABLED=0`, `-trimpath -ldflags "-s -w"`, 정적 linux/amd64, 각자의 테스트 통과).
`PATH="$PATH:<GOSH_HOME>/bin"` 순서라 서버에 같은 이름의 도구가 설치돼 있으면 그쪽을 먼저 씁니다. `/usr/local/bin` 의 gossh·goscp 가 번들과 다르면 install.sh 가 바꿀지 묻습니다(v1.14.2, README 1-3).

| 파일 | 원본 | 원본 브랜치 / 커밋 | 비고 |
|---|---|---|---|
| bin/gossh | gossh-standalone 소스 | gossh-standalone / 57d904b (master c47b356 `.claude/공통/gossh` 와 같은 소스) | 병렬 SSH (pdsh 방식). `-J 경유서버` 면 모든 대상을 경유 서버(root·22)를 거쳐 접속. `-b` 요약 줄(`svr[01-10],db1`)을 그대로 `-w` 목록에 씀, 접속불가는 한 줄에 한 대, `svr1`·`svr01` 구분. `-spec` 은 서버 사양 조사 |
| bin/goscp | goscp-standalone 소스 | goscp-standalone / 7876d69 | 병렬 SCP, 3-way SHA-256 검증. ESXi 대상 가능(`base64` 가 없으면 `openssl` 로 대신 풂). 백업 이름에 날짜·시간, `-J 경유서버` 지원. `-w 목록` 한 줄에 "서버 파일 /목적지" 세 칸이면 서버마다 다른 파일(보내기 전 표, 틀린 줄이 있으면 아무것도 안 보냄), 가로로 적은 서버 목록은 세로 정렬할지 물음, 치명 경로 차단 없음(공유 스토리지 다중 쓰기 차단은 유지). `-r` 은 디렉토리 링크도 따라가 복사(순환 링크는 오류), 원본 `..` 거부, 호스트 파일의 `qwer[2660,2671]` 을 한 항목으로 읽음, `-r`·여러 파일은 파일 수정 시각을 원본 그대로 |
| bin/cmdpick | cmdpick 소스 (v0.3.4, `cmdpick_os8`) | cmdpick / 380a8ef | 명령 결과·붙여넣은 글을 드래그해 awk/grep/sed 명령을 만들고 Enter 로 셸 입력줄에 넣음 (gosh 안에서는 gosh 가 입력줄에 넣어 줌), R 은 gossh·pdsh 로 보낼 따옴표 없는 한 단어, 빈 칸에 회색 안내 |
| bin/toolhub | master `.claude/HPC/toolhub` 소스 | master 4f0f91a (toolhub v0.4.2, 저장소에 커밋된 `toolhub_os8` 그대로. toolhub 브랜치 376472c 와 같은 파일) | mn/mnc 디렉터리 점프 TUI. 이동마다 etc/mn_stats.log 에 한 줄(자주 검색됨), 빈 검색창에 회색 안내 |
| bin/rgrep | rgrep 소스 (Rust, `bash build.sh`, `x86_64-unknown-linux-musl` 정적, vendor 로 오프라인 빌드, `tests/diff_egrep.sh` 로 원래 grep·egrep 과 비교 통과) | rgrep / f031953d | 색인 없는 병렬 grep·egrep 대체 (rgrep 0.3.0). grep·egrep 링크는 `rgrep --link` 를 직접 실행할 때만 생김. Debian 계열의 `/usr/bin/rgrep` 처럼 같은 이름이 있으면 그쪽을 먼저 씀 |
| bin/srv_handover | myrepo_agy `srv_handover` 브랜치 (v1.5.0) | 82f24f5 (저장소에 커밋된 `srv_handover_os8` 를 그대로 넣음, go1.24.3 — gosh 에서 다시 빌드·시험하지 않음. myrepo 의 srv_handover 브랜치·master 는 1.1.2) | 서비스일자에 못 넘긴 서버의 접속·HT 를 점검하고 이관 기록·요청 문구·주간 메일을 관리하는 TUI. 설정·기록은 `<GOSH_HOME>/bin` 에 생기며 묶음에 넣지 않음 |
| bin/mn (mnc 는 설치 때 만드는 링크) | share/bin/mn | 이 브랜치 | toolhub 래퍼. 고른 폴더를 `<GOSH_HOME>/run/<서버이름>/gosh_cd_<uid>_<pid>` 에 적고 gosh 가 cd |
| etc/srv_handover.conf.sample, etc/servers.txt.sample | myrepo_agy `srv_handover` | 82f24f5 | srv_handover 설정·서버 목록 예시. `<GOSH_HOME>/bin/` 에 `.sample` 을 뺀 이름으로 복사 |
| etc/recommend.conf.sample | `recommend.conf.sample` | toolhub / d4b7948 (내용 같음) | toolhub 추천 작업 예시 |
| etc/dir.conf.sample | share/etc/dir.conf.sample | 이 브랜치 | mn 경로 목록 예시. `dir.conf` 로 복사하면 mn·mnc 에 나옴 |

- `bin/kspart` 는 번들이 아니라 이 저장소의 `cmd/kspart` 를 `setup.sh` 가 gosh 와 함께 빌드합니다.
- mn 디렉터리 목록은 `<GOSH_HOME>/etc/dir.conf` 에 두면 읽습니다 (형식은 toolhub 의 dir.conf.sample).
- 다시 빌드하려면 원본 소스 폴더에서 `CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o <이름> .` 후 `dist/gosh/bin/` 에 덮어쓰고, `bash setup.sh` 로 `SHA256SUMS` 와 `dist/gosh-linux-amd64.tar.gz` 를 다시 만든 뒤 이 표를 고쳐 커밋하십시오.
- `hl` `ipinfo` `unzi`(→ gosh), `mnc`(→ mn) 링크는 저장소에 넣지 않습니다. Windows 에서 받으면 글자 파일로 바뀌기 때문이며, `install.sh` 가 설치할 때 만들고 한 파일 설치본에는 링크로 들어 있습니다.
