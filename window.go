package main

// 인시던트 분리 창의 "맨 위 고정"과 "마우스가 밖에 있으면 투명". 브라우저로는 할 수 없어 Windows 창을 직접 바꾼다.

import (
	"net/http"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const detailTitle = "업무정리툴 인시던트" // web/detail.html 의 제목

var (
	winUser         = syscall.NewLazyDLL("user32.dll")
	pEnumWindows    = winUser.NewProc("EnumWindows")
	pGetWindowText  = winUser.NewProc("GetWindowTextW")
	pGetClassName   = winUser.NewProc("GetClassNameW")
	pIsVisible      = winUser.NewProc("IsWindowVisible")
	pSetWindowPos   = winUser.NewProc("SetWindowPos")
	pGetWindowLong  = winUser.NewProc("GetWindowLongPtrW")
	pSetWindowLong  = winUser.NewProc("SetWindowLongPtrW")
	pSetLayered     = winUser.NewProc("SetLayeredWindowAttributes")
	pGetCursorPos   = winUser.NewProc("GetCursorPos")
	pGetWindowRect  = winUser.NewProc("GetWindowRect")
	enumMu          sync.Mutex
	enumFound       uintptr
	enumWindowsProc = sync.OnceValue(func() uintptr { return syscall.NewCallback(matchDetailWindow) })
)

func matchDetailWindow(h, _ uintptr) uintptr {
	if v, _, _ := pIsVisible.Call(h); v == 0 {
		return 1
	}
	var title, class [256]uint16
	pGetWindowText.Call(h, uintptr(unsafe.Pointer(&title[0])), uintptr(len(title)))
	pGetClassName.Call(h, uintptr(unsafe.Pointer(&class[0])), uintptr(len(class)))
	if strings.HasPrefix(syscall.UTF16ToString(title[:]), detailTitle) && strings.HasPrefix(syscall.UTF16ToString(class[:]), "Chrome_WidgetWin") {
		enumFound = h
		return 0
	}
	return 1
}

func findDetailWindow() uintptr {
	enumMu.Lock()
	defer enumMu.Unlock()
	enumFound = 0
	pEnumWindows.Call(enumWindowsProc(), 0)
	return enumFound
}

type windowState struct {
	mu      sync.Mutex
	top     bool
	alpha   int // 밖에 있을 때의 불투명도(%). 100 이면 늘 그대로
	gen     int // 값이 바뀔 때마다 늘어난다
	running bool
}

var detailWin windowState

func cursorInside(h uintptr) bool {
	var pt struct{ x, y int32 }
	var rc struct{ l, t, r, b int32 }
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	pGetWindowRect.Call(h, uintptr(unsafe.Pointer(&rc)))
	return pt.x >= rc.l && pt.x < rc.r && pt.y >= rc.t && pt.y < rc.b
}

// watch 는 창이 있는 동안 상태를 맞춘다. 10초 넘게 창이 없으면 끝낸다.
func (w *windowState) watch() {
	const gwlExStyle, wsExLayered, lwaAlpha = ^uintptr(19), 0x80000, 2 // GWL_EXSTYLE = -20
	var last uintptr
	lastGen, lastByte, missing := -1, -1, 0
	for range time.Tick(150 * time.Millisecond) {
		w.mu.Lock()
		top, alpha, gen := w.top, w.alpha, w.gen
		w.mu.Unlock()
		h := findDetailWindow()
		if h == 0 {
			if missing++; missing > 66 {
				w.mu.Lock()
				w.running = false
				w.mu.Unlock()
				return
			}
			continue
		}
		missing = 0
		if h != last || gen != lastGen {
			after := ^uintptr(1) // HWND_NOTOPMOST = -2
			if top {
				after = ^uintptr(0) // HWND_TOPMOST = -1
			}
			pSetWindowPos.Call(h, after, 0, 0, 0, 0, 0x0001|0x0002|0x0010) // 크기·위치·초점 그대로
			ex, _, _ := pGetWindowLong.Call(h, gwlExStyle)
			pSetWindowLong.Call(h, gwlExStyle, ex|wsExLayered)
			last, lastGen, lastByte = h, gen, -1
		}
		b := 255
		if alpha < 100 && !cursorInside(h) {
			b = alpha * 255 / 100
		}
		if b != lastByte {
			pSetLayered.Call(h, 0, uintptr(b), lwaAlpha)
			lastByte = b
		}
	}
}

func (s *Server) handleWindow(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Top   bool
		Alpha int
	}
	if !readBody(w, r, &req) {
		return
	}
	if req.Alpha < 10 || req.Alpha > 100 {
		req.Alpha = 100
	}
	detailWin.mu.Lock()
	detailWin.top, detailWin.alpha, detailWin.gen = req.Top, req.Alpha, detailWin.gen+1
	if !detailWin.running {
		detailWin.running = true
		go detailWin.watch()
	}
	detailWin.mu.Unlock()
	reply(w, http.StatusOK, struct{}{})
}
