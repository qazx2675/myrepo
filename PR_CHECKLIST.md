# PR_CHECKLIST

cmdpick 변경 시 커밋·푸시 전에 확인하세요. 빌드와 시험은 랩(Rocky 8)에서 합니다. Windows 에서는 Go 를 실행하지 않습니다.

## 빌드·정적 검사

- [ ] `cmdpick_os8` 을 재빌드해 함께 커밋했다 (`bash build.sh`, `vendor/` 없음, 바이너리를 `.gitignore` 로 제외하지 않음)
- [ ] 빌드한 호스트와 저장소의 `cmdpick_os8` 의 `sha256sum` 이 같다
- [ ] `go vet ./...` 경고 없음, `gofmt -l .` 출력 없음
- [ ] `go test ./...` 통과 (`bash build.sh --test`)
- [ ] `go.mod` 가 `go 1.20` 이고 더 새로운 문법·표준 라이브러리 API 를 쓰지 않았다. 외부 모듈 없음
- [ ] `bash -n build.sh cmdpick.sh install.sh demo/test.sh` 통과, 모든 텍스트 파일이 LF 줄바꿈이다

## 동작 확인

- [ ] `python3 test/e2e.py ./cmdpick_os8 [gosh]` 전부 통과 (tcsh 의 TIOCSTI, gosh 의 입력줄 넣기)
- [ ] 설치한 래퍼로도 같은 시험을 통과했다 (`PREFIX=/임시 bash install.sh` 후 `python3 test/e2e.py /임시/bin/cmdpick`)
- [ ] `bash demo/test.sh --check` 전부 PASS, 끝난 뒤 `/tmp/cmdpick-demo.*` 가 남지 않았다
- [ ] 마우스로 끌기와 키보드 선택 모두 직접 해 봤다 (`dragtest/dragtest_os8` 로 터미널이 끌기를 보내는지 확인)
- [ ] 종료 경로(정상, `Ctrl+C`, SIGTERM)에서 터미널이 복원된다
- [ ] 후보를 바꿨다면 `df -h`, `ip a`, `ps -ef`, `nslookup`(DNS 서버 주소가 섞인 출력) 의 계획서 시험 사례가 통과한다

## 설계 규칙을 어기지 않았다

- [ ] 셸 따옴표는 `quote.go`/`quote_tcsh.go` 에서만 붙인다
- [ ] 위험한 명령 확인을 약하게 하지 않았다. `danger.go` 가 gossh 규칙과 어긋나지 않는다
- [ ] 후보 Enter 는 입력줄에 넣기만 하고 실행하지 않는다
- [ ] gosh 로 넘기는 파일은 0600·O_EXCL·O_NOFOLLOW 로 만든다
- [ ] toolhub, gossh 등 다른 도구의 파일을 바꾸지 않았다

## 설치·되돌리기

- [ ] `install.sh` 를 임시 `PREFIX` 에 두 번 설치해 보았다: 두 번째에 시각이 붙은 백업이 생기고, 끝에 바뀐 것·백업 위치·제거 명령이 출력된다
- [ ] `install.sh --uninstall` 이 설치한 파일만 지우고 백업(과 v0.1 기록 파일)을 남긴다
- [ ] root 가 아닌 사용자가 권한 없는 위치에 설치하면 아무것도 바꾸지 않고 이유를 알려 준다
- [ ] 공백이 든 `PREFIX` 에서도 설치·실행·제거가 된다
- [ ] 되돌리는 방법이 README 3 절, 설치 메시지와 아직 일치한다

## 문서

- [ ] CHANGELOG.md 에 변경 내용을 적었다
- [ ] README 의 키 표, 입력줄 모양, 한계가 코드와 일치한다 (`cmdpick -h` 와 화면의 키 안내 줄과 대조)
- [ ] 파일을 더하거나 없앴다면 ARCHITECTURE.md 의 파일 표를 고쳤다
- [ ] 문서와 예제에 실제 회사 이름, 계정, 비밀번호, 랩 IP 주소가 없다 (저장소가 공개다. `node01`, `10.0.0.x` 예시만)

- [ ] 후보에서 `R` 로 넣은 명령을 `gossh -w hosts` 와 `pdsh -w 서버` 앞에 붙여 실행하면 원격 결과가 터미널과 같다 (원격 셸이 csh 여도, 명령 앞뒤 따옴표를 자르는 예전 gossh 여도)

## 올리기

- [ ] push 전에 커밋 해시 변수가 비어 있지 않은지 확인했다 (빈 ref 는 원격 브랜치를 삭제한다). force push 하지 않았다
