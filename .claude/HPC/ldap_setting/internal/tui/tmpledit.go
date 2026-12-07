package tui

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"ldap-automation/internal/config"
	"ldap-automation/internal/render"
)

// EditorFn 은 편집기로 file 을 열고 닫을 때까지 기다립니다. 시험에서 바꿔 끼웁니다.
type EditorFn func(file string) error

// TemplateEdit 은 미리보기에서 e 키로 공통 양식을 고치는 데 필요한 연결입니다.
type TemplateEdit struct {
	ConfigPath string                         // 설정 파일(-config). 비어 있으면 양식 편집을 쓰지 않습니다
	Reload     func() (*config.Config, error) // 저장한 뒤 설정을 다시 읽습니다. nil 이면 ConfigPath 를 읽습니다
	Editor     EditorFn                       // nil 이면 DefaultEditor
	Now        func() time.Time               // nil 이면 time.Now
}

// editMode 는 양식 편집 중 화면을 대신하는 확인 창입니다.
type editMode int

const (
	edNone   editMode = iota
	edInfra           // 인프라 전용 양식이 우선한다는 경고
	edResume          // 이전 편집본이 남아 있음
	edAfter           // 편집기를 닫은 뒤: 바뀐 줄을 보고 저장 여부를 고름
	edBad             // 양식 검사 오류 또는 저장 실패
)

type editState struct {
	TemplateEdit
	mode editMode
	run  bool // 편집기를 띄워야 함(Update 가 ActEdit 로 알립니다)

	path      string // 고친 파일의 논리 경로
	file      string // 편집본 파일
	orig      string // 편집을 시작할 때의 양식(diff 의 기준)
	fromBase  string // 공통 양식이 없어 시작점으로 쓴 내용의 출처(없으면 공통 양식)
	body      string // 편집기를 닫고 읽은 내용
	dedicated bool   // 지금 보는 인프라는 전용 양식이 우선
	problems  []config.BodyProblem
	fail      string // 저장 실패 같은 오류 문구
	scroll    int

	copies map[string]bool // 편집본 파일 이름(화면 진입, 편집기 종료, 저장 때 다시 읽음). nil 이면 아직 안 읽음
}

func (e *editState) enabled() bool { return e.ConfigPath != "" }

// SetTemplateEdit 은 미리보기에서 e 키로 공통 양식을 고칠 수 있게 연결합니다.
func (m *Model) SetTemplateEdit(t TemplateEdit) { m.ed = editState{TemplateEdit: t} }

// editDir 는 편집본을 두는 폴더(<설정 파일 폴더>/work/template_edit)입니다.
func (m *Model) editDir() string {
	dir := m.pv.confDir
	if dir == "" {
		dir = filepath.Dir(m.ed.ConfigPath)
	}
	return filepath.Join(dir, "work", "template_edit")
}

// editFile 은 논리 경로의 편집본 위치입니다(/ 를 _ 로 바꾼 이름).
func (m *Model) editFile(path string) string {
	return filepath.Join(m.editDir(), strings.ReplaceAll(path, "/", "_")+".edit")
}

// hasEditCopy 는 그 파일에 남은 편집본이 있는지 봅니다. 그릴 때마다 파일을 보지 않도록 편집본 폴더는
// 화면에 들어올 때와 편집본이 바뀔 수 있을 때(편집기 종료, 저장, 원래대로)만 다시 읽습니다.
func (m *Model) hasEditCopy(path string) bool {
	if !m.ed.enabled() {
		return false
	}
	if m.ed.copies == nil {
		m.ed.copies = map[string]bool{}
		if ents, err := os.ReadDir(m.editDir()); err == nil {
			for _, e := range ents {
				if e.Type().IsRegular() {
					m.ed.copies[e.Name()] = true
				}
			}
		}
	}
	return m.ed.copies[filepath.Base(m.editFile(path))]
}

// editCopiesChanged 는 편집본이 생기거나 지워졌을 수 있을 때 부릅니다(다음에 그릴 때 폴더를 다시 읽음).
func (m *Model) editCopiesChanged() {
	m.ed.copies = nil
	m.pv.gen++
}

// editSeed 는 편집을 시작할 내용과 출처 설명입니다. 공통 양식 > 표준본 > 도구가 바꾸는 줄 순서입니다.
func (m *Model) editSeed(path string) (body, from string) {
	if t, ok := m.cfg.CommonTemplate(path); ok {
		return t.Body, ""
	}
	if b, ok := m.previewBase().Get(path); ok {
		return b, "공통 양식이 아직 없어 표준본 내용으로 시작합니다. 저장하면 새 공통 양식이 만들어집니다."
	}
	return render.ChangedTemplate(path), "공통 양식도 표준본도 없어 도구가 바꾸는 줄로 시작합니다. 저장하면 새 공통 양식이 만들어집니다."
}

// beginEdit 는 미리보기에서 파일을 고르고 e 를 눌렀을 때 시작합니다.
func (m *Model) beginEdit(pf render.PreviewFile) {
	e := &m.ed
	if pf.Source == render.SourceSkipped {
		m.msg = "CCC 는 " + pf.Path + " 를 쓰지 않으므로 양식을 고칠 수 없습니다"
		return
	}
	*e = editState{TemplateEdit: e.TemplateEdit, path: pf.Path, file: m.editFile(pf.Path), dedicated: pf.Source == render.SourceInfraTemplate}
	e.orig, e.fromBase = m.editSeed(pf.Path)
	switch {
	case e.dedicated:
		e.mode = edInfra
	case m.hasEditCopy(pf.Path):
		e.mode = edResume
	default:
		m.startEdit(false)
	}
}

// startEdit 는 편집본을 준비하고 편집기를 띄우도록 알립니다. resume 이면 남은 편집본을 그대로 씁니다.
func (m *Model) startEdit(resume bool) {
	e := &m.ed
	if !resume {
		err := writeEditCopy(e.file, e.orig)
		m.editCopiesChanged()
		if err != nil {
			e.mode, e.fail = edBad, "편집본을 만들지 못했습니다: "+err.Error()
			return
		}
	}
	e.mode, e.run = edNone, true
}

// writeEditCopy 는 폴더 0700, 파일 0600 으로 편집본을 씁니다.
func writeEditCopy(file, body string) error {
	dir := filepath.Dir(file)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		return err
	}
	return os.Chmod(file, 0o600)
}

// RunEditor 는 Update 가 ActEdit 를 돌려준 뒤 Run 이 터미널을 편집기에 넘기고 부릅니다.
// 편집기를 실행하고, 돌아온 내용을 검사해 다음 확인 창을 정합니다.
func (m *Model) RunEditor() {
	e := &m.ed
	if !e.run {
		return
	}
	e.run = false
	fn := e.Editor
	if fn == nil {
		fn = DefaultEditor
	}
	if err := fn(e.file); err != nil {
		e.mode, e.problems, e.fail = edBad, nil, "편집기를 실행하지 못했습니다: "+err.Error()
		return
	}
	m.afterEditor()
}

func (m *Model) afterEditor() {
	e := &m.ed
	m.editCopiesChanged()
	data, err := os.ReadFile(e.file)
	if err != nil {
		e.mode, e.problems, e.fail = edBad, nil, "편집본을 읽지 못했습니다: "+err.Error()
		return
	}
	body := strings.ReplaceAll(string(data), "\r\n", "\n")
	if body != "" && !strings.HasSuffix(body, "\n") {
		body += "\n"
	}
	e.body, e.scroll, e.fail = body, 0, ""
	if body == e.orig {
		_ = os.Remove(e.file)
		e.mode = edNone
		m.msg = "바뀐 내용 없음"
		return
	}
	e.problems = config.CheckTemplateBody(e.path, body)
	if len(e.problems) > 0 {
		e.mode = edBad
		return
	}
	e.mode = edAfter
}

// updateEdit 는 양식 편집 중 확인 창의 키를 처리합니다.
func (m *Model) updateEdit(ev Event, key string) Action {
	e := &m.ed
	esc := ev.Key == KeyEsc || ev.Key == KeyCtrlC
	switch e.mode {
	case edInfra:
		switch {
		case key == "y":
			if m.hasEditCopy(e.path) {
				e.mode = edResume
			} else {
				m.startEdit(false)
			}
		case key == "n" || esc:
			e.mode = edNone
		default:
			m.msg = "y(계속) 또는 n(취소)을 누르십시오"
		}
	case edResume:
		switch {
		case key == "y":
			m.startEdit(true)
		case key == "n":
			m.startEdit(false)
		case esc:
			e.mode = edNone
		default:
			m.msg = "y(이어서) 또는 n(버리고 새로)을 누르십시오"
		}
	case edAfter, edBad:
		m.updateEditAfter(ev, key, esc)
	}
	return ActNone
}

func (m *Model) updateEditAfter(ev Event, key string, esc bool) {
	e := &m.ed
	switch {
	case key == "e":
		e.mode, e.run = edNone, true
	case key == "r":
		_ = os.Remove(e.file)
		m.editCopiesChanged()
		e.mode = edNone
		m.msg = "편집본을 지우고 원래대로 두었습니다"
	case esc:
		e.mode = edNone
		m.msg = "편집본을 남겨 두었습니다. 같은 파일에서 e 를 누르면 이어서 편집할 수 있습니다"
	case key == "y" && e.mode == edAfter:
		m.saveEdit()
	case e.mode == edAfter && ev.Key == KeyUp:
		e.scroll--
	case e.mode == edAfter && ev.Key == KeyDown:
		e.scroll++
	case e.mode == edAfter && ev.Key == KeyPgUp:
		e.scroll -= 10
	case e.mode == edAfter && ev.Key == KeyPgDn:
		e.scroll += 10
	default:
		if e.mode == edBad {
			m.msg = "e(다시 편집), r(원래대로) 또는 Esc(나중에)를 누르십시오"
		} else {
			m.msg = "y(저장), e(다시 편집), r(원래대로) 또는 Esc(나중에)를 누르십시오"
		}
	}
}

// saveEdit 는 설정 파일의 공통 양식을 바꾸고 설정을 다시 읽습니다.
func (m *Model) saveEdit() {
	e := &m.ed
	now := time.Now
	if e.Now != nil {
		now = e.Now
	}
	bak, err := config.SaveCommonTemplate(e.ConfigPath, e.path, e.body, now())
	if err != nil {
		e.mode, e.problems, e.fail = edBad, nil, "저장하지 못했습니다: "+config.ErrorText(err)
		return
	}
	_ = os.Remove(e.file)
	m.editCopiesChanged()
	e.mode = edNone
	m.msg = "공통 양식을 저장했습니다 (설정 파일 백업: " + bak + ")"
	reload := e.Reload
	if reload == nil {
		reload = func() (*config.Config, error) { return config.Load(e.ConfigPath) }
	}
	cfg, err := reload()
	if err != nil {
		m.msg += ". 다만 설정을 다시 읽지 못했습니다: " + config.ErrorText(err)
		return
	}
	m.cfg = cfg
	m.pv.key, m.pv.cache = "", nil // 미리보기를 새 양식으로 다시 만듭니다
}

// applyScope 는 저장하면 공통 양식이 적용되는 인프라 수와 전용 양식이 있어 빠지는 인프라입니다.
func (m *Model) applyScope() (n int, excluded []string) {
	e := &m.ed
	noCCC := e.path == "/etc/auto.appl" // CCC 는 auto.appl 을 쓰지 않으므로(백업 후 제거) 적용 대상이 아닙니다
	for _, name := range m.cfg.DedicatedInfras(e.path) {
		if !noCCC || !m.cfg.Infras[name].IsCCC() {
			excluded = append(excluded, name)
		}
	}
	for _, in := range m.cfg.Infras {
		if !noCCC || !in.IsCCC() {
			n++
		}
	}
	n -= len(excluded)
	if m.kind == KindFull || (m.kind == KindCCC && !noCCC) {
		name := m.previewName()
		if _, saved := m.cfg.Infras[name]; !saved && !e.dedicated {
			n++ // 지금 입력 중인 새 인프라
		}
	}
	sort.Strings(excluded)
	return n, excluded
}

// scopeWarning 은 저장하면 어디에 적용되는지 알리는 문구입니다.
func (m *Model) scopeWarning() string {
	n, excl := m.applyScope()
	s := fmt.Sprintf("이 양식은 인프라 %d개 모두에 적용됩니다", n)
	if len(excl) > 0 {
		s += " (전용 양식이 있는 인프라 제외: " + strings.Join(excl, ", ") + ")"
	} else {
		s += " (전용 양식이 있는 인프라 제외: 없음)"
	}
	s += ". 저장하면 설정 파일(" + m.ed.ConfigPath + ")의 공통 양식이 바뀝니다."
	if m.kind == KindOnce {
		s += " 이번만 사용(일회성) 중이어도 저장하면 설정 파일의 공통 양식이 바뀝니다."
	}
	return s
}

type diffOp struct {
	op   byte // '+' 추가, '-' 삭제, '=' 같음(diffAll 만)
	text string
}

// diffLines 는 a 에서 b 로 바뀐 줄만 순서대로 돌려줍니다(최장 공통 부분 수열 기준).
func diffLines(a, b []string) []diffOp {
	var out []diffOp
	for _, d := range diffAll(a, b) {
		if d.op != '=' {
			out = append(out, d)
		}
	}
	return out
}

// diffAll 은 diffLines 와 같지만 같은 줄('=')도 순서대로 넣습니다(바뀐 줄을 짝지을 때 씁니다).
func diffAll(a, b []string) []diffOp {
	n, k := len(a), len(b)
	lcs := make([][]int, n+1)
	for i := range lcs {
		lcs[i] = make([]int, k+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := k - 1; j >= 0; j-- {
			if a[i] == b[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else if lcs[i+1][j] >= lcs[i][j+1] {
				lcs[i][j] = lcs[i+1][j]
			} else {
				lcs[i][j] = lcs[i][j+1]
			}
		}
	}
	var out []diffOp
	i, j := 0, 0
	for i < n || j < k {
		switch {
		case i < n && j < k && a[i] == b[j]:
			out = append(out, diffOp{'=', a[i]})
			i++
			j++
		case i < n && (j == k || lcs[i+1][j] >= lcs[i][j+1]):
			out = append(out, diffOp{'-', a[i]})
			i++
		default:
			out = append(out, diffOp{'+', b[j]})
			j++
		}
	}
	return out
}

func splitBody(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}

// maskSecretLine 은 비밀번호 키 뒤에 변수가 아닌 글자가 있는 줄의 그 부분을 가립니다.
func maskSecretLine(l string) string {
	end := config.SecretKeyEnd(l)
	if end == 0 {
		return l
	}
	rest := config.TemplateVarRe.ReplaceAllString(l[end:], "")
	if strings.Trim(rest, " \t=:\"'<>/") == "" {
		return l
	}
	return l[:end] + " " + render.MaskedSecret
}

// viewEdit 는 양식 편집 중 확인 창 화면입니다.
func (m *Model) viewEdit() Frame {
	e := &m.ed
	var f Frame
	f.add(Title, "공통 양식 편집: "+e.path)
	w := m.w
	var keys []string
	switch e.mode {
	case edInfra:
		f.addWrap(Notice, "이 인프라는 전용 양식이 우선합니다. 공통 양식을 고쳐도 이 인프라에는 반영되지 않습니다.", "", w)
		f.addWrap(Plain, m.scopeWarning(), "", w)
		f.add(Focus, "계속 고칠까요?")
		keys = []string{"y 계속", "n 취소"}
	case edResume:
		f.add(Notice, "이전 편집본이 남아 있습니다. 이어서 편집할까요? [y 이어서 / n 버리고 새로]")
		f.addWrap(Dim, e.file, "    ", w)
		keys = []string{"y 이어서", "n 버리고 새로", "Esc 취소"}
	case edBad:
		if e.fail != "" {
			f.addWrap(Error, "[오류] "+e.fail, "       ", w)
		} else {
			f.add(Error, "[오류] 양식에 문제가 있어 저장할 수 없습니다")
		}
		for _, p := range e.problems {
			f.addWrap(Error, fmt.Sprintf("  %d번째 줄: %s", p.Line, p.Msg), "      ", w)
		}
		keys = []string{"e 다시 편집", "r 원래대로(편집본 삭제)", "Esc 나중에(편집본 남김)"}
	case edAfter:
		f.addWrap(Notice, m.scopeWarning(), "", w)
		if e.dedicated {
			f.addWrap(Notice, "이 인프라는 전용 양식이 우선하므로 이 인프라의 미리보기는 바뀌지 않습니다.", "", w)
		}
		if e.fromBase != "" {
			f.addWrap(Dim, e.fromBase, "", w)
		}
		keys = []string{"y 저장", "e 다시 편집", "r 원래대로(편집본 삭제)", "Esc 나중에(편집본 남김)", "위/아래 내용 보기"}
		var diff []Line
		for _, d := range diffLines(splitBody(e.orig), splitBody(e.body)) {
			text := d.text
			if m.pv.mask {
				text = maskSecretLine(text)
			}
			st := Add
			if d.op == '-' {
				st = Del
			}
			diff = append(diff, Line{Text: string(d.op) + " " + text, Style: st})
		}
		foot := m.foot(keys...)
		f.add(Plain, rule(fmt.Sprintf("바뀐 줄 (+ 추가 / - 삭제) %d줄", len(diff)), w))
		room := m.h - len(f.Lines) - len(foot)
		if max := len(diff) - room; e.scroll > max {
			e.scroll = max
		}
		if e.scroll < 0 {
			e.scroll = 0
		}
		end := e.scroll + room
		if end > len(diff) {
			end = len(diff)
		}
		f.Lines = append(f.Lines, diff[e.scroll:end]...)
		m.finish(&f, foot)
		return f
	}
	m.finish(&f, m.foot(keys...))
	return f
}

// DefaultEditor 는 $EDITOR(없으면 vim, 없으면 vi)로 file 을 열고 닫을 때까지 기다립니다.
func DefaultEditor(file string) error {
	argv, err := editorCommand(os.Getenv("EDITOR"), exec.LookPath)
	if err != nil {
		return err
	}
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer tty.Close()
	cmd := exec.Command(argv[0], append(argv[1:], file)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = tty, tty, tty
	return cmd.Run()
}

// editorCommand 는 실행할 편집기 명령(인자 포함)을 정합니다. env 가 비어 있으면 vim, vi 순서로 찾습니다.
func editorCommand(env string, lookPath func(string) (string, error)) ([]string, error) {
	if f := strings.Fields(env); len(f) > 0 {
		return f, nil
	}
	for _, name := range []string{"vim", "vi"} {
		if p, err := lookPath(name); err == nil {
			return []string{p}, nil
		}
	}
	return nil, errors.New("편집기를 찾을 수 없습니다 (EDITOR 환경변수를 정하거나 vim 을 설치하십시오)")
}
