# ARCHITECTURE.md

| 폴더/파일 | 역할 |
|---|---|
| `main.go` | gossh v2 전체: `-w` 파싱·범위 확장, 워커풀, DNS 선행 조회, SSH(키 우선), stdout/stderr 분리, 진행률, `-b` 그룹, 위험 명령 가드, autofs 가드, 재검증, 결과 파일 |
| `tmplimit.go` | `-tmp`/`-limit`/`-tl`: 질문 수집, 비교서버 파일 읽기·가드, 원격 스크립트(base64) 생성 |
| `rpmcmp.go` | `-rpm`: 비교서버 rpm 목록 읽기, 대상 목록 비교, 보고서·탭 구분 파일 저장 |
| `survey.go` | `-sv` 조사: 명령어 수량·내용 질문, 미리보기 키(엔터·호스트명·`Ni`·`a`·`Nd`·`next`) 해석(`parsePreviewKey`), 호스트마다 SSH 1회·명령어마다 세션 1개로 `bash -s` 표준입력 실행(`surveyScript`, 명령어 글자 그대로), 표 만들기(`buildSurveyTable`), 2줄 이상 결과 경고·재입력, `_survey.tsv`/`_survey.txt` 저장. 접속·동시성·재검증은 `main.go` 의 `newSSHClientConfig`·`lookupHostWithRetry`·`autofsSafeConcurrency` 재사용. 단위 테스트는 `survey_test.go` |
| `loginuser.go` | `-lu` 접속 user 조회: 시작·끝 시간(`YYYYMMDDHH`) 검사·질문(`parseLUTime`·`askLURange`), 연말을 넘는 범위 판정(`luRange.wrap`), 원격 조회 스크립트 생성(`luScript`, awk 로 `/var/log/secure*` 의 성공한 SSH 로그인을 계정별 마지막 시각으로 집계), 출력 해석·`호스트\|접속성공시간\|계정` 표 만들기(`parseLUOutput`·`buildLoginUserTable`), `_loginuser.txt` 저장. 원격 실행은 `survey.go` 의 `surveyOpts.run` 재사용. |
| `interactive.go` | `-i <호스트>` 대화형 접속(`runInteractive`): 키→`-p`→비밀번호 질문, pty·raw 모드·창 크기 전달. raw 모드·창 크기·비밀번호 입력은 `term_linux.go` |
| `jump.go` | `-J`/`-Jc` 점프 서버 경유 접속: `-J` 값 검사(`parseJumpHost`, 계정 root·포트 22 만), 공통 접속 함수 `connectTarget`(`-J` 가 없으면 직접, 있으면 바로 `connectVia` 로 `direct-tcpip` 경유), 점프 접속 1회 공유·실패 기억·끊기면 재접속·keepalive(`jumpConfig`), 단계별 오류 타입(`dnsLookupErr`·`tcpDialErr`·`jumpConnErr`·`jumpViaErr`)과 Refused 분류(`isRefusedErr`), 대화형 점프 로그인은 `-t` 제한 없음(`noLoginLimit`). 본 명령·`survey.go`·`tmplimit.go`·`interactive.go` 가 모두 이 함수로 접속. 단위 테스트는 `jump_test.go`(프로세스 안 가짜 SSH·점프 서버) |
| `resolve.go` | 대상 이름 조회: Go 리졸버 설정(`useGoResolver`), 선행 조회와 재시도(`resolveAddr`, 얻은 주소로 바로 접속), A·AAAA 동시 조회와 짧은 AAAA 대기(`lookupSingleIP`), 응답 없는 DNS 서버 건너뛰기(`nsShift`). 단위 테스트는 `resolve_test.go`(가짜 DNS 서버) |
| `danger.go` | 위험 명령 판정(`isDangerousCommand`), 대상 호스트 재입력 읽기·펼치기·대조(`readConfirmLines`/`parseConfirmHosts`/`diffHostSets`). 단위 테스트는 `danger_test.go` |
| `helpexample.go` | `gossh -h <옵션>`: 옵션 설명·사용법(옵션 강조)·출력 예시. 가짜 호스트 결과를 실제 출력 함수(`printCommandResult`·`printBunched`·`printSummary`·`writeRPMReport`·`askSpecial`·`confirmDanger` 등)에 넣어 만듦 — 출력 형식을 바꾸면 예시도 같이 바뀜. 단위 테스트는 `helpexample_test.go` |
| `term_linux.go` | 터미널 크기 조회·키 입력 모드(`-m`) — Linux 전용 |
| `term_other.go` | Linux 외 OS용 대체 구현(`-m` 미지원, 빌드만 가능) |
| `setup.sh` | 소스 빌드 (인터넷 되는 곳 전용, `go mod download` 후 빌드. `vendor/` 없음) |
| `update.sh` | 대상 서버 배포 스크립트 (빌드 없이 `gossh_os8` 을 `gossh`·`pdsh` 로 강제 복사) |
| `gossh_os8` | RHEL 8 / Rocky 8용 사전 정적 빌드 바이너리 (Go 1.26) |
| `old/` | 구버전(v1) 소스 아카이브 |
| `PLAN.md` / `CHANGELOG.md` | 개선 계획 / 버전별 변경 이력 |

수정 요청별로 볼 곳 (모두 `main.go`):

- **"옵션 추가"** → flag 정의 + README 4장 옵션 표 + `helpexample.go` 의 `helpExamples`(빠지면 `go test` 가 실패)
- **"목록 파일 읽기·`-b` 요약 표기 변경"** → `hostsFromLine`·`splitHostTokens`·`expandHostLine`(읽기)과 `compressHosts`·`groupByWidth`·`mergeRangeTokens`(요약). 요약한 줄을 다시 읽으면 항상 같은 서버여야 하며 `hosts_test.go` 의 왕복 시험으로 확인
- **"-sv 조사 동작 변경"** → `survey.go` (`main.go` 는 flag 정의와 `runSurvey` 호출만). 표 형식·키 해석은 `survey_test.go` 로 확인
- **"-lu 접속 user 조회 동작 변경"** → `loginuser.go` (`main.go` 는 flag 정의와 `runLoginUser` 호출만). 시간 검사·스크립트·표 형식은 `loginuser_test.go` 로 확인 (스크립트는 가짜 로그 폴더 + `bash` 로 실행).
- **"접속불가 판정·재검증 조정"** → DNS 선행 조회(`resolve.go`) / 재검증 부분
- **"접속 방식·점프 서버 동작 변경"** → `jump.go` 의 `connectTarget`(모든 접속이 여기를 지남). `-J` 없이는 `activeJump == nil` 이라 직접 접속만 하므로, 바꾸면 `jump_test.go` 와 `-J` 없는 출력 비교를 다시 확인. 흐름도는 `jump-flow.svg`. 실제 동시 수는 `capConc`(min(-Jc, -c)), 점프 접속 실패 기억은 `connMu`+`beginRecheck`(접속 단계 오류만 재검증 때 지움).
- **"`-script` 출력"** → `main.go` 의 `heldFails`(1차 실패를 보류했다가 재검증 뒤 호스트당 한 번 출력).
- **"결과 파일 추가"** → 결과 파일 기록·시작 시 정리 부분 (README 5장 표도 갱신)
- gossh를 부르는 도구(`esxi-log-check`, `OS 환경설정 체크`, `ip_change`, `ldap_setting`, `조사`)가 출력 형식(`호스트: 줄`)에 의존하므로, 출력 형식을 바꾸면 그 도구들도 함께 확인하세요.

## 작업 흐름도

단계별 설명은 [WORKFLOW.md](WORKFLOW.md)를 참고하세요.

```mermaid
flowchart TD
    A["gossh -w hosts/범위식 [옵션] '명령'"] --> B["-w 파싱 · 호스트명 범위 확장<br/>(pdsh / clush NodeSet 문법)"]
    B --> C["이전 결과 파일 중 이번 실행 이름과 같은 것만 삭제"]
    C --> D{"위험 명령? (재부팅·디스크 파괴·접속 끊김 등)"}
    D -- 예 --> D0{"대상 출력 → 호스트 재입력<br/>대상과 완전일치?"}
    D0 -- 다름/빈 입력 --> Z1["차이 출력 후 취소 (종료코드 1)"]
    D0 -- 일치 --> D1["y/N 최종 확인"]
    D1 -- N --> Z["중단"]
    D1 -- y --> E
    D -- 아니오 --> E{"/user/ 경로 사용? (autofs)"}
    E -- 예 --> E1["동시성 제한 (안전가드)"] --> F
    E -- 아니오 --> F["워커풀 (-c 동시성)"]
    F --> G["DNS 조회 선행 (순수 Go 리졸버, 최대 2회 짧은 재시도)"]
    G --> H["SSH 접속 (키 우선 인증, -t 제한시간)"]
    H --> I["명령 실행 → stdout / stderr 분리 수집<br/>이스케이프 코드 제거"]
    I --> J["진행률 실시간 표시 (-m: 오래 걸리는 호스트 보기)"]
    J --> K{"1차 접속불가 호스트?"}
    K -- 예 --> L["낮은 동시성(≤50)으로 재검증<br/>로그인 제한 8초, 명령까지 재실행"]
    K -- 아니오 --> M
    L --> M["출력<br/>호스트명: 출력줄 (-b 면 같은 결과끼리 그룹)"]
    M --> N["요약 + 특이 호스트 결과 파일<br/>_res_off · _res_refsed · _os_install · _nosvrauto · _res_cancel"]
    N --> O["결과 파일을 -w 로 넘겨 재실행 가능"]
    F -.->|Ctrl+C 1·2·3회| P["pdsh 방식 중단 처리"]
```

<details><summary>SVG 이미지로 보기 (workflow.svg)</summary>

![작업 흐름도](workflow.svg)

</details>
