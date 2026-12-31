package main

// 켤 때 프로그램 폴더의 파일을 자동으로 읽는다.
// 이름에 "기준표", "과거", "시간"이 있으면 그 자료로 읽고, 인시던트 목록은 이름과 상관없이 내용(C열의 번호)으로 알아본다.

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

var (
	autoExts    = []string{".xlsx", ".xlsm", ".xlsb", ".xls", ".csv"}
	resultName  = regexp.MustCompile(`^업무량_\d{8}_\d{6}`) // 이 프로그램이 만든 결과 파일
	incNumberRe = regexp.MustCompile(`^[A-Za-z]{2,}-?\d{3,}$`)
)

const maxIncidentTries = 5 // 내용을 열어 볼 파일 수. 보안 파일은 엑셀로 여는 데 시간이 걸린다

type autoFile struct {
	path, name string
	mod        time.Time
}

// autoFiles 는 폴더의 파일을 새것부터 종류별로 나눈다. kind 는 ref, hist, time, inc 다.
func autoFiles(dir string) map[string][]autoFile {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := map[string][]autoFile{}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !slices.Contains(autoExts, strings.ToLower(filepath.Ext(name))) || strings.HasPrefix(name, "~$") || resultName.MatchString(name) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		csv := strings.EqualFold(filepath.Ext(name), ".csv")
		kind := "inc"
		switch {
		case strings.Contains(name, "기준표") && !csv:
			kind = "ref"
		case strings.Contains(name, "과거") && !csv:
			kind = "hist"
		case strings.Contains(name, "시간") && !csv:
			kind = "time"
		}
		out[kind] = append(out[kind], autoFile{filepath.Join(dir, name), name, info.ModTime()})
	}
	for _, list := range out {
		sort.SliceStable(list, func(i, j int) bool { return list[i].mod.After(list[j].mod) })
	}
	return out
}

// looksLikeIncidents 는 읽은 번호의 대부분이 인시던트번호 모양인지 본다. 다른 표를 인시던트로 읽지 않게 한다.
func looksLikeIncidents(items []CSVItem) bool {
	n := 0
	for _, it := range items {
		if incNumberRe.MatchString(strings.TrimSpace(it.No)) {
			n++
		}
	}
	return len(items) > 0 && n*5 >= len(items)*4
}

type autoLoaded struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

type autoFailed struct {
	Name  string `json:"name"`
	Error string `json:"error"`
}

func readSmall(path string, max int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil || info.Size() > max {
		return nil, errors.New("파일이 너무 큽니다")
	}
	return io.ReadAll(f)
}

// handleAutoload 는 화면이 처음 열릴 때 한 번 부른다. 두 번째부터는 아무것도 하지 않는다.
func (s *Server) handleAutoload(w http.ResponseWriter, _ *http.Request) {
	loaded, failed := []autoLoaded{}, []autoFailed{}
	answer := func() {
		reply(w, http.StatusOK, map[string]any{"loaded": loaded, "failed": failed, "state": s.state()})
	}
	if s.autoDone.Load() {
		answer()
		return
	}
	if !s.begin(w) {
		return
	}
	defer s.busy.Store(false)
	s.autoDone.Store(true)
	files := autoFiles(s.outDir)
	d := s.st.Snapshot()
	current := map[string]struct{ path, read string }{"ref": {d.RefPath, d.RefTime}, "hist": {d.HistPath, d.HistTime}, "time": {d.TimePath, d.TimeRead}}
	for _, kind := range []string{"ref", "time", "hist"} {
		if len(files[kind]) == 0 {
			continue
		}
		f := files[kind][0]
		if now := current[kind]; strings.EqualFold(now.path, f.path) {
			if t, err := time.ParseInLocation(histTimeFormat, now.read, time.Local); err == nil && f.mod.Before(t) {
				continue // 읽은 뒤로 바뀌지 않았다
			}
		}
		if _, err := s.readKind(kind, f.path); err != nil {
			failed = append(failed, autoFailed{f.name, err.Error()})
			continue
		}
		loaded = append(loaded, autoLoaded{kind, f.name})
	}
	for i, f := range files["inc"] {
		if i >= maxIncidentTries {
			break
		}
		b, err := readSmall(f.path, maxBigBody)
		if err != nil {
			continue
		}
		items, _, _, err := ReadIncidentFile(b)
		if err != nil && needsExcel(f.name, b, err) {
			items, _, _, err = s.readIncident(f.path)
		}
		if err != nil || !looksLikeIncidents(items) {
			continue
		}
		s.csvMu.Lock()
		s.pool.Add(f.name, items)
		s.csvMu.Unlock()
		loaded = append(loaded, autoLoaded{"inc", f.name})
		break // 가장 새 파일 하나만
	}
	answer()
}
