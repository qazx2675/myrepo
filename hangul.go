// hangul.go - two-beolsik (두벌식) Hangul composer for the search box.
// The terminal sends English letters; the composer turns them into Hangul syllables,
// so a team member can type Korean without an input method (IBus) on the server.
package main

// hanKeys is the standard two-beolsik layout. Shift matters only for Q W E R T O P;
// other upper-case letters give the same jamo as the lower-case key.
var hanKeys = map[rune]rune{
	'r': 'ㄱ', 'R': 'ㄲ', 's': 'ㄴ', 'e': 'ㄷ', 'E': 'ㄸ', 'f': 'ㄹ', 'a': 'ㅁ', 'q': 'ㅂ', 'Q': 'ㅃ',
	't': 'ㅅ', 'T': 'ㅆ', 'd': 'ㅇ', 'w': 'ㅈ', 'W': 'ㅉ', 'c': 'ㅊ', 'z': 'ㅋ', 'x': 'ㅌ', 'v': 'ㅍ', 'g': 'ㅎ',
	'k': 'ㅏ', 'o': 'ㅐ', 'O': 'ㅒ', 'i': 'ㅑ', 'j': 'ㅓ', 'p': 'ㅔ', 'P': 'ㅖ', 'u': 'ㅕ', 'h': 'ㅗ',
	'y': 'ㅛ', 'n': 'ㅜ', 'b': 'ㅠ', 'm': 'ㅡ', 'l': 'ㅣ',
}

const (
	hanCho  = "ㄱㄲㄴㄷㄸㄹㅁㅂㅃㅅㅆㅇㅈㅉㅊㅋㅌㅍㅎ"
	hanJong = "ㄱㄲㄳㄴㄵㄶㄷㄹㄺㄻㄼㄽㄾㄿㅀㅁㅂㅄㅅㅆㅇㅈㅊㅋㅌㅍㅎ" // index+1 is the final index
)

var (
	choIdx  = runeIndex(hanCho)
	jongIdx = runeIndex(hanJong)
)

// hanVowel2 joins two vowels into a compound vowel.
var hanVowel2 = map[[2]rune]rune{
	{'ㅗ', 'ㅏ'}: 'ㅘ', {'ㅗ', 'ㅐ'}: 'ㅙ', {'ㅗ', 'ㅣ'}: 'ㅚ',
	{'ㅜ', 'ㅓ'}: 'ㅝ', {'ㅜ', 'ㅔ'}: 'ㅞ', {'ㅜ', 'ㅣ'}: 'ㅟ', {'ㅡ', 'ㅣ'}: 'ㅢ',
}

// hanJong2 joins two finals into a double final (겹받침).
var hanJong2 = map[[2]rune]rune{
	{'ㄱ', 'ㅅ'}: 'ㄳ', {'ㄴ', 'ㅈ'}: 'ㄵ', {'ㄴ', 'ㅎ'}: 'ㄶ', {'ㄹ', 'ㄱ'}: 'ㄺ', {'ㄹ', 'ㅁ'}: 'ㄻ',
	{'ㄹ', 'ㅂ'}: 'ㄼ', {'ㄹ', 'ㅅ'}: 'ㄽ', {'ㄹ', 'ㅌ'}: 'ㄾ', {'ㄹ', 'ㅍ'}: 'ㄿ', {'ㄹ', 'ㅎ'}: 'ㅀ', {'ㅂ', 'ㅅ'}: 'ㅄ',
}

func runeIndex(s string) map[rune]int {
	m := map[rune]int{}
	i := 0
	for _, r := range s {
		m[r] = i
		i++
	}
	return m
}

// isHanVowel reports whether j is a compatibility vowel jamo (ㅏ..ㅣ).
func isHanVowel(j rune) bool { return j >= 'ㅏ' && j <= 'ㅣ' }

// hanSyl is one syllable being composed: compatibility jamo, 0 = empty.
type hanSyl struct{ cho, jung, jong rune }

// rune returns the syllable, or the lone jamo, or 0.
func (s hanSyl) rune() rune {
	switch {
	case s.cho != 0 && s.jung != 0:
		r := 0xAC00 + (rune(choIdx[s.cho])*21+(s.jung-'ㅏ'))*28
		if s.jong != 0 {
			r += rune(jongIdx[s.jong] + 1)
		}
		return r
	case s.jung != 0:
		return s.jung
	}
	return s.cho
}

// composeKeys builds one syllable from jamo in typing order. ok is false when the
// jamo do not form one syllable.
func composeKeys(js []rune) (s hanSyl, ok bool) {
	for _, j := range js {
		v := isHanVowel(j)
		switch {
		case s.cho == 0 && s.jung == 0: // empty
			if v {
				s.jung = j
			} else {
				s.cho = j
			}
		case s.jung == 0: // initial only
			if !v {
				return s, false
			}
			s.jung = j
		case s.jong == 0: // initial (or none) + vowel
			if v {
				c, found := hanVowel2[[2]rune{s.jung, j}]
				if !found {
					return s, false
				}
				s.jung = c
				continue
			}
			if s.cho == 0 {
				return s, false // a lone vowel takes no final
			}
			if _, found := jongIdx[j]; !found {
				return s, false // ㄸ ㅃ ㅉ cannot be a final
			}
			s.jong = j
		default: // has a final
			if v {
				return s, false
			}
			c, found := hanJong2[[2]rune{s.jong, j}]
			if !found {
				return s, false
			}
			s.jong = c
		}
	}
	return s, true
}

// hanComposer keeps the jamo of the syllable being composed.
type hanComposer struct {
	keys []rune // jamo of the current syllable, in typing order
}

// Feed takes one typed rune. used is false when r is not a Hangul key; the caller
// must then Flush and add r as it is. commit is text that is now final.
func (c *hanComposer) Feed(r rune) (commit []rune, used bool) {
	j, ok := hanKeys[r]
	if !ok {
		if r >= 'A' && r <= 'Z' {
			j, ok = hanKeys[r+32]
		}
		if !ok {
			return nil, false
		}
	}
	next := append(append([]rune(nil), c.keys...), j)
	if _, ok := composeKeys(next); ok {
		c.keys = next
		return nil, true
	}
	if isHanVowel(j) && len(c.keys) > 0 {
		if s, _ := composeKeys(c.keys); s.jong != 0 {
			// the final (or the second part of a double final) moves to the new syllable
			last := c.keys[len(c.keys)-1]
			prev, _ := composeKeys(c.keys[:len(c.keys)-1])
			c.keys = []rune{last, j}
			return []rune{prev.rune()}, true
		}
	}
	commit = c.Flush()
	c.keys = []rune{j}
	return commit, true
}

// Backspace removes the last jamo of the syllable being composed. It returns false
// when nothing is being composed.
func (c *hanComposer) Backspace() bool {
	if len(c.keys) == 0 {
		return false
	}
	c.keys = c.keys[:len(c.keys)-1]
	return true
}

// Preedit returns the syllable or jamo being composed, or 0.
func (c *hanComposer) Preedit() rune {
	if len(c.keys) == 0 {
		return 0
	}
	s, _ := composeKeys(c.keys)
	return s.rune()
}

// Flush returns the text being composed as final text and clears it.
func (c *hanComposer) Flush() []rune {
	r := c.Preedit()
	c.keys = c.keys[:0]
	if r == 0 {
		return nil
	}
	return []rune{r}
}
