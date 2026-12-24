# auth_info 계획서 (account_result.tsv 확인용 TUI)

## 확정 사양
- 실행: `./auth_info -w <결과.tsv>`. `-w` 생략 시 최신 `results/*/account_result.tsv` (현재 폴더, 바이너리 폴더, 바이너리 상위 폴더 순).
- 산출물: RHEL8(os8) 정적 바이너리 `bin/auth_info` 하나. 다른 파일 없이 복사만 해서 실행. 원본 tsv 는 읽기만 함.
- 화면: docs/auth_info_mockup.html 과 같음. 왼쪽 상태별 목록(0건 숨김), 오른쪽 그 상태의 행.
- 분류: 1 문제 전체, 2 접속불가, 3 로그인 거부, 4 작업 실패(모르는 상태 포함), 5 미실행 대상, 6 정상, 0 전체. 첫 화면은 문제 전체.
- 행 단위: 파일 그대로 (user1/user2 는 2행). 머리에 행 수와 서버 수 표시.
- 검색 `/`: 모든 열, 대소문자 무시. 상세 `Enter`.
- 저장: `s` 현재 목록 1개 파일, `S` 상태별 파일(auth_info_out/). 열은 hostname, ip, result, detail (탭 구분, 0600).

## 단계
1. `cmd/auth_info` 작성: 읽기·분류·검색·저장, 표준 라이브러리 TUI, 단위 테스트. → 확인: `go test ./cmd/auth_info`, `go vet`
2. 랩(.58) 빌드와 실제 터미널(pty) 시험: 키 전체, `-w` 생략, 바이너리만 다른 폴더로 옮겨 실행. → 확인: 화면 출력과 저장 파일 내용
3. `build.sh` 에 auth_info 빌드 추가, README·CHANGELOG·ARCHITECTURE·사용법.txt 갱신, 커밋·push(bios-collect). → 확인: 원격 해시 일치

## 하지 않는 것
biostool 본체 변경, os6 빌드, vendor 폴더, 서버 접속·설정 변경.
