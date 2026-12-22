package main

import (
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"
)

const (
	defaultTarget = 450
	maxInfra      = 200
	maxPhrases    = 1000
	maxInfraRunes = 100
	maxPhraseRune = 500
)

// Settings 는 화면의 설정이다. 한 번 저장하면 목록이 비어 있거나 false 여도 그대로 남는다.
type Settings struct {
	Target      int      `json:"target"`      // 하루 목표 시간(분)
	TimeFormula string   `json:"timeFormula"` // 처리시간 칸에 넣을 공통 함수
	Infra       []string `json:"infra"`       // 인프라구분 목록
	Phrases     []string `json:"phrases"`     // 직접 등록한 자동완성 문구
	UsePhrases  bool     `json:"usePhrases"`
	UseHistory  bool     `json:"useHistory"`
}

// defaultSettings 는 설정을 저장한 적이 없을 때의 값이다.
func defaultSettings() Settings {
	return Settings{Target: defaultTarget, Infra: []string{}, Phrases: []string{}, UsePhrases: true, UseHistory: true}
}

// Cfg 는 저장된 설정을 준다. 저장한 적이 없으면 기본값이다. 목록은 nil 이 아니다.
func (d Data) Cfg() Settings {
	if d.Settings == nil {
		return defaultSettings()
	}
	c := *d.Settings
	c.Infra = append([]string{}, c.Infra...)
	c.Phrases = append([]string{}, c.Phrases...)
	return c
}

// cleanList 는 줄마다 공백을 다듬고, 줄바꿈은 공백 하나로 합치고, 빈 줄과 같은 줄(대소문자 구분)을 없앤다.
// 순서는 그대로다. 글자 수가 maxRunes 를 넘는 줄이 있으면 오류다.
func cleanList(name string, in []string, maxItems, maxRunes int) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	for _, s := range in {
		parts := strings.FieldsFunc(s, func(r rune) bool { return r == '\n' || r == '\r' })
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		line := strings.TrimSpace(strings.Join(nonEmpty(parts), " "))
		if line == "" || seen[line] {
			continue
		}
		if n := utf8.RuneCountInString(line); n > maxRunes {
			return nil, fmt.Errorf("%s 한 줄은 %d자 이하여야 합니다 (현재 %d자)", name, maxRunes, n)
		}
		seen[line] = true
		out = append(out, line)
	}
	if len(out) > maxItems {
		return nil, fmt.Errorf("%s 은(는) %d개까지 등록할 수 있습니다 (현재 %d개)", name, maxItems, len(out))
	}
	return out, nil
}

func nonEmpty(in []string) []string {
	var out []string
	for _, s := range in {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// NormalizeSettings 는 받은 설정을 검사하고 정리한다. 고칠 수 없는 값은 오류로 알린다.
func NormalizeSettings(in Settings) (Settings, error) {
	if in.Target < 1 || in.Target > maxMinutes {
		return Settings{}, fmt.Errorf("하루 목표 시간은 1~%d분 사이여야 합니다", maxMinutes)
	}
	f := strings.TrimSpace(in.TimeFormula)
	if err := CheckFormula(f); err != nil {
		return Settings{}, fmt.Errorf("처리시간 함수: %w", err)
	}
	infra, err := cleanList("인프라구분", in.Infra, maxInfra, maxInfraRunes)
	if err != nil {
		return Settings{}, err
	}
	phrases, err := cleanList("자동완성 문구", in.Phrases, maxPhrases, maxPhraseRune)
	if err != nil {
		return Settings{}, err
	}
	return Settings{Target: in.Target, TimeFormula: f, Infra: infra, Phrases: phrases,
		UsePhrases: in.UsePhrases, UseHistory: in.UseHistory}, nil
}

func (s *Server) handleSettingsGet(w http.ResponseWriter, _ *http.Request) {
	reply(w, http.StatusOK, s.st.Snapshot().Cfg())
}

// handleSettingsSave 는 설정 전체를 바꾼다. 과거 기록 파일은 건드리지 않는다.
func (s *Server) handleSettingsSave(w http.ResponseWriter, r *http.Request) {
	var req Settings
	if !readBody(w, r, &req) {
		return
	}
	cfg, err := NormalizeSettings(req)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.st.Update(func(d *Data) { d.Settings = &cfg }); err != nil {
		fail(w, http.StatusInternalServerError, "설정을 저장하지 못했습니다. 프로그램 폴더에 쓸 수 있는지 확인하세요")
		return
	}
	reply(w, http.StatusOK, cfg)
}
