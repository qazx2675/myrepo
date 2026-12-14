import { maskText, MASK_TOKEN } from "./lib/masker.js";
import {
  buildSearchQuery,
  buildGoogleSearchUrl,
  stripMaskTokensForSearch,
  DEFAULT_MAX_CHARS,
} from "./lib/context.js";
import {
  DEFAULT_SETTINGS,
  loadSettings,
  saveSettings,
  loadPinnedContexts,
  savePinnedContexts,
  loadChats,
  saveChat,
  deleteChat,
  createChatRecord,
  addTurnVersion,
} from "./lib/storage.js";

// ---------------------------------------------------------------------------
// State
// ---------------------------------------------------------------------------

let settings = structuredClone(DEFAULT_SETTINGS);
let pinnedContexts = [];
let chats = [];
let currentChat = createChatRecord("새 대화");

let sidebarOpen = false;
let searchFilterOpen = false;
let searchFilterQuery = "";

let maskingActive = true;
let draftRaw = "";
let draftMasked = "";
let manualPreviewEdited = false;
let disabledMaskKeys = new Set();
let lastMaskResult = { maskedText: "", detections: [], segments: [] };

let isSearching = false;
let globalShortcutText = "Ctrl+Space";
let pipWindow = null;
let toastTimer = null;
let resizeBoundsTimer = null;

// ---------------------------------------------------------------------------
// DOM References
// ---------------------------------------------------------------------------

const $ = (id) => document.getElementById(id);

const els = {
  appRoot: $("appRoot"),
  appShell: $("appShell"),
  sidebarBackdrop: $("sidebarBackdrop"),
  sidebar: $("sidebar"),
  btnSearchToggle: $("btnSearchToggle"),
  btnSidebarCollapse: $("btnSidebarCollapse"),
  sbSearchWrap: $("sbSearchWrap"),
  sbSearchInput: $("sbSearchInput"),
  btnSbNewChat: $("btnSbNewChat"),
  btnSbMaskRules: $("btnSbMaskRules"),
  btnAddPinnedContext: $("btnAddPinnedContext"),
  newPinnedForm: $("newPinnedForm"),
  newPinnedLabel: $("newPinnedLabel"),
  newPinnedText: $("newPinnedText"),
  btnCancelPinned: $("btnCancelPinned"),
  pinnedEmptyHint: $("pinnedEmptyHint"),
  pinnedList: $("pinnedList"),
  chatCountBadge: $("chatCountBadge"),
  chatEmptyHint: $("chatEmptyHint"),
  chatList: $("chatList"),
  btnSbSettings: $("btnSbSettings"),

  btnTopSidebarToggle: $("btnTopSidebarToggle"),
  topbarTitle: $("topbarTitle"),
  btnTopNewChat: $("btnTopNewChat"),
  btnPipToggle: $("btnPipToggle"),
  btnTopSettings: $("btnTopSettings"),
  toastBanner: $("toastBanner"),

  chatCanvas: $("chatCanvas"),
  heroSection: $("heroSection"),
  chatScroll: $("chatScroll"),
  composerDock: $("composerDock"),
  composerInput: $("composerInput"),
  slashCommandMenu: $("slashCommandMenu"),
  composerTip: $("composerTip"),
  btnQuickPinMenu: $("btnQuickPinMenu"),
  quickPinPopover: $("quickPinPopover"),
  btnQuickPinAdd: $("btnQuickPinAdd"),
  quickPinEmpty: $("quickPinEmpty"),
  quickPinList: $("quickPinList"),
  btnMaskToggle: $("btnMaskToggle"),
  btnSend: $("btnSend"),

  inlineMaskBox: $("inlineMaskBox"),
  imCharCount: $("imCharCount"),
  imHighlightPreview: $("imHighlightPreview"),
  maskedPreviewInput: $("maskedPreviewInput"),
  imChips: $("imChips"),
  shortcutHintLine: $("shortcutHintLine"),
};

// ---------------------------------------------------------------------------
// Utility & Runtime Messaging
// ---------------------------------------------------------------------------

function generateId(prefix) {
  if (typeof crypto !== "undefined" && typeof crypto.randomUUID === "function") {
    return `${prefix}-${crypto.randomUUID()}`;
  }
  return `${prefix}-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
}

function isNarrowViewport() {
  const win = pipWindow || window;
  return win.innerWidth <= 560;
}

function isSafeHttpUrl(url) {
  if (typeof url !== "string" || !url.trim()) return false;
  try {
    const parsed = new URL(url);
    return parsed.protocol === "https:" || parsed.protocol === "http:";
  } catch {
    return false;
  }
}

function truncateText(str, maxLen) {
  const s = String(str ?? "").replace(/\s+/g, " ").trim();
  if (s.length <= maxLen) return s;
  return s.slice(0, Math.max(0, maxLen - 1)) + "…";
}

function showToast(message, durationMs = 2400) {
  if (!els.toastBanner) return;
  els.toastBanner.textContent = message;
  els.toastBanner.hidden = false;
  if (toastTimer) clearTimeout(toastTimer);
  toastTimer = setTimeout(() => {
    els.toastBanner.hidden = true;
  }, durationMs);
}

async function copyToClipboard(text, feedbackBtn = null, feedbackLabel = "✓ 복사됨") {
  const value = String(text ?? "");
  let copied = false;
  try {
    if (navigator.clipboard && typeof navigator.clipboard.writeText === "function") {
      await navigator.clipboard.writeText(value);
      copied = true;
    }
  } catch {
    copied = false;
  }

  if (!copied) {
    try {
      const doc = els.appRoot.ownerDocument || document;
      const ta = doc.createElement("textarea");
      ta.value = value;
      ta.style.position = "fixed";
      ta.style.opacity = "0";
      doc.body.appendChild(ta);
      ta.select();
      copied = doc.execCommand("copy");
      ta.remove();
    } catch {
      copied = false;
    }
  }

  if (!copied) {
    showToast("클립보드 복사에 실패했습니다.");
    return false;
  }

  if (feedbackBtn) {
    const original = feedbackBtn.textContent;
    feedbackBtn.textContent = feedbackLabel;
    setTimeout(() => {
      feedbackBtn.textContent = original;
    }, 1300);
  } else {
    showToast("클립보드에 복사되었습니다.");
  }
  return true;
}

function sendRuntimeMessage(payload) {
  return new Promise((resolve) => {
    const runtime = globalThis?.chrome?.runtime;
    if (!runtime || typeof runtime.sendMessage !== "function") {
      resolve({ ok: false, error: "Chrome 확장 런타임을 사용할 수 없습니다." });
      return;
    }
    try {
      runtime.sendMessage(payload, (response) => {
        const err = runtime.lastError;
        if (err) {
          resolve({ ok: false, error: err.message });
          return;
        }
        resolve(response ?? { ok: false, error: "응답이 없습니다." });
      });
    } catch (err) {
      resolve({ ok: false, error: err instanceof Error ? err.message : String(err) });
    }
  });
}

async function openExternalUrl(url) {
  if (!isSafeHttpUrl(url)) {
    showToast("열 수 없는 URL 형식입니다.");
    return;
  }
  const res = await sendRuntimeMessage({ type: "OPEN_URL", url });
  if (!res || res.ok === false) {
    window.open(url, "_blank", "noopener,noreferrer");
  }
}

function openOptionsPage() {
  const runtime = globalThis?.chrome?.runtime;
  if (runtime && typeof runtime.openOptionsPage === "function") {
    try {
      runtime.openOptionsPage();
      return;
    } catch {
      // Fallback below
    }
  }
  const url = runtime?.getURL ? runtime.getURL("options.html") : "options.html";
  window.open(url, "_blank", "noopener,noreferrer");
}

// ---------------------------------------------------------------------------
// Safe Rendering Helpers (Zero Raw innerHTML XSS)
// ---------------------------------------------------------------------------

function appendMaskedTextNodes(container, text, badgeClass = "mask-inline") {
  const str = String(text ?? "");
  const parts = str.split(MASK_TOKEN);
  parts.forEach((part, idx) => {
    if (part) {
      container.appendChild(document.createTextNode(part));
    }
    if (idx < parts.length - 1) {
      const span = document.createElement("span");
      span.className = badgeClass;
      span.textContent = MASK_TOKEN;
      container.appendChild(span);
    }
  });
}

function appendInlineMarkdown(parent, text) {
  const input = String(text ?? "");
  const tokenRegex =
    /(\*\*\*|`[^`]+`|\*\*[^*\n]+\*\*|\*[^*\n]+\*|\[[^\]\n]+\]\([^)\n]+\))/g;
  let lastIndex = 0;
  let match;

  while ((match = tokenRegex.exec(input)) !== null) {
    if (match.index > lastIndex) {
      parent.appendChild(document.createTextNode(input.slice(lastIndex, match.index)));
    }
    const token = match[0];

    if (token === MASK_TOKEN) {
      const maskSpan = document.createElement("span");
      maskSpan.className = "mask-inline";
      maskSpan.textContent = MASK_TOKEN;
      parent.appendChild(maskSpan);
    } else if (token.startsWith("`") && token.endsWith("`")) {
      const code = document.createElement("code");
      code.className = "inline-code";
      code.textContent = token.slice(1, -1);
      parent.appendChild(code);
    } else if (token.startsWith("**") && token.endsWith("**")) {
      const strong = document.createElement("strong");
      appendInlineMarkdown(strong, token.slice(2, -2));
      parent.appendChild(strong);
    } else if (token.startsWith("*") && token.endsWith("*")) {
      const em = document.createElement("em");
      appendInlineMarkdown(em, token.slice(1, -1));
      parent.appendChild(em);
    } else if (token.startsWith("[")) {
      const linkMatch = /^\[([^\]]+)\]\(([^)]+)\)$/.exec(token);
      if (linkMatch && isSafeHttpUrl(linkMatch[2].trim())) {
        const href = linkMatch[2].trim();
        const a = document.createElement("a");
        a.className = "md-link";
        a.href = href;
        a.textContent = linkMatch[1];
        a.rel = "noopener noreferrer";
        a.addEventListener("click", (e) => {
          e.preventDefault();
          openExternalUrl(href);
        });
        parent.appendChild(a);
      } else {
        parent.appendChild(document.createTextNode(token));
      }
    } else {
      parent.appendChild(document.createTextNode(token));
    }

    lastIndex = tokenRegex.lastIndex;
  }

  if (lastIndex < input.length) {
    parent.appendChild(document.createTextNode(input.slice(lastIndex)));
  }
}

function createCodeBlockElement(lang, codeText) {
  const wrap = document.createElement("div");
  wrap.className = "code-block-wrap";

  const head = document.createElement("div");
  head.className = "code-block-head";

  const langLabel = document.createElement("span");
  langLabel.textContent = lang || "code";

  const copyBtn = document.createElement("button");
  copyBtn.type = "button";
  copyBtn.className = "code-copy-btn";
  copyBtn.textContent = "📋 명령어 복사";
  copyBtn.addEventListener("click", () => {
    copyToClipboard(codeText, copyBtn, "✓ 복사됨");
  });

  head.appendChild(langLabel);
  head.appendChild(copyBtn);

  const pre = document.createElement("pre");
  pre.className = "code-block-body";
  const codeEl = document.createElement("code");
  codeEl.textContent = codeText;
  pre.appendChild(codeEl);

  wrap.appendChild(head);
  wrap.appendChild(pre);
  return wrap;
}

function splitTableCells(line) {
  let trimmed = line.trim();
  if (trimmed.startsWith("|")) trimmed = trimmed.slice(1);
  if (trimmed.endsWith("|")) trimmed = trimmed.slice(0, -1);
  return trimmed.split("|").map((cell) => cell.trim());
}

function isTableSeparatorLine(line) {
  return /^\s*\|?(?:\s*:?-+:?\s*\|)+\s*:?-+:?\s*\|?\s*$/.test(line);
}

function renderSafeMarkdown(markdown, container) {
  container.textContent = "";
  const normalized = String(markdown ?? "").replace(/\r\n?/g, "\n");
  const lines = normalized.split("\n");
  let i = 0;

  while (i < lines.length) {
    const line = lines[i];

    if (!line.trim()) {
      i += 1;
      continue;
    }

    // Fenced code block (``` or ~~~)
    const fenceMatch = /^\s*(```|~~~)\s*([a-zA-Z0-9_+-]*)\s*$/.exec(line);
    if (fenceMatch) {
      const fence = fenceMatch[1];
      const lang = fenceMatch[2] || "code";
      const codeLines = [];
      i += 1;
      while (i < lines.length && !new RegExp(`^\\s*${fence}\\s*$`).test(lines[i])) {
        codeLines.push(lines[i]);
        i += 1;
      }
      if (i < lines.length) i += 1;
      container.appendChild(createCodeBlockElement(lang, codeLines.join("\n")));
      continue;
    }

    // Heading (# .. ######)
    const headingMatch = /^\s{0,3}(#{1,6})\s+(.+)$/.exec(line);
    if (headingMatch) {
      const level = headingMatch[1].length;
      const h = document.createElement(`h${level}`);
      appendInlineMarkdown(h, headingMatch[2].trim());
      container.appendChild(h);
      i += 1;
      continue;
    }

    // Horizontal rule (only standalone divider)
    if (/^\s*(?:---+|\*\*\*+|___+)\s*$/.test(line)) {
      container.appendChild(document.createElement("hr"));
      i += 1;
      continue;
    }

    // Markdown Table
    if (
      line.includes("|") &&
      i + 1 < lines.length &&
      isTableSeparatorLine(lines[i + 1])
    ) {
      const headers = splitTableCells(line);
      i += 2;
      const rows = [];
      while (i < lines.length && lines[i].includes("|") && lines[i].trim()) {
        rows.push(splitTableCells(lines[i]));
        i += 1;
      }

      const tableWrap = document.createElement("div");
      tableWrap.className = "md-table-wrap";
      const table = document.createElement("table");
      table.className = "md-table";

      const thead = document.createElement("thead");
      const headTr = document.createElement("tr");
      headers.forEach((cell) => {
        const th = document.createElement("th");
        appendInlineMarkdown(th, cell);
        headTr.appendChild(th);
      });
      thead.appendChild(headTr);
      table.appendChild(thead);

      if (rows.length > 0) {
        const tbody = document.createElement("tbody");
        rows.forEach((row) => {
          const tr = document.createElement("tr");
          for (let c = 0; c < headers.length; c += 1) {
            const td = document.createElement("td");
            appendInlineMarkdown(td, row[c] ?? "");
            tr.appendChild(td);
          }
          tbody.appendChild(tr);
        });
        table.appendChild(tbody);
      }

      tableWrap.appendChild(table);
      container.appendChild(tableWrap);
      continue;
    }

    // Blockquote
    if (/^\s{0,3}>\s?/.test(line)) {
      const quoteLines = [];
      while (i < lines.length && /^\s{0,3}>\s?/.test(lines[i])) {
        quoteLines.push(lines[i].replace(/^\s{0,3}>\s?/, ""));
        i += 1;
      }
      const bq = document.createElement("blockquote");
      quoteLines.forEach((ql, idx) => {
        if (idx > 0) bq.appendChild(document.createElement("br"));
        appendInlineMarkdown(bq, ql);
      });
      container.appendChild(bq);
      continue;
    }

    // Unordered list (rendered with ○ marker via CSS)
    if (/^\s*[-*+]\s+/.test(line)) {
      const ul = document.createElement("ul");
      ul.className = "ans-ul";
      while (i < lines.length && /^\s*[-*+]\s+/.test(lines[i])) {
        const itemText = lines[i].replace(/^\s*[-*+]\s+/, "");
        const li = document.createElement("li");
        appendInlineMarkdown(li, itemText);
        ul.appendChild(li);
        i += 1;
      }
      container.appendChild(ul);
      continue;
    }

    // Ordered list
    if (/^\s*\d+\.\s+/.test(line)) {
      const ol = document.createElement("ol");
      ol.className = "ans-ol";
      while (i < lines.length && /^\s*\d+\.\s+/.test(lines[i])) {
        const itemText = lines[i].replace(/^\s*\d+\.\s+/, "");
        const li = document.createElement("li");
        appendInlineMarkdown(li, itemText);
        ol.appendChild(li);
        i += 1;
      }
      container.appendChild(ol);
      continue;
    }

    // Paragraph (consume until blank line or next block syntax)
    const paraLines = [];
    while (
      i < lines.length &&
      lines[i].trim() &&
      !/^\s*(```|~~~)/.test(lines[i]) &&
      !/^\s{0,3}#{1,6}\s+/.test(lines[i]) &&
      !/^\s*(?:---+|\*\*\*+|___+)\s*$/.test(lines[i]) &&
      !/^\s{0,3}>\s?/.test(lines[i]) &&
      !/^\s*[-*+]\s+/.test(lines[i]) &&
      !/^\s*\d+\.\s+/.test(lines[i]) &&
      !(lines[i].includes("|") && i + 1 < lines.length && isTableSeparatorLine(lines[i + 1]))
    ) {
      paraLines.push(lines[i]);
      i += 1;
    }

    if (paraLines.length > 0) {
      const p = document.createElement("p");
      paraLines.forEach((pl, idx) => {
        if (idx > 0) p.appendChild(document.createElement("br"));
        appendInlineMarkdown(p, pl);
      });
      container.appendChild(p);
    } else {
      i += 1;
    }
  }
}

// ---------------------------------------------------------------------------
// Sidebar, Pinned Contexts & Chat History Rendering
// ---------------------------------------------------------------------------

function applySidebarState() {
  els.appShell.classList.toggle("sidebar-collapsed", !sidebarOpen);
  els.sidebarBackdrop.hidden = !(sidebarOpen && isNarrowViewport());
}

function toggleSidebar(forceState = null, persist = true) {
  sidebarOpen = typeof forceState === "boolean" ? forceState : !sidebarOpen;
  applySidebarState();
  if (persist && !isNarrowViewport()) {
    settings.ui.sidebarOpen = sidebarOpen;
    saveSettings({ ui: { sidebarOpen } }).catch(() => {});
  }
}

function renderPinnedContexts() {
  els.pinnedList.textContent = "";
  els.quickPinList.textContent = "";

  const hasItems = pinnedContexts.length > 0;
  els.pinnedEmptyHint.hidden = hasItems;
  els.quickPinEmpty.hidden = hasItems;

  pinnedContexts.forEach((item) => {
    // Sidebar row
    const li = document.createElement("li");
    li.className = "sb-pinned-item";

    const cb = document.createElement("input");
    cb.type = "checkbox";
    cb.className = "sb-pinned-check";
    cb.checked = item.enabled !== false;
    cb.setAttribute("aria-label", `${item.label || item.text} 활성화`);
    cb.addEventListener("change", () => togglePinnedContext(item.id, cb.checked));

    const body = document.createElement("div");
    body.className = "sb-pinned-body";
    body.addEventListener("click", () => togglePinnedContext(item.id, !(item.enabled !== false)));

    if (item.label) {
      const labelEl = document.createElement("div");
      labelEl.className = "sb-pinned-label";
      labelEl.textContent = item.label;
      body.appendChild(labelEl);
    }

    const textEl = document.createElement("div");
    textEl.className = "sb-pinned-text";
    textEl.textContent = item.text;
    textEl.title = item.text;
    body.appendChild(textEl);

    const delBtn = document.createElement("button");
    delBtn.type = "button";
    delBtn.className = "sb-pinned-del";
    delBtn.textContent = "✕";
    delBtn.title = "고정 맥락 삭제";
    delBtn.setAttribute("aria-label", "고정 맥락 삭제");
    delBtn.addEventListener("click", (e) => {
      e.stopPropagation();
      removePinnedContext(item.id);
    });

    li.appendChild(cb);
    li.appendChild(body);
    li.appendChild(delBtn);
    els.pinnedList.appendChild(li);

    // Quick-pin popover row
    const qLi = document.createElement("li");
    const qLabel = document.createElement("label");
    qLabel.className = "quick-pin-item";
    const qCb = document.createElement("input");
    qCb.type = "checkbox";
    qCb.checked = item.enabled !== false;
    qCb.addEventListener("change", () => togglePinnedContext(item.id, qCb.checked));

    const qText = document.createElement("span");
    qText.textContent = item.label ? `${item.label}: ${truncateText(item.text, 24)}` : truncateText(item.text, 30);
    qText.title = item.text;

    qLabel.appendChild(qCb);
    qLabel.appendChild(qText);
    qLi.appendChild(qLabel);
    els.quickPinList.appendChild(qLi);
  });
}

async function togglePinnedContext(id, enabled) {
  pinnedContexts = pinnedContexts.map((p) => (p.id === id ? { ...p, enabled } : p));
  pinnedContexts = await savePinnedContexts(pinnedContexts);
  renderPinnedContexts();
  updateComposerMasking();
}

async function removePinnedContext(id) {
  pinnedContexts = pinnedContexts.filter((p) => p.id !== id);
  pinnedContexts = await savePinnedContexts(pinnedContexts);
  renderPinnedContexts();
  updateComposerMasking();
}

async function addPinnedContext(label, text) {
  const cleanText = String(text ?? "").trim();
  if (!cleanText) return;
  const cleanLabel = String(label ?? "").trim();
  pinnedContexts = [
    ...pinnedContexts,
    {
      id: generateId("pin"),
      label: cleanLabel,
      text: cleanText,
      enabled: true,
    },
  ];
  pinnedContexts = await savePinnedContexts(pinnedContexts);
  renderPinnedContexts();
  updateComposerMasking();
}

function getSortedFilteredChats() {
  const q = searchFilterQuery.trim().toLowerCase();
  const filtered = q
    ? chats.filter((c) => {
        if ((c.title || "").toLowerCase().includes(q)) return true;
        return (c.turns || []).some((t) => {
          if ((t.questionMasked || "").toLowerCase().includes(q)) return true;
          return (t.versions || []).some((v) =>
            (v.answerMarkdown || "").toLowerCase().includes(q)
          );
        });
      })
    : [...chats];

  filtered.sort((a, b) => {
    if (Boolean(a.pinned) !== Boolean(b.pinned)) {
      return a.pinned ? -1 : 1;
    }
    return (b.updatedAt || 0) - (a.updatedAt || 0);
  });
  return filtered;
}

function renderChatList() {
  els.chatList.textContent = "";
  const list = getSortedFilteredChats();
  els.chatCountBadge.textContent = list.length > 0 ? String(list.length) : "";
  els.chatEmptyHint.hidden = list.length > 0;
  els.chatEmptyHint.textContent = searchFilterQuery.trim()
    ? "일치하는 대화 없음"
    : "저장된 대화 없음";

  list.forEach((chat) => {
    const li = document.createElement("li");
    li.className = "sb-chat-row";
    if (chat.id === currentChat.id && (currentChat.turns?.length || 0) > 0) {
      li.classList.add("active");
    }

    const nameBtn = document.createElement("button");
    nameBtn.type = "button";
    nameBtn.className = "sb-chat-name";
    nameBtn.textContent = chat.title || "새 대화";
    nameBtn.title = chat.title || "새 대화";
    nameBtn.addEventListener("click", () => {
      selectChat(chat.id);
    });

    const actions = document.createElement("div");
    actions.className = "sb-chat-actions";

    const pinBtn = document.createElement("button");
    pinBtn.type = "button";
    pinBtn.className = "sb-chat-pin" + (chat.pinned ? " is-pinned" : "");
    pinBtn.textContent = "📌";
    pinBtn.title = chat.pinned ? "고정 해제" : "대화 상단 고정";
    pinBtn.setAttribute("aria-label", pinBtn.title);
    pinBtn.addEventListener("click", (e) => {
      e.stopPropagation();
      toggleChatPin(chat.id);
    });

    const delBtn = document.createElement("button");
    delBtn.type = "button";
    delBtn.className = "sb-chat-del";
    delBtn.textContent = "✕";
    delBtn.title = "대화 삭제";
    delBtn.setAttribute("aria-label", "대화 삭제");
    delBtn.addEventListener("click", (e) => {
      e.stopPropagation();
      removeChat(chat.id);
    });

    actions.appendChild(pinBtn);
    actions.appendChild(delBtn);

    li.appendChild(nameBtn);
    li.appendChild(actions);
    li.addEventListener("click", () => selectChat(chat.id));
    els.chatList.appendChild(li);
  });
}

async function toggleChatPin(chatId) {
  const target = chats.find((c) => c.id === chatId);
  if (!target) return;
  const updated = await saveChat({ ...target, pinned: !target.pinned });
  if (currentChat.id === updated.id) {
    currentChat = updated;
  }
  chats = await loadChats();
  renderChatList();
}

async function removeChat(chatId) {
  await deleteChat(chatId);
  chats = await loadChats();
  if (currentChat.id === chatId) {
    startNewChat(false);
  } else {
    renderChatList();
  }
}

function selectChat(chatId) {
  const found = chats.find((c) => c.id === chatId);
  if (!found) return;
  currentChat = structuredClone(found);
  renderChatList();
  renderConversation();
  if (isNarrowViewport()) {
    toggleSidebar(false, false);
  }
}

function startNewChat(focusInput = true) {
  currentChat = createChatRecord("새 대화");
  clearComposerDraft();
  renderChatList();
  renderConversation();
  if (isNarrowViewport()) {
    toggleSidebar(false, false);
  }
  if (focusInput) {
    els.composerInput.focus();
  }
}

// ---------------------------------------------------------------------------
// Conversation Rendering (New Chat vs Active Chat)
// ---------------------------------------------------------------------------

function renderTurnElement(turn, turnIndex) {
  const turnEl = document.createElement("article");
  turnEl.className = "turn-block";
  turnEl.dataset.turnId = turn.id;

  // 1. User Question Row
  const qRow = document.createElement("div");
  qRow.className = "user-q-row";

  const bubble = document.createElement("div");
  bubble.className = "user-q-bubble";
  appendMaskedTextNodes(bubble, turn.questionMasked || "", "mask-inline");
  qRow.appendChild(bubble);

  const qActions = document.createElement("div");
  qActions.className = "subtle-actions";

  const copyQBtn = document.createElement("button");
  copyQBtn.type = "button";
  copyQBtn.className = "subtle-btn";
  copyQBtn.textContent = "📋 질문 복사";
  copyQBtn.addEventListener("click", () => {
    copyToClipboard(turn.questionMasked || "", copyQBtn, "✓ 복사됨");
  });

  const rerunBtn = document.createElement("button");
  rerunBtn.type = "button";
  rerunBtn.className = "subtle-btn";
  rerunBtn.textContent = "⟳ 다시 실행";
  rerunBtn.disabled = isSearching;
  rerunBtn.addEventListener("click", () => {
    if (isSearching) return;
    executeSearchTurn({
      existingTurnId: turn.id,
      questionMasked: turn.questionMasked || "",
    });
  });

  qActions.appendChild(copyQBtn);
  qActions.appendChild(rerunBtn);
  qRow.appendChild(qActions);
  turnEl.appendChild(qRow);

  // 2. Assistant Answer Area (active version)
  const versions = Array.isArray(turn.versions) ? turn.versions : [];
  if (versions.length === 0) return turnEl;

  const activeIdx =
    typeof turn.activeVersionIndex === "number" &&
    turn.activeVersionIndex >= 0 &&
    turn.activeVersionIndex < versions.length
      ? turn.activeVersionIndex
      : versions.length - 1;
  const ver = versions[activeIdx];
  const fallbackSearchUrl =
    ver.sourceUrl && isSafeHttpUrl(ver.sourceUrl)
      ? ver.sourceUrl
      : buildGoogleSearchUrl(ver.queryMasked || turn.questionMasked || "");

  const ansBlock = document.createElement("div");
  ansBlock.className = "ans-block";

  if (ver.droppedNotice) {
    const dropNoticeEl = document.createElement("div");
    dropNoticeEl.className = "context-drop-notice";
    dropNoticeEl.textContent = ver.droppedNotice;
    ansBlock.appendChild(dropNoticeEl);
  }

  if (ver.status === "loading") {
    const loadingCard = document.createElement("div");
    loadingCard.className = "loading-card";

    const spinner = document.createElement("div");
    spinner.className = "spinner";
    spinner.setAttribute("aria-hidden", "true");

    const textWrap = document.createElement("div");
    const title = document.createElement("div");
    title.className = "loading-title";
    title.textContent = "구글 AI 개요 검색 중...";
    const sub = document.createElement("div");
    sub.className = "loading-sub";
    sub.textContent = "백그라운드 검색 탭에서 응답 완성을 기다리고 있습니다.";

    textWrap.appendChild(title);
    textWrap.appendChild(sub);
    loadingCard.appendChild(spinner);
    loadingCard.appendChild(textWrap);
    ansBlock.appendChild(loadingCard);
  } else if (ver.status === "error") {
    const errCard = document.createElement("div");
    errCard.className = "error-card";

    const errTitle = document.createElement("div");
    errTitle.className = "error-title";
    errTitle.textContent = "⚠ 구글 AI 개요를 가져오지 못했습니다";

    const errDesc = document.createElement("div");
    errDesc.className = "error-desc";
    errDesc.textContent =
      ver.error ||
      "이 검색어에 AI 개요가 표시되지 않았거나 응답 시간을 초과했습니다. 문장을 설명·비교형으로 다듬어 다시 시도해 보세요.";

    const errBtns = document.createElement("div");
    errBtns.className = "error-btns";

    const retryBtn = document.createElement("button");
    retryBtn.type = "button";
    retryBtn.className = "retry-btn";
    retryBtn.textContent = "⟳ 다시 시도";
    retryBtn.disabled = isSearching;
    retryBtn.addEventListener("click", () => {
      if (isSearching) return;
      executeSearchTurn({
        existingTurnId: turn.id,
        questionMasked: turn.questionMasked || "",
      });
    });

    const origBtn = document.createElement("button");
    origBtn.type = "button";
    origBtn.className = "orig-btn";
    origBtn.textContent = "🔗 구글 원본 열기";
    origBtn.addEventListener("click", () => {
      openExternalUrl(fallbackSearchUrl);
    });

    errBtns.appendChild(retryBtn);
    errBtns.appendChild(origBtn);
    errCard.appendChild(errTitle);
    errCard.appendChild(errDesc);
    errCard.appendChild(errBtns);
    ansBlock.appendChild(errCard);
  } else {
    // Done state: Safe Markdown body + bottom toolbar
    const mdContainer = document.createElement("div");
    mdContainer.className = "ans-markdown";
    renderSafeMarkdown(ver.answerMarkdown || "", mdContainer);
    ansBlock.appendChild(mdContainer);

    const toolbar = document.createElement("div");
    toolbar.className = "ans-toolbar";

    const leftActions = document.createElement("div");
    leftActions.className = "subtle-actions";

    const copyAllBtn = document.createElement("button");
    copyAllBtn.type = "button";
    copyAllBtn.className = "subtle-btn";
    copyAllBtn.style.fontWeight = "600";
    copyAllBtn.style.color = "#1f1f1f";
    copyAllBtn.textContent = "📋 답변 전체 복사";
    copyAllBtn.addEventListener("click", () => {
      copyToClipboard(ver.answerMarkdown || "", copyAllBtn, "✓ 전체 복사됨");
    });

    const openOrigBtn = document.createElement("button");
    openOrigBtn.type = "button";
    openOrigBtn.className = "subtle-btn";
    openOrigBtn.textContent = "🔗 구글 원본 열기";
    openOrigBtn.addEventListener("click", () => {
      openExternalUrl(fallbackSearchUrl);
    });

    leftActions.appendChild(copyAllBtn);
    leftActions.appendChild(openOrigBtn);

    if (versions.length > 1) {
      const switcher = document.createElement("div");
      switcher.className = "version-switcher";

      const prevBtn = document.createElement("button");
      prevBtn.type = "button";
      prevBtn.className = "ver-btn";
      prevBtn.textContent = "‹";
      prevBtn.title = "이전 답변 버전";
      prevBtn.disabled = activeIdx <= 0;
      prevBtn.addEventListener("click", () => switchTurnVersion(turnIndex, activeIdx - 1));

      const countSpan = document.createElement("span");
      countSpan.textContent = `${activeIdx + 1} / ${versions.length}`;

      const nextBtn = document.createElement("button");
      nextBtn.type = "button";
      nextBtn.className = "ver-btn";
      nextBtn.textContent = "›";
      nextBtn.title = "다음 답변 버전";
      nextBtn.disabled = activeIdx >= versions.length - 1;
      nextBtn.addEventListener("click", () => switchTurnVersion(turnIndex, activeIdx + 1));

      switcher.appendChild(prevBtn);
      switcher.appendChild(countSpan);
      switcher.appendChild(nextBtn);
      leftActions.appendChild(switcher);
    }

    toolbar.appendChild(leftActions);

    const safeSources = (ver.sources || []).filter((s) => s && isSafeHttpUrl(s.url));
    if (safeSources.length > 0) {
      const pillsWrap = document.createElement("div");
      pillsWrap.className = "src-pills";
      safeSources.slice(0, 6).forEach((src) => {
        const pill = document.createElement("button");
        pill.type = "button";
        pill.className = "src-pill";
        pill.textContent = `${src.title || src.url} ↗`;
        pill.title = src.url;
        pill.addEventListener("click", () => openExternalUrl(src.url));
        pillsWrap.appendChild(pill);
      });
      toolbar.appendChild(pillsWrap);
    }

    ansBlock.appendChild(toolbar);
  }

  // Collapsible Sent Query viewer (for any version that has queryMasked)
  if (ver.queryMasked) {
    const details = document.createElement("details");
    details.className = "sent-query-details";

    const summary = document.createElement("summary");
    summary.className = "sent-query-toggle";
    summary.textContent = "전송 쿼리 보기";

    const box = document.createElement("div");
    box.className = "sent-query-box";

    const meta = document.createElement("div");
    meta.className = "sent-query-meta";
    meta.textContent = `${ver.queryMasked.length.toLocaleString()} / ${DEFAULT_MAX_CHARS.toLocaleString()}자`;
    box.appendChild(meta);

    const body = document.createElement("div");
    appendMaskedTextNodes(body, ver.queryMasked, "mask-inline");
    box.appendChild(body);

    details.appendChild(summary);
    details.appendChild(box);
    ansBlock.appendChild(details);
  }

  turnEl.appendChild(ansBlock);
  return turnEl;
}

async function switchTurnVersion(turnIndex, nextVersionIndex) {
  const turn = currentChat.turns?.[turnIndex];
  if (!turn || !Array.isArray(turn.versions)) return;
  if (nextVersionIndex < 0 || nextVersionIndex >= turn.versions.length) return;
  turn.activeVersionIndex = nextVersionIndex;
  currentChat = await saveChat(currentChat);
  chats = await loadChats();
  renderConversation(false);
}

function renderConversation(scrollToBottom = true) {
  const hasTurns = Array.isArray(currentChat.turns) && currentChat.turns.length > 0;

  els.topbarTitle.textContent = hasTurns ? currentChat.title || "새 대화" : "새 채팅";
  els.chatCanvas.classList.toggle("is-new-chat", !hasTurns);
  els.heroSection.hidden = hasTurns;
  els.chatScroll.hidden = !hasTurns;

  els.chatScroll.textContent = "";
  if (hasTurns) {
    currentChat.turns.forEach((turn, idx) => {
      els.chatScroll.appendChild(renderTurnElement(turn, idx));
    });
    if (scrollToBottom) {
      requestAnimationFrame(() => {
        els.chatScroll.scrollTop = els.chatScroll.scrollHeight;
      });
    }
  }
}

// ---------------------------------------------------------------------------
// Composer, Real-Time Masking & Inline Preview
// ---------------------------------------------------------------------------

function autoResizeComposer() {
  const ta = els.composerInput;
  ta.style.height = "auto";
  ta.style.height = `${Math.min(ta.scrollHeight, 140)}px`;
}

function clearComposerDraft() {
  draftRaw = "";
  draftMasked = "";
  manualPreviewEdited = false;
  disabledMaskKeys.clear();
  lastMaskResult = { maskedText: "", detections: [], segments: [] };
  els.composerInput.value = "";
  els.maskedPreviewInput.value = "";
  autoResizeComposer();
  updateComposerMasking();
}

function updateMaskToggleButton() {
  els.btnMaskToggle.setAttribute("aria-pressed", maskingActive ? "true" : "false");
  els.btnMaskToggle.classList.toggle("is-off", !maskingActive);
  els.btnMaskToggle.textContent = maskingActive ? "🛡 마스킹 켜짐" : "🛡 마스킹 꺼짐";
}

function renderInlinePreviewArea() {
  const hasInput = draftRaw.trim().length > 0;
  const shouldShow =
    hasInput &&
    (lastMaskResult.detections.length > 0 || settings.ui?.showInlinePreview !== false);

  els.inlineMaskBox.hidden = !shouldShow;
  if (!shouldShow) return;

  // Highlighted *** preview
  els.imHighlightPreview.textContent = "";
  appendMaskedTextNodes(els.imHighlightPreview, draftMasked, "hl-mask");

  // Sync editable textarea if not currently manually overridden
  if (els.maskedPreviewInput.value !== draftMasked) {
    els.maskedPreviewInput.value = draftMasked;
  }

  // Clickable detection chips
  els.imChips.textContent = "";
  lastMaskResult.detections.forEach((det) => {
    const chip = document.createElement("button");
    chip.type = "button";
    chip.className = "det-chip" + (det.enabled ? "" : " off");
    const shortOrig = truncateText(det.original, 20);
    chip.textContent = `${det.label} (${shortOrig}) ${det.enabled ? "✓" : "해제됨"}`;
    chip.title = `${det.label}: ${det.original} — 클릭하여 마스킹 ${det.enabled ? "해제" : "적용"}`;
    chip.addEventListener("click", () => {
      if (disabledMaskKeys.has(det.key)) {
        disabledMaskKeys.delete(det.key);
      } else {
        disabledMaskKeys.add(det.key);
      }
      manualPreviewEdited = false;
      updateComposerMasking();
    });
    els.imChips.appendChild(chip);
  });

  // Char counter based on full assembled query (pinned + history + current)
  const assembled = buildSearchQuery({
    pinnedContexts,
    turns: currentChat.turns || [],
    currentQuestion: draftMasked,
  });
  const isOverflow = assembled.exceededLimit || assembled.droppedQuestions.length > 0;
  let suffix = "";
  if (assembled.droppedQuestions.length > 0 && assembled.exceededLimit) {
    suffix = ` (이전 질문 ${assembled.droppedQuestions.length}건 제외 · 초과 진행)`;
  } else if (assembled.droppedQuestions.length > 0) {
    suffix = ` (이전 질문 ${assembled.droppedQuestions.length}건 제외)`;
  } else if (assembled.exceededLimit) {
    suffix = " (1,000자 초과 그대로 진행)";
  }
  els.imCharCount.textContent = `${assembled.charCount.toLocaleString()} / ${DEFAULT_MAX_CHARS.toLocaleString()}자${suffix}`;
  els.imCharCount.classList.toggle("is-over", isOverflow);
}

function updateComposerMasking() {
  els.composerTip.hidden = draftRaw.length > 0;

  const cleanTrimmed = draftRaw.trim();
  const isClearCmd = cleanTrimmed.toLowerCase() === "/clear";

  if (cleanTrimmed.length === 0) {
    lastMaskResult = { maskedText: "", detections: [], segments: [] };
    if (!manualPreviewEdited) {
      draftMasked = "";
    }
  } else if (isClearCmd) {
    lastMaskResult = { maskedText: cleanTrimmed, detections: [], segments: [] };
    draftMasked = cleanTrimmed;
  } else if (maskingActive) {
    lastMaskResult = maskText(draftRaw, settings.masking, disabledMaskKeys);
    if (!manualPreviewEdited) {
      draftMasked = lastMaskResult.maskedText;
    }
  } else {
    lastMaskResult = { maskedText: draftRaw, detections: [], segments: [] };
    if (!manualPreviewEdited) {
      draftMasked = draftRaw;
    }
  }

  const effectiveQuestion = draftMasked.trim();
  els.btnSend.disabled = isSearching || !effectiveQuestion;
  if (isClearCmd) {
    els.inlineMaskBox.hidden = true;
  } else {
    renderInlinePreviewArea();
  }
}

async function clearCurrentConversation() {
  const wasPersisted = chats.some((c) => c.id === currentChat.id);
  currentChat.turns = [];
  currentChat.title = "새 대화";
  currentChat.updatedAt = Date.now();

  if (wasPersisted) {
    currentChat = await saveChat(currentChat);
    chats = await loadChats();
  } else {
    currentChat = createChatRecord("새 대화");
  }

  clearComposerDraft();
  renderChatList();
  renderConversation();
  updateComposerMasking();
  showToast("현재 대화와 이전 맥락을 초기화했습니다.");
  els.composerInput.focus();
}

// ---------------------------------------------------------------------------
// Search Execution Flow
// ---------------------------------------------------------------------------

function formatDroppedNotice(droppedQuestions, { isRetry = false, isRetrying = false } = {}) {
  if (!Array.isArray(droppedQuestions) || droppedQuestions.length === 0) return "";
  const formatted = droppedQuestions
    .map((q) => `"${truncateText(q, 50)}"`)
    .join(", ");
  if (isRetrying) {
    return `1,000자 초과 검색 실패로 이전 질문 ${droppedQuestions.length}건을 제외하고 다시 시도하는 중: ${formatted}`;
  }
  if (isRetry) {
    return `1,000자 초과 검색 실패로 이전 질문 ${droppedQuestions.length}건 제외 후 재시도됨: ${formatted}`;
  }
  return `1,000자 초과로 이전 질문 ${droppedQuestions.length}건 제외됨: ${formatted}`;
}

function extractAnswerResult(res) {
  const answerText =
    typeof res?.answerMarkdown === "string"
      ? res.answerMarkdown
      : typeof res?.markdown === "string"
      ? res.markdown
      : typeof res?.answer === "string"
      ? res.answer
      : "";

  const isSuccess =
    (res?.ok === true || res?.success === true || (!res?.error && answerText.trim().length > 0)) &&
    answerText.trim().length > 0;

  return { answerText, isSuccess };
}

async function executeSearchTurn({ existingTurnId = null, questionMasked }) {
  const cleanQuestion = String(questionMasked ?? "").trim();
  if (!cleanQuestion || isSearching) return;

  isSearching = true;
  els.btnSend.disabled = true;

  const isFirstTurn = !existingTurnId && (!currentChat.turns || currentChat.turns.length === 0);
  if (isFirstTurn && (!currentChat.title || currentChat.title === "새 대화")) {
    currentChat.title = truncateText(cleanQuestion, 28) || "새 대화";
  }

  let priorTurns = currentChat.turns || [];
  let targetTurnId = existingTurnId;
  if (existingTurnId) {
    const idx = priorTurns.findIndex((t) => t.id === existingTurnId);
    priorTurns = idx >= 0 ? priorTurns.slice(0, idx) : priorTurns;
  } else {
    targetTurnId = generateId("turn");
  }

  let activeBuilt = buildSearchQuery({
    pinnedContexts,
    turns: priorTurns,
    currentQuestion: cleanQuestion,
  });
  let activeSearchUrl = buildGoogleSearchUrl(activeBuilt.query);
  const versionId = generateId("ver");
  const initialNotice = formatDroppedNotice(activeBuilt.droppedQuestions);

  addTurnVersion(currentChat, targetTurnId, {
    id: versionId,
    questionMasked: cleanQuestion,
    answerMarkdown: "",
    sourceUrl: activeSearchUrl,
    queryMasked: activeBuilt.query,
    droppedQuestions: activeBuilt.droppedQuestions,
    droppedNotice: initialNotice,
    createdAt: Date.now(),
    status: "loading",
  });

  renderConversation(true);
  renderChatList();

  let res = await sendRuntimeMessage({
    type: "SEARCH_AI_OVERVIEW",
    query: activeBuilt.query,
    url: activeSearchUrl,
    chatId: currentChat.id,
    turnId: targetTurnId,
  });

  let { answerText, isSuccess } = extractAnswerResult(res);
  let retriedWithTwoDropped = false;

  const turn = currentChat.turns.find((t) => t.id === targetTurnId);
  const ver = turn?.versions?.find((v) => v.id === versionId);

  // If sent over 1,000 chars and failed (non-CAPTCHA) while more prior turns can be dropped,
  // drop 2 oldest prior turns total and automatically retry once.
  const canRetryOverLimit =
    !isSuccess &&
    res?.status !== "captcha" &&
    activeBuilt.exceededLimit &&
    activeBuilt.totalValidTurnCount > activeBuilt.droppedQuestions.length;

  if (canRetryOverLimit) {
    const retryDropCount = Math.min(2, activeBuilt.totalValidTurnCount);
    const retryBuilt = buildSearchQuery({
      pinnedContexts,
      turns: priorTurns,
      currentQuestion: cleanQuestion,
      dropOldestCount: retryDropCount,
    });
    if (retryBuilt.droppedQuestions.length > activeBuilt.droppedQuestions.length) {
      retriedWithTwoDropped = true;
      activeBuilt = retryBuilt;
      activeSearchUrl = buildGoogleSearchUrl(activeBuilt.query);

      if (ver) {
        ver.queryMasked = activeBuilt.query;
        ver.sourceUrl = activeSearchUrl;
        ver.droppedQuestions = activeBuilt.droppedQuestions;
        ver.droppedNotice = formatDroppedNotice(activeBuilt.droppedQuestions, {
          isRetrying: true,
        });
      }
      renderConversation(true);

      res = await sendRuntimeMessage({
        type: "SEARCH_AI_OVERVIEW",
        query: activeBuilt.query,
        url: activeSearchUrl,
        chatId: currentChat.id,
        turnId: targetTurnId,
      });
      ({ answerText, isSuccess } = extractAnswerResult(res));
    }
  }

  if (ver) {
    if (retriedWithTwoDropped) {
      ver.droppedNotice = formatDroppedNotice(activeBuilt.droppedQuestions, {
        isRetry: true,
      });
    } else if (activeBuilt.droppedQuestions.length > 0) {
      ver.droppedNotice = formatDroppedNotice(activeBuilt.droppedQuestions);
    } else {
      delete ver.droppedNotice;
    }

    if (isSuccess) {
      ver.status = "done";
      ver.answerMarkdown = answerText;
      ver.sourceUrl = isSafeHttpUrl(res?.sourceUrl)
        ? res.sourceUrl
        : isSafeHttpUrl(res?.url)
        ? res.url
        : activeSearchUrl;
      ver.sources = Array.isArray(res?.sources)
        ? res.sources.filter((s) => s && isSafeHttpUrl(s.url))
        : [];
      delete ver.error;
    } else {
      ver.status = "error";
      ver.error =
        res?.errorMessage ||
        res?.error ||
        res?.message ||
        "이 검색어에 AI 개요가 표시되지 않았거나 응답 시간을 초과했습니다.";
      if (isSafeHttpUrl(res?.sourceUrl)) {
        ver.sourceUrl = res.sourceUrl;
      }
    }
    ver.createdAt = Date.now();
  }

  isSearching = false;
  currentChat = await saveChat(currentChat);
  chats = await loadChats();
  renderChatList();
  renderConversation(true);
  updateComposerMasking();
}

function handleSendDraft() {
  if (isSearching) return;
  if (draftRaw.trim().toLowerCase() === "/clear" || draftMasked.trim().toLowerCase() === "/clear") {
    clearCurrentConversation();
    return;
  }
  const fallbackMasked = maskingActive
    ? maskText(draftRaw, settings.masking, disabledMaskKeys).maskedText
    : draftRaw;
  const questionMasked = (draftMasked || fallbackMasked).trim();
  if (!questionMasked) return;

  if (!stripMaskTokensForSearch(questionMasked)) {
    showToast("마스킹 대상을 제외하면 검색할 내용이 없습니다. 질문 문장을 함께 입력해 주세요.");
    return;
  }

  // Discard raw input immediately once sent — only masked text proceeds
  clearComposerDraft();
  executeSearchTurn({ questionMasked });
}

// ---------------------------------------------------------------------------
// Dynamic Shortcuts & In-App Keyboard Handling
// ---------------------------------------------------------------------------

function updateShortcutHintLine() {
  const hideKey = settings.ui?.shortcuts?.hide || "Escape";
  const newChatKey = settings.ui?.shortcuts?.newChat || "Ctrl+N";
  els.shortcutHintLine.textContent = `전역 단축키: ${globalShortcutText} · 숨김: ${hideKey} · 새 채팅: ${newChatKey} · /clear 초기화 · Enter 전송`;
}

async function refreshGlobalShortcut() {
  let foundShortcut = "";
  const res = await sendRuntimeMessage({ type: "GET_COMMANDS" });
  const list = Array.isArray(res)
    ? res
    : Array.isArray(res?.commands)
    ? res.commands
    : null;

  if (list) {
    const cmd = list.find((c) => c && c.name === "toggle-chat") || list[0];
    if (cmd) {
      foundShortcut = cmd.shortcut || "미지정";
    }
  } else if (globalThis?.chrome?.commands?.getAll) {
    try {
      const cmds = await globalThis.chrome.commands.getAll();
      const cmd = cmds.find((c) => c && c.name === "toggle-chat") || cmds[0];
      if (cmd) foundShortcut = cmd.shortcut || "미지정";
    } catch {
      // Ignore outside extension context
    }
  }

  globalShortcutText = foundShortcut || "Ctrl+Space";
  updateShortcutHintLine();
}

function normalizeKeyName(key) {
  const k = String(key ?? "").toLowerCase();
  if (k === "esc") return "escape";
  if (k === " ") return "space";
  return k;
}

function matchesShortcut(event, shortcutStr) {
  if (!shortcutStr || typeof shortcutStr !== "string") return false;
  const parts = shortcutStr
    .split("+")
    .map((p) => p.trim().toLowerCase())
    .filter(Boolean);
  if (parts.length === 0) return false;

  const needCtrl = parts.includes("ctrl") || parts.includes("control");
  const needAlt = parts.includes("alt");
  const needShift = parts.includes("shift");
  const needMeta = parts.includes("meta") || parts.includes("cmd") || parts.includes("command");
  const mainKey = parts.find(
    (p) => !["ctrl", "control", "alt", "shift", "meta", "cmd", "command"].includes(p)
  );
  if (!mainKey) return false;

  if (
    event.ctrlKey !== needCtrl ||
    event.altKey !== needAlt ||
    event.shiftKey !== needShift ||
    event.metaKey !== needMeta
  ) {
    return false;
  }

  return normalizeKeyName(event.key) === normalizeKeyName(mainKey);
}

function handleGlobalKeydown(event) {
  if (event.isComposing || event.keyCode === 229) return;

  const uiShortcuts = settings.ui?.shortcuts || DEFAULT_SETTINGS.ui.shortcuts;

  if (matchesShortcut(event, uiShortcuts.hide || "Escape")) {
    if (!els.quickPinPopover.hidden) {
      event.preventDefault();
      closeQuickPinPopover();
      return;
    }
    if (!els.newPinnedForm.hidden) {
      event.preventDefault();
      els.newPinnedForm.hidden = true;
      return;
    }
    if (sidebarOpen && isNarrowViewport()) {
      event.preventDefault();
      toggleSidebar(false, false);
      return;
    }
    event.preventDefault();
    sendRuntimeMessage({ type: "HIDE_CHAT_WINDOW" });
    return;
  }

  if (matchesShortcut(event, uiShortcuts.newChat || "Ctrl+N")) {
    event.preventDefault();
    startNewChat(true);
    return;
  }

  if (matchesShortcut(event, uiShortcuts.focusInput || "Ctrl+L")) {
    event.preventDefault();
    els.composerInput.focus();
  }
}

// ---------------------------------------------------------------------------
// Document Picture-in-Picture Controls
// ---------------------------------------------------------------------------

function syncStylesToPipWindow(targetDoc) {
  const linkNodes = document.querySelectorAll('link[rel="stylesheet"]');
  linkNodes.forEach((node) => {
    const clonedLink = targetDoc.createElement("link");
    clonedLink.rel = "stylesheet";
    clonedLink.href = node.href;
    targetDoc.head.appendChild(clonedLink);
  });

  const styleNodes = document.querySelectorAll("style");
  styleNodes.forEach((node) => {
    const clonedStyle = targetDoc.createElement("style");
    clonedStyle.textContent = node.textContent;
    targetDoc.head.appendChild(clonedStyle);
  });
}

async function togglePipMode() {
  if (pipWindow) {
    pipWindow.close();
    return;
  }

  const docPip = window.documentPictureInPicture;
  if (!docPip || typeof docPip.requestWindow !== "function") {
    showToast("이 브라우저에서는 Document PiP를 지원하지 않습니다.");
    return;
  }

  try {
    const win = await docPip.requestWindow({
      width: 440,
      height: 760,
    });
    pipWindow = win;
    win.document.title = document.title;
    syncStylesToPipWindow(win.document);
    win.document.body.appendChild(els.appRoot);

    els.btnPipToggle.classList.add("pin-on");
    els.btnPipToggle.title = "PiP 고정 해제";

    const pipKeyHandler = (e) => handleGlobalKeydown(e);
    win.document.addEventListener("keydown", pipKeyHandler);

    win.addEventListener("pagehide", () => {
      win.document.removeEventListener("keydown", pipKeyHandler);
      pipWindow = null;
      document.body.appendChild(els.appRoot);
      els.btnPipToggle.classList.remove("pin-on");
      els.btnPipToggle.title = "항상 위 (PiP) 고정";
      applySidebarState();
    });
  } catch (err) {
    showToast("PiP 창을 열지 못했습니다.");
    console.warn("Document PiP error:", err);
  }
}

// ---------------------------------------------------------------------------
// Quick Pin Popover Helpers
// ---------------------------------------------------------------------------

function openQuickPinPopover() {
  els.quickPinPopover.hidden = false;
  els.btnQuickPinMenu.setAttribute("aria-expanded", "true");
}

function closeQuickPinPopover() {
  els.quickPinPopover.hidden = true;
  els.btnQuickPinMenu.setAttribute("aria-expanded", "false");
}

// ---------------------------------------------------------------------------
// Event Wiring & Initialization
// ---------------------------------------------------------------------------

function bindEvents() {
  // Sidebar toggles & search
  els.btnSidebarCollapse.addEventListener("click", () => toggleSidebar(false));
  els.btnTopSidebarToggle.addEventListener("click", () => toggleSidebar());
  els.sidebarBackdrop.addEventListener("click", () => toggleSidebar(false, false));

  els.btnSearchToggle.addEventListener("click", () => {
    searchFilterOpen = !searchFilterOpen;
    els.sbSearchWrap.hidden = !searchFilterOpen;
    if (searchFilterOpen) {
      els.sbSearchInput.focus();
    } else {
      searchFilterQuery = "";
      els.sbSearchInput.value = "";
      renderChatList();
    }
  });

  els.sbSearchInput.addEventListener("input", () => {
    searchFilterQuery = els.sbSearchInput.value;
    renderChatList();
  });

  // Navigation & Settings
  els.btnSbNewChat.addEventListener("click", () => startNewChat(true));
  els.btnTopNewChat.addEventListener("click", () => startNewChat(true));
  els.btnSbMaskRules.addEventListener("click", openOptionsPage);
  els.btnSbSettings.addEventListener("click", openOptionsPage);
  els.btnTopSettings.addEventListener("click", openOptionsPage);

  // Pinned context creation in sidebar
  els.btnAddPinnedContext.addEventListener("click", () => {
    els.newPinnedForm.hidden = !els.newPinnedForm.hidden;
    if (!els.newPinnedForm.hidden) {
      els.newPinnedText.focus();
    }
  });

  els.btnCancelPinned.addEventListener("click", () => {
    els.newPinnedForm.hidden = true;
    els.newPinnedLabel.value = "";
    els.newPinnedText.value = "";
  });

  els.newPinnedForm.addEventListener("submit", async (e) => {
    e.preventDefault();
    const label = els.newPinnedLabel.value;
    const text = els.newPinnedText.value;
    if (!text.trim()) return;
    await addPinnedContext(label, text);
    els.newPinnedLabel.value = "";
    els.newPinnedText.value = "";
    els.newPinnedForm.hidden = true;
  });

  // Quick-pin menu in composer
  els.btnQuickPinMenu.addEventListener("click", (e) => {
    e.stopPropagation();
    if (els.quickPinPopover.hidden) {
      openQuickPinPopover();
    } else {
      closeQuickPinPopover();
    }
  });

  els.btnQuickPinAdd.addEventListener("click", () => {
    closeQuickPinPopover();
    if (!sidebarOpen) {
      toggleSidebar(true, false);
    }
    els.newPinnedForm.hidden = false;
    els.newPinnedText.focus();
  });

  document.addEventListener("click", (e) => {
    if (!els.quickPinPopover.hidden) {
      const target = e.target;
      if (
        target instanceof Node &&
        !els.quickPinPopover.contains(target) &&
        !els.btnQuickPinMenu.contains(target)
      ) {
        closeQuickPinPopover();
      }
    }
  });

  // Mask toggle pill
  els.btnMaskToggle.addEventListener("click", () => {
    maskingActive = !maskingActive;
    manualPreviewEdited = false;
    updateMaskToggleButton();
    updateComposerMasking();
  });

  // Slash command menu (/clear)
  const updateSlashMenu = () => {
    if (!els.slashCommandMenu) return;
    const val = (els.composerInput.value || "").trimStart();
    const shouldShow = val.startsWith("/") && "/clear".startsWith(val.toLowerCase());
    els.slashCommandMenu.hidden = !shouldShow;
  };

  if (els.slashCommandMenu) {
    els.slashCommandMenu.addEventListener("click", (e) => {
      const btn = e.target.closest(".slash-item");
      if (!btn) return;
      const cmd = btn.dataset.cmd || "/clear";
      els.composerInput.value = cmd;
      draftRaw = cmd;
      els.slashCommandMenu.hidden = true;
      handleSendDraft();
    });
  }

  // Composer input & paste
  const handleComposerChange = () => {
    draftRaw = els.composerInput.value;
    manualPreviewEdited = false;
    autoResizeComposer();
    updateComposerMasking();
    updateSlashMenu();
  };

  els.composerInput.addEventListener("input", handleComposerChange);
  els.composerInput.addEventListener("paste", () => {
    requestAnimationFrame(handleComposerChange);
  });

  els.composerInput.addEventListener("keydown", (e) => {
    if (els.slashCommandMenu && !els.slashCommandMenu.hidden) {
      if (e.key === "Escape") {
        e.preventDefault();
        els.slashCommandMenu.hidden = true;
        return;
      }
      if (e.key === "Tab") {
        e.preventDefault();
        els.composerInput.value = "/clear";
        draftRaw = "/clear";
        updateComposerMasking();
        updateSlashMenu();
        return;
      }
      if (e.key === "Enter" && !e.shiftKey && !e.isComposing && e.keyCode !== 229) {
        e.preventDefault();
        els.composerInput.value = "/clear";
        draftRaw = "/clear";
        els.slashCommandMenu.hidden = true;
        handleSendDraft();
        return;
      }
    }
    if (e.key === "Enter" && !e.shiftKey && !e.isComposing && e.keyCode !== 229) {
      e.preventDefault();
      handleSendDraft();
    }
  });

  els.btnSend.addEventListener("click", handleSendDraft);

  // Direct edit in Inline Masking Preview
  els.maskedPreviewInput.addEventListener("input", () => {
    manualPreviewEdited = true;
    draftMasked = els.maskedPreviewInput.value;
    els.btnSend.disabled = isSearching || !draftMasked.trim();
    renderInlinePreviewArea();
  });

  // PiP Controls
  els.btnPipToggle.addEventListener("click", togglePipMode);

  // Global keyboard shortcuts & focus refresh
  document.addEventListener("keydown", handleGlobalKeydown);

  window.addEventListener("focus", () => {
    refreshGlobalShortcut();
  });

  window.addEventListener("resize", () => {
    applySidebarState();
    if (!pipWindow && settings.ui?.rememberBounds) {
      if (resizeBoundsTimer) clearTimeout(resizeBoundsTimer);
      resizeBoundsTimer = setTimeout(() => {
        saveSettings({
          ui: {
            bounds: {
              width: window.outerWidth,
              height: window.outerHeight,
              left: window.screenX,
              top: window.screenY,
            },
          },
        }).catch(() => {});
      }, 400);
    }
  });

  // React to settings / pinned context / chats changes across tabs & popup
  const storageOnChanged = globalThis?.chrome?.storage?.onChanged;
  if (storageOnChanged && typeof storageOnChanged.addListener === "function") {
    storageOnChanged.addListener(async (changes, areaName) => {
      if (areaName !== "local") return;
      if (changes.gsearch_settings) {
        settings = await loadSettings();
        updateShortcutHintLine();
        updateComposerMasking();
      }
      if (changes.gsearch_pinned_contexts) {
        pinnedContexts = await loadPinnedContexts();
        renderPinnedContexts();
        updateComposerMasking();
      }
      if (changes.gsearch_chats && !isSearching) {
        chats = await loadChats();
        const refreshedCurrent = chats.find((c) => c.id === currentChat.id);
        if (refreshedCurrent) {
          currentChat = refreshedCurrent;
          renderConversation();
        }
        renderChatList();
      }
    });
  }
}

async function init() {
  const [loadedSettings, loadedPins, loadedChats] = await Promise.all([
    loadSettings(),
    loadPinnedContexts(),
    loadChats(),
  ]);

  settings = loadedSettings;
  pinnedContexts = loadedPins;
  chats = loadedChats;

  // Default collapsed when width <= 560px or settings.ui.sidebarOpen is false
  sidebarOpen = !isNarrowViewport() && Boolean(settings.ui?.sidebarOpen);

  applySidebarState();
  updateMaskToggleButton();
  renderPinnedContexts();
  renderChatList();
  renderConversation();
  updateComposerMasking();
  bindEvents();
  await refreshGlobalShortcut();

  els.composerInput.focus();
}

init();
