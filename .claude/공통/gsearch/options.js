import { maskText, validateRegexPattern } from "./lib/masker.js";
import {
  DEFAULT_SETTINGS,
  loadSettings,
  resetSettings,
  saveSettings
} from "./lib/storage.js";

const MASK_TOGGLE_KEYS = ["userPath", "ipv4", "ipv6", "mac", "t1", "t2", "t3", "fqdn"];
const UI_TOGGLE_KEYS = ["rememberBounds", "showInlinePreview", "showFloatingTab"];
const SHORTCUT_KEYS = ["hide", "newChat", "focusInput"];
const SHORTCUT_LABELS = {
  hide: "창 숨김",
  newChat: "새 채팅",
  focusInput: "입력창 포커스"
};

let currentSettings = cloneDeep(DEFAULT_SETTINGS);
let saveChain = Promise.resolve();
let recordingTarget = null;

const el = {
  saveStatus: document.getElementById("save-status"),
  resetBtn: document.getElementById("reset-btn"),
  ipPairToggle: document.getElementById("toggle-ip-pair"),
  prefixChips: document.getElementById("prefix-chips"),
  prefixInput: document.getElementById("prefix-input"),
  addPrefixBtn: document.getElementById("add-prefix-btn"),
  customRulesList: document.getElementById("custom-rules-list"),
  customRuleName: document.getElementById("custom-rule-name"),
  customRulePattern: document.getElementById("custom-rule-pattern"),
  addRuleBtn: document.getElementById("add-rule-btn"),
  customRuleError: document.getElementById("custom-rule-error"),
  extraDomainChips: document.getElementById("extra-domain-chips"),
  extraDomainInput: document.getElementById("extra-domain-input"),
  addExtraDomainBtn: document.getElementById("add-extra-domain-btn"),
  exclusionChips: document.getElementById("exclusion-chips"),
  exclusionInput: document.getElementById("exclusion-input"),
  addExclusionBtn: document.getElementById("add-exclusion-btn"),
  testInput: document.getElementById("test-input"),
  testOutput: document.getElementById("test-output"),
  testDetectCount: document.getElementById("test-detect-count"),
  globalShortcutDisplay: document.getElementById("global-shortcut-display"),
  openShortcutsBtn: document.getElementById("open-shortcuts-btn"),
  shortcutError: document.getElementById("shortcut-error")
};

function cloneDeep(value) {
  return JSON.parse(JSON.stringify(value));
}

function setSaveStatus(state, message) {
  el.saveStatus.classList.remove("is-saving", "is-error");
  if (state === "saving") {
    el.saveStatus.classList.add("is-saving");
    el.saveStatus.textContent = message || "저장 중...";
  } else if (state === "error") {
    el.saveStatus.classList.add("is-error");
    el.saveStatus.textContent = message || "저장 실패";
  } else {
    el.saveStatus.textContent = message || "저장됨 (로컬)";
  }
}

function persistSettings() {
  const snapshot = cloneDeep(currentSettings);
  setSaveStatus("saving", "저장 중...");

  saveChain = saveChain
    .then(() => saveSettings(snapshot))
    .then((saved) => {
      currentSettings = saved;
      setSaveStatus("saved", "저장됨 (로컬)");
    })
    .catch((err) => {
      console.error("[GSearch Options] Failed to save settings:", err);
      setSaveStatus("error", "저장 실패");
    });

  return saveChain;
}

function showInlineError(targetEl, message) {
  if (!message) {
    targetEl.textContent = "";
    targetEl.hidden = true;
    return;
  }
  targetEl.textContent = message;
  targetEl.hidden = false;
}

function syncToggles() {
  for (const key of MASK_TOGGLE_KEYS) {
    const input = document.querySelector(`input[data-mask-toggle="${key}"]`);
    if (input) {
      input.checked = Boolean(currentSettings.masking?.enabled?.[key]);
    }
  }

  if (el.ipPairToggle) {
    const ipv4On = Boolean(currentSettings.masking?.enabled?.ipv4);
    const ipv6On = Boolean(currentSettings.masking?.enabled?.ipv6);
    el.ipPairToggle.checked = ipv4On && ipv6On;
    el.ipPairToggle.indeterminate = ipv4On !== ipv6On;
  }

  for (const key of UI_TOGGLE_KEYS) {
    const input = document.querySelector(`input[data-ui-toggle="${key}"]`);
    if (input) {
      input.checked = Boolean(currentSettings.ui?.[key]);
    }
  }
}

function renderChipList(container, items, emptyText, onRemove) {
  container.replaceChildren();
  if (!Array.isArray(items) || items.length === 0) {
    const empty = document.createElement("span");
    empty.className = "chip-empty";
    empty.textContent = emptyText;
    container.appendChild(empty);
    return;
  }

  items.forEach((value, idx) => {
    const chip = document.createElement("span");
    chip.className = "chip";

    const label = document.createElement("span");
    label.textContent = value;
    chip.appendChild(label);

    const removeBtn = document.createElement("button");
    removeBtn.type = "button";
    removeBtn.className = "chip-remove";
    removeBtn.textContent = "✕";
    removeBtn.title = `${value} 삭제`;
    removeBtn.setAttribute("aria-label", `${value} 삭제`);
    removeBtn.addEventListener("click", () => onRemove(idx));
    chip.appendChild(removeBtn);

    container.appendChild(chip);
  });
}

function renderPrefixes() {
  renderChipList(
    el.prefixChips,
    currentSettings.masking.prefixes,
    "등록된 시작단어가 없습니다.",
    (idx) => {
      currentSettings.masking.prefixes.splice(idx, 1);
      renderPrefixes();
      renderLiveTest();
      persistSettings();
    }
  );
}

function renderExtraDomains() {
  renderChipList(
    el.extraDomainChips,
    currentSettings.masking.extraDomains,
    "등록된 추가 사내 도메인이 없습니다.",
    (idx) => {
      currentSettings.masking.extraDomains.splice(idx, 1);
      renderExtraDomains();
      renderLiveTest();
      persistSettings();
    }
  );
}

function renderExclusions() {
  renderChipList(
    el.exclusionChips,
    currentSettings.masking.exclusions,
    "제외 항목이 없습니다.",
    (idx) => {
      currentSettings.masking.exclusions.splice(idx, 1);
      renderExclusions();
      renderLiveTest();
      persistSettings();
    }
  );
}

function renderCustomRules() {
  const rules = currentSettings.masking.customRules || [];
  el.customRulesList.replaceChildren();

  if (rules.length === 0) {
    const empty = document.createElement("div");
    empty.className = "regex-empty";
    empty.textContent = "등록된 사용자 정의 정규식이 없습니다.";
    el.customRulesList.appendChild(empty);
    return;
  }

  rules.forEach((rule, idx) => {
    const row = document.createElement("div");
    row.className = "regex-row";

    const info = document.createElement("div");
    info.className = "regex-info";

    const code = document.createElement("code");
    code.className = "regex-code";
    code.textContent = rule.pattern;
    info.appendChild(code);

    const sep = document.createElement("span");
    sep.textContent = "·";
    info.appendChild(sep);

    const name = document.createElement("span");
    name.className = "regex-name";
    name.textContent = rule.name || rule.id || "사용자 규칙";
    info.appendChild(name);

    row.appendChild(info);

    const actions = document.createElement("div");
    actions.className = "regex-actions";

    const switchLabel = document.createElement("label");
    switchLabel.className = "switch";
    switchLabel.setAttribute("aria-label", `${rule.name || rule.pattern} 규칙 활성화`);

    const checkbox = document.createElement("input");
    checkbox.type = "checkbox";
    checkbox.checked = rule.enabled !== false;
    checkbox.addEventListener("change", () => {
      currentSettings.masking.customRules[idx].enabled = checkbox.checked;
      renderLiveTest();
      persistSettings();
    });

    const slider = document.createElement("span");
    slider.className = "slider";
    slider.setAttribute("aria-hidden", "true");

    switchLabel.appendChild(checkbox);
    switchLabel.appendChild(slider);
    actions.appendChild(switchLabel);

    const delBtn = document.createElement("button");
    delBtn.type = "button";
    delBtn.className = "del-btn";
    delBtn.textContent = "✕";
    delBtn.title = "규칙 삭제";
    delBtn.setAttribute("aria-label", `${rule.name || rule.pattern} 규칙 삭제`);
    delBtn.addEventListener("click", () => {
      currentSettings.masking.customRules.splice(idx, 1);
      renderCustomRules();
      renderLiveTest();
      persistSettings();
    });
    actions.appendChild(delBtn);

    row.appendChild(actions);
    el.customRulesList.appendChild(row);
  });
}

function renderLiveTest() {
  const input = el.testInput.value;
  const result = maskText(input, currentSettings.masking);
  el.testOutput.replaceChildren();

  if (!input) {
    el.testDetectCount.textContent = "즉시 확인";
    return;
  }

  if (result.segments.length === 0) {
    el.testOutput.appendChild(document.createTextNode(result.maskedText));
  } else {
    for (const seg of result.segments) {
      if (seg.isMask) {
        const span = document.createElement("span");
        span.className = "mask-hl";
        span.textContent = seg.text;
        span.title = `${seg.label}: ${seg.original}`;
        el.testOutput.appendChild(span);
      } else {
        el.testOutput.appendChild(document.createTextNode(seg.text));
      }
    }
  }

  const count = result.detections.length;
  el.testDetectCount.textContent = count > 0 ? `탐지 ${count}건 마스킹됨` : "탐지된 민감정보 없음";
}

function renderInternalShortcuts() {
  const shortcuts = currentSettings.ui?.shortcuts || DEFAULT_SETTINGS.ui.shortcuts;
  for (const key of SHORTCUT_KEYS) {
    const btn = document.querySelector(`.key-recorder[data-shortcut-key="${key}"]`);
    if (!btn) continue;
    if (recordingTarget === key) {
      btn.textContent = "키 조합을 누르세요...";
      btn.classList.add("is-recording");
    } else {
      btn.textContent = shortcuts[key] || DEFAULT_SETTINGS.ui.shortcuts[key];
      btn.classList.remove("is-recording");
    }
  }
}

function renderGlobalShortcut(shortcutText) {
  el.globalShortcutDisplay.replaceChildren();
  const trimmed = typeof shortcutText === "string" ? shortcutText.trim() : "";

  if (!trimmed) {
    const unset = document.createElement("span");
    unset.className = "kbd-unset";
    unset.textContent = "미지정";
    el.globalShortcutDisplay.appendChild(unset);
    return;
  }

  const parts = trimmed.split("+").map((p) => p.trim()).filter(Boolean);
  parts.forEach((part, idx) => {
    if (idx > 0) {
      el.globalShortcutDisplay.appendChild(document.createTextNode("+"));
    }
    const kbd = document.createElement("span");
    kbd.className = "kbd";
    kbd.textContent = part;
    el.globalShortcutDisplay.appendChild(kbd);
  });
}

async function refreshGlobalShortcut() {
  try {
    if (globalThis.chrome?.commands?.getAll) {
      const commands = await new Promise((resolve, reject) => {
        try {
          const maybePromise = chrome.commands.getAll((items) => {
            const err = chrome.runtime?.lastError;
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
      const toggleCmd = Array.isArray(commands)
        ? commands.find((c) => c.name === "toggle-chat") || commands[0]
        : null;
      renderGlobalShortcut(toggleCmd ? toggleCmd.shortcut || "" : "");
      return;
    }

    if (globalThis.chrome?.runtime?.sendMessage) {
      const resp = await chrome.runtime.sendMessage({ type: "GET_COMMANDS" });
      const commands = resp?.commands || resp;
      const toggleCmd = Array.isArray(commands)
        ? commands.find((c) => c.name === "toggle-chat") || commands[0]
        : null;
      if (toggleCmd) {
        renderGlobalShortcut(toggleCmd.shortcut || "");
        return;
      }
    }
  } catch (err) {
    console.warn("[GSearch Options] Failed to load chrome.commands:", err);
  }

  renderGlobalShortcut("Ctrl+Space");
}

function addChipValue(inputEl, list, { stripLeadingDot = false, lowercase = false } = {}, onAdded) {
  let val = inputEl.value.trim();
  if (stripLeadingDot) {
    val = val.replace(/^\.+/, "");
  }
  if (lowercase) {
    val = val.toLowerCase();
  }
  if (!val) return;

  const exists = list.some((item) => item.toLowerCase() === val.toLowerCase());
  if (exists) {
    inputEl.value = "";
    inputEl.focus();
    return;
  }

  list.push(val);
  inputEl.value = "";
  onAdded();
  renderLiveTest();
  persistSettings();
}

function handleAddCustomRule() {
  const name = el.customRuleName.value.trim();
  const pattern = el.customRulePattern.value.trim();

  if (!name) {
    showInlineError(el.customRuleError, "규칙 이름을 입력하세요.");
    el.customRuleName.focus();
    return;
  }

  const validation = validateRegexPattern(pattern, currentSettings.masking.prefixes);
  if (!validation.valid) {
    showInlineError(el.customRuleError, `정규식 오류: ${validation.error}`);
    el.customRulePattern.focus();
    return;
  }

  showInlineError(el.customRuleError, "");
  const id = `custom-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`;
  currentSettings.masking.customRules.push({
    id,
    name,
    pattern,
    enabled: true
  });

  el.customRuleName.value = "";
  el.customRulePattern.value = "";
  renderCustomRules();
  renderLiveTest();
  persistSettings();
}

function normalizeRecordedKey(e) {
  const ignoreOnly = ["Control", "Shift", "Alt", "Meta"];
  if (ignoreOnly.includes(e.key)) {
    return null;
  }

  if (e.key === "Escape" && !e.ctrlKey && !e.altKey && !e.shiftKey && !e.metaKey) {
    return "Escape";
  }

  const mods = [];
  if (e.ctrlKey) mods.push("Ctrl");
  if (e.altKey) mods.push("Alt");
  if (e.shiftKey) mods.push("Shift");
  if (e.metaKey) mods.push("Meta");

  let keyName = e.key;
  if (keyName === " ") keyName = "Space";
  else if (keyName.length === 1) keyName = keyName.toUpperCase();
  else if (keyName === "Esc") keyName = "Escape";

  if (mods.length === 0) {
    return { error: "단독 키 대신 Escape 또는 Ctrl/Alt/Shift 조합을 입력하세요." };
  }

  return [...mods, keyName].join("+");
}

function stopRecording() {
  if (!recordingTarget) return;
  recordingTarget = null;
  renderInternalShortcuts();
}

async function openChromeShortcutsPage() {
  const targetUrl = "chrome://extensions/shortcuts";
  try {
    if (globalThis.chrome?.runtime?.sendMessage) {
      const resp = await chrome.runtime.sendMessage({ type: "OPEN_URL", url: targetUrl });
      if (resp?.ok === true || resp === true) {
        return;
      }
    }
  } catch (err) {
    console.warn("[GSearch Options] OPEN_URL message fallback to chrome.tabs.create:", err);
  }

  if (globalThis.chrome?.tabs?.create) {
    try {
      await chrome.tabs.create({ url: targetUrl });
      return;
    } catch (err) {
      console.error("[GSearch Options] chrome.tabs.create failed:", err);
    }
  }

  window.open(targetUrl, "_blank", "noopener");
}

function renderAll() {
  syncToggles();
  renderPrefixes();
  renderCustomRules();
  renderExtraDomains();
  renderExclusions();
  renderInternalShortcuts();
  renderLiveTest();
}

function bindEvents() {
  // Card 1, 2, 3 masking toggles
  for (const key of MASK_TOGGLE_KEYS) {
    const input = document.querySelector(`input[data-mask-toggle="${key}"]`);
    if (!input) continue;
    input.addEventListener("change", () => {
      currentSettings.masking.enabled[key] = input.checked;
      syncToggles();
      renderLiveTest();
      persistSettings();
    });
  }

  if (el.ipPairToggle) {
    el.ipPairToggle.addEventListener("change", () => {
      const checked = el.ipPairToggle.checked;
      currentSettings.masking.enabled.ipv4 = checked;
      currentSettings.masking.enabled.ipv6 = checked;
      syncToggles();
      renderLiveTest();
      persistSettings();
    });
  }

  // Card 5 UI toggles
  for (const key of UI_TOGGLE_KEYS) {
    const input = document.querySelector(`input[data-ui-toggle="${key}"]`);
    if (!input) continue;
    input.addEventListener("change", () => {
      currentSettings.ui[key] = input.checked;
      persistSettings();
    });
  }

  // Prefixes chip editor
  el.addPrefixBtn.addEventListener("click", () => {
    addChipValue(el.prefixInput, currentSettings.masking.prefixes, {}, renderPrefixes);
  });
  el.prefixInput.addEventListener("keydown", (e) => {
    if (e.key === "Enter") {
      e.preventDefault();
      addChipValue(el.prefixInput, currentSettings.masking.prefixes, {}, renderPrefixes);
    }
  });

  // Extra domains chip editor
  el.addExtraDomainBtn.addEventListener("click", () => {
    addChipValue(
      el.extraDomainInput,
      currentSettings.masking.extraDomains,
      { stripLeadingDot: true, lowercase: true },
      renderExtraDomains
    );
  });
  el.extraDomainInput.addEventListener("keydown", (e) => {
    if (e.key === "Enter") {
      e.preventDefault();
      addChipValue(
        el.extraDomainInput,
        currentSettings.masking.extraDomains,
        { stripLeadingDot: true, lowercase: true },
        renderExtraDomains
      );
    }
  });

  // Exclusions chip editor
  el.addExclusionBtn.addEventListener("click", () => {
    addChipValue(
      el.exclusionInput,
      currentSettings.masking.exclusions,
      { stripLeadingDot: true, lowercase: true },
      renderExclusions
    );
  });
  el.exclusionInput.addEventListener("keydown", (e) => {
    if (e.key === "Enter") {
      e.preventDefault();
      addChipValue(
        el.exclusionInput,
        currentSettings.masking.exclusions,
        { stripLeadingDot: true, lowercase: true },
        renderExclusions
      );
    }
  });

  // Custom regex add bar
  el.addRuleBtn.addEventListener("click", handleAddCustomRule);
  [el.customRuleName, el.customRulePattern].forEach((input) => {
    input.addEventListener("keydown", (e) => {
      if (e.key === "Enter") {
        e.preventDefault();
        handleAddCustomRule();
      }
    });
    input.addEventListener("input", () => {
      if (!el.customRuleError.hidden) {
        showInlineError(el.customRuleError, "");
      }
    });
  });

  // Live masking test
  el.testInput.addEventListener("input", renderLiveTest);

  // Global shortcut link & focus sync
  el.openShortcutsBtn.addEventListener("click", openChromeShortcutsPage);
  window.addEventListener("focus", refreshGlobalShortcut);
  document.addEventListener("visibilitychange", () => {
    if (!document.hidden) {
      refreshGlobalShortcut();
    }
  });

  // Internal shortcut key recorders
  for (const key of SHORTCUT_KEYS) {
    const btn = document.querySelector(`.key-recorder[data-shortcut-key="${key}"]`);
    if (!btn) continue;
    btn.addEventListener("click", (e) => {
      e.stopPropagation();
      showInlineError(el.shortcutError, "");
      if (recordingTarget === key) {
        stopRecording();
      } else {
        recordingTarget = key;
        renderInternalShortcuts();
      }
    });
  }

  document.addEventListener(
    "keydown",
    (e) => {
      if (!recordingTarget) return;
      e.preventDefault();
      e.stopPropagation();

      const captured = normalizeRecordedKey(e);
      if (captured === null) {
        return;
      }
      if (typeof captured === "object" && captured.error) {
        showInlineError(el.shortcutError, captured.error);
        return;
      }

      const shortcuts = currentSettings.ui.shortcuts;
      const conflictKey = SHORTCUT_KEYS.find(
        (k) => k !== recordingTarget && shortcuts[k] === captured
      );
      if (conflictKey) {
        showInlineError(
          el.shortcutError,
          `'${captured}' 조합은 이미 '${SHORTCUT_LABELS[conflictKey]}' 단축키로 사용 중입니다.`
        );
        return;
      }

      showInlineError(el.shortcutError, "");
      shortcuts[recordingTarget] = captured;
      recordingTarget = null;
      renderInternalShortcuts();
      persistSettings();
    },
    true
  );

  document.addEventListener("click", (e) => {
    if (!recordingTarget) return;
    if (!e.target.closest?.(".key-recorder")) {
      stopRecording();
    }
  });

  // Reset defaults
  el.resetBtn.addEventListener("click", async () => {
    if (!window.confirm("모든 마스킹 규칙과 단축키 설정을 기본값으로 초기화할까요?")) {
      return;
    }
    setSaveStatus("saving", "초기화 중...");
    try {
      await saveChain;
      currentSettings = await resetSettings();
      showInlineError(el.customRuleError, "");
      showInlineError(el.shortcutError, "");
      stopRecording();
      renderAll();
      setSaveStatus("saved", "저장됨 (로컬)");
    } catch (err) {
      console.error("[GSearch Options] Failed to reset settings:", err);
      setSaveStatus("error", "초기화 실패");
    }
  });
}

async function init() {
  try {
    currentSettings = await loadSettings();
  } catch (err) {
    console.error("[GSearch Options] Failed to load settings:", err);
    currentSettings = cloneDeep(DEFAULT_SETTINGS);
  }

  bindEvents();
  renderAll();
  await refreshGlobalShortcut();
}

init();
