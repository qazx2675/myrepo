// Package hangul 은 두벌식 자판 오토마타이다.
// 영문 키 입력을 받아 한글 음절을 조합하고, 완성된 글자(commit)와 조합 중인 글자(preedit)를 돌려준다.
package hangul

// 두벌식 자판 배치 (영문 키 → 호환 자모)
var keymap = map[rune]rune{
	'q': 'ㅂ', 'w': 'ㅈ', 'e': 'ㄷ', 'r': 'ㄱ', 't': 'ㅅ', 'y': 'ㅛ', 'u': 'ㅕ', 'i': 'ㅑ', 'o': 'ㅐ', 'p': 'ㅔ',
	'a': 'ㅁ', 's': 'ㄴ', 'd': 'ㅇ', 'f': 'ㄹ', 'g': 'ㅎ', 'h': 'ㅗ', 'j': 'ㅓ', 'k': 'ㅏ', 'l': 'ㅣ',
	'z': 'ㅋ', 'x': 'ㅌ', 'c': 'ㅊ', 'v': 'ㅍ', 'b': 'ㅠ', 'n': 'ㅜ', 'm': 'ㅡ',
	'Q': 'ㅃ', 'W': 'ㅉ', 'E': 'ㄸ', 'R': 'ㄲ', 'T': 'ㅆ', 'O': 'ㅒ', 'P': 'ㅖ',
}

const choList = "ㄱㄲㄴㄷㄸㄹㅁㅂㅃㅅㅆㅇㅈㅉㅊㅋㅌㅍㅎ"
const jungList = "ㅏㅐㅑㅒㅓㅔㅕㅖㅗㅘㅙㅚㅛㅜㅝㅞㅟㅠㅡㅢㅣ"
const jongList = " ㄱㄲㄳㄴㄵㄶㄷㄹㄺㄻㄼㄽㄾㄿㅀㅁㅂㅄㅅㅆㅇㅈㅊㅋㅌㅍㅎ"

var choIdx, jungIdx, jongIdx = index(choList), index(jungList), index(jongList)

func index(s string) map[rune]int {
	m := map[rune]int{}
	i := 0
	for _, r := range s {
		m[r] = i
		i++
	}
	return m
}

var vowelComb = map[[2]rune]rune{
	{'ㅗ', 'ㅏ'}: 'ㅘ', {'ㅗ', 'ㅐ'}: 'ㅙ', {'ㅗ', 'ㅣ'}: 'ㅚ',
	{'ㅜ', 'ㅓ'}: 'ㅝ', {'ㅜ', 'ㅔ'}: 'ㅞ', {'ㅜ', 'ㅣ'}: 'ㅟ', {'ㅡ', 'ㅣ'}: 'ㅢ',
}

var jongComb = map[[2]rune]rune{
	{'ㄱ', 'ㅅ'}: 'ㄳ', {'ㄴ', 'ㅈ'}: 'ㄵ', {'ㄴ', 'ㅎ'}: 'ㄶ', {'ㄹ', 'ㄱ'}: 'ㄺ', {'ㄹ', 'ㅁ'}: 'ㄻ',
	{'ㄹ', 'ㅂ'}: 'ㄼ', {'ㄹ', 'ㅅ'}: 'ㄽ', {'ㄹ', 'ㅌ'}: 'ㄾ', {'ㄹ', 'ㅍ'}: 'ㄿ', {'ㄹ', 'ㅎ'}: 'ㅀ', {'ㅂ', 'ㅅ'}: 'ㅄ',
}

// jongSplit 는 겹받침을 앞/뒤 자음으로 나눈다.
var jongSplit = map[rune][2]rune{}

func init() {
	for k, v := range jongComb {
		jongSplit[v] = k
	}
}

func isVowel(r rune) bool { _, ok := jungIdx[r]; return ok }

// Map 은 영문 키를 자모로 바꾼다. 대응이 없으면 ok=false.
func Map(key rune) (rune, bool) {
	if j, ok := keymap[key]; ok {
		return j, true
	}
	if key >= 'A' && key <= 'Z' {
		if j, ok := keymap[key+32]; ok {
			return j, true
		}
	}
	return 0, false
}

type syl struct {
	cho, jung, jong rune // 0 = 없음 (jung/jong 은 겹자모 포함)
	keys            []rune
}

func (s *syl) empty() bool { return s.cho == 0 && s.jung == 0 && s.jong == 0 }

func (s *syl) String() string {
	switch {
	case s.empty():
		return ""
	case s.cho != 0 && s.jung != 0:
		c := choIdx[s.cho]
		v := jungIdx[s.jung]
		t := 0
		if s.jong != 0 {
			t = jongIdx[s.jong]
		}
		return string(rune(0xAC00 + (c*21+v)*28 + t))
	case s.cho != 0:
		return string(s.cho)
	default:
		return string(s.jung)
	}
}

// Automaton 은 조합 상태를 가진다. 0 값으로 바로 쓸 수 있다.
type Automaton struct {
	cur syl
}

// Preedit 은 조합 중인 글자를 돌려준다.
func (a *Automaton) Preedit() string { return a.cur.String() }

// Composing 은 조합 중인 글자가 있는지 알려준다.
func (a *Automaton) Composing() bool { return !a.cur.empty() }

// Flush 는 조합 중인 글자를 확정해 돌려준다.
func (a *Automaton) Flush() string {
	s := a.cur.String()
	a.cur = syl{}
	return s
}

// Feed 는 영문 키 하나를 넣는다. 대응하는 자모가 없으면 handled=false 이고 상태는 바뀌지 않는다.
// commit 은 이번 입력으로 확정된 글자들이다.
func (a *Automaton) Feed(key rune) (commit string, handled bool) {
	j, ok := Map(key)
	if !ok {
		return "", false
	}
	return a.feedJamo(j), true
}

func (a *Automaton) feedJamo(j rune) string {
	c := &a.cur
	if isVowel(j) {
		switch {
		case c.empty():
			c.jung = j
		case c.cho != 0 && c.jung == 0:
			c.jung = j
		case c.jung != 0 && c.jong == 0:
			if v, ok := vowelComb[[2]rune{c.jung, j}]; ok {
				c.jung = v
			} else {
				out := a.Flush()
				a.cur = syl{jung: j}
				a.cur.keys = []rune{j}
				return out
			}
		case c.jong != 0:
			// 받침을 다음 음절 초성으로 넘긴다.
			var keep, move rune
			moveKeys := c.keys[len(c.keys)-1:]
			if p, ok := jongSplit[c.jong]; ok {
				keep, move = p[0], p[1]
			} else {
				move = c.jong
			}
			c.jong = keep
			c.keys = c.keys[:len(c.keys)-1]
			if _, ok := choIdx[move]; !ok {
				// 초성이 될 수 없는 경우는 없지만 안전하게 처리
				out := a.Flush()
				a.cur = syl{jung: j, keys: []rune{j}}
				return out
			}
			out := a.Flush()
			a.cur = syl{cho: move, jung: j, keys: append(append([]rune{}, moveKeys...), j)}
			return out
		default:
			out := a.Flush()
			a.cur = syl{jung: j, keys: []rune{j}}
			return out
		}
		c.keys = append(c.keys, j)
		return ""
	}
	// 자음
	switch {
	case c.empty():
		c.cho = j
	case c.cho != 0 && c.jung == 0:
		out := a.Flush()
		a.cur = syl{cho: j, keys: []rune{j}}
		return out
	case c.cho != 0 && c.jung != 0 && c.jong == 0:
		if _, ok := jongIdx[j]; ok && j != ' ' {
			c.jong = j
		} else {
			out := a.Flush()
			a.cur = syl{cho: j, keys: []rune{j}}
			return out
		}
	case c.jong != 0:
		if v, ok := jongComb[[2]rune{c.jong, j}]; ok {
			c.jong = v
		} else {
			out := a.Flush()
			a.cur = syl{cho: j, keys: []rune{j}}
			return out
		}
	default: // 모음만 있는 상태
		out := a.Flush()
		a.cur = syl{cho: j, keys: []rune{j}}
		return out
	}
	c.keys = append(c.keys, j)
	return ""
}

// Backspace 는 조합 중인 글자에서 마지막 자모 하나를 지운다. 조합 중이 아니면 false.
func (a *Automaton) Backspace() bool {
	if a.cur.empty() {
		return false
	}
	keys := a.cur.keys
	if len(keys) <= 1 {
		a.cur = syl{}
		return true
	}
	keys = append([]rune{}, keys[:len(keys)-1]...)
	a.cur = syl{}
	for _, k := range keys {
		a.feedJamo(k) // 한 음절 안의 자모만 다시 넣으므로 확정이 생기지 않는다
	}
	return true
}

// IsHangul 은 r 이 한글 음절 또는 호환 자모인지 알려준다.
func IsHangul(r rune) bool {
	return (r >= 0xAC00 && r <= 0xD7A3) || (r >= 0x3131 && r <= 0x318E) || (r >= 0x1100 && r <= 0x11FF)
}
