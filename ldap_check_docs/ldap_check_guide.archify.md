# ldap_check 는 2026-11 이후 무엇이 바뀌었고, 새 점검은 어떻게 동작하나요? {#ldap-check-guide}

`ldap_check.sh` 는 서버의 LDAP·DNS·NTP·autofs 설정이 한 인프라·사이트의 기준값과 같은지 **읽기 전용**으로 점검하는 단독 bash 스크립트입니다. 2026-11-18 문서 이후 **VIP 대역, CCC 인프라, /appl 마운트 확인**이 더해졌고, 마운트 오판정이 고쳐졌습니다.

- 단독 실행(`bash ldap_check.sh`)의 결과는 지금도 서버당 한 줄(`INFO`/`FAIL`, 탭 구분)입니다.[](source:readme)
- `ldap_setting` 의 `-check` 는 `ldap_check.sh` 를 **기대값 지정 모드**로 불러, 인프라를 추측하지 않고 고른 인프라·사이트와 비교하며 /appl 마운트도 확인합니다.[](source:changelog)
- 2026-12-09 ~ 12-16 에 /appl 이 정상인데 `MOUNT FAIL(마운트되지 않음)` 이 나오던 문제를 세 번에 걸쳐 고쳤습니다.[](source:script)
- 서버의 파일은 바꾸지 않습니다. /appl 에는 `ls -d /appl/.` 로 한 번 들어가 보는 것 말고는 아무것도 하지 않습니다.

@answer scope="ip-ldap-change-standalone 브랜치 ldap_check 8ce325f9(2026-12-16) 기준 · RHEL 6~10"
@meta locale=ko
@source readme title="ldap_check/README.md" path=ldap_check/README.md
@source changelog title="ldap_check/CHANGELOG.md" path=ldap_check/CHANGELOG.md
@source script title="ldap_check.sh: 마운트 확인" path=ldap_check/ldap_check.sh

## 1. 무엇이 바뀌었나? {#changes}

| 날짜 | 바뀐 것 | 결과에 달라지는 점 |
| --- | --- | --- |
| 2026-12-16 | 마운트 확인 전에 `ls -d /appl/.` 로 /appl 에 한 번 접근 | autofs 가 아직 마운트하지 않았던 서버(재시작 직후, 한동안 안 쓴 서버)도 첫 df 부터 NFS 로 보여 정상으로 판정합니다. {good:오판정 해결} |
| 2026-12-11 | df 를 NFS 로 보일 때까지 1초 간격으로 최대 5번 다시 봄 | 같은 값으로 다시 적용한 직후의 오판정을 줄였습니다. |
| 2026-12-09 | 첫 df 가 NFS 가 아니면 1초 뒤 한 번 더 봄 | autofs 재시작 직후 첫 df 의 `-` 를 마운트 안 됨으로 보던 문제를 고쳤습니다. |
| 2026-12-08 | 자산현황(`LDAP_ASSETS`) 셋째 칸부터 무시 | `hostname site 비고` 처럼 세 칸 이상인 줄도 읽습니다. |
| 2026-12-04 | CCC 전용 인프라(`infra.<이름>.kind = ccc`) 검사 | CCC 노드는 `INFO LDAP <infra> <site> CCC 번호 <N>` 으로 나옵니다. |
| 2026-12-02~03 | storage 가 같은 사이트가 여럿이면 mountpoint, 그다음 URI 순서로 사이트를 고름 | 예전에는 첫 사이트를 골라 오판정할 수 있었습니다. |
| 2026-12-02~03 | VIP 대역(`infra.<이름>.vip.<VIP 이름>.dns/.ntp`) | DNS·NTP 가 인프라 기본값 또는 VIP 대역 하나의 값과 **둘 다** 같아야 정상입니다. |

## 2. /appl 마운트 확인은 어떻게 동작하나? {#mount}

마운트 확인은 `ldap_setting` 의 `-check`(기대값 지정 모드)에서 합니다. 노드마다 15초 안에 끝납니다.

@workflow id=mount-flow title="/appl 마운트 확인 (노드당 15초 제한)"
| role backend | 읽기 전용 동작 |
| role frontend | 판단 |
| role external | 결과 |
| lane try | 접근과 df |
| lane judge | 판정 |
| touch | ls -d /appl/. 로 한 번 접근 | backend | try |
| df | df -hP /appl | backend | try |
| nfs | 서버:/경로 (NFS) 로 보이나? | frontend | judge |
| retry | 1초 뒤 df 다시 (최대 5번) | backend | try |
| ok | OK: auto.appl 의 storage 와 비교 | external | judge |
| fail | FAIL 마운트되지 않음 | external | judge |
| tout | FAIL 15초 안에 끝나지 않음 | external | judge |
| touch > df | autofs 가 마운트 | |
| df > nfs | | |
| nfs > ok | 예 | emphasis |
| nfs > retry | 아니요 (- 또는 /) | |
| retry > nfs | | dashed |
| retry > fail | 5번 모두 아님 | security |
| df > tout | NFS 응답 없음 | security |

- /appl 은 `auto.master` 의 `/- /etc/auto.appl`(direct map) 자리라, 아무도 들어가지 않았으면 NFS 가 아직 마운트되지 않은 상태입니다. 이때 df 는 기다리지 않고 autofs 자리(`-` 나 맵 이름)를 보여 줍니다.
- 그래서 df 앞에 `ls -d /appl/.` 로 한 번 들어갑니다. 판정 명령은 그대로 `df -hP /appl` 입니다.
- CCC 인프라는 /appl 을 쓰지 않으므로 마운트 확인을 하지 않습니다.

## 3. CCC 인프라는 어떻게 점검하나? {#ccc}

일반 인프라로 판별되지 않으면 DNS·NTP(기본값 또는 VIP 대역)가 맞는 CCC 인프라인지 확인합니다.

| 항목 | 정상 조건 |
| --- | --- |
| 사이트 | 자산현황(`LDAP_ASSETS`, 끝의 `ev01~ev03` 을 뗀 BM 이름 포함) → `infra.<이름>.default_site` → 공통 `default_site` → 공통 `site.<사이트>.uri_order` 의 URI 순서 일치 순으로 찾습니다. |
| binddn | 양식의 `{N}` 자리에 1~3자리 숫자가 있어야 합니다(예: `ccc1_search`, `ccc123_search`). |
| bindpw | 같은 번호를 넣은 값과 같아야 합니다. 비밀번호 값은 출력하지 않습니다. |
| /etc/auto.appl | 없어야 정상입니다. 남아 있으면 FAIL. |
| /etc/auto.master | `/etc/auto.appl` 을 가리키는 주석 아닌 줄이 없어야 정상입니다. |

```text title="단독 실행 출력 (탭 구분)"
INFO	LDAP	<infra>	<site>	CCC 번호 <N>
FAIL	LDAP	<infra>	<사유>
```

| 환경변수 | 기본값 | 뜻 |
| --- | --- | --- |
| `LDAP_ASSETS` | 스크립트와 같은 폴더의 `assets.txt` | 자산현황 파일(`hostname site`, 탭 또는 공백). CCC 노드의 사이트 판별에 씁니다. |

## 4. 문제가 생기면? {#trouble}

| 증상 | 확인할 것 |
| --- | --- |
| /appl 은 정상인데 `MOUNT FAIL` | 2026-12-16 판(8ce325f9) 보다 오래된 `ldap_check.sh` 입니다. 새 파일로 바꿉니다. |
| `15초 안에 /appl 접근(ls)이나 df 가 끝나지 않음` | NFS 서버가 응답하지 않습니다. 그 노드에서 `df -hP /appl` 을 직접 확인합니다. |
| CCC 노드가 `FAIL` 이고 사유가 auto.appl | CCC 노드에 `/etc/auto.appl` 이나 `auto.master` 의 그 줄이 남아 있습니다. `ldap_setting` 으로 CCC 인프라를 다시 적용하거나 직접 정리합니다. |
| 사이트를 못 찾는다 | `LDAP_ASSETS` 파일에 그 hostname 이 있는지, `default_site` 가 있는지 봅니다. |

## 5. 자주 묻는 질문 (FAQ) {#faq}

| 질문 | 답 |
| --- | --- |
| 단독 실행에서도 마운트를 확인하나요? | 단독 실행의 한 줄 출력은 예전과 같습니다. 마운트 확인은 `ldap_setting` 의 `-check` 가 부르는 기대값 지정 모드에서 합니다. |
| /appl 에 무언가를 쓰나요? | 아니요. `ls -d /appl/.` 로 한 번 들어가 보고 `df` 로 읽기만 합니다. |
| bindpw 를 화면에 보여 주나요? | 아니요. 비밀번호 값은 출력하지 않습니다. |
