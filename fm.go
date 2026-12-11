// fm.go - Fabric Manager 설치: 대상 판정, rpm 파일 찾기·전송, 드라이버 설치 뒤 설치 (PLAN.md 12)
package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// FM 설치 제한시간
const fmTimeout = 15 * time.Minute

// 이 계열부터 FM 은 버전 번호가 드라이버와 다른 nvidia-fabricmanager-direct 패키지다.
// 파일 이름으로 짝을 알 수 없으므로 같은 드라이버 버전의 로컬 저장소 rpm 안에 든 것만 쓴다.
const fmDirectBranch = 620

// fmDirect 는 드라이버 버전 ver 의 FM 이 nvidia-fabricmanager-direct 인지 본다.
func fmDirect(ver string) bool {
	n := verNums(ver)
	return len(n) > 0 && n[0] >= fmDirectBranch
}

// fmPkgPrefix 는 저장소 rpm 안에서 찾을 FM rpm 파일 이름 앞부분이다. 바로 뒤에 숫자가 와야 한다(-devel 제외).
func fmPkgPrefix(ver string) string {
	if fmDirect(ver) {
		return "nvidia-fabricmanager-direct-"
	}
	return "nvidia-fabricmanager-" + ver + "-"
}

// isFMPkg 는 name 이 prefix 로 시작하는 FM 본체 rpm 인지 본다(-devel 등 제외).
func isFMPkg(name, prefix string) bool {
	rest, ok := strings.CutPrefix(name, prefix)
	return ok && rest != "" && rest[0] >= '0' && rest[0] <= '9' && strings.HasSuffix(rest, ".x86_64.rpm")
}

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

// fmRepoPrefix 는 NVIDIA 드라이버 로컬 저장소 rpm 의 파일 이름 앞부분이다. 이 안에 FM rpm 이 들어 있다.
const fmRepoPrefix = "nvidia-driver-local-repo-"

// fmRepoName 은 드라이버 로컬 저장소 rpm 파일 이름이다.
func fmRepoName(ver, osMajor string) string {
	return fmRepoPrefix + "rhel" + osMajor + "-" + ver + "-1.0-1.x86_64.rpm"
}

// findRepo 는 dir 에서 드라이버 버전과 OS 메이저가 맞는 로컬 저장소 rpm 을 찾는다. 없으면 "".
func findRepo(dir, ver, osMajor string) string {
	m, _ := filepath.Glob(filepath.Join(dir, fmRepoPrefix+"rhel"+osMajor+"-"+ver+"-*.x86_64.rpm"))
	if len(m) == 0 {
		return ""
	}
	sort.Strings(m)
	return filepath.Base(m[len(m)-1])
}

// findFMSource 는 FM 을 얻을 파일(FM rpm 또는 로컬 저장소 rpm)을 찾는다.
// RHEL8·9 는 FM rpm 을 서로 설치할 수 있어, 서버 OS 와 같은 것이 없으면 다른 쪽을 쓴다.
// 620 계열부터는 따로 둔 FM rpm 은 짝을 알 수 없어 로컬 저장소 rpm 만 찾는다.
func findFMSource(dir, ver, osMajor string) string {
	if osMajor == "" {
		return ""
	}
	majors := []string{osMajor}
	switch osMajor {
	case "8":
		majors = append(majors, "9")
	case "9":
		majors = append(majors, "8")
	}
	for _, m := range majors {
		if fmDirect(ver) {
			if n := findRepo(dir, ver, m); n != "" {
				return n
			}
			continue
		}
		if n := findFM(dir, ver, m); n != "" {
			return n
		}
		if n := findRepo(dir, ver, m); n != "" {
			return n
		}
	}
	return ""
}

// extractFM 은 로컬 저장소 rpm 에서 FM rpm 만 관리 서버의 임시 디렉토리에 꺼내 그 경로를 돌려준다.
func extractFM(cfg *Config, repo, ver string) (string, error) {
	return cfg.fmx.get(repo, func() (string, error) {
		abs, err := filepath.Abs(repo)
		if err != nil {
			return "", err
		}
		d, err := os.MkdirTemp("", "gpu_install_fm.")
		if err != nil {
			return "", err
		}
		cfg.addTmp(d)
		ctx, cancel := context.WithTimeout(context.Background(), fmTimeout)
		defer cancel()
		prefix := fmPkgPrefix(ver)
		c := exec.CommandContext(ctx, "bash", "-c", `set -o pipefail; rpm2cpio "$1" | cpio -idm --quiet "$2"`,
			"bash", abs, "*"+prefix+"[0-9]*.x86_64.rpm")
		c.Dir = d
		var msg bytes.Buffer
		c.Stdout, c.Stderr = &msg, &msg
		if err := runChild(c); err != nil {
			return "", fmt.Errorf("%s 풀기 실패: %v %s", filepath.Base(repo), err, strings.TrimSpace(msg.String()))
		}
		var found []string
		filepath.WalkDir(d, func(p string, e fs.DirEntry, err error) error {
			if err == nil && !e.IsDir() && isFMPkg(e.Name(), prefix) {
				found = append(found, p)
			}
			return nil
		})
		switch len(found) {
		case 0:
			return "", fmt.Errorf("%s 안에 %s<버전> rpm 이 없습니다", filepath.Base(repo), prefix)
		case 1:
			return found[0], nil
		}
		return "", fmt.Errorf("%s 안에 FM rpm 이 여러 개라 고를 수 없습니다: %s", filepath.Base(repo), baseNames(found))
	})
}

// baseNames 는 경로들의 파일 이름을 공백으로 잇는다.
func baseNames(ps []string) string {
	var b []string
	for _, p := range ps {
		b = append(b, filepath.Base(p))
	}
	return strings.Join(b, " ")
}

// fmFile 은 t 에 설치할 FM rpm 또는 로컬 저장소 rpm 파일 이름이다. 자동 설치할 수 없으면 name 은 "" 이고 need 에 "FM 필요 ..." 안내를 넣는다.
func fmFile(dir string, t *Target) (name, need string) {
	osMajor := t.Status.OSMajor
	if osMajor == "" {
		osMajor = "<OS 메이저>"
	}
	if name = findFMSource(dir, t.Version, t.Status.OSMajor); name == "" && fmDirect(t.Version) {
		return "", fmt.Sprintf("FM 필요: %s (%d 계열부터 FM 은 이 안의 nvidia-fabricmanager-direct 로 설치)", fmRepoName(t.Version, osMajor), fmDirectBranch)
	}
	if name == "" {
		return "", "FM 필요: " + fmFileName(t.Version, "1", osMajor) + " 또는 " + fmRepoName(t.Version, osMajor)
	}
	return name, ""
}

// fmWanted 는 이번에 드라이버와 함께 FM 을 설치할 서버인지 본다.
func fmWanted(t *Target) bool {
	return t.Fail == "" && t.Skip == "" && (t.FixFM || !t.DcgmOnly && !t.RemoveOnly) && t.Status.GPUs > 0 && needFM(t.Status)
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

// PrintFM 은 FM 대상인데 자동 설치할 수 없는 서버(rpm 파일 없음)를 확인 질문 전에 알린다.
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
	local := filepath.Join(cfg.AutofsPath, name)
	remote := path.Join(cfg.AutofsPath, name)
	fromRepo := strings.HasPrefix(name, fmRepoPrefix)
	if fromRepo {
		l.say("%s 에서 Fabric Manager rpm 을 꺼냅니다", name)
		p, err := extractFM(cfg, local, t.Version)
		if err != nil {
			t.Fail = "fm extract failed"
			l.say("fail: %v", err)
			return false
		}
		local, name = p, filepath.Base(p)
	}
	// 저장소에서 꺼낸 파일은 관리 서버에만 있으므로 mount 서버에도 보낸다.
	if t.Method == methodMount && !fromRepo {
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

// fmRepoInstall 은 의존 패키지까지 설치되도록 repo 를 잠시 켜고(enabled=1) dnf 로 "$f" 를 설치한 뒤 바로 되돌린다.
// repo 가 없거나 닿지 않으면 넘어가고, 뒤의 rpm -Uvh 가 설치한다. 복구 방식은 dcgmMountScript 와 같다.
func fmRepoInstall(repo string) string {
	return `(
repo=` + shQuote(repo) + `
orig="$repo.gpu_install.orig"
[ -f "$repo" ] || exit 0
[ -f "$orig" ] || cp -p "$repo" "$orig" || { echo "GI_SAY=rhel.repo 를 백업하지 못해 저장소 없이 설치합니다"; exit 0; }
restore() {
  trap '' INT TERM HUP PIPE
  if cat "$orig" > "$repo" && rm -f "$orig"; then echo "GI_REPO_RESTORED=1"; else echo "GI_REPO_RESTORED=0"; fi
}
trap restore EXIT
trap 'exit 130' INT TERM HUP PIPE
sed -i 's/^\([[:space:]]*enabled[[:space:]]*=[[:space:]]*\)0/\11/' "$repo"
ids=$(sed -n 's/^[[:space:]]*\[\([^]]*\)\].*/\1/p' "$repo" | paste -sd, -)
[ -n "$ids" ] || exit 0
dnf install -y --setopt=skip_if_unavailable=True --disablerepo='*' --enablerepo="$ids" "$f" ||
  echo "GI_SAY=dnf 설치에 실패해 rpm 으로 설치합니다"
)
`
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
# 620 계열 FM(-direct)은 libnvidia-fmdrv.so.1 을 요구하지만 .run 드라이버는 rpm DB 에 없으므로,
# 라이브러리가 실제로 있을 때만 --nodeps 로 설치한다. 없으면 이전 FM 을 지우기 전에 멈춘다.
nodeps=""
if rpm -qp --requires "$f" | grep -q '^libnvidia-fmdrv\.so'; then
  ldconfig -p | grep -q 'libnvidia-fmdrv\.so\.1 ' || { echo "GI_WHY=드라이버에 libnvidia-fmdrv.so.1 이 없어 FM 을 설치할 수 없습니다"; exit 1; }
  nodeps=--nodeps
fi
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
nvra=$(rpm -qp "$f")
` + fmRepoInstall(rhelRepo) + `rpm -q "$nvra" >/dev/null 2>&1 || rpm -Uvh --oldpackage --replacepkgs $nodeps "$f" || { echo "GI_WHY=FM rpm 설치 실패"; exit 1; }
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
	if strings.Contains(out, "GI_REPO_RESTORED=0") {
		l.say("경고: %s 를 원래 값으로 되돌리지 못했습니다. 대상에서 enabled 값을 확인하세요", rhelRepo)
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
