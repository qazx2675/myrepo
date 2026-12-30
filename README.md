# esxi-vm-delete

`gossh`를 통해 `list.txt`에 명시된 ESXi 호스트와 VM만 빠르게 병렬 삭제하는 Go 도구입니다.
삭제 직후 동일한 이름의 VM을 즉시 생성해도 `_1` 디렉터리 충돌, 인벤토리 잔존, 프로세스/락 잔존이 발생하지 않도록 정리와 사후 검증까지 수행합니다.

## 1. `list.txt` 작성 형식

한 줄에 `esxi_hostname`과 해당 ESXi에 등록된 VM 이름을 공백으로 나열합니다.

```text
# 형식: <esxi_hostname> <vm_name_1> [vm_name_2 ...]
svr01 svr01ev01 svr01ev02
svr02 svr02ev01
```

- 빈 줄과 `#` 주석 줄은 무시됩니다.
- 동일 호스트가 여러 줄에 나오면 VM 목록이 병합되며 중복 VM 이름은 제거됩니다.
- 와일드카드(`*`, `?`, `[`, `]`), 경로 문자(`/`, `\`, `..`), 셸 메타문자는 모두 거부됩니다.
- 호스트별로 **자기에게 지정된 VM 이름만** 전달되므로 리스트 외 장비/VM은 절대 건드리지 않습니다.

## 2. 실행 방법

`bin/esxi-vm-delete`는 `CGO_ENABLED=0 GOOS=linux GOARCH=amd64` 정적 바이너리로 빌드되어 Go가 없는 폐쇄망 환경에서도 바로 실행할 수 있습니다.

```bash
# 1) 예시 파일 복사 후 실제 대상 입력
cp list.txt.example list.txt
vi list.txt

# 2) 사전 확인 (삭제하지 않고 존재 여부·전원상태·경로만 조회)
./bin/esxi-vm-delete -dry-run

# 3) 실제 삭제 실행 (진행 전 y/N 확인)
./bin/esxi-vm-delete

# 4) 확인 프롬프트 생략 실행
./bin/esxi-vm-delete -y
```

## 3. 주요 옵션

| 옵션 | 기본값 | 설명 |
|---|---|---|
| `-list` | `list.txt` | 대상 ESXi/VM 리스트 파일 경로 |
| `-dry-run` | `false` | 삭제 없이 상태 및 디렉터리 경로만 조회 |
| `-y` | `false` | 삭제 전 확인 프롬프트 생략 |
| `-gossh` | 자동 탐색 | `gossh` 실행 파일 경로 (`PATH` 및 바이너리 옆 `gossh_os8`, `gossh` 탐색) |
| `-u` | - | `gossh` SSH 접속 계정 |
| `-p` | - | `gossh` SSH 비밀번호 |
| `-i` | - | `gossh` SSH 개인키 경로 |
| `-P` | - | `gossh` SSH 포트 |
| `-c` | `50` | 동시 실행 ESXi 호스트 수 |
| `-t` | `15` | `gossh` SSH 접속 타임아웃(초) |
| `-poweroff-timeout` | `15` | VM 전원 종료 대기 시간(초) |

## 4. 즉시 재생성 보장 동작

각 ESXi 호스트 내에서 대상 VM을 병렬 처리하며 다음 순서를 수행합니다.

1. `vim-cmd vmsvc/getallvms`를 1회 조회하여 정확한 VM 이름(`$2 == vm`)만 매칭
2. 전원 ON/Suspended 상태이면 `vim-cmd vmsvc/power.off` 실행 후 대기, 미종료 시 `esxcli vm process kill --type=hard` (실패 시 `--type=force`)
3. `vim-cmd vmsvc/destroy` 실행 (실패 시 `unregister` 폴백)
4. 다른 등록 VM이 참조하지 않는 해당 VM 디렉터리(또는 인벤토리에 없는 `/vmfs/volumes/*/<vm>` 잔여 디렉터리) 제거
5. 인벤토리, 데이터스토어 디렉터리, 실행 프로세스 3가지를 재조회하여 모두 비어 있으면 `verified_clean` 출력

## 5. 소스 수정 후 재빌드

```bash
./setup.sh
```
