# gosh — csh/tcsh 를 무수정으로 감싸는 Go PTY 래퍼 셸

RHEL 8.10 GNOME Terminal 에서 기존 `csh/tcsh` 와 시스템 설정을 **전혀 수정하지 않고**,
`bash` 치듯 `gosh` 를 입력해 들어가 쓰는 단일 정적 Go 바이너리입니다. `exit` 하면 원래 csh 로 바로 돌아갑니다.

- 입력 줄은 gosh 라인 에디터가 맡습니다: 회색 고스트 제안(→ 로만 넣음), Ctrl+R 퍼지 기록 검색, Tab 완성, 명령 색 표시
- 하단 1줄 상태바: `[EN|KR|IME:SYS]` · 단축키 안내 · 사용자@호스트 시각
- 한영 전환(Ctrl+Space / F9, 자체 두벌식), 시스템 입력기 한글이 들어오면 자동 `IME:SYS`
- root 위험 명령(rm -rf /, dd of=/dev/sd*, mkfs …)은 프롬프트에서 직접 입력했을 때만 `yes 명령` 을 그대로 입력해야 실행
- bash 습관 브리지: `export K=V` → `setenv`, `$(..)`·`2>&1`·`for` 등은 자동으로 bash 실행
- 내장 도구: `ipinfo`(DNS/DHCP MAC 조회), `unzi`(압축 자동 해제), `hl`(경로 기준 강조) + `kspart`(PXE 파티션 변경) + 번들 `gossh`·`goscp`·`mn`·`mnc`·`cmdpick`·`srv_handover`
- F2 "도구 도움말": 도구 설명(`etc/help.txt` 의 `== 도구`, 고쳐 쓸 수 있음)과 안내만. 전체 설명은 `gosh -h`, 경로 목록은 `mn`·`mnc`
- 격리 Vim 설정(VIMINIT): F3 표 정렬 · F4 펴기/합치기(선택 없이 바로), F7 빈 줄 삭제, F6(F1) 치트시트, F2 도구 도움말, vimdiff 보호

작업 흐름은 [WORKFLOW.md](WORKFLOW.md), 폴더별 역할은 [ARCHITECTURE.md](ARCHITECTURE.md), 원래 설계는 [PLAN.md](PLAN.md) 를 참고하세요.

> ⚠️ **주의사항 (Disclaimer)**
> 본 로그 분석 관련 스크립트 및 툴은 100% 신뢰하기보다는 참고용(보조 도구)으로 사용하는 것을 권장합니다.
> gosh 는 시스템 설정을 바꾸지 않지만, gosh 안에서 설정 변경 스크립트를 실행했다면 변경 후 랜덤한 서버 몇 대를 골라
> 실제로 변경되었는지 직접 확인하십시오. 위험 명령 확인(가드)은 실수 방지용 보조 장치이며 모든 위험 명령을 막지는 않습니다.

---

## 실제 사용 화면

실제 터미널(xfce4-terminal, GNOME Terminal 과 같은 VTE 엔진)에서 gosh 를 띄워 찍은 화면입니다. 전체 26장과 설명은 [docs/showcase/index.html](docs/showcase/index.html) (브라우저로 열기).

| 여러 줄 붙여넣기 확인 (v1.3) | Tab 은 csh 처럼 파일 완성 |
|---|---|
| ![paste](docs/showcase/img/p1_paste_excel.png) | ![tab](docs/showcase/img/t1_tab_list.png) |
| **hl 경로 기준 강조** | **위험 명령 `yes <명령>` 확인** |
| ![hl](docs/showcase/img/c03_hl.png) | ![guard](docs/showcase/img/c05_guard.png) |

| **Vim F5 명령 찾기** |
|---|
| ![F5](docs/showcase/img/e1_find.png) |

---

> Confluence 에 올릴 사용 안내(저장 형식 XHTML, 그림 37장, 한 파일 HTML 안내)는 [docs/confluence](docs/confluence/README.md) 에 있습니다.

## 1. 빌드 및 설치 방법

이 폴더(브랜치)를 통째로 내려받으면 **인터넷 없이(폐쇄망)** 빌드·설치할 수 있습니다.
의존성은 모두 `vendor/` 에 들어 있고, 바로 쓸 수 있도록 빌드된 묶음이 `dist/gosh/` 에 있습니다.

### 1-1. 내려받기

```bash
# 인터넷이 되는 PC 에서 (Windows 도 됨)
git clone -b gosh https://github.com/qazx2675/myrepo.git gosh
# 또는 GitHub 웹에서 gosh 브랜치 → Code → Download ZIP
```

서버가 GitHub 에 접속하지 못하면 둘 중 하나를 서버로 옮깁니다.

- **한 파일 설치본 (권장)**: `dist/gosh-linux-amd64.tar.gz` 하나만 옮기면 됩니다. 실행 권한·링크·줄바꿈이 그대로 들어 있어 Windows 를 거쳐도 망가지지 않습니다.
- **폴더째**: Windows 에서 받은 폴더를 그대로 옮겨도 됩니다. 링크가 글자 파일로 바뀌거나 실행 권한·줄바꿈(CRLF)이 바뀌어 있어도 `install.sh` 가 설치하면서 바로잡습니다.

### 1-2. 빌드 (선택 — 미리 빌드된 dist/gosh 를 그대로 써도 됨)

`dist/gosh/` 와 `dist/gosh-linux-amd64.tar.gz` 에는 gosh 와 번들 도구(gossh·goscp·toolhub·cmdpick·srv_handover·rgrep)가 모두 빌드되어 들어 있습니다.
gosh 를 직접 다시 빌드하려면 Go 1.20 이상이 필요합니다 (`vendor/` 만 쓰고 인터넷 접속을 시도하지 않음).

```bash
cd gosh
bash setup.sh         # → dist/gosh/bin/gosh, bin/kspart, dist/gosh/SHA256SUMS, dist/gosh-linux-amd64.tar.gz
```

### 실행 중 파일 (v1.25.0)

| 항목 | 내용 |
|---|---|
| 자리 | `<설치 경로>/run/<서버이름>/` (1777: 누구나 만들고, 남의 파일은 못 지움) |
| 파일 | `gosh_ver_`·`gosh_cd_`·`gosh_pick_`·`gosh_hl_`·`gosh_hlstate_`·`gosh_paste_`·`gosh-init-` (이름에 계정 번호와 gosh PID) |
| 지우는 때 | 세션이 끝날 때. 강제 종료로 남은 것은 다음에 gosh 를 시작할 때 내 계정 것만 지움 (`/tmp` 포함) |
| `/tmp` 를 쓰는 경우 | `run/<서버이름>` 이 없고 만들 수 없을 때(root 와 설치 폴더 주인만 만듦), 쓸 수 없을 때, 1.24.0 이하에서 시작한 세션 |

설치 폴더가 NFS 면 이 파일도 NFS 에 생깁니다. **서버 이름이 같은 장비 두 대가 설치 폴더를 공유하면** 한쪽이 다른 쪽의 살아 있는 세션 파일을 지울 수 있습니다.

### 1-3. 설치

```bash
# 한 파일 설치본을 옮긴 경우
tar xzf gosh-linux-amd64.tar.gz
bash gosh/install.sh          # 설치할 경로를 물어봄 → NFS 공유 경로를 입력

# 저장소 폴더를 옮긴 경우 (폴더 최상위에서)
bash install.sh               # 설치할 경로를 물어봄
bash install.sh /NFS/경로/gosh   # 경로를 바로 적어도 됨 (-y 를 붙이면 확인도 묻지 않음)
```

- 설치 경로를 물어보고, 설치 원본·경로·파일시스템 종류를 보여 준 뒤 확인을 받고 설치합니다. 없는 폴더는 새로 만듭니다.
- 설치 전에 바이너리가 전송 중 바뀌지 않았는지 `SHA256SUMS` 로 확인합니다. 다르면 설치하지 않습니다.
- **경유 서버 한 줄 (v1.12.0, v1.13.0 부터 기본값 없음)**: 설치 끝에 한 번 묻습니다. `경유 서버 이름 (Enter=넣지 않음):` 에 이름(예: `jumphost`)을 적으면 실행한 계정의 `~/.cshrc` 끝에 `setenv GOSH_SSH_JUMP 이름` 한 줄만 더합니다. 그냥 Enter 하면 넣지 않고 넣을 줄만 안내합니다. 기존 내용은 그대로 두고 먼저 `~/.cshrc.gosh-bak.날짜` 로 백업합니다. `~/.tcshrc` 가 있으면 tcsh 는 그것만 읽으므로 그쪽에 넣습니다.
- **PXE 서버 줄 (v1.20.0)**: 이어서 `PXE 서버 이름 (Enter=넣지 않음):` 을 묻습니다. `pxe01,pxe02` 처럼 적으면 `setenv GOSH_PXE_SERVERS pxe01,pxe02` 를 더합니다. `-y`·터미널 없음·이미 있는 줄은 묻지 않습니다. 두 줄을 더해도 백업(`.gosh-bak.*`)은 하나이며, 되돌리려면 `cp -p 백업 ~/.cshrc` 입니다.
  - 묻지 않는 경우: 두 파일 중 하나에 이미 `GOSH_SSH_JUMP` 줄이 있을 때(주석으로 꺼 둔 줄 포함, 다시 설치·업그레이드해도 줄은 하나), `-y` 나 터미널 없이 실행할 때(넣을 줄만 안내).
  - 고치지 않는 경우: 그냥 Enter 나 `n` 일 때, `~/.cshrc` 가 링크이거나 쓸 수 없을 때, 이름에 쓸 수 없는 글자가 있을 때. 이때는 넣을 줄만 안내하고 설치는 계속합니다. 공용 계정이면 그냥 Enter 하십시오.
  - gosh 를 쓰지 않는 csh 에는 환경변수 하나만 생기고 다른 영향은 없습니다. 열려 있는 창에는 새 창부터 적용됩니다.
- `bash install.sh` 처럼 bash 로 실행하면 실행 권한이 빠져 있어도 됩니다. install.sh 자체가 CRLF 로 바뀌어 실행되지 않으면 `sed -i 's/\r$//' install.sh` 후 다시 실행하십시오.

**NFS 공유 경로에 설치할 때**

- **root squash**: NFS 는 보통 root 를 nobody 로 바꾸므로 `sudo` 로는 쓸 수 없는 경우가 많습니다. 그 폴더 주인 계정으로 sudo 없이 실행하십시오 (쓸 수 없으면 install.sh 가 이렇게 안내합니다).
- **여러 서버가 같은 경로를 쓸 때**: 업그레이드할 때 실행 파일을 지우지 않고 `.gosh.old.날짜` 로 옆에 옮긴 뒤 새 파일을 넣습니다. 다른 서버에서 gosh 를 쓰는 중이어도 멈추지 않고, 7일 지난 예전 파일은 다음 설치 때 지웁니다.
- **명령 기록**: 설치 폴더가 NFS 위면 서버마다 `var/history.<서버이름>` 에 따로 적습니다 (여러 서버가 한 파일에 동시에 쓰면 줄이 섞일 수 있음). 다른 계정은 설치 폴더에 쓸 수 없으므로 자기 `~/.gosh/history` 를 씁니다.
- **잠금**: gosh 는 파일 잠금(flock)을 쓰지 않습니다. 세션마다 쓰는 파일은 `<설치 경로>/run/<서버이름>/` 에 둡니다(아래 "실행 중 파일").
- 다른 계정도 쓸 수 있도록 bin·etc 는 읽기·실행 권한(755/644), 기록 폴더 var 는 주인만(700) 으로 맞춥니다.
- 이미 설치된 경로에 다시 실행하면 **바뀐 파일만** 바꾸는 업그레이드입니다.
- **서버에 따로 설치된 gossh·goscp (v1.14.2)**: `/usr/local/bin` 이 PATH 에서 gosh 번들보다 앞이라, 그곳에 gossh·goscp 가 있으면 그쪽이 실행됩니다. 설치 끝에 그 파일이 번들과 내용이 다르면 두 파일의 날짜·크기를 보여 주고 `/usr/local/bin/gossh 를 번들 판으로 바꿀까요? (예전 파일은 백업) [y/N]` 을 한 번 묻습니다. `y` 일 때만 예전 파일을 `/usr/local/bin/.gossh.gosh-bak.날짜`(실행 권한 뺌)로 백업하고, 권한·소유자를 그대로 둔 채 바꿉니다(실행 중이어도 됨). 그냥 Enter 하면 바꾸지 않고, 같은 두 파일로는 다음 설치에서 다시 묻지 않습니다. 없는 파일은 만들지 않고 링크는 고치지 않으며, `-y`·터미널 없이 실행하거나 쓸 권한이 없으면 root 로 칠 명령만 보여 줍니다.
  - 먼저 `gosh 1.4.2 → 1.4.3 에서 바뀌는 파일:` 처럼 바뀌는 파일 목록을 보여 주고, `이대로 적용할까요? [Y/n]` 에 답하면 적용합니다 (`-y` 면 묻지 않음). 바뀐 게 없으면 아무것도 하지 않고 끝냅니다.
  - 내용이 같은 파일은 건드리지 않습니다 (Windows 경유 줄바꿈 차이도 같은 것으로 봄). 바로가기 링크·`.cshrc`·`VERSION` 도 바뀐 경우에만 다시 씁니다.
  - 명령 기록과 lk 목록(`var/`)은 그대로입니다.
  - 고쳐 쓴 `etc/help.txt`·`etc/dir.conf`·`etc/vimrc` 는 그대로 두고 새 기본본을 `.new` 로 옆에 둡니다. 고친 적 없는 예전 기본본이면 새 기본본으로 바꿉니다.

### 1-4. 점검

```bash
<설치경로>/bin/gosh -doctor      # 세션·자원·설치 점검 대시보드 (여러 서버는 gossh 로 gosh -doctor -line)
bash test/resource_check.sh <설치경로>/bin/gosh   # PLAN.md 5장 리소스 기준 점검 (선택)
```

---

**실행 중인 옛 세션 바꾸기 (v1.20.0)** — `gosh -doctor` 화면에서

| 키 | 하는 일 |
|---|---|
| U | 새 버전으로 교체. 접속·하위 셸·실행 중인 작업은 그대로. `[y/N]` 에서 y. 프롬프트가 비어 있을 때 바뀌고, 명령 실행 중(vim 등)이면 끝날 때까지 기다림 |
| F | 교체할 수 없는 옛 세션(1.19.0 이하) 강제 종료. 접속이 끊기고 저장 안 한 편집 내용이 사라짐. `종료` 라고 입력(영문 자판이면 `whdfy`)해야 실행. 지금 이 세션은 맨 마지막에 끝냄 |

- 같은 설치 경로의 세션만 대상입니다. root 는 모든 사용자, 일반 사용자는 자기 세션만 됩니다.
- 새 파일(`<설치경로>/bin/gosh`)과 그 폴더의 주인이 root 나 세션 주인이 아니거나 아무나 쓸 수 있으면 바꾸지 않습니다. 바꾸지 못하면 이유를 보이고 예전 버전으로 계속합니다.
- 교체 뒤 새로 시작하는 것: 상태줄 알림, Ctrl+R 검색 캐시. 기록 파일·lk·hl 은 다시 읽습니다.
- F 뒤에도 `&` 로 돌린 작업은 남을 수 있습니다 (터미널을 닫을 때와 같음).

## 2. 사용 방법

### 2-1. 들어가기 / 나가기

```csh
# 설치 경로(예: NFS 공유 경로)의 .cshrc 를 source — 본인 터미널 세션에만 별칭 등록 (공용 ~/.cshrc 무수정)
source /NFS/경로/gosh/.cshrc
gosh

# /usr/local/bin 링크를 만든 서버라면 바로
gosh

exit                         # 원래 csh 로 복귀
```

gosh 는 실행한 csh/tcsh 를 그대로 하위 셸로 띄우므로 `~/.cshrc` 의 alias·setenv·프롬프트가 그대로 적용됩니다.

**로그인 셸이 bash 인 계정(root 등)** 이면 bash 에서 바로 실행해도 됩니다. gosh 는 하위 셸로 tcsh(없으면 csh)를 띄웁니다.

```bash
/NFS/경로/gosh/bin/gosh      # bash 에서도 그대로
exit                         # 원래 bash 로 복귀
```

### 2-1a. 다른 서버로 gosh 이어 가기 (ssh)

우리 서버에서 gosh 를 쓰다가 `ssh 공용서버` 로 들어가면, **공용 서버에는 아무 설정 없이** 그 서버에서도 같은 NFS 경로의 gosh 가 이어서 뜹니다.
`exit` 하면 접속이 끝나고 우리 서버의 gosh 로 돌아옵니다.

1. 이어 갈 호스트 지정 (NFS 공유 설치면 한 번만):
   ```csh
   cp <설치경로>/etc/autostart.conf.sample <설치경로>/etc/autostart.conf
   vi <설치경로>/etc/autostart.conf     # 예) pub*  svr*   (* ? [] 사용, 대소문자 무시)
   ```
2. 그다음 gosh 안에서 평소처럼 `ssh 호스트` (또는 `ssh 사용자@호스트`, `ssh -p 포트 호스트` 등)를 치면 됩니다. 화면에 `[gosh] 호스트 에서도 gosh 로 이어 갑니다` 가 한 줄 보입니다.

- **어떻게 하나**: gosh 가 그 줄을 `ssh -t 호스트 '…'` 로 바꿔 보냅니다. 원격에서는 로그인 셸이 그 명령을 받아, 같은 경로의 `bin/gosh` 에 5초 안에 닿으면 gosh 를, 아니면 평소 로그인 셸을 띄웁니다. 원격 gosh 의 하위 셸은 로그인 셸이라 `~/.cshrc`·`~/.login` 이 평소처럼 적용됩니다.
- **접속 하나에 gosh 하나**: 원격 gosh 는 그 접속 자체라서, `exit` 하면 접속도 함께 끝나고 아무것도 남지 않습니다. 원격 서버를 80번 오가며 시험했을 때 원격 gosh 는 접속마다 1개였다가 끊으면 0개였고, 우리 서버 gosh 의 메모리도 약 11.5MB 에서 멈췄습니다. 4단으로 이어 들어갔다 나와도 모두 정리됐습니다.
- **상태창은 하나만**: gosh 안에서 `ssh 호스트` 로 다른 서버에 넘어가 있는 동안 우리 서버 gosh 는 아래 상태창·lk 줄을 내리고 화면 전체를 넘깁니다 (v1.8.1부터 패턴이 아닌 서버도). 패턴 서버에선 원격 gosh 의 상태창 하나만 보이고, 그 밖의 서버에선 상태창 없이 평소 셸 화면이며, `exit` 로 돌아오면 우리 상태창이 다시 뜹니다. `ssh 호스트 uptime` 처럼 원격 명령만 돌리는 ssh 는 상태창을 그대로 둡니다.
- **그대로 두는 것**: `ssh 호스트 명령`(원격 명령 실행), `scp`, `ssh -T`·`-N`·`-f` 등 터미널을 쓰지 않는 ssh, 따옴표·파이프·리다이렉션이 든 줄, 패턴과 다른 호스트. IP 로 접속하면 IP 가 패턴과 맞을 때만 이어 갑니다.
- 원격 서버에서 NFS 경로가 마운트되어 있지 않거나 응답이 없으면 평소 로그인 셸이 뜹니다 (설치 경로가 원격에서도 같은 경로여야 함).
- 끄기: `setenv GOSH_SSH_AUTO off`.

**(선택) 우리 서버에 처음 로그인할 때도 바로 gosh**: 우리 소유 서버라면 그 서버의 `~/.login` 맨 끝(또는 `/etc/csh.login`)에 아래 한 줄을 넣으면, 그 서버(패턴과 맞을 때)에 대화형으로 로그인할 때도 gosh 가 뜹니다. 공용 서버에는 넣지 않아도 위 방식으로 이어집니다.
```csh
if ( { /usr/bin/timeout 5 /usr/bin/test -r <설치경로>/autostart.csh } ) source <설치경로>/autostart.csh
```
확인은 `<설치경로>/bin/gosh -autostart-check -v`. scp·명령 실행·이미 gosh 안·같은 서버에서 gosh 사용 중·`GOSH_NO_AUTO`·`~/.gosh/noauto` 면 평소 셸이고, gosh 가 뜨지 못해도 로그인은 막히지 않습니다.

시작할 때 `프롬프트를 감지하지 못해 기본(패스스루) 모드로 동작합니다` 가 나오면 `gosh -doctor` 로 확인하십시오.
- `etc/gosh.csh: 확인 (Windows 줄바꿈(CR) 포함 …)` → v1.2.1 부터 gosh 가 알아서 고쳐 쓰지만, 받은 설치 폴더에서 `bash install.sh <설치경로>` 를 다시 실행하면 파일도 고쳐집니다.
- `하위 셸: 확인 (csh/tcsh 가 없습니다)` → tcsh 를 설치하거나 `-shell /경로/tcsh` 로 지정하십시오. bash 는 하위 셸로 쓸 수 없습니다.

### 2-1b. 직접 닿지 않는 서버는 경유 서버로 (ssh -J, v1.10.0 · F3 켜기/끄기 v1.11.0)

지금 서버에서 직접 닿지 않는 대역은 경유 서버(예: jumphost)에 먼저 들어가 다시 ssh 하던 것을, gosh 가 대신 `ssh -J jumphost 대상` 으로 바꿔 줍니다.

```csh
# ~/.cshrc 끝에 한 줄 (gosh 를 쓰지 않을 때는 아무 영향 없음)
setenv GOSH_SSH_JUMP jumphost          # admin@jumphost, jumphost:2222 처럼 -J 에 쓰는 모양 그대로
```

v1.12.0 부터는 `install.sh` 가 설치 끝에 경유 서버 이름을 물어 이 줄을 대신 넣어 줍니다 (1-3 참고).

- gosh 안에서 친 `ssh 서버`, `ssh 서버 명령`, `scp … 서버:경로` 가 대상입니다. 실행 전에 ping 한 번(1초)으로 직접 닿는지 보고, 닿으면 예전 그대로, 안 닿으면 경유합니다. ssh 는 `-J 경유서버`, scp 는 옛 OpenSSH 도 아는 `-o ProxyJump=경유서버` 를 붙입니다. `~/.ssh/config` 의 별칭은 실제 HostName 으로 ping 합니다.
- 경유할 때만 두 줄이 나옵니다.
  ```
  [gosh] node7 에 직접 닿지 않아 jumphost 경유로 접속합니다. 끄기: F3
         끄면 직접 닿지 않는 서버는 예전처럼 jumphost 에 먼저 접속해야 합니다.
  ```
- 그대로 두는 것: 변수가 없을 때(지금과 완전히 같음), `gossh`·`goscp`, 이미 `-J`·`ProxyJump`·`ProxyCommand` 를 쓴 줄과 `~/.ssh/config` 에 경유가 있는 서버, 대상이 경유 서버이거나 지금 서버가 경유 서버일 때, `ssh`·`scp` 가 alias 일 때, 원격이 둘인 scp, ping 명령이 없을 때, OpenSSH 7.3 미만(그때는 한 줄 안내 뒤 직접 접속).
- 켜기/끄기: 프롬프트에서 `F3` 을 누르면 그 창만 경유를 끄고, 한 번 더 누르면 다시 켭니다. 누를 때마다 한 줄이 나오고, 치던 줄과 커서는 그대로입니다. 새 창은 켜진 상태로 시작합니다. 상태바 안내 끝에 `F3 경유 끄기`/`F3 경유 켜기` 가 보입니다.
  ```
  [gosh] ssh·scp 경유 끔 (이 창). 직접 닿지 않는 서버는 예전처럼 jumphost 에 먼저 접속해야 합니다. 켜기: F3
  [gosh] ssh·scp 경유 켬 (이 창). 직접 닿지 않는 서버는 jumphost 경유로 접속합니다. 끄기: F3
  ```
  변수가 없을 때 F3 은 `~/.cshrc` 에 넣을 줄만 알려 줍니다. vim·less·top·원격 ssh 처럼 다른 프로그램이 떠 있을 때 F3 은 그 프로그램 몫입니다(vim 의 F3 표 정렬 그대로). F3 은 하위 셸에 아무것도 보내지 않아 csh 변수·기록에 흔적이 없습니다.
- `unsetenv GOSH_SSH_JUMP` 로 꺼도 되고, 계속 끄려면 `~/.cshrc` 의 줄을 지웁니다. 세션 중 `setenv`·`unsetenv` 도 바로 반영되고, 직접 `setenv` 하면 F3 으로 꺼 둔 창도 다시 켜집니다.
- 패턴 서버(`etc/autostart.conf`)로 경유해 들어가도 그 서버에서 gosh 가 이어집니다. ping 을 막아 둔 서버는 직접 닿아도 경유합니다(경유 서버가 닿으면 접속은 됨).

### 2-1c. 멈춘 서버에 들어가기: 최소 셸과 접속 취소 (v1.18.0)

서버의 autofs·NFS 가 멈추면 ssh 로그인은 되는데 셸이 뜨지 않고 Ctrl+C 도 듣지 않습니다. 로그인 셸이 `~/.login` 이나 `~/.cshrc` 를 읽다가 응답 없는 폴더를 기다리기 때문입니다.

- **직접 들어가기**: `ssh -min 서버` (`ssh -min -p 2222 admin@서버` 처럼 다른 옵션도 같이). 로그인 설정을 거의 읽지 않는 최소 셸(`/bin/sh`)이 `[min] 서버#` 프롬프트로 뜹니다. 나가기는 `exit`.
- **자동으로 묻기**: gosh 에서 친 `ssh 서버` 가 로그인 뒤 10초 넘게 셸을 못 띄우면, 같은 서버에 확인용 접속을 한 번 해 보고(최대 8초) 묻습니다. 저절로 들어가지는 않습니다.
  ```
  [gosh] svr01: 로그인은 됐는데 셸이 10초 넘게 뜨지 않습니다
         원인: 그 서버의 로그인이 autofs 응답을 기다리며 멈춰 있음
         최소 셸(/bin/sh)로 들어갈까요? y 예 · n 계속 기다리기 · Ctrl+C 취소
  ```
  원인은 서버의 `/proc` 에서 확인될 때만 적습니다. 묻는 사이에 셸이 뜨면 물음은 저절로 지워지고 원래 접속이 이어집니다.
- **취소**: 셸이 뜨기 전에 Ctrl+C 를 누르면 이쪽 ssh 만 끊고 묻지 않고 프롬프트로 돌아옵니다. 셸이 뜬 뒤의 Ctrl+C 는 예전처럼 서버로 갑니다.
- **로그인도 안 끝날 때**: 10초 넘게 응답이 없다고 한 번 알려 주고 계속 기다립니다. Ctrl+C 로 취소합니다. 비밀번호를 묻는 중이거나 `Connection refused` 처럼 ssh 가 스스로 끝나면 아무것도 하지 않습니다.
- **켜기/끄기**: 프롬프트에서 `F4`. 이 창에서만 감지와 물음을 끄고 켭니다. 새 창은 켜진 상태입니다. 꺼도 `ssh -min` 과 Ctrl+C 취소는 됩니다. vim 의 F4(펴기/합치기)는 그대로입니다.
- **경유**: `GOSH_SSH_JUMP` 로 경유하는 접속과, gosh 가 이어서 뜬 경유 서버 안에서 친 ssh 에서도 같습니다. 이때는 안쪽 gosh 하나만 묻고, F4 도 지금 보고 있는 gosh 에 적용됩니다.
- **최소 셸 안에서**: 명령은 `/usr/sbin:/usr/bin:/sbin:/bin` 에서만 찾으므로 `uptime` 처럼 이름만 쳐도 autofs 를 건드리지 않습니다. `/usr/bin/uptime` 처럼 전체 경로도 됩니다. 멈춘 폴더로 `cd`·`ls` 하거나 `df` 를 치면 다시 멈춥니다. alias·모듈·`~/.cshrc` 설정은 없습니다.
- **안 되는 경우**: sshd 는 최소 셸도 계정의 로그인 셸(csh)을 거쳐 실행합니다. 그래서 `~/.login` 이나 `if ($?prompt)` 안에서 멈추면 들어가지지만, `/etc/csh.cshrc` 나 `~/.cshrc` 의 그 밖의 줄(예: `set path = (/nfs/bin …)`, `source /nfs/…`)에서 멈추거나 홈 폴더가 멈춘 곳에 있으면 최소 셸도 안 열립니다. 그때는 `최소 셸도 10초 넘게 열리지 않습니다` 라고 알려 줍니다.
- 이미 들어가서 쓰던 셸이 멈춘 경우는 감지하지 않습니다. Enter 를 누르고 `~.` 을 치면 ssh 가 끊깁니다.
- `ssh 서버 명령`·`scp`·`gossh`·`goscp`·`ssh -T/-N` 과 `ssh` 가 alias 인 경우는 보지 않습니다. 보는 접속도 ssh 줄과 서버 출력은 바꾸지 않습니다.

### 2-2. 입력 편집

| 키 | 동작 |
|---|---|
| → | 회색 제안 완성: 치는 동안 예전 기록에서 이어질 명령이 회색으로 보이면 → 로만 넣음 (Tab·End 로는 들어가지 않음) |
| Alt+F / Ctrl+→ | 회색 제안에서 한 단어만 넣기 |
| Tab · Esc Esc | csh 처럼 명령·파일·폴더·호스트 이름 완성 (여러 개면 공통 부분, 그다음 목록). 회색 제안이 떠 있어도 제안 대신 이름 완성. tcsh 에 `set complete=enhance`(또는 `igncase`)가 있으면 대소문자 무시 |
| Tab (명령 뒤) | 하위 명령·옵션·값 완성: `systemctl st`→`status`, `systemctl status ss`→`sshd`, `journalctl -u`·`--unit=` 뒤 유닛, `nmcli con`·`ip addr`·`dnf`·`firewall-cmd --zone=` 등. `-` 로 시작하면 옵션 (표에 없는 명령은 man 페이지에서). 명령을 실행하지 않고 유닛 폴더·man 파일만 읽음. 후보가 없으면 예전처럼 파일 이름. 표 덧붙이기: `etc/complete.conf` (예시 `complete.conf.sample`) |
| Tab (gossh·pdsh·ssh 로 보내는 명령, v1.16) | `gossh -w 호스트파일 "systemc`→`"systemctl` 처럼 큰따옴표·작은따옴표 안에서도(따옴표 없이도) 첫 단어는 명령 이름, 그 뒤는 하위 명령·옵션·서비스·경로 완성. <code>&#124;</code> `;` `&&` 뒤도 같음. 여는 따옴표는 그대로 남고, 따옴표를 깨는 글자가 든 이름은 그 앞까지만 넣음. 후보는 이 서버의 명령·파일이라 원격에만 있는 것은 나오지 않음(원격에 접속하지 않음). `gossh -w`·`-J` 뒤와 `cat "파일` 같은 다른 따옴표는 예전 그대로 |
| Tab 목록 (v1.8) | 이름 옆에 짧은 설명 (자주 쓰는 명령은 한글, 그 밖의 옵션은 man 의 첫 문장). 짧은 옵션(-a -l …)은 한 줄로 먼저, 긴 옵션은 아래. `ls -la` 처럼 붙여 쓴 짧은 옵션도 Tab 으로 확정. 줄에 이미 친 옵션은 목록에서 뺌. 설명 끄기: `etc/complete.conf` 에 `desc off` |
| Ctrl+D (줄 끝) | 완성 후보 목록만 보기 (tcsh 와 같음). 빈 줄에서는 gosh 종료 |
| Ctrl+R | 기록 검색: 예전에 친 명령을 글자 몇 개로 찾음 — 글자 순서만 맞으면 됨 (↑↓ 선택 · Enter 넣기 · ESC 취소). gosh 기록 파일 전체와 tcsh 기록(`~/.history` 또는 `$histfile`)까지 찾습니다 (`set history` 로 출력을 줄여 놓아도 상관없음) |
| ↑ / ↓ | csh 처럼 바로 앞 / 뒤 명령 (친 글자와 상관없이) |
| Alt+P / Alt+N | 지금 친 앞부분으로 시작하는 기록만 찾기 (tcsh Esc-p 와 같음) |
| Ctrl+A / Ctrl+E | 줄 처음 / 끝 |
| Ctrl+W / Ctrl+U / Ctrl+K | 단어 / 앞쪽 / 뒤쪽 지우기 (Ctrl+Y 로 다시 붙이기) |
| Alt+. | 이전 명령의 마지막 인자 넣기 |
| Ctrl+L | 화면 지우기 (입력 중인 내용 유지) |
| Ctrl+C | 입력 취소 / Ctrl+D(빈 줄) gosh 종료 |
| F2 또는 `help` | 도구 도움말 (도구 설명과 안내. 전체 설명은 `gosh -h`) |

- 첫 단어는 명령이 있으면 **초록**, 없으면 **빨강**으로 표시합니다 (PATH·alias·csh 내장 명령 기준).
- **화면 저장하고 다시 보기:** `save 이름` 을 치면 그 창의 화면이 계속 저장되고, 새 터미널에서 `gosh -r 이름`(gosh 안에서는 `resume 이름`)을 치면 지난 화면이 나온 뒤 새 프롬프트가 열립니다. 이름을 빼면 목록에서 고릅니다(`Del` 로 지우기). 되살리는 것은 화면의 글자와 색뿐이고, ssh 접속과 실행 중이던 명령은 되살리지 않습니다.
  - 이름을 붙인 창만 파일로 남습니다 (기록 파일 옆 `sessions.<uid>/`, 0700). 화면에 나온 내용이 그대로 들어가고, 같은 계정(root)을 쓰는 사람은 볼 수 있습니다.
  - 창이 갑자기 닫혀도 남습니다. 서버가 꺼지면 실행 중이던 명령의 마지막 30초쯤은 빠질 수 있습니다.
  - 서버에 다른 `save` 명령(백업 도구 등)이 있으면 그쪽이 실행됩니다. 그때는 `gosh -save 이름` 을 씁니다.
- 공백으로 시작한 명령은 기록에 남지 않습니다. `ghist [단어]` 는 지난 명령 검색 화면(Ctrl+R 과 같음)을 열고, `ghist -l [단어]` 는 목록만 출력합니다.
- **붙여넣기 안전장치:** 엑셀·메모장 등에서 여러 줄을 붙여넣으면 바로 실행하지 않고 줄 수와 처음 3줄을 보여 주며 묻습니다. `y` 차례로 실행(줄마다 브리지·위험 명령 가드 그대로) · `e` 탭·줄바꿈을 공백으로 바꿔 한 줄로 입력줄에 넣기 · `Esc`/`n`/Enter 취소(기본). 탭이 있으면 "엑셀·표에서 복사한 내용"이라고 알려 줍니다.
  - 한 줄 + 끝 줄바꿈은 줄바꿈만 떼어 입력줄에 넣고 Enter 를 기다립니다.
  - 터미널이 붙여넣기 표시를 보내지 않아도 한 번에 몰려 들어온 여러 줄은 붙여넣기로 봅니다.
  - 명령이 도는 중에 붙여넣은 여러 줄도 상태바에서 묻습니다 (`y` 보내기 · 다른 키 버리기). vim 등 전체 화면 프로그램 안에서는 그대로 들어갑니다.
  - 붙여넣은 `ssh 호스트` 뒤의 줄은 실행하지 않고 보여 줍니다. gosh 가 직접 처리하는 줄(`hl`·`ghist`·`lk` 오류 등) 뒤도 같습니다. 실행 중에 Ctrl+C 나 다른 키를 치면 남은 줄을 버립니다.
  - `if … then`·`foreach`·`while` 같은 블록이 든 내용은 `source` 한 번으로 실행합니다. 확인이 필요한 명령, 원격 명령 없는 `ssh`, `su`, `lk`·`hl`·`ghist`·`save`·`resume` 이 있으면 전체를 실행하지 않습니다.
  - ssh·gossh 로 접속한 원격 셸 안에서는 gosh 가 그쪽 프롬프트를 볼 수 없어 보호하지 못합니다.
  - 예전처럼 바로 실행하려면 gosh 를 띄우기 전에 `setenv GOSH_PASTE run`.
- 회색 제안이 거슬리면 gosh 를 띄우기 전에 `setenv GOSH_GHOST off` (마우스로 줄을 복사할 때 제안 글자가 섞이지 않음).
- 명령이 도는 동안 미리 친 글자는 프롬프트가 돌아오면 편집기로 옮겨집니다.

### 2-3. 하단 상태바

```text
[EN] │ F2 도구 · Ctrl+Space 한영     root@rhel810 22:50
```

- 터미널 높이 H 중 1..H-1 줄만 하위 셸에 주고(`TIOCSWINSZ`), 마지막 줄에 상태바를 고정합니다(DECSTBM).
- vim·top·less 같은 전체 화면 프로그램은 그대로(Raw PTY 패스스루) 동작하고, 상태바는 Vim 안내로 바뀝니다.
  끝낼 때 커서를 화면 맨 아래로 옮기는 프로그램(top 등)도 프롬프트는 상태줄 위에 그대로 나옵니다.
- 창 크기를 바꿔도 상태바와 lk 줄은 맨 아래에 한 벌만 있습니다(v1.17). 명령이 도는 중에 끌면 끄는 동안 잠시 사라졌다가 멎으면 다시 나옵니다. `clear`·Ctrl+L 뒤 스크롤백에도 남지 않습니다. 위로 스크롤해 지난 화면을 볼 때는 터미널이 화면째 올리는 것이라 상태바도 함께 올라갑니다.

### 2-4. 한영 전환

- **Ctrl+Space** 또는 **F9**: gosh 자체 두벌식 한글 입력 (프롬프트·vim 입력 모드 모두)
- **ESC**: 영문으로 복귀 (vim 에서 일반 모드로 나갈 때 자동 EN)
- 시스템 입력기(ibus/fcitx)로 완성형 한글이 들어오면 자체 오토마타를 끄고 배지만 `IME:SYS` 로 바꿉니다.
- 시스템 입력기가 Ctrl+Space 를 가져가면 F9 를 쓰십시오 (상태바 안내도 F9 로 바뀜).

### 2-5. 강조 hl

```csh
cd /root
hl auto_setup install.sh  # /root/auto_setup, /root/install.sh 를 지정
hl                        # 목록 (● 는 지금 디렉토리에서 이름으로 강조되는 것)
hl -d auto_setup          # 하나 해제
hl -c                     # 전체 해제
grep ERR app.log | hl ERR # 파이프 필터: 글자 그대로 찾음 (출력이 파일이면 색을 넣지 않음)
```

- **경로 기준**: 지정한 파일·폴더는 그 경로가 있는 디렉토리(또는 그 위 디렉토리)에 있을 때만 이름으로 강조합니다.
  `/root` 에서 `hl auto_setup` 을 지정해도 `/tmp/auto_setup`, `auto_setup_old` 는 칠하지 않습니다. 절대 경로 `/root/auto_setup` 은 어디서나 강조합니다.
  PATH 에 있는 명령 이름(예: `hl ipinfo`)은 위치와 상관없이 강조합니다.
  `ls /다른/폴더` 처럼 명령이 다른 디렉토리를 가리키면 그 출력에서는 이름 강조를 멈추고 절대 경로만 강조합니다.
- **색은 종류별로 고정**: 디렉토리 파랑 · 스크립트(.sh .py, `#!` 실행 파일) 초록 · 텍스트(.txt .log .conf …) 노랑 · 바이너리·명령 하늘색 · 그 밖의 파일 회색.
  종류는 프롬프트마다 다시 확인하므로 파일이 바뀌면 색도 따라갑니다. 아직 없는 경로도 지정할 수 있고, 생기면 강조됩니다.
- **저장**: 지정한 목록은 exit 뒤 다시 들어와도 그대로입니다. 저장 위치는 lk 와 같은 `<설치경로>/var/hl.<사용자>` (그 폴더에 못 쓰는 계정은 `~/.gosh/hl`)이고, NFS 공유 설치면 모든 서버에서 같은 목록을 씁니다. 다른 창에서 바꾼 것도 다음 프롬프트에 반영되고, 업그레이드(install.sh)는 `var/` 를 건드리지 않습니다.
- **ls 위에 한 줄**: 화면에 바로 나오는 `ls`(`ls -l`, `ls 폴더` 등 옵션 상관없이) 위에 그 폴더에서 hl 로 지정한 항목을 `★ hl: auto_setup  install.sh` 처럼 한 줄로 먼저 보여 줍니다. ls 출력 자체(순서·칸)는 바꾸지 않고, 파이프(`ls | grep`)·리다이렉션(`ls > 파일`)·여러 명령(`ls; …`)·글로브(`ls *.sh`)·여러 폴더 인자에는 붙이지 않습니다. 끄기: `setenv GOSH_HL_LS off`.
- 상태바에는 hl 목록을 표시하지 않습니다. 강조가 켜져 있으면 빈 프롬프트에 흐린 회색으로 `실제로 사용하는 툴/스크립트/호스트 텍스트는 색상으로 강조됨` 이 보이고, 입력을 시작하면 사라집니다.
- vim 등 전체 화면 프로그램 안에서는 강조를 잠시 멈춥니다. `>` 리다이렉션·`|` 파이프로 저장한 파일에는 색 코드가 들어가지 않습니다 (gosh 는 터미널 출력만 꾸밈).

### 2-6. bash 습관 브리지

| 입력 | 실제 실행 |
|---|---|
| `export K=V` | `setenv K "V"` (세션 상태 유지) |
| `export D=$(date +%F)` | ``setenv D "`date +%F`"`` |
| `unset K` | 바꾸지 않음 (csh 그대로 셸 변수만 지움). 같은 이름 환경변수가 있으면 `unsetenv` 하라고 안내 |
| `K=V` | `set K="V"` |
| `$(..)`, `2>&1`, `2>/dev/null`, `for/while/if`, `${V:-기본}`, `[[ ]]`, `VAR=x 명령` | `/bin/bash -u -c '...'` 로 위임 (설정 안 된 변수는 오류. 프롬프트에서 `set` 한 csh 변수를 읽는 줄은 실행하지 않음) |
| `:b 명령` | 무조건 bash 로 |
| `:c 명령` | 변환 없이 csh 로 |

변환되면 `[bridge] ...` 안내가 한 줄 나옵니다. bash 로 위임한 명령은 자식 프로세스라 `cd` 같은 상태는 남지 않습니다.

### 2-7. root 위험 명령 가드

root 로 프롬프트에서 **직접 입력한** 위험 명령은 실행 전에 `yes` 와 그 명령을 **그대로** 입력해야 합니다.

```text
[GUARD] 위험 명령: mkfs.xfs — 파일시스템을 새로 만들어 기존 데이터를 지웁니다
  실행하려면 그대로 입력하세요: yes mkfs.xfs /dev/sdb1
  입력 (Enter=취소): yes mkfs.xfs /dev/sdb1
```

- 공백 수·따옴표·옵션 순서·묶은 옵션(`-rf` = `-fr` = `-r -f`)·`dd` 의 `key=value` 순서가 달라도 같은 명령으로 봅니다.
  명령 이름·대상(경로·장치) 순서가 다르면 실행하지 않고 다시 입력하게 합니다. 어떤 입력에도 오류로 멈추지 않습니다.
- 한 줄에 여러 명령이 있으면 줄 전체 또는 위험한 명령 하나만 입력해도 됩니다 (`ls; rm -rf /` → `yes rm -rf /`).
- 빈 줄 Enter·`no`·ESC·Ctrl+C 는 취소. 틀리게 입력하면 이유를 보여 주고 고쳐 다시 입력할 수 있습니다.
- 대상: `rm -r(f)` + `/`·`/etc` 등 최상위 폴더·`~`, `--no-preserve-root`, `dd of=/dev/sd*|nvme*|vd*…`, `mkfs*`, `wipefs -a`,
  `fdisk/parted/sfdisk /dev/…`(목록 보기 제외), `> /dev/sdX`, `shutdown/reboot/halt/poweroff`, `init 0|6`, `systemctl reboot…`,
  `chmod/chown -R` + 최상위 폴더, `crontab -r`, `kill … -1`, 포크 폭탄
- `./deploy.sh`, `bash run.sh`, `csh job.csh` 같은 **스크립트 내부 명령은 검사하지 않습니다.**
- `sudo 위험명령` 은 일반 사용자여도 확인합니다. 모든 사용자에게 켜려면 `gosh -guard all`, 끄려면 `-guard off`.

### 2-7c. vim 멈춤 막기 (v1.20.0)

`vim 파일 | grep x` 처럼 vim 의 출력이 파이프·파일·명령 치환으로 가면 화면이 보이지 않은 채 터미널이 멈춥니다(Ctrl+C 도 안 먹음). gosh 는 그런 줄을 실행하지 않습니다.

- 대상: `vi` `vim` `view` `vimdiff` (`sudo`·`env X=1`·`/usr/bin/vim` 포함). root 가 아니어도 적용합니다.
- `vim FILE | grep ARGS` (파일 하나, grep 에 찾을 말이 있고 다른 리다이렉션 없음): `'grep ARGS FILE' 로 할까요? [y/N]` 하고 묻습니다. `y`(한글 자판 `ㅛ`) 와 Enter 만 실행하고, 그 밖은 취소입니다. 친 원래 줄은 ↑ 로 다시 불러옵니다.
- 그 밖의 꼴: 실행하지 않고 친 줄을 입력줄에 남깁니다. 붙여넣은 나머지 줄도 실행하지 않습니다.
- 막지 않음: `grep x f | vim -`, `vim --version | grep x`, `vim -es ...`, 따옴표 안의 글자, `\vim`(일부러 우회), csh 스크립트·`csh -c`.
- 끄기: `setenv GOSH_GUARD off` 뒤에 gosh 를 다시 시작 (위험 명령 가드도 함께 꺼짐).

### 2-7a. 도구 도움말 (F2)

프롬프트에서 F2(또는 `help`)를 누르면 도구 설명과 "나머지는 gosh -h 또는 컨플루언스 gosh 참고" 안내가 나옵니다. Vim 안에서 F2 를 누르면 같은 내용이 아래 창에 열립니다. 편집 키·SSH·lk·한영·hl·vim·안전 설명은 `gosh -h` 에 전부 나오고(`gosh -h | more`), 경로 목록은 `mn`·`mnc` 로 봅니다.

| 부분 | 내용을 정하는 파일 |
|---|---|
| 사용법 | `<GOSH_HOME>/etc/help.txt` — 고치면 다음 F2 부터 바로 반영 (다시 빌드 불필요). 없으면 내장본. `GOSH_HELP` 로 다른 파일 지정 가능 |
| mn·mnc 경로 목록 | toolhub 의 `dir.conf` — `$MN_CONF` → `<GOSH_HOME>/etc/dir.conf` → toolhub 옆 `dir.conf` → `/etc/dir/dir.conf` 순서로 찾음 |

- `help.txt` 형식: `== 제목` 은 구역, `키  설명` 처럼 두 칸 이상 띄우면 왼쪽을 키(노란색)로 맞춤, `#` 줄은 숨김.
- `dir.conf` 형식은 `경로 | 설명`. 예시는 `<GOSH_HOME>/etc/dir.conf.sample`. 목록의 경로는 실제로 확인해 종류별 색(디렉토리 파랑 · 스크립트 초록 · 텍스트 노랑 · 바이너리 하늘색)으로 보여 줍니다.
- 다시 설치(`install.sh`)해도 고친 `help.txt` 는 덮어쓰지 않고 새 기본본을 `help.txt.new` 로 둡니다.
- `gosh -paths` 로 같은 내용을 출력할 수 있습니다.

#### kspart 눌러 보기 (demo)

PXE 서버 없이 가짜 파일로 kspart 화면을 시험합니다. 만드는 곳은 `/user/kspart-demo-<uid>` 하나뿐이고, `ssh localhost` 가 암호 없이 되어야 합니다.

```sh
bash demo/kspart-demo.sh          # 시험 파일을 만들고 kspart 열기
bash demo/kspart-demo.sh keep     # 파일을 그대로 두고 다시 열기 (원복 메뉴 확인)
bash demo/kspart-demo.sh clean    # 시험 파일 지우기
```

### 2-7b. 바로가기 lk

자주 가는 폴더에 짧은 이름을 붙여 두고 한 번에 이동합니다. 등록한 이름은 **상태줄 바로 아래 줄**에 보입니다 (화면 너비에 맞춰 나열, 많으면 여러 줄, 최대 3줄).

```csh
cd /data/auto_setup/scripts
lk -s as          # 지금 폴더를 as 로 등록
lk as             # 어디서든 그 폴더로 이동 (lk a 까지 치고 Tab 으로 이름 완성)
lk                # 목록 (이름 → 경로)
lk -d as          # 지우기
lk -n as 1        # as 를 1번 칸으로 (나머지는 한 칸씩 밀림)
lk -n logs B      # logs 를 B 칸으로 (10번째부터는 A~Z 칸)
lk -s logs /var/log   # 경로를 직접 적어 등록
```

**칸으로 바로 이동 (Esc+번호, Esc+대문자)**: 아래 줄 이름 앞에 칸이 붙습니다. 1~9 다음 10번째부터는 A~Z(대문자)입니다. 빈 줄에서 `Esc` 를 누르고 3초 안에 칸 번호(1~9)나 대문자(A~Z, Shift+글자)를 누르면 그 폴더로 갑니다. Esc 를 누르면 상태줄에 안내가 뜨고, 다른 키(소문자 포함)를 누르면 바로 평소 입력입니다. 소문자를 쓰지 않는 것은 Esc 로 한글을 끄고 바로 `ls` 처럼 칠 때 잘못 이동하지 않게 하려는 것입니다. Esc 두 번(이름 완성)은 예전 그대로입니다.

**mn 자주 검색됨에 더하기 (v1.9.0)**: Esc+번호·대문자로 실제 이동하면 mn(toolhub) 의 "자주 검색됨" 횟수에 1회가 더해집니다. toolhub 와 같은 기록 파일(`dir.conf` 와 같은 폴더의 `mn_stats.log`, 또는 `MN_STATS`)에 같은 형식으로 한 줄을 붙이고, `dir.conf` 에 있는 폴더만 셉니다. `lk 이름` 으로 친 이동과 폴더가 없어 못 간 경우는 세지 않습니다. 기록 파일이 없으면 만들지 않고(v1.10.0 부터 install.sh 가 `etc/mn_stats.log` 를 없을 때만 만듦), 쓸 수 없거나 NFS 가 느려도 이동과 입력은 기다리지 않습니다. 서버에 toolhub 가 따로 설치돼 `mn` 이 그쪽으로 실행되면 그 toolhub 는 자기 dir.conf 옆 기록을 보므로, gosh 의 `etc/dir.conf` 와 시스템 `dir.conf` 를 함께 두면 횟수가 나뉠 수 있습니다. 끄기: `setenv GOSH_MN_STATS off`.

> Alt+번호는 GNOME Terminal(탭 전환)이나 ETX 가 먼저 가져가는 경우가 많아 Esc+번호를 기본으로 씁니다. 터미널이 Alt+번호를 넘겨 주면 그것도 같이 동작합니다.

- **이름은 짧게 하기를 권장합니다** (2~6자, 예: `as`, `log`, `cfg`). 짧을수록 아래 줄에 많이 보이고 치기도 쉽습니다. 공백과 `/ ' " $ ! *` 같은 특수문자는 쓸 수 없고 24자까지입니다.
- 칸은 등록한 순서대로 1~9, A~Z 로 붙습니다 (35개까지, 그 뒤는 `lk 이름` 으로). `lk -n 이름 칸` 으로 바꾸고, 저장 파일의 줄 순서를 직접 바꿔도 됩니다.
- 아래 줄에서 지금 있는 폴더의 이름은 반전, 이 서버에 없는 폴더는 줄을 그어 보여 줍니다.
- 저장 위치: 명령 기록과 같은 폴더의 `lk.<사용자>` (NFS 공유 설치면 모든 서버에서 같은 목록), 안 되면 `~/.gosh/lk`. 다른 창에서 바꾼 것도 다음 프롬프트에 반영됩니다.
- 바로가기가 하나도 없으면 아래 줄은 생기지 않습니다 (기존 화면 그대로).

### 2-8. 내장·번들 도구

```bash
ipinfo node01 node02                  # hostname ip
ipinfo -w hosts.txt                   # gossh 형식 파일 (빈 줄·# 제외, node[01-05] 확장, 입력 순서 유지)
ipinfo -mac -w hosts.txt              # /user/caedhcp/{3옥텟} 에서 MAC 까지: hostname ip mac
ipinfo 'node[01-05]'                  # 범위는 따옴표로 (csh 글로브와 겹치지 않게)
unzi a.tar.gz b.zip c.7z              # 형식 자동 판별
unzi -C /tmp/out pkg.tar.xz           # 대상 폴더 (없으면 생성)
unzi -l x.rar                         # 목록만
gossh -w hosts.txt "uptime"           # 번들 (시스템에 설치돼 있으면 그쪽이 먼저)
gossh -w hosts.txt -J jumphost "uptime"   # 모든 대상을 경유 서버를 거쳐 (경유 서버는 root·포트 22, 번들 v1.14.0 부터)
gossh -w hosts.txt -b "uptime"        # 결과가 같은 서버를 svr[01-10],db1 처럼 묶음 → 그 줄을 그대로 -w 목록에 넣어 씀 (v1.15.0 부터)
goscp -w hosts.txt a.tar /tmp/        # 번들
goscp -w hosts.txt -r conf /tmp/      # 폴더 안 디렉토리 링크도 따라가 내용째 복사 (번들 v1.14.1 부터), 파일 수정 시각은 원본 그대로 (v1.14.2 부터)
goscp -w joblist                      # 목록 한 줄에 "서버 파일 /목적지" 세 칸 → 서버마다 다른 파일 (보내기 전 표, v1.15.0 부터)
mn / mnc                              # toolhub 디렉터리 점프 — 고르면 gosh 가 cd 해 줌
cmdpick 'df -h'                       # 결과에서 필요한 글자를 끌면 awk/grep/sed 후보 → Enter 하면 입력줄에 들어옴
cmdpick                               # 명령 칸을 비워 두고 결과 칸에 글을 붙여 넣고 끌기 (필터만, 커서 맨 앞)
```

**kspart** (v1.24.0 화면) — PXE 설치 대상의 파티션 바꾸기

```text
kspart [호스트파일]        # 호스트 파일: 한 줄에 `호스트 [태그]`, # 는 주석, node[01-05] 범위식 가능
```

- 필요: `ssh root@PXE서버` 가 비밀번호 없이(SSH 키, 호스트 키 등록) 되어야 합니다. PXE 서버에는 아무것도 설치하지 않습니다(bash·coreutils·getent).
- 환경 변수: `GOSH_PXE_SERVERS`(쉼표 구분, 없으면 화면에서 입력), `GOSH_PXE_TFTP`(기본 `/var/lib/tftpboot`), `GOSH_PXE_ACCOUNT`(보통 필요 없음. 정하면 그 계정 경로만 다룸), `GOSH_SSH_JUMP`(경유, gosh 와 같은 규칙).
- 호스트 파일을 고른 뒤 부팅 방식(UEFI / Legacy / 둘 다)을 고릅니다. 고르지 않은 쪽 PXE 파일은 읽지도 바꾸지도 않습니다.
- 하는 일: UEFI `TFTP/grub.cfg-HEXIP`, Legacy `TFTP/pxelinux.cfg/HEXIP` 에서 kickstart 경로(`/user/....cfg`, 또는 `/계정/계정/....cfg` — 실제 파일은 `/user/계정/....cfg`)를 찾아, `part` 줄을 고친 **사본**(`이름_첫호스트.cfg`)을 만들고 PXE 파일을 `파일.bak-YYYYMMDDHHMMSS` 로 백업한 뒤 경로(와 `modprobe.blacklist`)를 바꿉니다. 원본 kickstart 는 쓰지 않습니다.
- 상태 값은 한글로 보입니다: 바뀜 · 이미 같음 · 바뀌지 않음 · 예상과 다른 내용 · 확인 못 함.

**처음 회사에서 쓸 때는 시험 호스트 한 대만** 호스트 파일에 넣고, 스캔 결과의 제외 사유와 미리보기의 줄 변경을 눈으로 확인한 뒤 적용하십시오. 실제 PXE 서버와 실제 설치는 확인되지 않았습니다.

화면별 키 (공통: `F7`·`ESC` 뒤로, `F12` 진행, `↑↓`·`PgUp`·`PgDn`·`Home`·`End` 이동, `Ctrl+C` 종료)

| 화면 | 키 |
|---|---|
| 메뉴 | `1`/`F3` 파티션 변경 · `2`/`F4` 원복 · `3`/`q`/`F7`/`ESC` 종료 · `Enter`/`F12` 선택 |
| 스캔 결과 | `Enter`/`F12` 대상 선택 |
| 대상 선택 | `Space` 켜고 끄기 · `F3` 전체 선택 · `F4` 전체 해제 · `Enter`/`F12` 다음 |
| 파티션 화면 | `↑↓` 줄 · `←→` 마운트↔크기 · 글자를 치면 그 칸이 바뀜 · `Enter` 다음 줄 · `Tab` 표↔설정 · `Del`·`Ctrl+U` 칸 지우기 · `F3` 행 추가 · `F4` 행 삭제 · `F5` 루트 통짜 · `F6` df -h 붙여넣기 · `F12` 다음 그룹/미리보기 |
| 입력 칸 | `Enter`/`F12` 확인 · `Ctrl+U` 지우기 |
| 붙여넣기 칸 | 빈 줄 `Enter` 또는 `F12` 로 끝냄 · `Ctrl+U` 모두 지우기 |
| 미리보기 | `F12` 적용 (`Enter` 는 적용하지 않음) |
| 적용·덮어쓰기·원복 확인 | `yes` 를 직접 치고 `Enter`/`F12` (그냥 `Enter` 는 아니오) |
| 원복 목록 | `Space` 고르기(PXE 파일마다 하나) · `F4` 전체 해제 · `Enter`/`F12` 미리보기 |
| 결과 | `Enter`·`F8`·`ESC` 메뉴로 |

파티션 화면의 크기는 `100G`·`500M` 처럼 적습니다. **단위를 빼면 G** 입니다. 크기 칸을 비운 줄 하나가 "나머지 전부" 를 받습니다. 스왑 칸은 숫자(G)를 적거나 `free -gh` 결과를 붙여넣고, `0` 은 제거, 비우면 원본 그대로입니다.

**되돌리기**: 메뉴의 `2) 원복` 에서 백업을 골라 `yes`. 결과 화면과 kspart 를 끝낸 뒤의 터미널에 PXE 서버에서 직접 칠 `cp` 명령도 남습니다. kickstart 사본은 지우지 않습니다.

**제한**

- `%include`·`%ksappend`, 파티션을 건드릴 수 있는 `%pre`, `autopart`·`reqpart`·`volgroup`·`logvol`·`raid`·`btrfs`·`mount`·`dmraid`·`multipath`·`upgrade` 가 있는 kickstart, `/` part 줄이 없는 kickstart 는 바꾸지 않습니다.
- 심볼릭 링크·여러 하드링크·1 MiB 를 넘는 파일은 바꾸지 않습니다.
- 한 PXE 파일에 서로 다른 kickstart 경로가 둘이면 그 호스트는 제외합니다. `/user/....cfg` 가 아닌 kickstart 줄은 그대로 둡니다.
- AWX PXE 작업을 다시 돌리면 PXE 파일이 다시 써져 변경이 사라질 수 있고, AWX 02 파티션 점검은 이 호스트를 비표준으로 봅니다.

**rgrep** (번들 0.3.0) — 색인 없이 여러 파일을 동시에 읽는 grep·egrep 대체 도구. 옵션은 egrep 과 같고 `rgrep -h` 로 도움말, `-j N` 으로 동시에 읽는 수(NFS 기본 8), `rgrep --link` 로 grep·egrep 이름 링크를 만듭니다. 원래 grep 은 실행하지 않고 모두 직접 처리하며, grep·egrep 이름일 때는 `-r` 출력 순서와 종료 코드까지 grep 과 같습니다. 경유해 들어간 서버처럼 gosh 가 자동으로 뜬 곳에서는 `grep`·`egrep` 이 자동으로 rgrep 이 됩니다(alias 라 스크립트에는 영향 없음, 끄기 `setenv GOSH_NO_RGREP 1`).

**srv_handover** (번들 v1.5.0) — 서비스일자에 못 넘긴 서버의 접속·HT 를 점검하고 이관 기록·요청 문구를 관리합니다. `srv_handover` 는 화면, `srv_handover check` 는 점검 1회, `srv_handover cron install|remove` 는 08:00·14:00·16:30 자동 점검 등록·해제, `--auto` 는 화면에서 2시간마다 HW장애 서버 재조사, `--reset` 은 점검 상태 초기화입니다. 처음에는 `etc/srv_handover.conf.sample`·`etc/servers.txt.sample` 을 `<GOSH_HOME>/bin/srv_handover.conf`·`servers.txt` 로 복사해 고칩니다. 설정과 기록은 `<GOSH_HOME>/bin` 에 생기고 재설치가 덮어쓰지 않습니다. 여러 사람이 함께 쓰려면 같은 계정(root)으로 실행하십시오.

**cmdpick** (번들 v0.3.2)

- 결과를 마우스로 끌면(드래그가 안 되면 방향키로 옮기고 Space 로 시작·끝) 그 글자만 출력하는 `awk`·`grep`·`sed` 후보를 실제로 돌려 맞는 것만 보여 줍니다. `↑↓` 로 고르고 오른쪽에서 미리 봅니다.
- 단위를 뺀 숫자(`75%` 의 75), IP 끝자리, `sshd[2211]` 의 2211, `키=값` 의 값, 확장자를 뺀 파일 이름처럼 글자의 일부만 골라도 됩니다. 한 줄만 골라도 첫 후보는 모든 줄에서 같은 칸을 뽑습니다. 딱 맞는 명령이 없으면 `비슷함:` 표시가 붙은 후보가 나오니 오른쪽 출력을 확인하고 고르십시오.
- `Ctrl` 누른 채 끌면 떨어진 영역을 더합니다 (엑셀의 Ctrl+클릭처럼). 터미널이 Ctrl 을 보내지 않으면 `A` 를 누르고 끕니다. 두 영역은 `print $5, $6` 처럼 공백 하나로 이어 출력합니다.
- 후보에서 `Enter`: cmdpick 이 닫히고 **gosh 입력줄에 명령이 들어와 있습니다** (실행은 Enter 한 번 더). 붙여넣은 글에서 고른 경우는 ` | awk '…'` 만 넣고 커서를 맨 앞에 둡니다. 앞에 `cat app.log` 처럼 입력 명령을 씁니다.
- **gossh·pdsh 로 보낼 때는 후보에서 `R`** (화면 아래 노란 칸): 명령 전체를 한 단어(` 'df -h | awk NR==6\{print\ \$2,\$3,\$4\}'`)로 넣고 커서를 맨 앞에 둡니다. 앞에 `gossh -w hosts` 나 `pdsh -w 서버` 를 써 넣고 Enter. 한 단어 안에 따옴표가 없어(v0.3.2) 명령 앞뒤 따옴표를 잘라 내는 예전 gossh 에서도 그대로 갑니다. `Enter` 로 넣은 줄은 이 터미널용이라, 앞에 `gossh` 만 붙이면 `|` 뒤가 이 서버에서 돌고, `gossh -w hosts \"…\"` 처럼 큰따옴표로 감싸면 csh 가 `$2` 를 빈 값으로 바꿔 `{print ,,}` syntax error 가 납니다.
- gosh 밖(csh·tcsh·bash)에서도 됩니다. 터미널 입력에 글자를 넣고, tcsh·bash 는 커서를 맨 앞으로 옮깁니다. 터미널이 막으면 명령을 화면에 출력합니다.
- `Esc` 선택 취소, `Q` 끝, `F2` 한/영. 위험한 명령은 서버 이름을 입력해야 실행합니다.

`PATH="$PATH:<GOSH_HOME>/bin"` 순서라 `/usr/local/bin` 등에 설치된 시스템 도구를 먼저 쓰고, 없는 서버에서만 번들로 폴백합니다.

### 2-9. Vim (gosh 안에서 실행한 vim)

gosh 는 `VIMINIT="source <GOSH_HOME>/etc/vimrc"` 만 주입합니다 (`/etc/vimrc`, `~/.vimrc` 무수정).

| 키 / 명령 | 동작 |
|---|---|
| `F3` | 표 정렬 (`column -t`, 한글 폭 2칸 고려). 선택 없이 누르면 커서 문단(빈 줄 사이), 선택했으면 선택 줄만 |
| `F4` | 펴기/합치기: 여러 항목인 줄이 있으면 1줄 1항목으로 펴고, 모두 한 항목씩이면 한 줄로 합침. 바로 다시 누르면 바꾸기 전 모양(섞인 줄·들여쓰기 포함) 그대로 되돌림 |
| `u` · `Ctrl+R` | 되돌리기 · 다시 하기 (F3·F4 도 `u` 한 번에 되돌아감), 저장 전 상태는 `:e!` |
| `:T` · `:V` | F3 · F4 와 같은 일을 명령으로 (`:3,9T` 처럼 범위 지정 가능) |
| (vim 을 열면) | 치트시트가 **오른쪽 옆에 자동으로** 열립니다 (화면이 90칸 미만·vimdiff 면 안 엶). 맨 위 노란 줄 `F6 = 닫기 · 다시 F6 = 열기` |
| `F6` (또는 `F1`, `\?`) | 치트시트 닫기/열기. GNOME Terminal 은 F1 을 터미널 도움말로 가져가서 F6 을 기본으로 안내합니다 |
| `:Cheat 오른쪽` / `:Cheat 아래` | 치트시트를 오른쪽 옆(기본) / 아래에 열기. 치트시트 창 안에서는 `m` 으로 바꿈. 고른 위치는 다음에도 그대로(`~/.cache/gosh/vim_cheat_pos`). vimdiff 에서는 늘 아래 |
| `:Cheat 자동끔` / `:Cheat 자동켬` | vim 을 열 때 치트시트를 자동으로 열지 않기 / 다시 열기 (`setenv GOSH_CHEAT_AUTO off` 도 됨) |
| 한글 상태에서 명령 | 시스템 입력기가 한글이어도 일반 모드의 `i` `dd` `yy` `u` `x` 등이 동작합니다 (두벌식 자모를 같은 자리 영문 키로 봄, 입력 모드의 한글은 그대로) |
| 마우스 | 끌면 터미널이 글을 골라 평소처럼 복사 (vim 은 visual 모드가 되지 않음). 휠은 방향키처럼 커서를 옮기고 화면 끝에서 스크롤. 예전처럼 클릭 이동·휠 화면 스크롤(`mouse=a`): `setenv GOSH_VIM_MOUSE on` · 휠 처리도 끄기: `off` |
| `F2` | 도구 도움말 (아래 창) |
| `:q` | 치트시트·경로 창이 열려 있어도 한 번에 종료 |
| `F7` | 빈 줄 모두 삭제 (`:g/^$/d`). 입력 모드에서도 됩니다. `u` 로 되돌립니다 |
| `F5` · `:Find 단어` | 명령 찾기: 하고 싶은 일을 한글로 치면 맞는 vim 명령을 보여 줌 (예: `줄 삭제`, `바꾸기`, `줄번호`, `한글 깨짐`) |

- F3·F4 는 입력 모드·일반 모드·선택 모드 어디서나 같은 키로 동작합니다.
- `vimdiff` / `vim -d` / `:diffthis` (`&diff`) 에서는 정렬(F3·F4)을 막고, 치트시트는 세로 분할 없이 하단 창으로 열며 내용이 diff 단축키(`]c` `[c` `do` `dp` …)로 바뀝니다. diff 색상과 colorscheme 은 건드리지 않습니다.
- `~/.vimrc` 도 함께 쓰려면 `setenv GOSH_VIM_USERRC 1`.
- GNOME Terminal 은 F1(도움말)·F10(메뉴)·F11(전체 화면)을 터미널이 가져갑니다. gosh 는 F1 대신 F6 을 쓰고 F10·F11 은 쓰지 않습니다 (F2~F7·F9 는 GNOME Terminal 기본 단축키와 겹치지 않음).
- F1 도 gosh 에 넘기려면: GNOME Terminal **편집 → 기본 설정 → 바로 가기 키**에서 "도움말 → 목차(F1)" 를 골라 Backspace 로 비우십시오.

---

## 3. 옵션별 상세 설명

### gosh

| 옵션 | 기본값 | 설명 |
|---|---|---|
| `-shell 경로` | 부모 csh/tcsh → `$SHELL` → `/bin/tcsh` → `/bin/csh` | 하위 셸 |
| `-guard root\|all\|off` | `root` | 위험 명령 확인 대상 (root 만 / 모든 사용자 / 끔) |
| `-no-status` | 꺼짐 | 하단 상태바를 쓰지 않음 |
| `-doctor` | | 세션·자원·설치 점검 대시보드 (터미널이 아니면 한 번 출력). root 는 모든 사용자, 일반 사용자는 자기 세션. U·F 를 확인까지 하지 않으면 읽기만 함 |
| `-line` | | `-doctor` 와 함께: 한 줄 요약 |
| `-paths` | | F2 "도구 도움말" 내용을 출력 (Vim F2 도 이것을 씀) |
| `-links` | | `<GOSH_HOME>/bin` 에 ipinfo/unzi/hl 링크 생성 |
| `-nested` | 꺼짐 | gosh 안에서 gosh 를 또 실행 허용 (기본은 거부) |
| `-autostart-check [-v]` | | 자동 실행 조건을 보고 0(실행)/1(안 함)으로 끝남. `-v` 면 이유 출력 (2-1a) |
| `-auto` | | 자동 실행으로 시작 (autostart.csh 가 씀, 뜨지 못하면 평소 로그인 셸로) |
| `-remote` | | 다른 서버의 gosh 가 ssh 로 이어 띄울 때 씀: 하위 셸을 로그인 셸로, 뜨지 못하면 평소 로그인 셸로 (2-1a) |
| `-debug 파일` | | 내부 디버그 로그 |
| `-version` | | 버전·GOSH_HOME 출력 |

환경변수: `GOSH_SHELL`(하위 셸), `GOSH_GUARD`(가드), `GOSH_HISTORY`(기록 파일), `GOSH_VIM_USERRC=1`(~/.vimrc 도 읽기), `GOSH_SSH_AUTO=off`(ssh 로 이어 가기 끔), `GOMAXPROCS`(기본 2).

### ipinfo

| 옵션 | 기본값 | 설명 |
|---|---|---|
| `-w 파일` | | 호스트 파일 (`-` 는 표준입력) |
| `-mac` | 꺼짐 | DHCP 대역 파일에서 MAC 조회 → `hostname ip mac` |
| `-dhcp-root 폴더` | `/user/caedhcp` | 대역 파일 폴더 (파일명 = IPv4 앞 3옥텟, `.0` 없음) |
| `-all` | 꺼짐 | 모든 주소 출력 (기본: 첫 IPv4) |
| `-c N` | 32 | 동시 조회 수 |
| `-t 시간` | 3s | 호스트당 DNS 제한 시간 |

결과 표시: `[DNS_FAIL]` DNS 실패, `[NO_DHCP]` 대역 파일에 없음, `[NO_DHCP_FILE]` 대역 파일 없음. 하나라도 실패하면 종료 코드 1.
IP 를 넣으면 역방향 조회합니다.

### unzi

| 옵션 | 설명 |
|---|---|
| `-C 폴더` | 대상 폴더 (없으면 생성, 기본 현재 폴더) |
| `-l` | 목록만 |
| `-o` | 이미 있는 파일 덮어쓰기 (기본: 건너뜀) |
| `-v` / `-q` | 파일마다 출력 / 요약도 생략 |

지원: `.tar.gz` `.tgz` `.tar.bz2` `.tbz2` `.tar.xz` `.txz` `.tar.zst` `.tar` `.zip` `.gz` `.bz2` `.xz` `.zst` `.7z` `.rar`.
외부 프로그램 없이 Go 로 처리하고, 확장자가 틀려도 내용으로 판별합니다. 대상 폴더 밖으로 나가는 경로(`../`, 절대 경로, 링크 경유)는 막습니다.

### hl

`hl 이름...` 지정 · `hl` 목록 · `hl -d 이름` 해제 · `hl -c` 전체 해제 · `명령 | hl 단어` 파이프 필터. 자세한 규칙은 2-5.

---

## 4. 문서별 설명

| 문서 | 내용 |
|---|---|
| [PLAN.md](PLAN.md) | 원래 설계·구현 계획서 (체크리스트 완료 표시) |
| [docs/showcase/index.html](docs/showcase/index.html) | 실제 사용 화면 18장과 기능별 설명 (img/ 에 원본 PNG) |
| [ARCHITECTURE.md](ARCHITECTURE.md) | 폴더·파일별 역할, 어디를 고치면 되는지 |
| [WORKFLOW.md](WORKFLOW.md) / workflow.svg | 명령 한 줄이 처리되는 흐름도 |
| [CHANGELOG.md](CHANGELOG.md) | 버전별 변경 내역 |
| [PR_CHECKLIST.md](PR_CHECKLIST.md) | 배포·수정 전 확인 목록 |
| [BUNDLE.md](BUNDLE.md) | 번들 도구(gossh, goscp, toolhub, cmdpick, srv_handover, rgrep)의 출처·버전 |
| [사용법.txt](사용법.txt) | 직접 시험할 명령만 모은 목록 |
| my_shell-*.html | 설계 단계 UI 프로토타입·가이드 (Archify) |
| test/resource_check.sh | 커널·리소스 5단계 기준 점검 스크립트 |

---

## 5. 전역 명령어로 사용하기 (선택 사항)

우리 소유 서버라면 어디서든 `gosh` 만 치도록 링크를 만들 수 있습니다.

```bash
sudo bash install.sh --link /설치/경로/gosh   # 설치 + /usr/local/bin/gosh 링크
# 또는 이미 설치했으면 직접
sudo ln -s /설치/경로/gosh/bin/gosh /usr/local/bin/gosh
```

공용 서버에서는 링크를 만들지 말고 `source /NFS/경로/gosh/.cshrc` 로 본인 세션에서만 쓰십시오.
매번 쓰고 싶다면 **본인 전용 계정**의 `~/.cshrc` 끝에 직접 `source /NFS/경로/gosh/.cshrc` 한 줄을 넣을 수 있습니다
(공용 계정의 `~/.cshrc` 에는 넣지 마십시오).

---

## 알려진 제한

- 하위 셸의 tcsh 줄 편집(`edit`)을 끄고 gosh 가 입력을 맡습니다. tcsh 의 bindkey·자체 Tab 완성은 gosh 프롬프트에서 쓰이지 않습니다.
- 한 줄 입력은 터미널 규칙상 약 4000바이트까지입니다 (넘으면 안내).
- 사용자 `~/.cshrc` 가 `precmd` alias 를 이미 쓰면 PATH 변경 알림을 받지 못해, 명령 색 표시가 시작 시점 PATH 기준이 됩니다.
- 실제 GNOME Terminal(VTE)·RHEL 8.10 tcsh 6.20·Vim 8.0 에서의 최종 확인은 현장에서 한 번 더 하십시오 (PR_CHECKLIST.md).
