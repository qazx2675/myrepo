package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestScreenDraw(t *testing.T) {
	var out bytes.Buffer
	s := &Screen{Out: &out}
	s.Draw([]string{"one", "two"}, 10, 2)
	out.Reset()
	s.Draw([]string{"one", "TWO"}, 10, 2)
	if got := out.String(); got != "\x1b[2;1H\x1b[0m\x1b[KTWO" {
		t.Errorf("%q", got)
	}
	out.Reset()
	if s.Draw([]string{"one", "TWO"}, 10, 2); out.Len() != 0 {
		t.Errorf("no change wrote %q", out.String())
	}
	s.Invalidate()
	if s.Draw([]string{"one", "TWO"}, 10, 2); !strings.Contains(out.String(), "one") {
		t.Error("no full redraw")
	}
}

func TestLineB(t *testing.T) {
	l := newLine(10, false)
	l.add("", "한글\x1b")
	l.addPad("\x1b[1m", "가나다", 4)
	l.add("", "zzz")
	if got := l.String(); got != "한글?\x1b[1m가… \x1b[0m…\x1b[0m" || l.used != 10 {
		t.Errorf("%q used %d", got, l.used)
	}
	l = newLine(5, true)
	l.add("", "ab")
	l.padTo(99)
	if got := l.String(); got != "\x1b[7mab   \x1b[0m" {
		t.Errorf("%q", got)
	}
}

func logEvent(ev Event) string {
	return fmt.Sprintf("[%d %d %d %q %v]", ev.Kind, ev.R, ev.N, ev.Text, ev.Mouse)
}

// TestPtyChild is the program that TestPty runs in a terminal. It is not a test on its own.
func TestPtyChild(t *testing.T) {
	path := os.Getenv("CMDPICK_PTY_LOG")
	if path == "" {
		t.Skip("only for TestPty")
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	term, err := openTerm(os.Stdin, os.Stdout, true)
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	w, h := term.Size()
	fmt.Fprintf(f, "ready %dx%d\n", w, h)
	for ev := range term.Events() {
		fmt.Fprintln(f, logEvent(ev))
		switch {
		case ev.Kind == evResize:
			w, h := term.Size()
			fmt.Fprintf(f, "size %dx%d\n", w, h)
		case ev.Kind == evSignal || ev.Kind == evEOF || ev.R == 'q':
			return
		case ev.R == 'p':
			panic("boom")
		case ev.R == 'g':
			go func() {
				defer term.Guard()
				panic("boom")
			}()
		case ev.R == 's':
			term.Suspend()
			fmt.Fprintln(f, "suspended")
			cmd := exec.Command("bash", "-c", `trap : INT; read a; read b; echo "$a,$b"`)
			cmd.Stdin = os.Stdin
			out, _ := cmd.Output()
			fmt.Fprintf(f, "answer %s", out)
			if err := term.Resume(); err != nil {
				t.Error(err)
			}
			fmt.Fprintln(f, "resumed")
		}
	}
}

const ptyDriver = `
import fcntl, json, os, pty, select, signal, struct, subprocess, sys, termios, time
binary, log, steps = sys.argv[1], sys.argv[2], json.loads(sys.argv[3])
m, s = pty.openpty()
def size(c, r): fcntl.ioctl(m, termios.TIOCSWINSZ, struct.pack("HHHH", r, c, 0, 0))
size(100, 30)
before = termios.tcgetattr(s)
def ctty():
    os.setsid(); fcntl.ioctl(0, termios.TIOCSCTTY, 0)
p = subprocess.Popen([binary, "-test.run", "^TestPtyChild$"], stdin=s, stdout=s, stderr=s, preexec_fn=ctty,
                     env=dict(os.environ, CMDPICK_PTY_LOG=log))
out = b""
def pump(t):
    global out
    if select.select([m], [], [], t)[0]: out += os.read(m, 65536)
pos, err = 0, ""
for st in steps:
    if "size" in st: size(*st["size"])
    if "kill" in st: os.kill(p.pid, st["kill"])
    for part in st.get("send", []):
        os.write(m, bytes(part)); time.sleep(0.06)
    want, end = st.get("want", "").encode(), time.time() + 10
    while want:
        data = open(log, "rb").read()
        i = data.find(want, pos)
        if i >= 0: pos = i + len(want); break
        if time.time() > end: err = "no %r after %r" % (want, data[pos:]); break
        pump(0.01)
    if err: break
end = time.time() + 10
while p.poll() is None and time.time() < end: pump(0.01)
if p.poll() is None: p.kill(); err = err or "no exit"
p.wait()
while select.select([m], [], [], 0.05)[0]: out += os.read(m, 65536)
print(json.dumps({"err": err, "rc": p.returncode, "same": before == termios.tcgetattr(s), "out": out.decode("utf-8", "replace")}))
`

type ptyStep struct {
	Send [][]int `json:"send,omitempty"` // byte parts, with a pause after each
	Want string  `json:"want,omitempty"`
	Size []int   `json:"size,omitempty"`
	Kill int     `json:"kill,omitempty"`
}

func TestPty(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
	key := func(ev Event, parts ...string) ptyStep {
		st := ptyStep{Want: logEvent(ev)}
		for _, p := range parts {
			var b []int
			for _, c := range []byte(p) {
				b = append(b, int(c))
			}
			st.Send = append(st.Send, b)
		}
		return st
	}
	run := func(s string) ptyStep { return key(Event{Kind: evRune, R: rune(s[0])}, s) }
	ms := func(kind mouseKind, btn, x, y int) Event {
		return Event{Kind: evMouse, Mouse: MouseEvt{Kind: kind, Btn: btn, X: x, Y: y}}
	}
	ready := ptyStep{Want: "ready 100x30"}
	answer := key(Event{}, "\x03", "yes\n", "두번\n")
	answer.Want = "answer yes,두번"
	suspend := run("s")
	suspend.Send = append(suspend.Send[:0], []int{'s'})
	suspend.Want = "suspended"
	cases := []struct {
		name  string
		rc    int
		steps []ptyStep
	}{
		{"keys", 0, []ptyStep{ready,
			key(Event{Kind: evRune, R: '한'}, "\xed", "\x95", "\x9c"),
			key(Event{Kind: evEsc}, "\x1b"),
			key(Event{Kind: evUp}, "\x1b[", "A"),
			key(Event{Kind: evFn, N: 2}, "\x1bOQ"),
			key(Event{Kind: evFn, N: 5}, "\x1b[1", "5~"),
			key(Event{Kind: evDelete}, "\x1b[3~"),
			key(Event{Kind: evCtrlC}, "\x03"),
			key(Event{Kind: evPaste, Text: "df -h\nq"}, "\x1b[200~df -h", "\nq\x1b[20", "1~"),
			key(ms(mousePress, 0, 4, 2), "\x1b[<0;5;3M"),
			key(ms(mouseDrag, 0, 9, 3), "\x1b[<32;1", "0;4M"),
			key(ms(mouseRelease, 0, 9, 3), "\x1b[<0;10;4m"),
			key(ms(mouseWheel, 65, 0, 0), "\x1b[<65;1;1M"),
			{Size: []int{120, 40}, Want: "size 120x40"},
			run("q")}},
		{"suspend", 0, []ptyStep{ready, suspend, answer, {Want: "resumed"}, key(Event{Kind: evUp}, "\x1b[A"), run("q")}},
		{"panic", 2, []ptyStep{ready, run("p")}},
		{"goroutine panic", 2, []ptyStep{ready, run("g")}},
		{"SIGTERM", 0, []ptyStep{ready, {Kill: 15, Want: logEvent(Event{Kind: evSignal, N: 15})}}},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			log := t.TempDir() + "/log"
			if err := os.WriteFile(log, nil, 0600); err != nil {
				t.Fatal(err)
			}
			steps, _ := json.Marshal(c.steps)
			cmd := exec.Command("python3", "-I", "-c", ptyDriver, os.Args[0], log, string(steps))
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			b, err := cmd.Output()
			if err != nil {
				t.Fatalf("%v %s", err, stderr.String())
			}
			var r struct {
				Err, Out string
				RC       int
				Same     bool
			}
			if err := json.Unmarshal(b, &r); err != nil {
				t.Fatal(err)
			}
			if r.Err != "" || r.RC != c.rc || !r.Same {
				t.Errorf("err %q exit %d restored %v", r.Err, r.RC, r.Same)
			}
			on, off := strings.Count(r.Out, enterSeq+mouseOn), strings.Count(r.Out, leaveSeq)
			if on == 0 || on != off || strings.LastIndex(r.Out, leaveSeq) < strings.LastIndex(r.Out, enterSeq) {
				t.Errorf("enter %d, leave %d", on, off)
			}
			if c.rc == 2 && strings.Index(r.Out, "panic: boom") < strings.Index(r.Out, leaveSeq) {
				t.Error("the panic text is not after the restore")
			}
			log2, _ := os.ReadFile(log)
			if c.name == "suspend" && strings.Contains(string(log2), logEvent(Event{Kind: evSignal, N: 2})) {
				t.Error("Ctrl+C of the other program reached cmdpick")
			}
		})
	}
}
