# gpu_install은 어떻게 설치하고, 실패하면 무엇을 하나요? {#gpu-install-guide}

첫 설치가 실패하면 서비스를 멈추고 NVIDIA 모듈을 내린 뒤 **한 번만 다시 설치**합니다. 강제 종료에 `y`로 답한 서버에서는 GPU를 쓰는 프로세스도 다시 종료합니다.

- 설치가 겹치지 않도록, 결과를 모르거나 제한시간 38분을 넘기면 다시 설치하지 않습니다.[](source:install-code)
- 멈춘 서비스와 컨테이너는 드라이버 설치가 실패해도 다시 켜지만, 원격 작업의 결과를 모르면 켜지 않습니다. 두 번째 설치도 일반 실패로 끝나면 원인을 화면에 보여 줍니다.
- 설치 전에 보안 취약 버전과 RPM으로 설치된 드라이버를 알려 주고 `y`를 받습니다. RPM을 삭제한 뒤 설치가 실패하면 그 서버는 **드라이버가 없는 상태**가 됩니다.
- NVSwitch 장비와 fabricmanager가 있던 서버에는 드라이버 뒤에 Fabric Manager를 설치합니다. RPM 파일을 미리 넣어 두어야 합니다.

@answer scope="2026-12-10 코드 기준(RPM 삭제·Fabric Manager의 코드 링크는 없음) · 실제 GPU 서버와 실제 RPM 설치 서버에서는 시험하지 않음"
@meta locale=ko repo_url=https://github.com/qazx2675/myrepo repo_revision=7449c6654ff35c4db6d97c7dcbb101c58a97b271
@source install-code title="install.go: 설치와 재시도" path=install.go lines=223:321
@source kill-code title="gpuproc.go: 프로세스 종료와 모듈 언로드" path=gpuproc.go lines=109:191
@source free-code title="gpuproc.go: 서비스 중지와 모듈 언로드 함수" path=gpuproc.go lines=39:100
@source select-code title="gpu_install.sh: user 선택과 대상 목록" path=gpu_install.sh lines=58:94
@source history-code title="history.go: 작업 이력" path=history.go lines=23:103

## 전체 설치는 어떤 순서로 진행되나요? {#overall}

@workflow id=install-flow title="gpu_install 전체 설치 흐름"
| role frontend | 사용자 확인 |
| role backend | 자동 작업 |
| role external | 결과 |
| lane ready | 준비와 확인 |
| lane run | 서버별 설치 |
| lane finish | 마무리 |
| user | user 선택 | frontend | ready |
| warn | 버전과 시작 확인 | frontend | ready |
| survey | 서버 상태 수집 | backend | ready |
| ask | 설치 전 확인 | frontend | ready |
| check | 설치 조건 확인 | backend | run |
| send | 설치 파일 준비 | backend | run |
| driver | 드라이버 설치 | backend | run |
| verify | 버전 확인 | backend | run |
| fm | Fabric Manager 설치 | backend | finish |
| dcgm | DCGM 설치와 확인 | backend | finish |
| rc | rc.local 실행 | backend | finish |
| result | 결과와 실패 목록 | external | finish |
| user > warn | |
| warn > survey | |
| survey > ask | |
| ask > check | |
| check > send | |
| send > driver | |
| driver > verify | |
| verify > fm | |
| fm > dcgm | |
| dcgm > rc | |
| rc > result | |

@steps id=install-steps
| s-user | user 선택 | 메뉴에서 번호를 입력하면 그 user의 `{user}.txt`를 대상으로 씁니다. 파일을 직접 지정하면 그 파일을 쓰지만, 이력에 남길 user는 고릅니다. | install-flow | user |
| s-warn | 버전과 시작 확인 | 빨간 경고와 대상 목록을 확인하고 `y`를 입력합니다. | install-flow | warn |
| s-survey | 서버 상태 수집 | 드라이버, 마운트, DCGM, 컴퓨트 모드와 GPU 프로세스를 조사합니다. | install-flow | survey |
| s-ask | 설치 전 확인 | 재설치할 서버를 고릅니다(같은 버전은 노란색으로 위에 표시하고 기본으로 건너뜀). 이어서 해당할 때만 보안 경고, RPM 드라이버 삭제, GPU 프로세스 종료를 묻습니다. | install-flow | ask |
| s-check | 설치 조건 확인 | GPU가 없으면 건너뜁니다. `kernel-devel`이나 `gcc`가 없으면 실패 처리합니다. `nouveau`는 내립니다. | install-flow | check |
| s-send | 설치 파일 준비 | mount 서버는 autofs의 파일을 그대로 씁니다. scp 서버에는 `goscp`로 보냅니다. | install-flow | send |
| s-driver | 드라이버 설치 | 종료를 승인한 서버는 먼저 프로세스와 모듈을 정리하고, RPM 삭제를 승인한 서버는 이어서 RPM을 삭제합니다. 실패하면 아래 질문의 실패 처리 순서를 따릅니다. | install-flow | driver |
| s-verify | 버전 확인 | `nvidia-smi` 버전이 요청과 다르면 실패 처리합니다. | install-flow | verify |
| s-fm | Fabric Manager 설치 | NVSwitch 장비와 fabricmanager가 있던 서버만 합니다. 실패하면 DCGM과 rc.local은 진행하지 않습니다. | install-flow | fm |
| s-dcgm | DCGM 설치와 확인 | CUDA 12 또는 13에 맞춰 설치합니다. 그 밖의 CUDA와 `--skip-dcgm`에서는 설치하지 않습니다. | install-flow | dcgm |
| s-rc | rc.local 실행 | 드라이버와 DCGM 단계에서 실패하지 않은 서버에서만 실행합니다. | install-flow | rc |
| s-result | 결과와 실패 목록 | 실패한 서버를 `fail_list`와 `fail_list.retry`에 저장합니다. 이력은 이 단계를 기다리지 않고 서버별 작업이 끝날 때마다 남깁니다. | install-flow | result |

## user와 작업 이력은 어떻게 관리하나요? {#user-history}

처음에 `gpu_install.sh`의 `USER_ROUTE`에 `info_mn.sh`와 `info.sh`가 있는 폴더를 적습니다. `01.AWX_nodeinfo`의 `user_route`와 같은 값입니다.[](source:select-code)

| 파일 | 위치 | 내용 |
| --- | --- | --- |
| `{user}.txt` | `gpu_install.sh`와 같은 폴더 | 작업 전에 한 줄에 하나씩 `호스트 [버전]`을 적습니다. |
| `LOG/history.log` | `gpu_install.sh`와 같은 폴더 | 모든 user의 이력을 서버마다 한 줄씩 이어서 남깁니다. |
| `fail_list`, `fail_list.retry`, `logs/` | 실행한 폴더 | 여러 user가 동시에 작업할 때는 각자 다른 폴더에서 실행합니다. 같은 폴더에서는 실패 목록을 서로 덮어쓰거나 지울 수 있습니다. |

```text title="LOG/history.log 예시"
2026-11-30 10:12:08 user=kim gpu01 550.54.14 -> 580.65.06 성공
2026-11-30 10:14:55 user=kim gpu02 550.54.14 -> 580.65.06 성공(이후 단계 실패: dcgm inactive)
2026-11-30 10:16:31 user=lee gpu03 없음/미확인 -> 580.65.06 실패(no gcc)
2026-11-30 10:20:02 user=lee gpu04 535.183.01 -> 580.65.06 취소(대상 서버에서 결과 확인 필요)
```

한 줄에는 시각, user, 서버, 이전 버전, **요청한 버전**, 결과가 순서대로 들어갑니다.[](source:history-code)

| 결과 | 뜻 |
| --- | --- |
| `성공` | 드라이버가 요청한 버전으로 설치됐습니다. 이후 DCGM이나 rc.local에서 실패하면 사유를 덧붙입니다. |
| `실패(사유)` | 요청한 버전으로 설치된 것을 확인하지 못했습니다. 실제 버전은 다를 수 있습니다. |
| `취소(...)` | Ctrl+C 세 번이나 세션 끊김으로 취소할 때 작업 중이던 서버입니다. (두 번은 5분 넘게 응답 없는 서버만 제외합니다.) 대상 서버를 확인해야 합니다. |
| 기록 없음 | 건너뛴 서버, DCGM만 작업한 서버, 작업을 시작하지 않은 서버입니다. 프로그램이 강제 종료(SIGKILL)되거나 관리 서버가 꺼져도 작업 중이던 서버는 남지 않습니다. |

이력 파일을 열 수 없으면 설치를 시작하지 않습니다.

## 드라이버 설치가 실패하면 무엇을 시도하나요? {#recovery}

@workflow id=recovery-flow title="드라이버 설치 실패 처리"
| role frontend | 판단 |
| role backend | 자동 조치 |
| role external | 종료 결과 |
| lane first | 첫 설치 |
| lane retry | 정리와 재설치 |
| lane close | 마무리 |
| approved | 강제 종료를 승인했나? | frontend | first |
| clean | 프로세스·모듈 정리 | backend | first |
| install | 첫 설치 | backend | first |
| reason | 실패 유형은? | frontend | retry |
| again | 다시 정리 | backend | retry |
| second | 한 번 더 설치 | backend | retry |
| restore | 멈춘 서비스 다시 켜기 | backend | close |
| next | 버전 확인으로 이동 | external | close |
| stop | 재시도하지 않음 | external | close |
| why | 실패 원인 표시 | external | close |
| approved > clean | 예 |
| approved > install | 아니요 |
| clean > install | 정리됨 |
| install > next | 성공 | emphasis |
| install > reason | 실패 |
| reason > again | 일반 실패 |
| reason > stop | 결과 모름·시간 초과 | security |
| again > second | |
| second > restore | 성공 | emphasis |
| restore > next | |
| second > why | 실패 | security |

@steps id=recovery-steps
| r-clean | 프로세스·모듈 정리 | `y`로 답한 서버에서만 합니다. 되살리는 서비스를 멈추고 TERM, KILL, 모듈 언로드를 최대 3번 반복합니다. 프로세스가 남으면 설치하지 않습니다. | recovery-flow | clean |
| r-install | 첫 설치 | `.run -s`를 실행합니다. 앞에서 서비스를 멈췄다면 성공해도 다시 켭니다. | recovery-flow | install |
| r-reason | 실패 유형은? | 종료코드를 받지 못했거나 124·137이면 멈춥니다. 다른 종료코드이면 다시 정리합니다. | recovery-flow | reason |
| r-again | 다시 정리 | 승인한 서버는 프로세스와 모듈을 정리합니다. 승인하지 않은 서버는 NVIDIA 서비스·데몬과 모듈만 정리합니다. 이때 프로세스가 남거나 결과를 모르면 다시 설치하지 않습니다. | recovery-flow | again |
| r-second | 한 번 더 설치 | 같은 `.run`을 한 번 더 실행합니다. 결과를 모르거나 시간을 넘기면 원인 진단 없이 실패 처리합니다. | recovery-flow | second |
| r-restore | 멈춘 서비스 다시 켜기 | 정리하며 멈춘 서비스가 있으면 실패한 서버에서도 켭니다. 원격 작업의 결과를 모르면 켜지 않습니다. | recovery-flow | restore |
| r-why | 실패 원인 표시 | 화면의 `원인:` 줄과 호스트 로그에 남깁니다. | recovery-flow | why |

## GPU와 모듈은 어떻게 정리하나요? {#cleanup}

표의 “승인 필요”는 강제 종료 질문에 `y`로 답한 서버에서만 한다는 뜻입니다.[](source:kill-code)

| 막는 원인 | 시도하는 조치 | 승인 |
| --- | --- | --- |
| NVIDIA 서비스와 데몬 | 서비스를 멈추고, systemd 밖에서 실행한 데몬도 종료합니다.[](source:free-code) | 필요 없음 |
| GPU를 쓰는 프로세스 | `/dev/nvidia*`, NVIDIA의 `/dev/dri`와 메모리 매핑을 찾습니다. TERM을 보내고 10초 뒤에도 남으면 KILL을 보냅니다. | 승인 필요 {caution:작업이 끊김} |
| 자동으로 되살아나는 서비스 | GPU를 직접 쓰는 서비스와 화면 관리자를 멈춥니다. 프로세스가 되살아나면 그 프로세스를 직접 띄운 서비스도 멈춥니다. | 승인 필요 |
| 재시작 정책이 있는 컨테이너 | 다시 살아나면 `docker`나 `podman`으로 멈춥니다. | 승인 필요 |
| NVIDIA 콘솔 화면 | 콘솔을 잠시 분리하고 모듈을 내린 뒤 다시 연결합니다. | 필요 없음 |
| 의존 모듈이나 persistence mode | 의존하는 모듈부터 내립니다. 그래도 남으면 `nvidia-smi -pm 0` 뒤 다시 내립니다. | 필요 없음 |

@callout level=warning title="자동으로 해결하지 못하는 경우"
| D 상태 프로세스는 강제 종료할 수 없으므로, 계속 D 상태이면 재부팅해야 합니다. |
| 쿠버네티스, 스케줄러, SSH, cron 같은 공용 서비스는 멈추지 않습니다. 먼저 노드를 drain하거나 스케줄러에서 빼 두세요. |
| 직접 실행한 job은 다시 시작되지 않습니다. systemd 밖에서 실행한 NVIDIA 데몬도 이 도구가 다시 켜지 않습니다. |

## 실패 메시지가 나오면 어떻게 하나요? {#messages}

| 실패 메시지 | 뜻 | 할 일 |
| --- | --- | --- |
| `gpu in use(not killed)` | 강제 종료 질문에 `n`으로 답했습니다. | job을 끝내고 다시 실행합니다. |
| `gpu process kill failed` | 프로세스가 남았거나 정리 결과를 받지 못했습니다. | 원인과 서버 상태를 확인합니다. |
| `unload result unknown(no retry)` | 모듈을 내린 결과를 받지 못했습니다. | 원격 작업이 끝났는지 확인합니다. |
| `install result unknown(no retry)` | 설치 결과를 받지 못했습니다. | 설치가 아직 실행 중인지 먼저 확인합니다. |
| `install timeout(no retry)` | 38분을 넘겼거나 강제 종료됐습니다. | 설치 로그를 확인합니다. |
| `install failed(retry after unload)` | 두 번째 설치도 실패했습니다. | `원인:` 줄을 확인합니다. |
| `version mismatch(...)` | 설치 뒤 버전이 요청과 다릅니다. | 로드된 모듈과 라이브러리를 확인합니다. |
| `rpm driver(not removed)` | RPM 삭제 질문에 `y`로 답하지 않았습니다. | 삭제해도 되면 다시 실행해 `y`를 입력합니다. |
| `rpm remove failed` | RPM 드라이버를 삭제하지 못해 설치하지 않았습니다. | `원인:` 줄과 호스트 로그를 확인합니다. |
| `rpm remove result unknown` | 삭제 결과를 받지 못했습니다. | 삭제가 아직 실행 중인지 먼저 확인합니다. |
| `fm install failed` | 드라이버는 설치됐고 Fabric Manager 설치가 실패했습니다. | 호스트 로그를 확인하고 `s`로 골라 다시 설치합니다. |

## 취약한 드라이버 버전을 고르면 어떻게 되나요? {#security}

`gpu_install.sh`의 `SECURITY_FIXED`에 적은 NVIDIA 보안 공지의 조치 버전으로 판정합니다. 지금 값은 `580.196.11 595.112.13 620.70.10`이고, 공지 이름 `SECURITY_NOTE`는 `2026-12 NVIDIA 보안 공지 (CVE-2026-65152)`입니다. 새 공지가 나오면 이 두 줄만 고칩니다. `SECURITY_FIXED`를 비우면 판정하지 않습니다.

| 버전 메뉴의 표시 | 뜻 | 설치 전 y/n |
| --- | --- | --- |
| `[조치됨]` | 조치 버전 이상 | 묻지 않음 |
| `[취약 - 580.196.11 이상 필요]` | 같은 브랜치의 조치 버전보다 낮음 | 물음 |
| `[취약 - 이 브랜치는 수정 버전 없음]` | 조치 목록에 같은 브랜치가 없음 | 물음 |
| `[확인 필요]` | 조치 목록의 최신 브랜치보다 새 버전 | 묻지 않음 |

```text title="재설치 질문 다음에 나오는 확인"
[보안 경고] 2026-12 NVIDIA 보안 공지 (CVE-2026-65152) 에 조치되지 않는 버전입니다.
  580.178.04 : 3대 (gpu01 gpu02 gpu03)
조치 버전: 580.196.11 / 595.112.13 / 620.70.10 이상
그래도 설치할까요? (y/n):
```

`y`가 아니면 **아무것도 설치하지 않고** 끝냅니다. RHEL7 서버에는 조치 버전을 설치할 수 없어 RHEL8 이상으로 올리라는 안내가 나오며, 설치는 그대로 시도합니다.

## RPM으로 설치된 드라이버는 어떻게 처리하나요? {#rpm}

예전에 RPM으로 설치한 서버에는 `nvidia-uninstall`이 없습니다. 삭제할 패키지를 보여 주고 `위 N대의 rpm 드라이버를 삭제하고 설치할까요? (y/n)`를 한 번 묻습니다. `y`면 설치 파일 준비와 GPU job 종료 뒤, `.run` 실행 직전에 삭제합니다.

| 삭제하는 것 | 남기는 것 |
| --- | --- |
| 드라이버 RPM(`nvidia-driver`, `kmod-nvidia*`, `libnvidia-*` 등)과 여기에 의존하는 NVIDIA 드라이버 패키지 | CUDA toolkit(`cuda-toolkit*` 등) |
| fabricmanager RPM | DCGM |
| `/usr/lib/nvidia/alternate-install-*` 파일 | `nvidia-container-toolkit` 등 컨테이너 패키지 |

| 상황 | 결과 |
| --- | --- |
| 질문에 `y`가 아닌 답 | 그 서버만 삭제도 설치도 하지 않고 `rpm driver(not removed)`. 나머지는 설치합니다. |
| CUDA toolkit이 있음 | 경고합니다. 드라이버 RPM에 의존하면 드라이버 패키지만 `--nodeps`로 삭제합니다. |
| 요청 버전과 같은 버전이 RPM으로 설치됨 | 항상 건너뜁니다(`skip: 같은 버전 rpm 설치됨`). |

@callout level=warning title="삭제한 뒤 설치가 실패하면"
| 그 서버는 **드라이버가 없는 상태**가 됩니다. |
| 실제 RPM 설치 서버의 패키지 구성으로는 확인하지 못했습니다. 한 대로 먼저 시험하세요. |

## Fabric Manager는 언제 설치되나요? {#fabric-manager}

NVSwitch 장비이거나 기존에 fabricmanager가 있던 서버에, 드라이버 설치와 버전 확인 뒤 같은 버전을 설치합니다. NVSwitch가 없는 서버는 패키지만 설치하고 서비스는 켜지 않습니다.

파일은 `.run`과 같은 폴더에 `nvidia-fabricmanager-<드라이버버전>-1.el8.x86_64.rpm`(RHEL9는 `el9`) 이름으로 둡니다. 인터넷이 되는 PC에서 [RHEL8 저장소](https://developer.download.nvidia.com/compute/cuda/repos/rhel8/x86_64/)나 [RHEL9 저장소](https://developer.download.nvidia.com/compute/cuda/repos/rhel9/x86_64/)에서 받아 반입합니다. 드라이버 저장소 파일 `nvidia-driver-local-repo-rhel8-<드라이버버전>-1.0-1.x86_64.rpm`을 그대로 두어도 FM만 꺼내 설치합니다. RHEL8·9 파일은 서로 쓸 수 있고, 의존 패키지는 설치하는 동안만 `rhel.repo`를 켜서 받습니다.

| 상황 | 결과 |
| --- | --- |
| 파일이 있음 | `ok (FM 설치)` |
| 파일이 없음 | 드라이버만 설치하고 `FM 필요: 파일이름`을 표시합니다. |
| 620 계열 이상 | FM 은 nvidia-fabricmanager-direct 라 버전 번호가 드라이버와 다릅니다. 같은 드라이버 버전의 저장소 파일(nvidia-driver-local-repo-...) 안에 든 것만 설치하고, 대상 서버에 libnvidia-fmdrv.so.1 이 없으면 fm install failed 입니다. |
| 설치 실패 | `fm install failed`. 드라이버는 설치된 상태입니다. |

FM만 놓친 서버는 파일을 넣고 다시 실행한 뒤, 재설치 질문에서 `s`를 눌러 그 서버를 고릅니다. 같은 버전은 `a`로는 건너뜁니다.



## 다시 실행하기 전에 무엇을 확인하나요? {#checklist}

- [ ] NVSwitch 서버가 있으면 맞는 `nvidia-fabricmanager` RPM을 `.run`과 같은 폴더에 넣었는지 확인합니다.
- [ ] 대상 서버에서 이전 설치나 정리 작업이 실행 중이 아닌지 확인합니다.
- [ ] `LOG/history.log`에 `취소`나 `실패`로 남은 서버의 실제 드라이버 버전을 확인합니다.
- [ ] 화면의 `원인:` 줄과 `logs/<날짜시각>/<호스트>.log`를 확인합니다.
- [ ] `/run/gpu_install.stopped`가 있으면, 원격 작업이 끝난 뒤 적힌 서비스와 컨테이너를 확인하고 켭니다.
- [ ] 스케줄러에서 서버를 빼고 사용자에게 작업을 저장해 달라고 요청합니다.
- [ ] `fail_list.retry`를 다른 이름으로 복사한 뒤, 서버 1대로 먼저 실행합니다.
