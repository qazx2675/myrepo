package main

import (
	"io"
	"os"
)

const (
	ansiReset   = "\033[0m"
	ansiRed     = "\033[31m"
	ansiBoldRed = "\033[1;31m"
	ansiGreen   = "\033[32m"
	ansiYellow  = "\033[33m"
	ansiCyan    = "\033[36m"
	ansiDim     = "\033[2m"
)

// supportsColor 는 출력 대상이 ANSI 색상을 지원하는 터미널인지 판단한다.
func supportsColor(w io.Writer) bool {
	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return false
	}
	if os.Getenv("FORCE_COLOR") != "" {
		return true
	}
	if f, ok := w.(*os.File); ok {
		if fi, err := f.Stat(); err == nil {
			return (fi.Mode() & os.ModeCharDevice) != 0
		}
	}
	return false
}

// Styler 는 터미널 여부에 따라 ANSI 색상 코드를 감싸는 헬퍼이다.
type Styler struct {
	enabled bool
}

func newStyler(w io.Writer) Styler {
	return Styler{enabled: supportsColor(w)}
}

func (s Styler) wrap(code, text string) string {
	if !s.enabled || text == "" {
		return text
	}
	return code + text + ansiReset
}

func (s Styler) Red(text string) string     { return s.wrap(ansiRed, text) }
func (s Styler) BoldRed(text string) string { return s.wrap(ansiBoldRed, text) }
func (s Styler) Green(text string) string   { return s.wrap(ansiGreen, text) }
func (s Styler) Yellow(text string) string  { return s.wrap(ansiYellow, text) }
func (s Styler) Cyan(text string) string    { return s.wrap(ansiCyan, text) }
func (s Styler) Dim(text string) string     { return s.wrap(ansiDim, text) }
