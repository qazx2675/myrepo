package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	backupName    = "worklog-settings-backup.json"
	shareKind     = "worklog-settings"
	shareVersion  = 1
	shareName     = "업무량_설정.json"
	maxShareBytes = 4 << 20
)

// shareParts 는 설정 파일에 넣을 수 있는 부분이다. 화면의 이름과 같다.
var shareParts = []struct{ Key, Name string }{
	{"rules", "조건별 점수 규칙"}, {"weights", "단어 가중치"}, {"ignore", "제외 단어"},
	{"infra", "인프라구분"}, {"phrases", "직접 지정 문구"}, {"time", "날짜별 목표 시간"},
	{"bundles", "묶음"}, {"follow", "아래 행 자동 추가"}, {"repeat", "반복 추가"},
	{"hostRules", "호스트 이름 규칙"}, {"hostWorks", "호스트를 넣을 작업내용"}, {"infraRules", "인프라구분 규칙"}, {"skills", "/명령"},
	{"uses", "묶음·인프라 사용 횟수"},
	{"local", "한 글에만 쓰는 가중치·예외"}, {"learned", "확인해서 학습한 작업"}, {"features", "켜고 끈 자동 기능"},
}

var (
	errSettingsTaken = errors.New("다른 창에서 설정을 바꿨습니다. [새로 불러오기]를 눌러 최신 설정을 확인한 뒤 다시 바꾸세요")
	errNoBackup      = errors.New("되돌릴 가져오기가 없습니다")
)

// importError 는 가져올 수 없는 파일이나 결과다. 아무것도 바꾸지 않았다.
type importError struct {
	msg    string
	status int
}

func (e *importError) Error() string { return e.msg }

func badFile(format string, a ...any) error {
	return &importError{fmt.Sprintf(format, a...), http.StatusBadRequest}
}

// newSettingsRev 는 old 와 다른 새 임의 번호다. 0 은 "저장한 적 없음"이라 쓰지 않는다.
func newSettingsRev(old int64) int64 {
	for {
		if v := rand.Int64N(maxRev) + 1; v != old {
			return v
		}
	}
}

// ---------- 설정 읽기와 저장 ----------

// settingsReply 는 설정과 화면이 함께 알아야 할 것이다.
type settingsReply struct {
	Settings
	Rev       int64 `json:"rev"`
	HasBackup bool  `json:"hasBackup"`
	RefCount  int   `json:"refCount"`
	Unknown   []int `json:"unknown"` // 기준표에 없는 항목을 가리키는 조건의 번호(0부터)
}

func (s *Server) backupPath() string { return filepath.Join(filepath.Dir(s.st.path), backupName) }

func (s *Server) hasBackup() bool {
	_, err := os.Stat(s.backupPath())
	return err == nil
}

func (s *Server) replyOf(cfg Settings, rev int64, refs []RefRow) settingsReply {
	return settingsReply{Settings: cfg, Rev: rev, HasBackup: s.hasBackup(), RefCount: len(refs), Unknown: unknownRules(cfg.Rules, refs)}
}

// unknownRules 는 항목이 지금 기준표에 없는 조건의 번호다. 세부내용이 비어 있으면 그 구분이 하나라도 있으면 된다.
func unknownRules(rules []Rule, refs []RefRow) []int {
	keys := map[string]bool{}
	for _, r := range refs {
		keys[pairKey(r.Gubun, r.Detail)] = true
	}
	out := []int{}
	for i, r := range rules {
		want := pairKey(r.Gubun, r.Detail)
		known := keys[want]
		if !known && r.Detail == "" {
			for k := range keys {
				if strings.HasPrefix(k, want) {
					known = true
					break
				}
			}
		}
		if !known {
			out = append(out, i)
		}
	}
	return out
}

func (s *Server) handleSettingsGet(w http.ResponseWriter, _ *http.Request) {
	d := s.st.Snapshot()
	reply(w, http.StatusOK, s.replyOf(d.Cfg(), d.SettingsRev, d.Refs))
}

// failSettings 는 잘못된 값을 어느 카드의 것인지와 함께 알린다.
func failSettings(w http.ResponseWriter, err error) {
	reply(w, http.StatusBadRequest, map[string]string{"error": err.Error(), "field": fieldOf(err)})
}

// replyStoreError 는 번호 충돌과 저장 실패를 응답으로 바꾼다. 원문 오류에는 폴더 경로가 있어 쓰지 않는다.
func replyStoreError(w http.ResponseWriter, err error) {
	var ie *importError
	switch {
	case errors.Is(err, errSettingsTaken):
		reply(w, http.StatusConflict, map[string]any{"error": err.Error(), "conflict": true})
	case errors.Is(err, errNoBackup):
		fail(w, http.StatusNotFound, err.Error())
	case errors.As(err, &ie):
		fail(w, ie.status, ie.msg)
	default:
		fail(w, http.StatusInternalServerError, "설정을 저장하지 못했습니다. 프로그램 폴더에 쓸 수 있는지 확인하세요")
	}
}

// handleSettingsSave 는 설정 전체를 바꾼다. rev 가 지금 번호와 같을 때만 저장한다. 과거 기록 파일은 건드리지 않는다.
func (s *Server) handleSettingsSave(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Settings
		Rev *int64 `json:"rev"`
	}
	if !readBody(w, r, &req) {
		return
	}
	if req.Rev == nil {
		fail(w, http.StatusBadRequest, "설정 번호가 없는 요청입니다. 화면을 다시 불러오세요")
		return
	}
	cfg, err := NormalizeSettings(req.Settings)
	if err != nil {
		failSettings(w, err)
		return
	}
	var rev int64
	var refs []RefRow
	err = s.st.UpdateIf(func(d *Data) error {
		if d.SettingsRev != *req.Rev {
			return errSettingsTaken
		}
		rev, refs = newSettingsRev(d.SettingsRev), d.Refs
		d.Settings, d.SettingsRev = &cfg, rev
		return nil
	})
	if err != nil {
		replyStoreError(w, err)
		return
	}
	reply(w, http.StatusOK, s.replyOf(cfg, rev, refs))
}

// ---------- 점수 시험 ----------

type testCandidate struct {
	Row    int       `json:"row"`
	Gubun  string    `json:"gubun"`
	Detail string    `json:"detail"`
	Points int       `json:"points"`
	Base   int       `json:"base"`
	Why    []RuleHit `json:"why"`
}

// matchedRules 는 조건마다 이 글에서 맞는지다. 점수를 매길 때와 같이 다듬은 글에서 같은 방법으로 본다.
func matchedRules(rules []Rule, ignore []string, text string) []bool {
	low := foldText(prepDetail(text, foldedByLength(ignore)))
	out := make([]bool, len(rules))
	for i, r := range rules {
		if !r.On || len(r.Words) == 0 {
			continue
		}
		b := boundRule{Rule: r}
		for _, w := range r.Words {
			b.low = append(b.low, foldText(w))
		}
		out[i] = len(b.found(low)) > 0
	}
	return out
}

// handleSettingsTest 는 저장하지 않은 설정으로 글의 점수를 매긴다. 아무것도 저장하지 않는다.
// 과거 기록 색인이 준비되지 않았으면 기다리지 않고 기준표만으로 계산하며 ready 가 false 다.
func (s *Server) handleSettingsTest(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Settings Settings `json:"settings"`
		Text     string   `json:"text"`
	}
	if !readBody(w, r, &req) {
		return
	}
	cfg, err := NormalizeSettings(req.Settings)
	if err != nil {
		failSettings(w, err)
		return
	}
	s.preparePast()
	ready, histErr := s.past.ready()
	var m *Matcher
	if ready {
		ix, ok := s.index(r.Context())
		if !ok {
			return // 화면이 요청을 거두었다
		}
		m = ix.m
	} else {
		d := s.st.Snapshot()
		m = newMatcher(d.Refs, NewPast(nil), d.Learned, cfg)
	}
	a := RankWith(m, cfg, req.Text)
	cands := make([]testCandidate, 0, len(a.Candidates))
	for _, c := range a.Candidates {
		ref := m.refs[c.Row]
		why := c.Why
		if why == nil {
			why = []RuleHit{}
		}
		cands = append(cands, testCandidate{c.Row, ref.Gubun, ref.Detail, c.Points, c.Base, why})
	}
	reply(w, http.StatusOK, map[string]any{
		"key": detailKey(req.Text), "ready": ready, "histError": histErr, "refCount": len(m.refs),
		"candidates": cands, "suggestion": a.Suggestion,
		"matched": matchedRules(cfg.Rules, cfg.Ignore, req.Text), "unknown": unknownRules(cfg.Rules, m.refs),
	})
}

// ---------- 내보내기 ----------

type sharePhrases struct {
	Items      []string `json:"items"`
	UsePhrases bool     `json:"usePhrases"`
	UseHistory bool     `json:"useHistory"`
}

type shareTime struct {
	Target int `json:"target"` // 예전 파일의 formula 는 읽지 않는다
}

// shareFile 은 설정 파일의 내용이다. 고른 부분만 nil 이 아니다.
type shareFile struct {
	Kind    string    `json:"kind"`
	Version int       `json:"version"`
	Rules   *[]Rule   `json:"rules,omitempty"`
	Weights *[]Weight `json:"weights,omitempty"`
	Ignore  *[]string `json:"ignore,omitempty"`
	Infra   *[]string `json:"infra,omitempty"`
	// 인프라 항목과 함께 다닌다. 예전 판이 infra 목록을 읽을 수 있게 따로 둔다
	InfraOnpremName *string         `json:"infraOnpremName,omitempty"`
	InfraDefault    *string         `json:"infraDefault,omitempty"`
	Phrases         *sharePhrases   `json:"phrases,omitempty"`
	Time            *shareTime      `json:"time,omitempty"`
	Bundles         *[]string       `json:"bundles,omitempty"`
	Follow          *[]string       `json:"follow,omitempty"`
	Repeat          *[]string       `json:"repeat,omitempty"`
	HostRules       *[]string       `json:"hostRules,omitempty"`
	HostWorks       *[]string       `json:"hostWorks,omitempty"`
	InfraRules      *[]string       `json:"infraRules,omitempty"`
	Skills          *[]string       `json:"skills,omitempty"`
	Uses            *map[string]int `json:"uses,omitempty"`
	Local           *[]LocalWeights `json:"local,omitempty"`
	Learned         *[]Learned      `json:"learned,omitempty"`  // 설정이 아니라 자료 파일의 학습 기록이다
	Features        *[]string       `json:"features,omitempty"` // 화면에서 끈 자동 기능
}

// handleSettingsExport 는 저장된 설정에서 고른 부분만 파일 내용으로 만든다.
// 과거 기록, 요청자 이름, 인시던트 글, 파일 경로는 설정에 없으므로 들어갈 수 없다.
func (s *Server) handleSettingsExport(w http.ResponseWriter, r *http.Request) {
	var req struct{ Parts []string }
	if !readBody(w, r, &req) {
		return
	}
	if len(req.Parts) == 0 {
		fail(w, http.StatusBadRequest, "내보낼 항목을 하나 이상 고르세요")
		return
	}
	snap := s.st.Snapshot()
	cfg := snap.Cfg()
	out := shareFile{Kind: shareKind, Version: shareVersion}
	for _, p := range req.Parts {
		switch p {
		case "rules":
			out.Rules = &cfg.Rules
		case "weights":
			out.Weights = &cfg.Weights
		case "ignore":
			out.Ignore = &cfg.Ignore
		case "infra":
			out.Infra, out.InfraOnpremName, out.InfraDefault = &cfg.Infra, &cfg.InfraOnpremName, &cfg.InfraDefault
		case "phrases":
			out.Phrases = &sharePhrases{cfg.Phrases, cfg.UsePhrases, cfg.UseHistory}
		case "time":
			out.Time = &shareTime{cfg.Target}
		case "bundles":
			out.Bundles = &cfg.Bundles
		case "follow":
			out.Follow = &cfg.Follow
		case "repeat":
			out.Repeat = &cfg.Repeat
		case "hostRules":
			out.HostRules = &cfg.HostRules
		case "hostWorks":
			out.HostWorks = &cfg.HostWorks
		case "infraRules":
			out.InfraRules = &cfg.InfraRules
		case "skills":
			out.Skills = &cfg.Skills
		case "uses":
			u := s.uses()
			out.Uses = &u
		case "local":
			out.Local = &cfg.Local
		case "learned":
			v := append([]Learned{}, snap.Learned...)
			out.Learned = &v
		case "features":
			v := append([]string{}, snap.UI.Off...)
			out.Features = &v
		default:
			fail(w, http.StatusBadRequest, "내보낼 수 없는 항목입니다")
			return
		}
	}
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		fail(w, http.StatusInternalServerError, internalError)
		return
	}
	reply(w, http.StatusOK, map[string]string{"name": shareName, "content": string(b)})
}

// ---------- 가져오기 검사 ----------

// readShare 는 요청 본문(파일 그대로)을 읽는다. 1MB 를 넘으면 거절한다.
func readShare(r *http.Request) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r.Body, maxShareBytes+1))
	if err != nil || len(b) > maxShareBytes {
		return nil, &importError{"파일이 4MB보다 큽니다. 설정 파일이 맞는지 확인하세요", http.StatusRequestEntityTooLarge}
	}
	return b, nil
}

// parseShare 는 파일 전체를 검사하고 정리한 내용을 준다. 하나라도 틀리면 오류이고 아무것도 바꾸지 않는다.
// 모르는 항목은 무시한다.
func parseShare(b []byte) (*shareFile, error) {
	if len(b) > maxShareBytes {
		return nil, &importError{"파일이 4MB보다 큽니다. 설정 파일이 맞는지 확인하세요", http.StatusRequestEntityTooLarge}
	}
	b = bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
	if !utf8.Valid(b) {
		return nil, badFile("UTF-8 로 저장된 글 파일이 아닙니다. 이 프로그램이 내보낸 설정 파일을 고르세요")
	}
	var raw map[string]json.RawMessage
	if json.Unmarshal(b, &raw) != nil {
		return nil, badFile("업무정리툴 설정 파일이 아닙니다 (JSON 형식이 아님)")
	}
	var kind string
	if json.Unmarshal(raw["kind"], &kind) != nil || kind != shareKind {
		return nil, badFile("업무정리툴 설정 파일이 아닙니다")
	}
	var ver float64
	if json.Unmarshal(raw["version"], &ver) != nil || ver < 1 || ver != float64(int(ver)) {
		return nil, badFile("설정 파일의 버전을 읽을 수 없습니다")
	}
	if int(ver) > shareVersion {
		return nil, badFile("더 새로운 버전(%d)의 프로그램이 만든 파일입니다. 이 프로그램은 버전 %d까지 읽습니다. 프로그램을 새 버전으로 바꾼 뒤 가져오세요", int(ver), shareVersion)
	}
	f := &shareFile{Kind: shareKind, Version: int(ver)}
	present := func(key string) bool { v, ok := raw[key]; return ok && string(bytes.TrimSpace(v)) != "null" }
	name := func(key string) string {
		for _, p := range shareParts {
			if p.Key == key {
				return p.Name
			}
		}
		return key
	}
	typed := func(key string, dst any) error {
		if err := json.Unmarshal(raw[key], dst); err != nil {
			return badFile("파일의 '%s' 항목 형식이 맞지 않습니다", name(key))
		}
		return nil
	}
	wrap := func(key string, err error) error { return badFile("파일의 '%s' 항목: %v", name(key), err) }
	var err error
	if present("rules") {
		var v []Rule
		if err = typed("rules", &v); err != nil {
			return nil, err
		}
		if v, err = cleanRules(v); err != nil {
			return nil, wrap("rules", err)
		}
		f.Rules = &v
	}
	if present("weights") {
		var v []Weight
		if err = typed("weights", &v); err != nil {
			return nil, err
		}
		if v, err = cleanWeights(v); err != nil {
			return nil, wrap("weights", err)
		}
		f.Weights = &v
	}
	lists := []struct {
		key, label string
		max, runes int
	}{{"ignore", "무시할 문자열", maxIgnore, maxIgnoreRunes}, {"infra", "인프라구분", maxInfra, maxInfraRunes}}
	for _, l := range lists {
		if !present(l.key) {
			continue
		}
		var v []string
		if err = typed(l.key, &v); err != nil {
			return nil, err
		}
		if v, err = cleanList(l.label, v, l.max, l.runes); err != nil {
			return nil, wrap(l.key, err)
		}
		if l.key == "ignore" {
			f.Ignore = &v
		} else {
			f.Infra = &v
		}
	}
	for _, l := range []struct {
		key string
		dst **[]string
	}{{"bundles", &f.Bundles}, {"follow", &f.Follow}, {"repeat", &f.Repeat}, {"hostRules", &f.HostRules}, {"hostWorks", &f.HostWorks}, {"infraRules", &f.InfraRules}, {"skills", &f.Skills}} {
		if !present(l.key) {
			continue
		}
		var v []string
		if err = typed(l.key, &v); err != nil {
			return nil, err
		}
		if v, err = cleanList(name(l.key), v, maxBundles, maxBundleRunes); err != nil {
			return nil, wrap(l.key, err)
		}
		*l.dst = &v
	}
	// 파일의 값을 저장값으로 맞춘다. 예전 파일의 On-Premises 가 새 값으로 겹쳐 세어지지 않게 한다
	opName := ""
	for _, l := range []struct {
		key string
		dst **string
	}{{"infraOnpremName", &f.InfraOnpremName}, {"infraDefault", &f.InfraDefault}} {
		if !present(l.key) {
			continue
		}
		var v string
		if json.Unmarshal(raw[l.key], &v) != nil {
			return nil, badFile("파일의 '인프라구분' 항목 형식이 맞지 않습니다")
		}
		*l.dst = &v
	}
	if f.InfraOnpremName != nil || f.InfraDefault != nil {
		var in, def string
		if f.InfraOnpremName != nil {
			in = *f.InfraOnpremName
		}
		if f.InfraDefault != nil {
			def = *f.InfraDefault
		}
		n, d, err := cleanInfraNames(in, def)
		if err != nil {
			return nil, wrap("infra", err)
		}
		if f.InfraOnpremName != nil {
			f.InfraOnpremName, opName = &n, n
		}
		if f.InfraDefault != nil {
			f.InfraDefault = &d
		}
	}
	if f.Infra != nil {
		for i, v := range *f.Infra {
			(*f.Infra)[i] = canonInfra(v, opName)
		}
		*f.Infra = distinct(*f.Infra)
	}
	if f.InfraRules != nil {
		canonInfraRules(*f.InfraRules, opName)
	}
	if present("phrases") {
		var v sharePhrases
		if err = typed("phrases", &v); err != nil {
			return nil, err
		}
		if v.Items, err = cleanList("자동완성 문구", v.Items, maxPhrases, maxPhraseRune); err != nil {
			return nil, wrap("phrases", err)
		}
		f.Phrases = &v
	}
	if present("time") {
		var v shareTime
		if err = typed("time", &v); err != nil {
			return nil, err
		}
		if v.Target < 1 || v.Target > maxMinutes {
			return nil, wrap("time", fmt.Errorf("하루 목표 시간은 1~%d분 사이여야 합니다", maxMinutes))
		}
		f.Time = &v
	}
	if present("uses") {
		var v map[string]int
		if err = typed("uses", &v); err != nil {
			return nil, err
		}
		v = cleanUses(v)
		f.Uses = &v
	}
	if present("local") {
		var v []LocalWeights
		if err = typed("local", &v); err != nil {
			return nil, err
		}
		if v, err = cleanLocal(v); err != nil {
			return nil, wrap("local", err)
		}
		f.Local = &v
	}
	if present("learned") {
		var v []Learned
		if err = typed("learned", &v); err != nil {
			return nil, err
		}
		v = slices.DeleteFunc(v, func(l Learned) bool { return l.Work == "" || l.Gubun == "" || l.Detail == "" })
		if len(v) > maxLearned {
			v = v[len(v)-maxLearned:]
		}
		f.Learned = &v
	}
	if present("features") {
		var v []string
		if err = typed("features", &v); err != nil {
			return nil, err
		}
		if v, err = cleanList("자동 기능", v, 100, 20); err != nil {
			return nil, wrap("features", err)
		}
		f.Features = &v
	}
	if f.Rules == nil && f.Weights == nil && f.Ignore == nil && f.Infra == nil && f.Phrases == nil && f.Time == nil &&
		f.Bundles == nil && f.Follow == nil && f.Repeat == nil && f.HostRules == nil && f.HostWorks == nil && f.InfraRules == nil && f.Skills == nil && f.Uses == nil && f.Local == nil && f.Learned == nil && f.Features == nil {
		return nil, badFile("가져올 항목이 없는 파일입니다")
	}
	return f, nil
}

// ---------- 합치기와 바꾸기 ----------

func ruleKey(r Rule) string {
	ws := make([]string, len(r.Words))
	for i, w := range r.Words {
		ws[i] = foldText(w)
	}
	slices.Sort(ws)
	return strings.Join([]string{r.Mode, foldText(r.Gubun), foldText(r.Detail), strings.Join(ws, "\x01")}, "\x00")
}

// mergeBy 는 mine 뒤에 other 의 새 것을 붙인다. 열쇠가 같은 것(대소문자 무시)은 mine 의 것만 남는다.
func mergeBy[T any](mine, other []T, key func(T) string) []T {
	out := slices.Clone(mine)
	seen := map[string]bool{}
	for _, v := range out {
		seen[key(v)] = true
	}
	for _, v := range other {
		if k := key(v); !seen[k] {
			seen[k] = true
			out = append(out, v)
		}
	}
	return out
}

func countNew[T any](mine, other []T, key func(T) string) int {
	return len(mergeBy(mine, other, key)) - len(mergeBy(mine, nil, key))
}

func strKey(s string) string         { return foldText(s) }
func localKey(l LocalWeights) string { return l.Key }
func learnedKey(l Learned) string {
	return foldText(l.Work) + "\x00" + pairKey(l.Gubun, l.Detail)
}
func weightKey(w Weight) string { return foldText(w.Word) }

// applyShare 는 설정 파일을 지금 설정에 합치거나(merge) 파일에 든 부분만 바꾼 결과를 준다. 저장하지 않는다.
// 합치기는 내 값이 이긴다. 목표 시간, 온프레미스 표기, 판단이 어려울 때 넣을 값은 내 것을 둔다.
// 바꾸기는 파일에 든 부분을 그대로 쓴다.
func applyShare(cur Settings, f *shareFile, how string) (Settings, error) {
	out := cur
	merge := how == "merge"
	if f.Local != nil {
		out.Local = *f.Local
		if merge {
			out.Local = mergeBy(cur.Local, *f.Local, localKey)
		}
	}
	if f.Rules != nil {
		out.Rules = *f.Rules
		if merge {
			out.Rules = mergeBy(cur.Rules, *f.Rules, ruleKey)
		}
	}
	if f.Weights != nil {
		out.Weights = *f.Weights
		if merge {
			out.Weights = mergeBy(cur.Weights, *f.Weights, weightKey)
		}
	}
	if f.Ignore != nil {
		out.Ignore = *f.Ignore
		if merge {
			out.Ignore = mergeBy(cur.Ignore, *f.Ignore, strKey)
		}
	}
	if f.Infra != nil {
		out.Infra = *f.Infra
		if merge {
			out.Infra = mergeBy(cur.Infra, *f.Infra, strKey)
		}
	}
	for _, l := range []struct {
		in  *[]string
		cur []string
		out *[]string
	}{{f.Bundles, cur.Bundles, &out.Bundles}, {f.Follow, cur.Follow, &out.Follow}, {f.Repeat, cur.Repeat, &out.Repeat}, {f.HostRules, cur.HostRules, &out.HostRules}, {f.HostWorks, cur.HostWorks, &out.HostWorks}, {f.InfraRules, cur.InfraRules, &out.InfraRules}, {f.Skills, cur.Skills, &out.Skills}} {
		if l.in == nil {
			continue
		}
		*l.out = *l.in
		if merge {
			*l.out = mergeBy(l.cur, *l.in, strKey)
		}
	}
	if f.Phrases != nil {
		if merge {
			out.Phrases = mergeBy(cur.Phrases, f.Phrases.Items, strKey)
		} else {
			out.Phrases, out.UsePhrases, out.UseHistory = f.Phrases.Items, f.Phrases.UsePhrases, f.Phrases.UseHistory
		}
	}
	if !merge {
		if f.Time != nil {
			out.Target = f.Time.Target
		}
		if f.InfraOnpremName != nil {
			out.InfraOnpremName = *f.InfraOnpremName
		}
		if f.InfraDefault != nil {
			out.InfraDefault = *f.InfraDefault
		}
	}
	res, err := NormalizeSettings(out)
	if err != nil {
		if merge {
			return cur, badFile("합친 뒤 한도를 넘거나 맞지 않아 가져오지 않았습니다. %v", err)
		}
		return cur, badFile("가져오지 않았습니다. %v", err)
	}
	return res, nil
}

type previewPart struct {
	Key   string `json:"key"`
	Name  string `json:"name"`
	Count int    `json:"count"` // 파일에 든 개수
	Add   int    `json:"add"`   // 합치면 새로 늘어나는 개수
	Have  int    `json:"have"`  // 지금 개수
}

func (s *Server) handleImportPreview(w http.ResponseWriter, r *http.Request) {
	b, err := readShare(r)
	var f *shareFile
	if err == nil {
		f, err = parseShare(b)
	}
	if err != nil {
		replyStoreError(w, err)
		return
	}
	cur := s.st.Snapshot().Cfg()
	var parts []previewPart
	add := func(key string, count, newOnes, have int) {
		for _, p := range shareParts {
			if p.Key == key {
				parts = append(parts, previewPart{key, p.Name, count, newOnes, have})
			}
		}
	}
	if f.Rules != nil {
		add("rules", len(*f.Rules), countNew(cur.Rules, *f.Rules, ruleKey), len(cur.Rules))
	}
	if f.Weights != nil {
		add("weights", len(*f.Weights), countNew(cur.Weights, *f.Weights, weightKey), len(cur.Weights))
	}
	if f.Ignore != nil {
		add("ignore", len(*f.Ignore), countNew(cur.Ignore, *f.Ignore, strKey), len(cur.Ignore))
	}
	if f.Infra != nil {
		add("infra", len(*f.Infra), countNew(cur.Infra, *f.Infra, strKey), len(cur.Infra))
	}
	if f.Bundles != nil {
		add("bundles", len(*f.Bundles), countNew(cur.Bundles, *f.Bundles, strKey), len(cur.Bundles))
	}
	if f.Follow != nil {
		add("follow", len(*f.Follow), countNew(cur.Follow, *f.Follow, strKey), len(cur.Follow))
	}
	if f.Repeat != nil {
		add("repeat", len(*f.Repeat), countNew(cur.Repeat, *f.Repeat, strKey), len(cur.Repeat))
	}
	if f.HostRules != nil {
		add("hostRules", len(*f.HostRules), countNew(cur.HostRules, *f.HostRules, strKey), len(cur.HostRules))
	}
	if f.HostWorks != nil {
		add("hostWorks", len(*f.HostWorks), countNew(cur.HostWorks, *f.HostWorks, strKey), len(cur.HostWorks))
	}
	if f.InfraRules != nil {
		add("infraRules", len(*f.InfraRules), countNew(cur.InfraRules, *f.InfraRules, strKey), len(cur.InfraRules))
	}
	if f.Skills != nil {
		add("skills", len(*f.Skills), countNew(cur.Skills, *f.Skills, strKey), len(cur.Skills))
	}
	if f.Phrases != nil {
		add("phrases", len(f.Phrases.Items), countNew(cur.Phrases, f.Phrases.Items, strKey), len(cur.Phrases))
	}
	if f.Uses != nil {
		have := s.uses()
		add("uses", len(*f.Uses), len(mergeUses(have, *f.Uses))-len(have), len(have))
	}
	if f.Local != nil {
		add("local", len(*f.Local), countNew(cur.Local, *f.Local, localKey), len(cur.Local))
	}
	if f.Learned != nil {
		have := s.st.Snapshot().Learned
		add("learned", len(*f.Learned), countNew(have, *f.Learned, learnedKey), len(have))
	}
	if f.Features != nil {
		have := s.st.Snapshot().UI.Off
		add("features", len(*f.Features), countNew(have, *f.Features, strKey), len(have))
	}
	out := map[string]any{"parts": parts, "mergeError": "", "replaceError": ""}
	if parts == nil {
		out["parts"] = []previewPart{}
	}
	if f.Time != nil {
		out["time"] = map[string]any{"target": f.Time.Target, "curTarget": cur.Target}
	}
	// 바꾸기를 고르면 이 두 값도 바뀌므로 미리 보여 준다
	names := []map[string]string{}
	for _, n := range []struct {
		label string
		v     *string
		cur   string
	}{{"온프레미스 표기", f.InfraOnpremName, cur.InfraOnpremName}, {"판단이 어려울 때 넣을 값", f.InfraDefault, cur.InfraDefault}} {
		if n.v != nil {
			names = append(names, map[string]string{"label": n.label, "value": *n.v, "cur": cmp.Or(n.cur, infraOnprem)})
		}
	}
	out["infraNames"] = names
	if _, err := applyShare(cur, f, "merge"); err != nil {
		out["mergeError"] = err.Error()
	}
	if _, err := applyShare(cur, f, "replace"); err != nil {
		out["replaceError"] = err.Error()
	}
	reply(w, http.StatusOK, out)
}

type settingsBackup struct {
	Kind     string          `json:"kind"`
	Version  int             `json:"version"`
	SavedAt  string          `json:"savedAt"`
	Settings Settings        `json:"settings"`
	Uses     *map[string]int `json:"uses,omitempty"` // 사용 횟수도 가져올 때만
	Learned  *[]Learned      `json:"learned,omitempty"`
	Features *[]string       `json:"features,omitempty"`
}

// handleImportApply 는 파일을 합치거나 바꿔 저장한다. 그 전에 지금 설정을 백업 파일에 쓴다.
// 번호 확인, 백업, 저장은 같은 잠금 안에서 하므로 다른 창의 저장과 섞이지 않는다.
func (s *Server) handleImportApply(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	how := q.Get("how")
	rev, rerr := strconv.ParseInt(q.Get("rev"), 10, 64)
	if how != "merge" && how != "replace" || rerr != nil {
		fail(w, http.StatusBadRequest, "합치기와 바꾸기 중에서 고르세요")
		return
	}
	b, err := readShare(r)
	var f *shareFile
	if err == nil {
		f, err = parseShare(b)
	}
	if err != nil {
		replyStoreError(w, err)
		return
	}
	var cfg Settings
	var newRev int64
	var refs []RefRow
	err = s.st.UpdateIf(func(d *Data) error {
		if d.SettingsRev != rev {
			return errSettingsTaken
		}
		cur := d.Cfg()
		next, err := applyShare(cur, f, how)
		if err != nil {
			return err
		}
		old := settingsBackup{Kind: "worklog-settings-backup", Version: 1, SavedAt: time.Now().Format(time.RFC3339), Settings: cur}
		if f.Uses != nil {
			u := s.uses()
			old.Uses = &u
		}
		if f.Learned != nil {
			v := append([]Learned{}, d.Learned...)
			old.Learned = &v
		}
		if f.Features != nil {
			v := append([]string{}, d.UI.Off...)
			old.Features = &v
		}
		bk, _ := json.MarshalIndent(old, "", "  ")
		if err := writeFileAtomic(s.backupPath(), bk); err != nil {
			return &importError{"되돌릴 수 있게 지금 설정을 저장하지 못해 가져오지 않았습니다. 프로그램 폴더에 쓸 수 있는지 확인하세요", http.StatusInternalServerError}
		}
		cfg, newRev, refs = next, newSettingsRev(d.SettingsRev), d.Refs
		d.Settings, d.SettingsRev = &next, newRev
		if f.Learned != nil {
			v := *f.Learned
			if how == "merge" {
				v = mergeBy(d.Learned, v, learnedKey)
			}
			if len(v) > maxLearned {
				v = v[len(v)-maxLearned:]
			}
			d.Learned = v
		}
		if f.Features != nil {
			v := *f.Features
			if how == "merge" {
				v = mergeBy(d.UI.Off, v, strKey)
			}
			d.UI.Off = v
		}
		return nil
	})
	if err != nil {
		replyStoreError(w, err)
		return
	}
	if f.Uses != nil {
		s.st.usesMu.Lock()
		next := *f.Uses
		if how == "merge" {
			next = mergeUses(s.readUses(), next)
		}
		err = s.writeUses(next)
		s.st.usesMu.Unlock()
		if err != nil {
			fail(w, http.StatusInternalServerError, saveFailed)
			return
		}
	}
	reply(w, http.StatusOK, s.replyOf(cfg, newRev, refs))
}

// handleImportUndo 는 가져오기 전 설정으로 되돌린다. 되돌린 뒤 백업 파일은 지운다.
func (s *Server) handleImportUndo(w http.ResponseWriter, r *http.Request) {
	var req struct{ Rev int64 }
	if !readBody(w, r, &req) {
		return
	}
	var cfg Settings
	var newRev int64
	var refs []RefRow
	var uses *map[string]int
	err := s.st.UpdateIf(func(d *Data) error {
		if d.SettingsRev != req.Rev {
			return errSettingsTaken
		}
		b, err := os.ReadFile(s.backupPath())
		if errors.Is(err, os.ErrNotExist) {
			return errNoBackup
		}
		var bk settingsBackup
		if err != nil || json.Unmarshal(b, &bk) != nil || bk.Kind != "worklog-settings-backup" {
			return &importError{"백업 파일을 읽지 못했습니다. 설정은 바꾸지 않았습니다", http.StatusInternalServerError}
		}
		next, err := NormalizeSettings(bk.Settings)
		if err != nil {
			return &importError{"백업 파일의 설정이 맞지 않습니다. 설정은 바꾸지 않았습니다", http.StatusInternalServerError}
		}
		cfg, newRev, refs, uses = next, newSettingsRev(d.SettingsRev), d.Refs, bk.Uses
		d.Settings, d.SettingsRev = &next, newRev
		if bk.Learned != nil {
			d.Learned = *bk.Learned
		}
		if bk.Features != nil {
			d.UI.Off = *bk.Features
		}
		return nil
	})
	if err != nil {
		replyStoreError(w, err)
		return
	}
	if uses != nil {
		s.st.usesMu.Lock()
		err = s.writeUses(*uses)
		s.st.usesMu.Unlock()
		if err != nil {
			fail(w, http.StatusInternalServerError, saveFailed)
			return
		}
	}
	os.Remove(s.backupPath())
	reply(w, http.StatusOK, s.replyOf(cfg, newRev, refs))
}
