// 인시던트 이어보기 - 콘텐츠 스크립트
// 1) 학습: 사용자가 한 번 [행 클릭 → 상세 창 영역 지정 → 닫기 클릭 → 다음 페이지 번호 클릭] 하면 설정 저장
// 2) 이어보기: 목록 각 행을 자동 클릭 → 상세 창 복사 → 닫기 반복, 전체화면 뷰어에 세로로 이어 붙임
//    끝까지 스크롤하면 다음 페이지를 숨은 iframe 에서 같은 방식으로 이어 수집
(() => {
  'use strict';
  if (window.__ISV_LOADED__) return;
  window.__ISV_LOADED__ = true;

  // 확장이 만든 숨은 프레임/복사 프레임 안에서는 아무 것도 하지 않는다.
  try {
    if (window.frameElement && window.frameElement.hasAttribute('data-isv-frame')) return;
  } catch (e) { /* 다른 출처 프레임 */ }

  const IS_TOP = window === window.top;
  const HAS_API = !!(typeof chrome !== 'undefined' && chrome.runtime && chrome.runtime.id);
  // 사용자가 어떤 판을 쓰는지 알 수 있도록 화면에 표시하는 버전(manifest.json 과 맞춘다)
  const VERSION = (HAS_API && chrome.runtime.getManifest && chrome.runtime.getManifest().version) || '1.1.0';
  const FRAME_ID = Math.random().toString(36).slice(2);
  const STORE_KEY = 'isv:' + location.origin;
  const STATE_CLASS = /^(on|active|show|shown|open|opened|in|fade|selected|select|hover|focus|focused|visible|hidden|hide|current|cur|now|ing|is-.+|ng-.+|ui-state-.+|v-.+)$/i;
  const LOADING_TEXT = /(로딩|loading|불러오는\s*중|조회\s*중|잠시만|please wait)/i;
  // 뷰어가 따로 창으로 열리면 그 창의 타이머도 함께 쓴다: 원래 창이 뷰어 창에 가려지면 크롬이 원래 창의 타이머를 느리게 돌리기 때문.
  // (뷰어 창이 닫혀 그 타이머가 안 오더라도 원래 창 타이머로 끝나도록 둘 다 건다)
  let timerWin = window;
  const sleep = (ms) => new Promise((r) => {
    setTimeout(r, ms);
    if (timerWin !== window) { try { if (!timerWin.closed) timerWin.setTimeout(r, ms); } catch (e) { /* 무시 */ } }
  });
  const VIEW_WIN = 'isv-viewer-win';
  // 이름으로 뷰어 창을 찾는다(새 창은 [이어보기 시작]을 누른 직후에만 열 수 있으므로 패널이 먼저 열어 둔다).
  // 같은 출처라서 내용을 쓸 수 있을 때만 쓰고, 막혔거나 다른 출처면 null(현재 페이지 위에 표시).
  function openViewerWin() {
    let w = null;
    try { w = window.open('', VIEW_WIN, 'popup=yes,width=1280,height=900'); } catch (e) { return null; }
    if (!w) return null;
    try {
      const vd = w.document;
      vd.open();
      // 원래 페이지와 같은 문서 모드(표준/호환)로 만들어 복사본 모양이 같게
      vd.write((document.compatMode === 'BackCompat' ? '' : '<!DOCTYPE html>') + '<html><head><meta charset="utf-8"><title>인시던트 이어보기</title></head><body style="margin:0"></body></html>');
      vd.close();
      return w;
    } catch (e) {
      try { w.close(); } catch (e2) { /* 무시 */ }
      return null;
    }
  }

  // ───────────────────────── 저장소 ─────────────────────────
  async function loadStore() {
    let s = null;
    try {
      if (HAS_API) s = (await chrome.storage.local.get(STORE_KEY))[STORE_KEY];
      else s = JSON.parse(localStorage.getItem(STORE_KEY) || 'null');
    } catch (e) { s = null; }
    s = s || {};
    s.paths = s.paths || {};
    s.opts = s.opts || {};
    return s;
  }
  async function saveStore(s) {
    if (HAS_API) await chrome.storage.local.set({ [STORE_KEY]: s });
    else localStorage.setItem(STORE_KEY, JSON.stringify(s));
  }
  async function getTimeoutMs() {
    const s = await loadStore();
    const sec = Number(s.opts.timeoutSec) || 6;
    return Math.max(2, Math.min(60, sec)) * 1000;
  }
  // 본 건 기록(인시던트 번호 → 불러온 시각). 여러 프레임이 동시에 써도 설정을 덮어쓰지 않도록 설정과 따로 저장한다.
  const SEEN_KEY = 'isv-seen:' + location.origin;
  async function loadSeen() {
    try {
      if (HAS_API) return (await chrome.storage.local.get(SEEN_KEY))[SEEN_KEY] || {};
      return JSON.parse(localStorage.getItem(SEEN_KEY) || 'null') || {};
    } catch (e) { return {}; }
  }
  async function saveSeen(o) {
    if (HAS_API) await chrome.storage.local.set({ [SEEN_KEY]: o });
    else localStorage.setItem(SEEN_KEY, JSON.stringify(o));
  }
  function hhmm(t) { const d = new Date(t); return String(d.getHours()).padStart(2, '0') + ':' + String(d.getMinutes()).padStart(2, '0'); }
  // 인시던트 번호: 행 글자에서 REQ 로 시작하는 첫 번호(마지막 숫자까지)
  function incNo(t) { const m = String(t || '').match(/REQ[\w-]*\d/); return m ? m[0] : ''; }

  // ───────────────────────── 메시지 ─────────────────────────
  function broadcast(msg) {
    msg.from = FRAME_ID;
    if (HAS_API) {
      chrome.runtime.sendMessage({ type: 'isv-relay', payload: msg }).catch(() => handle(msg));
    } else {
      handle(msg);
    }
  }
  function status(text) { broadcast({ cmd: 'status', text }); }

  if (HAS_API) {
    chrome.runtime.onMessage.addListener((msg, sender, sendResponse) => {
      if (msg && msg.cmd === 'ping') { sendResponse({ ok: true }); return; }
      handle(msg);
    });
  } else {
    window.__ISV__ = { handle: (m) => handle(m) }; // 테스트 하네스용
  }

  function handle(msg) {
    if (!msg || !msg.cmd) return;
    switch (msg.cmd) {
      case 'toggle-panel': if (IS_TOP) panel.toggle(); break;
      case 'status': if (IS_TOP) panel.setStatus(msg.text); break;
      case 'diag-result': if (IS_TOP) panel.addDiag(msg.text); break;
      case 'view-started': if (IS_TOP) panel.viewStarted(); break;
      case 'learn-start': learn.start(msg.mode); break;
      case 'learn-paste': learn.paste(msg.text); break;
      case 'paste-ok': if (IS_TOP) panel.pasteOk(msg.text); break;
      case 'learn-claimed': if (msg.from !== FRAME_ID) learn.stop(); break;
      case 'learn-action': if (learn.active) learn.action(msg.action); break;
      case 'learn-done': if (IS_TOP) panel.setLearning(false); break;
      case 'view-start': viewer.tryStart(); break;
      case 'diag': runDiag(); break;
      case 'reset': resetConfig(); break;
      case 'clear-seen': clearSeen(); break;
      case 'set-opts': setOpts(msg.opts); break;
    }
  }

  async function resetConfig() {
    const s = await loadStore();
    const had = Object.keys(s.paths).length;
    s.paths = {};
    await saveStore(s);
    if (had) status('학습한 설정을 지웠습니다. [학습]부터 다시 하세요.');
    else if (IS_TOP) status('지울 설정이 없습니다.');
  }
  async function clearSeen() {
    const n = Object.keys(await loadSeen()).length;
    await saveSeen({});
    if (viewer.seenRec) viewer.seenRec = {};
    if (n) status('본 건 기록 ' + n + '건을 지웠습니다.');
    else if (IS_TOP) status('지울 본 건 기록이 없습니다.');
  }
  async function setOpts(opts) {
    const s = await loadStore();
    Object.assign(s.opts, opts || {});
    await saveStore(s);
  }

  // ───────────────────────── DOM 도구 ─────────────────────────
  function q(doc, sel) { try { return sel ? doc.querySelector(sel) : null; } catch (e) { return null; } }
  function qa(doc, sel) { try { return sel ? [...doc.querySelectorAll(sel)] : []; } catch (e) { return []; } }
  function cssOf(el) { return el.ownerDocument.defaultView.getComputedStyle(el); }
  function textOf(el) { return el ? String(el.innerText || el.textContent || '').replace(/\s+/g, ' ').trim() : ''; }
  function isVisible(el) {
    if (!el || !el.isConnected) return false;
    const cs = cssOf(el);
    if (cs.display === 'none' || cs.visibility === 'hidden' || Number(cs.opacity) === 0) return false;
    const r = el.getBoundingClientRect();
    return r.width > 2 && r.height > 2;
  }
  function area(el) { const r = el.getBoundingClientRect(); return r.width * r.height; }
  function isOurs(el) {
    return !!(el && el.closest && el.closest('[data-isv-ui]'));
  }
  function goodId(id) { return id && /^[A-Za-z][\w-]*$/.test(id) && !/\d{4,}/.test(id); }

  // CSS 경로. nth=false 면 순번 없이 태그+클래스만(동적으로 붙는 창 대비).
  function cssPath(el, nth) {
    const doc = el.ownerDocument;
    const parts = [];
    while (el && el.nodeType === 1 && el !== doc.documentElement && el !== doc.body) {
      if (goodId(el.id)) { parts.unshift('#' + CSS.escape(el.id)); break; }
      let s = el.tagName.toLowerCase();
      const cls = [...el.classList].filter((c) => !STATE_CLASS.test(c) && /^[A-Za-z_-][\w-]*$/.test(c)).slice(0, 3);
      if (cls.length) s += '.' + cls.map((c) => CSS.escape(c)).join('.');
      const p = el.parentElement;
      if (nth && p) {
        const same = [...p.children].filter((c) => c.tagName === el.tagName);
        if (same.length > 1) s += ':nth-of-type(' + (same.indexOf(el) + 1) + ')';
      }
      parts.unshift(s);
      el = p;
    }
    if (!parts.length || !parts[0].startsWith('#')) parts.unshift('body');
    return parts.join(' > ');
  }
  // root 에서 el 까지 [{tag, i}] (같은 태그 형제 중 순번)
  function relPath(root, el) {
    const path = [];
    while (el && el !== root) {
      const p = el.parentElement;
      if (!p) return null;
      const same = [...p.children].filter((c) => c.tagName === el.tagName);
      path.unshift({ tag: el.tagName, i: same.indexOf(el) });
      el = p;
    }
    return el === root ? path : null;
  }
  function resolvePath(root, path) {
    if (!root || !path) return null;
    let el = root;
    for (const st of path) {
      const same = [...el.children].filter((c) => c.tagName === st.tag);
      el = same[st.i];
      if (!el) return null;
    }
    return el;
  }

  function fire(el, dbl) {
    const o = { bubbles: true, cancelable: true, button: 0 };
    try {
      el.dispatchEvent(new MouseEvent('mousedown', o));
      el.dispatchEvent(new MouseEvent('mouseup', o));
    } catch (e) { /* 무시 */ }
    el.click();
    if (dbl) { try { el.dispatchEvent(new MouseEvent('dblclick', Object.assign({ detail: 2 }, o))); } catch (e) { /* 무시 */ } }
  }
  function pressEsc(doc) { doc.dispatchEvent(new CustomEvent('isv-esc')); }

  // ───────────────────────── 목록·상세 찾기 ─────────────────────────
  // 행마다 달라지는 class(짝/홀, 선택, 상태 표시 등)는 비교에서 뺀다
  const ROW_VARIANT = /(even|odd|first|last|hover|focus|select|active|current|highlight|stripe|alt|checked|disabled|expanded|collapsed|row-?\d+|index|position|level-\d+|\d{2,})/i;
  function stableClasses(el) {
    return [...el.classList].filter((c) => !STATE_CLASS.test(c) && !ROW_VARIANT.test(c));
  }
  function similar(a, b) {
    if (a.tagName !== b.tagName) return false;
    const ca = stableClasses(a), cb = stableClasses(b);
    if (!ca.length && !cb.length) return true;
    return ca.some((c) => cb.includes(c));
  }
  // el 과 비슷한 형제들이 "세로로 쌓인 목록" 인지(표 행·div 그리드 행). 가로로 나열된 칸(셀)은 제외.
  function verticalSiblings(el, min) {
    const p = el.parentElement;
    if (!p) return null;
    const sibs = [...p.children].filter((c) => similar(c, el));
    if (sibs.length < (min || 3)) return null;
    const rects = sibs.map((c) => c.getBoundingClientRect()).filter((r) => r.width > 2 && r.height > 2);
    if (rects.length < 2) return null;
    const tops = new Set(rects.map((r) => Math.round(r.top)));
    const lefts = rects.map((r) => r.left);
    const vertical = tops.size >= rects.length * 0.8 && Math.max(...lefts) - Math.min(...lefts) < 30;
    return vertical ? sibs : null;
  }
  function analyzeRow(target) {
    const doc = target.ownerDocument;
    let row = null;
    // 1순위: 클릭 위치에서 위로 올라가며 처음 만나는 "세로로 반복되는 형제" (tr, li, div 그리드 행 모두)
    // (한 칸 안에 2줄로 쌓인 글자를 행으로 착각하지 않도록 먼저 3개 이상 반복을 찾고, 없으면 2개)
    for (const min of [3, 2]) {
      for (let el = target; el && el !== doc.body && el !== doc.documentElement; el = el.parentElement) {
        if (verticalSiblings(el, min)) { row = el; break; }
      }
      if (row) break;
    }
    // 2순위: 예전 규칙(표·목록 태그)
    if (!row) {
      row = target.closest('tr');
      if (row && !row.querySelector('td')) row = null;
      if (!row) row = target.closest('li,[role=row]');
    }
    if (!row || !row.parentElement) return null;
    const clickEl = target.closest('a,button,[onclick],[role=button],[role=link]');
    const tgt = clickEl && clickEl !== row && row.contains(clickEl) ? clickEl : target;
    const container = row.parentElement;
    const tp = relPath(row, tgt) || [];
    return {
      el: row,
      info: {
        containerSel: cssPath(container, true),
        containerSelLoose: cssPath(container, false),
        rowTag: row.tagName,
        rowSig: stableClasses(row),
        targetPath: tp,
        cellPath: tp.slice(0, 1),
        sample: textOf(row).slice(0, 80),
      },
    };
  }

  // 학습 1단계가 실패했을 때 패널에 보여 줄 "클릭한 위치의 구조"
  function describeChain(target, e) {
    const L = ['■ 클릭한 위치 구조 (아래 내용을 알려 주세요)'];
    try {
      const path = e && e.composedPath ? e.composedPath() : [];
      if (path[0] && path[0] !== target) L.push('  ※ shadow DOM 안쪽 클릭: 실제 대상 ' + (path[0].tagName || path[0].nodeName));
    } catch (er) { /* 무시 */ }
    L.push('  프레임: ' + (IS_TOP ? '최상위' : '하위 프레임') + ' ' + location.pathname);
    let el = target, depth = 0;
    while (el && el.nodeType === 1 && depth < 14) {
      const p = el.parentElement;
      const r = el.getBoundingClientRect();
      const same = p ? [...p.children].filter((c) => c.tagName === el.tagName).length : 1;
      const sim = p ? [...p.children].filter((c) => similar(c, el)).length : 1;
      let cls = typeof el.className === 'string' ? el.className.trim().replace(/\s+/g, '.') : '';
      if (cls.length > 60) cls = cls.slice(0, 60) + '…';
      const attrs = ['role', 'onclick', 'data-row-index', 'data-id', 'tabindex'].filter((a) => el.hasAttribute && el.hasAttribute(a)).join(',');
      L.push('  ' + '  '.repeat(Math.min(depth, 6)) + el.tagName.toLowerCase() + (el.id ? '#' + el.id : '') + (cls ? '.' + cls : '') +
        '  [같은태그 형제 ' + same + ', 비슷한 형제 ' + sim + ', 위치 ' + Math.round(r.left) + ',' + Math.round(r.top) + ' 크기 ' + Math.round(r.width) + 'x' + Math.round(r.height) + (attrs ? ', 속성 ' + attrs : '') + ']');
      if (el.tagName === 'BODY') break;
      el = p; depth++;
    }
    if (target.tagName === 'CANVAS') L.push('  ※ 목록이 그림(canvas)으로 그려져 있어 행 구조가 HTML 에 없습니다.');
    return L.join('\n');
  }

  function findRows(doc, cfg) {
    const sig = cfg.row.rowSig || [];
    const isRow = (r) => r.tagName === cfg.row.rowTag && (!sig.length || stableClasses(r).some((c) => sig.includes(c))) && resolvePath(r, cellPathOf(cfg));
    let container = q(doc, cfg.row.containerSel);
    if (container && isOurs(container)) container = null;
    if (!container || ![...container.children].some(isRow)) {
      // 순번 없는 경로로 찾되, 행이 가장 많은 것을 고른다
      const cands = qa(doc, cfg.row.containerSelLoose).filter((c) => !isOurs(c));
      let best = null, bestN = 0;
      for (const c of cands) {
        const n = [...c.children].filter(isRow).length;
        if (n > bestN) { best = c; bestN = n; }
      }
      container = best;
    }
    if (!container) return [];
    const rows = [...container.children].filter((r) => isRow(r) && textOf(r).length > 0);
    // 절대 위치로 배치되는 그리드는 DOM 순서와 화면 순서가 다를 수 있어 화면 위→아래로 정렬
    const tops = rows.map((r) => r.getBoundingClientRect().top);
    if (rows.length > 1 && tops.every((t, i) => i === 0 || t !== tops[i - 1])) {
      return rows.map((r, i) => [r, tops[i]]).sort((x, y) => x[1] - y[1]).map((x) => x[0]);
    }
    return rows;
  }
  // 화면에 보이는 행만 그리는 목록(가상 스크롤) 대응: 목록의 스크롤 영역을 한 화면 내린다
  function listScroller(doc, row) {
    let sc = row.parentElement;
    const win = doc.defaultView;
    while (sc && sc !== doc.body && sc !== doc.documentElement) {
      const cs = win.getComputedStyle(sc);
      if (/(auto|scroll)/.test(cs.overflowY) && sc.scrollHeight > sc.clientHeight + 5) break;
      sc = sc.parentElement;
    }
    if (!sc || sc === doc.body || sc === doc.documentElement) sc = doc.scrollingElement || doc.documentElement;
    return sc;
  }
  // 스크롤 위치를 바꾸고 알린다(백그라운드 탭에서는 scroll 이벤트가 늦게 오므로 직접 한 번 더 알린다)
  function setScroll(doc, sc, top) {
    const before = sc.scrollTop;
    sc.scrollTop = top;
    if (Math.abs(sc.scrollTop - before) < 2) return false;
    try {
      const tgt = sc === doc.scrollingElement || sc === doc.documentElement ? doc : sc;
      tgt.dispatchEvent(new Event('scroll'));
    } catch (e) { /* 무시 */ }
    return true;
  }
  // 반환: 'new'(새 행이 그려짐) | 'moved'(내려갔지만 새 행 없음) | 'end'(더 내려가지 않음) | false(행 없음)
  async function scrollRowsMore(doc, cfg) {
    const rows = findRows(doc, cfg);
    if (!rows.length) return false;
    const sc = listScroller(doc, rows[0]);
    if (!setScroll(doc, sc, sc.scrollTop + Math.max(100, sc.clientHeight * 0.8))) return 'end';
    const known = new Set(rows.map((r) => textOf(r)));
    for (let i = 0; i < 8; i++) {
      await sleep(200);
      if (findRows(doc, cfg).some((r) => !known.has(textOf(r)))) return 'new';
    }
    return 'moved'; // 내려가기는 했지만 새 행이 그려지지 않음
  }
  // 화면에 보이는 줄만 그리는 목록에서 지금 안 그려진 행을 찾아간다(맨 위부터 한 화면씩 내리며)
  async function seekRow(doc, cfg, find, state) {
    let r = find();
    if (r) return r;
    const rows = findRows(doc, cfg);
    if (!rows.length) return null;
    const sc = listScroller(doc, rows[0]);
    if (sc.scrollHeight <= sc.clientHeight + 5) return null; // 스크롤할 것이 없으면 정말 없는 것
    setScroll(doc, sc, 0);
    await sleep(300);
    for (let i = 0; i < 500; i++) {
      if (state.stopped) return null;
      r = find();
      if (r) return r;
      if (!setScroll(doc, sc, sc.scrollTop + Math.max(100, sc.clientHeight * 0.8))) { await sleep(300); return find(); }
      await sleep(250);
    }
    return null;
  }
  function cellPathOf(cfg) { return cfg.row.cellPath || cfg.row.targetPath; }
  // 클릭할 요소: 학습한 위치 → 같은 칸 → 행. 그 안에 링크/버튼이 있으면 그것을 누른다.
  function clickTargetOf(row, cfg) {
    const t = resolvePath(row, cfg.row.targetPath) || resolvePath(row, cellPathOf(cfg)) || row;
    if (t.matches('a,button,[onclick],[role=button]')) return t;
    return t.querySelector('a[href],a[onclick],button,[onclick],[role=button]') || t;
  }

  function findModal(doc, cfg) {
    // 뷰어 안 복사본(같은 id·class)은 제외
    const list = qa(doc, cfg.modal.sel).filter((e) => !isOurs(e) && isVisible(e));
    if (list.length) return list.sort((a, b) => area(b) - area(a))[0];
    const n = qa(doc, cfg.modal.selNth).find((e) => !isOurs(e));
    return n && isVisible(n) ? n : null;
  }

  // 상세 창 내용 서명(글자). 창 안 iframe(같은 출처)의 글자도 포함한다.
  // 0.1초마다 다시 읽으므로 화면 배치 계산이 필요한 innerText 대신 textContent 를 쓴다(긴 상세 창에서 훨씬 빠름).
  const rawText = (el) => (el ? String(el.textContent || '').replace(/\s+/g, ' ').trim() : '');
  function modalSig(el) {
    let t = rawText(el);
    for (const f of el.querySelectorAll('iframe')) {
      try { const d = f.contentDocument; if (d && d.body) t += ' |F| ' + rawText(d.body); } catch (e) { /* 다른 출처 */ }
    }
    return t;
  }
  // 아직 불러오는 중인지: 짧은 창의 "로딩 중" 글자, 또는 보이는 로딩 표시(스피너 등)
  function spinVisible(el) {
    for (const x of el.querySelectorAll('[class*="loading" i],[class*="spinner" i],[aria-busy="true"]')) {
      if (!isVisible(x) || rawText(x).length >= 40) continue;
      const r = x.getBoundingClientRect();
      if (r.right > 0 && r.bottom > 0) return true;
    }
    return false;
  }
  // state.noSpin: 로딩 표시처럼 보이지만 늘 떠 있는 요소가 있는 사이트(한 번 확인되면 그 판정은 끈다)
  function isLoading(el, sig, state) {
    if (sig.length < 300 && LOADING_TEXT.test(textOf(el))) return true;
    return !(state && state.noSpin) && spinVisible(el);
  }
  // 행이 가리키는 인시던트 번호(REQ-…, INC… 등). 상세 창 글자에 이 번호가 있어야 "이 행의 창"으로 인정한다.
  const alnum = (t) => String(t || '').replace(/[^0-9A-Za-z]/g, '').toUpperCase();
  // 번호가 상세 창 글자 또는 입력칸 값에 있는지
  function hasTok(m, sig, tok) {
    if (alnum(sig).includes(tok)) return true;
    for (const i of m.querySelectorAll('input,textarea')) if (i.value && alnum(i.value).includes(tok)) return true;
    return false;
  }
  // 이 건의 번호는 없고 같은 모양의 다른 번호만 보이면 다른 건의 창(이전 건의 늦은 응답 등)
  function foreignTok(sig, tok) {
    const re = /^REQ/.test(tok) ? /REQ[\w-]*\d/g : /\b[A-Z][A-Z0-9]{1,9}[-_]?\d{4,}\b/g;
    const found = String(sig || '').match(re) || [];
    return found.length > 0 && !found.some((x) => alnum(x) === tok);
  }
  function rowToken(t) {
    const s = String(t || '');
    return alnum(incNo(s) || (s.match(/\b[A-Z][A-Z0-9]{1,9}[-_]?\d{4,}\b/) || [])[0] || '');
  }
  function framesReady(el) {
    for (const f of el.querySelectorAll('iframe')) {
      try {
        const d = f.contentDocument;
        if (d && (d.readyState !== 'complete' || d.URL === 'about:blank') && f.getAttribute('src')) return false;
      } catch (e) { /* 다른 출처: 확인 불가 → 준비된 것으로 봄 */ }
    }
    return true;
  }

  function dialogLike(el) {
    const s = ((el.id || '') + ' ' + (typeof el.className === 'string' ? el.className : '')).toLowerCase();
    return el.getAttribute('role') === 'dialog' || el.getAttribute('role') === 'alertdialog' ||
      el.getAttribute('aria-modal') === 'true' || /(modal|popup|pop|layer|dialog|lyr|detail)/.test(s);
  }
  function modalCandidates(target) {
    const doc = target.ownerDocument;
    const c = [];
    let el = target;
    while (el && el !== doc.body && el !== doc.documentElement) { c.push(el); el = el.parentElement; }
    return c;
  }
  function pickDefaultIndex(cands) {
    const win = cands[0].ownerDocument.defaultView;
    const vp = win.innerWidth * win.innerHeight;
    let idx = -1;
    cands.forEach((el, i) => { if (dialogLike(el) && area(el) < vp * 0.9 && area(el) > 20000) idx = i; });
    if (idx >= 0) return idx;
    cands.forEach((el, i) => { const p = cssOf(el).position; if ((p === 'fixed' || p === 'absolute') && area(el) < vp * 0.95) idx = i; });
    if (idx >= 0) return idx;
    let best = 0;
    cands.forEach((el, i) => { if (area(el) <= vp * 0.95 && area(el) > area(cands[best])) best = i; });
    return best;
  }

  function findCloseLike(modal) {
    const els = [...modal.querySelectorAll('a,button,input[type=button],[onclick],[role=button],span,i,img')];
    return els.find((b) => {
      const t = (textOf(b) || b.title || b.getAttribute('alt') || b.getAttribute('aria-label') || b.value || '').trim();
      const c = (typeof b.className === 'string' ? b.className : '').toLowerCase();
      return isVisible(b) && (/^(닫기|close|x|×|✕)$/i.test(t) || /(^|[\s_-])(close|btn-close|btnclose|cls)([\s_-]|$)/.test(c));
    }) || null;
  }

  // 상세 창 닫기. 열린 창이 남으면 다음 건이 모두 틀어지므로 포기하지 않는다.
  // 마지막에 성공한 방법을 먼저 쓰고, 계속 실패하는 사이트에서는 기다리는 시간만 줄인다.
  async function closeModal(doc, cfg, modal, state) {
    const gone = () => !modal.isConnected || !isVisible(modal) || !findModal(doc, cfg);
    if (gone()) return true;
    const waitN = (state.closeFails || 0) >= 3 ? 3 : 20;
    const tryOnce = async (fn) => {
      try { fn(); } catch (e) { return false; }
      for (let i = 0; i < waitN; i++) { await sleep(100); if (gone()) return true; }
      return false;
    };
    const c = cfg.close || { type: 'auto' };
    const ways = {
      el: () => {
        let b = c.rel ? resolvePath(modal, c.rel) : null;
        if (!b || !isVisible(b)) b = qa(doc, c.sel).find((e) => !isOurs(e) && isVisible(e));
        return b ? () => fire(b) : null;
      },
      esc: () => () => pressEsc(doc),
      auto: () => { const a = findCloseLike(modal); return a ? () => fire(a) : null; },
    };
    const order = c.type === 'el' ? ['el', 'esc', 'auto'] : ['esc', 'auto'];
    if (state.closeHow && order.includes(state.closeHow)) order.sort((a, b) => (b === state.closeHow) - (a === state.closeHow));
    for (const k of order) {
      if (gone()) return true;
      const fn = ways[k]();
      if (fn && await tryOnce(fn)) { state.closeHow = k; state.closeFails = 0; return true; }
    }
    state.closeFails = (state.closeFails || 0) + 1;
    return false;
  }

  // ───────────────────────── 복사(클론) ─────────────────────────
  // 스크롤 영역 처리: 'keep'(원래 높이·스크롤 유지) / 'expand'(펼침) / null(스크롤 영역 아님)
  // 상세 창 대부분을 차지하거나 안에 또 스크롤 영역이 있는 큰 영역(본문)은 펼치고, 코멘트 목록 같은 작은 영역은 유지한다.
  const isScroller = (el, cs) => /(auto|scroll|hidden)/.test(cs.overflowY) && el.scrollHeight > el.clientHeight + 2;
  function scrollMode(el, rootArea) {
    const cs = cssOf(el);
    if (!isScroller(el, cs)) return null;
    if (!/(auto|scroll)/.test(cs.overflowY) || area(el) >= rootArea * 0.5) return 'expand';
    for (const x of el.querySelectorAll('*')) if (/(auto|scroll)/.test(cssOf(x).overflowY) && x.scrollHeight > x.clientHeight + 2) return 'expand';
    return 'keep';
  }
  // 유지한 스크롤 영역의 스크롤 위치를 원래대로(붙인 뒤에 호출)
  function restoreScroll(root) {
    for (const el of root.querySelectorAll('[data-isv-st]')) el.scrollTop = Number(el.dataset.isvSt) || 0;
  }
  function expandClone(src, clone) {
    const S = [src, ...src.querySelectorAll('*')];
    const C = [clone, ...clone.querySelectorAll('*')];
    const rootArea = Math.max(1, area(src));
    for (let i = 0; i < S.length; i++) {
      const s = S[i], c = C[i];
      if (!c || !s) continue;
      if (c.tagName === 'SCRIPT') { c.remove(); continue; }
      const cs = cssOf(s);
      const sm = i > 0 ? scrollMode(s, rootArea) : (isScroller(s, cs) ? 'expand' : null);
      if (sm === 'expand') {
        c.style.setProperty('max-height', 'none', 'important');
        c.style.setProperty('height', 'auto', 'important');
        c.style.setProperty('overflow', 'visible', 'important');
      } else if (sm === 'keep') {
        // 바깥이 펼쳐져도 높이가 바뀌지 않도록 원래 크기를 고정
        const h = Math.round(s.getBoundingClientRect().height);
        c.style.setProperty('box-sizing', 'border-box', 'important');
        c.style.setProperty('height', h + 'px', 'important');
        c.style.setProperty('max-height', h + 'px', 'important');
        c.style.setProperty('overflow-y', 'auto', 'important');
        if (s.scrollTop) c.setAttribute('data-isv-st', Math.round(s.scrollTop));
      }
      if (i > 0 && (cs.position === 'fixed' || (cs.position === 'absolute' && area(s) > rootArea * 0.3))) {
        c.style.setProperty('position', 'relative', 'important');
        for (const k of ['top', 'left', 'right', 'bottom']) c.style.setProperty(k, 'auto', 'important');
        c.style.setProperty('transform', 'none', 'important');
      }
      // 입력값 보존
      if (s.tagName === 'TEXTAREA') c.textContent = s.value;
      else if (s.tagName === 'INPUT') { c.setAttribute('value', s.value); if (s.checked) c.setAttribute('checked', ''); }
      else if (s.tagName === 'SELECT') { const o = c.options && c.options[s.selectedIndex]; if (o) o.setAttribute('selected', ''); }
      // 상대 주소 → 절대 주소
      if (s.tagName === 'IMG' && s.currentSrc) { c.setAttribute('src', s.currentSrc); c.removeAttribute('srcset'); c.removeAttribute('loading'); }
      if (s.tagName === 'A' && s.getAttribute('href')) {
        if (/^\s*javascript:/i.test(s.getAttribute('href'))) c.removeAttribute('href');
        else c.setAttribute('href', s.href);
      }
      // 인라인 이벤트 제거(뷰어 안에서 클릭해도 원래 페이지 동작이 실행되지 않게)
      for (const a of [...c.attributes]) if (/^on/i.test(a.name)) c.removeAttribute(a.name);
      if (s.tagName === 'CANVAS') {
        try { const img = c.ownerDocument.createElement('img'); img.src = s.toDataURL(); c.replaceWith(img); } catch (e) { /* 무시 */ }
      }
      if (s.tagName === 'IFRAME') cloneFrame(s, c);
    }
  }

  // 상세 창 안 iframe: 현재 화면 그대로를 srcdoc 으로 고정(스크립트 제외)
  function cloneFrame(s, c) {
    let h = s.getBoundingClientRect().height;
    for (const a of [...c.attributes]) if (/^on/i.test(a.name)) c.removeAttribute(a.name);
    c.setAttribute('data-isv-frame', '1');
    c.style.setProperty('width', '100%', 'important');
    try {
      const d = s.contentDocument;
      if (d && d.documentElement && d.URL !== 'about:blank') {
        h = Math.max(h, d.documentElement.scrollHeight, d.body ? d.body.scrollHeight : 0);
        const html = d.documentElement.cloneNode(true);
        expandClone(d.documentElement, html);
        let head = html.querySelector('head');
        if (!head) { head = d.createElement('head'); html.prepend(head); }
        const base = d.createElement('base');
        base.href = d.URL;
        head.prepend(base);
        const hs = d.createElement('style');
        hs.textContent = '::highlight(isv-hit){background-color:#fde047;color:inherit}::highlight(isv-cur){background-color:#f97316;color:#fff}';
        head.appendChild(hs);
        c.removeAttribute('src');
        c.setAttribute('sandbox', 'allow-same-origin');
        c.srcdoc = '<!DOCTYPE html>' + html.outerHTML;
        c.addEventListener('load', () => {
          try {
            const cd = c.contentDocument;
            restoreScroll(cd);
            // 복사된 프레임 안을 클릭한 뒤에도 j/k/Esc 가 동작하도록
            cd.addEventListener('keydown', (ev) => viewer.onKey(ev));
            if (viewer.lastQ) viewer.searchFrameLater(c);
            const b = cd.body;
            if (!b) return;
            const cs = cd.defaultView.getComputedStyle(b);
            const hh = Math.ceil(b.getBoundingClientRect().height + parseFloat(cs.marginTop) + parseFloat(cs.marginBottom)) + 4;
            if (hh > 40) c.style.setProperty('height', hh + 'px', 'important');
          } catch (e) { /* 무시 */ }
        });
      } else if (s.src) {
        c.setAttribute('src', s.src);
        c.setAttribute('sandbox', 'allow-same-origin allow-scripts allow-forms');
      }
    } catch (e) {
      if (s.src) c.setAttribute('src', s.src);
    }
    c.style.setProperty('height', Math.max(150, Math.round(h)) + 'px', 'important');
  }

  function cloneForView(src) {
    const clone = src.cloneNode(true);
    const cs = cssOf(src);
    const r = src.getBoundingClientRect();
    // 창 너비 맞춤: 원래 상세 창 너비만큼 꽉 찬 안쪽 블록도 함께 늘린다(복사 직후, 구조가 같을 때 짝지음)
    const widen = [];
    if (r.width > 0) {
      const sAll = src.querySelectorAll('*');
      const cAll = clone.querySelectorAll('*');
      if (sAll.length === cAll.length) {
        for (let i = 0; i < sAll.length && i < 3000; i++) {
          const w = sAll[i].getBoundingClientRect().width;
          if (w < r.width - 24) continue;
          const d = cssOf(sAll[i]).display;
          if (/^(block|flex|grid|table|flow-root|list-item)$/.test(d)) widen.push(cAll[i]);
        }
      }
    }
    expandClone(src, clone);
    for (const el of widen) {
      el.style.setProperty('width', '100%', 'important');
      el.style.setProperty('max-width', 'none', 'important');
      el.style.setProperty('box-sizing', 'border-box', 'important');
    }
    const st = clone.style;
    const set = (k, v) => st.setProperty(k, v, 'important');
    set('position', 'relative');
    for (const k of ['top', 'left', 'right', 'bottom']) set(k, 'auto');
    set('transform', 'none');
    set('margin', '0');
    set('max-height', 'none');
    set('height', 'auto');
    set('width', '100%');
    set('max-width', 'none');
    set('min-width', '0');
    set('box-sizing', 'border-box');
    set('display', cs.display === 'none' || cs.display === 'inline' ? 'block' : cs.display);
    set('visibility', 'visible');
    set('opacity', '1');
    set('z-index', 'auto');
    set('animation', 'none');
    set('transition', 'none');
    set('overflow', 'visible');
    return clone;
  }

  // ───────────────────────── 한 건 수집 ─────────────────────────
  // 중지(또는 뷰어 닫기)되면 원래 화면에 상세 창이 열린 채 남지 않도록 닫고 끝낸다
  async function stopRes(doc, cfg) {
    const m = findModal(doc, cfg);
    if (m) await closeModal(doc, cfg, m, { closeFails: 0 });
    return { error: '중지됨' };
  }
  // row: 행 요소, 또는 지금의 행을 찾아 주는 함수(닫을 때 목록을 다시 그리는 사이트 대응)
  // 실패하면 더 긴 시간으로 한 번 더 시도한다(내용이 긴 건은 서버 응답이 6초를 넘기 쉬움).
  async function captureRow(doc, cfg, row, prevSig, timeoutMs, state, rowText) {
    const tok = rowToken(rowText || (typeof row === 'function' ? '' : textOf(row)));
    // 느린 사이트: 최근 성공한 건이 걸린 시간에 맞춰 첫 시도 시간을 늘린다(최대 60초)
    const first = Math.max(timeoutMs, state.autoMs || 0);
    const tries = [first, Math.min(60000, Math.round(first * 2.5))];
    const rowNow = async (ms) => {
      if (typeof row !== 'function') return row.isConnected ? row : null;
      for (const t0 = Date.now(); ; await sleep(200)) {
        if (state.stopped) return null;
        const r = row();
        if (r || Date.now() - t0 >= ms) return r || null;
      }
    };
    let lastErr = '';
    for (let k = 0; k < tries.length; k++) {
      // 남아 있는 상세 창(이전 건이 늦게 열린 것 등)을 먼저 닫는다
      const left = findModal(doc, cfg);
      if (left) await closeModal(doc, cfg, left, state);
      if (state.stopped) return stopRes(doc, cfg);
      const r = await rowNow(tries[k]);
      if (state.stopped) return stopRes(doc, cfg);
      if (!r) { lastErr = '목록 행이 사라짐(다시 그려짐)'; break; }
      const res = await captureOnce(doc, cfg, r, prevSig, tries[k], state, tok, k, k === tries.length - 1);
      if (res.node) learnTime(state, res.took, timeoutMs);
      if (res.node || res.error === '중지됨') return res;
      lastErr = res.error;
    }
    // 실패: 늦게 열린 창이 다음 건에 섞이지 않도록 잠깐 기다렸다 닫는다
    for (let i = 0; i < 5 && !state.stopped; i++) {
      const m = findModal(doc, cfg);
      if (m) { await closeModal(doc, cfg, m, state); break; }
      await sleep(200);
    }
    return { error: lastErr + ' (' + tries.length + '번 시도)' };
  }
  // 최근 8건의 걸린 시간 중 가장 긴 값이 설정값의 70%를 넘으면, 그 1.5배를 다음 건의 첫 시도 시간으로 쓴다
  function learnTime(state, took, baseMs) {
    if (!took) return;
    const r = state.recentMs = (state.recentMs || []).concat(took).slice(-8);
    const mx = Math.max(...r);
    state.autoMs = mx > baseMs * 0.7 ? Math.min(30000, Math.round(mx * 1.5 / 1000) * 1000) : 0;
  }
  async function captureOnce(doc, cfg, row, prevSig, timeoutMs, state, tok, attempt, lastTry) {
    const note = (t) => { if (state.note) state.note(t + (attempt ? ' (다시 시도, 최대 ' + Math.round(timeoutMs / 1000) + '초)' : ' (최대 ' + Math.round(timeoutMs / 1000) + '초)')); };
    const t0 = Date.now();
    fire(clickTargetOf(row, cfg), cfg.row.dbl);
    let modal = null, sec = -1, cand = null, candSig = '', candSince = 0, tokOk = false;
    while (Date.now() - t0 < timeoutMs) {
      await sleep(100);
      if (state.stopped) return stopRes(doc, cfg);
      const s2 = Math.floor((Date.now() - t0) / 1000);
      if (s2 !== sec) { sec = s2; note('상세 창 대기 ' + s2 + '초'); }
      const m = findModal(doc, cfg);
      if (!m) continue;
      const sig = modalSig(m);
      if (!sig || sig === prevSig) continue;
      if (tok && !state.noTok) {
        if (hasTok(m, sig, tok)) { state.tokHit = (state.tokHit || 0) + 1; tokOk = true; modal = m; break; }
        // 번호가 아직 없음: 불러오는 중이거나, 이전 건의 늦은 응답이거나, 상세 창에 번호가 안 나오는 사이트
        if (sig !== candSig) { cand = m; candSig = sig; candSince = Date.now(); }
        // 번호가 맞은 적 없는 사이트이거나 마지막 시도이면: 1.5초 동안 그대로이고 로딩 중이 아니면 받아들인다(예전 방식)
        // 번호가 없어도 1.5초 동안 그대로이고 로딩 중이 아니며 다른 건 번호가 보이지 않으면 받아들인다
        // (번호가 없다는 것만으로는 실패시키지 않는다. 다른 건 번호가 보일 때만 거절)
        if (Date.now() - candSince >= 1500 && !isLoading(cand, candSig, state) && !(state.tokHit && foreignTok(candSig, tok))) {
          state.tokMiss = (state.tokMiss || 0) + 1;
          if (!state.tokHit && state.tokMiss >= 2) state.noTok = true;
          modal = cand; break;
        }
        continue;
      }
      modal = m; break;
    }
    if (!modal) {
      const m = findModal(doc, cfg);
      return { error: !m ? '상세 창이 열리지 않음(시간 초과)' : cand ? '상세 창에 이 건의 번호가 나오지 않음(시간 초과)' : '상세 창 내용이 이전 건과 같음(내용이 바뀌지 않음)' };
    }
    // 내용이 다 채워질 때까지 대기: 0.7초 동안 변화 없음 + 내부 iframe 로드 완료 + 로딩 표시 없음
    // 열리는 데 오래 걸린 창일수록 더 오래 지켜본다(0.7~2초). 처음 3건은 2.5초씩 지켜보며
    // 잠잠하다가 다시 바뀌는 간격(본문 뒤 코멘트가 늦게 붙는 사이트 등)을 재서, 그만큼 이후 건도 기다린다(최대 5초)
    const openMs = Date.now() - t0;
    const probing = (state.probed || 0) < 2;
    const need = probing ? 2000 : Math.min(2000, Math.max(700, state.stableNeed || 0, openMs * 0.3));
    const wrongNow = (sig) => tok && !state.noTok && (tokOk ? !hasTok(modal, sig, tok) : state.tokHit && foreignTok(sig, tok));
    let last = modalSig(modal), stableSince = Date.now(), ready = false;
    const deadline = Date.now() + Math.max(3000, timeoutMs);
    while (Date.now() < deadline) {
      await sleep(150);
      if (state.stopped) return stopRes(doc, cfg);
      if (!modal.isConnected || !isVisible(modal)) {
        const m = findModal(doc, cfg);
        if (!m) return { error: '상세 창이 저절로 닫힘' };
        modal = m;
      }
      const cur = modalSig(modal);
      if (cur !== last) {
        // 글자 수가 거의 같은 변화(시계·"3초 전" 같은 표시)는 내용이 채워지는 것으로 보지 않는다
        if (Math.abs(cur.length - last.length) <= 12) { last = cur; continue; }
        // 로딩 표시가 아닌 내용이 잠잠하다가(0.6초 이상) 다시 늘었으면 그 간격을 기억한다(최대 2초)
        const gap = Date.now() - stableSince;
        if (gap >= 600 && !isLoading(modal, last, state)) state.stableNeed = Math.min(2000, Math.max(state.stableNeed || 0, gap + 500));
        last = cur; stableSince = Date.now(); continue;
      }
      // 기다리는 사이 이전 건의 늦은 응답이 창을 덮어써 이 건의 번호가 사라졌으면 복사하지 않는다
      if (wrongNow(cur)) { stableSince = Date.now(); continue; }
      note('내용 확인 중');
      if (!isLoading(modal, cur, state) && framesReady(modal) && Date.now() - stableSince >= need) { ready = true; break; }
    }
    // 끝까지 로딩 표시가 남아 있으면 한 번 더(더 길게) 시도한다. 마지막 시도에서는 보이는 대로 복사한다.
    // (글자가 계속 바뀌기만 하는 창 — 경과 시간 표시 등 — 은 예전처럼 그대로 복사)
    if (wrongNow(last)) return { error: '상세 창이 다른 건 내용으로 바뀜(이전 건의 늦은 응답)' };
    const loadingText = last.length < 300 && LOADING_TEXT.test(textOf(modal));
    if (!ready && !lastTry && (loadingText || !framesReady(modal))) return { error: '상세 내용을 다 불러오지 못함(시간 초과)' };
    // 마지막 시도 끝까지 "로딩 표시"만 남아 있었으면 늘 떠 있는 요소로 보고 이후 그 판정은 끈다
    if (!ready && !loadingText && spinVisible(modal)) state.noSpin = true;
    if (ready) state.probed = (state.probed || 0) + 1;
    const took = stableSince - t0; // 마지막으로 내용이 바뀐 때까지(지켜본 시간 제외)
    const tWait = Date.now() - t0 - openMs;
    note('복사 중');
    const node = cloneForView(modal);
    const sig = modalSig(modal);
    const tc = Date.now();
    await closeModal(doc, cfg, modal, state);
    const st = state.stats = state.stats || { n: 0, open: 0, wait: 0, close: 0 };
    st.n++; st.open += openMs; st.wait += tWait; st.close += Date.now() - tc;
    return { node, sig, took };
  }

  // ───────────────────────── 다음 페이지 ─────────────────────────
  function analyzeNext(a) {
    if (!a) return null;
    const pager = a.closest('ul,ol,nav,div,p,td,span.paging,.paging,.pagination') || a.parentElement;
    const info = { text: textOf(a).slice(0, 10), pagerSel: pager ? cssPath(pager, true) : '' };
    const href = a.getAttribute && a.getAttribute('href');
    if (href && !/^\s*(javascript:|#)/i.test(href)) {
      try {
        const nu = new URL(href, location.href), cu = new URL(location.href);
        for (const [k, v] of nu.searchParams) {
          const nv = parseInt(v, 10);
          if (isNaN(nv) || String(nv) !== v.trim()) continue;
          const cvRaw = cu.searchParams.get(k);
          if (cvRaw === v) continue;
          const cv = cvRaw != null ? parseInt(cvRaw, 10) : null;
          if (cvRaw != null && isNaN(cv)) continue;
          let first, delta;
          if (cv != null) { delta = nv - cv; first = delta === 1 ? 1 : 0; }
          else { first = nv === 2 ? 1 : 0; delta = nv - first; }
          if (delta > 0) return Object.assign(info, { mode: 'url', param: k, delta, first });
        }
      } catch (e) { /* 무시 */ }
    }
    return Object.assign(info, { mode: 'click' });
  }
  function urlPageValue(url, nx) {
    const u = new URL(url);
    const raw = u.searchParams.get(nx.param);
    const v = raw != null ? parseInt(raw, 10) : NaN;
    return isNaN(v) ? nx.first : v;
  }
  function buildNextUrl(url, nx) {
    const u = new URL(url);
    u.searchParams.set(nx.param, String(urlPageValue(url, nx) + nx.delta));
    return u.href;
  }
  function currentPageNumByPager(doc, nx) {
    const pager = (nx && q(doc, nx.pagerSel)) || doc;
    const els = [...pager.querySelectorAll('strong,b,em,span,li,a')].filter((e) => /^\d+$/.test(textOf(e)));
    const act = els.find((e) => e.tagName !== 'A' && !e.querySelector('a')) ||
      els.find((e) => /(on|active|current|cur|sel)/i.test(e.className || ''));
    return act ? parseInt(textOf(act), 10) : 1;
  }
  function findPagerLink(doc, nx, num) {
    const pager = (nx && q(doc, nx.pagerSel)) || doc;
    const links = [...pager.querySelectorAll('a,button,[onclick]')];
    return links.find((e) => textOf(e) === String(num)) ||
      links.find((e) => /^(다음|next|>|›)$/i.test(textOf(e) || e.title || e.getAttribute('alt') || '')) ||
      links.find((e) => { const img = e.querySelector('img'); return img && /(다음|next)/i.test(img.alt || img.src || ''); }) || null;
  }

  // ───────────────────────── 학습 ─────────────────────────
  // ───────────────────────── F12 붙여넣기로 요소 찾기 ─────────────────────────
  // 개발자도구에서 복사한 outerHTML / CSS 선택자 / XPath / JS 경로를 받아 현재 문서의 요소를 찾는다.
  function parseSnippet(text) {
    text = String(text || '').trim();
    if (!text) return null;
    if (text[0] === '<') {
      const t = document.createElement('template');
      t.innerHTML = text;
      const el = t.content.firstElementChild;
      return el ? { kind: 'html', el, raw: text } : null;
    }
    const m = text.match(/^document\.querySelector(?:All)?\(\s*(['"`])([\s\S]+)\1\s*\)/);
    if (m) return { kind: 'css', sel: m[2] };
    if (text[0] === '/' || text.startsWith('(/')) return { kind: 'xpath', xp: text };
    return { kind: 'css', sel: text };
  }
  function normText(t) { return String(t || '').replace(/\s+/g, ' ').trim(); }
  function findBySnippet(doc, sn) {
    if (sn.kind === 'css') {
      const list = qa(doc, sn.sel).filter((e) => !isOurs(e));
      const el = list.find(isVisible) || list[0];
      return el ? { el, score: 100 } : null;
    }
    if (sn.kind === 'xpath') {
      try {
        const n = doc.evaluate(sn.xp, doc, null, XPathResult.FIRST_ORDERED_NODE_TYPE, null).singleNodeValue;
        return n && n.nodeType === 1 && !isOurs(n) ? { el: n, score: 100 } : null;
      } catch (e) { return null; }
    }
    const S = sn.el;
    const tag = S.tagName;
    if (S.id) {
      const byId = doc.getElementById(S.id);
      if (byId && byId.tagName === tag && !isOurs(byId)) return { el: byId, score: 100 };
    }
    const sCls = [...S.classList].filter((c) => !STATE_CLASS.test(c));
    const attrs = [...S.attributes].filter((x) => !/^(id|class|style)$/i.test(x.name));
    const sText = normText(S.textContent);
    const sKids = S.children.length;
    let cands = [...doc.getElementsByTagName(tag)].filter((c) => !isOurs(c));
    if (sCls.length) {
      const f = cands.filter((c) => sCls.some((x) => c.classList.contains(x)));
      if (f.length) cands = f;
    }
    let best = null, bestScore = -1;
    for (const c of cands) {
      let sc = 0, max = 0;
      if (sCls.length) {
        max += 25;
        const cc = [...c.classList];
        const inter = sCls.filter((x) => cc.includes(x)).length;
        sc += 25 * inter / Math.max(sCls.length, cc.filter((x) => !STATE_CLASS.test(x)).length || 1);
      }
      for (const at of attrs) { max += 10; if (c.getAttribute(at.name) === at.value) sc += 10; }
      if (sText) {
        max += 45;
        const ct = normText(c.textContent);
        if (ct === sText) sc += 45;
        else if (ct && sText.length >= 4 && (ct.includes(sText) || sText.includes(ct))) sc += 25 * Math.min(ct.length, sText.length) / Math.max(ct.length, sText.length);
      }
      max += 10;
      if (c.children.length === sKids) sc += 10;
      let score = max ? sc / max * 100 : 0;
      if (isVisible(c)) score += 3;
      if (score > bestScore) { bestScore = score; best = c; }
    }
    return best && bestScore >= 55 ? { el: best, score: Math.round(Math.min(100, bestScore)) } : null;
  }
  function descEl(el) {
    const cls = typeof el.className === 'string' && el.className.trim() ? '.' + el.className.trim().split(/\s+/).slice(0, 3).join('.') : '';
    return el.tagName.toLowerCase() + (el.id ? '#' + el.id : '') + cls + ' "' + textOf(el).slice(0, 30) + '"';
  }

  // ───────────────────────── 학습 ─────────────────────────
  const MSG = {
    click: {
      row: '1/4 단계: 목록에서 첫 번째 인시던트를 평소처럼 클릭하세요.',
      modal: '2/4 단계: 열린 상세 창 안에 마우스를 올리세요. 파란 테두리가 상세 창 전체(본문+코멘트)를 감싸면 클릭하세요. 키보드 ↑ 더 넓게 / ↓ 더 좁게',
      close: '3/4 단계: 상세 창의 닫기 버튼(X 또는 닫기)을 클릭하세요. Esc 키로만 닫히면 패널의 [Esc로 닫힘]을 누르세요.',
      next: '4/4 단계: 목록 아래 페이지 번호 "2"를 클릭하세요(실제로 이동하지 않습니다). 다음 페이지가 없으면 [건너뛰기].',
    },
    paste: {
      row: '1/4 단계 (HTML 붙여넣기): F12 → 요소 선택(Ctrl+Shift+C) → 첫 번째 인시던트 제목 클릭 → Elements 에서 선택된 줄 우클릭 → Copy → Copy outerHTML → 아래 칸에 붙여넣기. 확장이 그 요소를 찾아 대신 클릭합니다.',
      modal: '2/4 단계 (HTML 붙여넣기): 상세 창이 열렸습니다. Elements 에서 상세 창 전체(본문+코멘트를 감싸는 바깥 요소)를 Copy outerHTML 해서 붙여넣으세요. (마우스로 지정해도 됩니다)',
      close: '3/4 단계 (HTML 붙여넣기): 상세 창의 닫기 버튼 요소를 Copy outerHTML 해서 붙여넣으세요. 확장이 대신 눌러 창을 닫습니다. Esc 로만 닫히면 [Esc로 닫힘].',
      next: '4/4 단계 (HTML 붙여넣기): 목록 아래 페이지 번호 "2" 요소를 Copy outerHTML 해서 붙여넣으세요. 페이지는 이동하지 않습니다. 다음 페이지가 없으면 [건너뛰기].',
    },
  };

  const learn = {
    active: false, step: null, tmp: null, hl: null, cands: null, idx: 0, lastTarget: null, mode: 'click',
    msg(step) { return (MSG[this.mode] || MSG.click)[step]; },
    start(mode) {
      this.stop();
      this.active = true;
      this.mode = mode === 'paste' ? 'paste' : 'click';
      this.step = 'row';
      this.tmp = {};
      this.onClick = (e) => this.click(e);
      this.onMove = (e) => this.move(e);
      this.onKey = (e) => this.key(e);
      this.onDbl = (e) => { if (this.tmp && this.tmp.rowEl && this.tmp.rowEl.contains(e.target)) this.tmp.row.dbl = true; };
      // window 캡처 단계: 페이지가 document 에서 이벤트를 막아도 먼저 받는다
      window.addEventListener('click', this.onClick, true);
      window.addEventListener('mousemove', this.onMove, true);
      window.addEventListener('keydown', this.onKey, true);
      window.addEventListener('dblclick', this.onDbl, true);
      if (IS_TOP) status(this.msg('row'));
    },
    stop() {
      if (!this.active) return;
      this.active = false;
      window.removeEventListener('click', this.onClick, true);
      window.removeEventListener('mousemove', this.onMove, true);
      window.removeEventListener('keydown', this.onKey, true);
      window.removeEventListener('dblclick', this.onDbl, true);
      this.hideHl();
    },
    hideHl() { if (this.hl) { this.hl.remove(); this.hl = null; } },
    showHl(el) {
      if (!this.hl) {
        this.hl = document.createElement('div');
        this.hl.setAttribute('data-isv-ui', '1');
        this.hl.style.cssText = 'position:fixed;pointer-events:none;z-index:2147483647;border:3px solid #2563eb;background:rgba(37,99,235,.08);box-sizing:border-box;';
        document.documentElement.appendChild(this.hl);
      }
      const r = el.getBoundingClientRect();
      Object.assign(this.hl.style, { left: r.left + 'px', top: r.top + 'px', width: r.width + 'px', height: r.height + 'px' });
    },
    // 붙여넣기로 찾은 요소를 잠깐 표시
    flash(el) {
      try { el.scrollIntoView({ block: 'center' }); } catch (e) { /* 무시 */ }
      this.showHl(el);
      clearTimeout(this.flashT);
      this.flashT = setTimeout(() => { if (this.step !== 'modal') this.hideHl(); }, 1500);
    },
    move(e) {
      if (this.step !== 'modal' || isOurs(e.target)) return;
      if (e.target === this.lastTarget) return;
      this.lastTarget = e.target;
      this.cands = modalCandidates(e.target);
      if (!this.cands.length) return;
      this.idx = pickDefaultIndex(this.cands);
      this.showHl(this.cands[this.idx]);
    },
    key(e) {
      if (!e.isTrusted || this.step !== 'modal' || !this.cands || isOurs(e.target)) return;
      if (e.key === 'ArrowUp') this.idx = Math.min(this.cands.length - 1, this.idx + 1);
      else if (e.key === 'ArrowDown') this.idx = Math.max(0, this.idx - 1);
      else return;
      e.preventDefault(); e.stopPropagation();
      this.showHl(this.cands[this.idx]);
    },
    click(e) {
      if (!e.isTrusted || isOurs(e.target) || !(e.target instanceof Element)) return;
      const t = e.target;
      if (this.step === 'row') { this.doRow(t, e, false); return; }
      if (this.step === 'modal') {
        e.preventDefault(); e.stopPropagation(); e.stopImmediatePropagation();
        const cands = this.cands && this.cands.length ? this.cands : modalCandidates(t);
        this.doModal(cands[this.cands ? this.idx : pickDefaultIndex(cands)]);
        return;
      }
      if (this.step === 'close') { this.doClose(t.closest('a,button,input,[onclick],[role=button]') || t, false); return; }
      if (this.step === 'next') {
        e.preventDefault(); e.stopPropagation(); e.stopImmediatePropagation();
        this.doNext(t.closest('a,button,[onclick],input') || t);
      }
    },
    // ── 각 단계 처리(클릭·붙여넣기 공용). byPaste=true 면 확장이 대신 클릭한다.
    doRow(t, e, byPaste) {
      const r = analyzeRow(t);
      if (!r) {
        status(t.tagName === 'CANVAS'
          ? '목록이 그림(canvas)으로 그려져 있어 행을 읽을 수 없습니다. 아래 구조 내용을 알려 주세요.'
          : '목록의 행을 찾지 못했습니다. 다른 칸(번호·제목 글자)을 지정해 보세요. 계속 실패하면 아래 구조 내용을 알려 주세요.');
        broadcast({ cmd: 'diag-result', text: describeChain(t, e) });
        return false;
      }
      broadcast({ cmd: 'learn-claimed' });
      this.tmp.row = r.info;
      this.tmp.row.dbl = false;
      this.tmp.rowEl = r.el;
      this.step = 'wait';
      if (byPaste) {
        this.flash(t);
        const tgt = t.matches('a,button,[onclick],[role=button]') ? t : (t.querySelector('a[href],a[onclick],button,[onclick],[role=button]') || t);
        setTimeout(() => fire(tgt), 300);
      }
      setTimeout(() => { this.step = 'modal'; status(this.msg('modal')); }, byPaste ? 1200 : 700);
      return true;
    },
    doModal(el) {
      this.tmp.modalEl = el;
      this.tmp.modal = { sel: cssPath(el, false), selNth: cssPath(el, true), sample: textOf(el).slice(0, 80) };
      this.hideHl();
      this.step = 'close';
      status(this.msg('close'));
    },
    doClose(b, byPaste) {
      const m = this.tmp.modalEl;
      this.tmp.close = {
        type: 'el',
        rel: m && m.contains(b) ? relPath(m, b) : null,
        sel: cssPath(b, false),
        text: (textOf(b) || b.title || b.getAttribute('alt') || b.value || '').slice(0, 20),
      };
      if (byPaste) { this.flash(b); setTimeout(() => fire(b), 300); }
      this.toNext();
    },
    doNext(a) {
      this.tmp.next = analyzeNext(a);
      this.finish();
    },
    // 패널에 붙여넣은 HTML/선택자로 현재 단계를 진행
    paste(text) {
      if (!this.active || this.step === 'wait') return;
      if (this.step !== 'row' && !(this.tmp && this.tmp.row)) return; // 행을 지정한 프레임만
      const sn = parseSnippet(text);
      if (!sn) return;
      const hit = findBySnippet(document, sn);
      if (!hit) return; // 다른 프레임이 찾을 수 있음 → 못 찾으면 패널이 안내
      broadcast({ cmd: 'paste-ok', text: '찾았습니다: ' + descEl(hit.el) + ' (일치도 ' + hit.score + '%)' });
      const el = hit.el;
      if (this.step === 'row') this.doRow(el, null, true);
      else if (this.step === 'modal') { this.flash(el); this.doModal(el); }
      else if (this.step === 'close') this.doClose(el, true);
      else if (this.step === 'next') { this.flash(el); this.doNext(el.closest('a,button,[onclick],input') || el); }
    },
    toNext() {
      this.step = 'wait';
      setTimeout(() => { this.step = 'next'; status(this.msg('next')); }, 600);
    },
    action(a) {
      if (a === 'cancel') { this.stop(); status('학습을 취소했습니다.'); broadcast({ cmd: 'learn-done' }); return; }
      if (!this.tmp || !this.tmp.row) return; // 행을 클릭한 프레임만 처리
      if (this.step === 'close' && a === 'esc') { this.tmp.close = { type: 'esc' }; pressEsc(document); this.toNext(); return; }
      if (this.step === 'close' && a === 'skip') {
        this.tmp.close = { type: 'auto' };
        const m = this.tmp.modalEl;
        const b = m && findCloseLike(m);
        if (b) fire(b); else pressEsc(document);
        this.toNext();
        return;
      }
      if (this.step === 'next' && a === 'skip') { this.tmp.next = null; this.finish(); }
    },
    async finish() {
      const cfg = {
        v: 1,
        path: location.pathname,
        learnedAt: new Date().toISOString(),
        learnMode: this.mode,
        row: this.tmp.row,
        modal: this.tmp.modal,
        close: this.tmp.close || { type: 'auto' },
        next: this.tmp.next || null,
      };
      this.stop();
      const s = await loadStore();
      s.paths[location.pathname] = cfg;
      await saveStore(s);
      const n = findRows(document, cfg).length;
      status('학습 완료! 이 페이지에서 인시던트 ' + n + '건을 찾았습니다. [이어보기 시작]을 누르세요.');
      broadcast({ cmd: 'learn-done' });
    },
  };

  // ───────────────────────── 설정 찾기·진단 ─────────────────────────
  async function findCfg() {
    const s = await loadStore();
    const own = s.paths[location.pathname];
    if (own && findRows(document, own).length) return own;
    for (const [p, cfg] of Object.entries(s.paths)) {
      if (p !== location.pathname && findRows(document, cfg).length) return cfg;
    }
    return null;
  }

  async function runDiag() {
    const s = await loadStore();
    const entries = Object.entries(s.paths);
    const head = '■ 프레임: ' + location.href + (IS_TOP ? ' (최상위)' : ' (하위 프레임)');
    if (!entries.length) {
      if (IS_TOP) broadcast({ cmd: 'diag-result', text: head + '\n  학습된 설정 없음' });
      return;
    }
    const L = [head, '  건당 최대 대기: ' + ((Number(s.opts.timeoutSec) || 6)) + '초',
      '  본 건 기록: ' + Object.keys(await loadSeen()).length + '건 / 본 건 건너뛰기: ' + (s.opts.skipSeen === true ? '켬' : '끔')];
    for (const [p, cfg] of entries) {
      L.push('', '● 학습 경로: ' + p + (p === location.pathname ? ' (현재 페이지)' : '') + '  학습 시각: ' + cfg.learnedAt);
      const rows = findRows(document, cfg);
      L.push('  [목록] 컨테이너: ' + cfg.row.containerSel);
      L.push('         행 태그: ' + cfg.row.rowTag + ' / 클릭 대상 경로: ' + (cfg.row.targetPath.map((x) => x.tag.toLowerCase() + '[' + x.i + ']').join(' > ') || '(행 자체)') + (cfg.row.dbl ? ' / 더블클릭' : ''));
      L.push('         현재 찾은 행: ' + rows.length + '건');
      rows.slice(0, 3).forEach((r, i) => L.push('           ' + (i + 1) + '. [번호 ' + (incNo(textOf(r)) || '찾지 못함') + '] ' + textOf(r).slice(0, 70)));
      L.push('  [상세 창] 선택자: ' + cfg.modal.sel);
      L.push('            순번 선택자: ' + cfg.modal.selNth);
      const m = findModal(document, cfg);
      L.push('            지금 열려 있음: ' + (m ? '예 (' + modalSig(m).slice(0, 50) + '…)' : '아니오'));
      L.push('            상세 창 안 iframe: ' + (m ? m.querySelectorAll('iframe').length + '개' : '-'));
      if (m) {
        const ra = Math.max(1, area(m));
        const sc = [...m.querySelectorAll('*')].map((x) => [x, scrollMode(x, ra)]).filter(([, md]) => md).slice(0, 10);
        L.push('            스크롤 영역: ' + (sc.length ? '' : '없음'));
        sc.forEach(([x, md]) => L.push('              ' + x.tagName.toLowerCase() + (x.id ? '#' + x.id : '') + (typeof x.className === 'string' && x.className.trim() ? '.' + x.className.trim().replace(/\s+/g, '.') : '') +
          ' ' + Math.round(x.getBoundingClientRect().width) + 'x' + x.clientHeight + ' (내용 ' + x.scrollHeight + ') → ' + (md === 'keep' ? '스크롤 유지' : '펼침')));
      }
      const c = cfg.close || {};
      L.push('  [닫기] 방식: ' + (c.type === 'el' ? '버튼 클릭 "' + (c.text || '') + '" (' + (c.rel ? '창 기준 경로' : c.sel) + ')' : c.type === 'esc' ? 'Esc 키' : '자동 추측'));
      const nx = cfg.next;
      if (!nx) L.push('  [다음 페이지] 없음(학습에서 건너뜀)');
      else if (nx.mode === 'url') L.push('  [다음 페이지] 주소 방식: 파라미터 ' + nx.param + ' +' + nx.delta + ' → ' + buildNextUrl(location.href, nx));
      else L.push('  [다음 페이지] 클릭 방식: 페이지 영역 ' + nx.pagerSel + ' / 현재 ' + currentPageNumByPager(document, nx) + '쪽');
    }
    if (viewer.errors.length) {
      L.push('', '● 최근 실패');
      viewer.errors.slice(-15).forEach((x) => L.push('  ' + x));
    }
    L.push('', '● 설정 원문(JSON)', JSON.stringify(s.paths, null, 1));
    broadcast({ cmd: 'diag-result', text: L.join('\n') });
  }

  // 원본 문서의 스타일시트(link/style) 복사본. 문서별로 한 번 만들어 재사용.
  const styleCache = new WeakMap();
  function styleFragment(doc) {
    let tpl = styleCache.get(doc);
    if (!tpl) {
      tpl = document.createDocumentFragment();
      for (const el of doc.querySelectorAll('link[rel~="stylesheet"], style')) {
        if (el.id === 'isv-style' || isOurs(el)) continue;
        const c = document.importNode(el, true);
        if (el.tagName === 'LINK' && el.href) c.setAttribute('href', el.href);
        tpl.appendChild(c);
      }
      const base = document.createElement('style');
      base.textContent = ':host{display:block}::highlight(isv-hit){background-color:#fde047;color:inherit}::highlight(isv-cur){background-color:#f97316;color:#fff}';
      tpl.appendChild(base);
      styleCache.set(doc, tpl);
    }
    return tpl.cloneNode(true);
  }

  // ───────────────────────── 뷰어 ─────────────────────────
  const VIEW_CSS = `
  dialog#isv-viewer{position:fixed!important;inset:0!important;width:100vw!important;height:100vh!important;max-width:none!important;max-height:none!important;margin:0!important;padding:0!important;border:0!important;background:#eef0f3!important;color:#111;overflow:hidden!important;display:flex!important;font-family:"Malgun Gothic","맑은 고딕",sans-serif}
  dialog#isv-viewer::backdrop{background:rgba(0,0,0,.4)}
  #isv-viewer .isv-toc{width:270px;flex:0 0 270px;overflow:auto;background:#fff;border-right:1px solid #d5d9e0;font-size:13px}
  #isv-viewer .isv-toc-h{position:sticky;top:0;background:#1f2937;color:#fff;padding:10px 12px;font-weight:bold}
  #isv-viewer .isv-toc a{display:block;padding:6px 12px;color:#1f2937;text-decoration:none;border-bottom:1px solid #f0f1f3;cursor:pointer;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
  #isv-viewer .isv-toc a:hover{background:#eef4ff}
  #isv-viewer .isv-toc a.isv-cur{background:#dbeafe;font-weight:bold}
  #isv-viewer .isv-toc a.isv-err{color:#b91c1c}
  #isv-viewer .isv-toc .isv-pg{display:block;padding:4px 12px;background:#f3f4f6;color:#6b7280;font-size:12px}
  #isv-viewer .isv-main{flex:1;overflow:auto;position:relative}
  #isv-viewer .isv-top{position:sticky;top:0;z-index:5;display:flex;gap:8px;align-items:center;background:#fff;border-bottom:1px solid #d5d9e0;padding:8px 14px;font-size:13px}
  #isv-viewer .isv-top b{font-size:15px}
  #isv-viewer .isv-top .isv-prog{color:#374151;flex:1}
  #isv-viewer .isv-btn{border:1px solid #9ca3af;background:#fff;border-radius:4px;padding:4px 10px;cursor:pointer;font-size:13px;color:#111}
  #isv-viewer .isv-btn:hover{background:#f3f4f6}
  #isv-viewer .isv-list{padding:16px 20px 0}
  #isv-viewer .isv-item{margin:0 auto 22px;max-width:100%;content-visibility:auto;contain-intrinsic-size:auto 700px}
  #isv-viewer .isv-head{display:flex;gap:8px;align-items:center;background:#1f2937;color:#fff;padding:7px 12px;border-radius:6px 6px 0 0;font-size:13px}
  #isv-viewer .isv-upd{margin-left:auto;background:#16a34a;color:#fff;border-radius:10px;padding:1px 8px;font-size:12px;white-space:nowrap}
  #isv-viewer .isv-rfw{display:flex;gap:4px;align-items:center;font-size:12px;color:#374151;white-space:nowrap}
  #isv-viewer .isv-no{background:#2563eb;border-radius:10px;padding:1px 8px;font-weight:bold}
  #isv-viewer .isv-head .isv-t{white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
  #isv-viewer .isv-body{background:#fff;border:1px solid #d5d9e0;border-top:0;padding:10px;overflow:auto;position:relative;transform:translateZ(0)}
  #isv-viewer .isv-body.isv-errbody{color:#b91c1c;font-size:13px}
  ::highlight(isv-hit){background-color:#fde047;color:inherit}::highlight(isv-cur){background-color:#f97316;color:#fff}
  #isv-viewer .isv-top{flex-wrap:wrap}
  #isv-viewer .isv-srch{display:flex;gap:6px;align-items:center;width:100%}
  #isv-viewer .isv-q{width:340px;padding:5px 8px;border:2px solid #2563eb;border-radius:4px;font:inherit}
  #isv-viewer .isv-hits{color:#374151;white-space:nowrap}
  #isv-viewer .isv-srch label{display:flex;gap:4px;align-items:center;cursor:pointer}
  #isv-viewer .isv-bd{background:#f59e0b;color:#fff;border-radius:8px;padding:0 6px;margin-right:5px;font-size:11px}
  #isv-viewer .isv-sent{padding:18px;text-align:center;color:#6b7280;font-size:13px;min-height:60px}
  #isv-viewer .isv-item.isv-match{box-shadow:0 0 0 3px #f59e0b;border-radius:6px}
  #isv-viewer .isv-item.isv-match .isv-head{background:#92400e}
  #isv-viewer .isv-toc a.isv-match{background:#fef3c7}
  #isv-viewer .isv-toc a.isv-match.isv-cur{background:#fde68a}
  #isv-viewer .isv-flt{display:none;width:100%;gap:8px;align-items:flex-start}
  #isv-viewer .isv-flt.on{display:flex}
  #isv-viewer .isv-flt textarea{width:340px;height:90px;font:12px Consolas,monospace;padding:4px;border:2px solid #059669;border-radius:4px;box-sizing:border-box}
  #isv-viewer .isv-flt .isv-fc{display:flex;flex-direction:column;gap:6px}
  #isv-viewer .isv-fst{color:#065f46;font-size:12px;line-height:1.5;white-space:pre-wrap}
  #isv-viewer .isv-fbtn.on{background:#059669;color:#fff;border-color:#059669}
  #isv-viewer .isv-fo{background:#059669;border-radius:10px;padding:1px 8px;font-weight:bold}
  #isv-viewer .isv-item.isv-dup .isv-head{background:#b91c1c}
  #isv-viewer .isv-item.isv-miss .isv-head{background:#6b7280}
  #isv-viewer .isv-item.isv-dup .isv-body,#isv-viewer .isv-item.isv-miss .isv-body{font-size:13px;color:#374151}
  #isv-viewer .isv-toc a.isv-dupa{color:#b91c1c}
  #isv-viewer .isv-toc a.isv-missa{color:#9ca3af}
  `;

  const viewer = {
    open: false, errors: [], state: null,
    async tryStart() {
      if (this.open) return;
      const cfg = await findCfg();
      if (!cfg) {
        if (IS_TOP) {
          this.waitStarted = true;
          setTimeout(() => {
            if (!this.waitStarted) return;
            status('이 페이지에서 학습한 목록을 찾지 못했습니다. 검색 결과 화면에서 [학습]을 먼저 하세요.');
            panel.closePreWin(); // 미리 열어 둔 빈 뷰어 창 닫기
          }, 1500);
        }
        return;
      }
      broadcast({ cmd: 'view-started' });
      this.start(cfg);
    },
    build() {
      const w = this.useWin ? openViewerWin() : null;
      this.vw = w || window;
      const vd = this.vd = this.vw.document;
      timerWin = this.vw;
      if (!vd.getElementById('isv-style')) {
        const st = vd.createElement('style');
        st.id = 'isv-style';
        st.textContent = VIEW_CSS;
        (vd.head || vd.documentElement).appendChild(st);
      }
      const d = vd.createElement('dialog');
      d.id = 'isv-viewer';
      d.setAttribute('data-isv-ui', '1');
      d.innerHTML = '<div class="isv-toc"><div class="isv-toc-h">목차 <span class="isv-cnt">0</span>건<span class="isv-fh"></span></div><div class="isv-toc-list"></div><div class="isv-toc-list isv-ftoc" style="display:none"></div></div>' +
        '<div class="isv-main"><div class="isv-top"><b>인시던트 이어보기 <small style="font-weight:normal;opacity:.6">v' + VERSION + '</small></b><span class="isv-prog"></span>' +
        '<button class="isv-btn isv-prev" title="이전 건 (k)">▲ 이전</button><button class="isv-btn isv-next" title="다음 건 (j)">▼ 다음</button>' +
        '<button class="isv-btn isv-pause" title="불러오기 일시정지/계속 (s)">일시정지</button>' +
        '<span class="isv-rfw">자동 새로고침 <select class="isv-rf"><option value="0">끔</option><option value="1">1분</option><option value="3">3분</option><option value="5">5분</option><option value="10">10분</option><option value="30">30분</option></select>' +
        '<button class="isv-btn isv-rnow" title="불러온 건을 지금 다시 열어 최신 내용으로 바꿈">지금 새로고침</button></span>' +
        '<button class="isv-btn isv-stop">불러오기 중지</button><button class="isv-btn isv-csv" title="불러온·실패·건너뛴 목록을 CSV 파일로 저장">CSV 저장</button><button class="isv-btn isv-close">닫기 (Esc)</button>' +
        '<div class="isv-srch"><input class="isv-q" type="search" placeholder="불러온 전체 인시던트에서 검색 (Ctrl+F)">' +
        '<button class="isv-btn isv-hp" title="이전 결과 (Shift+Enter)">◀</button><button class="isv-btn isv-hn" title="다음 결과 (Enter)">▶</button>' +
        '<span class="isv-hits"></span><label><input type="checkbox" class="isv-only"> 일치하는 건만 보기</label>' +
        '<button class="isv-btn isv-fbtn" title="엑셀에서 복사한 인시던트 목록으로 거르기">목록 필터</button></div>' +
        '<div class="isv-flt"><textarea class="isv-fin" placeholder="엑셀에서 인시던트 번호(또는 제목) 열을 복사해 붙여넣기(Ctrl+V). 한 줄에 한 건."></textarea>' +
        '<div class="isv-fc"><div><button class="isv-btn isv-fapply">필터 적용</button> <button class="isv-btn isv-fclear">필터 해제</button></div><div class="isv-fst"></div></div></div></div>' +
        '<div class="isv-list"></div><div class="isv-list isv-flist" style="display:none"></div><div class="isv-sent"></div></div>';
      // body 밖(html 끝)에 붙인다: 페이지 스크립트가 getElementById 로 우리 복사본을 잡지 않게
      vd.documentElement.appendChild(d);
      clearInterval(this.winPoll);
      if (w) {
        // 뷰어 창을 사용자가 닫으면 불러오기도 멈춘다
        this.winPoll = setInterval(() => { if (w.closed) this.close(); }, 1000);
        try { w.focus(); } catch (e) { /* 무시 */ }
      }
      this.d = d;
      this.toc = this.tocAll = d.querySelector('.isv-toc-list');
      this.list = this.listAll = d.querySelector('.isv-list');
      this.tocF = d.querySelector('.isv-ftoc');
      this.listF = d.querySelector('.isv-flist');
      this.filter = null;
      if (document.body) {
        const bs = getComputedStyle(document.body);
        for (const k of ['font-family', 'font-size', 'color', 'line-height', 'letter-spacing']) {
          this.listAll.style.setProperty(k, bs.getPropertyValue(k));
          this.listF.style.setProperty(k, bs.getPropertyValue(k));
        }
      }
      this.main = d.querySelector('.isv-main');
      this.sent = d.querySelector('.isv-sent');
      this.prog = d.querySelector('.isv-prog');
      this.cnt = d.querySelector('.isv-cnt');
      d.querySelector('.isv-close').onclick = () => this.close();
      d.querySelector('.isv-stop').onclick = () => { this.state.stopped = true; if (this.rstate) this.rstate.stopped = true; this.setProg('중지했습니다.'); };
      this.rfSel = d.querySelector('.isv-rf');
      this.rfSel.onchange = () => { this.refreshMin = Number(this.rfSel.value) || 0; this.lastRefreshEnd = Date.now(); setOpts({ refreshMin: this.refreshMin }); this.showNextRefresh(); };
      d.querySelector('.isv-rnow').onclick = () => this.refreshAll(true);
      d.querySelector('.isv-pause').onclick = () => this.togglePause();
      d.querySelector('.isv-csv').onclick = () => this.exportCsv();
      d.querySelector('.isv-prev').onclick = () => this.jump(-1);
      d.querySelector('.isv-next').onclick = () => this.jump(1);
      this.qIn = d.querySelector('.isv-q');
      this.hitsEl = d.querySelector('.isv-hits');
      this.onlyHit = d.querySelector('.isv-only');
      this.hits = []; this.hitIdx = -1; this.lastQ = ''; this.hlWins = new Set();
      this.qIn.addEventListener('input', () => this.scheduleSearch(false));
      this.qIn.addEventListener('keydown', (e) => {
        if (e.key === 'Enter') {
          e.preventDefault();
          if (this.qIn.value.trim() !== this.lastQ) this.runSearch(false);
          else this.stepHit(e.shiftKey ? -1 : 1);
        } else if (e.key === 'Escape' && this.qIn.value) {
          e.preventDefault(); e.stopPropagation();
          this.qIn.value = ''; this.runSearch(false);
        }
      });
      d.querySelector('.isv-hp').onclick = () => this.stepHit(-1);
      d.querySelector('.isv-hn').onclick = () => this.stepHit(1);
      this.onlyHit.onchange = () => this.runSearch(true);
      // 목록 필터(엑셀 붙여넣기)
      this.fBtn = d.querySelector('.isv-fbtn');
      this.fBox = d.querySelector('.isv-flt');
      this.fIn = d.querySelector('.isv-fin');
      this.fSt = d.querySelector('.isv-fst');
      this.fHead = d.querySelector('.isv-fh');
      this.fBtn.onclick = () => { this.fBox.classList.toggle('on'); if (this.fBox.classList.contains('on')) this.fIn.focus(); };
      d.querySelector('.isv-fapply').onclick = () => this.setFilter(this.fIn.value);
      d.querySelector('.isv-fclear').onclick = () => { this.fIn.value = ''; this.clearFilter(); };
      this.fIn.addEventListener('paste', () => setTimeout(() => this.setFilter(this.fIn.value), 0));
      this.fIn.addEventListener('keydown', (e) => {
        if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); this.fBox.classList.remove('on'); }
        else if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) { e.preventDefault(); this.setFilter(this.fIn.value); }
      });
      d.addEventListener('cancel', (e) => { e.preventDefault(); this.close(); });
      d.addEventListener('keydown', (e) => this.onKey(e));
      d.showModal();
      this.main.focus();
      this.onResize = () => { clearTimeout(this.rzT); this.rzT = setTimeout(() => this.fitAll(), 200); };
      this.rzWin = this.vw || window;
      this.rzWin.addEventListener('resize', this.onResize);
      this.io = new this.vw.IntersectionObserver((ents) => {
        for (const en of ents) if (en.isIntersecting) this.markCur(en.target);
      }, { root: this.main, rootMargin: '0px 0px -70% 0px' });
      this.fio = new this.vw.IntersectionObserver((ents) => {
        for (const en of ents) if (en.isIntersecting) this.fit(en.target.querySelector(':scope > .isv-body'));
      }, { root: this.main, rootMargin: '800px 0px 800px 0px' });
      this.sio = new this.vw.IntersectionObserver((ents) => {
        if (ents.some((en) => en.isIntersecting)) this.loadNext();
      }, { root: this.main, rootMargin: '0px 0px 400px 0px' });
    },
    onKey(e) {
      if (!this.open || !e.isTrusted) return;
      if ((e.ctrlKey || e.metaKey) && (e.key === 'f' || e.key === 'F')) { e.preventDefault(); this.qIn.focus(); this.qIn.select(); return; }
      if (/^(INPUT|TEXTAREA|SELECT)$/.test(e.target.tagName || '')) return;
      if (e.key === '/') { e.preventDefault(); this.qIn.focus(); this.qIn.select(); return; }
      if (e.key === 'j' || e.key === 'n') { e.preventDefault(); this.jump(1); }
      else if (e.key === 'k' || e.key === 'p') { e.preventDefault(); this.jump(-1); }
      else if (e.key === 's') { e.preventDefault(); this.togglePause(); }
      else if (e.key === 'Escape' && e.target.ownerDocument !== document) { e.preventDefault(); this.close(); }
    },
    setProg(t) {
      if (this.prog) this.prog.textContent = t;
      if (this.vw && this.vw !== window) { try { this.vd.title = '인시던트 이어보기 (' + (this.count || 0) + '건) ' + t.slice(0, 40); } catch (e) { /* 무시 */ } }
    },
    // 창 너비 맞춤: 늘려도 안쪽 고정 너비 때문에 넘치면 비율로 줄여서 가로 스크롤 없이 보이게 한다
    fit(body) {
      const node = body && body.shadowRoot && body.shadowRoot.querySelector('[data-isv-root]');
      if (!node || !body.isConnected || body.offsetParent === null) return;
      const sec = body.parentElement;
      const cw = body.clientWidth;
      if (sec && sec._fitW === cw) return;
      if (sec) sec._fitW = cw;
      node.style.removeProperty('zoom');
      const avail = cw - 20;
      const need = Math.max(node.scrollWidth, node.getBoundingClientRect().width);
      if (avail > 100 && need > avail + 2) node.style.setProperty('zoom', String(Math.max(0.4, avail / need)), 'important');
    },
    // 창 크기가 바뀌면 전부 "다시 맞춤 필요"로 표시하고, 지금 화면 근처 건만 바로 맞춘다(나머지는 화면에 들어올 때)
    fitAll() {
      if (!this.d) return;
      const m = this.main.getBoundingClientRect();
      for (const sec of this.list.querySelectorAll(':scope > .isv-item')) {
        sec._fitW = 0;
        const r = sec.getBoundingClientRect();
        if (r.bottom > m.top - 1500 && r.top < m.bottom + 1500) this.fit(sec.querySelector('.isv-body'));
      }
    },
    // 일시정지: 건과 건 사이에서만 멈춘다(상세 창이 열린 채로 멈추지 않음)
    togglePause() {
      if (!this.state || this.state.stopped || !this.d) return;
      this.state.paused = !this.state.paused;
      this.d.querySelector('.isv-pause').textContent = this.state.paused ? '계속' : '일시정지';
      if (this.state.paused) this.setProg('일시정지했습니다. [계속] 또는 s 키로 이어서 불러옵니다.  (전체 ' + this.count + '건 표시)');
    },
    // 불러온·실패·건너뛴 목록을 엑셀에서 바로 열리는 CSV(UTF-8 BOM, CRLF)로 저장
    exportCsv() {
      const q = (v) => '"' + String(v == null ? '' : v).replace(/"/g, '""') + '"';
      const lines = [['순번', '인시던트 번호', '쪽', '결과', '실패 이유', '목록 행 글자'].map(q).join(',')];
      this.log.forEach((x, i) => lines.push([i + 1, x.no, x.page, x.status, x.reason, x.title].map(q).join(',')));
      const blob = new Blob(['\ufeff' + lines.join('\r\n') + '\r\n'], { type: 'text/csv;charset=utf-8' });
      const t = new Date(), p2 = (n) => String(n).padStart(2, '0');
      const a = document.createElement('a');
      a.download = 'incident-scroll_' + t.getFullYear() + p2(t.getMonth() + 1) + p2(t.getDate()) + '_' + p2(t.getHours()) + p2(t.getMinutes()) + '.csv';
      a.href = URL.createObjectURL(blob);
      this.d.appendChild(a);
      a.click();
      a.remove();
      setTimeout(() => URL.revokeObjectURL(a.href), 10000);
    },
    topOff() { const t = this.d && this.d.querySelector('.isv-top'); return (t ? t.offsetHeight : 46) + 4; },

    // ─── 통합 검색: 불러온 모든 건(제목줄 + 복사본 + 복사본 안 프레임)의 글자에서 찾는다 ───
    scheduleSearch(keep) {
      clearTimeout(this.sTimer);
      this.sTimer = setTimeout(() => this.runSearch(keep), keep ? 400 : 250);
    },
    // 복사본 안 프레임이 늦게 로드되면 그 건만 다시 찾는다(여러 개면 묶어서)
    searchFrameLater(frame) {
      const sec = frame.getRootNode && frame.getRootNode().host && frame.getRootNode().host.parentElement;
      if (!sec || this.filter) { this.scheduleSearch(true); return; }
      (this.fqSecs = this.fqSecs || new Set()).add(sec);
      clearTimeout(this.fqT);
      this.fqT = setTimeout(() => {
        const secs = this.fqSecs; this.fqSecs = new Set();
        if (!this.lastQ || !this.d) return;
        for (const x of secs) if (x.isConnected) this.searchSec(x);
        this.collectHits(true);
        if (this.hitIdx >= 0) this.markHit();
      }, 300);
    },
    textRoots(sec) {
      const out = [{ root: sec.querySelector('.isv-head'), win: this.vw }];
      const b = sec.querySelector('.isv-body');
      const sr = b && b.shadowRoot;
      if (sr) {
        out.push({ root: sr, win: this.vw });
        for (const f of sr.querySelectorAll('iframe')) {
          try { const fd = f.contentDocument; if (fd && fd.body) out.push({ root: fd.body, win: fd.defaultView, frame: f }); } catch (e) { /* 다른 출처 */ }
        }
      } else if (b) out.push({ root: b, win: this.vw });
      return out;
    },
    clearHl(name) {
      for (const w of this.hlWins) { try { w.CSS.highlights.delete(name); } catch (e) { /* 무시 */ } }
    },
    // 하이라이트에 범위 넣기/빼기(창마다 하나의 Highlight 를 계속 쓴다)
    hlOf(w) {
      let h = null;
      try { h = w.CSS.highlights.get('isv-hit'); if (!h) { h = new w.Highlight(); w.CSS.highlights.set('isv-hit', h); } this.hlWins.add(w); } catch (e) { h = null; }
      return h;
    },
    tocA(sec) {
      if (this.toc === this.tocAll && sec._a) return sec._a;
      return this.toc.querySelector('a[data-n="' + sec.dataset.n + '"]');
    },
    // 한 건 안에서 찾기: 결과는 sec._hits 에 두고 표시(배지·숨김)도 고친다
    searchSec(sec) {
      const needle = this.lastQ.toLowerCase();
      for (const h of sec._hits || []) { const hl = this.hlOf(h.win); if (hl) hl.delete(h.r); }
      const hits = [];
      if (needle) {
        for (const { root, win, frame } of this.textRoots(sec)) {
          if (!root) continue;
          const doc = root.nodeType === 9 ? root : root.ownerDocument;
          const tw = doc.createTreeWalker(root, NodeFilter.SHOW_TEXT, {
            acceptNode: (t) => (t.parentElement && /^(STYLE|SCRIPT|NOSCRIPT)$/.test(t.parentElement.tagName) ? NodeFilter.FILTER_REJECT : NodeFilter.FILTER_ACCEPT),
          });
          const hl = this.hlOf(win);
          let t;
          while ((t = tw.nextNode())) {
            const low = t.data.toLowerCase();
            let i = low.indexOf(needle);
            while (i >= 0) {
              const r = doc.createRange();
              r.setStart(t, i); r.setEnd(t, i + needle.length);
              hits.push({ sec, r, win, frame });
              if (hl) hl.add(r);
              i = low.indexOf(needle, i + needle.length);
            }
          }
        }
      }
      sec._hits = hits;
      const cnt = hits.length;
      sec.classList.toggle('isv-match', cnt > 0);
      const a = this.tocA(sec);
      if (a) {
        a.classList.toggle('isv-match', cnt > 0);
        let bd = a.querySelector('.isv-bd');
        if (!bd && cnt) { bd = document.createElement('b'); bd.className = 'isv-bd'; a.prepend(bd); }
        if (bd) { bd.textContent = cnt || ''; bd.style.display = cnt ? '' : 'none'; }
      }
      const hide = !!needle && this.onlyHit.checked && !cnt;
      sec.style.display = hide ? 'none' : '';
      if (a) a.style.display = hide ? 'none' : '';
    },
    // 건별 결과를 화면 순서대로 모은다(보던 결과 위치는 유지)
    collectHits(keepPos) {
      const cur = this.hits[this.hitIdx];
      this.hits = [];
      let matched = 0;
      for (const sec of this.list.querySelectorAll(':scope > .isv-item')) {
        if (sec._hits && sec._hits.length) { matched++; for (const h of sec._hits) this.hits.push(h); }
      }
      this.matched = matched;
      if (keepPos && cur) { const k = this.hits.indexOf(cur); if (k >= 0) this.hitIdx = k; }
      if (!keepPos || this.hitIdx < 0) this.hitIdx = this.hits.length ? 0 : -1;
      else if (this.hitIdx >= this.hits.length) this.hitIdx = this.hits.length - 1;
      if (keepPos) { if (this.hitIdx >= 0 && !cur) this.markHit(); this.updHits(); }
    },
    runSearch(keepPos) {
      if (!this.d) return;
      this.lastQ = this.qIn.value.trim();
      this.clearHl('isv-hit'); this.clearHl('isv-cur');
      this.hlWins = new Set([this.vw]);
      for (const sec of this.list.querySelectorAll(':scope > .isv-item')) { sec._hits = []; this.searchSec(sec); }
      this.collectHits(keepPos);
      if (this.hitIdx >= 0 && !keepPos) this.showHit();
      else { if (this.hitIdx >= 0) this.markHit(); this.updHits(); }
    },
    updHits() {
      if (!this.lastQ) { this.hitsEl.textContent = ''; return; }
      this.hitsEl.textContent = this.hits.length
        ? (this.hitIdx + 1) + ' / ' + this.hits.length + '개 (일치 ' + this.matched + '건 / 전체 ' + this.count + '건)'
        : '결과 없음 (전체 ' + this.count + '건)';
    },
    stepHit(dir) {
      if (this.qIn.value.trim() !== this.lastQ) { this.runSearch(false); return; }
      if (!this.hits.length) return;
      this.hitIdx = (this.hitIdx + dir + this.hits.length) % this.hits.length;
      this.showHit();
    },
    markHit() {
      const h = this.hits[this.hitIdx];
      this.clearHl('isv-cur');
      try { h.win.CSS.highlights.set('isv-cur', new h.win.Highlight(h.r)); this.hlWins.add(h.win); } catch (e) { /* 무시 */ }
    },
    showHit() {
      const h = this.hits[this.hitIdx];
      if (!h) return;
      this.markHit();
      try { const pe = h.r.startContainer.parentElement; if (pe) pe.scrollIntoView({ block: 'center' }); } catch (e) { /* 무시 */ }
      const go = () => {
        if (!this.main || this.hits[this.hitIdx] !== h) return;
        let top = h.r.getBoundingClientRect().top;
        if (h.frame) top += h.frame.getBoundingClientRect().top;
        const m = this.main.getBoundingClientRect();
        const want = top - m.top + this.main.scrollTop - this.topOff() - 80;
        if (Math.abs(want - this.main.scrollTop) > 2) this.main.scrollTo({ top: want });
      };
      go();
      this.settle(go);
      this.updHits();
    },
    markCur(sec) {
      this.cur = sec.dataset.n;
      this.toc.querySelectorAll('a.isv-cur').forEach((a) => a.classList.remove('isv-cur'));
      const a = this.toc.querySelector('a[data-n="' + this.cur + '"]');
      if (a) { a.classList.add('isv-cur'); a.scrollIntoView({ block: 'nearest' }); }
    },
    jump(dir) {
      const secs = [...this.list.querySelectorAll('.isv-item')];
      if (!secs.length) return;
      const top = this.main.getBoundingClientRect().top + this.topOff();
      let cur = -1;
      secs.forEach((s, k) => { if (s.getBoundingClientRect().top <= top + 30) cur = k; });
      let i = dir > 0 ? cur + 1 : (cur >= 0 && secs[cur].getBoundingClientRect().top < top - 5 ? cur : cur - 1);
      i = Math.max(0, Math.min(secs.length - 1, i));
      this.scrollTo(secs[i]);
    },
    scrollTo(sec) {
      const go = () => {
        if (!this.main || !sec.isConnected) return;
        const off = sec.getBoundingClientRect().top - this.main.getBoundingClientRect().top + this.main.scrollTop - this.topOff();
        if (Math.abs(off - this.main.scrollTop) > 2) this.main.scrollTo({ top: off, behavior: 'auto' });
      };
      go();
      this.settle(go);
    },
    // 화면 밖 건은 높이를 어림해 두므로(그리기 생략), 그려진 뒤 위치가 달라졌으면 다시 맞춘다
    settle(go) {
      const w = this.vw || window;
      try { w.clearTimeout(this.stT1); w.clearTimeout(this.stT2); } catch (e) { /* 무시 */ }
      const t0 = Date.now();
      let at = this.main.scrollTop;
      const again = () => {
        // 그 사이 사용자가 스크롤했거나 늦게 실행되면(창이 가려져 타이머가 밀림) 건드리지 않는다
        if (!this.main || Date.now() - t0 > 1500 || Math.abs(this.main.scrollTop - at) > 2) return;
        go();
        at = this.main.scrollTop;
      };
      this.stT1 = w.setTimeout(again, 60);
      this.stT2 = w.setTimeout(again, 250);
    },
    // ─── 목록 필터: 엑셀에서 복사한 목록 순서대로 해당 인시던트만 보여 준다 ───
    parseFilter(text) {
      return String(text || '').split(/\r?\n/)
        .map((l) => l.split('\t').map((c) => c.replace(/^"|"$/g, '').trim()).filter(Boolean))
        .filter((c) => c.length);
    },
    setFilter(text) {
      const lines = this.parseFilter(text);
      if (!lines.length) { this.clearFilter(); this.fSt.textContent = '붙여넣은 목록이 없습니다.'; return; }
      this.filter = lines;
      this.applyFilter(false);
    },
    restoreOriginals() {
      const moved = [...this.listF.querySelectorAll(':scope > .isv-item')].filter((x) => !x.dataset.fake);
      for (const sec of moved) {
        const fo = sec.querySelector('.isv-fo');
        if (fo) fo.remove();
        const n = Number(sec.dataset.n);
        const after = [...this.listAll.children].find((x) => Number(x.dataset.n) > n);
        this.listAll.insertBefore(sec, after || null);
      }
    },
    clearFilter() {
      clearTimeout(this.fTimer);
      this.restoreOriginals();
      this.listF.textContent = ''; this.tocF.textContent = '';
      this.filter = null; this.fMiss = 0;
      this.list = this.listAll; this.toc = this.tocAll;
      this.listAll.style.display = ''; this.tocAll.style.display = '';
      this.listF.style.display = 'none'; this.tocF.style.display = 'none';
      this.fBtn.classList.remove('on');
      this.fHead.textContent = '';
      this.fSt.textContent = '필터를 해제했습니다. 전체 ' + this.count + '건을 보여 줍니다.';
      this.main.scrollTop = 0;
      this.fitAll();
      this.runSearch(true);
    },
    applyFilter(keepScroll) {
      const st = this.main.scrollTop;
      this.restoreOriginals();
      this.listF.textContent = ''; this.tocF.textContent = '';
      const norm = (t) => String(t || '').replace(/\s+/g, ' ').trim().toLowerCase();
      const info = [...this.listAll.querySelectorAll(':scope > .isv-item')].map((s) => ({ s, title: norm(s._title), body: null }));
      const bodyOf = (x) => {
        if (x.body === null) x.body = norm(this.textRoots(x.s).map((o) => (o.root && o.root.textContent) || '').join(' '));
        return x.body;
      };
      const usedSec = new Map(); // 인시던트 → 처음 나온 목록 번호
      const usedKey = new Map(); // 못 찾은 글자 → 처음 나온 목록 번호
      let found = 0, dup = 0, miss = 0;
      const mkCard = (cls, idx, headTxt, bodyEl) => {
        const sec = document.createElement('div');
        sec.className = 'isv-item ' + cls;
        sec.dataset.n = cls.slice(4) + idx;
        sec.dataset.fake = '1';
        const head = document.createElement('div');
        head.className = 'isv-head';
        head.innerHTML = '<span class="isv-fo"></span><span class="isv-t"></span>';
        head.firstChild.textContent = '목록 ' + idx;
        head.lastChild.textContent = headTxt;
        const body = document.createElement('div');
        body.className = 'isv-body';
        body.appendChild(bodyEl);
        sec.append(head, body);
        return sec;
      };
      const mkA = (n, txt, cls, target) => {
        const a = document.createElement('a');
        a.dataset.n = n;
        a.textContent = txt;
        if (cls) a.classList.add(cls);
        a.onclick = () => this.scrollTo(target);
        this.tocF.appendChild(a);
      };
      this.filter.forEach((cells, k) => {
        const idx = k + 1;
        const label = cells.join(' · ');
        let hit = null;
        for (const c of cells) {
          const nk = norm(c);
          if (nk.length < 2) continue;
          hit = info.find((x) => x.title.includes(nk)) || info.find((x) => bodyOf(x).includes(nk));
          if (hit) break;
        }
        const key = norm(cells[0]);
        const prev = hit ? usedSec.get(hit.s) : usedKey.get(key);
        if (prev) {
          dup++;
          const p = document.createElement('div');
          p.textContent = '⚠ 이전 목록 ' + prev + '번과 중복되었습니다. (' + label + ') ';
          const target = this.listF.querySelector('[data-fi="' + prev + '"]');
          if (target) {
            const b = document.createElement('button');
            b.className = 'isv-btn';
            b.textContent = '목록 ' + prev + '번으로 이동';
            b.onclick = () => this.scrollTo(target);
            p.appendChild(b);
          }
          const card = mkCard('isv-dup', idx, '이전 목록 ' + prev + '번과 중복 · ' + label, p);
          card.dataset.fi = idx;
          this.listF.appendChild(card);
          this.io.observe(card);
          mkA(card.dataset.n, idx + '. ' + label + '  (중복 → ' + prev + '번)', 'isv-dupa', card);
          return;
        }
        if (hit) {
          found++;
          usedSec.set(hit.s, idx);
          usedKey.set(key, idx);
          const sec = hit.s;
          sec.dataset.fi = idx;
          const fo = document.createElement('span');
          fo.className = 'isv-fo';
          fo.textContent = '목록 ' + idx;
          sec.querySelector('.isv-head').prepend(fo);
          this.listF.appendChild(sec);
          mkA(sec.dataset.n, idx + '. ' + label, sec.querySelector('.isv-errbody') ? 'isv-err' : '', sec);
          return;
        }
        miss++;
        usedKey.set(key, idx);
        const p = document.createElement('div');
        p.textContent = '불러온 인시던트(전체 ' + this.count + '건)에서 찾지 못했습니다: ' + label +
          (this.ended ? '' : '  — 아래로 스크롤해 다음 페이지를 더 불러오면 자동으로 다시 찾습니다.');
        const card = mkCard('isv-miss', idx, '찾지 못함 · ' + label, p);
        card.dataset.fi = idx;
        this.listF.appendChild(card);
        this.io.observe(card);
        mkA(card.dataset.n, idx + '. ' + label + '  (못 찾음)', 'isv-missa', card);
      });
      this.fFound = found; this.fDup = dup; this.fMiss = miss;
      this.list = this.listF; this.toc = this.tocF;
      this.listAll.style.display = 'none'; this.tocAll.style.display = 'none';
      this.listF.style.display = ''; this.tocF.style.display = '';
      this.fBtn.classList.add('on');
      this.updFilterStatus();
      this.main.scrollTop = keepScroll ? st : 0;
      this.fitAll();
      this.runSearch(true);
    },
    updFilterStatus() {
      if (!this.filter) return;
      this.fSt.textContent = '목록 ' + this.filter.length + '개: 찾음 ' + this.fFound + ' · 중복 ' + this.fDup + ' · 못 찾음 ' + this.fMiss +
        '\n(불러온 전체 ' + this.count + '건 중에서 붙여넣은 순서대로 표시)';
      this.fHead.textContent = ' · 필터 ' + this.filter.length + '개';
    },
    addPageMark(num) {
      const s = document.createElement('span');
      s.className = 'isv-pg';
      s.textContent = num + '쪽';
      this.tocAll.appendChild(s);
    },
    addItem(title, node, err, pageNum, srcDoc) {
      const n = ++this.count;
      const sec = document.createElement('div');
      sec.className = 'isv-item';
      sec.dataset.n = n;
      const head = document.createElement('div');
      head.className = 'isv-head';
      head.innerHTML = '<span class="isv-no"></span><span class="isv-t"></span>';
      head.firstChild.textContent = n;
      head.lastChild.textContent = pageNum + '쪽 · ' + title;
      const body = document.createElement('div');
      body.className = 'isv-body' + (err ? ' isv-errbody' : '');
      if (node) {
        // 복사본은 shadow root 안에 둔다: 페이지 스크립트(getElementById, $('#id').remove() 등)가 건드리지 못하게.
        // 대신 원래 페이지의 스타일시트를 복사해 넣어 같은 모양을 유지한다.
        const sr = body.attachShadow({ mode: 'open' });
        sr.appendChild(styleFragment(srcDoc || document));
        sr.appendChild(node);
        node.setAttribute('data-isv-root', '1');
      } else body.textContent = '불러오지 못했습니다: ' + err;
      sec.append(head, body);
      sec._title = title;
      this.listAll.appendChild(sec);
      if (body.shadowRoot) restoreScroll(body.shadowRoot);
      this.io.observe(sec);
      this.fio.observe(sec);
      // 이미지 등이 늦게 들어와 너비가 바뀌는 경우: 잠시 뒤 한 번 더(화면 근처일 때만)
      setTimeout(() => { sec._fitW = 0; const r = sec.getBoundingClientRect(), m = this.main.getBoundingClientRect(); if (r.bottom > m.top - 800 && r.top < m.bottom + 800) this.fit(body); }, 600);
      const a = document.createElement('a');
      a.dataset.n = n;
      a.textContent = n + '. ' + title;
      if (err) a.classList.add('isv-err');
      a.onclick = () => this.scrollTo(sec);
      this.tocAll.appendChild(a);
      sec._a = a;
      this.cnt.textContent = n;
      this.items.push(sec);
      // 필터 중 못 찾은 항목이 있으면 새로 불러온 건으로 다시 맞춰 본다
      if (this.filter && this.fMiss) { clearTimeout(this.fTimer); this.fTimer = setTimeout(() => this.applyFilter(true), 1500); }
      else if (this.filter) this.updFilterStatus();
      // 검색어가 있으면 새 건만 찾아 결과에 더한다(전체를 다시 찾지 않음)
      if (this.lastQ && !this.filter) { this.searchSec(sec); this.collectHits(true); }
      else if (this.lastQ) this.scheduleSearch(true);
      else if (this.qIn) this.updHits();
      return sec;
    },
    // ─── 자동 새로고침: 불러온 건을 원래 화면에서 다시 열어, 내용이 바뀐 건만 바꿔 넣는다 ───
    tickRefresh() {
      if (!this.open || this.refreshing) return;
      const idle = !this.collecting && !this.loading;
      if (this.refreshPending && idle) { this.refreshAll(true); return; }
      if (this.refreshMin > 0 && idle && Date.now() - this.lastRefreshEnd >= this.refreshMin * 60000) this.refreshAll(false);
    },
    showNextRefresh() {
      if (this.refreshing) return;
      const t = this.lastRefreshAt ? '마지막 새로고침 ' + hhmm(this.lastRefreshAt) + ' (' + this.lastRefreshMsg + ')' : '';
      const nx = this.refreshMin > 0 ? '다음 ' + hhmm(this.lastRefreshEnd + this.refreshMin * 60000) : '';
      this.rfSel.title = [t, nx].filter(Boolean).join(' / ');
    },
    // 새로고침할 쪽의 문서: 처음 화면은 그대로, 다음 쪽은 주소 방식이면 숨은 프레임에 그 주소를 다시 연다
    async refreshDoc(pg) {
      if (pg.doc === document) return document;
      const nx = this.cfg.next;
      if (!nx || nx.mode !== 'url' || !pg.url) {
        // 클릭 방식: 숨은 프레임에 지금 열려 있는 쪽만 새로고침(다른 쪽은 다시 열 수 없음)
        return this.frame && this.frameDoc(this.frame) === pg.doc ? pg.doc : null;
      }
      const f = this.getFrame();
      const ok = await this.frameLoad(f, () => { f.src = pg.url; });
      const doc = ok ? this.frameDoc(f) : null;
      if (doc) await this.waitRows(doc, 8000);
      return doc;
    },
    // 한 건을 원래 화면에서 다시 열어 바꿔 넣는다: 'changed' | 'same' | 'fixed'(실패했던 건 성공) | 'fail' | 'stop'
    async recapture(sec, doc, rs) {
      // 상태가 바뀌면 행 글자도 바뀌므로 REQ 번호로 먼저 찾는다
      const finder = () => {
        const rows = findRows(doc, this.cfg);
        return (sec._no && rows.find((r) => incNo(textOf(r)) === sec._no)) || rows.find((r) => textOf(r) === sec._key) || null;
      };
      // 지금 그려져 있지 않으면(화면에 보이는 줄만 그리는 목록) 목록을 내려 가며 찾는다
      if (!finder() && !(await seekRow(doc, this.cfg, finder, rs))) {
        if (!this.open || rs.stopped) return 'stop';
        if (sec._failed && sec._log) sec._log.reason += ' / 다시 시도: 목록에서 행을 찾지 못함';
        return 'fail';
      }
      let res;
      try { res = await captureRow(doc, this.cfg, finder, this.lastKey === sec._key ? '' : this.prevSig, this.timeoutMs, rs, sec._key); }
      catch (e) { res = { error: '오류: ' + (e && e.message) }; }
      if (!this.open || res.error === '중지됨') return 'stop';
      if (!res.node) {
        if (sec._failed && sec._log) sec._log.reason = res.error + ' / 다시 시도도 실패';
        return 'fail';
      }
      this.prevSig = res.sig;
      this.lastKey = sec._key;
      if (!sec._failed && res.sig === sec._sig) return 'same';
      const wasFail = !!sec._failed;
      this.replaceBody(sec, res.node, doc, wasFail);
      sec._sig = res.sig;
      if (wasFail) {
        sec._failed = false;
        this.errors = this.errors.filter((x) => x !== sec._err);
        if (sec._log) { sec._log.status = '불러옴'; sec._log.reason = '다시 불러와 성공'; }
        if (sec._no) { this.seenRec[sec._no] = Date.now(); saveSeen(this.seenRec); }
        return 'fixed';
      }
      return 'changed';
    },
    // 지금 불러오는 쪽(같은 문서)에서 실패한 건을 다시 불러온다(불러오는 도중·일시정지 중에도 건과 건 사이에서 실행)
    async retryFailedOn(page) {
      this.retryPending = false;
      const fails = this.items.filter((x) => x._failed && x._pg === page);
      let ok = 0, i = 0;
      for (const sec of fails) {
        if (!this.open || this.state.stopped) break;
        i++;
        const lab = '실패한 건 다시 불러오는 중 ' + i + ' / ' + fails.length + ' (' + (sec._no || sec._title.slice(0, 30)) + ')';
        this.state.note = (t) => this.setProg(lab + ' — ' + t);
        this.setProg(lab);
        const r = await this.recapture(sec, page.doc, this.state);
        this.state.note = null;
        if (r === 'stop') break;
        if (r === 'fixed') ok++;
      }
      if (fails.length) this.setProg('실패한 ' + fails.length + '건 중 ' + ok + '건을 다시 불러왔습니다.' + (fails.length - ok ? ' (남은 실패 ' + (fails.length - ok) + '건)' : ''));
      if (ok && this.filter) this.applyFilter(true);
      return ok;
    },
    async refreshAll(manual) {
      if (!this.open || this.refreshing) return;
      if (this.collecting || this.loading) {
        this.refreshPending = true;
        // 실패한 건은 기다리지 않고 지금 불러오는 쪽에서 바로(건과 건 사이에) 다시 불러온다
        if (manual) {
          this.retryPending = true;
          this.setProg('불러오는 중입니다. 지금 쪽의 실패한 건은 바로 다시 불러오고, 전체 새로고침은 불러오기가 끝나면(또는 일시정지 중이면 곧) 합니다.');
        }
        return;
      }
      this.refreshPending = false;
      this.retryPending = false;
      this.refreshing = true;
      const learned = {};
      if (this.state) for (const k of ['noSpin', 'noTok', 'tokHit', 'tokMiss', 'stableNeed', 'probed', 'closeHow', 'autoMs', 'recentMs']) if (this.state[k] !== undefined) learned[k] = this.state[k];
      const rs = this.rstate = Object.assign(learned, { stopped: false, closeFails: 0, paused: false });
      const total = this.items.length;
      let i = 0, changed = 0, same = 0, fail = 0, fixed = 0;
      try {
        // 실패한 건을 먼저, 그다음 나머지
        // (어느 쪽에 넣을지는 시작할 때 정한다: 앞에서 고친 건을 뒤에서 또 열지 않게)
        const failedSet = new Set(this.items.filter((x) => x._failed));
        for (const failedPass of [true, false]) {
          for (const pg of this.pages) {
            const items = this.items.filter((x) => x._pg === pg && failedSet.has(x) === failedPass);
            if (!items.length) continue;
            if (!this.open || rs.stopped) break;
            const doc = await this.refreshDoc(pg);
            if (!doc) { fail += items.length; i += items.length; continue; }
            for (const sec of items) {
              if (!this.open || rs.stopped) break;
              i++;
              const lab = '새로고침 중 ' + i + ' / ' + total + (failedPass ? ' (실패한 건 먼저)' : '') + '  (바뀜 ' + changed + ' · 다시 불러옴 ' + fixed + ')';
              rs.note = (t) => this.setProg(lab + ' — ' + t);
              this.setProg(lab);
              const r = await this.recapture(sec, doc, rs);
              if (!this.open) return;
              if (r === 'stop') break;
              if (r === 'fail') fail++;
              else if (r === 'same') same++;
              else if (r === 'fixed') fixed++;
              else changed++;
            }
          }
        }
      } finally {
        this.refreshing = false;
        this.lastRefreshEnd = Date.now();
      }
      if (!this.open) return;
      this.lastRefreshAt = Date.now();
      this.lastRefreshMsg = '바뀜 ' + changed + '건 / 같음 ' + same + '건' + (fixed ? ' / 실패했던 건 다시 불러옴 ' + fixed + '건' : '') + (fail ? ' / 못 함 ' + fail + '건' : '');
      this.setProg((rs.stopped ? '새로고침을 중지했습니다. ' : '새로고침 완료 ' + hhmm(this.lastRefreshAt) + ' — ') + this.lastRefreshMsg +
        (this.refreshMin > 0 ? '  (다음 ' + hhmm(this.lastRefreshEnd + this.refreshMin * 60000) + ')' : ''));
      this.showNextRefresh();
      if (changed || fixed) {
        if (this.filter) this.applyFilter(true);
        if (this.lastQ) this.scheduleSearch(true);
      }
      // 새로고침하는 동안 미뤄진 다음 페이지 불러오기
      if (!this.ended && !this.state.stopped && this.cfg.next) {
        const r = this.sent.getBoundingClientRect(), m = this.main.getBoundingClientRect();
        if (r.top < m.bottom + 400) setTimeout(() => this.loadNext(), 50);
      }
    },
    replaceBody(sec, node, srcDoc, wasFail) {
      const body = sec.querySelector('.isv-body');
      const m = this.main.getBoundingClientRect();
      const above = sec.getBoundingClientRect().top < m.top + this.topOff(); // 보고 있는 위치보다 위에 있는 건
      const h0 = sec.offsetHeight;
      if (body.classList.contains('isv-errbody')) { body.classList.remove('isv-errbody'); body.textContent = ''; }
      const sr = body.shadowRoot || body.attachShadow({ mode: 'open' });
      sr.textContent = '';
      sr.appendChild(styleFragment(srcDoc || document));
      sr.appendChild(node);
      node.setAttribute('data-isv-root', '1');
      restoreScroll(sr);
      let tag = sec.querySelector('.isv-upd');
      if (!tag) { tag = document.createElement('span'); tag.className = 'isv-upd'; sec.querySelector('.isv-head').appendChild(tag); }
      tag.textContent = (wasFail ? '다시 불러옴 ' : '바뀜 ') + hhmm(Date.now());
      for (const a of this.d.querySelectorAll('.isv-toc a[data-n="' + sec.dataset.n + '"]')) a.classList.remove('isv-err');
      sec._fitW = 0;
      this.fit(body);
      if (this.lastQ && !this.filter) { this.searchSec(sec); this.collectHits(true); }
      // 위쪽 건의 높이가 바뀌어도 보고 있던 화면이 밀리지 않게
      if (above) this.main.scrollTop += sec.offsetHeight - h0;
    },
    async start(cfg) {
      this.open = true;
      this.cfg = cfg;
      this.count = 0;
      this.errors = [];
      this.state = { stopped: false, closeFails: 0, paused: false };
      this.log = []; // CSV 용: 불러옴·실패·건너뜀 기록
      this.ended = false;
      this.loading = false;
      this.prevSig = '';
      this.lastKey = ''; // 마지막으로 연 건(새로고침 때 같은 건을 연달아 열면 prevSig 를 쓰지 않음)
      this.lastFirst = ''; // 같은 화면에서 다시 시작할 때 이전 실행의 첫 행과 비교하지 않도록
      this.items = []; // 뷰어에 붙인 건(새로고침 대상)
      this.pages = []; // 불러온 쪽(새로고침 때 다시 찾을 곳)
      this.collecting = false; this.refreshing = false; this.refreshPending = false; this.rstate = null; this.retryPending = false;
      this.useWin = (await loadStore()).opts.viewWin !== false; // 기본: 새 창
      this.build();
      const so = (await loadStore()).opts;
      this.refreshMin = Number(so.refreshMin) || 0; // 기본 끔
      this.rfSel.value = String(this.refreshMin);
      if (this.rfSel.value !== String(this.refreshMin)) { this.refreshMin = 0; this.rfSel.value = '0'; }
      this.lastRefreshEnd = Date.now();
      clearInterval(this.rTimer);
      this.rTimer = setInterval(() => this.tickRefresh(), 5000);
      this.timeoutMs = await getTimeoutMs();
      this.skipSeen = (await loadStore()).opts.skipSeen === true; // 기본 끔
      this.seenRec = await loadSeen();
      this.skipped = 0;
      const nx = cfg.next;
      const page = {
        doc: document,
        url: location.href,
        num: nx && nx.mode === 'url' ? urlPageValue(location.href, nx) : currentPageNumByPager(document, nx),
      };
      if (nx && nx.mode === 'url') page.label = Math.round((page.num - nx.first) / nx.delta) + 1;
      else page.label = page.num;
      this.page = page;
      this.pages.push(page);
      await this.capturePage(page);
      if (!this.open) return;
      this.sent.textContent = this.cfg.next ? '아래로 스크롤하면 다음 페이지를 불러옵니다.' : '마지막입니다.';
      if (!this.cfg.next) this.ended = true;
      else this.sio.observe(this.sent);
    },
    // 문제 확인용 한 줄: 버전, 건당 평균 시간(열림/내용 대기/닫기), 지금 최대 대기, 실패 이유별 건수
    summary() {
      const st = (this.state && this.state.stats) || { n: 0 };
      const f = (x) => (st.n ? (x / st.n / 1000).toFixed(1) : '-');
      const why = {};
      for (const x of this.log) if (x.status === '실패') { const k = String(x.reason).replace(/\s*\(\d+번 시도\)/, ''); why[k] = (why[k] || 0) + 1; }
      const fails = Object.entries(why).map(([k, n]) => k + ' ' + n).join(', ');
      return '{v' + VERSION + ' · 건당 열림 ' + f(st.open) + '초/내용 대기 ' + f(st.wait) + '초/닫기 ' + f(st.close) + '초 · 최대 대기 ' +
        Math.round(Math.max(this.timeoutMs || 0, (this.state && this.state.autoMs) || 0) / 1000) + '초' + (fails ? ' · 실패: ' + fails : '') + '}';
    },
    async capturePage(page) {
      this.collecting = true;
      try { return await this.capturePage0(page); } finally { this.collecting = false; }
    },
    async capturePage0(page) {
      const first = findRows(page.doc, this.cfg);
      const sigFirst = first.length ? textOf(first[0]) : '';
      if (!first.length || (this.lastFirst && sigFirst === this.lastFirst)) { this.ended = true; return 0; }
      this.lastFirst = sigFirst;
      this.addPageMark(page.label);
      const seen = new Set();
      let done = 0, skipped = 0, why = '', idle = 0;
      const hidden = () => page.doc.visibilityState === 'hidden';
      for (let round = 0; round < 1000; round++) {
        if (!this.open || this.state.stopped) break;
        // 글자는 지금(행이 화면에 붙어 있을 때) 읽어 둔다. 떨어져 나간 행의 innerText 는 칸 사이 공백이 빠져 다시 찾을 수 없다.
        const rows = findRows(page.doc, this.cfg).map((r) => [r, textOf(r)]).filter(([, k]) => !seen.has(k));
        if (!rows.length) {
          // 새 행이 없으면 목록을 내려서(가상 스크롤) 더 그려지는지 본다
          let sr = await scrollRowsMore(page.doc, this.cfg);
          // 행이 하나도 없으면: 상세 창을 닫을 때 목록을 다시 그리는 사이트일 수 있으므로 3초까지 다시 나타나기를 기다린다
          for (let w = 0; sr === false && w < 15 && this.open && !this.state.stopped; w++) {
            await sleep(200);
            if (findRows(page.doc, this.cfg).length) { sr = 'retry'; break; }
          }
          if (sr === 'retry') continue;
          if (sr !== 'new' && sr !== 'moved') { why = (sr === 'end' ? '목록 끝(더 내려가지 않음)' : '목록 행 없음') + (hidden() ? '·원래 창 가려짐' : ''); break; }
          // 원래 창이 가려져 있으면(뷰어를 별도 창으로 띄운 경우 등) 크롬이 그 창의 화면 그리기를 멈춰
          // 화면에 보이는 행만 그리는 목록은 내려도 새 행이 생기지 않는다 → 끝내지 말고 보일 때까지 기다린다
          if (sr === 'new') { idle = 0; continue; }
          // 내려갔지만 새 행이 없음: 늦게 그려지는 목록일 수 있으므로 계속 내린다.
          // 원래 창이 가려져 있고 여러 번 내려도 새 행이 없을 때만 최대 1분 기다린다(무한정 기다리지 않음)
          idle++;
          if (idle >= 6 && hidden()) {
            const t0 = Date.now();
            while (this.open && !this.state.stopped && hidden() && Date.now() - t0 < 60000) {
              this.setProg(page.label + '쪽: 원래 화면(목록 창)이 가려져 목록 아래쪽이 그려지지 않는 것 같습니다. 원래 창을 잠깐 앞으로 보이게 하면 이어서 불러옵니다.  (전체 ' + this.count + '건 표시)');
              await sleep(500);
            }
            if (hidden()) { why = '원래 창 가려짐(목록이 더 그려지지 않음)'; break; }
            idle = 0;
          }
          if (idle >= 20) { why = '목록 끝(내려도 새 행 없음)'; break; }
          continue;
        }
        idle = 0;
        for (const [r0, key] of rows) {
          if (!this.open || this.state.stopped) break;
          if (seen.has(key)) {
            this.log.push({ no: incNo(key), page: page.label, title: key.slice(0, 120), status: '건너뜀(같은 글자의 행)', reason: '' });
            continue;
          }
          seen.add(key);
          const no = incNo(key);
          const title = key.slice(0, 120);
          // 이미 본 건(이전에 불러온 번호)은 누르지 않고 건너뛴다. 번호를 못 찾은 행은 건너뛰지 않는다.
          if (this.skipSeen && no && this.seenRec[no]) {
            skipped++; this.skipped++;
            this.log.push({ no, page: page.label, title, status: '건너뜀(이미 본 건)', reason: '' });
            this.setProg(page.label + '쪽 이미 본 건 ' + skipped + '건 건너뜀  (전체 ' + this.count + '건 표시)');
            continue;
          }
          while (this.state.paused && this.open && !this.state.stopped) {
            if (this.retryPending) await this.retryFailedOn(page);
            await sleep(200);
          }
          if (this.retryPending && this.open && !this.state.stopped) await this.retryFailedOn(page);
          if (!this.open || this.state.stopped) break;
          done++;
          const lab = page.label + '쪽 ' + done + '번째' + (no ? ' ' + no : '') + '  (전체 ' + this.count + '건 표시' + (this.errors.length ? ', 실패 ' + this.errors.length : '') + ')';
          this.state.note = (t) => this.setProg(lab + ' — ' + t);
          this.setProg(lab);
          // 상세 창을 닫으면서 목록이 다시 그려졌을 수 있으므로 글자로 다시 찾는다
          const findRow = () => (r0.isConnected ? r0 : findRows(page.doc, this.cfg).find((x) => textOf(x) === key) || null);
          let res;
          try { res = await captureRow(page.doc, this.cfg, findRow, this.prevSig, this.timeoutMs, this.state, key); }
          catch (e) { res = { error: '오류: ' + (e && e.message) }; }
          this.state.note = null;
          if (!this.open) return 0;
          if (res.error === '중지됨') break;
          const lg = { no, page: page.label, title, status: '', reason: '' };
          this.log.push(lg);
          if (res.node) {
            this.prevSig = res.sig;
            const sec = this.addItem(title, res.node, null, page.label, page.doc);
            Object.assign(sec, { _key: key, _no: no, _pg: page, _sig: res.sig, _log: lg });
            this.lastKey = key;
            lg.status = '불러옴';
            if (no) { this.seenRec[no] = Date.now(); saveSeen(this.seenRec); }
          } else {
            const err = page.label + '쪽 ' + done + '번째 [' + title.slice(0, 40) + '] ' + res.error;
            this.errors.push(err);
            const sec = this.addItem(title, null, res.error, page.label);
            Object.assign(sec, { _key: key, _no: no, _pg: page, _sig: '', _log: lg, _failed: true, _err: err });
            lg.status = '실패'; lg.reason = res.error;
          }
        }
      }
      // 이 쪽에서 실패한 건은 쪽을 다 돈 뒤 한 번 더 시도한다
      if (this.open && !this.state.stopped && this.items.some((x) => x._failed && x._pg === page)) await this.retryFailedOn(page);
      this.pageWhy = page.label + '쪽 ' + done + '건 처리' + (why ? '·' + why : '');
      this.setProg((this.state.stopped ? '중지했습니다. (전체 ' + this.count + '건)' : '전체 ' + this.count + '건 표시' + (this.errors.length ? ' / 실패 ' + this.errors.length + '건' : '')) +
        (this.skipped ? ' / 이미 본 건 ' + this.skipped + '건 건너뜀' : '') + '  [' + this.pageWhy + ']  ' + this.summary());
      // 모두 건너뛴 쪽도 "불러온 쪽"으로 센다(0 이면 마지막 페이지로 판단하므로)
      return done + skipped;
    },
    getFrame() {
      if (this.frame) return this.frame;
      const f = document.createElement('iframe');
      f.setAttribute('data-isv-frame', '1');
      f.setAttribute('sandbox', 'allow-scripts allow-same-origin allow-forms');
      f.style.cssText = 'position:fixed;left:-30000px;top:0;width:1400px;height:1000px;border:0;visibility:visible;';
      this.d.appendChild(f);
      this.frame = f;
      return f;
    },
    frameLoad(f, kick) {
      return new Promise((resolve) => {
        let done = false;
        const fin = (ok) => { if (!done) { done = true; f.removeEventListener('load', onl); resolve(ok); } };
        const onl = () => fin(true);
        f.addEventListener('load', onl);
        setTimeout(() => fin(false), 25000);
        kick();
      });
    },
    frameDoc(f) {
      try {
        const d = f.contentDocument;
        if (!d || !d.body || d.URL === 'about:blank' || /^chrome-error/.test(d.URL)) return null;
        // 프레임 안에서 화면을 숨기는(클릭재킹 방지) 페이지 대응
        for (const el of [d.documentElement, d.body]) {
          if (cssOf(el).display === 'none') el.style.setProperty('display', 'block', 'important');
          if (cssOf(el).visibility === 'hidden') el.style.setProperty('visibility', 'visible', 'important');
        }
        return d;
      } catch (e) { return null; }
    },
    async waitRows(doc, ms) {
      const t0 = Date.now();
      while (Date.now() - t0 < ms) {
        if (findRows(doc, this.cfg).length) return true;
        await sleep(300);
      }
      return false;
    },
    async loadNext() {
      if (this.loading || this.refreshing || this.ended || !this.open || this.state.stopped) return;
      this.loading = true;
      this.sent.textContent = '다음 페이지 불러오는 중…';
      try {
        const nx = this.cfg.next;
        const f = this.getFrame();
        let doc = null, url = '', num = this.page.num + (nx.mode === 'url' ? nx.delta : 1);
        if (nx.mode === 'url') {
          url = buildNextUrl(this.page.url, nx);
          const ok = await this.frameLoad(f, () => { f.src = url; });
          doc = ok ? this.frameDoc(f) : null;
          if (!doc) return this.blocked(url);
          await this.waitRows(doc, 8000);
        } else {
          if (!this.frameDoc(f)) {
            const ok = await this.frameLoad(f, () => { f.src = this.page.url; });
            if (!ok || !this.frameDoc(f)) return this.blocked(null);
            await this.waitRows(this.frameDoc(f), 8000);
          }
          doc = this.frameDoc(f);
          const link = findPagerLink(doc, nx, num);
          if (!link) { this.ended = true; this.sent.textContent = '마지막입니다.'; return; }
          const before = (findRows(doc, this.cfg)[0] || {}).innerText || '';
          let navigated = false;
          const onl = () => { navigated = true; };
          f.addEventListener('load', onl);
          fire(link);
          const t0 = Date.now();
          while (Date.now() - t0 < 20000) {
            await sleep(300);
            const d2 = this.frameDoc(f);
            if (!d2) continue;
            const r = findRows(d2, this.cfg);
            if ((navigated || d2 !== doc) && r.length) break;
            if (r.length && (r[0].innerText || '') !== before) break;
          }
          f.removeEventListener('load', onl);
          doc = this.frameDoc(f);
          if (!doc) return this.blocked(null);
          url = doc.URL;
        }
        this.state.closeFails = 0;
        const page = { doc, url: url || doc.URL, num };
        page.label = nx.mode === 'url' ? Math.round((num - nx.first) / nx.delta) + 1 : num;
        this.page = page;
        this.pages.push(page);
        const n = await this.capturePage(page);
        if (!this.open) return;
        if (this.ended || !n) { this.ended = true; this.sent.textContent = '마지막입니다. (전체 ' + this.count + '건)'; return; }
        this.sent.textContent = this.state.stopped ? '중지했습니다.' : '아래로 스크롤하면 다음 페이지를 불러옵니다.';
      } finally {
        this.loading = false;
      }
      // 화면이 짧아 바닥이 이미 보이면 계속 불러온다
      if (!this.ended && !this.state.stopped) {
        const r = this.sent.getBoundingClientRect(), m = this.main.getBoundingClientRect();
        if (r.top < m.bottom + 400) setTimeout(() => this.loadNext(), 50);
      }
    },
    blocked(url) {
      this.ended = true;
      this.sent.textContent = '';
      const p = document.createElement('div');
      p.textContent = '다음 페이지를 숨은 프레임으로 불러올 수 없습니다(사이트가 프레임 표시를 막았을 수 있음). ';
      this.sent.appendChild(p);
      if (url) {
        const b = document.createElement('button');
        b.className = 'isv-btn';
        b.textContent = '다음 페이지로 이동해서 이어보기';
        b.onclick = () => { sessionStorage.setItem('isv-autostart', '1'); location.href = url; };
        this.sent.appendChild(b);
      }
      this.errors.push('다음 페이지 로드 실패: ' + (url || '(클릭 방식)'));
      this.log.push({ no: '', page: '', title: url || '(클릭 방식)', status: '실패', reason: '다음 페이지 로드 실패' });
    },
    close() {
      this.open = false;
      if (this.state) this.state.stopped = true;
      if (this.rstate) this.rstate.stopped = true;
      clearInterval(this.rTimer);
      if (this.hlWins) { this.clearHl('isv-hit'); this.clearHl('isv-cur'); }
      clearTimeout(this.sTimer);
      try { this.io && this.io.disconnect(); this.sio && this.sio.disconnect(); this.fio && this.fio.disconnect(); } catch (e) { /* 무시 */ }
      if (this.onResize && this.rzWin) { try { this.rzWin.removeEventListener('resize', this.onResize); } catch (e) { /* 창이 이미 닫힘 */ } }
      if (this.d) { try { this.d.close(); } catch (e) { /* 무시 */ } this.d.remove(); }
      clearInterval(this.winPoll);
      if (this.vw && this.vw !== window) { try { this.vw.close(); } catch (e) { /* 무시 */ } }
      timerWin = window;
      this.d = null; this.frame = null;
      if (IS_TOP) panel.show();
    },
  };

  // ───────────────────────── 패널(최상위 프레임) ─────────────────────────
  const panel = {
    host: null,
    toggle() { if (this.host && this.host.style.display !== 'none') this.hide(); else this.show(); },
    hide() { if (this.host) this.host.style.display = 'none'; },
    show() {
      if (!this.host) this.build();
      this.host.style.display = 'block';
      this.place();
    },
    // 화면 밖으로 나가지 않게 위치를 맞춘다(r, b: 오른쪽·아래에서 떨어진 거리)
    place(r, b) {
      const h = this.host;
      if (!h) return;
      if (r === undefined) { r = parseFloat(h.style.right) || 0; b = parseFloat(h.style.bottom) || 0; }
      const maxR = Math.max(0, window.innerWidth - h.offsetWidth), maxB = Math.max(0, window.innerHeight - h.offsetHeight);
      h.style.right = Math.round(Math.min(Math.max(0, r), maxR)) + 'px';
      h.style.bottom = Math.round(Math.min(Math.max(0, b), maxB)) + 'px';
    },
    build() {
      const host = document.createElement('div');
      host.setAttribute('data-isv-ui', '1');
      host.style.cssText = 'position:fixed;right:16px;bottom:16px;z-index:2147483647;display:block;';
      const root = host.attachShadow({ mode: 'open' });
      root.innerHTML = `
      <style>
        .p{width:340px;background:#fff;border:1px solid #9ca3af;border-radius:8px;box-shadow:0 6px 24px rgba(0,0,0,.25);font:13px "Malgun Gothic","맑은 고딕",sans-serif;color:#111}
        .h{display:flex;align-items:center;background:#1f2937;color:#fff;padding:8px 10px;border-radius:8px 8px 0 0;font-weight:bold;cursor:move;user-select:none;touch-action:none}
        .h span{flex:1}.h button{background:none;border:0;color:#fff;font-size:16px;cursor:pointer}
        .b{padding:10px}
        .st{background:#f3f4f6;border-radius:4px;padding:8px;min-height:36px;line-height:1.5;white-space:pre-wrap}
        .row{display:flex;flex-wrap:wrap;gap:6px;margin-top:8px}
        button.x{border:1px solid #9ca3af;background:#fff;border-radius:4px;padding:5px 9px;cursor:pointer;font:inherit}
        button.x:hover{background:#f3f4f6} button.pri{background:#2563eb;color:#fff;border-color:#2563eb} button.pri:hover{background:#1d4ed8}
        .lr{display:none}.learning .lr{display:flex}.learning .nr{display:none}
        .opt{margin-top:8px;color:#374151} .opt input{width:44px}
        textarea{display:none;width:100%;height:260px;margin-top:8px;font:11px Consolas,monospace;box-sizing:border-box;white-space:pre}
        .mode{margin-top:8px;color:#374151;display:flex;gap:10px;flex-wrap:wrap} .mode label{cursor:pointer}
        .pz{display:none;margin-top:8px} .learning.pastemode .pz{display:block}
        .pz textarea.pin{display:block;height:90px;white-space:pre-wrap}
        .pz .pm{color:#6b7280;font-size:12px;margin-top:4px;min-height:16px}
      </style>
      <div class="p">
        <div class="h"><span>인시던트 이어보기 <small style="opacity:.6">v${VERSION}</small></span><button class="cl" title="닫기">✕</button></div>
        <div class="b">
          <div class="st">검색 결과 화면에서 [이어보기 시작]을 누르세요. 처음이면 [학습]부터 하세요.</div>
          <div class="row nr">
            <button class="x pri go">이어보기 시작</button>
            <button class="x learn">학습</button>
            <button class="x diag">진단</button>
            <button class="x reset">설정 초기화</button>
          </div>
          <div class="mode nr">학습 방식:
            <label><input type="radio" name="lm" value="click" checked> 직접 클릭</label>
            <label><input type="radio" name="lm" value="paste"> F12 HTML 붙여넣기</label>
          </div>
          <div class="pz">
            <textarea class="pin" placeholder="F12 → Elements 에서 요소 우클릭 → Copy → Copy outerHTML 후 여기에 붙여넣기(Ctrl+V). CSS 선택자·XPath·JS 경로도 됩니다."></textarea>
            <div class="row"><button class="x pri papply">붙여넣은 요소로 지정</button><button class="x pclear">지우기</button></div>
            <div class="pm"></div>
          </div>
          <div class="row lr">
            <button class="x esc">Esc로 닫힘</button>
            <button class="x skip">건너뛰기</button>
            <button class="x cancel">학습 취소</button>
          </div>
          <div class="opt">건당 최대 대기 <input type="number" min="2" max="60" class="to" value="6"> 초</div>
          <div class="opt"><label><input type="checkbox" class="vwin" checked> 뷰어를 새 창으로 열기</label></div>
          <div class="opt"><label><input type="checkbox" class="sk"> 본 건 건너뛰기(REQ 번호 기준)</label> <button class="x sclr">본 건 기록 지우기</button></div>
          <textarea class="dg" readonly></textarea>
        </div>
      </div>`;
      const $ = (s) => root.querySelector(s);
      this.root = root;
      this.stEl = $('.st');
      this.box = $('.p');
      this.dg = $('.dg');
      $('.cl').onclick = () => this.hide();
      // 제목줄을 끌어서 패널 옮기기. 오른쪽·아래 기준 거리로 저장한다([진단] 글상자가 열리면 위로 늘어나므로).
      const hd = $('.h');
      hd.title = '끌어서 옮기기';
      hd.addEventListener('pointerdown', (e) => {
        if (e.button !== 0 || e.target.closest('.cl')) return;
        e.preventDefault();
        hd.setPointerCapture(e.pointerId);
        const sx = e.clientX, sy = e.clientY;
        const r0 = parseFloat(host.style.right) || 0, b0 = parseFloat(host.style.bottom) || 0;
        const mv = (ev) => this.place(r0 - (ev.clientX - sx), b0 - (ev.clientY - sy));
        const up = () => {
          hd.removeEventListener('pointermove', mv); hd.removeEventListener('pointerup', up); hd.removeEventListener('pointercancel', up);
          setOpts({ panelPos: { right: parseFloat(host.style.right) || 0, bottom: parseFloat(host.style.bottom) || 0 } });
        };
        hd.addEventListener('pointermove', mv); hd.addEventListener('pointerup', up); hd.addEventListener('pointercancel', up);
      });
      window.addEventListener('resize', () => this.place());
      $('.go').onclick = () => {
        // 새 창은 클릭 직후에만 열 수 있으므로 여기서 먼저 열어 둔다(목록이 프레임 안에 있어도 그 프레임이 이름으로 찾아 씀)
        this.preWin = null;
        if ($('.vwin').checked) { try { this.preWin = window.open('', VIEW_WIN, 'popup=yes,width=1280,height=900'); } catch (e) { /* 무시 */ } }
        this.setStatus('이어보기를 준비하는 중…'); this.hide(); viewer.waitStarted = false; broadcast({ cmd: 'view-start' });
      };
      const modeOf = () => (root.querySelector('input[name=lm]:checked') || {}).value || 'click';
      root.querySelectorAll('input[name=lm]').forEach((r) => { r.onchange = () => broadcast({ cmd: 'set-opts', opts: { learnMode: modeOf() } }); });
      $('.learn').onclick = () => {
        const mode = modeOf();
        this.box.classList.toggle('pastemode', mode === 'paste');
        this.setLearning(true);
        this.dg.style.display = 'none';
        this.pin.value = ''; this.pm.textContent = '';
        broadcast({ cmd: 'learn-start', mode });
      };
      this.pin = $('.pin');
      this.pm = $('.pm');
      const apply = () => {
        const v = this.pin.value.trim();
        if (!v) { this.pm.textContent = '붙여넣은 내용이 없습니다.'; return; }
        this.pm.textContent = '찾는 중…';
        clearTimeout(this.pasteT);
        this.pasteT = setTimeout(() => { this.pm.textContent = '일치하는 요소를 찾지 못했습니다. 지금 단계에 맞는 요소인지 확인하거나, 바깥쪽/안쪽 요소로 다시 복사해 보세요.'; }, 1500);
        broadcast({ cmd: 'learn-paste', text: v });
      };
      $('.papply').onclick = apply;
      $('.pclear').onclick = () => { this.pin.value = ''; this.pm.textContent = ''; };
      this.pin.addEventListener('paste', () => setTimeout(apply, 0));
      $('.diag').onclick = () => { this.dg.value = ''; this.dg.style.display = 'block'; this.setStatus('진단 결과(아래 글상자). 문제가 있으면 이 내용을 알려 주세요.'); broadcast({ cmd: 'diag' }); };
      $('.reset').onclick = () => { if (confirm('이 사이트에서 학습한 설정을 모두 지울까요?')) broadcast({ cmd: 'reset' }); };
      $('.esc').onclick = () => broadcast({ cmd: 'learn-action', action: 'esc' });
      $('.skip').onclick = () => broadcast({ cmd: 'learn-action', action: 'skip' });
      $('.cancel').onclick = () => broadcast({ cmd: 'learn-action', action: 'cancel' });
      const to = $('.to');
      loadStore().then((s) => {
        to.value = Number(s.opts.timeoutSec) || 6;
        sk.checked = s.opts.skipSeen === true;
        $('.vwin').checked = s.opts.viewWin !== false;
        if (s.opts.panelPos) this.place(s.opts.panelPos.right, s.opts.panelPos.bottom);
        const r = root.querySelector('input[name=lm][value="' + (s.opts.learnMode === 'paste' ? 'paste' : 'click') + '"]');
        if (r) r.checked = true;
      });
      const sk = $('.sk');
      $('.vwin').onchange = () => broadcast({ cmd: 'set-opts', opts: { viewWin: $('.vwin').checked } });
      sk.onchange = () => broadcast({ cmd: 'set-opts', opts: { skipSeen: sk.checked } });
      $('.sclr').onclick = () => { if (confirm('본 건 기록을 모두 지울까요? 다음 이어보기에서 모든 건을 다시 불러옵니다.')) broadcast({ cmd: 'clear-seen' }); };
      to.onchange = () => broadcast({ cmd: 'set-opts', opts: { timeoutSec: Math.max(2, Math.min(60, Number(to.value) || 6)) } });
      (document.body || document.documentElement).appendChild(host);
      this.host = host;
    },
    closePreWin() {
      try { if (this.preWin && !this.preWin.closed && (!viewer.vw || viewer.vw !== this.preWin || !viewer.open)) this.preWin.close(); } catch (e) { /* 무시 */ }
      this.preWin = null;
    },
    setStatus(t) { if (!this.host) this.build(); this.stEl.textContent = t; },
    setLearning(on) { if (!this.host) this.build(); this.box.classList.toggle('learning', !!on); },
    pasteOk(t) { if (!this.host) this.build(); clearTimeout(this.pasteT); this.pm.textContent = t; this.pin.value = ''; },
    addDiag(t) { if (!this.host) this.build(); this.dg.style.display = 'block'; this.dg.value += (this.dg.value ? '\n\n' : '') + t; },
    viewStarted() { viewer.waitStarted = false; if (this.host) this.hide(); },
  };

  // 다음 페이지 이동 후 자동 이어보기(프레임 차단 사이트 대비)
  if (sessionStorage.getItem('isv-autostart') === '1') {
    sessionStorage.removeItem('isv-autostart');
    setTimeout(() => viewer.tryStart(), 1000);
  }
})();
