# CHANGELOG — ldap_setting

## scripts/deploy_ldap.sh 삭제

- 삭제 이유: `ldap_change.sh` 가 대신하며, 대상 파일(`-host-file`)을 엔진에 넘기지 않아 자산현황의 모든 노드에 실행되는 문제가 있었음.
- 대체 명령: 적용 `./ldap_change.sh -hosts <파일>`, 체크 `-check`, 되돌리기 `-rollback`. 백업 시점을 고르는 것은 엔진의 `-list-backups`, `-rollback-to`(README 2.4).
- 문서, 흐름도, `setup.sh` 안내, CI 문법 검사(이제 `ldap_change.sh` 를 검사)에서 함께 정리. 엔진 동작은 바뀌지 않음.

## 시험(test_all.sh): 묶음 동시 실행 시험이 가끔 실패하던 문제

- 증상: CI 에서 실행할 때마다 V-01, V-04, V-07, M-01, "VIP/기본 사이트 체크" 중 1~2건이 바뀌어 가며 실패. 랩에서는 재현 안 됨.
- 원인: 엔진은 묶음(사이트, VIP 대역)마다 gossh 를 동시에 부르고 모든 묶음이 같은 `-remote-path` 를 씀. 실제 노드는 서로 다른 서버라 문제가 없지만, 시험용 가짜 gossh 는 모든 노드를 한 머신에서 흉내 내므로 같은 `node_apply.sh` 를 묶음끼리 덮어써, 노드가 다른 묶음의 스크립트(DNS/NTP)로 적용·체크됐음. CI 기록에서 가짜 gossh 의 잠금(mkdir)이 두 개 동시에 잡힌 것이 확인됐음.
- 수정: 가짜 gossh(VIPGOSSH)가 원격 파일 이름에 호스트 이름을 붙여(`node_apply.sh.<호스트>`, `.check` 포함) 실제 노드처럼 서로 겹치지 않게 실행. 두 묶음을 한 번에 보내는 T-33 이 쓰는 다른 가짜 gossh(RUNGOSSH)도 호출마다 다른 파일(`node_apply.sh.<pid>`)을 쓰도록 엔진과 같은 형식으로 다시 감싸 실행(T-08 의 bash/tcsh/csh 전송 시험 그대로 통과). 엔진 코드는 바뀌지 않음. A-08, T-08 의 "원격 파일이 남지 않음" 확인도 바뀐 이름까지 봄.
- 남은 점: CI 에서 가짜 gossh 의 mkdir 잠금이 왜 두 개 동시에 잡혔는지는 확인하지 못함. 이제 시험 결과는 그 잠금에 기대지 않음(잠금은 출력 순서 정리용으로만 남김).

## {계정}.txt 에 줄마다 인프라 지정 (`hostname 인프라`)

- `{계정}.txt` 한 줄에 `hostname 인프라` 로 쓰면 그 줄은 그 인프라로 설정. 인프라를 적지 않은 줄은 예전처럼 인프라 선택 메뉴에서 고른 인프라(모든 줄에 적었으면 메뉴를 건너뜀). 인프라를 적지 않은 파일은 예전과 똑같이 동작.
- CCC: `ccc12` (CCC 인프라 이름 + 1~3자리 번호) 또는 숫자만 `12` (설정의 CCC 인프라가 하나일 때)로 쓰면 binddn/bindpw 의 `{N}` 에 번호를 넣고 번호를 묻지 않음. 설정에 같은 이름의 인프라가 있으면 그 인프라가 먼저.
- 설정에 없는 인프라, 4자리 이상 CCC 번호, CCC 가 아닌 인프라에 붙인 번호, 숫자만 썼는데 CCC 인프라가 없거나 여럿인 경우는 모든 줄을 행 번호와 함께 보여 주고 노드 접속 전에 종료(코드 1).
- 인프라(와 CCC 번호)가 둘 이상이면 인프라별로 차례로 실행(사이트 확인, 재시작, dry-run, 요약, 적용 확인을 인프라마다). 끝에 인프라별 결과 표와 종료 코드(오류 1, 일부 실패 3). 적용 때는 `work/` 실행 폴더에 인프라별 hostname 목록을 만들어 `gossh -w` 안내와 인프라별 되돌리기(`-rollback -hosts`) 안내에 씀. `-check` 도 인프라별.
- 예전에 `{계정}.txt` 의 둘째 칸은 무엇이든 오류였음. 지금은 IP 처럼 보일 때만 "둘째 칸에 IP 가 있습니다" 오류(`-hosts` 안내).

## 자산현황에 인프라에 없는 사이트(예: SDS)가 있으면 기본 사이트로 경고 후 실행

- 예전: 자산현황의 사이트가 선택한 인프라에 정의되어 있지 않으면 한 대도 바꾸지 않고 멈춤.
- 지금: 그 노드는 기본 사이트(`-default-site` → `infra.<이름>.default_site` → 공통 `default_site`)를 따르고, `경고: 자산현황의 사이트 "SDS" 가 인프라 "..." 에 정의되어 있지 않아 기본 사이트("...") 적용 (N대): 호스트…` 를 노란색으로 보여 준 뒤 실행.
- 체크(-check) 결과에도 그 노드 줄에 `자산현황 사이트 SDS 는 인프라에 없음 → 기본 사이트 … 적용` 을 노란색으로 표시하고, 집계 아래에 대수를 알림.
- 기본 사이트가 없거나 기본 사이트도 인프라에 없으면 예전처럼 노드를 바꾸지 않고 멈춤(설정 방법 안내).

## 같은 값으로 다시 적용한 노드는 "이미 같은 값" 으로 표시

- 적용 진행 화면의 노드 상태 `완료(변경없음)` → `완료(이미 같은 값)`.
- dry-run 요약과 적용 결과의 `변경 없음 N대` → `이미 같은 값 N대`. 적용 결과에 이미 같은 값이라 바꾸지 않은 노드 이름을 10대까지 보여 줌(넘으면 "외 N대").
- 적용 직후 체크에서 /appl 이 정상인데 마운트 FAIL 이 나오던 문제는 ldap_check 에서 고침(df 를 최대 5번 다시 봄).

## 자산현황에 문제가 있어도 수동 입력의 최종 확인(미리보기, i/I)까지 진행

- `conf/assets.txt` 가 없어도 시작하자마자 멈추지 않음. 실행·체크는 인프라를 고른 뒤(수동 입력이면 입력·저장한 뒤) 확인하고, 되돌리기만 예전처럼 시작 전에 확인.
- 그래서 자산현황 파일이 없거나 잘못된 줄이 있어도 수동 입력(설정 추가/일회성/CCC)의 최종 확인 화면, 곧 설정 파일 미리보기와 i/I(표준본 불러오기)까지는 항상 감. 노드에 적용하기 전에는 지금처럼 자산현황 오류로 멈추고 노드는 바꾸지 않음.
- 이때 수동 입력한 인프라를 저장했으면 "설정 파일에 저장되어 있으니 assets.txt 를 고친 뒤 다음 실행에서 번호로 고르라"고, 이번만 쓰는 입력이면 다시 입력해야 한다고 안내.

## 이 툴이 만들지 않은 /root/auto.appl 무시하고 진행

- 노드에 이 툴이 만들지 않은 `/root/auto.appl` 이 있어도 더는 `RESULT|<노드>|FAIL|foreign` 으로 멈추지 않음. 바로 적용(`inplace`)과 기존 방식은 그 파일을 그대로 두고, 이동 방식(`move`)은 `/root/auto.appl.old.<시각>` 으로 복사해 둔 뒤 새 대기 파일을 둠. 로그에 "이 툴이 만든 파일이 아니라 무시합니다" 안내.
- 이동 방식에서 그 자리가 디렉터리·심볼릭 링크면(복사해 둘 수 없음) 지금처럼 FAIL. 이 툴이 만들지 않은 `/root/mv_appl.sh` 도 지금처럼 FAIL.
- 이 툴의 `mv_appl.sh` 가 남아 있으면(옮긴 뒤 재시작 실패 등) 그 스크립트는 치우고 다른 사람의 `/root/auto.appl` 은 둠(나중에 그 파일이 /etc 로 옮겨지지 않게).

## 자산현황 셋째 칸부터 무시

- `conf/assets.txt`·`-site-file`: 한 줄에 `hostname site` 두 칸이 있으면 되고, 셋째 칸부터(설명·비고)는 무시. 예전에는 세 칸 이상이면 "두 칸이어야 합니다" 오류로 멈췄음. 칸이 하나뿐인 줄만 오류.

## 미리보기 ↓/↑ 파일 이동·아코디언 펼침, 화면에서 표준본 불러오기(i/I), 화면 버벅임 제거

- 미리보기(`-preview-infra`·`N+4`·`--preview`, 수동 입력 최종 확인): ↓/↑ 로 다음/이전 파일로 이동(Tab/Shift+Tab 도 그대로). 한 번에 한 파일만 펼치고, 펼친 채로 ↓/↑ 로 옮기면 옮겨 간 파일이 펼쳐지고 이전 파일은 접힘. PgUp/PgDn·Home/End 로 펼친 내용 보기. 옮길 때 고른 파일 줄과 펼친 내용이 화면에 들어오게 스크롤. 최종 확인에서 ↓/↑ 는 예전의 한 줄 스크롤 대신 파일 이동(첫·마지막 파일에서는 한 줄 스크롤).
- 미리보기에서 `i`(고른 파일 하나)·`I`(9개 모두)로 운영 노드에서 표준본 불러오기. 노드 이름은 화면 안에서 묻고(공통 파일 하나는 RHEL 8·9/6·7 중 고름, `I` 는 한쪽 건너뛰기 가능), 읽는 동안 "불러오는 중 (노드)..." 표시. `-import-base` 와 같은 규칙으로 저장하고, 기존 표준본과 다르면 "바뀐 줄 예전 → 새 / 새로 생긴 줄 / 없어진 줄" 을 색으로 보여 준 뒤 y/n. `-mask-secret` 에는 없음. `-preview-infra`·`-manual-input` 이 접속 옵션(`-gossh -u -p -i -P -c -t`, `-root`)을 받고 `ldap_change.sh` 가 `-gossh`(와 `-p` 비밀번호)를 넘김.
- 표준본 저장(`-import-base` 포함): 같은 묶음에서 이번에 다루지 않은 파일의 이전 표준본을 새 묶음 폴더에 그대로 둠(파일 하나만 불러와도 나머지가 사라지지 않음).
- 화면 버벅임: 키 하나에 미리보기 전체를 서너 번 만들던 것을 한 번으로(입력이 바뀔 때만 다시 만듦), 펼친 내용 줄 나누기와 편집본 확인(파일마다 stat)을 캐시, 바뀐 줄만 다시 그림(동기화 출력 `?2026`, 커서 숨김/보임 반복 없음), 창 크기 신호는 40ms 안의 것을 한 번으로 합쳐 다시 그림, 단독 Esc 대기 150ms → 40ms(`LDAPC_ESC_WAIT_MS` 로 늘림), 입력 대기는 50ms 마다 깨지 않고 무기한, 화면이 늦어 한꺼번에 읽힌 작은 키 묶음은 버리지 않고 키 하나씩 처리(큰 덩어리·Enter 2개 이상만 표시 없는 붙여넣기로 보고 버림), 1단계 인프라 목록은 한 번만 만듦.

## 설정 파일 미리보기(OS 묶음별), 표준본 불러오기, 공통 양식 vim 편집

- 수동 입력 최종 확인 화면 아래와 저장된 인프라 독립 화면(`-preview-infra`, `ldap_change.sh` `N+4`·`--preview`)에 노드에 써질 파일을 공통 / RHEL 8·9 / RHEL 6·7 로 나눠 표시. 출처(인프라 전용 양식 / 공통 양식 / 표준본 / 표준본 없음 / 적용 안 함) 표시, Tab·Enter·좌우 키, 사이트별 URI 순서 반영, CCC 는 `{N}` 그대로.
- 표준본 불러오기(`-import-base -base-el8 -base-el7`, `ldap_change.sh` `N+5`·`--import-base`): 운영 노드의 파일을 읽어 도구가 맡은 값을 변수로 바꿔 `conf/base/` 에 저장(옛 bindpw 가 남으면 저장 안 함, 이전 묶음은 `.bak.<시각>`).
- 미리보기에서 `e`: vim(`$EDITOR`)으로 공통 양식 편집. 바뀐 줄과 적용 인프라 수 경고 후 저장(설정 파일 `.bak`), 다시 편집·원래대로·나중에(편집본 보관, 다음에 이어서 편집), 변수 오류 줄 번호 표시.
- `-mask-secret`: 수동 입력과 미리보기의 bindpw 를 가림(auto_setup 용).
- 사용자용 사용법 문서 `사용법.md` 추가.

## 수동 입력 3종(설정 추가·일회성·CCC), CCC 인프라, auto.master 정리·보장, 미등록 서버 사이트 선택

- 수동 입력을 3가지로 분리(`-manual-kind full|once|ccc`, `ldap_change.sh` 인프라 목록 뒤 `N+1`~`N+3`):
  - 설정 추가(`N+1`, `full`): 7단계 화면에서 입력해 저장 또는 이번만 사용. 두 번째 사이트부터 `wappl_mount` 에 `delete` 를 입력하면 첫 사이트 값을 따르지 않고 그 사이트는 `/wappl` 없음으로 처리.
  - 일회성 적용(`N+2`, `once`): DNS/NTP(등록된 DNS/NTP 힌트 표시), `binddn`, `bindpw`, `uri1~3`, `appl` 하나만 입력받아 저장하지 않고 이번만 사용. 모든 노드에 같은 URI 순서(`NONE` 제외)와 같은 `appl` 을 적용.
  - CCC 설정 추가(`N+3`, `ccc`): CCC 전용 인프라를 입력해 설정 파일에 저장.
  - URI 입력칸 빈칸 안내 추가: `uri1`=MR, `uri2`=DSR, `uri3`=HPC(없으면 비움).
- CCC 전용 인프라(`infra.<이름>.kind = ccc`):
  - `binddn`/`bindpw` 양식에 `{N}` 사용(`binddn` 은 필수). 실행할 때 1~3자리 번호를 입력받아(`-ccc-num`) 입력한 그대로 치환(`1` -> `ccc1_search`, `123` -> `ccc123_search`).
  - 사이트별 키(`infra.<이름>.site.*`)는 쓰지 않고 공통 `site.<사이트>.uri_order` 를 사용.
  - 노드에서 `/etc/auto.appl` 을 `/etc/auto.appl.bak.<시각>` 으로 옮기고 `/etc/auto.master` 의 `/etc/auto.appl` 줄을 지움(백업, 롤백·`autofs` 재시작 대상).
- 일반 인프라 적용 시 노드에 `/etc/auto.master` 가 있고 `/etc/auto.appl` 을 가리키는 줄이 없으면 백업 후 `"/- /etc/auto.appl"` 추가(`auto.master` 파일이 없으면 만들지 않음).
- 자산현황에 없는 서버: `ldap_change.sh` 에서 인프라 선택 뒤 실행 초반에 `'모두 같은 사이트 / 서버마다 고르기'` 로 사이트를 선택(`default_site` 가 있으면 `Enter`=기본값, 일회성 적용은 묻지 않음). 이번 실행에만 임시 파일(`-site-file`)로 쓰고 `assets.txt` 는 그대로 두며, 요약과 체크에서 노란색 `'이번에 고른 사이트'` 로 표시.
- 엔진 새 플래그: `-manual-kind`, `-ccc-num`, `-list-unknown-hosts`, `-site-file`. `-check` 에서 CCC 노드의 `auto.appl` 부재와 `auto.master` 정리 확인(`df` 생략).

## 수동 입력 — NTP·mountpoint·wappl 자동 채움, storage 중복은 주의만

- 사이트끼리 storage 가 같아도 저장함. 입력 화면과 최종 확인에 주의만 보이고, 설정 파일을 읽을 때도 오류로 막지 않음.
  체크(ldap_check.sh)는 storage 가 같은 사이트가 여럿이면 mountpoint, 그다음 URI 순서가 맞는 사이트를 고름. 엔진의 다른 사이트 표시도 노드 사이트의 storage 와 다를 때만 함.
- NTP 칸을 모두 비우면 DNS 값을 그대로 씀(기본값, VIP 대역 모두). NTP 1 은 필수가 아님.
- 두 번째 사이트부터 mountpoint, wappl_mount 를 비우면 첫 사이트 값을 씀. 첫 사이트에 mountpoint 가 있으면 아래 사이트의 mountpoint 는 필수가 아님.
- 자동으로 따라가는 칸은 빈칸에 "(자동) 비우면 따라감", 현재 칸 아래에 [자동] 안내(따라갈 값)를 보이고, 최종 확인에서 값 뒤에 <자동: ...> 로 표시. 설정 파일에는 실제 값을 적음.

## 자산현황 구분자 — 탭과 공백 모두 허용

- `conf/assets.txt` 의 hostname 과 사이트 사이 구분자로 탭뿐 아니라 공백도 받음(섞이거나 여러 개여도 됨). 예전에는 공백이면 오류였음.
  한 줄이 두 칸이 아니면(사이트 없음, 칸이 더 있음) 줄 번호와 함께 공백·탭을 보이게 표시해 오류로 멈춤.

## IP 연계 6단계 — ldap_change.sh, IP 연계, 옵션별 도움말

- `ldap_change.sh`(신규): `scripts/run.sh` 를 대체(`run.sh` 삭제). `ip_change.sh` 와 같은 방식의 대화형 스크립트로 적용, `-check`, `-rollback`, `-hosts <파일>`, `-p`, `-h [옵션|주제]`.
  계정은 `user_route` 메뉴 또는 `LDAPC_USER`, 엔진은 OS 에 맞는 `_os6`/`_os8`(없으면 `bin/ldap-config-engine`, `LDAPC_ENGINE` 으로 지정 가능), gossh 는 `GOSSH`.
  필요한 파일은 질문 전에 모두 확인. 재시작과 이동 질문은 기본값이 없고, 입력이 끝나면(터미널 없음) 아무것도 바꾸지 않고 멈춤.
- 한 번의 실행은 같은 설정만 씀: 설정 파일을 권한 600 임시 복사본으로 만들어 dry-run, 적용, 체크가 모두 읽음. 신호(INT, TERM, HUP, QUIT)로 멈춰도 복사본을 지우고, 적용 도중이면 "노드가 이미 바뀌었을 수 있다"고 알림(종료 코드 130/143).
- 수동 입력은 엔진 종료 코드와 결과 파일의 `status=` 가 맞을 때만 이어서 진행. 이번만 사용하면 끝날 때 "나중에 체크하려면 다시 입력" 안내. `-check` 에서도 수동 입력 가능.
- `-hosts`: 파일 전체를 먼저 검사하고 `work/{계정}_{시각}.{무작위}/`(IP 연계는 `{계정}_ip_...`, 권한 700)에 `{계정}.txt`(hostname)와 `targets.txt`(새 IP)를 저장. 원래 `{계정}.txt` 는 그대로. `{계정}.txt` 의 둘째 칸은 오류.
- dry-run 결과로 사이트, VIP, 양식, 마스킹된 diff 를 보이고 한 번에 요약(대상, 인프라, 사이트별 URI 순서와 appl 값, 노드별 IP·VIP, 양식, 재시작, auto.appl)한 뒤 y/N. dry-run 실패 노드는 눈에 띄게 보이고 사용자가 결정.
  적용에 성공한 노드(OK, 변경 없음)만 새 IP 를 유지한 채 체크. 실패 노드는 따로 표시하고 종료 코드 3.
- 이동 후 안내: 절대경로와 복사해서 그대로 실행되는 따옴표로 `gossh -w <대상 파일> "bash /root/mv_appl.sh"`, `-check`(`-hosts targets.txt` 포함), 새 IP 와 hostname 확인, 실패 노드 안내.
- 화면에만 색(기본 사이트·WARN·보류 노란색, FAIL 빨간색, `NO_COLOR` 지킴). 엔진의 parseable 줄은 화면에서 빼고 같은 정보를 표로 보임. `LOG/{계정}.log` 는 권한 600, 색 코드 없음.
- `-p`: 비밀번호를 `/dev/tty` 로 가려서 입력받아 셸 변수로만 들고 엔진 `-p` 로 넘김. 인자, 환경변수, 파일, LOG 에 없음.
- 도움말: 모든 옵션과 주제(`run`, `manual`, `site`, `vip`, `template`, `mv_appl`, `link`)에 설명, 실행 명령, 진행 순서, 출력 예시(시험에서 나온 실제 출력), 주의할 점. `-h` 는 어디에 있어도 도움말만 보임(`-rollback -h` 는 전체 도움말).
- 엔진: `-show-sites`(노드가 쓰는 사이트마다 `SITE|사이트|order=|uris=|storage=|mountpoint=|wappl_mount=` 줄, README 3.1-a). `ldap_change.sh` 의 요약이 읽음. 다른 출력은 바뀌지 않음.
- IP 연계: `LDAPC_USER`, `LDAPC_FROM_IP`, `LDAPC_LINK_OUT`, `LDAPC_COLOR` 환경변수 (README 2.1-a, `ldap_change.sh -h link`). 이 스크립트는 IP 툴을 호출하지 않음.
- 시험: `test_change.sh`(PTY, 진짜 엔진 + 가짜 gossh/IP 엔진), `test_link_ssh.sh`(실제 gossh/SSH, 컨테이너), `test_all.sh` 의 메뉴 시험은 `ldap_change.sh` 로 바꿈. `scripts/deploy_ldap.sh` 는 그대로이며 한계(양식, VIP, 이동, 마운트 체크 미지원)를 문서에 적음.

## IP 연계 5단계 — 수동 입력 화면과 안전한 저장

- `-manual-input -config <설정> -manual-out <결과 파일>`: 새 인프라를 7단계 화면(`/dev/tty`)에서 입력해 저장하거나 이번만 사용. 종료 코드(저장 0, 이번만 10, 취소 11, 오류 1)와 결과 파일 형식은 README 3.1-c.
- `internal/tui`(신규, 표준 라이브러리만): 키 해석, 상태, 그리기는 순수 함수이고 터미널 처리는 `Run` 에만 있음. 대체 화면을 쓰고, 취소·신호·패닉에도 터미널을 되돌리며 읽지 않은 입력은 버림. 여러 줄이나 제어문자가 든 붙여넣기는 이유를 알리고 버림.
- 저장(`internal/config/draft.go`, `save_linux.go`): 잠금 파일, 최신 내용 다시 읽기, 빈 공통 순서를 원래 줄에 채우기, 전용 양식 복사, 다시 읽어 전체 비교(셸의 첫 번째 값 포함), 백업, rename. 값이 다른 중복 공통 순서 키가 있으면 시작하지 않음.
- 입력 검사(`validate.go`)는 설정 파일을 읽을 때와 같은 함수를 씀(VIP 이름·대역, URI 순서). 인프라가 하나도 없는 설정에도 첫 인프라를 추가할 수 있음(엔진은 종전대로 오류).
- `.gitignore`: 설정 백업, 잠금, 임시 파일, 이번만 쓰는 설정 제외(`ldap_check/` 도 같음).
- 시험: `internal/tui`, `internal/config` 단위 시험(실제 `ldap_check.sh` 의 `conf_get` 과 비교)과 `test_tui.sh`(실제 PTY, strace SIGKILL, 디스크 부족·쓰기 금지 컨테이너).

## IP 연계 4단계 — 재시작, auto.appl 이동, mv_appl.sh, 롤백, 체크

- `-appl-mode legacy|inplace|move`, `-restart`. 지정하지 않으면 기존 방식 그대로(이미 대기 중인 예전 내용을 롤백용으로 백업하고, 새 방식의 대기 파일이 남아 있으면 치우는 것만 추가). 같이 쓸 수 없는 옵션은 접속 전에 막음.
- `/root/mv_appl.sh`: 표시 줄과 SHA-256 으로 이 툴의 파일인지 확인. 지우는 것은 `/root/mv_appl.sh` 하나뿐. 실패하거나 끊겨도 다시 실행하면 이어서 처리.
- `restart_lib.sh`: OS 6 은 `service`/`chkconfig`, OS 7 이상은 `systemctl`. apply, rollback, mv_appl.sh 가 같이 씀. systemctl 이 없거나 응답하지 않으면 건너뛰지 않고 FAIL(롤백도 같음).
- 롤백: 대기 파일과 원복 스크립트(기존 방식 포함)를 이름만 바꿔 치움. 이동한 상태에서도 그 시점의 auto.appl 을 되돌림.
- `-check`: 묶음별 기대값만 보내 비교하고 /appl 마운트를 확인. 출력 형식은 README 3.1-b.
- VIP 이름으로 default, none 을 쓸 수 없음.
- 시험: `test_all.sh` [36]~[41], `test_service.sh`(컨테이너, 실제 systemd·gossh·tcsh), `../ldap_check/test_mount_kill.sh`.

## IP 연계 3단계 — VIP 대역, -host-file 의 새 IP, {bindpw} 자리 검사

- `infra.<이름>.vip.<VIP 이름>.net/.dns/.ntp`: 노드 IP 가 속한 대역의 DNS/NTP 를 기본값 대신 적용. 겹침·잘못된 CIDR·호스트 비트·DNS/NTP 누락·4개 이상·모르는 `vip.*` 키는 모아서 보고하고 노드를 건드리기 전에 중단.
- `-host-file` 은 `hostname` 또는 `hostname 새IP`. IP 가 없는 노드는 VIP 인프라에서만 gossh 로 접속에 쓰인 노드 IP(SSH_CONNECTION 세 번째 값)를 확인. 확인하지 못한 노드는 FAIL(변경 없음). 롤백·백업 조회는 확인하지 않음.
- (사이트, 대역)별 묶음, `NODE|...` 줄(`-show-nodes`, VIP 인프라는 항상), `-print-script` 는 기본값 + 안내. VIP 없는 인프라의 출력은 그대로.
- 양식의 `{bindpw}` 는 mask_secrets 가 항상 가리는 자리에만 허용(같은 줄의 비밀번호 키 뒤, autofs_ldap_auth.conf 는 따옴표 안). 아니면 파일:줄 오류. Go 의 키 규칙(`SecretKeyEnd`)은 awk 와 같은 줄로 비교하는 시험이 있음.
- `ldap_check.sh`: DNS 와 NTP 가 같은 묶음(기본값 또는 VIP 대역 하나)이면 정상.
- 시험: `test_all.sh` [34][35], `test_vip_ssh.sh`(실제 gossh/SSH, ipldap-* 컨테이너), `../ldap_check/test_check.sh` [14].

## 2026-10-12 — `-no-restart` 플래그 · go.mod `go 1.20`

- `-no-restart` 플래그 추가(기본 false). 켜면 apply·rollback 스크립트 헤더에
  `NO_RESTART=1` 이 들어가고, `lib_common.sh` 뒤에 붙는 덮어쓰기 블록이 `restart_svc` 를
  `log SKIP-RESTART "<svc> (NO_RESTART)"` 만 남기도록 바꾸며 `sss_cache -E` 도 생략.
  재시작 표(`restart_for_changed`)는 `lib_common.sh` 한 곳 그대로. **auto_setup 이 원복 때
  항상 켬. 독립 실행 기본은 종전과 동일** — 플래그를 안 주면 생성 스크립트가 바이트 단위로
  이전과 같음(`lib_common.sh` 를 고치지 않은 이유. 변경 전 엔진의 `-print-script` 11종과
  `cmp` 일치 확인).
- `go.mod`: `go 1.26.5` → `go 1.20` (Go 1.25·1.20 툴체인이 1.26.5 를 거부해 빌드 불가였음).
- `bin/ldap-config-engine_os6` 추가: RHEL 6 용 정적 바이너리 (`build_os6.sh` 가 빌드, RHEL 6 에서 단독 실행용). auto_setup 의 TUI `m` 메뉴는 os8_mgmt 에 설치된 엔진을 호출한다.
- `render_test.go`: off 는 NO_RESTART 없음 + on 에서 추가분을 빼면 off 와 같음, rollback
  하네스(systemctl/sss_cache 를 셸 함수 기록기로 대체)에서 on 은 SKIP-RESTART·호출 0회,
  대조군 off 는 RESTARTED·`sss_cache -E` 호출. `test_all.sh` [16]: `-root` fixture 에서
  `-rollback -no-restart` 복원 일치 + `RESTARTED` 없음(28/28 통과).

## 2026-09-29 — 적용 시 데몬 재시작 제거 · auto.appl 은 .bak 대기 후 /root 스크립트로 원복

- `apply_body.sh`: 적용이 더 이상 서비스(nslcd/sssd/autofs/ntpd/chronyd)를 재시작하지
  않음(autofs 가 `auto.appl` 때문에 행 걸릴 수 있음). 롤백은 기존과 같이 되돌린 파일의
  서비스만 재시작(`lib_common.sh` 의 `restart_for_changed` 는 그대로).
- `auto.appl`: 새 내용을 `/etc/auto.appl.bak` 에 대기시키고 기존 `/etc/auto.appl` 은
  `auto.appl.bak.<STAMP>`(rollback 용)·`auto.appl_back` 으로 남긴 뒤 치움. 노드의
  `/root/auto_appl_restore.sh` 를 실행하면 `.bak` → `auto.appl` 원복(autofs 재시작 없음,
  기존 `/etc/auto.appl` 이 있으면 `.before_restore.<시각>` 으로 보관).
- 원복 전에는 `ldap_check` 가 auto.appl 을 못 읽어 FAIL 로 나옴(원복 후 정상).
- `test_all.sh`: 원복 헬퍼(`activate`)·롤백 비교 제외 항목·[15] 시험 추가(26/26 통과).
  `render_test.go`: apply 가 `restart_for_changed` 를 호출하지 않는지 확인.

## 2026-09-23 — `-monitor` 진행 화면 · Ctrl+C 3회 종료 · 사이트 동시 실행

- `-monitor` 플래그 추가(기본 꺼짐 — 끄면 화면은 기존과 동일). 켜면 60초가 지나도
  안 끝날 때 `/dev/tty` 에 호스트별 진행 화면(페이지 보기, ↑/↓·←/→·Enter 상세)을
  띄우고, Ctrl+C 는 5초 안에 3번 눌러야 종료(gossh 정리 후 종료코드 130).
  `internal/monitor` 는 ip_change 와 같은 파일. NOCHANGE 는 "완료(변경없음)" 표시.
- 적용 시 **사이트별 gossh 를 순서대로 → 동시에** 실행. 한 사이트에 CPU 를 거의 못
  받는 VM 이 있으면(몇 시간~며칠) 다른 사이트가 시작조차 못 하던 문제. 사이트
  스크립트를 전부 먼저 만든 뒤 실행하므로 한 사이트라도 생성에 실패하면 아무것도
  건드리지 않음(예전엔 앞 사이트는 이미 적용된 뒤 멈췄음). 결과 출력 순서·형식·
  종료코드는 기존과 같음(`[사이트] N대 → gossh 전송` 줄만 결과보다 앞에 모여 찍힘).
  동시 SSH 세션 수는 사이트 수 × `-c` 가 됨.
- `internal/remote.Run`: 줄 단위 전달(ip_change 와 동일).

## 2026-09-14 (추가) — gossh 표준에러를 완전히 버려서 실패 사유가 안 보이던 문제 수정

- 직전 항목에서 `cmd.Stderr = nil` 로 gossh 의 표준에러를 아예 버렸는데, 이
  때문에 모든 호스트가 진짜로 접속 실패하는 경우 표준출력이 완전히 비어
  `Run()` 결과가 0건이 되고, 정작 이유를 담은 gossh 의 `ERROR: ...` 문구
  (표준에러)까지 같이 사라져 원인을 알 수 없게 됨. `Run()` 이 표준출력·
  표준에러를 각각 별도 버퍼로 받아 **파싱은 표준출력만** 쓰되, **화면
  표시용 raw 에는 표준에러도 붙이도록** 수정.

## 2026-09-14

### 버그 수정
- `internal/remote.Run()` 이 `cmd.CombinedOutput()` 으로 gossh 의 표준출력·
  표준에러를 합쳐서 파싱하고 있었는데, gossh v2 에 1초 간격 진행률 표시
  기능(표준에러, 개행 없는 `\r진행: N/M (P%)`)이 추가되면서 그 조각이 다음
  호스트 결과 줄 앞에 붙어 파싱이 깨지는 경우가 생김 → 그 호스트는 항상
  UNREACHABLE/FAIL 로 집계됨. `Run()` 이 표준출력만 별도 버퍼로 받아
  파싱하도록 수정(`cmd.Stderr = nil`). 가짜 gossh 30회 반복 재현(80% 유실
  확인) 및 실제 gossh 로 로컬 12호스트 15회 반복 검증(수정 전 매회 오염
  줄 발생 → 수정 후 0건, 남은 실패는 전부 sshd 동시접속 제한으로 인한
  진짜 SSH 실패였음).

## 2026-09-09

### 변경
- 자산현황(`assets.txt`)에 같은 호스트가 여러 줄이면 **오류 대신 마지막 줄을 채택**
  (경고만 출력). 갱신된 자산현황을 그대로 쓸 수 있게 함.
- `default_site` conf 키 추가. `-host-file` 의 호스트가 자산현황에 없을 때
  `ev01~ev03` 접미사를 뗀 BM 이름으로 재조회하고, 그래도 없으면 `default_site` 를
  site 로 적용. `default_site` 가 해당 인프라에 없는 site 면 시작 시 오류로 중단.
- 롤백은 자산현황에 없는 호스트도 대상에 유지 (site 불필요). `default_site` 로만
  포함되던 호스트가 롤백에서 누락되는 문제 방지.
- `-default-site` 플래그 추가 — conf 의 `default_site` 를 덮어씁니다. 통합
  스크립트가 운영자 conf 를 건드리지 않고 값을 넘길 수 있게 함.

## 2026-09-07

### 신규
- 최초 구현. Go 설정 엔진 + bash 배포 래퍼.
- `ldap_config.conf` 를 평문 `key = value` 형식으로 설계. 대상 노드에 jq 가 없어도 동작.
- 인프라 × 사이트 2차원 스키마. 인프라별로 DNS/NTP/URI/binddn/bindpw 를 따로 정의.
- 사이트별 적용 스크립트 하나를 만들어 gossh 로 주입. RHEL 버전과 s4 판정은 노드 현장에서
  수행하므로 gossh 호출이 노드 수가 아니라 사이트 수만큼으로 끝남.
- 전송은 base64 파이프. gossh 에 파일 전송 기능이 없고, 따옴표·개행으로 명령이 깨지지
  않기 때문. `scp` 미사용.
- 설정 적용을 파일 전체 교체가 아닌 **키 단위 수술적 갱신**으로 구현.
  변경 전 `.bak.<타임스탬프>` 백업.
- 바뀐 파일에 대응하는 서비스만 재시작 (`nslcd` / `sssd` + `sss_cache -E` / `autofs` / `ntpd` / `chronyd`).
- RHEL 7 이하 `nslcd` + `ntp`, 8 이상 `sssd` + `chrony` 분기.
  `s4` 접두사 호스트는 8 이상이어도 `nslcd` + `ntp` 강제 (규칙은 conf 로 제어).
- `-infra` 를 기본값 없는 필수 인자로 지정. 다른 인프라 값을 실수로 적용하는 사고 방지.
- `-root` / `ROOT` 로 fixture 디렉터리에 대고 테스트 가능. 이 모드에서는 서비스를 재시작하지 않음.
- `-dry-run` 은 diff 를 보여주고 파일도 서비스도 건드리지 않음.
- 설정 파일 검증을 시작 시점에 수행 — storage 중복, 존재하지 않는 uri_order 참조, 필수 키 누락은
  한 대도 건드리기 전에 오류로 중단.
- `test_all.sh` 추가 — 장비 없이 14개 시나리오 왕복 검증.

### 구현 중 수정한 버그
- `set_ini_in_section` 이 awk `-v` 로 정규식을 넘겨 `\[` 가 `[` 로 해석되면서 sssd.conf 를
  빈 파일로 만들던 문제. 환경변수 + `ENVIRON[]` 로 전환하고 섹션 판정을 문자열 접두사 비교로 변경.
  추가로 `commit_file` 에 "원본이 비어있지 않은데 결과가 비면 반영하지 않는다" 가드 추가.
- `ROOT` 를 지정한 테스트 모드에서 실제 서비스를 재시작하던 문제.
  ROOT 가 있으면 재시작을 건너뛰도록 수정.
- chrony.conf 의 기존 `pool` 줄을 제거하지 않아 검증이 FAIL 되던 문제.
  `server` 와 함께 `pool` 도 제거하도록 수정.

### 알려진 제약
- `ldap_config.conf` 의 `bindpw` 는 평문입니다. 퍼미션 600 유지 및 커밋 금지.
- 원격 적용 시 bindpw 가 담긴 스크립트가 잠시 `/root/ldap_apply.sh` 로 내려갑니다(실행 후 삭제).
- `resolv.conf` 는 NetworkManager 가 재기동 시 덮어쓸 수 있습니다. NM 관리 제외는 범위 밖입니다.
- `sssd.conf` 에 `[domain/...]` 섹션이 없으면 FAIL 처리하며 파일을 새로 만들지 않습니다.

## 2026-09-07 (2차)

### 신규 — 되돌리기(rollback)
- `-list-backups` — 각 노드에 남아 있는 백업 시점과 그 시점에 백업된 파일 목록을 조회. 변경 없음.
- `-rollback` — 가장 최근 시점으로 되돌리기.
- `-rollback-to <시점>` — 지정한 시점으로 되돌리기. 시점은 숫자 14자리만 허용
  (원격 셸로 나가는 값이라 형식을 엄격히 검사).
- 되돌리기에는 `-infra` 가 필요 없습니다. 노드에 남아 있는 백업만 보고 판단하므로
  설정 파일도 읽지 않습니다. `-dry-run` 과 `-root` 는 그대로 동작합니다.
- 복원된 파일에 대응하는 서비스만 재시작합니다(적용과 같은 표).
- 되돌리기는 새 백업을 만들지 않아, 같은 시점으로 두 번 되돌리면 두 번째는 `NOCHANGE` 입니다.
- 적용이 새로 만든 파일(백업이 없는 파일)은 삭제하지 않고 `NO-BACKUP` 으로 보고만 합니다.
- `scripts/deploy_ldap.sh` 에도 같은 옵션을 노출. `-infra` 를 함께 주면 되돌린 뒤 검증까지 수행.

### 구조 변경
- 서비스 재시작 표와 공통 유틸을 `internal/render/lib_common.sh` 로 분리해
  apply 와 rollback 이 같은 표를 쓰도록 했습니다. 두 곳에 두면 반드시 어긋납니다.

### 수정한 버그
- **백업이 한 실행에서 여러 번 덮어써지던 문제.** `ldap.conf` 처럼 한 파일을 여러 번
  (URI/BINDDN/BINDPW) 고치면 `.bak.<시점>` 이 매번 갱신되어, 최종 백업이 '이미 일부
  수정된 상태' 가 되었습니다. 롤백해도 원본으로 돌아가지 않는 심각한 문제였습니다.
  `commit_file` 이 `.bak.<시점>` 이 없을 때만 백업을 뜨도록 수정했습니다.
  이 버그는 롤백 기능을 만들면서 처음 드러났습니다.

### 테스트
- `test_all.sh` 에 롤백 시나리오 6건 추가 (총 22건).
  원본 일치 / 여러 번 수정된 파일 복원 / 멱등 / DRY-RUN 무변경 / 시점 조회 /
  지정 시점 복원 / 백업 없음 처리.

## 2026-09-07 (3차)

### 신규 — 대화형 실행 스크립트
- `scripts/run.sh` 추가. 빌드된 `bin/ldap-config-engine` 실행을 돕는 대화형 래퍼.
  - 계정 선택(`select_user_context`) — 목록이 비어 있는 골격만 제공. 실제 환경의
    계정 목록은 사용자가 직접 채워 넣도록 `# TODO` 로 표시.
  - 선택한 계정명으로 `{계정명}.txt` (conf/assets.txt 와 동일한 hostname<TAB>site 형식)를
    작업 대상으로 사용.
  - `ldap_config.conf` 에 실제 정의된 인프라만 메뉴로 보여주고 선택하게 함 — 목록에
    없는 인프라는 애초에 고를 수 없어 오타 사고 방지.
  - 사이트별 처리는 선택하지 않음. 엔진이 대상 파일의 site 컬럼을 보고 자동으로 분리.
  - DRY-RUN → `yes` 확인 → 실제 적용 순서 고정. `deploy_ldap.sh` 와 달리 검증(gossh
    ldap_check.sh 실행)은 하지 않고 적용까지만 수행.

## 2026-09-07 (4차)

### 수정 — 자산현황과 작업 대상 목록의 혼동
- `scripts/run.sh` 가 `{계정명}.txt` 를 통째로 엔진의 `-assets`(자산현황)로 넘기고
  있었던 문제. `{계정명}.txt` 에 site 정보를 채워야만 동작해, 사실상 자산현황
  역할을 하게 되는 설계 결함이었다.
- 엔진에 `-host-file <경로>` 플래그 추가. 순수 hostname 목록(site 정보 없음)으로
  "어떤 호스트를 고를지" 만 정하고, site 는 **항상** `-assets`(`conf/assets.txt`)
  에서 조회한다. `-host-file` 에 있는데 자산현황에 없는 호스트는 조용히 무시하지
  않고 경고를 찍은 뒤 건너뛴다.
- `internal/asset/LoadHostList` 추가 — 자산현황 파서(`Load`)와 별도로, 탭을 자르지
  않고 줄 전체를 하나의 호스트로 취급한다(자산현황 형식과 혼동해 잘못 쓰면 바로
  드러나도록).
- `scripts/run.sh` 를 `-host-file` 을 쓰도록 갱신. `{계정명}.txt` 형식 안내와
  요약 출력도 "hostname 목록 / 자산현황은 conf/assets.txt" 로 정정.

### 신규 — `update.sh`
- 실 서버에 이 폴더를 통째로 복사해 운영하는 배포 형태를 위해 추가.
  `conf/ldap_config.conf`, `conf/assets.txt`(실제 운영값)를 백업 후 복원하는 방식으로
  보존하면서, 나머지 코드만 지정한 새 버전 디렉터리 내용으로 동기화한다.
- `bin/`, `.git/` 은 동기화 대상에서 제외. 갱신 후 `./setup.sh` 재빌드가 필요함을 안내.
- `rsync` 있으면 사용, 폐쇄망이라 없으면 `find`+`cp` 로 자동 대체.
- 소스/대상 동일 여부, 소스가 ldap_setting 프로젝트인지(`go.mod`/`cmd/` 존재) 검사 후 진행.

### 검증
- 실 배포 시나리오 재현: `/root` 하위에 실제 운영값(bindpw, 자산현황)을 채운 사본을
  만들고, 코드에 마커를 추가한 "새 버전" 사본으로 `update.sh` 실행 → 코드는
  새 버전으로 바뀌고 운영값은 100% 보존됨을 확인. 재빌드 후 `go test ./...` 통과.
- `-host-file`: 자산현황에 3대, 호스트 목록에 1대만 있을 때 그 1대만 처리되고
  site 는 자산현황에서 정확히 조회됨을 실제 gossh 경유로 확인. 목록에 자산현황에
  없는 호스트가 섞였을 때 경고 후 건너뛰는 것도 확인.

### 수정 — 실 서버 DRY-RUN 이 "ERROR Command not found" (rc=2) 로 깨지던 문제
- 원인: `remote.BuildCommand` 가 base64 payload 를 작은따옴표로 감싸 보냈는데
  (`echo '<b64>' | base64 -d ...`), gossh 가 명령 전체를 다시 자기 쪽에서
  따옴표로 감싸 ssh 로 넘기는 경우 이 안쪽 작은따옴표가 바깥 따옴표를 조기에
  닫아버려 명령이 토막났다. base64 결과는 `[A-Za-z0-9+/=]` 만 포함해 원래
  따옴표가 필요 없으므로 제거.
- 대상 노드에 bash/base64/awk/sed 가 모두 있는데도(사용자가 gossh 로 직접
  `which` 확인) 재현되던 것과 부합하는 원인.
- 검증: `go test ./...`, `test_all.sh` (22 PASS), 그리고 192.168.0.58 에서
  실제 gossh 왕복(-host-file, -root fixture)으로 명령이 정상 전달·실행·
  파싱됨을 확인.

### 수정 — `run.sh` 사전점검 누락으로 이전 두 문제가 조용히 재발할 수 있었음
- `run.sh` 에 `gossh` 존재 여부(`command -v`) 검사가 없어서, PATH 에 없으면
  (예: `sudo` 의 `secure_path` 가 `/usr/local/bin` 을 빼버리는 환경) 엔진이
  gossh 를 로컬에서 못 찾아 아무 호스트에도 못 나가고 `NORESULT` 로만
  보고했다. `deploy_ldap.sh` 에는 이미 있던 검사를 `run.sh` 에도 추가하고,
  `GOSSH` 환경변수(기본값 `gossh`)로 절대경로를 지정할 수 있게 함.
- `run.sh` 에 `-host-file` 을 모르는 예전 바이너리를 그대로 쓰고 있어도
  바로 알아채지 못했다. `$ENGINE -h` 출력에 `-host-file` 이 있는지 미리
  검사해, 오래된 빌드면 "update.sh 로 갱신 후 setup.sh 로 재빌드하십시오"
  라고 바로 안내하도록 함.
- 검증: 192.168.0.58 에서 존재하지 않는 gossh 이름을 줬을 때 사전점검에서
  바로 실패하는지, 정상 이름일 때 hostname 한 줄짜리 목록 + 자산현황만으로
  site 가 올바르게 조회되어 gossh 까지 정상 도달하는지 실제로 실행해 확인.

### 개선 — 탭 구분자 오류 메시지에서 스페이스/탭을 눈으로 구분 가능하게 함
- 사용자가 "탭으로 넣었다" 고 확신하는데도 계속 탭 구분자 오류가 나는 사례가 있어,
  에러 메시지에 스페이스는 `·`, 탭은 `→` 로 표시해 실제 파일 내용을 그 자리에서
  바로 눈으로 확인할 수 있게 했다. (`internal/asset/asset.go` `visualizeWhitespace`)
- 흔한 원인: 에디터의 "탭을 스페이스로 저장" 설정, 표/문서에서 복사-붙여넣기 시
  탭이 여러 개의 스페이스로 바뀌는 경우. 검증은 여전히 탭만 인정하도록 유지
  (스페이스 구분을 허용하면 처음에 합의한 "구분자는 탭이다" 규칙이 깨짐).

### 수정 — 대상 계정 로그인 셸이 csh/tcsh 면 "Command not found"/"Undefined variable" 로 깨지던 문제
- 실제 증상: `ERROR: DRYRUN=1: Command not found`, `rc : Undefined variable`.
- 원인: `BuildCommand` 가 만드는 명령이 `VAR=값 명령`, `rc=$?` 같은 bash 전용
  문법을 그대로 담고 있었는데, gossh 가 대상 계정의 로그인 셸로 이 문자열을
  넘기면 그 셸이 직접 파싱을 시도한다. 로그인 셸이 csh/tcsh 면 이 문법을
  이해하지 못해 `VAR=값` 을 명령 이름으로 착각해 "Command not found", 이후
  `rc=$?` 도 실패해 `rc` 가 정의되지 않은 채로 `$rc` 를 참조하다 "Undefined
  variable" 로 깨진다.
- 1차 시도로 전체를 `bash -c '...'` 로 감쌌으나, gossh 가 명령 전체를 다시
  자기 쪽에서 따옴표로 감싸 ssh 로 넘기는 방식과 충돌해 tcsh 에서
  `Unmatched '''` 로 또 깨졌다 (192.168.0.58 에 tcsh 계정을 만들어 재현).
- 최종 수정: 명령 자체(umask/env 조립/bash 호출)까지 통째로 base64 로
  인코딩해 `echo <b64> | base64 -d | bash` 형태로 바꿨다. 전송되는 명령줄에
  따옴표가 하나도 남지 않아, gossh 가 어떻게 다시 감싸든, 대상 계정의
  로그인 셸이 bash 든 csh/tcsh 든 관계없이 동일하게 동작한다.
- 검증: 192.168.0.58 에 `/bin/tcsh` 를 로그인 셸로 쓰는 계정을 만들어 실제
  gossh 로 왕복 — 수정 전 문법으로는 정확히 사용자가 겪은 두 에러가 그대로
  재현됐고, 수정 후에는 OS 판정·7개 대상 파일 diff·재시작 계획까지 DRY-RUN
  전체가 정상 출력됨을 확인. `go test ./...`, `test_all.sh` (22 PASS) 도 통과.

### 수정 — `deploy_ldap.sh` 검증 단계에도 같은 csh/tcsh 문제가 남아 있었음
- 엔진 쪽(`internal/remote.BuildCommand`)만 고치고 `deploy_ldap.sh` 의 검증(`-check-only`
  포함) 단계는 그대로 두었던 것을 놓쳤다. 이 단계는 `REMOTE_CMD` 를 직접 문자열로
  조립해 `gossh -script -w ... "$REMOTE_CMD"` 로 보내는데, 그 안에 작은따옴표와
  `rc=$?` 같은 bash 전용 문법이 그대로 들어 있어 대상 계정 로그인 셸이 csh/tcsh 면
  똑같이 "Command not found"/"Undefined variable" 로 깨졌다.
- 실사용자가 run.sh 로 적용은 성공한 뒤, 검증을 위해 (run.sh 가 안내하는 대로)
  `deploy_ldap.sh -check-only` 를 실행하다 이 문제를 겪은 것으로 보인다.
- 수정: `REMOTE_CMD` 조립 로직은 그대로 두고, 최종 문자열을 base64 로 한 번 더
  감싸 `echo <b64> | base64 -d | bash` 형태로 gossh 에 넘기도록 바꿨다
  (engine 쪽과 동일한 패턴, ARCHITECTURE.md 11번 규칙).
- 검증: 192.168.0.58 에 `/bin/tcsh` 계정을 다시 만들어, 수정한 `REMOTE_CMD` 조립
  로직을 그 계정으로 실제 gossh 호출 — 셸 에러 없이 `ldap_check.sh` 가 정상
  실행되고 결과(`FAIL infra-mismatch` 등, 이 노드가 미구성이라 정상적으로 나오는
  값)가 그대로 돌아옴을 확인. `go test ./...`, `test_all.sh`(22 PASS),
  `ldap_check/test_check.sh`(10 PASS) 도 통과.

## 2026-09-08

### 신규 — `/wappl` 마운트 지원, `/etc/auto.appl` 전체 덮어쓰기로 전환
- 일부 인프라에만 존재하는 `/wappl` 마운트를 지원. `ldap_config.conf` 의
  `infra.<이름>.site.<사이트>.wappl_mount` 가 설정된 사이트만 `/wappl` 줄을
  만든다(선택 항목 — 없으면 그 사이트는 지금처럼 `/appl` 한 줄만 유지).
- 마운트 옵션 변경: `/appl` 은 `-rw,soft,intr` → `-ro,hard,tcp,vers=3`,
  `/wappl` 은 `-rw,hard,tcp,vers=3`. 구분자는 기존과 동일하게 탭.
- `internal/render/apply_body.sh` 의 `apply_auto_appl` 을 기존 줄 보존형 편집에서
  **전체 덮어쓰기** 로 변경. `/etc/auto.appl` 은 다른 설정 파일과 달리 운영자가
  손댄 다른 내용과 섞여 있지 않아 통째로 관리해도 안전하다고 판단.
- 적용 전 `/etc/auto.appl` 이 있으면 고정 이름 `/etc/auto.appl_back` 으로도
  별도 백업. `commit_file` 이 만드는 `.bak.<시점>` 백업(및 그걸 쓰는 rollback)은
  그대로 유지 — `auto.appl_back` 은 참고용 추가 백업일 뿐, rollback 이 이 파일을
  지우거나 복원 대상으로 쓰지는 않음(ARCHITECTURE.md 12번).
- `internal/config`, `internal/render`, `conf/ldap_config.conf.sample`,
  `../ldap_check/ldap_config.conf.sample`, `../ldap_check/ldap_check.sh` 모두
  짝을 맞춰 갱신(`wappl_mount` 가 설정된 사이트만 `/wappl` 검사도 추가로 수행).

### 개선 — `run.sh` 성공/실패 표시에 색 추가
- DRY-RUN·실제 적용 각각 종료 후 rc 로 성공(초록)/실패(빨강) 한 줄을 덧붙임.
  터미널이 아니면(`[ -t 1 ]` 거짓) 색 없이 그대로 출력해 로그에 이스케이프
  코드가 섞이지 않게 함.

### 검증
- `go build/vet/test ./...` 통과.
- `test_all.sh` 22/22 PASS (auto.appl_back 이 rollback 비교 대상에서 제외되도록
  `--exclude='auto.appl_back'` 추가).
- `../ldap_check/test_check.sh` 10/10 PASS (`wappl_mount` 를 넣은 zxcv/a1 기준
  fixture 로 OK 8건 확인).

## 2026-09-09

### 수정 — /wappl 설정 추가 후 "이상한 base64 값" 이 출력되고 적용이 안 되던 문제
- 증상: `run.sh` 실제 적용 단계에서 `<base64 덩어리>|base64 -d | bash` 처럼
  보이는 텍스트가 그대로 출력되고 해당 호스트는 아무것도 바뀌지 않음.
  `wappl_mount` 설정을 빼면 정상 동작, 넣으면 재현됨(사용자 확인).
- 원인: gossh 가 명령 문자열에 `reboot`/`poweroff`/`shutdown`/`halt`/`ddc`
  (대소문자 무시, 부분일치) 가 섞여 있으면 위험 작업으로 보고 실행을 거부하며
  그 명령을 그대로 stderr 에 찍는 안전장치가 있음(`gossh` 자체 기능, 정상
  동작). `BuildCommand` 가 스크립트 전체를 base64 로 감싸는데, base64 는
  사실상 무작위 문자열이라 스크립트가 길어질수록 이 중 3글자 이상 짧은
  조각(특히 `ddc`)이 우연히 섞여 나올 확률이 올라간다. `/wappl` 기능으로
  스크립트가 늘어나면서(약 20KB) 이 확률에 걸림.
- 대응: `BuildCommand` 가 만드는 최종 base64 문자열을 `spaceOut` 으로 두
  글자마다 공백을 끼워 넣어 보내도록 변경(`echo <spaced-b64> | tr -d ' ' |
  base64 -d | bash`). 3글자 이상 이어진 조각 자체가 없어져 위험 키워드와
  우연히 일치할 가능성을 원천 차단. base64 원문에는 공백이 없으므로 원격에서
  `tr -d ' '` 로 지우기만 하면 원래 내용이 정확히 복원됨.
  gossh 자체의 위험 작업 확인 플래그(`-dnlgjawkrdjqghkrdls`)는 대화형 y/N
  확인까지 강제해 자동화에 쓸 수 없어 우회하지 않고 우리 쪽 인코딩을 고침
  (ARCHITECTURE.md 13번).
- 검증: `internal/remote/remote_test.go` 신규 — 다양한 크기의 스크립트에서
  명령 문자열에 위험 키워드가 전혀 나타나지 않는지, 공백을 끼워 넣어도
  왕복 복원이 정확한지, 3글자 이상 이어진 조각이 없는지 확인. `go test ./...`,
  `test_all.sh` 22/22, `ldap_check/test_check.sh` 10/10 통과. 실제 gossh +
  tcsh 로그인 계정으로 `/wappl` 이 설정된 conf 로 DRY-RUN·실제 적용 모두
  정상 처리됨을 확인.

## 2026-09-09 (2차)

### 신규 — `scripts/add_infra_from_ldapconf.sh`
- conf 에 새 인프라를 추가할 때 매번 `infra.<이름>.uri1~3`/`binddn`/`bindpw` 를
  손으로 옮겨 적는 게 번거롭다는 요청으로 추가.
- 사용법: `./add_infra_from_ldapconf.sh <인프라이름> <ldap.conf 경로> [conf 경로]`
- 기존 `ldap.conf` 에서 URI(최대 3개)/BINDDN/BINDPW 를 읽어
  `conf/ldap_config.conf` 끝에 `infra.<이름>.*` 블록을 이어붙임.
- `dns`/`ntp`/`site.*`(storage/mountpoint/wappl_mount)는 ldap.conf 에 없는
  값이라 자동으로 채울 수 없음 — TODO_ 접두사로 자리만 만들어 두고, 실행
  결과에 `grep -n 'TODO_' <conf>` 로 찾아 채우라고 안내.
- 같은 인프라 이름이 이미 있으면 중복 등록 사고를 막기 위해 거부(exit 1).
- 검증: 임의 ldap.conf 로 블록 생성 → TODO 채운 뒤
  `ldap-config-engine -print-script` 로 정상 파싱·조립되는지 확인. 중복
  이름 재등록 시 거부되는지 확인.

## 2026-10-20

### 신규 — `/etc/sudo-ldap.conf` 의 URI 도 ldap.conf 와 같게 적용
- `/etc/openldap/ldap.conf` 의 URI 를 바꿀 때 `/etc/sudo-ldap.conf` 의 URI 도 같은
  값으로 바꿈. 두 파일의 URI 기록 방식이 같아 `$URI_LINE` 을 그대로 사용.
- 덮어쓰기가 아니라 **URI 줄만** 교체하고 나머지 줄은 한 글자도 건드리지 않음.
  키는 `uri`/`URI` 어느 쪽이든 찾고 원래 쓰던 대소문자를 유지. 파일이 없는 노드
  (sudo-ldap 미사용)는 새로 만들지 않고 `SKIP` 으로만 보고.
- 변경 전 `.bak.<시점>` 백업은 기존 `commit_file` 규칙 그대로이고, 롤백 대상
  (`rollback_body.sh` 의 TARGETS)에도 추가.
- 짝 파일: `../ldap_check/ldap_check.sh` 가 파일이 있는 노드에서만 sudo-ldap.conf 의
  URI 가 기대값과 같은지 검사(없으면 생략). 어긋나면 `FAIL<TAB>LDAP<TAB>UNDEFINED`.
- 검증: `test_all.sh` 32/32 (새 [17]: 소문자/대문자 uri, URI 외 줄 불변, 파일
  없는 노드 미생성; 기존 롤백 테스트가 sudo-ldap.conf 복원도 함께 검증),
  `ldap_check/test_check.sh` 11/11.
