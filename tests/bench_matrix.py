#!/usr/bin/env python3
"""Random combinations of options, patterns and inputs, timed against grep.
usage: python3 tests/bench_matrix.py RGREP WORKDIR [SEED] [SECONDS]
A case counts as slower when grep's median is more than 5% and 0.3 ms faster;
such cases are measured again with more runs before they are reported."""
import glob, json, os, random, statistics, sys, time

rgrep, work = os.path.abspath(sys.argv[1]), sys.argv[2]
random.seed(int(sys.argv[3]) if len(sys.argv) > 3 else 1)
budget = int(sys.argv[4]) if len(sys.argv) > 4 else 500
os.makedirs(work + '/l', exist_ok=True)
os.chdir(work)
if os.path.lexists('l/grep'):
    os.remove('l/grep')
os.symlink(rgrep, 'l/grep')
G, R = '/usr/bin/grep', os.path.abspath('l/grep')

WORDS = 'link down up mounted session opened closed retry latency queue nvme0 eth1 GPU fabric manager started'.split()

def line(i):
    if random.random() < 2e-5:
        return '2026-12-01 svr0001 kernel: ERROR nvme0 I/O timeout\n'
    if i % 997 == 5:
        return '2026-12-02 svr0002 app: 경고 디스크 사용량 초과\n'
    return '2026-12-%02d svr%04d app[%d]: INFO %s\n' % (random.randint(1, 28), random.randint(0, 9999), random.randint(1, 60000), ' '.join(random.choices(WORDS, k=5)))

def make(name, size):
    with open(name, 'w') as f:
        n = i = 0
        while n < size:
            l = line(i)
            f.write(l)
            n += len(l.encode())
            i += 1

if not os.path.exists('done'):
    state = random.getstate()
    random.seed(3)
    open('empty', 'w').close()
    for name, size in (('tiny', 200), ('small', 100_000), ('mid', 5_000_000), ('m50', 50_000_000)):
        make(name, size)
    open('big', 'wb').write(open('m50', 'rb').read() * 10)
    with open('long', 'w') as f:
        for i in range(6):
            f.write(' '.join(random.choices(WORDS, k=1_500_000)) + (' ERROR timeout' if i == 3 else '') + '\n')
    open('bin', 'wb').write(b'abc INFO \0\x01\x02 ERROR\nx INFO\n' * 20000)
    for d, n, src in (('few', 5, 'tiny'), ('many', 300, 'tiny'), ('hundreds', 2000, 'small')):
        os.makedirs(d + '/sub', exist_ok=True)
        blob = open(src, 'rb').read()
        for i in range(n):
            open('%s/%sf%04d' % (d, 'sub/' if i % 7 == 0 else '', i), 'wb').write(blob)
    open('done', 'w').close()
    random.setstate(state)

def run(prog, args, files, pipe, env):
    out = os.open('out', os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o644)
    err = os.open('err', os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o644)
    acts = [(os.POSIX_SPAWN_DUP2, out, 1), (os.POSIX_SPAWN_DUP2, err, 2)]
    start, cat = time.perf_counter(), None
    if pipe:
        r, w = os.pipe()
        cat = os.posix_spawn('/bin/cat', ['cat', pipe], env, file_actions=[(os.POSIX_SPAWN_DUP2, w, 1), (os.POSIX_SPAWN_DUP2, err, 2), (os.POSIX_SPAWN_CLOSE, r)])
        os.close(w)
        acts.append((os.POSIX_SPAWN_DUP2, r, 0))
    p = os.posix_spawn(prog, [prog] + args + files, env, file_actions=acts)
    if pipe:
        os.close(r)
    _, status = os.waitpid(p, 0)
    if cat:
        os.waitpid(cat, 0)
    took = time.perf_counter() - start
    os.close(out)
    os.close(err)
    return took, os.waitstatus_to_exitcode(status)

def measure(args, files, pipe, env, reps):
    a, b, same = [], [], True
    for i in range(reps):
        t1, c1 = run(G, args, files, pipe, env)
        o1 = open('out', 'rb').read() if i == 0 else None
        t2, c2 = run(R, args, files, pipe, env)
        if i == 0:
            o2 = open('out', 'rb').read()
            if '-r' in args:
                same = sorted(o1.split(b'\n')) == sorted(o2.split(b'\n')) and c1 == c2
            else:
                same = o1 == o2 and c1 == c2
        a.append(t1)
        b.append(t2)
        if i >= 2 and sum(a) + sum(b) > 4:
            break
    return statistics.median(a), statistics.median(b), same

def slower(g, r):
    return r > g * 1.05 and r - g > 0.0003

PATTERNS = {'common': ['INFO'], 'rare': ['ERROR'], 'none': ['zzzqqq'], 'empty': [''], 'dot': ['.'], 'regex': ['ERR[A-Z]+: ?nvme'],
    'repeat': ['svr[0-9]{4} kernel'], 'start': ['^2026-12-01'], 'end': ['timeout$'], 'alt': ['ERROR|timeout'], 'dotstar': ['.*ERROR.*'],
    'multi': ['-e', 'ERROR', '-e', 'fatal', '-e', 'zzz'], 'backref': ['(nv)me0 .*\\1'], 'korean': ['경고'], 'words': ['\\w+: \\w+ nvme'],
    'posix': ['[[:upper:]]{5} nvme'], 'digits': ['[0-9]+\\.[0-9]+'], 'letter': ['a'], 'long': ['[a-z]{8,}']}
INPUTS = [(n, [n], None) for n in ('empty', 'tiny', 'small', 'mid', 'm50', 'big', 'long', 'bin')]
INPUTS += [(d, sorted(glob.glob(d + '/f*')), None) for d in ('few', 'many', 'hundreds')]
INPUTS += [('r_' + d, [d], None) for d in ('few', 'many', 'hundreds')]
INPUTS += [('p_' + n, [], n) for n in ('tiny', 'small', 'mid', 'm50', 'big')]
OPTIONS = '-i -v -w -x -c -l -L -n -o -b -h -H -q -s -a -I -F -P -z -A2 -B2 -C2 -C0 -m1 -m100 --color=always'.split()

started, total, slow, differ = time.time(), 0, [], []
while time.time() - started < budget:
    inp, files, pipe = random.choice(INPUTS)
    pname = random.choice(list(PATTERNS))
    pat = PATTERNS[pname]
    opts = random.sample(OPTIONS, random.choice([0, 0, 1, 1, 1, 2, 2, 3]))
    if '-F' in opts and '-P' in opts:
        opts.remove('-P')
    if '-F' not in opts and '-P' not in opts:
        opts.append('-E')
    if '-P' in opts and pname == 'multi':
        continue
    if '-o' in opts and inp.endswith('big') and pname in ('empty', 'dot', 'letter', 'common'):
        opts.remove('-o')
    if inp.startswith('r_'):
        opts.append('-r')
    env = {'PATH': '/usr/bin:/bin', 'LC_ALL': random.choice(['C', 'C.UTF-8', 'C.UTF-8'])}
    args = opts + (pat if pat[0] == '-e' else ['--', pat[0]])
    g, r, same = measure(args, files, pipe, env, 7)
    total += 1
    if not same:
        differ.append((inp, args, env['LC_ALL']))
    if slower(g, r):
        g, r, _ = measure(args, files, pipe, env, 15)
        if slower(g, r):
            slow.append((r / g, r - g, inp, ' '.join(args), env['LC_ALL'], g, r))
print('%d cases, %d slower, %d differ' % (total, len(slow), len(differ)))
print('worst ratio %.1f, slower by more than 50%%: %d, by more than 20ms: %d' % (max([s[0] for s in slow] + [0]), sum(s[0] > 1.5 for s in slow), sum(s[1] > 0.02 for s in slow)))
for s in sorted(slow, key=lambda s: -s[1]):
    print('SLOW %-9s %-46s %-7s grep %.4f rgrep %.4f' % s[2:])
for d in differ:
    print('DIFF', d)
