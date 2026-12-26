package kspart

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// Kickstart 는 원본 kickstart 에서 읽은 파티션 구성이다.
type Kickstart struct {
	Parts    []Part   // 표에 보이는 part 줄(swap 제외). Rest 가 하나가 아닐 수 있으니 화면에서 고르게 한다
	Disk     string   // 설치 디스크. 원본이 디스크를 정하지 않으면 ""
	SwapMiB  []int64  // 원본 swap 줄의 크기
	SwapAuto bool     // --recommended, --hibernation, --grow 로 크기가 정해지는 swap 줄이 있음
	Kept     []string // 표에 없지만 남는 part 줄(biosboot, 다른 디스크 등)

	doc ksDoc
}

// Layout 은 사용자가 정한 새 구성이다.
type Layout struct {
	Parts []Part // Disk 는 "" 또는 Layout.Disk 와 같아야 한다
	Swap  Swap   // 빈 값은 원본 유지
	Disk  string // "" 이면 원본 디스크
}

// ksLine 은 명령 줄 하나다.
type ksLine struct {
	idx   int
	cmd   string
	toks  []token
	opts  map[string]ksOpt
	mount string // part 줄만
	disk  string // part 줄만: ondisk 또는 onpart 의 디스크
	size  int64
}

// ksOpt 는 옵션 하나의 위치다. [start,end) 는 옵션 전체, [vs,ve) 는 값이다.
type ksOpt struct {
	start, end, vs, ve int
	val                string
}

// ksBody 는 디스크 이름이 남았는지 볼 줄이다. section 이 "" 이면 명령 줄이다.
type ksBody struct {
	idx     int
	section string
	text    string
}

type ksDoc struct {
	lines             []physLine
	rows, swaps, kept []ksLine
	diskCmds          []ksLine // ignoredisk, clearpart, bootloader
	body              []ksBody
}

const (
	minPartMiB = 50 // 표에서 고친 행의 최소 크기. --size=1 --grow 행이 1M 고정으로 바뀌는 실수를 막는다
	maxPartMiB = 1 << 40
)

var (
	diskNameRe = regexp.MustCompile(`^(?:(?:sd|hd|vd)[a-z]+|nvme[0-9]+n[0-9]+)$`)
	ksCmdRe    = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	fstypeRe   = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
	// %pre 가 파티션을 만들거나 kickstart 를 고칠 수 있는 낱말. 확실하지 않으면 거부한다.
	preDangerRe = regexp.MustCompile(`(?:^|[^A-Za-z0-9_])(?:part|partition|autopart|reqpart|clearpart|ignoredisk|volgroup|logvol|raid|btrfs|parted|sgdisk|gdisk|cgdisk|fdisk|sfdisk|cfdisk|partx|pvcreate|vgcreate|lvcreate|mdadm|mkswap|mkfs|ks\.cfg)(?:[^A-Za-z0-9_]|$)`)

	ksSections = map[string]bool{"%pre": true, "%pre-install": true, "%post": true, "%packages": true, "%addon": true,
		"%anaconda": true, "%onerror": true, "%traceback": true, "%certificate": true}
	// 표로 나타낼 수 없는 파티션 명령
	ksRefuseCmds = map[string]bool{"autopart": true, "reqpart": true, "volgroup": true, "logvol": true, "raid": true,
		"btrfs": true, "mount": true, "dmraid": true, "multipath": true, "upgrade": true}
	ksDiskCmds = map[string][]string{
		"ignoredisk": {"only-use", "drives"},
		"clearpart":  {"drives", "list"},
		"bootloader": {"boot-drive", "driveorder"},
	}
	// anaconda 가 따로 마운트할 수 없게 막는 위치
	badMounts = map[string]bool{"/bin": true, "/sbin": true, "/lib": true, "/lib64": true, "/etc": true, "/root": true,
		"/mnt": true, "/dev": true, "/proc": true, "/sys": true, "/run": true}

	// part 옵션. true 는 값이 있는 옵션이다. 여기에 없는 옵션은 뜻을 모르므로 거부한다.
	partOpts = map[string]bool{
		"size": true, "maxsize": true, "ondisk": true, "ondrive": true, "onpart": true, "usepart": true,
		"fstype": true, "type": true, "fsoptions": true, "label": true, "fsprofile": true, "mkfsoptions": true,
		"passphrase": true, "escrowcert": true, "cipher": true, "luks-version": true, "pbkdf": true,
		"pbkdf-memory": true, "pbkdf-time": true, "pbkdf-iterations": true, "bytes-per-inode": true,
		"grow": false, "asprimary": false, "noformat": false, "recommended": false, "hibernation": false,
		"encrypted": false, "backuppassphrase": false, "active": false,
	}
	optAlias = map[string]string{"ondrive": "ondisk", "usepart": "onpart", "type": "fstype"}
)

// parseOpts 는 --name=값, --name 값, --name 을 읽는다. strict 가 아니면 모르는 옵션을 건너뛴다.
func parseOpts(s string, toks []token, known map[string]bool, strict bool) (map[string]ksOpt, []string, error) {
	opts := map[string]ksOpt{}
	var pos []string
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		raw := s[t.start:t.end]
		if !strings.HasPrefix(raw, "--") {
			if strict && strings.HasPrefix(t.val, "-") {
				return nil, nil, fmt.Errorf("모르는 인자입니다: %s", raw)
			}
			pos = append(pos, t.val)
			continue
		}
		name, eqAt := raw[2:], strings.IndexByte(raw, '=')
		if eqAt >= 0 {
			name = raw[2:eqAt]
		}
		takes, ok := known[name]
		if !ok {
			if strict {
				return nil, nil, fmt.Errorf("모르는 옵션입니다: --%s", name)
			}
			continue
		}
		if a := optAlias[name]; a != "" {
			name = a
		}
		if _, dup := opts[name]; dup {
			return nil, nil, fmt.Errorf("옵션이 두 번 있습니다: --%s", name)
		}
		o := ksOpt{start: t.start, end: t.end}
		switch {
		case !takes && eqAt >= 0:
			return nil, nil, fmt.Errorf("값이 없어야 하는 옵션입니다: %s", raw)
		case takes && eqAt >= 0:
			o.vs, o.ve = t.start+eqAt+1, t.end
			o.val = t.val[eqAt+1:]
		case takes:
			if i++; i == len(toks) || strings.HasPrefix(toks[i].val, "-") {
				return nil, nil, fmt.Errorf("옵션에 값이 없습니다: %s", raw)
			}
			o.vs, o.ve, o.end, o.val = toks[i].start, toks[i].end, toks[i].end, toks[i].val
		}
		if takes && o.val == "" {
			return nil, nil, fmt.Errorf("옵션에 값이 없습니다: --%s", name)
		}
		opts[name] = o
	}
	return opts, pos, nil
}

func plainDisk(v string) (string, bool) {
	v = strings.TrimPrefix(v, "/dev/")
	return v, diskNameRe.MatchString(v)
}

func optMiB(o ksOpt) (int64, error) {
	v, err := strconv.ParseInt(o.val, 10, 64)
	if err != nil || v < 0 || v > maxPartMiB || strings.HasPrefix(o.val, "+") {
		return 0, fmt.Errorf("크기를 읽지 못했습니다: %q", o.val)
	}
	return v, nil
}

func (l ksLine) has(name string) bool { _, ok := l.opts[name]; return ok }

// parsePart 는 part 줄을 읽어 rows, swaps, kept 중 하나에 넣는다.
func (d *ksDoc) parsePart(l ksLine, text string) error {
	opts, pos, err := parseOpts(text, l.toks[1:], partOpts, true)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return errors.New("part 줄의 마운트 위치가 하나가 아닙니다")
	}
	l.opts, l.mount = opts, pos[0]
	fstype := strings.ToLower(opts["fstype"].val)
	switch fstype {
	case "lvmpv", "mdmember", "btrfs":
		return fmt.Errorf("LVM/RAID/btrfs 파티션은 다루지 않습니다: %s", fstype)
	}
	if o, ok := opts["ondisk"]; ok {
		if l.disk, ok = plainDisk(o.val); !ok {
			return fmt.Errorf("디스크 이름을 확실히 알 수 없습니다: %q", o.val)
		}
	}
	if o, ok := opts["onpart"]; ok {
		m := diskRe.FindStringSubmatch("/dev/" + strings.TrimPrefix(o.val, "/dev/"))
		if m == nil || l.disk != "" {
			return fmt.Errorf("--onpart 를 확실히 읽지 못했습니다: %q", o.val)
		}
		l.disk = m[1] + m[2]
	} else if l.has("noformat") {
		return errors.New("--onpart 없이 --noformat 이 있습니다")
	}
	swap := l.mount == "swap"
	auto := l.has("recommended") || l.has("hibernation")
	if auto && !swap {
		return errors.New("swap 이 아닌 줄에 --recommended/--hibernation 이 있습니다")
	}
	if o, ok := opts["size"]; ok {
		if l.size, err = optMiB(o); err != nil {
			return err
		}
	}
	if !l.has("onpart") && !auto && (!l.has("size") || (l.size == 0 && !l.has("grow"))) {
		return errors.New("part 줄에 --size 가 없거나 0 입니다")
	}
	if o, ok := opts["maxsize"]; ok {
		v, err := optMiB(o)
		if err != nil {
			return err
		}
		if l.has("grow") { // 커져도 여기까지다
			if v < l.size {
				return errors.New("--maxsize 가 --size 보다 작습니다")
			}
			l.size = v
		}
	}
	switch {
	case swap:
		if l.has("onpart") {
			return errors.New("--onpart 를 쓰는 swap 줄은 다루지 않습니다")
		}
		d.swaps = append(d.swaps, l)
	case strings.HasPrefix(l.mount, "/"):
		if !ValidMount(l.mount) || path.Clean(l.mount) != l.mount {
			return fmt.Errorf("마운트 위치를 확실히 읽지 못했습니다: %q", l.mount)
		}
		if fstype == "swap" {
			return errors.New("마운트 위치가 있는 swap 줄입니다")
		}
		for _, o := range append(append([]ksLine(nil), d.rows...), d.kept...) {
			if o.mount == l.mount {
				return fmt.Errorf("같은 마운트의 part 줄이 두 번 있습니다: %s", l.mount)
			}
		}
		d.rows = append(d.rows, l)
	case l.mount == "biosboot" || l.mount == "prepboot" || l.mount == "appleboot" || (l.mount == "None" && fstype != "swap"):
		d.kept = append(d.kept, l)
	default:
		return fmt.Errorf("다루지 않는 part 줄입니다(LVM, RAID, btrfs 등): %s", l.mount)
	}
	return nil
}

func (l ksLine) rest() bool { return l.has("grow") && !l.has("maxsize") }

func (l ksLine) part(disk string) Part {
	return Part{Mount: l.mount, SizeMiB: l.size, Rest: l.rest(), Disk: disk}
}

// ParseKickstart 는 원본 kickstart 를 읽는다. 파티션을 확실히 알 수 없으면 RefuseError 다.
// 줄 해석은 pykickstart 와 같다: 섹션은 %end 로 닫고, 명령 줄에는 줄 이음이 없다.
func ParseKickstart(data []byte) (*Kickstart, error) {
	s := string(data)
	if strings.IndexByte(s, 0) >= 0 || strings.HasPrefix(s, "\ufeff") {
		return nil, refuse(0, "일반 텍스트 파일이 아닙니다(NUL 또는 BOM)")
	}
	// pykickstart 는 \n 말고 이런 문자에서도 줄을 나눈다. 섹션 경계가 달라질 수 있어 거부한다.
	if strings.ContainsAny(strings.ReplaceAll(s, "\r\n", "\n"), "\r\v\f\x1c\x1d\x1e\u0085\u2028\u2029") {
		return nil, refuse(0, "줄을 나누는 특수 문자(CR 단독 등)가 있습니다")
	}
	if _, err := SourceHeader(data); err != nil {
		return nil, err
	}
	ks := &Kickstart{}
	d := &ks.doc
	d.lines = splitLines(s)
	section := ""
	for i, pl := range d.lines {
		n := i + 1
		if isBlankOrComment(pl.text) {
			continue
		}
		word := strings.Fields(pl.text)[0]
		if word == "%include" || word == "%ksappend" {
			return nil, refuse(n, "%s 로 다른 파일을 읽어서 파티션을 확실히 알 수 없습니다", word)
		}
		if section != "" {
			if word == "%end" {
				section = ""
				continue
			}
			if ksSections[word] {
				return nil, refuse(n, "%s 섹션이 %%end 로 닫히지 않았습니다", section)
			}
			if strings.HasPrefix(section, "%pre") && preDangerRe.MatchString(pl.text) {
				return nil, refuse(n, "%s 가 파티션이나 kickstart 를 바꿀 수 있습니다: %q", section, strings.TrimSpace(pl.text))
			}
			d.body = append(d.body, ksBody{i, section, pl.text})
			continue
		}
		if hasControl(pl.text) {
			return nil, refuse(n, "명령 줄에 제어 문자가 있습니다")
		}
		if strings.HasSuffix(strings.TrimRight(pl.text, " \t"), `\`) {
			return nil, refuse(n, "kickstart 명령은 줄 이음(\\)을 지원하지 않습니다")
		}
		if ksSections[word] {
			section = word
			continue
		}
		if !ksCmdRe.MatchString(word) {
			return nil, refuse(n, "알 수 없는 줄입니다: %q", word)
		}
		if ksRefuseCmds[word] {
			return nil, refuse(n, "%s 명령이 있는 kickstart 는 다루지 않습니다", word)
		}
		d.body = append(d.body, ksBody{i, "", pl.text})
		names := ksDiskCmds[word]
		isPart := word == "part" || word == "partition"
		if !isPart && names == nil {
			continue
		}
		toks, _, err := tokenize(pl.text)
		if err != nil {
			return nil, refuse(n, "%v", err)
		}
		l := ksLine{idx: i, cmd: word, toks: toks}
		if isPart {
			err = d.parsePart(l, pl.text)
		} else {
			known := map[string]bool{}
			for _, name := range names {
				known[name] = true
			}
			l.opts, _, err = parseOpts(pl.text, toks[1:], known, false)
			d.diskCmds = append(d.diskCmds, l)
		}
		if err != nil {
			return nil, refuse(n, "%v", err)
		}
	}
	if section != "" {
		return nil, refuse(0, "%s 섹션이 %%end 로 닫히지 않았습니다", section)
	}
	if err := ks.resolveDisk(); err != nil {
		return nil, err
	}
	for _, l := range d.rows {
		ks.Parts = append(ks.Parts, l.part(ks.Disk))
	}
	for _, l := range d.swaps {
		ks.SwapMiB = append(ks.SwapMiB, l.size)
		ks.SwapAuto = ks.SwapAuto || l.has("recommended") || l.has("hibernation") || l.has("grow")
	}
	for _, l := range d.kept {
		ks.Kept = append(ks.Kept, strings.TrimSpace(d.lines[l.idx].text))
	}
	return ks, nil
}

// resolveDisk 는 / 가 있는 디스크를 설치 디스크로 정하고, 다른 디스크의 줄을 kept 로 옮긴다.
func (ks *Kickstart) resolveDisk() error {
	d := &ks.doc
	root := -1
	for i, l := range d.rows {
		if l.mount == "/" {
			root = i
		}
	}
	if root < 0 {
		return refuse(0, "/ 를 만드는 part 줄이 없습니다")
	}
	if d.rows[root].has("onpart") {
		return refuse(d.rows[root].idx+1, "/ 가 이미 있는 파티션(--onpart)을 씁니다")
	}
	ks.Disk = d.rows[root].disk
	// / 줄에 디스크가 없으면 하나로 정해진 ignoredisk, clearpart 를 본다.
	for _, name := range []string{"only-use", "drives"} {
		for _, l := range d.diskCmds {
			o, ok := l.opts[name]
			if ks.Disk != "" || !ok || (name == "drives" && l.cmd != "clearpart") {
				continue
			}
			if disk, ok := plainDisk(o.val); ok {
				ks.Disk = disk
			}
		}
	}
	for _, l := range append(append(append([]ksLine(nil), d.rows...), d.swaps...), d.kept...) {
		switch {
		case l.disk != "" && ks.Disk == "":
			return refuse(l.idx+1, "/ 의 디스크를 알 수 없는데 다른 줄에는 디스크가 있습니다")
		case l.has("onpart") && l.disk == ks.Disk:
			return refuse(l.idx+1, "설치 디스크의 이미 있는 파티션(--onpart)을 씁니다")
		case l.mount == "swap" && l.disk != "" && l.disk != ks.Disk:
			return refuse(l.idx+1, "swap 이 / 와 다른 디스크에 있습니다")
		}
	}
	var rows []ksLine
	for _, l := range d.rows {
		if l.disk != "" && l.disk != ks.Disk {
			d.kept = append(d.kept, l)
		} else {
			rows = append(rows, l)
		}
	}
	d.rows = rows
	return nil
}

// RootOnly 는 `Root 만` 선택이다: /boot, /boot/efi 를 남기고 / 가 남은 공간을 받는다.
func RootOnly(parts []Part) []Part {
	var out []Part
	for _, p := range parts {
		switch p.Mount {
		case "/boot", "/boot/efi":
			out = append(out, p)
		case "/":
			p.Rest = true
			out = append(out, p)
		}
	}
	return out
}

// Check 는 Preview 가 거부할 입력인지 미리 본다. 화면이 다음으로 넘기기 전에 쓴다.
func (ks *Kickstart) Check(lay Layout) error {
	if lay.Disk != "" {
		return ks.check(lay, lay.Disk)
	}
	return ks.check(lay, ks.Disk)
}

// check 는 새 구성이 원본에 쓸 수 있는지 본다. 오류는 모두 입력 오류다.
func (ks *Kickstart) check(lay Layout, target string) error {
	if lay.Disk != "" && !diskNameRe.MatchString(lay.Disk) {
		return fmt.Errorf("쓸 수 없는 디스크 이름입니다: %q", lay.Disk)
	}
	orig := map[string]Part{}
	for _, p := range ks.Parts {
		orig[p.Mount] = p
	}
	kept := map[string]bool{}
	for _, l := range ks.doc.kept {
		kept[l.mount] = strings.HasPrefix(l.mount, "/")
	}
	seen := map[string]bool{}
	rest := 0
	for _, p := range lay.Parts {
		o, old := orig[p.Mount]
		switch {
		case !ValidMount(p.Mount) || path.Clean(p.Mount) != p.Mount || badMounts[p.Mount]:
			return fmt.Errorf("쓸 수 없는 마운트 위치입니다: %q", p.Mount)
		case seen[p.Mount]:
			return fmt.Errorf("같은 마운트가 두 번 있습니다: %s", p.Mount)
		case kept[p.Mount]:
			return fmt.Errorf("%s 는 원본에서 다른 디스크에 있습니다", p.Mount)
		case p.Disk != "" && p.Disk != target:
			return fmt.Errorf("%s 의 디스크(%s)가 설치 디스크(%s)와 다릅니다", p.Mount, p.Disk, target)
		case p.Rest:
			rest++
		case p.SizeMiB > maxPartMiB || (p.SizeMiB < minPartMiB && !(old && !o.Rest && o.SizeMiB == p.SizeMiB)):
			return fmt.Errorf("%s 의 크기를 확인하세요: %dM", p.Mount, p.SizeMiB)
		}
		seen[p.Mount] = true
	}
	if !seen["/"] {
		return errors.New("/ 행이 필요합니다")
	}
	if rest != 1 {
		return fmt.Errorf("남은 공간을 받는 행은 하나여야 합니다(지금 %d개)", rest)
	}
	switch lay.Swap.Mode {
	case SwapKeep, SwapRemove:
	case SwapSet:
		if lay.Swap.SizeMiB <= 0 || lay.Swap.SizeMiB > swapMaxG*1024 {
			return fmt.Errorf("swap 크기를 확인하세요: %dM", lay.Swap.SizeMiB)
		}
	default:
		return errors.New("알 수 없는 swap 설정입니다")
	}
	return nil
}

// dropOpt 는 옵션을 앞 공백과 함께 지운다.
func dropOpt(text string, o ksOpt) edit {
	start := o.start
	for start > 0 && (text[start-1] == ' ' || text[start-1] == '\t') {
		start--
	}
	return edit{start, o.end, ""}
}

// editPart 는 part 줄에서 크기와 디스크만 고친다. size < 0 이면 크기를, disk 가 "" 이면 디스크를 두고 간다.
func editPart(text string, l ksLine, size int64, rest bool, disk string) string {
	var edits []edit
	tail := ""
	if size >= 0 {
		if o, ok := l.opts["size"]; ok {
			edits = append(edits, edit{o.vs, o.ve, strconv.FormatInt(size, 10)})
		} else {
			tail += fmt.Sprintf(" --size=%d", size)
		}
		for _, name := range []string{"maxsize", "recommended", "hibernation", "grow"} {
			if o, ok := l.opts[name]; ok && !(name == "grow" && rest) {
				edits = append(edits, dropOpt(text, o))
			}
		}
		if rest && !l.has("grow") {
			tail += " --grow"
		}
	}
	if disk != "" {
		if o, ok := l.opts["ondisk"]; ok {
			edits = append(edits, edit{o.vs, o.ve, disk})
		} else {
			tail += " --ondisk=" + disk
		}
	}
	if tail != "" {
		end := l.toks[len(l.toks)-1].end
		edits = append(edits, edit{end, end, tail})
	}
	return applyEdits(text, edits)
}

// swapDisk 는 쉼표 목록에서 old 를 target 으로 바꾸고 중복을 지운다.
func swapDisk(list, old, target string) (string, map[string]bool, error) {
	var out []string
	seen := map[string]bool{}
	for _, v := range strings.Split(list, ",") {
		d, ok := plainDisk(strings.TrimSpace(v))
		if !ok {
			return "", nil, fmt.Errorf("디스크 이름을 확실히 알 수 없습니다: %q", v)
		}
		if d == old {
			d = target
		}
		if !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	return strings.Join(out, ","), seen, nil
}

// moveDisk 는 ignoredisk, clearpart, bootloader 의 디스크를 바꾼다. 확실하지 않으면 오류다.
func (ks *Kickstart) moveDisk(lines []physLine, target string) (warn []string, err error) {
	d := &ks.doc
	for _, l := range d.diskCmds {
		var edits []edit
		for name, o := range l.opts {
			if name == "list" {
				return nil, fmt.Errorf("%d번째 줄: clearpart --list 가 있어 디스크를 바꿀 수 없습니다", l.idx+1)
			}
			if l.cmd == "ignoredisk" && name == "drives" { // 쓰지 않을 디스크 목록
				_, set, err := swapDisk(o.val, "", "")
				if err != nil || set[target] || set[ks.Disk] {
					return nil, fmt.Errorf("%d번째 줄: ignoredisk --drives 때문에 디스크를 바꿀 수 없습니다: %s", l.idx+1, o.val)
				}
				continue
			}
			list, set, err := swapDisk(o.val, ks.Disk, target)
			if err != nil {
				return nil, fmt.Errorf("%d번째 줄: %v", l.idx+1, err)
			}
			if !set[target] || (name == "boot-drive" && len(set) != 1) {
				return nil, fmt.Errorf("%d번째 줄: %s --%s=%s 에 설치 디스크가 없어 디스크를 바꿀 수 없습니다", l.idx+1, l.cmd, name, o.val)
			}
			edits = append(edits, edit{o.vs, o.ve, list})
		}
		lines[l.idx].text = applyEdits(lines[l.idx].text, edits)
		if l.cmd == "clearpart" && !l.has("drives") && strings.Contains(lines[l.idx].text, "--all") {
			warn = append(warn, fmt.Sprintf("%d번째 줄: clearpart --all 에 디스크가 없어 원래 디스크를 포함한 다른 디스크도 지워질 수 있습니다", l.idx+1))
		}
	}
	for _, l := range d.kept {
		switch {
		case strings.HasPrefix(l.mount, "/") || (l.disk != "" && l.disk != ks.Disk):
			if l.disk == target {
				return nil, fmt.Errorf("%d번째 줄: %s 가 이미 %s 를 씁니다", l.idx+1, l.mount, target)
			}
		default: // biosboot 등은 설치 디스크를 따라가야 부팅된다
			lines[l.idx].text = editPart(lines[l.idx].text, l, -1, false, target)
		}
	}
	return warn, nil
}

// RewriteKickstart 는 원본 data 로 사본의 내용을 만든다. source 는 원본 경로다.
// 표의 part 줄과 swap 줄만 바꾸고(디스크를 바꾸면 디스크 이름도) 나머지 바이트는 그대로다.
func RewriteKickstart(data []byte, source string, lay Layout) (*Rewrite, error) {
	if !SafeKSPath(source) {
		return nil, fmt.Errorf("쓸 수 없는 kickstart 경로입니다: %q", source)
	}
	ks, err := ParseKickstart(data)
	if err != nil {
		return nil, err
	}
	target := lay.Disk
	if target == "" {
		target = ks.Disk
	}
	if err := ks.check(lay, target); err != nil {
		return nil, err
	}
	d := &ks.doc
	lines := append([]physLine(nil), d.lines...)
	res := &Rewrite{}
	move := "" // 디스크를 바꿀 때만 채운다
	if target != ks.Disk {
		move = target
		if res.Warnings, err = ks.moveDisk(lines, target); err != nil {
			return nil, err
		}
	}

	drop := map[int]bool{}
	want := map[string]Part{}
	for _, p := range lay.Parts {
		want[p.Mount] = p
	}
	anchor := 0 // 새 줄은 원본의 마지막 표·swap 줄 자리에 넣는다
	var root ksLine
	for _, l := range d.rows {
		if l.idx > anchor {
			anchor = l.idx
		}
		if l.mount == "/" {
			root = l
		}
		p, ok := want[l.mount]
		if !ok {
			drop[l.idx] = true
			if l.mount == "/boot" || l.mount == "/boot/efi" {
				res.Warnings = append(res.Warnings, l.mount+" 를 지웁니다. 부팅되지 않을 수 있습니다")
			}
			continue
		}
		delete(want, l.mount)
		size := int64(-1)
		if p.Rest != l.rest() || (!p.Rest && p.SizeMiB != l.size) {
			if size = p.SizeMiB; p.Rest {
				size = 1
			}
		}
		lines[l.idx].text = editPart(lines[l.idx].text, l, size, p.Rest, move)
	}

	newLine := func(mount, fstype string, size int64, rest bool) string {
		s := root.cmd + " " + mount
		if fstype != "" {
			s += " --fstype=" + fstype
		}
		s += fmt.Sprintf(" --size=%d", size)
		if rest {
			s += " --grow"
		}
		if move != "" || root.has("ondisk") {
			s += " --ondisk=" + target
		}
		return s
	}
	var added []string
	for _, p := range lay.Parts {
		if _, ok := want[p.Mount]; !ok {
			continue
		}
		fstype := root.opts["fstype"].val
		if p.Mount == "/boot/efi" {
			fstype = "efi"
		}
		if fstype != "" && !fstypeRe.MatchString(fstype) {
			return nil, refuse(root.idx+1, "/ 의 --fstype 을 읽지 못했습니다: %q", fstype)
		}
		size := p.SizeMiB
		if p.Rest {
			size = 1
		}
		added = append(added, newLine(p.Mount, fstype, size, p.Rest))
	}

	var swaps []int64 // 새 swap 줄 크기. SwapKeep 이면 원본
	setSwap := false
	switch lay.Swap.Mode {
	case SwapKeep:
		swaps = ks.SwapMiB
	case SwapSet:
		swaps = SplitSwap(lay.Swap.SizeMiB)
		setSwap = ks.SwapAuto || fmt.Sprint(swaps) != fmt.Sprint(ks.SwapMiB)
	}
	for i, l := range d.swaps {
		if l.idx > anchor {
			anchor = l.idx
		}
		if i >= len(swaps) {
			drop[l.idx] = true
			continue
		}
		size := int64(-1)
		if setSwap {
			size = swaps[i]
		}
		lines[l.idx].text = editPart(lines[l.idx].text, l, size, false, move)
	}
	for i := len(d.swaps); i < len(swaps); i++ {
		added = append(added, newLine("swap", "swap", swaps[i], false))
	}

	var out []physLine
	eol := lines[anchor].eol
	if eol == "" {
		if eol = "\n"; lines[0].eol != "" {
			eol = lines[0].eol
		}
	}
	for i, l := range lines {
		if !drop[i] {
			if i == anchor && len(added) > 0 {
				l.eol = eol
			}
			out = append(out, l)
		}
		if i == anchor {
			for _, s := range added {
				out = append(out, physLine{s, eol})
			}
		}
	}
	if d.lines[len(d.lines)-1].eol == "" { // 마지막 줄바꿈이 없던 파일은 그대로 없게 둔다
		out[len(out)-1].eol = ""
	}
	text, err := addHeader(joinLines(out), source)
	if err != nil {
		return nil, err
	}
	res.Data = []byte(text)
	if err := verifyKickstart(res, ks, lay, target, swaps); err != nil {
		return nil, err
	}
	return res, nil
}

// verifyKickstart 는 결과를 다시 읽어 표와 같은지, 옛 디스크 이름이 남았는지 본다.
func verifyKickstart(res *Rewrite, old *Kickstart, lay Layout, target string, swaps []int64) error {
	ks, err := ParseKickstart(res.Data)
	if err != nil {
		return refuse(0, "바꾼 kickstart 를 확인하지 못했습니다: %v", err)
	}
	got := map[string]Part{}
	for _, p := range ks.Parts {
		got[p.Mount] = p
	}
	same := len(got) == len(lay.Parts) && ks.Disk == target && len(ks.Kept) == len(old.Kept) &&
		fmt.Sprint(ks.SwapMiB) == fmt.Sprint(swaps)
	for _, p := range lay.Parts {
		g, ok := got[p.Mount]
		same = same && ok && g.Rest == p.Rest && (p.Rest || g.SizeMiB == p.SizeMiB)
	}
	if !same {
		return refuse(0, "바꾼 kickstart 가 정한 구성과 다릅니다")
	}
	if old.Disk == "" || target == old.Disk {
		return nil
	}
	suffix := `[0-9]*`
	if strings.HasPrefix(old.Disk, "nvme") {
		suffix = `(?:p[0-9]+)?`
	}
	re := regexp.MustCompile(`(?:^|[^A-Za-z0-9])` + old.Disk + suffix + `(?:[^A-Za-z0-9]|$)`)
	for _, b := range ks.doc.body {
		if !re.MatchString(b.text) {
			continue
		}
		if b.section == "" || strings.HasPrefix(b.section, "%pre") {
			return fmt.Errorf("원래 디스크(%s)를 쓰는 줄이 남아 디스크를 바꿀 수 없습니다: %q", old.Disk, strings.TrimSpace(b.text))
		}
		res.Warnings = append(res.Warnings, fmt.Sprintf("%s 에 원래 디스크(%s)가 남습니다: %s", b.section, old.Disk, strings.TrimSpace(b.text)))
	}
	return nil
}
