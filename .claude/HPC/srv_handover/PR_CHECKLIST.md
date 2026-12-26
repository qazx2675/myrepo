# PR_CHECKLIST

srv_handover 변경 시 커밋·푸시 전에 확인하세요. 빌드와 시험은 랩에서 합니다.

## 빌드·정적 검사

- [ ] `bash build.sh` 로 `srv_handover_os8` 을 다시 빌드해 함께 커밋했다 (`vendor/` 없음)
- [ ] `cd src && go build ./... && go vet ./... && go test ./...` 통과
- [ ] `gofmt -l src` 출력 없음
- [ ] 직접 의존성은 `tcell` 뿐이다
- [ ] `bash -n build.sh` 통과, 텍스트 파일이 LF 줄바꿈이다
- [ ] 버전을 바꿨다면 `main.go`, `build.sh`, `CHANGELOG.md` 를 모두 바꿨다

## 동작 확인

- [ ] 가짜 gossh 로 `check`: 접속·접속 끊김·HT `ON`/`OFF`/`?`·시간 제한·gossh 실패(상태 유지)
- [ ] 점프 서버가 죽은 경우 `일부 미확인` 이고 결과 없는 서버의 상태가 그대로다
- [ ] 화면 두 개: 저장이 2초 안에 반영, `수정 중`·`점검 중` 표시와 거절
- [ ] `state.json` 손상, `state.json` 없이 `.bak` 만 있음: 덮어쓰지 않는다
- [ ] 서비스일자를 고르고 인시던트 입력: 그 일자 서버에만 저장, 대상 hostname 표시
- [ ] 목록 오류(열 수, EUC-KR, hostname 의 쉼표): 이전 목록 유지와 줄 번호 표시, 점검 중단(접속 없음·종료 코드 1·양식 안내)
- [ ] 120×30 미만 안내, 30~41줄에서 상자가 넘치지 않음, `b` 블록 문자, 8색 터미널에서 읽을 수 있다
- [ ] `cron install`/`remove` 가 다른 crontab 줄을 건드리지 않는다 (시험 계정에서)
- [ ] 서버 500대·화면 5개: 유휴 CPU < 1%, RSS < 50MB, 키 반응 < 100ms

## 문서

- [ ] 키·명령·설정이 바뀌면 `README.md`, `-h` 도움말, Confluence 문서를 함께 바꿨다
- [ ] 실제 hostname·IP·계정·회사 이름이 파일에 없다 (공개 저장소)
