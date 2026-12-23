package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// State 는 고른 스크립트와 메모다. 키는 Entry.Raw.
type State struct {
	Sel  map[string]bool
	Memo map[string]string
}

func LoadState(path string) (State, error) {
	s := State{Sel: map[string]bool{}, Memo: map[string]string{}}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	var g State
	if err := json.Unmarshal(b, &g); err != nil {
		return s, err
	}
	if g.Sel != nil {
		s.Sel = g.Sel
	}
	if g.Memo != nil {
		s.Memo = g.Memo
	}
	return s, nil
}

// Save 는 임시 파일에 쓴 뒤 이름을 바꾼다 (권한 0600).
func (s State) Save(path string) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".chkscan_state.*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(b)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp, 0o600)
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}
