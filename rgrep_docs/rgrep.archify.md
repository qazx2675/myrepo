# rgrep 은 무엇이고, grep 대신 어떻게 쓰나요? {#rgrep}

`rgrep`(R그랩)은 색인 없이 여러 파일을 동시에 읽어 찾는 `grep`·`egrep` 대체 도구입니다. 옵션은 `egrep` 과 같고, `grep` 이나 `egrep` 이름으로 실행하면 그 문법으로 동작합니다.

- 색인, 데몬, cron 이 없습니다. 실행한 순간의 파일을 그대로 읽습니다.
- NFS 경로는 파일 8개를 동시에 읽습니다. `-j` 나 `RGREP_JOBS` 로 바꿉니다.
- `rgrep` 이 하지 못하는 옵션(`-P`, `-z` 등)은 원래 `grep` 을 대신 실행합니다.

@answer scope="rgrep 0.1.0 · gosh 1.32.0 · RHEL x86_64 정적 바이너리 · 속도는 4코어 시험 서버의 로컬 디스크 값이며 NFS 는 아직 재지 않았음"
@meta locale=ko

## 0. 도구 요약 (핵심 사실) {#summary}

@facts id=rgrep-facts
| 도구 이름 | `rgrep` (R그랩) |
| 실행 파일 | `rgrep` 하나. x86_64 정적 바이너리입니다. gosh 설치 폴더의 `bin/` 에도 들어 있습니다. |
| 하는 일 | 파일과 폴더에서 정규식이나 글자를 찾습니다. 파일을 고치지 않습니다. |
| 문법 | `rgrep`·`egrep` 이름은 확장 정규식, `grep` 이름은 기본 정규식 |
| 동시에 읽는 파일 수 | NFS 는 8, 그 외는 CPU 수. `-j N` 이 `RGREP_JOBS` 보다 먼저입니다. |
| 종료 코드 | 찾음 0, 못 찾음 1, 오류 2 (`grep` 과 같음) |
| 소스 | `rgrep` 브랜치 (Rust, `bash build.sh` 로 오프라인 빌드) |

## 1. 어떤 일을 하려면 어떤 명령을 쓰나? {#commands}

| 하려는 일 | 명령 |
| --- | --- |
| 폴더 전체에서 찾는다 | `rgrep -rn 'error' /var/log` |
| 두 낱말 중 하나를 찾는다 | `rgrep -r 'ERROR (timeout\|connection)' .` |
| 대소문자를 무시한다 | `rgrep -ri 'permitroot' /etc` |
| 파일 이름만 본다 | `rgrep -rl 'error' .` |
| 파일별 건수 | `rgrep -rc 'ERROR' .` |
| 특정 파일만 | `rgrep -r --include='*.conf' 'timeout' /etc` |
| 앞뒤 2줄 | `rgrep -C 2 'connection' app.log` |
| 글자 그대로 | `rgrep -F 'a[0]' code.c` |
| 동시에 읽는 수를 바꾼다 | `rgrep -j 16 -r 'word' /user/계정` |
| 도움말 | `rgrep -h` |

## 2. 실행하면 어떻게 나오나? {#output}

시험 폴더(`conf/app.conf`, `log/app.log`, 가짜 값)에서 실행한 실제 출력입니다.

```text title="rgrep -rn 'ERROR (timeout|connection)' ."
./log/app.log:2:ERROR timeout while connecting db01
./log/app.log:4:ERROR connection refused db02
```

```text title="rgrep -rc ERROR ."
./conf/app.conf:0
./log/app.log:2
```

```text title="rgrep -ril error ."
./log/app.log
```

## 3. 관리 서버에서 grep·egrep 대신 쓰려면? {#link}

관리 서버(처음 접속하는 서버)에만 링크를 겁니다. gosh 설치 폴더가 NFS 이면 먼저 서버 로컬에 복사합니다. 링크가 NFS 를 가리키면 NFS 가 멈출 때 `grep` 도 멈춥니다.

```text title="관리 서버에서 root 로"
cp /gosh설치폴더/bin/rgrep /usr/local/bin/rgrep
chmod 755 /usr/local/bin/rgrep
/usr/local/bin/rgrep --link
rehash
```

- `/usr/local/bin/grep` 과 `/usr/local/bin/egrep` 링크가 생깁니다. 이미 같은 이름의 파일이 있으면 아무것도 바꾸지 않습니다.
- `/usr/bin/grep` 은 덮어쓰지 마십시오. `rgrep` 이 하지 못하는 경우에 원래 `grep` 을 대신 실행합니다.
- cron 의 기본 `PATH` 에는 `/usr/local/bin` 이 없어서 cron 작업은 원래 `grep` 을 씁니다.

```text title="되돌리기"
/usr/local/bin/rgrep --unlink
rehash
```

## 4. 경유해서 들어간 서버에서는 어떻게 되나? {#gosh}

경유해 들어간 서버에서 gosh 가 자동으로 뜨면(`etc/autostart.conf` 의 호스트 이름 패턴), 그 안에서 `grep`·`egrep` 이 gosh 폴더의 `rgrep` 이 됩니다. 그 서버의 `/usr/local/bin` 에는 아무것도 넣지 않습니다.

| 상황 | grep·egrep |
| --- | --- |
| 자동으로 뜬 gosh 에서 직접 친 명령 | {good:rgrep} |
| 그 안에서 실행한 스크립트 | 원래 grep |
| 직접 `gosh` 를 쳐서 연 세션 | 원래 grep |
| `setenv GOSH_NO_RGREP 1` 후 새로 연 gosh | 원래 grep |

- csh alias 로 바꿉니다. 원래 alias 의 `--color=auto` 같은 옵션은 그대로 둡니다.
- 원래 grep 을 한 번만 쓰려면 `\grep` 을 칩니다.
- `bash install.sh` 로 설치해야 `<GOSH_HOME>/lnk/` 링크가 생깁니다.

## 5. 내부에서 어떤 순서로 동작하나? {#workflow}

@workflow id=rgrep-flow title="rgrep 실행 흐름"
| name | 실행 이름 확인 | frontend |
| parse | 옵션·패턴 해석 | backend |
| able | 할 수 있나? | security |
| read | 여러 파일 동시에 읽기 | backend |
| print | 출력·종료 코드 | database |
| orig | 원래 grep 실행 | external |
| name > parse | |
| parse > able | |
| able > read | 예 | emphasis |
| able > orig | 아니오 |
| read > print | |

@steps id=rgrep-steps
| s1 | 실행 이름 확인 | `grep`, `egrep`, `rgrep` 중 어느 이름인지 보고 정규식 문법을 정합니다. | rgrep-flow | name |
| s2 | 옵션·패턴 해석 | `egrep` 과 같은 옵션을 읽습니다. | rgrep-flow | parse |
| s3 | 할 수 있나? | 지원하지 않는 옵션, 역참조(`\1`), 해석 못 하는 정규식이면 원래 `grep` 에 같은 명령을 넘깁니다. | rgrep-flow | able |
| s4 | 여러 파일 동시에 읽기 | NFS 는 8개, 그 외는 CPU 수만큼 읽습니다. 파일을 직접 여러 개 적으면 적은 순서대로 출력합니다. | rgrep-flow | read |
| s5 | 출력·종료 코드 | 한 파일의 줄이 섞이지 않게 출력하고 0, 1, 2 를 돌려줍니다. | rgrep-flow | print |

## 6. 원래 grep 과 무엇이 다른가? {#differences}

| 항목 | 다른 점 |
| --- | --- |
| `-r` 검색의 순서 | 파일이 출력되는 순서가 다를 수 있습니다. 줄 내용은 같습니다. 순서가 필요하면 `--sort` 를 씁니다. |
| `GREP_COLORS` | 반영하지 않습니다. |
| 바이너리 판단 | NUL 바이트로만 판단합니다. 글자가 깨진 파일은 결과가 다를 수 있습니다. |
| 응답 없는 NFS 파일 | `grep` 과 같이 기다립니다. 시간 제한이 없습니다. |
| `rgrep` 이름의 `-r` | 아래에 있는 `/proc`, `/sys`, `/dev` 를 건너뜁니다. `grep` 이름은 건너뛰지 않습니다. |
| `-f` 가 파이프일 때 | 원래 `grep` 이 실행됩니다. |

## 7. 얼마나 빠른가? {#speed}

4코어 시험 서버의 로컬 디스크에서 파일 2만4천 개(459MB)를 검색한 값입니다(캐시된 상태, 3번 중 가장 빠른 값).

| 검색 | egrep → rgrep |
| --- | --- |
| 없는 낱말 | 0.33초 → 0.10초 |
| `include` | 0.36초 → 0.11초 |
| 정규식 | 0.36초 → 0.10초 |

- CPU 가 적거나 파일이 하나이면 차이가 작습니다.
- NFS 의 속도는 아직 재지 않았습니다. `time egrep -r …` 과 `time rgrep -r …` 을 같은 폴더에서 비교해 보십시오.

## 8. 문제가 생기면? {#trouble}

| 증상 | 할 일 |
| --- | --- |
| `grep` 이 이상하게 동작한다 | `\grep` 이나 `/usr/bin/grep` 으로 같은 명령을 실행해 비교합니다. |
| 링크를 되돌리고 싶다 | `rgrep --unlink` 후 `rehash` |
| NFS 서버 부하가 걱정된다 | `rgrep -j 2 …` 또는 `setenv RGREP_JOBS 2` |
| 링크를 걸었는데 원래 grep 이 나온다 | `which grep` 으로 경로를 보고 `rehash` 를 실행합니다. |

## 9. 자주 묻는 질문 (FAQ) {#faq}

- **Q. 색인을 먼저 만들어야 하나?** 아니요. 설치하면 바로 씁니다.
- **Q. fastfind 는 어떻게 되었나?** 색인 방식의 `fastfind` 는 문서 목록에서 빼고 `rgrep` 을 씁니다. 이미 등록한 fastfind 데몬과 cron 은 직접 지워야 합니다.
- **Q. 스크립트의 grep 도 바뀌나?** 관리 서버의 링크는 그 서버의 `PATH` 를 쓰는 스크립트에도 적용됩니다. 경유 서버의 alias 는 적용되지 않습니다.

## 실행 전후 체크리스트 {#checklist}

- [ ] 링크를 걸기 전에 `which grep` 결과를 적어 둔다.
- [ ] 링크 후 `rehash` 하고 `grep --version` 과 `rgrep -h` 를 확인한다.
- [ ] 자주 쓰는 스크립트 하나를 실행해 결과가 같은지 확인한다.
- [ ] NFS 폴더에서 `time` 으로 속도를 비교한다.
