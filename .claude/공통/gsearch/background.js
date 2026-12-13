import { loadSettings, saveSettings } from "./lib/storage.js";

const SESSION_CHAT_WIN_KEY = "gsearch_chat_window_id";
const CHAT_PAGE_PATH = "chat.html";
const DEFAULT_WIDTH = 440;
const DEFAULT_HEIGHT = 760;
const BOUNDS_SAVE_DEBOUNCE_MS = 400;
const SEARCH_LOAD_TIMEOUT_MS = 20000;

const ALLOWED_SEARCH_PREFIXES = [
  "https://www.google.com/search",
  "https://www.google.co.kr/search",
];

let fallbackChatWindowId = null;
let boundsDebounceTimer = null;
let toggleQueue = Promise.resolve();

function getSessionStorage() {
  const session = globalThis?.chrome?.storage?.session;
  if (session && typeof session.get === "function" && typeof session.set === "function") {
    return session;
  }
  return null;
}

async function getChatWindowId() {
  const session = getSessionStorage();
  if (session) {
    try {
      const items = await session.get([SESSION_CHAT_WIN_KEY]);
      const id = items?.[SESSION_CHAT_WIN_KEY];
      if (typeof id === "number") {
        fallbackChatWindowId = id;
        return id;
      }
      return null;
    } catch {
      return fallbackChatWindowId;
    }
  }
  return fallbackChatWindowId;
}

async function setChatWindowId(winId) {
  const normalized = typeof winId === "number" ? winId : null;
  fallbackChatWindowId = normalized;
  const session = getSessionStorage();
  if (session) {
    try {
      if (normalized === null) {
        await session.remove([SESSION_CHAT_WIN_KEY]);
      } else {
        await session.set({ [SESSION_CHAT_WIN_KEY]: normalized });
      }
    } catch {
      // Fallback variable already updated
    }
  }
}

async function findExistingChatWindow() {
  const storedId = await getChatWindowId();
  if (typeof storedId === "number") {
    try {
      const win = await chrome.windows.get(storedId);
      if (win) return win;
    } catch {
      await setChatWindowId(null);
    }
  }

  // Fallback discovery if service worker/session lost track while popup stayed open
  const chatUrl = chrome.runtime.getURL(CHAT_PAGE_PATH);
  try {
    const popups = await chrome.windows.getAll({ populate: true, windowTypes: ["popup"] });
    for (const win of popups) {
      const hasChatTab = Array.isArray(win.tabs) && win.tabs.some((t) => t.url?.startsWith(chatUrl));
      if (hasChatTab && typeof win.id === "number") {
        await setChatWindowId(win.id);
        return win;
      }
    }
  } catch {
    // Ignore discovery failure
  }
  return null;
}

async function computeInitialWindowBounds(savedBounds) {
  const width =
    Number.isFinite(savedBounds?.width) && savedBounds.width >= 200
      ? Math.round(savedBounds.width)
      : DEFAULT_WIDTH;
  const height =
    Number.isFinite(savedBounds?.height) && savedBounds.height >= 200
      ? Math.round(savedBounds.height)
      : DEFAULT_HEIGHT;

  let left = Number.isFinite(savedBounds?.left) ? Math.round(savedBounds.left) : null;
  let top = Number.isFinite(savedBounds?.top) ? Math.round(savedBounds.top) : null;

  if (left === null || top === null) {
    try {
      const refWin = await chrome.windows.getLastFocused();
      if (
        refWin &&
        refWin.state !== "minimized" &&
        Number.isFinite(refWin.left) &&
        Number.isFinite(refWin.width) &&
        refWin.left > -10000 &&
        refWin.width > 200
      ) {
        if (left === null) {
          left = Math.max(0, Math.round(refWin.left + refWin.width - width - 24));
        }
        if (top === null) {
          const refTop = Number.isFinite(refWin.top) && refWin.top > -10000 ? refWin.top : 40;
          top = Math.max(0, Math.round(refTop + 60));
        }
      }
    } catch {
      // Fall back to safe defaults below
    }
  }

  if (left === null) left = 900;
  if (top === null) top = 80;

  return { width, height, left, top };
}

async function openOrToggleStandalonePopup() {
  const existing = await findExistingChatWindow();
  if (existing && typeof existing.id === "number") {
    const win = await chrome.windows.get(existing.id);
    if (win.state === "minimized" || !win.focused) {
      await chrome.windows.update(win.id, { state: "normal", focused: true });
    } else {
      await chrome.windows.update(win.id, { state: "minimized" });
    }
    return;
  }

  const settings = await loadSettings();
  const bounds = await computeInitialWindowBounds(settings?.ui?.bounds);
  const url = chrome.runtime.getURL(CHAT_PAGE_PATH);

  let created;
  try {
    created = await chrome.windows.create({
      url,
      type: "popup",
      width: bounds.width,
      height: bounds.height,
      left: bounds.left,
      top: bounds.top,
    });
  } catch {
    created = await chrome.windows.create({
      url,
      type: "popup",
      width: bounds.width,
      height: bounds.height,
    });
  }

  if (typeof created?.id === "number") {
    await setChatWindowId(created.id);
  }
}

async function openStandalonePopupFocused() {
  const existing = await findExistingChatWindow();
  if (existing && typeof existing.id === "number") {
    await chrome.windows.update(existing.id, { state: "normal", focused: true });
    return;
  }
  await openOrToggleStandalonePopup();
}

async function performToggleChatWindow() {
  try {
    const focusedWin = await chrome.windows.getLastFocused({ populate: true });
    if (
      focusedWin &&
      focusedWin.focused &&
      focusedWin.state !== "minimized" &&
      focusedWin.type === "normal" &&
      Array.isArray(focusedWin.tabs)
    ) {
      const activeTab = focusedWin.tabs.find((t) => t.active);
      if (activeTab && typeof activeTab.id === "number" && /^https?:\/\//i.test(activeTab.url || "")) {
        try {
          const res = await chrome.tabs.sendMessage(activeTab.id, {
            type: "TOGGLE_FLOATING_DRAWER",
          });
          if (res?.ok) {
            return;
          }
        } catch {
          // Content script unavailable (e.g. tab loaded prior to extension reload); fall back to popup
        }
      }
    }
  } catch {
    // Fall back to standalone popup window
  }

  await openOrToggleStandalonePopup();
}

function toggleChatWindow() {
  toggleQueue = toggleQueue.then(performToggleChatWindow).catch((err) => {
    console.error("[GSearch] toggleChatWindow error:", err);
  });
  return toggleQueue;
}

chrome.commands.onCommand.addListener((command) => {
  if (command === "toggle-chat") {
    toggleChatWindow();
  }
});

chrome.action.onClicked.addListener(() => {
  toggleChatWindow();
});

chrome.windows.onRemoved.addListener(async (windowId) => {
  const chatWinId = await getChatWindowId();
  if (windowId === chatWinId) {
    if (boundsDebounceTimer) {
      clearTimeout(boundsDebounceTimer);
      boundsDebounceTimer = null;
    }
    await setChatWindowId(null);
  }
});

chrome.windows.onBoundsChanged.addListener((win) => {
  if (!win || typeof win.id !== "number") return;
  if (win.state === "minimized") return;
  if (!Number.isFinite(win.width) || !Number.isFinite(win.height)) return;
  if (win.width < 200 || win.height < 200) return;

  if (boundsDebounceTimer) {
    clearTimeout(boundsDebounceTimer);
  }

  const snapshot = {
    id: win.id,
    width: Math.round(win.width),
    height: Math.round(win.height),
    left: Number.isFinite(win.left) ? Math.round(win.left) : null,
    top: Number.isFinite(win.top) ? Math.round(win.top) : null,
  };

  boundsDebounceTimer = setTimeout(async () => {
    boundsDebounceTimer = null;
    try {
      const chatWinId = await getChatWindowId();
      if (snapshot.id !== chatWinId) return;

      const settings = await loadSettings();
      if (!settings?.ui?.rememberBounds) return;

      await saveSettings({
        ui: {
          bounds: {
            width: snapshot.width,
            height: snapshot.height,
            left: snapshot.left,
            top: snapshot.top,
          },
        },
      });
    } catch (err) {
      console.error("[GSearch] failed to persist window bounds:", err);
    }
  }, BOUNDS_SAVE_DEBOUNCE_MS);
});

function isValidGoogleSearchUrl(rawUrl) {
  if (typeof rawUrl !== "string" || !rawUrl) return false;
  if (!ALLOWED_SEARCH_PREFIXES.some((prefix) => rawUrl.startsWith(prefix))) {
    return false;
  }
  try {
    const parsed = new URL(rawUrl);
    if (parsed.protocol !== "https:") return false;
    if (parsed.searchParams.get("udm") === "50") return false;
    return true;
  } catch {
    return false;
  }
}

function isGoogleCaptchaUrl(rawUrl) {
  if (typeof rawUrl !== "string" || !rawUrl) return false;
  try {
    const parsed = new URL(rawUrl);
    return (
      (parsed.hostname === "www.google.com" || parsed.hostname === "www.google.co.kr") &&
      parsed.pathname.startsWith("/sorry")
    );
  } catch {
    return false;
  }
}

function isNonGoogleExternalUrl(rawUrl) {
  if (typeof rawUrl !== "string" || !rawUrl) return false;
  try {
    const parsed = new URL(rawUrl);
    if (parsed.protocol !== "http:" && parsed.protocol !== "https:") return false;
    return !/(^|\.)google\.(com|co\.kr)$/i.test(parsed.hostname);
  } catch {
    return false;
  }
}

async function closeHelperWindow(winId, tabId) {
  try {
    if (typeof winId === "number") {
      await chrome.windows.remove(winId);
      return;
    }
  } catch {
    // Fall back to removing tab
  }
  try {
    if (typeof tabId === "number") {
      await chrome.tabs.remove(tabId);
    }
  } catch {
    // Already closed
  }
}

async function cleanupSearchHelper(winId, tabId, createdOwnWindow) {
  if (createdOwnWindow) {
    await closeHelperWindow(winId, tabId);
    return;
  }
  try {
    if (typeof tabId === "number") {
      await chrome.tabs.remove(tabId);
    }
  } catch {
    // Already closed
  }
}

async function promoteCaptchaTarget(winId, tabId) {
  try {
    if (typeof winId === "number") {
      const win = await chrome.windows.get(winId);
      const updateOpts = { focused: true };
      if (win?.state === "minimized") {
        updateOpts.state = "normal";
      }
      await chrome.windows.update(winId, updateOpts);
    }
    if (typeof tabId === "number") {
      await chrome.tabs.update(tabId, { active: true });
    }
  } catch (err) {
    console.error("[GSearch] failed to focus CAPTCHA tab:", err);
  }
}

function waitForTabComplete(tabId, timeoutMs) {
  return new Promise((resolve) => {
    let settled = false;
    let timer = null;

    const cleanup = () => {
      if (timer) {
        clearTimeout(timer);
        timer = null;
      }
      chrome.tabs.onUpdated.removeListener(onUpdated);
      chrome.tabs.onRemoved.removeListener(onRemoved);
    };

    const finish = (outcome) => {
      if (settled) return;
      settled = true;
      cleanup();
      resolve(outcome);
    };

    const onUpdated = (updatedTabId, changeInfo) => {
      if (updatedTabId === tabId && changeInfo.status === "complete") {
        finish("complete");
      }
    };

    const onRemoved = (removedTabId) => {
      if (removedTabId === tabId) {
        finish("removed");
      }
    };

    chrome.tabs.onUpdated.addListener(onUpdated);
    chrome.tabs.onRemoved.addListener(onRemoved);

    timer = setTimeout(() => finish("timeout"), timeoutMs);

    chrome.tabs
      .get(tabId)
      .then((tab) => {
        if (tab?.status === "complete") {
          finish("complete");
        }
      })
      .catch(() => {
        finish("removed");
      });
  });
}

async function injectBackgroundRafThaw(tabId, { triggerWakeup = false } = {}) {
  try {
    await chrome.scripting.executeScript({
      target: { tabId },
      world: "MAIN",
      func: (shouldWakeup) => {
        if (!window.__gsearchRafThawed) {
          window.__gsearchRafThawed = true;
          const origRAF = window.requestAnimationFrame.bind(window);
          const origCAF = window.cancelAnimationFrame.bind(window);
          let nextId = 1;
          const handles = new Map();

          window.requestAnimationFrame = function (cb) {
            if (typeof cb !== "function") return 0;
            const id = nextId++;
            if (document.hidden) {
              const t = setTimeout(() => {
                handles.delete(id);
                cb(performance.now());
              }, 16);
              handles.set(id, { type: "timeout", handle: t });
            } else {
              const r = origRAF((ts) => {
                handles.delete(id);
                cb(ts);
              });
              handles.set(id, { type: "raf", handle: r });
            }
            return id;
          };

          window.cancelAnimationFrame = function (id) {
            const entry = handles.get(id);
            if (!entry) {
              origCAF(id);
              return;
            }
            handles.delete(id);
            if (entry.type === "timeout") {
              clearTimeout(entry.handle);
            } else {
              origCAF(entry.handle);
            }
          };
        }

        if (shouldWakeup && document.body) {
          try {
            window.dispatchEvent(new Event("resize"));
            window.scrollBy(0, 300);
            window.scrollTo(0, 0);
          } catch {
            // Ignore scroll failure
          }
        }
      },
      args: [triggerWakeup],
    });
  } catch {
    // Ignore if page has not committed or is a non-scriptable page (e.g. chrome://)
  }
}

async function findExistingNormalWindow() {
  try {
    const normalWins = await chrome.windows.getAll({ windowTypes: ["normal"] });
    if (!Array.isArray(normalWins) || normalWins.length === 0) return null;
    return (
      normalWins.find((w) => w.focused && w.state !== "minimized") ||
      normalWins.find((w) => w.state !== "minimized") ||
      normalWins[0]
    );
  } catch {
    return null;
  }
}

async function handleSearchAiOverview(url) {
  if (!isValidGoogleSearchUrl(url)) {
    return {
      ok: false,
      status: "error",
      errorMessage: "유효한 Google 검색 URL이 아닙니다. (udm=50 미지원)",
      searchUrl: typeof url === "string" ? url : "",
    };
  }

  let helperWinId = null;
  let tabId = null;
  let createdOwnWindow = false;

  const existingNormalWin = await findExistingNormalWindow();
  if (existingNormalWin && typeof existingNormalWin.id === "number") {
    try {
      const tab = await chrome.tabs.create({
        windowId: existingNormalWin.id,
        url,
        active: false,
      });
      helperWinId = existingNormalWin.id;
      tabId = tab?.id ?? null;
    } catch {
      tabId = null;
    }
  }

  if (typeof tabId !== "number") {
    createdOwnWindow = true;
    let helperWin;
    try {
      helperWin = await chrome.windows.create({
        url,
        state: "minimized",
        focused: false,
      });
    } catch {
      helperWin = await chrome.windows.create({
        url,
        state: "minimized",
      });
    }
    helperWinId = helperWin?.id ?? null;
    tabId = helperWin?.tabs?.[0]?.id ?? null;
  }

  if (typeof tabId !== "number") {
    await cleanupSearchHelper(helperWinId, tabId, createdOwnWindow);
    return {
      ok: false,
      status: "error",
      errorMessage: "검색용 보조 탭을 생성하지 못했습니다.",
      searchUrl: url,
    };
  }

  // Thaw requestAnimationFrame early for inactive background tabs
  await injectBackgroundRafThaw(tabId, { triggerWakeup: false });

  const loadState = await waitForTabComplete(tabId, SEARCH_LOAD_TIMEOUT_MS);
  if (loadState === "removed") {
    return {
      ok: false,
      status: "error",
      errorMessage: "검색 탭이 닫혀 결과를 가져오지 못했습니다.",
      searchUrl: url,
    };
  }

  let currentTab = null;
  try {
    currentTab = await chrome.tabs.get(tabId);
  } catch {
    return {
      ok: false,
      status: "error",
      errorMessage: "검색 탭 상태를 확인할 수 없습니다.",
      searchUrl: url,
    };
  }

  if (isGoogleCaptchaUrl(currentTab?.url)) {
    await promoteCaptchaTarget(helperWinId, tabId);
    return {
      ok: false,
      status: "captcha",
      errorMessage:
        "보안 확인(CAPTCHA)이 표시되었습니다. 열린 탭에서 직접 확인을 완료한 뒤 다시 시도해 주세요.",
      searchUrl: url,
    };
  }

  if (isNonGoogleExternalUrl(currentTab?.url)) {
    await cleanupSearchHelper(helperWinId, tabId, createdOwnWindow);
    return {
      ok: false,
      status: "blocked",
      errorMessage: "사내 네트워크 정책에 의해 차단된 페이지가 감지되었습니다.",
      searchUrl: url,
    };
  }

  if (loadState === "timeout") {
    await cleanupSearchHelper(helperWinId, tabId, createdOwnWindow);
    return {
      ok: false,
      status: "timeout",
      errorMessage: "Google 검색 페이지 응답 시간이 초과되었습니다.",
      searchUrl: url,
    };
  }

  let result;
  try {
    await injectBackgroundRafThaw(tabId, { triggerWakeup: true });
    const injectionResults = await chrome.scripting.executeScript({
      target: { tabId },
      files: ["content/extractor.js"],
    });
    result = injectionResults?.[0]?.result;
  } catch (err) {
    try {
      const latestTab = await chrome.tabs.get(tabId);
      if (isGoogleCaptchaUrl(latestTab?.url)) {
        await promoteCaptchaTarget(helperWinId, tabId);
        return {
          ok: false,
          status: "captcha",
          errorMessage:
            "보안 확인(CAPTCHA)이 표시되었습니다. 열린 탭에서 직접 확인을 완료한 뒤 다시 시도해 주세요.",
          searchUrl: url,
        };
      }
      if (isNonGoogleExternalUrl(latestTab?.url)) {
        await cleanupSearchHelper(helperWinId, tabId, createdOwnWindow);
        return {
          ok: false,
          status: "blocked",
          errorMessage: "사내 네트워크 정책에 의해 차단된 페이지가 감지되었습니다.",
          searchUrl: url,
        };
      }
    } catch {
      // Tab may already be gone
    }

    await cleanupSearchHelper(helperWinId, tabId, createdOwnWindow);
    return {
      ok: false,
      status: "error",
      errorMessage: err?.message || "구글 AI 개요를 추출하는 중 오류가 발생했습니다.",
      searchUrl: url,
    };
  }

  if (result?.status === "captcha") {
    await promoteCaptchaTarget(helperWinId, tabId);
    return {
      ok: false,
      status: "captcha",
      errorMessage:
        "보안 확인(CAPTCHA)이 표시되었습니다. 열린 탭에서 직접 확인을 완료한 뒤 다시 시도해 주세요.",
      searchUrl: url,
    };
  }

  await cleanupSearchHelper(helperWinId, tabId, createdOwnWindow);

  if (result?.status === "blocked") {
    return {
      ok: false,
      status: "blocked",
      errorMessage:
        result.errorMessage || "사내 네트워크 정책에 의해 차단된 페이지가 감지되었습니다.",
      searchUrl: url,
    };
  }

  if (result?.status === "ok") {
    return {
      ok: true,
      status: "ok",
      answerMarkdown: result.answerMarkdown || "",
      sources: Array.isArray(result.sources) ? result.sources : [],
      searchUrl: url,
    };
  }

  return {
    ok: false,
    status: result?.status || "error",
    errorMessage: result?.errorMessage || "구글 AI 개요를 찾지 못했습니다.",
    searchUrl: url,
  };
}

async function handleOpenUrl(url) {
  if (typeof url !== "string" || !url.trim()) {
    return { ok: false, errorMessage: "유효한 URL이 아닙니다." };
  }

  const trimmed = url.trim();
  try {
    const normalWins = await chrome.windows.getAll({ windowTypes: ["normal"] });
    const targetWin = normalWins.find((w) => w.focused) || normalWins[0];
    if (targetWin && typeof targetWin.id === "number") {
      await chrome.tabs.create({ windowId: targetWin.id, url: trimmed, active: true });
      const updateOpts = { focused: true };
      if (targetWin.state === "minimized") {
        updateOpts.state = "normal";
      }
      await chrome.windows.update(targetWin.id, updateOpts);
      return { ok: true };
    }
  } catch {
    // Fall back to creating a new normal window or default tab
  }

  try {
    const tab = await chrome.tabs.create({ url: trimmed, active: true });
    if (typeof tab?.windowId === "number") {
      await chrome.windows.update(tab.windowId, { focused: true });
    }
    return { ok: true };
  } catch {
    await chrome.windows.create({ url: trimmed, type: "normal", focused: true });
    return { ok: true };
  }
}

chrome.runtime.onMessage.addListener((message, sender, sendResponse) => {
  if (!message || typeof message.type !== "string") {
    return false;
  }

  (async () => {
    switch (message.type) {
      case "SEARCH_AI_OVERVIEW":
        return await handleSearchAiOverview(message.url);

      case "OPEN_URL":
        return await handleOpenUrl(message.url);

      case "HIDE_CHAT_WINDOW": {
        const winId = sender?.tab?.windowId ?? (await getChatWindowId());
        if (typeof winId === "number") {
          await chrome.windows.update(winId, { state: "minimized" });
        }
        return { ok: true };
      }

      case "OPEN_OPTIONS":
        await chrome.runtime.openOptionsPage();
        return { ok: true };

      case "OPEN_POPUP_CHAT":
        await openStandalonePopupFocused();
        return { ok: true };

      case "GET_COMMANDS":
        return await chrome.commands.getAll();

      default:
        return { ok: false, errorMessage: `Unknown message type: ${message.type}` };
    }
  })()
    .then((res) => sendResponse(res))
    .catch((err) => {
      console.error("[GSearch] message handler error:", err);
      sendResponse({
        ok: false,
        status: "error",
        errorMessage: err?.message || "요청 처리 중 오류가 발생했습니다.",
      });
    });

  return true;
});
