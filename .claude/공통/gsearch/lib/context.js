export const DEFAULT_MAX_CHARS = 1000;
export const DEFAULT_MAX_URL_BYTES = 9000;

const DEFAULT_ANSWER_SUMMARY_LEN = 200;
const DEFAULT_TOPIC_SUMMARY_LEN = 80;

/**
 * Slices a string to at most `maxChars` UTF-16 code units without splitting
 * a surrogate pair.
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
 * current question.
 *
 * Overflow policy:
 * - If `dropOldestCount > 0`, drops that many oldest valid turns up front
 *   (used on automatic retry after an over-limit search failure).
 * - Otherwise, if the assembled query exceeds `maxChars` (default 1,000),
 *   drops only the single oldest valid turn. If it still exceeds `maxChars`,
 *   proceeds as-is without truncating further.
 */
export function buildSearchQuery({
  pinnedContexts = [],
  turns = [],
  currentQuestion = "",
  maxChars = DEFAULT_MAX_CHARS,
  maxUrlBytes = DEFAULT_MAX_URL_BYTES,
  dropOldestCount = 0,
} = {}) {
  const pinnedLines = normalizePinnedContexts(pinnedContexts);
  const normalizedTurns = Array.isArray(turns)
    ? turns.map(normalizeTurn).filter(Boolean)
    : [];
  const currentQ = sanitizeSearchOperators(stripMaskTokensForSearch(currentQuestion));

  const buildFromTurns = (activeTurns) => {
    const olderRaw =
      activeTurns.length > 2 ? activeTurns.slice(0, activeTurns.length - 2) : [];
    const recentRaw = activeTurns.slice(-2);

    const olderTopics = olderRaw
      .map((t) =>
        sanitizeSearchOperators(summarizeAnswer(t.q || t.rawA, DEFAULT_TOPIC_SUMMARY_LEN))
      )
      .filter(Boolean);

    const recentTurns = recentRaw.map((t) => ({
      q: t.q,
      rawA: t.rawA,
      answerMaxLen: DEFAULT_ANSWER_SUMMARY_LEN,
    }));

    return {
      query: assemblePrompt({ pinnedLines, olderTopics, recentTurns, currentQ }),
      includedTurnCount: olderTopics.length + recentTurns.length,
    };
  };

  const keptTurns = [...normalizedTurns];
  const droppedQuestions = [];

  const explicitDrop = Math.max(0, Math.floor(Number(dropOldestCount) || 0));
  if (explicitDrop > 0) {
    const toDrop = Math.min(explicitDrop, keptTurns.length);
    for (let i = 0; i < toDrop; i += 1) {
      const removed = keptTurns.shift();
      if (removed) {
        droppedQuestions.push(removed.q || summarizeAnswer(removed.rawA, DEFAULT_TOPIC_SUMMARY_LEN));
      }
    }
  }

  let built = buildFromTurns(keptTurns);

  // If over maxChars on initial build (dropOldestCount === 0), drop only the oldest turn once.
  // If still over maxChars after dropping 1 turn, proceed as-is.
  if (explicitDrop === 0 && built.query.length > maxChars && keptTurns.length > 0) {
    const removed = keptTurns.shift();
    if (removed) {
      droppedQuestions.push(removed.q || summarizeAnswer(removed.rawA, DEFAULT_TOPIC_SUMMARY_LEN));
    }
    built = buildFromTurns(keptTurns);
  }

  const query = built.query;
  const encodedBytes = encodeURIComponent(query).length;

  return {
    query,
    charCount: query.length,
    encodedBytes,
    includedTurnCount: built.includedTurnCount,
    totalValidTurnCount: normalizedTurns.length,
    droppedQuestions,
    exceededLimit: query.length > maxChars,
    truncated: droppedQuestions.length > 0,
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
