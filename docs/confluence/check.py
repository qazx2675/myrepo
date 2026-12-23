#!/usr/bin/env python3
"""build.py 결과 점검: XML 파싱, 그림 이름 ↔ images/ 파일, 가이드 그림 번호, 숨기면 안 되는 글자."""
import os, re, sys, xml.etree.ElementTree as ET
H = os.path.dirname(os.path.abspath(__file__))
NS = 'xmlns:ac="http://atlassian.com/content" xmlns:ri="http://atlassian.com/resource/identifier"'
bad = 0
imgs = set(f for f in os.listdir(os.path.join(H, "images")) if f.endswith(".png"))
guide = open(os.path.join(H, "gosh-guide.html"), encoding="utf-8").read()
gids = set(re.findall(r'<figure id="f(\d+-\d+)"', guide))
for name in ("gosh-confluence.xhtml", "gosh-confluence-noimage.xhtml"):
    s = open(os.path.join(H, name), encoding="utf-8").read()
    try:
        root = ET.fromstring("<root %s>%s</root>" % (NS, s))
    except ET.ParseError as e:
        print("XML 오류", name, e); bad += 1; continue
    used = [a.get("{http://atlassian.com/resource/identifier}filename") for a in root.iter("{http://atlassian.com/resource/identifier}attachment")]
    pngs = [u for u in used if u.endswith(".png")]
    miss = [u for u in pngs if u not in imgs]
    if miss: print("없는 그림", name, miss); bad += 1
    if name == "gosh-confluence.xhtml":
        unused = imgs - set(pngs)
        if unused: print("안 쓰인 그림", sorted(unused)); bad += 1
        print("%s: XML 정상, 그림 %d장 모두 images/ 에 있음" % (name, len(pngs)))
    else:
        refs = set(re.findall(r"그림 (\d+-\d+)", s))
        nog = refs - gids
        if pngs: print("noimage 판에 그림이 있음"); bad += 1
        if nog: print("가이드에 없는 그림 번호", nog); bad += 1
        if "gosh-guide.html" not in used: print("가이드 첨부 링크 없음"); bad += 1
        print("%s: XML 정상, 그림 번호 %d개 모두 gosh-guide.html 에 있음" % (name, len(refs)))
pat = re.compile(r"ghp_[A-Za-z0-9]{20,}|github_pat_|gho_|xox[bp]-|AKIA[0-9A-Z]{16}|-----BEGIN|@[a-z0-9-]+\.(com|co\.kr|net)|/home/claude|pjfs_|rclone", re.I)
for name in ("gosh-confluence.xhtml", "gosh-confluence-noimage.xhtml", "gosh-guide.html", "README.md"):
    p = os.path.join(H, name)
    if not os.path.exists(p): continue
    t = open(p, encoding="utf-8").read()
    t = re.sub(r"data:image/png;base64,[A-Za-z0-9+/=]+", "", t)
    for m in pat.finditer(t):
        print("확인 필요", name, repr(t[max(0, m.start()-30):m.end()+30])); bad += 1
print("점검 끝:", "문제 없음" if bad == 0 else "문제 %d" % bad)
sys.exit(1 if bad else 0)
