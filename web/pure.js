'use strict';
// 화면 없이 계산하는 함수들. 키 입력과 상관없이 같은 값을 주는 것만 모았다.
// 외부 글을 만지지 않고 DOM 도 쓰지 않는다. (node 로도 불러 쓸 수 있다)
const Pure = (() => {
  const MAX_MIN = 1440;
  const DATE_RE = /^\d{4}-\d{2}-\d{2}$/;

  // ---------- 처리시간 ----------
  // 사용자가 친 글을 검사한다. ok 면 value 가 엑셀에 쓸 글이다(빈 글, 분, =로 시작하는 함수).
  // 한글이 섞인 글은 받지 않는다. "30분"만 30 으로 고친다.
  function parseTime(s) {
    s = String(s == null ? '' : s).trim();
    if (s === '') return {ok: true, value: '', kind: 'none'};
    if (s[0] === '=') {
      if (s.length < 2) return {ok: false, msg: '= 뒤에 함수를 적으세요'};
      if (s.length > 1000) return {ok: false, msg: '함수가 너무 깁니다(1000자까지)'};
      return {ok: true, value: s, kind: 'fn'};
    }
    const m = /^(\d{1,6})\s*분?$/.exec(s);
    if (!m) return {ok: false, msg: '분(숫자)만 쓸 수 있습니다'};
    const n = parseInt(m[1], 10);
    if (n > MAX_MIN) return {ok: false, msg: `${MAX_MIN}분을 넘을 수 없습니다`};
    return {ok: true, value: String(n), kind: 'num'};
  }

  // ---------- 날짜별 합계 ----------
  const emptyDay = date => ({date, sum: 0, fn: 0, none: 0, bad: 0, count: 0});

  // rows 중 날짜가 date 인 행만 모아 센다. 숫자 시간만 더하고, 함수와 빈 시간은 따로 센다.
  function dayOf(rows, date) {
    const d = emptyDay(date);
    for (const r of rows) {
      if (r.date !== date) continue;
      d.count++;
      const p = parseTime(r.time);
      if (!p.ok) d.bad++;
      else if (p.kind === 'num') d.sum += parseInt(p.value, 10);
      else if (p.kind === 'fn') d.fn++;
      else d.none++;
    }
    return d;
  }

  const validDate = d => DATE_RE.test(d || '');

  // 모든 날짜의 합계. 날짜가 맞지 않는 행은 세지 않는다. 오름차순.
  function dayTotals(rows) {
    const by = new Map();
    for (const r of rows) {
      if (!validDate(r.date)) continue;
      let d = by.get(r.date);
      if (!d) by.set(r.date, d = emptyDay(r.date));
      d.count++;
      const p = parseTime(r.time);
      if (!p.ok) d.bad++;
      else if (p.kind === 'num') d.sum += parseInt(p.value, 10);
      else if (p.kind === 'fn') d.fn++;
      else d.none++;
    }
    return [...by.values()].sort((a, b) => a.date < b.date ? -1 : a.date > b.date ? 1 : 0);
  }

  // 한 날짜 칩의 글. 12-18 380분 · 70분 부족 · 함수 3건은 엑셀에서 계산 · 시간 없음 2건
  function dayText(d, target) {
    const parts = [`${d.date.slice(5)} ${d.sum}분`];
    if (d.sum < target) parts.push(`${target - d.sum}분 부족`);
    else if (d.sum > target) parts.push(`${d.sum - target}분 많음`);
    if (d.fn) parts.push(`함수 ${d.fn}건은 엑셀에서 계산`);
    if (d.none) parts.push(`시간 없음 ${d.none}건`);
    if (d.bad) parts.push(`잘못된 시간 ${d.bad}건`);
    return parts.join(' · ');
  }

  // ---------- 하루 목표 맞추기 ----------
  // 내줄 날들(days: [{rows, cap, dist}])에서 행을 통째로 고른다. 날마다 cap 을 넘지 않게 고르고,
  // 합은 need 이상이면서 가장 작게, 그럴 수 없으면 가장 크게 한다. 합이 같으면 행이 적고 가까운 날인 묶음이다.
  function pickRows(days, need) {
    const top = need + Math.max(0, ...days.flatMap(d => d.rows.map(m => m.min)));
    const better = (n, far, b) => !b || n < b.n || (n === b.n && far < b.far);
    let all = [{sum: 0, n: 0, far: 0, tail: null}];
    for (const {rows, cap, dist} of days) {
      // 이 날 안에서 만들 수 있는 합
      let own = [{sum: 0, n: 0, far: 0, tail: null}];
      for (const m of rows) {
        const next = own.slice();
        for (const o of own) {
          if (!o) continue;
          const v = o.sum + m.min;
          if (v <= Math.min(cap, top) && better(o.n + 1, o.far + dist, next[v])) next[v] = {sum: v, n: o.n + 1, far: o.far + dist, tail: {m, prev: o.tail}};
        }
        own = next;
      }
      const merged = all.slice();
      for (const x of all) {
        for (const o of own) {
          if (!x || !o || !o.sum || x.sum + o.sum > top) continue;
          const v = x.sum + o.sum;
          if (better(x.n + o.n, x.far + o.far, merged[v])) {
            let tail = x.tail;
            for (let t = o.tail; t; t = t.prev) tail = {m: t.m, prev: tail};
            merged[v] = {sum: v, n: x.n + o.n, far: x.far + o.far, tail};
          }
        }
      }
      all = merged;
    }
    const list = o => { const out = []; for (let t = o.tail; t; t = t.prev) out.unshift(t.m); return out; };
    for (let v = need; v <= top; v++) if (all[v]) return list(all[v]);
    for (let v = need - 1; v > 0; v--) if (all[v]) return list(all[v]);
    return [];
  }

  // 목표보다 많은 날의 행을 통째로 모자란 날로 옮긴다. 시간은 바꾸지 않고, 내준 날은 목표 아래로 내려가지 않는다.
  // 분이 숫자인 행만 옮긴다. 넘치는 날은 그대로 둔다.
  // 돌려주는 값: {moves: [{row, from, to, min}], short: [{date, min}], sum}. rows 는 바꾸지 않는다.
  function balance(rows, target) {
    const sum = new Map();
    let movable = [];
    for (const row of rows) {
      if (!validDate(row.date)) continue;
      const p = parseTime(row.time), min = p.ok && p.kind === 'num' ? parseInt(p.value, 10) : 0;
      sum.set(row.date, (sum.get(row.date) || 0) + min);
      if (min > 0) movable.push({row, date: row.date, min});
    }
    const day = d => Date.parse(d + 'T00:00:00Z') / 86400000;
    const moves = [], short = [];
    for (const to of [...sum.keys()].sort()) {
      const need = target - sum.get(to);
      if (need <= 0) continue;
      const days = [...sum.keys()].sort().filter(d => sum.get(d) > target)
        .map(d => ({rows: movable.filter(m => m.date === d), cap: sum.get(d) - target, dist: Math.abs(day(d) - day(to))}));
      const picked = pickRows(days, need);
      for (const m of picked) {
        moves.push({row: m.row, from: m.date, to, min: m.min});
        sum.set(m.date, sum.get(m.date) - m.min);
        sum.set(to, sum.get(to) + m.min);
      }
      movable = movable.filter(m => !picked.includes(m));
      if (sum.get(to) < target) short.push({date: to, min: target - sum.get(to)});
    }
    return {moves, short, sum};
  }

  // 날짜순으로 늘어놓는다. 같은 날짜 안의 순서는 그대로고, 날짜가 없는 줄(빈 줄 등)은 앞 줄을 따라간다.
  function sortByDate(rows) {
    let last = '';
    return rows.map((row, i) => ({row, i, key: validDate(row.date) ? (last = row.date) : last}))
      .sort((a, b) => a.key < b.key ? -1 : a.key > b.key ? 1 : a.i - b.i).map(x => x.row);
  }

  // ---------- 직접 더한 행의 자리 ----------
  // above(list, i): list[i] 위의 행 키들. after 는 바로 위, before 는 그 위로 가까운 차례(최대 limit 개).
  function anchorOf(keys, i, limit) {
    const after = i > 0 ? keys[i - 1] : '';
    const before = [];
    for (let j = i - 2; j >= 0 && before.length < (limit || 30); j--) before.push(keys[j]);
    return {after, before};
  }

  // targetKeys: 새로 만든 목록 행의 키(차례대로). manuals: 직접 더한 행들(옛 표의 차례대로).
  // 각 manual 은 {key, after, before}. after 가 null 이면 맨 끝, '' 이면 맨 앞, 아니면 그 키의 바로 아래다.
  // 그 키가 없어졌으면 before 에서 가까운 차례로 남은 행을 찾고, 하나도 없으면 맨 앞에 둔다.
  // 돌려주는 값은 키의 차례다. 목록 행이 줄어도 직접 더한 행은 남는다.
  function placeManual(targetKeys, manuals) {
    const out = targetKeys.map(k => ({key: k, root: null}));
    for (const m of manuals) {
      let at = -2, root = '';
      if (m.after === null) at = out.length - 1;
      else {
        for (const k of [m.after, ...(m.before || [])]) {
          if (k === '') break;
          const i = out.findIndex(x => x.key === k);
          if (i >= 0) { at = i; root = k; break; }
        }
        if (at === -2) at = -1; // 맨 앞
      }
      let j = at + 1;
      while (m.after !== null && j < out.length && out[j].root === root) j++; // 같은 자리에 먼저 놓은 행 뒤에
      out.splice(j, 0, {key: m.key, root: m.after === null ? null : root});
    }
    return out.map(x => x.key);
  }

  // ---------- 인프라 값을 글에 넣기 ----------
  // text 의 [start, start+len) 를 value 로 바꾼다. 그 자리의 글이 want 와 같을 때만 바꾼다(want 가 있을 때).
  // 바꿀 수 없으면 null 이다. 돌려주는 값은 {text, span}.
  function replaceSpan(text, span, value, want) {
    if (!span || span[0] < 0 || span[1] <= 0 || span[0] + span[1] > text.length) return null;
    if (want !== undefined && text.slice(span[0], span[0] + span[1]) !== want) return null;
    return {text: text.slice(0, span[0]) + value + text.slice(span[0] + span[1]), span: [span[0], value.length]};
  }

  // ---------- 회색 글 받기 ----------
  // 남은 글 rest 에서 앞의 한 낱말(앞 공백 포함)만 떼어 준다.
  function firstWord(rest) {
    const m = /^\s*\S+/.exec(rest || '');
    return m ? m[0] : '';
  }

  // 드래그한 글의 대수. 줄마다 하나이고, 한 줄이면 빈칸·콤마로 나눈 번호 있는 낱말을 센다.
  function countNames(text) {
    const lines = String(text).split('\n').map(l => l.trim()).filter(Boolean);
    if (lines.length !== 1) return lines.length;
    const toks = lines[0].split(/[\s,\/]+/).filter(t => /[A-Za-z].*\d|\d.*[A-Za-z]/.test(t));
    return toks.length > 1 ? toks.length : 1;
  }

  // 드래그한 글과 그 글이 el 안에서 시작하는 자리. el 밖이면 null.
  function selectedIn(el) {
    const s = getSelection();
    if (!s || s.isCollapsed || !s.rangeCount) return null;
    const range = s.getRangeAt(0);
    if (!el.contains(range.startContainer) || !el.contains(range.endContainer)) return null;
    const head = document.createRange();
    head.selectNodeContents(el);
    head.setEnd(range.startContainer, range.startOffset);
    return {start: head.toString().length, text: range.toString()};
  }
  // 모드마다 끈 자리를 색으로 남긴다. marks 는 {모드: [시작, 끝, 글]}. 글이 달라진 자리는 칠하지 않는다.
  function paintMarks(el, marks) {
    if (typeof Highlight !== 'function' || !CSS.highlights) return;
    for (const m of ['all', 'host', 'count', 'item']) {
      const v = marks && marks[m], node = el.firstChild;
      if (!v || !node || el.textContent.slice(v[0], v[1]) !== v[2]) { CSS.highlights.delete('wl-' + m); continue; }
      const range = document.createRange();
      range.setStart(node, v[0]);
      range.setEnd(node, v[1]);
      CSS.highlights.set('wl-' + m, new Highlight(range));
    }
  }

  // 인프라구분의 기본 값. 온프레미스는 설정의 표기(setOnprem)로 바꿔 읽고, 예전 한글 값은 영어 값으로 바꾼다
  const INFRA = ['Cloud', 'On-Prem', 'Private Cloud'];
  const INFRA_ALIAS = {'클라우드': 'Cloud', '프라이빗클라우드': 'Private Cloud', '프리바이트클라우드': 'Private Cloud'};
  const flat = v => String(v).replace(/ /g, '').toLowerCase();
  const ONPREM = new Set(['on-premises', 'on-premise', 'on-prem', '온프레미스', '온프레미즈']);
  let onprem = 'On-Prem';
  // 표기가 바뀌면 true. 예전 표기도 같은 값으로 읽어야 열린 행과 목록에 두 표기가 섞이지 않는다
  function setOnprem(name) {
    const v = String(name || '').trim() || 'On-Prem';
    if (v === onprem) return false;
    if (!['cloud', 'privatecloud'].includes(flat(onprem))) ONPREM.add(flat(onprem));
    onprem = v;
    return true;
  }
  const canonInfra = v => {
    const k = flat(v), old = String(v).replace(/ /g, '');
    return k === flat(onprem) || ONPREM.has(k) ? onprem : Object.hasOwn(INFRA_ALIAS, old) ? INFRA_ALIAS[old] : String(v);
  };

  return {INFRA, canonInfra, setOnprem, selectedIn, paintMarks, countNames, parseTime, dayOf, dayTotals, dayText, balance, sortByDate, anchorOf, placeManual, replaceSpan, firstWord, validDate, MAX_MIN};
})();
if (typeof module !== 'undefined') module.exports = Pure;
