import { describe, it } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import vm from "node:vm";

class FakeNode {
  constructor(nodeType) {
    this.nodeType = nodeType;
    this.parentElement = null;
    this.childNodes = [];
  }
}

class FakeText extends FakeNode {
  constructor(value) {
    super(3);
    this.nodeValue = value;
  }
  get textContent() {
    return this.nodeValue;
  }
}

class FakeElement extends FakeNode {
  constructor(tagName, attrs = {}) {
    super(1);
    this.tagName = tagName.toUpperCase();
    this.attrs = {};
    this.children = [];
    this.style = {};
    this.disabled = false;
    this.clickCount = 0;
    this.dispatchedEvents = [];
    for (const [k, v] of Object.entries(attrs)) {
      this.setAttribute(k, v);
    }
  }

  get id() {
    return this.attrs.id || "";
  }
  set id(val) {
    this.setAttribute("id", val);
  }
  get className() {
    return this.attrs.class || "";
  }
  set className(val) {
    this.setAttribute("class", val);
  }
  get classList() {
    const classes = () => (this.className ? this.className.split(/\s+/).filter(Boolean) : []);
    return {
      contains: (name) => classes().includes(name),
    };
  }

  setAttribute(k, v) {
    this.attrs[k] = String(v);
  }
  getAttribute(k) {
    return Object.prototype.hasOwnProperty.call(this.attrs, k) ? this.attrs[k] : null;
  }
  hasAttribute(k) {
    return Object.prototype.hasOwnProperty.call(this.attrs, k);
  }

  appendChild(child) {
    child.parentElement = this;
    this.childNodes.push(child);
    if (child.nodeType === 1) {
      this.children.push(child);
    }
    return child;
  }

  get textContent() {
    return this.childNodes.map((c) => c.textContent).join("");
  }

  get innerText() {
    // Simulate unlaid-out inactive background tab returning empty innerText for <pre>
    if (this.tagName === "PRE" || this.tagName === "CODE") return "";
    return this.textContent;
  }

  cloneNode(deep = false) {
    const cloned = new FakeElement(this.tagName, { ...this.attrs });
    if (deep) {
      for (const ch of this.childNodes) {
        if (ch.nodeType === 3) {
          cloned.appendChild(new FakeText(ch.nodeValue));
        } else if (ch.nodeType === 1) {
          cloned.appendChild(ch.cloneNode(true));
        }
      }
    }
    return cloned;
  }

  remove() {
    if (!this.parentElement) return;
    this.parentElement.childNodes = this.parentElement.childNodes.filter((n) => n !== this);
    this.parentElement.children = this.parentElement.children.filter((n) => n !== this);
    this.parentElement = null;
  }

  matches(selector) {
    const parts = selector.split(",").map((s) => s.trim()).filter(Boolean);
    return parts.some((part) => this._matchesSingle(part));
  }

  _matchesSingle(sel) {
    if (sel.startsWith("#")) return this.id === sel.slice(1);
    if (sel.startsWith(".")) return this.classList.contains(sel.slice(1));
    if (sel.startsWith("[")) {
      const m = sel.match(/^\[([a-zA-Z0-9_-]+)(?:(=|\^=|\*=)"([^"]*)")?\]$/);
      if (!m) return false;
      const val = this.getAttribute(m[1]);
      if (val === null) return false;
      if (!m[2]) return true;
      if (m[2] === "=") return val === m[3];
      if (m[2] === "^=") return val.startsWith(m[3]);
      if (m[2] === "*=") return val.includes(m[3]);
      return false;
    }
    const tagAttr = sel.match(/^([a-zA-Z0-9]+)\[([a-zA-Z0-9_-]+)(?:="([^"]*)")?\]$/);
    if (tagAttr) {
      if (this.tagName !== tagAttr[1].toUpperCase()) return false;
      const val = this.getAttribute(tagAttr[2]);
      if (val === null) return false;
      return tagAttr[3] === undefined ? true : val === tagAttr[3];
    }
    return this.tagName === sel.toUpperCase();
  }

  closest(selector) {
    let curr = this;
    while (curr) {
      if (curr.matches(selector)) return curr;
      curr = curr.parentElement;
    }
    return null;
  }

  querySelectorAll(selector) {
    const out = [];
    const walk = (node) => {
      for (const ch of node.children) {
        if (ch.matches(selector)) out.push(ch);
        walk(ch);
      }
    };
    walk(this);
    return out;
  }

  querySelector(selector) {
    return this.querySelectorAll(selector)[0] || null;
  }

  contains(other) {
    let curr = other;
    while (curr) {
      if (curr === this) return true;
      curr = curr.parentElement;
    }
    return false;
  }

  dispatchEvent(ev) {
    this.dispatchedEvents.push(ev.type);
    return true;
  }

  click() {
    this.clickCount += 1;
    if (typeof this.onClick === "function") {
      this.onClick();
    }
  }
}

function el(tag, attrs = {}, children = []) {
  const node = new FakeElement(tag, attrs);
  for (const child of children) {
    if (typeof child === "string") {
      node.appendChild(new FakeText(child));
    } else if (child) {
      node.appendChild(child);
    }
  }
  return node;
}

function loadExtractorHooks() {
  let hooks = null;
  const extractorCode = fs.readFileSync(
    path.resolve("content/extractor.js"),
    "utf8"
  );
  const sandbox = {
    Array,
    Node: { ELEMENT_NODE: 1, TEXT_NODE: 3 },
    MouseEvent: class MouseEvent {
      constructor(type, opts) {
        this.type = type;
        this.opts = opts;
      }
    },
    URL,
    WeakSet,
    Set,
    Map,
    Promise,
    location: {
      href: "https://www.google.com/search?q=nvidia-smi",
      hostname: "www.google.com",
      pathname: "/search",
    },
    window: {
      getComputedStyle: () => ({ display: "block", visibility: "visible" }),
    },
    document: {
      title: "nvidia-smi - Google 검색",
      querySelector: () => null,
      body: el("body"),
    },
    __GSEARCH_EXTRACTOR_TEST_HOOK__: (api) => {
      hooks = api;
    },
  };
  vm.runInNewContext(extractorCode, sandbox);
  assert.ok(hooks, "extractor test hook must be populated");
  return hooks;
}

describe("content/extractor.js regression checks", () => {
  it("extracts nested code blocks even when innerText is empty and parent has aria-hidden", () => {
    const { domToMarkdown } = loadExtractorHooks();

    const codeCard = el("div", { class: "code-card" }, [
      el("div", { class: "code-head" }, [
        el("span", {}, ["bash"]),
        el("button", {}, ["코드 복사"]),
      ]),
      el("div", { class: "code-body", "aria-hidden": "true" }, [
        el("pre", {}, [
          el("code", {}, [
            "nvidia-smi --query-gpu=driver_version,cuda_version --format=csv",
          ]),
        ]),
      ]),
    ]);

    const card = el("div", { "data-subtree": "aimc" }, [
      el("p", {}, ["가장 간단하게 첫 번째 정보줄만 추출하여 출력하는 명령어입니다."]),
      codeCard,
      el("h3", {}, ["윈도우 (Windows PowerShell)"]),
      el("p", {}, ["Select-String 으로 동일하게 필터링할 수 있습니다."]),
    ]);

    const md = domToMarkdown(card);
    assert.ok(md.includes("```bash\nnvidia-smi --query-gpu=driver_version,cuda_version --format=csv\n```"));
    assert.ok(!md.includes("\nbash\n\n"));
    assert.ok(md.includes("### 윈도우 (Windows PowerShell)"));
    assert.ok(md.includes("Select-String 으로 동일하게 필터링할 수 있습니다."));
  });

  it("clicks AI Overview expand buttons like 'AI 개요 더보기' and ignores 'AI 모드에 대해 자세히 알아보기'", () => {
    const { tryExpandShowMore } = loadExtractorHooks();

    const expandBtn = el(
      "button",
      { "aria-expanded": "false", "aria-controls": "ai-rest-panel" },
      ["AI 개요 더보기"]
    );
    const forbiddenLink = el(
      "a",
      { href: "https://support.google.com/websearch/answer/14901683" },
      [el("span", { role: "button" }, ["AI 모드에 대해 자세히 알아보기"])]
    );
    const followUpBtn = el("button", {}, ["후속 질문하기"]);

    const root = el("div", { class: "M8OgIe" }, [
      el("div", { id: "ai-rest-panel", "aria-hidden": "true" }, [
        el("p", {}, ["펼쳐진 나머지 본문입니다."]),
      ]),
      expandBtn,
      forbiddenLink,
      followUpBtn,
    ]);

    const clicked = new WeakSet();
    const expandedIds = new Set();
    const didClick = tryExpandShowMore(root, root, clicked, expandedIds);

    assert.equal(didClick, true);
    assert.equal(expandBtn.clickCount, 1);
    assert.ok(expandBtn.dispatchedEvents.includes("pointerdown"));
    assert.ok(expandBtn.dispatchedEvents.includes("click") || expandBtn.clickCount === 1);
    assert.ok(expandedIds.has("ai-rest-panel"));
    assert.equal(followUpBtn.clickCount, 0);
  });

  it("waits when visible aria-busy='true' streaming indicators remain before deadline", () => {
    const { isReadyAiOverview } = loadExtractorHooks();

    const busyNode = el("div", { "aria-busy": "true" }, ["계속 생성 중"]);
    const content = el("div", {}, [
      el("p", {}, ["이미 30자가 넘는 충분한 앞부분 텍스트가 먼저 렌더링되어 있습니다."]),
      busyNode,
    ]);

    assert.equal(isReadyAiOverview({ rootEl: content, contentEl: content }, 2000), false);
    assert.equal(isReadyAiOverview({ rootEl: content, contentEl: content }, 23000), true);
  });

  it("excludes support.google.com footer links from extractSources while keeping external references", () => {
    const { extractSources } = loadExtractorHooks();

    const card = el("div", { class: "M8OgIe" }, [
      el("a", { href: "https://example.tistory.com/123" }, ["티스토리"]),
      el("a", { href: "https://www.veng.co.kr/guide" }, ["www.veng.co.kr"]),
      el("a", { href: "https://support.google.com/websearch/answer/14901683" }, [
        "AI 모드에 대해 자세히 알아보기",
      ]),
      el("a", { href: "https://support.google.com/legal/answer/3110420" }, [
        "법적 삭제 요청을 제출",
      ]),
    ]);

    const sources = extractSources(card, card);
    assert.equal(sources.length, 2);
    assert.deepEqual(
      Array.from(sources, (s) => s.title),
      ["티스토리", "www.veng.co.kr"]
    );
  });
});
