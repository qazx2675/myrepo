#!/usr/bin/env python3
# integ_check.py - plan 12 integration checks 1..6 on the target host (python 3.6, stdlib only).
#
# usage: python3 test/integ_check.py
#   The demo root is the parent of test/ (/tmp/toolhub_demo in the bundle). `bash /tmp/test.sh auto`
#   makes conf/dir.conf + conf/recommend.conf there first.
#
#   1  parity with the old bash mn (test/parity.sh on the sample, the demo and the testdata dir.conf files)
#   2  folder move in csh, tcsh and bash through the real profile.d hooks: `mnc 2` and `mn 2`, then pwd
#   3  pty, keyboard only: digits+Enter, / search, Tab, <-/->, r, q, Enter on a task prints its command
#   4  pty, mouse: click the 추천작업 tab, click a tool tab, double click a task, double click a path
#   5  terminal restore after q, SIGINT and SIGTERM
#   6  `mnc -r gossh 1` prints exactly the A lines of entry 1
#   +  test/install_test.sh (install / uninstall in a temp folder)
# Every check writes HOME and temp files under /tmp only. Exit code: 0 = all PASS, 1 = a FAIL.
import glob
import os
import pty
import re
import select
import shutil
import signal
import struct
import subprocess
import sys
import tempfile
import time

import fcntl
import termios

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
BIN = os.path.join(ROOT, "toolhub_os8")
MNSH = os.path.join(ROOT, "mn.sh")
CONF = os.path.join(ROOT, "conf", "dir.conf")
REC = os.path.join(ROOT, "conf", "recommend.conf")
BUILTIN = os.path.join(ROOT, "recommend.default.conf")  # the catalogue embedded in the binary
INSTALLED_MNSH = "/usr/local/lib/toolhub/mn.sh"

COLS, ROWS = 120, 40
ENTER_SEQ = [b"\x1b[?1049h", b"\x1b[?1000h", b"\x1b[?1006h"]
RESTORE = [b"\x1b[?1006l", b"\x1b[?1000l", b"\x1b[?1049l"]
LEAVE = b"\x1b[?1006l\x1b[?1000l\x1b[?25h\x1b[?1049l"
MARK_RE = re.compile(rb"\x1b\]9999;(\d+)\x07")
SGR_RE = re.compile(r"\x1b\[[0-9;]*m")
LINE_RE = re.compile(rb"\x1b\[H\x1b\[2J|\x1b\[(\d+);1H(.*?)\x1b\[0m\x1b\[K", re.S)
KEY = {"up": b"\x1b[A", "down": b"\x1b[B", "right": b"\x1b[C", "left": b"\x1b[D"}

results = []
TMP = tempfile.mkdtemp(prefix="toolhub_integ.", dir="/tmp")


def check(name, ok, detail=""):
    results.append(bool(ok))
    print("%s  %s%s" % ("PASS" if ok else "FAIL", name, ("  (" + detail + ")") if detail and not ok else ""))
    sys.stdout.flush()
    return ok


def info(text):
    print("      " + text)


# ---------------------------------------------------------------- data helpers

def rune_width(c):
    r = ord(c)
    if r == 0 or r < 0x20 or 0x7f <= r < 0xa0:
        return 0
    if 0x0300 <= r <= 0x036f or 0x200b <= r <= 0x200f or 0xfe00 <= r <= 0xfe0f or r == 0xfeff:
        return 0
    for lo, hi in ((0x1100, 0x115f), (0x2e80, 0x303e), (0x3041, 0x33ff), (0x3400, 0x4dbf), (0x4e00, 0x9fff),
                   (0xa000, 0xa4cf), (0xa960, 0xa97f), (0xac00, 0xd7a3), (0xf900, 0xfaff), (0xfe30, 0xfe6f),
                   (0xff00, 0xff60), (0xffe0, 0xffe6), (0x1f300, 0x1f64f), (0x1f900, 0x1f9ff), (0x20000, 0x3fffd)):
        if lo <= r <= hi:
            return 2
    return 1


def str_width(s):
    return sum(rune_width(c) for c in s)


def path_items(conf, home):
    """Path items of dir.conf in file order (mn parse_conf rules)."""
    out = []
    with open(conf, "rb") as f:
        for raw in f.read().decode("utf-8").split("\n"):
            line = raw.rstrip("\r")
            t = line.strip(" \t")
            if not t or line.startswith("#") or line[0] in " \t":
                continue
            if t.startswith("[") and t.endswith("]"):
                continue
            name = t.split("|", 1)[0].strip(" \t")
            if name.startswith("/"):
                out.append(name)
            elif name.startswith("~"):
                out.append(home + name[1:])
    return out


def rec_tools(rec):
    """The tools toolhub shows: the built-in catalogue (BUILTIN) with recommend.conf merged on
    top (rec.go mergeRec: same tool name adds to it, same Q replaces A and D, new Q is added,
    new tool is added at the end)."""
    if not os.path.exists(BUILTIN):
        return parse_rec(rec)
    tools = parse_rec(BUILTIN)
    for name, tasks in parse_rec(rec):
        bt = [t for t in tools if t[0].lower() == name.lower()]
        if not bt:
            tools.append((name, tasks))
            continue
        for fk in tasks:
            same = [k for k in bt[0][1] if k["Q"] == fk["Q"]]
            if same:
                same[0]["A"], same[0]["D"] = fk["A"], fk["D"]
            else:
                bt[0][1].append(fk)
    return tools


def parse_rec(rec):
    """recommend.conf text -> list of (name, [ {Q, A[], D[]} ]) in file order (rec.go rules)."""
    tools = []
    cur = None
    with open(rec, "rb") as f:
        for raw in f.read().decode("utf-8").split("\n"):
            s = raw.rstrip("\r").strip(" \t")
            if not s or s.startswith("#"):
                continue
            if len(s) >= 2 and s[0] == "[" and s[-1] == "]":
                name = s[1:-1].strip(" \t")
                cur = None
                for t in tools:
                    if t[0].lower() == name.lower():
                        cur = t
                if cur is None and name:
                    cur = (name, [])
                    tools.append(cur)
                continue
            m = s[0]
            if m in "QAD" and (len(s) == 1 or s[1] in " \t"):
                text = s[1:].strip(" \t")
                if not text or cur is None:
                    continue
                if m == "Q":
                    cur[1].append({"Q": text, "A": [], "D": []})
                elif cur[1]:
                    cur[1][-1][m].append(text)
    return tools


def task_output(tool, task):
    """Expected text that toolhub prints for a task (finishAction), colors removed."""
    out = ["# [%s] %s" % (tool, task["Q"])]
    out += ["# " + d for d in task["D"]]
    if not task["A"]:
        out.append("# (명령 없음)")
    out += task["A"]
    return "\n".join(out) + "\n"


def env_for(home):
    env = dict(os.environ)
    env["HOME"] = home
    env["MN_CONF"] = CONF
    env.setdefault("LANG", "en_US.UTF-8")
    return env


def new_home(tag):
    h = os.path.join(TMP, "home_" + tag)
    os.makedirs(h, exist_ok=True)
    return h


# ---------------------------------------------------------------- pty driver with a small screen model

class Tui(object):
    """toolhub TUI in a pty. The screen model understands exactly what screen.go writes:
    ESC[H ESC[2J (full redraw) and ESC[<y>;1H <line> ESC[0m ESC[K (one line)."""

    def __init__(self, cdfile, extra_args=None, cols=COLS, rows=ROWS):
        args = [BIN, "--conf", CONF, "--rec", REC, "--cd-file", cdfile, "--mode", "tui"] + (extra_args or [])
        env = dict(os.environ)
        env["MN_FRAME_MARK"] = "1"
        env["TERM"] = "xterm-256color"
        env["HOME"] = os.path.dirname(cdfile)
        env.pop("NO_COLOR", None)
        pid, fd = pty.fork()
        if pid == 0:
            try:
                fcntl.ioctl(0, termios.TIOCSWINSZ, struct.pack("HHHH", rows, cols, 0, 0))
                os.execve(BIN, args, env)
            finally:
                os._exit(127)
        self.pid, self.fd = pid, fd
        self.buf = b""
        self.eof = False
        self.status = None
        self.lflag = None
        self.lines = {}  # y (0-based) -> raw bytes of the line
        self._pend = b""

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
        self._screen(data)
        return True

    def _screen(self, data):
        d = self._pend + data
        p = 0
        for m in LINE_RE.finditer(d):
            if m.group(1) is None:
                self.lines = {}
            else:
                self.lines[int(m.group(1)) - 1] = m.group(2)
            p = m.end()
        self._pend = d[p:][-8192:]

    def text(self, y):
        return SGR_RE.sub("", self.lines.get(y, b"").decode("utf-8", "replace"))

    def selected(self, y):
        return self.lines.get(y, b"").startswith(b"\x1b[7m")

    def find_row(self, needle, y0=0, y1=None):
        for y in range(y0, ROWS if y1 is None else y1):
            if needle in self.text(y):
                return y
        return -1

    def last_mark(self):
        m = MARK_RE.findall(self.buf)
        return int(m[-1]) if m else 0

    def wait_mark(self, above, timeout=3.0):
        end = time.time() + timeout
        while time.time() < end:
            if self.last_mark() > above:
                # take every byte of this frame (the marker is the last thing a Draw writes)
                return True
            if self.eof:
                return False
            self._read(0.05)
        return self.last_mark() > above

    def send(self, data):
        n = self.last_mark()
        os.write(self.fd, data)
        return n

    def key(self, data, timeout=3.0):
        """Send one input and wait for its frame marker."""
        return self.wait_mark(self.send(data), timeout)

    def click(self, x0, y0):
        """Left click (press + release) at 0-based column x0, row y0."""
        return self.key(b"\x1b[<0;%d;%dM\x1b[<0;%d;%dm" % (x0 + 1, y0 + 1, x0 + 1, y0 + 1))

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
                try:
                    self.lflag = termios.tcgetattr(self.fd)[3]
                except termios.error:
                    self.lflag = None
                os.close(self.fd)
                return self.status
        os.kill(self.pid, signal.SIGKILL)
        os.waitpid(self.pid, 0)
        os.close(self.fd)
        return None

    def tail(self):
        """Text printed after the terminal restore, colors removed, CRLF -> LF."""
        i = self.buf.rfind(RESTORE[-1])
        t = self.buf[i + len(RESTORE[-1]):] if i >= 0 else b""
        return SGR_RE.sub("", t.decode("utf-8", "replace")).replace("\r\n", "\n")


def restored(buf):
    """Restore sequences exactly once each, in order, after every enter sequence."""
    if any(buf.count(s) != 1 for s in RESTORE):
        return False
    pos = [buf.rfind(s) for s in RESTORE]
    return min(pos) >= 0 and pos == sorted(pos) and pos[0] > buf.rfind(ENTER_SEQ[-1])


COOKED = termios.ICANON | termios.ECHO


def cooked(t):
    return t.lflag is not None and (t.lflag & COOKED) == COOKED


def cdfile(tag):
    h = new_home(tag)
    p = os.path.join(h, ".mn_cd")
    open(p, "w").close()
    return p


def read_file(p):
    with open(p, "rb") as f:
        return f.read().decode("utf-8")


def tool_tab_x(t, label):
    """0-based start column of a tool tab label on row 3 (row 2 is the question search box), or -1."""
    row = t.text(3)
    for cand in ("< %s >" % label, "  %s  " % label):
        i = row.find(cand)
        if i >= 0:
            return str_width(row[:i])
    return -1


def active_tool(t):
    m = re.search(r"< (.+?) >", t.text(3))
    return m.group(1) if m else None


# ---------------------------------------------------------------- checks

def check1_parity():
    confs = [os.path.join(ROOT, "test", "oldmn", "dir.conf.sample"), CONF]
    confs += sorted(glob.glob(os.path.join(ROOT, "testdata", "*.conf")))
    cmd = ["bash", os.path.join(ROOT, "test", "parity.sh"), os.path.join(ROOT, "test", "oldmn", "mn"), BIN] + confs
    p = subprocess.run(cmd, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, env=env_for(new_home("parity")))
    out = p.stdout.decode("utf-8", "replace")
    summary = [l for l in out.splitlines() if l.startswith("---- parity")]
    fails = [l for l in out.splitlines() if l.startswith("FAIL")]
    check("1 parity: mnc output = old mn output (sample + demo + testdata dir.conf, %d files)" % len(confs),
          p.returncode == 0 and not fails, "; ".join(fails[:5]) or out[-500:])
    if summary:
        info(summary[-1])


def make_hooks(home):
    """The real profile.d hooks with the installed mn.sh path changed to the demo mn.sh."""
    out = {}
    for name in ("mn.csh", "mn.sh"):
        src = read_file(os.path.join(ROOT, "profile.d", name))
        if INSTALLED_MNSH not in src:
            raise SystemExit("hook %s does not contain %s" % (name, INSTALLED_MNSH))
        dst = os.path.join(home, "hook_" + name)
        with open(dst, "wb") as f:
            f.write(src.replace(INSTALLED_MNSH, MNSH).encode("utf-8"))
        out[name] = dst
    return out


def check2_move():
    want = path_items(CONF, "")[1]
    for sh in ("csh", "tcsh", "bash"):
        if not shutil.which(sh):
            check("2 move: %s installed" % sh, False, "no %s" % sh)
            continue
        for cmd in ("mnc 2", "mn 2"):
            home = new_home("mv_%s_%s" % (sh, cmd.split()[0]))
            hooks = make_hooks(home)
            if sh == "bash":
                argv = ["bash", "--norc", "--noprofile", "-c",
                        '. "%s"\ncd /\n%s\npwd\n' % (hooks["mn.sh"], cmd)]
            else:
                script = os.path.join(home, "run.csh")
                with open(script, "wb") as f:  # one command per line: csh expands aliases per line
                    f.write(('source "%s"\ncd /\n%s\npwd\n' % (hooks["mn.csh"], cmd)).encode("utf-8"))
                argv = [sh, "-f", script]
            p = subprocess.run(argv, stdout=subprocess.PIPE, stderr=subprocess.PIPE, stdin=subprocess.DEVNULL,
                               env=env_for(home), cwd="/")
            lines = p.stdout.decode("utf-8", "replace").rstrip("\n").split("\n")
            ok = p.returncode == 0 and lines[-1] == want and ("이동: " + want) in lines
            check("2 move: %-4s `%s` then pwd = path item 2" % (sh, cmd), ok,
                  "rc=%d out=%r err=%r" % (p.returncode, lines[-3:], p.stderr.decode("utf-8", "replace")[-200:]))


def list_item_rows(t):
    """Rows of the list area (y >= 2) that hold an item ("- " after the indent)."""
    rows = []
    for y in range(2, ROWS - 7):
        s = t.text(y)
        if s.lstrip(" ").startswith("- "):
            rows.append(y)
    return rows


def check3_keyboard():
    items = path_items(CONF, "")
    tools = rec_tools(REC)
    names = [x[0] for x in tools]
    # a. digits + Enter
    cd = cdfile("k_num")
    t = Tui(cd)
    check("3 keys: first frame", t.wait_mark(0))
    ok = t.key(b"2") and "번호: 2" in t.text(ROWS - 2)
    check("3 keys: digit 2 shows in the status line", ok, repr(t.text(ROWS - 2)))
    t.send(b"\r")
    rc = t.wait_exit()
    got = read_file(cd)
    check("3 keys: 2 + Enter moves (exit 0, cd file = path item 2)", rc == 0 and got == 'cd "%s"\n' % items[1],
          "rc=%r cd=%r" % (rc, got))
    check("3 keys: move message printed", ("이동: " + items[1]) in t.tail(), repr(t.tail()))

    # b. / search, Enter keeps, r, ->, <-, Tab, q levels
    cd = cdfile("k_flow")
    t = Tui(cd)
    t.wait_mark(0)
    n_all = len(list_item_rows(t))
    ok = t.key(b"/") and "검색[영]: " in t.text(ROWS - 2)
    check("3 keys: / starts the search", ok, repr(t.text(ROWS - 2)))
    for ch in b"pm_mon":
        t.key(bytes([ch]))
    rows = list_item_rows(t)
    ok = len(rows) == 1 and "pm_monitor" in t.text(rows[0]) and "1건" in t.text(ROWS - 2)
    check("3 keys: typing 'pm_mon' filters the list to 1 row", ok,
          "rows=%r status=%r" % ([t.text(y) for y in rows], t.text(ROWS - 2)))
    ok = t.key(b"\r") and "검색 중: pm_mon" in t.text(ROWS - 1)
    check("3 keys: Enter keeps the filter", ok, repr(t.text(ROWS - 1)))
    ok = t.key(b"r") and active_tool(t) == "pm_monitor"
    check("3 keys: r opens the 추천작업 tab of the selected tool", ok, repr(t.text(3)))
    q_before = t.text(5)
    ok = t.key(KEY["right"]) and active_tool(t) not in (None, "pm_monitor") and t.text(5) != q_before
    nxt = active_tool(t)
    check("3 keys: -> switches the tool tab (and the task list)", ok, "%r %r" % (t.text(3), t.text(5)))
    ok = t.key(KEY["left"]) and active_tool(t) == "pm_monitor" and t.text(5) == q_before
    check("3 keys: <- switches back (%s -> pm_monitor)" % nxt, ok, repr(t.text(3)))
    ok = t.key(b"\t") and active_tool(t) is None
    rows = list_item_rows(t)
    ok = ok and len(rows) == 1 and "pm_monitor" in t.text(rows[0])
    check("3 keys: Tab goes back to the 툴 목록 tab (filter kept)", ok, repr([t.text(y) for y in range(2, 5)]))
    ok = t.key(b"q") and t.alive() and len(list_item_rows(t)) == n_all
    check("3 keys: q clears the filter (all %d rows back), TUI still runs" % n_all, ok)
    ok = t.key(b"\t") and active_tool(t) is not None and t.key(b"q") and t.alive() and active_tool(t) is None
    check("3 keys: Tab opens 추천작업, q goes back to the list", ok)
    t.send(b"q")
    rc = t.wait_exit()
    check("3 keys: q on the first page quits (exit 0, cd file empty)", rc == 0 and read_file(cd) == "", "rc=%r" % rc)

    # c. Enter on a task prints its command
    cd = cdfile("k_task")
    t = Tui(cd)
    t.wait_mark(0)
    t.key(b"\t")
    first = active_tool(t)
    t.key(KEY["down"])
    t.send(b"\r")
    rc = t.wait_exit()
    k = names.index(first) if first in names else -1
    want = task_output(first, tools[k][1][1]) if k >= 0 else "?"
    check("3 keys: Tab, down, Enter prints task 2 of %s (exit 0, exact text)" % first,
          rc == 0 and t.tail() == want, "rc=%r got=%r want=%r" % (rc, t.tail(), want))


def check4_mouse():
    items = path_items(CONF, "")
    tools = rec_tools(REC)
    names = [x[0] for x in tools]
    cd = cdfile("m_task")
    t = Tui(cd)
    t.wait_mark(0)
    row0 = t.text(0)
    i = row0.find("[ 추천작업 ]")
    x = str_width(row0[:i]) + 3
    ok = i >= 0 and t.click(x, 0) and active_tool(t) is not None and "1. Q" in t.text(5)
    check("4 mouse: click on the 추천작업 tab opens it", ok, "%r %r" % (t.text(3), t.text(5)))
    # the tool tab strip scrolls (19+ tools): pick a tab that is on screen and not active
    vis = [n for n in names if n != active_tool(t) and tool_tab_x(t, n) >= 0]
    target = vis[0] if vis else names[1]
    k = names.index(target)
    x = tool_tab_x(t, target)
    before = t.text(5)
    ok = x >= 0 and t.click(x + 2, 3) and active_tool(t) == target and t.text(5) != before \
        and tools[k][1][0]["Q"] in t.text(5)
    check("4 mouse: click on tool tab '%s' changes the task list" % target, ok, "%r %r" % (t.text(3), t.text(5)))
    # double click on task 2 (row 6): press+release twice, well inside 400 ms
    t.send(b"\x1b[<0;10;7M\x1b[<0;10;7m")
    time.sleep(0.05)
    t.send(b"\x1b[<0;10;7M\x1b[<0;10;7m")
    rc = t.wait_exit()
    want = task_output(target, tools[k][1][1])
    check("4 mouse: double click on task 2 prints its command (exit 0, exact text)",
          rc == 0 and t.tail() == want, "rc=%r got=%r" % (rc, t.tail()))

    cd = cdfile("m_path")
    t = Tui(cd)
    t.wait_mark(0)
    y = t.find_row("[3] ", 2, ROWS - 7)
    ok = y >= 0 and not t.selected(y)
    check("4 mouse: path item 3 is on screen and not selected", ok, "y=%d" % y)
    t.send(b"\x1b[<0;20;%dM\x1b[<0;20;%dm" % (y + 1, y + 1))
    time.sleep(0.05)
    t.send(b"\x1b[<0;20;%dM\x1b[<0;20;%dm" % (y + 1, y + 1))
    rc = t.wait_exit()
    got = read_file(cd)
    check("4 mouse: double click on path item 3 writes the cd file", rc == 0 and got == 'cd "%s"\n' % items[2],
          "rc=%r cd=%r" % (rc, got))


def check5_restore():
    for label, act, code in (("q", None, 0), ("SIGINT", signal.SIGINT, 130), ("SIGTERM", signal.SIGTERM, 143)):
        cd = cdfile("r_" + label)
        t = Tui(cd)
        t.wait_mark(0)
        t.key(KEY["down"])
        if act is None:
            t.send(b"q")
        else:
            os.kill(t.pid, act)
        rc = t.wait_exit()
        ok = rc == code and restored(t.buf) and t.buf.endswith(LEAVE) and cooked(t)
        check("5 restore after %-7s: exit %d, output ends with ESC[?1006l ESC[?1000l (ESC[?25h) ESC[?1049l, cooked tty"
              % (label, code), ok, "rc=%r end=%r cooked=%r" % (rc, t.buf[-40:], cooked(t)))


def check6_rec_cmd():
    tools = rec_tools(REC)
    g = [x for x in tools if x[0] == "gossh"]
    want = ("\n".join(g[0][1][0]["A"]) + "\n") if g else "?"
    home = new_home("rcmd")
    p = subprocess.run(["bash", MNSH, "list", "-r", "gossh", "1"], stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                       stdin=subprocess.DEVNULL, env=env_for(home))
    got = p.stdout.decode("utf-8", "replace")
    check("6 `mnc -r gossh 1` prints exactly the A lines of entry 1", p.returncode == 0 and got == want,
          "rc=%d got=%r want=%r" % (p.returncode, got, want))


def check7_stats():
    """Usage stats: a move adds one line to MN_STATS, the next TUI shows it in 자주 검색됨."""
    stats = os.path.join(TMP, "mn_stats.log")
    open(stats, "w").close()
    want = path_items(CONF, "")[1]
    home = new_home("stats")
    env = env_for(home)
    env["MN_STATS"] = stats
    p = subprocess.run(["bash", MNSH, "list", "2"], stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                       stdin=subprocess.DEVNULL, env=env)
    lines = [l for l in read_file(stats).split("\n") if l]
    base = os.path.basename(want.rstrip("/"))
    ok = p.returncode == 0 and len(lines) == 1 and "\t" in lines[0] and lines[0].endswith(base)
    check("7 stats: `mn.sh list 2` adds one line to MN_STATS", ok, "rc=%d lines=%r" % (p.returncode, lines))
    p = subprocess.run(["bash", MNSH, "list", "-r", "gossh", "1"], stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                       stdin=subprocess.DEVNULL, env=env)
    n = len([l for l in read_file(stats).split("\n") if l])
    check("7 stats: a task command does not add a line", p.returncode == 0 and n == 1, "lines=%d" % n)
    os.environ["MN_STATS"] = stats
    try:
        t = Tui(cdfile("stats"), cols=160)
        t.wait_mark(0)
        scr = [t.text(y) for y in range(ROWS)]
        t.send(b"q")
        t.wait_exit()
    finally:
        os.environ.pop("MN_STATS", None)
    top = [l for l in scr if "자주 검색됨" in l]
    first = [l for l in scr if ("1. " + base[:5]) in l and "1건" in l and "100%" in l]
    check("7 stats: TUI (160 cols) shows 자주 검색됨 with the moved item 1건 100%", bool(top) and bool(first),
          "%r" % scr[-8:])
    os.remove(stats)
    p = subprocess.run(["bash", MNSH, "list", "2"], stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                       stdin=subprocess.DEVNULL, env=env)
    check("7 stats: missing MN_STATS file is not created and the move still works",
          p.returncode == 0 and not os.path.exists(stats), "rc=%d" % p.returncode)


def check_install():
    p = subprocess.run(["bash", os.path.join(ROOT, "test", "install_test.sh")], stdout=subprocess.PIPE,
                       stderr=subprocess.STDOUT, stdin=subprocess.DEVNULL, env=env_for(new_home("inst")))
    out = p.stdout.decode("utf-8", "replace").rstrip("\n").split("\n")
    fails = [l for l in out if l.startswith("FAIL")]
    check("+ install_test.sh (install, reinstall, uninstall in a temp folder)", p.returncode == 0,
          "; ".join(fails[:5]) or out[-1])
    info(out[-1])


def main():
    for f in (BIN, MNSH, CONF, REC):
        if not os.path.exists(f):
            print("missing: %s  (run `bash /tmp/test.sh auto`, it makes the demo files first)" % f)
            return 2
    try:
        check1_parity()
        check2_move()
        check3_keyboard()
        check4_mouse()
        check5_restore()
        check6_rec_cmd()
        check7_stats()
        check_install()
    finally:
        shutil.rmtree(TMP, ignore_errors=True)
    fails = results.count(False)
    print("integ: %d PASS, %d FAIL" % (results.count(True), fails))
    return 1 if fails else 0


if __name__ == "__main__":
    sys.exit(main())
