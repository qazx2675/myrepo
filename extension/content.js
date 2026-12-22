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
  const VERSION = (HAS_API && chrome.runtime.getManifest && chrome.runtime.getManifest().version) || '1.5.3';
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
    window.__ISV__ = { handle: (m) => handle(m), directFetch: (d, r, doc) => directFetch(d, r, doc || document) }; // 테스트 하네스용
  }

  function handle(msg) {
    if (!msg || !msg.cmd) return;
    switch (msg.cmd) {
      case 'toggle-panel': if (IS_TOP) panel.toggle(); break;
      case 'status': if (IS_TOP) panel.setStatus(msg.text); break;
      case 'diag-result': if (IS_TOP) panel.addDiag(msg.text); break;
      case 'view-started': if (IS_TOP) panel.viewStarted(); break;
      case 'learn-start': learn.start(msg.mode); break;
      case 'field-learn': learn.startFields(msg.mode); break;
      case 'search-learn': learn.startSearch(msg.mode); break;
      case 'learn-paste': learn.paste(msg.text); break;
      case 'direct-learn': return dlearn.run();
      case 'direct-paste': return dlearn.run(String(msg.text || ''));
      case 'direct-state': if (IS_TOP) panel.refreshDirect(); break;
      case 'paste-ok': if (IS_TOP) panel.pasteOk(msg.text); break;
      case 'learn-claimed': if (msg.from !== FRAME_ID) learn.stop(); break;
      case 'learn-action': if (learn.active) learn.action(msg.action); break;
      case 'learn-done': if (IS_TOP) panel.setLearning(false); break;
      case 'view-start': viewer.tryStart(); break;
      case 'search-start': viewer.trySearch(msg.text); break;
      case 'search-need-learn': if (IS_TOP) viewer.searchFailMsg = msg.text; break;
      case 'view-failed': if (IS_TOP) { viewer.waitStarted = false; panel.setStatus(msg.text); panel.closePreWin(); panel.show(); } break;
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
    broadcast({ cmd: 'direct-state' });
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
  function looseRowCfg(cfg) {
    return Object.assign({}, cfg, { row: Object.assign({}, cfg.row, { rowSig: [] }) });
  }
  // 기본 클릭 대상이 안 열릴 때 행 안에서 대신 눌러 볼 요소를 고른다.
  function altClickTarget(row, curTarget, no) {
    const WL = globalThis.ISVWorklog;
    if (!row || !WL || !WL.hasNo) return null;
    const ACT = 'a,button,[onclick]';
    const ALL = 'a,button,[onclick],[role=button],td,[role=gridcell],div,span';
    const cands = [...row.querySelectorAll(ALL)].filter((e) => isVisible(e) && WL.hasNo(textOf(e), no));
    const acts = cands.filter((e) => e.matches(ACT));
    const pool = acts.length ? acts : cands;
    const depthOf = (e) => { let d = 0; for (let x = e; x && x !== row; x = x.parentElement) d++; return d; };
    let best = null;
    for (const e of pool) {
      const m = { el: e, area: area(e), depth: depthOf(e), len: textOf(e).length };
      if (!best || m.area < best.area || (m.area === best.area && (m.depth > best.depth || (m.depth === best.depth && m.len < best.len)))) {
        best = m;
      }
    }
    let target = best ? best.el : null;
    if (!target || target === curTarget) {
      target = [...row.querySelectorAll(ACT)].find((e) => e !== curTarget && isVisible(e)) || row;
    }
    return target && target !== curTarget ? target : null;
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

  // ───────────────────────── 사용자·부서 항목 추출 ─────────────────────────
  const cleanCell = (v) => String(v || '').replace(/[\t\r\n]+/g, ' ').replace(/\s+/g, ' ').trim();
  function fieldVal(el) {
    if (!el) return '';
    if (el.tagName === 'SELECT') {
      const o = el.options && el.options[el.selectedIndex];
      return (o && o.textContent) || el.value || '';
    }
    if (el.tagName === 'INPUT' || el.tagName === 'TEXTAREA') {
      return el.value || el.getAttribute('value') || el.textContent || '';
    }
    return textOf(el);
  }
  function findFieldLabel(el) {
    if (!el) return '';
    const doc = el.ownerDocument;
    const td = el.closest && el.closest('td');
    if (td) {
      let p = td.previousElementSibling;
      while (p && p.tagName !== 'TH') p = p.previousElementSibling;
      if (p && p.tagName === 'TH') return cleanCell(textOf(p)).slice(0, 30);
    }
    const dd = el.closest && el.closest('dd');
    if (dd) {
      let p = dd.previousElementSibling;
      while (p && p.tagName !== 'DT') p = p.previousElementSibling;
      if (p && p.tagName === 'DT') return cleanCell(textOf(p)).slice(0, 30);
    }
    if (el.id && doc) {
      const lb = doc.querySelector('label[for="' + CSS.escape(el.id) + '"]');
      if (lb) return cleanCell(textOf(lb)).slice(0, 30);
    }
    return '';
  }
  function analyzeField(modalEl, targetEl) {
    if (!modalEl || !targetEl || targetEl.nodeType !== 1) return null;
    let frameIdx = -1, root = null;
    if (targetEl.ownerDocument === modalEl.ownerDocument) {
      if (!modalEl.contains(targetEl)) return null;
      root = modalEl;
    } else {
      const frames = [...modalEl.querySelectorAll('iframe')];
      frameIdx = frames.findIndex((f) => {
        try { return f.contentDocument === targetEl.ownerDocument; } catch (e) { return false; }
      });
      if (frameIdx < 0) return null;
      root = targetEl.ownerDocument.body || targetEl.ownerDocument.documentElement;
    }
    const rel = relPath(root, targetEl);
    if (!rel) return null;
    return {
      frameIdx,
      id: goodId(targetEl.id) ? targetEl.id : '',
      rel,
      label: findFieldLabel(targetEl),
      sample: cleanCell(fieldVal(targetEl)).slice(0, 40),
    };
  }
  function frameRootOf(fr) {
    const srcdoc = fr.getAttribute('srcdoc');
    if (srcdoc) {
      try {
        const d = new DOMParser().parseFromString(srcdoc, 'text/html');
        return d.body || d.documentElement;
      } catch (e) { return null; }
    }
    try { return fr.contentDocument && (fr.contentDocument.body || fr.contentDocument.documentElement); } catch (e) { return null; }
  }
  // ignoreLabel: 코멘트처럼 항목마다 앞 이름이 달라지는 칸은 이름이 달라도 경로로 찾은 칸을 그대로 쓴다.
  function resolveInRoot(root, spec, strictLabel, ignoreLabel) {
    if (!root || !spec) return null;
    if (spec.id) {
      const byId = root.id === spec.id ? root : root.querySelector('#' + CSS.escape(spec.id));
      if (byId && !(strictLabel && spec.label && findFieldLabel(byId) !== spec.label)) return byId;
    }
    const el = spec.rel ? resolvePath(root, spec.rel) : null;
    if (el && (ignoreLabel || !spec.label || findFieldLabel(el) === spec.label)) return el;
    if (spec.label) {
      for (const lb of root.querySelectorAll('th,dt,label')) {
        if (cleanCell(textOf(lb)) !== spec.label) continue;
        if (lb.tagName === 'TH' || lb.tagName === 'DT') {
          const want = lb.tagName === 'TH' ? 'TD' : 'DD';
          let nx = lb.nextElementSibling;
          while (nx && nx.tagName !== want) nx = nx.nextElementSibling;
          if (nx) return nx;
        } else if (lb.tagName === 'LABEL') {
          const fId = lb.getAttribute('for');
          const tgt = fId ? root.querySelector('#' + CSS.escape(fId)) : lb.nextElementSibling;
          if (tgt) return tgt;
        }
      }
    }
    return strictLabel && spec.label ? null : (el || null);
  }
  function extractField(node, spec, opts) {
    if (!node || !spec) return '';
    let root = node;
    if (spec.frameIdx >= 0) {
      const fr = node.querySelectorAll('iframe')[spec.frameIdx];
      root = fr ? frameRootOf(fr) : null;
      if (!root) return '';
    }
    const el = resolveInRoot(root, spec, !!(opts && opts.strictLabel));
    if (!el) return '';
    return opts && opts.multiline ? fieldText(el) : cleanCell(fieldVal(el));
  }
  function extractFields(node, cfg) {
    const f = (cfg && cfg.fields) || {};
    return {
      user: extractField(node, f.user),
      dept: extractField(node, f.dept),
      work: extractField(node, f.work, { multiline: true, strictLabel: true }),
    };
  }
  // 학습한 코멘트 칸이 "같은 모양이 반복되는 목록"의 한 항목이면 그 목록 전체를 범위로 본다(학습을 다시 하지 않아도 적용).
  // ① 같은 부모 아래 같은 태그이고 상태용이 아닌 클래스를 함께 가진 형제가 있고, 속 구조(자식 태그 나열)가 같은 것이 절반을 넘을 때 묶는다
  //   (LI·P 는 클래스가 없어도 됨. TD/TH 와 TH 가 있는 TR = 정보 표의 줄은 묶지 않음).
  //   코멘트 이름(CMT_RE)이 붙은 칸은 그 이름이 붙은 형제끼리만 묶는다(옆의 본문 영역이 섞이지 않게).
  // ② 항목 안쪽 칸이면 위로 최대 4단계까지 올라가 찾는다. 형제들 안에도 같은 모양의 칸이 있어야 한다.
  // ③ 묶을 형제가 없으면 가장 가까운 "코멘트" 이름의 바깥 영역 전체, 그것도 없으면 지정한 칸 하나.
  function cmtRange(el, root) {
    if (!el) return [];
    const keys = (x) => [...x.classList].filter((c) => !STATE_CLASS.test(c));
    const kin = (a, b) => {
      if (a.tagName !== b.tagName) return false;
      const ka = keys(a), kb = keys(b);
      if (!ka.length && !kb.length) return a.tagName === 'LI' || a.tagName === 'P';
      return ka.some((c) => kb.includes(c));
    };
    const ok = (x) => !/^(TD|TH|BODY|HTML)$/.test(x.tagName) && !(x.tagName === 'TR' && x.querySelector(':scope > th'));
    const sig = (x) => [...x.children].map((c) => c.tagName).join();
    const like = (x) => [...x.querySelectorAll(el.tagName)].some((c) => !keys(el).length || kin(el, c));
    let x = el;
    for (let up = 0; x && x !== root && up <= 4; up++, x = x.parentElement) {
      if (!ok(x) || !x.parentElement) continue;
      const named = isCmtNamed(x);
      const g = [...x.parentElement.children].filter((c) => ok(c) && kin(x, c) && (!named || isCmtNamed(c)));
      if (g.length < 2) continue;
      if (g.filter((c) => sig(c) === sig(x) && (up === 0 || like(c))).length * 2 > g.length) return g;
    }
    for (x = el; x && x !== root; x = x.parentElement) if (isCmtNamed(x)) return [x];
    return [el];
  }
  const CMT_RE = /cmt|comment|reply|댓글|코멘트/i;
  function isCmtNamed(el) {
    return CMT_RE.test(typeof el.className === 'string' ? el.className : '') || CMT_RE.test(typeof el.id === 'string' ? el.id : '');
  }
  // 지정한 코멘트 범위는 작은 스크롤 상자로 남기지 않고 펼쳐, 뷰어에서 모든 코멘트가 보이게 한다.
  function expandCmt(root, cfg, frameIdx) {
    const spec = cfg && cfg.fields && cfg.fields.cmt;
    if (!root || !spec || spec.frameIdx !== frameIdx) return;
    const open = (x) => {
      if (!/(auto|scroll)/.test(cssOf(x).overflowY)) return; // 붙일 때 목록이 숨겨져 있으면 크기가 0 이라 스타일로만 본다
      for (const [k, v] of [['max-height', 'none'], ['height', 'auto'], ['overflow-y', 'visible'], ['overflow-x', 'visible']]) x.style.setProperty(k, v, 'important');
    };
    for (const el of cmtRange(resolveInRoot(root, spec, false, true), root)) {
      [...el.querySelectorAll('*')].reverse().forEach(open);
      for (let x = el; x && x !== root; x = x.parentElement) open(x);
    }
  }
  const BLOCK_TAGS = new Set(['ADDRESS', 'ARTICLE', 'ASIDE', 'BLOCKQUOTE', 'DD', 'DETAILS', 'DIALOG', 'DIV', 'DL', 'DT', 'FIELDSET', 'FIGCAPTION', 'FIGURE', 'FOOTER', 'FORM', 'H1', 'H2', 'H3', 'H4', 'H5', 'H6', 'HEADER', 'HR', 'LI', 'MAIN', 'NAV', 'OL', 'P', 'PRE', 'SECTION', 'TABLE', 'TBODY', 'TD', 'TFOOT', 'TH', 'THEAD', 'TR', 'UL']);
  const SKIP_TAGS = new Set(['SCRIPT', 'STYLE', 'NOSCRIPT', 'TEMPLATE']);
  function joinLines(arr) {
    return arr.join('')
      .replace(/\r\n?/g, '\n')
      .split('\n')
      .map((l) => l.replace(/[\t \u00a0]+/g, ' ').trim())
      .filter(Boolean)
      .join('\n');
  }
  // 블록·br·tr 규칙대로 줄바꿈을 유지하며 글자 조각을 모은다.
  function collectLines(root, det, cmt, opts) {
    const o = opts || {};
    const walk = (n, inCmt, targetCmtEl, fDepth) => {
      if (!n) return;
      if (n.nodeType === 3) {
        (inCmt ? cmt : det).push(n.nodeValue);
        return;
      }
      if (n.nodeType !== 1) return;
      const tag = n.tagName;
      if (SKIP_TAGS.has(tag)) return;
      if (n.hasAttribute && n.hasAttribute('data-isv-ui')) return;
      const nowCmt = inCmt || (o.isCmt ? o.isCmt(n, targetCmtEl) : false);
      const buf = nowCmt ? cmt : det;
      if (tag === 'BR') { buf.push('\n'); return; }
      if (tag === 'INPUT') {
        const tp = (n.getAttribute('type') || '').toLowerCase();
        if (!/^(hidden|checkbox|radio|button|submit|reset|image|file)$/.test(tp)) {
          const v = n.value || n.getAttribute('value') || '';
          if (v) buf.push(v);
        }
        return;
      }
      if (tag === 'TEXTAREA') {
        const v = n.value || n.textContent || '';
        if (v) buf.push('\n', v, '\n');
        return;
      }
      if (tag === 'SELECT') {
        const opt = n.options && n.options[n.selectedIndex];
        const v = (opt && opt.textContent) || n.value || '';
        if (v) buf.push(v);
        return;
      }
      if (tag === 'IFRAME') {
        if (fDepth < 4) {
          const fInfo = o.frameInfo ? o.frameInfo(n) : null;
          const froot = fInfo ? fInfo.froot : frameRootOf(n);
          if (froot) {
            buf.push('\n');
            walk(froot, nowCmt, fInfo ? fInfo.hit : null, fDepth + 1);
            buf.push('\n');
          }
        }
        return;
      }
      const blk = BLOCK_TAGS.has(tag);
      if (blk) buf.push('\n');
      for (let ch = n.firstChild; ch; ch = ch.nextSibling) {
        walk(ch, nowCmt, targetCmtEl, fDepth);
      }
      if (blk) buf.push('\n');
    };
    walk(root, false, o.targetCmtEl || null, 0);
  }
  function fieldText(el) {
    if (!el) return '';
    if (el.tagName === 'INPUT' || el.tagName === 'TEXTAREA' || el.tagName === 'SELECT') {
      return joinLines([fieldVal(el)]);
    }
    const buf = [];
    collectLines(el, buf, buf);
    return joinLines(buf);
  }
  // 뷰어 복사본(shadow root, iframe srcdoc 포함)에서 상세 글자와 코멘트 글자를 분리한다.
  function readDetailTexts(sec, cfg) {
    const body = sec && sec.querySelector('.isv-body');
    const root = body && body.shadowRoot && body.shadowRoot.querySelector('[data-isv-root]');
    if (!root) return { detail: '', comment: '', hasBody: false };
    const cmtSpec = (cfg && cfg.fields && cfg.fields.cmt) || null;
    let matchedSpec = false;
    const cmtSet = new Set(); // 학습한 코멘트 범위(반복 목록이면 목록 전체)
    const specFrameEls = new Map();
    if (cmtSpec) {
      if (cmtSpec.frameIdx >= 0) {
        const fr = root.querySelectorAll('iframe')[cmtSpec.frameIdx];
        const froot = fr ? frameRootOf(fr) : null; // srcdoc 은 부를 때마다 새로 파싱하므로 이 froot 를 그대로 걷는다
        const hit = froot ? resolveInRoot(froot, cmtSpec, false, true) : null;
        if (hit) { matchedSpec = true; cmtRange(hit, froot).forEach((n) => cmtSet.add(n)); specFrameEls.set(cmtSpec.frameIdx, { froot, hit }); }
      } else {
        const hit = resolveInRoot(root, cmtSpec, false, true);
        if (hit) { matchedSpec = true; cmtRange(hit, root).forEach((n) => cmtSet.add(n)); }
      }
    }
    const det = [], cmt = [];
    const iframes = [...root.querySelectorAll('iframe')];
    iframes.forEach((fr, i) => { fr._isvFidx = i; });
    try {
      collectLines(root, det, cmt, {
        isCmt: (n) => (matchedSpec ? cmtSet.has(n) : isCmtNamed(n)),
        frameInfo: (n) => {
          const fidx = n._isvFidx;
          return fidx !== undefined ? specFrameEls.get(fidx) : null;
        },
      });
    } finally {
      iframes.forEach((fr) => { delete fr._isvFidx; });
    }
    const comment = joinLines(cmt);
    // 지정한 자리가 이 건에서 비어 있으면(모양이 다른 건) 이름으로 코멘트를 다시 찾는다
    if (matchedSpec && !comment) {
      const alt = readDetailTexts(sec, null);
      if (alt.comment) return Object.assign(alt, { cmtRange: true });
    }
    return { detail: joinLines(det), comment, hasBody: true, cmtRange: matchedSpec || !!(cmtSpec && comment) };
  }
  // 작업내용 정하는 순서: ① 학습한 작업내용 칸의 완료 작업 줄 → ② 상세 → ③ 코멘트(학습한 코멘트 범위가 있으면 자동, 없으면 체크했을 때만)
  //   → ④ 그래도 없으면 완료 표현이 없는 글을 그대로(학습한 작업내용 칸 → 학습한 코멘트 범위) 쓰고 asIs 로 표시. 모두 없으면 확인 필요.
  // 출처는 상세/코멘트/없음 셋 중 하나. auto: 학습한 코멘트 범위를 자동으로 본 경우(체크 칸 불필요).
  function resolveWork(sec, cfg) {
    const WL = globalThis.ISVWorklog;
    const base = { work: '', src: '없음', needCheck: false, cmtEmpty: false, hasBody: true, asIs: false, cut: false, auto: false };
    const learned = WL && WL.pickLearned ? cleanCell(WL.pickLearned(sec._workLearned)) : '';
    if (learned) return Object.assign(base, { work: learned, src: '상세' });
    const texts = readDetailTexts(sec, cfg);
    base.hasBody = texts.hasBody;
    const auto = !!(texts.hasBody && texts.cmtRange); // 학습한 코멘트 범위가 이 건에서 실제로 찾아짐
    base.auto = auto;
    base.needCheck = !auto;
    const detWork = WL && WL.findWork ? cleanCell(WL.findWork(texts.detail)) : '';
    if (detWork) return Object.assign(base, { work: detWork, src: '상세', needCheck: false });
    const useCmt = texts.hasBody && (auto || sec._wChk);
    if (useCmt) {
      // 학습한 범위는 처음 3건이 아니라 해당 줄을 모두 본다
      const info = auto && WL && WL.findWorkInfo ? WL.findWorkInfo(texts.comment) : { text: WL && WL.findWork ? WL.findWork(texts.comment) : '', cut: false };
      const cmtWork = cleanCell(info.text);
      if (cmtWork) return Object.assign(base, { work: cmtWork, src: '코멘트', cut: info.cut });
    }
    // 완료 표현이 없는 글: 범위 안의 쓸 만한 줄을 그대로(내용을 만들지 않음). 뜻은 사용자가 보고 확인한다.
    const rw = WL && WL.rangeWork ? WL.rangeWork(sec._workLearned) : { text: '' };
    if (cleanCell(rw.text)) return Object.assign(base, { work: cleanCell(rw.text), src: '상세', asIs: true, cut: rw.cut });
    if (auto) {
      const rc = WL && WL.rangeWork ? WL.rangeWork(texts.comment, { stripAuthor: true }) : { text: '' };
      if (cleanCell(rc.text)) return Object.assign(base, { work: cleanCell(rc.text), src: '코멘트', asIs: true, cut: rc.cut });
    }
    base.cmtEmpty = !!useCmt;
    return base;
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
    if (s.src) c.setAttribute('data-isv-src', s.src); // 상세 요청 학습용: 원래 주소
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
            const vr = c.closest('[data-isv-root]');
            if (vr) expandCmt(cd.body, viewer.cfg, [...vr.querySelectorAll('iframe')].indexOf(c));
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

  // ───────────────────────── 상세 요청 직접 받기(학습·요청) ─────────────────────────
  // 학습한 상세 요청(cfg.direct)으로 행의 상세 내용을 클릭 없이 받는다. 수집 단계에서의 사용은 따로 붙인다.
  const nrm = (t) => String(t || '').replace(/\s+/g, ' ').trim();
  // 줄 양끝의 기호(": ", "- " 등)를 뗀 글자: 화면 모양이 달라도 같은 내용인지 비교하기 위함
  const coreOf = (t) => nrm(t).replace(/^[^\p{L}\p{N}]+|[^\p{L}\p{N}]+$/gu, '');
  // 글자 줄 목록(글자 조각마다·줄바꿈마다). 창 안 iframe 은 srcdoc 안의 글자도 포함
  function nodeLines(root) {
    const out = [];
    const walk = (n) => {
      for (let c = n.firstChild; c; c = c.nextSibling) {
        if (c.nodeType === 3) {
          for (const s of String(c.nodeValue).split('\n')) { const t = nrm(s); if (t) out.push(t); }
        } else if (c.nodeType === 1) {
          if (c.tagName === 'SCRIPT' || c.tagName === 'STYLE') continue;
          if (c.tagName === 'IFRAME' && c.getAttribute('srcdoc')) {
            try { walk(new DOMParser().parseFromString(c.getAttribute('srcdoc'), 'text/html').body); } catch (e) { /* 무시 */ }
            continue;
          }
          walk(c);
        }
      }
    };
    walk(root);
    return out;
  }
  // 비교에 쓸 긴 줄(8자 이상, 최대 200줄, 중복 제거)
  function longLines(lines) {
    const set = new Set();
    for (const l of lines) { const c = coreOf(l); if (c.length >= 8) set.add(c); if (set.size >= 200) break; }
    return [...set];
  }
  function decodeBuf(buf, ctype) {
    const m = /charset\s*=\s*["']?([\w-]+)/i.exec(ctype || '');
    const cs = m ? m[1] : (/json/i.test(ctype || '') ? 'utf-8' : document.characterSet);
    try { return new TextDecoder(cs).decode(buf); } catch (e) { return new TextDecoder('utf-8').decode(buf); }
  }
  async function doFetch(method, url, headers, body) {
    // 응답이 없는 요청이 수집을 멈추지 않게 20초에서 끊는다(끊기면 실패 → 클릭 방식)
    const ac = new AbortController();
    const t = setTimeout(() => ac.abort(), 20000);
    const init = { method, headers, credentials: 'include', signal: ac.signal };
    if (body && !/^(GET|HEAD)$/i.test(method)) init.body = body;
    try {
      const res = await fetch(url, init);
      const ctype = res.headers.get('content-type') || '';
      return { status: res.status, ctype, text: decodeBuf(await res.arrayBuffer(), ctype) };
    } finally { clearTimeout(t); }
  }
  function parseJson(t) {
    const s = String(t || '').trim();
    if (!/^[{[]/.test(s)) return undefined;
    try { return JSON.parse(s); } catch (e) { return undefined; }
  }
  // 응답 글자 줄: JSON 이면 글자 값(줄바꿈으로 나눔, 태그가 섞인 값은 태그를 떼고), 아니면 HTML 로 읽은 글자
  function recLines(text) {
    const j = parseJson(text);
    if (j === undefined) return nodeLines(new DOMParser().parseFromString(String(text || ''), 'text/html').body);
    const out = [];
    const walk = (v, d) => {
      if (d > 12) return;
      if (typeof v === 'string') {
        let s = v;
        if (/<\/?[a-z][^>]*>/i.test(s)) s = new DOMParser().parseFromString(s, 'text/html').body.textContent;
        for (const l of String(s).split('\n')) { const t = nrm(l); if (t) out.push(t); }
      } else if (Array.isArray(v)) v.forEach((x) => walk(x, d + 1));
      else if (v && typeof v === 'object') Object.values(v).forEach((x) => walk(x, d + 1));
    };
    walk(j, 0);
    return out;
  }
  // 상세 창 복사본의 긴 줄 중 응답에 들어 있는 줄
  const matchedLines = (modalLong, text) => { const t = recLines(text).join(' '); return modalLong.filter((l) => t.includes(l)); };

  const FORBID_H = /^(cookie|host|origin|referer|user-agent|content-length|accept-encoding|connection|sec-.*|:.*)$/i;
  // 값이 <meta> 내용과 같은 헤더(csrf 등)는 {meta: 이름} 으로 두어 요청 때마다 다시 읽는다
  function keepHeaders(doc, hs) {
    const metas = [...doc.querySelectorAll('meta[content]')];
    const out = {};
    for (const [k, v] of Object.entries(hs || {})) {
      if (FORBID_H.test(k)) continue;
      const m = String(v).length >= 8 ? metas.find((e) => e.getAttribute('content') === String(v)) : null;
      out[k] = m ? { meta: m.getAttribute('name') || m.getAttribute('property') || m.httpEquiv } : String(v);
    }
    return out;
  }
  const safeDec = (s) => { try { return decodeURIComponent(String(s).replace(/\+/g, ' ')); } catch (e) { return String(s); } };
  const ID_RE_OK = /^[A-Za-z0-9_-]{1,80}$/;
  // 요청에서 "번호일 수 있는 값" 자리들: 쿼리 값·경로 구간·본문 항목. 각각 그 자리만 {{ID}} 로 바꾼 주소/본문을 함께 만든다.
  function idSlots(rec) {
    const out = [];
    let u;
    try { u = new URL(rec.url); } catch (e) { return out; }
    const base = u.origin + u.pathname;
    const qs = u.search ? u.search.slice(1).split('&') : [];
    qs.forEach((p, i) => {
      const eq = p.indexOf('=');
      const v = eq < 0 ? '' : safeDec(p.slice(eq + 1));
      if (!ID_RE_OK.test(v)) return;
      const parts = qs.slice(); parts[i] = p.slice(0, eq + 1) + '{{ID}}';
      out.push({ v, src: 'query', name: safeDec(p.slice(0, eq)), url: base + '?' + parts.join('&'), body: rec.body, bodyJson: false });
    });
    const segs = u.pathname.split('/');
    segs.forEach((sg, i) => {
      const v = safeDec(sg);
      if (!sg || !ID_RE_OK.test(v)) return;
      const parts = segs.slice(); parts[i] = '{{ID}}';
      out.push({ v, src: 'path', name: '구간' + i, url: u.origin + parts.join('/') + u.search, body: rec.body, bodyJson: false });
    });
    const body = rec.body || '';
    const j = parseJson(body);
    if (j !== undefined) {
      const leaves = [];
      const walk = (v, path) => {
        if (path.length > 8) return;
        if (typeof v === 'string' || typeof v === 'number') leaves.push([path, v]);
        else if (v && typeof v === 'object') Object.keys(v).forEach((k) => walk(v[k], path.concat(k)));
      };
      walk(j, []);
      for (const [path, v] of leaves) {
        if (!ID_RE_OK.test(String(v))) continue;
        const c = JSON.parse(body);
        let o = c;
        for (let i = 0; i < path.length - 1; i++) o = o[path[i]];
        o[path[path.length - 1]] = '{{ID}}';
        let t = JSON.stringify(c);
        if (typeof v === 'number') t = t.replace('"{{ID}}"', '{{ID}}');
        out.push({ v: String(v), src: 'body', name: String(path[path.length - 1]), url: rec.url, body: t, bodyJson: true });
      }
    } else if (body.indexOf('=') > 0) {
      const ps = body.split('&');
      ps.forEach((p, i) => {
        const eq = p.indexOf('=');
        const v = eq < 0 ? '' : safeDec(p.slice(eq + 1));
        if (!ID_RE_OK.test(v)) return;
        const parts = ps.slice(); parts[i] = p.slice(0, eq + 1) + '{{ID}}';
        out.push({ v, src: 'body', name: safeDec(p.slice(0, eq)), url: rec.url, body: parts.join('&'), bodyJson: false });
      });
    }
    return out;
  }
  // 템플릿의 {{ID}} 를 번호로 바꾼다. JSON 본문은 따옴표 있으면 글자, 없으면 숫자 그대로
  function fillTmpl(t, id, json) {
    if (json) return t.replace(/"\{\{ID\}\}"|\{\{ID\}\}/g, (m) => (m[0] === '"' ? JSON.stringify(id) : id));
    return t.replace(/\{\{ID\}\}/g, () => encodeURIComponent(id));
  }
  const reEsc = (s) => s.replace(/[.*+?^${}()|[\]\\/]/g, '\\$&');
  // 행 HTML 에서 값 v 가 통째로(긴 영숫자 덩어리 안이 아닌) 나오는 위치들
  function tokenPos(html, v) {
    const pos = [];
    const ok = (c) => !c || !/[A-Za-z0-9_-]/.test(c);
    for (let i = html.indexOf(v); i >= 0 && pos.length < 8; i = html.indexOf(v, i + 1)) {
      if (ok(html[i - 1]) && ok(html[i + v.length])) pos.push(i);
    }
    return pos;
  }
  // 행 HTML 에서 번호를 뽑는 정규식들(앞 25·10·5글자 × 뒤 3·1·0글자). 1번 행은 v, 2·3번 행은 서로 다른 다른 값이 나와야 통과
  function idRegexes(htmls, v) {
    const out = [];
    const lit = (s) => s.split(v).map(reEsc).join('[A-Za-z0-9_-]+');
    for (const i of tokenPos(htmls[0], v)) {
      for (const L of [25, 10, 5]) {
        const left = htmls[0].slice(Math.max(0, i - L), i);
        if (!left) continue;
        for (const R of [3, 1, 0]) {
          const right = htmls[0].slice(i + v.length, i + v.length + R);
          let re;
          try { re = new RegExp(lit(left) + '([A-Za-z0-9_-]+)' + lit(right)); } catch (e) { continue; }
          const m = htmls.map((h) => re.exec(h));
          if (!m[0] || m[0][1] !== v) continue;
          const got = m.slice(1).map((x) => x && x[1]);
          if (got.some((x) => !x) || new Set([v].concat(got)).size !== got.length + 1) continue;
          if (!out.includes(re.source)) out.push(re.source);
        }
      }
    }
    return out;
  }
  function idOf(d, html) {
    try { const m = new RegExp(d.idRe).exec(html); return m ? m[1] : ''; } catch (e) { return ''; }
  }
  // JSON 값을 표 모양으로(키 → 값, 객체 배열은 표, 긴 글은 줄바꿈 유지)
  function jsonNode(doc, v, d) {
    const el = (t, s) => { const e = doc.createElement(t); if (s) e.style.cssText = s; return e; };
    const cell = 'border:1px solid #ddd;padding:4px 8px;vertical-align:top;text-align:left';
    if (v === null || typeof v !== 'object' || d > 8) {
      const x = el('div', 'white-space:pre-wrap');
      x.textContent = v === null ? '' : typeof v === 'object' ? JSON.stringify(v) : String(v);
      return x;
    }
    if (Array.isArray(v) && !(v.length && v.every((x) => x && typeof x === 'object' && !Array.isArray(x)))) {
      const w = el('div');
      for (const x of v) w.appendChild(jsonNode(doc, x, d + 1));
      return w;
    }
    const tb = el('table', 'border-collapse:collapse;width:100%');
    if (Array.isArray(v)) {
      const keys = [...new Set(v.flatMap((x) => Object.keys(x)))];
      const hr = tb.appendChild(el('tr'));
      for (const k of keys) { const th = hr.appendChild(el('th', cell)); th.textContent = k; }
      for (const x of v) {
        const tr = tb.appendChild(el('tr'));
        for (const k of keys) tr.appendChild(el('td', cell)).appendChild(jsonNode(doc, x[k] === undefined ? '' : x[k], d + 1));
      }
    } else {
      for (const [k, x] of Object.entries(v)) {
        const tr = tb.appendChild(el('tr'));
        const th = tr.appendChild(el('th', cell + ';width:110px')); th.textContent = k;
        tr.appendChild(el('td', cell)).appendChild(jsonNode(doc, x, d + 1));
      }
    }
    return tb;
  }
  // 받은 응답 → 뷰어에 넣을 노드: 학습 때 만든 뼈대(상세 창 복사본에서 내용 자리만 비운 것)의 자리에 응답을 채운다
  function directNode(d, text, url, doc) {
    let root = null, slot = null;
    if (d.skeleton) {
      const t = doc.createElement('template');
      t.innerHTML = d.skeleton;
      root = t.content.firstElementChild;
      slot = root && (root.hasAttribute('data-isv-slot') ? root : root.querySelector('[data-isv-slot]'));
    }
    if (!root || !slot) root = slot = doc.createElement('div');
    slot.removeAttribute('data-isv-slot');
    if (d.ctype === 'json') {
      const j = parseJson(text);
      if (j === undefined) return null;
      slot.appendChild(jsonNode(doc, j, 0));
      return root;
    }
    if (slot.tagName === 'IFRAME') {
      slot.removeAttribute('src');
      slot.setAttribute('sandbox', 'allow-same-origin');
      slot.srcdoc = '<!DOCTYPE html><base href="' + String(url).replace(/"/g, '%22') + '">' + text;
      return root;
    }
    const p = new DOMParser().parseFromString(String(text), 'text/html');
    for (const e of p.querySelectorAll('script,base')) e.remove();
    for (const e of p.querySelectorAll('*')) {
      for (const a of [...e.attributes]) {
        if (/^on/i.test(a.name) || (/^(href|src|action|formaction|xlink:href)$/i.test(a.name) && /^\s*javascript:/i.test(a.value))) e.removeAttribute(a.name);
      }
    }
    slot.append(...p.body.childNodes);
    return root;
  }
  // 번호를 알 때 요청해 노드를 만든다
  async function directGet(d, id, doc) {
    try {
      const hd = {};
      for (const [k, v] of Object.entries(d.headers || {})) {
        if (v && typeof v === 'object') {
          const m = v.meta && doc.querySelector('meta[name="' + CSS.escape(v.meta) + '"],meta[property="' + CSS.escape(v.meta) + '"]');
          if (m) hd[k] = m.getAttribute('content') || '';
        } else hd[k] = v;
      }
      const url = fillTmpl(d.url, id, false);
      const r = await doFetch(d.method, url, hd, d.body ? fillTmpl(d.body, id, d.bodyJson) : '');
      if (r.status < 200 || r.status >= 300) return { fail: 'HTTP ' + r.status };
      const node = directNode(d, r.text, url, doc);
      if (!node) return { fail: '응답을 읽지 못함' };
      return { node, id, text: nodeLines(node).join(' ') };
    } catch (e) { return { fail: '요청 실패' }; }
  }
  // 행(rowEl)의 상세를 직접 받는다. 반환: {node, id, text} | {fail: 이유}
  async function directFetch(d, rowEl, doc, idOverride) {
    const id = idOverride || idOf(d, rowEl.outerHTML);
    if (!id) return { fail: '행에서 번호를 읽지 못함' };
    return directGet(d, id, doc || document);
  }

  // 붙여넣은 "Copy as fetch" 글자 → {method,url,headers,body}. 못 읽으면 null
  function parsePastedFetch(text) {
    const m = /fetch\(\s*("(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*')\s*(?:,\s*(\{[\s\S]*\}))?\s*\)\s*;?\s*$/.exec(String(text || '').trim());
    if (!m) return null;
    try {
      const url = new URL(m[1][0] === '"' ? JSON.parse(m[1]) : m[1].slice(1, -1), location.href).href;
      const o = m[2] ? JSON.parse(m[2]) : {};
      return { method: String(o.method || 'GET').toUpperCase(), url, headers: o.headers && typeof o.headers === 'object' ? o.headers : {}, body: typeof o.body === 'string' ? o.body : '' };
    } catch (e) { return null; }
  }

  const dlearn = {
    busy: false,
    // text 가 있으면 붙여넣은 요청으로, 없으면 자동으로 배운다. 목록이 이 프레임에 없으면 아무 것도 하지 않는다.
    async run(text) {
      if (this.busy) return '';
      const cfg = await findCfg();
      if (!cfg) return '';
      this.busy = true;
      let msg;
      status('상세 요청을 학습하는 중… (1번 행을 열어 봅니다)');
      try { msg = await this.learn(cfg, text); } catch (e) { msg = '상세 요청 학습 중 오류가 났습니다: ' + ((e && e.message) || '알 수 없음'); }
      this.busy = false;
      status(msg);
      broadcast({ cmd: 'direct-state' });
      return msg;
    },
    async learn(cfg, text) {
      const rows0 = findRows(document, cfg);
      if (rows0.length < 2) return '목록 행이 2건 이상 보여야 학습할 수 있습니다.';
      const htmls = rows0.slice(0, 3).map((r) => r.outerHTML);
      const texts = rows0.slice(0, 3).map((r) => textOf(r));
      const toks = texts.map((t) => rowToken(t));
      const pasted = text != null ? parsePastedFetch(text) : null;
      if (text != null && !pasted) return '붙여넣은 내용을 읽지 못했습니다';
      const state = { stopped: false, closeFails: 0, paused: false };
      const tm = await getTimeoutMs();
      // 1) 1번 행을 열면서 요청을 기록
      const recs = [];
      const onData = (e) => { try { recs.push(...JSON.parse(e.detail)); } catch (e2) { /* 무시 */ } };
      document.addEventListener('isv-rec-data', onData);
      document.dispatchEvent(new CustomEvent('isv-rec-start'));
      let res;
      try { res = await captureRow(document, cfg, rows0[0], '', tm, state, texts[0]); await sleep(400); }
      finally { document.dispatchEvent(new CustomEvent('isv-rec-stop')); document.removeEventListener('isv-rec-data', onData); }
      if (!res.node) return '상세 창을 열지 못했습니다: ' + res.error;
      const mc = res.node;
      const modalLong = longLines(nodeLines(mc));
      // 상세 창 안 iframe 은 주소 요청을 기록기가 못 보므로, 원래 주소를 직접 받아 기록으로 더한다
      for (const f of [...mc.querySelectorAll('iframe[data-isv-src]')].slice(0, 3)) {
        try {
          const url = new URL(f.getAttribute('data-isv-src'), location.href).href;
          const r = await doFetch('GET', url, {}, '');
          recs.push({ method: 'GET', url, headers: {}, body: '', status: r.status, ctype: r.ctype, text: r.text });
        } catch (e) { /* 무시 */ }
      }
      // 2) 상세 요청 고르기
      let pick = null, score = 0;
      if (pasted) {
        const same = recs.find((r) => r.method === pasted.method && r.url === pasted.url);
        let t = same ? same.text : null;
        if (t === null) {
          try {
            const r = await doFetch(pasted.method, pasted.url, keepHeaders(document, pasted.headers), pasted.body);
            if (r.status < 200 || r.status >= 300) return '붙여넣은 요청을 보내 봤지만 실패했습니다(HTTP ' + r.status + ')';
            t = r.text;
          } catch (e) { return '붙여넣은 요청을 보내 보지 못했습니다'; }
        }
        pick = { method: pasted.method, url: pasted.url, headers: pasted.headers, body: pasted.body, text: t };
        score = matchedLines(modalLong, t).length;
        if (score < 3 && score < modalLong.length * 0.5) return '직접 받은 내용이 상세 창과 다릅니다(일부만 옴: ' + Math.round(modalLong.length ? score * 100 / modalLong.length : 0) + '%)';
      } else {
        for (const r of recs) {
          if (r.status < 200 || r.status >= 300 || !r.text) continue;
          const s = matchedLines(modalLong, r.text).length;
          if (s > score || (s === score && pick && r.text.length > pick.text.length)) { pick = r; score = s; }
        }
        if (!pick || (score < 3 && score < modalLong.length * 0.5)) return '요청을 찾지 못했습니다(상세 창이 주소 요청 없이 그려짐)';
      }
      // 3) 번호 찾기: 요청 값 중 1번 행 HTML 에 통째로 나오고, 2·3번 행에서는 다른 값이 뽑히는 자리
      const combos = [];
      for (const sl of idSlots(pick)) {
        for (const re of idRegexes(htmls, sl.v)) combos.push(Object.assign({ idRe: re }, sl));
      }
      if (!combos.length) return '목록 행에서 번호를 찾지 못했습니다(행에 번호가 없음)';
      combos.sort((a, b) => (a.src === 'path') - (b.src === 'path'));
      // 4) 상세 창 복사본의 내용 자리(slot)와 뼈대
      const M = matchedLines(modalLong, pick.text);
      if (!M.length) return '직접 받은 내용이 상세 창과 다릅니다(일부만 옴: 0%)';
      const has = (el) => { const t = nodeLines(el).join(' '); return M.filter((l) => t.includes(l)).length >= Math.ceil(M.length * 0.8); };
      const path = [];
      for (let cur = mc; ;) {
        const k = [...cur.children].findIndex(has);
        if (k < 0) break;
        path.push(k); cur = cur.children[k];
      }
      const m2 = mc.cloneNode(true);
      let slot = m2;
      for (const k of path) slot = slot.children[k];
      slot.textContent = '';
      slot.removeAttribute('srcdoc');
      slot.setAttribute('data-isv-slot', '1');
      let skeleton = m2.outerHTML;
      if (skeleton.length > 200 * 1024) skeleton = '';
      // 5) 확인용으로 2번(·3번) 행도 클릭으로 열어 둔다
      const want = rows0.length >= 3 ? [1, 2] : [1];
      const clicked = [];
      let prev = res.sig;
      for (const i of want) {
        const r2 = await captureRow(document, cfg, () => findRows(document, cfg)[i], prev, tm, state, texts[i]);
        if (!r2.node) return '확인용 ' + (i + 1) + '번 행을 열지 못했습니다: ' + r2.error;
        prev = r2.sig;
        clicked.push(longLines(nodeLines(r2.node)));
      }
      // 6) 후보를 하나씩 직접 요청해 맞춰 본다. 실패 중 가장 쓸 만한 이유(일부만 옴 > 번호 없음 > 요청 실패)를 남긴다.
      const headers = keepHeaders(document, pick.headers);
      const isJson = parseJson(pick.text) !== undefined;
      let bestFail = null; // {rank, pct, msg}
      const note = (rank, pct, msg) => { if (!bestFail || rank > bestFail.rank || (rank === bestFail.rank && pct > bestFail.pct)) bestFail = { rank, pct, msg }; };
      for (const c of combos.slice(0, 6)) {
        const d = { method: pick.method, url: c.url, body: c.body, bodyJson: c.bodyJson, headers, idRe: c.idRe, idSrc: c.src, idName: c.name, ctype: isJson ? 'json' : 'html', skeleton, learnedAt: new Date().toISOString() };
        let minPct = 1, bad = '';
        for (let k = 0; k < want.length && !bad; k++) {
          const i = want[k];
          const id = idOf(d, htmls[i]);
          const r = id ? await directGet(d, id, document) : { fail: '번호' };
          if (r.fail) { note(1, 0, '직접 요청이 실패했습니다(' + r.fail + ')'); bad = 'x'; break; }
          if (toks[i] && !alnum(r.text).includes(toks[i])) { note(2, 0, '직접 받은 내용에 이 행의 번호가 없습니다(다른 건이 온 듯함)'); bad = 'x'; break; }
          const lines = clicked[k];
          const hit = lines.filter((l) => r.text.includes(l)).length;
          const pct = lines.length ? hit / lines.length : 1;
          if (pct < 0.9) { note(3, pct, '직접 받은 내용이 상세 창과 다릅니다(일부만 옴: ' + Math.round(pct * 100) + '%)'); bad = 'x'; break; }
          minPct = Math.min(minPct, pct);
        }
        if (bad) continue;
        const s = await loadStore();
        let saved = false;
        for (const c0 of Object.values(s.paths)) if (c0.path === cfg.path && c0.learnedAt === cfg.learnedAt) { c0.direct = d; saved = true; }
        if (!saved) return '학습한 설정을 찾지 못해 저장하지 못했습니다.';
        await saveStore(s);
        let up = '';
        try { up = new URL(d.url).pathname.replace(/%7B%7BID%7D%7D/gi, '{번호}'); } catch (e) { up = ''; }
        return '상세 요청을 배웠습니다: ' + d.method + ' ' + up + ' · 번호 위치 ' + d.idSrc + ' ' + d.idName + ' · 확인 ' + want.length + '건 일치';
      }
      return bestFail ? bestFail.msg : '요청을 찾지 못했습니다(상세 창이 주소 요청 없이 그려짐)';
    },
  };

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
  // 쪽 번호표 k 에 해당하는 주소(동시 수집용)
  function urlForLabel(url, nx, k) {
    const u = new URL(url);
    u.searchParams.set(nx.param, String(nx.first + (k - 1) * nx.delta));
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
  function findBySnippet(doc, sn, scopeEl) {
    if (sn.kind === 'css') {
      const list = qa(doc, sn.sel).filter((e) => !isOurs(e) && (!scopeEl || scopeEl.contains(e)));
      const el = list.find(isVisible) || list[0];
      return el ? { el, score: 100 } : null;
    }
    if (sn.kind === 'xpath') {
      try {
        const n = doc.evaluate(sn.xp, doc, null, XPathResult.FIRST_ORDERED_NODE_TYPE, null).singleNodeValue;
        return n && n.nodeType === 1 && !isOurs(n) && (!scopeEl || scopeEl.contains(n)) ? { el: n, score: 100 } : null;
      } catch (e) { return null; }
    }
    const S = sn.el;
    const tag = S.tagName;
    if (S.id) {
      const byId = doc.getElementById(S.id);
      if (byId && byId.tagName === tag && !isOurs(byId) && (!scopeEl || scopeEl.contains(byId))) return { el: byId, score: 100 };
    }
    const sCls = [...S.classList].filter((c) => !STATE_CLASS.test(c));
    const attrs = [...S.attributes].filter((x) => !/^(id|class|style)$/i.test(x.name));
    const sText = normText(S.textContent);
    const sKids = S.children.length;
    let cands = [...(scopeEl || doc).getElementsByTagName(tag)].filter((c) => !isOurs(c));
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

  // ───────────────────────── 검색 영역 찾기·조작 ─────────────────────────
  function isTextInput(el) {
    if (!el || el.nodeType !== 1 || isOurs(el) || !isVisible(el)) return false;
    if (el.tagName === 'TEXTAREA') return true;
    if (el.tagName === 'INPUT') {
      const tp = (el.getAttribute('type') || 'text').toLowerCase();
      return /^(text|search|number|tel)$/.test(tp);
    }
    return false;
  }
  function pickSearchInput(t) {
    if (!t || t.nodeType !== 1 || isOurs(t)) return null;
    if (isTextInput(t)) return t;
    if (t.tagName === 'LABEL' && t.htmlFor) {
      const lb = t.ownerDocument.getElementById(t.htmlFor);
      if (isTextInput(lb)) return lb;
    }
    const inside = [...t.querySelectorAll('input,textarea')].filter(isTextInput);
    return inside.length === 1 ? inside[0] : null;
  }
  function btnTextOf(el) {
    return (textOf(el) || el.value || el.title || el.getAttribute('aria-label') || '').trim();
  }
  // 학습한 검색 입력 칸과 [조회] 버튼을 현재 문서에서 찾는다(id → 유일한 sel → name/버튼 글자 → selNth).
  function resolveSearch(doc, cfg) {
    const sr = cfg && cfg.search;
    if (!sr || !sr.input) return null;
    const si = sr.input;
    let input = null;
    if (si.id) {
      const byId = doc.getElementById(si.id);
      if (isTextInput(byId)) input = byId;
    }
    if (!input && si.sel) {
      const list = qa(doc, si.sel).filter(isTextInput);
      if (list.length === 1) input = list[0];
    }
    if (!input && si.name) {
      const byName = qa(doc, 'input[name="' + CSS.escape(si.name) + '"],textarea[name="' + CSS.escape(si.name) + '"]').filter(isTextInput);
      if (byName.length === 1) input = byName[0];
      else if (byName.length > 1) {
        input = (si.ph && byName.find((e) => (e.getAttribute('placeholder') || '') === si.ph)) || byName[0];
      }
    }
    if (!input && si.ph) {
      const byPh = qa(doc, 'input,textarea').filter((e) => isTextInput(e) && (e.getAttribute('placeholder') || '') === si.ph);
      if (byPh.length === 1) input = byPh[0];
    }
    if (!input && si.selNth) {
      input = qa(doc, si.selNth).find(isTextInput) || null;
    }
    if (!input) return null;
    if (sr.btn === null || sr.btn === undefined) return { input, btn: null };
    const sb = sr.btn;
    let btn = null;
    if (sb.sel && sb.sel.startsWith('#') && !/[\s>+~]/.test(sb.sel)) {
      const byId = q(doc, sb.sel);
      if (byId && !isOurs(byId) && isVisible(byId)) btn = byId;
    }
    if (!btn && sb.sel) {
      const list = qa(doc, sb.sel).filter((e) => !isOurs(e) && isVisible(e));
      if (list.length === 1) btn = list[0];
    }
    if (!btn && sb.text) {
      const cands = qa(doc, 'a,button,input[type=button],input[type=submit],[onclick],[role=button]')
        .filter((e) => !isOurs(e) && isVisible(e) && btnTextOf(e) === sb.text);
      if (cands.length === 1) btn = cands[0];
      else if (cands.length > 1) {
        btn = (sb.sel && cands.find((e) => { try { return e.matches(sb.sel); } catch (er) { return false; } })) || cands[0];
      }
    }
    if (!btn && sb.selNth) {
      btn = qa(doc, sb.selNth).find((e) => !isOurs(e) && isVisible(e)) || null;
    }
    if (!btn) return null;
    return { input, btn };
  }
  function setInputVal(el, val) {
    const w = el.ownerDocument.defaultView;
    const proto = el.tagName === 'TEXTAREA' ? w.HTMLTextAreaElement.prototype : w.HTMLInputElement.prototype;
    const setter = Object.getOwnPropertyDescriptor(proto, 'value');
    if (setter && setter.set) setter.set.call(el, val);
    else el.value = val;
    el.dispatchEvent(new w.Event('input', { bubbles: true }));
    el.dispatchEvent(new w.Event('change', { bubbles: true }));
    el.dispatchEvent(new w.KeyboardEvent('keyup', { bubbles: true }));
  }
  // 지금 화면의 조회 조건(기간·상태 등)을 숨은 화면에 그대로 옮긴다. 번호 칸(skip)과 목록 안의 칸은 뺀다.
  function copyConditions(from, to, cfg, skip) {
    const SKIP = /^(hidden|password|file|button|submit|reset|image)$/i;
    const collect = (doc) => {
      const rows = findRows(doc, cfg), m = new Map(), seen = {};
      for (const e of doc.querySelectorAll('input,select,textarea')) {
        if (isOurs(e) || SKIP.test(e.type || '') || rows.some((r) => r.contains(e))) continue;
        let k = e.id ? '#' + e.id : '';
        if (!k) {
          if (!e.name) continue;
          k = e.name + '|' + e.type + '|' + (/^(radio|checkbox)$/.test(e.type) ? e.value : '');
          seen[k] = (seen[k] || 0) + 1;
          k += '|' + seen[k];
        }
        if (!m.has(k)) m.set(k, e);
      }
      return m;
    };
    const dst = collect(to), w = to.defaultView;
    for (const [k, e] of collect(from)) {
      const x = dst.get(k);
      if (!x || x === skip || x.tagName !== e.tagName || x.type !== e.type) continue;
      try {
        if (/^(radio|checkbox)$/.test(e.type)) {
          if (x.checked === e.checked) continue;
          x.checked = e.checked;
        } else if (e.type === 'select-multiple') {
          const on = new Set([...e.selectedOptions].map((o) => o.value));
          if ([...x.options].every((o) => o.selected === on.has(o.value))) continue;
          for (const o of x.options) o.selected = on.has(o.value);
        } else {
          if (x.value === e.value) continue;
          if (e.tagName === 'SELECT' && ![...x.options].some((o) => o.value === e.value)) x.add(new w.Option(textOf(e.selectedOptions[0]), e.value));
          const proto = e.tagName === 'SELECT' ? w.HTMLSelectElement : e.tagName === 'TEXTAREA' ? w.HTMLTextAreaElement : w.HTMLInputElement;
          Object.getOwnPropertyDescriptor(proto.prototype, 'value').set.call(x, e.value);
        }
        x.dispatchEvent(new w.Event('change', { bubbles: true }));
      } catch (er) { /* 이 칸은 건너뜀 */ }
    }
  }
  function pressEnter(el) {
    const w = el.ownerDocument.defaultView;
    const ko = { key: 'Enter', code: 'Enter', keyCode: 13, which: 13, bubbles: true, cancelable: true };
    el.dispatchEvent(new w.KeyboardEvent('keydown', ko));
    el.dispatchEvent(new w.KeyboardEvent('keypress', ko));
    el.dispatchEvent(new w.KeyboardEvent('keyup', ko));
  }

  // ───────────────────────── 학습 ─────────────────────────
  const FIELD_STEPS = ['user', 'dept', 'work', 'cmt'];
  const FIELD_NAMES = { user: '사용자이름', dept: '부서', work: '작업내용', cmt: '코멘트 영역' };
  const MSG = {
    click: {
      row: '1/10 단계: 목록에서 첫 번째 인시던트를 평소처럼 클릭하세요.',
      modal: '2/10 단계: 열린 상세 창 안에 마우스를 올리세요. 파란 테두리가 상세 창 전체(본문+코멘트)를 감싸면 클릭하세요. 키보드 ↑ 더 넓게 / ↓ 더 좁게',
      user: '3/10 단계: 상세 창에서 [사용자이름] 항목을 클릭하세요. (↑ 더 넓게 / ↓ 더 좁게, 없으면 [건너뛰기])',
      dept: '4/10 단계: 상세 창에서 [부서] 항목을 클릭하세요. (↑ 더 넓게 / ↓ 더 좁게, 없으면 [건너뛰기])',
      work: '5/10 단계: 상세 창에서 [작업내용] 항목을 클릭하세요. (↑ 더 넓게 / ↓ 더 좁게, 없으면 [건너뛰기])',
      cmt: '6/10 단계: 상세 창에서 [코멘트 영역]을 클릭하세요. 코멘트가 여러 개면 한 개만 눌러도 같은 모양 전체를 범위로 봅니다. (↑ 더 넓게 / ↓ 더 좁게, 없으면 [건너뛰기])',
      close: '7/10 단계: 상세 창의 닫기 버튼(X 또는 닫기)을 클릭하세요. Esc 키로만 닫히면 패널의 [Esc로 닫힘]을 누르세요.',
      next: '8/10 단계: 목록 아래 페이지 번호 "2"를 클릭하세요(실제로 이동하지 않습니다). 다음 페이지가 없으면 [건너뛰기].',
      sin: '9/10 단계: 검색 영역의 [인시던트 번호 입력 칸]을 클릭하세요(실제로 입력·조회하지 않습니다). 사용하지 않으면 [건너뛰기].',
      sbtn: '10/10 단계: 검색 영역의 [조회] 버튼을 클릭하세요(실제로 조회하지 않습니다). 엔터로 조회하면 [건너뛰기].',
    },
    paste: {
      row: '1/10 단계 (HTML 붙여넣기): F12 → 요소 선택(Ctrl+Shift+C) → 첫 번째 인시던트 제목 클릭 → Elements 에서 선택된 줄 우클릭 → Copy → Copy outerHTML → 아래 칸에 붙여넣기. 확장이 그 요소를 찾아 대신 클릭합니다.',
      modal: '2/10 단계 (HTML 붙여넣기): 상세 창이 열렸습니다. Elements 에서 상세 창 전체(본문+코멘트를 감싸는 바깥 요소)를 Copy outerHTML 해서 붙여넣으세요. (마우스로 지정해도 됩니다)',
      user: '3/10 단계 (HTML 붙여넣기): 상세 창에서 [사용자이름] 요소를 Copy outerHTML 해서 붙여넣으세요. (직접 클릭해도 됩니다, 없으면 [건너뛰기])',
      dept: '4/10 단계 (HTML 붙여넣기): 상세 창에서 [부서] 요소를 Copy outerHTML 해서 붙여넣으세요. (직접 클릭해도 됩니다, 없으면 [건너뛰기])',
      work: '5/10 단계 (HTML 붙여넣기): 상세 창에서 [작업내용] 요소를 Copy outerHTML 해서 붙여넣으세요. (직접 클릭해도 됩니다, 없으면 [건너뛰기])',
      cmt: '6/10 단계 (HTML 붙여넣기): 상세 창에서 [코멘트 영역] 요소를 Copy outerHTML 해서 붙여넣으세요. (직접 클릭해도 됩니다, 없으면 [건너뛰기])',
      close: '7/10 단계 (HTML 붙여넣기): 상세 창의 닫기 버튼 요소를 Copy outerHTML 해서 붙여넣으세요. 확장이 대신 눌러 창을 닫습니다. Esc 로만 닫히면 [Esc로 닫힘].',
      next: '8/10 단계 (HTML 붙여넣기): 목록 아래 페이지 번호 "2" 요소를 Copy outerHTML 해서 붙여넣으세요. 페이지는 이동하지 않습니다. 다음 페이지가 없으면 [건너뛰기].',
      sin: '9/10 단계 (HTML 붙여넣기): 검색 영역의 [인시던트 번호 입력 칸] 요소를 Copy outerHTML 해서 붙여넣으세요. (직접 클릭해도 됩니다, 없으면 [건너뛰기])',
      sbtn: '10/10 단계 (HTML 붙여넣기): 검색 영역의 [조회] 버튼 요소를 Copy outerHTML 해서 붙여넣으세요. (직접 클릭해도 됩니다, 엔터로 조회하면 [건너뛰기])',
    },
  };

  const learn = {
    active: false, step: null, tmp: null, hl: null, cands: null, idx: 0, lastTarget: null, mode: 'click',
    fieldsOnly: false, searchOnly: false, openedForFields: false, targetCfg: null, busy: false, frameWins: [], frameLoads: [],
    msg(step) {
      const t = (MSG[this.mode] || MSG.click)[step];
      if (this.fieldsOnly) {
        const map = { user: '1/4 단계', dept: '2/4 단계', work: '3/4 단계', cmt: '4/4 단계' };
        return map[step] ? t.replace(/^\d+\/10 단계/, map[step]) : t;
      }
      if (this.searchOnly) {
        const map = { sin: '1/2 단계', sbtn: '2/2 단계' };
        return map[step] ? t.replace(/^\d+\/10 단계/, map[step]) : t;
      }
      return t;
    },
    bindEvents() {
      this.onClick = (e) => this.click(e);
      this.onMove = (e) => this.move(e);
      this.onKey = (e) => this.key(e);
      this.onDbl = (e) => { if (this.tmp && this.tmp.rowEl && this.tmp.rowEl.contains(e.target)) this.tmp.row.dbl = true; };
      // window 캡처 단계: 페이지가 document 에서 이벤트를 막아도 먼저 받는다
      window.addEventListener('click', this.onClick, true);
      window.addEventListener('mousemove', this.onMove, true);
      window.addEventListener('keydown', this.onKey, true);
      window.addEventListener('dblclick', this.onDbl, true);
    },
    start(mode) {
      this.stop();
      this.active = true;
      this.mode = mode === 'paste' ? 'paste' : 'click';
      this.step = 'row';
      this.tmp = {};
      this.bindEvents();
      if (IS_TOP) status(this.msg('row'));
    },
    async startFields(mode) {
      if (this.busy) return;
      const cfg = await findCfg();
      if (!cfg) return;
      this.busy = true;
      let modal = findModal(document, cfg);
      let opened = false;
      if (!modal) {
        const rows = findRows(document, cfg);
        if (!rows.length) {
          this.busy = false;
          status('목록에서 행을 찾지 못했습니다.');
          broadcast({ cmd: 'learn-done' });
          return;
        }
        status('항목 학습을 위해 첫 번째 상세 창을 여는 중…');
        fire(clickTargetOf(rows[0], cfg), cfg.row.dbl);
        opened = true;
        const tm = await getTimeoutMs();
        const t0 = Date.now();
        while (Date.now() - t0 < tm) {
          await sleep(150);
          const m = findModal(document, cfg);
          if (m && framesReady(m)) {
            const sig = modalSig(m);
            if (sig && !isLoading(m, sig, {})) {
              await sleep(450);
              modal = findModal(document, cfg);
              break;
            }
          }
        }
        if (!modal) modal = findModal(document, cfg);
      }
      this.busy = false;
      if (!modal) {
        status('상세 창을 열지 못했습니다. 먼저 [학습] 또는 [진단]을 확인하세요.');
        broadcast({ cmd: 'learn-done' });
        return;
      }
      this.stop();
      this.active = true;
      this.fieldsOnly = true;
      this.openedForFields = opened;
      this.targetCfg = cfg;
      this.mode = mode === 'paste' ? 'paste' : 'click';
      this.step = 'user';
      this.tmp = { modalEl: modal, fields: {} };
      this.bindEvents();
      this.attachModalFrames();
      status(this.msg('user'));
    },
    async startSearch(mode) {
      if (this.busy) return;
      const cfg = await findCfgLoose();
      if (!cfg) return;
      this.stop();
      this.active = true;
      this.searchOnly = true;
      this.targetCfg = cfg;
      this.mode = mode === 'paste' ? 'paste' : 'click';
      this.step = 'sin';
      this.tmp = { search: {} };
      this.bindEvents();
      status(this.msg('sin'));
    },
    stop() {
      if (!this.active) return;
      this.active = false;
      this.fieldsOnly = false;
      this.searchOnly = false;
      this.openedForFields = false;
      this.targetCfg = null;
      this.lastTarget = null;
      this.cands = null;
      window.removeEventListener('click', this.onClick, true);
      window.removeEventListener('mousemove', this.onMove, true);
      window.removeEventListener('keydown', this.onKey, true);
      window.removeEventListener('dblclick', this.onDbl, true);
      this.clearModalFrames();
      this.hideHl();
    },
    frameOfDoc(doc) {
      const m = this.tmp && this.tmp.modalEl;
      if (!m || !doc || doc === document) return null;
      return [...m.querySelectorAll('iframe')].find((f) => {
        try { return f.contentDocument === doc; } catch (e) { return false; }
      }) || null;
    },
    attachModalFrames() {
      this.clearModalFrames();
      const m = this.tmp && this.tmp.modalEl;
      if (!m) return;
      const hook = (f) => {
        try {
          const w = f.contentWindow;
          if (!w || w === window || this.frameWins.includes(w)) return;
          w.addEventListener('click', this.onClick, true);
          w.addEventListener('mousemove', this.onMove, true);
          w.addEventListener('keydown', this.onKey, true);
          this.frameWins.push(w);
        } catch (e) { /* 다른 출처 */ }
      };
      for (const f of m.querySelectorAll('iframe')) {
        hook(f);
        const onl = () => hook(f);
        f.addEventListener('load', onl);
        this.frameLoads.push([f, onl]);
      }
    },
    clearModalFrames() {
      for (const w of this.frameWins) {
        try {
          w.removeEventListener('click', this.onClick, true);
          w.removeEventListener('mousemove', this.onMove, true);
          w.removeEventListener('keydown', this.onKey, true);
        } catch (e) { /* 무시 */ }
      }
      for (const [f, onl] of this.frameLoads) {
        try { f.removeEventListener('load', onl); } catch (e) { /* 무시 */ }
      }
      this.frameWins = [];
      this.frameLoads = [];
    },
    fieldCandidates(target) {
      const m = this.tmp && this.tmp.modalEl;
      if (!m || !target || target.nodeType !== 1) return [];
      const doc = target.ownerDocument;
      let root = null;
      if (doc === m.ownerDocument) {
        if (!m.contains(target)) return [];
        root = m;
      } else if (this.frameOfDoc(doc)) {
        root = doc.body || doc.documentElement;
      }
      if (!root) return [];
      const c = [];
      for (let el = target; el && el !== root; el = el.parentElement) c.push(el);
      if (!c.length) c.push(target);
      return c;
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
      let ox = 0, oy = 0;
      if (el.ownerDocument !== document) {
        const fr = this.frameOfDoc(el.ownerDocument);
        if (fr) { const frRect = fr.getBoundingClientRect(); ox = frRect.left; oy = frRect.top; }
      }
      Object.assign(this.hl.style, { left: (r.left + ox) + 'px', top: (r.top + oy) + 'px', width: r.width + 'px', height: r.height + 'px' });
    },
    // 붙여넣기로 찾은 요소를 잠깐 표시
    flash(el) {
      try { el.scrollIntoView({ block: 'center' }); } catch (e) { /* 무시 */ }
      this.showHl(el);
      clearTimeout(this.flashT);
      this.flashT = setTimeout(() => { if (this.step !== 'modal') this.hideHl(); }, 1500);
    },
    move(e) {
      if (isOurs(e.target)) return;
      if (FIELD_STEPS.includes(this.step)) {
        if (e.target === this.lastTarget) return;
        const c = this.fieldCandidates(e.target);
        if (!c.length) { this.lastTarget = null; this.cands = null; this.hideHl(); return; }
        this.lastTarget = e.target;
        this.cands = c;
        this.idx = 0;
        this.showHl(this.cands[this.idx]);
        return;
      }
      if (this.step !== 'modal') return;
      if (e.target === this.lastTarget) return;
      this.lastTarget = e.target;
      this.cands = modalCandidates(e.target);
      if (!this.cands.length) return;
      this.idx = pickDefaultIndex(this.cands);
      this.showHl(this.cands[this.idx]);
    },
    key(e) {
      if (!e.isTrusted || !(this.step === 'modal' || FIELD_STEPS.includes(this.step)) || !this.cands || isOurs(e.target)) return;
      if (e.key === 'ArrowUp') this.idx = Math.min(this.cands.length - 1, this.idx + 1);
      else if (e.key === 'ArrowDown') this.idx = Math.max(0, this.idx - 1);
      else return;
      e.preventDefault(); e.stopPropagation();
      this.showHl(this.cands[this.idx]);
    },
    click(e) {
      if (!e.isTrusted || isOurs(e.target) || !e.target || e.target.nodeType !== 1) return;
      const t = e.target;
      if (this.step === 'row') { this.doRow(t, e, false); return; }
      if (this.step === 'modal') {
        e.preventDefault(); e.stopPropagation(); e.stopImmediatePropagation();
        const cands = this.cands && this.cands.length ? this.cands : modalCandidates(t);
        this.doModal(cands[this.cands ? this.idx : pickDefaultIndex(cands)]);
        return;
      }
      if (FIELD_STEPS.includes(this.step)) {
        e.preventDefault(); e.stopPropagation(); e.stopImmediatePropagation();
        const c = (this.lastTarget === t && this.cands && this.cands.length) ? this.cands : this.fieldCandidates(t);
        if (!c.length) { status('열린 상세 창 안의 항목을 클릭해 주세요.'); return; }
        this.doField(this.step, c[this.lastTarget === t && this.cands ? this.idx : 0]);
        return;
      }
      if (this.step === 'close') { this.doClose(t.closest('a,button,input,[onclick],[role=button]') || t, false); return; }
      if (this.step === 'next') {
        e.preventDefault(); e.stopPropagation(); e.stopImmediatePropagation();
        this.doNext(t.closest('a,button,[onclick],input') || t);
        return;
      }
      if (this.step === 'sin') {
        e.preventDefault(); e.stopPropagation(); e.stopImmediatePropagation();
        this.doSin(t, false);
        return;
      }
      if (this.step === 'sbtn') {
        e.preventDefault(); e.stopPropagation(); e.stopImmediatePropagation();
        this.doSbtn(t.closest('a,button,input,[onclick],[role=button]') || t);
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
      this.tmp.fields = {};
      this.hideHl();
      this.lastTarget = null; this.cands = null;
      this.step = 'user';
      this.attachModalFrames();
      status(this.msg('user'));
    },
    doField(kind, el) {
      const info = analyzeField(this.tmp.modalEl, el);
      if (!info) { status('열린 상세 창 안의 항목을 클릭해 주세요.'); return; }
      this.tmp.fields = this.tmp.fields || {};
      this.tmp.fields[kind] = info;
      const idx = FIELD_STEPS.indexOf(kind);
      const name = FIELD_NAMES[kind] || kind;
      let sample = info.sample ? ' ("' + info.sample + '")' : '';
      if (kind === 'cmt') {
        // 코멘트가 같은 모양으로 반복되면 한 건만 눌러도 목록 전체가 범위가 된다(건수를 알려 줌)
        const md = this.tmp.modalEl;
        const n = cmtRange(el, el.ownerDocument === md.ownerDocument ? md : (el.ownerDocument.body || el.ownerDocument.documentElement)).length;
        if (n > 1) sample += ' · 같은 모양 ' + n + '건을 모두 코멘트 범위로 봅니다';
      }
      this.hideHl();
      this.lastTarget = null; this.cands = null;
      if (idx >= 0 && idx < FIELD_STEPS.length - 1) {
        const next = FIELD_STEPS[idx + 1];
        this.step = next;
        status(name + ' 지정됨' + sample + '.\n' + this.msg(next));
      } else {
        this.clearModalFrames();
        if (this.fieldsOnly) this.finishFields();
        else {
          this.step = 'close';
          status(name + ' 지정됨' + sample + '.\n' + this.msg('close'));
        }
      }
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
      this.toSin();
    },
    toSin() {
      this.step = 'sin';
      status(this.msg('sin'));
    },
    doSin(t, byPaste) {
      const inp = pickSearchInput(t);
      if (!inp) {
        status('인시던트 번호 입력 칸(글자 입력란)을 다시 지정해 주세요.');
        return false;
      }
      this.tmp.search = {
        input: {
          sel: cssPath(inp, false),
          selNth: cssPath(inp, true),
          id: goodId(inp.id) ? inp.id : '',
          name: inp.getAttribute('name') || '',
          ph: inp.getAttribute('placeholder') || '',
        },
        btn: null,
      };
      if (byPaste) this.flash(inp);
      this.step = 'sbtn';
      status('인시던트 번호 입력 칸 지정됨.\n' + this.msg('sbtn'));
      return true;
    },
    doSbtn(b) {
      this.tmp.search = this.tmp.search || {};
      this.tmp.search.btn = {
        sel: cssPath(b, false),
        selNth: cssPath(b, true),
        text: btnTextOf(b).slice(0, 30),
      };
      if (this.searchOnly) this.finishSearch();
      else this.finish();
    },
    // 패널에 붙여넣은 HTML/선택자로 현재 단계를 진행
    paste(text) {
      if (!this.active || this.step === 'wait') return;
      if (this.step !== 'row' && !(this.tmp && (this.tmp.row || this.fieldsOnly || this.searchOnly))) return; // 행을 지정한 프레임만
      const sn = parseSnippet(text);
      if (!sn) return;
      if (FIELD_STEPS.includes(this.step)) {
        const m = this.tmp && this.tmp.modalEl;
        if (!m) return;
        let hit = findBySnippet(document, sn, m);
        if (!hit) {
          for (const f of m.querySelectorAll('iframe')) {
            try {
              const fd = f.contentDocument;
              if (fd) { hit = findBySnippet(fd, sn, fd.body || fd.documentElement); if (hit) break; }
            } catch (e) { /* 다른 출처 */ }
          }
        }
        if (!hit) return;
        broadcast({ cmd: 'paste-ok', text: '찾았습니다: ' + descEl(hit.el) + ' (일치도 ' + hit.score + '%)' });
        this.flash(hit.el);
        this.doField(this.step, hit.el);
        return;
      }
      const hit = findBySnippet(document, sn);
      if (!hit) return; // 다른 프레임이 찾을 수 있음 → 못 찾으면 패널이 안내
      const el = hit.el;
      if (this.step === 'sin') {
        if (!this.doSin(el, true)) return;
        broadcast({ cmd: 'paste-ok', text: '찾았습니다: ' + descEl(el) + ' (일치도 ' + hit.score + '%)' });
        return;
      }
      broadcast({ cmd: 'paste-ok', text: '찾았습니다: ' + descEl(el) + ' (일치도 ' + hit.score + '%)' });
      if (this.step === 'row') this.doRow(el, null, true);
      else if (this.step === 'modal') { this.flash(el); this.doModal(el); }
      else if (this.step === 'close') this.doClose(el, true);
      else if (this.step === 'next') { this.flash(el); this.doNext(el.closest('a,button,[onclick],input') || el); }
      else if (this.step === 'sbtn') { this.flash(el); this.doSbtn(el.closest('a,button,input,[onclick],[role=button]') || el); }
    },
    toNext() {
      this.step = 'wait';
      setTimeout(() => { this.step = 'next'; status(this.msg('next')); }, 600);
    },
    action(a) {
      if (a === 'cancel') {
        const fOnly = this.fieldsOnly, opened = this.openedForFields, cfg = this.targetCfg, m = this.tmp && this.tmp.modalEl;
        this.stop();
        if (fOnly && opened && cfg && m) closeModal(document, cfg, m, { closeFails: 0 });
        status('학습을 취소했습니다.');
        broadcast({ cmd: 'learn-done' });
        return;
      }
      if (!this.tmp || (!this.tmp.row && !this.fieldsOnly && !this.searchOnly)) return; // 행을 클릭한 프레임만 처리
      if (FIELD_STEPS.includes(this.step) && a === 'skip') {
        const cur = this.step;
        const idx = FIELD_STEPS.indexOf(cur);
        const name = FIELD_NAMES[cur] || cur;
        this.tmp.fields = this.tmp.fields || {};
        this.tmp.fields[cur] = null;
        if (idx < FIELD_STEPS.length - 1) {
          const next = FIELD_STEPS[idx + 1];
          this.step = next;
          status(name + ' 건너뜀.\n' + this.msg(next));
        } else {
          this.clearModalFrames();
          this.hideHl();
          if (this.fieldsOnly) this.finishFields();
          else { this.step = 'close'; status(name + ' 건너뜀.\n' + this.msg('close')); }
        }
        return;
      }
      if (this.step === 'close' && a === 'esc') { this.tmp.close = { type: 'esc' }; pressEsc(document); this.toNext(); return; }
      if (this.step === 'close' && a === 'skip') {
        this.tmp.close = { type: 'auto' };
        const m = this.tmp.modalEl;
        const b = m && findCloseLike(m);
        if (b) fire(b); else pressEsc(document);
        this.toNext();
        return;
      }
      if (this.step === 'next' && a === 'skip') { this.tmp.next = null; this.toSin(); return; }
      if (this.step === 'sin' && a === 'skip') {
        this.tmp.search = null;
        if (this.searchOnly) this.finishSearch();
        else this.finish();
        return;
      }
      if (this.step === 'sbtn' && a === 'skip') {
        this.tmp.search = this.tmp.search || {};
        this.tmp.search.btn = null;
        if (this.searchOnly) this.finishSearch();
        else this.finish();
      }
    },
    async finishSearch() {
      const cfg = this.targetCfg;
      const search = this.tmp && this.tmp.search !== undefined ? this.tmp.search : null;
      this.stop();
      const s = await loadStore();
      let saved = false;
      for (const c0 of Object.values(s.paths)) {
        if (c0.path === cfg.path && c0.learnedAt === cfg.learnedAt) {
          c0.search = search;
          saved = true;
        }
      }
      if (saved) await saveStore(s);
      const how = search && search.input ? (search.btn ? '버튼 클릭 "' + (search.btn.text || '') + '"' : 'Enter 키') : '건너뜀';
      status((saved ? '조회 학습 완료!' : '학습한 설정을 찾지 못해 저장하지 못했습니다.') + ' (방식: ' + how + ')');
      broadcast({ cmd: 'learn-done' });
      broadcast({ cmd: 'direct-state' });
    },
    async finishFields() {
      const cfg = this.targetCfg;
      const modal = this.tmp && this.tmp.modalEl;
      const opened = this.openedForFields;
      const fields = (this.tmp && this.tmp.fields) || {};
      this.stop();
      const s = await loadStore();
      let saved = false;
      for (const c0 of Object.values(s.paths)) {
        if (c0.path === cfg.path && c0.learnedAt === cfg.learnedAt) {
          c0.fields = fields;
          saved = true;
        }
      }
      if (saved) await saveStore(s);
      if (opened && modal) await closeModal(document, cfg, modal, { closeFails: 0 });
      const desc = (sp) => (sp ? (sp.sample ? '"' + sp.sample + '"' : '지정됨') : '건너뜀');
      status((saved ? '항목 학습 완료!' : '학습한 설정을 찾지 못해 저장하지 못했습니다.') +
        ' (사용자: ' + desc(fields.user) + ', 부서: ' + desc(fields.dept) + ', 작업내용: ' + desc(fields.work) + ', 코멘트: ' + desc(fields.cmt) + ')');
      broadcast({ cmd: 'learn-done' });
      broadcast({ cmd: 'direct-state' });
    },
    async finish() {
      const cfg = {
        v: 1,
        path: location.pathname,
        learnedAt: new Date().toISOString(),
        learnMode: this.mode,
        row: this.tmp.row,
        modal: this.tmp.modal,
        fields: this.tmp.fields || {},
        close: this.tmp.close || { type: 'auto' },
        next: this.tmp.next || null,
        search: this.tmp.search !== undefined ? this.tmp.search : null,
      };
      this.stop();
      const s = await loadStore();
      s.paths[location.pathname] = cfg;
      await saveStore(s);
      const n = findRows(document, cfg).length;
      status('학습 완료! 이 페이지에서 인시던트 ' + n + '건을 찾았습니다. [이어보기 시작]을 누르세요.');
      broadcast({ cmd: 'learn-done' });
      broadcast({ cmd: 'direct-state' });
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
  async function findCfgLoose() {
    const c = await findCfg();
    if (c) return c;
    const s = await loadStore();
    return s.paths[location.pathname] || null;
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
      const flds = cfg.fields || {};
      const fDesc = (sp) => (sp ? (sp.sample ? '"' + sp.sample + '"' : '지정됨') + (sp.label ? ' (라벨 "' + sp.label + '")' : '') : '미지정');
      L.push('  [추출 항목] 사용자: ' + fDesc(flds.user) + ' / 부서: ' + fDesc(flds.dept) + ' / 작업내용: ' + fDesc(flds.work) + ' / 코멘트: ' + fDesc(flds.cmt));
      const c = cfg.close || {};
      L.push('  [닫기] 방식: ' + (c.type === 'el' ? '버튼 클릭 "' + (c.text || '') + '" (' + (c.rel ? '창 기준 경로' : c.sel) + ')' : c.type === 'esc' ? 'Esc 키' : '자동 추측'));
      const nx = cfg.next;
      if (!nx) L.push('  [다음 페이지] 없음(학습에서 건너뜀)');
      else if (nx.mode === 'url') L.push('  [다음 페이지] 주소 방식: 파라미터 ' + nx.param + ' +' + nx.delta + ' → ' + buildNextUrl(location.href, nx));
      else L.push('  [다음 페이지] 클릭 방식: 페이지 영역 ' + nx.pagerSel + ' / 현재 ' + currentPageNumByPager(document, nx) + '쪽');
      const sr = cfg.search;
      if (!sr || !sr.input) L.push('  [번호 조회] 미학습');
      else {
        const rsv = resolveSearch(document, cfg);
        L.push('  [번호 조회] 입력 ' + (sr.input.id ? '#' + sr.input.id : sr.input.sel) + ' / 버튼 ' + (sr.btn ? '"' + (sr.btn.text || '') + '" (' + sr.btn.sel + ')' : 'Enter') + ' → 현재 찾기: ' + (rsv ? '성공' : '실패'));
      }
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
  #isv-viewer .isv-flt{display:none;width:100%;gap:8px;align-items:flex-start;flex-wrap:wrap}
  #isv-viewer .isv-flt.on{display:flex}
  #isv-viewer .isv-flt textarea{width:340px;height:90px;font:12px Consolas,monospace;padding:4px;border:2px solid #059669;border-radius:4px;box-sizing:border-box}
  #isv-viewer .isv-flt .isv-fc{display:flex;flex-direction:column;gap:6px}
  #isv-viewer .isv-fst{color:#065f46;font-size:12px;line-height:1.5;white-space:pre-wrap}
  #isv-viewer .isv-fex{display:none;flex-direction:column;gap:4px;flex:1;min-width:260px;max-width:460px}
  #isv-viewer .isv-fex.on{display:flex}
  #isv-viewer .isv-fex-h{display:flex;gap:6px;align-items:center;font-size:12px;color:#1e3a8a;font-weight:bold}
  #isv-viewer .isv-fcopy-st,#isv-viewer .isv-wcopy-st{font-weight:normal;color:#059669}
  #isv-viewer .isv-flt textarea.isv-fout{width:100%;height:90px;border-color:#2563eb;background:#f8fafc;white-space:pre;overflow:auto;tab-size:14}
  #isv-viewer .isv-flt textarea.isv-wout{width:100%;height:90px;border-color:#059669;background:#f8fafc;white-space:pre;overflow:auto}
  #isv-viewer .isv-wbar{display:flex;gap:10px;align-items:center;flex-wrap:wrap;padding:6px 12px;background:#ecfdf5;border:1px solid #d5d9e0;border-top:0;border-bottom:1px solid #a7f3d0;font-size:12px;color:#065f46}
  #isv-viewer .isv-wbar.isv-warn{background:#fef9c3;border-bottom-color:#facc15;color:#854d0e}
  #isv-viewer .isv-wbar .isv-wtxt{flex:1;min-width:200px}
  #isv-viewer .isv-wbar .isv-wlbl{display:flex;gap:4px;align-items:center;cursor:pointer;white-space:nowrap;color:#1f2937}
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
    async tryStart(filterText) {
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
      this.start(cfg, filterText ? { filterText } : undefined);
    },
    async trySearch(text) {
      if (this.open) {
        broadcast({ cmd: 'view-started' });
        this.fIn.value = text;
        this.fBox.classList.add('on');
        this.setFilter(text);
        if (this.vw && this.vw !== window) { try { this.vw.focus(); } catch (e) { /* 무시 */ } }
        this.searchMissing();
        return;
      }
      const cfg = await findCfgLoose();
      const waitFail = (fallback) => {
        if (!IS_TOP) return;
        this.waitStarted = true;
        this.searchFailMsg = fallback || '';
        setTimeout(() => {
          if (!this.waitStarted) return;
          this.waitStarted = false;
          panel.setStatus(this.searchFailMsg || '이 페이지에서 학습한 설정을 찾지 못했습니다. 검색 결과 화면에서 [학습]을 먼저 하세요.');
          panel.closePreWin();
          panel.show();
        }, 1500);
      };
      if (!cfg) { waitFail(''); return; }
      if (!cfg.search || !resolveSearch(document, cfg)) {
        const msg = '번호 조회가 학습되지 않았거나 현재 화면에서 입력 칸/[조회] 버튼을 찾지 못했습니다. 검색 화면에서 [조회 학습]을 먼저 하세요.';
        broadcast({ cmd: 'search-need-learn', text: msg });
        waitFail(msg);
        return;
      }
      const WL = globalThis.ISVWorklog;
      const parsed = this.parseFilter(text);
      const hasAny = parsed.some((r) => WL && WL.pickNo && WL.pickNo(r.cells));
      if (!hasAny) {
        broadcast({ cmd: 'view-failed', text: '입력한 내용에서 인시던트 번호를 찾지 못했습니다.' });
        return;
      }
      broadcast({ cmd: 'view-started' });
      this.start(cfg, { searchText: text });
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
        '<div class="isv-flt"><textarea class="isv-fin" placeholder="엑셀에서 날짜+인시던트 번호(또는 번호만)를 복사해 붙여넣기(Ctrl+V). 한 줄에 한 건."></textarea>' +
        '<div class="isv-fc"><div><button class="isv-btn isv-fapply">필터 적용</button> <button class="isv-btn isv-fsearch">못 찾은 번호 조회</button> <button class="isv-btn isv-fclear">필터 해제</button></div><div class="isv-fst"></div></div>' +
        '<div class="isv-fex"><div class="isv-fex-h"><span>엑셀 복사용 (이름 ⇥ 부서 ⇥ 인시던트)</span><button class="isv-btn isv-fcopy">복사</button><span class="isv-fcopy-st"></span></div>' +
        '<textarea class="isv-fout" readonly wrap="off" placeholder="목록 필터를 적용하면 탭으로 구분된 목록이 표시됩니다."></textarea></div>' +
        '<div class="isv-fex isv-wex"><div class="isv-fex-h"><span>업무량용 요약 (v1)</span><button class="isv-btn isv-wcopy">업무량용 복사</button><span class="isv-wcopy-st"></span></div>' +
        '<textarea class="isv-wout" readonly wrap="off" placeholder="목록 필터를 적용하면 업무량용 요약이 표시됩니다."></textarea></div></div></div>' +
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
      d.querySelector('.isv-stop').onclick = () => { this.state.stopped = true; if (this.rstate) this.rstate.stopped = true; if (this.sstate) this.sstate.stopped = true; this.setProg('중지했습니다.'); };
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
      this.fEx = d.querySelector('.isv-fex');
      this.fOut = d.querySelector('.isv-fout');
      this.fCopySt = d.querySelector('.isv-fcopy-st');
      this.wEx = d.querySelector('.isv-wex');
      this.wOut = d.querySelector('.isv-wout');
      this.wCopySt = d.querySelector('.isv-wcopy-st');
      this.fBtn.onclick = () => { this.fBox.classList.toggle('on'); if (this.fBox.classList.contains('on')) this.fIn.focus(); };
      d.querySelector('.isv-fapply').onclick = () => this.setFilter(this.fIn.value);
      d.querySelector('.isv-fsearch').onclick = () => {
        if (this.searching) { this.fSt.textContent = '조회 중입니다. 끝난 뒤 다시 누르세요.'; return; }
        if (this.fIn.value !== (this.lastFilterText || '')) this.setFilter(this.fIn.value);
        this.searchMissing();
      };
      d.querySelector('.isv-fclear').onclick = () => { this.fIn.value = ''; this.clearFilter(); };
      d.querySelector('.isv-fcopy').onclick = () => this.copyFilterOut();
      d.querySelector('.isv-wcopy').onclick = () => this.copyWorkOut();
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
      const WL = globalThis.ISVWorklog;
      const today = new Date();
      return String(text || '').split(/\r?\n/)
        .map((l) => {
          if (WL && WL.parseLine) return WL.parseLine(l, today);
          const cells = l.split('\t').map((c) => c.replace(/^"|"$/g, '').trim()).filter(Boolean);
          return cells.length ? { date: '', cells } : null;
        })
        .filter(Boolean);
    },
    setFilter(text) {
      this.lastFilterText = String(text || '');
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
        const wb = sec.querySelector(':scope > .isv-wbar');
        if (wb) wb.remove();
        const n = Number(sec.dataset.n);
        const after = [...this.listAll.children].find((x) => Number(x.dataset.n) > n);
        this.listAll.insertBefore(sec, after || null);
      }
    },
    clearFilter() {
      clearTimeout(this.fTimer);
      this.restoreOriginals();
      this.listF.textContent = ''; this.tocF.textContent = '';
      this.filter = null; this.lastFilterText = ''; this.fMiss = 0; this.wEntries = null;
      this.list = this.listAll; this.toc = this.tocAll;
      this.listAll.style.display = ''; this.tocAll.style.display = '';
      this.listF.style.display = 'none'; this.tocF.style.display = 'none';
      this.fBtn.classList.remove('on');
      this.fHead.textContent = '';
      this.fSt.textContent = '필터를 해제했습니다. 전체 ' + this.count + '건을 보여 줍니다.';
      if (this.fOut) this.fOut.value = '';
      if (this.fEx) this.fEx.classList.remove('on');
      if (this.fCopySt) this.fCopySt.textContent = '';
      if (this.wOut) this.wOut.value = '';
      if (this.wEx) this.wEx.classList.remove('on');
      if (this.wCopySt) this.wCopySt.textContent = '';
      this.main.scrollTop = 0;
      this.fitAll();
      this.runSearch(true);
    },
    renderWorkBar(sec) {
      let bar = sec.querySelector(':scope > .isv-wbar');
      if (!bar) {
        bar = document.createElement('div');
        bar.className = 'isv-wbar';
        const txt = document.createElement('span');
        txt.className = 'isv-wtxt';
        const lbl = document.createElement('label');
        lbl.className = 'isv-wlbl';
        const chk = document.createElement('input');
        chk.type = 'checkbox';
        chk.className = 'isv-wchk';
        const ltxt = document.createElement('span');
        ltxt.textContent = '코멘트에서 작업내용 확인';
        lbl.append(chk, ltxt);
        bar.append(txt, lbl);
        chk.onchange = () => {
          sec._wChk = chk.checked;
          this.renderWorkBar(sec);
          this.updWorkSummary();
        };
        const head = sec.querySelector(':scope > .isv-head');
        if (head && head.nextSibling) sec.insertBefore(bar, head.nextSibling);
        else sec.appendChild(bar);
      }
      const res = resolveWork(sec, this.cfg);
      const txt = bar.querySelector('.isv-wtxt');
      const lbl = bar.querySelector('.isv-wlbl');
      const chk = bar.querySelector('.isv-wchk');
      bar.classList.toggle('isv-warn', !res.work || res.asIs);
      if (res.work) {
        txt.textContent = '작업내용: ' + res.work + ' (출처: ' + res.src + ')' +
          (res.asIs ? ' ※ 완료 표현이 없어 ' + (res.src === '코멘트' ? '학습한 코멘트 범위' : '학습한 작업내용 칸') + '의 글을 그대로 썼습니다. 내용을 확인하세요.' : (res.auto && res.src === '코멘트' ? ' · 학습한 코멘트 범위 전체에서 찾음' : '')) +
          (res.cut ? ' (너무 길어 앞부분만 담았습니다)' : '');
      } else if (res.cmtEmpty) {
        txt.textContent = '작업내용: 확인 필요 (' + (res.auto ? '학습한 코멘트 범위에도 쓸 내용 없음' : '코멘트에도 없음') + ') (출처: 없음)';
      } else {
        txt.textContent = '작업내용: 확인 필요 (출처: 없음)';
      }
      lbl.style.display = res.needCheck && res.hasBody ? '' : 'none';
      chk.checked = !!sec._wChk;
      return res;
    },
    updWorkSummary() {
      if (!this.wOut) return;
      const WL = globalThis.ISVWorklog;
      if (!this.filter || !this.wEntries) {
        this.wOut.value = '';
        if (this.wEx) this.wEx.classList.remove('on');
        return;
      }
      const items = this.wEntries.map((en) => {
        if (en.type === 'miss') {
          return { date: en.date, no: en.raw, title: '', user: '', dept: '', work: '', src: '없음' };
        }
        const sec = en.sec;
        const res = resolveWork(sec, this.cfg);
        return {
          date: en.date,
          no: cleanCell(sec._no || incNo(sec._title) || en.raw),
          title: cleanCell(sec._title),
          user: cleanCell(sec._user),
          dept: cleanCell(sec._dept),
          work: res.work,
          src: res.src,
        };
      });
      this.wOut.value = WL && WL.formatSummary ? WL.formatSummary(items) : '';
      if (this.wEx) this.wEx.classList.add('on');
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
      const tsv = [];
      const tsvByIdx = new Map();
      const wEntries = [];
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
      this.filter.forEach((row, k) => {
        const idx = k + 1;
        const date = row.date || '';
        const cells = Array.isArray(row.cells) ? row.cells : [];
        const cellLabel = cells.join(' · ');
        const label = date ? (cellLabel ? date + ' · ' + cellLabel : date) : cellLabel;
        if (!cells.length) {
          miss++;
          tsv.push(['', '', ''].join('\t'));
          const p = document.createElement('div');
          p.textContent = '번호 없음: ' + (date || '(빈 줄)');
          const card = mkCard('isv-miss', idx, '번호 없음 · ' + label, p);
          card.dataset.fi = idx;
          this.listF.appendChild(card);
          this.io.observe(card);
          mkA(card.dataset.n, idx + '. ' + label + '  (번호 없음)', 'isv-missa', card);
          return;
        }
        const WL = globalThis.ISVWorklog;
        const pNo = WL && WL.pickNo ? WL.pickNo(cells) : '';
        const pLow = pNo.toLowerCase();
        const failReason = pLow && this.qFail ? this.qFail.get(pLow) : '';
        let hit = null;
        if (pNo) {
          hit = info.find((x) => {
            const s = x.s;
            if (s._q && String(s._q).toLowerCase() === pLow) return true;
            if (s._no && String(s._no).toLowerCase() === pLow) return true;
            return !!(WL && WL.hasNo && WL.hasNo(s._title, pNo));
          }) || null;
        }
        if (!hit && !failReason) {
          for (const c of cells) {
            const nk = norm(c);
            if (nk.length < 2) continue;
            hit = info.find((x) => x.title.includes(nk)) || info.find((x) => bodyOf(x).includes(nk));
            if (hit) break;
          }
        }
        const key = norm(cells[0]);
        const raw = cleanCell(cells[0] || '');
        const prev = hit ? usedSec.get(hit.s) : (key ? usedKey.get(key) : undefined);
        if (prev) {
          dup++;
          tsv.push(hit && tsvByIdx.has(prev) ? tsvByIdx.get(prev) : ['', '', raw].join('\t'));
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
          if (key) usedKey.set(key, idx);
          const sec = hit.s;
          const inc = sec._no || incNo(sec._title) || raw;
          const line = [cleanCell(sec._user), cleanCell(sec._dept), cleanCell(inc)].join('\t');
          tsv.push(line);
          tsvByIdx.set(idx, line);
          wEntries.push({ type: 'found', date, sec, raw });
          sec.dataset.fi = idx;
          const fo = document.createElement('span');
          fo.className = 'isv-fo';
          fo.textContent = '목록 ' + idx;
          sec.querySelector('.isv-head').prepend(fo);
          this.renderWorkBar(sec);
          this.listF.appendChild(sec);
          mkA(sec.dataset.n, idx + '. ' + label, sec.querySelector('.isv-errbody') ? 'isv-err' : '', sec);
          return;
        }
        miss++;
        tsv.push(['', '', raw].join('\t'));
        if (key) usedKey.set(key, idx);
        wEntries.push({ type: 'miss', date, raw });
        const p = document.createElement('div');
        if (failReason) {
          p.textContent = '조회했지만 찾지 못했습니다: ' + label + ' — ' + failReason + '. 화면의 기간 등 조회 조건을 확인하세요.';
        } else {
          const canSearch = !!(this.cfg && this.cfg.search && this.cfg.search.input);
          p.textContent = '불러온 인시던트(전체 ' + this.count + '건)에서 찾지 못했습니다: ' + label +
            (this.ended ? '' : '  — 아래로 스크롤해 다음 페이지를 더 불러오면 자동으로 다시 찾습니다.') +
            (canSearch ? '  [못 찾은 번호 조회]를 누르면 사이트에서 찾습니다.' : '');
        }
        const card = mkCard('isv-miss', idx, '찾지 못함 · ' + label, p);
        card.dataset.fi = idx;
        this.listF.appendChild(card);
        this.io.observe(card);
        mkA(card.dataset.n, idx + '. ' + label + '  (못 찾음)', 'isv-missa', card);
      });
      this.fFound = found; this.fDup = dup; this.fMiss = miss;
      this.wEntries = wEntries;
      this.list = this.listF; this.toc = this.tocF;
      this.listAll.style.display = 'none'; this.tocAll.style.display = 'none';
      this.listF.style.display = ''; this.tocF.style.display = '';
      this.fBtn.classList.add('on');
      if (this.fOut) {
        this.fOut.value = tsv.join('\n');
        this.fEx.classList.add('on');
        const hasF = this.cfg && this.cfg.fields && (this.cfg.fields.user || this.cfg.fields.dept);
        if (!(this.copyTimers && this.copyTimers.tsv)) this.fCopySt.textContent = hasF ? '' : '(사용자·부서 미학습)';
      }
      this.updWorkSummary();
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
    async copyText(txt, el, stEl, key) {
      if (!txt) return;
      let ok = false;
      try {
        if (this.vw && this.vw.navigator && this.vw.navigator.clipboard && this.vw.navigator.clipboard.writeText) {
          await this.vw.navigator.clipboard.writeText(txt);
          ok = true;
        }
      } catch (e) { /* 폴백 사용 */ }
      if (!ok && el) {
        try {
          el.focus();
          el.select();
          ok = this.vd.execCommand('copy');
        } catch (e) { ok = false; }
      }
      this.copyTimers = this.copyTimers || {};
      clearTimeout(this.copyTimers[key]);
      const n = txt.split('\n').length;
      if (stEl) stEl.textContent = ok ? '복사됨 (' + n + '줄)' : '복사 실패 (직접 선택해 Ctrl+C)';
      this.copyTimers[key] = setTimeout(() => {
        this.copyTimers[key] = null;
        if (stEl) stEl.textContent = '';
      }, 2500);
    },
    copyFilterOut() {
      return this.copyText(this.fOut ? this.fOut.value : '', this.fOut, this.fCopySt, 'tsv');
    },
    copyWorkOut() {
      return this.copyText(this.wOut ? this.wOut.value : '', this.wOut, this.wCopySt, 'work');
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
      head.lastChild.textContent = (typeof pageNum === 'number' ? pageNum + '쪽 · ' : pageNum + ' · ') + title;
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
      const flds = node ? extractFields(node, this.cfg) : { user: '', dept: '', work: '' };
      sec._user = flds.user;
      sec._dept = flds.dept;
      sec._workLearned = flds.work;
      this.listAll.appendChild(sec);
      if (body.shadowRoot) {
        restoreScroll(body.shadowRoot);
        expandCmt(node, this.cfg, -1);
      }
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
      if (this.filter && this.fMiss && !this.searching) { clearTimeout(this.fTimer); this.fTimer = setTimeout(() => this.applyFilter(true), 1500); }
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
      const idle = !this.collecting && !this.loading && !this.parallelRunning && !this.searching;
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
      if (pg.search || pg.doc === document) return document;
      const nx = this.cfg.next;
      if (!nx || nx.mode !== 'url' || !pg.url) {
        // 클릭 방식: 숨은 프레임에 지금 열려 있는 쪽만 새로고침(다른 쪽은 다시 열 수 없음)
        return [this.frame].concat(this.wframes || []).some((f) => f && this.frameDoc(f) === pg.doc) ? pg.doc : null;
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
      // 직접 받기가 켜져 있고 번호를 알면 행을 열지 않고 바로 받는다(실패하면 아래 클릭 방식)
      // (클릭으로 받은 건은 내용 비교 기준(sig)이 달라 직접 받으면 늘 "바뀜"이 되므로 클릭으로 다시 연다)
      let res = await this.grabById(sec._failed || sec._src === 'direct' ? sec._id : '', sec._key, doc);
      if (!res) {
        if (sec._q) {
          const sr = await this.searchRow(sec._q, rs);
          if (!this.open || sr.error === '중지됨') return 'stop';
          if (sr.error) {
            if (sec._failed && sec._log) sec._log.reason += ' / 다시 시도: ' + sr.error;
            return 'fail';
          }
          doc = sr.doc;
          const qFinder = () => this.searchRows(sec._q, doc)[0] || null;
          res = await this.captureSearched(doc, qFinder, this.lastKey === sr.key ? '' : this.prevSig, rs, sec._pg, sr.key, sr.row, sec._q, sr.took, false);
        } else {
          // 지금 그려져 있지 않으면(화면에 보이는 줄만 그리는 목록) 목록을 내려 가며 찾는다
          if (!finder() && !(await seekRow(doc, this.cfg, finder, rs))) {
            if (!this.open || rs.stopped) return 'stop';
            if (sec._failed && sec._log) sec._log.reason += ' / 다시 시도: 목록에서 행을 찾지 못함';
            return 'fail';
          }
          try { res = await captureRow(doc, this.cfg, finder, this.lastKey === sec._key ? '' : this.prevSig, this.timeoutMs, rs, sec._key); }
          catch (e) { res = { error: '오류: ' + (e && e.message) }; }
        }
      }
      if (!this.open || res.error === '중지됨') return 'stop';
      if (!res.node) {
        if (sec._failed && sec._log) sec._log.reason = res.error + ' / 다시 시도도 실패';
        return 'fail';
      }
      if (!res.src) { this.prevSig = res.sig; this.lastKey = sec._key; }
      if (!sec._failed && res.sig === sec._sig) return 'same';
      const wasFail = !!sec._failed;
      this.replaceBody(sec, res.node, doc, wasFail);
      sec._sig = res.sig; sec._src = res.src || '';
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
      if (this.collecting || this.loading || this.parallelRunning || this.searching) {
        this.refreshPending = true;
        // 실패한 건은 기다리지 않고 지금 불러오는 쪽에서 바로(건과 건 사이에) 다시 불러온다
        if (manual) {
          if (!this.searching) this.retryPending = true;
          this.setProg(this.searching
            ? '번호 조회 중입니다. 조회가 끝나면 새로고침합니다.'
            : '불러오는 중입니다. 지금 쪽의 실패한 건은 바로 다시 불러오고, 전체 새로고침은 불러오기가 끝나면(또는 일시정지 중이면 곧) 합니다.');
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
      this.dnote = '';
      this.direct = this.cfg.direct && (await loadStore()).opts.direct !== false ? { d: this.cfg.direct, on: true, fails: 0, n: 0 } : null;
      try {
        // 실패한 건을 먼저, 그다음 나머지
        // (어느 쪽에 넣을지는 시작할 때 정한다: 앞에서 고친 건을 뒤에서 또 열지 않게)
        const failedSet = new Set(this.items.filter((x) => x._failed));
        for (const failedPass of [true, false]) {
          for (const pg of this.pages) {
            const items = this.items.filter((x) => x._pg === pg && failedSet.has(x) === failedPass);
            if (!items.length) continue;
            if (!this.open || rs.stopped) break;
            if (!pg.search && pg.doc === document) await this.restoreSearch();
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
        if (this.open) await this.restoreSearch();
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
      this.resumeLoadNext();
    },
    // 미뤄진 다음 페이지 불러오기
    resumeLoadNext() {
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
      expandCmt(node, this.cfg, -1);
      const flds = extractFields(node, this.cfg);
      sec._user = flds.user;
      sec._dept = flds.dept;
      sec._workLearned = flds.work;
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
    async start(cfg, opt) {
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
      this.searching = false; this.sstate = null; this.qFail = new Map(); this.sOrig = undefined; this.sDirty = false; this.searchPage = null; this.searchTargetPath = null; this.sframe = null; this.sframeBad = false;
      this.parallel = false; this.parallelRunning = false; this.wframes = []; this.wstates = []; // 동시 수집용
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
      // 상세 요청 직접 받기: 학습한 요청이 있고 옵션이 꺼져 있지 않으면 쓴다(시작 전에 첫 행으로 확인)
      this.t0 = Date.now(); this.dnote = '';
      this.direct = cfg.direct && so.direct !== false ? { d: cfg.direct, on: true, fails: 0, n: 0 } : null;
      if (opt && opt.searchText) {
        this.ended = true;
        this.sent.textContent = '번호로 조회한 결과입니다.';
        this.fBox.classList.add('on');
        this.fIn.value = opt.searchText;
        this.setFilter(opt.searchText);
        await this.searchMissing();
        return;
      }
      if (opt && opt.filterText) {
        this.fBox.classList.add('on');
        this.fIn.value = opt.filterText;
        this.setFilter(opt.filterText);
      }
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
      if (this.direct) await this.preflightDirect(page);
      const wn = parseInt(so.workers, 10);
      const W = Math.max(1, Math.min(4, isNaN(wn) ? 3 : wn));
      if (W > 1 && nx) {
        // 동시 수집: 첫 쪽은 원래 문서에서, 나머지 쪽은 숨은 프레임 W개가 나눠서
        const wp = this.startParallel(W, page);
        try { await this.capturePage(page); } finally { this.p1done = true; }
        if (!this.open) return;
        this.flushPages();
        await wp;
        this.finishParallel();
        return;
      }
      await this.capturePage(page);
      if (!this.open) return;
      this.sent.textContent = this.cfg.next ? '아래로 스크롤하면 다음 페이지를 불러옵니다.' : '마지막입니다.';
      if (!this.cfg.next) this.ended = true;
      else this.sio.observe(this.sent);
    },
    // 문제 확인용 한 줄: 버전, 건당 평균 시간(열림/내용 대기/닫기), 지금 최대 대기, 실패 이유별 건수
    summary() {
      const st = { n: 0, open: 0, wait: 0, close: 0 };
      for (const s of [this.state].concat(this.wstates || [])) {
        if (s && s.stats) for (const k of ['n', 'open', 'wait', 'close']) st[k] += s.stats[k];
      }
      const f = (x) => (st.n ? (x / st.n / 1000).toFixed(1) : '-');
      const why = {};
      for (const x of this.log) if (x.status === '실패') { const k = String(x.reason).replace(/\s*\(\d+번 시도\)/, ''); why[k] = (why[k] || 0) + 1; }
      const fails = Object.entries(why).map(([k, n]) => k + ' ' + n).join(', ');
      const D = this.direct, mins = (Date.now() - (this.t0 || Date.now())) / 60000;
      const extra = (D && D.n > 0 ? ' · 직접 받기 ' + D.n + '건' : '') + (D && !D.on ? ' · 직접 받기 중단(클릭으로 전환)' : '') +
        (!D && this.dnote ? ' · ' + this.dnote : '') + (this.count > 0 && mins > 0 ? ' · 분당 ' + Math.round(this.count / mins) + '건' : '');
      return '{v' + VERSION + (st.n ? ' · 건당 열림 ' + f(st.open) + '초/내용 대기 ' + f(st.wait) + '초/닫기 ' + f(st.close) + '초' : '') + ' · 최대 대기 ' +
        Math.round(Math.max(this.timeoutMs || 0, (this.state && this.state.autoMs) || 0) / 1000) + '초' + (fails ? ' · 실패: ' + fails : '') + extra + '}';
    },
    // ─── 상세 요청 직접 받기: 동시 요청 4개 제한, 첫 행 확인, 행별 받기, 실패 시 클릭으로 되돌림 ───
    dlim(fn) {
      const s = this.dsem || (this.dsem = { n: 0, q: [] });
      const run = async () => { s.n++; try { return await fn(); } finally { s.n--; const nx = s.q.shift(); if (nx) nx(); } };
      return s.n < 4 ? run() : new Promise((res) => s.q.push(() => res(run())));
    },
    // 받은 결과 검사(행 번호가 내용에 있어야 함) + 연속 실패 3번이면 끔. 맞으면 true
    dok(D, r, key) {
      const tok = rowToken(key);
      if (!r.fail && tok && !alnum(r.text).includes(tok)) r = { fail: '받은 내용에 이 행의 번호가 없음' };
      if (!r.fail) { D.fails = 0; D.n++; return true; }
      if (++D.fails >= 3 && D.on) { D.on = false; this.dnote = '직접 받기 3번 연속 실패 — 이번 수집은 클릭 방식으로 진행'; }
      return false;
    },
    async preflightDirect(page) {
      const row = findRows(document, this.cfg)[0];
      if (!row) return;
      this.setProg('상세 요청 직접 받기를 확인하는 중…');
      const D = this.direct, id = idOf(D.d, row.outerHTML);
      let r = id ? await this.dlim(() => directFetch(D.d, row, document, id)) : { fail: '행에서 번호를 읽지 못함' };
      const tok = rowToken(textOf(row));
      if (!r.fail && tok && !alnum(r.text).includes(tok)) r = { fail: '받은 내용에 이 행의 번호가 없음' };
      if (r.fail) {
        this.direct = null;
        this.dnote = '상세 요청 직접 받기를 쓸 수 없어 클릭 방식으로 진행합니다(이유: ' + r.fail + ')';
        this.setProg(this.dnote);
      } else (page.pref = new Map()).set(id, Promise.resolve(r)); // 첫 행은 이 결과를 그대로 쓴다
    },
    async grabById(id, key, doc) {
      const D = this.direct;
      if (!D || !D.on || !id) return null;
      const r = await this.dlim(() => directFetch(D.d, null, doc, id));
      return this.dok(D, r, key) ? { node: r.node, sig: r.text, id, src: 'direct' } : null;
    },
    // 한 행을 받는다: 직접 받기(다음 행 몇 건은 미리 요청) → 실패하면 captureRow(클릭). 결과 모양은 captureRow 와 같고, 직접이면 src:'direct'
    async grabRow(doc, cfg, finder, prevSig, st, page, key, row, ahead, timeoutMs) {
      const D = this.direct;
      let id = '';
      if (D) {
        id = idOf(D.d, row.outerHTML);
        if (D.on && id) {
          const map = page.pref || (page.pref = new Map());
          const get = (r, i) => { if (!map.has(i)) map.set(i, this.dlim(() => directFetch(D.d, r, doc, i))); return map.get(i); };
          const p = get(row, id);
          for (const [r2] of ahead || []) { const i2 = idOf(D.d, r2.outerHTML); if (i2) get(r2, i2); }
          const r = await p;
          map.delete(id);
          if (this.dok(D, r, key)) return { node: r.node, sig: r.text, id, src: 'direct' };
        }
      }
      const res = await captureRow(doc, cfg, finder, prevSig, timeoutMs != null ? timeoutMs : this.timeoutMs, st, key);
      if (id) res.id = id;
      return res;
    },
    async capturePage(page) {
      this.collecting = true;
      try { return await this.capturePage0(page); } finally { this.collecting = false; }
    },
    async capturePage0(page) {
      const st = page.st || this.state; // 동시 수집 쪽은 자기 상태를 쓴다
      const buf = page.buf; // 있으면 동시 수집 쪽: 모아 두었다가 차례대로 붙인다
      const pv = buf ? page : this; // prevSig 보관 위치
      const prog = (long, short) => { if (buf) this.pstat(page.label, short); else this.setProg(long); };
      const addLog = (lg) => (buf ? buf.push({ lgOnly: true, lg }) : this.log.push(lg));
      const first = findRows(page.doc, this.cfg);
      const sigFirst = first.length ? textOf(first[0]) : '';
      if (buf) {
        if (!first.length || this.dupFirst(page, sigFirst)) { page.end = true; this.markEnd(page.label); return 0; }
        styleFragment(page.doc); // 프레임이 다른 쪽으로 넘어가기 전에 스타일 복사본을 만들어 둔다
      } else {
        if (!first.length || (this.lastFirst && sigFirst === this.lastFirst)) { this.ended = true; return 0; }
        this.lastFirst = sigFirst;
        this.addPageMark(page.label);
      }
      const seen = new Set();
      let done = 0, skipped = 0, why = '', idle = 0;
      const hidden = () => page.doc.visibilityState === 'hidden';
      for (let round = 0; round < 1000; round++) {
        if (!this.open || st.stopped || page.cancel) break;
        // 글자는 지금(행이 화면에 붙어 있을 때) 읽어 둔다. 떨어져 나간 행의 innerText 는 칸 사이 공백이 빠져 다시 찾을 수 없다.
        const rows = findRows(page.doc, this.cfg).map((r) => [r, textOf(r)]).filter(([, k]) => !seen.has(k));
        if (!rows.length) {
          // 새 행이 없으면 목록을 내려서(가상 스크롤) 더 그려지는지 본다
          let sr = await scrollRowsMore(page.doc, this.cfg);
          // 행이 하나도 없으면: 상세 창을 닫을 때 목록을 다시 그리는 사이트일 수 있으므로 3초까지 다시 나타나기를 기다린다
          for (let w = 0; sr === false && w < 15 && this.open && !st.stopped && !page.cancel; w++) {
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
            while (this.open && !st.stopped && !page.cancel && hidden() && Date.now() - t0 < 60000) {
              prog(page.label + '쪽: 원래 화면(목록 창)이 가려져 목록 아래쪽이 그려지지 않는 것 같습니다. 원래 창을 잠깐 앞으로 보이게 하면 이어서 불러옵니다.  (전체 ' + this.count + '건 표시)', page.label + '쪽 화면 가려짐');
              await sleep(500);
            }
            if (hidden()) { why = '원래 창 가려짐(목록이 더 그려지지 않음)'; break; }
            idle = 0;
          }
          if (idle >= 20) { why = '목록 끝(내려도 새 행 없음)'; break; }
          continue;
        }
        idle = 0;
        for (let ri = 0; ri < rows.length; ri++) {
          const [r0, key] = rows[ri];
          if (!this.open || st.stopped || page.cancel) break;
          if (seen.has(key)) {
            addLog({ no: incNo(key), page: page.label, title: key.slice(0, 120), status: '건너뜀(같은 글자의 행)', reason: '' });
            continue;
          }
          seen.add(key);
          const no = incNo(key);
          const title = key.slice(0, 120);
          // 이미 본 건(이전에 불러온 번호)은 누르지 않고 건너뛴다. 번호를 못 찾은 행은 건너뛰지 않는다.
          if (this.skipSeen && no && this.seenRec[no]) {
            skipped++;
            const lgS = { no, page: page.label, title, status: '건너뜀(이미 본 건)', reason: '' };
            if (buf) buf.push({ skip: true, lg: lgS }); else { this.skipped++; this.log.push(lgS); }
            prog(page.label + '쪽 이미 본 건 ' + skipped + '건 건너뜀  (전체 ' + this.count + '건 표시)', page.label + '쪽 건너뜀 ' + skipped);
            continue;
          }
          while (st.paused && this.open && !st.stopped && !page.cancel) {
            if (this.retryPending && !buf) await this.retryFailedOn(page);
            await sleep(200);
          }
          if (this.retryPending && !buf && this.open && !st.stopped) await this.retryFailedOn(page);
          if (!this.open || st.stopped || page.cancel) break;
          done++;
          const lab = page.label + '쪽 ' + done + '번째' + (no ? ' ' + no : '') + (this.direct && this.direct.on && idOf(this.direct.d, r0.outerHTML) ? ' (직접)' : '') + '  (전체 ' + this.count + '건 표시' + (this.errors.length ? ', 실패 ' + this.errors.length : '') + ')' + (this.dnote ? ' · ' + this.dnote : '');
          st.note = buf ? null : (t) => this.setProg(lab + ' — ' + t);
          prog(lab, page.label + '쪽 ' + done + '번째');
          // 상세 창을 닫으면서 목록이 다시 그려졌을 수 있으므로 글자로 다시 찾는다
          const findRow = () => (r0.isConnected ? r0 : findRows(page.doc, this.cfg).find((x) => textOf(x) === key) || null);
          // 직접 받기용: 다음에 볼 행 3건(이미 본 건 건너뛰기 대상 제외)은 미리 요청해 둔다
          const ahead = this.direct && this.direct.on
            ? rows.slice(ri + 1).filter(([, k]) => !seen.has(k) && !(this.skipSeen && incNo(k) && this.seenRec[incNo(k)])).slice(0, 3) : null;
          let res;
          try { res = await this.grabRow(page.doc, this.cfg, findRow, pv.prevSig, st, page, key, r0, ahead); }
          catch (e) { res = { error: '오류: ' + (e && e.message) }; }
          st.note = null;
          if (!this.open) return 0;
          if (res.error === '중지됨') break;
          const lg = { no, page: page.label, title, status: '', reason: '' };
          if (!buf) this.log.push(lg);
          if (res.node) {
            if (!res.src) pv.prevSig = res.sig;
            if (buf) buf.push({ title, node: res.node, err: null, label: page.label, doc: page.doc, key, no, sig: res.sig, id: res.id, src: res.src, lg });
            else {
              const sec = this.addItem(title, res.node, null, page.label, page.doc);
              Object.assign(sec, { _key: key, _no: no, _pg: page, _sig: res.sig, _id: res.id, _src: res.src, _log: lg });
              this.lastKey = key;
            }
            lg.status = '불러옴';
            if (no && !buf) { this.seenRec[no] = Date.now(); saveSeen(this.seenRec); }
          } else {
            const err = page.label + '쪽 ' + done + '번째 [' + title.slice(0, 40) + '] ' + res.error;
            if (buf) buf.push({ title, node: null, err: res.error, errText: err, label: page.label, doc: page.doc, key, no, sig: '', id: res.id, lg });
            else {
              this.errors.push(err);
              const sec = this.addItem(title, null, res.error, page.label);
              Object.assign(sec, { _key: key, _no: no, _pg: page, _sig: '', _id: res.id, _log: lg, _failed: true, _err: err });
            }
            lg.status = '실패'; lg.reason = res.error;
          }
        }
      }
      if (buf) {
        // 동시 수집 쪽: 실패한 건은 쪽을 다 돈 뒤 이 프레임에서 한 번 더 시도한다(붙이기 전의 모음에서 바꿔 넣음)
        if (this.open && !st.stopped && !page.cancel) await this.retryBuf(page, st);
        return done + skipped;
      }
      // 이 쪽에서 실패한 건은 쪽을 다 돈 뒤 한 번 더 시도한다
      if (this.open && !this.state.stopped && this.items.some((x) => x._failed && x._pg === page)) await this.retryFailedOn(page);
      this.pageWhy = page.label + '쪽 ' + done + '건 처리' + (why ? '·' + why : '');
      this.setProg((this.state.stopped ? '중지했습니다. (전체 ' + this.count + '건)' : '전체 ' + this.count + '건 표시' + (this.errors.length ? ' / 실패 ' + this.errors.length + '건' : '')) +
        (this.skipped ? ' / 이미 본 건 ' + this.skipped + '건 건너뜀' : '') + '  [' + this.pageWhy + ']  ' + this.summary());
      // 모두 건너뛴 쪽도 "불러온 쪽"으로 센다(0 이면 마지막 페이지로 판단하므로)
      return done + skipped;
    },
    // ─── 동시 수집: 숨은 프레임 W개가 쪽을 나눠 맡고, 결과는 쪽 순서대로 붙인다 ───
    learnedKeys() { return ['noSpin', 'noTok', 'tokHit', 'tokMiss', 'stableNeed', 'probed', 'closeHow', 'autoMs', 'recentMs']; },
    newFrame() {
      const f = document.createElement('iframe');
      f.setAttribute('data-isv-frame', '1');
      f.setAttribute('sandbox', 'allow-scripts allow-same-origin allow-forms');
      f.style.cssText = 'position:fixed;left:-30000px;top:0;width:1400px;height:1000px;border:0;visibility:visible;';
      this.d.appendChild(f);
      return f;
    },
    // 프레임별 상태: 배운 값은 따로 쓰고, 중지·일시정지는 본 상태를 따른다
    mkWorkerState() {
      const me = this;
      const st = { closeFails: 0 };
      for (const k of ['stopped', 'paused']) Object.defineProperty(st, k, { enumerable: true, get() { return me.state[k]; }, set(v) { me.state[k] = v; } });
      return st;
    },
    startParallel(W, page1) {
      this.parallel = true; this.parallelRunning = true; this.pblocked = false; this.p1done = false;
      this.endLabel = Infinity; this.nextLabel = page1.label + 1; this.nextFlush = page1.label + 1;
      this.wdone = new Map(); this.wlive = new Map(); this.wstat = new Map(); this.firstRows = new Map();
      const r1 = findRows(document, this.cfg);
      if (r1.length) this.firstRows.set(page1.label, textOf(r1[0]));
      this.sent.textContent = '동시에 ' + W + '쪽씩 불러옵니다. (스크롤 없이 마지막 쪽까지 이어집니다.)';
      const ps = [];
      for (let i = 0; i < W; i++) { const f = this.newFrame(); this.wframes.push(f); ps.push(this.worker(f)); }
      return Promise.all(ps);
    },
    async worker(f) {
      const nx = this.cfg.next;
      const st = this.mkWorkerState();
      this.wstates.push(st);
      let ready = false; // 클릭 방식: 첫 쪽을 열어 두었는지
      while (this.open && !this.state.stopped) {
        while (this.state.paused && this.open && !this.state.stopped) await sleep(200);
        if (!this.open || this.state.stopped) break;
        const k = this.nextLabel;
        if (k >= this.endLabel) break;
        this.nextLabel++;
        for (const key of this.learnedKeys()) if (st[key] === undefined && this.state[key] !== undefined) st[key] = this.state[key];
        const page = { doc: null, url: '', num: k, label: k, buf: [], done: false, cancel: false, st, prevSig: '' };
        this.wlive.set(k, page);
        this.pstat(k, k + '쪽 불러오는 중');
        let doc = null, fail = false, url = '';
        if (nx.mode === 'url') {
          url = urlForLabel(this.pages[0].url, nx, k);
          const ok = await this.frameLoad(f, () => { f.src = url; });
          doc = ok ? this.frameDoc(f) : null;
          if (!doc) fail = true; else await this.waitRows(doc, 8000);
        } else {
          if (!ready || !this.frameDoc(f)) {
            const ok = await this.frameLoad(f, () => { f.src = this.pages[0].url; });
            if (!ok || !this.frameDoc(f)) fail = true;
            else { await this.waitRows(this.frameDoc(f), 8000); ready = true; }
          }
          if (!fail) { doc = await this.gotoPage(f, nx, k); if (doc === false) fail = true; }
        }
        if (!this.open) return;
        if (fail) {
          if (!this.pblocked && !this.state.stopped) { this.pblocked = true; this.blocked(url || null); }
          this.markEnd(k);
        } else if (!doc) {
          this.markEnd(k); // 그 쪽이 없음
        } else {
          page.doc = doc; page.url = doc.URL;
          try { await this.capturePage0(page); }
          catch (e) { this.errors.push(k + '쪽 오류: ' + (e && e.message)); page.end = true; this.markEnd(k); }
        }
        if (!this.open) return;
        this.wlive.delete(k); this.wstat.delete(k);
        if (page.doc && !page.end && !page.cancel) { this.wdone.set(k, page); this.flushPages(); }
        this.renderWProg();
      }
    },
    // 클릭 방식: 프레임을 k 쪽까지 넘긴다. 문서를 돌려줌 / null: 그 쪽이 없음 / false: 프레임을 열 수 없음
    async gotoPage(f, nx, k) {
      let stall = 0;
      for (let i = 0; i < 60 && this.open && !this.state.stopped; i++) {
        const doc = this.frameDoc(f);
        if (!doc) return false;
        const cur = currentPageNumByPager(doc, nx);
        if (cur === k) return doc;
        const link = findPagerLink(doc, nx, k);
        if (!link) return null;
        const before = (findRows(doc, this.cfg)[0] || {}).innerText || '';
        let navigated = false, moved = false;
        const onl = () => { navigated = true; };
        f.addEventListener('load', onl);
        fire(link);
        const t0 = Date.now();
        while (Date.now() - t0 < 20000) {
          await sleep(300);
          const d2 = this.frameDoc(f);
          if (!d2) continue;
          const r = findRows(d2, this.cfg);
          if ((navigated || d2 !== doc) && r.length) { moved = true; break; }
          if (r.length && (r[0].innerText || '') !== before) { moved = true; break; }
        }
        f.removeEventListener('load', onl);
        if (!moved) return null;
        const d3 = this.frameDoc(f);
        if (!d3) return false;
        if (currentPageNumByPager(d3, nx) <= cur) { if (++stall >= 2) return null; } else stall = 0; // 눌러도 앞으로 안 감
      }
      return null;
    },
    // 첫 행 글자로 마지막 쪽 판단: 낮은 쪽과 같으면 이 쪽이 끝(사이트가 범위 밖 쪽을 마지막 쪽으로 돌려줌)
    dupFirst(page, sig) {
      for (const [l, t] of this.firstRows) {
        if (t !== sig || l === page.label) continue;
        if (l < page.label) return true;
        this.markEnd(l); // 이미 등록된 더 높은 쪽이 끝
      }
      this.firstRows.set(page.label, sig);
      return false;
    },
    markEnd(l) {
      this.endLabel = Math.min(this.endLabel, l);
      for (const [k, p] of this.wlive) if (k >= this.endLabel) p.cancel = true;
      for (const k of [...this.wstat.keys()]) if (k >= this.endLabel) this.wstat.delete(k);
    },
    pstat(label, t) { this.wstat.set(label, t); this.renderWProg(); },
    renderWProg() {
      if (!this.parallel || !this.p1done || !this.open || this.state.stopped || !this.wstat.size) return;
      const ls = [...this.wstat.entries()].sort((a, b) => a[0] - b[0]).map((x) => x[1]);
      this.setProg((this.state.paused ? '일시정지 중 — ' : '') + '동시에 ' + ls.length + '쪽: ' + ls.join(' · ') +
        '  (전체 ' + this.count + '건 표시' + (this.errors.length ? ', 실패 ' + this.errors.length : '') + ')' + (this.dnote ? ' · ' + this.dnote : ''));
    },
    // 끝난 쪽을 쪽 번호 순서대로 화면에 붙인다(첫 쪽이 끝난 뒤부터)
    flushPages() {
      if (!this.p1done) return;
      let n = 0;
      while (this.nextFlush < this.endLabel && this.wdone.has(this.nextFlush)) {
        this.flushPage(this.wdone.get(this.nextFlush));
        this.wdone.delete(this.nextFlush); this.nextFlush++; n++;
      }
      if (n) this.renderWProg();
    },
    flushPage(page) {
      this.pages.push(page);
      this.addPageMark(page.label);
      for (const e of page.buf) {
        this.log.push(e.lg);
        if (e.skip) { this.skipped++; continue; }
        if (e.lgOnly) continue;
        if (e.node) {
          const sec = this.addItem(e.title, e.node, null, e.label, e.doc);
          Object.assign(sec, { _key: e.key, _no: e.no, _pg: page, _sig: e.sig, _id: e.id, _src: e.src, _log: e.lg });
          if (e.no) { this.seenRec[e.no] = Date.now(); saveSeen(this.seenRec); }
        } else {
          this.errors.push(e.errText);
          const sec = this.addItem(e.title, null, e.err, e.label);
          Object.assign(sec, { _key: e.key, _no: e.no, _pg: page, _sig: '', _id: e.id, _log: e.lg, _failed: true, _err: e.errText });
        }
      }
      page.buf = null; page.flushed = true;
    },
    // 동시 수집 쪽에서 실패한 건을 모음 안에서 한 번 더 불러온다
    async retryBuf(page, st) {
      const doc = page.doc;
      for (const e of page.buf) {
        if (!this.open || st.stopped || page.cancel) break;
        if (e.node || !e.err) continue;
        const finder = () => {
          const rows = findRows(doc, this.cfg);
          return (e.no && rows.find((r) => incNo(textOf(r)) === e.no)) || rows.find((r) => textOf(r) === e.key) || null;
        };
        let res = await this.grabById(e.id, e.key, doc);
        if (!res) {
          if (!finder() && !(await seekRow(doc, this.cfg, finder, st))) { e.lg.reason += ' / 다시 시도: 목록에서 행을 찾지 못함'; continue; }
          try { res = await captureRow(doc, this.cfg, finder, '', this.timeoutMs, st, e.key); }
          catch (er) { res = { error: '오류: ' + (er && er.message) }; }
        }
        if (res.error === '중지됨') break;
        if (!res.node) { e.lg.reason = res.error + ' / 다시 시도도 실패'; continue; }
        e.node = res.node; e.err = null; e.sig = res.sig; e.src = res.src;
        e.lg.status = '불러옴'; e.lg.reason = '다시 불러와 성공';
      }
    },
    finishParallel() {
      this.parallelRunning = false;
      this.wstat.clear();
      if (!this.open) return;
      const stopped = this.state.stopped;
      this.ended = true;
      if (!this.pblocked) this.sent.textContent = stopped ? '중지했습니다.' : '마지막입니다. (전체 ' + this.count + '건)';
      const lastL = (isFinite(this.endLabel) ? this.endLabel : this.nextLabel) - 1;
      this.pageWhy = this.pages[0].label + '~' + lastL + '쪽 동시 수집·' + (this.pblocked ? '다음 쪽을 불러올 수 없음' : stopped ? '중지' : '마지막 쪽 확인');
      this.setProg((stopped ? '중지했습니다. (전체 ' + this.count + '건)' : '전체 ' + this.count + '건 표시' + (this.errors.length ? ' / 실패 ' + this.errors.length + '건' : '')) +
        (this.skipped ? ' / 이미 본 건 ' + this.skipped + '건 건너뜀' : '') + '  [' + this.pageWhy + ']  ' + this.summary());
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
    // ─── 번호 조회: 사이트 검색창에 번호를 넣어 일치하는 건을 하나씩 열어 붙인다 ───
    // 번호 조회용 행 찾기: (1) 학습 행 → (2) 클래스 조건 완화 → (3) 둘 다 없을 때만 문서 전체의 같은 태그
    searchRows(no, doc) {
      const d = doc || document;
      const cfg = this.cfg;
      const WL = globalThis.ISVWorklog;
      if (!cfg || !cfg.row || !no || !(WL && WL.hasNo)) return [];
      const match = (r) => WL.hasNo(textOf(r), no);
      const seen = new Set();
      const out = [];
      const add = (list) => {
        for (const r of list) {
          if (!seen.has(r) && match(r)) { seen.add(r); out.push(r); }
        }
      };
      add(findRows(d, cfg));
      add(findRows(d, looseRowCfg(cfg)));
      if (!out.length && cfg.row.rowTag) {
        const modal = findModal(d, cfg);
        const low = String(no).toLowerCase();
        const cands = [...d.getElementsByTagName(cfg.row.rowTag)].filter((el) => {
          if (isOurs(el) || (modal && modal.contains(el))) return false;
          if (!rawText(el).toLowerCase().includes(low)) return false;
          if (!isVisible(el) || !match(el)) return false;
          if (isTextInput(el) || [...el.querySelectorAll('input,textarea')].some(isTextInput)) return false;
          return true;
        });
        for (const el of cands) {
          if (!cands.some((o) => o !== el && el.contains(o))) out.push(el);
        }
      }
      if (out.length > 1) {
        const inFirst = out.filter((r) => WL.hasNo([...r.children].slice(0, 2).map(textOf).join(' '), no));
        if (inFirst.length && inFirst.length < out.length) {
          const firstSet = new Set(inFirst);
          return inFirst.concat(out.filter((r) => !firstSet.has(r)));
        }
      }
      return out;
    },
    cfgForSearchRow(row) {
      if (this.searchTargetPath && row && resolvePath(row, this.searchTargetPath)) {
        return Object.assign({}, this.cfg, { row: Object.assign({}, this.cfg.row, { targetPath: this.searchTargetPath }) });
      }
      return this.cfg;
    },
    // 조회한 행의 상세를 연다: 조회 시간에 맞춰 대기 시간을 늘리고, 열리지 않으면 다른 클릭 대상으로 한 번 더 시도한다.
    async captureSearched(doc, finder, prevSig, rs, pg, key, row, no, took, useGrab) {
      const tm = Math.max(this.timeoutMs, Math.min(30000, Math.round((took || 0) * 1.5)));
      const cfgUse = this.cfgForSearchRow(row);
      const run = async (cfg, allowGrab) => {
        try {
          return allowGrab
            ? await this.grabRow(doc, cfg, finder, prevSig, rs, pg, key, row, null, tm)
            : await captureRow(doc, cfg, finder, prevSig, tm, rs, key);
        } catch (e) {
          return { error: '오류: ' + (e && e.message) };
        }
      };
      let res = await run(cfgUse, useGrab);
      if (!this.open || res.node || res.error === '중지됨') return res;
      if (String(res.error || '').startsWith('상세 창이 열리지 않음')) {
        const live = finder() || (row && row.isConnected ? row : null);
        const curTarget = live ? clickTargetOf(live, cfgUse) : null;
        const alt = live ? altClickTarget(live, curTarget, no) : null;
        const tp = alt ? relPath(live, alt) : null;
        if (tp) {
          const retryCfg = Object.assign({}, this.cfg, { row: Object.assign({}, this.cfg.row, { targetPath: tp }) });
          if (clickTargetOf(live, retryCfg) !== curTarget) {
            const r2 = await run(retryCfg, false);
            if (res.id && !r2.id) r2.id = res.id;
            res = r2;
            if (res.node) this.searchTargetPath = tp;
          }
        }
      }
      return res;
    },
    // 조회·복원 공통 대기: 클릭 전에 네트워크 카운터와 목록 DOM 감시기를 걸고, 끝날 때 모두 해제한다.
    async waitSearch(kick, st, decide, ctx) {
      // 숨은 화면은 조회하면 문서가 통째로 바뀔 수 있어, 지금 문서를 계속 따라간다
      const docNow = () => (ctx && ctx.frame ? this.frameDoc(ctx.frame) : document);
      let doc = docNow();
      if (!doc) return { error: '조회 화면을 열지 못함' };
      const cfg = this.cfg;
      const loose = looseRowCfg(cfg);
      const cSel = cfg.row.containerSel;
      const cSelLoose = cfg.row.containerSelLoose;
      const rowTag = cfg.row.rowTag;
      const sig = cfg.row.rowSig || [];
      const getContainer = () => {
        const r = findRows(doc, loose);
        if (r.length) return r[0].parentElement;
        let c = q(doc, cSel);
        if (c && isOurs(c)) c = null;
        if (!c && cSelLoose) c = qa(doc, cSelLoose).find((e) => !isOurs(e)) || null;
        return c;
      };
      const getRows = () => findRows(doc, loose);
      let listEl = getContainer();
      const before = getRows().map(textOf).join('\n');
      const runId = (this.netRun = (this.netRun || 0) + 1);
      const net = { started: 0, pending: 0 };
      const t0 = Date.now();
      let idleSince = t0;
      let last = before;
      let stableSince = t0;
      let listTouched = false;
      const onNet = (e) => {
        try {
          const d = JSON.parse(e.detail);
          if (!d || d.run !== runId) return;
          const prevPending = net.pending;
          net.started = Number(d.started) || 0;
          net.pending = Number(d.pending) || 0;
          if (net.pending > 0) idleSince = 0;
          else if (prevPending > 0 || !idleSince) idleSince = Date.now();
        } catch (er) { /* 무시 */ }
      };
      const isInContainer = (el, modal) => {
        if (!el || el.nodeType !== 1 || isOurs(el) || (modal && modal.contains(el))) return false;
        if (listEl && listEl.isConnected && listEl.contains(el)) return true;
        const cur = getContainer();
        if (cur) {
          listEl = cur;
          if (cur.contains(el)) return true;
        }
        try { if (cSel && el.closest(cSel)) return true; } catch (e) { /* 무시 */ }
        try { if (cSelLoose && el.closest(cSelLoose)) return true; } catch (e) { /* 무시 */ }
        return false;
      };
      const isRowLike = (e) => e.tagName === rowTag && (rowTag !== 'DIV' || e.getAttribute('role') === 'row' || (sig.length > 0 && stableClasses(e).some((c) => sig.includes(c))));
      const hasContainerOrRow = (n, modal) => {
        if (!n || n.nodeType !== 1 || isOurs(n) || (modal && modal.contains(n))) return false;
        if (listEl && (n === listEl || n.contains(listEl))) return true;
        try { if (cSel && (n.matches(cSel) || n.querySelector(cSel))) return true; } catch (e) { /* 무시 */ }
        try { if (cSelLoose && (n.matches(cSelLoose) || n.querySelector(cSelLoose))) return true; } catch (e) { /* 무시 */ }
        if (rowTag) {
          if (isRowLike(n)) return true;
          for (const e of n.getElementsByTagName(rowTag)) if (isRowLike(e)) return true;
        }
        return false;
      };
      const mo = new MutationObserver((muts) => {
        const modal = findModal(doc, cfg);
        let hit = false;
        for (const m of muts) {
          const el = m.target && (m.target.nodeType === 1 ? m.target : m.target.parentElement);
          if (!el || isOurs(el)) continue;
          if (isInContainer(el, modal)) { hit = true; break; }
          if (m.type === 'childList') {
            for (const n of m.addedNodes) if (hasContainerOrRow(n, modal)) { hit = true; break; }
            if (hit) break;
            for (const n of m.removedNodes) if (hasContainerOrRow(n, modal)) { hit = true; break; }
            if (hit) break;
          }
        }
        if (hit) {
          listTouched = true;
          stableSince = Date.now();
        }
      });
      let leaving = false, movedAt = 0, win = null;
      const onLeave = () => { leaving = true; };
      const attach = () => {
        doc.addEventListener('isv-net', onNet);
        doc.dispatchEvent(new CustomEvent('isv-net-start', { detail: runId }));
        mo.observe(doc.body || doc.documentElement, { childList: true, subtree: true, characterData: true });
        win = doc.defaultView;
        if (win) win.addEventListener('beforeunload', onLeave);
      };
      const detach = () => {
        try {
          doc.dispatchEvent(new CustomEvent('isv-net-stop'));
          doc.removeEventListener('isv-net', onNet);
          if (win) win.removeEventListener('beforeunload', onLeave);
        } catch (e) { /* 이미 닫힌 문서 */ }
        try { mo.disconnect(); } catch (e) { /* 무시 */ }
      };
      attach();
      try {
        kick();
        let sec = -1;
        while (true) {
          await sleep(150);
          if (!this.open || (st && st.stopped)) return { error: '중지됨' };
          const now = Date.now();
          const elapsed = now - t0;
          const s2 = Math.floor(elapsed / 1000);
          if (s2 !== sec) {
            sec = s2;
            if (st && st.note) st.note('조회 응답 대기 ' + s2 + '초');
          }
          const nd = docNow();
          if (!nd) {
            if (elapsed >= 90000) return { error: '조회 결과 화면을 읽지 못함' };
            continue;
          }
          if (nd !== doc) {
            // 조회로 페이지가 새로 열림: 새 문서에 다시 붙는다
            detach();
            doc = nd; listEl = null; leaving = false; movedAt = now;
            net.started = 0; net.pending = 0; idleSince = now;
            listTouched = true; stableSince = now;
            attach();
          }
          if (movedAt && doc.readyState !== 'complete' && now - movedAt < 10000) stableSince = now;
          const rows = getRows();
          const cur = rows.map(textOf).join('\n');
          if (cur !== last) {
            last = cur;
            stableSince = now;
            if (cur !== before) listTouched = true;
          }
          const stableMs = now - stableSince;
          const idleMs = net.pending === 0 && idleSince ? now - idleSince : 0;
          const moving = leaving && !(listTouched && stableMs >= 3000); // 새 페이지 응답을 기다리는 중
          const limit = net.pending > 0 || moving ? 90000 : 30000;
          const atLimit = elapsed >= limit;
          const isWaitRow = rows.length === 1 && rows[0].children.length <= 1 && cur.length < 40 && LOADING_TEXT.test(cur);
          const hasRows = rows.length > 0 && !isWaitRow;
          if (moving && !atLimit) continue;
          const out = decide({ doc, moved: !!movedAt, elapsed, net, idleMs, listTouched, stableMs, hasRows, last, atLimit });
          if (out !== undefined) return out;
          if (atLimit) return { error: listTouched || !last.trim() ? '조회 결과에 없음' : '조회 결과가 바뀌지 않음(시간 초과)' };
        }
      } finally {
        detach();
      }
    },
    // 조회할 화면을 정한다: 숨은 화면(기본) → 막혀 있으면 지금 화면.
    // 조회하면 페이지가 새로 열리는 사이트에서는 지금 화면에서 조회하면 이 코드도 함께 사라지기 때문이다.
    async searchCtx(st) {
      if (this.sframeBad) return { frame: null, doc: document };
      const ready = () => { const d = this.sframe && this.frameDoc(this.sframe); return d && resolveSearch(d, this.cfg) ? d : null; };
      let d = ready();
      if (d) return { frame: this.sframe, doc: d };
      if (this.sframe) this.sframe.remove();
      const f = this.sframe = this.newFrame();
      if (st && st.note) st.note('조회 화면 준비 중');
      const ok = await this.frameLoad(f, () => { f.src = location.href; });
      const t0 = Date.now();
      while (ok && this.open && !(st && st.stopped) && !(d = ready()) && Date.now() - t0 < 8000) await sleep(200);
      if (d) {
        await sleep(500); // 화면 스크립트가 버튼을 준비할 시간
        d = ready();
      }
      if (d) return { frame: f, doc: d };
      if (this.open && !(st && st.stopped)) this.sframeBad = true;
      f.remove(); this.sframe = null;
      return { frame: null, doc: document };
    },
    async searchRow(no, st) {
      const ctx = await this.searchCtx(st);
      if (!this.open || st.stopped) return { error: '중지됨' };
      const left = findModal(ctx.doc, this.cfg);
      if (left) await closeModal(ctx.doc, this.cfg, left, st);
      if (!this.open || st.stopped) return { error: '중지됨' };
      const rsv = resolveSearch(ctx.doc, this.cfg);
      if (!rsv) return { error: '입력 칸 또는 [조회] 버튼을 찾지 못함' };
      const { input, btn } = rsv;
      let onHide = null;
      if (ctx.frame) copyConditions(document, ctx.doc, this.cfg, input);
      else {
        if (this.sOrig === undefined) this.sOrig = input.value;
        this.sDirty = true;
        // 지금 화면이 새로 열리면 뷰어가 멈추므로, 열린 화면에서 이어보기를 자동으로 시작하게 표시해 둔다
        onHide = () => {
          try {
            sessionStorage.setItem('isv-autostart', '1');
            sessionStorage.setItem('isv-autofilter', this.fIn.value);
            if (this.vw && this.vw !== window) this.vw.close();
          } catch (e) { /* 무시 */ }
        };
        window.addEventListener('pagehide', onHide);
      }
      try {
        return await this.waitSearch(() => {
          setInputVal(input, no);
          if (btn) fire(btn);
          else pressEnter(input);
        }, st, (w) => this.judgeSearch(no, w), ctx);
      } finally {
        if (onHide) window.removeEventListener('pagehide', onHide);
      }
    },
    // 조회 결과 판정: 찾음 {row,key,took,doc} / 못 찾음 {error} / 더 기다림 undefined
    judgeSearch(no, w) {
      const matches = this.searchRows(no, w.doc);
      const pick = () => ({ row: matches[0], key: textOf(matches[0]), took: w.elapsed, doc: w.doc });
      if (w.atLimit) {
        if (matches.length) return pick();
        return { error: w.listTouched || !w.last.trim() ? '조회 결과에 없음' : '조회 결과가 바뀌지 않음(시간 초과)' };
      }
      if (matches.length) {
        if (w.listTouched && w.stableMs >= 500 && ((w.net.pending === 0 && w.idleMs >= 300) || w.stableMs >= 2000)) return pick();
        if (!w.listTouched && w.net.started > 0 && w.net.pending === 0 && w.idleMs >= 1000) return pick();
        return undefined;
      }
      const spin = () => spinVisible(w.doc.body);
      if (w.net.started > 0 && w.net.pending === 0 && w.idleMs >= 1500 && w.stableMs >= 1500 && !spin()) {
        return { error: '조회 결과에 없음' };
      }
      if (w.net.started === 0 && w.listTouched && w.hasRows && w.stableMs >= 3000 && !spin()) {
        return { error: '조회 결과에 없음' };
      }
      // 페이지가 새로 열렸는데 목록이 비어 있음
      if (w.moved && w.net.pending === 0 && w.stableMs >= 6000 && !spin()) return { error: '조회 결과에 없음' };
      return undefined;
    },
    async restoreSearch() {
      if (!this.sDirty || !this.open) return;
      const hasNormal = this.pages && this.pages.some((p) => !p.search);
      if (!hasNormal) return; // 번호로만 조회한 뷰어에서는 화면을 그대로 둔다
      const rsv = resolveSearch(document, this.cfg);
      if (!rsv) return;
      const { input, btn } = rsv;
      await this.waitSearch(() => {
        setInputVal(input, this.sOrig === undefined ? '' : this.sOrig);
        if (btn) fire(btn);
        else pressEnter(input);
      }, null, (w) => {
        if (w.atLimit) return true;
        if (w.listTouched && w.hasRows && w.stableMs >= 500 && ((w.net.pending === 0 && w.idleMs >= 300) || w.stableMs >= 2000)) return true;
        if (w.net.started > 0 && w.net.pending === 0 && w.idleMs >= 1500) return true;
        return undefined;
      });
      if (this.open) this.sDirty = false;
    },
    async searchMissing() {
      if (this.searching || !this.open) return;
      if (!this.cfg || !this.cfg.search || !resolveSearch(document, this.cfg)) {
        this.fSt.textContent = '번호 조회가 학습되지 않았거나 현재 화면에서 입력 칸/[조회] 버튼을 찾지 못했습니다. 검색 화면에서 [조회 학습]을 먼저 하세요.';
        return;
      }
      const WL = globalThis.ISVWorklog;
      const learned = {};
      if (this.state) for (const k of this.learnedKeys()) if (this.state[k] !== undefined) learned[k] = this.state[k];
      const rs = this.sstate = Object.assign(learned, { stopped: false, closeFails: 0, paused: false });
      this.searching = true;
      let found = 0, notFound = 0, failed = 0;
      try {
        if (this.collecting || this.loading || this.parallelRunning || this.refreshing) {
          this.setProg('불러오기가 끝나면 조회합니다');
          this.fSt.textContent = '불러오기가 끝나면 조회합니다';
          while (this.open && !rs.stopped && (this.collecting || this.loading || this.parallelRunning || this.refreshing)) {
            await sleep(300);
          }
        }
        if (!this.open || rs.stopped) return;
        if (!this.filter || !this.filter.length) {
          this.fSt.textContent = '조회할 목록이 없습니다.';
          return;
        }
        const hasItem = (no) => {
          const low = String(no).toLowerCase();
          return this.items.some((sec) => {
            if (sec._q && String(sec._q).toLowerCase() === low) return true;
            if (sec._no && String(sec._no).toLowerCase() === low) return true;
            return !!(WL && WL.hasNo && WL.hasNo(sec._title, no));
          });
        };
        const todo = [];
        const seenQ = new Set();
        for (const row of this.filter) {
          const no = WL && WL.pickNo ? WL.pickNo(row.cells) : '';
          if (!no) continue;
          const low = no.toLowerCase();
          if (seenQ.has(low) || hasItem(no)) continue;
          seenQ.add(low);
          todo.push(no);
        }
        if (!todo.length) {
          clearTimeout(this.fTimer); this.fTimer = null;
          this.applyFilter(true);
          this.fSt.textContent += '\n(조회할 새 번호가 없습니다.)';
          return;
        }
        if (!this.searchPage) {
          this.searchPage = { doc: document, url: location.href, num: 0, label: '조회', search: true };
          this.pages.push(this.searchPage);
        }
        const pg = this.searchPage;
        for (let idx = 0; idx < todo.length; idx++) {
          while (this.state && this.state.paused && this.open && !rs.stopped) await sleep(200);
          if (!this.open || rs.stopped) break;
          const no = todo[idx];
          const lab = '조회 ' + (idx + 1) + ' / ' + todo.length + ' ' + no;
          this.setProg(lab);
          this.fSt.textContent = lab;
          if (this.qFail) this.qFail.delete(no.toLowerCase());
          rs.note = (t) => this.setProg(lab + ' — ' + t);
          const sr = await this.searchRow(no, rs);
          rs.note = null;
          if (!this.open) return;
          if (sr.error === '중지됨') break;
          if (sr.error) {
            notFound++;
            if (this.qFail) this.qFail.set(no.toLowerCase(), sr.error);
            this.log.push({ no, page: pg.label, title: no, status: '못 찾음', reason: sr.error });
            continue;
          }
          const key = sr.key;
          const firstNo = incNo(key);
          const rowNo = firstNo && firstNo.toLowerCase() === no.toLowerCase() ? firstNo : no;
          const title = key.slice(0, 120);
          const finder = () => this.searchRows(no, sr.doc)[0] || null;
          const prevSig = this.lastKey === key ? '' : this.prevSig;
          rs.note = (t) => this.setProg(lab + ' — ' + t);
          const res = await this.captureSearched(sr.doc, finder, prevSig, rs, pg, key, sr.row, no, sr.took, true);
          rs.note = null;
          if (!this.open) return;
          if (res.error === '중지됨') break;
          const lg = { no: rowNo, page: pg.label, title, status: '', reason: '' };
          this.log.push(lg);
          if (res.node) {
            found++;
            if (!res.src) this.prevSig = res.sig;
            const sec = this.addItem(title, res.node, null, pg.label, sr.doc);
            Object.assign(sec, { _key: key, _no: rowNo, _q: no, _pg: pg, _sig: res.sig, _id: res.id, _src: res.src, _log: lg });
            this.lastKey = key;
            lg.status = '불러옴';
            if (rowNo) { this.seenRec[rowNo] = Date.now(); saveSeen(this.seenRec); }
          } else {
            failed++;
            const err = pg.label + ' ' + no + ' [' + title.slice(0, 40) + '] ' + res.error;
            this.errors.push(err);
            const sec = this.addItem(title, null, res.error, pg.label);
            Object.assign(sec, { _key: key, _no: rowNo, _q: no, _pg: pg, _sig: '', _id: res.id, _log: lg, _failed: true, _err: err });
            lg.status = '실패'; lg.reason = res.error;
          }
        }
        if (this.state) for (const k of this.learnedKeys()) if (rs[k] !== undefined) this.state[k] = rs[k];
        if (this.open) await this.restoreSearch();
      } catch (e) {
        // 조용히 멈추지 않게 이유를 화면에 남긴다
        const m = '조회 중 오류: ' + (e && e.message);
        this.errors.push(m);
        if (this.open) { this.setProg(m); this.fSt.textContent = m; }
        return;
      } finally {
        this.searching = false;
        if (this.open) this.resumeLoadNext();
      }
      if (!this.open) return;
      clearTimeout(this.fTimer);
      this.fTimer = null;
      this.applyFilter(true);
      this.setProg((rs.stopped ? '조회 중지: ' : '조회 완료: ') + '찾음 ' + found + ' · 못 찾음 ' + notFound + ' · 실패 ' + failed);
    },
    async loadNext() {
      if (this.loading || this.refreshing || this.searching || this.ended || !this.open || this.state.stopped || this.parallel) return;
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
      if (this.sstate) this.sstate.stopped = true;
      clearInterval(this.rTimer);
      if (this.hlWins) { this.clearHl('isv-hit'); this.clearHl('isv-cur'); }
      clearTimeout(this.sTimer);
      try { this.io && this.io.disconnect(); this.sio && this.sio.disconnect(); this.fio && this.fio.disconnect(); } catch (e) { /* 무시 */ }
      if (this.onResize && this.rzWin) { try { this.rzWin.removeEventListener('resize', this.onResize); } catch (e) { /* 창이 이미 닫힘 */ } }
      if (this.d) { try { this.d.close(); } catch (e) { /* 무시 */ } this.d.remove(); }
      clearInterval(this.winPoll);
      if (this.vw && this.vw !== window) { try { this.vw.close(); } catch (e) { /* 무시 */ } }
      timerWin = window;
      for (const f of this.wframes || []) { try { f.remove(); } catch (e) { /* 무시 */ } }
      this.wframes = [];
      this.d = null; this.frame = null; this.sframe = null;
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
        .dz{margin-top:10px;border-top:1px solid #e5e7eb;padding-top:8px;color:#374151}
        .dz textarea.dpin{display:block;height:60px;white-space:pre-wrap;margin-top:6px}
        .qz{margin-top:8px;border-top:1px solid #e5e7eb;padding-top:8px;color:#374151}
        .qz textarea.qin{display:block;height:70px;margin-top:4px;white-space:pre-wrap}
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
          <div class="qz nr">
            <b>번호로 조회</b>
            <textarea class="qin" placeholder="예: 2026-12-18 REQ-1234 (한 줄에 한 건, 날짜 없이 번호만 넣어도 됩니다)"></textarea>
            <div class="row"><button class="x pri qgo">번호로 조회</button></div>
          </div>
          <div class="row nr" style="align-items:center">
            <button class="x flearn">항목 학습</button>
            <span class="fst" style="font-size:12px;color:#4b5563"></span>
            <button class="x slearn">조회 학습</button>
            <span class="sst" style="font-size:12px;color:#4b5563"></span>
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
          <div class="dz nr">
            <b>상세 요청 직접 받기 (선택)</b>
            <div class="row"><button class="x dlearn">상세 요청 학습(자동)</button></div>
            <textarea class="dpin" placeholder="F12 → Network → 상세 요청 우클릭 → Copy → Copy as fetch 붙여넣기"></textarea>
            <div class="row"><button class="x dpaste">붙여넣은 요청으로 학습</button></div>
            <div class="opt"><label><input type="checkbox" class="ddo" checked> 상세 요청 직접 받기</label> <span class="dst"></span></div>
          </div>
          <div class="opt">건당 최대 대기 <input type="number" min="2" max="60" class="to" value="6"> 초</div>
          <div class="opt">동시에 불러올 쪽 수 <input type="number" min="1" max="4" class="wk" value="3"> (1이면 예전처럼 한 쪽씩)</div>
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
      const runQ = () => {
        const text = $('.qin').value;
        if (!text.trim()) { this.setStatus('조회할 인시던트 번호를 입력하세요.'); return; }
        this.preWin = null;
        if ($('.vwin').checked) { try { this.preWin = window.open('', VIEW_WIN, 'popup=yes,width=1280,height=900'); } catch (e) { /* 무시 */ } }
        this.setStatus('번호 조회를 준비하는 중…'); this.hide(); viewer.waitStarted = false; broadcast({ cmd: 'search-start', text });
      };
      $('.qgo').onclick = runQ;
      $('.qin').addEventListener('keydown', (e) => {
        if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) { e.preventDefault(); runQ(); }
      });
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
      $('.flearn').onclick = () => {
        const mode = modeOf();
        this.box.classList.toggle('pastemode', mode === 'paste');
        this.setLearning(true);
        this.dg.style.display = 'none';
        this.pin.value = ''; this.pm.textContent = '';
        this.setStatus('항목 학습을 준비하는 중…');
        clearTimeout(this.flearnT);
        this.flearnT = setTimeout(() => {
          this.setLearning(false);
          this.setStatus('목록이 있는 화면에서 학습한 설정을 찾지 못했습니다. 먼저 [학습]을 하세요.');
        }, 4000);
        broadcast({ cmd: 'field-learn', mode });
      };
      $('.slearn').onclick = () => {
        const mode = modeOf();
        this.box.classList.toggle('pastemode', mode === 'paste');
        this.setLearning(true);
        this.dg.style.display = 'none';
        this.pin.value = ''; this.pm.textContent = '';
        this.setStatus('조회 학습을 준비하는 중…');
        clearTimeout(this.slearnT);
        this.slearnT = setTimeout(() => {
          this.setLearning(false);
          this.setStatus('학습한 설정을 찾지 못했습니다. 먼저 [학습]을 하세요.');
        }, 4000);
        broadcast({ cmd: 'search-learn', mode });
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
      const wk = $('.wk');
      loadStore().then((s) => {
        to.value = Number(s.opts.timeoutSec) || 6;
        wk.value = s.opts.workers === undefined || isNaN(parseInt(s.opts.workers, 10)) ? 3 : s.opts.workers;
        sk.checked = s.opts.skipSeen === true;
        $('.vwin').checked = s.opts.viewWin !== false;
        if (s.opts.panelPos) this.place(s.opts.panelPos.right, s.opts.panelPos.bottom);
        const r = root.querySelector('input[name=lm][value="' + (s.opts.learnMode === 'paste' ? 'paste' : 'click') + '"]');
        if (r) r.checked = true;
      });
      const sk = $('.sk');
      // 상세 요청 직접 받기: 목록이 있는 프레임이 처리한다(없으면 잠시 뒤 안내)
      const dwatch = () => { clearTimeout(this.dT); this.dT = setTimeout(() => this.setStatus('목록이 있는 화면에서 학습한 설정을 찾지 못했습니다. 먼저 [학습]을 하세요.'), 2500); };
      $('.dlearn').onclick = () => { this.setStatus('상세 요청 학습을 시작합니다…'); dwatch(); broadcast({ cmd: 'direct-learn' }); };
      $('.dpaste').onclick = () => {
        const v = $('.dpin').value.trim();
        if (!v) { this.setStatus('붙여넣은 내용이 없습니다.'); return; }
        this.setStatus('붙여넣은 요청으로 학습을 시작합니다…'); dwatch(); broadcast({ cmd: 'direct-paste', text: v });
      };
      $('.ddo').onchange = () => broadcast({ cmd: 'set-opts', opts: { direct: $('.ddo').checked } });
      this.refreshDirect();
      $('.vwin').onchange = () => broadcast({ cmd: 'set-opts', opts: { viewWin: $('.vwin').checked } });
      sk.onchange = () => broadcast({ cmd: 'set-opts', opts: { skipSeen: sk.checked } });
      $('.sclr').onclick = () => { if (confirm('본 건 기록을 모두 지울까요? 다음 이어보기에서 모든 건을 다시 불러옵니다.')) broadcast({ cmd: 'clear-seen' }); };
      to.onchange = () => broadcast({ cmd: 'set-opts', opts: { timeoutSec: Math.max(2, Math.min(60, Number(to.value) || 6)) } });
      wk.onchange = () => { const n = parseInt(wk.value, 10); broadcast({ cmd: 'set-opts', opts: { workers: Math.max(1, Math.min(4, isNaN(n) ? 3 : n)) } }); };
      (document.body || document.documentElement).appendChild(host);
      this.host = host;
    },
    closePreWin() {
      try { if (this.preWin && !this.preWin.closed && (!viewer.vw || viewer.vw !== this.preWin || !viewer.open)) this.preWin.close(); } catch (e) { /* 무시 */ }
      this.preWin = null;
    },
    setStatus(t) { if (!this.host) this.build(); clearTimeout(this.dT); clearTimeout(this.flearnT); clearTimeout(this.slearnT); this.stEl.textContent = t; },
    // 배운 상세 요청이 있는지, 직접 받기 사용 여부를 패널에 맞춘다
    refreshDirect() {
      if (!this.root) return;
      loadStore().then((s) => {
        this.root.querySelector('.ddo').checked = s.opts.direct !== false;
        const cfgs = Object.values(s.paths);
        this.root.querySelector('.dst').textContent = cfgs.some((c) => c.direct) ? '(배운 요청 있음)' : '(배운 요청 없음)';
        const fst = this.root.querySelector('.fst');
        if (fst) {
          const done = [];
          if (cfgs.some((c) => c.fields && c.fields.user)) done.push('사용자');
          if (cfgs.some((c) => c.fields && c.fields.dept)) done.push('부서');
          if (cfgs.some((c) => c.fields && c.fields.work)) done.push('작업내용');
          if (cfgs.some((c) => c.fields && c.fields.cmt)) done.push('코멘트');
          fst.textContent = done.length ? '(' + done.join('·') + ' 학습됨)' : '(미학습)';
        }
        const sst = this.root.querySelector('.sst');
        if (sst) {
          sst.textContent = cfgs.some((c) => c.search && c.search.input) ? '(학습됨)' : '(미학습)';
        }
      });
    },
    setLearning(on) { if (!this.host) this.build(); this.box.classList.toggle('learning', !!on); },
    pasteOk(t) { if (!this.host) this.build(); clearTimeout(this.pasteT); this.pm.textContent = t; this.pin.value = ''; },
    addDiag(t) { if (!this.host) this.build(); this.dg.style.display = 'block'; this.dg.value += (this.dg.value ? '\n\n' : '') + t; },
    viewStarted() { viewer.waitStarted = false; if (this.host) this.hide(); },
  };

  // 다음 페이지 이동 후 자동 이어보기(프레임 차단 사이트 대비)
  if (sessionStorage.getItem('isv-autostart') === '1') {
    const flt = sessionStorage.getItem('isv-autofilter') || '';
    sessionStorage.removeItem('isv-autostart');
    sessionStorage.removeItem('isv-autofilter');
    setTimeout(() => viewer.tryStart(flt), 1000);
  }
})();
