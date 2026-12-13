(() => {
  const MAX_WAIT_MS = 25000;
  const NO_OVERVIEW_WAIT_MS = 9000;
  const STABILITY_DEBOUNCE_MS = 2200;
  const MIN_SUBSTANTIAL_CHARS = 30;

  const UI_CHROME_TEXT_EXACT = new Set([
    "ai 개요",
    "ai overview",
    "자세히 알아보기",
    "learn more",
    "더보기",
    "더 보기",
    "show more",
    "간략히",
    "show less",
    "피드백",
    "의견 보내기",
    "feedback",
    "send feedback",
    "복사",
    "코드 복사",
    "copy",
    "copy code",
    "공유",
    "share",
    "듣기",
    "다시 듣기",
    "listen",
    "중지",
    "stop",
    "좋아요",
    "싫어요",
    "thumbs up",
    "thumbs down",
    "생성 중",
    "생성 중...",
    "generating",
    "generating...",
    "ai 모드에 대해 자세히 알아보기",
    "ai 모드에 대해 자세히 알아보기.",
    "법적 삭제 요청을 제출",
    "ai 대답에는 오류가 포함될 수 있습니다. 자세히 알아보기",
    "ai 대답에는 오류가 포함될 수 있습니다.",
    "ai 대답에는 오류가 포함될 수 있습니다",
    "ai responses may include mistakes.",
    "ai responses may include mistakes",
    "ai responses may include mistakes. learn more",
    "생성형 ai는 실험 단계입니다.",
    "generative ai is experimental.",
    "관련 링크",
    "관련 사이트",
    "출처",
    "sources",
    "sites",
  ]);

  const LOADING_TEXT_PATTERNS = [
    /^생성\s*중/i,
    /^generating/i,
    /^thinking/i,
    /^ai\s*개요를\s*생성/i,
    /^loading/i,
    /^불러오는\s*중/i,
  ];

  function normalizeText(text) {
    return (text || "").replace(/\u00a0/g, " ").replace(/\s+/g, " ").trim();
  }

  function isCaptchaPage() {
    if (location.pathname.startsWith("/sorry")) {
      return true;
    }
    if (
      document.querySelector(
        '#captcha-form, form[action*="sorry"], iframe[src*="recaptcha"], iframe[src*="google.com/recaptcha"], div.g-recaptcha, #recaptcha'
      )
    ) {
      return true;
    }
    const title = (document.title || "").toLowerCase();
    if (
      title.includes("sorry") ||
      title.includes("보안 문자") ||
      title.includes("unusual traffic") ||
      title.includes("비정상적인 트래픽")
    ) {
      return true;
    }
    if (!document.querySelector("#search, #rcnt")) {
      const bodyText = (document.body?.innerText || "").toLowerCase();
      if (
        bodyText.includes("unusual traffic from your computer network") ||
        bodyText.includes("컴퓨터 네트워크에서 비정상적인 트래픽") ||
        bodyText.includes("about this page") && bodyText.includes("captcha")
      ) {
        return true;
      }
    }
    return false;
  }

  function isGoogleHost(hostname) {
    return /(?:^|\.)google\.(?:com|co\.kr|[a-z]{2,3}(?:\.[a-z]{2})?)$/i.test(hostname || "");
  }

  function isBlockedPage() {
    if (!isGoogleHost(location.hostname)) {
      return true;
    }
    const hasSearchChrome = Boolean(
      document.querySelector(
        'form[action="/search"], input[name="q"], textarea[name="q"], #search, #rcnt'
      )
    );
    if (!hasSearchChrome) {
      const combined = `${document.title || ""} ${document.body?.innerText || ""}`.toLowerCase();
      if (
        combined.includes("access denied") ||
        combined.includes("web filter") ||
        combined.includes("blocked") ||
        combined.includes("forbidden") ||
        combined.includes("차단") ||
        combined.includes("보안 정책") ||
        combined.includes("접근이 제한")
      ) {
        return true;
      }
    }
    return false;
  }

  function isInsideNavOrHeader(el) {
    return Boolean(
      el.closest(
        '#gsearch-floating-host, header, nav, #top_nav, #hdtb, [role="navigation"], [role="tablist"], [role="tab"], #sfcnt, #searchform'
      )
    );
  }

  function isInsideExpandedTarget(el, expandedTargetIds) {
    if (!expandedTargetIds || expandedTargetIds.size === 0) return false;
    let curr = el;
    while (curr && curr.nodeType === Node.ELEMENT_NODE) {
      if (curr.id && expandedTargetIds.has(curr.id)) {
        return true;
      }
      curr = curr.parentElement;
    }
    return false;
  }

  function isInsideCodeWrapper(el) {
    if (!el || el.nodeType !== Node.ELEMENT_NODE) return false;
    if (el.tagName === "PRE" || el.tagName === "CODE") return true;
    if (el.closest && el.closest("pre")) return true;
    return Boolean(el.querySelector && el.querySelector("pre"));
  }

  function isElementHidden(el, options = null) {
    if (!el || el.nodeType !== Node.ELEMENT_NODE) return false;
    if (el.hasAttribute("hidden")) {
      return true;
    }
    if (el.getAttribute("aria-hidden") === "true") {
      const allowCodeOrExpanded =
        options?.allowAriaHiddenCodeOrExpanded &&
        (isInsideCodeWrapper(el) || isInsideExpandedTarget(el, options.expandedTargetIds));
      if (!allowCodeOrExpanded) {
        return true;
      }
    }
    try {
      const style = window.getComputedStyle(el);
      if (style.display === "none" || style.visibility === "hidden") {
        return true;
      }
    } catch {
      // Ignore computed style error
    }
    return false;
  }

  function isUiChromeElement(el, options = null) {
    if (!el || el.nodeType !== Node.ELEMENT_NODE) return false;
    const tag = el.tagName;
    if (
      tag === "SCRIPT" ||
      tag === "STYLE" ||
      tag === "NOSCRIPT" ||
      tag === "TEMPLATE" ||
      tag === "SVG" ||
      tag === "IMG" ||
      tag === "PICTURE" ||
      tag === "VIDEO" ||
      tag === "AUDIO" ||
      tag === "CANVAS" ||
      tag === "INPUT" ||
      tag === "TEXTAREA" ||
      tag === "SELECT" ||
      tag === "BUTTON"
    ) {
      return true;
    }
    if (isElementHidden(el, options)) {
      return true;
    }
    const role = el.getAttribute("role");
    if (
      role === "button" ||
      role === "menu" ||
      role === "menuitem" ||
      role === "tooltip" ||
      role === "dialog"
    ) {
      return true;
    }
    const ariaLabel = normalizeText(el.getAttribute("aria-label") || "").toLowerCase();
    if (ariaLabel && UI_CHROME_TEXT_EXACT.has(ariaLabel)) {
      return true;
    }
    return false;
  }

  function isBoundaryContainer(el, searchRoot) {
    if (!el || el === searchRoot || el === document.body || el === document.documentElement) {
      return true;
    }
    if (
      el.id === "center_col" ||
      el.id === "rcnt" ||
      el.id === "search" ||
      el.id === "main" ||
      el.id === "rso"
    ) {
      return true;
    }
    return Boolean(el.querySelector("#rso"));
  }

  function findLowestCommonContainer(elements, searchRoot) {
    const valid = elements.filter((el) => el && !isInsideNavOrHeader(el) && !isElementHidden(el));
    if (valid.length === 0) return null;
    if (valid.length === 1) return valid[0];

    let ancestor = valid[0];
    while (ancestor && !isBoundaryContainer(ancestor, searchRoot)) {
      if (valid.every((el) => ancestor.contains(el))) {
        return ancestor;
      }
      ancestor = ancestor.parentElement;
    }
    return valid[0];
  }

  function findAiOverviewRootAndContent() {
    const searchRoot =
      document.querySelector("#rcnt") ||
      document.querySelector("#center_col") ||
      document.querySelector("#search") ||
      document.querySelector("#main") ||
      document.querySelector('[role="main"]') ||
      document.body;

    if (!searchRoot) return null;

    // Strategy 1: Direct full-card Google AI Overview selectors (prefer whole containers over .YzCcne fragments)
    const containerSelectors = [
      'div[data-async-type="fol"]',
      '[data-attrid="SGE"]',
      '[data-attrid="AIOverview"]',
      "[data-mcpr]",
      ".M8OgIe",
      '[data-subtree="aimc"]',
    ];

    for (const sel of containerSelectors) {
      const matches = [...searchRoot.querySelectorAll(sel)].filter(
        (el) => !isInsideNavOrHeader(el) && !isElementHidden(el) && !isBoundaryContainer(el, searchRoot)
      );
      if (matches.length === 0) continue;

      let chosen = matches[0];
      if (matches.length > 1) {
        const lca = findLowestCommonContainer(matches, searchRoot);
        if (lca && !isBoundaryContainer(lca, searchRoot)) {
          chosen = lca;
        }
      }

      const outerCard = chosen.closest('.M8OgIe, div[data-async-type="fol"], [data-attrid="SGE"], [data-attrid="AIOverview"], [data-mcpr]');
      const rootEl =
        outerCard && !isBoundaryContainer(outerCard, searchRoot)
          ? outerCard
          : chosen.parentElement && !isBoundaryContainer(chosen.parentElement, searchRoot)
          ? chosen.parentElement
          : chosen;

      // Keep outerCard if chosen misses parts of the AI Overview (e.g., code blocks, siblings)
      const chosenTextLen = extractMeaningfulPreviewText(chosen).length;
      const rootTextLen = extractMeaningfulPreviewText(rootEl).length;
      const rootPreCount = rootEl.querySelectorAll ? rootEl.querySelectorAll("pre").length : 0;
      const chosenPreCount = chosen.querySelectorAll ? chosen.querySelectorAll("pre").length : 0;
      const contentEl =
        (rootTextLen > chosenTextLen * 1.15 || rootPreCount > chosenPreCount) && chosen !== rootEl
          ? rootEl
          : chosen;

      return {
        contentEl,
        rootEl,
      };
    }

    // Fallback for .YzCcne fragments: combine ALL .YzCcne elements under their common card ancestor
    const yzMatches = [...searchRoot.querySelectorAll(".YzCcne")].filter(
      (el) => !isInsideNavOrHeader(el) && !isElementHidden(el) && !el.closest("#rso")
    );
    if (yzMatches.length > 0) {
      const common = findLowestCommonContainer(yzMatches, searchRoot);
      let card = common;
      if (card && card.classList.contains("YzCcne") && card.parentElement && !isBoundaryContainer(card.parentElement, searchRoot)) {
        card = card.parentElement;
      }
      if (card && !isBoundaryContainer(card, searchRoot)) {
        const outer = card.closest('.M8OgIe, [data-subtree^="aim"], [data-mcpr]');
        const rootEl = outer && !isBoundaryContainer(outer, searchRoot) ? outer : card;
        return {
          contentEl: rootEl,
          rootEl,
        };
      }
    }

    // Strategy 2: Locate heading/label "AI 개요" or "AI Overview" inside search results area
    const labelCandidates = searchRoot.querySelectorAll(
      'h1, h2, h3, h4, strong, span, div, [role="heading"]'
    );
    for (const el of labelCandidates) {
      if (isInsideNavOrHeader(el) || isElementHidden(el)) continue;
      if (el.children.length > 3) continue;
      const text = normalizeText(el.textContent).toLowerCase();
      if (
        text === "ai 개요" ||
        text === "ai overview" ||
        text.startsWith("ai 개요 ") ||
        text.startsWith("ai overview ")
      ) {
        if (text.length > 40) continue;

        let curr = el.parentElement;
        let best = el.parentElement;
        while (curr && !isBoundaryContainer(curr, searchRoot)) {
          best = curr;
          if (
            curr.matches('[data-subtree^="aim"], [data-async-type="fol"], .M8OgIe, [jsname]') &&
            normalizeText(curr.textContent).length > 40
          ) {
            if (
              curr.parentElement &&
              !isBoundaryContainer(curr.parentElement, searchRoot) &&
              curr.parentElement.matches('[data-subtree^="aim"], .M8OgIe')
            ) {
              best = curr.parentElement;
            }
            break;
          }
          curr = curr.parentElement;
        }

        if (best) {
          const aimcList = best.querySelectorAll('[data-subtree="aimc"]');
          let contentEl = best;
          if (aimcList.length === 1) {
            const bestLen = extractMeaningfulPreviewText(best).length;
            const aimcLen = extractMeaningfulPreviewText(aimcList[0]).length;
            if (aimcLen >= bestLen * 0.8) {
              contentEl = aimcList[0];
            }
          }
          return {
            contentEl,
            rootEl: best,
          };
        }
      }
    }

    return null;
  }

  const EXPAND_MATCH_REGEX =
    /더\s*보기|더보기|모두\s*표시|전체\s*보기|자세히\s*보기|더\s*많은|펼치기|계속\s*읽기|show\s*more|show\s*all|view\s*more|read\s*more|see\s*more/i;

  const FORBIDDEN_EXPAND_KEYWORDS = [
    "ai 모드",
    "ai mode",
    "후속 질문",
    "follow-up",
    "ask a follow",
    "자세히 알아보기",
    "learn more",
    "법적 삭제",
    "피드백",
    "feedback",
    "공유",
    "share",
    "듣기",
    "listen",
    "복사",
    "copy",
    "좋아요",
    "싫어요",
  ];

  function dispatchRealClickSequence(btn) {
    const eventOpts = { bubbles: true, cancelable: true, view: window };
    for (const type of ["pointerdown", "mousedown", "pointerup", "mouseup"]) {
      try {
        btn.dispatchEvent(new MouseEvent(type, eventOpts));
      } catch {
        // Ignore event constructor limitations
      }
    }
    btn.click();
  }

  function tryExpandShowMore(rootEl, contentEl, clickedButtons, expandedTargetIds = null) {
    const containers = rootEl && rootEl !== contentEl ? [rootEl, contentEl] : [contentEl];
    let clickedAny = false;

    for (const container of containers) {
      if (!container) continue;
      const candidates = container.querySelectorAll(
        'button, [role="button"], [aria-expanded="false"], [jsaction]'
      );
      for (const btn of candidates) {
        if (clickedButtons.has(btn) || isElementHidden(btn)) continue;
        if (btn.disabled || btn.getAttribute("aria-disabled") === "true") continue;
        if (btn.getAttribute("aria-expanded") === "true") continue;

        const isExplicitControl =
          btn.tagName === "BUTTON" ||
          btn.getAttribute("role") === "button" ||
          btn.getAttribute("aria-expanded") === "false";

        // Skip generic jsaction containers that wrap paragraphs/lists/code
        if (!isExplicitControl) {
          if (btn.querySelector("p, ul, ol, pre, table, h1, h2, h3, h4")) continue;
          if (normalizeText(btn.textContent || "").length > 40) continue;
        }

        const anchor = btn.closest("a[href]");
        if (anchor) {
          const href = (anchor.getAttribute("href") || "").trim();
          if (href && href !== "#" && !href.startsWith("javascript:")) continue;
        }

        const labelText = normalizeText(btn.textContent || "").toLowerCase();
        const ariaText = normalizeText(btn.getAttribute("aria-label") || "").toLowerCase();
        const combined = `${labelText} ${ariaText}`.trim();
        const ariaControls = (btn.getAttribute("aria-controls") || "").trim();

        if (FORBIDDEN_EXPAND_KEYWORDS.some((kw) => combined.includes(kw))) continue;

        const hasReasonableLabel = labelText.length <= 40 && ariaText.length <= 60;
        const isExpandTextMatch =
          hasReasonableLabel &&
          (EXPAND_MATCH_REGEX.test(labelText) || EXPAND_MATCH_REGEX.test(ariaText));
        const isCollapsedToggleWithControls =
          btn.getAttribute("aria-expanded") === "false" &&
          Boolean(ariaControls) &&
          hasReasonableLabel &&
          !btn.closest("pre, table");

        if (isExpandTextMatch || isCollapsedToggleWithControls) {
          clickedButtons.add(btn);
          if (expandedTargetIds && ariaControls) {
            for (const targetId of ariaControls.split(/\s+/)) {
              if (targetId) expandedTargetIds.add(targetId);
            }
          }
          try {
            dispatchRealClickSequence(btn);
            clickedAny = true;
          } catch {
            // Ignore synthetic click failure
          }
        }
      }
    }

    return clickedAny;
  }

  function extractMeaningfulPreviewText(el) {
    if (!el) return "";
    const clone = el.cloneNode(true);
    const junk = clone.querySelectorAll(
      'script, style, noscript, template, svg, button, [role="button"], [aria-hidden="true"]'
    );
    for (const node of junk) {
      node.remove();
    }
    const raw = normalizeText(clone.textContent);
    if (!raw) return "";
    // Strip leading "AI 개요" / "AI Overview" label
    return raw
      .replace(/^(ai\s*개요|ai\s*overview)\s*/i, "")
      .replace(/(자세히\s*알아보기|learn\s*more|더보기|show\s*more|피드백|feedback)/gi, "")
      .trim();
  }

  function isReadyAiOverview(pair, elapsedMs = 0) {
    if (!pair || !pair.contentEl) return false;
    const { contentEl, rootEl } = pair;
    if (contentEl.getAttribute("aria-busy") === "true" || rootEl?.getAttribute("aria-busy") === "true") {
      return false;
    }
    const busyContainer = rootEl || contentEl;
    const busyNodes = [...busyContainer.querySelectorAll('[aria-busy="true"]')].filter(
      (n) => !isElementHidden(n)
    );
    if (busyNodes.length > 0 && elapsedMs < MAX_WAIT_MS - 3000) {
      return false;
    }

    const preview = extractMeaningfulPreviewText(contentEl);
    if (preview.length <= MIN_SUBSTANTIAL_CHARS) {
      return false;
    }
    if (LOADING_TEXT_PATTERNS.some((re) => re.test(preview))) {
      return false;
    }
    return true;
  }

  function isBlockTag(tag) {
    return (
      tag === "P" ||
      tag === "DIV" ||
      tag === "SECTION" ||
      tag === "ARTICLE" ||
      tag === "ASIDE" ||
      tag === "H1" ||
      tag === "H2" ||
      tag === "H3" ||
      tag === "H4" ||
      tag === "H5" ||
      tag === "H6" ||
      tag === "UL" ||
      tag === "OL" ||
      tag === "LI" ||
      tag === "PRE" ||
      tag === "TABLE" ||
      tag === "BLOCKQUOTE" ||
      tag === "HR" ||
      tag === "FIGURE" ||
      tag === "FIGCAPTION"
    );
  }

  function hasBlockChild(el) {
    for (const child of el.children) {
      if (isBlockTag(child.tagName)) return true;
    }
    return false;
  }

  function resolveUrl(rawHref) {
    if (!rawHref) return null;
    try {
      const abs = new URL(rawHref, location.href);
      if (
        isGoogleHost(abs.hostname) &&
        abs.pathname === "/url"
      ) {
        const target = abs.searchParams.get("q") || abs.searchParams.get("url");
        if (target) {
          return resolveUrl(target);
        }
      }
      if (abs.protocol !== "http:" && abs.protocol !== "https:") {
        return null;
      }
      return abs;
    } catch {
      return null;
    }
  }

  function isExcludedGoogleInternalUrl(urlObj) {
    if (!urlObj) return true;
    const host = urlObj.hostname.toLowerCase();
    if (
      /^(?:www\.)?google\.(?:com|co\.kr|[a-z]{2,3}(?:\.[a-z]{2})?)$/.test(host) ||
      /^(?:accounts|policies|ogs|apis|consent|translate|myaccount|play|mail|support)\.google\./.test(host) ||
      host === "safety.google" ||
      host.endsWith(".safety.google")
    ) {
      return true;
    }
    if (host.endsWith(".gstatic.com") || host.endsWith(".googleusercontent.com")) {
      return true;
    }
    return false;
  }

  function stripCopyLabels(text) {
    return normalizeText(text)
      .replace(/(코드\s*복사|copy\s*code|복사|copy)/gi, "")
      .trim();
  }

  function detectCodeLanguage(preEl) {
    const codeEl = preEl.querySelector("code");
    const candidates = [
      codeEl?.getAttribute("data-lang"),
      preEl.getAttribute("data-lang"),
      codeEl?.className,
      preEl.className,
    ];
    for (const item of candidates) {
      if (!item || typeof item !== "string") continue;
      const match = item.match(/(?:language-|lang-)([a-z0-9_+#-]+)/i);
      if (match) return match[1].toLowerCase();
      if (/^[a-z0-9_+#-]+$/i.test(item.trim()) && item.trim().length <= 20) {
        return item.trim().toLowerCase();
      }
    }

    // Walk up to 3 wrapper levels to handle nested Google code block headers
    let childBranch = preEl;
    let wrapper = preEl.parentElement;
    for (let depth = 0; depth < 3 && wrapper; depth += 1) {
      if (wrapper.querySelectorAll("pre").length !== 1) break;
      if (wrapper.querySelector("p, h1, h2, h3, h4, ul, ol, table")) break;

      if (wrapper.children.length >= 2 && wrapper.children.length <= 4) {
        for (const sibling of wrapper.children) {
          if (sibling === childBranch) continue;
          const txt = stripCopyLabels(sibling.textContent || "");
          if (/^[a-z0-9_+#.-]{1,20}$/i.test(txt)) {
            return txt.toLowerCase();
          }
        }
      }
      childBranch = wrapper;
      wrapper = wrapper.parentElement;
    }
    return "";
  }

  function collectPreDomText(node) {
    if (!node) return "";
    if (node.nodeType === Node.TEXT_NODE) {
      return node.nodeValue || "";
    }
    if (node.nodeType !== Node.ELEMENT_NODE) {
      return "";
    }
    const tag = node.tagName;
    if (tag === "SCRIPT" || tag === "STYLE" || tag === "BUTTON" || tag === "SVG") {
      return "";
    }
    if (tag === "BR") {
      return "\n";
    }
    let out = "";
    for (const child of node.childNodes) {
      out += collectPreDomText(child);
    }
    if ((tag === "DIV" || tag === "P" || tag === "LI" || tag === "TR") && out && !out.endsWith("\n")) {
      out += "\n";
    }
    return out;
  }

  function extractPreText(preEl) {
    const target = preEl.querySelector("code") || preEl;
    // DOM traversal preserves text & line breaks even in unlaid-out inactive background tabs
    let raw = collectPreDomText(target);
    if (!raw || !raw.trim()) {
      raw = target.innerText || target.textContent || "";
    }
    return raw.replace(/\u00a0/g, " ").replace(/\r\n?/g, "\n").replace(/^\n+|\n+$/g, "");
  }

  function renderInlineChildren(el, ctx) {
    let out = "";
    for (const child of el.childNodes) {
      out += nodeToMarkdown(child, ctx);
    }
    return out;
  }

  function tableToMarkdown(tableEl, ctx) {
    const rows = [];
    const trList = tableEl.querySelectorAll("tr");
    for (const tr of trList) {
      if (isElementHidden(tr)) continue;
      const cells = [];
      for (const cell of tr.children) {
        if (cell.tagName !== "TH" && cell.tagName !== "TD") continue;
        const rawCell = renderInlineChildren(cell, { ...ctx, inTable: true });
        const cleaned = rawCell
          .replace(/\r?\n+/g, " ")
          .replace(/\s+/g, " ")
          .replace(/\|/g, "\\|")
          .trim();
        cells.push(cleaned);
      }
      if (cells.length > 0) {
        rows.push(cells);
      }
    }

    if (rows.length === 0) return "";
    const colCount = Math.max(...rows.map((r) => r.length));
    const padRow = (r) => {
      const padded = r.slice();
      while (padded.length < colCount) padded.push("");
      return `| ${padded.join(" | ")} |`;
    };

    const header = padRow(rows[0]);
    const separator = `| ${Array(colCount).fill("---").join(" | ")} |`;
    const body = rows.slice(1).map(padRow);
    return `\n\n${[header, separator, ...body].join("\n")}\n\n`;
  }

  function isUiChromeLinkText(lowerText) {
    if (!lowerText) return true;
    if (UI_CHROME_TEXT_EXACT.has(lowerText)) return true;
    return (
      lowerText.includes("법적 삭제 요청") ||
      lowerText.includes("ai 모드에 대해 자세히") ||
      lowerText.includes("learn more about ai mode")
    );
  }

  function listToMarkdown(listEl, ctx) {
    const isOrdered = listEl.tagName === "OL";
    const startNum = isOrdered ? parseInt(listEl.getAttribute("start") || "1", 10) || 1 : 1;
    const indent = "  ".repeat(ctx.listDepth);
    const lines = [];
    let itemIndex = startNum;
    const hideOpts = {
      allowAriaHiddenCodeOrExpanded: true,
      expandedTargetIds: ctx.expandedTargetIds,
    };

    for (const child of listEl.children) {
      if (child.tagName !== "LI" || isUiChromeElement(child, hideOpts)) continue;

      let inlineParts = "";
      const nestedLists = [];
      for (const liChild of child.childNodes) {
        if (
          liChild.nodeType === Node.ELEMENT_NODE &&
          (liChild.tagName === "UL" || liChild.tagName === "OL")
        ) {
          nestedLists.push(liChild);
        } else {
          inlineParts += nodeToMarkdown(liChild, { ...ctx, listDepth: ctx.listDepth + 1 });
        }
      }

      const itemText = inlineParts
        .replace(/\n{2,}/g, "\n")
        .replace(/^\s+|\s+$/g, "")
        .replace(/\n/g, `\n${indent}  `);

      if (itemText) {
        const bullet = isOrdered ? `${itemIndex}. ` : "- ";
        lines.push(`${indent}${bullet}${itemText}`);
        itemIndex += 1;
      }

      for (const nested of nestedLists) {
        const nestedMd = listToMarkdown(nested, { ...ctx, listDepth: ctx.listDepth + 1 }).trimEnd();
        if (nestedMd) {
          lines.push(nestedMd.replace(/^\n+/, ""));
        }
      }
    }

    if (lines.length === 0) return "";
    if (ctx.listDepth === 0) {
      return `\n\n${lines.join("\n")}\n\n`;
    }
    return `\n${lines.join("\n")}`;
  }

  function nodeToMarkdown(
    node,
    ctx = { listDepth: 0, inTable: false, skipCodeHeaders: new Set(), expandedTargetIds: null }
  ) {
    if (!node) return "";

    if (node.nodeType === Node.TEXT_NODE) {
      const text = (node.nodeValue || "").replace(/\u00a0/g, " ").replace(/\s+/g, " ");
      return text;
    }

    if (node.nodeType !== Node.ELEMENT_NODE) {
      return "";
    }

    const el = node;
    if (ctx.skipCodeHeaders?.has(el)) {
      return "";
    }
    if (
      isUiChromeElement(el, {
        allowAriaHiddenCodeOrExpanded: true,
        expandedTargetIds: ctx.expandedTargetIds,
      })
    ) {
      return "";
    }

    const tag = el.tagName;

    if (tag === "BR") {
      return ctx.inTable ? " " : "\n";
    }

    if (tag === "HR") {
      return "\n\n---\n\n";
    }

    if (tag === "PRE") {
      const lang = detectCodeLanguage(el);
      const code = extractPreText(el);
      if (!code) return "";
      const fence = code.includes("```") ? "````" : "```";
      return `\n\n${fence}${lang}\n${code}\n${fence}\n\n`;
    }

    if (tag === "CODE") {
      const text = (el.textContent || "").replace(/\u00a0/g, " ").replace(/\s+/g, " ").trim();
      if (!text) return "";
      if (text.includes("`")) {
        return `\`\` ${text} \`\``;
      }
      return `\`${text}\``;
    }

    if (tag === "H1" || tag === "H2" || tag === "H3" || tag === "H4" || tag === "H5" || tag === "H6") {
      const text = normalizeText(renderInlineChildren(el, ctx));
      if (!text || UI_CHROME_TEXT_EXACT.has(text.toLowerCase())) return "";
      const level = tag === "H1" || tag === "H2" ? "##" : tag === "H3" ? "###" : "####";
      return `\n\n${level} ${text}\n\n`;
    }

    if (tag === "UL" || tag === "OL") {
      return listToMarkdown(el, ctx);
    }

    if (tag === "TABLE") {
      return tableToMarkdown(el, ctx);
    }

    if (tag === "BLOCKQUOTE") {
      const inner = renderInlineChildren(el, ctx).trim();
      if (!inner) return "";
      const quoted = inner
        .split("\n")
        .map((line) => `> ${line.trimEnd()}`)
        .join("\n");
      return `\n\n${quoted}\n\n`;
    }

    if (tag === "A") {
      const rawText = normalizeText(renderInlineChildren(el, ctx));
      if (!rawText || isUiChromeLinkText(rawText.toLowerCase())) {
        return "";
      }
      const resolved = resolveUrl(el.getAttribute("href"));
      if (resolved && !isExcludedGoogleInternalUrl(resolved)) {
        return `[${rawText}](${resolved.href})`;
      }
      return rawText;
    }

    if (tag === "STRONG" || tag === "B") {
      if (hasBlockChild(el)) {
        return renderInlineChildren(el, ctx);
      }
      const inner = renderInlineChildren(el, ctx).trim();
      if (!inner || UI_CHROME_TEXT_EXACT.has(inner.toLowerCase())) return "";
      return `**${inner}**`;
    }

    if (tag === "EM" || tag === "I") {
      if (hasBlockChild(el)) {
        return renderInlineChildren(el, ctx);
      }
      const inner = renderInlineChildren(el, ctx).trim();
      if (!inner || UI_CHROME_TEXT_EXACT.has(inner.toLowerCase())) return "";
      return `*${inner}*`;
    }

    // Detect nested or direct code block wrapper with language header / copy button
    if (el.children.length >= 2 && el.children.length <= 4) {
      const preList = el.querySelectorAll("pre");
      if (preList.length === 1 && !el.querySelector("p, h1, h2, h3, h4, ul, ol, table")) {
        const onlyPre = preList[0];
        for (const sibling of el.children) {
          if (sibling === onlyPre || sibling.contains(onlyPre)) continue;
          const txt = stripCopyLabels(sibling.textContent || "");
          if (!txt || /^[a-z0-9_+#.-]{1,20}$/i.test(txt)) {
            ctx.skipCodeHeaders.add(sibling);
          }
        }
      }
    }

    const inner = renderInlineChildren(el, ctx);
    const trimmed = inner.trim();
    if (!trimmed) return "";

    if (UI_CHROME_TEXT_EXACT.has(trimmed.toLowerCase())) {
      return "";
    }

    if (tag === "P" || isBlockTag(tag)) {
      if (hasBlockChild(el)) {
        return `\n${inner}\n`;
      }
      return `\n\n${trimmed}\n\n`;
    }

    return inner;
  }

  function cleanMarkdown(raw) {
    const lines = raw
      .replace(/\r\n?/g, "\n")
      .split("\n")
      .map((line) => {
        // Don't strip indentation inside lists or code blocks
        return line.replace(/[ \t]+$/g, "");
      });

    const filtered = [];
    let inCodeBlock = false;
    for (const line of lines) {
      const trimmed = line.trim();
      if (trimmed.startsWith("```") || trimmed.startsWith("````")) {
        inCodeBlock = !inCodeBlock;
        filtered.push(line);
        continue;
      }
      if (!inCodeBlock && UI_CHROME_TEXT_EXACT.has(trimmed.toLowerCase())) {
        continue;
      }
      filtered.push(line);
    }

    return filtered
      .join("\n")
      .replace(/[ \t]*\n[ \t]*\n[ \t]*\n+/g, "\n\n")
      .trim();
  }

  function domToMarkdown(contentEl, expandedTargetIds = null) {
    const raw = nodeToMarkdown(contentEl, {
      listDepth: 0,
      inTable: false,
      skipCodeHeaders: new Set(),
      expandedTargetIds,
    });
    return cleanMarkdown(raw);
  }

  function extractSources(rootEl, contentEl) {
    const seen = new Set();
    const sources = [];
    const containers = rootEl && rootEl !== contentEl ? [rootEl, contentEl] : [contentEl];

    for (const container of containers) {
      if (!container) continue;
      const anchors = container.querySelectorAll("a[href]");
      for (const a of anchors) {
        if (isElementHidden(a)) continue;
        const resolved = resolveUrl(a.getAttribute("href"));
        if (!resolved || isExcludedGoogleInternalUrl(resolved)) continue;

        // Clean text-fragment highlight hash for deduplication & cleaner URLs
        if (resolved.hash && resolved.hash.startsWith("#:~:text=")) {
          resolved.hash = "";
        }

        const finalUrl = resolved.href;
        if (seen.has(finalUrl)) continue;
        seen.add(finalUrl);

        let title = normalizeText(a.getAttribute("aria-label") || "");
        if (!title) {
          // Prefer heading/title child if anchor wraps a card
          const headingChild = a.querySelector("h3, h4, [role='heading'], .mNme1d, .Nn35F");
          title = normalizeText(headingChild ? headingChild.textContent : a.textContent);
        }
        if (!title || UI_CHROME_TEXT_EXACT.has(title.toLowerCase())) {
          title = resolved.hostname;
        }

        sources.push({
          title,
          url: finalUrl,
        });
      }
    }

    return sources;
  }

  if (typeof globalThis.__GSEARCH_EXTRACTOR_TEST_HOOK__ === "function") {
    globalThis.__GSEARCH_EXTRACTOR_TEST_HOOK__({
      domToMarkdown,
      tryExpandShowMore,
      extractSources,
      isReadyAiOverview,
      findAiOverviewRootAndContent,
      extractPreText,
      detectCodeLanguage,
    });
    return Promise.resolve({ status: "test-hook" });
  }

  // Main execution entry point (returns Promise for chrome.scripting.executeScript)
  return (async () => {
    if (isCaptchaPage()) {
      return { status: "captcha" };
    }
    if (isBlockedPage()) {
      return {
        status: "blocked",
        errorMessage: "사내 네트워크 정책에 의해 차단된 페이지가 감지되었습니다.",
      };
    }

    return await new Promise((resolve) => {
      const startedAt = Date.now();
      let finished = false;
      let sawAiContainer = false;
      let currentContainer = null;
      let stabilityTimer = null;
      let noOverviewTimer = null;
      let maxTimeoutTimer = null;
      let observer = null;
      const clickedButtons = new WeakSet();
      const expandedTargetIds = new Set();

      const cleanup = () => {
        if (stabilityTimer) {
          clearTimeout(stabilityTimer);
          stabilityTimer = null;
        }
        if (noOverviewTimer) {
          clearTimeout(noOverviewTimer);
          noOverviewTimer = null;
        }
        if (maxTimeoutTimer) {
          clearTimeout(maxTimeoutTimer);
          maxTimeoutTimer = null;
        }
        if (observer) {
          observer.disconnect();
          observer = null;
        }
      };

      const finish = (payload) => {
        if (finished) return;
        finished = true;
        cleanup();
        resolve(payload);
      };

      const attemptExtract = (pair) => {
        if (!pair || !isReadyAiOverview(pair, Date.now() - startedAt)) return false;
        const answerMarkdown = domToMarkdown(pair.contentEl, expandedTargetIds);
        if (!answerMarkdown || answerMarkdown.length <= 10) {
          return false;
        }
        const sources = extractSources(pair.rootEl, pair.contentEl);
        finish({
          status: "ok",
          answerMarkdown,
          sources,
        });
        return true;
      };

      const scheduleStabilityCheck = (pair) => {
        if (stabilityTimer) {
          clearTimeout(stabilityTimer);
        }
        stabilityTimer = setTimeout(() => {
          stabilityTimer = null;
          if (finished) return;
          if (isCaptchaPage()) {
            finish({ status: "captcha" });
            return;
          }
          const latestPair = findAiOverviewRootAndContent() || pair;
          if (
            tryExpandShowMore(
              latestPair.rootEl,
              latestPair.contentEl,
              clickedButtons,
              expandedTargetIds
            )
          ) {
            scheduleStabilityCheck(latestPair);
            return;
          }
          if (!attemptExtract(latestPair)) {
            // Still loading or became invalid; wait for further mutations
            currentContainer = latestPair?.contentEl || null;
          }
        }, STABILITY_DEBOUNCE_MS);
      };

      const evaluateDom = (mutations = null) => {
        if (finished) return;

        if (isCaptchaPage()) {
          finish({ status: "captcha" });
          return;
        }
        if (isBlockedPage()) {
          finish({
            status: "blocked",
            errorMessage: "사내 네트워크 정책에 의해 차단된 페이지가 감지되었습니다.",
          });
          return;
        }

        const pair = findAiOverviewRootAndContent();
        if (!pair) {
          currentContainer = null;
          if (stabilityTimer) {
            clearTimeout(stabilityTimer);
            stabilityTimer = null;
          }
          return;
        }

        sawAiContainer = true;

        const expandedNow = tryExpandShowMore(
          pair.rootEl,
          pair.contentEl,
          clickedButtons,
          expandedTargetIds
        );
        if (expandedNow) {
          currentContainer = pair.contentEl;
          scheduleStabilityCheck(pair);
          return;
        }

        if (!isReadyAiOverview(pair, Date.now() - startedAt)) {
          currentContainer = pair.contentEl;
          if (stabilityTimer) {
            clearTimeout(stabilityTimer);
            stabilityTimer = null;
          }
          return;
        }

        const containerChanged = currentContainer !== pair.contentEl;
        currentContainer = pair.contentEl;

        let mutatedInside = containerChanged || !stabilityTimer;
        if (!mutatedInside && Array.isArray(mutations)) {
          for (const m of mutations) {
            if (
              pair.contentEl.contains(m.target) ||
              (m.target instanceof Node && m.target.contains(pair.contentEl))
            ) {
              mutatedInside = true;
              break;
            }
          }
        }

        if (mutatedInside) {
          scheduleStabilityCheck(pair);
        }
      };

      const rootTarget = document.body || document.documentElement;
      if (!rootTarget) {
        finish({
          status: "no_ai_overview",
          errorMessage: "이 검색어에 AI 개요가 표시되지 않았습니다.",
        });
        return;
      }

      observer = new MutationObserver((mutations) => {
        evaluateDom(mutations);
      });
      observer.observe(rootTarget, {
        childList: true,
        subtree: true,
        characterData: true,
      });

      noOverviewTimer = setTimeout(() => {
        if (finished) return;
        if (!sawAiContainer) {
          finish({
            status: "no_ai_overview",
            errorMessage: "이 검색어에 AI 개요가 표시되지 않았습니다.",
          });
        }
      }, NO_OVERVIEW_WAIT_MS);

      maxTimeoutTimer = setTimeout(() => {
        if (finished) return;
        if (isCaptchaPage()) {
          finish({ status: "captcha" });
          return;
        }
        const pair = findAiOverviewRootAndContent();
        if (attemptExtract(pair)) {
          return;
        }
        finish({
          status: "no_ai_overview",
          errorMessage: "이 검색어에 AI 개요가 표시되지 않았습니다.",
        });
      }, MAX_WAIT_MS);

      // Initial check immediately after injection
      evaluateDom(null);
    });
  })();
})();
