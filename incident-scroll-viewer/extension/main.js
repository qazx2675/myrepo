// 인시던트 이어보기 - 페이지(MAIN) 영역 보조 스크립트
// 확장 영역에서 만든 키보드 이벤트는 페이지 스크립트(jQuery 등)가 keyCode 를 0 으로 본다.
// 그래서 Esc 키 이벤트는 페이지 영역에서 keyCode=27 로 만들어 보낸다.
(() => {
  if (window.__ISV_MAIN__) return;
  window.__ISV_MAIN__ = true;
  document.addEventListener('isv-esc', () => {
    const targets = [document.activeElement, document.body, document].filter(Boolean);
    const seen = new Set();
    for (const t of targets) {
      if (seen.has(t)) continue;
      seen.add(t);
      for (const type of ['keydown', 'keyup']) {
        const ev = new KeyboardEvent(type, { key: 'Escape', code: 'Escape', bubbles: true, cancelable: true });
        Object.defineProperty(ev, 'keyCode', { get: () => 27 });
        Object.defineProperty(ev, 'which', { get: () => 27 });
        t.dispatchEvent(ev);
      }
      break; // 버블링되므로 한 곳이면 충분
    }
  }, true);
})();
