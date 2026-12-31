'use strict';
// 한 줄 표. 행 하나는 tr 하나이고, 키를 칠 때는 그 행만 다시 그린다.
// 외부 글은 textContent 와 value 로만 넣는다.
const Grid = (() => {
  const NEED = '확인 필요';
  const FIELDS = ['date', 'infra', 'user', 'dept']; // 글자 칸. 칸 이름은 행의 값 이름과 같다
  const hooks = {};   // changed(r): 값이 바뀜, choose(r, ref): 세부내용을 고름
  let tbody, panelTitle, panelMeta, panelText, panelNote, panelTest;
  let refs = [], labels = [];   // 기준표와 목록에 보일 이름("구분 · 세부내용")
  let infraList = [], pastInfra = []; // 설정의 인프라구분 목록, 과거 업무량에 나온 인프라구분
  let suggestOn = true, mismatchOn = true, reviewOn = false, undoPick = true, reasonOn = true; // 3번 화면에서 켜고 끄는 것과 최종 점검
  let uses = {};                // 묶음·인프라를 고른 횟수. 많이 쓴 것이 위에 온다
  const used = k => uses[k] || 0;
  const count = k => { uses[k] = used(k) + 1; if (hooks.used) hooks.used(k); };
  const bundleKey = b => 'b\t' + b.name + '\t' + tight(refs[b.row].gubun + refs[b.row].detail);
  const workKey = b => 'w\t' + b.name + '\t' + b.work;
  // 인프라 칸의 값이 바뀌었을 때만 한 번 센다. 비교하는 값은 칸에 적어 둔다
  const countInfra = box => {
    const v = box.value.trim();
    if (v === (box._was || '').trim()) return;
    box._was = box.value;
    if (v && v !== 'OO') count('i\t' + v);
  };
  let P = null;                 // 열려 있는 목록 상자: {row, kind: 'item'|'infra', input, items, hi}
  let pop = null;               // 목록 상자 하나를 모든 칸이 나눠 쓴다. 열 때만 내용을 만든다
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

  // ---------- 묶음 ----------
  // 항목 묶음: "구분 탭 세부내용 탭 묶음이름" 또는 "구분 세부내용 [묶음이름]". 맨 왼쪽 묶음 칸에서 고른다.
  // 작업내용 묶음: "묶음이름 탭 작업내용" 두 칸. 작업내용 칸의 목록에서 고른다.
  let bundleLines = [], bundles = [], workBundles = []; // bundles: {name, row}, workBundles: {name, work}

  const tight = s => String(s).replace(/[\s·|]+/g, '').toLowerCase();
  const BUNDLE_RE = /^(.*)\[([^\[\]]*)\]\s*$/;
  // 줄마다 {name, key}. 모양이 다른 줄은 뺀다.
  const parseBundle = line => {
    if (line.includes('\t')) { // 엑셀에서 복사한 칸. 마지막이 묶음이름이라 이름에는 어떤 글자도 된다
      const c = line.split('\t').map(v => v.trim()).filter(Boolean);
      if (c.length === 2) return {name: c[0], work: c[1]};
      return c.length < 2 ? null : {name: c[c.length - 1], key: tight(c.slice(0, -1).join('')), gubun: c[0], detail: c.slice(1, -1).join(' ')};
    }
    const m = BUNDLE_RE.exec(line);
    return m && m[2].trim() ? {name: m[2].trim(), key: tight(m[1]), gubun: m[1].trim(), detail: ''} : null;
  };
  const bundleMisses = (lines, list) => {
    const known = new Set(list.map(x => tight(x.gubun + x.detail)));
    return lines.filter(l => { const b = parseBundle(l); return !b || b.work === undefined && !known.has(b.key); });
  };
  function buildBundles() {
    const found = [];
    workBundles = bundleLines.map(parseBundle).filter(b => b && b.work !== undefined);
    for (const line of bundleLines) {
      const b = parseBundle(line), row = b && b.work === undefined ? refs.findIndex(x => tight(x.gubun + x.detail) === b.key) : -1;
      if (row >= 0 && !found.some(f => f.name === b.name && f.row === row)) found.push({name: b.name, row});
    }
    const many = name => found.filter(f => f.name === name).length > 1;
    bundles = found.map(f => ({...f, label: many(f.name) ? `${f.name} (${refs[f.row].detail})` : f.name}));
    const table = tbody && tbody.closest('table');
    if (table) table.classList.toggle('nobd', !bundles.length);
    for (const r of rows) if (r.ui) showBundle(r);
  }
  const bundleAt = r => r.ref ? bundles.findIndex(b => refs[b.row].gubun === r.ref.gubun && refs[b.row].detail === r.ref.detail) : -1;
  function showBundle(r) {
    const i = bundleAt(r);
    r.ui.bundle.value = i < 0 ? '' : bundles[i].label;
  }

  // ---------- 요청자 이름으로 부서 권하기 ----------
  let peopleSeq = 0, peopleTimer = 0;
  // input(요청자 또는 부서 칸)에 초점이 있을 때 부서 칸 옆에 목록을 연다.
  function suggestPeople(r, input, wait) {
    clearTimeout(peopleTimer);
    const seq = ++peopleSeq, name = r.user.trim();
    if (!name || !hooks.people) { if (P && P.kind === 'dept') closePop(false); return; }
    peopleTimer = setTimeout(async () => {
      let list;
      try { list = await hooks.people(name); } catch { return; }
      if (seq !== peopleSeq || document.activeElement !== input || composing && input.value !== r.user) return;
      const items = list.map(p => ({i: p, label: p.dept + ' (' + p.user + ')', cur: p.user === r.user && p.dept === r.dept}));
      if (!items.length || items.length === 1 && items[0].cur) { if (P && P.kind === 'dept') closePop(false); return; }
      showPop(r, 'dept', input, items, '', r.ui.dept);
    }, wait);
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
      if ((dotted || j - i >= 2) && before && after) out.push([i, j, /^ *인프라/.test(s.slice(j))]);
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

  // 같은 글이면 건드리지 않는다. 글 노드를 새로 만들면 긴 표 전체가 다시 배치된다.
  function setText(node, text) { if (node.textContent !== String(text)) node.textContent = text; }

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
    if (r.edited.infra) r.edited.text = true; // 호스트 이름으로 채운 값은 사용자가 고친 것이 아니다
  }

  const sameRef = (a, b) => !!a && !!b && a.gubun === b.gubun && a.detail === b.detail && a.template === b.template;

  const isBlank = r => !!r.raw && ![r.date, r.no, r.infra, r.gubun, r.sub, r.text, r.time, r.user, r.dept].join('').trim();

  // 확인이 필요한 행인지 계산해 행에 적어 둔다.
  function evalRow(r) {
    r.left = leftover(r.text).length;
    r.timeBad = !Pure.parseTime(r.time).ok;
    r.blank = isBlank(r);
    if (r.raw) { // 붙여넣은 행은 빈 줄을 그대로 둔다
      r.bad = !r.blank && (!validDate(r.date) || !r.text.trim() || r.left > 0 || r.timeBad || !!(r.ref && r.unsure));
      return;
    }
    // 직접 더한 행은 인시던트가 아니라서 목록 파일, 기준표 행, 요청자, 부서를 꼭 요구하지 않는다.
    r.bad = r.manual ? !validDate(r.date) || !r.text.trim() || r.left > 0 || r.timeBad
      : !r.found || !r.ref || !validDate(r.date) || !r.user.trim() || !r.dept.trim() || !r.text.trim() || r.left > 0 || r.unsure || r.timeBad;
  }

  // ---------- 처리시간 칸 ----------
  const FROM = {times: '시간표', ref: '기준표', common: '공통 함수', past: '과거 추정'};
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
    const back = el('div', {className: 'back'}), t = input('t', '작업내용'), wrap = el('div', {className: 'sent'}, back, t);
    const tagGuess = el('span', {className: 'tag', textContent: '추정'});
    const ok = el('button', {type: 'button', className: 'small', textContent: '맞음'});
    ok.dataset.act = 'ok';
    const tagMiss = el('span', {className: 'tag', textContent: '첨부에 없음'});
    const tagDup = el('span', {className: 'tag g'});
    const tagPast = el('span', {className: 'tag g', textContent: '과거에 있음'});
    const mmok = el('button', {type: 'button', className: 'small mmok', textContent: '맞음', title: '이 행의 노란 테두리를 끕니다', hidden: true});
    mmok.dataset.act = 'mmok';
    const undo = el('button', {type: 'button', className: 'small', textContent: '되돌리기'});
    undo.dataset.act = 'undo';
    const tagManual = el('span', {className: 'tag g', textContent: '직접 추가'});
    const tagNote = el('span', {className: 'tag g'}), tagNoRef = el('span', {className: 'tag', textContent: '기준표에 없음'});
    const time = input('time', '처리시간(분)'), tsrc = el('span', {className: 'src'});
    const add = el('button', {type: 'button', className: 'small ico', textContent: '＋', title: '아래에 행 추가 (Alt+Enter)'});
    add.dataset.act = 'add';
    add.setAttribute('aria-label', '이 행 아래에 행 추가');
    const del = el('button', {type: 'button', className: 'small', textContent: '삭제'});
    del.dataset.act = 'del';
    del.setAttribute('aria-label', '직접 더한 행 삭제');
    const bundle = input('bundle', '묶음');
    bundle.className = 'combo';
    bundle.placeholder = '▾';
    const item = input('i', '항목(구분 · 세부내용)');
    item.placeholder = '항목 고르기';
    item.setAttribute('role', 'combobox');
    item.setAttribute('aria-haspopup', 'listbox');
    const ui = r.ui = {tr, bundle, i: item, t, back, wrap, ok, tagGuess, tagMiss, tagDup, tagPast, tagManual, tagNote, tagNoRef, undo, mmok, noCell: el('td'), numCell: el('td'),
      date: input('date', '날짜'), infra: input('infra', '인프라구분'), user: input('user', '요청자'), dept: input('dept', '부서'),
      time, tsrc, add, del, no: null};
    ui.date.maxLength = 10;
    ui.infra.maxLength = 50;
    ui.user.maxLength = ui.dept.maxLength = 200;
    time.maxLength = 1000;
    ui.numCell.className = 'no';
    if (r.manual) { // 번호는 글 상자다. 비우면 엑셀에 - 로 쓴다
      ui.no = input('no', '인시던트번호(없으면 비움)');
      ui.no.maxLength = 40;
      ui.no.placeholder = r.raw ? '' : '-';
      ui.numCell.append(ui.no);
    }
    tr.append(el('td', {className: 'idx', textContent: index}), el('td', {className: 'bd'}, bundle), el('td', {}, ui.date), ui.numCell, el('td', {}, ui.infra),
      el('td', {}, item), el('td', {}, wrap), el('td', {className: 'tm'}, time, tsrc), el('td', {}, ui.user), el('td', {}, ui.dept),
      el('td', {className: 'mark'}, tagManual, tagMiss, tagNoRef, tagGuess, ok, tagDup, tagPast, tagNote, undo, mmok), el('td', {className: 'act'}, add, r.manual ? del : ''));
    tr._r = r;
    refresh(r);
    return tr;
  }

  function paint(r) {
    const u = r.ui, s = r.text;
    const hits = markerSpans(s).map(([a, b, inf]) => [a, b, inf ? 'inf' : '']);
    if (reviewOn) for (const [a, l] of filledSpans(r)) if (a + l <= s.length) hits.push([a, a + l, 'review']); // 채운 자리를 다시 노랗게
    for (const [a, l] of r.auto) if (a + l <= s.length) hits.push([a, a + l, 'auto']);
    hits.sort((x, y) => x[0] - y[0]);
    // 칠할 곳이 없으면 뒤 층은 비워 둔다. 같은 내용이면 다시 만들지 않는다(표가 길 때 줄 하나의 DOM 변경도 비싸다).
    const key = hits.length ? s + '\u0001' + hits.join(';') : '';
    if (u.paintKey === key) return;
    u.paintKey = key;
    if (!hits.length) { u.back.replaceChildren(); return; }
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
    syncLater(u);
  }

  // 뒤 층의 가로 위치는 입력 칸과 맞춘다. scrollLeft 를 읽으면 그 자리에서 배치가 다시 계산되므로
  // 키마다 하지 않고 화면을 그리기 직전에 한 번에 한다.
  const syncQ = new Set();
  function syncLater(u) {
    if (!syncQ.size) requestAnimationFrame(() => { for (const x of syncQ) x.back.scrollLeft = x.t.scrollLeft; syncQ.clear(); });
    syncQ.add(u);
  }

  // 행 하나를 값에 맞게 다시 그린다. 입력 중인 칸의 글은 그대로 둔다.
  function refresh(r) {
    const u = r.ui;
    evalRow(r);
    for (const f of FIELDS) if (u[f].value !== r[f]) u[f].value = r[f];
    if (u.t.value !== r.text) u.t.value = r.text;
    if (!(P && P.input === u.i)) u.i.value = itemLabel(r); // 거르는 글을 치는 중이면 그대로 둔다
    showBundle(r);
    const filled = r.raw && !r.blank; // 붙여넣은 행의 빈 칸은 노랗게 보인다
    u.date.classList.toggle('need', !validDate(r.date) && !r.blank);
    u.date.title = r.raw && !validDate(r.date) ? r.date : '';
    u.user.classList.toggle('need', !r.user.trim() && (!r.manual || filled));
    u.dept.classList.toggle('need', !r.dept.trim() && (!r.manual || filled));
    u.infra.classList.toggle('need', filled && !r.infra.trim());
    u.i.classList.toggle('need', r.raw ? filled && !u.i.value.trim() : !r.ref && !r.manual);
    u.i.title = u.i.value;
    u.wrap.classList.toggle('need', !r.text.trim() && !r.blank);
    u.tr.classList.toggle('bad', r.bad);
    if (r.manual) { if (u.no.value !== r.no) u.no.value = r.no; u.no.classList.toggle('need', filled && !r.no.trim()); }
    else setText(u.numCell, r.no);
    refreshTime(r);
    u.tagManual.hidden = !r.manual;
    setText(u.tagManual, r.gen ? '자동 추가' : !r.raw ? '직접 추가' : r.blank ? '빈 줄' : '붙여넣음');
    const note = r.raw ? [r.status, r.note].filter(Boolean).join(' / ') : '';
    u.tagNote.hidden = !note;
    setText(u.tagNote, note.length > 20 ? note.slice(0, 20) + '…' : note);
    u.tagNote.title = note;
    u.tagNoRef.hidden = !(r.raw && !r.ref && ((r.gubun || '').trim() || r.sub.trim()));
    u.tagMiss.hidden = r.found;
    u.tagGuess.hidden = u.ok.hidden = !(r.ref && r.unsure);
    u.ok.setAttribute('aria-label', r.no + ' 추정이 맞음');
    u.tagDup.hidden = !r.dupList;
    setText(u.tagDup, '같은 번호 ' + r.dupCount);
    u.tagPast.hidden = !r.dupPast;
    u.undo.hidden = !r.undo;
    const other = mismatchOf(r), why = other ? `작업내용이 "${other}" 항목과 더 비슷합니다. 항목을 확인하세요` : '';
    u.i.classList.toggle('mm', !!other);
    u.wrap.classList.toggle('mm', !!other);
    if (u.wrap.title !== why) u.wrap.title = why;
    if (reasonOn && why) u.i.title = why;
    u.mmok.hidden = !(reasonOn && other);
    paint(r);
  }

  // 처리시간 칸과 그 옆의 출처 글. 치고 있는 칸의 글은 그대로 둔다.
  function refreshTime(r) {
    const u = r.ui, p = Pure.parseTime(r.time), typing = document.activeElement === u.time;
    const shown = typing ? r.time : timeShown(r);
    if (u.time.value !== shown) u.time.value = shown;
    const none = p.ok && p.kind === 'none';
    u.time.classList.toggle('need', none && !r.blank || !p.ok);
    u.time.classList.toggle('bad', !p.ok);
    u.time.classList.toggle('fn', p.ok && p.kind === 'fn');
    u.time.title = !p.ok ? p.msg : p.kind === 'fn' ? r.time : '';
    const from = r.edited.time ? '' : FROM[r.timeFrom] || '';
    setText(u.tsrc, !p.ok ? '숫자나 =함수만' : none ? (r.blank ? '' : '없음') : from);
    const cls = 'src' + (!p.ok ? ' err' : none ? ' none' : r.timeFrom === 'past' && !r.edited.time ? ' est' : '');
    if (u.tsrc.className !== cls) u.tsrc.className = cls;
  }

  // ---------- 눌러 본 행과 오른쪽 상세 ----------
  function activate(r) {
    if (active === r) return;
    if (active && active.ui) active.ui.tr.classList.remove('on');
    active = r;
    r.ui.tr.classList.add('on');
    showPanel();
    if (hooks.activated) hooks.activated(r);
  }
  // 상세 내용은 줄 끝 공백을 지우고 빈 줄이 여러 개면 하나로 줄여 보여 준다. 저장된 글은 그대로다.
  const readable = s => String(s).replace(/[ \t\u00a0]+$/gm, '').replace(/\n{3,}/g, '\n\n').trim();
  function showPanel() {
    const r = active;
    panelTest.hidden = !(r && (!r.manual || r.raw) && r.found && r.detail);
    panelTitle.textContent = r ? (r.manual && !r.raw ? '직접 더한 행' : (r.no || '번호 없음') + ' 상세 내용') : '상세 내용';
    const meta = r ? [r.raw ? '붙여넣은 행' : '', [r.user, r.dept].filter(Boolean).join(' / ')].filter(Boolean).join(' · ') : '';
    panelMeta.textContent = meta;
    panelMeta.hidden = !meta;
    const note = r && r.raw ? [r.status, r.note].filter(Boolean).join(' / ') : '';
    panelNote.textContent = note ? '상태·참고: ' + note : '';
    panelNote.hidden = !note;
    panelText.textContent = !r ? '행을 누르면 K열 상세 내용이 나옵니다.'
      : r.raw ? (r.detail ? readable(r.detail) : !r.no.trim() ? '번호가 없는 행입니다.' : '첨부한 파일에서 이 번호의 상세 내용을 찾지 못했습니다. 인시던트 목록을 첨부하면 여기에 나옵니다.')
      : r.manual ? '인시던트가 아닌 업무로 직접 더한 행입니다. 상세 내용이 없습니다.'
      : r.found ? (readable(r.detail) || '(상세 내용이 비어 있습니다)') : '첨부한 파일에 이 번호가 없습니다.';
    panelText.scrollTop = 0;
    if (hooks.panel) hooks.panel(r);
  }

  function renumber() {
    rows.forEach((r, i) => { const c = r.ui.tr.firstElementChild; if (c.textContent !== String(i + 1)) c.textContent = i + 1; });
  }

  // ---------- 보기 거르기 ----------
  // keep 가 true 면 보던 행은 남겨 둔다. 상자를 눌렀을 때만 엄격하게 정리한다.
  function applyFilter(keep) {
    for (const r of rows) r.ui.tr.hidden = only && !r.bad && !(keep && r === active);
  }

  // ---------- 목록 상자 (항목 고르기, 인프라구분 고르기) ----------

  function itemLabel(r) {
    if (r.ref) {
      const i = refs.findIndex(x => sameRef(x, r.ref));
      return i >= 0 ? labels[i] : (r.ref.gubun || '') + ' · ' + (r.ref.detail || '');
    }
    if (r.raw) return [r.gubun, r.sub].filter(v => v && v.trim()).join(' · ');
    return r.gubun ? r.gubun + ' · (세부내용을 고르세요)' : '';
  }

  // 점수를 바꾼 조건을 설정 화면과 같은 말로 쓴다. 예: 원래 60점 · LDAP 규칙 -30
  const whyText = c => c.why && c.why.length ? '원래 ' + c.base + '점 · ' + c.why.map(w => w.words.join('/') + ' 규칙 ' + (w.points > 0 ? '+' : '') + w.points).join(' · ') : '';

  // 항목 목록: 점수가 있는 후보를 점수 순으로, 그다음 나머지 항목을 기준표 순서로. filter 의 낱말이 모두 든 것만.
  function itemEntries(r, filter) {
    const toks = filter.toLowerCase().split(/\s+/).filter(Boolean);
    const ok = i => !toks.length || toks.every(w => labels[i].toLowerCase().includes(w));
    const cur = r.ref ? refs.findIndex(x => sameRef(x, r.ref)) : -1;
    const seen = new Set(), out = [];
    if (r.manual && !toks.length) out.push({i: -1, label: '(항목 없이 직접 쓴 문장만)', cur: !r.ref});
    for (const c of (r.cands || []).filter(c => refs[c.row]).sort((x, y) => y.points - x.points)) {
      seen.add(c.row);
      if (ok(c.row)) out.push({i: c.row, label: labels[c.row], points: c.points, why: whyText(c), cur: c.row === cur});
    }
    refs.forEach((x, i) => { if (!seen.has(i) && ok(i)) out.push({i, label: labels[i], cur: i === cur}); });
    return out;
  }

  // 작업내용 칸의 목록: 그 행의 구분·세부내용에 있는 작업내용만. 항목을 아직 안 골랐으면 항목 목록이다.
  function workEntries(r) {
    const key = r.ref ? tight(r.ref.gubun + r.ref.detail) : r.raw && r.sub ? tight((r.gubun || '') + r.sub) : '';
    const out = workBundles.map(b => ({i: -2, work: b.work, use: workKey(b), label: `${b.name} : ${b.work}`, cur: b.work === r.text}))
      .sort((a, b) => used(b.use) - used(a.use));
    if (!key) return [...out, ...itemEntries(r, '')];
    refs.forEach((x, i) => {
      if (tight(x.gubun + x.detail) === key && x.template.trim()) out.push({i, label: x.template, cur: !!r.ref && sameRef(x, r.ref)});
    });
    return out;
  }

  function infraEntries(r, filter) {
    const f = filter.trim().toLowerCase();
    // 설정의 목록이 먼저고, 과거 업무량과 지금 표에 나온 값을 더한다
    const all = [...new Set([...infraList, ...Pure.INFRA, ...pastInfra, ...rows.map(x => x.infra)].map(v => Pure.canonInfra(v).trim()).filter(v => v && v !== 'OO'))];
    return all.filter(v => !f || v.toLowerCase().includes(f)).sort((a, b) => used('i\t' + b) - used('i\t' + a)).slice(0, 200).map(v => ({i: v, label: v, cur: v === r.infra}));
  }

  // 묶음 목록. filter 의 낱말이 묶음이름이나 구분·세부내용에 모두 든 것만.
  function bundleEntries(r, filter) {
    const toks = filter.toLowerCase().split(/\s+/).filter(Boolean);
    const cur = bundleAt(r);
    return bundles.map((b, i) => ({i, label: b.label, why: labels[b.row], cur: i === cur, n: used(bundleKey(b))}))
      .filter(e => toks.every(w => (e.label + ' ' + e.why).toLowerCase().includes(w)))
      .sort((a, b) => b.n - a.n);
  }

  function closePop(restore) {
    if (!P) return;
    const {row, input} = P;
    P = null;
    pop.hidden = true;
    pop.replaceChildren();
    if (restore && input === row.ui.i) input.value = itemLabel(row);
    if (restore && input === row.ui.bundle) showBundle(row);
    input.removeAttribute('aria-expanded');
  }

  function setHi(n) {
    const rows_ = pop.querySelectorAll('.opt');
    if (!rows_.length) return;
    P.hi = Math.max(P.kb ? 0 : -1, Math.min(rows_.length - 1, n));
    rows_.forEach((e, k) => e.classList.toggle('hi', k === P.hi));
    if (P.hi >= 0) rows_[P.hi].scrollIntoView({block: 'nearest'});
  }

  function openPop(r, kind, input, filter) {
    const items = kind === 'bundle' ? bundleEntries(r, filter) : kind !== 'item' ? infraEntries(r, filter) : input === r.ui.t ? workEntries(r) : itemEntries(r, filter);
    showPop(r, kind, input, items, filter, input);
  }

  // anchor 옆에 목록을 연다. 키는 input 에서 받는다.
  function showPop(r, kind, input, items, filter, anchor) {
    if (!items.length) { if (P) closePop(false); return; }
    P = {row: r, kind, input, items, hi: -1, typed: !!filter.trim()};
    const frag = document.createDocumentFragment();
    const scored = items.filter(e => e.points !== undefined).length;
    let sepA = false, sepB = false;
    const hasWork = kind !== 'sug' && kind !== 'skill' && items.some(e => e.work !== undefined);
    items.forEach((e, k) => {
      if (hasWork && (k === 0 || e.work === undefined && items[k - 1].work !== undefined)) {
        frag.append(el('div', {className: 'sep', textContent: e.work !== undefined ? '작업내용 묶음' : '기준표'}));
      }
      if (scored && e.points !== undefined && !sepA) { sepA = true; frag.append(el('div', {className: 'sep', textContent: '점수가 높은 순'})); }
      if (scored && e.points === undefined && e.i !== -1 && !sepB) { sepB = true; frag.append(el('div', {className: 'sep', textContent: '그 밖의 항목(기준표 순서)'})); }
      const o = el('div', {className: 'opt' + (e.cur ? ' cur' : '')}, el('span', {className: 'lab', textContent: e.label}));
      o.dataset.k = k;
      o.setAttribute('role', 'option');
      if (e.points !== undefined) o.append(el('b', {className: 'pts', textContent: e.points + '점'}));
      if (e.cur && kind === 'item' && r.unsure) o.append(el('span', {className: 'tag', textContent: '추정'}));
      if (e.cur) o.append(el('span', {className: 'now', textContent: '현재'}));
      if (e.why) o.append(el('div', {className: 'why', textContent: e.why}));
      frag.append(o);
    });
    pop.replaceChildren(frag);
    pop.hidden = false;
    input.setAttribute('aria-expanded', 'true');
    const rc = anchor.getBoundingClientRect(), room = innerHeight - rc.bottom, down = room >= 220 || room >= rc.top;
    pop.style.left = Math.max(4, Math.min(rc.left, innerWidth - 440)) + 'px';
    pop.style.minWidth = Math.max(300, rc.width) + 'px';
    pop.style.maxHeight = Math.max(140, Math.min(380, (down ? room : rc.top) - 12)) + 'px';
    pop.style.top = down ? rc.bottom + 2 + 'px' : 'auto';
    pop.style.bottom = down ? 'auto' : innerHeight - rc.top + 2 + 'px';
    const cur = items.findIndex(e => e.cur);
    setHi(input === r.ui.i ? (filter.trim() || cur < 0 ? 0 : cur) : input === r.ui.bundle ? (filter.trim() ? 0 : cur) : -1);
  }

  // 작업내용 칸이 비어 있으면 작업내용(항목이 없으면 항목) 목록을 연다. 저절로 열리므로 고른 줄 없이 시작한다.
  function openEmpty(r) {
    if (!r.ui.t.value.trim()) openPop(r, 'item', r.ui.t, '');
    else if (P && P.input === r.ui.t) closePop(false);
  }

  // 치는 중에, 지금 표·기준표·작업내용 묶음에서 낱말이 모두 든 글을 아래에 보인다. 고르지 않으면 그냥 지나간다.
  function suggestWork(r) {
    const typed = r.ui.t.value.trim(), toks = typed.toLowerCase().split(/\s+/).filter(w => w && w !== 'oo');
    const seen = new Set([typed]), out = [];
    const add = (text, why) => {
      const v = String(text || '').trim();
      if (!v || seen.has(v) || out.length >= 8) return;
      seen.add(v);
      if (toks.every(w => v.toLowerCase().includes(w))) out.push({i: -2, work: v, label: v, why});
    };
    if (suggestOn && toks.length && toks.join('').length >= 2) {
      rows.forEach(x => { if (x !== r) add(x.text, '지금 표'); });
      workBundles.forEach(b => add(b.work, '묶음 ' + b.name));
      refs.forEach(x => add(x.template, '기준표'));
    }
    if (out.length) showPop(r, 'sug', r.ui.t, out, typed, r.ui.t);
    else if (P && P.input === r.ui.t) closePop(false);
  }

  // ---------- 작업내용과 항목이 어긋나 보이는지 ----------
  const gramCache = new Map();
  function grams(text) {
    let g = gramCache.get(text);
    if (g) return g;
    g = new Set();
    for (const word of String(text).replace(/O{2,}|ㅇ{2,}|○{2,}/g, ' ').toLowerCase().match(/[a-z가-힣]+/g) || []) {
      for (let i = 0; i + 1 < word.length; i++) g.add(word.slice(i, i + 2));
    }
    if (gramCache.size > 5000) gramCache.clear();
    gramCache.set(text, g);
    return g;
  }
  const dice = (a, b) => {
    if (!a.size || !b.size) return 0;
    let n = 0;
    for (const x of a) if (b.has(x)) n++;
    return 2 * n / (a.size + b.size);
  };
  // 작업내용이 지금 항목보다 다른 항목의 글과 훨씬 비슷하면 그 항목 이름, 아니면 빈 글.
  function mismatchOf(r) {
    if (!mismatchOn || !r.ref || !r.text.trim()) return '';
    const key = r.ref.gubun + '\u0001' + r.ref.detail + '\u0001' + r.text;
    if (reasonOn && r.mmOk === key) return ''; // 사용자가 [맞음]을 눌렀다
    if (r.mmKey === key && r.mmRefs === refs) return r.mm;
    const w = grams(r.text);
    let own = 0, best = 0, name = '';
    for (const x of refs) {
      const s = dice(w, grams(x.template));
      if (x.gubun === r.ref.gubun && x.detail === r.ref.detail) own = Math.max(own, s);
      else if (s > best) { best = s; name = x.gubun + ' · ' + x.detail; }
    }
    r.mmKey = key;
    r.mmRefs = refs;
    return r.mm = best >= 0.6 && best - own >= 0.3 ? name : '';
  }

  // OO 였던 자리에 지금 든 값의 [시작, 길이]. 양식 글과 맞춰 본다.
  function filledSpans(r) {
    for (const tpl of [r.ref && r.ref.template, r.orig]) {
      const marks = tpl ? markerSpans(tpl) : [];
      if (!marks.length) continue;
      const esc = s => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
      let re = '', p = 0;
      for (const [a, b] of marks) { re += esc(tpl.slice(p, a)) + '(.*?)'; p = b; }
      const m = new RegExp('^' + re + esc(tpl.slice(p)) + '$', 'd').exec(r.text);
      if (!m) continue;
      return marks.map((mk, i) => [m.indices[i + 1][0], m.indices[i + 1][1] - m.indices[i + 1][0], m[i + 1] !== tpl.slice(mk[0], mk[1])])
        .filter(x => x[2] && x[1] > 0).map(x => [x[0], x[1]]);
    }
    return (r.auto || []).map(x => [x[0], x[1]]);
  }

  // 작업내용 칸의 /이름. 설정에 등록한 것이 먼저고, 묶음 이름도 쓸 수 있다.
  let skillLines = [];
  function skills() {
    const out = [];
    const rowOf = (gubun, detail, work) => {
      const same = x => tight(x.gubun + x.detail) === tight(gubun + detail);
      return refs.find(x => same(x) && x.template === work) || refs.find(same);
    };
    for (const line of skillLines) {
      const [name, gubun, detail, work = ''] = line.split('\t'), ref = rowOf(gubun || '', detail || '', work);
      if (ref) out.push({name, ref, work: work || ref.template});
    }
    bundles.forEach(b => out.push({name: b.name, ref: refs[b.row], work: refs[b.row].template}));
    workBundles.forEach(b => out.push({name: b.name, ref: null, work: b.work}));
    return out;
  }
  function suggestSkill(r) {
    const q = tight(r.ui.t.value.trim().slice(1));
    const found = skills().filter(k => tight(k.name).includes(q))
      .sort((a, b) => Number(!tight(a.name).startsWith(q)) - Number(!tight(b.name).startsWith(q)));
    const items = found.slice(0, 30).map(k => ({i: -3, skill: k, label: '/' + k.name, why: (k.ref ? k.ref.gubun + ' · ' + k.ref.detail + ' | ' : '') + k.work}));
    // 띄어 친 낱말이 모두 구분·세부내용·작업내용에 든 기준표 줄
    const words = r.ui.t.value.trim().slice(1).split(/\s+/).map(tight).filter(Boolean), seen = new Set();
    for (const ref of refs) {
      if (items.length >= 60) break;
      const work = ref.template || ref.detail, id = tight(ref.gubun + ref.detail + work), all = tight(ref.gubun + ' ' + ref.detail + ' ' + work);
      if (seen.has(id) || !words.every(w => all.includes(w))) continue;
      seen.add(id);
      items.push({i: -3, skill: {name: work, ref, work}, label: work, why: ref.gubun + ' · ' + ref.detail});
    }
    if (!items.length) { if (P && P.input === r.ui.t) closePop(false); return; }
    showPop(r, 'skill', r.ui.t, items, q || '/', r.ui.t);
    P.kb = true;
    setHi(0); // 바로 Tab 이나 Enter 로 받는다
  }

  // 고른 줄을 적용한다.
  function pickEntry(k) {
    if (!P) return;
    const {row: r, kind, input} = P, e = P.items[k];
    closePop(true);
    if (!e) return;
    if (undoPick && kind !== 'skill') { // /명령은 자기 되돌리기가 있다
      const before = [[r, snapshotRow(r)]];
      undoFill = () => restoreRows(before);
    }
    if (kind === 'skill') {
      hooks.skill(r, e.skill);
    } else if (kind === 'bundle') {
      count(bundleKey(bundles[e.i]));
      hooks.bundle(r, refs[bundles[e.i].row]);
      showBundle(r);
    } else if (kind === 'dept') {
      r.user = e.i.user;
      r.dept = e.i.dept;
      r.edited.user = r.edited.dept = true;
      r.ui.user.value = r.user;
      r.ui.dept.value = r.dept;
      refresh(r);
      hooks.changed(r);
    } else if (e.work !== undefined) { // 작업내용 묶음: 글만 바꾼다
      if (e.work === r.text) return;
      if (e.use) count(e.use);
      r.undo = r.text ? {text: r.text, auto: r.auto, inf: r.inf} : null;
      r.text = e.work;
      r.auto = [];
      r.inf = null;
      r.tv++;
      r.edited.text = true;
      refresh(r);
      hooks.changed(r);
    } else if (kind === 'item') {
      if (e.i >= 0 && r.ref && sameRef(refs[e.i], r.ref) && input !== r.ui.t) { // 지금 것을 다시 고르면 추정을 확인한 것으로 본다
        if (r.unsure) { r.unsure = false; r.ok = true; refresh(r); hooks.changed(r); }
        return;
      }
      if (e.i < 0 && !r.ref) return;
      hooks.choose(r, e.i < 0 ? null : refs[e.i], true);
    } else {
      input.value = r.infra = e.i;
      countInfra(input);
      r.edited.infra = true;
      applyInfra(r);
      refresh(r);
      hooks.changed(r);
    }
  }

  // 키로 고른 뒤에는 칸이 다시 선택 상태가 된다.
  function pickAt(t) {
    pickEntry(P.hi);
    if (cellAt_(t)) { setMode(t, ''); t.select(); }
  }

  // 목록이 열려 있을 때의 키. 처리했으면 true.
  function popKey(e) {
    if (!P || P.input !== e.target) return false;
    const n = pop.querySelectorAll('.opt').length;
    switch (e.key) {
      case 'ArrowDown': P.moved = true; setHi(P.hi + 1); break;
      case 'ArrowUp': P.moved = true; setHi(P.hi < 0 ? n - 1 : P.hi - 1); break;
      case 'PageDown': P.moved = true; setHi(P.hi + 8); break;
      case 'PageUp': P.moved = true; setHi(P.hi - 8); break;
      case 'Enter':
        if (P.hi < 0) { closePop(true); return false; } // 고르지 않았으면 닫고 원래 Enter 대로 아래 행으로
        pickAt(e.target);
        break;
      case 'Escape': peopleSeq++; closePop(true); break;
      case 'Tab':
        if (e.shiftKey || P.hi < 0 || !(P.kb || P.moved || P.typed)) { closePop(true); return false; }
        pickAt(e.target); // Enter 와 같이 고른다
        break;
      default: return false;
    }
    e.preventDefault();
    return true;
  }

  // ---------- 셀 범위 선택과 Ctrl+D (아래로 채우기) ----------
  const COLS = ['bundle', 'date', 'no', 'infra', 'i', 't', 'time', 'user', 'dept'];
  let sel = null;      // {a: {r, c}, b: {r, c}} 고른 범위의 두 모서리
  let dragFrom = null; // 마우스를 누른 칸
  let undoFill = null; // 마지막 채우기를 되돌리는 함수

  const cellAt_ = t => {
    const c = t && t.dataset && t.dataset.c, tr = c && t.closest('tr');
    return tr && tr._r && COLS.includes(c) ? {r: tr._r, c} : null;
  };
  // 고른 범위의 보이는 행(위에서 아래)과 열
  function selection() {
    if (!sel) return null;
    let i = rows.indexOf(sel.a.r), j = rows.indexOf(sel.b.r);
    if (i < 0 || j < 0) return null;
    let x = COLS.indexOf(sel.a.c), y = COLS.indexOf(sel.b.c);
    return {rows: rows.slice(Math.min(i, j), Math.max(i, j) + 1).filter(r => r.ui && !r.ui.tr.hidden), cols: COLS.slice(Math.min(x, y), Math.max(x, y) + 1)};
  }
  const boxOf = (r, c) => r.ui.tr.querySelector(`[data-c="${c}"]`);
  function paintSel() {
    for (const td of tbody.querySelectorAll('td.sel')) td.classList.remove('sel');
    const s = selection();
    if (!s) return;
    for (const r of s.rows) for (const c of s.cols) { const b = boxOf(r, c); if (b) b.closest('td').classList.add('sel'); }
  }
  function select(a, b) {
    sel = a.r === b.r && a.c === b.c ? null : {a, b};
    paintSel();
  }

  const copySpan = v => v ? [...v] : v;
  const snapshotRow = r => ({date: r.date, no: r.no, infra: r.infra, user: r.user, dept: r.dept, text: r.text, auto: (r.auto || []).map(copySpan), inf: copySpan(r.inf),
    time: r.time, timeFrom: r.timeFrom, ref: r.ref, gubun: r.gubun, sub: r.sub, unsure: r.unsure, ok: r.ok, edited: {...r.edited}});

  // 위 행 from 의 c 칸 값을 r 에 넣는다. 바꿨으면 true.
  function copyCell(from, r, c) {
    if (c === 'bundle') c = 'i';
    if (c === 'i') { // 구분과 세부내용만 옮긴다
      if (!from.ref && !from.gubun && !from.sub) return false;
      r.seq++;
      r.ref = from.ref;
      r.gubun = from.gubun;
      r.sub = r.raw ? from.sub || (from.ref ? from.ref.detail : '') : r.sub;
      r.edited.ref = r.edited.text = r.edited.time = true; // 다른 칸은 지금 값 그대로
      r.unsure = r.ok = r.needSlots = r.needTime = false;
      r.undo = null;
    } else if (c === 't') {
      r.text = from.text;
      r.auto = (from.auto || []).map(copySpan);
      r.inf = copySpan(from.inf) || null;
      r.tv++;
      r.edited.text = true;
      r.needSlots = false;
      r.undo = null;
    } else if (c === 'time') {
      r.time = from.time;
      r.timeFrom = '';
      r.edited.time = true;
    } else if (c === 'no') {
      if (!r.manual) return false; // 목록에서 온 번호는 바꾸지 않는다
      r.no = from.no;
    } else {
      r[c] = from[c];
      r.edited[c] = true;
      if (c === 'infra') applyInfra(r);
    }
    return true;
  }

  // 고른 범위의 맨 윗줄을 아래로 채운다. 범위가 없으면 바로 윗줄의 같은 칸을 가져온다(엑셀의 Ctrl+D).
  function fillDown(here) {
    let s = selection();
    if (!s || s.rows.length < 2) {
      const above = neighbor(here.r.ui.tr, -1);
      if (!above) return;
      s = {rows: [above._r, here.r], cols: s ? s.cols : [here.c]};
    }
    const [top, ...rest] = s.rows, before = rest.map(r => [r, snapshotRow(r)]);
    const done = [];
    for (const r of rest) {
      const prev = r.date;
      let changed = false;
      for (const c of s.cols) changed = copyCell(top, r, c) || changed;
      if (!changed) continue;
      refresh(r);
      hooks.changed(r, prev);
      done.push(r);
    }
    if (!done.length) return;
    undoFill = () => restoreRows(before);
  }

  function onSelectStart(e) {
    const at = cellAt_(e.target);
    if (!at || e.button !== 0) { if (!at) select_none(); return; }
    if (e.shiftKey) { // 지금 칸에서 누른 칸까지
      const from = sel ? sel.a : cellAt_(document.activeElement);
      if (from) { e.preventDefault(); select(from, at); }
      return;
    }
    select_none();
    dragFrom = at;
  }
  function select_none() { if (sel) { sel = null; paintSel(); } }
  function onSelectDrag(e) {
    if (!dragFrom || !(e.buttons & 1)) { dragFrom = null; return; }
    const td = e.target.closest && e.target.closest('td'), box = td && td.querySelector('[data-c]');
    const at = cellAt_(box);
    if (!at) return;
    select(dragFrom, at);
  }

  // ---------- 셀 커서 (엑셀처럼) ----------
  // 칸의 상태는 input.dataset.mode 다. 없으면 선택(글 전체를 골라 둠), 'enter' 는 치기 시작해 덮어쓰는 중,
  // 'edit' 는 F2 나 두 번 눌러 고치는 중이다. 선택·덮어쓰기에서는 방향키가 칸을 옮기고, 고치는 중에는 커서를 옮긴다.
  const isCell = t => !!cellAt_(t);
  function setMode(t, mode) {
    if (mode) t.dataset.mode = mode; else delete t.dataset.mode;
  }
  const atEnd = t => t.setSelectionRange(t.value.length, t.value.length);
  const allSelected = t => t.selectionStart === 0 && t.selectionEnd === t.value.length;
  function beginEdit(t) {
    if (t.dataset.mode === 'edit') return;
    if (!t.dataset.mode) t.dataset.was = t.value; // Esc 로 되돌릴 값
    setMode(t, 'edit');
    atEnd(t);
  }
  function beginEnter(t) {
    if (t.dataset.mode) return;
    t.dataset.was = t.value;
    if (!allSelected(t)) t.select(); // 치는 글이 지금 값을 덮어쓴다
    setMode(t, 'enter');
  }
  function goCell(r, c) {
    const box = boxOf(r, c);
    if (!box) return false;
    box.focus();
    box.select();
    r.ui.tr.scrollIntoView({block: 'nearest'});
    return true;
  }
  // at 에서 (dr, dc) 쪽의 다음 칸. 가려진 행, 없는 칸(직접 더하지 않은 행의 번호), 가려진 묶음 열은 건너뛴다.
  function nextCell(at, dr, dc) {
    let {r, c} = at;
    if (dr) {
      let tr = r.ui.tr;
      while ((tr = neighbor(tr, dr))) if (boxOf(tr._r, c)) return {r: tr._r, c};
      return null;
    }
    const nobd = tbody.closest('table').classList.contains('nobd');
    for (let i = COLS.indexOf(c) + dc; i >= 0 && i < COLS.length; i += dc) {
      if (!(nobd && COLS[i] === 'bundle') && boxOf(r, COLS[i])) return {r, c: COLS[i]};
    }
    return null;
  }
  // (dr, dc) 쪽 끝 칸
  function edgeCell(at, dr, dc) {
    let cur = at, n;
    while ((n = nextCell(cur, dr, dc))) cur = n;
    return cur;
  }

  // 선택 상태의 키. 처리했으면 true.
  function cellKey(e, t) {
    const at = cellAt_(t);
    if (!at) return false;
    const editing = t.dataset.mode === 'edit';
    if (e.key === 'F2') { e.preventDefault(); closePop(false); if (editing) { setMode(t, ''); t.select(); } else beginEdit(t); return true; }
    if (e.key === 'Escape') {
      if (t.dataset.mode) { // 고치던 것을 버린다
        e.preventDefault();
        const was = t.dataset.was;
        if (was !== undefined && t.value !== was) { t.value = was; t.dispatchEvent(new Event('input', {bubbles: true})); }
        closePop(true);
        setMode(t, '');
        t.select();
        return true;
      }
      if (sel) { select_none(); return true; }
      return false;
    }
    if (e.altKey || e.metaKey) return false;
    const arrows = {ArrowUp: [-1, 0], ArrowDown: [1, 0], ArrowLeft: [0, -1], ArrowRight: [0, 1]};
    const d = arrows[e.key];
    if (d && !editing) {
      e.preventDefault();
      if (e.shiftKey) { // 범위 넓히기
        const a = sel ? sel.a : at, b = sel ? sel.b : at;
        const n = e.ctrlKey ? edgeCell(b, ...d) : nextCell(b, ...d);
        if (n) { select(a, n); n.r.ui.tr.scrollIntoView({block: 'nearest'}); }
        return true;
      }
      const n = e.ctrlKey ? edgeCell(at, ...d) : nextCell(at, ...d);
      select_none();
      if (n) goCell(n.r, n.c); else { setMode(t, ''); t.select(); }
      return true;
    }
    if ((e.key === 'Home' || e.key === 'End') && !editing && !e.shiftKey) {
      e.preventDefault();
      const n = edgeCell(at, 0, e.key === 'Home' ? -1 : 1);
      select_none();
      goCell(n.r, n.c);
      return true;
    }
    if (e.ctrlKey) return false;
    if (e.key === 'Tab' && !(editing && at.c === 't' && leftover(t.value).length)) {
      const step = e.shiftKey ? -1 : 1;
      let n = nextCell(at, 0, step);
      if (!n) { const tr = neighbor(at.r.ui.tr, step); if (tr) n = edgeCell({r: tr._r, c: at.c}, 0, -step); }
      select_none();
      if (n) { e.preventDefault(); goCell(n.r, n.c); return true; }
      return false; // 표의 끝이면 브라우저가 밖으로 옮긴다
    }
    if (e.key === 'Enter') {
      e.preventDefault();
      const n = nextCell(at, e.shiftKey ? -1 : 1, 0);
      select_none();
      if (n) goCell(n.r, n.c); else { setMode(t, ''); t.select(); }
      return true;
    }
    if (!editing && !t.dataset.mode && (e.key === 'Delete' || e.key === 'Backspace')) {
      e.preventDefault();
      clearCells(at);
      return true;
    }
    if (e.key.length === 1) beginEnter(t); // 글자를 치면 덮어쓴다
    return false;
  }

  // ---------- 지우기, 복사, 붙여넣기 ----------
  const targets = at => {
    const s = selection();
    return s && (s.rows.length > 1 || s.cols.length > 1) ? s : {rows: [at.r], cols: [at.c]};
  };
  const cellText = (r, c) => c === 'time' ? r.time : (boxOf(r, c) || {value: ''}).value;

  // r 의 c 칸을 v 로 바꾼다. 바꿨으면 true. 항목과 묶음은 이름이 같은 것이 있을 때만 바꾸고 다른 칸은 그대로 둔다.
  function setCell(r, c, v) {
    const box = boxOf(r, c);
    if (!box) return false;
    v = String(v);
    if (c === 'bundle') {
      const b = bundles.find(x => x.label === v.trim());
      if (!v.trim() && bundleAt(r) >= 0) { hooks.choose(r, null); showBundle(r); return true; } // 묶음을 지우면 항목을 비운다
      if (b) { count(bundleKey(b)); hooks.bundle(r, refs[b.row]); }
      return !!b;
    }
    if (c === 'i') {
      if (!v.trim()) { if (!r.ref && !r.gubun) return false; hooks.choose(r, null); return true; }
      const i = labels.findIndex(x => x === v.trim());
      if (i < 0) return false;
      hooks.bundle(r, refs[i]);
      return true;
    }
    if (cellText(r, c) === v) return false;
    const prev = r.date;
    if (c === 't') {
      r.auto = shiftAuto(r.auto, r.text, v);
      if (r.inf) r.inf = shiftAuto([r.inf], r.text, v)[0] || null;
      r.text = v;
      r.tv++;
      r.edited.text = true;
      r.needSlots = false;
    } else if (c === 'time') {
      r.time = v;
      r.timeFrom = '';
      r.edited.time = true;
    } else if (c === 'no') {
      r.no = v;
    } else {
      r[c] = v;
      r.edited[c] = true;
      if (c === 'infra') { box.value = v; countInfra(box); applyInfra(r); }
    }
    refresh(r);
    hooks.changed(r, c === 'date' ? prev : undefined);
    return true;
  }

  function undoable(list, change) {
    const before = list.map(r => [r, snapshotRow(r)]);
    if (!change()) return;
    undoFill = () => restoreRows(before);
  }
  function restoreRows(before) {
    for (const [r, old] of before) {
      const now = r.date;
      Object.assign(r, old);
      r.tv++;
      r.seq++;
      if (rows.includes(r)) { refresh(r); hooks.changed(r, now); }
    }
  }

  function clearCells(at) {
    const s = targets(at);
    closePop(false);
    undoable(s.rows, () => {
      let any = false;
      for (const r of s.rows) for (const c of s.cols) if (c !== 'bundle' || s.cols.length === 1) any = setCell(r, c, '') || any;
      return any;
    });
    const box = boxOf(at.r, at.c);
    if (box) box.select();
  }

  // 선택 상태에서만 칸 단위로 복사하고 붙여넣는다. 고치는 중에는 브라우저 그대로다.
  function onCopy(e) {
    const t = e.target, at = cellAt_(t);
    if (!at || t.dataset.mode) return;
    const s = targets(at);
    e.preventDefault();
    e.clipboardData.setData('text/plain', s.rows.map(r => s.cols.map(c => cellText(r, c).replace(/[\t\r\n]+/g, ' ')).join('\t')).join('\n'));
    if (e.type === 'cut') clearCells(at);
  }
  function onPaste(e) {
    const t = e.target, at = cellAt_(t);
    if (!at || t.dataset.mode) return;
    e.preventDefault();
    closePop(false);
    const data = e.clipboardData.getData('text/plain').replace(/\r/g, '').replace(/\n$/, '').split('\n').map(l => l.split('\t'));
    const s = targets(at), one = data.length === 1 && data[0].length === 1;
    let list, cols;
    if (one) { list = s.rows; cols = s.cols; } // 값 하나는 고른 칸 모두에
    else {
      const start = rows.indexOf(s.rows[0]);
      list = rows.slice(start).filter(r => r.ui && !r.ui.tr.hidden).slice(0, data.length);
      cols = COLS.slice(COLS.indexOf(s.cols[0]));
    }
    undoable(list, () => {
      let any = false;
      list.forEach((r, i) => {
        (one ? cols : cols.slice(0, data[i].length)).forEach((c, j) => { any = setCell(r, c, one ? data[0][0] : data[i][j]) || any; });
      });
      return any;
    });
    if (!one && (list.length > 1 || data[0].length > 1)) select(at, {r: list.at(-1), c: cols[Math.min(data[0].length, cols.length) - 1]});
    const box = boxOf(at.r, at.c);
    if (box) box.select();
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
    t.dataset.was = t.value;
    setMode(t, 'edit');
    const h = back ? m.at(-1) : m[0];
    if (h) t.setSelectionRange(h[0], h[1]);
    else t.setSelectionRange(t.value.length, t.value.length);
    tr.scrollIntoView({block: 'nearest'});
  }

  function onKeydown(e) {
    const t = e.target, c = t.dataset && t.dataset.c;
    if (!c) return;
    if (e.isComposing || e.keyCode === 229) { // 한글 조합 중에는 움직이지 않는다
      if (isCell(t)) beginEnter(t);
      return;
    }
    const tr = t.closest('tr');
    if (e.ctrlKey && !e.altKey && !e.metaKey && e.code === 'KeyD') { // 한글 자판에서도 되게 code 로 본다
      e.preventDefault(); // 브라우저의 즐겨찾기
      const at = cellAt_(t);
      if (at) { closePop(true); fillDown(at); }
      return;
    }
    if (e.ctrlKey && !e.altKey && !e.metaKey && !e.shiftKey && e.code === 'KeyZ' && undoFill && t.dataset.mode !== 'edit') {
      e.preventDefault();
      undoFill();
      undoFill = null;
      return;
    }
    if (popKey(e)) return;
    if ((c === 'user' || c === 'dept') && e.altKey && e.key === 'ArrowDown') { e.preventDefault(); suggestPeople(tr._r, t, 0); return; }
    if ((c === 'i' || c === 'infra' || c === 't' || c === 'bundle') && (e.key === 'F4' || e.key === 'ArrowDown' && e.altKey)) { // 목록 열기
      e.preventDefault();
      openPop(tr._r, c === 'infra' || c === 'bundle' ? c : 'item', t, '');
      if (P && P.input === t) { P.kb = true; if (P.hi < 0) setHi(0); }
      return;
    }
    tabbing = e.key === 'Tab';
    if (e.key === 'Tab' && c === 't' && !e.ctrlKey && !e.altKey && t.dataset.mode === 'edit' && leftover(t.value).length) { // 고치는 중의 Tab 은 OO 를 옮겨 다닌다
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
    cellKey(e, t);
  }

  function onFocusin(e) {
    const t = e.target, tr = t.closest && t.closest('tr');
    if (!tr || !tr._r) return;
    activate(tr._r);
    const at = cellAt_(t);
    if (at) setMode(t, '');
    if (at && sel && (sel.a.r !== at.r || sel.a.c !== at.c)) select_none(); // 다른 칸으로 가면 범위를 버린다
    if (t.dataset.c === 'dept') suggestPeople(tr._r, t, 0);
    if (t.dataset.c === 'time') t.value = tr._r.time; // 함수는 식이 보이게 한다
    if (at) t.dataset.was = t.value;
    if (at) t.select(); // 셀 커서: 글 전체를 골라 두어 치면 덮어쓴다
  }

  function onInput(e) {
    const t = e.target, c = t.dataset && t.dataset.c, tr = c && t.closest('tr');
    if (!tr) return;
    if (!t.dataset.mode && isCell(t)) setMode(t, 'enter');
    undoFill = null; // 그 뒤에 고쳤으면 채우기 되돌리기는 하지 않는다
    select_none();
    const r = tr._r;
    let prev;
    if (c === 'i') { openPop(r, 'item', t, t.value); return; } // 글자를 치면 목록을 거른다
    if (c === 'bundle') { openPop(r, 'bundle', t, t.value); return; } // 글자를 치면 묶음을 거른다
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
      if (c === 'infra' && P && P.input === t) openPop(r, 'infra', t, t.value); // 열려 있으면 거른다
    } else return;
    if (c === 'user') suggestPeople(r, t, 200);
    refresh(r);
    hooks.changed(r, c === 'date' ? prev : undefined);
    if (c === 't') { const v = r.ui.t.value.trim(); if (v.startsWith('/')) suggestSkill(r); else if (v) suggestWork(r); else openEmpty(r); }
  }

  // 칸을 떠날 때 "30분" 같은 글을 30 으로 바로잡는다. 틀린 글은 그대로 둔다.
  function onFocusout(e) {
    if (e.target.dataset && e.target.dataset.mode) setMode(e.target, '');
    peopleSeq++;
    const emptied = !!e.target.dataset && e.target.dataset.c === 'bundle' && !e.target.value.trim(); // 목록을 닫으면 글이 되살아난다
    if (P && P.input === e.target) closePop(true);
    const bt = e.target.dataset && e.target.dataset.c === 'bundle' && e.target.closest('tr');
    if (bt && emptied && bundleAt(bt._r) >= 0) setCell(bt._r, 'bundle', ''); // 글을 모두 지우고 떠나면 묶음을 지운다
    else if (bt) showBundle(bt._r); // 맞는 묶음이 없는 글은 지운다
    const t = e.target, tr = t.dataset && t.dataset.c === 'time' && t.closest('tr');
    if (!tr) return;
    const r = tr._r, p = Pure.parseTime(r.time);
    if (p.ok && p.value !== r.time.trim() && r.edited.time) r.time = p.value;
    refreshTime(r);
    if (r.edited.time) hooks.changed(r);
  }

  function onClick(e) {
    if (e.shiftKey || sel) return; // 범위를 고르는 중에는 목록을 열지 않는다
    const cc = e.target.dataset && e.target.dataset.c;
    if (isCell(e.target) && !e.target.dataset.mode) e.target.select(); // 누르면 커서가 아니라 칸이 골라진다
    if (cc === 'i' || cc === 'infra' || cc === 'bundle') { // 누르면 목록을 연다. 이미 열려 있으면 닫는다
      if (P && P.input === e.target) closePop(true);
      else openPop(e.target.closest('tr')._r, cc === 'i' ? 'item' : cc, e.target, '');
      return;
    }
    const b = e.target.closest && e.target.closest('button[data-act]');
    if (!b) return;
    const r = b.closest('tr')._r;
    if (b.dataset.act === 'add') { hooks.add(r); return; }
    if (b.dataset.act === 'mmok') { r.mmOk = r.ref.gubun + '\u0001' + r.ref.detail + '\u0001' + r.text; refresh(r); return; }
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
      r.ui.i.focus();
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
      // 인프라를 직접 쳐서 넣은 것도 칸을 떠날 때 센다
      tbody.addEventListener('focusin', e => { if (e.target.dataset.c === 'infra') e.target._was = e.target.value; });
      tbody.addEventListener('focusout', e => { if (e.target.dataset.c === 'infra') countInfra(e.target); });
      pop = el('div', {className: 'pop', hidden: true});
      pop.setAttribute('role', 'listbox');
      pop.addEventListener('mousedown', e => { // 입력 칸이 초점을 잃지 않게 한다
        e.preventDefault();
        const o = e.target.closest('.opt');
        if (o) pickEntry(+o.dataset.k);
      });
      document.body.append(pop);
      document.addEventListener('scroll', e => { // 글을 지우면 작업내용 칸 자체의 가로 위치가 바뀐다. 그때는 닫지 않는다.
        if (P && !pop.contains(e.target) && e.target !== P.input && e.target !== P.row.ui.back) closePop(true);
      }, true);
      addEventListener('resize', () => closePop(true));
      panelTitle = document.querySelector('#pn');
      panelText = document.querySelector('#pd');
      panelMeta = document.querySelector('#pm');
      panelNote = document.querySelector('#pnote');
      panelTest = document.querySelector('#pdTest');
      panelTest.onclick = () => { if (active) hooks.teach(active); };
      tbody.addEventListener('keydown', onKeydown);
      tbody.addEventListener('mousedown', onSelectStart);
      tbody.addEventListener('mouseover', onSelectDrag);
      document.addEventListener('mouseup', () => { dragFrom = null; });
      tbody.addEventListener('mousedown', () => { tabbing = false; });
      tbody.addEventListener('focusin', onFocusin);
      tbody.addEventListener('input', onInput);
      tbody.addEventListener('focusout', onFocusout);
      tbody.addEventListener('click', onClick);
      tbody.addEventListener('dblclick', e => { if (isCell(e.target)) { closePop(true); beginEdit(e.target); } });
      tbody.addEventListener('compositionstart', e => { if (isCell(e.target)) beginEnter(e.target); });
      tbody.addEventListener('copy', onCopy);
      tbody.addEventListener('cut', onCopy);
      tbody.addEventListener('paste', onPaste);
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
    setInfra(list) { infraList = Array.isArray(list) ? list.filter(v => typeof v === 'string') : []; },
    selectedRows() { const s = selection(); return s && s.rows.length > 1 ? s.rows : active ? [active] : []; },
    setUndo(fn) { undoFill = fn; },
    undo() { if (!undoFill) return false; undoFill(); undoFill = null; return true; },
    undoable,
    ready(t) { setMode(t, ''); },
    setSkills(lines) { skillLines = Array.isArray(lines) ? lines.filter(v => typeof v === 'string') : []; },
    setUndoPick(on) { undoPick = on; },
    setReason(on) { reasonOn = on; for (const r of rows) if (r.ui) refresh(r); },
    setSuggest(on) { suggestOn = on; if (!on && P && P.kind === 'sug') closePop(false); },
    setMismatch(on) { mismatchOn = on; for (const r of rows) if (r.ui) refresh(r); },
    setReview(on) { reviewOn = on; for (const r of rows) if (r.ui) { r.ui.paintKey = null; refresh(r); } },
    // 최종 점검에서 볼 행: 채운 OO 자리, 남은 OO, 어긋나 보이는 항목
    reviewRows: () => rows.filter(r => r.ui && !r.ui.tr.hidden && (filledSpans(r).length || leftover(r.text).length || mismatchOf(r))),
    popOpen: () => !!P,
    setUses(m) { uses = m && typeof m === 'object' ? m : {}; },
    setPastInfra(list) { pastInfra = Array.isArray(list) ? list.filter(v => typeof v === 'string') : []; },
    setRefs(list) {
      refs = list;
      setTimeout(buildBundles);
      labels = refs.map(x => {
        const many = refs.filter(y => y.gubun === x.gubun && y.detail === x.detail).length > 1; // 같은 이름이면 작업내용으로 구분
        return (x.gubun || '(빈 구분)') + ' · ' + (x.detail || '(빈 세부내용)') + (many ? ' | ' + (x.template || '(빈 작업내용)') : '');
      });
    },
    // 행 전체를 새로 그린다. 보던 칸은 같은 번호의 같은 칸으로 되돌린다.
    render(list) {
      closePop(false);
      const was = document.activeElement, tr0 = was && tbody.contains(was) ? was.closest('tr') : null;
      const key = tr0 ? tr0._r.key : '', col = key ? was.dataset.c : '';
      const from = key ? was.selectionStart : null, to = key ? was.selectionEnd : null;
      const activeKey = active ? active.key : '';
      rows = list;
      active = null;
      sel = undoFill = dragFrom = null;
      tbody.replaceChildren(...rows.map((r, i) => makeRow(r, i + 1)));
      tbody.closest('table').classList.toggle('nobd', !bundles.length);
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
    setBundles(lines) { bundleLines = Array.isArray(lines) ? lines.filter(v => typeof v === 'string') : []; buildBundles(); },
    bundleMisses,
    parseBundle,
    tight,
    showDetail: showPanel,
    current: () => active,
    // app.js 가 rows 에 넣은 행 r 의 줄을 만들어 끼운다. 번호를 다시 매긴다.
    inserted(r) {
      const at = rows.indexOf(r), tr = makeRow(r, at + 1);
      tbody.insertBefore(tr, at + 1 < rows.length ? rows[at + 1].ui.tr : null);
      renumber();
      applyFilter(true);
      return tr;
    },
    // 여러 행을 한 번에 끼운다. 아래 줄부터 만들면 바로 아래 줄은 이미 화면에 있다.
    insertedMany(list) {
      for (const r of [...list].sort((x, y) => rows.indexOf(y) - rows.indexOf(x))) {
        const at = rows.indexOf(r), tr = makeRow(r, at + 1), next = rows[at + 1];
        tbody.insertBefore(tr, next ? next.ui.tr : null);
      }
      renumber();
      applyFilter(true);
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
