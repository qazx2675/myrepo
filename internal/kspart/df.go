package kspart

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// DF 는 df -h 붙여넣기를 읽은 결과다.
type DF struct {
	Parts     []Part   // 채워진 표
	Disk      string   // df 에서 고른 디스크
	Disks     []string // df 에 있는 실제 디스크(기본 선택 순서)
	Mapper    []string // 무시한 /dev/mapper 원본(경고용)
	Ignored   []string // 무시한 그 밖의 원본
	BadMounts []string // kickstart 에 쓸 수 없는 글자가 있어 뺀 마운트
}

var (
	diskRe   = regexp.MustCompile(`^/dev/(?:((?:sd|hd|vd)[a-z]+)[0-9]*|(nvme[0-9]+n[0-9]+)(?:p[0-9]+)?)$`)
	sizeRe   = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?)(?:([KMGTPkmgtp])i?)?$`)
	mountRe  = regexp.MustCompile(`^/[A-Za-z0-9._+/-]*$`)
	usePctRe = regexp.MustCompile(`^([0-9]+%|-)$`)
)

// ValidMount 는 kickstart part 줄에 쓸 수 있는 마운트 위치인지 본다.
func ValidMount(m string) bool { return mountRe.MatchString(m) }

// 단위보다 8 % 이하로 작거나 3 % 이하로 크면 그 단위로 본다(정수 계산).
func withinLimit(size, unit int64) bool {
	if unit >= size {
		return (unit-size)*100 <= 8*unit
	}
	return (size-unit)*100 <= 3*unit
}

// RoundSize 는 df 크기(MiB)를 파티션 크기로 맞춘다. 1G 단위를 먼저 보고,
// 1G 미만이면 100M 단위를 본다. 한도 밖이면 그대로 둔다.
func RoundSize(mib int64) int64 {
	if v, ok := snap(mib, 1024); ok {
		return v
	}
	if mib < 1024 {
		if v, ok := snap(mib, 100); ok {
			return v
		}
	}
	return mib
}

// snap 은 size 양옆의 unit 배수 중 한도 안인 것을 고른다(가까운 쪽 먼저).
func snap(size, unit int64) (int64, bool) {
	near := size / unit * unit
	other := near + unit
	if size-near > other-size {
		near, other = other, near
	}
	for _, c := range []int64{near, other} {
		if c > 0 && withinLimit(size, c) {
			return c, true
		}
	}
	return 0, false
}

func dfSize(s string) (int64, error) {
	m := sizeRe.FindStringSubmatch(s)
	if m == nil {
		return 0, fmt.Errorf("크기를 읽지 못했습니다: %q", s)
	}
	v, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0, err
	}
	var f float64
	switch strings.ToUpper(m[2]) {
	case "K":
		f = 1.0 / 1024
	case "M":
		f = 1
	case "G":
		f = 1 << 10
	case "T":
		f = 1 << 20
	case "P":
		f = 1 << 30
	default:
		if v != 0 {
			return 0, fmt.Errorf("단위가 없는 크기입니다(df -h 출력을 붙여넣으세요): %q", s)
		}
	}
	if v*f > 1<<50 {
		return 0, fmt.Errorf("크기가 너무 큽니다: %q", s)
	}
	return int64(math.Ceil(v*f - 1e-6)), nil
}

type dfRow struct {
	src, disk, size, mount string
}

// dfRows 는 `원본 [종류] 크기 사용 남음 사용% 마운트` 줄만 고른다.
// 긴 원본 이름 때문에 두 줄로 나뉜 것은 붙인다.
func dfRows(text string) ([]dfRow, error) {
	var rows []dfRow
	wrapped := ""
	for _, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if len(f) == 1 && strings.HasPrefix(f[0], "/dev/") {
			wrapped = f[0]
			continue
		}
		if wrapped != "" {
			f = append([]string{wrapped}, f...)
			wrapped = ""
		}
		if len(f) > 1 && strings.Contains(line, "IUse%") {
			return nil, errors.New("df -i 출력입니다. df -h 출력을 붙여넣으세요")
		}
		// 사용% 칸을 기준으로 잡으면 df -hT 의 종류 칸이 있어도 맞는다.
		for i := 4; i < len(f)-1; i++ {
			if usePctRe.MatchString(f[i]) { // 머리 줄(Use%)은 걸리지 않는다
				rows = append(rows, dfRow{src: f[0], size: f[i-3], mount: strings.Join(f[i+1:], " ")})
				break
			}
		}
	}
	return rows, nil
}

// 디스크 순서: sd, hd, vd, nvme. 같은 종류는 sdz < sdaa, nvme2n1 < nvme10n1.
func diskLess(a, b string) bool {
	ka, kb := diskKind(a), diskKind(b)
	if ka != kb {
		return ka < kb
	}
	if ka == 3 {
		var ac, an, bc, bn int
		fmt.Sscanf(a, "nvme%dn%d", &ac, &an)
		fmt.Sscanf(b, "nvme%dn%d", &bc, &bn)
		if ac != bc {
			return ac < bc
		}
		return an < bn
	}
	if len(a) != len(b) {
		return len(a) < len(b)
	}
	return a < b
}

func diskKind(d string) int {
	for i, p := range []string{"sd", "hd", "vd"} {
		if strings.HasPrefix(d, p) {
			return i
		}
	}
	return 3
}

// ParseDF 는 df -h 출력으로 파티션 표를 만든다.
//   - orig: 원본 kickstart 의 part 행(swap 제외). 없으면 nil.
//   - dfDisk: df 에서 읽을 디스크. "" 이면 첫 디스크.
//   - target: df 에서 온 행의 Disk 값(원본 kickstart 의 디스크 또는 사용자가 고른 것).
//
// df 에 /boot, /boot/efi 가 없으면 원본 행을 뒤에 붙인다(Disk 만 target).
// /tmp 행(없으면 가장 큰 행)이 남은 공간을 받는다.
func ParseDF(text string, orig []Part, dfDisk, target string) (*DF, error) {
	rows, err := dfRows(text)
	if err != nil {
		return nil, err
	}
	res := &DF{}
	var phys []dfRow
	found := map[string]bool{}
	for _, r := range rows {
		m := diskRe.FindStringSubmatch(r.src)
		switch {
		case m != nil:
			r.disk = m[1] + m[2]
			phys = append(phys, r)
			if !found[r.disk] {
				found[r.disk] = true
				res.Disks = append(res.Disks, r.disk)
			}
		case strings.HasPrefix(r.src, "/dev/mapper/"):
			res.Mapper = append(res.Mapper, r.src)
		default:
			res.Ignored = append(res.Ignored, r.src)
		}
	}
	if len(phys) == 0 {
		return nil, errors.New("df 출력에 실제 디스크(/dev/sd*, nvme*, vd*, hd*) 행이 없습니다")
	}
	sort.Slice(res.Disks, func(i, j int) bool { return diskLess(res.Disks[i], res.Disks[j]) })
	res.Disk = dfDisk
	if res.Disk == "" {
		res.Disk = res.Disks[0]
	}
	if !found[res.Disk] {
		return nil, fmt.Errorf("df 출력에 없는 디스크입니다: %q", res.Disk)
	}

	have := map[string]bool{}
	for _, r := range phys {
		if r.disk != res.Disk || have[r.mount] {
			continue
		}
		if !ValidMount(r.mount) {
			res.BadMounts = append(res.BadMounts, r.mount)
			continue
		}
		size, err := dfSize(r.size)
		if err != nil {
			return nil, err
		}
		p := Part{Mount: r.mount, SizeMiB: RoundSize(size), Disk: target}
		for _, o := range orig {
			if o.Mount == r.mount && !o.Rest && o.SizeMiB > 0 && withinLimit(size, o.SizeMiB) {
				p.SizeMiB = o.SizeMiB
				break
			}
		}
		have[r.mount] = true
		res.Parts = append(res.Parts, p)
	}
	for _, mount := range []string{"/boot", "/boot/efi"} {
		for _, o := range orig {
			if o.Mount == mount && !have[mount] {
				have[mount] = true
				o.Disk = target // 계획 3.10: 배치 전체가 대상 디스크로 간다
				res.Parts = append(res.Parts, o)
			}
		}
	}

	rest := -1
	for i := range res.Parts {
		res.Parts[i].Rest = false
		switch {
		case res.Parts[i].Mount == "/tmp":
			rest = i
		case rest < 0 || (res.Parts[rest].Mount != "/tmp" && res.Parts[i].SizeMiB > res.Parts[rest].SizeMiB):
			rest = i
		}
	}
	if rest >= 0 {
		res.Parts[rest].Rest = true
	}
	return res, nil
}
