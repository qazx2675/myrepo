'use strict';
// 인시던트 분리 창. 본 창과는 BroadcastChannel 로만 말한다(토큰이 없다).
(() => {
  const $ = id => document.getElementById(id);
  const ch = new BroadcastChannel('wl-detail');
  let size = 0;

  const showAlpha = () => { $('alphaText').textContent = $('alpha').value + '%'; };
  const sendWin = () => ch.postMessage({type: 'win', top: $('top').checked, alpha: Number($('alpha').value)});

  ch.onmessage = e => {
    const m = e.data || {};
    if (m.type !== 'show') return;
    $('title').textContent = m.title;
    $('meta').textContent = m.meta;
    $('note').textContent = m.note;
    if ($('text').textContent !== m.text) { $('text').textContent = m.text; scrollTo(0, 0); }
    $('top').checked = !!m.top;
    $('alpha').value = m.alpha || 100;
    showAlpha();
    if (!size) { size = m.font || 16; document.body.style.setProperty('--size', size + 'px'); }
  };
  $('top').onchange = sendWin;
  $('alpha').oninput = showAlpha;
  $('alpha').onchange = sendWin;
  const resize = d => { size = Math.max(12, Math.min(28, (size || 16) + d)); document.body.style.setProperty('--size', size + 'px'); };
  $('small').onclick = () => resize(-1);
  $('big').onclick = () => resize(1);
  document.addEventListener('selectionchange', () => {
    const s = getSelection(), n = s.rangeCount && $('text').contains(s.anchorNode) ? Pure.countNames(s.toString()) : 0;
    $('count').hidden = n < 2;
    $('count').textContent = `선택 ${n}대`;
  });
  addEventListener('pagehide', () => ch.postMessage({type: 'bye'}));
  ch.postMessage({type: 'hello'});
})();
