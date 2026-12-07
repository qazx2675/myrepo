# -*- coding: utf-8 -*-
# test_tui.py 가 쓰는 시험용 터미널: 실제 PTY 에서 명령을 실행하고, 출력으로 화면을 그려 글자로 비교한다.
# Python 3.6 표준 라이브러리만 쓴다.
import codecs, fcntl, os, pty, re, select, signal, struct, termios, time, unicodedata

SEQ = re.compile(r'\x1b\[([?0-9;]*)([A-Za-z~])')

def cw(ch):
    if unicodedata.combining(ch):
        return 0
    return 2 if unicodedata.east_asian_width(ch) in 'WF' else 1

class Term(object):
    def __init__(self, argv, env=None, rows=24, cols=80, cwd=None):
        self.rows, self.cols = rows, cols
        self.raw = b''          # 터미널로 나온 모든 바이트
        self.dec = codecs.getincrementaldecoder('utf-8')()
        self.pending = u''
        self.alt = self.paste = False
        self.overflow = []      # 화면 폭을 넘긴 줄
        self.status = None
        self.cursor = (1, 1)
        self.cursor_shown = True
        self.clear()
        e = dict(os.environ)
        e.pop('NO_COLOR', None)
        e.update({'TERM': 'xterm-256color', 'LANG': 'en_US.UTF-8'})
        e.update(env or {})
        # 창 크기를 먼저 정하고 명령을 실행한다.
        r, w = os.pipe()
        self.pid, self.fd = pty.fork()
        if self.pid == 0:
            try:
                os.close(w)
                os.read(r, 1)
                os.close(r)
                if cwd:
                    os.chdir(cwd)
                os.execvpe(argv[0], argv, e)
            finally:
                os._exit(127)
        os.close(r)
        self.resize(rows, cols, notify=False)
        os.write(w, b'x')
        os.close(w)

    def resize(self, rows, cols, notify=True):
        self.rows, self.cols = rows, cols
        fcntl.ioctl(self.fd, termios.TIOCSWINSZ, struct.pack('HHHH', rows, cols, 0, 0))
        if notify:
            self.clear()

    def clear(self):
        self.cells = {}
        self.row, self.col = 1, 1

    def put(self, text):
        self.pending += text
        while self.pending:
            c = self.pending[0]
            if c == u'\x1b':
                m = SEQ.match(self.pending)
                if not m:
                    if len(self.pending) < 32 and not re.match(r'\x1b[^\[]', self.pending):
                        return
                    self.pending = self.pending[2:]
                    continue
                self.pending = self.pending[m.end():]
                self.seq(m.group(1), m.group(2))
                continue
            self.pending = self.pending[1:]
            if c == u'\r':
                self.col = 1
            elif c == u'\n':
                self.row += 1
            elif c >= u' ':
                w = cw(c)
                if self.col + w - 1 > self.cols:
                    self.overflow.append((self.row, self.line(self.row)))
                self.cells[(self.row, self.col)] = c
                if w == 2:
                    self.cells[(self.row, self.col + 1)] = u''
                self.col += w

    def seq(self, arg, cmd):
        if cmd == 'H':
            p = [int(x or 1) for x in arg.split(';')] if arg else [1, 1]
            self.row, self.col = p[0], (p + [1])[1]
        elif cmd == 'J':
            self.cells = {}
        elif cmd == 'K':
            # 0(기본): 커서부터 줄 끝까지, 1: 줄 처음부터 커서까지, 2: 줄 전체
            lo, hi = {'1': (1, self.col), '2': (1, 1 << 30)}.get(arg, (self.col, 1 << 30))
            for k in [k for k in self.cells if k[0] == self.row and lo <= k[1] <= hi]:
                del self.cells[k]
        elif cmd in 'hl':
            on = cmd == 'h'
            if arg == '?1049':
                self.alt = on
            elif arg == '?2004':
                self.paste = on
            elif arg == '?25':
                self.cursor_shown = on

    def line(self, r):
        out, c = u'', 1
        last = max([k[1] for k in self.cells if k[0] == r] or [0])
        while c <= last:
            out += self.cells.get((r, c), u' ')
            c += 1
        return out.rstrip()

    def text(self):
        return u'\n'.join(self.line(r) for r in range(1, self.rows + 1))

    def pump(self, t=0.05):
        # t 초 동안 나온 출력을 읽는다. 명령이 끝났으면 False.
        end = time.time() + t
        while True:
            left = end - time.time()
            if left <= 0:
                return True
            if select.select([self.fd], [], [], left)[0]:
                try:
                    b = os.read(self.fd, 65536)
                except OSError:
                    b = b''
                if not b:
                    return False
                self.raw += b
                self.put(self.dec.decode(b))

    def wait(self, want, timeout=8.0, gone=False):
        # 화면에 want 가 나올 때까지(gone 이면 사라질 때까지) 기다린다.
        end = time.time() + timeout
        while time.time() < end:
            if (want in self.text()) != gone:
                return
            if not self.pump(0.02):
                break
        if (want in self.text()) != gone:
            return
        raise AssertionError(u'화면에서 기다린 내용이 %s: %r\n%s' % (u'남아 있음' if gone else u'없음', want, self.text()))

    def send(self, s):
        os.write(self.fd, s.encode('utf-8') if not isinstance(s, bytes) else s)

    def finish(self, timeout=10.0):
        # 명령이 끝날 때까지 기다리고 종료 코드(신호면 -번호)를 돌려준다.
        end = time.time() + timeout
        while self.status is None and time.time() < end:
            self.pump(0.02)
            pid, st = os.waitpid(self.pid, os.WNOHANG)
            if pid:
                self.status = os.WEXITSTATUS(st) if os.WIFEXITED(st) else -os.WTERMSIG(st)
        if self.status is None:
            self.kill()
            raise AssertionError(u'명령이 끝나지 않음\n' + self.text())
        self.pump(0.05)
        os.close(self.fd)
        self.fd = -1
        return self.status

    def kill(self):
        try:
            os.killpg(self.pid, signal.SIGKILL)
        except OSError:
            pass
        try:
            os.waitpid(self.pid, 0)
        except OSError:
            pass
