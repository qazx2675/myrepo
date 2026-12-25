# goscp 아키텍처 (ARCHITECTURE)

```
goscp/
├── main.go          # CLI 플래그 파싱, 병렬/단일 모드 분기, 구제 프롬프트, 요약·결과파일 저장
├── hosts.go         # pdsh/clush 호스트 범위 확장·압축, 호스트 파일 파서, 단일 scp 대상 파서
├── jobs.go          # 세 칸 목록(서버 파일 목적지) 읽기·검사, 보내기 전 표, 가로 목록 세로 정렬
├── auth.go          # SSH 키 최우선 + 비밀번호 폴백, 구형 암호 호환, 순수 Go DNS 재시도, 다이얼러
├── jump.go          # -J 점프 서버 경유 접속 (공유 SSH 연결 위 TCP 포워딩)
├── guard.go         # 용량별 동시성 자동 상한
├── transfer.go      # 로컬 매니페스트(SHA-256 1회 계산/메모리 캐시), preflight, 원자적 전송, 3중 검증
├── progress.go      # 터미널 진행률 고정줄, -m 행리스트, -b 묶음 출력, Ctrl+C 인터럽트 제어
├── helpexample.go   # goscp -h <옵션> 도움말 및 실제 출력 예시 (helpexample_test.go 검증)
├── term_linux.go    # Linux 터미널 raw/cbreak/비밀번호 에코 제어
├── term_other.go    # 비-Linux 빌드용 대체 구현
├── goscp_test.go    # 내장 다중 SSH 서버 기반 E2E 및 안전장치 자동화 테스트
├── jobs_test.go     # 세 칸 목록·세로 정렬·호스트 요약 왕복 시험
├── jump_test.go     # -J 값 검사·경유 전송·점프 서버 실패 분류 시험
├── setup.sh         # OS8+ 정적 바이너리 빌드 스크립트
├── update.sh        # 대상 서버 배포 스크립트
└── goscp            # OS8+ 사전 정적 빌드 바이너리
```
