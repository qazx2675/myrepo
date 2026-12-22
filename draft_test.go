package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func draftOf(text string) DraftData {
	return DraftData{Text: text, Items: []CSVItem{{No: "REQ1112222", User: "홍길동", Detail: "상세"}}, Rows: json.RawMessage(`[{"no":"REQ1112222"}]`)}
}

func TestDraft(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "worklog-draft.json")
	d := &Draft{path: path}
	if got, err := d.Load(); got != nil || err != nil {
		t.Fatalf("파일이 없는데 %+v, %v", got, err)
	}
	rev, err := d.Save(0, draftOf("가"))
	if err != nil || rev <= 0 || rev > maxRev {
		t.Fatalf("rev %d, %v", rev, err)
	}
	rev2, err := d.Save(rev, draftOf("나"))
	if err != nil || rev2 == rev {
		t.Fatalf("rev2 %d, %v", rev2, err)
	}

	// 다시 켜도 같은 내용이다
	d = &Draft{path: path}
	got, err := d.Load()
	if err != nil || got == nil || got.Rev != rev2 || got.Text != "나" || len(got.Items) != 1 || got.Items[0].User != "홍길동" || !strings.Contains(string(got.Rows), "REQ1112222") {
		t.Fatalf("다시 열기 = %+v, %v", got, err)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 1 {
		t.Errorf("임시 파일이 남음: %v", ents)
	}

	if rev, err := d.Clear(rev2); rev != 0 || err != nil {
		t.Errorf("지우기 = %d, %v", rev, err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Error("지웠는데 파일이 남음")
	}
	// 지운 뒤 옛 번호로는 되살리지 못하고, 받은 번호 0 으로는 이어 쓸 수 있다
	if _, err := d.Save(rev2, draftOf("다")); !errors.Is(err, errDraftTaken) {
		t.Errorf("옛 번호 저장 = %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Error("옛 번호로 초안이 되살아남")
	}
	if rev, err := d.Save(0, draftOf("라")); err != nil || rev == rev2 {
		t.Errorf("이어 쓰기 = %d, %v", rev, err)
	}
	if rev, err := (&Draft{path: filepath.Join(dir, "x.json")}).Clear(0); rev != 0 || err != nil {
		t.Errorf("없는 초안 지우기 = %d, %v", rev, err)
	}
}

func TestDraftBroken(t *testing.T) {
	for _, body := range []string{"{깨진 파일", "null", `{"text":"번호 없음"}`, ""} {
		dir := t.TempDir()
		path := filepath.Join(dir, "worklog-draft.json")
		os.WriteFile(path, []byte(body), 0o600)
		d := &Draft{path: path}
		if got, err := d.Load(); got != nil || err != nil {
			t.Errorf("%q: %+v, %v", body, got, err)
		}
		if m, _ := filepath.Glob(path + ".broken-*"); len(m) != 1 {
			t.Errorf("%q: 옮긴 파일 %v", body, m)
		}
		if _, err := d.Save(0, draftOf("새로")); err != nil {
			t.Errorf("%q: 새로 저장 %v", body, err)
		}
	}
}

// 두 창(프로그램 둘)이 같은 초안을 쓴다. 늦은 쪽은 덮어쓰지 못한다.
func TestDraftTwoWindows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "worklog-draft.json")
	a, b := &Draft{path: path}, &Draft{path: path}
	rev, _ := a.Save(0, draftOf("처음"))
	if got, _ := b.Load(); got.Rev != rev {
		t.Fatalf("둘째 창 번호 %d", got.Rev)
	}
	newer, err := b.Save(rev, draftOf("둘째 창"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Save(rev, draftOf("첫째 창")); !errors.Is(err, errDraftTaken) {
		t.Errorf("늦은 저장 = %v", err)
	}
	if _, err := a.Clear(rev); !errors.Is(err, errDraftTaken) {
		t.Errorf("늦은 지우기 = %v", err)
	}
	// 첫째 창이 엑셀을 만들어도 둘째 창의 초안은 남는다
	if got, err := a.Finish(rev); got != rev || err != nil {
		t.Errorf("첫째 창 마침 = %d, %v", got, err)
	}
	if got, _ := b.Load(); got == nil || got.Rev != newer || got.Text != "둘째 창" {
		t.Errorf("남은 초안 = %+v", got)
	}

	// 엑셀을 만드는 동안 같은 창이 더 고쳤으면 그 내용을 지우지 않고 새 번호를 준다
	latest, _ := b.Save(newer, draftOf("만드는 중 수정"))
	if got, err := b.Finish(newer); got != latest || err != nil {
		t.Errorf("마침 = %d, %v, want %d", got, err, latest)
	}
	if got, err := b.Finish(latest); got != 0 || err != nil {
		t.Errorf("마침 = %d, %v", got, err)
	}
	if got, _ := b.Load(); got != nil {
		t.Errorf("초안이 남음 %+v", got)
	}
	if _, err := a.Save(rev, draftOf("되살리기")); !errors.Is(err, errDraftTaken) {
		t.Errorf("마친 뒤 옛 창 저장 = %v", err)
	}
}

func TestDraftSaveFailKeepsRev(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "나중에")
	d := &Draft{path: filepath.Join(dir, "worklog-draft.json")}
	if _, err := d.Save(0, draftOf("가")); err == nil || errors.Is(err, errDraftTaken) {
		t.Fatalf("없는 폴더 저장 = %v", err)
	}
	os.Mkdir(dir, 0o700) // 다시 시도하면 같은 번호로 저장된다
	if _, err := d.Save(0, draftOf("가")); err != nil {
		t.Error(err)
	}
}
