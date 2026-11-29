# auto_setup, 어떻게 쓰면 되나요? {#auto-setup-guide}

AWX 01 을 실행한 뒤 **`auto_setup` 화면만 확인**하면 됩니다. 설치 감시부터 설정체크와 수정까지 자동으로 진행됩니다.

- 데몬은 crontab 에 등록되어 자동으로 작동하므로 직접 켤 필요가 없습니다.
- 평소에는 01 실행, 화면 확인, 결과 확인만 하면 됩니다.
- 화면에 정체, 보류, 실패 또는 LDAP 복원 대기가 보일 때만 키를 누릅니다.
- `c` 와 `t` 는 선택한 호스트가 아니라 그룹 전체에 실행됩니다.

@answer scope="os8_mgmt · crontab 등록된 환경 · 기본 설정 · master ad1d9649"
@meta locale=ko repo_url=https://github.com/qazx2675/myrepo repo_revision=ad1d9649fd08c0a668274510773c6d1f2fefac41
@source help title="TUI 도움말" path=.claude/HPC/auto_setup/render.go lines=1229:1256
@source confirm title="키를 누른 뒤 나오는 확인 문구" path=.claude/HPC/auto_setup/render.go lines=1150:1191
@source stage title="정체·보류·실패 판정" path=.claude/HPC/auto_setup/model.go lines=88:111
@source note title="비고에 표시되는 문구" path=.claude/HPC/auto_setup/model.go lines=483:524
@source golden title="실제 화면 출력 (테스트 골든 파일)" path=.claude/HPC/auto_setup/testdata/tui_stuck_plain_80.golden
@source ldaptest title="ldap-test 사용법" path=.claude/HPC/auto_setup/ldaptest/README.md lines=9:22
@source cron title="crontab 등록 내용" path=.claude/HPC/auto_setup/setup.sh lines=37:50
@source ensure title="ensure: 꺼진 데몬 시작" path=.claude/HPC/auto_setup/ensure.go lines=49:77

## 순서대로 따라 하기 {#quick-start}

@workflow id=user-path title="사용자가 할 일"
| role frontend | 사용자가 할 일 |
| role security | 문제가 있을 때만 |
| role database | 결과 |
| start | 1. AWX 01 실행 | frontend |
| open | 2. 상태 화면 열기 | frontend |
| look | 3. 조치할 호스트 있나? | frontend |
| act | 4. 맞는 키 누르기 | security |
| result | 5. 결과 확인 | database |
| start > open | |
| open > look | |
| look > act | 예 | security |
| look > result | 아니요 | emphasis |
| act > result | 처리 후 |

@steps id=user-steps
| s1 | 1. AWX 01 실행 | 평소처럼 01 을 실행합니다. auto_setup 화면에서 `ww` 를 눌러도 됩니다. 02 까지 성공하면 작업이 자동으로 전달됩니다. | user-path | start |
| s2 | 2. 상태 화면 열기 | `auto_setup` 을 실행합니다. `↑` `↓` 로 그룹을 고르고 `Enter` 를 누르면 호스트표가 열립니다. | user-path | open |
| s3 | 3. 조치할 호스트 있나? | 호스트표에서 `f` 를 누르면 정체·보류·실패 호스트만 보입니다. LDAP 복원 대기는 `f` 를 다시 눌러 전체 목록의 비고에서 확인합니다. 없으면 완료될 때까지 기다립니다. | user-path | look |
| s4 | 4. 맞는 키 누르기 | 정체는 `g`, 보류는 `u`, LDAP 복원 대기는 `l` 입니다. 실패는 원인을 확인한 뒤 `c` 를 누릅니다. [표시별 할 일](block:symptom)에서 자세히 확인하세요. | user-path | act |
| s5 | 5. 결과 확인 | 완료된 호스트의 비고에 `code 4821` 이 보이면 `q` 로 화면을 나간 뒤 `auto_setup code 4821` 을 실행합니다. 숫자는 예시입니다. 완료여도 FAIL 이 있을 수 있습니다. | user-path | result |

## 데몬은 어떻게 자동으로 작동하나요? {#cron}

os8_mgmt 의 root crontab 이 **매분** `auto_setup ensure` 를 실행합니다. `ensure` 는 데몬이 켜져 있으면 그대로 두고, 꺼져 있으면 다시 켭니다.[](source:cron)[](source:ensure)

@workflow id=cron-flow title="crontab 이 데몬을 확인하는 순서"
| role external | 자동 실행 |
| role backend | 데몬 |
| tick | crontab 매분 실행 | external |
| alive | 데몬이 켜져 있나? | backend |
| keep | 그대로 둠 | backend |
| launch | 데몬 시작 | backend |
| tick > alive | ensure |
| alive > keep | 예 |
| alive > launch | 아니요 | emphasis |

```text title="등록된 crontab"
* * * * * /usr/local/bin/auto_setup ensure >/dev/null 2>&1
```

```bash title="작동 확인: os8_mgmt 에서 root 로 실행"
crontab -l | grep 'auto_setup ensure'    # 등록 확인
pgrep -af 'auto_setup daemon'            # 데몬 1개인지 확인
```

@callout id=cron-note level=note title="데몬을 꺼도 다시 켜집니다"
| `auto_setup --stop` 으로 꺼도 crontab 이 남아 있으면 다음 실행 때(최대 1분 뒤) 다시 켜집니다. |

## 화면에서는 어디를 보나요? {#screen}

전체 합계에서 정체와 실패 대수를 먼저 봅니다. 막대의 `!` 는 정체·보류·실패이고, % 는 완료된 비율입니다. 설치 중에는 0% 여도 정상입니다.[](source:golden)

```text title="화면 1: 그룹 목록 (Enter 를 누르면 화면 2)"
 auto_setup 상태 리포트                   갱신 23:13:20  ● 데몬 실행 (pid 4242)
 전체 4  완료 1  진행 1  대기 0  정체 1  실패 1
--------------------------------------------------------------------------------
 job J1  user1  전달 11-14 21:13  4대  완료 1/4  all=(all).yaml
> web.yml                 ib/rhel8/pxe/y         4대 ###+++!!!!!!   1h06m   25%

 ↑↓ 이동  ←→ 작업 전환  Enter 상세  a 전체 보기  r 새로고침  ? 도움말  q 종료
 w AWX·신규설치  s gossh 작업  x 단독 체크
```

호스트표에서는 **단계**와 **비고**를 봅니다. 이 예시에서는 web002 가 정체, web003 이 실패이고 web001 의 결과 번호는 4821 입니다.

```text title="화면 2: 호스트표"
 job J1 / web.yml  (ib/rhel8/pxe/y)  완료 1/4
 설치중 1  완료 1  정체 1  실패 1
--------------------------------------------------------------------------------
  호스트    단계         경과  비고
  web001    완료            -  code 4821
> web002    정체        1h06m  READY 안 됨, 설치 1h06m, 이름 미해결
  web003    실패        5m00s  LDAP 적용실패, 실패 3회
  web004    설치중     15m00s  anaconda, 설치 15m00s
--------------------------------------------------------------------------------

 [c] 설정체크 + 설정수정   [t] 설정체크만(수정 안 함)   [g] 재확인
 [v] 최근 결과 - 완료 여부와 상관없이 그룹 전체 시도

 ↑↓ 이동  ← 목록  f 정체·실패만  a 전체 그룹  r 새로고침  ? 도움말  q 복귀
 h 호스트 작업  w AWX·신규설치  s gossh 작업  x 단독 체크
```

`h` 를 누르면 맨 아래에 메뉴가 열립니다. `c` `t` `g` `d` `v` `u` 는 `h` 없이 바로 눌러도 됩니다.[](source:help)

```text title="h 를 눌렀을 때"
 호스트 작업 ▶ c 체크+수정  t 체크만  g 재확인  d 수동 완료  v 결과   (Esc 닫기)
```

## 이렇게 보이면 무엇을 하나요? {#symptom}

| 화면 표시 | 뜻 | 할 일 |
| --- | --- | --- |
| 대기, 배포중, 설치중, 부팅확인 | 설치를 기다리거나 진행 중 | 기다리기 {good:조치 없음} |
| READY, LDAP확인, 체크중, 2차체크 | 설치가 끝나 자동 처리 중 | 기다리기 {good:조치 없음} |
| 완료 | 처리가 끝남 | 비고에 code 가 있으면 결과에서 FAIL 확인 {good:결과 확인} |
| 정체 | 설치 시작 후 60분이 지나도 READY 가 아님 | `g` 로 재확인. 접속불가면 서버 상태를 직접 확인 {caution:g} |
| 보류 | 설치 시작 후 24시간(기본값)을 넘겨 READY 가 됨 | 서버 확인 후 `u` → `y`. 설정수정까지 자동으로 진행됨 {caution:u} |
| 비고: LDAP 복원 대기 | LDAP 설정이 백업과 달라 복원이 필요함 | `l` → `y`(선택 호스트) 또는 `a`(복원 대기 전체) {caution:l} |
| 실패 | 자동 체크에서 연속 3회 결과가 나오지 않음 | `auto_setup.log` 에서 원인 확인 후 `c` → `y` {bad:원인 확인 → c} |

판정 기준과 비고 문구는 코드에서 확인했습니다.[](source:stage)[](source:note)

## 하고 싶은 일별로 무엇을 누르나요? {#tasks}

| 하고 싶은 일 | 화면 2 키 | 같은 명령 (`auto_setup` 뒤에 입력) |
| --- | --- | --- |
| 설정은 그대로 두고 그룹 점검 | `t` → `y` | `request manual-run <jobid> <yml> check` |
| 그룹 점검 + 설정수정 | `c` → `y` | `request manual-run <jobid> <yml>` |
| 완료되지 않은 호스트 재확인 | `g` | `request recheck <jobid> <yml>` |
| 보류 해제 | `u` → `y` | `request release <jobid> <yml>` |
| 선택한 호스트의 LDAP 복원 | `l` → `y` | `request ldap-restore <jobid> <호스트>` |
| 이미 끝난 호스트를 완료로 표시 | `d` → `1` → `y` | `done <호스트>` |
| 최근 수동 실행 결과 보기 | `v` | `code NNNN` |

`jobid` 는 `auto_setup status` 에서, `yml` 은 화면의 그룹 이름에서 확인합니다. 키를 누르면 나오는 확인 문구에서 **대상**과 **설정수정 여부**를 확인한 뒤 `y` 를 누르세요.[](source:confirm)

@facts id=other-keys
| 새로고침 | `r` |
| 전체 호스트 보기 | `a` (`c` `t` `v` 는 그룹별 화면에서만 사용) |
| 신규 설치 양식 | `w` → `2` |
| 호스트를 붙여넣어 단독 점검 | `x` (`t` 점검만, `c` 수정 포함) |
| gossh 작업 | `s` |
| 내 작업만 보기 | `auto_setup -user <이름>` |
| 도움말 / 뒤로·종료 | `?` / `q` |

## 누르기 전에 확인하세요 {#before}

- [ ] `c`: 완료된 호스트까지 포함해 **그룹 전체의 설정을 수정**해도 되나요? 점검만 하려면 `t` 를 누릅니다.
- [ ] `u`: 서버 상태를 확인했나요? 해제하면 설정수정까지 자동으로 진행됩니다.
- [ ] `l`: 설정 파일을 덮어쓰고 서비스를 재시작해도 되나요? `ldap_share_dir` 도 설정되어 있어야 합니다.
- [ ] `d`: 정말 끝난 호스트인가요? 체크하지 않고 완료로 바꿉니다.

## 전체 동작은 어떻게 이어지나요? {#full-flow}

crontab 이 데몬을 켜 두고, 사용자가 01 을 실행하면 데몬이 이어서 처리합니다. “사람이 조치” 칸에 있는 것이 키를 눌러야 하는 작업입니다. 글자가 작으면 `Open interactive view` 를 눌러 크게 보세요.

@diagram workflow id=full-flow-diagram source=full-flow.workflow.json title="설치 요청부터 완료까지"

## LDAP 변환·복원은 어떻게 시험하나요? {#ldap-test}

```bash title="백업과 OS 7·8 변환 파일만 만들기 (대상 설정은 바꾸지 않음)"
cd ldaptest
./test list
```

결과는 `out/<호스트>/` 아래의 `backup`, `rhel7`, `rhel8` 에 생깁니다.[](source:ldaptest)

```bash title="list 의 서버 1대 백업을 target 과 비교하고, 필요하면 복원하기"
./test list target
```

@callout id=ldap-warning level=warning title="target 은 실제 서버를 바꿉니다"
| 복원이 필요하면 `yes` 를 입력한 뒤 설정 파일을 쓰고 서비스를 재시작합니다. |
| `out` 에는 bindpw 가 평문으로 저장됩니다. 확인이 끝나면 `rm -rf out` 으로 삭제하세요. |

## 상태나 로그는 어떻게 확인하나요? {#status}

```bash title="상태 확인과 재시작"
auto_setup status                          # 작업과 jobid
tail -f /tmp/auto_setup/auto_setup.log     # 로그
auto_setup --restart                       # 설정을 바꾼 뒤 os8_mgmt 에서 실행
```
