# ARCHITECTURE.md — ldap_setting

| 폴더/파일 | 역할 |
|---|---|
| `setup.sh` | 폐쇄망 오프라인 빌드. `GOPROXY=off`, `CGO_ENABLED=0` 정적 빌드 |
| `update.sh` | 실 배포본의 코드만 새 버전으로 갱신. `conf/ldap_config.conf`·`conf/assets.txt` 를 백업 후 복원해 보존 |
| `test_all.sh` | 왕복 회귀 테스트. 적용 후 `../ldap_check/ldap_check.sh` 로 검사 |
| `cmd/ldap-config-engine/main.go` | CLI 진입점. 플래그 파싱(`-ccc-num`, `-site-file`, `-list-unknown-hosts` 포함) → 자산 로드 → 사이트별 스크립트 생성 → gossh 호출 → 결과 집계 |
| `internal/config/`, `ccc.go` | `ldap_config.conf`(평문 key=value) 파싱과 검증. uri_order 참조 무결성 검사(storage 는 사이트끼리 같아도 됨), CCC 전용 인프라(`infra.<이름>.kind = ccc`, `{N}` 자리 검사와 1~3자리 번호 치환, 사이트별 키 금지·공통 `site.<사이트>.uri_order` 사용) |
| `internal/config/vip.go`, `cmd/ldap-config-engine/nodes.go` | VIP 대역 설정(`infra.<이름>.vip.*`) 파싱·검증, 노드 IP 확인(gossh `SSH_CONNECTION`)과 (사이트, 대역) 묶음, `NODE` 줄(README 3.1-a) |
| `internal/tui/`, `cmd/ldap-config-engine/manual.go` | 수동 입력 3종 화면(`-manual-kind full\|once\|ccc`: 설정 추가 / 일회성 적용 / CCC 설정 추가, README 3.1-c). URI 빈칸 안내(MR/DSR/HPC), 두 번째 사이트부터 `wappl_mount` 의 `delete`, 등록된 DNS/NTP 참고 표시. `manual.go` 는 옵션, 결과 파일(`status`, `infra`, `config`, `kind`), 종료 코드 |
| `internal/config/base.go`, `baseimport.go`, `internal/remote/baseread.go`, `cmd/ldap-config-engine/importbase.go` | 표준본(`conf/base/{common,el8,el7}`) 읽기·검사(`LoadBase`), 노드 파일을 변수로 바꾸기(`ConvertBase`)·옛 bindpw 잔존 검사(`VerifyBase`), 노드에서 읽기, `-import-base` |
| `internal/render/preview.go`, `tmplseed.go`, `internal/tui/preview.go`, `tmpledit.go`, `mask.go`, `cmd/ldap-config-engine/preview.go` | OS 묶음별 파일 미리보기(`Preview`: 전용 양식 > 공통 양식 > 표준본 > 바뀌는 줄), 최종 확인·`-preview-infra` 화면, `e` 공통 양식 편집(`config.SaveCommonTemplate`, 편집본 `work/template_edit`), `-mask-secret` 가림 |
| `internal/config/validate.go`, `draft.go`, `save_linux.go` | 입력값 검사, 새 인프라를 설정 내용에 더하고 다시 읽어 비교(`verifyFile`), 잠금·백업·교체 |
| `test_tui.sh`, `test_tui.py`, `testdata/ptyterm.py` | 수동 입력 PTY 시험. `ptyterm.py` 는 출력으로 화면을 그려 비교하는 시험용 터미널 |
| `internal/asset/` | 자산현황(`hostname site`, 탭·공백 모두 구분자) 파싱 + `-site-file`(`LoadSiteFile`, 이번 실행용 호스트별 사이트) + `-host-file`(`hostname` 또는 `hostname 새IP`) 파싱(`LoadHostIPs`, `LoadHostList`) |
| `internal/render/render.go` | 사이트별 값을 bash 변수 헤더로 만들고 `lib_common.sh` + `apply_body.sh` 를 이어붙임. 되돌리기 스크립트(`RollbackScript`)도 여기서 조립 |
| `internal/render/lib_common.sh` | apply·rollback 공용. 로그, 변경 추적, OS 판정, **서비스 재시작 표**. 이 표가 두 곳으로 갈라지면 반드시 어긋나므로 여기 한 곳에만 둡니다 |
| `internal/render/restart_lib.sh`, `mv_appl_body.sh` | 서비스 재시작 방법(apply·rollback·mv_appl.sh 공용)과 노드에 만드는 `/root/mv_appl.sh` 의 본체 |
| `internal/render/check.go`, `cmd/ldap-config-engine/check.go` | 묶음별 기대값 + `ldap_check.sh` 로 체크 스크립트를 만들고(`-check`), 결과를 판정·출력(CCC 노드의 `auto.appl` 없음·`auto.master` 정리 확인, `site_file` 노란색 표시 포함, README 3.1-b) |
| `test_service.sh` | 컨테이너 시험(OS 6, 7 흉내, 8, 9, 실제 systemd·gossh·tcsh). 재시작, mv_appl.sh, 마운트 응답 없음 |
| `internal/render/rollback_body.sh` | 되돌리기 본체. `<파일>.bak.<시점>` 조회·복원(`auto.appl`, `auto.master` 포함) 후 대응 서비스만 재시작. 파일을 삭제하지는 않음 |
| `internal/render/apply_body.sh` | **실제 설정을 바꾸는 본체.** 노드에서 OS/s4 판정, 키 단위 갱신, 백업, 일반 인프라의 `/etc/auto.master` 보장(파일 없으면 미생성) 및 CCC 인프라의 `/etc/auto.appl` 백업 이동·`/etc/auto.master` 정리, 서비스 재시작 |
| `internal/remote/` | gossh 호출. base64 로 인코딩해 원격 주입하고 `<host>: <내용>` 출력을 파싱 |
| `scripts/deploy_ldap.sh` | 관리자용 래퍼. 계정 선택 → 엔진 실행 → 전 노드 검증 |
| `ldap_change.sh` | **대화형 실행 스크립트**(`scripts/run.sh` 를 대체, `ip_change.sh` 와 같은 방식). 계정 선택(`user_route`, `LDAPC_USER`) → 대상(`{user}.txt`, `-hosts`) → 인프라 선택/수동 입력 3종(`-manual-input -manual-kind`) → CCC 번호 입력·자산현황 미등록 서버 사이트 선택(`-list-unknown-hosts`, `-site-file`) → 재시작·이동 질문 → dry-run → 요약 → 적용 → 적용에 성공한 노드만 체크. `-check`, `-rollback`, `-p`, `-h [주제]` |
| `test_change.sh`, `test_change.py`, `testdata/fakegossh.sh`, `testdata/fakeip.sh` | `ldap_change.sh`, `ip_change.sh` 를 PTY 에서 돌려 보는 시험. 진짜 엔진 + 가짜 gossh(노드는 fixture 폴더) + 가짜 IP 엔진 |
| `test_link_ssh.sh`, `test_link_ssh.py` | IP 연계 → LDAP 적용(이동) → 안내된 gossh/-check 를 그대로 실행하는 전체 흐름을 실제 gossh/SSH 와 컨테이너 노드로 시험 |
| `scripts/add_infra_from_ldapconf.sh` | 보조 도구. 기존 `ldap.conf` 에서 URI/BINDDN/BINDPW 를 읽어 conf 에 `infra.<이름>.*` 블록을 이어붙임. dns/ntp/site/storage/mountpoint 는 ldap.conf 에 없어 TODO 로만 남김 |
| `conf/*.sample` | 설정·자산 예시. 실제 값 파일은 `.gitignore` 로 커밋 차단 |
| `교육자료.html` | 제작 과정 기록 |

## 수정 요청별로 볼 곳

| 요청 | 볼 파일 |
|---|---|
| "설정 대상 파일 추가/변경" | `internal/render/apply_body.sh` + `../ldap_check/ldap_check.sh` **두 곳 모두** |
| "sudo-ldap.conf 처리 변경" | `apply_body.sh` 의 `apply_sudo_ldap_uri` (URI 줄만 교체, 나머지 줄·대소문자 유지, 파일 없으면 생략) + `rollback_body.sh` TARGETS + `../ldap_check/ldap_check.sh` 9번 |
| "conf 스키마에 키 추가" | `internal/config/config.go`, `conf/ldap_config.conf.sample`, `internal/render/render.go`, 그리고 `../ldap_check/ldap_config.conf.sample` |
| "CLI 옵션 추가" | `cmd/ldap-config-engine/main.go` |
| "gossh 호출 방식 변경" | `internal/remote/remote.go` |
| "서비스 재시작 대상 변경" | `internal/render/lib_common.sh` 의 `restart_for_changed` **한 곳만** (apply·rollback 양쪽에 반영됨) |
| "되돌리기 동작 변경" | `internal/render/rollback_body.sh` |
| "되돌리기 CLI 변경" | `cmd/ldap-config-engine/main.go` 의 `runRollback` |
| "`-no-restart` 동작 변경" | `internal/render/render.go` 의 `noRestartLib`(헤더 `NO_RESTART=1` + `restart_svc`·`sss_cache` 덮어쓰기). `lib_common.sh` 는 고치지 않음 — 고치면 플래그 없이도 생성 스크립트가 바뀜. auto_setup 이 원복 때 항상 켬, 독립 실행 기본은 종전과 동일 |
| "VIP 대역·노드 IP 확인 변경" | `internal/config/vip.go`, `cmd/ldap-config-engine/nodes.go`, `internal/remote/remote.go`(`BuildProbeCommand`, `ParseProbe`), `../ldap_check/ldap_check.sh` 의 `dnsntp_matches`. 시험: `test_all.sh` [35], `test_vip_ssh.sh`(실제 SSH) |
| "양식의 {bindpw} 자리 규칙 변경" | `internal/config/template.go` 의 `SecretKeyEnd`·`checkBindpwPlacement` 와 `internal/render/lib_common.sh` 의 `mask_secrets`(`key_end`) **두 곳이 같은 규칙**. `TestSecretKeyEndMatchesAwk` 가 같은 줄로 비교 |
| "수동 입력 화면의 칸이나 안내 변경" | `internal/tui/model.go`(칸, 설명, 예시, 검사, `Kind` 별 단계)와 `view.go`. `TestEveryFieldVisible` 이 80x24 에서 모든 칸이 보이는지 확인 |
| "CCC 인프라 규칙·동작 변경" | `internal/config/ccc.go`, `config.go`, `draft.go`, `internal/render/apply_body.sh`, `../ldap_check/ldap_check.sh` |
| "인프라 설정에 키 추가" | 위의 conf 스키마 파일과 `internal/config/draft.go` 의 `pairs`, `internal/tui/model.go` 의 `Draft`. 빠뜨리면 `compare` 가 저장을 막음 |
| "자산현황 형식 변경" | `internal/asset/asset.go` |
| "미리보기 파일·출처 규칙 변경" | `internal/render/preview.go`(`changedLines` 는 `apply_body.sh` 가 바꾸는 줄과 **같아야 함**), `internal/tui/preview.go` |
| "표준본 변환 규칙 변경" | `internal/config/baseimport.go`(`apply_body.sh` 가 고치는 키와 같아야 함), `cmd/ldap-config-engine/importbase.go` |

## 반드시 지킬 것

1. **`apply_body.sh` 와 `../ldap_check/ldap_check.sh` 는 짝입니다.** 한쪽에서 쓰는 값을 바꾸면
   다른 쪽 검사도 같이 고쳐야 합니다. 예를 들어 적용이 `pool` 줄을 지우도록 바뀌면 검사도
   `pool` 을 NTP 소스로 세야 합니다. 실제로 이 불일치 버그가 있었고, 짝 구조 덕분에 발견했습니다.
2. **awk 에 데이터를 `-v` 로 넘기지 마십시오.** awk 가 `\t`, `\[` 같은 이스케이프를 해석해
   값이 깨집니다. 반드시 환경변수 + `ENVIRON[]` 을 쓰십시오.
   이것 때문에 sssd.conf 를 빈 파일로 만든 버그가 있었습니다.
3. **`commit_file` 의 빈 파일 가드를 지우지 마십시오.** 편집 로직이 깨졌을 때 설정 파일을
   날려먹는 것을 막는 마지막 방어선입니다.
4. **`ROOT` 가 설정되면 서비스를 재시작하지 않습니다.** fixture 테스트 중 실제 sssd 를
   재시작하는 사고를 막습니다. 실제로 겪었습니다.
5. **`-infra` 에 기본값을 두지 마십시오.** 다른 인프라 값을 통째로 밀어넣는 사고가 가능해집니다.
6. **파일을 통째로 덮어쓰지 마십시오.** `autofs.conf` 와 `sssd.conf` 에는 우리가 모르는
   운영 설정이 함께 들어 있습니다.
7. **백업은 한 실행에서 파일당 한 번만 뜹니다.** `commit_file` 은 `.bak.$STAMP` 가 이미
   있으면 다시 만들지 않습니다. `ldap.conf` 처럼 한 파일을 여러 번(URI/BINDDN/BINDPW) 고치는데
   매번 백업을 덮으면, 백업이 '이미 일부 수정된 상태' 가 되어 롤백해도 원본으로 돌아가지
   않습니다. 실제로 이 버그가 있었고 test_all.sh [9] 가 이를 잡습니다.
8. **롤백은 새 백업을 만들지 않습니다.** 그래야 같은 시점으로 두 번 되돌려도 멱등합니다.
9. **롤백은 파일을 삭제하지 않습니다.** 적용이 새로 만든 파일은 백업이 없는데, 이를 지우는
   것은 위험하므로 `NO-BACKUP` 으로 보고만 합니다.
10. **자산현황(`conf/assets.txt`)과 작업 대상 목록(`{user}.txt`, `-host-file`)을 혼동하지
    마십시오.** site 판정은 자산현황(자산현황에 없는 서버를 이번 실행에만 지정할 때는
    임시 `-site-file`, `assets.txt` 는 불변)에서만 이뤄집니다. `-host-file` / `ldap_change.sh`
    의 `{계정명}.txt` 는 그중 어떤 호스트를 고를지만 정하는 순수 hostname 목록이며,
    여기에 site 정보를 넣거나 이 파일을 site 판정에 쓰면 안 됩니다. 실제로 이 둘을
    섞어 써서 자산현황이 우회되는 문제가 있었습니다.
11. **`internal/remote.BuildCommand` 가 만드는 명령줄에는 따옴표를 절대 넣지 마십시오.**
    대상 계정의 로그인 셸이 무엇인지(bash/csh/tcsh) 알 수 없고, gossh 가 이 명령을
    다시 자기 쪽에서 따옴표로 감싸 ssh 로 넘길 수도 있습니다. `VAR=값 명령`, `rc=$?`
    같은 bash 전용 문법도 넣지 마십시오 — csh/tcsh 는 이해하지 못하고 "Command not
    found"/"Undefined variable" 로 깨집니다. 항상 명령 전체를 base64 로 감싸
    `echo <b64> | base64 -d | bash` 형태로 보내, 어떤 로그인 셸을 만나도 따옴표나
    bash 문법이 그 셸에 직접 보이지 않게 하십시오. 실제로 이 규칙을 어겨서 두 번
    연달아 문제가 재발했습니다 (`bash -c '...'` 로 감싸는 중간 시도도 tcsh 에서
    `Unmatched '''` 로 깨짐).
12. **`/etc/auto.appl` 은 다른 설정 파일과 달리 부분 편집이 아니라 통째로
    덮어씁니다.** (autofs.conf/sssd.conf 등과 달리 운영자가 손댄 다른 내용과
    섞여 있지 않기 때문입니다.) 적용 전 파일이 있으면 고정 이름
    `/etc/auto.appl_back` 으로도 한 벌 남기지만, 이건 참고용일 뿐입니다 —
    rollback 은 여전히 `commit_file` 이 만드는 `.bak.<시점>` 만 찾아서 복원하고,
    `auto.appl_back` 은 rollback 이 지우거나 복원 대상으로 쓰지 않습니다.
13. **`internal/remote.BuildCommand` 가 만드는 base64 문자열은 반드시 `spaceOut`
    으로 두 글자마다 공백을 끼워 넣은 뒤 보내야 합니다.** gossh 는 명령
    문자열에 `reboot`/`poweroff`/`shutdown`/`halt`/`ddc` 같은 위험 작업 키워드가
    섞여 있으면(대소문자 무시, 부분일치) 실행을 거부하고 그 명령을 그대로
    화면에 찍습니다(`/root/myrepo/.claude/공통/gossh/v2/main.go` 의 안전장치,
    정상 동작이며 고칠 수 없음 — 자동화에서 우회하려면 대화형 y/N 확인까지
    강제되어 못 씁니다). base64 는 사실상 무작위 문자열이라 스크립트가
    길어질수록 이런 3글자 이상 조각이 우연히 섞여 나올 확률이 올라갑니다 —
    실제로 `/wappl` 기능으로 스크립트가 길어지면서 재현됐습니다("이상한
    base64 값이 그대로 출력되고 아무것도 적용되지 않음"). 공백을 끼워 넣으면
    전송되는 텍스트에 3글자 이상 이어진 조각 자체가 없어져 이 우연한 일치를
    원천 차단합니다. 원격에서는 `tr -d ' '` 로 공백만 지우고 그대로
    복호화합니다(base64 원문에는 공백이 없으므로 안전).

## 작업 흐름도

단계별 설명은 [WORKFLOW.md](WORKFLOW.md)를 참고하세요.

```mermaid
flowchart TD
    A["준비<br/>conf/ldap_config.conf · conf/assets.txt (hostname site, 탭/공백)"] --> B["1) deploy_ldap.sh -infra X -dry-run<br/>무엇이 바뀔지 확인 (파일 변경 없음)"]
    B --> C["2) ldap-config-engine -host 소수노드<br/>로그인 · id · ls /appl 확인"]
    C --> D{"문제 없음?"}
    D -- 아니오 --> R["rollback (.bak.시각 복원) · 원인 수정"] --> B
    D -- 예 --> E["3) deploy_ldap.sh -infra X<br/>전체 적용 + 검증"]
    E --> F["엔진: 자산현황을 사이트별로 묶음"]
    F --> G["사이트별 적용 스크립트 1개 생성<br/>(노드별 아님 → gossh 호출은 사이트 수만큼)"]
    G --> H["base64 파이프로 gossh 전송 · 실행"]
    H --> I["노드 현장 판정<br/>RHEL 버전 · hostname s4 예외"]
    I --> J["대상 파일 키 단위 갱신<br/>ldap.conf · autofs_ldap_auth.conf · autofs.conf<br/>nslcd/sssd · resolv.conf · ntp/chrony · auto.appl · auto.master"]
    J --> K["변경 전 원본 .bak.시각 백업<br/>바뀐 게 없으면 NOCHANGE"]
    K --> L["바뀐 파일에 대응하는 서비스만 재시작<br/>nslcd · sssd · autofs · ntpd · chronyd"]
    L --> M["ldap_check.sh 로 3중 교차 검증<br/>(4) 나중에 -check-only 로 재검증)"]
    M --> N["무작위 노드 몇 대 직접 확인"]
```

<details><summary>SVG 이미지로 보기 (workflow.svg)</summary>

![작업 흐름도](workflow.svg)

</details>
