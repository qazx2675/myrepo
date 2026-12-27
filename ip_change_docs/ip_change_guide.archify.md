# ip_change 는 IP 를 어떻게 바꾸고, 문제가 생기면 어떻게 되돌리나요? {#ip-change-guide}

`ip_change` 가 바꾸는 것은 노드의 **설정 파일뿐**입니다. 새 IP 는 **다음 재부팅 때** 적용됩니다. 네트워크 서비스와 NetworkManager 는 재시작하지 않고, 노드도 재부팅하지 않습니다.

- `ip_change.sh` 는 대상 표를 보여 주고, 점검(`-check`)을 돌리고, `y/N` 확인을 받은 뒤에야 적용합니다. 점검 단계에서는 노드에 아무것도 쓰지 않습니다.[](source:wrapper)
- 파일을 바꾸기 전에 원본을 노드의 `/var/lib/ip_change/backup/<STAMP>/` 에 백업해 둡니다. 되돌릴 때는 `-rollback` 을 씁니다.
- 결과는 OK, WARN, FAIL 중 하나입니다. OK 는 재부팅 뒤에도 새 IP 가 유지될 조건을 모두 갖췄다는 뜻입니다.[](source:help)
- RHEL 10 의 keyfile 양식은 **잠정안**입니다. 사용자 요청에 따라 바뀔 수 있습니다.

@answer scope="2026-12-25 코드 기준(e57cddef) · 화면은 2026-12-07 판 .58 랩의 podman 가짜 노드에서 실제로 실행한 출력(hostname·IP 는 시험값) · RHEL 10 은 흉내 노드"
@meta locale=ko
@source wrapper title="ip_change.sh: 대화형 실행 스크립트" path=ip_change.sh
@source help title="ip-change-engine_os8 -h: 상황별 안내" path=cmd/ip-change-engine/help.go
@source apply title="apply_body.sh: 노드에서 실행하는 본체" path=internal/render/apply_body.sh

## 사용법은 어디서 볼 수 있나요? {#help}

엔진에 `-h` 를 주면 상황별 안내가 나옵니다. 기본 실행, `-check`, DHCP 전환, `-p`, 옛 게이트웨이, `-rollback`, bond, gossh 못 찾을 때를 차례로 설명하고, 각 상황마다 실제 실행 결과를 예시로 싣습니다. 

목록 파일 없이 실행해도 같은 안내가 나옵니다. (`-machine` 옵션은 auto_setup 이 호출할 때만 쓰며 결과를 `IPC|`, `IPC_GW|`, `IPC_RB|`, `IPC_DNS|` 줄로만 출력합니다.) 안내가 길어서 터미널에서는 자동으로 쪽 단위로 보이고, `IP_CHANGE_NOPAGER=1` 을 주면 그대로 출력합니다.[](source:help)

@image id=shot-help path=term_help.png alt="ip-change-engine_os8 -h 의 앞부분: 사용 안내, 하지 않는 일, 목차" caption="-h 의 앞부분. 아래쪽에 목차의 [1]~[14] 가 이어집니다."

## ip_change.sh 는 어떤 순서로 실행되나요? {#wrapper-flow}

@workflow id=wrapper-diagram title="ip_change.sh 전체 흐름"
| role frontend | 사용자 확인 |
| role backend | 자동 작업 |
| role external | 결과 |
| lane prep | 준비 |
| lane check | 점검과 확인 |
| lane apply | 적용과 기록 |
| pick | user 선택 | frontend | prep |
| list | {user}.txt 검사 | backend | prep |
| tmpl | 양식만 만들고 종료 | external | prep |
| table | 대상 표 확인 | backend | check |
| dry | engine -check 점검 | backend | check |
| ask | 적용할까요? (y/N) | frontend | check |
| cancel | 취소하고 종료 | external | check |
| run | engine 적용 | backend | apply |
| result | 결과 표 | external | apply |
| hist | 로그와 이력 기록 | external | apply |
| undo | 원복 방법 안내 | external | apply |
| pick > list | |
| list > tmpl | 파일 없음 | security |
| list > table | 정상 |
| table > dry | |
| dry > ask | |
| ask > cancel | N | security |
| ask > run | y | emphasis |
| run > result | |
| result > hist | |
| hist > undo | |

@steps id=wrapper-steps
| w-pick | user 선택 | 메뉴에서 번호를 고르거나 `IPC_USER=<user>` 를 지정합니다. | wrapper-diagram | pick |
| w-list | {user}.txt 검사 | 스크립트 폴더의 `<user>.txt` 를 읽습니다. 파일이 없으면 양식을 만들고 "작성 후 다시 실행" 안내와 함께 끝냅니다. 칸 수, IPv4, 중복 hostname 오류는 줄 번호와 함께 보여 줍니다. | wrapper-diagram | list |
| w-table | 대상 표 확인 | 번호, hostname, 새 IP 를 표로 보여 줍니다. | wrapper-diagram | table |
| w-dry | engine -check 점검 | `-check` 로 바뀔 내용만 보여 줍니다. 새 IP 의 DNS(PTR) 조회 결과도 함께 표시되며 경고 시 안내를 출력한 뒤 점검을 계속합니다. 노드에는 아무것도 쓰지 않습니다. | wrapper-diagram | dry |
| w-ask | 적용할까요? (y/N) | `y` 이면 적용합니다. `N` 이면 "취소" 후 끝내며 이력을 남기지 않습니다. 적용 단계에서 DNS(PTR) 등록됨·확인 불가 IP 가 발견되면 변경 전에 `계속할까요? [y/N]` 로 한 번 더 확인하며, `N` 또는 비대화형 중단(종료 코드 `3`) 시에도 이력을 남기지 않고 취소로 처리합니다. | wrapper-diagram | ask |
| w-run | engine 적용 | 엔진이 노드에 apply 스크립트를 보내 실행합니다. `-p` 는 점검과 적용에서 패스워드를 각각 물으므로 두 번 물을 수 있습니다. | wrapper-diagram | run |
| w-result | 결과 표 | `hostname | 결과 | 기존IP -> 새IP | 장치 | 방식 | OS | 설정파일 | 비고` 표와 요약을 보여 줍니다. | wrapper-diagram | result |
| w-hist | 로그와 이력 기록 | 화면 전체를 `LOG/<user>.log` 에, 호스트당 한 줄을 `LOG/ip_change_history.log` 에 남깁니다. `-check` 와 종료 코드 `3`(DNS 조회로 취소)은 이력에 기록하지 않습니다. | wrapper-diagram | hist |
| w-undo | 원복 방법 안내 | `./ip_change.sh -rollback` 과 호스트별 백업 STAMP 를 화면 끝에 보여 줍니다. | wrapper-diagram | undo |

**실제 화면: 점검과 적용 확인**

`IPC_USER=demo ./ip_change.sh` 를 실행한 화면입니다. 대상 표와 `-check` 결과가 나온 뒤, `적용할까요? (y/N)` 에서 `y` 를 입력했습니다. 점검 결과의 "변경 계획" 목록에서 어떤 파일의 어느 줄이 바뀌는지 미리 볼 수 있습니다.

@image id=shot-wrapper-check path=term_wrapper_check.png alt="ip_change.sh 실행 화면: 대상 표, 점검 결과, y/N 질문" caption="ip_change.sh 의 1단계: 대상 표, -check 결과, 적용 확인"

**실제 화면: 적용 결과와 원복 안내**

`y` 를 입력하면 같은 목록으로 적용합니다. 결과 표의 비고 칸에 백업 STAMP 가 나오고, 이력을 기록한 뒤 화면 끝에 원복 방법이 붙습니다.

@image id=shot-wrapper-apply path=term_wrapper_apply.png alt="ip_change.sh 실행 화면: 적용 결과 표, 이력 기록, 원복 방법" caption="ip_change.sh 의 2단계: 적용 결과, 이력, 원복 방법"

**엔진만 따로 점검하려면**

엔진을 직접 쓸 때도 같은 점검 화면이 나옵니다. 파일은 바뀌지 않고 결과는 `CHECK` 입니다.

@image id=shot-check path=term_check.png alt="ip-change-engine_os8 -check lists/01_static.txt 실행 화면" caption="-check: 결과 CHECK, 바뀔 줄(IPADDR, GATEWAY)만 보여 줍니다."

## 새 IP 의 DNS(PTR) 사전 조회는 어떻게 동작하나요? {#dns-precheck}

변경 전에 대상 목록의 모든 새 IP 를 PTR 역방향 조회로 병렬 확인합니다(워커 수 16, IP 당 타임아웃 3초, ping 없음). Go 표준 리졸버 대신 `/etc/resolv.conf` 의 `nameserver` 에 직접 UDP(응답이 잘리면 TCP 재시도)로 질의하므로 `/etc/hosts` 항목은 무시합니다.

`ip_change` 는 DNS 설정, `/etc/resolv.conf`, `/etc/hosts` 를 바꾸지 않습니다. `/etc/resolv.conf` 는 새 IP 의 PTR 조회를 위해 `nameserver` 만 읽습니다.

- **미등록**: 정상 진행합니다.
- **등록됨**: 대상 호스트 자기 자신의 이름도 포함합니다. 노란 경고로 IP 와 할당된 호스트 이름을 출력하고, `nslookup <ip>` 확인 및 네트워크팀 재확인 요청을 안내합니다.
- **확인 불가**: 타임아웃, `SERVFAIL`, 리졸버 없음 등 조회 실패입니다. 따로 보고하며 미등록으로 간주하지 않습니다.

- **기본 실행(대화형 터미널)**: 변경 전에 `계속할까요? [y/N]` 로 확인합니다(기본 `N`). `N` 이면 아무것도 바꾸지 않고 종료 코드 `3` 으로 끝납니다.
- **기본 실행(비대화형)**: `-ignore-dns` 가 없으면 아무것도 바꾸지 않고 종료 코드 `3` 으로 끝납니다.
- **`-ignore-dns` 지정**: 경고만 출력하고 묻지 않고 진행합니다. `ip_change.sh` 도 이 옵션을 엔진에 그대로 전달합니다.
- **`-check`**: 조회 결과를 보여 주고 경고 시 안내를 출력한 뒤 묻지 않고 점검을 계속합니다.
- **`-rollback`**: DNS 조회를 생략합니다.

`-machine` 모드에서는 묻지 않고 문제 IP 마다 `IPC_DNS|<host>|<ip>|<REGISTERED|UNKNOWN>|<names>` 를 출력합니다(`REGISTERED` 는 쉼표 구분 PTR 이름, `UNKNOWN` 은 빈 칸). 이때 `-ignore-dns`(및 `-check`)가 없으면 아무것도 바꾸지 않고 종료 코드 `3` 으로 끝납니다. (이 문서의 화면 예시는 2026-12-07 출력이라 DNS 경고 화면은 별도로 싣지 않았습니다.)

## 노드에서는 어떤 일이 일어나나요? {#node-flow}

@workflow id=node-diagram title="노드에서 일어나는 일과 되돌리기"
| role frontend | 판단 |
| role backend | 자동 작업 |
| role external | 결과 |
| dev | 접속 장치 선택 | backend |
| file | 설정 파일 찾기 | backend |
| kind | 바꿀 내용이 있나? | frontend |
| already | already: 건드리지 않음 | external |
| bak | 백업과 manifest | backend |
| wr | 방식별로 쓰기 | backend |
| chk | 쓴 뒤 검증 | frontend |
| ok | OK | external |
| warn | WARN | external |
| fail | FAIL 백업 복원 | external |
| rb | -rollback 실행 | backend |
| rest | manifest 대로 복원 | backend |
| rbres | 복원 결과 OK/FAIL | external |
| dev > file | |
| file > kind | |
| kind > already | 이미 새 값 | emphasis |
| kind > bak | 바꿀 내용 있음 | emphasis |
| bak > wr | |
| wr > chk | |
| chk > ok | 모두 통과 | emphasis |
| chk > warn | 부팅 점검 걸림 | security |
| chk > fail | 값이 틀림 | security |
| ok > rb | 되돌리려면 | dashed |
| rb > rest | |
| rest > rbres | |

@steps id=node-steps
| n-dev | 접속 장치 선택 | 관리 노드가 접속한 IP(`SSH_CONNECTION` 의 세 번째 값)를 가진 장치 하나만 고릅니다. 값이 비면 기본 경로의 장치를 씁니다. `usb0`, `virbr0` 는 고르지 않습니다. | node-diagram | dev |
| n-file | 설정 파일 찾기 | 장치 이름으로 찾습니다. 순서는 강제 경로, `nmcli` 읽기 조회, ifcfg, keyfile 입니다. | node-diagram | file |
| n-kind | 바꿀 내용이 있나? | 이미 새 IP·게이트웨이·고정 방식이면 `already` 로 두고 파일과 백업을 건드리지 않습니다. | node-diagram | kind |
| n-bak | 백업과 manifest | 바뀔 파일을 `/var/lib/ip_change/backup/<STAMP>/` 에 복사하고 `manifest` 에 `modified` 또는 `created` 를 적습니다. | node-diagram | bak |
| n-wr | 방식별로 쓰기 | 방식은 아래 표의 네 가지입니다. 필요한 줄만 바꾸고 다른 줄과 주석은 그대로 둡니다. | node-diagram | wr |
| n-chk | 쓴 뒤 검증 | 파일의 새 IP·넷마스크를 다시 읽습니다. 틀리면 백업을 되돌리고 FAIL 로 표시합니다. 부팅 때 시작, 경쟁 프로필, 링크, 옛 게이트웨이는 WARN 으로 표시합니다. | node-diagram | chk |
| n-rb | -rollback 실행 | 노드별 가장 최근 STAMP 를 고릅니다. `-rollback-to <STAMP>` 로 지정할 수 있습니다. | node-diagram | rb |
| n-rest | manifest 대로 복원 | `modified` 는 백업을 원래 경로로 복사합니다. `created` 는 만든 파일을 백업 폴더로 `<이름>.removed` 로 옮깁니다. | node-diagram | rest |

## 방식 칸의 값은 무엇을 뜻하나요? {#methods}

| 방식 | 뜻 | 노드에 쓰는 내용 |
| --- | --- | --- |
| `static` | 고정 IP 값만 갱신합니다. | 새 IP 와 게이트웨이. 넷마스크는 그대로 둡니다. |
| `dhcp->static` | DHCP 인터페이스를 고정 IP 로 전환합니다. | ifcfg 는 `BOOTPROTO=none`, `IPADDR`, `NETMASK`, `GATEWAY`. keyfile 은 `method=manual`, `address1`, `gateway`. |
| `new-file` | 이 장치용 설정 파일이 없어 새로 만듭니다. | RHEL 6~9 는 ifcfg, RHEL 10 은 keyfile(잠정안). ethernet, bond, VLAN 만 만듭니다. bridge 와 team 은 FAIL 입니다. |
| `already` | 이미 새 값입니다. | 아무것도 쓰지 않고 백업도 만들지 않습니다. |

게이트웨이는 새 IP 의 마지막 옥텟을 `1` 로 바꾼 값입니다. 예를 들어 `3.3.3.3` 은 `3.3.3.1` 입니다.[](source:help)

DHCP 에서 고정 IP 로 전환할 때 DHCP 가 주던 DNS 는 쓰지 않으므로 재부팅 뒤 `/etc/resolv.conf` 에서 사라질 수 있습니다. 변경 후 DNS 설정을 따로 확인하십시오.

## 결과 상태는 무엇을 뜻하나요? {#states}

| 상태 | 뜻 | 할 일 |
| --- | --- | --- |
| OK | {good:정상} 재부팅 뒤에도 새 IP 를 유지할 조건을 모두 만족합니다. | 재부팅 뒤 몇 대는 직접 접속해 확인합니다. |
| OK (already) | 이미 새 IP·게이트웨이·고정 방식입니다. 파일과 백업을 건드리지 않았습니다. | 할 일 없음 |
| WARN | {caution:확인 필요} 파일은 바뀌었지만 점검 하나가 걸렸습니다. 비고에 어느 점검인지 나옵니다. | 비고를 읽고 조치합니다. 옛 게이트웨이는 `y` 로 답하거나 `-fix-gateway` 를 씁니다. |
| FAIL | {bad:실패} 접속 실패, 키 인증 실패, 쓴 뒤 검증 실패입니다. 검증 실패는 백업을 되돌렸습니다. | 비고를 읽습니다. 키 인증 실패는 `-p` 로 다시 실행합니다. |
| CHECK | `-check` 결과입니다. 파일과 백업은 바뀌지 않았습니다. | 바뀔 줄을 확인하고 적용합니다. |

WARN 이 나오는 경우는 부팅 때 시작하지 않는 설정(`ONBOOT=no`, `autoconnect=false`), 경쟁 프로필, 링크 다운, 옛 게이트웨이, bond 모드 불일치입니다.[](source:help)

- **`0`**: 정상입니다. WARN 이 있어도 `0` 입니다.
- **`1`**: 사용법·옵션·목록 파일 오류, 또는 `gossh` 를 찾지 못했습니다.
- **`2`**: FAIL 노드가 하나라도 있습니다. 롤백·게이트웨이 고침 포함입니다.
- **`3`**: 새 IP DNS(PTR) 사전 조회에서 등록됨 또는 확인 불가 IP 가 있어 중단했습니다(`계속할까요? [y/N]` 에서 `N`, 또는 비대화형·`-machine` 모드에서 `-ignore-dns` 미지정). 아무것도 바꾸지 않았습니다.

**실제 화면: 옛 게이트웨이 WARN**

옛 게이트웨이(`172.29.58.1`)가 `/etc/sysconfig/network` 에 남아 있는 노드입니다. 첫 실행은 WARN 으로 끝나고, 끝에 한 번 고칠지 묻습니다. 여기서는 `N` 을 입력해 WARN 으로 남겼습니다. 표준입력이 터미널이 아니면(`| cat` 등) 묻지 않고 WARN 으로만 끝납니다.

@image id=shot-oldgw path=term_oldgw.png alt="옛 게이트웨이 WARN 과 y/N 질문에 N 을 입력한 화면" caption="WARN 과 [y/N] 질문. N 을 입력하면 /etc/sysconfig/network 는 그대로 둡니다."

`y` 를 입력하면 해당 파일의 `GATEWAY` 를 새 게이트웨이로 고치고 "예전 게이트웨이 고침 결과" 표를 따로 보여 줍니다. 묻지 않고 바로 고치려면 `-fix-gateway` 를 씁니다.

@image id=shot-oldgw-fix path=term_oldgw_fix.png alt="옛 게이트웨이 질문에 y 를 입력한 화면과 고침 결과 표" caption="y 를 입력한 결과. 고친 파일과 STAMP 가 표로 나옵니다."

**실제 화면: FAIL**

키 인증이 안 되는 노드(`t-pw`)를 `-p` 없이 실행한 화면입니다. 비고에 이유가 나옵니다. 같은 목록에 `-p` 를 붙여 다시 실행하면 패스워드를 물어봅니다.

@image id=shot-fail path=term_fail.png alt="키 인증 실패로 FAIL 이 나온 화면" caption="FAIL: 키 인증 실패(패스워드 필요). -p 옵션으로 다시 실행합니다."

## 되돌리려면 어떻게 하나요? {#rollback}

@callout level=warning title="되돌려도 설정 파일만 돌아갑니다"
| 지금 떠 있는 IP 는 바뀌지 않습니다. 복원한 설정도 재부팅 때 적용됩니다. |
| 이미 새 IP 로 재부팅한 노드는 옛 IP 로 접속할 수 없습니다. 목록의 hostname 이 지금 접속 가능한 새 IP 를 가리켜야 합니다. |

| 하려는 일 | 명령 |
| --- | --- |
| 가장 최근 백업으로 되돌린다 | `IPC_USER=<user> ./ip_change.sh -rollback` |
| 특정 백업으로 되돌린다 | `IPC_USER=<user> ./ip_change.sh -rollback -rollback-to <STAMP>` |
| 엔진만 직접 쓴다 | `./ip-change-engine_os8 -rollback list` |

백업 폴더는 복원 뒤에도 지우지 않습니다. 이력에는 `ROLLBACK OK | STAMP=<복원한 백업>` 한 줄이 남습니다. 아래는 `./ip_change.sh -rollback` 의 실제 화면입니다. 점검 없이 대상 표를 보여 주고, `y` 를 받은 뒤 복원합니다.

@image id=shot-rollback path=term_rollback.png alt="ip_change.sh -rollback 실행 화면: 복원 결과 표와 이력" caption="-rollback: 가장 최근 STAMP 로 복원하고 ROLLBACK OK 를 이력에 남깁니다."

```bash title="이력 로그 한 줄의 형식"
2026-11-30 16:02:11 | user=kim | host=node01 | 10.0.0.5 -> 10.0.0.15 | OK
```

## 실행하기 전에 무엇을 확인하나요? {#checklist}

- [ ] `gossh` 가 v2 인지 확인합니다. `gossh -h` 에 `-cf` 와 `-b` 가 보이면 v2 입니다.
- [ ] `<user>.txt` 에 `hostname 새IP` 를 한 줄에 하나씩 적었는지 확인합니다.
- [ ] 키 인증이 안 되는 노드가 있으면 `-p` 를 준비합니다.
- [ ] 노드에 `gzip` 이 있는지 확인합니다. 원격 스크립트를 압축해서 보내므로 없으면 그 노드는 FAIL 입니다.
- [ ] 점검 표에서 WARN 과 FAIL 을 먼저 확인합니다.
- [ ] 새 IP 가 DNS(PTR) 에 이미 등록돼 있거나 조회에 실패하면 중단(종료 코드 `3`)될 수 있으므로, 미리 확인하거나 필요할 때만 `-ignore-dns` 를 씁니다.
- [ ] DHCP 에서 고정 IP 로 바꾸는 노드는 재부팅 뒤 `/etc/resolv.conf` 의 네임서버를 따로 확인합니다.
- [ ] 1~2대로 먼저 적용하고, 재부팅 뒤 직접 접속해 IP 를 확인합니다.
- [ ] RHEL 10 노드의 keyfile 은 잠정안이므로 1대로 먼저 시험합니다.
