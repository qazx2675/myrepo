package kspart

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"sort"
	"strings"
	"time"
)

var backupRe = regexp.MustCompile(`^/(grub\.cfg-|pxelinux\.cfg/)([0-9A-F]{8})\.bak-([0-9]{14})$`)

// Backup 은 PXE 파일의 백업 하나다.
type Backup struct {
	Path string // 백업 파일
	File string // 되돌릴 PXE 파일. 백업 이름에서 정한다
	Kind string // "UEFI", "Legacy"
	IP   string
	Time string // 2006-01-02 15:04:05 (PXE 서버의 시각)
}

func (c *Client) parseBackup(p string) (Backup, bool) {
	if !strings.HasPrefix(p, c.tftp+"/") {
		return Backup{}, false
	}
	m := backupRe.FindStringSubmatch(p[len(c.tftp):])
	if m == nil {
		return Backup{}, false
	}
	t, err := time.Parse("20060102150405", m[3])
	if err != nil {
		return Backup{}, false
	}
	ip, _ := hex.DecodeString(m[2])
	b := Backup{Path: p, File: strings.TrimSuffix(p, ".bak-"+m[3]), Kind: "UEFI",
		IP: netip.AddrFrom4([4]byte{ip[0], ip[1], ip[2], ip[3]}).String(), Time: t.Format("2006-01-02 15:04:05")}
	if m[1] != "grub.cfg-" {
		b.Kind = "Legacy"
	}
	return b, true
}

// ListBackups 는 TFTP 폴더의 PXE 파일 백업을 새것부터 돌려준다.
func (c *Client) ListBackups(ctx context.Context) ([]Backup, error) {
	recs, err := c.call(ctx, fmt.Sprintf("[ -d %s ] || fail %s 'TFTP 폴더가 없습니다'\nbks %s\n", q(c.tftp), q(c.tftp), q(c.tftp)))
	if err != nil {
		return nil, err
	}
	var out []Backup
	for _, r := range recs {
		if r[0] == "L" && len(r) == 2 {
			if b, ok := c.parseBackup(r[1]); ok {
				out = append(out, b)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Time != out[j].Time {
			return out[i].Time > out[j].Time
		}
		return out[i].Path < out[j].Path
	})
	return out, nil
}

// RestorePlan 은 되돌리기 미리보기다. Files 의 Diff 는 지금 내용과 백업의 차이다.
type RestorePlan struct{ Files []FilePlan }

// PreviewRestore 는 고른 백업으로 되돌리면 바뀔 내용을 만든다. 읽기만 한다.
func (c *Client) PreviewRestore(ctx context.Context, sel []Backup) (*RestorePlan, error) {
	if len(sel) == 0 {
		return nil, errors.New("고른 백업이 없습니다")
	}
	seen := map[string]bool{}
	var paths []string
	var list []Backup
	for _, s := range sel {
		b, ok := c.parseBackup(s.Path)
		if !ok {
			return nil, fmt.Errorf("PXE 파일의 백업이 아닙니다: %q", s.Path)
		}
		if seen[b.File] {
			return nil, fmt.Errorf("같은 PXE 파일의 백업을 두 개 골랐습니다: %s", b.File)
		}
		seen[b.File] = true
		list = append(list, b)
		paths = append(paths, b.Path, b.File)
	}
	now, err := c.read(ctx, paths)
	if err != nil {
		return nil, err
	}
	p := &RestorePlan{}
	for _, b := range list {
		bak, cur := now[b.Path], now[b.File]
		if m := bak.writeProblem(); m != "" {
			return nil, fmt.Errorf("%s: %s", b.Path, m)
		}
		if m := cur.writeProblem(); m != "" && !cur.absent() {
			return nil, fmt.Errorf("%s: %s", b.File, m)
		}
		p.Files = append(p.Files, FilePlan{Kind: b.Kind, Path: b.File, Backup: b.Path, Missing: cur.absent(),
			Diff: DiffLines(cur.data, bak.data), old: cur.data, data: bak.data})
	}
	return p, nil
}

// Restore 는 미리보기대로 백업을 PXE 파일 위에 복사한다. 지금 내용도 먼저 백업하므로 다시 되돌릴 수 있다.
// 백업과 kickstart 사본은 남는다. 결과를 읽는 법은 Apply 와 같다.
func (c *Client) Restore(ctx context.Context, p *RestorePlan) (*Result, error) {
	if len(p.Files) == 0 {
		return nil, errors.New("고른 백업이 없습니다")
	}
	files := &changeSet{}
	for _, f := range p.Files {
		files.list = append(files.list, change{path: f.Path, from: f.Backup, fromData: f.data,
			exists: !f.Missing, old: f.old, data: f.data})
	}
	var err error
	files.stamp, err = c.write(ctx, nil, files.list)
	return c.finish(err, &changeSet{}, files)
}
