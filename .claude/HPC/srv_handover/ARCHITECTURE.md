# ARCHITECTURE

srv_handover 의 구조입니다. 무엇을 바꾸려면 어느 파일을 보면 되는지 찾는 용도입니다.

## 1. 구성 요소와 흐름

```
사용자 A, B, ... (같은 서버, root)        cron (08:00 14:00 16:30 KST)
  │ ./srv_handover_os8                      │ srv_handover_os8 check
  ▼                                         ▼
srv_handover_os8 (TUI)                    srv_handover_os8 (check)
  │            \                            /
  │             └──── 점검 잠금(flock) ─────┘
  │                        │
  │                        ▼
  │                gossh -w hosts -t 10 [-J jump] [-u user] '...lscpu...'
  ▼                        │
servers.txt (읽기 전용)    ▼
data/state.json  ◄── state.lock + 임시 파일 + rename (직전 백업 .bak)
data/locks/edit-<host>.lock   data/locks/check.lock
data/check.log   out/
```

핵심 규칙:

1. 목록 파일(`servers.txt`)은 읽기만 합니다.
2. `state.json` 쓰기는 `state.lock` 을 잡고 → 다시 읽고 → 바뀐 것만 적용 → 임시 파일 → rename. 다른 사람의 변경을 덮어쓰지 않습니다.
3. 점검 결과는 새로 읽은 상태에 접속·HT 값만 적용합니다.
4. 실패(gossh 실행 실패, 손상된 `state.json`, `.bak` 만 있는 상태)에서는 상태를 바꾸지 않습니다. 점프 서버 접속 불가·시간 초과는 일부 미확인이며, 결과 없는 서버의 상태를 바꾸지 않습니다.
5. 서버 상태(`Status`)는 저장하지 않고 목록·기록·오늘 날짜로 계산합니다.

## 2. 소스 파일

| 파일 (`src/`) | 책임 |
|---|---|
| `main.go` | 명령 해석(`check`, `cron`, `-v`, `-h`), 버전 |
| `config.go` | `srv_handover.conf` 읽기, 경로 |
| `list.go` | 목록 해석·검증, 정렬 |
| `model.go` | 상태 계산, 화면 자료(`Snapshot`), 일자별·추이 집계 |
| `store.go` | `state.json` 읽기·원자적 저장, 목록 반영, 일별 장애 수 |
| `lock.go` | 사용자 식별, 점검 잠금·서버별 수정 잠금 |
| `engine.go` | 파일 변경 감지(`Refresh`), 공용 진입점 |
| `ops.go` | 메모, 엔지니어 확인, 이관 기록·취소 |
| `check.go` | gossh 실행·결과 해석, 점검, HT 조사 |
| `checklog.go` | `check.log`, 누락 점검 판정 |
| `texts.go` | 확인 요청·가동 요청·EDM 문구, `out/` 저장 |
| `cron.go` | crontab 백업·등록·해제 |
| `tui.go` | 실행·이벤트 루프·복사 화면 |
| `tui_keys.go` | 키와 작업 흐름 |
| `tui_mouse.go` | 마우스 (누를 자리는 `tui_panels.go` 가 그릴 때 등록) |
| `tui_dialog.go` | 입력칸·대화 화면 |
| `tui_draw.go` | 글자판·색, 최소 크기(120×30, 시안 높이 42) |
| `tui_panels.go` | 화면의 각 칸 |

## 3. 여러 사용자

- 각 화면은 1초마다 `state.json`·목록·잠금·`check.log` 의 수정 시각을 보고 바뀐 것만 다시 읽습니다. 바뀐 것이 있을 때만 다시 그립니다.
- 잠금은 `flock` 입니다. 프로세스가 끝나면 커널이 풉니다. 잠금 파일에는 사용자 정보(JSON)를 적고, 파일은 지우지 않습니다.
- 수정 잠금은 서버 여러 대를 "모두 잠그거나 하나도 잠그지 않음" 방식입니다.
- 점검 잠금은 하나입니다. 점검·HT 조사·확인 요청 문구가 함께 씁니다.

## 4. 점검

1. 대상 결정: `Host.target` (서비스일자 전·당일 전체, 지난 일자는 HW장애만).
2. `data/tmp/run-*` 임시 폴더에서 gossh 실행(그 폴더에 결과 파일이 생기고 끝나면 지웁니다).
3. 출력 `host: 내용` 중 표식 `__SH_OK__` 가 있는 서버만 접속 성공. `Thread(s) per core` 가 1 보다 크면 HT `ON`.
4. 시간 제한이면 프로세스 그룹을 종료하고, 결과 없는 서버는 이전 상태를 유지합니다.
5. 새로 읽은 상태에 적용하고 `check.log` 에 1줄을 씁니다.

## 5. 저장 데이터

- `state.json`: `version`, `rows`(마지막 정상 목록), `hosts`(확인·인시던트·이관 일자·메모·접속·HT·이력), `log`(작업 이력, 최대 500), `daily`(서비스일자별 HW장애 수, 60일), `lastCheck`.
- 서버 이력은 서버마다 최대 50줄입니다.

## 6. 성능 목표

서버 500대, 화면 5개에서: 유휴 CPU 1% 미만, 메모리(RSS) 50MB 미만(10분 뒤 증가 없음), 키 반응 100ms 미만, 점검 중에도 키가 막히지 않음.
