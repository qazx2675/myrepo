'use strict';
// 외부 글은 textContent 와 value 로만 넣는다.
const TOKEN = location.hash.slice(1);
const $ = s => document.querySelector(s);

let refs = [];      // 기준표
let rows = [];      // 화면의 행. 목록에 적은 순서와 같다
let working = false; // 엑셀 작업 중
let choosing = 0;    // 고른 행의 자리를 받아오는 중
let uploading = 0;   // CSV 를 보내는 중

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

function say(node, text, isError) {
  node.textContent = text;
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
  $('#csvPick').disabled = $('#csvClear').disabled = uploading > 0;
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
  Grid.setRefs(refs);
  $('#ver').textContent = 'v' + st.version;
  showCSV(st);
  for (const f of files) {
    const s = f.state = st[f.kind];
    f.path.textContent = s.path || '선택한 파일이 없습니다.';
    f.info.textContent = s.path ? `${s.count.toLocaleString()}행, ${s.time}에 읽음` : '';
    if (s.missing) {
      f.info.append(el('br'), el('span', {className: 'need',
        textContent: '이 위치에 파일이 없습니다. 다시 선택하세요. 지금은 전에 읽은 내용을 씁니다.'}));
    }
  }
  lockButtons();
}

// ---------- 2 CSV 와 목록 ----------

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
    r = await fetch('/api/csv?name=' + encodeURIComponent(file.name), {method: 'POST', headers: {'X-Token': TOKEN, 'Content-Type': 'application/octet-stream'}, body: file});
  } catch {
    throw fail('프로그램과 연결이 끊겼습니다. 프로그램을 다시 실행하세요.', 0);
  }
  const data = await r.json().catch(() => ({}));
  if (!r.ok) throw fail((data && data.error) || '파일을 처리하지 못했습니다.', r.status);
  return data;
}

// 파일을 고른 순서대로 하나씩 보낸다. 나중에 보낸 파일의 값이 이긴다.
async function addFiles(list) {
  const picked = [...list];
  if (!picked.length) return;
  uploading++;
  lockButtons();
  const notes = [];
  let bad = false;
  for (const f of picked) {
    if (!/\.csv$/i.test(f.name)) { bad = true; notes.push(`${f.name}: CSV 파일만 첨부할 수 있습니다.`); continue; }
    say($('#csvMsg'), `${f.name} 읽는 중입니다`);
    try {
      const out = await postCSV(f);
      showCSV(out);
      notes.push(`${f.name}: 새 ${out.added}건, 겹친 ${out.merged}건` + (out.skipped ? `, 번호가 없어 건너뜀 ${out.skipped}줄` : ''));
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
const drop = $('#drop');
drop.addEventListener('dragover', () => $('.drop').classList.add('over'));
drop.addEventListener('dragleave', () => $('.drop').classList.remove('over'));
drop.addEventListener('drop', e => { $('.drop').classList.remove('over'); addFiles(e.dataTransfer.files); });

// ---------- 행 만들기 ----------

const keyOf = no => no.trim().toUpperCase();
const goodDate = Grid.validDate;

// 서버가 준 양식 조각으로 자동으로 채운 값의 위치를 구한다. 조각을 이어 붙인 글과 다르면 비운다.
function autoRanges(x) {
  const out = [];
  let pos = 0;
  x.parts.forEach((p, i) => {
    pos += p.length;
    if (i >= x.slots.length) return;
    const v = x.values[i], fill = v && x.slots[i].kind !== 'infra';
    if (fill) out.push([pos, v.length]);
    pos += fill ? v.length : x.slots[i].marker.length;
  });
  return pos === x.text.length ? out : [];
}

function fromServer(n, key, count) {
  const ref = n.ref ? refs.find(x => Grid.sameRef(x, n.ref)) || n.ref : null;
  return {key, date: n.date, no: n.no, user: n.user, dept: n.dept, detail: n.detail, found: n.found,
    ref, gubun: ref ? ref.gubun : null, unsure: !!(ref && n.suggestion.unsure), text: n.text, auto: autoRanges(n), infra: 'OO',
    dupPast: n.dupPast, dupList: n.dupList, dupCount: count,
    ok: false, edited: {}, undo: null, tv: 0, seq: 0, left: 0, bad: false, ui: null, needSlots: false};
}

// 같은 번호·같은 차례의 옛 행에서 사용자가 고친 값만 이어받는다. 나머지는 새로 받은 값을 쓴다.
function mergeRow(r, o) {
  if (!o) return r;
  const oe = o.edited;
  for (const f of ['date', 'infra', 'user', 'dept']) if (oe[f]) { r[f] = o[f]; r.edited[f] = true; }
  const mine = o.ref ? refs.find(x => Grid.sameRef(x, o.ref)) : null;
  if (oe.ref && (o.ref ? mine : o.gubun === null || refs.some(x => x.gubun === o.gubun))) {
    r.edited.ref = true;
    r.unsure = false;
    if (!(mine && Grid.sameRef(mine, r.ref))) {
      r.ref = mine;
      r.gubun = o.gubun;
      r.needSlots = !!mine; // 글을 새 양식으로 다시 채워야 한다(고친 글이 있으면 그대로 둔다)
    }
  } else if (o.ok && o.ref && r.ref && Grid.sameRef(o.ref, r.ref)) {
    r.unsure = false;
    r.ok = true;
  }
  if (oe.text) {
    r.text = o.text;
    r.auto = o.auto || [];
    r.edited.text = true;
    r.needSlots = false;
  }
  r.undo = o.undo || null;
  return r;
}

// 초안의 행 기록을 옛 행처럼 읽는다. 기록에 있는 칸이 사용자가 고친 칸이다.
function recToOld(rec) {
  const o = {key: String(rec.key), edited: {}, ref: null, gubun: null, text: '', auto: []};
  for (const f of ['date', 'infra', 'user', 'dept']) if (f in rec) { o[f] = String(rec[f]); o.edited[f] = true; }
  if ('text' in rec) {
    o.text = String(rec.text);
    o.auto = (Array.isArray(rec.auto) ? rec.auto : []).filter(a => Array.isArray(a) && Number.isInteger(a[0]) && Number.isInteger(a[1]));
    o.edited.text = true;
  }
  if ('ref' in rec) { o.ref = rec.ref || null; o.gubun = typeof rec.gubun === 'string' ? rec.gubun : null; o.edited.ref = true; }
  if (rec.ok) { o.ok = true; if (!o.edited.ref) o.ref = rec.ok; }
  return o;
}

// 고친 칸만 초안에 담는다. 나머지는 CSV 와 기준표에서 다시 만들 수 있다.
function rowRec(r) {
  const rec = {key: r.key};
  for (const f of ['date', 'infra', 'user', 'dept']) if (r.edited[f]) rec[f] = r[f];
  if (r.edited.text) { rec.text = r.text; rec.auto = r.auto; }
  if (r.edited.ref) { rec.ref = r.ref; rec.gubun = r.gubun; }
  if (r.ok && r.ref) rec.ok = r.ref;
  return Object.keys(rec).length > 1 ? rec : null;
}

let buildSeq = 0, buildTimer = 0;
const schedule = () => { clearTimeout(buildTimer); buildTimer = setTimeout(() => rebuild(), 400); touchDraft(); };

// 목록과 첨부로 행을 다시 만든다. 늦게 온 답은 버린다.
async function rebuild(oldRows) {
  clearTimeout(buildTimer);
  const seq = ++buildSeq, msg = $('#buildMsg');
  try {
    const out = await api('rows', {text: $('#targets').value});
    if (seq !== buildSeq) return;
    await Grid.idle(); // 한글을 치는 중이면 끝날 때까지 기다린다
    if (seq !== buildSeq) return;
    const old = new Map((oldRows || rows).map(o => [o.key, o]));
    const count = {}, total = {};
    for (const n of out.rows) total[keyOf(n.no)] = (total[keyOf(n.no)] || 0) + 1;
    rows = out.rows.map(n => {
      const k = keyOf(n.no);
      count[k] = (count[k] || 0) + 1;
      const key = k + '\n' + count[k];
      return mergeRow(fromServer(n, key, total[k]), old.get(key));
    });
    Grid.render(rows);
    $('#empty').hidden = rows.length > 0;
    $('#warnings').replaceChildren(...out.warnings.map(w => el('li', {textContent: w})));
    const miss = out.missing;
    say(msg, rows.length ? `${rows.length}건의 행을 만들었습니다.` + (miss.length
      ? ` CSV에 없는 번호 ${miss.length}건(${miss.slice(0, 6).join(', ')}${miss.length > 6 ? ' 외' : ''}). CSV를 더 첨부하면 자동으로 채웁니다.` : '')
      + (refs.length ? '' : ' 기준표를 선택하면 행을 제안합니다.') : '');
    $('#result').hidden = true;
    say($('#genMsg'), '');
    summarize();
    lockButtons();
    for (const r of rows) if (r.needSlots) fillSlots(r); // 열기만 한 창은 초안을 저장하지 않는다
  } catch (e) {
    if (seq === buildSeq) say(msg, e.message, true);
  }
}
$('#targets').addEventListener('input', schedule);

// 고른 양식으로 글을 다시 채운다. 그 사이 사용자가 글을 쳤거나 다른 양식을 골랐으면 버린다.
async function fillSlots(r) {
  const seq = r.seq, tv = r.tv;
  r.needSlots = false;
  try {
    const out = await api('slots', {detail: r.detail, template: r.ref.template});
    if (r.seq !== seq || r.tv !== tv) return;
    r.text = out.text;
    r.auto = autoRanges(out);
    Grid.refresh(r);
    summarize();
  } catch (e) {
    say($('#buildMsg'), e.message, true);
  }
}

// ---------- 3 확인 ----------

// 세부내용을 고르면 글을 그 양식으로 바꾼다. 고친 글이 있었으면 [되돌리기]로 돌아올 수 있다.
async function choose(r, ref) {
  const seq = ++r.seq, tv = r.tv;
  r.edited.ref = true;
  r.unsure = r.ok = false;
  if (!ref) {
    r.ref = null;
    Grid.refresh(r);
    summarize();
    touchDraft();
    return;
  }
  choosing++;
  lockButtons();
  try {
    const out = await api('slots', {detail: r.detail, template: ref.template});
    if (seq !== r.seq) return; // 그 사이 또 골랐다
    r.ref = ref;
    r.gubun = ref.gubun;
    if (r.tv === tv) { // 그 사이 친 글이 없을 때만 글을 바꾼다
      r.undo = r.edited.text ? {text: r.text, auto: r.auto} : null;
      r.text = out.text;
      r.auto = autoRanges(out);
      r.edited.text = false;
    }
  } catch (e) {
    if (seq !== r.seq) return;
    say($('#genMsg'), e.message, true);
  } finally {
    choosing--;
    lockButtons();
  }
  Grid.refresh(r); // 실패했으면 고르기 전 값으로 되돌아간다
  summarize();
  touchDraft();
}

function summarize() {
  const c = Grid.counts();
  $('#sum').textContent = c.total ? `전체 ${c.total}건 · 확인 필요 ${c.bad}건 · OO가 남은 행 ${c.left}건 · 추정 ${c.unsure}건` : '';
  $('#summary').textContent = c.total ? '이대로 만들어도 되며, 비어 있거나 OO가 남은 칸은 엑셀에서 노란색으로 표시합니다.' : '';
}

Grid.init({changed: () => { summarize(); touchDraft(); }, choose});
$('#only').onchange = e => Grid.setFilter(e.target.checked);

$('#generate').onclick = async () => {
  if (working) return;
  $('#result').hidden = true;
  await idleSave();
  genBusy = true; // 만드는 동안은 초안을 저장하지 않는다. 끝난 뒤 새 번호로 이어서 저장한다
  try {
    const body = {rev, rows: rows.map(r => ({date: goodDate(r.date) ? r.date : '', no: r.no, infra: r.infra, user: r.user, dept: r.dept,
      detail: r.detail, gubun: r.gubun || '', ref: r.ref, text: r.text, unsure: r.unsure}))};
    const c = Grid.counts();
    const out = await slow($('#genMsg'), '엑셀을 만드는 중입니다', () => api('generate', body));
    if (!out) return;
    rev = out.rev;
    $('#outName').textContent = out.name;
    $('#outNote').textContent = out.warning || `확인한 ${out.learned}건을 다음 제안에 씁니다.` +
      (c.markers ? ` OO가 ${c.markers}곳 남아 노란색으로 표시했습니다.` : '') + (c.bad ? ` 확인 필요한 행이 ${c.bad}건 있습니다.` : '');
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
const snapshot = () => ({text: $('#targets').value, rows: rows.map(rowRec).filter(Boolean)});

// 수정이 생겼음을 알린다. 500ms 뒤에 저장한다. 저장이 실패한 동안은 5초마다 다시 하는 쪽에 맡긴다.
function touchDraft() {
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
  Grid.render(rows);
  $('#empty').hidden = false;
  $('#resume').hidden = true;
  $('#result').hidden = true;
  say($('#buildMsg'), '');
  say($('#csvMsg'), '');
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
  if (!draft) return;
  rev = draft.rev;
  $('#targets').value = draft.text;
  $('#resume').hidden = false;
  const recs = Array.isArray(draft.rows) ? draft.rows.filter(x => x && typeof x === 'object' && typeof x.key === 'string') : [];
  await rebuild(recs.map(recToOld));
}
start();
