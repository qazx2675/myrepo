#!/usr/bin/env python3
"""help_examples.py — `bash bios.sh -h <명령>` 과 `auth_info <명령> -h` 가 보여 주는 실행 결과 예시(help/*.txt)를 만들거나 확인한다.

  python3 testcase/help_examples.py check          # 지금 출력과 help/*.txt 가 같은지 (다르면 종료코드 1)
  python3 testcase/help_examples.py update         # 다시 만들기 (화면 글자를 바꿨을 때)

모의 BMC 여러 대를 127.0.0.11~ 의 443 포트에 띄우고, 새 폴더에 설치한 두 툴을 가상 터미널에서 실제로 실행한 화면을 받아 적는다.
주소는 문서용 192.0.2.x 로, 시각과 걸린 시간은 정해진 값으로 바꾼다. 리눅스, root(443 포트), go 가 필요하다. 실제 서버에는 접속하지 않는다.
"""
import fcntl, json, os, pty, re, select, shutil, struct, subprocess, sys, termios, time

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
W, H = 150, 24
HOSTS = {"svr001": 11, "svr002": 12, "ser005": 15, "ser007": 17, "svr008": 18, "ucsm01": 31}


def sh(cmd, cwd=ROOT, **kw):
    r = subprocess.run(cmd, shell=True, cwd=cwd, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, **kw)
    if r.returncode:
        sys.exit(f"실패: {cmd}\n{r.stdout[-3000:]}")
    return r.stdout


def run(cwd, cmd, steps=(), limit=20, size=(H, W)):
    """가상 터미널에서 cmd 를 돌리고 화면으로 나온 글을 돌려준다. steps: [(기다릴 글, 보낼 키)]"""
    pid, fd = pty.fork()
    if pid == 0:
        os.chdir(cwd)
        for k in ("BIOS_SCREEN", "LANG", "LC_CTYPE"):
            os.environ.pop(k, None)
        os.environ.update(TERM="xterm", LC_ALL="C.UTF-8", NO_COLOR="1", BIOS_SCREEN="utf8", HOME=os.path.join(T, "home"))
        os.execvp("bash", ["bash", "-c", cmd])
    fcntl.ioctl(fd, termios.TIOCSWINSZ, struct.pack("HHHH", size[0], size[1], 0, 0))
    buf, pos, end, steps = b"", 0, time.time() + limit, list(steps)
    while time.time() < end:
        if select.select([fd], [], [], 0.1)[0]:
            try:
                d = os.read(fd, 65536)
            except OSError:
                break
            if not d:
                break
            buf += d
        if steps:
            i = buf.find(steps[0][0].encode(), pos)
            if i >= 0:
                time.sleep(0.25)
                pos = len(buf)
                for c in steps[0][1]:
                    os.write(fd, c.encode())
                    time.sleep(0.01)
                steps.pop(0)
    try:
        os.kill(pid, 9)
    except OSError:
        pass
    os.waitpid(pid, 0)
    if steps:
        print(f"경고: 기다린 글이 안 나옴 {steps[0]!r}\n{buf.decode('utf8', 'replace')[-1500:]}", file=sys.stderr)
    return buf.decode("utf8", "replace")


def plain(s):
    """줄 단위 명령의 출력: 진행 줄은 마지막 모습만 남긴다."""
    s = s.replace("\r\n", "\n")
    out = []
    for l in s.split("\n"):
        l = re.sub(r"\x1b\[[0-9;?]*[a-zA-Z]", "", l.split("\r")[-1] or l.rstrip("\r").split("\r")[-1])
        out.append(l.rstrip())
    return "\n".join(out).strip("\n")


def frame(s, has):
    """has 가 들어 있는 마지막 전체 화면."""
    fs = [f for f in s.split("\x1b[?1049l")[0].split("\x1b[H")[1:] if has in f]
    if not fs:
        sys.exit(f"화면을 못 찾음: {has}")
    ls = [re.sub(r"\x1b\[[0-9;?]*[a-zA-Z]", "", l).rstrip() for l in fs[-1].replace("\r", "").split("\n")]
    out = []
    for l in ls:
        if l or (out and out[-1]):
            out.append(l)
    return "\n".join(out).strip("\n")


def norm(s):
    for h, n in HOSTS.items():
        s = s.replace(f"127.0.0.{n}", f"192.0.2.{n}")
    s = s.replace("127.0.0.21", "192.0.2.21").replace(BIOS, "/root/redfish").replace(AUTH, "/opt/auth_info").replace(T, "/root")
    s = re.sub(r" -hosts \S*hosts\b", "", s)
    s = re.sub(r"(?<!\d)20\d{6}_\d{6}(_\d+(?!\d))?", "20261224_230412", s)
    s = re.sub(r"\b20\d\d-\d\d-\d\d(?: \d\d:\d\d)?(?::\d\d)?\b", lambda m: "2026-12-24 23:04:12"[: len(m[0])], s)
    s = re.sub(r"\.bak\.\d+-\d+", ".bak.20261224-230412", s)
    s = re.sub(r"만료=\S+", "만료=2027-12-24", s)
    s = re.sub(r"~ \d\d:\d\d:\d\d", "~ 23:04:15", s)
    s = re.sub(r"경과 \d\d:\d\d", "경과 00:03", s)
    s = re.sub(r"\b\d+ms\b", "3ms", s)
    s = re.sub(r"(CPU 평균|최대|메모리 평균) [\d.]+(%|MB)", lambda m: f"{m[1]} {'1.0%' if m[2] == '%' else '12MB'}", s)
    s = re.sub(r"/Sessions/\d+", "/Sessions/1", s)
    return s


def cut(s, first, last=0):
    """긴 출력은 앞 first 줄과 뒤 last 줄만."""
    ls = s.split("\n")
    if len(ls) <= first + last + 1:
        return s
    return "\n".join(ls[:first] + ["  … (가운데 줄임) …" if last else "  … (아래 줄임) …"] + (ls[-last:] if last else []))


def after(s, mark):
    i = s.find(mark)
    if i < 0:
        sys.exit(f"못 찾음: {mark}\n{s[-1500:]}")
    return s[i:]


def setup():
    global T, BIOS, AUTH, procs
    T = "/tmp/hlp"  # 바꿔 적을 경로(/root/redfish, /opt/auth_info)와 글자 수가 같아야 표가 어긋나지 않는다
    if os.path.exists(T):
        sys.exit(f"{T} 가 이미 있습니다 (다른 실행이 끝났으면 지우고 다시 하십시오)")
    os.mkdir(T, 0o700)
    BIOS, AUTH = T + "/bios", T + "/authi"
    os.makedirs(BIOS + "/bin")
    os.makedirs(T + "/home")
    go = os.environ.get("GO", "go")
    jobs = [f"{go} build -o {BIOS}/bin/biostool ./cmd/biostool", f"{go} build -tags acctonly -o {T}/core ./cmd/biostool",
            f"{go} build -o {T}/tui ./cmd/auth_info", f"{go} build -o {T}/mockbmc ./cmd/mockbmc", f"{go} build -o {T}/mockucsm ./cmd/mockucsm"]
    for p in [subprocess.Popen(j, shell=True, cwd=ROOT) for j in jobs]:
        if p.wait():
            sys.exit("빌드 실패")
    sh(f"cp -r *.sh profiles help fonts *.example {BIOS}/ 2>/dev/null; true")
    os.makedirs(AUTH + "/bin")
    sh(f"cp dist/*.sh dist/LINK_VERSION dist/*.example encrypt.sh lib.sh {AUTH}/ && cp -r help {AUTH}/ 2>/dev/null; cp {T}/core {AUTH}/bin/auth_info_core && cp {T}/tui {AUTH}/bin/auth_info")
    with open(T + "/hosts", "w") as f:
        for h, n in HOSTS.items():
            f.write(f"127.0.0.{n} {h}-m\n")
    tree = T + "/svr001"
    shutil.copytree(ROOT + "/testdata/dell-r660", tree)
    n = 0
    for d, _, fs in os.walk(tree):
        for x in fs:
            p = os.path.join(d, x)
            s = open(p, encoding="utf8").read()
            if re.search(r'"ProcCStates": *"Enabled"', s) and "Bios" in p:
                open(p, "w", encoding="utf8").write(re.sub(r'("ProcCStates": *)"Enabled"', r'\1"Disabled"', s))
                n += 1
    assert n, "svr001 값을 바꾸지 못함"
    blade = lambda n, ht: {"dn": f"sys/chassis-1/blade-{n}", "class": "computeBlade", "sp_name": f"csv{n:03d}", "model": "UCSB-B200-M5",
                           "bios": {"biosVfCPUPerformance": {"vpCPUPerformance": "hpc"}, "biosVfIntelHyperThreadingTech": {"vpIntelHyperThreadingTech": ht}}}
    json.dump({"user": "opsadmin", "password": "Example-opsadmin", "servers": [blade(1, "enabled"), blade(2, "disabled")]}, open(T + "/ucsm.json", "w"))
    procs = []
    for h, t, u in (("svr001", tree, "opsadmin"), ("svr002", "testdata/dell-r660", "opsadmin"),
                    ("ser005", "testdata/hpe-dl360gen11", "rfadmin"), ("ser007", "testdata/lenovo-sr650v3", "opsadmin")):
        procs.append(subprocess.Popen([T + "/mockbmc", "-dir", t, "-listen", f"127.0.0.{HOSTS[h]}:443", "-user", u, "-accounts",
                                       "-account-slots", "3", "-open-serviceroot"], cwd=ROOT, env={**os.environ, "MOCKBMC_PASS": "Example-" + u},
                                      stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL))
    procs.append(subprocess.Popen([T + "/mockucsm", "-listen", "127.0.0.31:443", "-data", T + "/ucsm.json"], cwd=ROOT, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL))
    time.sleep(1)
    for p in procs[:4]:
        if p.poll() is not None:
            sys.exit("모의 BMC 를 띄우지 못했습니다 (root 이고 443 포트가 비어 있어야 합니다)")
    w = lambda p, s, m=0o600: (open(p, "w", encoding="utf8").write(s), os.chmod(p, m))
    w(BIOS + "/bios.conf", f"user=opsadmin\npass_file=pass.enc\nkey_file=key.bin\ntimeout=3\nretries=0\nauth_info_dir={AUTH}\nrf_conf={BIOS}/rf.conf\n")
    w(BIOS + "/rf.conf", "hpe_user=rfadmin\ndell_user=rfadmin\nlenovo_user=rfadmin\n")
    w(BIOS + "/user.txt", "svr001\nsvr002\nser005\nser007\nsvr008\n")
    w(BIOS + "/ucsm.txt", "ucsm01\n")
    w(T + "/ip.txt", "127.0.0.11\n")
    w(BIOS + "/diff.txt", "svr001\nser007\n")
    w(BIOS + "/profiles/VM.tsv", "vendor\tmodel\tstd_name\tattribute\tvalue\tverified\n"
      + "".join(f"{v}\t{m}\t{std}\t{a}\t{x}\t{y}\n" for v, m, rows in (
          ("DELL", "R660", (("SysProfile", "PerfOptimized", "Y"), ("LogicalProc", "Enabled", "Y"), ("LlcPrefetch", "Enabled", "Y"), ("SubNumaCluster", "Disabled", "Y"), ("ProcCStates", "Disabled", "Y"))),
          ("HPE", "DL360 Gen11", (("WorkloadProfile", "GeneralPowerEfficientCompute", "Y"), ("ProcHyperthreading", "Enabled", "Y"), ("LlcPrefetch", "Enabled", "Y"), ("SubNumaClustering", "Disabled", "Y"), ("MinProcIdlePower", "NoCStates", "N"))),
          ("LENOVO", "SR650 V3", (("OperatingModes_ChooseOperatingMode", "MaximumPerformance", "Y"), ("Processors_HyperThreading", "Enable", "Y"), ("Processors_LLCPrefetch", "Enable", "Y"), ("Processors_SNC", "Disable", "Y"), ("Processors_CStates", "Enable", "Y"))),
        ) for std, (a, x, y) in zip(("system_profile", "hyper_threading", "llc_prefetch", "sub_numa_cluster", "c_states"), rows))
      + "# [xml]\nCISCO\tUCS B200 M5\tsystem_profile\tbiosVfCPUPerformance.vpCPUPerformance\thpc\tN\n"
      "CISCO\tUCS B200 M5\thyper_threading\tbiosVfIntelHyperThreadingTech.vpIntelHyperThreadingTech\tenabled\tN\n")
    w(AUTH + "/bios.conf", open(BIOS + "/bios.conf").read().replace("pass_file=pass.enc", f"pass_file={BIOS}/pass.enc").replace("key_file=key.bin", f"key_file={BIOS}/key.bin") + f"rf_enc_file={BIOS}/rf.enc\n")
    w(AUTH + "/user.txt", "svr001 svr\nsvr002 svr\nser005 ser\nser007 ser\nsvr008 svr\n")
    w(T + "/home/.keep", "")


NOTE = "실행 결과 예시: 모의 서버로 실행한 결과입니다"


def examples():
    """(파일 이름, [(보여 줄 명령, 출력)], 앞에 붙일 설명)"""
    hosts = f" -hosts {T}/hosts"
    b = lambda a, steps=(), **k: plain(run(BIOS, f"bash bios.sh {a}", steps, **k))
    tui = lambda a, steps, **k: run(BIOS, f"bash bios.sh {a}{hosts}", steps, **k)
    ex = {}

    out = b("encrypt", [("비밀번호: ", "Example-opsadmin\r"), ("확인: ", "Example-opsadmin\r")])
    ex["encrypt"] = [("bash bios.sh encrypt", out)]
    for v in ("hpe", "dell", "lenovo"):
        run(BIOS, f"bash encrypt.sh rf {v}", [("새 비밀번호: ", "Example-rfadmin\r"), ("확인: ", "Example-rfadmin\r")])
    ex["rf-conf"] = [("bash bios.sh rf-conf", b("rf-conf", [("선택 [", "3\r")]))]

    s = tui("-profile VM -user user.txt", [("q 두 번", "f"), ("보기: 다름만", "a"), ("보기: 전체", "\t"), ("전체비교 기준 선택", "2"),
            ("비교서버 입력", "svr001\r"), ("1줄 입력됨", "\r"), ("기준 서버 svr001", "f"), ("보기: 다름만", "qq"), ("계정을 만들까요", "n")])
    ex["opt-profile"] = [("bash bios.sh -profile VM", frame(s, "BIOS 점검 결과 — 프로파일 VM   [보기: 전체]"))]
    ex["opt-ref"] = [("bash bios.sh -profile VM -ref svr001     (Tab 으로 전체 설정 비교 화면, f 로 다름만)", frame(s, "기준 서버 svr001 (127.0.0.11)   [보기: 다름만]"))]
    no = [("[Y/n]", "n\r")]
    ex["opt-plain"] = [("bash bios.sh -plain -profile VM", b(f"-plain -profile VM{hosts}", no))]
    tab = [("q 두 번", "\t"), ("[전체 설정 비교]", "f"), ("보기: 다름만", "qq"), ("계정을 만들까요", "n")]
    s = tui("-profile VM -user user.txt -diff diff.txt", tab)
    ex["opt-diff"] = [("cat diff.txt     (모델마다 기준 서버 한 대)", open(BIOS + "/diff.txt").read().strip()), ("bash bios.sh -profile VM -diff diff.txt     (Tab, f)", frame(s, "보기: 다름만"))]
    run(BIOS, f"bash bios.sh -auto-check opsadmin user.txt -profile VM{hosts}")
    ex["opt-auto-check"] = [("bash bios.sh -auto-check opsadmin user.txt -profile VM && cat check.res_opsadmin", open(BIOS + "/check.res_opsadmin").read().strip())]
    ex["trs"] = [("bash bios.sh trs -targets svr001", cut(b(f"trs -targets svr001{hosts}"), 26, 8))]
    ex["trs-cisco"] = [("bash bios.sh trs-cisco -targets ucsm01", cut(b(f"trs-cisco -targets ucsm01{hosts}"), 12, 14))]
    ex["dump"] = [("bash bios.sh dump 192.0.2.11", b("dump 127.0.0.11"))]
    ex["opt-from-dump"] = [("bash bios.sh -plain -profile VM -from-dump dumps", b(f"-plain -profile VM -user {T}/ip.txt -from-dump dumps{hosts}"))]
    ex["export"] = [("bash bios.sh export svr001", b(f"export svr001{hosts}"))]
    sh("mkdir -p refs && cp results/*_all/attrs/svr001.json refs/", cwd=BIOS)
    s = tui("-profile VM -user user.txt -ref-json svr001.json", tab)
    ex["opt-ref-json"] = [("bash bios.sh -profile VM -ref-json svr001.json     (refs 폴더에 둔 기준 파일, Tab, f)", frame(s, "보기: 다름만"))]
    ex["ucsm"] = [("bash bios.sh ucsm -user ucsm.txt", b(f"ucsm -user ucsm.txt -profile VM{hosts}"))]
    ex["opt-user-xml"] = [("bash bios.sh -plain -profile VM -user-xml ucsm.txt", b(f"-plain -profile VM -user-xml ucsm.txt{hosts}"))]
    ex["check"] = [("bash bios.sh check --profile VM -no-prompt", b(f"check --profile VM -no-prompt{hosts}"))]
    ex["allcheck"] = [("bash bios.sh allcheck -ref svr001", b(f"allcheck -ref svr001{hosts}"))]
    ex["profile"] = [('bash bios.sh profile add -profile VM -model "Dell/PowerEdge R660" -set "NodeInterleave=Disabled"',
                      b(f'profile add -profile VM -model "Dell/PowerEdge R660" -set "NodeInterleave=Disabled"{hosts}', []))]
    ex["korean"] = [("bash bios.sh korean", re.sub("(?m)^  2\\).*\ufffd.*$", "  2)  (이 터미널에서는 깨진 글자로 보이는 줄)", b("korean", [("Select", "1\r")])))]
    with open(BIOS + "/bios.conf", "a") as f:
        f.write("user2=opsview\nuser2_role=Operator\npass2_file=pass2.enc\n")
    b("encrypt 2", [("비밀번호: ", "Example-opsview\r"), ("확인: ", "Example-opsview\r")])
    s = tui("-profile VM -user user.txt -user2", [("q 두 번", "qq"), ("만들까요", "n")])
    ex["opt-user2"] = [("bash bios.sh -profile VM -user2     (점검이 끝난 뒤)", frame(s, "만들까요"))]
    s = tui("-profile VM -user user.txt", [("q 두 번", "e"), ("수정 방법 선택", "2"), ("위 수정대상을", "y"), ("진행할까요", "y"), ("재부팅은 하지 않았습니다", "q"), ("q 두 번", "qq"), ("만들까요", "n")])
    ex["opt-edit"] = [("bash bios.sh -profile VM     (결과 화면에서 e, 이어서 2 점검 결과 기준 수정)", frame(s, "수정대상")), ("(y 를 누른 뒤)", frame(s, "설정 결과 파일"))]
    a = lambda c, steps=(), **k: plain(run(AUTH, f"bash auth_info.sh {c}{hosts}", steps, **k))
    ex["verify"] = [("auth_info verify", a("verify", [("[y/N]", "n\r")]))]
    a("verify -cron")
    ex["cron"] = [("auth_info verify -cron && tail mgmt_account.log     (cron 이 돌리는 명령, 결과는 로그에 쌓임)", open(AUTH + "/mgmt_account.log").read().strip())]
    ex["fix"] = [("auth_info fix", a("fix", [("[y/N]", "n\r")]))]
    ex["create"] = [("auth_info create", a("create", [("[Y/n]", "y\r")]))]
    ex["passwd"] = [("auth_info passwd -dry-run", a("passwd -dry-run"))]
    return ex


def main():
    mode = sys.argv[1] if len(sys.argv) > 1 else "check"
    if mode not in ("check", "update"):
        sys.exit(__doc__)
    os.makedirs(ROOT + "/help", exist_ok=True)
    bad = 0
    try:
        setup()
        for name, parts in examples().items():
            text = NOTE + "\n" + "".join(f"\n$ {c}\n{norm(o)}\n" for c, o in parts)
            p = f"{ROOT}/help/{name}.txt"
            old = open(p, encoding="utf8").read() if os.path.exists(p) else ""
            if mode == "update":
                open(p, "w", encoding="utf8").write(text)
            elif old != text:
                bad += 1
                print(f"다름: help/{name}.txt")
                open(T + "/new", "w", encoding="utf8").write(text)
                subprocess.run(["diff", "-u", p, T + "/new"])
    finally:
        for p in procs:
            p.kill()
        if os.environ.get("KEEP"):
            print("남김:", T)
        else:
            shutil.rmtree(T, ignore_errors=True)
    print("예시 확인: " + ("모두 같음" if not bad else f"{bad}개 다름 (맞는 변경이면 update 로 다시 만드십시오)") if mode == "check" else "help/ 를 다시 만들었습니다")
    sys.exit(1 if bad else 0)


if __name__ == "__main__":
    procs = []
    main()
