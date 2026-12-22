'use strict';
// 외부 글은 textContent 와 value 로만 넣는다.
const TOKEN = location.hash.slice(1);
const NEED = '확인 필요';
const KIND = {target: '대상', count: '대수', infra: '인프라', paren: '괄호 안', other: '기타'};
const $ = s => document.querySelector(s);

let refs = [];      // 기준표
let rows = [];      // 화면의 행
let lastText = '';  // 마지막으로 읽은 요약
let working = false; // 엑셀 작업 중
let choosing = 0;    // 고른 행의 자리를 받아오는 중

function el(tag, props, ...children) {
  const e = Object.assign(document.createElement(tag), props);
  e.append(...children);
  return e;
}

async function api(path, body, opt) {
  let r;
  try {
    r = await fetch('/api/' + path, {
      method: body === undefined ? 'GET' : 'POST',
      headers: {'X-Token': TOKEN, 'Content-Type': 'application/json'},
      body: body === undefined ? undefined : JSON.stringify(body), ...opt});
  } catch {
    throw new Error('프로그램과 연결이 끊겼습니다. 프로그램을 다시 실행하세요.');
  }
  const data = await r.json().catch(() => ({}));
  if (!r.ok) throw new Error(data.error || '요청을 처리하지 못했습니다.');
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
  $('#generate').disabled = working || choosing > 0 || rows.length === 0;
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
    if (rows.length) await parse(lastText); // 새 자료로 다시 제안한다. 고친 값은 남는다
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

function showState(st) {
  refs = st.refs;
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

// ---------- 2 붙여넣기 ----------

let parseSeq = 0;
async function parse(text) {
  const seq = ++parseSeq, btn = $('#parse'), msg = $('#parseMsg');
  btn.disabled = true;
  say(msg, '읽는 중입니다');
  try {
    const out = await api('parse', {text});
    if (seq !== parseSeq) return;
    lastText = text;
    const next = await mergeRows(out.items);
    if (seq !== parseSeq) return;
    for (const r of next) Object.assign(r, r.edited);
    rows = next;
    $('#rows').replaceChildren(...rows.map(drawRow));
    $('#warnings').replaceChildren(...out.warnings.map(w => el('li', {textContent: w})));
    say(msg, `${rows.length}건을 읽었습니다.` + (refs.length ? '' : ' 기준표를 선택하면 행을 제안합니다.'));
    $('#result').hidden = true;
    say($('#genMsg'), '');
    summarize();
    lockButtons();
  } catch (e) {
    if (seq === parseSeq) say(msg, e.message, true);
  } finally {
    if (seq === parseSeq) btn.disabled = false;
  }
}
$('#parse').onclick = () => parse($('#text').value);
$('#text').addEventListener('paste', () => setTimeout(() => parse($('#text').value)));

const sameRef = (a, b) => a && b && a.gubun === b.gubun && a.detail === b.detail && a.template === b.template;

// 다시 읽어도 같은 번호의 행에서 사용자가 고친 값은 남긴다.
async function mergeRows(items) {
  const count = {}, old = new Map(rows.map(r => [r.key, r]));
  return Promise.all(items.map(async it => {
    count[it.no] = (count[it.no] || 0) + 1;
    const r = {...it, key: it.no + '\n' + count[it.no], gubun: it.ref ? it.ref.gubun : null,
      unsure: it.suggestion.unsure, chosen: false, edited: {}, typed: {}, seq: 0};
    const o = old.get(r.key);
    if (!o) return r;
    r.typed = o.typed;
    r.edited = o.edited;
    if (o.chosen && (o.ref ? refs.some(x => sameRef(x, o.ref)) : refs.some(x => x.gubun === o.gubun))) {
      r.chosen = true;
      r.unsure = false;
      r.gubun = o.gubun;
      r.ref = o.ref;
      if (r.ref) Object.assign(r, await api('slots', {work: r.work, template: r.ref.template}));
    } else if (o.ok && o.work === r.work && sameRef(o.ref, r.ref)) {
      r.ok = true;
      r.unsure = false;
    }
    return r;
  }));
}

// ---------- 3 확인 ----------

// 종류와 순서가 같은 자리에는 사용자가 입력한 값을 이어 쓴다.
function slotKeys(r) {
  const n = {};
  return r.slots.map(s => s.kind + (n[s.kind] = (n[s.kind] || 0) + 1));
}
function slotValues(r) {
  return slotKeys(r).map((k, i) => r.slots[i].kind === 'infra' ? '' : (k in r.typed ? r.typed[k] : r.values[i]).trim());
}
const goodDate = d => /^\d{4}-\d{2}-\d{2}$/.test(d) && d >= '1905-01-01';

function drawRow(r) {
  const head = el('div', {className: 'head'}, el('strong', {textContent: r.no}));
  if (r.dupPast) head.append(el('span', {className: 'tag dup', textContent: '이미 과거 업무량이나 만든 파일에 있는 번호'}));
  if (r.dupPaste) head.append(el('span', {className: 'tag dup', textContent: '붙여넣은 내용에 두 번 이상 있는 번호'}));
  const guess = el('span', {className: 'tag', textContent: '추정'});
  const ok = el('button', {type: 'button', className: 'small', textContent: '맞음'});
  ok.setAttribute('aria-label', r.no + ' 추정이 맞음');
  head.append(guess, ok);

  const work = el('div', {}, '작업내용: ');
  work.append(r.work || el('span', {className: 'need', textContent: NEED}));
  if (r.src) work.append(el('span', {className: 'sub', textContent: ` (출처: ${r.src})`}));

  const field = (name, label, props) => {
    const input = el('input', {value: r[name], ...props});
    const mark = () => input.classList.toggle('empty', name === 'date' ? !goodDate(input.value) : !input.value.trim());
    input.oninput = () => { r[name] = r.edited[name] = input.value; mark(); summarize(); };
    mark();
    return el('label', {}, label, input);
  };
  const gubun = el('select'), detail = el('select');
  const slotBox = el('span', {className: 'fields'});
  const preview = el('p', {className: 'preview'});

  const names = [...new Set(refs.map(x => x.gubun))];
  gubun.append(new Option('선택', ''), ...names.map((g, i) => new Option(g || '(빈 구분)', i)));

  const drawDetail = () => {
    gubun.value = r.gubun === null ? '' : names.indexOf(r.gubun);
    const mine = refs.map((x, i) => [x, i]).filter(([x]) => x.gubun === r.gubun);
    detail.replaceChildren(new Option('선택', ''), ...mine.map(([x, i]) => {
      const many = mine.filter(([y]) => y.detail === x.detail).length > 1;
      return new Option((x.detail || '(빈 세부내용)') + (many ? ` | ${x.template || '(빈 작업내용)'}` : ''), i);
    }));
    detail.value = r.ref ? refs.findIndex(x => sameRef(x, r.ref)) : '';
  };
  const drawMarks = () => {
    guess.hidden = ok.hidden = !(r.ref && r.unsure);
    gubun.classList.toggle('empty', r.gubun === null);
    detail.classList.toggle('empty', !r.ref);
  };
  const drawPreview = () => {
    preview.replaceChildren('작업내용 결과: ');
    if (!r.ref || !r.ref.template) {
      preview.append(el('span', {className: 'need', textContent: NEED}));
      return;
    }
    const v = slotValues(r);
    r.parts.forEach((p, i) => {
      preview.append(p);
      if (i < v.length) preview.append(v[i] || el('span', {className: 'need', textContent: r.slots[i].marker}));
    });
  };
  const drawSlots = () => {
    const keys = slotKeys(r);
    slotBox.replaceChildren(...(r.ref ? r.slots : []).map((s, i) => {
      const many = keys.filter(k => k.startsWith(s.kind)).length > 1;
      const name = KIND[s.kind] + (many ? ' ' + keys[i].slice(s.kind.length) : '');
      if (s.kind === 'infra') return el('span', {className: 'fixed'}, name + ' (고정)', el('b', {textContent: s.marker}));
      const input = el('input', {type: 'text', maxLength: 500, placeholder: s.marker, value: keys[i] in r.typed ? r.typed[keys[i]] : r.values[i]});
      const mark = () => input.classList.toggle('empty', !input.value.trim());
      input.oninput = () => { r.typed[keys[i]] = input.value; mark(); drawPreview(); summarize(); };
      mark();
      return el('label', {}, name, input);
    }));
    drawPreview();
  };

  ok.onclick = () => { r.unsure = false; r.ok = true; drawMarks(); summarize(); detail.focus(); };
  gubun.onchange = () => {
    r.seq++;
    r.chosen = true;
    r.gubun = gubun.value === '' ? null : names[gubun.value];
    r.ref = null;
    r.unsure = false;
    drawDetail(); drawMarks(); drawSlots(); summarize();
  };
  detail.onchange = async () => {
    const seq = ++r.seq, ref = detail.value === '' ? null : refs[detail.value];
    r.chosen = true;
    r.unsure = false;
    if (ref) {
      choosing++;
      lockButtons();
      try {
        const out = await api('slots', {work: r.work, template: ref.template});
        if (seq !== r.seq) return;
        Object.assign(r, out);
      } catch (e) {
        if (seq !== r.seq) return;
        drawDetail(); // 고르기 전으로 되돌린다
        say($('#genMsg'), e.message, true);
        return;
      } finally {
        choosing--;
        lockButtons();
      }
    }
    r.ref = ref;
    drawMarks(); drawSlots(); summarize();
  };

  drawDetail(); drawMarks(); drawSlots();
  const box = el('div', {className: 'row'}, head, work);
  if (r.title) box.append(el('div', {className: 'sub', textContent: '제목: ' + r.title}));
  box.append(el('div', {className: 'fields'},
    field('date', '날짜', {type: 'date', min: '1905-01-01', max: '9999-12-31'}),
    el('label', {}, '구분', gubun), el('label', {}, '세부내용', detail), slotBox,
    field('user', '요청자', {type: 'text', maxLength: 200, placeholder: NEED}),
    field('dept', '부서', {type: 'text', maxLength: 200, placeholder: NEED})), preview);
  return box;
}

function summarize() {
  let need = 0, oo = 0, unsure = 0;
  for (const r of rows) {
    const noCell = !goodDate(r.date) || !r.user.trim() || !r.dept.trim() || r.gubun === null || !r.ref || !r.ref.detail || !r.ref.template;
    if (noCell) need++;
    if (r.ref && slotValues(r).some((v, i) => !v && r.slots[i].kind !== 'infra')) oo++;
    if (r.ref && r.unsure) unsure++;
  }
  $('#summary').textContent = rows.length
    ? `전체 ${rows.length}건 중 확인 필요 ${need}건, OO가 남은 행 ${oo}건, 추정 ${unsure}건. 이대로 만들어도 되며 해당 칸은 노란색으로 표시합니다.` : '';
}

$('#generate').onclick = async () => {
  $('#result').hidden = true;
  const body = {rows: rows.map(r => ({date: goodDate(r.date) ? r.date : '', no: r.no, user: r.user, dept: r.dept, work: r.work,
    gubun: r.gubun || '', ref: r.ref, values: r.ref ? slotValues(r) : [], unsure: r.unsure}))};
  const out = await slow($('#genMsg'), '엑셀을 만드는 중입니다', () => api('generate', body));
  if (!out) return;
  $('#outName').textContent = out.name;
  $('#outNote').textContent = out.warning || `확인한 ${out.learned}건을 다음 제안에 씁니다.`;
  say($('#openMsg'), '');
  $('#result').hidden = false;
  $('#result').scrollIntoView({block: 'nearest'});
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

// ---------- 시작과 종료 ----------

function fatal(text) {
  $('#fatal').textContent = text;
  $('#fatal').hidden = !text;
}
const beat = () => api('heartbeat', {}).then(() => fatal(''), e => fatal(e.message));
setInterval(beat, 5000);
addEventListener('pageshow', beat);
addEventListener('pagehide', () => { api('closing', {}, {keepalive: true}).catch(() => {}); });
// 잠금을 쥔 화면은 브라우저가 재우지 않는다. 오래 뒤에 두어도 입력이 남는다.
if (navigator.locks) navigator.locks.request('worklog-open', {mode: 'shared'}, () => new Promise(() => {}));

api('state').then(showState, e => fatal(e.message));
