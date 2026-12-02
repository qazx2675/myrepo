# -*- coding: utf-8 -*-
# test_link_ssh.py — test_link_ssh.sh 가 부르는 PTY 시험 (podman exec -it 로 관리 노드 안에서 두 툴을 실행)
import os, sys, re, time, subprocess
sys.argv = sys.argv[:1]
import test_change as tc
from test_change import S, check, ok, ng, FAKE_BINDPW, Q_INFRA, Q_RESTART, Q_MOVE, Q_APPLY, Q_IPAPPLY, Q_LINK, rd

MGR = 'ipldap-lmgr'
CONF = u'''# 시험용 설정
binddn_suffix = ou=user,ou=system,dc=example,dc=com
site.MR.uri_order    = uri2,uri1,uri3
site.DSR-B.uri_order = uri3,uri2,uri1
s4.enabled = false

infra.nv.dns    = 10.70.1.1, 10.70.1.2
infra.nv.ntp    = 10.70.2.1, 10.70.2.2
infra.nv.uri1   = ldap://10.70.0.1/
infra.nv.uri2   = ldap://10.70.0.2/
infra.nv.uri3   = NONE
infra.nv.binddn = uid=svc,ou=user,ou=system,dc=example,dc=com
infra.nv.bindpw = %s
infra.nv.default_site = MR
infra.nv.vip.vip1.net = 10.1.10.0/24
infra.nv.vip.vip1.dns = 10.71.1.1, 10.71.1.2, 10.71.1.3
infra.nv.vip.vip1.ntp = 10.71.2.1, 10.71.2.2, 10.71.2.3
infra.nv.vip.vip2.net = 10.1.20.0/24
infra.nv.vip.vip2.dns = 10.72.1.1
infra.nv.vip.vip2.ntp = 10.72.2.1
infra.nv.site.MR.storage       = nv-mr
infra.nv.site.MR.mountpoint    = /appl_mr
infra.nv.site.MR.wappl_mount   = /wappl_mr
infra.nv.site.DSR-B.storage    = nv-dsrb
infra.nv.site.DSR-B.mountpoint = /appl_dsrb
''' % FAKE_BINDPW

def px(*args):
    p = subprocess.Popen(['podman'] + list(args), stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    return p.returncode, p.communicate()[0].decode('utf-8', 'replace')

def mgr_sh(cmd):
    p = subprocess.Popen(['podman', 'exec', MGR, 'bash', '-c', cmd], stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    out = p.communicate()[0].decode('utf-8', 'replace')
    return p.returncode, out

def node(n, cmd):
    p = subprocess.Popen(['podman', 'exec', 'ipldap-l%d' % n, 'bash', '-c', cmd], stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    out = p.communicate()[0].decode('utf-8', 'replace')
    return p.returncode, out

def put(path, text):
    local = os.path.join(os.environ['L_WORK'], 'tmp_put')
    open(local, 'wb').write(text.encode('utf-8'))
    subprocess.check_call(['podman', 'cp', local, '%s:%s' % (MGR, path)])

def pty(cmd, name, env=None):
    args = ['podman', 'exec', '-it']
    for k, v in (env or {}).items():
        args += ['-e', '%s=%s' % (k, v)]
    args += [MGR, 'bash', '-c', cmd]
    return S(args, env=dict(os.environ, TERM='xterm'), cwd='/', name=name)

def main():
    put('/opt/ldap tool/conf/ldap_config.conf', CONF)
    put('/opt/ldap tool/conf/assets.txt', 'ipl-n1\tMR\nipl-n2\tDSR-B\n')
    put('/opt/ip change/tester.txt', 'ipl-n1 10.1.10.5\nipl-n2 10.1.20.7\n')
    put('/opt/fake/ipmap.txt', 'ipl-n1 OK\nipl-n2 already\n')
    mgr_sh("chmod 600 '/opt/ldap tool/conf/ldap_config.conf'; echo 'ipl-n1' > '/opt/ldap tool/tester.txt'")
    env = {'LDAPC_USER': 'tester', 'IPC_USER': 'tester', 'IPC_ENGINE': '/opt/fake/ip', 'FAKEIP_MAP': '/opt/fake/ipmap.txt'}
    print('[E2E] IP 연계(가짜 IP 엔진) -> LDAP 적용(재시작 N + 이동 Y, 실제 gossh/SSH) -> 안내된 명령 실행')
    s = pty("'/opt/ip change/ip_change.sh'", 'ssh_link', env)
    s.expect(Q_IPAPPLY); s.send('y'); s.expect(Q_LINK); s.send('y')
    s.expect(Q_INFRA); s.send('1')
    s.expect('재부팅 전에는 보통 N'); s.expect(Q_RESTART); s.send('N')
    s.expect(Q_MOVE); s.send('Y')
    s.expect(Q_APPLY); s.send('y')
    rc = s.finish(180); p = s.plain()
    check(rc == 0 and '적용 성공 2대' in p and '마운트 보류' in p and 'LDAP 변경 종료 (종료 코드 0)' in p, 'I-02 IP -> LDAP 연계가 실제 gossh/SSH 로 끝까지 성공 (종료 코드 0, 마운트는 보류)', 'rc=%s\n%s' % (rc, p[-1800:]))
    r1, out1 = node(1, 'cat /etc/resolv.conf; ls /root; ls /etc/auto.appl 2>&1 | head -1; cat /root/auto.appl')
    r2, out2 = node(2, 'cat /etc/resolv.conf')
    check('nameserver 10.71.1.1' in out1 and 'nameserver 10.71.1.3' in out1 and 'nameserver 10.72.1.1' in out2 and 'nameserver 10.72.1.2' not in out2,
          'V-03 새 IP 의 대역으로 적용됨: ipl-n1(10.1.10.5) vip1 DNS 3개, ipl-n2(10.1.20.7) vip2 DNS 1개', out1 + out2)
    check('mv_appl.sh' in out1 and 'auto.appl' in out1 and 'No such file' in out1 and 'nv-mr:/appl_mr' in out1, 'A-01 노드에 /root/auto.appl 과 mv_appl.sh 가 있고 /etc/auto.appl 은 없음', out1)
    m = re.search(r'네트워크 작업이 끝난 뒤 실행하십시오:\n  (.*)\n', p)
    m2 = re.search(r'/appl 마운트까지 확인하십시오.*:\n  (.*)\n', p)
    check(bool(m and m2), '이동 후 안내(gossh 명령, -check 명령)가 나옴', p[-1500:])
    if not (m and m2):
        return
    gcmd, ccmd = m.group(1), m2.group(1)
    print('  안내된 gossh 명령: ' + gcmd.replace(os.environ['L_WORK'], '<work>'))
    rc, out = mgr_sh(gcmd)
    r1, a1 = node(1, 'cat /etc/auto.appl; ls /root; cat /var/log/svc.log | tr "\n" ","')
    check(rc == 0 and 'nv-mr:/appl_mr' in a1 and 'keep.txt' in a1 and 'mv_appl.sh' not in a1 and 'auto.appl' not in a1.split('/appl')[-1].split('\n', 1)[-1] and 'autofs' in a1,
          'A-04 안내된 gossh 명령을 그대로 실행: 원복과 재시작이 성공하고 mv_appl.sh 만 지워짐 (/root 의 다른 파일은 유지)', 'rc=%s\n%s\n%s' % (rc, out[-600:], a1))
    r1, a2 = node(2, 'cat /etc/auto.appl; ls /root')
    check('nv-dsrb:/appl_dsrb' in a2 and 'mv_appl.sh' not in a2, 'A-04 두 번째 노드도 같음', a2)
    print('  안내된 -check 명령: ' + ccmd.replace(os.environ['L_WORK'], '<work>'))
    s = pty(ccmd, 'ssh_check', {k: v for k, v in env.items() if k != 'LDAPC_USER'})
    s.expect(Q_INFRA); s.send('1'); s.expect('선택 (1 또는 2): '); s.send('1')
    rc = s.finish(120); p3 = s.plain()
    check(rc == 0 and '마운트 OK    /appl = nv-mr:/appl_mr' in p3 and '마운트 OK    /appl = nv-dsrb:/appl_dsrb' in p3 and '모두 OK' in p3 and re.search(r'ipl-n1 +OK .*dns/ntp=vip1', p3),
          'M-06 안내된 -check 를 그대로 실행하면 이동 후 마운트가 같아 OK (-hosts targets.txt 로 새 IP 의 vip1/vip2 로 체크)', 'rc=%s\n%s' % (rc, p3[-1500:]))
    # 롤백: 재시작 Y (systemd 시험용 unit), 실제 SSH
    s = pty("'/opt/ldap tool/ldap_change.sh' -rollback", 'ssh_rollback', {'LDAPC_USER': 'tester'})
    s.expect(Q_RESTART); s.send('Y'); s.expect('되돌릴까요? (y/N): '); s.send('y')
    rc = s.finish(120)
    r1, a3 = node(1, 'cat /etc/auto.appl; cat /etc/resolv.conf')
    check(rc == 0 and 'oldstore:/applX' in a3 and 'nameserver 8.8.8.8' in a3, 'R-01 실제 SSH 로 -rollback 이 되돌림 (종료 코드 0)', 'rc=%s\n%s' % (rc, a3))
    bad = []
    for name, txt in tc.SCREENS:
        if tc.FAKE_BINDPW in re.sub(r'수동 입력 화면을 시작합니다.*?수동 입력한 인프라', '', txt, flags=re.S):
            bad.append(name)
    rc, o = mgr_sh("grep -rl '%s' '/opt/ldap tool/LOG' '/opt/ip change/LOG' '/opt/ldap tool/work' /tmp 2>/dev/null" % FAKE_BINDPW)
    check(not bad and not o.strip(), 'R-05 두 툴의 LOG, work, 임시 폴더, 화면 출력에 시험용 bindpw 가 없음', '%s %s' % (bad, o))
    check(sorted(x for x in os.listdir(os.environ['L_WORK']) if x.startswith('tmp.')) == [], '호스트 임시 폴더 정리')

if __name__ == '__main__':
    # test_change 가 만든 임시 폴더는 쓰지 않으므로 바로 지운다
    import shutil
    shutil.rmtree(tc.WORK, ignore_errors=True)
    try:
        main()
    finally:
        pass
    print('')
    print('==============================')
    print(' PASS: %d   FAIL: %d' % (tc.PASS, len(tc.FAILED)))
    print('==============================')
    for f in tc.FAILED:
        print('  실패: ' + f)
    sys.exit(1 if tc.FAILED else 0)
