# rhel-log-health-check

RHEL/Rocky 다중 호스트 **로그 이상 + 사용량** 점검 도구 (Go, 읽기 전용).

- `/var/log/messages`에서 **크리티컬 / OS / 하드웨어 / 파일시스템** 이상 패턴을 탐지
- 하드웨어 장애는 **dmesg와 교차확인**
- **재부팅** 감지 후 전후 로그 확인(깊이 설정 가능, 기본 최근 1회)
  - 현재 `messages` + 로테이션본 전체(`messages-YYYYMMDD`, `messages.1`, `.gz` 포함)를 검사
  - 한 번의 부팅에 찍히는 여러 마커 줄은 1회로 묶음
  - **`last -F reboot`(wtmp) 기록과 대조**해 "로그에 흔적 없는 재부팅"을 따로 표시
- **특정일** 로그 존재/이상 여부 검사(로테이션본 `messages-YYYYMMDD`, `messages.N`, `.gz` 포함)
- **sar**로 CPU/메모리 평균 사용률과 90% 이상 구간(연속 시 범위로 묶음) 출력
- 대상 호스트는 파일에 줄바꿈으로 입력, 사용자 제작 **gossh**로 병렬 접속(worker pool)

대상 서버를 변경하는 명령은 전혀 실행하지 않습니다. 원격에서는 `grep / sed / zcat / dmesg / sar / last`만 돌려 결과만 가져옵니다.

## 요구사항

- 빌드 머신: Go 1.21+ (표준 라이브러리만 사용 → **외부 모듈 없음, 인터넷 불필요**)
- 점검 서버: 대상 호스트로 명령을 보내는 `gossh`(또는 임의의 러너)
- 대상 호스트: `grep`, `sed`, `dmesg`, `sysstat`(sar) — 표준 RHEL/Rocky 기본 포함

## 폐쇄망 빌드

이 폴더를 통째로 가져가면 오프라인에서 바로 빌드됩니다.

```sh
cd rhel-log-health-check
go build -o rhel-health-check .
```

다른 아키텍처로 크로스컴파일:

```sh
GOOS=linux GOARCH=amd64 go build -o rhel-health-check .
```

의존성이 표준 라이브러리뿐이라 `GOFLAGS=-mod=mod`, 모듈 다운로드, 벤더링이 필요 없습니다.

## 설정

`config.example.json`을 복사해 환경에 맞게 수정합니다.

```sh
cp config.example.json config.json
```

- `runner`: 원격 실행 커맨드 템플릿. `{host}`=대상 호스트, `{cmd}`=실행할 셸 명령.
  - 기본: `["gossh","{host}","{cmd}"]` — **gossh 호출 형식이 다르면 이 줄만 바꾸면 됩니다.**
  - 예) 일반 ssh: `["ssh","-o","BatchMode=yes","{host}","{cmd}"]`
  - 전제: 러너는 `{cmd}`(여러 줄 셸 스크립트)를 원격 셸에서 실행하고 그 호스트의 stdout을 돌려줘야 합니다. 호스트별로 한 번씩 호출합니다.
- `messages_path`: 기본 `/var/log/messages`
- `sa_dir`: sar 파일 디렉터리, 기본 `/var/log/sa`
- `patterns`: 그룹명 → 정규식(ERE) 목록. 그룹명이 리포트 분류에 쓰입니다. 환경에서 자주 보는 하드웨어 키워드를 `hardware` 그룹에 추가하세요.
- `hardware_key`: dmesg와 교차확인할 그룹명(기본 `hardware`)
- `boot_markers`: 재부팅 식별 패턴(대소문자 무시). 기본값은 `kernel: [    0.000000] Linux version`처럼 printk 타임스탬프가 붙은 줄과 `rsyslogd: [origin ...] start` 줄까지 잡습니다.
  - **예전 config.json을 쓰고 있다면** 이 항목을 `config.example.json` 값으로 바꾸세요. 예전 기본값 그대로면 실행 시 새 기본값으로 자동 대체하고 알림을 띄웁니다.
- `last_cmd`: wtmp 재부팅 기록 명령. 기본 `last -F reboot`(연도·초 포함). 권한이 필요하면 `sudo last -F reboot`.

설정을 주지 않으면(`-config` 생략) 내장 기본값으로 동작합니다.

## 실행

```sh
# 기본: 최근 로그 이상 + 최근 재부팅 전후 + sar(최근 30일)
./rhel-health-check -hosts hosts.txt -config config.json

# 재부팅 전후 깊이 지정, 보관 로그 내 모든 재부팅 확인
./rhel-health-check -hosts hosts.txt -reboot-depth 500 -all-reboots

# 특정일 로그 점검
./rhel-health-check -hosts hosts.txt -date 2026-12-05

# sar 날짜 범위 지정, 임계값 85%
./rhel-health-check -hosts hosts.txt -from 2026-12-01 -to 2026-12-07 -threshold 85

# 사용량 생략(로그만)
./rhel-health-check -hosts hosts.txt -no-sar
```

리포트는 콘솔과 파일(`-out`, 기본 `health-report-<시각>.txt`)에 동시에 남습니다. 출력이 폐쇄망 밖으로 나갈 일이 없습니다.

### 플래그

| 플래그 | 기본값 | 설명 |
|---|---|---|
| `-hosts` | `hosts.txt` | 대상 호스트 목록(줄바꿈, `#` 주석) |
| `-config` | (내장 기본값) | 설정 JSON |
| `-date` | | 특정일 로그 검사 (YYYY-MM-DD) |
| `-reboot-depth` | `300` | 재부팅 전후로 볼 줄 수 |
| `-all-reboots` | `false` | 보관 로그 내 모든 재부팅(기본: 최근 1회) |
| `-from` / `-to` | 30일 전 / 오늘 | sar 날짜 범위 |
| `-threshold` | `90` | 사용률 경보 임계값(%) |
| `-concurrency` | `10` | 동시 접속 호스트 수 |
| `-timeout` | `120` | 호스트별 원격 명령 타임아웃(초) |
| `-no-sar` | `false` | sar 점검 생략 |
| `-rotated` | `-1` | 재부팅 검사에 넣을 로테이션 파일 수(최신 순). `-1`=남아 있는 전체, `0`=현재 파일만 |
| `-no-last` | `false` | last(wtmp) 대조 생략 |
| `-out` | 자동 | 리포트 저장 경로 |

## 동작 방식 (호스트당 최대 3회 원격 호출)

1. **로그 1회**: messages 이상(grep) + dmesg 하드웨어(grep) + 재부팅 마커(현재+로테이션, gz는 zcat) + (지정 시) 날짜 검사 + `last -F reboot`
2. **재부팅 컨텍스트 1회**: 선택된 재부팅 위치(파일+줄번호) 전후 `-reboot-depth`줄을 sed로 추출
3. **sar 1회**: from~to 각 날짜 sa 파일에서 `sar -u`(CPU)·`sar -r`(MEM)를 한 번에 수집

sa 파일명은 신형 `saYYYYMMDD` 우선, 없으면 구형 `saDD`로 자동 처리합니다.

## 재부팅 판정 방식

- 마커 줄(Linux version, Command line, Startup finished, rsyslogd start …)을 파일·줄 순서로 모아 **같은 파일에서 5000줄 이내로 이어지면 한 번의 부팅**으로 묶습니다. 새 `Linux version` 줄이 나오면 새 부팅입니다.
- `rsyslogd ... start` 줄만 있는 묶음은 서비스 재시작일 수 있어 "약한 마커"로 표시하고, 기본(최근 1회)에서는 커널/systemd 마커가 있는 부팅을 우선 고릅니다.
- `last -F reboot`의 재부팅마다 ±15분 안에 로그 마커가 있는지 봅니다.
  - **로그에서 부팅 확인** / **[주의] 검사한 로그 기간 안인데 마커 없음**(패턴 미탐 또는 로그 유실 의심) / **검사 범위 밖**(`-rotated`로 줄여서 안 본 로테이션) / **보관 기간 밖**(logrotate로 이미 삭제)
  - "가장 오래된 기록"은 검사한 가장 오래된 파일의 첫 줄 시각입니다.
- syslog 기본 포맷은 연도가 없어 대상 호스트의 현재 날짜 기준으로 연도를 붙입니다(1년 넘은 로그는 연도가 틀릴 수 있음).

## 붙여넣기 안전

리포트·진행 메시지를 실수로 터미널에 붙여넣어도 명령이 실행되지 않게 만들었습니다.

- 출력하는 **모든 줄 앞에 `# `**가 붙어 셸 주석이 됩니다. 로그 원문(예: sshd 사용자명)에 `; reboot`, `$(...)`, 백틱, `>` 같은 문자열이 섞여 있어도 실행·리다이렉트되지 않습니다.
- 로그 속 **터미널 제어문자(ESC, BEL, CR 등)는 `\xNN`으로 바꿔** 출력합니다. ESC 시퀀스로 화면을 가리거나 클립보드를 바꾸는 일을 막습니다.
- 원격 스크립트에는 재부팅·종료 계열 명령이 없고(`go test`로 확인), 전체를 `( ... )` 서브셸로 감싸 붙여넣어도 현재 셸을 닫거나(`exit`) 설정을 바꾸지 않습니다.
- bash·sh는 대화형에서도 `#` 주석을 인식하지만, **csh·tcsh(와 기본 설정의 zsh)는 터미널에서 직접 입력한 `#` 줄을 `#`라는 명령으로 실행하려 합니다.** 그래서 명령을 이어 붙이거나 다시 불러올 수 있는 문자 `;` `|` `&` `<` `>` 백틱 `!`는 전각 문자(`；` `｜` `＆` `＜` `＞` `｀` `！`)로 바꿔 출력합니다. csh에 붙여넣어도 줄마다 `#: Command not found.` 같은 오류만 나고 아무 명령도 실행되지 않습니다(`go test`가 pty로 tcsh·csh에 붙여넣어 확인). 로그 원문 그대로는 대상 서버의 원본 로그에서 확인하세요.

## 전제 / 주의

- **sar**: 대상 호스트에 sysstat가 설치·수집 중이어야 합니다. CPU는 `sar -u`의 `100-%idle`, 메모리는 `sar -r`의 `%memused` 기준. sa 파일이 없으면 "데이터 없음"으로 표시됩니다.
- **dmesg**: 커널 링버퍼 특성상 재부팅하면 비므로, 하드웨어 장애가 messages에만 있고 dmesg에 없을 수 있습니다(리포트에 그렇게 표시). 접근에 권한이 필요하면 러너에서 `sudo dmesg`로 바꾸세요.
- **로그 날짜**: rsyslog 기본 포맷(연도 없음, 일자 공백 패딩: `Dec  1`)을 가정합니다. `RSYSLOG_TraditionalFileFormat` 기준.
- **gossh**: 호출 형식/옵션이 다르면 `config.json`의 `runner`만 맞추면 됩니다.
- **원격 로그인 셸**: `{cmd}`에는 점검 스크립트가 `printf '%b' '...' | bash` 한 줄로 들어가서, 대상 계정의 로그인 셸이 csh·tcsh여도 항상 bash로 실행됩니다(대상 호스트에 `/bin/bash` 필요). 예전에는 csh 계정에서 bash 문법이 돌지 않아 재부팅·last·날짜 결과가 비어 나왔습니다.
- **권한**: `/var/log/messages`를 읽으려면 root로 접속해야 합니다. 일반 계정이면 로그·재부팅 결과가 비어 나옵니다.
- 패턴은 모두 `config.json`에서 수정 가능합니다. 오탐이 많으면 해당 패턴을 좁히세요.

## HOME-TEST(Claude Code)로 검증

1. 이 폴더를 점검용 VM/워크스테이션으로 가져갑니다.
2. 단위 테스트: `go test ./...` (로그 분류·재부팅·sar 파싱 검증 포함)
3. 실제 호스트 대상: `config.json`의 `runner`를 환경의 gossh로 맞춘 뒤 소수 호스트로 먼저 실행해 리포트를 확인합니다.
4. 러너를 `["bash","-c","{cmd}"]`로, `messages_path`를 샘플 로그로 두면 원격 없이 로컬에서 파이프라인을 재현할 수 있습니다(테스트 코드가 이 방식 사용).
