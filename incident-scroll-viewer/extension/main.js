// 인시던트 이어보기 - 페이지(MAIN) 영역 보조 스크립트
// 확장 영역에서 만든 키보드 이벤트는 페이지 스크립트(jQuery 등)가 keyCode 를 0 으로 본다.
// 그래서 Esc 키 이벤트는 페이지 영역에서 keyCode=27 로 만들어 보낸다.
(() => {
  if (window.__ISV_MAIN__) return;
  window.__ISV_MAIN__ = true;
  document.addEventListener('isv-esc', () => {
    const targets = [document.activeElement, document.body, document].filter(Boolean);
    const seen = new Set();
    for (const t of targets) {
      if (seen.has(t)) continue;
      seen.add(t);
      for (const type of ['keydown', 'keyup']) {
        const ev = new KeyboardEvent(type, { key: 'Escape', code: 'Escape', bubbles: true, cancelable: true });
        Object.defineProperty(ev, 'keyCode', { get: () => 27 });
        Object.defineProperty(ev, 'which', { get: () => 27 });
        t.dispatchEvent(ev);
      }
      break; // 버블링되므로 한 곳이면 충분
    }
  }, true);
})();

// ── 상세 요청 기록기 ──
// 확장이 'isv-rec-start' 를 보내면 기록을 켜고, 'isv-rec-stop' 을 보내면 끄면서 'isv-rec-data' 로 기록(JSON 글자)을 돌려준다.
// 페이지 동작은 그대로 두고, 어떤 오류도 페이지 코드로 던지지 않는다.
(() => {
  if (window.__ISV_REC__) return;
  window.__ISV_REC__ = true;
  let rec = false, buf = [];
  const MAXT = 300 * 1024;
  const abs = (u) => { try { return new URL(String(u), document.baseURI).href; } catch (e) { return String(u); } };
  // 보낸 내용 → 글자. Blob·ArrayBuffer 는 읽지 않는다(null)
  const bodyStr = (b) => {
    try {
      if (b == null) return '';
      if (typeof b === 'string') return b;
      if (b instanceof URLSearchParams) return b.toString();
      if (typeof FormData !== 'undefined' && b instanceof FormData) {
        const p = new URLSearchParams();
        for (const [k, v] of b) if (typeof v === 'string') p.append(k, v);
        return p.toString();
      }
    } catch (e) { /* 무시 */ }
    return null;
  };
  const decode = (ab, ctype) => {
    const m = /charset\s*=\s*["']?([\w-]+)/i.exec(ctype || '');
    const cs = m ? m[1] : (/json/i.test(ctype || '') ? 'utf-8' : document.characterSet);
    try { return new TextDecoder(cs).decode(ab); } catch (e) { return new TextDecoder('utf-8').decode(ab); }
  };
  const push = (r) => { try { if (rec) { r.text = String(r.text || '').slice(0, MAXT); buf.push(r); } } catch (e) { /* 무시 */ } };
  document.addEventListener('isv-rec-start', () => { rec = true; buf = []; });
  document.addEventListener('isv-rec-stop', () => {
    rec = false;
    let d = '[]';
    try { d = JSON.stringify(buf); } catch (e) { /* 무시 */ }
    buf = [];
    document.dispatchEvent(new CustomEvent('isv-rec-data', { detail: d }));
  });

  try {
    const XP = XMLHttpRequest.prototype;
    const oOpen = XP.open, oSet = XP.setRequestHeader, oSend = XP.send;
    const info = new WeakMap();
    XP.open = function (m, u) {
      try { info.set(this, { method: String(m || 'GET').toUpperCase(), url: abs(u), headers: {} }); } catch (e) { /* 무시 */ }
      return oOpen.apply(this, arguments);
    };
    XP.setRequestHeader = function (k, v) {
      try { const i = info.get(this); if (i) i.headers[k] = v; } catch (e) { /* 무시 */ }
      return oSet.apply(this, arguments);
    };
    XP.send = function (b) {
      try {
        const i = info.get(this);
        const body = rec && i ? bodyStr(b) : null;
        if (i && body !== null) {
          const x = this;
          x.addEventListener('loadend', () => {
            try {
              const t = x.responseType === '' || x.responseType === 'text' ? x.responseText : '';
              push({ method: i.method, url: i.url, headers: i.headers, body, status: x.status, ctype: x.getResponseHeader('content-type') || '', text: t });
            } catch (e) { /* 무시 */ }
          });
        }
      } catch (e) { /* 무시 */ }
      return oSend.apply(this, arguments);
    };
  } catch (e) { /* 무시 */ }

  try {
    const oFetch = window.fetch;
    window.fetch = function (input, init) {
      let bodyP = null, method = 'GET', url = '', headers = {};
      try {
        if (rec) {
          const isReq = typeof Request !== 'undefined' && input instanceof Request;
          url = abs(isReq ? input.url : input);
          method = String((init && init.method) || (isReq ? input.method : 'GET')).toUpperCase();
          const hs = (init && init.headers) || (isReq ? input.headers : null);
          if (hs) new Headers(hs).forEach((v, k) => { headers[k] = v; });
          if (init && init.body !== undefined) bodyP = Promise.resolve(bodyStr(init.body));
          else if (isReq && !/^(GET|HEAD)$/.test(method)) bodyP = input.clone().text().catch(() => null);
          else bodyP = Promise.resolve('');
        }
      } catch (e) { bodyP = null; }
      const p = oFetch.apply(this, arguments);
      try {
        if (bodyP) {
          p.then((res) => {
            try {
              const c = res.clone();
              Promise.all([bodyP, c.arrayBuffer()]).then(([body, ab]) => {
                if (body === null) return;
                const ctype = c.headers.get('content-type') || '';
                push({ method, url, headers, body, status: c.status, ctype, text: decode(ab, ctype) });
              }).catch(() => {});
            } catch (e) { /* 무시 */ }
          }, () => {});
        }
      } catch (e) { /* 무시 */ }
      return p;
    };
  } catch (e) { /* 무시 */ }
})();
