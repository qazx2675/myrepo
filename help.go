package main

// helpText 는 `bash gpu_install.sh -h` (또는 gpu_install_os8 -h) 가 출력하는 사용법이다.
const helpText = `gpu_install - 여러 GPU 서버에 NVIDIA 드라이버(.run)와 CUDA 에 맞는 DCGM 4 를 한 번에 설치합니다 (gossh/scp, 폐쇄망용)

사용법: bash gpu_install.sh [list파일] [autofs경로] [-p 동시대수] [--skip-dcgm]
  예) bash gpu_install.sh                                  (번호로 고른 user 의 {user}.txt 와 AUTOFS_PATH 사용)
  예) bash gpu_install.sh list2                            ({user}.txt 대신 list2 사용, 경로는 AUTOFS_PATH)
  예) bash gpu_install.sh list2 /autofs/nvidia -p 5        (list·경로·동시 대수 지정)
  예) bash gpu_install.sh list2 --skip-dcgm                (DCGM 은 설치하지 않음)
  예) bash gpu_install.sh fail_list.retry                  (실패한 호스트만 다시)

[준비]
  1. gpu_install.sh, gpu_install_os8, goscp 를 같은 폴더에 두고 관리 서버에서 root 로 실행합니다.
  2. gpu_install.sh 맨 위 변수를 채웁니다.
       USER_ROUTE   user 메뉴 스크립트(info_mn.sh, info.sh)가 있는 디렉토리 (01.AWX_nodeinfo 의 user_route 와 같은 값)
       AUTOFS_PATH  .run 파일이 있는 autofs 디렉토리 (인자로 주면 인자가 우선)
       MOUNT_USER   마운트 판정 계정. 대상에서 /user/<계정> 이 붙으면 mount 방식, 아니면 scp 방식 (비우면 전부 scp)
       GOSSH        gossh 경로 (비우면 PATH 에서 찾음)
       GOSCP        goscp 경로 (비우면 같은 폴더, 없으면 PATH 에서 찾음)
  3. 설치 파일 이름은 <autofs경로>/NVIDIA-Linux-x86_64-<버전>.run 이어야 합니다.
     NVSwitch/fabricmanager 서버가 있으면 Fabric Manager rpm 도 같은 폴더에 둡니다 (아래 [Fabric Manager]).
  4. 대상 서버: 관리 서버에서 root 로 키 접속, 현재 커널의 kernel-devel 과 gcc,
     DCGM rpm 이 있는 /etc/yum.repos.d/rhel.repo (baseurl=file://..., enabled=0)

[user 선택]  실행하면 info_mn.sh 메뉴를 보여 주고 번호를 받아 info.sh <번호> 로 user 를 정합니다.
    대상은 gpu_install.sh 와 같은 폴더의 {user}.txt 에서 읽습니다 (미리 만들어 두세요).
    list파일을 직접 주면 {user}.txt 대신 그 파일을 읽습니다. 이때도 이력에 남길 user 는 고릅니다.

[{user}.txt, list 파일]  한 줄에 '호스트 [드라이버버전]', # 뒤는 주석
    gpu01                 버전 없음 → 실행할 때 .run 목록을 보여 주고 한 번만 묻고, 버전 없는 줄 전체에 적용
    gpu02 570.172.08      이 호스트는 이 버전으로 설치

[옵션]
  list파일     설치 대상 목록 (기본 {user}.txt)
  autofs경로   .run 파일 디렉토리 (기본 AUTOFS_PATH)
  -p <N>       동시 처리 대수 (기본 100, 최대 450). scp 전송만 goscp 기준으로 따로 제한
               (1MB 미만 200대, 50MB 미만 50대, 500MB 미만 10대, 500MB 이상 3대)
  --skip-dcgm  DCGM 을 설치하지 않음. 설치된 DCGM 이 있으면 삭제할지 한 번 묻고, y 면 드라이버를
               건너뛰는 서버도 포함해 드라이버 설치 전에 삭제. n 이면 그대로 둠
  -h           이 도움말

[진행 순서]  묻는 곳은 2·4 입니다 (버전 없는 줄이 있으면 1 에서도 묻고, 취약 버전, rpm 으로 설치된 드라이버,
             --skip-dcgm 이면 4 다음에 더 물음. GPU 사용 프로세스가 있는 서버는 다른 서버가 끝난 뒤에 물음)
  1. 버전 확인     버전 없는 줄은 한 번 질문, list 의 버전마다 .run 파일이 있는지 확인
  2. 시작 경고     빨간 경고와 대상 목록을 보여 주고 y 를 입력해야 진행 (작업 가능한 장비인지 확인)
  3. 현황 수집     gossh 로 hostname, 현재 드라이버·CUDA, GPU, kernel-devel·gcc, nouveau, 마운트, DCGM 상태 조사
     컴퓨트 모드   현재 GPU 컴퓨트 모드와 /etc/rc.local 의 설정(nvidia-smi -c)을 서버별로 비교해
                   같음(정상) / 매치 안 됨 으로 표시 (보여 주기만 함). -c 3 || -c 1 은 현재 3 이면 정상
  4. 재설치 확인   요청 버전과 같은 드라이버가 rpm 으로 설치된 서버는 항상 건너뜀. 그 밖의 이미 설치된 서버를 'hostname 현재버전 → 요청버전' 으로 보여 주고
                   a(전체 재설치) / s(골라서) / n(건너뜀). 같은 버전은 기본 건너뜀(DCGM 이 비정상이면 DCGM 만 복구)
                   같은 버전은 노란색으로 위에, 버전이 바뀌는 서버는 아래에 표시
     보안 경고     취약 버전이 있으면 y/n 을 한 번 묻습니다 (아래 [드라이버 보안 경고])
     FM 안내       Fabric Manager 를 설치할 수 없는 서버(rpm 파일 없음)를 알려 줌 (질문 없음)
     rpm 삭제 확인 드라이버를 설치할 서버에 rpm 드라이버가 있으면 삭제할 패키지를 보여 주고 y/n (아래 [rpm 으로 설치된 드라이버])
     job 종료 확인 설치할 서버에 GPU(/dev/nvidia*, /dev/dri)를 쓰는 프로세스가 있으면 목록을 보여 주고 한 번 질문
                   y: 설치 직전에 다시 찾아 종료(TERM, 10초 뒤에도 남으면 KILL)하고 바로 모듈을 내림.
                      모듈이 남으면 점유 증거를 로그에 남기고 30초 간격으로 최대 약 5분간 반복, 끝까지 남으면 설치 안 함(fail).
                      되살리는 서비스·컨테이너도 잠시 멈추고, 워커를 다시 띄우는 부모(torchrun·작업 스크립트 등)도 종료
                      (접속한 대화형 셸·스케줄러·컨테이너 런타임은 그대로, D 상태 프로세스는 재부팅해야 함)
                   n: 그 서버는 설치 안 함(fail)
  5. 드라이버 설치 mount: 대상에서 sh <autofs경로>/<run> -s
                   scp  : .run 을 goscp 로 대상 /tmp/gpu_install 에 보내 실행 후 삭제
                   rpm 삭제를 y 로 답한 서버는 파일 준비와 GPU job 종료 뒤, .run 실행 직전에 rpm 을 삭제
                   실패하면 nvidia-dcgm·persistenced·fabricmanager 중지, nvidia 모듈 rmmod 후 1회 재시도
                   (GPU 를 쓰는 프로세스도 다시 종료). 멈춘 서비스·컨테이너는 끝나면 다시 켬
                   (결과를 모르거나 38분을 넘기면 설치가 겹치지 않게 재시도하지 않고 fail)
     FM 설치       Fabric Manager 대상 서버는 드라이버 설치·확인 뒤 같은 버전의 fabricmanager 를 설치
  6. DCGM 설치     nvidia-smi 의 CUDA 12/13 에 맞는 datacenter-gpu-manager-4 패키지 4종 (cuda12↔13 바뀌면 교체)
                   mount: rhel.repo 를 설치하는 동안만 enabled=1 (성공·실패·중단 모두 0 으로 복구)
                   scp  : rhel.repo baseurl 과 같은 관리 서버 경로에서 rpm 과 부족한 의존성 rpm 을 보내 설치
                   CUDA 가 12/13 이 아니면 DCGM 은 건너뜀. 끝나면 nvidia-dcgm enable·start, dcgmi 로 GPU 확인
  7. rc.local      드라이버·DCGM 까지 성공한 서버에서 /etc/rc.local 실행 (없으면 건너뜀, 실행 권한 없으면 bash 로,
                   최대 10분. 실패하면 'rc.local failed(rc=N)' 로 fail)
  8. 결과 출력     HOST | 방식 | 이전→설치버전 | CUDA | DCGM | dcgm상태 | 결과

[드라이버 보안 경고]  gpu_install.sh 상단 SECURITY_FIXED 의 NVIDIA 보안 공지 조치 버전으로 설치 버전을 판정합니다
  버전 메뉴 표시 (버전 없는 줄에 적용할 버전을 고를 때):
    [조치됨]                             조치 버전 이상
    [취약 - 595.112.13 이상 필요]         같은 브랜치의 조치 버전보다 낮음
    [취약 - 이 브랜치는 수정 버전 없음]   조치 목록에 같은 브랜치가 없음
    [확인 필요]                          조치 목록의 최신 브랜치보다 새 버전 (판정 못 함, 경고 없이 진행)
  설치 전 확인 (재설치 확인 다음): 설치할 서버 중 취약 버전이 있으면 빨간 경고와 대상 호스트를 보여 주고
    '그래도 설치할까요? (y/n)' 를 한 번 묻습니다. y 가 아니면 전체 작업을 취소합니다.
  RHEL7 서버는 조치 버전을 설치할 수 없어 RHEL8 이상 업그레이드 안내만 합니다. 설치는 그대로 시도합니다.
  새 공지가 나오면 gpu_install.sh 의 SECURITY_FIXED, SECURITY_NOTE 만 고칩니다. SECURITY_FIXED 를 비우면 판정하지 않습니다.

[rpm 으로 설치된 드라이버]  nvidia-uninstall 이 없는 rpm 설치 서버는 rpm 을 삭제한 뒤 .run 으로 설치합니다
  대상: 드라이버 본체 rpm(nvidia-driver, kmod-nvidia*, dkms-nvidia*, akmod-nvidia*, nvidia-kmod*, xorg-x11-drv-nvidia*,
        cuda-drivers, nvidia-open* 등)이 하나라도 있고, 이번에 드라이버를 설치할 GPU 서버
  확인: 서버별 삭제할 패키지를 보여 주고 '위 N대의 rpm 드라이버를 삭제하고 설치할까요? (y/n)' 를 한 번 묻습니다.
        y 가 아니면 그 서버들만 삭제도 설치도 하지 않고 fail 'rpm driver(not removed)'. 나머지 서버는 계속 설치합니다.
  삭제: 드라이버 rpm(libnvidia-*, nvidia-persistenced, nvidia-settings 등 포함)과 fabricmanager rpm,
        드라이버 rpm 에 의존하는 NVIDIA 드라이버 패키지, /usr/lib/nvidia/alternate-install-* 파일
  남김: nvidia-container-toolkit 등 container 패키지, DCGM, CUDA toolkit(cuda, cuda-toolkit* 등)
        CUDA toolkit 이 있으면 경고합니다. 남길 패키지가 드라이버 rpm 에 의존하면 드라이버 패키지만 --nodeps 로 삭제합니다.
  fabricmanager 를 삭제할 때는 대상 서버의 /var/lib/gpu_install/fabricmanager_removed 에 목록을 남깁니다.
  삭제 실패: 'rpm remove failed' 로 fail 하고 설치하지 않습니다. 삭제 결과를 받지 못하면 'rpm remove result unknown'.
  같은 버전이 rpm 으로 설치된 서버는 항상 건너뜁니다 (결과 'skip: 같은 버전 rpm 설치됨', DCGM 복구도 하지 않음).
  주의: 삭제한 뒤 .run 설치가 실패하면 그 서버는 드라이버가 없는 상태가 됩니다. 한 대로 먼저 시험하세요.

[Fabric Manager]  NVSwitch 장비이거나 기존에 fabricmanager 가 있던 서버에 드라이버와 같은 버전을 설치합니다
  파일: <autofs경로>/nvidia-fabricmanager-<드라이버버전>-1.el8.x86_64.rpm (RHEL9 는 el9). .run 파일과 같은 폴더에 둡니다.
        (-1 은 릴리스 번호라 다를 수 있고, 여러 개면 가장 높은 것을 씁니다)
  받는 곳 (인터넷 PC): https://developer.download.nvidia.com/compute/cuda/repos/rhel8/x86_64/  (RHEL9 는 rhel9)
  저장소 파일도 됩니다: nvidia-driver-local-repo-rhel8-<드라이버버전>-1.0-1.x86_64.rpm 을 같은 폴더에 두면
        관리 서버에서 FM rpm 만 꺼내(rpm2cpio, cpio) 대상 서버로 보냅니다(goscp 필요).
  RHEL8·9 구분: 서버 OS 와 같은 파일을 먼저 쓰고, 없으면 다른 쪽(el8/el9) 파일을 씁니다.
  설치: /etc/yum.repos.d/rhel.repo 를 잠시 enabled=1 로 바꿔 dnf 로 의존 패키지까지 설치하고 0 으로 되돌립니다.
        저장소를 쓸 수 없으면 rpm -Uvh (버전 낮추기 허용). 그 뒤 nvidia-fabricmanager 를 enable·restart 하고 active 를 확인합니다.
        NVSwitch 가 없는 서버는 패키지만 설치하고 서비스는 켜지 않습니다.
  파일이 없으면 드라이버는 설치하고 결과에 'FM 필요: 파일이름' 을 표시합니다.
  620 계열부터: FM 은 버전 번호가 드라이버와 다른 nvidia-fabricmanager-direct 입니다. 짝을 파일 이름으로 알 수 없어
        nvidia-driver-local-repo-rhel<8|9>-<드라이버버전>-*.rpm 안에 든 것만 씁니다(따로 둔 FM rpm 은 쓰지 않음, -devel 제외).
        -direct 는 libnvidia-fmdrv.so.1 을 요구하는데 .run 드라이버는 rpm DB 에 없으므로, 대상 서버에
        이 라이브러리가 있으면(ldconfig) --nodeps 로 설치하고 없으면 이전 FM 을 지우기 전에 fm install failed 로 멈춥니다.
  설치 실패: 'fm install failed' 로 fail (드라이버는 설치된 상태, 이력은 '성공(이후 단계 실패: 사유)')
  다시 설치: 파일을 넣고 다시 실행해 재설치 질문에서 s 를 누른 뒤 그 서버 번호를 고릅니다.
             (같은 버전은 a 로는 건너뜁니다)

[결과 파일]  실행한 현재 디렉토리에 생깁니다
  logs/<날짜시각>/<호스트>.log   호스트별 원격 출력 전체
  fail_list                      '호스트 요청버전 사유'
  fail_list.retry                '호스트 버전' (그대로 list 로 다시 실행)
  묻지 않은 프로세스(조사 뒤에 생긴 것) 때문에 실패한 서버는 설치가 끝난 뒤 'y/n' 으로 묻고, y 면 종료하고 바로 다시 설치합니다.
  아래 이력은 gpu_install.sh 와 같은 폴더에 생기며, 모든 user 가 한 파일에 이어서 씁니다
  LOG/history.log                드라이버 작업이 끝날 때마다 서버별로 한 줄:
                                 '날짜 시각 user=이름 호스트 이전버전 -> 요청버전 결과'
                                 (건너뛴 서버, 작업을 시작하지 않은 서버, DCGM 만 작업한 서버는 남기지 않음)

[종료코드]
  0 모두 성공   1 실패한 호스트가 있거나 오류   2 gpu_install.sh 인자·user 선택 오류   130 Ctrl+C 등으로 취소

[주의]
  멈춘 서버 제외: Ctrl+C 를 3초 안에 두 번 누르면 5분 넘게 응답 없는 서버만 끊고 나머지는 계속합니다.
  전체 취소: Ctrl+C 를 3초 간격 안에서 세 번. 제외·취소해도 이미 시작한 설치는 대상 서버에서 계속될 수 있습니다.
  취소 뒤: 끝나지 않은 서버를 fail_list.retry 에 적습니다. 다시 실행하면 설치가 아직 도는 서버는 제외하고,
           멈춘 채 남은 서비스와 rhel.repo 는 원래대로 되돌립니다.
  재부팅하지 않습니다.
  rpm 드라이버를 삭제한 뒤 .run 설치가 실패하면 그 서버는 드라이버가 없는 상태가 됩니다.
  설치 전에 항상 DCGM(nvidia-dcgm) 등 NVIDIA 서비스를 멈추고 모듈을 내립니다(모듈이 남으면 30초 간격 최대 약 5분 반복, 매 반복 점유 증거 로그 기록). 멈춘 서비스는 설치가 끝나면 다시 켭니다.
  끝까지 모듈을 못 내리면 설치하지 않고 원인을 화면과 로그에 남긴 뒤 fail 처리합니다. 설치하는 서버에서는 GPU 를 쓰는 프로세스를 모두 강제 종료합니다(프로세스가 있던 서버는 나머지 서버가 끝난 뒤에 묻고, n 이면 설치하지 않음).
  같은 버전이라 드라이버를 건너뛰는 서버도 DCGM·Fabric Manager·컴퓨트 모드(rc.local) 중 빠진 것은 진행합니다.
  nvidia-dcgm 등 GPU 관리·exporter 서비스는 설치하는 동안 다시 켜지거나 자동 재시작되지 않게 /run drop-in 으로 잠그고, 언로드·설치 중에는 /run/modprobe.d 로 외부 프로세스의 nvidia·nvidia_uvm 재로드를 막고 차단 내역을 호스트 로그에 남겼다가 끝나면 모두 원복합니다(유닛 파일은 그대로).
`
