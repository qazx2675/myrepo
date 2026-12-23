//go:build excel

package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	ole "github.com/go-ole/go-ole"
)

// 같은 파일은 엑셀로 읽어도 직접 읽은 것과 같다.
func TestExcelReadIncidentSameAsDirect(t *testing.T) {
	before := excelPids()
	for _, name := range []string{"incident_openpyxl.xlsx", "incident_libreoffice.xlsx", "incident.csv"} {
		path, err := filepath.Abs(filepath.Join("testdata", name))
		must(t, err)
		b, err := os.ReadFile(path)
		must(t, err)
		sumBefore := sum(t, path)
		want, wantSkip, _, err := ReadIncidentFile(b)
		must(t, err)
		got, skip, _, err := ReadIncidentExcel(path)
		must(t, err)
		if !reflect.DeepEqual(got, want) || skip != wantSkip {
			t.Errorf("%s\n엑셀 %d %+v\n직접 %d %+v", name, skip, got, wantSkip, want)
		}
		if sum(t, path) != sumBefore {
			t.Errorf("%s 원본이 바뀜", name)
		}
	}
	if left := waitNoNewExcel(before); left != nil {
		t.Errorf("남은 엑셀 %v", left)
	}
}

// 옛 xls 도 첨부하면 엑셀로 읽는다. 숨은 시트는 보지 않고, 사본은 남지 않는다.
func TestExcelUploadXLS(t *testing.T) {
	useTempDir(t)
	const xlExcel8 = 56
	path := makeBook(t, "목록.xls", xlExcel8, func(wb, ws *ole.IDispatch) {
		must(t, put(ws, "Name", "목록"))
		set(t, ws, "C2", "번호")
		set(t, ws, "C3", "REQ1112222")
		set(t, ws, "H3", "홍길동/개발1팀")
		set(t, ws, "K3", "첫 줄\n둘째 줄")
		set(t, ws, "L4", "번호 없음")
		must(t, rangePut(ws, "C5", "Formula", `="REQ"&1112223`))
		must(t, rangePut(ws, "K5", "Formula", "=NA()"))
		addSheet(t, wb, "숨김", func(ws *ole.IDispatch) {
			set(t, ws, "C3", "REQ9999999")
			must(t, put(ws, "Visible", 0))
		})
		addSheet(t, wb, "안내", func(ws *ole.IDispatch) { set(t, ws, "A1", "안내") })
	})
	b, err := os.ReadFile(path)
	must(t, err)
	s, _, f := newTestServer(t)
	f.incident = ReadIncidentExcel
	out := upload(t, s, "목록.xls", string(b), 200)
	if out["added"] != 2.0 || out["skipped"] != 1.0 || out["sheet"] != "목록" || out["excel"] != true {
		t.Errorf("답 = %v", out)
	}
	if it, _ := s.pool.Get("REQ1112222"); it != (CSVItem{No: "REQ1112222", User: "홍길동", Dept: "개발1팀", Detail: "첫 줄\n둘째 줄"}) {
		t.Errorf("%+v", it)
	}
	if it, ok := s.pool.Get("REQ1112223"); !ok || it.Detail != "" {
		t.Errorf("수식 줄 %+v %v", it, ok)
	}
	if left := incTemps(t); len(left) > 0 {
		t.Errorf("남은 임시 폴더 %v", left)
	}
}

// 엑셀도 열지 못하는 파일은 폴더 경로 없이 이유를 알리고 엑셀을 남기지 않는다.
func TestExcelReadIncidentErrors(t *testing.T) {
	before := excelPids()
	bad := filepath.Join(t.TempDir(), "깨짐.xlsx")
	must(t, os.WriteFile(bad, []byte(lockedBody), 0o600))
	locked := filepath.Join(t.TempDir(), "암호.xlsx")
	must(t, withExcel(func(_, books *ole.IDispatch) error {
		wb, err := getDisp(books, "Add")
		if err != nil {
			return err
		}
		defer wb.Release()
		defer call(wb, "Close", false)
		return call(wb, "SaveAs", locked, xlOpenXMLWorkbook, "synthetic")
	}))
	for _, p := range []string{bad, locked} {
		_, _, _, err := ReadIncidentExcel(p)
		if err == nil || !strings.Contains(err.Error(), "열지 못했습니다") || strings.Contains(err.Error(), filepath.Dir(p)) {
			t.Errorf("%s: %v", filepath.Base(p), err)
		}
	}
	if left := waitNoNewExcel(before); left != nil {
		t.Errorf("남은 엑셀 %v", left)
	}
}
