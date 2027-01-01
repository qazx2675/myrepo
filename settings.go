package main

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	defaultTarget  = 450
	maxBundles     = 1000
	maxBundleRunes = 1000
	maxInfra       = 200
	maxPhrases     = 1000
	maxInfraRunes  = 100
	maxPhraseRune  = 500

	maxWeights     = 200
	maxWeightRunes = 50
	maxWeight      = 10
	maxRules       = 300
	maxRuleWords   = 10
	maxRuleRunes   = 100
	maxHostRules   = 200
	maxHostRunes   = 100
	maxHostWorks   = 500
	maxRulePoints  = 100
	maxIgnore      = 200
	maxIgnoreRunes = 100
)

// 묶음 줄은 "구분 탭 세부내용 탭 묶음이름"(엑셀에서 복사한 모양)이나 reBundle 모양이다. 웹 화면(grid.js)도 같은 모양으로 읽는다.
var reBundle = regexp.MustCompile(`^.*[^\s\[\]].*\[[^\[\]]*[^\s\[\]][^\[\]]*\]$`)

// Settings 는 화면의 설정이다. 한 번 저장하면 목록이 비어 있거나 false 여도 그대로 남는다.
type Settings struct {
	Target          int      `json:"target"`          // 하루 목표 시간(분)
	InfraOnpremName string   `json:"infraOnpremName"` // 온프레미스 값을 보이고 쓸 때의 글
	InfraDefault    string   `json:"infraDefault"`    // 인프라구분 판단이 어려울 때 넣을 값(저장값)
	TimeFormula     string   `json:"timeFormula"`     // 예전 판의 공통 처리시간 함수. 저장만 하고 어디에도 쓰지 않는다
	Infra           []string `json:"infra"`           // 인프라구분 목록
	Phrases         []string `json:"phrases"`         // 직접 등록한 자동완성 문구
	Weights         []Weight `json:"weights"`         // 낱말의 가중치. 모든 상세 내용에 쓴다
	Rules           []Rule   `json:"rules"`           // 문자열이 있으면 항목의 점수를 올리거나 내리는 조건
	Ignore          []string `json:"ignore"`          // 점수를 매길 때 상세 내용에서 지울 문자열
	UsePhrases      bool     `json:"usePhrases"`
	UseHistory      bool     `json:"useHistory"`
	// Bundles 는 "구분 세부내용 [묶음이름]" 줄이다. 표에서 묶음이름을 고르면 그 항목이 된다.
	Bundles []string `json:"bundles"`
	// Follow 는 "구분 탭 세부내용 탭 추가구분 탭 추가세부내용 [탭 작업내용]" 줄이다. 그 항목의 행 아래에 행을 더한다.
	Follow []string `json:"follow"`
	// Repeat 는 "주기 탭 구분 탭 세부내용 [탭 작업내용]" 줄이다. 주기는 매일, 매월, 매월 15일 이다.
	Repeat []string `json:"repeat"`
	// HostRules 는 더한 호스트 이름 모양(hosts.go), HostWorks 는 호스트 이름을 넣을 작업내용이다.
	HostRules []string `json:"hostRules"`
	HostWorks []string `json:"hostWorks"`
	// InfraRules 는 "호스트 모양 탭 인프라구분" 줄이다. 기본 규칙(ev VM, S, 그 밖)보다 먼저다.
	InfraRules []string `json:"infraRules"`
	// Skills 는 "이름 탭 구분 탭 세부내용 [탭 작업내용]" 줄이다. 작업내용 칸에서 /이름 으로 채운다.
	Skills []string `json:"skills"`
	// Local 은 상세 내용 하나에만 쓰는 가중치다. 내보내는 설정 파일에는 넣지 않는다.
	Local []LocalWeights `json:"local"`
}

// defaultSettings 는 설정을 저장한 적이 없을 때의 값이다.
func defaultSettings() Settings {
	return Settings{InfraOnpremName: infraOnprem, InfraDefault: infraOnprem, Target: defaultTarget, Infra: []string{}, Phrases: []string{}, Weights: []Weight{}, Rules: []Rule{}, Ignore: []string{},
		UsePhrases: true, UseHistory: true, Local: []LocalWeights{}, Bundles: []string{}, Follow: []string{}, Repeat: []string{}, HostRules: []string{}, HostWorks: []string{}, InfraRules: []string{}, Skills: []string{}}
}

// Cfg 는 저장된 설정을 준다. 저장한 적이 없으면 기본값이다. 목록은 nil 이 아니다.
func (d Data) Cfg() Settings {
	if d.Settings == nil {
		return defaultSettings()
	}
	c := *d.Settings
	c.Infra = append([]string{}, c.Infra...)
	c.Bundles = append([]string{}, c.Bundles...)
	c.Follow = append([]string{}, c.Follow...)
	c.Repeat = append([]string{}, c.Repeat...)
	c.HostRules = append([]string{}, c.HostRules...)
	c.HostWorks = append([]string{}, c.HostWorks...)
	c.InfraRules = append([]string{}, c.InfraRules...)
	// 예전 설정 파일에는 두 값이 없고, 온프레미스 값이 On-Premises 로 저장돼 있다
	if c.InfraOnpremName == "" {
		c.InfraOnpremName = infraOnprem
	}
	if c.InfraDefault == "" {
		c.InfraDefault = infraOnprem
	}
	for i, v := range c.Infra {
		c.Infra[i] = canonInfra(v, c.InfraOnpremName)
	}
	c.Infra = append([]string{}, distinct(c.Infra)...)
	canonInfraRules(c.InfraRules, c.InfraOnpremName)
	c.Skills = append([]string{}, c.Skills...)
	c.Phrases = append([]string{}, c.Phrases...)
	c.Weights = append([]Weight{}, c.Weights...)
	c.Ignore = append([]string{}, c.Ignore...)
	c.Rules = append([]Rule{}, c.Rules...)
	for i, r := range c.Rules {
		c.Rules[i].Words = append([]string{}, r.Words...)
	}
	c.Local = append([]LocalWeights{}, c.Local...)
	for i, l := range c.Local {
		c.Local[i].Weights = append([]Weight{}, l.Weights...)
	}
	return c
}

// cleanList 는 줄마다 공백을 다듬고, 줄바꿈은 공백 하나로 합치고, 빈 줄과 같은 줄(대소문자 구분)을 없앤다.
// 순서는 그대로다. 글자 수가 maxRunes 를 넘는 줄이 있으면 오류다.
var reCycle = regexp.MustCompile(`^(매일|매월(\s*([1-9]|[12][0-9]|3[01])\s*일?)?)$`)

// filledCells 는 탭으로 나눈 처음 n 칸이 모두 찼는지 본다.
func filledCells(line string, n int) bool {
	cells := strings.Split(line, "\t")
	if len(cells) < n {
		return false
	}
	for _, c := range cells[:n] {
		if strings.TrimSpace(c) == "" {
			return false
		}
	}
	return true
}

func validBundle(line string) bool {
	if !strings.Contains(line, "\t") {
		return reBundle.MatchString(line)
	}
	cells := 0
	for _, c := range strings.Split(line, "\t") {
		if strings.TrimSpace(c) != "" {
			cells++
		}
	}
	return cells >= 2
}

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

// cleanWeights 는 낱말을 다듬고 빈 줄을 뺀다. 같은 낱말(대소문자 무시)이 두 번 있으면 어느 값이 맞는지 알 수 없어 오류다.
func cleanWeights(in []Weight) ([]Weight, error) {
	out := []Weight{}
	seen := map[string]bool{}
	for _, w := range in {
		word := oneLine(w.Word)
		if word == "" {
			continue
		}
		if n := utf8.RuneCountInString(word); n > maxWeightRunes {
			return nil, fmt.Errorf("가중치 낱말은 %d자 이하여야 합니다 (현재 %d자)", maxWeightRunes, n)
		}
		if len(userWords([]Weight{{word, 1}})) == 0 {
			return nil, fmt.Errorf("가중치 낱말 %q 은(는) 쓸 수 없습니다. 한글이나 두 글자 이상의 영문으로 적으세요", word)
		}
		if !(w.Value >= 0 && w.Value <= maxWeight) {
			return nil, fmt.Errorf("가중치 %q 의 값은 0~%d 사이여야 합니다", word, maxWeight)
		}
		if k := strings.ToLower(word); seen[k] {
			return nil, fmt.Errorf("가중치 낱말 %q 이(가) 두 번 있습니다. 하나만 남기세요", word)
		} else {
			seen[k] = true
		}
		out = append(out, Weight{word, w.Value})
	}
	if len(out) > maxWeights {
		return nil, fmt.Errorf("가중치는 %d개까지 등록할 수 있습니다 (현재 %d개)", maxWeights, len(out))
	}
	return out, nil
}

// cleanRules 는 조건을 검사한다. 기준표에 없는 항목은 오류가 아니다(다른 사람이 준 설정일 수 있다).
func cleanRules(in []Rule) ([]Rule, error) {
	if len(in) > maxRules {
		return nil, fmt.Errorf("점수 조건은 %d개까지 등록할 수 있습니다 (현재 %d개)", maxRules, len(in))
	}
	out := []Rule{}
	for i, r := range in {
		fail := func(msg string) ([]Rule, error) { return nil, fmt.Errorf("%d번째 점수 조건: %s", i+1, msg) }
		words, err := cleanList("문자열", r.Words, maxRuleWords, maxRuleRunes)
		if err != nil {
			return fail(err.Error())
		}
		seen := map[string]bool{}
		r.Words = []string{}
		for _, w := range words { // 찾을 때 대소문자를 보지 않으므로 같은 것은 하나만 둔다
			if k := foldText(w); !seen[k] {
				seen[k] = true
				r.Words = append(r.Words, w)
			}
		}
		r.Gubun, r.Detail = oneLine(r.Gubun), oneLine(r.Detail)
		if r.Mode == "" {
			r.Mode = ruleAny
		}
		switch {
		case len(r.Words) == 0:
			return fail("찾을 문자열을 적으세요")
		case r.Mode != ruleAny && r.Mode != ruleAll:
			return fail("'하나라도'와 '모두' 중에서 고르세요")
		case r.Gubun == "":
			return fail("구분을 고르세요")
		case r.Points == 0 || r.Points < -maxRulePoints || r.Points > maxRulePoints:
			return fail(fmt.Sprintf("점수는 -%d~%d 사이이고 0이 아니어야 합니다", maxRulePoints, maxRulePoints))
		}
		out = append(out, r)
	}
	return out, nil
}

// fieldError 는 어느 카드의 값이 잘못되었는지 함께 알리는 오류다. 글은 Err 와 같다.
// Field 는 화면의 카드 이름이다: rules, weights, ignore, infra, phrases, time.
type fieldError struct {
	Field string
	Err   error
}

func (e *fieldError) Error() string { return e.Err.Error() }
func (e *fieldError) Unwrap() error { return e.Err }

func inField(field string, err error) error { return &fieldError{field, err} }

// fieldOf 는 오류가 가리키는 카드다. 모르면 빈 글이다.
func fieldOf(err error) string {
	var fe *fieldError
	if errors.As(err, &fe) {
		return fe.Field
	}
	return ""
}

// cleanInfraNames 는 온프레미스 표기와 판단이 어려울 때 넣을 값을 검사하고 정리한다. 빈 값은 On-Prem 이다.
func cleanInfraNames(name, def string) (string, string, error) {
	name, def = strings.TrimSpace(name), strings.TrimSpace(def)
	for _, c := range []struct{ label, v string }{{"온프레미스 표기", name}, {"판단이 어려울 때 넣을 값", def}} {
		if strings.ContainsAny(c.v, "\r\n\t") {
			return "", "", fmt.Errorf("%s에는 줄바꿈과 탭을 넣을 수 없습니다", c.label)
		}
		if utf8.RuneCountInString(c.v) > maxInfraRunes {
			return "", "", fmt.Errorf("%s는 %d자까지 넣을 수 있습니다", c.label, maxInfraRunes)
		}
	}
	// 표의 [확인 필요] 표시와 구별할 수 없다
	if infraKey(name) == infraKey(needCheck) || infraKey(def) == infraKey(needCheck) {
		return "", "", fmt.Errorf("'%s'는 표의 표시에 쓰는 글이라 넣을 수 없습니다", needCheck)
	}
	if name == "" {
		name = infraOnprem
	}
	// 다른 종류의 이름을 표기로 쓰면 그 종류가 온프레미스로 바뀌어 버린다
	switch k := infraKey(name); {
	case infraAlias[k] == infraCloud, infraAlias[k] == infraPrivate, k == infraKey(infraCloud), k == infraKey(infraPrivate), k == infraKey(infraMixed):
		return "", "", fmt.Errorf("온프레미스 표기로 '%s'는 쓸 수 없습니다. 다른 종류를 뜻하는 글입니다", name)
	}
	if def == "" {
		return name, infraOnprem, nil
	}
	if def = canonInfra(def, name); infraKey(def) == infraKey(infraMixed) {
		return "", "", errors.New("판단이 어려울 때 넣을 값으로 OO 는 쓸 수 없습니다")
	}
	return name, def, nil
}

// NormalizeSettings 는 받은 설정을 검사하고 정리한다. 고칠 수 없는 값은 오류로 알린다. 오류는 fieldOf 로 카드를 알 수 있다.
func NormalizeSettings(in Settings) (Settings, error) {
	if in.Target < 1 || in.Target > maxMinutes {
		return Settings{}, inField("time", fmt.Errorf("하루 목표 시간은 1~%d분 사이여야 합니다", maxMinutes))
	}
	f := strings.TrimSpace(in.TimeFormula)
	if CheckFormula(f) != nil {
		f = "" // 쓰지 않는 값이라, 못 쓰는 글이 남아 있어도 저장을 막지 않는다
	}
	onprem, def, err := cleanInfraNames(in.InfraOnpremName, in.InfraDefault)
	if err != nil {
		return Settings{}, inField("infra", err)
	}
	infra, err := cleanList("인프라구분", in.Infra, maxInfra, maxInfraRunes)
	if err != nil {
		return Settings{}, inField("infra", err)
	}
	for i := range infra {
		infra[i] = canonInfra(infra[i], onprem)
	}
	infra = append([]string{}, distinct(infra)...)
	phrases, err := cleanList("자동완성 문구", in.Phrases, maxPhrases, maxPhraseRune)
	if err != nil {
		return Settings{}, inField("phrases", err)
	}
	weights, err := cleanWeights(in.Weights)
	if err != nil {
		return Settings{}, inField("weights", err)
	}
	local, err := cleanLocal(in.Local)
	if err != nil {
		return Settings{}, inField("weights", err)
	}
	rules, err := cleanRules(in.Rules)
	if err != nil {
		return Settings{}, inField("rules", err)
	}
	ignore, err := cleanList("무시할 문자열", in.Ignore, maxIgnore, maxIgnoreRunes)
	if err != nil {
		return Settings{}, inField("ignore", err)
	}
	bundles, err := cleanList("묶음", in.Bundles, maxBundles, maxBundleRunes)
	if err != nil {
		return Settings{}, inField("bundles", err)
	}
	for _, line := range bundles {
		if !validBundle(line) {
			return Settings{}, inField("bundles", fmt.Errorf("묶음 줄은 구분, 세부내용, 묶음이름을 탭으로 나눠 적어야 합니다(엑셀에서 세 칸을 복사): %s", line))
		}
	}
	follow, err := cleanList("아래 행 자동 추가", in.Follow, maxBundles, maxBundleRunes)
	if err != nil {
		return Settings{}, inField("follow", err)
	}
	for _, line := range follow {
		if !filledCells(line, 4) {
			return Settings{}, inField("follow", fmt.Errorf("구분, 세부내용, 추가할 구분, 추가할 세부내용 네 칸이 필요합니다: %s", line))
		}
	}
	repeat, err := cleanList("반복 추가", in.Repeat, maxBundles, maxBundleRunes)
	if err != nil {
		return Settings{}, inField("repeat", err)
	}
	for _, line := range repeat {
		if !filledCells(line, 3) || !reCycle.MatchString(strings.TrimSpace(strings.Split(line, "\t")[0])) {
			return Settings{}, inField("repeat", fmt.Errorf("주기(매일, 매월, 매월 15일), 구분, 세부내용 세 칸이 필요합니다: %s", line))
		}
	}
	hostRules, err := cleanList("호스트 이름 규칙", in.HostRules, maxHostRules, maxHostRunes)
	if err != nil {
		return Settings{}, inField("hostRules", err)
	}
	for _, p := range hostRules {
		if strings.Trim(p, "*") == "" || !strings.ContainsAny(p, "#") {
			return Settings{}, inField("hostRules", fmt.Errorf("호스트 규칙에는 숫자 자리(#)가 하나 이상 있어야 합니다: %s", p))
		}
	}
	hostWorks, err := cleanList("호스트를 넣을 작업내용", in.HostWorks, maxHostWorks, maxBundleRunes)
	if err != nil {
		return Settings{}, inField("hostWorks", err)
	}
	infraRules, err := cleanList("인프라구분 규칙", in.InfraRules, maxHostRules, maxBundleRunes)
	if err != nil {
		return Settings{}, inField("infraRules", err)
	}
	for _, line := range infraRules {
		if !filledCells(line, 2) || strings.Trim(strings.Split(line, "\t")[0], "* ") == "" {
			return Settings{}, inField("infraRules", fmt.Errorf("호스트 모양과 인프라구분 두 칸이 필요합니다: %s", line))
		}
	}
	infraRules = canonInfraRules(infraRules, onprem)
	skills, err := cleanList("/명령", in.Skills, maxBundles, maxBundleRunes)
	if err != nil {
		return Settings{}, inField("skills", err)
	}
	for _, line := range skills {
		if !filledCells(line, 3) {
			return Settings{}, inField("skills", fmt.Errorf("이름, 구분, 세부내용 세 칸이 필요합니다: %s", line))
		}
	}
	return Settings{InfraOnpremName: onprem, InfraDefault: def, InfraRules: infraRules, Skills: skills, HostRules: hostRules, HostWorks: hostWorks, Follow: follow, Repeat: repeat, Bundles: bundles, Target: in.Target, TimeFormula: f, Infra: infra, Phrases: phrases, Weights: weights, Rules: rules, Ignore: ignore,
		UsePhrases: in.UsePhrases, UseHistory: in.UseHistory, Local: local}, nil
}
