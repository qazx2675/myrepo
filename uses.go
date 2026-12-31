package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"unicode/utf8"
)

// 묶음과 인프라구분을 고른 횟수. 목록에서 많이 쓴 것을 위에 보인다.
// 자주 바뀌므로 설정·자료 파일과 따로 둔다(설정 번호 충돌이나 색인 다시 만들기가 없다).
const (
	usesName    = "worklog-uses.json"
	maxUses     = 5000
	maxUseRunes = 1200
	maxUseCount = 1 << 30
)

func (s *Server) usesPath() string { return filepath.Join(filepath.Dir(s.st.path), usesName) }

// readUses 는 usesMu 를 잡고 부른다. 파일이 없거나 깨졌으면 빈 것으로 시작한다.
func (s *Server) readUses() map[string]int {
	out := map[string]int{}
	if b, err := os.ReadFile(s.usesPath()); err == nil && json.Unmarshal(b, &out) != nil {
		out = map[string]int{}
	}
	if out == nil {
		out = map[string]int{}
	}
	return out
}

func (s *Server) writeUses(m map[string]int) error {
	b, err := json.MarshalIndent(m, "", " ")
	if err != nil {
		return err
	}
	return writeFileAtomic(s.usesPath(), b)
}

func (s *Server) uses() map[string]int {
	s.st.usesMu.Lock()
	defer s.st.usesMu.Unlock()
	return s.readUses()
}

// cleanUses 는 가져온 파일의 값에서 쓸 수 있는 것만 남긴다.
func cleanUses(in map[string]int) map[string]int {
	out := map[string]int{}
	for k, n := range in {
		if k != "" && n > 0 && utf8.RuneCountInString(k) <= maxUseRunes && len(out) < maxUses {
			out[k] = min(n, maxUseCount)
		}
	}
	return out
}

// mergeUses 는 열쇠마다 큰 쪽을 남긴다. 같은 파일을 다시 가져와도 늘지 않는다.
func mergeUses(mine, other map[string]int) map[string]int {
	out := map[string]int{}
	for k, n := range mine {
		out[k] = n
	}
	for k, n := range other {
		out[k] = max(out[k], n)
	}
	return cleanUses(out)
}

func (s *Server) handleUses(w http.ResponseWriter, _ *http.Request) {
	reply(w, http.StatusOK, map[string]any{"uses": s.uses()})
}

func (s *Server) handleUse(w http.ResponseWriter, r *http.Request) {
	var req struct{ Key string }
	if !readBody(w, r, &req) {
		return
	}
	if req.Key == "" || utf8.RuneCountInString(req.Key) > maxUseRunes {
		fail(w, http.StatusBadRequest, "셀 수 없는 값입니다")
		return
	}
	s.st.usesMu.Lock()
	defer s.st.usesMu.Unlock()
	m := s.readUses()
	if _, ok := m[req.Key]; !ok && len(m) >= maxUses { // 가장 적게 쓴 것 하나를 버린다
		low := ""
		for k, n := range m {
			if low == "" || n < m[low] {
				low = k
			}
		}
		delete(m, low)
	}
	m[req.Key] = min(m[req.Key]+1, maxUseCount)
	if err := s.writeUses(m); err != nil {
		fail(w, http.StatusInternalServerError, saveFailed)
		return
	}
	reply(w, http.StatusOK, map[string]int{"n": m[req.Key]})
}
