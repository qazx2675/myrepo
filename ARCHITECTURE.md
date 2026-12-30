# ARCHITECTURE

사용법은 [README.md](README.md), 흐름도는 [WORKFLOW.md](WORKFLOW.md)·[workflow.svg](workflow.svg)·[docs/svg/](docs/svg/README.md) (명령·키별 31개).

## 폴더 구조 및 파일 역할

| 파일/폴더 | 역할 | 비고 |
|---|---|---|
| `main.go` | 최상단 빈 변수(9개 + `awx_profile_1~9` + 변경 키 4개 `enable_ip_change`·`enable_ldap_change`·`ip_engine`·`ldap_engine` + 0.8.0 `newhost_template_1~9`·`work_os6_over` = 32개) + CLI 분기(무인자 리포트·--start/--stop/--restart·snapshot·done·request 포함) + 상수(주기/대기/정체 시간) · `--admin`(0.7.0) · `-user`(0.7.3, `splitUser`) · `newhost`·`s`(0.8.0, 해당 CLI 진입) · `work-relay`(내부용, os6_mgmt → os8_mgmt 기록 중계) | 실행 대상 |
| `newhost_shared.go` · `conf/newhost_templates.txt` | 신규 설치 양식의 공용 템플릿 160개: 파일 읽기, 이름 인식(조각 순서 무관), `? 검색어` 선택 화면, 인프라 선택. 이력 추천에는 쓰지 않음 |
| `daemon.go` | 데몬 루프: queue 수거·경로 판별·ping 감시·준비확인·스케줄·run 큐. `step` 이 `fenced()`(`ownerCheck`)로 다른 데몬 출현을 감지하면 저장 없이 loop 종료 | 상태기계 중추 |
| `state.go` | Job/Host 구조체, JSON 원자 저장/복원 (재기동 후 이어하기) | 상태 영속화 |
| `icmp.go` | raw 소켓 ping (echo id+seq 로 호스트 매핑) | local 경로 |
| `probe.go` | probe 하위명령(os6_mgmt 쪽) + os6 장기 ssh 세션 관리 | os6 경로 |
| `check.go` | 준비확인: gossh -pm uptime, anaconda 감지, READY 판정 (local/os6). 0.8.0: 호출 1회 전체 **60초 제한**(`checkTimeout`, 초과 시 프로세스 그룹 종료·사유 `시간 초과(60초)`), os6 ssh 옵션 `-o BatchMode=yes -o ConnectTimeout=10` + `remoteBash`, **gossh 출력 해석 통일**(`parseGossh` — ANSI 제거·`호스트: 내용` 분리·FQDN↔짧은 이름 맞춤·`ERROR:`/`SSH 접속 실패` 사유 인식, 해석 실패는 `logGosshUnparsed` 가 로그 `[!] gossh 출력 해석 실패`) | 설치 완료 감지 |
| `runner.go` | os_check 실행(-auto / -auto-check), os6 gossh 래퍼 생성(`os6WrapperScript`), code 파일 작성, wall 발송. 0.8.0: **`shq`**(셸 인용)·**`remoteBash`**(원격 명령을 `bash -c '…'` 로 감쌈, `!` 가 있으면 base64) 가 여기 있고 check·ldapbk·second·client·changerun 이 같은 함수를 씀 | run 실행 |
| `ensure.go` | ensure 하위명령: flock + setsid + daemon 백그라운드 기동. 중복 데몬 방지: `lockHeldCheck`(lock inode·pid 파일 확인), `findDaemonPids`(/proc 스캔, 같은 `AUTO_SETUP_DIR` 의 daemon), `stopStrayDaemons`(기동 시 SIGTERM) | cron 훅 |
| `log.go` | /tmp/auto_setup/auto_setup.log 관리 (10MB 롤오버) | 로깅 |
| `notify.go` | wall 알림 발송 | 결과 공유 |
| `paths.go` | `os6_os_check_sh`·`awx_dir` 해석, dhcp.sh 링크 후보 (autofs 동일 경로 포함) | 2차 |
| `conf.go` · `conf/auto_setup.conf.example` | 빈 변수를 설정 파일(`conf/auto_setup.conf`)로 채움 (빌드 변수가 우선). 0.7.0: 변경 메뉴 가시성(`ipChangeEnabled`·`ldapChangeEnabled`), 엔진 경로(`engineBin`), 변경 conf 디렉터리(`changeConfDir`) | 0.3.0, 0.7.0 |
| `conf/setup_guide.sh` · `conf/update_v0.4.0.sh` · `update_v0.6.0.sh` · `update_v0.7.0.sh` · `update_v0.8.0.sh` · `conf/vars.manifest` | 빈 변수 입력 가이드·현장 사본 업데이트(git-upload-sk 틀로 **생성**, 직접 고치지 말고 manifest 수정 후 재생성)·변수 목록(현재 32개). `update_v0.8.0.sh` 는 앵커 `ldap_engine=` 뒤에 `newhost_template_1~9`·`work_os6_over` 빈 변수를 추가 (`--dry`·`--undo`) | 0.4.0~0.8.0, `test/run_setup_scripts.sh` |
| `model.go` | 호스트 단계(Stage)·한글 라벨·정체 판정, 그룹(yml) 집합, Snapshot 구조체·BuildSnapshot (CLI·TUI·원격 공용) | 2차 |
| `client.go` | SnapshotSource(로컬/원격), gossh 원샷 전송·출력 복원 = 원격 클라이언트 모드. 0.8.0: 원격 명령이 `remoteBash` 로 `sh -c` → `bash -c` (`remoteCommand`) | 2차 |
| `ctl.go` | `--start/--stop/--restart`, snapshot/done/request 명령, 색 메시지 | 2차 |
| `tui.go` | TUI 루프: raw tty, 키 파싱, 화면 전환, 자동 갱신, 수동 OS 체크 요청 (입출력·시계 주입). `m` 키는 `change_tui.go` 로 넘김 (0.7.0). 0.8.0: `h`·`w` 는 `menu_tui.go`, `s` 는 `work_tui.go`, `w`→2 는 `newhost_tui.go` 로 넘기고 인라인 줄(`inlineSel`)·신규 설치 양식·gossh 작업 화면을 그리기 분기에 추가 | 2차 |
| `view.go` | TUI 전체 화면 보기: 수동 실행(c/t) 결과, g 재확인 진행, v 최근 결과 (데몬 기록·code 본문을 읽어 실시간 표시) | 단위 테스트 `mode_test.go` |
| `awxprofile.go` | conf 의 `awx_profile_1`~`9` 파싱 (`nodeinfo(y/n)\|OS값\|설명`, OS 값 검증, 무효 프로파일은 사유와 함께 제외) | 0.6.0, `awxprofile_test.go` |
| `oneoff.go` | `x` 키: 체크스크립트 단독 실행 (user 선택 → 호스트 입력 → t/c → 임시 디렉터리에서 os_check 실행 → 결과 창, 기록 안 남김) | 0.6.0, `oneoff_test.go`, `oneoffExec` 등 주입 |
| `awxrun.go` | `w` 키: awx_dir 의 01 을 TUI 밖 터미널에서 실행 (auto 프로파일 선택, `AWX_AUTO*` 환경변수, Ctrl+X 즉시 취소, 끝나면 복귀) | 0.6.0, `awxrun_test.go`, `awxExec` 주입 |
| `change.go` | `m` 변경 메뉴 상태기계(메뉴→user→infra→입력→dry-run→미리보기→yes→실행→결과), 메뉴 가시성(`changeMenuItems`), 입력 정규화(`parseIPInput`·`parseHostInput`), infra 목록, bindpw 마스킹(`secretMask`), assets site 조회 | 0.7.0, `change_test.go`, `changeExec` 등 주입 |
| `changerun.go` | 엔진·gossh 외부 실행(`changeExec`), os8 → os6_mgmt 경유(`routed`), 엔진 인자(`ipEngineArgs`·`ldapEngineArgs`, LDAP 은 항상 `-no-restart`), 엔진 출력 파싱, 취소(프로세스 그룹 SIGTERM → 3초 뒤 SIGKILL), 임시 디렉터리(0700) | 0.7.0, `changerun_test.go`, `change_s6_test.go` |
| `changerec.go` | user 별 기록 `changes/<user>/<시각>_<kind>.json`(디렉터리 0700, 파일 0600, 원자 갱신), 원복·auto.appl 대상 자동 채움(`changeAutofill`), 원복 성공 뒤 이전 기록 갱신(`markAfterRun`), `auto_setup.log` 요약 한 줄 | 0.7.0, `changerec_test.go` |
| `change_render.go` | 변경 흐름 화면 문자열(`renderChange`): 입력·dry-run·미리보기·실행·결과 표, 위험 문구 빨강, 줄바꿈(`wrapSegs`) | 0.7.0, `change_render_test.go` |
| `change_tui.go` | `m` 키 연결: 인라인 메뉴 줄(`changeMenuLines` → `selection.Inline`, 0.7.1 — 전체 화면 `renderChangeMenu` 는 제거), 흐름 시작·tick·종료, 원격(os6) 안내 문구 | 0.7.0, `change_tui_test.go` |
| `done_tui.go` | `d` 수동 완료(0.7.1): 화면 2 인라인 프롬프트·확인(`doneState`, 대상은 그리기·실행마다 스냅샷으로 재계산), 로컬 `markDone` / 원격 `remoteRun("done" …)` | 0.7.1, `done_tui_test.go` |
| `userfilter.go` | `-user <이름>` / `-user=<이름>` 해석(`splitUser`: 영문·숫자·`. _ -`, `.`·`..` 거부), `forceUser`, 지정 user 의 job 만 남기는 `userFilterSource`(`filterSnapshotUser`) | 0.7.3, `userfilter_test.go` |
| `sessionuser.go` | 세션 user: `fixedUser`·`headerUser`·`needSessionUser`(`-user` → 세션 user → 처음 한 번 선택, 선택 화면은 `x` 의 user 단계 재사용)·CLI 용 `askUserCLI`(3번까지 묻기)·`readLineRaw` | 0.8.0, `sessionuser_test.go` |
| `menu_tui.go` | `h`(호스트 작업, 화면 2)·`w`(AWX) 항목별 인라인 메뉴: `hostMenu`·`awxMenu`·`handleMenu`·`pickMenu`(글자·번호 선택 → 숨은 단축키 핸들러 `handleDetail` 호출)·`menuLines`(항목 단위 줄바꿈). `startWork`·`startNewhost` 가 `s`·`w`→2 의 연결 지점 | 0.8.0, `menu_tui_test.go`, 골든 `tui_menus_*` |
| `flow_tui.go` | 전체 화면 흐름 공통 부품: `flowFrame`/`renderFlow`(제목·고정 머리·스크롤 본문·입력 줄·안내 줄)·`flowScroll`(↑↓ PgUp/PgDn)·`pasteBuf`(여러 줄 붙여넣기, 빈 줄·`.`·Ctrl+D 로 끝)·`bgTask`/`startBG`/`fastTickWhile`(백그라운드 계산 + 1초 tick) | 0.8.0 (신규 설치 양식·gossh 작업이 씀) |
| `newhost.go` | 신규 설치 양식 순수 로직: 붙여넣기 해석(`nhParseLine`, MAC 4형식 → 소문자)·중복 검사(`nhCheckDups`)·고치기 명령(`d`/`e`)·템플릿 목록(`loadNewhostTemplates` = conf + user 별 `templates`, `+` 추가)·지정 미니 언어(`nhParseAssign`)·이력 추천(`loadNewhostHistory`)·12필드 줄(`nhLine`)·저장(`newhostSave`: 백업 → 임시 파일 + rename → history 사본)·AWX 환경(`newhostAwxEnv`: nodeinfo N 강제·`AWX_DNS_CHECKED`) | 0.8.0, `newhost_test.go` |
| `newhost_lookup.go` | 신규 설치 양식의 hostname 만 적은 줄 조사: `ipinfo -mac -w` 실행·출력 해석, DHCP 미등록 서버의 NIC MAC 조사(gossh, 응답 없으면 os6 경유, 읽기 전용). `newhostLookup` 은 테스트 주입점 | `newhost_lookup_test.go` |
| `newhost_tpl.go` | 템플릿 한 줄 파싱·검증(`parseNewhostTpl`: `별칭\|infra nic disk 용량 os boot`, disk → root 파티션 유도), conf `newhost_template_1~9`, gossh 작업 기준 대수 `work_os6_over`(`parseWorkOS6Over`/`workOS6Over`, 비면 1000) | 0.8.0, `newhost_tpl_test.go` |
| `newhost_tui.go` | 신규 설치 양식 5단계 상태기계·화면(`newhostState`: 붙여넣기 → 템플릿 지정 → DNS(a/n/s/q) → 미리보기 → 저장 확인), `startNewhostFlow`(os8_mgmt·awx_dir 확인 → 세션 user), 저장 뒤 AWX 실행 연결(`newhostAwx`·`runNewhostAwx`), CLI `cmdNewhost`. `newhostDNS` 는 테스트 주입점 | 0.8.0, `newhost_tui_test.go`, 골든 `tui_newhost_*` |
| `dnscheck.go` | DNS 점검 엔진: resolv.conf 읽기(`readDNSConf`)·search/ndots 후보(`dnsCandidates`)·최소 DNS 클라이언트(UDP, 잘림 시 TCP)·서버별 질의(`dnsResolver`, 3번 실패한 서버 건너뜀)·판정 5종(`dnsJudge`)·`CheckDNS`·중복 경고(`dnsAddWarnings`: 목록·DNS·PTR)·표(`RenderDNSTable`)·교체(`ApplyDNS`). awx_script 01 의 `dns_check` 와 **같은 규칙** | 0.8.0, `dnscheck_test.go`(가짜 DNS 서버) |
| `work.go` | gossh 작업 기록 로직·저장소: 호스트 붙여넣기 해석(`workParseHosts`)·`/tmp/auto_setup/lists/<3자리>` 이름(`workNewName`)·기록 형식(`workRec`/`workDB`, index.jsonl 추가 전용)·실행 경로(`workPlan`)·gossh/ssh 명령(`workLocalArgv`/`workOS6Inner`)·`script -q -f -c` 래퍼(`workScript`)·출력 판정(`judgeWork`)·정리(`workCleanOut` 출력 7일·user 당 200MB, `workCleanTmp`, 데몬이 하루 한 번 `workCleanAll`)·os6→os8 중계(`remoteWorkStore` ↔ `cmdWorkRelay`) | 0.8.0, `work_test.go` |
| `work_tui.go` | gossh 작업 화면(`workState`: 목록 → n 새 작업 / Enter 항목 메뉴 / `/` 검색 → 명령 입력 → 확인 → TUI 를 떠나 실행)·`openWork`·CLI `cmdWork`·결과 보기(`less -R`, `workLess` 주입) | 0.8.0, `work_tui_test.go` |
| `tcsh_live_test.go` | **랩 전용** 시험: 로그인 셸이 tcsh/csh 인 계정으로 진짜 ssh 접속해 준비확인·LDAP `gosshBatch`·2차 체크·gossh 작업·원격 클라이언트가 `!` 가 있어도 동작하는지 확인. 환경변수 `AS_TEST_LOGIN_MGMT=<user@host>` 가 없으면 SKIP | 0.8.0 (CI 에서는 SKIP) |
| (임시 파일) | `state.go` `useDataTmp`(TMPDIR=`<데이터 디렉터리>/tmp`)·`cleanStaleTmp`(48시간 지난 항목, 데몬 하루 1회), `runner.go` `remoteTmpSh`(원격 임시 파일을 그 서버의 `${AUTO_SETUP_DIR:-/tmp/auto_setup}/tmp` 에 만들고 ssh 가 끊겨도 트랩으로 삭제 — 준비확인·LDAP·래퍼 2개·2차 체크·gossh 작업·원격 클라이언트 공통), 체크 run 은 `runs/<code>/tmp` 를 TMPDIR 로 주고 끝나면 삭제 | `tmpdir_test.go`, `tmpclean_linux_test.go` |
| `test/demo_change.sh` · `test/run_change_os.sh` · `test/run_change_lab.sh` | 변경 메뉴 모의 환경 / RHEL 7·8·9 fixture 판정·`-no-restart` 검증 / .58 자기 자신 실동작 (fixture 경로만) | 0.7.0 |
| `test/lib_change.sh` · `test/fake_gossh.sh` | 변경 시험용 fixture 노드·conf 생성 / 가짜 gossh (호스트별 fixture 루트에서 엔진 스크립트를 로컬 실행, systemctl 등은 호출만 기록) | 0.7.0 |
| `계획서_v0.7.md` | v0.7.0 명세 (확정 사항 §1, 단계 §3, 불변 조건 §0) | 구현 기준 |
| `render.go` | 순수 렌더 함수(상태→문자열): 화면 1·2·도움말·plain, 색 규칙. 0.8.0: 안내 줄 둘째 묶음 `menuHint`(`h 호스트 작업  w AWX·신규설치  m 변경  s gossh 작업  x 단독 체크`)·`hintStyles`(h·s 색)·도움말(항목별 메뉴) | 2차, 골든 테스트 |
| `tty_linux.go` / `tty_other.go` / `tui_hook.go` | raw 터미널(termios ioctl)·창 크기 / 비 Linux 대체 / 리포트 진입 훅 | 2차 |
| `done.go` | 완료기록 인정 규칙·수거(`acceptDoneRecords`, `<os6_run>/done` 도 같은 규칙), 수동 완료(`markDone`) | 2차 |
| `os6run.go` | os6_mgmt 직접 실행의 공유 기록 `<os6 auto_setup 디렉터리>/os6_run/`: 잠금(`active/`, `os6Acquire`·30초 mtime 갱신)·run 기록(`runs/`)·완료기록(`done/`, `os6WriteDone`)·스냅샷 캐시(`cache/`), 데몬 `os6Scan`(잠금 호스트 → `os6Hold`, 3분 갱신 없으면 무시), 스냅샷 비고(`annotateOS6`) | 0.8.x, `os6run_test.go` |
| `os6run_tui.go` | os6_mgmt(원격 클라이언트) TUI 의 `g`·`c`·`t` 를 이 서버에서 바로 실행(데몬 없이 TUI 안에서 1회, `realRunner` 재사용·hasOS6=false), 진행·결과 보기, 실행 중 종료 막기 | 0.8.x, `newOS6Runner`·`newOS6Checker` 주입 |
| `os6_truble.sh` | os6_mgmt 경유 장애 점검(읽기 전용, os8_mgmt 에서 root): conf·이름·ssh 시간/원인 분류·로그인 셸·os6_autosetup/gossh·sshd 한도·병렬 접속·데몬 로그. 원인 분류 규칙은 `check.go` `sshReasons` 와 같은 문구 | 0.8.x |
| `requests.go` | 요청 채널 `requests/*.req` 기록·수거(manual-run / cancel / refresh / recheck(g 재확인: os8 → os6)), 수동 run 스케줄. 수거 전 `claimRequest` 로 `requests/claimed/` 에 rename 선점 (데몬이 둘이어도 1회 처리) | 2차 |
| `ldapbk.go` | LDAP 백업(전달 시점)·binddn uid 비교(`Probe`, 읽기 전용)·공유경로(`ldap_share_dir`) 경유 백업 세트 복원(`Restore`) — 비교·복원 계획은 `ldapCompare` 공용 | 2차 |
| `hang.go` | gossh hang 감시: `hang_min` 넘은 호출에 SIGINT×2, +1분 뒤 SIGTERM (os6 래퍼는 SIGUSR1/2 로 원격 취소 중계), `max_runs` 병렬 run 풀과 함께 동작 | 설정체크 |
| `second.go` | 2차(이중) 체크: os6_mgmt 실행·결과 회수·code 섹션 병합 | 2차 |
| `iface.go` | Pinger/Checker/Runner/Notifier/Clock + (2차) LdapBackup/Second 인터페이스 | 테스트 주입점 |
| `*_test.go` / `testdata/` | 단위 테스트(state·daemon·daemon2·icmp·probe·check·runner·client·ctl·done·ldapbk·model·render·requests·second·tui·paths·route·change*·oneoff·awx*·menu·newhost*·dnscheck·work*·sessionuser·userfilter·pgkeys·dupdaemon), TUI 골든 파일 — `go test ./...` 398 PASS, 7 SKIP | 검증 |
| `setup.sh` | 빌드 + /usr/local/bin 설치 + cron + tmpfiles 등록 (멱등). 0.7.0: 변경 엔진 2개 빌드·설치, conf 샘플을 `/etc/auto_setup` 에 복사(기존 파일 유지) | 설치 도구 |
| `build_os6.sh` | **RHEL6 빌드 중단(2026-11-04)** — 옛 Go 1.20 빌드 스크립트로 남겨 둠(auto_setup_os6 갱신 안 함). 새 빌드는 `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o auto_setup_os8 .` (Go 1.26.5). 0.7.0: 엔진 os6 바이너리 2개(`../ip_change/bin`, `../ldap_setting/bin`) 도 빌드 | os6 빌드 |
| `../ip_change/bin/ip-change-engine_os6` · `../ldap_setting/bin/ldap-config-engine_os6` | RHEL 6 에서 엔진을 단독 실행할 때 쓰는 정적 바이너리 (0.7.0). 소스 변경 때 `build_os6.sh` 로 재빌드해 커밋 | 엔진 소스 옆 |
| `test/` | 대화형 점검(manual_check.sh 1~17단계), 목업 E2E(run_e2e.sh 86건, run_e2e2.sh 194건), 가이드·업데이트(run_setup_scripts.sh 54건), 변경 메뉴(run_change_os.sh 173건, run_change_lab.sh 18건), 공용(lib_e2e.sh), 스텁(gossh/ssh/wall), 모의 데모(demo_flow.sh 가짜 작업·데몬·스텁 / make_demo_jobs.sh 화면용 가짜 작업 — 데몬 없이 파일만) | 검증 하네스 |
| `auto_setup_os8` | 빌드 완료 정적 바이너리(Go 1.26.5, CGO_ENABLED=0, 변수 빈 값). **os8_mgmt·os6_mgmt 양쪽에서 사용**(RHEL6 빌드 중단). 회사 환경에는 Go 가 없어 저장소에 포함. **소스를 고치면 `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o auto_setup_os8 .` 로 재빌드해 커밋** | 배포 필수 |
| `auto_setup_os6` | 옛 os6 용 정적 바이너리(Go 1.20). 2026-11-04 이후 갱신하지 않음(기존 파일 유지) | 구버전 |
| `README.md` | 설치·사용·옵션 가이드 | 배포 필수 |
| `CHANGELOG.md` | 변경 이력 | 배포 필수 |
| `ARCHITECTURE.md` | 이 문서 — 폴더 구조, 함수 역할, 수정 가이드 | 개발 참고 |
| `WORKFLOW.md` | 흐름도(텍스트 mermaid) | 개발/설명 용도 |
| `workflow.svg` | 흐름도(SVG, v0.8.8 반영) | 브라우저 열람 용도 |
| `PR_CHECKLIST.md` | 풀리퀘스트 검증 항목 | CI 참고 |
| `사용법.txt` | 명령어 중심 빠른 참고 | 운영 담당자 용도 |
| `.github/workflows/ci.yml` | 폴더 내 CI (bash/shellcheck/go test) | 자동 검증 |
| `<저장소 루트>/.github/workflows/auto-setup.yml` | 이 폴더 변경 시만 도는 CI (paths 필터): Go 1.26.5 `build`·`vet`·`test` + `bash -n`, Go 1.20 문법 호환 job (0.8.0) | 자동 검증 |
| `docs/svg/*.svg` · `docs/svg/README.md` | CLI 명령 14개·TUI 키 17개 흐름도(라이트/다크 대응) + 목록 표. 각 그림 맨 아래 "코드:" 줄이 구현 위치 | 0.8.0, 문서 |
| `수정계획서.md` | v0.8.0 수정계획서 (인터뷰 결과, 확정 사항 §9, 단계별 모델 §11) | 참고(그대로 둠) |

## 런타임 디렉터리 구조

`/tmp/auto_setup/` (또는 `$AUTO_SETUP_DIR`):

```
/tmp/auto_setup/
├── auto_setup.log         # 상태 변화·실행·오류만 (주기 로그 없음, 10MB 롤오버 1개)
├── auto_setup.lock        # ensure 의 flock 파일
├── auto_setup.pid         # (2차) 데몬 pid — --stop/--restart 가 사용
├── queue/
│   ├── <epoch>_<user>_<pid>.job    # 01 이 전달한 작업 (user=, time=, 호스트줄, 그룹 줄 yml=…/all=…)
│   └── ...
├── jobs/
│   ├── <jobid>.json       # 진행 중 작업 상태 (hosts, groups, runs, 스케줄·stage 정보)
│   └── done/
│       └── <jobid>.json   # 완료·취소된 작업 (정리 정책 없음)
├── done/                  # (2차) 완료기록: <host> 한 줄 "epoch user sha256 source"
│   └── applied/           #   인정되어 이동된 기록
├── requests/              # (2차) 요청 채널: <epoch>_<kind>.req (manual-run / cancel), 5초 주기 수거
│   ├── active/            #   수락된 manual-run (run 이 끝나면 삭제)
│   └── rejected/          #   거부된 요청 (마지막 줄 reason=, 정리 정책 없음)
├── ldapbak/               # (2차) LDAP 백업 (0700, 자동 삭제 안 됨, bindpw 포함 원본)
│   └── <jobid>/<host>/    #   ldap.conf resolv.conf autofs.conf autofs_ldap_auth.conf nslcd|sssd.conf ntp|chrony.conf, meta.json (파일 0600)
├── changes/               # (0.7.0) m 변경 메뉴 기록: <user>/<YYYYmmddHHMMSS>_<kind>.json (디렉터리 0700, 파일 0600, 자동 삭제 안 됨)
├── recheck/               # (0.4.7) g 재확인 진행 기록: <jobid>.json (TUI 진행 창이 읽음)
├── newhost/               # (0.8.0) 신규 설치 양식: <user>/{templates, backup/<시각>.txt, history/<시각>.txt} (0700/0600, 자동 삭제 안 됨)
├── work/                  # (0.8.0) gossh 작업 기록: <user>/{index.jsonl(요약, 영구), lists/<xxx>.txt, out/<id>.log.gz(7일·200MB), relay/} (0700/0600)
├── runs/
│   ├── <code>/
│   │   ├── targets.txt    # 이 run 의 대상 호스트 목록
│   │   ├── dhcp.sh        # os_check 링크 (선택적)
│   │   ├── os_check.log   # os_check 실행 출력
│   │   └── second/        # (2차) 2차 체크: targets.txt, os_check.log, check.res_<user>* (정리 정책 없음)
│   └── ...
├── codes/
│   ├── <code>.txt         # 결과 코멘트 (결과리포트 + FAIL + LDAP·Splunk·커널 + 원본경로 [+ ### 2차 체크 (os6_mgmt)])
│   └── ...
└── bin/
    └── gossh              # os6 호스트 포함 run 일 때만 생성, 0755
```

- `/tmp/auto_setup/bin/gossh`: runner 에서 동적 생성, 실제로는 ssh 래퍼 (os6_mgmt 로 파일 전송)
- os6_mgmt 직접 실행 공유 기록 `<os6_autosetup>/os6_run/` (autofs 로 두 서버가 같은 경로, root 0755/0644, 모두 임시 파일 → rename):

```
<os6_autosetup>/os6_run/
├── active/<id>.lock   # 실행 중 잠금 JSON(id server pid login job user yml mode hosts started). os6 TUI 가 30초마다 mtime 갱신, 끝나면 삭제
├── runs/<id>.json     # run 기록 (state running → done|error, ended, code, abnormal, processed, failed, error, result)
├── runs/<id>.txt      # 결과 본문 (os6_mgmt 로컬 codes/<code>.txt 사본)
├── done/<host>        # 완료기록 "epoch user sha256 os6_direct" (설정체크+설정수정 정상 종료 때만) → 데몬이 인정하면 done/applied/
└── cache/snapshot.json # os6 TUI 가 마지막으로 받은 os8 스냅샷 (os8_mgmt 접속 불가 때 대신 표시)
```
  id = `<epoch>_<서버 짧은 이름>_<pid>`. os6 의 run 작업 파일(runs/<code>/, codes/, auto_setup.log)은 os6_mgmt 로컬 `${AUTO_SETUP_DIR:-/tmp/auto_setup}` 에 남는다.
- tmpfiles 등록(`x /tmp/auto_setup`): 무기한 감시 작업이 10일 tmp 정리로 삭제되지 않도록 제외

## 주요 함수 및 단계 매핑

### daemon.go 의 상태기계

| 단계 | 함수 | 입력 | 출력/부작용 | 설명 |
|---|---|---|---|---|
| ① | `doPoll()` | queue 디렉터리(5초 주기) | Job 로드 또는 생성 | 새 작업 수거, 중복 호스트는 기존 job 에서 제거 |
| ② | `doLookup()` | 호스트명 목록 | host → ip 매핑(net.LookupHost, 동시 32) | DNS 조회(job 수거 시 1회) |
| ③ | `ping()` 경로 판별 | 로컬 ping 결과 | host → route 배정(local/os6) | 첫 ping 로컬 실패 → os6. route=local 인데 로컬 무응답이면 다음 ping 은 `both`(로컬+os6 probe), os6 응답 → route=os6 전환 (0.4.0) |
| ④ | `doPing()` | 10초 주기 | host 의 up/down 판정, seen_down 설정 | raw ICMP 송수신, 미스 카운트 → down |
| ⑤ | `check()` | 30초 주기(후보만) | READY 호스트 판정 | gossh -pm uptime && anaconda 아님 && uptime < 경과시간. local 무응답 호스트는 같은 주기에 os6 경유 재확인, 응답 → route=os6 (0.4.0, `os6_gossh` 필요) |
| ⑥ | `scheduleRun()` | READY 변화 | run 이름 및 호스트 결정(7분/3분) | 첫 READY + 7분 또는 전부 READY 시 즉시 실행 |
| ⑦ | `doRun()` | run 큐 | os_check 호출, code 생성, wall 발송 | 동시에 1개 run만 실행, 실패해도 다음 run 진행 |
| ⑧ | (감시 계속) | | | 완료 호스트 제외 후 무기한 감시(cancel 까지) |

### check.go 의 준비확인

- **후보**: (미처리 && ping up && seen_down) || (기동 직후 1회)
- **local**: `gossh -pm -w <tmpfile> "cat /proc/uptime"`; `<tmpfile>_os_install` 에 없으면 anaconda 아님
- **os6**: ssh 로 os6_mgmt 에 임시 파일 생성 → gossh 실행 → 결과 수집 (원격 명령은 `remoteBash` 로 `bash -c` 감싸기)
- **시간 제한 (0.8.0)**: 두 경로 모두 호출 1회 전체 60초(`checkTimeout`) — 넘으면 프로세스 그룹을 종료하고 받은 출력까지만 해석, 호스트는 무응답 + 사유 `시간 초과(60초)`
- **출력 해석 (0.8.0)**: `parseGossh(out, hosts)` 하나가 준비확인(`parseCheck`)과 LDAP(`gosshBatch`)의 응답을 나눈다. 호스트 이름은 정확히 같은 이름 → 짧은 이름 순, 하나도 못 찾으면 `gosshOut.Head`(원본 앞 5줄)로 로그·`출력 형식 불일치` 표시

### runner.go 의 code 파일 생성

`codes/<code>.txt` 순서(확정):

1. **결과 리포트**: os_check.log 의 `############### 결과 리포트 ###############` ~ `###########################################` 블록 그대로
2. **설정체크**: `check.res_<user>_postapply` 에서 FAIL 포함 줄만, FAIL 없는 호스트는 `NO FAIL : host1 host2 … (N대)`
3. **요약 블록**: `===== LDAP 정보`, `===== SPLUNK 정보`, `===== 커널 버전`, `===== <infra> infra 커널 버전` 블록 발췌
4. **원본 경로**: `원본 : /tmp/auto_setup/runs/<code>/os_check.log`

### probe.go 의 os6 세션

- 상시 유지: `ssh -o BatchMode=yes -o ServerAliveInterval=30 <os6_mgmt> "<os6_autosetup>/auto_setup probe -i 10s"`
- stdin 으로 호스트 목록 전달 → stdout 에서 `host up|down` 파싱
- 세션 끊김 시 자동 재시작

## 2차: 양방향 동일 실행·요청 채널·완료기록·LDAP·2차 체크

### 원격 클라이언트 (client.go / ctl.go)

- `os8_mgmt` 가 비어 있지 않으면 `newSource()` 가 `remoteSource` 를 돌려주고 status/snapshot/code/cancel/done/request·리포트가 `remoteRun()` 으로 간다.
- 전송: 임시 목록 파일에 `<os8_mgmt>` 를 쓰고 `gossh -pm -script -w <f> "sh -c '<os8_autosetup> <하위명령> …'"`. 원격에서 stdout·stderr 를 파일로 받아 base64 + 표지줄(`==RC==`/`==O==`/`==E==`)로 실어 오고 `parseRemote()` 가 `host: ` 접두를 떼어 로컬과 같은 바이트를 복원한다.
- `--start/--stop/--restart/daemon/ensure` 는 원격 모드에서 거부(`remoteOnlyMsg`). 로컬 모드의 `--start/--stop/--restart` 는 pid 파일(`auto_setup.pid`)로 기동 확인·SIGTERM 대기.

### 단계(stage)와 스냅샷 (model.go)

| 단계 | 값 | 설명 |
|---|---|---|
| 대기 | `queued` | 전달됨, 아직 ping X 를 못 봄 |
| 배포중 | `deploying` | ping X(seen_down) |
| 설치중 | `installing` | anaconda 확인됨 |
| 부팅확인 | `booting` | seen_down 후 ping O, READY 아님 |
| READY | `ready` | 새 OS 부팅 확인, run 대기 |
| LDAP확인 | `ldap` | READY 직후 LDAP 비교 중 (conf `ldap_auto_restore=y` 면 비교·복원) |
| 체크중 / 2차체크 | `checking` / `second` | os_check run / 2차 체크 진행 중 |
| 완료 | `done` | processed (run / 완료기록 / 수동) |
| 정체 | `stuck` | seen_down 후 `installStuck`(60분)을 넘겨도 READY 안 됨 (`effectiveStage`, 데몬이 없어도 계산) |
| 보류 | `held` | READY 시점에 now − down_at(0 이면 job 전달 시각) > `stuck_hold_hours`(conf, 기본 24시간, 0=끔) → `host.hold`·`hold_at` 저장(재기동 유지). `held()` 호스트는 `ldapApply`·`schedule`(1차 대기·1차 목록·늦은 묶음)·`finishRun` 의 늦은 묶음 기준에서 빠지고 FirstReady/LateFirstReady 도 잡지 않는다. 보류 중 재부팅 뒤 다시 READY 여도 유지. 해제 = `release` 요청(`releaseHold`: 실행 중 run·os6Hold 호스트 제외, hold 지움·down_at=지금·ReadyAt=0·forceCheck → 같은 step 준비확인의 `applyCheck` 가 종전 READY 흐름) / 수동 run(`startManual` 이 설정수정 모드면 `ldapApplyNow` 먼저)·수동 완료(processed). 미처리라 `closeFinished` 는 job 을 닫지 않음 |
| 실패 | `failed` | os_check 비정상 종료 연속 `maxFails`(3)회 |

`snapshot` JSON 은 같은 디렉터리 내용 + 같은 시각이면 같은 바이트(정렬·시각 형식 고정). 로컬 실행과 원격 클라이언트 출력이 같음을 E2E(a)가 검증한다.

### 요청 채널 (requests.go)

`writeRequest()` 가 `requests/<epoch>_<kind>.req`(key=value 줄)를 임시파일 → link 로 원자 기록 → 데몬이 `collectRequests()` 로 수거. `manual-run` 은 완료 여부와 상관없이 수락(접속불가는 wall 에 표시)(→ `requests/active/`, run 큐에서 `scheduleManual()` 이 자동 run 이 없을 때 실행), 거부는 `requests/rejected/<같은 이름>` + 마지막 `reason=` 줄. `cancel` 은 `auto_setup cancel` 과 동일. `release`(jobid, yml|`*`)는 늦은 READY 보류 해제(`releaseHold`, 보류 호스트가 없으면 거부) — TUI `h`→`u`, CLI·원격 중계 `request release`. `ldap-restore`(jobid, yml 키에 호스트|그룹|`*`)는 LDAP 복원(`ldapRestoreReq` → `LdapBackup.Restore`) — `*`·그룹은 `ldapPending` 호스트만, 호스트 지정은 다시 비교 후 복원, 종료된 job(jobs/done)도 대상, 실행 중 run·os6 직접 실행 호스트는 건너뜀. 대상이 없으면 거부 — TUI `l`, CLI·원격 중계 `request ldap-restore`.

### 완료기록 (done.go ↔ os_check)

- os_check 의 `auto_record_done()` (빈 변수 `auto_done_dir`/`auto_done_host` 가 있을 때만)가 `done/<host>` 에 `epoch user sha256 source` 한 줄을 원자 기록(`auto_done_host` 는 gossh 원샷 500대 단위, base64 에 2글자마다 `.` 삽입).
- 데몬 `acceptDoneRecords()` + `judgeDoneRecord()`: 전달 이후 · 마지막 부팅 이후만 인정, 미래 시각 +5분 초과 거부, 재설치 증거 전이면 보류. 인정 시 `done_src=external|manual`, 기록은 `done/applied/` 로 이동.

### os6_mgmt 직접 실행 (os6run.go / os6run_tui.go)

- os6_mgmt TUI(`os8_mgmt` 설정 = 원격 클라이언트)의 `g`·`c`·`t` 는 요청을 보내지 않고 TUI 프로세스 안에서 1회 실행한다 (데몬 없음). `c`/`t` 는 `realRunner{osCheck: os6_os_check_sh 또는 os_check_sh}.Run(job 사본, 호스트, hasOS6=false)` — 데몬 run 과 같은 코드(hang_min 감시·run 임시 디렉터리 정리·code 파일). `g` 는 `Checker.Check("local")`(이 서버의 gossh)로 준비확인 결과만 보여 준다.
- 겹침: os6 은 시작 전 최신 os8 스냅샷의 체크중·2차체크·실행 중 수동 run 호스트와 다른 os6 잠금 호스트를 뺀다. 데몬은 매 step `os6Scan` → `os6Hold` 호스트를 `schedule`·`startManual` 에서 뺀다. 응답 판정은 데몬 시계로 "mtime 이 바뀌었는지"만 보므로 서버 간 시계 차의 영향이 없다 (3분 갱신 없음 = 무시, 로그 1회). 상태 없이 읽는 쪽(스냅샷 비고·다른 os6 TUI)은 지금 − mtime > 15분, 또는 같은 서버이고 pid 가 없으면 응답 없음.
- 완료: config_check 의 `auto_done_dir` 은 스크립트 안 빈 변수라(환경변수로 못 줌) auto_setup 이 postapply 결과로 같은 형식의 기록을 직접 쓴다 → 데몬 `acceptDoneRecords` 가 같은 규칙(전달 이후·마지막 부팅 이후·미래 +5분 거부·증거 전 보류)으로 인정.
- 실행 중 종료 막기: 루프의 `key`(q·EOF)·시그널 경로에서 `st.o6 != nil` 이면 끝내지 않고 `실행 중입니다 — 끝날 때까지 기다리세요`, EOF·시그널이면 끝난 뒤 종료(`quitAfter`). 끝나면 `o6.wake` 가 닫혀 루프를 깨운다.

### LDAP 백업/복원 (ldapbk.go, daemon.go `ldapBackup`/`ldapApply`)

- 백업: job 수거 직후 ping O·seen_down 아님 호스트에 gossh 로 파일 수집 → `ldapbak/<jobid>/<host>/`(0700/0600). 대상은 `lbFilePaths` 표(ldap.conf·resolv.conf·autofs.conf·autofs_ldap_auth.conf·nslcd.conf·sssd.conf·ntp.conf·chrony.conf; 필수는 ldap.conf 뿐, 없는 파일은 건너뜀), OS·s4 분기는 `detectScript()`.
- 백업 재시도·확정 규칙 (`ldapBackup(now)`): 후보는 `h.Ldap==nil`·미처리·seen_down 아님·**전달 직후 단계**(`deliveryStage`: ReadyAt=0 이고 stage 가 ""/queued/deploying)·ping O(또는 os6 막 판별 `ldapNow`)·**재기동 직후 준비확인(`startCheck`) 끝남**·재시도 대기 시각 지남. 일시적 실패(`ldapTransient`: 사유가 `무응답`·`수집 호출 실패` 로 시작 — gossh 접속 실패 사유는 `무응답: SSH 접속 실패: …`, 출력 없는 시간 초과는 `수집 호출 실패: 시간 초과`)는 확정하지 않고 `hostRT`(메모리, 재기동 시 초기화)에 횟수·사유를 두고 `ldapRetryGap`(60초) 뒤 재시도, `ldapRetryMax`(10회)째도 실패면 그 사유로 `none`. 재시도 중 seen_down 이 되면 `전달 시점 ping X` 대신 마지막 사유로 `none` 확정. 영구 사유(`OS 판별 불가`·`ldap.conf 없음`·`저장 실패`·`백업 실패`)는 즉시 확정. READY 이후(ping X 를 못 본 빠른 재부팅·NoPing/수동 재시도 확인 경로) 호스트는 새 OS 설정일 수 있어 수집하지 않고 `ldapApply`(READY 직후)·`ldapBackup` 이 `{backup:none, 전달 시점 백업 없음}`(재시도 사유가 있으면 그 사유)으로 명시 기록.
- 같은 호스트 재전달 (`addJob` → `ldapInherit`): 이전 진행 중 job 에서 호스트를 옮길 때 이전 `h.Ldap.Backup==ok` 이고 `ldapbak/<이전job>/<host>/meta.json` 이 있으면 디렉터리를 `ldapbak/<새job>/<host>` 로 옮기고(`moveBackup`, os.Rename) 새 job 호스트에 `{backup:ok}` 만 넘긴다(비교·적용은 새 job 에서 다시). 이어받으면 새로 백업하지 않는다. 옮기지 못하면 로그만 남기고 종전처럼 새로 백업.
- **복원은 명령으로만**: `LdapBackup` 은 `Probe`(비교만) / `Restore`(비교 후 필요하면 복원) 두 갈래이고 둘 다 `ldapCompare`(백업 로드·probe gossh 1회(+os6 경유 1회)·조건 판정·복원 세트(7↔8 변환) 준비, 원격 쓰기 없음)를 쓴다. 다른 진입점(ldap-test)이 job·ldapbak 없이 쓰도록 하위 함수로 나뉜다: `collectHosts(hosts, route)`(호스트 목록 수집, local 무응답은 os6 경유 — `Backup` 이 저장 전에 호출) · `compareEntries(route, host, bakDir, entries)`(probe·조건 판정·복원 세트 준비, 응답한 경로 반환 — `ldapCompare` 가 백업 로드 후 호출하고 os6 경유면 job 경로 갱신) · `convertEntriesFor(entries, auth, time)`(백업 세트를 대상 OS 종류용 파일 세트로 변환) · `restoreEntries(host, plan)`(공유경로 stage→복원→서비스 재시작→binddn 확인 — `Restore` 가 호출). `ldapApply`/`ldapApplyNow`(READY 직후·보류 호스트 수동 run 직전)는 conf `ldap_auto_restore`(`ldapAutoRestore`, 기본 꺼짐)가 꺼져 있으면 `Probe` — 복원 필요면 `pendingState`(`bindpw=diff`·`applied=false`·Reason 머리말 `ldapPendingPrefix` = `복원 대기(명령 필요)`, 비고 `LDAP 복원 대기`, 화면 2 키 안내 `l LDAP 복원(대기 N)`·h 메뉴 `l`)로 두고 로그에 복원 명령을 안내, 켜져 있으면 `Restore`. 이미 비교한(`Bindpw!=""`) 호스트는 다시 비교하지 않는다. 복원은 `request ldap-restore`(위 요청 채널)로만.
- gossh 호출 상한: local(os8)·os6 경로 모두 `sshLimit(timeout)` (conf `ssh_timeout` 반영, 기본 30초면 백업 130초·적용 85초). `gosshBatchWhy` 가 `parseGossh` 의 호스트별 `Why`(gossh 접속 오류 줄)를 함께 돌려주며 원격 파일 내용은 사유에 들어가지 않는다.
- 복원: READY 직후 os_check 전에 새 OS `ldap.conf` 의 `binddn` 줄에서 `uid=<값>` 의 값만 뽑아(`binddnSnippet` awk = Go `binddnUID`, bindpw 는 원격에서 읽지·출력하지 않음) 백업본과 비교 → uid 같고 auth/time 종류도 같으면 `same` 생략 / uid 다름·종류 다름(7↔8)·새 OS binddn uid 없음이면 `diff` 로 복원: `ldap_share_dir` 가 있을 때 `stageShare()` 가 `<ldap_share_dir>/.as_ldap_<crypto/rand 16바이트 hex>/<호스트>/` (0700, 파일 0600)에 백업 세트를 두고, gossh 명령(`restoreScript()`)에는 경로·mode·owner·group·서비스명만 실어 대상이 `cat` 으로 읽어 쓴다(restorecon, 서비스 재시작, 복원 후 binddn uid 재확인). 끝나면 성공·실패 모두 `defer os.RemoveAll` 로 공유 임시 디렉터리 즉시 삭제. 대상이 공유경로를 못 읽으면 `공유경로 접근 실패`(스크립트가 `==SHARE err` 로 종료, 아무것도 안 바꿈). `ldap_share_dir` 가 비면 복원하지 않고 `수동 복원 필요(ldap_share_dir 미설정, 백업: <경로>)`. 종류가 다른 auth/time 파일은 `lbConvert` 양방향 표(7→8: nslcd.conf→sssd.conf 0600, ntp.conf→chrony.conf 0644 / 8→7: sssd.conf→nslcd.conf 0600, chrony.conf→ntp.conf 0644, root:root; 순수 함수 `nslcdToSSSD`/`ntpToChrony`/`sssdToNslcd`/`chronyToNtp`)로 변환해 새 OS 경로에 쓰고(원래 파일은 쓰지 않음), 변환 오류는 `변환 실패: <파일>`(오류 내용 미기록)로 아무것도 바꾸지 않는다. 성공 사유는 Reason 에(`OS 종류 변경`·`새 OS binddn 없음`·`변환 …`). 백업 쪽 binddn uid 를 못 읽으면 `na`(`binddn 확인불가`). 명령줄·로그·상태·meta.json 어디에도 bindpw 가 없다(`ldapApplyTimeout` 45초).

### 2차(이중) 체크 (second.go, daemon.go `selectSecondTargets`)

1차 run 결과에서 route=local 의 접속불가(postapply 에 없음)·FAIL 호스트만 대상(route=os6·미READY 제외, 비정상 종료면 없음). `secondSSH()` 로 os6_mgmt 임시 디렉터리에서 `os_check -auto` 실행 → tar 회수 → `runs/<code>/second/` → code 파일에 `### 2차 체크 (os6_mgmt)` 섹션 이어붙임. 처리 = 1차 OK 또는 2차 OK. `os6_mgmt` 또는 `os6OSCheckPath()` 가 비면 생략.

### TUI (tui.go / render.go)

화면 그리기는 상태→문자열 순수 함수(`renderOverview`/`renderDetail`/`renderHelp`/`renderPlain`)이고, 입출력·크기·tick·시계는 `tuiEnv` 로 주입해 키 시퀀스 테스트가 가능하다. raw tty 는 termios ioctl(`tty_linux.go`). 비 tty·`--plain` 이면 색 없는 텍스트를 한 번 출력.

## 반드시 지킬 것

- **원복은 항상 `-no-restart`**: LDAP 엔진 호출 (dry-run·적용·원복) 인자는 `ldapEngineArgs` 가 만든다. 서비스 재시작을 막는 `ldapNoRestart` 를 빼지 않는다. `-print-script` 와 `-p`(비밀번호 인자) 는 쓰지 않는다.
- **bindpw 비노출**: 화면·기록(`changes/`)·로그·임시 파일·snapshot 어디에도 bindpw 를 남기지 않는다. 엔진 출력은 들어오는 즉시 `secretMask` 로 마스킹하고 DIFF 줄은 화면 꼬리에 넣지 않는다. 기록은 디렉터리 0700, 파일 0600. 단 LDAP 엔진의 gossh 명령줄은 base64 로 bindpw 를 싣는다 (ldap_setting 의 기존 설계, 주의사항은 README 「변경 작업」).
- **기존 동작 불변 (conf 꺼짐 + `--admin` 없음)**: `m` 은 무반응이고 안내 줄에 `m 변경` 이 없다. 60칼 이상 줄바꿈 규칙 외에는 화면·키·동작을 바꾸지 않는다. 기존 01·os_check 사용법은 그대로 둔다.
- **엔진은 바이너리로만 호출**: 엔진 코드를 auto_setup 에 흡수하지 않는다. 두 도구는 독립 사용 가능해야 한다.
- **os6_mgmt 로 보내는 원격 명령은 모두 `remoteBash`/`shq` 를 거친다** (0.8.0): 로그인 셸이 csh/tcsh 여도 `$(...)`·`${f}` 가 bash 에서 해석되게 `bash -c '…'` 로 감싸고, 경로·인자는 `shq` 로 인용한다. 새 원격 호출을 만들면 같은 함수를 쓰고, bash 래퍼(`os6WrapperScript`·`chgOS6WrapperScript`)는 같은 형태를 유지한다. 줄바꿈이 있는 inner 는 안 된다 (csh). 시험은 `tcsh_live_test.go`.
- **준비확인·`g` 의 외부 호출에는 60초 상한을 유지한다** (`checkTimeout`) — 시간 초과는 무응답 + 사유 `시간 초과(60초)`.
- **새 conf 변수는 빈 값으로만 추가** (0.8.0 방침): `main.go` + `conf/auto_setup.conf.example` + `conf/vars.manifest` + `update_v*.sh` 재생성 + README 빈 변수 표. 비어 있으면 기존과 똑같이 동작해야 한다.
- **DNS 규칙은 두 곳을 같이 고친다**: auto_setup `dnscheck.go` 와 awx_script `01.AWX_nodeinfo_V2.sh` 의 `dns_check` (판정 5종·중복 경고·속도 상수·`AWX_DNS_CHECKED`).
- **엔진 소스를 고치면** `build_os6.sh` 로 `ip_change/bin/ip-change-engine_os6`, `ldap_setting/bin/ldap-config-engine_os6` 를 다시 빌드해 커밋한다 (+x).

## 수정 요청 가이드

| 요청 | 확인 대상 | 참고 |
|---|---|---|
| 빈 변수 변경 (main.go 9개 / os_check 2개 / 01 1개) | `main.go`·os_check·01 최상단, README 빈 변수 표 | 커밋 시 빈 값 유지 |
| 주기/대기 시간 변경 | `main.go` 상수 (`pingInterval` 등) | daemon 루프에 반영됨 |
| ping 방식 변경 | `icmp.go` (현재: raw 소켓) | 성능·권한 영향 |
| 준비확인 로직 변경 | `check.go` (현재: uptime + anaconda) | §9-2 테스트 수정 필요 |
| 7분/3분 규칙 변경 | `daemon.go` `scheduleRun()` (현재: bootWait/lateWait) | 테스트 수정 필요 |
| os_check 실행 위치 변경 | `runner.go` `Run()` (현재: `/tmp/auto_setup/runs/<code>/`) | code 경로도 함께 변경 |
| code 파일 포맷 변경 | `runner.go` `buildCodeText()` | 순서 고정(계획서 §5-9) |
| wall 메시지 변경 | `runner.go` (현재: 호스트 가로 + code) | 안내는 README 에서 수정 |
| 로그 정책 변경 | `log.go` (현재: 상태·실행·오류만, 10MB 롤오버 1개) | 디스크 영향 검토 필수 |
| 기존 01·os_check 사용법 | 반드시 불변 | 계획서 C1 제약 |
| os6 빌드 호환성 | `build_os6.sh`, Go 1.20 (.60) | CGO_ENABLED=0 유지 |
| 정체 기준 변경 | `main.go` `installStuck`, `model.go` `effectiveStage` | 골든·단위 테스트 수정 |
| 완료기록 인정 규칙 변경 | `done.go` `judgeDoneRecord`, os_check `auto_record_done` | 위조·시각 규칙 테스트 필수 |
| LDAP 대상 파일·OS 분기 변경 | `ldapbk.go` `lbFilePaths`/`detectScript` | `ldap_check.sh` 와 동기화, bindpw 미노출·binddn 파서(Go/awk) 일치 확인 |
| 2차 체크 대상·병합 변경 | `daemon.go` `selectSecondTargets`, `second.go` | code 섹션 포맷 |
| TUI 화면·키 변경 | `render.go`(순수 함수), `tui.go`(키) | 골든 파일 갱신 (`testdata/tui_*.golden`) |
| 화면 아래 인라인 줄(m 메뉴·d 프롬프트) | `render.go` `selection.Inline` → `renderOverview`/`detailFoot` 의 꼬리 맨 끝, `tui.go` `inlineSel` | 닫혀 있을 때(Inline 비어 있음) 화면은 바이트 동일해야 함 (`TestInlineMenuOpenCloseByteIdentical`). 두 인라인은 동시에 열리지 않게 `handle` 에서 먼저 소비 |
| 준비확인 anaconda 처리 | `daemon.go` `applyCheck` | ping X 없이도 설치중(SeenDown·DownAt 설정). 종료된 job 은 `recheckApply` 가 건드리지 않음 (`anaconda_test.go`) |
| 요청 종류 추가 | `requests.go` `collectRequests`, `ctl.go` `requestArgsOK` | 원격 중계 인자 검증도 함께 |
| 변경 메뉴 항목·번호·표시 조건 | `change.go` `changeMenuItems` | 번호는 계획서 §1 로 고정 (1~5). 메뉴 가시성 테스트 갱신 |
| 변경 입력 형식 (`hostname ip`, 구분자) | `change.go` `parseIPInput`·`parseHostInput` | 잘못된 줄은 사유와 함께 제외 |
| 엔진 호출 인자 | `changerun.go` `ipEngineArgs`·`ldapEngineArgs` | `-no-restart` 유지 여부를 테스트로 확인 |
| 경유(os8 → os6) 규칙 | `changerun.go` `routed` | os8 먼저, 응답 없는 호스트만 os6 |
| 변경 기록 형식·위치·원복 자동 채움 | `changerec.go` (`createChangeRecord`·`changeAutofill`·`markAfterRun`) | 0600 유지, 원자 갱신 |
| 변경 화면 문구·줄바꿈 | `change_render.go`, `change_tui.go` | 골든 `testdata/tui_changemenu_*` 갱신, 폭 60/80/120 확인 |
| `h`·`w` 메뉴 항목·글자·번호 | `menu_tui.go` `hostMenu`·`awxMenu`, 안내 줄 `render.go` `menuHint`·`hintStyles`·`renderHelp` | 숨은 단축키(c t g v d x)는 그대로 동작해야 함. 골든 `tui_menus_*`·`menu_tui_test.go`, docs/svg 의 `tui_h_*`·`tui_w_*` |
| `-user`·세션 user | `userfilter.go`(`splitUser`·`filterSnapshotUser`), `sessionuser.go`(`needSessionUser`·`askUserCLI`) | `.`·`..` 거부 유지, x·w→1·m 은 기존처럼 매번 묻기 |
| 신규 설치 양식 — 붙여넣기 해석·MAC 형식·중복 | `newhost.go` `nhParseLine`·`nhNormMAC`·`nhCheckDups` | 잘못된 줄은 사유와 함께 막기 (`newhost_test.go`) |
| 신규 설치 양식 — 템플릿 형식·값 검사 | `newhost_tpl.go` `parseNewhostTpl`, conf `newhost_template_N` | root 파티션은 disk 로 유도, 01 의 12필드 순서(`nhLine`)와 일치 |
| 신규 설치 양식 — 지정 언어·이력 추천 | `newhost.go` `nhParseAssign`·`loadNewhostHistory` | 한 줄 전체 검사 후 적용(하나라도 틀리면 변경 없음) |
| 신규 설치 양식 — 단계·키·화면, 저장·백업 | `newhost_tui.go`, `newhost.go` `newhostSave` | 저장 전에는 파일을 바꾸지 않음, 백업 실패 시 중단 |
| 신규 설치 양식 → AWX 연결 | `newhost.go` `newhostAwxEnv`, `newhost_tui.go` `newhostAwx`·`runNewhostAwx`, `awxrun.go` | 프로파일을 고르면 nodeinfo N 강제, 안 고르면 자동 응답 없음(일반 실행), `AWX_DNS_CHECKED` |
| DNS 판정·중복 경고·속도 | `dnscheck.go` `dnsJudge`·`dnsAddWarnings`·`CheckDNS`, 상수 `dnsQueryTimeout` 등 | **awx_script 01 `dns_check` 와 동기화**, 테스트 `dnscheck_test.go` + awx `test/run_tests.sh` 21~23 |
| gossh 작업 실행 위치·기준 대수 | `work.go` `workPlan`, `newhost_tpl.go` `workOS6Over`, conf `work_os6_over` | 규칙: os8 ≤ 기준 → os8 + 접속불가만 os6 재실행 / 초과 → 전량 os6 / os6_mgmt 에서 열면 os6 직접 |
| gossh 작업 기록 형식·보관·정리 | `work.go` `workRec`·`workCleanOut`·`workCleanTmp`·`workCleanAll`, 상수 `workKeep`·`workUserCap` | index.jsonl 은 추가 전용, 디렉터리 0700·파일 0600 |
| gossh 작업 화면·키 | `work_tui.go`, 흐름 부품 `flow_tui.go` | 실행은 TUI 를 떠나 `script` 로 (`workOutside`) |
| os6 원격 명령 감싸기·인용 | `runner.go` `remoteBash`·`shq`, 래퍼 `os6WrapperScript`·`changerun.go` `chgOS6WrapperScript` | `!` 는 base64, 새 호출도 같은 함수 사용, `tcsh_live_test.go` 로 랩 확인 |
| gossh 출력 해석·FQDN/짧은 이름 | `check.go` `parseGossh`·`logGosshUnparsed` | LDAP 수집 응답은 원본 로그 금지 (bindpw) |
| 준비확인·재확인 시간 제한 | `check.go` `checkTimeout` | 60초 고정(conf 변수 없음) |
| 새 conf 변수 추가 | `main.go`, `conf/auto_setup.conf.example`, `conf/vars.manifest` → `update_v*.sh` 재생성, README 빈 변수 표 | 빈 값으로만, 기존 값 불변 |
| 명령·키 흐름이 바뀜 | 해당 `docs/svg/*.svg` 의 단계와 "코드:" 줄, `workflow.svg`, `WORKFLOW.md`, README 표의 링크 | SVG 는 `xmllint --noout` 로 확인 |

## 테스트 주입점 (iface.go)

테스트에서 다음 구현체를 교체해 검증합니다:

| 인터페이스 | 테스트 구현 | 목적 |
|---|---|---|
| `Pinger` | `fakePinger` | ICMP 응답 시뮬레이션(up/down 시퀀스) |
| `Checker` | `fakeChecker` | 준비확인 결과(READY/미준비) 시뮬레이션 |
| `Runner` | `fakeRunner` | os_check 실행 결과(코드·호스트·abnormal) 시뮬레이션 |
| `Notifier` | `fakeNotifier` | wall 메시지 캡처 |
| `Clock` | `fakeClock` | 시간 진행(타이머 테스트: 7분/3분) |
| `LdapBackup` | 가짜 gossh/ssh(PATH 스텁) 또는 fake 구현 | LDAP same/diff/na/수동 복원 필요/공유경로 접근 실패·bindpw 미노출 |
| `Second` | 가짜 구현 / PATH 의 ssh 스텁 | 2차 대상 선별·병합 |
| `tuiEnv` | 가짜 In/Out/Size/Tick/Now | 키 시퀀스·골든 렌더 |
| `changeExec` (변경 메뉴 외부 명령 실행기) | Go 테스트의 가짜 실행기 / 엔진의 `-gossh` 로 `test/fake_gossh.sh` 지정 (모의·E2E) | 변경 흐름·경유·취소 시험 |
| `awxExec` (AWX 실행) | 가짜 실행기 | `w`→1·신규 설치 양식 뒤 AWX 환경변수 확인 |
| `newhostDNS` · `dnsResolvConf` · `dnsLocalDomain` | 가짜 DNS 결과 / 임시 resolv.conf + 가짜 UDP DNS 서버 | 양식 DNS 단계 · 판정 표 시험 |
| `workScript` · `workLess` · `workTmpDir` · `workUserCap` · `workRand` | 가짜 gossh 실행기·`less`·임시 `/tmp`·작은 상한·고정 난수 | gossh 작업 실행·정리·이름 시험 |
| `checkTimeout` | 짧은 값 + hang 하는 가짜 gossh/ssh | 60초 제한·프로세스 그룹 종료 시험 |
| 로그인 셸 `AS_TEST_LOGIN_MGMT` | 진짜 ssh (tcsh 계정) + 가짜 gossh 스크립트 | `tcsh_live_test.go` — 랩 전용 |

- 단위 테스트(state_test, daemon_test 등)에서 가짜를 직접 주입
- E2E(run_e2e.sh)에서 bash 스텁(gossh, ssh, wall) 사용

## 흐름도

전체 흐름도는 [WORKFLOW.md](WORKFLOW.md) 참고.
