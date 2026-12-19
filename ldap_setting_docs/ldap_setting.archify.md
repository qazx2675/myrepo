# ldap_setting 으로 서버의 LDAP, DNS, NTP, autofs 설정을 어떻게 바꾸나요? {#ldap-setting-guide}

`./ldap_change.sh` 하나로 여러 서버의 LDAP, DNS, NTP, autofs 설정을 바꿉니다. 인프라를 고르고 확인 질문에 답하면 되고, **서버는 마지막 `y` 를 누르기 전까지 바뀌지 않습니다.**

- 적용은 설정 파일 전체를 덮어쓰지 않고 해당 키만 바꿉니다. 바꾸기 전 원본은 서버에 `<파일명>.bak.<시각>` 으로 남습니다.[](source:guide)
- 적용 전에 dry-run 과 요약을 보여 주고, 끝나면 설정 파일과 /appl 마운트까지 체크합니다.
- 문제가 생기면 `./ldap_change.sh -rollback` 으로 가장 최근 백업으로 되돌립니다.
- 설정 파일 미리보기와 공통 양식 편집은 서버에 접속하지 않고 합니다.

@answer scope="ip-ldap-change-standalone 브랜치 ldap_setting 2a82a92a(2026-12-14) 기준 · 운영 서버는 RHEL 8 · 화면의 IP, 호스트, 비밀번호는 모두 예시 값"
@meta locale=ko
@source guide title="ldap_setting/사용법.md: 운영자용 사용법" path=사용법.md
@source script title="ldap_change.sh: 메뉴와 질문 문구" path=ldap_change.sh
@source tui title="internal/tui: 수동 입력과 미리보기 화면" path=internal/tui

## 2026-12-07 이후 무엇이 바뀌었나요? {#changes}

@callout level=warning title="표준 프로세스(AWX)를 먼저 쓰십시오"
| LDAP 설정 변경은 표준 프로세스(AWX)로 하는 것이 원칙입니다. `ldap_setting` 은 너무 바쁘거나 AWX 로 실행할 수 없는 서버에만 쓰십시오. |
| 2026-12-02 부터 실행 진입점은 `./ldap_change.sh` 입니다. 예전 `scripts/run.sh` 는 없어졌고, 엔진 파일 이름은 `bin/ldap-config-engine_os8`(RHEL 6 관리 서버는 `_os6`) 입니다. |

| 날짜 | 바뀐 것 | 사용자에게 달라지는 점 |
| --- | --- | --- |
| 2026-12-14 | 자산현황의 사이트가 고른 인프라에 없으면(예: `SDS`) 기본 사이트로 경고 후 실행 | 예전에는 한 대도 바꾸지 않고 멈췄습니다. 지금은 노란색 경고 `자산현황의 사이트 "SDS" 가 인프라 "..." 에 정의되어 있지 않아 기본 사이트("...") 적용 (N대)` 를 보여 주고 진행합니다. 체크 결과에도 그 노드 줄에 표시합니다. {caution:경고 확인} |
| 2026-12-11 | 같은 값으로 다시 적용한 노드는 `완료(이미 같은 값)` 으로 표시 | 요약의 `변경 없음 N대` 가 `이미 같은 값 N대` 로 바뀌고, 그런 노드 이름을 10대까지 보여 줍니다. |
| 2026-12-11 | 적용 직후 체크의 /appl 마운트 오판정 수정 (ldap_check) | /appl 이 정상인데 `MOUNT FAIL` 이 나오던 문제가 없어졌습니다. df 를 최대 5번 다시 보고, 12-16 부터는 df 전에 /appl 에 한 번 접근합니다. |
| 2026-12-08 | 자산현황(`conf/assets.txt`)에 문제가 있어도 수동 입력의 최종 확인(미리보기, `i`/`I`)까지 진행 | 노드에 적용하기 전에는 지금처럼 자산현황 오류로 멈춥니다. |
| 2026-12-08 | 이 툴이 만들지 않은 `/root/auto.appl` 이 있어도 `FAIL(foreign)` 로 멈추지 않음 | 바로 적용·기존 방식은 그 파일을 그대로 두고, 이동 방식은 `/root/auto.appl.old.<시각>` 으로 복사해 둡니다. |
| 2026-12-08 | 자산현황 셋째 칸부터 무시 | `hostname site` 두 칸만 있으면 됩니다. 셋째 칸(설명·비고)이 있어도 오류가 아닙니다. |

## 어떤 명령으로 무엇을 하나요? {#commands}

| 하고 싶은 일 | 명령 |
| --- | --- |
| 설정을 적용하고 바로 체크까지 | `./ldap_change.sh` |
| 지금 서버가 선택한 인프라와 같은지 확인만 | `./ldap_change.sh -check` |
| 가장 최근 백업으로 되돌리기 | `./ldap_change.sh -rollback` |
| 설정 파일이 서버에 어떻게 써질지 미리 보기 | `./ldap_change.sh --preview <인프라>` |

적용은 설정 파일 전체를 덮어쓰지 않고 해당 키만 바꿉니다. 바꾸기 전 원본은 서버에 `<파일명>.bak.<시각>` 으로 남습니다. 설정 파일 양식(`@template`)을 쓰는 파일만 예외입니다.

@callout level=note title="한 번의 실행은 같은 값을 끝까지 씁니다"
| 실행 중에 다른 사람이 `conf/ldap_config.conf` 를 바꿔도 이번 실행에는 영향이 없습니다. |

## 처음에 무엇을 준비하나요? {#prepare}

`ldap_setting/` 폴더 안에서 실행합니다. 시작할 때 아래가 모두 있는지 먼저 확인하고, 없는 것은 한꺼번에 알려 줍니다. 질문을 하기 전이라 노드는 바뀌지 않습니다.

- 엔진: `bin/ldap-config-engine_os6`(OS 6 이하) 또는 `_os8`(OS 7 이상). 없으면 `bin/ldap-config-engine`. 다른 위치는 `LDAPC_ENGINE=<경로>`
- `gossh`: PATH 에 있어야 합니다. 다른 곳이면 `GOSSH=/usr/local/bin/gossh`
- `conf/ldap_config.conf` 와 `conf/assets.txt`
- 체크용 `ldap_check.sh`: 기본은 `../ldap_check/`. 다른 곳이면 스크립트 위쪽의 `ldap_check_dir`

```bash title="설정 파일 만들기"
cp conf/ldap_config.conf.sample conf/ldap_config.conf
cp conf/assets.txt.sample       conf/assets.txt
chmod 600 conf/ldap_config.conf
```

`conf/assets.txt` 는 자산현황입니다. 한 줄에 `hostname 사이트` 하나이고, 구분자는 탭 또는 공백입니다. 사이트 이름은 MR, DSR-B, DSR-C, HPC 이며 대소문자까지 맞아야 합니다. 설정 파일의 사이트 이름과 다르면 적용 전에 멈춥니다.

적용할 서버는 `./{계정}.txt` 에 한 줄에 hostname 하나씩 씁니다. `#` 로 시작하는 줄과 빈 줄은 무시하고, 파일이 없으면 양식을 만들어 주고 끝납니다. 이 파일에 둘째 칸(새 IP)을 쓰면 오류이고, 새 IP 는 `-hosts <파일>` 로 따로 줍니다.

```text title="{계정}.txt 예시"
svr001
svr002
```

@callout level=warning title="bindpw 는 평문입니다"
| `conf/ldap_config.conf` 는 권한 600 으로 두고 커밋하지 마십시오. `../ldap_check/ldap_config.conf` 와 같은 내용이어야 합니다. |

## 전체 작업은 어떤 순서로 진행되나요? {#flow}

@workflow id=main-flow title="ldap_change.sh 전체 흐름"
| role frontend | 사용자가 고르거나 답함 |
| role backend | 자동으로 진행 |
| role external | 결과 |
| lane choose | 고르기 |
| lane verify | 확인 |
| lane run | 적용과 체크 |
| pick | 대상 인프라 선택 | frontend | choose |
| manual | 수동 입력 | frontend | choose |
| restart | 재시작 여부 | frontend | verify |
| dry | dry-run | backend | verify |
| sum | 적용 요약 | backend | verify |
| ask | 실제 적용할까요? | frontend | verify |
| cancel | 취소, 노드 그대로 | external | verify |
| apply | 서버에 적용 | backend | run |
| chk | 설정 파일과 마운트 체크 | backend | run |
| end | 결과와 종료 코드 | external | run |
| pick > manual | 7단계 입력 |
| manual > restart | 저장 또는 이번만 |
| pick > restart | 저장된 인프라 |
| restart > dry | |
| dry > sum | |
| sum > ask | |
| ask > cancel | N | security |
| ask > apply | y | emphasis |
| apply > chk | |
| chk > end | |

@steps id=main-flow-steps
| main-flow-pick | 대상 인프라 선택 | 계정을 고르면 `{계정}.txt` 의 대상을 보여 줍니다. 목록 뒤에는 수동 입력 세 가지, 미리보기(7번), 표준본 불러오기(8번) 항목이 붙어 있습니다. 미리보기와 표준본 불러오기는 끝나면 이 선택 화면으로 돌아옵니다. | main-flow | pick |
| main-flow-restart | 재시작 여부 | `서비스(autofs, sssd 또는 nslcd, chronyd 또는 ntpd)를 재시작할까요? (Y/N):` 기본값이 없어서 Enter 만 누르면 다시 묻습니다. | main-flow | restart |
| main-flow-dry | dry-run | 노드의 파일은 바꾸지 않고 사이트, VIP 대역, 양식, 바뀔 내용을 보여 줍니다. 비밀번호는 가려집니다. | main-flow | dry |
| main-flow-sum | 적용 요약 | 대상 수, 인프라, 사이트별 URI 순서와 최종 URI, appl 값, 노드별 IP, 재시작 여부가 나옵니다. dry-run 에서 실패한 노드는 빨갛게 표시합니다. | main-flow | sum |
| main-flow-ask | 실제 적용할까요? | `위 내용으로 실제 적용할까요? (y/N):` 에서 y 를 눌러야 서버가 바뀝니다. 그 밖의 답은 취소입니다. | main-flow | ask |
| main-flow-chk | 체크 | 적용에 성공한 노드(OK, 변경 없음)만 체크하고, 실패한 노드는 따로 표시합니다. | main-flow | chk |

```text title="터미널 화면: ./ldap_change.sh 메인 메뉴 (대상 인프라 선택)"
$ LDAPC_USER=kim ./ldap_change.sh
user : kim (LDAPC_USER)
=== 대상 인프라 선택 ===
  1) infra-a
  2) infra-b
  3) ccc-lab (CCC)
  4) 수동 입력 / 설정 추가
  5) 수동 입력 / 일회성 적용 (저장하지 않음)
  6) 수동 입력 / CCC 설정 추가 (설정 파일에 저장)
  7) 설정 파일 미리보기 (저장된 인프라)
  8) 표준본 불러오기 (운영 노드에서 읽어 저장)
선택 (번호): 4
```

저장된 인프라가 번호로 나오고, 그 뒤에 수동 입력 세 가지, 미리보기, 표준본 불러오기가 붙습니다. 저장된 인프라가 셋이면 4번부터 이어집니다.

| 재시작 / 이동 | 새 auto.appl 위치 / 서비스 |
| --- | --- |
| 재시작 Y | /etc/auto.appl, 적용 후 재시작 |
| 재시작 N, 이동 Y | /root/auto.appl, 나중에 `mv_appl.sh` 를 실행할 때 재시작 |
| 재시작 N, 이동 N | /etc/auto.appl, 재시작 안 함 |

@callout level=warning title="IP 변경 직후에는 보통 재시작 N, 이동 Y"
| 재부팅 전에 재시작하면 기존 네트워크에서 새 LDAP/DNS/NTP 서버에 닿지 못해 인증과 autofs 가 멈출 수 있습니다. 이동해 둔 `/root/auto.appl` 은 네트워크 작업이 끝난 뒤 화면에 안내된 `gossh ... "bash /root/mv_appl.sh"` 를 그대로 복사해 실행하면 `/etc/auto.appl` 로 옮겨지고 서비스가 재시작됩니다. |

결과 요약은 아래처럼 나옵니다. 종료 코드는 정상 0(취소 포함), 준비나 입력 오류 1, 잘못된 옵션 2, 일부 노드의 적용 또는 체크 실패 3 입니다. 일부 노드가 실패해도 성공한 노드는 되돌리지 않습니다. 화면에 나온 내용은 `LOG/{계정}.log` 에 남고, 색 코드와 bindpw, SSH 비밀번호는 기록하지 않습니다.

```text title="결과 요약"
설정 파일  OK 3대, FAIL 0대
마운트     OK 3대, WARN 0대, 보류 0대, FAIL 0대
최종 결과  OK 3대, WARN 0대, 보류 0대, FAIL 0대
```

@callout level=note title="먼저 몇 대만 적용해 보십시오"
| `{계정}.txt` 에 서버 몇 대만 적어 먼저 적용해 보십시오. 적용이 끝나면 대상 서버 몇 대에 직접 접속해 `id <계정>`, `ls /appl` 을 확인하십시오. 이 도구가 확인하는 것은 설정 파일과 /appl 마운트이고, 실제 LDAP 로그인은 확인하지 않습니다. |

## 새 인프라는 어떻게 입력해서 저장하나요? {#manual}

인프라 선택 화면에서 "수동 입력 / 설정 추가"를 고르면 7단계 화면이 열립니다. 입력한 값은 `conf/ldap_config.conf` 에 저장되어 다음부터 목록에 나옵니다. 한 번만 쓸 때는 "수동 입력 / 일회성 적용 (저장하지 않음)"을 고릅니다.

@workflow id=manual-flow title="수동 입력 7단계"
| role frontend | 입력 단계 |
| role backend | 확인과 저장 |
| role external | 결과 |
| s1 | 1/7 시작 방법 | frontend |
| s2 | 2/7 LDAP | frontend |
| s3 | 3/7 기본 DNS/NTP | frontend |
| s4 | 4/7 VIP 대역 | frontend |
| s5 | 5/7 사이트별 URI 순서와 appl | frontend |
| s6 | 6/7 기본 사이트 | frontend |
| s7 | 7/7 최종 확인 | backend |
| save | 저장하고 그 인프라로 적용 | external |
| once | 이번만 사용 | external |
| s1 > s2 | |
| s2 > s3 | |
| s3 > s4 | |
| s4 > s5 | |
| s5 > s6 | |
| s6 > s7 | 미리보기 확인 |
| s7 > save | y | emphasis |
| s7 > once | n | dashed |

@steps id=manual-flow-steps
| manual-flow-s1 | 시작 방법 | 기준이 될 인프라를 고르면 그 값이 미리 채워집니다. 처음부터 넣으려면 "직접 입력"을 고릅니다. 기준 인프라 자체는 바뀌지 않습니다. | manual-flow | s1 |
| manual-flow-s2 | LDAP | uri1~3, binddn, bindpw 를 넣습니다. binddn 은 앞의 `uid=` 와 뒷부분이 자동으로 붙습니다. bindpw 는 화면에 그대로 보입니다. | manual-flow | s2 |
| manual-flow-s5 | 사이트별 URI 순서와 appl | 두 번째 사이트부터 mountpoint 와 wappl_mount 를 비우면 첫 사이트 값을 따라갑니다. wappl_mount 에 `delete` 를 넣으면 그 사이트에는 /wappl 을 만들지 않습니다. | manual-flow | s5 |
| manual-flow-s7 | 최종 확인 | 화면 아래의 [설정 파일 미리보기]로 서버에 써질 파일을 확인하고, y 로 저장하거나 n 으로 이번만 씁니다. | manual-flow | s7 |

```text title="터미널 화면: 수동 입력 2/7 LDAP 단계"
LDAP 인프라 수동 입력   [2/7] LDAP
    뜻: binddn [필수] - LDAP 에 접속할 계정 이름입니다. 앞의 uid= 와 뒷부분은 자동으로
    붙습니다.
    예: svc
-- 입력 칸 4/5 -----------------------------------------------------------------
URI ldap://[10.0.0.11          ]/ ldap://[10.0.0.12          ]/ ldap://[HPC URI 입력   ]/
binddn uid=[svc                 ],ou=user,ou=system,dc=example,dc=com
bindpw [Example123                       ]

-- 완성될 설정 미리보기 --------------------------------------------------------
infra.new1.binddn = uid=svc,ou=user,ou=system,dc=example,dc=com
infra.new1.bindpw = Example123

-- 쓸 수 있는 키 ---------------------------------------------------------------
Enter/Tab 다음 칸(마지막 칸은 다음 단계) | Shift-Tab 이전 칸 | 방향키 이동
Backspace 지우기 | Esc 이전 단계 | Ctrl+C 취소
```

URI 칸의 빈칸 안내는 노란색으로 보입니다. 아래쪽의 "완성될 설정 미리보기"가 입력에 따라 바뀝니다. 80x24 이상의 터미널이어야 합니다.

```text title="터미널 화면: 수동 입력 7/7 최종 확인과 설정 파일 미리보기"
LDAP 인프라 수동 입력   [7/7] 최종 확인
뜻: 아래 값을 모두 확인한 뒤 저장할지 고르십시오. [필수]
예: 다음에도 쓸 인프라이면 y, 이번 작업에만 쓸 값이면 n
-- 미리보기 18-34/52줄  (위에 더 있음: PgUp, 아래에 더 있음: PgDn) -------------
[설정 파일 미리보기]
    사이트 MR (1/2)  좌/우 방향키로 사이트 바꾸기
-- 공통 ------------------------------------------------------------------------
> [-] /etc/openldap/ldap.conf  (공통 양식)
      URI ldap://10.0.0.11 ldap://10.0.0.12 ldap://10.0.0.13
      binddn uid=svc,ou=user,ou=system,dc=example,dc=com
      bindpw Example123
  [+] /etc/autofs.conf  (표준본(참고용))
  [+] /etc/autofs_ldap_auth.conf  (표준본 없음 - 불러오기 필요)
  [+] /etc/resolv.conf  (공통 양식)
  [+] /etc/auto.appl  (인프라 전용 양식)
-- RHEL 8·9 --------------------------------------------------------------------
  [+] /etc/sssd/sssd.conf  (표준본(참고용))
  [+] /etc/chrony.conf  (공통 양식)
-- RHEL 6·7 --------------------------------------------------------------------
  [+] /etc/nslcd.conf  (표준본(참고용))
  [+] /etc/ntp.conf  (표준본 없음 - 불러오기 필요)
저장할까요?  y = 저장(이름 입력)   n = 저장하지 않고 이번만 사용
-- 쓸 수 있는 키 ---------------------------------------------------------------
y 저장 | n 이번만 사용 | 위/아래 또는 Tab 파일 고르기 | Enter 펼침/접기
좌/우 사이트 | e 양식 편집 | i 이 파일 불러오기 | I 모두 불러오기
PgUp/PgDn, Home/End 내용 보기 | Esc 이전 단계 | Ctrl+C 취소
```

공통, RHEL 8·9, RHEL 6·7 묶음별로 파일이 나옵니다. 위/아래(↓/↑) 또는 Tab 으로 파일을 고르고 Enter 로 펼칩니다. 한 번에 한 파일만 펼쳐지고, 펼친 채로 위/아래로 옮기면 옮겨 간 파일이 펼쳐집니다. 펼친 내용이 길면 PgUp/PgDn 으로 봅니다. i 는 고른 파일 하나, I 는 9개 모두를 운영 노드에서 읽어 표준본으로 불러옵니다(기존 표준본과 다르면 바뀐 줄을 보여 주고 y 로 저장). 사이트가 둘 이상이면 좌/우 방향키로 사이트를 바꿉니다. RHEL 6·7 은 설정 파일 묶음의 이름입니다.

- URI 입력칸의 빈칸 안내는 uri1=MR, uri2=DSR, uri3=HPC 이고 없으면 비웁니다. NTP 칸을 모두 비우면 DNS 값을 그대로 씁니다.
- 저장하면 설정 파일을 고치지 않고 바로 그 인프라로 적용을 이어 갑니다. 저장 직전에 원래 설정 파일을 `ldap_config.conf.bak.<시각>` 으로 백업합니다.
- URI 집합, binddn, bindpw 가 모두 같은 인프라가 이미 있으면 저장되지 않습니다. 이번만 사용은 할 수 있습니다.
- 일회성 적용은 4단계(LDAP, DNS/NTP, appl 하나)만 입력하고, 자산현황에 없는 서버가 있어도 사이트를 묻지 않습니다. 설정 파일에 저장하지 않고 권한 600 임시 설정으로 작업한 뒤 지웁니다.

| 키 | 동작 |
| --- | --- |
| Enter 또는 Tab | 다음 칸 |
| Shift-Tab | 이전 칸 |
| Esc | 이전 단계 (첫 단계에서는 취소 확인) |
| Ctrl+C | 취소 확인 |

@callout level=note title="CCC 인프라"
| 목록에 `(CCC)` 로 표시됩니다. "수동 입력 / CCC 설정 추가"에서 인프라 이름, LDAP(binddn 에 `{N}` 필수), 기본 DNS/NTP, VIP 를 입력합니다. 적용할 때 1~3자리 번호를 물으며 `1` 은 `ccc1_search`, `123` 은 `ccc123_search` 가 됩니다. 재시작 N 이어도 auto.appl 이동 질문은 없고, 체크에서도 /appl 마운트는 보지 않습니다. |

## 표준본은 어떻게 불러오나요? {#base}

설정 파일 미리보기가 서버에 써질 전체 내용을 보여 주려면 표준본이 필요합니다. 운영 중인 서버의 실제 설정 파일을 읽어 `conf/base/` 에 저장해 두는 것이 표준본이고, 한 번만 해 두면 됩니다. 표준본이 없어도 적용과 미리보기는 되지만, 미리보기에 도구가 바꾸는 줄만 보입니다.

@workflow id=base-flow title="표준본 불러오기 흐름"
| role frontend | 사용자 입력 |
| role backend | 자동 작업 |
| role external | 결과 |
| cmd | --import-base 노드 이름 | frontend |
| os | 노드 접속과 OS 버전 확인 | backend |
| stop | 아무것도 저장하지 않음 | external |
| read | 설정 파일 읽기 | backend |
| conv | 값을 변수로 바꿔 저장 | backend |
| done | 결과 줄 | external |
| cmd > os | |
| os > stop | 하나라도 틀림 | security |
| os > read | 모두 맞음 | emphasis |
| read > conv | |
| conv > done | |

@steps id=base-flow-steps
| base-flow-cmd | --import-base 노드 이름 | RHEL 8·9 서버 한 대와 RHEL 6·7 서버 한 대를 줍니다. 한쪽만 하려면 다른 쪽에 `-` 를 씁니다. | base-flow | cmd |
| base-flow-os | 노드 접속과 OS 버전 확인 | 각 노드의 OS 버전이 맞는지 먼저 봅니다. 하나라도 틀리거나 접속하지 못하면 아무것도 저장하지 않습니다. | base-flow | os |
| base-flow-conv | 값을 변수로 바꿔 저장 | URI, binddn, bindpw, DNS, NTP 값은 `{uri1}`, `{binddn}`, `{bindpw}` 같은 변수로 바꿔 저장하므로 옛 비밀번호가 파일에 남지 않습니다. | base-flow | conv |

```bash title="표준본 불러오기"
./ldap_change.sh --import-base svr001 svr101     # 8·9 노드, 6·7 노드
./ldap_change.sh --import-base svr001 -          # 8·9 노드만
./ldap_change.sh --import-base svr001 - -p       # 비밀번호로 접속
```

```text title="터미널 화면: --import-base 실행 결과"
$ ./ldap_change.sh --import-base svr001 svr101

[2026-12-07 10:15:03] 표준본 불러오기: RHEL 8·9 노드=svr001, RHEL 6·7 노드=svr101
표준본 불러오기: 저장 위치=/opt/ldap_setting/conf/base
  노드 RHEL 8·9  svr001                   확인됨 (RHEL 8)
  노드 RHEL 6·7  svr101                   확인됨 (RHEL 7)
  공통      /etc/openldap/ldap.conf            저장 (변수 3개)
  공통      /etc/autofs.conf                   저장 (변수 1개)
  공통      /etc/autofs_ldap_auth.conf         없음 — 노드에 없어 건너뜀
  공통      /etc/resolv.conf                   저장 (변수 2개)
  공통      /etc/auto.appl                     저장 (변수 3개)
  RHEL 8·9  /etc/sssd/sssd.conf                저장 (변수 3개)
  RHEL 8·9  /etc/chrony.conf                   저장 (변수 2개)
  RHEL 6·7  /etc/nslcd.conf                    저장 (변수 3개)
  RHEL 6·7  /etc/ntp.conf                      저장 (변수 2개)
  묶음 공통      저장 4, 없음 1, 오류 0
  묶음 RHEL 8·9  저장 2, 없음 0, 오류 0
  묶음 RHEL 6·7  저장 2, 없음 0, 오류 0
결과: 완료
```

저장은 초록색, 없음은 노란색, 오류는 빨간색입니다. 서버에 없는 파일은 "없음"으로 표시하고 건너뜁니다.

- 서버는 읽기만 하고 바꾸지 않습니다. 계정 선택과 대상 목록 없이 바로 실행되고 LOG 도 남기지 않습니다.
- RHEL 8·9 서버에서는 공통 파일 5개(ldap.conf, autofs.conf, autofs_ldap_auth.conf, resolv.conf, auto.appl)와 sssd.conf, chrony.conf 를 읽습니다. RHEL 6·7 서버에서는 nslcd.conf, ntp.conf 를 읽습니다. 8·9 서버를 주지 않으면 공통 파일도 6·7 서버에서 읽습니다.
- 다시 불러오면 같은 묶음의 이전 표준본이 `conf/base/<묶음>.bak.<시각>` 으로 옮겨집니다.
- 인프라 선택 화면의 "표준본 불러오기 (운영 노드에서 읽어 저장)" 항목으로도 같은 일을 합니다. 이때는 노드 이름을 두 번 묻고(Enter 는 건너뜀) "표준본을 불러올까요? (y/N)" 로 확인합니다.

@callout level=note title="conf/base/ 권한"
| 서버의 옛 비밀번호는 파일에 남지 않지만, `conf/base/` 는 권한 700/600 으로 두십시오. |

## 설정 파일 미리보기와 공통 양식은 어떻게 쓰나요? {#preview}

미리보기는 서버에 접속하지 않고, 인프라와 사이트별로 서버에 써질 설정 파일 9개를 한 화면에서 보여 줍니다. 열 수 있는 곳은 세 군데입니다. 인프라 선택 화면의 "설정 파일 미리보기 (저장된 인프라)", 수동 입력 "설정 추가"의 최종 확인 화면 아래, 그리고 명령으로 바로 여는 방법입니다.

```bash title="명령으로 바로 열기"
./ldap_change.sh --preview infra-a
```

`--preview` 는 계정 선택, 대상 목록, 자산현황이 필요 없고 `-p`, `-check`, `-rollback`, `-hosts` 와는 함께 쓸 수 없습니다. `ssh` 로 접속한 상태에서는 `ssh -t` 로 접속하십시오. 터미널이 없으면 종료 코드 1 로 끝납니다. 화면은 LOG 에 남지 않습니다.

```text title="터미널 화면: --preview <인프라> 실행"
$ ./ldap_change.sh --preview infra-a
표준본이 없습니다 — --import-base 로 불러오면 미리보기에 전체 파일이 보입니다
```

표준본이 없으면 실행 직후 노란색 안내가 먼저 나옵니다.

```text title="터미널 화면: --preview 화면 (파일 하나를 펼친 상태)"
LDAP 설정 파일 미리보기: infra-a
뜻: 이 인프라를 적용하면 노드에 써질 설정 파일입니다. 파일을 고르고 Enter 로 내용을 펼칩니다.
예: 표준본은 참고용이며, 실제 적용은 정해진 줄만 바뀝니다
-- 미리보기 1-17/22줄  (아래에 더 있음: PgDn) ----------------------------------
[설정 파일 미리보기]
사이트 MR (1/2)  좌/우 방향키로 사이트 바꾸기
-- 공통 ------------------------------------------------------------------------
  [+] /etc/openldap/ldap.conf  (공통 양식)
> [-] /etc/autofs.conf  (표준본 없음 - 불러오기 필요)
      표준본 없음 — 불러오기 필요 (아래는 도구가 바꾸는 줄만)
      ldap_uri = "ldap://10.0.0.11 ldap://10.0.0.12 ldap://10.0.0.13"
  [+] /etc/autofs_ldap_auth.conf  (표준본 없음 - 불러오기 필요)
  [+] /etc/resolv.conf  (공통 양식)
  [+] /etc/auto.appl  (공통 양식)
-- RHEL 8·9 --------------------------------------------------------------------
  [+] /etc/sssd/sssd.conf  (표준본 없음 - 불러오기 필요)
  [+] /etc/chrony.conf  (공통 양식)
-- 쓸 수 있는 키 ---------------------------------------------------------------
위/아래 또는 Tab 파일 고르기 | Enter 펼침/접기 | 좌/우 사이트 | e 양식 편집
i 이 파일 불러오기 | I 모두 불러오기 | PgUp/PgDn, Home/End 내용 보기
Esc 나가기
```

표준본이 없는 파일은 도구가 바꾸는 줄만 보입니다. Esc 또는 q 로 닫습니다.

| 파일 이름 옆 표시 | 뜻 |
| --- | --- |
| 인프라 전용 양식 | 이 인프라만을 위한 양식으로 파일 전체를 씁니다 |
| 공통 양식 | 전용 양식이 없는 모든 인프라가 같이 쓰는 양식으로 파일 전체를 씁니다 |
| 표준본(참고용) | 서버에서 읽어 온 표준본입니다. 실제 적용은 도구가 맡은 줄만 바뀝니다 |
| 표준본 없음 | 도구가 바꾸는 줄만 보입니다. 표준본을 불러오십시오 |
| 적용 안 함 | CCC 인프라의 auto.appl 처럼 쓰지 않는 파일입니다 |

@callout level=warning title="미리보기에서는 bindpw 가 가려지지 않습니다"
| 주변에 사람이 있는지 확인하고 여십시오. 양식을 쓰는 파일은 백업한 뒤 파일 전체를 양식대로 바꾸므로, 양식에 없는 기존 설정은 사라집니다. sssd.conf 처럼 서버마다 다른 설정이 있는 파일은 확인하고 쓰십시오. |

@workflow id=edit-flow title="공통 양식 vim 편집 흐름"
| role frontend | 사용자 선택 |
| role backend | 자동 작업 |
| role external | 결과 |
| pick | 미리보기에서 파일 선택 | frontend |
| e | e 를 눌러 vim 열기 | frontend |
| vim | 양식 고치고 닫기 | frontend |
| check | 양식 검사 | backend |
| bad | 줄 번호 표시, 저장 불가 | external |
| warn | 적용 범위 경고와 바뀐 줄 | backend |
| save | y 저장 | external |
| later | Esc 나중에 | external |
| undo | r 원래대로 | external |
| pick > e | |
| e > vim | |
| vim > check | |
| check > bad | 문제 있음 | security |
| bad > vim | e 다시 편집 |
| check > warn | 통과 |
| warn > save | y | emphasis |
| warn > later | Esc | dashed |
| warn > undo | r | dashed |

@steps id=edit-flow-steps
| edit-flow-e | e 를 눌러 vim 열기 | 원하는 파일에 커서를 두고 e 를 누르면 vim(또는 `$EDITOR`)이 열립니다. 편집기가 없으면 "편집기를 찾을 수 없습니다 (EDITOR 환경변수를 정하거나 vim 을 설치하십시오)" 라고 나옵니다. | edit-flow | e |
| edit-flow-warn | 적용 범위 경고와 바뀐 줄 | 편집기를 닫으면 바뀐 줄과 함께 "이 양식은 인프라 N개 모두에 적용됩니다" 라는 경고가 나옵니다. 공통 양식을 바꾸면 전용 양식이 없는 모든 인프라에 영향이 갑니다. | edit-flow | warn |
| edit-flow-save | y 저장 | 설정 파일을 `.bak` 으로 백업한 뒤 공통 양식을 반영합니다. | edit-flow | save |

```text title="터미널 화면: vim 에서 공통 양식 고치기"
URI {uri1} {uri2} {uri3}
binddn {binddn}
bindpw {bindpw}
TIMEOUT 5
~
~
~
~
:wq
```

사용할 수 있는 변수는 {uri1}~{uri3}, {binddn}, {bindpw}, {dns1}~{dns3}, {ntp1}~{ntp3}, {storage}, {mountpoint}, {wappl_mount} 입니다. 공통 양식이 아직 없으면 표준본 내용(표준본도 없으면 도구가 바꾸는 줄)으로 시작하고, 저장하면 새 공통 양식이 만들어집니다.

```text title="터미널 화면: vim 을 닫은 뒤: 적용 범위 경고와 저장 확인"
공통 양식 편집: /etc/openldap/ldap.conf
이 양식은 인프라 3개 모두에 적용됩니다 (전용 양식이 있는 인프라 제외: infra-b). 저장하면
설정 파일(conf/ldap_config.conf)의 공통 양식이 바뀝니다.
-- 바뀐 줄 (+ 추가 / - 삭제) 1줄 -----------------------------------------------
+ TIMEOUT 5

-- 쓸 수 있는 키 ---------------------------------------------------------------
y 저장 | e 다시 편집 | r 원래대로(편집본 삭제) | Esc 나중에(편집본 남김)
위/아래 내용 보기
```

y 를 누르기 전에는 설정 파일이 바뀌지 않습니다. 위/아래 방향키로 바뀐 내용을 볼 수 있습니다.

| 키 | 동작 |
| --- | --- |
| y | 저장. 설정 파일을 `.bak` 으로 백업한 뒤 공통 양식을 반영 |
| e | 다시 편집 |
| r | 원래대로. 편집본을 지움 |
| Esc | 나중에. 편집본을 남겨 두고 나감 |
| 위/아래 | 바뀐 내용 보기 |

- 변수 이름이 틀리는 등 양식에 문제가 있으면 줄 번호를 보여 주고 저장하지 못하게 합니다. e 로 다시 고치십시오.
- Esc 로 나중에 하면 편집본이 `conf/` 폴더의 `work/template_edit` 에 남고, 그 파일 옆에 "(편집 중인 사본 있음)" 이 붙습니다. 다음에 같은 파일에서 e 를 누르면 "이전 편집본이 남아 있습니다. 이어서 편집할까요?" 라고 묻고, y 는 이어서, n 은 버리고 새로 시작합니다.
- 전용 양식이 있는 인프라에서는 전용 양식이 우선하므로 공통 양식을 고쳐도 그 인프라의 미리보기는 바뀌지 않습니다. 화면에 같은 안내가 나옵니다.
- CCC 인프라의 auto.appl 은 쓰지 않는 파일이라 편집할 수 없습니다.
- 일회성 적용이나 "이번만 사용" 중이어도 저장하면 설정 파일의 공통 양식이 실제로 바뀝니다.

## 체크, 되돌리기, 새 IP 목록은 어떻게 쓰나요? {#after}

```bash title="체크와 되돌리기"
./ldap_change.sh -check
LDAPC_USER=kim ./ldap_change.sh -check -hosts hosts.txt
./ldap_change.sh -rollback
```

- `-check` 는 노드를 바꾸지 않고, 설정 파일과 /appl 마운트가 선택한 인프라, 사이트, VIP 대역의 값과 같은지 봅니다. 일반 인프라는 auto.appl 위치를 묻습니다. 1) `/etc/auto.appl` 은 재시작했거나 `mv_appl.sh` 로 원복한 뒤이고, 2) `/root/auto.appl` 은 이동만 하고 `mv_appl.sh` 를 실행하기 전입니다.
- FAIL 은 빨간색이고 종료 코드가 3 입니다. WARN 과 보류(HOLD)는 노란색이고 종료 코드는 0 입니다. 양식을 쓰는 노드는 완성된 내용의 SHA-256 으로 전체를 비교하므로, `ldap_check.sh` 단독 실행 대신 이 `-check` 로 확인하십시오.
- `-rollback` 은 각 노드에 남은 가장 최근 백업으로 설정 파일(auto.appl, auto.master 포함)을 되돌립니다. "서비스를 재시작할까요? (Y/N)" 와 "되돌릴까요? (y/N)" 를 묻고 y 를 눌러야 실행합니다. 노드에 백업이 없으면 그 노드는 FAIL 입니다.
- 적용이 새로 만든 파일(보통 `autofs_ldap_auth.conf`)은 백업이 없어 되돌릴 수 없습니다. 지우지는 않고 `NO-BACKUP` 으로 알리기만 하므로 필요하면 직접 지우십시오. 파일을 손으로 복사해 되돌리지 마십시오.
- `-hosts hosts.txt` 는 한 줄에 `hostname 새IP` 를 적은 파일입니다. VIP 대역에 따라 DNS/NTP 가 달라지는 인프라에서 IP 변경 직후에 씁니다. 오류가 있으면 줄 번호와 이유를 보여 주고 노드를 건드리지 않고 끝납니다. 재부팅 전에 다시 실행하거나 체크할 때는 `work/` 아래에 만들어진 `targets.txt` 를 `-hosts` 로 주십시오.
- 자산현황에 없는 서버가 있으면 실행 초반에 사이트를 묻습니다("모두 같은 사이트 / 서버마다 고르기"). 고른 사이트는 이번 실행에만 쓰고 `conf/assets.txt` 는 바뀌지 않으니, 계속 쓸 서버는 자산현황에 추가하십시오.

## 화면에서 쓰는 키는 무엇인가요? {#keys}

| 화면 | 키와 동작 |
| --- | --- |
| 모든 y/N 질문 | y 는 진행, Enter 나 그 밖의 답은 N |
| 재시작 Y/N, 이동 Y/N | Y 또는 N 만 받습니다. Enter 만 누르면 다시 묻습니다 |
| 수동 입력 | Enter, Tab 다음 칸 / Shift-Tab 이전 칸 / Esc 이전 단계 / Ctrl+C 취소 확인 |
| 설정 파일 미리보기 | 위아래(↓/↑) 또는 Tab, Shift+Tab 파일 고르기 / Enter 펼침과 접기(한 번에 한 파일) / 좌우 방향키 사이트 바꾸기 / PgUp, PgDn, Home, End 펼친 내용 보기 / e 공통 양식 편집 / i 이 파일 불러오기 / I 모두 불러오기 / Esc 또는 q 닫기 |
| 양식 편집 후 | y 저장 / e 다시 편집 / r 원래대로 / Esc 나중에 |
| 남은 편집본이 있을 때 | y 이어서 편집 / n 버리고 새로 |

Ctrl+C 나 kill 로 적용 도중에 멈추면 일부 노드가 이미 바뀌었을 수 있다는 안내와 함께 `-check` 와 `-rollback` 명령을 보여 줍니다. 도움말은 `./ldap_change.sh -h` 로 보고, `-h check`, `-h preview` 처럼 주제를 붙이면 상세 설명이 나옵니다. `-h` 는 아무것도 실행하지 않습니다.

## 문제가 생기면 어떻게 하나요? {#trouble}

| 상황 | 대처 |
| --- | --- |
| 시작하자마자 엔진, gossh, 설정 파일, ldap_check.sh 가 없다고 나옴 | 없는 것을 한꺼번에 알려 줍니다. 안내된 위치에 두거나 `LDAPC_ENGINE`, `GOSSH`, `ldap_check_dir` 로 위치를 알려 주십시오. 노드는 바뀌지 않았습니다 |
| "계정 선택 메뉴를 쓸 수 없습니다" | `LDAPC_USER=<계정> ./ldap_change.sh` 로 계정을 지정하거나 스크립트 위쪽의 `user_route` 를 채웁니다 |
| `{계정}.txt` 가 없다며 양식만 만들고 끝남 | 만들어진 양식에 hostname 을 채우고 다시 실행합니다 |
| 재시작 질문이 계속 반복됨 | Y 또는 N 으로만 답해야 합니다 |
| 사이트 이름이 assets.txt 와 다르다며 멈춤 | 대소문자까지 같은지 확인하고 자산현황이나 설정을 고칩니다. 한 대도 바뀌지 않았습니다. 2026-12-14 부터는 인프라에 없는 사이트를 기본 사이트로 경고 후 진행하고, 기본 사이트가 없을 때만 멈춥니다 |
| 자산현황 사이트가 인프라에 없다는 노란색 경고 | 그 노드는 기본 사이트(`-default-site` → `infra.<이름>.default_site` → 공통 `default_site`)로 적용했습니다. 맞는 사이트가 따로 있으면 설정이나 자산현황을 고치고 다시 실행합니다 |
| dry-run 에서 일부 노드가 실패 | 이유는 dry-run 출력에 있습니다. 해결하고 다시 하거나, 계속하면 그 노드는 바뀌지 않거나 다시 실패합니다 |
| 일부 노드만 실패하고 종료 코드 3 | 성공한 노드는 그대로입니다. 실패한 노드만 원인을 고쳐 다시 실행하거나, 전체를 `-rollback` 으로 되돌립니다 |
| 체크 결과가 노란색 WARN, 보류 | auto.appl 을 /root 에 둔 상태이거나 마운트가 아직 다른 상태입니다. `mv_appl.sh` 를 실행하거나 재시작한 뒤 `-check` 를 다시 합니다 |
| 체크에서 FAIL, "다른 파일" | 표시된 파일과 항목을 노드에서 직접 확인합니다. 양식을 쓰는 파일이라면 양식이 의도한 값인지 미리보기에서 봅니다 |
| 수동 입력 저장이 거절됨 | 같은 URI, binddn, bindpw 의 인프라가 있습니다. 이번만 사용으로 진행하거나 기존 인프라를 쓰십시오 |
| 표준본 불러오기에서 아무것도 저장되지 않음 | 노드 중 하나의 OS 버전이 맞지 않거나 접속하지 못한 경우입니다. 8·9 칸에는 RHEL 8·9, 6·7 칸에는 RHEL 6·7 서버를 줬는지 확인하십시오 |
| 미리보기나 수동 입력 화면이 뜨지 않음 | 화면은 80x24 이상이어야 하고 터미널이 있어야 합니다. `ssh` 로 쓸 때는 `ssh -t` 로 접속합니다 |
| 양식 저장이 막히고 줄 번호가 나옴 | 그 줄의 변수 이름이나 블록 형식을 고치고 e 로 다시 편집합니다 |

- [ ] 적용 전에 `{계정}.txt` 에 몇 대만 적어 먼저 시험했습니다.
- [ ] dry-run 과 적용 요약에서 인프라, 사이트, 최종 URI 를 눈으로 확인했습니다.
- [ ] 적용 뒤 결과 요약에 FAIL 이 없는지 보고, 대상 서버 몇 대에서 `id <계정>` 과 `ls /appl` 을 확인했습니다.
- [ ] 재시작 N 으로 auto.appl 을 /root 로 옮겼다면, 네트워크 작업 뒤 `mv_appl.sh` 와 `-check` 를 실행했습니다.

