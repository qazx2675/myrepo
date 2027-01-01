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
- 원래 grep 을 실행하지 않습니다. 모든 검색을 rgrep 이 직접 합니다. 32MB 이상인 파일 하나는 조각으로 나눠 동시에 검색합니다.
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
- `/usr/bin/grep` 은 덮어쓰지 마세요.
- `-P`, 역참조(`\1`), `-z -Z -T -d -D -f -` 등도 직접 처리합니다. `-P` 와 역참조는 PCRE2 를 씁니다(바이너리에 들어 있음).
- `/usr/local/bin` 이 이미 있는 `grep`/`egrep` 파일이면 아무것도 바꾸지 않습니다.

## 원래 grep 과 다른 점

- grep·egrep 이름으로 실행하면 `-r` 출력 순서, 오류 메시지, 종료 코드까지 grep 과 같게 맞춥니다. rgrep 이름으로 `-r` 검색할 때만 파일 순서가 다를 수 있고, `/proc /sys /dev` 아래를 건너뜁니다.
- `--version` 은 rgrep 이라고 표시합니다. 모호한 긴 옵션의 오류 문구는 후보 순서가 다릅니다.
- `GREP_COLORS`, `GREP_OPTIONS` 환경변수는 반영하지 않습니다.
- `-o`/`-w`/`-x` 에 빈 글자에도 맞는 패턴(`()`, `a|`, `\<|x*` 등)을 함께 쓰면 출력이 다를 수 있습니다.
- 바이너리 알림을 표준 출력/오류 중 어디에 쓸지는 `/etc/os-release` 로 판단합니다(RHEL 8 이하는 표준 출력).
- 응답 없는 NFS 파일은 grep 과 같이 기다립니다(시간 제한 없음).

## 큰 규모 시험 (0.1.1, 4코어·15GB 시험 서버, 로컬 디스크)

| 시험 | egrep → rgrep |
|---|---|
| 겹치지 않는 28GB, 파일 5만 개, `-r` | 22초 → 14초 (`-j16` 11.5초) |
| 20GB 파일 하나 | 거의 같음 |
| 511GB(28GB 를 하드링크로 17번), `-r` | 결과 같음, 1.5~3.5배 (캐시가 도와 실제보다 유리) |
| 511GB 를 파이프로 | 결과·줄 번호(61억) 같음, 속도 비슷, 메모리 2MB |
| 읽기마다 3ms 지연(FUSE), 파일 2천 개 | 27초 → 4.9초 (`-j8`), 3.8초 (`-j32`) |

NFS 와 실제 RHEL 에서는 시험하지 않았습니다. `-R` 에서 grep 은 FIFO 를 만나면 멈추지만 rgrep 은 건너뜁니다.

## 속도 (0.3.0, 4코어·15GB 시험 서버, 캐시된 상태)

| 시험 | grep → rgrep |
|---|---|
| 아주 작은 호출 500번 | 0.89초 → 0.53초 |
| 8GB 파이프 `-c` / `-i` | 8.8초 / 10.7초 → 4.4초 / 4.0초 |
| 8GB 파일 `-C2` / `-cx '.*ERROR.*'` | 1.33초 / 1.29초 → 0.75초 / 0.73초 |
| 8GB 파일 `-n` 정규식 | 5.9초 → 1.1초 |
| 20GB 파일 하나 (디스크 속도, 이전 빌드에서 잼) | 13.7초 → 13.1초 (같음) |

**grep 보다 빠르지 않은 경우가 남아 있습니다.** 옵션·패턴·크기·입력을 섞은 380가지 중 16가지에서 grep 이 5% 넘게 빨랐습니다(50% 넘게는 8가지, 결과는 모두 같음). 그중 폴더 `-r` 두 가지는 따로 재면 rgrep 이 2배 빨라, 앞 시험의 남은 쓰기에 영향받은 것으로 보입니다. 남은 것:

| 경우 | grep → rgrep |
|---|---|
| 줄이 아주 긴 56MB 파일 `-I -C0 ''`, `-A2 -l` | 32~50ms → 50~110ms |
| 50MB 파이프 `-B2 -n a` | 135ms → 245ms |
| 폴더 `-r -h -w` 로 2천 개 파일 | 113ms → 120~210ms |
| 5MB 파일의 모든 줄 출력(`-H ''`) | 9ms → 18ms |
| 그 밖의 1~20ms 짜리 검색(`-P`, 역참조, `-q` 등) | 0.2~10ms 느림 |

NFS 와 실제 RHEL 에서는 재지 않았습니다.

속도 시험: `bash tests/bench_regress.sh ./rgrep` (전에 느렸던 경우), `python3 tests/bench_matrix.py ./rgrep /tmp/bm` (섞어서 찾기).

## 설치 / 빌드

- 설치: 받은 폴더의 `rgrep` 을 원하는 곳에 복사하고 `chmod 755 rgrep`. gosh 번들에도 들어 있습니다.
- 빌드(선택): `bash build.sh` — `vendor/` 만 써서 인터넷 없이 빌드합니다. Rust 1.96 이상과, 정적 바이너리로 만들려면 `musl-gcc`(PCRE2 용)가 필요합니다(RHEL 기본 rustc 는 더 낮을 수 있으니, 그 경우 들어 있는 바이너리를 쓰세요).
- 시험: `bash tests/diff_egrep.sh ./rgrep egrep|grep`, `bash tests/diff_extra.sh ./rgrep grep|egrep` — 원래 명령과 출력·종료 코드를 비교합니다.
