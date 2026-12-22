'use strict';
// 한 줄 표. 행 하나는 tr 하나이고, 키를 칠 때는 그 행만 다시 그린다.
// 외부 글은 textContent 와 value 로만 넣는다.
const Grid = (() => {
  const NEED = '확인 필요';
  const FIELDS = ['date', 'infra', 'user', 'dept']; // 글자 칸. 칸 이름은 행의 값 이름과 같다
  const hooks = {};   // changed(r): 값이 바뀜, choose(r, ref): 세부내용을 고름
  let tbody, panelTitle, panelText;
  let refs = [], names = [];
  let rows = [];
  let active = null;      // 눌러서 보고 있는 행
  let only = false;       // 확인 필요한 행만 보기
  let composing = 0;      // 한글 조합 중인 칸 수
  let idleWaiters = [];
  let tabbing = false;    // 방금 Tab 키로 옮겨 옴

  function el(tag, props, ...children) {
    const e = Object.assign(document.createElement(tag), props);
    e.append(...children);
    return e;
  }

  // ---------- 글 안의 OO 자리 (서버 template.go 의 markerSpans 와 같은 규칙) ----------
  const isM = c => c === 'O' || c === '○' || c === 'ㅇ';
  const isAN = c => c !== undefined && /[0-9A-Za-z]/.test(c);

  // [시작, 끝, 인프라 자리인지] 목록
  function markerSpans(s) {
    const out = [];
    for (let i = 0; i < s.length;) {
      if (!isM(s[i])) { i++; continue; }
      let j = i;
      while (j < s.length && isM(s[j])) j++;
      let dotted = false;
      while (j + 1 < s.length && s[j] === '.' && isM(s[j + 1])) {
        j++;
        while (j < s.length && isM(s[j])) j++;
        dotted = true;
      }
      let before = i === 0 || !isAN(s[i - 1]);
      if (dotted && !before && (s[i - 1] === 'v' || s[i - 1] === 'V') && (i === 1 || !isAN(s[i - 2]))) before = true;
      const after = j === s.length || !isAN(s[j]);
      if ((dotted || j - i >= 2) && before && after) out.push([i, j, s.startsWith('인프라', j)]);
      i = j;
    }
    return out;
  }
  const leftover = s => markerSpans(s).filter(m => !m[2]);

  // 글이 a 에서 b 로 바뀌었을 때, 자동으로 채운 값의 위치를 따라 옮긴다. 고친 부분에 걸친 값은 뺀다.
  function shiftAuto(auto, a, b) {
    const n = Math.min(a.length, b.length);
    let p = 0, q = 0;
    while (p < n && a[p] === b[p]) p++;
    while (q < n - p && a[a.length - 1 - q] === b[b.length - 1 - q]) q++;
    const d = b.length - a.length;
    return auto.flatMap(([s, l]) => s + l <= p ? [[s, l]] : s >= a.length - q ? [[s + d, l]] : []);
  }

  function validDate(d) {
    if (!/^\d{4}-\d{2}-\d{2}$/.test(d) || d < '1905-01-01') return false;
    const t = new Date(d + 'T00:00:00Z');
    return !isNaN(t) && t.toISOString().slice(0, 10) === d;
  }

  // 인프라구분 칸의 값을 글의 인프라 자리에 넣는다. 사용자가 그 자리를 고쳐서 찾을 수 없으면 글은 그대로 둔다.
  // 칸이 비면 OO 자리로 되돌린다.
  function applyInfra(r) {
    if (!r.inf) return;
    const v = r.infra.trim() || 'OO';
    const out = Pure.replaceSpan(r.text, r.inf, v);
    if (!out || out.text === r.text) return;
    r.auto = shiftAuto(r.auto, r.text, out.text);
    r.text = out.text;
    r.inf = out.span;
    r.tv++;
    r.edited.text = true;
  }

  const sameRef = (a, b) => !!a && !!b && a.gubun === b.gubun && a.detail === b.detail && a.template === b.template;

  // 확인이 필요한 행인지 계산해 행에 적어 둔다.
  function evalRow(r) {
    r.left = leftover(r.text).length;
    r.timeBad = !Pure.parseTime(r.time).ok;
    // 직접 더한 행은 인시던트가 아니라서 CSV, 기준표 행, 요청자, 부서를 꼭 요구하지 않는다.
    r.bad = r.manual ? !validDate(r.date) || !r.text.trim() || r.left > 0 || r.timeBad
      : !r.found || !r.ref || !validDate(r.date) || !r.user.trim() || !r.dept.trim() || !r.text.trim() || r.left > 0 || r.unsure || r.timeBad;
  }

  // ---------- 처리시간 칸 ----------
  const FROM = {ref: '기준표', common: '공통 함수', past: '과거 추정'};
  // 칸에 보일 글. 함수는 함수 두 글자만 보이고 식은 설명(title)과 고칠 때 보인다.
  function timeShown(r) {
    const p = Pure.parseTime(r.time);
    return p.ok && p.kind === 'fn' ? '함수' : r.time;
  }

  // ---------- 한 행 만들기 ----------
  function makeRow(r, index) {
    const tr = el('tr');
    const input = (c, cls) => {
      const e = el('input', {type: 'text', spellcheck: false, autocomplete: 'off'});
      e.dataset.c = c;
      e.setAttribute('aria-label', cls);
      return e;
    };
    const g = el('select'), d = el('select');
    g.dataset.c = 'g'; d.dataset.c = 'd';
    g.setAttribute('aria-label', '구분'); d.setAttribute('aria-label', '세부내용');
    const back = el('div', {className: 'back'}), t = input('t', '작업내용'), wrap = el('div', {className: 'sent'}, back, t);
    const tagGuess = el('span', {className: 'tag', textContent: '추정'});
    const ok = el('button', {type: 'button', className: 'small', textContent: '맞음'});
    ok.dataset.act = 'ok';
    const tagMiss = el('span', {className: 'tag', textContent: 'CSV에 없음'});
    const tagDup = el('span', {className: 'tag g'});
    const tagPast = el('span', {className: 'tag g', textContent: '과거에 있음'});
    const undo = el('button', {type: 'button', className: 'small', textContent: '되돌리기'});
    undo.dataset.act = 'undo';
    const tagManual = el('span', {className: 'tag g', textContent: '직접 추가'});
    const time = input('time', '처리시간(분)'), tsrc = el('span', {className: 'src'});
    const add = el('button', {type: 'button', className: 'small ico', textContent: '＋', title: '아래에 행 추가 (Alt+Enter)'});
    add.dataset.act = 'add';
    add.setAttribute('aria-label', '이 행 아래에 행 추가');
    const del = el('button', {type: 'button', className: 'small', textContent: '삭제'});
    del.dataset.act = 'del';
    del.setAttribute('aria-label', '직접 더한 행 삭제');
    const ui = r.ui = {tr, g, d, t, back, wrap, ok, tagGuess, tagMiss, tagDup, tagPast, tagManual, undo, noCell: el('td'), numCell: el('td'),
      date: input('date', '날짜'), infra: input('infra', '인프라구분'), user: input('user', '요청자'), dept: input('dept', '부서'), optG: undefined,
      time, tsrc, add, del, no: null};
    ui.date.maxLength = 10;
    ui.infra.maxLength = 50;
    ui.user.maxLength = ui.dept.maxLength = 200;
    time.maxLength = 1000;
    ui.numCell.className = 'no';
    if (r.manual) { // 번호는 글 상자다. 비우면 엑셀에 - 로 쓴다
      ui.no = input('no', '인시던트번호(없으면 비움)');
      ui.no.maxLength = 40;
      ui.no.placeholder = '-';
      ui.numCell.append(ui.no);
    }
    g.append(new Option('선택', ''), ...names.map((n, i) => new Option(n || '(빈 구분)', i)));
    tr.append(el('td', {className: 'idx', textContent: index}), el('td', {}, ui.date), ui.numCell, el('td', {}, ui.infra),
      el('td', {}, g), el('td', {}, d), el('td', {}, wrap), el('td', {className: 'tm'}, time, tsrc), el('td', {}, ui.user), el('td', {}, ui.dept),
      el('td', {className: 'mark'}, tagManual, tagMiss, tagGuess, ok, tagDup, tagPast, undo), el('td', {className: 'act'}, add, r.manual ? del : ''));
    tr._r = r;
    refresh(r);
    return tr;
  }

  // 세부내용 목록을 구분에 맞게 다시 채운다.
  function fillDetail(r) {
    const u = r.ui;
    const mine = refs.map((x, i) => [x, i]).filter(([x]) => x.gubun === r.gubun);
    u.d.replaceChildren(new Option('선택', ''), ...mine.map(([x, i]) => {
      const many = mine.filter(([y]) => y.detail === x.detail).length > 1;
      return new Option((x.detail || '(빈 세부내용)') + (many ? ` | ${x.template || '(빈 작업내용)'}` : ''), i);
    }));
    u.optG = r.gubun;
  }

  function paint(r) {
    const u = r.ui, s = r.text;
    const hits = markerSpans(s).map(([a, b, inf]) => [a, b, inf ? 'inf' : '']);
    for (const [a, l] of r.auto) if (a + l <= s.length) hits.push([a, a + l, 'auto']);
    hits.sort((x, y) => x[0] - y[0]);
    const nodes = [];
    let p = 0;
    for (const [a, b, c] of hits) {
      if (a < p) continue;
      if (a > p) nodes.push(s.slice(p, a));
      nodes.push(el('mark', {className: c, textContent: s.slice(a, b)}));
      p = b;
    }
    nodes.push(s.slice(p));
    u.back.replaceChildren(el('span', {className: 'in'}, ...nodes));
    u.back.scrollLeft = u.t.scrollLeft;
  }

  // 행 하나를 값에 맞게 다시 그린다. 입력 중인 칸의 글은 그대로 둔다.
  function refresh(r) {
    const u = r.ui;
    evalRow(r);
    for (const f of FIELDS) if (u[f].value !== r[f]) u[f].value = r[f];
    if (u.t.value !== r.text) u.t.value = r.text;
    if (u.optG !== r.gubun) fillDetail(r);
    u.g.value = r.gubun === null ? '' : names.indexOf(r.gubun);
    const at = r.ref ? refs.findIndex(x => sameRef(x, r.ref)) : -1;
    u.d.value = at < 0 ? '' : at;
    u.date.classList.toggle('need', !validDate(r.date));
    u.user.classList.toggle('need', !r.user.trim() && !r.manual);
    u.dept.classList.toggle('need', !r.dept.trim() && !r.manual);
    u.g.classList.toggle('need', r.gubun === null && !r.manual);
    u.d.classList.toggle('need', !r.ref && !r.manual);
    u.wrap.classList.toggle('need', !r.text.trim());
    u.tr.classList.toggle('bad', r.bad);
    if (r.manual) { if (u.no.value !== r.no) u.no.value = r.no; } else u.numCell.textContent = r.no;
    refreshTime(r);
    u.tagManual.hidden = !r.manual;
    u.tagMiss.hidden = r.found;
    u.tagGuess.hidden = u.ok.hidden = !(r.ref && r.unsure);
    u.ok.setAttribute('aria-label', r.no + ' 추정이 맞음');
    u.tagDup.hidden = !r.dupList;
    u.tagDup.textContent = '같은 번호 ' + r.dupCount;
    u.tagPast.hidden = !r.dupPast;
    u.undo.hidden = !r.undo;
    paint(r);
  }

  // 처리시간 칸과 그 옆의 출처 글. 치고 있는 칸의 글은 그대로 둔다.
  function refreshTime(r) {
    const u = r.ui, p = Pure.parseTime(r.time), typing = document.activeElement === u.time;
    const shown = typing ? r.time : timeShown(r);
    if (u.time.value !== shown) u.time.value = shown;
    const none = p.ok && p.kind === 'none';
    u.time.classList.toggle('need', none || !p.ok);
    u.time.classList.toggle('bad', !p.ok);
    u.time.classList.toggle('fn', p.ok && p.kind === 'fn');
    u.time.title = !p.ok ? p.msg : p.kind === 'fn' ? r.time : '';
    const from = r.edited.time ? '' : FROM[r.timeFrom] || '';
    u.tsrc.textContent = !p.ok ? '숫자나 =함수만' : none ? '없음' : from;
    u.tsrc.className = 'src' + (!p.ok ? ' err' : none ? ' none' : r.timeFrom === 'past' && !r.edited.time ? ' est' : '');
  }

  // ---------- 눌러 본 행과 오른쪽 상세 ----------
  function activate(r) {
    if (active === r) return;
    if (active && active.ui) active.ui.tr.classList.remove('on');
    active = r;
    r.ui.tr.classList.add('on');
    showPanel();
  }
  function showPanel() {
    panelTitle.textContent = active ? (active.manual ? '직접 더한 행' : active.no + ' 상세 내용') : '상세 내용';
    panelText.textContent = !active ? '행을 누르면 K열 상세 내용이 나옵니다.' : active.manual ? '인시던트가 아닌 업무로 직접 더한 행입니다. 상세 내용이 없습니다.' :
      active.found ? (active.detail || '(상세 내용이 비어 있습니다)') : '첨부한 CSV에 이 번호가 없습니다.';
  }

  function renumber() {
    rows.forEach((r, i) => { const c = r.ui.tr.firstElementChild; if (c.textContent !== String(i + 1)) c.textContent = i + 1; });
  }

  // ---------- 보기 거르기 ----------
  // keep 가 true 면 보던 행은 남겨 둔다. 상자를 눌렀을 때만 엄격하게 정리한다.
  function applyFilter(keep) {
    for (const r of rows) r.ui.tr.hidden = only && !r.bad && !(keep && r === active);
  }

  // ---------- 키보드 ----------
  const visible = tr => !tr.hidden;
  function neighbor(tr, dir, test) {
    let n = tr;
    do n = dir > 0 ? n.nextElementSibling : n.previousElementSibling; while (n && !(visible(n) && (!test || test(n))));
    return n;
  }
  const hasMarker = tr => leftover(tr._r.text).length > 0;

  // 작업내용 칸으로 가서 첫(또는 마지막) OO 자리를 고른다. 없으면 맨 끝에 둔다.
  function pick(tr, back) {
    const t = tr._r.ui.t, m = leftover(t.value);
    t.focus();
    const h = back ? m.at(-1) : m[0];
    if (h) t.setSelectionRange(h[0], h[1]);
    else t.setSelectionRange(t.value.length, t.value.length);
    tr.scrollIntoView({block: 'nearest'});
  }

  function onKeydown(e) {
    const t = e.target, c = t.dataset && t.dataset.c;
    if (!c) return;
    if (e.isComposing || e.keyCode === 229) return; // 한글 조합 중에는 움직이지 않는다
    const tr = t.closest('tr');
    tabbing = e.key === 'Tab';
    if (e.key === 'Tab' && c === 't' && !e.ctrlKey && !e.altKey) {
      const m = leftover(t.value);
      const h = e.shiftKey ? m.filter(x => x[1] <= t.selectionStart).at(-1) : m.find(x => x[0] >= t.selectionEnd);
      if (h) { e.preventDefault(); t.setSelectionRange(h[0], h[1]); return; }
      const n = neighbor(tr, e.shiftKey ? -1 : 1, hasMarker);
      if (n) { e.preventDefault(); pick(n, e.shiftKey); }
      return; // 더 갈 곳이 없으면 브라우저 기본 동작
    }
    if (e.key === 'Enter' && e.altKey && !e.ctrlKey && !e.metaKey) { // 이 행 아래에 직접 더한 행
      e.preventDefault();
      hooks.add(tr._r);
      return;
    }
    if (e.ctrlKey || e.altKey || e.metaKey) return;
    let dir = 0;
    if (e.key === 'Enter') dir = e.shiftKey ? -1 : 1;
    else if (t.tagName !== 'SELECT' && !e.shiftKey) dir = e.key === 'ArrowDown' ? 1 : e.key === 'ArrowUp' ? -1 : 0;
    if (!dir) return;
    e.preventDefault();
    const n = neighbor(tr, dir);
    if (!n) return;
    if (c === 't') { pick(n); return; }
    const x = n.querySelector(`[data-c="${c}"]`);
    if (!x) return; // 번호 글 상자는 직접 더한 행에만 있다
    x.focus();
    if (x.select) x.select();
    n.scrollIntoView({block: 'nearest'});
  }

  function onFocusin(e) {
    const t = e.target, tr = t.closest && t.closest('tr');
    if (!tr || !tr._r) return;
    activate(tr._r);
    if (t.dataset.c === 'time') { // 함수는 식이 보이게 하고 글을 모두 골라 바로 바꿀 수 있게 한다
      t.value = tr._r.time;
      t.select();
    }
    // Tab 으로 작업내용에 들어오면 글 전체가 아니라 첫 OO 자리만 고른다.
    if (t.dataset.c === 't' && tabbing) {
      const m = leftover(t.value), h = m.length ? m[0] : null;
      if (h) t.setSelectionRange(h[0], h[1]);
    }
  }

  function onInput(e) {
    const t = e.target, c = t.dataset && t.dataset.c, tr = c && t.closest('tr');
    if (!tr) return;
    const r = tr._r;
    let prev;
    if (c === 't') {
      r.auto = shiftAuto(r.auto, r.text, t.value);
      if (r.inf) r.inf = shiftAuto([r.inf], r.text, t.value)[0] || null; // 고친 부분에 걸치면 인프라 자리를 잃는다
      r.text = t.value;
      r.tv++;
      r.edited.text = true;
    } else if (c === 'time') { // 사용자가 친 시간은 다시 제안하거나 설정을 바꿔도 덮어쓰지 않는다
      r.time = t.value;
      r.timeFrom = '';
      r.edited.time = true;
    } else if (c === 'no' && r.manual) {
      r.no = t.value;
    } else if (FIELDS.includes(c)) {
      prev = r[c];
      r[c] = t.value;
      r.edited[c] = true;
      if (c === 'infra' && !e.isComposing) applyInfra(r); // 조합 중에는 끝난 뒤에 넣는다
    } else return;
    refresh(r);
    hooks.changed(r, c === 'date' ? prev : undefined);
  }

  // 칸을 떠날 때 "30분" 같은 글을 30 으로 바로잡는다. 틀린 글은 그대로 둔다.
  function onFocusout(e) {
    const t = e.target, tr = t.dataset && t.dataset.c === 'time' && t.closest('tr');
    if (!tr) return;
    const r = tr._r, p = Pure.parseTime(r.time);
    if (p.ok && p.value !== r.time.trim() && r.edited.time) r.time = p.value;
    refreshTime(r);
    if (r.edited.time) hooks.changed(r);
  }

  function onChange(e) {
    const t = e.target, c = t.dataset && t.dataset.c, tr = c && t.closest('tr');
    if (c !== 'g' && c !== 'd') return;
    const r = tr._r;
    if (c === 'g') {
      r.seq++;
      r.edited.ref = true;
      r.gubun = t.value === '' ? null : names[t.value];
      r.ref = null;
      r.unsure = r.ok = false;
      refresh(r);
      hooks.changed(r);
    } else {
      hooks.choose(r, t.value === '' ? null : refs[t.value]);
    }
  }

  function onClick(e) {
    const b = e.target.closest && e.target.closest('button[data-act]');
    if (!b) return;
    const r = b.closest('tr')._r;
    if (b.dataset.act === 'add') { hooks.add(r); return; }
    if (b.dataset.act === 'del') {
      if (b.dataset.ask) { clearTimeout(+b.dataset.ask); hooks.remove(r); return; }
      b.textContent = '삭제할까요?'; // 두 번 눌러야 지운다
      b.dataset.ask = setTimeout(() => { b.textContent = '삭제'; delete b.dataset.ask; }, 3000);
      return;
    }
    if (b.dataset.act === 'ok') {
      r.unsure = false;
      r.ok = true;
      refresh(r);
      hooks.changed(r);
      r.ui.d.focus();
    } else if (r.undo) {
      r.text = r.undo.text;
      r.auto = r.undo.auto;
      r.inf = r.undo.inf || null;
      r.tv++;
      r.edited.text = true;
      r.undo = null;
      refresh(r);
      hooks.changed(r);
      r.ui.t.focus();
    }
  }

  function onComposition(e) {
    if (!e.target.dataset.c) return;
    if (e.type === 'compositionstart') composing++;
    else if (composing > 0 && --composing === 0) { const w = idleWaiters; idleWaiters = []; w.forEach(f => f()); }
    if (e.type === 'compositionend' && e.target.dataset.c === 'infra') { // 조합이 끝난 인프라 값을 글에 넣는다
      const r = e.target.closest('tr')._r;
      r.infra = e.target.value;
      applyInfra(r);
      refresh(r);
      hooks.changed(r);
    }
  }

  // ---------- 바깥에서 쓰는 것 ----------
  return {
    init(h) {
      Object.assign(hooks, h);
      tbody = document.querySelector('#b');
      panelTitle = document.querySelector('#pn');
      panelText = document.querySelector('#pd');
      tbody.addEventListener('keydown', onKeydown);
      tbody.addEventListener('mousedown', () => { tabbing = false; });
      tbody.addEventListener('focusin', onFocusin);
      tbody.addEventListener('input', onInput);
      tbody.addEventListener('focusout', onFocusout);
      tbody.addEventListener('change', onChange);
      tbody.addEventListener('click', onClick);
      tbody.addEventListener('compositionstart', onComposition);
      tbody.addEventListener('compositionend', onComposition);
      // scroll 은 위로 올라가지 않으므로 잡아서 듣는다. 글 칸과 뒤의 색칠 층의 가로 위치를 맞춘다.
      tbody.addEventListener('scroll', e => {
        const t = e.target;
        if (t.dataset && t.dataset.c === 't') t.closest('tr')._r.ui.back.scrollLeft = t.scrollLeft;
      }, true);
    },
    // 한글 조합이 끝날 때까지 기다린다. 조합 중에 칸을 다시 만들면 입력이 깨진다.
    idle() { return composing ? new Promise(f => idleWaiters.push(f)) : Promise.resolve(); },
    setRefs(list) {
      refs = list;
      names = [...new Set(refs.map(x => x.gubun))];
    },
    // 행 전체를 새로 그린다. 보던 칸은 같은 번호의 같은 칸으로 되돌린다.
    render(list) {
      const was = document.activeElement, tr0 = was && tbody.contains(was) ? was.closest('tr') : null;
      const key = tr0 ? tr0._r.key : '', col = key ? was.dataset.c : '';
      const from = key ? was.selectionStart : null, to = key ? was.selectionEnd : null;
      const activeKey = active ? active.key : '';
      rows = list;
      active = null;
      tbody.replaceChildren(...rows.map((r, i) => makeRow(r, i + 1)));
      const keep = rows.find(r => r.key === activeKey);
      if (keep) { active = keep; keep.ui.tr.classList.add('on'); }
      showPanel();
      applyFilter(true);
      const r = key && rows.find(x => x.key === key), box = r && r.ui[col];
      if (box) {
        box.focus();
        if (from !== null && from !== undefined) try { box.setSelectionRange(from, to); } catch { /* 선택 칸이 아님 */ }
      }
    },
    refresh,
    activate,
    current: () => active,
    // app.js 가 rows 에 넣은 행 r 의 줄을 만들어 끼운다. 번호를 다시 매긴다.
    inserted(r) {
      const at = rows.indexOf(r), tr = makeRow(r, at + 1);
      tbody.insertBefore(tr, at + 1 < rows.length ? rows[at + 1].ui.tr : null);
      renumber();
      applyFilter(true);
      return tr;
    },
    removed(r) {
      if (r.ui) r.ui.tr.remove();
      if (active === r) { active = null; showPanel(); }
      renumber();
    },
    setFilter(on) { only = on; applyFilter(false); },
    counts() {
      let bad = 0, left = 0, markers = 0, unsure = 0;
      for (const r of rows) {
        if (r.bad) bad++;
        if (r.left) { left++; markers += r.left; }
        if (r.unsure && r.ref) unsure++;
      }
      return {total: rows.length, bad, left, markers, unsure};
    },
    applyInfra, validDate, sameRef, leftover, markerSpans, evalRow, NEED,
  };
})();
