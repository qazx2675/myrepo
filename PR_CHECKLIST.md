# PR_CHECKLIST
chkscan 변경 시 커밋·푸시 전에 확인하세요.
- [ ] `chkscan_os8` 을 재빌드해 함께 커밋했다 (`bash build.sh`, 바이너리를 .gitignore 로 제외하지 않음, vendor/ 없음)
- [ ] `gofmt -l .` 출력 없음, `go vet ./...` 경고 없음
- [ ] `go test ./...` 통과 (`-race` 는 시간 제한 시험이 느려져 쓰지 않는다)
- [ ] `demo/` 로 `-list`·`-result demo/result.txt` 를 직접 실행해 결과를 확인했다 (`사용법.txt` 참고)
- [ ] 분석 규칙을 바꿨다면 가상 스크립트 시험을 추가했다 (실제 스크립트·사내 값은 저장소에 넣지 않는다)
- [ ] `bash -n chkscan.sh build.sh` 와 `shellcheck chkscan.sh build.sh demo/run.sh` 통과, 모든 텍스트 파일이 LF 줄바꿈이다
- [ ] `chkscan.sh`·`build.sh`·`chkscan_os8` 의 git 모드가 100755 이다 (`git ls-tree HEAD`)
- [ ] 체크 스크립트·`run.sh`·`run.txt` 를 실행하거나 바꾸는 코드를 넣지 않았다
- [ ] 저장소가 공개다: IP·호스트명·계정·메일·비밀번호·내부 경로가 어느 파일에도 없다
- [ ] README 의 키·옵션·한계가 코드와 일치한다
- [ ] CHANGELOG.md 에 변경 내용을 적었다
