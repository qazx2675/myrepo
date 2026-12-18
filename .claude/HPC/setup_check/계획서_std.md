# 계획서_std — 설정체크 X 여도 부하테스트 진행 + 호스트별 정상값(-std) 비교

작성 2026-12-17. 인터뷰 결과를 반영한 작업 계획.

## 0. 인터뷰로 정한 것
| 항목 | 결정 |
|---|---|
| 부하 진행 범위 | 설정체크 **X 만** 부하(CPU·stress-ng)로 넘어감. 결과없음(접속안됨·ssh거부·OS설치중·svrauto없음·체크경로없음·결과없음)과 OS_CHECK_SH 가 있는데 '-' 는 지금처럼 막힘 |
| 설정수정 단계 | 지금과 같음(대상·횟수·질문 그대로). 설정수정이 끝난 뒤 X 가 남아도 부하로 감 |
| 정상값 옵션 | `-std <파일>` |
| 파일 양식 | 한 줄에 `hostname 커널버전 ON|OFF` (공백 구분, 빈 줄·# 줄 무시) |
| 불일치 처리 | **비고에 기록만** (진행·판정에 영향 없음, 색 표시 없음) |
| -std 없이 -run | 안내 문구 + y/n. y → 그 자리에서 경로 입력(잘못되면 다시 묻고, 빈 입력은 없이 진행), n → 없이 진행 |

## 1. 설정체크 X → 부하 진행
- 새 판정 함수 `loadOK(c) = checkOK(c) || c == "X"` 를 둔다.
- loadOK 를 쓰는 곳: `cpuTargets`, `xCandidates`, `stressTargets`, `autoQueueable`.
- checkOK 를 그대로 두는 곳: `fixTargets`, `notOK(판정·설정수정)`, `finish()` 의 bad 집계, `counts()`. → 최종 "3열 O" 기준과 설정수정 단계는 바뀌지 않는다.
- 일반 -run: 단계가 판정 → 설정수정 → 부하 순서라 추가 게이트가 필요 없다. 설정수정 단계 질문에서 c(계속)를 고르면 X 호스트도 부하 대상이 된다. x(제외)를 고르면 그 호스트는 부하에서도 빠진다(지금과 같은 의미).
- -auto 함정 1(포기 → 부하 빠짐): `judge()` 가 설정수정 3회 뒤 O 가 아니면 `GaveUp="설정수정"` 을 걸어 active() 에서 빠진다.
  - Check=="X" 면 GaveUp 을 걸지 않고 `AutoErr="설정체크 X(설정수정 3회)"` 만 남긴다. 설정수정은 `autoFixPending`(FixTries<3)로 이미 멈춘다.
  - 결과없음·'-' 는 지금처럼 포기.
  - 옛 상태에서 `GaveUp=="설정수정" && Check=="X"` 인 호스트는 judge() 에서 포기를 풀되 FixTries 는 유지(다시 설정수정하지 않음).
- -auto 함정 2(순서): X 호스트가 아직 `autoFixPending` 에 있으면 CPU 대기열에 넣지 않는다(CPU 테스트 중에 config_check -auto 가 돌지 않게). 설정수정 3회를 다 쓴 뒤에만 대기열로.
- 영향: X 호스트는 결과 요약에서 "포기" 대신 "남음" 으로 세어진다(3열 O 가 아니므로).

## 2. -std <파일>
- 파싱(`parseStdFile`): 필드 3개, H/T 는 ON/OFF(대소문자 무시). 틀린 줄·같은 호스트 중복이면 줄 번호와 함께 오류 → 워커를 띄우기 전에 종료코드 2.
- 경로는 절대경로로 바꿔 `state.json` 에 저장(`std_file`). 워커 재기동·이어서 진행·다시 붙기에서도 유지. `w.reload` 때 다시 읽는다(읽기 실패면 worker.log 경고, 비교 생략).
- 비교(`stdNote`): 상태가 완료인 호스트만, 파일에 있는 호스트만.
  - 커널이 다르면 `정상값 불일치(커널 기대 A 실제 B)`, H/T 가 다르면 `… H/T 기대 ON 실제 OFF`. 둘 다면 한 괄호에 `, ` 로.
  - 실제 값이 '-'(못 얻음)면 `정상값 확인불가(커널)` 처럼 적는다.
  - 문구에 `|` 를 넣지 않는다(result.txt 8열 유지).
- 기록 위치: -run 은 `apply()` 에서 `joinNote(장애목록, CheckNote, stdNote)`. 판정만(-run 아님) 모드도 `-std` 를 받아 비고에 같은 문구를 붙인다(묻지는 않음).
- 질문(run.go `runEntry`):
  - **새 작업을 시작할 때만** 묻는다(상태 폴더 없음 또는 -new).
  - 묻지 않는 경우: 살아 있는 워커에 다시 붙기, 이미 상태에 std_file 이 있음, -std 를 줌, tty 가 아님(경고 한 줄 후 없이 진행).
  - -auto 도 같은 질문을 한다(질문은 워커 시작 전 터미널에서 하므로 자동 진행과 충돌 없음).
  - 문구: `정상값 파일(-std)이 지정되지 않았습니다. 'new_setup -run -std <파일> ...' 로 지정해서 실행하는 것을 권장합니다.\n지금 정상값 파일을 지정할까요? [y/n]`
- 이미 있는 작업에 새 `-std` 를 주면 상태의 std_file 을 그 값으로 바꾸고 재판정 요청(rejudge.req)을 쓴다.

## 3. 영향 점검(사용자 요청)
- 코드: worker.go(대상 함수), auto.go(judge 포기·대기열 게이트, 머리 주석 ②), state.go(std_file), run.go(질문·플래그 전달), main.go(플래그·사용법·판정만 모드 비고), doctor_host.go(도움말).
- 문구: README(열 설명·판정 규칙·3.5·옵션·키 표), ARCHITECTURE.md, 계획서_auto.md ②, auto_flow.svg(② 포기 문구), new_setup.sh 사용법 주석.
- 결과 요약: X 호스트가 포기→남음으로 이동(counts/countsText, 리포트 숫자).
- 테스트: X 호스트는 부하 대상이 아니라고 기대하던 worker/auto 테스트, run_tests.sh·run_flow_tests.sh 기대값.
- 래퍼: setup.sh·test.sh 는 tty 가 아니면 질문 없이 진행하므로 멈추지 않음(test.sh 데모는 tty 라 질문이 뜸 → 데모 인자에 -std 를 넣을지 확인).
- setup-check 브랜치 사본(올릴 때 같이 반영).
- 운영 위험: 설정이 틀린(X) 장비에 부하를 거는 것이므로 결과 해석 시 비고·설정체크 열을 함께 볼 것.

## 4. 단계(jev-plan-router 로 실행)
1. worker.go/auto.go: loadOK 도입, -auto 포기·대기열 게이트, 옛 상태 포기 풀기 + 테스트(함정 2개는 기능을 끄면 실패하는지 확인)
2. -std 파싱·비교·state 저장·reload + 단위 테스트
3. run.go 질문(y/n·경로 입력·tty 아님) + main.go 플래그·판정만 모드 + 테스트
4. 문서(README·ARCHITECTURE·계획서_auto·auto_flow.svg·도움말·new_setup.sh)
5. .58 에서 gofmt·vet·go test·run_tests·run_flow_tests·run_setup_tests, bin/new_setup 다시 빌드
6. 영향 점검 결과 정리·보고(브랜치 업로드는 따로 제안)

## 5. 완료 조건
- 설정체크 X 호스트가 설정수정 뒤 CPU·stress-ng 를 실행한다(-run, -auto 모두). 결과없음·'-' 는 여전히 막힌다.
- -auto 에서 X 호스트는 설정수정 3회가 끝나기 전에는 CPU 대기열에 들어가지 않는다.
- -std 파일의 커널·H/T 불일치가 비고(TUI·result.txt·판정만 출력)에 기록되고, result.txt 는 8열을 유지한다.
- -std 없이 새 -run 시작 시 안내+y/n, tty 아니면 경고 후 진행, 다시 붙기는 묻지 않는다.
- 모든 테스트 스위트 통과.
