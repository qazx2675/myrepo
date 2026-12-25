package main

// tui_view.go — BIOS 점검 결과 TUI (계획서_v0.2_TUI.md "TUI 키"·"흐름"). Go 표준 라이브러리만 사용.
//
// 사용법 (단계 6 흐름이 순서대로 부르는 방식 — 모든 메서드는 호출한 goroutine 에서 화면을 그리고 키를 기다린다):
//
//	ui, err := tuiOpenTTY()            // /dev/tty raw 모드 + 대체 화면. 실패하면 tuiWritePlain 으로 평문 출력
//	defer ui.Close()                   // 대체 화면을 나가고 터미널을 되돌린다 (여러 번 불러도 됨)
//	hosts, ok := ui.InputLines("대상 hostname 붙여넣기")   // Enter 줄 추가 · Ctrl+D 완료 · Ctrl+X 취소(ok=false)
//	i, ok := ui.Choose("프로파일 선택", names)              // ↑↓ Enter · 숫자 · Esc/q/Ctrl+X 취소(ok=false)
//	err = ui.Progress("접속·조회", func(j *TUIJob) error { // 작업은 다른 goroutine 에서 돈다
//		j.Set("[2/4 접속·조회 12/100]")                  // 진행 줄 갱신 (200ms 마다·바뀔 때 다시 그림)
//		select { case <-j.Canceled(): ... }             // Ctrl+X 를 누르면 닫힌다
//		return nil })
//	ui.SetTabs([]string{"프로파일 점검", "전체 설정 비교"})  // 결과 보기 위 보기 탭 (Tab 으로 전환)
//	ui.SetResults("BIOS 점검 결과 — 프로파일 VM", groupLines(lines))
//	switch ui.Browse() {                                  // 벤더 줄에서 q 두 번, e, Tab, r 까지 결과 보기
//	case TUITab: ui.SwitchTab(1); ...처음이면 비교 후 ui.SetResults("전체비교 — 기준 host01", vgs2)...
//	case TUIEdit: ...수정 메뉴...; case TUIQuit: return }
//
// API
//   - tuiOpen(env tuiEnv) (*TUI, error) / tuiOpenTTY() (*TUI, error) / (*TUI).Close()
//   - SetResults(title, vgs) 지금 보기 탭의 결과 보기 내용 교체 (벤더·그룹·필터·스크롤 처음으로), SetText(title, lines)
//     글 보기로 교체 (미리보기·Pending 목록 등), SetMessage(msg) 맨 아래 안내 줄
//   - SetTabs(names) / SwitchTab(i) / Tab() 보기 탭: 탭마다 결과 보기 상태(벤더·그룹·단계·필터·스크롤)를 따로 둔다.
//     SetRefKey(on) 지금 보기 탭에서 r 키(기준 다시 선택)를 받음
//   - Browse() TUIAction        결과 보기 키 루프: q 는 한 단계 뒤로 — 관리망 그룹 줄이면 벤더 줄로, 글 보기면 TUIQuit
//     (부른 쪽이 결과 보기로 돌아감), 벤더 줄(맨 위)이면 종료 확인 안내 후 q 를 한 번 더 → TUIQuit (Esc·다른 키는 계속).
//     Esc 는 관리망 그룹 줄·글 보기에서 q 와 같고 벤더 줄에서는 종료 확인만 취소. e → TUIEdit,
//     Tab/Shift+Tab → TUITab (보기 탭 2개 이상), r → TUIRef (SetRefKey) (Ctrl+X 는 안내만)
//   - Ask(q) TUIAnswer          y → TUIYes, n → TUINo, Ctrl+X/Esc → TUIAbort (↑↓ PgUp/PgDn ←→ Enter 로 결과는 계속 볼 수 있음).
//     묻기 전에 이미 들어와 쌓인 키(미리 친 키)는 버린다 — 확인 질문이 앞서 친 y 로 넘어가지 않게
//   - InputLine(prompt, init) (string, bool), InputLines(title) ([]string, bool), Choose(title, items) (int, bool)
//   - ChooseMulti(title, rows, opt...) ([]int, bool) 체크 목록 (화면 전체): Space 체크 · a/n 묶음 전체 선택/해제 · Enter 확정(체크한 rows 번호) ·
//     Esc/q 한 단계 뒤로 · Ctrl+X 전체 취소(TakeAbort) · Tab 접기(TakeTabOut). 맨 위 "고른 항목 N / 후보 M · 자동 제외 K". 그리기는 tuiMultiFrame
//   - Progress(title, fn) error 진행 줄을 띄우고 fn 이 끝날 때까지 결과 보기 키를 받는다. Ctrl+X → j.Canceled() 닫힘.
//     q/Esc 는 무시("작업 중"). fn 이 패닉하면 화면을 되돌릴 수 있게 호출한 goroutine 에서 다시 패닉한다.
//   - Quit() bool               SIGTERM/SIGHUP/SIGINT 를 받았거나 입력이 끝났음 — 이후 모든 메서드는 곧바로
//     돌아온다 (Browse=TUIQuit, Ask=TUIAbort, 입력=ok false, Progress 는 fn 을 취소 상태로 실행). 흐름은 Quit 이면 Close 후 끝낸다.
//     Progress 가 취소한 작업(진행 중 호스트)을 기다리는 동안 시그널을 또 받으면 기다리지 않고 터미널을 되돌린 뒤 바로 끝낸다(tuiExit).
//
// 모든 키는 raw 모드(ISIG 끔)로 받아 Ctrl+C/Ctrl+Z 는 종료하지 않고 안내만 한다. 그리기는 대체 화면 안에서
// 커서를 맨 위로 옮겨 덮어쓰는 제자리 갱신이다. TUI 가 열려 있는 동안 표준출력·표준오류에 쓰면 화면이 깨지므로
// 진행 상황은 TUIJob.Set 으로만 보낸다. TUIJob 외의 메서드는 호출한 goroutine 한 곳에서만 부른다.

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"time"

	"biostool/internal/uitext"
	"biostool/internal/via"
)

const (
	tuiEnterScreen = "\x1b[?1049h\x1b[?25l\x1b[?2004h" // 대체 화면 + 커서 숨김 + 붙여넣기 표시(bracketed paste) 켬
	tuiLeaveScreen = "\x1b[?2004l\x1b[?25h\x1b[?1049l"
	tuiTickEvery   = 200 * time.Millisecond // Progress 중 다시 그리는 주기
	tuiKeyBatch    = 256                    // 쌓인 키를 이만큼까지 처리하고 한 번 그림 (keys 채널 크기와 같음)
)

// tuiEnv 는 TUI 의 바깥 의존입니다 (테스트에서 가짜로 바꾼다).
type tuiEnv struct {
	In      io.Reader
	Out     io.Writer
	Size    func() (w, h int)
	MakeRaw func() (restore func(), err error)
	Tick    func(d time.Duration) (c <-chan time.Time, stop func()) // nil 이면 time.Ticker
	Signals <-chan os.Signal                                        // 끝내야 하는 시그널 (nil 가능)
	Resize  <-chan os.Signal                                        // 창 크기 변경 (nil 가능)
	Color   bool
	Close   func() // Close 때 마지막으로 부름 (시그널 해제·tty 닫기, nil 가능)
	// Reopen 은 Suspend 가 끝난 뒤 터미널을 다시 여는 함수입니다 (nil 이면 Suspend 는 터미널을 놓지 않고 fn 만 부름 — 테스트).
	Reopen func() (tuiEnv, error)
	Ready  func() // 키 루프가 화면을 그리고 키를 기다리기 시작할 때 부름 (테스트가 키를 넣는 곳, nil 가능)
}

// tuiExit 는 끝내는 중에 시그널을 또 받았을 때 부르는 종료입니다 (테스트에서 바꿔 끼운다).
var tuiExit = os.Exit

// tuiExitSignal 은 두 번째 시그널로 바로 끝낼 때의 종료 코드입니다.
const tuiExitSignal = 1

// tuiQuitConfirm 은 결과 보기 맨 위(벤더 줄)에서 q 를 한 번 눌렀을 때의 안내입니다.
const tuiQuitConfirm = "종료하려면 q 를 한 번 더 누르세요 (Esc: 계속)"

// TUIAction 은 Browse 가 끝난 까닭입니다.
type TUIAction int

const (
	TUIQuit    TUIAction = iota // 벤더 줄에서 q 두 번(종료 확인), 글 보기에서 q/Esc(돌아가기), 시그널, 입력 끝
	TUIEdit                     // e 수정 메뉴
	TUITab                      // Tab/Shift+Tab 보기 탭 전환 (탭이 2개라 방향은 따로 없음)
	TUIRef                      // r 기준 다시 선택 (SetRefKey 로 켠 보기에서만)
	TUIXModel                   // x 모델이 다른 대상 참고용 비교 (SetXKey 로 켠 보기에서만)
	TUIPick                     // c 대표서버를 묶음별로 다시 고르기 (SetPickKey 로 켠 보기에서만)
	TUIProfAdd                  // p 프로파일에 태그·모델별 설정 추가 (SetProfileKey 로 켠 뒤 0번 보기 탭(프로파일 점검)에서만)
)

// TUIAnswer 는 Ask 의 답입니다. 0 값이 TUIAbort 라서 모르면 "취소" 로 다룬다.
type TUIAnswer int

const (
	TUIAbort TUIAnswer = iota // Ctrl+X / Esc / 시그널 / 입력 끝
	TUIYes
	TUINo
)

type tuiPromptKind int

const (
	tpYesNo tuiPromptKind = iota + 1
	tpLine
	tpLines
	tpChoose
	tpMulti // 체크 목록 (ChooseMulti) — 화면 전체를 쓴다
)

// tuiPrompt 는 화면 아래쪽(키 안내 줄 위)에 뜨는 질문·입력 상자입니다.
type tuiPrompt struct {
	kind  tuiPromptKind
	title string
	buf   []rune   // 지금 입력 중인 줄
	lines []string // 여러 줄 입력에서 Enter 로 확정된 줄
	items []string // 고르기 목록
	cur   int      // 고르기 커서
	num   string   // 숫자로 고르는 중
	help  []string // 제목 줄 바로 아래 회색 안내 (한 줄·여러 줄 입력)
	mask  bool     // 한 줄 입력을 글자 대신 * 로 보임 (InputSecret)

	multi []TUIMultiRow // 체크 목록 줄 (ChooseMulti 가 복사해 둔 것 — 체크 상태는 여기서 바뀜)
	top   int           // 체크 목록 본문 첫 줄
	pageH int           // 체크 목록 마지막 본문 높이 (PgUp/PgDn 단위)
}

// TUIMultiRow 는 체크 목록(ChooseMulti)의 한 줄입니다.
type TUIMultiRow struct {
	Group    bool   // 묶음 머리 줄 (고를 수 없음 — 커서는 지나간다)
	Label    string // 줄 글
	Disabled bool   // 자동 제외 — "[-] 글 (제외: 사유)" 로 보이고 체크되지 않는다
	Reason   string // Disabled 일 때 제외 사유
	Checked  bool   // 체크 상태 (ChooseMulti 는 모두 해제로 시작 — 넘긴 값은 쓰지 않는다)
}

// TUIMultiOpt 는 ChooseMulti 의 선택 사항입니다.
type TUIMultiOpt struct {
	Help []string // 제목·상태 줄 아래 회색 안내
}

// TUIJob 은 Progress 로 돌리는 작업에 주는 손잡이입니다 (작업 goroutine 에서 불러도 된다).
type TUIJob struct {
	mu     sync.Mutex
	status string
	wake   chan struct{} // 진행 줄이 바뀌었음 (버퍼 1)
	cancel chan struct{}
	once   sync.Once
}

// Set 은 진행 줄 글을 바꿉니다.
func (j *TUIJob) Set(status string) {
	j.mu.Lock()
	j.status = status
	j.mu.Unlock()
	select {
	case j.wake <- struct{}{}:
	default:
	}
}

// Canceled 는 Ctrl+X(또는 시그널)로 취소를 요청하면 닫히는 채널입니다.
func (j *TUIJob) Canceled() <-chan struct{} { return j.cancel }

// IsCanceled 는 취소 요청이 있었는지 봅니다.
func (j *TUIJob) IsCanceled() bool {
	select {
	case <-j.cancel:
		return true
	default:
		return false
	}
}

func (j *TUIJob) doCancel() { j.once.Do(func() { close(j.cancel) }) }

func (j *TUIJob) text() string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.status
}

// TUI 는 결과 보기 화면 1개와 그 위에 뜨는 질문·입력·진행 줄입니다.
type TUI struct {
	nHost, nBad int // 결과에 나온 대상 수와 그중 실패 (제목 줄)
	env         tuiEnv
	restore     func()
	keys        chan tuiKey
	done        chan struct{}
	quit        bool
	closed      bool

	helpTop  int // 도움말 첫 줄 (화면보다 길 때 스크롤)
	title    string
	vgs      []VendorGroups
	text     []string
	textMode bool
	vi, gi   int  // 선택한 벤더·관리망 그룹
	inGroup  bool // ←→ 가 움직이는 줄: false 벤더 줄, true 관리망 그룹 줄 (Enter 로 들어가고 q/Esc 로 나옴)
	filter   rune // tuiFilterAll ...
	top      int  // 본문 첫 줄 위치
	refKey   bool // r 키(기준 다시 선택)를 받음
	xKey     bool // x 키(모델이 다른 비교)를 받음
	cKey     bool // c 키(대표서버 묶음별 다시 고르기)를 받음
	pKey     bool // p 키(프로파일에 설정 추가)를 받음 — 탭 상태가 아니라 전체 설정, 0번 보기 탭에서만 동작
	quitArm  bool // 벤더 줄에서 q 를 한 번 눌러 종료 확인 중 (다음 q 면 종료, 다른 키면 취소)
	tabOut   bool // 기준 고르기·입력 중 Tab 으로 빠져나옴 (TakeTabOut 으로 읽고 지움)
	abortKey bool // 체크 목록에서 Ctrl+X 로 나옴 (TakeAbort 로 읽고 지움 — Esc 는 한 단계 뒤로라 켜지지 않음)
	bodyH    int  // 마지막으로 그린 본문 높이 (PgUp/PgDn 단위)
	help     bool
	msg      string
	stage    int // 맨 위 단계 줄의 지금 단계 (1 대상 … 5 수정, 0 이면 줄을 그리지 않음)
	prompt   *tuiPrompt
	job      *TUIJob

	tabs  []string      // 보기 탭 이름 (2개 이상이면 줄을 그리고 Tab 으로 전환)
	ti    int           // 지금 보기 탭
	saved []tuiResState // 보기 탭마다 저장한 결과 보기 상태 (지금 탭 것은 위 필드에 있음)

	resTitle string // 글 보기(SetText)로 바꾸기 전 결과 보기 제목·스크롤 (SwitchTab 이 되돌림)
	resTop   int

	last string        // 마지막으로 보낸 화면 (같으면 다시 보내지 않음, 화면을 지우면 "")
	gen  int           // vgs 를 바꿀 때마다 늘림 (표 캐시 무효화)
	tc   tuiTableCache // 지금 그룹·필터의 표 (키마다 전체 줄을 다시 만들지 않게)
}

// tuiTableCache 는 지금 보는 표의 행·칸 너비입니다. 행·건수는 (gen, 벤더, 그룹, 필터)가 바뀔 때만,
// 칸 너비·머리 줄은 화면 폭·색이 바뀔 때만 다시 만들고, 그릴 때는 보이는 줄만 tuiTableRow 로 만든다.
type tuiTableCache struct {
	http         []uitext.HTTPHit // 이 표에 나온 HTTP 오류 코드
	valid        bool
	gen, vi, gi  int
	filter       rune
	head         []string
	rows         [][]tuiSeg
	ok, diff, na int
	reboot       string // 재부팅하면 바뀔 값 요약 (rebootSummary, 없으면 "")
	cwValid      bool
	w            int
	color        bool
	cw           []int
	headLine     string
}

// tuiResState 는 보기 탭 1개의 결과 보기 상태입니다.
type tuiResState struct {
	title       string
	vgs         []VendorGroups
	vi, gi, top int
	inGroup     bool
	filter      rune
	refKey      bool
	xKey        bool
	cKey        bool
}

// tuiOpen 은 raw 모드·대체 화면으로 들어가고 키 읽기를 시작합니다. raw 모드 실패면 아무것도 쓰지 않고 오류.
func tuiOpen(env tuiEnv) (*TUI, error) {
	restore, err := env.MakeRaw()
	if err != nil {
		if env.Close != nil {
			env.Close()
		}
		return nil, err
	}
	io.WriteString(env.Out, tuiEnterScreen)
	u := &TUI{env: env, restore: restore, keys: make(chan tuiKey, 256), done: make(chan struct{}), filter: tuiFilterAll}
	_, h := env.Size()
	u.bodyH = tuiMaxInt(h-8, 1)
	setPaceTUI(true)
	go u.readKeys()
	return u, nil
}

// tuiOpenTTY 는 제어 터미널(/dev/tty)로 TUI 를 엽니다. 표준입력이 파이프여도 키는 터미널에서 받는다.
// SIGINT/SIGTERM/SIGHUP 을 받으면 메서드가 돌아오고(Quit) 호출한 쪽의 Close 가 터미널을 되돌린다.
func tuiOpenTTY() (*TUI, error) {
	env, err := tuiTTYEnv()
	if err != nil {
		return nil, err
	}
	return tuiOpen(env)
}

func tuiTTYEnv() (tuiEnv, error) {
	f, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return tuiEnv{}, err
	}
	// f.Fd() 는 파일을 블로킹 모드로 바꿔 Close 가 읽기를 깨우지 못하게 하므로 SyscallConn 으로 fd 만 얻는다
	fd := -1
	if rc, err := f.SyscallConn(); err == nil {
		rc.Control(func(p uintptr) { fd = int(p) })
	}
	if fd < 0 || !ttyIsTerminal(fd) {
		f.Close()
		return tuiEnv{}, errors.New("터미널이 아닙니다")
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, tuiQuitSignals()...)
	winch := make(chan os.Signal, 1)
	tuiNotifyResize(winch)
	return tuiEnv{
		In:      f,
		Out:     f,
		Size:    func() (int, int) { return tuiTermSize(fd) },
		MakeRaw: func() (func(), error) { return tuiMakeRaw(fd) },
		Signals: sig,
		Resize:  winch,
		Color:   os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb",
		Close: func() {
			signal.Stop(sig)
			signal.Stop(winch)
			f.Close()
		},
		Reopen: tuiTTYEnv,
	}, nil
}

// Suspend 는 화면과 키 입력을 터미널에 돌려준 채 fn 을 부르고(다른 프로그램이 터미널을 씀), 끝나면 화면을 다시 엽니다.
// 보던 결과·탭·위치는 그대로입니다. 다시 열지 못하면 오류이고 그 뒤로는 닫힌 화면입니다 (Quit).
func (u *TUI) Suspend(fn func()) error {
	if u.env.Reopen == nil {
		fn()
		return nil
	}
	old := u.env
	u.Close()
	fn()
	env, err := old.Reopen()
	if err == nil {
		env.Ready = old.Ready
		var restore func()
		if restore, err = env.MakeRaw(); err == nil {
			io.WriteString(env.Out, tuiEnterScreen)
			u.env, u.restore, u.closed, u.last = env, restore, false, ""
			u.keys, u.done = make(chan tuiKey, 256), make(chan struct{})
			setPaceTUI(true)
			go u.readKeys()
			return nil
		}
		if env.Close != nil {
			env.Close()
		}
	}
	u.quit = true
	return err
}

// Close 는 대체 화면을 나가고 터미널을 되돌립니다. 여러 번 불러도 된다.
func (u *TUI) Close() {
	if u.closed {
		return
	}
	u.closed = true
	setPaceTUI(false)
	close(u.done)
	io.WriteString(u.env.Out, tuiLeaveScreen)
	u.restore()
	io.WriteString(u.env.Out, takeFileNote(true)) // 화면을 닫은 뒤에도 명령을 복사할 수 있게
	if u.env.Close != nil {
		u.env.Close()
	}
}

// Quit 은 시그널을 받았거나 입력이 끝났는지 봅니다.
func (u *TUI) Quit() bool { return u.quit }

func (u *TUI) readKeys() {
	in, keys, done := u.env.In, u.keys, u.done // Suspend 가 새 것으로 바꿔도 이 goroutine 은 처음 것만 본다
	buf := make([]byte, 4096)
	inPaste := false // 붙여넣기 시작~끝 표시 사이 (읽기 덩어리를 넘어 유지)
	var pending []byte
	for {
		n, err := in.Read(buf)
		data := append(pending, buf[:n]...)
		pending = nil
		if i := tuiIncompleteTail(data, inPaste); i >= 0 && err == nil { // 읽기 경계에서 잘린 ESC 시퀀스는 다음 읽기와 이어 파싱
			pending = append([]byte(nil), data[i:]...)
			data = data[:i]
		}
		ks := tuiParseKeys(data)
		for i, k := range ks {
			switch k.k {
			case tkPasteStart:
				inPaste = true
				continue
			case tkPasteEnd:
				inPaste = false
				continue
			}
			// 붙여넣기 표시 안에 있거나, 같은 덩어리에서 뒤에 키가 더 있으면 붙여넣기로 본다 (표시를 안 보내는 터미널용)
			k.paste = inPaste || i < len(ks)-1
			select {
			case keys <- k:
			case <-done:
				return
			}
		}
		if err != nil {
			select {
			case keys <- tuiKey{k: tkEOF}:
			case <-done:
			}
			return
		}
	}
}

// ---- 내용 ----

// SetResults 는 지금 보기 탭의 결과 보기 내용을 바꿉니다 (r 키 끔). 앞에 결과가 있었으면 보던 벤더·그룹 이름과 필터를
// 새 결과에서 같은 이름으로 찾아 그대로 두고(없으면 처음으로) 스크롤은 같은 그룹일 때만 유지합니다. 앞이 비어 있었으면 모두 처음으로.
func (u *TUI) SetResults(title string, vgs []VendorGroups) {
	var pv, pg string
	keep := false
	if g := u.group(); g != nil { // 앞 결과가 있을 때만 위치를 기억 (글 보기 중이어도 vi·gi 는 결과 보기 것)
		pv, pg, keep = u.vgs[u.vi].Vendor, g.Name, true
	}
	pf, pin, ptop := u.filter, u.inGroup, u.top
	if u.textMode {
		ptop = u.resTop
	}
	u.title, u.vgs, u.text, u.textMode = title, vgs, nil, false
	u.nHost, u.nBad = hostCounts(vgs)
	u.vi, u.gi, u.top, u.filter, u.inGroup, u.refKey, u.xKey, u.cKey = 0, 0, 0, tuiFilterAll, false, false, false, false
	if keep {
		u.filter = pf
		for i, vg := range vgs {
			if vg.Vendor != pv {
				continue
			}
			u.vi = i
			for j, g := range vg.Groups {
				if g.Name == pg {
					u.gi, u.top = j, ptop
					u.inGroup = pin && len(vgs) > 1 && len(vg.Groups) > 1
					break
				}
			}
			break
		}
	}
	u.gen++
	if u.top > 0 {
		u.clampTop()
	}
}

// SetStage 는 맨 위 단계 줄의 지금 단계입니다 (1 대상, 2 프로파일, 3 조회, 4 결과, 5 수정. 0 이면 줄을 그리지 않음).
// 바꾸기 전까지 그대로 유지된다.
func (u *TUI) SetStage(stage int) {
	if u != nil { // 화면 없이 부르는 시험(수정 단계 입구)용
		u.stage = stage
	}
}

// subActive 는 두 번째 줄(관리망·태그 그룹)이 지금 움직이는 줄인지입니다: Enter 로 들어간 경우(inGroup)이거나,
// 벤더가 하나뿐이고 그 벤더에 그룹이 둘 이상이라 처음부터 두 번째 줄을 움직이는 경우.
func (u *TUI) subActive() bool {
	return u.inGroup || (len(u.vgs) == 1 && len(u.vgs[0].Groups) > 1)
}

// SetRefKey 는 지금 보기 탭에서 r 키(Browse → TUIRef)를 받을지 정합니다.
func (u *TUI) SetRefKey(on bool) { u.refKey = on }

// SetXKey 는 지금 보기 탭에서 x 키(Browse → TUIXModel)를 받을지 정합니다.
func (u *TUI) SetXKey(on bool) { u.xKey = on }

// SetPickKey 는 지금 보기 탭에서 c 키(Browse → TUIPick, 대표서버를 묶음별로 다시 고르기)를 받을지 정합니다.
func (u *TUI) SetPickKey(on bool) { u.cKey = on }

// SetProfileKey 는 0번 보기 탭(프로파일 점검)의 결과 보기에서 p 키(Browse → TUIProfAdd)를 받을지 정합니다.
func (u *TUI) SetProfileKey(on bool) { u.pKey = on }

// profKeyActive 는 지금 p 키(프로파일에 설정 추가)를 받는 화면인지입니다.
func (u *TUI) profKeyActive() bool { return u.pKey && u.ti == 0 && !u.textMode }

// SetTabs 는 결과 보기 위의 보기 탭입니다 (지금 내용은 0번 탭, 다른 탭은 빈 결과 보기로 시작).
func (u *TUI) SetTabs(names []string) {
	u.tabs, u.ti, u.saved = names, 0, make([]tuiResState, len(names))
}

// Tab 은 지금 보기 탭 번호입니다.
func (u *TUI) Tab() int { return u.ti }

// TakeTabOut 은 직전 Choose·InputLine 이 Tab 으로 끝났는지 알려 주고 표시를 지웁니다 (true 면 부르는 쪽이 다른 화면 탭으로 간다).
func (u *TUI) TakeTabOut() bool {
	t := u.tabOut
	u.tabOut = false
	return t
}

// TakeAbort 는 직전 ChooseMulti 가 Ctrl+X(전체 취소)로 끝났는지 알려 주고 표시를 지웁니다 (Esc 는 한 단계 뒤로 — false).
func (u *TUI) TakeAbort() bool {
	if u == nil {
		return false
	}
	a := u.abortKey
	u.abortKey = false
	return a
}

// SwitchTab 은 지금 결과 보기 상태를 저장하고 i 번 보기 탭의 상태로 바꿉니다 (글 보기였어도 결과 보기로 돌아감).
func (u *TUI) SwitchTab(i int) {
	if i < 0 || i >= len(u.tabs) {
		return
	}
	if u.textMode { // 미리보기 등 글 보기에서 돌아오면 결과 보기 제목·스크롤을 되돌린다
		u.title, u.top = u.resTitle, u.resTop
	}
	if i != u.ti {
		u.saved[u.ti] = tuiResState{u.title, u.vgs, u.vi, u.gi, u.top, u.inGroup, u.filter, u.refKey, u.xKey, u.cKey}
		s := u.saved[i]
		if s.title == "" {
			s.title, s.filter = u.tabs[i], tuiFilterAll
		}
		u.ti = i
		u.title, u.vgs, u.vi, u.gi, u.top, u.inGroup, u.filter, u.refKey, u.xKey, u.cKey = s.title, s.vgs, s.vi, s.gi, s.top, s.inGroup, s.filter, s.refKey, s.xKey, s.cKey
		u.gen++
	}
	u.text, u.textMode = nil, false
}

// SetText 는 글 줄 보기로 바꿉니다 (탭·필터 없음, 스크롤만).
func (u *TUI) SetText(title string, lines []string) {
	if !u.textMode {
		u.resTitle, u.resTop = u.title, u.top
	}
	u.title, u.text, u.textMode = uiText(title), uiLines(lines), true
	u.top = 0
}

// SetMessage 는 맨 아래 안내 줄입니다 (다음 키를 누르면 지워진다).
func (u *TUI) SetMessage(msg string) { u.msg = uiText(msg) }

// ---- 루프 ----

// run 은 화면을 그리고 키·tick·진행 줄 변경·창 크기 변경·시그널을 기다립니다. handle 이 true 를 돌려주거나
// stop 이 닫히거나 시그널·입력 끝(u.quit)이면 돌아옵니다.
func (u *TUI) run(handle func(k tuiKey) bool, tick <-chan time.Time, wake <-chan struct{}, stop <-chan struct{}) {
	if u.quit {
		return
	}
	u.draw()
	if u.env.Ready != nil {
		u.env.Ready()
	}
	for {
		select {
		case k := <-u.keys:
			if u.key(k, handle) {
				return
			}
			// 이미 들어와 쌓인 키는 처리한 뒤 한 번만 그린다: 여러 줄 붙여넣기는 모든 키, 그 밖에는 방향키를
			// 누르고 있을 때처럼 스크롤 키가 이어질 때만 (스크롤이 아닌 키를 처리하면 바로 그려서 안내 줄이 보이게).
			// 끝없이 들어와도 tuiKeyBatch 개마다는 그린다.
			for n, more := 0, tuiScrollKey(k) || (u.prompt != nil && u.prompt.kind == tpLines); more && n < tuiKeyBatch; n++ {
				select {
				case k = <-u.keys:
					more = tuiScrollKey(k) || (u.prompt != nil && u.prompt.kind == tpLines)
					if !more { // 스크롤이 아닌 키는 지금까지 움직인 화면을 그린 뒤 처리 (키마다 그리던 때와 같은 순서)
						u.draw()
					}
					if u.key(k, handle) {
						return
					}
				default:
					more = false
				}
			}
		case <-tick:
		case <-wake:
		case <-stop:
			return
		case <-u.env.Resize: // 이전 프레임이 reflow 된 채로 남지 않게 지우고 새 크기로 다시 그림
			io.WriteString(u.env.Out, "\x1b[2J")
			u.last = ""
		case <-u.env.Signals:
			u.quit = true
			return
		}
		u.draw()
	}
}

// tuiScrollKey 는 누르고 있으면 반복해 들어오는 이동 키입니다 (↑↓ PgUp PgDn).
func tuiScrollKey(k tuiKey) bool {
	return k.k == tkUp || k.k == tkDown || k.k == tkPgUp || k.k == tkPgDn
}

// key 는 공통 키(입력 끝·도움말 닫기·Ctrl+C/Ctrl+Z)를 처리하고 나머지를 handle 에 넘깁니다.
func (u *TUI) key(k tuiKey, handle func(tuiKey) bool) bool {
	if k.k == tkEOF {
		u.quit = true
		return true
	}
	if u.help { // 도움말: 이동 키는 스크롤, 그 밖의 아무 키로 닫힘 (그 키는 버린다)
		_, h := u.env.Size()
		page := tuiMaxInt(h-2, 1)
		n := u.helpTop
		switch k.k {
		case tkUp:
			n--
		case tkDown:
			n++
		case tkPgUp:
			n -= page
		case tkPgDn:
			n += page
		case tkHome:
			n = 0
		case tkEnd:
			n = len(tuiHelpLines())
		default:
			u.help, u.helpTop = false, 0
			return false
		}
		u.helpTop = tuiMaxInt(tuiMinInt(n, len(tuiHelpLines())-page), 0)
		return false
	}
	if k.isRune(tuiCtrlC, tuiCtrlZ) {
		u.msg = "종료는 q 를 두 번 누르세요"
		if u.prompt != nil || u.job != nil {
			u.msg = "취소는 Ctrl+X 를 누르세요"
		}
		return false
	}
	u.msg = ""
	if u.job == nil {
		hideFileGuide()
	}
	return handle(k)
}

func (u *TUI) tick(d time.Duration) (<-chan time.Time, func()) {
	if u.env.Tick != nil {
		return u.env.Tick(d)
	}
	t := time.NewTicker(d)
	return t.C, t.Stop
}

// Browse 는 결과 보기 키 루프입니다: q 는 한 단계 뒤로 — 관리망 그룹 줄이면 벤더 줄로, 글 보기면 TUIQuit(돌아가기),
// 벤더 줄(맨 위)이면 종료 확인 안내를 띄우고 q 를 한 번 더 누르면 TUIQuit (Esc·다른 키는 확인 취소, 계속 보기).
// Esc 는 벤더 줄에서 끝내지 않는다. e → TUIEdit (결과 보기에서만), Tab/Shift+Tab → TUITab (보기 탭 2개 이상), r → TUIRef (SetRefKey 로 켠 보기).
func (u *TUI) Browse() TUIAction {
	act := TUIQuit
	u.quitArm = false
	defer func() { u.quitArm = false }()
	u.run(func(k tuiKey) bool {
		armed := u.quitArm
		u.quitArm = false // 종료 확인은 바로 다음 키 하나에만 (key() 가 안내 줄도 지움)
		switch {
		case k.isRune('q', 'Q') && !u.textMode && !u.inGroup:
			if armed {
				act = TUIQuit
				return true
			}
			u.quitArm, u.msg = true, tuiQuitConfirm
			return false
		case k.k == tkEsc && !u.textMode && !u.inGroup: // 맨 위의 Esc 는 종료 확인 취소만
			return false
		case k.k == tkEsc || k.isRune('q', 'Q'):
			if u.back() {
				return false
			}
			act = TUIQuit // 글 보기: 결과 보기로 돌아가기
			return true
		case k.k == tkEnter && u.textMode: // 글 보기: Enter 도 q/Esc 처럼 계속
			act = TUIQuit
			return true
		case k.isRune(tuiCtrlX):
			u.msg = "Ctrl+X 는 진행 중 작업 취소입니다 — 종료는 q 를 두 번 누르세요"
			return false
		case k.isRune('e', 'E') && !u.textMode:
			act = TUIEdit
			return true
		case (k.isRune(tuiTab) || k.k == tkBackTab) && !u.textMode && len(u.tabs) > 1:
			act = TUITab
			if u.subActive() { // 태그·관리망 줄에서 Tab 을 누른 사람에게: 화면은 바뀌지만 이동 키는 ←→ (SwitchTab 은 msg 를 지우지 않는다)
				u.msg = "Tab 은 화면 전환입니다 — " + u.subLabel() + " 이동은 ←→"
			}
			return true
		case k.isRune('r', 'R') && !u.textMode && u.refKey:
			act = TUIRef
			return true
		case k.isRune('x', 'X') && !u.textMode && u.xKey:
			act = TUIXModel
			return true
		case k.isRune('c', 'C') && !u.textMode && u.cKey:
			act = TUIPick
			return true
		case k.isRune('p', 'P') && u.profKeyActive():
			act = TUIProfAdd
			return true
		}
		u.navKey(k) // Ctrl+X 등 나머지는 무시
		return false
	}, nil, nil, nil)
	return act
}

// paceRune 은 동시 실행 수(pace.go)에 쓰는 키면 그 글자, 아니면 0 입니다.
func paceRune(k tuiKey) rune {
	switch k.k {
	case tkRune:
		return k.r
	case tkEnter:
		return paceEnter
	case tkEsc:
		return paceEsc
	}
	return 0
}

// Progress 는 fn 을 다른 goroutine 에서 돌리며 진행 줄을 보여 줍니다. 그동안 결과 보기 키는 그대로 동작하고
// Ctrl+X 는 취소 요청(j.Canceled 닫힘), q/Esc 는 관리망 그룹 줄에서 벤더 줄로 돌아가기만 하고 끝내지 않습니다
// (Tab·e·r 도 무시). fn 이 끝날 때까지 기다려 그 오류를 돌려줍니다.
func (u *TUI) Progress(title string, fn func(j *TUIJob) error) error {
	if j := via.Name(); j != "" {
		title += " · 경유 " + j
	}
	j := &TUIJob{status: title, wake: make(chan struct{}, 1), cancel: make(chan struct{})}
	if u.quit {
		j.doCancel()
	}
	fin := make(chan struct{})
	var err error
	var pv interface{}
	go func() {
		defer close(fin)
		defer func() { pv = recover() }()
		err = fn(j)
	}()
	u.job = j
	tick, stop := u.tick(tuiTickEvery)
	u.run(func(k tuiKey) bool {
		switch {
		case k.isRune(tuiCtrlX):
			j.doCancel()
			u.msg = "취소를 요청했습니다 — 작업이 멈추기를 기다리는 중"
		case paceRune(k) != 0 && paceKey(paceRune(k)):
		case (k.k == tkEsc || k.isRune('q', 'Q')) && u.back():
		case k.k == tkEsc || k.isRune('q', 'Q', 'e', 'E'):
			u.msg = "작업 중입니다 — 취소는 Ctrl+X"
		case (k.isRune(tuiTab) || k.k == tkBackTab) && len(u.tabs) > 1:
			u.msg = "조회 중에는 화면을 바꿀 수 없습니다 — 끝난 뒤 Tab (취소는 Ctrl+X)"
		default:
			u.navKey(k)
		}
		return false
	}, tick, j.wake, fin)
	stop()
	if u.quit {
		j.doCancel()
	}
	// 취소한 작업(진행 중 호스트)이 끝나기를 기다리는 동안에도 시그널을 받는다: 끝내는 중에 또 받으면
	// 기다리지 않고 터미널을 되돌린 뒤 바로 끝낸다 (시그널이 버려져 종료가 늦어지지 않게).
	for waiting := true; waiting; {
		select {
		case <-fin:
			waiting = false
		case <-u.env.Signals:
			if !u.quit { // 첫 시그널: 작업 취소 후 계속 기다림
				u.quit = true
				j.doCancel()
				continue
			}
			u.Close()
			tuiExit(tuiExitSignal)
		}
	}
	u.job = nil
	if pv != nil {
		panic(pv)
	}
	return err
}

// Ask 는 y/n 질문입니다. 방향키·PgUp/PgDn·Enter 로 뒤의 결과는 계속 볼 수 있다.
// 질문을 띄우기 전에 이미 들어와 쌓인 키는 버린다 (앞 화면에서 미리 친 y 가 확인으로 쓰이지 않게).
func (u *TUI) Ask(question string) TUIAnswer {
	u.drainKeys()
	ans := TUIAbort
	u.prompt = &tuiPrompt{kind: tpYesNo, title: uiText(question)}
	defer func() { u.prompt = nil }()
	u.run(func(k tuiKey) bool {
		switch {
		case k.isRune('y', 'Y'):
			ans = TUIYes
			return true
		case k.isRune('n', 'N'):
			ans = TUINo
			return true
		case k.isRune(tuiCtrlX) || k.k == tkEsc:
			ans = TUIAbort
			return true
		case k.k != tkRune || k.isRune(tuiTab):
			u.navKey(k)
		default:
			u.msg = "y 또는 n 을 누르세요 (취소 Ctrl+X)"
		}
		return false
	}, nil, nil, nil)
	return ans
}

// drainKeys 는 이미 들어와 쌓인 키를 버립니다 (입력 끝이면 Quit).
func (u *TUI) drainKeys() {
	for {
		select {
		case k := <-u.keys:
			if k.k == tkEOF {
				u.quit = true
			}
		default:
			return
		}
	}
}

// InputLine 은 한 줄 입력입니다 (Enter 확인, Ctrl+X/Esc 취소). 앞뒤 공백은 지운다.
func (u *TUI) InputLine(prompt, initial string) (string, bool) {
	return u.InputLineHelp(prompt, initial, nil)
}

// InputLineHelp 는 InputLine 에 제목 아래 회색 안내 줄(help)을 붙입니다.
func (u *TUI) InputLineHelp(prompt, initial string, help []string) (string, bool) {
	s, ok := u.inputLine(&tuiPrompt{kind: tpLine, title: prompt, buf: []rune(initial), help: help})
	if !ok {
		return "", false
	}
	return strings.TrimSpace(s), true
}

// InputSecret 은 비밀번호 한 줄 입력입니다 (InputLine 과 같은 키). 입력한 글자는 화면에 * 로만 보이고 반환값은 원문입니다
// (앞뒤 공백도 그대로). 키를 빠르게 치거나 붙여넣어도 받습니다 (TUI 는 둘을 구분하지 못함). 취소하면 ("", false).
func (u *TUI) InputSecret(prompt string) (string, bool) {
	return u.inputLine(&tuiPrompt{kind: tpLine, title: prompt, mask: true})
}

// inputLine 은 한 줄 입력 상자 p 를 띄워 Enter(확인)·Ctrl+X/Esc(취소)로 끝날 때까지 받습니다. 입력 원문을 돌려줍니다.
func (u *TUI) inputLine(p *tuiPrompt) (string, bool) {
	u.prompt = p
	defer func() { u.prompt = nil }()
	ok := false
	u.run(func(k tuiKey) bool {
		switch {
		case k.k == tkEnter:
			ok = true
			return true
		case k.isRune(tuiCtrlX) || k.k == tkEsc:
			return true
		case (k.isRune(tuiTab) || k.k == tkBackTab) && len(u.tabs) > 1:
			u.tabOut = true
			return true
		default:
			p.edit(k)
		}
		return false
	}, nil, nil, nil)
	s := string(p.buf)
	for i := range p.buf { // 비밀번호가 메모리에 남지 않게 지운다
		p.buf[i] = 0
	}
	if !ok {
		return "", false
	}
	return s, true
}

// InputLines 는 여러 줄 입력(붙여넣기)입니다: Enter 줄 추가, 빈 줄에서 Enter(또는 Ctrl+D) 완료, Backspace 지우기
// (빈 줄이면 앞 줄로), Esc 한 단계 뒤로(입력한 게 있으면 두 번), Ctrl+X 취소. 앞뒤 공백을 지운 빈 줄이 아닌 줄만 돌려준다.
func (u *TUI) InputLines(title string) ([]string, bool) {
	return u.InputLinesOpt(title, TUILinesOpt{})
}

// InputLinesTab 은 InputLines 와 같되 Tab 을 공백으로 넣습니다 (탭으로 나눈 "이름<Tab>값" 붙여넣기용 — 화면 탭으로 나가지 않음).
func (u *TUI) InputLinesTab(title string) ([]string, bool) {
	return u.InputLinesOpt(title, TUILinesOpt{TabText: true})
}

// TUILinesOpt 는 InputLinesOpt 의 선택 사항입니다.
type TUILinesOpt struct {
	TabText bool     // Tab 을 공백으로 넣음 (화면 탭으로 나가지 않음)
	Help    []string // 제목 아래 회색 안내 줄
	Initial []string // 미리 채워 둘 줄 (이전에 입력한 내용 — 빈 줄에서 Enter 만 쳐도 그대로 다시 제출됨)
}

// InputLinesOpt 는 여러 줄 입력입니다 (InputLines 와 같은 키). 붙여넣기 중의 빈 줄은 완료로 보지 않는다.
func (u *TUI) InputLinesOpt(title string, o TUILinesOpt) ([]string, bool) {
	tabText := o.TabText
	p := &tuiPrompt{kind: tpLines, title: title, help: o.Help, lines: append([]string(nil), o.Initial...)}
	u.prompt = p
	defer func() { u.prompt = nil }()
	ok := false
	escArmed := false // 방금 Esc 로 "버리려면 한 번 더" 안내를 띄운 상태
	push := func() {
		if s := strings.TrimSpace(string(p.buf)); s != "" {
			p.lines = append(p.lines, s)
		}
		p.buf = nil
	}
	u.run(func(k tuiKey) bool {
		armed := escArmed
		escArmed = false
		switch {
		case k.k == tkEnter:
			if strings.TrimSpace(string(p.buf)) == "" {
				if k.paste { // 붙여넣은 글 속의 빈 줄
					break
				}
				ok = true
				if p.lines == nil {
					p.lines = []string{}
				}
				return true
			}
			push()
		case k.isRune(tuiCtrlD):
			push()
			ok = true
			return true
		case k.isRune(tuiCtrlX):
			return true
		case k.k == tkEsc:
			switch {
			case k.paste: // 붙여넣은 글에 섞인 Esc 는 무시 (취소되면 안 됨)
				escArmed = armed
			case len(p.lines) == 0 && strings.TrimSpace(string(p.buf)) == "", armed:
				return true
			default:
				u.msg = "입력한 내용을 버리려면 Esc 를 한 번 더 누르세요 (계속 입력: 다른 키)"
				escArmed = true
			}
		case k.isRune(tuiTab) && tabText:
			p.buf = append(p.buf, ' ')
		case (k.isRune(tuiTab) || k.k == tkBackTab) && len(u.tabs) > 1:
			u.tabOut = true
			return true
		case k.isRune(tuiBackspace) && len(p.buf) == 0 && len(p.lines) > 0:
			p.buf = []rune(p.lines[len(p.lines)-1])
			p.lines = p.lines[:len(p.lines)-1]
		default:
			p.edit(k)
		}
		return false
	}, nil, nil, nil)
	if !ok {
		return nil, false
	}
	return p.lines, true
}

// Choose 는 목록 고르기입니다: ↑↓(k j) Enter, 숫자(번호가 더 길어질 수 없으면 바로 선택, 아니면 Enter),
// Esc/q/Ctrl+X 취소. 목록이 비면 바로 (-1, false).
func (u *TUI) Choose(title string, items []string) (int, bool) {
	if len(items) == 0 {
		return -1, false
	}
	p := &tuiPrompt{kind: tpChoose, title: title, items: items}
	u.prompt = p
	defer func() { u.prompt = nil }()
	pick := -1
	u.run(func(k tuiKey) bool {
		switch {
		case k.k == tkUp || k.isRune('k'):
			p.cur, p.num = tuiMaxInt(p.cur-1, 0), ""
		case k.k == tkDown || k.isRune('j'):
			p.cur, p.num = tuiMinInt(p.cur+1, len(items)-1), ""
		case k.k == tkHome:
			p.cur, p.num = 0, ""
		case k.k == tkEnd:
			p.cur, p.num = len(items)-1, ""
		case k.k == tkEnter:
			pick = p.cur
			return true
		case k.k == tkEsc || k.isRune('q', 'Q', tuiCtrlX):
			return true
		case (k.isRune(tuiTab) || k.k == tkBackTab) && len(u.tabs) > 1: // 화면 탭이 있으면 Tab 은 고르기를 접고 다른 화면으로
			u.tabOut = true
			return true
		case k.isRune(tuiBackspace) && p.num != "":
			p.num = p.num[:len(p.num)-1]
		case k.k == tkRune && k.r >= '0' && k.r <= '9':
			v, _ := strconv.Atoi(p.num + string(k.r))
			if v < 1 || v > len(items) {
				p.num = ""
				u.msg = fmt.Sprintf("1~%d 사이 번호를 누르세요", len(items))
				return false
			}
			p.num, p.cur = p.num+string(k.r), v-1
			if v*10 > len(items) { // 숫자를 더 붙일 수 없으면 바로 선택
				pick = p.cur
				return true
			}
		}
		return false
	}, nil, nil, nil)
	return pick, pick >= 0
}

// ChooseMulti 는 체크 목록 고르기입니다 (화면 전체를 씀 — 수백 줄이어도 스크롤만 한다, 검색·필터 없음).
// 체크는 모두 해제로 시작한다 (rows 의 Checked 는 쓰지 않음). 키: ↑↓(k j) PgUp/PgDn Home/End 이동 (묶음 머리·제외 줄 위도 지나감),
// Space 체크/해제 (머리·제외 줄은 체크되지 않음), a 지금 묶음 모두 선택, n 지금 묶음 모두 해제 (묶음 머리가 없으면 전체가 한 묶음),
// Enter 확정 (체크한 줄의 rows 번호를 돌려줌 — 하나도 안 골랐으면 빈 목록과 true), Esc/q 한 단계 뒤로 (nil, false),
// Ctrl+X 전체 취소 (nil, false, 직후 TakeAbort 가 true), Tab/Shift+Tab 은 화면 탭이 있으면 접고 TakeTabOut 이 true.
// rows 가 비었거나 u 가 nil 이면 바로 (nil, false).
func (u *TUI) ChooseMulti(title string, rows []TUIMultiRow, opt ...TUIMultiOpt) ([]int, bool) {
	if u == nil || len(rows) == 0 {
		return nil, false
	}
	var o TUIMultiOpt
	if len(opt) > 0 {
		o = opt[0]
	}
	rs := append([]TUIMultiRow(nil), rows...)
	first := 0
	for i := len(rs) - 1; i >= 0; i-- {
		rs[i].Checked = false
		if !rs[i].Group {
			first = i
		}
	}
	p := &tuiPrompt{kind: tpMulti, title: title, multi: rs, help: o.Help, cur: first, pageH: tuiMaxInt(len(rs), 1)}
	u.prompt = p
	u.abortKey = false
	defer func() { u.prompt = nil }()
	var picked []int
	ok := false
	u.run(func(k tuiKey) bool {
		switch {
		case k.k == tkUp || k.isRune('k'):
			p.cur = tuiMaxInt(p.cur-1, 0)
		case k.k == tkDown || k.isRune('j'):
			p.cur = tuiMinInt(p.cur+1, len(rs)-1)
		case k.k == tkPgUp:
			p.cur = tuiMaxInt(p.cur-tuiMaxInt(p.pageH, 1), 0)
		case k.k == tkPgDn:
			p.cur = tuiMinInt(p.cur+tuiMaxInt(p.pageH, 1), len(rs)-1)
		case k.k == tkHome:
			p.cur = 0
		case k.k == tkEnd:
			p.cur = len(rs) - 1
		case k.isRune(' '):
			switch r := &rs[p.cur]; {
			case r.Group:
				u.msg = "묶음 머리 줄은 체크하지 않습니다 (a 묶음 전체 선택)"
			case r.Disabled:
				u.msg = "자동 제외된 항목은 고를 수 없습니다: " + tuiMaxStr(r.Reason, "제외")
			default:
				r.Checked = !r.Checked
			}
		case k.isRune('a', 'A', 'n', 'N'):
			lo, hi := tuiMultiGroupRange(rs, p.cur)
			on := k.isRune('a', 'A')
			for i := lo; i < hi; i++ {
				if !rs[i].Group && !rs[i].Disabled {
					rs[i].Checked = on
				}
			}
		case k.k == tkEnter:
			picked = []int{}
			for i, r := range rs {
				if r.Checked {
					picked = append(picked, i)
				}
			}
			ok = true
			return true
		case k.isRune(tuiCtrlX):
			u.abortKey = true
			return true
		case k.k == tkEsc || k.isRune('q', 'Q'):
			return true
		case (k.isRune(tuiTab) || k.k == tkBackTab) && len(u.tabs) > 1: // 화면 탭이 있으면 Tab 은 접고 다른 화면으로
			u.tabOut = true
			return true
		}
		return false
	}, nil, nil, nil)
	if !ok {
		return nil, false
	}
	return picked, true
}

// tuiMultiGroupRange 는 cur 줄이 속한 묶음의 줄 범위 [lo, hi) 입니다: 가장 가까운 위쪽 묶음 머리 줄(cur 자신 포함)부터 다음 머리 줄 앞까지.
// 머리 줄이 없으면 전체가 한 묶음.
func tuiMultiGroupRange(rows []TUIMultiRow, cur int) (lo, hi int) {
	for i := cur; i >= 0; i-- {
		if rows[i].Group {
			lo = i
			break
		}
	}
	hi = len(rows)
	for i := lo + 1; i < len(rows); i++ {
		if rows[i].Group {
			hi = i
			break
		}
	}
	return
}

// edit 은 한 줄 편집 키입니다 (Backspace, 보이는 문자 추가).
func (p *tuiPrompt) edit(k tuiKey) {
	switch {
	case k.isRune(tuiBackspace):
		if len(p.buf) > 0 {
			p.buf = p.buf[:len(p.buf)-1]
		}
	case k.k == tkRune && k.r >= 0x20 && k.r != tuiBackspace:
		p.buf = append(p.buf, k.r)
	}
}

// ---- 결과 보기 키 ----

// navKey 는 결과 보기 이동(벤더·관리망 그룹·스크롤)·필터·도움말 키입니다. 보기 탭(Tab)·뒤로(q/Esc)는 부르는 쪽에서.
func (u *TUI) navKey(k tuiKey) {
	page := tuiMaxInt(u.bodyH, 1)
	switch {
	case k.isRune('?'):
		u.help = true
	case k.k == tkUp || k.isRune('k'):
		u.top--
	case k.k == tkDown || k.isRune('j'):
		u.top++
	case k.k == tkPgUp:
		u.top -= page
	case k.k == tkPgDn:
		u.top += page
	case k.k == tkHome || k.isRune('g'):
		u.top = 0
	case k.k == tkEnd || k.isRune('G'):
		u.top = u.bodyCount()
	case u.textMode || len(u.vgs) == 0:
	case k.k == tkEnter && !u.subActive(): // 벤더 안으로: 이제 ←→ 가 관리망 그룹을 움직인다
		if len(u.vgs[u.vi].Groups) > 1 {
			u.inGroup = true
		} else {
			u.msg = "이 벤더는 " + u.subLabel() + " 그룹이 하나뿐입니다"
		}
	case u.subActive() && k.k == tkLeft && u.gi > 0:
		u.gi, u.top = u.gi-1, 0
	case u.subActive() && k.k == tkRight && u.gi < len(u.vgs[u.vi].Groups)-1:
		u.gi, u.top = u.gi+1, 0
	case !u.subActive() && k.k == tkLeft && u.vi > 0:
		u.vi, u.gi, u.top = u.vi-1, 0, 0
	case !u.subActive() && k.k == tkRight && u.vi < len(u.vgs)-1:
		u.vi, u.gi, u.top = u.vi+1, 0, 0
	case k.isRune(tuiFilterAll, tuiFilterOK, tuiFilterDiff, tuiFilterNA, tuiFilterSum):
		u.filter, u.top = k.r, 0
	}
	u.clampTop()
}

// subLabel 은 두 번째 줄 이름입니다: 태그 그룹이면 "태그", 아니면 "관리망".
func (u *TUI) subLabel() string {
	if g := u.group(); g != nil && g.Vendor == tagGroupVendor {
		return tagGroupVendor
	}
	return "관리망"
}

// back 은 관리망 그룹 줄에서 벤더 줄로 한 단계 돌아갑니다 (돌아갔으면 true, 이미 맨 위 단계면 false).
func (u *TUI) back() bool {
	if u.textMode || !u.inGroup {
		return false
	}
	u.inGroup = false
	return true
}

func (u *TUI) clampTop() {
	maxTop := tuiMaxInt(u.bodyCount()-u.bodyH, 0)
	u.top = tuiMaxInt(tuiMinInt(u.top, maxTop), 0)
}

// group 은 선택한 관리망 그룹입니다 (결과가 없으면 nil).
func (u *TUI) group() *LineGroup {
	if u.vi >= len(u.vgs) || u.gi >= len(u.vgs[u.vi].Groups) {
		return nil
	}
	return &u.vgs[u.vi].Groups[u.gi]
}

// bodyCount 는 본문 줄 수입니다 (머리 줄 제외).
func (u *TUI) bodyCount() int {
	if u.textMode {
		return len(u.text)
	}
	if u.group() == nil {
		return 1
	}
	return len(u.table().rows)
}

// table 은 지금 그룹·필터의 표 캐시입니다 (그룹이 있을 때만 부른다).
func (u *TUI) table() *tuiTableCache {
	c := &u.tc
	if c.valid && c.gen == u.gen && c.vi == u.vi && c.gi == u.gi && c.filter == u.filter {
		return c
	}
	g := u.group()
	*c = tuiTableCache{valid: true, gen: u.gen, vi: u.vi, gi: u.gi, filter: u.filter}
	c.ok, c.diff, c.na = tuiCount(g.Lines)
	c.http = httpHits(tuiFilterLines(g.Lines, u.filter))
	c.reboot = rebootSummary(tuiCountReboot(g.Lines...))
	if u.filter == tuiFilterSum {
		c.head = tuiSummaryHead()
		for _, s := range tuiSummarize(*g) {
			c.rows = append(c.rows, tuiSummaryRow(s))
		}
	} else {
		c.head = tuiLineHead(g.Lines)
		for _, l := range tuiFilterLines(g.Lines, u.filter) {
			c.rows = append(c.rows, tuiLineRow(l))
		}
	}
	return c
}

// tableWidths 는 표 캐시에 화면 폭 w 의 칸 너비·머리 줄을 채웁니다.
func (u *TUI) tableWidths(w int) *tuiTableCache {
	c := u.table()
	if !c.cwValid || c.w != w || c.color != u.env.Color {
		c.cwValid, c.w, c.color = true, w, u.env.Color
		c.cw = tuiColWidths(w, c.head, c.rows, c.reboot != "")
		hs := make([]tuiSeg, len(c.head))
		for i, h := range fitHead(c.head, c.cw) {
			hs[i] = tuiSeg{h, tuiStBold}
		}
		c.headLine = tuiTableRow(c.color, w, c.cw, hs)
	}
	return c
}

// ---- 그리기 ----

func (u *TUI) draw() {
	w, h := u.env.Size()
	// 마지막 칸은 비워 둔다 (자동 줄바꿈 대기 상태에서 \x1b[K 가 마지막 글자를 지우지 않게)
	lines := u.frame(tuiMaxInt(w-1, 20), tuiMaxInt(h, 6))
	s := "\x1b[H" + strings.Join(lines, "\x1b[K\r\n") + "\x1b[K\x1b[J"
	if s == u.last { // 바뀐 것이 없으면 보내지 않는다 (조회 중 0.2초 tick 마다 같은 화면을 느린 ssh 로 다시 보내지 않게)
		return
	}
	u.last = s
	io.WriteString(u.env.Out, s)
}

// frame 은 화면 한 장(줄 목록)입니다: 머리(제목·탭·표 머리) + 본문(스크롤) + 꼬리(진행·질문·키 안내·안내 줄).
func (u *TUI) frame(w, h int) []string {
	color := u.env.Color
	if p := u.prompt; p != nil && p.kind == tpMulti { // 체크 목록은 결과 화면을 덮고 전체를 쓴다
		lines, bodyH, top := tuiMultiFrame(color, w, h, tuiMultiView{Title: p.title, Help: p.help, Rows: p.multi, Cur: p.cur, Top: p.top,
			Hints: u.hintItems(), Msg: u.msgLine(w)})
		p.pageH, p.top = bodyH, top
		return lines
	}
	if u.help {
		var out []string
		for i, l := range tuiHelpLines() {
			st := ""
			if i == 0 {
				st = tuiStBold
			}
			out = append(out, tuiSegLine(color, w, tuiSeg{l, st}))
		}
		if len(out) > h { // 화면보다 길면 ↑↓ 로 넘겨 본다
			end := tuiMinInt(u.helpTop+h-1, len(out))
			at := fmt.Sprintf(" 줄 %d-%d/%d   ↑↓ PgUp/PgDn 이동 · 다른 키 닫기", u.helpTop+1, end, len(out))
			out = append(append([]string(nil), out[u.helpTop:end]...), tuiSegLine(color, w, tuiSeg{at, tuiStCyan}))
		}
		return out
	}
	// 본문은 줄 수(n)와 i 번째 줄 그리기(row)로만 두고 보이는 줄만 그린다 (50대 전체 설정 비교처럼 줄이 많아도 키가 밀리지 않게)
	var head []string
	var n int
	var row func(i int) string
	g := u.group()
	act := u.subActive() // 두 번째 줄이 움직이는 줄 (Enter 로 들어갔거나 벤더가 하나뿐일 때)
	if !u.textMode && len(u.tabs) > 1 {
		tail := "Tab: 화면 전환 (" + u.subLabel() + " 이동은 Enter 후 ←→)"
		if act && !u.inGroup {
			tail = "Tab: 화면 전환 (" + u.subLabel() + " 이동은 ←→)"
		}
		head = append(head, tuiTabsLine(color, w, "화면", u.tabs, u.ti, tail, false))
	}
	switch {
	case u.textMode:
		n = len(u.text)
		row = func(i int) string { return tuiSegLine(color, w, tuiSeg{u.text[i], ""}) }
	case g == nil:
		n = 1
		row = func(int) string { return " (결과 없음)" }
	default:
		names := make([]string, len(u.vgs))
		for i, vg := range u.vgs {
			names[i] = tuiDash(vg.Vendor)
		}
		sub := u.subLabel() // 태그 그룹: 두 번째 줄 탭은 관리망이 아니라 태그 이름
		vtail := ""
		if !act && len(u.vgs[u.vi].Groups) > 1 {
			vtail = "Enter: 아래 " + sub + " 줄로"
		}
		head = append(head, tuiTabsLine(color, w, "벤더", names, u.vi, vtail, !act))
		hosts := fmt.Sprintf("호스트 %d대", len(g.Hosts))
		if gs := u.vgs[u.vi].Groups; len(gs) > 1 {
			gtail := hosts
			if act {
				gtail += " · ←→ " + sub + " 이동"
				if u.inGroup {
					gtail += " · q/Esc 벤더 줄로"
				}
			}
			gn := make([]string, len(gs))
			for i, x := range gs {
				gn[i] = tuiDash(x.Name)
			}
			head = append(head, tuiTabsLine(color, w, sub, gn, u.gi, gtail, act))
		} else {
			head = append(head, tuiSegLine(color, w, tuiSeg{"   " + sub + "  ", tuiStBold}, tuiSeg{tuiDash(g.Name), ""}, tuiSeg{"   " + hosts, tuiStGray}))
		}
		c := u.tableWidths(w)
		head = append(head, c.headLine)
		n = len(c.rows)
		row = func(i int) string { return tuiTableRow(color, w, c.cw, c.rows[i]) }
	}
	foot := u.footLines(w, h)
	var out []string
	if u.stage >= 1 && u.stage <= len(tuiStages) { // 맨 위 단계 줄은 본문 높이에서 한 줄을 가져간다
		out = append(out, tuiStageLine(color, w, u.stage))
	}
	bodyH := tuiMaxInt(h-1-len(out)-len(head)-len(foot), 1)
	u.bodyH = bodyH
	u.clampTop()
	end := tuiMinInt(u.top+bodyH, n)
	out = append(out, u.titleLine(w, g, n, end))
	out = append(out, head...)
	for i := u.top; i < end; i++ {
		out = append(out, row(i))
	}
	for i := end - u.top; i < bodyH; i++ { // 꼬리가 맨 아래에 붙도록 빈 줄
		out = append(out, "")
	}
	out = append(out, foot...)
	if len(out) > h {
		out = out[:h]
	}
	return out
}

// titleLine 은 " 제목   [보기: 전체]  OK 3  difference 1  N/A 0   줄 1-20/45" 입니다.
func (u *TUI) titleLine(w int, g *LineGroup, n, end int) string {
	segs := []tuiSeg{{" " + u.title, tuiStBold}}
	if !u.textMode && g != nil {
		c := u.table()
		segs = append(segs, tuiSeg{"   [보기: " + tuiFilterName(u.filter) + "]  ", tuiStCyan})
		segs = append(segs, tuiCountSegs(c.ok, c.diff, c.na)...)
		if c.reboot != "" {
			segs = append(segs, tuiSeg{"  " + c.reboot, tuiStYellow})
		}
	}
	if n > 0 {
		segs = append(segs, tuiSeg{fmt.Sprintf("   줄 %d-%d/%d", u.top+1, end, n), tuiStGray})
	}
	if uiKO && !u.textMode && g != nil {
		if all, bad := u.nHost, u.nBad; all > 0 {
			segs = append(segs, tuiSeg{fmt.Sprintf("   대상 %d대 · 점검 %d · 실패 %d", all, all-bad, bad), ""})
		}
	}
	return tuiSegLine(u.env.Color, w, segs...)
}

// footLines 는 진행 줄 · 질문·입력 상자 · 키 안내 · 안내 줄입니다.
func (u *TUI) footLines(w, h int) []string {
	color := u.env.Color
	out := append(u.httpNotes(w, h), tuiRule(color, w)) // HTTP 코드 설명(있을 때만) + 본문과 꼬리 사이 구분선
	if g := fileGuide(); len(g) > 0 && h >= 18 {        // 동시 실행 수가 막혔을 때 올리는 방법 (조회가 끝난 뒤 키를 누르면 사라짐)
		for _, l := range g {
			out = append(out, tuiSegLine(color, w, tuiSeg{" " + l, tuiStYellow}))
		}
	}
	if u.job != nil {
		out = append(out, tuiSegLine(color, w, tuiSeg{" [진행] ", tuiStCyan}, tuiSeg{u.job.text(), tuiStYellow}))
	}
	if u.prompt != nil {
		out = append(out, u.promptLines(w, h)...)
	}
	out = append(out, tuiWrapItems(color, w, u.hintItems())...)
	out = append(out, u.msgLine(w))
	return out
}

// httpNotes 는 지금 화면에 나온 HTTP 오류 코드의 뜻입니다 (오른쪽 아래, 100칸보다 좁으면 왼쪽). 오류가 없으면 빈 목록이라 자리를 차지하지 않습니다.
func (u *TUI) httpNotes(w, h int) []string {
	if !uiKO || u.prompt != nil && u.prompt.kind == tpMulti {
		return nil
	}
	var hits []uitext.HTTPHit
	if u.textMode {
		hits = uitext.Count(true, u.text...) // 글 보기에서 HTTP 번호가 나오는 것은 값을 바꾼 결과뿐
	} else if u.group() != nil {
		hits = u.table().http
	}
	if h < 20 && len(hits) > 1 { // 화면이 낮으면 본문이 먼저
		hits = hits[:1]
	}
	return httpNoteLines(u.env.Color, w, hits)
}

// msgLine 은 맨 아래 안내 줄입니다: " [안내] 글" (노랑 굵게), 오류·실패·없음 안내는 " [!] 글" (앞 표시만 빨강 굵게).
// 줄에만 표시를 붙일 뿐 u.msg 는 그대로다.
func (u *TUI) msgLine(w int) string {
	if u.msg == "" {
		return " "
	}
	for _, k := range []string{"오류", "실패", "찾을 수 없", "없습니다"} {
		if strings.Contains(u.msg, k) {
			return tuiSegLine(u.env.Color, w, tuiSeg{" ", ""}, tuiSeg{"[!] ", tuiStRedBold}, tuiSeg{u.msg, tuiStYellowBold})
		}
	}
	return tuiSegLine(u.env.Color, w, tuiSeg{" [안내] " + u.msg, tuiStYellowBold})
}

// hintItems 는 키 안내 항목입니다. "[이동]" 처럼 대괄호로 싼 공백 없는 항목은 그룹 이름 표시이고 (tuiWrapItems 가 흐리게 그린다),
// 나머지는 "키 설명" 항목입니다. 결과 보기는 [이동] [보기] [작업] 순, 질문·입력은 [입력], 조회 중은 [이동] [보기] [진행].
func (u *TUI) hintItems() []string {
	if p := u.prompt; p != nil {
		var h []string
		switch p.kind {
		case tpYesNo:
			h = []string{"y 예", "n 아니오", "Ctrl+X 취소", "↑↓/PgUp/PgDn 결과 보기"}
		case tpLine:
			h = []string{"Enter 확인", "Backspace 지우기", "Ctrl+X 취소"}
			if len(u.tabs) > 1 {
				h = append(h, "Tab 다른 화면")
			}
		case tpLines:
			h = []string{"Enter 줄 추가", "빈 줄에서 Enter 완료", "Backspace 지우기", "Esc 뒤로", "Ctrl+X 취소"}
		case tpChoose:
			h = []string{"↑↓ 이동", "Enter 선택", "숫자 바로 선택", "Esc 취소"}
			if len(u.tabs) > 1 {
				h = append(h, "Tab 다른 화면")
			}
		}
		if p.kind == tpMulti { // 결과 보기와 같은 [이동] [작업] 이름 표시
			h = []string{"[이동]", "↑↓ 한 줄", "PgUp/PgDn 페이지", "Home/End 처음·끝"}
			if len(u.tabs) > 1 {
				h = append(h, "Tab 다른 화면")
			}
			return append(h, "[작업]", "Space 체크", "a 묶음 전체 선택", "n 묶음 전체 해제", "Enter 확정", "Esc 뒤로", "Ctrl+X 전체 취소")
		}
		if h != nil {
			return append([]string{"[입력]"}, h...)
		}
	}
	mv := []string{"[이동]"}
	quit := "q 두 번 종료" // 맨 위(벤더 줄)는 종료 확인
	if u.textMode {
		quit = "Enter/q 계속"
	} else {
		if len(u.tabs) > 1 && u.job == nil { // 지금 단계(벤더 줄 / 두 번째 줄)의 키를 앞에
			mv = append(mv, "Tab 화면 전환")
		}
		switch {
		case u.subActive():
			mv = append(mv, "←→ "+u.subLabel())
			if u.inGroup {
				quit = "q/Esc 벤더로"
			}
		case len(u.vgs) > 0:
			mv = append(mv, "←→ 벤더")
			if u.vi < len(u.vgs) && len(u.vgs[u.vi].Groups) > 1 {
				mv = append(mv, "Enter "+u.subLabel()+" 고르기")
			}
		}
	}
	out := append(mv, "↑↓ 한 줄", "PgUp/PgDn 페이지")
	if !u.textMode {
		out = append(out, "[보기]", "a 전체", uiPick("o 정상만", "o OK만"), uiPick("f 다름만", "f difference만"), uiPick("n 확인 불가만", "n N/A만"), "s 요약")
	}
	if u.job != nil {
		out = append(out, "[진행]")
		if u.inGroup {
			out = append(out, quit)
		}
		if top := paceTop(); top > 0 {
			out = append(out, fmt.Sprintf("+/- 동시 수(최대 %d)", top), "숫자+Enter 동시 수 지정")
		}
		return append(out, "Ctrl+X 작업 취소", "? 도움말")
	}
	out = append(out, "[작업]")
	if !u.textMode { // 미리보기·설정 결과 같은 글 보기에서는 e 가 수정 단계로 가지 않는다 (Browse)
		if u.refKey {
			out = append(out, "r 기준 다시 선택")
		}
		if u.xKey {
			out = append(out, "x 모델 다른 비교")
		}
		if u.cKey {
			out = append(out, "c 대표서버 바꾸기")
		}
		if u.profKeyActive() {
			out = append(out, "p 프로파일 추가")
		}
		out = append(out, "e 수정 메뉴")
	}
	return append(out, "? 도움말", quit)
}

// promptLines 는 질문·입력 상자 줄입니다 (여러 줄 입력·고르기는 화면 높이의 1/3·1/2 까지).
func (u *TUI) promptLines(w, h int) []string {
	color := u.env.Color
	p := u.prompt
	switch p.kind {
	case tpYesNo:
		return []string{tuiSegLine(color, w, tuiSeg{" ", ""}, tuiSeg{"[질문] ", tuiStCyan}, tuiSeg{p.title + " [y/n] ", "1;33"})}
	case tpLine:
		lead := " [입력] " + p.title + ": "
		shown := string(p.buf)
		if p.mask {
			shown = strings.Repeat("*", len(p.buf))
		}
		out := []string{tuiSegLine(color, w, tuiSeg{" [입력] ", tuiStCyan}, tuiSeg{p.title + ": ", tuiStBold}, tuiSeg{tuiTail(shown, w-tuiStrWidth(lead)-1) + "_", ""})}
		return append(out, u.helpLines(w)...) // 입력 줄 아래에 안내 (한 줄 입력은 제목과 입력이 한 줄이라)
	case tpLines:
		out := []string{tuiSegLine(color, w, tuiSeg{" [입력] ", tuiStCyan}, tuiSeg{fmt.Sprintf("%s  (%d줄 입력됨)", p.title, len(p.lines)), tuiStBold})}
		out = append(out, u.helpLines(w)...)
		k := tuiMaxInt(h/3-2-len(p.help), 1)
		from := tuiMaxInt(len(p.lines)-k, 0)
		for _, l := range p.lines[from:] {
			out = append(out, tuiSegLine(color, w, tuiSeg{"   " + l, ""}))
		}
		return append(out, tuiSegLine(color, w, tuiSeg{" > ", tuiStCyan}, tuiSeg{tuiTail(string(p.buf), w-4) + "_", ""}))
	}
	// tpChoose
	t := p.title
	if p.num != "" {
		t += "  번호: " + p.num
	}
	out := []string{tuiSegLine(color, w, tuiSeg{" ", ""}, tuiSeg{"[질문] ", tuiStCyan}, tuiSeg{t, tuiStBold})}
	k := tuiMinInt(len(p.items), tuiMaxInt(h/2-1, 3))
	from := tuiMaxInt(tuiMinInt(p.cur-k/2, len(p.items)-k), 0)
	for i := from; i < from+k && i < len(p.items); i++ {
		item := fmt.Sprintf("%2d) %s", i+1, p.items[i])
		switch {
		case i == p.cur && color:
			out = append(out, tuiSegLine(color, w, tuiSeg{"   ", ""}, tuiSeg{item, tuiStRev}))
		case i == p.cur:
			out = append(out, tuiSegLine(color, w, tuiSeg{" > " + item, ""}))
		default:
			out = append(out, tuiSegLine(color, w, tuiSeg{"   " + item, ""}))
		}
	}
	return out
}

// helpLines 는 입력 상자의 회색 안내 줄입니다 (3칸 들여쓰기).
func (u *TUI) helpLines(w int) []string {
	var out []string
	for _, l := range u.prompt.help {
		out = append(out, tuiSegLine(u.env.Color, w, tuiSeg{"   " + l, tuiStGray}))
	}
	return out
}

// tuiTail 은 s 의 뒤쪽을 표시 폭 w 안으로 남깁니다 (입력 줄이 길면 커서 쪽을 보이게).
func tuiTail(s string, w int) string {
	s = tuiClean(s)
	if w <= 0 {
		return ""
	}
	r := []rune(s)
	used, i := 0, len(r)
	for i > 0 && used+tuiRuneWidth(r[i-1]) <= w {
		used += tuiRuneWidth(r[i-1])
		i--
	}
	return string(r[i:])
}
