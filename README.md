# Confluence Storage Format(`.xhtml`) 문서 모음

선택된 **28개 프로젝트**(HPC 17개 · VM 3개 · 공통 8개)에 대해 각 도구가 **무엇을 하는 도구인지**와 **사전 빌드된 바이너리·스크립트를 어떻게 실행하는지**를 **한국어 Confluence Storage Format(`.xhtml`)**으로 정리한 문서 모음입니다.

- **제공 형태**: 모든 Go 도구는 사전 빌드 완료된 실행 바이너리 기준(Go 빌드 절차 제외), Bash 스크립트는 배치 후 즉시 실행 기준
- **폴더 규칙**: `<프로젝트명>_docs/` (`<slug>.xhtml` + `README.md`)
- **양식 분류**:
  - `T1` 단일 CLI · 스크립트형 (3개)
  - `T2` 점검 · 수집 · 부하판정형 (3개)
  - `T3` 설정 변경 · 적용 엔진형 (6개)
  - `T4` 데몬 · TUI형 (2개)
  - `T5` 복합 Suite · 파이프라인형 (3개)

- **작성 방식**: 모든 `.xhtml` 은 ASD-STE100 규칙(짧은 문장, 한 단계에 한 동작, 도구 이름 반복)으로 쓴 **질문-답변 형식**입니다. 공통 구성: `툴/스크립트 경로` 칸(지워도 됨) → `0. 도구 요약` → `1. 명령 찾기` → `2. 준비` → 기능별 질문 → `문제가 생기면?` → `FAQ`. 여러 도구에 같은 제목이 있으면 제목 앞에 도구 이름을 붙입니다. Confluence Intelligence(질문형 AI)가 각 절만 읽어도 정확히 답하도록 했습니다. 모의 테스트·배포(빌드/업데이트) 내용은 넣지 않았습니다.

## 도구 찾기 목차 (`99_tools_index.xhtml`)

[`99_tools_index.xhtml`](./99_tools_index.xhtml) 은 사용자가 어떤 도구를 써야 할지 모를 때 Confluence Intelligence 가 **도구 이름**으로 안내하도록 만든 목차 페이지입니다.

- 하려는 일 → 도구 이름 · 실행 명령 표 (도구 전체, `gossh` 사용 가이드 포함)
- 비슷한 도구 고르는 기준 (`ip_change` vs `vm-ip-change`, `ldap_setting` vs `ldap_check`, `auto_setup` vs `pm_monitor` vs `setup_check` 등)
- 서버 OS 설치부터 인계까지 작업 순서별 도구
- 도구 이름순 전체 목록과 FAQ

---

## 사내 Confluence 업로드 방법 (그림 먼저, 본문 나중)

본문(`.xhtml`)과 그림(PNG)은 같은 `<프로젝트명>_docs/` 폴더에 있습니다. 그림은 첨부파일 이름으로 연결됩니다.

1. Confluence 페이지를 만들고 한 번 저장합니다. 이미 있는 페이지면 그대로 씁니다.
2. 폴더의 PNG 를 모두 선택해 페이지에 **먼저 첨부**합니다. **파일 이름을 바꾸지 마십시오.**
3. 페이지를 **편집** 모드로 열고 **소스 편집기(`<>`)** 를 엽니다. 기존 내용을 모두 지웁니다.
4. `.xhtml` 파일 내용을 전부 붙여 넣고 **Apply / 적용** 후 저장합니다. `<root>` 태그 없이 바로 시작하는 본문입니다.
5. 맨 위 **툴/스크립트 경로** 칸에 경로를 적습니다. 필요 없으면 표를 지웁니다.
6. 그림, 표, 목차가 보이는지 확인합니다.

- 한 폴더에 페이지가 여러 개면 페이지마다 PNG 를 따로 첨부합니다. 폴더의 PNG 를 모두 첨부해도 됩니다. 페이지별 그림 목록은 각 폴더 README 에 있습니다.
- 그림이 안 나오면 첨부파일 이름이 본문의 이름과 같은지 확인합니다.

## 2027-01-02 gosh 1.35.3 (화면 나누기 gosh -split)

| 문서 폴더 | 올릴 페이지 | 내용 |
|---|---|---|
| [`gosh_docs/`](./gosh_docs/README.md) | `gosh-split.xhtml` (새 페이지, PNG 9장 `gosh-split-*.png`) | 창 하나에 터미널 여러 개, 상태와 작업 찾기, 레이아웃, 키 모음, 클릭과 `Alt`+방향키로 칸 옮기기, 칸 안에서만 복사(1.35.3). archify 원본·HTML 포함 |
| [`gosh_docs/`](./gosh_docs/README.md) | `gosh-confluence.xhtml` 다시 붙여 넣기 (그림 그대로) | 명령 찾기에 `gosh -split` 행, 19절 추가 |
| 목차 | `99_tools_index.xhtml` | `gosh -split` 행 추가 |

## 2026-12-31 새 문서 (업무정리툴)

| 문서 폴더 | 올릴 페이지 | 내용 |
|---|---|---|
| [`업무정리툴_docs/`](./업무정리툴_docs/README.md) | `worklog.xhtml` (PNG 10장) | 업무량 엑셀을 만드는 윈도우 프로그램 사용 가이드, v0.27.0 실제 화면(시험값, 번호 표시). archify 원본·HTML 포함 |
| 목차 | `99_tools_index.xhtml` | 업무정리툴 행과 FAQ 추가 |

## 2026-12-30 gosh 교육용 문서 (새 문서)

| 문서 폴더 | 올릴 페이지 | 내용 |
|---|---|---|
| [`gosh_edu_docs/`](./gosh_edu_docs/README.md) | `gosh_edu_*.xhtml` 6장 (그림 없음) | 왜·어떻게 만들었는지, gosh 툴·옵션별로 손으로 하는 방법. 권하는 제목은 폴더 README |

## 2027-01-01 gosh 1.32.0 (rgrep 새 문서, fastfind 문서 내림)

| 문서 폴더 | 올릴 페이지 | 내용 |
|---|---|---|
| [`rgrep_docs/`](./rgrep_docs/README.md) | `rgrep.xhtml` (새 문서, PNG 1장) | grep·egrep 대신 쓰는 병렬 검색 |
| 목차 | `99_tools_index.xhtml` | `fastfind` 행을 `rgrep` 으로 |
| [`gosh_edu_docs/`](./gosh_edu_docs/README.md) | `gosh_edu_tools.xhtml` 다시 붙여 넣기 | 3절을 `rgrep` 으로 |

## 2026-12-30 gosh 1.27.0 (kspart, srv_handover 1.5.0)

| 문서 폴더 | 올릴 페이지 | 내용 |
|---|---|---|
| [`kspart_docs/`](./kspart_docs/README.md) | `kspart.xhtml` (새 문서) | PXE 설치 파티션 변경 |
| [`srv_handover_docs/`](./srv_handover_docs/README.md) | `srv_handover.xhtml` (PNG 전부 교체) | 1.5.0 상태·키·주간 메일, gosh 에서 쓰기 |
| [`gosh_docs/`](./gosh_docs/README.md) | 본문 다시 붙여 넣기 (그림 그대로) | vim 마우스 끌기 = 터미널 복사 |
| 목차 | `99_tools_index.xhtml` | `kspart` 행, `srv_handover` 실행 명령 |

## 2026-12-26 새 문서 (서비스 이관 점검 srv_handover)

| 문서 폴더 | 올릴 페이지 | 내용 |
|---|---|---|
| [`srv_handover_docs/`](./srv_handover_docs/README.md) | `srv_handover.xhtml` (PNG 5장) | 서비스 이관 대상 서버의 접속·HT 점검, 이관 기록, 여러 사용자 잠금 |
| 목차 | `99_tools_index.xhtml` | `srv_handover` 행과 FAQ 추가 |

## 2026-12-25 새 문서 (윈도우메모 업무참고)

| 문서 폴더 | 올릴 페이지 | 내용 |
|---|---|---|
| [`postitmemo_docs/`](./postitmemo_docs/README.md) | `workref.xhtml` (PNG 6장) | 윈도우메모의 새 기능 업무참고. 아직 확인하지 않은 동작은 9절에 있음 |
| 목차 | `99_tools_index.xhtml` | 윈도우메모 업무참고 행과 FAQ 추가 |

## 2026-12-25 업데이트 (BIOS 점검과 계정 도구 분리)

| 문서 폴더 | 다시 올릴 페이지 | 바뀐 것 |
|---|---|---|
| [`auth_info_docs/`](./auth_info_docs/README.md) | `auth_info.xhtml` (PNG 7장 교체) | 명령 통일(`auth_info create`·`verify`·`fix`·`passwd`), 화면 한글, 동시 실행 수 바꾸기, 100MB 자동 정리 |
| [`redfish_docs/`](./redfish_docs/README.md) | `redfish.xhtml` (PNG 10장), `redfish_guide.xhtml` (PNG 6장) | `bios.sh` 는 BIOS, `auth_info` 는 계정. Supermicro·조립 서버 수정, 한글 화면과 파일 코드 대조표, 한글이 깨지는 터미널 |
| 목차 | `99_tools_index.xhtml` | 위 두 도구의 명령과 설명 |

## 2026-12-24 Confluence Intelligence 점검 (모든 페이지를 다시 붙여 넣기)

모든 `.xhtml` 34개의 본문이 바뀌었습니다. **그림은 바뀌지 않았으므로 이미 첨부한 PNG 는 그대로 두고 본문만 다시 붙여 넣습니다.**

- **맨 위 경로 칸**: 목차를 뺀 33개 페이지의 첫 줄에 `툴/스크립트 경로 (도구이름)` 표가 있습니다. 오른쪽 빈칸에 경로를 적습니다. 경로가 필요 없으면 표를 누르고 표 삭제를 합니다. 본문은 이 표를 가리키지 않으므로 지워도 됩니다. 목차 페이지는 도구가 여러 개라 넣지 않았습니다.
- **제목에 도구 이름**: `문제가 생기면?`, `FAQ`, `도구 요약` 처럼 여러 페이지에 똑같이 있던 제목 앞에 도구 이름을 붙였습니다.
- **찾는 말**: 도구 요약 표에 `다른 이름·찾는 말` 줄을 넣었습니다 (예: gossh 는 병렬 SSH·pdsh).
- **오래된 설명**: 도구의 지금 코드와 다른 내용을 고쳤습니다 (auto_setup LDAP 복원, gpu_install 설치 순서, V2 의 OS6 지원, ldap_check 의 없어진 스크립트 등).
- **없던 답**: gosh·ldap_setting·gpu_install 에 도구 요약과 FAQ 를 넣고, 목차에 `gpu_install` 을 넣었습니다.

### 올릴 때 지킬 것

1. 페이지 제목에 도구 이름을 넣습니다. Atlassian 설명에 따르면 검색할 때 페이지 제목을 본문 조각마다 함께 씁니다. 아래 제목을 권합니다.
2. 같은 내용의 두 판(`goscp`, 레드햇 log check, `gosh` 의 가이드 첨부 판)은 하나만 올립니다. 둘 다 올리면 답의 출처가 겹칩니다. 예전 판 페이지도 지우거나 보관합니다.
3. Confluence Intelligence 는 질문하는 사람이 볼 수 있는 페이지만 찾습니다. 그림 안의 글자는 읽지 못하는 것으로 알려져 있어, 필요한 내용은 본문에도 적었습니다.

| 문서 | 권하는 페이지 제목 |
|---|---|
| `99_tools_index.xhtml` | 도구 찾기 목차 (HPC·VM 도구 목록) |
| `auth_info_docs/auth_info.xhtml` | auth_info 사용 안내 (BMC 계정 생성·확인) |
| `auto_setup_docs/auto_setup.xhtml` | auto_setup 사용 안내 (OS 설치 자동 감시) |
| `awx_script_docs/awx_script.xhtml` | awx_script 사용 안내 (AWX OS 설치 등록) |
| `config_check_docs/config_check.xhtml` | config_check 사용 안내 (OS 설정 점검·수정) |
| `GPU_체크스크립트_docs/gpu_check.xhtml` | GPU 체크스크립트 사용 안내 (GPU 전력 제한 점검) |
| `gpu_install_docs/gpu_install_confluence.xhtml` | gpu_install 사용 안내 (NVIDIA 드라이버·DCGM 설치) |
| `gpu_install_docs/gpu_install_guide.xhtml` | gpu_install 설치 흐름과 조치 안내 |
| `ip_change_docs/ip_change.xhtml` | ip_change 사용 안내 (서버 IP 변경) |
| `ip_change_docs/ip_change_guide.xhtml` | ip_change 화면 안내 |
| `ldap_check_docs/ldap_check.xhtml` | ldap_check 사용 안내 (LDAP·DNS·NTP·autofs 점검) |
| `ldap_check_docs/ldap_check_guide.xhtml` | ldap_check 변경 안내 |
| `ldap_setting_docs/ldap_setting.xhtml` | ldap_setting 사용 안내 (LDAP·DNS·NTP·autofs 변경) |
| `OS_환경설정_체크_docs/os_config_check.xhtml` | OS 환경설정 체크 사용 안내 |
| `pm_monitor_docs/pm_monitor.xhtml` | pm_monitor 사용 안내 (OS 설치 진행 감시) |
| `redfish_docs/redfish.xhtml` | redfish 사용 안내 (BIOS 점검·수정, bios.sh) |
| `redfish_docs/redfish_guide.xhtml` | 관리망 계정 점검 안내 (auth_info verify·cron·fix) |
| `rhel_log_check_docs/rhel_log_check.xhtml` | 레드햇 log check 사용 안내 (서버 장애 로그 점검) |
| `setup_check_docs/setup_check.xhtml` | setup_check 사용 안내 (new_setup, 신규 설치 점검) |
| `srv_handover_docs/srv_handover.xhtml` | srv_handover 사용 안내 (서비스 이관 점검·기록) |
| `kspart_docs/kspart.xhtml` | kspart 사용 안내 (PXE 설치 파티션 변경) |
| `rgrep_docs/rgrep.xhtml` | rgrep 사용 안내 (grep 대신 쓰는 병렬 검색) |
| `stress-test_docs/stress_test.xhtml` | stress-test 사용 안내 (CPU 부하테스트) |
| `조사_docs/survey.xhtml` | survey 사용 안내 (자산 조사) |
| `V2_docs/vm_v2.xhtml` | V2 사용 안내 (VM 생성·설정·체크) |
| `VM_setup_docs/vm_setup.xhtml` | VM_setup 사용 안내 (V1, 예전 도구) |
| `vCenter_API_IP_자동변경_docs/vm_ip_change.xhtml` | vm-ip-change 사용 안내 (vCenter API 로 VM IP 변경) |
| `gossh_docs/gossh.xhtml` | gossh 사용 안내 (여러 서버 명령 실행) |
| `gossh_docs/gossh_usage_guide.xhtml` | gossh 처음 쓰는 사람 안내 |
| `gossh_docs/gossh_guide.xhtml` | gossh 변경 안내 |
| `goscp_docs/goscp.xhtml` | goscp 사용 안내 (여러 서버 파일 복사) |
| `gosh_docs/gosh-confluence.xhtml` | gosh 사용 안내 (csh 셸 도우미) |
| `gosh_docs/gosh-split.xhtml` | gosh 화면 나누기 사용 안내 (gosh -split) |
| `gsearch_docs/gsearch.xhtml` | GSearch 사용 안내 (구글 AI 검색 확장 프로그램) |
| `postitmemo_docs/workref.xhtml` | 윈도우메모 업무참고 사용 안내 (Word 업무 문서 찾기) |
| `toolhub_docs/toolhub.xhtml` | toolhub 사용 안내 (통합관리툴 mn·mnc) |
| `dirmap_docs/dirmap.xhtml` | dirmap 사용 안내 (폴더 구조 보기) |
| `업무정리툴_docs/worklog.xhtml` | 업무정리툴 사용 안내 (업무량 엑셀 작성) |

---

## 2026-12-24 실제 이미지 문서 18개 (HPC 13개 · 공통 5개)

아래 문서는 위 순서대로 올리면 그림이 본문 제자리에 나옵니다. 괄호는 그 페이지에 첨부할 PNG 수입니다.

| 구분 | 문서 폴더 | 올릴 페이지 |
|---|---|---|
| HPC | [`auth_info_docs/`](./auth_info_docs/README.md) | `auth_info.xhtml` (7장) |
| HPC | [`auto_setup_docs/`](./auto_setup_docs/README.md) | `auto_setup.xhtml` (4장) |
| HPC | [`awx_script_docs/`](./awx_script_docs/README.md) | `awx_script.xhtml` (5장) |
| HPC | [`config_check_docs/`](./config_check_docs/README.md) | `config_check.xhtml` (4장) |
| HPC | [`GPU_체크스크립트_docs/`](./GPU_체크스크립트_docs/README.md) | `gpu_check.xhtml` (2장) |
| HPC | [`gpu_install_docs/`](./gpu_install_docs/README.md) | `gpu_install_confluence.xhtml` (8장) · `gpu_install_guide.xhtml` (2장) |
| HPC | [`ip_change_docs/`](./ip_change_docs/README.md) | `ip_change.xhtml` (10장) · `ip_change_guide.xhtml` (10장) |
| HPC | [`ldap_setting_docs/`](./ldap_setting_docs/README.md) | `ldap_setting.xhtml` (4장) |
| HPC | [`pm_monitor_docs/`](./pm_monitor_docs/README.md) | `pm_monitor.xhtml` (6장) |
| HPC | [`redfish_docs/`](./redfish_docs/README.md) | `redfish.xhtml` (10장) · `redfish_guide.xhtml` (6장) |
| HPC | [`rhel_log_check_docs/`](./rhel_log_check_docs/README.md) | `rhel_log_check.xhtml` (4장) |
| HPC | [`setup_check_docs/`](./setup_check_docs/README.md) | `setup_check.xhtml` (5장) |
| HPC | [`조사_docs/`](./조사_docs/README.md) | `survey.xhtml` (2장) |
| 공통 | [`goscp_docs/`](./goscp_docs/README.md) | `goscp.xhtml` (7장) |
| 공통 | [`gosh_docs/`](./gosh_docs/README.md) | `gosh-confluence.xhtml` (37장) |
| 공통 | [`gossh_docs/`](./gossh_docs/README.md) | `gossh.xhtml` (6장) · `gossh_usage_guide.xhtml` (1장) · `gossh_guide.xhtml` (4장) |
| 공통 | [`gsearch_docs/`](./gsearch_docs/README.md) | `gsearch.xhtml` (4장) |
| 공통 | [`toolhub_docs/`](./toolhub_docs/README.md) | `toolhub.xhtml` (4장) |

- `goscp`, 레드햇 log check, `gosh` 는 그림이 안 나올 때 쓰는 가이드 첨부 판도 있습니다. 각 폴더 README 를 보십시오.
- 새 터미널 화면은 가짜 서버(시험값)로 도구를 실제로 실행해 찍었습니다. 회사 hostname·IP 는 없습니다.

---

## archify 원본을 XHTML 로 바꾸기

[`tools/archify2xhtml/`](./tools/archify2xhtml/README.md) 는 archify 원본(`*.archify.md`)을 `.xhtml` 과 첨부용 PNG 로 바꾸는 공용 스크립트입니다.

```bash
node tools/archify2xhtml/archify2xhtml.mjs <원본.archify.md> <출력폴더> --name <문서이름>
```

2026-12-24 점검에서는 `.xhtml` 만 고치고 `*.archify.md` 와 가이드 HTML 은 고치지 않았습니다. 원본에서 다시 만들면 맨 위 경로 칸, 제목의 도구 이름, 더한 FAQ 가 없어지므로 다시 넣어야 합니다.

---

## 2026-12-23 업데이트 (Confluence 에 올릴 페이지)

`goscp` 와 레드햇 log check 는 두 판이 있습니다. 그림이 본문에 나오는 이미지 판을 먼저 쓰고, 그림이 안 나오면 가이드 첨부 판을 씁니다. 첨부할 파일과 순서는 각 폴더 README 에 있습니다. 아래 2026-12-19 표의 두 도구 행은 이 표로 바뀌었습니다.

| 문서 폴더 | 이미지 판 (PNG 첨부) | 가이드 첨부 판 (HTML 1개 첨부) | 바뀐 것 |
|---|---|---|---|
| [`goscp_docs/`](./goscp_docs/README.md) | `goscp.xhtml` (PNG 7장) | `goscp_guide_attach.xhtml` + `goscp_guide.html` | 12-23 판: 디렉토리 링크, `..` 거부, 쉼표 호스트 표기 |
| [`rhel_log_check_docs/`](./rhel_log_check_docs/README.md) | `rhel_log_check.xhtml` (PNG 4장) | `rhel_log_check_guide_attach.xhtml` + `rhel_log_check_guide.html` | 12-24: 도구 새 판(226254a5)에 맞춤. 경고 단계, 로그 못 읽은 서버 `NO_LOG`, 새 탐지 항목, 커널 덤프·비정상 종료, 그림 3장 교체 |

## 2026-12-19 업데이트 (Confluence 에 올릴 페이지)

| 구분 | 문서 폴더 | 올릴 페이지 | 바뀐 것 |
|---|---|---|---|
| 업데이트 | [`gossh_docs/`](./gossh_docs/README.md) | `gossh.xhtml`, `gossh_usage_guide.xhtml` (수정), `gossh_guide.xhtml` (새 페이지, PNG 4장) | `-p` keyboard-interactive, `gossh_os6`, `-sv`·`-lu` Ctrl+C, 위험 명령 재입력 |
| 업데이트 | [`redfish_docs/`](./redfish_docs/README.md) | `redfish.xhtml` (수정, 5-1절 관리망 계정 점검), `redfish_guide.xhtml` (새 페이지, PNG 4장) | 관리망 계정 점검 `access`·`access -cron`·`fix`, TUI 안 계정 추가, TUI 버그 수정 |
| 최신화 | [`ip_change_docs/`](./ip_change_docs/README.md) | `ip_change.xhtml` (수정), `ip_change_guide.xhtml` (교체, PNG 10장) | 12-07 판 화면 8장, gzip·명령 길이 상한 |
| 최신화 | [`ldap_check_docs/`](./ldap_check_docs/README.md) | `ldap_check.xhtml` (수정), `ldap_check_guide.xhtml` (새 페이지, PNG 1장) | VIP·CCC·storage 판별, /appl 마운트 확인과 오판정 수정 |
| 최신화 | [`ldap_setting_docs/`](./ldap_setting_docs/README.md) | `ldap_setting.xhtml` (교체, PNG 4장) | `ldap_change.sh` 기준으로 다시 씀, 12-08~12-14 변경 |
| 신규 | [`goscp_docs/`](./goscp_docs/README.md) | `goscp.xhtml` (PNG 5장) | 병렬 SCP 배포 도구 |
| 신규 | [`rhel_log_check_docs/`](./rhel_log_check_docs/README.md) | `rhel_log_check.xhtml` (PNG 3장) | 레드햇 log check |
| 신규 | [`toolhub_docs/`](./toolhub_docs/README.md) | `toolhub.xhtml` (PNG 4장) | 통합관리툴 (mn·mnc) |
| 목차 | - | `99_tools_index.xhtml` (수정) | 새 도구 4가지 행과 FAQ 추가 |

- 페이지마다 **PNG 를 먼저 첨부**하고, 소스 편집기(`<>`)에 `.xhtml` 을 붙여 넣습니다. 첨부할 파일 이름은 각 폴더 README 에 있습니다.
- 각 폴더의 `*.archify.md` 는 archify 원본이고, `*_archify.html` 은 같은 내용을 archify 로 만든 단독 페이지입니다(브라우저로 열어 봄).
- PNG 흐름도는 archify 원본의 그림을 그린 것이고, 터미널 화면은 가짜 서버(시험값)로 실제 실행하거나 도구의 내장 예시(`-h <옵션>`)를 그린 것입니다. 회사 hostname·IP 는 들어 있지 않습니다.

## 프로젝트별 문서 목차 (총 27개)

### HPC (17개)

| ID | 양식 | 문서 폴더 | `.xhtml` 문서 | 한 줄 요약 |
|---|---|---|---|---|
| `H1` | `T4` | [`auto_setup_docs/`](./auto_setup_docs/README.md) | [`auto_setup.xhtml`](./auto_setup_docs/auto_setup.xhtml) | AWX OS 설치 완료 후 ping·준비확인을 감시해 `config_check.sh` 자동 실행, LDAP 은 비교 후 `l` 키로 복원, TUI 상태판/변경 메뉴 제공. 늦게 READY 된 서버(`stuck_hold_hours`, 기본 24h)는 `보류` 후 `h`→`u` 로 해제 |
| `H2` | `T5` | [`awx_script_docs/`](./awx_script_docs/README.md) | [`awx_script.xhtml`](./awx_script_docs/awx_script.xhtml) | HPC 노드정보 수집·가공 → AWX 인벤토리/DHCP/PXE 일괄 등록 Bash Suite |
| `H4` | `T3` | [`config_check_docs/`](./config_check_docs/README.md) | [`config_check.xhtml`](./config_check_docs/config_check.xhtml) | OS 체크 → `y`/`n`/`set` 환경설정 적용 → 재체크 → 벤더 코멘트 생성 Bash 도구 |
| `H7` | `T3` | [`ip_change_docs/`](./ip_change_docs/README.md) | [`ip_change.xhtml`](./ip_change_docs/ip_change.xhtml) | RHEL 6~10 노드의 IP·게이트웨이를 설정 파일에서만 일괄 변경(DHCP 전환·새 프로필·백업·롤백)하는 엔진 + 대화형 `ip_change.sh` (흐름도·실제 화면 안내 `ip_change_guide.xhtml` 과 PNG 10장 포함, 12-07 판) |
| `H8` | `T1` | [`ldap_check_docs/`](./ldap_check_docs/README.md) | [`ldap_check.xhtml`](./ldap_check_docs/ldap_check.xhtml), [`ldap_check_guide.xhtml`](./ldap_check_docs/ldap_check_guide.xhtml) | LDAP·DNS·NTP·autofs 7종 설정 정합성을 읽기 전용으로 검증하는 단독 Bash(RHEL 6~10). VIP·CCC·/appl 마운트 확인 |
| `H9` | `T3` | [`ldap_setting_docs/`](./ldap_setting_docs/README.md) | [`ldap_setting.xhtml`](./ldap_setting_docs/ldap_setting.xhtml) | `./ldap_change.sh` 로 사이트별 LDAP·DNS·NTP·autofs 설정 키 갱신, 수동 입력·미리보기·체크·롤백 (흐름도 PNG 4장) |
| `H10` | `T3` | [`OS_환경설정_체크_docs/`](./OS_환경설정_체크_docs/README.md) | [`os_config_check.xhtml`](./OS_환경설정_체크_docs/os_config_check.xhtml) | OS 배포 후 상태 점검·환경설정 적용·재점검 일괄 Bash |
| `H11` | `T4` | [`pm_monitor_docs/`](./pm_monitor_docs/README.md) | [`pm_monitor.xhtml`](./pm_monitor_docs/pm_monitor.xhtml) | (v0.5.0) 1분 주기 ping·22포트·`gossh -pm` 기반 OS 설치 상태 판정 TUI. yum 모드(`yum update` 후 커널 변경 감시), 설정 조사(`oklist.txt` 기준 비교, `.res` 저장), 12시간 백그라운드 수집 |
| `H12` | `T3` | [`redfish_docs/`](./redfish_docs/README.md) | [`redfish.xhtml`](./redfish_docs/redfish.xhtml) | BMC Redfish API 기반 BIOS 표준값 점검·전체비교·수정을 `bash bios.sh` 로 실행하는 바이너리+래퍼. 계정 기능은 `auth_info` 가 하며, 관리망 계정 점검 안내 `redfish_guide.xhtml`(PNG 6장) 포함 |
| `H13` | `T2` | [`setup_check_docs/`](./setup_check_docs/README.md) | [`setup_check.xhtml`](./setup_check_docs/setup_check.xhtml) | 신규 OS 설치 5상태 일괄 판정 및 `config_check`·`stress-test`(`-run`) 자동 연계 도구 |
| `H14` | `T2` | [`stress-test_docs/`](./stress-test_docs/README.md) | [`stress_test.xhtml`](./stress-test_docs/stress_test.xhtml) | AWX `cpu`/`stress-ng` 부하 실행 및 `gossh` `/proc/loadavg` 1분 로드 감시·실행 판정 바이너리 |
| `H15` | `T2` | [`조사_docs/`](./조사_docs/README.md) | [`survey.xhtml`](./조사_docs/survey.xhtml) | 표1 자산 목록을 `gossh`로 병렬 수집해 엑셀 붙여넣기용 TSV로 생성하는 자산 조사 도구 |
| `H17` | `T2` | [`rhel_log_check_docs/`](./rhel_log_check_docs/README.md) | [`rhel_log_check.xhtml`](./rhel_log_check_docs/rhel_log_check.xhtml) | 레드햇 log check: RHEL·Rocky 서버의 치명 장애 로그·경고 로그·재부팅 전후 로그·OS 설치일·CPU/메모리 90% 이상 시점을 gossh 로 읽기 전용 점검 (PNG 4장) |
| `H19` | `T3` | [`auth_info_docs/`](./auth_info_docs/README.md) | [`auth_info.xhtml`](./auth_info_docs/auth_info.xhtml) | 여러 서버의 BMC(iLO·iDRAC·XCC 등)에 공용 계정 user1·user2 를 만들고 확인하는 배포판(`auth_info-dist` 브랜치, `install.sh`). `bios.sh` 없이 혼자 작동. 결과 화면 `auth_info` 에서 안 된 서버만 다시 실행하고 관리자 계정을 고침 (PNG 7장) |
| `H20` | `T4` | [`srv_handover_docs/`](./srv_handover_docs/README.md) | [`srv_handover.xhtml`](./srv_handover_docs/srv_handover.xhtml) | 서비스일자가 정해진 서버의 접속·HT 를 점검하고 이관 기록·메모·요청 문구를 관리하는 TUI. 여러 사용자 동시 사용, 수정 중 잠금 (1.5.0) |
| `H21` | `T4` | [`kspart_docs/`](./kspart_docs/README.md) | [`kspart.xhtml`](./kspart_docs/kspart.xhtml) | PXE 설치 대상의 kickstart 파티션 변경 TUI |
| `H22` | `T1` | [`rgrep_docs/`](./rgrep_docs/README.md) | [`rgrep.xhtml`](./rgrep_docs/rgrep.xhtml) | 색인 없이 여러 파일을 동시에 읽는 grep·egrep 대체 도구 (PNG 1장) |
| `H16` | `T1` | [`gpu_install_docs/`](./gpu_install_docs/README.md) | [`gpu_install_confluence.xhtml`](./gpu_install_docs/gpu_install_confluence.xhtml) | 폐쇄망 GPU 서버 NVIDIA 드라이버(`.run`) + CUDA 12/13 맞춤 DCGM 4 일괄 설치 바이너리+래퍼 (번호 표시 PNG 8장 포함) |
| `H18` | `T2` | [`GPU_체크스크립트_docs/`](./GPU_체크스크립트_docs/README.md) | [`gpu_check.xhtml`](./GPU_체크스크립트_docs/gpu_check.xhtml) | GPU 전력 제한(최대 전력의 75%)과 systemd 서비스 상태를 읽기 전용으로 점검하는 Bash 스크립트. gossh 로 일괄 실행 후 `grep FAIL` (PNG 2장) |

### VM (3개)

| ID | 양식 | 문서 폴더 | `.xhtml` 문서 | 한 줄 요약 |
|---|---|---|---|---|
| `V1` | `T5` | [`V2_docs/`](./V2_docs/README.md) | [`vm_v2.xhtml`](./V2_docs/vm_v2.xhtml) | BM당 `ev01~ev99` VM 생성·설정(`VMsetup`)과 체크/자동교정(`vm-param-check`) 통합 Suite |
| `V7` | `T3` | [`vCenter_API_IP_자동변경_docs/`](./vCenter_API_IP_자동변경_docs/README.md) | [`vm_ip_change.xhtml`](./vCenter_API_IP_자동변경_docs/vm_ip_change.xhtml) | 네트워크 불통 RHEL 8.10 VM IP를 vCenter Guest Operations API(`nmcli`)로 재설정하는 바이너리 TUI |
| `V11` | `T5` | [`VM_setup_docs/`](./VM_setup_docs/README.md) | [`vm_setup.xhtml`](./VM_setup_docs/vm_setup.xhtml) | V1 기준 ESXi/VM 개별 설정 9종 + `vm-param-fix`/`power_setting` 레거시 통합 가이드 |

### 공통 (8개)

| ID | 양식 | 문서 폴더 | `.xhtml` 문서 | 한 줄 요약 |
|---|---|---|---|---|
| `C1` | `T1` | [`gossh_docs/`](./gossh_docs/README.md) | [`gossh.xhtml`](./gossh_docs/gossh.xhtml), [`gossh_usage_guide.xhtml`](./gossh_docs/gossh_usage_guide.xhtml), [`gossh_guide.xhtml`](./gossh_docs/gossh_guide.xhtml) | `pdsh` 스타일 고속 병렬 SSH 실행 바이너리(다수 HPC·VM 도구의 공통 실행 기반) |
| `C3` | `T1` | [`goscp_docs/`](./goscp_docs/README.md) | [`goscp.xhtml`](./goscp_docs/goscp.xhtml) | gossh 인증·결과 파일 규칙을 따르는 병렬 SCP 배포 바이너리. 도착 경로·크기·SHA-256 확인, .bak 백업, 진행률 막대, 서버마다 다른 파일 보내기 (PNG 7장) |
| `C4` | `T4` | [`toolhub_docs/`](./toolhub_docs/README.md) | [`toolhub.xhtml`](./toolhub_docs/toolhub.xhtml) | 통합관리툴(mn·mnc, v0.4.0): 도구 목록 TUI·폴더 이동·추천 작업·질문 검색, 예전 mn 대체 (PNG 4장) |
| `C5` | `T4` | [`gosh_docs/`](./gosh_docs/README.md) | [`gosh-confluence.xhtml`](./gosh_docs/gosh-confluence.xhtml) | csh 위에서 도는 셸 도우미 gosh(v1.18.0): 회색 제안, 기록 검색, Tab 완성, 붙여넣기 안전장치, 경유 서버, 멈춘 서버에 최소 셸로 접속 (PNG 37장) |
| `C6` | `T1` | [`gsearch_docs/`](./gsearch_docs/README.md) | [`gsearch.xhtml`](./gsearch_docs/gsearch.xhtml) | 구글 검색 AI 개요를 채팅 창처럼 쓰는 Chrome 확장 프로그램. 보내기 전에 민감정보를 `***` 로 가림 (PNG 4장) |
| `C7` | `T1` | [`postitmemo_docs/`](./postitmemo_docs/README.md) | [`workref.xhtml`](./postitmemo_docs/workref.xhtml) | 윈도우메모(PostitMemo)의 업무참고 기능: 등록한 Word 문서에서 고른 글과 관련 있는 곳을 5곳까지 찾아 그 쪽을 보여 줌, `Alt+2` (PNG 6장) |
| `C8` | `T4` | [`업무정리툴_docs/`](./업무정리툴_docs/README.md) | [`worklog.xhtml`](./업무정리툴_docs/worklog.xhtml) | 업무정리툴(v0.27.0): 인시던트 목록·기준표로 업무량 엑셀의 새 행을 만드는 윈도우 프로그램 (PNG 10장) |
| `C2` | `T1` | [`dirmap_docs/`](./dirmap_docs/README.md) | [`dirmap.xhtml`](./dirmap_docs/dirmap.xhtml) | 자주 쓰는 디렉터리 트리 및 `FOLDER_DESC` 한글 주석을 함께 출력하는 Bash 스크립트 |
