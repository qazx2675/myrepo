# hw_info — 하드웨어 상태 모으기

여러 서버의 BMC(Redfish)에 접속해 **부품 상태**(CPU, 메모리, 디스크, 팬, 온도, 전원)와 **BMC 장애 기록**을 모으는 도구입니다. 읽기만 합니다. BIOS 값, 계정, 장애 기록을 바꾸거나 지우는 코드는 바이너리에 없습니다.

## 다른 툴과 나눈 역할

| 툴 | 맡는 일 |
|---|---|
| `bios.sh` | BIOS 설정값이 기준과 같은지 점검·수정 |
| `auth_info` | BMC 계정 생성·확인 |
| `hw_info` (이 툴) | 하드웨어 고장과 BMC 장애 기록 |
| `rhel-log-health-check` | OS 로그, 재부팅, 사용량 |

맡지 않는 일을 시키면 맡은 툴로 넘어갑니다. `-J` 로 정한 경유 서버도 함께 넘어갑니다.

| 명령 | 실행되는 툴 |
|---|---|
| `bash bios.sh hw`, `auth_info hw`, `./health_check.sh hw`, `./health_check.sh --hw` | `hw_info` |
| `hw_info bios ...` | `bash bios.sh ...` |
| `hw_info account ...` (`create`, `verify`, `fix`, `passwd`) | `auth_info ...` |
| `hw_info log ...` | `health_check.sh ...` |

## 설치

폴더째 서버에 복사한 뒤 root 로 실행합니다. RHEL8 과 RHEL6 에서 쓰고 Go 는 필요 없습니다.

```bash
bash install.sh
```

`/opt/hw_info` 에 설치되고 `hw_info` 명령이 생깁니다. `bios.sh` 폴더와 `health_check.sh` 폴더를 묻습니다. `bios.sh` 폴더를 정하면 그 폴더의 `bios.conf`, 비밀번호 파일, `user.txt` 를 함께 씁니다. 업그레이드도 같은 명령이고 설정과 결과는 그대로 둡니다.

## 사용법

```bash
hw_info                         # bios.sh 폴더의 user.txt 를 점검
hw_info -user list.txt          # 목록을 따로 줌
hw_info -J jumphost             # BMC 에 직접 닿지 않을 때 jumphost 를 거쳐 접속
hw_info -J                      # REDFISH_SSH_JUMP 에 정해 둔 서버를 거쳐 접속
hw_info -days 7                 # 최근 7일의 장애 기록만 (기본 30일)
hw_info -full                   # 부품을 모두 하나씩 읽음 (느림)
```

이름은 `/etc/hosts` 의 `이름-m` 으로 찾습니다(`bios.sh` 와 같음). OS 이름 `svr1` 을 적으면 `svr1-m` 의 BMC 를 봅니다.

## 판정

BMC 가 매긴 상태를 그대로 씁니다. 온도나 회전수로 이 툴이 따로 판단하지 않습니다.

| 화면 | 파일 | 뜻 |
|---|---|---|
| 이상 | `CRITICAL` | 고장으로 표시된 부품이 있거나, 지금 이어지는 위험 장애가 있음 |
| 주의 | `WARNING` | 경고 상태의 부품이 있거나, 기간 안에 해결 표시가 없는 경고·위험 기록이 있음 |
| 정상 | `OK` | 읽은 부품이 모두 정상이고 위 기록이 없음 |
| 일부만 확인 | `PARTIAL` | 읽은 것은 정상이지만 일부를 읽지 못함 |
| 확인 불가 | `UNKNOWN` | BMC 가 상태를 주지 않음 |

빨리 끝나도록 묶음 상태(메모리 전체, 저장장치 전체 등)를 먼저 읽고, 정상이 아니거나 상태가 없을 때만 부품을 하나씩 읽습니다. BMC 가 묶음은 정상이라고 하면서 디스크 하나에만 고장 예측을 표시한 경우는 `-full` 에서만 보입니다.

| 벤더 | 부품 상태 | 장애 기록 |
|---|---|---|
| HPE | 공통 항목 + `AggregateHealthStatus` | IML (조치 완료 표시된 것은 뺌) |
| Dell | 공통 항목 + `DellSystem` 묶음 상태 | SEL, FaultList |
| Lenovo | 공통 항목 | ActiveLog(지금 이어지는 장애), PlatformLog |
| Supermicro | 공통 항목 | Log1 |
| Cisco | UCSM/CIMC XML 의 장애 목록(`faultInst`). XML 이 안 되면 공통 항목 + SEL | `faultInst` |

공통 항목은 Redfish 표준의 `Systems`, `Chassis`(Thermal, Power 또는 ThermalSubsystem, PowerSubsystem), `Storage`, `Memory`, `Processors`, `Managers` 의 `Status` 입니다.

## 결과 파일

`results/<일시>/` 에 저장합니다. 값은 영어 코드 그대로입니다.

- `hw_summary.tsv`: 서버마다 한 줄
- `hw_parts.tsv`: 부품마다 한 줄 (정상 포함)
- `hw_events.tsv`: 장애 기록
- `retry.txt`: 읽지 못한 서버. `hw_info -user results/<일시>/retry.txt` 로 다시 실행

## 경유 접속 (`-J`)

- 관리 서버에서 경유 서버로 SSH 를 한 번 접속하고, 그 안으로 BMC 의 HTTPS 를 흘립니다. 경유 서버에 설치할 것이 없고 BMC 비밀번호도 그 서버에 남지 않습니다.
- **이름을 빼고 `-J` 만 적으면** 환경변수 `REDFISH_SSH_JUMP`(`~/.cshrc` 의 `setenv REDFISH_SSH_JUMP jumphost`)의 서버를 거칩니다. 변수만 있고 `-J` 가 없으면 직접 접속합니다. 대상 이름을 함께 적을 때는 `-J` 를 맨 뒤에 둡니다.
- `install.sh` 가 이 이름을 한 번 묻고 `~/.cshrc`(`~/.tcshrc` 가 있으면 그쪽) 끝에 한 줄을 더합니다. Enter 를 누르면 넣지 않고, 이미 있으면 묻지 않습니다.
- `root`, 22번 포트, `~/.ssh` 의 비밀번호 없는 키를 씁니다(`gossh -J` 와 같음). BMC 이름은 관리 서버의 hosts 로 찾습니다.
- 될지 미리 보려면 `ssh -W BMC주소:443 jumphost < /dev/null` 이 오류 없이 끝나는지 봅니다. 경유 서버의 sshd 가 `AllowTcpForwarding no` 이면 되지 않고, 그 까닭을 화면에 알려 줍니다.

## 확인하지 못한 것

실제 BMC 와 회사 경유 서버에서는 실행해 보지 않았습니다. 벤더 문서와 모의 서버로 만들고 시험했습니다. 처음에는 벤더마다 한두 대로 실행해 BMC 화면의 상태와 같은지 비교하십시오.
