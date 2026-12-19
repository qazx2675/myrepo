// hotkey.go - the Korean/English toggle key (default F2), copied from toolhub.
// It does not use the input event type: the caller passes the key kind and value.
package main

import (
	"errors"
	"strconv"
	"strings"
)

// hotKey is one toggle key: a function key (fn 2..9) or Ctrl+letter / Ctrl+Space (ctrl).
type hotKey struct {
	fn   int  // 2..9, 0 when ctrl is used
	ctrl rune // 'a'..'z', ' ' for Ctrl+Space, 0 when fn is used
}

// defaultHotKey is F2.
var defaultHotKey = hotKey{fn: 2}

// hotKeyAllowed is the Korean list of allowed values, shown in warnings and help.
const hotKeyAllowed = "f2~f9, ctrl-space, ctrl-영문자 단 c h i j m 제외"

var errHotKey = errors.New("bad toggle key")

// parseHotKey reads "f2".."f9", "ctrl-space", "ctrl-g" (case ignored, "+" or "-").
// Ctrl+C/H/I/J/M are refused: the terminal sends them as Ctrl+C, Backspace, Tab and Enter.
func parseHotKey(s string) (hotKey, error) {
	v := strings.ToLower(strings.TrimSpace(s))
	if len(v) == 2 && v[0] == 'f' && v[1] >= '2' && v[1] <= '9' {
		return hotKey{fn: int(v[1] - '0')}, nil
	}
	if strings.HasPrefix(v, "ctrl-") || strings.HasPrefix(v, "ctrl+") {
		rest := v[5:]
		if rest == "space" {
			return hotKey{ctrl: ' '}, nil
		}
		if len(rest) == 1 && rest[0] >= 'a' && rest[0] <= 'z' && !strings.ContainsRune("chijm", rune(rest[0])) {
			return hotKey{ctrl: rune(rest[0])}, nil
		}
	}
	return defaultHotKey, errHotKey
}

// Label is the key name shown on screen: "F2", "Ctrl+Space", "Ctrl+G".
func (k hotKey) Label() string {
	switch {
	case k.fn > 0:
		return "F" + strconv.Itoa(k.fn)
	case k.ctrl == ' ':
		return "Ctrl+Space"
	case k.ctrl != 0:
		return "Ctrl+" + strings.ToUpper(string(k.ctrl))
	}
	return defaultHotKey.Label()
}

// MatchFn reports whether function key n is this key. A zero hotKey acts as F2.
func (k hotKey) MatchFn(n int) bool {
	if k.fn == 0 && k.ctrl == 0 {
		k = defaultHotKey
	}
	return k.fn > 0 && k.fn == n
}

// MatchCtrl reports whether Ctrl+r (r is the lower-case letter or ' ') is this key.
func (k hotKey) MatchCtrl(r rune) bool { return k.ctrl != 0 && k.ctrl == r }

// hotKeyWarning is the Korean status-line text for a value that cannot be used.
func hotKeyWarning(v string) string {
	return "CMDPICK_HANGUL_KEY 값 '" + v + "' 은(는) 쓸 수 없어 F2 를 씁니다 (허용: " + hotKeyAllowed + ")"
}
