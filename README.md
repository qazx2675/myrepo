# AWX 노드정보 V2 스크립트

HPC 서버 노드정보를 자동 수집·가공하여 AWX 인벤토리/DHCP/PXE를 일괄 등록하는 배시 스크립트 세트.

## 빌드 및 설치 방법

본 프로젝트는 bash 전용이므로 빌드 단계는 없습니다. 다음과 같이 파일을 배치하고 최상단 변수를 설정합니다.

### 파일 배치

```
awx_script/
├── 01.AWX_nodeinfo_V2.sh       ← 메인 스크립트
├── 02.source_dhcp_pxe.sh       ← 보조 스크립트
├── awxkit/                      ← 저장소의 .claude/HPC/awxkit/ 를 통째로 복사 (vendor 포함, 폐쇄망 빌드: bash awxkit/setup.sh)
│   ├── nodeinfo.sh / invsync.sh / dhcp.sh / pxe.sh   ← 01·02 가 호출하는 래퍼
│   └── output/                  ← (자동 생성) ${user}_nodeinfo.yaml
├── .power_limit_setting.txt     ← AI 서버 전력 제한 설정 가이드
├── LOG/                         ← (자동 생성) 사용자별 실행 로그
├── tmp/                         ← (자동 생성) 임시 결과물
├── dhcp_pool/                   ← (자동 생성) DHCP 삭제 정보
├── setup/                       ← 빈 변수 입력 가이드·현장 사본 업데이트 (생성물, 직접 고치지 말 것)
│   ├── setup_guide.sh / vars.manifest
│   ├── update_v0.6.0.sh / update_v0.6.1.sh
│   ├── update_unreleased_dns.sh ← [Unreleased] DNS 점검·AWX_AUTO_NODEINFO 업데이트 (01 만, 0.6.1 위 증분)
│   └── update_unreleased_tmp_01.sh / _02.sh ← [Unreleased] gossh 결과 파일 삭제·임시 파일 위치 (01·02 각각)
└── test/                        ← 테스트 하네스
    ├── run_tests.sh             ← 목업 E2E (108건)
    └── fake_dns.py              ← 가짜 DNS 서버(UDP) — 실제 dig/nslookup 케이스용, **랩·CI 전용** (운영에 배치하지 않음)
```

### 의존성

| 항목 | 요구사항 | 설명 |
|---|---|---|
| 운영체제 | RHEL 7+ | bash 4.0+, gawk/awk |
| 셸 | bash 4.x | bash -n 검사, 배열 문법 |
| 유틸 | gawk/awk | 다단 출력, MAC 보정, 분할 |
| 유틸 | sed | 파일 내용 치환 (sed -i) |
| 유틸 | ssh, scp | 원격 명령 실행, 파일 전송 |
| 유틸 | gossh | 병렬 호스트 확인 (PATH 에 있어야 함) |
| 유틸 | dig (bind-utils) 또는 nslookup | [Unreleased] DNS 점검 `[4-1]` — dig 를 먼저 쓰고 없으면 nslookup, 둘 다 없으면 점검만 생략 |
| 유틸 | xargs, mktemp | DNS 점검의 병렬 질의(`xargs -P 32`)·임시 디렉터리 |
| 외부 | awxkit | AWX 인벤토리 등록 래퍼 |

### 최상단 변수 7개 채우기

`01.AWX_nodeinfo_V2.sh` 최상단의 빈 변수들을 현장 값으로 채웁니다.

```bash
#!/bin/bash
# AWX nodeinfo V2 - HPC 서버 등록 전처리 및 인벤토리/DHCP/PXE 등록

repohost=""                  # ← custom_inventory.sh 가 있는 서버. 분할/전체 입력 파일을 scp 로 /root/Inventory/ 에 보내고 ssh 로 실행
svr_dir=""                   # ← custom_inventory.sh 가 yml 을 쓰는 경로(이 서버에서 보이는 공유 경로)
ai_server_list=""            # ← AI 서버 호스트명 "host01|host02" (| 구분, 정확 일치). 비워 두면 안내를 건너뜀
day_print=""                  # ← (선택) 이 변수에 user 가 들어 있으면(공백/쉼표/| 구분) 작업 대상을 "날짜 tmp tmp infra hostname ip mac ..." 형식으로 출력
lacp_comment=""              # ← LACP(802.3ad) 호스트가 있을 때 출력할 안내 문구
inventory_delete_host=""     # ← 작업진행 Y 후 `ssh <host> "bash /root/server/delhost_${user}"` 를 실행할 서버
infra_alias=""               # ← (선택) 등록되지 않은 infra 이름 치환 "adjfg:infra1 foo:infra2" (공백/쉼표 구분, `이름:바꿀infra`). 비우면 치환 없음
```

(참고) 이 7개 외에 auto_setup 연계용 빈 변수 `auto_setup_host=""` 가 하나 더 있습니다(선택, 아래 "auto_setup 전달" 참고 — 비워 두면 기존과 동일, 필수 검증 대상 아님).

(참고) `auto_setup_gossh_pw=""` (선택): os8_mgmt 에 gossh 키 인증이 안 되는 서버에서 `auto_setup_host` 전송 시 쓰는 SSH 비밀번호입니다. 채우면 전송 gossh 호출에 `-p <비밀번호>` 가 붙고(키 인증 실패 시에만 사용됨), 비우면 `-p` 없이 호출합니다. 커밋에는 항상 빈 값으로 두고 현장 사본에서만 채웁니다.

(참고) os6_mgmt 재조사 변수 4개 `os6_host=""` `os6_user=""` `os6_dir=""` `os6_gossh=""` (선택): os8_mgmt 에서 일부 인프라에 접근할 수 없어 LDAP·bonding(01 [12])·파티션(02 마지막) 확인이 안 되는 호스트를 **os6_mgmt 에서 다시 확인**합니다. 네 변수가 모두 채워졌을 때만 동작하고, 하나라도 비어 있으면 기존과 동일합니다.
- `os6_host`/`os6_user`: os6_mgmt 호스트명과 ssh 계정(키 인증 필요, `ssh -o BatchMode=yes` 로 접속)
- `os6_dir`: os8_mgmt 와 os6_mgmt 가 **같은 절대경로로 공유(auto mount)** 하는 디렉터리. 접속 불가 호스트 목록과 실행 파일을 임시로 만들었다가 끝나면 지웁니다(scp 불필요)
- `os6_gossh`: os6_mgmt 의 gossh 절대경로
- 대상 판정: os8_mgmt 의 gossh 가 stderr 로 보고한 호스트 중 결과(stdout)가 한 줄도 없는 호스트. 해당 호스트만 os6_mgmt 에서 같은 명령으로 다시 조사해 **os6 값으로 교체**한 뒤 LDAP 그룹·LACP 를 한 번만 출력합니다
- os6 에서도 응답이 없으면 `os8/os6 모두 접속 불가 : <호스트>` 를 빨간색으로 알리고 진행은 계속합니다. 01 이 네 변수를 02 로 export 하므로 02 파티션 확인에도 같은 방식이 적용됩니다

`ai_server_list`·`infra_alias`·`day_print` 외는 필수이며, 작업진행 Y 직후(원격 삭제 전)에 비어 있으면 `[X] <변수> 가 비어 있습니다` 로 종료합니다. 값은 현장 값으로 직접 채우십시오(저장소에는 모두 빈 값으로 둡니다).

### user() 함수 (사용자 선택)

`user()` 는 아래 현장 코드를 그대로 사용합니다. `user_route` 는 `info_mn.sh`·`info.sh` 가 있는 경로로 현장에서 채우십시오(저장소에는 빈 값).

```bash
user(){
user_route=""
bash $user_route/info_mn.sh
read -p "Input Number: " user_choice
user=`bash $user_route/info.sh $user_choice`
}
```

이 함수가 `user` 변수를 설정합니다. 호출 후 `$user` 가 비어 있으면 `[X] user 값이 없습니다 (user 함수 확인)` 로 종료하며, 별도 입력 프롬프트는 없습니다.

## 사용 방법

### Step 1: 기본 검사

```bash
cd /path/to/awx_script

# 문법 검사
bash -n 01.AWX_nodeinfo_V2.sh
bash -n 02.source_dhcp_pxe.sh
shellcheck -S warning 01.AWX_nodeinfo_V2.sh 02.source_dhcp_pxe.sh
```

### Step 2: 호스트 목록 준비

`${user}.txt` 를 스크립트와 같은 디렉터리에 준비합니다. 형식은 프롬프트 선택에 따라 다릅니다.

- **Y (nodeinfo 사용)**: `${user}.txt` 에 호스트명을 한 줄에 하나씩 적습니다. `awxkit/nodeinfo.sh -hosts` 의 입력으로 쓰이고, 수집 결과(`awxkit/output/${user}_nodeinfo.yaml`)가 `${user}.txt` 를 덮어씁니다(nodeinfo 가 실패하면 덮어쓰지 않음).
- **N (nodeinfo 미사용)**: `${user}.txt` 가 이미 `"msg": "…"` 가 들어 있는 nodeinfo 출력이거나 12필드 줄(`vendor model infra hostname ip mac nic disk part 용량 os boot`)이어야 합니다. 호스트명만 있으면 12필드 검사에서 종료합니다.
  - **13번째 필드 (분류 태그, 선택)**: 12필드 뒤에 공백 없는 한 단어를 덧붙일 수 있습니다(줄마다 선택, 없으면 빈 태그). 예: `… 용량 os boot rhel810(TEST/SR)`. 태그는 **yml 분류용**으로만 쓰이며 검사·치환하지 않습니다(`a|b`, `x,y`, 슬래시, 괄호 등 모든 문자 허용). 같은 사양이라도 태그가 다르면(빈 태그 포함) 다른 yml 로 나뉘고, 같은 태그면 한 yml 에 묶입니다. 12필드 또는 13필드만 허용되며 다른 개수(예: 14필드)는 원격 작업 전에 오류로 중단합니다. 치환(`1.1T`→`1200`, `7T`→`7600`, `test1234`→`offchip`)은 1~12필드에만 적용되고 13번째는 그대로 둡니다. repohost 로 보내는 yml 에는 12필드만 들어갑니다.
  - **태그 붙이는 순서 (N 과 함께)**: 태그는 nodeinfo 결과(12필드)에는 없으므로, 먼저 `Y` 로 한 번 실행해 정렬된 `${user}.txt` 가 만들어지면 `Ctrl+C` 로 중단하고, 그 파일의 줄 끝에 13번째 필드를 직접 붙인 뒤 `N` 으로 다시 실행합니다.

### Step 3: 테스트 실행

```bash
bash test/run_tests.sh
```

모든 케이스가 통과해야 프로덕션 실행 가능합니다.

### Step 4: 실제 실행

```bash
bash 01.AWX_nodeinfo_V2.sh
```

다음 프롬프트들에 응답합니다:

```
awx nodeinfo 사용여부 Y|N : Y        # Y: nodeinfo 수집, N: 기존 ${user}.txt(12필드/msg) 사용
[등록 대상 20개씩 세로 다단 출력]
작업진행여부 (Y|N) : y               # y: 계속 진행, n: 취소
[작업 진행...]
접속 확인(LDAP/LACP) 실행할까요? [Y/n] : n   # (선택, [12]) n: 건너뜀, Enter/Y: 실행
AWX 인벤토리 소스 : su exit : 종료 ls : yaml 파일출력 : su  # su: 02 진입
[02 자동 실행]
옵션이 맞습니까 (Y|N) : y            # 02 옵션 확인표 확인
[인벤토리/DHCP/PXE 등록]
완료
```

## 옵션별 상세 설명

### 01.AWX_nodeinfo_V2.sh 프롬프트 및 메뉴

#### [2] download_txt 프롬프트

```
awx nodeinfo 사용여부 Y|N : Y
```

- **Y**: AWX 노드정보 자동 수집 (awxkit/nodeinfo.sh 호출)
- **N**: 기존 `${user}.txt` 파일 사용 (파일이 있어야 함)

#### [4-1] DNS 점검 (`dns_check`, [Unreleased])

`[4] fix_mac` 다음, `[5]` 대상 출력 전에 `${user}.txt` 의 hostname(4번째)·IP(5번째)가 DNS 와 맞는지 확인합니다. auto_setup 의 신규 설치 양식(Go, `dnscheck.go`)과 **같은 규칙**입니다.

- **기준값**: `/etc/resolv.conf` 의 각 nameserver(최대 3)에 **직접** A 레코드를 묻고 그 답을 기준으로 합니다. `/etc/hosts`·getent 는 쓰지 않습니다. 짧은 이름은 `search`/`domain`/`ndots` 를 glibc·nslookup 과 같은 순서로 붙여 조회합니다.
- **도구**: `dig +short +time=2 +tries=1 @서버` 를 우선, 없으면 `nslookup`, 둘 다 없으면 `DNS 도구 없음 — 점검 생략` 경고만 하고 기존대로 진행합니다.
- **판정**: 일치 / **불일치**(합의된 A 1개 ≠ 등록 IP — 교체 대상) / 판단 불가(서버끼리 답이 다르거나 A 여러 개 — 경고만, 교체 제외) / 미등록(응답한 서버가 모두 NXDOMAIN) / 조회 실패(응답한 서버 없음). 1대라도 A 를 받아야 점검하고, 전부 실패하면 `DNS 조회 불가 — 점검 생략` 한 줄만 출력하고 기존대로 진행합니다.
- **중복 경고**: 불일치 호스트의 등록 IP 가 다른 hostname 의 것으로 보이면 `⚠ 등록IP 1.1.1.1 은 svr0005 의 IP (목록|DNS|PTR)` — 목록 안의 다른 hostname 이 같은 IP / 다른 호스트의 DNS 기준 IP / 그 IP 의 역조회(PTR, 불일치 IP 만 질의).
- **속도**: `xargs -P 32` 병렬, 질의당 2초·재시도 1회. 응답을 한 번도 못 받고 3번 실패한 서버는 이후 질의를 건너뜁니다. 1000대·2코어에서 약 11초.
- **출력과 선택** (불일치가 있을 때)

  ```
  hostname  등록IP   DNS IP   비고
  svr0001   1.1.1.1  1.1.1.2  ⚠ 등록IP 1.1.1.1 은 svr0005 의 IP (DNS)
  a 모두 DNS 로 / n 그대로 / s 하나씩 / q 중단 :
  ```

  `a` 전부 DNS IP 로 교체, `n` 등록값 그대로, `s` 호스트마다 y/N, `q` 중단(exit 0, 로그 `작업 취소 (DNS 점검에서 중단)`). 교체는 `${user}.txt` **5번째 필드만** 바꾸고 LOG 에 `[DNS] svr0001 1.1.1.1 -> 1.1.1.2` 로 남깁니다. 불일치가 없으면 `[DNS] 일치 N대 (미등록 …, 판단 불가 …, 조회 실패 …)` 한 줄이 나옵니다.
- **auto 모드 (`AWX_AUTO=1`)**: stdin 이 `/dev/null` 이므로 질문은 **`/dev/tty`** 로 받습니다. 불일치가 나오면 표를 출력하고 `등록값 그대로 계속 진행할까요? [y/N]` — `y` 면 진행, 그 외이거나 터미널이 없어 물을 수 없으면 **중단**(exit 1)합니다.
- **`AWX_DNS_CHECKED=1`** (auto_setup 신규 설치 양식이 이미 점검·결정한 경우): 표만 출력하고 `[DNS] auto_setup 에서 이미 점검·결정함 … — 등록값 그대로 진행` 후 묻지 않고 진행합니다.
- **테스트 훅**: `AWX_RESOLV_CONF`(기본 `/etc/resolv.conf`), `AWX_TTY`(auto 모드 질문을 읽는 곳, 기본 `/dev/tty`) — 시험용입니다.

#### [5] 등록 대상 다단 출력

호스트명을 20개씩 세로 정렬하고, 가로로 나열합니다.

```
host01 host21 host41
host02 host22 host42
…
총 45대
```

#### [6] 작업진행여부

```
작업진행여부 (Y|N) : y
```

- **y**: 다음 단계(inventory_delete) 진행
- **n**: 작업 취소 후 종료

#### [12] 접속 확인(LDAP/LACP) 실행 여부 ([Unreleased])

[11] git 업로드가 끝나면 `접속 확인(LDAP/LACP) 실행할까요? [Y/n]` 을 묻습니다. 전 호스트에 gossh 로 LDAP 주소·bonding 을 점검하는 단계라 응답 없는 서버가 많으면 오래 걸리므로, 필요 없으면 건너뛸 수 있습니다.

```
접속 확인(LDAP/LACP) 실행할까요? [Y/n] : n
[12] 접속 확인(LDAP/LACP) 건너뜀
```

- **Enter 또는 Y**: 기존과 같이 실행합니다 (`tmp/all_${user}` 생성, LDAP·LACP 출력).
- **n**: gossh 를 한 번도 호출하지 않고 한 줄 안내 후 다음 단계(메뉴 [13])로 넘어갑니다. AI GPU 서버 안내(로컬 `.power_limit_setting.txt`)는 그대로 출력합니다. 이후 단계는 영향이 없습니다.
- **입력 없음(EOF)**: 실행으로 간주합니다.
- **환경변수 `AWX_CHECK=y|n`**: 질문 없이 답합니다 (비대화형 실행·시험용). `AWX_CHECK` 가 우선합니다.
- **auto 모드(`AWX_AUTO=1`)**: 기본은 **건너뜀** (`[12] 접속 확인(LDAP/LACP) 건너뜀 (auto 모드)`). auto 모드에서도 실행하려면 `AWX_CHECK=y` 를 줍니다.

#### [13] 메뉴 명령어

```
AWX 인벤토리 소스 : su exit : 종료 ls : yaml 파일출력 : <명령>
```

| 명령 | 설명 |
|---|---|
| `su` | 02 진입 (yml별 인벤토리 등록) |
| `exit` | 종료 (exit 0) |
| `ls` | 생성된 yml 파일 + boot 옵션 출력 (13번째 분류 태그가 있는 그룹은 `[boot]` 뒤에 태그도 출력) |
| `<파일명>` | yml 파일 내용 출력 (예: `INFRA-A_inventory-1234_3ea.yml`) |
| (Enter) | 무시 (다시 프롬프트) |

### 02.source_dhcp_pxe.sh 옵션

#### 배치 모드 (01에서 자동 호출)

```bash
bash 02.source_dhcp_pxe.sh <user> <yml1>=<opts1> [<yml2>=<opts2> ...]
```

예:

```bash
bash 02.source_dhcp_pxe.sh testuser \
  INFRA-A_inventory-1234_5ea.yml=INFRA-A,RHEL8,UEFI,On-premise \
  INFRA-B_inventory-1234_3ea.yml=INFRA-B,RHEL9,legacy,Cloud
```

#### 옵션 형식: `<yml>=<infra>,<os>,<boot>,<splunk>[,<tag>]` (`<tag>` 는 13번째 필드가 있을 때만 전달되는 선택 값)

| 필드 | 설명 | 예 |
|---|---|---|
| yml | 파일명 (필수) | `INFRA-A_inventory-1234_5ea.yml` |
| infra | 인프라 코드 | `INFRA-A`, `INFRA-B` |
| os | 인자로 받지만 **02 가 무시하고** 아래 "OS 버전 선택"으로 정함 | (아무 값) |
| boot | 부트 방식 | `UEFI`, `legacy`, `BIOS` |
| splunk | Splunk 설치 여부 선택값 | `On-premise`, `Cloud`, `no` |
| tag | (선택) 13번째 필드 분류 태그, 01 이 있을 때만 5번째 콤마 부분으로 전달 | `rhel810(TEST/SR)` |


- **infra 는 소문자로 변환해 전달**합니다(`INFRA-A` → `infra-a`). awxkit 은 conf 의 `*_choices` 와 **대소문자까지 정확히 일치**해야 하고(번호 또는 값 그대로 사용 가능), os/boot/splunk 는 변환하지 않습니다. 확인표에서 `N` 으로 직접 입력한 infra 도 소문자로 변환됩니다.
- **실행 순서**: yml 마다 `invsync` 를 먼저 실행한 뒤 `dhcp` 와 `pxe` 를 **동시에** 실행하고, 둘 다 끝나야 다음 yml 로 넘어갑니다. 동시 실행이라 프롬프트를 받을 수 없어 stdin 을 닫으며(옵션 값이 비면 대화형 대신 오류), 출력은 둘 다 끝난 뒤 `--- dhcp ---`, `--- pxe ---` 순으로 보여 줍니다. 한쪽만 실패해도 다른 쪽은 끝까지 실행됩니다.

#### dhcp 데몬 재시작만 실패한 경우 (02)

dhcp 출력의 실패가 데몬 재시작 하나뿐이면(`Job for dhcpd.service failed`, `systemctl status dhcpd`, `journalctl -xeu dhcpd` 안내) 02 가 DHCP 서버에 ssh 로 접속해 확인합니다. 읽기만 하고 데몬이나 설정은 바꾸지 않습니다.

| 확인 결과 | 동작 |
|---|---|
| 데몬 실행 중 + 대상 MAC 이 설정에 있음 + 등록 뒤에 시작됨 | 묻지 않고 다음 단계로 진행. 요약에 `(dhcp 재시작 실패 → 확인 후 진행)` 표시 |
| 데몬이 꺼져 있음 | `dhcp_wait`(30초) 동안 다시 확인한 뒤 조치를 기다림. `Y` = 다시 확인하고 진행, 여전히 꺼져 있으면 다시 물음. `N` = 실패 |
| 등록이 모자람 / 등록 뒤 재시작 안 됨 / 접속·확인 불가 | 이유를 보여 주고 물음. 다시 확인해도 같으면 `Y` 를 사용자의 확인으로 보고 진행. `N` = 실패 |
| 재시작 말고 다른 실패도 있음 | 확인하지 않고 종전처럼 실패 |

접속할 서버는 AWX 출력의 `fatal: [서버]` 이름입니다. 그 이름으로 ssh 가 안 되면 02 맨 위 `dhcp_server="dhcp01"` 또는 `dhcp_server="infra1:dhcp01 infra2:dhcp02"` 로 지정합니다. MAC 은 `dhcpd.conf` 와 그 안의 `include` 파일에서 찾습니다.

#### 색상 출력터미널에서 실행할 때만 색을 입힙니다(리다이렉트·파이프·`NO_COLOR=1` 이면 꺼짐, `AWX_COLOR=1` 로 강제 가능). 로그(`LOG/${user}.log`)에는 색 코드가 들어가지 않습니다.| 대상 | 색 ||---|---|| 오류 `[X]`, 응답 없음, 메뉴 `exit`, 02 실패 항목 | 빨강 || LDAP 동일 요약의 LDAP 값, 메뉴 `su`, 완료·옵션 확정·02 성공 항목 | 초록 || 경고 `[!]`, 작업진행·재시도·옵션 확인 프롬프트, AI power limit·LACP 안내, LDAP 상이 값 | 노랑 || 타임스탬프, 메뉴 `ls`·yml 파일명, 02 단계 구분선 | 청록 || 등록 대상 총 대수, 작업 리스트, 02 확인표 헤더·요약 | 굵게 |
#### infra 이름 치환 (`infra_alias`)nodeinfo 결과에 등록되지 않은 infra 이름(예: `adjfg`)이 나오면 `infra_alias="adjfg:infra1 foo:infra2"` 처럼 `이름:바꿀infra` 쌍으로 지정합니다(공백/쉼표 구분). 3번째 필드를 msg 파싱 직후, 분할·yml 생성 전에 치환하므로 이후 모든 단계(yml 이름, dhcp/pxe)에 치환된 값이 쓰이며 `[infra 치환] adjfg -> infra1 : N건` 으로 알려 줍니다. 비워 두면 치환하지 않습니다.
#### dhcp / pxe 별 infra 치환 (`02` 상단 변수)dhcp 와 pxe 가 같은 infra 를 다른 이름으로 요구하면(예: dhcp 는 `asdf`, pxe 는 `asdfl`) 02 최상단의 두 변수에 `표시infra:넘길값` 을 적습니다(공백/쉼표 구분, 표시infra 는 확인표에 보이는 소문자 값이며 대소문자 무시).```bashdhcp_infra_alias="infra1:asdf"pxe_infra_alias="infra1:asdfl,infra2:xyz"```적용된 건은 `[infra 치환] pxe -infra infra1 -> asdfl` 로 알려 줍니다. 비워 두면 치환하지 않습니다. 01 의 `infra_alias`(nodeinfo 이름 → 등록 infra, yml 이름까지 반영)와 별개로, 이 값은 dhcp/pxe 호출 인자에만 적용됩니다.
#### 작업 대상 날짜 출력 (`day_print`), LDAP 점검- `day_print="user1,user2"` 처럼 user 를 적어 두면, 해당 user 로 실행할 때 작업 대상을 호스트명 다단 대신 `${user}.txt` 내용으로 출력합니다: `2026-10-02 tmp tmp infra hostname ip mac nic disk part 용량 os boot` (vendor·model 자리는 `tmp tmp`, 앞에 오늘 날짜). 끝에 `총 N대`. 비워 두거나 user 가 없으면 기존 출력입니다.- LDAP 점검은 별도 스크립트 대신 각 서버에서 `cat /etc/openldap/ldap.conf |grep -v '#' |grep -i uri |awk -F= '{print $2}' |awk -F',' '{print $1}'` 결과(와 bonding mode)를 모아 비교합니다. `ldap_check_script` 변수는 없어졌습니다.#### 파티션 표준 확인 (02, 마지막 단계)02 가 끝나면 `${user}.txt` 의 모든 호스트에서 `lsblk -nl -o NAME,TYPE,SIZE,MOUNTPOINT` 를 읽어(gossh) 표준 여부를 보고합니다(정보 출력만, 종료코드에는 영향 없음). 용량은 lsblk 표시값 기준입니다. 실행 전에 `파티션 확인 실행할까요? [Y/n]` 을 묻습니다 (Enter/Y 실행, n 건너뜀 — 한 줄 안내 후 종료, gossh 호출 없음). `AWX_CHECK=y|n` 으로 질문 없이 답할 수 있고, auto 모드(`AWX_AUTO=1`)에서는 기본이 건너뜀이며 `AWX_CHECK=y` 일 때만 실행합니다.| 항목 | 표준 ||---|---|| 구성 | LVM 이 아닌 물리 파티션 || OS 설치 디스크 | `/` 가 있는 디스크가 `sda` 또는 `nvme0n1` || `/boot` 또는 `/boot/efi` | 500M ~ 512M || `/` | 30G || `/var` | 20G || swap | 존재 || `/tmp` | 존재(나머지 용량) |이 외의 마운트·마운트 없는 파티션·LVM 이 있으면 `표준과 다른 파티션이 있습니다` 와 호스트별 사유를 빨강으로 출력하고, 응답 없는 호스트는 별도로 알립니다. 5초가 넘으면 진행 상황(`파티션 확인 중 : 2/3대 완료, ...`)을 보여 주고, 접속은 되는데 답이 없는 서버는 새 결과가 45초(02 맨 위 `part_wait=30` + 남은 서버 50대마다 15초) 동안 없으면 넘어간 뒤 `응답이 없어 넘어간 서버(직접 확인 필요)` 로 이름을 알립니다. `part_wait=0` 이면 끝날 때까지 기다립니다. OS 디스크 이외 디스크의 마운트는 판정 대상이 아닙니다(단 LVM 은 어디에 있든 표준 외).#### OS 번호 변환 (pxe)awxkit 은 `2024`·`2025` 처럼 숫자만 있는 값을 '선택지 번호'로 해석해 `OS 버전 번호가 범위를 벗어났습니다` 오류가 납니다. 02 는 conf(`awxkit/conf/${user}_setting.conf` 또는 `~/.awxkit/`)의 `s4_osver_choices` 에서 해당 값의 순번을 찾아 번호로 넘기고(예: 2025 → 2) `[os 번호 변환]` 으로 알려 줍니다. conf 나 선택지가 없으면 값 그대로 넘깁니다.
#### OS 버전 선택 (02, 옵션 확인표 출력 전)02 는 확인표보다 먼저 OS 버전을 묻습니다. 선택지는 `1) 2024  2) 2025  3) 2026  4) 2026-OPC_MDP  5) 2026-ECAD_TCAD` 입니다.```OS 버전 선택  1) 기본값 (2026-ECAD_TCAD) — 모든 yml 동일  2) yml 별로 직접 선택번호 : 2  1) 2024  2) 2025  3) 2026  4) 2026-OPC_MDP  5) 2026-ECAD_TCAD   (실제로는 한 줄씩 출력)a.yml에 사용할 버전 : 3        → pxe -os 2026b.yml에 사용할 버전 : 4        → pxe -os 2026-OPC_MDP```- 1번: 모든 yml 이 `2026-ECAD_TCAD`. 2번: yml 마다 번호(1~5)를 입력하며, 범위 밖이면 다시 묻습니다.- 01 이 넘기는 nodeinfo 의 os 값은 사용하지 않습니다. 선택값은 conf 의 `s4_osver_choices` 와 **대소문자까지 같아야** 하며(변환 없음), 확인표에서 `N` 으로 한 번 더 고칠 수 있습니다.
#### 전체 yml 갱신 · 최종 수량 · 등록 후 확인- **전체 yml(`_all`) 갱신 (02)**: 그룹 yml 이 **2개 이상**이고 **모두 성공**하면, 마지막에 전체 yml 로 `invsync`(AWX 인벤토리 소스 1단계)만 실행해 인벤토리 호스트를 전체 대상으로 갱신합니다(dhcp/pxe 는 실행하지 않음). yml 이 1개이거나 실패한 yml 이 있으면 생략합니다. 01 이 `--all=<yml>` 인자로 전달합니다.- **최종 수량 (02)**: 성공한 yml 기준으로 `구분 infra OS버전 : N대` 로 합산해 출력합니다. `On-premise`=`HPC`, `Cloud`=`SDS`, 그 외(`no`)는 그대로 표시하며 OS 버전은 위에서 고른 값입니다. 끝에 `합계` 를 출력합니다.- **등록 후 확인 (01 마지막)**: 작업 대상 서버를 붙여넣고(공백/쉼표/| 구분, 빈 줄로 종료, 바로 빈 줄이면 생략) 이번 등록 대상과 비교해 `붙여넣은 대상 서버 N대가 모두 존재함` 또는 `등록 대상에 없는 서버`(exit 1)를 보고합니다. 붙여넣지 않은 등록 대상은 경고로 알려 줍니다.
#### auto_setup 전달 (01 [14-1], 02 성공 직후)
02 가 성공하면 01 은 `${AUTO_SETUP_DIR:-/tmp/auto_setup}/queue/<epoch>_<user>_<pid>.job` 에 작업 파일(`user=`, `time=`, 호스트명 줄들)을 항상 남기고 `auto_setup 전달 : N대` 한 줄만 로그로 출력합니다(프롬프트·옵션 없음). 02 실패(재시도 N → exit 1) 시에는 전달하지 않으며, 디렉터리를 만들 수 없거나 쓰기에 실패하면 경고 한 줄만 출력하고 등록 진행·종료코드에는 영향을 주지 않습니다.

2차: `.job` 에는 호스트 줄 뒤에 그룹 줄이 추가됩니다(그룹 yml 이 2개 이상일 때만) — `yml=<파일명> infra=<> os=<> boot=<> splunk=<> hosts=<h1,h2,…>` 그룹별 한 줄과 전체 yml 의 `all=<파일명>`. 최상단 빈 변수 `auto_setup_host`(os8_mgmt 호스트명, os6_mgmt 등에서 채움)가 채워져 있으면 로컬 queue 대신 `gossh` 로 그 서버의 `${AUTO_SETUP_DIR:-/tmp/auto_setup}/queue/` 에 같은 내용을 원자 전송(원격에서 tmp 후 mv)하고 `auto_setup 전달 : N대 → <host>` 를 출력하며, 실패하면 경고 한 줄만 냅니다. 비어 있으면 기존과 동일합니다.

#### 옵션 확인표 및 수동 수정

```
번호 | yml | infra | os | boot | splunk | 호스트 수
1 | INFRA-A_inventory-1234_5ea.yml | INFRA-A | 2026-ECAD_TCAD | UEFI | On-premise | 5
2 | INFRA-B_inventory-1234_3ea.yml | INFRA-B | 2026-OPC_MDP | legacy | Cloud | 3
옵션이 맞습니까 (Y|N) : n
```

확인표 마지막에 `13번째` 열이 추가되며, 태그가 없는 그룹은 `-` 로 표시합니다. 태그는 dhcp/pxe/invsync 호출에 영향을 주지 않습니다.

**N 선택 시 값 재입력** (Enter = 현재값 유지):

```
[1/2] INFRA-A_inventory-1234_5ea.yml
  infra [INFRA-A] : INFRA-X
  os [2026-ECAD_TCAD] :     (Enter = 현재값 유지)
  boot [UEFI] :
  splunk [On-premise] :
```

### 분할 키 (infra + nic + disk + 용량 + os + boot + splunk + 13번째 태그)

yml 파일은 다음 조합으로 분할됩니다. 같은 조합의 호스트는 같은 파일에 묶입니다.

| 구성 | 예 |
|---|---|
| infra | INFRA-A, INFRA-B |
| nic | eth0, eth1, bond0 |
| disk | sda, nvme0n1 |
| 용량 | 1200, 7600 (nodeinfo 의 1.1T/7T 는 sed 로 치환된 뒤의 값) |
| os | 분할 키에는 포함되나, 02 의 OS 버전은 별도 선택 |
| boot | UEFI, legacy, BIOS |
| splunk | On-premise, Cloud, no |
| 13번째 태그 (선택) | 태그가 다르면(빈 태그 포함) 다른 yml, 같으면 같은 yml. 태그 없는 줄은 빈 값 |

part(9번째 필드)는 분할 키에서 제외됩니다. 13번째 태그는 분할 키에 포함되지만 yml 파일에는 들어가지 않습니다(12필드로 잘라 전송). boot 의 `레거시` 는 `legacy` 로 바꿔 전달합니다. 분할 파일 외에 모든 줄을 담은 전체(`_all`) 파일도 하나 만들어 yml 로 등록·git 업로드하지만, 02 의 등록 대상(DHCP/PXE)에서는 제외됩니다.

### splunk 값 자동 결정 규칙

호스트명 기준:

1. **ev 포함** → `no` (가장 우선)
2. **s 로 시작** → `Cloud`
3. **기타** → `On-premise`

예: `spice01ev02` → `no`, `spice01` → `Cloud`, `node01` → `On-premise`

### 01 최상단 변수 검증 및 자동 종료

작업진행(Y) 직후, 다음 변수들이 비어 있으면 오류 메시지 후 종료합니다:

- `inventory_delete_host`
- `repohost`
- `svr_dir`
- `lacp_comment`

## 자동 모드(AWX_AUTO) · 다른 경로 실행 · 설정 가이드 (0.6.0~)

### 다른 경로에서 실행

01 은 시작할 때 자기 파일 위치로 이동하므로(`readlink -f` 기준) 어느 디렉터리에서 실행해도 `awxkit/`·`LOG/`·02 를 같은 자리에서 찾습니다.

```bash
bash /path/to/awx_script/01.AWX_nodeinfo_V2.sh
```

### auto 모드 (환경변수)

`AWX_AUTO=1` 일 때만 켜집니다. 환경변수가 없으면 기존과 100% 같습니다(질문을 그대로 묻습니다).

| 변수 | 값 | 동작 |
|---|---|---|
| `AWX_AUTO` | `1` | auto 모드 켜기 (다른 값이면 끔) |
| `AWX_AUTO_NODEINFO` | `y` 또는 `n` | 01 의 `awx nodeinfo 사용여부` 에 자동 답변 (`y`·`n` 이 아니면 직접 묻고 노란 경고). **[Unreleased]: `AWX_AUTO` 없이 이 변수만 줘도 이 질문만 자동 답변** (`… (auto_setup)` 표시, 나머지 질문은 그대로 직접 응답 — auto_setup 신규 설치 양식이 프로파일 없이 AWX 를 실행할 때 사용) |
| `AWX_AUTO_OS` | `2024` `2025` `2026` `2026-OPC_MDP` `2026-ECAD_TCAD` `default` | 02 의 `OS 버전 선택` 을 모든 yml 에 적용 (`default` = 02 의 기본값). 선택지에 없으면 auto 를 끄고 직접 묻습니다 |
| `AWX_CHECK` | `y` 또는 `n` | ([Unreleased]) 01 [12] `접속 확인(LDAP/LACP) 실행할까요?` 와 02 `파티션 확인 실행할까요?` 에 자동 답변. `y` 실행, `n` 건너뜀(gossh 호출 없음). 그 외 값이면 질문합니다. **auto 모드에서는 기본이 건너뜀**이고 `AWX_CHECK=y` 일 때만 실행합니다. 이 변수는 `AWX_AUTO` 와 무관하게 동작합니다 |

> **변경 (Unreleased, 2026-11-10)**: auto 모드(`AWX_AUTO=1`)에서 01 [12] 접속 확인과 02 파티션 확인이 **기본으로 건너뛰어집니다**(이전에는 실행). auto_setup 연동 실행에서 두 확인을 돌리려면 `AWX_CHECK=y` 를 함께 주십시오.

자동으로 답하는 질문 (답변은 `값 (auto)` 으로 표시):
- 01: `awx nodeinfo 사용여부` → `AWX_AUTO_NODEINFO`, `작업진행여부` → `Y`, `AWX 인벤토리 소스` → `su`
- 02: `OS 버전 선택` → `AWX_AUTO_OS` (모든 yml), `옵션이 맞습니까` → `Y`

사람이 답하는 질문: user 메뉴, 02 실패 시 재시도. (0.6.1~) 아래 두 변수를 주면 이 둘도 입력 없이 진행합니다 (`AWX_AUTO` 와 무관하게 각각 동작, 없으면 기존과 동일).

| 변수 | 값 | 동작 |
|---|---|---|
| `AWX_USER` | `[A-Za-z0-9._-]+` | user 메뉴·번호 입력을 건너뛰고 이 값을 user 로 사용 (`user : 값 (auto_setup)`). 형식이 틀리면 노란 경고 후 메뉴로 진행 |
| `AWX_DNS_CHECKED` | `1` | ([Unreleased]) auto_setup 양식 생성에서 DNS 점검을 이미 했음 — `[4-1]` 이 표만 출력하고 묻지 않고 진행 (위 「[4-1] DNS 점검」) |
| `AWX_VERIFY_FILE` | 파일 경로 | `등록 후 확인` 의 대상 서버 목록(공백/쉼표/\| 구분)을 stdin 대신 이 파일에서 읽음 (`붙여넣을 목록: auto_setup 에서 입력한 N대`). 없거나 빈 파일이면 stdin 에서 읽음 |

auto_setup TUI `w` 가 user 와 대상 서버 목록을 이 두 변수로 넘기므로, 입력 없이 끝까지 실행됩니다.

```bash
# (auto 모드는 접속 확인·파티션 확인을 기본 건너뜀. 실행하려면 AWX_CHECK=y 추가)
AWX_AUTO=1 AWX_AUTO_NODEINFO=n AWX_AUTO_OS=2025 bash 01.AWX_nodeinfo_V2.sh
# user 와 대상 서버 목록까지 넘기면 stdin 없이 실행 가능
AWX_AUTO=1 AWX_AUTO_NODEINFO=n AWX_AUTO_OS=2025 AWX_USER=hong AWX_VERIFY_FILE=/tmp/targets.txt bash 01.AWX_nodeinfo_V2.sh < /dev/null
```

### 설정 가이드 · 현장 업데이트

```bash
bash setup/setup_guide.sh           # 빈 변수 입력 가이드 (setup/vars.manifest 기준, 생성물이므로 직접 고치지 말 것)
bash setup/update_v0.6.1.sh --dry   # 현장 사본 업데이트 미리보기 (파일 불변, 0.6.0 이전 사본도 한 번에 가능한 누적)
bash setup/update_v0.6.1.sh         # 적용 (현장 값·주석 보존, 신규 변수 없음)
bash setup/update_v0.6.1.sh --undo  # 되돌리기 (가장 최근 백업)

# [Unreleased] DNS 점검([4-1])·AWX_AUTO_NODEINFO 변경 — 01 만 변경, 0.6.1 이상 사본 위 증분, 현장 값·주석 보존
bash setup/update_unreleased_dns.sh --dry    # 미리보기 (파일 불변)
bash setup/update_unreleased_dns.sh          # 적용
bash setup/update_unreleased_dns.sh --undo   # 되돌리기

# [Unreleased] gossh 결과 파일(<목록>_res_off 등 호스트명) 삭제·임시 파일 /tmp/auto_setup/tmp — 01·02 각각, 현장 값·주석 보존
bash setup/update_unreleased_tmp_01.sh --dry   # 01 미리보기 (파일 불변)
bash setup/update_unreleased_tmp_01.sh         # 01 적용
bash setup/update_unreleased_tmp_02.sh         # 02 적용 (--dry·--undo 같음)
```

- `update_unreleased_dns.sh` 는 `vars.manifest` 의 버전을 올리지 않습니다 (`[Unreleased]` 라 버전 번호 없음, 새 변수 없음).

- 업데이트 뒤 설정 변경 확인은 아래 「주의사항 (Disclaimer)」 을 따르십시오.

## 문서별 설명

| 파일 | 설명 |
|---|---|
| `01.AWX_nodeinfo_V2.sh` | 메인 스크립트 — 노드정보 수집, 가공, yml 생성, git 업로드 |
| `02.source_dhcp_pxe.sh` | 보조 스크립트 — yml별 인벤토리/DHCP/PXE 등록 (01 내에서 자동 호출) |
| `test/run_tests.sh` | 테스트 하네스 — 계획서 §9 검증 기준. 01/02 를 실제로 실행하는 목업 E2E(스텁 awxkit/ssh/scp/gossh, DNS 케이스 21~23: 스텁 dig/nslookup + 실제 dig/nslookup), 랩(bash 4.4)에서 실행 — 108건 |
| `test/fake_dns.py` | 가짜 DNS 서버(UDP, 127.0.0.1) — 실제 `dig`/`nslookup` 출력을 01 이 해석하는지 확인하는 케이스 23 용. **랩·CI 전용**이라 운영 서버에는 배치하지 않음 (python3 필요) |
| `setup/update_unreleased_dns.sh` | [Unreleased] DNS 점검·`AWX_AUTO_NODEINFO` 업데이트 (01 만, 0.6.1 위 증분, 생성 스크립트) |
| `setup/update_unreleased_tmp_01.sh` · `_02.sh` | [Unreleased] gossh 결과 파일 삭제·임시 파일 위치 업데이트 (01·02 각각, 0.6.1 이상 위 증분, 생성 스크립트) |
| `계획서.md` | 설계 근거와 결정 사항(§8) |
| `.github/workflows/ci.yml` | 단독 브랜치용 CI (bash -n / shellcheck / 테스트) |
| `README.md` | 이 파일 — 설치, 사용, 옵션 가이드 |
| `CHANGELOG.md` | 변경 이력 |
| `ARCHITECTURE.md` | 함수 및 단계 매핑, 수정 가이드 |
| `WORKFLOW.md` | 실행 흐름도 (텍스트 mermaid) |
| `workflow.svg` | 실행 흐름도 (SVG 이미지) |
| `PR_CHECKLIST.md` | 풀리퀘스트 검증 항목 |
| `사용법.txt` | 명령어 중심 빠른 참고 |

## 전역 명령어로 사용하기 (선택)

01 은 `awxkit/`, `LOG/`, `tmp/`, `${user}.txt` 를 **현재 디렉터리 기준**으로 사용하므로 심볼릭 링크로 PATH 에 넣으면 동작하지 않습니다. 배치 디렉터리로 이동해 실행하는 alias 를 쓰십시오.

```bash
# ~/.bashrc
alias awx-nodeinfo='cd /path/to/awx_script && bash 01.AWX_nodeinfo_V2.sh'
```

## 주의사항 (Disclaimer)

본 로그 분석 관련 스크립트 및 툴은 **100% 신뢰하기보다는 참고용(보조 도구)으로 사용하는 것을 권장합니다.**

**설정 변경 후 반드시 다음을 확인하세요:**

1. 설정 변경 스크립트이므로, 설정 변경 후 랜덤한 서버 몇 대를 선택하여 **실제로 변경되었는지 확인**하세요.
2. `inventory_delete` 는 원격 호스트에서 호스트 레코드를 삭제하는 기능입니다. **'작업진행 Y' 이후에만 실행되며, 삭제는 되돌릴 수 없으므로 신중하게 진행하세요.**
3. 테스트 값은 스크립트 본체에 들어 있지 않으며, `test/` 하네스가 스크래치 복사본에만 sed 로 주입합니다.

### 알려진 한계 및 위험

| 항목 | 설명 | 대응 |
|---|---|---|
| custom_inventory.sh 덮어쓰기 | 같은 초에 같은 infra 그룹이 생성되면 덮어쓸 수 있음 | `sleep 1` 로 완화, 전후 비교로 검출 |
| infra/os 문자열 불일치 | AWX survey 선택지와 다르면 dhcp/pxe 오류 | 02 확인표에서 수동 수정 |
| gossh 색상/진행률 꺼짐 | tee 로깅으로 인해 stdout이 TTY가 아님 | 결과 영향 없음 |
| sed 7T 부작용 | `sed 's/7T/7600/g'` 는 17T도 변경 | 원문 유지 결정 |

## 버전 및 태그

```bash
# 버전 태그 지정 예
git tag -a awx-script-v0.1.0 -m "Initial 01/02 scripts and documentation (CHANGELOG 2026-10-02)"
git push origin awx-script-v0.1.0

# 향후 버전
git tag -a awx-script-v0.2.0 -m "..."
```

태그 규칙: `awx-script-v<major>.<minor>.<patch>`
