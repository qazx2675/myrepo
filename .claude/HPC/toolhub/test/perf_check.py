#!/usr/bin/env python3
# perf_check.py - plan 12 performance test 1..7 against the plan 9 targets (python 3.6, stdlib only).
#
# usage: python3 test/perf_check.py                  local run on the target host (PASS/FAIL per target)
#        python3 test/perf_check.py --ssh root@HOST   steps 2..4 through `ssh -tt HOST` (numbers only)
#
# Data: <root>/big/dir.conf (1000 items) + recommend.conf (50 tools x 20 tasks), made by test/gen_big.sh.
# Terminal: a pty of 120x50, MN_FRAME_MARK=1. The TUI writes ESC]9999;<n>BEL after every processed input
# batch, so the latency of one input = time from just before os.write() of the input to the os.read()
# that returns its marker. The reader blocks in select() (no sleep, no spin), and markers are found only
# in the newly read bytes.
#
#   0  harness overhead: the same pty round trip with `cat` in raw mode (no TUI)
#   1  start to the first marker (through `bash mn.sh tui`, and the binary alone)
#   2  300 single inputs, 30 ms apart (keys, search typing, tabs, number entry, clicks, wheel, one resize)
#   3  burst: 200 keys and wheel steps in 1 s
#   4  bytes per down-arrow inside the window and per down-arrow that scrolls the list
#   5  idle 10 s: bytes written and CPU time (/proc/<pid>/stat)
#   7  lone Esc key to its marker (25 ms Esc wait included)
#   8  한글 typing (F2, 두벌식 keys 30 ms apart) in the list search and in the 추천작업 question search
#   +  Go benchmark of one full frame of 1000 rows (test binary built on .58, run here)
import math
import os
import pty
import re
import select
import signal
import struct
import subprocess
import sys
import time

import fcntl
import termios
import tty

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
REMOTE_ROOT = "/tmp/toolhub_demo"
COLS, ROWS = 120, 50
MARK_RE = re.compile(rb"\x1b\]9999;(\d+)\x07")
LINE_MOVE_RE = re.compile(rb"\x1b\[\d+;1H")
now = time.perf_counter

DOWN, UP, RIGHT, LEFT = b"\x1b[B", b"\x1b[A", b"\x1b[C", b"\x1b[D"
PGDN, PGUP, HOME_K, END_K = b"\x1b[6~", b"\x1b[5~", b"\x1b[H", b"\x1b[F"
BS, TAB, ENTER, ESC = b"\x7f", b"\t", b"\r", b"\x1b"

TARGET = {  # plan section 9, in ms or bytes
    "start": 100.0, "p95": 16.0, "max": 50.0, "esc": 50.0, "burst": 50.0, "han_p95": 5.0, "han_max": 16.0,
    "move": 2048, "scroll": 6144, "idle_bytes": 0, "idle_cpu": 1.0, "bench": 1.0,
}

results = []
REMOTE = None  # "user@host" in --ssh mode


def verdict(name, ok, number):
    if REMOTE:
        print("INFO  %s: %s" % (name, number))
        return
    results.append(bool(ok))
    print("%s  %s: %s" % ("PASS" if ok else "FAIL", name, number))
    sys.stdout.flush()


def info(text):
    print("      " + text)
    sys.stdout.flush()


def pct(vals, p):
    s = sorted(vals)
    return s[max(0, int(math.ceil(p / 100.0 * len(s))) - 1)]


def ms(x):
    return "%.1f ms" % (x * 1000.0)


def stats(vals):
    return "p50 %s, p95 %s, max %s (n=%d)" % (ms(pct(vals, 50)), ms(pct(vals, 95)), ms(max(vals)), len(vals))


# ---------------------------------------------------------------- pty process

class Proc(object):
    def __init__(self, argv, env=None, cols=COLS, rows=ROWS, raw_child=False):
        e = dict(os.environ)
        e.update(env or {})
        e["TERM"] = "xterm-256color"
        e.pop("NO_COLOR", None)
        self.t_spawn = now()
        pid, fd = pty.fork()
        if pid == 0:
            try:
                fcntl.ioctl(0, termios.TIOCSWINSZ, struct.pack("HHHH", rows, cols, 0, 0))
                if raw_child:
                    tty.setraw(0)
                os.execvpe(argv[0], argv, e)
            finally:
                os._exit(127)
        self.pid, self.fd = pid, fd
        self.total = 0        # bytes read
        self.marks = 0        # markers seen
        self.mark_bytes = 0   # bytes of the markers
        self.mark_t = []      # arrival time of every marker
        self.carry = b""
        self.eof = False
        self.last = b""       # the bytes of the last read
        self.rec = None       # list: every read is also appended here (frame capture)

    def pump(self, timeout):
        """One select + read. Returns True if bytes came."""
        if self.eof:
            return False
        r, _, _ = select.select([self.fd], [], [], timeout)
        if not r:
            return False
        try:
            data = os.read(self.fd, 262144)
        except OSError:
            data = b""
        t = now()
        if not data:
            self.eof = True
            return False
        self.total += len(data)
        self.last = data
        if self.rec is not None:
            self.rec.append(data)
        scan = self.carry + data
        end = 0
        for m in MARK_RE.finditer(scan):
            self.marks += 1
            self.mark_bytes += m.end() - m.start()
            self.mark_t.append(t)
            end = m.end()
        self.carry = scan[end:][-24:]
        return True

    def drain(self):
        while self.pump(0):
            pass

    def wait_marks(self, n, timeout=2.0):
        """Block until at least n markers came. Returns the arrival time of marker n, or None."""
        end = now() + timeout
        while self.marks < n:
            left = end - now()
            if left <= 0 or self.eof:
                return None
            self.pump(left)
        return self.mark_t[n - 1]

    def pump_until(self, t_end):
        while True:
            left = t_end - now()
            if left <= 0:
                return
            self.pump(left)

    def alive(self):
        pid, _ = os.waitpid(self.pid, os.WNOHANG)
        return pid == 0

    def stop(self):
        try:
            os.kill(self.pid, signal.SIGTERM)
        except OSError:
            pass
        end = now() + 3
        while now() < end:
            self.pump(0.05)
            pid, _ = os.waitpid(self.pid, os.WNOHANG)
            if pid:
                break
        else:
            os.kill(self.pid, signal.SIGKILL)
            os.waitpid(self.pid, 0)
        os.close(self.fd)

    def cpu_ticks(self):
        with open("/proc/%d/stat" % self.pid) as f:
            st = f.read()
        fields = st[st.rfind(")") + 2:].split()
        return int(fields[11]) + int(fields[12])  # utime + stime (fields 14, 15)


def tui_argv(remote=False):
    root = REMOTE_ROOT if remote else ROOT
    args = [root + "/toolhub_os8", "--conf", root + "/big/dir.conf", "--rec", root + "/big/recommend.conf",
            "--cd-file", root + "/home/.mn_cd", "--mode", "tui"]
    if remote:
        return ["ssh", "-tt", "-o", "BatchMode=yes", REMOTE, "env", "MN_FRAME_MARK=1"] + args
    return args


def start_tui():
    p = Proc(tui_argv(REMOTE is not None), {"MN_FRAME_MARK": "1"})
    if p.wait_marks(1, 15.0 if REMOTE else 3.0) is None:
        raise SystemExit("FAIL  TUI did not draw a first frame")
    p.drain()
    return p


def timed(p, data):
    """Send one input, wait for its marker.
    Returns (latency s or None, bytes of the frame without the marker, the frame bytes)."""
    p.drain()
    m0, b0, mb0 = p.marks, p.total, p.mark_bytes
    p.rec = []
    t0 = now()
    os.write(p.fd, data)
    t1 = p.wait_marks(m0 + 1)
    frame, p.rec = b"".join(p.rec), None
    if t1 is None:
        return None, 0, frame
    return t1 - t0, (p.total - b0) - (p.mark_bytes - mb0), frame


# ---------------------------------------------------------------- 0 baseline

def step0_baseline():
    p = Proc(["cat"], raw_child=True)
    time.sleep(0.2)
    p.drain()
    lat = []
    for i in range(100):
        t0 = now()
        os.write(p.fd, b"x")
        got = 0
        while got < 1:
            if not p.pump(2.0):
                break
            got += len(p.last)
        lat.append(now() - t0)
        time.sleep(0.01)
    p.stop()
    print("INFO  0 harness overhead (pty round trip through `cat` in raw mode, no TUI): %s" % stats(lat))
    return lat


# ---------------------------------------------------------------- 1 start

def step1_start():
    env = {"MN_FRAME_MARK": "1", "MN_CONF": ROOT + "/big/dir.conf", "HOME": ROOT + "/home"}
    res = {}
    for label, argv in (("bash mn.sh tui", ["bash", ROOT + "/mn.sh", "tui"]), ("binary alone", tui_argv())):
        vals = []
        for i in range(5):
            p = Proc(argv, env)
            t = p.wait_marks(1, 3.0)
            vals.append((t - p.t_spawn) if t else 9.9)
            os.write(p.fd, b"q")
            p.stop()
        res[label] = vals
    v = res["bash mn.sh tui"]
    verdict("1 start to first frame (bash mn.sh tui, 5 runs, max) <= 100 ms", max(v) <= TARGET["start"] / 1000,
            "max %s (runs: %s)" % (ms(max(v)), ", ".join("%.1f" % (x * 1000) for x in v)))
    info("binary alone: %s" % ", ".join("%.1f ms" % (x * 1000) for x in res["binary alone"]))


# ---------------------------------------------------------------- 2 single inputs

def click(x0, y0):
    return b"\x1b[<0;%d;%dM\x1b[<0;%d;%dm" % (x0 + 1, y0 + 1, x0 + 1, y0 + 1)


def wheel(down, x0=40, y0=20):
    return b"\x1b[<%d;%d;%dM" % (65 if down else 64, x0 + 1, y0 + 1)


def u(s):
    return s.encode("utf-8")


# Every block starts and ends on the tool list with no filter, no search and no typed number.
# Inputs that would stop the TUI are never sent: Enter on a list row, an in-range number + Enter,
# a click on the selected row (or a second click on the same row within 400 ms), q without a filter.
BLOCKS = [
    ("nav", [DOWN] * 8 + [PGDN] + [DOWN] * 3 + [UP] * 2 + [PGDN, PGUP, b"j", b"k", END_K, UP, UP, HOME_K]),
    ("search", [b"/", u("도"), u("구"), BS, u("구"), b" ", u("관"), u("리"), BS, BS, BS, u("설"), u("치"),
                ENTER, b"q"]),
    ("tabs", [TAB, RIGHT, RIGHT, RIGHT, RIGHT, LEFT, LEFT, DOWN, DOWN, DOWN, UP,
              wheel(True, 30, 8), wheel(False, 30, 8), RIGHT, TAB]),
    ("number", [b"1", b"2", b"3", BS, BS, b"9", b"9", b"9", b"9", b"9", ENTER, b"7", b"7", b"7", b"7", ENTER]),
    ("nav", [HOME_K] + [click(30, y) for y in (6, 10, 14, 18, 22, 26, 30, 34, 38, 41)]
     + [wheel(True)] * 5 + [wheel(False)] * 3
     + [click(17, 0)] + [click(1 + 14 * i + 3, 2) for i in (1, 2, 3, 4, 5)]
     + [HOME_K, click(20, 6), click(20, 8), click(20, 10), wheel(True, 20, 8), wheel(False, 20, 8), click(5, 0)]),
    ("search", [b"/", b"t", b"o", b"o", b"l", b"_", b"0", b"2", BS, ENTER, b"q"]),
]
RESIZE_AT = 200
RESIZE_TO = (48, 116)  # rows, cols


def plan_inputs(n):
    seq = []
    while len(seq) < n:
        for cat, keys in BLOCKS:
            for k in keys:
                if len(seq) == RESIZE_AT:
                    seq.append(("resize", None))
                seq.append((cat if not k.startswith(b"\x1b[<") else ("wheel" if b"[<6" in k else "click"), k))
    return seq[:n]


def step2_inputs():
    p = start_tui()
    seq = plan_inputs(300)
    lat, by_cat, missing = [], {}, []
    stray, after = 0, p.marks  # stray: markers that came after an input's own marker (not caused by a new input)
    t_start = now() + 0.05
    for i, (cat, data) in enumerate(seq):
        p.pump_until(t_start + i * 0.030)
        p.drain()
        stray += p.marks - after
        m0 = p.marks
        if cat == "resize":
            t0 = now()
            fcntl.ioctl(p.fd, termios.TIOCSWINSZ, struct.pack("HHHH", RESIZE_TO[0], RESIZE_TO[1], 0, 0))
        else:
            t0 = now()
            os.write(p.fd, data)
        t1 = p.wait_marks(m0 + 1)
        if t1 is None:
            missing.append((i, cat, data))
            if p.eof or not p.alive():
                break
            continue
        after = m0 + 1
        lat.append(t1 - t0)
        by_cat.setdefault(cat, []).append(t1 - t0)
    alive = not p.eof and p.alive()
    p.stop()
    verdict("2 every one of %d inputs got its frame marker, TUI still running" % len(seq),
            not missing and alive and len(lat) == len(seq),
            "%d markers, %d missing%s" % (len(lat), len(missing), (" first: %r" % (missing[0],)) if missing else ""))
    if not lat:
        return
    verdict("2 key/click to frame done, p95 <= 16 ms", pct(lat, 95) <= TARGET["p95"] / 1000, stats(lat))
    verdict("2 key/click to frame done, max <= 50 ms", max(lat) <= TARGET["max"] / 1000, "max %s" % ms(max(lat)))
    for cat in sorted(by_cat):
        info("%-7s %s" % (cat, stats(by_cat[cat])))
    info("extra markers between inputs (a split read of one input gives two batches): %d" % stray)


# ---------------------------------------------------------------- 3 burst

def step3_burst():
    p = start_tui()
    keys = []
    pat = [DOWN, DOWN, b"j", wheel(True), DOWN, UP, b"k", wheel(False), DOWN, PGDN]
    for i in range(200):
        keys.append(pat[i % len(pat)])
    m0 = p.marks
    t_start = now() + 0.02
    t_last = 0.0
    for i, k in enumerate(keys):
        p.pump_until(t_start + i * 0.005)
        t_last = now()
        os.write(p.fd, k)
    t_spread = t_last - t_start
    # read until the TUI is quiet for 0.5 s
    while p.pump(0.5):
        pass
    frames = p.marks - m0
    last = p.mark_t[-1] if frames else None
    alive = not p.eof and p.alive()
    p.stop()
    d = (last - t_last) if last else 9.9
    verdict("3 burst 200 inputs in %.2f s: last frame <= 50 ms after the last input" % t_spread,
            frames > 0 and alive and d <= TARGET["burst"] / 1000,
            "%s after the last input, %d frames for 200 inputs" % (ms(d), frames))


# ---------------------------------------------------------------- 4 bytes per down

def step4_bytes():
    p = start_tui()
    timed(p, HOME_K)
    inside, scroll = [], []
    for i in range(1200):  # walk the whole list (1000 items + section headers) from Home to the last row
        lat, n, frame = timed(p, DOWN)
        if lat is None or n == 0:  # n == 0: down on the last row changes nothing
            break
        nlines = len(LINE_MOVE_RE.findall(frame))
        (scroll if nlines > 12 else inside).append(n)
    p.stop()
    if inside:
        verdict("4 bytes for one down-arrow inside the window <= 2 KB", max(inside) <= TARGET["move"],
                "max %d B, avg %d B (n=%d)" % (max(inside), sum(inside) // len(inside), len(inside)))
    else:
        verdict("4 bytes for one down-arrow inside the window <= 2 KB", False, "no sample")
    if scroll:
        verdict("4 bytes for one down-arrow that scrolls (120x50) <= 6 KB", max(scroll) <= TARGET["scroll"],
                "max %d B, avg %d B (n=%d)" % (max(scroll), sum(scroll) // len(scroll), len(scroll)))
    else:
        verdict("4 bytes for one down-arrow that scrolls (120x50) <= 6 KB", False, "no sample")
    info("marker bytes (test only, ESC]9999;n BEL) are not counted")


# ---------------------------------------------------------------- 5 idle

def step5_idle():
    p = start_tui()
    timed(p, DOWN)
    time.sleep(0.2)
    p.drain()
    b0, c0, t0 = p.total, p.cpu_ticks(), now()
    p.pump_until(t0 + 10.0)
    b1, c1, t1 = p.total, p.cpu_ticks(), now()
    p.stop()
    hz = os.sysconf("SC_CLK_TCK")
    cpu = (c1 - c0) / float(hz) / (t1 - t0) * 100.0
    verdict("5 idle 10 s: 0 bytes written", b1 - b0 == TARGET["idle_bytes"], "%d bytes" % (b1 - b0))
    verdict("5 idle 10 s: CPU <= 1 %", cpu <= TARGET["idle_cpu"],
            "%.2f %% (%d ticks of 1/%d s in %.1f s)" % (cpu, c1 - c0, hz, t1 - t0))


# ---------------------------------------------------------------- 7 Esc

def step7_esc():
    p = start_tui()
    lat = []
    for i in range(10):
        if i % 2 == 0:
            timed(p, TAB)          # 추천작업 tab; Esc goes back to the list
        else:
            timed(p, b"/")         # search; Esc clears it
            timed(p, b"a")
        time.sleep(0.05)
        t, _, _ = timed(p, ESC)
        lat.append(t if t is not None else 9.9)
        time.sleep(0.05)
    alive = not p.eof and p.alive()
    p.stop()
    verdict("7 lone Esc to frame done (25 ms wait included) <= 50 ms", alive and max(lat) <= TARGET["esc"] / 1000,
            stats(lat))


# ---------------------------------------------------------------- 8 한글 typing

F2 = b"\x1bOQ"
HAN_KEYS = b"tjfwjdvkdlf rmfnqquf ghkrdls"  # 설정파일 그룹별 확인: composing, final moves, Backspace below


def han_typing(p, lat):
    timed(p, F2)
    for i, c in enumerate(HAN_KEYS * 2):
        t, _, _ = timed(p, bytes([c]))
        lat.append(t if t is not None else 9.9)
        time.sleep(0.03)
        if i % 9 == 8:
            t, _, _ = timed(p, BS)
            lat.append(t if t is not None else 9.9)
            time.sleep(0.03)


def step8_hangul():
    p = start_tui()
    lat_list, lat_q = [], []
    timed(p, b"/")
    han_typing(p, lat_list)
    timed(p, ESC)
    time.sleep(0.05)
    timed(p, TAB)
    timed(p, b"/")
    han_typing(p, lat_q)
    alive = not p.eof and p.alive()
    p.stop()
    for name, lat in (("list search", lat_list), ("추천작업 question search", lat_q)):
        verdict("8 한글 key to frame done (%s), p95 <= 5 ms" % name,
                alive and pct(lat, 95) <= TARGET["han_p95"] / 1000, stats(lat))
        verdict("8 한글 key to frame done (%s), max <= 16 ms" % name,
                alive and max(lat) <= TARGET["han_max"] / 1000, "max %s" % ms(max(lat)))


# ---------------------------------------------------------------- Go benchmark

def step_bench():
    tb = os.path.join(ROOT, "test", "toolhub_bench.test")
    if not os.access(tb, os.X_OK):
        verdict("Go benchmark: one full frame of 1000 rows <= 1 ms", False, "no %s" % tb)
        return
    p = subprocess.run([tb, "-test.run", "^$", "-test.bench", "FullFrame1000", "-test.benchmem", "-test.count", "3"],
                       stdout=subprocess.PIPE, stderr=subprocess.STDOUT, cwd=ROOT)
    out = p.stdout.decode("utf-8", "replace")
    ns = [float(m) for m in re.findall(r"^BenchmarkFullFrame1000\S*\s+\d+\s+([\d.]+) ns/op", out, re.M)]
    if not ns:
        verdict("Go benchmark: one full frame of 1000 rows <= 1 ms", False, out[-300:])
        return
    verdict("Go benchmark (test binary from .58, run here): one full frame of 1000 rows <= 1 ms",
            max(ns) <= TARGET["bench"] * 1e6, "max %.3f ms/op (runs: %s)" % (max(ns) / 1e6,
                                                                        ", ".join("%.3f" % (x / 1e6) for x in ns)))


def main():
    global REMOTE
    if len(sys.argv) >= 3 and sys.argv[1] == "--ssh":
        REMOTE = sys.argv[2]
    if not REMOTE:
        for f in ("toolhub_os8", "mn.sh", "big/dir.conf", "big/recommend.conf"):
            if not os.path.exists(os.path.join(ROOT, f)):
                print("missing: %s/%s  (run `bash /tmp/test.sh auto`)" % (ROOT, f))
                return 2
        os.makedirs(os.path.join(ROOT, "home"), exist_ok=True)
    print("perf: %s, %dx%d, 1000 items / 50 tools x 20 tasks, MN_FRAME_MARK=1, cpus=%d"
          % ("ssh -tt " + REMOTE if REMOTE else "local pty", COLS, ROWS, os.cpu_count() or 0))
    step0_baseline()
    if not REMOTE:
        step1_start()
    step2_inputs()
    step3_burst()
    step4_bytes()
    if not REMOTE:
        step5_idle()
        step7_esc()
        step8_hangul()
        step_bench()
    if REMOTE:
        return 0
    fails = results.count(False)
    print("perf: %d PASS, %d FAIL" % (results.count(True), fails))
    return 1 if fails else 0


if __name__ == "__main__":
    sys.exit(main())
