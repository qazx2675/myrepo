// searchbox.go - text of one search box with the built-in Korean/English toggle.
package main

// searchBox is the text of a search box: committed runes plus the syllable that
// the Hangul composer is building. The Korean/English mode lives in the TUI, so it
// stays the same for every box and for the whole run.
type searchBox struct {
	text []rune
	han  hanComposer
}

// hanLabel is the search label with the current mode.
func hanLabel(korean bool) string {
	if korean {
		return "검색[한]: "
	}
	return "검색[영]: "
}

// emptyHint is the grey guidance drawn after the caret of an empty search box. It is
// only drawn, never part of the text. The key switches to the other mode, so the
// wording follows the current one.
func emptyHint(what string, korean bool, k hotKey) string {
	other := "한글"
	if korean {
		other = "영문"
	}
	return what + " (" + other + " 검색은 " + k.Label() + ")"
}

// String returns the committed text plus the syllable being composed.
func (b *searchBox) String() string {
	if p := b.han.Preedit(); p != 0 {
		return string(b.text) + string(p)
	}
	return string(b.text)
}

// Committed returns the text without the syllable being composed.
func (b *searchBox) Committed() string { return string(b.text) }

// Composing reports whether a syllable is being composed.
func (b *searchBox) Composing() bool { return b.han.Preedit() != 0 }

// Empty reports whether the box has no text at all.
func (b *searchBox) Empty() bool { return len(b.text) == 0 && b.han.Preedit() == 0 }

// Commit makes the syllable being composed final. The text stays.
func (b *searchBox) Commit() { b.text = append(b.text, b.han.Flush()...) }

// Clear empties the box.
func (b *searchBox) Clear() {
	b.text = b.text[:0]
	b.han.Flush()
}

// Key handles the toggle key, typed runes and Backspace. It returns false for every
// other event; the caller handles those (Enter, Esc, arrows, ...).
func (b *searchBox) Key(ev Event, k hotKey, korean *bool) bool {
	if k.Match(ev) {
		b.Commit()
		*korean = !*korean
		return true
	}
	switch ev.Kind {
	case evRune:
		if *korean {
			if commit, used := b.han.Feed(ev.R); used {
				b.text = append(b.text, commit...)
				return true
			}
		}
		b.Commit() // a digit, symbol, space or pasted rune ends the syllable
		b.text = append(b.text, ev.R)
		return true
	case evBackspace:
		if b.han.Backspace() {
			return true
		}
		if len(b.text) > 0 {
			b.text = b.text[:len(b.text)-1]
		}
		return true
	}
	return false
}

// padKey pads an ASCII key name to the 18-column key field of the help text.
func padKey(s string) string {
	for len(s) < 18 {
		s += " "
	}
	return s
}
