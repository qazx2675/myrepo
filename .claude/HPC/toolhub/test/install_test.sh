#!/bin/bash
# install.sh / mn.sh 시험 (임시 폴더에서만 동작, 시스템 파일은 건드리지 않는다)
# 사용법: bash test/install_test.sh
HERE="$(cd "$(dirname "$(readlink -f "${BASH_SOURCE[0]}")")/.." && pwd)"
T="$(mktemp -d /tmp/toolhub-itest.XXXXXX)" || exit 1
trap 'rm -rf "$T"' EXIT

FAILS=0
ok()   { echo "PASS: $1"; }
fail() { echo "FAIL: $1"; FAILS=$((FAILS+1)); }
check() { # check "이름" 명령...
    local name="$1"; shift
    if "$@" >/dev/null 2>&1; then ok "$name"; else fail "$name"; fi
}

# ---- 설치 소스 폴더: 실제 파일 + 가짜 toolhub_os8 ----
SRC="$T/src"; mkdir -p "$SRC/profile.d"
cp "$HERE/install.sh" "$HERE/mn.sh" "$HERE/recommend.conf.sample" "$SRC/"
cp "$HERE/profile.d/mn.sh" "$HERE/profile.d/mn.csh" "$SRC/profile.d/"
cat > "$SRC/toolhub_os8" <<'DUMMY'
#!/bin/bash
# 가짜 바이너리: 받은 인자를 기록하고 DUMMY_EXIT 로 끝난다
printf '%s\n' "$@" > "${DUMMY_OUT:-/dev/null}"
exit "${DUMMY_EXIT:-0}"
DUMMY
chmod +x "$SRC/toolhub_os8"

R="$T/root"
export INSTALL_LIB="$R/lib/toolhub" INSTALL_BIN="$R/bin" INSTALL_PROFILED="$R/profile.d" INSTALL_CONF_DIR="$R/etc/dir"
mkdir -p "$INSTALL_BIN" "$INSTALL_PROFILED" "$INSTALL_CONF_DIR"

# ---- 가짜 예전 mn 파일 ----
echo "OLD-MN"         > "$INSTALL_BIN/mn"
echo "OLD-MN-RESTORE" > "$INSTALL_BIN/mn-restore"
echo "OLD-CSH"        > "$INSTALL_PROFILED/mn.csh"
echo "OLD-SH"         > "$INSTALL_PROFILED/mn.sh"
echo "MY-DIRCONF"     > "$INSTALL_CONF_DIR/dir.conf"
BK="$INSTALL_LIB/backup-orig"

# 1. 첫 설치
bash "$SRC/install.sh" > "$T/i1.out" 2>&1
check "1a 첫 설치 종료코드 0"                   test $? -eq 0
check "1b 예전 mn 백업됨"                       grep -qx OLD-MN "$BK/bin/mn"
check "1c 예전 mn-restore 백업됨"               grep -qx OLD-MN-RESTORE "$BK/bin/mn-restore"
check "1d 예전 mn.csh 백업됨"                   grep -qx OLD-CSH "$BK/profile.d/mn.csh"
check "1e 예전 mn.sh 백업됨"                    grep -qx OLD-SH "$BK/profile.d/mn.sh"
check "1f 예전 파일이 제자리에서 사라짐"          test ! -e "$INSTALL_BIN/mn" -a ! -e "$INSTALL_BIN/mn-restore"
check "1g 새 훅에 toolhub-hook 표시"             grep -q "# toolhub-hook" "$INSTALL_PROFILED/mn.csh" "$INSTALL_PROFILED/mn.sh"
check "1h mn.sh·toolhub_os8 설치됨(실행권한)"     test -x "$INSTALL_LIB/mn.sh" -a -x "$INSTALL_LIB/toolhub_os8"
check "1i dir.conf 그대로"                       grep -qx MY-DIRCONF "$INSTALL_CONF_DIR/dir.conf"
check "1j recommend.conf 샘플 복사됨"             cmp -s "$SRC/recommend.conf.sample" "$INSTALL_CONF_DIR/recommend.conf"
check "1k mn_stats.log 666 으로 생성"             test "$(stat -c %a "$INSTALL_CONF_DIR/mn_stats.log")" = 666
check "1k 안내문(다시 로그인/source) 출력"         grep -q "source /etc/profile.d/mn.csh" "$T/i1.out"
check "1l 복원 방법(--uninstall) 출력"            grep -q -- "--uninstall" "$T/i1.out"

# 2. 재설치 (백업 불변, 자기 훅은 백업 안 함, recommend.conf 보존)
echo "USER-REC" > "$INSTALL_CONF_DIR/recommend.conf"
echo "2026-12-13T08:49	/x" > "$INSTALL_CONF_DIR/mn_stats.log"
echo "NEWER" >> "$SRC/toolhub_os8"
bash "$SRC/install.sh" > "$T/i2.out" 2>&1
check "2a 재설치 종료코드 0"                     test $? -eq 0
check "2b 백업 내용 그대로(OLD-CSH)"              grep -qx OLD-CSH "$BK/profile.d/mn.csh"
check "2c 백업에 toolhub 훅이 없음"               bash -c "! grep -rq 'toolhub-hook' '$BK'"
check "2d 백업 파일 4개 그대로"                   test "$(find "$BK" -type f | wc -l)" -eq 4
check "2e 바이너리는 새것으로 교체됨"              grep -q NEWER "$INSTALL_LIB/toolhub_os8"
check "2f 사용자 recommend.conf 보존"             grep -qx USER-REC "$INSTALL_CONF_DIR/recommend.conf"
check "2g mn_stats.log 내용 보존"                 grep -q "/x" "$INSTALL_CONF_DIR/mn_stats.log"

# 2'. 첫 설치인데 이미 toolhub 훅이 있는 경우: 훅은 백업하지 않는다
R2="$T/root2"
( export INSTALL_LIB="$R2/lib" INSTALL_BIN="$R2/bin" INSTALL_PROFILED="$R2/pd" INSTALL_CONF_DIR="$R2/etc"
  mkdir -p "$INSTALL_PROFILED"; cp "$SRC/profile.d/mn.csh" "$INSTALL_PROFILED/mn.csh"
  bash "$SRC/install.sh" >/dev/null 2>&1
  test ! -e "$INSTALL_LIB/backup-orig/profile.d/mn.csh" )
check "2g 첫 설치 때도 toolhub 훅은 백업하지 않음"  test $? -eq 0

# 3. 제거
bash "$SRC/install.sh" --uninstall > "$T/u.out" 2>&1
check "3a 제거 종료코드 0"                       test $? -eq 0
check "3b 예전 mn 복원"                          grep -qx OLD-MN "$INSTALL_BIN/mn"
check "3c 예전 mn-restore 복원"                  grep -qx OLD-MN-RESTORE "$INSTALL_BIN/mn-restore"
check "3d 예전 mn.csh 복원"                      grep -qx OLD-CSH "$INSTALL_PROFILED/mn.csh"
check "3e 예전 mn.sh 복원"                       grep -qx OLD-SH "$INSTALL_PROFILED/mn.sh"
check "3f toolhub 파일 제거"                     test ! -e "$INSTALL_LIB/mn.sh" -a ! -e "$INSTALL_LIB/toolhub_os8"
check "3g 설정 파일 2개 유지"                    test -f "$INSTALL_CONF_DIR/dir.conf" -a -f "$INSTALL_CONF_DIR/recommend.conf"
check "3h mn_stats.log 유지"                      test -f "$INSTALL_CONF_DIR/mn_stats.log"
check "3h 복원 내용 출력"                        grep -q "복원:" "$T/u.out"
check "3i 설치 폴더 정리됨"                      test ! -d "$INSTALL_LIB"

# ---- mn.sh 시험 ----
unset INSTALL_LIB INSTALL_BIN INSTALL_PROFILED INSTALL_CONF_DIR
M="$T/m"; mkdir -p "$M" "$T/home" "$T/links"
cp "$SRC/mn.sh" "$M/mn.sh"; cp "$SRC/toolhub_os8" "$M/toolhub_os8"; chmod +x "$M/toolhub_os8"
export HOME="$T/home" DUMMY_OUT="$T/args.txt"
unset MN_CONF MN_CONF_FILE

arg_after() { # 기록된 인자에서 $1 다음 줄
    awk -v k="$1" 'f{print; exit} $0==k{f=1}' "$DUMMY_OUT"
}

# 4. 설정 경로 세 가지
bash "$M/mn.sh" tui >/dev/null 2>&1
check "4a 기본값 /etc/dir/dir.conf"              test "$(arg_after --conf)" = /etc/dir/dir.conf
check "4b rec 는 같은 폴더의 recommend.conf"      test "$(arg_after --rec)" = /etc/dir/recommend.conf
MN_CONF=/x/y/dir.conf bash "$M/mn.sh" tui >/dev/null 2>&1
check "4c MN_CONF 환경변수"                      test "$(arg_after --conf)" = /x/y/dir.conf
check "4d MN_CONF 의 rec"                        test "$(arg_after --rec)" = /x/y/recommend.conf
sed 's#^MN_CONF_FILE=""#MN_CONF_FILE="/fixed/z/dir.conf"#' "$M/mn.sh" > "$M/mn2.sh"
MN_CONF=/x/y/dir.conf bash "$M/mn2.sh" list >/dev/null 2>&1
check "4e MN_CONF_FILE 이 MN_CONF 보다 우선"      test "$(arg_after --conf)" = /fixed/z/dir.conf
check "4f MN_CONF_FILE 의 rec"                   test "$(arg_after --rec)" = /fixed/z/recommend.conf
check "4g --mode 와 --cd-file 전달"              bash -c "test \"\$(awk '\$0==\"--mode\"{f=1;next} f{print;exit}' '$DUMMY_OUT')\" = list && grep -qx '$HOME/.mn_cd' '$DUMMY_OUT'"

# 5. 사용자 인자 / 심볼릭 링크
bash "$M/mn.sh" tui --no-mouse 3 "a b" >/dev/null 2>&1
check "5a 사용자 인자(--no-mouse, 따옴표 인자) 전달" bash -c "tail -3 '$DUMMY_OUT' | paste -sd, | grep -qx -- '--no-mouse,3,a b'"
ln -s "$M/mn.sh" "$T/links/mn"
bash "$T/links/mn" tui >/dev/null 2>&1
check "5b 심볼릭 링크로 호출해도 바이너리를 찾음"   test $? -eq 0

# 6. ~/.mn_cd 비움 + 종료코드
echo 'cd "/old"' > "$HOME/.mn_cd"
DUMMY_EXIT=0 bash "$M/mn.sh" tui >/dev/null 2>&1
rc=$?
check "6a 실행 전에 ~/.mn_cd 가 비워짐"           test ! -s "$HOME/.mn_cd"
check "6b 종료코드 0 전달"                        test $rc -eq 0
for c in 1 2; do
    DUMMY_EXIT=$c bash "$M/mn.sh" list >/dev/null 2>&1
    check "6c 종료코드 $c 전달"                   test $? -eq $c
done
rm -f "$HOME/.mn_cd"
bash "$M/mn.sh" tui >/dev/null 2>&1
check "6d ~/.mn_cd 없으면 만들어짐"               test -f "$HOME/.mn_cd"
check "6e ~/.mn_cd 권한 600"                      test "$(stat -c %a "$HOME/.mn_cd")" = 600

# 7. 오류 경로
bash "$M/mn.sh" >/dev/null 2>&1
check "7a 모드 없이 호출하면 종료코드 2"           test $? -eq 2
bash "$M/mn.sh" foo >/dev/null 2>&1
check "7b 알 수 없는 모드는 종료코드 2"            test $? -eq 2
mkdir -p "$T/nobin"; cp "$SRC/mn.sh" "$T/nobin/mn.sh"
bash "$T/nobin/mn.sh" tui > "$T/nobin.out" 2>&1
rc=$?
check "7c 바이너리 없으면 종료코드 2"              test $rc -eq 2
check "7d 바이너리 없으면 한글 오류"               grep -q "찾을 수 없습니다" "$T/nobin.out"

# 8. csh 에서 호출 + 훅 문법 (tcsh 있을 때만)
if command -v tcsh >/dev/null 2>&1; then
    DUMMY_EXIT=0 tcsh -f -c "bash $M/mn.sh tui --no-mouse" >/dev/null 2>&1
    check "8a csh 에서 bash mn.sh tui 호출"         test $? -eq 0
    tcsh -f -c "source $HERE/profile.d/mn.csh; alias mn; alias mnc" > "$T/alias.out" 2>&1
    check "8b mn.csh 가 tcsh 에서 읽히고 alias 2개"  bash -c "grep -q 'mn.sh tui' '$T/alias.out' && grep -q 'mn.sh list' '$T/alias.out'"
else
    echo "SKIP: tcsh 없음 (8a, 8b 건너뜀)"
fi
check "8c mn.sh 훅 bash 문법"                     bash -n "$HERE/profile.d/mn.sh"
check "8d mn.sh 훅 함수 mn/mnc 정의"               bash -c ". '$HERE/profile.d/mn.sh'; type mn mnc"

check "8e 훅이 MN_HOOK=1 로 mn.sh 호출 (csh, bash)" bash -c "grep -q 'env MN_HOOK=1 bash' '$HERE/profile.d/mn.csh' && grep -q 'MN_HOOK=1 bash' '$HERE/profile.d/mn.sh'"

# 9. 훅 없이 직접 실행: 터미널이 아니면 새 셸을 열지 않고 이동 줄도 그대로 둔다 (스크립트·시험 호환)
mkdir -p "$T/direct" "$T/dhome" "$T/dest"
cp "$SRC/mn.sh" "$T/direct/mn.sh"
cat > "$T/direct/toolhub_os8" <<DUMMY
#!/bin/bash
# 가짜 바이너리: 이동을 고른 것처럼 --cd-file 에 cd 줄을 쓴다
while [ \$# -gt 0 ]; do [ "\$1" = --cd-file ] && printf 'cd "%s"\\n' "$T/dest" > "\$2"; shift; done
DUMMY
chmod +x "$T/direct/toolhub_os8"
HOME="$T/dhome" bash "$T/direct/mn.sh" list 1 < /dev/null > "$T/direct.out" 2>&1
check "9a 직접 실행(터미널 아님): 새 셸 안내 없음" bash -c "! grep -q '새 셸' '$T/direct.out'"
check "9b 직접 실행(터미널 아님): ~/.mn_cd 유지"   grep -q "cd \"$T/dest\"" "$T/dhome/.mn_cd"
HOME="$T/dhome" bash "$T/direct/mn.sh" check > "$T/check.out" 2>&1
check "9c mn.sh check 동작"                      grep -q "toolhub 점검" "$T/check.out"

echo
if [ "$FAILS" -eq 0 ]; then echo "결과: 전부 PASS"; exit 0; fi
echo "결과: FAIL $FAILS 건"; exit 1
