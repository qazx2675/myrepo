#!/usr/bin/env bash
# install.sh — dist/gosh 를 <GOSH_HOME> 으로 복사한다. 시스템 설정 파일은 건드리지 않는다.
#
#   sudo ./install.sh                 /opt/gosh 에 설치 (우리 소유 서버)
#   ./install.sh /NFS/경로/gosh        원하는 폴더에 설치 (공용 서버 NFS 계정, root 불필요)
#   sudo ./install.sh --link          /opt/gosh 설치 + /usr/local/bin/gosh 링크 (선택)
#
# 다시 실행하면 업그레이드: var/history(기록)는 그대로 둔다.
set -euo pipefail
cd "$(dirname "$0")"

DEST=/opt/gosh
LINK=0
for a in "$@"; do
  case "$a" in
    --link) LINK=1 ;;
    -h|--help) sed -n '2,9p' "$0"; exit 0 ;;
    *) DEST="$a" ;;
  esac
done

SRC=dist/gosh
if [ ! -x "$SRC/bin/gosh" ]; then
  echo "오류: $SRC/bin/gosh 가 없습니다. 먼저 ./setup.sh 로 빌드하십시오." >&2
  exit 2
fi

mkdir -p "$DEST"
DEST=$(cd "$DEST" && pwd)
mkdir -p "$DEST/bin" "$DEST/etc" "$DEST/var"
# 바이너리·설정 복사 (심볼릭 링크는 링크로).
# 누군가 gosh 를 쓰는 중이어도 업그레이드되도록 임시 이름으로 복사한 뒤 rename 한다 (Text file busy 방지)
for d in bin etc; do
  for f in "$SRC/$d"/* "$SRC/$d"/.[!.]*; do
    [ -e "$f" ] || [ -L "$f" ] || continue
    n=$(basename "$f")
    # 현장에서 고쳐 쓰는 파일은 덮어쓰지 않는다 (새 내용은 .new 로 옆에 둔다)
    if [ "$d/$n" = etc/help.txt ] && [ -f "$DEST/$d/$n" ] && ! cmp -s "$f" "$DEST/$d/$n"; then
      cp -a "$f" "$DEST/$d/$n.new"
      echo "유지: $DEST/$d/$n (고친 내용 보존, 새 기본본은 $n.new)"
      continue
    fi
    cp -a "$f" "$DEST/$d/.$n.new.$$"
    mv -f "$DEST/$d/.$n.new.$$" "$DEST/$d/$n"
  done
done
[ -f "$DEST/var/history" ] || : > "$DEST/var/history"
chmod 600 "$DEST/var/history" 2>/dev/null || true
# .cshrc 의 폴백 경로를 실제 설치 경로로
sed "s|__GOSH_HOME__|$DEST|" "$SRC/.cshrc" > "$DEST/.cshrc"

if [ "$LINK" = 1 ]; then
  if [ -w /usr/local/bin ]; then
    ln -sfn "$DEST/bin/gosh" /usr/local/bin/gosh
    echo "링크: /usr/local/bin/gosh -> $DEST/bin/gosh"
  else
    echo "참고: /usr/local/bin 에 쓸 권한이 없어 링크를 만들지 않았습니다 (sudo 필요)" >&2
  fi
fi

echo "설치 완료: $DEST"
echo
echo '다음으로 진행하십시오:'
echo "  1) csh 에서:  source $DEST/.cshrc   그다음  gosh"
echo "     (매번 쓰려면 본인 ~/.cshrc 끝에 직접 한 줄 추가 — 공용 계정이면 넣지 마십시오)"
echo "  2) 점검:      $DEST/bin/gosh -doctor"
echo "  3) 나가기:    gosh 안에서 exit"
