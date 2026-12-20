# VM 이관·전환 작업자 실행 가이드

입력 파일 4종과 `SPEC_DIR`을 맞춘 뒤 `vm_setup.sh`로 VM을 생성하고 `01.vm_setting_check_insert.sh`로 설정을 검증·교정합니다.

- **사전 준비**: `vcenter.txt`, `worklist.txt`, `vswitch.txt`, `vm_list.txt`와 `SPEC_DIR` 구조를 배포 폴더에 맞춥니다.
- **VM 생성·설정**: `vm_setup.sh`로 스펙·포트그룹·vCenter를 대화형으로 확인하고 진행 모니터에서 단계별 결과를 봅니다.
- **단독 점검·교정**: `01.vm_setting_check_insert.sh`로 읽기 전용 점검을 수행하고, 필요할 때 `-fix` 이중 확인 후 재검증 CSV를 확인합니다.

> **오프라인 인터랙티브 버전**: 같은 폴더의 [vm-handover-guide.html](vm-handover-guide.html)을 브라우저로 열면 다이어그램 탐색·단계 강조 기능이 포함된 단일 HTML 가이드를 오프라인으로 볼 수 있습니다.

> [!NOTE]
> **예시 값 및 캡처 환경 안내**
>
> 본 문서의 IP·호스트명·계정·스펙명(`192.0.2.10`, `esxi-node-001.example.local`, `TST-CAE001-SAMP48c-QRST` 등)은 모두 가짜 예시입니다.
> 터미널 스크린샷은 vCenter 미연결 로컬 모의 환경(Windows Git Bash ConPTY)에서 원본 셸 스크립트를 실행해 캡처했습니다.
> 실행 환경에 Linux가 없어 `result.csv`·`result_summary.csv`의 정확한 컬럼 순서, `-fix` 변경 미리보기 양식, `vm_list.txt`의 CRLF/BOM 처리, 라이선스 표 간격은 UI 문자열 기준 모의 예시이며 실제 Linux vCenter 환경에서는 미검증입니다.
> 일부 원본 터미널 캡처에는 내부 단계 식별자가 그대로 찍히지만, 본문·표·다이어그램·캡션은 평이한 한국어 단계명만 사용합니다.

---

## 1-1. 배포 폴더 구조와 스펙 폴더 규칙

두 스크립트가 같은 `vcenter.txt`와 `SPEC_DIR`을 공유하도록 아래 배포 폴더 배치를 기준으로 삼습니다. 저장소의 `SPEC_DIR`에는 자리표시자만 있으므로 실제 스펙 폴더는 작업 전 따로 배치합니다.

```text
deploy/                                    # 배포 루트
├── vcenter.txt                            # 공용 vCenter 목록
├── SPEC_DIR/                              # 공용 스펙 루트
│   └── TST-CAE001-SAMP48c-QRST/
│       ├── TST-CAE001-SAMP48c-QRST_spec.txt
│       ├── affinity_ev01.txt
│       └── affinity_ev02.txt
├── VMsetup/
│   ├── vm_setup.sh
│   ├── worklist.txt
│   ├── vswitch.txt
│   └── run/                               # 실행 산출물·mac_list.txt
└── vm-param-check-usability-improvement/
    └── vm-param-check/
        ├── 01.vm_setting_check_insert.sh
        ├── vm_list.txt
        ├── result.csv
        └── result_summary.csv
```

### 탐색 우선순위

| 항목 | 1순위 | 2순위 |
| --- | --- | --- |
| `SPEC_DIR` | `vm-param-check-usability-improvement/vm-param-check/SPEC_DIR` | `<deploy>/SPEC_DIR` (`vm_setup.sh`는 `-s <경로>`로 직접 지정 가능) |
| `vcenter.txt` | `<deploy>/vcenter.txt` (권장) | `vm-param-check-usability-improvement/vm-param-check/vcenter.txt` |

### 스펙 폴더(`SPEC_DIR`) 필수 규칙

- `SPEC_DIR` 경로가 없으면 두 스크립트 모두 즉시 오류로 종료합니다.
- 각 스펙은 `<SPEC_DIR>/<폴더명>/<폴더명>_spec.txt` 형식이어야 목록에 나타납니다. 폴더명과 파일명 접두어를 반드시 같게 맞춥니다.
- 폴더명은 하이픈(`-`) 구분 4개 레코드이며, 2번째 레코드가 `CAE<숫자>` 또는 `LSI<숫자>` 형식이어야 자동 매칭 규칙과 호환됩니다.
- 자동 매칭 시 폴더명의 `CAE` 번호는 무시하므로 번호만 달라도 같은 스펙으로 인식합니다.
- `ev01` 필수 항목은 `cpu-ev01`, `mem-ev01`, `disk-ev01`, `shares-ev01`입니다.
- 각 `evNN`의 `cpu`, `mem`, `disk`는 양의 정수여야 합니다(`disk`/`shares`가 콤마 구분 복수값이면 첫 값 사용). `shares`는 양의 정수 또는 `normal`(오타 `nomal` 허용)을 씁니다.
- `cores-evNN`과 `numa-evNN`을 적었다면 양의 정수여야 하며, `cpu`가 각각 나누어떨어져야 합니다.
- `ev01`에 `cores` 또는 `numa`가 없으면 VM 생성은 계속되지만, 생성 직후 스펙 체크 단계는 경고 후 건너뜁니다.
- `affinity-evNN=<파일>`은 모든 `evNN`에 지정하고 실제 파일을 스펙 폴더 안에 두어야 합니다. 누락 시 자동 매칭에서 빠지거나 실행이 중단됩니다.
- `pci-evNN=<벤더>`가 있을 때만 PCI 패스스루 단계를, `tag-DEPT_NAME-evNN`·`tag-PURPOSE-evNN`·`tag-VM_TYPE-evNN`이 있을 때만 태그 설정 단계를 실행합니다.
- 맞는 스펙이 없거나 선택 목록에서 `0`을 고르면 `SPEC_DIR` 경로와 예시 스펙 안내를 출력하고 종료합니다.

![배포 폴더 구조, SPEC_DIR 예시 스펙 폴더, 입력 텍스트 파일 4종 내용을 확인한 모의 터미널 화면](shots/01-dir-layout.png)

*사전 준비 확인 예시: 필수 스크립트·입력 파일 4종 위치, 스펙 폴더 내부 구성, 가짜 입력 데이터.*

---

## 1-2. 입력 파일 4종 형식과 자동 매칭 규칙

`vm_setup.sh`는 `vcenter.txt`, `worklist.txt`, `vswitch.txt`의 CRLF(`\r`), UTF-8 BOM, `#` 주석, 앞뒤 공백, 빈 줄을 자동 제거합니다. `vm_list.txt`는 안전을 위해 **UTF-8 LF, BOM 없음**으로 저장합니다(CRLF/BOM 처리 미검증).

| 파일 | 위치 | 한 줄 형식 및 핵심 규칙 |
| --- | --- | --- |
| `vcenter.txt` | `<deploy>/vcenter.txt` | `<vCenter 주소>`. 첫 단어만 사용합니다. 1줄뿐이면 자동 선택하고, 2줄 이상이면 번호를 선택합니다(`0`은 직접 입력). |
| `worklist.txt` | `VMsetup/worklist.txt` | `<BM 이름>`. 첫 단어만 사용합니다. `vswitch.txt` 첫 칸과 정확히 일치해야 하며, 비어 있으면 오류 종료합니다. 짧은 이름은 스크립트 상단 `ESXI_DOMAIN` 설정이 필요합니다. |
| `vswitch.txt` | `VMsetup/vswitch.txt` | `<BM> <포트그룹명> <VLAN>` (공백/탭 3칸, 4번째 칸 이후 무시). 3칸 미만이면 경고 후 줄을 무시합니다. 같은 BM+포트그룹 중복 줄은 피합니다. |
| `vm_list.txt` | `vm-param-check-usability-improvement/vm-param-check/vm_list.txt` | `<VM 이름>`. vCenter에 표시되는 VM 이름과 정확히 일치시킵니다. 체크 스크립트 단독 실행 시 필수입니다. |

### 복사해서 쓰는 예시 입력 파일 (가짜 값)

**`vcenter.txt`**

```text
192.0.2.10
192.0.2.11
```

**`VMsetup/worklist.txt`**

```text
esxi-node-001.example.local
esxi-node-002.example.local
```

**`VMsetup/vswitch.txt`**

```text
esxi-node-001.example.local  TST-CAE001-SAMP48c-QRST-cae-192-0-2-11  100
esxi-node-002.example.local  TST-CAE001-SAMP48c-QRST-cae-192-0-2-21  100
```

**`vm-param-check-usability-improvement/vm-param-check/vm_list.txt`**

```text
esxi-node-001ev01
esxi-node-001ev02
esxi-node-002ev01
```

### 이름·포트그룹 자동 매칭 규칙

| 대상 | 규칙 | 동작 방식 |
| --- | --- | --- |
| VM 이름 | `<BM 첫 점(.) 앞부분>ev<NN>` | `ev01`, `ev02`처럼 두 자리 0 채움으로 생성합니다(`esxi-node-001ev01`). |
| 포트그룹 → 스펙 추출 | `<스펙폴더명>-cae-<a>-<b>-<c>-<d>` | `cae`는 대소문자 무관, `a~d`는 1~3자리 숫자입니다. 규칙 불일치나 복수 스펙 혼재 시 수동 선택을 묻습니다. |
| 어댑터 1 포트그룹 | BM별 후보 개수와 스펙 일치 여부 | 후보가 1개면 자동 할당합니다. 여러 개면 스펙 일치 후보가 정확히 1개일 때만 자동 할당합니다. |

---

## 2-1. `vm_setup.sh` 실행 흐름과 기본 옵션

`VMsetup` 폴더로 이동해 `vm_setup.sh`를 실행합니다. 처음 실행하거나 변경 범위를 점검할 때는 `-n` 옵션으로 vCenter 변경 없이 실행 계획만 먼저 봅니다.

```bash
cd <deploy>/VMsetup
bash vm_setup.sh
# 변경 없이 실행 계획만 사전 확인
bash vm_setup.sh -n
```

```mermaid
flowchart LR
  subgraph S1["사전 확인"]
    acct["계정·스펙 확인"]
    plan["vCenter·계획 확인"]
    auth{"로그인 확인?"}
  end
  subgraph S2["생성·설정"]
    host_pg["호스트·포트그룹"]
    vm_cfg["VM·전원·affinity"]
    lpage_pci["lpage·PCI"]
  end
  subgraph S3["후속·마무리"]
    lic_tag["라이선스·태그"]
    chk["스펙 체크"]
    mac["MAC 목록 출력"]
  end
  acct --> plan
  plan -->|"-n 아님"| auth
  auth -->|"성공·y"| host_pg
  host_pg --> vm_cfg --> lpage_pci --> lic_tag --> chk --> mac
```

| 단계 | 설명 |
| --- | --- |
| 계정·스펙 확인 | 계정·등록 위치 입력, 스펙 자동/수동 매칭, VM 표 확인을 진행합니다. |
| vCenter·계획 확인 | `vcenter.txt` 선택 후 실행 계획을 `run/plan.txt`에 저장합니다. `-n`이면 여기서 종료합니다. |
| 로그인 확인? | 비밀번호 마스킹 입력 후 읽기 전용 로그인을 검증하고 최종 실행 여부를 묻습니다. |
| 호스트·포트그룹 | 대상 BM 등록과 `vswitch.txt` 기준 포트그룹 생성을 수행합니다. |
| VM·전원·affinity | 스펙별로 VM 생성, MAC 조사, 전원 고성능, affinity 적용을 순차 실행합니다. |
| lpage·PCI | CPU/NUMA·대형 페이지와 `pci-*` 지정 시 PCI 패스스루를 처리합니다. |
| 라이선스·태그 | 평가판 호스트 라이선스 선택 후 `tag-*` 지정 시 태그를 적용합니다. |
| 스펙 체크 | 방금 생성한 VM을 스펙과 대조해 `check_<번호>.csv`를 남깁니다. |
| MAC 목록 출력 | IP를 재조회해 `run/mac_list.txt`를 생성하고 화면에 표시합니다. |

### 기본 옵션

| 옵션 | 설명 |
| --- | --- |
| `-v <vCenter>` | vCenter 주소를 직접 지정합니다(환경변수 `VC_IP`도 가능). 생략 시 `vcenter.txt`를 씁니다. |
| `-id <계정>` | vCenter 로그인 계정을 지정합니다(`-i`와 동일). 생략 시 대화형으로 묻습니다. |
| `-s <dir>` | `SPEC_DIR` 경로를 직접 지정합니다. |
| `-w <vswitch>` | 포트그룹을 만들 가상 스위치명입니다(기본값 `vSwitch0`). |
| `-c <n>` | 동시 처리 수를 지정합니다. |
| `-n` | 사전 확인만 수행하고 vCenter 변경 없이 종료합니다. |
| `-h` | 도움말을 출력합니다. |

스크립트 상단 설정 블록(`VC_ID`, `ESXI_ID`, `ESXI_FOLDER`, `ESXI_DOMAIN`, `MAC_DOMAIN`)을 미리 채워 두면 해당 입력 질문을 건너뜁니다.

> [!WARNING]
> **비밀번호·보안 동작**
>
> 시작할 때 기존 셸에 남은 `VC_PASSWORD`, `VC_PASS`, `VCENTER_PASS`, `ESXI_PASSWORD` 값을 모두 지웁니다.
> vCenter와 ESXi 비밀번호는 실행 중 화면에 보이지 않게 한 번씩만 입력받으며, 빈 값이면 즉시 종료합니다.
> vCenter 비밀번호 입력 직후 읽기 전용 로그인을 먼저 확인합니다. 실패하면 계정 잠김을 막기 위해 재시도를 멈추고 vSphere Client에서 계정 만료·잠김을 확인합니다.
> 표준입력이 닫힌 비대화형 실행에서는 기본값을 고르지 않고 즉시 오류 종료합니다.

---

## 2-2. 대화형 입력·스펙 매칭·실행 계획 확인

| 순서 | 단계 | 주요 프롬프트 및 작업자 행동 |
| --- | --- | --- |
| 1 | 계정·등록 위치 | `vCenter 로그인 계정`, `ESXi(BM) 계정`, `vCenter 클러스터/폴더 이름`을 입력합니다. 빈 값은 재입력합니다. |
| 2 | 스펙 수동 선택 | 자동 매칭에 실패한 BM만 묻습니다. `0`을 고르면 스펙 추가 방법을 보고 종료합니다. |
| 3 | 포트그룹 선택 | 자동 할당이 안 된 VM만 묻습니다. `a1`처럼 `a<번호>`를 입력하면 같은 BM의 모든 VM에 일괄 적용합니다. |
| 4 | VM 표 확인 | `위 스펙·포트그룹 할당이 맞습니까? (y/n):`에서 확인합니다. `n` 입력 시 포트그룹을 다시 고릅니다. |
| 5 | vCenter 선택 | `vcenter.txt`가 1줄이면 자동 선택, 2줄 이상이면 번호 선택(`0`은 직접 입력)입니다. |
| 6 | 실행 계획 | `run/plan.txt`에 계획을 저장하고 화면에 요약합니다. `-n` 옵션이면 여기서 종료합니다. |
| 7 | 로그인 확인 | vCenter 비밀번호 입력 후 읽기 전용 로그인을 검증하고, 이어서 ESXi 비밀번호를 입력합니다. |
| 8 | 최종 실행 확인 | `실제 vCenter(<주소>)에 BM 등록/포트그룹/VM 을 생성·변경합니다. 진행할까요? (y/n):`에서 `n`이면 변경 없이 종료합니다. |

어댑터가 할당되지 않은 VM이 있으면 `[경고] <VM> 는 네트워크 어댑터 없이 만들어집니다.` 문구가 표시됩니다.

![계정과 등록 위치 입력, 스펙 자동 매칭 후 VM 4대의 스펙과 포트그룹 확인 표 화면](shots/02-vm-setup-spec-vm-table.png)

*계정·클러스터 입력과 VM→스펙·포트그룹 확인 표. BM 이름이 24자를 넘으면 원본 스크립트 특성상 헤더 열이 약간 밀려 보입니다.*

![vCenter 번호 선택, 실행 계획 출력, 비밀번호 마스킹 입력, 읽기 전용 로그인 확인 성공 및 최종 실행 확인 화면](shots/03-vm-setup-vcenter-plan-auth.png)

*vCenter 선택, 실행 계획(호스트 등록·포트그룹·VM·전원·affinity·대형 페이지·태그·MAC·라이선스), 읽기 전용 로그인 확인 완료, 최종 확인 프롬프트.*

---

## 2-3. 실행 단계와 특수 상황(PCI·라이선스·preferHT)

스펙이 여러 개면 3~8단계와 10단계를 스펙별로 반복합니다. 1~8단계 중 오류가 나면 그 자리에서 멈추고 남은 단계를 `[중단]`으로 표시합니다.

| 순서 | 모니터 라벨 | 역할 및 실패·건너뜀 동작 |
| --- | --- | --- |
| 0 | `작업 시작` | 실행 계획 확인. 시작 즉시 `[완료]` 표시(스펙·BM·VM 수 요약). |
| 1 | `호스트 등록` | 대상 BM을 클러스터/폴더에 등록합니다(기등록 통과). 인증 오류 시 즉시 중단. |
| 2 | `포트그룹 생성` | `vswitch.txt` 기준으로 병렬 생성합니다. 기생성 스킵, 파일 비어 있으면 `[건너뜀]`. |
| 3 | `VM 생성` | 스펙 사양과 어댑터 매핑으로 `evNN` VM을 만듭니다. 이미 있는 VM은 실패가 아닙니다. |
| 4 | `MAC 조사` | 생성된 VM의 MAC·IP 원시 정보를 수집해 누적합니다. |
| 5 | `전원 고성능` | BM 전원 정책을 고성능으로 맞춥니다(이미 고성능이면 스킵). |
| 6 | `affinity` | 스펙의 affinity 파일을 VM에 적용합니다. |
| 7 | `lpage` | CPU 토폴로지·NUMA·대형 페이지를 설정합니다. `cores`가 없으면 `[건너뜀]`. |
| 8 | `PCI 패스스루` | `pci-*` 지정 시 패스스루·연결·전원 ON을 처리합니다. 없으면 `[건너뜀]`. |
| 9 | `라이선스 할당` | 평가판 호스트가 있을 때만 1회 대화형 선택합니다. 없으면 바로 `[완료]`. |
| 10 | `태그 설정 (스펙 k)` | `tag-*` 지정 시 사용자 지정 특성을 적용합니다. 실패해도 경고 후 계속합니다. |
| 11 | `스펙 체크` | 방금 만든 VM을 스펙과 비교합니다. `ev01`의 `cores`/`numa` 누락 시 `[건너뜀]`. |
| 12 | `MAC 목록 출력` | DNS/`/etc/hosts`로 IP를 재조회해 `run/mac_list.txt`를 만듭니다. |

원인을 고친 뒤 다시 실행하면 이미 만든 포트그룹과 VM은 건너뛰므로 안전하게 이어서 작업할 수 있습니다.

> [!WARNING]
> **반드시 알아둘 특수 상황 3가지**
>
> **PCI 패스스루 재부팅 필요**: 종료코드 `3`이 나오면 전체 실행은 멈추지 않고 `run/pci_resume_<번호>.sh`를 생성합니다. 해당 BM 재부팅 후 안내된 `bash <deploy>/VMsetup/run/pci_resume_<번호>.sh`를 실행합니다.
>
> **라이선스 할당**: 평가판 호스트가 있으면 진행 모니터가 잠시 닫히고 `적용할 라이선스 번호(Index)를 입력하세요 (취소하려면 'q' 또는 'Q' 입력):` 프롬프트가 뜹니다. `q` 또는 `Q`를 누르면 `[취소]`로 기록하고 다음 단계를 계속합니다.
>
> **`preferHT` 불일치**: `vm_setup.sh`는 `numa.vcpu.preferHT`를 설정하지 않습니다. 스펙과 다르면 3절의 체크 스크립트 `-fix`로 교정합니다.

---

## 2-4. 진행 모니터 화면 조작과 로그 확인

표준입력·표준에러가 터미널이고 `tput` 및 `/dev/tty`를 쓸 수 있으면 대체 화면(스크롤백 미오염)으로 진행 모니터가 열립니다. 파이프나 `nohup` 실행 시에는 일반 텍스트 줄로 출력됩니다.

상단에는 `vm_setup — <VC_IP>`와 `경과 MM:SS`가, 본문에는 선택 커서(`>`), 상태 태그(`[대기]`·`[진행]`·`[완료]`·`[실패]`·`[건너뜀]`·`[중단]`·`[취소]`), 소요 시간, 단계명, 요약 문구가 표시됩니다.

| 화면 | 키 | 동작 |
| --- | --- | --- |
| 홈(목록) | `↑` / `↓` (또는 `k` / `j`, `PgUp` / `PgDn`) | 단계 사이를 이동합니다(구분선은 건너뜀). |
| 홈(목록) | `Enter` (단계 행) | 해당 단계의 로그 보기 화면을 엽니다(진행 중이면 끝줄 자동 추적). |
| 홈(목록) | `Enter` (`[종료]` 행) | 1회 누르면 확인 문구를 띄우고, 2회 누르면 모니터를 닫고 최종 요약을 출력합니다. |
| 로그 보기 | `↑` / `↓` (또는 `k` / `j`), `PgUp` / `PgDn` | 1줄 또는 한 화면 높이만큼 스크롤합니다. |
| 로그 보기 | `Enter` | 홈(목록) 화면으로 돌아갑니다. |
| 공통 | `Ctrl+C` (5초 내 3회) | 실행 중인 작업을 강제 종료하고 터미널을 복원합니다(종료코드 `130`). |

![실행 중인 대체 화면 진행 모니터. 상단 경과 00:05, 완료 3개, 진행 중 VM 생성, 대기 중 나머지 단계](shots/04-vm-setup-monitor-running.png)

*실행 중 모니터 화면: 완료된 3단계는 초록색, 현재 커서가 가리키는 VM 생성 단계는 청록색으로 표시됩니다.*

![모든 단계가 완료되어 맨 아래 종료 행에서 Enter 두 번을 기다리는 진행 모니터 화면](shots/05-vm-setup-monitor-done.png)

*완료 후 모니터 화면: PCI 패스스루는 스펙 미지정으로 건너뛰었고, 종료 행에서 Enter 두 번으로 닫습니다. 태그 설정 행의 요약 문구는 원본 스크립트 너비 특성상 붙어 보입니다.*

![스펙 체크 단계에서 Enter를 눌러 진입한 로그 보기 화면. 하단에 스크롤 도움말과 로그 파일 줄 수가 표시됨](shots/05b-vm-setup-monitor-logview.png)

*단계 로그 보기 화면: 목록에서 Enter로 진입해 스펙 체크 결과를 바로 읽고 다시 Enter로 목록에 복귀합니다.*

---

## 2-5. 종료 후 결과와 `run/mac_list.txt` 형식

모니터를 닫으면 원래 터미널 화면에 `[완료] VM 생성·설정을 마쳤습니다. (총 MM:SS)` 요약, 스펙 체크 결과, 정렬된 MAC 표, 전체 로그(`run/run.log`, `run/logs/`) 경로가 남습니다.

`run/mac_list.txt` 파일은 **머리줄(헤더) 없이 공백 3칸**(`<VM이름> <MAC> <IP>`)으로 저장됩니다. DNS나 `/etc/hosts`에서 IP를 못 찾으면 세 번째 칸에 `-`가 기록됩니다.

```text
esxi-node-001ev01 00:50:56:01:02:0b 192.0.2.11
esxi-node-001ev02 00:50:56:01:02:0c 192.0.2.12
esxi-node-002ev01 00:50:56:01:02:0d 192.0.2.13
esxi-node-002ev02 00:50:56:01:02:0e -
```

IP가 `-`로 남은 VM이 많다면 DNS·`/etc/hosts` 등록 상태나 스크립트 상단 `MAC_DOMAIN` 값을 확인합니다.

![run/mac_list.txt 4줄 출력, check_summary.txt, run 및 run/logs 산출물 목록을 확인한 터미널 화면](shots/06-mac-list-output.png)

*생성 완료 산출물: 머리줄 없는 공백 3칸 mac_list.txt(미조회 IP는 -), 스펙 체크 요약, 실행 로그 폴더 목록.*

---

## 3-1. 체크 스크립트 실행 흐름과 기본 옵션

`01.vm_setting_check_insert.sh`는 내부에서 자기 폴더로 이동하므로 어느 경로에서 호출해도 `vm-param-check-usability-improvement/vm-param-check/` 기준으로 동작합니다. 실행 전 `vcenter.txt`, `vm_list.txt`, 체크 스크립트 실행 권한이 있는지 확인합니다.

```bash
cd <deploy>/vm-param-check-usability-improvement/vm-param-check
# 완전 대화형 실행
bash 01.vm_setting_check_insert.sh
# 스펙 고정 및 교정 모드 진입 (최종 y/N 확인은 항상 수행)
bash 01.vm_setting_check_insert.sh -specFolder TST-CAE001-SAMP48c-QRST -fix
```

```mermaid
flowchart LR
  subgraph C1["입력·선택"]
    start["스크립트 실행"]
    spec_q{"-specFolder 지정?"}
    prompts["스펙·-fix 1차 질문"]
  end
  subgraph C2["점검"]
    run_chk["점검·CSV 저장"]
    fix_on{"-fix 포함?"}
    done_ro["읽기 전용 종료"]
  end
  subgraph C3["교정·재검증"]
    gates["전원 OFF·동질성 검증"]
    confirm2{"변경할까요? (2차)"}
    apply["적용·재검증 CSV"]
  end
  start --> spec_q
  spec_q -->|"아니오"| prompts --> run_chk
  spec_q -->|"예"| run_chk
  run_chk --> fix_on
  fix_on -->|"아니오"| done_ro
  fix_on -->|"예"| gates --> confirm2
  confirm2 -->|"y"| apply
  confirm2 -->|"n/Enter"| done_ro
```

| 단계 | 설명 |
| --- | --- |
| 스크립트 실행 | `vcenter.txt`·`vm_list.txt` 확인 후 계정·비밀번호로 로그인합니다. |
| -specFolder 지정? | 지정하면 스펙 질문과 `-fix` 1차 질문을 모두 건너뜁니다. |
| 스펙·-fix 1차 질문 | Enter면 자동 매칭하고, `-fix` 여부를 `y/N`으로 먼저 묻습니다. |
| 점검·CSV 저장 | `result.csv`와 `result_summary.csv`를 저장하고 VM별 요약을 보여 줍니다. |
| 전원 OFF·동질성 검증 | 교정 대상 VM이 모두 꺼져 있는지와 스펙이 같은지 검사합니다. |
| 변경할까요? (2차) | `-specFolder`를 써도 생략되지 않는 최종 확인(`y/N`)입니다. |
| 적용·재검증 CSV | 교정 적용 뒤 `_recheck_<타임스탬프>` CSV로 다시 검증합니다. |

### 기본 옵션

| 옵션 | 설명 |
| --- | --- |
| `-id <계정>` | vCenter 로그인 계정을 지정합니다(`-id=<계정>` 가능). 생략 시 대화형 입력. |
| `-specFolder <폴더명>` | 모든 대상 VM에 지정 스펙을 적용합니다. 스펙 질문과 `-fix` 1차 질문을 건너뜁니다. |
| `-fix` | FAIL·설정없음 자동 교정 절차에 들어갑니다(변경 직전 최종 `y/N` 확인은 항상 수행). |

> [!NOTE]
> **비밀번호 처리 차이 (`vm_setup.sh` 대비)**
>
> `01.vm_setting_check_insert.sh`는 셸에 `VC_PASS` 또는 `VC_PASSWORD`가 이미 있으면 **그 값을 재사용**합니다. 값이 없을 때만 한 번 마스킹 입력을 받으며, 빈 값이면 즉시 종료합니다.
> 인증 오류가 나면 같은 비밀번호로 반복 시도하지 말고 계정 만료·잠김을 먼저 확인합니다.

---

## 3-2. `-specFolder` 유무별 분기와 읽기 전용 점검

| 실행 방식 | 스펙 폴더 질문 | `-fix` 1차 질문 | 최종 변경 확인 |
| --- | --- | --- | --- |
| `-specFolder` 미지정 | 질문함 (`Enter` = 자동 매칭 후 `y/N` 확인) | 질문함 (`y/N`, 기본 `N`) | `-fix` 선택 시 항상 질문함 |
| `-specFolder <폴더명>` 지정 | 건너뜀 | 건너뜀 (`-fix` 옵션으로만 결정) | `-fix` 지정 시 항상 질문함 |

자동 매칭은 vCenter 폴더명을 기준으로 삼고, 규칙과 맞지 않으면 포트그룹명에서 유추합니다. 둘 다 실패하면 `?` 입력으로 목록을 보며 직접 스펙을 입력합니다.

![01.vm_setting_check_insert.sh 읽기 전용 실행 화면. 계정, 스펙 지정, -fix 거부, VM 3대 상세 결과, PASS 2대 FAIL 1대, CSV 저장 완료](shots/07-check-standalone-run.png)

*단독 읽기 전용 점검 예시: PASS 2대·FAIL 1대(`numa.vcpu.preferHT` 불일치, `sched.mem.pin` 설정없음)와 CSV 저장 완료 문구.*

---

## 3-3. `-fix` 이중 확인과 안전 게이트

설정 변경 사고를 막기 위해 `-fix`는 2단계 확인과 사전 안전 게이트를 거칩니다.

1. **1차 선택**: 대화형 질문 `체크 후 실제로 설정을 변경(-fix)하시겠습니까? (y/N):`에 `y`를 입력하거나, 시작 시 `-fix` 옵션을 붙입니다.
2. **안전 게이트 검증**: 자동 교정 대상이 없으면 그대로 종료합니다. 대상이 있으면 전원 OFF 검증(`[OK] 전원 OFF 검증 통과 — 대상 VM 전부 꺼져 있음`)과 그룹 동질성 검증(`[OK] 그룹 동질성 검증 통과 — 대상 VM 전부 동일 스펙`)을 통과해야 합니다. 수동 조치가 필요한 항목은 별도 구역으로 분리 표시합니다.
3. **2차 최종 확인 (생략 불가)**: `-specFolder`를 써도 `위 내용대로 실제 설정을 변경하시겠습니까? (y/N):`가 항상 나옵니다. `n`이나 `Enter`를 누르면 아무것도 바꾸지 않고 종료합니다.
4. **적용 후 자동 재검증**: 변경이 끝나면 `_recheck_<타임스탬프>` 접미사가 붙은 재검증 CSV를 자동 생성합니다. 모두 정상이면 `재검증 완료: 교정 대상 항목이 전부 OK입니다.`를, 남은 문제가 있으면 경고 문구와 재검증 CSV 경로를 표시합니다.

![-fix 이중 확인 실행 화면. 1차 y 입력, 전원 OFF 및 그룹 동질성 검증 OK, 변경 예정 내역, 2차 y 입력, 적용 및 재검증 CSV 생성](shots/08-check-fix-double-confirm.png)

*-fix 이중 확인 예시: 안전 게이트 통과, 변경 예정 항목 미리보기, 2차 최종 확인 후 자동 재검증 CSV 생성(미리보기 서식은 UI 문자열 기준 모의 예시).*

---

## 3-4. 결과 CSV 파일 확인

단독 실행 시 같은 폴더에 상세 CSV와 요약 CSV가 함께 저장됩니다. 완료 시 콘솔에 `CSV 저장 완료: 요약=result_summary.csv, 상세=result.csv (<N>개 항목)` 문구가 뜹니다.

| 파일 | 역할 | 주요 상태 값 |
| --- | --- | --- |
| `result.csv` | VM별 개별 설정 항목 비교 상세 | `OK`, `FAIL`, `설정없음`, `미지원`, `정보` |
| `result_summary.csv` | VM별 전체 판정 및 건수 요약 | `PASS`, `FAIL` |
| `result_recheck_<타임스탬프>.csv` | `-fix` 적용 직후 자동 재검증 상세(`_summary.csv` 동반) | 위와 동일 |

> [!NOTE]
> **CSV 컬럼 순서 주의**
>
> 바이너리 UI 문자열에서 확인한 컬럼 후보는 `항목`, `Key`, `기대값`, `실제값`, `소스`, `결과`, `비고`, `전체결과`입니다. 아래 스크린샷의 정확한 컬럼 목록과 순서는 모의 예시이므로, 실제 Linux vCenter 환경 첫 실행 시 헤더를 한 번 확인합니다.

![result.csv와 result_summary.csv 및 재검증 CSV 파일 목록과 내용을 cat으로 확인한 터미널 화면](shots/09-check-result-csv.png)

*출력 CSV 예시: 상세·요약·재검증 파일 4개와 모의 정렬된 CSV 내용(실제 컬럼 순서는 Linux 환경에서 최초 확인 필요).*

---

## 자주 발생하는 오류 빠른 대조표

| 증상·메시지 | 원인 | 조치 |
| --- | --- | --- |
| `SPEC_DIR 를 찾을 수 없습니다` | `SPEC_DIR` 경로 누락 | `<deploy>/SPEC_DIR`에 배치하거나 `-s <경로>` 지정 |
| `<BM> 에 맞는 스펙이 SPEC_DIR 에 없습니다` | 폴더명·`_spec.txt` 접두어 불일치 | 유사 스펙 폴더 복사 후 폴더명과 `_spec.txt` 접두어를 함께 수정 |
| `affinity-evNN 파일이 없습니다` | 스펙 지정 affinity 파일 누락 | 해당 파일을 스펙 폴더 안에 배치 |
| `cpu(...)가 cores(...)/numa(...)로 나누어떨어지지 않습니다` | 토폴로지 배수 불일치 | `cores`/`numa`를 `cpu`의 약수로 수정 |
| `vswitch 파일 형식 오류(줄 무시)` | `vswitch.txt` 3칸 미만 | `<BM> <포트그룹명> <VLAN>` 3칸 형식 확인 |
| `vCenter`/`ESXi 비밀번호가 맞지 않습니다` | 인증 실패·만료·잠김 | 반복 실행 중단 후 vSphere Client에서 계정 상태 확인 |
| `호스트 재부팅이 필요한 BM: ...` | PCI 패스스루 후 재부팅 필요 | BM 재부팅 후 `run/pci_resume_<번호>.sh` 실행 |
| `ev01 cores/numa 가 없어 ... 스펙 체크는 건너뜁니다` | `ev01` 토폴로지 항목 누락 | 스펙 보완 후 체크 스크립트 단독 실행 |
| `IP 를 못 찾은 VM N대` | DNS/`/etc/hosts` 미조회 | `mac_list.txt`의 `-` 확인 후 DNS·`hosts`·`MAC_DOMAIN` 점검 |
| `대상 목록 파일이 없습니다: vm_list.txt` | 체크 폴더에 `vm_list.txt` 누락 | 예제 파일을 복사해 대상 VM 이름 입력 |

---

## 이관·전환 작업자 체크리스트

- [ ] `<deploy>/vcenter.txt`, `VMsetup/worklist.txt`, `VMsetup/vswitch.txt`, `vm_list.txt`를 가짜·예시 값이 아닌 실제 작업 값으로 준비했다.
- [ ] `SPEC_DIR/<스펙폴더명>/<스펙폴더명>_spec.txt`와 모든 `affinity-evNN` 파일을 배치했다.
- [ ] `worklist.txt`의 BM 이름과 `vswitch.txt` 첫 칸이 정확히 일치하며 3칸(`<BM> <포트그룹> <VLAN>`) 형식이다.
- [ ] `vm_list.txt`를 UTF-8 LF(BOM 없음)로 저장하고 vCenter VM 이름과 정확히 맞췄다.
- [ ] 본 실행 전 `bash vm_setup.sh -n`으로 스펙·포트그룹·실행 계획을 먼저 점검했다.
- [ ] `vm_setup.sh` 실행 시 계정·VM 표·최종 실행 확인(`y/n`)을 직접 대조했다.
- [ ] PCI 패스스루 재부팅 안내가 떴다면 BM 재부팅 뒤 `run/pci_resume_<번호>.sh`를 실행했다.
- [ ] 종료 후 `VMsetup/run/mac_list.txt`의 VM 수·MAC 주소·미조회(`-`) IP 여부를 확인했다.
- [ ] `01.vm_setting_check_insert.sh` 단독 점검으로 `result.csv`·`result_summary.csv`를 확인했다(`preferHT` 불일치 포함).
- [ ] `-fix`가 필요할 때 대상 VM 전원 OFF와 안전 게이트 통과, 2차 최종 확인 문구를 확인하고 `_recheck_<타임스탬프>` CSV가 전부 OK인지 점검했다.
