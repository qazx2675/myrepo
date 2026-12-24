package mockbmc

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
)

// registriesDir 은 /redfish/v1 밖에 있는 속성 레지스트리 폴더입니다 (Supermicro 방식).
const registriesDir = "/registries/"

// SettingsOptions 는 BIOS Settings 리소스(Bios/SD 등)의 벤더별 방식을 흉내 냅니다 (문서에 있는 동작의 합성).
type SettingsOptions struct {
	ETag         bool     // Settings GET 에 ETag 헤더를 준다 (내용이 바뀌면 값도 바뀜)
	NeedIfMatch  bool     // If-Match 가 없으면 428
	NoWildcard   bool     // If-Match: * 를 412 로 거부
	WildcardOnly bool     // If-Match 가 * 가 아니면 412 (ETag 를 쓸 수 없는 BMC)
	HideEmpty    bool     // 대기 중인 변경이 없으면 GET 404 (AMI 방식)
	Allow        string   // Settings GET 의 Allow 헤더
	PatchStatus  int      // PATCH 성공 상태 (0 이면 200)
	VisibleAfter int      // PATCH 뒤 GET 을 이만큼 할 때까지 새 값이 보이지 않음 (202 처리 지연)
	Drop         []string // 받아들인 척하고 버리는 속성
}

// otherChange 는 다른 사람이 끼어들어 바꾸는 것을 흉내 냅니다 (OtherUserSets).
type otherChange struct {
	after int
	attr  string
	value interface{}
}

func (s *Host) setPendingLocked(np, attr string, v interface{}) {
	if s.pending[np] == nil {
		s.pending[np] = map[string]interface{}{}
	}
	s.pending[np][attr] = v
}

// OtherUserSets 는 지금부터 Settings 를 after 번 더 읽은 직후 다른 사용자가 Pending 을 바꾼 것처럼 만듭니다 (0 이면 지금 바로).
// 읽은 횟수를 부른 때부터 세므로 그 앞의 점검이 몇 번 읽었는지와 상관없습니다. settings 는 소문자 정규 경로.
func (s *Host) OtherUserSets(settings string, after int, attr string, v interface{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if after <= 0 {
		s.setPendingLocked(settings, attr, v)
		return
	}
	s.otherChange = &otherChange{after: after, attr: attr, value: v}
}

func (s *Host) settingsETagLocked(np string) string {
	b, _ := s.getLocked(np)
	h := sha256.Sum256(b)
	return `"` + hex.EncodeToString(h[:6]) + `"`
}

// settingsGet 은 Settings 리소스 GET 을 대신 응답했으면 true 입니다.
func (s *Host) settingsGet(w *statusWriter, np string) bool {
	o := s.opts.Settings
	if o == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.settingsForLocked(np); !ok {
		return false
	}
	hidden := false
	if n, patched := s.setGets[np]; patched && n < o.VisibleAfter {
		s.setGets[np] = n + 1
		hidden = true
	}
	saved := s.pending[np]
	if hidden {
		s.pending[np] = nil
	}
	b, st := s.getLocked(np)
	tag := s.settingsETagLocked(np)
	empty := len(s.pending[np]) == 0
	s.pending[np] = saved
	if c := s.otherChange; c != nil {
		if c.after--; c.after == 0 {
			s.setPendingLocked(np, c.attr, c.value)
			s.otherChange = nil
		}
	}
	if o.HideEmpty && empty || st != http.StatusOK {
		writeErr(w, http.StatusNotFound, "ResourceMissingAtURI", "no pending settings")
		return true
	}
	if o.ETag {
		w.Header().Set("ETag", tag)
	}
	if o.Allow != "" {
		w.Header().Set("Allow", o.Allow)
	}
	writeJSON(w, http.StatusOK, b)
	return true
}

// settingsPrePatch 는 If-Match 조건으로 거부했으면 true 입니다.
func (s *Host) settingsPrePatch(w *statusWriter, r *http.Request, np string) bool {
	im := r.Header.Get("If-Match")
	s.mu.Lock()
	s.ifMatches = append(s.ifMatches, im)
	o := s.opts.Settings
	if o == nil {
		s.mu.Unlock()
		return false
	}
	_, ok := s.settingsForLocked(np)
	tag := s.settingsETagLocked(np)
	s.mu.Unlock()
	if !ok {
		return false
	}
	switch {
	case im == "" && o.NeedIfMatch:
		writeErr(w, http.StatusPreconditionRequired, "PreconditionRequired", "If-Match required")
		return true
	case im == "*" && o.NoWildcard, im != "" && im != "*" && (o.WildcardOnly || (o.ETag && im != tag)):
		writeErr(w, http.StatusPreconditionFailed, "PreconditionFailed", "ETag mismatch")
		return true
	}
	return false
}

func (s *Host) settingsDropLocked(attrs map[string]interface{}) map[string]interface{} {
	if s.opts.Settings == nil || len(s.opts.Settings.Drop) == 0 {
		return attrs
	}
	out := map[string]interface{}{}
	for k, v := range attrs {
		keep := true
		for _, d := range s.opts.Settings.Drop {
			keep = keep && !strings.EqualFold(d, k)
		}
		if keep {
			out[k] = v
		}
	}
	return out
}

func (s *Host) settingsPatchedLocked(np string) {
	if s.setGets == nil {
		s.setGets = map[string]int{}
	}
	s.setGets[np] = 0
}

func (s *Host) settingsPatchStatus() int {
	if s.opts.Settings != nil && s.opts.Settings.PatchStatus != 0 {
		return s.opts.Settings.PatchStatus
	}
	return http.StatusOK
}

// IfMatches 는 받은 PATCH 마다의 If-Match 헤더 값입니다 (없으면 "").
func (s *Host) IfMatches() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.ifMatches...)
}
