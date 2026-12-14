# gpu_install 계획서 — GPU 드라이버 + DCGM 설치·설정

작성일 2026-11-23 · 위치 `.claude/HPC/gpu_install/` · 상태: 인터뷰 완료, 구현 전

## 1. 목표

list에 적힌 GPU 서버들에 **지정한 NVIDIA 드라이버(.run)** 를 설치하고, 설치된 드라이버의 CUDA 버전(nvidia-smi 기준)에 맞는 **DCGM 4** 를 설치·활성화한다.
autofs가 마운트되는 서버와 마운트되지 않는 서버 모두 **같은 결과**(같은 드라이버 버전 + 버전에 맞는 DCGM + nvidia-dcgm 동작)가 되어야 한다.

## 2. 구성 (home-test 원칙: 실행 편의 bash + 실제 작업 Go)

| 파일 | 역할 |
|---|---|
| `gpu_install.sh` | 오케스트레이션만 담당. 맨 위에 빈 변수, 인자 처리, Go 바이너리 실행 |
| `main.go` 외 | 실제 작업: list 파싱, 질문, 병렬 처리, gossh 호출, scp, 판정, 결과·fail_list 작성 |
| `gpu_install_os8` | `CGO_ENABLED=0` 정적 빌드 바이너리 (폐쇄망용, 커밋 대상) |
| `test/` | 가짜 nvidia.run / nvidia-smi / DCGM rpm, VM 테스트 스크립트 |

원격 실행은 저장소의 `gossh`(`gossh -w hosts "cmd"`)를 서브프로세스로 호출한다. 파일 전송은 `goscp`(서버마다 단일 모드로 실행). 접속 계정은 **root** 이다.

### 2.1 bash 맨 위 변수

```bash
AUTOFS_PATH=""   # GPU 설치파일(.run)이 있는 autofs 디렉토리 (기본값)
MOUNT_USER=""    # 마운트 판정용 특정 계정 → 대상 서버에서 /user/${MOUNT_USER} 가 붙는지 확인
GOSSH=""         # gossh 경로 (비우면 PATH 에서 찾음)
GOSCP=""         # goscp 경로 (비우면 같은 폴더, 없으면 PATH 에서 찾음)
```

### 2.2 사용법

```bash
bash gpu_install.sh [list파일(기본 {user}.txt)] [autofs경로(기본 AUTOFS_PATH)] [-p 동시대수(기본 100)] [--skip-dcgm]
```

## 3. list 형식과 버전 결정

```
gpu01                 # 버전 없음 → 한 번 묻고 버전 없는 줄 전체에 적용
gpu02 570.172.08      # 이 호스트는 이 버전으로 설치
```
- 버전은 **드라이버 버전 문자열**이다. `<autofs경로>/NVIDIA-Linux-x86_64-<버전>.run` 파일에 연결한다.
- 버전 없는 줄이 하나라도 있으면 디렉토리의 `.run` 목록을 번호로 보여 주고 **한 번만** 묻는다. 고른 버전을 버전 없는 줄 전부에 적용한다.
- list에 적힌 버전의 .run 파일이 없으면 시작 전에 오류를 내고 멈춘다.

## 4. 실행 흐름 (호스트별, 최대 N대 동시)

0. **시작 경고 (빨간색)**: 대상 목록과 호스트별 요청 버전을 보여 주고 다음 문구를 띄운다.
   "작업 전, 실제로 작업 가능한 장비(서비스 중지·드레인 완료)가 맞는지 확인하세요."
   `y` 를 입력해야 진행한다.
1. **현황 수집 (gossh 1회)**: hostname, 현재 드라이버 버전(nvidia-smi), CUDA 버전, 마운트 여부, 사전점검 항목.
2. **마운트 판정**: root로 `timeout 10 ls /user/${MOUNT_USER}` 가 성공하고 `<autofs경로>/<run파일>` 을 읽을 수 있으면 **mount**, 아니면 **scp** 로 분류한다. 결과는 화면에 표시한다.
   - 현재 GPU 컴퓨트 모드와 `/etc/rc.local` 설정을 서버별로 비교해 보여 준다(바꾸지는 않는다).
3. **재설치 확인**: 이미 드라이버가 깔린 서버를 `hostname 현재버전 → 요청버전` 으로 출력한다.
   `a`(전체) / `s`(골라서) / `n`(건너뛰기) 중에서 고르게 한다. 현재 버전과 요청 버전이 같은 서버는 기본으로 건너뛴다.
   - 설치할 서버에 GPU 를 쓰는 프로세스가 있으면 강제 종료할지 한 번 묻는다. n 이면 그 서버는 fail 이다.
   - `--skip-dcgm` 이면 설치된 DCGM 을 삭제할지 한 번 묻는다(드라이버를 건너뛰는 서버 포함).
4. **사전점검**
   - GPU 존재: `lspci` 에 NVIDIA 장치가 없으면 건너뛰고 결과에 표시한다.
   - kernel-devel(현재 커널) / gcc: 없으면 fail로 처리하고 사유를 기록한다.
   - nouveau: 로드되어 있으면 **언로드**(`rmmod nouveau`)한 뒤 진행한다. 언로드에 실패하면 fail로 처리하고 사유를 기록한다.
   - fabricmanager: NVSwitch 장비이거나 nvidia-fabricmanager가 설치되어 있으면, 버전을 드라이버와 맞춰야 한다는 **경고**를 표시한다. 자동으로 설치하지는 않는다.
5. **드라이버 설치**
   - mount: `gossh` 로 `sh <autofs경로>/NVIDIA-Linux-x86_64-<ver>.run -s` 를 실행한다.
   - scp: 관리 서버가 autofs 경로에서 `.run` 을 `goscp` 로 대상의 `/tmp/gpu_install/` 에 보낸 뒤 `sh /tmp/gpu_install/<run> -s` 를 실행한다. 끝나면 파일을 지운다.
6. **실패하면 모듈 언로드 후 1회 재시도**: 서비스 `nvidia-dcgm`, `nvidia-persistenced`, `nvidia-fabricmanager` 를 중지한다.
   이어서 `rmmod nvidia_drm nvidia_modeset nvidia_uvm nvidia`(그리고 nouveau)를 실행한 뒤 재시도한다.
   다시 실패하면 `lsof /dev/nvidia*`(점유 프로세스)와 설치 로그(`/var/log/nvidia-installer.log` 끝부분)를 남기고 **fail_list** 로 보낸다. 프로세스는 질문에 y 로 답한 서버에서 설치 직전에만 종료한다.
   설치 결과를 모르거나(SSH 끊김 등) 제한시간(38분)을 넘기면 설치가 겹치지 않게 재시도하지 않는다.
7. **CUDA 판정**: 설치 후 `nvidia-smi` 의 `CUDA Version: X.Y` 에서 major 값을 읽는다.
   - 12 또는 13이면 DCGM 단계로 간다.
   - 그 밖의 값이면 **DCGM을 건너뛰고** 경고를 표시한다(드라이버는 성공으로 처리).
8. **DCGM 설치**
   - 패키지: `datacenter-gpu-manager-4-core`, `datacenter-gpu-manager-4-proprietary`, `datacenter-gpu-manager-4-cuda<N>`, `datacenter-gpu-manager-4-proprietary-cuda<N>`
   - **CUDA 버전이 바뀐 경우** (예: cuda12 → cuda13): 반대 버전의 `-cuda<M>`, `-proprietary-cuda<M>` 를 먼저 제거한 뒤 설치한다.
   - mount 서버: 대상의 `/etc/yum.repos.d/rhel.repo` 에서 `enabled=0` 을 `enabled=1` 로 바꾸고 `yum install`(실패하면 `dnf install`)을 실행한다. 끝나면 **원래 값(0)으로 복구**한다.
     - 복구는 대상 쪽 스크립트의 `trap` 으로 처리해서, 성공·실패·중단 어느 경우에도 0으로 돌아가게 한다.
     - repo가 켜지지 않아 설치가 실패하는 일은 없어야 한다. 설치 직전에 enabled=1 이 실제로 적용됐는지 다시 확인한다.
   - scp 서버: 대상 rhel.repo 의 `baseurl`(file:// 경로)을 읽는다. **관리 서버의 같은 경로**에서 필요한 DCGM rpm(최신 버전)을 찾아 `/tmp/gpu_install/` 로 scp한다. 4종을 보낸 뒤 대상에서 `rpm -U --test` 로 부족한 의존성(capability)을 얻고, 같은 경로의 repodata(`primary.xml.gz`)에서 제공 rpm(x86_64/noarch 중 최신)을 찾아 추가 scp, 부족분이 없어질 때까지 반복(최대 10회)한다. 실패 사유: repodata 없음 `dcgm no repodata`, 제공 rpm 없음 `dcgm dep not found(cap,...)`.
     이어서 `yum localinstall -y --disablerepo='*'`(실패하면 `dnf localinstall`)로 설치하고 rpm 파일을 지운다.
9. **서비스 기동과 판정**: `systemctl enable nvidia-dcgm` → `systemctl restart nvidia-dcgm` 을 실행한다.
   `is-active`, `is-enabled`, `dcgmi discovery -l` 이 모두 정상이고 GPU가 1개 이상 보여야 **DCGM 정상**으로 판정한다.
10. **rc.local 실행**: 드라이버·DCGM(또는 CUDA 12/13 외라 DCGM 건너뜀)까지 성공한 서버에서만 `/etc/rc.local` 을 실행한다.
   없으면 건너뛰고, 실행 권한이 없으면 `bash` 로 실행한다. 최대 10분. 종료코드가 0 이 아니면 `rc.local failed(rc=N)` 로 fail_list 에 남긴다.

## 5. 출력

- 최종 표: `HOST | 방식(mount/scp) | 이전버전 → 설치버전 | CUDA | DCGM 패키지 | dcgm(active/enabled/GPU수) | 결과`
- `fail_list`: `hostname 요청버전 사유` 형식. 사유 예: `module busy(retry failed)`, `no kernel-devel`, `dcgm inactive`
- `fail_list.retry`: `hostname 버전` 형식이라 그대로 list로 다시 쓸 수 있다.
- 실패한 호스트가 있으면 목록을 화면에도 출력하고, 종료 코드는 1로 한다.
- 로그: `logs/<날짜시각>/<host>.log` (호스트별 원격 출력 전체)

## 6. 인터뷰 결정 사항 요약

| 항목 | 결정 |
|---|---|
| 접속 계정 | root (root 가 autofs 경로를 그대로 읽을 수 있음) |
| 마운트 판정 | 자동 판정. root 에서 `/user/<MOUNT_USER>` 가 붙는지 확인 (su 로그인 불가) |
| 비마운트 DCGM | 대상 rhel.repo baseurl 경로 → 관리 서버의 같은 경로에서 rpm scp → localinstall |
| repo 복구 | 항상 0으로 되돌림(trap). 단, 이것 때문에 설치가 실패하면 안 됨 |
| 버전 | 드라이버 버전 문자열. 버전 없는 줄은 한 번 묻고 일괄 적용 |
| 재설치 | 전체/선택/건너뛰기. 같은 버전은 기본 건너뜀 |
| 실패 재시도 | 서비스 중지 + rmmod 후 1회. 시작 시 빨간 경고로 작업 가능 장비인지 확인 |
| CUDA 12/13 이외 | DCGM 건너뛰고 경고 |
| DCGM 판정 | active + enabled + dcgmi discovery |
| nouveau | 언로드 후 진행 (안 되면 fail) |
| rc.local | 설치 성공 서버에서만 실행. 없으면 건너뜀, +x 없으면 bash, 실패 시 fail_list |
| Go/bash | bash = 오케스트레이션, 질문·병렬·판정은 Go |
| user·이력 | nodeinfo 처럼 `info_mn.sh`/`info.sh` 로 user 를 번호로 고르고 `{user}.txt` 를 대상으로 읽음. 이력은 공용 `LOG/history.log` 에 서버별 한 줄(시각, user, 호스트, 이전 -> 요청 버전, 결과) |
| 병렬·인자 | 기본 100대(최대 450), list 는 첫 번째 인자(기본은 고른 user 의 `{user}.txt`). scp 전송은 goscp 크기별 기준으로 제한 |
| DCGM 건너뛰기 | `--skip-dcgm`. 설치된 DCGM 삭제는 한 번 묻고 전체 적용 |
| 취소 | Ctrl+C 세 번(간격 3초 이내). 두 번이면 5분 넘게 응답 없는 서버만 제외. gossh·goscp 는 별도 프로세스 그룹으로 실행해 첫 Ctrl+C 에 끊기지 않게 한다. 현황 수집도 서버마다 따로 실행한다 |
| GPU 사용 job | 한 번 묻고 y 면 설치 직전 TERM → KILL, n 이면 설치하지 않고 fail |

## 7. 가정 (구현 중 확인 필요)

1. **설치 대상 서버는 모두 폐쇄망(인터넷/https 불가)** 이다. 모든 파일(.run, DCGM rpm, Go 바이너리)은 관리 서버·autofs 경로에서만 가져오며 외부 다운로드는 하지 않는다. Go 바이너리는 정적 빌드(`CGO_ENABLED=0`, vendor 없이 사전 빌드 커밋)로 배포한다.
   rhel.repo 의 baseurl 은 `file://` 경로이고, 관리 서버에서도 같은 경로로 읽을 수 있다. 그 밖의 형식이면 오류 메시지만 표시한다.
2. DCGM rpm 은 추가 의존성 없이 localinstall 된다. 의존성이 필요하면 그 rpm 도 같은 경로에서 함께 보낸다(테스트에서 확인).
3. 대상 OS 는 RHEL/Rocky 8 이상(dnf)이다. DCGM 은 RHEL7 에도 설치한다(12.8).
4. 드라이버를 바꾼 뒤 재부팅은 하지 않는다. 모듈 교체만으로 nvidia-smi 가 새 버전을 보고해야 한다.

## 8. 테스트 (home-test VM 환경)

| VM | 역할 |
|---|---|
| 192.168.0.58 | 관리 서버 + Go 빌드 + NFS 서버(설치파일 디렉토리, DCGM rpm repo) |
| 192.168.0.70 | **마운트 서버**: autofs 로 `/user/<MOUNT_USER>` 와 설치파일 경로가 마운트됨 |
| 192.168.0.60 | **비마운트 서버**: autofs 없음 → scp 경로 |

VM 에는 GPU 가 없으므로 `test/fake/` 의 가짜 도구를 테스트 VM 에서만 PATH 앞에 둔다.
- `NVIDIA-Linux-x86_64-<ver>.run`(가짜): `-s` 로 실행하면 `/var/lib/fakegpu/version` 에 버전을 기록한다. 버전별 CUDA 값은 예를 들어 550.x→12, 580.x→13, 470.x→11 로 정한다.
  `/var/lib/fakegpu/busy` 가 있으면 "module in use" 로 실패한다. `busy_once` 모드는 언로드 후 성공하고, `busy_always` 모드는 계속 실패한다.
- `nvidia-smi`, `lspci`, `rmmod`, `lsmod`(가짜): 위 상태 파일을 기준으로 동작한다.
- 가짜 DCGM rpm 6종(`rpmbuild`): `nvidia-dcgm.service`(sleep 방식) 와 가짜 `dcgmi` 를 포함한다. createrepo 로 만든 repo 를 rhel.repo(enabled=0)로 등록한다.

| # | 시나리오 | 기대 결과 |
|---|---|---|
| T1 | 70(mount)·60(scp) 모두 `hostname` 만 → 버전 한 번 질문(550) | 둘 다 550 / CUDA12 / dcgm cuda12 active, 70 의 rhel.repo enabled=0 복귀 |
| T2 | `hostname 580.x` 로 재설치 | 재설치 확인 목록 출력 → 둘 다 580 / cuda13, cuda12 패키지 제거됨 |
| T3 | 호스트별 다른 버전 | 각자 요청한 버전으로 설치 |
| T4 | busy_once | 언로드 후 재시도로 성공 |
| T5 | busy_always | fail_list 와 fail_list.retry 생성, 종료 코드 1 |
| T6 | 470.x(CUDA11) | 드라이버만 설치, DCGM 건너뜀 경고 |
| T7 | DCGM 설치 중 중단(Ctrl-C) / dnf 실패 | rhel.repo enabled=0 복구 확인 |
| T8 | kernel-devel 없음 / nouveau 로드 상태 / GPU 없음 | 각각 fail 사유 / 언로드 후 진행 / 건너뜀 |
| T9 | 같은 버전 재요청 | 기본 건너뜀 |
| T10 | 인자로 다른 autofs 경로 지정 | 그 경로의 .run 사용 |

Go 단위 테스트: list 파싱, 버전과 파일 연결, nvidia-smi·dcgmi 출력 파싱, fail_list 형식, 결과 표 golden 비교.

**완성 조건**: T1–T10 통과. 70 과 60 의 최종 상태(드라이버 버전, DCGM 패키지, nvidia-dcgm 상태, rhel.repo=0)가 같을 것. 실제 GPU 서버 1대에서 확인하는 것은 사용자가 별도로 수행한다.

## 9. 작업 순서

1. Go 뼈대: 인자·list 파싱, 버전 질문 → 단위 테스트
2. gossh 를 이용한 현황 수집, 마운트 판정, 재설치 확인
3. 드라이버 설치(mount/scp), 언로드 후 재시도, fail_list
4. DCGM(repo 토글과 trap / localinstall, cuda 교체, 판정)
5. bash 래퍼, os8 바이너리 빌드, README
6. VM 환경 구성(NFS/autofs, 가짜 도구, 가짜 rpm repo) → T1–T10

## 10. 예정 작업: rpm 으로 설치된 드라이버 안내 (§12 로 대체)

> **§12 로 대체됨 (2026-12-10).** 아래는 이전 기록이다.

> **상태: 자료를 기다리는 중.** 2026-11-30 에 요청을 받아 기록만 했다. 실제 rpm 설치 서버의 패키지 이름을 확인한 뒤 구현한다.

**요구사항**: 현재 드라이버가 `.run` 이 아니라 rpm 으로 설치된 서버이면 메시지를 출력한다.

**지금 동작** (최신 nvidia-installer 소스와 535.129.03·550.54.14·570.86.16·580.95.05 의 `misc.c` 를 확인함. 실제 rpm 설치 서버에서는 시험하지 않음)

- 도구는 rpm 드라이버를 확인하거나 삭제하지 않고 `.run -s` 를 실행한다.
- 대상에 `/usr/lib/nvidia/alternate-install-present` 가 있으면 설치 프로그램의 기본 선택이 중단이라 `-s` 설치가 실패한다. 모듈을 내리고 재시도해도 같다.
- 이 파일이 없으면 이 검사로는 막히지 않아 rpm 을 남긴 채 설치될 수 있다(`alternate-install-available` 만 있을 때도 기본 선택은 계속). 이때는 재부팅 뒤 이전 rpm 모듈이 로드되어 라이브러리와 버전이 달라지거나, 나중에 rpm 을 업데이트·삭제할 때 `.run` 이 설치한 파일이 바뀔 수 있다.
- 요청 버전과 같은 버전이 rpm 으로 설치돼 있으면 기본으로 건너뛰므로 rpm 설치가 그대로 남는다.

**구현 전에 받을 자료** (rpm 설치 서버 1대, 조회만 함)

```bash
rpm -qa | grep -iE 'nvidia|cuda-drivers' | sort
ls -l /usr/lib/nvidia/alternate-install-* 2>/dev/null
```

**구현할 범위**: 현황 수집에서 rpm 드라이버를 찾아 서버별 패키지 목록과 함께 메시지를 출력한다. 요청 버전과 같은 서버에도 표시한다.
`nvidia-container-toolkit`, `nvidia-fabricmanager`, DCGM 은 드라이버 rpm 으로 보지 않는다.

**아직 정하지 않은 것** (구현 전에 확인)

- 메시지만 보여 주고 계속 설치할지, 그 서버를 설치에서 뺄지
- rpm 삭제 기능을 넣을지. 넣는다면 한 번 묻고, `rpm -e --test` 를 통과한 경우에만 삭제한다. 삭제한 뒤 설치에 실패하면 드라이버가 없는 상태가 될 수 있다.
- `--no-check-for-alternate-installs` 로 검사만 끄는 방법은 rpm 이 그대로 남으므로 쓰지 않는다.

## 11. 예정 작업: 드라이버 보안 취약점 경고 (구현됨, 2026-12-10)

### 11.1 근거 (NVIDIA 보안 공지)

| 브랜치 | 이 버전 이상이면 조치됨 | 브랜치 구분 · 지원 종료 |
|---|---|---|
| R580 | 580.196.11 | 장기 지원(LTS) · 2028-06 |
| R595 | 595.112.13 | 프로덕션 · 2027-03 |
| R620 | 620.70.10 | 장기 지원(LTS) · 2029-09 |

- 12월 공지(2026-12-07, CVE-2026-65152, 8.8): https://github.com/NVIDIA/product-security/blob/main/2026/5950/5950.md
- 9월 공지(580.178.04 / 595.91.07): https://github.com/NVIDIA/product-security/blob/main/2026/5861/5861.md — 12월 기준으로 대체
- 580.178.05, 595.91.04 는 하이퍼바이저용 vGPU Manager 버전이라 기준에 넣지 않는다.
- R620 의 620.70.10 은 데이터센터 GPU 기준이다 (RTX/Quadro 는 620.73.04).
- 580 / 595 는 커널 4.15 이상이 필요해 RHEL7(커널 3.10)에는 설치할 수 없다. RHEL7 은 RHEL8 이상으로 올려야 조치된다.

### 11.2 결정 사항 (인터뷰)

| 항목 | 결정 |
|---|---|
| 기준 | 12월 공지 |
| 기준 미만을 설치할 때 | 빨간 경고 후 y 를 입력해야 계속 |
| RHEL7 | 안내만 표시하고 설치는 시도 |
| 기준 관리 | gpu_install.sh 맨 위 변수. 폐쇄망이므로 공지 내용을 사람이 옮겨 적는다(자동 조회 없음) |

### 11.3 gpu_install.sh 변수

```bash
# NVIDIA 보안 공지의 "Updated Version" (Linux, Tesla). 새 공지가 나오면 여기만 고친다.
# 2026-12 공지: https://github.com/NVIDIA/product-security/blob/main/2026/5950/5950.md
SECURITY_FIXED="580.196.11 595.112.13 620.70.10"
SECURITY_NOTE="2026-12 NVIDIA 보안 공지 (CVE-2026-65152)"
```

### 11.4 판정 규칙

| 설치하려는 버전 | 판정 | 예 |
|---|---|---|
| 목록에 있는 브랜치, 기준 이상 | 조치됨 | 580.196.11, 595.112.13 |
| 목록에 있는 브랜치, 기준 미만 | 취약 | 580.178.04, 595.91.07 |
| 목록에 없고 가장 높은 브랜치보다 낮음 | 취약 (이 브랜치는 수정 버전 없음) | 535.x, 570.x, 610.x, 615.x |
| 가장 높은 브랜치보다 높음 | 확인 필요 (표시만, y 를 묻지 않음) | 625.x |

- 버전은 점으로 나눈 숫자로 비교한다.
- SECURITY_FIXED 가 비어 있으면 판정하지 않는다. 형식이 틀리면 설치 전에 오류로 끝낸다.

### 11.5 화면

버전 선택:

```
버전이 없는 호스트에 적용할 드라이버를 고르세요:
  1) 570.172.08   [취약 - 이 브랜치는 수정 버전 없음]
  2) 580.178.04   [취약 - 580.196.11 이상 필요]
  3) 580.196.11   [조치됨]
```

설치 직전(재설치 선택 뒤, GPU job 질문 앞). 건너뛰는 서버는 빼고 실제 설치 대상만 보여 준다. list 파일에 버전을 적은 서버도 포함한다.

```
[보안 경고] 2026-12 NVIDIA 보안 공지 (CVE-2026-65152) 에 조치되지 않는 버전입니다.
  580.178.04 : 3대 (gpu01 gpu02 gpu03)
조치 버전: 580.196.11 / 595.112.13 / 620.70.10 이상
그래도 설치할까요? (y/n):
```

y 가 아니면 아무것도 설치하지 않고 끝낸다.

RHEL7 서버가 있으면 같은 자리에 안내를 낸다(질문 없음).

```
[안내] RHEL7 서버 2대 (gpu07 gpu08): 조치 버전(580 이상)은 RHEL7 에 설치할 수 없습니다.
       RHEL8 이상으로 업그레이드해야 합니다.
```

### 11.6 수정 파일

| 파일 | 내용 |
|---|---|
| gpu_install.sh | 변수 2개 추가, Go 에 옵션으로 전달 |
| config.go | -security-fixed, -security-note |
| security.go (신규) | 판정, 경고, 확인 질문 |
| version.go | 버전 목록에 판정 표시 |
| survey.go | 현황 수집에 OS 메이저 버전 추가 |
| main.go | 설치 직전 단계 추가 |
| help.go, README.md, security_test.go | 설명과 테스트 |

### 11.7 완료 조건

1. 판정 표의 예시가 테스트에서 모두 같은 결과를 낸다.
2. 취약 버전에서 n 을 입력하면 설치 명령이 하나도 실행되지 않는다.
3. 조치 버전만 설치하면 추가 질문이 없다.
4. RHEL7 서버에는 안내가 나오고 설치는 시도된다.
5. go vet, go test 통과. gpu_install_os8 빌드 후 gpu_install.sh 와 함께 배포.

### 11.8 현장에서 준비할 것

- 조치 버전 .run 파일 반입 (580.196.11 또는 595.112.13 이상).
- DCGM 저장소의 DCGM 이 4.3 이상인지 확인 (위 드라이버의 요구 사항).

### 11.9 주의

- RHEL7 에 580 이상을 요청하면 설치는 실패하는데, 그 전에 GPU job 종료(승인한 경우)와 --skip-dcgm 의 DCGM 삭제는 실행될 수 있다.

## 12. rpm 드라이버 삭제 후 .run 설치, Fabric Manager 설치 (구현됨, 2026-12-10)

§10 을 대체한다.

### 12.1 결정 사항 (인터뷰)

| 항목 | 결정 |
|---|---|
| rpm 드라이버 발견 | 서버·패키지 목록을 보여 주고 y 를 받으면 삭제. y 가 아니면 그 서버들만 빼고 나머지는 설치 |
| 삭제 범위 | 드라이버 rpm + fabricmanager rpm. container-toolkit, DCGM, CUDA toolkit(nvcc)은 대상이 아님 |
| 의존성 | 의존하는 패키지도 함께 삭제. 그 안에 CUDA toolkit 이 있으면 경고하고, 대상 패키지만 rpm -e --nodeps 로 삭제. 의존성 때문에 삭제가 실패하는 경우가 없어야 한다 |
| 같은 버전이 rpm 으로 설치됨 | 항상 건너뜀(재설치 목록에 넣지 않음) |
| fabricmanager 삭제 | 안내 메시지 출력 |
| FM 설치 대상 | NVSwitch 장비이거나 기존에 fabricmanager 가 있던 서버. 드라이버 설치 뒤 같은 버전 설치 |
| FM 파일 | .run 파일과 같은 폴더의 nvidia-fabricmanager-<드라이버버전>-<릴리스>.el<8|9|10>.x86_64.rpm |

### 12.2 판정

- **rpm 드라이버가 있는 서버**: 드라이버 본체 패키지가 하나라도 설치되어 있을 때. 본체 = nvidia-driver, kmod-nvidia*, dkms-nvidia*, akmod-nvidia*, nvidia-kmod*, xorg-x11-drv-nvidia*, cuda-drivers(-<버전>), nvidia-open*, nvidia-driver-latest*
- **함께 지우는 패키지**: 본체 + nvidia-driver-*, libnvidia-*(libnvidia-container* 제외), nvidia-kmod-common, nvidia-modprobe, nvidia-persistenced, nvidia-settings, nvidia-xconfig, nvidia-libXNVCtrl*, xorg-x11-nvidia, fabricmanager
- **fabricmanager**: nvidia-fabricmanager*, nvidia-fabric-manager*, cuda-drivers-fabricmanager*
- **남기는 것**: nvidia-container*, libnvidia-container*, nvidia-docker*, datacenter-gpu-manager*(직접 대상은 아님)
- **CUDA toolkit**: cuda, cuda-<숫자>*, cuda-toolkit*, cuda-nvcc*, cuda-libraries*, cuda-devel*, cuda-runtime* (cuda-drivers* 는 제외)

### 12.3 흐름

1. 현황 수집에서 rpm 패키지 목록, OS 메이저, NVSwitch, fabricmanager 를 모은다.
2. 재설치 선택 → 보안 경고 → **rpm 삭제 확인(신규)** → GPU job 질문.
   확인 화면: 서버별 삭제할 패키지, fabricmanager 삭제 안내, CUDA toolkit 경고.
3. 서버별 설치: 사전 점검 → .run(과 FM rpm) 전송 → GPU job 종료 → **rpm 삭제** → .run 설치 → 확인 → **FM 설치** → DCGM → rc.local.
   - 파일 전송까지 성공한 뒤에 삭제한다.
   - 삭제 순서: rpm -e (의존 포함) → 실패하면 --nodeps → 그래도 실패하면 --nodeps --noscripts. 삭제 뒤 본체 패키지가 남아 있으면 그 서버는 실패.
   - 삭제 후 /usr/lib/nvidia/alternate-install-* 를 지운다.
4. FM 설치: rpm -Uvh (버전 낮추기 허용) → 이름이 다른 이전 FM 패키지는 먼저 삭제 → systemctl enable, restart → active 확인.
   - 맞는 rpm 파일이 없으면 드라이버는 설치하고 결과에 "FM 필요"(받을 파일 이름 포함)를 표시한다.
   - FM 설치 실패는 드라이버 성공, 이후 단계 실패로 기록한다.

### 12.4 완료 조건

1. n 을 입력하면 rpm 서버에는 삭제·설치 명령이 실행되지 않고 나머지는 설치된다.
2. 같은 버전의 rpm 서버는 삭제되지 않는다.
3. 의존 패키지가 있어도 삭제된다. CUDA toolkit 은 남고 경고가 나온다. (VM 에서 시험용 rpm 으로 확인)
4. NVSwitch/기존 FM 서버에 같은 버전의 FM 이 설치되고, 파일이 없으면 안내가 나온다.
5. rpm 이 없는 서버의 동작은 바뀌지 않는다.
6. go vet, go test 통과.

### 12.5 주의

- 삭제한 뒤 .run 설치가 실패하면 그 서버는 드라이버가 없는 상태가 된다.
- 실제 rpm 설치 서버의 패키지 목록은 확인하지 못했다. 현장에서 한 대로 먼저 시험한다.
- 620 계열의 fabricmanager 는 드라이버와 버전 번호가 다르다(12.7).

### 12.6 추가: 드라이버 로컬 저장소 파일 지원

- FM rpm 이 없으면 .run 폴더의 nvidia-driver-local-repo-rhel<8|9>-<버전>-*.x86_64.rpm 에서 관리 서버가 FM rpm 을 꺼내 scp 로 보낸다(580.196.11 rhel8 파일로 구성 확인).
- 서버 OS 와 같은 el 파일 우선, 없으면 el8/el9 의 다른 쪽.
- FM 설치 동안만 rhel.repo 를 enabled=1 로 바꿔 dnf 설치, 실패하거나 저장소가 없으면 rpm -Uvh.

### 12.7 추가: 620 계열 Fabric Manager (nvidia-fabricmanager-direct)

- 현장 확인(620.70.10 저장소 rpm): FM 은 `nvidia-fabricmanager-direct-2.0.0.rel106-1.x86_64.rpm`(el 표기 없음), `-direct-devel` 도 함께 들어 있다. 서비스 이름은 `nvidia-fabricmanager.service` 그대로. requires 에 `libnvidia-fmdrv.so.1()(64bit)`.
- 파일 이름으로 드라이버 짝을 알 수 없으므로 같은 드라이버 버전의 로컬 저장소 rpm 안에 든 것만 쓴다. 따로 둔 FM rpm 은 쓰지 않는다. 저장소 rpm 선택(서버 OS 우선, 없으면 el8/el9 다른 쪽)은 12.6 과 같다.
- 저장소 rpm 에서 `nvidia-fabricmanager-direct-<숫자>...x86_64.rpm` 만 꺼낸다(-devel 제외). 여러 개면 고르지 않고 fail.
- .run 드라이버는 rpm DB 에 없어 rpm -Uvh 가 의존성으로 거부된다. 대상 서버 `ldconfig -p` 에 libnvidia-fmdrv.so.1 이 있으면 --nodeps 로 설치, 없으면 이전 FM 을 지우기 전에 fail.
- 이름이 다른 이전 FM 패키지(nvidia-fabricmanager, -devel 등)는 기존 규칙대로 삭제·기록한다(인터뷰 결정).
- 미확인: 620 .run 이 libnvidia-fmdrv.so.1 을 설치하는지. 현장 한 대로 먼저 시험한다.

### 12.8 추가: RHEL7 DCGM 설치 (yum 우선)

- RHEL7 전용 드라이버가 아직 따로 있어 RHEL7 에도 DCGM 을 설치한다. RHEL7 은 dnf 가 없고, RHEL8 이상은 yum 이 dnf 링크다.
- DCGM 의 install / localinstall / 반대 CUDA remove 는 yum 으로 먼저 하고, 실패하면(또는 yum 이 없으면) 같은 인자로 dnf 를 한 번 더 한다(인터뷰 결정).
- RHEL8 에서 yum(=dnf) 이 실패하면 같은 작업을 한 번 더 하므로 실패 시간이 늘 수 있다.
- Fabric Manager 설치(fmRepoInstall)는 바꾸지 않았다(dnf, 실패하면 rpm -Uvh).

## 13. 오래된 RHEL 마이너 버전에서 최신 드라이버 설치 (미구현, 메모만, 2026-12-11)

현장 관찰만 적어 둔다. 아직 코드는 바꾸지 않았다.

- RHEL 8.3 서버에 580.196.11 을 설치할 때, 설치 화면에서 커널 모듈 종류를 **NVIDIA Proprietary** 로 골라야 설치가 되는 것으로 보였다(기본은 open 모듈).
- 같은 화면에서 **DKMS 등록**도 물었다(기본 커서가 yes). 함께 필요해 보인다.
- 위 선택으로 시도하던 중 **서버가 꺼졌다. 원인은 모른다.** 커널 패닉·하드웨어·전원 문제와 구분하지 못했다.
- 할 일 후보:
  - 마이너 버전이 너무 오래된 서버(기준 버전은 미정, 예: 8.3)는 .run 을 proprietary 모듈로 설치한다. 후보 옵션은 `--kernel-module-type=proprietary`(미확인, 대상 .run 의 `--advanced-options` 로 이름 확인).
  - DKMS 는 `--dkms` 옵션 후보. dkms 패키지가 대상 서버에 있어야 하고, 폐쇄망이라 저장소에 있는지부터 확인한다.
  - 서버가 꺼진 원인부터 확인한다: 재부팅 뒤 `journalctl -b -1 -k`, `/var/crash`, BMC(SEL) 로그.
  - 실제 서버 한 대로 먼저 시험한 뒤 기준 버전과 옵션을 정한다.
- 같은 날 DCGM 설치 실패는 대상 서버의 yum 저장소가 오래돼서였다. 도구 문제가 아니라 무시한다.
