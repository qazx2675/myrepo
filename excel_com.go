package main

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"strconv"
	"sync"
	"syscall"
	"time"
	"unsafe"

	ole "github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
)

var excelMu sync.Mutex // 한 번에 엑셀 하나만 쓴다

// withExcel 은 숨긴 새 엑셀을 띄워 fn 을 실행하고, 오류나 패닉이 나도 종료한다.
func withExcel(fn func(app, books *ole.IDispatch) error) (err error) {
	excelMu.Lock()
	defer excelMu.Unlock()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer func() {
		if recover() != nil {
			os.Stderr.Write(debug.Stack()) // 패닉 값에는 셀 내용이 있을 수 있어 쓰지 않는다
			err = errors.New("엑셀 처리 중 내부 오류가 났습니다. 다시 시도하세요")
		}
	}()

	// S_OK 와 S_FALSE 는 CoUninitialize 로 짝을 맞추고, RPC_E_CHANGED_MODE 는 맞추지 않는다.
	uninit := true
	if e := ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED); e != nil {
		var oe *ole.OleError
		switch {
		case errors.As(e, &oe) && oe.Code() == 1:
		case errors.As(e, &oe) && oe.Code() == 0x80010106:
			uninit = false
		default:
			return fmt.Errorf("엑셀 연결을 준비하지 못했습니다%s", comCode(e))
		}
	}
	if uninit {
		defer ole.CoUninitialize()
	}

	// 항상 새 프로세스가 뜬다. 사용자가 켜 둔 엑셀에 붙지 않는다.
	unknown, e := oleutil.CreateObject("Excel.Application")
	if e != nil {
		return fmt.Errorf("엑셀을 실행할 수 없습니다. 이 PC에 엑셀이 설치되어 있는지 확인하세요%s", comCode(e))
	}
	app, e := unknown.QueryInterface(ole.IID_IDispatch)
	unknown.Release()
	if e != nil {
		return fmt.Errorf("엑셀에 연결할 수 없습니다%s", comCode(e))
	}
	defer app.Release()
	base := openBooks(app)
	defer func() { quitExcel(app, base) }()

	for _, p := range []struct {
		name string
		val  any
	}{
		{"Visible", false},
		{"DisplayAlerts", false},
		{"ScreenUpdating", false},
		{"AutomationSecurity", 3}, // 매크로 사용 안 함
		// EnableEvents 는 끄지 않는다. 회사 DRM 추가 기능이 열기 이벤트로 암호를 풀 수 있다.
	} {
		if e := put(app, p.name, p.val); e != nil {
			return fmt.Errorf("엑셀을 안전하게 설정하지 못했습니다(%s)%s", p.name, comCode(e))
		}
	}
	return with(app, "Workbooks", func(books *ole.IDispatch) error { return fn(app, books) })
}

func openBooks(app *ole.IDispatch) (n float64) {
	with(app, "Workbooks", func(b *ole.IDispatch) error { n = getNum(b, "Count"); return nil })
	return n
}

// quitExcel 은 우리 엑셀을 끝낸다. 우리 파일은 이미 닫혔으므로, 시작 때(base)보다 많으면 사용자가
// 탐색기에서 연 것이 숨은 엑셀로 들어온 경우다. 이때는 끄지 않고 화면에 보여준다.
func quitExcel(app *ole.IDispatch, base float64) {
	// 엑셀이 바쁘면 호출을 거절한다. 그대로 두면 숨은 엑셀이 남으므로 잠시 기다린다.
	for i := 0; i < 50 && with(app, "Workbooks", func(*ole.IDispatch) error { return nil }) != nil; i++ {
		time.Sleep(200 * time.Millisecond)
	}
	if openBooks(app) > base {
		put(app, "ScreenUpdating", true)
		put(app, "DisplayAlerts", true)
		put(app, "Visible", true)
		put(app, "UserControl", true)
		return
	}
	for i := 0; i < 50 && call(app, "Quit") != nil; i++ {
		time.Sleep(200 * time.Millisecond)
	}
}

// getDisp 는 하위 객체를 얻는다. Names.Item 처럼 속성이 아니라 메서드인 것도 있어 VBA 처럼 둘 다 허용한다.
func getDisp(obj *ole.IDispatch, name string, args ...any) (*ole.IDispatch, error) {
	id, err := obj.GetSingleIDOfName(name)
	if err != nil {
		return nil, err
	}
	v, err := obj.Invoke(id, ole.DISPATCH_METHOD|ole.DISPATCH_PROPERTYGET, args...)
	if err != nil {
		return nil, err
	}
	d := v.ToIDispatch()
	if d == nil {
		v.Clear()
		return nil, fmt.Errorf("엑셀에서 %s 객체를 얻지 못했습니다. 다시 시도하세요", name)
	}
	return d, nil
}

// with 는 하위 객체를 얻어 fn 에 주고 반드시 해제한다.
func with(obj *ole.IDispatch, name string, fn func(*ole.IDispatch) error, args ...any) error {
	d, err := getDisp(obj, name, args...)
	if err != nil {
		return err
	}
	defer d.Release()
	return fn(d)
}

func put(obj *ole.IDispatch, name string, args ...any) error {
	_, err := oleutil.PutProperty(obj, name, args...)
	return err
}

func call(obj *ole.IDispatch, name string, args ...any) error {
	v, err := oleutil.CallMethod(obj, name, args...)
	if v != nil {
		v.Clear()
	}
	return err
}

// rangePut, rangeCall 은 주소로 범위를 얻어 속성을 쓰거나 메서드를 부른다.
func rangePut(ws *ole.IDispatch, addr, name string, val any) error {
	return with(ws, "Range", func(r *ole.IDispatch) error { return put(r, name, val) }, addr)
}

func rangeCall(ws *ole.IDispatch, addr, name string, args ...any) error {
	return with(ws, "Range", func(r *ole.IDispatch) error { return call(r, name, args...) }, addr)
}

// getVal 은 단순 값을 읽는다. 오류나 Null 이면 nil.
func getVal(obj *ole.IDispatch, name string, args ...any) any {
	v, err := oleutil.GetProperty(obj, name, args...)
	if err != nil || v == nil {
		return nil
	}
	defer v.Clear()
	return v.Value()
}

func getNum(obj *ole.IDispatch, name string) float64 {
	switch n := getVal(obj, name).(type) {
	case float64:
		return n
	case int32:
		return float64(n)
	case int16:
		return float64(n)
	case int64:
		return float64(n)
	}
	return 0
}

func getStr(obj *ole.IDispatch, name string) string {
	s, _ := getVal(obj, name).(string)
	return s
}

func getBool(obj *ole.IDispatch, name string) bool {
	b, _ := getVal(obj, name).(bool)
	return b
}

// comCode 는 오류 번호만 돌려준다. 엑셀이 준 설명에는 전체 경로가 들어 있어 보이지 않게 한다.
func comCode(err error) string {
	var oe *ole.OleError
	if !errors.As(err, &oe) {
		return ""
	}
	code := uint32(oe.Code())
	if ex, ok := oe.SubError().(ole.EXCEPINFO); ok && ex.SCODE() != 0 {
		code = ex.SCODE()
	}
	return fmt.Sprintf(" (오류 0x%08X)", code)
}

var (
	oleaut32         = syscall.NewLazyDLL("oleaut32.dll")
	procGetDim       = oleaut32.NewProc("SafeArrayGetDim")
	procGetLBound    = oleaut32.NewProc("SafeArrayGetLBound")
	procGetUBound    = oleaut32.NewProc("SafeArrayGetUBound")
	procAccessData   = oleaut32.NewProc("SafeArrayAccessData")
	procUnaccessData = oleaut32.NewProc("SafeArrayUnaccessData")
)

// variantGrid 는 범위 값을 [행][열] 글로 바꾼다. 한 칸이면 배열이 아닌 값이 온다.
// go-ole 의 ToValueArray 는 2차원 배열을 잘못 읽으므로 직접 읽는다. v 는 호출한 쪽이 지운다.
func variantGrid(v *ole.VARIANT) ([][]string, error) {
	if v.VT&ole.VT_ARRAY == 0 {
		return [][]string{{cellText(v)}}, nil
	}
	if v.VT != ole.VT_ARRAY|ole.VT_VARIANT {
		return nil, fmt.Errorf("엑셀이 알 수 없는 배열 형식(%d)을 주었습니다", v.VT)
	}
	sa := uintptr(v.Val)
	dims, _, _ := procGetDim.Call(sa)
	if dims != 1 && dims != 2 {
		return nil, fmt.Errorf("엑셀이 알 수 없는 배열 차원(%d)을 주었습니다", dims)
	}
	size := [2]int{1, 1} // 행, 열
	for d := 0; d < int(dims); d++ {
		var lo, hi int32
		procGetLBound.Call(sa, uintptr(d+1), uintptr(unsafe.Pointer(&lo)))
		procGetUBound.Call(sa, uintptr(d+1), uintptr(unsafe.Pointer(&hi)))
		size[d] = int(hi - lo + 1)
	}
	if size[0] <= 0 || size[1] <= 0 {
		return nil, nil
	}
	var data *ole.VARIANT
	if hr, _, _ := procAccessData.Call(sa, uintptr(unsafe.Pointer(&data))); hr != 0 {
		return nil, ole.NewError(hr)
	}
	defer procUnaccessData.Call(sa)
	cells := unsafe.Slice(data, size[0]*size[1])
	grid := make([][]string, size[0])
	for r := range grid {
		grid[r] = make([]string, size[1])
		for c := range grid[r] {
			grid[r][c] = cellText(&cells[c*size[0]+r]) // 첫째 차원(행)이 먼저 증가한다
		}
	}
	return grid, nil
}

// cellText 는 셀 값을 글로 바꾼다. 빈 칸과 오류 값은 "".
func cellText(v *ole.VARIANT) string {
	switch x := v.Value().(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		if x {
			return "TRUE"
		}
		return "FALSE"
	}
	return ""
}

// readBlock 은 범위의 Value2 또는 Formula 를 한 번에 읽는다.
func readBlock(ws *ole.IDispatch, prop, addr string) (grid [][]string, err error) {
	err = with(ws, "Range", func(r *ole.IDispatch) error {
		v, err := oleutil.GetProperty(r, prop)
		if err != nil {
			return err
		}
		defer v.Clear()
		grid, err = variantGrid(v)
		return err
	}, addr)
	return grid, err
}
