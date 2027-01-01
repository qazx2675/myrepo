# rgrep (R그랩)

색인 없이 여러 파일을 동시에 읽는 grep·egrep 대체 도구입니다. Rust 로 만들었고, `rgrep` 파일 하나(정적 바이너리, x86_64)만 복사하면 RHEL 에서 실행됩니다.

## 쓰는 법

```
rgrep [옵션] 패턴 [파일...]      egrep 과 같은 옵션
rgrep -rn 'error|fail' /경로
rgrep -j 16 -r 'word' /경로      동시에 읽는 파일 수 지정
setenv RGREP_JOBS 4              (csh) 기본값을 바꾸고 싶을 때
rgrep -h                         도움말
```

- 동시에 읽는 파일 수 기본값: 검색 경로가 NFS 면 8, 그 외는 CPU 수. `-j N` > `RGREP_JOBS` > 기본값 순서입니다.
- `--sort` 는 한 개씩 읽어 파일 이름 순서로 출력합니다.

## grep·egrep 대신 쓰기 (관리 서버)

gosh 설치 폴더가 NFS 라면 먼저 서버 로컬에 복사하고 링크를 거세요. 링크가 NFS 를 가리키면 NFS 가 멈출 때 `grep` 도 멈춥니다.

```
cp rgrep /usr/local/bin/rgrep && chmod 755 /usr/local/bin/rgrep
rgrep --link           # /usr/local/bin/grep, /usr/local/bin/egrep 링크 생성
rgrep --unlink         # 되돌리기
rehash                 # csh
```

- `grep` 이름으로 실행하면 grep 문법, `egrep` 이름이면 egrep 문법입니다.
- `/usr/bin/grep` 은 덮어쓰지 마세요. rgrep 이 하지 못하는 경우에 원래 grep 을 대신 실행합니다.
- 원래 grep 으로 넘기는 경우: `-P -z -Z -T -d skip -D` 등 지원하지 않는 옵션, 역참조(`\1`), `-f` 가 파이프·표준입력인 경우, 해석하지 못하는 정규식.
- `/usr/local/bin` 이 이미 있는 `grep`/`egrep` 파일이면 아무것도 바꾸지 않습니다.

## 원래 grep 과 다른 점

- `-r` 로 폴더를 검색하면 **파일이 출력되는 순서**가 다를 수 있습니다(줄 내용과 종료 코드는 같음). 순서가 필요하면 `--sort`.
- `GREP_COLORS` 환경변수는 반영하지 않습니다.
- 글자 깨진(UTF-8 아닌) 줄이 있는 파일을 grep 은 바이너리로 보지만 rgrep 은 NUL 바이트로만 판단합니다.
- 응답 없는 NFS 파일은 grep 과 같이 기다립니다(시간 제한 없음).
- rgrep 이름으로 `-r` 검색할 때는 아래에 있는 `/proc /sys /dev` 를 건너뜁니다. grep 이름일 때는 건너뛰지 않습니다.

## 큰 규모 시험 (0.1.1, 4코어·15GB 시험 서버, 로컬 디스크)

| 시험 | egrep → rgrep |
|---|---|
| 겹치지 않는 28GB, 파일 5만 개, `-r` | 22초 → 14초 (`-j16` 11.5초) |
| 20GB 파일 하나 | 거의 같음 |
| 511GB(28GB 를 하드링크로 17번), `-r` | 결과 같음, 1.5~3.5배 (캐시가 도와 실제보다 유리) |
| 511GB 를 파이프로 | 결과·줄 번호(61억) 같음, 속도 비슷, 메모리 2MB |
| 읽기마다 3ms 지연(FUSE), 파일 2천 개 | 27초 → 4.9초 (`-j8`), 3.8초 (`-j32`) |

NFS 와 실제 RHEL 에서는 시험하지 않았습니다. `-R` 에서 grep 은 FIFO 를 만나면 멈추지만 rgrep 은 건너뜁니다.

## 속도

시험 서버(4코어, 로컬 디스크, 캐시된 상태)에서 파일 2만4천 개(459MB)를 검색했을 때 egrep 0.33~0.36초, rgrep 0.07~0.11초였습니다. NFS 는 아직 재 보지 못했습니다.

## 설치 / 빌드

- 설치: 받은 폴더의 `rgrep` 을 원하는 곳에 복사하고 `chmod 755 rgrep`. gosh 번들에도 들어 있습니다.
- 빌드(선택): `bash build.sh` — `vendor/` 만 써서 인터넷 없이 빌드합니다. Rust 1.96 이상이 필요합니다(RHEL 기본 rustc 는 더 낮을 수 있으니, 그 경우 들어 있는 바이너리를 쓰세요).
- 시험: `bash tests/diff_egrep.sh ./rgrep egrep` , `bash tests/diff_egrep.sh ./rgrep grep` — 원래 명령과 출력·종료 코드를 비교합니다.
