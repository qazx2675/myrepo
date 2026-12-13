# PR_CHECKLIST

toolhub 변경 시 커밋·푸시 전에 확인하세요. 빌드와 시험은 랩에서 합니다(.58 빌드, .60 시험).

## 빌드·정적 검사

- [ ] `toolhub_os8` 을 재빌드해 함께 커밋했다 (`bash build.sh`, 바이너리를 .gitignore 로 제외하지 않음, `vendor/` 없음)
- [ ] `go build ./...` 성공 (`-mod=vendor` 플래그 없음. 외부 모듈이 없으므로 `go.mod` 에 `require` 가 없다)
- [ ] `go vet ./...` 경고 없음
- [ ] `gofmt -l .` 출력 없음
- [ ] `go test ./...` 통과 (`testdata/` 를 바꿨다면 의도한 변경인지 확인)
- [ ] `go.mod` 가 `go 1.20` 이고 더 새로운 문법·표준 라이브러리 API 를 쓰지 않았다
- [ ] 표준 라이브러리만 사용했다 (새 모듈을 추가하지 않음)
- [ ] `bash -n mn.sh install.sh build.sh profile.d/mn.sh test/*.sh` 통과, 모든 텍스트 파일이 LF 줄바꿈이다

## 동작 확인

- [ ] `bash test/parity.sh test/oldmn/mn ./toolhub_os8 <dir.conf...>` 전부 PASS — 예전 `mn` 과 `mnc` 의 출력·종료 코드·cd 파일이 같다 (허용된 차이는 안내 줄 `mn <번호>` → `mnc <번호>` 뿐)
- [ ] `bash test/install_test.sh` 전부 PASS (설치, 재설치 때 `backup-orig/` 유지, `--uninstall` 복원)
- [ ] `python3 test/pty_smoke.py` 전부 PASS (한글 F2 조합·Backspace, `MN_HANGUL_KEY=ctrl-g`, 추천작업 질문 검색 포함)
- [ ] `recommend.default.conf` 를 바꿨다면 `go test` 의 `TestCatalog*`(명령의 모든 옵션에 `O` 설명, 도구마다 작업 2개 이상, 예시 질문 상위 3 안에 gossh -b) 통과, 바이너리 재빌드
- [ ] 질문 검색을 못 찾는 문제를 고칠 때 시험 질문 문장을 그대로 `K` 에 넣지 않고 일반 낱말을 더했다
- [ ] `bash demo/make_bundle.sh` 로 묶음을 만들어 .60 에 배포한 뒤 `.60` 에서 `bash /tmp/test.sh auto` 가 **전부 PASS** (동등성, csh/tcsh/bash 폴더 이동, PTY 키보드·마우스, 터미널 복원, `mnc -r gossh 1`)
- [ ] 같은 실행의 **속도 항목이 모두 PASS** — 시작 ≤ 100 ms, 키·클릭 p95 ≤ 16 ms / 최대 ≤ 50 ms, Esc ≤ 50 ms, 버스트 200회 후 50 ms 이내, 창 안 ↓ ≤ 2 KB, 스크롤되는 ↓ ≤ 6 KB(120x50), 10초 유휴 0 바이트·CPU ≤ 1 %, 벤치마크 1000행 ≤ 1 ms, 한글 입력(목록 검색·질문 검색) p95 ≤ 5 ms / 최대 ≤ 16 ms. 한 줄이라도 FAIL 이면 완료가 아니다
- [ ] 변경한 동작을 `bash /tmp/test.sh`(그리고 필요하면 `big`)로 직접 실행해 확인했다 (키보드만으로 모든 동작이 되는지 포함)
- [ ] 종료 경로(정상, Ctrl+C, SIGTERM)에서 터미널이 복원된다 (`ESC[?1006l ESC[?1000l ESC[?1049l`)

## 설계 규칙을 어기지 않았다

- [ ] `dir.conf` 를 바꾸지 않는다 (읽기 전용). 기존 `dir.conf` 를 고쳐야 읽히는 변경이 아니다
- [ ] 추천 명령을 실행하지 않는다 (출력만)
- [ ] `~/.mn_cd` 에 쓰는 경로 검사(큰따옴표, 백틱, 달러, 역슬래시, 줄바꿈 거부)를 약하게 만들지 않았다
- [ ] 입력이 없을 때 타이머·폴링이 늘지 않았다 (Esc 25 ms 타이머만 허용)
- [ ] `install.sh` 가 `backup-orig/` 를 처음 설치 때만 만들고, 다시 설치할 때 건드리지 않는다
- [ ] 사용 기록(`mn_stats.log`)은 바이너리가 만들지 않고(없으면 기록 안 함) 사용자 이름을 남기지 않는다. 통합 시험(check7)과 데모(`bash /tmp/test.sh`)는 `MN_STATS` 를 임시·데모 경로로 둔다

## 문서

- [ ] CHANGELOG.md 에 변경 내용을 적었다
- [ ] README 의 명령 표, 키·마우스 표, 설정 형식, 파일 표가 코드와 일치한다 (`mnc -h` 출력과 대조)
- [ ] 파일을 더하거나 없앴다면 ARCHITECTURE.md 의 파일별 역할 표를 고쳤다
- [ ] **되돌리는 방법이 아직 유효하다**: `install.sh --uninstall`, `backup-orig/` 위치·모양, 데모의 `bash /tmp/test.sh clean` 설명이 README·`사용법.txt`·설치 메시지에서 서로 같다
- [ ] `사용법.txt` 의 0 단계(대상 서버에 코드 가져오기)와 `cd` 경로가 실제 동기화된 체크아웃에서 동작한다

## 올리기

- [ ] push 전에 커밋 해시 변수가 비어 있지 않은지 확인했다 (빈 ref 는 원격 브랜치를 삭제한다). force push 하지 않았다
- [ ] 버전 태그를 달았다면 CHANGELOG 항목과 연결했다 (`git tag -a vX.Y.Z -m "... (CHANGELOG YYYY-MM-DD 항목)"`)
