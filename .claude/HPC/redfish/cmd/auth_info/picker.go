package main

// picker.go — o 키: results/*/account_result.tsv 와 auth_info_out/merged_*.tsv 중에서 골라 불러온다.

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// titleOf 는 헤더에 보일 "파일 이름 (수정 시각)  폴더" 입니다.
func titleOf(t *table, w int) string {
	if t.path == "" {
		return ""
	}
	s := filepath.Base(t.path)
	if !t.mtime.IsZero() {
		s += " (" + t.mtime.Format("01-02 15:04") + ")"
	}
	return s + "  " + tail(filepath.Dir(t.path), w-tuiStrWidth(s)-2) // 좁으면 실행 폴더 쪽을 남김
}

// resultInfo 는 결과 파일 하나와 (화면에 보일 때 센) 건수입니다.
type resultInfo struct {
	path             string
	mtime            time.Time
	counted          bool
	hosts, done, bad int
	err              error
}

type picker struct {
	list          []*resultInfo
	sel, top, vis int
}

// openPicker 는 최신 순 목록을 엽니다. 시각이 같은 파일의 건수는 다시 세지 않습니다.
func (s *state) openPicker() {
	var list []*resultInfo
	seen := map[string]bool{}
	for _, d := range s.dirs {
		var paths []string
		for p := range resultFiles([]string{d}) {
			paths = append(paths, p)
		}
		subs, _ := os.ReadDir(filepath.Join(d, "auth_info_out"))
		for _, e := range subs {
			if n := e.Name(); strings.HasPrefix(n, "merged_") && strings.HasSuffix(n, ".tsv") {
				paths = append(paths, filepath.Join(d, "auth_info_out", n))
			}
		}
		for _, p := range paths {
			abs, err := filepath.Abs(p)
			fi, serr := os.Stat(p)
			if err != nil || serr != nil || !fi.Mode().IsRegular() || seen[abs] {
				continue
			}
			seen[abs] = true
			info := s.stats[abs]
			if info == nil || !info.mtime.Equal(fi.ModTime()) {
				info = &resultInfo{path: abs, mtime: fi.ModTime()}
				s.stats[abs] = info
			}
			list = append(list, info)
		}
	}
	if len(list) == 0 {
		s.msg = "결과 파일이 없습니다 (results/*/account_result.tsv, auth_info_out/merged_*.tsv)"
		return
	}
	sort.Slice(list, func(i, k int) bool {
		if !list[i].mtime.Equal(list[k].mtime) {
			return list[i].mtime.After(list[k].mtime)
		}
		return list[i].path > list[k].path
	})
	s.pick = &picker{list: list, vis: 10}
}

func (s *state) pickKey(k tuiKey) {
	p := s.pick
	switch {
	case k.k == tkUp:
		p.sel = clamp(p.sel-1, len(p.list))
	case k.k == tkDown:
		p.sel = clamp(p.sel+1, len(p.list))
	case k.k == tkPgUp:
		p.sel = clamp(p.sel-p.vis, len(p.list))
	case k.k == tkPgDn:
		p.sel = clamp(p.sel+p.vis, len(p.list))
	case k.k == tkEsc || k.isRune('q'):
		s.pick = nil
	case k.k == tkEnter:
		t, err := load(p.list[p.sel].path)
		if err != nil {
			s.msg = err.Error()
			return
		}
		s.t, s.pick = t, nil
		s.sel, s.q, s.ri, s.top, s.rtop, s.right, s.detail = keyProblem, "", 0, 0, 0, false, false
	}
}

// uncounted 는 화면에 보이는 것 중 아직 세지 않은 첫 파일입니다.
func (s *state) uncounted() *resultInfo {
	if s.pick == nil {
		return nil
	}
	p := s.pick
	for i := p.top; i < len(p.list) && i < p.top+p.vis; i++ {
		if !p.list[i].counted {
			return p.list[i]
		}
	}
	return nil
}

func (s *state) pending() bool { return s.uncounted() != nil }

func (s *state) countOne() {
	info := s.uncounted()
	if info == nil {
		return
	}
	info.counted = true
	t, err := load(info.path)
	if info.err = err; err != nil {
		return
	}
	hosts, _ := byHost(t.rows)
	info.hosts, info.done, info.bad = len(hosts), len(doneHosts(t.rows)), 0
	for _, r := range t.rows {
		if classify(r.result) != catOK {
			info.bad++
		}
	}
}

// tail 은 폭 w 를 넘으면 앞을 … 로 줄입니다 (파일 이름 쪽을 남김).
func tail(s string, w int) string {
	if tuiStrWidth(s) <= w {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && tuiStrWidth(string(r)) > w-1 {
		r = r[1:]
	}
	return "…" + string(r)
}

func (s *state) pickScreen(width, height int) []string {
	w, p := width-1, s.pick
	if width < 40 || height < 10 {
		return []string{tuiTrunc("창이 너무 작습니다 (Esc 돌아가기)", w)}
	}
	foot := s.footer(w)
	if len(foot) > height/3 {
		foot = foot[:height/3]
	}
	h := height - 3 - len(foot) - 1
	p.vis = h
	p.top = scroll(p.top, p.sel, len(p.list), h)
	out := []string{
		tuiSegLine(true, w, tuiSeg{fmt.Sprintf("결과 선택  최신 순 %d개 중 %d번째  (* = 지금 화면)", len(p.list), p.sel+1), "1"}),
		tuiPaint(true, "90", tuiTrunc("  수정 시각    서버   완료  문제행  파일", w)),
		strings.Repeat("─", w),
	}
	cwd, _ := filepath.Abs(s.dir)
	now, _ := filepath.Abs(s.t.path)
	for i := p.top; i < p.top+h; i++ {
		if i >= len(p.list) {
			out = append(out, "")
			continue
		}
		e := p.list[i]
		mark := "  "
		if e.path == now {
			mark = "* "
		}
		counts := fmt.Sprintf("%5s  %5s  %6s", "…", "…", "…")
		if e.err != nil {
			counts = tuiPadR("읽을 수 없음", 20)
		} else if e.counted {
			counts = fmt.Sprintf("%5d  %5d  %6d", e.hosts, e.done, e.bad)
		}
		name := e.path
		if rel, err := filepath.Rel(cwd, e.path); err == nil && len(rel) < len(name) {
			name = rel
		}
		head := mark + e.mtime.Format("01-02 15:04") + "  " + counts + "  "
		l := tuiTrunc(head+tail(name, w-tuiStrWidth(head)), w)
		if i == p.sel {
			l = tuiPaint(true, selStyle(true), tuiPadR(l, w))
		}
		out = append(out, l)
	}
	out = append(out, strings.Repeat("─", w))
	for _, f := range foot {
		out = append(out, tuiTrunc(f, w))
	}
	return out
}
