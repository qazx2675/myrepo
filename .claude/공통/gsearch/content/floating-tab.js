(() => {
  if (window !== window.top) return;
  if (document.getElementById("gsearch-floating-host")) return;

  const SETTINGS_KEY = "gsearch_settings";
  const TAB_TOP_KEY = "gsearch_floating_tab_top";
  const EXT_ORIGIN = new URL(chrome.runtime.getURL("")).origin;

  let showFloatingTab = true;
  let isOpen = false;
  let isPinned = false;
  let hoverOpenTimer = null;
  let hoverCloseTimer = null;
  let iframeEl = null;

  const host = document.createElement("div");
  host.id = "gsearch-floating-host";
  host.style.cssText =
    "all: initial; position: fixed; top: 0; right: 0; width: 0; height: 0; z-index: 2147483647; pointer-events: none;";

  const shadow = host.attachShadow({ mode: "open" });

  const style = document.createElement("style");
  style.textContent = `
    * { box-sizing: border-box; }
    .mini-tab {
      position: fixed;
      right: 0;
      top: 36vh;
      width: 18px;
      height: 20px;
      background: #fde047;
      border: 1.5px solid #eab308;
      border-right: none;
      border-radius: 3px 0 0 3px;
      box-shadow: -1px 1px 4px rgba(0, 0, 0, 0.28);
      cursor: pointer;
      pointer-events: auto;
      padding: 0;
      margin: 0;
      outline: none;
      transition: background 0.15s ease, transform 0.15s ease;
    }
    .mini-tab:hover {
      background: #facc15;
      transform: translateX(-1px);
    }
    .mini-tab[hidden] {
      display: none !important;
    }
    .drawer {
      position: fixed;
      right: 12px;
      top: 50%;
      transform: translateY(-50%);
      width: min(440px, calc(100vw - 24px));
      height: min(760px, calc(100vh - 24px));
      background: #f8f9fa;
      border: 1px solid #dadce0;
      border-radius: 14px;
      box-shadow: 0 18px 42px rgba(15, 23, 42, 0.24);
      overflow: hidden;
      pointer-events: auto;
      display: none;
    }
    .drawer.is-open {
      display: block;
    }
    .drawer iframe {
      width: 100%;
      height: 100%;
      border: 0;
      display: block;
      background: #f8f9fa;
    }
  `;

  const miniTab = document.createElement("button");
  miniTab.type = "button";
  miniTab.className = "mini-tab";
  miniTab.title = "GSearch 열기 (커서 올림 또는 클릭)";
  miniTab.setAttribute("aria-label", "GSearch 열기");

  const drawer = document.createElement("div");
  drawer.className = "drawer";

  shadow.appendChild(style);
  shadow.appendChild(miniTab);
  shadow.appendChild(drawer);

  const mountRoot = document.documentElement || document.body;
  if (!mountRoot) return;
  mountRoot.appendChild(host);

  function clampTop(px) {
    const maxTop = Math.max(16, window.innerHeight - 36);
    return Math.min(maxTop, Math.max(16, px));
  }

  function clearHoverTimers() {
    if (hoverOpenTimer) {
      clearTimeout(hoverOpenTimer);
      hoverOpenTimer = null;
    }
    if (hoverCloseTimer) {
      clearTimeout(hoverCloseTimer);
      hoverCloseTimer = null;
    }
  }

  function ensureIframe() {
    if (iframeEl) return iframeEl;
    iframeEl = document.createElement("iframe");
    iframeEl.src = chrome.runtime.getURL("chat.html?embedded=1");
    iframeEl.title = "GSearch 채팅";
    iframeEl.allow = "clipboard-write";
    iframeEl.addEventListener("load", () => {
      postToIframe({ type: "GSEARCH_PIN_STATE", pinned: isPinned });
    });
    drawer.appendChild(iframeEl);
    return iframeEl;
  }

  function postToIframe(payload) {
    if (!iframeEl || !iframeEl.contentWindow) return;
    try {
      iframeEl.contentWindow.postMessage(payload, EXT_ORIGIN);
    } catch {
      // Ignore postMessage failure
    }
  }

  function syncMiniTabVisibility() {
    miniTab.hidden = isOpen || !showFloatingTab;
  }

  function openDrawer({ focus = true } = {}) {
    clearHoverTimers();
    ensureIframe();
    isOpen = true;
    drawer.classList.add("is-open");
    syncMiniTabVisibility();
    if (focus) {
      requestAnimationFrame(() => {
        try {
          iframeEl.focus();
        } catch {
          // Ignore focus error
        }
        postToIframe({ type: "GSEARCH_FOCUS_INPUT" });
      });
    }
  }

  function closeDrawer() {
    clearHoverTimers();
    isOpen = false;
    drawer.classList.remove("is-open");
    syncMiniTabVisibility();
  }

  function scheduleHoverClose() {
    if (!isOpen || isPinned) return;
    if (hoverCloseTimer) clearTimeout(hoverCloseTimer);
    hoverCloseTimer = setTimeout(() => {
      hoverCloseTimer = null;
      if (!isOpen || isPinned) return;
      // Do not collapse while the user is focused/typing inside the iframe
      if (document.activeElement === host || shadow.activeElement === iframeEl) {
        return;
      }
      closeDrawer();
    }, 450);
  }

  // Vertical drag support + click-to-open on mini tab
  let dragStartY = 0;
  let dragStartTop = 0;
  let dragging = false;
  let didDrag = false;

  miniTab.addEventListener("pointerdown", (e) => {
    if (e.button !== 0) return;
    dragging = true;
    didDrag = false;
    dragStartY = e.clientY;
    dragStartTop = miniTab.getBoundingClientRect().top;
    try {
      miniTab.setPointerCapture(e.pointerId);
    } catch {
      // Ignore pointer capture failure
    }
  });

  miniTab.addEventListener("pointermove", (e) => {
    if (!dragging) return;
    const delta = e.clientY - dragStartY;
    if (Math.abs(delta) > 4) {
      didDrag = true;
      clearHoverTimers();
      miniTab.style.top = `${clampTop(dragStartTop + delta)}px`;
    }
  });

  miniTab.addEventListener("pointerup", (e) => {
    if (!dragging) return;
    dragging = false;
    try {
      miniTab.releasePointerCapture(e.pointerId);
    } catch {
      // Ignore
    }
    if (didDrag) {
      const savedTop = clampTop(miniTab.getBoundingClientRect().top);
      chrome.storage?.local?.set({ [TAB_TOP_KEY]: savedTop }).catch?.(() => {});
      return;
    }
    openDrawer({ focus: true });
  });

  miniTab.addEventListener("mouseenter", () => {
    if (isOpen || dragging) return;
    clearHoverTimers();
    hoverOpenTimer = setTimeout(() => {
      hoverOpenTimer = null;
      if (!isOpen && !dragging) {
        openDrawer({ focus: false });
      }
    }, 180);
  });

  miniTab.addEventListener("mouseleave", () => {
    if (hoverOpenTimer) {
      clearTimeout(hoverOpenTimer);
      hoverOpenTimer = null;
    }
  });

  drawer.addEventListener("mouseenter", () => {
    if (hoverCloseTimer) {
      clearTimeout(hoverCloseTimer);
      hoverCloseTimer = null;
    }
  });

  drawer.addEventListener("mouseleave", () => {
    scheduleHoverClose();
  });

  // Clicking outside the drawer on the host page collapses it (unless pinned)
  document.addEventListener(
    "pointerdown",
    (e) => {
      if (!isOpen || isPinned) return;
      if (e.target === host) return;
      closeDrawer();
    },
    true
  );

  // Communication with embedded chat.html iframe
  window.addEventListener("message", (event) => {
    if (!iframeEl || event.source !== iframeEl.contentWindow) return;
    if (event.origin !== EXT_ORIGIN) return;
    const msg = event.data;
    if (!msg || typeof msg.type !== "string") return;

    if (msg.type === "GSEARCH_COLLAPSE_OVERLAY") {
      closeDrawer();
    } else if (msg.type === "GSEARCH_TOGGLE_PIN") {
      isPinned = !isPinned;
      postToIframe({ type: "GSEARCH_PIN_STATE", pinned: isPinned });
    } else if (msg.type === "GSEARCH_OPEN_POPUP") {
      closeDrawer();
      chrome.runtime.sendMessage({ type: "OPEN_POPUP_CHAT" }).catch(() => {});
    }
  });

  // Global shortcut / action toggle from background.js
  chrome.runtime.onMessage.addListener((message, _sender, sendResponse) => {
    if (!message || typeof message.type !== "string") return false;
    if (message.type === "TOGGLE_FLOATING_DRAWER") {
      if (isOpen) {
        closeDrawer();
      } else {
        openDrawer({ focus: true });
      }
      sendResponse({ ok: true, open: isOpen });
      return false;
    }
    return false;
  });

  // Load initial settings and saved mini-tab vertical position
  try {
    chrome.storage?.local?.get([SETTINGS_KEY, TAB_TOP_KEY], (items) => {
      if (chrome.runtime?.lastError) return;
      const storedSettings = items?.[SETTINGS_KEY];
      if (storedSettings?.ui && typeof storedSettings.ui.showFloatingTab === "boolean") {
        showFloatingTab = storedSettings.ui.showFloatingTab;
      }
      const savedTop = items?.[TAB_TOP_KEY];
      if (typeof savedTop === "number" && Number.isFinite(savedTop)) {
        miniTab.style.top = `${clampTop(savedTop)}px`;
      }
      syncMiniTabVisibility();
    });

    chrome.storage?.onChanged?.addListener((changes, area) => {
      if (area !== "local") return;
      if (changes[SETTINGS_KEY]?.newValue?.ui) {
        const nextFlag = changes[SETTINGS_KEY].newValue.ui.showFloatingTab;
        if (typeof nextFlag === "boolean") {
          showFloatingTab = nextFlag;
          syncMiniTabVisibility();
        }
      }
    });
  } catch {
    syncMiniTabVisibility();
  }
})();
