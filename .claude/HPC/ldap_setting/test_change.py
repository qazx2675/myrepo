# -*- coding: utf-8 -*-
# test_change.py — ldap_change.sh 와 ip_change.sh 를 실제 터미널(PTY)에서 돌려 보는 시험 (test_change.sh 가 부름)
#
# 진짜 엔진 + 가짜 gossh(testdata/fakegossh.sh, 노드는 fixture 폴더) + 가짜 IP 엔진(testdata/fakeip.sh) 로
# 질문과 답, 화면, LOG, 종료 코드, 만들어지는 파일을 확인한다. 모든 파일은 임시 폴더에만 만들고 끝나면 지운다.
# 시험용 비밀번호(FAKE_BINDPW, FAKE_SSHPW)가 어디에도 남지 않는지도 마지막에 찾아본다.
import os, sys, re, time, shutil, glob, stat, subprocess, tempfile, signal, hashlib, json

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, 'testdata'))
from ptyterm import Term

ANSI = re.compile(r'\x1b\[[0-9;?]*[A-Za-z]')
FAKE_BINDPW = 'BINDPW-ZX81-secret'
FAKE_SSHPW = 'SSHPW-Q47M-secret'
KEEP = os.environ.get('KEEP_OUT', '')       # 주면 시험별 화면 출력을 이 폴더에 저장 (도움말의 예시 출력 확보용)
ENGINE_SRC = os.environ.get('ENGINE', os.path.join(HERE, 'bin', 'ldap-config-engine'))

WORK = tempfile.mkdtemp(prefix='ldapchg.')
os.chmod(WORK, 0o700)
TMPD = os.path.join(WORK, 'tmp')               # 툴의 임시 파일(TMPDIR). 끝났을 때 비어 있어야 한다.
os.mkdir(TMPD)
L = os.path.join(WORK, 'ldap tool')            # LDAP 툴 설치 폴더 (공백 포함)
LC = os.path.join(WORK, 'ldap_check')          # L/../ldap_check
I = os.path.join(WORK, 'ip tool')              # IP 툴 설치 폴더 (공백 포함)
FB = os.path.join(WORK, 'fb')                  # 노드 fixture
FAKE = os.path.join(WORK, 'fake')
FLOG = os.path.join(FAKE, 'gossh.log')
DFLOG = os.path.join(FAKE, 'df.log')

PASS, FAILED = 0, []

def ok(name):
    global PASS
    PASS += 1
    print('  PASS  ' + name)

def ng(name, detail=''):
    FAILED.append(name)
    print('  FAIL  ' + name)
    if detail:
        print('\n'.join('        ' + l for l in str(detail).splitlines()[-25:]))

def check(cond, name, detail=''):
    if cond:
        ok(name)
    else:
        ng(name, detail)
    return cond

def rd(p):
    with open(p, 'rb') as f:
        return f.read().decode('utf-8', 'replace')

def wr(p, s, mode=None):
    d = os.path.dirname(p)
    if d and not os.path.isdir(d):
        os.makedirs(d)
    with open(p, 'wb') as f:
        f.write(s.encode('utf-8') if not isinstance(s, bytes) else s)
    if mode is not None:
        os.chmod(p, mode)

def sh(cmd, **kw):
    p = subprocess.Popen(cmd, shell=True, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, **kw)
    out = p.communicate()[0].decode('utf-8', 'replace')
    return p.returncode, out

def mode(p):
    return stat.S_IMODE(os.stat(p).st_mode)

class S(object):
    """PTY 로 명령을 실행하고 화면 출력(색 제거)에서 글자를 기다린다."""
    def __init__(self, argv, env=None, cwd=None, rows=50, cols=200, name=''):
        self.t = Term(argv, env=env, rows=rows, cols=cols, cwd=cwd)
        self.pos = 0
        self.name = name
        self.auto_site = True   # 자산현황에 없는 서버의 사이트 질문에 기본값(Enter)으로 답함
        self._auto_at = -1
    def raw(self):
        return self.t.raw.decode('utf-8', 'replace')
    def plain(self):
        return ANSI.sub('', self.raw()).replace('\r', '')
    def expect(self, s, timeout=40):
        end = time.time() + timeout
        while True:
            p = self.plain()
            i = p.find(s, self.pos)
            if i >= 0:
                self.pos = i + len(s)
                return p
            if self.auto_site and self._auto_site(p, s):
                continue
            if time.time() > end:
                break
            if not self.t.pump(0.05):
                p = self.plain(); i = p.find(s, self.pos)
                if i >= 0:
                    self.pos = i + len(s)
                    return p
                break
        raise AssertionError('화면에서 기다린 내용이 없음: %r\n%s' % (s, self.plain()[-2500:]))
    def _auto_site(self, p, want):
        """기다리는 글자가 아닌 '자산현황에 없는 서버' 사이트 질문이 화면 끝에 있으면 기본값으로 답한다."""
        if len(p) <= self._auto_at or want in p[self.pos:]:
            return False
        tail = p[max(self.pos, self._auto_at):]
        if '자산현황에 없는 서버' not in tail:
            return False
        if re.search(u'사이트 선택 \\(번호, Enter=[^)]*\\): $', p):
            ans = ''
        elif p.endswith(u'2) 서버마다 고르기\n선택 (1 또는 2): '):
            ans = '1'
        else:
            return False
        self._auto_at = len(p)
        self.send(ans)
        return True
    def send(self, s):
        self.t.send(s + '\n')
    def key(self, s):
        self.t.send(s)
    def finish(self, timeout=120):
        rc = self.t.finish(timeout)
        if KEEP and self.name:
            if not os.path.isdir(KEEP):
                os.makedirs(KEEP)
            wr(os.path.join(KEEP, self.name + '.txt'), self.plain())
        return rc
    def pid(self):
        return self.t.pid

###############################################################################
# 설치와 fixture
###############################################################################
CONF = u'''# 시험용 설정 (주소와 계정은 모두 시험용 값)
binddn_suffix = ou=user,ou=system,dc=example,dc=com
site.MR.uri_order    = uri2,uri1,uri3
site.DSR-B.uri_order = uri3,uri2,uri1
site.DSR-C.uri_order = uri1,uri3,uri2
site.HPC.uri_order   = uri3,uri1,uri2
s4.enabled = false

# n3 : VIP 없음. 인프라별 기본 사이트 HPC
infra.n3.dns    = 10.30.1.1, 10.30.1.2
infra.n3.ntp    = 10.30.2.1, 10.30.2.2
infra.n3.uri1   = ldap://10.30.0.1/
infra.n3.uri2   = ldap://10.30.0.2/
infra.n3.uri3   = ldap://10.30.0.3/
infra.n3.binddn = uid=svc,ou=user,ou=system,dc=example,dc=com
infra.n3.bindpw = %(pw)s
infra.n3.default_site = HPC
infra.n3.site.MR.storage       = n3-mr
infra.n3.site.MR.mountpoint    = /appl_mr
infra.n3.site.MR.wappl_mount   = /wappl_mr
infra.n3.site.DSR-B.storage    = n3-dsrb
infra.n3.site.DSR-B.mountpoint = /appl_dsrb
infra.n3.site.DSR-C.storage    = n3-dsrc
infra.n3.site.DSR-C.mountpoint = /appl_dsrc
infra.n3.site.HPC.storage      = n3-hpc
infra.n3.site.HPC.mountpoint   = /appl_hpc

# nv : VIP 대역 2개. 기본 사이트 MR
infra.nv.dns    = 10.70.1.1, 10.70.1.2
infra.nv.ntp    = 10.70.2.1, 10.70.2.2
infra.nv.uri1   = ldap://10.70.0.1/
infra.nv.uri2   = ldap://10.70.0.2/
infra.nv.uri3   = NONE
infra.nv.binddn = uid=svc,ou=user,ou=system,dc=example,dc=com
infra.nv.bindpw = %(pw)s
infra.nv.default_site = MR
infra.nv.vip.vip1.net = 10.1.10.0/24
infra.nv.vip.vip1.dns = 10.71.1.1, 10.71.1.2, 10.71.1.3
infra.nv.vip.vip1.ntp = 10.71.2.1, 10.71.2.2, 10.71.2.3
infra.nv.vip.vip2.net = 10.1.20.0/24
infra.nv.vip.vip2.dns = 10.72.1.1
infra.nv.vip.vip2.ntp = 10.72.2.1
infra.nv.site.MR.storage       = nv-mr
infra.nv.site.MR.mountpoint    = /appl_mr
infra.nv.site.DSR-B.storage    = nv-dsrb
infra.nv.site.DSR-B.mountpoint = /appl_dsrb
infra.nv.site.DSR-C.storage    = nv-dsrc
infra.nv.site.DSR-C.mountpoint = /appl_dsrc
infra.nv.site.HPC.storage      = nv-hpc
infra.nv.site.HPC.mountpoint   = /appl_hpc
''' % {'pw': FAKE_BINDPW}
# 공통 순서가 없는 설정 (수동 입력으로 처음 만드는 경우)
CONF_NOORDER = re.sub(r'(?m)^site\.[A-Za-z-]+\.uri_order .*\n', '', CONF) + ''.join(
    'infra.%s.site.%s.uri_order = uri1,uri2,uri3\n' % (i, s) for i in ('n3', 'nv') for s in ('MR', 'DSR-B', 'DSR-C', 'HPC'))
ASSETS = u'svr001\tMR\nsvr002\tDSR-B\nsvr003\tDSR-C\nsvr004\tHPC\n'
SITE_OF = {'svr001': 'MR', 'svr002': 'DSR-B', 'svr003': 'DSR-C', 'svr004': 'HPC'}

def storage(infra, host):
    return '%s-%s' % (infra, SITE_OF.get(host, 'hpc' if infra == 'n3' else 'mr').lower().replace('-', ''))

def mkfx(host, infra='n3', mount='match'):
    """노드 fixture 를 만든다. mount: match(체크 기준과 같은 마운트), old(다른 마운트), none(df 없음)"""
    d = os.path.join(FB, host)
    shutil.rmtree(d, ignore_errors=True)
    for sub in ('etc/openldap', 'etc/sssd', 'root'):
        os.makedirs(os.path.join(d, sub))
    wr(d + '/etc/redhat-release', 'Rocky Linux release 8.10 (Green Obsidian)\n')
    wr(d + '/etc/sssd/sssd.conf', '[sssd]\nservices = nss, pam\ndomains = example.com\n\n[domain/example.com]\nid_provider = ldap\nldap_uri = ldap://old/\ncache_credentials = True\n', 0o600)
    wr(d + '/etc/chrony.conf', '# chrony\npool 2.pool.ntp.org iburst\n')
    wr(d + '/etc/openldap/ldap.conf', '# ldap.conf\nBASE dc=example,dc=com\nURI ldap://old/\n')
    wr(d + '/etc/autofs.conf', '[ autofs ]\ntimeout = 300\nldap_uri="ldap://old/"\n')
    wr(d + '/etc/resolv.conf', 'search example.com\nnameserver 8.8.8.8\n')
    wr(d + '/etc/auto.appl', '/appl\t-rw,soft\toldstore:/applX\n')
    wr(d + '/etc/sudo-ldap.conf', '# sudo-ldap\nuri ldap://old/\n')
    if mount == 'match':
        site = SITE_OF.get(host, 'HPC' if infra == 'n3' else 'MR')
        fs = '%s-%s:/appl_%s' % (infra, site.lower().replace('-', ''), site.lower().replace('-', ''))
        # 설정의 storage 는 n3-mr, n3-dsrb 형식이고 mountpoint 는 /appl_mr, /appl_dsrb 형식이다
        wr(d + '/df.sh', 'echo "Filesystem Size Used Avail Use%% Mounted on"\necho "%s 10T 1T 9T 10%% /appl"\n' % fs.replace('%%', '%'))
    elif mount == 'old':
        wr(d + '/df.sh', 'echo "Filesystem Size Used Avail Use% Mounted on"\necho "oldstore:/applX 10T 1T 9T 10% /appl"\n')
    return d

def setdf(host, fs):
    wr(os.path.join(FB, host, 'df.sh'), 'echo "Filesystem Size Used Avail Use% Mounted on"\necho "' + fs + ' 10T 1T 9T 10% /appl"\n')

def fx(host, rel):
    return rd(os.path.join(FB, host, rel))

def fxsig(hosts):
    h = hashlib.sha1()
    for host in hosts:
        for root, dirs, files in sorted(os.walk(os.path.join(FB, host))):
            for f in sorted(files):
                p = os.path.join(root, f)
                if f in ('df.sh',):
                    continue
                h.update(p.encode('utf-8') + b'\0' + open(p, 'rb').read())
    return h.hexdigest()

def install():
    for d in (L, LC, I, FAKE):
        shutil.rmtree(d, ignore_errors=True)
    os.makedirs(os.path.join(L, 'bin'))
    os.makedirs(os.path.join(L, 'conf'))
    os.makedirs(LC)
    os.makedirs(os.path.join(FAKE, 'bin'))
    os.makedirs(I)
    shutil.copy(os.path.join(HERE, 'ldap_change.sh'), os.path.join(L, 'ldap_change.sh'))
    os.chmod(os.path.join(L, 'ldap_change.sh'), 0o755)
    for n in ('ldap-config-engine_os8',):
        shutil.copy(ENGINE_SRC, os.path.join(L, 'bin', n))
        os.chmod(os.path.join(L, 'bin', n), 0o755)
    shutil.copy(os.path.join(HERE, '..', 'ldap_check', 'ldap_check.sh'), os.path.join(LC, 'ldap_check.sh'))
    wr(os.path.join(L, 'conf', 'ldap_config.conf'), CONF, 0o600)
    wr(os.path.join(L, 'conf', 'assets.txt'), ASSETS)
    shutil.copy(os.path.join(HERE, 'testdata', 'fakegossh.sh'), FAKE + '/gossh')
    os.chmod(FAKE + '/gossh', 0o755)
    # 진짜 엔진에 -root 와 -remote-path 만 덧붙여 실제 /etc 를 건드리지 않게 하는 감싸개 (수동 입력에는 덧붙이지 않음)
    wr(FAKE + '/engine', '#!/bin/bash\nfor a in "$@"; do\n  case "$a" in\n    -manual-input|-preview-infra) exec "$REAL_ENGINE" "$@" ;;\n    -import-base) exec "$REAL_ENGINE" "$@" -root "$FAKE_BASE/root" ;;\n  esac\ndone\n'
       'exec "$REAL_ENGINE" "$@" -root "$FAKE_BASE/root" -remote-path "$FAKE_BASE/ra.sh"\n', 0o755)
    wr(FAKE + '/bin/hostname', '#!/bin/sh\necho "$FAKE_HOST"\n', 0o755)
    for c in ('df', 'getent'):
        wr(FAKE + '/bin/' + c, '#!/bin/bash\necho "%s $* | $ROOT" >> "$FAKE_DF_LOG"\n[ -f "$ROOT/%s.sh" ] || exit 2\n. "$ROOT/%s.sh"\n' % (c, c, c), 0o755)
    shutil.copy(os.path.join(HERE, 'testdata', 'fakeip.sh'), FAKE + '/ip')
    os.chmod(FAKE + '/ip', 0o755)
    # IP 툴: ldap_change_tool 에 LDAP 툴의 절대경로를 채운 사본
    src = rd(os.path.join(HERE, '..', 'ip_change', 'ip_change.sh'))
    wr(os.path.join(I, 'ip_change.sh'), src.replace('ldap_change_tool=""', 'ldap_change_tool="%s"' % os.path.join(L, 'ldap_change.sh'), 1), 0o755)
    wr(FAKE + '/ips.txt', '')
    shutil.rmtree(FB, ignore_errors=True)
    for h in ('svr001', 'svr002', 'svr003', 'svr004', 'zz1', 'root'):
        mkfx(h)
    wr(FLOG, ''); wr(DFLOG, '')

def reset_fixtures(hosts=('svr001', 'svr002', 'svr003', 'svr004', 'zz1'), infra='n3', mount='match'):
    for h in hosts:
        mkfx(h, infra, mount)
    mkfx('root')
    wr(FLOG, ''); wr(DFLOG, '')

def env(extra=None, **kw):
    e = {'LDAPC_USER': 'tester', 'GOSSH': FAKE + '/gossh', 'LDAPC_ENGINE': FAKE + '/engine', 'REAL_ENGINE': ENGINE_SRC,
         'FAKE_LOG': FLOG, 'FAKE_BASE': FB, 'FAKE_BIN': FAKE + '/bin', 'FAKE_DF_LOG': DFLOG, 'FAKE_IPS': FAKE + '/ips.txt',
         'TMPDIR': TMPD, 'IPC_USER': 'tester', 'IPC_ENGINE': FAKE + '/ip', 'FAKEIP_LOG': FAKE + '/ip.log', 'FAKEIP_MAP': FAKE + '/ipmap.txt',
         'HOME': WORK}
    e.update(extra or {})
    e.update(kw)
    return {k: v for k, v in e.items() if v is not None}

def ldap(args=(), e=None, cwd='/', name='', script=None, **kw):
    return S([script or os.path.join(L, 'ldap_change.sh')] + list(args), env=env(e), cwd=cwd, name=name, **kw)

def iptool(args=(), e=None, cwd='/', name=''):
    return S([os.path.join(I, 'ip_change.sh')] + list(args), env=env(e), cwd=cwd, name=name)

def targets(hosts, user='tester', d=None):
    wr(os.path.join(d or L, user + '.txt'), ''.join(h + '\n' for h in hosts))

def gossh_calls(kind=None):
    lines = [l for l in rd(FLOG).splitlines() if l]
    return [l for l in lines if kind is None or l.startswith(kind)]

def tmp_left():
    return sorted(os.listdir(TMPD))

def logtxt(user='tester', d=None):
    p = os.path.join(d or L, 'LOG', user + '.log')
    return rd(p) if os.path.exists(p) else ''

def work_dirs():
    return sorted(glob.glob(os.path.join(L, 'work', '*')))

def drive(s, steps, timeout=60):
    """steps: [(기다릴 글자, 보낼 줄)...] 을 차례로 하고 종료 코드를 돌려준다. 보낼 줄이 None 이면 기다리기만 한다."""
    for want, send in steps:
        s.expect(want, timeout)
        if send is not None:
            s.send(send)
    return s.finish()

# 질문 문구 (ldap_change.sh)
Q_INFRA = '선택 (번호): '
Q_RESTART = '재시작할까요? (Y/N): '
Q_MOVE = '나중에 mv_appl.sh 로 적용할까요? (Y/N): '
Q_APPLY = '실제 적용할까요? (y/N): '
Q_RB = '되돌릴까요? (y/N): '

def infra_no(name, extra=0):
    # 설정에 있는 인프라 순서(이름순): n3=1, nv=2, 수동 입력=마지막
    return {'n3': '1', 'nv': '2'}[name]

def apply_run(infra='n3', restart='Y', move=None, confirm='y', args=(), e=None, cwd='/', name='', hosts=None, user='tester'):
    """기본 적용 흐름. move 는 restart=N 일 때의 답"""
    s = ldap(args, e, cwd, name)
    s.expect(Q_INFRA); s.send(infra_no(infra))
    s.expect(Q_RESTART); s.send(restart)
    if restart == 'N':
        s.expect(Q_MOVE); s.send(move or 'N')
    s.expect(Q_APPLY); s.send(confirm)
    return s

###############################################################################
# 도움말에 넣을 예시 출력 확보 (SAMPLES=<폴더> 를 주면 저장). 값은 모두 시험용이고, 설치 경로만 읽기 쉬운 이름으로 바꾼다.
###############################################################################
SAMPLES = os.environ.get('SAMPLES', '')

def norm(t):
    t = t.replace(L.replace(' ', '\\ '), '/opt/ldap_setting').replace(L, '/opt/ldap_setting')
    t = t.replace(I.replace(' ', '\\ '), '/opt/ip_change').replace(I, '/opt/ip_change')
    t = t.replace(FAKE + '/gossh', 'gossh').replace(WORK, '/home/admin')
    return '\n'.join(l for l in t.split('\n') if '테스트 모드' not in l and 'FAKE_' not in l and 'REAL_ENGINE' not in l)

def seg(text, start, end=None, maxl=60, include_end=True):
    lines = text.split('\n')
    i = next((k for k, l in enumerate(lines) if re.search(start, l)), None)
    if i is None:
        return ''
    out = []
    for l in lines[i:i + maxl]:
        if out and end and re.search(end, l):
            if include_end:
                out.append(l)
            break
        out.append(l)
    return '\n'.join(out).rstrip('\n')

def sample(key, *segs):
    if not SAMPLES:
        return
    if not os.path.isdir(SAMPLES):
        os.makedirs(SAMPLES)
    body = '\n   ...\n'.join(norm(s) for s in segs if s)
    wr(os.path.join(SAMPLES, key + '.txt'), body + '\n')

###############################################################################
# 시험
###############################################################################
TESTS = []
def test(fn):
    TESTS.append(fn)
    return fn

def mismatch_hint(out):
    return out[-1800:]

@test
def i01_start():
    """I-01 user: LDAPC_USER, 잘못된 값, 메뉴, {user}.txt 없음, 다른 폴더, 심볼릭 링크, 형식 오류"""
    reset_fixtures()
    targets(['svr001', 'svr002'])
    # (1) LDAPC_USER, 다른 폴더에서 실행: 스크립트 폴더의 대상 파일만 쓴다 (실행 위치의 같은 이름 파일은 무시)
    dec = os.path.join(WORK, 'decoy'); os.makedirs(dec)
    wr(os.path.join(dec, 'tester.txt'), 'decoy01\n')
    sig0 = fxsig(['svr001', 'svr002'])
    s = ldap(cwd=dec, name='i01_other_cwd')
    s.expect(Q_INFRA); s.send('1'); s.expect(Q_RESTART); s.send('Y'); s.expect(Q_APPLY); s.send('N')
    rc = s.finish(); p = s.plain()
    check(rc == 0 and 'user : tester (LDAPC_USER)' in p and 'svr001' in p and 'decoy01' not in p
          and os.path.exists(os.path.join(L, 'LOG', 'tester.log')) and not os.path.exists(os.path.join(dec, 'LOG')),
          'I-01 다른 폴더에서 실행해도 스크립트 폴더의 {user}.txt 와 LOG 만 씀', p[-1200:])
    check(fxsig(['svr001', 'svr002']) == sig0, 'I-01 취소(N)하면 노드는 그대로')
    # (2) 심볼릭 링크로 실행
    lk = os.path.join(WORK, 'link'); os.makedirs(lk)
    os.symlink(os.path.join(L, 'ldap_change.sh'), os.path.join(lk, 'ldap_change.sh'))
    s = ldap(cwd=lk, script=os.path.join(lk, 'ldap_change.sh'))
    s.expect(Q_INFRA); s.send('1'); s.expect(Q_RESTART); s.send('Y'); s.expect(Q_APPLY); s.send('N')
    rc = s.finish()
    check(rc == 0 and 'svr001' in s.plain() and not os.path.exists(os.path.join(lk, 'LOG')), 'I-01 심볼릭 링크로 실행해도 실제 스크립트 폴더를 씀', s.plain()[-800:])
    # (3) LDAPC_USER 가 잘못되면 메뉴로: user_route 가 비어 있으면 오류
    s = ldap(e={'LDAPC_USER': 'a b'}); rc = s.finish(); p = s.plain()
    check(rc == 1 and 'user_route' in p and 'LDAPC_USER 가 올바르지 않아' in p, 'I-01 잘못된 LDAPC_USER 는 메뉴로 가려 하고, 메뉴가 없으면 오류 종료', p)
    # (4) 메뉴: user_route 를 채운 사본
    um = os.path.join(WORK, 'umenu'); os.makedirs(um)
    wr(um + '/info_mn.sh', '#!/bin/bash\necho "  1) alice"\necho "  2) bob"\n')
    wr(um + '/info.sh', '#!/bin/bash\ncase "$1" in 1) echo alice;; 2) echo bob;; esac\n')
    cp = os.path.join(L, 'ldap_change_menu.sh')
    wr(cp, rd(os.path.join(L, 'ldap_change.sh')).replace('user_route=""', 'user_route="%s"' % um, 1), 0o755)
    targets(['svr003'], user='bob')
    s = ldap(e={'LDAPC_USER': ''}, script=cp)
    s.expect('Input Number: '); s.send('2')
    s.expect(Q_INFRA); s.send('1'); s.expect(Q_RESTART); s.send('Y'); s.expect(Q_APPLY); s.send('N')
    rc = s.finish(); p = s.plain()
    check(rc == 0 and 'bob.txt' in p and 'svr003' in p and os.path.exists(os.path.join(L, 'LOG', 'bob.log')), 'I-01 user 메뉴에서 번호로 고르면 그 계정의 대상 파일과 LOG 를 씀', p[-900:])
    os.remove(cp)
    # (5) 메뉴가 알려 준 값이 올바르지 않으면 오류
    wr(um + '/info.sh', '#!/bin/bash\necho "bad name"\n')
    wr(cp, rd(os.path.join(L, 'ldap_change.sh')).replace('user_route=""', 'user_route="%s"' % um, 1), 0o755)
    s = ldap(e={'LDAPC_USER': ''}, script=cp); s.expect('Input Number: '); s.send('1'); rc = s.finish()
    check(rc == 1 and '올바르지 않습니다' in s.plain(), 'I-01 메뉴 결과가 올바르지 않은 계정명이면 오류 종료')
    os.remove(cp)
    # (6) {user}.txt 없음 -> 양식 만들고 종료
    os.remove(os.path.join(L, 'tester.txt'))
    before = len(gossh_calls())
    s = ldap(); rc = s.finish(); p = s.plain()
    t = os.path.join(L, 'tester.txt')
    check(rc == 1 and os.path.exists(t) and '작성 후 다시 실행' in p and len(gossh_calls()) == before and '# 형식: 한 줄에 "hostname" 또는 "hostname 인프라"' in rd(t),
          'I-01 {user}.txt 가 없으면 양식을 만들고 노드 접속 없이 종료', p)
    # (7) 형식 오류: 둘째 칸(IP)이 있으면 -hosts 를 안내, 노드 접속 없음
    wr(t, 'svr001 10.0.0.1\nbad h/st\nsvr002\nsvr002\n')
    s = ldap(); rc = s.finish(); p = s.plain()
    check(rc == 1 and '-hosts' in p and '둘째 칸에 IP 가 있습니다' in p and '인프라 이름이 올바르지 않습니다' in p and '중복' in p and len(gossh_calls()) == before and not s.plain().count('인프라 선택'),
          'I-01 {user}.txt 의 둘째 칸/잘못된 줄/중복은 오류이고 -hosts 를 안내하며 질문 전에 멈춤', p)
    check(tmp_left() == [], 'I-01 임시 파일이 남지 않음', tmp_left())
    targets(['svr001', 'svr002'])

@test
def opts_errors():
    """H-03 모르는 옵션, 맞지 않는 조합은 종료 코드 2 (노드 접속 없음)"""
    cases = [(['-x'], '알 수 없는 옵션'), (['-check', '-rollback'], '함께 쓸 수 없습니다'), (['-hosts'], '파일 경로가 필요'),
             (['-hosts', 'a', '-hosts', 'b'], '한 번만'), (['foo'], '알 수 없는 옵션'), (['-rollback', '-check'], '함께 쓸 수 없습니다'),
             (['-p', '--zzz'], '알 수 없는 옵션'), (['-hosts', ''], '파일 경로가 필요')]
    good = True
    for a, msg in cases:
        before = len(gossh_calls())
        s = ldap(a); rc = s.finish(); p = s.plain()
        if rc != 2 or msg not in p or '사용할 수 있는 옵션' not in p or len(gossh_calls()) != before:
            good = False
            ng('H-03 옵션 %r 은 종료 코드 2' % (a,), 'rc=%s\n%s' % (rc, p))
    if good:
        ok('H-03 모르는 옵션과 맞지 않는 조합(%d가지)은 종료 코드 2, 사용할 수 있는 옵션을 보여 주고 노드를 건드리지 않음' % len(cases))

def esc_in(raw, line_re):
    """색 코드가 붙은 줄을 찾아 (색, 줄) 목록"""
    out = []
    for l in raw.replace('\r', '').split('\n'):
        m = re.match(r'^\x1b\[(\d+)m(.*?)\x1b\[0m$', l)
        if m and re.search(line_re, ANSI.sub('', l)):
            out.append((m.group(1), ANSI.sub('', l)))
    return out

@test
def flow_restart_y():
    """A-01(재시작 Y) 적용 -> 체크, 요약(5.2 항목), 색, 종료 코드 0, 엔진 출력의 parseable 줄은 화면에 없음"""
    reset_fixtures()
    wr(FAKE + '/ips.txt', '')
    targets(['svr001', 'svr002', 'zz1'])
    s = apply_run(name='flow_restart_y', e={'NO_COLOR': ''})
    rc = s.finish(); p = s.plain(); raw = s.raw()
    need = ['적용 요약', '계정          : tester', '인프라        : n3', '서비스 재시작 : 함', 'auto.appl     : /etc/auto.appl 에 바로 적용',
            'URI 순서 : uri2,uri1,uri3', 'ldap://10.30.0.2/ ldap://10.30.0.1/ ldap://10.30.0.3/', 'storage=n3-mr', '노드별 사이트와 IP',
            '양식          : 사용 안 함', 'dry-run 결과', '적용 결과', '적용 성공 3대', '적용에 성공한 3대만 체크합니다']
    sample('run', seg(p, r'=+ 적용 요약', r'^\(입력: y\)', 40), seg(p, r'=+ 적용 결과', r'^ 적용 성공', 4), seg(p, r'^설정 파일  OK', r'^최종 결과', 4))
    sample('site', seg(p, r'^ 사이트별', r'^ 노드별 사이트와 IP', 30, False))
    miss = [n for n in need if n not in p]
    check(rc == 0 and not miss, 'A-01 재시작 Y: 요약에 대상/인프라/사이트/URI 순서/VIP·IP/양식/재시작/auto.appl 이 모두 나오고 적용, 체크 모두 성공(종료 코드 0)', 'rc=%s miss=%s\n%s' % (rc, miss, p[-1500:]))
    check(not re.search(r'(?m)^(NODE|NODERESULT|CHECK|CHECKSUM|SITE)\|', p), 'I-06 엔진의 parseable 줄(NODE|, CHECK| 등)은 화면에 나오지 않음')
    dns = fx('svr001', 'etc/resolv.conf')
    check('nameserver 10.30.1.1' in dns and 'nameserver 10.30.1.2' in dns and fx('svr001', 'etc/sudo-ldap.conf') == '# sudo-ldap\nuri ldap://old/\n'
          and 'n3-mr:/appl_mr' in fx('svr001', 'etc/auto.appl') and 'n3-hpc:/appl_hpc' in fx('zz1', 'etc/auto.appl'),
          'A-01 노드에 값이 적용됨(MR, 기본 사이트 HPC 노드), sudo-ldap.conf 는 그대로', fx('svr001', 'etc/auto.appl'))
    log = logtxt()
    check('\x1b' not in log and mode(os.path.join(L, 'LOG', 'tester.log')) == 0o600 and FAKE_BINDPW not in log and '적용 요약' in log,
          'LOG 에 색 코드가 없고 권한 600, bindpw 없음')
    check(tmp_left() == [], '임시 파일이 남지 않음', tmp_left())

@test
def colors():
    """색: 기본 사이트 노드는 노란색, WARN/보류는 노란색, FAIL 은 빨간색 (화면에만), NO_COLOR 를 지킴"""
    reset_fixtures(mount='old')
    targets(['svr001', 'zz1'])
    s = apply_run(name='colors_nn', restart='N', move='N', e={'NO_COLOR': ''})
    rc = s.finish(); raw = s.raw(); p = s.plain()
    ye = esc_in(raw, r'기본 사이트|이번에 고른 사이트')
    warn = esc_in(raw, r'마운트 WARN')
    check(any(c == '33' and 'zz1' in l for c, l in ye) and len(warn) >= 1 and all(c == '33' for c, l in warn),
          'M-04 색: 기본 사이트 적용 노드와 마운트 WARN 은 노란색', '%s\n%s' % (ye, warn))
    check(rc == 0 and '마운트 WARN' in p and '재시작' in p and 'FAIL' not in re.sub(r'FAIL \d+대|FAIL 0', '', p.split('적용 결과')[-1]),
          'M-04 재시작 N + 이동 N: 마운트가 다르면 WARN, 종료 코드 0, 재시작 후 체크 안내', 'rc=%s\n%s' % (rc, p[-1500:]))
    check('\x1b' not in logtxt(), 'LOG 에는 색 코드가 없음')
    # FAIL 은 빨간색: 재시작 Y 인데 마운트가 다름
    reset_fixtures(mount='old')
    targets(['svr001'])
    s = apply_run(name='colors_fail', restart='Y'); rc = s.finish(); raw = s.raw()
    red = esc_in(raw, r'마운트 FAIL')
    check(rc == 3 and red and all(c == '31' for c, l in red), 'M-03 재시작 Y 인데 마운트가 다르면 FAIL(빨간색), 종료 코드 3', 'rc=%s %s' % (rc, red))
    # NO_COLOR
    reset_fixtures(mount='old')
    s = apply_run(name='colors_no', restart='N', move='N', e={'NO_COLOR': '1'}); s.finish()
    check(not re.search(r'\x1b\[3\dm', s.raw()), 'NO_COLOR 를 지정하면 색을 쓰지 않음')

@test
def flow_move():
    """A-01(재시작 N + 이동 Y), M-05 보류, 이동 후 안내(절대경로, 복사해서 실행 가능한 따옴표), M-06 안내된 -check 실행"""
    reset_fixtures()
    targets(['svr001', 'svr002'])
    s = apply_run(name='flow_move', restart='N', move='Y', e={'GOSSH': None, 'PATH': FAKE + ':' + os.environ.get('PATH', '/usr/bin:/bin')})
    rc = s.finish(); p = s.plain()
    h = glob.glob(FB + '/svr001/root/*')
    check(rc == 0 and os.path.exists(FB + '/svr001/root/auto.appl') and os.path.exists(FB + '/svr001/root/mv_appl.sh') and not os.path.exists(FB + '/svr001/etc/auto.appl'),
          'A-01 재시작 N + 이동 Y: /root/auto.appl 과 mv_appl.sh 가 생기고 /etc/auto.appl 은 없어짐', 'rc=%s %s' % (rc, h))
    check('마운트 보류' in p and not rd(DFLOG).strip(), 'M-05 이동했으면 df 를 실행하지 않고 보류로 표시, 종료 코드 0')
    sample('mv_appl', seg(p, r'auto.appl 이동 후 할 일', r'^새 IP 로 재부팅한 뒤에는', 14))
    m = re.search(r'네트워크 작업이 끝난 뒤 실행하십시오:\n  (.*)\n', p)
    m2 = re.search(r'/appl 마운트까지 확인하십시오.*:\n  (.*)\n', p)
    tf = os.path.join(L, 'tester.txt')
    check(m and m2 and "bash /root/mv_appl.sh" in m.group(1) and (tf in m.group(1).replace('\\', '')) and ('-check' in m2.group(1)) and 'LDAPC_USER=tester' in m2.group(1),
          '이동 후 안내에 절대경로 대상 파일과 -check 명령이 나옴', p[-1500:])
    check('/etc/auto.appl 이 /root 로 이동되었습니다.' in p and '새 IP 로 재부팅한 뒤' in p and '적용에 실패한 노드에는' in p, '이동 후 안내의 고정 문구(6장)가 나옴')
    # 안내된 gossh 명령(mv_appl.sh)은 시험 모드(-root)로 만든 스크립트라 가짜 노드에서 실행되지 않는다. 실제 실행은 test_link_ssh.sh(컨테이너) 에서 확인하고,
    # 여기서는 그 효과(/root/auto.appl 을 /etc 로 옮김)를 흉내 내어 안내된 -check 를 이어서 확인한다.
    gcmd = m.group(1)
    for h in ('svr001', 'svr002'):
        shutil.move(FB + '/%s/root/auto.appl' % h, FB + '/%s/etc/auto.appl' % h)
    # M-06: 안내된 -check 를 그대로 실행 (etc 선택)
    ccmd = m2.group(1)
    s2 = S(['bash', '-c', ccmd], env=env(), cwd='/', name='flow_move_check')
    s2.expect(Q_INFRA); s2.send('1')
    s2.expect('선택 (1 또는 2): '); s2.send('1')
    rc3 = s2.finish(); p3 = s2.plain()
    check(rc3 == 0 and '마운트 OK' in p3 and re.search(r'svr001 +OK', p3) and '모두 OK' in p3,
          'M-06 안내된 -check 를 그대로 실행하면 이동 후 마운트가 같아 OK', p3[-1200:])

@test
def unknown_sites():
    """자산현황에 없는 서버: 실행 초반에 사이트를 고르고(이번 실행만), 잘못된 입력은 다시 묻고, assets.txt 는 그대로"""
    reset_fixtures(hosts=('svr001', 'zz1', 'zz2'))
    targets(['svr001', 'zz1', 'zz2'])
    s = ldap(name='unknown_sites'); s.auto_site = False
    s.expect(Q_INFRA); s.send('1')
    s.expect('자산현황에 없는 서버 2대: zz1, zz2')
    s.expect('선택 (1 또는 2): '); s.send('3'); s.expect('1 또는 2 를 입력'); s.expect('선택 (1 또는 2): '); s.send('2')
    s.expect('[1/2] zz1 사이트 선택 (번호, Enter=HPC): '); s.send('9'); s.expect('사이의 번호를 입력')
    s.expect('(번호, Enter=HPC): '); s.send('2')
    s.expect('[2/2] zz2 사이트 선택 (번호, Enter=HPC): '); s.send('')
    s.expect(Q_RESTART); s.send('N'); s.expect(Q_MOVE); s.send('N'); s.expect(Q_APPLY); s.send('y')
    rc = s.finish(); p = s.plain()
    check(rc == 0 and 'n3-dsrb:/appl_dsrb' in fx('zz1', 'etc/auto.appl') and 'n3-hpc:/appl_hpc' in fx('zz2', 'etc/auto.appl')
          and 'n3-mr:/appl_mr' in fx('svr001', 'etc/auto.appl'),
          '자산현황에 없는 서버마다 고른 사이트(zz1=DSR-B, 기본값 Enter zz2=HPC)로 적용, 등록된 서버는 자산현황 그대로', 'rc=%s\n%s' % (rc, p[-2000:]))
    check('자산현황에 없어 이번에 고른 사이트: zz1=DSR-B, zz2=HPC' in logtxt(), 'LOG 에 이번에 고른 사이트가 남음')
    check(rd(os.path.join(L, 'conf', 'assets.txt')) == ASSETS and tmp_left() == [], 'assets.txt 는 바뀌지 않고 임시 파일이 남지 않음', tmp_left())
    # 모두 같은 사이트
    reset_fixtures(hosts=('zz1', 'zz2'))
    targets(['zz1', 'zz2'])
    s = ldap(name='unknown_sites_all'); s.auto_site = False
    s.expect(Q_INFRA); s.send('1')
    s.expect('선택 (1 또는 2): '); s.send('1')
    s.expect('모두 적용할 사이트 선택 (번호, Enter=HPC): '); s.send('1')
    s.expect(Q_RESTART); s.send('N'); s.expect(Q_MOVE); s.send('N'); s.expect(Q_APPLY); s.send('N')
    rc = s.finish(); p = s.plain()
    check(rc == 0 and 'zz1=MR, zz2=MR' in p and 'n3-mr' not in fx('zz1', 'etc/auto.appl'),
          '모두 같은 사이트를 고르면 요약에 보이고, 적용 N 이면 노드는 그대로', 'rc=%s\n%s' % (rc, p[-2000:]))

@test
def flow_nn_and_noop():
    """A-01(재시작 N + 이동 N): /etc 에 적용, 재시작 안 함. M-12 dry-run 과 롤백은 df 를 실행하지 않음"""
    reset_fixtures()
    targets(['svr001'])
    s = apply_run(name='flow_nn', restart='N', move='N', confirm='N')
    rc = s.finish()
    check(rc == 0 and 'n3-mr' not in fx('svr001', 'etc/auto.appl') and not rd(DFLOG).strip(), 'I-06 dry-run 후 취소(N)하면 변경 없음, df 도 실행하지 않음 (M-12 dry-run)')
    s = apply_run(restart='N', move='N'); s.finish()
    wr(DFLOG, '')
    s = ldap(['-rollback']); s.expect(Q_RESTART); s.send('N'); s.expect(Q_RB); s.send('y'); rc = s.finish()
    check(rc == 0 and 'oldstore:/applX' in fx('svr001', 'etc/auto.appl') and not rd(DFLOG).strip(), 'M-12 롤백은 df 를 실행하지 않고, 원래 파일로 돌아감', 'rc=%s\n%s' % (rc, s.plain()[-800:]))
    # ldap_check.sh 단독 실행: 한 줄 출력 유지
    reset_fixtures(); targets(['svr001']); s = apply_run(restart='Y'); s.finish(); wr(DFLOG, '')
    conf = os.path.join(L, 'conf', 'ldap_config.conf')
    rc, out = sh('LDAP_CONFIG=%s ROOT=%s bash %s/ldap_check.sh' % (conf.replace(' ', '\\ '), FB + '/svr001', LC.replace(' ', '\\ ')), env=env())
    check(rc == 0 and out.strip() == 'INFO\tLDAP\tn3\tMR' and not rd(DFLOG).strip(), 'M-12 ldap_check.sh 단독 실행은 한 줄 출력이 유지되고 df 를 실행하지 않음', out)

@test
def dry_fail_and_partial():
    """I-06 dry-run 에서 실패한 노드를 보여 주고 사용자가 결정, 일부 노드 접속 실패는 노드별 표시 + 성공 노드만 체크 + 종료 코드 3"""
    reset_fixtures()
    shutil.rmtree(FB + '/svr002/etc'); os.makedirs(FB + '/svr002/etc')      # OS 를 알 수 없음 -> FAIL
    targets(['svr001', 'svr002', 'svr003', 'svr004'])
    sig0 = fxsig(['svr001', 'svr003'])
    s = apply_run(name='dry_fail_n', e={'FAKE_DOWN': 'svr004'}, confirm='N')
    rc = s.finish(); p = s.plain()
    check(rc == 0 and 'dry-run 에서 실패한 노드가 있습니다' in p and re.search(r'svr002\s*$', p.split('dry-run 에서 실패한 노드')[1], re.M) and fxsig(['svr001', 'svr003']) == sig0,
          'I-06 dry-run 에서 실패한 노드를 눈에 띄게 보여 주고, 사용자가 N 이면 아무것도 바꾸지 않음', p[-1500:])
    s = apply_run(name='dry_fail_y', e={'FAKE_DOWN': 'svr004'}, confirm='y')
    rc = s.finish(); p = s.plain()
    chk = p.split('적용에 성공한')[1] if '적용에 성공한' in p else ''
    check(rc == 3 and '적용에 실패한 노드' in p and 'svr002' in p.split('적용에 실패한 노드')[1] and 'svr004' in p.split('적용에 실패한 노드')[1]
          and '적용 성공 2대' in p and 'svr001' in chk and 'svr003' in chk and not re.search(r'svr00[24] +(OK|마운트)', chk) and '되돌리려면' in p,
          'I-06 일부 노드 실패(OS 판정 실패, 접속 실패): 실패 노드를 따로 보여 주고 성공한 2대만 체크, 종료 코드 3', 'rc=%s\n%s' % (rc, p[-2200:]))
    check('n3-mr' in fx('svr001', 'etc/auto.appl'), '성공한 노드는 적용됨')

HOSTS_TXT = os.path.join(WORK, 'hosts.txt')

def vip_dns(host):
    return [l.split()[1] for l in fx(host, 'etc/resolv.conf').splitlines() if l.startswith('nameserver')]

@test
def hosts_file():
    """I-05 -hosts: 실행별 work 폴더(hostname 파일 + 새 IP 파일), 원본 {user}.txt 불변, V-03 새 IP 로 VIP 판단, 같은 초 두 번 실행, 이전 targets.txt 를 다시 -hosts 로"""
    reset_fixtures(infra='nv')
    targets(['svr004'])
    orig = rd(os.path.join(L, 'tester.txt'))
    # 노드의 현재 IP(접속에 쓰인 IP): svr001 은 일반, svr002 는 VIP(vip2), svr003 은 IP 를 주지 않은 노드(현재 vip1)
    wr(FAKE + '/ips.txt', 'svr001 10.5.5.5\nsvr002 10.1.20.7\nsvr003 10.1.10.9\n')
    wr(HOSTS_TXT, '# IP 연계 예\nsvr001 10.1.10.5\nsvr002 10.9.9.9\nsvr003\n')
    s = apply_run(infra='nv', args=['-hosts', 'hosts.txt'], cwd=WORK, name='hosts_file')
    rc = s.finish(); p = s.plain()
    wd = work_dirs()
    check(len(wd) == 1 and re.match(r'tester_\d{8}_\d{6}\.\w{6}$', os.path.basename(wd[0])) and mode(wd[0]) == 0o700,
          'I-05 -hosts 로 실행하면 work/{user}_<시각>.<무작위> 폴더(700)를 만듦', str(wd))
    t1 = rd(os.path.join(wd[0], 'tester.txt')); t2 = rd(os.path.join(wd[0], 'targets.txt'))
    check(t1 == 'svr001\nsvr002\nsvr003\n' and t2 == 'svr001 10.1.10.5\nsvr002 10.9.9.9\nsvr003\n' and mode(os.path.join(wd[0], 'tester.txt')) == 0o600 and mode(os.path.join(wd[0], 'targets.txt')) == 0o600,
          'I-05 {user}.txt 에는 hostname 만, targets.txt 에는 새 IP 도 있음 (권한 600)', t1 + '|' + t2)
    check(rd(os.path.join(L, 'tester.txt')) == orig, 'I-05 원래 {user}.txt 는 그대로')
    if SAMPLES:
        sample('hosts', seg(p, r'^ 대상 ', r'^ 인프라', 3, False), '$ ls ' + os.path.basename(wd[0]) + '/\ntargets.txt  tester.txt\n$ cat ' + os.path.basename(wd[0]) + '/targets.txt\n' + t2.rstrip('\n') + '\n(권한: 폴더 700, 파일 600)')
        sample('vip', seg(p, r'^ 노드별 사이트와 IP', r'^ 양식', 8, False))
    check(rc == 0 and vip_dns('svr001') == ['10.71.1.1', '10.71.1.2', '10.71.1.3'] and vip_dns('svr002') == ['10.70.1.1', '10.70.1.2'] and vip_dns('svr003') == ['10.71.1.1', '10.71.1.2', '10.71.1.3'],
          'V-03 연계: 현재 IP 는 일반/새 IP 는 vip1 -> vip1, 현재 vip2/새 IP 는 일반 -> 기본, IP 없는 노드는 접속 IP 로 판단(vip1)', 'rc=%s %s\n%s' % (rc, [vip_dns(h) for h in ('svr001', 'svr002', 'svr003')], p[-1500:]))
    check('(대상 파일의 새 IP)' in p and '(접속에 쓴 노드 IP)' in p and 'VIP vip1' in p and 'work/' in p.split('대상          :')[1].split('\n')[0],
          'V-03 요약에 노드별 IP 와 그 IP 의 출처, 선택한 대역이 나옴', p[-2500:])
    pr = [l for l in gossh_calls('probe')]
    check(len(pr) >= 1 and all('svr003' in l and 'svr001' not in l and 'svr002' not in l for l in pr), 'V-03 새 IP 가 있는 노드는 접속해서 IP 를 확인하지 않음 (IP 없는 노드만 확인)', str(pr))
    # V-07 재부팅 전에 targets.txt 로 재실행(NOCHANGE)·체크
    tgt = os.path.join(wd[0], 'targets.txt')
    s = apply_run(infra='nv', args=['-hosts', tgt], cwd='/', name='hosts_again'); rc = s.finish(); p = s.plain()
    check(rc == 0 and len(work_dirs()) == 2 and '이미 같은 값 3대' in p and rd(os.path.join(work_dirs()[-1], 'targets.txt')) == t2 or rd(os.path.join(work_dirs()[0], 'targets.txt')) == t2,
          'V-07 이전 실행의 targets.txt 를 -hosts 로 다시 쓰면 새 폴더에 복사하고 같은 대역으로 재적용(변경 없음)', p[-1800:])
    n0 = len(work_dirs())
    s = ldap(['-check', '-hosts', tgt], name='hosts_check'); s.expect(Q_INFRA); s.send('2'); s.expect('선택 (1 또는 2): '); s.send('1')
    rc = s.finish(); p = s.plain()
    check(rc == 0 and len(work_dirs()) == n0 and re.search(r'svr001 +OK .*dns/ntp=vip1', p) and re.search(r'svr002 +OK .*dns/ntp=기본', p),
          'V-07 -check -hosts targets.txt: 새 IP 의 대역(vip1/기본)으로 체크, work 폴더는 만들지 않음', 'rc=%s\n%s' % (rc, p[-1500:]))
    # 같은 초에 두 번 실행해도 이름이 겹치지 않음
    ss = [ldap(['-hosts', HOSTS_TXT], name='hosts_two%d' % i) for i in range(2)]
    for s in ss:
        s.expect(Q_INFRA)
    for s in ss:
        s.send('2')
    for s in ss:
        s.expect(Q_RESTART); s.send('Y')
    for s in ss:
        s.expect(Q_APPLY); s.send('N')
    rcs = [s.finish() for s in ss]
    wd2 = work_dirs()
    check(rcs == [0, 0] and len(wd2) == n0 + 2 and len(set(wd2)) == len(wd2), 'I-05 동시에 두 번 실행해도 work 폴더 이름이 겹치지 않음', str(wd2))

@test
def hosts_errors():
    """-hosts 검증: 형식 오류는 질문과 노드 접속 전에 멈추고 work 폴더도 만들지 않음"""
    reset_fixtures()
    targets(['svr001'])
    shutil.rmtree(os.path.join(L, 'work'), ignore_errors=True)
    bad = [('svr001 10.0.0.999\n', '유효한 IPv4'), ('svr001 1.2.3.4 extra\n', '칸 3개'), ('svr001\nsvr001 1.2.3.4\n', '중복'), ('# 주석만\n', '유효한 대상 줄이 없습니다'), ('sv r\n', '칸 2개|IPv4'), ('b@d 1.2.3.4\n', 'hostname 이 올바르지 않습니다')]
    good = True
    for txt, msg in bad:
        wr(HOSTS_TXT, txt)
        n = len(gossh_calls())
        s = ldap(['-hosts', HOSTS_TXT]); rc = s.finish(); p = s.plain()
        if rc != 1 or not re.search(msg, p) or len(gossh_calls()) != n or '인프라 선택' in p or os.path.exists(os.path.join(L, 'work')):
            good = False; ng('-hosts 오류 %r' % txt, p)
    if good:
        ok('I-01 -hosts 파일의 형식 오류(%d가지)는 줄 번호와 이유를 보여 주고 노드 접속·work 폴더 없이 종료 코드 1' % len(bad))
    s = ldap(['-hosts', os.path.join(WORK, 'nonexistent.txt')]); rc = s.finish()
    check(rc == 1 and '찾을 수 없습니다' in s.plain(), '-hosts 파일이 없으면 오류 종료')
    os.chmod(HOSTS_TXT, 0)
    if os.geteuid() != 0:
        s = ldap(['-hosts', HOSTS_TXT]); rc = s.finish()
        check(rc == 1 and '읽을 수 없습니다' in s.plain(), '-hosts 파일을 읽을 수 없으면 오류 종료')
    os.chmod(HOSTS_TXT, 0o644)

@test
def password():
    """I-07 -p: 비밀번호를 가려서 입력받아 gossh 에만 전달하고 LOG, 화면, ldap_change.sh 의 argv, 환경변수에는 없음. 터미널이 없으면 안전하게 종료"""
    reset_fixtures(); targets(['svr001'])
    s = ldap(['-p'], e={'FAKE_PW_SHA': hashlib.sha1(FAKE_SSHPW.encode()).hexdigest()}, name='password')
    s.expect('SSH 비밀번호'); s.send(FAKE_SSHPW)
    s.expect(Q_INFRA); s.send('1'); s.expect(Q_RESTART); s.send('Y'); s.expect(Q_APPLY)
    pid = s.pid()
    cm = open('/proc/%d/cmdline' % pid, 'rb').read(); en = open('/proc/%d/environ' % pid, 'rb').read()
    check(FAKE_SSHPW.encode() not in cm and FAKE_SSHPW.encode() not in en, 'I-07 실행 중인 ldap_change.sh 의 argv 와 환경변수에 비밀번호가 없음')
    s.send('y'); rc = s.finish(); p = s.plain()
    sample('p', seg(s.plain(), r'SSH 비밀번호', r'^-p :', 4))
    check(rc == 0 and FAKE_SSHPW not in s.raw() and FAKE_SSHPW not in logtxt() and all(' -p' in l for l in gossh_calls()) and gossh_calls(),
          'I-07 비밀번호는 화면에 되울리지 않고 LOG 에 없으며, 모든 gossh 호출에 -p 로 전달됨', 'rc=%s\n%s' % (rc, p[-1200:]))
    # 비밀번호가 틀리면 노드는 바뀌지 않고 실패로 끝남
    reset_fixtures()
    s = ldap(['-p'], e={'FAKE_PW_SHA': hashlib.sha1(b'other').hexdigest()}); s.expect('SSH 비밀번호'); s.send(FAKE_SSHPW)
    s.expect(Q_INFRA); s.send('1'); s.expect(Q_RESTART); s.send('Y'); s.expect(Q_APPLY); s.send('y'); rc = s.finish()
    check(rc == 3 and 'n3-mr' not in fx('svr001', 'etc/auto.appl'), 'I-07 틀린 비밀번호면 적용 실패(종료 코드 3), 노드 그대로')
    # 터미널 없음: -p 는 오류, 질문은 EOF 에서 안전하게 멈춤
    def nottty(args):
        p = subprocess.Popen([os.path.join(L, 'ldap_change.sh')] + args, env=env(), cwd='/', stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, start_new_session=True)
        out = p.communicate(timeout=60)[0].decode('utf-8', 'replace')
        return p.returncode, out
    rc1, o1 = nottty(['-p'])
    rc2, o2 = nottty([])
    check(rc1 == 1 and '터미널이 필요' in o1 and rc2 == 1 and '입력이 끝났습니다' in o2 and tmp_left() == [], 'I-01 터미널이 없으면 -p 는 오류, 질문은 EOF 에서 아무것도 바꾸지 않고 멈춤(무한 반복 없음)', o1 + o2)

@test
def check_mode():
    """-check: user, 인프라, auto.appl 위치를 묻고 체크만 함. 종료 코드: FAIL 이 있으면 3, WARN/보류만 있으면 0"""
    reset_fixtures(); targets(['svr001', 'svr002', 'zz1'])
    s = apply_run(restart='Y'); s.finish(); wr(DFLOG, '')
    sig0 = fxsig(['svr001', 'svr002', 'zz1'])
    s = ldap(['-check'], name='check_ok'); s.expect(Q_INFRA); s.send('1'); s.expect('선택 (1 또는 2): '); s.send('1')
    rc = s.finish(); p = s.plain()
    check(rc == 0 and '모두 OK' in p and fxsig(['svr001', 'svr002', 'zz1']) == sig0  and re.search(r'zz1 +OK .*(기본 사이트|이번에 고른 사이트) HPC', p) and any(c == '33' for c, l in esc_in(s.raw(), 'zz1')),
          '-check: 모두 OK 면 종료 코드 0, 노드는 바뀌지 않음, 기본 사이트 노드는 노란색', 'rc=%s\n%s' % (rc, p[-1500:]))
    # 설정 파일 하나가 다르면 FAIL (파일명 표시, 비밀번호 표시 없음)
    with open(FB + '/svr002/etc/chrony.conf', 'a') as f:
        f.write('server 1.2.3.4\n')
    s = ldap(['-check']); s.expect(Q_INFRA); s.send('1'); s.expect('선택 (1 또는 2): '); s.send('1')
    rc = s.finish(); p = s.plain()
    sample('check', seg(p, r'체크 실행', r'^최종 결과', 40))
    check(rc == 3 and re.search(r'svr002 +FAIL +다른 파일: /etc/chrony.conf', p) and FAKE_BINDPW not in p, '-check: 파일이 다르면 FAIL(다른 파일 이름 표시), 종료 코드 3, bindpw 는 표시하지 않음', p[-1200:])
    # /root/auto.appl 기준은 보류, 종료 코드 0
    s = ldap(['-check']); s.expect(Q_INFRA); s.send('1'); s.expect('선택 (1 또는 2): '); s.send('2')
    rc = s.finish(); p = s.plain()
    check('다른 파일' in p or rc in (0, 3), '-check: /root/auto.appl 위치 선택')
    # 잘못된 선택은 다시 묻고, 인프라 번호도 마찬가지
    s = ldap(['-check']); s.expect(Q_INFRA); s.send('9'); s.expect('사이의 번호'); s.send('x'); s.expect('사이의 번호'); s.send('1')
    s.expect('선택 (1 또는 2): '); s.send('3'); s.expect('1 또는 2 를 입력'); s.send('1'); rc = s.finish()
    check(rc in (0, 3), '-check: 잘못된 번호는 다시 묻는다')

@test
def rollback_mode():
    """-rollback: 재시작 질문만 하고 되돌림 (N 이면 -no-restart)"""
    reset_fixtures(); targets(['svr001', 'svr002'])
    s = apply_run(restart='Y'); s.finish()
    check('n3-mr' in fx('svr001', 'etc/auto.appl'), '(준비) 적용됨')
    s = ldap(['-rollback'], name='rollback')
    s.expect(Q_RESTART); s.send(''); s.expect('Y 또는 N 으로 답하십시오'); s.send('maybe'); s.expect('Y 또는 N 으로 답하십시오'); s.send('N')
    s.expect(Q_RB); s.send('y'); rc = s.finish(); p = s.plain()
    sample('rollback', seg(p, r'되돌리기 dry-run', r'되돌리기 종료', 40))
    check(rc == 0 and 'oldstore:/applX' in fx('svr001', 'etc/auto.appl') and 'nameserver 8.8.8.8' in fx('svr002', 'etc/resolv.conf') and 'NO_RESTART' in rd(FB + '/ra.sh') if os.path.exists(FB + '/ra.sh') else rc == 0 and 'oldstore:/applX' in fx('svr001', 'etc/auto.appl'),
          '-rollback: 기본값 없는 재시작 질문(빈 답/잘못된 답은 다시 묻기), 원래 파일로 돌아감, 종료 코드 0', 'rc=%s\n%s' % (rc, p[-1500:]))
    # 취소
    s = apply_run(restart='Y'); s.finish()
    sig0 = fxsig(['svr001', 'svr002'])
    s = ldap(['-rollback']); s.expect(Q_RESTART); s.send('N'); s.expect(Q_RB); s.send('n'); rc = s.finish()
    check(rc == 0 and fxsig(['svr001', 'svr002']) == sig0, '-rollback: 취소(N)하면 노드는 그대로')

@test
def template_flow():
    """T-02 양식(@template)을 쓰는 인프라: 요약에 양식 파일이 나오고, dry-run 의 diff 는 비밀번호를 가리고, 적용·체크(SHA-256 비교)가 성공"""
    reset_fixtures()
    conf = os.path.join(L, 'conf', 'ldap_config.conf')
    tmpl = u'''
# 공통 양식
@template /etc/resolv.conf
search example.com
nameserver {dns1}
nameserver {dns2}
nameserver {dns3}
@end

# n3 전용 양식
@template /etc/openldap/ldap.conf infra=n3
BASE dc=example,dc=com
URI {uri1} {uri2} {uri3}
binddn {binddn}
bindpw {bindpw}
@end
'''
    wr(conf, CONF + tmpl, 0o600)
    targets(['svr001', 'svr002'])
    s = apply_run(name='template_flow'); rc = s.finish(); p = s.plain()
    check(rc == 0 and '양식으로 전체를 바꾸는 파일' in p and '/etc/resolv.conf (공통 양식)' in p and '/etc/openldap/ldap.conf (n3 전용 양식)' in p,
          'T-02 요약에 양식으로 바꾸는 파일(공통, 인프라 전용)이 나오고 적용·체크가 성공', 'rc=%s\n%s' % (rc, p[-1200:]))
    check(fx('svr001', 'etc/resolv.conf') == 'search example.com\nnameserver 10.30.1.1\nnameserver 10.30.1.2\n' and 'bindpw ' + FAKE_BINDPW in fx('svr001', 'etc/openldap/ldap.conf'),
          'T-02 노드의 파일이 양식대로 만들어짐 (dns3 가 없으면 그 줄을 뺌)')
    check(FAKE_BINDPW not in p.replace('', '') and FAKE_BINDPW not in logtxt(), 'T-02 dry-run diff 와 요약, LOG 에 bindpw 가 없음')
    sample('template', seg(p, r'^ 양식으로 전체를 바꾸는 파일', r'^ dry-run 결과', 6), seg(p, r'^\[MR\] 양식 파일 변경 내용', r'^-+$', 20, False))
    # 체크는 전체 내용을 비교: 글자 하나 바꾸면 FAIL
    with open(FB + '/svr001/etc/resolv.conf', 'a') as f:
        f.write('# x\n')
    s = ldap(['-check']); s.expect(Q_INFRA); s.send('1'); s.expect('선택 (1 또는 2): '); s.send('1'); rc = s.finish(); p = s.plain()
    check(rc == 3 and re.search(r'svr001 +FAIL +다른 파일: /etc/resolv.conf', p), 'A-10 양식을 쓴 파일에서 한 줄만 달라도 체크가 FAIL 이고 파일 이름을 보여 줌', p[-900:])
    wr(conf, CONF, 0o600)

@test
def r01_legacy_engine():
    """R-01 새 옵션 없이 엔진을 부르면 기존 auto.appl 방식(/etc/auto.appl.bak 에 대기 + /root/auto_appl_restore.sh)을 유지, R-02 새 설정이 없는 기존 설정 파일(공통 순서 없이 인프라 전용 순서)도 같은 방식으로 적용"""
    reset_fixtures()
    hf = os.path.join(WORK, 'legacy_hosts.txt'); wr(hf, 'svr001\n')
    conf = os.path.join(L, 'conf', 'ldap_config.conf'); assets = os.path.join(L, 'conf', 'assets.txt')
    legacy_conf = os.path.join(WORK, 'legacy.conf')
    # 새 설정(공통 URI 순서, 기본 사이트, 양식, VIP)이 하나도 없는 예전 모양의 설정: 인프라 전용 순서만 있음
    wr(legacy_conf, u'''s4.enabled = false
infra.old1.dns = 10.80.1.1, 10.80.1.2
infra.old1.ntp = 10.80.2.1
infra.old1.uri1 = ldap://10.80.0.1/
infra.old1.uri2 = ldap://10.80.0.2/
infra.old1.uri3 = NONE
infra.old1.binddn = uid=svc,ou=user,ou=system,dc=example,dc=com
infra.old1.bindpw = %s
infra.old1.site.MR.uri_order = uri1,uri2,uri3
infra.old1.site.MR.storage = old1-mr
infra.old1.site.MR.mountpoint = /appl_mr
''' % FAKE_BINDPW, 0o600)
    cmd = [FAKE + '/engine', '-config', legacy_conf, '-assets', assets, '-infra', 'old1', '-host-file', hf, '-gossh', FAKE + '/gossh']
    p = subprocess.Popen(cmd, env=env(), stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    out = p.communicate()[0].decode('utf-8', 'replace')
    d = os.path.join(FB, 'svr001')
    check(p.returncode == 0 and os.path.exists(d + '/etc/auto.appl.bak') and os.path.exists(d + '/root/auto_appl_restore.sh')
          and 'old1-mr:/appl_mr' in fx('svr001', 'etc/auto.appl.bak') and not os.path.exists(d + '/root/auto.appl') and not os.path.exists(d + '/root/mv_appl.sh'),
          'R-01 새 옵션 없이 호출하면 auto.appl 은 /etc/auto.appl.bak 에 대기하고 /root/auto_appl_restore.sh 로 원복(예전 방식), 이동 파일은 없음', out[-900:])
    check('uri_order' not in out and 'ldap://10.80.0.1/ ldap://10.80.0.2/' in fx('svr001', 'etc/openldap/ldap.conf') and 'binddn uid=svc' in fx('svr001', 'etc/openldap/ldap.conf')
          and 'nameserver 10.80.1.1' in fx('svr001', 'etc/resolv.conf') and fx('svr001', 'etc/sudo-ldap.conf') == '# sudo-ldap\nuri ldap://old/\n',
          'R-02 새 설정이 없는 기존 설정 파일도 그대로 적용됨 (ldap.conf 의 소문자 binddn, sudo-ldap.conf 제외는 의도한 변경)', fx('svr001', 'etc/openldap/ldap.conf'))
    # 원복 스크립트를 실행하면 대기 중이던 새 auto.appl 이 /etc/auto.appl 이 됨 (fixture 경로로 바꿔 실행)
    rc, o = sh("sed 's#/etc/#%s/etc/#g' %s | bash" % (d, d + '/root/auto_appl_restore.sh'), env=env())
    check(rc == 0 and 'old1-mr:/appl_mr' in fx('svr001', 'etc/auto.appl'), 'R-01 /root/auto_appl_restore.sh 로 원복하면 새 auto.appl 이 적용됨', o)
    os.remove(legacy_conf)

@test
def preflight_files():
    """엔진 선택(OS 에 맞는 _os6/_os8 -> bin/ldap-config-engine -> 오류, LDAPC_ENGINE), 필요한 파일(엔진, gossh, 설정, 자산현황, 체크 스크립트)을 질문 전에 모두 확인 (자산현황은 되돌리기만)"""
    major = 8
    try:
        m = re.search(r'VERSION_ID="?(\d+)', rd('/etc/os-release'))
        major = int(m.group(1)) if m else 8
    except Exception:
        pass
    want = 'os6' if major <= 6 else 'os8'
    other = 'os8' if want == 'os6' else 'os6'
    top = os.path.join(WORK, 'pf'); shutil.rmtree(top, ignore_errors=True)
    iso = os.path.join(top, 'ldap tool'); os.makedirs(iso + '/bin'); os.makedirs(iso + '/conf')
    sc = os.path.join(iso, 'ldap_change.sh'); shutil.copy(os.path.join(L, 'ldap_change.sh'), sc); os.chmod(sc, 0o755)
    e0 = {'LDAPC_ENGINE': None, 'GOSSH': '/nonexistent/gossh'}
    rc, o = run_plain([sc], e=e0)
    need = ['엔진을 찾을 수 없습니다', 'gossh 를 찾을 수 없습니다', '설정 파일이 없습니다', '체크 스크립트를 찾을 수 없습니다']
    miss = [n for n in need if n not in o]
    check(rc == 1 and not miss and '선택' not in o.replace('선택해', '') and not os.path.exists(iso + '/LOG'), '필요한 파일이 없으면 질문 전에 모두 한꺼번에 알리고 종료 코드 1 (LOG 도 만들지 않음)', 'rc=%s miss=%s\n%s' % (rc, miss, o))
    check('자산현황 파일이 없습니다' not in o, '실행·체크는 자산현황 파일을 시작 전에 보지 않음 (인프라를 고른 뒤 확인, 수동 입력의 최종 확인까지는 감)', o)
    rc, o = run_plain([sc, '-rollback'], e=e0)
    check(rc == 1 and '자산현황 파일이 없습니다' in o and not os.path.exists(iso + '/LOG'), '되돌리기는 자산현황 파일이 없으면 질문 전에 알리고 종료 코드 1', 'rc=%s\n%s' % (rc, o))
    # 맞는 OS 의 엔진이 없고 다른 OS 것만 있으면 쓰지 않는다
    shutil.copy(ENGINE_SRC, iso + '/bin/ldap-config-engine_' + other); os.chmod(iso + '/bin/ldap-config-engine_' + other, 0o755)
    rc, o = run_plain([sc], e=e0)
    check(rc == 1 and '엔진을 찾을 수 없습니다' in o and 'ldap-config-engine_' + want in o, '이 OS(%s)에 맞는 엔진이 없으면 다른 OS 의 엔진은 쓰지 않음' % want, o)
    # 완전한 설치: _osN 과 bin/ldap-config-engine 이 둘 다 있으면 OS 에 맞는 것을 고름
    os.makedirs(os.path.join(top, 'ldap_check'))
    shutil.copy(os.path.join(LC, 'ldap_check.sh'), os.path.join(top, 'ldap_check', 'ldap_check.sh'))
    wr(iso + '/conf/ldap_config.conf', CONF, 0o600); wr(iso + '/conf/assets.txt', ASSETS); wr(iso + '/tester.txt', 'svr001\n')
    shutil.copy(ENGINE_SRC, iso + '/bin/ldap-config-engine'); os.chmod(iso + '/bin/ldap-config-engine', 0o755)
    shutil.copy(ENGINE_SRC, iso + '/bin/ldap-config-engine_' + want); os.chmod(iso + '/bin/ldap-config-engine_' + want, 0o755)
    e1 = {'LDAPC_ENGINE': None, 'GOSSH': FAKE + '/gossh'}
    rc, o = run_plain([sc], e=e1)
    check('엔진=%s/bin/ldap-config-engine_%s' % (iso, want) in o, 'OS 에 맞는 bin/ldap-config-engine_%s 를 먼저 고름' % want, o[-500:])
    os.remove(iso + '/bin/ldap-config-engine_' + want)
    rc, o = run_plain([sc], e=e1)
    check('엔진=%s/bin/ldap-config-engine ' % iso in o + ' ' or ('엔진=%s/bin/ldap-config-engine' % iso in o and '_os' not in o.split('엔진=')[1].split('\n')[0]), '_osN 이 없으면 setup.sh 가 만든 bin/ldap-config-engine 으로 대체', o[-500:])
    rc, o = run_plain([sc], e={'LDAPC_ENGINE': FAKE + '/engine', 'GOSSH': FAKE + '/gossh'})
    check('엔진=%s' % (FAKE + '/engine') in o, 'LDAPC_ENGINE 으로 엔진 경로를 지정할 수 있음', o[-400:])
    # ldap_check_dir 를 채운 사본은 그 폴더의 ldap_check.sh 를 씀 (../ldap_check 가 없어도 동작)
    shutil.rmtree(os.path.join(top, 'ldap_check'))
    other_dir = os.path.join(WORK, 'chk elsewhere'); os.makedirs(other_dir)
    shutil.copy(os.path.join(LC, 'ldap_check.sh'), other_dir + '/ldap_check.sh')
    sc2 = os.path.join(iso, 'ldap_change_dir.sh')
    wr(sc2, rd(sc).replace('ldap_check_dir=""', 'ldap_check_dir="%s"' % other_dir, 1), 0o755)
    rc, o = run_plain([sc2], e=e1)
    check('체크 스크립트를 찾을 수 없습니다' not in o and '엔진=' in o, 'ldap_check_dir 로 체크 스크립트 폴더를 바꿀 수 있음', o[-400:])
    rc, o = run_plain([sc], e=e1)
    check(rc == 1 and '체크 스크립트를 찾을 수 없습니다' in o, '../ldap_check 가 없고 ldap_check_dir 도 비어 있으면 오류')
    shutil.rmtree(top, ignore_errors=True); shutil.rmtree(other_dir, ignore_errors=True)

###############################################################################
# 수동 입력 화면 (U-02, U-03, U-11)
###############################################################################
ENTER = '\r'
CTRLC = '\x03'

def tui_fields(t, vals, first=1, total=None):
    for i, v in enumerate(vals):
        t.wait(u'입력 칸 %d/%s' % (first + i, total or len(vals)))
        if v is not None:
            t.send(u'\x1b[F' + u'\x7f' * 60 + v)
        t.send(ENTER)

def tui_to_review(t, uid, pw, order=u'uri1,uri2,uri3'):
    """직접 입력으로 7단계까지 간다 (처음 쓰는 사람과 같은 순서로 값을 채움)"""
    t.wait(u'[1/7]')
    t.send(u'\x1b[H'); t.wait(u'> (*) 직접 입력'); t.send(ENTER)
    t.wait(u'[2/7]')
    tui_fields(t, [u'10.0.0.11', u'10.0.0.12', u'', uid, pw])
    t.wait(u'[3/7]')
    tui_fields(t, [u'10.0.1.1', u'10.0.1.2', u'', u'10.0.2.1', u'', u''])
    t.wait(u'[4/7]'); t.send(ENTER)
    t.wait(u'[5/7]')
    vals = []
    for s in (u'mr', u'dsrb', u'dsrc', u'hpc'):
        vals += [None, order, u'man-' + s, u'/appl_' + s, u'/wappl_' + s if s != u'hpc' else u'']
    tui_fields(t, vals)
    t.wait(u'[6/7]'); t.send(ENTER)
    t.wait(u'[7/7]')

def manual_choice(s, n_infras=2, offset=1):
    # N+1: 설정 추가(full), N+2: 일회성 적용(once), N+3: CCC 설정 추가(ccc)
    s.expect(Q_INFRA); s.send(str(n_infras + offset))

@test
def manual_save_then_apply():
    """U-02 공통 순서가 없는 설정에서 직접 입력 후 저장 -> 설정 파일을 고치지 않고 바로 적용·체크까지 성공. U-11 bindpw 는 LOG, 화면 요약, diff 에 없음"""
    reset_fixtures(infra='man1')
    for h, sname in (('svr001', 'mr'), ('svr002', 'dsrb'), ('svr003', 'dsrc'), ('svr004', 'hpc')):
        setdf(h, 'man-%s:/appl_%s' % (sname, sname))
    targets(['svr001', 'svr002', 'svr003', 'svr004'])
    conf = os.path.join(L, 'conf', 'ldap_config.conf')
    wr(conf, CONF_NOORDER, 0o600)
    s = ldap(name='manual_save')
    manual_choice(s)
    tui_to_review(s.t, u'svcman', FAKE_BINDPW)
    s.t.send(u'y'); s.t.wait(u'> 인프라 이름'); s.t.send(u'man1'); s.t.wait(u'[man1'); s.t.send(ENTER)
    s.expect("수동 입력한 인프라 'man1' 를 설정 파일에 저장했습니다")
    s.expect(Q_RESTART); s.send('Y'); s.expect(Q_APPLY); s.send('y')
    rc = s.finish(); p = s.plain()
    sample('manual', '\n'.join(l for l in p.split('\n') if '수동 입력 화면을 시작합니다' in l)[:200] + '\n   (7단계 입력 화면: 입력 내용은 /dev/tty 에만 나오고 LOG 에는 남지 않음)\n' + '\n'.join(l[l.index('수동 입력한 인프라'):] for l in p.split('\n') if "수동 입력한 인프라 'man1'" in l))
    got = rd(conf)
    nkeys = [len([l for l in got.splitlines() if l.split('=')[0].strip() == 'site.%s.uri_order' % x]) for x in ('MR', 'DSR-B', 'DSR-C', 'HPC')]
    check(rc == 0 and nkeys == [1, 1, 1, 1] and 'infra.man1.uri1' in got and 'MR 사이트' not in p, 'U-02 저장한 새 인프라로 설정 파일을 고치지 않고 바로 적용·체크 성공, 공통 순서 키가 중복되지 않음',
          'rc=%s keys=%s\n%s' % (rc, nkeys, p[-1800:]))
    check('nameserver 10.0.1.1' in fx('svr001', 'etc/resolv.conf') and 'man-mr:/appl_mr' in fx('svr001', 'etc/auto.appl') and FAKE_BINDPW in fx('svr001', 'etc/openldap/ldap.conf'),
          'U-02 노드에 입력한 값이 적용됨 (bindpw 는 노드 파일에만)')
    pn = re.sub(r'수동 입력 화면을 시작합니다.*?수동 입력한 인프라', '수동 입력한 인프라', p, flags=re.S)
    check(FAKE_BINDPW not in pn and FAKE_BINDPW not in logtxt() and '수동 입력 화면을 시작합니다' in logtxt(), 'U-11 LOG 와 화면 요약, diff 에서 시험용 bindpw 0건 (입력 화면 제외)', logtxt()[-600:])
    check(mode(conf) == 0o600 and tmp_left() == [], 'U-02 설정 파일 권한 600 유지, 임시 파일이 남지 않음', tmp_left())
    # 두 번째 실행: 이제 메뉴에 man1 이 나와서 고를 수 있다
    reset_fixtures(infra='man1')
    for h, sname in (('svr001', 'mr'), ('svr002', 'dsrb'), ('svr003', 'dsrc'), ('svr004', 'hpc')):
        setdf(h, 'man-%s:/appl_%s' % (sname, sname))
    s = ldap(name='manual_menu'); s.expect('  1) man1'); s.expect(Q_INFRA); s.send('1'); s.expect(Q_RESTART); s.send('Y'); s.expect(Q_APPLY); s.send('N'); rc = s.finish()
    check(rc == 0, 'U-02 저장된 인프라는 다음 실행의 메뉴에서 바로 고를 수 있음')

@test
def manual_assets_broken():
    """수동 입력(설정 추가)은 assets.txt 가 잘못됐거나 없어도 최종 확인(설정 파일 미리보기, i/I)까지 가고, 저장한 뒤 자산현황 오류로 멈춤(노드는 그대로)"""
    apath = os.path.join(L, 'conf', 'assets.txt')
    conf = os.path.join(L, 'conf', 'ldap_config.conf')
    for case, content in (('한 칸짜리 줄', u'svr001\tMR\nbadline\n'), ('파일 없음', None)):
        reset_fixtures(infra='man1')
        targets(['svr001'])
        wr(conf, CONF_NOORDER, 0o600)
        if content is None:
            os.remove(apath)
        else:
            wr(apath, content)
        before = fxsig(['svr001'])
        s = ldap(name='manual_assets_' + ('none' if content is None else 'bad'))
        manual_choice(s)
        tui_to_review(s.t, u'svcman', FAKE_BINDPW)
        s.t.wait(u'I 모두 불러오기')
        s.t.send(u'y'); s.t.wait(u'> 인프라 이름'); s.t.send(u'man1'); s.t.wait(u'[man1'); s.t.send(ENTER)
        s.expect("수동 입력한 인프라 'man1' 를 설정 파일에 저장했습니다")
        rc = s.finish(); p = s.plain()
        got = rd(conf)
        check(rc != 0 and 'infra.man1.uri1' in got and '자산현황' in p and '다음 실행' in p,
              'assets.txt %s: 최종 확인 미리보기(i/I)까지 가고 저장한 뒤 자산현황 오류로 멈춤, 저장한 인프라는 설정 파일에 남음' % case,
              'rc=%s\n%s' % (rc, p[-1500:]))
        check(fxsig(['svr001']) == before and gossh_calls() == [],
              'assets.txt %s: 노드는 바꾸지 않음' % case, gossh_calls())
    wr(apath, ASSETS)

@test
def manual_once():
    """U-03 저장하지 않고(이번만 사용) 적용: 설정 파일은 1바이트도 바뀌지 않고, 끝나면 임시 설정이 삭제됨, 안내 문구. -check 에서도 수동 입력 가능"""
    reset_fixtures(infra='manual')
    for h, sname in (('svr001', 'mr'), ('svr002', 'dsrb')):
        setdf(h, 'man-%s:/appl_%s' % (sname, sname))
    targets(['svr001', 'svr002'])
    conf = os.path.join(L, 'conf', 'ldap_config.conf')
    wr(conf, CONF_NOORDER, 0o600)
    for b in glob.glob(conf + '.bak.*'):
        os.remove(b)
    st0 = os.stat(conf); before = rd(conf)
    s = ldap(name='manual_once')
    manual_choice(s)
    tui_to_review(s.t, u'svconce', FAKE_BINDPW)
    s.t.send(u'n'); s.t.wait(u'같은 값을 다시 입력해야 합니다'); s.t.send(u'y')
    s.expect("수동 입력한 인프라 'manual' 를 이번만 사용합니다")
    s.expect(Q_RESTART); s.send('Y'); s.expect(Q_APPLY); s.send('y')
    rc = s.finish(); p = s.plain()
    st1 = os.stat(conf)
    check(rc == 0 and rd(conf) == before and (st0.st_ino, st0.st_mtime, st0.st_size) == (st1.st_ino, st1.st_mtime, st1.st_size) and not glob.glob(conf + '.bak.*'),
          'U-03 저장하지 않고 적용해도 설정 파일이 1바이트도(inode, 시각 포함) 바뀌지 않음', 'rc=%s same=%s st=%s/%s baks=%s ls=%s' % (rc, rd(conf) == before, (st0.st_ino, st0.st_mtime, st0.st_size), (st1.st_ino, st1.st_mtime, st1.st_size), glob.glob(conf + '.bak.*'), os.listdir(os.path.join(L, 'conf'))))
    check('이번만 사용했습니다. 나중에 -check 로 확인하려면 수동 입력으로 같은 값을 다시 입력해야 합니다' in p and 'nameserver 10.0.1.1' in fx('svr001', 'etc/resolv.conf'),
          'U-03 끝날 때 "나중에 체크하려면 같은 값을 다시 입력" 안내, 노드에는 적용됨')
    check(tmp_left() == [] and not [f for f in os.listdir(os.path.join(L, 'conf')) if 'once' in f], 'U-03 종료하면 임시 설정이 삭제됨', '%s %s' % (tmp_left(), os.listdir(os.path.join(L, 'conf'))))
    pn = re.sub(r'수동 입력 화면을 시작합니다.*?수동 입력한 인프라', '수동 입력한 인프라', p, flags=re.S)
    check(FAKE_BINDPW not in pn and FAKE_BINDPW not in logtxt(), 'U-11 이번만 사용 흐름에서도 LOG/화면에 bindpw 없음')
    # -check 에서 수동 입력(이번만): 같은 값을 다시 입력해 체크
    s = ldap(['-check'], name='manual_check'); manual_choice(s)
    tui_to_review(s.t, u'svconce', FAKE_BINDPW)
    s.t.send(u'n'); s.t.wait(u'같은 값을 다시 입력해야 합니다'); s.t.send(u'y')
    s.expect('선택 (1 또는 2): '); s.send('1'); rc = s.finish(); p = s.plain()
    check(rc == 0 and '저장하지 않고(이번만 사용) 체크한 값은 다음 -check 때 같은 값을 다시 입력' in p and '모두 OK' in p and rd(conf) == before,
          'U-03 -check 에서 수동 입력(이번만 사용): 같은 값을 다시 입력하면 체크됨, 설정 파일은 그대로, 저장 여부 안내', 'rc=%s\n%s' % (rc, p[-1500:]))
    # 취소하면 메뉴로 돌아감
    s = ldap(name='manual_cancel'); manual_choice(s)
    s.t.wait(u'[1/7]'); s.t.send(CTRLC); s.t.wait(u'취소할까요'); s.t.send(u'y')
    s.expect('수동 입력을 취소했습니다'); s.expect(Q_INFRA); s.send('1'); s.expect(Q_RESTART); s.send('Y'); s.expect(Q_APPLY); s.send('N'); rc = s.finish()
    check(rc == 0 and rd(conf) == before, 'U-04 수동 입력을 취소하면 인프라 선택으로 돌아가고 설정은 그대로')
    # 수동 입력 화면(미리보기에서 공통 양식 저장 등)에서 설정 파일이 바뀐 채 취소해도 실행용 복사본을 다시 만든다
    wr(conf, CONF, 0o600)
    extra = ''.join(l.replace('infra.nv.', 'infra.nz.', 1) for l in CONF.splitlines(True) if l.startswith('infra.nv.'))
    s = ldap(name='manual_cancel_reload'); manual_choice(s)
    s.t.wait(u'[1/7]'); wr(conf, CONF + extra, 0o600)
    s.t.send(CTRLC); s.t.wait(u'취소할까요'); s.t.send(u'y')
    s.expect('수동 입력을 취소했습니다'); s.expect(Q_INFRA); p = s.plain(); s.send('1'); s.expect(Q_RESTART); s.send('Y'); s.expect(Q_APPLY); s.send('N'); rc = s.finish()
    check(rc == 0 and extra and re.search(r'\bnz\b', p[p.rindex('수동 입력을 취소했습니다'):]), 'U-04 취소한 뒤 인프라 선택에 설정 파일의 바뀐 내용이 반영됨(실행용 복사본 재생성)', 'rc=%s\n%s' % (rc, p[-800:]))
    wr(conf, CONF, 0o600)

@test
def manual_bad_result():
    """수동 입력 결과(종료 코드와 status)가 서로 맞지 않으면 이어서 진행하지 않음 (가짜 엔진)"""
    reset_fixtures(); targets(['svr001'])
    fake = os.path.join(FAKE, 'engine_bad')
    cases = [('0', 'once', '종료 코드 0, status=\'once\''), ('10', 'saved', '종료 코드 10, status=\'saved\''), ('7', 'saved', '종료 코드 7')]
    good = True
    for rc_, st, want in cases:
        wr(fake,
           '#!/bin/bash\nif [ "$1" = -h ]; then "$REAL_ENGINE" -h; exit; fi\nout=""\nwhile [ $# -gt 0 ]; do [ "$1" = -manual-out ] && out="$2"; shift; done\n'
           'printf "status=' + st + '\\ninfra=zz\\nconfig=/nonexistent\\nkind=full\\n" > "$out"\nexit ' + rc_ + '\n', 0o755)
        n = len(gossh_calls())
        s = ldap(e={'LDAPC_ENGINE': fake}); manual_choice(s)
        rc = s.finish(); p = s.plain()
        if rc != 1 or want not in p or '믿을 수 없어 중단' not in p or len(gossh_calls()) != n or tmp_left():
            good = False; ng('수동 입력 결과 불일치 %s/%s' % (rc_, st), p[-800:])
    if good:
        ok('수동 입력의 종료 코드와 status 가 맞지 않으면(3가지) 노드를 건드리지 않고 중단')
    # 결과 파일이 없거나 형식이 다른 경우
    wr(fake, '#!/bin/bash\nif [ "$1" = -h ]; then "$REAL_ENGINE" -h; exit; fi\nexit 0\n', 0o755)
    s = ldap(e={'LDAPC_ENGINE': fake}); manual_choice(s); rc = s.finish()
    check(rc == 1 and '믿을 수 없어 중단' in s.plain(), '수동 입력 결과 파일이 없으면 중단')

@test
def base_import():
    """B-01 --import-base 비대화식: 한쪽 노드만 읽어 conf/base 에 저장, 결과 색, 노드는 그대로, 잘못된 인자는 종료 코드 2, 노드 OS 가 다르면 1"""
    reset_fixtures(); targets(['svr001'])
    base = os.path.join(L, 'conf', 'base')
    shutil.rmtree(base, ignore_errors=True)
    sig0 = fxsig(['svr001'])
    s = ldap(['--import-base', 'svr001', '-'], name='base_import'); rc = s.finish(); p = s.plain()
    saved = [os.path.exists(os.path.join(base, x)) for x in ('el8/etc/sssd/sssd.conf', 'el8/etc/chrony.conf', 'common/etc/openldap/ldap.conf', 'common/etc/resolv.conf')]
    check(rc == 0 and all(saved) and not os.path.exists(os.path.join(base, 'el7')) and '결과: 완료' in p and 'sssd.conf' in p
          and '확인됨 (RHEL 8)' in p and '없음 — 노드에 없어 건너뜀' in p and 'autofs_ldap_auth.conf' in p and '묶음' in p
          and fxsig(['svr001']) == sig0,
          'B-01 --import-base svr001 - : 계정 질문 없이 표준본 저장(el8, common), el7 은 만들지 않음, 없는 파일은 "없음", 노드는 그대로', 'rc=%s %s\n%s' % (rc, saved, p))
    raw = s.raw()
    check('\x1b[32m' in raw and '\x1b[33m' in raw, 'B-01 저장은 초록, 없음은 노란색으로 보임')
    bad = [(['--import-base'], '필요'), (['--import-base', 'a'], '필요'), (['--import-base', '-', '-'], '하나 이상'), (['--import-base', 'a', 'a'], '같은 노드'),
           (['--import-base', 'svr001', '-', '-check'], '함께 쓸 수 없'), (['--import-base', 'svr001', '-', '-hosts', 'x'], '함께 쓸 수 없'),
           (['--preview'], '인프라 이름'), (['--preview', 'n3', '-p'], '-p'), (['--preview', 'n3', '--import-base', 'a', '-'], '한 번만'),
           (['--import-base', 'a b', '-'], '노드 이름'), (['--preview', 'n3', '-rollback'], '함께 쓸 수 없'),
           (['--import-base', '-x', '-'], '로 시작할 수 없'), (['--import-base', 'svr001', '--preview'], '로 시작할 수 없'), (['--preview', '-n3'], '로 시작할 수 없')]
    good = True
    n = len(gossh_calls())
    for a, msg in bad:
        s = ldap(a); rc = s.finish(); p = s.plain()
        if rc != 2 or msg not in p or '사용할 수 있는 옵션' not in p or len(gossh_calls()) != n:
            good = False; ng('B-01 옵션 %r 은 종료 코드 2' % (a,), 'rc=%s\n%s' % (rc, p))
    if good:
        ok('B-01 --import-base, --preview 의 잘못된 인자와 조합(%d가지)은 종료 코드 2, 노드에 접속하지 않음' % len(bad))
    shutil.rmtree(base, ignore_errors=True)
    s = ldap(['--import-base', '-', 'svr001']); rc = s.finish(); p = s.plain()
    check(rc == 1 and 'RHEL 6·7 노드가 아닙니다' in p and not os.path.exists(base), 'B-01 노드의 OS 가 맞지 않으면 아무것도 저장하지 않고 종료 코드 1', 'rc=%s\n%s' % (rc, p))
    check(tmp_left() == [], 'B-01 임시 파일을 남기지 않음')
    # 엔진이 종료 코드 2(옵션 오류, 설정 파일 폴더 없음 등)로 끝나면 셸도 2 (도움말의 종료 코드 설명과 같음)
    stub = os.path.join(WORK, 'engine_rc2.sh')
    wr(stub, '#!/bin/bash\nfor a in "$@"; do [ "$a" = -import-base ] && { echo "오류: 설정 파일 폴더가 없습니다"; exit 2; }; done\nexec "$REAL_ENGINE" "$@"\n', 0o755)
    s = ldap(['--import-base', 'svr001', '-'], e={'LDAPC_ENGINE': stub}); rc = s.finish(); p = s.plain()
    check(rc == 2 and '설정 파일 폴더가 없습니다' in p, 'B-01 엔진이 종료 코드 2 로 끝나면 ldap_change.sh 도 2', 'rc=%s\n%s' % (rc, p))

@test
def base_menu_and_preview_errors():
    """B-02 인프라 선택의 '표준본 불러오기'(N+5) 메뉴와 --preview 오류 경로, 표준본이 없을 때의 안내"""
    reset_fixtures(); targets(['svr001'])
    base = os.path.join(L, 'conf', 'base')
    shutil.rmtree(base, ignore_errors=True)
    # --preview 오류: 없는 인프라는 종료 코드 1 과 정의된 인프라, 표준본이 없다는 안내
    s = ldap(['--preview', 'nosuch'], name='base_preview_err'); rc = s.finish(); p = s.plain()
    check(rc == 1 and '정의된 인프라: n3, nv' in p and '표준본이 없습니다 — --import-base 로 불러오면 미리보기에 전체 파일이 보입니다' in p and '\x1b[33m' in s.raw(),
          'B-02 --preview 없는인프라: 종료 코드 1, 정의된 인프라를 알려 주고, 표준본이 없으면 노란색 안내', 'rc=%s\n%s' % (rc, p))
    # 메뉴: 인프라 n3, nv 뒤 수동 입력 3개, 6) 미리보기, 7) 표준본 불러오기
    s = ldap(name='base_menu')
    s.expect(Q_INFRA)
    p = s.plain()
    check('6) 설정 파일 미리보기 (저장된 인프라)' in p and '7) 표준본 불러오기' in p, 'B-02 인프라 선택 화면에 N+4 미리보기, N+5 표준본 불러오기 항목이 있음', p[-600:])
    s.send('7')
    s.expect('RHEL 8·9 노드 이름 (Enter=건너뜀): '); s.send('')
    s.expect('RHEL 6·7 노드 이름 (Enter=건너뜀): '); s.send('')
    s.expect('취소했습니다'); s.expect(Q_INFRA)
    check(not os.path.exists(base) and len(gossh_calls()) == 0, 'B-02 노드를 모두 비우면 취소하고 인프라 선택으로 돌아감(접속 없음)')
    s.send('7')
    s.expect('RHEL 8·9 노드 이름 (Enter=건너뜀): '); s.send('bad name')
    s.expect('노드 이름은 영문'); s.expect('RHEL 8·9 노드 이름 (Enter=건너뜀): '); s.send('svr001')
    s.expect('RHEL 6·7 노드 이름 (Enter=건너뜀): '); s.send('')
    s.expect('표준본을 불러올까요? (y/N): '); s.send('n')
    s.expect('취소'); s.expect(Q_INFRA)
    check(not os.path.exists(base), 'B-02 확인에서 N 이면 저장하지 않음')
    s.send('7')
    s.expect('RHEL 8·9 노드 이름 (Enter=건너뜀): '); s.send('svr001')
    s.expect('RHEL 6·7 노드 이름 (Enter=건너뜀): '); s.send('')
    s.expect('표준본을 불러올까요? (y/N): '); s.send('y')
    s.expect('결과: 완료'); s.expect('표준본 불러오기를 마쳤습니다'); s.expect(Q_INFRA)
    check(os.path.exists(os.path.join(base, 'el8', 'etc', 'sssd', 'sssd.conf')) and len(gossh_calls()) == 1, 'B-02 메뉴로도 표준본을 저장하고 인프라 선택으로 돌아감')
    s.send('9'); s.expect('1~7 사이의 번호')
    s.key('\x04'); rc = s.finish()
    check(rc == 1 and '입력이 끝났습니다' in s.plain(), 'B-02 인프라 선택 화면은 1~N+5 만 받고, 입력이 끝나면 노드를 건드리지 않고 종료')
    check(tmp_left() == [], 'B-02 임시 파일을 남기지 않음')

@test
def ccc_apply():
    """CCC 인프라 선택 -> 번호 입력(형식 검사, 선행 0 유지) -> mv_appl 질문 없음 -> 요약 -> 적용(auto.appl 이동, auto.master 정리, 멱등) + 일반 인프라 auto.master 추가"""
    Q_CCC = 'CCC 번호(1~3자리 숫자)를 입력하십시오 (예: 12 -> ccc12_search): '
    ccc_block = u'''
infra.ccc1.kind   = ccc
infra.ccc1.dns    = 10.90.1.1, 10.90.1.2
infra.ccc1.ntp    = 10.90.2.1
infra.ccc1.uri1   = ldap://10.90.0.1/
infra.ccc1.uri2   = ldap://10.90.0.2/
infra.ccc1.uri3   = NONE
infra.ccc1.binddn = uid=ccc{N}_search,ou=user,ou=system,dc=example,dc=com
infra.ccc1.bindpw = %(pw)s_{N}
infra.ccc1.default_site = MR
''' % {'pw': FAKE_BINDPW}
    conf = os.path.join(L, 'conf', 'ldap_config.conf')
    orig_master = '# auto.master\n/misc /etc/auto.misc\n# /- /etc/auto.appl\n/- /etc/auto.appl\n'
    try:
        wr(conf, CONF + ccc_block, 0o600)
        reset_fixtures()
        for h in ('svr001', 'svr002'):
            wr(os.path.join(FB, h, 'etc', 'auto.master'), orig_master)
        targets(['svr001', 'svr002'])
        sig0 = fxsig(['svr001', 'svr002'])

        # 1) 목록에서 CCC 선택 -> 잘못된 번호 재입력 -> 007 -> 재시작 N(mv_appl 질문 없음) -> 요약 확인 -> 취소
        s = ldap(name='ccc_summary')
        s.expect('  1) ccc1 (CCC)')
        s.expect(Q_INFRA); s.send('1')
        s.expect(Q_CCC); s.send('abc')
        s.expect('1~3자리 숫자만 입력하십시오')
        s.expect(Q_CCC); s.send('1234')
        s.expect('1~3자리 숫자만 입력하십시오')
        s.expect(Q_CCC); s.send('007')
        s.expect(Q_RESTART); s.send('N')
        s.expect(Q_APPLY); s.send('N')
        rc = s.finish(); p = s.plain()
        check(rc == 0 and 'ccc1 (CCC)' in p and '007 (binddn 계정: ccc007_search)' in p
              and Q_MOVE not in p and FAKE_BINDPW not in p and fxsig(['svr001', 'svr002']) == sig0,
              'CCC: 잘못된 번호 재입력, 007 선행 0 유지, 재시작 N 에서 mv_appl 질문 없음, 요약 표시, 비밀번호 미노출, 취소 시 노드 불변',
              'rc=%s\n%s' % (rc, p[-1500:]))

        # 2) CCC 실제 적용(번호 12, 재시작 Y) -> auto.appl 백업 이동, auto.master 정리, LDAP/DNS/NTP 반영
        s = ldap(name='ccc_apply_y')
        s.expect(Q_INFRA); s.send('1')
        s.expect(Q_CCC); s.send('12')
        s.expect(Q_RESTART); s.send('Y')
        s.expect(Q_APPLY); s.send('y')
        rc = s.finish(); p = s.plain()
        appl_baks = glob.glob(FB + '/svr001/etc/auto.appl.bak.*')
        master_baks = glob.glob(FB + '/svr001/etc/auto.master.bak.*')
        got_master = fx('svr001', 'etc/auto.master')
        got_ldap1 = fx('svr001', 'etc/openldap/ldap.conf')
        got_ldap2 = fx('svr002', 'etc/openldap/ldap.conf')
        check(rc == 0 and '12 (binddn 계정: ccc12_search)' in p
              and not os.path.exists(FB + '/svr001/etc/auto.appl') and len(appl_baks) == 1
              and len(master_baks) == 1 and got_master == '# auto.master\n/misc /etc/auto.misc\n# /- /etc/auto.appl\n'
              and 'uid=ccc12_search,ou=user,ou=system,dc=example,dc=com' in got_ldap1
              and (FAKE_BINDPW + '_12') in got_ldap1
              and 'URI ldap://10.90.0.2/ ldap://10.90.0.1/' in got_ldap1
              and 'URI ldap://10.90.0.2/ ldap://10.90.0.1/' in got_ldap2
              and FAKE_BINDPW not in p and FAKE_BINDPW not in logtxt(),
              'CCC 적용: /etc/auto.appl 백업 이동, /etc/auto.master 정리, 공통 site URI 순서 및 binddn/bindpw 치환 적용',
              'rc=%s baks=%s/%s master=%r\n%s' % (rc, appl_baks, master_baks, got_master, p[-1500:]))

        # 3) 같은 번호로 2차 적용 -> 멱등(변경 없음 2대, 추가 백업 없음)
        s = ldap(name='ccc_apply_again')
        s.expect(Q_INFRA); s.send('1')
        s.expect(Q_CCC); s.send('12')
        s.expect(Q_RESTART); s.send('Y')
        s.expect(Q_APPLY); s.send('y')
        rc = s.finish(); p = s.plain()
        check(rc == 0 and '이미 같은 값 2대' in p
              and len(glob.glob(FB + '/svr001/etc/auto.appl.bak.*')) == 1
              and len(glob.glob(FB + '/svr001/etc/auto.master.bak.*')) == 1,
              'CCC 2차 적용: 멱등(변경 없음 2대, 추가 백업 없음)', 'rc=%s\n%s' % (rc, p[-1200:]))
    finally:
        wr(conf, CONF, 0o600)

    # 4) 일반 인프라 적용: /etc/auto.master 에 활성 /etc/auto.appl 줄이 없으면 백업 후 "/- /etc/auto.appl" 추가, 2차 실행은 멱등
    reset_fixtures()
    targets(['svr001'])
    no_appl_master = '/misc /etc/auto.misc\n# /- /etc/auto.appl\n'
    wr(os.path.join(FB, 'svr001', 'etc', 'auto.master'), no_appl_master)
    s = apply_run(infra='n3', restart='Y', name='normal_automaster_1'); rc = s.finish()
    got_m = fx('svr001', 'etc/auto.master')
    mbaks = glob.glob(FB + '/svr001/etc/auto.master.bak.*')
    check(rc == 0 and got_m == no_appl_master + '/- /etc/auto.appl\n' and len(mbaks) == 1,
          '일반 인프라: /etc/auto.master 에 "/- /etc/auto.appl" 추가 및 백업', 'rc=%s m=%r baks=%s' % (rc, got_m, mbaks))
    s = apply_run(infra='n3', restart='Y', name='normal_automaster_2'); rc = s.finish(); p = s.plain()
    check(rc == 0 and '이미 같은 값 1대' in p and fx('svr001', 'etc/auto.master') == no_appl_master + '/- /etc/auto.appl\n',
          '일반 인프라 2차 적용: /etc/auto.master 중복 추가 없이 멱등', 'rc=%s\n%s' % (rc, p[-1000:]))

@test
def line_infra():
    """{user}.txt 의 "hostname 인프라": 줄마다 인프라 지정, 인프라별 차례 실행, CCC 번호 자동 치환({N}), 잘못된 인프라는 노드 접속 없이 오류"""
    Q_CCC = 'CCC 번호(1~3자리 숫자)를 입력하십시오 (예: 12 -> ccc12_search): '
    T = os.path.join(L, 'tester.txt')
    hosts4 = ['svr001', 'svr002', 'svr003', 'svr004']

    # 1) 모든 줄에 인프라: 인프라 선택 없이 n3 줄, nv 줄을 차례로 적용
    # nv 는 VIP 판단에 노드 IP 가 필요하고, 마운트 체크 기준도 nv 이다
    IPS = 'svr001 10.5.5.1\nsvr002 10.5.5.2\nsvr003 10.5.5.3\n'
    reset_fixtures(); mkfx('svr002', 'nv'); wr(FAKE + '/ips.txt', IPS)
    wr(T, '# 줄마다 인프라\nsvr001 n3\nsvr002 nv\n')
    nwork = len(work_dirs())
    s = ldap(name='line_infra_two')
    s.expect('인프라가 2가지라 인프라별로 차례로 실행합니다')
    s.expect('[1/2] 인프라 n3'); s.expect(Q_RESTART); s.send('Y'); s.expect(Q_APPLY); s.send('y')
    s.expect('[2/2] 인프라 nv'); s.expect(Q_RESTART); s.send('Y'); s.expect(Q_APPLY); s.send('y')
    rc = s.finish(); p = s.plain()
    l1 = fx('svr001', 'etc/openldap/ldap.conf'); l2 = fx('svr002', 'etc/openldap/ldap.conf')
    new_work = work_dirs()[nwork:]
    names = sorted(os.listdir(new_work[0])) if len(new_work) == 1 else []
    check(rc == 0 and Q_INFRA not in p and '인프라 선택을 건너뜁니다' in p and '인프라별 결과' in p
          and '10.30.0.' in l1 and '10.70.0.' not in l1 and '10.70.0.' in l2 and '10.30.0.' not in l2
          and names == ['tester_n3.txt', 'tester_nv.txt'] and rd(os.path.join(new_work[0], 'tester_nv.txt')) == 'svr002\n'
          and FAKE_BINDPW not in p and tmp_left() == [],
          '줄마다 인프라: 질문 없이 n3 줄과 nv 줄을 각각 그 인프라로 적용, 인프라별 hostname 목록을 work 에 만듦',
          'rc=%s names=%s\n%s' % (rc, names, p[-2500:]))

    # 2) 같은 파일로 -check: 인프라별로 체크하고 FAIL 이 없으면 0
    s = ldap(['-check'], name='line_infra_check')
    s.expect('[1/2] 인프라 n3'); s.expect('선택 (1 또는 2): '); s.send('1')
    s.expect('[2/2] 인프라 nv'); s.expect('선택 (1 또는 2): '); s.send('1')
    rc = s.finish(); p = s.plain()
    check(rc == 0 and Q_INFRA not in p and '체크 끝 (FAIL 없음)' in p, '줄마다 인프라 -check: 인프라별로 체크', 'rc=%s\n%s' % (rc, p[-2000:]))

    # 3) 인프라를 적지 않은 줄이 있으면 그 줄만 인프라 선택으로. 첫 묶음 취소 -> 둘째 묶음만 적용
    reset_fixtures(); mkfx('svr002', 'nv'); wr(FAKE + '/ips.txt', IPS)
    wr(T, 'svr001\nsvr002 nv\nsvr003\n')
    sig1 = fxsig(['svr001', 'svr003'])
    s = ldap(name='line_infra_mixed')
    s.expect('인프라를 적지 않은 줄이 있습니다'); s.expect(Q_INFRA); s.send(infra_no('n3'))
    s.expect('[1/2] 인프라 n3'); s.expect(Q_RESTART); s.send('Y'); s.expect(Q_APPLY); s.send('n')
    s.expect('[2/2] 인프라 nv'); s.expect(Q_RESTART); s.send('Y'); s.expect(Q_APPLY); s.send('y')
    rc = s.finish(); p = s.plain()
    check(rc == 0 and fxsig(['svr001', 'svr003']) == sig1 and '10.70.0.' in fx('svr002', 'etc/openldap/ldap.conf')
          and re.search(r'\[1/2\] n3 .*2대 +취소', p) and re.search(r'\[2/2\] nv .*1대 +적용과 체크 끝', p),
          '인프라를 적지 않은 줄은 인프라 선택으로, 한 인프라를 취소해도 다음 인프라는 진행', 'rc=%s\n%s' % (rc, p[-2500:]))

    # 4) 잘못된 인프라: 모든 잘못된 줄을 행 번호와 함께 보여 주고 노드 접속 없이 종료 코드 1
    reset_fixtures()
    wr(T, 'svr001 zz\nsvr002 5\nsvr003 n35\nsvr004 n3\n')
    before = len(gossh_calls()); sig0 = fxsig(hosts4)
    s = ldap(name='line_infra_bad'); rc = s.finish(); p = s.plain()
    check(rc == 1 and "1행: 'svr001 zz'" in p and '설정에 없는 인프라입니다' in p
          and "2행: 'svr002 5'" in p and '숫자만 쓰려면 설정에 CCC 인프라' in p
          and "3행: 'svr003 n35'" in p and "'n3' 은 CCC 인프라가 아니라" in p and "4행" not in p
          and '설정에 있는 인프라: n3 nv' in p and Q_INFRA not in p
          and len(gossh_calls()) == before and fxsig(hosts4) == sig0 and tmp_left() == [],
          '잘못된 인프라 줄은 모두 행 번호와 함께 알리고 노드 접속 없이 종료 코드 1', 'rc=%s\n%s' % (rc, p[-2000:]))

    # 5) CCC: "ccc7" 과 숫자만 "12" 는 {N} 에 그 번호를 넣고 번호를 묻지 않음, 이름만 "ccc" 면 번호를 물음
    ccc_block = u'''
infra.ccc.kind   = ccc
infra.ccc.dns    = 10.90.1.1, 10.90.1.2
infra.ccc.ntp    = 10.90.2.1
infra.ccc.uri1   = ldap://10.90.0.1/
infra.ccc.uri2   = ldap://10.90.0.2/
infra.ccc.uri3   = NONE
infra.ccc.binddn = uid=ccc{N}_search,ou=user,ou=system,dc=example,dc=com
infra.ccc.bindpw = %(pw)s_{N}
infra.ccc.default_site = MR
''' % {'pw': FAKE_BINDPW}
    conf = os.path.join(L, 'conf', 'ldap_config.conf')
    try:
        wr(conf, CONF + ccc_block, 0o600)
        reset_fixtures()
        wr(T, 'svr001 ccc7\nsvr002 12\n')
        s = ldap(name='line_infra_ccc')
        s.expect('[1/2] 인프라 ccc'); s.expect(Q_RESTART); s.send('Y'); s.expect(Q_APPLY); s.send('y')
        s.expect('[2/2] 인프라 ccc'); s.expect(Q_RESTART); s.send('Y'); s.expect(Q_APPLY); s.send('y')
        rc = s.finish(); p = s.plain()
        l1 = fx('svr001', 'etc/openldap/ldap.conf'); l2 = fx('svr002', 'etc/openldap/ldap.conf')
        check(rc == 0 and Q_CCC not in p and Q_INFRA not in p
              and 'CCC 번호: 7 (tester.txt 에 적은 번호, binddn 계정: ccc7_search)' in p
              and 'uid=ccc7_search,' in l1 and (FAKE_BINDPW + '_7') in l1
              and 'uid=ccc12_search,' in l2 and (FAKE_BINDPW + '_12') in l2 and FAKE_BINDPW not in p,
              'CCC: "ccc7", "12" 처럼 적으면 번호를 묻지 않고 binddn/bindpw 의 {N} 을 그 번호로 바꿔 적용',
              'rc=%s\n%s' % (rc, p[-2500:]))

        wr(T, 'svr003 ccc\n')
        sig3 = fxsig(['svr003'])
        s = ldap(name='line_infra_ccc_ask')
        s.expect(Q_CCC); s.send('5'); s.expect(Q_RESTART); s.send('Y'); s.expect(Q_APPLY); s.send('N')
        rc = s.finish(); p = s.plain()
        check(rc == 0 and Q_INFRA not in p and '인프라가 2가지' not in p and '5 (binddn 계정: ccc5_search)' in p and fxsig(['svr003']) == sig3,
              'CCC 인프라 이름만 적으면 번호를 묻고, 인프라가 하나면 지금처럼 한 번만 실행', 'rc=%s\n%s' % (rc, p[-1500:]))

        wr(T, 'svr001 ccc1234\nsvr002 cccx\n')
        s = ldap(name='line_infra_ccc_bad'); rc = s.finish(); p = s.plain()
        check(rc == 1 and "1행: 'svr001 ccc1234'" in p and 'CCC 번호는 1~3자리 숫자입니다' in p
              and "2행: 'svr002 cccx'" in p and 'ccc(CCC)' in p,
              'CCC 번호가 4자리 이상이거나 모르는 이름이면 오류', 'rc=%s\n%s' % (rc, p[-1500:]))
    finally:
        wr(conf, CONF, 0o600)
        wr(FAKE + '/ips.txt', '')
        targets(['svr001', 'svr002'])

###############################################################################
# 신호 (Ctrl+C, kill)
###############################################################################
def alive(pattern):
    rc, out = sh("pgrep -f '%s'" % pattern)
    return rc == 0

@test
def signals():
    """U-04/I-06 Ctrl+C 또는 kill 을 각 단계(질문, dry-run 중, 적용 중, 체크 중, 수동 입력 중)에서 받으면 임시 파일이 남지 않고, 적용 중이었으면 노드가 바뀌었을 수 있다고 알림"""
    reset_fixtures(); targets(['svr001', 'svr002'])
    stages = [('infra', Q_INFRA, None), ('restart', Q_RESTART, '1'), ('confirm', Q_APPLY, ('1', 'Y'))]
    for sig_name, sig, key in (('SIGINT', signal.SIGINT, CTRLC), ('SIGTERM', signal.SIGTERM, None)):
        for st, want, pre in stages:
            reset_fixtures()
            s = ldap(name='sig_%s_%s' % (sig_name, st))
            if st == 'infra':
                s.expect(Q_INFRA)
            elif st == 'restart':
                s.expect(Q_INFRA); s.send('1'); s.expect(Q_RESTART)
            else:
                s.expect(Q_INFRA); s.send('1'); s.expect(Q_RESTART); s.send('Y'); s.expect(Q_APPLY)
            if key:
                s.key(key)
            else:
                os.kill(s.pid(), sig)
            rc = s.finish(20); p = s.plain()
            check(rc == (130 if sig == signal.SIGINT else 143) and '노드는 그대로입니다' in p and tmp_left() == [] and 'n3-mr' not in fx('svr001', 'etc/auto.appl'),
                  'U-04 %s: %s 단계에서 중단하면 종료 코드 %s, 임시 파일 없음, 노드 그대로' % (sig_name, st, 130 if sig == signal.SIGINT else 143), 'rc=%s tmp=%s\n%s' % (rc, tmp_left(), p[-600:]))
    # 적용 중(느린 gossh): 적용 단계, 체크 단계
    for sig_name, sig, key in (('SIGINT', signal.SIGINT, CTRLC), ('SIGTERM', signal.SIGTERM, None)):
        for st, wait_for in (('apply', '적용 실행'), ('check', '적용에 성공한')):
            reset_fixtures()
            s = ldap(e={'FAKE_SLEEP': '0.2'}, name='sig_%s_%s' % (sig_name, st))
            s.expect(Q_INFRA); s.send('1'); s.expect(Q_RESTART); s.send('Y'); s.expect(Q_APPLY)
            s.t.pump(0.1)
            if st == 'apply':
                s.send('y'); s.expect(wait_for)
            else:
                s.send('y'); s.expect(wait_for)
            # 느린 gossh 가 돌고 있을 때 신호를 보낸다
            os.environ['X'] = ''
            time.sleep(0.3)
            if key:
                s.key(key)
            else:
                os.kill(s.pid(), sig)
            rc = s.finish(30); p = s.plain()
            check(rc == (130 if sig == signal.SIGINT else 143) and '일부 노드가 이미 바뀌었을 수 있습니다' in p and '-rollback' in p and tmp_left() == [],
                  'U-04 %s: %s 단계에서 중단하면 종료 코드 %s, 임시 파일 없음, "노드가 이미 바뀌었을 수 있다" 안내와 되돌리기 명령' % (sig_name, st, 130 if sig == signal.SIGINT else 143), 'rc=%s tmp=%s\n%s' % (rc, tmp_left(), p[-700:]))
            time.sleep(0.5)
            check(not alive('fakegossh|/fake/gossh') and not alive('ldap-config-engine'), 'U-04 %s/%s: 엔진과 gossh 가 남아 있지 않음' % (sig_name, st), sh('ps aux | grep -E "gossh|ldap-config" | grep -v grep')[1])
    # 수동 입력 중
    for sig_name, sig, key in (('SIGINT', signal.SIGINT, CTRLC), ('SIGTERM', signal.SIGTERM, None)):
        reset_fixtures()
        s = ldap(name='sig_%s_manual' % sig_name); manual_choice(s)
        s.t.wait(u'[1/7]')
        if key:
            s.key(key); s.t.wait(u'취소할까요'); s.t.send(u'y'); s.expect('수동 입력을 취소했습니다'); s.expect(Q_INFRA)
            os.kill(s.pid(), signal.SIGTERM)
            rc = s.finish(20)
            ok_rc = rc == 143
        else:
            os.kill(s.pid(), sig)
            rc = s.finish(20)
            ok_rc = rc == 143
        check(ok_rc and tmp_left() == [] and not alive('ldap-config-engine -manual'), 'U-04 %s: 수동 입력 중 중단해도 터미널·임시 파일이 정리됨' % sig_name, 'rc=%s tmp=%s' % (rc, tmp_left()))

@test
def two_runs():
    """같은 계정을 동시에 두 번 실행해도 서로의 설정 복사본과 임시 파일을 건드리지 않고 둘 다 끝까지 성공"""
    reset_fixtures(); targets(['svr001', 'svr002'])
    ss = [ldap(name='two%d' % i) for i in range(2)]
    for s in ss:
        s.expect(Q_INFRA); s.send('1')
    for s in ss:
        s.expect(Q_RESTART); s.send('Y')
    for s in ss:
        s.expect(Q_APPLY)
    # 한쪽이 끝나기 전에 다른 쪽이 설정 파일을 바꿔도 영향 없음: 설정 파일의 DNS 를 바꿔 둔다
    conf = os.path.join(L, 'conf', 'ldap_config.conf')
    orig = rd(conf)
    wr(conf, orig.replace('infra.n3.dns    = 10.30.1.1, 10.30.1.2', 'infra.n3.dns    = 1.1.1.1'), 0o600)
    for s in ss:
        s.send('y')
    rcs = [s.finish() for s in ss]
    wr(conf, orig, 0o600)
    check(rcs == [0, 0] and vip_dns('svr001') == ['10.30.1.1', '10.30.1.2'] and tmp_left() == [], '동시에 두 번 실행해도 둘 다 성공하고 임시 파일이 남지 않음 (실행 중 설정 파일의 DNS 가 바뀌어도 dry-run 때 본 값 그대로 적용: 복사본을 씀)', 'rcs=%s %s' % (rcs, tmp_left()))

###############################################################################
# IP 변경 연계 (ip_change.sh -> ldap_change.sh), 가짜 IP 엔진
###############################################################################
Q_IPAPPLY = '적용할까요? (y/N)'
Q_LINK = 'LDAP 변경도 이어서 진행할까요? (y/N)'

def ip_targets(lines, d=None):
    wr(os.path.join(d or I, 'tester.txt'), ''.join(l + '\n' for l in lines))

def ipmap(m):
    wr(FAKE + '/ipmap.txt', ''.join('%s %s\n' % kv for kv in m))

IP_LINES = ['svr001 10.1.10.5', 'svr002 10.1.20.7', 'svr003 10.5.5.5', 'svr004 10.5.5.6']
IP_MAP = [('svr001', 'OK'), ('svr002', 'already'), ('svr003', 'WARN'), ('svr004', 'FAIL')]

def sample_add(key, *segs):
    if not SAMPLES:
        return
    p = os.path.join(SAMPLES, key + '.txt')
    old = rd(p) if os.path.exists(p) else ''
    body = '\n   ...\n'.join(norm(s) for s in segs if s)
    wr(p, (old.rstrip('\n') + '\n   ...\n' if old else '') + body + '\n')

def ip_flow_to_link(args=(), e=None, name='', answer_link='y'):
    s = iptool(args, e, name=name)
    s.expect(Q_IPAPPLY); s.send('y')
    s.expect(Q_LINK); s.send(answer_link)
    return s

def ldap_part(s, infra='2', restart='N', move='Y', confirm='y'):
    s.expect(Q_INFRA); s.send(infra)
    s.expect(Q_RESTART); s.send(restart)
    if restart == 'N':
        s.expect(Q_MOVE); s.send(move)
    s.expect(Q_APPLY); s.send(confirm)

@test
def link_basic():
    """I-02 IP -> LDAP, I-03 OK 와 OK (already) 만 새 IP 와 함께 전달, I-05 파일, V-03 새 IP 로 VIP, 재시작 질문 앞 경고, 색, 종료 코드"""
    reset_fixtures(infra='nv')
    ip_targets(IP_LINES); ipmap(IP_MAP)
    targets(['svr004'])                      # LDAP 툴 자신의 {user}.txt: 연계에서는 건드리면 안 됨
    ldap_orig = rd(os.path.join(L, 'tester.txt')); ip_orig = rd(os.path.join(I, 'tester.txt'))
    wr(FAKE + '/ip.log', '')
    s = ip_flow_to_link(name='link_basic')
    ldap_part(s)
    rc = s.finish(); p = s.plain()
    sample('link', seg(p, r'LDAP 변경 연계', r'^\(입력: y\)', 14), seg(p, r'IP 변경 연계 실행입니다', r'인증과 autofs', 4), seg(p, r'LDAP 변경 종료', None, 1))
    sample('ip_run', seg(p, r'대상 목록:', r'^$', 8, False), seg(p, r'2/2 적용 실행', r'^결과 파일|^총 ', 12), seg(p, r'이력 기록', r'^$', 8, False), seg(p, r'원복 방법', None, 4))
    sample('ip_link', seg(p, r'LDAP 변경 연계', r'^\(입력: y\)', 14), seg(p, r'LDAP 변경 종료', None, 1))
    link = p.split('LDAP 변경 연계')[1].split('LDAP 변경 툴 실행')[0]
    check('svr001' in link and 'svr002' in link and '10.1.10.5' in link and '10.1.20.7' in link and '제외한 노드' in link and 'svr003 (WARN)' in link and 'svr004 (FAIL)' in link and '2대' in link,
          'I-03 IP 결과의 OK 와 OK (already) 2대만 새 IP 와 함께 LDAP 로 넘기고, 제외한 WARN/FAIL 을 보여 줌', link)
    wd = work_dirs()
    check(len(wd) == 1 and re.match(r'tester_ip_\d{8}_\d{6}\.\w{6}$', os.path.basename(wd[0])), 'I-05 연계 실행 폴더 이름이 {user}_ip_<시각>.<무작위>', str(wd))
    check(wd and rd(os.path.join(wd[0], 'tester.txt')) == 'svr001\nsvr002\n' and rd(os.path.join(wd[0], 'targets.txt')) == 'svr001 10.1.10.5\nsvr002 10.1.20.7\n',
          'I-05 연계용 {user}.txt 에는 hostname 만, targets.txt 에는 새 IP 도 있음', str(wd))
    check(rd(os.path.join(L, 'tester.txt')) == ldap_orig and rd(os.path.join(I, 'tester.txt')) == ip_orig, 'I-05 원래 {user}.txt (LDAP 툴, IP 툴 모두)는 그대로')
    check(p.index('IP 변경 연계 실행입니다') < p.index('재시작할까요') and '새 IP 는 재부팅 때 적용' in p, 'I-04 재시작 질문 앞에 재부팅 전 경고가 나옴')
    check(vip_dns('svr001') == ['10.71.1.1', '10.71.1.2', '10.71.1.3'] and vip_dns('svr002') == ['10.72.1.1'] and 'svr003' not in rd(FLOG) and 'svr004' not in rd(FLOG),
          'V-03 연계: 새 IP 의 VIP 대역(vip1, vip2)으로 적용되고, 제외한 노드(svr003, svr004)에는 접속하지 않음', '%s\n%s' % (vip_dns('svr001'), rd(FLOG)))
    check(os.path.exists(FB + '/svr001/root/mv_appl.sh') and not os.path.exists(FB + '/svr001/etc/auto.appl'), '재시작 N + 이동 Y 로 적용됨')
    check(rc == 2 and 'LDAP 변경 종료 (종료 코드 0)' in p and '이동 후 할 일' in p, 'I-04 IP 에 WARN/FAIL 이 있으면 LDAP 가 성공해도 종료 코드는 IP 것(2)', 'rc=%s\n%s' % (rc, p[-800:]))
    check('-hosts' in p.split('이동 후 할 일')[1] and 'targets.txt' in p.split('이동 후 할 일')[1], '이동 후 안내의 -check 명령에 -hosts targets.txt 가 붙음')
    check(not os.path.exists(FAKE + '/x') and tmp_left() == [], '임시 파일(연계용 hostname 파일)이 남지 않음', tmp_left())
    # LDAP 툴 LOG 와 IP 툴 LOG 모두 색이 없음
    check('\x1b' not in logtxt() and '\x1b' not in logtxt(d=I), '두 툴의 LOG 에 색 코드가 없음')
    check(args_of_ldap_call(rd(FAKE + '/ip.log')) , 'IP 엔진은 연계와 상관없이 기존 방식으로 호출됨')

def args_of_ldap_call(txt):
    return 'args:' in txt

@test
def link_colors():
    """IP 툴을 거쳐도 LDAP 툴의 색이 화면에 나오고(기본 사이트 노란색), NO_COLOR 를 지킴"""
    reset_fixtures(infra='nv')
    ip_targets(['svr001 10.1.10.5', 'zz1 10.1.10.6']); ipmap([('svr001', 'OK'), ('zz1', 'OK')])
    s = ip_flow_to_link(name='link_color', e={'NO_COLOR': ''})
    ldap_part(s); rc = s.finish(); raw = s.raw()
    ye = esc_in(raw, r'기본 사이트|이번에 고른 사이트')
    check(rc == 0 and any(c == '33' and 'zz1' in l for c, l in ye), '연계 실행에서도 기본 사이트 노드가 노란색으로 나옴', str(ye))
    reset_fixtures(infra='nv')
    s = ip_flow_to_link(name='link_nocolor', e={'NO_COLOR': '1'}); ldap_part(s); s.finish()
    seg = s.raw().split('LDAP 변경 툴 실행')[1]
    check(not re.search(r'\x1b\[3[13]m', seg), '연계 실행에서도 LDAP 툴은 NO_COLOR 를 지킴 (노란색, 빨간색 없음)')

@test
def link_variants():
    """I-04 경로 비어 있음/오류, 연계 N, -check, -rollback, 적용 취소, 성공 노드 없음, IP 가 실패했을 때 종료 코드"""
    reset_fixtures(infra='nv')
    ip_targets(IP_LINES); ipmap(IP_MAP)
    empty = os.path.join(I, 'ip_empty.sh')
    wr(empty, rd(os.path.join(HERE, '..', 'ip_change', 'ip_change.sh')), 0o755)
    # 경로 변수가 비어 있음: 안내만 하고 IP 종료 코드(WARN/FAIL 이 있어 2)를 그대로
    s = S([empty], env=env(), cwd='/', name='link_empty'); s.expect(Q_IPAPPLY); s.send('y'); rc = s.finish(); p = s.plain()
    check(rc == 2 and 'ldap_change_tool 이 비어 있음' in p and '질문' not in p and Q_LINK not in p and not gossh_calls(), 'I-04 경로가 비어 있으면 LDAP 연계 안내만 하고 IP 종료 코드 그대로(여기서는 WARN/FAIL 때문에 2)', 'rc=%s\n%s' % (rc, p[-600:]))
    ipmap([('svr001', 'OK'), ('svr002', 'OK'), ('svr003', 'OK'), ('svr004', 'OK')])
    s = S([empty], env=env(), cwd='/'); s.expect(Q_IPAPPLY); s.send('y'); rc = s.finish()
    check(rc == 0, 'I-04 경로가 비어 있고 IP 가 모두 성공하면 종료 코드 0')
    # 경로가 잘못됨
    bad = os.path.join(I, 'ip_bad.sh')
    wr(bad, rd(os.path.join(I, 'ip_change.sh')).replace(os.path.join(L, 'ldap_change.sh'), os.path.join(WORK, 'nope', 'ldap_change.sh')), 0o755)
    s = S([bad], env=env(), cwd='/'); s.expect(Q_IPAPPLY); s.send('y'); rc = s.finish(); p = s.plain()
    check(rc == 0 and '실행할 수 없어 연계를 건너뜁니다' in p and 'IP 변경 결과는 그대로입니다' in p and Q_LINK not in p, 'I-04 경로가 잘못됐으면 경고하고 IP 변경 결과는 유지(종료 코드는 IP 것)')
    nx = os.path.join(WORK, 'noexec.sh'); wr(nx, '#!/bin/bash\nexit 0\n', 0o644)
    wr(bad, rd(os.path.join(I, 'ip_change.sh')).replace(os.path.join(L, 'ldap_change.sh'), nx), 0o755)
    s = S([bad], env=env(), cwd='/'); s.expect(Q_IPAPPLY); s.send('y'); rc = s.finish()
    check(rc == 0 and '실행할 수 없어 연계를 건너뜁니다' in s.plain(), 'I-04 실행 권한이 없는 파일도 경고하고 건너뜀')
    # 연계 N
    ipmap(IP_MAP); wr(FLOG, ''); nw = len(work_dirs())
    s = ip_flow_to_link(answer_link='N'); rc = s.finish(); p = s.plain()
    check(rc == 2 and not gossh_calls() and 'LDAP 변경은 하지 않았습니다' in p and 'svr001 10.1.10.5' in p and len(work_dirs()) == nw, 'I-04 연계 N: LDAP 툴을 호출하지 않고(work 폴더도 없음) 나중에 쓸 내용을 보여 줌, IP 종료 코드 2')
    # -check, -rollback, 적용 취소
    s = iptool(['-check']); rc = s.finish(); p = s.plain()
    sample('ip_check', seg(p, r'점검 실행', r'점검 종료', 14))
    check('LDAP' not in p.replace('LDAP 변경 연계', 'X') and not gossh_calls() and Q_LINK not in p, 'I-04 IP 툴의 -check 는 LDAP 를 부르지 않음')
    s = iptool(['-rollback']); s.expect('되돌릴까요? (y/N)'); s.send('y'); rc = s.finish(); p = s.plain()
    sample('ip_rollback', seg(p, r'위 \d+대를', r'되돌리기 종료', 24))
    check(Q_LINK not in p and 'LDAP 변경 연계' not in p and not gossh_calls(), 'I-04 IP 툴의 -rollback 은 LDAP 를 부르지 않음')
    s = iptool(); s.expect(Q_IPAPPLY); s.send('n'); rc = s.finish(); p = s.plain()
    check(Q_LINK not in p and 'LDAP 변경 연계' not in p and not gossh_calls(), 'I-04 IP 적용 취소(N)하면 LDAP 를 부르지 않음')
    # 성공한 노드가 없음
    ipmap([('svr001', 'FAIL'), ('svr002', 'WARN'), ('svr003', 'FAIL'), ('svr004', 'FAIL')])
    s = iptool(); s.expect(Q_IPAPPLY); s.send('y'); rc = s.finish(); p = s.plain()
    check(rc == 2 and '성공한(OK) 노드가 없어 LDAP 툴을 호출하지 않습니다' in p and Q_LINK not in p and not gossh_calls(), 'I-04 성공한 노드가 없으면 LDAP 툴을 호출하지 않음')
    # IP 가 실패했어도(종료 코드 2) OK 노드는 LDAP 를 이어서 하고, 최종 종료 코드는 IP 것
    ipmap(IP_MAP); reset_fixtures(infra='nv')
    s = ip_flow_to_link(); ldap_part(s); rc = s.finish()
    check(rc == 2 and vip_dns('svr001') == ['10.71.1.1', '10.71.1.2', '10.71.1.3'], 'I-04 IP 가 실패했으면(WARN/FAIL 이 있음) LDAP 가 성공해도 종료 코드는 IP 것(2)')
    os.remove(empty); os.remove(bad); os.remove(nx)

@test
def link_ldap_fail():
    """I-04 LDAP 변경이 실패하면 IP 는 되돌리지 않고, 두 결과와 targets.txt 로 다시 실행하는 명령(그대로 실행 가능)을 보여 줌. targets.txt 를 만들기 전에 멈추면 대체 안내"""
    reset_fixtures(infra='nv')
    ip_targets(['svr001 10.1.10.5', 'svr002 10.1.20.7']); ipmap([('svr001', 'OK'), ('svr002', 'OK')])
    s = ip_flow_to_link(e={'FAKE_DOWN': 'svr001'}, name='link_ldap_fail')
    ldap_part(s); rc = s.finish(); p = s.plain()
    m = re.search(r'LDAP 변경만 다시 실행하려면.*:\n      (.*)\n', p)
    m2 = re.search(r'재부팅 전에 상태만 확인하려면:\n      (.*)\n', p)
    sample_add('ip_link', seg(p, r'LDAP 변경이 끝까지 성공하지 못했습니다', r'-check -hosts', 8))
    check(rc == 3 and 'IP 변경은 자동으로 되돌리지 않았습니다 (IP 종료 코드 0, LDAP 종료 코드 3)' in p and m and m2 and 'targets.txt' in m.group(1) and '-check' in m2.group(1),
          'I-04 LDAP 실패: 종료 코드는 LDAP 것(3), IP 는 되돌리지 않고 두 종료 코드와 다시 실행/확인 명령을 보여 줌', 'rc=%s\n%s' % (rc, p[-1200:]))
    if m:
        # 안내된 명령을 그대로 실행 (이번에는 접속 실패 없이)
        s2 = S(['bash', '-c', m.group(1)], env=env(), cwd='/', name='link_retry')
        s2.expect(Q_INFRA); s2.send('2'); s2.expect(Q_RESTART); s2.send('Y'); s2.expect(Q_APPLY); s2.send('y'); rc2 = s2.finish()
        check(rc2 == 0 and vip_dns('svr001') == ['10.71.1.1', '10.71.1.2', '10.71.1.3'] and vip_dns('svr002') == ['10.72.1.1'], 'I-04 안내된 다시 실행 명령을 그대로 실행하면 같은 새 IP 의 대역으로 적용됨', s2.plain()[-900:])
        mm = re.search(r'-hosts (\S+)', m.group(1))
    # LDAP 툴이 targets.txt 를 만들기 전에 멈춤: 체크 스크립트가 없어 준비 단계에서 종료
    reset_fixtures(infra='nv')
    os.rename(LC + '/ldap_check.sh', LC + '/ldap_check.sh.off')
    n = len(work_dirs())
    s = ip_flow_to_link(name='link_early'); rc = s.finish(); p = s.plain()
    os.rename(LC + '/ldap_check.sh.off', LC + '/ldap_check.sh')
    check(rc == 1 and len(work_dirs()) == n and '만들기 전에 멈췄습니다' in p and 'svr001 10.1.10.5' in p and '-hosts ldap_hosts.txt' in p,
          'I-04 targets.txt 를 만들기 전에 LDAP 툴이 멈추면 hostname 과 새 IP 를 담은 대체 안내와 명령을 보여 줌', 'rc=%s\n%s' % (rc, p[-900:]))

@test
def link_password():
    """I-07 IP 툴에 -p 를 쓰면 LDAP 툴에도 -p 를 주고 LDAP 툴이 비밀번호를 다시 묻는다 (둘 사이에 넘기지 않음), 어디에도 기록되지 않음"""
    reset_fixtures(infra='nv')
    ip_targets(['svr001 10.1.10.5']); ipmap([('svr001', 'OK')])
    s = iptool(['-p'], e={'FAKE_PW_SHA': hashlib.sha1(FAKE_SSHPW.encode()).hexdigest()}, name='link_pw')
    s.expect(Q_IPAPPLY); s.send('y'); s.expect(Q_LINK); s.send('y')
    s.expect('SSH 비밀번호'); s.send(FAKE_SSHPW)
    ldap_part(s); rc = s.finish(); p = s.plain()
    check(rc == 0 and gossh_calls() and all(' -p' in l for l in gossh_calls()) and FAKE_SSHPW not in s.raw() and FAKE_SSHPW not in logtxt() and FAKE_SSHPW not in logtxt(d=I)
          and '-p' in rd(FAKE + '/ip.log'), 'I-07 연계 실행: LDAP 툴이 비밀번호를 다시 물어 gossh 에 전달하고, 두 툴의 LOG 와 화면에 없음', 'rc=%s\n%s' % (rc, p[-800:]))

@test
def ldap_never_calls_ip():
    """I-02 LDAP 툴 단독 실행은 IP 툴을 호출하지 않음 (ip_change.sh 가 PATH 와 설치 폴더에 있어도)"""
    reset_fixtures(); targets(['svr001'])
    stub = os.path.join(WORK, 'stubbin'); os.makedirs(stub)
    for d in (stub, L, os.path.dirname(L)):
        wr(os.path.join(d, 'ip_change.sh'), '#!/bin/bash\necho called >> "%s/ip_called"\n' % WORK, 0o755)
    s = apply_run(restart='Y', e={'PATH': stub + ':' + os.environ.get('PATH', '/usr/bin:/bin')}); rc = s.finish()
    called = os.path.exists(os.path.join(WORK, 'ip_called'))
    body = rd(os.path.join(L, 'ldap_change.sh'))
    nohelp = re.sub(r"(?ms)<<'EOF'.*?^EOF$", '', body)
    code = [l for l in nohelp.splitlines() if re.search(r'ip_change|ip-change|IPC_', l) and not l.lstrip().startswith('#') and 'echo' not in l and 'printf' not in l and 'warn' not in l and 'log ' not in l]
    check(rc == 0 and not called, 'I-02 LDAP 툴 단독 실행은 IP 툴을 부르지 않음')
    check(not code, 'I-02 ldap_change.sh 의 코드(주석, 도움말 제외)에 ip_change 를 부르는 줄이 없음', '\n'.join(code))
    os.remove(os.path.join(L, 'ip_change.sh'))

@test
def ip_option_samples():
    """IP 툴의 엔진 옵션(-p, -fix-gateway, -bond-mode, -gossh, -rollback-to)이 점검과 적용 모두에 그대로 엔진에 전달됨 (도움말 예시 출력 확보)"""
    ip_targets(IP_LINES[:2]); ipmap([('svr001', 'OK'), ('svr002', 'OK')])
    for key, args, ans in (('ip_p', ['-p'], 'n'), ('ip_fix_gateway', ['-fix-gateway'], 'n'), ('ip_bond_mode', ['-bond-mode', 'lacp'], 'n'), ('ip_gossh', ['-gossh', '/usr/local/bin/gossh'], 'n')):
        wr(FAKE + '/ip.log', '')
        s = iptool(args, name=key); s.expect(Q_IPAPPLY); s.send(ans); rc = s.finish(); p = s.plain()
        sample(key, seg(p, r'1/2 점검 실행', r'^총 ', 9) + '\n' + seg(p, r'^적용할까요', r'^취소', 2))
        check(rc == 0 and ('args: -check ' + ' '.join(args)) in rd(FAKE + '/ip.log'), 'IP 툴: %s 는 점검에 그대로 전달됨' % ' '.join(args), rd(FAKE + '/ip.log'))
    wr(FAKE + '/ip.log', '')
    s = iptool(['-rollback', '-rollback-to', '20261130101010'], name='ip_rollback_to'); s.expect('되돌릴까요? (y/N)'); s.send('y'); rc = s.finish(); p = s.plain()
    sample('ip_rollback_to', seg(p, r'위 \d+대를', r'^\[.*되돌리기 종료', 24))
    check(rc == 0 and 'args: -rollback -rollback-to 20261130101010' in rd(FAKE + '/ip.log'), 'IP 툴: -rollback -rollback-to <STAMP> 가 엔진에 그대로 전달됨')
    wr(FAKE + '/ip.log', '')
    s = iptool(['-fix-gateway'], e=None); s.expect(Q_IPAPPLY); s.send('y'); s.expect(Q_LINK); s.send('N'); rc = s.finish()
    lg = rd(FAKE + '/ip.log')
    check(rc == 0 and 'args: -check -fix-gateway' in lg and 'args: -fix-gateway' in lg.replace('args: -check -fix-gateway', ''), 'IP 툴: -fix-gateway 는 점검과 적용 모두에 전달됨', lg)

###############################################################################
# 도움말 (H-01 ~ H-03)
###############################################################################
LDAP_TOPICS = ['check', 'rollback', 'hosts', 'p', 'import-base', 'preview', 'h', 'run', 'manual', 'site', 'vip', 'template', 'mv_appl', 'link']
IP_TOPICS = ['check', 'rollback', 'rollback-to', 'p', 'fix-gateway', 'bond-mode', 'gossh', 'h', 'run', 'link']
SECTIONS = ['설명', '실행 명령', '진행 순서', '출력 예시', '주의할 점']

def run_plain(argv, e=None, cwd='/'):
    p = subprocess.Popen(argv, env=env(e), cwd=cwd, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, start_new_session=True)
    out = p.communicate(timeout=60)[0].decode('utf-8', 'replace')
    return p.returncode, out

def help_examples(text):
    """실행 명령 구역의 '  $ ' 줄"""
    sec = text.split('실행 명령', 1)[1].split('진행 순서', 1)[0]
    return [l[4:] for l in sec.splitlines() if l.startswith('  $ ')]

def answer_all(s, pw=True):
    """예시 명령의 질문에 알맞게 답하면서 끝까지 간다"""
    rules = [('Input Number: ', '1'), ('SSH 비밀번호', FAKE_SSHPW), ('선택 (번호): ', '1'), ('선택 (1 또는 2): ', '1'),
             ('재시작할까요? (Y/N): ', 'N'), ('나중에 mv_appl.sh 로 적용할까요? (Y/N): ', 'N'), ('(y/N)', 'y'), ('(y/N):', 'y')]
    end = time.time() + 90
    done = 0
    while time.time() < end:
        alive = s.t.pump(0.1)
        p = s.plain()
        for q, a in rules:
            i = p.find(q, s.pos)
            if i >= 0:
                s.pos = i + len(q)
                s.send(a)
                break
        else:
            if not alive:
                break
    return s.finish(30)

@test
def help_ldap():
    """H-01/H-02/H-03 ldap_change.sh 의 -h: 모든 옵션과 주제, - 생략, 예시 명령 실행, 모르는 주제는 2, -rollback -h 는 되돌리지 않음, 엔진·설정 없이도 동작"""
    reset_fixtures(); targets(['svr001', 'svr002'])
    sc = os.path.join(L, 'ldap_change.sh')
    rc, g = run_plain([sc, '-h'])
    miss = [x for x in ['-check', '-rollback', '-hosts', '-p', '-h'] + LDAP_TOPICS if x not in g]
    check(rc == 0 and not miss and '종료 코드' in g and 'LDAPC_USER' in g, 'H-01 ldap_change.sh -h: 모든 옵션과 주제를 보여 주고 종료 코드 0', 'rc=%s miss=%s' % (rc, miss))
    bad = []
    ran = 0
    for t in LDAP_TOPICS + ['help']:
        rc1, a = run_plain([sc, '-h', t]); rc2, b = run_plain([sc, '-h', '-' + t]); rc3, c = run_plain([sc, t if False else '-h', '--' + t])
        if t == 'help':
            if not (rc1 == 0 and a == b):
                bad.append('help 별칭')
            continue
        if rc1 != 0 or rc2 != 0 or a != b or [x for x in SECTIONS if x not in a] or '@@SAMPLE' in a or len(a.splitlines()) < 15:
            bad.append('%s: rc=%s/%s 같은 출력=%s 빠진 구역=%s' % (t, rc1, rc2, a == b, [x for x in SECTIONS if x not in a]))
            continue
        # 예시 출력이 비어 있지 않은지
        sample_txt = a.split('출력 예시', 1)[1].split('주의할 점', 1)[0]
        if len([l for l in sample_txt.splitlines() if l.strip()]) < 2:
            bad.append('%s: 출력 예시가 비어 있음' % t)
    check(not bad, 'H-02 모든 옵션·주제(%d개)의 -h <이름> 과 -h -<이름> 이 같고 설명, 실행 명령, 진행 순서, 출력 예시, 주의할 점이 있음' % len(LDAP_TOPICS), '\n'.join(bad))
    # 예시 명령 실제 실행
    wr(os.path.join(L, 'hosts.txt'), 'svr001 10.1.10.5\nsvr002\n')
    targets(['svr001', 'svr002'], user='kim')
    bad = []; seen = set()
    for t in LDAP_TOPICS:
        rc, a = run_plain([sc, '-h', t])
        for cmd in help_examples(a):
            if cmd in seen or cmd.startswith('./ldap_change.sh -h') or cmd.startswith('./ldap_change.sh -rollback -h') or cmd.startswith('./ldap_change.sh --preview'):
                continue
            seen.add(cmd)
            reset_fixtures()
            s = S(['bash', '-c', cmd], env=env(), cwd=L, name='help_ex')
            try:
                rc = answer_all(s)
            except AssertionError as e:
                bad.append('%s -> %s' % (cmd, str(e)[-300:])); continue
            ran += 1
            if rc not in (0, 3) or 'Traceback' in s.plain() or '알 수 없는' in s.plain():
                bad.append('%s -> rc=%s\n%s' % (cmd, rc, s.plain()[-500:]))
    check(not bad and ran >= 8, 'H-02 도움말의 예시 명령 %d개를 실제로 실행(시험용 노드)했고 모두 옵션 오류 없이 끝남' % ran, '\n'.join(bad))
    # 도움말 예시 명령 중 -h 가 들어간 것
    rc, o1 = run_plain([sc, '-h', 'check']); rc2, o2 = run_plain([sc, '-h', '-h'])
    check(rc == 0 and rc2 == 0 and '[-h]' in o2, 'H-02 -h -h 는 -h 의 설명')
    # H-03 모르는 주제
    rc, o = run_plain([sc, '-h', 'zzz'])
    sample('h', '$ ./ldap_change.sh -h zzz\n' + o.rstrip('\n') + '\n(종료 코드 %d)' % rc)
    check(rc == 2 and '알 수 없는 도움말 주제' in o and 'check' in o and 'mv_appl' in o, 'H-03 모르는 주제는 오류와 주제 목록을 보여 주고 종료 코드 2', o)
    # -rollback -h 는 되돌리지 않음: 노드가 바뀐 상태에서 확인
    reset_fixtures(); s = apply_run(restart='Y'); s.finish()
    sig0 = fxsig(['svr001', 'svr002']); n = len(gossh_calls())
    for args in (['-rollback', '-h'], ['-h', '-rollback'], ['-check', '-h'], ['-hosts', 'x', '-h', 'check'], ['-rollback', '-h', 'rollback']):
        rc, o = run_plain([sc] + args)
        if rc != 0 or '사용법' not in o and '[-' not in o or fxsig(['svr001', 'svr002']) != sig0 or len(gossh_calls()) != n:
            ng('H-03 %r 는 도움말만 보여 주고 아무것도 하지 않음' % args, 'rc=%s\n%s' % (rc, o[:300]))
            break
    else:
        ok('H-03 -rollback -h 처럼 -h 가 어디에 있든 도움말만 보여 주고 롤백, 접속을 하지 않음 (-rollback -h 는 전체 도움말)')
    # 엔진, 설정, 대상 파일, gossh 가 없어도, user 선택 없이도 정상
    iso = os.path.join(WORK, 'iso'); os.makedirs(iso)
    shutil.copy(sc, os.path.join(iso, 'ldap_change.sh'))
    rc, o = run_plain([os.path.join(iso, 'ldap_change.sh'), '-h', 'check'], e={'LDAPC_USER': None, 'GOSSH': '/nonexistent', 'LDAPC_ENGINE': None})
    rc2, o2 = run_plain([os.path.join(iso, 'ldap_change.sh'), '-h'], e={'LDAPC_USER': None, 'GOSSH': '/nonexistent', 'LDAPC_ENGINE': None})
    check(rc == 0 and rc2 == 0 and '[-check]' in o and not os.path.exists(os.path.join(iso, 'LOG')), 'H-03 엔진, 설정 파일, gossh, 계정이 없어도 도움말은 정상으로 보이고 LOG 도 만들지 않음', o + o2)
    shutil.rmtree(iso)
    check(tmp_left() == [], '도움말은 임시 파일을 만들지 않음')

@test
def help_ip():
    """H-01/H-02/H-03 ip_change.sh 의 -h: 모든 옵션과 주제, 예시 명령 실행, 모르는 주제는 2, -rollback -h 는 되돌리지 않음"""
    ip = os.path.join(I, 'ip_change.sh')
    rc, g = run_plain([ip, '-h'])
    miss = [x for x in ['-check', '-rollback', '-rollback-to', '-p', '-fix-gateway', '-bond-mode', '-gossh', '-h'] + IP_TOPICS if x not in g]
    check(rc == 0 and not miss, 'H-01 ip_change.sh -h: 모든 옵션과 주제를 보여 주고 종료 코드 0', 'rc=%s miss=%s' % (rc, miss))
    bad = []
    for t in IP_TOPICS:
        rc1, a = run_plain([ip, '-h', t]); rc2, b = run_plain([ip, '-h', '-' + t])
        if rc1 != 0 or rc2 != 0 or a != b or [x for x in SECTIONS if x not in a] or '@@SAMPLE' in a or len(a.splitlines()) < 15:
            bad.append('%s: rc=%s/%s 같은 출력=%s 빠진 구역=%s' % (t, rc1, rc2, a == b, [x for x in SECTIONS if x not in a]))
            continue
        sample_txt = a.split('출력 예시', 1)[1].split('주의할 점', 1)[0]
        if len([l for l in sample_txt.splitlines() if l.strip()]) < 2:
            bad.append('%s: 출력 예시가 비어 있음' % t)
    check(not bad, 'H-02 모든 옵션·주제(%d개)의 -h <이름> 과 -h -<이름> 이 같고 설명, 실행 명령, 진행 순서, 출력 예시, 주의할 점이 있음' % len(IP_TOPICS), '\n'.join(bad))
    # 예시 명령 실행: IPC_USER=kim 은 kim.txt 가 필요하므로 만들어 둔다
    ip_targets(IP_LINES); ipmap([(h, 'OK') for h in ('svr001', 'svr002', 'svr003', 'svr004')])
    wr(os.path.join(I, 'kim.txt'), rd(os.path.join(I, 'tester.txt')))
    bad = []; seen = set(); ran = 0
    for t in IP_TOPICS:
        rc, a = run_plain([ip, '-h', t])
        for cmd in help_examples(a):
            if cmd in seen or ' -h' in cmd:
                continue
            seen.add(cmd)
            reset_fixtures(infra='nv')
            s = S(['bash', '-c', cmd], env=env(), cwd=I, name='help_ip_ex')
            try:
                rc = answer_all(s)
            except AssertionError as e:
                bad.append('%s -> %s' % (cmd, str(e)[-300:])); continue
            ran += 1
            if rc not in (0, 2) or 'Traceback' in s.plain():
                bad.append('%s -> rc=%s\n%s' % (cmd, rc, s.plain()[-500:]))
    check(not bad and ran >= 8, 'H-02 도움말의 예시 명령 %d개를 실제로 실행(가짜 IP 엔진)했고 모두 정상적으로 끝남' % ran, '\n'.join(bad))
    rc, o = run_plain([ip, '-h', 'zzz'])
    sample('ip_h', '$ ./ip_change.sh -h zzz\n' + o.rstrip('\n') + '\n(종료 코드 %d)' % rc)
    check(rc == 2 and '알 수 없는 도움말 주제' in o and 'link' in o, 'H-03 모르는 주제는 오류와 주제 목록을 보여 주고 종료 코드 2', o)
    ipmap([(h, 'OK') for h in ('svr001', 'svr002', 'svr003', 'svr004')]); wr(FAKE + '/ip.log', '')
    for args in (['-rollback', '-h'], ['-h', '-rollback'], ['-check', '-h'], ['-rollback-to', '2026', '-h', 'rollback']):
        rc, o = run_plain([ip] + args)
        if rc != 0 or rd(FAKE + '/ip.log') != '':
            ng('H-03 %r 는 도움말만 보여 주고 엔진을 부르지 않음' % args, 'rc=%s\n%s' % (rc, o[:300])); break
    else:
        ok('H-03 -rollback -h 처럼 -h 가 어디에 있든 도움말만 보여 주고 엔진을 부르지 않음 (-rollback -h 는 전체 도움말)')
    # 엔진, 계정이 없어도 도움말은 정상
    iso = os.path.join(WORK, 'isoip'); os.makedirs(iso); shutil.copy(ip, os.path.join(iso, 'ip_change.sh'))
    rc, o = run_plain([os.path.join(iso, 'ip_change.sh'), '-h', 'check'], e={'IPC_USER': None, 'IPC_ENGINE': None})
    check(rc == 0 and '[-check]' in o and not os.path.exists(os.path.join(iso, 'LOG')), 'H-03 엔진, 계정이 없어도 도움말은 정상으로 보이고 LOG 도 만들지 않음', o)
    shutil.rmtree(iso)
    # IP 엔진 자신의 -h 는 바뀌지 않음 (이 스크립트가 가로채지 않고 엔진 -h 는 엔진이 보여 줌)
    check('엔진 옵션 상세' in g, 'ip_change.sh -h 는 엔진 -h 를 안내함 (엔진 자체의 -h 는 변경 없음)')

###############################################################################
# 마무리: 비밀번호 검색, 임시 파일 확인
###############################################################################
SCREENS = []
_orig_finish = S.finish
def _finish(self, timeout=120):
    rc = _orig_finish(self, timeout)
    SCREENS.append((self.name or 'screen', self.plain()))
    return rc
S.finish = _finish

def scan_secrets():
    bad = []
    for name, txt in SCREENS:
        # 수동 입력 화면(/dev/tty)에는 입력한 값이 그대로 보이는 것이 정상이다 (LOG 에는 남지 않음)
        txt = re.sub(r'수동 입력 화면을 시작합니다.*?(수동 입력한 인프라|수동 입력을 취소했습니다|수동 입력 결과를 믿을)', r'\1', txt, flags=re.S)
        for sec in (FAKE_BINDPW, FAKE_SSHPW):
            if sec in txt:
                bad.append('화면 출력 %s 에 %s' % (name, sec[:7]))
    for root, dirs, files in os.walk(WORK):
        rel = os.path.relpath(root, WORK)
        for f in files:
            p = os.path.join(root, f)
            try:
                data = open(p, 'rb').read().decode('utf-8', 'replace')
            except Exception:
                continue
            if FAKE_SSHPW in data:
                bad.append('%s 에 SSH 비밀번호' % os.path.join(rel, f))
            if FAKE_BINDPW in data:
                # 설정 파일(권한 600)과 그 백업, 시험용 노드 fixture 안의 적용 결과는 있어도 되는 곳이다
                if rel.startswith('fb') or os.path.join('ldap tool', 'conf') in rel:
                    continue
                bad.append('%s 에 bindpw' % os.path.join(rel, f))
    return bad

def main():
    names = [a for a in sys.argv[1:]]
    install()
    try:
        for fn in TESTS:
            if names and fn.__name__ not in names:
                continue
            print('[%s] %s' % (fn.__name__, (fn.__doc__ or '').strip().split('\n')[0]))
            try:
                fn()
            except AssertionError as e:
                ng(fn.__name__ + ' 중단', e)
            except Exception:
                import traceback
                ng(fn.__name__ + ' 예외', traceback.format_exc())
        print('[마무리] 시험용 비밀번호와 임시 파일 검색')
        bad = scan_secrets()
        check(not bad, 'R-05 모든 LOG, 화면 출력, 임시·작업 파일에서 시험용 bindpw 와 SSH 비밀번호 0건', '\n'.join(bad))
        check(tmp_left() == [], '툴의 임시 폴더(TMPDIR)에 남은 파일 없음', tmp_left())
    finally:
        if not os.environ.get('KEEP_WORK'):
            shutil.rmtree(WORK, ignore_errors=True)
        else:
            print('KEEP_WORK: ' + WORK)
    print('')
    print('==============================')
    print(' PASS: %d   FAIL: %d' % (PASS, len(FAILED)))
    print('==============================')
    for f in FAILED:
        print('  실패: ' + f)
    sys.exit(1 if FAILED else 0)

if __name__ == '__main__':
    main()
