export const DEFAULT_MAX_CHARS = 1000;
export const DEFAULT_MAX_URL_BYTES = 9000;

const DEFAULT_ANSWER_SUMMARY_LEN = 200;
const DEFAULT_TOPIC_SUMMARY_LEN = 80;

/**
 * Slices a string to at most `maxChars` UTF-16 code units without splitting
 * a surrogate pair (which would cause `encodeURIComponent` to throw URIError).
 */
function safeSlice(str, maxChars) {
  if (maxChars <= 0) return "";
  if (str.length <= maxChars) return str;
  let end = maxChars;
  const code = str.charCodeAt(end - 1);
  if (code >= 0xd800 && code <= 0xdbff) {
    end -= 1;
  }
  return str.slice(0, end);
}

/**
 * Trims `str` so that BOTH `str.length <= maxChars` and
 * `encodeURIComponent(str).length <= maxUrlBytes`.
 */
function trimToFit(str, maxChars, maxUrlBytes) {
  if (maxChars <= 0 || maxUrlBytes <= 0 || !str) return "";
  let candidate = safeSlice(str, maxChars);
  if (encodeURIComponent(candidate).length <= maxUrlBytes) {
    return candidate;
  }

  // Binary search on code-unit length for the longest valid prefix within maxUrlBytes
  let lo = 0;
  let hi = candidate.length;
  while (lo < hi) {
    const mid = Math.ceil((lo + hi) / 2);
    const sliced = safeSlice(candidate, mid);
    if (encodeURIComponent(sliced).length <= maxUrlBytes) {
      lo = sliced.length;
      if (lo < mid) {
        // Surrogate adjustment landed at mid - 1; advance if mid itself couldn't be tested
        break;
      }
    } else {
      hi = mid - 1;
    }
  }
  let res = safeSlice(candidate, lo);
  while (res.length > 0 && encodeURIComponent(res).length > maxUrlBytes) {
    res = safeSlice(res, res.length - 1);
  }
  return res;
}

function stripMarkdownToLine(text, { stripFencedBodies = true } = {}) {
  let s = String(text ?? "");

  if (stripFencedBodies) {
    s = s.replace(/```[\s\S]*?```/g, " ");
    s = s.replace(/```[\s\S]*$/g, " ");
    s = s.replace(/~~~[\s\S]*?~~~/g, " ");
    s = s.replace(/~~~[\s\S]*$/g, " ");
  } else {
    s = s.replace(/```[^\n]*\n?/g, " ");
    s = s.replace(/~~~[^\n]*\n?/g, " ");
  }

  // Remove markdown table separator lines (e.g., | --- | :---: |)
  s = s.replace(/^\s*\|?(?:\s*:?-+:?\s*\|)+\s*:?-+:?\s*\|?\s*$/gm, " ");
  // Replace table pipes with spaces
  s = s.replace(/\|/g, " ");

  // Images and links
  s = s.replace(/!\[([^\]]*)\]\([^)]*\)/g, "$1");
  s = s.replace(/\[([^\]]+)\]\([^)]*\)/g, "$1");

  // Headings, blockquotes, list markers
  s = s.replace(/^\s{0,3}#{1,6}\s+/gm, "");
  s = s.replace(/^\s{0,3}>\s?/gm, "");
  s = s.replace(/^\s*(?:[-*+]|\d+\.)\s+/gm, "");

  // Inline code and emphasis (preserving underscores inside identifiers like zevu5_123)
  s = s.replace(/`([^`]+)`/g, "$1");
  s = s.replace(/\*\*([^*]+)\*\*/g, "$1");
  s = s.replace(/(^|\s)__([^_]+)__(?=\s|[.,!?;:]|$)/g, "$1$2");
  s = s.replace(/~~([^~]+)~~/g, "$1");
  s = s.replace(/(^|\s)\*([^*]+)\*(?=\s|[.,!?;:]|$)/g, "$1$2");
  s = s.replace(/(^|\s)_([^_]+)_(?=\s|[.,!?;:]|$)/g, "$1$2");

  return s.replace(/\s+/g, " ").trim();
}

/**
 * Cleans markdown code fences, tables, and extra whitespace into a concise
 * single-line summary up to `maxLen` characters.
 */
export function summarizeAnswer(markdown, maxLen = DEFAULT_ANSWER_SUMMARY_LEN) {
  if (!markdown || typeof markdown !== "string" || maxLen <= 0) {
    return "";
  }

  let cleaned = stripMarkdownToLine(markdown, { stripFencedBodies: true });
  if (!cleaned) {
    cleaned = stripMarkdownToLine(markdown, { stripFencedBodies: false });
  }
  if (!cleaned) return "";

  if (cleaned.length <= maxLen) return cleaned;
  if (maxLen <= 3) return safeSlice(cleaned, maxLen);
  return safeSlice(cleaned, maxLen - 3).trimEnd() + "...";
}

/**
 * Strips `***` masking placeholders before assembling a Google Search query so
 * asterisks or empty brackets do not interfere with Google Search operators or
 * AI Overview retrieval.
 */
export function stripMaskTokensForSearch(text) {
  let s = String(text ?? "");
  if (!s) return "";

  // 1. Remove parenthesized/bracketed masking groups e.g. "( *** )", "(***, ***)", "[***]"
  s = s.replace(/\(\s*\*{3}(?:\s*[,;/|@:-]\s*\*{3})*\s*\)/g, " ");
  s = s.replace(/\[\s*\*{3}(?:\s*[,;/|@:-]\s*\*{3})*\s*\]/g, " ");

  // 2. Clean connector "@" adjacent to masking tokens e.g. "***@***", "ssh ***@"
  s = s.replace(/\*{3}\s*@\s*\*{3}/g, " ");
  s = s.replace(/(^|\s)\*{3}@/g, "$1");
  s = s.replace(/@\*{3}(?=\s|$)/g, " ");

  // 3. Remove any remaining *** tokens
  s = s.replace(/\*{3}/g, " ");

  // 4. Normalize spaces and clean stray space before punctuation
  s = s.replace(/\s+/g, " ").replace(/\s+([,.;:?!])/g, "$1").trim();
  return s;
}

/**
 * Replaces shell metacharacters / Google search operators (`|`, `||`, `&&`, `;`,
 * backticks, `$(`, `<`, `>`) and line breaks with spaces before sending a query
 * to Google Search so neither Google's OR operator nor corporate WAF/proxy
 * command-injection/CRLF rules block the request.
 */
export function sanitizeSearchOperators(text) {
  let s = String(text ?? "");
  if (!s) return "";

  s = s
    .replace(/\|\|/g, " ")
    .replace(/\|/g, " ")
    .replace(/&&/g, " ")
    .replace(/\$\(/g, " ")
    .replace(/[;`<>\r\n]/g, " ");

  return s.replace(/\s+/g, " ").replace(/\s+([,.:?!])/g, "$1").trim();
}

function normalizeTurn(turn) {
  if (!turn || typeof turn !== "object") return null;
  if (turn.status === "error" || turn.status === "loading") return null;

  const qRaw = turn.questionMasked ?? turn.question ?? "";
  let aRaw = turn.answerMarkdown ?? turn.answer ?? "";

  if (Array.isArray(turn.versions) && turn.versions.length > 0) {
    const idx =
      typeof turn.activeVersionIndex === "number" &&
      turn.activeVersionIndex >= 0 &&
      turn.activeVersionIndex < turn.versions.length
        ? turn.activeVersionIndex
        : turn.versions.length - 1;
    const active = turn.versions[idx];
    if (active?.status === "error" || active?.status === "loading") {
      return null;
    }
    if (!aRaw) {
      aRaw = active?.answerMarkdown ?? active?.answer ?? "";
    }
  }

  const q = sanitizeSearchOperators(stripMaskTokensForSearch(stripMarkdownToLine(String(qRaw))));
  const a = stripMaskTokensForSearch(String(aRaw ?? ""));
  if (!q && !a.trim()) return null;

  return { q, rawA: a };
}

function normalizePinnedContexts(pinnedContexts) {
  if (!Array.isArray(pinnedContexts)) return [];
  const items = [];
  for (const entry of pinnedContexts) {
    if (!entry || typeof entry !== "object") continue;
    if (entry.enabled === false) continue;
    if (typeof entry.text !== "string") continue;
    const text = sanitizeSearchOperators(stripMaskTokensForSearch(entry.text));
    if (text) items.push(text);
  }
  return items;
}

function assemblePrompt({ pinnedLines, olderTopics, recentTurns, currentQ }) {
  const hasContext =
    pinnedLines.length > 0 || olderTopics.length > 0 || recentTurns.length > 0;
  if (!hasContext) {
    return currentQ || "";
  }

  const sections = [];

  if (pinnedLines.length > 0) {
    sections.push(`[고정 맥락]\n${pinnedLines.join("\n")}`);
  }

  if (olderTopics.length > 0 || recentTurns.length > 0) {
    const historyLines = [];
    for (const topic of olderTopics) {
      historyLines.push(`[이전 주제] ${topic}`);
    }
    for (const turn of recentTurns) {
      const summary =
        turn.answerMaxLen > 0
          ? sanitizeSearchOperators(summarizeAnswer(turn.rawA, turn.answerMaxLen))
          : "";
      if (summary) {
        historyLines.push(`[Q] ${turn.q} / [A] ${summary}`);
      } else {
        historyLines.push(`[Q] ${turn.q}`);
      }
    }
    sections.push(`[이전 대화]\n${historyLines.join("\n")}`);
  }

  sections.push(currentQ ? `[현재 질문]\n${currentQ}` : "[현재 질문]");
  return sections.join("\n\n");
}

/**
 * Assembles a Google Search prompt combining pinned contexts, conversation
 * history (last 2 turns detailed + older turns as 1-line topics), and the
 * current question while enforcing both character and percent-encoded byte budgets.
 */
export function buildSearchQuery({
  pinnedContexts = [],
  turns = [],
  currentQuestion = "",
  maxChars = DEFAULT_MAX_CHARS,
  maxUrlBytes = DEFAULT_MAX_URL_BYTES,
} = {}) {
  const pinnedLines = normalizePinnedContexts(pinnedContexts);
  const normalizedTurns = Array.isArray(turns)
    ? turns.map(normalizeTurn).filter(Boolean)
    : [];

  const olderRaw =
    normalizedTurns.length > 2
      ? normalizedTurns.slice(0, normalizedTurns.length - 2)
      : [];
  const recentRaw = normalizedTurns.slice(-2);

  const olderTopics = olderRaw
    .map((t) => sanitizeSearchOperators(summarizeAnswer(t.q || t.rawA, DEFAULT_TOPIC_SUMMARY_LEN)))
    .filter(Boolean);

  const recentTurns = recentRaw.map((t) => ({
    q: t.q,
    rawA: t.rawA,
    answerMaxLen: DEFAULT_ANSWER_SUMMARY_LEN,
  }));

  let currentQ = sanitizeSearchOperators(stripMaskTokensForSearch(currentQuestion));

  const fits = (text) =>
    text.length <= maxChars && encodeURIComponent(text).length <= maxUrlBytes;

  const currentState = () => ({
    pinnedLines,
    olderTopics,
    recentTurns,
    currentQ,
  });

  let truncated = false;
  let query = assemblePrompt(currentState());

  if (!fits(query)) {
    truncated = true;

    // 1. Drop older 1-line topics oldest-first
    while (!fits(query) && olderTopics.length > 0) {
      olderTopics.shift();
      query = assemblePrompt(currentState());
    }

    // 2. Shorten/drop the older of the recent 2 turns
    if (!fits(query) && recentTurns.length === 2) {
      for (const len of [100, 40, 0]) {
        recentTurns[0].answerMaxLen = len;
        query = assemblePrompt(currentState());
        if (fits(query)) break;
      }
      if (!fits(query)) {
        recentTurns.shift();
        query = assemblePrompt(currentState());
      }
    }

    // 3. Trim answer summary length on the remaining recent turn, then drop if needed
    if (!fits(query) && recentTurns.length > 0) {
      for (const len of [120, 60, 30, 0]) {
        recentTurns[0].answerMaxLen = len;
        query = assemblePrompt(currentState());
        if (fits(query)) break;
      }
      if (!fits(query)) {
        recentTurns.shift();
        query = assemblePrompt(currentState());
      }
    }

    // 4. Last resort (part 1): trim/drop pinned contexts
    while (!fits(query) && pinnedLines.length > 0) {
      const lastIdx = pinnedLines.length - 1;
      // Try trimming the last pinned line first before dropping it entirely
      const withoutLast = pinnedLines.slice(0, lastIdx);
      const baseWithoutLast = assemblePrompt({
        pinnedLines: withoutLast,
        olderTopics,
        recentTurns,
        currentQ,
      });

      if (pinnedLines[lastIdx].length > 20 && fits(baseWithoutLast)) {
        // Shrink the last pinned item until it fits
        let lo = 0;
        let hi = pinnedLines[lastIdx].length;
        let best = "";
        while (lo <= hi) {
          const mid = Math.floor((lo + hi) / 2);
          const candidateText =
            mid > 3
              ? safeSlice(pinnedLines[lastIdx], mid - 3).trimEnd() + "..."
              : "";
          const testPinned = candidateText
            ? [...withoutLast, candidateText]
            : withoutLast;
          const candidateQuery = assemblePrompt({
            pinnedLines: testPinned,
            olderTopics,
            recentTurns,
            currentQ,
          });
          if (fits(candidateQuery)) {
            best = candidateText;
            lo = mid + 1;
          } else {
            hi = mid - 1;
          }
        }
        if (best) {
          pinnedLines[lastIdx] = best;
        } else {
          pinnedLines.pop();
        }
      } else {
        pinnedLines.pop();
      }
      query = assemblePrompt(currentState());
    }

    // 5. Last resort (part 2): trim currentQuestion to fit within budget
    if (!fits(query) && currentQ) {
      const headerOnly = assemblePrompt({
        pinnedLines,
        olderTopics,
        recentTurns,
        currentQ: "",
      });
      if (fits(headerOnly)) {
        const prefix = headerOnly ? headerOnly + "\n" : "";
        let lo = 0;
        let hi = currentQ.length;
        let bestQ = "";
        while (lo <= hi) {
          const mid = Math.floor((lo + hi) / 2);
          const sliced = safeSlice(currentQ, mid).trimEnd();
          const candidate = sliced ? prefix + sliced : headerOnly;
          if (fits(candidate)) {
            bestQ = sliced;
            lo = mid + 1;
          } else {
            hi = mid - 1;
          }
        }
        currentQ = bestQ;
        query = assemblePrompt(currentState());
      }
    }

    // Absolute safety guard if maxChars/maxUrlBytes is smaller than headers themselves
    if (!fits(query)) {
      query = trimToFit(query, maxChars, maxUrlBytes);
    }
  }

  return {
    query,
    charCount: query.length,
    encodedBytes: encodeURIComponent(query).length,
    includedTurnCount: olderTopics.length + recentTurns.length,
    truncated,
  };
}

/**
 * Builds a standard Google Search URL (never includes `udm=50`).
 * Normalizes line breaks and strips shell/operator characters that can break
 * Google Search or trigger corporate WAF/proxy blocking.
 */
export function buildGoogleSearchUrl(query) {
  const normalized = sanitizeSearchOperators(String(query ?? ""));
  return "https://www.google.com/search?q=" + encodeURIComponent(normalized);
}
