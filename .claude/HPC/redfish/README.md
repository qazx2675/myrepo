# redfish — BMC BIOS 표준값 점검·설정 도구 (biostool)

관리망 BMC 에 **Redfish** 로 접속해 서버의 BIOS 설정이 표준값(프로파일)과 같은지 **점검**하고, 사람이 승인(Y)한 항목만 BIOS **Pending** 으로 **설정**하는 도구입니다. Go(실제 작업) + bash(실행 편의) 한 쌍으로 만들어져 있고, Go 는 표준 라이브러리와 SSH 접속용 `golang.org/x/crypto`(`vendor/` 에 포함, 인터넷 없이 빌드)만 씁니다.

- 대상: Dell(iDRAC), HPE(iLO), Lenovo(XCC), Cisco(CIMC), Supermicro. 점검은 5개 벤더 모두, **설정(쓰기)은 Dell·HPE·Lenovo·Supermicro 와 표준 수정 경로를 주는 조립 서버이고(2.0절 표) 모델을 지정한 `verified=Y` 행에만** 합니다.
- **재부팅은 하지 않습니다.** 설정은 BMC 의 Pending(다음 재부팅 때 반영)까지입니다. OS 설치 같은 정상 재부팅에서 반영됩니다.
- 수천 대를 한 번에 처리합니다(동시 접속 기본 100). 일시 오류는 자동 재시도하고, 실패 목록(`retry.txt`)만 다시 돌릴 수 있습니다.
- BMC 에 남기는 흔적을 줄이려고 호스트당 **로그인 1회**, 허용목록 밖 호출(로그 조회·ClearLog·Reset 등)은 **전송 전에 코드가 차단**합니다.
- **`bash bios.sh` 하나로** 대상 입력 → 프로파일 점검 → (선택) BIOS 전체비교 → (선택) 수정까지 터미널 화면(TUI)에서 진행합니다. 호스트당 1회 접속으로 프로파일 결과와 전체비교를 함께 얻고, 결과는 색상 줄과 CSV 로 봅니다(2.0절). auto_setup 같은 자동화는 `bash bios.sh -auto <user> targets.txt` 로 점검만 합니다.
- **Cisco 장비는 XML API 로 점검합니다(`bios.sh` 혼합 대상, 옛 방식 `bios_check.sh`·`all_bios_check.sh` 도 같은 분류).** hostname 이 `bios.conf` 의 `xml_host_prefix`(기본 `c`)로 시작하는 대상과 `-user-xml` 목록은 Cisco UCSM/CIMC XML API 로 읽고(읽기 전용: `aaaLogin`·`configResolveClass`·`aaaLogout`), 나머지는 Redfish 로 점검합니다. XML 대상은 프로파일 점검만 하고 전체비교·설정에서는 빠집니다(옛 방식 점검은 XML 의 FAIL 을 `[설정 불가]` 에 사유와 함께 보이고, `all_bios_check.sh` 는 로그인만 확인해 `XML_READONLY` 로 비교에서 뺍니다. XML 로그인 전에 실패하면 Redfish 로 1번 다시). 2.0절 “Cisco(XML) 혼합 대상”.
- 사전조사(`xml.sh`)로 처음 만나는 모델의 속성 이름을 확인하고, 모델별 BIOS 전체 비교(`all_bios_check.sh`)도 할 수 있습니다.
- 공용(1순위) 계정이 없는 BMC 는 벤더 admin(rf.conf, 2순위)으로 접속해 **계정을 만들 수 있고**(별도 툴 `auth_info` 가 실행. `bash bios.sh account`, 점검 끝 질문, 기본 Y — 권한이 다른 두 번째 계정 `user2` 도 함께), 공용 계정의 **비밀번호를 바꿀 수도 있습니다**(`bash bios.sh passwd`). 2.12절.
- `bash bios.sh <명령>` 하나로 모든 기능(profile·trs·trs-cisco·dump·export·ucsm·check·allcheck·encrypt·rf-conf·korean·update)을 실행합니다. 계정 명령(account·access·fix·passwd)은 `auth_info` 로 이어집니다. 2.0절 "두 툴의 역할".

> **현재 상태(v0.1.0): 실제 BMC 에 접속해 본 적이 없습니다.** 모든 검증은 합성 데이터로 만든 mock BMC 와 `-from-dump` 로만 했습니다. 같은 이유로 Cisco UCSM 점검(`ucsm_check.sh`, 2.9절)도 실제 UCSM 에 접속해 보지 않았습니다. 모델을 처음 만날 때의 절차와 사람이 확인할 항목은 [FIRST_RUN.md](FIRST_RUN.md) 에 모았습니다. 반드시 먼저 읽으십시오.

관련 문서: [ARCHITECTURE.md](ARCHITECTURE.md)(파일별 역할·수정 가이드) · [WORKFLOW.md](WORKFLOW.md)(작업 흐름도) · [FIRST_RUN.md](FIRST_RUN.md)(첫 실장비 절차) · [PR_CHECKLIST.md](PR_CHECKLIST.md) · [CHANGELOG.md](CHANGELOG.md) · [사용법.txt](사용법.txt)(명령만 모은 목록) · [계획서.md](계획서.md)(설계·결정 이력)

---

## 1. 빌드 및 설치 방법

### 1.1 폐쇄망에서 받기 (Go 없이 바로 사용)

저장소를 통째로 내려받으면(`git clone` 또는 웹에서 ZIP 다운로드 후 압축 해제) **빌드가 끝난 바이너리가 이미 `bin/` 에 들어 있어** Go 를 설치하지 않고 바로 쓸 수 있습니다.

```bash
git clone <저장소 주소>           # 폐쇄망이면 ZIP 을 옮겨 압축 해제
cd <저장소>/.claude/HPC/redfish
chmod +x bin/biostool bin/biostool_os6 *.sh    # 실행 권한이 없을 때 (없어도 아래 `bash x.sh` 형태로 실행 가능)
```

| 파일 | 대상 | 비고 |
|---|---|---|
| `bin/biostool` | RHEL8 등 커널 3.x 이상 | 정적 링크(CGO 없음). Go 1.26.5 로 빌드(v0.2.0 후보, sha256 은 CHANGELOG 참고) |
| `bin/biostool_os6` | **RHEL6**(커널 2.6.32) | 정적 링크. **Go 1.20.x** 로 빌드(RHEL6 커널에서는 Go 1.24 이상 바이너리가 동작하지 않음). **RHEL6 에서는 빌드하지 않고 이 파일을 그대로 씁니다.** `setup.sh` 는 os8 만 만들고, RHEL6 용은 저장소에 빌드 완료 상태로 커밋되어 있습니다 |

`bios.sh`·`bios_check.sh`·`xml.sh`·`all_bios_check.sh`·`bios_export.sh`·`encrypt.sh` 는 `uname -r` 의 커널 메이저 버전이 3 미만이면 `bin/biostool_os6`, 아니면 `bin/biostool` 을 **자동 선택**합니다(선택한 바이너리에 실행 권한이 없으면 `chmod +x` 를 시도합니다). 바이너리가 없고 `go` 도 없으면 안내 후 종료합니다(종료코드 2). 스크립트는 RHEL6 의 bash 4.1 에서도 돌아가도록 썼습니다.

> 스크립트에 실행 권한이 없어도 **`bash bios_check.sh` 처럼 `bash` 를 앞에 붙이면** 됩니다. 이 문서의 명령은 모두 그 형태입니다.

### 1.2 소스에서 빌드 (Go 가 있는 PC·랩)

| 방법 | 설명 |
|---|---|
| `bash setup.sh` | Go 가 있는 **랩·PC 전용**. `GOPROXY=off`, 인터넷 접속 시도 없음. os8 용 `bin/biostool` 만 만듭니다. go 가 없으면 안내 후 종료코드 2. **회사 폐쇄망(Go 없음)과 RHEL6 에서는 실행하지 않습니다** |
| `bash build.sh` | os8 용 `bin/biostool` (`setup.sh` 와 같은 결과) |
| `bash build_os6.sh` | **관리자용.** 소스를 고친 뒤 RHEL6 용 `bin/biostool_os6` 를 **다시 만들 때만** 사용합니다(`/opt/go1.20/bin` 의 Go 1.20.x 필요). 일반 사용자는 실행하지 않고 커밋된 파일을 씁니다 |
| `go vet ./... && go test ./...` | 정적 분석 + 전체 테스트(약 10초). 실제 BMC 에는 접속하지 않습니다 |

```bash
bash setup.sh          # (Go 가 있는 랩·PC 에서만) os8 바이너리 bin/biostool 생성
bash build_os6.sh      # (관리자가 소스를 고쳤을 때만) RHEL6 바이너리 bin/biostool_os6 재생성, Go 1.20.x 필요
```

**외부 패키지는 `vendor/` 에 있습니다.** `-J`(다른 서버를 거쳐 접속)가 쓰는 `golang.org/x/crypto` 와 거기에 딸린 `golang.org/x/sys` 뿐이고, 커밋되어 있어 `setup.sh` 는 인터넷에 접속하지 않습니다. 버전을 바꾸면 `go mod vendor` 로 다시 만들어 함께 커밋합니다. 두 패키지 모두 Go 1.20 에서 빌드됩니다.

**소스를 고쳤다면** 바이너리도 다시 빌드해 **두 파일(`bin/biostool`, `bin/biostool_os6`)을 함께 커밋**해야 합니다(mock 서버를 고쳤다면 `bin/mockbmc`, `bin/mockbmc_os6` 도, UCSM mock 을 고쳤다면 `bin/mockucsm`, `bin/mockucsm_os6` 도). 회사 환경에는 Go 가 없어 저장소의 바이너리가 곧 배포본입니다([PR_CHECKLIST.md](PR_CHECKLIST.md)).

### 1.3 처음 한 번 준비할 것

```bash
cp bios.conf.example bios.conf       # user= 에 BMC 계정 ID 입력 (나머지는 기본값으로 시작)
bash encrypt.sh                      # BMC 비밀번호 입력(2회) → pass.enc + key.bin 생성 (권한 600)
cp user.txt.example user.txt         # 점검할 대상을 한 줄에 하나씩
cp diff.txt.example diff.txt         # (all_bios_check.sh 를 쓸 때) 정상 설정값을 가진 기준 호스트
cp ignore_attrs.txt.example ignore_attrs.txt   # (선택) 비교에서 뺄 속성
mkdir -p refs                        # (선택) 전체비교 기준으로 고를 JSON 폴더 (bios_export.sh 결과를 복사해 둠, bios.conf 의 refs_dir)
```

`bash bios.sh` 로 쓸 때는 대상을 TUI 화면에서 직접 입력(붙여넣기)해도 되므로 `user.txt` 가 꼭 필요하지는 않습니다(`-plain`·`-user` 를 줄 때만 필요). `bios.conf` 에는 점검에서 뺄 속성(`exclude_attrs`), 전체비교 차이를 수정 대상에 넣을지(`allcheck_set`), 절대 바꾸지 않을 속성 추가(`protect_attrs`), 기준 JSON 폴더(`refs_dir`), 비대화형 기본 프로파일(`auto_profile`) 키가 있습니다(3.3절).

- **BMC 비밀번호는 평문으로 디스크·명령행·로그에 남지 않습니다.** `encrypt.sh` 가 화면에 보이지 않게 두 번 입력받아 파이프(표준입력)로만 넘기고, AES-256-GCM 으로 암호화한 `pass.enc` 와 키 `key.bin` 으로 나눠 보관합니다. 둘은 짝이므로 함께 보관하고 **git 에 올리지 마십시오**.
- `user.txt` 한 줄에 대상 하나: `IP` / `hostname-m` / `hostname`(+ 선택적으로 `:포트`). `hostname` 은 `/etc/hosts` 에서 `hostname-m` 의 IP 를, `hostname-m` 은 그 이름의 IP 를 찾습니다(`/etc/hosts` 형식은 `IP  hostname-m`, 한 줄에 별칭이 여럿이어도 됨). 빈 줄·`#` 주석은 무시하고 중복은 한 번만 처리합니다. `hostname` 뒤에 공백/탭 + 한 단어를 적으면 BIOS 점검·비교에서는 호스트 태그(2.0절 “호스트 태그”), 계정 생성·확인과 `auth_info` 에서는 화면에 보이는 hostname 입니다(서버는 관리 IP 로 구분하므로 같은 값이어도 합치지 않음).
- `bios.conf`, `pass.enc`, `key.bin`, `user.txt`, `diff.txt`, `ignore_attrs.txt`, `results/`, `dumps/` 는 실제 호스트 이름·계정 정보가 들어가므로 `.gitignore` 로 커밋이 막혀 있습니다(예시 파일 `*.example` 만 저장소에 있습니다).

### 1.4 새 버전으로 업데이트 — `update.sh`

설치 폴더는 `/root/server_vm_python/redhfish/V2` 로 고정입니다(`update.sh` 맨 위 `TARGET`). 새 버전 ZIP 을 `/tmp` 에 두고 설치 폴더에서 실행합니다.

```bash
cd /root/server_vm_python/redhfish/V2
bash update.sh                      # /tmp 의 가장 최근 redfish ZIP 사용 (lib.sh+bios_check.sh 가 든 것만, 다른 ZIP 은 건너뜀. ZIP 경로나 압축 푼 폴더를 인자로 줘도 됨)
```

| 항목 | 처리 |
|---|---|
| `bios.conf` `pass.enc` `pass2.enc` `rf.enc` `rf.conf` `key.bin` `user.txt` `diff.txt` `ignore_attrs.txt` `refs/` `results/` `dumps/` `state/` `run_history.txt` | **그대로 둠** (현장에서만 만드는 파일) |
| `profiles/` | 파일별: 현장에서 고치지 않은 파일은 새 버전으로 교체, 새 파일은 추가. 고친 파일(`verified=Y` 등)은 그대로 두고 새 버전을 `<이름>.new` 로 둠(`*.tsv` 가 아니라 읽히지 않음) → `diff profiles/VM.tsv profiles/VM.tsv.new` 로 비교해 필요한 줄만 옮김. 첫 업데이트는 기록(`.update_profiles.sha`)이 없어 새 버전과 다르면 모두 고친 파일로 봄 |
| 그 밖의 항목 (bin/, 스크립트, 문서, cmd/ …) | 새 버전으로 교체 |
| 새 버전에 없는 기존 항목 | 지우지 않고 목록만 보여 줌 |

- ZIP 안에서 `lib.sh` 와 `bios_check.sh` 가 함께 있는 폴더를 찾으므로, 저장소 전체 ZIP(`<저장소>-<브랜치>.zip`)이든 redfish 폴더만 묶은 ZIP 이든 됩니다. 못 찾으면 아무것도 바꾸지 않고 끝납니다.
- 바꾸기 전에 `results/`·`dumps/` 를 뺀 설치 폴더 전체를 `/root/server_vm_python/redhfish/backup/V2_<일시>.tgz` 로 백업합니다. 되돌리려면 설치 폴더를 지우고 `tar xzf <백업> -C /root/server_vm_python/redhfish` 로 풉니다.
- 터미널이면 버전(CHANGELOG 첫 제목)을 보여 주고 `[Y/n]` 을 묻습니다. 끝나면 `bios.conf` 에 없는 새 설정 키를 알려 줍니다(없으면 기본값으로 동작).

### 1.5 접속 장애(403 등) 트러블슈팅 — `trs.sh`

특정 장비(예: Lenovo SR630 V2)에서 403 이 나면 `user.txt` 에 BMC 관리망 IP 를 넣고 실행합니다. 설정 변경 없이 읽기만 합니다.

```bash
bash trs.sh                                   # user.txt 의 IP 를 진단
bash trs.sh -targets 10.1.2.3                 # IP 직접 지정 (쉼표·공백으로 여러 개, ip:포트 가능)
bash trs.sh -targets 10.1.2.3 -path /redfish/v1/Systems/1/Bios/Settings   # 추가로 GET 해 볼 경로
```

| 단계 | 하는 일 | 알 수 있는 것 |
|---|---|---|
| 1 네트워크 | TCP 443 연결, TLS 버전·암호·인증서 | 방화벽/라우팅, TLS 정책, 인증서 만료 |
| 2 비인증 ServiceRoot | `GET /redfish/v1/` — 403 이면 User-Agent·Accept·OData-Version·슬래시 변형 비교 | IP 접근 제한인지, 요청 헤더에 반응하는 필터인지 |
| 3 인증 | Basic 1회 + 세션 생성 1회 (401 이면 즉시 중단, 인증 실패 시 rf.conf 2순위 계정 1회 비교) | 계정/비밀번호, Basic 만 막힌 경우, 1순위 계정 문제 |
| 4 인증 후 읽기 | Systems·Bios·Managers·NetworkProtocol·SessionService·내 계정(Role/Locked/PasswordChangeRequired) | 어떤 경로만 403 인지, 서비스 비활성, 계정 상태 |
| 5 변형 비교 | 4xx(403·405·406·415 등)가 난 경로를 헤더·인증 방식·슬래시를 바꿔 재요청 (405 는 OPTIONS Allow, 세션 생성 4xx 는 Content-Type 등 변형 후 성공하면 이어 사용) | 요청 모양 때문인지 권한 때문인지 |
| 진단 | 위 결과로 원인 후보를 우선순위로 출력 (`trsDiagnose`). 본 모든 4xx 는 코드별 설명(`trs4xx` 표, 400~451)과 해당 경로를 함께 출력 | |

- 응답의 **상태 코드·주요 헤더·Redfish 오류 MessageId/Message/조치** 를 그대로 출력하고 `results/<일시>_trs/<호스트>.txt` 에 저장합니다. 비밀번호·토큰은 싣지 않습니다.
- 보내는 요청은 GET/HEAD/OPTIONS 와 이번 실행이 만든 세션의 생성·삭제뿐입니다(로그/Actions 경로 제외, PATCH·계정 변경 없음).
- 이 결과를 그대로 전달하면 확인된 원인에 맞춰 도구의 요청 방식·로직을 고칠 수 있습니다.

### 1.6 Cisco 조사 장애(UNSUPPORTED·XML 실패) 진단 — `trs_cisco.sh`

Cisco 장비(예: UCSX-210C-M7)가 `bios.sh` 에서 vendor·모델·BIOS 버전은 나오는데 attr 이 비고 비고가 `UNSUPPORTED [XML 실패 → Redfish]` 로 나올 때 씁니다. 설정 변경 없이 읽기만 합니다.

```bash
bash trs_cisco.sh                              # user.txt 의 Cisco BMC 주소를 진단
bash trs_cisco.sh -targets 10.1.2.3            # 주소 직접 지정 (hosts 의 이름-m 도 가능)
bash trs_cisco.sh -targets c101-m -profile VM  # 프로파일 # [xml] 구역 클래스까지 XML 로 확인
bash bios.sh trs-cisco -targets 10.1.2.3       # 같은 기능 (bios.sh 하위 명령)
```

`bios.sh` 는 Cisco 를 **XML API(UCSM/CIMC)로 먼저** 읽고, 로그인 전에 실패하면 **Redfish 로 한 번 더** 읽습니다(비고 `XML 실패 → Redfish`). Redfish 에서 System 에 Bios 리소스가 없거나 속성이 비면 `UNSUPPORTED` 입니다. 이 명령은 두 경로를 모두 보고 원인을 종합합니다.

| 단계 | 하는 일 | 알 수 있는 것 |
|---|---|---|
| 0 분류 | 이 대상이 이름/IP 중 무엇이라 bios.sh 가 XML·Redfish 중 어디로 보내는지 | XML 을 시도하는 대상인지 |
| 1~3 | 네트워크·ServiceRoot·인증 (trs 와 같음, Basic 1회+세션 1회) | 접속·계정 문제 |
| 4 Cisco Redfish 구조 | System(제조사·모델·SKU·**Bios 링크 유무**·Oem 항목·링크 목록), Bios 후보 경로, Chassis·Manager(CIMC 버전), Registries·펌웨어 목록의 BIOS 항목, System 아래·Oem 하위 리소스를 최대 60건·깊이 3 으로 따라가며 BIOS 속성을 가진 리소스 찾기 | Redfish 에 BIOS 설정이 있는지, 있다면 어느 경로인지 |
| 6 재현 | 실제 도구(Client)와 같은 방식의 시스템 판별·Bios 조회 | bios.sh 와 같은 결과인지 |
| 7 XML API | `GET /` → 쿠키 없는 확인 요청 1회(XML API 가 있는지만) → **있을 때만** aaaLogin 1회 + 서버(computeBlade·computeRackUnit)·서비스 프로파일 조회 + 프로파일 `# [xml]` 클래스 조회 | 이 주소가 UCSM/CIMC XML API 인지, 로그인 거부인지, 서버 이름이 맞는지 |
| 진단 | 원인 후보를 우선순위로 출력 (`ciscoDiagnose`) | |

- XML API 가 없는 주소(404·웹 페이지 등)에는 **비밀번호를 보내지 않습니다**. Redfish 에서 401 이 난 계정으로는 XML 로그인도 하지 않습니다(계정 잠금 방지).
- 결과는 화면과 `results/<일시>_trs_cisco/<호스트>.txt` 에 저장됩니다(비밀번호·토큰 없음). 이 결과를 그대로 전달하면 확인된 원인에 맞춰 도구를 고칩니다.
- 독립 배포본은 `trs-standalone` 브랜치의 `cisco/` 폴더(`cisco/trs.sh`)입니다.

---

## 2. 사용 방법

### 2.0 통합 진입점 — `bios.sh` (TUI, 권장)

점검·전체비교·수정을 한 명령으로 합친 기본 진입점입니다. 아래 2.1~2.4절의 옛 래퍼(`bios_check.sh`·`all_bios_check.sh`)는 그대로 쓸 수 있고, 터미널에서 옛 전용 옵션 없이 실행하면 이 흐름으로 넘어옵니다. 흐름도는 [WORKFLOW.md](WORKFLOW.md) 7번([workflow_bios.svg](workflow_bios.svg)), 자동화용은 8번([workflow_auto.svg](workflow_auto.svg))입니다.

```bash
bash bios.sh                                  # (터미널) TUI: 대상 입력 → 프로파일 선택 → 점검 → 전체비교 → 수정
bash bios.sh -profile VM -user user.txt       # 프로파일·대상 파일을 미리 지정 (화면에서 묻지 않음)
bash bios.sh -plain -profile VM               # TUI 없이 색 없는 평문 출력 (읽기 전용, 설정 질문 없음)
bash bios.sh -profile VM -user user.txt -user-xml user_xml.txt  # Redfish 대상 + Cisco(XML) 대상 혼합 (IP 형태 Cisco 는 -user-xml)
bash bios.sh -plain -profile VM -ref <비교서버> # 평문 + 비교서버와 BIOS 전체 값 비교
bash bios.sh -auto-check <user> targets.txt   # 비대화형 점검만 → 호출한 폴더에 check.res_<user>
bash bios.sh -auto       <user> targets.txt   # 위와 같음 + check.res_<user>_postapply (auto_setup 용)
```

![bios.sh 흐름도](workflow_bios.svg)

**진행 순서 (TUI)**

1. **대상 입력** — 대상 파일을 지정하거나 hostname / hostname-m / IP 를 붙여넣습니다(한 줄에 `hostname` 또는 `hostname 태그`, 쉼표도 구분, Ctrl+D 완료, Ctrl+X 취소). 엑셀에서 `IP<Tab>태그` 를 복사해 붙여넣어도 Tab 은 공백으로 들어가 화면이 바뀌지 않고 태그가 유지됩니다(3칸 이상인 줄은 안내 후 다시 입력). `-user` 를 주면 묻지 않습니다(대상을 옵션으로 줬으면 돌아갈 대상 입력 단계도 없습니다). 대상에 IP 가 있으면 이어서 **Cisco(XML) 대상**을 따로 묻습니다(파일 지정 또는 붙여넣기, 비워 두면 없음. `-user-xml` 을 주면 묻지 않음). hostname 은 접두어로 자동 분류되므로 묻지 않습니다.
2. **프로파일 선택** — `profiles/*.tsv` 중에서 고릅니다(`-profile` 로 지정하면 생략).
3. **접속·조회** — 호스트당 **로그인 1회**로 BIOS 전체 속성을 한 번에 읽어, 프로파일 판정과 전체비교에 함께 씁니다(전체비교 때 대상에 다시 접속하지 않음). 진행 상황이 한 줄로 갱신됩니다.
4. **결과 화면 `[프로파일 점검]`** — 프로파일에 등록된 항목의 결과를 색상 줄로 보여 줍니다. 맨 위에 화면 탭 `[프로파일 점검] [전체 설정 비교]` 가 있고 `Tab` 으로 오갑니다.
5. **`[전체 설정 비교]`** — 처음 `Tab` 으로 넘어가면 기준을 고르고(아래 “전체비교 기준”, `-ref`/`-ref-json`/`-diff` 를 줬으면 묻지 않음) 비교 결과를 이 화면에 보여 줍니다. `-ref`/`-ref-json`/`-diff` 를 줬으면 `Tab` 을 기다리지 않고 **수집 직후 바로 전체 비교까지** 해 두며(첫 화면은 그대로 `[프로파일 점검]`) 비교에 실패하거나 취소해도 안내만 남기고 다음 `Tab` 에 다시 시도합니다. 그다음부터 `Tab` 은 두 결과를 자유롭게 오가며 화면마다 벤더·그룹·필터·스크롤 위치를 따로 기억합니다. 이 화면에서 `r` 을 누르면 기준을 다시 골라 비교합니다. 기준 메뉴의 **순서**는 `1. 대표서버 자동 지정 (태그·모델별 1대)` → `2. 비교서버 hostname 입력` → `3…. refs 폴더의 JSON 파일들` → 마지막 `diff.txt (모델별 기준)` 입니다. 1번은 이미 읽은 값에서 묶음(태그+모델)마다 대표 1대를 자동으로 고르며(접속을 더 하지 않음), 비교 직후 안내 줄에 대표가 나오고 전체 목록은 결과 폴더 `compare_refs.tsv` 에 남습니다. 대표가 마음에 들지 않으면 **`c`** 로 묶음별 대표를 다시 고릅니다.
6. **수정** — 벤더 줄에서 `q` 를 두 번 누르거나(설정할 항목이 있을 때) `e`(어디서든)를 누르면 수정 단계입니다. 먼저 **차이 항목 전부**를 호스트별로 `현재값 -> 변경값 (수정대상)` / `현재값 -> 변경값 (수정제외: 사유)` 로 보이고 **“위 수정대상을 적용할까요?”** 를 묻습니다. y 이고 수정제외 항목이 있으면 그 항목만 “아래 항목은 변경하지 않습니다” 로 다시 보이며 **“수정제외 항목을 확인했습니다. 진행할까요?”** 를 한 번 더 묻습니다. 남의 Pending 이 있으면 포함 여부를 묻고(아래 “수정 규칙”), 모두 통과해야 Pending 까지만 설정합니다(프로파일 + 전체비교를 했으면 그 difference 까지). 재부팅은 하지 않습니다. 첫 두 질문에서 `n`·`Esc`·`Ctrl+X` 면 **아무것도 쓰지 않고** 결과 화면으로 돌아옵니다. `-profile`·`-user`·`-ref` 등 옵션으로 미리 지정해도 이 확인은 항상 묻습니다. `e` 를 누르면 먼저 수정 방법 3종 — **“1. 대표서버 기준으로 맞추기”** / **“2. 점검 결과 기준 수정”**(위 내용) / **“3. BIOS 값 직접 입력”** — 중 하나를 고릅니다. **대표서버 기준으로 맞추기**는 `[전체 설정 비교]` 의 묶음(태그·모델)마다 대표와 **값이 다른 속성**만 체크 목록으로 보여 주고(처음에는 모두 해제), 체크한 속성만 같은 확인 질문을 거쳐 같은 쓰기 경로로 적용합니다. 대표에만 있고 대상에 없는 속성은 억지로 넣지 않고 `[-] (제외: 대표서버에만 있음…)` 로 사유와 함께 제외하며, 보호 속성·고유값은 목록에서 고를 수 없습니다. `allcheck_set` 과 상관없이 동작하며(메뉴 선택 · 체크 · 확인 질문이 동의), 적용 뒤에는 `r` 로 다시 비교해야 합니다. 직접 입력은 프로파일과 관계없이 `<Redfish 속성 이름><공백 또는 탭><설정값>` 을 한 줄에 하나씩 붙여 넣고 Ctrl+D 로 끝내면, 점검한 Redfish 호스트마다 **이미 같은 값·없는 속성(미지원)·보호 속성·맞지 않는 값** 인 항목(남는 항목이 없으면 그 호스트)만 건너뛰고 나머지를 미리보기 → 확인 뒤 같은 방식으로 설정합니다(허용값·ReadOnly 는 적용 때 레지스트리로 다시 확인). 어느 쪽이든 **설정을 보낸 호스트만 자동으로 다시 점검**해 결과 화면에 바꿔 끼우고(`results/<일시>/recheck/<일시>/`), 재점검 뒤에는 다시 `e` 로 수정할 수 있습니다.
7. **요약** — TUI 를 닫고 OK / difference / N/A / 오류 건수, 결과 폴더, CSV 목록, 설정 결과를 출력합니다.
8. **계정 생성 질문** — 1순위 계정(`bios.conf` user)이 거부되어 2순위(`rf.conf`) 계정으로 점검한 호스트가 있으면 요약 뒤에 `계정을 만들까요? [… ] [Y/n]` 을 묻습니다(빈 입력 = Y, 터미널 입력일 때만). `bash bios.sh -user2` 로 실행했고 `bios.conf` 에 `user2` 가 있으면 같은 호스트에 두 번째 계정도 확인·생성합니다(기본은 user1 만, 2026-12-21). `-plain` 도 결과 뒤에 같은 질문을 하고, `-auto`/`-auto-check` 는 묻지 않습니다. 질문 전에 생성 대상을 `results/<일시>/account_targets.txt`, 1순위 인증 실패 + `rf.conf` 계정도 없거나 거부되어 **만들 수 없는** 호스트(`AUTH_FAIL`)를 `account_unfixable.txt` 로 따로 남기고(호스트 이름·IP 만, 0600), Y 로 만든 뒤에는 **1순위 계정을 만든 호스트만** 1순위 계정으로 자동 재점검해 원래 결과와 합쳐 보여 줍니다(`results/<일시>/recheck/<일시>/`). 1순위·2순위 계정이 모두 거부된 **AUTH_FAIL** 호스트는 목록을 보인 뒤 관리자 ID·비밀번호(숨김 입력, 저장 안 함)를 직접 받아 호스트마다 1번 로그인해 1순위 계정·user2 중 **없는 것만** 만들고(실패한 호스트는 다시 나열, 빈 입력이면 끝, 최대 3번), 1순위로 로그인됐지만 **user2 만 없는** 호스트는 1순위 계정으로 user2 만 만듭니다(`account_user2_targets.txt`). 자세한 내용은 2.12절.

**기능별 명령** — 지금까지의 기능을 `bios.sh` 하나로 실행할 수 있습니다. 첫 인자가 명령 이름이면 그 기능의 래퍼를 그대로 실행합니다(옵션·경로 규칙은 각 래퍼와 같음, `bash bios.sh <명령> -h`).

| 명령 | 하는 일 | 같은 동작 |
|---|---|---|
| `bash bios.sh account [-dry-run] [-ucsm]` | 1순위(+ `user2`) 계정 생성 (2.12절) | `auth_info create` |
| `bash bios.sh access [-dry-run] [-no-prompt] [-user2] [-role]` | 공용 계정 접근 확인(기본 user1 유무·로그인만, `-user2` 면 user2 도, `-role` 이면 권한도) → `[y/N]` 생성·재설정 (2.12절) | `auth_info verify` |
| `bash bios.sh fix` | cron 점검에서 남은 서버 조치 (2.12절) | `auth_info fix` |
| `bash bios.sh passwd [-dry-run] [-ucsm]` | 1순위 계정 비밀번호 변경 (2.12절) | `auth_info passwd` |
| `bash bios.sh profile add -profile <이름> (-tag <태그> \| -model "벤더/모델") -set "속성=값"` | 프로파일에 태그·모델별 설정 행 추가 (3.4절) | `bin/biostool profile add` |
| `bash bios.sh trs [-targets IP,...]` | BMC 접속 장애(403 등) 진단 (1.5절) | `bash trs.sh` |
| `bash bios.sh trs-cisco [-targets IP,...]` | Cisco UNSUPPORTED·XML 실패 원인 진단 (1.6절) | `bash trs_cisco.sh` |
| `bash bios.sh dump [대상...]` | 사전조사 덤프 (2.3절) | `bash xml.sh` |
| `bash bios.sh export <비교서버> [대상...]` | BIOS 설정값 JSON 추출·비교 (2.4.1절) | `bash bios_export.sh` |
| `bash bios.sh ucsm [-user ucsm.txt]` | Cisco UCSM BIOS 점검 (2.9절) | `bash ucsm_check.sh` |
| `bash bios.sh check -retry-from <폴더>` / `-dry-run` | 옛 점검: 재시도·dry-run (2.2·2.6절) | `bash bios_check.sh` |
| `bash bios.sh allcheck [-ref 서버 \| -diff diff.txt]` | 옛 전체비교 (2.4절) | `bash all_bios_check.sh` |
| `bash bios.sh encrypt [2]` | 비밀번호 암호화 (`2` = 두 번째 계정 → `pass2.enc`) | `bash encrypt.sh` |
| `bash bios.sh rf-conf` | 관리자 계정 파일(`rf.conf`) 보기·바꾸기 | |
| `bash bios.sh korean` | 자동으로 맞지 않을 때 한글 화면 방식 고르기 | |
| `bash bios.sh update [ZIP]` | 새 버전으로 설치 폴더 갱신 (1.4절) | `bash update.sh` |

**TUI 키**

| 키 | 동작 |
|---|---|
| `Tab` / `Shift+Tab` | 화면 전환 `[프로파일 점검]` ↔ `[전체 설정 비교]` (어느 위치에서나, 처음이면 기준을 고르고 비교) |
| `←` `→` | 벤더 줄: 벤더 이동 / 관리망 그룹 줄: 관리망(관리 컨트롤러) 그룹 이동. 지금 움직이는 줄은 앞에 `>>` 가 붙고 선택 탭이 반전됩니다 |
| `Enter` | 벤더 안으로 들어가기 (이후 `←` `→` 가 관리망 그룹·태그를 바꿈, 그룹이 2개 이상일 때). 태그 이동은 Tab 이 아니라 Enter 후 `←` `→` |
| `q` | **어디서나 한 단계 뒤로**: 관리망 그룹 줄 → 벤더 줄, 미리보기·설정 결과 → 결과 화면, 프로파일 고르기 → 대상 입력. 벤더 줄(맨 위)에서는 “종료하려면 q 를 한 번 더 누르세요” 가 나오고 `q` 를 한 번 더 누르면 결과 보기를 마칩니다 |
| `Esc` | `q` 와 같이 한 단계 뒤로. 벤더 줄(맨 위)에서는 종료 확인만 취소하고 끝내지 않습니다 |
| `r` | `[전체 설정 비교]` 화면에서 기준 다시 선택 → 다시 비교 |
| `c` | `[전체 설정 비교]` 화면(대표서버 자동 지정일 때): 묶음(태그·모델)별 대표서버를 다시 고름 |
| `p` | `[프로파일 점검]` 화면: 프로파일에 태그·모델별 설정 행 추가 (3.4절 “프로파일에 설정 행 추가”) |
| `↑` `↓` (`k` `j`) | 한 줄 위 / 아래 |
| `PgUp` `PgDn` | 한 화면 위 / 아래 (`Home` `End` = `g` `G` 처음 / 끝) |
| `a` `o` `f` `n` | 필터: 전체 / OK 만 / difference 만 / N/A 만 (접속·조회 실패 포함) |
| `s` | 요약: 호스트마다 한 줄(OK / difference / N/A 건수) |
| `e` | 수정 단계로 바로 이동 (어디서든. “대표서버 기준으로 맞추기” / “점검 결과 기준 수정” / “BIOS 값 직접 입력” 선택. 설정 뒤에는 보낸 호스트를 자동 재점검하고 다시 `e` 가능) |
| `?` | 도움말 (HTTP 코드 표 포함. `↑↓` 넘기기, `q`·`Esc`·`Enter` 로 닫음) |
| `+` `-`, 숫자+`Enter` | **진행 중 동시 실행 수 바꾸기** (2.0절 "두 툴의 역할") |
| `Ctrl+X` | **진행 중 작업 취소**: 접속·조회(아직 시작하지 않은 호스트는 접속하지 않고 `CANCELED`, `retry.txt` 로 다시 실행), 기준 조회, 설정 적용, 대상 붙여넣기·질문. 결과 화면에서는 아무것도 끝내지 않고 안내만 합니다 |
| `Ctrl+C` / `Ctrl+Z` | **무시**됩니다 (“종료는 q 를 두 번 누르세요” 안내만). 터미널이 깨지지 않게 하려는 것입니다 |

↑↓·PgUp/PgDn·Home/End 스크롤과 `a` `o` `f` `n` `s` 필터는 벤더 줄·관리망 그룹 줄 어디서나 동작합니다. 탭 전환·필터는 화면 안에서 제자리로 다시 그립니다. 표준출력이 터미널이 아니거나 `-plain` 이면 TUI 대신 평문으로 출력합니다. 그룹은 같은 벤더 안에서 관리 컨트롤러 모델별로 나누되 **BIOS 속성 이름 목록이 같으면 하나로 합칩니다**(예: iLO 4 + iLO 5).

**끝내기 규칙** (벤더 줄에서 `q` 두 번)

- 벤더 줄에서 `q` 다음 키가 `q` 이면 끝이고, `Esc` 를 포함한 다른 키(`N`·`Ctrl+X` 도)는 종료 확인만 취소하며 결과 보기를 계속합니다. 대상 입력·프로파일 고르기 화면의 `q`/`Esc` 는 취소(한 단계 뒤로)입니다.
- **수정 단계는 `e` 로만** 갑니다. `q` `q` 로 끝낼 때는 수정 여부를 **묻지 않고** 그대로 끝납니다. `e` 에서 거절·취소하면 결과 화면으로 돌아오고, 다시 `e` 로 갈 수 있습니다.
- 설정을 한 번 **적용한 뒤에는 같은 세션에서 다시 설정할 수 없습니다**(화면의 값이 적용 전 값이기 때문. 재부팅 후 다시 점검하십시오). 설정할 항목이 없거나 이미 거절·적용했으면 `q` `q` 에 바로 끝납니다.

**견고성**

- 흐름 중 오류(패닉)가 나도 터미널(대체 화면·커서·raw 모드)은 되돌립니다. 호스트 하나를 처리하다 패닉하면 프로그램이 죽지 않고 그 호스트만 `BMC_ERROR` 로 남기고 나머지를 계속합니다.
- 질문을 띄우기 전에 이미 쌓인 키(미리 친 `y` 등)는 버려서 확인 질문이 앞서 친 키로 넘어가지 않습니다.
- 작업을 취소하고 기다리는 중 종료 시그널(SIGINT/SIGTERM/SIGHUP)을 한 번 더 받으면 기다리지 않고 터미널을 되돌린 뒤 바로 끝냅니다.

**출력 줄 형식과 태그 3종** (TUI 본문·평문 공통, 탭 구분)

```text
[OK]  hostname  ip  vendor  model  bios_version  attribute  기준값  현재값  비고
```

| 태그 | 색 | 묶이는 상태(비고에 원래 상태명이 그대로 나옴) |
|---|---|---|
| `[OK]` | 초록 | `OK`, `PENDING_OK`(전체비교는 `SAME`, 기준 서버 자신은 `REFERENCE` — 자기 값을 기준값·현재값으로 보임) |
| `[difference]` | 노랑 | `FAIL`, `UNVERIFIED`, `PENDING_EXISTS`, `PENDING_NO_JOB`(전체비교는 값이 다름 `DIFF`, 대상에만 있는 속성 `ONLY_HOST` — 기준값은 `(없음)`) |
| `[N/A]` | 회색 | `MAPPING_MISSING`, `NO_DUMP`, 대상에 속성이 없음(`ONLY_REF`), 접속·조회 실패 |

- 지금은 기대값이지만 다른 값이 Pending 에 걸려 있으면 판정은 `[OK]` 그대로이고 비고(노랑)에 `OK (재부팅 후 <Pending 값>)` 이 붙습니다. 화면 제목 줄과 요약(`s`)에는 `재부팅하면 바뀔 값 N건` 이 나옵니다. Dell 에 적용할 BIOS 설정 Job 이 없으면 `OK (Pending <값>, 적용 Job 없음)`, 확인하지 못하면 `Job 확인 필요` 가 붙습니다. Pending 이 다른 허용값(`A|B` 의 B)이면 표시하지 않습니다. `-auto`·`-auto-check` 의 `check.res_<user>` 에는 나오지 않습니다.
- 기준값 칸(프로파일 기대값 또는 비교서버 값)은 호스트 단위 오류 줄까지 **항상 초록**이고, 현재값 칸은 태그 색을 따릅니다. 호스트 단위 오류(접속 실패 등)는 태그·현재값·비고가 빨강입니다.
- 값이 없는 칸(`-`)은 화면·CSV 에서 `(N/A)` 로 표시합니다. `profiles/*.tsv` 의 양식은 바뀌지 않습니다.
- `NO_COLOR` 환경변수를 설정하거나 터미널이 아니면 색이 없습니다.
- **태그는 묶음 표시이므로 `[N/A]` 를 “문제 없음”으로 읽지 마십시오.** 판정할 수 없다는 뜻이고(매핑 없음, 대상에 속성 없음 등), 접속 실패도 N/A 줄로 나옵니다. 원인은 비고(원래 상태명)에서 확인합니다.

**전체비교 기준 (4종 중 하나, TUI 메뉴 순서)**

| 기준 | 지정 | 설명 |
|---|---|---|
| 대표서버 자동 지정 | TUI 메뉴 **1번** (옵션 없음 — `-ref`·`-ref-json`·`-diff` 를 주면 메뉴를 건너뛰므로 비대화형에는 없음) | 읽기에 성공한 호스트를 태그+모델(태그가 없으면 모델) 묶음으로 나누고 묶음마다 1대를 고릅니다: 묶음에서 가장 흔한 값들과 가장 많이 일치하는 서버(다수결), 동점이면 다수 BIOS 버전 → 프로파일 OK → 입력 순서. **추가 접속 0회**. 대표 자신은 `REFERENCE`, 대표 1대뿐인 묶음도 `REFERENCE` 로만 나옵니다. 대표·대수·BIOS 버전·선정 사유는 `compare_refs.tsv`, 바꾸려면 `c`(묶음별 재선택) 또는 2번으로 직접 지정. `x`(모델이 다른 참고 CSV)는 켜지지 않습니다 |
| 비교서버 hostname | TUI 에서 입력(한 줄에 하나, 쉼표도 구분, 태그 모드가 아니면 첫 칸만 hostname 이고 뒤 칸은 무시 — 엑셀 붙여넣기의 Tab 은 공백, Ctrl+D 완료) / `-ref <hostname>`(쉼표·공백으로 여러 개) | 대상 목록에 있으면 그 호스트의 조회 결과를 쓰고, 없으면 그 서버만 추가 조회합니다. 비워 두면 `diff.txt` |
| refs 폴더의 JSON | TUI 목록에서 선택 / `-ref-json <파일>`(파일 이름만 주면 `refs_dir` 에서 찾음) | `bios_export.sh`(2.4.1절)로 뽑은 속성 JSON. 기준으로 쓸 수 없는 파일은 목록에서 빠집니다 |
| `diff.txt` | TUI 목록에서 선택 / `-diff <파일>` | 모델별 기준 호스트 목록(옛 `all_bios_check.sh` 와 같은 선택 규칙) |

`-ref`·`-ref-json`·`-diff` 를 주면 기준을 묻지 않으며 셋 중 하나만 쓸 수 있습니다. **같은 모델끼리만** 비교하고, BIOS 버전이 달라도 속성 이름 목록이 같으면 비교 대상이 되지만(다르면 “속성 이름 목록이 기준과 다름 (설정 불가)”), 비교서버와 BIOS 버전이 다른 호스트(`BIOS_VER_DIFF`)의 차이는 비교서버 값으로 **설정하지 않습니다**(수정제외). 비교에서 뺄 속성은 `ignore_attrs.txt`(없으면 내장 목록)와 `bios.conf` 의 `exclude_attrs` 를 합쳐 적용하며, `exclude_attrs` 는 프로파일 점검에서도 그 속성 행을 점검하지 않습니다.

**고유값은 항상 비교에서 뺍니다** — 서버마다 달라야 정상인 값(서비스태그·시리얼 번호·MAC 주소·IP/게이트웨이/DNS 등 네트워크 주소·iSCSI/NVMe-oF 식별자·서버 이름·관리자 정보 등, 이름 변형 `SerialNumber00`·`NvdimmSerialNum0`·`Ipv4Address`·`IscsiInitiatorName` 포함)은 **`ignore_attrs.txt` 가 있어도** 내장 고유값 목록(`protect.go` `uniqueAttrs`)으로 비교에서 제외하고, 이름과 무관하게 **값이 MAC·UUID·IP·`iqn.`/`nqn.` 모양**이면 역시 제외합니다(양쪽 값이 모두 그 모양일 때만, 한쪽에만 있는 속성은 있는 쪽 값으로 판단하고, 이름이 `Version`·`Revision`·`Firmware`·`…Ver` 면 `4.1.4.54` 같은 버전 숫자를 IP 로 보지 않습니다. 이름 목록은 식별자만 담아 설정 보호 목록보다 좁아서, iSCSI·PXE·VLAN·DHCP·IPv4 켜고 끄기 같은 속성은 설정은 막혀도 비교에는 나옵니다. `*Uuid*` 이름은 `ProcessorUuidControl` 같은 성능 속성이 있어 이름으로는 빼지 않고 값 모양으로만 거릅니다). 제외된 수는 `ignored` 로만 남습니다. 그래서 같은 장비라도 예전 `compare_*` CSV 와 difference 건수가 다를 수 있습니다(CHANGELOG 참고). 모델·펌웨어 차이를 보여 주는 정보성 속성(`DimmInfo*`·`FirmwareVersion*`·`Proc*Id`·`SystemBiosVersion` 등)은 자동으로 빼지 않으며, 가리고 싶으면 `ignore_attrs.txt.example` 의 후보를 참고해 `ignore_attrs.txt` 에 적습니다.

**모델이 다른 대상끼리 비교 (TUI 만, 비교만)** — 기준이 비교서버 1대 또는 refs JSON 이고, 기준과 모델이 다른 대상이 있으면 비교 직후 안내 줄에 **“모델이 다른 대상이 있습니다 (N대) — x: 참고용 비교 CSV 만들기”** 가 나옵니다(질문은 하지 않습니다). `diff.txt`·비교서버 여러 대는 안내하지 않고, `-auto`/`-auto-check` 는 만들지 않습니다. `r` 로 기준을 다시 고르면 안내가 새로 나옵니다.

- `x` 를 누르지 않으면: 지금처럼 같은 모델끼리만 비교합니다(모델이 다른 대상은 `NO_REFERENCE`).
- `x`(전체 설정 비교 화면): 위 결과는 그대로 두고, 점검 대상(A, 모델마다 따로)과 기준(B)의 Attribute **이름 합집합**을 한 줄씩 비교해 `results/<일시>/compare_xmodel_<A모델>_vs_<B모델>.csv` 로 저장합니다. 안내 줄에 판정별 개수와 파일 경로가 나옵니다.
  - 열: `Attribute | 판정 | <B모델> 비교서버(<기준 이름>) | <대상 관리망 IP> …` (값이 없으면 `-`)
  - 판정: `같음`(기준과 모든 대상 값이 같음) / `다름`(한 대라도 값이 다르거나 없음) / `<A모델>에만` / `<B모델>에만`
  - 내장 보호 목록(IQN·IP·ServerName·BootMode·SecureBoot·RAID·PXE·NIC 등)·`protect_attrs`·`ignore_attrs.txt`·`exclude_attrs` 항목은 빼고 개수만 `(제외 N)` 으로 셉니다.
  - 이 결과는 **설정에 쓰지 않습니다**(모델이 다른 대상은 계속 설정 대상이 아님).

**호스트 태그 (`user.txt` 두 번째 칸) — 벤더·모델과 상관없이 내가 정한 묶음으로 보기·비교하기**

(아래 “태그”는 `[OK]`·`[difference]`·`[N/A]` 판정 태그가 아니라, 대상에 붙이는 묶음 이름입니다.)

- `user.txt` 한 줄을 `호스트명` 또는 `호스트명 태그`(공백 또는 탭 하나)로 적습니다. 예) `192.168.1.1 asdf`. 태그는 한 단어(글자 제한 없음)이고 칸이 3개 이상이면 오류입니다. 같은 호스트가 또 나오면 처음 줄이 이기며, `-targets`(`trs`·`xml.sh` 등)와 `-ref` 에는 태그가 없습니다.
- 태그로 쓰는 것은 BIOS 점검·비교뿐입니다. `auth_info` 는 이 칸이 태그인지 호스트 이름인지 구별합니다: 숫자가 없으면(`svr` `ser`) 태그, 숫자가 있고 hosts 파일에서 그 이름이 이 서버를 가리키면 호스트 이름, 애매하면 한 번 묻고 답을 저장합니다. 서버는 관리 IP 로 구분하므로 같은 값이어도 합치지 않습니다.
- **묶음**: 태그가 있는 호스트는 벤더·iLO/iDRAC 모델과 상관없이 **태그끼리만** 묶이고(합치지 않음) 결과 화면에서 맨 위 탭 **“태그”** 아래 태그별 하위 탭으로 나옵니다. 태그가 없는 호스트는 기존처럼 벤더 → BMC 모델 탭입니다.
- **CSV**: 태그별로 `*_wide_hosts_tag_<태그>.csv`·`*_wide_attrs_tag_<태그>.csv`(한글은 그대로, 파일명에 못 쓰는 글자는 `_`, 이름이 겹치면 `_2`). `summary`·`long` CSV 는 태그가 하나라도 있을 때만 끝에 `호스트태그` 열이 생깁니다(태그 없는 실행은 이전과 같은 열).
- **전체비교(태그 모드 = 대상 중 태그가 하나라도 있을 때)**: `diff.txt` 의 두 번째 칸이 **태그**입니다(`호스트명 태그`). 태그가 있는 대상은 **같은 태그의 기준**만, 태그가 없는 대상은 태그 없는 기준만 쓰며 모델 키는 여전히 같아야 합니다(같은 모델·같은 태그 기준이 여럿이면 BIOS 버전이 같은 쪽 우선은 그대로). 기준이 없으면 `NO_REFERENCE`(N/A, 설정 대상 제외)이고 특이사항에 `태그 <태그> 의 기준이 <diff.txt|비교서버 입력> 에 없음` 또는 `태그 <태그> 기준과 모델이 다름 (대상 모델 키 <키>)` 가 남습니다. 태그 모드에서 `diff.txt` 줄에 칸이 3개 이상이면 오류입니다.
- **태그 모드가 아니면** `diff.txt` 의 두 번째 칸 이후는 무시합니다(옛 모델 메모가 남아 있어도 됩니다). 그 모델 메모와 `DIFF_TXT_MODEL_MISMATCH` 경고는 없어졌습니다.
- **비교서버 직접 입력**: TUI 에서 태그 모드로 직접 입력하면 한 줄에 `호스트명 태그` 하나이고(쉼표·세미콜론도 항목 구분), `-ref` 는 태그를 받지 않습니다. `refs` JSON(`-ref-json`)은 기준 한 대가 모든 대상에 쓰이며 태그는 무시합니다.
- **모델이 다른 대상끼리 비교**: 태그 모드에서는 `x` 를 누르면 태그마다 따로 만듭니다(그 태그의 읽을 수 있는 기준이 정확히 1대일 때). 안내 줄에 `[태그 X]` 가 붙고 파일은 `compare_xmodel_<태그>_<A모델>_vs_<B모델>.csv` 입니다. `-auto`/`-auto-check` 는 묻지 않습니다.
- **재시도**: `retry.txt`·`merged_retry.txt` 도 태그를 유지해 그대로 다시 `-user` 로 쓸 수 있습니다.
- 적용 범위: TUI, `bash bios.sh` 평문·CLI, `all_bios_check.sh`(`-diff`), `-auto`/`-auto-check` 모두 같습니다.

**수정 규칙** (확인 질문 1~3개 — 모두 통과해야 씁니다)

- **확인 1 (차이 항목 전부)**: 맨 위에 `수정대상 N건 · 수정제외 N건` 을 보이고, 호스트별로 `속성  현재값 -> 변경값 (수정대상)` 과 `... (수정제외: 사유)` 를 모두 보입니다(값은 자르지 않음). 이어서 남의 Pending 목록과 “참고”(항목 줄이 없는 제외 사유)가 나오고 **“위 수정대상을 적용할까요?”** 를 묻습니다.
- **확인 2 (수정제외가 있을 때만)**: “아래 항목은 변경하지 않습니다” 와 수정제외 항목만 다시 보이고 **“수정제외 항목을 확인했습니다. 진행할까요?”** 를 묻습니다. `n`·`Esc`·`Ctrl+X` 면 아무것도 쓰지 않고 결과 화면으로 돌아옵니다.
- 대상: 프로파일의 difference(**`verified=Y` 행만**)와, `bios.conf` 의 **`allcheck_set=on` 일 때만** 전체비교의 difference 를 함께 설정합니다(기본 `off` = 프로파일 항목만).
- 같은 속성의 목표값이 프로파일과 비교서버에서 다르면 설정하지 않고 미리보기에 **`[충돌]`** 로 보입니다.
- 제외 목록(`ignore_attrs.txt` + `exclude_attrs`)·위험 속성·N/A·쓰기 불가 벤더(Dell·HPE·Lenovo 가 아닌 호스트)·속성 이름 목록이 다른 호스트는 확인 화면에 `(수정제외: 사유)` 로 보이고 설정하지 않습니다.
- **보호 속성**(아래 “절대 바꾸지 않는 속성”)은 프로파일이든 비교서버 값이든 어느 쪽에서도 설정 항목이 되지 않고 `(수정제외: 보호 속성 …)` 로만 보입니다.
- 전체비교 difference 는 **비교서버와 BIOS 버전이 같은 호스트만** 설정합니다(다르면 `BIOS_VER_DIFF` 로 그 호스트의 비교서버 값은 수정제외). 비교서버 값은 적용 때 레지스트리 형식을 다시 확인해 **Enumeration·Integer·Boolean 일 때만** 보내며(문자열·형식 불명은 `INVALID_VALUE` “수정제외”), 이 판정은 적용 때 정해지므로 확인 화면에는 수정대상으로 보일 수 있습니다.
- 시스템 프로파일 성격 속성(Dell SysProfile, HPE WorkloadProfile·PowerProfile 등)이 한 호스트에 여러 개면 **프로파일 행 항목만** 보내고 나머지는 수정제외(적용 단계에서는 `DEPENDS_ON_PROFILE`)로 미룹니다. 재부팅 후 다시 점검해 설정하십시오.
- 남이 걸어 둔 **Pending 이 있는 장비**는 호스트·속성·Pending 값 목록을 보여 주고 `y` 포함 / `n` 제외 / `Ctrl+X` 취소를 묻습니다. 포함하기로 했을 때도 그 목록과 정확히 같은 Pending 만 허용하고, 설정 중에 새로 생긴 Pending 이 있으면 쓰지 않습니다(`PENDING_EXISTS`). 단 **Dell 은 설정 Job 이 남의 Pending 까지 함께 적용**하므로, 남의 Pending 이 있는 Dell 호스트는 묻지 않고 통째로 수정제외합니다.
- 적용은 옛 설정(2.1절)과 같은 안전 경로(`set.go`)입니다: 재조회 → 레지스트리 검사 → 호스트당 PATCH 1회(+Dell Job 최대 1회) → **재부팅 없음**. 끝나면 Pending 을 다시 조회해 반영 여부를 설정 결과 화면에 보여 줍니다. 적용 중 `Ctrl+X` 로 취소하면 아직 시작하지 않은 호스트는 쓰지 않고 `CANCELED` 로 남으며 `apply_failed.txt` 에 모입니다.
- `-from-dump`(덤프 읽기)·`-plain`·`-auto`/`-auto-check` 에서는 설정하지 않습니다.

**절대 바꾸지 않는 속성 (보호 속성)** — 서버마다 다른 고유값과 부팅·보안·스토리지·네트워크 관련 속성은 프로파일이든 전체비교(비교서버 값)든 **설정하지 않습니다**. 코드에 고정된 내장 패턴(`cmd/biostool/protect.go`, `*` 는 0글자 이상 와일드카드·대소문자 무시)이며 `bios.conf`·`ignore_attrs.txt` 로 **끌 수 없습니다**.

| 분류 | 패턴 예 |
|---|---|
| iSCSI·NVMe-oF 식별자 | `*Iscsi*` `*Iqn*` `*Initiator*` `*Nqn*` |
| IP·네트워크 주소 | `*Ipv4*` `*Ipv6*` `*IpAddress*` `*Subnet*` `*Gateway*` `*Dns*` `*Dhcp*` `*Vlan*` `*MacAddr*` |
| 서버 이름·식별 정보 | `ServerName` `*HostName*` `*AssetTag*` `*ServiceTag*` `*SerialNumber*` `*Uuid*` `Admin*` |
| 부팅 | `BootMode` `*Boot*` `*Pxe*` `*Url*` `*HttpBoot*` `*Ipxe*` `*Network*` (부팅 모드·순서·PXE·URL/HTTP 부팅 포함) |
| 보안 | `SecureBoot*` `*Secur*` `*Tpm*` `*Password*` `*Pwd*` `*Passphrase*` `*Cert*` `*Sgx*` |
| 스토리지·RAID | `*Raid*` `*Sata*` `*Nvme*` `*Storage*` `*Vroc*` `*Vmd*` `*Erase*` |
| NIC·슬롯 | `*Nic*` `*Lom*` `Ocp*` `*Wol*` `*WakeOnLan*` `*OptionRom*` `*Oprom*` `*Slot*` |

- 위 표는 일부이며 전체 목록은 `protect.go` 의 `builtinProtect` 입니다. 성능 속성을 잘못 막지 않도록 짧은 부분 일치는 좁혀 두었고(예: Dell CPU 전원 관리 `ProcPwrPerf` 는 막지 않음), `protect_test.go` 가 `profiles/*.tsv` 의 속성이 막히지 않는지 확인합니다.
- `bios.conf` 의 `protect_attrs=A|B|*패턴*` 은 이 목록에 **더하기만** 합니다(빼기 불가).
- **겹겹이 막습니다**: ① 설정 계획에서 보호 속성은 항목이 되지 않고 수정제외로 표시 ② 적용 단계(`set.go`)에서 항목 중 하나라도 보호 속성이면 그 호스트는 접속도 하지 않고 **통째로** `PROTECTED_ATTR` ③ PATCH 직전에 실제 본문의 속성을 다시 검사해 하나라도 걸리면 보내지 않음 ④ Redfish 클라이언트(`redfish.go` `checkAttributes`)가 PATCH 본문 전체를 거부.

**진행 표시** — 지금 단계 하나를 한 줄로 보입니다: `[1/4 설정 확인] [2/4 접속·조회 123/1000 · OK 100 difference 20 N/A 3 오류 0 · 경과 00:12] [3/4 CSV 저장] [4/4 TUI]`. 설정을 적용할 때는 호스트별 진행 줄이 나옵니다. 터미널은 한 줄을 제자리 갱신하고, 비대화형(`-auto`)은 10초마다 한 줄을 표준에러로 찍습니다.

**결과 파일** — `results/<일시>/` 에 기존 `result.tsv`·`ok.txt`·`fail.tsv`·`retry.txt`·`run_info.txt` 와 함께 CSV 가 저장됩니다(UTF-8 BOM, 엑셀에서 바로 열림, 권한 0600). 프로파일 결과는 `profile_`, 전체비교는 `compare_` 접두어입니다. 모델이 다른 대상끼리 비교(y)를 했으면 `compare_xmodel_<A모델>_vs_<B모델>.csv` 도 생깁니다.

| CSV | 내용 |
|---|---|
| `<접두어>summary.csv` | 호스트 1줄: 불일치 건수, N/A 건수, 다른 속성의 “대상값 / 기준값” 나열 |
| `<접두어>wide_hosts_<벤더>_<그룹>.csv` | 호스트=행, 속성=열, 첫 행이 기준값(difference 칸은 `[DIFF]` 표시) |
| `<접두어>wide_attrs_<벤더>_<그룹>.csv` | 속성=행, 호스트=열, “차이” 열(몇 대가 다른지) |
| `<접두어>long.csv` | 화면 줄 형식 그대로(태그·비고 포함) |

`<그룹>` 은 벤더 안에서 관리 컨트롤러 버전별로 나눈 것이며, BIOS 속성 이름 목록이 같으면 하나로 합쳐 `iLO 4+iLO 5` 처럼 이어 부릅니다(파일 이름에서는 영문·숫자·`.`·`_`·`-` 밖의 글자가 `_` 가 되어 `iLO_4_iLO_5`).

**출력 안전** — BMC·호스트에서 온 글자(호스트 이름·속성 이름·값)가 화면이나 엑셀에서 명령처럼 동작하지 않게 막습니다.

- CSV 의 모든 칸에서 `=` `+` `@` TAB CR 로 시작하는 값, 그리고 `-` 로 시작하지만 음수(`-5`, `-1.5`)가 아닌 값은 앞에 `'` 를 붙여 엑셀 수식으로 실행되지 않게 합니다(수식 주입 방지. `-` 하나는 그대로).
- 화면·평문 출력과 `check.res_<user>` 에서는 제어 문자(ESC 를 포함한 C0, DEL, C1, TAB·CR·LF)를 공백으로 바꿔 터미널 이스케이프 주입을 막고 호스트당 한 줄 형식을 지킵니다.

**비대화형 `-auto` / `-auto-check`** (auto_setup 이 호출)

```bash
bash bios.sh -auto-check <user> targets.txt [-profile VM]
bash bios.sh -auto       <user> targets.txt [-profile VM]
```

- 묻지 않고 **프로파일 점검만** 합니다(`-auto` 도 설정하지 않음). `-ref`·`-ref-json`·`-diff` 와는 함께 쓸 수 없습니다. 프로파일은 `-profile` 또는 `bios.conf` 의 `auto_profile` 이며 둘 다 없으면 오류입니다. 이름 `<user>` 는 결과 파일 이름에 쓰이므로 영문·숫자·`.`·`_`·`-` 만 가능합니다.
- `targets.txt` 는 **호출한 폴더 기준 경로**이고, 결과 `check.res_<user>`(`-auto` 는 같은 내용의 `check.res_<user>_postapply` 도)는 **호출한 폴더**에 만들어집니다(`bios.sh` 가 `-res-dir` 로 넘김, 권한 0644).
- 호스트마다 한 줄입니다: `host: OK` / `host: OK (N/A N건)` / `host: FAIL difference N건 (속성 현재값→기준값, …)` / `host: FAIL N/A 접속실패(사유)`. 속성 수준 N/A 만 있으면 OK 로 보고 건수만 남깁니다.
- 점검을 끝냈으면 FAIL 이 있어도 종료코드 0 이고, conf 오류·대상 없음·프로파일 없음 같은 치명적 오류만 0 이 아닙니다.
- 시작할 때 **이전 `check.res_<user>`(와 `_postapply`)를 먼저 지웁니다.** 이번 실행이 치명적 오류로 끝나도 auto_setup 이 옛 `OK` 줄을 읽지 않게 하려는 것입니다(심볼릭 링크면 링크만 지우고 가리키는 파일은 건드리지 않음). 결과 파일은 같은 폴더의 임시 파일에 쓴 뒤 이름을 바꾸는 방식(원자적)으로 만들어 읽는 쪽이 반쯤 쓴 파일을 보지 않습니다.

![auto 흐름도](workflow_auto.svg)

**옛 래퍼와의 관계** — `bios_check.sh` 는 옛 전용 옵션(`-retry-from`·`-dry-run`·`-no-prompt`·`-stdin-ok`·`-list-max`·`-fail-max`)이 없고 프로파일을 줬거나 터미널이면 `bios.sh` 로 넘기고, 옵션이 있으면 옛 방식(`biostool check`, 2.1절)으로 동작합니다. `all_bios_check.sh` 는 인자 없이 터미널에서 실행하면 `bios.sh` TUI 로 넘어가고(옛 1.체크/2.전체비교 메뉴는 `-diff-max`·`-list-max`·`-export-attrs` 를 줄 때만), `-user`·`-diff`·`-ref`·`-from-dump`·`-retry-from` 을 주면 옛 방식(2.4절)입니다.

#### 두 툴의 역할과 함께 바뀐 것 (2026-12-24)

> 이 절이 최신입니다. 아래 절의 화면 예시 중 `[OK]`·`[CREATED]` 같은 영어 코드로 적힌 것은 **파일이나 파이프로 받은 출력**이고, 터미널에서는 이 절의 표대로 한글로 나옵니다.

| 툴 | 하는 일 | 배포 |
|---|---|---|
| `bios.sh` (`bin/biostool`) | BIOS 점검·전체비교·수정·프로파일, 진단(`trs` `trs-cisco` `dump` `export` `ucsm`) | 이 폴더 |
| `auth_info` (`/opt/auth_info`) | 계정 생성·확인·조치·비밀번호 변경, cron 점검, 결과 화면 | `auth_info-dist` 브랜치 |
| `hw_info` (`/opt/hw_info`) | 하드웨어 상태(부품 고장)와 BMC 장애 기록 모으기, 읽기 전용 | `hw_info-dist` 브랜치 |

- **예전 계정 명령을 그대로 입력해도 `auth_info` 가 실행됩니다**: `bash bios.sh account|access|fix|passwd`, `account_create.sh`·`account_verify.sh`·`account_fix_crontab.sh`, 이미 넣은 crontab 줄. `bin/biostool` 에는 계정을 만들거나 바꾸는 코드가 없습니다.
- **`bash bios.sh hw` 는 `hw_info` 로 이어집니다**(2026-12-25). 찾는 순서는 `bios.conf` 의 `hw_info_dir` → `/opt/hw_info`.
- `auth_info` 를 찾는 순서: `bios.conf` 의 `auth_info_dir` → `/opt/auth_info`. 없으면 터미널에서는 메뉴(폴더 입력·설치 방법·취소), cron 은 `mgmt_account.log` 에 이유를 남기고 멈춥니다. `auth_info` 가 없어도 점검·비교·수정은 됩니다.
- **점검 끝 계정 생성**: 묻는 조건과 질문은 예전과 같고, 만드는 일만 `auth_info` 가 합니다. 끝나면 바뀐 서버만 다시 점검해 같은 화면에 합칩니다.
- **비밀번호 파일 공유**: `pass.enc`·`pass2.enc`·`rf.enc`·`key.bin` 은 두 툴이 같은 파일을 봅니다. `auth_info` 를 설치할 때 이 폴더를 함께 쓰기로 하면 직접 실행·cron 도 이 폴더의 파일을 봅니다. `key.bin` 이 없는데 다른 암호화 파일이 남아 있으면 새 열쇠를 만들지 않고 멈춥니다.
- **`rf.conf` 를 찾는 순서**: `-rf-conf` → 환경변수 `RF_TOOL_CONF` → `bios.conf` 의 `rf_conf`(저장한 선택) → `/etc/rf_tool/rf.conf` → 이 폴더와 바로 아래 폴더의 `rf.conf`. 여러 개면 고르는 메뉴가 나오고, "앞으로 이 파일만 사용"을 고르면 두 툴과 cron 이 그 파일만 씁니다. 바꾸기: `bash bios.sh rf-conf`.
- **로그 100MB**: 서버에 접속하는 명령을 시작할 때 `results/` 의 실행 폴더와 `.log` 합계가 100MB 를 넘으면 가장 오래된 것부터 100MB 아래가 될 때까지 지웁니다. `run_history.txt`(한 줄에 `년월일시분 hostname|IP`), BIOS 변경 기록(`apply_result.tsv` 등), 설정·비밀번호·상태 파일은 지우지 않습니다. 두 툴이 폴더마다 따로 셉니다.
- **대수**: 출력 줄 수가 아니라 대상 서버(관리 IP) 수입니다. 진행 상황은 서버에 접속하는 모든 명령에 나옵니다(표준에러, 결과 파일에는 섞이지 않음).
- **도움말**: `bash bios.sh -h <명령|옵션>` 은 사용법과 함께 모의 서버로 실행한 결과 예시를 보여 줍니다. 서버에 접속하지 않습니다. 예) `bash bios.sh -h trs`, `bash bios.sh -h -ref`, `bash bios.sh -h e`.
- **HTTP 오류 코드의 뜻**: 결과에 오류 코드가 있으면 화면 오른쪽 아래에 그 코드의 뜻만 나옵니다. 전체 표는 `?` 도움말에 있습니다.
- **기준값 열**: 전체비교에서는 기준 서버의 이름(모르면 IP), 프로파일 점검에서는 프로파일 이름을 함께 표시합니다. 예) `기준값(svr001)`.

**수정(e)이 되는 서버**

| 서버 | 수정 | 조건 |
|---|---|---|
| Dell, HPE, Lenovo | 됨 | 예전과 같음 |
| Supermicro X12·H12 이후 | 됨 | BIOS 설정용 라이선스가 필요할 수 있음 |
| Supermicro X11 | BMC 가 수정 경로를 알려 줄 때만 | |
| Redfish 로 BIOS 가 조회되는 조립 서버 | BMC 가 표준 수정 경로(`@Redfish.Settings`)와 속성 목록을 줄 때만 | 아니면 `서버에 수정 기능 없음` |
| Cisco | 안 됨 | 읽기 전용 |

모든 벤더에서 재부팅 요청과 즉시 적용 요청은 보내지 않습니다. 값은 다음 재부팅 때 반영됩니다. 새로 넣은 벤더는 **모의 서버로만 시험했으므로** 처음에는 1대에서 확인하십시오.

**실행 중에 동시 실행 수 바꾸기** — 터미널에서 실행하면 실행할 때마다 **100 으로 시작**합니다. 진행 줄 끝에 지금 수와 이 서버에서 올릴 수 있는 최대가 함께 나오고(`동시 100/최대 300`), 서버에 접속하는 동안 바로 바꿀 수 있습니다.

| 키 | 하는 일 |
|---|---|
| `+` / `-` | 늘리기 / 줄이기 (10 까지 1, 50 까지 5, 그 위는 10 씩) |
| 숫자 + `Enter` | 그 수로 바꾸기 (1~300). `Esc` 는 입력 취소 |

- 줄이면 이미 접속한 서버는 끝까지 처리하고 새 서버만 덜 시작합니다. 바꾼 수는 그 실행의 다음 단계에도 쓰고, 다음 실행은 다시 100 으로 시작합니다.
- 최대는 300 과 열린 파일 수 한도가 허용하는 수 가운데 작은 쪽입니다.
- 늘 100 보다 적게 시작하려면 `bios.conf` 의 `concurrency` 를 낮게 적습니다. 100 보다 크게 적어도 100 으로 시작합니다. `auth_info` 명령의 `-j <N>` 은 적은 수(300 까지)로 시작합니다.
- 처음 몇 대를 한 대씩 확인하는 단계(계정 잠금 방지)는 수를 올려도 한 대씩입니다.
- cron, `-auto`, 터미널이 아닌 실행에서는 키를 받지 않습니다.

**동시 실행 수가 더 올라가지 않을 때 (열린 파일 수, `ulimit -n`)** — 서버에 접속할 때마다 열린 파일이 하나씩 늘어납니다. 이 서버의 한도가 낮으면 접속이 실패하지 않게 한도 안의 최대까지만 올라가고, 그 까닭과 올리는 방법이 화면에 나옵니다.

- **필요한 값**: `bios.sh` 는 동시 실행 수 + 40, `auth_info` 는 동시 실행 수 × 2 + 40 입니다. 300 이면 각각 340, 640 입니다.
- **1024 이면 충분**: `ulimit -n` 은 보통 1024 가 기본값이고, 키로 올릴 수 있는 최대 300 까지 막히지 않습니다. 툴은 실행할 때 hard 한도(`ulimit -Hn`)까지 스스로 쓰므로 hard 가 크면 더 큰 수도 됩니다.
- **지금 셸만 올리기**: `sudo prlimit --pid $$ --nofile=4096:4096` 뒤에 다시 실행합니다. root 셸이면 bash 는 `ulimit -n 4096`, csh 는 `limit -h descriptors 4096; limit descriptors 4096` 입니다.
- **계속 쓰기 (root)**: `/etc/security/limits.conf` 끝에 `<ID> soft nofile 4096`, `<ID> hard nofile 4096` 두 줄을 넣고 다시 로그인합니다. 그래도 낮으면 `~/.bashrc`·`~/.cshrc` 에서 한도를 낮추는 줄이 있는지 봅니다. 원격 데스크톱(GUI·VNC)에서 연 창은 이 파일을 따르지 않을 수 있으니 그때는 위의 `prlimit` 을 씁니다.
- **확인**: bash 는 `ulimit -Hn`, csh 는 `limit -h descriptors`.
- 한도가 100 도 허용하지 않거나 `-j` 로 크게 시작할 때도 낮춰서 시작합니다. cron 과 `-auto` 는 멈추지 않고 낮춰서 실행하며 로그에 한 줄을 남깁니다. 시스템 설정은 툴이 바꾸지 않습니다.

**한글이 깨지는 터미널** — 따로 할 일은 없습니다. 실행할 때 터미널에 한글을 숨겨서 써 보고 커서가 움직인 칸 수로 알맞은 방식을 정한 뒤 바로 지웁니다(0.05초 안팎, ssh 는 왕복 시간만큼).

| 터미널 | 저절로 되는 것 |
|---|---|
| UTF-8 터미널 | 그대로 한글 |
| EUC-KR 터미널(PuTTY 의 한글 EUC-KR 설정, `LANG=ko_KR.eucKR`) | 한글을 EUC-KR 로 바꿔 보냄 |
| 영문(Latin-1)으로 설정된 PuTTY | 실행하는 동안만 UTF-8 로 바꿔 한글을 그대로 보임. 끝나면 되돌림 |
| 한글을 못 쓰는 `tmux`·`screen`·xterm, `TERM=linux` 콘솔 | 상태는 영어 코드로, 안내 문장은 로마자로 표시 |
| 이 서버에서 연 xterm·xfce4-terminal·gnome-terminal·konsole 에 한글 글꼴이 없을 때 | 위와 같이 로마자. 한글로 보려면 `korean` 에서 글꼴 설치 |

**저절로 되지 않는 경우**: ssh 로 들어온 터미널은 이 서버에서 글꼴이 있는지 알 수 없습니다. 터미널이 UTF-8 인데 한글이 네모로 보이면 `bash bios.sh korean`(또는 `auth_info korean`)에서 3번을 고릅니다. 함께 넣은 나눔고딕코딩 글꼴을 사용자 폴더에 설치하고 그 글꼴로 새 창을 여는 명령을 알려 주거나(root 불필요), 로마자로 바꿉니다. 커서 위치를 알려 주지 않는 터미널은 1초 기다린 뒤 로케일로 정하고, 같은 창에서는 다시 기다리지 않습니다.

`korean` 에서 고른 방식은 터미널 종류마다 `~/.config/biostool/screen` 에 저장되고 자동 판단보다 먼저 씁니다. 두 툴이 함께 씁니다. 한 번만 바꾸려면 `BIOS_SCREEN=euckr bash bios.sh`(값: `utf8` `euckr` `ascii`)로 실행합니다. cron, 파이프, `-auto` 에서는 재지 않습니다. 저장되는 결과 파일은 항상 UTF-8 입니다.

**화면의 한글과 파일의 코드**

터미널 화면은 한글, 파일(`result.tsv`·CSV·`check.res_<user>`·`account_result.tsv`)과 파이프 출력은 예전 영어 코드 그대로입니다. BIOS 속성 이름과 값은 화면에서도 영어입니다.

<details><summary>BIOS·접속 코드</summary>

| 파일의 코드 | 화면 |
|---|---|
| `OK` | 정상 |
| `difference` | 다름 |
| `N/A` | 확인 불가 |
| `SAME` | 기준과 같음 |
| `FAIL` | 기준과 다름 |
| `DIFF` | 기준과 다름 |
| `UNVERIFIED` | 다름, 기준값이 확인 전이라 수정하지 않음 |
| `PENDING_OK` | 재부팅하면 기준과 같아짐 |
| `PENDING_EXISTS` | 다른 변경이 재부팅 대기 중 |
| `PENDING_NO_JOB` | 예약 작업이 없어 재부팅해도 안 바뀔 수 있음 |
| `MAPPING_MISSING` | 이 서버에 맞는 속성 없음 |
| `ONLY_HOST` | 이 서버에만 있는 속성 |
| `ONLY_REF` | 기준 서버에만 있는 속성 |
| `REFERENCE` | 기준 서버 |
| `NO_REFERENCE` | 기준 서버 없음 |
| `REF_UNREACHABLE` | 기준 서버 접속 실패 |
| `REF_CANCELED` | 기준 서버 조회를 취소함 |
| `XML_READONLY` | 비교 제외 (Cisco, 읽기 전용) |
| `BIOS_VER_DIFF` | 기준 서버와 BIOS 버전이 다름 |
| `MULTI_REF` | 기준 서버가 여러 대 |
| `NO_DUMP` | 덤프 없음 |
| `UNMAPPED` | 프로파일에 대응 속성이 없음 |
| `UNREACHABLE` | 응답 없음 |
| `TIMEOUT` | 시간 초과 |
| `AUTH_FAIL` | 로그인 거부 |
| `SKIPPED_AUTH_STOP` | 로그인 거부가 많아 접속하지 않음 |
| `NO_HOSTS_ENTRY` | hosts에 없음 |
| `BMC_ERROR` | BMC 내부 오류 |
| `HTTP_ERROR` | 요청 오류 |
| `XML_ERROR` | XML 요청 오류 |
| `UNSUPPORTED` | Redfish를 지원하지 않음 |
| `CANCELED` | 취소함 |
| `INTERNAL_ERROR` | 툴 내부 오류 |
| `ERROR` | 기타 오류 |
| `PARTIAL` | 일부만 저장됨 |
| `SAVE_FAIL` | 저장 실패 |
| `LIMIT` | 크기 제한으로 중단 |
| `NOT_ALLOWED` | 허용하지 않은 요청이라 보내지 않음 |
| `APPLIED` | 적용됨 |
| `ALREADY_OK` | 이미 기준과 같아 보내지 않음 |
| `APPLY_UNCONFIRMED` | 보냈지만 적용 확인 안 됨 |
| `SET_ERROR` | 연결이 끊겨 적용 결과를 모름 |
| `REJECTED` | 거부됨 |
| `CHANGED` | 점검 뒤 값이 바뀌어 보내지 않음 |
| `PROTECTED_ATTR` | 보호 속성이라 보내지 않음 |
| `SKIPPED_READONLY` | 읽기 전용 속성이라 보내지 않음 |
| `INVALID_VALUE` | 허용하지 않는 값이라 보내지 않음 |
| `DEPENDS_ON_PROFILE` | 시스템 프로파일부터 바꿔야 함 |
| `DUPLICATE_TARGET` | 같은 서버라 앞에서 처리함 |
| `SET_UNSUPPORTED` | 서버에 수정 기능 없음 |
| `SET_NOT_SUPPORTED_VENDOR` | 수정을 지원하지 않는 벤더 |

</details>

<details><summary>계정 코드</summary>

| 파일의 코드 | 화면 |
|---|---|
| `NEED_CREATE` | 생성 필요 |
| `FALLBACK` | 생성 필요 |
| `CREATED` | 생성됨 |
| `PRIMARY_OK` | user1 로그인 정상 |
| `LOGIN_OK` | user2 로그인 정상 |
| `LOGIN_FAIL` | user2 로그인 거부 |
| `LOGIN_UNKNOWN` | user2 로그인 확인 안 됨 |
| `PRESENT` | 계정이 이미 있음 |
| `SKIP_EXISTS` | 같은 이름이 있어 만들지 않음 |
| `MISSING` | 계정 없음 |
| `NO_ACCOUNT` | 계정 없음 |
| `UNKNOWN` | 계정 확인 안 됨 |
| `ACCT_DISABLED` | 계정이 비활성 |
| `NAME_CASE_DIFF` | 대소문자만 다른 계정이 있음 |
| `NEED_RESET` | 비밀번호 재설정 필요 |
| `PASS_RESET` | 비밀번호 재설정됨 |
| `RESET_FAIL` | 재설정했지만 로그인 안 됨 |
| `CHANGED` | 비밀번호 변경됨 |
| `NEED_ROLE_UPDATE` | 권한 변경 필요 |
| `ROLE_UPDATED` | 권한 변경됨 |
| `ROLE_UPDATE_FAIL` | 권한 변경 실패 |
| `NO_ADMIN` | rf.conf에 관리자 계정 없음 |
| `NO_FREE_SLOT` | 계정을 더 만들 자리 없음 |
| `REJECTED` | 거부됨 |
| `VERIFY_UNKNOWN` | 만들었지만 로그인 확인 못 함 |
| `VERIFY_FAIL_ROLLED_BACK` | 로그인이 안 돼 되돌림 |
| `ROLLBACK_FAILED` | 되돌리기 실패, 직접 확인 필요 |
| `SKIPPED_WARMUP_FAIL` | 앞 서버가 많이 실패해 건너뜀 |
| `WOULD_CREATE` | 생성 예정 (실행 안 함) |
| `WOULD_CHANGE` | 비밀번호 변경 예정 (실행 안 함) |
| `WOULD_RESET` | 비밀번호 재설정 예정 (실행 안 함) |
| `WOULD_ROLE_UPDATE` | 권한 변경 예정 (실행 안 함) |

</details>

#### Cisco(XML) 혼합 대상 — Redfish 와 XML API 를 한 번에

Cisco 장비(UCSM 이 관리하는 블레이드, CIMC 단독 랙서버)는 Redfish 가 아니라 XML API 로 읽어야 하므로, `bios.sh` 는 대상마다 접속 방식을 나눕니다. 한 번 실행에 Dell·HPE 같은 Redfish 장비와 Cisco 장비를 섞어도 됩니다. XML 호출은 읽기 전용(`POST https://<관리주소>/nuova` 의 `aaaLogin` → `configResolveClass` → `aaaLogout`)이며 같은 계정(`bios.conf` 의 `user`, `pass.enc`)을 씁니다.

| 대상 | 점검 방식 |
|---|---|
| hostname(`-m`·`:포트` 를 뗀 이름)이 `xml_host_prefix` 로 시작 (기본 `c`, 쉼표로 여러 개, 대소문자 무시) | **XML API** — 관리 주소 `hostname-m` 로 접속 |
| 그 밖의 hostname | Redfish |
| IP 대상 (`-user` 목록 / TUI 의 Redfish 대상) | Redfish. 접두어와 관계없음 |
| `-user-xml <파일>` 에 적은 대상 (IP·hostname) | **XML API** (IP 형태 Cisco 는 이쪽에) |

```bash
bash bios.sh -profile VM -user user.txt                      # user.txt 의 c 로 시작하는 이름은 자동으로 XML
bash bios.sh -profile VM -user user.txt -user-xml cisco.txt  # IP 형태 Cisco 는 cisco.txt 에 적어 -user-xml 로
bash bios.sh -plain -profile VM -user-xml cisco.txt          # -user-xml 만 주면 user.txt 는 읽지 않음
```

- **기대값**은 프로파일의 `# [xml]` 구역입니다(3.4절). 이 구역에 해당 모델 행이 없으면 `MAPPING_MISSING` 입니다.
- **서버 선택.** XML 응답에 서버가 1대면 그 서버가 이 호스트입니다. 여러 대(UCSM 도메인)면 **서비스 프로파일 이름(`lsServer`)이 hostname 과 같은 서버**를 고르고(대소문자 무시), 하나도 같지 않으면 모든 서버를 `<호스트>/<서버 dn>` 이름으로 나열하며 비고에 `[XML SP=서비스프로파일]` 를 붙입니다.
- **폴백.** XML 로그인 전에 실패하면(연결 실패·타임아웃·XML 이 아닌 응답·HTTP 오류) 그 호스트만 **Redfish 로 1번 다시 점검**하고 비고에 `XML 실패 → Redfish` 를 남깁니다. `AUTH_FAIL`(계정 거부)은 계정 잠금을 막으려고 **다시 시도하지 않습니다**.
- **XML 대상은 점검만 합니다.** 전체비교 화면에서는 `[N/A]` 와 비고 `XML 대상 — 비교 제외(읽기 전용)` (오류가 아니라 제외라 회색)로 보이고, 수정(설정) 계획에서도 빠집니다.
- 접두어 목록을 비우면(`xml_host_prefix=`) 이름으로는 XML 로 보내지 않고 `-user-xml` 목록만 XML 로 갑니다. 이때 TUI 는 hostname 이어도 Cisco(XML) 대상을 묻고 “IP·이름 모두 Cisco(XML) 대상에 넣으십시오” 라고 안내합니다.
- 장비 없이 혼합 실행을 눌러 보려면 [testcase/README.md](testcase/README.md) 의 `demo_env.sh` (c101·c201·c202·c301)를 쓰십시오. **실제 Cisco 장비에는 접속해 본 적이 없습니다.** 첫 실행 때 확인할 항목은 [FIRST_RUN.md](FIRST_RUN.md) 입니다.

### 2.1 점검과 설정 — `bios_check.sh`

> 터미널에서 인자 없이, 또는 `--profile` 만(옛 전용 옵션 없이) 주면 이 스크립트는 `bios.sh`(2.0절)로 넘어가 TUI 로 점검하고 마지막에 수정 여부를 묻습니다. 아래의 한 줄 프롬프트 방식(`Y/N`)은 `-dry-run`·`-no-prompt`·`-stdin-ok`·`-retry-from`·`-list-max`·`-fail-max` 를 줄 때의 동작입니다.

```bash
bash bios_check.sh                    # profiles/*.tsv 를 번호 메뉴로 선택
bash bios_check.sh --profile VM       # 메뉴 생략
bash bios_check.sh --profile VM_research   # 조사 데이터 기반 표준값 (전부 verified=N 이라 점검만 되고 설정은 안 됨, 3.4절)
```

1. 스크립트가 필요한 파일(`bios.conf`, `user.txt`, `pass.enc`, `key.bin`)이 있는지 확인하고 없으면 만드는 방법을 알려 줍니다.
2. 프로파일(표준값 파일 `profiles/<이름>.tsv`)을 고릅니다. 새 프로파일(예: BM)은 파일만 추가하면 메뉴에 나옵니다.
3. 모든 대상을 **읽기 전용**으로 점검하고 결과를 `results/<일시>/` 에 저장한 뒤 터미널에 리포트를 보여 줍니다.
4. 설정할 수 있는 FAIL 이 있으면 **`FAIL N건(호스트 M대)을 Pending 으로 설정하시겠습니까? 재부팅은 하지 않습니다. (Y/N):`** 하고 묻습니다. `Y`/`y` 만 설정하고, 그 밖의 입력·빈 입력·입력 끝은 모두 N 입니다.

> **Y/N 은 사람이 터미널에서 직접 입력할 때만 받습니다.** 표준입력이 파이프·파일이면(`yes | …`, `< 답.txt`) 묻지 않고 **N 으로 처리**합니다(미리 넣어 둔 Y 로 의도치 않게 설정되는 것을 막기 위해). 자동화가 꼭 필요하면 `-stdin-ok` 를 붙이십시오(실행 시 경고 한 줄이 나옵니다).

실제 점검 결과 예시입니다(합성 mock 서버 4대를 대상으로 한 실제 출력이며, 호스트 이름이 `127.0.0.1:포트` 로 보이는 것은 mock 이라서입니다).

```text
프로파일: VM
설정: bios.conf (user=admin, concurrency=4, timeout=10s, insecure=true, retries=1, auth_fail_stop=3)
대상: 4개 중 해석 4개, NO_HOSTS_ENTRY 0개
프로파일: VM (testdata/profiles-test/VM.tsv)
모드: 실제 접속 (비밀번호 복호화 성공: pass.enc)

== BIOS 점검 결과 (profile=VM, 대상 4 / 2026-10-07 16:28) ==
OK                     2  → results/20261007_162818/ok.txt (OK·PENDING_OK 호스트 이름)
PENDING_OK             0
FAIL                   2

[OK] 2대
  127.0.0.1:18441  127.0.0.1:18443

[FAIL 상세] 3건 (호스트 2대)
  127.0.0.1:18442  Dell PowerEdge R660       hyper_threading  LogicalProc  기대=Enabled  현재=Disabled
  127.0.0.1:18442  Dell PowerEdge R660       llc_prefetch     LlcPrefetch  기대=Enabled  현재=Disabled
  127.0.0.1:18444  HPE ProLiant DL360 Gen11  hyper_threading  ProcHyperthreading  기대=Enabled  현재=Disabled

* 결과 파일: results/20261007_162818/  (result.tsv 전체, fail.tsv FAIL·설정 불가 행, retry.txt 재시도 대상, run_info.txt)

FAIL 3건(호스트 2대)을 Pending 으로 설정하시겠습니까? 재부팅은 하지 않습니다. (Y/N):
```

리포트의 구역:

| 구역 | 내용 |
|---|---|
| 상단 집계 | 호스트 대표 상태별 호스트 수. `OK` 줄 끝에 `ok.txt` 경로. 호스트 오류는 `기타 오류` 한 줄로 묶음(자세한 구분은 아래 구역) |
| `[OK] N대` | 모든 항목이 OK/PENDING_OK 인 호스트 이름(PENDING_OK 는 `(재부팅 대기)` 표시). `-list-max`(기본 100)대를 넘으면 개수와 `ok.txt` 경로만 |
| `[재부팅하면 바뀔 값]` | 지금은 기대값(OK)이지만 다른 값이 Pending 에 걸려 있는 항목: 호스트·모델·항목·속성·현재값·Pending 값. 판정과 `ok.txt` 는 그대로. `-fail-max` 줄을 넘으면 `result.tsv` 안내 |
| `[FAIL 상세]` | **Y 로 설정할 수 있는** 항목: 호스트·모델·항목·속성·기대값·현재값. `-fail-max`(기본 200)줄을 넘으면 `fail.tsv` 안내 |
| `[설정 불가]` | UNVERIFIED · PENDING_EXISTS · MAPPING_MISSING · (설정 못 하는) PENDING_NO_JOB 항목과 사유. MAPPING_MISSING 은 속성 이름 후보도 보여 줍니다 |
| `[2순위 계정(rf.conf)으로 접속] N대` | 공용(1순위) 계정이 거부되어 벤더별 예비 계정으로 접속한 호스트(이름과 벤더만, 계정명 없음). 2.10절 |
| `[접속불가] N대` | `UNREACHABLE`·`TIMEOUT`·`BMC_ERROR`·`HTTP_ERROR` — 네트워크·포트·TLS·BMC 쪽 문제이며 **계정 문제가 아님** |
| `[계정 오류 AUTH_FAIL] N대` | 1순위·2순위 계정 모두 실패했거나 예비 계정이 없는 호스트와 사유. 계정 잠금을 막으려고 재시도하지 않음 |
| `[기타 오류]` | 위에 속하지 않는 호스트 오류(`UNSUPPORTED`·`NO_HOSTS_ENTRY` 등)와 재시도 대상 수·`retry.txt` 경로 |

**Y 를 입력하면** 점검 이후 상태를 다시 읽어 확인한 뒤 호스트당 PATCH 1회로 Pending 만 설정하고, 반영을 재조회로 확인합니다.

```text
설정 시작: 호스트 2대, 항목 3건 (재조회 후 Pending 으로만 설정, 재부팅 없음)

== BIOS Pending 설정 결과 (호스트 2대, 항목 3건) ==
APPLIED                         3건 (호스트 2대)

[적용된 호스트 (Pending 설정 확인)] 2대 → results/20261007_162818/applied.txt
  127.0.0.1:18442  127.0.0.1:18444

* 설정 결과 파일: results/20261007_162818/  (apply_result.tsv 항목별 결과, applied.txt 적용 호스트, apply_failed.txt 실패·미확인 대상(있을 때), apply_requests.txt 보낸 요청)
※ 재부팅은 하지 않았습니다. 설정은 BMC 의 Pending 까지이며, 다음 재부팅(OS 설치 등) 때 BIOS 에 반영됩니다.
※ 반영(재부팅) 후 bios_check.sh 로 재점검하십시오.
※ [Disclaimer] 설정 변경 후 랜덤한 서버 몇 대를 직접 확인해 실제 변경되었는지 확인하십시오.
```

설정 후에는 같은 명령으로 **재점검**합니다. 적용한 항목은 재부팅 전까지 `PENDING_OK`(`[OK]` 에 `(재부팅 대기)`)로 보이고, 재부팅 후에는 `OK` 가 됩니다.

```bash
bash bios_check.sh --profile VM -no-prompt     # 재점검 (묻지 않고 결과만)
```

설정이 적용되지 않은 항목은 결과 리포트의 `[적용 안 됨 · 사유별]` 에 상태와 안내가 나옵니다(상태 표는 3.6절). 설정 쓰기는 **자동 재시도하지 않습니다**(`SET_ERROR`·`APPLY_UNCONFIRMED` 는 재점검으로 먼저 확인하십시오).

#### 실제 프롬프트 사용 예시 — 조사 데이터 프로파일 `VM_research`

```bash
bash bios_check.sh                                  # 메뉴에서 VM_research 선택 (또는 --profile VM_research)
bash bios_check.sh --profile VM_research            # 점검만 됩니다 (전부 verified=N)
bash bios_check.sh --profile VM_research -from-dump dumps    # 사전조사 덤프로 BMC 접속 없이
```

아래는 합성 덤프(`testdata`) 6대를 `-from-dump` 로 점검한 실제 출력입니다. Dell R660 은 값이 맞아 `OK`, 값이 다른 HPE 는 `verified=N` 이라 `UNVERIFIED`, 프로파일에 모델 행이 없는 Lenovo SR650 V3·Cisco C220 M7·Supermicro X12 는 `MAPPING_MISSING` 이며 BMC 에서 찾은 **속성 이름 후보와 허용값**을 함께 보여 줍니다(이 값을 확인해 프로파일 행을 추가하는 절차는 [FIRST_RUN.md](FIRST_RUN.md)).

```text
프로파일: VM_research (profiles/VM_research.tsv)
모드: 덤프 읽기 (testdata), 접속 안 함

== BIOS 점검 결과 (profile=VM_research, 대상 6 / 2026-10-10 08:15) ==
OK                     1  → results/20261010_081538/ok.txt (OK·PENDING_OK 호스트 이름)
PENDING_OK             0
FAIL                   0
UNVERIFIED             2
MAPPING_MISSING        3
(덤프 읽기 모드: BMC 에 접속하지 않았고, 설정도 할 수 없습니다)

[OK] 1대
  dell-r660

[설정 불가] 15건 (호스트 5대)
  hpe-dl360gen11  HPE ProLiant DL360 Gen11  system_profile  WorkloadProfile  UNVERIFIED  기대=HighPerformanceCompute|HighPerformanceCompute(HPC)  현재=GeneralPowerEfficientCompute  (프로파일 행이 verified=N (설정하지 않음))
  hpe-dl360gen10  HPE ProLiant DL360 Gen10  llc_prefetch    MAPPING_MISSING  (프로파일 후보 속성(LlcPrefetch)이 BMC 에 없음)  후보: 없음
  lenovo-sr650v3  Lenovo ThinkSystem SR650 V3  hyper_threading  MAPPING_MISSING  (프로파일에 Lenovo ThinkSystem SR650 V3 행이 없음)  후보: Processors_HyperThreading=Enable [허용값 Enable|Disable]
  ...
```

> 위 호스트 이름과 모델은 mock 입니다. 실제 장비 값은 아직 확인하지 않았습니다. 실제 BMC 에서 처음 쓸 때는 반드시 `-dry-run` 본문을 사람이 확인한 뒤 `verified` 를 `Y` 로 바꾸십시오.

### 2.2 설정 없이 미리 보기 — `-dry-run`

```bash
bash bios_check.sh --profile VM -dry-run
```

점검 리포트 뒤에 **호스트별로 Y 를 누르면 보낼 PATCH 경로·본문(과 Dell Job)** 만 출력하고, BMC 에 아무것도 쓰지 않으며 Y/N 도 묻지 않습니다(읽기 전용 클라이언트라 쓰기가 구조적으로 불가능합니다). 미검증(`verified=N`) 모델의 FAIL 은 `[미검증 — 실제 설정 불가, 시험 출력]` 으로 따로 보여 줘서, 사람이 본문을 확인하는 데 쓸 수 있습니다.

```text
== dry-run: 보낼 요청 (BMC 에 아무것도 쓰지 않음) ==

127.0.0.1:18442 (127.0.0.1)  Dell PowerEdge R660
  [Y 응답 시 보낼 요청]
  PATCH /redfish/v1/Systems/System.Embedded.1/Bios/Settings
  본문  {"@Redfish.SettingsApplyTime":{"ApplyTime":"OnReset"},"Attributes":{"LlcPrefetch":"Enabled","LogicalProc":"Enabled"}}
  Job   POST /redfish/v1/Managers/iDRAC.Embedded.1/Jobs {"TargetSettingsURI":"/redfish/v1/Systems/System.Embedded.1/Bios/Settings"}
        (Dell: PATCH 후 자동 생성된 BIOS 설정 Job 이 보이지 않을 때만, 최대 1회. 재부팅 필드 없음)

127.0.0.1:18444 (127.0.0.1)  HPE ProLiant DL360 Gen11
  [Y 응답 시 보낼 요청]
  PATCH /redfish/v1/systems/1/bios/settings/
  본문  {"@Redfish.SettingsApplyTime":{"ApplyTime":"OnReset"},"Attributes":{"ProcHyperthreading":"Enabled"}}
  Job   없음

dry-run 요약: Y 응답 시 보낼 호스트 2대(항목 3건), 미검증 시험 출력 0대.
dry-run 이므로 BMC 에 아무것도 쓰지 않았고 설정 여부(Y/N)를 묻지 않습니다.
```

### 2.3 사전조사 — `xml.sh`

처음 만나는 모델은 BMC 에서 속성 이름·허용값을 눈으로 확인해야 프로파일에 행을 추가할 수 있습니다. (이름은 요청에 따라 `xml.sh` 로 두었지만 산출물은 JSON 입니다.)

```bash
bash xml.sh 192.0.2.10 host0002-m     # 대상을 직접 지정 (ip:포트 도 가능)
bash xml.sh                           # 대상 생략 시 user.txt 전체
bash xml.sh --compact 192.0.2.10      # 호스트당 1줄 요약
```

호스트마다 로그인 1회로 **GET 만** 보내 Redfish 트리를 좁게 순회하고(ServiceRoot, Systems, Bios, Settings, 속성 레지스트리, Managers; LogServices 등은 요청하지 않음) `dumps/` 에 JSON 으로 저장한 뒤, 사람이 읽고 옮겨 적을 수 있는 **짧은 요약**을 터미널에 출력합니다.

```text
== 127.0.0.1:18441 Dell PowerEdge R660 1.8.2 auth=session
  settings=/redfish/v1/Systems/System.Embedded.1/Bios/Settings (SettingsObject)  bios_attrs=19
  pending=없음 (settings_diff=0 jobs=0)  registry=BiosAttributeRegistry.v1_0_0
  system_profile   SysProfile = PerfOptimized [허용값: PerfPerWattOptimizedDapc | PerfPerWattOptimizedOs | PerfOptimized | Custom]
  hyper_threading  LogicalProc = Enabled [허용값: Enabled | Disabled]
  llc_prefetch     LlcPrefetch = Enabled [허용값: Enabled | Disabled]
  sub_numa_cluster SubNumaCluster = Disabled [허용값: Enabled | Disabled]
-- 합계 1대: OK 1 / PARTIAL 0 / 실패 0 | 저장 위치: dumps (index.tsv 포함)
```

**폐쇄망이라 덤프 파일은 반출할 수 없으므로, 이 요약을 사람이 읽어 전달합니다.** 요약에는 비밀번호·토큰·시리얼이 없습니다(호스트 헤더 한 줄에만 식별 이름이 나옵니다). 전달할 때 필요한 정보는 **모델(Vendor Model), BIOS 버전, 4개 표준 항목의 속성 이름·현재값·허용값·ReadOnly 표시, Settings 경로(괄호 안 출처), pending 여부** 입니다. 전달받은 값으로 `profiles/*.tsv` 에 `verified=N` 행을 추가하는 절차는 [FIRST_RUN.md](FIRST_RUN.md) 에 있습니다.

저장 위치: `dumps/<vendor>/<model>/<biosver>/<host>/redfish/v1/…` (+ `dump_meta.json`), 호스트 목록은 `dumps/index.tsv`(열: `host ip vendor model biosver path status`). 같은 호스트 폴더는 다시 실행하면 덮어씁니다.

### 2.4 모델별 BIOS 전체 비교 — `all_bios_check.sh`

표준 4개 항목이 아니라, **같은 모델 안에서 정상(기준) 호스트와 BIOS Attribute 전체를 비교**합니다. 읽기 전용이며 설정은 하지 않습니다.

> 인자 없이 터미널에서 실행하면 `bios.sh` TUI(2.0절)로 넘어가므로 아래 “대화형 흐름”(1.체크 / 2.전체비교 메뉴)은 `-diff-max`·`-list-max`·`-export-attrs` 를 함께 줄 때만 나옵니다. `-user`·`-diff`·`-ref`·`-from-dump`·`-retry-from` 을 주는 방식은 그대로입니다. 전체비교 결과를 보고 바로 수정까지 하려면 `bash bios.sh` 를 쓰십시오.

```bash
bash all_bios_check.sh                       # 터미널이면 대화형: 대상 입력 → 1.체크 / 2.전체비교 → 비교서버 입력
bash all_bios_check.sh -ref host0001-m       # 비교서버 1대를 직접 지정, user.txt 의 대상과 BIOS 전체 값 비교
bash all_bios_check.sh -user u.txt -diff diff.txt   # 목록 파일 방식(비대화형)
bash all_bios_check.sh -diff-max 10          # 나머지 인자는 biostool allcheck 에 그대로 전달
```

**대화형 흐름** (인자 없이 터미널에서 실행했을 때. `-user`/`-diff`/`-ref`/`-from-dump`/`-retry-from` 중 하나라도 주면 아래 대화 없이 곧바로 실행):

```text
대상(user.txt 파일 경로 또는 hostname, 쉼표·공백 구분) [user.txt] : 127.0.0.1:19302,127.0.0.1:19303
1. 체크      (프로파일 표준값과 비교, 다르면 설정 여부를 묻는다)
2. 전체비교  (비교서버 1대의 BIOS 전체 값과 대상을 비교, 다른 값만 리포트)
선택 [1/2] : 2
비교서버(hostname 1대) : 127.0.0.1:19301
```

- **1. 체크**는 `bios_check.sh -user <대상>` 을 그대로 실행합니다(프로파일 선택 메뉴 → 점검 → 설정 Y/N).
- **2. 전체비교**는 비교서버 1대의 BIOS 속성 전체를 읽어, 대상의 속성 전체와 비교합니다. 호스트마다 달라야 하는 값(서비스태그·MAC·시간 등)은 `ignore_attrs.txt`(없으면 내장 목록)로 뺍니다.
- 비교서버와 모델이 다른 대상은 비교하지 않고 `NO_REFERENCE` 로 알립니다(같은 모델끼리만 비교).
- 리포트 전체는 화면과 같은 내용이 `results/<일시>_all/report.txt` 로도 저장됩니다(상한 없음, 색 없음).

- `diff.txt` 에는 정상 설정값을 가진 대표 호스트의 **hostname 만** 한 줄에 하나씩 적습니다(모델은 BMC 에서 자동 조회). 모델마다 한 대 이상 적으십시오. `user.txt` 에 태그를 쓴다면 `호스트명 태그` 로 적어 같은 태그끼리 비교합니다(2.0절 “호스트 태그”).
- 기준·대상 모두 BMC 가 보고한 실제 모델을 정규화(`ProLiant DL360 Gen11` = `DL360Gen11`)해 **같은 모델끼리** 비교합니다.
- 호스트마다 값이 달라야 하는 속성(서비스태그·부팅순서·MAC 등)은 `ignore_attrs.txt`(없으면 내장 기본 목록)로 비교에서 뺍니다.
- BIOS 버전이 달라도 비교는 하고, 특이사항(`BIOS_VER_DIFF`)으로 따로 보여 줍니다.

```text
== BIOS 전체 비교 (대상 4대, 기준 2대 / 2026-10-07 16:28) ==
완전 일치                  0
차이 있음                  2  → results/20261007_162826_all/all_diff.tsv
기준 자신                  2  (같은 모델의 다른 기준이 없어 비교 안 함)

[Dell PowerEdge R660] 기준: 127.0.0.1:18441 (BIOS 1.8.2) / 대상 1대 / 완전 일치 0대 / 차이 있음 1대 (기준 자신 1대 제외)
  127.0.0.1:18442  DIFF 2, ONLY_REF 0, ONLY_HOST 0
      LlcPrefetch  기준=Enabled → 대상=Disabled
      LogicalProc  기준=Enabled → 대상=Disabled

[속성별 집계] 같은 속성이 몇 대에서 다른가 (모델 그룹별, 많은 순)
  [Dell PowerEdge R660] 비교 1대 중
    LlcPrefetch  1대 (100%)  기준 Enabled(1) → 대상 Disabled(1)
    LogicalProc  1대 (100%)  기준 Enabled(1) → 대상 Disabled(1)

* 결과 파일: results/20261007_162826_all/  (all_diff.tsv 차이 전체, summary.tsv 호스트별 요약·특이사항, retry.txt 재시도 대상, run_info.txt)
```

같은 속성이 대상의 과반에서 다르게 나오면 기준 호스트의 값이 예외일 수 있으니 기준을 다시 확인하라는 안내가 `[속성별 집계]` 에 붙습니다.

**비교서버 모드(`-ref`, 대화형 2번)의 리포트** — 호칭이 "비교서버" 이고, 양쪽 방향의 차이를 모두 보여 줍니다. 아래는 mock BMC 3대(비교서버 1, 같은 대상 1, ProcTurbo 만 다른 대상 1)와 mock BMC 대상 1대(`Sriov` 없음 + `OnlyOnTarget` 추가)의 실제 출력입니다.

```text
== BIOS 전체 비교 (대상 2대, 비교서버 1대 / 2026-10-13 08:56) ==
완전 일치                  1
차이 있음                  1  → results/20261013_085622_all/all_diff.tsv

[HPE ProLiant DL360 Gen11] 비교서버: 127.0.0.1:19301 (BIOS U54 v1.40 (01/15/2025)) / 대상 2대 / 완전 일치 1대 / 차이 있음 1대
  127.0.0.1:19303  DIFF 1, ONLY_REF 0, ONLY_HOST 0
      ProcTurbo  비교서버=Enabled → 대상=Disabled
```

```text
  127.0.0.1:19304  DIFF 0, ONLY_REF 1, ONLY_HOST 1
      Sriov         비교서버=Enabled → 대상=<없음>  (비교서버에만 있음)
      OnlyOnTarget  비교서버=<없음> → 대상=x  (대상에만 있음)
```

대상이 모두 같으면 한 줄이 맨 위에 붙습니다.

```text
== BIOS 전체 비교 (대상 1대, 비교서버 1대 / 2026-10-13 08:57) ==
모두 동일: 대상 1대의 BIOS 값이 (제외 속성을 뺀) 비교서버와 전부 같습니다.
완전 일치                  1
차이 있음                  0  → results/20261013_085750_all/all_diff.tsv
```

- 한 속성에서 값이 다르면 `비교서버=a → 대상=b`, 한쪽에만 있는 속성은 `(비교서버에만 있음)` / `(대상에만 있음)` 로 방향을 말로 표시합니다. `all_diff.tsv` 에는 같은 내용이 `DIFF` / `ONLY_REF` / `ONLY_HOST` 로 들어갑니다.
- 비교서버를 읽지 못하면(접속 불가·계정 오류) 그 모델의 대상은 비교하지 못하고 `[비교서버 오류]` 로 알립니다.

#### 2.4.1 설정값(JSON)을 뽑아 눈으로 비교 — `bios_export.sh`

리포트는 **다른 값만** 보여 줍니다. 비교서버와 대상서버의 BIOS 속성 **전체**를 나란히 보고 싶으면 JSON 으로 뽑습니다. 읽기 전용이며(서버당 GET 4번, 로그인 1회) 추가 접속 없이 읽은 값을 파일로 저장할 뿐입니다.

```bash
bash bios_export.sh <비교서버> <대상1> <대상2>    # hostname / IP / IP:포트
bash bios_export.sh <비교서버>                    # 대상은 user.txt
```

- 호스트마다 `results/<일시>_all/attrs/<호스트>.json`(호스트 이름의 `:` 등은 `_` 로 바뀜)이 만들어집니다. 안에는 호스트·모델·BIOS 버전과 속성 전체(이름 순 정렬)만 있고 비밀번호·토큰은 없으며 권한은 0600 입니다.
- 같은 실행의 차이 리포트(`report.txt`, `all_diff.tsv`)도 함께 나옵니다.
- 직접 쓰려면 `biostool allcheck -ref <비교서버> -export-attrs`(옵션 없이는 저장하지 않음).

비교하는 법(실행이 끝나면 같은 명령이 안내됩니다):

```bash
cd results/<일시>_all/attrs
diff -u <비교서버>.json <대상>.json | less
diff -y -W 200 --suppress-common-lines <비교서버>.json <대상>.json | less
vimdiff <비교서버>.json <대상>.json
```

첫 줄의 `host`·`ip` 는 서버마다 달라서 항상 다르게 나옵니다. 아래 `attributes` 의 차이만 보시면 됩니다.

### 2.5 저장된 덤프로 오프라인 실행 — `-from-dump`

BMC 에 접속하지 않고 `xml.sh` 가 저장한 덤프를 읽어 같은 판정을 합니다(비밀번호 복호화도 하지 않으므로 `pass.enc`·`key.bin` 불필요). 설정은 할 수 없습니다(Y/N 도 묻지 않음).

```bash
bash xml.sh                                          # (먼저) 대상 전체 덤프 저장
bash bios_check.sh --profile VM -from-dump dumps     # 점검
bash bios_check.sh --profile VM -from-dump dumps -dry-run   # 덤프 시점 기준으로 보낼 요청 계산
bash all_bios_check.sh -from-dump dumps              # 전체 비교 (diff.txt 와 user.txt 의 모든 호스트 덤프가 있어야 함)
```

덤프 폴더 이름(호스트 이름)이 대상 이름과 같아야 하며, 없으면 그 호스트는 `NO_DUMP` 입니다. Dell 의 `PENDING_OK` 는 개별 Job 상세가 덤프에 없어 BIOS 설정 Job 존재를 확인할 수 없으므로 `Job 을 확인하지 못했습니다` 경고가 붙는 것이 정상입니다.

### 2.6 실패 건만 다시 — `-retry-from`

일시 오류(`UNREACHABLE`·`TIMEOUT`·`BMC_ERROR`)와 차단기가 건너뛴 `SKIPPED_AUTH_STOP` 호스트는 결과 폴더의 `retry.txt` 에 모입니다(`AUTH_FAIL` 은 계정부터 고쳐야 하므로 넣지 않음). 이전 결과 폴더를 지정하면 그 대상만 다시 점검하고 **이전 결과와 병합**합니다.

```bash
bash bios_check.sh --profile VM -retry-from results/20261007_162934/        # 폴더 또는 그 안의 retry.txt 경로
bash all_bios_check.sh -retry-from results/20261007_162826_all/
```

```text
== BIOS 점검 결과 (profile=VM, 대상 1 / 2026-10-07 16:29) ==
OK                     1  → results/20261007_162940/ok.txt (OK·PENDING_OK 호스트 이름)
...
* [재시도 병합] 이전 결과: results/20261007_162934/
  재시도 1대 → 복구 1대 / 여전히 일시오류 0대 (→ merged_retry.txt) / 다른 오류 0대
  병합본 전체 3대: FAIL 1, OK 2
  병합 파일: results/20261007_162940/ (merged_result.tsv · merged_ok.txt · merged_retry.txt · merged_run_info.txt)
```

- `-retry-from` 과 `-user` 는 함께 쓸 수 없습니다. 폴더에 `merged_retry.txt` 가 있으면(재시도 결과 폴더) 그것을 읽으므로 재시도를 여러 번 이어 갈 수 있습니다.
- 이전 결과 폴더는 읽기만 합니다. 이전 결과의 재시도 대상이 아닌 호스트 행은 한 글자도 바꾸지 않습니다. 같은 프로파일로 실행해야 합니다.
- 재시도 목록이 없거나 비어 있으면 `재시도할 대상이 없습니다` 를 출력하고 정상 종료합니다.
- `retry.txt` 는 그대로 `-user` 로 넘겨 다시 실행할 수도 있습니다.

**AUTH_FAIL 차단기.** 모든 호스트가 같은 공통 계정을 쓰므로, 비밀번호가 틀린 채 수천 대에 로그인하면 계정이 잠깁니다. 그래서 처음 `auth_fail_stop`(기본 3)대는 한 대씩 접속해 로그인이 한 번이라도 성공하면 그때부터 병렬로 처리하고, 전부 AUTH_FAIL 이면(또는 병렬 중 누적 AUTH_FAIL 이 그 수에 이르면) 새 호스트 접속을 멈추고 나머지를 `SKIPPED_AUTH_STOP` 으로 기록합니다.

```text
기타 오류                  3  (AUTH_FAIL 2, SKIPPED_AUTH_STOP 1)
!! 계정 잠금 방지를 위해 2대에서 AUTH_FAIL → 나머지 1대 중단. 계정/비밀번호 확인 후 retry.txt 로 재실행
```

### 2.7 결과 파일 위치와 컬럼

결과 폴더는 실행 위치 기준 `results/` 아래에 만들어집니다(`conf` 의 `result_dir`). 모든 결과 파일은 권한 0600 이고 비밀번호·토큰은 들어 있지 않습니다. 같은 초에 또 실행하면 폴더 이름 끝에 `_2`, `_3` 이 붙습니다.

| 파일 | 만드는 쪽 | 내용 |
|---|---|---|
| `results/<YYYYMMDD_HHMMSS>/result.tsv` | check | 호스트×항목 1행 전체 결과 |
| `…/ok.txt` | check | 모든 항목이 OK/PENDING_OK 인 호스트 이름 |
| `…/fail.tsv` | check | FAIL·UNVERIFIED·PENDING_EXISTS·MAPPING_MISSING·PENDING_NO_JOB 항목 행(같은 열) |
| `…/retry.txt` | check·allcheck | 재시도 대상 입력 원문(그대로 `-user` 로 사용 가능) |
| `…/run_info.txt` | 모두 | 실행 요약: 프로파일·시각·모드·대상 수·상태별 집계·BMC 호출 수(세션 생성 N, GET N) |
| `…/mapping_missing/` | check | MAPPING_MISSING 모델의 덤프 1대분 + `index.tsv` + `summary.txt`(사람이 읽고 프로파일에 행을 추가) |
| `…/profile_summary.csv` · `profile_wide_hosts_*.csv` · `profile_wide_attrs_*.csv` · `profile_long.csv` | bios | 프로파일 결과 CSV 4종(UTF-8 BOM, 2.0절) |
| `…/compare_*.csv` (위와 같은 4종) | bios | 전체비교 결과 CSV (전체비교를 했을 때만) |
| `<호출한 폴더>/check.res_<user>` (`-auto` 는 `check.res_<user>_postapply` 도) | bios `-auto`/`-auto-check` | auto_setup 이 읽는 호스트별 한 줄 결과(2.0절). `results/` 가 아니라 호출한 폴더에 만들어짐 |
| `…/apply_result.tsv` | 설정(Y) | 항목별 설정 결과 |
| `…/applied.txt` | 설정(Y) | Pending 반영을 재조회로 확인한(APPLIED) 호스트 |
| `…/apply_failed.txt` | 설정(Y) | 실패·미확인·접속 못 한 대상(있을 때만) |
| `…/apply_requests.txt` | 설정(Y) | 실제로 보낸 PATCH·Job 요청과 결과 |
| `…/merged_*` | `-retry-from` | 병합 결과(check: `merged_result.tsv`·`merged_ok.txt`·`merged_retry.txt`·`merged_run_info.txt`, allcheck: `merged_summary.tsv`·`merged_all_diff.tsv`·…) |
| `results/<일시>_all/all_diff.tsv` | allcheck | 차이가 있는 속성만 한 행씩 |
| `…_all/summary.tsv` | allcheck | 호스트별 요약 한 행 |
| `dumps/index.tsv`, `dumps/<vendor>/…` | dump | 덤프 목록과 JSON |

**`result.tsv` 열** (탭 구분, 호스트 단위 오류는 `std_name` 이 `-` 인 한 행):

| 열 | 의미 |
|---|---|
| `hostname` | 보고용 이름. 입력의 `-m` 을 뗀 기본 이름(IP 로 입력하면 IP, 포트가 있으면 `:포트` 포함) |
| `ip` | 접속한 BMC 주소 |
| `profile` | 사용한 프로파일 이름 |
| `vendor` / `model` / `bios_version` | BMC 가 보고한 값(알 수 없으면 `-`) |
| `protocol` | 항상 `json-redfish` (UCSM 점검의 `ucsm_result.tsv` 와 열 구성을 맞춤) |
| `mgmt_version` | BMC 관리 컨트롤러 식별: Manager 의 `Model` + `FirmwareVersion`(예 `iLO 5 2.99`). 점검이 끝난 호스트마다 Manager 를 1회 더 읽고, 못 읽으면 `-`. **v0.1.0 의 12열 `result.tsv` 는 `protocol`·`mgmt_version` 이 없는 형식이며 `-retry-from` 이 읽어 새 형식으로 병합합니다** |
| `std_name` | 표준 항목 이름(`system_profile`, `hyper_threading`, `llc_prefetch`, `sub_numa_cluster` + 프로파일이 추가한 항목) |
| `attribute` | BMC 의 실제 속성 이름 |
| `expected` | 프로파일의 기대값(`A\|B` 면 원문 그대로) |
| `current` | BMC 현재값 |
| `pending` | 그 속성의 Pending 값(없으면 `-`) |
| `result` | 상태(3.6절) |

**`apply_result.tsv` 열:** `host ip vendor model std_name attribute expected status detail`.
**`all_diff.tsv` 열:** `model ref_host host bios_version ref_bios_version attribute ref_value host_value status`(`status` = DIFF / ONLY_REF / ONLY_HOST, 없는 쪽 값은 `<없음>`, 빈 문자열은 `""`).
**`summary.tsv` 열:** `host ip model ref_host bios_version ref_bios_version compared ignored diff only_ref only_host status notes`.

### 2.8 mock 서버로 연습하기 (실서버 아님)

`mockbmc.sh` 는 `testdata/` 의 **합성 Redfish 트리**를 BMC 처럼 서빙하는 개발·검증용 서버입니다(빌드 완료 `bin/mockbmc`·`bin/mockbmc_os6` 가 저장소에 있어 Go 없이 바로 실행되며, 바이너리가 없을 때만 go 로 빌드). 실제 서버에 쓰기 전에 흐름을 익히는 용도이며 임시 conf 를 따로 쓰는 방법은 [사용법.txt](사용법.txt) 의 “mock 연습” 에 있습니다. testdata 의 설명과 한계는 [testdata/README.md](testdata/README.md) 를 보십시오.

`mockucsm`(`cmd/mockucsm`·`internal/mockucsm`)은 Cisco UCSM/CIMC XML API 를 흉내 내는 mock 입니다. `aaaLogin`·`configResolveClass`·`aaaLogout` 만 응답하고 `configConfMo` 등 나머지는 errorCode 로 거절하며, 서버 정의(JSON)는 합성 값입니다. `testcase/demo_env.sh` 가 Redfish mock 과 함께 띄웁니다. 빌드 완료 `bin/mockucsm`·`bin/mockucsm_os6` 가 필요합니다(없으면 `go build -o bin/mockucsm ./cmd/mockucsm`).

### 2.9 Cisco UCSM 점검 (읽기 전용) — `ucsm_check.sh`

UCSM 이 관리하는 블레이드(B200 M4/M5, B480 M5, X210c M7 등)는 Redfish 가 없어 `bios_check.sh` 로는 `UNSUPPORTED` 가 됩니다. 이 블레이드는 `ucsm_check.sh` 로 UCSM XML API 를 읽어, 프로파일(`profiles/<이름>.tsv`, 기본 VM)의 `# [xml]` 구역 기대값과 비교합니다. **읽기 전용이며 설정 기능이 없습니다.**

> `bios.sh` 도 같은 XML 점검을 씁니다. Redfish 대상과 섞어 점검하려면 `ucsm_check.sh` 대신 `bash bios.sh`(2.0절 “Cisco(XML) 혼합 대상”)를 쓰십시오. `ucsm_check.sh` 는 **UCSM 주소만 적은 목록**을 XML 로만 점검하는 독립 도구이고, `bios.sh` 는 호스트 이름(`hostname-m`)의 관리 주소로 접속해 서비스 프로파일 이름으로 서버를 고릅니다.

```bash
bash ucsm_check.sh                                # user.txt 의 UCSM 주소를 점검
bash ucsm_check.sh -user ucsm.txt -list-max 50    # 나머지 인자는 biostool ucsm 에 그대로 전달
```

- `user.txt` 의 한 줄은 블레이드 BMC 가 아니라 **UCSM(Fabric Interconnect VIP) 주소**입니다. 계정은 `bios.conf` 의 `user`, 비밀번호는 `bash encrypt.sh` 로 만든 `pass.enc` 를 씁니다(읽기 전용 계정 권장).
- UCSM 에 보내는 호출은 `POST https://<UCSM>/nuova` 의 `aaaLogin` → `configResolveClass`(computeBlade·computeRackUnit·lsServer, 그리고 `# [xml]` 구역의 `bios*` 클래스마다 1회) → `aaaLogout` 뿐입니다. 그 밖의 요청은 전송 전에 코드가 막습니다.
- 결과는 `results/<일시>/ucsm_result.tsv` 에 쓰며 Redfish 의 `result.tsv` 와 섞지 않습니다. 열: `ucsm_host ip protocol mgmt_version server_dn vendor model std_name xml_class attribute expected current result`. 서버·항목마다 1행이고, 호스트 단위 오류는 `server_dn`·`std_name` 이 `-` 인 1행입니다.
- 항목 판정: `OK` · `FAIL` · `UNVERIFIED` · `MAPPING_MISSING` · `UNSUPPORTED`. 호스트 오류: `AUTH_FAIL` · `UNREACHABLE` · `TIMEOUT` · `XML_ERROR`. 저장소 프로파일의 `# [xml]` 행에는 `verified=Y` 가 없어서 불일치는 모두 `UNVERIFIED` 로 보입니다.
- 기대값은 `-profile <이름>`(기본 VM)의 `# [xml]` 구역입니다 (`-xml-map` 과 `standard_bios_map_xml.tsv` 는 없어졌습니다). `-dry-run`, `-from-dump`, `-retry-from` 과 `retry.txt` 는 없습니다(`ucsm` 이 이 옵션을 거부합니다). 실패한 UCSM 은 `-user` 로 그 주소만 다시 실행하십시오.

실제 프롬프트 사용 예시입니다(합성 mock UCSM 1대, 블레이드 3대를 `bash ucsm_check.sh` 로 점검한 실제 출력이며 호스트가 `127.0.0.1:포트` 로 보이는 것은 mock 이라서입니다). `system_profile` 은 조사 데이터에 후보가 둘(`vpCPUPerformance=hpc`, `vpEnergyPerformance=performance`)이라 **둘 다 각각 별도 항목으로 점검**합니다.

```text
UCSM XML 기대값: profiles/VM.tsv # [xml] 구역 (행 12개, 조회 클래스 3개: biosVfCPUPerformance, biosVfIntelHyperThreadingTech, biosVfProcessorEnergyConfiguration)
대상은 UCSM(Fabric Interconnect VIP) 주소입니다. 호출: aaaLogin → configResolveClass(읽기) → aaaLogout

== UCSM BIOS 점검 결과 (XML API, 읽기 전용 / 2026-10-10 08:36) ==
대상 UCSM 1개 (점검 완료 1개, 오류 0개), 서버(블레이드) 3대
항목 판정:
  OK                     2
  FAIL                   0
  UNVERIFIED             3
  MAPPING_MISSING        8
  UNSUPPORTED            1

[UNVERIFIED] 서버 2대 (항목 3건)
  127.0.0.1:38271  sys/chassis-1/blade-1  UCSB-B200-M5
    hyper_threading  biosVfIntelHyperThreadingTech.vpIntelHyperThreadingTech  기대=enabled  현재=disabled  (매핑 행이 verified=N)
  127.0.0.1:38271  sys/chassis-1/blade-2  UCSX-210C-M7
    system_profile   biosVfCPUPerformance.vpCPUPerformance  기대=hpc  현재=platform-default  (매핑 행이 verified=N; 플랫폼 기본값이라 실제 적용값은 biosPlatformDefaults 확인 필요)
    system_profile   biosVfProcessorEnergyConfiguration.vpEnergyPerformance  기대=performance  현재=balanced-energy  (매핑 행이 verified=N)

[MAPPING_MISSING] 항목 8건 (모델·항목별)
  UCSB-B200-M5  llc_prefetch  (매핑 TSV 에서 UNMAPPED (none_of_candidates)) — 서버 1대
  UCSB-B200-M6  system_profile  (매핑 TSV 에 UCSB-B200-M6 의 system_profile 행이 없음) — 서버 1대
  ...

[UNSUPPORTED] 항목 1건 (모델·항목별)
  UCSX-210C-M7  hyper_threading  biosVfIntelHyperThreadingTech.vpIntelHyperThreadingTech  (biosVfIntelHyperThreadingTech 에 속성 vpIntelHyperThreadingTech 이(가) 없음) — 서버 1대

* 결과 파일: results/20261010_083617/ucsm_result.tsv
```

결과 파일 `ucsm_result.tsv` 의 일부입니다(탭 구분, 열은 위 설명 순서).

```text
ucsm_host        ip         protocol  mgmt_version  server_dn              vendor  model         std_name        xml_class                           attribute             expected     current           result
127.0.0.1:38271  127.0.0.1  xml       UCSM          sys/chassis-1/blade-1  Cisco   UCSB-B200-M5  system_profile  biosVfCPUPerformance                vpCPUPerformance      hpc          hpc               OK
127.0.0.1:38271  127.0.0.1  xml       UCSM          sys/chassis-1/blade-1  Cisco   UCSB-B200-M5  system_profile  biosVfProcessorEnergyConfiguration  vpEnergyPerformance   performance  performance       OK
127.0.0.1:38271  127.0.0.1  xml       UCSM          sys/chassis-1/blade-1  Cisco   UCSB-B200-M5  hyper_threading biosVfIntelHyperThreadingTech       vpIntelHyperThreadingTech enabled  disabled          UNVERIFIED
```

한계:

- BIOS 정책(`org-root/.../bios-prof-*`)은 보지 않고, **서버에 실제 적용된 값**(`<서버 dn>/bios/bios-settings/…`)만 봅니다.
- `biosPlatformDefaults` 를 조회하지 않습니다. 현재값이 `platform-default` 이면 실제 값은 확인되지 않으며, OK 로 추측하지 않고 사유에 확인 안내를 붙입니다.
- 세션 갱신이 없습니다. 긴 실행 중 세션이 만료(errorCode 552 등)되면 해당 항목이 `UNSUPPORTED` 로 보일 수 있습니다.
- 랙 서버(computeRackUnit)는 대상이 아닙니다.
- **실제 UCSM 에 접속해 본 적이 없습니다.** 응답 형태, 블레이드 dn·PID 매칭, 실효 설정 위치는 [FIRST_RUN.md](FIRST_RUN.md) 의 확인 항목 18~25 입니다.

### 2.10 2순위 계정 (`/etc/rf_tool/rf.conf`)

공용(1순위) 계정이 일부 BMC 에 아직 없을 때를 위한 **예비 계정**입니다. 파일이 없으면 이 기능은 꺼져 있고 동작은 이전과 완전히 같습니다.

```bash
sudo mkdir -p /etc/rf_tool
sudo vi /etc/rf_tool/rf.conf          # 아래 형식으로 계정명만 작성 (비밀번호는 적지 않음)
sudo chmod 600 /etc/rf_tool/rf.conf   # root 만 읽기 (그룹/기타에 열려 있으면 경고)

# 비밀번호는 벤더별로 암호화해 도구 폴더의 rf.enc 에 저장 (pass.enc 와 같은 key.bin, 권한 600)
bash encrypt.sh rf                    # rf.conf 에 <vendor>_user 가 있는 벤더를 차례로 묻는다
bash encrypt.sh rf dell               # Dell 비밀번호만 갱신 (rf.enc 의 다른 벤더 항목은 그대로)
bash encrypt.sh rf hpe                # HPE 비밀번호만 갱신
bash bios.sh encrypt rf lenovo        # bios.sh 로도 같음
```

```text
# /etc/rf_tool/rf.conf — key=value, # 주석. 벤더별 예비 계정의 계정명
dell_user=...
hpe_user=...
lenovo_user=...
# supermicro_user , cisco_user , cray_user 도 같은 형식
```

비밀번호 입력은 터미널에서 직접 합니다: 글자마다 `*` 만 표시하고, 붙여넣기로 보이는 입력은 거부하며, 두 번 입력이 같을 때만 저장합니다(`bash bios.sh passwd` 의 새 비밀번호 입력과 같은 규칙). 비밀번호는 명령행 인자로 받지 않으므로 화면·`ps`·쉘 히스토리에 남지 않습니다.

| 항목 | 내용 |
|---|---|
| 키 | rf.conf: `<vendor>_user` (`vendor` = `dell` `hpe` `lenovo` `supermicro` `cisco` `cray`). 그 밖의 키·`key=value` 가 아닌 줄은 오류. `user` 가 있는데 rf.enc 에도 평문 `<vendor>_pass` 에도 비밀번호가 없으면 오류 |
| 비밀번호 파일 | `bios.conf` 의 `rf_enc_file`(기본 `rf.enc`, `pass.enc` 와 같은 폴더), `key_file`(기본 `key.bin`)로 복호화. 벤더마다 한 줄(`<vendor>=<암호문>`)씩 따로 암호화. 없으면 평문 호환만 씀. 키가 맞지 않거나 형식이 깨졌으면 오류(비밀번호 값은 출력 안 함). `update.sh` 가 지우지 않음(KEEP), `.gitignore` 제외 |
| 평문 호환(과도기) | rf.conf 에 예전 형식의 평문 `<vendor>_pass=...` 가 남아 있으면 `경고:` 한 줄(키 이름만, 값 없음) 후 그대로 씀. 같은 벤더가 rf.enc 에도 있으면 **rf.enc 우선**. `bash encrypt.sh rf <벤더>` 로 옮긴 뒤 평문 줄은 지우십시오 |
| 경로 | 기본 `/etc/rf_tool/rf.conf`. `-rf-conf <경로>` 또는 환경변수 `RF_TOOL_CONF` 로 바꿈(플래그가 우선). 명시했는데 파일이 없으면 `알림` 한 줄만 출력하고 기능을 끔 |
| 시도 조건 | 1순위(`bios.conf` 의 `user` + `pass.enc`) 로그인이 **401 인증 실패일 때만**. 연결 거부·타임아웃·5xx 같은 인증 외 실패에는 시도하지 않음 |
| 벤더 식별 | 비인증 ServiceRoot(`/redfish/v1`)의 `Vendor` → `Oem` 키 → `Product` → `Name` 순서. 식별하지 못하거나 rf.conf 에 그 벤더 계정이 없으면 시도하지 않음(다른 벤더 계정을 돌려가며 넣지 않음) |
| 횟수 | 호스트당 예비 계정 **1회**, 재시도 없음. 둘 다 실패면 최종 `AUTH_FAIL`. 한 번 실행(점검+Y 적용)에 같은 BMC 에 인증 시도는 최대 4회(단계마다 2회) — BMC 잠금 정책은 [FIRST_RUN.md](FIRST_RUN.md) 확인 항목 |
| 차단기 | **웜업(처음 `auth_fail_stop` 대) 동안** 예비 계정으로만 붙는 호스트는 `auth_fail_stop` 집계에서 AUTH_FAIL 처럼 셈 — 공용 계정(비밀번호)이 틀렸는데 예비 계정이 가려 주는 상황을 막기 위함. 웜업 중 1순위로 한 번이라도 성공하면 이후 예비 계정 사용은 세지 않음(일부 BMC 만 공용 계정이 없는 정상 상황) |
| 결과 | 리포트의 `[2순위 계정(rf.conf)으로 접속] N대` 구역, 결과 폴더의 `fallback_login.txt`(호스트 이름만, 0600), `run_info.txt` 의 `2순위 계정(rf.conf)으로 접속: N` 줄. `result.tsv` 열(14열)은 바뀌지 않음 |
| 비밀번호 | 어떤 출력·로그·결과 파일에도 싣지 않음. 리포트에는 벤더만 나오고 계정명도 나오지 않음 |

#### 서버별 관리자 계정 (`host:<호스트>_user`) — 나중에 특정 서버만 수동으로

처음에는 벤더 단위 계정(`<vendor>_user`)으로 자동으로 만듭니다. 공장 기본값 그대로인 새 서버처럼 **벤더 계정이 안 되는 서버만** rf.conf 에 서버별 관리자를 적어 두면, 그 서버는 벤더 계정 대신 그 계정을 씁니다(점검·cron·`account create`·`fix` 모두). 같은 벤더의 다른 서버는 벤더 계정을 그대로 씁니다.

```bash
# 1) rf.conf 에 서버마다 한 줄 (호스트는 user.txt·todo 에 적힌 그대로, 또는 hostname·IP. 대소문자 무시)
echo 'host:srv-a12-m_user=Administrator' | sudo tee -a /etc/rf_tool/rf.conf
# 2) 그 서버 관리자 비밀번호를 rf.enc 의 host:<호스트> 항목에 저장 (벤더 항목은 그대로)
bash encrypt.sh rf-host srv-a12-m      # 한 대
bash encrypt.sh rf-host                # rf.conf 에 host:..._user 가 있는 서버를 차례로 묻는다
# 3) 다시 만들기 (todo·로그를 그대로 대상으로)
bash bios.sh account -from mgmt_account_todo.txt
```

| 항목 | 내용 |
|---|---|
| 우선순위 | 서버별 계정이 있으면 **그것만** 1회 시도합니다(벤더 계정으로 바꿔 다시 시도하지 않음 — 잠금 방지). 벤더를 식별하지 못한 BMC 에도 씁니다. 줄을 지우면 다시 벤더 계정을 씁니다 |
| 비밀번호 없음 | `host:<호스트>_user` 만 있고 rf.enc 에 비밀번호가 없으면 **그 서버만** 건너뛰고(벤더 계정으로 시도) `경고:` 한 줄을 남깁니다 — 서버 한 대 설정 실수로 점검·cron 전체가 멈추지 않게. cron 은 이 경고를 `mgmt_account.log` 에 남깁니다 |
| 결과 표시 | 서버별 계정도 안 되면 사유가 `2순위 계정도 실패 (서버별 계정)` 입니다 |
| 크기 | rf.conf·rf.enc 상한 1MB (서버 수천 대 분량) |

**접속불가와 계정 오류는 다른 구역입니다.** 포트가 닫혔거나 응답이 없는 호스트는 `[접속불가]`, 계정이 거부된 호스트는 `[계정 오류 AUTH_FAIL]` 로 나뉘므로 “계정 문제로 보이지만 사실은 네트워크” 를 구분할 수 있습니다.

**보안 주의.** rf.enc 는 key.bin 과 짝입니다 — 둘이 함께 유출되면 풀 수 있으므로 둘 다 권한 600 을 지키고 저장소·백업·티켓·메신저에 올리지 마십시오. rf.conf(계정명)도 `chmod 600` 을 권장합니다. 예비 계정은 가능한 한 권한이 낮은(BIOS 설정만 가능한) 계정으로 만들고, 쓰고 나면 해당 BMC 에 공용 계정을 등록해 예비 계정 접속이 사라지게 하십시오.

**벤더 식별의 한계(위험).** 벤더는 인증 전 ServiceRoot 응답만으로 정합니다. 1순위를 거부하고 `{"Vendor":"Dell"}` 같은 응답을 돌려주는 상대(TLS 검증을 끈 기본 설정에서의 중간자, 침해된 BMC, `user.txt` 에 잘못 들어간 주소)에게는 해당 벤더의 예비 비밀번호가 넘어갈 수 있습니다. 신뢰하는 관리망에서만 쓰고, 벤더별 예비 비밀번호는 서로 다르게 두십시오. 점검 후 Y 적용·dry-run 은 같은 규칙으로 BMC 에 다시 로그인하므로 한 번 실행에 인증 시도가 늘어납니다(위 표의 “횟수”).

> 1순위 계정이 BMC 에 **아예 없을 때** 만들어 주는 기능(점검 끝의 Y/n)과 비밀번호 변경 기능은 2.12절입니다.

### 2.11 테스트케이스 — `testcase/rf_fallback_case.sh`

2순위 계정·접속불가 구분·설정 표기 선택을 **직접 돌려 볼 수 있는** 시험입니다. 실제 BMC 에는 접속하지 않고 `127.0.0.1` 의 포트 19101~19106 에 mock BMC(`bin/mockbmc`)를 띄우며, Go 가 필요 없습니다(bash 와 기본 coreutils 만). 임시 폴더에 설정을 만들고 `-rf-conf` 로 임시 rf.conf 를 지정하므로 `/etc/rf_tool/rf.conf` 는 건드리지 않고, 끝나면 mock 과 임시 폴더를 정리합니다.

```bash
bash testcase/rf_fallback_case.sh          # 실행 (시나리오별 PASS/FAIL 과 종합, 실패 시 종료코드 1)
bash testcase/rf_fallback_case.sh -v       # biostool 출력 전체도 보기
RF_FORCE_OS6=1 bash testcase/rf_fallback_case.sh   # 커널과 무관하게 *_os6 바이너리로 시험
```

| # | 대상(mock) | 상황 | 기대 결과 |
|---|---|---|---|
| 1 | 19101 Dell R660 | 1순위 계정 정상 | 일반 점검(OK), 2순위 목록에 없음 |
| 2 | 19102 HPE DL360 Gen11 | 1순위는 거부, 예비(`hpe_user`)만 유효 | 점검 진행, `[2순위 계정(rf.conf)으로 접속]` 과 `fallback_login.txt` 에 표시 |
| 3 | 19103 Lenovo SR650 V3 | 1순위·예비 모두 무효 | `[계정 오류 AUTH_FAIL]` |
| 4 | 19104 (아무도 안 들음) | 접속 불가 | `[접속불가]` 에만 표시(계정 오류와 구분) |
| 5 | 19105 Supermicro X12 | 1순위 정상, 값이 다름(기대 `Performance`/현재 `Custom`, `verified=N`) | 해당 항목 `UNVERIFIED` |
| 6 | 19106 Lenovo(Hyper-Threading 현재값 `Disable`) | 프로파일 `Enabled\|Enable`, `-dry-run` | 보낼 본문에 `"Processors_HyperThreading":"Enable"`(`Enabled` 아님) |
| 7 | 19107 HPE (계정 서비스 켠 mock) | 1순위 계정이 없음, 빈 입력 = 기본 Y | `[CREATED]`, 비밀번호 비노출, 이후 점검이 1순위 계정으로 접속 |
| 8 | 19107 (7 의 뒤) | 같은 id 가 이미 있음 | 다시 만들지 않음 |
| 9 | 19108 Dell (슬롯 방식, POST 불가) | 빈 슬롯 PATCH | `[CREATED]`, 방식 `PATCH` |
| 10 | 19109 HPE (새 계정 로그인 거부) | 생성 후 검증 실패 | `[VERIFY_FAIL_ROLLED_BACK]` (만든 계정만 되돌림) |
| 11 | 19107 | `account change -dry-run` | `[WOULD_CHANGE]` (새 비밀번호 입력 없음, 쓰기 없음) |

> 시나리오 2 는 mock 에 `-open-serviceroot` 플래그를 붙여 실행합니다(스크립트가 자동으로 붙임). mock 은 기본으로 비인증 ServiceRoot 를 401 로 막아 벤더 식별이 안 되기 때문입니다. 자세한 설명은 [testcase/README.md](testcase/README.md).
> 시나리오 7~11 은 `auth_info` 가 실행하며(`/opt/auth_info` 가 아니면 `AUTH_INFO_HOME=<폴더>`, 없으면 SKIP) mock 의 `-accounts` 계층(계정 서비스)을 씁니다. 비밀번호 **변경의 실제 입력**(별표 표시·붙여넣기 거부)은 터미널이 필요해 스크립트가 시험하지 않으므로 2.12절 절차로 직접 해 보십시오.

### 2.12 1순위 계정 생성·비밀번호 변경 — `auth_info` (`account_create.sh`)

> **2026-12-24 부터 이 절의 기능은 모두 `auth_info` 가 실행합니다.** 아래의 `bash bios.sh account|access|fix|passwd`, `account_*.sh` 명령은 그대로 써도 되고, 실제로는 `auth_info create|verify|fix|passwd` 가 이 폴더의 `bios.conf`·비밀번호 파일·`user.txt` 로 돕니다. 상태 파일(`state/`)·`mgmt_account_todo.txt`·`mgmt_account_hold.txt`·cron 로그와 `account_result.tsv` 는 `auth_info` 폴더에 생깁니다(예전 기록은 처음 한 번 복사). cron 로그는 달마다 `mgmt_account_<년월>.log` 로 나뉩니다. 설치: `auth_info-dist` 브랜치의 `bash install.sh`.

1순위 계정(`bios.conf` 의 `user` + `pass.enc` 의 비밀번호)이 일부 BMC 에 없을 때 **같은 id/pw 의 관리자 계정을 만들고**(create), 필요하면 **비밀번호를 바꿉니다**(change). 확정 사양은 [ACCOUNT_SPEC.md](ACCOUNT_SPEC.md), 벤더별 API 근거는 `id_json/<벤더>/` 입니다.

**점검 순서·자동 실행.** `account create` 는 vendor admin 으로 먼저 로그인해 계정 목록을 읽고, `user1` 이 목록에 있을 때만 `user1` 로 로그인해 봅니다. `-y` 는 묻지 않고 생성하고, 덮어쓰기는 `-overwrite` 를 함께 줘야 합니다. user1 비밀번호가 의심되면(user1 로그인이 된 서버가 한 대도 없고 거부가 `auth_fail_stop`(기본 3)대 이상) `-y` 는 user1 을 만들지도 덮어쓰지도 않습니다. `-y` 없이 실행해 서버 수를 입력하십시오. **한계:** 거부가 3대 미만이거나 한 대라도 로그인되면 이 보호가 꺼지므로, 전체 실행 전에 서버 1대에 의도한 비밀번호로 직접 로그인해 확인하십시오. `bin/auth_info` 에서 `r`(지금 분류 자동 재실행)·`R`(전체 자동 재실행)·`c`(1회 생성)·`m`(설정)·`o`(결과 선택)를 쓸 수 있습니다(`?` 로 도움말). `r`·`R` 은 user1·user2 를 함께 만들며, `bios.conf` 에 `user2` 가 없으면 실행하지 않습니다. `r` 은 불러온 결과 표 전체에서 user1 이 확인된 서버가 없고 user1 이 `NEED_RESET` 인 서버가 3대 이상이면 실행하지 않고 `c` 를 누르라고 안내합니다. 또 `SKIPPED_AUTH_STOP`·`SKIPPED_WARMUP_FAIL` 이 나오면 멈추고, `RESET_FAIL`·`NO_ACCOUNT`·`ACCT_DISABLED`·`NAME_CASE_DIFF` 서버는 실행하지 않습니다. 벤더 admin·서버별 admin 과 이름이 같은 계정, 벤더를 모르는 서버의 기존 계정은 비밀번호·권한을 바꾸지 않습니다.

**판정 규칙.** 계정이 있으면 완료로 봅니다. `user1`·`user2` 중 하나라도 없으면 있는 쪽 비밀번호도 설정값으로 덮어써 둘 다 맞추고, `user1` 이 설정 비밀번호로 로그인되지 않을 때도 덮어씁니다. 덮어쓰기는 생성 확인과 별도로 `[y/N]`(기본 N) 를 묻고, 이전 비밀번호는 되돌릴 수 없습니다. `-verify` 를 주면 `user2` 도 실제 로그인까지 확인합니다. 차단(`SKIPPED_AUTH_STOP`)·접속불가 서버는 실행 끝에 `account_retry.txt` 로 저장되어 `bash account_create.sh -user <그 파일>` 로 그 서버만 다시 실행합니다. (`bash bios.sh` 점검 끝의 계정 생성 질문은 이 규칙을 쓰지 않습니다.)

**준비.** 계정을 만드는 호출은 `rf.conf` 의 벤더 admin(2순위) 계정으로 합니다(2.10절). 만들 계정의 비밀번호는 `bash encrypt.sh` 로 `pass.enc` 에 넣어 둔 값입니다. `rf.conf` 에는 `dell` `hpe` `lenovo` `supermicro` `cisco` `cray` 의 `<vendor>_user` 를, 그 비밀번호는 `bash encrypt.sh rf [벤더]` 로 `rf.enc` 에 둡니다(2.10절). `bash bios.sh account` 는 `bash account_create.sh` 와 같습니다.

#### 두 번째 공용 계정 (`user2`, 권한이 다른 계정)

공용 계정을 하나 더(권한이 다르게) 만들려면 `bios.conf` 에 아래를 적고 비밀번호를 `bash encrypt.sh 2` 로 저장합니다. 점검 접속은 지금처럼 `user` 로만 하고, `user2` 는 계정 생성(`bash bios.sh account`, 점검 끝 질문)에서만 씁니다.

```text
user2=operator1          # 두 번째 계정 id (user 와 달라야 함)
user2_role=Operator      # Administrator / Operator / ReadOnly 중 하나 (기본 권한. 없으면 계정 생성 때 묻는다)
user2_role_hpe=Administrator   # (선택) 벤더별 권한: dell hpe lenovo supermicro cisco cray, 그 벤더만 덮어씀
#pass2_file=pass2.enc    # 기본값. key_file(key.bin) 은 pass.enc 와 같은 것을 씀
```

**권한이 설정에 없으면 묻습니다.** 호스트 벤더에 맞는 `user2_role_<벤더>` 도 `user2_role` 도 없으면 계정 생성 직전에 `1 Administrator`, `2 Operator`, `3 직접 입력`(`ReadOnly` 등) 중 고르라고 묻습니다. 벤더마다 한 번만 묻고(질문에 벤더와 호스트 수가 보임) 같은 실행의 같은 벤더 호스트에 그대로 씁니다. 답은 `bios.conf` 에 쓰지 않으며, 질문이 나오지 않게 하려면 `user2_role` 또는 `user2_role_<벤더>` 를 적습니다. 직접 입력은 설정과 같은 검증(`Administrator` / `Operator` / `ReadOnly`, 대소문자 무시, `admin`·`user`·`read-only` 같은 RoleId 별칭 포함)을 하고 그 밖의 값은 거절합니다(계정 쓰기 관문이 다른 권한은 BMC 로 보내지 않음). 질문으로 고른 권한은 이미 있는 user2 의 권한을 바꾸지 않습니다. 터미널이 아니거나 `-no-prompt` 면 묻지 못하므로 만들지 않고 `user2_role`·`user2_role_<벤더>` 를 적으라는 오류로 끝납니다.

```bash
bash encrypt.sh 2                  # 두 번째 계정 비밀번호 입력(2회) → pass2.enc (권한 600)
bash bios.sh account -dry-run      # 두 계정의 대상·요청 본문 확인 (BMC 에 쓰지 않음)
bash bios.sh account               # 점검 → [Y/n] → 호스트마다 admin 로그인 1회로 두 계정 생성·검증·롤백
```

- 점검 단계에서 두 번째 계정은 **로그인해 보지 않고** 계정 목록에서 이름만 확인합니다(인증 실패 기록을 남기지 않기 위함): 있으면 `PRESENT`, 없으면 생성 대상. 1순위 계정이 이미 있는 호스트도 두 번째 계정이 없으면 대상입니다. 이미 있는 계정의 비밀번호가 `pass2.enc` 와 같은지는 확인하지 않습니다.
- 권한 → BMC 역할: Operator 는 `Operator`(Cisco CIMC `user`), ReadOnly 는 `ReadOnly`(Cisco CIMC `read-only`). BMC 의 Roles 목록에서 맞는 이름을 먼저 고르고, HPE iLO4 처럼 RoleId 를 받지 않으면 Oem 권한(Operator = 로그인·원격 콘솔·가상 미디어·전원, ReadOnly = 로그인)으로 만듭니다. UCSM(`-ucsm`)은 `operations` / `read-only` / `admin`.
- 확인 질문은 `계정을 만들까요? [biosadmin(Administrator) 3대, operator1(Operator) 5대] … [Y/n]` 처럼 계정별 대수를 보여 주고, 결과 요약에서 두 번째 계정은 `호스트(operator1)` 로 표시합니다.
- 실제 장비에서 Operator/ReadOnly 역할 이름·권한 범위는 아직 확인하지 못했습니다. 처음에는 `-dry-run` 과 1대 시험으로 확인하십시오.

#### 계정 2개 접근 확인 (verify) — `account_verify.sh` / `bash bios.sh access`

> **2026-12-21 변경 — 기본은 user1 만 확인합니다.** 아래 `access`·`-cron`·`fix`·점검 끝 계정 단계는 옵션 없이 실행하면 **user1(1순위 계정)만** 로그인해 보고, user2 로그인 시도·user2 생성·비밀번호 재설정·권한 질문을 하지 않습니다(로그·todo·조치 제안에도 user2 케이스가 없고, `user2=`·`pass2.enc` 가 없어도 실행됨). user2 까지 보려면 **`-user2`** 를 붙입니다 — 붙이면 이 절의 설명대로(예전과 똑같이) 동작합니다. `bash bios.sh account`(계정 생성)는 바뀌지 않았습니다.
>
> ```bash
> bash bios.sh access -no-prompt          # user1 만
> bash bios.sh access -no-prompt -user2   # user1 + user2 (예전 동작)
> bash bios.sh access -cron-line -user2   # user2 도 보는 crontab 줄
> bash bios.sh fix -user2                 # user2 케이스도 조치
> bash bios.sh -user2                     # 점검 끝 계정 단계에서 user2 도
> bash bios.sh access -no-prompt -role    # user1 권한도 (Administrator 아니면 권한다름 보고만)
> bash bios.sh access -user2 -role        # 권한까지 (user2 권한다름·권한 변경 = 2026-12-21 이전 동작)
> bash bios.sh access -cron-line -user2 -role   # 권한까지 보는 crontab 줄
> ```
>
> **권한도 옵션(`-role`, 같은 날 추가).** 기본 조사는 user1 계정이 있고 로그인되는지뿐입니다. `-role` 이 없으면 권한을 조회·비교하지 않으므로 `권한다름` 케이스, 권한 질문, 권한 변경 제안이 없고(`-user2` 만 줘도 이미 있는 user2 의 권한은 그대로), `-role` 없는 cron 은 상태 파일의 `권한다름` 행을 미확인으로 되돌려 다시 확인합니다. `-role` 을 주면 user1 권한을 Administrator 와 비교하고(다르면 `권한다름` 보고·수동 안내, 자동 변경 없음), `-user2` 와 함께면 user2 권한도 `user2_role*` 과 비교해 바꿉니다. 사양·가정은 [ACCOUNT_SPEC.md](ACCOUNT_SPEC.md) 13절.
>
> 랩 mock(user1 있음·user2 없음)의 실제 화면 — 옵션 없음:
>
> ```text
> 설정: bios.conf (id=rfuser(Administrator) — user1 만 확인 (user2 도 확인하려면 -user2), 동시 100, dry-run=false)
> [1/2] 접근 확인 중 (읽기 전용, user1 만 호스트당 로그인 1회 — 1순위 계정이 안 되면 2순위 계정 1회, user2 는 -user2 로 확인)
> 접근 확인 결과 (1대)
>   user1(rfuser) 접속 OK 1 / 2순위로만 0 / 인증 실패 0 / 그 밖 0
>   user2 는 확인하지 않았습니다 (확인하려면 -user2)
> 모든 호스트에서 user1 이 로그인됩니다. 할 일이 없습니다.
> ```
>
> 같은 서버에 `-user2`: `user2(ops1) 로그인 OK 0 / 실패 0 / 없음 1` 과 `user1=OK user2=MISSING` 목록, `[2/3] 없는 계정 생성` 계획이 나옵니다. user1 만 볼 때 `account_verify.tsv` 의 `user2` 열은 `-` 입니다.
>
> **crontab**: 이미 넣은 `bash account_verify.sh -cron` 줄은 업데이트 뒤 user1 만 확인합니다. user2 도 보려면 `-cron` 뒤에 `-user2` 를 붙이십시오(`bash bios.sh access -cron-line -user2` 가 그 줄을 출력). `-user2` 없이 cron 이 돌면 상태 파일의 user2 관련 행(user2없음·권한다름·user2 로그인실패)은 미확인으로 되돌아가 그 실행에서 user1 기준으로 다시 확인되고 todo 에서 빠집니다. `fix` 기본은 todo 에 남은 user2 행을 user1 만 다시 확인해 정상이면 「이미 정상」으로 뺍니다. 나중에 `-user2` 로 바꾸면 최근(30일 안) 정상 행은 주기가 올 때까지 기다리므로 바로 보려면 `bash bios.sh access -user2` 를 쓰십시오.

대상 서버마다 `bios.conf` 의 **1순위 계정(user1)** 과 **두 번째 계정(user2)** 으로 실제 로그인되는지 확인하고, 접근이 안 되는 서버만 목록으로 보여 준 뒤 `[y/N]` 으로 묻습니다. 확인은 읽기 전용이고 계정마다 호스트당 로그인 **1회**입니다(재시도 없음 — 계정 잠금 방지). 재부팅·BIOS 변경은 하지 않습니다.

```bash
bash bios.sh access -dry-run       # 확인 + 만들·재설정할 계획만 출력 (BMC 에 쓰지 않음)
bash bios.sh access                # 확인 → 목록 → [y/N] 생성 → [y/N] user2 비밀번호 재설정
bash bios.sh access -no-prompt     # 묻지 않고 확인 결과만 (결과 파일 account_verify.tsv)
# "비밀번호(pass.enc)가 틀렸을 수 있습니다" 경고가 나오면 멈추고 서버 1대에 user1 로 직접 로그인해 확인합니다 (맞으면 y 대신 서버 수 입력)
```

- **준비**: `bios.conf` 에 `user2=` 가 있어야 하고 `pass2.enc`(`bash encrypt.sh 2`)가 있어야 합니다. 없으면 래퍼가 어느 파일이 없는지 알려 주고 끝납니다. `rf.conf`(2순위 admin 계정)는 없어도 되며, 없으면 1순위 계정이 안 되는 서버는 보고만 하고 관리자 ID/비밀번호 직접 입력(최대 3회)만 가능합니다.
- **user1 이 안 될 때**: 기존 계정 생성과 같은 방식입니다 — `rf.conf` 의 벤더 admin 으로 user1·user2 를 만들고, `rf.conf` 도 거부되면(AUTH_FAIL) 관리자 ID/비밀번호를 직접 입력해 만듭니다.
- **user2 가 없을 때**: 1순위 계정 세션으로 user2 만 만듭니다(`CREATED`).
- **user2 가 있는데 로그인이 안 될 때**: 먼저 목록과 결과 파일로 보고한 뒤 "1순위 계정으로 user2 의 비밀번호를 `pass2.enc` 값으로 재설정할까요? `[y/N]`" 를 묻습니다. `y` 면 비밀번호만 바꾸고(`PASS_RESET`) 바로 user2 로 로그인해 확인합니다. 비활성·잠긴 계정은 비밀번호를 바꿔도 로그인이 안 되므로 `RESET_FAIL` 로 표시하니 BMC 에서 직접 확인하십시오(계정을 켜거나 잠금을 푸는 일은 하지 않습니다).
- **통신 오류**(타임아웃·TLS 등)는 로그인 실패가 아니라 `LOGIN_UNKNOWN`(미확인)으로 세고 재설정 대상에서 뺍니다.
- **묻는 방식**: 대상 목록을 보여 주고 한 번에 묻습니다. **기본은 N** 이라 빈 입력·`n`·터미널이 아닌 입력(`-stdin-ok` 없이)은 아무것도 바꾸지 않습니다. (점검 끝의 기존 계정 생성 질문 `[Y/n]` 은 그대로 기본 Y 입니다. user1 비밀번호가 의심되면 서버 수를 입력받습니다.)
- Cisco XML 대상(UCSM·CIMC XML)은 확인 대상에서 뺍니다. `-ucsm` 과 함께 쓸 수 없습니다.
- `bash bios.sh` 점검 끝에도 같은 user2 로그인 확인이 붙습니다. `bios.conf` 에 user2 가 있을 때만 하고, 로그인이 안 되는 호스트에 같은 `[y/N]` 재설정 질문을 합니다.
- 결과 파일(권한 0600): `results/<일시>/account_verify.tsv`(열: host ip vendor model user1 user2 detail), `results/<일시>/account_result.tsv`(생성·재설정 결과, 비밀번호 없음). 확인 상태는 `OK`·`MISSING`·`FAIL`·`AUTH_FAIL`, 작업 결과는 `CREATED`·`PASS_RESET`·`RESET_FAIL` 입니다(`-dry-run` 은 `WOULD_CREATE`·`WOULD_RESET`).

실제 실행 화면입니다(랩의 mock BMC 4대, `rf.conf` 없음. 19401 은 user1·user2 모두 정상, 19402 는 user2 없음, 19403 은 user2 비밀번호가 `pass2.enc` 와 다름, 19404 는 user1 비밀번호가 다른 서버). 질문에는 `y`, 관리자 ID 는 빈 입력(건너뜀), `y` 순서로 답했습니다. 계정 이름·비밀번호는 mock 전용 시험값입니다.

```text
$ bash bios.sh access
설정: bios.conf (id=demoadmin(Administrator), demo2(Operator), 동시 10, dry-run=false)
대상: 4개, 결과 폴더: results/20261218_011638

[1/3] 접근 확인 중 (읽기 전용, 계정마다 호스트당 로그인 1회 — 1순위 계정이 안 되면 2순위 계정 1회)

접근 확인 결과 (4대)
  user1(demoadmin) 접속 OK 3 / 2순위로만 0 / 인증 실패 1 / 그 밖 0
  user2(demo2) 로그인 OK 1 / 실패 1 / 없음 1 / 미확인 1

※ 접근이 안 되는 호스트 3대
  127.0.0.1:19402              127.0.0.1       user1=OK user2=MISSING
  127.0.0.1:19403              127.0.0.1       user1=OK user2=FAIL
  127.0.0.1:19404              127.0.0.1       user1=AUTH_FAIL user2=AUTH_FAIL  세션 생성 요청이 실패했습니다 (HTTP 401)

확인 결과 파일: results/20261218_011638/account_verify.tsv

[2/3] 없는 계정 생성

만들 계정: demo2(Operator) 1대
  127.0.0.1:19402(demo2)       hpe          ProLiant DL360 Gen11 권한 Operator

계정을 만들까요? [demo2(Operator) 1대] 재부팅·BIOS 변경은 없습니다. [y/N]: 

※ 1순위 계정(demoadmin)이 거부되고 rf.conf 로도 만들 수 없는 호스트 1대 — 관리자 계정을 직접 입력해 만들 수 있습니다
  127.0.0.1:19404              127.0.0.1

위 1대는 관리자 ID·비밀번호를 직접 입력하면 그 계정으로 호스트마다 1회만 로그인해 없는 계정만 만듭니다.
틀리면 호스트마다 인증 실패가 1회 늘어납니다 (계정 잠금 주의). 다른 벤더의 rf.conf 계정은 시도하지 않습니다.
관리자 ID (빈 입력: 건너뜀): 관리자 계정 직접 입력을 건너뜁니다.

[3/3] demo2 비밀번호 재설정

demo2 로그인이 거부되는 호스트 1대:
  127.0.0.1:19403              127.0.0.1       

1순위 계정으로 로그인해 demo2 의 비밀번호를 pass2.enc 값으로 재설정할까요? [1대] 재부팅·BIOS 변경은 없습니다. [y/N]: 
[CREATED] 1대
  127.0.0.1:19402(demo2/Operator)
[PASS_RESET] 1대
  127.0.0.1:19403(demo2/Operator)

계정 작업 결과 파일: results/20261218_011638/account_result.tsv

※ 주의: 이 도구는 참고용(보조 도구)입니다. 계정을 만든 뒤에는 랜덤한 서버 몇 대를 직접 골라 실제로 로그인되는지 확인하십시오.
```

같은 명령을 다시 실행하면 user2 는 `로그인 OK 3`, 실패·없음 0 이 되고 19404(user1 자체가 안 되는 서버)만 남습니다.

#### 계정 추가 흐름 변경 — TUI 안에서 진행 · 재점검 · 결과 갱신 (2026-12-18)

`bash bios.sh`(TUI) 점검이 끝난 뒤의 계정 추가 단계가 아래처럼 바뀌었습니다. 계획·결정은 [docs/superpowers/plans/2026-12-18-account-cron-fix.md](docs/superpowers/plans/2026-12-18-account-cron-fix.md) 의 D13·D14, 사양은 [ACCOUNT_SPEC.md](ACCOUNT_SPEC.md) 9절입니다.

- **질문·목록·진행이 TUI 화면 안에서** 이루어집니다. 예전에는 TUI 를 닫은 뒤 터미널에서 물었습니다. 관리자 비밀번호는 `*` 로 가려서 입력합니다. `-plain`·`check` 는 예전과 같이 터미널에서 묻습니다(같은 질문 문구).
- **관리자 ID 에 빈 입력**을 하면 바로 끝내지 않고 `user1 없는 호스트 N대를 건너뛸까요? [y/N]` 을 묻고, 건너뛰어도 남은 케이스(user2 만 없는 호스트, user2 권한 등)는 이어서 진행합니다.
- **user2 권한을 묻다가 실패·취소해도** user1 없는 호스트 단계와 4단계(user2 로그인 확인)는 계속합니다.
- **관리자 ID·비밀번호를 직접 입력해 만든 호스트의 user2 가 "권한 미정" 으로 거부되던 결함**을 고쳤습니다. 권한 질문을 벤더가 확인된 뒤로 옮겼습니다(예전에는 벤더를 모르는 상태에서 물어 둔 답이 로그인 뒤 실제 벤더 기준 해석과 맞지 않아 user2 만 `REJECTED` 였습니다).
- **만들거나 바꾼 호스트 전부**(user2 만 만든 호스트 포함)를 **TUI 안에서 다시 점검**해 결과 탭에 합칩니다. 바뀌지 않은 호스트는 다시 접속하지 않습니다(인증 실패 기록이 늘지 않게). 원래 결과 폴더의 `result.tsv`·`ok.txt`·`fail.tsv`·`retry.txt`·`profile_*.csv` 도 합친 결과로 바꾸고, 이전 파일은 `*_before.*` 로 보관합니다(두 번째 재점검에서도 처음 것을 지킵니다). 재점검 결과는 `results/<일시>/recheck/<일시>/` 에 따로도 남습니다.
- **TUI 가 닫힌 뒤** 저장된 파일 경로를 `결과 저장: …`(갱신한 결과 파일)과 `계정 결과: …`(`account_result.tsv`) 줄로 찍습니다.

실제 실행 화면입니다(랩 mock 2대, `rf.conf` 없음, 계정 이름·비밀번호는 mock 전용 시험값). 21003 은 user1 이 있고 user2 가 없는 서버, 21021 은 user1·user2 둘 다 없는 서버(관리자 계정만 있음)입니다. 점검 결과 화면에서 `q` 두 번 → 계정 질문에 `y` → 관리자 ID `hpeadmin`·비밀번호 입력 → `y` → 재점검 결과 화면에서 `q` 두 번 순서로 눌렀습니다.

```text
$ bash bios.sh -profile VM -user user_ab.txt
 계정 추가   (TUI 화면)
※ rf.conf 계정으로는 계정을 만들 수 없는 호스트 1대 — 1순위 계정(mgmt1) 인증 실패, 2순위(rf.conf) 계정도 없거나 거부됨 → results/20261218_…
  127.0.0.1:21021              127.0.0.1       -          세션 생성 요청이 실패했습니다 (HTTP 401)

※ 1순위 계정(mgmt1)으로 점검했지만 두 번째 계정 mgmt2 가 없는 호스트 1대 — 1순위 계정으로 로그인해 mgmt2 만 만들 수 있습니다.
  127.0.0.1:21003(mgmt2)       HPE          ProLiant DL360 Gen11 권한 Operator
 [질문] 계정을 만들까요? [mgmt2(Operator) 1대] 재부팅·BIOS 변경은 없습니다. [y/n]   ← y
[CREATED] 1대
  127.0.0.1:21003(mgmt2/Operator)
위 1대는 관리자 ID·비밀번호를 직접 입력하면 그 계정으로 호스트마다 1회만 로그인해 없는 계정만 만듭니다.
 [입력] 관리자 ID (빈 입력: 건너뜀): hpeadmin
 [입력] 관리자 비밀번호: **************
관리자 계정 hpeadmin 로 1대에 로그인해 없는 계정만 만듭니다 (이미 있는 계정은 건너뜀).
 [질문] 계정을 만들까요? [mgmt1(Administrator) 1대, mgmt2(Operator) 1대] 재부팅·BIOS 변경은 없습니다. [y/n]   ← y
 [안내] 계정을 만들거나 바꾼 2대를 다시 점검해 결과에 합쳤습니다 — q 두 번: 종료
 (재점검 결과 화면: 21003·21021 모두 점검 완료, 오류 0)
```

TUI 를 닫으면 요약 뒤에 이렇게 찍힙니다.

```text
프로파일 VM, 대상 2대 점검 — OK 0 · difference 0 · N/A 2 · 오류 0
결과 폴더: results/20261218_073145/ (result.tsv, CSV 10개)
  results/20261218_073145/recheck/20261218_073156/profile_merged_summary.csv
  …
결과 저장: results/20261218_073145/result.tsv
결과 저장: results/20261218_073145/ok.txt
결과 저장: results/20261218_073145/fail.tsv
결과 저장: results/20261218_073145/retry.txt
계정 결과: results/20261218_073145/account_result.tsv
```

`account_result.tsv` 에는 21003 의 `mgmt2` 와 21021 의 `mgmt1`·`mgmt2` 가 모두 `CREATED` 로 있고, 결과 폴더에는 `result_before.tsv`·`ok_before.txt`·`fail_before.tsv`·`retry_before.txt`·`profile_*_before.csv` 가 남습니다. 원래 `result_before.tsv` 에서 21021 은 `AUTH_FAIL` 한 줄이었고, 갱신한 `result.tsv` 에서는 `ProcHyperthreading` 등 정상 점검 행입니다. 비밀번호 문자열은 화면 버퍼·결과 파일 어디에도 없었습니다.

> **재현 사실 (2026-12-18 랩).** 보고된 "user2 추가 후 끝남" 증상은 랩 mock 에서 **그대로 재현되지 않았습니다.** 확인된 결함은 user2 권한 키(위의 "권한 미정" 거부) 하나였고, 가장 그럴듯한 증상 경로(관리자 ID 빈 Enter 로 바로 끝남, user2 권한 질문 오류 시 조용히 끝남)는 위처럼 끝내지 않고 이어 가도록 흐름 자체를 튼튼하게 고쳤습니다.

#### cron 으로 매일 점검 — `bash account_verify.sh -cron` / `bash bios.sh access -cron`

관리망 서버 수만 대의 user1·user2 접근을 **한 달에 한 번씩** 밤 시간(00:00~08:00)에 읽기 전용으로 확인하고, 정상이 아닌 호스트만 로그에 남깁니다. **BMC 쓰기 0, 질문 0, 표준입력 읽기 0** 이라 crontab 에서 비밀번호 변경 여부를 묻지 않습니다. 조치는 사람이 `bash bios.sh fix`(아래)로 따로 합니다.

```bash
bash bios.sh access -cron-line     # crontab 에 넣을 줄만 출력 (사람이 crontab -e 로 넣음)
bash bios.sh access -cron          # 한 번 실행 (cron 이 부르는 것과 같음)
bash account_verify.sh -cron -window 06:00   # 시간창 끝 시각 바꾸기 (기본 08:00)
```

`-cron-line` 에 `-user`·`-conf`·`-hosts`·`-from`·`-window` 를 함께 주면 그 값이 crontab 줄에도 들어갑니다(파일은 절대경로). `bios.sh access` 로 뽑으면 `bios.sh` 폴더의 `-conf`·`-user` 가 들어가므로, 예전에 뽑아 넣은 줄은 다시 뽑아 바꾸십시오.

등록 줄(툴 폴더 경로가 들어갑니다):

```text
0 0 * * * cd /root/rf-t8-e2e/tool && bash account_verify.sh -cron >/dev/null 2>&1
```

- **점검 예정 호스트만** 확인합니다. 상태 파일(`state/account_check.tsv`)에 없거나, 마지막 확인 **날짜**가 30일 이상 지난 호스트입니다(달력 날짜 비교 — 03시에 확인한 호스트가 30일째 00시에 빠지며 표류하지 않게). 첫날과 30일째는 전부, 다른 날은 `user.txt` 에 새로 추가된 호스트(상태 파일에 없음)만 합니다. 추가한 호스트는 한 달을 기다리지 않고 다음 밤에 확인하고, 그 뒤부터는 그 날짜 기준 30일 주기를 따릅니다. `user.txt` 에서 빠진 호스트는 무시하되 상태 파일에서 지우지 않습니다. 같은 호스트가 대소문자·공백만 달라도 한 번만 확인합니다.
- **통신불가와 이름 해석 실패(hosts 항목 없음)는 날짜를 넣지 않아** 다음 밤에 다시 확인하고(새 서버를 hosts 보다 먼저 `user.txt` 에 넣어도 한 달을 기다리지 않음), **로그인실패는 날짜를 넣어** 매일 다시 시도하지 않습니다(계정 잠금 방지). 확인은 호스트당 user1·user2 로그인 각 1회이며, 로그인 거부는 재시도하지 않고 **통신 오류만 1회 재시도**합니다. 요청 타임아웃은 cron 모드에서 10초입니다(대화형 기본 20초는 그대로).
- **시간창**: 00:00 에 시작하고 **07:55 이후에는 새 호스트를 시작하지 않으며** 진행 중이던 것만 마치고 끝냅니다(`-window HH:MM` 의 끝 시각 − 5분). 못 한 호스트는 상태 파일에 없는 채로 남아 다음 밤에 가장 먼저 처리하고, 로그에 `미완료 N대` 로 남습니다. 목표 종료는 끝 시각 − 30분(07:30)입니다.
- **동시 수는 자동**으로 5~30 입니다. 처음 1분은 5, 그 뒤 매 1분 "남은 예정 호스트 × 실측 호스트당 초 ÷ 목표 종료까지 남은 초" 로 다시 계산합니다(통신불가가 많아 느려지면 자동으로 올라가고, 한계에서 07:55 정지 + `미완료` 로 처리). BMC 한 대에 세션은 1개입니다.
- **인증 차단**(`auth_fail_stop`): 먼저 상태 파일에서 **이전에 정상이던 호스트**(오늘 예정 아님) 최대 N대로 1순위 계정을 확인합니다(기록하지 않음). 하나라도 접속되면 비밀번호는 맞으므로 예정 호스트는 차단 없이 진행하고(새로 추가한 랙에 계정이 아직 없어도 밤마다 멈추지 않음), 모두 인증 실패면 멈춥니다. 이전 정상 호스트가 없으면(첫 실행) 처음 N대를 한 대씩 확인해 모두 인증 실패면 그날은 멈추고, 걸린 호스트는 `로그인실패` 로 기록해 다음 실행은 그다음 호스트로 확인합니다(목록 맨 앞이 계정 없는 새 서버여도 매일 멈추지 않음. 공통 비밀번호가 틀렸어도 밤마다 N대에 1회씩만 시도해 수만 대가 잠기지 않음). 
- **중복 실행은 잠금**(`state/account_cron.lock`)으로 막습니다. 두 번째 실행은 로그에 한 줄만 남기고 종료 코드 0 으로 끝나며, PID 가 없거나 끝난(좀비) 프로세스의 잠금은 회수합니다. 08:00 에 프로세스가 죽어도 상태는 100대마다(최소 30초 간격)·종료할 때(SIGINT/SIGTERM 포함) 임시 파일 + rename 으로 저장되어 그날 밤 확인분이 사라지지 않습니다.
- **상태 파일** `state/account_check.tsv`(폴더 0700, 파일 0600): 탭 7열 — 호스트(정규화한 `user.txt` 입력), 마지막 확인 날짜, 결과, 조치 실패 횟수, 제안 중지 여부, IP, 사유. 비밀번호는 없습니다.
- **상태 5종** (`mgmt_account.log`·todo 의 상태 열): `통신불가` / `user1없음`·`user2없음` / `권한다름` / `로그인실패` / `확인불가`. 정상(`OK`)은 로그에 한 줄도 남기지 않습니다.
- **`mgmt_account.log`**(툴 폴더, 0600): 실행마다 **이어 붙이는** 이력입니다. 실행 요약 줄(시각·예정·완료·정상 외·미완료), **툴 실행 중 부하**(CPU 평균·최대 피크, 메모리 평균·최대 피크, 동시 수 범위), 정상이 아닌 호스트마다 한 줄(통신불가 포함)이 들어갑니다. 실행 전에 실패하면(설정 파일 없음 등) cron 이 출력을 버려도 `=== 시각  실행 안 함: 이유` 한 줄이 남습니다.
- **`mgmt_account_todo.txt`**: **지금 조치가 필요한 호스트**(user1없음·user2없음·권한다름·로그인실패)만 상태 파일에서 매 실행 다시 씁니다. 통신불가·확인불가는 log 에만 있습니다. `bash bios.sh fix`·`bash bios.sh access -from mgmt_account_todo.txt` 가 이 파일을 읽습니다.

실제 실행 화면입니다(랩 mock 약 200대: 포트 24001~24200 중 10% 는 닫음 = 통신불가, 나머지는 정상 145·user2 없음 8·user2 권한 다름 8·user2 비밀번호 다름 4·user1 비밀번호 다름 5·user1 없음 5·user1 없음+생성 후 로그인 거부 5대. 계정·비밀번호는 mock 전용):

```text
$ RF_TOOL_CONF=rf.conf bash account_verify.sh -cron < /dev/null
account cron: 예정 200 / 완료 200 / 정상 외 55 / 미완료 0 — /root/rf-t8-e2e/tool/mgmt_account.log
                                                           (200대 약 30초, 동시 5)

$ head -8 mgmt_account.log
=== 2026-12-18 07:33:30 ~ 07:34:00  예정 200 / 완료 200 / 정상 외 55 / 미완료 0
    부하: CPU 평균 1.6% 최대 1.8% · 메모리 평균 18MB 최대 20MB · 동시 5~5
2026-12-18 07:33:30  127.0.0.1:24001  127.0.0.1  통신불가    dial tcp 127.0.0.1:24001: connect: connection refused
2026-12-18 07:33:31  127.0.0.1:24004  127.0.0.1  user2없음   user2(mgmt2) 없음
2026-12-18 07:33:32  127.0.0.1:24012  127.0.0.1  로그인실패  user1(mgmt1) 계정은 있으나 비밀번호 다름 — 2순위로만 접속
2026-12-18 07:33:32  127.0.0.1:24008  127.0.0.1  권한다름    user2(mgmt2) 권한 ReadOnly → Operator
2026-12-18 07:33:33  127.0.0.1:24018  127.0.0.1  로그인실패  user2(mgmt2) 로그인 거부 (비밀번호 다름·잠금 등)
2026-12-18 07:33:33  127.0.0.1:24022  127.0.0.1  user1없음   user1(mgmt1) 없음 — 2순위(rf.conf)로만 접속

$ cat mgmt_account_todo.txt       (통신불가 20대는 빠지고 35대, 탭으로 구분된 열)
# 조치 필요 (bash bios.sh fix)
# host	ip	상태	detail   (#muted 줄 = 제안 중지, 조치 대상 아님)
127.0.0.1:24004	127.0.0.1	user2없음	user2(mgmt2) 없음
127.0.0.1:24008	127.0.0.1	권한다름	user2(mgmt2) 권한 ReadOnly → Operator
127.0.0.1:24012	127.0.0.1	로그인실패	user1(mgmt1) 계정은 있으나 비밀번호 다름 — 2순위로만 접속
…

$ bash account_verify.sh -cron </dev/null        # 같은 날 다시 — 통신불가 20대만 다시 확인(나머지는 30일 안)
account cron: 예정 20 / 완료 20 / 정상 외 20 / 미완료 0 — /root/rf-t8-e2e/tool/mgmt_account.log
```

(첫 줄의 `정상 외 55` = 통신불가 20 + 조치 필요 35. 상태 파일의 `127.0.0.1:24001` 행은 날짜 칸이 비어 있고 `24002` 행은 `2026-12-18  OK` 입니다. 비밀번호 문자열은 log·todo·상태 파일에 없었습니다.)

#### 조치 스크립트 — `bash bios.sh fix` / `account_fix_crontab.sh`

cron 점검이 남긴 `mgmt_account_todo.txt` 와 보류 로그 `mgmt_account_hold.txt` 를 읽어 **케이스별로 한 번에 조치**하고 가독성 좋은 결과표를 보여 줍니다. 사람이 터미널에서 실행합니다(cron 에 넣지 않음). 재부팅·BIOS 변경은 하지 않습니다.

```bash
bash bios.sh fix                 # 케이스별 목록 → [y/N] 조치 → 결과표 (= bash account_fix_crontab.sh)
bash bios.sh fix -dry-run        # 조치 계획만 (BMC·상태·todo·보류 파일 변경 없음)
bash bios.sh fix -no-prompt      # 케이스별 목록만
bash bios.sh fix -y              # 묻지 않고 조치 (user1 재설정 포함, 실패 대상은 한 번만 자동 재조치. user1 비밀번호가 의심되면 user1 은 바꾸지 않음)
```

- **준비**: `bios.conf`(user·user2), `pass.enc`·`key.bin`·`pass2.enc`, `rf.conf`(user1 없음·user1 재설정에 쓰는 벤더 admin, 없으면 경고). todo·보류 파일이 둘 다 없거나 비었으면 `조치할 호스트가 없습니다 (mgmt_account.log 확인)` 로 끝나고(종료 코드 0), 보류가 있으면 `보류된 user1 비밀번호 조치 N대가 있습니다` 를 먼저 안내합니다. cron 점검이 실행 중이면(같은 잠금) 끝난 뒤 다시 실행하라는 안내와 함께 종료 코드 1 입니다.
- **이름을 못 찾는 서버는 예전 IP 를 따로 확인**: `hosts` 에 없는 이름은 todo·보류 파일에 적힌 IP 로만 접속할 수 있는데, 그 IP 가 지금은 다른 서버일 수 있습니다. 접속(읽기 확인 포함) 전에 목록을 보이고 `[y/N]`(기본 N)으로 묻습니다. `-y`·`-no-prompt`·터미널이 아닌 실행은 접속하지 않으며, 그 서버는 todo 에 남습니다.
- **todo 는 손으로 고쳐도 됩니다**: `#` 줄·빈 줄·읽을 수 없는 줄은 그 줄만 건너뛰고 나머지를 처리합니다. 손으로 넣은 호스트는 `user.txt` 에 없어도 조치합니다(`hosts` 에 이름이 없으면 둘째 열 IP 는 확인을 받고 접속, `-y` 는 접속 안 함). cron 은 `user.txt` 에서 뺀 호스트를 todo 에 넣지 않습니다(상태 파일 행은 남김). 먼저 지금 상태를 읽기 전용으로 **다시 확인**한 뒤 케이스를 나누므로, 그 사이 이미 고쳐진 호스트는 조치하지 않습니다.
- **케이스 1~5**

| # | 상태 | 조치 | 확인 |
|---|---|---|---|
| 1 | user1 없음 | `rf.conf` 벤더 admin 으로 user1+user2 생성 (거부되면 관리자 ID·비밀번호 직접 입력) | 목록 보고 한 번 `[y/N]` |
| 2 | user2 없음·권한 다름 | user1 세션으로 user2 생성·권한 변경 | 1과 같은 `[y/N]` |
| 3 | user2 로그인 실패 | user1 세션으로 user2 비밀번호를 `pass2.enc` 값으로 재설정 | 1과 같은 `[y/N]` |
| 4 | user1 로그인 실패(계정은 있음) | `rf.conf` 벤더 admin 으로 user1 비밀번호를 `pass.enc` 값으로 재설정 | **따로 한 번 더** `[y/N]` (기본 N) |
| 5 | 통신불가 | 조치 없음 (결과표에만) | — |

  - 1~3 은 케이스별 목록을 보여 준 뒤 한 번 `[y/N]`(기본 N)로 묻습니다. **케이스 4(user1 비밀번호 재설정)는 비밀번호를 바꾸는 일이라 별도로** `user1 비밀번호를 rf.conf 벤더 관리자 계정으로 pass.enc 값에 맞춥니다. 진행할까요? [y/N]` 을 묻습니다.
  - **user1 비밀번호 오입력 방지**: 조치 전에 상태 파일에서 마지막 결과가 `OK` 인 서버(최근 순 3대)에 user1 로 로그인해 봅니다(읽기 전용). 하나라도 되면 비밀번호가 맞으므로 평소대로 묻습니다. 모두 거부되면, 또는 확인할 서버가 없고 거부한 서버가 `auth_fail_stop`(기본 3)대 이상이면 `경고: … 비밀번호(pass.enc)가 틀렸을 수 있습니다` 를 보여 주고 `y` 대신 **서버 수**를 입력받습니다. `-y` 는 이때 user1 을 만들지도 바꾸지도 않습니다(케이스 4 는 보류, 케이스 1 은 todo 에 남음).
  - 케이스 4 에서 `N` 이면 바꾸지 않고 `mgmt_account_hold.txt`(보류 로그)에 남깁니다. **다음에 `bash bios.sh fix` 를 실행하면 보류 로그가 있으면 다시 수정을 제안**합니다. 보류분이 전부 정상으로 바뀌면 보류 로그를 비우고(파일 삭제) 같은 로그로 다시 실행할지 묻지 않습니다.
  - 조치가 성공했다고 나온 호스트는 **다시 읽기 전용 확인을 해 OK 일 때만 성공**으로 칩니다(user1 은 만들었는데 user2 비밀번호가 여전히 다르면 실패로 남겨 cron 이 한 달 동안 놓치지 않게).
- **실패 대상만 다시**: 실패가 없으면 다시 묻지 않고 끝납니다. 실패가 하나라도 있으면 `실패 N대만 다시 조치할까요? [y/N]` 을 묻고, `y` 면 **실패한 호스트만** 같은 흐름을 반복합니다(통신불가는 실패로 세지 않음).
- **2회 이상 실패하면 제안 중지**: 같은 호스트의 조치가 2번 이상 실패하면 `다음 호스트는 조치에 2번 이상 실패했습니다. 더 이상 묻지 않을까요? [y/N]` 을 묻고, `y` 면 호스트별 **수동 조치 방법**(BMC 웹 접속 → 사용자 메뉴 → 계정명·권한·비밀번호 확인 등 케이스별 문구)을 출력하고 이후 제안에서 뺍니다(todo 에는 `#muted` 줄로 남고 상태 파일에 제안 중지로 기록). **다음 cron 점검에서 정상이거나, 수동 조치 뒤 `bash bios.sh access -from mgmt_account_todo.txt`(`#muted` 줄도 읽음)로 정상이 확인되면 자동으로 해제**되고 실패 횟수도 0 이 됩니다. 제안 중지한 호스트는 보류 파일에서도 뺍니다. 이 질문은 `-y` 로 자동 답하지 않습니다.
- 결과: 상태 파일(성공 = 오늘 날짜·OK·실패 0, 실패 = 실패 횟수 +1), todo 다시 쓰기(성공 호스트 빠짐), 보류 파일 갱신, `account_fix_<일시>.tsv`(0600, 비밀번호 없음), 케이스별 결과표.

실제 실행 화면입니다(위 cron 점검 직후의 todo 35대. `bash bios.sh fix` — 1~3 조치 `y`, user1 재설정 `n`, 재조치 질문 `n`; 줄임 표시는 `…`):

```text
$ bash bios.sh fix
조치 대상: 35대 (보류 0대 포함) — mgmt_account_todo.txt, mgmt_account_hold.txt

== 케이스별 목록 (35대) ==

1. user1 없음 → user1+user2 생성 (10대)
  호스트           IP         케이스            조치                                    사유
  127.0.0.1:24022  127.0.0.1  user1없음         user1+user2 생성 (rf.conf 관리자)       user1(mgmt1) 없음 — 2순위(rf.conf)로만 접속
  …
2. user2 없음·권한 다름 → user1 세션으로 user2 생성/권한 변경 (16대)
3. user2 로그인 실패 → user2 비밀번호 재설정 (pass2.enc) (4대)
4. user1 로그인 실패 → rf.conf 관리자로 user1 비밀번호 재설정 (pass.enc, 따로 확인) (5대)

위 1~3 케이스 30대를 조치할까요? 재부팅·BIOS 변경은 없습니다. [y/N]: y

케이스 4: user1 계정은 있지만 비밀번호가 pass.enc 와 다른 호스트 5대
user1 비밀번호를 rf.conf 벤더 관리자 계정으로 pass.enc 값에 맞춥니다. 진행할까요? [y/N]: n
user1 비밀번호를 바꾸지 않습니다. 5대를 mgmt_account_hold.txt 에 보류로 남깁니다.

== 조치 결과 (35대) ==

1. user1 없음 → user1+user2 생성 (10대)
  127.0.0.1:24022  …  성공  mgmt1 CREATED, mgmt2 CREATED — 다시 확인 OK
  127.0.0.1:24032  …  실패  mgmt1 VERIFY_FAIL_ROLLED_BACK: 새 계정 로그인 검증 실패(AUTH_FAIL(HTTP 401)) — 만든 계정을 되돌림
  …
2. user2 없음·권한 다름 …
  127.0.0.1:24004  …  성공  mgmt2 CREATED — 다시 확인 OK
  127.0.0.1:24008  …  성공  mgmt2 ROLE_UPDATED — 다시 확인 OK
3. user2 로그인 실패 …
  127.0.0.1:24018  …  성공  mgmt2 PASS_RESET — 다시 확인 OK
4. user1 로그인 실패 …
  127.0.0.1:24012  …  보류  보류 (user1 비밀번호 재설정 안 함) — user1(mgmt1) 계정은 있으나 비밀번호 다름 — 2순위로만 접속

성공 25 / 실패 5 / 보류 5 / 통신불가 0
결과 파일: /root/rf-t8-e2e/tool/account_fix_20261218_073442.tsv
보류 5대: /root/rf-t8-e2e/tool/mgmt_account_hold.txt — 다시 조치하려면 bash bios.sh fix

실패 5대만 다시 조치할까요? [y/N]: n
```

(실패 5대는 새 계정 로그인을 거부하는 시험 장비라 롤백됩니다. 이 호스트들은 조치할 때마다 실패합니다.) 이어서 같은 명령을 다시 실행하면 보류 로그가 있어 수정을 다시 제안하고, 이번에는 user1 재설정에 `y` 를 답한 경우입니다.

```text
$ bash bios.sh fix
보류된 user1 비밀번호 조치 5대가 있습니다 (mgmt_account_hold.txt) — 이번 실행에서 다시 제안합니다.
조치 대상: 10대 (보류 5대 포함) — mgmt_account_todo.txt, mgmt_account_hold.txt
1. user1 없음 → user1+user2 생성 (5대)          ← 앞에서 실패한 5대 (케이스 2·3 은 이미 정상이라 없음)
4. user1 로그인 실패 → … 따로 확인 (5대)         ← 보류했던 5대
위 1~3 케이스 5대를 조치할까요? … [y/N]: y
user1 비밀번호를 rf.conf 벤더 관리자 계정으로 pass.enc 값에 맞춥니다. 진행할까요? [y/N]: y
…
  127.0.0.1:24012  …  성공  mgmt1 PASS_RESET — 다시 확인 OK            (보류 5대 모두 성공)
성공 5 / 실패 5 / 보류 0 / 통신불가 0
실패 5대만 다시 조치할까요? [y/N]: n

조치에 2번 이상 실패한 호스트 5대:
  127.0.0.1:24032               127.0.0.1  (user1없음, 실패 2회)
  …
다음 호스트는 조치에 2번 이상 실패했습니다. 더 이상 묻지 않을까요? [y/N]: y

== 수동 조치 방법 ==
[127.0.0.1:24032] 127.0.0.1  (user1없음)
  1. BMC 웹(https://127.0.0.1) 에 벤더 관리자 계정으로 로그인 → 사용자/계정 메뉴 → mgmt1 이름·pass.enc 비밀번호로 계정 생성, 권한 Administrator
  2. mgmt2 도 없으면 같은 메뉴에서 mgmt2 이름·pass2.enc 비밀번호로 생성, 권한 Operator (bios.conf user2_role)
  조치 후 확인: bash bios.sh access -from mgmt_account_todo.txt
…
위 5대는 mgmt_account_todo.txt 에 #muted 로 남기고 다음 조치 제안에서 뺍니다. 다음 cron 점검에서 정상이면 자동으로 다시 제안 대상이 됩니다.

$ bash bios.sh fix
조치할 호스트가 없습니다 (mgmt_account.log 확인)
```

이 실행 뒤 보류 파일은 삭제되었고, `mgmt_account_todo.txt` 에는 `#muted` 5줄만 남았으며, 상태 파일의 24032 행은 `user1없음  2  true`(실패 2회·제안 중지)입니다. 보류 5대(24012 등)는 `OK  0  false` 로 바뀌었습니다.

#### 만들기 (create)

```bash
bash account_create.sh -dry-run     # 보낼 계획만 (BMC 에 쓰지 않음)
bash account_create.sh              # 점검 → 대상 목록 → [Y/n] (빈 입력 = Y) → 생성·검증·롤백
bash account_create.sh -ucsm        # 대상이 Cisco UCSM(XML API)일 때
bash bios.sh account -from mgmt_account_todo.txt   # cron 점검 결과(todo)의 호스트만 — user.txt 불필요
bash bios.sh account -from mgmt_account.log        # cron 로그를 그대로 지정해도 됨
```

**점검 결과를 그대로 대상으로 (`-from`).** cron 점검(`bash bios.sh access -cron`)이 남긴 `mgmt_account_todo.txt`·`mgmt_account_hold.txt`(첫 열) 또는 `mgmt_account.log`(날짜·시각 다음 열, `===` 요약·들여 쓴 줄은 무시, 같은 호스트는 한 번)를 지정하면 그 호스트만 점검해 **없는 계정만** 만듭니다. 이미 계정이 있는 호스트는 점검에서 `이미 있음` 으로 건너뜁니다. `#muted`(제안 중지) 줄은 만들지 않습니다. 상대경로는 호출한 폴더 기준입니다.

**rf.conf 관리자로도 안 되던 서버는 뒤로.** todo·로그(또는 `-from` 없이 만들 때는 `state/account_check.tsv`)에 `로그인실패 … 2순위 계정도 안 됨` 으로 남은 서버(서버별 계정이 없는 것만)는 목록 뒤로 미루고 인증 차단기(`auth_fail_stop`)에 세지 않습니다. 공장 기본값 서버 몇 대가 목록 앞에 몰려 있어도 차단기에 걸려 나머지가 `SKIPPED_AUTH_STOP` 으로 남지 않습니다. 끝에는 그런 서버 목록과 서버별 계정을 적는 방법(2.10절)을 보여 줍니다.

실제 실행 화면입니다(mock BMC 4대. 19201 HPE·19202 Dell 슬롯 방식·19203 HPE 인데 새 계정 로그인을 거부하는 시험 장비·19204 는 이미 1순위 계정이 있음):

```text
$ bash account_create.sh -dry-run
설정: bios.conf (id=biosadmin, 동시 5, dry-run=true)
대상: 4개, 결과 폴더: results/20261010_130939

[1/2] 점검 중 (읽기 전용, 1순위 계정 → 안 되면 2순위 계정 1회)

점검 결과: 1순위 계정으로 접속 1대, 2순위로만 접속(생성 대상) 3대, 그 밖 0대

계정 "biosadmin" 를 만들 대상 (3대):
  127.0.0.1:19201              hpe          ProLiant DL360 Gen11
  127.0.0.1:19202              dell         PowerEdge R660
  127.0.0.1:19203              hpe          ProLiant DL360 Gen11

[2/2] dry-run: 보낼 계획만 확인 (쓰기 없음)

[WOULD_CREATE] 3대
  127.0.0.1:19201  127.0.0.1:19202  127.0.0.1:19203
※ 경고: Dell 빈 슬롯 PATCH 는 iDRAC8/9 에서 verified, iDRAC10 은 POST 만 verified — 거부되면 POST 로 다시 시도

결과 파일: results/20261010_130939/account_result.tsv

※ dry-run 이므로 BMC 에는 아무것도 쓰지 않았습니다.
```

```text
$ bash account_create.sh
(점검 · 대상 목록은 위와 같음)
1순위 계정(biosadmin)을 3대에 만들까요? 재부팅·BIOS 변경은 없습니다. [Y/n]:      ← 그냥 Enter
[2/2] 계정 생성 · 로그인 검증 · 실패 서버 롤백

[CREATED] 2대
  127.0.0.1:19201  127.0.0.1:19202
[VERIFY_FAIL_ROLLED_BACK] 1대
  127.0.0.1:19203
    - 127.0.0.1:19203: 새 계정 로그인 검증 실패(AUTH_FAIL(HTTP 401)) — 만든 계정을 되돌림

결과 파일: results/20261010_130941/account_result.tsv

※ 주의: 이 도구는 참고용(보조 도구)입니다. 계정을 만든 뒤에는 랜덤한 서버 몇 대를 직접 골라 실제로 로그인되는지 확인하십시오.
```

| 단계 | 하는 일 |
|---|---|
| 1. 점검 | 1순위 계정으로 로그인해 보고, 거부(401)되면 비인증 ServiceRoot 로 벤더를 식별해 rf.conf 의 그 벤더 admin 으로 1회 로그인(읽기 전용). `PRIMARY_OK`(이미 있음) / `NEED_CREATE`(생성 대상) 로 나눔 |
| 2. 확인 | 대상 목록을 보여 주고 **한 번에** Y/n. 빈 입력은 Y(기본). 터미널이 아니면(`yes \|`, 파일) `-stdin-ok` 없이는 묻지 않고 만들지 않음. 묻기 직전에 점검 중 눌러 둔 Enter 는 버림 |
| 3. 생성 | admin 계정으로 로그인해 계정 컬렉션을 읽고 **같은 id 가 있으면 새로 만들지 않음**(덮어쓰기는 위 판정 규칙), 없으면 관리자 역할로 생성. Dell iDRAC8/9 는 빈 슬롯(3~16) PATCH, 그 밖은 컬렉션 POST(거부되면 빈 슬롯 PATCH, HPE iLO4 는 Oem 권한 방식) |
| 4. 검증 | 새 계정으로 **1회** 로그인. 통신 오류로 확인하지 못하면 롤백하지 않고 `VERIFY_UNKNOWN`(수동 확인) |
| 5. 롤백 | 로그인이 **인증 거부**된 서버만, **이번 실행이 만든 계정**을 삭제(슬롯 방식은 비활성 후 이름 비우기). 원래 있던 계정은 건드리지 않음. 롤백도 실패하면 `ROLLBACK_FAILED`(수동 조치) |

`bash bios.sh`(TUI·`-plain`)와 `bios_check.sh` 도 점검 끝에 같은 질문을 합니다: 1순위 로그인이 거부되어 2순위로 접속한 호스트가 있으면 `계정을 만들까요? [biosadmin(Administrator) N대 …] [Y/n]` 을 묻고(빈 입력 = Y, `user2` 가 있으면 같은 호스트에 함께 만듦), `-no-prompt` 이거나 터미널이 아니면 `bash bios.sh account` 안내만 합니다. `-dry-run`(`bios_check.sh`)이면 BMC 에 쓰지 않고 계획만 보여 주며 재점검도 하지 않습니다. 위 화면 예시의 질문 문구는 이 변경 전 형태입니다.

**user1 비밀번호 오입력 방지 (2026-12-24).** 점검한 서버 중 user1 로 로그인된 서버가 한 대도 없으면, 질문하기 전에 전에 정상이던 서버(상태 파일 `OK`, 최근 순 3대)에 user1 로 로그인해 봅니다(읽기 전용). 거부되거나, 확인할 서버가 없고 user1 이 있는데 거부한 서버가 `auth_fail_stop`(기본 3)대 이상이면 `비밀번호(pass.enc)가 틀렸을 수 있습니다` 를 보이고 Enter·`y` 대신 **서버 수**를 입력받습니다. 관리자 ID 직접 입력도 같습니다. 새 서버만 점검했으면(user1 이 아예 없음) 경고 없이 평소처럼 묻습니다. `-stdin-ok` 파이프에서는 관리자 ID 를 묻지 않습니다(비밀번호는 터미널에서만 입력).

점검 끝 질문의 대상 목록·재점검 (결과 폴더 `results/<일시>/`, 모두 0600, 비밀번호·계정 해시 없음):

| 파일·폴더 | 내용 |
|---|---|
| `account_targets.txt` | 생성 대상 = 1순위 계정이 거부되어 2순위(`rf.conf`)로 점검한 호스트. 한 줄에 `<user.txt 원문><TAB># <hostname> <ip>` — `#` 뒤는 주석이라 그대로 대상 목록(`-user account_targets.txt`)으로 다시 쓸 수 있음. 질문 전에 씀(n 이어도 남음) |
| `account_unfixable.txt` | 생성 불가 = 1순위 인증 실패 + `rf.conf` 에 그 벤더 계정이 없거나(벤더 식별 실패·`rf.conf` 없음 포함) 그 계정도 거부됨(`AUTH_FAIL`). 형식은 위와 같음. 화면에는 처음 10대의 사유를 보임 |
| `recheck/<일시>/` | Y 로 만든 뒤 **1순위 계정이 `CREATED`** 인 호스트만 1순위 계정으로 다시 점검한 결과(`result.tsv` 등 점검과 같은 파일) + 원래 결과에서 그 호스트를 바꿔 끼운 합친 결과 CSV `profile_merged_*`. 이미 있어 건너뛴(`SKIP_EXISTS`)·실패한 호스트는 다시 접속하지 않음(인증 실패 기록을 늘리지 않음). 두 번째 계정(`user2`)은 이미 있으면 `SKIP_EXISTS` 로 건너뛰고, 재점검 여부는 1순위 계정 결과로만 정함 |

화면 예 (재점검):

```
※ 계정을 만들 수 없는 호스트 1대 — 1순위 계정(biosadmin) 인증 실패, 2순위(rf.conf) 계정도 없거나 거부됨 → results/20261023_101500/account_unfixable.txt
  host0040                     1순위 계정 인증 실패 — rf.conf 에 Dell 예비 계정 없음

※ 1순위 계정(biosadmin)으로 로그인되지 않아 2순위(rf.conf) 계정으로 점검한 호스트 3대 — 1순위 계정을 만들 수 있습니다.
생성 대상 목록: results/20261023_101500/account_targets.txt
...
만든 뒤에는 1순위 계정을 만든 호스트만 1순위 계정으로 다시 점검해 결과를 합쳐 보여 줍니다.
계정을 만들까요? [...] [Y/n]:
...
1순위 계정(biosadmin)을 만든 호스트 2대를 다시 점검합니다 ...

== 재점검 (1순위 계정, 2대) ==
(점검 결과 줄)

합친 결과 (전체 4대, 재점검 2대 반영): OK 2대 / difference 1대 / N/A 0대 / 오류 1대
재점검 결과 폴더: results/20261023_101500/recheck/20261023_102210/ (result.tsv, 합친 결과 CSV 4개)
```

결과 파일 `results/<일시>/account_result.tsv` (0600, **비밀번호·계정 해시 없음**): `hostname ip vendor model op method result rollback detail warn account` (`account` = 작업한 계정 id, 두 번째 계정은 같은 호스트의 다음 줄).

| result | 뜻 |
|---|---|
| `CREATED` | 만들고 새 계정 로그인 검증까지 통과 |
| `WOULD_CREATE` / `WOULD_CHANGE` | dry-run 계획(전송 없음) |
| `PRIMARY_OK` | 1순위 계정으로 이미 로그인됨(만들 필요 없음) |
| `PRESENT` | 두 번째 계정(`user2`)이 계정 목록에 이미 있음(만들 필요 없음) |
| `SKIP_EXISTS` | 같은 id 가 이미 있음(덮어쓰지 않음). 비밀번호가 다르면 change 또는 BMC 에서 확인 |
| `NEED_RESET` | (`account create`) 계정은 있으나 로그인되지 않거나, 짝 계정이 없어 비밀번호를 설정값으로 덮어쓸 대상. `[y/N]` 에 y 해야 덮어씁니다. user1 로그인이 한 대도 안 되고 거부가 `auth_fail_stop` 이상이면 비밀번호 오타로 보고 경고하며, y 대신 대상 대수를 입력해야 합니다(이때 `-y` 는 user1 을 만들지 않고 `-y -overwrite` 도 덮어쓰지 않음. 거부가 그보다 적거나 한 대라도 로그인되면 판정하지 않으므로, 전체 실행 전에 1대에 직접 로그인해 확인) |
| `ACCT_DISABLED` | 계정이 비활성 상태. 덮어쓰지 않음 → BMC 에서 활성화 |
| `NAME_CASE_DIFF` | 대소문자만 다른 계정이 있음. 만들거나 덮어쓰지 않음 → 이름을 맞춤 |
| `RESET_FAIL` | 비밀번호 덮어쓰기 실패(관리자 계정과 같은 이름이라 거부한 경우 포함, 사유는 detail) |
| `NO_ADMIN` | rf.conf 에 이 벤더 admin 이 없거나 벤더를 식별하지 못함 |
| `REJECTED` / `NO_FREE_SLOT` | BMC 가 거부(암호 정책·권한 등, 사유가 detail 에) / 빈 슬롯 없음 |
| `VERIFY_FAIL_ROLLED_BACK` | 검증 로그인 실패 → 만든 계정을 되돌림 |
| `ROLLBACK_FAILED` | 검증 실패 + 롤백도 실패 → **수동 조치 필요**(detail 에 안내) |
| `VERIFY_UNKNOWN` | 만들었으나 통신 오류로 검증 못 함(롤백 안 함) → 수동 확인 |
| `AUTH_FAIL` / `UNREACHABLE` / `TIMEOUT` … | admin 계정 거부, 접속 불가 등 호스트 오류(기존 상태 코드와 같음) |
| `SKIPPED_WARMUP_FAIL` | 처음 10대에서 실패가 절반 이상이라 나머지는 건너뜀 |

#### 바꾸기 (passwd)

```bash
auth_info passwd -dry-run      # 대상·요청 형태만 확인 (새 비밀번호 입력 없음)
auth_info passwd               # 새 비밀번호 입력 → y → 변경·검증·롤백
bash bios.sh passwd            # 위와 같음
```

실제 화면입니다(터미널에서 입력, 입력한 글자는 `*` 로만 보임):

```text
$ auth_info passwd
설정: bios.conf (id=biosadmin, 동시 5, dry-run=false)
대상: 1개, 결과 폴더: results/20261010_131119

1대의 계정 "biosadmin" 비밀번호를 바꿉니다. 새 비밀번호를 입력하십시오.
※ 복사·붙여넣기는 사용할 수 없습니다. 붙여넣지 말고 키보드로 직접 입력하십시오. (붙여넣은 입력은 거부됩니다)
새 비밀번호:                                  ← 붙여넣어 봄
거부됨: 붙여넣기로 보이는 입력입니다. 키보드로 직접 입력하십시오.
새 비밀번호: ************
새 비밀번호 확인: ************

1대의 biosadmin 비밀번호를 지금 바꿉니다. 계속할까요? [y/N]: y

비밀번호 변경 · 새 비밀번호 로그인 검증 · 실패 서버 롤백

[CHANGED] 1대
  127.0.0.1:19201

결과 파일: results/20261010_131119/account_result.tsv

※ pass.enc 는 자동으로 바꾸지 않았습니다. 새 비밀번호로 바꾸려면 아래 명령을 복사해 실행하십시오 (csh/tcsh/bash 공통, 비밀번호는 실행 중 직접 입력):
    cd '/root/biostool-work'; bash encrypt.sh
```

- **대상:** `bios.conf` 의 1순위 계정을 **1순위 계정으로 로그인된 호스트에서만** 바꿉니다(admin 세션으로 남의 계정 비밀번호를 바꾸지 않음). 로그인이 안 되는 호스트는 `AUTH_FAIL`(계정이 없거나 비밀번호 불일치), 계정 컬렉션에 이름이 없으면 `NO_ACCOUNT`. 이름은 **정확히** 일치해야 합니다.
- **새 비밀번호:** 터미널에서만 입력받고(파이프·파일은 거부), 인자·환경변수·파일로는 받지 않습니다. `@` `!` `#` `$` `<` `&` `"` 등 특수문자도 그대로 보냅니다.
- **붙여넣기 거부:** 한 번에 여러 글자가 들어오거나 글자 간격이 너무 짧거나 bracketed paste 이면 거부합니다. 터미널 설정에 따라 감지하지 못하는 붙여넣기는 막을 수 없으니 **직접 입력**하십시오.
- **y/N:** 변경은 기본이 N 입니다(explicit `y` 필요). `-dry-run` 은 묻지 않습니다.
- **검증·롤백:** 새 비밀번호로 1회 로그인. 인증 거부면 열려 있는 세션으로 **이전 비밀번호를 되돌림**(`VERIFY_FAIL_ROLLED_BACK`), 되돌리기도 실패하면 `ROLLBACK_FAILED`.
- **`pass.enc` 는 자동 갱신하지 않습니다.** 위 `cd …; bash encrypt.sh` 를 직접 실행하십시오. 일부 호스트가 변경되지 않았다면 안내문이 알려 줍니다(그 호스트는 이전 비밀번호가 유지되므로, 모두 성공한 뒤에 `pass.enc` 를 바꾸는 것이 안전합니다).

#### Cisco UCSM (`-ucsm`)

대상은 **UCSM 주소**(블레이드 BMC 가 아님)이고 계정은 UCSM 로컬 사용자입니다. `rf.conf` 의 `cisco_user` 와 `rf.enc` 의 cisco 비밀번호로 `aaaLogin` → `configConfMo`(sys/user-ext/user-<id>, 역할 `admin`) → `aaaLogout` 만 보냅니다(`aaaUser` 하나의 생성·비밀번호 변경·삭제 외 호출은 코드가 차단). UCSM 은 대상을 한 대씩 처리합니다.

#### 동시 처리 수 (`-j`)

기본 100, 최대 300. 처음 10대는 한 대씩 처리해 실패가 절반 이상이면 나머지를 건너뜁니다(`SKIPPED_WARMUP_FAIL`). gossh 읽기 작업처럼 수천 병렬을 쓰지 마십시오: 계정 쓰기는 BMC 쪽 지연·세션 한도·잠금 정책이 병목입니다. 값은 실장비에서 첫 실행 로그로 조정합니다(실측 전).

#### 한계 (실장비 미확인)

- 벤더별 생성·변경 방식은 `id_json` 의 문서·공개 스크립트 근거이며 **실제 BMC 로 확인하지 않았습니다**. 사양에 따라 미확인 방식도 Y 로 적용되며 결과의 `warn` 열에 경고가 남습니다. 첫 실장비는 **1대부터** `-dry-run` 으로 본문을 확인하십시오(FIRST_RUN.md).
- Cray XD2000 의 관리자 역할 이름·`PasswordChangeRequired` 동작, HPE iLO4 의 Oem 권한 방식, UCSM XML 쓰기는 문서 근거만 있습니다.
- RHEL6 커널에서의 기동과 bash 4.1 에서의 `account_create.sh` 는 확인하지 못했습니다(랩은 EL8).

### 2.13 계정 결과 보기 (TUI) — `auth_info`

`account_result.tsv` 를 상태별로 나눠 보는 화면입니다. 결과 파일은 읽기만 하고 서버에 접속하지 않습니다. `auth_info` 를 설치하면 어느 폴더에서든 실행됩니다.

```bash
auth_info -w results/<실행시각>/account_result.tsv
auth_info      # -w 생략: results/*/account_result.tsv (현재 폴더 → 바이너리 폴더 → 그 상위 폴더 순, 처음 찾은 폴더 안에서 최신, bios.conf 의 result_dir 를 따름)
```

- 왼쪽 분류(0건 상태는 숨김): 문제 전체(정상이 아닌 계정이 있는 모든 서버) / 접속불가 / 로그인 거부 / 작업 실패(모르는 상태 포함) / 미실행 대상 / 정상 / 전체. 목록은 서버 1대가 1줄이고 대수도 모두 서버(관리 IP) 단위입니다. 계정 상태는 `user1=OK user2=NEED_CREATE` 처럼 합쳐 보이고, `Enter` 상세에 원래 행이 모두 나옵니다. 계정마다 상태가 다르면 해당하는 분류마다 한 번씩 나옵니다. 이름이 달라도 IP 가 같으면 1대이고, IP 가 없으면(`NO_HOSTS_ENTRY`) 이름(소문자, 끝의 점·`-m` 제외)으로 구분합니다.
- 서버는 `hostname`·`서비스 IP`(hosts 파일에서 hostname 의 주소)·`관리 IP`(접속한 BMC 주소)로 보입니다. 못 찾으면 `-`. 이름은 hosts 파일에서만 찾습니다(DNS 서버 사용 안 함). 파일은 `-hosts <파일>`(기본 `/etc/hosts`) 또는 `m` → 6 으로 바꾸고, `r`·`c`·`m` 에서 실행하는 스크립트에도 넘깁니다. 재실행 목록은 `관리IP hostname` 으로 써서 이름이 유지됩니다.
- 키: `↑↓` 이동, `←→`·`Tab` 목록 전환, `PgUp`·`PgDn` 오른쪽 목록 넘기기, `1`~`6` 분류, `0` 전체, `/` 검색(모든 열, 대소문자 무시, `Esc` 지움), `Enter` 상세, `q`·`Ctrl+C` 종료.
- 저장(검색 중이면 검색에 맞는 서버만, 서버당 한 줄): `s` 현재 목록 → `account_result_<상태>.tsv`(`문제전체`·`전체` 포함), `S` 상태별 → `auth_info_out/<상태>.tsv`. **현재 폴더**에 열 `hostname`·`service_ip`·`mgmt_ip`·`status`(합친 계정 상태)·`detail`(탭 구분, 0600)로 저장합니다. 같은 이름은 새로 쓰고, `auth_info_out/` 의 예전 다른 파일은 지우지 않습니다. 원본 결과 파일은 덮어쓰지 않습니다.
- 창이 좁으면 모델·벤더·상세 열을 숨기고, 잘린 상태는 맨 아래 줄에 보입니다(`Enter` 상세 화면에는 모든 열이 나옵니다). 최소 40x10.

※ [Disclaimer] 본 도구는 참고용(보조 도구)입니다. 화면의 분류는 결과 파일의 `result` 값을 보여 줄 뿐이므로, 랜덤한 서버 몇 대를 직접 확인하십시오.

---

### 2.14 다른 서버를 거쳐 접속 — `-J`

이 서버에서 BMC 에 직접 닿지 않을 때, BMC 에 닿는 다른 서버를 SSH 통로로 거쳐 접속합니다. 적지 않으면 예전처럼 직접 접속합니다.

```bash
bash bios.sh -J jumphost                       # 화면(TUI)
bash bios.sh -J                                # REDFISH_SSH_JUMP 에 정해 둔 서버를 거침
bash bios.sh -J jumphost -profile VM -plain    # 다른 옵션·명령과 함께
bash bios.sh -J jumphost access                # auth_info 로 넘어가도 같은 서버를 거침
```

- **이름을 빼고 `-J` 만 적으면** 환경변수 `REDFISH_SSH_JUMP`(`~/.cshrc` 의 `setenv REDFISH_SSH_JUMP jumphost`)의 서버를 거칩니다. 변수만 있고 `-J` 가 없으면 직접 접속합니다. 대상 이름을 함께 적을 때는 `-J` 를 맨 뒤에 둡니다.
- **변수 정하기**: `auth_info` 나 `hw_info` 의 `install.sh` 가 한 번 묻고 `~/.cshrc` 에 넣어 줍니다. 직접 넣어도 됩니다.
- **접속**: `root`, 22번 포트, `~/.ssh` 의 비밀번호 없는 키(`id_ed25519`·`id_ecdsa`·`id_rsa`)를 씁니다(`gossh -J` 와 같음). 다른 계정이나 포트는 쓸 수 없고 경유는 1단계만 됩니다.
- **이름 해석**: BMC 이름은 **이 서버의** hosts 파일로 찾습니다. 경유 서버의 `/etc/hosts` 는 보지 않습니다.
- **경유 서버에 남는 것이 없습니다**: 설치할 것이 없고, BMC 와의 HTTPS 를 그대로 흘리기만 해서 BMC 비밀번호는 경유 서버가 볼 수 없습니다.
- **속도**: 모의 서버 300대(응답 0.1초, 동시 100)에서 직접 8.6초, 경유 9.0초(두 서버 사이 1ms), 10.3초(20ms)였습니다. 결과 파일은 같았습니다.
- **될지 미리 보기**: `ssh -W BMC주소:443 jumphost < /dev/null` 이 오류 없이 끝나면 됩니다. 경유 서버 sshd 가 `AllowTcpForwarding no` 이면 되지 않고, 화면에 그 까닭이 나옵니다.
- **경유 서버에 접속하지 못하면** 서버마다 실패로 적지 않고 시작할 때 멈춥니다. 저장된 호스트 키와 다르면 접속하지 않습니다.
- cron 줄(`-cron-line`)에도 `-J` 가 함께 들어갑니다. `auth_info` 가 `-J` 를 모르는 예전 판이면 직접 접속하지 않고 멈춘 뒤 업데이트를 안내합니다.

## 3. 옵션별 상세 설명

### 3.1 서브커맨드

`biostool` 은 한 바이너리에 서브커맨드가 모여 있고, bash 래퍼가 파일 확인·바이너리 선택·프로파일 메뉴를 맡습니다. 직접 실행하려면 `bin/biostool help` 를 보십시오.

| 서브커맨드 | 래퍼 | 하는 일 | BMC 쓰기 |
|---|---|---|---|
| `bios` | `bios.sh` | **통합 진입점**: 프로파일 점검 + 전체비교(비교서버 / refs JSON / `diff.txt`) + TUI 수정, CSV, 비대화형 `-auto`/`-auto-check`. 2.0절 | **TUI 에서 “위 수정대상을 적용할까요?” 등 확인에 y 일 때만**(`-plain`·`-auto`·`-from-dump` 는 쓰기 없음) |
| `check` | `bios_check.sh` | 프로파일 표준값 점검, 승인 시 Pending 설정, `-dry-run` | **Y 응답 시에만**(PATCH, Dell 은 Job POST) |
| `allcheck` | `all_bios_check.sh` | 모델별 BIOS 전체 Attribute 비교 | 없음 |
| `dump` | `xml.sh` | 사전조사 덤프(GET 전용) | 없음 |
| `ucsm` | `ucsm_check.sh` | Cisco UCSM(XML API) 블레이드 BIOS 실효값 점검, 대상은 UCSM 주소 | 없음 |
| (`auth_info`) `account` | `auth_info create`·`verify`·`fix`·`passwd` — `biostool` 에는 없음 | 1순위 계정 생성(`create`) / 비밀번호 변경(`change`). 2.12절 | **계정 경로만**(POST·계정 멤버 PATCH, 이번에 만든 계정만 DELETE, UCSM 은 aaaUser 하나). Y/n 후 |
| `encrypt` | `encrypt.sh` | 표준입력의 비밀번호를 AES-256-GCM 으로 암호화 | 해당 없음 |
| `profile` | `bios.sh profile add` (전용 래퍼 없음) | 프로파일 TSV 에 태그·모델별 설정 행 추가(`verified=N` 고정). 3.4절 | 없음(프로파일 파일만 씀) |

### 3.2 플래그

플래그 앞에는 `-` 또는 `--` 를 쓸 수 있습니다. 래퍼에 준 인자는 `--profile` 을 뺀 나머지가 그대로 `biostool` 에 전달됩니다.

| 플래그 | 기본값 | 대상 | 설명 |
|---|---|---|---|
| `-J [경유서버]` | (없음) | BMC 에 접속하는 모든 명령 | 이 서버의 SSH 통로로 BMC 에 접속. 2.14절 |
| `-conf <파일>` | `bios.conf` | check allcheck dump | 설정 파일 |
| `-user <파일>` | `user.txt` | check allcheck dump | 대상 목록 파일(BMC 계정 ID 는 conf 의 `user`) |
| `-hosts <파일>` | `/etc/hosts` | check allcheck dump | 이름 해석에 쓸 hosts 파일 |
| `-profile <이름>` | (필수) | check | `profile_dir/<이름>.tsv`. 경로 문자(`/` `\` `..`)는 쓸 수 없음. (`bios_check.sh` 는 `--profile`) |
| `-from-dump <디렉터리>` | (없음) | check allcheck | 접속 대신 덤프에서 읽기. `dump` 와는 함께 쓸 수 없음 |
| `-retry-from <경로>` | (없음) | check allcheck | 이전 결과 폴더 또는 그 안의 `retry.txt`. `-user` 와 함께 쓸 수 없음. `dump` 에는 쓸 수 없음 |
| `-dry-run` | `false` | check | 설정 없이 보낼 PATCH·Job 만 출력. Y/N 안 묻음. `allcheck` 에는 쓸 수 없음 |
| `-no-prompt` | `false` | check | FAIL 이 있어도 묻지 않고 종료(아무것도 설정하지 않음) |
| `-stdin-ok` | `false` | check | 표준입력이 터미널이 아니어도(파이프·파일) Y/N 을 읽음. 자동화 전용(경고 출력) |
| `-rf-conf <파일>` | 환경변수 `RF_TOOL_CONF`, 없으면 `/etc/rf_tool/rf.conf` | check allcheck dump | 2순위(예비) 계정 파일. 파일이 없으면 기능 꺼짐. 2.10절 |
| `-ucsm` | `false` | account | 대상이 Cisco UCSM(XML API, 로컬 사용자). 대상은 UCSM 주소. 2.12절 |
| `-j <N>` | `100` (최대 300) | account | 동시 처리 수. 처음 10대는 한 대씩 처리(웜업) |
| `-dry-run`·`-no-prompt`·`-stdin-ok` | | account | create: 계획만 / 묻지 않고 목록만 / 터미널이 아닌 입력의 y/n 허용. change 는 `-dry-run` 만 의미 있음(새 비밀번호는 터미널 직접 입력) |
| `-list-max <N>` | check 100 / allcheck 20 / ucsm 20 / account 20 | check allcheck ucsm account | check: `[OK]` 호스트 이름을 나열할 최대 대수. allcheck: 차이 상세·특이사항·오류에 나열할 호스트 수. ucsm: FAIL·UNVERIFIED 서버, MAPPING_MISSING·UNSUPPORTED 묶음을 나열할 최대 수 |
| `-user-xml <파일>` | (없음) | bios, check, allcheck | XML API(UCSM/CIMC)로만 점검할 대상 목록 (IP·이름, 점검만 — 전체비교·설정 제외). 이름 대상은 bios.conf `xml_host_prefix`(기본 c)로도 XML 로 갑니다 |
| `-fail-max <N>` | `200` | check | `[FAIL 상세]`·`[설정 불가]`·`[적용 안 됨]` 에 보여 줄 최대 줄 수(넘으면 `fail.tsv`·`apply_result.tsv` 안내) |
| `-diff <파일>` | `diff.txt` | allcheck | 기준(정상) 호스트 목록. 한 줄에 hostname(뒤에 태그를 적을 수 있음) |
| `-ignore <파일>` | `ignore_attrs.txt` | allcheck | 비교 제외 속성 목록. 파일이 없으면 내장 기본 목록, `-ignore` 로 직접 준 파일이 없으면 오류 |
| `-diff-max <N>` | `30` | allcheck | 호스트당 터미널에 보일 차이 속성 수(넘으면 `all_diff.tsv` 안내) |
| `-conf`·`-user`·`-hosts`·`-profile`·`-from-dump` | 위와 같음 | bios | `bios` 에서도 같은 뜻. `-profile` 은 TUI 에서는 생략하면 화면에서 고르고, `-plain`·`-auto` 에서는 필수(`-auto` 는 `auto_profile` 로 대체 가능). `-user` 를 주면 TUI 가 대상을 묻지 않고, `-profile` 을 주면 프로파일도 묻지 않음 |
| `-ref <hostname>` | (없음) | bios | 전체비교 비교서버(쉼표·공백으로 여러 개). 대상 목록에 있으면 다시 접속하지 않음. TUI 에서는 수집 직후 바로 전체 설정 비교까지 실행(설정 확인은 그대로 묻음) |
| `-ref-json <파일>` | (없음) | bios | 전체비교 기준 속성 JSON(`bios_export.sh`·`allcheck -export-attrs` 결과). 파일 이름만 주면 `refs_dir` 에서 찾음 |
| `-diff <파일>` | (없음) | bios | 전체비교 기준 목록(모델별 기준 호스트). `-ref`·`-ref-json`·`-diff` 는 하나만 |
| `-ignore <파일>` | `ignore_attrs.txt` | bios | 전체비교에서 제외할 속성 목록(없으면 내장 목록, `bios.conf` 의 `exclude_attrs` 와 합침) |
| `-plain` | `false` | bios | TUI 없이 색 없는 평문 출력(설정 질문 없음). 표준출력이 터미널이 아니어도 평문 |
| `-auto-check <user> <targets>` / `-auto <user> <targets>` | | bios | 비대화형 점검만 → `check.res_<user>`(`-auto` 는 `_postapply` 도). 설정 없음, 동시에 쓸 수 없음 |
| `-res-dir <폴더>` | `.` | bios | `check.res_<user>` 를 쓸 폴더. `bios.sh` 가 호출한 폴더를 자동으로 넘김 |
| `-targets <대상,...>` | (없음) | dump | 대상을 쉼표·공백으로 직접 지정(지정하면 `-user` 파일 대신 사용, `ip:포트` 가능). `xml.sh` 가 인자를 모아 전달 |
| `-out <디렉터리>` | conf 의 `dump_dir` | dump | 덤프 저장 디렉터리 |
| `-compact` | `false` | dump | 호스트당 1줄 요약 |
| `-key <파일>` | `key.bin` | encrypt | AES-256 키 파일(없으면 새로 생성, 0600) |
| `-out <파일>` | `pass.enc` | encrypt | 암호문 출력 경로 |

`-list-max`·`-fail-max`·`-diff-max` 는 0 이상이어야 합니다. 색은 표준출력이 터미널이고 `NO_COLOR`·`TERM=dumb` 가 없을 때만 켜집니다. `encrypt` 는 비밀번호를 **인자로 받지 않고** 표준입력(파이프)으로만 받습니다(터미널이면 거부).

**래퍼 스크립트**

| 스크립트 | 사용법 | 설명 |
|---|---|---|
| `bios.sh` | `[--profile <이름>] [biostool bios 옵션...]` / `-auto\|-auto-check <user> <targets.txt>` | **통합 진입점**. 파일 확인(`bios.conf`·`pass.enc`·`key.bin`, `-plain`·`-user` 일 때 `user.txt`, `-auto` 일 때 targets.txt) → `biostool bios`. 파일 옵션(`-conf`·`-user`·`-user-xml`·`-hosts`·`-ref-json`·`-diff`·`-ignore`·`-from-dump`·`-rf-conf`)의 상대경로는 늘 호출한 폴더 기준으로 바꿔 넘김(호출한 폴더에 없으면 스크립트 폴더의 같은 이름 파일을 쓰지 않고 멈춤. `-ref-json` 에 파일 이름만 준 것은 `refs_dir` 에서 찾음. `lib.sh` `fix_path_args` — `bios_check.sh`·`all_bios_check.sh` 도 같음, 여기서는 `-retry-from` 폴더도). `-h` 도움말. 2.0절 |
| `bios_export.sh` | `<비교서버> [<대상> ...]` | 속성 JSON 추출(2.4.1절) |
| `bios_check.sh` | `[--profile <이름>] [biostool check 옵션...]` | 옛 전용 옵션이 없고 프로파일을 줬거나 터미널이면 `bios.sh` 로 넘김(2.0절). 그 밖에는 파일 확인 → 프로파일 메뉴(3회까지 재입력) → `biostool check -profile …`. `-retry-from` 이면 `user.txt` 불필요, `-from-dump` 이면 `pass.enc`·`key.bin` 불필요. `-h` 도움말 |
| `xml.sh` | `[--compact] [대상...]` | 대상 인자를 쉼표로 묶어 `biostool dump -targets …`. 대상이 없으면 `user.txt`. **설정은 항상 `./bios.conf` 를 쓰며 `-conf` 등 다른 옵션은 받지 않습니다**(알 수 없는 옵션은 오류). 일부 호스트가 실패해도 안내를 보여 준 뒤 종료코드를 전달 |
| `all_bios_check.sh` | `[-ref <비교서버>] [biostool allcheck 옵션...]` | 인자 없이 터미널에서 실행하면 `bios.sh` TUI 로 넘김(옛 대화형 메뉴 대상 입력 → 1.체크 / 2.전체비교 → 비교서버 입력 은 `-diff-max`·`-list-max`·`-export-attrs` 를 줄 때만). 그 밖에는 파일 확인 후 `biostool allcheck` 실행 |
| `ucsm_check.sh` | `[-user <파일>] [-profile <이름>] [-list-max N] ...` | 파일 확인 후 `biostool ucsm` 실행(읽기 전용). `-h` 도움말. 2.9절 |
| `account_create.sh` | `[-dry-run] [-ucsm] [-j N] [auth_info create 옵션...]` | 파일(bios.conf·user.txt·pass.enc·rf.conf) 확인 후 `auth_info create`. 2.12절 |
| `encrypt.sh` | `[2]` | 비밀번호를 두 번 입력받아 같을 때만 `pass.enc`·`key.bin`(권한 600) 생성. `2` 면 두 번째 계정(`user2`) 비밀번호 → `pass2.enc`(같은 key.bin) |
| `mockbmc.sh` | `<트리이름> [포트]` 또는 `-dir <경로> -listen <주소> -user <ID> [-v]` | mock BMC 기동(개발·검증용). 비밀번호는 환경변수 `MOCKBMC_PASS`. 종료 시 집계 한 줄 출력 |
| `setup.sh` / `build.sh` / `build_os6.sh` | (인자 없음) | 1.2절 |
| `lib.sh` | (직접 실행 안 함) | 래퍼가 `source` 하는 공용 함수: 바이너리 선택·conf 값 읽기 |

종료코드: 래퍼는 필요한 파일이 없으면 `1`, 바이너리를 못 고르거나 go 가 없으면 `2`. `biostool` 은 정상 `0`, 오류 `1`(점검 결과에 FAIL 이 있어도 `0`; `dump` 는 덤프하지 못한 호스트가 있으면 `1`).

### 3.3 설정 파일 `bios.conf`

`key=value` 한 줄씩. `#` 로 시작하는 줄과 빈 줄은 무시하며 **줄 끝 주석은 지원하지 않습니다**. 같은 키가 여러 번 나오면 마지막 값이 적용됩니다. 알 수 없는 키, 그리고 `pass`·`password`·`passwd`·`pw` 키(비밀번호를 conf 에 두는 시도)는 **오류**입니다.

| 키 | 기본값 | 필수 | 설명 |
|---|---|---|---|
| `user` | (없음) | **예** | BMC 계정 ID. 전 벤더 공통 계정 1개를 전제 |
| `pass_file` | `pass.enc` | | 암호화된 비밀번호 파일 |
| `key_file` | `key.bin` | | AES-256 키 파일 |
| `user2` | (없음) | | 두 번째 공용 계정 ID. 계정 생성에서만 씀(점검 접속은 `user`). `user` 와 달라야 함. 2.12절 |
| `user2_role` | (없음) | | 두 번째 계정 권한: `Administrator` / `Operator` / `ReadOnly` (대소문자 무시). `user2` 인데 권한이 해석되지 않는 벤더는 계정 생성 때 묻는다(2.12절) |
| `user2_role_<벤더>` | (없음) | | 벤더별 두 번째 계정 권한(벤더 `dell` `hpe` `lenovo` `supermicro` `cisco` `cray`, 값은 `user2_role` 과 같음). 장비 벤더로 고르고 없으면 `user2_role`. 이미 있는 user2 의 권한이 다르면 RoleId 만 바꾸고 다시 읽어 확인, 틀리면 원래 권한으로 되돌림(`ROLE_UPDATED`/`ROLE_UPDATE_FAIL`). UCSM·HPE iLO4(Oem 권한)는 바꾸지 않음 |
| `pass2_file` | `pass2.enc` | | 두 번째 계정의 암호화된 비밀번호 파일 (`bash encrypt.sh 2`, `key_file` 로 복호화) |
| `concurrency` | `100` | | 처음 동시에 접속할 호스트 수(1~100, 더 크게 적어도 100). 실행 중에 올립니다. ulimit 은 3.5절 참고 |
| `timeout` | `20` | | 요청 1건당 타임아웃(초, 1 이상) |
| `insecure` | `true` | | `true`: BMC 자체서명 인증서 검증 생략 / `false`: 검증 |
| `retries` | `2` | | 일시 오류(UNREACHABLE·TIMEOUT·BMC_ERROR) 자동 재시도 횟수(0 이상, 코드 상한 5). **GET 과 세션 연결 실패만** 재시도하고 PATCH·Job POST·DELETE 는 재시도하지 않으며 401(AUTH_FAIL)은 어떤 경우에도 재시도하지 않음 |
| `auth_fail_stop` | `3` | | AUTH_FAIL 호스트가 이 수에 이르면 새 호스트 접속을 멈추고 나머지를 SKIPPED_AUTH_STOP 으로 기록. 처음 이 수만큼은 한 대씩 접속해 로그인이 한 번이라도 성공하면 병렬로 전환. `0` 이면 끔(계정 잠금 위험) |
| `result_dir` | `results` | | 결과 폴더의 부모 |
| `dump_dir` | `dumps` | | 사전조사 덤프 저장 위치 |
| `profile_dir` | `profiles` | | 프로파일(`<이름>.tsv`) 디렉터리 |
| `exclude_attrs` | (비어 있음) | | 점검·전체비교에서 뺄 BIOS 속성 패턴. `\|` 로 구분, `*` 는 와일드카드, 대소문자 무시(예: `ServiceTag\|*Uuid*\|BootSeq*`). 전체비교는 `ignore_attrs.txt`(없으면 내장 목록)와 **합쳐서** 제외하고, 프로파일 점검은 그 속성 행을 점검하지 않음 |
| `allcheck_set` | `off` | | `on`: 전체비교의 difference 도 TUI “위 수정대상을 적용할까요?” 대상에 넣음 / `off`: 프로파일(`verified=Y`) 항목만 설정. `on` 이어도 같은 모델·같은 속성 이름 목록·같은 BIOS 버전·쓰기 가능 벤더이고, 적용 때 레지스트리 형식이 Enumeration·Integer·Boolean 인 속성일 때만 |
| `protect_attrs` | (비어 있음) | | **절대 바꾸지 않을** BIOS 속성 패턴 **추가**. `\|` 로 구분, `*` 는 와일드카드, 대소문자 무시(예: `MemTest\|*Watchdog*\|ProcX2Apic`). 서버 고유값·부팅·보안·RAID·PXE·NIC 관련은 내장 목록으로 이미 막혀 있고 이 키나 `ignore_attrs.txt` 로 끌 수 없음(더하기만). 2.0절 |
| `refs_dir` | `refs` | | 전체비교 기준 속성 JSON 폴더(`-ref-json` 이름 검색, TUI 기준 목록). `bios_export.sh` 결과 `attrs/<호스트>.json` 을 넣어 둠 |
| `auto_profile` | (비어 있음) | | 비대화형 `-auto`/`-auto-check` 에서 `-profile` 을 주지 않았을 때 쓸 프로파일 이름. 비우면 `-profile` 필수 |
| `auth_info_dir` | `/opt/auth_info` | | 계정 기능을 맡는 `auth_info` 설치 폴더. 찾지 못하면 메뉴에서 묻고 저장 |
| `hw_info_dir` | `/opt/hw_info` | | `bash bios.sh hw` 가 실행할 `hw_info` 설치 폴더 |
| `rf_conf` | (비어 있음) | | 메뉴에서 "앞으로 이 파일만 사용"으로 고른 관리자 계정 파일. `bash bios.sh rf-conf` 로 바꿈. 파일이 없어지면 다른 파일로 바꾸지 않고 다시 물음 |
| `xml_host_prefix` | `c` | | `bios`·`check`·`allcheck` 에서 hostname(`-m`·포트를 뗀 이름, 대소문자 무시)이 이 접두어로 시작하면 Redfish 대신 Cisco UCSM/CIMC **XML API** 로 점검(읽기 전용, 전체비교·설정 제외). 쉼표로 여러 개(`c,ucs`). 비우면 이름으로는 XML 로 보내지 않음(`-user-xml` 목록만 XML). IP 대상은 접두어와 관계없이 Redfish. 2.0절 |

같은 BMC 로 가는 연속 요청은 최소 100ms 간격을 두며(BMC 부하 방지), 환경변수 프록시는 거치지 않고 리다이렉트는 따라가지 않습니다.

### 3.4 프로파일 `profiles/<이름>.tsv`

표준값 파일 1개가 프로파일 1개입니다. **탭 구분**(엑셀에서 그대로 붙여넣기 가능, 끝의 빈 열은 무시)이며 첫 줄은 머리글이고 `#` 로 시작하는 줄과 빈 줄은 무시합니다(줄 끝 주석 없음).

```text
vendor	model	std_name	attribute	value	verified
DELL	R660	system_profile	SysProfile	PerfOptimized	N
DELL	R660	hyper_threading	LogicalProc	Enabled	N
DELL	*	llc_prefetch	LlcPrefetch	Enabled	N
HPE	DL360 Gen11	hyper_threading	ProcHyperthreading	Enabled	N
```

| 열 | 설명 |
|---|---|
| `vendor` | 벤더(`DELL` / `Dell Inc.` 모두 `dell` 로 비교) |
| `model` | 모델. 공백·하이픈·밑줄·벤더 접두(`ProLiant`·`PowerEdge`·`ThinkSystem` 등)를 지워 비교(`DL360 Gen11` = `DL360Gen11` = `ProLiant DL360 Gen11`). `*` 는 그 벤더의 공통 행 |
| `std_name` | 표준 항목 이름(소문자·숫자·밑줄) |
| `attribute` | BMC 의 속성 이름(대소문자 무시로 찾음) |
| `value` | 기대값. `A\|B` 로 허용값 여러 개(하나라도 같으면 OK). **값 비교는 대소문자까지 같아야 함**(Cisco 처럼 소문자 값은 행에 그대로). 둘 다 10진 정수면 정수로 비교(`05` = `5`) |
| `verified` | `Y` 또는 `N` |

**구역 `# [redfish]` / `# [xml]`.** 한 파일에 두 프로토콜의 기대값을 함께 둡니다. 주석 줄 `# [redfish]` 아래 행은 Redfish(Bios Attributes) 점검용(위 표 그대로), `# [xml]` 아래 행은 Cisco UCSM/CIMC XML API 점검용입니다(대소문자·공백 무시, 구역 표시가 없는 윗부분은 `[redfish]`). 열은 같은 6열이고 `[xml]` 구역에서만 다음이 다릅니다.

```text
# [xml]
CISCO	UCS B200 M4	system_profile	biosVfCPUPerformance.vpCPUPerformance	hpc	N
CISCO	UCS B200 M4	hyper_threading	biosVfIntelHyperThreadingTech.vpIntelHyperThreadingTech	enabled	N
# UNMAPPED CISCO UCS B200 M4 llc_prefetch: none_of_candidates
```

- `attribute` 는 `<xml_class>.<xml_attribute>` 입니다(`xml_class` 는 `bios` 로 시작하는 클래스만). `value` 는 UCSM 이 보고하는 **소문자 그대로** 적습니다.
- `vendor` 는 `CISCO` 만 쓸 수 있고 모델에 `*` 를 쓸 수 없습니다(모델 이름은 UCSM 표기 `UCS B200 M5` ↔ PID `UCSB-B200-M5` 를 같게 비교). `verified=Y` 는 쓰지 않습니다(XML 은 읽기 전용이라 설정 대상이 아님).
- `# UNMAPPED <벤더> <모델> <std_name>: <사유>` 주석은 그 항목이 `MAPPING_MISSING` 인 사유로 쓰입니다(조사했으나 대응하는 XML 속성이 없는 항목).
- 같은 `std_name` 에 행이 둘이면 둘 다 각각 점검합니다(예: `system_profile` 의 `vpCPUPerformance=hpc` 와 `vpEnergyPerformance=performance`).
- `bios.sh`·`ucsm_check.sh`(`-profile <이름>`, 기본 VM)가 이 구역을 읽습니다. 예전의 `bios_json/standard_map/standard_bios_map_xml.tsv` 와 `-xml-map` 은 없어졌습니다.

규칙:

- **모델 선택:** 같은 `std_name` 에서 모델이 정확히 맞는 행이 있으면 그것만 쓰고, 없으면 `*` 행을 씁니다(항목별로 따로 판단).
- **허용값 `A|B` 와 설정 표기 선택:** `value` 가 `Enabled|Enable` 처럼 여러 표기면 **점검은 어느 쪽이든 OK** 입니다. 설정(Y)·`-dry-run` 은 그중 하나만 보내야 하므로 **BMC 레지스트리가 허용하는 표기**를 고릅니다(여럿이면 파일 순서의 첫 번째). 레지스트리에 정확히 맞는 표기가 없으면 대소문자만 다른 레지스트리 표기를 씁니다. 예: 프로파일 `Enabled|Enable` + Lenovo 레지스트리 `Enable|Disable` → `"Enable"` 을 보냄(`Enabled` 아님). 레지스트리가 없거나 맞는 표기가 하나도 없으면 첫 값을 그대로 쓰고 기존 안전 검사(`INVALID_VALUE`)가 거부합니다. 시험은 2.11절 시나리오 6.
- **후보 이름:** 한 `std_name` 에 행이 여러 개면 속성 이름 **후보**입니다. 파일 순서가 우선순위이고, 실제 BMC 에 있는 첫 후보의 `value`·`verified` 를 적용합니다.
- **표준 4항목**(`system_profile`, `hyper_threading`, `llc_prefetch`, `sub_numa_cluster`)은 프로파일에 행이 없어도 항상 점검 대상이며 행이 없으면 `MAPPING_MISSING` 입니다. 그 밖의 `std_name` 행은 추가 점검 항목이 됩니다.
- **`verified=Y` 는 모델을 지정한 행에만** 쓸 수 있습니다. **`*` 행에 `verified=Y` 를 쓰면 프로파일 로드 오류**입니다(검증하지 않은 모델에도 맞으므로 쓰기 허가를 줄 수 없음). `*` 행은 점검 비교용입니다.
- `verified=Y` 는 첫 실장비에서 dry-run 본문을 **사람이 확인한 뒤에만** 표시합니다. `N` 인 모델은 FAIL 이어도 `UNVERIFIED` 로 점검만 되고 Y 를 눌러도 설정되지 않습니다.
- 같은 (벤더, 모델, 항목, 속성) 행이 중복되면 오류입니다. `profiles/VM.tsv` 에 들어 있는 행은 **엑셀 표에서 가져온 시작값(전부 `verified=N`)** 이며 첫 실장비에서 확정해야 합니다([FIRST_RUN.md](FIRST_RUN.md)).
- **`profiles/VM_research.tsv`(연구용)** 는 조사 데이터(`bios_json/`)에서 만든 Redfish(JSON) 표준값입니다. 모든 행이 `verified=N` 이라 점검만 되고 설정은 되지 않습니다. 생성 스크립트 `bios_json/standard_map/map_bios_attrs.ps1` 와 오프라인 검증 결과 [profile_validation.md](bios_json/standard_map/profile_validation.md)(120행: OK 89, 허용값 확인 불가 29, Supermicro UI 이름만 2, 오류 0)가 있습니다. 검증은 데이터 대조일 뿐 실장비 확인이 아닙니다. 수동 보정 2건(Lenovo `Enabled|Enable`·`Disabled|Disable` 둘 다 허용, SD650 V3 hyper_threading 대체 후보 `Processors_HyperThreading`)은 `map_bios_attrs.ps1` 로 다시 만들면 덮어써지니 다시 적용하십시오.

#### 프로파일에 설정 행 추가 — `profile add` (TUI `p` 키)

프로파일을 엑셀·편집기로 고치지 않고도, 모델이 정해진 설정 행을 명령 한 줄로 더할 수 있습니다. `[프로파일 점검]` 화면의 `p` 키(범위 선택 → `<속성> <값>` 입력 → 미리보기 → 확인 → 쓰기 → 해당 호스트 재점검)와 같은 핵심 기능입니다.

```bash
# 태그 gold 가 붙은 서버들이 보고한 모델마다 같은 행을 추가 (그 서버들에 읽기 전용으로 1회 접속)
bash bios.sh profile add -profile VM -tag gold -set "LogicalProc=Enabled"

# 모델 1종에만 추가 (접속하지 않음 — 속성 이름은 입력 그대로)
bash bios.sh profile add -profile VM -model "DELL/R660" -set "hyper_threading:LogicalProc=Enabled"

# 쓰지 않고 미리보기만
bash bios.sh profile add -profile VM -model "DELL/R660" -set "ProcCStates=Disabled" -dry-run
```

| 플래그 | 설명 |
|---|---|
| `-profile <이름>` | 고칠 프로파일(`profile_dir/<이름>.tsv`). 필수 |
| `-tag <태그>` / `-model "벤더/모델"` | 대상 범위. 정확히 하나만. `-tag` 는 `user.txt` 둘째 칸 태그이며 그 서버들의 모델마다 행을 만들고(프로파일에는 태그 칸이 없음), `-model` 은 그 모델 1종 |
| `-set "속성=값"` / `"std_name:속성=값"` | 추가할 설정(여러 번). 값에 `A\|B` 허용. `std_name` 을 생략하면 표준 항목 이름(`hyper_threading` 등) 또는 속성 이름의 소문자·밑줄 변환 |
| `-user` `-conf` `-hosts` `-from-dump` | `-tag` 로 모델을 알아낼 때만 쓰는 대상·접속 옵션(`-from-dump` 면 덤프에서 읽어 접속 없음) |
| `-force` | 같은 행이 다른 값으로 이미 있을 때 새 값으로 덮어씀. 없으면 충돌 시 아무것도 쓰지 않고 종료코드 1 |
| `-dry-run` | 미리보기만 하고 쓰지 않음 |

- 행은 `# [redfish]` 구역 끝에 더해지고 주석·기존 행·`# [xml]` 구역은 그대로입니다. 쓰기 전에 `<이름>.tsv.bak.<일시>` 로 백업하고, 결과를 다시 읽어 검증한 뒤 임시 파일 + rename 으로 바꿉니다.
- **`verified` 는 항상 `N`** 입니다. 쓰기 허가 `Y` 는 지금처럼 사람이 파일을 직접 고쳐 올립니다(첫 실장비에서 dry-run 본문을 확인한 뒤).
- 보호 속성(서비스태그 등 고유값, 부팅·보안·RAID·NIC)은 거절하고(`[입력 거절]`), 그 모델 호스트에 없는 속성은 그 모델만 건너뜁니다(`건너뜀: 이 모델에 없는 속성`). 같은 값이 이미 있으면 `이미 있음`.
- 모델 지정 행을 더하면 그 `std_name` 의 `*` 행은 그 모델에서 더 쓰이지 않습니다(미리보기에 안내).
- BMC 에는 읽기만 합니다. 업데이트(`update.sh`)가 `profiles/` 를 병합하는 방식은 파일 단위이므로, 명령으로 고친 프로파일은 업데이트 전에 백업하십시오.

### 3.5 입력 파일 형식

| 파일 | 형식 |
|---|---|
| `user.txt` | 한 줄에 대상 하나(`IP` / `이름-m` / `이름`, 뒤에 `:포트` 가능, 뒤에 공백/탭 + 태그 한 단어를 선택으로 적을 수 있음). `#` 주석·빈 줄 무시, 중복은 처음 것만. 태그는 BIOS 점검·비교용이고, 계정 명령·`auth_info` 에서는 표시용 hostname (서버는 관리 IP 로 구분하므로 같은 값이어도 합치지 않음) |
| `diff.txt` | 한 줄에 기준 호스트 하나(`user.txt` 와 같은 이름 해석). 두 번째 칸은 태그(`user.txt` 에 태그가 있을 때만 쓰고 같은 태그의 대상과만 비교, 없으면 무시) |
| `ignore_attrs.txt` | 한 줄에 패턴 하나, `#` 주석, 대소문자 무시, `*` 만 와일드카드. 파일이 있으면 그 파일만 씀(`allcheck`). `bios` 는 이 목록(없으면 내장 기본 목록)과 `bios.conf` 의 `exclude_attrs` 를 합쳐 씀 |
| `refs/*.json` | `bios_export.sh`(`allcheck -export-attrs`)가 만든 호스트별 BIOS 속성 JSON(호스트·벤더·모델·BIOS 버전·속성 전체). 전체비교 기준으로 고르며 `refs_dir` 에 둠 |
| `targets.txt` (`-auto`) | `user.txt` 와 같은 형식(한 줄에 대상 하나). 호출한 폴더 기준 경로 |

**동시 접속과 ulimit.** 호스트마다 연결이 열리므로 `ulimit -n`(열린 파일 수)이 동시 수 + 40 이상이어야 합니다(기본 100 이면 1024 로 충분). 모자라면 한도에 맞는 수로 낮춰 실행하고 올리는 방법을 알려 줍니다(2.0절 "동시 실행 수가 더 올라가지 않을 때").

### 3.6 결과 상태 코드 표

#### 점검(`check`) — 항목 단위 (`result.tsv` 의 `result`)

| 상태 | 의미 | 재시도 | Y 설정 대상 |
|---|---|---|---|
| `OK` | 현재값 = 기대값 | - | - |
| `PENDING_OK` | 현재값은 다르나 Pending 이 기대값(재부팅 대기). Dell 은 예약된 BIOS 설정 Job 이 확인될 때, 확인 못 하면 경고 | - | - |
| `FAIL` | 현재값 ≠ 기대값(`verified=Y` 행) | - | ○ |
| `UNVERIFIED` | 불일치지만 `verified=N` → 설정 불가(dry-run 시험 출력만) | - | × |
| `PENDING_EXISTS` | 불일치인데 남의 Pending(우리 항목이 아닌 속성, 또는 기대값도 현재값도 아닌 Pending)이 있음 | - | × (**남의 Pending 은 건드리지 않음**) |
| `PENDING_NO_JOB` | Dell: Pending 은 기대값인데 예약된 BIOS 설정 Job 이 없음 → 재부팅해도 반영되지 않을 수 있음 | - | ○ (`verified=Y` 이고 남의 Pending 이 없을 때만 같은 값을 다시 PATCH + Job) |
| `MAPPING_MISSING` | 프로파일에 이 모델 행이 없거나 후보 속성이 BMC 에 없음 → 덤프 자동 저장 | × | × |

#### 점검 — 호스트 단위 (`std_name` 이 `-` 인 한 행)

| 상태 | 의미 | 자동 재시도 | `retry.txt` |
|---|---|---|---|
| `UNREACHABLE` | 연결 거부·no route·DNS | ○ (지수 백오프, conf `retries`) | ○ |
| `TIMEOUT` | 응답 시간 초과 | ○ | ○ |
| `BMC_ERROR` | 5xx | ○ | ○ |
| `AUTH_FAIL` | 401(또는 로그인 403). rf.conf 가 있으면 **1순위가 401 일 때만** 벤더 예비 계정으로 1회 더 시도하고, 둘 다 실패해야 `AUTH_FAIL`(2.10절) | **금지**(계정 잠금·로그인 실패 기록 방지) | × (계정부터 고칠 것) |
| `SKIPPED_AUTH_STOP` | AUTH_FAIL 차단기가 작동해 접속하지 않음 | - | ○ |
| `UNSUPPORTED` | Redfish 미지원(`/redfish/v1` 404, Bios 리소스 없음·속성 비어 있음 등. Cisco UCSM 관리형, Supermicro X11 이하 등) | × | × |
| `HTTP_ERROR` | 그 밖의 4xx·3xx·응답 해석 실패 | × | × |
| `NO_HOSTS_ENTRY` | `/etc/hosts` 에 `이름-m` 이 없음 | × | × |
| `NO_DUMP` | `-from-dump` 폴더에 그 호스트 덤프가 없음 | × | × |

리포트에서는 `UNREACHABLE`·`TIMEOUT`·`BMC_ERROR`·`HTTP_ERROR` 가 `[접속불가]`, `AUTH_FAIL` 이 `[계정 오류 AUTH_FAIL]`, 나머지 호스트 오류가 `[기타 오류]` 구역에 나뉘어 나옵니다(상태 값과 `result.tsv` 는 그대로).

호스트 대표 상태(상단 집계)는 오류가 있으면 그 상태, 없으면 항목 중 가장 나쁜 것(FAIL → PENDING_NO_JOB → PENDING_EXISTS → UNVERIFIED → MAPPING_MISSING → PENDING_OK → OK)입니다.

#### 설정(Y) — 항목 단위 (`apply_result.tsv` 의 `status`)

| 상태 | 의미 | `apply_failed.txt` |
|---|---|---|
| `APPLIED` | PATCH 후 Settings 재조회로 Pending 반영 확인 | |
| `APPLY_UNCONFIRMED` | BMC 는 받았으나 반영을 확인하지 못함(Settings 재조회 실패·Pending 불일치·Dell Job 생성 실패) → 재점검·BMC 화면 확인 | ○ |
| `ALREADY_OK` | 재조회해 보니 현재값 또는 Pending 이 이미 기대값(Dell 은 Job 도 확인) → 쓰지 않음 | |
| `CHANGED` | 점검 이후 모델·Settings 경로·속성이 바뀜 → 쓰지 않음 | |
| `PENDING_EXISTS` | 점검 이후 남의 Pending 이 생김 → 쓰지 않음 | |
| `UNVERIFIED` | 프로파일 재검증 실패(모델을 지정한 `verified=Y` 행 없음, 모델명이 비어 있음) → 쓰지 않음 | |
| `SKIPPED_READONLY` | 레지스트리에서 ReadOnly → 보내지 않음 | |
| `INVALID_VALUE` | 허용값 밖·형식 불일치·위험 속성명 등 안전 검사 거부 → 보내지 않음 | |
| `DEPENDS_ON_PROFILE` | 시스템 프로파일 변경이 먼저(다른 항목이 종속될 수 있음) → 프로파일 항목만 보내고 나머지는 재부팅 후 재점검해 다시 설정 | |
| `SET_NOT_SUPPORTED_VENDOR` | Dell·HPE·Lenovo 외(Cisco·Supermicro 등) → 접속하지 않음 | |
| `DUPLICATE_TARGET` | 같은 BMC(IP:포트)를 가리키는 앞의 대상에서 처리 → 두 번 쓰지 않음 | |
| `PROTECTED_ATTR` | 보호 속성(2.0절)이 섞여 있음 → 그 호스트는 접속도 하지 않고 통째로 쓰지 않음 | |
| `CANCELED` | TUI 에서 `Ctrl+X` 로 취소해 시작하지 않음 | ○ |
| `REJECTED` | BMC 가 400 등으로 거부 | ○ |
| `SET_UNSUPPORTED` | 404/405/501, Settings·Job 경로를 만들 수 없음(허용목록 밖 포함) | ○ |
| `SET_ERROR` | 5xx·타임아웃·연결 끊김: **쓰기 결과 불명**(재시도하지 않음, 재점검 필요) | ○ |
| `AUTH_FAIL` | 인증 실패(재시도하지 않음) | ○ |
| `SKIPPED_AUTH_STOP` | 차단기 작동 → 접속하지 않음 | ○ |
| `UNREACHABLE` `TIMEOUT` `BMC_ERROR` `HTTP_ERROR` `UNSUPPORTED` | 쓰기 전 로그인·조회 단계의 호스트 오류 | ○ |

설정 단계는 **자동 재시도하지 않습니다**(비멱등 호출). 실패 대상은 `apply_failed.txt` 로 알려 주며, 재점검(`bios_check.sh`)으로 현재 상태를 확인한 뒤 필요하면 다시 Y 를 누르십시오.

#### 전체 비교(`allcheck`)

| 상태 | 의미 | `retry.txt` |
|---|---|---|
| `SAME` | 제외 속성을 뺀 모든 속성이 기준과 같음 | |
| `DIFF` | 차이 있음(속성 단위 상태는 아래) | |
| `REFERENCE` | 기준 호스트 자신이라 같은 모델의 다른 기준이 없어 비교하지 않음 | |
| `NO_REFERENCE` | 이 모델의 기준 호스트가 `diff.txt` 에 없음(비교하지 않고 목록화) | |
| `REF_UNREACHABLE` | 이 모델의 기준일 수 있는 호스트를 모두 읽지 못함 | ○ |
| 호스트 오류 | `UNREACHABLE` `TIMEOUT` `BMC_ERROR` `SKIPPED_AUTH_STOP` 는 `retry.txt` ○, `AUTH_FAIL` `UNSUPPORTED` `HTTP_ERROR` `NO_HOSTS_ENTRY` `NO_DUMP` 는 × | |

- `-ref <hostname>`(비교서버 직접 지정, `-diff` 와 함께 쓸 수 없음): `diff.txt` 를 읽지 않고, 리포트가 "기준" 대신 "비교서버" 로 표기하며 모두 같으면 `모두 동일` 한 줄을 냅니다. 화면 리포트 전체는 `report.txt` 로도 저장됩니다.
- 속성 단위(`all_diff.tsv`): `DIFF`(값 다름), `ONLY_REF`(기준에만 존재), `ONLY_HOST`(대상에만 존재; BIOS 버전이 다르면 흔함).
- **한쪽에만 있는 속성은 설정(맞추기)하지 않습니다.** `ONLY_REF`(대표·기준에만 있음)를 대상에 억지로 넣으면 벤더별 BMC 가 어떻게 응답할지 실장비에서 확인하지 않았고 BIOS 버전·모델 차이일 가능성이 높아서, 도구는 보내지 않고 `대표서버 기준으로 맞추기` 체크 목록에 `[-] (제외: 대표서버에만 있음…)` 로 사유와 함께 보입니다. `ONLY_HOST` 도 같은 이유로 설정 대상이 아닙니다. 비교에서는 N/A(`(N/A)`) 로 나옵니다.
- 고유값(서비스태그·시리얼·MAC·IP·iSCSI 식별자 등)은 `ignore_attrs.txt` 와 상관없이 `ignored` 수로만 세고 `DIFF` 가 되지 않습니다(2.0절 “고유값은 항상 비교에서 뺍니다”).
- 특이사항(`summary.tsv` 의 `notes`): `BIOS_VER_DIFF`(대상 버전 ≠ 기준 버전, 비교는 그대로 진행), `MULTI_REF`(같은 모델 기준이 여럿: BIOS 버전이 같은 쪽, 없으면 `diff.txt` 순서의 첫 기준). 태그 모드의 `NO_REFERENCE` 는 `태그 <태그> 의 기준이 … 에 없음` / `태그 <태그> 기준과 모델이 다름` 을 남깁니다.

#### 통합 점검(`bios`) — 화면·CSV 의 태그 3종

화면(색상 줄)·CSV 는 위의 원래 상태를 세 태그로 묶어 보여 주고 원래 상태명은 비고에 남깁니다. `result.tsv` 의 상태 값은 바뀌지 않습니다.

| 태그 | 원래 상태 |
|---|---|
| `[OK]` | `OK`, `PENDING_OK`, `SAME`, `REFERENCE`(전체비교의 기준 서버 자신 — 속성마다 자기 값을 기준값·현재값으로) |
| `[difference]` | `FAIL`, `UNVERIFIED`, `PENDING_EXISTS`, `PENDING_NO_JOB`, `DIFF`, `ONLY_HOST`(기준에 없고 대상에만 있는 속성 — 기준값 `(없음)`) |
| `[N/A]` | `MAPPING_MISSING`, `NO_DUMP`, `ONLY_REF`(대상에 속성 없음), 접속·조회 실패(`UNREACHABLE`·`AUTH_FAIL` 등 호스트 단위 오류, 화면에서는 태그·현재값·비고 빨강) |

XML 로 점검한 호스트(Cisco)는 프로파일 점검 줄의 비고에 `XML` 이 붙고(폴백으로 Redfish 가 되면 `XML 실패 → Redfish`), 전체비교 줄은 `[N/A]` + 비고 `XML 대상 — 비교 제외(읽기 전용)` 입니다(내부 상태 `XML_READONLY`, 오류가 아니라 제외라 화면에서 회색). 서비스 프로파일로 서버를 가렸을 때는 비고에 `[XML SP=...]` 가 붙습니다.

호스트 단위로 `CANCELED`(TUI 에서 Ctrl+X 로 조회를 취소해 접속하지 않은 호스트)는 `retry.txt` 에 모이므로 그 파일을 `-user` 로 넘겨 `bios.sh` 를 다시 실행하면 됩니다.

#### 사전조사(`dump`) — `index.tsv` 의 `status`

`OK`, `PARTIAL`(일부 리소스 실패 또는 호스트당 120경로 상한), `SAVE_FAIL`(저장 실패), 그리고 `UNREACHABLE` `TIMEOUT` `BMC_ERROR` `AUTH_FAIL` `UNSUPPORTED` `HTTP_ERROR` `NO_HOSTS_ENTRY` `SKIPPED_AUTH_STOP`(HTTP 코드가 있으면 `AUTH_FAIL(HTTP 401)` 처럼 붙음).

---

## 4. 문서별 설명

| 파일 | 설명 |
|---|---|
| `README.md` | 이 문서: 설치·빌드·사용법·옵션·상태 코드·주의사항 |
| [ARCHITECTURE.md](ARCHITECTURE.md) | 폴더·파일별 역할 표, “OO 추가면 볼 곳” 가이드, 안전 설계 요약 |
| [WORKFLOW.md](WORKFLOW.md) + `workflow*.svg` | 점검·설정·사전조사·전체 비교·재시도·계정 생성과 통합 진입점 `bios.sh`(`workflow_bios.svg`)·auto_setup 연동 `-auto`(`workflow_auto.svg`)의 작업 흐름도(mermaid, 렌더링한 SVG 포함) |
| [계획서_v0.2_TUI.md](계획서_v0.2_TUI.md) | 통합 점검(TUI)·색상 줄·CSV·제외 목록·`-auto` 의 확정 사양과 단계 |
| [FIRST_RUN.md](FIRST_RUN.md) | 첫 실장비 절차와 사람이 확인할 항목 목록(결과를 어디에 반영할지 포함) |
| [PR_CHECKLIST.md](PR_CHECKLIST.md) | 수정·배포 전 체크리스트(바이너리 재빌드·두 바이너리 커밋·보안 테스트 등) |
| [CHANGELOG.md](CHANGELOG.md) | 변경 이력(v0.1.0), 버전 태그 안내 |
| [사용법.txt](사용법.txt) | 수동 시험용 명령만 모은 목록(각 명령 위에 `#` 설명) |
| [ACCOUNT_SPEC.md](ACCOUNT_SPEC.md) | 계정 생성·비밀번호 변경 확정 사양(인터뷰 결과)과 구현 시 지킬 규칙 |
| `account_create.sh` · `cmd/biostool/account*.go` | 계정 생성(래퍼)·생성/변경 구현·허용목록 본문 검사·터미널 입력(2.12절) |
| [계획서.md](계획서.md) | 설계 원본·인터뷰 결정·성공기준 검증 현황·단계 진행표 |
| `setup.sh`, `build.sh`, `build_os6.sh` | 오프라인 빌드 / os8 빌드 / os6(RHEL6) 빌드 |
| `bios.sh` | **통합 진입점**(TUI 점검·전체비교·수정, `-plain`, `-auto`/`-auto-check`) → `biostool bios`. 2.0절 |
| `bios_check.sh`, `xml.sh`, `all_bios_check.sh`, `bios_export.sh`, `encrypt.sh`, `lib.sh` | 실행 래퍼(점검·설정 / 사전조사 / 전체 비교 / 속성 JSON 추출 / 비밀번호 암호화 / 공용 함수). `bios_check.sh`·`all_bios_check.sh` 는 조건에 따라 `bios.sh` 로 넘김 |
| `mockbmc.sh` | mock BMC 기동(개발·검증용). 빌드 완료 `bin/mockbmc`(`_os6`)가 있으면 그대로 사용 |
| `testcase/` | `rf_fallback_case.sh`(2순위 계정·접속불가 구분·표기 선택 시험)와 설명. 2.11절 |
| `bin/biostool`, `bin/biostool_os6`, `bin/mockbmc`, `bin/mockbmc_os6`, `bin/mockucsm`, `bin/mockucsm_os6` | 빌드 완료 바이너리(os8 / RHEL6, mock 서버 포함) — 저장소에 **커밋**되어 있음 |
| `cmd/biostool/` | Go 소스(점검·설정·덤프·전체 비교·재시도·Redfish 클라이언트, Cisco XML 대상 점검 `xmlhost.go`, 통합 점검 `unified*.go`·TUI `tui_*.go`·출력 `lineout.go`/`csvout.go`/`checkres.go`·설정 계획 `setplan.go`·보호 속성 `protect.go`)와 테스트 |
| `refs/` | (선택) 전체비교 기준 속성 JSON 폴더. 2.0절 |
| `cmd/mockbmc/`, `internal/mockbmc/` | mock BMC 서버와 가상 BMC 수천 대를 한 리스너에 올리는 Farm(시험용) |
| `cmd/mockucsm/`, `internal/mockucsm/` | Cisco UCSM/CIMC XML API mock 서버(시험용, `aaaLogin`·`configResolveClass`·`aaaLogout` 만 응답). `testcase/demo_env.sh` 가 사용 |
| `testdata/` | mock 용 **합성** Redfish 트리 6종(+ 테스트용 프로파일). 실제 덤프가 아님 → [testdata/README.md](testdata/README.md) |
| `profiles/VM.tsv` | 표준값(프로파일) — 엑셀 표 시작값, 전부 `verified=N` |
| `profiles/VM_research.tsv` | 표준값(프로파일, 연구용) — 조사 데이터 기반 Redfish(JSON) 값, 전부 `verified=N`. 3.4절 |
| `ucsm_check.sh` · `cmd/biostool/ucsm.go` · `internal/ucsmxml/` | Cisco UCSM 읽기 전용 점검 래퍼와 구현(2.9절) |
| `bios.conf.example`, `user.txt.example`, `diff.txt.example`, `ignore_attrs.txt.example` | 설정·입력 파일 예시(실제 값 없음) |
| `go.mod` | `module biostool`, `go 1.20`, 외부 패키지는 `vendor/` 의 `golang.org/x/crypto` 만 |
| `.gitignore`, `.gitattributes` | 실제 호스트·계정·결과물 커밋 차단 / `.sh` 등은 LF 로 체크아웃 |
| 저장소 루트 `.github/workflows/redfish-ci.yml` | 이 폴더가 바뀔 때 build/vet/test 자동 실행 |

---

## 주의사항 (Disclaimer)

> 본 스크립트 및 툴은 100% 신뢰하기보다는 참고용(보조 도구)으로 사용하는 것을 권장합니다.

> **설정 변경(Y 적용) 후에는 랜덤한 서버 몇 대를 직접 확인해 실제로 변경되었는지 확인하십시오.** (BMC 웹 화면·BIOS Setup 에서 값을 보거나, 재부팅 후 `bios_check.sh` 로 재점검합니다.) 이 도구가 출력하는 `APPLIED` 는 “BMC 의 Pending 에 기대값이 들어간 것을 재조회로 확인했다”는 뜻일 뿐, BIOS 에 실제로 반영되었다는 보증이 아닙니다.

- **이 도구는 아직 실제 BMC 에서 검증되지 않았습니다(v0.1.0).** 모델을 처음 만날 때는 [FIRST_RUN.md](FIRST_RUN.md) 의 절차대로 1대부터 확인하십시오. 속성 이름·허용값·Settings 경로·Dell Job 동작은 실제 응답으로 확정해야 합니다.
- **통합 점검(`bash bios.sh`)의 수정 단계도 같은 규칙입니다.** TUI 에서 “위 수정대상을 적용할까요?”(수정제외가 있으면 “수정제외 항목을 확인했습니다. 진행할까요?” 까지)에 y 를 누를 때만 쓰고, `-plain`·`-auto`·`-auto-check`·`-from-dump` 는 쓰지 않습니다. 전체비교 difference 는 `allcheck_set=on` 일 때만(비교서버와 BIOS 버전이 같고 Enumeration·Integer·Boolean 속성만), 프로파일 항목은 `verified=Y` 일 때만 설정되며 `[충돌]` 항목은 설정하지 않습니다. **수정 뒤에는 랜덤한 서버 몇 대를 직접 확인해 실제로 변경되었는지 확인하십시오.** 태그 `[N/A]` 는 “문제 없음”이 아니라 “판정할 수 없음”입니다. TUI 에서 Ctrl+C/Ctrl+Z 는 무시되고(종료는 q 두 번), 작업 취소는 Ctrl+X 입니다.
- **서버 고유값·부팅·보안·RAID·PXE·NIC 속성은 절대 바꾸지 않습니다.** IQN·IP·ServerName·BootMode·SecureBoot·TPM·`*Raid*`·`*Pxe*`·`*Nic*` 등은 코드에 고정된 보호 목록(2.0절)으로 막혀 있고 설정 파일로 끌 수 없습니다. 보호 속성이 하나라도 섞인 호스트는 접속도 하지 않고 통째로 쓰지 않습니다(`PROTECTED_ATTR`). 다만 목록은 속성 이름 패턴이므로 **확인 화면의 `(수정제외)` 와 `(수정대상)` 을 꼭 읽고** 적용하십시오.
- **재부팅을 하지 않습니다.** 설정은 BMC 의 Pending 까지이고 **다음 재부팅 때 반영**됩니다. 반영 전에는 현재값이 그대로이며 재점검에서 `PENDING_OK` 로 보입니다. Dell 은 iDRAC Job Queue 에 BIOS 설정 Job 이 있어야 반영됩니다(없으면 `PENDING_NO_JOB`).
- **BMC 로그에 흔적이 남습니다.** 호스트당 로그인/로그아웃 기록 1쌍, 설정(Y)을 하면 설정 변경(및 Dell 은 Job) 기록이 추가됩니다. 같은 기능을 짧은 간격으로 반복 실행하지 마십시오. 세션 생성을 지원하지 않는 BMC 는 Basic 인증으로 폴백하므로(`auth=basic`) 요청마다 인증 기록이 남을 수 있습니다. 기존 로그·Job·남의 Pending 은 절대 건드리지 않습니다.
- **`testdata/` 는 합성 자료입니다.** 공개 문서를 바탕으로 사람이 만든 것이라 실제 BMC 덤프가 아니며 속성명·허용값·경로가 실제 장비와 다를 수 있습니다. 테스트가 통과한 것은 실제 장비에서 된다는 뜻이 아닙니다.
- **미검증 모델은 설정하지 않습니다.** `verified=Y`(모델을 지정한 행)만 Y 로 설정되고 `*` 행은 `verified=Y` 를 쓸 수 없습니다. 쓰기는 Dell·HPE·Lenovo 만 하며 Cisco·Supermicro 와 Cisco UCSM 관리형·Supermicro X11 이하는 점검만(안 되면 `UNSUPPORTED`)입니다. Cisco UCSM 관리형 블레이드는 Redfish 점검 대신 `ucsm_check.sh`(읽기 전용)로 봅니다(2.9절).
- **AUTH_FAIL(401)은 재시도하지 않고, 차단기(`auth_fail_stop`)가 계정 잠금을 막습니다.** 공통 계정이 틀렸을 때 수천 대에 시도하지 않도록 처음 몇 대만 접속하고 멈춥니다. `auth_fail_stop=0` 으로 끄면 계정이 잠길 수 있습니다. 계정 잠금 정책이 있는 환경에서는 비밀번호를 먼저 확인하십시오.
- **실제 RHEL6 커널(2.6.32)에서의 기동은 확인되지 않았습니다.** `bin/biostool_os6` 는 Go 1.20.14 정적 빌드이고 CentOS 6 userland(bash 4.1.2)에서의 동작은 확인했지만, 랩의 커널은 4.18 입니다. 회사 RHEL6 에서 처음 실행할 때 `bin/biostool_os6 help` 가 뜨는지부터 확인하십시오.
- 점검·설정 결과(`results/`)에는 호스트 이름·모델·BIOS 설정값이 들어 있고 `pass.enc`·`key.bin` 은 비밀번호와 직결됩니다. 모두 커밋 금지(`.gitignore` 등록)이며 필요 없으면 직접 삭제하십시오. 결과 파일 권한은 0600 입니다.
- **계정 생성·비밀번호 변경(2.12절) 후에는 랜덤한 서버 몇 대를 직접 골라 실제로 로그인되는지 확인하십시오.** 이 기능의 벤더별 방식은 문서 근거이며 실제 BMC 로 확인하지 않았습니다. 생성은 기본이 Y(빈 입력)이므로 `-dry-run` 으로 대상과 본문을 먼저 확인하십시오. rf.enc·key.bin(2순위 admin 비밀번호)은 권한 600 을 지키고 저장소에 커밋하지 마십시오.
- 이름이 같은 대상(`host` 와 `host-m`)은 처음 줄만 점검합니다(`-user-xml` 에도 있으면 그쪽). 이름과 IP 처럼 표기가 다른데 같은 BMC 를 가리키면 둘 다 점검하되 설정은 한 번만 합니다(`DUPLICATE_TARGET`). 입력 목록에 같은 서버를 다른 표기로 중복해 넣지 않는 것이 좋습니다.

---

## 5. 전역 명령어로 사용하기 (선택 사항)

빌드된 실행 파일을 PATH 환경 변수에 포함된 디렉터리로 이동하거나, 실행 파일이 있는 경로를 PATH에 추가하면 어디서든 명령어처럼 사용할 수 있습니다.

```bash
# 방법 1: 이 폴더를 PATH 에 추가 (래퍼 스크립트와 bin/ 을 그대로 쓰는 방법 — 권장)
echo 'export PATH="$PATH:/opt/redfish"' >> ~/.bashrc      # /opt/redfish = 이 폴더를 놓은 경로
bios.sh --profile VM                # 어디서든 실행 (스크립트가 자기 폴더로 이동해 실행합니다. -auto 의 targets.txt·check.res_<user> 는 호출한 폴더 기준, -user·-conf·-hosts 같은 파일 옵션의 상대경로도 호출한 폴더 기준)

# 방법 2: 바이너리만 복사 (직접 biostool 을 쓰는 경우)
sudo cp bin/biostool /usr/local/bin/biostool        # RHEL6 은 bin/biostool_os6 를 biostool 이름으로 복사
```

- 래퍼 스크립트는 `cd "$(dirname "$0")"` 로 **자기 폴더**에서 `lib.sh`·`bin/`·`profiles/`·`bios.conf` 를 찾으므로, 스크립트만 `/usr/local/bin` 으로 복사하거나 **심볼릭 링크로 걸면 동작하지 않습니다**(`lib.sh` 를 찾지 못함). 폴더를 PATH 에 추가하는 방식(방법 1)을 쓰십시오.
- 바이너리만 복사했다면 `bios.conf`·`user.txt`·`profiles/` 등을 **현재 디렉터리 기준**으로 찾으므로, 작업 디렉터리로 이동하거나 `-conf`·`-user` 로 경로를 지정하십시오(예: `biostool check -profile VM -conf /opt/redfish/bios.conf …`, 프로파일 위치는 conf 의 `profile_dir`).
