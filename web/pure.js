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
    if (!m) return {ok: false, msg: '분(숫자)이나 =로 시작하는 함수만 쓸 수 있습니다'};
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

  return {parseTime, dayOf, dayTotals, dayText, anchorOf, placeManual, replaceSpan, firstWord, validDate, MAX_MIN};
})();
if (typeof module !== 'undefined') module.exports = Pure;
