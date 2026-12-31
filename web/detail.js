'use strict';
// 인시던트 분리 창. 본 창과는 BroadcastChannel 로만 말한다(토큰이 없다).
(() => {
  const $ = id => document.getElementById(id);
  const ch = new BroadcastChannel('wl-detail');
  let size = 0;

  const showAlpha = () => { $('alphaText').textContent = $('alpha').value + '%'; };
  // 30% 보다 옅게 하면 글자를 더 진하게 그린다
  const faint = () => document.body.classList.toggle('faint', Number($('alpha').value) < 30);
  const sendWin = () => ch.postMessage({type: 'win', top: $('top').checked, alpha: Number($('alpha').value)});

  const DRAG = ['', 'all', 'host', 'count', 'item'];
  let mode = '';
  const paintMode = m => {
    mode = DRAG.includes(m) ? m : '';
    for (const x of DRAG.slice(1)) document.body.classList.toggle('drag-' + x, x === mode);
    for (const b of $('modes').querySelectorAll('button')) b.setAttribute('aria-pressed', String(b.dataset.m === mode));
  };
  const chooseMode = m => { paintMode(m); ch.postMessage({type: 'mode', mode}); };
  for (const b of $('modes').querySelectorAll('button')) b.onclick = () => chooseMode(b.dataset.m);
  addEventListener('keydown', e => {
    if (e.ctrlKey && e.code === 'KeyZ') { e.preventDefault(); ch.postMessage({type: 'undo'}); return; }
    const d = !e.ctrlKey && !e.altKey && !e.metaKey && (/^(?:Digit|Numpad)([0-4])$/.exec(e.code) || [])[1];
    if (d) { e.preventDefault(); chooseMode(DRAG[+d]); }
  });
  let teaching = false;
  $('teachOpen').onclick = () => ch.postMessage({type: 'teach-open'});
  $('teachGo').onclick = () => ch.postMessage({type: 'teach-go'});
  $('teachClose').onclick = () => ch.postMessage({type: 'teach-close'});
  $('teachItem').onchange = () => ch.postMessage({type: 'teach-item', item: Number($('teachItem').value)});
  const paintTeach = t => {
    teaching = !!t;
    $('teachBox').hidden = !t;
    if (!t) return;
    const chips = t.words.map(w => {
      const b = document.createElement('button');
      b.type = 'button'; b.textContent = w + ' ×'; b.title = '빼기';
      b.onclick = () => ch.postMessage({type: 'teach-drop', word: w});
      return b;
    });
    $('teachChips').replaceChildren(...(chips.length ? chips : ['아직 고른 낱말이 없습니다']));
    $('teachItem').replaceChildren(...['항목을 고르세요', ...t.items].map((label, i) => new Option(label, i - 1)));
    $('teachItem').value = String(t.item);
    $('teachMsg').textContent = t.msg;
    $('teachMsg').classList.toggle('bad', !!t.bad);
  };
  $('text').addEventListener('mouseup', () => {
    const sel = Pure.selectedIn($('text'));
    if (sel && teaching) { getSelection().removeAllRanges(); ch.postMessage({type: 'teach-add', text: sel.text}); return; }
    if (!mode || !sel) return;
    getSelection().removeAllRanges();
    ch.postMessage({type: 'judge', sel});
  });

  ch.onmessage = e => {
    const m = e.data || {};
    if (m.type !== 'show') return;
    paintMode(m.mode || '');
    paintTeach(m.teach);
    $('teachOpen').hidden = !m.canTeach;
    $('alphaName').textContent = m.plain === false ? '밖에서 투명도' : '밖에서 진하기';
    $('title').textContent = m.title;
    $('meta').textContent = m.meta;
    $('note').textContent = m.note;
    if ($('text').textContent !== m.text) { $('text').textContent = m.text; scrollTo(0, 0); }
    Pure.paintMarks($('text'), m.marks);
    $('top').checked = !!m.top;
    $('alpha').value = m.alpha || 100;
    showAlpha();
    faint();
    if (!size) { size = m.font || 16; document.body.style.setProperty('--size', size + 'px'); }
  };
  $('top').onchange = sendWin;
  $('alpha').oninput = () => { showAlpha(); faint(); };
  $('alpha').onchange = sendWin;
  const resize = d => { size = Math.max(12, Math.min(28, (size || 16) + d)); document.body.style.setProperty('--size', size + 'px'); };
  $('small').onclick = () => resize(-1);
  $('big').onclick = () => resize(1);
  document.addEventListener('selectionchange', () => {
    const s = getSelection(), n = s.rangeCount && !s.isCollapsed && $('text').contains(s.anchorNode) ? Pure.countNames(s.toString()) : 0;
    $('count').hidden = n < 2;
    $('count').textContent = `선택 ${n}대`;
  });
  addEventListener('pagehide', () => ch.postMessage({type: 'bye'}));
  ch.postMessage({type: 'hello'});
})();
