# cmdpick — 명령 결과를 드래그해서 필요한 부분만 뽑는 명령 만들기

명령을 실행한 결과(또는 붙여넣은 글)에서 **필요한 글자를 마우스로 끌면**, 그 글자만 출력하는 명령(`awk`, `grep`, `sed`)을 후보로 보여 줍니다. 후보는 실제로 실행해 본 뒤에 보여 주므로, 화면에 나온 명령은 선택한 글자를 정말 출력합니다. 후보에서 `Enter` 를 누르면 cmdpick 이 닫히고 **셸 입력줄에 그 명령이 들어와 있습니다.** 실행은 셸에서 `Enter` 를 한 번 더 누를 때입니다.

Go 표준 라이브러리만 쓰는 정적 바이너리(`cmdpick_os8`)와 bash 래퍼(`cmdpick.sh`) 한 쌍입니다. 외부 모듈이 없으므로 `vendor/` 가 없습니다. 대상은 RHEL 8 계열 관리 서버(csh/tcsh 로그인, 폐쇄망)입니다. gosh 설치본에는 `bin/cmdpick` 으로 함께 들어갑니다.

> 구조: [ARCHITECTURE.md](ARCHITECTURE.md) · 변경 시 점검: [PR_CHECKLIST.md](PR_CHECKLIST.md) · 변경 이력: [CHANGELOG.md](CHANGELOG.md) · 체험: `bash demo/test.sh` · 처음 계획: [계획서.md](계획서.md) (v0.1 기준)

⚠️ **주의사항** 만들어 주는 명령은 예시입니다. 입력줄에 들어온 명령을 읽어 보고 실행하십시오. 위험한 명령을 알아보는 규칙은 완전하지 않습니다([7. 한계](#7-한계)).

## 1. 설치

### 1.1 gosh 와 함께 (권장)

gosh 설치본(`gosh-linux-amd64.tar.gz`)에 `bin/cmdpick` 이 들어 있습니다. gosh 를 설치하거나 `install.sh` 로 업그레이드하면 바로 `cmdpick` 을 쓸 수 있습니다.

### 1.2 따로 설치 — 빌드 불필요

```bash
tar xzf cmdpick.tar.gz && cd cmdpick
sudo ./install.sh                              # root 로 실행. PREFIX=$HOME/cp bash install.sh 처럼 위치를 바꿀 수 있음
```

| 경로 (`PREFIX` 기본 `/usr/local`) | 내용 |
|---|---|
| `$PREFIX/lib/cmdpick/cmdpick.sh` | bash 래퍼 |
| `$PREFIX/lib/cmdpick/cmdpick_os8` | 실행 파일 |
| `$PREFIX/bin/cmdpick` | 래퍼를 가리키는 링크 |

- 같은 이름의 파일이 이미 있으면 `backup/<날짜-시각>/` 으로 복사해 둔 뒤 바꿉니다. 끝에 바뀐 것, 백업 위치, 되돌리거나 제거하는 명령을 출력합니다.
- v0.1 의 공용 기록 파일(`cmdpick_history.tsv`)이 있으면 지우지 않고 그대로 둡니다. v0.2 부터는 쓰지 않습니다.
- 셸 설정 파일과 다른 도구의 파일은 건드리지 않습니다.

### 1.3 다시 빌드할 때 (Go 가 있는 호스트)

```bash
bash build.sh            # go vet 후 정적 빌드: CGO_ENABLED=0, -trimpath -ldflags "-s -w"
bash build.sh --test     # go test 까지 먼저 실행
```

### 1.4 터미널이 마우스 드래그를 보내는지 확인

```bash
./dragtest/dragtest_os8      # 마우스를 눌러 끌었다 놓은 뒤 q. "누름/끌기/놓음" 이 모두 0 보다 크면 됩니다
```

끌기가 안 오면 [2.2](#22-키와-마우스)의 **키보드 선택**(방향키 + Space)을 쓰십시오.

## 2. 사용 방법

### 2.1 시작

| 입력 | 결과 |
|---|---|
| `cmdpick 'df -h'` | 이 서버에서 명령을 실행한 결과로 엽니다 |
| `cmdpick` | 빈 화면. 명령 칸에 써서 `Enter` 로 실행하거나, **명령 칸을 비워 둔 채 글을 붙여 넣으면**(Ctrl+Shift+V) 결과 칸에 들어갑니다 |
| `cmdpick -h` | 도움말 |

화면은 한 장입니다: 맨 위 명령 칸, 가운데 결과, 아래 후보. 화면은 80x24 이상이 필요합니다.

### 2.2 키와 마우스

| 키 | 하는 일 |
|---|---|
| `Enter` (명령 칸) | 명령 실행 (위험한 명령은 서버 이름을 입력해야 실행) |
| `Tab` `Shift+Tab` | 명령 칸 · 결과 · 후보 사이 이동 |
| **결과 영역** | |
| 마우스 드래그 | 한 줄 안 = 줄의 일부, 여러 줄 = 열 블록, 줄 번호 위 = 줄 전체 |
| `Ctrl` 누른 채 드래그 | 떨어진 영역을 **더하기** (엑셀의 Ctrl+클릭처럼). 터미널이 Ctrl 을 보내지 않으면 `A` 를 누른 뒤 드래그 |
| 방향키 + `Space` | **키보드 선택**: 방향키로 옮기고 Space 로 시작, 넓힌 뒤 Space 또는 Enter 로 끝 |
| **후보 목록** | |
| `↑` `↓` `PgUp` `PgDn` | 후보 고르기, 오른쪽 미리보기 스크롤 |
| `Enter` | **고른 명령을 셸 입력줄에 넣고 cmdpick 을 닫음** (실행하지 않음) |
| 공통 | |
| `Esc` | 실행 중이면 멈춤, 아니면 선택 취소 |
| `Q` / `Ctrl+C` | 끝 (입력칸에 커서가 있을 때 `Q` 는 글자) |
| `F2` | 한/영 전환 (한글 경로 입력용) |

### 2.3 입력줄에 넣는 모양

| 경우 | 입력줄 | 커서 |
|---|---|---|
| 명령을 실행한 결과에서 고름 | `cat df.txt \| awk 'NR>1{print $5}'` | 줄 끝 |
| 붙여넣은 글에서 고름 | ` \| awk '{print $3, $6}'` (필터만) | **맨 앞**. 앞에 입력 명령(예 `cat app.log`)을 써 넣고 Enter |

- 여러 영역을 고르면 열 사이를 공백 하나로 이어 출력합니다(`print $5, $6`).
- gosh 안에서는 gosh 가 다음 프롬프트의 입력줄에 넣어 줍니다(`/tmp/gosh_pick_<uid>_<gosh pid>`, 본인만 읽고 쓰는 파일). gosh 밖에서는 터미널 입력에 글자를 밀어 넣습니다(TIOCSTI). tcsh·bash 는 `Ctrl+A` 로 커서를 맨 앞에 둡니다.
- 터미널이 글자 넣기를 막으면(일부 최신 커널) 명령을 화면에 출력합니다. 복사해서 쓰십시오.

### 2.4 위험한 명령

- 명령 칸의 명령이 **위험하다고 판단되면** 미리보기가 나오고, **이 서버 이름을 그대로 입력**해야 실행됩니다.
- 위험하다고 보는 것: `reboot`·`poweroff`·`shutdown`·`halt`·`init 0/6` 같은 낱말, `mkfs`, `dd of=/dev/…`, `fdisk`·`parted`·`wipefs`·`shred`, `rm -rf /`, 네트워크를 끊는 `ifdown`·`nmcli … down`·`systemctl stop sshd` 등 (gossh 의 위험 명령 규칙과 같음).
- 입력줄에 넣은 명령은 cmdpick 이 실행하지 않습니다. 셸(gosh 이면 gosh 의 위험 명령 확인)에서 실행됩니다.

## 3. 되돌리기와 제거

```bash
sudo ./install.sh --uninstall     # 설치한 링크·래퍼·실행 파일만 지움. 백업과 v0.1 기록 파일은 남김
```

## 4. 옵션

| 항목 | 설명 |
|---|---|
| `cmdpick -h`, `--help` | 사용법 |
| `install.sh [--uninstall]` | 설치/제거 |
| `PREFIX` | 설치 위치(기본 `/usr/local`) |
| `build.sh [--test]` | 정적 빌드 |

## 5. 문서·시험

| 파일 | 내용 |
|---|---|
| [ARCHITECTURE.md](ARCHITECTURE.md) | 파일별 역할, 데이터 흐름 |
| [CHANGELOG.md](CHANGELOG.md) | 변경 이력 |
| [PR_CHECKLIST.md](PR_CHECKLIST.md) | 변경 시 점검표 |
| `test/e2e.py` | 실제 바이너리를 tcsh(와 gosh) 안에서 조작하는 종단 시험. `python3 test/e2e.py ./cmdpick_os8 [gosh]` (pyte 필요) |
| `dragtest/` | 터미널의 마우스 드래그 확인 도구 |
| `demo/test.sh` | 체험·자체 점검 (`--check`) |

## 6. 문제 해결

| 증상 | 확인 |
|---|---|
| 마우스를 끌어도 선택되지 않음 | `./dragtest/dragtest_os8` 로 확인. 안 되면 방향키 + `Space`. 터미널 자체의 글자 복사는 보통 `Shift` 를 누른 채 드래그 |
| Ctrl+드래그가 영역을 더하지 않음 | 터미널이 Ctrl 을 함께 보내지 않는 경우입니다. `A` 를 누른 뒤 드래그 |
| Enter 뒤 입력줄이 비어 있고 명령이 화면에 출력됨 | 터미널이 글자 넣기(TIOCSTI)를 막았습니다. 출력된 명령을 복사해 쓰거나 gosh 안에서 쓰십시오 |
| "터미널이 없어서 화면을 열 수 없습니다" | 터미널에서 직접 실행하십시오 |
| 붙여 넣었는데 결과 칸에 안 들어감 | 명령 칸이 비어 있어야 합니다. 명령을 지우고 다시 붙여 넣으십시오 |

## 7. 한계

- **위험한 명령을 모두 알아내지 못합니다.** `rm -rf /data` 처럼 루트가 아닌 경로 삭제는 놓칠 수 있습니다.
- 한 명령은 **60초**에서 멈추고 출력은 5 MB 까지만 받습니다. 표준 오류는 따로 보이고 드래그할 수 없습니다(`2>&1` 을 붙이면 함께 봅니다).
- 실제 환경의 터미널 프로그램(ETX, PuTTY 등)에서 드래그·Ctrl+드래그는 **확인하지 못했습니다.** 랩의 가상 터미널과 GNOME Terminal 계열(VTE)로만 확인했습니다.
- v0.1 의 반복문(F7), 기록(F8), 여러 서버(G), 원격 서버 실행(`cmdpick 서버 '명령'`)은 v0.2 에서 뺐습니다.
