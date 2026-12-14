const SETTINGS_KEY = "gsearch_settings";
const PINNED_CONTEXTS_KEY = "gsearch_pinned_contexts";
const CHATS_KEY = "gsearch_chats";

export const DEFAULT_SETTINGS = {
  masking: {
    enabled: {
      userPath: true,
      ipv4: true,
      ipv6: true,
      mac: true,
      t1: true,
      t2: true,
      t3: true,
      fqdn: true,
    },
    prefixes: ["web", "was", "db", "s", "zevu", "pk"],
    customRules: [
      {
        id: "custom-zevu",
        name: "zevu5_123 형태",
        pattern: "\\b(P)\\d_\\d{3}\\b",
        enabled: true,
      },
      {
        id: "custom-pk3",
        name: "pk3host100 형태",
        pattern: "\\b(P)\\d[a-z]+\\d{3}\\b",
        enabled: true,
      },
    ],
    extraDomains: [],
    exclusions: ["localhost", "example.com", "google.com", "redhat.com"],
  },
  ui: {
    sidebarOpen: false,
    showInlinePreview: true,
    rememberBounds: true,
    bounds: { width: 440, height: 760, left: null, top: null },
    shortcuts: { hide: "Escape", newChat: "Ctrl+N", focusInput: "Ctrl+L" },
  },
};

const memoryStore = new Map();

function cloneValue(val) {
  if (val === undefined) return undefined;
  return JSON.parse(JSON.stringify(val));
}

function isPlainObject(val) {
  return val !== null && typeof val === "object" && !Array.isArray(val);
}

function deepMerge(...sources) {
  let result = {};
  for (const src of sources) {
    if (!isPlainObject(src)) continue;
    for (const key of Object.keys(src)) {
      const val = src[key];
      if (val === undefined) continue;
      if (isPlainObject(val)) {
        result[key] = deepMerge(isPlainObject(result[key]) ? result[key] : {}, val);
      } else if (Array.isArray(val)) {
        result[key] = cloneValue(val);
      } else {
        result[key] = val;
      }
    }
  }
  return result;
}

function getChromeStorageLocal() {
  const storage = globalThis?.chrome?.storage?.local;
  if (storage && typeof storage.get === "function" && typeof storage.set === "function") {
    return storage;
  }
  return null;
}

async function storageGet(key) {
  const chromeLocal = getChromeStorageLocal();
  if (chromeLocal) {
    const result = await new Promise((resolve, reject) => {
      try {
        const maybePromise = chromeLocal.get([key], (items) => {
          const err = globalThis?.chrome?.runtime?.lastError;
          if (err) reject(new Error(err.message));
          else resolve(items);
        });
        if (maybePromise && typeof maybePromise.then === "function") {
          maybePromise.then(resolve, reject);
        }
      } catch (err) {
        reject(err);
      }
    });
    return result?.[key];
  }
  return memoryStore.has(key) ? cloneValue(memoryStore.get(key)) : undefined;
}

async function storageSet(key, value) {
  const cloned = cloneValue(value);
  const chromeLocal = getChromeStorageLocal();
  if (chromeLocal) {
    await new Promise((resolve, reject) => {
      try {
        const maybePromise = chromeLocal.set({ [key]: cloned }, () => {
          const err = globalThis?.chrome?.runtime?.lastError;
          if (err) reject(new Error(err.message));
          else resolve();
        });
        if (maybePromise && typeof maybePromise.then === "function") {
          maybePromise.then(resolve, reject);
        }
      } catch (err) {
        reject(err);
      }
    });
    return;
  }
  memoryStore.set(key, cloned);
}

export function _clearMemoryStorage() {
  memoryStore.clear();
}

function generateId(prefix) {
  if (typeof globalThis?.crypto?.randomUUID === "function") {
    return `${prefix}-${globalThis.crypto.randomUUID()}`;
  }
  return `${prefix}-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
}

export async function loadSettings() {
  const stored = await storageGet(SETTINGS_KEY);
  return deepMerge(DEFAULT_SETTINGS, isPlainObject(stored) ? stored : {});
}

export async function saveSettings(settings) {
  const current = await loadSettings();
  const merged = deepMerge(DEFAULT_SETTINGS, current, isPlainObject(settings) ? settings : {});
  await storageSet(SETTINGS_KEY, merged);
  return cloneValue(merged);
}

export async function resetSettings() {
  const fresh = cloneValue(DEFAULT_SETTINGS);
  await storageSet(SETTINGS_KEY, fresh);
  return cloneValue(fresh);
}

export async function loadPinnedContexts() {
  const stored = await storageGet(PINNED_CONTEXTS_KEY);
  if (!Array.isArray(stored)) return [];
  return stored
    .filter((item) => isPlainObject(item))
    .map((item) => ({
      id: typeof item.id === "string" && item.id ? item.id : generateId("pin"),
      label: typeof item.label === "string" ? item.label : "",
      text: typeof item.text === "string" ? item.text : "",
      enabled: item.enabled !== false,
    }));
}

export async function savePinnedContexts(list) {
  const normalized = Array.isArray(list)
    ? list
        .filter((item) => isPlainObject(item))
        .map((item) => ({
          id: typeof item.id === "string" && item.id ? item.id : generateId("pin"),
          label: typeof item.label === "string" ? item.label : "",
          text: typeof item.text === "string" ? item.text : "",
          enabled: item.enabled !== false,
        }))
    : [];
  await storageSet(PINNED_CONTEXTS_KEY, normalized);
  return cloneValue(normalized);
}

function sanitizeVersion(versionObj) {
  const v = isPlainObject(versionObj) ? versionObj : {};
  const sanitized = {
    id: typeof v.id === "string" && v.id ? v.id : generateId("ver"),
    answerMarkdown: typeof v.answerMarkdown === "string" ? v.answerMarkdown : "",
    sourceUrl: typeof v.sourceUrl === "string" ? v.sourceUrl : "",
    createdAt: typeof v.createdAt === "number" ? v.createdAt : Date.now(),
    status: typeof v.status === "string" ? v.status : "done",
  };
  if (typeof v.error === "string" && v.error) {
    sanitized.error = v.error;
  }
  if (typeof v.queryMasked === "string") {
    sanitized.queryMasked = v.queryMasked;
  }
  if (typeof v.droppedNotice === "string" && v.droppedNotice) {
    sanitized.droppedNotice = v.droppedNotice;
  }
  if (Array.isArray(v.droppedQuestions) && v.droppedQuestions.length > 0) {
    sanitized.droppedQuestions = v.droppedQuestions
      .map((q) => (typeof q === "string" ? q.trim() : ""))
      .filter(Boolean);
  }
  if (Array.isArray(v.sources)) {
    sanitized.sources = v.sources
      .filter((s) => s && typeof s.url === "string" && s.url)
      .map((s) => ({
        title: typeof s.title === "string" && s.title ? s.title : s.url,
        url: s.url,
      }));
  }
  return sanitized;
}

function sanitizeTurn(turn) {
  const t = isPlainObject(turn) ? turn : {};
  const versions = Array.isArray(t.versions) ? t.versions.map(sanitizeVersion) : [];

  // If a turn was provided with answerMarkdown directly and no versions array, wrap it
  if (versions.length === 0 && typeof t.answerMarkdown === "string") {
    versions.push(
      sanitizeVersion({
        answerMarkdown: t.answerMarkdown,
        sourceUrl: t.sourceUrl,
        createdAt: t.createdAt,
        status: t.status,
        error: t.error,
      })
    );
  }

  let activeVersionIndex = 0;
  if (versions.length > 0) {
    activeVersionIndex =
      typeof t.activeVersionIndex === "number" &&
      t.activeVersionIndex >= 0 &&
      t.activeVersionIndex < versions.length
        ? t.activeVersionIndex
        : versions.length - 1;
  }

  return {
    id: typeof t.id === "string" && t.id ? t.id : generateId("turn"),
    questionMasked: typeof t.questionMasked === "string" ? t.questionMasked : "",
    activeVersionIndex,
    versions,
    createdAt: typeof t.createdAt === "number" ? t.createdAt : Date.now(),
  };
}

function sanitizeChatForStorage(chat) {
  const c = isPlainObject(chat) ? chat : {};
  const now = Date.now();
  return {
    id: typeof c.id === "string" && c.id ? c.id : generateId("chat"),
    title: typeof c.title === "string" && c.title.trim() ? c.title.trim() : "새 대화",
    createdAt: typeof c.createdAt === "number" ? c.createdAt : now,
    updatedAt: typeof c.updatedAt === "number" ? c.updatedAt : now,
    pinned: Boolean(c.pinned),
    turns: Array.isArray(c.turns) ? c.turns.map(sanitizeTurn) : [],
  };
}

export function createChatRecord(title = "새 대화") {
  const now = Date.now();
  return {
    id: generateId("chat"),
    title: typeof title === "string" && title.trim() ? title.trim() : "새 대화",
    createdAt: now,
    updatedAt: now,
    pinned: false,
    turns: [],
  };
}

export function addTurnVersion(chat, turnId, versionObj) {
  if (!isPlainObject(chat)) {
    throw new TypeError("chat must be an object");
  }
  if (!Array.isArray(chat.turns)) {
    chat.turns = [];
  }

  let turn = chat.turns.find((t) => t && t.id === turnId);
  if (!turn) {
    turn = {
      id: typeof turnId === "string" && turnId ? turnId : generateId("turn"),
      questionMasked:
        typeof versionObj?.questionMasked === "string" ? versionObj.questionMasked : "",
      activeVersionIndex: 0,
      versions: [],
      createdAt: Date.now(),
    };
    chat.turns.push(turn);
  } else {
    if (!Array.isArray(turn.versions)) {
      turn.versions = [];
      if (typeof turn.answerMarkdown === "string") {
        turn.versions.push(
          sanitizeVersion({
            answerMarkdown: turn.answerMarkdown,
            sourceUrl: turn.sourceUrl,
            createdAt: turn.createdAt,
          })
        );
        delete turn.answerMarkdown;
      }
    }
    // Strip any unmasked fields if present on the existing turn object
    for (const forbidden of [
      "raw",
      "rawText",
      "rawQuestion",
      "questionRaw",
      "question",
      "unmasked",
      "unmaskedText",
      "unmaskedQuestion",
      "originalText",
      "originalQuestion",
      "maskMap",
      "reverseMap",
    ]) {
      if (forbidden in turn) delete turn[forbidden];
    }
  }

  const sanitizedVersion = sanitizeVersion(versionObj);
  turn.versions.push(sanitizedVersion);
  turn.activeVersionIndex = turn.versions.length - 1;
  chat.updatedAt = Date.now();
  return chat;
}

export async function loadChats() {
  const stored = await storageGet(CHATS_KEY);
  if (!Array.isArray(stored)) return [];
  return stored.map(sanitizeChatForStorage);
}

export async function saveChat(chat) {
  const chats = await loadChats();
  const sanitized = sanitizeChatForStorage({
    ...chat,
    updatedAt: Date.now(),
  });
  const idx = chats.findIndex((c) => c.id === sanitized.id);
  if (idx >= 0) {
    chats[idx] = sanitized;
  } else {
    chats.unshift(sanitized);
  }
  await storageSet(CHATS_KEY, chats);
  return cloneValue(sanitized);
}

export async function deleteChat(chatId) {
  const chats = await loadChats();
  const next = chats.filter((c) => c.id !== chatId);
  if (next.length === chats.length) return false;
  await storageSet(CHATS_KEY, next);
  return true;
}
