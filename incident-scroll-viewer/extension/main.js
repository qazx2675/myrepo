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

// ── 조회 요청 카운터 ──
// 확장이 'isv-net-start'(detail=실행번호)를 보내면 이후 시작되는 XHR·fetch 요청 수를 센다.
// 시작·종료 때마다 'isv-net'(detail=JSON 글자)을 보내고, 'isv-net-stop' 으로 종료한다.
// 기존 기록기(rec)와 독립적으로 동작하며, 페이지 동작을 바꾸거나 오류를 던지지 않는다.
(() => {
  if (window.__ISV_NET__) return;
  window.__ISV_NET__ = true;
  let active = false, run = 0, seq = 0, started = 0, pending = 0;
  const emit = () => {
    try {
      document.dispatchEvent(new CustomEvent('isv-net', {
        detail: JSON.stringify({ run, started, pending }),
      }));
    } catch (e) { /* 무시 */ }
  };
  const start = (s) => {
    if (!active || s !== seq) return;
    started++;
    pending++;
    emit();
  };
  const end = (s) => {
    if (!active || s !== seq) return;
    pending = Math.max(0, pending - 1);
    emit();
  };
  document.addEventListener('isv-net-start', (e) => {
    try {
      active = true;
      seq++;
      run = e && e.detail != null ? e.detail : seq;
      started = 0;
      pending = 0;
    } catch (er) { /* 무시 */ }
  });
  document.addEventListener('isv-net-stop', () => {
    active = false;
    started = 0;
    pending = 0;
  });

  try {
    const XP = XMLHttpRequest.prototype;
    const oSend = XP.send;
    XP.send = function () {
      const s = active ? seq : 0;
      let counted = false, done = false;
      const finish = () => {
        if (done) return;
        done = true;
        end(s);
      };
      if (s) {
        try {
          this.addEventListener('loadend', finish, { once: true });
          start(s);
          counted = true;
        } catch (e) { /* 무시 */ }
      }
      try {
        return oSend.apply(this, arguments);
      } catch (e) {
        if (counted) {
          try { this.removeEventListener('loadend', finish); } catch (e2) { /* 무시 */ }
          try { finish(); } catch (e2) { /* 무시 */ }
        }
        throw e;
      }
    };
  } catch (e) { /* 무시 */ }

  try {
    const oFetch = window.fetch;
    if (typeof oFetch === 'function') {
      window.fetch = function () {
        const s = active ? seq : 0;
        let done = false;
        const finish = () => {
          if (done) return;
          done = true;
          end(s);
        };
        if (s) {
          try { start(s); } catch (e) { /* 무시 */ }
        }
        let p;
        try {
          p = oFetch.apply(this, arguments);
        } catch (e) {
          if (s) { try { finish(); } catch (e2) { /* 무시 */ } }
          throw e;
        }
        if (s) {
          try {
            if (p && typeof p.then === 'function') {
              p.then((res) => {
                try {
                  if (res && typeof res.clone === 'function') {
                    res.clone().arrayBuffer().then(finish, finish);
                  } else {
                    finish();
                  }
                } catch (e) {
                  finish();
                }
              }, finish);
            } else {
              finish();
            }
          } catch (e) {
            finish();
          }
        }
        return p;
      };
    }
  } catch (e) { /* 무시 */ }
})();
