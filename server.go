package main

import (
	"context"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"
)

//go:embed web
var webFiles embed.FS

const (
	maxBody          = 2 << 20
	maxBigBody       = 20 << 20         // 인시던트 목록, 초안, 엑셀 만들기
	heartbeatTimeout = 10 * time.Minute // 브라우저가 죽은 경우. 창이 뒤에 있으면 신호가 1분에 한 번으로 줄어든다
	closeGrace       = 10 * time.Second // 창 닫힘과 새로고침을 구분하는 시간
	csp              = "default-src 'self'; object-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
	maxRows          = 2000 // 목록 한 번에 만들 수 있는 행 수
	maxCellRunes     = 5000 // 엑셀 한 칸의 한도(32,767자)보다 넉넉히 작게 잡는다
	maxLearnRunes    = 300
	resumeName       = "이어서 수정" // 초안에서 되살린 인시던트의 첨부 이름
	internalError    = "처리 중 문제가 생겼습니다. 다시 시도하고, 계속되면 프로그램을 다시 실행하세요"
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
	ReadReference func(path string) ([]RefRow, RefSheet, error)
	ReadHistory   func(path string) ([]HistRow, error)
	ReadIncident  func(path string) (items []CSVItem, skipped int, sheet string, err error)
	WriteResult   func(histPath, outDir string, rows []OutRow, opt WriteOptions, now time.Time) (WriteReport, error)
	ReadTimes     func(path string) ([]TimeRow, error)
}

// Server 는 화면과 API 를 제공한다.
type Server struct {
	autoDone atomic.Bool // 폴더 자동 읽기를 이미 했다

	st                  *Store
	xl                  ExcelAPI
	token, host, outDir string
	api                 http.Handler
	draft               *Draft
	pool                Pool       // 첨부한 목록 파일을 합친 인시던트
	csvMu               sync.Mutex // 첨부는 한 번에 하나씩 합친다

	analyze  func(m *Matcher, detail string) Analysis
	pickFile func(kind, dir string) (string, error) // 취소하면 ""
	openPath func(path string, inFolder bool) error // inFolder 면 폴더에서 파일을 선택해 보여준다
	busy     atomic.Bool                            // 파일 선택, 읽기, 만들기는 한 번에 하나만
	beat     atomic.Int64                           // 마지막 요청 시각(초). 절전 시간도 세도록 벽시계를 쓴다
	closed   atomic.Int64                           // 창 닫힘 신호 시각(초). 0 이면 열려 있음
	mu       sync.Mutex
	reading  atomic.Int32 // 엑셀로 여는 중인 목록 파일 수
	csvRound int          // 첨부를 비운 횟수. csvMu 로 지킨다
	incDir   string       // 목록 파일을 마지막으로 고른 폴더
	lastOut  string       // 마지막으로 만든 파일. 이 파일만 열 수 있다
	past     pastIndex
}

// NewServer 는 서버를 만든다. host 는 "127.0.0.1:포트"다.
func NewServer(st *Store, xl ExcelAPI, token, host, outDir string) *Server {
	s := &Server{st: st, xl: xl, token: token, host: host, outDir: outDir, analyze: (*Matcher).Analyze, pickFile: pickExcelFile, openPath: shellOpen}
	s.draft = &Draft{path: filepath.Join(filepath.Dir(st.path), "worklog-draft.json")}
	s.beat.Store(time.Now().Unix())

	api := http.NewServeMux() // 다른 메서드는 405 가 된다
	api.HandleFunc("GET /api/state", func(w http.ResponseWriter, _ *http.Request) { reply(w, http.StatusOK, s.state()) })
	api.HandleFunc("GET /api/settings", s.handleSettingsGet)
	api.HandleFunc("POST /api/settings", s.handleSettingsSave)
	api.HandleFunc("POST /api/settings/test", s.handleSettingsTest)
	api.HandleFunc("POST /api/settings/impact", s.handleSettingsImpact)
	api.HandleFunc("POST /api/settings/export", s.handleSettingsExport)
	api.HandleFunc("POST /api/settings/import/preview", s.handleImportPreview)
	api.HandleFunc("POST /api/settings/import/apply", s.handleImportApply)
	api.HandleFunc("POST /api/settings/import/undo", s.handleImportUndo)
	api.HandleFunc("POST /api/pick", s.handlePick)
	api.HandleFunc("POST /api/autoload", s.handleAutoload)
	api.HandleFunc("POST /api/reload", s.handleReload)
	api.HandleFunc("POST /api/csv", s.handleCSV)
	api.HandleFunc("POST /api/csv/pick", s.handleCSVPick)
	api.HandleFunc("POST /api/csv/clear", s.handleCSVClear)
	api.HandleFunc("POST /api/rows", s.handleRows)
	api.HandleFunc("POST /api/import", s.handleImport)
	api.HandleFunc("POST /api/incident", s.handleIncident)
	api.HandleFunc("POST /api/people", s.handlePeople)
	api.HandleFunc("GET /api/infra", s.handleInfra)
	api.HandleFunc("GET /api/uses", s.handleUses)
	api.HandleFunc("POST /api/use", s.handleUse)
	api.HandleFunc("POST /api/times/clear", s.handleTimesClear)
	api.HandleFunc("POST /api/ui", s.handleUI)
	api.HandleFunc("POST /api/window", s.handleWindow)
	api.HandleFunc("POST /api/like", s.handleLike)
	api.HandleFunc("POST /api/judge", s.handleJudge)
	api.HandleFunc("POST /api/teachWords", s.handleTeachWords)
	api.HandleFunc("POST /api/teach", s.handleTeach)
	api.HandleFunc("POST /api/teachCheck", s.handleTeachCheck)
	api.HandleFunc("POST /api/unteach", s.handleUnteach)
	api.HandleFunc("POST /api/accuracy", s.handleAccuracy)
	api.HandleFunc("POST /api/slots", s.handleSlots)
	api.HandleFunc("POST /api/complete", s.handleComplete)
	api.HandleFunc("GET /api/draft", s.handleDraftLoad)
	api.HandleFunc("POST /api/draft", s.handleDraftSave)
	api.HandleFunc("POST /api/draft/clear", s.handleDraftClear)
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
	defer func() {
		if recover() != nil { // 패닉 값에는 인시던트 내용이 있을 수 있어 어디에도 쓰지 않는다
			os.Stderr.Write(debug.Stack())
			fail(w, http.StatusInternalServerError, internalError)
		}
	}()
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
	limit := int64(maxBody)
	if slices.Contains([]string{"/api/csv", "/api/import", "/api/draft", "/api/generate", "/api/settings", "/api/settings/test"}, r.URL.Path) {
		limit = maxBigBody
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	s.api.ServeHTTP(w, r)
}

// touch 는 창이 살아 있음을 기록한다.
func (s *Server) touch() {
	s.beat.Store(time.Now().Unix())
	s.closed.Store(0)
}

// shouldExit 는 창이 닫혔거나 오래 소식이 없는지 본다. 엑셀 작업이나 과거 기록 준비 중에는 끝내지 않는다.
func (s *Server) shouldExit(now time.Time) bool {
	if s.busy.Load() || s.reading.Load() > 0 || s.past.running() {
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
		fail(w, http.StatusRequestEntityTooLarge, "내용이 너무 큽니다. 목록을 나누어 진행하세요")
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

// eachParallel 은 fn(0)~fn(n-1) 을 CPU 수만큼 나누어 부른다. 과거 자료가 많으면 제안이 느리기 때문이다.
// 하나라도 패닉이 나면 false 를 주고, 프로그램은 계속된다.
func eachParallel(n int, fn func(i int)) bool { return eachLimited(runtime.NumCPU(), n, fn) }

// eachLimited 는 eachParallel 과 같고 한 번에 limit 개까지만 돌린다.
func eachLimited(limit, n int, fn func(i int)) bool {
	var failed atomic.Bool
	workers := make(chan struct{}, limit)
	var wg sync.WaitGroup
	for i := range n {
		workers <- struct{}{}
		wg.Go(func() {
			defer func() {
				if recover() != nil {
					os.Stderr.Write(debug.Stack())
					failed.Store(true)
				}
				<-workers
			}()
			fn(i)
		})
	}
	wg.Wait()
	return !failed.Load()
}

// ---------- 1 파일 ----------

type fileState struct {
	Path    string `json:"path"`
	Count   int    `json:"count"`
	Time    string `json:"time"`
	Missing bool   `json:"missing"`
}

type stateReply struct {
	Version string `json:"version"`
	csvReply
	Refs     []RefRow  `json:"refs"` // 각 행의 time 은 기준표 4번째 칸(분이나 함수)이다
	Ref      fileState `json:"ref"`
	RefSheet string    `json:"refSheet"` // 결과 파일에 넣을 기준표 시트 이름. 없으면 빈 글(기준표를 다시 읽어야 함수가 기준표를 쓸 수 있다)
	Hist     fileState `json:"hist"`
	TimeFile fileState `json:"time"` // 시간 데이터 엑셀
	// Times 는 다듬은 세부내용마다의 분이다. 붙여넣은 행의 빈 시간을 채우는 데 쓴다.
	Times     map[string]string `json:"times"`
	TimeNames []string          `json:"timeNames"`
	UI        UIPrefs           `json:"ui"`
	Ready     bool              `json:"ready"`     // 과거 기록을 쓸 준비가 됨
	HistError string            `json:"histError"` // 과거 기록을 쓰지 못하는 이유. 없으면 빈 글
	Cancelled bool              `json:"cancelled"`
}

func (s *Server) state() stateReply {
	d := s.st.Snapshot()
	ready, msg := s.past.ready()
	return stateReply{
		Version: version, csvReply: s.csvState(), Ready: ready, HistError: msg,
		Refs: append([]RefRow{}, d.Refs...), RefSheet: d.refSheetName(),
		TimeFile: fileState{Path: d.TimePath, Count: len(d.Times), Time: d.TimeRead, Missing: isMissing(d.TimePath)},
		Times:    timeMap(d.Times), TimeNames: timeNames(d.Times), UI: d.UI,
		Ref:  fileState{Path: d.RefPath, Count: len(d.Refs), Time: d.RefTime, Missing: isMissing(d.RefPath)},
		Hist: fileState{Path: d.HistPath, Count: d.histCount(), Time: d.HistTime, Missing: isMissing(d.HistPath)},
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
	case "time":
		return d.TimePath, true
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
	if code, err := s.readKind(kind, path); err != nil {
		fail(w, code, err.Error())
		return
	}
	reply(w, http.StatusOK, s.state())
}

// readKind 는 load 의 읽고 저장하는 부분이다. 실패하면 답할 상태 번호를 함께 준다.
func (s *Server) readKind(kind, path string) (int, error) {
	var save func() error
	var err error
	now := time.Now().Format(histTimeFormat)
	if kind == "ref" {
		var rows []RefRow
		var sheet RefSheet
		rows, sheet, err = s.xl.ReadReference(path)
		save = func() error {
			return s.st.Update(func(d *Data) {
				d.RefPath, d.Refs, d.RefTime, d.RefSheet = path, rows, now, nil
				if sheet.Name != "" {
					d.RefSheet = &sheet
				}
			})
		}
	} else if kind == "time" {
		var rows []TimeRow
		rows, err = s.xl.ReadTimes(path)
		save = func() error {
			return s.st.Update(func(d *Data) { d.TimePath, d.TimeRead, d.Times = path, now, rows })
		}
	} else {
		var rows []HistRow
		rows, err = s.xl.ReadHistory(path)
		save = func() error {
			if err := s.st.SaveHistory(path, now, rows); err != nil {
				return err
			}
			s.startPast(func() ([]HistRow, string) { return rows, "" })
			return nil
		}
	}
	if err != nil {
		return http.StatusBadGateway, err
	}
	if err := save(); err != nil {
		return http.StatusInternalServerError, errors.New(saveFailed)
	}
	return http.StatusOK, nil
}

// 저장 오류의 원문에는 폴더 경로가 있어 보여주지 않는다.
const saveFailed = "읽은 내용을 저장하지 못했습니다. 프로그램 폴더에 쓸 수 있는지 확인하세요"

// ---------- 2 인시던트 목록 첨부와 행 만들기 ----------

type csvReply struct {
	Files []PoolFile `json:"files"`
	Total int        `json:"total"` // 합친 인시던트 수
}

func (s *Server) csvState() csvReply { return csvReply{s.pool.Files(), s.pool.Len()} }

// uploadName 은 화면에 보일 파일 이름이다. 폴더와 제어 문자를 뺀다.
func uploadName(name string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(name, ""))
	name = strings.TrimSpace(name[strings.LastIndexAny(name, `/\`)+1:])
	if name == "" {
		return "이름 없는 파일"
	}
	if rs := []rune(name); len(rs) > 200 {
		name = string(rs[:200])
	}
	return name
}

const fileTooBig = "파일이 너무 큽니다(최대 20MB). 기간을 나누어 내려받은 뒤 첨부하세요"

// handleCSV 는 목록 파일(CSV, xlsx) 한 개의 바이트를 받아 합친다. 읽지 못하면 앞의 첨부는 그대로다. 엑셀 작업 중에도 받는다.
// 직접 읽지 못하는 파일은 임시 사본을 엑셀로 연다. 브라우저는 원래 경로를 알려 주지 않는다.
func (s *Server) handleCSV(w http.ResponseWriter, r *http.Request) {
	b, err := io.ReadAll(r.Body)
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &tooBig):
		fail(w, http.StatusRequestEntityTooLarge, fileTooBig)
		return
	case err != nil:
		fail(w, http.StatusBadRequest, "파일을 끝까지 받지 못했습니다. 다시 첨부하세요")
		return
	}
	name := uploadName(r.URL.Query().Get("name"))
	s.addIncidents(w, name, b, func(direct error) (items []CSVItem, skipped int, sheet string, err error) {
		err = withIncidentCopy(incidentExt(name, b, direct), b, func(path string) (err error) {
			items, skipped, sheet, err = s.readIncident(path)
			return err
		})
		if err != nil {
			err = fmt.Errorf("%w. 보안 파일은 사본이 열리지 않을 수 있습니다. [원본 위치에서 읽기]로 이 파일을 골라 주세요", err)
		}
		return
	})
}

// handleCSVPick 은 파일 창에서 고른 목록 파일을 원래 위치에서 읽는다. 사본이 열리지 않는 보안 파일을 위한 길이다.
func (s *Server) handleCSVPick(w http.ResponseWriter, _ *http.Request) {
	if !s.begin(w) {
		return
	}
	defer s.busy.Store(false)
	s.mu.Lock()
	dir := s.incDir
	s.mu.Unlock()
	if dir == "" {
		if home, err := os.UserHomeDir(); err == nil {
			dir = filepath.Join(home, "Downloads")
		}
	}
	path, err := s.pickFile("inc", dir)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if path == "" {
		reply(w, http.StatusOK, struct {
			csvReply
			Cancelled bool `json:"cancelled"`
		}{s.csvState(), true})
		return
	}
	s.mu.Lock()
	s.incDir = filepath.Dir(path)
	s.mu.Unlock()
	if !slices.Contains(incidentExts, strings.ToLower(filepath.Ext(path))) {
		fail(w, http.StatusBadRequest, "엑셀(.xlsx, .xls)이나 CSV 파일을 고르세요")
		return
	}
	st, err := os.Stat(path)
	if err != nil || st.IsDir() {
		fail(w, http.StatusBadRequest, "파일을 찾을 수 없습니다. 다시 고르세요")
		return
	}
	if st.Size() > maxBigBody {
		fail(w, http.StatusRequestEntityTooLarge, fileTooBig)
		return
	}
	b, err := os.ReadFile(path)
	if err != nil { // 이 프로그램이 읽지 못해도 엑셀은 열 수 있다
		b = []byte{0}
	}
	s.addIncidents(w, uploadName(path), b, func(error) ([]CSVItem, int, string, error) {
		items, skipped, sheet, err := s.readIncident(path)
		if err != nil {
			err = fmt.Errorf("%w. 이 파일이 엑셀에서 직접 열리는지 확인하세요", err)
		}
		return items, skipped, sheet, err
	})
}

// readIncident 는 엑셀로 읽는다. 읽는 동안에는 창이 닫혀도 프로그램이 끝나지 않는다.
func (s *Server) readIncident(path string) ([]CSVItem, int, string, error) {
	s.reading.Add(1)
	defer s.reading.Add(-1)
	items, skipped, sheet, err := s.xl.ReadIncident(path)
	if err == nil && garbled(items) {
		err = errCSVUnreadable
	}
	return items, skipped, sheet, err
}

// addIncidents 는 목록 파일을 직접 읽고, 안 되면 byExcel 로 읽어 합친 뒤 답한다.
// 엑셀은 느리므로 그동안 csvMu 를 쥐지 않는다. 그 사이 첨부를 비웠으면 합치지 않는다.
func (s *Server) addIncidents(w http.ResponseWriter, name string, b []byte, byExcel func(direct error) ([]CSVItem, int, string, error)) {
	direct := func() (items []CSVItem, skipped int, sheet string, round int, err error) {
		s.csvMu.Lock()
		defer s.csvMu.Unlock()
		items, skipped, sheet, err = ReadIncidentFile(b)
		return items, skipped, sheet, s.csvRound, err
	}
	items, skipped, sheet, round, err := direct()
	excel := err != nil && needsExcel(name, b, err)
	if excel {
		items, skipped, sheet, err = byExcel(err)
	}
	s.csvMu.Lock()
	defer s.csvMu.Unlock()
	switch {
	case err != nil:
		fail(w, http.StatusBadRequest, err.Error())
		return
	case round != s.csvRound:
		fail(w, http.StatusConflict, "읽는 동안 첨부를 비워서 이 파일은 넣지 않았습니다. 필요하면 다시 첨부하세요")
		return
	}
	added, merged := s.pool.Add(name, items)
	reply(w, http.StatusOK, struct {
		csvReply
		Name    string `json:"name"`
		Added   int    `json:"added"`
		Merged  int    `json:"merged"`
		Skipped int    `json:"skipped"`
		Sheet   string `json:"sheet"` // 보이는 시트가 여럿일 때 읽은 시트
		Excel   bool   `json:"excel"` // 엑셀로 열어 읽음
	}{s.csvState(), name, added, merged, skipped, sheet, excel})
}

func (s *Server) handleCSVClear(w http.ResponseWriter, _ *http.Request) {
	s.csvMu.Lock()
	defer s.csvMu.Unlock()
	s.csvRound++
	s.pool.Clear()
	reply(w, http.StatusOK, s.csvState())
}

// slotReply 는 양식 문장의 조각, 자리별 값, 값을 채운 문장이다.
type slotReply struct {
	Parts  []string `json:"parts"`
	Slots  []Slot   `json:"slots"`
	Values []string `json:"values"`
	Text   string   `json:"text"`
}

// gridRow 는 목록 한 줄로 만든 화면의 한 행이다.
type gridRow struct {
	Infra      string      `json:"infra,omitempty"`    // 호스트 이름으로 정한 인프라구분
	InfraWhy   string      `json:"infraWhy,omitempty"` // Infra 가 추측일 때 이유(none, mixed). 확실하면 빈 글
	Date       string      `json:"date"`
	No         string      `json:"no"`   // 목록에 적은 그대로
	Line       int         `json:"line"` // 목록의 줄 번호
	User       string      `json:"user"`
	Dept       string      `json:"dept"`
	Detail     string      `json:"detail"`     // K열 상세 내용
	Found      bool        `json:"found"`      // 첨부한 파일에 있음
	Ref        *RefRow     `json:"ref"`        // 제안한 행. 없으면 null
	Suggestion Suggestion  `json:"suggestion"` // row -1 은 제안 없음
	Candidates []Candidate `json:"candidates"` // 점수가 높은 기준표 행. 제안이 있으면 첫 번째가 제안한 행이다
	slotReply
	DupPast bool `json:"dupPast"` // 과거 업무량이나 이미 만든 파일에 있음
	DupList bool `json:"dupList"` // 목록에 두 번 이상 있음
	// Time 은 화면에 보일 처리시간이다. 분(숫자 글)이나 = 로 시작하는 함수(고르지 않은 첫 행 기준 그대로)이고 없으면 빈 글이다.
	// TimeFrom 은 출처로 ref(기준표), times(시간표), past(가장 많이 쓴 과거 시간, 추정), 없으면 빈 글이다.
	Time     string `json:"time"`
	TimeFrom string `json:"timeFrom"`
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func fillSlots(detail, template string, hr ...*hostCfg) slotReply {
	parts, slots := SplitTemplate(template)
	if len(hr) > 0 && hr[0] != nil && hr[0].works[squash(template)] {
		markHostSlot(slots)
	}
	values := ExtractDetail(detail, slots, hr...)
	return slotReply{Parts: parts, Slots: append([]Slot{}, slots...), Values: values, Text: Render(parts, slots, values)}
}

// markHostSlot 은 설정에서 고른 작업내용의 첫 빈자리를 호스트 이름 자리로 본다.
func markHostSlot(slots []Slot) {
	for i := range slots {
		if slots[i].Kind == KindTarget {
			return
		}
	}
	for i := range slots {
		if slots[i].Kind == KindOther || slots[i].Kind == KindParen {
			slots[i].Kind = KindTarget
			return
		}
	}
}

func incKey(no string) string { return strings.ToUpper(strings.TrimSpace(no)) }

// buildRow 는 번호 하나의 내용과 제안을 만든다. 날짜와 중복 표시는 부르는 쪽이 채운다.
func (s *Server) buildRow(m *Matcher, refs []RefRow, no string, hr *hostCfg) gridRow {
	row := gridRow{Suggestion: Suggestion{Row: -1}, Candidates: []Candidate{}, slotReply: slotReply{Parts: []string{}, Slots: []Slot{}, Values: []string{}}}
	it, ok := s.pool.Get(no)
	if !ok {
		row.Time, row.TimeFrom = chooseTime(nil, nil)
		return row
	}
	row.Found, row.User, row.Dept, row.Detail = true, it.User, it.Dept, it.Detail
	row.Infra, row.InfraWhy = hr.infraGuess(hr.knownHosts(it.Detail))
	a := s.analyze(m, it.Detail)
	row.Suggestion, row.Candidates = a.Suggestion, append(row.Candidates, a.Candidates...)
	if n := row.Suggestion.Row; n >= 0 {
		row.Ref = &refs[n]
		row.slotReply = fillSlots(it.Detail, refs[n].Template, hr)
	}
	row.Time, row.TimeFrom = m.timeFor(row.Ref)
	return row
}

// handleRows 는 "날짜 번호" 목록을 행으로 만든다. 순서와 중복은 목록 그대로다.
func (s *Server) handleRows(w http.ResponseWriter, r *http.Request) {
	var req struct{ Text string }
	if !readBody(w, r, &req) {
		return
	}
	targets, warnings := ParseTargets(req.Text, time.Now())
	if len(targets) > maxRows {
		fail(w, http.StatusBadRequest, fmt.Sprintf("목록이 너무 깁니다(최대 %d줄). 나누어 만드세요", maxRows))
		return
	}
	count := map[string]int{}
	var numbers []string // 서로 다른 번호. 같은 번호는 한 번만 계산한다
	for _, t := range targets {
		k := incKey(t.No)
		if count[k]++; count[k] == 1 {
			numbers = append(numbers, t.No)
		}
	}
	ix, ok := s.index(r.Context())
	if !ok {
		return // 기다리는 동안 화면이 요청을 거두었다
	}
	built := make([]gridRow, len(numbers))
	hr := s.hostCfg()
	if !eachParallel(len(numbers), func(i int) { built[i] = s.buildRow(ix.m, ix.m.refs, numbers[i], hr) }) {
		fail(w, http.StatusInternalServerError, internalError)
		return
	}
	byNo, missing := map[string]gridRow{}, []string{}
	for i, no := range numbers {
		byNo[incKey(no)] = built[i]
		if !built[i].Found {
			missing = append(missing, no)
		}
	}
	rows := make([]gridRow, len(targets))
	for i, t := range targets {
		k := incKey(t.No)
		rows[i] = byNo[k]
		rows[i].Date, rows[i].No, rows[i].Line, rows[i].DupPast, rows[i].DupList = t.Date, t.No, t.Line, ix.used(t.No), count[k] > 1
	}
	reply(w, http.StatusOK, map[string]any{"rows": rows, "warnings": append([]string{}, warnings...), "missing": missing})
}

// handleIncident 는 번호에 해당하는 첨부 인시던트의 상세 내용을 준다. 붙여넣은 행의 오른쪽 상세 칸에 쓴다.
func (s *Server) handleIncident(w http.ResponseWriter, r *http.Request) {
	var req struct{ Nos []string }
	if !readBody(w, r, &req) {
		return
	}
	details := map[string]string{}
	for _, no := range req.Nos[:min(len(req.Nos), maxRows)] {
		if it, ok := s.pool.Get(no); ok {
			details[incKey(no)] = it.Detail
		}
	}
	reply(w, http.StatusOK, map[string]any{"details": details})
}

// handleSlots 는 양식의 자리를 채운다. ref 를 함께 보내면 그 기준표 행의 처리시간도 준다.
// 사용자가 다른 기준표 행을 고르면 화면이 이 길로 처리시간을 다시 얻는다. ref 의 time 은 믿지 않고 저장된 기준표에서 찾는다.
func (s *Server) handleSlots(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Detail, Template string
		Ref              *RefRow
	}
	if !readBody(w, r, &req) {
		return
	}
	out := struct {
		slotReply
		Time     string `json:"time"`
		TimeFrom string `json:"timeFrom"`
	}{slotReply: fillSlots(req.Detail, req.Template, s.hostCfg())}
	if req.Ref == nil {
		out.Time, out.TimeFrom = chooseTime(nil, nil)
		reply(w, http.StatusOK, out)
		return
	}
	ix, ok := s.index(r.Context()) // 과거 시간까지 볼 수 있게 색인을 기다린다
	if !ok {
		return // 기다리는 동안 화면이 요청을 거두었다
	}
	var ref *RefRow
	if i := slices.IndexFunc(ix.m.refs, func(x RefRow) bool { return x.Key() == req.Ref.Key() }); i >= 0 {
		ref = &ix.m.refs[i]
	}
	out.Time, out.TimeFrom = ix.m.timeFor(ref)
	reply(w, http.StatusOK, out)
}

// ---------- 초안 ----------

// handleDraftLoad 는 저장된 초안을 주고, 첨부에 없는 인시던트를 되살린다. 초안이 없으면 null 이다.
func (s *Server) handleDraftLoad(w http.ResponseWriter, _ *http.Request) {
	data, err := s.draft.Load()
	if err != nil {
		fail(w, http.StatusInternalServerError, "저장된 수정 내용을 읽지 못했습니다. 잠시 뒤 다시 시도하세요")
		return
	}
	if data != nil {
		s.csvMu.Lock()
		defer s.csvMu.Unlock()
		var lost []CSVItem
		for _, it := range data.Items {
			if _, ok := s.pool.Get(it.No); !ok {
				lost = append(lost, it)
			}
		}
		if len(lost) > 0 {
			s.pool.Add(resumeName, lost)
		}
		data.Items = append([]CSVItem{}, data.Items...)
	}
	reply(w, http.StatusOK, data)
}

func (s *Server) handleDraftSave(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Text string
		Rows json.RawMessage
		Rev  int64
	}
	if !readBody(w, r, &req) {
		return
	}
	data := DraftData{Text: req.Text, Items: []CSVItem{}, Rows: req.Rows}
	targets, _ := ParseTargets(req.Text, time.Now())
	seen := map[string]bool{}
	var raw []struct {
		Raw bool
		No  string
	}
	if json.Unmarshal(req.Rows, &raw) == nil { // 붙여넣은 행의 번호도 다시 켰을 때 상세 내용이 나오게 담는다
		for _, x := range raw {
			if x.Raw {
				targets = append(targets, Target{No: x.No})
			}
		}
	}
	for _, t := range targets {
		if it, ok := s.pool.Get(t.No); ok && !seen[incKey(t.No)] {
			seen[incKey(t.No)] = true
			data.Items = append(data.Items, it)
		}
	}
	rev, err := s.draft.Save(req.Rev, data)
	replyRev(w, rev, err, "수정한 내용을 저장하지 못했습니다. 프로그램 폴더에 쓸 수 있는지 확인하세요")
}

// handleDraftClear 는 초안을 지운다. rev 가 없으면 이 프로그램이 마지막으로 읽거나 쓴 번호로 확인한다.
func (s *Server) handleDraftClear(w http.ResponseWriter, r *http.Request) {
	var req struct{ Rev *int64 }
	if !readBody(w, r, &req) {
		return
	}
	rev := s.draft.Last()
	if req.Rev != nil {
		rev = *req.Rev
	}
	rev, err := s.draft.Clear(rev)
	replyRev(w, rev, err, "저장된 수정 내용을 지우지 못했습니다. 잠시 뒤 다시 시도하세요")
}

// replyRev 는 초안의 새 번호나 오류를 보낸다. 오류의 원문에는 폴더 경로가 있어 msg 로 바꾼다.
func replyRev(w http.ResponseWriter, rev int64, err error, msg string) {
	switch {
	case errors.Is(err, errDraftTaken):
		fail(w, http.StatusConflict, err.Error())
	case err != nil:
		fail(w, http.StatusInternalServerError, msg)
	default:
		reply(w, http.StatusOK, map[string]int64{"rev": rev})
	}
}

// ---------- 3 엑셀 만들기 ----------

// genRow 는 화면에서 확인한 한 행이다. Text 는 사용자가 고친 그대로 쓴다.
type genRow struct {
	Date   string  `json:"date"`
	No     string  `json:"no"`
	Infra  string  `json:"infra"` // 인프라구분. 비우면 OO
	User   string  `json:"user"`
	Dept   string  `json:"dept"`
	Detail string  `json:"detail"` // K열 상세 내용. 엑셀에 쓰지 않고 학습에만 쓴다
	Gubun  string  `json:"gubun"`  // 구분만 고른 경우
	Ref    *RefRow `json:"ref"`    // 고른 기준표 행
	Text   string  `json:"text"`   // 작업내용
	Unsure bool    `json:"unsure"`
	// Time 은 화면이 보인 처리시간이다. "" 는 비움, "30" 은 분, "=" 로 시작하면 함수다. 필드가 없으면(옛 화면) 서버가 정한다.
	Time *string `json:"time"`
	// TimeFrom 은 그 시간의 출처다. ref, common, past 는 기준표·공통 함수(예전 초안에만 남음)·과거 추정이고, 빈 글은 사용자가 직접 넣은 것이다.
	TimeFrom string `json:"timeFrom"`
	// Manual 은 인시던트가 아닌 업무로 직접 더한 행이다. 번호가 비면 - 로 쓴다.
	Manual bool `json:"manual"`
	// Raw 는 결과 9열을 붙여넣거나 첨부해 만든 행이다. 빈 칸을 채우지 않고 받은 글을 그대로 쓴다. Sub 는 그 행의 세부내용이다.
	Raw bool   `json:"raw"`
	Sub string `json:"sub"`

	minutes int // 사용자가 확인한 분. 0 이면 없음
}

// outRow 는 엑셀에 쓸 행을 만든다. 모든 칸은 한 줄이다.
func (g genRow) outRow() OutRow {
	o := OutRow{Date: oneLine(g.Date), Infra: oneLine(g.Infra), Gubun: oneLine(g.Gubun), Work: oneLine(g.Text),
		User: oneLine(g.User), Dept: oneLine(g.Dept), No: oneLine(g.No), Manual: g.Manual}
	if g.Raw {
		o = OutRow{Date: g.Date, Infra: g.Infra, Gubun: g.Gubun, Detail: g.Sub, Work: g.Text, User: g.User, Dept: g.Dept, No: g.No,
			Manual: true, Raw: true, Unsure: g.Unsure && g.Ref != nil}
		if g.Time != nil {
			o.Time = strings.TrimSpace(*g.Time)
		}
		return o
	}
	if g.Manual && o.No == "" {
		o.No = "-" // 인시던트 번호가 없는 업무. 확인 필요로 칠하지 않는다
	}
	if g.Time != nil {
		o.Time = strings.TrimSpace(*g.Time)
	}
	if g.Ref != nil {
		o.Gubun, o.Detail, o.Unsure = g.Ref.Gubun, g.Ref.Detail, g.Unsure
	}
	return o
}

func (o OutRow) tooLong() bool {
	for _, v := range []string{o.Date, o.Infra, o.Gubun, o.Detail, o.Work, o.User, o.Dept, o.No} {
		if utf8.RuneCountInString(v) > maxCellRunes {
			return true
		}
	}
	return false
}

// learn 은 사용자가 확인한 선택을 학습 자료로 만든다. 인시던트 원문이 아니라 정규화한 한 줄만 담는다.
// 섞인 인시던트에서는 사용자가 고른 행을 받쳐 주는 줄을 담는다.
func (s *Server) learn(ctx context.Context, rows []genRow) (out []Learned, ok bool) {
	var sure []genRow
	for _, g := range rows {
		if g.Raw { // 목록 파일이 붙어 있으면 인시던트 원문으로 배운다
			if it, found := s.pool.Get(g.No); found && strings.TrimSpace(it.Detail) != "" {
				g.Detail = it.Detail
			}
		}
		if g.Manual && strings.TrimSpace(g.Detail) == "" {
			g.Detail = g.Text // 직접 더한 업무는 쓴 작업내용으로 배운다
		}
		if g.Ref != nil && !g.Unsure && strings.TrimSpace(g.Detail) != "" {
			sure = append(sure, g)
		}
	}
	if len(sure) == 0 {
		return nil, true
	}
	ix, ok := s.index(ctx)
	if !ok {
		return nil, false
	}
	segs := make([]string, len(sure))
	ok = eachParallel(len(sure), func(i int) { segs[i] = ix.m.workFor(s.analyze(ix.m, sure[i].Detail), *sure[i].Ref) })
	hr := s.hostCfg()
	for i := range segs {
		segs[i] = strings.Join(strings.Fields(hr.blankHosts(segs[i])), " ")
	}
	for i, g := range sure {
		if segs[i] == "" {
			continue
		}
		if rs := []rune(segs[i]); len(rs) > maxLearnRunes {
			segs[i] = string(rs[:maxLearnRunes])
		}
		out = append(out, Learned{Work: segs[i], Gubun: g.Ref.Gubun, Detail: g.Ref.Detail, Template: g.Ref.Template, Minutes: g.minutes})
	}
	return out, ok
}

func (s *Server) handleGenerate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Rows []genRow
		Rev  int64
	}
	if !readBody(w, r, &req) {
		return
	}
	if len(req.Rows) == 0 {
		fail(w, http.StatusBadRequest, "엑셀로 만들 행이 없습니다. 날짜와 인시던트번호 목록을 먼저 넣으세요")
		return
	}
	if !s.begin(w) {
		return
	}
	defer s.busy.Store(false)

	d := s.st.Snapshot()
	cfg := d.Cfg()
	var ix *index // 처리시간을 보내지 않은 행(옛 화면)이 있을 때만 쓴다
	var out []OutRow
	for i, g := range req.Rows {
		// 화면이 보낸 ref 에는 처리시간이 없거나 옛것일 수 있어 구분·세부내용·양식으로 찾고, 저장된 기준표 행으로 바꿔 쓴다.
		if g.Ref != nil {
			at := slices.IndexFunc(d.Refs, func(x RefRow) bool { return x.Key() == g.Ref.Key() })
			if at < 0 {
				fail(w, http.StatusBadRequest, fmt.Sprintf("%d번째 행에서 고른 구분과 세부내용이 지금 기준표에 없습니다. 다시 고르세요", i+1))
				return
			}
			g.Ref = &d.Refs[at]
		}
		if !slices.Contains([]string{"", "ref", "common", "past", "times"}, g.TimeFrom) {
			fail(w, http.StatusBadRequest, fmt.Sprintf("%d번째 행의 처리시간 출처가 올바르지 않습니다. 화면을 새로 고친 뒤 다시 만드세요", i+1))
			return
		}
		if g.Time != nil {
			t, err := NormalizeTime(*g.Time)
			if err != nil {
				fail(w, http.StatusBadRequest, fmt.Sprintf("%d번째 행의 처리시간을 쓸 수 없습니다. %s", i+1, err.Error()))
				return
			}
			g.Time = &t
			if n, ok := ParseMinutes(t); ok && g.TimeFrom == "" {
				req.Rows[i].minutes = n // 사용자가 직접 확인한 분은 학습한다. 기준표·공통 함수·과거 추정은 배우지 않는다
			}
		} else {
			if ix == nil {
				var ok bool
				if ix, ok = s.index(r.Context()); !ok {
					return
				}
			}
			t, _ := ix.m.timeFor(g.Ref)
			g.Time = &t
		}
		o := g.outRow()
		if o.tooLong() {
			fail(w, http.StatusBadRequest, fmt.Sprintf("%d번째 행의 글이 너무 깁니다(한 칸에 최대 %d자). 줄인 뒤 다시 만드세요", i+1, maxCellRunes))
			return
		}
		out = append(out, o)
	}
	learned, ok := s.learn(r.Context(), req.Rows)
	if !ok {
		fail(w, http.StatusInternalServerError, internalError)
		return
	}

	rep, err := s.xl.WriteResult(d.HistPath, s.outDir, out, WriteOptions{Target: cfg.Target, Ref: d.RefSheet}, time.Now())
	if err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	path := rep.Path
	s.mu.Lock()
	s.lastOut = path
	s.mu.Unlock()

	// 처리시간 함수나 통계를 쓰지 못한 일은 warnings 로 따로 주고, 옛 화면이 보도록 warning 글에도 넣는다.
	warnings := append([]string{}, rep.Warnings...)
	res := map[string]any{"name": filepath.Base(path), "path": path, "learned": len(learned), "warnings": append([]string{}, rep.Warnings...)}
	err = s.st.Update(func(d *Data) {
		d.Learned = append(d.Learned, learned...)
		known := map[string]bool{}
		for _, no := range d.Known {
			known[incKey(no)] = true
		}
		for _, o := range out {
			if k := incKey(o.No); k != "" && k != "-" && (!o.Manual || o.Raw) && !known[k] { // 직접 더한 업무의 번호는 인시던트가 아니다
				known[k] = true
				d.Known = append(d.Known, strings.TrimSpace(o.No))
			}
		}
	})
	if err != nil {
		res["learned"] = 0
		warnings = append(warnings, "엑셀 파일은 만들었지만 선택한 내용을 기억하지 못했습니다. 프로그램 폴더에 쓸 수 있는지 확인하세요")
	}
	rev, err := s.draft.Finish(req.Rev)
	if err != nil {
		warnings = append(warnings, "엑셀 파일은 만들었지만 저장된 수정 내용을 지우지 못했습니다. 다음에 열면 이번 내용이 다시 보일 수 있습니다")
	}
	res["rev"] = rev // 화면이 다음 저장에 쓸 번호
	if len(warnings) > 0 {
		res["warning"] = strings.Join(warnings, "\n")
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
