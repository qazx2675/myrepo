# esxi-vm-delete

`list.txt`에 명시된 ESXi 호스트와 VM만 빠르게 병렬 삭제하는 Go 도구입니다.
`vcenter.txt`에 등록된 vCenter 목록을 병렬로 탐색하여(미연결 vCenter는 경고 후 자동 스킵) 대상 ESXi가 속한 vCenter에서 정확히 삭제·검증하므로, 삭제 직후 `V2` 브랜치의 `vm_setup.sh` / `vm_create`를 **대기 없이 즉시 실행**할 수 있습니다.

## 1. 입력 파일 작성

### `vcenter.txt` (vCenter IP 목록)
```text
# 한 줄에 하나, '#' 주석
192.168.0.50
192.168.0.51
```
- 등록된 vCenter에 병렬 접속하며, 접속 실패/타임아웃된 vCenter는 `[경고] 미연결 vCenter 스킵` 출력 후 나머지 vCenter로 계속 진행합니다.

### `list.txt` (삭제 대상 ESXi / VM 목록)
```text
# 형식: <esxi_hostname> <vm_name_1> [vm_name_2 ...]
svr01 svr01ev01 svr01ev02
svr02 svr02ev01
```
- 빈 줄과 `#` 주석 줄은 무시됩니다.
- 동일 호스트가 여러 줄에 나오면 VM 목록이 병합되며 중복 VM 이름은 제거됩니다.
- 와일드카드(`*`, `?`, `[`, `]`), 경로 문자(`/`, `\`, `..`), 셸 메타문자는 모두 거부됩니다.
- 리스트에 있는 호스트·VM만 **정확히 일치**하는 대상으로 처리되며, 다른 호스트에 속한 동명 VM은 `host_mismatch`로 안전 차단합니다.

## 2. 실행 방법 (기본: `vcenter.txt` 자동 탐색)

`bin/esxi-vm-delete`는 `CGO_ENABLED=0 GOOS=linux GOARCH=amd64` 정적 바이너리로 빌드되어 Go가 없는 폐쇄망 RHEL 환경에서도 바로 실행됩니다.

```bash
# 1) 예시 파일 복사 후 실제 대상 입력
cp vcenter.txt.example vcenter.txt
cp list.txt.example list.txt
vi vcenter.txt
vi list.txt

# 2) vCenter 비밀번호 설정 (V2 vm_create와 동일한 환경변수 사용)
export VC_PASSWORD='<비밀번호>'

# 3) 사전 확인 (삭제 없이 상태/경로만 조회)
./bin/esxi-vm-delete -dry-run

# 4) 실제 삭제 실행 (y/N 확인)
./bin/esxi-vm-delete

# 5) 확인 프롬프트 생략 실행
./bin/esxi-vm-delete -y

# (선택) 단일 vCenter IP만 직접 지정할 때
./bin/esxi-vm-delete -vc 192.168.0.50 -dry-run
```

### vCenter 모드에서 `V2` 즉시 재생성을 보장하는 과정
1. `vcenter.txt`의 모든 vCenter에 병렬 접속 (실패/타임아웃 시 스킵)
2. 연결된 vCenter 전체 데이터센터(또는 `-datacenter` 지정)를 `ContainerView`로 병렬 조회하고, `V2` `vm_create`와 동일한 호스트 매칭 규칙(정확한 이름 → 짧은 이름)으로 각 ESXi가 속한 vCenter 자동 매칭
3. 호스트 소유권 검증 (`host_mismatch` / `duplicate_vm_in_vcenter` 차단; `orphaned`/`inaccessible` 고스트 VM은 정리 허용)
4. 전원 ON/Suspended 시 `PowerOff` → `Destroy` (실패 시 `Unregister` 폴백 + 잔여 폴더 제거)
5. 인벤토리에 없는 VM이라도 대상 호스트 데이터스토어에 `<vm>` 잔여 폴더가 있고 다른 VM이 참조하지 않으면 삭제(`CLEANED_DIR`)하여 `_1` 충돌 방지
6. 삭제가 일어난 데이터스토어에 `RefreshDatastore` 호출 → `V2`의 `FreeSpace` 캐시 즉시 갱신
7. `V2`와 동일한 `ContainerView` 재조회로 인벤토리 완전 삭제 검증 (`verified_clean`)

## 3. 독립(standalone) ESXi 직접 삭제 모드 (`-mode esxi`)

vCenter에 연결되지 않은 독립 ESXi 호스트에서만 `gossh`로 직접 삭제합니다.

```bash
./bin/esxi-vm-delete -mode esxi -dry-run
./bin/esxi-vm-delete -mode esxi
```

## 4. 주요 옵션

| 옵션 | 기본값 | 설명 |
|---|---|---|
| `-list` | `list.txt` | 대상 ESXi/VM 리스트 파일 경로 |
| `-vc-file` | `vcenter.txt` | vCenter IP 목록 파일 경로 |
| `-vc` | - | 단일 vCenter IP 직접 지정 (`-vc-file` 대신 사용) |
| `-vc-id` | `lscsystems@vsphere.local` | vCenter 로그인 계정 |
| `-vc-pass` | `VC_PASSWORD` 환경변수 | vCenter 비밀번호 |
| `-vc-timeout` | `10` | vCenter 연결 타임아웃(초, 초과 시 스킵) |
| `-datacenter` | 전체 자동 탐색 | vCenter 데이터센터 이름 |
| `-dry-run` | `false` | 삭제 없이 상태 및 디렉터리 경로만 조회 |
| `-y` | `false` | 삭제 전 확인 프롬프트 생략 |
| `-mode` | `vcenter` | `vcenter` 또는 `esxi` |
| `-c` | `vcenter=24`, `esxi=50` | 동시 작업 수 |
| `-gossh` | 자동 탐색 | (`-mode esxi`) `gossh` 실행 파일 경로 |
| `-u` / `-p` / `-i` / `-P` | - | (`-mode esxi`) SSH 접속 옵션 |
| `-t` | `15` | (`-mode esxi`) `gossh` SSH 타임아웃(초) |
| `-poweroff-timeout` | `15` | (`-mode esxi`) 전원 종료 대기 시간(초) |

## 5. 오프라인 재빌드

`V2`와 동일한 `govmomi v0.55.1` 오프라인 의존성이 `vendor/`에 내장되어 있습니다.

```bash
./setup.sh
```
