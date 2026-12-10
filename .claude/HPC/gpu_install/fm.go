// fm.go - Fabric Manager 설치: 대상 판정, rpm 파일 찾기·전송, 드라이버 설치 뒤 설치 (PLAN.md 12)
package main

import (
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// FM 설치 제한시간
const fmTimeout = 15 * time.Minute

// 이 계열부터는 fabricmanager 버전 번호가 드라이버와 달라 자동 설치하지 않는다.
const fmManualBranch = 620

// needFM 은 Fabric Manager 를 설치할 서버인지 본다: NVSwitch 장비이거나 기존에 fabricmanager 가 있던 서버.
// 이전 실행이 rpm 을 삭제하고 실패한 서버는 기록 파일(fmRecordFile)로 안다.
func needFM(st *HostStatus) bool {
	return st.NVSwitch || st.FabricManager != "" || len(st.RpmFM) > 0 || st.FMRecord
}

// fmFileName 은 FM rpm 파일 이름이다.
func fmFileName(ver, release, osMajor string) string {
	return "nvidia-fabricmanager-" + ver + "-" + release + ".el" + osMajor + ".x86_64.rpm"
}

// findFM 은 dir 에서 드라이버 버전과 OS 메이저가 맞는 FM rpm 을 찾는다. 여러 개면 릴리스가 가장 높은 것, 없으면 "".
func findFM(dir, ver, osMajor string) string {
	if osMajor == "" {
		return ""
	}
	re := regexp.MustCompile("^" + regexp.QuoteMeta("nvidia-fabricmanager-"+ver+"-") + `([^-]+)` +
		regexp.QuoteMeta(".el"+osMajor+".x86_64.rpm") + "$")
	es, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	name, rel := "", ""
	for _, e := range es {
		m := re.FindStringSubmatch(e.Name())
		if m != nil && !e.IsDir() && (name == "" || rpmVerCmp(m[1], rel) > 0) {
			name, rel = e.Name(), m[1]
		}
	}
	return name
}

// fmFile 은 t 에 설치할 FM rpm 파일 이름이다. 자동 설치할 수 없으면 name 은 "" 이고 need 에 "FM 필요 ..." 안내를 넣는다.
func fmFile(dir string, t *Target) (name, need string) {
	osMajor := t.Status.OSMajor
	if osMajor == "" {
		osMajor = "<OS 메이저>"
	}
	if n := verNums(t.Version); len(n) > 0 && n[0] >= fmManualBranch {
		return "", fmt.Sprintf("FM 필요: nvidia-fabricmanager-<FM버전>-<릴리스>.el%s.x86_64.rpm 직접 설치(%d 계열부터 드라이버와 버전이 다름)", osMajor, fmManualBranch)
	}
	if name = findFM(dir, t.Version, t.Status.OSMajor); name == "" {
		return "", "FM 필요: " + fmFileName(t.Version, "1", osMajor)
	}
	return name, ""
}

// fmWanted 는 이번에 드라이버와 함께 FM 을 설치할 서버인지 본다.
func fmWanted(t *Target) bool {
	return t.Fail == "" && t.Skip == "" && !t.DcgmOnly && !t.RemoveOnly && t.Status.GPUs > 0 && needFM(t.Status)
}

// anyFM 은 FM 을 설치할 서버가 있는지 본다.
func anyFM(ts []*Target) bool {
	for _, t := range ts {
		if fmWanted(t) {
			return true
		}
	}
	return false
}

// PrintFM 은 FM 대상인데 자동 설치할 수 없는 서버(rpm 파일 없음, 620 이상)를 확인 질문 전에 알린다.
func PrintFM(out io.Writer, dir string, ts []*Target) {
	hosts := map[string][]string{}
	for _, t := range ts {
		if !fmWanted(t) {
			continue
		}
		if _, need := fmFile(dir, t); need != "" {
			hosts[need] = append(hosts[need], t.Host)
		}
	}
	if len(hosts) == 0 {
		return
	}
	var needs []string
	for n := range hosts {
		needs = append(needs, n)
	}
	sort.Strings(needs)
	fmt.Fprintf(out, yellow+"[안내] Fabric Manager 를 설치할 수 없는 서버가 있습니다. 드라이버는 설치합니다. 필요한 rpm 은 %s 에 넣으면 됩니다(-1 은 릴리스 번호라 다를 수 있음):\n", dir)
	for _, n := range needs {
		fmt.Fprintf(out, "  %s (%s)\n", n, strings.Join(hosts[n], " "))
	}
	fmt.Fprint(out, reset)
}

// prepareFM 은 드라이버를 건드리기 전에 FM rpm 을 대상 서버에서 쓸 수 있게 한다.
// mount 방식이어도 대상 서버에서 파일을 읽지 못하면 이 파일만 scp 로 보낸다. 실패하면 t.Fail 을 채우고 false.
// 파일이 없으면 t.fmNeed 만 채우고 드라이버 설치는 계속한다.
func prepareFM(cfg *Config, t *Target, l *hostLog) bool {
	if !needFM(t.Status) {
		return true
	}
	name, need := fmFile(cfg.AutofsPath, t)
	if need != "" {
		t.fmNeed = need
		l.say("%s (드라이버만 설치합니다)", need)
		return true
	}
	remote := path.Join(cfg.AutofsPath, name)
	if t.Method == methodMount {
		_, rc := l.run(cfg, "FM 파일 확인", "timeout 10 head -c 1 "+shQuote(remote)+" >/dev/null", shortTimeout)
		switch {
		case rc == 0:
			t.fmRun = remote
			return true
		case rc < 0:
			t.Fail = "fm file check result unknown"
			l.say("fail: FM 파일 확인 결과를 받지 못했습니다")
			return false
		}
		l.say("대상 서버에서 %s 를 읽지 못해 scp 로 보냅니다", remote)
	}
	local := filepath.Join(cfg.AutofsPath, name)
	l.say("scp: %s → %s/", local, remoteTmp)
	if _, rc := l.run(cfg, "임시 디렉토리", "mkdir -p "+remoteTmp, shortTimeout); rc != 0 {
		t.Fail = "mkdir " + remoteTmp + " failed"
		l.say("fail: %s", t.Fail)
		return false
	}
	if err := copyFile(cfg, local, t.Host, remoteTmp, installTimeout); err != nil {
		l.write("scp 오류: " + err.Error() + "\n")
		t.Fail = "fm scp failed"
		l.say("fail: FM rpm scp 실패 (%v)", err)
		return false
	}
	t.fmRun, t.fmSent = path.Join(remoteTmp, name), true
	return true
}

// cleanFM 은 scp 로 보낸 FM rpm 을 지운다.
func cleanFM(cfg *Config, t *Target, l *hostLog) {
	if t.fmSent {
		t.fmSent = false
		l.run(cfg, "FM 설치파일 삭제", "rm -f "+shQuote(t.fmRun), shortTimeout)
	}
}

// fmInstallScript 는 FM rpm(file)을 설치하고 서비스를 켠다.
// 이름이 다른 이전 FM 패키지는 fmRecordFile 에 적고 먼저 삭제한다. 서비스가 active 면 기록 파일을 지운다.
// start 가 false(NVSwitch 없음)면 서비스가 뜰 수 없으므로 패키지만 설치하고 서비스는 건드리지 않는다.
func fmInstallScript(file string, start bool) string {
	noStart := ""
	if !start {
		noStart = `echo "GI_SAY=NVSwitch 가 없어 nvidia-fabricmanager 서비스는 켜지 않습니다"
rm -f "$fm_rec"
exit 0
`
	}
	return `(
export LC_ALL=C
f=` + shQuote(file) + `
fm_rec=` + fmRecordFile + `
new=$(rpm -qp --qf '%{NAME}\n' "$f") || { echo "GI_WHY=FM rpm 파일을 읽지 못했습니다 ($f)"; exit 1; }
old=""
for n in $(rpm -qa --qf '%{NAME}\n' | sort -u); do
  case "$n" in
    "$new") ;;
    nvidia-fabricmanager*|nvidia-fabric-manager*|cuda-drivers-fabricmanager*) old="$old $n" ;;
  esac
done
if [ -n "$old" ]; then
  echo "GI_SAY=이름이 다른 이전 FM 패키지를 삭제합니다:$old"
  mkdir -p "${fm_rec%/*}" && rpm -q $old >>"$fm_rec" || { echo "GI_WHY=fabricmanager 기록 실패 ($fm_rec)"; exit 1; }
  rpm -e --allmatches $old || rpm -e --nodeps --allmatches $old || { echo "GI_WHY=이전 FM 패키지 삭제 실패:$old"; exit 1; }
fi
rpm -Uvh --oldpackage --replacepkgs "$f" || { echo "GI_WHY=FM rpm 설치 실패"; exit 1; }
` + noStart + `systemctl daemon-reload
systemctl enable nvidia-fabricmanager || { echo "GI_WHY=systemctl enable nvidia-fabricmanager 실패"; exit 1; }
if ! { timeout 300 systemctl restart nvidia-fabricmanager && systemctl is-active --quiet nvidia-fabricmanager; }; then
  journalctl -u nvidia-fabricmanager -n 20 --no-pager
  echo "GI_WHY=nvidia-fabricmanager 서비스가 active 가 아닙니다"
  exit 1
fi
rm -f "$fm_rec"
exit 0
)`
}

// installFM 은 드라이버 설치·확인 뒤 FM 을 설치한다. 파일이 없으면 결과에 "FM 필요" 만 남기고 true,
// 설치에 실패하면 t.Fail 을 채우고 false(드라이버는 성공).
func installFM(cfg *Config, t *Target, l *hostLog) bool {
	if t.fmRun == "" {
		t.FMNote = t.fmNeed
		return true
	}
	l.say("Fabric Manager 설치 중 (%s)", path.Base(t.fmRun))
	out, rc := l.run(cfg, "Fabric Manager 설치", fmInstallScript(t.fmRun, t.Status.NVSwitch), fmTimeout)
	for _, line := range strings.Split(out, "\n") {
		if v, ok := strings.CutPrefix(line, "GI_SAY="); ok {
			l.say("  %s", v)
		}
	}
	if rc < 0 {
		t.Fail = "fm install result unknown"
		l.say("fail: Fabric Manager 설치 결과를 받지 못했습니다. 설치가 아직 실행 중일 수 있습니다(대상 서버를 확인하세요)")
		return false
	}
	cleanFM(cfg, t, l)
	if rc != 0 {
		t.Fail = "fm install failed"
		l.say("fail: Fabric Manager 를 설치하지 못했습니다(rc=%d, 드라이버는 설치됨)", rc)
		l.sayWhy(out)
		return false
	}
	if !t.Status.NVSwitch {
		t.FMNote = "FM 설치(NVSwitch 없음, 서비스 안 켬)"
		l.say("Fabric Manager 설치 완료 (NVSwitch 가 없어 서비스는 켜지 않음)")
		return true
	}
	t.FMNote = "FM 설치"
	l.say("Fabric Manager 설치 완료 (nvidia-fabricmanager active)")
	return true
}
