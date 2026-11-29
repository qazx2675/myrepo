# CHANGELOG

`VM_setup` 아래 도구들에 기능이 추가·수정될 때마다 이 파일에 날짜순(최신이 위)으로 기록합니다.

---

## 2026-11-29 — 실행파일을 압축 없이 소스 폴더에 포함, 빌드 스크립트 삭제

- **실행파일**: 13개(`VMsetup/*-source/<도구>` 12개, `vm-param-check`)를 현재 소스로 다시 빌드(Go 1.26.5, linux/amd64 정적)해 압축 없이 커밋. `bin_os6/`·`bin_os8/`(*.gz) 삭제 — **OS6 용 실행파일은 더 이상 제공하지 않음**.
- **삭제**: 루트·도구별 `setup.sh`, `build_os6.sh`, `make_update_package.sh`, `docs/svg/setup.svg`·`update_package.svg`. `govendor/` 와 `license_assign-source/vendor/` 는 유지.
- **스크립트**: `vm_setup.sh`, `01.vm_setting_check_insert.sh`, `folder_setup.sh` 의 자동 빌드를 "실행파일이 없으면 오류 안내 후 중단"으로 바꿈.
- **CI·문서**: 워크플로는 `govendor` 를 직접 링크해 빌드. README·ARCHITECTURE·PR_CHECKLIST·`UPDATE_PCI_PASSTHROUGH.md` 갱신. 일부 흐름도 SVG 의 빌드 문구는 아직 갱신하지 않음.

---

## 2026-11-02 — pci_passthrough: vCenter 클러스터에서 `QueryConfigTarget 실패: ... parameter was not correct: host` 대응

- **증상**: 회사 vCenter(클러스터 `Task_Maintenance` 안 호스트)에서 `pci_passthrough -ev01Pci mellanox -vcTargetIP <vCenter>` 가 `BMev01 실패: 0000:06:00.0 QueryConfigTarget 실패: ServerFaultCode: A specified parameter was not correct: host` 로 멈춤. 같은 명령을 ESXi 직접 접속(`-vcTargetIP <ESXi IP> -id root`)으로 하면 연결·부팅 정상, vSphere Client 의 PCI 디바이스 추가도 정상 → vCenter 가 VM EnvironmentBrowser 의 호스트 지정 조회만 거부.
- **수정(`pci_passthrough-source/main.go`)**: 장치 조회를 `queryTargets` 로 바꿔, 실패하면 VM EnvironmentBrowser 호스트 미지정 → 클러스터 EnvironmentBrowser + 호스트 → 클러스터 호스트 미지정 순으로 다시 묻는다. 호스트 미지정 결과는 `SystemId` 가 한 가지일 때만 쓴다(다른 호스트 값으로 붙이지 않게). 첫 방식이 아닌 것으로 성공하면 `[정보]` 한 줄, 모두 실패하면 방식별 사유를 결과 비고에 남긴다. 호스트 조회에 `parent`(클러스터) 속성 하나 추가. 나머지 동작은 같음.
- **검증 도구**: `.claude/VM-PCI-패스스루-통합/검증/pcisim` 에 `-rejectHostArg`(호스트 지정 조회를 같은 메시지로 거부) 추가.
- **영향 범위**: `VMsetup/pci_passthrough-source/{main.go,README.md}`, `bin_os6/pci_passthrough.gz`, `bin_os8/pci_passthrough.gz`, `UPDATE_PCI_PASSTHROUGH.md`(체크섬), pcisim `main.go`·`README.md`. `vm_setup.sh` 변경 없음.
- **검증**: 랩 .58 `go vet`/빌드. pcisim 시나리오 — A 기준선(거부 없음): 기존처럼 1번째 방식으로 성공, `[정보]` 없음. B `-rejectHostArg` 1호스트: 2번째 방식으로 성공 → 연결·전원 ON. C 2호스트(bm02 장치 비활성): 성공. D 2호스트 모두 장치 활성: bm01 성공, bm02 는 결과가 섞여(vcsim 은 VM·클러스터 EnvironmentBrowser 공유) 방식별 사유와 함께 실패 — 잘못된 SystemId 로 붙이지 않음 확인. OS6 실행파일(Go 1.20, .58 의 `/opt/go1.20` — .60 접속 불가)로 B 재실행 통과, CentOS 6 컨테이너 `-h` 확인. **실 vCenter 에서는 아직 확인 전.**

---

## 2026-10-30 — 흐름도 SVG 를 auto_setup 양식으로 다시 그림 + 명령별 흐름도(`docs/svg/`) 신설

- **전체 흐름도 4종 교체**: `V2/workflow.svg`, `VMsetup/workflow.svg`, `vm-param-check-usability-improvement/workflow.svg`, `workflow-deploy.svg` 를 mermaid 렌더링 대신 `HPC/auto_setup/workflow.svg` 와 같은 양식(단계 밴드 · ⌨ 작업자 입력 · 보충 설명 점선 상자)으로 다시 그렸다. 내용은 지금 코드 기준 — 호스트 등록(`main_conn`)·MAC 조사·전원 고성능·라이선스·태그·MAC 목록 복사 단계, 스펙 제외 키(`all_del_*` / `evNN_del_*`), `01.vm_setting_check_insert.sh -fromSetup` 반영.
- **`docs/svg/`(신규)**: 명령·도구별 흐름도 17개 + 목록 `README.md`. `HPC/auto_setup/docs/svg` 와 같은 양식(라이트/다크 CSS 변수, 맨 아래 범례·"코드:" 구현 위치).
- **문서**: `WORKFLOW.md`·`VMsetup/workflow.mmd`·`vm-param-check/workflow.mmd` 에 스펙 제외 키 한 줄씩, README 3곳에 `docs/svg/` 링크, `PR_CHECKLIST.md` 에 SVG 갱신 항목. 코드 변경 없음.
- **검증**: 21개 SVG XML 파싱 통과, 브라우저에서 렌더링해 글자가 상자를 넘지 않는지·상자끼리 겹치지 않는지 확인.

---

## 2026-10-30 — 스펙 키로 ev 별 affinity/lpage 제외 (`evNN_del_affinity=y`, `all_del_*`)

- **요약**: 스펙 파일에 `all_del_affinity=y`, `all_del_lpage=y`, `evNN_del_affinity=y`, `evNN_del_lpage=y` 를 쓸 수 있다(값은 `y` 만 — 범위·`n` 없음). 동작은 `vm_setup.sh -del_affinity` / `-del_lpage` 와 같되 ev 단위다: 제외한 ev 의 VM 은 affinity 설정값을 모두 지우거나(`_del_affinity`), HugePage 5개 키를 지운다(`_del_lpage`, CPU 토폴로지는 평소처럼 적용). `all_*` 는 모든 ev. CLI 옵션 `-del_affinity` / `-del_lpage` 는 그대로 두고 **우선**한다(전체 ev). affinity 를 제외한 ev 는 `affinity-evNN` 줄이 없어도 되고(CLI `-del_affinity` 일 때도 마찬가지), 실행 계획에 `제외(스펙)` 줄이 나온다.
- **도구 옵션(신규)**: `affinity_setting -del_affinity_evs ev01,ev03`, `lpage_setting -del_lpage_evs ev01,ev03` (쉼표 구분, `-vm_cnt` 범위 안). 각각 `-del_affinity` / `-del_lpage` 와 같이 주면 전체 삭제가 우선. 나머지 ev 는 정상 설정이라 affinity 파일이 필요하다.
- **체크**: `vm-param-check` 가 스펙 키를 읽어 제외한 ev 만 "값이 없어야 OK"로 판정한다(`-expectNoAffinity` / `-expectNoLpage` 는 이전처럼 전체 ev). 자세한 내용은 `vm-param-check-usability-improvement/CHANGELOG.md`.
- **영향 범위**: `VMsetup/{vm_setup.sh,README.md,CHANGELOG.md}`, `VMsetup/affinity_setting-source/main.go`, `VMsetup/lpage_setting-source/main.go`, `vm-param-check/*`, `bin_os6/{affinity_setting,lpage_setting,vm-param-check}.gz`.
- **검증**: 랩 .58 에서 `go test`. vcsim 시나리오 — A `ev01_del_affinity=y`(ev01 affinity 키 0개, ev02/03 은 2개, HugePage 는 전 ev 5개), A2 `ev03_del_lpage=y` 에 `affinity-ev01` 줄 없음, B `all_del_lpage=y`(HugePage 0개, 토폴로지 유지), C 기준선(키 없음) 변화 없음, D 값 `n` / 범위 밖 `ev05` 는 VM 생성 전에 거부. OS6 실행파일 3개를 Go 1.20(.60)으로 다시 빌드하고 CentOS 6 컨테이너에서 `-h` 로 새 옵션(`-del_affinity_evs`, `-del_lpage_evs`) 확인.

---

## 2026-10-29 — PCI 패스스루 실 ESXi 8.0.3 시험, vm-param-check 장치 이름 판정 수정

- **실 ESXi 시험**(랩, ESXi 직접 접속, 가상 e1000e 장치): `pci_passthrough` 정상 연결·재실행 SKIP·하드웨어 UUID SystemId 로 예전 부팅 실패 재현 → 도구가 교정 후 전원 ON·업링크 vmnic 거부를 확인. 도구 코드는 바뀌지 않음.
- **`vm-param-check` 수정**: 실 ESXi 는 VM 패스스루 backing 의 `deviceName` 을 비워 돌려줘서, 장치 이름 기준 벤더(`connectx` 등)가 붙어 있어도 FAIL 이었다. 비어 있으면 VM 이 올라간 호스트의 `hardware.pciDevice` 에서 채운다. `bin_os6`/`bin_os8` 의 `vm-param-check.gz` 교체.

---

## 2026-10-28 — PCI 패스스루 단계 추가 (스펙 pci-evNN, `pci_passthrough` 신규)

- **`pci_passthrough-source`(신규)**: 예전에 둘로 나뉘어 있던 패스스루 활성화(Go, `VM/passthrough/enable-go`)와 VM 연결(PowerShell, `attach_pci.ps1`)을 Go 도구 하나로 합쳤다. BM 마다 `<짧은이름>evNN` VM 에 vendor 에 맞는 PCI 장치(function)를 **1개씩, PCI 주소 순서로** 배분 → 이번에 배분한 장치만 패스스루 활성화 → VM 이 켜져 있으면 끄고 연결 → 전원 ON 후 **켜 둠**. 옵션 `-ev01Pci`~`-ev99Pci`, `-mmioSizeGB`, `-concurrency`. 종료코드 0 / 3(실패 없이 호스트 재부팅 필요만) / 1.
- **부팅 실패 원인 수정**: 예전 Go 연결본은 backing `SystemId` 에 `host.hardware.systemInfo.uuid`(하드웨어 UUID)를 넣어 VM 전원이 켜지지 않았다(사용자 확인). 이제 backing(`Id`/`SystemId`/`VendorId`/`DeviceId`/`DeviceName`)을 모두 `EnvironmentBrowser.QueryConfigTarget(host).PciPassthrough` 에서 받는다(= `esxcli system uuid get`, PowerCLI `Add-PassthroughDevice` 와 같은 출처). 이미 붙어 있는 장치의 SystemId·VendorId·DeviceId 가 다르면 교정한다(Edit, 거부되면 제거 후 다시 연결).
- **전원 ON 전 점검**: 메모리 100% 예약(`memoryReservationLockedToMax`), NVIDIA 등 큰 BAR 장치의 `pciPassthru.use64bitMMIO`/`64bitMMIOSizeGB`(자동: 장치 수×32 를 2의 거듭제곱으로 올림, 최소 64), 큰 BAR 장치 + BIOS 펌웨어는 실패(자동으로 EFI 로 바꾸지 않음). 전원 ON 실패 시 vCenter 메시지 전체와 원인 진단을 보여 준다.
- **안전장치**: vSwitch·DVS 업링크로 연결된 vmnic(관리망 포함) 은 배분·활성화하지 않음(스위치에 연결되지 않은 vmnic — 예: 쓰지 않는 Mellanox 포트 — 은 대상), 다른 VM 이 쓰는 장치 제외, 같은 벤더라도 남는 장치는 건드리지 않음, 실패는 VM·BM 단위로 기록하고 나머지는 계속.
- **`vm_setup.sh`**: 스펙마다 lpage 다음에 "PCI 패스스루" 단계(`step_pci`). 스펙의 `pci-evNN=<벤더>` 를 `-evNNPci` 로 넘긴다(`build_flags` 의 `PCI_ARGS`). `pci-*` 가 없으면 건너뜀. 종료코드 3 이면 경고 후 계속하고 `run_<user>/pci_resume_<번호>.sh`(명령줄만, 비밀번호 저장 안 함)를 남긴다 — 호스트 재부팅 뒤 이 스크립트로 이어서 연결·전원 ON. 실행 계획에 PCI 줄 표시, `ensure_bin` 대상 추가, `-c` 가 pci 에도 적용.
- **`vm-param-check`(V2 복사본)**: 스펙 키 `pci-evNN`, `-specExport` 내보내기, 체크 항목 "PCI 패스스루 (config.hardware.device)" — 자세한 내용은 `vm-param-check-usability-improvement/CHANGELOG.md`. 벤더 판정 `MatchPCIVendor` 는 도구와 같은 복사본.
- **빌드**: V2 `setup.sh`·`build_os6.sh` 대상에 `pci_passthrough` 추가(13개). `bin_os6/{pci_passthrough,vm-param-check}.gz` 를 Go 1.20(.60)으로 다시 빌드(나머지 11개는 다시 빌드해도 바이트까지 같아 그대로 둠). **`bin_os8/`(신규)** 에 바뀐 도구만(`pci_passthrough.gz`, `vm-param-check.gz`, Go 1.26.5 정적 빌드). Go 없는 기존 설치 서버에 변경분만 반영하는 방법은 `../UPDATE_PCI_PASSTHROUGH.md`.
- **영향 범위**: `VMsetup/{vm_setup.sh,README.md,CHANGELOG.md,workflow.mmd}`, `VMsetup/pci_passthrough-source/*`(신규), `vm-param-check/{main.go,model/types.go,vcenter/client.go,checker/pci.go,README.md}`, `setup.sh`, `build_os6.sh`, `.gitignore`, `bin_os6/{pci_passthrough,vm-param-check}.gz`, `bin_os8/*`, 샘플 스펙(주석 예시), V2 `README.md`/`WORKFLOW.md`/`ARCHITECTURE.md`.
- **검증**: 실 vCenter 가 꺼져 있어 PCI 패스스루를 흉내 낸 vcsim(`VM-PCI-패스스루-통합/검증/pcisim`, 자체 점검 30항목)으로 확인 — 정상 연결·전원 ON, 재부팅 필요 → 재부팅 → 재실행 이어하기, 재실행 스킵, 하드웨어 UUID 로 붙은 장치 SystemId 교정, `vm_setup.sh` 종단 실행(정상 / pci 없는 스펙 건너뜀 / 재부팅 필요 → `pci_resume_<번호>.sh` → OK / 재실행 스킵). OS6 실행파일은 CentOS 6.10 컨테이너에서 `-h`·`-specExport` 실행 확인.
- **미확인(보류)**: 실 vCenter/ESXi 8.0.3 에서 활성화 직후 재부팅 필요 여부, 전원 ON·게스트 장치 인식, backing Edit 수용 여부, GPU 64bit MMIO 크기 적정값, QueryConfigTarget SystemId = `esxcli system uuid get` 값. `workflow.svg` 는 mermaid CLI 가 없어 다시 그리지 않았다(`workflow.mmd` 만 갱신).

## 2026-10-01 — 태그 설정 단계 추가 (스펙 tag-*), 문서·흐름도 갱신

- **`vm_setup.sh`**: 라이선스 할당 다음, 스펙 체크 앞에 스펙별 "태그 설정" 단계(`step_tag`). 스펙의 `tag-DEPT_NAME` / `tag-PURPOSE` / `tag-VM_TYPE` 를 `tag_setting -deptNames/-purposes/-vmTypes` 로 전달한다. `tag-*` 가 없으면 건너뛰고, 실패하면 경고만 하고 다음 단계로 간다. 실행 계획·모니터 표시에도 반영.
- **스펙 형식**: 태그당 한 줄. 값만 쓰면 모든 ev, `evNN:값` / `evNN-evMM:값` 을 콤마로 나열(뒤 항목이 덮어씀, 콤마 뒤 공백 허용). 값에 공백·콤마·`:` 불가, ev 개수 초과·알 수 없는 태그는 오류.
- **`vm-param-check`**: `config/tags.go`(`ExpandTag`), `-specExport` 가 `tag-<이름>-evNN` 으로 내보냄, 체크는 `tag-*` 를 무시(결과 동일).
- **`tag_setting`**: 지정하지 않은 태그·빈 칸은 건너뜀, 일부 실패 시 종료코드 1.
- **`lpage_from_spec.sh`** 추가: 스펙으로 `lpage_setting -del_lpage` 만 단독 실행.
- **문서/흐름도**: README(V2·VMsetup·vm-param-check), ARCHITECTURE, `workflow.svg` 3종(V2 / VMsetup / vm-param-check)과 mermaid 원본 갱신 — 태그 단계, `-del_*` 체크 규칙, `passwd_update.sh -esxi`, vcenter.txt 선택.
- **영향 범위**: `VMsetup/vm_setup.sh`, `tag_setting-source/main.go`, `vm-param-check/{config/tags.go,config/export.go,config/spec.go,main.go}`, `bin_os6/{tag_setting,vm-param-check}.gz`.
- **검증**: 단위 테스트(ExpandTag, ExportSpec 태그/오류). vcsim 40 BM×240 VM: 태그 값 적용 확인(값이 없는 ev 는 해당 태그 생략), 사용자 지정 특성 미정의 시 경고 후 계속, 태그 있는 스펙의 체크 결과가 없는 스펙과 동일.

## 2026-10-01 — 체크 스크립트: 지운 항목은 "정말 없는지" 확인 (-expectNoLpage / -expectNoAffinity)

- **`vm-param-check`**: `-expectNoLpage`(HugePage 4개 키가 없거나 빈 값이면 OK, 값이 남으면 FAIL), `-expectNoAffinity`(`sched.cpu.affinity`/`sched.vcpuN.affinity` 가 하나도 없으면 OK, 남은 키마다 FAIL, 스펙의 affinity 기대값은 비교 안 함). 옵션을 안 주면 기존 동작 그대로. `sched.mem.pin` 은 지금처럼 체크하지 않는다. 남은 값은 `-fix` 가 되살리지 않고 수동 조치로만 알린다.
- **`vm_setup.sh`**: `-del_lpage` / `-del_affinity` 로 실행하면 스펙 체크 단계가 위 옵션을 붙이고 `run_<user>/check_del_lpage`, `check_del_affinity` 표시 파일을 남긴다.
- **`vm_setting_check_insert.sh`**: 표시 파일이 있으면 자동으로 같은 옵션을 붙인다. 단독 실행은 `-expectNoLpage` / `-expectNoAffinity` 로 직접 지정.
- **검증**: 단위 테스트(체커). vcsim 40 BM×240 VM: 값이 남은 상태에서 옵션을 주면 FAIL 240건, `vm_setup.sh -del_lpage -del_affinity` 후 체크 단계에서 lpage/affinity 항목이 FAIL 목록에서 사라짐, 단독 자동 모드가 입력 없이 같은 옵션을 붙임. (vcsim 은 `cpuid.coresPerSocket` 을 기록하지 않아 그 항목이 [설정없음]으로 남는데, 이번 변경과 무관.)

## 2026-09-30 — BM 호스트 등록(`main_conn`) 첫 단계 편입, IP 포트그룹명 자동 변환

- **`main_conn-source`**: 소스에 값이 박힌 샘플이던 도구를 `vm-setting-go-lang/main_connect.go` 와 같은 옵션 기반 도구로 교체(`-vcTargetIP -id -folderName -worklistFile -datacenter -concurrency`, 비밀번호는 환경변수 `VC_PASSWORD`/`ESXI_PASSWORD`). 등록 여부 확인은 데이터센터의 호스트 이름을 한 번에 가져와 **짧은 이름↔FQDN 을 같은 호스트로** 본다(예전 `HostSystem` 이름 검색은 짧은 이름으로 적으면 FQDN 등록 호스트를 못 찾아 중복 등록을 시도했다).
- **`vm_setup.sh`**: 첫 실행 단계 "호스트 등록"(`main_conn -folderName=Task`) 추가 — 폴더는 `ESXI_FOLDER`(기본 `Task`), ESXi 계정은 `ESXI_ID`(기본 `root`)로 바꾼다. ESXi 비밀번호는 `../secret` 암호 파일(`passwd_update.sh` 의 esxi) → 직접 입력 순이며, 실행마다 `ESXI_PASSWORD` 를 `unset` 하고 시작한다. 폴더는 vCenter 에 미리 있어야 한다.
- **`vm_setup.sh` IP 포트그룹 자동 변환**: `vswitch_<user>.txt` 2번째 칸이 IP 인 줄이 있으면 시작할 때 `vswitch_pgname.sh` 를 불러 `<폴더명>-cae-a-b-c-0` 으로 바꾼다(폴더명은 한 번만 물어 일괄 적용, 원본 `.bak`). 이미 CAE 형식이면 아무것도 하지 않는다.
- **도메인 없는 BM 이름**: `main_conn` 은 등록할 때 이름에 `.` 이 없으면 먼저 이 서버에서 FQDN 을 조회(이름→IP→역조회로 첫 라벨이 같은 이름, `/etc/hosts` 포함)하고, 못 찾으면 `-domain`(기본 `saccae.com`, `vm_setup.sh` 는 `ESXI_DOMAIN`, 빈 값이면 안 붙임)을 붙여 등록한다. 등록 이름과 방법은 로그에 나온다. 이미 등록됐는지는 짧은 이름↔FQDN 어느 쪽이든 같은 호스트로 본다. FQDN/IP 로 적은 이름은 그대로 쓴다.
- **IPv4 만 조회**: 이 환경은 IPv6 를 쓰지 않으므로 `main_conn` 의 FQDN 조회는 IPv4 주소만 본다.
- **`vswitch_pgname.sh` 폴더명 일괄 적용**: 줄마다 폴더명을 묻던 것을 처음 한 번만 묻고 IP 로 적힌 모든 줄에 같은 폴더명을 쓴다(빈 입력은 다시 물음, CAE 형식 줄은 그대로). 검증: IP 3줄 + CAE 형식 1줄 파일에 폴더명 한 번 입력 → IP 3줄만 변환.
- **`affinity_setting -del_affinity`**: affinity 를 넣는 대신 VM 의 affinity 설정값(`sched.cpu.affinity`, `sched.vcpuN.affinity`)을 모두 지운다. affinity 파일과 무관하다(파일을 줘도 무시). 값을 빈 문자열로 보내 vCenter 가 항목을 제거하고, 이미 없으면 `이미 없음`(정상), 지운 뒤 재조회로 검증한다. `vm_setup.sh -del_affinity` 는 affinity 단계만 삭제로 바꿔 부른다.
- **`lpage_setting -del_lpage`**: HugePage 설정을 넣는 대신 지운다 — `sched.mem.lpage.enable1GPage`, `sched.mem.pin`, `sched.mem.prealloc`, `sched.mem.prealloc.pinnedMainMem`, `sched.swap.vmxSwapEnabled` 5개(`numa.vcpu.maxPerVirtualNode`·`cpuid.coresPerSocket` 은 토폴로지 값이라 지우지 않고, 코어 값을 주면 평소처럼 넣는다)(값을 빈 문자열로 보내 vCenter 가 항목을 제거). `-evNNCores/Sockets/Numa` 를 주면(vm_setup.sh 가 주는 방식) **CPU 토폴로지(소켓당 코어 수·NUMA 노드)는 평소와 똑같이 적용**하고 HugePage 항목만 지운다 — 뺀 설정값만 빠진다. 코어 값 없이 주면 ev01~ev99 의 HugePage 항목만 지운다. (처음 구현은 삭제 모드에서 토폴로지까지 건너뛰어 설정 편집 > CPU 토폴로지가 "전원을 켤 때 할당됨"으로 남던 문제를 고침) 이미 없으면 `이미 없음`(정상). `vm_setup.sh -del_lpage` 는 lpage 단계만 삭제로 바꿔 부른다. (`sched.mem.pin` 은 lpage_setting 이 함께 넣는 항목이라 삭제 대상에 포함)
- **`vswitch_setting` 중복 포트그룹**: 이미 있는 포트그룹은 실패가 아니라 스킵으로 넘어간다. 실제 ESXi 는 이미 있음 오류를 현지화된 메시지("...already exists.")로 돌려줘서 예전의 "AlreadyExists" 글자 비교로는 놓칠 수 있었다 — 결함 종류(AlreadyExists/DuplicateName)를 먼저 보고 메시지도 대소문자 구분 없이 함께 본다.
- **체크 스크립트가 입력에서 멈추던 문제**: `vm_setting_check_insert.sh` 는 `-yes`/`-specFolder` 없이 `vm-param-check` 를 불러서, VM 이 CAE 규칙에 안 맞는 vCenter 폴더(예: `Task`)에 있고 포트그룹명으로도 스펙을 못 정하면 VM 마다 "스펙의 vCenter 폴더명을 입력하세요"를 묻는다 — 입력이 없으면 3번 시도 뒤 종료코드 1. 이제 스크립트가 시작할 때 **스펙 폴더명을 한 번만** 물어(예: `SAC-CAE101-VM06-HPC`) 모든 대상 VM 에 적용하고(`-specFolder` + `-yes`), Enter 면 예전처럼 자동매칭한다. `vm-param-check` 자체도 입력을 받을 수 없으면(터미널 아님/입력 끝) 3번 헛돌지 않고 `-specFolder` 로 지정하라는 안내와 함께 바로 끝난다. V1 사본에도 같은 수정. (`vm_setup.sh` 의 스펙 체크 단계는 원래 `-specFolder`+`-yes` 라 이 문제가 없다.)
- **체크 스크립트가 vm_setup.sh 의 스펙 폴더를 자동 사용**: `vm_setup.sh` 의 스펙 체크 단계가 `run_<user>/check_specs.txt`(스펙 폴더 ↔ 대상 VM 목록)를 남기고, `vm_setting_check_insert.sh -u <user>` 는 이 파일이 있으면 스펙 폴더를 묻지 않고 스펙마다 `-specFolder`+`-yes` 로 체크한다(vCenter 도 그 실행의 `vcenter_check.txt` 를 사용 — 비밀번호는 암호 파일, 그 외 입력 없음). 체크만 하며 고치려면 `-fix` 를 붙인다(변경 직전 확인은 vm-param-check 가 한다). 파일이 없으면 예전처럼 스펙 폴더명을 한 번 묻는다.
- **모니터 "스펙 체크" 요약**: 스펙과 다른 설정값이 있으면 `FAIL 있음 — 설정값이 스펙과 다른 VM N대 / 전체 M대`, 모두 같으면 `OK — 모든 VM M대의 설정값이 스펙과 동일`, 못 끝냈으면 `체크 미완료`. 화면/최종 요약의 태그도 `[일치]/[차이]` 에서 `[OK]/[FAIL]` 로 바꿨다.
- **체크 스크립트 단독 실행**: `vm_setting_check_insert.sh -u <user> -specFolder <스펙 폴더명> [-fix]` — 스펙 폴더를 직접 지정하면 `run_<user>` 기록이 있어도 그 폴더가 우선이고, 스펙 폴더·-fix 질문 없이(비밀번호 암호 파일이 있으면 입력 없이) 대상 목록 `<user>.txt` 를 체크한다. 옵션 없이 실행하면 `run_<user>` 기록(vm_setup.sh 직후) → 없으면 스펙 폴더명 한 번 질문 순이다.
- **OS6**: `bin_os6/main_conn.gz` 를 새 소스로 다시 빌드(Go 1.20, .60).
- **영향 범위**: `VMsetup/main_conn-source/{main.go,README.md}`, `VMsetup/vm_setup.sh`, `VMsetup/README.md`, `bin_os6/main_conn.gz`.
- **검증** (.58 vcsim, 새 컨테이너 없이 OS6 는 빌드만):
  - `main_conn` 단독: 없는 호스트 2대 `등록 완료`, 재실행 `이미 등록됨 (PASS)`, 없는 폴더는 `위치를 찾을 수 없습니다`.
  - `vm_setup.sh -u lsh`(BM 40, 이미 FQDN 으로 등록됨, 짧은 이름 목록): 40대 모두 `이미 등록됨`, 종료코드 0, 2회 연속 실행도 동일.
  - 변환: `vswitch_iptest.txt`(IP 2줄) → `SAC-VM06-HPC-cae-10-20-30-0` 2줄, `.bak` 생성, 다시 실행하면 변환 안 함.
  - 미확인: 실제 vCenter 에서 `Task` 폴더 등록(vcsim 은 폴더를 미리 만들어 시험), OS6 실행(빌드만 확인).

## 2026-09-26 — 실행 단계 진행 모니터, `license_assign` 편입

- **`vm_setup.sh` 진행 모니터**: 실행 확인(y) 이후 단계를 도구 출력을 흘려보내는 대신 단계별 요약 화면으로 보여준다(선례 `.claude/HPC/ip_change/internal/monitor` 방식 — `/dev/tty` 대체 화면, 끝나면 원래 화면 복원). ↑/↓(k/j) 이동, Enter 로 그 단계 로그 보기(PgUp/PgDn, 진행 중이면 새 줄을 따라감)·Enter 로 목록, 끝나면 커서가 `[종료]`로 가서 Enter 두 번이면 종료 후 최종 요약(단계별 걸린 시간, 스펙 체크, MAC 목록, 로그 경로). Ctrl+C 는 5초 안에 3번(1·2번째 안내만, 3번째 실행 중인 도구를 끝내고 종료코드 130). 단계 실패 시 `[실패]`/남은 단계 `[중단]`, 종료코드 1.
- **모니터 켜지는 조건**: 표준입력·표준에러가 터미널이고 `VMSETUP_MONITOR=0` 이 아닐 때. 파이프 입력·nohup·cron 은 예전처럼 줄줄이 출력한다(같은 단계 목록·같은 단계 함수 — 로직은 한 벌).
- **로그 분리**: 단계별 `run_<user>/logs/NN_<단계>.log`, 전체 `run_<user>/run.log`, 실행 계획 `run_<user>/plan.txt`(모니터 "작업 시작" 줄에서 Enter). 실행 계획을 파이프(`tee`)로 저장하려고 계획 출력을 `print_plan` 함수로 묶었다(출력 내용은 그대로 + `라이선스 할당` 줄).
- **`license_assign` 편입**: 스펙별 단계가 모두 끝난 뒤 BM 전체 대상으로 1회(스펙 체크 전). 선택 입력이 필요하므로 모니터를 잠시 닫고 전경에서 실행 → 끝나면 복귀. `q`(도구 종료코드 0)는 로그의 "작업을 중단합니다" 줄로 `[취소]` 표시 후 다음 단계 계속. 표준입력이 터미널이 아니면 남은 입력 뒤에 `q`를 붙여 넘긴다(입력이 끝나면 도구가 빈 입력을 "잘못된 번호"로 보고 끝없이 다시 묻는 것 방지). `ensure_bin` 목록에 추가. Go 도구는 한 줄도 바꾸지 않았다(OS6 재빌드 불필요).
- **구현 메모**: 백그라운드 단계는 `set -m` 으로 자기 프로세스 그룹에서 돌린다 — bash 의 `read -n` 이 키를 기다리는 동안 ISIG 를 다시 켜서 Ctrl+C 가 SIGINT 로 오고, INT trap 때문에 서브셸의 SIGINT 가 기본 동작으로 돌아가 한 번 누르면 도구가 죽는 것을 시험에서 확인해 고쳤다. 화면은 줄마다 `CSI 2K` 로 지우고 그린다(열 이동만 하면 이전 화면 글자가 남는 것 확인). bash 4.1 호환(`read -t` 소수 초, `tput`, 방향키 ESC 시퀀스 조립).
- **영향 범위**: `VMsetup/vm_setup.sh`, `VMsetup/README.md`, `VMsetup/workflow.mmd`(license_assign 노드·모니터 표시 — `workflow.svg` 는 다시 렌더링하지 않음), `VM-10대-확장-및-SPEC_DIR-공유/검증/saccae/사용법.txt`.
- **검증** (.58 Rocky bash 4.4 + vcsim, CentOS 6 컨테이너 bash 4.1.2): python3 pty + pyte(가상 터미널)로 키를 흘려 넣고 화면을 캡처.
  - `-u lsh`(BM 40대, VM 240대): `[대기]→[진행]→[완료]`, 경과 시간 증가, ↑ Enter 로 이전 단계 로그·PgUp, 진행 중 단계 로그가 따라감, 라이선스에서 모니터가 닫히고 선택 화면 → `0`(vcsim 은 Evaluation Mode 총량 0 뿐이라 할당 안 되고 다시 물음) → `q` → 모니터 복귀 `[취소]`, 끝나면 커서 `[종료]`, Enter 1번 "한 번 더 Enter" 안내, 2번 종료 → 최종 요약, 종료코드 0.
  - `-u fail_nohost`: `포트그룹 생성 [실패] 성공 1 / 스킵 0 / 실패 1`, 나머지 `[중단]`, 커서가 실패 단계 → Enter 로 원인 로그 → `[종료]` Enter 두 번 → 요약에 로그 끝 5줄, 종료코드 1.
  - Ctrl+C: `vm_create` 진행 중 1·2번은 안내만(도구 계속 실행 — 프로세스 확인), 3번째에 `vm_create` 종료·터미널 복원·`[중단]` 요약, 종료코드 130, 남은 프로세스 없음.
  - 파이프 입력(`printf ... | vm_setup.sh -u lsh`)과 터미널 + `VMSETUP_MONITOR=0`: 모니터 없이 예전처럼 출력, 라이선스는 `q`로 취소, 종료코드 0.
  - OS6 컨테이너(`bin_os6` 실행파일, bash 4.1.2)에서 `-u lsh` 모니터 전 과정 동일하게 동작, 종료코드 0.
  - 회귀: `검증/vmsetup_test.sh` 는 이번 변경 전(`09dd730`)부터 깨져 있었다(0/48 — `vswitch_<user>.txt` 를 옛 위치 `SPEC_DIR` 에 만듦). 경로만 고친 임시 사본으로 .58 `/root/v2work/V2`(브랜치로 갱신, 이전 것은 `V2.bak-20260926`)에서 돌리면 변경 전·후 **PASS/FAIL 목록이 동일**(24/24 — 실패 24건은 둘 다 시험용 vcsim 에 `HostPowerSystem` 이 없어 `power_setting` 이 실패하는 것).
  - 미확인: 실제 라이선스 할당 성공 경로(vcsim 에 쓸 수 있는 라이선스가 없음) — 실제 vCenter 에서 확인 필요.

## 2026-09-26 — `power_setting`/`mac_info` 실행 순서에 편입, OS 버전·인프라 입력, MAC 디스크 자동매칭

- **`vm_setup.sh`**: 시작할 때 "설치 정보"로 OS 버전(`MAC_ARGSTR`)/인프라(`MAC_ARG1`)를 묻는다(환경변수로 이미 있으면 생략). 전에는 파이프라인 맨 끝에서 BM 전체를 대상으로 한 번만 돌던 `mac_info`를 **스펙마다 `vm_create` 직후**로 옮기고, 그 뒤에 **`power_setting`(신규 편입)** → `affinity_setting` → `lpage_setting` 순으로 실행한다(`workflow.mmd`가 가리키던 순서에 코드를 맞춤). `power_setting` 실패는 다른 도구처럼 그 자리에서 중단, 이미 고성능인 호스트는 스킵(정상).
- **MAC 목록 디스크(`sda5` 다음 정수) 자동매칭**: 고정값을 그대로 쓰던 것을, 그 ev 의 스펙 `disk-evNN` 값을 고정 용량 `480/600/960/1200/1900/7600` 중 **가장 가까운 값**(거리가 같으면 큰 값)으로 자동 변환하도록 바꿨다. `mac_info`(Go) 는 그대로 두고 `vm_setup.sh` 가 출력 줄의 10번째 칸을 바꿔치기한다(OS6용 `mac_info.gz` 재빌드 불필요). 스펙마다 결과를 `run_<user>/mac_all.txt` 에 이어붙이고, 전 스펙이 끝난 뒤 `awx_route` 로 한 번에 복사한다.
- **실행 계획 표시**: `설치 정보` 줄, 스펙별 `MAC 디스크(sda5, 자동매칭)` 표(`print_ev_kv` 재사용), `power_setting` 줄 추가.
- `setup.sh`/`build_os6.sh` 대상에는 `power_setting` 이 이미 있었고, 이번에 `bin_os6/power_setting.gz` 를 실제로 만들어 추가(다른 도구와 동일하게 OS6 서버에서 동작).
- **영향 범위**: `VMsetup/vm_setup.sh`, `bin_os6/power_setting.gz`(신규), `VM-10대-확장-및-SPEC_DIR-공유/검증/vmsetup_test.sh`(`MAC_ARGSTR`/`MAC_ARG1` 환경변수로 새 질문 우회), `VM-10대-확장-및-SPEC_DIR-공유/검증/saccae/사용법.txt`, `VMsetup/README.md`, `VMsetup/workflow.mmd`.
- **검증** (.58, vcsim): `bash setup.sh` 8개 대상 빌드 성공. `vm_setup.sh -u lsh` 전 과정(OS 버전 `abc` 오류 재입력 → `8.10` 정상 입력, 인프라 입력, vswitch → vm_create → mac_info → power_setting → affinity → lpage → 스펙 체크)이 종료코드 0. `awx_route/lsh.txt` 240줄, 3번째 칸=인프라, 11번째 칸=OS 버전, 10번째 칸=480(ev01 disk 500, ev02~06 disk 200). 경계값(`TST-CAE002-GROUPCHECK-DEMO`에 disk 400/540/800/10000 임시 적용): 480/600/960/7600 확인(540→600 동률 규칙 포함) 후 원복. 재실행 시 포트그룹/VM/전원 정책 모두 스킵(정상), 종료코드 0. `MAC_ARGSTR`/`MAC_ARG1` 환경변수가 있으면 질문을 건너뛰는 것 확인. OS6: 빌드 서버(.60, `/opt/go1.20`)에서 `build_os6.sh` 12개 전부 성공 → `bin_os6/power_setting.gz`(신규) → .58의 CentOS 6 podman 컨테이너에서 `setup.sh --os6` 12개 전부 설치 성공, `power_setting -h` 정상 실행 확인.

## 2026-09-25 — `power_setting`(BM 전원 고성능) 추가, `vm_setup.sh`에 MAC 수집 + `awx_route`

- **`power_setting-source` (신규)**: BM(ESXi 호스트) 전원 관리 정책을 고성능(`static` / `High Performance`)으로 설정. 입력은 vCenter 주소와 BM 목록 파일(`<user>.txt` 그대로)뿐. 호스트 병렬(`-concurrency`, 기본 20), 기본 계정 `lscsystems@vsphere.local`, 이미 고성능이면 스킵. 목록에 도메인 없이 hostname 만 적어도 `vswitch_setting`과 같은 규칙(정확한 이름 → 짧은 이름, 둘 이상이면 에러)으로 찾는다. vm-param-check 의 `host power policy`(기대값 `High Performance`)와 같은 정책을 맞춘다.
- **`vm_setup.sh`**: 스펙 체크 뒤 7단계로 `mac_info` 실행. `MAC_ARG1`/`MAC_ARGINT`/`MAC_ARGSTR`(스크립트 위쪽 변수 또는 환경변수)이 비면 건너뜀. `awx_route=""` 를 채우면 결과를 `awx_route/<user>.txt` 로 복사. 실행파일 확인 목록에 `mac_info` 추가, 실행 계획에 MAC 수집 줄 추가.
- **`setup.sh`/`.gitignore`**: 빌드 대상에 `power_setting` 추가.
- **영향 범위**: `VMsetup/power_setting-source/`(신규), `VMsetup/vm_setup.sh`, `setup.sh`, `.gitignore`, `README.md`/`ARCHITECTURE.md`/`VMsetup/README.md`/`VMsetup/workflow.mmd`.
- **검증**: vcsim(govmomi v0.46)에서 `vm_setup.sh -u <test>` 전 과정 → mac_info 출력이 `awx_route/<test>.txt` 로 복사되는 것 확인. `power_setting`은 hostname 조회·없는 호스트 에러·종료코드 1 확인. vcsim 에 `HostPowerSystem` 이 없어 **정책 변경 자체는 실제 ESXi 에서 확인 필요**.

## 2026-09-24 — vm_create/lpage_setting 실행 계획도 ev 범위로 묶어 표시

- **`vm_setup.sh`**: `affinity_setting`이 이미 하던 그룹핑(`[ev01]`/`[ev02~ev06]`, 값이 같은 ev를 `ev_ranges`로 범위 표시)을 `vm_create`/`lpage_setting`에도 적용했다. `print_ev_kv` 함수 추가. 전에는 `-ev01Cpu=16 -ev02Cpu=8 ...` 식으로 ev마다 다 나열해서 값이 같은 ev를 눈으로 비교하기 번거로웠다.
- **영향 범위**: `VMsetup/vm_setup.sh`.
- **검증**: `.58`에서 `TST-CAE002-GROUPCHECK-DEMO` 스펙(검증/saccae/SPEC_DIR)으로 `ev01: Cpu=16 Mem=64 Disk=500 Share=8000` / `ev02~ev06: Cpu=8 Mem=32 Disk=200 Share=nomal`, `lpage_setting`도 `ev01`/`ev02`/`ev03~ev06`로 정확히 묶여 출력되는 것 확인.

## 2026-09-24 — `setup.sh`에 `OS6_hostname` 추가 (호스트 이름으로 OS6 강제 지정)

- **`setup.sh`**: 커널/배포판 자동 판단으로 OS6 여부를 못 잡는 경우를 위해 `OS6_hostname="host1|host2"`(파이프로 여러 대) 환경변수를 추가했다. 이 목록에 현재 호스트 이름(`hostname`)이 있으면 다른 조건과 무관하게 OS6 취급(`bin_os6/*.gz` 설치).
- **영향 범위**: `setup.sh`, `README.md`.
- **검증**: `.58`(hostname=`test-server`)에서 `OS6_hostname="test-server|other-host"`로 판단 로직이 `OS6=1`을 내는 것 확인.

## 2026-09-24 — 실행할 때마다 셸의 비밀번호 export 지우고 시작

- **`vm_setup.sh`**: 시작하자마자 `unset VC_PASSWORD VC_PASS VCENTER_PASS`. 이전 실행(또는 다른 도구 테스트)에서 다른 값으로 export 해 둔 비밀번호가 셸에 남아 있으면, 암호 파일을 건너뛰고 그 값으로 로그인을 시도해 "Login failure"가 나는 사고가 반복돼서 방지책으로 넣었다. 암호는 이제 항상 암호 파일 → 직접 입력 순으로만 받는다(환경변수로 미리 주입하는 경로는 없앰).
- **영향 범위**: `VMsetup/vm_setup.sh`, `VMsetup/README.md`.

## 2026-09-24 — user 메뉴 고정 목록·직접 입력, vswitch_<user>.txt 위치를 VMsetup 으로 이동

- **user 선택(`vm_setup.sh`)**: `0) list`(각 user BM 목록 미리보기) 대신 `0) 직접 선택`(user 이름을 그 자리에서 입력)으로 바뀌었다. 번호 목록(`1~3`)은 이 폴더의 `*.txt` 를 훑는 대신 자주 쓰는 user(`lsh`/`ljh`/`dhk`)를 고정으로 보여준다. `-u <user>` 로 목록에 없는 user(예: 실패 테스트용 `fail_*`)를 쓰는 것은 그대로 된다.
- **`vswitch_<user>.txt` 위치 변경**: `SPEC_DIR/vswitch_<user>.txt` → `VMsetup/vswitch_<user>.txt`(`vm_setup.sh`, `<user>.txt` 와 같은 폴더). `SPEC_DIR` 은 이제 스펙 폴더(`<CAE폴더명>/`)만 담당한다. `vswitch_pgname.sh` 로 IP→포트그룹명 변환할 때도 같은 폴더의 파일을 가리키면 된다.
- **영향 범위**: `VMsetup/vm_setup.sh`(`VSW_FILE` 경로, `select_user()`), `VMsetup/README.md`, `README.md`, `ARCHITECTURE.md`, `PR_CHECKLIST.md`, `VMsetup/user.txt.example`, `SPEC_DIR/vswitch_user.txt.example` → `VMsetup/vswitch_user.txt.example` (파일 이동).
- **검증**: `.58` 검증 환경(vcsim)에서 `bash vm_setup.sh` → 번호 선택 → `VMsetup/vswitch_<user>.txt` 를 읽어 포트그룹 생성부터 VM 생성·affinity·lpage 까지 정상 완료 확인(495대, 성공 495/실패 0).

## 2026-09-24 — user 메뉴, CAE 번호 변경, 색상, 생성 후 스펙 체크, 비밀번호 암호화, OS6 실행파일

- **user 선택(`vm_setup.sh`)**: `-u` 는 그대로. 없으면 이 폴더의 `<user>.txt` 를 번호로 보여준다(`0) list` = 각 user 의 BM 목록·포트그룹 파일 유무).
- **CAE 번호**: 스펙 매칭은 원래 CAE/LSI 뒤 숫자를 빼고 비교한다(vm-param-check `NormalizeFolderName`) — `SAC-CAE001` 스펙을 `SAC-CAE100` 포트그룹으로 실행해도 같은 스펙(시험으로 확인). 새로 **VM 표 확인 뒤 "CAE 번호를 바꾸시겠습니까? (y/N)"** — y 면 폴더별 새 번호를 받아 이번에 만드는 포트그룹 이름(BM 포트그룹·VM 어댑터 1)에 반영. `# 숫자변경기능` 주석 아래 `ask_cae_number` 한 줄을 주석처리하면 꺼진다.
- **색상**: 머리글(청록)·`[INFO]`(초록)·`[경고]`(노랑)·`[오류]`(빨강)·질문(굵게). 터미널일 때만 켜고 파일/파이프로 돌리면 끈다. `NO_COLOR=1`/`VMSETUP_COLOR=never|always`.
- **BM→스펙 확인 단계 삭제 (동작 변경)**: 표와 y/n 을 없애고 VM 표에 스펙 열을 넣었다("위 스펙·포트그룹 할당이 맞습니까?"). 자동으로 못 정한 BM 만 번호로 고른다. 수동 선택할 VM 이 없으면 VM 표를 한 번만 보여준다.
- **affinity 설정값 출력**: 실행 계획에 스펙별 affinity 파일 내용을 보여준다. 내용이 같으면(이름이 달라도) 한 번만, 쓰는 ev 는 `[ev01~ev99]`, `[ev01,ev03,...]` 로.
- **생성 후 스펙 체크**: 실행이 끝나면 만든 VM 만 실행한 스펙으로 vm-param-check(`-specFolder`, 새 옵션)를 돌려 `[일치]`/`[차이]`와 항목별 개수를 보여준다. 로그·CSV 는 `run_<user>/check_<번호>.*`. 차이가 있어도 중단하지 않고 `-fix` 명령을 안내. ev01 cores/numa 가 없는 스펙은 체크할 수 없어 계획 단계에서 경고하고 건너뛴다.
- **계정·비밀번호**: 기본 계정 `lscsystems@vsphere.local`, `-id <계정>`(기존 `-i` 도 됨). 비밀번호는 `VC_PASSWORD` → `../secret/` 암호 파일 → 입력. `../passwd_update.sh` 로 vCenter/ESXi 비밀번호를 등록·갱신(별도 키 파일 `secret/key`, `openssl enc -aes-256-cbc -md sha256 -salt -a` — OS6 openssl 1.0.1e ↔ OS8 1.1.1k 양방향으로 풀리는 것 확인). 키와 함께 `secret/` 을 복사하면 다른 서버에서도 쓴다.
- **기존 vm-param-check 파일 연동**: SPEC_DIR 은 `-s` → `vm-param-check/SPEC_DIR`(있으면) → `../SPEC_DIR` 순(vm_setting_check_insert.sh 와 같은 순서). affinity 줄이 없는 예전 스펙이면 "지금 ev 별 affinity 를 골라 이 스펙에 추가할까요?" — y 면 골라서 스펙 파일에 추가.
- **OS6**: 실행파일이 없을 때 도구별 setup.sh 대신 V2 의 `setup.sh <이름>` 을 부른다(OS6 면 `bin_os6/` 에서 설치).
- **버그 수정**:
  - `run()` 실패 메시지의 종료코드가 항상 0 으로 찍히던 것(이번 변경 중 생긴 것, 시험에서 발견).
  - `vm_create`: 여유공간 -1 을 "데이터스토어를 못 찾음" 표시로 겸해 써서, 여유공간이 -1 보다 작게 보고되면(vcsim 과할당) **만들 VM 이 없는 재실행도** 모든 호스트가 "데이터스토어 정보를 읽지 못했습니다"로 실패했다 → 찾았는지를 따로 기록. 같은 코드의 `.claude/VM/VM_setup/vm_create-source`, `.claude/VM/vm-setting-go-lang/main_vm_create.go` 에도 적용.
- **영향 범위**: `vm_setup.sh`, `vm_create-source/main.go`, `../setup.sh`, `../build_os6.sh`(새), `../bin_os6/`(새), `../passwd_update.sh`·`../secret_lib.sh`(새), `../.gitignore`, `vm-param-check/main.go`(`-specFolder`), `vm-param-check/vm_setting_check_insert.sh`, 검증 환경(`검증/saccae`, `검증/cmd/vcsimenv` `-username/-password/-noDsHosts`)
- **검증**: `vmsetup_test.sh` 48/48(새 V12~V17: user 메뉴, CAE 번호 무시 매칭·변경·주석처리로 끄기, affinity 출력·생성 후 체크, SPEC_DIR 연동, affinity 추가, `-id`+암호 파일/틀린 비밀번호), `scenarios.sh` 39/39, `go test` 통과. saccae 환경(vcsim): ev99 BM 5대 495대 생성 43초, 실패 케이스 11개(`실패테스트사용법.txt`), 회사 이전 모의(V2 + 예전 vcenter.txt·SPEC_DIR 복원 → affinity 추가 → 생성·체크). CentOS 6.10 컨테이너(bash 4.1.2, openssl 1.0.1e)에서 `setup.sh` 자동 OS6 설치 → 암호 파일 → VM 240대 생성·체크까지 성공(컨테이너라 커널은 4.18 — 실제 2.6.32 커널에서는 돌려보지 못함).

## 2026-09-23 — 호스트당 VM 1~99대 (ev01~ev99)

- **상한 10 → 99 (`vm_create`, `affinity_setting`, `lpage_setting`, `tag_setting`, `vm_setup.sh`, vm-param-check)**: 방식은 그대로이고 개수만 늘었다. `-vmCount`/`-vm_cnt` 1~99, `-ev01Cpu`~`-ev99Share`, `-affinityFile01`~`99`, `-ev01Cores`~`-ev99Numa`. ev01 필수·연속 규칙·값 없는 ev 제외·affinity 파일 필수(같은 파일 공유 가능)도 그대로다.
  - 99가 상한인 이유: VM 이름이 `ev%02d` 두 자리라서. 100번째(`ev100`)는 vm-param-check 그룹 판정에서 `ev10`으로 잘못 잡힌다.
- **도움말 정리**: ev02~ev99 옵션은 번호만 다르므로 `-h`에서 `-ev02~99Cpu`, `-affinityFile02~99`처럼 한 줄씩만 보인다(vm-param-check `-h`도 `-cpu-ev02~99` 등). 실제로 쓰는 옵션 이름은 바뀌지 않았다.
- **`vm_setup.sh` vim 스펙 템플릿**: 빈 틀은 예전처럼 ev10까지만 두고(99개를 다 넣으면 수백 줄), ev11~ev99는 같은 규칙으로 줄을 직접 추가하라는 안내를 넣었다. 저장 시에는 ev99까지 읽는다.
- **검증 (vcsim)**: `scenarios.sh` 39/39 PASS — 새 S6: 호스트 2대 × 99대 = 198대 생성, affinity(ev01~ev99 같은 파일)/lpage ev99 적용, 100은 `vm_create`/`affinity_setting`/`tag_setting` 모두 거부, ev01+ev99만 주면 연속 규칙 오류, `-h` 묶음 표시, vm-param-check `-specExport` `groups=99`. `vmsetup_test.sh` 36/36 PASS — 새 V11: 템플릿 밖 ev11/ev12를 넣은 스펙을 `vm_setup.sh`로 실행해 24대 생성 + ev12 affinity/lpage 적용.
- **실환경(home-test, vCenter 192.168.0.50 / ESXi 192.168.0.59)**: `-vmCount=99` → 기존 `192ev01`/`192ev02`는 건너뛰고 `192ev03`~`192ev99` **97대를 22초**에 생성(rc=0). `affinity_setting -vm_cnt=99`(ev01~ev99 같은 파일) 99대 성공·재조회 일치 **7초**, `lpage_setting` ev03~ev99 97대 **5초**. 97대 모두 cpu/Shares/affinity/1GB 페이지 확인. 기존 두 VM은 이미 가진 affinity 값과 같은 파일을 써서 실행 전후 덤프 차이 없음. `vm-param-check`가 `192ev57`/`192ev99`를 ev57/ev99 그룹으로 판정(`-cpu-ev57=4`는 의도대로 FAIL, ev99 항목은 OK). 매핑 파일을 비워서 어댑터는 없음(`portgroup` 설정없음).

## 2026-09-23 — FQDN/짧은 이름 교차 매칭, 실패 시 종료코드, affinity 자동 계산 삭제, vCenter 번호 선택

- **호스트 이름 매칭(`vm_create`, `vswitch_setting`)**: 파일의 BM 이름과 vCenter 등록 이름이 각각 FQDN이든 짧은 이름이든 찾는다 — 정확히 같은 이름이 있으면 그것, 없으면 첫 `.` 앞부분끼리 비교해서 **하나뿐일 때만** 쓴다(여러 대면 오류). 예전에는 `vm_create`만 "vCenter가 FQDN이고 파일이 짧은 이름"을 찾았고, `vswitch_setting`은 정확히 같은 이름만 찾아서 짧은 이름으로 적으면 **포트그룹만 안 만들어지고 VM은 만들어지는** 어긋남이 있었다.
- **실패하면 종료코드 1 (동작 변경)**:
  - `vm_create`: 호스트를 못 찾음/같은 이름 여러 대/데이터스토어 없음을 `[오류]`로 출력하고(예전에는 **메시지 없이** 건너뜀), 이런 호스트나 VM 생성 실패가 있으면 끝에 요약 후 종료코드 1.
  - `vswitch_setting`: 호스트를 못 찾음/포트그룹 생성 실패가 있으면 종료코드 1.
  - **이미 있는 VM/포트그룹은 정상**(종료코드 0). vcsim은 이미 있는 포트그룹을 `DuplicateName`으로 돌려줘서 `AlreadyExists`와 함께 "이미 존재"로 처리한다.
  - 그래서 `vm_setup.sh`가 실패한 단계에서 멈춘다(예전에는 계속 진행해 `[완료]`까지 출력). 원인을 고치고 다시 실행하면 이미 만든 것은 건너뛴다.
- **affinity 자동 계산 삭제 (동작 변경)**: `affinity_setting`은 `-vm_cnt` 범위의 ev마다 `-affinityFileNN`이 **필수**다. 예전에는 파일이 없으면 `-ht`로 CPU 0번부터 1:1 계산해서 **ev01~ev10이 같은 물리 CPU에 겹쳐 고정**됐다. 파일 내용 `AUTO`도 오류. `-ht`는 예전 명령줄이 깨지지 않도록 받아서 안내 후 무시한다.
  - **여러 ev에 같은 파일 지정 가능**(`-affinityFile01=affinity_ev01.txt -affinityFile02=affinity_ev01.txt ...`, 스펙에서는 `affinity-ev02=affinity_ev01.txt`).
  - `vm_setup.sh`: 스펙에 `affinity-evNN`이 없는 ev가 있으면 그 스펙은 자동 할당하지 않고 이유를 알린다. vim 스펙 입력 후 ev별 affinity는 **1) 직전 ev와 같은 파일(ev02부터, Enter) / 2) 기존 파일 / 3) vim 입력**. 2번에서 같은 스펙 폴더의 파일을 고르면 복사하지 않고 그대로 가리킨다.
  - 예시 스펙(`SPEC_DIR/TST-CAE001-SAMP48c-QRST`)에 `affinity-ev02`와 `affinity_ev02.txt`를 추가했다.
  - vm-param-check의 체크(ev01 affinity 파일이 없을 때 `-ht` 기반 기대값 계산)는 체크 기능이라 그대로 두었다.
- **`vm_setup.sh` vCenter 선택**: `-v`가 없으면 `vcenter.txt`(V2 폴더 → 없으면 vm-param-check 폴더) 목록을 번호로 보여주고 고른다(`0` 직접 입력). user별 마지막 실행 vCenter를 `run_<user>/last_vcenter`에 기억해서 시작할 때 출력하고 목록에 `<- 이전 실행`으로 표시, Enter = 이전 실행. `-n`은 vCenter를 묻지 않는다. `vcenter.txt.example` 추가, V2 루트 `vcenter.txt`는 git 제외.
- **`vswitch_pgname.sh`**: 폴더명을 물을 때 Enter = 직전에 입력한 폴더명.
- **검증(록키, vcsim)**: `검증/scenarios.sh` 32건 PASS — 회귀 비교(수정 전/후 바이너리, ev01~ev03에 **같은 affinity 파일** 지정)에서 VM 12대 덤프·출력 차이 0건. 추가 S5: 파일 없는 ev/`AUTO` 파일 오류 종료, `bm1`→`bm1.example.com`·`DC0_H0.example.com`→`DC0_H0` 교차 매칭(vswitch/vm_create), 없는 호스트·짧은 이름 중복(`dup.a.com`/`dup.b.com`) 오류 + 종료코드 1, 재실행(이미 있음) 종료코드 0. `검증/vmsetup_test.sh` 34건 PASS — 추가: 재실행 정상 완료, 짧은 이름 파일 + FQDN 호스트 전 과정, vCenter 번호 선택/기억/Enter/`-n`/대체 경로, affinity 2번(다른 폴더 복사·같은 폴더 참조), affinity 없는 스펙 경고, 없는 호스트에서 중단. 실환경(home-test)에서는 이번 변경을 돌리지 않았다.

## 2026-09-22 — `vswitch_pgname.sh` 신설 (IP → `-cae-a-b-c-0` 포트그룹명 변환)

- **`VMsetup/vswitch_pgname.sh`(신규)**: `vswitch_${user}.txt`의 2번째 컬럼이 이미 `<폴더명>-cae-a-b-c-d` 형식이면 그대로 두고, IP(`a.b.c.d`)면 폴더명을 입력받아 `<폴더명>-cae-<a>-<b>-<c>-0`으로 바꾼다(**항상 `/24` 가정, 마지막 옥텟은 0 고정**). 둘 다 아니면 경고만 내고 그대로 둔다. 파일을 그 자리에서 바꾸고 원본은 `<파일>.bak`로 남긴다. 인라인 주석이 있던 줄을 변환하면 그 주석은 사라진다(문서화된 동작).
- `vm_setup.sh` 자체 로직은 건드리지 않았다 — 변환은 `vm_setup.sh` 실행 전 별도 단계다.
- **검증**: CAE 형식 줄(변경 없음), 유효 IP 2건(폴더명 입력 → 변환), CAE 형식도 IP도 아닌 줄(경고 후 유지), 빈 줄/주석 줄(유지), 인자 없음(사용법 출력 후 종료코드 2), 폴더명 빈 입력(경고 후 원본 유지) — 전부 기대대로 동작. `bash -n` 통과.

## 2026-09-22 — V2: 루트 `setup.sh` 신설 (전체 오프라인 빌드)

- **`V2/setup.sh`(신규)**: 11개 도구의 `setup.sh`를 한 번에 돌려 빌드하고 성공/실패를 요약한다(`bash setup.sh`, 도구 이름으로 일부만, `-l` 목록, `-c` 정리). `GOPROXY=off`, `GOFLAGS=-mod=vendor`, `GOTOOLCHAIN=local`, `GOSUMDB=off`를 강제해서 모듈·새 Go 툴체인을 내려받지 않는다. Go 없음/버전 낮음(1.26.5 미만)/`govendor` 없음은 빌드 전에 원인을 알리고 멈춘다. 각 도구의 `setup.sh`는 그대로라 도구 하나만 직접 빌드해도 된다.
- **검증(록키, 새로 받은 V2 브랜치)**: `unshare -rn`으로 네트워크를 끊은 상태에서 11개 전부 성공, 도구 지정/`-l`/`-c` 동작, 알 수 없는 도구·Go 없음·Go 1.20·govendor 없음은 원인 메시지와 종료코드 1, 소스를 일부러 깨뜨리면 그 도구만 실패로 요약하고 나머지는 계속 빌드.

## 2026-09-22 — V2: `vm_setup.sh` 신설 (스펙·포트그룹 자동 할당 → y/n → 수동 선택 → vim) + home-test 실환경 검증

- **`vm_setup.sh`(신규)**: `VMsetup/<user>.txt`(BM 목록) + `SPEC_DIR/vswitch_<user>.txt`(BM 포트그룹 VLAN)로 스펙 결정 → 포트그룹 결정 → `vswitch_setting` → 스펙별 `vm_create` → `affinity_setting` → `lpage_setting`을 한 번에 실행한다. 사용법은 README "2. 사용 방법" 참고.
  - **스펙 자동 할당**: 포트그룹 이름 `<폴더명>-cae-a-b-c-d`에서 폴더명을 뽑아 `vm-param-check -specExport`로 SPEC_DIR 스펙을 찾는다(차수만 다른 폴더는 같은 스펙). BM→스펙 표를 보여주고 `(y/n)`. `n`이거나 자동으로 못 정한 BM은 목록에서 번호 선택(Enter=직전 선택), 목록에 없으면 `0`으로 vim.
  - **vim 스펙 입력**: 모든 항목이 `키=""` + 주석 설명. 저장하면 `SPEC_DIR/<folder>/`가 새로 생긴다(`folder`가 비었거나 CAE 규칙 위반이거나 같은 스펙이 이미 있으면 오류 안내 후 다시 편집, 검증은 `-initFolder`/`-specExport`를 그대로 재사용). 이어서 값이 있는 ev마다 **affinity를 자동 / 기존 파일 선택 / vim 입력** 중에서 고른다(vim 템플릿은 vCPU 수만큼 `sched.vcpuN.affinity=""` 줄).
  - **포트그룹(네트워크 어댑터 1) 할당**: BM에 포트그룹이 1개면 그 BM의 모든 VM, 여러 개면 스펙 폴더명과 이름이 맞는 것이 하나일 때 자동. VM→포트그룹 표를 `(y/n)`, 자동으로 못 정한 VM/`n`이면 번호 선택(**`a<번호>` = 그 BM의 VM 전체에 적용**), 목록에 없으면 vim(`hostname=""`, `portgroup=""`). 포트그룹 신규 생성(VLAN 입력)은 지원하지 않는다.
  - 실제 vCenter를 바꾸는 단계 직전에 실행 계획을 보여주고 한 번 더 확인한다. `-n`이면 계획까지만 보이고 종료(vCenter 접속 없음).
  - 스펙 값 → 도구 옵션: `cpu/mem/disk/shares-evNN` → `vm_create`(disk·shares 쉼표 목록은 첫 값), `ht` → `affinity_setting -ht`, `affinity-evNN` → `-affinityFileNN`, `cores`(소켓당)/`numa`(노드당 vCPU) → `lpage_setting` 총 코어(=cpu)/소켓 수/NUMA 노드 수.
  - **`affinity_setting`/`lpage_setting`에는 짧은 이름 목록(`vmbase_<k>.txt`)을 넘긴다**: 두 도구는 worklist 문자열을 그대로 VM 이름 접두어로 쓰고, `vm_create`는 BM 이름의 `.` 앞부분만 쓴다. `esxi-node-001.domain` 같은 BM이면 VM 이름은 `esxi-node-001ev01`인데 두 도구가 `esxi-node-001.domainev01`을 찾아 VM을 못 찾는다(실환경 `192.168.0.59` → `192ev03`에서 발견, vcsim에 도메인 붙은 호스트를 추가해 회귀 시험 추가).
- **`tag_setting`은 포함하지 않았다**: 스펙에 DEPT_NAME/PURPOSE/VM_TYPE 값이 없어서 단독 실행한다.
- **검증 — vcsim(록키)**: `검증/vmsetup_test.sh` 21건 PASS — 자동 할당 실행(4대 생성/포트그룹/affinity/lpage/shares), 스펙 후보 2개 모호 → 수동 선택 + 포트그룹 2개는 스펙 폴더명으로 자동 선택, vim 경로(잘못된 폴더명 → 다시 편집 → 저장, ev01 자동/ev02 vim affinity, 포트그룹 수동/vim), `n` 전체 수동, `a<번호>`, 도메인이 붙은 BM(`bm1.example.com` → `bm1ev01`), `-n`이 vCenter를 바꾸지 않음. vim은 가짜 편집기(`VM_SETUP_EDITOR`)로 템플릿을 채워 시험했고 **실제 vim 화면은 확인하지 않았다**.
- **검증 — home-test 실환경(vCenter 192.168.0.50, ESXi 192.168.0.59)**: 테스트용 데이터센터 `V2TEST-DC`를 하나 더 만들어 데이터센터 2개 상태에서 진행했고, 끝나고 VM·포트그룹·데이터센터를 전부 지워 원래 인벤토리와 같음을 확인했다(기존 `192ev01`/`192ev02`도 테스트 전후 설정 덤프 동일).
  - **수정 전 도구 재현**: `vm_create`는 `데이터센터가 2개 존재하여 자동 선택이 불가합니다`로 종료, `lpage_setting`은 `please specify a datacenter`로 실패.
  - `vswitch_setting`: 같은 BM에 포트그룹 2개(VLAN 3901/3902) 생성.
  - `vm_create`(`-datacenter` 없이, ev01~ev10): 이미 있는 `192ev01`/`192ev02`는 건너뛰고 ev03~ev10 **8대를 3.7초**에 생성, `-mapFile` VM 키로 ev05만 다른 포트그룹.
  - `lpage_setting`: ev03~ev10 8대 성공(기존 두 VM은 대상에서 제외).
  - `nic_assign`: 전원 꺼진 VM은 `conn=false/start=true`(전원 켤 때 연결 체크), **전원을 켠 VM(`192ev04`)에서 포트그룹을 바꿔도 `conn=true/start=true`**, 재실행은 "이미 적용됨".
  - `vm-param-check -specRoot`: VM 폴더가 CAE 규칙이 아니라서 포트그룹 이름으로 스펙 폴더를 유추해 ev03~ev10 스펙(`-cpu-ev10` 등)이 적용되고 핵심 항목이 전부 OK.
  - **실환경에서는 `vm_setup.sh`를 끝까지 돌리지 않았다**: 랩 호스트 이름이 `192.168.0.59`라 VM 이름 접두어가 `192`가 되어, 이미 있는 `192ev01`/`192ev02`에 `affinity_setting`(ev01부터 적용)이 적용되기 때문이다. 대신 `vm_setup.sh -n`으로 실행 계획을 뽑아 그 계획의 도구·옵션을 그대로 실행했다. `vm_setup.sh`의 실행 흐름 자체는 vcsim에서 시험했다.

## 2026-09-22 — V2: 호스트당 VM 1~10대, 데이터센터 여러 개 대응, vswitch 병렬화, nic_assign 신설

V2(`.claude/VM/V2/VMsetup`)는 `.claude/VM/VM_setup` 복사본에서 시작했다. 원본 폴더는 수정하지 않았다(`vm-param-fix`는 V2에서 제외).

- **VM 1~10대(`vm_create`, `affinity_setting`, `lpage_setting`, `tag_setting`)**: ev01~ev03 고정이던 플래그를 반복문으로 ev01~ev10까지 등록한다. 기존 이름(`-ev01Cpu`, `-affinityFile02`, `-ev03Cores` 등)은 그대로다.
  - `vm_create`: `-vmCount` 1~10. **ev01 필수**, ev 번호는 **ev01부터 연속**이어야 한다(예: ev02 없이 ev03 → 에러로 중단). **값(`-evNNCpu`)이 없는 ev는 만들지 않는다** — `-vmCount`가 값이 있는 ev 수보다 크면 경고 후 있는 만큼만 만든다.
    - **동작 변경 1**: 예전 ev03 기본값(1 CPU/1GB/20GB/Share 1000)을 없앴다. `-vmCount=3`에 ev03 값을 안 주면 예전에는 기본값으로 ev03을 만들었지만 이제는 만들지 않는다.
    - **동작 변경 2(완화)**: 예전에는 `-vmCount=1`이어도 `-ev02Cpu`가 없으면 종료했다. 이제는 ev01만 있으면 된다.
  - `affinity_setting`: `-vm_cnt` 1~10, `-affinityFile01`~`-affinityFile10`.
  - `lpage_setting`: `-ev01Cores/Sockets/Numa`~`-ev10...`.
  - `tag_setting`: `-vmCount` 상한 10 검사만 추가(예전에는 상한 없음). 이미 병렬 + vCenter 전체 조회 구조였다.
- **데이터센터 2개 이상 / 폴더 여러 단계**:
  - `vm_create`: 예전에는 데이터센터가 2개 이상이면 `-datacenter` 없이 종료했다. 이제는 데이터센터별 goroutine으로 VM/호스트를 병렬 배치 조회해서, 호스트가 속한 데이터센터의 VM 폴더에 만든다. VM 이름 중복 검사는 모든 데이터센터 대상. 같은 이름의 호스트가 여러 데이터센터에 있으면 그 호스트만 건너뛴다. `-datacenter`를 주면 예전처럼 그 데이터센터로 한정한다.
  - `lpage_setting`: `finder.DefaultDatacenter()`(에러 무시) → vCenter 최상위부터 `ContainerView`로 VM 이름을 1회 조회. 예전에는 다중 DC에서 `please specify a datacenter`로 실패했다(vcsim 재현).
  - `mac_info`, `main_conn`: 데이터센터를 전부 돌며 같은 방식으로 찾는다(데이터센터 1개면 예전과 같은 조회·같은 출력 순서).
  - `affinity_setting`, `numa_preferht_setting`, `tag_setting`, `vswitch_setting`, `license_assign`은 원래 다중 DC에서 동작하는 구조라 이 부분은 변경 없음.
- **`vswitch_setting` 병렬화**: 호스트를 하나씩 순차 처리하던 것을 호스트 단위 워커풀(`-concurrency`, 기본 20)로 바꿨다. 같은 호스트의 포트그룹 여러 개는 호스트 안에서 순서대로 만든다. 출력 문구는 같고, 호스트별로 묶어서 완료순으로 찍는다. **한 BM에 포트그룹을 2개 이상 적는 것은 예전 코드도 지원했다**(수정 전 바이너리로 vcsim에서 2개 생성 확인).
- **`vm_create -mapFile` VM 이름 키**: 매핑 파일에 `bm001ev02 PG-B`처럼 VM 이름으로 적은 줄이 있으면 그 VM만 해당 포트그룹을 쓴다. 없으면 예전처럼 BM 이름 줄을 따른다(한 BM에 포트그룹이 여러 개일 때 VM별로 다르게 붙이기 위함).
- **`nic_assign-source` 신설**: 이미 만들어진 VM의 네트워크 어댑터 1을 할당표(`VM이름 포트그룹`)대로 바꾸고 "연결됨"과 "전원을 켤 때 연결"을 체크한다. `vm-network-migration` Step 3(`nm-connect`)의 `SetPortgroup` → `EnsureConnectState` 방식(반영 후 API로 다시 읽어 확인, 아니면 연결 상태만 재전송, 최대 5회)을 따른다. 전원이 꺼진 VM은 "전원을 켤 때 연결"만 확인한다. VM끼리는 워커풀 병렬, 이미 원하는 상태면 건드리지 않는다(멱등).
- **빌드**: 의존성을 `V2/govendor/`(govmomi 0.55.1-standard, 0.39.0)에 두고 각 `setup.sh`가 `../../govendor/...`를 `vendor`로 링크한다 → **V2 폴더만 받아도 폐쇄망 빌드 가능**. `license_assign-source`는 원래처럼 자체 `vendor/`를 쓴다.
- **영향 범위**: `vm_create-source/main.go`, `affinity_setting-source/main.go`, `lpage_setting-source/main.go`, `tag_setting-source/main.go`, `vswitch_setting-source/main.go`, `mac_info-source/main.go`, `main_conn-source/main.go`, `nic_assign-source/`(신규), 각 `setup.sh`(vendor 링크 경로).
- **검증(록키 192.168.0.58, vcsim)**: 10개 모듈 `go build`/`go vet` 통과, `nic_assign` 단위 테스트 통과. vcsim 시나리오 23건 전부 PASS:
  - **회귀**: 수정 전/후 바이너리를 같은 인벤토리(DC 1개, 호스트 4대)에 돌려 `vm_create`(ev01~ev03 12대)·`affinity_setting`·`lpage_setting` 결과를 VM 설정 덤프(numCPU/메모리/예약/Shares/extraConfig/부트순서/디스크/NIC)로 비교 — **차이 0건**, 출력 로그도 동일.
  - **10대**: 호스트 4대 × 10대 = 40대 생성, ev10 Shares=normal, affinity/lpage ev10까지 적용.
  - **규칙**: ev02 없이 ev03 → 에러, ev03 값 없음 → 2대만 생성+경고, `-vmCount=1`+ev02 없음 → 정상.
  - **데이터센터 3개 + 호스트/VM 폴더 3단계**: vm_create/lpage/affinity/vswitch/mac_info 정상. 같은 환경에서 수정 전 vm_create는 종료, 수정 전 lpage는 실패함을 확인.
  - **포트그룹 2개**: 같은 BM에 PG-A/PG-B 생성 → `-mapFile`에서 BM 키=PG-A, VM 키(ev02)=PG-B로 생성 → `nic_assign`으로 ev01/ev03을 PG-B로 변경(전원 켤 때 연결 체크), 재실행 시 "이미 적용됨".
  - **속도**: 데이터센터 1개·호스트 20대에서 `vm_create` 조회 경로 10회 평균 수정 전 0.0275s / 수정 후 0.0275s. 데이터센터 3개·폴더 3단계·호스트 60대는 0.0534s.
  - **미검증**: 전원이 켜진 VM의 "연결됨" 체크는 vcsim이 런타임 연결을 흉내내지 않아 실환경(home-test)에서 확인 예정.

## 2026-09-02 — `vswitch_setting-source` 코드 교체 (HostGroup 매핑 → vSwitch 포트그룹 생성)

- 메일(`go lang 모음 V2`)의 `main_vs.txt`로 `main.go` 전체를 교체했다. 기존 코드는 폴더명과 달리 클러스터 HostGroup(DRS 그룹)을 매핑하는 도구였는데, 새 코드는 폴더명 그대로 **`worklist.txt`의 (호스트, 포트그룹, VLAN)을 읽어 각 호스트 `vSwitch0`에 포트그룹을 일괄 생성**한다(`HostNetworkSystem.AddPortGroup`).
- 플래그 변경: `-url`/`-cluster`/`-concurrency` → `-vcTargetIP`(필수), `-id`, `-worklistFile`, `-targetVSwitch`. 비밀번호는 환경변수 `VC_PASSWORD`로 받는다.
- 오래된 빌드 산출물 `vswitch_setting`(옛 로직 바이너리)을 삭제했다. 폐쇄망에서 `bash setup.sh`로 재빌드해야 한다.
- `README.md`를 새 동작/플래그에 맞게 다시 작성했다.
- `go.mod`/`go.sum`/`vendor/`는 그대로 두었다. 새 코드가 쓰는 패키지(`object`, `view`, `mo`, `types`)는 모두 기존 `vendor/`에 포함돼 있다.
- **검증**: 이 환경에 Go 툴체인이 없어 빌드/실행 검증은 하지 못했다. 소스 교체와 import 대상이 vendor에 존재하는지만 확인.

## 2026-08-25 — `vm_create-source` 게스트 OS 지정 옵션(`-guestId`) 추가

- **`-guestId` 플래그 신설 (`main.go`)**: 기존에는 `rhel8_64Guest`가 소스에 하드코딩돼 있어 다른 OS로 만들려면 소스를 고쳐야 했다. 이제 `-guestId=rhel9_64Guest`처럼 인자로 지정할 수 있고, **아무것도 주지 않으면 종전과 동일하게 `rhel8_64Guest`가 기본값**으로 쓰인다.
  - 게스트 OS 식별자 목록은 vSphere 버전마다 달라지므로 도구에서 화이트리스트로 막지 않는다(막으면 새 OS가 나올 때마다 소스를 고쳐야 함). 빈 값만 즉시 거르고, 실제 유효성은 vCenter가 `CreateVM` 단계에서 판정한다.
  - 시작 시 `[INFO] 게스트 OS: <값> / 펌웨어: <값>`을 출력해서 어떤 값으로 만들어지는지 바로 확인할 수 있게 했다.
- **VM 생성 실패가 조용히 무시되던 문제 보완 (`main.go`)**: 예전에는 `CreateVM`/Task 실패 시 아무 출력 없이 넘어가서, 예컨대 `-guestId`에 오타가 있으면 `생성 대상 VM 12대`라고 찍은 뒤 아무것도 만들어지지 않은 채 `새로 생성할 VM이 없거나...`로 끝나 원인을 알 수 없었다. 이제 실패 사유를 출력하고(대수가 많을 때 로그가 넘치지 않도록 **처음 5건까지만** 상세 출력), 마지막에 **실패 총 건수**와 `-guestId` 확인 안내를 요약해 준다. 성공 경로의 동작·출력은 이전과 동일하다.
- **검증**: vcsim 기준 ① 옵션 미지정 → `[INFO] 게스트 OS: rhel8_64Guest`, 생성된 VM의 실제 `guestId`도 `rhel8_64Guest` ② `-guestId rhel9_64Guest` → 실제 `guestId`가 `rhel9_64Guest`로 반영됨(독립 호스트/클러스터 호스트 양쪽에서 확인) ③ 빈 값/공백만 준 경우 즉시 종료 — 3가지 모두 확인.
  - 잘못된 식별자에 대한 실패 처리는 vcsim이 `guestId`를 검증하지 않아 시뮬레이터로는 재현되지 않으므로, 소스 사본에 생성 실패를 강제 주입해 별도로 검증함(12건 실패 시 상세 5건 + `실패 12건 (전체 12건 중)` 요약이 정상 출력됨을 확인).

## 2026-08-25 — `vm_create-source` 속도 개선 (동작 변경 없음)

대상 호스트가 많을수록 vCenter 왕복(round-trip) 횟수가 선형으로 늘어나던 구간들을 전부 배치 조회로 바꾸고, VM당 Task 수를 줄였습니다. **생성되는 VM의 최종 설정값은 이전과 완전히 동일합니다.**

- **VM당 Task 2회 → 1회 (`main.go`)**: 예전에는 `CreateVM`으로 만든 뒤 별도 `Reconfigure` Task로 메모리 예약·CPU/메모리 Shares·`sched.mem.*` extraConfig·Secure Boot 해제를 넣었다. 이 값들은 생성 시점에 이미 확정돼 있고 device key에 의존하지 않으므로 **생성 스펙에 함께 담아** Task 1회로 처리하도록 바꿨다.
  - 단, **부팅 순서(BootOrder)만은 생성 이후에 남겨뒀다** — 실제 device key는 VM이 만들어진 뒤에야 확정되므로, 생성 스펙에 임시 음수 key로 넣으면 동작이 달라질 위험이 있어 의도적으로 합치지 않았다.
- **인벤토리 재귀 탐색 제거 (`main.go`)**: 설정 단계에서 VM마다 `finder.VirtualMachine()`으로 인벤토리를 다시 뒤지던 것을, 생성 Task가 돌려주는 MoRef(`task.WaitForResult()`)를 그대로 쓰도록 바꿨다. VM 대수가 많을수록 이 탐색이 급격히 느려지던 구간이 통째로 사라진다.
- **디바이스 목록 배치 조회 (`main.go`)**: 부팅 순서를 정하려고 VM마다 `Properties()`를 호출하던 것을, 생성된 VM 전체에 대해 1회 배치 조회로 바꿨다.
- **데이터스토어 배치 조회 (`main.go`)**: 사전조사 goroutine 안에서 호스트마다 `pc.Retrieve(datastore)`를 부르던 것을, 전체 호스트의 데이터스토어를 중복 제거해 1회 배치 조회하도록 바꿨다. 선택 로직은 그대로 각 호스트 자신의 데이터스토어 안에서만 최대 여유공간을 고르므로 결과는 동일하다.
- **리소스풀 배치 조회 (`main.go`)**: `HostSystem.ResourcePool()`은 내부적으로 `parent` 조회 + `ComputeResource` 조회로 **호스트당 2회** 왕복이 발생한다. 여러 호스트가 같은 클러스터를 공유하므로 부모를 중복 제거한 뒤 `ComputeResource`/`ClusterComputeResource` 타입별로 한 번씩만 조회하도록 바꿨다(govmomi 원본과 동일한 타입 분기).
  - 그 결과 **사전조사 goroutine 안에서는 vCenter 왕복이 아예 발생하지 않는다**(전부 맵 조회).
- **검증**: 변경 전(git HEAD) 바이너리와 변경 후 바이너리를 각각 별도 vcsim 인스턴스에 돌려 결과를 비교함. 독립 호스트(`ComputeResource`)와 클러스터 호스트(`ClusterComputeResource`)를 모두 포함한 4개 호스트 × `-vmCount=3` = **12대 생성**, 커스텀 ratio(`4000`)와 `nomal` 두 Share 모드를 모두 사용.
  - VM별 `numCPU`/`memoryMB`/`firmware`/`guestId`/`memoryReservationLockedToMax`/메모리 예약/CPU·메모리 Shares(level+ratio)/`sched.*` extraConfig/Secure Boot/부트 순서를 덤프해 비교 — **차이 0건**.
  - 디바이스(ParaVirtual SCSI, 디스크 용량, vmxnet3 NIC 포트그룹)도 12대 전부 비교 — **차이 0건**.
  - 재실행 시 이미 존재하는 VM을 건너뛰는 멱등성도 그대로 유지됨을 확인.
- **출력 문구 변경**: 2단계 진행 메시지가 `리소스 설정 대상 VM N대` → `부팅 순서 설정 대상 VM N대`로 바뀌었다(리소스 설정이 생성 단계로 옮겨갔으므로). 그 외 출력은 동일.
