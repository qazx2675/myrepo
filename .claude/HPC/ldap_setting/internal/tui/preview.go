package tui

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"ldap-automation/internal/config"
	"ldap-automation/internal/render"
)

// previewFn 은 render.Preview 와 같은 모양입니다. 시험에서 바꿔 끼웁니다.
type previewFn func(cfg *config.Config, infraName, site string, base *config.Base, mask bool) ([]render.PreviewFile, error)

type pvResult struct {
	files []render.PreviewFile
	err   string
}

// previewState 는 '설정 파일 미리보기' 영역의 상태입니다. 계산 결과는 입력(Draft, 사이트)이 같으면 다시 계산하지 않습니다.
type previewState struct {
	confDir string // 표준본이 있는 설정 파일 폴더. 비어 있으면 표준본 없음으로 봅니다
	mask    bool   // true 면 bindpw 를 가립니다
	infra   string // 저장된 인프라만 보는 화면(KindPreview)에서 볼 인프라
	fn      previewFn
	edit    func(path string) // 파일을 고르고 e 를 눌렀을 때 부를 함수(다음 단계에서 연결)

	base    *config.Base
	baseMsg string
	loaded  bool // 이번 화면 진입에서 표준본을 읽었는지

	site   int
	cursor int
	open   string // 펼친 파일의 논리 경로(한 번에 하나만). 비어 있으면 모두 접힘

	gen   int    // 초안, 설정, 표준본이 바뀔 수 있을 때마다 올립니다(최종 확인 줄의 캐시를 버림)
	key   string // 캐시가 가리키는 입력
	cache map[string]pvResult

	wrapKey   string // 펼친 파일 내용을 폭에 맞춰 나눈 결과(사이트, 파일, 폭이 같으면 다시 나누지 않음)
	wrapLines []Line

	curSites []string // 마지막으로 그린 사이트와 파일
	curFiles []render.PreviewFile
	selRow   int // 고른 파일 줄의 위치(미리보기 영역 안)
	selEnd   int // 고른 파일 줄(펼쳤으면 내용까지)의 다음 줄 위치
}

// pvInput 은 Preview 에 넘길 설정, 인프라 이름, 사이트 목록과 캐시 열쇠입니다. 초안이 바뀔 때만 다시 만듭니다.
type pvInput struct {
	cfg   *config.Config
	name  string
	sites []string
	key   string
}

// reset 은 화면에 들어올 때 표준본을 다시 읽고 계산을 새로 하도록 비웁니다.
func (p *previewState) reset() {
	p.loaded, p.key, p.cache = false, "", nil
	p.gen++
}

// follow 는 펼친 채로 위/아래로 파일을 옮기면 옮겨 간 파일을 펼치고 이전 파일은 접습니다.
func (p *previewState) follow() {
	if p.open != "" {
		p.open = p.curFiles[p.cursor].Path
	}
}

// SetPreview 는 미리보기가 읽을 설정 파일 폴더와 bindpw 가림 여부를 정합니다.
func (m *Model) SetPreview(confDir string, mask bool) {
	m.pv.confDir, m.pv.mask = confDir, mask
	m.pv.reset()
	m.ed.copies = nil
}

// SetEditHook 은 미리보기에서 파일을 고르고 e 를 눌렀을 때 부를 함수를 정합니다(논리 경로를 넘깁니다).
func (m *Model) SetEditHook(fn func(path string)) { m.pv.edit = fn }

// SelectedPath 는 미리보기에서 고른 파일의 논리 경로입니다(없으면 빈 문자열).
func (m *Model) SelectedPath() string {
	if p := &m.pv; p.cursor >= 0 && p.cursor < len(p.curFiles) {
		return p.curFiles[p.cursor].Path
	}
	return ""
}

// NewPreview 는 저장된 인프라 하나의 설정 파일 미리보기만 보이는 화면을 만듭니다.
func NewPreview(cfg *config.Config, confDir, infra string, mask bool) (*Model, error) {
	if _, ok := cfg.Infras[infra]; !ok {
		return nil, fmt.Errorf("인프라 %q 가 설정에 없습니다", infra)
	}
	m := &Model{kind: KindPreview, cfg: cfg, w: minWidth, h: minHeight, base: -1, step: stepReview, focus: map[int]int{}}
	m.SetPreview(confDir, mask)
	m.pv.infra = infra
	return m, nil
}

// RunPreview 는 저장된 인프라의 설정 파일 미리보기 화면을 띄우고 Esc 를 누를 때까지 보여 줍니다.
func RunPreview(cfg *config.Config, confDir, infra string, mask bool) error {
	m, err := NewPreview(cfg, confDir, infra, mask)
	if err != nil {
		return err
	}
	tty, err := Open()
	if err != nil {
		return fmt.Errorf("미리보기에는 터미널이 필요합니다 (ssh 로 실행하면 ssh -t 를 쓰십시오): %v", err)
	}
	defer tty.Close()
	_, err = Run(tty, m, nil, os.Getenv("NO_COLOR") == "")
	return err
}

// previewBase 는 표준본을 화면에 들어온 뒤 처음 필요할 때 한 번 읽습니다.
func (m *Model) previewBase() *config.Base {
	p := &m.pv
	if !p.loaded {
		p.loaded, p.base, p.baseMsg = true, nil, ""
		if p.confDir != "" {
			b, err := config.LoadBase(p.confDir)
			if err != nil {
				p.baseMsg = "표준본을 읽지 못했습니다: " + err.Error()
			} else {
				p.base = b
			}
		}
	}
	return p.base
}

// cccPreviewSites 는 CCC 초안에서 미리볼 사이트(공통 URI 순서가 있는 사이트)입니다.
func (m *Model) cccPreviewSites(d config.Draft) ([]string, map[string]config.Site) {
	orders := map[string][]string{}
	for name, ord := range m.cfg.SiteOrders {
		orders[name] = ord
	}
	for name, ord := range d.Common {
		orders[name] = ord
	}
	names := make([]string, 0, len(orders))
	sites := make(map[string]config.Site, len(orders))
	for name, ord := range orders {
		names = append(names, name)
		sites[name] = config.Site{Name: name, URIOrder: ord}
	}
	sort.Strings(names)
	return sortSites(names), sites
}

// previewInput 은 Preview 에 넘길 설정, 인프라 이름, 사이트 목록과 캐시 열쇠입니다. d 가 nil 이면 저장된 인프라입니다.
func (m *Model) previewInput(d *config.Draft) (*config.Config, string, []string, string) {
	if d == nil {
		in := m.cfg.Infras[m.pv.infra]
		sites := in.SiteNames()
		for i, s := range sites { // 기본 사이트를 맨 앞에
			if s == in.DefaultSite {
				sites = append([]string{s}, append(sites[:i:i], sites[i+1:]...)...)
				break
			}
		}
		return m.cfg, m.pv.infra, sites, "saved:" + m.pv.infra + "|" + strings.Join(sites, ",")
	}
	in := d.Infra
	sites := d.SiteList
	key := strings.Join(d.Lines(), "\n")
	if in.IsCCC() {
		var byName map[string]config.Site
		sites, byName = m.cccPreviewSites(*d)
		in.Sites = byName
		for _, s := range sites {
			key += "\n" + s + "=" + strings.Join(byName[s].URIOrder, ",")
		}
	}
	return &config.Config{Infras: map[string]config.Infra{in.Name: in}}, in.Name, sites, key + "\n" + strings.Join(sites, ",")
}

// previewFiles 는 지금 사이트의 파일 목록입니다. 입력이 바뀌었거나 처음 보는 사이트일 때만 Preview 를 부릅니다.
func (m *Model) previewFiles(in pvInput) ([]string, []render.PreviewFile, string) {
	p := &m.pv
	cfg, name, sites, key := in.cfg, in.name, in.sites, in.key
	p.curSites, p.curFiles = sites, nil
	if len(sites) == 0 {
		return nil, nil, "사이트가 없어 미리보기를 만들 수 없습니다"
	}
	if p.site >= len(sites) {
		p.site = len(sites) - 1
	}
	if p.site < 0 {
		p.site = 0
	}
	if key != p.key || p.cache == nil {
		p.key, p.cache = key, map[string]pvResult{}
		p.wrapKey, p.wrapLines = "", nil
	}
	site := sites[p.site]
	r, ok := p.cache[site]
	if !ok {
		fn := p.fn
		if fn == nil {
			fn = render.Preview
		}
		files, err := fn(cfg, name, site, m.previewBase(), p.mask)
		r = pvResult{files: files}
		if err != nil {
			r.err = err.Error()
		}
		p.cache[site] = r
	}
	p.curFiles = r.files
	if p.cursor >= len(r.files) {
		p.cursor = len(r.files) - 1
	}
	if p.cursor < 0 {
		p.cursor = 0
	}
	return sites, r.files, r.err
}

func sourceLabel(src string) string {
	switch src {
	case render.SourceInfraTemplate:
		return "인프라 전용 양식"
	case render.SourceCommonTemplate:
		return "공통 양식"
	case render.SourceBase:
		return "표준본(참고용)"
	case render.SourceNoBase:
		return "표준본 없음 - 불러오기 필요"
	case render.SourceSkipped:
		return "적용 안 함"
	}
	return src
}

// hintSpans 는 CCC 양식의 {N} 자리를 강조할 범위입니다.
func hintSpans(text string) []Span {
	var out []Span
	for at := 0; ; {
		i := strings.Index(text[at:], config.CCCPlaceholder)
		if i < 0 {
			return out
		}
		out = append(out, Span{Start: at + i, End: at + i + len(config.CCCPlaceholder), Style: Hint})
		at += i + len(config.CCCPlaceholder)
	}
}

// previewLines 는 '설정 파일 미리보기' 영역의 줄입니다.
// 고른 파일 줄의 위치는 m.pv.selRow, 그 파일(펼쳤으면 내용까지) 다음 줄의 위치는 m.pv.selEnd 에 남깁니다.
func (m *Model) previewLines(in pvInput) []Line {
	var f Frame
	p, w := &m.pv, m.w
	f.add(Title, "[설정 파일 미리보기]")
	p.selRow, p.selEnd = 0, 0
	sites, files, errMsg := m.previewFiles(in)
	if len(sites) > 1 {
		f.addWrap(Plain, fmt.Sprintf("사이트 %s (%d/%d)  좌/우 방향키로 사이트 바꾸기", sites[p.site], p.site+1, len(sites)), "    ", w)
	} else if len(sites) == 1 {
		f.add(Plain, "사이트 "+sites[0])
	}
	if p.baseMsg != "" {
		f.addWrap(Notice, p.baseMsg, "    ", w)
	}
	if errMsg != "" {
		f.addWrap(Error, "[오류] "+errMsg, "       ", w)
		return f.Lines
	}
	group := ""
	for i, pf := range files {
		if pf.Group != group {
			group = pf.Group
			f.add(Title, rule(group, w))
		}
		mark, style, fold := "  ", Plain, "[+] "
		if i == p.cursor {
			mark, style = "> ", Focus
			p.selRow = len(f.Lines)
		}
		open := p.open == pf.Path
		if open {
			fold = "[-] "
		}
		label := mark + fold + pf.Path + "  (" + sourceLabel(pf.Source) + ")"
		if m.hasEditCopy(pf.Path) {
			label += "  (편집 중인 사본 있음)"
		}
		f.addWrap(style, label, "        ", w)
		if open {
			f.Lines = append(f.Lines, p.openLines(pf, sites[p.site], w)...)
		}
		if i == p.cursor {
			p.selEnd = len(f.Lines)
		}
	}
	return f.Lines
}

// openLines 는 펼친 파일의 내용 줄입니다. 사이트, 파일, 폭이 같으면 전에 나눈 결과를 그대로 씁니다.
func (p *previewState) openLines(pf render.PreviewFile, site string, w int) []Line {
	key := fmt.Sprintf("%s|%s|%d", site, pf.Path, w)
	if key == p.wrapKey {
		return p.wrapLines
	}
	var f Frame
	if pf.Note != "" {
		f.addWrap(Hint, "      "+pf.Note, "      ", w)
	}
	if len(pf.Lines) == 0 && pf.Note == "" {
		f.add(Dim, "      (내용 없음)")
	}
	for _, l := range pf.Lines {
		if l == "" {
			f.add(Plain, "")
			continue
		}
		for _, t := range wrap("      "+l, w, "      ") {
			f.Lines = append(f.Lines, Line{Text: t, Style: Plain, Spans: hintSpans(t)})
		}
	}
	p.wrapKey, p.wrapLines = key, f.Lines
	return f.Lines
}

// pvKeys 는 미리보기 영역의 키 안내입니다.
func (m *Model) pvKeys() []string {
	keys := []string{"위/아래 또는 Tab 파일 고르기", "Enter 펼침/접기"}
	if len(m.pv.curSites) > 1 {
		keys = append(keys, "좌/우 사이트")
	}
	if m.ed.enabled() {
		keys = append(keys, "e 양식 편집")
	}
	if m.importOn() {
		keys = append(keys, "i 이 파일 불러오기", "I 모두 불러오기")
	}
	return keys
}

// previewKey 는 미리보기 영역의 키를 처리합니다. 처리했으면 true 입니다.
// 위/아래는 다음/이전 파일로 옮기고(펼친 채였으면 옮겨 간 파일을 펼침), 첫 파일과 마지막 파일에서는
// 처리하지 않아(false) 부른 쪽이 내용을 한 줄씩 스크롤합니다.
func (m *Model) previewKey(ev Event, key string) bool {
	p := &m.pv
	imp := ev.Key == KeyText && (ev.Text == "i" || ev.Text == "I")
	switch ev.Key {
	case KeyTab, KeyShiftTab, KeyEnter, KeyUp, KeyDown, KeyLeft, KeyRight:
	default:
		if key != "e" && !imp {
			return false
		}
	}
	m.reviewLines() // 지금 사이트와 파일 목록을 확인합니다(그린 뒤 바뀐 것이 없으면 다시 만들지 않음)
	n := len(p.curFiles)
	switch {
	case ev.Key == KeyTab && n > 0:
		p.cursor = (p.cursor + 1) % n
	case ev.Key == KeyShiftTab && n > 0:
		p.cursor = (p.cursor + n - 1) % n
	case ev.Key == KeyDown && p.cursor < n-1:
		p.cursor++
		p.follow()
	case ev.Key == KeyUp && n > 0 && p.cursor > 0:
		p.cursor--
		p.follow()
	case ev.Key == KeyEnter && n > 0:
		path := p.curFiles[p.cursor].Path
		if p.open == path {
			p.open = ""
		} else {
			p.open = path
		}
	case (ev.Key == KeyLeft || ev.Key == KeyRight) && len(p.curSites) > 1:
		step := 1
		if ev.Key == KeyLeft {
			step = len(p.curSites) - 1
		}
		p.site = (p.site + step) % len(p.curSites)
		p.cursor = 0
	case key == "e" && n > 0 && (m.ed.enabled() || p.edit != nil):
		if m.ed.enabled() {
			m.beginEdit(p.curFiles[p.cursor])
		} else {
			p.edit(p.curFiles[p.cursor].Path)
		}
	case imp && m.importOn() && (ev.Text == "I" || n > 0):
		path := ""
		if ev.Text == "i" {
			path = p.curFiles[p.cursor].Path
		}
		m.beginImport(path)
		return true
	case ev.Key == KeyTab || ev.Key == KeyShiftTab || ev.Key == KeyEnter:
		// 파일이 없으면 할 일이 없습니다.
	default:
		return false
	}
	m.scrollToCursor()
	return true
}

// scrollToCursor 는 고른 파일 줄과 펼친 내용이 화면 안에 들어오게 스크롤합니다.
// 펼친 내용이 화면보다 길면 고른 파일 줄을 맨 위에 둡니다(나머지는 PgDn 으로 봅니다).
func (m *Model) scrollToCursor() {
	lines := m.reviewLines()
	foot := len(m.reviewFoot())
	room := m.h - 4 - foot
	if room > 0 && m.pv.selEnd > m.scroll+room {
		m.scroll = m.pv.selEnd - room
	}
	if m.pv.selRow < m.scroll {
		m.scroll = m.pv.selRow
	}
	m.clampScrollTo(len(lines), foot)
}

// updatePreviewOnly 는 저장된 인프라만 보는 화면의 키를 처리합니다.
func (m *Model) updatePreviewOnly(ev Event, key string) Action {
	if ev.Key == KeyCtrlC || ev.Key == KeyEsc || key == "q" {
		return ActCancel
	}
	if m.tooSmall() {
		return ActNone
	}
	switch {
	case ev.Key == KeyControl:
		m.msg = "쓰지 않는 키입니다. 나가려면 Esc 를 누르십시오"
	case m.previewKey(ev, key):
	case ev.Key == KeyUp:
		m.scroll--
	case ev.Key == KeyDown:
		m.scroll++
	case ev.Key == KeyPgUp:
		m.scroll -= 10
	case ev.Key == KeyPgDn:
		m.scroll += 10
	case ev.Key == KeyHome:
		m.scroll = 0
	case ev.Key == KeyEnd:
		m.scroll = 1 << 20
	default:
		m.msg = "위/아래 또는 Tab 으로 파일을 고르고 Enter 로 펼치십시오. 나가려면 Esc 를 누르십시오"
	}
	return ActNone
}
