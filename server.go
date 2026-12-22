package main

import (
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

//go:embed web
var webFiles embed.FS

const (
	maxBody          = 2 << 20
	heartbeatTimeout = 10 * time.Minute // 브라우저가 죽은 경우. 창이 뒤에 있으면 신호가 1분에 한 번으로 줄어든다
	closeGrace       = 10 * time.Second // 창 닫힘과 새로고침을 구분하는 시간
	csp              = "default-src 'self'; object-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
	pasteHint        = ". 확장의 [업무량용 복사]로 복사한 내용을 붙여넣으세요"
)

// 레지스트리의 잘못된 형식 때문에 스크립트가 막히지 않도록 직접 정한다.
var webTypes = map[string]string{
	".html": "text/html; charset=utf-8",
	".js":   "text/javascript; charset=utf-8",
	".css":  "text/css; charset=utf-8",
	".svg":  "image/svg+xml",
}

// ExcelAPI 는 엑셀을 쓰는 함수 묶음이다. 시험에서는 가짜로 바꾼다.
type ExcelAPI struct {
	ReadReference func(path string) ([]RefRow, error)
	ReadHistory   func(path string) ([]HistRow, error)
	WriteResult   func(histPath, outDir string, rows []OutRow, now time.Time) (string, error)
}

// Server 는 화면과 API 를 제공한다.
type Server struct {
	st                  *Store
	xl                  ExcelAPI
	token, host, outDir string
	api                 http.Handler

	pickFile func(kind, dir string) (string, error) // 취소하면 ""
	openPath func(path string, inFolder bool) error // inFolder 면 폴더에서 파일을 선택해 보여준다
	busy     atomic.Bool                            // 파일 선택, 읽기, 만들기는 한 번에 하나만
	beat     atomic.Int64                           // 마지막 요청 시각(초). 절전 시간도 세도록 벽시계를 쓴다
	closed   atomic.Int64                           // 창 닫힘 신호 시각(초). 0 이면 열려 있음
	mu       sync.Mutex
	lastOut  string // 마지막으로 만든 파일. 이 파일만 열 수 있다
}

// NewServer 는 서버를 만든다. host 는 "127.0.0.1:포트"다.
func NewServer(st *Store, xl ExcelAPI, token, host, outDir string) *Server {
	s := &Server{st: st, xl: xl, token: token, host: host, outDir: outDir, pickFile: pickExcelFile, openPath: shellOpen}
	s.beat.Store(time.Now().Unix())

	api := http.NewServeMux() // 다른 메서드는 405 가 된다
	api.HandleFunc("GET /api/state", func(w http.ResponseWriter, _ *http.Request) { reply(w, http.StatusOK, s.state()) })
	api.HandleFunc("POST /api/pick", s.handlePick)
	api.HandleFunc("POST /api/reload", s.handleReload)
	api.HandleFunc("POST /api/parse", s.handleParse)
	api.HandleFunc("POST /api/slots", s.handleSlots)
	api.HandleFunc("POST /api/generate", s.handleGenerate)
	api.HandleFunc("POST /api/open", s.handleOpen)
	api.HandleFunc("POST /api/heartbeat", func(w http.ResponseWriter, _ *http.Request) { reply(w, http.StatusOK, struct{}{}) })
	api.HandleFunc("POST /api/closing", func(w http.ResponseWriter, _ *http.Request) {
		s.closed.Store(time.Now().Unix())
		reply(w, http.StatusOK, struct{}{})
	})
	s.api = api
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Security-Policy", csp)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	if o := r.Header.Get("Origin"); r.Host != s.host || (o != "" && o != "http://"+s.host) {
		fail(w, http.StatusForbidden, "허용되지 않은 접근입니다")
		return
	}
	if !strings.HasPrefix(r.URL.Path, "/api/") {
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name == "" {
			name = "index.html"
		}
		b, err := webFiles.ReadFile("web/" + name)
		if err != nil {
			fail(w, http.StatusNotFound, "없는 화면입니다")
			return
		}
		h.Set("Content-Type", webTypes[filepath.Ext(name)])
		w.Write(b)
		return
	}
	if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Token")), []byte(s.token)) != 1 {
		fail(w, http.StatusForbidden, "허용되지 않은 접근입니다. 프로그램을 다시 실행하세요")
		return
	}
	s.touch()
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	s.api.ServeHTTP(w, r)
}

// touch 는 창이 살아 있음을 기록한다.
func (s *Server) touch() {
	s.beat.Store(time.Now().Unix())
	s.closed.Store(0)
}

// shouldExit 는 창이 닫혔거나 오래 소식이 없는지 본다. 엑셀 작업 중에는 끝내지 않는다.
func (s *Server) shouldExit(now time.Time) bool {
	if s.busy.Load() {
		return false
	}
	t, closed := now.Unix(), s.closed.Load()
	return t-s.beat.Load() > int64(heartbeatTimeout/time.Second) ||
		closed > 0 && t-closed > int64(closeGrace/time.Second)
}

func reply(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, msg string) {
	reply(w, code, map[string]string{"error": msg})
}

// readBody 는 JSON 본문을 읽는다. 실패하면 응답까지 보내고 false 를 준다.
func readBody(w http.ResponseWriter, r *http.Request, v any) bool {
	err := json.NewDecoder(r.Body).Decode(v)
	var tooBig *http.MaxBytesError
	switch {
	case err == nil:
		return true
	case errors.As(err, &tooBig):
		fail(w, http.StatusRequestEntityTooLarge, "내용이 너무 큽니다(최대 2MB). 나누어 붙여넣으세요")
	default:
		fail(w, http.StatusBadRequest, "요청 형식이 잘못되었습니다")
	}
	return false
}

// begin 은 오래 걸리는 작업을 하나만 허용한다. true 면 끝날 때 s.busy.Store(false) 를 불러야 한다.
func (s *Server) begin(w http.ResponseWriter) bool {
	if !s.busy.CompareAndSwap(false, true) {
		fail(w, http.StatusConflict, "다른 작업이 진행 중입니다. 끝난 뒤 다시 시도하세요")
		return false
	}
	return true
}

// ---------- 1 파일 ----------

type fileState struct {
	Path    string `json:"path"`
	Count   int    `json:"count"`
	Time    string `json:"time"`
	Missing bool   `json:"missing"`
}

type stateReply struct {
	Refs      []RefRow  `json:"refs"`
	Ref       fileState `json:"ref"`
	Hist      fileState `json:"hist"`
	Cancelled bool      `json:"cancelled"`
}

func (s *Server) state() stateReply {
	d := s.st.Snapshot()
	return stateReply{
		Refs: append([]RefRow{}, d.Refs...),
		Ref:  fileState{Path: d.RefPath, Count: len(d.Refs), Time: d.RefTime, Missing: isMissing(d.RefPath)},
		Hist: fileState{Path: d.HistPath, Count: len(d.Hist), Time: d.HistTime, Missing: isMissing(d.HistPath)},
	}
}

// isMissing 은 저장된 파일이 없어졌는지 본다. 끊긴 네트워크 폴더에서 오래 기다리지 않는다.
func isMissing(path string) bool {
	if path == "" {
		return false
	}
	found := make(chan bool, 1)
	go func() {
		st, err := os.Stat(path)
		found <- err == nil && !st.IsDir()
	}()
	select {
	case ok := <-found:
		return !ok
	case <-time.After(2 * time.Second):
		return true
	}
}

// excelPath 는 사용자가 입력한 경로를 확인한다.
func excelPath(p string) (string, error) {
	p = strings.TrimSpace(strings.Trim(strings.TrimSpace(p), `"`))
	if !filepath.IsAbs(p) {
		return "", errors.New(`파일의 전체 경로를 입력하세요. 예: C:\업무\기준표.xlsx`)
	}
	if !slices.Contains([]string{".xlsx", ".xlsm", ".xlsb", ".xls"}, strings.ToLower(filepath.Ext(p))) {
		return "", errors.New("엑셀 파일(.xlsx, .xlsm, .xlsb, .xls)을 고르세요")
	}
	return filepath.Clean(p), nil
}

func (s *Server) storedPath(kind string) (path string, ok bool) {
	d := s.st.Snapshot()
	switch kind {
	case "ref":
		return d.RefPath, true
	case "hist":
		return d.HistPath, true
	}
	return "", false
}

// handlePick 은 path 가 있으면 그 파일을, 없으면 파일 창에서 고른 파일을 읽는다.
func (s *Server) handlePick(w http.ResponseWriter, r *http.Request) {
	var req struct{ Kind, Path string }
	if !readBody(w, r, &req) {
		return
	}
	old, ok := s.storedPath(req.Kind)
	if !ok {
		fail(w, http.StatusBadRequest, "알 수 없는 파일 종류입니다")
		return
	}
	if !s.begin(w) {
		return
	}
	defer s.busy.Store(false)
	path := req.Path
	if strings.TrimSpace(path) == "" {
		dir := ""
		if old != "" {
			dir = filepath.Dir(old)
		}
		var err error
		if path, err = s.pickFile(req.Kind, dir); err != nil {
			fail(w, http.StatusInternalServerError, err.Error())
			return
		}
		if path == "" {
			st := s.state()
			st.Cancelled = true
			reply(w, http.StatusOK, st)
			return
		}
	}
	path, err := excelPath(path)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	s.load(w, req.Kind, path)
}

func (s *Server) handleReload(w http.ResponseWriter, r *http.Request) {
	var req struct{ Kind string }
	if !readBody(w, r, &req) {
		return
	}
	path, _ := s.storedPath(req.Kind)
	if path == "" {
		fail(w, http.StatusBadRequest, "파일을 먼저 선택하세요")
		return
	}
	if !s.begin(w) {
		return
	}
	defer s.busy.Store(false)
	s.load(w, req.Kind, path)
}

// load 는 파일을 읽어 저장한다. 읽지 못하면 이전 자료를 그대로 둔다.
func (s *Server) load(w http.ResponseWriter, kind, path string) {
	var set func(*Data)
	var err error
	now := time.Now().Format("2006-01-02 15:04")
	if kind == "ref" {
		var rows []RefRow
		rows, err = s.xl.ReadReference(path)
		set = func(d *Data) { d.RefPath, d.Refs, d.RefTime = path, rows, now }
	} else {
		var rows []HistRow
		rows, err = s.xl.ReadHistory(path)
		set = func(d *Data) { d.HistPath, d.Hist, d.HistTime = path, rows, now }
	}
	if err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	if err := s.st.Update(set); err != nil {
		fail(w, http.StatusInternalServerError, saveFailed)
		return
	}
	reply(w, http.StatusOK, s.state())
}

// 저장 오류의 원문에는 폴더 경로가 있어 보여주지 않는다.
const saveFailed = "읽은 내용을 저장하지 못했습니다. 프로그램 폴더에 쓸 수 있는지 확인하세요"

// ---------- 2 붙여넣기 ----------

// slotReply 는 양식 문장의 조각과 자리별 값이다.
type slotReply struct {
	Parts  []string `json:"parts"`
	Slots  []Slot   `json:"slots"`
	Values []string `json:"values"`
}

type parsedItem struct {
	Incident
	slotReply
	Suggestion Suggestion `json:"suggestion"`
	Ref        *RefRow    `json:"ref"` // 제안한 행. 없으면 null
	Duplicate  bool       `json:"duplicate"`
	DupPast    bool       `json:"dupPast"`  // 과거 업무량이나 이미 만든 파일에 있음
	DupPaste   bool       `json:"dupPaste"` // 붙여넣은 내용에 두 번 이상 있음
}

// realWork 는 작업내용을 한 줄로 만든다. "확인 필요"는 작업내용이 아니다.
func realWork(work string) string {
	work = strings.Join(strings.Fields(work), " ")
	if work == needCheck {
		return ""
	}
	return work
}

func fillSlots(work, template string) slotReply {
	parts, slots := SplitTemplate(template)
	return slotReply{Parts: parts, Slots: append([]Slot{}, slots...), Values: ExtractValues(realWork(work), slots)}
}

func incKey(no string) string { return strings.ToUpper(strings.TrimSpace(no)) }

// usedNumbers 는 과거 업무량과 이미 만든 파일의 번호다. 한 칸에 여러 번호가 있으면 나누어 본다.
func usedNumbers(d Data) map[string]bool {
	used := map[string]bool{}
	for _, no := range d.Known {
		used[incKey(no)] = true
	}
	for _, h := range d.Hist {
		used[incKey(h.No)] = true
		for _, no := range strings.FieldsFunc(h.No, func(r rune) bool { return strings.ContainsRune(" ,;/\t\r\n", r) }) {
			used[incKey(no)] = true
		}
	}
	return used
}

func (s *Server) handleParse(w http.ResponseWriter, r *http.Request) {
	var req struct{ Text string }
	if !readBody(w, r, &req) {
		return
	}
	incs, warnings, err := ParseSummary(req.Text)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error()+pasteHint)
		return
	}
	if len(incs) == 0 {
		fail(w, http.StatusBadRequest, "인시던트 번호가 있는 항목이 없습니다"+pasteHint)
		return
	}
	d := s.st.Snapshot()
	used, seen := usedNumbers(d), map[string]int{}
	for _, in := range incs {
		seen[incKey(in.No)]++
	}
	items := make([]parsedItem, len(incs))
	workers := make(chan struct{}, runtime.NumCPU())
	var wg sync.WaitGroup
	for i, in := range incs {
		workers <- struct{}{}
		wg.Go(func() { // 과거 자료가 많으면 제안이 느려 나누어 계산한다
			defer func() { <-workers }()
			it := parsedItem{Incident: in, slotReply: slotReply{Parts: []string{}, Slots: []Slot{}, Values: []string{}}}
			it.Work = realWork(in.Work)
			it.Suggestion = Suggest(it.Work, d.Refs, d.Hist, d.Learned)
			if n := it.Suggestion.Row; n >= 0 {
				it.Ref = &d.Refs[n]
				it.slotReply = fillSlots(it.Work, it.Ref.Template)
			}
			it.DupPast, it.DupPaste = used[incKey(in.No)], seen[incKey(in.No)] > 1
			it.Duplicate = it.DupPast || it.DupPaste
			items[i] = it
		})
	}
	wg.Wait()
	reply(w, http.StatusOK, map[string]any{"items": items, "warnings": append([]string{}, warnings...)})
}

func (s *Server) handleSlots(w http.ResponseWriter, r *http.Request) {
	var req struct{ Work, Template string }
	if readBody(w, r, &req) {
		reply(w, http.StatusOK, fillSlots(req.Work, req.Template))
	}
}

// ---------- 3 엑셀 만들기 ----------

// genRow 는 화면에서 확인한 한 행이다. Work 는 요약의 원래 작업내용이고, 결과 문장은 서버가 만든다.
type genRow struct {
	Date   string   `json:"date"`
	No     string   `json:"no"`
	User   string   `json:"user"`
	Dept   string   `json:"dept"`
	Work   string   `json:"work"`
	Gubun  string   `json:"gubun"` // 구분만 고른 경우
	Ref    *RefRow  `json:"ref"`   // 고른 기준표 행
	Values []string `json:"values"`
	Unsure bool     `json:"unsure"`
}

func (s *Server) handleGenerate(w http.ResponseWriter, r *http.Request) {
	var req struct{ Rows []genRow }
	if !readBody(w, r, &req) {
		return
	}
	if len(req.Rows) == 0 {
		fail(w, http.StatusBadRequest, "엑셀로 만들 행이 없습니다. 요약을 먼저 붙여넣으세요")
		return
	}
	if !s.begin(w) {
		return
	}
	defer s.busy.Store(false)

	d := s.st.Snapshot()
	var out []OutRow
	var learned []Learned
	var numbers []string
	for _, g := range req.Rows {
		o := OutRow{Date: g.Date, Gubun: strings.TrimSpace(g.Gubun), User: strings.TrimSpace(g.User), Dept: strings.TrimSpace(g.Dept), No: strings.TrimSpace(g.No)}
		if g.Ref != nil {
			if !slices.Contains(d.Refs, *g.Ref) {
				fail(w, http.StatusBadRequest, "기준표가 바뀌어 없는 행이 선택되어 있습니다. 요약을 다시 읽고 확인하세요")
				return
			}
			for i, v := range g.Values {
				g.Values[i] = strings.Join(strings.Fields(v), " ")
			}
			parts, slots := SplitTemplate(g.Ref.Template)
			o.Gubun, o.Detail, o.Work, o.Unsure = g.Ref.Gubun, g.Ref.Detail, Render(parts, slots, g.Values), g.Unsure
			if work := realWork(g.Work); work != "" && !g.Unsure {
				learned = append(learned, Learned{Work: work, Gubun: g.Ref.Gubun, Detail: g.Ref.Detail, Template: g.Ref.Template})
			}
		}
		out = append(out, o)
		numbers = append(numbers, o.No)
	}

	path, err := s.xl.WriteResult(d.HistPath, s.outDir, out, time.Now())
	if err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	s.mu.Lock()
	s.lastOut = path
	s.mu.Unlock()

	res := map[string]any{"name": filepath.Base(path), "path": path, "learned": len(learned)}
	err = s.st.Update(func(d *Data) {
		d.Learned = append(d.Learned, learned...)
		known := map[string]bool{}
		for _, no := range d.Known {
			known[incKey(no)] = true
		}
		for _, no := range numbers {
			if k := incKey(no); k != "" && !known[k] {
				known[k] = true
				d.Known = append(d.Known, no)
			}
		}
	})
	if err != nil {
		res["learned"] = 0
		res["warning"] = "엑셀 파일은 만들었지만 선택한 내용을 기억하지 못했습니다. 프로그램 폴더에 쓸 수 있는지 확인하세요"
	}
	reply(w, http.StatusOK, res)
}

// handleOpen 은 마지막으로 만든 파일만 연다. 요청에 든 경로는 쓰지 않는다.
func (s *Server) handleOpen(w http.ResponseWriter, r *http.Request) {
	var req struct{ What string }
	if !readBody(w, r, &req) {
		return
	}
	s.mu.Lock()
	path := s.lastOut
	s.mu.Unlock()
	if path == "" || (req.What != "file" && req.What != "folder") {
		fail(w, http.StatusBadRequest, "열 수 있는 파일이 없습니다. 엑셀을 먼저 만드세요")
		return
	}
	if isMissing(path) {
		fail(w, http.StatusNotFound, "만든 파일을 찾을 수 없습니다. 옮기거나 지웠는지 확인하세요")
		return
	}
	if err := s.openPath(path, req.What == "folder"); err != nil {
		fail(w, http.StatusInternalServerError, "파일을 열지 못했습니다. 폴더에서 직접 여세요")
		return
	}
	reply(w, http.StatusOK, struct{}{})
}
