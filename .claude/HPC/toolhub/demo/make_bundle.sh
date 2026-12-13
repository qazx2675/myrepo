#!/bin/bash
# make_bundle.sh - build toolhub_os8 and the demo bundle (run on the build host .58).
# usage: bash demo/make_bundle.sh            (from any folder; the source is the parent of demo/)
#
# Steps: go vet, go test, GOOS=windows go vet, static build (Go 1.26.5, CGO_ENABLED=0),
#        Go benchmark (plan 9 "one full frame of 1000 rows" target, result shipped as bench.txt),
#        then toolhub_demo.tar.gz with /tmp/test.sh and /tmp/toolhub_demo/... inside.
# The archive holds only the members tmp/test.sh and tmp/toolhub_demo (no "tmp/" entry),
# so extracting it as root never changes the mode of /tmp.
#
# Deploy to .60 (one line, from .58):
#   scp toolhub_demo.tar.gz root@192.168.0.60:/root/ && ssh root@192.168.0.60 'tar -C / -xf /root/toolhub_demo.tar.gz'
# Then on .60:  bash /tmp/test.sh   (or: auto | big | clean)
set -u
export PATH=/usr/local/go/bin:$PATH
export CGO_ENABLED=0
SRC=$(cd "$(dirname "$(readlink -f "$0")")/.." && pwd)
cd "$SRC" || exit 1

GOV=$(go version 2>/dev/null)
case "$GOV" in
    *go1.26.5*) ;;
    *) echo "error: Go 1.26.5 needed at /usr/local/go/bin, found: ${GOV:-none}" >&2; exit 1 ;;
esac

echo "== go vet";               go vet ./... || exit 1
echo "== go test";              go test -count=1 ./... || exit 1
echo "== GOOS=windows go vet";  GOOS=windows go vet ./... || exit 1
echo "== build";                go build -trimpath -ldflags "-s -w" -o toolhub_os8 . || exit 1
echo "== benchmark"
go test -run '^$' -bench 'FullFrame1000|MoveDown1000|SearchKey1000' -benchmem -count 3 . > bench.txt 2>&1 || {
    cat bench.txt; exit 1; }
grep '^Benchmark' bench.txt
echo "== test binary for the benchmark on the target host (perf_check.py runs it there)"
go test -c -o toolhub_bench.test . || exit 1

STAGE=$(mktemp -d /tmp/toolhub_bundle.XXXXXX) || exit 1
trap 'rm -rf "$STAGE"' EXIT
B=$STAGE/tmp/toolhub_demo
mkdir -p "$B/profile.d" "$B/test/oldmn" "$B/testdata" || exit 1
cp toolhub_os8 mn.sh install.sh recommend.conf.sample recommend.default.conf bench.txt "$B/" || exit 1
cp profile.d/mn.csh profile.d/mn.sh "$B/profile.d/" || exit 1
cp test/integ_check.py test/perf_check.py test/gen_big.sh test/parity.sh test/install_test.sh \
   test/pty_smoke.py toolhub_bench.test "$B/test/" || exit 1
cp test/oldmn/mn test/oldmn/dir.conf.sample "$B/test/oldmn/" || exit 1
cp testdata/*.conf "$B/testdata/" || exit 1
{
    echo "built: $(date '+%F %T') on $(hostname) with $GOV"
    echo "sha256 toolhub_os8: $(sha256sum toolhub_os8 | cut -d' ' -f1)"
} > "$B/BUILD_INFO"
cp demo/test.sh "$STAGE/tmp/test.sh" || exit 1
chmod 755 "$STAGE/tmp/test.sh" "$B/toolhub_os8" "$B/mn.sh" "$B/install.sh" "$B"/test/*.sh "$B"/test/*.py "$B/test/oldmn/mn"
chmod 755 "$B" "$B/profile.d" "$B/test" "$B/test/oldmn" "$B/testdata"

tar --numeric-owner --owner=0 --group=0 -C "$STAGE" -czf "$SRC/toolhub_demo.tar.gz" tmp/test.sh tmp/toolhub_demo || exit 1
echo "== bundle: $SRC/toolhub_demo.tar.gz"
tar -tzf "$SRC/toolhub_demo.tar.gz" | sed 's/^/   /'
