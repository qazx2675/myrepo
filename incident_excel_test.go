package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	ole "github.com/go-ole/go-ole"
)

const lockedBody = "\x9b DRMONE \x00\x01\x02 가상 보안 파일"

// incTemps 는 남아 있는 임시 폴더다.
func incTemps(t *testing.T) []string {
	t.Helper()
	left, err := filepath.Glob(filepath.Join(os.TempDir(), incTempPrefix+"*"))
	if err != nil {
		t.Fatal(err)
	}
	return left
}

func useTempDir(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("TMP", dir)
	t.Setenv("TEMP", dir)
}

// 직접 읽지 못하는 파일은 같은 내용의 임시 사본을 엑셀로 열어 읽고, 사본은 지운다.
func TestUploadFallsBackToExcel(t *testing.T) {
	useTempDir(t)
	s, _, f := newTestServer(t)
	upload(t, s, "a.csv", csvBody("REQ1112222|홍길동/개발1팀|점검"), 200)
	var opened string
	f.incident = func(path string) ([]CSVItem, int, string, error) {
		opened = path
		if b, err := os.ReadFile(path); err != nil || string(b) != lockedBody {
			t.Errorf("사본 = %q %v", b, err)
		}
		return []CSVItem{{No: "REQ1112222", Dept: "개발9팀"}, {No: "REQ1112223", User: "김철수"}}, 2, "목록", nil
	}
	out := upload(t, s, "보안 목록.XLSX", lockedBody, 200)
	if out["added"] != 1.0 || out["merged"] != 1.0 || out["skipped"] != 2.0 || out["sheet"] != "목록" || out["excel"] != true || out["total"] != 2.0 {
		t.Errorf("답 = %v", out)
	}
	if n := out["files"].([]any)[1].(map[string]any)["name"]; n != "보안 목록.XLSX" {
		t.Errorf("이름 = %v", n)
	}
	if it, _ := s.pool.Get("REQ1112222"); it.Dept != "개발9팀" || it.User != "홍길동" || it.Detail != "점검" {
		t.Errorf("합친 값 = %+v", it)
	}
	if filepath.Ext(opened) != ".xlsx" || strings.Contains(opened, "보안") {
		t.Errorf("사본 이름 = %q", opened)
	}
	if left := incTemps(t); len(left) > 0 {
		t.Errorf("남은 임시 폴더 %v", left)
	}
}

// 직접 읽히는 파일, 번호가 없는 파일, 너무 큰 파일은 엑셀을 켜지 않는다.
func TestUploadSkipsExcelWhenDirect(t *testing.T) {
	s, _, f := newTestServer(t)
	f.incident = func(string) ([]CSVItem, int, string, error) {
		t.Error("엑셀을 켬")
		return nil, 0, "", errNoIncident
	}
	if out := upload(t, s, "a.csv", csvBody("REQ1112222|홍길동|점검"), 200); out["excel"] != false {
		t.Errorf("답 = %v", out)
	}
	upload(t, s, "b.xlsx", xlsxBody(t, "REQ1112223|김철수|교체"), 200)
	upload(t, s, "다른표.csv", "a\r\nb\r\nc\r\n", 400)
	upload(t, s, "다른표.xlsx", string(bookOf(t, "", testSheet{"s", "", `<row r="3">` + inl("A3", "x") + `</row>`})), 400)
	upload(t, s, "빈파일.xlsx", "", 400)
}

// 엑셀도 열지 못하면 이유와 다음 방법을 알리고, 첨부 목록은 그대로이며 사본은 지운다. 패닉이 나도 같다.
func TestUploadExcelFails(t *testing.T) {
	useTempDir(t)
	s, _, f := newTestServer(t)
	upload(t, s, "a.csv", csvBody("REQ1112222|홍길동|점검"), 200)
	f.incident = func(string) ([]CSVItem, int, string, error) {
		return nil, 0, "", errors.New("엑셀이 파일을 열지 못했습니다. 엑셀이 준 이유: 권한이 없습니다")
	}
	msg := upload(t, s, "보안.xlsx", lockedBody, 400)["error"].(string)
	if !strings.Contains(msg, "권한이 없습니다") || !strings.Contains(msg, "[원본 위치에서 읽기]") {
		t.Errorf("안내 = %q", msg)
	}
	// 사본을 열었지만 풀리지 않은 글자가 나오면 읽은 것으로 치지 않는다
	f.incident = func(string) ([]CSVItem, int, string, error) {
		return []CSVItem{{No: "\x9b\x01", Detail: "\ufffd"}}, 0, "", nil
	}
	upload(t, s, "보안.csv", lockedBody, 400)
	f.incident = func(string) ([]CSVItem, int, string, error) { panic("시험") }
	upload(t, s, "보안.xlsx", lockedBody, 500)
	if st := get(t, s, "/api/state"); st["total"] != 1.0 {
		t.Errorf("상태 = %v", st)
	}
	if left := incTemps(t); len(left) > 0 {
		t.Errorf("남은 임시 폴더 %v", left)
	}
	if s.reading.Load() != 0 {
		t.Error("읽는 중 표시가 남음")
	}
}

// 엑셀로 여는 동안에도 다른 요청은 되고 프로그램이 꺼지지 않는다. 그 사이 첨부를 비웠으면 합치지 않는다.
func TestUploadWhileExcelReads(t *testing.T) {
	s, _, f := newTestServer(t)
	started, hold := make(chan struct{}), make(chan struct{})
	f.incident = func(string) ([]CSVItem, int, string, error) {
		close(started)
		<-hold
		return []CSVItem{{No: "REQ1112222"}}, 0, "", nil
	}
	code := make(chan int, 1)
	go func() { code <- do(s, "POST", "/api/csv?name=a.xlsx", lockedBody, nil).Code }()
	<-started
	if s.shouldExit(time.Now().Add(24 * time.Hour)) {
		t.Error("읽는 중에 꺼짐")
	}
	upload(t, s, "b.csv", csvBody("REQ1112223|김철수|교체"), 200)
	if out := rowsOf(t, s, "REQ1112223"); !out.Rows[0].Found {
		t.Error("행을 만들지 못함")
	}
	do(s, "GET", "/api/draft", "", nil)
	post(t, s, "/api/csv/clear", map[string]any{}, 200)
	close(hold)
	if c := <-code; c != 409 || s.pool.Len() != 0 {
		t.Errorf("비운 뒤 = %d, %d건", c, s.pool.Len())
	}
	if !s.shouldExit(time.Now().Add(24 * time.Hour)) {
		t.Error("끝난 뒤에도 꺼지지 않음")
	}
}

func TestPickIncident(t *testing.T) {
	useTempDir(t)
	s, _, f := newTestServer(t)
	dir := t.TempDir()
	file := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	path, err := "", error(nil)
	var dirs []string
	s.pickFile = func(kind, d string) (string, error) {
		if kind != "inc" {
			t.Errorf("kind %q", kind)
		}
		dirs = append(dirs, d)
		return path, err
	}
	pick := func(want int) map[string]any {
		t.Helper()
		return post(t, s, "/api/csv/pick", map[string]any{}, want)
	}

	if out := pick(200); out["cancelled"] != true || out["total"] != 0.0 {
		t.Errorf("취소 = %v", out)
	}
	// 직접 읽히면 엑셀을 켜지 않는다
	f.incident = func(string) ([]CSVItem, int, string, error) { t.Error("엑셀을 켬"); return nil, 0, "", nil }
	path = file("목록.xlsx", xlsxBody(t, "REQ1112222|홍길동/개발1팀|점검"))
	if out := pick(200); out["added"] != 1.0 || out["excel"] != false || out["cancelled"] == true {
		t.Errorf("직접 = %v", out)
	}
	// 직접 읽히지 않으면 사본이 아니라 원본을 연다
	path = file("보안.xlsx", lockedBody)
	f.incident = func(p string) ([]CSVItem, int, string, error) {
		if p != path {
			t.Errorf("연 파일 %q", p)
		}
		return []CSVItem{{No: "REQ1112223"}}, 0, "", nil
	}
	if out := pick(200); out["added"] != 1.0 || out["excel"] != true || out["total"] != 2.0 {
		t.Errorf("원본 = %v", out)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != lockedBody {
		t.Errorf("원본이 바뀜 %v", err)
	}
	if dirs[len(dirs)-1] != dir {
		t.Errorf("전에 고른 폴더에서 열어야 함: %q", dirs)
	}
	f.incident = func(string) ([]CSVItem, int, string, error) {
		return nil, 0, "", errors.New("엑셀이 준 이유: 가")
	}
	if msg := pick(400)["error"].(string); !strings.Contains(msg, "엑셀이 준 이유: 가") || strings.Contains(msg, "[원본") || strings.Contains(msg, dir) {
		t.Errorf("안내 = %q", msg)
	}
	path = file("그림.png", "x")
	pick(400)
	path = filepath.Join(dir, "없음.xlsx")
	pick(400)
	path = file("큰.xlsx", strings.Repeat("a", 21<<20))
	pick(413)
	err = errors.New("창 오류")
	pick(500)
	if s.pool.Len() != 2 || s.busy.Load() || len(incTemps(t)) > 0 {
		t.Errorf("%d건, busy %v", s.pool.Len(), s.busy.Load())
	}
	s.busy.Store(true)
	pick(409)
}

// 확장자와 내용이 다르면 엑셀은 열지 않는다. 내용을 아는 형식은 내용에 맞춘다.
func TestIncidentExt(t *testing.T) {
	const ole = "\xD0\xCF\x11\xE0\xA1\xB1\x1A\xE1"
	cases := []struct{ name, body, want string }{
		{"a.XLSX", lockedBody, ".xlsx"},
		{"a.csv", lockedBody, ".csv"},
		{"a.xls", lockedBody, ".xls"},
		{"이름만", lockedBody, ".xlsx"},
		{"a.exe", lockedBody, ".xlsx"},
		{"a.xlsx", ole + utf16Bytes("Workbook"), ".xls"},
		{"a.xls", ole + utf16Bytes("Workbook EncryptedPackage"), ".xlsx"},
		{"a.xlsx", "<html><table>", ".xls"},
		{"a.xlsx", string(zipOf(t, "_rels/.rels", `<R><Relationship Type="x/officeDocument" Target="xl/workbook.bin"/></R>`)), ".xlsb"},
	}
	for _, c := range cases {
		_, _, _, err := ReadIncidentFile([]byte(c.body))
		if got := incidentExt(c.name, []byte(c.body), err); got != c.want {
			t.Errorf("%s %.20q: %s, want %s", c.name, c.body, got, c.want)
		}
	}
}

// 엑셀이 준 이유는 보여 주되 폴더 경로는 뺀다.
func TestExcelReason(t *testing.T) {
	for desc, want := range map[string]string{
		`'C:\Users\가나\AppData\Local\Temp\worklog_inc_1\incident.xlsx' 파일을 찾을 수 없습니다.` + "\r\n다시 확인하세요.": `엑셀이 준 이유: 'incident.xlsx' 파일을 찾을 수 없습니다. 다시 확인하세요. (오류 0x800A03EC)`,
		`\\서버\공유\목록.xlsx 열기 실패`: `엑셀이 준 이유: 목록.xlsx 열기 실패 (오류 0x800A03EC)`,
		"<nil>": "(오류 0x800A03EC)",
		"":      "(오류 0x800A03EC)",
	} {
		if got := excelReason(ole.NewErrorWithDescription(0x800A03EC, desc)); got != want {
			t.Errorf("%q\ngot  %q\nwant %q", desc, got, want)
		}
	}
}

// 엑셀로 읽은 표도 직접 읽은 것과 같은 규칙으로 고른다.
func TestIncidentRowsFromGrid(t *testing.T) {
	line := func(no, user, detail, other string) []string {
		l := make([]string, 12)
		l[2], l[7], l[10], l[11] = no, user, detail, other
		return l
	}
	sh := incSheet{name: "목록"}
	sh.addGrid([][]string{line("REQ1000001", "갑/팀", "가\r\n나", ""), line("", "", "", ""), line(" ", "을", "", ""), line("", "", "", "비고"), line("REQ1000002", "", "", ""), {"짧은 줄"}})
	items, skipped, sheet, err := pickIncidentSheet([]incSheet{{name: "요약", rows: []incRow{{no: "합계"}}}, sh})
	if err != nil || len(items) != 2 || skipped != 3 || sheet != "목록" || items[0] != (CSVItem{No: "REQ1000001", User: "갑", Dept: "팀", Detail: "가\n나"}) {
		t.Errorf("%+v %d %q %v", items, skipped, sheet, err)
	}
	if _, _, _, err := pickIncidentSheet(nil); !errors.Is(err, errNoIncident) {
		t.Error(err)
	}
}

// 비정상 종료로 남은 임시 폴더는 다음에 지운다. 방금 만든 것은 다른 창이 쓰는 중일 수 있어 둔다.
func TestCleanIncidentTemp(t *testing.T) {
	useTempDir(t)
	mk := func(name string, age time.Duration) string {
		p := filepath.Join(os.TempDir(), name)
		if err := os.Mkdir(p, 0o700); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-age)
		os.Chtimes(p, at, at)
		return p
	}
	old, fresh, other := mk(incTempPrefix+"1", 2*time.Hour), mk(incTempPrefix+"2", time.Minute), mk("worklog_autofill_profile", 48*time.Hour)
	cleanIncidentTemp(time.Now())
	exists := func(p string) bool { _, err := os.Stat(p); return err == nil }
	if exists(old) || !exists(fresh) || !exists(other) {
		t.Errorf("옛것 %v, 새것 %v, 다른 것 %v", exists(old), exists(fresh), exists(other))
	}
}
