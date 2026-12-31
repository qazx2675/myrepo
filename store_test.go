package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestStoreReopen(t *testing.T) {
	p := filepath.Join(t.TempDir(), "worklog-data.json")
	s, err := OpenStore(p)
	if err != nil {
		t.Fatal(err)
	}
	if d := s.Snapshot(); len(d.Refs) != 0 || d.RefPath != "" {
		t.Fatalf("빈 저장소: %+v", d)
	}
	err = s.Update(func(d *Data) {
		d.RefPath = `C:\x\ref.xlsx`
		d.Refs = []RefRow{{"가", "나", "OO 다", "", false}}
		d.OldHist = []HistRow{{Gubun: "가", Detail: "나", Work: "작업", No: "REQ-1"}}
		d.Known = []string{"REQ-1"}
		d.Learned = []Learned{{Work: "작업", Gubun: "가", Detail: "나", Template: "OO 다"}}
	})
	if err != nil {
		t.Fatal(err)
	}
	s2, err := OpenStore(p)
	if err != nil {
		t.Fatal(err)
	}
	d := s2.Snapshot()
	if d.RefPath != `C:\x\ref.xlsx` || len(d.Refs) != 1 || d.Refs[0].Template != "OO 다" ||
		len(d.OldHist) != 1 || d.OldHist[0].No != "REQ-1" || len(d.Known) != 1 || len(d.Learned) != 1 {
		t.Errorf("다시 열면 같아야 함: %+v", d)
	}
	ents, _ := os.ReadDir(filepath.Dir(p))
	if len(ents) != 1 {
		t.Errorf("임시 파일이 남음: %v", ents)
	}
}

func TestStoreSnapshotIsCopy(t *testing.T) {
	s, _ := OpenStore(filepath.Join(t.TempDir(), "d.json"))
	s.Update(func(d *Data) { d.Known = []string{"A"} })
	snap := s.Snapshot()
	snap.Known[0] = "B"
	if s.Snapshot().Known[0] != "A" {
		t.Error("스냅샷을 바꾸면 저장소가 바뀜")
	}
}

func TestStoreBroken(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "worklog-data.json")
	os.WriteFile(p, []byte("{깨진 파일"), 0o600)
	s, err := OpenStore(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Snapshot().Refs) != 0 {
		t.Error("비어서 시작해야 함")
	}
	ents, _ := os.ReadDir(dir)
	found := false
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), "worklog-data.json.broken-") {
			found = true
		}
		if e.Name() == "worklog-data.json" {
			t.Error("깨진 파일이 그대로 남음")
		}
	}
	if !found {
		t.Errorf("broken 파일 없음: %v", ents)
	}
	if err := s.Update(func(d *Data) { d.Known = []string{"X"} }); err != nil {
		t.Fatal(err)
	}
}

func TestStoreLearnedLimit(t *testing.T) {
	s, _ := OpenStore(filepath.Join(t.TempDir(), "d.json"))
	err := s.Update(func(d *Data) {
		for i := 0; i < 2100; i++ {
			d.Learned = append(d.Learned, Learned{Work: fmt.Sprintf("작업%d", i), Gubun: "가", Detail: "나"})
		}
		// 같은 글을 다시 학습하면 새것 하나만 남는다
		d.Learned = append(d.Learned, Learned{Work: "작업2099", Gubun: "다", Detail: "라"})
	})
	if err != nil {
		t.Fatal(err)
	}
	l := s.Snapshot().Learned
	if len(l) != 2000 {
		t.Fatalf("개수 %d", len(l))
	}
	if l[len(l)-1].Work != "작업2099" || l[len(l)-1].Gubun != "다" {
		t.Errorf("최신 항목이 마지막: %+v", l[len(l)-1])
	}
	seen := map[string]bool{}
	for _, e := range l {
		if seen[e.Work] {
			t.Fatalf("중복: %s", e.Work)
		}
		seen[e.Work] = true
	}
	if l[0].Work != "작업100" {
		t.Errorf("오래된 것부터 삭제: %q", l[0].Work)
	}
}

func TestStoreUpdateWriteFailKeepsData(t *testing.T) {
	dir := t.TempDir()
	s, _ := OpenStore(filepath.Join(dir, "sub", "d.json")) // 폴더가 없어 저장 실패
	err := s.Update(func(d *Data) { d.Known = []string{"A"} })
	if err == nil {
		t.Fatal("저장 실패 오류가 있어야 함")
	}
	if len(s.Snapshot().Known) != 0 {
		t.Error("저장 실패 시 메모리도 바뀌면 안 됨")
	}
}

// 툴을 두 개 켜도 서로의 학습 내용을 지우지 않아야 한다.
func TestStoreTwoInstances(t *testing.T) {
	p := filepath.Join(t.TempDir(), "worklog-data.json")
	a, _ := OpenStore(p)
	b, _ := OpenStore(p)
	add := func(s *Store, no string) {
		if err := s.Update(func(d *Data) { d.Known = append(d.Known, no) }); err != nil {
			t.Fatal(err)
		}
	}
	add(a, "REQ-1")
	add(b, "REQ-2")
	if got := fmt.Sprint(b.Snapshot().Known); got != "[REQ-1 REQ-2]" {
		t.Errorf("Known %s", got)
	}
	os.Remove(p) // 파일이 없어지면 메모리 내용으로 다시 만든다
	add(b, "REQ-3")
	if got := fmt.Sprint(b.Snapshot().Known); got != "[REQ-1 REQ-2 REQ-3]" {
		t.Errorf("Known %s", got)
	}
}

// 같은 작업내용을 다시 배울 때 처리시간을 확인하지 않았더라도 앞서 확인한 분은 남긴다.
func TestTrimLearnedKeepsMinutes(t *testing.T) {
	l := func(work, detail string, min int) Learned {
		return Learned{Work: work, Gubun: "가", Detail: detail, Template: "OO", Minutes: min}
	}
	got := trimLearned([]Learned{l("a", "나", 45), l("a", "나", 0), l("b", "나", 20), l("b", "나", 30), l("c", "나", 10), l("c", "다", 0)})
	want := []Learned{l("a", "나", 45), l("b", "나", 30), l("c", "다", 0)}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}
