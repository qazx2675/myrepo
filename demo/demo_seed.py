#!/usr/bin/env python3
# demo_seed.py - demo.sh 가 부른다. 목록을 만들고 데모 상태를 채운다.
# 점검(check), 이관 기록(i), 메모(m)는 도구 자체로 넣고,
# 화면으로 만들 수 없는 값(과거 날짜의 확인·이관, 14일 추이, 과거 이력)만 state.json 에 넣는다.
import datetime, fcntl, json, os, pty, select, struct, subprocess, sys, termios, time

VERSION = "1.0.0"
D = sys.argv[1]
KST = datetime.timezone(datetime.timedelta(hours=9))
TODAY = datetime.datetime.now(KST).date()
STATE = D + "/data/state.json"


def day(n):
    return (TODAY + datetime.timedelta(days=n)).isoformat()


def write(name, text):
    with open(os.path.join(D, name), "w", encoding="utf-8") as f:
        f.write(text)


# (일자 offset, 모델, 벤더, hostname, 업무, 사업부, 목록 HT, 투입여부, 비고, 접속, 실제 HT)
HOSTS = [
    (-16, "R640", "DELL", "demo-old01", "백업", "B사업부", "OFF", "N", "", False, "OFF"),
    (-16, "R640", "DELL", "demo-old02", "백업", "B사업부", "OFF", "Y", "투입 완료", True, "OFF"),
    (-10, "R650", "DELL", "demo-web01", "웹", "A사업부", "OFF", "N", "", False, "OFF"),
    (-10, "R650", "DELL", "demo-web02", "웹", "A사업부", "OFF", "N", "", True, "OFF"),
    (-10, "R650", "DELL", "demo-web03", "웹", "A사업부", "OFF", "N", "", True, "OFF"),
    (-10, "R650", "DELL", "demo-web04", "웹", "A사업부", "OFF", "Y", "투입 완료", True, "OFF"),
    (-10, "R650", "DELL", "demo-web05", "웹", "A사업부", "OFF", "N", "", True, "OFF"),
    (-10, "DL380", "HPE", "demo-db01", "DB", "B사업부", "ON", "N", "", True, "ON"),
    (-10, "DL380", "HPE", "demo-db02", "DB", "B사업부", "ON", "N", "", False, "ON"),
    (-3, "R750", "DELL", "demo-was01", "WAS", "A사업부", "OFF", "N", "", True, "ON"),
    (-3, "R750", "DELL", "demo-was02", "WAS", "A사업부", "OFF", "N", "", True, "OFF"),
    (-3, "R750", "DELL", "demo-was03", "WAS", "A사업부", "OFF", "N", "", True, "OFF"),
    (-3, "R750", "DELL", "demo-was04", "WAS", "A사업부", "OFF", "N", "", False, "OFF"),
    (-1, "SR650", "Lenovo", "demo-api01", "API", "C사업부", "ON", "N", "", True, "ON"),
    (-1, "SR650", "Lenovo", "demo-api02", "API", "C사업부", "ON", "Y", "", True, "ON"),
    (0, "R650", "DELL", "demo-batch01", "배치", "B사업부", "OFF", "N", "오늘 서비스", True, "OFF"),
    (0, "R650", "DELL", "demo-batch02", "배치", "B사업부", "OFF", "N", "오늘 서비스", False, "OFF"),
    (2, "DL360", "HPE", "demo-cache01", "캐시", "A사업부", "OFF", "N", "", True, "ON"),
    (2, "DL360", "HPE", "demo-cache02", "캐시", "A사업부", "OFF", "N", "", True, "OFF"),
    (9, "R760", "DELL", "demo-mon01", "모니터링", "C사업부", "ON", "N", "입고 대기", False, "ON"),
    (9, "R760", "DELL", "demo-mon02", "모니터링", "C사업부", "ON", "N", "입고 대기", False, "ON"),
]

rows = ["# 서비스일자\t모델\t벤더\thostname\t업무\t사업부\tHT\t투입여부\t비고"]
rows += ["\t".join([day(h[0])] + list(h[1:9])) for h in HOSTS]
write("servers.txt", "\n".join(rows) + "\n")
write("up.txt", "".join(h[3] + "\n" for h in HOSTS if h[9]))
write("ht_on.txt", "".join(h[3] + "\n" for h in HOSTS if h[10] == "ON"))
write("delay.txt", "0\n")


def check():
    r = subprocess.run([D + "/srv_handover_os8", "check"], stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    out = r.stdout.decode("utf-8", "replace")   # RHEL8 의 Python 3.6 에서도 돌게 한다
    if r.returncode or "점검 실패" in out or "건너뜁니다" in out:
        sys.exit("점검 실패: " + out)


def records():
    try:
        with open(STATE, encoding="utf-8") as f:
            return json.load(f)["hosts"]
    except (OSError, ValueError):
        return {}


class Screen:
    """도구 화면을 가상 터미널에서 열고 키를 보낸다. 결과는 state.json 으로 확인한다."""

    def __init__(self):
        self.m, s = pty.openpty()
        fcntl.ioctl(s, termios.TIOCSWINSZ, struct.pack("HHHH", 42, 120, 0, 0))
        env = dict(os.environ, TERM="xterm-256color", LANG="ko_KR.UTF-8")
        env.pop("LC_ALL", None)

        def pre():
            os.setsid()
            fcntl.ioctl(0, termios.TIOCSCTTY, 0)

        self.p = subprocess.Popen([D + "/srv_handover_os8"], stdin=s, stdout=s, stderr=s, env=env, preexec_fn=pre)
        os.close(s)
        self.pump(1.5)

    def pump(self, sec):
        end = time.time() + sec
        while time.time() < end:
            if select.select([self.m], [], [], 0.05)[0]:
                try:
                    if not os.read(self.m, 65536):
                        return
                except OSError:
                    return

    def key(self, k, wait=0.7):
        os.write(self.m, k.encode())
        self.pump(wait)

    def until(self, cond, what):
        end = time.time() + 15
        while not cond():
            if time.time() > end:
                self.p.kill()
                sys.exit("데모 자료를 넣지 못했습니다: " + what)
            self.pump(0.2)

    def close(self):
        self.key("q")
        try:
            self.p.wait(5)
        except subprocess.TimeoutExpired:
            self.p.kill()
            sys.exit("화면이 q 로 닫히지 않았습니다")


check()

# 이관 기록: 인시던트명이 있으면 완료, 없으면 완료(기록필요)
t = Screen()
t.key("i")
t.key("\x1b[200~demo-web05 INC-DEMO-1001\ndemo-db01 INC-DEMO-1002\ndemo-was03\n\x1b[201~", 1.0)
t.key("\x13")
t.until(lambda: records().get("demo-web05", {}).get("inc") and records().get("demo-db01", {}).get("inc")
        and records().get("demo-was03", {}).get("idate"), "이관 기록")
t.pump(2.0)          # HT 조사 뒤 복사 화면이 나온다
t.key("\r", 1.0)     # 복사 화면 닫기
t.key("\x1b", 1.0)   # 결과 창 닫기
t.close()

# 메모: 처음 화면에서 선택된 서버(가장 오래된 일자의 접속불가)에 넣는다
t = Screen()
t.key("m")
t.key("전원 케이블 재연결 요청함 (데모 메모)", 1.0)
t.key("\r")
t.until(lambda: any(r.get("memo") for r in records().values()), "메모")
t.close()

# 화면으로 만들 수 없는 값
with open(D + "/data/locks/state.lock", "a") as lk:
    fcntl.flock(lk, fcntl.LOCK_EX)
    with open(STATE, encoding="utf-8") as f:
        st = json.load(f)
    now = datetime.datetime.now(KST).strftime("%m-%d %H:%M")

    def act(host, when, label):
        st["hosts"][host].setdefault("hist", []).append(when + " " + label)
        st["log"].append(when + " " + host + " " + label)

    for h in ("demo-web03", "demo-was02"):     # 인시던트 대기
        st["hosts"][h]["confirmed"] = True
        act(h, now, "엔지니어 확인")
    for h, n, inc in (("demo-web04", -6, "INC-DEMO-0901"), ("demo-api02", -1, "INC-DEMO-0902")):  # 지난 이관 이력
        st["hosts"][h]["idate"], st["hosts"][h]["inc"] = day(n), inc
        # 작업 이력은 오래된 것부터 저장하므로 지난 기록은 앞에 넣는다
        line = day(n)[5:] + " 15:20"
        st["hosts"][h].setdefault("hist", []).append(line + " 이관 기록: " + inc)
        st["log"].insert(0 if n == -6 else 1, line + " " + h + " 이관 기록: " + inc)

    # 14일 추이: 오늘은 도구가 계산한다. 5일 전은 기록 없음(빈 막대)으로 둔다.
    # (며칠 전, 일자 -16, -10, -3, -1 의 HW장애 대수). 그날 이미 지난 서비스일자만 넣는다.
    for back, *counts in ((13, 2), (12, 3), (11, 5), (10, 6), (9, 7, 0), (8, 3, 4), (7, 2, 4), (6, 2, 3),
                          (4, 1, 3), (3, 1, 3), (2, 1, 3, 4), (1, 1, 2, 3)):
        d = day(-back)
        st["daily"][d] = {day(off): n for off, n in zip((-16, -10, -3, -1), counts) if n and day(off) < d}

    tmp = STATE + ".demo"
    with open(tmp, "w", encoding="utf-8") as f:
        json.dump(st, f, ensure_ascii=False, separators=(",", ":"))
    os.replace(tmp, STATE)

check()                  # 오늘 추이를 다시 계산한다
write("delay.txt", "3\n")  # 사용자가 점검할 때는 3초 걸리게 한다
