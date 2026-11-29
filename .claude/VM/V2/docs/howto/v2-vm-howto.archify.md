# V2 VM 설치, 이렇게 따라 하면 됩니다 {#v2-vm-howto}

**파일을 준비하고 `./vm_setup.sh` 를 실행한 뒤, 화면의 질문에 답하면 됩니다.** 나머지 생성·설정·체크는 자동입니다.

- 비밀번호 등록은 처음 한 번만 합니다.
- 실행 전에 `-n` 으로 계획만 볼 수 있습니다.
- 중간에 멈추면 원인을 고치고 같은 명령을 다시 실행합니다.

@answer span=12 scope="Linux 서버의 V2 폴더 기준 · 예시 user 이름은 hong · 값은 모두 예시"
@meta locale=ko

## 1단계. 처음 한 번: 비밀번호 등록 {#step-password span=6}

```bash title="VMsetup 폴더에서 실행"
cd /home/V2/VMsetup
../passwd_update.sh
../passwd_update.sh -esxi
```

첫 줄은 vCenter 계정(기본 `lscsystems@vsphere.local`), 둘째 줄은 ESXi `root` 비밀번호를 암호 파일로 저장합니다. 등록하지 않으면 실행할 때 직접 입력합니다.

## 2단계. 대상 BM 목록 쓰기 {#step-bm span=6}

```text title="VMsetup/hong.txt (한 줄에 BM 하나)"
esxi-node-001.domain
esxi-node-002.domain
```

BM 이름은 FQDN 과 짧은 이름 모두 됩니다.

## 3단계. 포트그룹 목록 쓰기 {#step-vswitch span=6}

```text title="VMsetup/vswitch_hong.txt (BM  포트그룹  VLAN)"
esxi-node-001.domain  TST-CAE001-SAMP48c-QRST-cae-10-1-2-3  100
esxi-node-002.domain  TST-CAE001-SAMP48c-QRST-cae-10-1-2-3  100
```

포트그룹 이름의 `-cae-` 앞부분으로 스펙을 자동으로 찾습니다. 이름 자리에 IP 를 적으면 폴더명을 한 번 묻고 바꿔 줍니다.

## 4단계. 스펙 확인 {#step-spec span=6}

```text title="SPEC_DIR/<폴더명>/<폴더명>_spec.txt"
ht=on
cpu=4
mem=8
disk=100
shares-ev01=normal
cores=4
numa=4
affinity-ev01=affinity_ev01.txt
# 선택: pci-ev01=mellanox
```

만들 ev 마다 `affinity-evNN` 파일이 필요합니다. 스펙이 없으면 실행 중에 목록에서 `0` 을 골라 새로 입력합니다.

## 5단계. 계획만 먼저 확인 {#step-dryrun span=12}

```bash title="vCenter 는 바꾸지 않음"
./vm_setup.sh -u hong -n
```

OS 버전, 인프라, 할당 표까지 묻고, 실행 계획을 보여 준 뒤 끝납니다.

## 6단계. 실행하고 질문에 답하기 {#step-run span=12}

```bash title="실제 실행"
./vm_setup.sh -u hong
```

| 화면에 나오는 순서 | 내가 입력하는 것 |
| --- | --- |
| user 선택 (`-u` 를 안 줬을 때) | 번호, 목록에 없으면 `0` 후 이름 |
| `OS 버전 (예: 8.10):` | `8.10` |
| `인프라 입력 :` | 공백 없는 인프라 이름 |
| 폴더명 (`vswitch` 파일에 IP 를 적었을 때) | CAE 폴더명 |
| 스펙 선택 (자동으로 못 정한 BM 만) | 번호, 새 스펙은 `0` |
| 스펙·포트그룹 할당 표 확인 | 맞으면 `y`, 틀리면 `n` 후 번호 선택 |
| CAE 번호 변경 `(y/N)` | 안 바꾸면 Enter |
| vCenter 선택 | 번호, Enter = 이전 실행 vCenter |
| 비밀번호 (암호 파일이 없을 때) | vCenter 와 ESXi root 비밀번호 |
| 실행 계획 확인 후 진행 질문 | 계획이 맞으면 `y` |
| 라이선스 번호 (평가판 호스트가 있을 때) | 번호, 건너뛰려면 `q` |

`y` 를 입력한 뒤에는 진행 화면에서 ↑/↓ 로 단계를 고르고 Enter 로 로그를 봅니다. 다 끝나면 Enter 를 두 번 눌러 나갑니다.

## 7단계. 결과를 보고 대처하기 {#step-result span=12}

| 화면 결과 | 할 일 |
| --- | --- |
| `[일치]` {good:완료} | 몇 대를 골라 실제 설정을 직접 확인 |
| `[차이]` {caution:교정} | `cd /home/V2/vm-param-check-usability-improvement/vm-param-check` 후 `bash 01.vm_setting_check_insert.sh -u hong -fromSetup -fix` |
| 단계 `[실패]` {bad:중단} | Enter 로 로그 확인, 원인 수정 후 `./vm_setup.sh -u hong` 다시 실행 |
| PCI 재부팅 필요 {caution:대기} | 해당 호스트 재부팅 후 `bash run_hong/pci_resume_<번호>.sh` |

이미 있는 포트그룹과 VM 은 다시 만들지 않고 건너뜁니다.

## 필요할 때만 쓰는 옵션 {#options span=12}

| 옵션 | 효과 |
| --- | --- |
| `-v <IP>` | vCenter 를 직접 지정 |
| `-id <계정>` | 다른 vCenter 계정 사용 |
| `-del_affinity` | affinity 값을 삭제, 체크도 값이 없어야 정상 |
| `-del_lpage` | HugePage 값을 삭제, CPU 토폴로지는 적용 |
| 스펙에 `evNN_del_affinity=y` | 그 ev 만 affinity 제외 (`lpage` 도 같은 형식) |

## 전체 흐름도 {#flow span=12}

@diagram workflow source=flow.workflow.json id=install-flow title="V2 VM 설치 전체 흐름"

## 실행 전 점검 {#checklist span=12}

- [ ] 비밀번호를 등록했다
- [ ] `hong.txt` 와 `vswitch_hong.txt` 의 BM 이름이 같다
- [ ] 스펙에 ev 마다 `affinity-evNN` 이 있다
- [ ] `-n` 으로 계획을 확인했다
