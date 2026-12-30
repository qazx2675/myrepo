package kspart

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// GroupEdit 은 태그 그룹 하나에 사용자가 정한 값이다.
type GroupEdit struct {
	Layout  Layout
	Modules []string // modprobe.blacklist. ParseBlacklist 결과
}

// CopyPlan 은 만들 kickstart 사본 하나다.
type CopyPlan struct {
	Copy
	Same      bool       // 같은 내용의 사본이 이미 있어 쓰지 않는다
	Overwrite bool       // 있는 kspart 사본을 덮어쓴다. 사용자에게 먼저 묻는다
	Affected  []Affected // Overwrite 일 때, 이번에 바꾸지 않지만 이 사본을 쓰는 PXE 파일
	Diff      []DiffLine // 원본과 비교
	OldDiff   []DiffLine // Overwrite 일 때, 지금 있는 사본과 비교 (이전 적용에서 바꾼 것이 되돌아가는지 보인다)
	Warnings  []string

	source, old, data []byte
}

// Affected 는 덮어쓰는 사본을 함께 쓰는 PXE 파일이다. Host 는 스캔한 호스트일 때만 있다.
type Affected struct{ Path, Host string }

// FilePlan 은 바꿀(되돌릴) PXE 파일 하나다.
type FilePlan struct {
	Host, Kind string
	Path       string
	Backup     string // 되돌리기에서만: 덮어쓸 백업
	Missing    bool   // 되돌리기에서만: PXE 파일이 지금 없다
	Diff       []DiffLine
	Warnings   []string

	old, data []byte
}

// Same 은 바꿀 것이 없는지다.
func (f *FilePlan) Same() bool { return !f.Missing && bytes.Equal(f.old, f.data) }

// Skip 은 미리보기에서 빠진 호스트와 까닭이다.
type Skip struct{ Host, Reason string }

// Plan 은 미리보기다. Apply 에 그대로 준다.
type Plan struct {
	Copies  []CopyPlan
	Files   []FilePlan
	Skipped []Skip
}

// NeedOverwrite 는 덮어쓸 사본이 있어 사용자의 확인이 필요한지다.
func (p *Plan) NeedOverwrite() bool {
	for _, c := range p.Copies {
		if c.Overwrite {
			return true
		}
	}
	return false
}

// Preview 는 고른 호스트의 바뀔 내용을 만든다. PXE 서버에서는 읽기만 한다. edits 의 키는 태그다.
// 확실하지 않은 호스트는 Skipped 로 빼고, 사용자가 고칠 입력 오류는 error 로 돌려준다.
func (c *Client) Preview(ctx context.Context, s *Scan, selected []string, edits map[string]GroupEdit) (*Plan, error) {
	want, err := s.pick(selected)
	if err != nil {
		return nil, err
	}
	plan := &Plan{}
	type key struct{ tag, src string }
	// 화면은 태그마다 첫 원본의 파티션 표를 보이고 고치게 한다. 표가 다른 원본에는 적용하지 않는다
	groups, err := s.Groups(selected)
	if err != nil {
		return nil, err
	}
	shown := map[string]string{}
	for _, g := range groups {
		shown[g.Tag] = g.Originals[0]
	}
	// 호스트가 빠지면 사본 이름(첫 호스트)이 달라지므로, 빠지는 호스트가 없을 때까지 다시 만든다.
	for {
		skipped := false
		drop := func(hosts []string, reason string) {
			for _, h := range hosts {
				if want[h] {
					delete(want, h)
					plan.Skipped = append(plan.Skipped, Skip{h, reason})
					skipped = true
				}
			}
		}
		plan.Copies, plan.Files = nil, nil
		var targets []Target
		for _, h := range s.Hosts {
			if !want[h.Host.Name] {
				continue
			}
			if _, ok := edits[h.Host.Tag]; !ok {
				return nil, fmt.Errorf("태그 %q 의 파티션 설정이 없습니다", h.Host.Tag)
			}
			for _, f := range h.Files {
				if f.Exists {
					targets = append(targets, Target{h.Host, f.Original})
				}
			}
		}
		if len(targets) == 0 {
			return plan, nil
		}
		copies, err := PlanCopies(targets)
		if err != nil {
			return nil, err
		}
		dest := map[key]string{}
		var paths []string
		for _, cp := range copies {
			src := s.source[cp.Source]
			if base := shown[cp.Tag]; base != cp.Source && !sameTable(s.Kickstarts[base], s.Kickstarts[cp.Source]) {
				drop(cp.Hosts, fmt.Sprintf("kickstart %s 의 파티션 구성이 화면에 보인 %s 와 다릅니다. 이 호스트만 골라 다시 실행하십시오", cp.Source, base))
				continue
			}
			r, err := RewriteKickstart(src, cp.Source, edits[cp.Tag].Layout)
			var re *RefuseError
			if errors.As(err, &re) {
				drop(cp.Hosts, fmt.Sprintf("kickstart %s: %v", cp.Source, err))
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("태그 %q, 원본 %s: %w", cp.Tag, cp.Source, err)
			}
			dest[key{cp.Tag, cp.Source}] = cp.Dest
			paths = append(paths, cp.Dest)
			plan.Copies = append(plan.Copies, CopyPlan{Copy: cp, Diff: DiffLines(src, r.Data), Warnings: r.Warnings, source: src, data: r.Data})
		}
		if skipped {
			continue
		}
		now, err := c.read(ctx, paths)
		if err != nil {
			return nil, err
		}
		for i := range plan.Copies {
			cp := &plan.Copies[i]
			r := now[cp.Dest]
			if r.absent() {
				continue
			}
			reason := r.writeProblem()
			if reason == "" {
				if h, err := SourceHeader(r.data); err != nil || h == "" {
					reason = "kspart 가 만든 파일이 아니라서 덮어쓰지 않습니다"
				} else if h != cp.Source {
					reason = "다른 원본(" + h + ")의 kspart 사본이라서 덮어쓰지 않습니다"
				}
			}
			if reason != "" {
				drop(cp.Hosts, fmt.Sprintf("사본 이름 %s 가 이미 있습니다: %s", cp.Dest, reason))
				continue
			}
			cp.old = r.data
			cp.Same = bytes.Equal(r.data, cp.data)
			cp.Overwrite = !cp.Same
			if cp.Overwrite {
				cp.OldDiff = DiffLines(r.data, cp.data)
			}
		}
		if skipped {
			continue
		}
		for _, h := range s.Hosts {
			if !want[h.Host.Name] {
				continue
			}
			for _, f := range h.Files {
				if !f.Exists {
					continue
				}
				r, err := RewritePXE(f.data, dest[key{h.Host.Tag, f.Original}], edits[h.Host.Tag].Modules)
				var re *RefuseError
				if errors.As(err, &re) {
					drop([]string{h.Host.Name}, fmt.Sprintf("%s 파일: %v", f.Kind, err))
					break
				}
				if err != nil {
					return nil, fmt.Errorf("태그 %q: %w", h.Host.Tag, err)
				}
				plan.Files = append(plan.Files, FilePlan{Host: h.Host.Name, Kind: f.Kind, Path: f.Path,
					Diff: DiffLines(f.data, r.Data), Warnings: r.Warnings, old: f.data, data: r.Data})
			}
		}
		if skipped {
			continue
		}
		return plan, c.affected(ctx, s, plan)
	}
}

// sameTable 은 두 원본의 파티션 표(디스크·swap 포함)가 같은지 본다.
func sameTable(a, b *Kickstart) bool {
	return a != nil && b != nil && a.Disk == b.Disk && a.SwapAuto == b.SwapAuto &&
		fmt.Sprint(a.SwapMiB, a.Parts) == fmt.Sprint(b.SwapMiB, b.Parts)
}

// affected 는 덮어쓸 사본을 쓰지만 이번에 바꾸지 않는 PXE 파일을 TFTP 폴더 전체에서 찾는다.
func (c *Client) affected(ctx context.Context, s *Scan, p *Plan) error {
	var body strings.Builder
	for i, cp := range p.Copies {
		if cp.Overwrite {
			fmt.Fprintf(&body, "used %s %d %s\n", q(cp.Dest), i, q(c.tftp))
			if o := otherForm(cp.Dest); o != "" { // 같은 사본을 다른 모양으로 적은 PXE 파일
				fmt.Fprintf(&body, "used %s %d %s\n", q(o), i, q(c.tftp))
			}
		}
	}
	if body.Len() == 0 {
		return nil
	}
	recs, err := c.call(ctx, body.String())
	if err != nil {
		return err
	}
	mine, owner := map[string]bool{}, map[string]string{}
	for _, f := range p.Files {
		mine[f.Path] = true
	}
	for _, h := range s.Hosts {
		for _, f := range h.Files {
			owner[f.Path] = h.Host.Name
		}
	}
	for _, r := range recs {
		if r[0] != "U" || len(r) != 3 {
			continue
		}
		i, err := strconv.Atoi(r[1])
		name, err2 := base64.StdEncoding.DecodeString(r[2])
		if err != nil || err2 != nil || i < 0 || i >= len(p.Copies) {
			return errors.New("PXE 서버의 답을 읽지 못했습니다")
		}
		if f := string(name); !mine[f] {
			mine[f] = true // 두 모양으로 모두 걸려도 한 번만
			p.Copies[i].Affected = append(p.Copies[i].Affected, Affected{printable(f), owner[f]})
		}
	}
	return nil
}

// Status 는 작업 뒤 PXE 서버에서 다시 읽어 확인한 파일의 상태다.
type Status int

const (
	Unknown   Status = iota // 다시 읽지 못해 모른다
	Changed                 // 새 내용으로 바뀌었다
	Same                    // 처음부터 같아서 쓰지 않았다
	Untouched               // 바꾸려 했지만 옛 내용 그대로다
	Different               // 옛 내용도 새 내용도 아니다. 다른 작업이 바꿨다
)

func (s Status) String() string {
	switch s {
	case Changed:
		return "바뀜"
	case Same:
		return "이미 같음"
	case Untouched:
		return "바뀌지 않음"
	case Different:
		return "예상과 다른 내용"
	}
	return "확인 못 함"
}

// FileResult 는 파일 하나의 결과다.
type FileResult struct {
	Host   string // 사본이면 쓰는 호스트들(쉼표)
	Path   string
	Status Status
	Backup string // 확인된 백업. 없으면 ""
}

// Result 는 Apply·Restore 의 결과다. 오류가 있어도 어떤 파일이 바뀌었는지 담는다.
type Result struct {
	Copies []FileResult
	Files  []FileResult
	// Uncertain 이면 연결이 끊겨 PXE 서버의 작업이 아직 돌고 있을 수 있다. 다시 스캔해서 확인해야 한다.
	Uncertain bool
}

// RestoreCommands 는 PXE 서버에서 되돌리는 명령이다. 새로 만든 사본은 남는다.
func (r *Result) RestoreCommands() []string {
	var out []string
	for _, l := range [][]FileResult{r.Files, r.Copies} {
		for _, f := range l {
			if f.Status == Changed && f.Backup != "" {
				out = append(out, "cp -p "+q(RealPath(f.Backup))+" "+q(RealPath(f.Path)))
			}
		}
	}
	return out
}

// change 는 파일 하나를 통째로 바꾸는 일이다.
type change struct {
	host, path string
	from       string // 소유자·권한을 본뜰 파일
	fromData   []byte // from 의 내용
	exists     bool   // 지금 있다(그러면 먼저 백업한다)
	old, data  []byte
}

func (ch *change) same() bool { return ch.exists && bytes.Equal(ch.old, ch.data) }

func (ch *change) oldHash() string {
	if !ch.exists {
		return "-"
	}
	return hash(ch.old)
}

// write 는 한 번의 접속으로 list 를 바꾼다: 모두 확인 -> 모두 백업 -> 하나씩 바꿈. 실패하면 거기서 멈춘다.
// guard 는 바꾸지 않지만 내용이 그대로여야 하는 파일이다. 백업에 쓴 시각을 돌려준다.
func (c *Client) write(ctx context.Context, guard, list []change) (stamp string, err error) {
	var check, names, backup, puts strings.Builder
	for i := range guard {
		if !c.safePath(guard[i].path) {
			return "", fmt.Errorf("쓸 수 없는 경로입니다: %q", guard[i].path)
		}
		fmt.Fprintf(&check, "chk %s %s\n", q(RealPath(guard[i].path)), guard[i].oldHash())
	}
	n := 0
	for i := range list {
		ch := &list[i]
		if !c.safePath(ch.path) || !c.safePath(ch.from) {
			return "", fmt.Errorf("쓸 수 없는 경로입니다: %q", ch.path)
		}
		fmt.Fprintf(&check, "chk %s %s\n", q(RealPath(ch.path)), ch.oldHash())
		if ch.same() {
			continue
		}
		n++
		if ch.exists {
			fmt.Fprintf(&names, " %s", q(RealPath(ch.path)))
			fmt.Fprintf(&backup, "bk %s %s\n", q(RealPath(ch.path)), hash(ch.old))
		}
		fmt.Fprintf(&puts, "put %s %s %s %s %s", q(RealPath(ch.from)), hash(ch.fromData), q(RealPath(ch.path)), ch.oldHash(), hash(ch.data))
		if !bytes.Equal(ch.fromData, ch.data) {
			fmt.Fprintf(&puts, " '%s'", base64.StdEncoding.EncodeToString(ch.data))
		}
		puts.WriteString("\n")
	}
	if n == 0 && len(guard) == 0 {
		return "", nil
	}
	body := check.String()
	if names.Len() > 0 {
		body += "stamp" + names.String() + "\n"
	}
	recs, err := c.call(ctx, body+backup.String()+puts.String())
	for _, r := range recs {
		if r[0] == "T" && len(r) == 2 {
			stamp = r[1]
		}
	}
	return stamp, err
}

// settle 은 파일을 다시 읽어 실제 상태를 정한다. 작업 중에 취소했어도 확인은 한다.
func (c *Client) settle(sets ...*changeSet) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	var paths []string
	for _, s := range sets {
		for i := range s.list {
			paths = append(paths, s.list[i].path)
			if b := s.backup(i); b != "" {
				paths = append(paths, b)
			}
		}
	}
	now, err := c.read(ctx, paths)
	for _, s := range sets {
		s.out = nil
		for i := range s.list {
			ch := &s.list[i]
			res := FileResult{Host: ch.host, Path: ch.path}
			if err == nil {
				f := now[ch.path]
				is := func(want []byte) bool { return f.state == "R" && !f.symlink && bytes.Equal(f.data, want) }
				switch {
				case ch.same() && is(ch.data):
					res.Status = Same
				case is(ch.data):
					res.Status = Changed
				case ch.exists && is(ch.old), !ch.exists && f.absent():
					res.Status = Untouched
				case f.state != "E":
					res.Status = Different
				}
				if b := s.backup(i); b != "" && now[b].state == "R" && bytes.Equal(now[b].data, ch.old) {
					res.Backup = b
				}
			}
			s.out = append(s.out, res)
		}
	}
	return err
}

// changeSet 은 한 단계에서 바꿀 파일들과 그 결과다.
type changeSet struct {
	list  []change
	stamp string
	out   []FileResult
}

func (s *changeSet) backup(i int) string {
	if ch := &s.list[i]; s.stamp != "" && ch.exists && !ch.same() {
		return ch.path + ".bak-" + s.stamp
	}
	return ""
}

func (s *changeSet) allDone() bool {
	for _, r := range s.out {
		if r.Status != Changed && r.Status != Same {
			return false
		}
	}
	return true
}

// finish 는 결과를 모으고, 하나라도 확인되지 않으면 오류를 낸다.
func (c *Client) finish(err error, copies, files *changeSet) (*Result, error) {
	verr := c.settle(copies, files)
	res := &Result{Copies: copies.out, Files: files.out}
	var lost *lostError
	if errors.As(err, &lost) {
		res.Uncertain = lost.started
	}
	switch {
	case err != nil:
	case verr != nil:
		err = fmt.Errorf("작업은 끝났지만 결과를 다시 읽지 못했습니다: %w", verr)
	case !copies.allDone() || !files.allDone():
		err = errors.New("작업 뒤에 다시 읽으니 예상과 다른 파일이 있습니다")
	}
	return res, err
}

// Apply 는 미리보기대로 바꾼다. 사본을 모두 만들고 확인한 뒤에 PXE 파일을 백업하고 바꾼다.
// 덮어쓸 사본이 있으면 사용자가 확인했다는 overwrite 가 필요하다.
// 오류가 나도 Result 가 있으면(nil 이 아니면) 어떤 파일이 바뀌었는지 보여 준다. nil 이면 아무것도 바꾸지 않았다.
func (c *Client) Apply(ctx context.Context, p *Plan, overwrite bool) (*Result, error) {
	if len(p.Files) == 0 {
		return nil, errors.New("바꿀 호스트가 없습니다")
	}
	if p.NeedOverwrite() && !overwrite {
		return nil, errors.New("이미 있는 kspart 사본을 덮어쓰려면 확인이 필요합니다")
	}
	copies, files := &changeSet{}, &changeSet{}
	var made []change // 두 번째 단계에서 그대로 있어야 하는 사본
	for _, cp := range p.Copies {
		copies.list = append(copies.list, change{host: strings.Join(cp.Hosts, ","), path: cp.Dest, from: cp.Source,
			fromData: cp.source, exists: cp.Same || cp.Overwrite, old: cp.old, data: cp.data})
		made = append(made, change{path: cp.Dest, exists: true, old: cp.data})
	}
	for _, f := range p.Files {
		files.list = append(files.list, change{host: f.Host, path: f.Path, from: f.Path,
			fromData: f.old, exists: true, old: f.old, data: f.data})
	}
	var err error
	if copies.stamp, err = c.write(ctx, files.list, copies.list); err == nil {
		files.stamp, err = c.write(ctx, made, files.list)
	}
	return c.finish(err, copies, files)
}
