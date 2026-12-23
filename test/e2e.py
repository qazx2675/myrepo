#!/usr/bin/env python3
"""End-to-end test of cmdpick: drives the real binary in a pseudo terminal under tcsh.

Usage: python3 test/e2e.py BINARY [GOSH_BINARY]
Needs Linux, python3, tcsh and the pyte module (pip install pyte). With GOSH_BINARY, the same flow runs
inside gosh, where the picked command goes to gosh's line editor instead of TIOCSTI.
Checks: drag -> candidates -> Enter puts the command on the command line (not run) -> Enter runs it;
Ctrl+drag of a name and a number without its unit;
an empty command + paste -> drag + Ctrl+drag -> Enter puts " | filter" with the cursor in front.
"""
import fcntl
import os
import pty
import select
import struct
import sys
import tempfile
import termios
import time

try:
    import pyte
except ImportError:
    print("SKIP: pyte is not installed")
    sys.exit(0)

R, C = 30, 110
BIN = os.path.abspath(sys.argv[1])
GOSH = os.path.abspath(sys.argv[2]) if len(sys.argv) > 2 else ""
WORK = tempfile.mkdtemp(prefix="cmdpick-e2e-")
with open(os.path.join(WORK, "df.txt"), "w") as f:
    f.write("Filesystem     Use% Mounted on\ndevtmpfs        0% /dev\ntmpfs           0% /dev/shm\n"
            "/dev/sda3      14% /\n/dev/sda1      25% /boot\n")
with open(os.path.join(WORK, "app.log"), "w") as f:
    f.write("12-20 10:01 node01 disk /data 91% warn\n12-20 10:02 node02 disk /data 45% ok\n")
with open(os.path.join(WORK, "disk.txt"), "w") as f:
    f.write("Filesystem             Size  Used Avail Use% Mounted on\ndevtmpfs                32G     0   32G   0% /dev\n"
            "/dev/mapper/rhel-root   70G   53G   18G  75% /\n/dev/mapper/rhel-data  1.8T  1.8T     0 100% /data\n")
os.makedirs(os.path.join(WORK, "bin"))
os.symlink(BIN, os.path.join(WORK, "bin", "cmdpick"))


class T:
    def __init__(self, argv, env):
        self.pid, self.fd = pty.fork()
        if self.pid == 0:
            os.chdir(WORK)
            os.environ.clear()
            os.environ.update(env)
            os.execvp(argv[0], argv)
        fcntl.ioctl(self.fd, termios.TIOCSWINSZ, struct.pack("HHHH", R, C, 0, 0))
        self.scr = pyte.Screen(C, R)
        self.st = pyte.ByteStream(self.scr)

    def pump(self, t):
        end = time.time() + t
        while time.time() < end:
            r, _, _ = select.select([self.fd], [], [], 0.05)
            if r:
                try:
                    self.st.feed(os.read(self.fd, 65536))
                except OSError:
                    return

    def send(self, x, t=0.4):
        os.write(self.fd, x.encode())
        self.pump(t)

    def find(self, word):
        for y, l in enumerate(self.scr.display):
            x = l.find(word)
            if x >= 0:
                return x, y
        raise AssertionError("not on screen: %r\n%s" % (word, "\n".join(self.scr.display)))

    def drag(self, x0, y0, x1, y1, ctrl=False):
        b = 16 if ctrl else 0
        self.send("\x1b[<%d;%d;%dM" % (b, x0 + 1, y0 + 1), 0.1)
        self.send("\x1b[<%d;%d;%dM" % (b + 32, x1 + 1, y1 + 1), 0.1)
        self.send("\x1b[<%d;%d;%dm" % (b, x1 + 1, y1 + 1), 1.5)

    def line(self):
        return self.scr.display[self.scr.cursor.y].rstrip(), self.scr.cursor.x

    def has_run(self, want):
        lines = [l.rstrip() for l in self.scr.display]
        for i in range(len(lines) - len(want) + 1):
            if lines[i:i + len(want)] == want:
                return True
        raise AssertionError("no %r on screen:\n%s" % (want, "\n".join(lines)))


def flow(t, prompt):
    t.send("cmdpick 'cat df.txt'\r", 2.0)
    a, b = t.find("14%"), t.find("25%")
    t.drag(a[0], a[1] - 2, a[0] + 2, b[1])
    t.find("후보")
    t.send("\r", 1.5)
    line, _ = t.line()
    assert line.endswith(prompt + "cat df.txt | awk 'NR>1{print $2}'"), line
    assert line.count("awk") == 1, "printed twice: " + line
    t.send("\r", 1.5)
    t.has_run(["0%", "0%", "14%", "25%", prompt.rstrip()])
    # v0.3.1: R puts the whole command as one single-quoted word, for gossh·pdsh (cursor in front)
    t.send("clear\r", 0.5)
    t.send("cmdpick 'cat df.txt'\r", 2.0)
    a, b = t.find("14%"), t.find("25%")
    t.drag(a[0], a[1] - 2, a[0] + 2, b[1])
    t.find("R:gossh")
    t.send("r", 1.5)
    line, x = t.line()
    # v0.3.2: no quotes inside the word, so a gossh that cuts the outer quotes still gets the command
    want = r" 'cat df.txt | awk NR\>1\{print\ \$2\}'"
    assert line.endswith(prompt + want), line
    assert x == len(prompt), "cursor %d, want %d (front)" % (x, len(prompt))
    t.send("tcsh -fc", 0.5)  # the remote shell reads the word again, as with gossh·pdsh
    t.send("\r", 1.5)
    t.has_run(["0%", "0%", "14%", "25%", prompt.rstrip()])
    t.send("cmdpick\r", 1.5)
    t.send("\x1b[200~12-20 10:01 node01 disk /data 91% warn\n12-20 10:02 node02 disk /data 45% ok\n"
           "12-20 10:03 node07 disk /home 97% warn\n\x1b[201~", 1.0)
    t.find("붙여넣은 글 3줄")
    a, b = t.find("node01"), t.find("node07")
    t.drag(a[0], a[1], a[0] + 5, b[1])
    c, d = t.find("91%"), t.find("97%")
    t.drag(c[0], c[1], c[0] + 2, d[1], ctrl=True)
    t.find("{print $3,$6}")
    t.send("\r", 1.5)
    line, x = t.line()
    assert line.endswith(prompt + " | awk '{print $3,$6}'"), line
    assert x == len(prompt), "cursor %d, want %d (front)" % (x, len(prompt))
    t.send("cat app.log", 0.5)
    t.send("\r", 1.5)
    t.has_run(["node01 91%", "node02 45%"])
    # v0.3.0: the partition and the number without %
    t.send("clear\r", 0.5)
    t.send("cmdpick 'cat disk.txt'\r", 2.0)
    a, b = t.find("/dev/mapper/rhel-root"), t.find("75%")
    t.drag(a[0], a[1], a[0] + 20, a[1])
    t.drag(b[0], b[1], b[0] + 1, b[1], ctrl=True)
    t.find("{sub(/%$/")
    t.send("\r", 1.5)
    line, _ = t.line()
    want = """cat disk.txt | awk 'NR>1{sub(/%$/, "", $5); print $1,$5}'"""
    assert line.endswith(prompt + want), line
    t.send("\r", 1.5)
    t.has_run(["devtmpfs 0", "/dev/mapper/rhel-root 75", "/dev/mapper/rhel-data 100"])


env = {"TERM": "xterm-256color", "LANG": "C.UTF-8", "HOME": WORK, "SHELL": "/bin/tcsh",
       "PATH": os.path.join(WORK, "bin") + ":/usr/bin:/bin"}
t = T(["tcsh", "-f"], env)
t.pump(1)
t.send("set prompt='tc> '\r", 0.5)
flow(t, "tc> ")
t.send("exit\r", 0.5)
print("PASS: tcsh (TIOCSTI)")
if GOSH:
    t = T([GOSH], env)
    t.pump(2.5)
    t.send("set prompt='gs> '\r", 1.0)
    flow(t, "gs> ")
    t.send("exit\r", 0.5)
    print("PASS: gosh (gosh_pick 파일)")
