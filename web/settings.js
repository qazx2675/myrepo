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
  const NAMES = {rules: '조건별 점수 규칙', weights: '단어 가중치', ignore: '제외 단어', infra: '인프라구분', phrases: '직접 지정 문구', time: '날짜별 목표 시간', bundles: '묶음', follow: '아래 행 자동 추가', repeat: '반복 추가', hostRules: '호스트 이름 규칙', hostWorks: '호스트를 넣을 작업내용', infraRules: '인프라구분 규칙', skills: '/명령', uses: '묶음·인프라 사용 횟수', local: '한 글에만 쓰는 가중치·예외', learned: '확인해서 학습한 작업', features: '켜고 끈 자동 기능'};
  const MAX_FILE = 4 << 20;

  let cur = null;          // 서버가 확인해 준 설정과 번호(rev), 백업 여부, 기준표 수, 없는 항목
  let items = [];          // 기준표의 {gubun, detail}. detail 이 빈 글이면 구분 전체
  let baseRefs = [];       // 기준표 행. 자동 추가에서 작업내용을 고를 때 쓴다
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

  const plain = c => structuredClone({target: c.target, timeFormula: c.timeFormula, infra: c.infra, infraOnpremName: c.infraOnpremName, infraDefault: c.infraDefault, phrases: c.phrases, weights: c.weights,
    rules: c.rules, ignore: c.ignore, usePhrases: c.usePhrases, useHistory: c.useHistory, local: c.local, bundles: c.bundles || [], follow: c.follow || [], repeat: c.repeat || [], hostRules: c.hostRules || [], hostWorks: c.hostWorks || [], infraRules: c.infraRules || [], skills: c.skills || []});
  // 목록·점수에 영향이 있는 값. 이 값이 바뀌었으면 돌아갈 때 행을 다시 제안한다.
  const fingerprint = c => JSON.stringify([c.rules, c.weights, c.ignore, c.target, c.timeFormula, c.local, c.infraOnpremName, c.infraDefault]);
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
    for (const p of document.querySelectorAll('#settingsView [data-err]')) {
      if (p.dataset.err !== field) continue;
      p.textContent = msg;
      // 골라 보기로 가려진 묶음의 오류는 그 묶음을 보이게 한다
      const g = msg && p.closest('[data-group][hidden]');
      if (g) setFilter(g.dataset.group === 'rules' ? 'score' : g.dataset.group);
    }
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
    if (typeof applyConfig === 'function') applyConfig(cur);
  }

  // 순서대로 하나씩 보낸다. fn 은 서버가 확인해 준 마지막 설정의 복사본을 바꾼다.
  // 거절되면 화면의 값은 그대로 두고(입력한 글이 남는다) 오류를 그 카드에 보인다. 성공하면 true.
  // word 는 모든 상세 내용에 쓰는 가중치를 바꿀 때 그 단어다. 추천할 때 이 단어의 값을 맞춘다.
  function mutate(fn, field, word) {
    const p = queue.then(async () => {
      if (conflict || !cur) return false;
      let next = plain(cur), r = null, d = null;
      fn(next);
      if (shared(next) !== shared(cur)) {
        status('다른 상세 내용의 변화 확인 중…', 'busy');
        const ask = {settings: next, text: $('text').value, numbers: openNumbers(), word: word || '', marks: {}, all: {}};
        r = await call('settings/impact', ask);
        if (r.ok) {
          d = r.data;
          if (d.fresh) {
            d = await askImpact(ask, d);
            if (!d) { clearErr(field); status('취소했습니다. 가중치와 추천 결과가 그대로입니다'); return false; }
          }
          next = {...ask.settings, local: d.local}; // 확인 창에서 본 그대로 저장한다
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
        const more = d ? [d.applied && `새 항목 적용 ${d.applied}건`, d.kept && `예외로 유지 ${d.kept}건`, d.scoreOnly && `점수만 바뀜 ${d.scoreOnly}건`].filter(Boolean) : [];
        status('저장됨 ' + clock() + (more.length ? ' · 다른 글: ' + more.join(', ') : ''));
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

  // ---------- 저장 전 확인 ----------

  const button = (text, cls, onclick) => { const b = h('button', cls, text); b.type = 'button'; b.onclick = onclick; return b; };
  // '디스크'를, '메모리'를, '재부팅'을
  const josa = (w, a, b) => { const c = w.charCodeAt(w.length - 1) - 0xAC00; return `'${w}'` + (c >= 0 && c < 11172 && c % 28 ? a : b); };
  const eul = w => josa(w, '을', '를');
  const times = v => '×' + v + (/[036]$/.test(String(v)) ? '으로' : '로'); // ×3으로, ×2.1로

  // 글에서 바뀐 단어에 표시를 한다.
  function marked(text, list) {
    const e = h('span'), low = lower(text);
    for (let i = 0; i < text.length;) {
      let at = -1, len = 0;
      for (const w of list) {
        const k = low.indexOf(lower(w), i);
        if (k >= 0 && (at < 0 || k < at || k === at && w.length > len)) { at = k; len = w.length; }
      }
      if (at < 0 || low.length !== text.length) { e.append(text.slice(i)); break; }
      e.append(text.slice(i, at), h('mark', '', text.slice(at, at + len)));
      i = at + len;
    }
    return e;
  }

  function verdict(c) {
    const e = h('span');
    e.append(h('span', c.lockKept === c.locks ? 'ok' : 'no', `고정 ${c.lockKept}/${c.locks}건 유지`));
    if (c.apps) e.append(', ', h('span', c.appMoved === c.apps ? 'ok' : 'no', `적용 ${c.appMoved}/${c.apps}건 변경`));
    e.append(`, 체크하지 않은 글 중 ${c.except}건은 예외로 유지`);
    return e;
  }

  // 항목이 바뀌는 글마다 어떻게 할지 묻는다. 체크할 때마다 서버가 실제로 다시 채점한다.
  // 저장을 누르면 마지막 답을, 닫거나 Esc 를 누르면 null 을 준다. ask.settings 에는 조정한 가중치가 남는다.
  function askImpact(ask, first) {
    const FROM = {row: '', learned: '확인한 작업', past: '과거 기록'};
    const dlg = $('dImpact'), start = ask.settings.weights;
    let d = first, seq = 0;
    const adjust = set => {
      const ws = structuredClone(ask.settings.weights);
      for (const s of set) {
        const w = ws.find(x => lower(x.word) === lower(s.word));
        if (w) w.value = s.value; else ws.push({...s});
      }
      return ws;
    };
    const again = async () => {
      const mine = ++seq;
      $('imOk').disabled = true;
      $('imBusy').textContent = '다시 계산하는 중…';
      const r = await call('settings/impact', ask);
      if (mine !== seq) return; // 그 사이 다른 것을 체크했다
      $('imBusy').textContent = r.ok ? '' : r.data.error;
      if (!r.ok) return;
      d = r.data;
      draw();
      $('imOk').disabled = false;
    };
    const setWeights = ws => { ask.settings = {...ask.settings, weights: ws}; again(); };

    const name = (n, pts, unsure) => n ? `${n} ${pts}점${unsure ? ' (추정)' : ''}` : '맞는 항목 없음';
    const stepText = s => s.word ? `'${s.word}' ×${s.was} → ${times(s.now)} ${s.from}점 → ${s.to}점 (${s.to > s.from ? '+' : ''}${s.to - s.from})`
      : `규칙·제외 단어로 ${s.from}점 → ${s.to}점 (${s.to > s.from ? '+' : ''}${s.to - s.from})`;
    function card(p) {
      const e = h('div', 'im ' + p.mark), chg = h('div', 'chg'), why = h('div', 'imwhy'), ck = h('div', 'imck');
      const id = [FROM[p.from], p.name].filter(Boolean).join(' ');
      const t = h('div');
      t.append(h('b', '', id), p.frozen ? h('span', 'tagx', '지금 예외') : '', ' ', marked(p.text, d.changes.map(c => c.word)));
      if (p.changed) chg.append(h('s', '', name(p.before, p.beforePoints, p.beforeUnsure)), ' → ', h('b', '', name(p.after, p.afterPoints, p.afterUnsure)));
      else chg.append(name(p.after, p.afterPoints, p.afterUnsure) + ' 그대로 ', h('span', p.mark === 'app' ? 'no' : 'ok', p.mark === 'app' ? '이 값으로는 바뀌지 않습니다' : '바뀌지 않습니다'));
      for (const it of p.items) {
        const row = h('div', 'imbar'), bar = h('span', 't'), a = h('i'), b = h('u');
        a.style.width = Math.min(it.from, it.to) + '%';
        b.style.width = Math.max(0, it.to - it.from) + '%';
        bar.append(a, b);
        row.append(h('span', '', it.name), bar, h('span', '', it.from === it.to ? it.to + '점' : `${it.from} → ${it.to}점`));
        why.append(row);
      }
      for (const it of p.items) for (const s of it.steps) why.append(h('span', s.to > s.from ? 'up' : 'up down', `${it.name}: ${stepText(s)}`));
      if (p.changed && !p.items.some(it => it.steps.length)) why.append(h('span', 'note', '점수가 1점도 달라지지 않는 작은 차이로 순서가 바뀌었습니다.'));
      for (const [kind, text] of [['app', '새 항목 적용'], ['lock', '바뀌면 안 됨']]) {
        const l = h('label'), c = h('input');
        c.type = 'checkbox';
        c.id = 'im-' + kind + '-' + p.key;
        c.checked = p.mark === kind;
        c.onchange = () => {
          if (c.checked) ask.marks[p.key] = kind;
          else if (kind === 'app' && ask.all[p.from === 'row' ? 'row' : 'past']) ask.marks[p.key] = 'off';
          else delete ask.marks[p.key];
          const other = document.getElementById('im-' + (kind === 'app' ? 'lock' : 'app') + '-' + p.key);
          if (c.checked) other.checked = false;
          again();
        };
        l.append(c, text);
        ck.append(l);
      }
      e.append(t, chg, why, ck);
      return e;
    }
    function section(key, title, list, count) {
      const box = h('div', 'imsec'), head = h('div', 'imhead');
      head.append(h('h3', '', `${title} ${count}건`));
      if (count > 1) {
        head.append(button(ask.all[key] ? '모두 적용 취소' : '모두 새 항목 적용', '', () => {
          ask.all[key] = !ask.all[key];
          for (const p of list) if (ask.marks[p.key] === 'off') delete ask.marks[p.key];
          again();
        }));
      }
      box.append(head, ...list.map(card));
      if (!list.length) box.append(h('p', 'note', '항목이 바뀌는 글이 없습니다.'));
      const hidden = count - list.filter(p => p.changed).length;
      if (hidden > 0) box.append(h('p', 'note', `나머지 ${hidden}건은 보이지 않습니다. ${ask.all[key] ? '새 항목을 적용합니다.' : '예외로 두어 지금 항목을 유지합니다.'}`));
      return box;
    }
    function help() {
      const c = d.count, box = h('div', 'imhelp'), opts = h('div', 'imopts'), changed = JSON.stringify(ask.settings.weights) !== JSON.stringify(start);
      const undo = () => button('처음 넣은 값으로 되돌리기', '', () => setWeights(start));
      if (!c.locks) { if (changed) { box.append(undo()); return box; } return null; }
      const bad = c.locks - c.lockKept;
      if (!bad) {
        box.append(h('h3', '', '바뀌면 안 되는 글을 모두 지켰습니다'), verdict(c));
        if (changed) box.append(undo());
        return box;
      }
      box.append(h('h3', '', d.byValue || d.byWord ? '이렇게 조정하면 고정한 글이 바뀌지 않습니다' : '맞는 값을 찾지 못했습니다'), h('p', '', `지금 값으로는 고정한 ${c.locks}건 중 ${bad}건이 바뀝니다.`));
      const opt = (title, note, a, label) => {
        const o = h('div', 'imopt');
        o.append(h('b', '', title), note ? h('span', 'note', note) : '');
        if (a) o.append(verdict(a.count), button(label, 'main', () => setWeights(adjust(a.set))));
        opts.append(o);
      };
      box.append(opts);
      const w = ask.word, now = (ask.settings.weights.find(x => lower(x.word) === lower(w)) || {value: 1}).value;
      if (d.byValue) {
        const a = d.byValue, v = a.set[0].value;
        opt(`${eul(w)} ×${now} 대신 ${times(v)}`, a.hi > a.lo ? `×${a.lo}부터 ×${a.hi}까지 가능합니다.` : `×${v}만 가능합니다.`, a, `${times(v)} 맞추기`);
      } else if (w) opt(`'${w}' 값만으로는 맞출 수 없습니다`, d.late ? '시간 안에 모든 값을 확인하지 못했습니다.' : c.apps ? '적용할 글을 바꾸는 값이면 고정한 글도 함께 바뀝니다.' : '어떤 값으로도 고정한 글이 바뀝니다.');
      if (d.byWord) opt(`${w ? `${josa(w, '은', '는')} ×${now} 그대로 두고 ` : ''}${d.byWord.set.map(s => `${eul(s.word)} ${times(s.value)}`).join(', ')} 함께 올리기`, '고정한 글의 원래 항목을 받쳐 주는 단어입니다.', d.byWord, '함께 올리기');
      if (!d.byValue && !d.byWord) box.append(h('p', '', '이대로 저장하면 고정한 글도 그 글만 예외로 두어 지금 항목을 유지합니다.'));
      if (changed) box.append(undo());
      return box;
    }
    function draw() {
      const keep = document.activeElement && document.activeElement.id, list = $('imList'), y = list.scrollTop;
      const at = p => p.from === 'row' ? 'row' : 'past', past = d.pickCount - d.rowCount;
      $('imTitle').textContent = d.changes.map(c => `'${c.word}' ×${c.was} → ×${c.now}`).join(', ') || '다른 상세 내용의 항목이 바뀝니다';
      $('imMsg').textContent = `작성할 상세 내용 ${d.rowCount}건, 저장된 기록 ${past}건의 항목이 달라집니다.`
        + (d.scoreOnly ? ` 항목은 같고 점수만 바뀌는 글은 ${d.scoreOnly}건입니다${d.unsureOnly ? `(그중 ${d.unsureOnly}건은 추정 표시가 달라짐)` : ''}.` : '')
        + (d.skipped ? ` 영향을 받는 과거 기록 중 오래된 ${d.skipped}건은 확인하지 못했고 새 가중치를 따릅니다.` : '');
      const tip = help();
      $('imHelp').replaceChildren(...(tip ? [tip] : []));
      list.replaceChildren(section('row', '작성할 상세 내용', d.picks.filter(p => at(p) === 'row'), d.rowCount),
        section('past', '저장된 기록', d.picks.filter(p => at(p) === 'past'), past));
      const bad = d.count.locks - d.count.lockKept;
      $('imNote').replaceChildren(h('b', '', `${d.applied}건 적용`), `, ${d.kept}건 예외로 유지`, bad ? h('span', 'no', ` · 고정한 글 ${bad}건이 아직 바뀌는 값입니다`) : '');
      list.scrollTop = y;
      if (keep && keep.startsWith('im-') && document.getElementById(keep)) document.getElementById(keep).focus({preventScroll: true});
    }
    opener = document.activeElement;
    return new Promise(done => {
      let yes = false;
      $('imBusy').textContent = '';
      $('imOk').disabled = false;
      $('imOk').onclick = () => { yes = true; dlg.close(); };
      dlg.addEventListener('close', () => { seq++; done(yes ? d : null); }, {once: true});
      $('imList').scrollTop = 0;
      draw();
      dlg.showModal();
    });
  }

  // 지문이 key 인 글의 가중치를 바꾼다. 가중치도 예외도 없으면 그 글의 기록을 없앤다. 다른 글의 값은 건드리지 않는다.
  function setLocal(n, key, change) {
    const old = n.local.find(l => l.key === key) || {weights: []}, weights = change(old.weights);
    n.local = n.local.filter(l => l.key !== key);
    if (weights.length || old.base) n.local.push({...old, key, weights, at: new Date().toLocaleDateString('sv-SE')});
  }
  // 예외를 풀어 전체 설정을 따르게 한다. 그 글에만 정한 가중치는 남긴다.
  function unfreeze(n, hit) {
    n.local = n.local.filter(l => !hit(l) || l.weights.length).map(l => { if (!hit(l)) return l; const {base, ...rest} = l; return rest; });
  }

  // 지금까지 보낸 저장이 모두 끝나기를 기다린다.
  const settle = () => queue;

  async function load() {
    const [c, st] = await Promise.all([call('settings'), call('state')]);
    if (!c.ok) { status('불러오지 못했습니다', 'bad'); $('saveErr').textContent = c.data.error; return false; }
    accept(c.data);
    const refs = st.ok ? st.data.refs : [];
    baseRefs = refs;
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

  // '가르치기' 버튼이 만드는 모양이면 가르친 글로 본다. 따로 저장하는 값은 없다
  const isTaught = r => r.mode === 'all' && r.points === 100 && !!r.detail && r.words.length >= 1 && r.words.length <= 2;

  function renderRules() {
    const box = $('rules'), top = box.scrollTop;
    ruleEls = [];
    const part = (kind, title, empty) => {
      const d = h('div', 'sub');
      d.dataset.kind = kind;
      d.hidden = filter !== 'all' && filter !== kind; // 스크롤 자리를 되돌리기 전에 가려 둔다
      const none = h('p', 'note nil', empty);
      none.hidden = true; // applyFilter 가 비었을 때만 보인다. 늦게 숨기면 목록의 스크롤 자리가 밀린다
      d.append(h('h4', '', title), none);
      return d;
    };
    const taughtBox = part('taught', '가르친 글', '가르친 글이 없습니다. \'가르치기\'에 글을 붙여넣고 [이 항목이 맞음]을 누르면 여기에 쌓입니다.');
    const scoreBox = part('score', '점수 규칙', '점수 규칙이 없습니다. 아래에서 추가합니다.');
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
      if (isTaught(r)) say.append(h('span', 'tagx', '가르친 글'));
      if (mark && same(r, mark)) d.classList.add('new'); // 다시 그려도 칠이 남는다
      d.append(sw, say, x);
      (isTaught(r) ? taughtBox : scoreBox).append(d);
      ruleEls.push(d);
    });
    box.replaceChildren(taughtBox, scoreBox);
    box.scrollTop = top; // 켜고 끄거나 지워도 보던 자리를 지킨다
  }

  // ---------- 저장된 규칙 골라 보기 ----------

  let filter = 'all', mark = null, markTimer = null; // mark: 방금 더한 규칙

  function setFilter(f) {
    filter = f;
    $('rules').scrollTop = 0;
    applyFilter();
  }

  // 그리기는 늘 모두 하고 여기서는 가리기만 한다. 그래야 시험 결과의 표시 순서가 어긋나지 않는다
  function applyFilter() {
    const taught = cur.rules.filter(isTaught).length;
    const n = {taught, score: cur.rules.length - taught,
      weight: cur.weights.length + cur.local.reduce((a, l) => a + (l.weights.length || 1), 0), ignore: cur.ignore.length};
    n.all = n.taught + n.score + n.weight + n.ignore;
    for (const b of $('filters').children) {
      b.setAttribute('aria-pressed', String(b.dataset.f === filter));
      b.querySelector('b').textContent = n[b.dataset.f];
    }
    for (const g of document.querySelectorAll('#settingsView [data-group]')) {
      g.hidden = filter !== 'all' && (g.dataset.group === 'rules' ? filter !== 'taught' && filter !== 'score' : filter !== g.dataset.group);
    }
    for (const d of $('rules').children) {
      d.hidden = filter !== 'all' && filter !== d.dataset.kind;
      d.querySelector('.nil').hidden = !!n[d.dataset.kind];
    }
    for (const p of document.querySelectorAll('#settingsView [data-empty]')) p.hidden = filter !== p.dataset.empty || !!n[p.dataset.empty];
    $('build').hidden = filter === 'taught';
    $('taughtHint').hidden = filter !== 'taught' || !taught;
  }

  // 방금 더했거나 이미 있던 규칙을 목록 안에서 보이게 하고 잠깐 칠한다. 화면 전체는 움직이지 않는다
  function showRule(rule) {
    const at = cur.rules.reduce((a, x, i) => sameRule(x, rule) && (a < 0 || x.points === rule.points) ? i : a, -1);
    if (at < 0) return;
    const kind = isTaught(cur.rules[at]) ? 'taught' : 'score';
    if (filter !== 'all' && filter !== kind) setFilter(kind);
    for (const e of ruleEls) e.classList.remove('new');
    mark = cur.rules[at];
    clearTimeout(markTimer);
    markTimer = setTimeout(() => { mark = null; for (const e of ruleEls) e.classList.remove('new'); }, 4000);
    const el = ruleEls[at], list = $('rules');
    el.classList.add('new');
    list.scrollTop += el.getBoundingClientRect().top - list.getBoundingClientRect().top - (list.clientHeight - el.offsetHeight) / 2;
  }

  function renderOther() {
    const sel = $('otherItem'), keep = sel.value;
    sel.replaceChildren(new Option('항목을 고르세요', ''));
    items.forEach((it, i) => sel.append(new Option(it.gubun + ' · ' + it.detail, String(i))));
    sel.value = keep;
    if (sel.selectedIndex < 0) sel.value = '';
    $('teach').disabled = !items.length;
  }

  function renderItems() {
    renderOther();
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
    const mine = cur.local.find(l => l.key === textKey), rest = cur.local.filter(l => l !== mine), kept = rest.filter(l => l.base).length;
    chips('lweights', mine ? mine.weights : [], weightText, v => { const key = mine.key; mutate(n => setLocal(n, key, ws => ws.filter(w => w.word !== v.word)), 'weights'); });
    if (mine && mine.base) {
      if (!mine.weights.length) $('lweights').replaceChildren();
      $('lweights').append(h('span', 'tagx', '예외로 유지 중 · 모든 상세 내용의 설정을 따르지 않음'), button('예외 풀기', '', () => { const key = mine.key; mutate(n => unfreeze(n, l => l.key === key), 'weights'); }));
    }
    $('others').hidden = !rest.length;
    $('others').querySelector('summary').textContent = [rest.length - kept && `다른 상세 내용에만 쓰는 가중치 ${rest.length - kept}건`, kept && `예외로 유지하는 글 ${kept}건`].filter(Boolean).join(' · ');
    $('otherList').replaceChildren(...rest.slice(-100).reverse().map(l => {
      const row = h('div', 'line');
      row.append(h('span', '', [l.base && '예외로 유지', l.weights.map(weightText).join(', '), l.at && l.at + ' 저장'].filter(Boolean).join(' · ')),
        button('삭제', '', () => mutate(n => { n.local = n.local.filter(x => x.key !== l.key); }, 'weights')));
      return row;
    }));
    if (rest.length > 100) $('otherList').append(h('p', 'note', '최근 100건만 보입니다.'));
    if (kept) $('otherList').append(button(`예외 ${kept}건 모두 풀기`, '', () => {
      if (confirm(`예외로 유지하는 글 ${kept}건이 모든 상세 내용의 설정을 따르게 됩니다. 풀까요?`)) mutate(n => unfreeze(n, l => l.base && l.key !== (mine && mine.key)), 'weights');
    }));
  }

  // 고르는 값은 저장값(온프레미스는 On-Prem) 그대로 두고, 보이는 글만 설정의 표기로 바꾼다
  function renderDefault() {
    const vals = [...Pure.INFRA, ...cur.infra, ...(cur.infraRules || []).map(line => line.split('\t')[1] || ''), cur.infraDefault];
    const list = new Map(vals.filter(Boolean).map(v => [Pure.canonInfra(v), v]));
    $('fDef').replaceChildren(...[...list].map(([shown, v]) => { const o = h('option', '', shown); o.value = v; return o; }));
    $('fDef').value = list.get(Pure.canonInfra(cur.infraDefault));
  }

  function render() {
    renderRules();
    chips('newWords', words, v => v, v => { words = words.filter(w => w !== v); render(); });
    renderLocal();
    chips('weights', cur.weights, v => v.word + ' ×' + v.value, v => mutate(n => { n.weights = n.weights.filter(w => w.word !== v.word); }, 'weights', v.word));
    chips('hostRule', cur.hostRules || [], v => v, v => mutate(n => { n.hostRules = n.hostRules.filter(w => w !== v); }, 'hostRules'));
    for (const id of ['infraRule', 'infraRule4']) chips(id, cur.infraRules || [], v => v.replace(/\t(.*)/, (_, val) => ' → ' + Pure.canonInfra(val)), v => mutate(n => { n.infraRules = n.infraRules.filter(w => w !== v); }, 'infraRules'));
    chips('hostWork', cur.hostWorks || [], v => v, v => mutate(n => { n.hostWorks = n.hostWorks.filter(w => w !== v); }, 'hostWorks'));
    $('hWorks').replaceChildren(...[...new Set(baseRefs.map(x => x.template).filter(Boolean))].map(t => { const o = h('option'); o.value = t; return o; }));
    chips('ignore', cur.ignore, v => v, v => mutate(n => { n.ignore = n.ignore.filter(w => w !== v); }, 'ignore'));
    chips('infra', cur.infra, v => Pure.canonInfra(v), v => mutate(n => { n.infra = n.infra.filter(w => w !== v); }, 'infra'));
    chips('phrase', cur.phrases, v => v, v => mutate(n => { n.phrases = n.phrases.filter(w => w !== v); }, 'phrases'));
    $('usePhrases').checked = cur.usePhrases;
    $('useHistory').checked = cur.useHistory;
    if (document.activeElement !== $('target')) $('target').value = cur.target;
    if (document.activeElement !== $('fName')) $('fName').value = cur.infraOnpremName;
    renderDefault();
    applyFilter();
    $('undo').hidden = !cur.hasBackup;
    renderItems();
    renderBundles();
    renderAuto();
  }

  // ---------- 자동 추가 ----------
  // 항목은 Alt+↓ 나 누르면 열리는 목록에서 고른다. 저장 모양은 탭으로 나눈 한 줄이다.
  const pairLabel = (g, d) => g + ' · ' + d;
  const hasItem = (g, d) => items.some(x => x.detail && Grid.tight(x.gubun + x.detail) === Grid.tight(g + d));
  let comboPop = null, combo = null; // 열린 목록 {input, list, hi}

  function closeCombo() {
    if (!combo) return;
    const {input} = combo;
    combo = null;
    comboPop.hidden = true;
    input.value = input.picked ? pairLabel(input.picked.gubun, input.picked.detail) : '';
  }
  function paintCombo() {
    comboPop.querySelectorAll('.opt').forEach((o, i) => o.classList.toggle('hi', i === combo.hi));
    const on = comboPop.querySelector('.opt.hi');
    if (on) on.scrollIntoView({block: 'nearest'});
  }
  function openCombo(input, filter) {
    const toks = filter.toLowerCase().split(/\s+/).filter(Boolean);
    const list = items.filter(x => x.detail && toks.every(w => pairLabel(x.gubun, x.detail).toLowerCase().includes(w)));
    if (!comboPop) {
      comboPop = h('div', 'pop');
      comboPop.setAttribute('role', 'listbox');
      comboPop.addEventListener('mousedown', e => {
        e.preventDefault();
        const o = e.target.closest('.opt');
        if (o && combo) pickCombo(+o.dataset.k);
      });
      document.body.append(comboPop);
    }
    const cur = input.picked ? list.findIndex(x => x.gubun === input.picked.gubun && x.detail === input.picked.detail) : -1;
    combo = {input, list, hi: toks.length || cur < 0 ? 0 : cur};
    comboPop.replaceChildren(...(list.length ? list.map((x, i) => {
      const o = h('div', 'opt', pairLabel(x.gubun, x.detail));
      o.dataset.k = i;
      return o;
    }) : [h('div', 'sep', items.length ? '맞는 항목이 없습니다' : '기준표를 먼저 선택하세요')]));
    comboPop.hidden = false;
    const rc = input.getBoundingClientRect(), room = innerHeight - rc.bottom, down = room >= 220 || room >= rc.top;
    comboPop.style.left = rc.left + 'px';
    comboPop.style.minWidth = Math.max(260, rc.width) + 'px';
    comboPop.style.maxHeight = Math.max(140, Math.min(320, (down ? room : rc.top) - 12)) + 'px';
    comboPop.style.top = down ? rc.bottom + 2 + 'px' : 'auto';
    comboPop.style.bottom = down ? 'auto' : innerHeight - rc.top + 2 + 'px';
    paintCombo();
  }
  function pickCombo(i) {
    const {input, list} = combo, x = list[i];
    if (x) input.picked = {gubun: x.gubun, detail: x.detail};
    closeCombo();
    if (x && input.onpicked) input.onpicked();
  }
  function wireCombo(input) {
    input.onclick = () => { if (combo && combo.input === input) closeCombo(); else openCombo(input, ''); };
    input.oninput = () => openCombo(input, input.value);
    input.onblur = closeCombo;
    input.addEventListener('keydown', e => {
      if (e.isComposing || e.keyCode === 229) return;
      const open = combo && combo.input === input;
      if (!open) {
        if (e.key === 'F4' || e.key === 'ArrowDown') { e.preventDefault(); openCombo(input, ''); }
        return;
      }
      if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        e.preventDefault();
        combo.hi = Math.max(0, Math.min(combo.list.length - 1, combo.hi + (e.key === 'ArrowDown' ? 1 : -1)));
        paintCombo();
      } else if (e.key === 'Enter') { e.preventDefault(); pickCombo(combo.hi); }
      else if (e.key === 'Tab') pickCombo(combo.hi); // 고르고 다음 칸으로
      else if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); closeCombo(); }
    });
  }
  // 고른 항목의 작업내용 선택지
  function fillWorks(select, input) {
    const p = input.picked;
    const texts = p ? baseRefs.filter(x => x.gubun === p.gubun && x.detail === p.detail && x.template.trim()).map(x => x.template) : [];
    select.replaceChildren(Object.assign(h('option', '', '(기준표의 작업내용)'), {value: ''}),
      ...[...new Set(texts)].map(t => Object.assign(h('option', '', t), {value: t})));
  }

  function renderAuto() {
    const cellsOfLine = l => l.split('\t').map(v => v.trim());
    const table = (field, columns) => {
      const lines = cur[field] || [], box = $(field + 'List');
      let bad = 0;
      box.tBodies[0].replaceChildren(...lines.map(line => {
        const c = cellsOfLine(line), {cells, ok} = columns(c);
        if (!ok) bad++;
        const tr = h('tr', ok ? '' : 'miss'), del = h('td');
        for (const v of cells) tr.append(h('td', '', v));
        del.append(button('삭제', '', () => mutate(n => { n[field] = n[field].filter(x => x !== line); }, field)));
        tr.append(del);
        return tr;
      }));
      box.hidden = !lines.length;
      const note = $(field + 'Note');
      note.textContent = bad && items.length ? `기준표에 없는 항목이 든 ${bad}줄(빨간 줄)은 더하지 않습니다.` : '';
      note.hidden = !note.textContent;
    };
    table('follow', c => ({cells: [pairLabel(c[0], c[1]), pairLabel(c[2], c[3]), c[4] || ''], ok: !items.length || hasItem(c[0], c[1]) && hasItem(c[2], c[3])}));
    table('skills', c => ({cells: ['/' + c[0], pairLabel(c[1], c[2]), c[3] || ''], ok: !items.length || hasItem(c[1], c[2])}));
    table('repeat', c => ({cells: [c[0], pairLabel(c[1], c[2]), c[3] || ''], ok: !items.length || hasItem(c[1], c[2])}));
  }

  const addLine = async (field, line) => {
    if (!await mutate(n => { n[field] = [...(n[field] || []), line]; }, field)) return false;
    return true;
  };
  const showAutoErr = (field, msg) => { document.querySelector(`#settingsView [data-err="${field}"]`).textContent = msg; };

  async function addFollow() {
    const a = $('fromPick').picked, b = $('toPick').picked;
    if (!a || !b) { showAutoErr('follow', '기준 항목과 추가할 항목을 목록에서 고르세요.'); return; }
    const work = $('toWork').value;
    if (await addLine('follow', [a.gubun, a.detail, b.gubun, b.detail, ...(work ? [work] : [])].join('\t'))) {
      $('toPick').picked = null; $('toPick').value = ''; fillWorks($('toWork'), $('toPick'));
    }
  }
  async function addSkill() {
    const p = $('skillPick').picked, name = $('skillName').value.trim().replace(/^\/+/, '').replace(/\s+/g, ' ');
    if (!name || !p) { showAutoErr('skills', '명령 이름을 적고 항목을 목록에서 고르세요.'); return; }
    const work = $('skillWork').value;
    if (await addLine('skills', [name, p.gubun, p.detail, ...(work ? [work] : [])].join('\t'))) $('skillName').value = '';
  }
  async function addRepeat() {
    const p = $('repPick').picked, day = $('day').value.trim();
    if (!p) { showAutoErr('repeat', '항목을 목록에서 고르세요.'); return; }
    const monthly = $('cycle').value === '매월';
    if (monthly && day && !(+day >= 1 && +day <= 31)) { showAutoErr('repeat', '날짜는 1부터 31까지입니다.'); return; }
    const cycle = monthly && day ? `매월 ${+day}일` : $('cycle').value, work = $('repWork').value;
    if (await addLine('repeat', [cycle, p.gubun, p.detail, ...(work ? [work] : [])].join('\t'))) {
      $('repPick').picked = null; $('repPick').value = ''; fillWorks($('repWork'), $('repPick'));
    }
  }
  async function runAccuracy() {
    const msg = $('accMsg'), box = $('accList');
    $('accRun').disabled = true;
    msg.textContent = '재는 중입니다. 기록이 많으면 1분쯤 걸립니다.';
    box.hidden = true;
    const r = await call('accuracy', {});
    $('accRun').disabled = false;
    if (!r.ok) { msg.textContent = r.data.error; return; }
    const a = r.data, pct = n => a.tested ? Math.round(n * 100 / a.tested) : 0;
    msg.textContent = !a.total ? '과거 업무량을 먼저 읽으세요.' : !a.tested ? '맞혀 볼 줄이 없습니다(기준표에 있는 항목의 기록이 필요합니다).' :
      `${a.total}줄 중 ${a.tested}줄을 시험: 첫 추천 ${pct(a.top1)}%, 후보 안 ${pct(a.top5)}%, 추천 없음 ${pct(a.none)}%` + (a.unknown ? `, 기준표에 없는 항목 ${a.unknown}줄 제외` : '');
    box.tBodies[0].replaceChildren(...a.confusions.map(c => {
      const tr = h('tr');
      for (const v of [c.want, c.got, String(c.count), c.example]) tr.append(h('td', '', v));
      return tr;
    }));
    box.hidden = !a.confusions.length;
  }

  function wireAuto() {
    $('accRun').onclick = runAccuracy;
    for (const id of ['fromPick', 'toPick', 'repPick', 'skillPick']) wireCombo($(id));
    $('skillPick').onpicked = () => fillWorks($('skillWork'), $('skillPick'));
    fillWorks($('skillWork'), $('skillPick'));
    $('skillAdd').onclick = addSkill;
    $('toPick').onpicked = () => fillWorks($('toWork'), $('toPick'));
    $('repPick').onpicked = () => fillWorks($('repWork'), $('repPick'));
    fillWorks($('toWork'), $('toPick'));
    fillWorks($('repWork'), $('repPick'));
    $('cycle').onchange = () => { $('day').hidden = $('cycle').value !== '매월'; };
    $('followAdd').onclick = addFollow;
    $('repeatAdd').onclick = addRepeat;
  }

  // 저장된 묶음 목록. 기준표와 다른 칸은 빨갛게 보이고, 칸을 고치면 바로 저장한다.
  function renderBundles() {
    const lines = cur.bundles || [], box = $('bundleList');
    const known = items.filter(x => x.detail);
    const options = (id, values) => $(id).replaceChildren(...[...new Set(values)].map(v => Object.assign(h('option'), {value: v})));
    options('gubuns', known.map(x => x.gubun));
    options('details', known.map(x => x.detail));
    const items2 = lines.filter(l => { const p = Grid.parseBundle(l); return !p || p.work === undefined; });
    const works = lines.filter(l => !items2.includes(l));
    const save = (line, cells) => mutate(n => { const at = n.bundles.indexOf(line); if (at >= 0) n.bundles[at] = cells.map(c => c.value.trim()).join('\t'); }, 'bundles');
    const delCell = line => {
      const td = h('td');
      td.append(button('삭제', '', () => mutate(n => { n.bundles = n.bundles.filter(x => x !== line); }, 'bundles')));
      return td;
    };
    $('workList').tBodies[0].replaceChildren(...works.map(line => {
      const p = Grid.parseBundle(line), tr = h('tr');
      const cells = [['묶음이름', p.name], ['작업내용', p.work]].map(([label, value]) => {
        const i = Object.assign(h('input'), {type: 'text', value, spellcheck: false});
        i.setAttribute('aria-label', label);
        return i;
      });
      for (const i of cells) {
        i.onchange = () => save(line, cells);
        const td = h('td');
        td.append(i);
        tr.append(td);
      }
      tr.append(delCell(line));
      return tr;
    }));
    let bad = 0;
    const rowsOf = items2.map(line => {
      const p = Grid.parseBundle(line) || {name: '', key: '', gubun: line, detail: ''};
      const hit = known.find(x => Grid.tight(x.gubun + x.detail) === p.key);
      const gubun = hit ? hit.gubun : p.gubun, detail = hit ? hit.detail : p.detail;
      const gubunOk = known.some(x => Grid.tight(x.gubun) === Grid.tight(gubun));
      const why = !known.length || hit ? '' : !gubunOk ? '기준표에 없는 구분' : detail ? '이 구분에 없는 세부내용' : '기준표에 없음';
      if (why) bad++;
      const tr = h('tr', why ? 'miss' : '');
      const cells = [['구분', gubun, 'st-gubuns', why && !gubunOk], ['세부내용', detail, 'st-details', why && gubunOk], ['묶음이름', p.name, '', false]].map(([label, value, list, red]) => {
        const i = Object.assign(h('input', red ? 'red' : ''), {type: 'text', value, spellcheck: false});
        i.setAttribute('aria-label', label);
        if (list) i.setAttribute('list', list);
        return i;
      });
      for (const i of cells) {
        i.onchange = () => save(line, cells);
        const td = h('td');
        td.append(i);
        tr.append(td);
      }
      const state = h('td', why ? 'bad' : 'ok', why || (known.length ? '같음' : ''));
      tr.append(state, delCell(line));
      return tr;
    });
    box.tBodies[0].replaceChildren(...rowsOf);
    box.hidden = !items2.length;
    $('workList').hidden = !works.length;
    $('clearB').hidden = !lines.length;
    $('bundleNote').textContent = !items2.length ? '' : !known.length ? '기준표를 선택하면 다른 줄을 표시합니다.'
      : bad ? `항목 묶음 ${items2.length}줄 중 ${bad}줄이 기준표와 다릅니다. 빨간 줄의 칸을 고치세요.` : `항목 묶음 ${items2.length}줄 모두 기준표와 같습니다.`;
    $('bundleNote').hidden = !$('bundleNote').textContent;
  }

  async function saveBundles() {
    const b = $('bundles');
    const add = b.value.split('\n').map(v => v.replace(/\r$/, '')).filter(v => v.trim());
    if (!add.length) return;
    if (await mutate(n => { n.bundles = [...(n.bundles || []), ...add]; }, 'bundles')) b.value = ''; // 같은 줄은 서버가 하나로 줄인다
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
      const yes = h('button', 'yes', '이 항목이 맞음');
      yes.type = 'button';
      yes.onclick = () => teachTest(o.gubun, o.detail);
      row.append(h('span', '', o.gubun + ' · ' + o.detail), bar, h('b', '', o.points + '점'), yes);
      if (o.why.length) row.append(h('div', 'why', '원래 ' + o.base + '점 · ' + o.why.map(w => w.words.join('/') + ' 규칙 ' + (w.points > 0 ? '+' : '') + w.points).join(' · ')));
      box.append(row);
    });
    const p = $('pick'), s = d.suggestion, top = d.candidates[s.row >= 0 ? d.candidates.findIndex(c => c.row === s.row) : 0];
    p.className = 'pick' + (s.row < 0 || s.unsure ? ' unsure' : '');
    p.textContent = s.row < 0 || !top ? '맞는 항목이 없어 직접 골라야 합니다.'
      : s.unsure ? `${top.gubun} · ${top.detail} 선택 · 점수가 비슷해 '추정'으로 표시` : `${top.gubun} · ${top.detail} 자동 선택`;
  }

  // ---------- 틀린 추천을 바로 가르치기 ----------

  let taught = null; // 방금 더한 조건
  const sameRule = (a, b) => a.gubun === b.gubun && a.detail === b.detail && a.words.join('\n').toLowerCase() === b.words.join('\n').toLowerCase();

  function taughtSay(text, canCancel) {
    $('taughtText').textContent = text;
    $('untaught').hidden = !canCancel;
    $('taught').hidden = false;
  }

  async function teachTest(gubun, detail) {
    const r = await call('teachWords', {detail: $('text').value, gubun, item: detail});
    if (!r.ok) { taughtSay(r.data.error, false); return; }
    const words = r.data.words.slice(0, 2);
    if (!words.length) { taughtSay('이 글에서 배울 낱말을 찾지 못했습니다. \'저장된 규칙\'의 점수 규칙에서 직접 추가하세요.', false); return; }
    const rule = {on: true, words, mode: 'all', gubun, detail, points: 100};
    if ((cur.rules || []).some(x => sameRule(x, rule))) { taughtSay('이미 배운 내용입니다.', false); showRule(rule); return; }
    if (!await mutate(n => n.rules.push(rule), 'rules')) return;
    taught = rule;
    showRule(rule);
    taughtSay(`학습했습니다: "${words.join('", "')}" 이(가) 있으면 "${gubun} · ${detail}" 로 추천합니다.`, true);
  }

  async function untaughtTest() {
    const rule = taught;
    if (!rule) return;
    if (!await mutate(n => { n.rules = n.rules.filter(x => !sameRule(x, rule)); }, 'rules')) return;
    taught = null;
    taughtSay('방금 학습을 취소했습니다.', false);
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
    for (const b of $('filters').children) b.onclick = () => setFilter(b.dataset.f);
    $('saveB').onclick = saveBundles;
    wireAuto();
    $('clearB').onclick = () => { if (confirm(`묶음 ${(cur.bundles || []).length}줄을 모두 지울까요?`)) mutate(n => { n.bundles = []; }, 'bundles'); };
    $('addWord').onclick = () => { takeWord(); render(); $('word').focus(); };
    enterClicks($('word'), $('addWord'));
    $('addRule').onclick = async () => {
      takeWord();
      const n = Number($('pts').value), err = $('ruleErr'), sel = $('item').value;
      err.textContent = !words.length ? '찾을 문자열을 하나 이상 넣으세요.' : !(n >= 1 && n <= 100) ? '점수는 1부터 100까지 넣으세요.' : !sel ? '항목을 고르세요.' : '';
      if (err.textContent) { render(); return; }
      const it = items[Number(sel.slice(1))], whole = sel[0] === 'g', list = words.slice();
      const rule = {on: true, words: list, mode: $('mode').value, gubun: it.gubun, detail: whole ? '' : it.detail, points: n * Number($('sign').value)};
      const ok = await mutate(nx => nx.rules.push(rule), 'rules');
      if (ok) { words = []; render(); showRule(rule); toast('규칙을 추가했습니다'); }
    };
    listAdder('addI', 'iWord', 'ignore', (n, v) => { if (!dup(n.ignore, v)) n.ignore.push(v); });
    listAdder('addH', 'hWord', 'hostRules', (n, v) => { if (!dup(n.hostRules, v)) n.hostRules.push(v); });
    listAdder('addHW', 'hwWord', 'hostWorks', (n, v) => { if (!dup(n.hostWorks, v)) n.hostWorks.push(v); });
    const putRule = (n, pat, val) => { n.infraRules = [...(n.infraRules || []).filter(x => lower(x.split('\t')[0]) !== lower(pat)), pat + '\t' + val]; };
    const addInfra = async () => { // 값만 적으면 목록에, 호스트 모양도 적으면 규칙까지 더한다
      const val = $('fWord').value.trim(), pat = $('fPat').value.trim();
      if (!val) { $('fWord').focus(); return; }
      if (await mutate(n => { if (!dup(n.infra, val)) n.infra.push(val); if (pat) putRule(n, pat, val); }, pat ? 'infraRules' : 'infra')) { $('fWord').value = $('fPat').value = ''; $('fWord').focus(); }
    };
    $('addF').onclick = addInfra;
    enterClicks($('fWord'), $('addF'));
    enterClicks($('fPat'), $('addF'));
    const addInfraRule = async () => {
      const pat = $('irPat').value.trim(), val = $('irVal').value.trim();
      if (!pat || !val) { ($(pat ? 'irVal' : 'irPat')).focus(); return; }
      if (await mutate(n => putRule(n, pat, val), 'infraRules')) { $('irPat').value = $('irVal').value = ''; $('irPat').focus(); }
    };
    $('addIR').onclick = addInfraRule;
    enterClicks($('irPat'), $('addIR'));
    enterClicks($('irVal'), $('addIR'));
    listAdder('addP', 'pWord', 'phrases', (n, v) => { if (!dup(n.phrases, v)) n.phrases.push(v); });
    const withWeight = (list, v, value) => [...list.filter(x => lower(x.word) !== lower(v)), {word: v, value}];
    const addWeight = async () => {
      const v = $('wWord').value.trim(), value = Math.max(0.1, Math.min(10, Number($('wVal').value) || 1)), text = $('text').value;
      if (!v) return;
      let word = v, change = n => { n.weights = withWeight(n.weights, v, value); };
      if ($('wScope').value === 'one') {
        if (!text.trim()) { showErr('weights', '\'가르치기\'에 테스트할 상세 내용을 먼저 넣으세요.'); return; }
        const r = await call('settings/test', {settings: plain(cur), text}); // 화면의 지문은 늦게 바뀔 수 있어 지금 글로 다시 묻는다
        if (!r.ok) { showErr('weights', r.data.error); return; }
        word = '';
        change = n => setLocal(n, r.data.key, ws => withWeight(ws, v, value));
      }
      const ok = await mutate(change, 'weights', word);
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
    // 숫자는 입력을 멈추면(또는 칸을 벗어나면) 저장한다. 거절되어도 친 글은 그대로 남는다.
    const field = (id, apply) => {
      const send = () => { clearTimeout(inputTimer[id]); mutate(apply, 'time'); };
      $(id).addEventListener('input', () => { clearTimeout(inputTimer[id]); inputTimer[id] = setTimeout(send, 700); });
      $(id).addEventListener('change', send);
    };
    field('target', n => { n.target = Math.round(Number($('target').value)); });
    // 표기는 칸을 벗어날 때만 저장한다. 치다 만 글이 저장되면 그 글도 온프레미스로 읽히게 된다. 저장 뒤(거절 포함)에는 저장된 값을 다시 보인다: Enter 는 칸에 남아 render 가 건너뛴다
    for (const [id, key] of [['fName', 'infraOnpremName'], ['fDef', 'infraDefault']]) {
      $(id).addEventListener('change', async () => {
        const v = $(id).value;
        await mutate(n => { n[key] = v; }, 'infra');
        if (cur) { $('fName').value = cur.infraOnpremName; renderDefault(); }
      });
    }
    $('text').addEventListener('input', () => { $('taught').hidden = true; scheduleTest(); });
    $('untaught').onclick = untaughtTest;
    $('teach').onclick = () => { const v = $('otherItem').value; if (!v) return; const it = items[Number(v)]; teachTest(it.gubun, it.detail); };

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
      c.checked = k !== 'learned'; // 학습한 작업에는 작업내용 글이 들어 있어 골라야 넣는다
      c.value = k;
      const n = ['time', 'uses', 'learned', 'features'].includes(k) ? null : (k === 'phrases' ? cur.phrases : cur[k] || []).length;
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
    if (f.size > MAX_FILE) { toast('파일이 4MB보다 큽니다. 업무정리툴 설정 파일이 아닙니다'); return; }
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
    if (t) ul.append(h('li', '', `${NAMES.time}: 목표 ${t.target}분 (지금 ${t.curTarget}분)`));
    for (const n of r.data.infraNames) ul.append(h('li', '', `${n.label}: ${n.value} (지금 ${n.cur})`));
    box.append(ul);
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
  }

  async function doImport() {
    const before = fingerprint(cur) + JSON.stringify([cur.infra, cur.phrases, cur.usePhrases, cur.useHistory, cur.bundles, cur.follow, cur.repeat, cur.hostRules, cur.hostWorks, cur.infraRules, cur.skills]);
    $('doImp').disabled = true;
    const p = queue.then(async () => {
      if (conflict) return null;
      const q = `how=${how()}&rev=${cur.rev}`;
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
    const after = fingerprint(cur) + JSON.stringify([cur.infra, cur.phrases, cur.usePhrases, cur.useHistory, cur.bundles, cur.follow, cur.repeat, cur.hostRules, cur.hostWorks, cur.infraRules, cur.skills]);
    toast(before === after && !pendingInfo.parts.some(p => p.key === 'uses') ? '새로 추가된 것이 없습니다' : '설정을 가져왔습니다. 되돌리려면 [가져오기 전으로 되돌리기]를 누르세요');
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
