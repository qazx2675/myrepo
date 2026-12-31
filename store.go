package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Data 는 PC에 저장하는 내용이다. 인시던트 본문과 코멘트는 저장하지 않는다.
type Data struct {
	RefPath   string    `json:"refPath"`
	HistPath  string    `json:"histPath"`
	RefTime   string    `json:"refTime"` // 마지막으로 읽은 시각
	HistTime  string    `json:"histTime"`
	HistCount int       `json:"histCount"` // 과거 기록의 줄 수. 줄은 worklog-history.json 에 있다
	Refs      []RefRow  `json:"refs"`
	Learned   []Learned `json:"learned"`
	Known     []string  `json:"known"`
	// OldHist 는 v0.2.0 까지 이 파일에 두던 과거 기록이다. 처음 켤 때 worklog-history.json 으로 옮기고 비운다.
	OldHist []HistRow `json:"hist,omitempty"`
	// Settings 는 한 번도 저장하지 않았으면 nil 이다. 그러면 기본값을 쓴다.
	Settings *Settings `json:"settings,omitempty"`
	// SettingsRev 는 설정을 저장할 때마다 바뀌는 임의 번호다. 설정을 저장한 적이 없으면 0 이다. 두 창이 서로 덮어쓰지 않게 한다.
	SettingsRev int64 `json:"settingsRev,omitempty"`
	// RefSheet 는 기준표가 든 시트의 값이다. 시간 함수가 기준표를 참조할 때 결과 파일에 넣는다. v0.2.0 자료에는 없다.
	RefSheet *RefSheet `json:"refSheet,omitempty"`

	// Times 는 시간 데이터 엑셀(세부내용, 분)이다.
	TimePath string    `json:"timePath,omitempty"`
	TimeRead string    `json:"timeRead,omitempty"`
	Times    []TimeRow `json:"times,omitempty"`
	UI       UIPrefs   `json:"ui"`

	HostClean int `json:"hostClean,omitempty"` // 저장된 학습에서 호스트 이름을 지운 판

	rev int64 // 저장할 때마다 늘어난다. 색인을 다시 만들지 정하는 데 쓴다
}

func (d Data) refSheetName() string {
	if d.RefSheet == nil {
		return ""
	}
	return d.RefSheet.Name
}

func (d Data) histCount() int { return max(d.HistCount, len(d.OldHist)) }

const maxLearned = 2000

// Store 는 worklog-data.json 을 읽고 쓴다.
type Store struct {
	path   string
	mu     sync.Mutex
	data   Data
	histMu sync.Mutex // 과거 기록 파일은 한 번에 하나씩 읽고 쓴다
	usesMu sync.Mutex // 사용 횟수 파일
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
		if err := moveBroken(path); err != nil {
			return nil, fmt.Errorf("깨진 데이터 파일을 옮기지 못했습니다: %w", err)
		}
	}
	return s, nil
}

// moveBroken 은 깨진 파일을 지우지 않고 옆으로 옮긴다.
func moveBroken(path string) error {
	return os.Rename(path, fmt.Sprintf("%s.broken-%s", path, time.Now().Format("20060102-150405")))
}

// writeFileAtomic 은 임시 파일에 다 쓴 뒤 바꿔치기한다. 도중에 PC가 꺼져도 이전 파일이 남는다.
func writeFileAtomic(path string, b []byte) error {
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	tmp, err := os.CreateTemp(filepath.Dir(path), name+"-*.tmp")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(b)
	if err := errors.Join(werr, tmp.Sync(), tmp.Close()); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}

func cloneData(d Data) Data {
	d.Refs = append([]RefRow(nil), d.Refs...)
	d.Learned = append([]Learned(nil), d.Learned...)
	d.Known = append([]string(nil), d.Known...)
	if d.RefSheet != nil { // 칸은 만든 뒤 바꾸지 않으므로 겉만 복사한다
		c := *d.RefSheet
		d.RefSheet = &c
	}
	if d.Settings != nil {
		c := d.Cfg()
		d.Settings = &c
	}
	return d
}

// Snapshot 은 현재 내용의 복사본이다.
func (s *Store) Snapshot() Data {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := cloneData(s.data)
	applyTimes(d.Refs, d.Times) // 복사본만 바꾼다. 파일의 기준표는 그대로다
	return d
}

// Rev 는 지금까지 저장한 횟수다.
func (s *Store) Rev() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.data.rev
}

// trimLearned 는 같은 작업내용을 하나로 줄이고(최신 유지) 최근 maxLearned 개만 남긴다.
func trimLearned(in []Learned) []Learned {
	seen := map[string]int{} // 작업내용 -> rev 에서의 위치
	var rev []Learned
	for i := len(in) - 1; i >= 0; i-- {
		if at, ok := seen[in[i].Work]; ok {
			// 최신 것에 처리시간이 없으면, 같은 기준표 행에 앞서 확인한 분을 물려받는다
			if r := &rev[at]; r.Minutes == 0 && in[i].Minutes > 0 && in[i].Gubun == r.Gubun && in[i].Detail == r.Detail && in[i].Template == r.Template {
				r.Minutes = in[i].Minutes
			}
			continue
		}
		seen[in[i].Work] = len(rev)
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

// Update 는 과거 기록을 뺀 자료를 바꾼다. 복사본에 fn 을 적용하고 임시 파일에 쓴 뒤 바꿔치기로 저장한다. 실패하면 메모리도 그대로다.
func (s *Store) Update(fn func(*Data)) error {
	return s.UpdateIf(func(d *Data) error { fn(d); return nil })
}

// UpdateIf 는 Update 와 같지만 fn 이 오류를 주면 아무것도 저장하지 않고 그 오류를 그대로 준다.
// fn 은 다른 창이 저장한 내용까지 다시 읽은 뒤에 불리므로, 번호를 확인하는 데 쓸 수 있다.
func (s *Store) UpdateIf(fn func(*Data) error) error {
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
	if err := fn(&d); err != nil {
		return err
	}
	d.Learned = trimLearned(d.Learned)
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return fmt.Errorf("데이터를 만들지 못했습니다: %w", err)
	}
	if err := writeFileAtomic(s.path, b); err != nil {
		return fmt.Errorf("데이터 파일을 저장하지 못했습니다: %w", err)
	}
	d.rev = s.data.rev + 1
	s.data = d
	return nil
}
