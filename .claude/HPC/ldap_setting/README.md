# ldap_setting

대상 노드들의 **LDAP · DNS · NTP · autofs 설정을 일괄 적용**하는 도구입니다.

> 처음 쓰는 분은 [사용법.md](사용법.md)를 먼저 보세요.
>
> 작업 흐름은 [WORKFLOW.md](WORKFLOW.md), 폴더·파일별 역할은 [ARCHITECTURE.md](ARCHITECTURE.md)를 참고하세요.

관리 노드에서 Go 바이너리를 실행하면, 사이트별 적용 스크립트를 만들어 `gossh` 로
대상 노드에 밀어 넣고 실행합니다. 적용 후 정합성 검사는 같은 저장소의
[`../ldap_check/`](../ldap_check/) 가 담당합니다.

- 저장소를 통째로 내려받으면 **폐쇄망에서 그대로 빌드**됩니다. 외부 의존성이 없습니다(Go 표준 라이브러리만 사용).
- `CGO_ENABLED=0` 정적 빌드라 RHEL 7 을 포함한 구형 배포판에서도 glibc 버전과 무관하게 동작합니다.
- 대상 노드에 Go 도 jq 도 필요 없습니다. 노드에서 도는 것은 bash 뿐입니다.
- 파일을 **통째로 덮어쓰지 않고 해당 키만 갱신**합니다.

---

## 1. 빌드 및 설치 방법

### 1.1 사전 준비

| 항목 | 필요 위치 | 비고 |
|---|---|---|
| Go 툴체인 | 관리 노드 | `go.mod` 기준 1.26.5. 빌드할 때만 필요 |
| `gossh` | 관리 노드 | 저장소의 [`.claude/공통/gossh/v2`](../../공통/gossh/v2/) |
| bash / awk / sed | 대상 노드 | 기본 설치분으로 충분 |

> **`gossh` 는 v2 를 쓰십시오.** 구버전에는 명령 앞뒤 따옴표를 잘라내는 버그가 있어
> 원격 주입이 깨집니다. `gossh -h` 에 `-cf` 와 `-b` 가 보이면 v2 입니다.

### 1.2 내려받아 빌드하기

```bash
git clone https://github.com/qazx2675/myrepo.git
cd "myrepo/.claude/HPC/ldap_setting"
./setup.sh
```

`setup.sh` 는 `GOPROXY=off` 로 인터넷 접속을 시도하지 않고 `bin/ldap-config-engine` 을 만듭니다.

수동 빌드:

```bash
CGO_ENABLED=0 go build -o bin/ldap-config-engine ./cmd/ldap-config-engine
```

### 1.3 설정 파일 채우기

```bash
cp conf/ldap_config.conf.sample conf/ldap_config.conf
cp conf/assets.txt.sample       conf/assets.txt
chmod 600 conf/ldap_config.conf
```

- `conf/ldap_config.conf` — 인프라별 DNS/NTP/LDAP 값과 사이트 규칙.
  **bindpw 가 평문이므로 커밋 금지** (`.gitignore` 등록됨).
  이 파일은 `../ldap_check/ldap_config.conf` 와 **같은 내용이어야 합니다.**
- `conf/assets.txt` — 자산현황. `hostname site` 한 줄에 하나 (구분자는 탭 또는 공백, 셋째 칸부터는 설명·비고로 보고 무시).

```
svr001	a1
svr002	a3
```

<!-- dev-only -->
### 1.4 설치 확인

```bash
go test ./...     # 단위 테스트
./test_all.sh     # 장비 없이 돌리는 왕복 회귀 테스트
bash test_change.sh      # ldap_change.sh, ip_change.sh 의 질문, 화면, LOG, 종료 코드 (PTY, python3 필요)
```

`test_all.sh` 는 적용 결과를 `../ldap_check/ldap_check.sh` 로 검사하므로 **그 디렉터리가 함께 있어야 합니다.**
다른 위치에 뒀다면 `CHECK=<경로> ./test_all.sh` 로 지정하십시오.

<!-- /dev-only -->

### 1.5 이미 배포된 서버의 코드만 갱신하기 — `update.sh`

실 서버(예: `/root/ldap_setting`)에 이 폴더를 통째로 복사해 독립적으로 운영하는 경우,
`conf/ldap_config.conf` · `conf/assets.txt` 에는 이미 실제 값이 채워져 있을 것입니다.
새 버전이 나왔을 때 이 두 파일은 그대로 두고 **코드만** 갱신하려면:

```bash
# 1) 새 버전을 어딘가에 받아둠 (git clone 등)
git clone https://github.com/qazx2675/myrepo.git /tmp/myrepo

# 2) 실 서버에서 실행 중인 디렉터리에서
cd /root/ldap_setting
./update.sh /tmp/myrepo/.claude/HPC/ldap_setting

# 3) 반드시 재빌드
./setup.sh
```

- `conf/ldap_config.conf`, `conf/assets.txt` 는 갱신 전 임시 위치에 백업했다가 그대로
  복원합니다 — **내용이 절대 바뀌지 않습니다.**
- `bin/`(빌드 산출물)과 `.git/` 은 동기화 대상에서 제외합니다. 갱신 후에는 반드시
  `./setup.sh` 로 다시 빌드해야 새 코드가 반영됩니다.
- `rsync` 가 있으면 그걸 쓰고, 폐쇄망이라 없으면 `find`+`cp` 로 자동 대체합니다.
- 소스와 대상이 같은 디렉터리이거나, 소스가 `ldap_setting` 프로젝트로 보이지 않으면
  (`go.mod`/`cmd/` 없음) 아무것도 하지 않고 오류로 멈춥니다.
- 갱신 후 `conf/ldap_config.conf.sample` 과 실제 `conf/ldap_config.conf` 를 `diff` 해서
  새로 추가된 키가 있는지 확인하십시오. 스키마가 바뀌었다면 새 키는 자동으로 채워지지
  않으므로 직접 넣어야 합니다.

---

## 2. 사용 방법

### 2.1 표준 절차 — 반드시 이 순서로

> 적용, 체크, 되돌리기는 묻는 대로 답하며 쓸 수 있는 **`./ldap_change.sh`**(2.1-a)를 권장합니다. 아래 `deploy_ldap.sh` 방식은
> 새 설정 파일 양식, VIP 대역, CCC 인프라, auto.appl 이동, `/appl` 마운트 체크를 지원하지 않습니다 (3.2).

```bash
# 1) 무엇이 바뀔지 먼저 확인 (파일을 건드리지 않음)
./scripts/deploy_ldap.sh -infra zxcv -dry-run

# 2) 소수 노드에 먼저 적용하고 로그인·id·ls /appl 확인
./bin/ldap-config-engine -config conf/ldap_config.conf -assets conf/assets.txt \
                         -infra zxcv -host svr001

# 3) 문제 없으면 전체 적용 + 검증
./scripts/deploy_ldap.sh -infra zxcv

# 4) 나중에 검증만 다시
./scripts/deploy_ldap.sh -infra zxcv -check-only
```

### 2.1-a 대화형으로 실행하기 — `ldap_change.sh`

명령행 플래그를 외우지 않고 묻는 대로 답하면서 적용, 체크, 되돌리기를 하고 싶을 때 씁니다.
`ip_change.sh`(IP 변경 툴)와 같은 방식이며(계정 선택, `LOG/`, 양식 만들기, y/N 질문), 이 스크립트가
`scripts/run.sh` 를 대체합니다. **적용 후 체크(설정 파일과 /appl 마운트)까지 한 번에** 합니다.

```bash
./ldap_change.sh                      # 적용: 대상 확인 -> 인프라 선택 -> 재시작 Y/N -> dry-run -> 요약 -> y/N -> 적용 -> 체크
./ldap_change.sh -check               # 체크만 (인프라, auto.appl 위치를 묻고 노드는 바꾸지 않음)
./ldap_change.sh -rollback            # 가장 최근 백업으로 되돌리기 (재시작 여부만 묻고 확인 후 실행)
./ldap_change.sh -hosts <파일>        # 대상을 파일로 지정 ("hostname" 또는 "hostname 새IP")
./ldap_change.sh -p                   # SSH 비밀번호를 가려서 입력받음 (키 인증이면 필요 없음)
./ldap_change.sh -h [옵션|주제]       # 도움말 (옵션과 주제마다 설명, 실행 명령, 순서, 출력 예시, 주의할 점)
```

**설치와 준비**

| 항목 | 내용 |
|---|---|
| 위치 | `ldap_setting/` 바로 아래. 다른 폴더에서 실행하거나 심볼릭 링크로 불러도 항상 이 폴더의 `conf/`, `LOG/`, `work/`, `{계정}.txt` 를 씁니다 |
| `user_route=""` | 스크립트 위쪽 변수. `info_mn.sh`, `info.sh` 가 있는 폴더를 적으면 계정을 번호로 고릅니다. 비워 두면 환경변수 `LDAPC_USER` 로 계정을 지정해야 합니다 |
| `ldap_check_dir=""` | 스크립트 위쪽 변수. `ldap_check.sh` 가 있는 폴더. 비워 두면 `../ldap_check` (두 폴더를 같은 부모 아래에 두면 됩니다) |
| 엔진 | 관리 서버의 OS 에 맞는 `bin/ldap-config-engine_os6`(OS 6 이하) 또는 `_os8`(OS 7 이상). 없으면 `setup.sh` 가 만든 `bin/ldap-config-engine`. `LDAPC_ENGINE=<경로>` 로 지정할 수도 있습니다 |
| gossh | PATH 의 `gossh`. 다른 경로는 `GOSSH=/usr/local/bin/gossh` |
| 대상 목록 | `./{계정}.txt` 에 한 줄에 `hostname` 또는 `hostname 인프라`. 없으면 양식을 만들고 끝냅니다. 둘째 칸에 인프라를 쓰면 그 줄은 그 인프라로 설정합니다(CCC 는 `ccc12` 나 숫자만 `12` 로 쓰면 `{N}` 에 번호를 넣음). 인프라가 여럿이면 인프라별로 차례로 실행합니다(자세히는 사용법.md 4.9절). **둘째 칸에 IP 를 쓰면 오류**이고 `-hosts` 를 안내합니다 |
| 필요한 파일 | 엔진, gossh, `conf/ldap_config.conf`, `ldap_check.sh` 를 **질문하기 전에** 모두 확인하고 없는 것을 한꺼번에 알려 줍니다. `conf/assets.txt` 는 인프라를 고른 뒤에 확인하므로(되돌리기만 시작 전에), 자산현황에 문제가 있어도 수동 입력의 최종 확인(설정 파일 미리보기, i/I)까지는 갑니다 |

**진행 순서** (적용)

```
user 선택 -> 대상 확인 -> 저장된 인프라 선택 또는 수동 입력(N+1 설정 추가 / N+2 일회성 적용 / N+3 CCC 설정 추가)
  -> (CCC 인프라면) 1~3자리 번호 입력 -> (자산현황에 없는 서버가 있으면, 일회성 제외) 이번 실행용 사이트 선택
  -> 서비스 재시작 Y/N -> (N 이고 일반 인프라면) auto.appl 을 /root 로 이동 Y/N   (기본값 없음, Enter 만 누르면 다시 묻습니다)
  -> dry-run(사이트, VIP, 양식, 바뀔 내용) -> 요약 -> "적용할까요? (y/N)"
  -> 적용 -> 적용에 성공한 노드만 체크 -> 실패한 노드는 따로 표시 -> 다음 할 일 안내
```

| 재시작 | 이동 | 새 auto.appl | 서비스 | 체크 기준 |
|---|---|---|---|---|
| Y | 묻지 않음 | /etc/auto.appl | 적용 후 재시작 | /etc/auto.appl |
| N | Y | /root/auto.appl | mv_appl.sh 실행 때 재시작 | /root/auto.appl (마운트 보류) |
| N | N | /etc/auto.appl | 재시작 안 함 | /etc/auto.appl (마운트가 다르면 WARN) |

이동했다면 끝에 아래 안내를 **절대경로와 복사해서 그대로 실행되는 따옴표**로 보여 줍니다.
네트워크 작업(IP 변경과 재부팅)이 끝난 뒤 안내된 `gossh` 명령을 실행하면 `/root/auto.appl` 이 `/etc/auto.appl` 로 옮겨지고
서비스가 재시작되며 `/root/mv_appl.sh` 만 지워집니다. 그 뒤 안내된 `-check`(auto.appl 위치는 `/etc/auto.appl`)로 `/appl` 마운트까지 확인합니다.

```
/etc/auto.appl 이 /root 로 이동되었습니다.
네트워크 작업이 끝난 뒤 실행하십시오:
  gossh -w /opt/ldap_setting/work/kim_20261130_141248.EkhwpI/kim.txt "bash /root/mv_appl.sh"
원복이 끝나면 /appl 마운트까지 확인하십시오. auto.appl 위치는 /etc/auto.appl 을 선택합니다:
  LDAPC_USER=kim /opt/ldap_setting/ldap_change.sh -check -hosts /opt/ldap_setting/work/kim_20261130_141248.EkhwpI/targets.txt
```

**`-hosts` 와 work 폴더**: `-hosts <파일>`(한 줄에 `hostname` 또는 `hostname 새IP`)로 실행하면 먼저 파일 전체를 검사하고(오류가 있으면 줄 번호와 이유를
보이고 노드와 폴더를 건드리지 않음), `work/{계정}_{시각}.{무작위}/`(IP 변경 툴이 연계하면 `{계정}_ip_{시각}.{무작위}`, 권한 700)에
`{계정}.txt`(hostname 만, `gossh -w` 용)와 `targets.txt`(새 IP 포함, 다시 실행과 체크용)를 만듭니다. 원래 `./{계정}.txt` 는 바꾸지 않습니다.
상대 경로는 스크립트를 부른 곳 기준입니다. 이전 실행의 `targets.txt` 를 `-hosts` 로 다시 줄 수 있습니다.
`-check` 와 `-rollback` 에 `-hosts` 를 주면 work 폴더를 만들지 않고 읽기만 합니다. 가능한 조합: `-hosts` 는 `-check`, `-rollback`, `-p` 와 모두 쓸 수 있고
`-check` 와 `-rollback` 은 함께 쓸 수 없습니다(종료 코드 2). 모르는 옵션도 종료 코드 2 입니다.

**수동 입력**: 저장된 인프라 목록 뒤에 세 가지가 있습니다(`3.1-c`): `N+1` 설정 추가(7단계 화면에서 입력해 저장하거나 이번만 사용),
`N+2` 일회성 적용(DNS/NTP·binddn·bindpw·uri1~3·appl 하나만 입력, 등록된 DNS/NTP 힌트 표시, 저장하지 않고 모든 노드에 같은 URI 순서와 appl 적용),
`N+3` CCC 설정 추가(`infra.<이름>.kind = ccc`, `{N}` 양식, 사이트별 키 없음, 설정 파일에 저장). 끝나면 엔진의 종료 코드와 결과 파일의 `status=`·`kind=` 가
서로 맞을 때만 이어서 진행하고, 맞지 않으면 노드를 건드리지 않고 중단합니다. 저장했으면 설정 파일을 고치지 않고 바로 적용하며, 저장하지 않았으면(일회성 적용
또는 이번만 사용) 권한 600 임시 설정으로 이번 작업만 하고 끝나면 지우며 "나중에 -check 하려면 같은 값을 다시 입력해야 한다"고 알려 줍니다. `-check` 에서도
수동 입력 세 가지를 모두 고를 수 있습니다.

**자산현황에 없는 서버**: 인프라 선택 뒤 실행 초반에(적용과 `-check` 모두, 일회성 적용은 묻지 않음) 자산현황(`conf/assets.txt`, `ev01~ev03` 을 뗀 BM 이름 포함)에
없는 대상 서버가 있으면 `'모두 같은 사이트 / 서버마다 고르기'` 로 사이트를 고릅니다(`default_site` 가 있으면 `Enter`=기본값). 이번 실행에만 임시 파일(`-site-file`)로
쓰며 `assets.txt` 는 바꾸지 않고, 요약과 체크에서 노란색 `'이번에 고른 사이트'` 로 표시합니다.

**CCC 인프라**: 목록에 `(CCC)` 로 표시되며 고르면 1~3자리 번호를 입력받아 `binddn`/`bindpw` 의 `{N}` 에 입력 그대로 넣습니다(`1` → `ccc1_search`, `123` → `ccc123_search`).
재시작 `N` 이어도 `auto.appl` 이동 질문(`-check` 에서는 위치 질문)을 하지 않고, 노드의 `/etc/auto.appl` 을 `/etc/auto.appl.bak.<시각>` 으로 옮기며 `/etc/auto.master` 의
`/etc/auto.appl` 줄을 지웁니다.

**한 번의 실행에서는 같은 설정**을 씁니다. 설정 파일을 권한 600 의 임시 복사본으로 만들어 dry-run, 적용, 체크가 모두 그 복사본을 읽으므로, 실행 중에
다른 사람이 설정 파일을 바꿔도(수동 입력 저장 등) 이번 실행은 영향받지 않습니다. 복사본은 끝나면(`Ctrl+C`, `kill` 포함) 지웁니다.

**종료 코드**: `0` 정상(취소 포함) / `1` 준비, 입력, 설정 오류(노드를 바꾸기 전에 멈춤 포함) / `2` 잘못된 옵션 / `3` 일부 노드의 적용, 체크 실패 /
`130` Ctrl+C / `143` kill. 적용 도중에 멈추면 "일부 노드가 이미 바뀌었을 수 있다"고 알리고 `-check` 와 `-rollback` 명령을 보여 줍니다.

**화면과 LOG**: 엔진이 다른 프로그램을 위해 내는 줄(`NODE|`, `CHECK|` 등)은 화면에 보이지 않고, 같은 정보를 사람이 읽는 표로 보여 줍니다.
색은 화면에만 씁니다(기본 사이트나 이번에 고른 사이트를 적용한 노드, WARN, 보류는 노란색 / FAIL 은 빨간색, `NO_COLOR` 를 지정하면 끔). `LOG/{계정}.log`(권한 600)에는 색 코드가
없고 bindpw 와 비밀번호가 남지 않습니다.

**`-p`**: 시작할 때 `/dev/tty` 로 비밀번호를 가려서 입력받아 셸 변수에만 두었다가 엔진의 `-p` 인자로 넘깁니다. 이 스크립트의 인자, 환경변수, 파일, LOG 에는 없습니다.
엔진이 gossh 를 실행할 때 프로세스 목록에 보일 수 있는 것은 기존 한계입니다 (믿을 수 있는 관리 서버에서 키 인증으로 쓰십시오).

**IP 변경 연계**: `ip_change.sh` 위쪽의 `ldap_change_tool` 에 이 스크립트의 **절대경로**를 적으면 IP 적용 후 OK 인 노드만 이어서 진행합니다 (`./ldap_change.sh -h link`,
`../ip_change/README.md`). 이 스크립트는 IP 툴을 호출하지 않습니다. 연계할 때 쓰는 환경변수: `LDAPC_USER`(계정), `LDAPC_FROM_IP`(연계 실행: 재시작 질문 앞 경고와 폴더 이름),
`LDAPC_LINK_OUT`(만든 `targets.txt` 경로를 적을 파일), `LDAPC_COLOR`(색 유지). 직접 실행할 때는 쓰지 않습니다.

**`scripts/deploy_ldap.sh` 의 한계**: 이 스크립트는 그대로 두었지만 새 설정 파일 양식(`@template`), VIP 대역, CCC 인프라(`kind = ccc`), 사이트별 공통 URI 순서, auto.appl 이동 방식, `/appl` 마운트 체크,
인프라를 지정한 체크를 지원하지 않습니다. **적용과 체크에는 `ldap_change.sh` 를 쓰십시오.** (`deploy_ldap.sh` 는 예전 방식으로 쓰던 곳을 위해 남겨 둔 것입니다.)
`scripts/run.sh` 는 삭제되었고 `ldap_change.sh` 가 대신합니다.

도움말은 `./ldap_change.sh -h` (옵션과 주제 목록), `-h check` 또는 `-h -check` 처럼 보면 됩니다. 주제: `run`, `manual`, `site`, `vip`, `template`, `mv_appl`, `link`.
`-h` 는 명령줄 어디에 있어도 도움말만 보여 주므로(`-rollback -h` 는 되돌리지 않고 전체 도움말) 계정, 엔진, 설정 파일 없이도 볼 수 있습니다.

### 2.2 엔진 직접 실행

```bash
./bin/ldap-config-engine -config conf/ldap_config.conf \
                         -assets conf/assets.txt \
                         -infra zxcv -dry-run
```

```
인프라=zxcv  대상=120대  사이트=a1,a3  모드=DRY-RUN (실제 변경 없음)
----------------------------------------------------------------------
[a1] 80대 → gossh 전송
  svr001                   OK
  svr002                   NOCHANGE
...
----------------------------------------------------------------------
NOCHANGE     35대
OK           85대
```

### 2.3 생성될 스크립트를 눈으로 보기

```bash
./bin/ldap-config-engine -config conf/ldap_config.conf -infra zxcv -site a1 -print-script
```

무엇이 노드에서 실행되는지 그대로 나옵니다. 대규모 적용 전에 한 번 읽어 보십시오.

### 2.4 되돌리기 (rollback)

적용할 때마다 `<파일>.bak.<시점>` 백업이 남습니다. **한 번의 적용 실행이 남기는 백업은
전부 같은 시점 값을 쓰므로**, 시점 하나가 "그 적용 직전 상태" 를 정확히 가리킵니다.

```bash
# 1) 어떤 시점으로 돌아갈 수 있는지 먼저 확인
./scripts/deploy_ldap.sh -list-backups

# 2) 무엇이 복원될지 확인 (파일을 건드리지 않음)
./scripts/deploy_ldap.sh -rollback -dry-run

# 3) 가장 최근 적용을 취소
./scripts/deploy_ldap.sh -rollback -infra zxcv

# 4) 특정 시점으로 되돌리기
./scripts/deploy_ldap.sh -rollback-to 20260907153012 -infra zxcv
```

`-list-backups` 출력:

```
  svr001
      20260907153012   /etc/openldap/ldap.conf,/etc/autofs.conf,/etc/sssd/sssd.conf,/etc/resolv.conf,/etc/chrony.conf,/etc/auto.appl
      20260906104455   /etc/resolv.conf,/etc/chrony.conf
```

- 되돌리기에는 **`-infra` 가 필요 없습니다.** 노드에 남아 있는 백업만 보고 판단합니다.
  다만 `-infra` 를 함께 주면 되돌린 뒤 검증까지 이어서 수행합니다.
- 복원된 파일에 대응하는 **서비스만** 재시작합니다(적용과 같은 표).
- 되돌리기는 새 백업을 만들지 않습니다. 같은 시점으로 두 번 되돌리면 두 번째는 `NOCHANGE` 입니다.
- **적용이 새로 만들어낸 파일**(그 전에 없던 파일, 보통 `autofs_ldap_auth.conf`)은 백업이
  없어 되돌릴 수 없습니다. 삭제는 위험하므로 하지 않고 `NO-BACKUP` 으로 보고만 합니다.
  필요하면 직접 지우십시오.

<!-- dev-only -->
### 2.5 실제 장비 없이 시험하기

`-root` 를 주면 `/etc` 대신 그 아래에 기록하고, **서비스도 재시작하지 않습니다.**

```bash
./bin/ldap-config-engine ... -infra zxcv -root /tmp/fixture
ROOT=/tmp/fixture bash ../ldap_check/ldap_check.sh
```

<!-- /dev-only -->

---

## 3. 옵션별 상세 설명

### 3.1 `ldap-config-engine`

| 옵션 | 기본값 | 설명 |
|---|---|---|
| `-config` | `./ldap_config.conf` | 설정 파일 경로 |
| `-assets` | `./assets.txt` | 자산현황 파일 (`hostname site`, 탭 또는 공백) |
| `-infra` | *(없음, 필수)* | 대상 인프라 이름. **기본값을 두지 않습니다** — 다른 인프라 값을 실수로 밀어 넣는 사고를 막기 위해서입니다 |
| `-ccc-num` | *(없음)* | CCC 전용 인프라(`kind = ccc`)에 넣을 번호(1~3자리 숫자, 예: `12`). 입력 그대로 `{N}` 에 치환. CCC 인프라는 필수, 일반 인프라·롤백에는 지정 불가 |
| `-site` | *(전체)* | 이 사이트만 처리 |
| `-host` | *(전체)* | 이 호스트 하나만 처리. 소수 노드 선행 검증에 사용 |
| `-host-file` | *(전체)* | 이 파일에 나열된 호스트만 처리 (한 줄에 `hostname` 또는 `hostname 새IP`, **site 정보 없음**). site 는 `-site-file` → `-assets`(BM 포함) → `default_site` 순으로 조회. 새 IP 는 IPv4 이고 VIP 대역 판단(아래 3.1-a)에만 쓴다. 잘못된 IP·열 3개 이상·같은 호스트의 다른 IP 는 줄 번호와 함께 노드를 건드리기 전에 멈춤 |
| `-site-file` | *(없음)* | 이번 실행에만 쓸 호스트별 사이트 파일 (`hostname 사이트`, 탭 또는 공백). `-assets` 보다 먼저 조회. 롤백과 함께 쓸 수 없음 |
| `-list-unknown-hosts` | `false` | `-host-file` 대상 중 자산현황(`-assets`, `ev01~ev03` BM, `-site-file` 포함)에 없는 호스트(`UNKNOWN\|`), 선택 가능 사이트(`SITES\|`), 기본 사이트(`DEFAULT_SITE\|`)만 출력하고 종료 (노드 접속 없음) |
| `-default-site` | *(없음)* | 자산현황에서 못 찾은 호스트에 쓸 기본 사이트 (`conf` 의 `default_site` 를 덮어씀) |
| `-show-nodes` | `false` | 노드마다 `NODE` 줄(3.1-a)을 출력. VIP 대역이 있는 인프라는 이 옵션 없이도 항상 출력 |
| `-show-sites` | `false` | 노드가 쓰는 사이트마다 `SITE` 줄(3.1-a)을 출력. `ldap_change.sh` 의 요약(URI 순서, appl 값)이 읽음 |
| `-manual-input` | `false` | 수동 입력 화면(`/dev/tty`)을 실행 (3.1-c). `-config`, `-manual-out`, `-manual-kind` 만 함께 쓸 수 있음 |
| `-manual-kind` | `full` | `-manual-input` 의 화면 종류: `full`(7단계 설정 추가), `once`(일회성 적용, 저장 안 함), `ccc`(CCC 설정 추가) |
| `-manual-out` | *(없음)* | `-manual-input` 의 결과 파일 경로(권한 700 폴더 안에 새로 생성) |
| `-dry-run` | `false` | 파일을 바꾸지 않고 바뀔 내용(diff)만 보고. 서비스도 재시작하지 않음 |
| `-print-script` | `false` | 생성될 적용 스크립트를 표준출력으로 찍고 종료. `-site` 필요 |
| `-root` | *(빈값 = 실제 `/etc`)* | 원격에서 기록할 루트. 테스트용. **값이 있으면 서비스 재시작을 건너뜁니다** |
| `-gossh` | `gossh` | gossh 실행 파일 경로 |
| `-u` | `root` | SSH 접속 계정 |
| `-p` | *(없음)* | SSH 비밀번호 |
| `-i` | *(없음)* | SSH 키 파일 |
| `-P` | `22` | SSH 포트 |
| `-c` | *(gossh 기본)* | 동시 접속 수 |
| `-t` | *(gossh 기본)* | 접속 타임아웃(초) |
| `-remote-path` | `/root/ldap_apply.sh` | 원격에 잠시 떨어뜨릴 스크립트 경로. 실행 후 삭제 |
| `-list-backups` | `false` | 각 노드에 남아 있는 백업 시점 목록만 조회. 아무것도 바꾸지 않음 |
| `-rollback` | `false` | 가장 최근 백업 시점으로 되돌리기 |
| `-rollback-to` | *(없음)* | 지정한 백업 시점(숫자 14자리)으로 되돌리기 |
| `-no-restart` | `false` | 서비스를 재시작하지 않음(`sss_cache -E` 도 생략). 되돌린 파일에 대응하는 서비스는 `SKIP-RESTART <서비스> (NO_RESTART)` 로만 기록되므로 반영은 다음 재시작 때 됩니다. 생성 스크립트 헤더에 `NO_RESTART=1` 이 들어갑니다. **auto_setup 이 원복 때 항상 켭니다. 독립 실행 기본은 종전과 동일**(주지 않으면 생성 스크립트가 바이트 단위로 이전과 같음). 적용은 원래 재시작하지 않으므로 실제로 달라지는 것은 되돌리기뿐입니다 |
| `-monitor` | `false` | 60초가 지나도 안 끝나면 제어 터미널(`/dev/tty`)에 호스트별 진행 화면(↑/↓·←/→·Enter)을 띄우고, Ctrl+C 는 5초 안에 3번 눌러야 종료(종료코드 130, 되돌리기 없음). 표준출력 형식은 그대로. 통합 스크립트(`change.sh`)가 켭니다 |

종료 코드: `0` 정상 / `1` 설정·인자 오류 / `2` 일부 노드 FAIL·응답 없음.

### 3.1-a VIP 대역과 `NODE` 줄

인프라에 `infra.<이름>.vip.<VIP 이름>.net/.dns/.ntp` 가 있으면(예: 샘플의 주석), 노드 IP 가 속한 대역의 DNS/NTP 를 기본값 대신 쓴다. URI·appl 은 그대로다.

- 노드 IP: `-host-file` 의 새 IP 가 먼저다. 없는 노드만 gossh 로 접속해(읽기 전용, csh 로그인 셸에서도 동작) `SSH_CONNECTION` 의 **세 번째 값(접속에 쓰인 노드 쪽 IP)** 을 읽는다. VIP 대역이 없는 인프라는 접속하지 않는다. `-rollback`, `-list-backups` 도 확인하지 않는다.
- IP 를 알 수 없는 노드(응답 없음, IPv6 등)는 변경하지 않고 `FAIL` 로 표시하며 기본 DNS/NTP 로 대신 적용하지 않는다. 나머지는 진행하고 종료 코드는 2 다.
- 노드는 (사이트, 대역)별로 묶어 적용한다. 묶음 표시는 `[MR]`(기본값), `[MR/vip1]`. VIP 가 없는 인프라는 예전과 같이 `[MR]` 만 나온다.
- `-print-script` 는 노드 IP 를 알 수 없으므로 기본 DNS/NTP 로 만든 스크립트를 찍고 stderr 에 안내한다.
- 설정 오류(겹치는 대역, 잘못된 CIDR, 호스트 비트(`10.1.10.5/24`), DNS·NTP 없음 또는 4개 이상, 모르는 `vip.*` 키)는 모두 모아 표시하고 노드를 건드리기 전에 멈춘다.

`NODE` 줄(다른 프로그램이 읽는 형식. 바꾸지 마십시오). 결과 요약 앞, `----` 줄 위에 호스트당 한 줄:

```
NODE|<호스트>|site=<사이트>|site_src=<asset|bm|default|site_file>|ip=<IP 또는 ->|ip_src=<file|probe|none>|vip=<default|VIP 이름|none>
```

`-show-sites` 를 주면 `-show-nodes` 와 같은 자리에 노드가 쓰는 사이트마다 한 줄씩(사이트 이름순) `SITE` 줄도 나옵니다. bindpw 는 없습니다.

```
SITE|<사이트>|order=<uri1,uri2,..>|uris=<최종 URI, 공백으로 구분>|storage=<값>|mountpoint=<값>|wappl_mount=<값 또는 ->
```

`site_src`: 자산현황 이름 / ev01~ev03 을 뗀 BM 이름 / 기본 사이트 / `-site-file` 로 이번에 고른 사이트(`default`, `site_file` 은 노란색 표시 대상). `ip_src`: `-host-file` / gossh 접속 확인 / 알 수 없음(VIP 가 없는 인프라는 확인하지 않음). `vip`: `default` 인프라 기본값, 대역 이름, `none` IP 를 확인하지 못해 바꾸지 않는 노드.

### 3.1-b auto.appl 처리 방식, 재시작, 체크

**적용 옵션** (지정하지 않으면 기존 방식 그대로)

| 옵션 | 동작 |
|---|---|
| `-appl-mode legacy` | 기본값. `/etc/auto.appl.bak` 에 대기, `/root/auto_appl_restore.sh` 로 원복 |
| `-appl-mode inplace` | `/etc/auto.appl` 에 바로 적용 |
| `-appl-mode inplace -restart` | 위와 같고, 파일 적용이 모두 성공한 노드의 서비스를 재시작(바뀐 파일이 없어도 재시작) |
| `-appl-mode move` | 새 설정은 `/root/auto.appl`, 원복과 재시작은 `/root/mv_appl.sh` (`-restart` 와 함께 쓸 수 없음) |

- inplace 와 move 는 이 툴이 만들지 않은 `/root/auto.appl`, `/root/mv_appl.sh` 가 있으면 아무것도 바꾸지 않고 FAIL 로 끝납니다. mv_appl.sh 의 표시 줄과 기록된 SHA-256 으로 구분합니다.
- 이전 대기 파일(기존 방식 포함)과 원복 스크립트는 지우지 않고 `/root/<이름>.old.<시각>` 으로 남깁니다. 롤백도 같습니다.
- inplace 와 move 는 바뀐 파일이 있는 모든 시점에 그때의 auto.appl 도 백업합니다.
- 일반 인프라(일회성 포함) 적용 시 노드에 `/etc/auto.master` 가 있고 `/etc/auto.appl` 을 가리키는 주석 아닌 줄이 없으면 백업 후 `"/- /etc/auto.appl"` 줄을 추가합니다(`auto.master` 파일이 없으면 새로 만들지 않음).
- CCC 인프라(`kind = ccc`)는 `/appl` 을 쓰지 않으므로 `-appl-mode move` 를 쓸 수 없고, 노드의 `/etc/auto.appl` 을 `/etc/auto.appl.bak.<시각>` 으로 옮기며 `/etc/auto.master` 에서 `/etc/auto.appl` 줄을 지웁니다(모두 백업·롤백 대상).

**체크**: `-check -check-script <ldap_check.sh> -appl-file etc|root`. 대상·사이트·VIP 묶음은 적용과 같고, 노드의 설정 파일은 바꾸지 않습니다. 재시작도 이동도 하지 않은 적용 직후에는 `-applied-no-restart` 를 붙입니다(마운트 다름·미마운트·응답 없음이 WARN 이 됨). `root` 이면 df 를 실행하지 않고 보류(HOLD)입니다. CCC 인프라는 `-appl-file root` 를 쓸 수 없으며 `/etc/auto.appl` 없음과 `/etc/auto.master` 정리를 확인하고 df 는 생략합니다(`mount=OK`, `mount_reason=ccc`).

**다른 프로그램이 읽는 줄** (각각 한 줄이며 색을 넣지 않음). NODERESULT 는 적용할 때 `-appl-mode` 를 지정한 경우에만 나옵니다.

```
NODERESULT|<호스트>|status=<OK|NOCHANGE|FAIL|NORESULT|UNREACHABLE>|appl_mode=<방식>|restart=<yes|no>|dry_run=<yes|no>
CHECK|<호스트>|status=<OK|WARN|HOLD|FAIL>|files=<OK|FAIL>|diff=<파일,파일 또는 ->|infra=<인프라>|site=<사이트>|site_src=<asset|bm|default|site_file>|node_site=<다른 사이트 또는 ->|vip=<default|VIP 이름|none>|appl=</etc/auto.appl|/root/auto.appl|->|mount=<OK|WARN|HOLD|FAIL>|mount_reason=<이유>|mount_cur=<현재 또는 ->|mount_want=<설정 또는 ->
CHECKSUM|nodes=N|files_ok=N|files_fail=N|mount_ok=N|mount_warn=N|mount_hold=N|mount_fail=N|ok=N|warn=N|hold=N|fail=N|default_site=N|restart_pending=<yes|no>
```

- `mount_reason`: same(같음), mismatch(다름), unmounted(미마운트), timeout(15초 안에 응답 없음), noappl(파일이나 /appl 줄 없음), badappl(읽을 수 없는 형식), error(확인 실행 실패), moved(이동한 상태), ccc(CCC 노드라 /appl 미사용), noresult(노드의 결과를 받지 못함).
- `node_site`: 노드의 auto.appl 이 같은 인프라의 다른 사이트 값일 때 그 사이트.
- 종료 코드: 체크는 FAIL 이 있으면 2(WARN·HOLD 만 있으면 0), 설정이나 옵션 오류는 1. 적용은 FAIL·NORESULT·UNREACHABLE 이 있으면 2.
- mv_appl.sh 는 `MVAPPL|...` 줄과 `RESULT|<호스트>|<OK|FAIL>|mv_appl` 을 출력하며, 실패하면 종료 코드 1입니다.

### 3.1-c 수동 입력 (`-manual-input`)

```bash
d="$(mktemp -d)"                      # 부른 쪽이 만들고 끝나면 지우는 폴더 (권한 700)
./bin/ldap-config-engine -manual-input -manual-kind full -config conf/ldap_config.conf -manual-out "$d/result"; rc=$?
# ... 결과 사용 ...
rm -rf "$d"
```

새 인프라를 `/dev/tty` 화면에서 입력합니다. 표준출력을 LOG 로 보내도 화면 내용은 남지 않습니다. `-config`, `-manual-out`, `-manual-kind` 외의 옵션은 함께 쓸 수 없습니다.

- `-manual-kind` 화면 종류 (`ldap_change.sh` 인프라 목록 뒤의 `N+1`~`N+3` 에 대응):
  - `full` (기본, `N+1` 설정 추가): 7단계 화면에서 LDAP, DNS/NTP, VIP, 사이트, 기본 사이트를 입력해 저장(`0`/`saved`)하거나 이번만 사용(`10`/`once`). 두 번째 사이트부터 `mountpoint`, `wappl_mount` 를 비우면 첫 사이트 값을 따라가고, `wappl_mount` 에 `delete` 를 입력하면 그 사이트는 `/wappl` 을 만들지 않습니다.
  - `once` (`N+2` 일회성 적용): 4단계 화면에서 LDAP(`uri1~3`, `binddn`, `bindpw`), DNS/NTP(등록된 인프라의 DNS/NTP 힌트 표시), `appl` 하나(`storage`, `mountpoint`, `wappl_mount`)만 입력받아 저장하지 않고 이번만 사용(`10`/`once`)합니다. 모든 대상 노드에 같은 URI 순서(`NONE` 제외)와 같은 `appl` 을 적용합니다.
  - `ccc` (`N+3` CCC 설정 추가): CCC 전용 인프라(`kind = ccc`, `binddn` 에 `{N}` 필수·`bindpw` 에 `{N}` 선택, 사이트 칸 없음, 비어 있는 공통 URI 순서만 입력)를 설정 파일에 저장(`0`/`saved`)합니다.
- URI 입력칸에는 빈칸 안내(`uri1`=MR, `uri2`=DSR, `uri3`=HPC·없으면 비움)를 보여 주며, NTP 칸을 모두 비우면 DNS 값을 그대로 씁니다.

| 종료 코드 | `status=` | 뜻 |
|---|---|---|
| 0 | `saved` | 저장함 (`full`, `ccc`). `config=` 은 `-config` 로 준 설정(절대경로) |
| 10 | `once` | 이번만 사용 (`full`, `once`). `config=` 은 결과 파일과 같은 폴더의 `ldap_config.once.conf`(권한 600, 설정 전체). 폴더를 지우면 함께 지워짐 |
| 11 | `cancelled` | 취소. SIGTERM, SIGHUP, SIGQUIT 를 받았거나 터미널이 끊긴 경우도 같음 |
| 1 | `error` 또는 결과 파일 없음 | 터미널·`-manual-out`·옵션·설정 파일 오류(이유는 표준오류). 옵션 이름이 틀리면 2 |

- 결과 파일은 항상 `status=`, `infra=`, `config=`, `kind=` 네 줄이며 비밀번호는 없습니다. 저장과 이번만 사용이 아니면 `infra`, `config` 는 비어 있습니다. **종료 코드가 0 이나 10 이고 `status`·`kind` 도 맞을 때만** 이어서 진행하십시오. SIGKILL 로 끝나면 파일이 비어 있을 수 있습니다. 저장하는 중에 받은 신호는 저장이 끝난 뒤의 결과(`saved`)로 알립니다.
- 결과 파일의 폴더는 실행한 사용자 소유이고 권한이 700 이어야 하며, 링크는 안 됩니다. 결과 파일이나 `ldap_config.once.conf` 가 이미 있으면(링크 포함) 시작하지 않습니다.
- 확인 순서: 터미널 → `-manual-out` → 지금 설정(오류이거나, 같은 공통 순서 키가 다른 값으로 중복되면 줄 번호를 알리고 중단) → 쓰기 확인. 쓸 수 없으면 입력하기 전에 이유를 보여주며, 그래도 계속해 이번만 사용할 수 있습니다.
- 양식에 맞지 않는 기준값(`ldaps://` 주소, `uid=<계정>,<binddn_suffix>` 가 아닌 binddn 등)은 바꾸거나 가져오지 않습니다. 원래 값을 화면에 보여주고 새로 입력받으며, uri3 을 비워 두려면 한 번 더 확인합니다.
- **저장**: 설정 파일 옆의 `.<이름>.lock` 을 잠그고(링크로 열어도 실제 파일 기준) 최신 설정을 다시 읽습니다. 빈 공통 순서는 그 줄에 채우고(빈 줄이 여러 개면 모두) 새 인프라와 전용 양식 사본을 파일 끝에 붙입니다. 같은 폴더의 임시 파일을 엔진으로 다시 읽어 모든 값, 나머지 설정, `ldap_check.sh` 가 읽는 첫 번째 값을 비교한 뒤에만 원본을 `<이름>.bak.<시각>` 으로 백업하고 교체합니다. 소유자, 링크, 줄바꿈 방식은 유지하고 파일과 백업의 권한은 600 이 됩니다. 강제로 종료돼 남은 임시 파일은 다음 실행이 지웁니다.
- 입력하는 동안 다른 사람이 공통 순서나 양식을 바꿨으면 저장하지 않고 다시 확인하게 합니다. 새 공통 순서와 다르게 입력한 순서는 이 인프라의 전용 순서가 됩니다.
- URI 집합, binddn, bindpw 가 모두 같은 인프라가 있으면 저장하지 않습니다. 저장하면 단독으로 실행한 `ldap_check.sh` 가 두 인프라를 구분할 수 없기 때문입니다. **이번만 사용은 할 수 있습니다.** 원래 설정을 바꾸지 않고, 엔진의 체크는 고른 인프라의 값만 비교하므로 헷갈리지 않습니다.
- 화면은 80x24 이상이어야 합니다. `NO_COLOR` 를 지정하면 색을 쓰지 않습니다(현재 칸은 `>`, 오류는 `[오류]`). 값에 줄바꿈, 제어문자, 보이지 않는 글자가 있으면 이유를 알리고 넣지 않습니다.
- SIGKILL 로 끝나면 터미널을 되돌릴 수 없습니다. `reset` 을 실행하십시오.

### 3.1-d 설정 파일 미리보기와 표준본 (`-preview-infra`, `-import-base`, `-mask-secret`)

수동 입력의 최종 확인 화면 아래와 저장된 인프라의 독립 화면(`-preview-infra <이름>`)에서, 노드에 써질 설정 파일을 OS 묶음별로 봅니다.

| 묶음 | 파일 |
|---|---|
| 공통 | `/etc/openldap/ldap.conf`, `/etc/autofs.conf`, `/etc/autofs_ldap_auth.conf`, `/etc/resolv.conf`, `/etc/auto.appl` |
| RHEL 8·9 | `/etc/sssd/sssd.conf`, `/etc/chrony.conf` |
| RHEL 6·7 | `/etc/nslcd.conf`, `/etc/ntp.conf` |

- 파일마다 내용의 출처를 표시합니다. 순서는 인프라 전용 양식 → 공통 양식 → 표준본(참고용, 실제 적용은 도구가 맡은 줄만 바뀜) → 표준본 없음(도구가 바꾸는 줄만 표시). CCC 인프라는 `{N}` 을 그대로 보이고 `auto.appl` 은 "적용 안 함"입니다.
- 키: ↓/↑(위/아래) 또는 Tab/Shift+Tab 파일 고르기, Enter 펼침·접기, PgUp/PgDn·Home/End 펼친 내용 보기, 좌/우 사이트 바꾸기, `e` 공통 양식 편집, `i` 이 파일 불러오기, `I` 모두 불러오기. 독립 화면은 Esc/q 로 나갑니다.
  - 한 번에 한 파일만 펼칩니다. 펼친 채로 ↓/↑ 로 옮기면 옮겨 간 파일이 펼쳐지고 이전 파일은 접힙니다. Enter 로 접으면 접힌 채로 옮깁니다. Tab/Shift+Tab 은 예전처럼 커서만 옮깁니다(펼친 파일은 그대로).
  - 수동 입력 최종 확인에서 ↓/↑ 는 예전에는 한 줄 스크롤이었으나 이제 파일 이동입니다. 미리보기 위의 입력한 값은 PgUp/Home 으로 보고, 첫 파일에서 ↑·마지막 파일에서 ↓ 는 예전처럼 한 줄 스크롤합니다. y/n/Esc 등 다른 키와 겹치지 않습니다.
- `e`: `$EDITOR`(없으면 vim, vi)로 그 파일의 **공통 양식**(`@template <경로>`, infra 없음)을 고칩니다. 공통 양식이 없으면 표준본, 그것도 없으면 바뀌는 줄을 변수로 바꾼 내용으로 시작합니다. 닫으면 바뀐 줄과 "인프라 N개에 적용" 경고를 보이고 `y` 저장(설정 파일을 `.bak.<시각>` 으로 백업 후 교체) / `e` 다시 편집 / `r` 원래대로 / Esc 나중에. 편집본은 `<설정 폴더>/work/template_edit/*.edit`(0600)에 남아 다음에 이어서 편집할 수 있습니다. 변수 오류는 줄 번호를 보여 주고 저장하지 않습니다. 인프라 전용 양식이 있는 파일은 편집 전에 경고합니다.
- `i`/`I`(표준본 불러오기): `i` 는 커서 파일 하나, `I` 는 9개 모두를 화면 안에서 노드 이름을 물어 불러옵니다. RHEL 8·9 파일은 RHEL 8·9 노드, RHEL 6·7 파일은 RHEL 6·7 노드만 묻고, 공통 파일 하나는 어느 쪽 노드에서 읽을지 먼저 고릅니다. `I` 는 두 노드를 묻고 한쪽은 비워 건너뛸 수 있습니다(둘 다 비우면 취소, 공통 파일은 `-import-base` 처럼 el8 노드 없으면 el7 노드). 읽기는 화면과 따로 돌고 "불러오는 중 (노드)... N초" 를 보입니다(Esc 로 그만둠). 읽기·변환·저장은 `-import-base` 의 함수(노드 OS 확인, 변수로 바꾸기, 옛 bindpw 남으면 저장 거부, 묶음 `.bak.<시각>` 보관, 임시 파일 뒤 rename)를 그대로 쓰고, 같은 묶음에서 불러오지 않은 파일의 표준본은 유지합니다. 기존 표준본과 다르면 저장 전에 "바뀐 줄  예전: … → 새: …", "새로 생긴 줄: …", "없어진 줄: …" 을 색으로 보여 주고 y/n 으로 묻습니다(바뀐 것이 없으면 저장 안 함, 표준본이 없던 파일은 묻지 않고 저장). 저장하면 미리보기를 새 표준본으로 다시 만듭니다. `-mask-secret` 화면에는 `i`/`I` 와 안내가 없습니다.
- `-mask-secret`: `-manual-input`, `-preview-infra` 에서만 쓸 수 있고, 입력 칸·최종 확인·미리보기·diff 의 bindpw 를 `********` 로 가립니다(auto_setup 용). `ldap_change.sh` 는 넘기지 않습니다.
- `-preview-infra` 는 `-config`, `-mask-secret`, `-root` 와 접속 옵션(`-gossh -u -p -i -P -c -t`, 화면의 `i`/`I` 가 씀)만 함께 쓸 수 있습니다. `-manual-input` 도 같은 접속 옵션을 받습니다. `ldap_change.sh` 는 두 화면에 `-gossh "$GOSSH"`(그리고 `-p` 로 받은 비밀번호)를 넘깁니다. 없는 인프라는 종료 2, 설정 파일 오류·터미널 없음은 1.

표준본은 운영 노드의 실제 파일입니다. `-import-base` 로 한 번 불러옵니다.

```bash
./bin/ldap-config-engine -import-base -config conf/ldap_config.conf -base-el8 <RHEL8·9 노드> -base-el7 <RHEL6·7 노드>
```

- 둘 중 하나만 줘도 됩니다. 공통 파일은 el8 노드(없으면 el7 노드)에서 읽습니다. 노드의 OS 가 묶음과 다르거나 응답이 없으면 아무것도 쓰지 않습니다.
- 도구가 맡은 값(URI, binddn, bindpw, nameserver, server/pool, autofs_ldap_auth.conf 의 user·secret, auto.appl 의 위치)은 `{uri1}`, `{bindpw}` 같은 변수로 바꿔 `conf/base/{common,el8,el7}/<논리경로>` 에 저장합니다(폴더 700, 파일 600). 원래 bindpw 가 남으면 그 파일은 저장하지 않습니다. 이전 묶음은 `base/<묶음>.bak.<시각>` 으로 옮깁니다.
- 출력: `BASENODE|`, `BASE|<묶음>|<경로>|SAVED/MISSING/FAIL|..`, `BASEGROUP|` 줄과 `결과: 완료`. 종료 0(성공), 1(일부 실패·노드 확인 실패), 2(옵션 오류). 원래 값은 출력하지 않습니다.
- `ldap_change.sh` 에서는 인프라 목록 뒤 `N+4`(설정 파일 미리보기), `N+5`(표준본 불러오기) 또는 `--preview <인프라>`, `--import-base <RHEL8·9 노드|-> <RHEL6·7 노드|->` 로 씁니다.

### 3.2 `scripts/deploy_ldap.sh`

> **한계**: 새 설정 파일 양식(`@template`), VIP 대역, CCC 인프라(`kind = ccc`), 사이트별 공통 URI 순서, auto.appl 이동 방식, `/appl` 마운트 체크, 인프라를 지정한 체크를 지원하지 않습니다.
> 적용과 체크에는 `ldap_change.sh`(2.1-a)를 쓰십시오. 이 스크립트는 예전 방식으로 쓰던 곳을 위해 남겨 둔 것입니다.

| 옵션 | 설명 |
|---|---|
| `-infra <이름>` | 대상 인프라. 적용·검증에는 필수, 되돌리기에는 선택 |
| `-dry-run` | 적용·되돌리기 없이 확인만 |
| `-config <경로>` | 설정 파일 (환경변수 `CONFIG` 로도 지정) |
| `-assets <경로>` | 자산현황 파일 (환경변수 `ASSETS`) |
| `-check-only` | 설정 적용을 건너뛰고 검증만 |
| `-list-backups` | 각 노드의 백업 시점 목록을 조회하고 종료 |
| `-rollback` | 가장 최근 시점으로 되돌리기. `-infra` 를 함께 주면 검증까지 수행 |
| `-rollback-to <시점>` | 지정한 시점으로 되돌리기 |
| `-h` | 도움말 |

| 환경변수 | 기본값 | 설명 |
|---|---|---|
| `SHARED_CHECK` | `/user/asdf/ldap_check.sh` | 공유 경로의 검사 스크립트 위치 |
| `CHECK_LOCAL` | `../../ldap_check/ldap_check.sh` | 공유 경로가 없는 노드에 밀어 넣을 원본 |

### 3.3 `ldap_config.conf` 키

| 키 | 설명 |
|---|---|
| `binddn_suffix` | 수동 입력에서 `uid=<계정>,` 뒤에 붙일 기본 접미사 |
| `site.<사이트>.uri_order` | 사이트별 공통 URI 순서 (`uri1,uri2,uri3`). 인프라 전용 순서가 없는 일반 인프라와 CCC 인프라가 사용 |
| `default_site` / `infra.<이름>.default_site` | 자산현황에서 못 찾은 호스트에 쓸 기본 사이트 (인프라별 값이 공통값보다 우선) |
| `s4.enabled` | `true` 면 hostname 접두사 예외 규칙을 켭니다 |
| `s4.prefix` | 예외를 적용할 hostname 접두사 (예: `s4`) |
| `s4.services` | `nslcd` = sssd 대신 nslcd 설정, `ntp` = chrony 대신 ntp 설정 |
| `infra.<이름>.kind` | 생략하면 일반 인프라, `ccc` 면 CCC 전용 인프라 (다른 값은 오류). CCC 인프라는 사이트별 키(`infra.<이름>.site.*`)를 쓸 수 없음 |
| `infra.<이름>.dns` | 이 인프라의 DNS. 쉼표 구분 |
| `infra.<이름>.ntp` | 이 인프라의 NTP. 쉼표 구분 |
| `infra.<이름>.uri1~3` | LDAP 서버. `NONE` 이면 설정에서 완전히 제외 |
| `infra.<이름>.binddn` / `bindpw` | 바인드 자격증명. CCC 인프라는 `binddn` 에 `{N}` 필수(`bindpw` 는 선택)이며 실행 시 `-ccc-num` 의 1~3자리 숫자를 그대로 넣음 |
| `infra.<이름>.site.<사이트>.uri_order` | 그 사이트의 인프라 전용 URI 순서. 생략하면 공통 `site.<사이트>.uri_order` 사용 |
| `infra.<이름>.site.<사이트>.storage` | `auto.appl` 의 storage 이름 (사이트 판별 키) |
| `infra.<이름>.site.<사이트>.mountpoint` | `auto.appl` 의 `/appl` 원격 경로 |
| `infra.<이름>.site.<사이트>.wappl_mount` | `auto.appl` 의 `/wappl` 원격 경로 (비우거나 생략하면 `/wappl` 줄을 만들지 않음) |

시작 시 설정 파일을 검증합니다. `uri_order` 가 없는 URI 를 가리키는 경우,
필수 키 누락은 **한 대도 건드리기 전에** 오류로 멈춥니다. 사이트끼리 storage 가 같아도 오류가 아닙니다(체크는 mountpoint 와 URI 순서로 사이트를 구분).

---

## 4. 문서별 설명

| 파일 | 내용 |
|---|---|
| `README.md` | 이 문서 |
| `ARCHITECTURE.md` | 폴더/파일별 역할. 어디를 고쳐야 하는지 찾을 때 |
| `CHANGELOG.md` | 날짜순 변경 이력 |
| `PR_CHECKLIST.md` | 배포·수정 전 확인 목록 |
| `교육자료.html` | 이 도구를 어떤 지시와 명령으로 만들었는지 정리한 교육자료. 브라우저로 열어 보십시오 |
| `setup.sh` | 폐쇄망 오프라인 빌드 |
| `update.sh` | 실 서버에 배포된 코드만 새 버전으로 갱신. `conf/ldap_config.conf`·`conf/assets.txt` 는 보존 |
| `ldap_change.sh` | 대화형 실행 스크립트. 적용, 체크, 되돌리기, 도움말(`-h`). `scripts/run.sh` 를 대체 (2.1-a) |
| `test_all.sh` | 장비 없이 돌리는 왕복 회귀 테스트 |
| `test_change.sh` | `ldap_change.sh`, `ip_change.sh` 를 실제 터미널(PTY)에서 돌려 보는 시험. 진짜 엔진 + 가짜 gossh/IP 엔진. `bash test_change.sh [시험 이름...]` |
| `test_link_ssh.sh` | IP 연계 -> LDAP 적용(이동) -> 안내된 gossh/-check 명령 실행을 실제 gossh/SSH 와 컨테이너 노드로 시험. podman 필요 |
| `test_tui.sh` | 수동 입력 화면 시험. 실제 터미널(PTY), strace, 컨테이너 사용 |
| `conf/*.sample` | 설정·자산 예시 |

### 동작 원리

**사이트별로 스크립트 하나.** 노드마다 다른 스크립트를 만들지 않습니다.
RHEL 버전과 hostname(s4) 판정은 노드 현장에서 이뤄지므로, 같은 사이트의 노드는
모두 같은 스크립트를 받습니다. gossh 호출이 노드 수가 아니라 **사이트 수(보통 4회)** 로 끝납니다.

**전송은 base64 파이프.** `gossh` 에 파일 전송 기능이 없기도 하고, base64 는
`[A-Za-z0-9+/=]` 만 쓰므로 따옴표·개행·특수문자로 명령이 깨질 일이 없습니다. `scp` 를 쓰지 않습니다.

**키 단위 수술적 갱신.** `autofs.conf` 나 `sssd.conf` 에는 우리가 건드리지 않는 운영 설정이
함께 들어 있습니다. 해당 키만 바꾸고 없으면 추가하며, 변경 전 원본은
`<파일명>.bak.<타임스탬프>` 로 백업합니다. 두 번 실행하면 두 번째는 `NOCHANGE` 입니다.

**적용(apply)은 서비스를 재시작하지 않습니다.** `auto.appl` 때문에 autofs 가 행 걸릴 수 있어서,
적용은 파일만 바꾸고 데몬은 그대로 둡니다(필요하면 운영자가 직접 재시작). 또한 `auto.appl` 은
`/etc/auto.appl` 에 바로 쓰지 않고 **새 내용을 `/etc/auto.appl.bak` 에 대기**시킵니다(기존
`/etc/auto.appl` 은 `auto.appl.bak.<타임스탬프>` 로 백업 후 치움). 네트워크 설정이 모두 끝나면
노드에서 `/root/auto_appl_restore.sh` 를 실행해 `.bak` 을 `auto.appl` 로 원복하십시오(autofs
재시작은 하지 않음). 원복 전에는 `ldap_check` 의 auto.appl 기반 인프라 판별이 FAIL 로 나옵니다.

**롤백(rollback)은 되돌린 파일에 대응하는 서비스만 재시작합니다.**

| 되돌린 파일 | 재시작 |
|---|---|
| `ldap.conf`, `resolv.conf` | 없음 |
| `nslcd.conf` | `nslcd` |
| `sssd.conf` | `sss_cache -E` 후 `sssd` |
| `autofs.conf`, `autofs_ldap_auth.conf`, `auto.appl`, `auto.master` | `autofs` |
| `ntp.conf` | `ntpd` |
| `chrony.conf` | `chronyd` |

### 적용 대상 파일

| # | 경로 | 기록 내용 |
|---|---|---|
| 1 | `/etc/openldap/ldap.conf` | `URI`(사이트 순서), `binddn`, `bindpw` |
| 2 | `/etc/autofs_ldap_auth.conf` | `user=`, `secret=` (XML, 퍼미션 600) |
| 3 | `/etc/autofs.conf` | `ldap_uri="..."` — ldap.conf 와 동일 순서 |
| 4 | `/etc/nslcd.conf` 또는 `/etc/sssd/sssd.conf` | OS·s4 규칙에 따라 분기. 퍼미션 600 |
| 5 | `/etc/resolv.conf` | `nameserver` 줄 |
| 6 | `/etc/ntp.conf` 또는 `/etc/chrony.conf` | `server` 줄 (`pool` 줄은 제거) |
| 7 | `/etc/auto.appl` (`-appl-mode` 에 따라 `.bak` 대기 또는 `/root/auto.appl` 이동) | `/appl` 과 선택 `/wappl` 줄. CCC 인프라는 기존 파일을 `.bak.<시각>` 으로 옮김 |
| 8 | `/etc/auto.master` (파일이 있는 노드만) | 일반 인프라는 `/etc/auto.appl` 줄이 없으면 `/- /etc/auto.appl` 추가(파일이 없으면 만들지 않음). CCC 인프라는 `/etc/auto.appl` 줄 제거 |

---

## 5. 전역 명령어로 사용하기 (선택 사항)

```bash
sudo ln -sf "$(pwd)/bin/ldap-config-engine" /usr/local/bin/ldap-config-engine
sudo mkdir -p /etc/ldap-automation
sudo cp conf/ldap_config.conf conf/assets.txt /etc/ldap-automation/
sudo chmod 600 /etc/ldap-automation/ldap_config.conf
```

이후 어느 경로에서나:

```bash
ldap-config-engine -config /etc/ldap-automation/ldap_config.conf \
                   -assets /etc/ldap-automation/assets.txt \
                   -infra zxcv -dry-run
```

> `deploy_ldap.sh` 는 자기 위치를 기준으로 `../bin`, `../conf`, `../../ldap_check` 를 찾습니다.
> 전역으로 쓰려면 링크 대신 저장소 경로에서 실행하거나, `-config` / `-assets` / `CHECK_LOCAL` 을
> 절대 경로로 지정하십시오.

해제:

```bash
sudo rm -f /usr/local/bin/ldap-config-engine
```

---

## 6. 주의사항 (Disclaimer)

본 도구의 점검·분석 결과는 100% 신뢰하기보다 **참고용(보조 도구)** 으로 사용하는 것을 권장합니다.

**설정 변경을 적용한 뒤에는 반드시 대상 서버 중 무작위로 몇 대를 직접 접속하여, 설정이
실제로 변경되었는지 눈으로 확인하십시오.** 본 도구는 `/etc/openldap/ldap.conf`,
`/etc/sssd/sssd.conf`, `/etc/nslcd.conf`, `/etc/resolv.conf` 등 **인증과 이름해석에 직결되는
파일**을 수정하고 관련 서비스를 재시작합니다. 잘못 적용될 경우 해당 노드에 로그인이
불가능해질 수 있습니다.

권장 절차:

1. `-dry-run` 으로 바뀔 내용을 먼저 확인합니다.
2. `-host` 로 **소수 노드에 먼저 적용**하고 `id <계정>`, `ls /appl`, `systemctl status sssd` 를 확인합니다.
3. 문제가 없으면 전체에 적용합니다.
4. 적용 후 **무작위 표본을 직접 접속해 확인**합니다.

**되돌리기가 잘못됐을 때:** 도구에 내장된 롤백을 쓰십시오(2.4 참고). 손으로 파일을
복사하지 마십시오 — 서비스 재시작을 빠뜨리기 쉽습니다.

```bash
./scripts/deploy_ldap.sh -list-backups            # 어느 시점으로 갈 수 있는지
./scripts/deploy_ldap.sh -rollback -dry-run       # 무엇이 복원될지
./scripts/deploy_ldap.sh -rollback -infra zxcv    # 되돌리고 검증
```

롤백도 되돌린 파일에 대응하는 서비스만 재시작합니다. 다만 **롤백 역시 인증 설정을 바꾸는
작업**이므로, 끝난 뒤 무작위 표본을 직접 확인해야 하는 것은 적용과 같습니다.

백업 파일(`<파일명>.bak.<시점>`)은 자동으로 지워지지 않고 계속 쌓입니다. 오래된 것은
운영 정책에 맞춰 주기적으로 정리하십시오.

기타:

- `ldap_config.conf` 에는 **bindpw 가 평문으로 들어갑니다.** 퍼미션 600 을 유지하고 커밋하지 마십시오.
- 원격 실행 시 적용 스크립트에 bindpw 가 담겨 `/root/ldap_apply.sh` 로 잠시 내려갑니다.
  퍼미션 600 으로 만들고 실행 직후 삭제하지만, 관리 노드의 `ps` 에는 base64 문자열이 잠깐 보입니다.
- `/etc/resolv.conf` 는 NetworkManager 가 재기동 시 덮어쓸 수 있습니다.
  NM 관리 제외 처리는 이 도구의 범위 밖입니다.
- `sssd.conf` 에 `[domain/...]` 섹션이 없으면 그 노드는 sssd 미구성으로 보고 FAIL 처리합니다.
  파일을 새로 만들어내지 않습니다.
