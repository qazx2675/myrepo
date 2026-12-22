// 인시던트 이어보기 - 백그라운드(서비스 워커)
// 역할: 툴바 아이콘 클릭 → 패널 토글, 프레임 사이 메시지 중계(relay).

async function ensureInjected(tabId) {
  try {
    await chrome.tabs.sendMessage(tabId, { cmd: 'ping' }, { frameId: 0 });
    return true;
  } catch (e) {
    // 확장 설치 전에 열려 있던 탭: 스크립트를 직접 주입한다.
    try {
      await chrome.scripting.executeScript({ target: { tabId, allFrames: true }, files: ['main.js'], world: 'MAIN' });
      await chrome.scripting.executeScript({ target: { tabId, allFrames: true }, files: ['worklog.js', 'content.js'] });
      return true;
    } catch (e2) {
      console.warn('[인시던트 이어보기] 주입 실패:', e2);
      return false;
    }
  }
}

chrome.action.onClicked.addListener(async (tab) => {
  if (!tab || tab.id == null) return;
  if (await ensureInjected(tab.id)) {
    chrome.tabs.sendMessage(tab.id, { cmd: 'toggle-panel' }, { frameId: 0 }).catch(() => {});
  }
});

chrome.runtime.onMessage.addListener((msg, sender, sendResponse) => {
  if (msg && msg.type === 'isv-relay' && sender.tab && sender.tab.id != null) {
    // 같은 탭의 모든 프레임에 전달
    chrome.tabs.sendMessage(sender.tab.id, msg.payload).catch(() => {});
    sendResponse({ ok: true });
  }
});
