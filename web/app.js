'use strict';
// 외부 글은 textContent 와 value 로만 넣는다.
const TOKEN = location.hash.slice(1);
const $ = s => document.querySelector(s);

let refs = [];      // 기준표
let times = {};     // 시간 데이터: 다듬은 세부내용 → 분
let rows = [];      // 화면의 행. 목록에 적은 순서와 같다
let working = false; // 엑셀 작업 중
let choosing = 0;    // 고른 행의 자리를 받아오는 중
let uploading = 0;   // 목록 파일을 보내는 중

function el(tag, props, ...children) {
  const e = Object.assign(document.createElement(tag), props);
  e.append(...children);
  return e;
}

function fail(message, status) {
  return Object.assign(new Error(message), {status});
}

async function api(path, body, opt) {
  let r;
  try {
    r = await fetch('/api/' + path, {
      method: body === undefined ? 'GET' : 'POST',
      headers: {'X-Token': TOKEN, 'Content-Type': 'application/json'},
      body: body === undefined ? undefined : JSON.stringify(body), ...opt});
  } catch {
    throw fail('프로그램과 연결이 끊겼습니다. 프로그램을 다시 실행하세요.', 0);
  }
  const data = await r.json().catch(() => ({}));
  if (!r.ok) throw fail((data && data.error) || '요청을 처리하지 못했습니다.', r.status);
  return data;
}

// 같은 글이면 건드리지 않는다. 글 노드를 새로 만들면 긴 표가 있는 화면 전체가 다시 배치된다.
function put(node, text) { if (node.textContent !== text) node.textContent = text; }

function say(node, text, isError) {
  put(node, text);
  node.classList.toggle('error', !!isError);
}

// 엑셀 작업은 느리다. 버튼을 잠그고 지난 시간을 보여준다. 성공하면 결과를, 실패하면 null 을 준다.
async function slow(node, label, fn) {
  if (working) return null;
  working = true;
  lockButtons();
  const t0 = Date.now();
  const tick = () => {
    const sec = Math.round((Date.now() - t0) / 1000);
    say(node, `${label} (${sec}초)` + (sec >= 60 ? ' 오래 걸리면 엑셀의 로그인·보안 창이 떠 있는지 확인하세요.' : ''));
  };
  tick();
  const timer = setInterval(tick, 1000);
  try {
    const out = await fn();
    say(node, '');
    return out;
  } catch (e) {
    say(node, e.message, true);
    return null;
  } finally {
    clearInterval(timer);
    working = false;
    lockButtons();
  }
}

function lockButtons() {
  for (const f of files) {
    f.pick.disabled = f.read.disabled = working;
    f.reload.disabled = working || !f.state.path;
  }
  $('#generate').disabled = working || choosing > 0 || uploading > 0 || rows.length === 0;
  $('#csvPick').disabled = uploading > 0;
  $('#csvOrig').disabled = uploading > 0 || working;
  $('#csvClear').disabled = uploading > 0 || csvFiles === 0;
}

// ---------- 1 파일 ----------

const files = [...document.querySelectorAll('.file')].map(box => {
  const kind = box.dataset.kind;
  const f = {
    kind, state: {},
    path: el('p', {className: 'path'}), info: el('p', {className: 'sub'}), msg: el('span', {className: 'msg'}),
    pick: el('button', {type: 'button', textContent: '파일 선택'}),
    reload: el('button', {type: 'button', textContent: '다시 읽기'}),
    read: el('button', {type: 'button', textContent: '이 경로 읽기'}),
    input: el('input', {type: 'text', spellcheck: false, placeholder: 'C:\\업무\\파일.xlsx'}),
  };
  f.msg.setAttribute('role', 'status');
  f.input.setAttribute('aria-label', box.querySelector('h3').textContent + ' 경로');
  box.append(f.path, f.info, el('div', {className: 'bar'}, f.pick, f.reload, f.msg),
    el('details', {}, el('summary', {textContent: '경로 직접 입력'}), el('div', {className: 'bar'}, f.input, f.read)));
  const load = async (path, body, label) => {
    const st = await slow(f.msg, label, () => api(path, {kind, ...body}));
    if (!st) return;
    showState(st);
    if (st.cancelled) return;
    f.input.value = '';
    say(f.msg, '읽었습니다.');
    if (rows.length) await rebuild(); // 새 자료로 다시 제안한다. 고친 값은 남는다
  };
  f.pick.onclick = () => load('pick', {}, '파일 창에서 고르면 읽습니다');
  f.reload.onclick = () => load('reload', {}, '엑셀을 읽는 중입니다');
  f.read.onclick = () => {
    if (f.input.value.trim()) load('pick', {path: f.input.value}, '엑셀을 읽는 중입니다');
    else say(f.msg, '경로를 입력하세요.', true);
  };
  f.input.onkeydown = e => { if (e.key === 'Enter' && !e.isComposing && !f.read.disabled) f.read.click(); };
  return f;
});

let csvFiles = 0; // 첨부한 파일 수

function showState(st) {
  refs = st.refs;
  times = st.times || {};
  api('infra').then(o => Grid.setPastInfra(o.infra)).catch(() => { /* 목록에만 쓴다 */ });
  loadUses();
  applyUI(st.ui);
  $('#timeClear').hidden = !st.time.path;
  Grid.setRefs(refs);
  $('#ver').textContent = 'v' + st.version;
  showCSV(st);
  for (const f of files) {
    const s = f.state = st[f.kind];
    f.path.textContent = s.path || '선택한 파일이 없습니다.';
    f.info.textContent = s.path ? `${s.count.toLocaleString()}행, ${s.time}에 읽음` : '';
    if (f.kind === 'time' && s.path) { // 이름이 다르면 채워지지 않으므로 몇 개가 맞는지 보여 준다
      const names = new Set(refs.map(x => timeName(x.detail)));
      const hit = Object.keys(times).filter(k => names.has(k)).length;
      f.info.append(el('br'), el('span', {className: hit ? '' : 'need', textContent: `기준표 세부내용과 이름이 같은 것: ${hit.toLocaleString()}개`}));
      // 어디가 다른지 보이도록 두 쪽 이름을 나란히 둔다
      const list = (title, all) => el('div', {}, el('b', {textContent: `${title} (${all.length})`}),
        el('ul', {}, ...all.slice(0, 40).map(v => el('li', {textContent: v}))));
      const lost = (st.timeNames || []).filter(v => !names.has(timeName(v)));
      const bases = [...new Set(refs.map(x => x.detail).filter(v => v && !Object.hasOwn(times, timeName(v))))];
      if (lost.length || bases.length) {
        f.info.append(el('details', {className: 'names', open: !hit},
          el('summary', {textContent: '맞지 않는 이름 보기'}),
          list('시간표에만 있는 이름', lost), list('시간이 없는 기준표 세부내용', bases)));
      }
    }
    if (f.kind === 'hist' && st.histError) f.info.append(el('br'), el('span', {className: 'need', textContent: st.histError}));
    if (s.missing) {
      f.info.append(el('br'), el('span', {className: 'need',
        textContent: '이 위치에 파일이 없습니다. 다시 선택하세요. 지금은 전에 읽은 내용을 씁니다.'}));
    }
  }
  lockButtons();
}

// ---------- 2 인시던트 목록 파일과 대상 ----------

function showCSV(st) {
  csvFiles = st.files.length;
  $('#csvList').replaceChildren(...st.files.map(f => {
    const s = f.sample, line = [s.no, s.user + (s.dept ? '/' + s.dept : ''), oneLine(s.detail).slice(0, 40)].filter(Boolean).join(' · ');
    return el('li', {}, `${f.name}: ${f.count.toLocaleString()}건`, el('span', {className: 'sample', textContent: '첫 건: ' + line}));
  }));
  $('#csvTotal').textContent = st.files.length ? `합친 인시던트 ${st.total.toLocaleString()}건. 같은 번호는 하나로 합칩니다.` : '';
  lockButtons();
}
const oneLine = s => (s || '').split(/\s+/).filter(Boolean).join(' ');

async function postCSV(file) {
  let r;
  try {
    await file.slice(0, 1).arrayBuffer(); // 브라우저가 읽지 못하는 파일을 연결 끊김과 구분한다
  } catch {
    throw fail('브라우저가 이 파일을 읽지 못했습니다. [원본 위치에서 읽기]로 골라 주세요.', 0);
  }
  try {
    r = await fetch('/api/csv?name=' + encodeURIComponent(file.name), {method: 'POST', headers: {'X-Token': TOKEN, 'Content-Type': 'application/octet-stream'}, body: file});
  } catch {
    throw fail('프로그램과 연결이 끊겼습니다. 프로그램을 다시 실행하세요.', 0);
  }
  const data = await r.json().catch(() => ({}));
  if (!r.ok) throw fail((data && data.error) || '파일을 처리하지 못했습니다.', r.status);
  return data;
}

// 엑셀로 여는 파일은 몇 초가 걸린다. 멈춘 것처럼 보이지 않게 지난 시간을 보여준다.
async function timed(label, slowHint, fn) {
  const node = $('#csvMsg'), t0 = Date.now();
  const tick = () => {
    const sec = Math.round((Date.now() - t0) / 1000);
    say(node, label + (sec >= 2 ? ` (${sec}초)${slowHint}` : '') + (sec >= 60 ? ' 오래 걸리면 엑셀의 로그인·보안 창이 떠 있는지 확인하세요.' : ''));
  };
  tick();
  const timer = setInterval(tick, 1000);
  try {
    return await fn();
  } finally {
    clearInterval(timer);
  }
}

const addedNote = (name, out) => `${name}: 새 ${out.added}건, 겹친 ${out.merged}건` + (out.skipped ? `, 번호가 없어 건너뜀 ${out.skipped}줄` : '') +
  (out.sheet ? `, '${out.sheet}' 시트만 읽음` : '') + (out.excel ? ', 엑셀로 열어 읽음' : '');

// 파일을 고른 순서대로 하나씩 보낸다. 나중에 보낸 파일의 값이 이긴다.
async function addFiles(list) {
  const picked = [...list];
  if (!picked.length) return;
  uploading++;
  lockButtons();
  const notes = [];
  let bad = false;
  for (const f of picked) {
    if (!/\.(xlsx|csv|xls)$/i.test(f.name)) { bad = true; notes.push(`${f.name}: 엑셀(xlsx)이나 CSV 파일만 첨부할 수 있습니다.`); continue; } // 형식은 서버가 내용으로 가린다
    try {
      const out = await timed(`${f.name} 읽는 중입니다`, ' 보안 파일이면 엑셀로 열어 읽습니다.', () => postCSV(f));
      showCSV(out);
      notes.push(addedNote(f.name, out));
    } catch (e) {
      bad = true;
      notes.push(`${f.name}: ${e.message}`);
    }
  }
  uploading--;
  lockButtons();
  say($('#csvMsg'), notes.join(' / '), bad);
  schedule();
}

// 파일 창에서 고른 파일을 원래 위치에서 읽는다. 사본이 열리지 않는 보안 파일에 쓴다.
$('#csvOrig').onclick = async () => {
  uploading++;
  lockButtons();
  let note = '', bad = false, cancelled = false;
  try {
    const out = await timed('파일 창에서 고르면 읽습니다', '', () => api('csv/pick', {}));
    showCSV(out);
    cancelled = out.cancelled;
    if (!cancelled) note = addedNote(out.name, out);
  } catch (e) {
    bad = true;
    note = e.message;
  }
  uploading--;
  lockButtons();
  say($('#csvMsg'), note, bad);
  if (!bad && !cancelled) schedule();
};
$('#csvPick').onclick = () => $('#csvInput').click();
$('#csvInput').onchange = e => { const l = [...e.target.files]; e.target.value = ''; addFiles(l); };
$('#csvClear').onclick = async () => {
  try {
    showCSV(await api('csv/clear', {}));
    say($('#csvMsg'), '첨부를 비웠습니다.');
    schedule();
  } catch (e) {
    say($('#csvMsg'), e.message, true);
  }
};
// 창 밖에 놓친 파일을 브라우저가 열지 않게 한다.
for (const ev of ['dragover', 'drop']) addEventListener(ev, e => e.preventDefault());
// Ctrl+R, Ctrl+D 는 표에서 채우기다. 표 밖에서 눌렀을 때 브라우저가 새로고침하거나 즐겨찾기를 열지 않게 한다. 새로고침은 F5 로 한다.
addEventListener('keydown', e => { if (e.ctrlKey && !e.altKey && !e.shiftKey && (e.code === 'KeyR' || e.code === 'KeyD')) e.preventDefault(); });
const drop = $('#drop');
drop.addEventListener('dragover', () => $('.drop').classList.add('over'));
drop.addEventListener('dragleave', () => $('.drop').classList.remove('over'));
drop.addEventListener('drop', e => { $('.drop').classList.remove('over'); addFiles(e.dataTransfer.files); });

// ---------- 행 만들기 ----------

const keyOf = no => no.trim().toUpperCase();
const goodDate = Grid.validDate;

// 서버가 준 양식 조각으로 자동으로 채운 값의 위치를 구한다. 조각을 이어 붙인 글과 다르면 비운다.
function slotInfo(x) {
  const out = [];
  let pos = 0, inf = null;
  x.parts.forEach((p, i) => {
    pos += p.length;
    if (i >= x.slots.length) return;
    const v = x.values[i], fill = v && x.slots[i].kind !== 'infra';
    if (fill) out.push([pos, v.length]);
    else if (x.slots[i].kind === 'infra' && !inf) inf = [pos, x.slots[i].marker.length]; // 인프라 값을 넣을 자리
    pos += fill ? v.length : x.slots[i].marker.length;
  });
  return pos === x.text.length ? {auto: out, inf} : {auto: [], inf: null};
}
const autoRanges = x => slotInfo(x).auto;

// 인프라구분을 추측으로 넣은 이유. 모르는 값은 버린다
const whyOf = v => v === 'none' || v === 'mixed' ? v : '';
// 작업내용의 인프라 자리에 예전 표기(On-Premises 등)가 남았으면 칸의 값으로 바꾼다
function respellSlot(r) {
  const s = r.inf ? r.text.slice(r.inf[0], r.inf[0] + r.inf[1]) : '';
  if (s && s !== r.infra && Pure.canonInfra(s) === r.infra) Grid.applyInfra(r);
}

function fromServer(n, key, count) {
  const ref = n.ref ? refs.find(x => Grid.sameRef(x, n.ref)) || n.ref : null;
  const r = {key, date: n.date, no: n.no, user: n.user, dept: n.dept, detail: n.detail, found: n.found,
    line: n.line, ref, gubun: ref ? ref.gubun : null, unsure: !!(ref && n.suggestion.unsure), text: n.text, ...slotInfo(n), infra: 'OO', infraWhy: '',
    dupPast: n.dupPast, dupList: n.dupList, dupCount: count,
    time: n.time || '', timeFrom: n.timeFrom || '', cands: n.candidates || [], manual: false,
    ok: false, edited: {}, undo: null, tv: 0, seq: 0, left: 0, bad: false, ui: null, needSlots: false, needTime: false};
  if (n.infra && isOn('infra')) { r.infra = n.infra; r.infraWhy = whyOf(n.infraWhy); Grid.applyInfra(r); }
  return r;
}

// 직접 더한 행. 인시던트가 아니라서 목록 파일에서 오는 값이 없고, 모든 칸을 사용자가 정한다.
let manualSeq = 0;
function newManual(date) {
  return {key: 'm\n' + Date.now().toString(36) + '.' + (manualSeq++), date, no: '', user: '', dept: '', detail: '', found: true,
    ref: null, gubun: null, unsure: false, text: '', auto: [], inf: null, infra: 'OO', infraWhy: '', dupPast: false, dupList: false, dupCount: 1,
    time: '', timeFrom: '', cands: [], manual: true, after: '', before: [],
    ok: false, edited: {}, undo: null, tv: 0, seq: 0, left: 0, bad: false, ui: null, needSlots: false, needTime: false,
    raw: false, sub: '', status: '', note: ''};
}

// 붙여넣은 행. 직접 더한 행처럼 모든 값을 행이 가지고, 받은 값을 고치거나 채우지 않는다.
function rawRow(x) {
  const r = newManual(x.date);
  const ref = x.ref ? refs.find(y => Grid.sameRef(y, x.ref)) || null : null;
  Object.assign(r, {raw: true, no: x.no, infra: x.infra, user: x.user, dept: x.dept, text: x.work, time: x.time,
    ref, gubun: x.gubun, sub: x.sub, unsure: !!(ref && x.unsure), status: x.status, note: x.note});
  r.edited.text = true;
  r.edited.time = !!String(x.time).trim(); // 빈 시간은 시간 데이터로 채울 수 있다
  return r;
}

// 기준표의 같은 항목인지는 구분과 세부내용으로만 본다. 작업내용은 고칠 수 있는 글이라 판정에 쓰지 않는다.
// 구분이 비어 있으면 그 세부내용이 한 구분에만 있을 때 찾는다. 작업내용이 같은 줄이 있으면 그 줄을 고른다.
function namedRef(gubun, detail, text) {
  const d = squashName(detail), g = squashName(gubun);
  if (!d) return null;
  const list = refs.filter(x => squashName(x.detail) === d && (!g || squashName(x.gubun) === g));
  if (!g && new Set(list.map(x => x.gubun)).size > 1) return null;
  return list.find(x => squashName(x.template) === squashName(text)) || list[0] || null;
}

// 기준표를 다시 읽어 작업내용이 바뀌어도 행의 항목이 이어지게 한다.
function relink(r) {
  const same = r.ref && refs.find(x => Grid.sameRef(x, r.ref));
  if (same) r.ref = same;
  else if (r.ref) r.ref = namedRef(r.ref.gubun, r.ref.detail, r.text);
  else if (r.raw) r.ref = namedRef(r.gubun, r.sub, r.text);
}

// 같은 번호·같은 차례의 옛 행에서 사용자가 고친 값만 이어받는다. 나머지는 새로 받은 값을 쓴다.
function mergeRow(r, o) {
  if (!o) return r;
  const oe = o.edited;
  for (const f of ['date', 'infra', 'user', 'dept']) if (oe[f]) { r[f] = o[f]; r.edited[f] = true; }
  // 직접 정한 값의 표시는 옛 행을 따른다. 확인한 값에 다시 표시가 붙지 않게 한다
  if (oe.infra) { r.infra = Pure.canonInfra(r.infra); r.infraWhy = o.infraWhy || ''; }
  r.moved = !!o.moved;
  const mine = o.ref ? refs.find(x => Grid.sameRef(x, o.ref)) || namedRef(o.ref.gubun, o.ref.detail, o.text) : null;
  if (oe.ref && (o.ref ? mine : o.gubun === null || refs.some(x => x.gubun === o.gubun))) {
    r.edited.ref = true;
    r.unsure = false;
    if (!(mine && Grid.sameRef(mine, r.ref))) {
      r.ref = mine;
      r.gubun = o.gubun;
      r.needSlots = !!mine; // 글을 새 양식으로 다시 채워야 한다(고친 글이 있으면 그대로 둔다)
      r.needTime = !!mine && !oe.time; // 시간도 그 기준표 행의 것으로
    }
  } else if (o.ok && o.ref && r.ref && Grid.sameRef(o.ref, r.ref)) {
    r.unsure = false;
    r.ok = true;
  }
  if (oe.text) {
    r.text = o.text;
    r.auto = o.auto || [];
    r.inf = o.inf || null;
    r.edited.text = true;
    r.needSlots = false;
    respellSlot(r);
  } else if (r.edited.infra) Grid.applyInfra(r); // 고른 인프라 값을 새로 만든 글에도 넣는다
  if (oe.time) { // 사용자가 넣은 시간은 어떤 경우에도 그대로 둔다
    r.time = o.time;
    r.timeFrom = '';
    r.edited.time = true;
  }
  r.undo = o.undo || null;
  return r;
}

// 초안의 행 기록을 옛 행처럼 읽는다. 기록에 있는 칸이 사용자가 고친 칸이다.
function recToOld(rec) {
  const o = {key: String(rec.key), edited: {}, ref: null, gubun: null, text: '', auto: []};
  for (const f of ['date', 'infra', 'user', 'dept']) if (f in rec) { o[f] = String(rec[f]); o.edited[f] = true; }
  if (o.edited.infra) { o.infra = Pure.canonInfra(o.infra); o.infraWhy = whyOf(rec.infraWhy); } // 예전 판에 저장한 값
  if ('time' in rec) { o.time = String(rec.time); o.edited.time = true; }
  if ('text' in rec) {
    o.inf = Array.isArray(rec.inf) && rec.inf.length === 2 && rec.inf.every(Number.isInteger) ? rec.inf : null;
    o.text = String(rec.text);
    o.auto = (Array.isArray(rec.auto) ? rec.auto : []).filter(a => Array.isArray(a) && Number.isInteger(a[0]) && Number.isInteger(a[1]));
    o.edited.text = true;
  }
  if ('ref' in rec) { o.ref = rec.ref || null; o.gubun = typeof rec.gubun === 'string' ? rec.gubun : null; o.edited.ref = true; }
  o.moved = rec.moved === true;
  if (rec.ok) { o.ok = true; if (!o.edited.ref) o.ref = rec.ok; }
  return o;
}

// 고친 칸만 초안에 담는다. 나머지는 목록 파일과 기준표에서 다시 만들 수 있다.
function rowRec(r) {
  const rec = {key: r.key};
  for (const f of ['date', 'infra', 'user', 'dept']) if (r.edited[f]) rec[f] = r[f];
  if (r.edited.infra && r.infraWhy) rec.infraWhy = r.infraWhy; // 끌어 판단한 애매한 값은 확인 전까지 표시가 남는다
  if (r.edited.text) { rec.text = r.text; rec.auto = r.auto; rec.inf = r.inf; }
  if (r.edited.ref) { rec.ref = r.ref; rec.gubun = r.gubun; }
  if (r.edited.time) rec.time = r.time;
  if (r.ok && r.ref) rec.ok = r.ref;
  if (r.moved) rec.moved = true;
  return Object.keys(rec).length > 1 ? rec : null;
}

// 직접 더한 행은 모든 값과 자리(바로 위 행과 그 위 행들)를 담는다.
function manualRec(r, i) {
  return {key: r.key, manual: true, ...Pure.anchorOf(rows.map(x => x.key), i), date: r.date, no: r.no, infra: r.infra, ...(r.infraWhy ? {infraWhy: r.infraWhy} : {}), user: r.user, dept: r.dept,
    text: r.text, auto: r.auto, inf: r.inf, ref: r.ref, gubun: r.gubun, time: r.time, timeFrom: r.timeFrom, timeEdited: !!r.edited.time, ok: !!r.ok, moved: !!r.moved, ...(r.gen ? {gen: r.gen, genText: r.genText} : {}),
    ...(r.raw ? {raw: true, sub: r.sub, status: r.status, note: r.note, unsure: r.unsure} : {})};
}

// 초안에서 읽은 직접 더한 행. 모르는 모양의 값은 버린다.
function manualFromRec(rec) {
  const r = newManual(String(rec.date || ''));
  r.key = String(rec.key);
  for (const f of ['no', 'infra', 'user', 'dept', 'text']) if (typeof rec[f] === 'string') r[f] = rec[f];
  if (rec.raw !== true) { r.infra = Pure.canonInfra(r.infra); r.infraWhy = whyOf(rec.infraWhy); } // 붙여넣은 값은 그대로 둔다
  r.auto = (Array.isArray(rec.auto) ? rec.auto : []).filter(a => Array.isArray(a) && Number.isInteger(a[0]) && Number.isInteger(a[1]));
  r.inf = Array.isArray(rec.inf) && rec.inf.length === 2 && rec.inf.every(Number.isInteger) ? rec.inf : null;
  if (typeof rec.time === 'string') r.time = rec.time;
  if (['ref', 'common', 'past', 'times'].includes(rec.timeFrom)) r.timeFrom = rec.timeFrom;
  r.edited.time = rec.timeEdited === true;
  r.moved = rec.moved === true;
  if (typeof rec.gen === 'string') r.gen = rec.gen;
  if (typeof rec.genText === 'string') r.genText = rec.genText;
  r.ref = rec.ref ? refs.find(x => Grid.sameRef(x, rec.ref)) || namedRef(rec.ref.gubun, rec.ref.detail, r.text) : null;
  r.gubun = r.ref ? r.ref.gubun : typeof rec.gubun === 'string' ? rec.gubun : null;
  if (rec.raw === true) {
    r.raw = r.edited.text = true;
    for (const f of ['sub', 'status', 'note']) if (typeof rec[f] === 'string') r[f] = rec[f];
    if (typeof rec.gubun === 'string') r.gubun = rec.gubun;
    r.unsure = rec.unsure === true && !!r.ref;
    r.ok = !!rec.ok;
  }
  r.after = rec.after === null || typeof rec.after === 'string' ? rec.after : null;
  r.before = (Array.isArray(rec.before) ? rec.before : []).filter(k => typeof k === 'string');
  respellSlot(r);
  return r;
}

let buildSeq = 0, buildTimer = 0;
const schedule = () => { clearTimeout(buildTimer); buildTimer = setTimeout(() => rebuild(), 400); touchDraft(); };

// 목록과 첨부로 행을 다시 만든다. 늦게 온 답은 버린다.
// oldRows: 초안에서 읽은 옛 행 기록. manualRecs: 초안에서 읽은 직접 더한 행 기록.
async function rebuild(oldRows, manualRecs) {
  clearTimeout(buildTimer);
  const seq = ++buildSeq, msg = $('#buildMsg');
  try {
    const out = await api('rows', {text: $('#targets').value});
    if (seq !== buildSeq) return;
    await Grid.idle(); // 한글을 치는 중이면 끝날 때까지 기다린다
    if (seq !== buildSeq) return;
    const old = new Map((oldRows || rows).filter(o => !o.manual).map(o => [o.key, o]));
    const count = {}, total = {};
    for (const n of out.rows) total[keyOf(n.no)] = (total[keyOf(n.no)] || 0) + 1;
    const made = out.rows.map(n => {
      const k = keyOf(n.no);
      count[k] = (count[k] || 0) + 1;
      const key = k + '\n' + count[k];
      return mergeRow(fromServer(n, key, total[k]), old.get(key));
    });
    // 직접 더한 행은 목록이 바뀌어도 남는다. 바로 위 행이 없어졌으면 가까운 위 행 아래로 간다.
    const manuals = manualRecs ? manualRecs.map(manualFromRec) : rows.filter(r => r.manual);
    if (!manualRecs) { const keys = rows.map(r => r.key); rows.forEach((r, i) => { if (r.manual) Object.assign(r, Pure.anchorOf(keys, i)); }); }
    const byKey = new Map([...made, ...manuals].map(r => [r.key, r]));
    rows = Pure.placeManual(made.map(r => r.key), manuals).map(k => byKey.get(k));
    if (rows.some(r => r.moved)) rows = Pure.sortByDate(rows); // 날짜를 옮겨 맞춘 표는 날짜순을 지킨다
    rows.forEach(relink);
    Grid.render(rows);
    renderDays();
    $('#empty').hidden = rows.length > 0;
    $('#warnings').replaceChildren(...out.warnings.map(w => el('li', {textContent: w})));
    const miss = out.missing;
    say(msg, rows.length ? `${rows.length}건의 행을 만들었습니다.` + (miss.length
      ? ` 첨부 파일에 없는 번호 ${miss.length}건(${miss.slice(0, 6).join(', ')}${miss.length > 6 ? ' 외' : ''}). 파일을 더 첨부하면 자동으로 채웁니다.` : '')
      + (refs.length ? '' : ' 기준표를 선택하면 행을 제안합니다.') : '');
    $('#result').hidden = true;
    say($('#genMsg'), '');
    summarize();
    lockButtons();
    for (const r of rows) if (r.needSlots || r.needTime) fillSlots(r); // 열기만 한 창은 초안을 저장하지 않는다
    fillTimes();
    fillDetails(); // 첨부가 바뀌면 붙여넣은 행의 상세 내용도 바뀐다
  } catch (e) {
    if (seq === buildSeq) say(msg, e.message, true);
  }
}
$('#targets').addEventListener('input', schedule);

// 빈 시간을 채운다. 시간 데이터가 먼저고, 없으면 그 행의 기준표 행에서 새 행과 같은 순서(기준표, 과거)로 얻는다.
// 받은 시간, 사용자가 친 시간, 지운 칸은 건드리지 않는다.
const squashName = s => String(s || '').replace(/\s+/g, '').toLowerCase();
// 시간표와 맞출 때는 기호도 보지 않는다(서버의 timeKey 와 같다).
const timeName = s => String(s || '').toLowerCase().replace(/[^\p{L}\p{Nd}]/gu, '');

// 붙여넣은 행에 맞는 기준표 행. 연결된 행이 없으면 세부내용 이름이 같은 행 가운데 구분, 작업내용이 같은 것을 먼저 고른다.
function rawRef(r) {
  if (r.ref) return r.ref;
  const k = squashName(r.sub);
  if (!k) return null;
  const same = refs.filter(x => squashName(x.detail) === k);
  const gubun = same.filter(x => squashName(x.gubun) === squashName(r.gubun));
  const list = gubun.length ? gubun : new Set(same.map(x => x.gubun)).size === 1 ? same : [];
  return list.find(x => squashName(x.template) === squashName(r.text)) || list[0] || null;
}

function setTime(r, time, from) {
  if (time === r.time) return false;
  r.time = time;
  r.timeFrom = time ? from : '';
  Grid.refresh(r);
  updateDay(r.date);
  return true;
}

async function fillTimes() {
  if (later) { later.add(fillTimes); return; }
  let changed = false;
  const ask = new Map(); // 기준표 행마다 한 번만 묻는다
  for (const r of rows) {
    if (r.edited.time || r.time && !r.timeFrom) continue;
    const t = timeName(r.ref ? r.ref.detail : r.sub);
    if (t && Object.hasOwn(times, t)) { changed = setTime(r, times[t], 'times') || changed; continue; }
    // 인시던트 행은 받은 시간이 있으면 두고, 빈 칸은 기준표 행이 있을 때만 채운다
    if (!r.raw && (r.time || !r.ref)) continue;
    const ref = rawRef(r);
    if (!ref) { changed = setTime(r, '', '') || changed; continue; }
    const key = JSON.stringify([ref.gubun, ref.detail, ref.template]);
    if (!ask.has(key)) ask.set(key, {ref, list: []});
    ask.get(key).list.push(r);
  }
  for (const {ref, list} of ask.values()) {
    let out;
    try { out = await api('slots', {detail: '', template: ref.template, ref}); } catch { continue; }
    for (const r of list) {
      if (rows.includes(r) && !r.edited.time && !(r.time && !r.timeFrom)) changed = setTime(r, out.time || '', out.timeFrom || '') || changed;
    }
  }
  if (changed) { summarize(); touchDraft(); }
}

// ---------- 상세 내용 칸의 너비와 글자 크기 ----------

const prefs = {panel: 0, font: 0, lock: false, detailTop: false, detailAlpha: 0, off: []};
const FEATURES = [['learn', '항목을 바꾸면 바로 학습'], ['infra', '호스트 이름으로 인프라구분 채우기'], ['like', '회색 제안(→ 로 받기)'], ['suggest', '치는 중 입력 추천'], ['ghost', '회색 글자 완성'], ['mismatch', '항목 불일치 노란 테두리'], ['auto', '자동 행 추가'], ['review', '만들기 전 최종 점검'],
  ['k12', '1-2 분리 창 문구를 "밖에서 진하기"로'], ['k13', '1-3 PORT8080 같은 말은 호스트에서 빼고, 과거 기록을 끄면 회색 제안에서도 빼기'],
  ['k21', '2-1 → 는 칸 이동, 회색 제안은 입력 중(F2)에만 받기'], ['k22', '2-2 첫 Esc 는 제안만 닫기'], ['k23', '2-3 더한 행·목록에서 고른 값도 Ctrl+Z'],
  ['k31', '3-1 다른 행으로 가면 드래그 판단 끄기'], ['k32', '3-2 불일치 이유 표시와 [맞음]'], ['k33', '3-3 키 안내·설정 접기']];
const isOn = k => !prefs.off.includes(k);
function applyFeatures() {
  Grid.setInfraMark(isOn('infra'));
  Grid.setSuggest(isOn('suggest'));
  Grid.setUndoPick(isOn('k23'));
  Grid.setReason(isOn('k32'));
  applyFold();
  publishDetail();
  Grid.setMismatch(isOn('mismatch'));
  for (const box of document.querySelectorAll('#features input')) box.checked = isOn(box.value);
  summarize(); // 인프라 표시를 켜고 끄면 건수도 바뀐다
}
// 3-3: 키 안내는 필수만, 설정 8~10은 접어 둔다. 끄면 모두 펼친다.
let allKeys = false;
function applyFold() {
  const fold = isOn('k33');
  $('#keysShort').hidden = !fold || allKeys;
  $('#keysFull').hidden = fold && !allKeys;
  $('#keysLess').hidden = !(fold && allKeys);
  const more = $('#st-more');
  more.classList.toggle('plain', !fold);
  if (!fold) more.open = true;
  else if (more.dataset.fold !== 'on') more.open = false;
  more.dataset.fold = fold ? 'on' : '';
}
$('#keysMore').onclick = () => { allKeys = true; applyFold(); };
$('#keysLess').onclick = () => { allKeys = false; applyFold(); };
function initFeatures() {
  $('#features').append(...FEATURES.map(([key, name]) => {
    const box = el('input', {type: 'checkbox', value: key, checked: true});
    box.onchange = () => {
      prefs.off = prefs.off.filter(k => k !== key).concat(box.checked ? [] : [key]);
      applyFeatures();
      savePrefs();
      if (key === 'auto' && box.checked) scheduleAuto();
      if (key === 'review' && !box.checked) endReview();
    };
    return el('label', {className: 'inline'}, box, ' ' + name);
  }));
}
function applyPrefs() {
  const work = $('.work');
  if (prefs.panel) work.style.setProperty('--aside', prefs.panel + 'px'); else work.style.removeProperty('--aside');
  if (prefs.font) work.style.setProperty('--detail', prefs.font + 'px'); else work.style.removeProperty('--detail');
  // 설정 화면에 가 있는 동안에는 고정을 걸지 않는다
  document.body.classList.toggle('lock3', prefs.lock && !$('#mainView').hidden);
  $('#lock3').textContent = prefs.lock ? '고정 풀기' : '화면 고정';
  $('#lock3').setAttribute('aria-pressed', String(prefs.lock));
}
function applyUI(ui) {
  if (ui) Object.assign(prefs, {panel: ui.panel || 0, font: ui.font || 0, lock: !!ui.lock, detailTop: !!ui.detailTop, detailAlpha: ui.detailAlpha || 0, off: Array.isArray(ui.off) ? ui.off : []});
  applyFeatures();
  applyPrefs();
}
const savePrefs = () => api('ui', prefs).catch(() => { /* 모양만 기억한다 */ });
$('#lock3').onclick = () => { prefs.lock = !prefs.lock; applyPrefs(); savePrefs(); };
// 설정을 열고 닫을 때 고정을 맞춘다
new MutationObserver(applyPrefs).observe($('#mainView'), {attributes: true, attributeFilter: ['hidden']});
// 표가 너무 좁아지지 않게 한다.
const clampPanel = w => Math.round(Math.max(220, Math.min(w, $('.work').getBoundingClientRect().width - 320, 4000)));

(() => {
  const split = $('#split');
  split.onpointerdown = e => {
    e.preventDefault();
    split.classList.add('drag');
    split.setPointerCapture(e.pointerId);
    const move = ev => { prefs.panel = clampPanel($('.work').getBoundingClientRect().right - ev.clientX); applyPrefs(); };
    const up = () => {
      split.classList.remove('drag');
      split.removeEventListener('pointermove', move);
      split.removeEventListener('pointerup', up);
      split.removeEventListener('pointercancel', up);
      savePrefs();
    };
    split.addEventListener('pointermove', move);
    split.addEventListener('pointerup', up);
    split.addEventListener('pointercancel', up);
  };
  split.ondblclick = () => { prefs.panel = 0; applyPrefs(); savePrefs(); };
  split.onkeydown = e => {
    if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return;
    e.preventDefault();
    prefs.panel = clampPanel($('aside').getBoundingClientRect().width + (e.key === 'ArrowLeft' ? 40 : -40));
    applyPrefs();
    savePrefs();
  };
  const font = d => { prefs.font = Math.max(12, Math.min(26, (prefs.font || 15) + d)); applyPrefs(); savePrefs(); };
  $('#pdSmall').onclick = () => font(-1);
  $('#pdBig').onclick = () => font(1);
})();

$('#timeClear').onclick = async () => {
  try {
    showState(await api('times/clear', {}));
    if (rows.length) await rebuild();
  } catch (e) {
    say($('#buildMsg'), e.message, true);
  }
};

// 붙여넣은 행의 번호가 첨부한 인시던트에 있으면 그 상세 내용을 행에 단다.
let detailSeq = 0, detailTimer = 0;
async function fillDetails() {
  clearTimeout(detailTimer);
  const seq = ++detailSeq;
  const raw = rows.filter(r => r.raw);
  if (!raw.length) return;
  try {
    const {details} = await api('incident', {nos: raw.map(r => r.no).filter(n => n.trim())});
    if (seq !== detailSeq) return;
    for (const r of raw) {
      const k = keyOf(r.no);
      r.detail = r.no.trim() && Object.hasOwn(details, k) ? details[k] : '';
    }
    Grid.showDetail();
  } catch (e) {
    say($('#buildMsg'), e.message, true);
  }
}

// 고른 양식으로 글을 다시 채운다. 그 사이 사용자가 글을 쳤거나 다른 양식을 골랐으면 버린다.
async function fillSlots(r) {
  const seq = r.seq, tv = r.tv, text = r.needSlots, time = r.needTime;
  r.needSlots = r.needTime = false;
  if (!r.ref) return;
  try {
    const out = await api('slots', {detail: r.detail, template: r.ref.template, ref: refOf(r.ref)});
    if (r.seq !== seq) return;
    if (text && r.tv === tv) {
      const info = slotInfo(out);
      r.text = out.text;
      r.auto = info.auto;
      r.inf = info.inf;
      Grid.applyInfra(r);
    }
    if (time && !r.edited.time) { r.time = out.time || ''; r.timeFrom = out.timeFrom || ''; }
    Grid.refresh(r);
    updateDay(r.date);
    summarize();
  } catch (e) {
    say($('#buildMsg'), e.message, true);
  }
}

// ---------- 3 확인 ----------

// 세부내용을 고르면 글을 그 양식으로 바꾼다. 고친 글이 있었으면 [되돌리기]로 돌아올 수 있다.
async function choose(r, ref, byUser) {
  const seq = ++r.seq, tv = r.tv;
  if (byUser && ref && r.detail && (!r.ref || r.ref.gubun !== ref.gubun || r.ref.detail !== ref.detail)) learn(r, ref); // 목록에서 직접 바꾼 항목만 배운다
  r.edited.ref = true;
  r.unsure = r.ok = false;
  if (!ref) {
    r.ref = null;
    if (r.raw) r.gubun = r.sub = '';
    Grid.refresh(r);
    summarize();
    touchDraft();
    return;
  }
  choosing++;
  lockButtons();
  try {
    const out = await api('slots', {detail: r.detail, template: ref.template, ref: refOf(ref)});
    if (seq !== r.seq) return; // 그 사이 또 골랐다
    r.ref = ref;
    r.gubun = ref.gubun;
    if (r.raw) r.sub = ref.detail;
    if (r.tv === tv) { // 그 사이 친 글이 없을 때만 글을 바꾼다
      const info = slotInfo(out);
      r.undo = r.edited.text ? {text: r.text, auto: r.auto, inf: r.inf} : null;
      r.text = out.text;
      r.auto = info.auto;
      r.inf = info.inf;
      r.edited.text = false;
      Grid.applyInfra(r); // 고른 인프라 값은 새 글에도 넣는다
    }
    if (!r.edited.time || !r.time) { r.edited.time = false; r.time = out.time || ''; r.timeFrom = out.timeFrom || ''; } // 사용자가 넣은 시간은 그대로 두고 빈 칸은 채운다
  } catch (e) {
    if (seq !== r.seq) return;
    say($('#genMsg'), e.message, true);
  } finally {
    choosing--;
    lockButtons();
  }
  Grid.refresh(r); // 실패했으면 고르기 전 값으로 되돌아간다
  updateDay(r.date);
  summarize();
  touchDraft();
}

const loadUses = () => api('uses').then(o => Grid.setUses(o.uses)).catch(() => { /* 목록 순서에만 쓴다 */ });
const refOf = x => ({gubun: x.gubun, detail: x.detail, template: x.template});

// 묶음을 고르면 구분과 세부내용만 바꾼다. 작업내용, 처리시간 같은 나머지 값은 지금 그대로 둔다.
function applyBundle(r, ref) {
  r.seq++; // 늦게 오는 항목 채우기가 글을 바꾸지 않게 한다
  r.ref = ref;
  r.gubun = ref.gubun;
  if (r.raw) r.sub = ref.detail;
  r.edited.ref = r.edited.text = true; // 다시 만들어도 지금 값을 지킨다
  r.edited.time = !!r.time; // 시간은 있으면 두고, 빈 칸이면 아래에서 채운다
  r.unsure = r.ok = r.needSlots = r.needTime = false;
  r.undo = null;
  Grid.refresh(r);
  updateDay(r.date);
  summarize();
  touchDraft();
  fillTimes();
}

// ---------- 날짜별 처리시간 합계 (보여 주기만 한다. 시간을 바꾸지 않는다) ----------

let target = 450;   // 하루 목표(분). 설정의 값이다
const dayEls = new Map();

function dayChip(d) {
  const c = dayEls.get(d.date) || el('span', {className: 'dchip'});
  put(c, Pure.dayText(d, target));
  c.classList.toggle('short', d.sum < target);
  dayEls.set(d.date, c);
  return c;
}

// 표 전체를 다시 그렸을 때만 모든 날짜를 다시 만든다.
function renderDays() {
  dayEls.clear();
  $('#days').replaceChildren(...Pure.dayTotals(rows).map(dayChip));
}

// 한 줄을 고치면 그 날짜의 글만 바꾼다. 날짜가 새로 생기거나 없어지면 순서 때문에 다시 그린다.
function updateDay(date) {
  if (later) { later.add(renderDays); return; }
  if (!Pure.validDate(date)) return;
  const d = Pure.dayOf(rows, date), has = dayEls.has(date);
  if (!d.count === has) { renderDays(); return; }
  if (d.count) dayChip(d);
}

// 설정의 하루 목표를 읽는다. 읽지 못하면 지금 값을 쓴다.
async function loadTarget() {
  try {
    applyConfig(await Settings.fetchConfig());
  } catch { /* 합계는 보여 주기만 한다 */ }
}
// 설정 화면에서 돌아오면 목표가 바뀌었을 수 있다.
new MutationObserver(() => { if (!$('#settingsView').hidden) return; loadTarget(); }).observe($('#settingsView'), {attributes: true, attributeFilter: ['hidden']});

// ---------- 하루 목표 맞추기 ----------

let balPlan = null, balDone = null;
const shortDate = d => d.slice(5);
function closeBalance() { balPlan = null; $('#balBox').hidden = true; }

$('#balance').onclick = () => {
  const plan = Pure.balance(rows, target);
  const lack = plan.short.map(s => `${shortDate(s.date)} ${s.min}분`).join(', ');
  if (!plan.moves.length) {
    closeBalance();
    say($('#balMsg'), lack ? `옮길 수 있는 행이 없습니다. 모자람: ${lack}` : `모자란 날이 없습니다(하루 ${target}분).`);
    return;
  }
  say($('#balMsg'), '');
  balPlan = {...plan, rows: plan.moves.map(m => ({m, time: m.row.time}))};
  const days = [...new Set(plan.moves.flatMap(m => [m.from, m.to]))].sort();
  put($('#balTitle'), `${plan.moves.length}건을 옮깁니다. ` + days.map(d => `${shortDate(d)} → ${plan.sum.get(d)}분`).join(', ') + (lack ? ` · 그래도 모자람: ${lack}` : ''));
  $('#balList').replaceChildren(...plan.moves.map(m => el('li', {textContent:
    `${rows.indexOf(m.row) + 1}번째 행 ${m.row.no || '(번호 없음)'} ${m.min}분: ${shortDate(m.from)} → ${shortDate(m.to)} · ${oneLine(m.row.text).slice(0, 40)}`})));
  $('#balBox').hidden = false;
};
$('#balCancel').onclick = closeBalance;

// 날짜를 바꾸고 order(rows 를 받아 새 순서를 준다)대로 다시 그린다.
function moveDates(list, order) {
  for (const {row, date, edited, moved} of list) {
    row.date = date;
    if (edited) row.edited.date = true; else delete row.edited.date;
    row.moved = moved;
  }
  rows = order(rows);
  Grid.render(rows);
  renderDays();
  summarize();
  $('#result').hidden = true;
  touchDraft();
}
$('#balApply').onclick = () => {
  if (!balPlan) return;
  // 미리보기 뒤에 표를 고쳤으면 다시 계산한다
  if (balPlan.rows.some(({m, time}) => !rows.includes(m.row) || m.row.date !== m.from || m.row.time !== time)) { $('#balance').click(); return; }
  const moves = balPlan.moves;
  balDone = {moves: moves.map(m => ({row: m.row, date: m.from, to: m.to, edited: !!m.row.edited.date, moved: !!m.row.moved})), order: rows.slice()};
  moveDates(moves.map(m => ({row: m.row, date: m.to, edited: true, moved: true})), Pure.sortByDate);
  closeBalance();
  $('#balUndo').hidden = false;
  say($('#balMsg'), `${moves.length}건의 날짜를 바꿨습니다.`);
};
$('#balUndo').onclick = () => {
  if (!balDone) return;
  // 그 뒤에 날짜를 직접 바꾼 행과 지운 행은 두고 되돌린다
  const back = balDone.moves.filter(x => rows.includes(x.row) && x.row.date === x.to);
  const order = balDone.order;
  // 적용 전의 순서로. 그 뒤에 더한 행은 끝에 둔다
  moveDates(back, now => [...order.filter(r => now.includes(r)), ...now.filter(r => !order.includes(r))]);
  balDone = null;
  $('#balUndo').hidden = true;
  closeBalance();
  say($('#balMsg'), `${back.length}건의 날짜를 되돌렸습니다.`);
};

// ---------- 자동 추가 행 ----------
// 설정의 "아래 행 자동 추가"와 "반복 추가"를 표에 적용한다. 한 번 더한 것은 done 에 남겨 지워도 다시 더하지 않는다.
let autoRules = {follow: [], repeat: []}, autoDone = new Set(), autoTimer = 0;
const cellsOf = line => line.split('\t').map(v => v.trim());
function setAutoRules(follow, repeat) {
  autoRules = {
    follow: (follow || []).map(line => { const [g, d, g2, d2, work = ''] = cellsOf(line); return {line, key: Grid.tight(g + d), gubun: g2, detail: d2, work}; }),
    repeat: (repeat || []).map(line => {
      const [cycle, gubun, detail, work = ''] = cellsOf(line), m = /^매월\s*(\d*)\s*일?$/.exec(cycle);
      return {line, daily: cycle === '매일', monthly: !!m, day: m && m[1] ? +m[1] : 0, gubun, detail, work};
    }),
  };
  pruneAuto(new Set([...(follow || []), ...(repeat || [])]));
  scheduleAuto();
}

// 지우거나 바꾼 규칙이 더한 행은, 손대지 않았으면 걷어낸다. 그 규칙의 기록도 지워 다시 등록하면 새로 더한다.
function pruneAuto(lines) {
  const alive = key => {
    const kind = key.slice(0, 2);
    if (kind === 'f|') return [...lines].some(l => key.endsWith('|' + l));
    return [...lines].some(l => key.startsWith(kind + l + '|'));
  };
  for (const key of autoDone) if (!alive(key)) autoDone.delete(key);
  dropAuto(rows.filter(r => r.gen && !alive(r.gen) && untouched(r)));
}

const untouched = r => !r.ok && !['time', 'date', 'infra', 'user', 'dept'].some(f => r.edited[f]) && r.genText !== undefined && r.text === r.genText;

function dropAuto(stale) {
  if (!stale.length) return;
  takeOut(stale);
  $('#empty').hidden = rows.length > 0;
  renderDays();
  summarize();
  lockButtons();
  touchDraft();
}

// 온프레미스 표기가 바뀌면 열린 행도 새 표기로 바꾼다. 붙여넣은 행은 그대로 둔다.
function respell() {
  let any = false;
  for (const r of rows) {
    const v = r.raw ? r.infra : Pure.canonInfra(r.infra);
    if (v === r.infra) continue;
    r.infra = v;
    Grid.applyInfra(r);
    Grid.refresh(r);
    any = true;
  }
  if (any) { summarize(); touchDraft(); }
}

// 설정을 저장하면 표에 바로 반영한다.
function applyConfig(c) {
  loadUses(); // 설정 파일을 가져오면 횟수도 바뀔 수 있다
  if (!c) return;
  if (Number.isInteger(c.target) && c.target > 0 && c.target !== target) { target = c.target; renderDays(); }
  if (c.infraOnpremName && Pure.setOnprem(c.infraOnpremName)) respell();
  Grid.setInfra([...(c.infra || []), ...(c.infraRules || []).map(line => line.split('\t')[1] || '')]);
  Grid.setBundles(c.bundles);
  Grid.setSkills(c.skills);
  setAutoRules(c.follow, c.repeat);
}

function scheduleAuto() {
  if (!isOn('auto')) return;
  if (!autoRules.follow.length && !autoRules.repeat.length) return;
  clearTimeout(autoTimer);
  autoTimer = setTimeout(runAuto, 300);
}
const itemKey = r => r.ref ? Grid.tight(r.ref.gubun + r.ref.detail) : r.raw && r.sub ? Grid.tight((r.gubun || '') + r.sub) : '';

function makeAuto(ref, work, date, from, key) {
  const r = newManual(date);
  Object.assign(r, {ref, gubun: ref.gubun, text: work || ref.template, gen: key});
  if (from) for (const f of ['infra', 'infraWhy', 'user', 'dept', 'no']) r[f] = from[f];
  r.edited.ref = r.edited.text = true;
  r.genText = r.text;
  return r;
}

// 기준이 된 행을 지웠거나 그 행의 묶음(항목)을 지우거나 바꿨으면, 따라 더한 행도 걷어낸다. 고친 행은 남긴다.
function dropOrphans() {
  const sources = new Map(rows.filter(r => !r.gen).map(r => [r.key, r]));
  const orphan = id => {
    const rule = id.startsWith('f|') && autoRules.follow.find(x => id.endsWith('|' + x.line));
    if (!rule) return false;
    const src = sources.get(id.slice(2, -rule.line.length - 1));
    if (!src) return true;
    const key = itemKey(src);
    return key !== rule.key && (!!key || !!src.edited.ref); // 아직 채우는 중인 행은 그대로 둔다
  };
  const gone = rows.filter(r => r.gen && orphan(r.gen) && untouched(r));
  const kept = new Set(rows.filter(r => r.gen && !gone.includes(r)).map(r => r.gen));
  for (const id of autoDone) if (!kept.has(id) && orphan(id)) autoDone.delete(id); // 다시 고르면 새로 더한다
  dropAuto(gone);
}

async function runAuto() {
  await Grid.idle(); // 한글 조합 중에는 표를 바꾸지 않는다
  dropOrphans();
  const added = [];
  const add = (r, at) => { rows.splice(at, 0, r); added.push(r); };
  for (const src of rows.filter(r => !r.gen)) {
    const key = itemKey(src);
    if (!key) continue;
    for (const rule of autoRules.follow.filter(x => x.key === key)) {
      const id = `f|${src.key}|${rule.line}`, ref = namedRef(rule.gubun, rule.detail, rule.work);
      if (autoDone.has(id) || !ref || rows.length >= MAX_ROWS) continue;
      autoDone.add(id);
      let at = rows.indexOf(src) + 1;
      while (at < rows.length && rows[at].gen && rows[at].gen.startsWith(`f|${src.key}|`)) at++;
      add(makeAuto(ref, rule.work, src.date, src, id), at);
    }
  }
  const dates = [...new Set(rows.filter(r => !r.gen && Pure.validDate(r.date)).map(r => r.date))].sort();
  for (const rule of autoRules.repeat) {
    const ref = namedRef(rule.gubun, rule.detail, rule.work);
    if (!ref || !(rule.daily || rule.monthly)) continue;
    const spans = rule.daily ? dates : [...new Set(dates.map(d => d.slice(0, 7)))];
    for (const span of spans) {
      const id = `${rule.daily ? 'd' : 'm'}|${rule.line}|${span}`;
      if (autoDone.has(id) || rows.length >= MAX_ROWS) continue;
      autoDone.add(id);
      let date = span;
      if (rule.monthly) {
        const [y, m] = span.split('-').map(Number), last = new Date(y, m, 0).getDate();
        date = rule.day ? `${span}-${String(Math.min(rule.day, last)).padStart(2, '0')}` : dates.find(d => d.startsWith(span));
      }
      const same = r => r.date.startsWith(span) && itemKey(r) === Grid.tight(ref.gubun + ref.detail) && (!rule.work || squashName(r.text) === squashName(rule.work));
      if (rows.some(same)) continue; // 이미 적은 것이 있다
      const from = rows.find(r => r.date === date) || rows.find(r => r.date.startsWith(span.slice(0, 7)));
      let at = rows.length;
      for (let i = rows.length - 1; i >= 0; i--) if (rows[i].date === date) { at = i + 1; break; }
      const r = makeAuto(ref, rule.work, date, null, id);
      if (from) { r.user = from.user; r.dept = from.dept; }
      add(r, at);
    }
  }
  if (!added.length) return;
  Grid.insertedMany(added);
  $('#empty').hidden = true;
  renderDays();
  summarize();
  lockButtons();
  touchDraft();
  fillTimes();
}

// ---------- 직접 더한 행 ----------

// after 행 바로 아래에 날짜를 같게 하여 더한다. after 가 없으면 맨 끝에 더한다.
function addManual(after) {
  const at = after ? rows.indexOf(after) : rows.length - 1;
  const last = rows[at];
  const r = newManual(last ? last.date : new Date().toLocaleDateString('sv'));
  rows.splice(at + 1, 0, r);
  $('#empty').hidden = true;
  Grid.inserted(r);
  Grid.activate(r);
  r.ui.i.focus();
  r.ui.tr.scrollIntoView({block: 'nearest'});
  undoAdd([r], last, 'i');
  updateDay(r.date);
  summarize();
  lockButtons();
  touchDraft();
}

$('#addManual').onclick = () => addManual(Grid.current());

// ---------- Ctrl + 행 추가, Ctrl - 행 삭제 (엑셀처럼) ----------
const focusCell = (r, c) => {
  const box = r && r.ui && (r.ui[c] || r.ui.i);
  if (box) { Grid.activate(r); box.focus(); } else $('#addManual').focus();
};
function takeOut(list) {
  const gone = new Set(list), rest = rows.filter(r => !gone.has(r));
  rows.length = 0;
  for (const r of rest) rows.push(r);
  Grid.removed(list);
}
// 2-3: 더한 행은 Ctrl+Z 로 없애고 Ctrl+Y 로 다시 넣는다.
function undoAdd(added, back, col) {
  if (!isOn('k23')) return;
  const at = rows.indexOf(added[0]);
  Grid.pushUndo(() => {
    takeOut(added);
    focusCell(rows.includes(back) ? back : rows[Math.min(at, rows.length - 1)], col);
    afterRows();
  }, () => {
    rows.splice(at, 0, ...added);
    Grid.insertedMany(added);
    focusCell(added[0], col);
    afterRows();
  });
}
// 고른 행 위에 고른 만큼 빈 행을 넣는다.
function insertAbove(col) {
  if (Grid.wholeColumn()) { say($('#genMsg'), NO_COLUMN); return; }
  const list = Grid.selectedRows().filter(r => rows.includes(r)), cur = list[0];
  if (!cur) { addManual(); return; }
  const n = Math.min(list.length, MAX_ROWS - rows.length);
  if (n < 1) { say($('#genMsg'), `표는 ${MAX_ROWS}행까지입니다.`); return; }
  const added = Array.from({length: n}, () => newManual(cur.date));
  rows.splice(rows.indexOf(cur), 0, ...added);
  Grid.insertedMany(added);
  focusCell(added[0], col);
  if (n > 1) Grid.selectRows(added);
  undoAdd(added, cur, col);
  afterRows();
}
const NO_COLUMN = '열은 더하거나 지울 수 없습니다. 행은 Shift+Space 로 고른 뒤 Ctrl +, Ctrl - 를 누르세요.';
function afterRows() {
  $('#empty').hidden = rows.length > 0;
  renderDays();
  summarize();
  lockButtons();
  touchDraft();
}
// 인시던트 행을 지우면 2번 목록의 그 줄도 뺀다. 같은 번호의 열쇠(번호+몇 번째)와 줄 번호를 다시 매긴다.
function dropLines(gone) {
  const area = $('#targets'), text = area.value;
  const before = rows.map(r => ({r, key: r.key, line: r.line, gen: r.gen, dupCount: r.dupCount, dupList: r.dupList})), done = [...autoDone];
  const cut = new Set(gone.map(r => r.line).filter(Boolean));
  area.value = text.split('\n').filter((_, i) => !cut.has(i + 1)).join('\n');
  const rest = rows.filter(r => !r.manual).sort((a, b) => a.line - b.line), seen = {}, total = {}, renamed = [];
  for (const r of rest) total[keyOf(r.no)] = (total[keyOf(r.no)] || 0) + 1;
  for (const r of rest) {
    const k = keyOf(r.no), key = k + '\n' + (seen[k] = (seen[k] || 0) + 1);
    if (key !== r.key) { renamed.push([r.key, key]); r.key = key; }
    r.line -= [...cut].filter(n => n < r.line).length;
    r.dupCount = total[k];
    r.dupList = total[k] > 1;
  }
  const move = id => renamed.reduce((v, [from, to]) => v.split('|' + from + '|').join('|' + to + '|'), id);
  if (renamed.length) {
    for (const r of rows) if (r.gen) r.gen = move(r.gen);
    autoDone = new Set([...autoDone].map(move));
  }
  return () => {
    area.value = text;
    for (const {r, ...v} of before) Object.assign(r, v);
    autoDone = new Set(done);
  };
}
function deleteRows(col) {
  if (Grid.wholeColumn()) { say($('#genMsg'), NO_COLUMN); return; }
  removeRows(Grid.selectedRows(), col);
}
const removeManual = r => removeRows([r], 't');
function removeRows(want, col) {
  const pos = new Map(rows.map((r, i) => [r, i])), list = want.filter(r => pos.has(r));
  if (!list.length) return;
  const incidents = list.filter(r => !r.manual && r.line);
  const saved = list.map(r => ({r, at: pos.get(r)})).sort((a, b) => a.at - b.at);
  let undoLines = null;
  const remove = () => {
    takeOut(list);
    undoLines = incidents.length ? dropLines(incidents) : null;
    if (undoLines) for (const r of rows) Grid.refresh(r);
    focusCell(rows[Math.min(saved[0].at, rows.length - 1)], col);
    afterRows();
  };
  const restore = () => {
    for (const {r, at} of saved) rows.splice(Math.min(at, rows.length), 0, r);
    if (undoLines) undoLines();
    Grid.insertedMany(list);
    if (undoLines) for (const r of rows) Grid.refresh(r);
    focusCell(saved[0].r, col);
    if (list.length > 1) Grid.selectRows(saved.map(x => x.r));
    afterRows();
  };
  remove();
  Grid.pushUndo(restore, remove);
  say($('#genMsg'), incidents.length ? `${list.length}행을 지웠습니다. 2번 목록의 그 줄도 뺐습니다. Ctrl+Z 로 되살립니다.` : `${list.length}행을 지웠습니다. Ctrl+Z 로 되살립니다.`);
}
$('#b').addEventListener('keydown', e => {
  if (!e.ctrlKey || e.altKey || e.metaKey) return;
  const plus = e.code === 'NumpadAdd' || e.code === 'Equal', minus = e.code === 'NumpadSubtract' || e.code === 'Minus';
  if (!plus && !minus) return;
  e.preventDefault(); // 화면 확대·축소 대신 행을 다룬다
  e.stopPropagation();
  if (e.repeat || e.isComposing) return;
  const col = (e.target.dataset && e.target.dataset.c) || 'i';
  if (plus) insertAbove(col); else deleteRows(col);
}, true);
$('#addManual').addEventListener('keydown', e => { // 행을 모두 지운 뒤의 되돌리기
  if (e.ctrlKey && e.code === 'KeyZ' && !rows.length && Grid.undo()) e.preventDefault();
});

// ---------- /명령, 지난번처럼 채우기, 드래그 판단 ----------
function setItem(r, ref) {
  r.ref = ref;
  r.gubun = ref.gubun;
  if (r.raw) r.sub = ref.detail;
  r.edited.ref = true;
  r.unsure = r.ok = r.needSlots = r.needTime = false;
}
function setWork(r, text, auto, inf) {
  r.text = text;
  r.auto = auto || [];
  r.inf = inf || null;
  r.tv++;
  r.seq++;
  r.edited.text = true;
  r.undo = null;
}
function filled(r) {
  Grid.refresh(r);
  updateDay(r.date);
  summarize();
  touchDraft();
}

// /이름: 항목과 작업내용을 넣고, 상세 내용이 있으면 호스트 같은 빈자리도 채운다. Ctrl+Z 로 되돌린다.
function applySkill(r, k) {
  const ref = k.ref;
  if (r.text.startsWith('/')) r.text = r.before || ''; // Ctrl+Z 는 /를 치기 전 글로
  Grid.undoable([r], () => {
    if (ref) setItem(r, k.ref);
    setWork(r, k.work);
    Grid.applyInfra(r);
    return true;
  });
  filled(r);
  fillTimes();
  if (!ref || !r.detail) return;
  const tv = r.tv;
  api('slots', {detail: r.detail, template: k.work, ref: refOf(k.ref)}).then(out => {
    if (r.tv !== tv) return; // 그 사이 고쳤으면 두고 본다
    const info = slotInfo(out);
    Object.assign(r, {text: out.text, auto: info.auto, inf: info.inf});
    Grid.applyInfra(r);
    filled(r);
  }).catch(() => { /* 빈자리는 손으로 채운다 */ });
}

// 작업내용에 비슷한 지난 것을 회색으로 보이고 → 키로 항목·작업내용·인프라를 한 번에 넣는다.
function initLike() {
  const box = Object.assign(document.createElement('div'), {className: 'like', hidden: true});
  document.body.append(box);
  let now = null, seq = 0, timer = 0;
  const hide = () => { seq++; clearTimeout(timer); box.hidden = true; now = null; };
  const rowOf = t => t.dataset && t.dataset.c === 't' && t.closest('tr') && t.closest('tr')._r;
  const unfilled = v => !v.trim() || /OO|ㅇㅇ|○○/.test(v);
  function ask(t) {
    hide();
    const r = rowOf(t);
    if (!r || !isOn('like')) return;
    const typed = t.dataset.mode === 'enter' ? t.value : '';
    if (t.value.trim().startsWith('/') || !unfilled(t.value) && !typed) return;
    const my = seq;
    timer = setTimeout(() => {
      const table = rows.filter(x => x !== r && x.ref && x.text && !unfilled(x.text)).slice(-500)
        .map(x => ({gubun: x.ref.gubun, detail: x.ref.detail, work: x.text, infra: x.infra === 'OO' || Grid.marked(x) ? '' : x.infra, minutes: parseInt(x.time, 10) || 0}));
      api('like', {detail: r.detail || '', typed, gubun: r.ref ? r.ref.gubun : r.gubun || '', sub: r.ref ? r.ref.detail : r.sub || '', table}).then(out => {
        const like = out && out.like;
        if (my !== seq || !like || document.activeElement !== t || like.work === t.value) return;
        now = {r, t, like};
        box.textContent = `${isOn('k21') && !t.dataset.mode ? 'F2 다음 ' : ''}→ 키로 받기: ${like.gubun} · ${like.detail} | ${like.work}` +
          (like.infra && like.infra !== 'OO' ? ` · 인프라 ${like.infra}` : '') + (like.minutes ? ` · ${like.minutes}분` : '');
        box.hidden = false;
        const rc = t.getBoundingClientRect();
        box.style.left = Math.max(4, Math.min(rc.left, innerWidth - box.offsetWidth - 8)) + 'px';
        box.style.top = Math.max(2, rc.top - box.offsetHeight - 2) + 'px'; // 아래는 추천 목록이 쓴다
      }).catch(() => { /* 제안은 없어도 된다 */ });
    }, 200);
  }
  function accept({r, t, like}) {
    const ref = namedRef(like.gubun, like.detail, like.work);
    hide();
    Grid.undoable([r], () => {
      if (ref) setItem(r, ref);
      setWork(r, like.work);
      if (like.infra && like.infra !== 'OO') { r.infra = like.infra; r.edited.infra = true; r.infraWhy = ''; r.infraAuto = false; }
      if (!String(r.time).trim() && like.minutes > 0) { r.time = String(like.minutes); r.timeFrom = 'past'; }
      Grid.applyInfra(r);
      return true;
    });
    Grid.ready(t);
    filled(r);
    fillTimes();
  }
  const b = $('#b');
  b.addEventListener('keydown', e => {
    if (!now || e.target !== now.t || e.isComposing) return;
    if (e.key === 'Escape') {
      if (isOn('k22') && !box.hidden) { e.preventDefault(); e.stopImmediatePropagation(); } // 첫 Esc 는 제안만 닫는다
      hide();
      return;
    }
    if (e.key !== 'ArrowRight' || e.ctrlKey || e.altKey || e.shiftKey || e.metaKey || Complete.shown) return;
    const t = e.target;
    if (isOn('k21') && !t.dataset.mode) return; // 선택 상태의 → 는 칸 이동
    if (t.dataset.mode && !(t.selectionStart === t.value.length && t.selectionEnd === t.value.length)) return;
    e.preventDefault();
    e.stopImmediatePropagation();
    accept(now);
  }, true);
  b.addEventListener('focusin', e => { const r = rowOf(e.target); if (r && !r.text.startsWith('/')) r.before = r.text; ask(e.target); });
  b.addEventListener('input', e => { if (rowOf(e.target) && !e.isComposing) ask(e.target); });
  b.addEventListener('focusout', hide);
  document.addEventListener('scroll', hide, true);
  addEventListener('resize', hide);
}

// 드래그 판단: 0 끔, 1 통합, 2 호스트(초록), 3 대수(주황), 4 작업(파랑). 모드마다 끈 자리가 행에 남는다.
const DRAG = ['', 'all', 'host', 'count', 'item'];
let dragMode = '';
let dragRow = null; // 드래그 판단을 켠 행
function paintModes() {
  for (const m of DRAG.slice(1)) document.body.classList.toggle('drag-' + m, m === dragMode);
  for (const b of document.querySelectorAll('#pdModes button')) b.setAttribute('aria-pressed', String(b.dataset.m === dragMode));
}
function paintMarks() {
  const r = Grid.current();
  Pure.paintMarks($('#pd'), r && r.marks);
}
function setDragMode(mode) {
  dragMode = mode;
  dragRow = Grid.current();
  paintModes();
  publishDetail();
}
function chooseMode(mode) {
  const r = Grid.current();
  if (!mode && r && r.marks) r.marks = null; // [끔]은 이 행의 표시도 지운다
  setDragMode(mode);
  paintMarks();
}
const digitOf = e => e.ctrlKey || e.altKey || e.metaKey ? '' : (/^(?:Digit|Numpad)([0-4])$/.exec(e.code) || [])[1] || '';
async function judge(sel) {
  const r = Grid.current(), mode = dragMode;
  if (!mode || !r || !rows.includes(r) || !sel.text.trim()) return;
  r.marks = {...r.marks, [mode]: [sel.start, sel.start + sel.text.length, sel.text]};
  paintMarks();
  publishDetail();
  const tv = r.tv, m = r.marks;
  let out;
  try {
    out = await api('judge', {mode, selection: sel.text, detail: r.detail || '', work: r.text,
      host: m.host ? m.host[2] : '', count: m.count ? Pure.countNames(m.count[2]) : 0});
  } catch (e) { say($('#genMsg'), e.message, true); return; }
  if (r.tv !== tv || !rows.includes(r)) return;
  const ref = out.ref && (refs.find(x => Grid.sameRef(x, out.ref)) || namedRef(out.ref.gubun, out.ref.detail, out.work));
  if (!ref && out.work === r.text) { say($('#genMsg'), '고른 글에서 바꿀 것을 찾지 못했습니다'); return; }
  Grid.undoable([r], () => {
    if (ref) setItem(r, ref);
    if (out.work !== r.text) setWork(r, out.work);
    // 드래그로 정한 값은 남긴다. 애매한 값은 빈 칸·OO·아직 확인하지 않은 칸에만 넣는다
    const why = isOn('infra') && !r.raw ? whyOf(out.infraWhy) : '';
    const may = out.infraWhy ? why && (r.infraWhy || ['', 'OO'].includes(r.infra.trim())) : !r.edited.infra || r.infraAuto || r.infraWhy;
    if (out.infra && may) { r.infra = out.infra; r.infraWhy = why; r.edited.infra = r.infraAuto = true; }
    Grid.applyInfra(r);
    return true;
  });
  say($('#genMsg'), '');
  filled(r);
  fillTimes();
}
for (const b of document.querySelectorAll('#pdModes button')) b.onclick = () => chooseMode(b.dataset.m);
$('.work > aside').addEventListener('keydown', e => {
  const d = digitOf(e);
  if (d) { e.preventDefault(); chooseMode(DRAG[+d]); return; }
  if (e.ctrlKey && (e.code === 'KeyZ' && Grid.undo() || e.code === 'KeyY' && Grid.redo())) e.preventDefault();
});
$('#pd').addEventListener('mouseup', () => {
  const sel = Pure.selectedIn($('#pd'));
  if (sel && teaching) { getSelection().removeAllRanges(); teachAdd(sel.text); return; }
  if (!sel || !dragMode) return;
  getSelection().removeAllRanges(); // 남긴 색 표시가 보이게
  judge(sel);
});

// ---------- 항목을 바꾸면 바로 학습 ----------
let learned = null; // 방금 배운 조건
const unteach = x => api('unteach', {words: x.words, gubun: x.gubun, item: x.item});
function learnSay(text, canCancel) {
  put($('#learnText'), text);
  $('#learnCancel').hidden = !canCancel;
  $('#learnBar').hidden = false;
}
async function learn(r, ref) {
  if (!isOn('learn') || !r.detail) return;
  const source = r.marks && r.marks.item ? r.marks.item[2] : r.detail;
  try {
    const {words} = await api('teachWords', {detail: source, gubun: ref.gubun, item: ref.detail});
    if (r.learned) { await unteach(r.learned); r.learned = null; } // 같은 행을 다시 고치면 앞의 것은 지운다
    const list = words.slice(0, 2);
    if (!list.length) { learnSay('상세 내용에서 배울 낱말을 찾지 못해 학습하지 않았습니다.', false); return; }
    const {added} = await api('teach', {words: list, gubun: ref.gubun, item: ref.detail});
    r.learned = learned = added ? {words: list, gubun: ref.gubun, item: ref.detail, r} : null;
    learnSay(added ? `학습했습니다: "${list.join('", "')}" 이(가) 있으면 "${ref.gubun} · ${ref.detail}" 로 추천합니다.` : `이미 배운 내용입니다: ${ref.gubun} · ${ref.detail}`, added);
  } catch (e) {
    say($('#genMsg'), e.message, true);
  }
}
$('#learnCancel').onclick = async () => {
  const x = learned;
  if (!x) return;
  learned = x.r.learned = null;
  try { await unteach(x); learnSay('방금 학습을 취소했습니다. 이 행에서 고른 항목은 그대로입니다.', false); }
  catch (e) { say($('#genMsg'), e.message, true); }
};
$('#learnClose').onclick = () => { $('#learnBar').hidden = true; };

// ---------- 상세 내용에서 낱말을 끌어 가르치기 ----------
// 본 창과 분리 창이 같은 상태를 보여 준다.
let teaching = null; // {words, items, item, msg, bad, row}
const teachItems = () => [...new Map(refs.map(x => [x.gubun + '\t' + x.detail, x])).values()];
function paintTeach() {
  $('#teachBox').hidden = !teaching;
  document.body.classList.toggle('teaching', !!teaching);
  publishDetail();
  if (!teaching) return;
  $('#teachChips').replaceChildren(...teaching.words.map(w => el('button', {type: 'button', className: 'chip', textContent: w + ' ×', title: '빼기',
    onclick: () => teachDrop(w)})), ...(teaching.words.length ? [] : [el('span', {className: 'sub', textContent: '아직 고른 낱말이 없습니다'})]));
  $('#teachItem').replaceChildren(el('option', {value: '-1', textContent: '항목을 고르세요'}), ...teaching.items.map((x, i) => el('option', {value: String(i), textContent: x.gubun + ' · ' + x.detail})));
  $('#teachItem').value = String(teaching.item);
  put($('#teachMsg'), teaching.msg);
  $('#teachMsg').classList.toggle('err', teaching.bad);
}
function teachOpen(row) {
  if (!row || !row.detail) return;
  const items = teachItems();
  teaching = {words: [], items, item: row.ref ? items.findIndex(x => x.gubun === row.ref.gubun && x.detail === row.ref.detail) : -1, msg: '', bad: false, row};
  paintTeach();
}
const teachClose = () => { teaching = null; paintTeach(); };
function teachSay(msg, bad) { if (teaching) { teaching.msg = msg; teaching.bad = !!bad; paintTeach(); } }
function teachDrop(w) { if (teaching) { teaching.words = teaching.words.filter(x => x !== w); paintTeach(); } }
async function teachAdd(text) {
  const t = teaching;
  const got = String(text).split(/[\s,;·\/()\[\]{}<>"'“”‘’]+/).map(w => w.replace(/^[.:!?~\-]+|[.:!?~\-]+$/g, '')).filter(w => w.length >= 2 && w.length <= 40);
  if (!t || !got.length) return;
  let out;
  try { out = await api('teachCheck', {words: got}); } catch (e) { teachSay(e.message, true); return; }
  if (teaching !== t) return;
  t.words = [...new Set([...t.words, ...out.words])].slice(0, 6);
  teachSay(out.words.length < got.length ? '호스트 이름은 학습하지 않아 뺐습니다.' : '', out.words.length < got.length);
}
async function teachGo() {
  const t = teaching;
  if (!t) return;
  const ref = t.items[t.item];
  if (!t.words.length) { teachSay('낱말을 먼저 끌어 고르세요.', true); return; }
  if (!ref) { teachSay('항목을 고르세요.', true); return; }
  try {
    const {added, words} = await api('teach', {words: t.words, gubun: ref.gubun, item: ref.detail});
    const r = t.row;
    learned = r.learned = added ? {words, gubun: ref.gubun, item: ref.detail, r} : null;
    const said = added ? `학습했습니다: "${words.join('", "')}" 이(가) 있으면 "${ref.gubun} · ${ref.detail}" 로 추천합니다.` : `이미 배운 내용입니다: ${ref.gubun} · ${ref.detail}`;
    learnSay(said, added);
    if (rows.includes(r) && !r.raw && (!r.ref || r.ref.gubun !== ref.gubun || r.ref.detail !== ref.detail)) { await choose(r, ref, false); filled(r); fillTimes(); }
    if (teaching !== t) return;
    t.words = [];
    teachSay(said, false);
  } catch (e) { teachSay(e.message, true); }
}
$('#teachGo').onclick = teachGo;
$('#teachClose').onclick = teachClose;
$('#teachItem').onchange = () => { if (teaching) teaching.item = Number($('#teachItem').value); publishDetail(); };

// ---------- 만들기 전 최종 점검 ----------
let reviewing = false, reviewed = false;
function endReview() {
  if (!reviewing) return;
  reviewing = false;
  $('#reviewBar').hidden = true;
  Grid.setReview(false);
}
// 점검할 것이 있으면 켜고 true.
function startReview() {
  if (!isOn('review') || reviewing || reviewed) return false;
  Grid.setReview(true);
  const list = Grid.reviewRows();
  if (!list.length) { Grid.setReview(false); return false; }
  reviewing = true;
  $('#reviewText').textContent = `최종 점검: 확인할 행 ${list.length}건. 채운 자리는 노란색입니다. Enter 다음, Esc 닫기.`;
  $('#reviewBar').hidden = false;
  focusCell(list[0], 't');
  return true;
}
function nextReview() {
  const list = Grid.reviewRows(), at = rows.indexOf(Grid.current());
  const next = list.find(r => rows.indexOf(r) > at);
  if (next) focusCell(next, 't'); else $('#reviewGo').focus();
}
$('#reviewGo').onclick = () => { reviewed = true; endReview(); $('#generate').click(); };
$('#reviewClose').onclick = endReview;
$('#b').addEventListener('keydown', e => {
  if (!reviewing || e.isComposing || Grid.popOpen() || e.ctrlKey || e.altKey || e.metaKey || e.shiftKey) return;
  if (e.key === 'Escape' && !e.target.dataset.mode) { e.preventDefault(); e.stopPropagation(); endReview(); return; }
  if (e.key !== 'Enter' || e.target.tagName !== 'INPUT') return;
  e.preventDefault();
  e.stopPropagation();
  if (e.target.dataset.mode) Grid.ready(e.target);
  nextReview();
}, true);

// ---------- 상세 내용: 드래그한 대수 세기, 창 분리 ----------
document.addEventListener('selectionchange', () => {
  const s = getSelection(), n = s && s.rangeCount && $('#pd').contains(s.anchorNode) && !s.isCollapsed ? Pure.countNames(s.toString()) : 0;
  $('#pcount').hidden = n < 2;
  put($('#pcount'), `선택 ${n}대`);
});
const detailChannel = typeof BroadcastChannel === 'function' ? new BroadcastChannel('wl-detail') : null;
let detailWindow = null, detailPoll = 0;
const publishDetail = () => {
  if (detailChannel) detailChannel.postMessage({type: 'show', title: $('#pn').textContent, meta: $('#pm').textContent,
    teach: teaching && {words: teaching.words, item: teaching.item, msg: teaching.msg, bad: teaching.bad, items: teaching.items.map(x => x.gubun + ' · ' + x.detail)}, canTeach: !$('#pdTest').hidden,
    text: $('#pd').textContent, note: $('#pnote').textContent, mode: dragMode, marks: Grid.current() && Grid.current().marks || null, plain: isOn('k12'), top: prefs.detailTop, alpha: prefs.detailAlpha || 100, font: prefs.font || 16});
};
const applyDetailWindow = () => api('window', {top: prefs.detailTop, alpha: prefs.detailAlpha || 100}).catch(() => { /* 창 모양만 바꾼다 */ });
function setDetached(on) {
  document.body.classList.toggle('detached', on);
  if (on) return;
  clearInterval(detailPoll);
  detailWindow = null;
}
if (detailChannel) {
  detailChannel.onmessage = e => {
    const m = e.data || {};
    if (m.type === 'hello') { setDetached(true); publishDetail(); applyDetailWindow(); }
    else if (m.type === 'mode') chooseMode(DRAG.includes(m.mode) ? m.mode : '');
    else if (m.type === 'judge') judge({start: Number(m.sel && m.sel.start) || 0, text: String(m.sel && m.sel.text || '')});
    else if (m.type === 'undo') Grid.undo();
    else if (m.type === 'teach-open') teachOpen(Grid.current());
    else if (m.type === 'teach-add') teachAdd(String(m.text || ''));
    else if (m.type === 'teach-drop') teachDrop(String(m.word || ''));
    else if (m.type === 'teach-item') { if (teaching) { teaching.item = Number(m.item); paintTeach(); } }
    else if (m.type === 'teach-go') teachGo();
    else if (m.type === 'teach-close') teachClose();
    else if (m.type === 'win') {
      prefs.detailTop = !!m.top;
      prefs.detailAlpha = Number(m.alpha) || 100;
      savePrefs();
      applyDetailWindow();
    } else if (m.type === 'bye') setDetached(false);
  };
  const watch = new MutationObserver(publishDetail);
  for (const id of ['#pn', '#pm', '#pd', '#pnote']) watch.observe($(id), {childList: true, characterData: true, subtree: true});
}
$('#pdPop').hidden = !detailChannel;
$('#pdPop').onclick = () => {
  detailWindow = window.open('/detail.html', 'wl-detail', 'popup,width=520,height=760');
  if (!detailWindow) return;
  setDetached(true);
  clearInterval(detailPoll);
  detailPoll = setInterval(() => { if (detailWindow && detailWindow.closed) setDetached(false); }, 1000);
};

// ---------- 결과 9열 붙여넣기와 첨부 ----------

const MAX_ROWS = 2000;
let importing = false;

async function importResult(body, paste) {
  if (importing || working) return;
  importing = true;
  const msg = $('#impMsg');
  say(msg, '읽는 중입니다');
  try {
    let res;
    try {
      res = await fetch('/api/import' + (paste ? '?paste=1' : ''), {method: 'POST', headers: {'X-Token': TOKEN, 'Content-Type': 'application/octet-stream'}, body});
    } catch {
      throw fail('프로그램과 연결이 끊겼습니다. 프로그램을 다시 실행하세요.', 0);
    }
    const data = await res.json().catch(() => ({}));
    if (!res.ok) throw fail((data && data.error) || '내용을 처리하지 못했습니다.', res.status);
    await Grid.idle();
    if (rows.length + data.rows.length > MAX_ROWS) throw fail(`표는 ${MAX_ROWS}행까지입니다. 지금 ${rows.length}행, 넣을 것 ${data.rows.length}행입니다.`, 0);
    const added = data.rows.map(rawRow);
    added.forEach(relink);
    rows = rows.concat(added);
    Grid.render(rows);
    renderDays();
    $('#empty').hidden = rows.length > 0;
    $('#result').hidden = true;
    say($('#genMsg'), '');
    summarize();
    lockButtons();
    showImportClear();
    touchDraft();
    fillTimes();
    await fillDetails();
    const unknown = added.filter(r => !r.ref && (r.gubun.trim() || r.sub.trim())).length;
    say(msg, `${added.length}행을 표 끝에 넣었습니다.` + (unknown ? ` 기준표에 없는 항목 ${unknown}행.` : '') +
      (refs.length ? '' : ' 기준표를 선택하지 않아 항목을 맞춰 보지 못했습니다.') + (data.warning ? ' ' + data.warning : ''), !!data.warning);
    if (added.length) added[0].ui.tr.scrollIntoView({block: 'nearest'});
  } catch (e) {
    say(msg, e.message, true);
  } finally {
    importing = false;
  }
}

$('#paste').addEventListener('paste', e => {
  e.preventDefault();
  const text = e.clipboardData.getData('text/plain');
  if (text) importResult(new Blob([text]), true);
  else say($('#impMsg'), '복사한 글이 없습니다. 엑셀에서 셀을 복사하세요.', true);
});
// 직접 친 글은 받지 않는다. 붙여넣기만 쓴다.
$('#paste').addEventListener('beforeinput', e => e.preventDefault());
$('#impPick').onclick = () => $('#impInput').click();
$('#impInput').onchange = e => { const f = e.target.files[0]; e.target.value = ''; if (f) importResult(f, false); };

function showImportClear() {
  const b = $('#impClear');
  clearTimeout(+b.dataset.ask);
  delete b.dataset.ask;
  b.textContent = '붙여넣은 행 지우기';
  b.hidden = !rows.some(r => r.raw);
}
$('#impClear').onclick = () => {
  const b = $('#impClear');
  if (!b.dataset.ask) { // 두 번 눌러야 지운다
    b.textContent = `${rows.filter(r => r.raw).length}행을 지울까요?`;
    b.dataset.ask = setTimeout(showImportClear, 3000);
    return;
  }
  rows = rows.filter(r => !r.raw);
  Grid.render(rows);
  renderDays();
  $('#empty').hidden = rows.length > 0;
  summarize();
  lockButtons();
  showImportClear();
  say($('#impMsg'), '붙여넣은 행을 지웠습니다.');
  touchDraft();
};

// ---------- 추천 양식 ----------

const GUIDE = [
  ['날짜', '인프라구분', '구분', '세부내용', '작업내용', '처리시간', '요청자', '부서', '구분(인시던트)', '상태', '참고'],
  ['2026-12-18', '서버', '서비스 요청관리', '계정 생성', '개발 등 2대 서버인프라 계정 생성 (web01)', '30', '홍길동', '인프라팀', 'REQ1112222', '', ''],
  ['', '', '', '', '', '', '', '', '', '', ''],
  ['2026-12-19', '', '인시던트관리', '장애 점검', '장애 점검', '', '', '', 'REQ1112223', '', '추정'],
];
$('#guideTable').replaceChildren(...GUIDE.map((line, i) => el('tr', {}, ...line.map(v => el(i ? 'td' : 'th', {textContent: v || (i ? '\u00a0' : '')})))));
$('#impGuide').onclick = () => {
  const g = $('#guide');
  g.hidden = !g.hidden;
  $('#impGuide').setAttribute('aria-expanded', String(!g.hidden));
};
$('#guideCopy').onclick = async () => {
  try {
    await navigator.clipboard.writeText(GUIDE.map(l => l.join('\t')).join('\r\n') + '\r\n');
    say($('#guideMsg'), '복사했습니다. 엑셀의 A1 에 붙여넣으세요.');
  } catch {
    say($('#guideMsg'), '복사하지 못했습니다. 표를 마우스로 선택해 복사하세요.', true);
  }
};

// 여러 칸을 한 번에 바꿀 때(붙여넣기, 표 전체 지우기, 되돌리기) 합계와 저장을 행마다 하지 않고 끝에 한 번만 한다.
let later = null;
function bulk(fn) {
  if (later) return fn();
  const todo = later = new Set();
  try { return fn(); } finally { later = null; for (const f of todo) f(); }
}

function summarize() {
  if (later) { later.add(summarize); return; }
  scheduleAuto();
  const c = Grid.counts();
  put($('#sum'), c.total ? `전체 ${c.total}건 · 확인 필요 ${c.bad}건 · OO가 남은 행 ${c.left}건 · 추정 ${c.unsure}건` : '');
  $('#infraNeed').hidden = !c.infra;
  put($('#infraNeed'), c.infra ? `인프라 확인 필요 ${c.infra}건` : '');
  put($('#summary'), c.total ? '이대로 만들어도 되며, 비어 있거나 OO가 남은 칸은 엑셀에서 노란색으로 표시합니다.' : '');
}

Grid.init({
  changed: (r, prevDate) => { if (r.raw) { clearTimeout(detailTimer); detailTimer = setTimeout(fillDetails, 400); } summarize(); touchDraft(); updateDay(r.date); if (prevDate !== undefined && prevDate !== r.date) updateDay(prevDate); },
  choose, bundle: applyBundle, skill: applySkill, bulk, notice: text => say($('#genMsg'), text),
  panel: () => { if (teaching && teaching.row !== Grid.current()) teaching = null; paintTeach(); paintMarks(); },
  teach: teachOpen,
  activated: r => { if (dragMode && isOn('k31') && dragRow && r !== dragRow) setDragMode(''); else dragRow = r; paintMarks(); }, used: key => api('use', {key}).catch(() => { /* 순서만 기억한다 */ }), add: addManual, remove: removeManual, people: name => api('people', {name}).then(o => o.people || []),
});
// 회색 자동완성: 한 칸에 한 번에 하나만 묻고, 늦게 온 답은 complete.js 가 버린다.
initLike(); // → 키를 회색 자동완성보다 먼저 받아야 한다
initFeatures();
Complete.init($('#b'), (field, text) => !isOn('ghost') ? Promise.resolve('') : api('complete', {field, text}).then(r => (r && r.rest) || ''));
$('#only').onchange = e => Grid.setFilter(e.target.checked);

$('#generate').onclick = async () => {
  if (working) return;
  if (startReview()) return;
  endReview();
  reviewed = false;
  $('#result').hidden = true;
  $('#genWarn').replaceChildren();
  await idleSave();
  genBusy = true; // 만드는 동안은 초안을 저장하지 않는다. 끝난 뒤 새 번호로 이어서 저장한다
  try {
    // 틀린 처리시간은 보내지 않는다(서버도 막는다). 어느 행인지 알려 주고 그 칸에 둔다.
    const badTime = rows.map((r, i) => Pure.parseTime(r.time).ok ? 0 : i + 1).filter(Boolean);
    if (badTime.length) {
      say($('#genMsg'), `${badTime.slice(0, 8).join(', ')}번째 행의 처리시간을 확인하세요. 분(숫자)만 쓸 수 있습니다.`, true);
      rows[badTime[0] - 1].ui.time.focus();
      return;
    }
    const body = {rev, rows: rows.map(r => ({date: r.raw || goodDate(r.date) ? r.date : '', raw: r.raw, sub: r.sub, no: r.no, infra: r.infra, user: r.user, dept: r.dept,
      detail: r.detail, gubun: r.gubun || '', ref: r.ref, text: r.text, unsure: r.unsure,
      time: Pure.parseTime(r.time).value, timeFrom: r.edited.time ? '' : r.timeFrom || '', manual: r.manual}))};
    const c = Grid.counts();
    const out = await slow($('#genMsg'), '엑셀을 만드는 중입니다', () => api('generate', body));
    if (!out) return;
    rev = out.rev;
    $('#outName').textContent = out.name;
    $('#outNote').textContent = `확인한 ${out.learned}건을 다음 제안에 씁니다.` +
      (c.markers ? ` OO가 ${c.markers}곳 남아 노란색으로 표시했습니다.` : '') + (c.bad ? ` 확인 필요한 행이 ${c.bad}건 있습니다.` : '');
    // 엑셀에서 못 쓴 것이나 저장하지 못한 일은 사라지지 않게 목록으로 남긴다(다음에 만들 때까지).
    // warning 은 warnings 에 저장 실패 안내까지 더한 글이다. 줄마다 하나씩 보인다.
    const list = out.warning ? out.warning.split('\n') : out.warnings || [];
    $('#genWarn').replaceChildren(...list.filter(Boolean).map(w => el('li', {textContent: w})));
    say($('#openMsg'), '');
    $('#result').hidden = false;
    $('#result').scrollIntoView({block: 'nearest'});
  } finally {
    genBusy = false;
    if (dirty) touchDraft();
  }
};
for (const b of document.querySelectorAll('[data-open]')) {
  b.onclick = async () => {
    try {
      await api('open', {what: b.dataset.open});
      say($('#openMsg'), '');
    } catch (e) {
      say($('#openMsg'), e.message, true);
    }
  };
}

// ---------- 초안 저장 ----------

let rev = 0;           // 서버 초안의 번호. 없으면 0
let saving = null;     // 저장 중인 요청
let dirty = false;     // 아직 저장하지 않은 수정이 있음
let stopped = false;   // 다른 창이 초안을 가져가 더 저장하지 않음
let saveFailed = false;
let saveTimer = 0;
let genBusy = false;
let revStale = false;  // 창을 떠나며 보낸 저장의 새 번호를 모름

function setSave(text, isError) { say($('#saveMsg'), text, isError); }
const snapshot = () => ({text: $('#targets').value, rows: [...rows.map((r, i) => r.manual ? manualRec(r, i) : rowRec(r)).filter(Boolean), ...(autoDone.size && rows.length ? [{key: '#auto', done: [...autoDone]}] : [])]});

// 수정이 생겼음을 알린다. 500ms 뒤에 저장한다. 저장이 실패한 동안은 5초마다 다시 하는 쪽에 맡긴다.
function touchDraft() {
  if (later) { later.add(touchDraft); return; }
  if (stopped) return;
  dirty = true;
  if (saveFailed || genBusy) return;
  clearTimeout(saveTimer);
  saveTimer = setTimeout(flush, 500);
}

// 저장은 한 번에 하나만 보낸다. 보내는 동안 또 고쳤으면 끝난 뒤 새 번호로 한 번 더 보낸다.
function flush() {
  clearTimeout(saveTimer);
  saveTimer = 0;
  if (stopped || saving || !dirty || genBusy) return saving;
  dirty = false;
  saving = (async () => {
    try {
      const out = await api('draft', {...snapshot(), rev});
      rev = out.rev;
      saveFailed = false;
      setSave('저장했습니다 ' + new Date().toLocaleTimeString('ko-KR'));
    } catch (e) {
      dirty = true;
      if (e.status === 409) {
        stopped = true;
        setSave(e.message, true);
      } else {
        saveFailed = true;
        setSave(`수정한 내용을 저장하지 못했습니다. 5초 뒤 다시 시도합니다. (${e.message})`, true);
        saveTimer = setTimeout(flush, 5000);
      }
    } finally {
      saving = null;
      if (dirty && !saveFailed && !stopped && !saveTimer) saveTimer = setTimeout(flush, 0);
    }
  })();
  return saving;
}

// 저장 중인 요청과 밀린 수정이 끝나기를 기다린다. 실패하면 더 기다리지 않는다.
async function idleSave() {
  for (let i = 0; i < 5; i++) {
    const p = flush();
    if (!p) return;
    await p;
    if (saveFailed || stopped) return;
  }
}

// 창이 가려지면 바로 저장한다. 같은 길로 보내므로 자기 자신과 부딪히지 않는다.
document.addEventListener('visibilitychange', () => { if (document.hidden) flush(); });

function leaveDraft() {
  if (!dirty || saving || stopped || genBusy) return;
  const body = JSON.stringify({...snapshot(), rev});
  if (new Blob([body]).size > 60000) return; // keepalive 요청의 한도
  fetch('/api/draft', {method: 'POST', keepalive: true, headers: {'X-Token': TOKEN, 'Content-Type': 'application/json'}, body}).catch(() => {});
  dirty = false;
  revStale = true;
}

// 앞뒤로 가기로 이 화면이 되살아나면 서버의 번호를 다시 읽는다.
async function resync() {
  if (!revStale || saving) return;
  revStale = false;
  try {
    const d = await api('draft');
    rev = d ? d.rev : 0;
  } catch (e) {
    setSave(e.message, true);
  }
}

// ---------- 새로 시작 ----------

$('#restart').onclick = () => { $('#restart').hidden = true; $('#restartAsk').hidden = false; $('#restartYes').focus(); };
$('#restartNo').onclick = () => { $('#restart').hidden = false; $('#restartAsk').hidden = true; $('#restart').focus(); };
$('#restartYes').onclick = async () => {
  const msg = $('#restartMsg');
  clearTimeout(saveTimer);
  saveTimer = 0;
  genBusy = true; // 지우는 동안 저장이 끼어들지 않게 한다
  try {
    if (saving) await saving;
    rev = (await api('draft/clear', {rev})).rev;
    showCSV(await api('csv/clear', {}));
  } catch (e) {
    $('#restartAsk').hidden = true;
    $('#restart').hidden = false;
    say(msg, e.message, true);
    genBusy = false;
    return;
  }
  genBusy = false;
  dirty = saveFailed = stopped = false;
  $('#targets').value = '';
  rows = [];
  autoDone = new Set();
  Grid.render(rows);
  renderDays();
  $('#empty').hidden = false;
  $('#resume').hidden = true;
  $('#result').hidden = true;
  say($('#buildMsg'), '');
  say($('#csvMsg'), '');
  $('#genWarn').replaceChildren();
  say(msg, '');
  setSave('');
  $('#warnings').replaceChildren();
  summarize();
  lockButtons();
};

// ---------- 시작과 종료 ----------

function fatal(text) {
  $('#fatal').textContent = text;
  $('#fatal').hidden = !text;
}
const beat = () => api('heartbeat', {}).then(() => fatal(''), e => fatal(e.message));
setInterval(beat, 5000);
addEventListener('pageshow', e => { beat(); if (e.persisted) resync(); });
addEventListener('pagehide', () => {
  leaveDraft();
  api('closing', {}, {keepalive: true}).catch(() => {});
});
// 잠금을 쥔 화면은 브라우저가 재우지 않는다. 오래 뒤에 두어도 입력이 남는다.
if (navigator.locks) navigator.locks.request('worklog-open', {mode: 'shared'}, () => new Promise(() => {}));

// 초안을 먼저 읽는다(첨부에 없는 인시던트가 되살아난다). 그 다음 상태와 행을 읽는다.
// 프로그램 폴더에 있는 기준표·과거·시간·인시던트 파일을 읽는다. 처음 한 번만 서버가 읽는다.
const AUTO_KIND = {ref: '기준표', hist: '과거 업무량', time: '시간 데이터', inc: '인시던트 목록'};
async function autoload() {
  const wait = setTimeout(() => { put($('#autoText'), '프로그램 폴더의 파일을 읽는 중입니다'); $('#autoBar').hidden = false; }, 400);
  let o;
  try { o = await api('autoload', {}); } catch (e) { o = {loaded: [], failed: [{name: '폴더 읽기', error: e.message}]}; }
  clearTimeout(wait);
  $('#autoBar').hidden = !o.loaded.length && !o.failed.length;
  if (o.state) showState(o.state);
  const got = o.loaded.map(x => `${AUTO_KIND[x.kind]} "${x.name}"`);
  const bad = o.failed.map(x => `"${x.name}": ${x.error}`);
  put($('#autoText'), [got.length ? '폴더에서 읽었습니다: ' + got.join(', ') : '', bad.length ? '읽지 못한 파일: ' + bad.join(' / ') : ''].filter(Boolean).join(' · '));
  if (o.loaded.length && rows.length) await rebuild();
}
$('#autoClose').onclick = () => { $('#autoBar').hidden = true; };

async function start() {
  let draft = null;
  try {
    draft = await api('draft');
  } catch (e) {
    stopped = true; // 읽지 못한 초안을 덮어쓰지 않는다
    setSave(e.message, true);
  }
  try {
    showState(await api('state'));
  } catch (e) {
    fatal(e.message);
    return;
  }
  loadTarget();
  await autoload();
  if (!draft) return;
  rev = draft.rev;
  $('#targets').value = draft.text;
  $('#resume').hidden = false;
  const recs = Array.isArray(draft.rows) ? draft.rows.filter(x => x && typeof x === 'object' && typeof x.key === 'string') : [];
  const auto = recs.find(x => x.key === '#auto');
  autoDone = new Set(auto && Array.isArray(auto.done) ? auto.done : []);
  await rebuild(recs.filter(x => !x.manual && x !== auto).map(recToOld), recs.filter(x => x.manual));
}
start();

// ---------- ? 설명과 펼침 목록: 밖을 누르거나 Esc 로 닫는다 ----------
const openTips = () => document.querySelectorAll('details.tip[open], details.features[open]');
document.addEventListener('pointerdown', e => { for (const d of openTips()) if (!d.contains(e.target)) d.open = false; });
document.addEventListener('keydown', e => {
  const d = e.key === 'Escape' && e.target.closest && e.target.closest('details.tip[open], details.features[open]');
  if (d) { d.open = false; d.querySelector('summary').focus(); }
});
