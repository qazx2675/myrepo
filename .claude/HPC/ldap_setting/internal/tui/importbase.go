package tui

import (
	"fmt"
	"strings"
	"time"

	"ldap-automation/internal/config"
)

// 미리보기에서 i(고른 파일 하나), I(9개 모두)로 운영 노드의 설정 파일을 읽어 표준본으로 저장합니다.
// 노드에서 읽기와 저장은 엔진이 SetImport 로 넣은 함수가 -import-base 와 같은 규칙으로 합니다.
// 읽기는 오래 걸릴 수 있어 Run 이 화면과 따로 실행하고(TakeJob), 그동안 '불러오는 중' 을 보여 줍니다.

// ImportRequest 는 노드에서 읽을 범위입니다.
type ImportRequest struct {
	EL8, EL7 string // 읽을 RHEL 8·9 / RHEL 6·7 노드. 빈 쪽은 읽지 않습니다
	Path     string // 이 파일만 읽습니다. 비어 있으면 노드가 맡는 묶음의 파일을 모두 읽습니다
}

// ImportFile 은 노드에서 읽은 파일 하나입니다.
type ImportFile struct {
	Group  string // 표준본 묶음(common, el8, el7)
	Path   string // 논리 경로
	Host   string // 읽은 노드
	Status string // OK(읽고 표준본으로 바꿈), MISSING(노드에 없음), FAIL
	Reason string // FAIL 의 이유
	Body   string // OK 일 때 표준본 본문(관리하는 값은 변수로 바뀜)
}

// ImportResult 는 읽기 결과입니다. Err 가 있으면(노드 접속이나 OS 확인 실패) 아무것도 저장하지 않습니다.
type ImportResult struct {
	Files []ImportFile
	Err   string
}

// BaseImport 는 미리보기의 표준본 불러오기 연결입니다.
type BaseImport struct {
	Read func(ImportRequest) ImportResult           // 노드에서 읽기(저장하지 않음)
	Save func(files []ImportFile) ([]string, error) // 표준본으로 저장. 이전 묶음을 옮긴 곳(.bak)을 돌려줍니다
}

// SetImport 는 미리보기에서 i/I 로 표준본을 불러올 수 있게 연결합니다.
func (m *Model) SetImport(b BaseImport) { m.imp = importState{BaseImport: b} }

// importOn 은 i/I 를 쓸 수 있는지 봅니다. bindpw 를 가리는 화면(-mask-secret)에서는 쓰지 않습니다.
func (m *Model) importOn() bool { return m.imp.Read != nil && m.imp.Save != nil && !m.pv.mask }

type impMode int

const (
	impNone    impMode = iota
	impRole            // 공통 파일 하나: 어느 노드에서 읽을지 고름
	impNode            // 노드 이름 입력
	impLoading         // 노드에서 읽는 중
	impConfirm         // 기존 표준본과 바뀐 줄을 보고 저장 여부를 고름
)

// impItem 은 확인 화면의 파일 하나입니다.
type impItem struct {
	file    ImportFile
	had     bool         // 표준본이 이미 있었음
	changes []lineChange // 기존 표준본과 다른 줄
}

type importState struct {
	BaseImport
	mode   impMode
	path   string            // i: 불러올 파일. I 이면 빈 문자열
	roles  []string          // 물어볼 노드(el8, el7) 순서
	at     int               // 지금 묻는 노드
	hosts  map[string]string // 입력한 노드
	input  []rune
	role   int // impRole 에서 고른 줄(0: RHEL 8·9, 1: RHEL 6·7)
	job    func() func()
	seq    int // 읽기 요청 번호. 그만둔 요청의 결과는 버립니다
	since  time.Time
	items  []impItem
	scroll int
}

// groupOf 는 논리 경로의 표준본 묶음입니다.
func groupOf(path string) config.BaseGroup {
	for _, g := range config.BaseGroups {
		for _, p := range g.Paths {
			if p == path {
				return g
			}
		}
	}
	return config.BaseGroup{}
}

func roleLabel(role string) string {
	if role == "el7" {
		return "RHEL 6·7"
	}
	return "RHEL 8·9"
}

// beginImport 는 i(path 있음) 또는 I(path 없음)를 눌렀을 때 시작합니다.
func (m *Model) beginImport(path string) {
	m.imp = importState{BaseImport: m.imp.BaseImport, path: path, hosts: map[string]string{}, seq: m.imp.seq}
	switch g := groupOf(path).Dir; {
	case path == "":
		m.imp.roles, m.imp.mode = []string{"el8", "el7"}, impNode
	case g == "common":
		m.imp.mode = impRole
	default:
		m.imp.roles, m.imp.mode = []string{g}, impNode
	}
}

// TakeJob 은 화면과 따로 실행할 일(노드에서 읽기)을 꺼냅니다. 없으면 nil 입니다.
// 받은 함수는 다른 고루틴에서 실행하고, 그 함수가 돌려준 함수는 Update 를 부르는 고루틴에서 실행해야 합니다.
func (m *Model) TakeJob() func() func() {
	job := m.imp.job
	m.imp.job = nil
	return job
}

// jobPanic 은 읽기 중 내부 오류가 났을 때 Run 이 부릅니다.
func (m *Model) jobPanic() {
	if m.imp.mode == impLoading {
		m.imp.mode = impNone
		m.stepErr = "표준본을 불러오다 내부 오류가 났습니다. 아무것도 저장하지 않았습니다"
	}
}

// startRead 는 입력한 노드에서 읽기 시작합니다.
func (m *Model) startRead() {
	im := &m.imp
	req := ImportRequest{EL8: im.hosts["el8"], EL7: im.hosts["el7"], Path: im.path}
	im.seq++
	seq, read := im.seq, im.Read
	im.job = func() func() {
		r := read(req)
		return func() { m.importDone(seq, r) }
	}
	im.mode, im.since = impLoading, time.Now()
}

// importDone 은 읽기가 끝나면 부릅니다. 기존 표준본과 비교해 바뀐 파일이 있으면 확인 화면을 보이고,
// 없으면(표준본이 없던 파일만 있으면) 바로 저장합니다.
func (m *Model) importDone(seq int, r ImportResult) {
	im := &m.imp
	if seq != im.seq || im.mode != impLoading {
		return
	}
	im.mode = impNone
	if r.Err != "" {
		m.stepErr = "표준본을 불러오지 못했습니다: " + r.Err + " (아무것도 저장하지 않았습니다. 이전 표준본은 그대로입니다)"
		return
	}
	base := m.previewBase()
	im.items = nil
	changed := false
	for _, f := range r.Files {
		it := impItem{file: f}
		if f.Status == "OK" {
			old, had := base.Get(f.Path)
			it.had = had
			if had {
				it.changes = lineChanges(splitBody(old), splitBody(f.Body))
				changed = changed || len(it.changes) > 0
			}
		}
		im.items = append(im.items, it)
	}
	if changed {
		im.mode, im.scroll = impConfirm, 0
		return
	}
	m.saveImport(false)
}

// saveImport 는 표준본이 없던 파일과(withChanged 이면) 바뀐 파일을 저장하고 결과를 아래 안내에 남깁니다.
func (m *Model) saveImport(withChanged bool) {
	im := &m.imp
	im.mode = impNone
	var save []ImportFile
	var same, skip []string
	for _, it := range im.items {
		f := it.file
		switch {
		case f.Status == "MISSING":
			skip = append(skip, f.Path+"(노드에 없음)")
		case f.Status != "OK":
			skip = append(skip, f.Path+"(오류: "+f.Reason+")")
		case !it.had:
			save = append(save, f)
		case len(it.changes) == 0:
			same = append(same, f.Path)
		case withChanged:
			save = append(save, f)
		default:
			skip = append(skip, f.Path+"(바뀐 내용을 저장하지 않음)")
		}
	}
	var msg []string
	if len(save) > 0 {
		baks, err := im.Save(save)
		if err != nil {
			m.stepErr = "표준본을 저장하지 못했습니다: " + err.Error() + " (저장하지 못한 파일은 이전 표준본 그대로입니다)"
		} else {
			var names []string
			for _, f := range save {
				names = append(names, f.Path)
			}
			s := "표준본을 저장했습니다: " + strings.Join(names, ", ")
			if len(baks) > 0 {
				s += " (이전 표준본: " + strings.Join(baks, ", ") + ")"
			}
			msg = append(msg, s)
		}
		m.pv.reset() // 새 표준본으로 미리보기를 다시 만듭니다
	}
	if len(same) > 0 {
		msg = append(msg, "바뀐 내용 없음(저장 안 함): "+strings.Join(same, ", "))
	}
	if len(skip) > 0 {
		msg = append(msg, "건너뜀(이전 표준본 유지): "+strings.Join(skip, ", "))
	}
	if len(msg) == 0 {
		msg = append(msg, "저장한 파일이 없습니다")
	}
	m.msg = strings.Join(msg, ". ")
}

// updateImport 는 불러오기 중의 키를 처리합니다.
func (m *Model) updateImport(ev Event, key string) Action {
	im := &m.imp
	esc := ev.Key == KeyEsc || ev.Key == KeyCtrlC
	switch im.mode {
	case impRole:
		switch {
		case esc:
			im.mode, m.msg = impNone, "불러오기를 취소했습니다"
		case ev.Key == KeyUp || ev.Key == KeyDown || ev.Key == KeyTab || ev.Key == KeyShiftTab:
			im.role = 1 - im.role
		case key == "1" || key == "2":
			im.role = int(key[0] - '1')
			fallthrough
		case ev.Key == KeyEnter:
			im.roles, im.mode = []string{[]string{"el8", "el7"}[im.role]}, impNode
		default:
			m.msg = "위/아래로 고르고 Enter 를 누르십시오 (취소: Esc)"
		}
	case impNode:
		m.updateImportNode(ev, esc)
	case impLoading:
		if ev.Key == KeyCtrlC || ev.Key == KeyEsc {
			im.mode, im.seq = impNone, im.seq+1
			m.msg = "불러오기를 그만두었습니다. 아무것도 저장하지 않았습니다"
		} else {
			m.msg = "노드에서 읽는 중입니다. 잠시 기다리십시오 (그만두려면 Esc)"
		}
	case impConfirm:
		switch {
		case key == "y":
			m.saveImport(true)
		case key == "n" || esc:
			m.saveImport(false)
		case ev.Key == KeyUp:
			im.scroll--
		case ev.Key == KeyDown:
			im.scroll++
		case ev.Key == KeyPgUp:
			im.scroll -= 10
		case ev.Key == KeyPgDn:
			im.scroll += 10
		case ev.Key == KeyHome:
			im.scroll = 0
		case ev.Key == KeyEnd:
			im.scroll = 1 << 20
		default:
			m.msg = "y(저장) 또는 n(바뀐 파일은 저장 안 함)을 누르십시오 (한글이 입력되면 한/영 키를 누르십시오)"
		}
	}
	return ActNone
}

// validNode 는 노드 이름에 쓸 수 있는 글자인지 봅니다(ldap_change.sh 의 표준본 불러오기와 같음).
func validNode(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-'
}

func (m *Model) updateImportNode(ev Event, esc bool) {
	im := &m.imp
	switch ev.Key {
	case KeyText, KeyPaste:
		text := strings.TrimSpace(ev.Text)
		for _, r := range text {
			if !validNode(r) {
				m.msg = "노드 이름은 영문, 숫자, . _ - 만 쓸 수 있습니다"
				return
			}
		}
		if len(im.input)+len(text) > 64 {
			m.msg = "노드 이름이 너무 깁니다"
			return
		}
		im.input = append(im.input, []rune(text)...)
		return
	case KeyBackspace:
		if len(im.input) > 0 {
			im.input = im.input[:len(im.input)-1]
		}
		return
	case KeyEnter:
	default:
		if esc {
			im.mode, m.msg = impNone, "불러오기를 취소했습니다"
		} else {
			m.msg = "노드 이름을 입력하고 Enter 를 누르십시오 (취소: Esc)"
		}
		return
	}
	host := string(im.input)
	role := im.roles[im.at]
	if host == "" && len(im.roles) == 1 {
		im.mode, m.msg = impNone, "노드 이름이 비어 불러오기를 취소했습니다"
		return
	}
	if host != "" && role == "el7" && host == im.hosts["el8"] {
		m.msg = "RHEL 8·9 노드와 같은 노드를 줄 수 없습니다"
		return
	}
	im.hosts[role], im.input = host, nil
	if im.at++; im.at < len(im.roles) {
		return
	}
	if im.hosts["el8"] == "" && im.hosts["el7"] == "" {
		im.mode, m.msg = impNone, "노드를 모두 비워 불러오기를 취소했습니다"
		return
	}
	m.startRead()
}

// importWhat 은 불러올 대상의 이름입니다.
func (m *Model) importWhat() string {
	if m.imp.path == "" {
		return "9개 모두"
	}
	return m.imp.path + " (" + groupOf(m.imp.path).Label + ")"
}

// viewImport 는 불러오기 중의 화면입니다.
func (m *Model) viewImport() Frame {
	im := &m.imp
	var f Frame
	w := m.w
	f.add(Title, "표준본 불러오기: "+m.importWhat())
	var keys []string
	switch im.mode {
	case impRole:
		f.addWrap(Plain, "공통 파일은 RHEL 8·9 노드와 RHEL 6·7 노드 어느 쪽에서도 읽을 수 있습니다. 어느 노드에서 읽을지 고르십시오.", "", w)
		f.add(Plain, "")
		for i, s := range []string{"RHEL 8·9 노드에서", "RHEL 6·7 노드에서"} {
			if i == im.role {
				f.add(Focus, "> "+s)
			} else {
				f.add(Plain, "  "+s)
			}
		}
		keys = []string{"위/아래 고르기", "Enter 다음", "Esc 취소"}
	case impNode:
		if im.path == "" {
			f.addWrap(Plain, "RHEL 8·9 노드에서 공통 파일과 sssd.conf, chrony.conf 를, RHEL 6·7 노드에서 nslcd.conf, ntp.conf 를 읽어 표준본으로 저장합니다.", "", w)
			f.addWrap(Plain, "한쪽만 하려면 비워 두고 Enter 를 누르십시오 (RHEL 8·9 를 비우면 공통 파일은 RHEL 6·7 노드에서 읽습니다. 둘 다 비우면 취소).", "", w)
		} else {
			f.addWrap(Plain, roleLabel(im.roles[0])+" 노드에서 이 파일을 읽어 표준본으로 저장합니다.", "", w)
		}
		f.addWrap(Dim, "노드에서는 읽기만 하고 아무것도 바꾸지 않습니다. 기존 표준본과 다르면 저장하기 전에 바뀐 줄을 보여 줍니다.", "", w)
		f.add(Plain, "")
		for i, role := range im.roles {
			label := roleLabel(role) + " 노드: "
			switch {
			case i < im.at && im.hosts[role] == "":
				f.add(Dim, label+"(건너뜀)")
			case i < im.at:
				f.add(Plain, label+im.hosts[role])
			case i == im.at:
				f.add(Focus, label+string(im.input))
				f.Row, f.Col = len(f.Lines), width(label+string(im.input))+1
			}
		}
		keys = []string{"Enter 다음", "Backspace 지우기", "Esc 취소"}
	case impLoading:
		var hosts []string
		for _, role := range []string{"el8", "el7"} {
			if h := im.hosts[role]; h != "" {
				hosts = append(hosts, h)
			}
		}
		f.add(Notice, fmt.Sprintf("불러오는 중 (%s)... %d초", strings.Join(hosts, ", "), int(time.Since(im.since).Seconds())))
		f.addWrap(Plain, "노드에서 파일을 읽고 있습니다. 끝나면 결과를 보여 줍니다.", "", w)
		keys = []string{"Esc 그만두기"}
	case impConfirm:
		return m.viewImportConfirm()
	}
	m.finish(&f, m.foot(keys...))
	return f
}

// viewImportConfirm 은 기존 표준본과 바뀐 줄을 보여 주고 저장 여부를 묻는 화면입니다.
func (m *Model) viewImportConfirm() Frame {
	im := &m.imp
	var f Frame
	w := m.w
	f.add(Title, "표준본 불러오기: "+m.importWhat())
	f.addWrap(Notice, "기존 표준본과 다른 파일이 있습니다. 바뀌는 내용을 확인하고 저장할지 고르십시오.", "", w)
	var body Frame
	fresh := 0
	for _, it := range im.items {
		fl := it.file
		body.add(Title, rule(fl.Path+" ("+groupOf(fl.Path).Label+", "+fl.Host+" 에서)", w))
		switch {
		case fl.Status == "MISSING":
			body.add(Dim, "  노드에 없어 건너뜁니다 (이전 표준본 그대로)")
		case fl.Status != "OK":
			body.addWrap(Error, "  오류: "+fl.Reason+" (이전 표준본 그대로)", "    ", w)
		case !it.had:
			fresh++
			body.add(Add, "  표준본이 없던 파일이라 새로 저장합니다")
		case len(it.changes) == 0:
			body.add(Dim, "  바뀐 내용 없음 (저장하지 않음)")
		default:
			body.Lines = append(body.Lines, changeLines(it.changes, w)...)
		}
	}
	ask := "이대로 저장할까요?  y = 저장   n = 바뀐 파일은 저장하지 않음"
	if fresh > 0 {
		ask += fmt.Sprintf(" (표준본이 없던 파일 %d개는 저장)", fresh)
	}
	foot := append([]Line{{Text: ask, Style: Focus}}, m.foot("y 저장", "n 저장 안 함", "위/아래, PgUp/PgDn 내용 보기")...)
	room := m.h - len(f.Lines) - len(foot)
	if max := len(body.Lines) - room; im.scroll > max {
		im.scroll = max
	}
	if im.scroll < 0 {
		im.scroll = 0
	}
	end := im.scroll + room
	if end > len(body.Lines) {
		end = len(body.Lines)
	}
	f.Lines = append(f.Lines, body.Lines[im.scroll:end]...)
	m.finish(&f, foot)
	return f
}

// lineChange 는 기존 표준본과 새로 읽은 내용의 차이 한 가지입니다.
type lineChange struct {
	kind     byte // 'c' 바뀐 줄, '+' 새로 생긴 줄, '-' 없어진 줄
	old, new string
}

// lineChanges 는 a(기존)에서 b(새것)로 바뀐 줄을 사람이 읽기 쉬운 묶음으로 바꿉니다.
// 같은 자리에서 지워진 줄과 생긴 줄은 순서대로 짝지어 '바뀐 줄' 로 보고, 남는 줄은 없어진 줄/새로 생긴 줄로 봅니다.
func lineChanges(a, b []string) []lineChange {
	var out []lineChange
	var dels, adds []string
	flush := func() {
		i := 0
		for ; i < len(dels) && i < len(adds); i++ {
			out = append(out, lineChange{kind: 'c', old: dels[i], new: adds[i]})
		}
		for _, d := range dels[i:] {
			out = append(out, lineChange{kind: '-', old: d})
		}
		for _, s := range adds[i:] {
			out = append(out, lineChange{kind: '+', new: s})
		}
		dels, adds = nil, nil
	}
	for _, d := range diffAll(a, b) {
		switch d.op {
		case '-':
			dels = append(dels, d.text)
		case '+':
			adds = append(adds, d.text)
		default:
			flush()
		}
	}
	flush()
	return out
}

// changeLines 는 바뀐 줄을 화면 줄로 만듭니다. +/- 기호 대신 '바뀐 줄', '새로 생긴 줄', '없어진 줄' 로 쓰고
// 예전 내용은 빨간색, 새 내용은 초록색입니다. 한 줄에 들어가지 않는 바뀐 줄은 예전/새 두 줄로 나눕니다.
func changeLines(changes []lineChange, w int) []Line {
	var f Frame
	for _, c := range changes {
		switch c.kind {
		case '+':
			f.addWrap(Add, "  새로 생긴 줄: "+c.new, "      ", w)
		case '-':
			f.addWrap(Del, "  없어진 줄: "+c.old, "      ", w)
		default:
			head, old, arrow, nw := "  바뀐 줄  ", "예전: "+c.old, "  →  ", "새: "+c.new
			if text := head + old + arrow + nw; width(text) < w {
				a := len(head)
				b := a + len(old)
				f.Lines = append(f.Lines, Line{Text: text, Style: Plain, Spans: []Span{{a, b, Del}, {b + len(arrow), len(text), Add}}})
				continue
			}
			f.addWrap(Del, head+old, "      ", w)
			f.addWrap(Add, "        →  "+nw, "      ", w)
		}
	}
	return f.Lines
}
