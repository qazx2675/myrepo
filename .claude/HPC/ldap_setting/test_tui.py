# -*- coding: utf-8 -*-
# test_tui.sh 가 실행하는 시험 본체 (Python 3.6 표준 라이브러리만 사용).
# 빌드한 엔진을 실제 PTY 에서 실행하고, 화면에 나온 글자를 보면서 키를 보낸다.
# 모든 파일은 시험용 폴더에만 만들고, 주소와 비밀번호는 모두 시험용 값이다.
from __future__ import print_function
import glob, io, os, random, re, shutil, signal, subprocess, sys, tempfile, time, traceback

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, 'testdata'))
from ptyterm import Term

ENGINE = os.environ.get('ENGINE', os.path.join(HERE, 'bin', 'ldap-config-engine'))
CHECK = os.environ.get('CHECK', os.path.join(HERE, '..', 'ldap_check', 'ldap_check.sh'))
MARK = u'TESTpw_zQ7'                       # 시험용 bindpw 에 넣어 새어 나갔는지 찾는 글자
PW = MARK + u'=#\'"$&<{dns1}'
SUF = u'ou=user,ou=system,dc=example,dc=com'
ENTER, ESC, UP, DOWN, CTRLC = u'\r', u'\x1b', u'\x1b[A', u'\x1b[B', u'\x03'
WORK = tempfile.mkdtemp(prefix='ipldap-tui-')

BLANK = u''.join(u'site.%s.uri_order =\n' % s for s in ('MR', 'DSR-B', 'DSR-C', 'HPC'))
BASE = u'''infra.base.uri1 = ldap://10.9.0.1/
infra.base.uri2 = ldap://10.9.0.2/
infra.base.uri3 = ldap://10.9.0.3/
infra.base.binddn = uid=basesvc,%s
infra.base.bindpw = TEST_base
infra.base.dns = 10.9.1.1, 10.9.1.2
infra.base.ntp = 10.9.2.1
infra.base.default_site = %%s
''' % SUF
TMPL = u'''
# 양식 주석
@template /etc/ntp.conf
site.MR.uri_order =
server {ntp1}
@end
@template /etc/resolv.conf infra=base
# 전용 양식
nameserver {dns1}
nameserver {dns2}
@end
# 마지막 주석
'''
# FULL: 기준 인프라의 사이트 이름(a1, a2)이 실제와 다르고 전용 순서, VIP, 전용 양식이 있다. 공통 순서는 비어 있다.
FULL = u'# 시험용 설정\n' + BLANK + u's4.enabled = false\n' + BASE % u'a1' + u'''infra.base.vip.v1.net = 10.9.10.0/24
infra.base.vip.v1.dns = 10.9.11.1
infra.base.vip.v1.ntp = 10.9.12.1
infra.base.site.a1.uri_order = uri2,uri1,uri3
infra.base.site.a1.storage = stor1
infra.base.site.a1.mountpoint = /appl1
infra.base.site.a1.wappl_mount = /wappl1
infra.base.site.a2.uri_order = uri1,uri2,uri3
infra.base.site.a2.storage = stor2
infra.base.site.a2.mountpoint = /appl2
''' + TMPL
# QUICK: 공통 순서가 모두 있어 기준 인프라에서 계정만 바꾸면 된다.
QUICK = u'# 시험용 설정\n' + BLANK.replace(u'=\n', u'= uri1,uri2,uri3\n') + BASE % u'MR' + u'''infra.base.site.MR.storage = stor1
infra.base.site.MR.mountpoint = /appl1
infra.base.site.HPC.storage = stor2
infra.base.site.HPC.mountpoint = /appl2
''' + TMPL

PASS, FAILED = 0, []

def ok(name):
    global PASS
    PASS += 1
    print(u'  PASS  %s' % name)
    sys.stdout.flush()

def check(cond, what, detail=u''):
    if not cond:
        raise AssertionError(u'%s\n%s' % (what, detail))

def test(fn):
    try:
        fn()
    except Exception:
        FAILED.append(fn.__name__)
        print(u'  FAIL  %s\n%s' % (fn.__name__, traceback.format_exc()))
        sys.stdout.flush()
    finally:
        for r in Run.live:
            r.close()
        Run.live = []

def read(p):
    with io.open(p, 'rb') as f:
        return f.read()

def write(p, s):
    with io.open(p, 'wb') as f:
        f.write(s if isinstance(s, bytes) else s.encode('utf-8'))

# 엔진 앞뒤로 stty -a 를 남기고, 끝난 뒤 터미널에 남아 있는 입력도 읽어 본다.
WRAP = r'''d="$1"; shift
stty -a > "$d/stty.before"
"$@" > "$d/stdout" 2> "$d/stderr"
echo $? > "$d/rc"
stty -a > "$d/stty.after"
IFS= read -r -t 0.2 x; printf '%s' "$x" > "$d/leftover"
'''

class Run(object):
    live = []

    def __init__(self, conf, rows=24, cols=80, env=None, argv=None, pre=None):
        self.conf = conf
        self.d = tempfile.mkdtemp(dir=WORK)
        self.out = os.path.join(self.d, 'out')
        os.mkdir(self.out, 0o700)
        self.res = os.path.join(self.out, 'result')
        argv = argv or [ENGINE, '-manual-input', '-config', conf, '-manual-out', self.res]
        if pre:
            argv = pre(self) + argv
        self.t = Term(['bash', '-c', WRAP, 'wrap', self.d] + argv, env=env, rows=rows, cols=cols)
        Run.live.append(self)

    def engine(self):
        # 감싼 셸의 자식 중 엔진의 PID
        with open('/proc/%d/task/%d/children' % (self.t.pid, self.t.pid)) as f:
            kids = f.read().split()
        check(len(kids) == 1, u'엔진 프로세스를 찾지 못함: %s' % kids)
        return int(kids[0])

    def end(self, status, code, restored=True):
        self.t.finish()
        rc = int(read(os.path.join(self.d, 'rc')))
        err = read(os.path.join(self.d, 'stderr')).decode('utf-8', 'replace')
        check(rc == code, u'종료 코드 %d, 기대 %d' % (rc, code), err)
        if restored:
            self.restored()
        self.no_leak()
        if status:
            res = dict(l.split('=', 1) for l in read(self.res).decode('utf-8').splitlines())
            check(sorted(res) == ['config', 'infra', 'kind', 'status'], u'결과 파일 형식', str(res))
            check(res['status'] == status, u'결과 %s' % res, err)
            check(os.stat(self.res).st_mode & 0o777 == 0o600, u'결과 파일 권한')
            return res

    def restored(self):
        a, b = read(os.path.join(self.d, 'stty.before')), read(os.path.join(self.d, 'stty.after'))
        check(a and a == b, u'stty -a 가 달라짐', u'%s\n---\n%s' % (a.decode(), b.decode()))
        check(not self.t.alt and not self.t.paste and self.t.cursor_shown, u'화면 모드가 남음 (%s %s %s)' % (self.t.alt, self.t.paste, self.t.cursor_shown))
        check(read(os.path.join(self.d, 'leftover')) == b'', u'입력이 셸에 남음', repr(read(os.path.join(self.d, 'leftover'))))
        check(not self.t.overflow, u'화면 폭을 넘긴 줄', str(self.t.overflow[:2]))

    def no_leak(self, killed=False):
        # U-11: bindpw 는 대체 화면 안에만 나오고 다른 출력과 파일에는 없어야 한다.
        # SIGKILL 로 끝나면(killed) 화면을 닫을 수 없으므로 파일만 본다.
        outside = re.sub(br'\x1b\[\?1049h.*?\x1b\[\?1049l', b'', self.t.raw, flags=re.S)
        check(killed or MARK.encode() not in outside and MARK not in self.t.text(), u'대체 화면 밖에 bindpw 가 나옴')
        for root, _, files in os.walk(self.d):
            for f in files:
                if f != 'ldap_config.once.conf':
                    check(MARK.encode() not in read(os.path.join(root, f)), u'bindpw 가 들어 있음: ' + f)

    def close(self):
        if self.t.status is None:
            self.t.kill()

def newconf(text=QUICK, name='conf'):
    d = tempfile.mkdtemp(dir=WORK)
    p = os.path.join(d, name)
    write(p, text)
    os.chmod(p, 0o600)
    return p

def temps(conf):
    real = os.path.realpath(conf)
    return glob.glob(os.path.join(os.path.dirname(real), '.*.tmp.*'))

def baks(conf):
    return sorted(glob.glob(os.path.realpath(conf) + '.bak.*'))

def fields(t, vals, first=1, total=None):
    # 칸마다 화면에 '입력 칸 i/n' 이 나온 뒤에 기존 값을 지우고 입력한다. None 이면 값을 그대로 둔다.
    for i, v in enumerate(vals):
        t.wait(u'입력 칸 %d/%s' % (first + i, total or len(vals)))
        if v is not None:
            t.send(u'\x1b[F' + u'\x7f' * 60 + v)
        t.send(ENTER)

def start(t, direct):
    t.wait(u'[1/7]')
    if direct:
        t.send(u'\x1b[H')
        t.wait(u'> (*) 직접 입력')
    t.send(ENTER)
    t.wait(u'[2/7]')

def to_review(t, uid, order=u'uri1,uri2,uri3', direct=False, pw=PW):
    start(t, direct)
    if direct:
        fields(t, [u'10.0.0.11', u'10.0.0.12', u'', uid, pw])
        t.wait(u'[3/7]')
        fields(t, [u'10.0.1.1', u'10.0.1.2', u'', u'10.0.2.1', u'', u''])
        t.wait(u'[4/7]')
        t.send(ENTER)
        t.wait(u'[5/7]')
        vals = []
        for s in (u'mr', u'dsrb', u'dsrc', u'hpc'):
            vals += [None, order, u'stor-' + s, u'/appl_' + s, u'/wappl_' + s if s != u'hpc' else u'']
        fields(t, vals)
    else:
        fields(t, [None, None, None, uid, pw])
        for step, n in ((3, 6), (4, 1), (5, 10)):
            t.wait(u'[%d/7]' % step)
            t.send(ENTER * n)
    t.wait(u'[6/7]')
    t.send(ENTER)
    t.wait(u'[7/7]')

def ask_name(t, name):
    t.send(u'y')
    t.wait(u'> 인프라 이름')
    t.send(name)
    t.wait(u'[' + name)

def save(t, name):
    ask_name(t, name)
    t.send(ENTER)

def cancel(t):
    t.send(CTRLC)
    t.wait(u'취소할까요')
    t.send(u'y')

def block(conf):
    # 새로 추가된 인프라 부분
    return read(conf).decode('utf-8').split(u'# 수동 입력으로 추가한 인프라: ')[-1]

###############################################################################

def u01_base():
    conf = newconf(FULL)
    r = Run(conf)
    t = r.t
    t.wait(u'> (*) base')
    start(t, False)
    t.wait(u'<기준값>')
    t.wait(u'꼭 확인하십시오')
    fields(t, [u'10.0.0.11:1389', u'ldap2.example.com', u'10.0.0.13', u'newsvc', PW])
    t.wait(u'[3/7]')
    fields(t, [u'10.0.1.1', u'10.0.1.2', u'10.0.1.3', u'ntp1.example.com', u'10.0.2.2', u'10.0.2.3'])
    t.wait(u'[4/7]')
    fields(t, [u'vip1', u'10.1.10.0/24', u'10.1.1.1', u'10.1.1.2', u'', u'10.1.2.1', u''], total=8)
    t.wait(u'입력 칸 8/8')
    t.send(u'\x0e')                                  # 대역 추가
    fields(t, [u'vip2', u'10.1.20.0/24', u'10.2.1.1', u'', u'', u'10.2.2.1', u'', u''], first=9, total=16)
    t.wait(u'[5/7]')
    t.wait(u'이름을 MR, DSR-B, DSR-C, HPC 로 바꾸려면')
    # 이름을 MR 로 바꾸면 전용 순서와 별도로 비어 있는 공통 순서를 묻는다.
    t.wait(u'입력 칸 1/12')                          # a1, a2 도 공통 순서가 없어 사이트마다 6칸
    fields(t, [u'MR', u'uri3,uri2,uri1', u'uri1,uri2,uri3', u'stor-mr', u'/appl_mr', u'/wappl_mr',
               u'HPC', u'uri2,uri3,uri1', u'uri2,uri1,uri3', u'stor-hpc', u'/appl_hpc', u'/wappl_hpc'])
    t.wait(u'[6/7]')
    t.wait(u'기준 인프라의 기본 사이트 a1')
    t.send(DOWN)
    t.wait(u'> (*) HPC')
    t.send(ENTER)
    t.wait(u'[7/7]')
    t.send(u'\x1b[6~')
    t.wait(u'base 에서 복사해 함께 저장')
    save(t, u'new1')
    res = r.end('saved', 0)
    check(res['infra'] == 'new1' and res['config'] == conf, u'결과', str(res))
    want = FULL.replace(u'site.MR.uri_order =\n', u'site.MR.uri_order = uri1,uri2,uri3\n', 1)
    want = want.replace(u'site.HPC.uri_order =\n', u'site.HPC.uri_order = uri2,uri1,uri3\n', 1)
    p = u'infra.new1.'
    want += u'\n# 수동 입력으로 추가한 인프라: new1\n' + u''.join(p + l + u'\n' for l in [
        u'uri1 = ldap://10.0.0.11:1389/', u'uri2 = ldap://ldap2.example.com/', u'uri3 = ldap://10.0.0.13/',
        u'binddn = uid=newsvc,' + SUF, u'bindpw = ' + PW,
        u'dns = 10.0.1.1, 10.0.1.2, 10.0.1.3', u'ntp = ntp1.example.com, 10.0.2.2, 10.0.2.3', u'default_site = HPC',
        u'vip.vip1.net = 10.1.10.0/24', u'vip.vip1.dns = 10.1.1.1, 10.1.1.2', u'vip.vip1.ntp = 10.1.2.1',
        u'vip.vip2.net = 10.1.20.0/24', u'vip.vip2.dns = 10.2.1.1', u'vip.vip2.ntp = 10.2.2.1',
        u'site.MR.uri_order = uri3,uri2,uri1', u'site.MR.storage = stor-mr', u'site.MR.mountpoint = /appl_mr', u'site.MR.wappl_mount = /wappl_mr',
        u'site.HPC.uri_order = uri2,uri3,uri1', u'site.HPC.storage = stor-hpc', u'site.HPC.mountpoint = /appl_hpc', u'site.HPC.wappl_mount = /wappl_hpc'])
    want += u'\n@template /etc/resolv.conf infra=new1\n# 전용 양식\nnameserver {dns1}\nnameserver {dns2}\n@end\n'
    got = read(conf).decode('utf-8')
    check(got == want, u'설정 파일이 기대와 다름', u'\n'.join(l for l in got.splitlines() if l not in want.splitlines()).replace(MARK, u'****'))
    check(len(baks(conf)) == 1 and read(baks(conf)[0]).decode('utf-8') == FULL and not temps(conf), u'백업이나 임시 파일')
    ok(u'U-01 기준 인프라의 모든 값을 고쳐 저장: 기존 내용은 그대로, 새 값과 전용 양식은 입력한 그대로')

GOSSH = r'''#!/bin/bash
# 시험용 gossh: 엔진이 보낸 명령을 호스트별 fixture 에서만 실행한다 (ROOT 가 없는 명령은 실행하지 않는다)
hf=""; args=("$@"); n=$((${#args[@]}-1)); cmdline="${args[$n]}"
for ((i=0; i<n; i++)); do [ "${args[$i]}" = "-w" ] && hf="${args[$((i+1))]}"; done
inner="$(printf '%s' "$cmdline" | sed -e 's/^echo //' -e 's/ | tr -d .*$//' | tr -d ' ' | base64 -d)"
until mkdir "$FX.lock" 2>/dev/null; do sleep 0.05; done
while read -r h; do
    case "$inner" in
        *"ROOT="*) m="$(printf '%s' "$inner" | sed "s#ROOT=[^ ]*#ROOT=$FX/$h#")"; bash -c "$m" 2>&1 </dev/null | sed "s/^/$h: /" ;;
        *) echo "$h: APPLY|FAIL|ROOT 없음" ;;
    esac
done < "$hf"
rmdir "$FX.lock"
'''

def fixture(d):
    for sub in ('etc/openldap', 'etc/sssd', 'root'):
        os.makedirs(os.path.join(d, sub))
    for name, text in (('redhat-release', u'Rocky Linux release 8.10 (Green Obsidian)\n'),
                       ('openldap/ldap.conf', u'BASE dc=example,dc=com\nURI ldap://old/\n'),
                       ('sssd/sssd.conf', u'[sssd]\ndomains = example.com\n\n[domain/example.com]\nid_provider = ldap\nldap_uri = ldap://old/\n'),
                       ('autofs.conf', u'[ autofs ]\ntimeout = 300\nldap_uri="ldap://old/"\n'),
                       ('resolv.conf', u'nameserver 8.8.8.8\n'), ('chrony.conf', u'pool old iburst\n'),
                       ('auto.appl', u'/appl\t-rw,soft,intr\toldstore:/applX\n')):
        write(os.path.join(d, 'etc', name), text)

def engine_flow(conf, infra, log):
    # 저장한 설정을 고치지 않고 선택 -> dry-run -> 적용 -> 체크
    d = tempfile.mkdtemp(dir=WORK)
    fx, b = os.path.join(d, 'fx'), os.path.join(d, 'bin')
    os.mkdir(b)
    sites = [('n1', 'MR'), ('n2', 'DSR-B'), ('n3', 'DSR-C'), ('n4', 'HPC')]
    for h, s in sites:
        fixture(os.path.join(fx, h))
    write(os.path.join(d, 'assets'), u''.join(u'%s\t%s\n' % x for x in sites))
    write(os.path.join(b, 'gossh'), GOSSH)
    # 가짜 df: 노드 fixture 의 auto.appl 이 가리키는 곳이 마운트된 것으로 답한다.
    write(os.path.join(b, 'df'), u"#!/bin/bash\necho 'Filesystem Size Used Avail Use% Mounted on'\n"
                                 u"awk '$1==\"/appl\"{print $NF, \"1T 1G 1T 1% /appl\"}' \"$ROOT/etc/auto.appl\"\n")
    for f in os.listdir(b):
        os.chmod(os.path.join(b, f), 0o755)
    env = dict(os.environ, FX=fx, PATH=b + ':' + os.environ['PATH'])
    base = [ENGINE, '-config', conf, '-infra', infra, '-assets', os.path.join(d, 'assets'), '-gossh', os.path.join(b, 'gossh'),
            '-root', os.path.join(fx, 'none'), '-remote-path', os.path.join(d, 'node.sh')]
    sums = read(conf)
    for args in (['-dry-run', '-appl-mode', 'inplace'], ['-appl-mode', 'inplace'],
                 ['-check', '-check-script', CHECK, '-appl-file', 'etc']):
        p = subprocess.Popen(base + args, env=env, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
        out = p.communicate()[0]
        with io.open(log, 'ab') as f:
            f.write(out)
        check(p.returncode == 0, u'엔진 %s 종료 코드 %s' % (args[0], p.returncode), out.decode('utf-8', 'replace'))
        check(MARK.encode() not in out, u'엔진 출력에 bindpw 가 나옴')
    check(read(conf) == sums, u'엔진이 설정 파일을 바꿈')
    check(b'|ok=4|warn=0|hold=0|fail=0|' in out, u'체크 결과', out.decode('utf-8', 'replace'))
    for h, s in sites:
        appl = read(os.path.join(fx, h, 'etc/auto.appl')).decode()
        check(u'stor-%s:/appl_%s' % ((s.lower().replace('-', ''),) * 2) in appl, u'auto.appl', appl)
    return fx

def u02_direct():
    conf = newconf(FULL)
    r = Run(conf)
    t = r.t
    to_review(t, u'svc2', order=u'uri2,uri1,uri3', direct=True)
    t.wait(u'공통 순서로 새로 저장')
    save(t, u'new2')
    r.end('saved', 0)
    got = read(conf).decode('utf-8')
    for s in (u'MR', u'DSR-B', u'DSR-C', u'HPC'):
        k = u'site.%s.uri_order' % s
        n = len([l for l in re.sub(u'(?ms)^@template.*?^@end', u'', got).splitlines() if l.split(u'=')[0].strip() == k])
        check(n == 1 and k + u' = uri2,uri1,uri3\n' in got, u'%s 가 %d줄' % (k, n))
        check(u'infra.new2.site.%s.uri_order' % s not in got, u'전용 순서로 저장됨: ' + s)
    log = os.path.join(r.d, 'engine.log')
    fx = engine_flow(conf, 'new2', log)
    uri = [l for l in read(os.path.join(fx, 'n1/etc/openldap/ldap.conf')).decode('utf-8').splitlines() if l.startswith(u'URI')]
    check(uri == [u'URI ldap://10.0.0.12/ ldap://10.0.0.11/'], u'URI 순서', str(uri))
    check((u'bindpw ' + PW) in read(os.path.join(fx, 'n1/etc/openldap/ldap.conf')).decode('utf-8'), u'노드의 bindpw 가 입력값과 다름')
    r.no_leak()
    # 단독으로 실행한 ldap_check.sh 도 같은 파일로 새 인프라를 찾는다.
    p = subprocess.Popen(['bash', CHECK], env=dict(os.environ, LDAP_CONFIG=conf, ROOT=os.path.join(fx, 'n4')), stdout=subprocess.PIPE)
    out = p.communicate()[0].decode('utf-8')
    check(out == u'INFO\tLDAP\tnew2\tHPC\n', u'ldap_check.sh', out)
    ok(u'U-02 공통 순서 없이 직접 입력 -> 저장 -> 파일을 고치지 않고 선택·dry-run·적용·체크 성공, 키 중복 없음')

def u03_once():
    conf = newconf(FULL)
    st = os.stat(conf)
    r = Run(conf)
    to_review(r.t, u'svc3', direct=True)
    r.t.send(u'n')
    r.t.wait(u'같은 값을 다시 입력해야 합니다')
    eng = r.engine()
    for f in ('cmdline', 'environ'):
        check(MARK.encode() not in read('/proc/%d/%s' % (eng, f)), u'%s 에 bindpw 가 있음' % f)
    r.t.send(u'y')
    res = r.end('once', 10)
    once = os.path.join(r.out, 'ldap_config.once.conf')
    check(res['config'] == once and res['infra'] == 'manual', u'결과', str(res))
    check(os.stat(once).st_mode & 0o777 == 0o600, u'임시 설정 권한')
    now = os.stat(conf)
    check(read(conf).decode('utf-8') == FULL and (st.st_ino, st.st_mtime) == (now.st_ino, now.st_mtime) and not baks(conf), u'설정 파일이 바뀜')
    engine_flow(once, 'manual', os.path.join(r.d, 'engine.log'))
    r.no_leak()
    shutil.rmtree(r.out)                             # 부른 쪽이 지운다
    left = [f for f in os.listdir(os.path.dirname(conf)) if f not in ('conf', '.conf.lock')]
    check(not left, u'설정 폴더에 남은 파일: %s' % left)
    ok(u'U-03 이번만 사용: 설정 파일은 그대로(inode, 시각 포함), 임시 설정(600)으로 적용·체크 성공')

def u04_moves():
    conf = newconf()
    r = Run(conf)
    t = r.t
    to_review(t, u'svc4')
    # 최종 확인에서 첫 단계까지 되돌아갔다가 다시 와도 값이 남아 있다.
    for step in (6, 5, 4, 3, 2, 1):
        t.send(ESC)
        t.wait(u'[%d/7]' % step)
        t.send(CTRLC)
        t.wait(u'취소할까요')
        t.send(u'n')
        t.wait(u'[%d/7]' % step)
    t.send(ESC)
    t.wait(u'취소할까요')
    t.send(ESC)
    t.wait(u'[1/7]')
    t.send(ENTER)
    t.wait(u'uid=[svc4')
    t.wait(u'입력 칸 5/5')
    t.send(u'\x1b[Z')                                # Shift-Tab
    t.wait(u'입력 칸 4/5')
    t.send(u'\t')
    t.wait(u'입력 칸 5/5')
    t.send(UP)
    t.wait(u'입력 칸 4/5')
    t.send(u'\x1b[D\x1b[D\x7f')                      # 왼쪽으로 두 칸 옮겨 지우기
    t.wait(u'uid=[sc4')
    t.send(u'v')
    t.wait(u'uid=[svc4')
    t.send(u'\x1a')                                  # Ctrl+Z
    t.wait(u'쓰지 않는 키입니다')
    os.kill(r.engine(), signal.SIGTSTP)
    t.send(u'x')
    t.wait(u'uid=[svxc4')
    # 멈췄다가 다시 시작하면 화면을 다시 그린다.
    eng = r.engine()
    os.kill(eng, signal.SIGSTOP)
    t.pump(0.1)
    t.clear()
    os.kill(eng, signal.SIGCONT)
    t.wait(u'uid=[svxc4')
    cancel(t)
    r.end('cancelled', 11)
    check(read(conf).decode('utf-8') == QUICK and not baks(conf) and not temps(conf), u'설정 파일이 바뀜')
    ok(u'U-04 이전/다음, Esc, Ctrl+C, Ctrl+Z: 값 유지, 취소하면 종료 코드 11 과 터미널 복구, 설정 변경 없음')

def u04_signals():
    def at(step):
        def go(t):
            if step == 1:
                t.wait(u'[1/7]')
                return
            if step >= 7:
                to_review(t, u'svcs')
                if step == 8:
                    ask_name(t, u'sig')
                return
            start(t, False)
            for s, n in ((2, 5), (3, 6), (4, 1), (5, 10)):
                if s >= step:
                    break
                t.send(ENTER * n)
                t.wait(u'[%d/7]' % (s + 1))
        return go
    cases = [(s, signal.SIGTERM) for s in range(1, 9)] + [(2, signal.SIGHUP), (5, signal.SIGQUIT)]
    for step, sig in cases:
        conf = newconf()
        r = Run(conf)
        at(step)(r.t)
        os.kill(r.engine(), sig)
        res = r.end('cancelled', 11)
        check(res['infra'] == '' and read(conf).decode('utf-8') == QUICK and not baks(conf), u'단계 %d 신호 %d: 설정 변경' % (step, sig))
    # SIGINT 는 Ctrl+C 처럼 취소를 확인한다.
    r = Run(newconf())
    r.t.wait(u'[1/7]')
    os.kill(r.engine(), signal.SIGINT)
    r.t.wait(u'취소할까요')
    r.t.send(CTRLC)
    r.end('cancelled', 11)
    ok(u'U-04 1~7단계와 이름 입력에서 SIGTERM, SIGHUP, SIGQUIT, SIGINT: 터미널 복구, 설정 변경 없음')

def u04_hangup_and_panic():
    conf = newconf()
    r = Run(conf)
    to_review(r.t, u'svch')
    eng = r.engine()
    os.close(r.t.fd)                                 # 터미널이 끊김
    end = time.time() + 5
    while os.path.exists('/proc/%d' % eng) and time.time() < end:
        try:
            os.waitpid(r.t.pid, os.WNOHANG)
        except OSError:
            pass
        time.sleep(0.05)
    check(not os.path.exists('/proc/%d' % eng), u'터미널이 끊겼는데 엔진이 남아 있음')
    r.t.status = -1
    check(read(conf).decode('utf-8') == QUICK, u'설정 파일이 바뀜')

    helper = os.environ['TUI_TEST_BIN']
    r = Run(conf, argv=[helper, '-test.run', '^TestPanicHelper$'], env={'TUI_PANIC_HELPER': '1'})
    r.t.wait(u'이번 작업에만 쓸까요')
    r.t.send(u'y')
    r.end(None, 2)
    check(b'panic' in read(os.path.join(r.d, 'stdout')) + read(os.path.join(r.d, 'stderr')), u'패닉이 나지 않음')
    ok(u'U-04 터미널이 끊기면 엔진이 끝나고, 패닉이 나도 터미널을 되돌림')

def u05_errors():
    conf = newconf(FULL)
    r = Run(conf)
    t = r.t

    def bad(value, reason):
        t.send(u'\x1b[F' + u'\x7f' * 60 + value)
        t.pump(0.02)
        here = re.search(u'입력 칸 [0-9]+/[0-9]+', t.text()).group(0)
        t.send(ENTER)
        t.wait(reason)
        lines = t.text().split(u'\n')
        at = [i for i, l in enumerate(lines) if l.startswith(u'> ')][0]
        shown = u' '.join(lines[at + 1:at + 4])
        check(u'[오류]' in lines[at + 1] and u'예: ' in shown and here in t.text(), u'칸 아래에 이유와 예가 없음: ' + value, t.text())

    start(t, True)
    bad(u'', u'값이 필요합니다')
    bad(u'10.0.0.999', u'IP 주소가 아닙니다')
    bad(u'ldap://10.0.0.1/', u'자동으로 붙습니다')
    fields(t, [u'10.0.0.11', u'10.0.0.12', u''], total=5)
    t.wait(u'입력 칸 4/5')
    bad(u'uid=svc', u'계정 이름만')
    fields(t, [u'svc5'], first=4, total=5)
    t.wait(u'입력 칸 5/5')
    bad(u' pw', u'앞뒤 공백')
    fields(t, [PW], first=5, total=5)
    t.wait(u'[3/7]')
    bad(u'dns.example.com', u'IP 주소가 아닙니다')
    fields(t, [u'10.0.1.1', u''], total=6)
    t.wait(u'입력 칸 3/6')
    bad(u'10.0.1.3', u'DNS 2 칸이 비어 있습니다')
    fields(t, [u'', u'10.0.2.1', u'', u''], first=3, total=6)
    t.wait(u'[4/7]')
    t.send(u'\x0e')
    fields(t, [u'vip1'], total=8)
    t.wait(u'입력 칸 2/8')
    bad(u'10.1.10.0/33', u'CIDR 형식이 아닙니다')
    bad(u'10.1.10.5/24', u'대역 주소는 10.1.10.0/24')
    t.send(u'\x04')                                  # 대역 삭제
    t.wait(u'삭제할까요')
    t.send(u'y')
    t.wait(u'VIP 대역을 사용하지 않습니다')
    t.send(ENTER)
    t.wait(u'[5/7]')
    fields(t, [None], total=20)
    t.wait(u'입력 칸 2/20')
    bad(u'uri1,uri1,uri2', u'두 번 들어 있습니다')
    bad(u'uri1', u'uri2 가 빠져 있습니다')
    fields(t, [u'uri1,uri2,uri3', u'same', u'/a', u''], first=2, total=20)
    fields(t, [None, u'uri1,uri2'], first=6, total=20)
    t.wait(u'입력 칸 8/20')
    t.send(u'\x1b[F' + u'\x7f' * 60 + u'same')      # storage 가 같아도 막지 않고 주의만 보인다
    t.send(ENTER)
    t.wait(u'입력 칸 9/20')
    t.wait(u'storage 가 같습니다')
    t.wait(u'비우면 첫 사이트 MR 의 값을 씁니다: /a')  # 두 번째 사이트의 mountpoint 는 비우면 첫 사이트 값을 따른다
    bad(u'appl', u'/ 로 시작하는')
    for name, after in ((u'DSR-B', u'사이트 2/3: DSR-C'), (u'DSR-C', u'사이트 2/2: HPC'), (u'HPC', u'사이트 1/1: MR')):
        t.send(u'\x04')                              # 쓰지 않는 사이트는 삭제한다. 삭제한 자리로 온 사이트로 간다
        t.wait(name + u' 을(를) 삭제할까요')
        t.send(u'y')
        t.wait(after)
    t.wait(u'입력 칸 1/5')
    fields(t, [None, None, None, None, None])
    t.wait(u'[6/7]')
    t.send(ENTER)
    t.wait(u'[7/7]')
    save(t, u'base')
    t.wait(u'이미 있는 이름입니다')
    t.wait(u'예: new1')
    check(read(conf).decode('utf-8') == FULL, u'오류가 있는데 저장됨')
    t.send(u'\x7f' * 4 + u'a.b')
    t.send(ENTER)
    t.wait(u'영문, 숫자, _, - 만 쓸 수 있습니다')
    cancel(t)
    r.end('cancelled', 11)
    check(read(conf).decode('utf-8') == FULL and not baks(conf), u'설정 파일이 바뀜')

    # LDAP 값이 모두 같은 인프라는 저장하지 않고 기존 인프라를 쓰라고 안내한다.
    conf = newconf()
    r = Run(conf)
    to_review(r.t, u'basesvc', pw=u'TEST_base')
    r.t.send(u'y')
    r.t.wait(u'이미 있는 인프라 base 를 쓰십시오')
    r.t.send(u'o')
    r.end('once', 10)
    check(read(conf).decode('utf-8') == QUICK and not baks(conf), u'설정 파일이 바뀜')
    ok(u'U-05 필수값 누락, 잘못된 값, 중복: 해당 칸에 이유와 예를 표시하고 저장하지 않음. 같은 LDAP 값은 안내')

def u06_kill():
    # strace 로 실제 엔진의 저장 과정 중 정해진 시스템 호출에서 SIGKILL 을 보낸다.
    points = [('fchmod', u'임시 파일을 만든 뒤'), ('fsync', u'임시 파일을 쓴 뒤'), ('linkat', u'백업 직전'),
              ('renameat', u'교체 직전'), ('unlinkat', u'교체 직후')]
    seen = set()
    for call, what in points:
        conf = newconf()
        r = Run(conf)
        to_review(r.t, u'svck')
        ask_name(r.t, u'killed')
        eng = r.engine()
        log = os.path.join(WORK, 'strace.' + call)
        tr = subprocess.Popen(['strace', '-f', '-o', log, '-e', 'trace=' + call, '-e', 'inject=%s:signal=KILL' % call, '-p', str(eng)],
                              stderr=subprocess.PIPE)
        line = tr.stderr.readline()
        check(b'attached' in line, u'strace 가 붙지 못함', repr(line))
        time.sleep(0.2)
        r.t.send(ENTER)
        r.t.finish()
        tr.wait()
        check(read(os.path.join(r.d, 'rc')).strip() == b'137', u'%s: SIGKILL 로 끝나지 않음' % what, read(os.path.join(r.d, 'rc')).decode())
        r.no_leak(killed=True)
        seen.add(verify_after_kill(conf, u'killed', what))
    check(seen == {'old', 'new'}, u'교체 전과 후를 모두 시험해야 함: %s' % seen)

    # 저장 중 아무 때나 종료. 신호가 오기 전에 저장을 끝낸 실행은 세지 않는다(종료 코드 137 만 셈).
    rnd = random.Random(5)
    counts = {'old': 0, 'new': 0}
    for i in range(60):
        if sum(counts.values()) == 12:
            break
        conf = newconf()
        r = Run(conf)
        to_review(r.t, u'svck')
        ask_name(r.t, u'killed')
        eng = r.engine()
        r.t.send(ENTER)
        time.sleep(rnd.random() * 0.006)
        try:
            os.kill(eng, signal.SIGKILL)
        except OSError:
            pass
        r.t.finish()
        state = verify_after_kill(conf, u'killed', u'임의 시점 %d' % i, again=(i == 0))
        if read(os.path.join(r.d, 'rc')).strip() == b'137':
            counts[state] += 1
    check(sum(counts.values()) == 12, u'저장 중에 종료된 실행이 부족함: %s' % counts)
    ok(u'U-06 저장 중 SIGKILL (시스템 호출 5곳, 임의 시점 12번: 교체 전 %(old)d, 교체 후 %(new)d): 원본이 깨지지 않고 다음 실행이 정리·저장' % counts)

def verify_after_kill(conf, name, what, again=True):
    now = read(conf).decode('utf-8')
    if now == QUICK:
        state = 'old'
    else:
        state = 'new'
        check(now.startswith(QUICK) and (u'infra.%s.site.HPC.mountpoint' % name) in now and len(baks(conf)) == 1, u'%s: 일부만 저장됨' % what)
        check(subprocess.call([ENGINE, '-config', conf, '-infra', name, '-site', 'MR', '-print-script'],
                              stdout=open(os.devnull, 'w'), stderr=subprocess.STDOUT) == 0, u'%s: 읽을 수 없는 설정' % what)
    for b in baks(conf):
        check(read(b).decode('utf-8') == QUICK, u'%s: 덜 쓴 백업' % what)
    if again:                                        # 잠금이 풀려 있고, 남은 임시 파일을 정리하고, 정상 저장된다.
        r = Run(conf)
        to_review(r.t, u'again')
        check(not temps(conf), u'%s: 시작할 때 임시 파일을 정리하지 않음 %s' % (what, temps(conf)))
        save(r.t, u'again')
        r.end('saved', 0)
        check(read(conf).decode('utf-8').startswith(now), u'%s: 다시 저장할 때 기존 내용이 바뀜' % what)
    return state

def u06_container():
    # 쓰기 금지와 디스크 부족은 작은 tmpfs 와 읽기 전용 마운트가 있는 ipldap-* 컨테이너에서 시험한다.
    image = os.environ.get('IMAGE', 'localhost/ldapdemo-node:8')
    name = 'ipldap-tui'
    if subprocess.call(['podman', 'container', 'exists', name]) == 0:
        raise AssertionError(u'컨테이너 %s 이(가) 이미 있습니다. 이전 시험이 남은 것이면 직접 지우십시오' % name)
    ro = tempfile.mkdtemp(dir=WORK)
    write(os.path.join(ro, 'conf'), QUICK)
    top = os.path.dirname(HERE)
    try:
        p = subprocess.Popen(['podman', 'run', '--rm', '--name', name, '--network', 'none', '--security-opt', 'label=disable',
                              '--tmpfs', '/full:rw,size=128k,mode=755', '-v', ro + ':/ro:ro', '-v', top + ':/w:ro',
                              '--entrypoint', '/usr/libexec/platform-python', '-e', 'PYTHONIOENCODING=utf-8', image,
                              '-B', '/w/' + os.path.basename(HERE) + '/test_tui.py', 'in-container'],
                             stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
        out = p.communicate()[0].decode('utf-8', 'replace')
    finally:
        subprocess.call(['podman', 'rm', '-f', '-i', name], stdout=open(os.devnull, 'w'), stderr=subprocess.STDOUT)
    check(p.returncode == 0, u'컨테이너 시험 실패', out)
    check(read(os.path.join(ro, 'conf')).decode('utf-8') == QUICK and os.listdir(ro) == ['conf'], u'읽기 전용 폴더가 바뀜')
    for l in out.splitlines():
        if l.startswith(u'  PASS  '):
            ok(l[8:])

def c_full():
    # leave 쪽(4KB)만 남기고 tmpfs 를 채운다: 0 은 임시 파일부터, 1 은 백업에서 실패한다.
    for leave in (0, 1):
        conf = '/full/conf%d' % leave
        write(conf, QUICK)
        r = Run(conf)
        to_review(r.t, u'svcf')
        ask_name(r.t, u'full')
        with io.open('/full/fill', 'wb', buffering=0) as f:
            try:
                while True:
                    f.write(b'x' * 4096)
            except OSError:
                pass
            f.truncate(max(0, os.fstat(f.fileno()).st_size // 4096 - leave) * 4096)
        r.t.send(ENTER)
        r.t.wait(u'디스크 공간이 부족합니다')
        check(read(conf).decode('utf-8') == QUICK and not temps(conf) and not baks(conf), u'디스크 부족(%d): 원본이나 남은 파일' % leave, str(os.listdir('/full')))
        r.t.send(u'r')                               # 아직 부족하면 다시 실패한다
        r.t.wait(u'디스크 공간이 부족합니다')
        r.t.send(ESC)
        r.t.wait(u'[7/7]')
        r.t.wait(u'uid=svcf,')                       # 입력한 값이 그대로 있다
        os.unlink('/full/fill')
        r.t.send(u'y')
        r.t.wait(u'[full')
        r.t.send(ENTER)
        r.end('saved', 0)
        check(read(conf).decode('utf-8').startswith(QUICK) and len(baks(conf)) == 1, u'다시 저장')
        for f in glob.glob('/full/*') + glob.glob('/full/.conf*'):
            os.unlink(f)
    ok(u'U-06 디스크 부족(임시 파일 쓸 때 / 백업할 때): 원본과 입력값 유지, 공간을 만든 뒤 다시 저장')

def c_readonly():
    r = Run('/ro/conf')
    r.t.wait(u'지금은 설정 파일에 저장할 수 없습니다')
    r.t.wait(u'읽기 전용 파일 시스템')
    r.t.send(ENTER)
    to_review(r.t, u'svcr')
    save(r.t, u'ro1')
    r.t.wait(u'저장에 실패했습니다')
    r.t.send(u'o')
    res = r.end('once', 10)
    check(os.path.exists(res['config']), u'임시 설정이 없음')

    # 일반 사용자에게 쓰기 권한이 없는 파일과 폴더
    d = tempfile.mkdtemp(dir='/tmp')
    os.chmod(d, 0o755)
    conf = os.path.join(d, 'conf')
    write(conf, QUICK)
    os.chmod(conf, 0o644)
    os.chmod(WORK, 0o755)

    def drop(run):
        for p in (run.d, run.out):
            os.chown(p, 65534, 65534)
        return ['setpriv', '--reuid', '65534', '--regid', '65534', '--clear-groups']
    for mode in (0o755, 0o777):                      # 둘째는 폴더만 쓸 수 있는 경우
        os.chmod(d, mode)
        r = Run(conf, pre=drop)
        r.t.wait(u'지금은 설정 파일에 저장할 수 없습니다')
        r.t.wait(u'쓰기 권한이 없습니다')
        r.t.send(ESC)
        r.t.wait(u'취소할까요')
        r.t.send(u'y')
        r.end('cancelled', 11)
        check(read(conf).decode('utf-8') == QUICK and not temps(conf), u'설정이 바뀜')
        for f in glob.glob(d + '/.conf*'):
            os.unlink(f)
    ok(u'U-06 쓰기 금지(읽기 전용 파일 시스템, 파일/폴더 권한): 입력하기 전에 알리고, 원본을 바꾸지 않으며 이번만 사용은 가능')

def u07_two():
    conf = newconf(FULL)
    link = os.path.join(os.path.dirname(conf), 'link')
    os.symlink('conf', link)
    a, b = Run(conf), Run(link)                      # 한 명은 링크로 연다
    for r, n in ((a, u'pa'), (b, u'pb')):
        to_review(r.t, n, direct=True)
        ask_name(r.t, n)
    for r in (a, b):                                 # 동시에 저장
        r.t.send(ENTER)
    a.end('saved', 0)
    b.end('saved', 0)
    got = read(conf).decode('utf-8')
    check(u'infra.pa.bindpw' in got and u'infra.pb.bindpw' in got and os.path.islink(link), u'둘 다 저장되어야 함')
    check(got.count(u'site.HPC.uri_order = ') == 1 and len(baks(conf)) == 2 and not temps(conf), u'공통 순서가 중복됨')

    a, b = Run(conf), Run(conf)
    for r, n in ((a, u'pc'), (b, u'pd')):
        to_review(r.t, n, direct=True)
        ask_name(r.t, u'same')
    for r in (a, b):
        r.t.send(ENTER)
    end = time.time() + 8
    late = None
    while late is None and time.time() < end:
        for r in (a, b):
            r.t.pump(0.05)
            if u'이미 있는 이름입니다' in r.t.text():
                late = r
    check(late is not None, u'나중 사람에게 다시 묻지 않음', a.t.text() + b.t.text())
    first = b if late is a else a
    first.end('saved', 0)
    late.t.send(u'2')
    late.t.wait(u'[same2')
    late.t.send(ENTER)
    late.end('saved', 0)
    got = read(conf).decode('utf-8')
    check(got.count(u'infra.same.bindpw') == 1 and got.count(u'infra.same2.bindpw') == 1, u'같은 이름 처리')

    # 공통 순서를 서로 다르게 입력하면, 나중 사람은 다시 확인하고 전용 순서로 저장한다.
    conf = newconf(FULL)
    a, b = Run(conf), Run(conf)
    to_review(a.t, u'pe', direct=True)
    to_review(b.t, u'pf', order=u'uri2,uri1,uri3', direct=True)
    save(a.t, u'pe')
    a.end('saved', 0)
    save(b.t, u'pf')
    b.t.wait(u'입력하는 동안 다른 사람이 설정 파일을')
    b.t.wait(u'사이트 MR 의 공통 URI 순서: 지금은 uri1,uri2,uri3')
    b.t.send(ENTER)
    b.t.wait(u'이 인프라 전용으로 저장')
    b.t.send(u'y')
    b.t.wait(u'[pf')
    b.t.send(ENTER)
    b.end('saved', 0)
    got = read(conf).decode('utf-8')
    check(u'site.MR.uri_order = uri1,uri2,uri3\n' in got and u'infra.pf.site.MR.uri_order = uri2,uri1,uri3\n' in got and
          u'infra.pe.site.MR.uri_order' not in got, u'공통 순서를 덮어씀')
    ok(u'U-07 실제 프로세스 두 개: 다른 이름은 둘 다 저장(링크 포함), 같은 이름은 나중 사람에게 다시 묻고, 다른 공통 순서는 덮어쓰지 않음')

def u08_files():
    for what, text in ((u'끝 줄바꿈 없음', FULL.rstrip(u'\n')), (u'CRLF', FULL.replace(u'\n', u'\r\n')),
                       (u'CRLF, 끝 줄바꿈 없음', FULL.replace(u'\n', u'\r\n').rstrip(u'\r\n'))):
        conf = newconf(text)
        os.chown(conf, 12345, 12346)
        ld = tempfile.mkdtemp(dir=WORK)
        link = os.path.join(ld, 'link')
        os.symlink(conf, link)
        r = Run(link)
        to_review(r.t, u'svc8', direct=True)
        save(r.t, u'new8')
        res = r.end('saved', 0)
        raw = read(conf).decode('utf-8')
        eol = u'\r\n' if u'CRLF' in what else u'\n'
        want = text
        for s in (u'MR', u'DSR-B', u'DSR-C', u'HPC'):
            want = want.replace(u'site.%s.uri_order =' % s, u'site.%s.uri_order = uri1,uri2,uri3' % s, 1)
        check(raw.startswith(want.rstrip(u'\r\n') + eol + eol + u'# 수동 입력으로 추가한 인프라: new8' + eol), u'%s: 원래 내용이 바뀜' % what)
        check(eol == u'\n' or raw.count(u'\n') == raw.count(u'\r\n'), u'%s: 줄바꿈이 섞임' % what)
        check(os.readlink(link) == conf and res['config'] == link and os.listdir(ld) == ['link'], u'%s: 링크' % what)
        for f in [conf] + baks(conf):
            st = os.stat(f)
            check((st.st_uid, st.st_gid, st.st_mode & 0o777) == (12345, 12346, 0o600), u'%s: 소유자나 권한 %s' % (what, f))
        check(read(baks(conf)[0]).decode('utf-8') == text, u'%s: 백업' % what)
        fx = engine_flow(link, 'new8', os.path.join(r.d, 'engine.log'))
        check(os.path.isdir(fx), u'fixture')
        r.no_leak()
    ok(u'U-08 끝 줄바꿈 없음, CRLF, 링크, 소유자, 주석·양식: 그대로 유지하고 저장한 값으로 적용·체크 성공')

def u09_sizes():
    conf = newconf()
    r = Run(conf, env={'NO_COLOR': '1'})
    t = r.t
    start(t, True)
    t.send(ENTER)
    t.wait(u'[오류] 값이 필요합니다')
    check(u'\n> uri1' in t.text(), u'현재 칸 표시가 없음', t.text())
    t.send(u'10.0.0.77')
    t.wait(u'ldap://[10.0.0.77')
    for rows, cols in ((20, 80), (24, 60), (5, 20)):
        t.resize(rows, cols)
        t.wait(u'창이 너무')
        t.send(u'9\r')                               # 작은 창에서는 입력을 받지 않는다
        t.pump(0.1)
    t.resize(24, 80)
    t.wait(u'ldap://[10.0.0.77 ')
    t.wait(u'입력 칸 1/5')
    t.resize(40, 120)
    t.wait(u'ldap://[10.0.0.77 ')
    check(not re.search(br'\x1b\[[0-9;]*[1-9][0-9;]*m', t.raw), u'NO_COLOR 인데 색을 씀')
    t.resize(24, 80)                                 # 끝난 뒤의 stty -a 를 크기까지 비교하려고 처음 크기로 되돌린다
    t.wait(u'ldap://[10.0.0.77 ')
    cancel(t)
    r.end('cancelled', 11)
    r = Run(conf)
    r.t.wait(u'[1/7]')
    check(b'\x1b[1;32m' in r.t.raw, u'색이 없음')
    cancel(r.t)
    r.end('cancelled', 11)
    r = Run(conf, rows=0, cols=0)                    # 크기를 알려 주지 않는 터미널은 80x24 로 본다
    r.t.rows, r.t.cols = 24, 80
    r.t.wait(u'[1/7]')
    cancel(r.t)
    r.end('cancelled', 11)
    ok(u'U-09 80x24 에서 모든 칸 입력(U-01, U-02), 작은 창은 안내하고 입력을 막으며 값 유지, NO_COLOR 에서도 현재 칸과 오류 표시')

def paste_and_keys():
    conf = newconf()
    r = Run(conf)
    t = r.t
    pwned = os.path.join(r.d, 'PWNED')
    start(t, True)
    evil = u'touch %s' % pwned
    for s in (u'\x1b[200~a\r%s\r\x1b[201~' % evil, u'\x1b[200~a\x03b\x1b[201~', u'\x1b[200~a\tb\x1b[201~'):
        t.send(s)
        t.wait(u'붙여넣기를 입력하지 않았습니다')
        check(u'ldap://[MR URI 입력   ]' in t.text(), u'붙여넣은 내용이 들어감', t.text())
        t.send(DOWN + UP)
        t.wait(u'붙여넣기를 입력하지 않았습니다', gone=True)
    t.send(u'a\r%s\r' % evil)                        # 표시 없는 여러 줄 붙여넣기
    t.wait(u'여러 줄이나 제어문자가 함께')
    check(u'ldap://[MR URI 입력   ]' in t.text(), u'여러 줄이 들어감', t.text())
    t.send(u'\x1b[200~10.0')                         # 나뉘어 도착한 붙여넣기
    t.pump(0.1)
    t.send(u'.0.11\x1b[20')
    t.pump(0.1)
    t.send(u'1~')
    t.wait(u'ldap://[10.0.0.11 ')
    t.send(DOWN * 4)
    t.wait(u'입력 칸 5/5')
    for b in u'한글'.encode('utf-8'):                 # 한 바이트씩 도착한 한글
        t.send(bytes(bytearray([b])))
        t.pump(0.02)
    t.wait(u'bindpw [한글 ')
    t.send(u'\x7f')
    t.wait(u'bindpw [한 ')
    for b in (b'\x1b', b'[', b'A'):                   # 한 바이트씩 도착한 방향키
        t.send(b)
        t.pump(0.02)
    t.wait(u'입력 칸 4/5')
    # 취소 확인은 글자 y 하나에만 답한다. 남은 입력은 셸로 넘어가지 않는다.
    t.send(CTRLC)
    t.wait(u'취소할까요')
    t.send(u'\x1b[200~y\x1b[201~')
    t.wait(u'y 또는 n 을 누르십시오')
    t.send(u'y\r%s\r' % evil)
    t.wait(u'여러 줄이나 제어문자가 함께')
    eng = r.engine()
    os.kill(eng, signal.SIGSTOP)                     # 읽지 않은 입력이 쌓인 채로 끝나게 한다
    t.send(evil + u'\r')
    os.kill(eng, signal.SIGTERM)
    os.kill(eng, signal.SIGCONT)
    r.end('cancelled', 11)
    check(not os.path.exists(pwned), u'붙여넣은 명령이 실행됨')
    ok(u'붙여넣기(표시 있음/없음, 나뉨), UTF-8, 나뉜 방향키: 줄바꿈·제어문자는 이유를 알리고 버리며 명령으로 실행되지 않음')

def interface():
    # 터미널이 없으면 다른 일을 하기 전에 멈춘다.
    conf = newconf()
    d = tempfile.mkdtemp(dir=WORK)
    res = os.path.join(d, 'r')

    def no_tty(args):
        p = subprocess.Popen([ENGINE, '-manual-input'] + args, preexec_fn=os.setsid, stdin=open(os.devnull),
                             stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        o, e = p.communicate()
        return p.returncode, o, e.decode('utf-8')
    rc, o, e = no_tty(['-config', conf, '-manual-out', res])
    check(rc == 1 and o == b'' and u'터미널이 필요합니다' in e, u'터미널 없음 (%d)' % rc, e)
    rc, o, e = no_tty(['-config', '/nonexistent', '-manual-out', '/nonexistent/r'])
    check(rc == 1 and u'터미널이 필요합니다' in e, u'터미널 확인이 먼저여야 함', e)
    check(os.listdir(d) == [] and os.listdir(os.path.dirname(conf)) == ['conf'], u'파일이 만들어짐')

    def refused(argv, want, code=1):
        r = Run(conf, argv=[ENGINE] + argv)
        r.end(None, code)
        e = read(os.path.join(r.d, 'stderr')).decode('utf-8')
        check(want in e and not r.t.raw, u'거부 이유: %s' % argv, e)

    victim = os.path.join(WORK, 'victim')
    write(victim, u'keep')
    os.symlink(victim, os.path.join(d, 'ln'))
    write(os.path.join(d, 'old'), u'keep')
    refused(['-manual-input', '-config', conf, '-manual-out', os.path.join(d, 'ln')], u'-manual-out')
    refused(['-manual-input', '-config', conf, '-manual-out', os.path.join(d, 'old')], u'-manual-out')
    check(read(victim) == b'keep' and read(os.path.join(d, 'old')) == b'keep', u'기존 파일이 바뀜')
    dl = os.path.join(WORK, 'dirlink')
    os.symlink(d, dl)
    refused(['-manual-input', '-config', conf, '-manual-out', os.path.join(dl, 'r')], u'700')
    open_dir = tempfile.mkdtemp(dir=WORK)
    os.chmod(open_dir, 0o755)
    refused(['-manual-input', '-config', conf, '-manual-out', os.path.join(open_dir, 'r')], u'700')
    d2 = tempfile.mkdtemp(dir=WORK)
    os.symlink(victim, os.path.join(d2, 'ldap_config.once.conf'))
    refused(['-manual-input', '-config', conf, '-manual-out', os.path.join(d2, 'r')], u'이미 있는 파일')
    refused(['-manual-input', '-config', conf], u'-manual-out')
    refused(['-manual-out', res], u'-manual-input')
    refused(['-manual-kind', 'once'], u'-manual-input')
    refused(['-manual-input', '-config', conf, '-manual-out', res, '-manual-kind', 'bad'], u'-manual-kind')
    refused(['-manual-input', '-manual-out', res, '-config', conf, '-dry-run'], u'-dry-run')

    # 설정에 문제가 있으면 화면을 띄우기 전에 이유를 알리고 멈춘다.
    for text, want in ((u'x\n', u"'=' 가 없는 줄"), (QUICK + u'@template /etc/ntp.conf infra=base\n', u'닫히지 않았습니다'),
                       (QUICK + u'site.MR.uri_order = uri2,uri1\n', u'다른 값으로 있습니다')):
        r = Run(newconf(text))
        r.end('error', 1)
        e = read(os.path.join(r.d, 'stderr')).decode('utf-8')
        check(want in e and u'시작하지 않습니다' in e and not r.t.raw, u'설정 오류', e)
    r = Run(conf, env={'TERM': 'dumb'})
    r.end(None, 1)
    ok(u'실행 조건: 터미널 없음, 링크·기존 파일·공개 폴더, 함께 쓸 수 없는 옵션, 잘못된 설정은 화면 전에 거부(종료 코드 1)')

###############################################################################
# 설정 파일 미리보기 (수동 설정 추가 최종 확인, -preview-infra, e 양식 편집)

SSSD = u'/etc/sssd/sssd.conf'
PATHS = (u'/etc/openldap/ldap.conf', u'/etc/autofs.conf', u'/etc/autofs_ldap_auth.conf', u'/etc/resolv.conf', u'/etc/auto.appl',
         SSSD, u'/etc/chrony.conf', u'/etc/nslcd.conf', u'/etc/ntp.conf')
STD_SSSD = u'[sssd]\ndomains = example.com\n\n[domain/example.com]\nid_provider = ldap\nldap_uri = {uri1}\n' \
           u'ldap_default_bind_dn = {binddn}\nldap_default_authtok = {bindpw}\nSTD_LINE_ONLY_IN_BASE = 1\n'

def pick(t, path):
    # Tab 으로 path 줄까지 간다(한 바퀴 안에 있어야 함).
    for _ in range(len(PATHS) + 1):
        t.pump(0.1)
        if u'> [+] %s' % path in t.text() or u'> [-] %s' % path in t.text():
            return
        t.send(u'\t')
    t.wait(u'> [+] %s' % path, timeout=1.0)

def preview_run(conf, mask=False, env=None):
    argv = [ENGINE, '-preview-infra', 'base', '-config', conf] + (['-mask-secret'] if mask else [])
    r = Run(conf, rows=50, env=env, argv=argv)
    r.t.wait(u'[설정 파일 미리보기]')
    return r

def fake_editor():
    p = os.path.join(WORK, 'fake_editor.sh')
    write(p, u'#!/bin/sh\nprintf "ldap_network_timeout = 7\\n" >> "$1"\n')
    os.chmod(p, 0o755)
    return p

def is_subsequence(old, new):
    it = iter(new)
    return all(any(l == m for m in it) for l in old)

def p01_review():
    conf = newconf()
    r = Run(conf, rows=50)
    t = r.t
    to_review(t, u'svc2')
    t.wait(u'[설정 파일 미리보기]')
    t.wait(u'-- 공통 --')                             # 화면이 작아 아래쪽은 파일을 고르면 따라 내려온다
    for p in PATHS[:5]:
        t.wait(u'[+] ' + p)
    t.wait(u'위/아래 또는 Tab 파일 고르기')
    pick(t, u'/etc/ntp.conf')
    t.wait(u'-- RHEL 6·7 --')
    t.wait(u'/etc/ntp.conf  (공통 양식)')
    pick(t, SSSD)
    t.wait(u'-- RHEL 8·9 --')
    t.wait(u'/etc/sssd/sssd.conf  (표준본 없음')
    t.send(ENTER)
    t.wait(u'[-] ' + SSSD)
    t.wait(u'표준본 없음 — 불러오기 필요')
    t.wait(u'ldap_uri = ldap://10.9.0.1/ ldap://10.9.0.2/ ldap://10.9.0.3/')
    t.wait(u'ldap_default_bind_dn = uid=svc2,')
    t.send(ENTER)                                    # 다시 Enter: 접힘
    t.wait(u'[+] ' + SSSD)
    t.wait(u'ldap_default_bind_dn', gone=True)
    t.send(u'\x1b[Z')                                # Shift+Tab: 앞 파일로
    t.wait(u'> [+] /etc/auto.appl')
    cancel(t)
    r.end('cancelled', 11)
    ok(u'P-01 수동 추가 최종 확인: 미리보기 묶음·파일 목록, Tab 선택, Enter 펼침/접기, 표준본 없음 안내')

def p02_preview_infra():
    conf = newconf()
    std = os.path.join(os.path.dirname(conf), 'base', 'el8', 'etc', 'sssd', 'sssd.conf')
    os.makedirs(os.path.dirname(std), 0o700)
    write(std, STD_SSSD)
    os.chmod(std, 0o600)
    before = read(conf)
    for mask in (False, True):
        r = preview_run(conf, mask)
        t = r.t
        t.wait(u'/etc/sssd/sssd.conf  (표준본(참고용))')
        pick(t, SSSD)
        t.send(ENTER)
        t.wait(u'표준본 — 참고용입니다')
        t.wait(u'STD_LINE_ONLY_IN_BASE = 1')            # 표준본 전체 내용
        t.wait(u'domains = example.com')
        t.wait(u'ldap_uri = ldap://10.9.0.1/')          # 인프라 값
        t.wait(u'ldap_default_bind_dn = uid=basesvc,' + SUF)
        if mask:
            t.wait(u'ldap_default_authtok = ********')
            check(u'TEST_base' not in t.text(), u'-mask-secret 인데 bindpw 가 보임', t.text())
        else:
            t.wait(u'ldap_default_authtok = TEST_base')
            check(u'********' not in t.text(), u'가림 표시가 있음', t.text())
        t.send(ESC)
        r.end(None, 0)
        raw = re.sub(br'\x1b\[\?1049h.*?\x1b\[\?1049l', b'', t.raw, flags=re.S)
        check(b'TEST_base' not in raw, u'대체 화면 밖에 bindpw 가 나옴')
    check(read(conf) == before, u'미리보기가 설정 파일을 바꿈')
    ok(u'P-02 -preview-infra: 표준본 전체 내용에 인프라 값이 들어감, -mask-secret 이면 bindpw 대신 ********')

def p03_edit_save():
    conf = newconf()
    before = read(conf)
    r = preview_run(conf, env={'EDITOR': fake_editor()})
    t = r.t
    pick(t, SSSD)
    t.send(u'e')
    t.wait(u'공통 양식 편집: ' + SSSD)
    t.wait(u'이 양식은 인프라')                           # 적용 범위 경고
    t.wait(u'바뀐 줄')
    t.wait(u'+ ldap_network_timeout = 7')
    check(read(conf) == before, u'저장하기 전에 설정 파일이 바뀜')
    t.send(u'y')
    t.wait(u'공통 양식을 저장했습니다')
    t.wait(u'/etc/sssd/sssd.conf  (공통 양식)')
    after = read(conf).decode('utf-8')
    check(u'\n@template /etc/sssd/sssd.conf\n' in after, u'공통 @template 블록이 없음', after)
    check(u'ldap_network_timeout = 7' in after, u'편집한 줄이 없음', after)
    check(u'@template /etc/sssd/sssd.conf infra=' not in after, u'전용 양식이 만들어짐', after)
    check(is_subsequence(before.decode('utf-8').splitlines(), after.splitlines()), u'설정 파일의 다른 내용이 바뀜', after)
    bk = baks(conf)
    check(len(bk) == 1 and read(bk[0]) == before, u'.bak 이 없거나 원래 내용이 아님', str(bk))
    check(glob.glob(os.path.join(os.path.dirname(conf), 'work', 'template_edit', '*.edit')) == [], u'편집본이 남음')
    t.send(ESC)
    r.end(None, 0)
    ok(u'P-03 e 편집: 경고와 diff 확인 후 y 로 저장 -> 공통 @template 블록 생성, .bak 생성, 설정 파일의 다른 내용 유지')

def p04_edit_resume():
    conf = newconf()
    before = read(conf)
    env = {'EDITOR': fake_editor()}
    r = preview_run(conf, env=env)
    t = r.t
    pick(t, SSSD)
    t.send(u'e')
    t.wait(u'바뀐 줄')
    t.send(ESC)                                      # 나중에
    t.wait(u'편집본을 남겨 두었습니다')
    t.wait(u'편집 중인 사본 있음')
    edits = glob.glob(os.path.join(os.path.dirname(conf), 'work', 'template_edit', '*.edit'))
    check(len(edits) == 1 and u'ldap_network_timeout = 7' in read(edits[0]).decode('utf-8'), u'편집본이 남지 않음', str(edits))
    check(read(conf) == before and baks(conf) == [], u'나중에 인데 설정 파일이 바뀜')
    t.send(ESC)
    r.end(None, 0)
    r = preview_run(conf, env=env)
    t = r.t
    pick(t, SSSD)
    t.wait(u'편집 중인 사본 있음')
    t.send(u'e')
    t.wait(u'이어서 편집할까요')
    t.send(u'y')                                     # 이어서: 편집기가 한 줄 더 넣는다
    t.wait(u'바뀐 줄 (+ 추가 / - 삭제) 2줄')
    t.send(u'r')                                     # 원래대로
    t.wait(u'편집본을 지우고 원래대로')
    check(not os.path.exists(edits[0]), u'편집본이 안 지워짐')
    check(read(conf) == before and baks(conf) == [], u'원래대로 인데 설정 파일이 바뀜')
    t.send(ESC)
    r.end(None, 0)
    ok(u'P-04 e 편집 후 Esc(나중에): 편집본이 남고 다시 e 를 누르면 이어서 편집할까요 질문, y 이어서 편집, r 원래대로')

def p05_lag():
    conf = newconf()
    r = Run(conf, rows=50)
    t = r.t
    to_review(t, u'svc2')
    t.wait(u'[설정 파일 미리보기]')
    for p in PATHS:                                  # 모두 펼친다
        pick(t, p)
        t.send(ENTER)
        t.wait(u'> [-] ' + p)
    n = 30
    t.pump(0.3)
    mark = len(t.raw)
    t0 = time.time()
    t.send(UP * n)                                   # 펼친 채로 위: 옮겨 간 파일이 펼쳐지고, 첫 파일에서 멈춤
    last = t0
    while time.time() - last < 0.3:                  # 0.3 초 동안 새 출력이 없으면 화면이 따라온 것이다
        t.pump(0.02)
        if len(t.raw) != mark:
            mark, last = len(t.raw), time.time()
    lag = last - t0
    want = PATHS[0]
    check(u'> [-] ' + want in t.text() and t.text().count(u'[-] ') == 1, u'위 %d번 뒤 첫 파일만 펼쳐져 있어야 함' % n, t.text())
    check(lag < 1.0, u'화면이 키를 따라오는 데 %.2f 초 걸림' % lag, t.text())
    cancel(t)
    r.end('cancelled', 11)
    ok(u'P-05 파일마다 펼쳐 본 뒤 펼친 채로 위 %d번 연속: 화면이 %.2f 초 안에 따라옴' % (n, lag))

NODE_PW = u'NODEpw_k8Q2'
NODE_SSSD = u'[sssd]\ndomains = example.com\n\n[domain/example.com]\nid_provider = ldap\nldap_uri = ldap://old/\n' \
            u'ldap_default_bind_dn = uid=old,dc=example,dc=com\nldap_default_authtok = %s\ncache_credentials = True\n' % NODE_PW

def fake_nodes():
    # test_change.py 의 base_import 와 같은 가짜 gossh(testdata/fakegossh.sh): 노드는 FAKE_BASE/<노드> 폴더다.
    d = tempfile.mkdtemp(dir=WORK)
    nodes = os.path.join(d, 'nodes')
    for host, ver in ((u'n8', u'8.10'), (u'n7', u'7')):
        root = os.path.join(nodes, host)
        os.makedirs(os.path.join(root, 'etc', 'sssd'))
        write(os.path.join(root, 'etc', 'os-release'), u'ID="rocky"\nVERSION_ID="%s"\n' % ver)
        write(os.path.join(root, 'etc', 'resolv.conf'), u'search example.com\nnameserver 10.1.1.1\n')
    write(os.path.join(nodes, 'n8', 'etc', 'sssd', 'sssd.conf'), NODE_SSSD)
    write(os.path.join(nodes, 'n8', 'etc', 'chrony.conf'), u'server 10.1.2.1 iburst\n')
    write(os.path.join(nodes, 'n7', 'etc', 'ntp.conf'), u'server 10.1.2.1 iburst\n')
    os.mkdir(os.path.join(d, 'bin'))
    env = {'FAKE_BASE': nodes, 'FAKE_LOG': os.path.join(d, 'gossh.log'), 'FAKE_BIN': os.path.join(d, 'bin')}
    return nodes, env, ['-gossh', os.path.join(HERE, 'testdata', 'fakegossh.sh'), '-root', '/fake']

def preview_import_run(conf, env, extra):
    r = Run(conf, rows=50, env=env, argv=[ENGINE, '-preview-infra', 'base', '-config', conf] + extra)
    r.t.wait(u'[설정 파일 미리보기]')
    return r

def p06_arrows():
    conf = newconf()
    r = preview_run(conf)
    t = r.t
    t.wait(u'위/아래 또는 Tab 파일 고르기')
    t.wait(u'> [+] /etc/openldap/ldap.conf')
    t.send(DOWN)
    t.wait(u'> [+] /etc/autofs.conf')                 # 접힌 채로 아래: 커서만 옮김
    t.send(ENTER)
    t.wait(u'> [-] /etc/autofs.conf')
    t.send(DOWN)
    t.wait(u'> [-] /etc/autofs_ldap_auth.conf')       # 펼친 채로 아래: 옮겨 간 파일이 펼쳐지고
    t.wait(u'  [+] /etc/autofs.conf')                 # 이전 파일은 접힘
    check(t.text().count(u'[-] ') == 1, u'하나만 펼쳐져 있어야 함', t.text())
    t.send(UP)
    t.wait(u'> [-] /etc/autofs.conf')
    t.send(ENTER)
    t.wait(u'> [+] /etc/autofs.conf')
    t.send(DOWN)
    t.wait(u'> [+] /etc/autofs_ldap_auth.conf')
    check(u'[-] ' not in t.text(), u'접은 뒤에는 옮겨도 펼치지 않아야 함', t.text())
    t.send(ESC)
    r.end(None, 0)
    ok(u'P-06 미리보기 전용 화면: 위/아래로 파일 이동, 펼친 채로 옮기면 옮겨 간 파일만 펼쳐짐(아코디언), Enter 로 접으면 접힌 채로 이동')

def p07_import_one():
    conf = newconf()
    nodes, env, extra = fake_nodes()
    base = os.path.join(os.path.dirname(conf), 'base')
    std = os.path.join(base, 'el8', 'etc', 'sssd', 'sssd.conf')
    r = preview_import_run(conf, env, extra)
    t = r.t
    t.wait(u'i 이 파일 불러오기')
    t.wait(u'I 모두 불러오기')
    pick(t, SSSD)
    t.wait(u'/etc/sssd/sssd.conf  (표준본 없음')
    t.send(u'i')
    t.wait(u'RHEL 8·9 노드:')
    t.send(u'n8' + ENTER)
    t.wait(u'표준본을 저장했습니다: /etc/sssd/sssd.conf')     # 표준본이 없던 파일은 묻지 않고 저장
    t.wait(u'/etc/sssd/sssd.conf  (표준본(참고용))')          # 미리보기를 새 표준본으로 다시 만듦
    body = read(std).decode('utf-8')
    check(u'cache_credentials = True' in body and u'{bindpw}' in body and NODE_PW not in body, u'표준본 내용이 다름', body)
    check(read(os.path.join(nodes, 'n8', 'etc', 'sssd', 'sssd.conf')).decode('utf-8') == NODE_SSSD, u'노드 파일이 바뀜')
    # 노드 파일이 바뀐 뒤 다시 불러오면 저장 전에 바뀐 줄을 +/- 없이 보여 준다.
    write(os.path.join(nodes, 'n8', 'etc', 'sssd', 'sssd.conf'), NODE_SSSD.replace(u'cache_credentials = True', u'cache_credentials = False'))
    t.send(u'i')
    t.wait(u'RHEL 8·9 노드:')
    t.send(u'n8' + ENTER)
    t.wait(u'기존 표준본과 다른 파일이 있습니다')
    t.wait(u'바뀐 줄  예전: cache_credentials = True  →  새: cache_credentials = False')
    t.wait(u'y = 저장')
    check(not re.search(u'(?m)^ *[+-] ', t.text()), u'+/- 기호로 보임', t.text())
    check(u'cache_credentials = True' in read(std).decode('utf-8'), u'확인하기 전에 저장함')
    t.send(u'y')
    t.wait(u'표준본을 저장했습니다: /etc/sssd/sssd.conf')
    check(u'cache_credentials = False' in read(std).decode('utf-8'), u'y 인데 저장하지 않음')
    check(len(glob.glob(os.path.join(base, 'el8.bak.*'))) == 1, u'.bak 이 없음', str(os.listdir(base)))
    t.send(ESC)
    r.end(None, 0)
    ok(u'P-07 미리보기에서 i: 가짜 gossh 노드에서 파일 하나를 읽어 표준본으로 저장, 다시 불러오면 "바뀐 줄 예전 → 새" 확인 후 y 로 저장(.bak 보관)')

def p08_import_all():
    conf = newconf()
    nodes, env, extra = fake_nodes()
    base = os.path.join(os.path.dirname(conf), 'base')
    r = preview_import_run(conf, env, extra)
    t = r.t
    t.send(u'I')
    t.wait(u'표준본 불러오기: 9개 모두')
    t.wait(u'RHEL 8·9 노드:')
    t.send(u'n8' + ENTER)
    t.wait(u'RHEL 6·7 노드:')
    t.send(u'n7' + ENTER)
    t.wait(u'표준본을 저장했습니다')
    t.wait(u'/etc/chrony.conf  (표준본(참고용))')
    for p in (u'common/etc/resolv.conf', u'el8/etc/sssd/sssd.conf', u'el8/etc/chrony.conf', u'el7/etc/ntp.conf'):
        check(os.path.exists(os.path.join(base, p)), u'표준본이 없음: ' + p)
    check(not os.path.exists(os.path.join(base, 'el7', 'etc', 'nslcd.conf')), u'노드에 없는 파일을 만듦')
    # 노드 OS 가 맞지 않으면 오류만 보이고 저장하지 않는다(이전 표준본 유지).
    before = read(os.path.join(base, 'el8', 'etc', 'chrony.conf'))
    t.send(u'I')
    t.wait(u'RHEL 8·9 노드:')
    t.send(u'n7' + ENTER)
    t.wait(u'RHEL 6·7 노드:')
    t.send(ENTER)
    t.wait(u'표준본을 불러오지 못했습니다')
    flat = re.sub(u'\\s', u'', t.text())                 # 안내가 여러 줄로 나뉘어도 찾는다
    check(u'RHEL8·9노드가아닙니다' in flat and u'아무것도저장하지않았습니다' in flat, u'OS 오류 안내가 없음', t.text())
    check(read(os.path.join(base, 'el8', 'etc', 'chrony.conf')) == before, u'오류인데 표준본이 바뀜')
    t.send(ESC)
    r.end(None, 0)
    r = preview_run(conf, mask=True)                  # auto_setup 용 가림 모드에는 i/I 가 없다
    r.t.wait(u'Esc 나가기')
    check(u'불러오기' not in r.t.text().split(u'쓸 수 있는 키')[-1], u'가림 모드에 i/I 안내가 있음', r.t.text())
    r.t.send(ESC)
    r.end(None, 0)
    ok(u'P-08 미리보기에서 I: 두 노드를 물어 9개 표준본을 묶음별로 저장, 노드 OS 가 다르면 저장하지 않음, -mask-secret 에는 i/I 없음')

###############################################################################

def main():
    try:
        if sys.argv[1:] == ['in-container']:
            tests = [c_full, c_readonly]
        else:
            tests = [interface, u01_base, u02_direct, u03_once, u04_moves, u04_signals, u04_hangup_and_panic, u05_errors,
                     u06_kill, u06_container, u07_two, u08_files, u09_sizes, paste_and_keys,
                     p01_review, p02_preview_infra, p03_edit_save, p04_edit_resume, p05_lag,
                     p06_arrows, p07_import_one, p08_import_all]
            if sys.argv[1:]:
                tests = [t for t in tests if t.__name__ in sys.argv[1:]]
        for t in tests:
            test(t)
        if sys.argv[1:] != ['in-container']:
            if not FAILED:
                ok(u'U-11 모든 실행의 표준출력·표준오류·결과·로그·임시 파일과 대체 화면 밖의 출력에서 시험용 bindpw 0건')
            print(u'\n==============================\n PASS: %d   FAIL: %d\n==============================' % (PASS, len(FAILED)))
    finally:
        shutil.rmtree(WORK, ignore_errors=True)
    sys.exit(1 if FAILED else 0)

main()
