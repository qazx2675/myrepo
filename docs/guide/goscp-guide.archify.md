# goscp, 어떻게 동작하고 어떻게 쓰나요? {#goscp-guide}

명령 한 줄로 **로컬 원본을 1회만 읽어 해시 계산**한 뒤, 여러 서버에 병렬(`-w`) 또는 단일(`호스트:경로`)로 보내고 **도착 경로·크기·SHA-256 일치**까지 검증합니다.

- `64MB` 이하 파일은 메모리에 한 번만 올려 모든 호스트에 재사용합니다.[](source:manifest)
- SSH 키를 먼저 시도하고 실패한 호스트만 `-p` 비밀번호나 대화형 입력으로 폴백합니다.[](source:auth)
- 원격 임시 파일로 받아 검증한 뒤 `.bak` 백업 후 `mv -f` 로 원자적 교체합니다.[](source:single)
- 용량별 병렬 상한·디스크 여유·빈 파일 점검으로 대량 장애를 미리 막습니다.[](source:guard)

@answer scope="goscp v1 · Rocky/RHEL 8+ 정적 바이너리 · 로컬 → 원격 배포"
@meta locale=ko repo_url=https://github.com/qazx2675/myrepo repo_revision=61f20fb181f23414995420f3a565abea62709074
@source manifest title="원본 1회 해시 및 64MB 메모리 캐시 (prepareSources)" path=.claude/공통/goscp/transfer.go lines=177:224
@source auth title="SSH 키 최우선 및 비밀번호 폴백 (getAuthMethods)" path=.claude/공통/goscp/auth.go lines=89:128
@source guard title="용량별 동시성 제한 및 치명 경로 가드 (calcEffectiveConcurrency)" path=.claude/공통/goscp/guard.go lines=30:120
@source preflight title="원격 경로 판별·공유FS·디스크 여유 점검 (buildPreflightScript)" path=.claude/공통/goscp/transfer.go lines=417:598
@source single title="단일 파일 임시 수신·.bak 백업·원자적 교체·3중 검증" path=.claude/공통/goscp/transfer.go lines=662:716
@source multi title="다중·디렉토리 tar 스테이징 및 전체 파일 검증" path=.claude/공통/goscp/transfer.go lines=758:835
@source rescue title="접속 재검증·비밀번호 구제·디렉토리 생성 재전송 흐름" path=.claude/공통/goscp/main.go lines=461:562
@source results title="실패 유형별 결과 파일 저장 규칙" path=.claude/공통/goscp/main.go lines=575:614

## 어떤 방식으로 실행하나요? {#usage-modes}

호스트 파일(`-w`) 유무에 따라 **대량 병렬 배포**와 **표준 `scp` 단일 고속 모드**로 자동 전환됩니다. 옵션표는 `-h`, 옵션별 실제 실행 예시는 `-h <옵션>` 으로 바로 확인할 수 있습니다.

| 실행 방식 | 명령 형태 | 특징 및 적합한 상황 |
| --- | --- | --- |
| 병렬 배포 (`-w`) | `goscp -w hosts.txt <로컬...> <원격경로>` | 수백 대 동시 배포, 진행률·묶음 출력(`-b`)·실패 목록 재실행 {good:대량 배포} |
| 서버마다 다른 파일 | `goscp -w jobs.txt` | 목록 한 줄에 `서버  파일  /목적지` 를 적으면 서버마다 다른 파일을 각자 경로로 전송. 보내기 전에 서버별 표를 보여 줌 |
| 점프 서버 경유 (`-J`) | `goscp -J jumphost -w hosts.txt ...` | 직접 닿지 않는 대역에 `gossh -J` 처럼 점프 서버를 거쳐 전송. 점프 서버는 root·22 포트만 쓰고 파일은 남지 않음 |
| 단일 모드 (`scp`) | `goscp <로컬...> [user@]호스트:<원격경로>` | 기존 `scp` 문법 그대로 1대 고속 복사, 결과 파일 미생성 {good:즉시 단건 복사} |
| 옵션·예시 조회 | `goscp -h` / `goscp -h <옵션>` | 전체 옵션표 출력, 특정 옵션 설명·실제 출력 예시 미리보기 |

```bash title="자주 쓰는 실행 예시"
# 1) 여러 서버에 파일 배포 (기존 파일이 있으면 자동으로 날짜·시간.bak 백업 생성)
./goscp -w hosts.txt ./app.conf /etc/myapp/app.conf

# 2) 디렉토리(-r) 재귀 복사 + 비표준 포트(-P) + 동일 결과 묶음 출력(-b)
./goscp -w hosts.txt -r -P 2222 -b ./pkg_dir /opt/pkg_dir

# 3) 비밀번호 폴백(-p) + 원격 디렉토리 자동 생성(-mkdir)
./goscp -w hosts.txt -p '비밀번호' -mkdir ./agent.sh /opt/newdir/

# 4) 단일 서버 표준 scp 문법으로 빠르게 복사
./goscp ./app.conf node001:/root
./goscp -P 2222 -r ./pkg_dir admin@192.168.0.60:/opt/

# 5) 서버마다 다른 파일 보내기 (jobs.txt 한 줄: svrA  A.txt  /root)
./goscp -w jobs.txt

# 6) 전체 옵션표와 특정 옵션의 실제 출력 예시 확인
./goscp -h
./goscp -h -b
```

## 실행하면 내부에서 어떤 순서로 동작하나요? {#workflow}

아래 흐름은 `goscp -w` 병렬 실행 기준입니다. 단일 모드는 DNS 재시도·`_res_*` 저장만 건너뛰고 인증·사전점검·원자적 교체·3중 검증을 똑같이 수행합니다.[](source:rescue)

@workflow id=goscp-flow title="실행부터 검증·복구까지의 전체 동작 흐름"
| role frontend | 사용자 입력·구제 |
| role security | 안전장치 차단 |
| role backend | 전송·검증 엔진 |
| role database | 결과 파일 저장 |
| lane prep | 1. 시작 전 준비·가드 |
| lane conn | 2. 병렬 접속·점검 |
| lane sync | 3. 전송·교체·검증 |
| lane recover | 4. 구제·결과 정리 |
| cli | 1. 인자·호스트 파싱 | frontend | prep |
| manifest | 2. 원본 스캔·SHA-256 계산 | backend | prep | source:manifest |
| guard_chk | 3. 0바이트·용량제한·미리보기 | security | prep | source:guard |
| dial | 4. DNS·SSH 접속 (키 우선) | backend | conn | source:auth |
| pre | 5. 원격 사전점검 (경로·여유·FS) | backend | conn | source:preflight |
| stage | 6. .tmp·tar 스트리밍 수신 | backend | sync | source:single |
| swap | 7. 검증 후 .bak·원자적 교체 | backend | sync | source:single |
| verify | 8. 최종 경로·크기·SHA-256 확인 | backend | sync | source:multi |
| rescue | 9. 실패 재검증·비번·mkdir 구제 | frontend | recover | source:rescue |
| files | 10. 요약 및 결과 파일 생성 | database | recover | source:results |
| cli > manifest | |
| manifest > guard_chk | |
| guard_chk > dial | 통과 |
| dial > pre | 로그인 완료 |
| pre > stage | 공간·경로 OK |
| stage > swap | 수신 SHA 일치 |
| swap > verify | 교체 완료 | emphasis |
| verify > rescue | 1차 완료·실패 확인 |
| rescue > files | 재시도 후 정리 |

@steps id=flow-steps
| s1 | 1. 인자·호스트 파싱 | `-w` 파일의 `svr[01-10]` 범위식을 펼치고 중복을 제거합니다. 한 줄이 `서버 파일 /목적지` 세 칸이면 서버마다 다른 파일을 보냅니다. `-w` 가 없으면 마지막 인자를 `user@host:경로` 로 해석합니다. | goscp-flow | cli |
| s2 | 2. 원본 스캔·SHA-256 계산 | `prepareSources` 가 모든 파일 크기·권한·SHA-256 해시를 1회 계산하고 `64MB` 이하는 메모리에 적재합니다. | goscp-flow | manifest |
| s3 | 3. 0바이트·용량제한·미리보기 | 빈 파일을 차단하고, 총 용량에 따라 `calcEffectiveConcurrency` 가 병렬 수 상한을 적용합니다. 서버마다 파일이 다르면 보낼 내용을 표로 먼저 보여 줍니다. | goscp-flow | guard_chk |
| s4 | 4. DNS·SSH 접속 (키 우선) | 순수 Go DNS 리졸버로 이름 해석 뒤 개인키 인증을 먼저 시도하고, 실패 호스트만 `-p` 비밀번호로 폴백합니다. | goscp-flow | dial |
| s5 | 5. 원격 사전점검 (경로·여유·FS) | 데이터 전송 전에 디렉토리 존재 여부, 공유 스토리지 다중 쓰기, `df -Pk` 여유 공간(`전송크기 + max(50MB, 10%)`)을 먼저 점검합니다. | goscp-flow | pre |
| s6 | 6. .tmp·tar 스트리밍 수신 | 단일 파일은 `.goscp.*.tmp` 로, `-r`·다중 파일은 `tar` 스트림으로 임시 스테이징 폴더에 받습니다. | goscp-flow | stage |
| s7 | 7. 검증 후 .bak·원자적 교체 | 임시 파일 크기와 SHA-256 이 일치할 때만 기존 파일을 `.bak` 으로 백업하고 `mv -f` 로 목적지에 교체합니다. | goscp-flow | swap |
| s8 | 8. 최종 경로·크기·SHA-256 확인 | 교체가 끝난 최종 파일 경로를 다시 검사해 크기·해시 일치까지 확인한 뒤 `완료` 로 집계합니다. | goscp-flow | verify |
| s9 | 9. 실패 재검증·비번·mkdir 구제 | Timeout·Refused 는 낮은 동시성으로 재검증하고, 키 실패는 비밀번호 입력, 디렉토리 부재는 `mkdir -p` (`y/N`) 재전송 기회를 줍니다. | goscp-flow | rescue |
| s10 | 10. 요약 및 결과 파일 생성 | 요약 표를 보여주고 실패 유형별 결과 파일(`_res_*`)을 한 줄씩 저장해 `-w` 로 바로 재실행할 수 있게 합니다. | goscp-flow | files |

## 원격 서버 안에서 파일이 손상 없이 교체되는 원리 {#atomic-protocol}

서버마다 TCP·SSH 연결은 **딱 1회**만 맺고, 그 위에서 사전점검 세션과 전송 세션을 순서대로 열어 불필요한 대역폭 낭비와 반쪽 파일 잔류를 막습니다.[](source:single)

@sequence id=scp-seq title="호스트 1대 전송 및 3중 검증 상세"
| actor cli | 로컬 goscp | frontend |
| actor srv | 원격 SSH 세션 (sh) | backend |
| phase | 1. 1회 접속 (로그인 후 타임아웃 해제) |
| cli | srv | SSH 키 우선 인증 (-p 폴백) |
| srv | cli | 로그인 완료 (전송 중 타임아웃 해제) | return |
| phase | 2. 사전점검 (데이터 전송 0 바이트) |
| cli | srv | FD-3 Base64 래퍼로 preflight 실행 |
| srv | cli | GOSCP_PRE 또는 MISSING_DIR · DISK_FULL | return |
| phase | 3. 스트리밍 수신·원자적 교체·3중 검증 |
| cli | srv | 원본 바이트 또는 tar 스트림 전송 (FD 3) | emphasis |
| srv | cli | .tmp 검증 → .bak → mv → GOSCP_OK | return |

@steps id=atomic-steps
| a1 | 임시 파일(.tmp) 수신 및 선검증 | 원격 같은 폴더의 `.goscp.*.tmp` 에 먼저 저장하고 바이트 크기와 SHA-256 을 확인합니다. 실패·취소 시 `trap` 이 임시 파일을 지웁니다. | scp-seq | srv |
| a2 | 기존 파일 .bak 백업 후 원자적 교체 | 기존 파일이 있으면 `cp -pf` 로 `app.conf.261225_0920.bak` 처럼 날짜·시간을 넣어 백업하고(`-no-bak` 시 생략), `chmod` 뒤 `mv -f` 로 목적지에 한 번에 바꿉니다. | scp-seq | srv |
| a3 | 최종 도착 경로 3중 재검증 | 교체가 끝난 최종 파일 경로의 존재·파일 크기·SHA-256 해시를 다시 계산해 모두 일치할 때만 `GOSCP_OK` 를 돌려줍니다. | scp-seq | cli |

@callout id=csh-note level=note title="원격 셸이 csh/tcsh 여도 깨지지 않습니다"
| `wrapRemoteSh` 가 스크립트를 Base64 로 감싼 뒤 `exec 3<&0` 으로 표준입력을 복제해 `/bin/sh` 에 넘깁니다. |
| 덕분에 원격 계정의 로그인 셸이 `csh` 나 `tcsh` 여도 따옴표 오류 없이 파일 데이터(FD 3)와 스크립트가 안전하게 전달됩니다. |

## 사고를 막는 안전장치는 무엇인가요? {#safety-guards}

전송 용량이 커질수록 동시 접속 수 상한이 자동으로 내려가 관리 서버 NIC 포화와 대량 타임아웃을 예방합니다.[](source:guard)

| 전송 원본 총합 용량 | 자동 동시성(`-c`) 상한 | 강제 우회 방법 |
| --- | --- | --- |
| `1MB` 미만 (설정파일·스크립트) | 최대 `200` 대 {good:고속 병렬} | `-cf <숫자>` |
| `1MB` 이상 ~ `50MB` 미만 | 최대 `50` 대 | `-cf <숫자>` |
| `50MB` 이상 ~ `500MB` 미만 | 최대 `10` 대 {caution:대역폭 보호} | `-cf <숫자>` |
| `500MB` 이상 (ISO·대용량 패키지) | 최대 `3` 대 {caution:초대용량 보호} | `-cf <숫자>` |

그 외 7가지 실수·장애 예방 가드가 기본으로 동작합니다.

| 안전장치 | 동작 방식 | 우회 / 제어 옵션 |
| --- | --- | --- |
| 임시 파일 원자적 교체 | `.goscp.*.tmp` 로 수신·해시 검증 후 `mv -f` 교체 (중단 시 `trap` 자동 삭제) | 항상 활성 {good:기본 보호} |
| 기존 파일 `.bak` 백업 | 대상 파일이 이미 존재하면 `cp -pf` 로 `app.conf.261225_0920.bak` 처럼 백업 후 교체. 보낼 때마다 새로 남기고 예전 백업은 덮지 않음(같은 분이면 `_2`) | `-no-bak` 으로 생략 |
| 원격 디렉토리 부재 감지 | 없는 경로를 파일로 오생성하지 않고 차단 후 말미에 `mkdir -p` 재전송 질문 | `-mkdir` 로 자동 생성 |
| 원격 디스크 여유 점검 | `df -Pk` 여유가 `전송크기 + max(50MB, 10%)` 미만이면 전송 전 차단 | (차단 후 `_res_fail` 기록) |
| 공유 스토리지 다중 쓰기 차단 | 다중 호스트일 때 `/user/`, `nfs`, `autofs`, `lustre`, `gpfs`, `cifs` 차단 | `-dnlgjawkrdjqghkrdls` |
| 세 칸 목록 사전 확인 | 틀린 줄이 하나라도 있으면 아무것도 보내지 않고 줄 번호를 모두 알려 줌 (시스템 경로는 막지 않음) | 항상 활성 |
| 0바이트 빈 파일 차단 | 빈 파일(0 byte)로 설정 파일을 덮어쓰는 실수를 시작 전 차단 | `-allow-empty` |

## 실패하면 어떤 파일이 남고 어떻게 복구하나요? {#recovery}

실행이 끝나면 `-w` 에 준 호스트 파일명 뒤에 접미사가 붙은 파일이 생성됩니다(해당 호스트가 0대면 만들지 않음). 이 파일을 그대로 `-w` 에 다시 넘기면 실패한 서버만 추려 재실행할 수 있습니다.[](source:results)

| 결과 파일 | 기록 대상 | 복구·재실행 조치 |
| --- | --- | --- |
| `<파일>_res_off` | DNS 실패, Timeout, 최종 인증 실패 호스트 | 네트워크·비밀번호 확인 후 `-w <파일>_res_off -p <비번>` 재실행 |
| `<파일>_res_refsed` | SSH 포트 닫힘 (`Connection Refused`) | 대상 sshd·방화벽·포트(`-P`) 확인 후 재실행 |
| `<파일>_res_fail` | 접속 성공 후 복사·검증 실패 (디스크 부족, 권한, 디렉토리 거절) | 디스크·경로 조치 후 `-w <파일>_res_fail` 재실행 {caution:파일 원인 확인} |
| `<파일>_res_cancel` | `Ctrl+C` 2회로 사용자가 중단한 호스트 | `-w <파일>_res_cancel` 로 나머지 재전송 |
| `<파일>_os_install` / `_nosvrauto` | `-pm` 사용 시 OS 설치중 / `/user/svrauto` 미접근 호스트 | 설치 완료 후 재배포 |

```text title="실제 실행 요약 출력 예시 (디렉토리 부재 구제 포함)"
[안전장치] 전송 용량(2.00MB, 1MB~50MB 미만)에 따라 동시 전송 수를 50대로 자동 제한합니다.
node01: ERROR: 원격 디렉토리가 존재하지 않습니다: /opt/newdir

원격 디렉토리가 없어 실패한 서버가 1대 있습니다 (node01)
  누락 경로: /opt/newdir
디렉토리가 없는 1대 호스트에 디렉토리를 생성(mkdir -p)하고 다시 전송하시겠습니까? (y/N): y
node01: 완료 -> /opt/newdir/app.conf (2.00MB, sha256:ea9a10f79cbe)

================= 작업 요약 =================
총 대상 서버 : 3 대 (소요시간: 261.416276ms)
 동시 전송 수 : 50
 정상 복사·검증 완료 : 3 대
 복사·검증 실패 : 0 대
 접속·인증 불가(Timeout/인증실패 등) : 0 대
 Refused(포트 닫힘) : 0 대
=============================================
```

## 실행 전후 체크리스트 {#checklist}

- [ ] 대량 배포 전 `goscp -h` 또는 `goscp -h <옵션>` 으로 필요한 옵션(`-r`, `-P`, `-p`, `-mkdir`, `-no-bak`)을 확인했나요?
- [ ] `50MB` 이상 파일을 수십 대 이상에 급히 배포할 때만 `-cf <숫자>` 로 대역폭 상한을 조절했나요?
- [ ] 작업 종료 후 요약에서 `복사·검증 실패` 와 `접속·인증 불가` 가 `0 대` 인지, 남았다면 `_res_fail` / `_res_off` 파일 내용을 확인했나요?
