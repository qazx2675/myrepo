# gossh `-J` / `-Jc` 점프 서버 경유 접속 계획서

## 목표 및 범위
- **`-J [계정@]호스트[:포트]`**: 직접 접속이 안 되는 호스트만 점프 서버를 거쳐 한 번 더 접속한다(`ssh -J` 와 같은 TCP 포워딩, 점프 서버에 설치 없음).
- **`-Jc N`**: 점프 경유 세션 동시 수(기본 50, 1 이상).
- **그대로 둘 것**: `-J` 를 주지 않으면 출력·분류·결과 파일·종료코드가 이전과 바이트 단위로 같아야 한다. 새로운 거부(차단)는 추가하지 않는다.
- **제외**: 점프 서버에서 gossh 를 직접 실행하는 방식(PLAN.md "고려사항(보류)" 참고), 여러 단계 점프(`-J a,b`).

## 확정 사항 (2026-12-22)
1. 직접 접속을 먼저 한다(같은 DNS 사전 조회, 같은 `-t`). 직접 되면 점프는 쓰지 않는다.
2. 점프로 한 번 더 시도하는 경우는 접속 단계 실패만: DNS 조회 실패, TCP 시간초과, Refused, 경로 없음, 로그인 전 끊김(핸드셰이크 시간초과·EOF). 인증 실패와 로그인 뒤 실패는 재시도하지 않는다.
3. 점프 서버 접속은 처음 필요할 때 한 번만 하고 모두 같이 쓴다. 실패도 기억한다. 30초마다 `keepalive@openssh.com`, 끝나면 닫는다.
4. 점프 문제는 표준에러에 한 줄만 찍고 멈추지 않는다.
   - `[점프] 점프 서버 접속 실패: <사유>`
   - `[점프] 점프 서버가 TCP 포워딩을 허용하지 않습니다 (AllowTcpForwarding)`
5. `-Jc` 는 `-c` 와 다른 세마포어이고, 경유를 시작해서 그 호스트 세션이 끝날 때까지 잡는다. 점프로 넘어가기 전에 `-c` 자리를 돌려줘 교착을 막는다.
6. 경유 연결은 채널이라 `SetDeadline` 이 안 되므로 핸드셰이크 제한은 타이머로 연결을 닫아 건다.
7. 대상 이름은 점프 서버가 해석한다.
8. 본 명령·`-sv`/`-lu`·`-tmp`/`-limit`/`-tl`/`-rpm`·`-i` 가 같은 접속 함수 하나를 쓴다. `-i` 는 점프로 넘어갈 때 `[점프] 직접 접속 실패, <점프호스트> 경유로 접속합니다.` 를 찍는다.
9. 작업 요약은 `-J` 일 때만 ` 점프 동시 접속 수 : N`, ` 점프 경유 성공 : N 대` + 호스트 목록을 더한다(결과 표에 따로 표시하지 않음).

## 변경 목록
1. **`jump.go`(신규)** — `parseJumpSpec`, `jumpConfig`(지연 1회 접속·실패 기억·keepalive·`close`·`dialVia`·경유 성공 기록), `isConnLevelErr`, 단계별 오류 타입(`dnsLookupErr`·`tcpDialErr`·`jumpFailErr`, 기존 문구 유지), 공통 접속 함수 `connectTarget`/`dialDirect`.
2. **`main.go`** — `runSSHCommand` 접속부를 `connectTarget` 으로 교체(`-c` 자리 1회 반환), `-J`/`-Jc` flag·값 검사, `activeJump` 설정·종료 전 닫기, 작업 요약 2줄, `optionDocs`·`printUsage`.
3. **`survey.go`** — `surveyConnect` 를 `connectTarget` 으로, 슬롯 반환을 1회 함수로.
4. **`tmplimit.go`** — 비교서버 읽기(`fetchRemoteCmd`, `-rpm` 도 사용)를 `connectTarget` 으로.
5. **`interactive.go`** — `connectTarget`(로그인 제한 없음) + 점프 안내.
6. **`helpexample.go` / `helpexample_test.go`** — `-h -J`, `-h -Jc` 예시, 옵션 수 21개.
7. **`jump_test.go`(신규)** — 프로세스 안 가짜 SSH·점프 서버로 동작 확인.
8. **문서** — README 3.18·옵션 표·디렉토리, CHANGELOG, PLAN 28번째, ARCHITECTURE, WORKFLOW, 흐름도 `jump-flow.svg`/`jump-flow.html`.
9. **바이너리** — `gossh_os8` 만 다시 빌드(Go 1.26.5, 정적). `gossh_os6` 은 그대로.

## 검증 목록
| 항목 | 방법 |
|---|---|
| 값 해석 | `TestParseJumpSpec`, 랩에서 빈 값·`a@`·포트 99999·`-Jc 0` 은 종료코드 1 |
| 직접 성공이면 점프 안 씀 | `TestJumpDirectSuccessNoJump`, 랩 a(닿지 않는 점프 주소를 줘도 안내 없음, 요약에 점프 경유 줄 없음) |
| 직접 실패 → 점프 성공 | `TestJumpDirectFailJumpSuccess`(점프 접속 1회), `TestJumpDNSFailViaJump`, 랩 b(요약 `점프 경유 성공 : 2 대`) |
| 포워딩 거부 | `TestJumpForwardDenied`, 랩 c(`AllowTcpForwarding no` sshd, 안내 한 줄, 다른 호스트 정상) |
| 점프 접속 실패 기억 | `TestJumpConnectFailRemembered`, 랩 d(닫힌 포트·틀린 계정 → 안내 한 줄) |
| `-Jc` 제한 | `TestJumpConcurrencyLimit`, 랩 e(`-Jc 2` 6대 `sleep 3` → 대상 측 연결 최대 2) |
| 응답 없는 대상·점프 | `TestJumpBlackholeTimeout`(`-t 1` 안에 끝남) |
| 인증 실패 재시도 안 함 | `TestJumpAuthFailNotRetried`, 랩 b3 |
| 다른 옵션 | 랩 f: `-sv`, `-lu`, `-rpm`, `-limit`, `-i`(pty, 안내 확인) |
| `-J` 없이 그대로 | `TestNoJumpErrorsUnchanged`, 랩 g: `-w`·`-b`·`-script` 를 이전 바이너리와 표준출력·표준에러·종료코드·결과 파일 비교(소요시간 값만 가림) |
| 도움말 | 랩 h: `gossh -h -J`, `gossh -h -Jc`, `gossh -h` |
| 정적 검사 | `go vet`, `go test`, `go test -race` |
