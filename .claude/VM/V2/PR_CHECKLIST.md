# PR_CHECKLIST.md

V2(VMsetup + vm-param-check + SPEC_DIR)를 배포하거나 수정하기 전 확인 목록입니다.

## 빌드 / 정적 분석

- [ ] 소스를 고쳤으면 실행파일을 다시 빌드해 함께 커밋 (vendor 만 사용, `GOPROXY=off`). 빌드 예: `cd <도구 폴더> && ln -sfn ../../govendor/govmomi-0.55.1-standard vendor && CGO_ENABLED=0 GOFLAGS=-mod=vendor go build -trimpath -ldflags "-s -w" -o <도구> .` — `license_assign` 은 자체 `vendor/`, `vm-param-check` 는 `govmomi-0.39.0`. 실행 권한(100755) 확인
- [ ] `gofmt -l` 출력 없음 (변경한 Go 파일)
- [ ] `go vet -mod=vendor ./...` 통과
- [ ] 테스트 통과 — `vm-param-check`: `go test -mod=vendor ./...`, `nic_assign-source`: `go test -mod=vendor .`
- [ ] `bash -n VMsetup/vm_setup.sh`, `bash -n VMsetup/vswitch_pgname.sh` 통과
- [ ] 의존성을 추가/변경했다면 `govendor/`를 갱신하고 사용하는 모든 도구를 다시 빌드

## 동작 검증 (최소 1개 시나리오)

- [ ] vcsim으로 **수정 전/후 결과 비교**: 같은 인벤토리에서 ev01~ev03 VM 설정 덤프 차이 0건 (기존 동작 불변)
- [ ] ev 규칙: ev01 필수, 번호 누락(ev02 없이 ev03)은 에러, 값 없는 ev는 만들지 않음
- [ ] `vm_setup.sh` 시나리오(자동 할당 / 수동 선택 / vim 입력) — `검증/vmsetup_test.sh`
- [ ] 데이터센터 2개 이상 + 폴더 여러 단계에서 동작 (`검증/scenarios.sh`)
- [ ] 실제 vCenter(home-test)에서 최소 1회 — 특히 **전원 켜진 VM의 "연결됨" 체크**(vcsim으로 재현 불가)
- [ ] 재실행 시 멱등 (`nic_assign`은 "이미 적용됨", `vm_create`는 기존 VM 스킵)

## 문서 / 기록

- [ ] `VMsetup/CHANGELOG.md` 또는 `vm-param-check-usability-improvement/CHANGELOG.md` 항목 추가 (날짜, 영향 범위, 검증)
- [ ] README.md 관련 표/설명 갱신 필요 여부 확인 (옵션 표, 사용 순서, 알려진 한계)
- [ ] 동작이 바뀌는 곳(예: 값 없는 ev는 만들지 않음)은 CHANGELOG에 "동작 변경"으로 명시
- [ ] 흐름이 바뀌면 해당 흐름도 SVG(`workflow.svg` 4종, `docs/svg/*.svg`)의 단계와 맨 아래 "코드:" 줄도 함께 고침 (`docs/svg/README.md` "고칠 때")
- [ ] 작업기록을 `.claude/VM-10대-확장-및-SPEC_DIR-공유/`(또는 새 작업 폴더)에 남김

## 저장소

- [ ] 사용자 파일(`VMsetup/vswitch_*.txt`, 실제 스펙 폴더, `<user>.txt`, `run_*/`)과 빌드 산출 실행파일이 커밋에 없다
- [ ] `master`의 `.claude/VM/V2` 변경을 `V2` 브랜치에도 반영했다 (`git subtree split --prefix=.claude/VM/V2 -b V2` 후 push)
- [ ] 배포 시점에 태그를 남겼다: `git tag -a v2.x.y -m "<변경 요약> (CHANGELOG YYYY-MM-DD 항목)"`
