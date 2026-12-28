package kspart

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
)

// PXEFile 은 호스트의 PXE 파일 하나다.
type PXEFile struct {
	Kind      string // "UEFI", "Legacy"
	Path      string
	Exists    bool
	Kickstart string // 지금 가리키는 kickstart
	Original  string // 원본 kickstart. kspart 사본을 가리키면 그 source

	data []byte
}

// HostScan 은 호스트 하나의 스캔 결과다.
type HostScan struct {
	Host     Host
	IP, Hex  string    // 찾지 못하면 ""
	Files    []PXEFile // UEFI, Legacy 순서. IP 를 못 찾으면 비어 있다
	Reason   string    // 바꿀 수 없는 까닭. "" 이면 선택할 수 있다
	Warnings []string
}

// OK 는 대상으로 고를 수 있는지다.
func (h *HostScan) OK() bool { return h.Reason == "" }

func (h *HostScan) block(format string, a ...interface{}) {
	if h.Reason == "" {
		h.Reason = fmt.Sprintf(format, a...)
	}
}

// Scan 은 스캔 결과다. Hosts 는 호스트 파일 순서다.
type Scan struct {
	Hosts      []HostScan
	Kickstarts map[string]*Kickstart // 원본 경로 -> 파티션 구성. 고를 수 있는 호스트의 원본은 모두 있다

	source map[string][]byte // 원본 경로 -> 내용
}

// Group 은 같은 태그의 고른 호스트들이다. 파티션 설정은 그룹마다 한 번 정한다.
type Group struct {
	Tag       string
	Hosts     []string
	Originals []string // 나온 순서. 파티션 표는 Kickstarts[Originals[0]] 에서 시작한다
}

func (s *Scan) pick(selected []string) (map[string]bool, error) {
	want := map[string]bool{}
	for _, n := range selected {
		want[n] = true
	}
	if len(want) == 0 {
		return nil, errors.New("고른 호스트가 없습니다")
	}
	n := 0
	for i := range s.Hosts {
		h := &s.Hosts[i]
		if want[h.Host.Name] {
			if !h.OK() {
				return nil, fmt.Errorf("%s 는 바꿀 수 없습니다: %s", h.Host.Name, h.Reason)
			}
			n++
		}
	}
	if n != len(want) {
		return nil, errors.New("스캔 결과에 없는 호스트를 골랐습니다")
	}
	return want, nil
}

// Groups 는 고른 호스트를 태그별로 묶는다. 순서는 호스트 파일 순서다.
func (s *Scan) Groups(selected []string) ([]Group, error) {
	want, err := s.pick(selected)
	if err != nil {
		return nil, err
	}
	var out []Group
	at := map[string]int{}
	seen := map[[2]string]bool{}
	for _, h := range s.Hosts {
		if !want[h.Host.Name] {
			continue
		}
		i, ok := at[h.Host.Tag]
		if !ok {
			i = len(out)
			at[h.Host.Tag] = i
			out = append(out, Group{Tag: h.Host.Tag})
		}
		out[i].Hosts = append(out[i].Hosts, h.Host.Name)
		for _, f := range h.Files {
			k := [2]string{h.Host.Tag, f.Original}
			if f.Exists && !seen[k] {
				seen[k] = true
				out[i].Originals = append(out[i].Originals, f.Original)
			}
		}
	}
	return out, nil
}

// resolve 는 PXE 서버에서 호스트의 IP 를 찾는다.
func (c *Client) resolve(ctx context.Context, hs []Host) ([]HostScan, error) {
	out := make([]HostScan, len(hs))
	seen := map[string]bool{}
	var body strings.Builder
	fmt.Fprintf(&body, "[ -d %s ] || fail %s 'TFTP 폴더가 없습니다'\n", q(c.tftp), q(c.tftp))
	for i, h := range hs {
		if !hostNameRe.MatchString(h.Name) {
			return nil, fmt.Errorf("쓸 수 없는 호스트 이름입니다: %q", h.Name)
		}
		if seen[h.Name] {
			return nil, fmt.Errorf("같은 호스트가 두 번 있습니다: %s", h.Name)
		}
		seen[h.Name] = true
		out[i].Host = h
		fmt.Fprintf(&body, "res %d %s &\n", i, q(h.Name))
		if i%32 == 31 { // 이름을 못 찾는 호스트가 많아도 오래 걸리지 않게 나눠서 한꺼번에 묻는다
			body.WriteString("wait\n")
		}
	}
	body.WriteString("wait\n")
	recs, err := c.call(ctx, body.String())
	if err != nil {
		return nil, err
	}
	answered := map[int]bool{}
	for _, r := range recs {
		if r[0] != "H" || len(r) < 3 {
			continue
		}
		i, err := strconv.Atoi(r[1])
		if err != nil || i < 0 || i >= len(out) {
			return nil, fmt.Errorf("PXE 서버의 답을 읽지 못했습니다: %q", r[1])
		}
		answered[i] = true
		ips := r[3:]
		if b, err := hex.DecodeString(strings.TrimPrefix(r[2], "x=")); err == nil && len(b) == 4 {
			ips = append([]string{netip.AddrFrom4([4]byte{b[0], b[1], b[2], b[3]}).String()}, ips...)
		}
		if len(ips) == 0 {
			continue
		}
		h := &out[i]
		if h.Hex, err = HexIP(ips[0]); err != nil {
			return nil, fmt.Errorf("%s: %w", h.Host.Name, err)
		}
		h.IP = ips[0]
		for _, ip := range ips[1:] {
			if ip != h.IP {
				h.Warnings = append(h.Warnings, fmt.Sprintf("IP 가 여러 개입니다(%s). %s 의 PXE 파일을 봅니다", strings.Join(ips, ", "), h.IP))
				break
			}
		}
	}
	if len(answered) != len(out) {
		return nil, errors.New("PXE 서버의 답이 모자랍니다")
	}
	return out, nil
}

// Scan 은 호스트의 PXE 파일과 원본 kickstart 를 읽는다. 접속은 호스트 수와 관계없이 네 번까지다.
// 오류는 접속·입력 문제일 때만 낸다. 호스트마다의 문제는 HostScan.Reason 이다.
func (c *Client) Scan(ctx context.Context, hs []Host) (*Scan, error) {
	if len(hs) == 0 {
		return nil, errors.New("호스트가 없습니다")
	}
	hosts, err := c.resolve(ctx, hs)
	if err != nil {
		return nil, err
	}
	byIP := map[string][]string{}
	var paths []string
	for i := range hosts {
		h := &hosts[i]
		if h.IP == "" {
			h.block("PXE 서버에서 IP 를 찾지 못했습니다")
			continue
		}
		byIP[h.IP] = append(byIP[h.IP], h.Host.Name)
		uefi, legacy, err := PXEFiles(c.tftp, h.IP)
		if err != nil {
			return nil, err
		}
		for _, f := range []PXEFile{{Kind: "UEFI", Path: uefi}, {Kind: "Legacy", Path: legacy}} {
			if c.Boot == "" || c.Boot == f.Kind {
				h.Files = append(h.Files, f)
				paths = append(paths, f.Path)
			}
		}
	}
	files, err := c.read(ctx, paths)
	if err != nil {
		return nil, err
	}
	var ksPaths []string
	for i := range hosts {
		h := &hosts[i]
		if same := byIP[h.IP]; h.IP != "" && len(same) > 1 {
			h.block("IP 가 같은 호스트가 있습니다: %s", strings.Join(same, ", "))
		}
		found := false
		for j := range h.Files {
			f := &h.Files[j]
			r := files[f.Path]
			if r.absent() {
				continue
			}
			found, f.Exists = true, true
			if p := r.writeProblem(); p != "" {
				h.block("%s 파일: %s", f.Kind, p)
				continue
			}
			f.data = r.data
			p, err := ScanPXE(r.data)
			if err != nil {
				h.block("%s 파일: %v", f.Kind, err)
				continue
			}
			f.Kickstart = p.Path
			for _, w := range p.Warnings {
				h.Warnings = append(h.Warnings, f.Kind+" 파일: "+w)
			}
			ksPaths = append(ksPaths, p.Path)
		}
		if !found && h.IP != "" {
			h.block("%s", strings.TrimPrefix(c.Boot+" PXE 파일이 없습니다", " "))
		}
	}
	ks, err := c.read(ctx, ksPaths)
	if err != nil {
		return nil, err
	}
	// kspart 사본을 가리키면 원본을 더 읽는다.
	origOf, origErr := map[string]string{}, map[string]string{}
	var more []string
	for p, r := range ks {
		if m := r.problem(); m != "" {
			origErr[p] = m
			continue
		}
		o, err := OriginalPath(p, r.data)
		if err != nil {
			origErr[p] = err.Error()
			continue
		}
		origOf[p] = o
		if _, ok := ks[o]; !ok {
			more = append(more, o)
		}
	}
	src, err := c.read(ctx, more)
	if err != nil {
		return nil, err
	}
	for p, r := range ks {
		src[p] = r
	}
	s := &Scan{Hosts: hosts, Kickstarts: map[string]*Kickstart{}, source: map[string][]byte{}}
	bad := map[string]string{}
	for _, o := range origOf {
		if s.Kickstarts[o] != nil || bad[o] != "" {
			continue
		}
		r := src[o]
		if m := r.problem(); m != "" {
			bad[o] = m
			continue
		}
		if h, err := SourceHeader(r.data); err != nil || h != "" {
			bad[o] = "원본이라고 적힌 파일도 kspart 사본입니다"
			continue
		}
		k, err := ParseKickstart(r.data)
		if err != nil {
			bad[o] = err.Error()
			continue
		}
		s.Kickstarts[o], s.source[o] = k, r.data
	}
	for i := range hosts {
		h := &hosts[i]
		for j := range h.Files {
			f := &h.Files[j]
			if f.Kickstart == "" {
				continue
			}
			if m := origErr[f.Kickstart]; m != "" {
				h.block("kickstart %s: %s", f.Kickstart, m)
				continue
			}
			f.Original = origOf[f.Kickstart]
			if m := bad[f.Original]; m != "" {
				h.block("kickstart %s: %s", f.Original, m)
			}
		}
	}
	return s, nil
}
