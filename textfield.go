// textfield.go - one-line text field with a cursor and the built-in Korean/English toggle.
// It takes plain runes and method calls, so it does not depend on the input reader.
package main

// TextField holds committed runes, a cursor, and the syllable that the Hangul
// composer is building. The syllable in progress sits at the cursor.
type TextField struct {
	text   []rune
	cur    int // cursor position in text (0..len)
	han    hanComposer
	korean bool
	off    int // first visible rune of View
}

// Hangul reports whether Korean input mode is on.
func (t *TextField) Hangul() bool { return t.korean }

// SetHangul sets the input mode. The syllable in progress becomes final.
func (t *TextField) SetHangul(on bool) {
	t.Commit()
	t.korean = on
}

// ToggleHangul switches between Korean and English (the F2 key).
func (t *TextField) ToggleHangul() { t.SetHangul(!t.korean) }

// Composing reports whether a syllable is being composed.
func (t *TextField) Composing() bool { return t.han.Preedit() != 0 }

// Commit makes the syllable in progress final text at the cursor.
func (t *TextField) Commit() { t.insertRunes(t.han.Flush()) }

func (t *TextField) insertRunes(rs []rune) {
	if len(rs) == 0 {
		return
	}
	out := make([]rune, 0, len(t.text)+len(rs))
	out = append(out, t.text[:t.cur]...)
	out = append(out, rs...)
	out = append(out, t.text[t.cur:]...)
	t.text = out
	t.cur += len(rs)
}

// Insert adds one typed rune at the cursor. In Korean mode a letter feeds the
// composer. Control characters are ignored: the field has one line.
func (t *TextField) Insert(r rune) {
	if r < 0x20 || r == 0x7f {
		return
	}
	if t.korean {
		if commit, used := t.han.Feed(r); used {
			t.insertRunes(commit)
			return
		}
	}
	t.Commit() // a digit, symbol, space or pasted rune ends the syllable
	t.insertRunes([]rune{r})
}

// Backspace removes the last jamo of the syllable in progress, else the rune before the cursor.
func (t *TextField) Backspace() {
	if t.han.Backspace() {
		return
	}
	if t.cur > 0 {
		t.text = append(t.text[:t.cur-1], t.text[t.cur:]...)
		t.cur--
	}
}

// Delete removes the rune at the cursor.
func (t *TextField) Delete() {
	t.Commit()
	if t.cur < len(t.text) {
		t.text = append(t.text[:t.cur], t.text[t.cur+1:]...)
	}
}

// Left, Right, Home and End move the cursor. They commit the syllable in progress.
func (t *TextField) Left() {
	t.Commit()
	if t.cur > 0 {
		t.cur--
	}
}

func (t *TextField) Right() {
	t.Commit()
	if t.cur < len(t.text) {
		t.cur++
	}
}

func (t *TextField) Home() { t.Commit(); t.cur = 0 }
func (t *TextField) End()  { t.Commit(); t.cur = len(t.text) }

// Clear empties the field. The input mode stays.
func (t *TextField) Clear() {
	t.han.Flush()
	t.text, t.cur, t.off = nil, 0, 0
}

// SetText replaces the text and puts the cursor at the end. Control characters are dropped.
func (t *TextField) SetText(s string) {
	t.Clear()
	for _, r := range s {
		if r >= 0x20 && r != 0x7f {
			t.text = append(t.text, r)
		}
	}
	t.cur = len(t.text)
}

// Committed returns the text without the syllable in progress.
func (t *TextField) Committed() string { return string(t.text) }

// display returns all runes to show and the cursor index among them.
func (t *TextField) display() ([]rune, int) {
	p := t.han.Preedit()
	if p == 0 {
		return t.text, t.cur
	}
	out := make([]rune, 0, len(t.text)+1)
	out = append(out, t.text[:t.cur]...)
	out = append(out, p)
	out = append(out, t.text[t.cur:]...)
	return out, t.cur + 1
}

// String returns the text including the syllable in progress.
func (t *TextField) String() string {
	rs, _ := t.display()
	return string(rs)
}

// View returns the part of the text that fits in width cells, and the cell of the
// cursor inside that part (wide characters count 2). The view scrolls with the cursor.
func (t *TextField) View(width int) (string, int) {
	if width <= 0 {
		return "", 0
	}
	rs, ci := t.display()
	n := len(rs)
	cum := make([]int, n+1)
	for i, r := range rs {
		cum[i+1] = cum[i] + tfRuneWidth(r)
	}
	off := t.off
	if off > ci {
		off = ci
	}
	if cum[n] < width {
		off = 0
	}
	for off < ci && cum[ci]-cum[off] > width-1 {
		off++ // the cursor needs one cell
	}
	for off > 0 && cum[n]-cum[off-1] <= width-1 {
		off-- // no empty space on the right while text is hidden on the left
	}
	t.off = off
	end := off
	for end < n && cum[end+1]-cum[off] <= width {
		end++
	}
	return string(rs[off:end]), cum[ci] - cum[off]
}

// tfRuneWidth is the terminal cell width of r: 0 for combining marks, 2 for wide characters.
func tfRuneWidth(r rune) int {
	switch {
	case r == 0:
		return 0
	case r >= 0x0300 && r <= 0x036F, r >= 0x200B && r <= 0x200F, r >= 0xFE00 && r <= 0xFE0F, r == 0xFEFF:
		return 0
	case r >= 0x1100 && r <= 0x115F, // Hangul Jamo
		r >= 0x2E80 && r <= 0x303E, r >= 0x3041 && r <= 0x33FF, // CJK symbols, kana, compatibility jamo
		r >= 0x3400 && r <= 0x4DBF, r >= 0x4E00 && r <= 0xA4CF,
		r >= 0xA960 && r <= 0xA97F, r >= 0xAC00 && r <= 0xD7A3, // Hangul syllables
		r >= 0xF900 && r <= 0xFAFF, r >= 0xFE30 && r <= 0xFE6F,
		r >= 0xFF00 && r <= 0xFF60, r >= 0xFFE0 && r <= 0xFFE6,
		r >= 0x1F300 && r <= 0x1F64F, r >= 0x1F900 && r <= 0x1F9FF,
		r >= 0x20000 && r <= 0x3FFFD:
		return 2
	}
	return 1
}
