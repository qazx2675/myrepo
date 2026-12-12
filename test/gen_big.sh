#!/bin/bash
# gen_big.sh - large test data for the toolhub performance test (plan 9 / 12).
# usage: bash test/gen_big.sh <outdir>
#   writes <outdir>/dir.conf       1000 items (path + plain mix), 40 sections (some [a/b] sub-sections),
#                                  Hangul descriptions, some continuation lines
#          <outdir>/recommend.conf 50 tools x 20 tasks (every tool links to a dir.conf item)
#   and makes the folders of the path items under <outdir>/tools (so `mn` moves work in the big demo).
# Output is deterministic (no random numbers). Description length: 2..5 Hangul words (about 10..35 columns),
# like the descriptions of the sample dir.conf.
set -u
OUT="${1:-}"
[ -n "$OUT" ] || { echo "usage: $0 <outdir>" >&2; exit 2; }
mkdir -p "$OUT" || exit 1
OUT=$(cd "$OUT" && pwd)
export LC_ALL=en_US.UTF-8 2>/dev/null

awk -v out="$OUT" '
BEGIN {
    nw = split("설치 점검 스크립트 계산노드 스토리지 네트워크 드라이버 설정 백업 복구 모니터링 로그 수집 " \
               "배포 계정 권한 커널 패키지 업데이트 확인 보고서 자동 일괄 원격 노드 상태 성능 부하 시험 " \
               "환경 변수 디렉토리 정리 전환 이미지 템플릿 인벤토리 서버 관리 도구", W, " ")
    nsec = 40; per = 25
    conf = out "/dir.conf"; rec = out "/recommend.conf"; dirs = out "/.dirs"
    print "# toolhub 성능 시험용 큰 dir.conf (gen_big.sh 생성, 1000 항목)" > conf
    print "# toolhub 성능 시험용 recommend.conf (gen_big.sh 생성, 50 툴 x 20 작업)" > rec
    printf "" > dirs
    n = 0; ntool = 0
    for (s = 1; s <= nsec; s++) {
        if (s % 5 == 0) sec = sprintf("그룹%02d/하위 %s", s - 1, W[(s % nw) + 1])
        else            sec = sprintf("그룹%02d %s", s, W[(s * 3 % nw) + 1])
        printf "\n[%s]\n", sec >> conf
        for (k = 0; k < per; k++) {
            i = n++
            words = 2 + (i % 4)
            d = ""
            for (j = 0; j < words; j++) d = d (j ? " " : "") W[((i * 7 + j * 11 + s) % nw) + 1]
            istool = (i % 20 == 0)
            if (i % 3 == 2) {                         # plain item
                name = istool ? sprintf("tool_%04d", i) : sprintf("cmd_%04d", i)
                line = name " | " d " (명령 예: " name " -h)"
            } else {                                  # path item
                leaf = istool ? sprintf("tool_%04d", i) : sprintf("dir_%04d", i)
                p = sprintf("%s/tools/g%02d/%s", out, s, leaf)
                line = p " | " d
                print p >> dirs
            }
            print line >> conf
            if (i % 10 == 4) {                        # continuation lines
                print "    " W[(i % nw) + 1] " " W[((i + 5) % nw) + 1] " 관련 추가 설명 줄" >> conf
                if (i % 30 == 4) print "\t두 번째 설명 줄: " W[((i + 9) % nw) + 1] " 확인" >> conf
            }
            if (istool && ntool < 50) {
                ntool++
                tname = (i % 3 == 2) ? sprintf("tool_%04d", i) : leaf
                printf "\n[%s]\n", tname >> rec
                for (q = 1; q <= 20; q++) {
                    printf "Q %s 작업 %d: %s %s 하려면?\n", tname, q, W[((q * 5 + i) % nw) + 1], W[((q * 3 + i + 1) % nw) + 1] >> rec
                    printf "A %s --mode %d -w hosts.txt \"%s\"\n", tname, q, "uptime" >> rec
                    if (q % 4 == 0) printf "A %s --report /tmp/%s_%d.txt\n", tname, tname, q >> rec
                    printf "D -w 는 호스트 목록 파일, --mode %d 는 %s 단계\n", q, W[((q + i) % nw) + 1] >> rec
                }
            }
        }
    }
    close(conf); close(rec); close(dirs)
    if (n != 1000 || ntool != 50) { print "gen_big: wrong counts " n " " ntool > "/dev/stderr"; exit 1 }
}' || exit 1

# folders of the path items (only under <outdir>)
tr '\n' '\0' < "$OUT/.dirs" | xargs -0 mkdir -p || exit 1
rm -f "$OUT/.dirs"
echo "gen_big: $OUT/dir.conf (1000 items), $OUT/recommend.conf (50 tools x 20 tasks)"
