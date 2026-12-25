package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

// helpRequested 는 -h, -help, --help 가 있는지 봅니다 ("--" 뒤는 목록파일 이름이므로 보지 않습니다).
func helpRequested(args []string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		switch a {
		case "-h", "-help", "--help", "-?":
			return true
		}
	}
	return false
}

func stdoutIsTerminal() bool {
	st, err := os.Stdout.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// printHelp 는 상황별 사용 안내를 표준출력에 보여 줍니다. 표준출력이 터미널이면
// 페이저(환경변수 PAGER, 없으면 less -FRXS)로 넘겨 쪽 단위로 볼 수 있게 하고,
// 페이저를 못 쓰거나 IP_CHANGE_NOPAGER 가 있으면 그냥 출력합니다.
func printHelp() {
	term := os.Getenv("TERM")
	if stdoutIsTerminal() && term != "" && term != "dumb" && os.Getenv("IP_CHANGE_NOPAGER") == "" && runPager(helpText, os.Stdout) {
		return
	}
	fmt.Print(helpText)
}

func runPager(text string, out io.Writer) bool {
	var cmd *exec.Cmd
	if p := strings.TrimSpace(os.Getenv("PAGER")); p != "" {
		cmd = exec.Command("sh", "-c", p)
	} else if less, err := exec.LookPath("less"); err == nil {
		cmd = exec.Command(less, "-FRXS")
	} else {
		return false
	}
	cmd.Stdin = strings.NewReader(text)
	cmd.Stdout = out
	cmd.Stderr = os.Stderr
	return cmd.Run() == nil
}

// helpText 의 예시 출력은 시험 환경(가짜 노드)에서 실제로 실행한 결과입니다.
const helpText = `ip_change (ip-change-engine_os8) - 사용 안내
================================================================================

RHEL 6~10 노드의 IPv4 주소(와 게이트웨이)를 "설정 파일에서만" 바꿉니다.

바뀐 IP 는 노드를 다음에 재부팅할 때 적용됩니다. 이 도구는 아래를 절대 하지
않습니다.

  - 네트워크 서비스·NetworkManager·어떤 데몬도 재시작하지 않습니다.
  - 노드를 재부팅하지 않고, 실행 중인 인터페이스의 주소도 바꾸지 않습니다.
  - nmcli 쓰기 명령(modify/load/reload/up/down)을 쓰지 않습니다.

이 안내가 길면: ip-change-engine_os8 -h | less -S   (터미널에서는 자동으로
페이지 표시. 끄려면 환경변수 IP_CHANGE_NOPAGER=1). 표 예시는 한 줄이 길어서
80칸 화면에서는 줄이 바뀌어 보이므로, less 에서 좌우 화살표로 넘겨 보면
편합니다. ※ 아래 예시의 hostname·IP 는 시험 환경 값이고, 출력은 실제 실행
결과입니다.

목차
  [1] 기본 실행                       [5] 옛 게이트웨이 WARN, y/N, -fix-gateway
  [2] 미리보기 -check                 [6] 롤백 -rollback
  [3] DHCP 노드 -> 고정 IP 전환       [7] bond 새 프로필 -bond-mode lacp
  [4] 비밀번호가 필요한 노드 -p       [8] gossh 를 못 찾을 때 -gossh
  [9] 목록 파일 형식   [10] 옵션 전체   [11] 결과 상태의 뜻
  [12] 백업 위치       [13] 안전 규칙   [14] 종료 코드

================================================================================
[1] 기본 실행
================================================================================
목록 파일(한 줄에 "hostname 새IP")을 첫 번째 인자로 줍니다. 가장 먼저 -check
로 계획을 보고(2번), 이상이 없으면 아래처럼 실행합니다.

  $ ./ip-change-engine_os8 list

실행 결과(표 + 요약 + 결과 파일 이름):

    IP 변경  대상=3대  목록=list
    작업 대상:
      t-static8            -> 10.77.1.11
      t-dhcp8              -> 10.77.1.12
      t-key9               -> 10.77.1.13
    ------------------------------------------------------------
    hostname  | 결과 | 기존IP -> 새IP             | 장치 | 방식         | OS         | 설정파일                                                 | 비고
    -------------------------------------------------------------------------------------------------------------------------------------------------------------------
    t-dhcp8   | OK   | 172.29.58.12 -> 10.77.1.12 | eth0 | dhcp->static | Rocky 8.10 | /etc/sysconfig/network-scripts/ifcfg-eth0                | BACKUP=20261128232421
    t-key9    | OK   | 172.29.58.13 -> 10.77.1.13 | eth0 | static       | Rocky 9.6  | /etc/NetworkManager/system-connections/eth0.nmconnection | BACKUP=20261128232421
    t-static8 | OK   | 172.29.58.11 -> 10.77.1.11 | eth0 | static       | Rocky 8.10 | /etc/sysconfig/network-scripts/ifcfg-eth0                | BACKUP=20261128232421

    총 3대   OK 3   WARN 0   FAIL 0
    결과 파일: ./ip_change_result_20261128_182421.txt

- 결과 파일 ip_change_result_<날짜_시각>.txt 가 현재 디렉토리에 저장됩니다.
  (-check 는 ip_change_check_<날짜_시각>.txt)
- 이미 새 IP 로 바뀐 노드를 다시 실행하면 파일·백업을 건드리지 않고 방식 칸에
  already 를 표시합니다.

    IP 변경  대상=3대  목록=list
    작업 대상:
      t-static8            -> 10.77.1.11
      t-dhcp8              -> 10.77.1.12
      t-key9               -> 10.77.1.13
    ------------------------------------------------------------
    hostname  | 결과 | 기존IP -> 새IP             | 장치 | 방식    | OS         | 설정파일                                                 | 비고
    ---------------------------------------------------------------------------------------------------------------------------------------------
    t-dhcp8   | OK   | 172.29.58.12 -> 10.77.1.12 | eth0 | already | Rocky 8.10 | /etc/sysconfig/network-scripts/ifcfg-eth0                |
    t-key9    | OK   | 172.29.58.13 -> 10.77.1.13 | eth0 | already | Rocky 9.6  | /etc/NetworkManager/system-connections/eth0.nmconnection |
    t-static8 | OK   | 172.29.58.11 -> 10.77.1.11 | eth0 | already | Rocky 8.10 | /etc/sysconfig/network-scripts/ifcfg-eth0                |

    총 3대   OK 3   WARN 0   FAIL 0
    결과 파일: ./ip_change_result_20261128_182422.txt

- 옵션은 목록 파일 앞뒤 어디에 써도 됩니다.  (예: list -check, -check list)
- 변경 전에 목록의 새 IP 를 DNS 역방향 조회(PTR)로 모두 확인합니다(ping 없음,
  /etc/hosts 는 제외하고 /etc/resolv.conf 의 DNS 서버만 조회).
  * 미등록: 정상 진행
  * 등록됨(자기 이름 포함): 노란 경고로 IP 와 호스트 이름을 보여 주고
    nslookup <ip> 확인 및 네트워크팀 재확인 요청을 안내
  * 조회 실패(시간 초과·SERVFAIL·리졸버 없음): "확인 불가"로 따로 보고
    (미등록으로 간주하지 않음)
  문제가 하나라도 있으면 터미널에서 "계속할까요? [y/N]" 를 묻습니다(기본 N,
  N 이면 아무것도 바꾸지 않고 종료 코드 3). -ignore-dns 는 경고만 보여 주고
  묻지 않고 진행합니다. 터미널이 없고 -ignore-dns 도 없으면 변경 없이 종료
  코드 3. -check 는 결과만 보이고 묻지 않으며, -rollback 은 조회하지 않습니다.

================================================================================
[2] 미리보기 -check  (노드에 아무것도 쓰지 않음)
================================================================================
  $ ./ip-change-engine_os8 -check list

결과는 CHECK 이고, 맨 아래에 노드·파일별로 "바뀔 줄"(PLAN)이 나옵니다.

    점검(-check, 아무것도 쓰지 않음)  대상=3대  목록=list
    작업 대상:
      t-static8            -> 10.77.1.11
      t-dhcp8              -> 10.77.1.12
      t-key9               -> 10.77.1.13
    ------------------------------------------------------------
    hostname  | 결과  | 기존IP -> 새IP             | 장치 | 방식         | OS         | 설정파일                                                 | 비고
    ---------------------------------------------------------------------------------------------------------------------------------------------------
    t-dhcp8   | CHECK | 172.29.58.12 -> 10.77.1.12 | eth0 | dhcp->static | Rocky 8.10 | /etc/sysconfig/network-scripts/ifcfg-eth0                |
    t-key9    | CHECK | 172.29.58.13 -> 10.77.1.13 | eth0 | static       | Rocky 9.6  | /etc/NetworkManager/system-connections/eth0.nmconnection |
    t-static8 | CHECK | 172.29.58.11 -> 10.77.1.11 | eth0 | static       | Rocky 8.10 | /etc/sysconfig/network-scripts/ifcfg-eth0                |

    변경 계획 (-check: 노드에는 아무것도 쓰지 않았습니다)
    [t-dhcp8]
      /etc/sysconfig/network-scripts/ifcfg-eth0: BOOTPROTO=none
      /etc/sysconfig/network-scripts/ifcfg-eth0: IPADDR=10.77.1.12
      /etc/sysconfig/network-scripts/ifcfg-eth0: NETMASK=255.255.255.0
      /etc/sysconfig/network-scripts/ifcfg-eth0: GATEWAY=10.77.1.1
    [t-key9]
      /etc/NetworkManager/system-connections/eth0.nmconnection: address1=10.77.1.13/24
      /etc/NetworkManager/system-connections/eth0.nmconnection: gateway=10.77.1.1
    [t-static8]
      /etc/sysconfig/network-scripts/ifcfg-eth0: IPADDR=10.77.1.11
      /etc/sysconfig/network-scripts/ifcfg-eth0: GATEWAY=10.77.1.1

    총 3대   OK 0   WARN 0   FAIL 0   CHECK 3
    결과 파일: ./ip_change_check_20261128_182420.txt

================================================================================
[3] DHCP 노드 -> 고정 IP 전환
================================================================================
DHCP 로 잡힌 노드도 같은 명령으로 처리합니다. 방식 칸에 dhcp->static 이
보입니다. ifcfg 는 BOOTPROTO=none 으로 바꾸고 IPADDR/NETMASK/GATEWAY 를
넣습니다. keyfile 은 [ipv4] 의 method=manual, address1, gateway 를 씁니다.

  $ ./ip-change-engine_os8 -check list

    점검(-check, 아무것도 쓰지 않음)  대상=1대  목록=list
    작업 대상:
      t-dhcp8              -> 10.77.1.12
    ------------------------------------------------------------
    hostname | 결과  | 기존IP -> 새IP             | 장치 | 방식         | OS         | 설정파일                                  | 비고
    -----------------------------------------------------------------------------------------------------------------------------------
    t-dhcp8  | CHECK | 172.29.58.12 -> 10.77.1.12 | eth0 | dhcp->static | Rocky 8.10 | /etc/sysconfig/network-scripts/ifcfg-eth0 |

    변경 계획 (-check: 노드에는 아무것도 쓰지 않았습니다)
    [t-dhcp8]
      /etc/sysconfig/network-scripts/ifcfg-eth0: BOOTPROTO=none
      /etc/sysconfig/network-scripts/ifcfg-eth0: IPADDR=10.77.1.12
      /etc/sysconfig/network-scripts/ifcfg-eth0: NETMASK=255.255.255.0
      /etc/sysconfig/network-scripts/ifcfg-eth0: GATEWAY=10.77.1.1

    총 1대   OK 0   WARN 0   FAIL 0   CHECK 1
    결과 파일: ./ip_change_check_20261128_182436.txt

- 게이트웨이는 새 IP 의 마지막 옥텟을 1 로 바꾼 값입니다(10.77.1.12 ->
  10.77.1.1).
- DHCP 가 주던 DNS 는 쓰지 않으므로 재부팅 뒤 /etc/resolv.conf 에서 사라질 수
  있습니다. 필요하면 변경 후 DNS 설정을 따로 확인하십시오.
- 이 장치용 설정 파일이 아예 없으면 새 프로필을 만들고 방식 칸에 new-file 을
  표시합니다(RHEL 6~9 는 ifcfg, RHEL 10 은 keyfile). 7번의 bond 예시를
  보십시오.

================================================================================
[4] 비밀번호가 필요한 노드 -p
================================================================================
SSH 는 등록된 키를 먼저 씁니다. 키 인증이 안 되는 노드는 -p 없이 실행하면 FAIL
입니다.

  $ ./ip-change-engine_os8 list

    IP 변경  대상=1대  목록=list
    작업 대상:
      t-pw                 -> 10.77.1.18
    ------------------------------------------------------------
    hostname | 결과 | 기존IP -> 새IP | 장치 | 방식 | OS | 설정파일 | 비고
    ----------------------------------------------------------------------------------------------------------------------------
    t-pw     | FAIL | -              | -    | -    | -  | -        | 키 인증 실패(패스워드 필요) — -p 옵션으로 다시 실행하십시오

    총 1대   OK 0   WARN 0   FAIL 1
    결과 파일: ./ip_change_result_20261128_182436.txt

-p 를 붙이면 패스워드를 한 번 묻고(입력은 화면에 보이지 않음), 키 인증이
실패한 노드에만 그 패스워드로 다시 시도합니다. 키로 접속된 노드는 다시
실행하지 않습니다.

  $ ./ip-change-engine_os8 -p list

    IP 변경  대상=1대  목록=list
    작업 대상:
      t-pw                 -> 10.77.1.18
    ------------------------------------------------------------
    키 인증이 실패한 1대의 SSH 패스워드:
    hostname | 결과 | 기존IP -> 새IP             | 장치 | 방식   | OS         | 설정파일                                  | 비고
    ---------------------------------------------------------------------------------------------------------------------------------------------
    t-pw     | OK   | 172.29.58.18 -> 10.77.1.18 | eth0 | static | Rocky 8.10 | /etc/sysconfig/network-scripts/ifcfg-eth0 | BACKUP=20261128232439

    총 1대   OK 1   WARN 0   FAIL 0
    결과 파일: ./ip_change_result_20261128_182439.txt

- 패스워드는 gossh 인자로 넘어가므로 실행 중 관리 노드의 프로세스 목록(ps)에
  보일 수 있습니다. 공용 관리 노드에서는 주의하십시오.
- 패스워드까지 틀리면 비고에 "키 인증과 패스워드 인증 모두 실패했습니다" 가
  나옵니다.
- 다른 계정·포트·키 파일: -u <계정>  -P <포트>  -i <키 파일>

================================================================================
[5] 옛 게이트웨이 WARN -> y/N 질문, -fix-gateway
================================================================================
/etc/sysconfig/network 의 GATEWAY 나 route-<장치> 파일에 옛 게이트웨이가 남아
있으면, ifcfg 는 새 게이트웨이로 바뀌어도 재부팅 뒤 옛 값이 다시 쓰일 수
있습니다. 그래서 그 노드는 WARN 으로 두고, 이 파일들은 처음에는 건드리지
않습니다.

  $ ./ip-change-engine_os8 list

    IP 변경  대상=1대  목록=list
    작업 대상:
      t-oldgw              -> 10.77.1.17
    ------------------------------------------------------------
    hostname | 결과 | 기존IP -> 새IP             | 장치 | 방식   | OS         | 설정파일                                  | 비고
    ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------
    t-oldgw  | WARN | 172.29.58.17 -> 10.77.1.17 | eth0 | static | Rocky 8.10 | /etc/sysconfig/network-scripts/ifcfg-eth0 | 예전 게이트웨이(172.29.58.1)가 남아 있음; OLDGW=172.29.58.1; GWFIX=/etc/sysconfig/network; BACKUP=20261128232453

    총 1대   OK 0   WARN 1   FAIL 0
    결과 파일: ./ip_change_result_20261128_182453.txt

터미널에서 실행하면 끝에 한 번 묻습니다. y 를 누르면 그 노드에만 두 번째
작업을 보내 백업한 뒤 옛 게이트웨이를 새 게이트웨이로 바꿉니다(그냥 Enter 는
N).

    총 1대   OK 0   WARN 1   FAIL 0

    예전 게이트웨이가 남은 파일이 있습니다:
      t-oldgw              172.29.58.1 -> 10.77.1.1
          /etc/sysconfig/network
    이 파일들의 옛 게이트웨이도 함께 바꿀까요? [y/N] y

    예전 게이트웨이 고침 결과
    hostname | 결과 | 고친 파일              | STAMP          | 비고
    ----------------------------------------------------------------
    t-oldgw  | OK   | /etc/sysconfig/network | 20261128232457 |
    결과 파일: ./ip_change_result_20261128_182500.txt

- 표준입력이 터미널이 아니면(파이프·cron 등) 묻지 않고 WARN 으로만 남깁니다.
- 묻지 않고 바로 고치려면 -fix-gateway:

  $ ./ip-change-engine_os8 -fix-gateway list

    예전 게이트웨이 고침 결과
    hostname | 결과 | 고친 파일              | STAMP          | 비고
    ----------------------------------------------------------------
    t-oldgw  | OK   | /etc/sysconfig/network | 20261128232503 |
    결과 파일: ./ip_change_result_20261128_182503.txt

================================================================================
[6] 롤백 -rollback
================================================================================
바꾼 파일을 원래대로 되돌립니다. 각 노드의 가장 최근 백업(STAMP)을 복원합니다.
이 모드의 목록 파일은 hostname 한 컬럼만 있어도 됩니다. -check 와는 함께 못
씁니다.

  $ ./ip-change-engine_os8 -rollback list

    롤백 대상=3대  STAMP=(가장 최근)
    ------------------------------------------------------------
    hostname  | 결과 | STAMP          | 복원 | 제거 | 비고
    ---------------------------------------------------------------------------------------------------------------
    t-dhcp8   | OK   | 20261128232421 | 1    | 0    | 복원=/etc/sysconfig/network-scripts/ifcfg-eth0
    t-key9    | OK   | 20261128232421 | 1    | 0    | 복원=/etc/NetworkManager/system-connections/eth0.nmconnection
    t-static8 | OK   | 20261128232421 | 1    | 0    | 복원=/etc/sysconfig/network-scripts/ifcfg-eth0

    총 3대   OK 3   FAIL 0

- 복원 = 되돌린 파일 수, 제거 = 이 도구가 새로 만들어서 지운 파일 수(new-file).
- 특정 시점으로: -rollback-to <STAMP>  (STAMP 는 위 표나 백업 디렉토리 이름)
- 백업 디렉토리는 복원 뒤에도 지우지 않습니다.
- 롤백도 설정 파일만 되돌립니다. 노드를 재시작하지 않습니다.

================================================================================
[7] bond 새 프로필 -bond-mode lacp
================================================================================
SSH 로 접속한 장치가 bond0 인데 설정 파일이 없으면 새 프로필을 만듭니다. bond0
용 파일 하나와, bond 에 속한 포트마다 포트 파일(MASTER=bond0, SLAVE=yes)을
만듭니다. 기본 모드는 active-backup 입니다.

  $ ./ip-change-engine_os8 -check list

    hostname | 결과  | 기존IP -> 새IP             | 장치  | 방식     | OS         | 설정파일                                   | 비고
    ---------------------------------------------------------------------------------------------------------------------------------
    t-bond   | CHECK | 172.29.58.15 -> 10.77.1.15 | bond0 | new-file | Rocky 8.10 | /etc/sysconfig/network-scripts/ifcfg-bond0 |

    변경 계획 (-check: 노드에는 아무것도 쓰지 않았습니다)
    /etc/sysconfig/network-scripts/ifcfg-bond0: DEVICE=bond0
    /etc/sysconfig/network-scripts/ifcfg-bond0: NAME=bond0
    /etc/sysconfig/network-scripts/ifcfg-bond0: TYPE=Bond
    /etc/sysconfig/network-scripts/ifcfg-bond0: BONDING_MASTER=yes
    /etc/sysconfig/network-scripts/ifcfg-bond0: BONDING_OPTS="mode=active-backup miimon=100"
    ...

802.3ad(LACP)로 만들려면 -bond-mode lacp 입니다.

  $ ./ip-change-engine_os8 -bond-mode lacp list

    hostname | 결과 | 기존IP -> 새IP             | 장치  | 방식     | OS         | 설정파일                                   | 비고
    ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------
    t-bond   | WARN | 172.29.58.15 -> 10.77.1.15 | bond0 | new-file | Rocky 8.10 | /etc/sysconfig/network-scripts/ifcfg-bond0 | bond 모드 불일치 (현재 active-backup, 파일 802.3ad); 포트 파일 생성: eth0; BACKUP=20261128232507

    총 1대   OK 0   WARN 1   FAIL 0
    결과 파일: ./ip_change_result_20261128_182507.txt

- 위 WARN 은 정상 동작입니다. 지금 떠 있는 bond 는 active-backup 인데 파일에는
  802.3ad 를 썼으므로 "재부팅하면 모드가 바뀐다"고 알려 주는 것입니다. 스위치
  쪽 LACP 설정이 준비된 뒤에 재부팅하십시오.
- bond 포트 파일은 /sys/class/net/bond0/bonding/slaves 의 포트 중 파일이 없는
  것만 만듭니다. VLAN 장치는 TYPE=Vlan 으로 만듭니다. bridge·team 은 만들지
  않고 FAIL(unsupported device type for a new profile)입니다.

================================================================================
[8] gossh 를 못 찾을 때: -gossh, 환경변수 IP_CHANGE_GOSSH
================================================================================
원격 실행은 gossh(v2)로 합니다. 다음 순서로 찾습니다.
  1) -gossh <경로>   2) 환경변수 IP_CHANGE_GOSSH   3) 이 바이너리 옆의
  gossh_os8 또는 gossh   4) PATH

못 찾으면 이렇게 멈춥니다(아무 노드에도 접속하지 않음).

    오류: gossh 를 찾지 못했습니다. -gossh <경로> 또는 환경변수 IP_CHANGE_GOSSH=<경로> 를 지정하십시오.

경로를 직접 줬는데 틀렸을 때:

  $ ./ip-change-engine_os8 -gossh /nonexist list

    오류: gossh 실행 파일이 없거나 실행할 수 없습니다: /nonexist

해결: gossh 를 이 바이너리 옆에 gossh_os8 이름으로 두거나, 경로를 지정합니다.

  $ ./ip-change-engine_os8 -gossh /usr/local/bin/gossh list
  $ export IP_CHANGE_GOSSH=/usr/local/bin/gossh
  $ ./ip-change-engine_os8 -check list

    총 1대   OK 0   WARN 0   FAIL 0   CHECK 1
    결과 파일: ./ip_change_check_20261128_182509.txt

- gossh 는 v2 를 쓰십시오. gossh -h 에 -cf 와 -b 가 보이면 v2 입니다.

================================================================================
[9] 목록 파일 형식
================================================================================
한 줄에 "hostname 변경될IP", 공백(또는 탭)으로 구분합니다. 빈 줄과 # 로
시작하는 줄은 무시합니다.

    # hostname  변경될IP
    t-static8 10.77.1.11
    t-dhcp8   10.77.1.12

- hostname 은 gossh 가 접속할 수 있는 이름이면서, 노드의 hostname 명령
  결과(짧은 이름 또는 FQDN)와 같아야 합니다. 이 노드가 목록에 없다고 나오면
  이름을 맞추십시오.
- 게이트웨이는 목록에 적지 않습니다. 새 IP 의 마지막 옥텟을 1 로 바꿔 씁니다.
- 넷마스크는 기존 설정을 유지합니다(DHCP 에서 전환할 때는 현재 장치의 prefix).
- 어떤 NIC 를 바꾸는가: 관리 노드가 접속한 IP(SSH_CONNECTION 의 세 번째 값)를
  가진 장치 하나만 바꿉니다. 그래서 usb0·virbr0 처럼 SSH 를 나르지 않는 장치는
  건드리지 않습니다. SSH_CONNECTION 이 없으면 기본 경로의 장치를 씁니다.

================================================================================
[10] 옵션 전체
================================================================================
사용법: ip-change-engine_os8 [옵션] <목록파일>

  -h, -help, --help    이 안내를 보여 줌 (목록파일 없이 실행해도 나옵니다)
  -check               바꿀 내용만 보여 줌. 노드에는 아무것도 쓰지 않음
  -ignore-dns          DNS 사전 조회(PTR)에서 등록됨·확인 불가 IP 가 있어도
                       경고만 보여 주고 묻지 않고 진행
  -p                   키 인증이 실패한 노드에만 쓸 SSH 패스워드를 물음(입력
                       숨김)
  -rollback            변경을 되돌림 (노드별 최근 백업)
  -rollback-to <STAMP> 되돌릴 백업 STAMP 지정
  -fix-gateway         옛 게이트웨이가 남은 파일을 묻지 않고 함께 고침
  -bond-mode <모드>    새로 만드는 bond 의 모드: active-backup(기본) 또는 lacp
  -gossh <경로>        gossh 실행 파일 경로 (8번 참고)
  -targets <파일>      목록 파일을 옵션으로 줌 (인자로 주는 것과 같음, 별칭)
  -config <파일>       설정 파일. 없어도 동작 (./ip_change.conf, 바이너리 옆
                       conf/ip_change.conf, 바이너리 옆 ip_change.conf 순서로 찾음)
  -u <계정>            SSH 접속 계정 (기본 root)
  -i <키 파일>         SSH 개인키 경로
  -P <포트>            SSH 포트 (기본 22)
  -c <N>               gossh 동시 접속 수 (기본: gossh 기본값)
  -t <초>              gossh 접속 제한시간 (기본: gossh 기본값)
  -remote-path <경로>  노드에 잠깐 두는 스크립트 경로 (기본
                       /root/ip_change_apply.sh,
                       실행 뒤 삭제됨)
  -monitor             60초가 넘으면 /dev/tty 에 호스트별 진행 화면을 띄움
                       (통합 스크립트용)
  -machine             기계용 출력 (auto_setup 용). 결과를 IPC_DNS|·IPC| 줄로
                       내고 묻지 않으며 결과 파일을 만들지 않음. 문제 IP 가 있고
                       -ignore-dns 가 없으면 변경 없이 종료 코드 3. 응답 없는
                       노드는 UNREACHABLE

================================================================================
[11] 결과 상태의 뜻
================================================================================
  OK       재부팅 뒤에도 새 IP 를 유지할 조건을 모두 만족.
           방식 칸이 already 면 이미 새 값이라 아무것도 바꾸지 않았다는 뜻입니다.
  WARN     파일은 바뀌었지만 점검 하나가 걸림. 비고에 어느 점검인지 나옵니다.
             - 부팅 때 시작 안 함(ONBOOT=no, autoconnect=false)
             - 같은 장치를 쓰는 경쟁 프로필이 있음
             - 장치가 UP/LOWER_UP 이 아님(link down)
             - 옛 게이트웨이가 남음(5번), bond 모드 불일치(7번)
  FAIL     실패. 쓴 뒤 검증(새 IP·넷마스크)이 틀리면 백업을 되돌리고 FAIL 로
           표시.
           접속 실패·키 인증 실패(4번)·gossh 응답 없음도 FAIL 입니다.
  CHECK    -check 결과. 파일·백업은 바뀌지 않았습니다.

  방식 칸: static(고정 IP 값 갱신)  dhcp->static(DHCP 에서 전환)
           new-file(설정 파일 새로 만듦)  already(이미 새 값, 건드리지 않음)
  비고 칸: BACKUP=<STAMP> 는 이 실행의 백업 이름입니다.

================================================================================
[12] 백업 위치
================================================================================
  노드의 /var/lib/ip_change/backup/<STAMP>/ 아래에 바뀐 파일의 원래 전체 경로로
  복사합니다.
    예) /var/lib/ip_change/backup/20261128232403/etc/sysconfig/
        network-scripts/ifcfg-eth0
  같은 디렉토리의 manifest 에 "modified|created <경로>" 가 한 줄씩 있습니다.
  설정 디렉토리(network-scripts 등)에는 백업 파일을 두지 않습니다.
  백업은 지우지 않고 남깁니다. 되돌리기는 6번(-rollback)을 쓰십시오.

================================================================================
[13] 안전 규칙
================================================================================
  - 설정 파일만 바꿉니다. 서비스·NetworkManager 재시작, 재부팅, nmcli 쓰기 없음.
  - 새 IP 는 다음 재부팅 때 적용됩니다. 재부팅 전에 nmcli connection up 같은
    명령으로 그 프로필을 건드리면 NetworkManager 가 메모리의 옛 값을 되살릴 수
    있습니다.
  - 필요한 줄만 바꾸고 파일 전체를 덮어쓰지 않습니다. 다른 줄·주석은 그대로.
  - 바꾸기 전에 항상 백업합니다. -check 는 아무것도 쓰지 않습니다.
  - DNS 설정·/etc/resolv.conf·/etc/hosts 는 건드리지 않습니다.
  - 이 도구를 100% 믿지 말고 보조 도구로 쓰십시오. 적용 뒤 몇 대는 직접 접속해
    설정이 반영됐는지(재부팅 후 IP 포함) 확인하십시오.

================================================================================
[14] 종료 코드
================================================================================
  0  정상 (WARN 이 있어도 0)       1  사용법·옵션·목록 파일 오류, gossh 없음
  2  FAIL 노드가 하나라도 있음 (롤백·게이트웨이 고침 포함)
  3  DNS 사전 조회에서 등록됨·확인 불가 IP 가 있어 중단 (변경 없음)
`
