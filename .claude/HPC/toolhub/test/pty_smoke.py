#!/usr/bin/env python3
# pty_smoke.py - smoke test of the real toolhub TUI inside a pty (python 3.6 compatible).
#
# usage: python3 test/pty_smoke.py [binary] [dir.conf] [recommend.conf]
#   defaults: ./toolhub_os8  test/oldmn/dir.conf.sample  recommend.conf.sample
#
# Every case runs the binary with MN_FRAME_MARK=1 in a 100x30 pty and waits for the frame
# markers (ESC]9999;<n>BEL) instead of sleeping. Exit code: 0 = all PASS, 1 = a FAIL.
import os
import pty
import re
import select
import signal
import struct
import sys
import tempfile
import time

import fcntl
import termios

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
BIN = os.path.abspath(sys.argv[1]) if len(sys.argv) > 1 else os.path.join(ROOT, "toolhub_os8")
CONF = os.path.abspath(sys.argv[2]) if len(sys.argv) > 2 else os.path.join(ROOT, "test", "oldmn", "dir.conf.sample")
REC = os.path.abspath(sys.argv[3]) if len(sys.argv) > 3 else os.path.join(ROOT, "recommend.conf.sample")

COLS, ROWS = 100, 30
ENTER = [b"\x1b[?1049h", b"\x1b[?1000h", b"\x1b[?1006h"]
RESTORE = [b"\x1b[?1006l", b"\x1b[?1000l", b"\x1b[?1049l"]
MARK_RE = re.compile(rb"\x1b\]9999;(\d+)\x07")

results = []


def check(name, ok, detail=""):
    results.append(ok)
    print("%s  %s%s" % ("PASS" if ok else "FAIL", name, ("  (" + detail + ")") if detail and not ok else ""))
    return ok


def path_items(conf):
    """Path items of dir.conf in file order (same rules as mn parse_conf)."""
    out = []
    with open(conf, "rb") as f:
        for raw in f.read().decode("utf-8").split("\n"):
            line = raw.rstrip("\r")
            if not line.strip() or line.startswith("#") or line[0] in " \t":
                continue
            if line.startswith("[") and line.rstrip().endswith("]"):
                continue
            name = line.split("|", 1)[0].strip()
            if name.startswith("/"):
                out.append(name)
            elif name.startswith("~"):
                out.append(os.environ.get("HOME", "") + name[1:])
    return out


class Tui(object):
    def __init__(self, cdfile, extra_args=None, extra_env=None):
        args = [BIN, "--conf", CONF, "--rec", REC, "--cd-file", cdfile, "--mode", "tui"] + (extra_args or [])
        env = dict(os.environ)
        env.pop("MN_HANGUL_KEY", None)
        env.update(extra_env or {})
        env["MN_FRAME_MARK"] = "1"
        env["TERM"] = "xterm-256color"
        env.pop("NO_COLOR", None)
        pid, fd = pty.fork()
        if pid == 0:
            try:
                fcntl.ioctl(0, termios.TIOCSWINSZ, struct.pack("HHHH", ROWS, COLS, 0, 0))
                os.execve(BIN, args, env)
            finally:
                os._exit(127)
        self.pid, self.fd = pid, fd
        self.buf = b""
        self.eof = False
        self.status = None
        self.lflag = None

    def _read(self, timeout):
        if self.eof:
            return False
        r, _, _ = select.select([self.fd], [], [], timeout)
        if not r:
            return False
        try:
            data = os.read(self.fd, 65536)
        except OSError:
            data = b""
        if not data:
            self.eof = True
            return False
        self.buf += data
        return True

    def last_mark(self):
        m = MARK_RE.findall(self.buf)
        return int(m[-1]) if m else 0

    def wait_mark(self, above, timeout=3.0):
        end = time.time() + timeout
        while time.time() < end:
            if self.last_mark() > above:
                return True
            if self.eof:
                return False
            self._read(0.05)
        return self.last_mark() > above

    def wait_text(self, text, timeout=3.0):
        end = time.time() + timeout
        while time.time() < end:
            if text in self.buf:
                return True
            if self.eof:
                return False
            self._read(0.05)
        return text in self.buf

    def send_wait(self, data, text, timeout=3.0):
        """Send data, then wait until text shows in the output that follows it."""
        p = len(self.buf)
        self.send(data)
        return self.wait_plain(text, timeout, p)

    def wait_plain(self, text, timeout=3.0, since=0):
        """Like wait_text, but only output after byte `since` counts, and colors (SGR) are removed first."""
        end = time.time() + timeout
        while True:
            if text in SGR_B.sub(b"", self.buf[since:]):
                return True
            if self.eof or time.time() >= end:
                return False
            self._read(0.05)

    def send(self, data):
        n = self.last_mark()
        os.write(self.fd, data)
        return n

    def alive(self):
        pid, _ = os.waitpid(self.pid, os.WNOHANG)
        return pid == 0

    def wait_exit(self, timeout=3.0):
        end = time.time() + timeout
        while time.time() < end:
            self._read(0.05)
            pid, st = os.waitpid(self.pid, os.WNOHANG)
            if pid != 0:
                while self._read(0.05):
                    pass
                self.status = os.WEXITSTATUS(st) if os.WIFEXITED(st) else 128 + os.WTERMSIG(st)
                try:  # the pty keeps its termios while the master is open
                    self.lflag = termios.tcgetattr(self.fd)[3]
                except termios.error:
                    self.lflag = None
                return self.status
        os.kill(self.pid, signal.SIGKILL)
        os.waitpid(self.pid, 0)
        return None


def restored(buf):
    """Restore sequences present exactly once, in order, after every enter sequence."""
    if buf.count(RESTORE[-1]) != 1 or buf.count(RESTORE[0]) != 1 or buf.count(RESTORE[1]) != 1:
        return False
    pos = []
    for s in RESTORE:
        pos.append(buf.rfind(s))
    if min(pos) < 0 or pos != sorted(pos):
        return False
    return pos[0] > buf.rfind(ENTER[-1])


COOKED = termios.ICANON | termios.ECHO


def cooked(t):
    return t.lflag is not None and (t.lflag & COOKED) == COOKED


def case_number_enter(tmp):
    cd = os.path.join(tmp, "cd1")
    open(cd, "w").close()
    want = path_items(CONF)[1]
    t = Tui(cd)
    check("number: first frame marker", t.wait_mark(0))
    check("number: raw mode while running", termios.tcgetattr(t.fd)[3] & COOKED == 0)
    check("number: mouse mode on at start", all(s in t.buf for s in ENTER))
    n = t.send(b"2")
    check("number: digit frame", t.wait_mark(n) and "번호: ".encode() in t.buf)
    t.send(b"\r")
    rc = t.wait_exit()
    check("number: exit 0", rc == 0, "rc=%r" % rc)
    check("number: cooked mode after exit", cooked(t), "lflag=%r" % t.lflag)
    with open(cd) as f:
        got = f.read()
    check("number: cd file has item 2", got == 'cd "%s"\n' % want, repr(got))
    check("number: restore sequences in order", restored(t.buf))
    tail = t.buf[t.buf.rfind(RESTORE[-1]) + len(RESTORE[-1]):]
    msg = ("이동: ").encode()
    check("number: move message after restore", msg in tail and want.encode() in tail, repr(tail))
    check("number: no screen output after restore", b"\x1b[?" not in tail and b"\x1b]" not in tail, repr(tail))


def case_click_rec_tab(tmp):
    cd = os.path.join(tmp, "cd2")
    open(cd, "w").close()
    t = Tui(cd)
    check("click: first frame marker", t.wait_mark(0))
    # " [ 툴 목록 ]  [ 추천작업 ]": the 추천작업 tab is at display columns 15..26 (1-based)
    n = t.send(b"\x1b[<0;18;1M\x1b[<0;18;1m")
    ok = t.wait_mark(n) and t.wait_text("< gossh >".encode()) and t.wait_text("1.".encode())
    check("click: 추천작업 tab opened by SGR click", ok)
    check("click: recommendation Q text shown", "여러 서버에서 같은 명령을".encode() in t.buf)
    n = t.send(b"q")
    check("click: first q goes back (frame)", t.wait_mark(n))
    time.sleep(0.1)
    check("click: still running after first q", t.alive())
    t.send(b"q")
    rc = t.wait_exit()
    check("click: exit 0 after q q", rc == 0, "rc=%r" % rc)
    check("click: cooked mode after exit", cooked(t), "lflag=%r" % t.lflag)
    check("click: restore sequences in order", restored(t.buf))
    with open(cd) as f:
        check("click: cd file untouched", f.read() == "")


def case_click_move_release(tmp):
    """A click that moves must wait for its button release: a release sent after exit reaches the shell
    as typed text (^[[<0;x;ym) in GNOME Terminal."""
    cd = os.path.join(tmp, "cd_rel")
    open(cd, "w").close()
    want = path_items(CONF)[0]
    t = Tui(cd)
    check("click-move: first frame marker", t.wait_mark(0))
    i = t.buf.find(want.encode())  # first frame: the list row comes before the detail pane
    rows = re.findall(rb"\x1b\[(\d+);1H", t.buf[:i])
    y = int(rows[-1]) if rows else 0
    check("click-move: path row found", y > 0)
    # item 1 is selected at start: one press on it chooses the move
    t.send(b"\x1b[<0;10;%dM" % y)
    time.sleep(0.2)
    check("click-move: still running until the release", t.alive())
    t.send(b"\x1b[<0;10;%dm" % y)
    rc = t.wait_exit()
    check("click-move: exit 0 after the release", rc == 0, "rc=%r" % rc)
    check("click-move: cooked mode after exit", cooked(t), "lflag=%r" % t.lflag)
    with open(cd) as f:
        got = f.read()
    check("click-move: cd file", got == 'cd "%s"\n' % want, repr(got))


def case_direct_shell(tmp):
    """./toolhub_os8 started directly (no --cd-file, no mn hook): a move opens $SHELL in the folder."""
    home = os.path.join(tmp, "dhome")
    os.makedirs(home, exist_ok=True)
    want = os.path.join(tmp, "direct_dest")
    os.makedirs(want, exist_ok=True)
    conf = os.path.join(tmp, "direct.conf")
    with open(conf, "w") as f:
        f.write("[T]\n%s | dest\n" % want)
    env = dict(os.environ, HOME=home, SHELL="/bin/sh", MN_CONF=conf, MN_FRAME_MARK="1", TERM="xterm-256color", PS1="SH> ")
    env.pop("MN_NO_SUBSHELL", None)
    pid, fd = pty.fork()
    if pid == 0:
        try:
            fcntl.ioctl(0, termios.TIOCSWINSZ, struct.pack("HHHH", ROWS, COLS, 0, 0))
            os.execve(BIN, [BIN, "--rec", REC], env)
        finally:
            os._exit(127)
    t = Tui.__new__(Tui)
    t.pid, t.fd, t.buf, t.eof, t.status, t.lflag = pid, fd, b"", False, None, None
    check("direct: first frame marker", t.wait_mark(0))
    t.send(b"1\r")
    check("direct: new shell notice", t.wait_text("새 셸을 엽니다".encode()))
    check("direct: shell prompt", t.wait_text(b"SH> "))
    p = len(t.buf)
    t.send(b"pwd\n")
    check("direct: shell runs in the chosen folder", t.wait_plain(os.path.realpath(want).encode(), 3.0, p), repr(t.buf[p:]))
    t.send(b"exit\n")
    rc = t.wait_exit()
    check("direct: shell exits", rc == 0, "rc=%r" % rc)


def case_signal(tmp, sig, code):
    cd = os.path.join(tmp, "cd_sig")
    open(cd, "w").close()
    t = Tui(cd)
    check("signal %d: first frame" % sig, t.wait_mark(0))
    os.kill(t.pid, sig)
    rc = t.wait_exit()
    check("signal %d: exit %d" % (sig, code), rc == code, "rc=%r" % rc)
    check("signal %d: cooked mode after exit" % sig, cooked(t), "lflag=%r" % t.lflag)
    check("signal %d: restore sequences in order" % sig, restored(t.buf))


def case_task_enter(tmp):
    cd = os.path.join(tmp, "cd3")
    open(cd, "w").close()
    t = Tui(cd)
    check("task: first frame", t.wait_mark(0))
    n = t.send(b"\t")
    check("task: Tab opens 추천작업", t.wait_mark(n) and t.wait_text("< gossh >".encode()))
    t.send(b"\r")
    rc = t.wait_exit()
    check("task: exit 0", rc == 0, "rc=%r" % rc)
    tail = t.buf[t.buf.rfind(RESTORE[-1]):]
    check("task: command printed after restore", b'gossh -w hosts.txt "uptime"' in tail, repr(tail))


F2 = b"\x1bOQ"
SGR_B = re.compile(rb"\x1b\[[0-9;]*m")


def case_hangul_list(tmp):
    # / search on the list screen: F2 switches to 한, 두벌식 keys compose Hangul.
    cd = os.path.join(tmp, "cd6")
    t = Tui(cd)
    check("hangul: first frame", t.wait_mark(0))
    check("hangul: / starts the search in 영 mode", t.send_wait(b"/", "검색[영]: ".encode()))
    check("hangul: F2 switches to 한", t.send_wait(F2, "검색[한]: ".encode()))
    check("hangul: tjfwjd shows 설정", t.send_wait(b"tjfwjd", "검색[한]: 설정".encode()))
    check("hangul: Backspace removes one jamo (설저)", t.send_wait(b"\x7f", "검색[한]: 설저".encode()))
    check("hangul: F2 again goes back to 영", t.send_wait(F2, "검색[영]: 설저".encode()))
    check("hangul: Shift+Space is an ordinary space", t.send_wait(b" ", "검색[영]: 설저 ".encode()))
    t.send_wait(b"\x1b", b"\x1b]9999;")
    t.send(b"q")
    check("hangul: Esc, q quits", t.wait_exit() == 0)


def case_hangul_env_key(tmp):
    # MN_HANGUL_KEY=ctrl-g makes Ctrl+G the switch key.
    cd = os.path.join(tmp, "cd7")
    t = Tui(cd, extra_env={"MN_HANGUL_KEY": "ctrl-g"})
    check("hangul key: first frame", t.wait_mark(0))
    t.send_wait(b"/", "검색[영]: ".encode())
    check("hangul key: Ctrl+G switches to 한", t.send_wait(b"\x07", "검색[한]: ".encode()))
    check("hangul key: rk shows 가", t.send_wait(b"rk", "검색[한]: 가".encode()))
    t.send_wait(b"\x1b", b"\x1b]9999;")
    t.send(b"q")
    check("hangul key: quits", t.wait_exit() == 0)


def case_question(tmp):
    # Question search on the 추천작업 screen: mixed 영/한 input finds the gossh -b task.
    cd = os.path.join(tmp, "cd8")
    t = Tui(cd)
    check("question: first frame", t.wait_mark(0))
    check("question: Tab opens 추천작업 with the search box", t.send_wait(b"\t", "검색할 작업 입력".encode()))
    t.send_wait(b"/", "검색[영]: ".encode())
    t.send_wait(b"ldap ", "검색[영]: ldap ".encode())
    t.send_wait(F2, "검색[한]: ".encode())
    check("question: typed text shown (ldap 설정파일 그룹별)",
          t.send_wait(b"tjfwjdvkdlf rmfnqquf", "검색[한]: ldap 설정파일 그룹별".encode()))
    check("question: gossh task in the results", t.wait_plain(b"[gossh]"))
    t.send_wait(b"\r", b"\x1b]9999;")
    t.send(b"\r")
    rc = t.wait_exit()
    tail = t.buf[t.buf.rfind(RESTORE[-1]):]
    check("question: Enter, Enter prints the gossh -b command", rc == 0 and b"gossh -w hosts.txt -b" in tail,
          "rc=%r tail=%r" % (rc, tail[-300:]))


def case_no_mouse(tmp):
    cd = os.path.join(tmp, "cd4")
    t = Tui(cd, ["--no-mouse"])
    check("no-mouse: first frame", t.wait_mark(0))
    check("no-mouse: mouse reports not enabled", b"\x1b[?1000h" not in t.buf)
    t.send(b"\x1b")
    check("no-mouse: lone Esc quits on first page", t.wait_exit() == 0)
    check("no-mouse: restore sequences", restored(t.buf))


def case_idle(tmp):
    cd = os.path.join(tmp, "cd5")
    t = Tui(cd)
    check("idle: first frame", t.wait_mark(0))
    size = len(t.buf)
    end = time.time() + 2.0
    while time.time() < end:
        t._read(0.1)
    check("idle: 0 bytes written in 2 s", len(t.buf) == size, "%d bytes" % (len(t.buf) - size))
    t.send(b"q")
    check("idle: q quits", t.wait_exit() == 0)


def main():
    if not os.access(BIN, os.X_OK):
        print("no binary: %s" % BIN)
        return 2
    tmp = tempfile.mkdtemp(prefix="pty_smoke.")
    case_number_enter(tmp)
    case_click_rec_tab(tmp)
    case_click_move_release(tmp)
    case_direct_shell(tmp)
    case_task_enter(tmp)
    case_hangul_list(tmp)
    case_hangul_env_key(tmp)
    case_question(tmp)
    case_no_mouse(tmp)
    case_idle(tmp)
    case_signal(tmp, signal.SIGTERM, 128 + signal.SIGTERM)
    case_signal(tmp, signal.SIGINT, 128 + signal.SIGINT)
    case_signal(tmp, signal.SIGHUP, 128 + signal.SIGHUP)
    fails = results.count(False)
    print("%d PASS, %d FAIL" % (results.count(True), fails))
    return 1 if fails else 0


if __name__ == "__main__":
    sys.exit(main())
