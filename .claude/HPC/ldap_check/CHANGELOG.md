# CHANGELOG — ldap_check

## 마운트 체크: df 전에 /appl 에 한 번 접근 (autofs 가 아직 마운트하지 않은 경우)

- 증상: /appl 이 실제로는 정상으로 마운트돼 쓰이는데 체크에서 MOUNT FAIL(마운트되지 않음)이 나옴.
- 원인: /appl 은 auto.master 의 `/- /etc/auto.appl`(direct map) 자리라, 아무도 /appl 안으로 들어가지 않았으면(autofs 재시작 직후, 한동안 쓰지 않아 풀린 뒤) 아직 NFS 가 마운트되지 않았음. 이때 df 는 마운트를 기다리지 않고 autofs 자리(`-` 나 맵 이름)를 보여 줌. 체크는 그 결과를 1초 간격으로 다시 보며 기다리기만 했음.
- 랩 실측(Rocky 8.10, 실제 autofs direct map + NFS): autofs 재시작 직후 `df -hP` 첫 결과는 `-`, 바로 다음 df 는 NFS. `ls -d <경로>/.` 를 먼저 하면 첫 df 부터 NFS.
- 수정: 판정 명령은 그대로 `df -hP /appl` 이고, 그 앞에 `ls -d /appl/.` 로 한 번 들어가 autofs 가 마운트를 끝낸 뒤 df 를 봄(마운트가 늦을 때의 5번 재확인은 그대로). 접근과 df 를 한 작업으로 묶어 NFS 가 응답하지 않아도 15초 제한으로 끝남. /appl 에는 읽기 외에 아무것도 하지 않음.
- 시험: ldap_setting/test_all.sh M-13 (접근 전엔 autofs 자리, 접근 뒤엔 NFS 를 보여 주는 가짜 df). 수정 전 코드는 M-13 에서 FAIL.

## 마운트 체크: df 재확인을 최대 5번으로 (같은 값으로 다시 적용한 노드 포함)

- 증상: 같은 인프라로 다시 적용(파일은 이미 같은 값, 재시작만 함)한 직후에도 /appl 이 정상으로 접근되는데 MOUNT FAIL(마운트되지 않음)이 나옴.
- 원인: 재시작 직후 autofs 가 준비되기 전에는 df 가 autofs 자리(`-`)나 / 를 보여 줌. 한 번만 다시 보는 것으로는 부족한 경우가 있었음.
- 수정: NFS(서버:/경로)로 보일 때까지 1초 간격으로 df 를 최대 5번 봄. 같은 15초 제한 안에서 하고, 남은 시간이 2초보다 적으면 그때 결과로 판정. 5번 모두 NFS 가 아니면 지금처럼 FAIL(마운트되지 않음).

## 마운트 체크: autofs 재시작 직후 첫 df 를 "마운트되지 않음" 으로 잘못 판정하던 문제

- 증상: /appl 이 정상으로 마운트되는데도 적용 직후 체크(-check)에서 MOUNT FAIL(unmounted, "마운트되지 않음") 이 나옴. 사람이 다시 df 를 보면 정상.
- 원인: autofs 를 재시작한 직후에는 /appl 에 autofs 자리만 있어서 첫 `df -hP /appl` 이 Filesystem 칸에 `-`(또는 맵 이름)를 보여 주고, 실제 NFS 마운트는 그 df 가 부를 때 걸림. 체크는 df 를 한 번만 봤음.
- 수정: 첫 df 결과가 NFS(서버:/경로)로 보이지 않으면 같은 15초 제한 안에서 1초 뒤 df 를 한 번 더 보고 그 결과로 판정. 두 번 다 NFS 가 아니면 지금처럼 FAIL(마운트되지 않음). df 말고는 /appl 을 건드리지 않는 것은 그대로.

## 자산현황 셋째 칸부터 무시

- CCC 사이트 판별에 쓰는 자산현황(`LDAP_ASSETS`)에서 세 칸 이상인 줄도 앞의 `hostname site` 두 칸으로 읽음(셋째 칸부터는 설명·비고라 무시). 예전에는 그런 줄을 건너뛰어 사이트를 못 찾았음.

## CCC 인프라 검사와 LDAP_ASSETS 환경변수

- CCC 전용 인프라(`infra.<이름>.kind = ccc`) 검사 추가(기대값 지정 모드와 단독 실행 모두):
  - 단독 실행 시 사이트는 자산현황(`LDAP_ASSETS` 환경변수, 기본값은 스크립트와 같은 디렉터리의 `assets.txt`, `ev01~ev03` BM 조회 포함) -> `infra.<이름>.default_site` -> 공통 `default_site` -> 공통 `site.<사이트>.uri_order` 의 URI 순서 일치 순으로 판별.
  - `auto.appl` 은 없어야 정상(남아 있으면 FAIL), `auto.master` 에 `/etc/auto.appl` 줄이 남으면 FAIL. 기대값 지정 모드에서 `/appl` 마운트 확인(`df`)은 생략.
  - `binddn` 양식과 1~3자리 번호(`{N}`)를 확인하고, `bindpw` 는 같은 번호를 넣은 값과 비교(비밀번호 값은 출력하지 않음).
  - 단독 실행 출력: 정상은 `INFO<TAB>LDAP<TAB><infra><TAB><site><TAB>CCC 번호 <N>`, 실패는 `FAIL<TAB>LDAP<TAB><infra><TAB><사유>`.

## storage 가 같은 사이트 판별

- 한 인프라 안에서 storage 가 같은 사이트가 여럿이면 auto.appl 의 mountpoint 가 맞는 사이트, 그다음 ldap.conf 의 URI 순서가 맞는 사이트를 고름. 예전에는 첫 사이트를 골랐음.

## IP 연계 4단계 — 기대값 지정 모드와 /appl 마운트 확인

- 엔진의 `-check` 가 쓰는 기대값 지정 모드(`LDAP_CHECK_EXPECT=1`): 인프라를 추측하지 않고, 설정 파일도 읽지 않음. 다른 파일 이름만 표시하고 설정값은 표시하지 않음. 단독 실행의 동작과 한 줄 출력은 그대로이고 df 를 실행하지 않음.
- /appl 마운트 확인: df 와 getent 를 합쳐 노드마다 15초까지만 기다림. 종료 신호는 이 스크립트가 만든 작업인 것이 확인될 때만 보냄(PID, 부모, 시작 시각, 프로세스 그룹 확인).
- `test_mount_kill.sh` 추가: 상관없는 프로세스가 살아 있는지 확인(새 프로세스 그룹을 만들지 못한 경우 포함, bash 4.1 가능).

## IP 연계 3단계 — VIP 대역

- DNS/NTP 는 인프라 기본값, 또는 그 인프라의 VIP 대역(`infra.<이름>.vip.<VIP 이름>.dns/.ntp`) 하나의 값과 **둘 다** 같아야 한다. 노드 IP 가 대역에 속하는지는 보지 않는다. 출력은 그대로(한 줄).
- `test_check.sh` [14] 추가, 샘플에 VIP 예(주석) 추가(ldap_setting 샘플과 동일).

## 2026-09-07

### 신규
- 최초 구현. 순수 bash, jq 미사용.
- 3중 교차 검증 도입 — DNS+NTP / LDAP(URI 집합 + binddn + bindpw) / auto.appl storage 가
  모두 같은 인프라를 가리킬 때만 정상으로 판정.
- 사이트 판별 키를 auto.appl storage 로 확정. URI 순서는 사이트끼리 겹칠 수 있어
  (`uri3 = NONE` 일 때 a1·a4 동일) 판별에 쓰지 않고 검증에만 사용.
- OS 분기: RHEL 7 이하 `nslcd` + `ntp`, 8 이상 `sssd` + `chrony`.
  hostname 이 `s4` 로 시작하면 8 이상이어도 `nslcd` + `ntp` 로 검사 (규칙은 conf 로 제어).
- NTP 소스는 `server` 와 `pool` 을 모두 셈.
- 출력을 탭 구분으로 통일해 gossh 결과 집계가 가능하도록 함.
- 종료 코드 정의: 0 전부 OK / 1 설정 불일치 / 2 판별 불가.
- `test_check.sh` 추가 — 장비 없이 10개 시나리오 검증.

### 알려진 제약
- 설정 파일의 내용만 검사합니다. 서비스 기동 상태나 실제 LDAP 바인드 성공 여부는 확인하지 않습니다.
- `bindpw` 는 문자열 비교이며 실제 바인드 테스트가 아닙니다.

## 2026-09-08

### 신규 — `/wappl` 검사 추가
- `ldap_setting` 쪽에서 `/etc/auto.appl` 에 `/wappl` 줄을 추가로 쓸 수 있게 되어
  (`infra.<이름>.site.<사이트>.wappl_mount` 설정 시) 짝을 맞춤.
- `infra.$INFRA.site.$SITE.wappl_mount` 가 설정된 사이트에서만 `/wappl` 의
  mountpoint 를 검사(선택 항목 — 미설정 사이트는 지금처럼 검사하지 않음).
- `ldap_config.conf.sample` 에 `wappl_mount` 예시 추가(zxcv/a1).

### 검증
- `test_check.sh` 10/10 PASS. 기준 fixture(zxcv/a1)에 `/wappl` 줄을 추가하고
  OK 건수 기대값을 7→8 로 갱신.

## 2026-09-09 (2차)

### 변경 — 출력을 파일별 여러 줄에서 한 줄 요약으로 변경
- 요청: 여러 노드를 gossh 로 한 번에 검사할 때 파일별 OK/FAIL 줄이 뒤섞여
  읽기 어려우니, 노드당 한 줄만 나오게 해달라는 요청.
- 정상: `INFO<TAB>LDAP<TAB><infra><TAB><site>` (예: `INFO	LDAP	zxcv	a1`)
- 실패: `FAIL<TAB>LDAP<TAB>UNDEFINED` (원인은 화면에 안 찍음 — 파일별
  OK/FAIL, `infra-mismatch` 상세 등 기존에 찍던 줄을 전부 제거. 원인을 봐야
  하면 이 스크립트를 노드에서 직접 실행해 디버깅)
- `report()` 는 더 이상 화면에 출력하지 않고 RC 만 조용히 추적. 맨 끝에서
  RC 로 딱 한 줄만 출력.
- 종료 코드(0/1/2)는 그대로 유지.
- 짝 파일 갱신: `../ldap_setting/scripts/deploy_ldap.sh` 의 `OK_CNT`/`NG_CNT`
  집계 로직도 새 포맷(`INFO<TAB>LDAP`/`FAIL<TAB>LDAP`)에 맞춰 갱신. gossh 는
  exit code 가 0 이 아니면 그 줄 앞에 `ERROR: ` 를 추가로 붙이므로, 접두사와
  무관하게 토큰만으로 매칭하도록 함.
- 검증: `test_check.sh` 전체를 새 포맷 기준으로 갱신, 9/9 통과.
  `../ldap_setting/test_all.sh` 도 이 스크립트를 호출하므로 함께 갱신, 22/22
  통과. 실제 gossh + tcsh 계정으로 성공/실패 양쪽 모두 원문 그대로 확인
  (`INFO	LDAP	zxcv	a1`, `ERROR: FAIL	LDAP	UNDEFINED`).

## 2026-10-20

### 신규 — sudo-ldap.conf 검사
- `/etc/sudo-ldap.conf` 가 있는 노드에서만 URI 가 `ldap.conf` 기대값과 같은지 검사
  (`ldap_setting` 이 같은 URI 를 쓰도록 바꾼 것과 짝). 파일이 없으면 생략.
- `test_check.sh` 11/11 (어긋남 → FAIL, 파일 없음 → INFO).
