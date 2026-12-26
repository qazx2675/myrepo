# 실제 바이너리를 가상 터미널에서 시험한다 (가짜 gossh 사용).
# 사용: D=$(mktemp -d); python3 pty_test.py <srv_handover 바이너리> $D
import unicodedata,os,pty,sys,time,re,select,signal,struct,fcntl,termios,shutil,subprocess
src,D=sys.argv[1],sys.argv[2]
shutil.copy(src,D+'/srv_handover')
def w(n,s,m=0o644):
    open(D+'/'+n,'w').write(s); os.chmod(D+'/'+n,m)
FAKE='''#!/bin/bash
d=$(dirname "$0")
while [ $# -gt 0 ]; do [ "$1" = -w ] && { f=$2; shift; }; shift; done
[ -f "$d/hang" ] && { sleep 300 & echo $! > "$d/pid"; wait; }
[ -f "$d/sleep" ] && sleep "$(cat "$d/sleep")"
while read -r h; do
  if grep -qx "$h" "$d/up.txt"; then echo "$h: __SH_OK__"; echo "$h: Thread(s) per core:  1"; else echo "$h: ERROR: SSH fail" >&2; fi
done < "$f"
echo x > "${f}_res_off"
'''
w('gossh',FAKE,0o755); w('srv_handover.conf','GOSSH=./gossh\n')
def lst(n):
    today=time.strftime('%Y-%m-%d'); base=time.time()
    return ''.join('%s\tm%d\tDELL\thost-%03d\tweb\tA사업부\tOFF\t%s\n'%(time.strftime('%Y-%m-%d',time.localtime(base-86400*(1+i%28))),i%9,i,'YN'[i%2]) for i in range(n))
w('servers.txt',lst(12)); w('up.txt','host-011\nhost-009\n')
class T:
    def __init__(s,env={},rows=42,cols=120,sess=None):
        e=dict(os.environ,TERM='xterm-256color',LANG='ko_KR.UTF-8',**({'SSH_CONNECTION':sess} if sess else {})); e.pop('LC_ALL',None); e.update(env)
        s.m,s.s=pty.openpty(); s.size(rows,cols)
        s.before=termios.tcgetattr(s.s); s.raw=b''; s.fed=0; s.g={}; s.x=s.y=0; s.alt=False
        def pre():
            os.setsid(); fcntl.ioctl(0,termios.TIOCSCTTY,0)
        s.p=subprocess.Popen([D+'/srv_handover'],stdin=s.s,stdout=s.s,stderr=s.s,env=e,preexec_fn=pre)
    def size(s,r,c): fcntl.ioctl(s.s,termios.TIOCSWINSZ,struct.pack('HHHH',r,c,0,0))
    def pump(s,t=.05):
        end=time.time()+t
        while time.time()<end:
            if select.select([s.m],[],[],max(0,end-time.time()))[0]:
                s.raw+=os.read(s.m,65536)
    def feed(s):
        """아주 작은 터미널: 커서 이동, 지우기, 2칸 글자, 줄바꿈, 대체 화면"""
        b=s.raw[s.fed:]
        try: d=b.decode('utf8')
        except UnicodeDecodeError as e:
            if e.start<len(b)-3: raise
            b=b[:e.start]; d=b.decode('utf8')
        m=re.search(r'\x1b(\[[0-9;?<>=]*|\][^\x07\x1b]*\x1b?|[()]?)?$',d)
        if m: d=d[:m.start()]
        s.fed+=len(d.encode())
        for t in re.finditer(r'\x1b\[([0-9;?<>=]*)([a-zA-Z])|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b[()][0-9A-Z]|\x1b[=>78]|([\s\S])',d):
            c=t.group(3)
            if t.group(2)=='H':
                q=[int(v or 1) for v in (t.group(1) or '1;1').split(';')]; s.y,s.x=q[0]-1,q[1]-1
            elif t.group(2)=='J': s.g={}
            elif t.group(2) in('h','l') and t.group(1)=='?1049': s.alt=t.group(2)=='h'; s.g={}; s.x=s.y=0
            elif c=='\n': s.y+=1
            elif c=='\r': s.x=0
            elif c and c>=' ':
                s.g[s.y,s.x]=c; n=2 if unicodedata.east_asian_width(c) in 'WF' else 1
                if n==2: s.g[s.y,s.x+1]=''
                s.x+=n
    def text(s):
        s.feed(); return '\n'.join(''.join(s.g.get((y,x),' ') for x in range(140)).rstrip() for y in range(1+max([k[0] for k in s.g] or [0])))
    def key(s,k): os.write(s.m,k.encode())
    def want(s,pat,at=0,t=5):
        st=time.time()
        while time.time()-st<t:
            s.pump(.005)
            if len(s.raw)>at and pat in s.text(): return time.time()-st
        raise SystemExit('FAIL 없음: '+pat+'\n'+s.text())
    def do(s,k,pat,t=5):
        at=len(s.raw); s.key(k); return s.want(pat,at,t)
    def mouse(s,at=None):
        """지금까지(at 까지) 보낸 것으로 본 마우스 상태. 켜고 끈 적이 없으면 None"""
        b=s.raw[:at]; assert not re.search(rb'\x1b\[\?100[23]h',b),'움직임 보고를 켬'
        r=[]
        for n in (b'1000',b'1006'):
            on,off=b.rfind(b'\x1b[?'+n+b'h'),b.rfind(b'\x1b[?'+n+b'l')
            r.append(None if on<0 else on>off)
        assert r[0]==r[1],r
        return r[0]
    def click(s,label,btn=0):
        """label 이 처음 보이는 칸에 SGR 마우스 누름과 뗌을 보낸다"""
        s.feed()
        for y in sorted({k[0] for k in s.g}):
            line='';col=[]
            for x in range(140):
                c=s.g.get((y,x),' '); line+=c; col+=[x]*len(c)
            if label in line:
                x=col[line.index(label)]
                s.key('\x1b[<%d;%d;%dM\x1b[<%d;%d;%dm'%(btn,x+1,y+1,btn,x+1,y+1)); return
        raise SystemExit('FAIL 누를 글 없음: '+label+'\n'+s.text())
    def end(s,code):
        st=time.time()
        while s.p.poll() is None and time.time()-st<5: s.pump(.02)
        s.pump(.05)
        assert s.p.returncode==code,(s.p.returncode,code)
        assert s.raw.count(b'\x1b[?1049h')==s.raw.count(b'\x1b[?1049l')>=1,'alt screen'
        assert s.raw.rfind(b'\x1b[?2004l')>s.raw.rfind(b'\x1b[?2004h'),'paste off'
        assert s.raw.rfind(b'\x1b[?25h')>s.raw.rfind(b'\x1b[?25l'),'cursor'
        assert termios.tcgetattr(s.s)==s.before,'termios'
        assert s.mouse() is False,'mouse off'
        locks=[f for f in os.listdir(D+'/data/locks') if os.path.getsize(D+'/data/locks/'+f)]
        assert not locks,locks
        return time.time()-st
def ok(*a): print('OK  ',*a,flush=True)
t=T(); ok('시작->첫 화면 %.0f ms'%(1000*t.want('상태별 대수')))
t.do('2','이력'); t.do('\x1b[B','host'); t.do('1','벤더'); t.do(']',' 만 (Esc'); t.key('q'); ok('q 종료 0, %.2fs'%t.end(0))
t=T(); t.want('상태별'); t.key('\x03'); t.end(0); ok('Ctrl+C 종료 0')
for sg in (signal.SIGTERM,signal.SIGHUP,signal.SIGINT):
    t=T(); t.want('상태별'); t.do('m','메모'); os.kill(t.p.pid,sg); t.end(128+sg); ok('메모 입력 중',sg.name,'종료',128+sg,'잠금 해제')
t=T(); t.want('상태별'); t.do('m','메모'); os.close(t.s); os.close(t.m); rc=t.p.wait(5)
assert not [f for f in os.listdir(D+'/data/locks') if os.path.getsize(D+'/data/locks/'+f)]; ok('메모 입력 중 접속 끊김: 종료',rc,'잠금 해제')
t=T({'LANG':'C'}); t.want('상태별 대수'); t.key('q'); t.end(0); ok('LANG=C 에서 한글 표시')
t=T({'TERM':'xterm'}); t.want('상태별 대수'); assert not re.search(rb'\x1b\[[34]8;[25];',t.raw); t.key('q'); t.end(0); ok('8색 TERM=xterm')
t=T({'RUNEWIDTH_EASTASIAN':'1'}); t.want('상태별 대수'); t.key('q'); t.end(0); ok('RUNEWIDTH_EASTASIAN=1')
t=T(); t.want('상태별'); at=len(t.raw); t.size(30,100); t.want('터미널이 작습니다',at); at=len(t.raw); t.size(50,130); t.want('상태별 대수',at); t.key('q'); t.end(0); ok('크기 변경')
# 점검 멈춘 중 종료
w('hang',''); t=T(); t.want('상태별'); t.do('r','점검 중'); 
while not os.path.exists(D+'/pid') : t.pump(.05)
t.pump(.2); kid=int(open(D+'/pid').read()); os.kill(kid,0)
ign=int(re.search(r'SigIgn:\s+(\w+)',open('/proc/%d/status'%kid).read()).group(1),16); assert not ign>>(signal.SIGTSTP-1)&1; ok('gossh 는 SIGTSTP 무시를 물려받지 않음')
t.key('\x03'); d=t.end(0); time.sleep(.3)
try: os.kill(kid,0); raise SystemExit('FAIL gossh 자식이 남음')
except ProcessLookupError: pass
os.unlink(D+'/hang'); ok('점검 중 Ctrl+C: %.2fs, gossh 자식 없음'%d)
# 붙여넣기, 기록, 복사 화면, 두 사용자
a=T(sess='10.0.0.1 1 10.0.0.9 22'); b=T(sess='10.0.0.2 1 10.0.0.9 22'); a.want('상태별'); b.want('상태별')
a.key('i'); a.want('이관 완료 기록'); at=len(b.raw)
a.do('\x1b[200~host-011\tINC-1\r\nhost-009\tINC-1\r\n\x1b[201~','2줄')
ok('다른 화면에 수정 중 표시 %.2fs'%b.want('수정 중',at))
at=len(b.raw); a.do('\x13','서비스 가동요청드립니다'); a.want('Enter 를 누르면')
ok('다른 화면에 기록 반영 %.2fs'%b.want('v 완료',at))
print(a.text())
# 이 시험의 프로세스 그룹은 고아라서 커널이 Ctrl+Z 를 원래 무시한다. 그래서 신호를 받는지도 본다
cgt=int(re.search(r'SigCgt:\s+(\w+)',open('/proc/%d/status'%a.p.pid).read()).group(1),16); assert cgt>>(signal.SIGTSTP-1)&1,'SIGTSTP 를 받지 않음'
a.key('\x1a'); a.pump(.4); st=open('/proc/%d/stat'%a.p.pid).read().rsplit(')',1)[1].split()[0]; assert st not in 'Tt',st; ok('복사 화면에서 Ctrl+Z: 멈추지 않음 (상태 %s)'%st)
a.do('\r','이관 기록 결과'); a.key('\x1b'); a.want('상태별 대수'); a.do('i','이관 완료 기록'); a.do('\x1b[200~x1\ny2\n\x1b[201~','2줄'); ok('복사 화면 뒤에도 여러 줄 붙여넣기')
a.key('\x1b'); a.pump(.3)
a.do('c','확인 필요 서버가 없습니다'); a.do('e','어느 것을 복사할까요'); a.do('\r','EDM'); os.kill(a.p.pid,signal.SIGTERM); a.end(143); ok('복사 화면에서 SIGTERM 143')
b.key('q'); b.end(0)
# 마우스: 켜기, 누르기, 복사 화면에서 끄기, 다시 켜기, 끝낼 때 끄기
t=T(); t.want('상태별 대수'); assert t.mouse() is True,'mouse on'
at=len(t.raw); t.click('3 이력'); t.want('작업 이력',at); at=len(t.raw); t.click('1 현황'); t.want('상태별 대수',at); ok('마우스: 탭 누르기')
at=len(t.raw); t.click('] 다음일'); t.want('만 (Esc',at); t.key('\x1b'); t.pump(.3); ok('마우스: 아래 키 안내 누르기')
at=len(t.raw); t.click('s 요약'); t.want('Enter 를 누르면',at); t.pump(.3); out=t.raw[at:]
assert t.mouse() is False,'복사 화면에서 마우스가 켜져 있음'
assert out.rfind(b'\x1b[?1000l')<out.find('서버 이관 현황'.encode()),'글을 찍은 뒤에 마우스를 끔'
assert not re.search(rb'\x1b\[\?100[0-6]h',out),'복사 화면에서 마우스를 켬'
print(out[out.find('현황 요약'.encode()):].decode().replace('\r',''))
at=len(t.raw); t.do('\r','상태별 대수'); t.pump(.3); assert t.mouse() is True and b'\x1b[?1000h' in t.raw[at:],'돌아온 뒤 마우스'
at=len(t.raw); t.click('3 이력'); t.want('작업 이력',at); ok('마우스: 복사 화면에서 꺼지고, 돌아오면 켜짐')
t.click('q 종료'); t.end(0); ok('마우스로 q 종료, 마우스 끔')
t=T(); t.want('상태별'); t.do('s','Enter 를 누르면'); assert t.mouse() is False; t.key('\x03'); t.end(130); ok('복사 화면에서 Ctrl+C: 마우스 끔')
# 500대, 5명
w('servers.txt',lst(500)); w('up.txt',''.join('host-%03d\n'%i for i in range(1,500,4)))
ts=[T() for _ in range(5)]
for t in ts: t.want('상태별')
def cpu(t): f=open('/proc/%d/stat'%t.p.pid).read().rsplit(')',1)[1].split(); return (int(f[11])+int(f[12]))/os.sysconf('SC_CLK_TCK')
def rss(t): return int(re.search(r'VmRSS:\s+(\d+)',open('/proc/%d/status'%t.p.pid).read()).group(1))//1024
def drain(sec):
    e=time.time()+sec
    while time.time()<e:
        for t in ts: t.pump(.02)
drain(2); c=[cpu(t) for t in ts]; drain(30); ok('쉴 때 CPU % (30초, 5명):',['%.2f'%((cpu(t)-x)/30*100) for t,x in zip(ts,c)],'RSS MB',[rss(t) for t in ts])
def lat(t,n=60):
    l=[]
    for i in range(n):
        for k,p in ((']','만 (Esc'),('\x1b','서버')):
            at=len(t.raw); s0=time.time(); t.key(k)
            while len(t.raw)==at: t.pump(.001)
            if k==']': l.append((time.time()-s0)*1000)
            t.pump(.06)
    l.sort(); return '중간 %.1f ms, 최대 %.1f ms'%(l[len(l)//2],l[-1])
ok('키->화면 (500대):',lat(ts[0]))
w('sleep','8'); ts[0].do('r','점검 중'); ok('점검 중 키->화면:',lat(ts[0],20)); ts[0].want('점검 결과',0,15); print(ts[0].text()[:700]); ts[0].do('\x1b','상태별 대수'); os.unlink(D+'/sleep')
m=rss(ts[0])
for i in range(3000): ts[0].key('\x1b[B' if i%600<300 else '\x1b[A'); ts[0].pump(.002) if i%5==0 else None
ts[0].pump(1); ok('키 3000번 뒤 RSS MB',m,'->',rss(ts[0]))
for t in ts: t.key('q'); t.end(0)
print('ALL OK')
