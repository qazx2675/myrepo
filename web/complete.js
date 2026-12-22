'use strict';
// 회색 자동완성(fish 처럼). 작업내용·인프라구분·요청자·부서 칸에서, 글 끝에 캐럿이 있을 때만
// 서버가 준 나머지를 캐럿 바로 뒤에 회색으로 보인다. 겹쳐 보이는 층은 표 전체에 하나뿐이다.
//   →  글 끝에서 전부 받기   Ctrl+→  한 낱말 받기   Esc  숨기기   그 밖의 키는 그대로 계속 친다.
// 받을 때는 execCommand('insertText') 로 넣어서 브라우저의 되돌리기(Ctrl+Z)가 그대로 동작한다.
// 한글 조합 중에는 요청도, 키 가로채기도 하지 않는다.
const Complete = (() => {
  const FIELD = {t: 'work', infra: 'infra', user: 'user', dept: 'dept'}; // 칸 이름 -> 서버 field
  const DELAY = 80;             // 마지막 키 뒤에 기다리는 시간(ms)
  let box, ghost, ask, ctx;
  let composing = false;        // 한글 조합 중
  let cur = null;               // 회색 글이 붙은 칸
  let rest = '';                // 지금 보이는 회색 글
  let keep = '';                // 낱말 하나를 받고 남은 글. 바로 이어서 보인다
  let seq = 0;                  // 늦게 온 답을 버리는 번호
  let timer = 0;

  const fieldOf = t => (t && t.dataset && FIELD[t.dataset.c]) || '';

  // 캐럿이 글 끝에 있고, 선택이 없고, 이 칸에 초점이 있고, 조합 중이 아닐 때만 쓴다.
  function eligible(t) {
    return !!t && !composing && !!fieldOf(t) && document.activeElement === t && t.value.length > 0 &&
      t.selectionStart === t.value.length && t.selectionEnd === t.value.length;
  }

  function hide() {
    seq++; // 가는 중인 요청의 답도 버린다
    ghost.hidden = true;
    rest = '';
    cur = null;
  }

  // 칸 안에서 캐럿 자리(글 끝)를 구해 회색 글을 놓는다. 글이 칸보다 길어 가로로 밀렸으면 자리를 알 수 없어 숨긴다.
  function show(t, text) {
    const cs = getComputedStyle(t), rc = t.getBoundingClientRect();
    const padL = parseFloat(cs.paddingLeft) || 0, padR = parseFloat(cs.paddingRight) || 0;
    const inner = t.clientWidth - padL - padR;
    ctx.font = `${cs.fontStyle} ${cs.fontWeight} ${cs.fontSize} ${cs.fontFamily}`;
    const w = ctx.measureText(t.value).width;
    if (t.scrollLeft > 0 || inner - w < 14) { hide(); return; } // 맞지 않으면 보이지 않는 편이 낫다
    cur = t;
    rest = text;
    ghost.textContent = text;
    ghost.style.fontFamily = cs.fontFamily;
    ghost.style.fontSize = cs.fontSize;
    ghost.style.fontWeight = cs.fontWeight;
    ghost.style.left = rc.left + (parseFloat(cs.borderLeftWidth) || 0) + padL + w + 'px';
    ghost.style.top = rc.top + (parseFloat(cs.borderTopWidth) || 0) + 'px';
    ghost.style.width = inner - w + 'px';
    ghost.style.height = ghost.style.lineHeight = t.clientHeight + 'px';
    ghost.hidden = false;
  }

  function schedule(t) {
    clearTimeout(timer);
    const my = ++seq;
    timer = setTimeout(() => request(t, my), DELAY);
  }

  function request(t, my) {
    if (my !== seq || !eligible(t)) return; // 그 사이 칸을 떠났거나 캐럿이 움직였다
    const text = t.value;
    ask(fieldOf(t), text).then(r => {
      if (my !== seq || !eligible(t) || t.value !== text || !r) return; // 늦게 온 답
      show(t, r);
    }).catch(() => { /* 자동완성은 없어도 된다 */ });
  }

  // 글 끝에 str 을 사용자가 친 것처럼 넣는다.
  function accept(t, str) {
    const before = t.value;
    t.setSelectionRange(before.length, before.length);
    let done = false;
    try { done = document.execCommand('insertText', false, str); } catch { /* 아래에서 직접 넣는다 */ }
    if (t.value === before) { // execCommand 가 안 되는 환경: 되돌리기는 못 하지만 값은 넣는다
      t.setRangeText(str, before.length, before.length, 'end');
      t.dispatchEvent(new InputEvent('input', {bubbles: true, inputType: 'insertText', data: str}));
    }
    return done;
  }

  function onKeydown(e) {
    if (e.isComposing || e.keyCode === 229) return;
    const t = e.target;
    if (!rest || t !== cur) return;
    if (e.key === 'ArrowRight' && !e.altKey && !e.metaKey && !e.shiftKey && eligible(t)) {
      e.preventDefault();
      e.stopPropagation(); // 표의 칸 이동이 받지 않게 한다
      if (e.ctrlKey) {
        const w = Pure.firstWord(rest);
        keep = rest.slice(w.length);
        accept(t, w);
      } else {
        const all = rest;
        accept(t, all);
      }
    } else if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      hide();
    } else if (!['Shift', 'Control', 'Alt', 'Meta'].includes(e.key)) {
      hide(); // 다른 키는 그대로 두고, 친 글에 맞춰 곧 다시 묻는다
    }
  }

  function onInput(e) {
    const t = e.target;
    if (!fieldOf(t)) return;
    hide();
    clearTimeout(timer);
    if (keep && eligible(t)) { // 낱말 하나만 받은 뒤: 남은 글을 바로 이어 보인다
      const k = keep;
      keep = '';
      show(t, k);
      return;
    }
    keep = '';
    if (!e.isComposing) schedule(t);
  }

  function onComposition(e) {
    if (!fieldOf(e.target)) return;
    if (e.type === 'compositionstart') {
      composing = true;
      clearTimeout(timer);
      hide();
    } else {
      composing = false;
      schedule(e.target); // 조합이 끝난 글로 묻는다
    }
  }

  const recheck = () => { if (cur && !eligible(cur)) hide(); };

  return {
    // tbody: 표의 본문. askFn(field, text) 는 나머지 글을 주는 약속이다.
    init(tbody, askFn) {
      box = tbody;
      ask = askFn;
      ctx = document.createElement('canvas').getContext('2d');
      ghost = Object.assign(document.createElement('div'), {className: 'ghost', hidden: true});
      ghost.setAttribute('aria-hidden', 'true');
      document.body.append(ghost);
      box.addEventListener('keydown', onKeydown, true); // 표의 키 처리보다 먼저
      box.addEventListener('input', onInput);
      box.addEventListener('compositionstart', onComposition, true);
      box.addEventListener('compositionend', onComposition, true);
      box.addEventListener('focusout', hide);
      box.addEventListener('keyup', recheck);
      box.addEventListener('mouseup', recheck);
      document.addEventListener('selectionchange', recheck);
      document.addEventListener('scroll', hide, true);
      addEventListener('resize', hide);
    },
    // 시험용: 지금 보이는 회색 글
    get shown() { return ghost.hidden ? '' : rest; },
  };
})();
