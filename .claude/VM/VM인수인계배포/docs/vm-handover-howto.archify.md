# VM 자동 생성 도구, 이렇게 따라 하면 됩니다 {#vm-handover-howto}

**받은 폴더를 서버에 복사하고, 입력 파일 3개를 채운 뒤 `./vm_setup.sh` 를 실행하면 됩니다.** BM 등록부터 MAC 목록까지 한 번에 진행합니다.

- 실행 전에 `-n` 으로 계획만 볼 수 있고, 이때 vCenter 는 바뀌지 않습니다.
- 비밀번호는 시작할 때 vCenter 와 ESXi 를 한 번씩만 묻습니다.
- 중간에 멈추면 원인을 고치고 같은 명령을 다시 실행합니다. 이미 만든 포트그룹과 VM 은 건너뜁니다.
- 스펙 체크가 끝나면 설정값이 스펙과 같은지 알려 줍니다.

@answer scope="Rocky/RHEL 8 + bash · 받은 폴더 기준 · 주소와 이름은 모두 예시"
@meta locale=ko

## 한눈에: 이 도구는 무엇을 해 주나요? {#overview}

`vm_setup.sh` 하나가 아래 일곱 단계를 순서대로 실행합니다. VM 생성·설정 단계는 스펙마다 한 번씩 돌고, 라이선스 단계는 BM 전체에 대해 한 번 돕니다.

@workflow id=setup-flow title="vm_setup.sh 가 하는 일"
| lane prep | 준비 |
| lane build | VM 만들기 |
| lane finish | 마무리 |
| bm | BM 등록 | external | prep |
| pg | 포트그룹 생성 | backend | prep |
| vm | VM 생성·설정 | backend | build |
| lic | 라이선스 | backend | finish |
| tag | 태그 | backend | finish |
| chk | 스펙 체크 | backend | finish |
| mac | MAC 목록 | backend | finish |
| bm > pg | |
| pg > vm | |
| vm > lic | 스펙별 반복 후 |
| lic > tag | |
| tag > chk | |
| chk > mac | emphasis |

@steps id=setup-steps
| bm | BM 등록 | ESXi 호스트(BM)를 vCenter 의 `ESXI_FOLDER` 위치에 등록합니다. 이미 등록된 호스트는 통과합니다. | setup-flow | bm |
| pg | 포트그룹 생성 | `vswitch.txt` 의 포트그룹을 BM 에 만듭니다. 이미 있으면 건너뜁니다. | setup-flow | pg |
| vm | VM 생성·설정 | 스펙별로 VM 생성, MAC 조사, 전원 고성능, affinity, lpage, PCI 패스스루를 차례로 합니다. | setup-flow | vm |
| lic | 라이선스 | 평가판 호스트가 있을 때만 라이선스 번호를 묻습니다. `q` 로 건너뜁니다. | setup-flow | lic |
| tag | 태그 | 스펙에 `tag-*` 줄이 있을 때만 VM 에 태그를 붙입니다. | setup-flow | tag |
| chk | 스펙 체크 | 만든 VM 이 스펙과 같은지 `vm-param-check` 로 비교합니다. | setup-flow | chk |
| mac | MAC 목록 | `VM이름 MAC IP` 목록을 `run/mac_list.txt` 에 씁니다. | setup-flow | mac |

## 1단계. 준비물과 폴더 두기 {#step-prepare}

| 준비물 | 내용 |
| --- | --- |
| 서버 | Rocky/RHEL 8 (OS8), bash 4 이상. 이 서버에서 vCenter 와 ESXi 에 접속할 수 있어야 합니다. |
| 계정 | vCenter 로그인 계정, ESXi(BM) `root` 같은 계정과 비밀번호 |
| 받은 파일 | 아래 폴더 구조 그대로. 바이너리 13개와 스크립트 2개가 들어 있습니다. |

```text title="받은 폴더 구조 (폴더 이름은 자유)"
받은폴더/
├── vcenter.txt.example
├── SPEC_DIR/                                   # 스펙 폴더 (4단계에서 채움)
├── VMsetup/
│   ├── vm_setup.sh                             # 스크립트 1: 전체 실행
│   ├── worklist.txt.example
│   ├── vswitch.txt.example
│   ├── main_conn-source/main_conn
│   ├── vswitch_setting-source/vswitch_setting
│   ├── vm_create-source/vm_create
│   ├── mac_info-source/mac_info
│   ├── power_setting-source/power_setting
│   ├── affinity_setting-source/affinity_setting
│   ├── lpage_setting-source/lpage_setting
│   ├── pci_passthrough-source/pci_passthrough
│   ├── license_assign-source/license_assign
│   ├── tag_setting-source/tag_setting
│   ├── nic_assign-source/nic_assign
│   └── numa_preferht_setting-source/numa_preferht_setting
└── vm-param-check-usability-improvement/
    └── vm-param-check/
        ├── 01.vm_setting_check_insert.sh       # 스크립트 2: 단독 체크·교정
        ├── vm-param-check                      # 바이너리 (스펙 해석·체크)
        └── vm_list.txt.example
```

폴더를 서버에 통째로 복사한 뒤 실행 권한을 줍니다. 폴더 구조와 이름은 바꾸지 마세요. 스크립트가 상대 경로로 서로를 찾습니다.

```bash title="받은 폴더에서 실행 — 바이너리 13개 + 스크립트 2개"
cd 받은폴더
chmod +x VMsetup/vm_setup.sh VMsetup/*-source/* \
  vm-param-check-usability-improvement/vm-param-check/vm-param-check \
  vm-param-check-usability-improvement/vm-param-check/01.vm_setting_check_insert.sh
ls -l VMsetup/*-source/* | wc -l    # 12 가 나오면 정상 (vm-param-check 는 별도)
```

## 2단계. 실행할 때 입력할 값 {#step-variables}

계정과 등록 위치 3개는 **실행할 때 화면에서 묻습니다.** 스크립트를 고칠 필요가 없습니다. 빈 값을 넣으면 다시 묻습니다.

| 질문 (변수) | 의미 | 예시 | 미리 적어 두면 |
| --- | --- | --- | --- |
| vCenter 로그인 계정 (`VC_ID`) | vCenter 에 로그인할 계정. `-id` 옵션으로 넘겨도 됩니다. | `administrator@vsphere.local` | 묻지 않음 |
| ESXi(BM) 계정 (`ESXI_ID`) | BM 을 vCenter 에 등록할 때 쓰는 ESXi 계정. 보통 root 입니다. | `root` | 묻지 않음 |
| 등록할 클러스터/폴더 (`ESXI_FOLDER`) | BM 을 등록할 vCenter 폴더/클러스터 이름. 호스트 및 클러스터 화면의 이름입니다. | `Cluster01` | 묻지 않음 |
| `ESXI_DOMAIN` (선택, 묻지 않음) | worklist 의 짧은 BM 이름을 FQDN 으로 못 찾을 때 뒤에 붙일 도메인 | `example.com` | 비워도 정상 동작. vCenter DNS 에 BM 이름이 등록돼 있으면 필요 없습니다 |
| `MAC_DOMAIN` (선택, 묻지 않음) | MAC 목록의 IP 를 DNS 로 찾을 때, VM 이름으로 못 찾으면 한 번 더 붙일 도메인 | `example.com` | 비워도 VM 이름 그대로 조회하고 정상 동작 |

매번 같은 값을 입력하기 번거로우면 `VMsetup/vm_setup.sh` 맨 위 설정 블록의 따옴표 안에 적어 둡니다. 적어 둔 값은 묻지 않습니다. `01.vm_setting_check_insert.sh` 도 vCenter 계정을 실행할 때 묻고, 맨 위 `VC_ID` 에 적어 두면 묻지 않습니다.

```bash title="(선택) 값을 미리 적어 두기 — VMsetup 폴더에서"
sed -i 's|^VC_ID=""|VC_ID="administrator@vsphere.local"|' vm_setup.sh
sed -i 's|^ESXI_ID=""|ESXI_ID="root"|' vm_setup.sh
sed -i 's|^ESXI_FOLDER=""|ESXI_FOLDER="Cluster01"|' vm_setup.sh
grep -n -E '^(VC_ID|ESXI_ID|ESXI_FOLDER|ESXI_DOMAIN|MAC_DOMAIN)=' vm_setup.sh
```

## 3단계. 입력 파일 쓰기 {#step-inputs}

`.example` 파일을 복사해서 값을 바꿉니다. 세 파일 모두 `#` 뒤는 주석이고 빈 줄은 무시합니다.

```bash title="받은 폴더에서 실행"
cp VMsetup/worklist.txt.example VMsetup/worklist.txt
cp VMsetup/vswitch.txt.example  VMsetup/vswitch.txt
cp vcenter.txt.example          vcenter.txt
```

```text title="VMsetup/worklist.txt — VM 을 만들 BM, 한 줄에 하나"
esxi-node-001.example.local
esxi-node-002.example.local
esxi-node-003.example.local   # 줄 끝 주석도 가능
```

BM 이름은 `vswitch.txt` 첫 칸과 똑같이 적어야 포트그룹이 연결됩니다. VM 이름은 BM 이름의 첫 점(`.`) 앞부분에 `evNN` 을 붙여 만듭니다. 예를 들어 `esxi-node-001` 의 첫 VM 은 `esxi-node-001ev01` 입니다.

```text title="VMsetup/vswitch.txt — BM  포트그룹  VLAN (공백 또는 탭으로 구분)"
esxi-node-001.example.local  TST-CAE001-SAMP48c-QRST-cae-192-0-2-11  100
esxi-node-001.example.local  TST-CAE001-SAMP48c-QRST-cae-192-0-2-12  200
esxi-node-002.example.local  TST-CAE001-SAMP48c-QRST-cae-192-0-2-21  100
esxi-node-003.example.local  TST-CAE001-SAMP48c-QRST-cae-192-0-2-31  100
```

포트그룹 이름은 `<스펙폴더명>-cae-a-b-c-d` 로 짓습니다. `a b c d` 는 숫자 4개(각 1~3자리)이고 보통 IP 의 네 칸을 씁니다.

- 이유: 스크립트가 이름 끝의 `-cae-a-b-c-d` 를 떼고 남은 앞부분을 `SPEC_DIR` 의 스펙 폴더명으로 읽어, 그 BM 에 쓸 스펙을 자동으로 고릅니다.
- 한 BM 에 포트그룹을 여러 줄 적으면 VM 의 네트워크 어댑터 1 후보가 됩니다. 3칸이 안 되는 줄은 경고를 내고 무시합니다.
- 규칙에 맞는 포트그룹이 없거나 한 BM 의 포트그룹이 서로 다른 스펙을 가리키면, 스펙을 목록에서 직접 고르게 됩니다.

```text title="vcenter.txt — vCenter 주소, 한 줄에 하나 (받은 폴더 바로 아래)"
192.0.2.10
192.0.2.11
```

한 줄뿐이면 묻지 않고 그 vCenter 를 자동으로 씁니다. 여러 줄이면 번호로 고르고, `0` 은 직접 입력입니다. `-v <vCenter>` 로 주소를 직접 줄 수도 있습니다.

## 4단계. SPEC_DIR 에 스펙 준비하기 {#step-spec}

스펙은 VM 한 종류의 설계도입니다. CPU, 메모리, 디스크, affinity 등을 적고, `vm_setup.sh` 와 `vm-param-check` 가 같은 파일을 읽습니다.

```text title="SPEC_DIR 구조 — 폴더 이름과 스펙 파일 이름이 같아야 합니다"
SPEC_DIR/
└── TST-CAE001-SAMP48c-QRST/
    ├── TST-CAE001-SAMP48c-QRST_spec.txt     # 스펙 정의 (폴더명 + _spec.txt)
    ├── affinity_ev01.txt                    # ev01 의 affinity
    └── affinity_ev02.txt                    # ev02 의 affinity
```

폴더 이름은 하이픈(`-`)으로 나눈 4조각입니다. 예: `TST-CAE001-SAMP48c-QRST`.

- 2번째 조각은 `CAE` 또는 `LSI` 뒤에 숫자가 붙습니다. 숫자는 달라도 같은 스펙으로 찾습니다.
- 1, 3, 4번째 조각이 다르면 다른 스펙입니다. 차수만 다른 폴더를 둘 만들면 같은 스펙으로 보이므로 만들지 마세요.

```text title="TST-CAE001-SAMP48c-QRST_spec.txt — 예시 (# 뒤는 주석)"
ht=on

# --- ev01 (필수) ---
cpu=4
mem=8
disk=100
shares-ev01=normal
cores=4
numa=4
affinity-ev01=affinity_ev01.txt

# --- ev02 (선택) ---
cpu-ev02=2
mem-ev02=4
disk-ev02=50
shares-ev02=4000
cores-ev02=2
numa-ev02=2
affinity-ev02=affinity_ev02.txt

# pci-ev01=mellanox
# tag-DEPT_NAME=영업팀
```

```text title="affinity_ev01.txt — vCPU 번호 = 쓸 수 있는 물리 CPU 목록"
sched.vcpu0.affinity=0,1
sched.vcpu1.affinity=2,3
sched.vcpu2.affinity=4,5
sched.vcpu3.affinity=6,7
```

## 4단계 보충. 새 스펙은 비슷한 스펙을 복사해서 만듭니다 {#step-spec-new}

```bash title="SPEC_DIR 에서 실행 — 폴더와 스펙 파일 이름을 함께 바꿉니다"
cd SPEC_DIR
cp -r TST-CAE001-SAMP48c-QRST TST-CAE002-SAMP48c-WXYZ
cd TST-CAE002-SAMP48c-WXYZ
mv TST-CAE001-SAMP48c-QRST_spec.txt TST-CAE002-SAMP48c-WXYZ_spec.txt
vi TST-CAE002-SAMP48c-WXYZ_spec.txt     # 값과 affinity 파일 이름을 바꿈
```

빈 틀부터 만들려면 `vm-param-check` 의 `-initFolder` 와 `-template` 을 쓸 수도 있습니다. 만든 뒤 affinity 파일이 폴더에 있는지 `ls` 로 확인하세요.

```bash title="vm-param-check 폴더에서 실행 (선택)"
cd vm-param-check-usability-improvement/vm-param-check
./vm-param-check -specRoot=../../SPEC_DIR -initFolder="TST-CAE002-SAMP48c-WXYZ" -template="TST-CAE001-SAMP48c-QRST"
```

## 4단계 보충. 스펙 키 정리 {#step-spec-keys}

ev02 이후는 키 끝에 `-ev02` 처럼 번호를 붙입니다. ev01 은 번호 없이도 쓸 수 있습니다. ev 는 ev01 부터 연속으로 적고, 적은 ev 수만큼 BM 마다 VM 이 만들어집니다.

| 키 | 의미 | 예 |
| --- | --- | --- |
| `ht` | 하이퍼스레딩. 체크에만 쓰고 VM 생성에는 쓰지 않습니다. | `ht=on` |
| `cpu` `cpu-ev02` | vCPU 수 | `cpu=4` |
| `mem` `mem-ev02` | 메모리(GB) | `mem=8` |
| `disk` `disk-ev02` | 디스크(GB). 쉼표 목록이면 VM 은 첫 값으로 만들고, 체크는 하나만 맞아도 OK | `disk=1024,1026` |
| `shares-ev01` `shares-ev02` | Shares. 숫자 또는 `normal`. 쉼표 목록이면 VM 은 첫 값으로 만듭니다. | `shares-ev01=4000` |
| `cores` `cores-ev02` | 소켓당 코어 수. cpu 가 이 값으로 나누어떨어져야 합니다. | `cores=4` |
| `numa` `numa-ev02` | NUMA 노드당 vCPU 수. cpu 가 이 값으로 나누어떨어져야 합니다. | `numa=4` |
| `affinity-ev01` `affinity-ev02` | affinity 파일. ev 마다 필수이고 여러 ev 가 같은 파일을 써도 됩니다. | `affinity-ev01=affinity_ev01.txt` |
| `pci-ev01` `pci-ev02` | PCI 패스스루 벤더: `mellanox`, `nvidia`, VendorId, 장치 이름 일부. 값에 공백 불가. | `pci-ev01=mellanox` |
| `tag-DEPT_NAME` `tag-PURPOSE` `tag-VM_TYPE` | VM 사용자 지정 특성. 값만 쓰면 모든 ev, `ev01:DB, ev02-ev03:WAS` 처럼 ev 별로도 적습니다. 값에 공백, 쉼표, 콜론은 불가. | `tag-PURPOSE=ev01:DB, ev02-ev03:WAS` |
| `ev01_del_affinity` `ev01_del_lpage` | 그 ev 만 affinity 또는 HugePage 설정을 지웁니다. 값은 `y` 만 씁니다. | `ev01_del_affinity=y` |
| `all_del_affinity` `all_del_lpage` | 모든 ev 에 같은 동작 | `all_del_lpage=y` |

`cores` 줄이 없으면 lpage 단계를 건너뛰고, 스펙 체크에는 ev01 의 `cores` 와 `numa` 가 필요합니다. 태그를 쓰려면 vCenter 에 사용자 지정 특성 `DEPT_NAME`, `PURPOSE`, `VM_TYPE` 이 미리 있어야 합니다.

## 5단계. 실행하기 {#step-run}

먼저 `-n` 으로 계획만 봅니다. 스펙과 포트그룹 할당, 실행 계획을 보여 주고 끝나며 vCenter 는 바꾸지 않습니다. 계획이 맞으면 `-n` 을 빼고 실제로 실행합니다.

```bash title="VMsetup 폴더에서 실행"
cd VMsetup
./vm_setup.sh -n       # 1) 계획만 확인 (vCenter 변경 없음)
./vm_setup.sh          # 2) 실제 실행
```

| 옵션 | 효과 |
| --- | --- |
| `-n` | 확인만 하고 종료. vCenter 를 바꾸지 않습니다. |
| `-v <vCenter>` | vCenter 주소를 직접 지정 (환경변수 `VC_IP` 도 가능). 없으면 `vcenter.txt` 에서 고릅니다. |
| `-id <계정>` | vCenter 계정. 맨 위 `VC_ID` 대신 씁니다. |
| `-s <dir>` | SPEC_DIR 경로. 기본은 받은 폴더의 `SPEC_DIR` 입니다. |
| `-w <vswitch>` | 포트그룹을 만들 가상 스위치. 기본은 `vSwitch0` 입니다. |
| `-c <n>` | vswitch, affinity, lpage, pci 단계의 동시 처리 수 |
| `-del_affinity` | affinity 를 설정 대신 삭제. 스펙 체크는 값이 없어야 OK 로 봅니다. |
| `-del_lpage` | HugePage 설정만 삭제. CPU 토폴로지는 평소처럼 적용합니다. |
| `-h` | 도움말 |

실제 실행에서 화면에 나오는 질문은 아래 순서입니다.

| 화면 | 입력 |
| --- | --- |
| vCenter 계정 · ESXi 계정 · 등록할 클러스터/폴더 (맨 위에 적어 두지 않았을 때) | 2단계 표의 값. 빈 값이면 다시 묻습니다. |
| 스펙 선택 (자동으로 못 정한 BM 만) | 목록 번호. 맞는 게 없으면 `0` 을 고르면 멈추고 안내가 나옵니다. |
| 스펙·포트그룹 할당이 맞습니까? | 맞으면 `y`. 틀리면 `n` 을 입력하고 번호로 다시 고릅니다. 한 BM 의 모든 VM 에 같은 포트그룹은 `a1` 처럼 입력합니다. |
| vCenter 선택 (`vcenter.txt` 가 여러 줄일 때) | 목록 번호 |
| `<VC_ID> 비밀번호:` | vCenter 비밀번호. 화면에 보이지 않습니다. |
| `ESXi <ESXI_ID> 비밀번호` | ESXi 비밀번호. BM 을 등록할 때 씁니다. |
| 진행할까요? | 계획이 맞으면 `y`. 이때부터 vCenter 가 실제로 바뀝니다. |
| 라이선스 번호 (평가판 호스트가 있을 때) | 적용할 라이선스 번호. 건너뛰려면 `q` |

비밀번호는 여기서 한 번씩만 입력하고, 이후 단계에는 자동으로 넘깁니다. 시작할 때 vCenter 로그인을 읽기 전용으로 먼저 확인하므로, 비밀번호가 틀리면 아무것도 바꾸기 전에 멈춥니다.

`y` 를 입력하면 단계별 진행 모니터가 열립니다. 터미널이 아니거나 `VMSETUP_MONITOR=0` 이면 모니터 없이 줄줄이 출력합니다.

| 키 | 동작 |
| --- | --- |
| ↑ ↓ (또는 `k` `j`) | 단계 이동 |
| Enter | 그 단계의 실행 결과(로그) 보기. 로그 화면에서는 ↑ ↓ PgUp PgDn 으로 스크롤하고, Enter 로 목록에 돌아옵니다. |
| `[종료]` 줄에서 Enter 두 번 | 모니터를 닫고 최종 요약을 출력합니다. 다 끝나면 커서가 `[종료]` 에 있습니다. |
| Ctrl+C 를 5초 안에 3번 | 실행 중인 도구를 끝내고 종료합니다 (종료코드 130). 1, 2번째는 안내만 나옵니다. |

라이선스 단계에서는 모니터가 잠시 꺼지고 선택 화면이 나옵니다. 끝나면 모니터로 돌아옵니다.

## 6단계. 결과 보기 {#step-result}

결과는 모두 `VMsetup/run/` 에 쌓입니다. 다시 실행하면 `logs/` 와 `mac_list.txt` 는 새로 만들어집니다.

| 파일 | 내용 |
| --- | --- |
| `mac_list.txt` | 만든 VM 의 `VM이름 MAC IP` 목록 |
| `plan.txt` | 실행 계획 |
| `logs/` `run.log` | 단계별 로그, 전체 로그 |
| `check_summary.txt` | 스펙 체크 요약 |
| `check_<번호>.log` `check_<번호>.csv` | 스펙별 체크 상세 |
| `pci_resume_<번호>.sh` | PCI 때문에 호스트 재부팅이 필요할 때만 생기는 이어하기 스크립트 |

```text title="run/mac_list.txt — 한 줄에 VM이름 MAC IP (머리줄 없음)"
esxi-node-001ev01 00:50:56:aa:bb:01 192.0.2.101
esxi-node-001ev02 00:50:56:aa:bb:02 -
```

IP 칸은 VM 이름을 DNS 와 `/etc/hosts` 에서 조회해 채웁니다. 이름으로 못 찾으면 `MAC_DOMAIN` 을 붙여 한 번 더 찾습니다. 그래도 없으면 `-` 입니다.

스펙 체크 결과는 최종 요약과 `check_summary.txt` 에 한 줄씩 나옵니다.

| 요약 | 뜻 | 할 일 |
| --- | --- | --- |
| `[OK]` | VM 모두 설정값이 스펙과 같음 | 몇 대를 골라 vSphere Client 에서 직접 확인 |
| `[FAIL]` | 스펙과 다른 VM 이 있음 | `check_<번호>.log` 를 보고 아래 교정 실행 |
| `[건너뜀]` `[미완료]` | 체크하지 못함 | ev01 의 `cores`, `numa` 가 있는지, 로그를 확인 |

다시 체크하거나 고칠 때는 `01.vm_setting_check_insert.sh` 를 씁니다. 이 스크립트는 비밀번호를 한 번 묻습니다.

```bash title="vm-param-check 폴더에서 실행 — 방금 vm_setup.sh 로 만든 VM 체크"
cd vm-param-check-usability-improvement/vm-param-check
bash 01.vm_setting_check_insert.sh -fromSetup          # 체크만 (결과: result_<번호>.csv)
bash 01.vm_setting_check_insert.sh -fromSetup -fix     # 스펙과 다른 항목을 교정 (변경 직전에 y/N 확인)
```

예전에 만든 VM 을 따로 체크하려면 `vm_list.txt` 를 만듭니다. 이때 스펙 폴더명은 `-specFolder` 로 주면 질문 없이 진행합니다.

```bash title="단독 체크 — VM 이름 목록으로 (vm-param-check 폴더)"
cp vm_list.txt.example vm_list.txt     # VM 이름을 한 줄에 하나씩 적음
bash 01.vm_setting_check_insert.sh -specFolder TST-CAE001-SAMP48c-QRST
# 옵션: -id <계정>  -fix  -expectNoLpage  -expectNoAffinity
```

PCI 패스스루 때문에 호스트 재부팅이 필요하면 화면에 `호스트 재부팅이 필요한 BM` 경고가 나오고 실행은 계속됩니다. 해당 호스트를 재부팅한 뒤 이어하기 스크립트를 실행합니다. 비밀번호를 한 번 묻고, 이미 연결한 VM 은 건너뜁니다. 그때까지 스펙 체크의 PCI 항목은 FAIL 로 나올 수 있습니다.

```bash title="재부팅 후 이어하기 (경고에 나온 경로 그대로)"
bash VMsetup/run/pci_resume_1.sh
```

## 문제 해결 {#troubleshooting}

| 화면 메시지 | 원인과 조치 |
| --- | --- |
| `[오류] <BM> 에 맞는 스펙이 SPEC_DIR 에 없습니다.` 다음 줄에 `SPEC_DIR:` 경로 | 그 경로 아래에 스펙이 없습니다. 화면에 나온 예시 스펙이나 4단계를 참고해 비슷한 스펙 폴더를 복사해 추가한 뒤 다시 실행합니다. |
| `vCenter 비밀번호가 맞지 않습니다.` | 계정 비밀번호가 만료되었거나 잠기지 않았는지 vSphere Client 로 직접 로그인해 확인합니다. 틀린 비밀번호로 반복하면 계정이 잠길 수 있습니다. |
| `ESXi 비밀번호가 맞지 않습니다.` | ESXi root 계정이 잠기지 않았는지 Host Client 로그인이나 ESXi 셸의 `pam_tally2`, `faillock` 으로 확인한 뒤 다시 실행합니다. |
| `<이름> 에 실행 권한이 없습니다: chmod +x <경로>` | 1단계의 `chmod +x` 를 다시 실행합니다. 01 스크립트는 `vm-param-check 실행파일이 없거나 실행 권한이 없습니다` 로 알려 줍니다. |
| `BM 목록 파일이 없습니다` / `포트그룹 파일이 없습니다` | `VMsetup/worklist.txt`, `VMsetup/vswitch.txt` 를 `.example` 에서 복사해 만듭니다. |
| 포트그룹 생성 단계 `[실패]`, `호스트 '<BM>' 네트워크 시스템(vSwitch)을 구성할 수 없습니다.` | 호스트가 disconnected 이거나 라이선스가 만료됐을 때 흔합니다. vSphere Client 에서 호스트 연결 상태와 라이선스를 확인하고 고친 뒤 같은 명령을 다시 실행합니다. 이미 만든 포트그룹은 건너뜁니다. |
| `affinity-evNN 이 스펙에 없습니다` | ev 마다 `affinity-evNN` 줄이 필요합니다. 스펙에 줄을 추가합니다. |
| `mac_list.txt` 의 IP 가 `-` | DNS 나 `/etc/hosts` 에 VM 이름이 없습니다. VM 이름을 등록하거나 `MAC_DOMAIN` 을 채우고, 필요하면 목록의 IP 만 직접 채웁니다. |

## 실행 전 점검 {#checklist}

- [ ] `chmod +x` 를 했고 폴더 구조를 바꾸지 않았다
- [ ] vCenter 계정, ESXi 계정, 등록할 클러스터/폴더 이름을 알고 있다 (실행할 때 입력)
- [ ] `worklist.txt` 와 `vswitch.txt` 의 BM 이름이 똑같다
- [ ] 포트그룹 이름이 `<스펙폴더명>-cae-a-b-c-d` 규칙이다
- [ ] 스펙에 ev 마다 `affinity-evNN` 이 있다
- [ ] `./vm_setup.sh -n` 으로 계획을 확인했다
