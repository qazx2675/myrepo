package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"sync"
)

// maxRev 는 자바스크립트가 정확히 다룰 수 있는 가장 큰 정수다.
const maxRev = 1<<53 - 1

var errDraftTaken = errors.New("다른 창에서 수정 중입니다. 이 창을 닫고 그 창에서 이어서 하세요")

// DraftData 는 worklog-draft.json 의 내용이다. Items 는 목록에 있는 인시던트만 담는다.
type DraftData struct {
	Rev   int64           `json:"rev"`
	Text  string          `json:"text"` // "날짜 번호" 목록
	Items []CSVItem       `json:"items"`
	Rows  json.RawMessage `json:"rows"` // 화면이 만든 그대로 둔다
}

// Draft 는 수정 중인 내용을 파일에 둔다. 저장할 때마다 번호(rev)가 새 임의 값으로 바뀌고,
// 파일의 번호를 아는 창만 덮어쓰거나 지울 수 있다. 파일이 없으면 번호는 0 이다.
// 그래서 지운 뒤에 옛 번호로 저장하면 0 과 달라 거절된다.
type Draft struct {
	path string
	mu   sync.Mutex
	rev  int64 // 이 프로그램이 마지막으로 읽거나 쓴 번호
}

// read 는 파일을 읽는다. 없으면 빈 값(번호 0)이고, 깨졌으면 옮겨 두고 없는 것으로 본다.
func (d *Draft) read() (DraftData, error) {
	b, err := os.ReadFile(d.path)
	if errors.Is(err, os.ErrNotExist) {
		return DraftData{}, nil
	}
	if err != nil {
		return DraftData{}, fmt.Errorf("초안 파일을 읽지 못했습니다: %w", err)
	}
	var data DraftData
	if json.Unmarshal(b, &data) == nil && data.Rev > 0 {
		return data, nil
	}
	if err := moveBroken(d.path); err != nil {
		return DraftData{}, fmt.Errorf("깨진 초안 파일을 옮기지 못했습니다: %w", err)
	}
	return DraftData{}, nil
}

// Load 는 저장된 초안이다. 없으면 nil.
func (d *Draft) Load() (*DraftData, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	cur, err := d.read()
	if err != nil {
		return nil, err
	}
	d.rev = cur.Rev
	if cur.Rev == 0 {
		return nil, nil
	}
	return &cur, nil
}

// Save 는 rev 가 파일의 번호와 같을 때만 저장하고 새 번호를 준다.
func (d *Draft) Save(rev int64, data DraftData) (int64, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	cur, err := d.read()
	if err != nil {
		return 0, err
	}
	if cur.Rev != rev {
		return 0, errDraftTaken
	}
	for data.Rev = rev; data.Rev == rev; {
		data.Rev = rand.Int64N(maxRev) + 1
	}
	b, err := json.Marshal(data)
	if err != nil {
		return 0, fmt.Errorf("초안을 만들지 못했습니다: %w", err)
	}
	if err := writeFileAtomic(d.path, b); err != nil {
		return 0, err
	}
	d.rev = data.Rev
	return data.Rev, nil
}

// remove 는 파일을 지운다. 지우고 나면 번호는 0 이다.
func (d *Draft) remove() error {
	if err := os.Remove(d.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("초안 파일을 지우지 못했습니다: %w", err)
	}
	d.rev = 0
	return nil
}

// Clear 는 사용자가 새로 시작할 때 초안을 지운다. 다른 창의 초안이면 지우지 않는다.
func (d *Draft) Clear(rev int64) (int64, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	cur, err := d.read()
	if err != nil {
		return rev, err
	}
	if cur.Rev != 0 && cur.Rev != rev {
		return rev, errDraftTaken
	}
	if err := d.remove(); err != nil {
		return rev, err
	}
	return 0, nil
}

// Finish 는 엑셀을 만든 뒤 초안을 지우고, 화면이 다음 저장에 쓸 번호를 준다.
// 만드는 동안 이 창에서 더 고친 초안과 다른 창의 초안은 지우지 않는다.
func (d *Draft) Finish(rev int64) (int64, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	cur, err := d.read()
	if err != nil {
		return rev, err
	}
	if cur.Rev != 0 && cur.Rev != rev {
		if cur.Rev == d.rev {
			return cur.Rev, nil
		}
		return rev, nil // 다른 창의 초안. 이 번호로 저장하면 거절된다
	}
	if err := d.remove(); err != nil {
		return rev, err
	}
	return 0, nil
}

// Last 는 이 프로그램이 마지막으로 읽거나 쓴 번호다.
func (d *Draft) Last() int64 {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.rev
}
