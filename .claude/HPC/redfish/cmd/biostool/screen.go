package main

// screen.go — 한글이 안 되는 터미널에서 두 툴을 쓰기: 화면 방식 고르기(bash bios.sh korean / auth_info korean)와 저장.
//
//	utf8  : 그대로 (기본)
//	euckr : EUC-KR(CP949) 터미널. screen_linux.go 가 화면과 입력을 바꿔 준다.
//	ascii : 한글 글꼴이 없는 콘솔. 결과는 영어 코드로, 설명은 로마자로 보인다.
//
// 보통은 실행할 때 터미널을 재어 스스로 정한다 (screen_probe_linux.go). 여기는 그 판단이 틀렸을 때 바꾸는 곳이다.
// 고른 방식은 사용자 홈에 터미널 종류(TERM)마다 저장하고, lib.sh screen_wrap 이 읽는다. 결과 파일은 어느 방식이든 UTF-8 그대로다.

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"biostool/internal/koterm"
)

const (
	fontFile   = "fonts/NanumGothicCoding-Regular.ttf"
	fontFamily = "NanumGothicCoding"
)

func cmdScreen(args []string) error {
	if len(args) > 0 && args[0] == "-setup" {
		name := "bash bios.sh"
		if accountBuild {
			name = "auth_info"
		}
		return (&screenSetup{in: bufio.NewReader(os.Stdin), out: os.Stdout, tool: name, term: os.Getenv("TERM"), file: screenFile(),
			display: os.Getenv("DISPLAY") != "", font: fontFile, run: runQuiet}).ask0()
	}
	if len(args) == 1 && args[0] == "-probe" { // lib.sh screen_wrap 이 부름: 이 터미널에 맞는 방식 (모르면 빈 줄)
		fmt.Println(probeScreen())
		return nil
	}
	if len(args) >= 4 && args[0] == "-mode" && args[2] == "--" && (args[1] == koterm.EUCKR || args[1] == koterm.ASCII || args[1] == koterm.Switch) {
		code, err := relayScreen(args[1], args[3:])
		if err != nil {
			return err
		}
		os.Exit(code)
	}
	return errors.New("사용법: screen -setup | screen -probe | screen -mode euckr|ascii|switch -- <명령...>")
}

// screenFile 은 고른 화면 방식을 저장하는 파일입니다 (줄마다 "TERM=방식").
func screenFile() string {
	d := os.Getenv("XDG_CONFIG_HOME")
	if d == "" {
		h, _ := os.UserHomeDir()
		if h == "" {
			return ""
		}
		d = filepath.Join(h, ".config")
	}
	return filepath.Join(d, "biostool", "screen")
}

func runQuiet(name string, args ...string) (string, error) {
	c := exec.Command(name, args...)
	t := time.AfterFunc(60*time.Second, func() {
		if c.Process != nil {
			c.Process.Kill()
		}
	})
	defer t.Stop()
	b, err := c.Output()
	return string(b), err
}

type screenSetup struct {
	in      *bufio.Reader
	out     io.Writer
	tool    string // "bash bios.sh" / "auth_info"
	term    string
	file    string
	display bool   // X 화면이 있음 (ETX 등)
	font    string // 함께 들어 있는 글꼴 파일
	run     func(string, ...string) (string, error)
}

const sampleKO = "[정상] 한글이 바르게 보입니다"

func cp949(s string) string { return string((&koterm.Encoder{Mode: koterm.EUCKR}).Encode([]byte(s))) }
func ascii(s string) string { return string((&koterm.Encoder{Mode: koterm.ASCII}).Encode([]byte(s))) }

func (s *screenSetup) p(f string, a ...interface{}) { fmt.Fprintf(s.out, f+"\n", a...) }

// ask 는 한 줄을 읽습니다. 허용한 글자가 아니면 다시 묻고, 입력이 끝나면 last 입니다.
func (s *screenSetup) ask(q, allow, last string) string {
	for {
		fmt.Fprint(s.out, q)
		l, err := s.in.ReadString('\n')
		if l = strings.ToLower(strings.TrimSpace(l)); len(l) == 1 && strings.Contains(allow, l) {
			return l
		}
		if err != nil {
			fmt.Fprintln(s.out)
			return last
		}
	}
}

// ask0 은 두 방식의 견본을 보여 주고 고르게 합니다. 아직 한글이 보이는지 모르므로 질문은 짧은 영어로 씁니다.
func (s *screenSetup) ask0() error {
	s.p("Korean display setup")
	s.p("")
	s.p("  1)  %s", sampleKO)
	s.p("  2)  %s", cp949(sampleKO))
	s.p("")
	s.p("Which line shows Korean letters correctly?")
	s.p("  1 / 2    the readable line")
	s.p("  3        neither line")
	s.p("  q        cancel")
	switch s.ask("Select [1/2/3/q]: ", "123q", "q") {
	case "1":
		return s.save(koterm.UTF8, "저장했습니다. 이 터미널에서는 한글을 그대로 보입니다.")
	case "2":
		return s.save(koterm.EUCKR, cp949("저장했습니다. 다음부터 이 터미널에 맞는 한글로 바꿔 보입니다."))
	case "3":
		return s.noFont()
	}
	s.p("Canceled. Nothing was changed.")
	return nil
}

// save 는 이 터미널 종류의 방식을 저장합니다. 다른 TERM 의 줄은 그대로 둡니다.
func (s *screenSetup) save(mode, msg string) error {
	if s.file == "" {
		return errors.New("HOME is not set: cannot save (use: env BIOS_SCREEN=" + mode + " " + s.tool + ")")
	}
	term := s.term
	if term == "" {
		term = "dumb"
	}
	var keep []string
	if b, err := os.ReadFile(s.file); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, term+"=") {
				keep = append(keep, l)
			}
		}
	}
	keep = append(keep, term+"="+mode)
	if err := os.MkdirAll(filepath.Dir(s.file), 0o700); err != nil {
		return err
	}
	if err := writeFileAtomic(s.file, []byte(strings.Join(keep, "\n")+"\n"), 0o600); err != nil {
		return err
	}
	s.p("")
	s.p("%s", msg)
	s.p("Saved: %s (%s=%s)", s.file, term, mode)
	s.p("Change later: %s korean", s.tool)
	return nil
}

// noFont 는 두 견본이 모두 안 보일 때입니다: 글꼴이 없거나 글자만 되는 콘솔.
func (s *screenSetup) noFont() error {
	have := s.koreanFont()
	s.p("")
	if !s.display {
		s.p("This terminal has no Korean font, and there is no X display to open another window.")
		s.p("(Server console, iDRAC/iLO console: Korean cannot be drawn there.)")
		return s.asciiChoice("1) Use English codes and romanized Korean on this terminal   2) cancel")
	}
	if have != "" {
		s.p("A Korean terminal font is already installed on this server: %s", have)
	} else {
		s.p("No Korean terminal font is installed on this server.")
	}
	s.p("")
	if have == "" {
		s.p("  1) Install the bundled font (%s) in your home folder and open a new window", fontFamily)
		s.p("     No root needed. Other users and system settings are not touched.")
	} else {
		s.p("  1) Open a new window with that font")
	}
	s.p("  2) Stay here: English codes and romanized Korean")
	s.p("     example: %s", ascii(sampleKO))
	s.p("  3) Cancel")
	switch s.ask("Select [1-3]: ", "123", "3") {
	case "2":
		return s.save(koterm.ASCII, "OK. This terminal will show English codes and romanized Korean.")
	case "3":
		s.p("Canceled. Nothing was changed.")
		return nil
	}
	if have == "" {
		if err := s.installFont(); err != nil {
			return err
		}
		have = fontFamily
	}
	return s.openWindow(have)
}

func (s *screenSetup) asciiChoice(q string) error {
	s.p("  example: %s", ascii(sampleKO))
	s.p("%s", q)
	if s.ask("Select [1/2]: ", "12", "2") == "1" {
		return s.save(koterm.ASCII, "OK. This terminal will show English codes and romanized Korean.")
	}
	s.p("Canceled. Nothing was changed.")
	return nil
}

// koreanFont 는 이 서버에 있는 한글 터미널용 글꼴 이름입니다. 한글이 들어 있어도 터미널에 맞지 않는 글꼴(줄이 어긋나거나 점으로 된 것)은 쓰지 않습니다.
func (s *screenSetup) koreanFont() string {
	o, _ := s.run("fc-list", ":lang=ko", "family")
	for _, want := range []string{fontFamily, "D2Coding", "Nanum Gothic Coding", "Noto Sans Mono CJK KR"} {
		for _, l := range strings.Split(strings.ReplaceAll(o, `\`, ""), "\n") {
			for _, f := range strings.Split(l, ",") {
				if strings.TrimSpace(f) == want {
					return want
				}
			}
		}
	}
	return ""
}

// installFont 는 함께 들어 있는 글꼴을 사용자 홈에 복사합니다. 이미 있으면 건드리지 않습니다.
func (s *screenSetup) installFont() error {
	b, err := os.ReadFile(s.font)
	if err != nil {
		return fmt.Errorf("bundled font not found: %s", s.font)
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	for _, d := range []string{filepath.Join(h, ".local", "share", "fonts"), filepath.Join(h, ".fonts")} { // 뒤의 것은 예전 RHEL
		p := filepath.Join(d, filepath.Base(s.font))
		if _, err := os.Lstat(p); err != nil {
			if err := os.MkdirAll(d, 0o755); err != nil {
				return err
			}
			if err := writeFileAtomic(p, b, 0o644); err != nil {
				return err
			}
			s.p("Installed: %s", p)
		}
		s.run("fc-cache", "-f", d)
		if s.koreanFont() != "" {
			return nil
		}
	}
	return errors.New("the font was copied, but fontconfig does not list it (is fontconfig installed?)")
}

func (s *screenSetup) openWindow(font string) error {
	if _, err := exec.LookPath("xterm"); err != nil {
		s.p("")
		s.p("xterm is not installed, so a window cannot be opened from here.")
		s.p("Close this terminal, open a new one, and choose the font \"%s\" if Korean is still broken.", font)
		return nil
	}
	s.p("")
	s.p("Opening a new window with \"%s\". Run %s there.", font, s.tool)
	s.p("Next time, you can open it yourself:")
	s.p("  xterm +lc -u8 -fa monospace -fd '%s' -fs 11 &", font)
	// 영문은 서버의 고정폭 글꼴, 한글(두 칸 글자)만 이 글꼴로 (-fa 에 주면 영문 간격이 두 배로 벌어짐). +lc: 로케일이 C 여도 UTF-8
	return startWindow("xterm", "+lc", "-u8", "-fa", "monospace", "-fd", font, "-fs", "11")
}
