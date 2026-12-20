# BUNDLE.md — 번들 도구

`dist/gosh/bin/` 에 함께 넣은 도구입니다. 모두 myrepo 의 다른 브랜치에 커밋된 RHEL 8(os8) 빌드를 그대로 복사했습니다.
`PATH="$PATH:<GOSH_HOME>/bin"` 순서라 서버에 같은 이름의 도구가 설치돼 있으면 그쪽을 먼저 씁니다.

| 파일 | 원본 | 원본 브랜치 / 커밋 | 비고 |
|---|---|---|---|
| bin/gossh | `gossh_os8` | gossh-standalone / 8b70242 (2026-12-10) | 병렬 SSH (pdsh 방식) |
| bin/goscp | `goscp` | goscp-standalone / 599bb58 (2026-12-08) | 병렬 SCP, 3-way SHA-256 검증 |
| bin/toolhub | `toolhub_os8` | toolhub / 56246bc (2026-12-17) | mn/mnc 디렉터리 점프 TUI |
| bin/mn, bin/mnc | share/bin/mn | 이 브랜치 | toolhub 래퍼. 고른 폴더를 /tmp/gosh_cd_<uid>_<pid> 에 적고 gosh 가 cd |
| etc/recommend.conf.sample | `recommend.conf.sample` | toolhub / 56246bc | toolhub 추천 작업 예시 |
| etc/dir.conf.sample | share/etc/dir.conf.sample | 이 브랜치 | mn 경로 목록 예시. `dir.conf` 로 복사하면 mn 과 F2 아래쪽에 나옴 |

- mn 디렉터리 목록은 `<GOSH_HOME>/etc/dir.conf` 에 두면 읽습니다 (형식은 toolhub 의 dir.conf.sample).
- 새 버전으로 바꾸려면 원본 브랜치의 바이너리를 `dist/gosh/bin/` 에 덮어쓰고 이 표를 고친 뒤 커밋하십시오.
