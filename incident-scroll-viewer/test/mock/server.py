# -*- coding: utf-8 -*-
"""모의 사이트 서버: 정적 파일(프로젝트 루트) + 상세 AJAX 엔드포인트.

실행: python test/mock/server.py [포트=8765]
  /api/detail?id=N       -> text/html 조각 (list.html 의 detailHtml 과 같은 모양)
  /api/detail.json?id=N  -> application/json
  /api/comments?id=N     -> text/html 조각(코멘트만. split=y 일 때 /api/detail 은 코멘트 없이 본문만 줌)
  enc=euckr              -> /api/detail 응답을 EUC-KR(Content-Type charset=EUC-KR)로 보냄
  공통: GET/POST 둘 다, id 는 쿼리·form(id=N)·JSON({"id":N}) 어디서든,
        delay=ms 면 그만큼 늦게 응답, fail=1 이면 HTTP 500, failfrom=N 이면 N번 이상 HTTP 500, 없는 번호는 404.
"""
import json
import os
import sys
import time
from html import escape
from http.server import ThreadingHTTPServer, SimpleHTTPRequestHandler
from urllib.parse import urlsplit, parse_qs

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
MAX_ID = 999  # 이 번호까지만 있는 것으로 본다(넘으면 404)


def inc(i):
    # list.html 의 inc(id) 와 같은 값
    return {
        'id': i,
        'title': '[REQ-%d] 서버%d 디스크 사용량 경고 #%d' % (1000 + i, i % 5 + 1, i),
        'status': ['접수', '처리중', '완료', '보류'][i % 4],
        'who': '사용자%d' % (i % 3 + 1),
        'dept': ['인프라팀', '플랫폼팀', '보안팀', '개발팀'][i % 4],
    }


def detail_data(i):
    d = inc(i)
    if i == 1:
        body = '현상: 서버%d /data 사용량 %d%% 초과\n원인: 로그 누적\n요청일: 2026-12-18\n조치: web01 등 12대 Rocky 8.10 재설치 완료' % (i % 5 + 1, 80 + i % 20)
    elif i == 2:
        body = '현상: 서버%d /data 사용량 %d%% 초과\n원인: 확인 필요\n요청 사항: 서버 상태 확인 부탁드립니다' % (i % 5 + 1, 80 + i % 20)
    elif i == 3:
        body = '현상: 서버%d /data 사용량 %d%% 초과\n원인: 분석 중\n상태 안내: 담당자 확인 예정입니다' % (i % 5 + 1, 80 + i % 20)
    else:
        body = '현상: 서버%d /data 사용량 %d%% 초과\n원인: 로그 누적\n조치: 로그 정리 및 로테이션 설정 (인시던트 %d)' % (i % 5 + 1, 80 + i % 20, i)
    return {
        'no': 'REQ-%d' % (1000 + i),
        'title': d['title'],
        'status': d['status'],
        'who': d['who'],
        'dept': d['dept'],
        'body': body,
        'comments': [
            {'author': '담당자%d' % n, 'date': '2026-12-%02d' % ((i + n) % 28 + 1),
             'text': 'web02 디스크 교체 완료했습니다. 확인 부탁드립니다.' if (i == 2 and n == 1) else '인시던트 %d 코멘트 %d - 조치 내용 기록' % (i, n)}
            for n in range(1, 9)
        ],
    }


def comments_html(i):
    d = detail_data(i)
    c = ''.join('<div class="cmt"><span class="who">%s</span> : %s</div>' % (escape(x['author']), escape(x['text'])) for x in d['comments'])
    return '<div class="cmt-area">%s</div>' % c


def detail_html(i, split=False):
    d = detail_data(i)
    c = ''.join('<div class="cmt"><span class="who">%s</span> : %s</div>' % (escape(x['author']), escape(x['text'])) for x in d['comments'])
    if split:
        return ('<table class="info-tbl"><tr><th>번호</th><td>%s</td></tr><tr><th>제목</th><td>%s</td></tr>'
                '<tr><th>상태</th><td>%s</td></tr><tr><th>등록자</th><td>%s</td></tr><tr><th>부서</th><td>%s</td></tr></table>'
                '<div class="desc">%s</div>') % (
            d['no'], escape(d['title']), escape(d['status']), escape(d['who']), escape(d['dept']), escape(d['body']))
    return ('<table class="info-tbl"><tr><th>번호</th><td>%s</td></tr><tr><th>제목</th><td>%s</td></tr>'
            '<tr><th>상태</th><td>%s</td></tr><tr><th>등록자</th><td>%s</td></tr><tr><th>부서</th><td>%s</td></tr></table>'
            '<div class="desc">%s</div><div class="cmt-area">%s</div>') % (
        d['no'], escape(d['title']), escape(d['status']), escape(d['who']), escape(d['dept']), escape(d['body']), c)


class Handler(SimpleHTTPRequestHandler):
    def __init__(self, *a, **k):
        super().__init__(*a, directory=ROOT, **k)

    def end_headers(self):
        self.send_header('Cache-Control', 'no-store')
        super().end_headers()

    def _api(self, path, body):
        q = {k: v[0] for k, v in parse_qs(urlsplit(self.path).query).items()}
        ctype = (self.headers.get('Content-Type') or '').lower()
        if body:
            text = body.decode('utf-8', 'replace')
            if 'json' in ctype:
                try:
                    j = json.loads(text)
                    if isinstance(j, dict):
                        q.update({k: str(v) for k, v in j.items()})
                except ValueError:
                    pass
            else:
                q.update({k: v[0] for k, v in parse_qs(text).items()})
        try:
            i = int(q.get('id', ''))
        except ValueError:
            i = 0
        if q.get('delay'):
            try:
                time.sleep(max(0, int(q['delay'])) / 1000.0)
            except ValueError:
                pass
        if q.get('fail') == '1':
            return self._send(500, 'text/plain; charset=utf-8', 'forced failure')
        # failfrom=N: N번 이상은 HTTP 500(직접 받기 도중 실패 → 클릭 전환 시험용, 페이지 자체 요청엔 없음)
        if q.get('failfrom', '').isdigit() and i >= int(q['failfrom']):
            return self._send(500, 'text/plain; charset=utf-8', 'forced failure')
        if not 1 <= i <= MAX_ID:
            return self._send(404, 'text/plain; charset=utf-8', 'not found')
        if path == '/api/comments':
            return self._send(200, 'text/html; charset=utf-8', comments_html(i))
        if path == '/api/detail':
            if q.get('enc') == 'euckr':
                return self._send(200, 'text/html; charset=EUC-KR', detail_html(i, bool(q.get('split'))), 'euc-kr')
            return self._send(200, 'text/html; charset=utf-8', detail_html(i, bool(q.get('split'))))
        return self._send(200, 'application/json; charset=utf-8', json.dumps(detail_data(i), ensure_ascii=False))

    def _send(self, code, ctype, text, enc='utf-8'):
        b = text.encode(enc)
        self.send_response(code)
        self.send_header('Content-Type', ctype)
        self.send_header('Content-Length', str(len(b)))
        self.end_headers()
        self.wfile.write(b)

    def do_GET(self):
        p = urlsplit(self.path).path
        if p in ('/api/detail', '/api/detail.json', '/api/comments'):
            return self._api(p, b'')
        return super().do_GET()

    def do_POST(self):
        p = urlsplit(self.path).path
        n = int(self.headers.get('Content-Length') or 0)
        body = self.rfile.read(n) if n else b''
        if p in ('/api/detail', '/api/detail.json', '/api/comments'):
            return self._api(p, body)
        return self._send(404, 'text/plain; charset=utf-8', 'not found')


if __name__ == '__main__':
    port = int(sys.argv[1]) if len(sys.argv) > 1 else 8765
    print('serving %s on http://localhost:%d' % (ROOT, port), flush=True)
    ThreadingHTTPServer(('', port), Handler).serve_forever()
