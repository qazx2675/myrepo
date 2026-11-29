# goscp 개발 계획서 (PLAN)

## 1. 목적
- `gossh`와 동일한 SSH 인증/호스트 범위 확장/진행률/결과파일 규칙을 따르면서, 다수 서버 병렬 파일·디렉토리 배포(`-w <hostfile>`)와 표준 `scp` 호환 단일 고속 배포(`goscp file host:/path`)를 모두 지원하는 Go 기반 정적 바이너리 도구를 제작한다.

## 2. 핵심 요구사항
1. **Go 언어 정적 바이너리 (`goscp`)**: OS8 이상(Rocky 8~10 / RHEL 8+) 대상 `CGO_ENABLED=0` 단일 바이너리 제공.
2. **`gossh` 인증·결과파일 규칙 계승**:
   - SSH 개인키(`-i` 또는 `~/.ssh/id_ed25519` → `id_ecdsa` → `id_rsa`) 최우선 시도 후 `-p` / `-askpass` 비밀번호(`password` + `keyboard-interactive`) 폴백.
   - 키 인증 실패 호스트 발견 시 터미널에서 비밀번호 입력으로 즉시 재전송 구제.
   - 결과 파일: `<hostfile>_res_off`, `<hostfile>_res_refsed`, `<hostfile>_res_fail`, `<hostfile>_res_cancel`, `<hostfile>_os_install`, `<hostfile>_nosvrauto`.
3. **표준 `scp` 호환 모드**: `-w` 없이 `goscp [옵션] <로컬...> [user@]host:<원격경로>` 문법 지원(메모리 버퍼 스트리밍으로 빠른 단일 전송).
4. **안전장치 8종**:
   - 용량별 동시성(`-c`) 자동 상한 (`<1MB: 200`, `1~50MB: 50`, `50~500MB: 10`, `500MB+: 3`, `-cf` 우회).
   - 임시 파일(`.goscp.*.tmp`) 수신·해시 선검증 후 원자적 교체(`mv -f`).
   - 기존 파일 존재 시 자동 `.bak` 백업(`-no-bak`으로 생략 가능).
   - 원격 디스크 여유 공간(`df -Pk`) 사전 점검.
   - 공유 스토리지(`/user/`, `nfs`, `autofs`, `lustre`, `gpfs`, `cifs`, `smb3`) 다중 쓰기 차단.
   - 치명 시스템 경로(`/`, `/etc/passwd`, `/boot/*` 등) 차단 및 `-dnlgjawkrdjqghkrdls` 호스트 재입력 대조 승인.
   - 0바이트 빈 파일 기본 차단(`-allow-empty`로 허용).
   - 원격 상위 디렉토리 부재 시 오생성 차단 후, 작업 말미에 디렉토리 생성(`mkdir -p`) 및 재전송 여부(`y/N`) 대화형 확인(`-mkdir` 시 즉시 생성).
5. **도착 경로 및 무결성 3중 검증**:
   - 최종 목적지 경로 존재·파일 타입 확인 + 바이트 크기 일치 + SHA-256 해시 일치를 확인한 뒤 완료 처리.
