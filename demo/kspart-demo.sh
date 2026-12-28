#!/usr/bin/env bash
# kspart-demo.sh — 가짜 PXE 파일·kickstart 로 kspart 화면을 눌러 보는 시험용 스크립트
#
#   bash kspart-demo.sh          시험 파일을 만들고(있으면 처음 상태로) kspart 를 연다
#   bash kspart-demo.sh keep     파일을 그대로 두고 kspart 만 다시 연다 (원복 메뉴를 볼 때)
#   bash kspart-demo.sh clean    시험 파일을 지운다
#
# 만드는 곳은 /user/kspart-demo-<uid> 하나뿐이다. 실제 TFTP 폴더(/var/lib/tftpboot)는 쓰지 않는다.
# PXE 서버 자리에는 이 서버(localhost)를 쓰므로 `ssh localhost` 가 암호 없이 되어야 한다.
set -eu

DIR="/user/kspart-demo-$(id -u)"
MARK="$DIR/.kspart-demo"

die() { echo "오류: $*" >&2; exit 1; }

# 내가 만든 폴더일 때만 지운다 (표시 파일이 있어야 함)
remove() {
  [ -e "$DIR" ] || [ -L "$DIR" ] || return 0
  [ ! -L "$DIR" ] && [ -f "$MARK" ] || die "$DIR 는 이 스크립트가 만든 폴더가 아니어서 건드리지 않습니다."
  rm -rf -- "$DIR"
}

ACTION=${1:-run}
case "$ACTION" in
  clean) remove; echo "지웠습니다: $DIR"; exit 0 ;;
  run|keep) ;;
  *) die "사용법: bash kspart-demo.sh [keep|clean]" ;;
esac

KSPART=$(command -v kspart || true)
[ -n "$KSPART" ] || KSPART="${GOSH_HOME:-/opt/gosh}/bin/kspart"
[ -x "$KSPART" ] || die "kspart 를 찾지 못했습니다. gosh 안에서 실행해 주십시오."
ssh -o BatchMode=yes -o ConnectTimeout=5 localhost true 2>/dev/null ||
  die "'ssh localhost' 가 암호 없이 되지 않습니다. 시험은 이 서버를 PXE 서버로 씁니다."

make_files() {
  remove
  [ -d /user ] || die "/user 폴더가 없습니다. kickstart 경로는 /user/ 로 시작해야 합니다."
  mkdir "$DIR" 2>/dev/null || die "$DIR 를 만들 수 없습니다 (/user 쓰기 권한 확인)."
  : > "$MARK"
  mkdir -p "$DIR/tftp/pxelinux.cfg"

  # 표준 파티션 kickstart
  cat > "$DIR/standard.cfg" <<'EOF'
#version=RHEL8
text
ignoredisk --only-use=sda
clearpart --all --initlabel --drives=sda
bootloader --location=mbr --boot-drive=sda
part biosboot --fstype=biosboot --size=1 --ondisk=sda
part /boot --fstype=xfs --size=500 --ondisk=sda
part / --fstype=xfs --size=30720 --ondisk=sda
part /var --fstype=xfs --size=20480 --ondisk=sda
part swap --size=16384 --ondisk=sda
part /tmp --fstype=xfs --size=1 --grow --ondisk=sda

%packages
@core
%end
EOF
  # 거절되는 예: 다른 파일을 읽어 오는 kickstart
  printf '#version=RHEL8\ntext\n%%include /tmp/part\n' > "$DIR/include.cfg"

  local grub_ks="nfs:192.0.2.1:$DIR/standard.cfg"
  printf "set timeout=5\nmenuentry 'r8' {\n  linuxefi vmlinuz inst.ks=%s ip=dhcp\n}\n" "$grub_ks" \
    > "$DIR/tftp/grub.cfg-C000020B"
  local h
  for h in C000020B C000020C C000020E; do
    printf 'label r8\n  kernel vmlinuz\n  append initrd=initrd.img ks=%s\n' "$grub_ks" > "$DIR/tftp/pxelinux.cfg/$h"
  done
  printf 'label r8\n  kernel vmlinuz\n  append initrd=initrd.img ks=nfs:192.0.2.1:%s/include.cfg\n' "$DIR" \
    > "$DIR/tftp/pxelinux.cfg/C000020D"

  # 192.0.2.x 는 문서용 주소라 실제 서버가 아니다. .15 는 PXE 파일이 없는 예
  printf '# kspart 시험 호스트\n192.0.2.11 data\n192.0.2.12 data\n192.0.2.13\n192.0.2.14\n192.0.2.15\n' > "$DIR/hosts"

  cat > "$DIR/df.txt" <<'EOF'
Filesystem      Size  Used Avail Use% Mounted on
devtmpfs         63G     0   63G   0% /dev
/dev/sda2        50G   12G   39G  24% /
/dev/sda3       100G  1.0G   99G   2% /var
/dev/sda1       495M  210M  286M  43% /boot
/dev/sda5       1.6T   33M  1.6T   1% /tmp
EOF
  cat > "$DIR/free.txt" <<'EOF'
              total        used        free
Mem:           251Gi       3.0Gi       248Gi
Swap:          199Gi          0B       199Gi
EOF
}

[ "$ACTION" = keep ] && [ -f "$MARK" ] || make_files

cat <<EOF

시험 파일: $DIR
  hosts       작업 대상 5대 (.11 .12 는 태그 data, .13 은 %include 라 거절, .15 는 PXE 파일 없음)
  df.txt      파티션 화면에서 F6 을 누르고 이 내용을 붙여 넣기
  free.txt    파티션 화면에서 Tab 으로 설정 칸에 가서 ↓ 로 스왑 칸을 고르고 이 내용(free -gh)을 붙여 넣기
  tftp/       가짜 PXE 파일 (적용하면 여기만 바뀜)
붙여 넣을 내용은 다른 창에서:  cat $DIR/df.txt $DIR/free.txt

눌러 볼 순서: 1 파티션 변경 → PXE 서버 localhost → 호스트 파일 Enter → 부팅 방식 "둘 다" → 화면 안내를 따라 F12(다음) → 적용은 yes
파티션 화면: 칸에서 바로 입력 (←→ 마운트↔크기, Tab 표↔설정). 크기는 단위 없으면 G, MB 는 M (예: 500M)
원복: kspart 메뉴의 2.  다시 열기: bash $0 keep   지우기: bash $0 clean

EOF
printf '준비됐으면 Enter: '
read -r _ || true

GOSH_PXE_SERVERS=localhost GOSH_PXE_TFTP="$DIR/tftp" GOSH_SSH_JUMP= GOSH_PXE_ACCOUNT= "$KSPART" "$DIR/hosts" || true

echo
echo "바뀐 PXE 파일 확인:  grep -r 'ks=' $DIR/tftp"
echo "지우기:  bash $0 clean"
