# gpu_install

list 에 적은 GPU 서버들에 지정한 **NVIDIA 드라이버(.run)** 를 설치하고, 설치된 드라이버의 CUDA 버전(nvidia-smi 기준)에
맞는 **DCGM 4** 를 설치·활성화하는 도구. 원격 실행은 [`gossh`](../../공통/gossh/README.md), 파일 전송은 `goscp` 를 쓴다(아래에서 "scp 방식" 은 파일을 보내 설치하는 방식을 뜻한다).
autofs 가 마운트되는 서버와 안 되는 서버가 **같은 결과**(같은 드라이버 + 버전에 맞는 DCGM + nvidia-dcgm 동작)가 되도록 만든다.

> 계획과 결정 사항은 [PLAN.md](PLAN.md) 를 참고하세요.

> ⚠️ **주의사항**
> - **실제로 작업 가능한 장비**(서비스 중지·드레인 완료)에만 실행하세요. 시작할 때 빨간 경고와 함께 `y` 확인을 받습니다.
> - **재부팅하지 않습니다.** 모듈 교체만으로 `nvidia-smi` 가 새 버전을 보고해야 하며, 안 되면 사용자가 직접 재부팅해야 합니다.
> - **rpm 으로 설치된 드라이버**가 있는 서버는 `y` 를 받으면 rpm 을 삭제하고 `.run` 으로 설치합니다. **삭제한 뒤 설치에 실패하면 그 서버는 드라이버가 없는 상태가 됩니다.** (10절)
> - **fabricmanager**(NVSwitch 장비 또는 기존에 fabricmanager 가 있던 서버)는 드라이버 설치 뒤 같은 버전을 설치합니다. rpm 파일을 미리 넣어 두어야 하며, 620 계열부터는 드라이버 저장소 파일 안의 `nvidia-fabricmanager-direct` 를 설치합니다. (11절)
> - 모듈을 못 내리면 원인(점유 프로세스·모듈, 설치 로그의 ERROR)을 화면과 로그에 남기고 fail 로 처리합니다. D 상태 프로세스는 종료할 수 없어 재부팅해야 합니다.
> - **GPU 를 쓰는 프로세스(job)** 가 있는 서버는 뒤로 미룹니다. 프로세스가 없는 서버를 먼저 모두 설치한 뒤, 프로세스 목록을 보여 주고 진행할지 묻습니다. `n` 이면 그 서버는 설치하지 않습니다. 설치를 진행하는 서버에서는 GPU 를 쓰는 프로세스를 (그 사이 생긴 것까지) 강제 종료합니다. 프로세스를 되살리는 서비스·컨테이너도 멈추고 설치가 끝나면 다시 켭니다.
> - 도구는 참고용 보조 수단입니다. 작업 후 서버 몇 대에 직접 접속해 `nvidia-smi`, `systemctl status nvidia-dcgm` 을 확인하세요.

---

## 1. 설치 (폐쇄망)

이 저장소에는 `vendor/` 가 없고 설치 대상은 모두 폐쇄망이므로 **사전 빌드한 정적 바이너리**를 복사해 씁니다.
외부 다운로드는 하지 않습니다.

| 파일 | 설명 |
|---|---|
| `gpu_install.sh` | 실행 편의 스크립트 (인자 처리만 하고 바이너리를 실행) |
| `gpu_install_os8` | RHEL 8 / Rocky 8 관리 서버용 Linux amd64 정적 바이너리 (`CGO_ENABLED=0`) |
| `goscp` | 파일 전송 도구의 정적 바이너리 (`goscp-standalone` 브랜치 `bd5a7e49` 와 같은 파일. 브랜치에만 있고 master 에는 없음) |
| `list.example` | `{user}.txt`(list) 예시 |

1. `gpu_install.sh`, `gpu_install_os8`, `goscp` 를 **같은 폴더**에 두고 관리 서버로 복사합니다 (실행 권한: `chmod +x gpu_install_os8 goscp`).
2. 관리 서버에 `gossh`(저장소 [`.claude/공통/gossh`](../../공통/gossh/) 의 `gossh_os8`)가 있어야 합니다. 대상 서버에 root 로 접속할 수 있어야 합니다.

소스를 고쳤다면 인터넷이 되는 곳에서 다시 빌드해 바이너리를 함께 커밋합니다 (Go 1.25 호환, 표준 라이브러리만 사용).

```bash
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o gpu_install_os8 .
```

## 2. 변수 설정

`gpu_install.sh` 맨 위의 빈 변수를 채웁니다.

| 변수 | 의미 |
|---|---|
| `USER_ROUTE` | user 메뉴 스크립트 `info_mn.sh`, `info.sh` 가 있는 디렉토리. `01.AWX_nodeinfo` 의 `user_route` 와 같은 값 |
| `AUTOFS_PATH` | GPU 설치파일(`NVIDIA-Linux-x86_64-<버전>.run`)이 있는 autofs 디렉토리. 인자로 주면 인자가 우선 |
| `MOUNT_USER` | 마운트 판정용 계정. 대상 서버에서 `/user/<MOUNT_USER>` 가 붙는지 확인. 비우면 전부 scp 방식 |
| `GOSSH` | gossh 경로. 비우면 PATH 에서 찾음 |
| `GOSCP` | goscp 경로. 비우면 같은 폴더, 없으면 PATH 에서 찾음 |

## 3. user 선택과 대상 목록 ({user}.txt)

1. `gpu_install.sh` 와 같은 폴더에 `{user}.txt` 를 만들고 작업할 서버를 적습니다.
2. 실행하면 `info_mn.sh` 메뉴가 나옵니다. 번호를 입력하면 `info.sh <번호>` 로 user 를 정하고 그 user 의 `{user}.txt` 를 대상으로 씁니다.
3. list 파일을 인자로 주면 `{user}.txt` 대신 그 파일을 씁니다. 이때도 이력에 남길 user 는 고릅니다.

번호가 잘못됐거나 대상 파일이 없으면 시작하지 않고 멈춥니다(종료코드 2).

```
gpu01                 # 버전 없음 → 실행할 때 한 번 묻고, 버전 없는 줄 전체에 적용
gpu02 570.172.08      # 이 호스트는 이 버전으로 설치
```

- 버전은 **드라이버 버전 문자열**이고 `<autofs경로>/NVIDIA-Linux-x86_64-<버전>.run` 파일에 연결됩니다.
- NVSwitch/fabricmanager 서버가 있으면 `nvidia-fabricmanager-<버전>-1.el8|el9.x86_64.rpm` 도 같은 디렉토리에 둡니다(11절).
- 버전 없는 줄이 있으면 디렉토리의 `.run` 목록을 번호로 보여 주고 **한 번만** 묻습니다.
- list 에 적힌 버전의 .run 파일이 없으면 시작 전에 오류를 내고 멈춥니다.
- `#` 뒤는 주석입니다. 예시는 [list.example](list.example).

## 4. 실행

```bash
bash gpu_install.sh [list파일(기본 {user}.txt)] [autofs경로(기본 AUTOFS_PATH)] [-p 동시대수(기본 100)] [--skip-dcgm]
```

```bash
# AUTOFS_PATH 를 채워 둔 경우: 번호로 고른 user 의 {user}.txt 를 최대 100대 동시에
bash gpu_install.sh

# 경로·list·동시 대수를 직접 지정
bash gpu_install.sh ./list_a /autofs/nvidia -p 5

# DCGM 은 설치하지 않음 (설치된 DCGM 은 삭제할지 물어봄)
bash gpu_install.sh list2 --skip-dcgm

# 실패한 호스트만 다시
bash gpu_install.sh fail_list.retry
```

- **동시 실행**: `-p` 는 mount·scp 서버를 합친 동시 처리 대수입니다(기본 100, 최대 450). mount 서버가 많으면 NFS 부하를 확인하며 늘리세요.
- **scp 전송**: 전송만 goscp 기준으로 따로 제한합니다(1MB 미만 200대, 50MB 미만 50대, 500MB 미만 10대, 500MB 이상 3대).
  제한은 크기 구간마다 따로 적용하며, 서버마다 요청한 버전의 파일을 따로 보냅니다.
- **컴퓨트 모드 비교**: 현황표 아래에 현재 GPU 컴퓨트 모드와 `/etc/rc.local` 의 `nvidia-smi -c`(`--compute-mode`) 설정을 비교해
  `같음(정상)`, `매치 안 됨`(빨간색)으로 표시합니다. 보여 주기만 합니다. `nvidia-smi -c 3 || nvidia-smi -c 1` 은 현재 모드가
  3(Exclusive_Process)이면 정상이고, 1(Exclusive_Thread)이면 `확인 필요(구형이면 정상)` 입니다. 최신 드라이버는 `-c 1` 도 3 으로 설정하므로
  `-c 1` 만 있어도 현재 3 이면 정상으로 봅니다. 변수나 `-i`(GPU 지정)를 쓴 설정은 `확인 필요` 로 표시하고, `if` 조건이나 다른 스크립트 호출은 해석하지 않습니다.
- **GPU 사용 프로세스**: 설치할 서버에서 `/dev/nvidia*`(nvidia 의 `/dev/dri/*` 포함)를 쓰는 프로세스가 있던 서버는 **프로세스가 없는 서버의 설치가 모두 끝난 뒤에** 한 번 묻습니다. `y` 면 설치 직전에 TERM(10초 뒤에도 남으면 KILL),
  `n` 이면 그 서버는 `gpu in use(not killed)` 로 fail 처리합니다. 워커를 다시 띄우는 부모(torchrun·mpirun·작업 스크립트의 재시작 루프 등, GPU 를 직접 열지 않는 프로세스)도 먼저 KILL 합니다. 접속·스케줄러·컨테이너 런타임·systemd 와 사용자가 접속한 대화형 셸(`-bash` 등)은 끄지 않습니다. 종료한 프로세스가 완전히 끝날 때까지(최대 60초) 기다린 뒤 모듈을 내립니다. 모듈이 남아 있으면 매 반복 점유 증거(`nvidia_uvm`/`nvidia` refcnt·holders·`/dev/nvidia-uvm*`·`/dev/nvidia-caps/*` 열린 PID·`nvidia-dcgm` 상태)를 호스트 로그에 남기고 30초 간격으로 최대 약 5분 동안 비우기를 반복합니다. 끝까지 모듈이나 프로세스가 남으면 설치하지 않고 원인을 보여 준 뒤 `gpu process kill failed` 로 fail 합니다(첫 설치가 실패하면 재시도 전에 한 번 더 시도). 설치 명령이 실패로 끝났어도 요청 버전 드라이버가 올라와 있으면(nvidia-smi 확인) 다시 설치하지 않고 FM·DCGM·rc.local 까지 이어 갑니다. 쿠버네티스가 되살리는 컨테이너는 멈추지 않으므로 노드를 먼저 drain 하세요. 멈춘 서비스·컨테이너는 `/run/gpu_install.stopped` 에 적어 두며, 작업 결과를 모르거나 중간에 취소하면 다시 켜지 않을 수 있습니다.
- **`--skip-dcgm`**: 설치된 DCGM(3·4)이 있으면 한 번 묻고, `y` 면 드라이버를 건너뛰는 서버도 포함해 삭제합니다. 다른 패키지가 DCGM 을
  필요로 하면 `dcgm uninstall failed` 로 fail 하고 드라이버도 설치하지 않습니다. 재실행할 때도 이 옵션을 붙여야 DCGM 을 설치하지 않습니다.
- **멈춘 서버 제외**: Ctrl+C 를 **3초 안에 두 번** 누르면 원격 작업 하나가 **5분 넘게** 끝나지 않은 서버만 끊고, 나머지 서버는 계속 진행합니다. 현황 수집과 설치 중에 모두 됩니다.
  제외한 서버는 현황 표에 `Ctrl+C 로 제외`, 설치 결과에 `excluded by Ctrl+C(check host)` 로 나옵니다. 대용량 전송이나 설치가 정상으로 5분을 넘긴 서버도 함께 끊기므로, 먼저 한 번만 눌러 실행 중인 서버와 경과 시간을 확인하세요.
- **전체 취소**: Ctrl+C 를 3초 간격 안에서 **세 번** 누르면 취소됩니다(종료코드 130). 한 번만 누르면 안내만 나오고 전송·설치는 계속됩니다.
  취소하면 관리 서버의 gossh·goscp 는 끝나지만 이미 시작한 설치는 대상 서버에서 계속될 수 있습니다.
- **취소 뒤 다시 실행**: 설치를 시작한 뒤 취소하면 끝나지 않은 서버를 `fail_list.retry` 에 적습니다. 다음 실행은
  설치가 아직 도는 서버를 `installer still running(retry later)` 로 제외하고, 멈춘 채 남은 NVIDIA 서비스를 다시 켜고 `rhel.repo` 를 원래대로 되돌린 뒤 진행합니다.
  세션이 끊기거나(SIGHUP) SIGTERM 을 받으면 바로 취소합니다.
- **재시도 안 함**: 설치 결과를 모르면 `install result unknown(no retry)`, 38분을 넘기거나 강제 종료되면 `install timeout(no retry)` 입니다.
  앞의 경우 설치가 아직 실행 중일 수 있으니 대상 서버를 확인한 뒤 다시 실행하세요. scp 방식이면 `/tmp/gpu_install` 의 `.run` 도 남습니다.

`bash gpu_install.sh -h` 로 준비 사항, list 형식, 진행 순서, 결과 파일, 종료코드를 볼 수 있습니다.

AUTOFS_PATH 와 인자가 모두 비어 있으면 사용법을 출력하고 종료합니다. 종료코드는 Go 바이너리의 것을 그대로 씁니다
(`0` 정상, `1` 실패 호스트 있음 또는 오류, `2` 스크립트 인자·user 선택 오류, `130` 취소).
`fail_list`, `logs/` 는 **실행한 곳(현재 디렉토리)** 에, `LOG/history.log` 는 **`gpu_install.sh` 와 같은 폴더**에 생깁니다.

## 5. 동작 흐름

1. **시작 경고(빨간색)**: 대상과 호스트별 요청 버전을 보여 주고 `y` 를 받아야 진행합니다.
2. **현황 수집**: gossh 1회로 hostname, 현재 드라이버·CUDA 버전, 마운트 여부, 사전점검 항목을 모읍니다.
3. **재설치 확인**: 요청 버전과 같은 드라이버가 **rpm 으로** 설치된 서버는 항상 건너뜁니다(목록에 넣지 않음). 그 밖에 이미 드라이버가 있는 서버를 `hostname 현재버전 → 요청버전` 으로 보여 주고(같은 버전은 노란색으로 위에, 버전이 바뀌는 서버는 아래에) `a`(전체) / `s`(골라서) / `n`(건너뛰기)를 고릅니다.
   현재 버전과 요청 버전이 같으면 기본으로 건너뜁니다. 단, 같은 버전인데 DCGM 이 비정상이면 드라이버는 건너뛰고 DCGM 만 다시 맞춥니다.
   **보안 확인**(취약 버전이 있을 때만): 빨간 경고와 `y/n` 을 한 번 묻습니다. `n` 이면 전체 작업을 취소합니다. 자세한 내용은 9절 참고.
   **Fabric Manager 안내**(해당 서버가 있을 때만): rpm 파일이 없어 설치할 수 없는 서버를 알려 줍니다(질문 없음, 11절).
   **rpm 삭제 확인**(rpm 드라이버 서버가 있을 때만): 서버별 삭제할 패키지를 보여 주고 `y/n` 을 한 번 묻습니다. 그다음에 GPU job 종료와 DCGM 삭제를 묻습니다(10절).
4. **사전점검**: `lspci` 에 NVIDIA 가 없으면 건너뜀 / kernel-devel(현재 커널)·gcc 없으면 fail / nouveau 가 로드돼 있으면 `rmmod` 후 진행(실패하면 fail) / NVSwitch·fabricmanager 서버면 드라이버 뒤에 fabricmanager 를 설치한다고 알림.
5. **드라이버 설치**: `.run -s`. rpm 삭제를 승인한 서버는 파일 준비와 GPU job 종료 뒤, 실행 직전에 rpm 을 삭제합니다. 실패하면 `nvidia-dcgm`, `nvidia-persistenced`, `nvidia-fabricmanager` 를 중지하고(nvidia-drm 콘솔도 잠시 떼고, 의존하는 모듈부터) `rmmod` 한 뒤 **1회 재시도**합니다. 그래도 실패하면 점유 프로세스와 `/var/log/nvidia-installer.log` 끝부분을 남기고 fail.
   **Fabric Manager**: 대상 서버는 드라이버 설치·확인 뒤 설치합니다. 실패하면 그 서버는 `fm install failed` 이고 DCGM·rc.local 은 진행하지 않습니다.
6. **CUDA 판정**: 설치 후 `nvidia-smi` 의 `CUDA Version` major 가 12 또는 13 이면 DCGM 으로 갑니다. 그 밖이면 **DCGM 을 건너뛰고 경고**(드라이버는 성공).
7. **DCGM 설치**와 8. **서비스 기동·판정**은 아래 6~7절을 봅니다.
9. **rc.local 실행**: 드라이버·DCGM 까지 성공한 서버에서만 `/etc/rc.local` 을 실행합니다. 파일이 없으면 건너뛰고, 실행 권한이 없으면 `bash /etc/rc.local` 로 실행합니다(최대 10분).
   종료코드가 0 이 아니면(10분 초과는 124) `rc.local failed(rc=N)` 사유로 fail 입니다. 드라이버·DCGM 은 설치된 상태로 남습니다. 출력은 호스트 로그에 남습니다.

## 6. mount / scp 분기

root 로 `timeout 10 ls /user/<MOUNT_USER>` 가 성공하고 `<autofs경로>/<run파일>` 을 읽을 수 있으면 **mount**, 아니면 **scp** 입니다. 호스트별 결과를 화면에 표시합니다.

| | mount | scp |
|---|---|---|
| 드라이버 | 대상에서 `sh <autofs경로>/<run> -s` | 관리 서버가 `.run` 을 대상 `/tmp/gpu_install/` 로 scp → 실행 → 파일 삭제 |
| DCGM | 대상 `/etc/yum.repos.d/rhel.repo` 의 `enabled=0` 을 `1` 로 바꾸고 `yum install`(실패하면 `dnf install`), 끝나면 **0 으로 복구** | 대상 rhel.repo 의 `baseurl`(`file://`) 경로를 읽고, **관리 서버의 같은 경로**에서 필요한 rpm(최신)을 `/tmp/gpu_install/` 로 scp → `rpm -U --test` 로 부족한 의존성을 찾아 같은 경로 repodata 의 제공 rpm 도 자동 scp(부족분이 없을 때까지 최대 10회; 실패 사유 `dcgm no repodata`, `dcgm dep not found(cap,...)`) → `yum localinstall -y --disablerepo='*'`(실패하면 `dnf localinstall`) → 보낸 rpm 모두 삭제 |

- mount 의 repo 복구는 대상 쪽 스크립트의 `trap` 이 처리하므로 성공·실패·중단 어느 경우에도 0 으로 돌아갑니다.
- scp 방식에서 baseurl 이 `file://` 이 아니거나 관리 서버에 같은 경로가 없으면 오류 메시지를 남기고 fail 입니다.

## 7. DCGM 규칙

- 패키지: `datacenter-gpu-manager-4-core`, `-proprietary`, `-cuda<N>`, `-proprietary-cuda<N>` (N = CUDA major, 12 또는 13).
- CUDA 가 바뀐 경우(예: cuda12 → cuda13)는 반대 버전의 `-cuda<M>`, `-proprietary-cuda<M>` 를 먼저 제거하고 설치합니다.
- `systemctl enable` + `restart nvidia-dcgm` 후 **`is-active` + `is-enabled` + `dcgmi discovery -l` 에 GPU 1개 이상**이어야 정상입니다.
  아니면 `dcgm inactive`, `dcgm not enabled`, `dcgm no gpu`, `dcgm missing(...)` 등의 사유로 fail 입니다.

> 전체 설치 흐름과 실패했을 때 시도하는 조치는 `docs/guide/gpu-install-guide.html` 을 브라우저로 열어 보세요.

## 8. 결과와 로그

- 최종 표: `HOST | 방식 | 이전→설치버전 | CUDA | DCGM | dcgm상태 | 결과`
- `fail_list`: `hostname 요청버전 사유` (예: `gpu01 550.163.01 module busy(retry failed)`)
- `fail_list.retry`: `hostname 버전` 형식이라 그대로 list 로 다시 쓸 수 있습니다 (`bash gpu_install.sh fail_list.retry`).
- 드라이버를 설치하기 전에 항상 `nvidia-dcgm` 등 NVIDIA 서비스를 멈추고 모듈을 내립니다(`nv-hostengine` 이 모듈을 잡고 있으면 설치에 실패합니다). 모듈이 남아 있으면 매 반복 점유 증거를 호스트 로그에 남기고 30초 간격으로 최대 약 5분 동안 다시 시도하며, 끝까지 내려가지 않으면 설치하지 않고 원인을 화면과 로그에 남깁니다. 멈춘 서비스는 설치가 끝나면 다시 켭니다.
- `nvidia-dcgm`·`dcgm`(과 exporter·`nvidia-persistenced`·`nvidia-fabricmanager` 등) 은 설치하는 동안 다시 켜지거나 자동 재시작(`Restart=on-abort` 등)되지 않게 `/run/systemd/system/<서비스>.service.d/gpu_install.conf` drop-in 으로 잠그고, 언로드·`.run` 설치 중에는 `/run/modprobe.d/` 와 `/run/gpu_install.modprobe` 훅으로 외부 프로세스의 `nvidia`·`nvidia_uvm` 자동 재로드를 막습니다(`nvidia-installer` 만 마지막에 통과, `rmmod` 중에는 `udev` 실행 큐도 잠시 멈추며 차단 내역은 호스트 로그에 남김). `/etc/systemd/system` 의 유닛 파일은 건드리지 않고, 끝나면 drop-in 과 차단을 지운 뒤 다시 켭니다(중간에 끊기면 다음 실행에서 풀고, 재부팅해도 사라집니다).
- **같은 버전이라 드라이버를 건너뛰는 서버**(rpm 설치 포함)도 빠진 것은 진행합니다: DCGM, Fabric Manager(없음·버전 다름·NVSwitch 서버에서 서비스 꺼짐), 컴퓨트 모드가 `/etc/rc.local` 설정과 다르면 rc.local 실행. 드라이버는 건드리지 않습니다.
- 실패가 없으면 두 파일을 만들지 않고(이전 실행이 남긴 파일은 지움), 실패가 있으면 화면에도 출력하고 종료코드는 1 입니다.
- 호스트별 원격 출력 전체: `logs/<날짜시각>/<host>.log`

### 작업 이력: `LOG/history.log`

모든 user 의 이력을 한 파일에 이어서 씁니다. 서버의 드라이버 작업이 끝날 때마다 한 줄을 남깁니다(DCGM·rc.local 단계까지 끝난 시각).

```
2026-11-30 16:18:02 user=kim gpu01 535.129.03 -> 580.95.05 성공
2026-11-30 16:20:11 user=kim gpu02 550.54.14 -> 580.95.05 실패(no gcc)
```

- 형식은 `시각 user=이름 호스트 이전버전 -> 요청버전 결과` 입니다. 드라이버가 없거나 버전을 읽지 못한 서버의 이전 버전은 `없음/미확인` 입니다.
- 결과는 드라이버 기준입니다. 드라이버는 설치됐지만 DCGM·rc.local 이 실패하면 `성공(이후 단계 실패: 사유)` 로 적습니다. 이 서버도 `fail_list` 에는 남습니다.
- 취소하면 작업 중이던 서버를 `취소(대상 서버에서 결과 확인 필요)` 로 적습니다. 관리 서버가 꺼지거나 프로그램이 강제 종료(SIGKILL)되면 작업 중이던 서버는 남지 않습니다.
- 건너뛴 서버, DCGM 만 작업한 서버, 작업을 시작하지 않은 서버(접속 실패, GPU 프로세스 종료를 거절한 서버 등)는 적지 않습니다.
- 이력 파일을 열 수 없으면 설치를 시작하지 않습니다.

`logs/`, `LOG/`, `fail_list`, `fail_list.retry`, `list`, `{user}.txt` 는 `.gitignore` 대상입니다.

## 9. 드라이버 보안 경고

NVIDIA 보안 공지의 조치 버전을 기준으로 설치할 버전이 취약한지 판정합니다. 기준 값은 `gpu_install.sh` 상단의 두 변수입니다.

```
SECURITY_FIXED="580.196.11 595.112.13 620.70.10"
SECURITY_NOTE="2026-12 NVIDIA 보안 공지 (CVE-2026-65152)"
```

- `SECURITY_FIXED`: 브랜치별 조치 버전을 공백으로 구분해 적습니다. 같은 브랜치(앞자리)는 하나만 적습니다. 2026-12 공지(CVE-2026-65152) 원문은 https://github.com/NVIDIA/product-security/blob/main/2026/5950/5950.md 입니다.
- `SECURITY_NOTE`: 경고 문구에 쓰는 공지 이름입니다.
- 새 공지가 나오면 원문의 Updated Version 을 확인해 두 변수만 고칩니다. 형식이 틀리면 프로그램이 오류로 멈춥니다.
- `SECURITY_FIXED` 를 비우면 판정하지 않습니다. 표시도 경고도 나오지 않습니다.

### 버전 메뉴 표시

버전이 없는 줄에 적용할 버전을 고를 때 각 버전 옆에 다음 표시가 붙습니다.

| 표시 | 뜻 |
|---|---|
| `[조치됨]` | 조치 버전 이상 |
| `[취약 - 595.112.13 이상 필요]` | 같은 브랜치의 조치 버전보다 낮음 (필요한 버전을 함께 표시) |
| `[취약 - 이 브랜치는 수정 버전 없음]` | 조치 목록에 같은 브랜치가 없음 |
| `[확인 필요]` | 조치 목록의 최신 브랜치보다 새 버전이라 판정하지 못함 (경고 없이 진행) |

list 에 버전이 적힌 줄은 메뉴를 거치지 않으므로 표시가 없고, 아래 설치 전 확인에서 판정합니다.

### 설치 전 확인 (y/n)

재설치 확인 다음, 실제로 설치할 서버 중 취약 버전이 있으면 빨간 경고와 버전별 호스트를 보여 주고 `그래도 설치할까요? (y/n)` 을 한 번 묻습니다. `y` 또는 `Y` 만 진행하며, 그 밖의 입력은 전체 작업을 취소합니다.

### RHEL7 서버

RHEL7 서버는 조치 버전을 설치할 수 없습니다. 실행 중 RHEL8 이상으로 업그레이드해야 한다는 안내만 보여 주며, 설치는 막지 않고 그대로 시도합니다.

```
[안내] RHEL7 서버 2대 (gpu07 gpu08): 조치 버전(580 이상)은 RHEL7 에 설치할 수 없습니다.
       RHEL8 이상으로 업그레이드해야 합니다.
```

## 10. rpm 으로 설치된 드라이버 삭제

예전에 rpm 으로 드라이버를 설치한 서버에는 `nvidia-uninstall` 명령이 없습니다. 이런 서버는 rpm 을 삭제한 뒤 `.run` 으로 설치합니다.

> ⚠️ **삭제한 뒤 `.run` 설치가 실패하면 그 서버는 드라이버가 없는 상태가 됩니다.** 실제 rpm 설치 서버의 패키지 구성으로는 아직 확인하지 못했으므로 한 대로 먼저 시험하세요.

### 확인 화면

드라이버를 설치할 GPU 서버 중 드라이버 본체 rpm(`nvidia-driver`, `kmod-nvidia*`, `dkms-nvidia*`, `akmod-nvidia*`, `nvidia-kmod*`, `xorg-x11-drv-nvidia*`, `cuda-drivers`, `nvidia-open*` 등)이 있는 서버를 보여 주고 한 번 묻습니다.

```
rpm 으로 드라이버가 설치된 서버입니다. .run 설치 직전에 아래 rpm 을 삭제합니다:
  gpu08
    kmod-nvidia-latest-dkms nvidia-driver nvidia-driver-libs nvidia-fabricmanager
    [안내] fabricmanager 도 삭제합니다 (nvidia-fabricmanager). 삭제 전 목록은 대상 서버의 /var/lib/gpu_install/fabricmanager_removed 에 남깁니다
    [경고] CUDA toolkit rpm 은 남깁니다 (cuda-toolkit-12-4). 드라이버 rpm 에 의존하면 드라이버 패키지만 --nodeps 로 삭제합니다
드라이버 rpm 에 의존하는 NVIDIA 드라이버 패키지도 함께 삭제합니다. container toolkit, DCGM, CUDA toolkit 은 삭제하지 않습니다.
삭제한 뒤 .run 설치가 실패하면 그 서버는 드라이버가 없는 상태가 됩니다.
y 가 아니면 위 서버는 삭제도 설치도 하지 않습니다.
위 1대의 rpm 드라이버를 삭제하고 설치할까요? (y/n):
```

`y` 가 아니면 그 서버들만 `rpm driver(not removed)` 로 fail 하고 나머지 서버는 설치합니다. `fail_list.retry` 로 다시 실행하면 다시 묻습니다.

### 삭제하는 것과 남기는 것

| 삭제 | 남김 |
|---|---|
| 드라이버 본체, `nvidia-driver-*`, `libnvidia-*`, `nvidia-modprobe`, `nvidia-persistenced`, `nvidia-settings`, `nvidia-xconfig`, `nvidia-libXNVCtrl*`, `xorg-x11-nvidia`, `nvidia-kmod-common` | `nvidia-container*`, `libnvidia-container*`, `nvidia-docker*` |
| fabricmanager(`nvidia-fabricmanager*`, `nvidia-fabric-manager*`, `cuda-drivers-fabricmanager*`) | `datacenter-gpu-manager*` (DCGM) |
| 드라이버 rpm 에 의존하는 NVIDIA 드라이버 패키지, `/usr/lib/nvidia/alternate-install-*` 파일 | CUDA toolkit(`cuda`, `cuda-<숫자>*`, `cuda-toolkit*`, `cuda-nvcc*`, `cuda-libraries*`, `cuda-devel*`, `cuda-runtime*`) |

- CUDA toolkit 등 남길 패키지가 드라이버 rpm 에 의존하면 의존 패키지는 지우지 않고 드라이버 패키지만 `--nodeps` 로 삭제합니다.
- `rpm -e` → `--nodeps` → `--nodeps --noscripts` 순서로 시도합니다. 드라이버 본체 패키지가 남으면 `rpm remove failed` 로 fail 하고 설치하지 않습니다. 삭제 결과를 받지 못하면 `rpm remove result unknown` 입니다.
- 파일 전송까지 성공한 뒤에 삭제합니다.

### 같은 버전이 rpm 으로 설치된 서버

요청 버전과 같은 드라이버가 rpm 으로 설치돼 있으면 항상 건너뛰고 rpm 도 삭제하지 않습니다. DCGM 복구도 하지 않습니다.

```
같은 버전이 rpm 으로 설치된 서버 1대는 건너뜁니다 (gpu09)
```

결과 표에는 `skip: 같은 버전 rpm 설치됨` 으로 표시합니다.

## 11. Fabric Manager 설치

### 대상

NVSwitch 장비이거나, 기존에 fabricmanager 가 있던 서버(이전 실행에서 rpm 을 삭제한 기록이 있는 서버 포함)입니다. 현황 표의 비고에 `fabricmanager 설치 대상` 이 표시됩니다.

### 파일 준비

`.run` 파일과 같은 디렉토리에 드라이버와 같은 버전의 rpm 을 둡니다.

```
nvidia-fabricmanager-<드라이버버전>-1.el8.x86_64.rpm    # RHEL8 / Rocky 8
nvidia-fabricmanager-<드라이버버전>-1.el9.x86_64.rpm    # RHEL9 / Rocky 9
```

`-1` 은 릴리스 번호라 다를 수 있습니다(여러 개면 가장 높은 것). 인터넷이 되는 PC 에서 받아 반입합니다.

FM rpm 대신 **드라이버 로컬 저장소 파일**을 그대로 두어도 됩니다. 관리 서버에서 `rpm2cpio`·`cpio` 로 FM rpm 만 꺼내 goscp 로 보냅니다(대상 서버에 저장소를 등록하지 않습니다).

```
nvidia-driver-local-repo-rhel8-<드라이버버전>-1.0-1.x86_64.rpm
```

서버 OS 와 같은 el 파일을 먼저 쓰고, 없으면 RHEL8·9 의 다른 쪽 파일을 씁니다.

- RHEL8: https://developer.download.nvidia.com/compute/cuda/repos/rhel8/x86_64/
- RHEL9: https://developer.download.nvidia.com/compute/cuda/repos/rhel9/x86_64/

scp 방식 서버(mount 방식이라도 파일을 읽지 못하는 서버 포함)에는 goscp 로 보내 설치한 뒤 지웁니다.

### 동작과 결과

드라이버 설치·확인 뒤 `/etc/yum.repos.d/rhel.repo` 를 잠시 `enabled=1` 로 바꿔 `dnf` 로 의존 패키지까지 설치하고 바로 `0` 으로 되돌립니다. 저장소를 쓸 수 없으면 `rpm -Uvh`(버전 낮추기 허용)로 설치합니다. 그 뒤 `nvidia-fabricmanager` 를 enable·restart 해 active 를 확인합니다. 이름이 다른 이전 FM 패키지는 먼저 삭제합니다.

| 결과 표의 결과 칸 | 뜻 |
|---|---|
| `ok (FM 설치)` | 설치하고 서비스가 active |
| `ok (FM 설치(NVSwitch 없음, 서비스 안 켬))` | 패키지만 설치 |
| `ok (FM 필요: nvidia-fabricmanager-580.196.11-1.el8.x86_64.rpm)` | 파일이 없어 드라이버만 설치 |
| `fail: fm install failed` | 드라이버는 설치됐고 FM 설치 실패. 이력에는 `성공(이후 단계 실패: fm install failed)` |

설치할 수 없는 서버는 설치 전에 미리 알려 줍니다.

```
[안내] Fabric Manager 를 설치할 수 없는 서버가 있습니다. 드라이버는 설치합니다. 필요한 rpm 은 /autofs/nvidia 에 넣으면 됩니다(-1 은 릴리스 번호라 다를 수 있음):
  FM 필요: nvidia-fabricmanager-580.196.11-1.el8.x86_64.rpm (gpu08)
```

**620 계열부터는** FM 이 `nvidia-fabricmanager-direct-<FM버전>-<릴리스>.x86_64.rpm`(예: `2.0.0.rel106-1`)이라 버전 번호가 드라이버와 다릅니다. 파일 이름으로 짝을 알 수 없으므로 같은 드라이버 버전의 `nvidia-driver-local-repo-rhel<8|9>-<드라이버버전>-*.rpm` 안에 든 것만 꺼내 씁니다(따로 둔 FM rpm 은 쓰지 않고, `-devel` 은 제외). 저장소 파일이 없으면 `FM 필요: nvidia-driver-local-repo-rhel9-620.70.10-1.0-1.x86_64.rpm (...)` 로 표시합니다. el8·el9 저장소 파일이 둘 다 있으면 서버 OS 에 맞는 것을 씁니다.

`-direct` 는 `libnvidia-fmdrv.so.1` 을 요구하지만 `.run` 드라이버는 rpm DB 에 등록되지 않습니다. 그래서 대상 서버에 이 라이브러리가 실제로 있으면(`ldconfig -p`) `rpm -Uvh --nodeps` 로 설치하고, 없으면 이전 FM 을 지우기 전에 `fm install failed`(`드라이버에 libnvidia-fmdrv.so.1 이 없어 ...`)로 멈춥니다.

### FM 만 다시 설치하려면

rpm 파일을 디렉토리에 넣고 다시 실행한 뒤, 재설치 질문에서 `s` 를 누르고 그 서버 번호를 고릅니다(같은 버전은 `a` 로는 건너뜁니다). 드라이버를 다시 설치한 뒤 FM 을 설치합니다.
