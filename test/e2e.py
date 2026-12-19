#!/usr/bin/env python3
"""End-to-end test of cmdpick: drives the real binary in a pseudo terminal.

Usage: python3 test/e2e.py BINARY [TEST_BINARY] [-k NAME]
TEST_BINARY is the output of "go test -c": it is cmdpick with a panic (see TestMain).
Needs Linux, python3 >= 3.6, bash, and for some cases: DNS, gossh, ssh to localhost with a key.
SAFETY: "reboot" is typed only with a stub first in PATH, and only for this server.
"""
import fcntl
import os
import re
import select
import shutil
import signal
import socket
import struct
import subprocess
import sys
import tempfile
import termios
import time
import unicodedata

HERE = os.path.dirname(os.path.abspath(__file__))
HOST = socket.gethostname()
ENTER, ESC, TAB, BACKTAB = "\r", "\x1b", "\t", "\x1b[Z"
UP, DOWN, RIGHT, LEFT = "\x1b[A", "\x1b[B", "\x1b[C", "\x1b[D"
END = "\x1b[F"
F2, F5, F6, F7, F8 = "\x1bOQ", "\x1b[15~", "\x1b[17~", "\x1b[18~", "\x1b[19~"


def wide(ch):
    return unicodedata.east_asian_width(ch) in "WF"


class VT:
    """Small terminal emulator. A wide character has its text in the first cell and '' in the second."""

    def __init__(self, w, h):
        self.modes, self.buf, self.errors = set(), b"", []
        self.resize(w, h)

    def resize(self, w, h):
        self.w, self.h = w, h
        self.x = self.y = 0
        self.rev = False
        self.clear()

    def clear(self):
        self.cells = [[" "] * self.w for _ in range(self.h)]
        self.mark = [[False] * self.w for _ in range(self.h)]

    def feed(self, data):
        self.buf += data
        try:
            text, self.buf = self.buf.decode("utf-8"), b""
        except UnicodeDecodeError as e:
            if len(self.buf) - e.start > 3:
                raise
            text, self.buf = self.buf[:e.start].decode("utf-8"), self.buf[e.start:]
        i = 0
        while i < len(text):
            c = text[i]
            if c == "\x1b":
                m = re.match(r"\x1b\[([?>=]?)([0-9;]*)([A-Za-z])", text[i:])
                if not m:
                    if re.match(r"\x1b(\[[?>=]?[0-9;]*)?$", text[i:]):
                        self.buf = text[i:].encode() + self.buf
                        return
                    m = re.match(r"\x1b[()=>78].?", text[i:])
                    i += m.end() if m else 1
                    continue
                self.csi(*m.groups())
                i += m.end()
                continue
            i += 1
            if c == "\r":
                self.x = 0
            elif c == "\n":
                self.y += 1
                if self.y == self.h:
                    self.y -= 1
                    self.cells = self.cells[1:] + [[" "] * self.w]
                    self.mark = self.mark[1:] + [[False] * self.w]
            elif c == "\b":
                self.x = max(self.x - 1, 0)
            elif c >= " ":
                self.put(c)

    def csi(self, pre, arg, end):
        n = [int(v or 0) for v in arg.split(";")]
        if pre == "?" and end in "hl":
            for v in n:
                (self.modes.add if end == "h" else self.modes.discard)(v)
                if v == 1049:
                    self.x = self.y = 0
                    self.clear()
        elif end in "Hf":
            self.y = min(max(n[0], 1), self.h) - 1
            self.x = min(max(n[1] if len(n) > 1 else 1, 1), self.w) - 1
        elif end == "J":
            self.clear()
        elif end == "K":
            for x in range(self.x, self.w):
                self.cells[self.y][x], self.mark[self.y][x] = " ", False
        elif end == "m":
            for v in n:
                if v in (0, 27):
                    self.rev = False
                elif v == 7:
                    self.rev = True

    def put(self, c):
        if unicodedata.combining(c):
            return
        n = 2 if wide(c) else 1
        if self.x + n > self.w:
            if 1049 in self.modes:  # cmdpick must never depend on the wrap of the terminal
                self.errors.append("character over the right edge in row %d: %r" % (self.y, c))
                return
            self.feed(b"\r\n") if not self.buf else None
        for k in range(n):
            self.cells[self.y][self.x + k] = c if k == 0 else ""
            self.mark[self.y][self.x + k] = self.rev
        self.x += n

    def rows(self):
        return ["".join(r) for r in self.cells]

    def text(self):
        return "\n".join(self.rows())

    def marked(self, y):
        """The marked text of a row of the output, without the line number."""
        return "".join(c for c, m in zip(self.cells[y][7:], self.mark[y][7:]) if m)

    def find(self, s, start=0):
        """First cell (x, y) of s."""
        for y in range(start, self.h):
            i = "".join(self.cells[y]).find(s)
            if i >= 0:
                n = 0
                for x, c in enumerate(self.cells[y]):
                    if n == i and c != "":
                        return x, y
                    n += len(c)
        raise AssertionError("not on the screen: %r\n%s" % (s, self.text()))


class App:
    def __init__(self, args=(), w=80, h=24, env=None, exe=None, cwd=None, pipe=True):
        self.vt = VT(w, h)
        self.master, self.slave = os.openpty()
        self.size(w, h, False)
        self.before = termios.tcgetattr(self.slave)
        e = dict(os.environ, TERM="xterm-256color", HISTORY_FILE="history.tsv", LANG="C.UTF-8")
        e.pop("BASH_ENV", None)
        e.update(env or {})
        slave = self.slave

        def child():
            os.setsid()
            fcntl.ioctl(slave, termios.TIOCSCTTY, 0)

        self.p = subprocess.Popen([exe or BIN] + list(args), stdin=slave, stdout=subprocess.PIPE if pipe else slave, stderr=slave,
                                  preexec_fn=child, env=e, cwd=cwd or os.getcwd())
        APPS.append(self)

    def size(self, w, h, tell=True):
        fcntl.ioctl(self.master, termios.TIOCSWINSZ, struct.pack("HHHH", h, w, 0, 0))
        if tell:
            self.vt.resize(w, h)
            self.p.send_signal(signal.SIGWINCH)

    def pump(self, wait):
        if not select.select([self.master], [], [], wait)[0]:
            return False
        self.vt.feed(os.read(self.master, 65536))
        return True

    def settle(self, quiet=0.08):
        while self.pump(quiet):
            pass
        return self.vt.text()

    def wait(self, cond, timeout=15):
        """Waits for a text on the screen, or for a function to be true."""
        ok = cond if callable(cond) else (lambda: cond in self.vt.text())
        end = time.time() + timeout
        while not ok():
            if time.time() > end:
                raise AssertionError("timeout: %s\n%s" % (cond, self.vt.text()))
            if self.p.poll() is not None and not self.pump(0):
                raise AssertionError("cmdpick ended, code %s, waiting for %s\n%s" % (self.p.returncode, cond, self.vt.text()))
            self.pump(0.05)
        return self.settle()

    def send(self, *keys):
        for k in keys:
            os.write(self.master, k.encode())
            if k == ESC:
                time.sleep(0.06)  # longer than the wait for the rest of a key sequence
        return self.settle(0.04)

    def fill(self, text):
        """Replaces the text of the field with the cursor."""
        return self.send(END + "\x7f" * 60 + text)

    def mouse(self, code, x, y, end="M"):
        os.write(self.master, ("\x1b[<%d;%d;%d%s" % (code, x + 1, y + 1, end)).encode())

    def click(self, x, y):
        self.mouse(0, x, y)
        self.mouse(0, x, y, "m")
        return self.settle()

    def drag(self, x0, y0, x1, y1, release=True):
        self.mouse(0, x0, y0)
        self.mouse(32, (x0 + x1) // 2, (y0 + y1) // 2)
        self.mouse(32, x1, y1)
        self.settle()
        if release:
            self.mouse(0, x1, y1, "m")

    def drag_text(self, s):
        """Drags over the first s in the output pane."""
        x, y = self.vt.find(s, self.vt.find("-- 결과")[1] + 1)
        self.drag(x, y, x + len(s) - 1, y)

    def cands(self, exact=False):
        """Waits for the candidates. exact = also selects the candidate that gives only the dragged text."""
        s = self.wait(lambda: re.search(r"후보 \d+개", self.vt.text()))
        if exact and "정확한 텍스트" in s:
            self.click(*self.vt.find("정확한 텍스트"))
        return s

    def done(self, timeout=20):
        return self.wait(lambda: "실행 중" not in self.vt.text() and re.search("명령이 (끝|종료)|취소했습니다", self.vt.text()), timeout)

    def out(self):
        """Lines of the output pane without line numbers (line-numbered rows only)."""
        res = []
        for r in self.vt.rows():
            m = re.search(r"\|\s+(\d+) \| (.*)\|$", r)
            if m:
                res.append(m.group(2).rstrip())
        return res

    def exit(self, *keys):
        """Sends keys, waits for the end, checks the terminal, returns (code, standard output)."""
        if keys:
            for k in keys:
                os.write(self.master, k.encode())
                time.sleep(0.05)
        end = time.time() + 10
        while self.p.poll() is None:
            if time.time() > end:
                raise AssertionError("does not end\n" + self.vt.text())
            self.pump(0.02)
        self.settle(0.02)
        out = self.p.stdout.read().decode() if self.p.stdout else ""
        self.check_restored()
        return self.p.returncode, out

    def check_restored(self):
        eq(termios.tcgetattr(self.slave), self.before, "terminal attributes")
        bad = self.vt.modes & {1000, 1002, 1003, 1006, 1049, 2004}
        assert not bad, "terminal modes still on: %s" % bad
        assert 25 in self.vt.modes, "the cursor is hidden"

    def close(self):
        if self.p.poll() is None:
            self.p.kill()
            self.p.wait()
        if self.p.stdout:
            self.p.stdout.close()
        os.close(self.master)
        os.close(self.slave)


def eq(got, want, what=""):
    if got != want:
        raise AssertionError("%s\n got: %r\nwant: %r" % (what, got, want))


def sh(cmd, env=None):
    p = subprocess.Popen(["bash", "-c", cmd], stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, env=env)
    return p.communicate(timeout=60)[0].decode()


def put(name, text, mode=0o644):
    with open(name, "w") as f:
        f.write(text)
    os.chmod(name, mode)


def borders(app):
    """Every row fills the screen exactly and the box lines meet."""
    vt = app.settle() and app.vt
    eq(vt.errors, [], "rows too long")
    last = vt.w - 1
    top = [y for y in range(vt.h) if vt.cells[y][0] == "+"]
    assert len(top) >= 2, "no box\n" + vt.text()
    for y in range(top[0], top[-1] + 1):
        l, r = vt.cells[y][0], vt.cells[y][last]
        assert l in "|+" and r in "|+", "row %d has no border\n%s" % (y, vt.text())
    for x in range(1, last):  # an inner "+" needs a vertical line above or below
        for y in range(top[0], top[-1] + 1):
            if vt.cells[y][x] == "+" and vt.cells[y][x - 1] == "-" and vt.cells[y][x + 1] == "-":
                near = [vt.cells[k][x] for k in (y - 1, y + 1) if top[0] <= k <= top[-1]]
                assert "|" in near or "+" in near, "loose corner at %d,%d\n%s" % (x, y, vt.text())


DF = """Filesystem     1K-blocks    Used Available Use% Mounted on
devtmpfs         1907160       0   1907160   0% /dev
tmpfs            1924744       0   1924744   0% /dev/shm
/dev/sda3       73364480 9876543  63487937  14% /
/dev/sda1        1038336  250112    788224  25% /boot
/dev/sdb1       52403200 1234567  51168633   3% /한글경로
"""


def need_stub():
    """Makes a reboot stub and returns an environment in which reboot is this stub."""
    os.mkdir("stub")
    put("stub/reboot", "#!/bin/bash\necho ran > '%s/marker'\necho stub-reboot-done\n" % os.getcwd(), 0o755)
    env = dict(os.environ, PATH=os.getcwd() + "/stub:" + os.environ["PATH"])
    env.pop("BASH_ENV", None)
    got = sh("type -P reboot; type -t reboot", env).split()
    eq(got, [os.getcwd() + "/stub/reboot", "file"], "reboot must be the stub")
    return {"PATH": env["PATH"]}


def count_loop(a, start, end, command):
    a.send(F7, TAB)
    a.fill(start)
    a.send(TAB)
    a.fill(end)
    a.send(TAB)
    a.fill(command)


# ---- cases ----

def t01_drag_column():
    put("df.txt", DF)
    a = App(["cat df.txt"])
    a.done()
    eq(a.out()[:6], DF.splitlines(), "output")
    x, y = a.vt.find("14%")
    a.drag(x, y - 2, x + 2, y + 2, release=False)
    for k in range(-2, 3):  # live highlight
        eq(a.vt.marked(y + k).strip(), ["0%", "0%", "14%", "25%", "3%"][k + 2], "highlight")
    a.mouse(0, x + 2, y + 2, "m")
    a.cands()
    borders(a)
    a.send(ENTER)
    code, out = a.exit("q")
    eq(code, 0)
    assert out.startswith("cat df.txt | ") and out.count("\n") == 1, out
    eq(sh(out).split(), ["0%", "0%", "14%", "25%", "3%"], out)


def t01b_shapes():
    put("df.txt", DF)
    a = App(["cat df.txt"])
    a.done()
    # part of one line
    a.drag_text("63487937")
    a.cands(True)
    eq(sh(a.exit(ENTER, "q")[1]), "63487937\n")
    # full lines with the line numbers
    a = App(["cat df.txt"])
    a.done()
    x, y = a.vt.find("|  4 | ")
    a.drag(x + 3, y, x + 3, y + 1)
    a.cands()
    eq(sh(a.exit(ENTER, "q")[1]).splitlines(), DF.splitlines()[3:5])
    # two areas with A
    a = App(["cat df.txt"])
    a.done()
    a.drag_text("/dev/sda3")
    a.cands()
    a.send("a")
    a.drag_text("/boot")
    a.cands(True)
    out = sh(a.exit(ENTER, "q")[1])
    eq(out.split(), ["/dev/sda3", "/boot"])
    # V makes full lines from a selection, P prints and ends
    a = App(["cat df.txt"])
    a.done()
    a.drag_text("25%")
    a.cands()
    a.send("v")
    a.cands()
    eq(sh(a.exit("p")[1]).splitlines(), [DF.splitlines()[4]])


def t01c_keyboard():
    put("df.txt", DF)
    a = App()
    a.send("cat df.txt", ENTER)
    a.done()
    a.send(DOWN * 3, RIGHT * 5, " ", RIGHT * 3)
    eq(a.vt.marked(a.vt.find("/dev/sda3")[1]), "sda3", "keyboard highlight")
    a.send(" ")
    a.cands()
    before = a.vt.text()
    a.send(DOWN)
    assert a.vt.text() != before, "the preview must change"
    a.cands(True)
    eq(sh(a.exit("p")[1]), "sda3\n")
    # a click alone selects nothing
    a = App(["cat df.txt"])
    a.done()
    x, y = a.vt.find("/boot")
    a.click(x, y)
    assert "후보 -" in a.vt.text(), a.vt.text()
    eq(a.exit("q"), (0, ""))


def t02_nslookup_loop():
    real = sh("nslookup dns.google")
    ips = re.findall(r"(?m)^Address: (\d+\.\d+\.\d+\.\d+)$", real)
    assert ips, "no DNS here:\n" + real
    put("hosts.txt", "dns.google\nno-such-host.invalid\n")
    a = App(["nslookup dns.google"], h=30)
    a.done()
    y = a.vt.find("Name:")[1]
    x, y = a.vt.find("Address: ", y)
    ip = re.search(r"Address: ([\d.]+)", "".join(a.vt.cells[y])).group(1)
    a.drag(x + 9, y, x + 8 + len(ip), y)
    a.cands()
    a.send("l")
    a.wait("무엇을 반복합니까?")
    a.send(ENTER)
    a.wait("만들어진 명령")
    assert "hosts.txt" in a.vt.text(), a.vt.text()
    borders(a)
    a.send(F5)
    s = a.wait("미리보기")
    assert "지금 서버 (%s)" % HOST in s and "서버 수: 1대" in s, s
    a.send(ENTER)
    a.done(60)
    got = a.out()
    eq(len(got), 2, "lines %r" % got)
    assert got[0] in ["dns.google " + i for i in ips], got
    eq(got[1], "no-such-host.invalid 조회실패")
    assert "#53" not in "\n".join(got)
    eq(a.exit("q"), (0, ""))


def t02b_value_loop():
    put("df.txt", DF)
    a = App(["cat df.txt"])
    a.done()
    x, y = a.vt.find("/dev/sda3")
    a.drag(x, y, x + 8, y + 1)
    a.cands()
    a.send("l")
    a.wait("드래그한 값마다")
    a.send(ENTER)
    a.send("echo got {}")
    a.send(F5)
    a.wait("미리보기")
    a.send(ENTER)
    a.done()
    eq(a.out(), ["got /dev/sda3", "got /dev/sda1"], a.vt.text())


def t03_count_condition():
    a = App()
    count_loop(a, "1", "4", "echo v{}")
    a.send(TAB, TAB, LEFT)  # run place, condition: the last one is "skip these values"
    a.wait("이 값은 건너뛰기")
    a.send(TAB)
    a.fill("3")
    borders(a)
    a.send(F5)
    s = a.wait("미리보기")
    assert "echo" in s and "서버 수: 1대" in s, s
    a.send(ENTER)
    a.done()
    eq(a.out(), ["v1", "v2", "v4"])
    # the loop output can be dragged too
    a.drag_text("v4")
    a.cands()
    a.send(ESC, TAB)
    # first value only
    a.send("t")
    a.wait("첫 값만)")
    a.send(ENTER)
    a.done()
    eq(a.out(), ["v1"])


def t04_edit_syntax():
    a = App()
    count_loop(a, "1", "2", "touch made{}")
    a.send(ESC, "e")
    a.wait("직접 편집 중")
    a.send("if true; then" + ENTER)
    a.send(F5)
    s = a.wait("문법 오류: 실행하지 않았습니다")
    assert re.search(r"\d+번째 줄", s), s
    a.send(ESC)
    a.settle()
    eq([f for f in os.listdir(".") if f.startswith("made")], [], "the edited text was run")
    # back to the fields only after a confirmation
    a.send(ESC, "r")
    a.wait("버리고")
    a.send(ESC)
    assert "직접 편집 중" in a.vt.text()
    a.send("r", ENTER)
    assert "직접 편집 중" not in a.settle()
    # a correct edit runs
    a.send("e")
    a.send("echo edited;", F5)
    a.wait("미리보기")
    a.send(ENTER)
    a.done()
    eq(a.out(), ["edited"])
    eq(sorted(f for f in os.listdir(".") if f.startswith("made")), ["made1", "made2"])


def t05_history():
    shutil.copy(os.devnull, "history.tsv")
    put("history.tsv", "")
    a = App()
    a.send("touch from-history")
    a.send(ESC, "s")
    a.wait("기록에 저장")
    a.send("name1", TAB, F2)
    assert "[한]" in a.vt.text(), a.vt.text()
    a.send("eltmzm tkdydfid ghkrdls")
    assert "디스크 사용량 확인" in a.vt.text(), a.vt.text()
    a.send(ENTER)
    a.wait("저장했습니다")
    count_loop(a, "5", "6", "echo n{}")
    a.send(ESC, "s")
    a.send("loop2", TAB, "x", ENTER)
    a.wait("저장했습니다")
    a.send(F8)
    a.wait("기록 2개")
    a.send(F2, "tkdydfid")
    a.wait("기록 1개")
    s = a.settle()
    assert "name1" in s and "loop2" not in s, s
    borders(a)
    a.send(ENTER)
    a.wait("기록을 열었습니다")
    a.settle(0.3)
    assert not os.path.exists("from-history"), "opening ran the command"
    a.send(F5)
    a.wait("미리보기")  # a shared command always needs a preview
    a.send(ESC)
    assert not os.path.exists("from-history")
    a.send(F8, END + "\x7f" * 10)
    a.send(F2, "loop2", ENTER)
    a.wait("만들어진 명령")
    a.send(F5, ENTER)
    a.done()
    eq(a.out(), ["n5", "n6"])
    a.exit("\x03")
    # another session, and a missing file
    a = App()
    a.send(F8)
    a.wait("기록 2개")
    a.exit("\x03")
    a = App(env={"HISTORY_FILE": "none.tsv"})
    a.send(F8)
    a.settle()
    assert "none.tsv" in a.vt.text(), a.vt.text()
    a.send(F6, "echo works", ENTER)
    a.done()
    eq(a.out(), ["works"])
    assert not os.path.exists("none.tsv")


def t05b_secret_and_fields():
    put("history.tsv", "")
    a = App()
    a.send("mysql --password=abc123 -e x", ESC, "s")
    assert "경고" in a.wait("기록에 저장"), a.vt.text()
    a.send(ESC, F7, TAB, F2)
    assert "[한]" in a.vt.text()
    a.send(F2)
    assert "[영]" in a.vt.text()


def alive(text):
    return subprocess.call(["pgrep", "-f", "^" + text], stdout=subprocess.DEVNULL) == 0


def wait_gone(text):
    end = time.time() + 5
    while alive(text):
        assert time.time() < end, text + " is still running"
        time.sleep(0.05)


def t06_cancel():
    for n, key in ((1, "\x03"), (2, ESC)):
        tag = "100.7%d%d" % (n, os.getpid())
        a = App(["bash -c 'sleep %s; true' & sleep %s" % (tag, tag)])
        a.wait(lambda: alive("sleep " + tag))
        a.wait("실행 중 1초")  # the screen stays alive
        a.send(F8, F6)
        assert "cmdpick" in a.vt.text()
        a.send(key)
        a.wait("취소했습니다")
        wait_gone("sleep " + tag)
        assert a.p.poll() is None
        eq(a.exit("\x03"), (0, ""))
    # the end of cmdpick stops the run too
    tag = "100.79%d" % os.getpid()
    a = App(["sleep " + tag])
    a.wait(lambda: alive("sleep " + tag))
    a.p.terminate()
    eq(a.exit()[0], 128 + 15)
    wait_gone("sleep " + tag)


def t07_reboot():
    env = need_stub()
    a = App(env=env)
    a.send("reboot", ENTER)
    s = a.wait("위험한 명령입니다")
    assert HOST in s, s
    a.settle(0.3)
    assert not os.path.exists("marker"), "ran without confirmation"
    for wrong in ("y", "yes", HOST + "x"):
        a.fill(wrong)
        a.send(ENTER)
        assert "이름이 다릅니다" in a.vt.text(), a.vt.text()
    a.send(ESC)
    a.send(ENTER, ESC)
    a.settle(0.3)
    assert not os.path.exists("marker"), "ran without confirmation"
    # in a loop, inside a condition
    count_loop(a, "1", "1", "reboot")
    a.send(F5)
    a.wait("위험한 명령입니다")
    a.send(ENTER)
    assert "이름이 다릅니다" in a.vt.text()
    a.send(ESC, ESC, "t")
    a.wait("위험한 명령입니다")
    a.send(ENTER, ESC)
    assert not os.path.exists("marker"), "the loop ran without confirmation"
    # gossh does not ask about a second command in the text
    a.send(F6)
    a.fill("gossh -w h 'uptime'; reboot")
    a.send(ENTER)
    assert "서버 수: 1대" in a.wait("위험한 명령입니다")
    a.send(ESC)
    assert not os.path.exists("marker")
    # the right name runs it (the stub)
    a.send(TAB, BACKTAB)
    a.fill("reboot")
    a.send(ENTER, HOST, ENTER)
    a.done()
    eq(a.out(), ["stub-reboot-done"])
    assert os.path.exists("marker")


# A tcsh account on this server that accepts the ssh key. Set TCSH_TARGET to another one.
TCSH = os.environ.get("TCSH_TARGET", "tcshuser@localhost")


def ssh_ok(target):
    return subprocess.call(["ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=5", target, "true"],
                           stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL) == 0


def t08_remote():
    targets = [t for t in ("root@localhost", TCSH) if ssh_ok(t)]
    assert targets, "no ssh key for localhost"
    for target in targets:
        a = App([target, """echo "$USER it's" ab; echo x y"""])
        a.done()
        eq(a.out(), [target.split("@")[0] + " it's ab", "x y"], target)
        assert target in a.vt.rows()[0]
        a.drag_text("it's")
        a.cands(True)
        out = a.exit(ENTER, "q")[1]
        assert out.startswith("ssh "), out
        eq(sh(out), "it's\n", out)
        # a loop on the server
        a = App()
        count_loop(a, "1", "2", "echo $USER-{}")
        a.send(TAB)
        a.fill(target)
        a.send(F5)
        s = a.wait("미리보기")
        assert "대상: " + target in s, s
        a.send(ENTER)
        a.done()
        eq(a.out(), [target.split("@")[0] + "-%d" % i for i in (1, 2)], target)
        a.exit("q")
        # a dangerous word on a server needs the name of that server. echo is harmless.
        a = App([target, "echo reboot"])
        s = a.wait("위험한 명령입니다")
        assert target in s
        a.send(HOST, ENTER)
        assert "이름이 다릅니다" in a.vt.text()
        a.fill(target)
        a.send(ENTER)
        a.done()
        eq(a.out(), ["reboot"])
    print("   targets: " + ", ".join(targets))


    # A single command runs in the login shell, as with plain ssh. In tcsh "!" is special, and the error is shown.
    if TCSH in targets:
        a = App([TCSH, "echo a!b"])
        a.done()
        assert "Event not found" in a.vt.text(), a.vt.text()


def t08b_gossh():
    put("hosts.txt", "localhost\n")
    put("df.txt", DF)
    a = App(["echo one two"])
    a.done()
    a.drag_text("two")
    a.cands(True)
    a.send("g")
    s = a.wait("만들어진 명령")
    assert "gossh -w" in s and " -b" not in s, s
    a.send(ESC, "b")
    assert " -b" in a.vt.text(), a.vt.text()
    a.send("b")
    assert " -b" not in a.vt.text(), a.vt.text()
    a.send(F5)
    s = a.wait("미리보기")
    assert "서버 수: 1대" in s and "gossh" in s, s
    a.send(ENTER)
    a.done(60)
    eq(a.out(), ["localhost: two"], a.vt.text())
    # a dangerous word: gossh gets the terminal and asks. The answer here is "no".
    a.send(F6)
    a.fill("gossh -w hosts.txt 'echo reboot'")
    a.send(ENTER)
    assert "대상 이름  [" not in a.wait("위험한 명령입니다")
    a.send(ENTER)
    a.wait(lambda: 1049 not in a.vt.modes and "다시 입력하세요" in a.vt.text())
    a.send("localhost\n\n")
    a.wait("(y/N)")
    a.send("n\n")
    a.wait("Enter 를 누르면")
    assert "취소되었습니다" in a.vt.text(), a.vt.text()
    a.send("\n")
    a.wait(lambda: 1049 in a.vt.modes and "gossh 가 종료 코드" in a.vt.text())
    borders(a)
    a.send(F7, F6)
    assert a.p.poll() is None
    a.exit("\x03")
    # without gossh: a message, everything else works
    os.mkdir("bin")
    for tool in ("bash", "awk", "sed", "grep", "echo"):
        os.symlink(shutil.which(tool), "bin/" + tool)
    a = App(env={"PATH": os.getcwd() + "/bin"})
    a.send(F7, DOWN, DOWN, TAB, TAB, "uptime", F5)
    assert "gossh 가 설치되어 있지 않아" in a.vt.text(), a.vt.text()
    a.send(F6, "echo ok", ENTER)
    a.done()
    eq(a.out(), ["ok"])


def t09_terminal():
    a = App(["echo hi"])
    a.done()
    eq(a.exit("q"), (0, ""))
    a = App()
    a.settle()
    eq(a.exit("\x03"), (0, ""))
    for sig in (signal.SIGTERM, signal.SIGHUP):
        a = App()
        a.wait("cmdpick")
        a.p.send_signal(sig)
        eq(a.exit(), (128 + sig, ""))
    if TESTBIN:
        for where in ("main", "worker"):
            a = App(env={"CMDPICK_TEST_PANIC": where}, exe=TESTBIN)
            code, _ = a.exit()
            assert code != 0, "panic must give an error code"
            assert "test panic" in a.vt.text(), a.vt.text()
    else:
        print("   panic: skipped, no test binary")


def t09c_print():
    # standard output is the terminal: the command is on the normal screen after the end
    a = App(["echo one two"], pipe=False)
    a.done()
    a.drag_text("two")
    a.cands(True)
    eq(a.exit(ENTER, "q")[0], 0)
    eq(a.vt.rows()[0].strip()[:10], "echo one t")
    # P on a loop with typed host names: the printed text must work after the end of cmdpick
    a = App()
    a.send(F7, DOWN, DOWN, DOWN, TAB)
    a.fill("alpha,node[01-02]")
    a.send(TAB)
    a.fill("echo {} up")
    a.send(TAB)
    a.fill("awk '{print $2}'")
    a.send(ESC)
    code, text = a.exit("p")
    eq(code, 0)
    assert "for h in" in text, text
    eq(sh(text).splitlines(), ["alpha up", "node01 up", "node02 up"], text)


def t09b_tty_access():
    # A command must not write to the screen or read the keys of cmdpick.
    a = App(["echo BROKEN > /dev/tty; read -t 2 x < /dev/tty; echo end"])
    a.done()
    # The text is in the command field and in the title. Any other place means a write to the terminal.
    eq([r for r in a.vt.rows() if "BROKEN" in r and "echo BROKEN" not in r], [], "the command wrote on the screen")
    eq(a.out()[-1], "end")
    borders(a)
    eq(a.exit("q")[0], 0)


def t10_borders():
    put("history.tsv", "")
    ko = "가나다라 한글이 아주 긴 줄입니다 " * 12
    put("ko.txt", "\n".join("%d %s" % (i, ko) for i in range(60)) + "\n")
    put("show.sh", "cat ko.txt; cat ko.txt >&2; exit 3\n")
    dump = []
    for w, h in ((80, 24), (120, 40)):
        a = App(["bash show.sh"], w=w, h=h)
        a.done()
        borders(a)
        x, y = a.vt.find("한글이")
        a.drag(x, y, x + 5, y + 2)
        a.cands()
        borders(a)
        a.send("s")
        a.send("이름" * 30, TAB, "설명" * 30)
        borders(a)
        a.send(ENTER)
        a.wait("저장했습니다")
        a.send(F7)
        borders(a)
        for _ in range(9):
            a.send(DOWN)
            borders(a)
        a.send(F8)
        a.wait("이름이름")
        borders(a)
        a.size(60, 20)
        a.wait("화면이 작습니다")
        eq(a.vt.errors, [])
        a.size(h * 4, w // 2)
        a.wait("기록 ")
        borders(a)
        a.exit("\x03")
    # the three tabs with usual contents, for the reader
    put("history.tsv", "")
    put("df.txt", DF)
    a = App(["cat df.txt"])
    a.done()
    x, y = a.vt.find("14%")
    a.drag(x, y - 2, x + 2, y + 2)
    a.cands()
    dump.append(("명령 탭 80x24", a.settle()))
    a.send("s", "디스크 사용률", TAB, "마운트별 사용률(%)만 출력", ENTER)
    a.wait("저장했습니다")
    count_loop(a, "1", "5", "ping -c1 node{}")
    a.send(TAB, TAB, RIGHT, TAB, "getent hosts node{}")
    borders(a)
    dump.append(("반복문 탭 80x24", a.settle()))
    a.send(ESC, "s", "핑 확인", TAB, "node1~5 응답 확인", ENTER)
    a.wait("저장했습니다")
    a.send(F8)
    a.wait("기록 2개")
    borders(a)
    dump.append(("기록 탭 80x24", a.settle()))
    with open(os.path.join(HERE, "screens.txt"), "w", encoding="utf-8") as f:
        for title, text in dump:
            f.write("== %s ==\n%s\n\n" % (title, text))


def t11_command_line():
    p = subprocess.Popen([BIN, "-h"], stdout=subprocess.PIPE)
    out = p.communicate()[0].decode()
    assert p.returncode == 0 and "사용법" in out
    for args in (["a", "b", "c"], [""]):
        p = subprocess.Popen([BIN] + args, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        out, err = p.communicate()
        assert p.returncode == 2 and out == b"" and "사용법" in err.decode(), args
    p = subprocess.Popen([BIN], stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.PIPE, preexec_fn=os.setsid)
    out, err = p.communicate(timeout=10)
    assert p.returncode == 1 and out == b"" and "터미널" in err.decode(), err
    # several lines go to the direct edit and do not run
    a = App(["touch a1\ntouch a2"])
    a.wait("직접 편집으로 열었습니다")
    assert not os.path.exists("a1")
    # mouse on the tabs and on the key line
    a.click(*a.vt.find("F8 기록"))
    a.wait("기록 ")
    a.click(*a.vt.find("F6 명령"))
    a.send("echo clicked")
    a.click(*a.vt.find("Enter:실행"))
    a.done()
    eq(a.out(), ["clicked"])


def t12_servers():
    put("hosts.txt", "localhost\n127.0.0.1\n")
    # gossh on two servers, with and without -b. The shell of the operator is tcsh.
    a = App(["gossh -w hosts.txt 'echo hi; ls /no_such_x'"], env={"SHELL": "/bin/tcsh"})
    a.done(60)
    eq(sorted(a.out()), ["127.0.0.1: hi", "localhost: hi"], a.vt.text())
    assert "no_such_x" in a.vt.text(), "stderr is not on the screen\n" + a.vt.text()
    a.exit("\x03")
    a = App(["gossh -b -w hosts.txt 'echo hi'"])
    a.done(60)
    eq([x for x in a.out() if x == "hi"], ["hi"], a.vt.text())
    a.exit("\x03")
    # cancel gossh: the local program is gone and the screen still operates
    tag = "20.%d" % os.getpid()
    a = App(["gossh -w hosts.txt 'sleep %s'" % tag])
    a.wait(lambda: alive("gossh -w hosts.txt sleep " + tag))
    a.send("\x03")
    a.wait("취소했습니다")
    wait_gone("gossh -w hosts.txt sleep " + tag)
    a.send(F8, F6)
    assert a.p.poll() is None
    a.exit("\x03")
    # ssh with its own known_hosts file, so the real one does not change
    os.mkdir("sshbin")
    kh = os.getcwd() + "/kh"
    put("sshbin/ssh", "#!/bin/bash\nexec %s -o UserKnownHostsFile=%s -o GlobalKnownHostsFile=/dev/null \"$@\"\n"
        % (shutil.which("ssh"), kh))
    os.chmod("sshbin/ssh", 0o755)
    env = {"PATH": os.getcwd() + "/sshbin:" + os.environ["PATH"]}
    a = App(["root@localhost", "echo new"], env=env)  # a new server
    a.done()
    eq(a.out(), ["new"], a.vt.text())
    assert os.path.getsize(kh) > 0
    a.exit("\x03")
    a = App(["nobody@localhost", "echo x"], env=env)  # no key for this account
    a.wait("ermission denied")
    a.send(F7, F6)
    assert a.p.poll() is None
    a.exit("\x03")
    kind = [x.split()[1] for x in open(kh) if x.startswith("localhost")][0]  # the same type as the real key
    kind = "ecdsa" if "ecdsa" in kind else "rsa" if "rsa" in kind else "ed25519"
    subprocess.check_call(["ssh-keygen", "-q", "-t", kind, "-N", "", "-f", "other"])
    put("kh", "localhost " + " ".join(open("other.pub").read().split()[:2]) + "\n")
    a = App(["root@localhost", "echo BAD" + "KEY"], env=env)  # the key of the server changed
    a.wait(lambda: "HOST IDENTIFICATION" in a.vt.text() or "verification failed" in a.vt.text())
    assert "BADKEY" not in "\n".join(a.out()), a.vt.text()
    assert a.p.poll() is None
    a.exit("\x03")


def main():
    global BIN, TESTBIN
    args = [x for x in sys.argv[1:]]
    only = ""
    if "-k" in args:
        i = args.index("-k")
        only = args[i + 1]
        del args[i:i + 2]
    BIN = os.path.abspath(args[0])
    TESTBIN = os.path.abspath(args[1]) if len(args) > 1 else ""
    home, failed, count = os.getcwd(), 0, 0
    for name, f in sorted(globals().items()):
        if not re.match(r"t\d\d", name) or only not in name:
            continue
        tmp = tempfile.mkdtemp(prefix="cmdpick-e2e-")
        os.chdir(tmp)
        count += 1
        start = time.time()
        try:
            f()
            print("PASS %-26s %.1fs" % (name, time.time() - start))
        except Exception as e:
            failed += 1
            print("FAIL %s: %s: %s" % (name, type(e).__name__, e))
        finally:
            for a in APPS:
                a.close()
            del APPS[:]
            os.chdir(home)
            shutil.rmtree(tmp)
    print("%d passed, %d failed" % (count - failed, failed))
    sys.exit(1 if failed else 0)


BIN = TESTBIN = ""
APPS = []
if __name__ == "__main__":
    main()
