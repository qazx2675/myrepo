package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Data 는 PC에 저장하는 내용이다. 인시던트 본문과 코멘트는 저장하지 않는다.
type Data struct {
	RefPath  string    `json:"refPath"`
	HistPath string    `json:"histPath"`
	RefTime  string    `json:"refTime"` // 마지막으로 읽은 시각
	HistTime string    `json:"histTime"`
	Refs     []RefRow  `json:"refs"`
	Hist     []HistRow `json:"hist"`
	Learned  []Learned `json:"learned"`
	Known    []string  `json:"known"`
}

const maxLearned = 2000

// Store 는 worklog-data.json 을 읽고 쓴다.
type Store struct {
	path string
	mu   sync.Mutex
	data Data
}

// OpenStore 는 파일을 읽는다. 파일이 없으면 빈 상태로 시작하고, 깨졌으면 옮겨 두고 빈 상태로 시작한다.
func OpenStore(path string) (*Store, error) {
	s := &Store{path: path}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("데이터 파일을 읽지 못했습니다: %w", err)
	}
	if err := json.Unmarshal(b, &s.data); err != nil {
		s.data = Data{}
		bak := fmt.Sprintf("%s.broken-%s", path, time.Now().Format("20060102-150405"))
		if err := os.Rename(path, bak); err != nil {
			return nil, fmt.Errorf("깨진 데이터 파일을 옮기지 못했습니다: %w", err)
		}
	}
	return s, nil
}

func cloneData(d Data) Data {
	d.Refs = append([]RefRow(nil), d.Refs...)
	d.Hist = append([]HistRow(nil), d.Hist...)
	d.Learned = append([]Learned(nil), d.Learned...)
	d.Known = append([]string(nil), d.Known...)
	return d
}

// Snapshot 은 현재 내용의 복사본이다.
func (s *Store) Snapshot() Data {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cloneData(s.data)
}

// trimLearned 는 같은 작업내용을 하나로 줄이고(최신 유지) 최근 maxLearned 개만 남긴다.
func trimLearned(in []Learned) []Learned {
	seen := map[string]bool{}
	var rev []Learned
	for i := len(in) - 1; i >= 0; i-- {
		if seen[in[i].Work] {
			continue
		}
		seen[in[i].Work] = true
		rev = append(rev, in[i])
		if len(rev) == maxLearned {
			break
		}
	}
	out := make([]Learned, len(rev))
	for i, l := range rev {
		out[len(rev)-1-i] = l
	}
	return out
}

// Update 는 복사본에 fn 을 적용하고 임시 파일에 쓴 뒤 바꿔치기로 저장한다. 실패하면 메모리도 그대로다.
func (s *Store) Update(fn func(*Data)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := cloneData(s.data)
	// 다른 창이 그동안 저장한 내용을 덮어쓰지 않도록 파일을 다시 읽는다.
	if b, err := os.ReadFile(s.path); err == nil {
		var disk Data
		if json.Unmarshal(b, &disk) == nil {
			d = disk
		}
	}
	fn(&d)
	d.Learned = trimLearned(d.Learned)
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return fmt.Errorf("데이터를 만들지 못했습니다: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), "worklog-data-*.tmp")
	if err != nil {
		return fmt.Errorf("데이터 파일을 저장하지 못했습니다: %w", err)
	}
	_, werr := tmp.Write(b)
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		os.Remove(tmp.Name())
		return fmt.Errorf("데이터 파일을 저장하지 못했습니다: %v", errors.Join(werr, cerr))
	}
	if err := os.Rename(tmp.Name(), s.path); err != nil {
		os.Remove(tmp.Name())
		return fmt.Errorf("데이터 파일을 저장하지 못했습니다: %w", err)
	}
	s.data = d
	return nil
}
