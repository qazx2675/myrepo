package main

import (
	"errors"
	"runtime"
	"syscall"
	"unsafe"

	ole "github.com/go-ole/go-ole"
)

var (
	user32              = syscall.NewLazyDLL("user32.dll")
	procCreateWindowEx  = user32.NewProc("CreateWindowExW")
	procDestroyWindow   = user32.NewProc("DestroyWindow")
	procSetForeground   = user32.NewProc("SetForegroundWindow")
	procSystemMetrics   = user32.NewProc("GetSystemMetrics")
	procMessageBox      = user32.NewProc("MessageBoxW")
	comdlg32            = syscall.NewLazyDLL("comdlg32.dll")
	procGetOpenFileName = comdlg32.NewProc("GetOpenFileNameW")
	procDlgError        = comdlg32.NewProc("CommDlgExtendedError")
	procShellExecute    = syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteW")
)

// openFileName 은 윈도우의 OPENFILENAMEW 다.
type openFileName struct {
	size            uint32
	owner, instance uintptr
	filter          *uint16
	customFilter    *uint16
	maxCustFilter   uint32
	filterIndex     uint32
	file            *uint16
	maxFile         uint32
	fileTitle       *uint16
	maxFileTitle    uint32
	initialDir      *uint16
	title           *uint16
	flags           uint32
	fileOffset      uint16
	fileExtension   uint16
	defExt          *uint16
	custData        uintptr
	hook            uintptr
	templateName    *uint16
	reserved        uintptr
	reservedInt     uint32
	flagsEx         uint32
}

// utf16z 는 끝에 0 을 붙인 UTF-16 글이다. 중간의 0 도 그대로 둔다.
func utf16z(s string) *uint16 {
	u := []uint16{}
	for _, r := range s {
		u = append(u, uint16(r)) // 여기서 쓰는 글은 모두 BMP 문자다
	}
	return &append(u, 0)[0]
}

// withCOM 은 창 함수가 요구하는 STA 스레드에서 fn 을 실행한다.
func withCOM(fn func()) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	err := ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED)
	var oe *ole.OleError
	if err == nil || errors.As(err, &oe) && oe.Code() == 1 { // S_OK, S_FALSE
		defer ole.CoUninitialize()
	}
	fn()
}

// pickExcelFile 은 윈도우 파일 선택 창을 연다. 취소하면 "".
func pickExcelFile(kind, dir string) (path string, err error) {
	title := "기준표 엑셀 선택"
	if kind == "hist" {
		title = "과거 업무량 엑셀 선택"
	}
	if kind == "time" {
		title = "시간 데이터 엑셀 선택"
	}
	filter := "엑셀 파일\x00*.xlsx;*.xlsm;*.xlsb;*.xls\x00"
	if kind == "inc" {
		title, filter = "인시던트 목록 파일 선택", "엑셀, CSV 파일\x00*.xlsx;*.csv;*.xls;*.xlsm;*.xlsb\x00"
	}
	withCOM(func() {
		// 브라우저 창 뒤에 숨지 않도록, 보이지 않는 '항상 위' 창을 주인으로 쓴다.
		const topmostTool, popup = 0x8 | 0x80, 0x80000000
		cx, _, _ := procSystemMetrics.Call(0)
		cy, _, _ := procSystemMetrics.Call(1)
		owner, _, _ := procCreateWindowEx.Call(topmostTool, uintptr(unsafe.Pointer(utf16z("Static"))), 0, popup,
			cx/2, cy/2, 0, 0, 0, 0, 0, 0)
		if owner != 0 {
			defer procDestroyWindow.Call(owner)
			procSetForeground.Call(owner)
		}
		buf := make([]uint16, 4096)
		ofn := openFileName{
			owner:   owner,
			filter:  utf16z(filter),
			file:    &buf[0],
			maxFile: uint32(len(buf)),
			title:   utf16z(title),
			// EXPLORER | FILEMUSTEXIST | PATHMUSTEXIST | NOCHANGEDIR | HIDEREADONLY | DONTADDTORECENT
			flags: 0x80000 | 0x1000 | 0x800 | 0x8 | 0x4 | 0x2000000,
		}
		if dir != "" {
			ofn.initialDir, _ = syscall.UTF16PtrFromString(dir)
		}
		ofn.size = uint32(unsafe.Sizeof(ofn))
		if r, _, _ := procGetOpenFileName.Call(uintptr(unsafe.Pointer(&ofn))); r != 0 {
			path = syscall.UTF16ToString(buf)
		} else if code, _, _ := procDlgError.Call(); code != 0 {
			err = errors.New("파일 선택 창을 열지 못했습니다. 경로를 직접 입력하세요")
		}
	})
	return path, err
}

// shellOpen 은 파일을 기본 프로그램으로 열거나, 탐색기에서 선택해 보여준다.
func shellOpen(path string, inFolder bool) error {
	file, args := path, ""
	if inFolder {
		file, args = "explorer.exe", `/select,"`+path+`"`
	}
	f, err := syscall.UTF16PtrFromString(file)
	if err != nil {
		return err
	}
	a, err := syscall.UTF16PtrFromString(args)
	if err != nil {
		return err
	}
	var r uintptr
	withCOM(func() {
		r, _, _ = procShellExecute.Call(0, uintptr(unsafe.Pointer(utf16z("open"))), uintptr(unsafe.Pointer(f)), uintptr(unsafe.Pointer(a)), 0, 1)
	})
	if r <= 32 {
		return errors.New("열기 실패")
	}
	return nil
}

// alert 는 화면을 띄울 수 없을 때 오류를 알린다.
func alert(msg string) {
	m, _ := syscall.UTF16PtrFromString(msg)
	procMessageBox.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(utf16z("업무량 자동완성"))), 0x10|0x10000)
}
