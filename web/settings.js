'use strict';
// 설정 화면. 파일에서 가져온 글을 포함해 바깥 글은 textContent 와 value 로만 넣는다.
// app.js 의 TOKEN, el, rows, rebuild 를 쓴다. 이름이 겹치지 않게 모두 이 안에 둔다.
const Settings = (() => {
  const $ = id => document.getElementById('st-' + id);
  const h = (tag, cls, text) => {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text != null) e.textContent = text;
    return e;
  };
  const NAMES = {rules: '조건별 점수 규칙', weights: '단어 가중치', ignore: '제외 단어', infra: '인프라구분', phrases: '직접 지정 문구', time: '처리시간 함수와 목표 시간'};
  const MAX_FILE = 1 << 20;

  let cur = null;          // 서버가 확인해 준 설정과 번호(rev), 백업 여부, 기준표 수, 없는 항목
  let items = [];          // 기준표의 {gubun, detail}. detail 이 빈 글이면 구분 전체
  let queue = Promise.resolve();
  let conflict = false;
  let openFp = '';         // 설정을 열었을 때 점수에 영향이 있는 값
  let opener = null;
  let saved = {y: 0, grid: 0};
  let words = [];          // 규칙을 만드는 중인 문자열
  let ruleEls = [];
  let textKey = '';        // 마지막으로 시험한 글의 지문(서버가 준다). 빈 글이면 ''
  let testSeq = 0, testTimer = 0, inputTimer = {};
  let pendingFile = null, pendingInfo = null;

  const plain = c => structuredClone({target: c.target, timeFormula: c.timeFormula, infra: c.infra, phrases: c.phrases, weights: c.weights,
    rules: c.rules, ignore: c.ignore, usePhrases: c.usePhrases, useHistory: c.useHistory, local: c.local});
  // 목록·점수에 영향이 있는 값. 이 값이 바뀌었으면 돌아갈 때 행을 다시 제안한다.
  const fingerprint = c => JSON.stringify([c.rules, c.weights, c.ignore, c.target, c.timeFormula, c.local]);
  // 모든 상세 내용의 점수에 영향이 있는 값. 바꾸기 전에 다른 글의 변화를 본다.
  const shared = c => JSON.stringify([c.rules, c.weights, c.ignore]);

  // ---------- 서버 ----------

  async function call(path, body, raw) {
    let r;
    try {
      r = await fetch('/api/' + path, {method: body === undefined ? 'GET' : 'POST',
        headers: {'X-Token': TOKEN, 'Content-Type': raw ? 'application/octet-stream' : 'application/json'},
        body: body === undefined ? undefined : raw ? body : JSON.stringify(body)});
    } catch {
      return {ok: false, status: 0, data: {error: '프로그램과 연결이 끊겼습니다. 프로그램을 다시 실행하세요.'}};
    }
    const data = await r.json().catch(() => ({}));
    if (!r.ok && !data.error) data.error = '요청을 처리하지 못했습니다.';
    return {ok: r.ok, status: r.status, data};
  }

  const clock = () => new Date().toLocaleTimeString('ko-KR');
  function status(text, kind) {
    const s = $('save');
    s.textContent = text;
    s.className = 'savestate' + (kind ? ' ' + kind : '');
  }
  function showErr(field, msg) {
    for (const p of document.querySelectorAll('#settingsView [data-err]')) p.textContent = p.dataset.err === field ? msg : p.textContent;
  }
  function clearErr(field) { showErr(field, ''); }
  function clearAllErr() { for (const p of document.querySelectorAll('#settingsView [data-err]')) p.textContent = ''; $('saveErr').textContent = ''; }

  function setConflict(msg) {
    conflict = true;
    $('conflictMsg').textContent = msg;
    $('conflict').hidden = false;
    status('저장 실패', 'bad');
  }

  function accept(out) {
    cur = out;
    cur.unknown = cur.unknown || [];
  }

  // 순서대로 하나씩 보낸다. fn 은 서버가 확인해 준 마지막 설정의 복사본을 바꾼다.
  // 거절되면 화면의 값은 그대로 두고(입력한 글이 남는다) 오류를 그 카드에 보인다. 성공하면 true.
  function mutate(fn, field) {
    const p = queue.then(async () => {
      if (conflict || !cur) return false;
      const next = plain(cur);
      fn(next);
      let r = null, others = 0;
      if (shared(next) !== shared(cur)) {
        status('다른 상세 내용의 변화 확인 중…', 'busy');
        r = await call('settings/impact', {settings: next, text: $('text').value, numbers: openNumbers()});
        if (r.ok) {
          if (r.data.pickCount && !await askImpact(r.data)) { clearErr(field); status('취소했습니다. 바뀐 것이 없습니다'); return false; }
          others = r.data.pickCount + r.data.scoreOnly;
        }
      }
      if (!r || r.ok) {
        status('저장 중…', 'busy');
        r = await call('settings', {...next, rev: cur.rev});
      }
      if (r.ok) {
        accept(r.data);
        clearErr(field);
        $('saveErr').textContent = '';
        status('저장됨 ' + clock() + (others ? ` · 다른 글 ${others}건의 점수도 바뀜` : ''));
        render();
        scheduleTest();
        return true;
      }
      if (r.status === 409) { setConflict(r.data.error); return false; }
      status('저장 실패', 'bad');
      if (r.status === 400 && r.data.field) showErr(r.data.field, r.data.error);
      else if (field) showErr(field, r.data.error);
      else $('saveErr').textContent = r.data.error;
      return false;
    });
    queue = p.catch(() => {});
    return p;
  }

  // 지금 표에서 자동으로 고른 행의 번호. 직접 고른 행은 설정이 바뀌어도 그대로라 뺀다.
  const openNumbers = () => typeof rows === 'undefined' ? [] : [...new Set(rows.filter(r => !r.manual && r.found && !r.edited.ref).map(r => r.no))];

  // 선택이 바뀌는 글을 보여 주고 저장할지 묻는다. 닫거나 Esc 를 누르면 false.
  function askImpact(d) {
    const FROM = {row: '지금 표', learned: '확인한 작업', past: '과거 기록'};
    const pick = (name, unsure) => (name || '맞는 항목 없음') + (unsure ? ' (추정)' : '');
    $('imMsg').textContent = `이대로 저장하면 다른 글 ${d.pickCount}건의 선택이 달라집니다.` + (d.scoreOnly ? ` 선택은 같고 점수만 바뀌는 글은 ${d.scoreOnly}건입니다.` : '');
    $('imList').replaceChildren(...d.picks.map(p => {
      const e = h('div', 'im');
      e.append(h('div', 'note', FROM[p.from] + (p.name ? ' ' + p.name : '') + ' · ' + p.text), h('span', '', pick(p.before, p.beforeUnsure) + ' → '), h('b', '', pick(p.after, p.afterUnsure)));
      return e;
    }));
    $('imNote').textContent = (d.pickCount > d.picks.length ? `앞의 ${d.picks.length}건만 보입니다. ` : '') + (d.skipped ? `영향을 받는 과거 기록 중 오래된 ${d.skipped}건은 확인하지 못했습니다. ` : '')
      + "가중치는 '테스트 중인 상세 내용에만'으로 추가하면 다른 글이 바뀌지 않습니다.";
    const dlg = $('dImpact');
    opener = document.activeElement;
    return new Promise(done => {
      let yes = false;
      $('imOk').onclick = () => { yes = true; dlg.close(); };
      dlg.addEventListener('close', () => done(yes), {once: true});
      dlg.showModal();
    });
  }

  // 지문이 key 인 글의 가중치를 바꾼다. 비면 그 글의 기록을 없앤다. 다른 글의 값은 건드리지 않는다.
  function setLocal(n, key, change) {
    const old = n.local.find(l => l.key === key), weights = change(old ? old.weights : []);
    n.local = n.local.filter(l => l.key !== key);
    if (weights.length) n.local.push({key, weights, at: new Date().toLocaleDateString('sv-SE')});
  }

  // 지금까지 보낸 저장이 모두 끝나기를 기다린다.
  const settle = () => queue;

  async function load() {
    const [c, st] = await Promise.all([call('settings'), call('state')]);
    if (!c.ok) { status('불러오지 못했습니다', 'bad'); $('saveErr').textContent = c.data.error; return false; }
    accept(c.data);
    const refs = st.ok ? st.data.refs : [];
    const seen = new Set();
    items = [];
    for (const r of refs) {
      const k = r.gubun + '\u0000' + r.detail;
      if (!seen.has(k)) { seen.add(k); items.push({gubun: r.gubun, detail: r.detail}); }
    }
    conflict = false;
    $('conflict').hidden = true;
    clearAllErr();
    return true;
  }

  // ---------- 그리기 ----------

  function toast(msg) {
    const t = $('toast');
    t.textContent = msg;
    t.classList.add('on');
    clearTimeout(toast.t);
    toast.t = setTimeout(() => t.classList.remove('on'), 2600 + msg.length * 50);
  }

  function chips(id, list, text, remove) {
    const box = $(id);
    box.replaceChildren();
    if (!list.length) box.append(h('span', 'note', '없음'));
    for (const v of list) {
      const c = h('span', 'chip', text(v)), x = h('button', '', '×');
      x.type = 'button';
      x.setAttribute('aria-label', text(v) + ' 삭제');
      x.onclick = () => remove(v);
      c.append(x);
      box.append(c);
    }
  }

  const itemName = r => r.gubun + ' · ' + (r.detail || '구분 전체');
  const same = (a, b) => JSON.stringify(a) === JSON.stringify(b);

  function sentence(r) {
    const s = h('div', 'say');
    s.append('만약 ');
    r.words.forEach((w, i) => {
      if (i) s.append(r.mode === 'all' ? ' 그리고 ' : ' 또는 ');
      s.append(h('span', 'w', w));
    });
    s.append(' 글자가 있으면 → ', h('span', 'item', itemName(r)), ' ', h('span', 'pt ' + (r.points < 0 ? 'minus' : 'plus'), Math.abs(r.points) + '점 ' + (r.points < 0 ? '감소' : '증가')));
    return s;
  }

  function renderRules() {
    const box = $('rules');
    ruleEls = [];
    const frag = document.createDocumentFragment();
    if (!cur.rules.length) frag.append(h('p', 'note', '규칙이 없습니다. 아래에서 추가하세요.'));
    cur.rules.forEach((r, i) => {
      const d = h('div', 'rule' + (r.on ? '' : ' off')), sw = h('span', 'sw'), c = h('input'), x = h('button', '', '삭제');
      c.type = 'checkbox';
      c.checked = r.on;
      c.setAttribute('aria-label', '규칙 사용');
      c.onchange = async () => {
        const ok = await mutate(n => { const k = n.rules.find(y => same(y, r)); if (k) k.on = c.checked; }, 'rules');
        if (!ok) c.checked = r.on;
      };
      sw.append(c, h('i'));
      x.type = 'button';
      x.onclick = () => mutate(n => { const k = n.rules.findIndex(y => same(y, r)); if (k >= 0) n.rules.splice(k, 1); }, 'rules');
      const say = sentence(r);
      if (cur.refCount > 0 && cur.unknown.includes(i)) say.append(h('span', 'unk', '기준표에 없는 항목'));
      d.append(sw, say, x);
      frag.append(d);
      ruleEls.push(d);
    });
    box.replaceChildren(frag);
  }

  function renderItems() {
    const sel = $('item'), keep = sel.value;
    sel.replaceChildren();
    const none = cur.refCount === 0 && items.length === 0;
    $('noRef').hidden = !none;
    $('addRule').disabled = none;
    sel.disabled = none;
    if (none) { sel.append(new Option('기준표를 읽어야 고를 수 있습니다', '')); return; }
    // 구분마다 '구분 전체' 줄 다음에 세부내용 줄을 둔다
    const byG = new Map();
    items.forEach((it, i) => { if (!byG.has(it.gubun)) byG.set(it.gubun, []); byG.get(it.gubun).push(i); });
    for (const [g, idx] of byG) {
      sel.append(new Option(g + ' · 구분 전체', 'g' + idx[0]));
      for (const i of idx) sel.append(new Option(g + ' · ' + items[i].detail, 'p' + i));
    }
    if ([...sel.options].some(o => o.value === keep)) sel.value = keep;
  }

  const weightText = v => v.word + ' ×' + v.value;
  function renderLocal() {
    const mine = cur.local.find(l => l.key === textKey), rest = cur.local.filter(l => l !== mine);
    chips('lweights', mine ? mine.weights : [], weightText, v => { const key = mine.key; mutate(n => setLocal(n, key, ws => ws.filter(w => w.word !== v.word)), 'weights'); });
    $('others').hidden = !rest.length;
    $('others').querySelector('summary').textContent = `다른 상세 내용에만 쓰는 가중치 ${rest.length}건`;
    $('otherList').replaceChildren(...rest.map(l => {
      const row = h('div', 'line'), x = h('button', '', '삭제');
      x.type = 'button';
      x.onclick = () => mutate(n => setLocal(n, l.key, () => []), 'weights');
      row.append(h('span', '', l.weights.map(weightText).join(', ') + (l.at ? ' · ' + l.at + ' 저장' : '')), x);
      return row;
    }));
  }

  function render() {
    renderRules();
    chips('newWords', words, v => v, v => { words = words.filter(w => w !== v); render(); });
    renderLocal();
    chips('weights', cur.weights, v => v.word + ' ×' + v.value, v => mutate(n => { n.weights = n.weights.filter(w => w.word !== v.word); }, 'weights'));
    chips('ignore', cur.ignore, v => v, v => mutate(n => { n.ignore = n.ignore.filter(w => w !== v); }, 'ignore'));
    chips('infra', cur.infra, v => v, v => mutate(n => { n.infra = n.infra.filter(w => w !== v); }, 'infra'));
    chips('phrase', cur.phrases, v => v, v => mutate(n => { n.phrases = n.phrases.filter(w => w !== v); }, 'phrases'));
    $('usePhrases').checked = cur.usePhrases;
    $('useHistory').checked = cur.useHistory;
    if (document.activeElement !== $('target')) $('target').value = cur.target;
    if (document.activeElement !== $('fn')) $('fn').value = cur.timeFormula;
    $('undo').hidden = !cur.hasBackup;
    renderItems();
  }

  // ---------- 점수 시험 ----------

  function scheduleTest() {
    clearTimeout(testTimer);
    testTimer = setTimeout(runTest, 200);
  }

  async function runTest() {
    if (!cur) return;
    const mine = ++testSeq;
    const r = await call('settings/test', {settings: plain(cur), text: $('text').value});
    if (mine !== testSeq) return; // 늦게 온 답은 버린다
    const note = $('testNote');
    if (!r.ok) { note.textContent = r.data.error; return; }
    const d = r.data;
    if (textKey !== d.key) { textKey = d.key; renderLocal(); }
    ruleEls.forEach((e, i) => e.classList.toggle('hit', !!d.matched[i]));
    note.textContent = d.ready ? (d.histError || '') : '과거 기록을 준비하는 중입니다. 준비되는 동안은 기준표만으로 점수를 냅니다.';
    const box = $('res');
    box.replaceChildren();
    if (d.refCount === 0) {
      box.append(h('p', 'note', '기준표를 읽지 않아 점수를 낼 수 없습니다. 설정을 닫고 맨 위 \'1 파일\'에서 기준표를 읽으세요.'));
      $('pick').className = 'pick unsure';
      $('pick').textContent = '기준표가 없습니다';
      return;
    }
    d.candidates.slice(0, 4).forEach((o, i) => {
      const row = h('div', 'sres' + (i === 0 && o.points ? ' top' : '')), bar = h('div', 'sbar'), fill = h('i');
      fill.style.width = o.points + '%';
      bar.append(fill);
      row.append(h('span', '', o.gubun + ' · ' + o.detail), bar, h('b', '', o.points + '점'));
      if (o.why.length) row.append(h('div', 'why', '원래 ' + o.base + '점 · ' + o.why.map(w => w.words.join('/') + ' 규칙 ' + (w.points > 0 ? '+' : '') + w.points).join(' · ')));
      box.append(row);
    });
    const p = $('pick'), s = d.suggestion, top = d.candidates[s.row >= 0 ? d.candidates.findIndex(c => c.row === s.row) : 0];
    p.className = 'pick' + (s.row < 0 || s.unsure ? ' unsure' : '');
    p.textContent = s.row < 0 || !top ? '맞는 항목이 없어 직접 골라야 합니다.'
      : s.unsure ? `${top.gubun} · ${top.detail} 선택 · 점수가 비슷해 '추정'으로 표시` : `${top.gubun} · ${top.detail} 자동 선택`;
  }

  // ---------- 입력 ----------

  const lower = s => s.toLowerCase();

  function takeWord() {
    const v = $('word').value.trim();
    if (v && !words.some(w => lower(w) === lower(v))) words.push(v);
    $('word').value = '';
  }

  // 글을 쓰는 칸에서 Enter(한글 조합 중이 아닐 때)로 추가 버튼을 누른다.
  function enterClicks(input, button) {
    input.addEventListener('keydown', e => { if (e.key === 'Enter' && !e.isComposing && e.keyCode !== 229) { e.preventDefault(); button.click(); } });
  }

  // 목록에 한 줄을 더한다. 거절되면 입력한 글을 지우지 않는다.
  function listAdder(btn, input, field, add) {
    const go = async () => {
      const v = $(input).value.trim();
      if (!v) return;
      if (await mutate(n => add(n, v), field)) { $(input).value = ''; $(input).focus(); }
    };
    $(btn).onclick = go;
    enterClicks($(input), $(btn));
  }

  const dup = (list, v) => list.some(x => lower(x) === lower(v));

  function wire() {
    $('addWord').onclick = () => { takeWord(); render(); $('word').focus(); };
    enterClicks($('word'), $('addWord'));
    $('addRule').onclick = async () => {
      takeWord();
      const n = Number($('pts').value), err = $('ruleErr'), sel = $('item').value;
      err.textContent = !words.length ? '찾을 문자열을 하나 이상 넣으세요.' : !(n >= 1 && n <= 100) ? '점수는 1부터 100까지 넣으세요.' : !sel ? '항목을 고르세요.' : '';
      if (err.textContent) { render(); return; }
      const it = items[Number(sel.slice(1))], whole = sel[0] === 'g', list = words.slice();
      const ok = await mutate(nx => nx.rules.push({on: true, words: list, mode: $('mode').value, gubun: it.gubun, detail: whole ? '' : it.detail,
        points: n * Number($('sign').value)}), 'rules');
      if (ok) { words = []; render(); toast('규칙을 추가했습니다'); }
    };
    listAdder('addI', 'iWord', 'ignore', (n, v) => { if (!dup(n.ignore, v)) n.ignore.push(v); });
    listAdder('addF', 'fWord', 'infra', (n, v) => { if (!dup(n.infra, v)) n.infra.push(v); });
    listAdder('addP', 'pWord', 'phrases', (n, v) => { if (!dup(n.phrases, v)) n.phrases.push(v); });
    const withWeight = (list, v, value) => [...list.filter(x => lower(x.word) !== lower(v)), {word: v, value}];
    const addWeight = async () => {
      const v = $('wWord').value.trim(), value = Math.max(0.1, Math.min(10, Number($('wVal').value) || 1)), text = $('text').value;
      if (!v) return;
      let change = n => { n.weights = withWeight(n.weights, v, value); };
      if ($('wScope').value === 'one') {
        if (!text.trim()) { showErr('weights', '3번 칸에 테스트할 상세 내용을 먼저 넣으세요.'); return; }
        const r = await call('settings/test', {settings: plain(cur), text}); // 화면의 지문은 늦게 바뀔 수 있어 지금 글로 다시 묻는다
        if (!r.ok) { showErr('weights', r.data.error); return; }
        change = n => setLocal(n, r.data.key, ws => withWeight(ws, v, value));
      }
      const ok = await mutate(change, 'weights');
      $('wScope').value = 'one'; // 전체 적용은 한 번만. 다음 조정이 실수로 다른 글까지 바꾸지 않게 한다
      if (ok) { $('wWord').value = ''; $('wWord').focus(); }
    };
    $('addW').onclick = addWeight;
    enterClicks($('wWord'), $('addW'));
    for (const [id, key] of [['usePhrases', 'usePhrases'], ['useHistory', 'useHistory']]) {
      $(id).onchange = async () => {
        const v = $(id).checked;
        if (!await mutate(n => { n[key] = v; }, 'phrases')) $(id).checked = cur[key];
      };
    }
    // 숫자와 함수는 입력을 멈추면(또는 칸을 벗어나면) 저장한다. 거절되어도 친 글은 그대로 남는다.
    const field = (id, apply) => {
      const send = () => { clearTimeout(inputTimer[id]); mutate(apply, 'time'); };
      $(id).addEventListener('input', () => { clearTimeout(inputTimer[id]); inputTimer[id] = setTimeout(send, 700); });
      $(id).addEventListener('change', send);
    };
    field('target', n => { n.target = Math.round(Number($('target').value)); });
    field('fn', n => { n.timeFormula = $('fn').value; });
    $('text').addEventListener('input', scheduleTest);

    $('reload').onclick = async () => {
      if (await load()) { render(); scheduleTest(); status('불러왔습니다 ' + clock()); }
    };
    $('back').onclick = close;
    document.getElementById('openSettings').onclick = open;

    for (const b of document.querySelectorAll('#settingsView [data-close]')) b.onclick = () => b.closest('dialog').close();
    for (const d of document.querySelectorAll('#settingsView dialog')) d.addEventListener('close', () => { if (opener) opener.focus(); });

    $('exp').onclick = openExport;
    $('doExp').onclick = doExport;
    $('imp').onclick = () => { opener = $('imp'); $('file').click(); };
    $('file').onchange = pickFile;
    $('doImp').onclick = doImport;
    for (const r of document.querySelectorAll('input[name=st-how]')) r.onchange = showImpState;
    $('undo').onclick = () => { opener = $('undo'); $('undoErr').textContent = ''; $('dUndo').showModal(); };
    $('doUndo').onclick = doUndo;
  }

  // ---------- 내보내기 ----------

  function openExport() {
    opener = $('exp');
    $('expErr').textContent = '';
    const box = $('parts');
    box.replaceChildren();
    for (const [k, name] of Object.entries(NAMES)) {
      const label = h('label', 'ck'), c = h('input');
      c.type = 'checkbox';
      c.checked = true;
      c.value = k;
      const n = k === 'time' ? null : (k === 'phrases' ? cur.phrases : cur[k]).length;
      label.append(c, name + (n == null ? '' : ` (${n}개)`) + (k === 'phrases' ? ' · 자동완성 스위치 포함' : ''));
      box.append(label);
    }
    $('dExp').showModal();
  }

  async function doExport() {
    const parts = [...$('parts').querySelectorAll('input:checked')].map(c => c.value);
    if (!parts.length) { $('expErr').textContent = '내보낼 항목을 하나 이상 고르세요.'; return; }
    await settle();
    const r = await call('settings/export', {parts});
    if (!r.ok) { $('expErr').textContent = r.data.error; return; }
    const a = h('a');
    a.href = URL.createObjectURL(new Blob([r.data.content], {type: 'application/json'}));
    a.download = r.data.name;
    document.body.append(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(a.href), 1000);
    $('dExp').close();
    toast(r.data.name + ' 을 저장했습니다');
  }

  // ---------- 가져오기 ----------

  async function pickFile(e) {
    const f = e.target.files[0];
    e.target.value = '';
    if (!f) return;
    opener = $('imp');
    if (f.size > MAX_FILE) { toast('파일이 1MB보다 큽니다. 업무량 자동완성 설정 파일이 아닙니다'); return; }
    await settle();
    const r = await call('settings/import/preview', f, true); // 파일 그대로 보낸다. 글자 부호는 서버가 확인한다
    if (!r.ok) { toast(r.data.error); return; }
    pendingFile = f;
    pendingInfo = r.data;
    const box = $('impInfo');
    box.replaceChildren(h('p', 'note', f.name + '에 들어 있는 것'));
    const ul = h('ul');
    for (const p of r.data.parts) ul.append(h('li', '', `${p.name} ${p.count}개 (새로 ${p.add}개, 지금 ${p.have}개)`));
    const t = r.data.time;
    if (t) ul.append(h('li', '', `${NAMES.time}: 목표 ${t.target}분 (지금 ${t.curTarget}분)` + (t.formula ? ', 공통 함수 있음' : '')));
    box.append(ul);
    const hasFn = !!(t && t.formula);
    $('impFormula').hidden = !hasFn;
    $('impUseFn').checked = false;
    if (hasFn) $('impFn').textContent = t.formula;
    document.querySelector('input[name=st-how][value=merge]').checked = true;
    $('impErr').textContent = '';
    showImpState();
    $('dImp').showModal();
  }

  const how = () => document.querySelector('input[name=st-how]:checked').value;

  function showImpState() {
    const info = pendingInfo, replace = how() === 'replace';
    const msg = replace ? info.replaceError : info.mergeError;
    $('impErr').textContent = msg;
    $('doImp').disabled = !!msg;
    $('impFnNote').textContent = replace ? '선택하면 지금 공통 함수가 이 함수로 바뀝니다.' : '선택해도 지금 공통 함수가 비어 있을 때만 채웁니다. 목표 시간은 합치기에서는 바뀌지 않습니다.';
  }

  async function doImport() {
    const before = fingerprint(cur) + JSON.stringify([cur.infra, cur.phrases, cur.usePhrases, cur.useHistory]);
    $('doImp').disabled = true;
    const p = queue.then(async () => {
      if (conflict) return null;
      const q = `how=${how()}&formula=${$('impUseFn').checked && !$('impFormula').hidden ? 1 : 0}&rev=${cur.rev}`;
      return call('settings/import/apply?' + q, pendingFile, true);
    });
    queue = p.catch(() => {});
    const r = await p;
    $('doImp').disabled = false;
    if (!r) { $('dImp').close(); return; }
    if (r.status === 409) { $('dImp').close(); setConflict(r.data.error); return; }
    if (!r.ok) { $('impErr').textContent = r.data.error; return; }
    accept(r.data);
    status('저장됨 ' + clock());
    clearAllErr();
    render();
    scheduleTest();
    $('dImp').close();
    const after = fingerprint(cur) + JSON.stringify([cur.infra, cur.phrases, cur.usePhrases, cur.useHistory]);
    toast(before === after ? '새로 추가된 것이 없습니다' : '설정을 가져왔습니다. 되돌리려면 [가져오기 전으로 되돌리기]를 누르세요');
  }

  async function doUndo() {
    $('doUndo').disabled = true;
    const p = queue.then(() => conflict ? null : call('settings/import/undo', {rev: cur.rev}));
    queue = p.catch(() => {});
    const r = await p;
    $('doUndo').disabled = false;
    if (!r) { $('dUndo').close(); return; }
    if (r.status === 409) { $('dUndo').close(); setConflict(r.data.error); return; }
    if (!r.ok) { $('undoErr').textContent = r.data.error; return; }
    accept(r.data);
    status('저장됨 ' + clock());
    clearAllErr();
    render();
    scheduleTest();
    $('dUndo').close();
    toast('가져오기 전 설정으로 되돌렸습니다');
  }

  // ---------- 열고 닫기 ----------

  async function open() {
    opener = document.getElementById('openSettings');
    saved = {y: scrollY, grid: (document.querySelector('#mainView .scroll') || {}).scrollTop || 0};
    status('불러오는 중…', 'busy');
    if (!await load()) { return; }
    openFp = fingerprint(cur);
    $('wScope').value = 'one';
    document.getElementById('mainView').hidden = true;
    document.getElementById('settingsView').hidden = false;
    scrollTo(0, 0);
    status('저장됨');
    render();
    scheduleTest();
    $('back').focus();
  }

  // 돌아가면서 점수에 영향이 있는 설정이 바뀌었으면 행을 한 번만 다시 제안한다. 고친 행은 그대로 남는다.
  async function close() {
    clearTimeout(inputTimer.target);
    clearTimeout(inputTimer.fn);
    await settle();
    document.getElementById('settingsView').hidden = true;
    document.getElementById('mainView').hidden = false;
    scrollTo(0, saved.y);
    const g = document.querySelector('#mainView .scroll');
    if (g) g.scrollTop = saved.grid;
    document.getElementById('openSettings').focus();
    if (cur && fingerprint(cur) !== openFp) {
      openFp = fingerprint(cur);
      if (typeof rows !== 'undefined' && rows.length && typeof rebuild === 'function') rebuild();
    }
  }

  // 그리드 쪽에서 쓰는 것: 지금 설정(읽기 전용 복사본)과 열려 있는지
  const api = {
    get config() { return cur ? plain(cur) : null; },
    get isOpen() { return !document.getElementById('settingsView').hidden; },
    open, close,
    // 표에서 보던 상세 내용을 점수 테스트에 넣고 연다. 글이 표와 같아야 그 글에만 쓰는 가중치가 맞는다.
    async openWith(text) { $('text').value = text; await open(); if (api.isOpen) $('text').focus(); },
    async fetchConfig() { const r = await call('settings'); return r.ok ? r.data : null; },
  };

  wire();
  return api;
})();
