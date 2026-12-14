/**
 * 민감정보 마스킹 모듈 (순수 Vanilla ES Module, 외부 의존성 없음)
 */

export const MASK_TOKEN = "***";

export const DEFAULT_MASK_SETTINGS = {
  enabled: {
    userPath: true,
    ipv4: true,
    ipv6: true,
    mac: true,
    t1: true,
    t2: true,
    t3: true,
    fqdn: true
  },
  prefixes: ["web", "was", "db", "s", "zevu", "pk"],
  customRules: [
    {
      id: "custom-zevu",
      name: "zevu5_123 형태",
      pattern: "\\b(P)\\d_\\d{3}\\b",
      enabled: true
    },
    {
      id: "custom-pk3",
      name: "pk3host100 형태",
      pattern: "\\b(P)\\d[a-z]+\\d{3}\\b",
      enabled: true
    }
  ],
  extraDomains: [],
  exclusions: ["localhost", "example.com", "google.com", "redhat.com"]
};

const RULE_PRIORITY = {
  userPath: 100,
  fqdn: 90,
  extraDomain: 85,
  t2: 74,
  t3: 73,
  t1: 72,
  custom: 70,
  mac: 53,
  ipv6: 52,
  ipv4: 51
};

const RULE_LABELS = {
  userPath: "사용자 경로",
  ipv4: "IPv4",
  ipv6: "IPv6",
  mac: "MAC 주소",
  t1: "호스트명 (T1)",
  t2: "호스트명 (T2)",
  t3: "호스트명 (T3)",
  fqdn: "FQDN",
  extraDomain: "사내 도메인"
};

const USER_PATH_REGEX = /(?:^|(?<=[\s'"(=:,;@]))\/user[^\s'"<>(),;@]*/g;
const IPV4_OCTET = "(?:25[0-5]|2[0-4]\\d|1\\d\\d|[1-9]?\\d)";
const IPV4_SOURCE = `\\b(?:${IPV4_OCTET}\\.){3}${IPV4_OCTET}\\b`;
const IPV4_REGEX = new RegExp(IPV4_SOURCE, "g");

const IPV6_SEG = "[0-9a-fA-F]{1,4}";
const IPV4_ADDR = `(?:${IPV4_OCTET}\\.){3}${IPV4_OCTET}`;
const IPV6_REGEX = new RegExp(
  `(?<![0-9a-zA-Z:])(?:` +
    `::(?:ffff(?::0{1,4})?:)?${IPV4_ADDR}|` +
    `(?:${IPV6_SEG}:){1,4}:${IPV4_ADDR}|` +
    `(?:${IPV6_SEG}:){7}${IPV6_SEG}|` +
    `(?:${IPV6_SEG}:){1,6}:${IPV6_SEG}|` +
    `(?:${IPV6_SEG}:){1,5}(?::${IPV6_SEG}){1,2}|` +
    `(?:${IPV6_SEG}:){1,4}(?::${IPV6_SEG}){1,3}|` +
    `(?:${IPV6_SEG}:){1,3}(?::${IPV6_SEG}){1,4}|` +
    `(?:${IPV6_SEG}:){1,2}(?::${IPV6_SEG}){1,5}|` +
    `${IPV6_SEG}:(?::${IPV6_SEG}){1,6}|` +
    `:(?::${IPV6_SEG}){1,7}|` +
    `(?:${IPV6_SEG}:){1,7}:` +
  `)(?![0-9a-zA-Z:]|\\.\\d)`,
  "g"
);

const MAC_REGEX = /\b(?:(?:[0-9a-fA-F]{2}:){5}[0-9a-fA-F]{2}|(?:[0-9a-fA-F]{2}-){5}[0-9a-fA-F]{2}|(?:[0-9a-fA-F]{4}\.){2}[0-9a-fA-F]{4})\b/g;
const FQDN_SUFFIX_REGEX = /^(?:\.[a-z0-9-]+)+/i;

function escapeRegExp(str) {
  return String(str).replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

function buildPrefixGroup(prefixes) {
  if (!Array.isArray(prefixes)) return null;
  const cleaned = [...new Set(
    prefixes
      .map((p) => String(p ?? "").trim())
      .filter(Boolean)
  )].sort((a, b) => b.length - a.length);

  if (cleaned.length === 0) return null;
  return `(?:${cleaned.map(escapeRegExp).join("|")})`;
}

function resolvePatternWithPrefixes(pattern, prefixGroup) {
  if (!pattern.includes("(P)")) {
    return { skip: false, source: pattern };
  }
  if (!prefixGroup) {
    return { skip: true, source: null };
  }
  return {
    skip: false,
    source: pattern.replace(/\(P\)/g, () => prefixGroup)
  };
}

/**
 * 사용자 정의 정규식 패턴 문법을 검증합니다.
 * @param {string} pattern
 * @param {string[]} [prefixes]
 * @returns {{ valid: true } | { valid: false, error: string }}
 */
export function validateRegexPattern(pattern, prefixes = DEFAULT_MASK_SETTINGS.prefixes) {
  if (typeof pattern !== "string" || !pattern.trim()) {
    return { valid: false, error: "정규식 패턴이 비어 있습니다." };
  }

  let source = pattern;
  if (pattern.includes("(P)")) {
    const prefixGroup = buildPrefixGroup(prefixes) || "(?:p)";
    source = pattern.replace(/\(P\)/g, () => prefixGroup);
  }

  try {
    new RegExp(source, "gi");
    return { valid: true };
  } catch (err) {
    return { valid: false, error: err instanceof Error ? err.message : String(err) };
  }
}

function normalizeExclusions(exclusions) {
  if (!Array.isArray(exclusions)) return [];
  return exclusions
    .map((item) => String(item ?? "").trim().toLowerCase().replace(/^\.+/, ""))
    .filter(Boolean);
}

function isExcludedToken(token, normalizedExclusions) {
  if (normalizedExclusions.length === 0) return false;
  const lower = token.toLowerCase();
  const hostPart = lower.includes("@") ? lower.split("@").pop() : lower;

  return normalizedExclusions.some((excl) =>
    lower === excl ||
    lower.endsWith(`.${excl}`) ||
    hostPart === excl ||
    hostPart.endsWith(`.${excl}`)
  );
}

function collectRegexMatches(text, regex, createCandidate) {
  const results = [];
  regex.lastIndex = 0;
  let match;
  while ((match = regex.exec(text)) !== null) {
    const value = match[0];
    if (!value) {
      regex.lastIndex += 1;
      continue;
    }
    const start = match.index;
    const end = start + value.length;
    results.push(createCandidate(value, start, end));
  }
  return results;
}

function normalizeSettings(settings) {
  const base = DEFAULT_MASK_SETTINGS;
  const input = settings && typeof settings === "object" ? settings : {};
  return {
    enabled: { ...base.enabled, ...(input.enabled && typeof input.enabled === "object" ? input.enabled : {}) },
    prefixes: Array.isArray(input.prefixes) ? input.prefixes : base.prefixes,
    customRules: Array.isArray(input.customRules) ? input.customRules : base.customRules,
    extraDomains: Array.isArray(input.extraDomains) ? input.extraDomains : base.extraDomains,
    exclusions: Array.isArray(input.exclusions) ? input.exclusions : base.exclusions
  };
}

/**
 * 입력 텍스트에서 민감정보를 탐지하고 마스킹합니다.
 * @param {string} text
 * @param {object} [settings]
 * @param {string[] | Set<string>} [disabledKeys]
 * @returns {{ maskedText: string, detections: Array, segments: Array }}
 */
export function maskText(text, settings = DEFAULT_MASK_SETTINGS, disabledKeys = []) {
  if (text == null || text === "") {
    return {
      maskedText: text == null ? "" : "",
      detections: [],
      segments: []
    };
  }

  const input = String(text);
  const cfg = normalizeSettings(settings);
  const disabledSet = disabledKeys instanceof Set
    ? disabledKeys
    : new Set(Array.isArray(disabledKeys) ? disabledKeys : []);
  const exclusions = normalizeExclusions(cfg.exclusions);
  const prefixGroup = buildPrefixGroup(cfg.prefixes);

  const candidates = [];

  if (cfg.enabled.userPath) {
    candidates.push(
      ...collectRegexMatches(input, USER_PATH_REGEX, (original, start, end) => ({
        type: "userPath",
        label: RULE_LABELS.userPath,
        original,
        start,
        end,
        priority: RULE_PRIORITY.userPath
      }))
    );
  }

  if (cfg.enabled.ipv4) {
    candidates.push(
      ...collectRegexMatches(input, IPV4_REGEX, (original, start, end) => ({
        type: "ipv4",
        label: RULE_LABELS.ipv4,
        original,
        start,
        end,
        priority: RULE_PRIORITY.ipv4
      }))
    );
  }

  if (cfg.enabled.ipv6) {
    candidates.push(
      ...collectRegexMatches(input, IPV6_REGEX, (original, start, end) => ({
        type: "ipv6",
        label: RULE_LABELS.ipv6,
        original,
        start,
        end,
        priority: RULE_PRIORITY.ipv6
      }))
    );
  }

  if (cfg.enabled.mac) {
    candidates.push(
      ...collectRegexMatches(input, MAC_REGEX, (original, start, end) => ({
        type: "mac",
        label: RULE_LABELS.mac,
        original,
        start,
        end,
        priority: RULE_PRIORITY.mac
      }))
    );
  }

  const pushHostnameCandidate = (type, label, priority, original, start, end) => {
    if (cfg.enabled.fqdn) {
      const suffixMatch = FQDN_SUFFIX_REGEX.exec(input.slice(end));
      if (suffixMatch) {
        const fqdnEnd = end + suffixMatch[0].length;
        candidates.push({
          type: "fqdn",
          label: RULE_LABELS.fqdn,
          original: input.slice(start, fqdnEnd),
          start,
          end: fqdnEnd,
          priority: RULE_PRIORITY.fqdn
        });
        return;
      }
    }
    candidates.push({ type, label, original, start, end, priority });
  };

  const hostnameTemplates = [
    { key: "t1", pattern: "\\b(P)\\d{4}\\b" },
    { key: "t2", pattern: "\\b(P)\\d{4}ev\\d{2}\\b" },
    { key: "t3", pattern: "\\b(P)\\d?[a-z]+\\d{4}\\b" }
  ];

  for (const tpl of hostnameTemplates) {
    if (!cfg.enabled[tpl.key]) continue;
    const resolved = resolvePatternWithPrefixes(tpl.pattern, prefixGroup);
    if (resolved.skip) continue;
    const regex = new RegExp(resolved.source, "gi");
    for (const item of collectRegexMatches(input, regex, (original, start, end) => ({ original, start, end }))) {
      pushHostnameCandidate(
        tpl.key,
        RULE_LABELS[tpl.key],
        RULE_PRIORITY[tpl.key],
        item.original,
        item.start,
        item.end
      );
    }
  }

  for (const rule of cfg.customRules) {
    if (!rule || rule.enabled === false || typeof rule.pattern !== "string" || !rule.pattern.trim()) {
      continue;
    }
    const resolved = resolvePatternWithPrefixes(rule.pattern, prefixGroup);
    if (resolved.skip) continue;

    let regex;
    try {
      regex = new RegExp(resolved.source, "gi");
    } catch {
      continue;
    }

    const ruleType = rule.id || "custom";
    const ruleLabel = rule.name || rule.id || "사용자 규칙";

    for (const item of collectRegexMatches(input, regex, (original, start, end) => ({ original, start, end }))) {
      pushHostnameCandidate(
        ruleType,
        ruleLabel,
        RULE_PRIORITY.custom,
        item.original,
        item.start,
        item.end
      );
    }
  }

  for (const rawDomain of cfg.extraDomains) {
    const domain = String(rawDomain ?? "").trim().replace(/^\.+/, "");
    if (!domain) continue;
    const domainRegex = new RegExp(
      `\\b[a-z0-9-]+(?:\\.[a-z0-9-]+)*\\.${escapeRegExp(domain)}\\b`,
      "gi"
    );
    candidates.push(
      ...collectRegexMatches(input, domainRegex, (original, start, end) => ({
        type: "extraDomain",
        label: RULE_LABELS.extraDomain,
        original,
        start,
        end,
        priority: RULE_PRIORITY.extraDomain
      }))
    );
  }

  const filteredCandidates = candidates.filter(
    (c) => !isExcludedToken(c.original, exclusions)
  );

  filteredCandidates.sort((a, b) => {
    if (a.start !== b.start) return a.start - b.start;
    const lenDiff = (b.end - b.start) - (a.end - a.start);
    if (lenDiff !== 0) return lenDiff;
    return b.priority - a.priority;
  });

  const accepted = [];
  let cursor = 0;
  for (const item of filteredCandidates) {
    if (item.start >= cursor) {
      accepted.push(item);
      cursor = item.end;
    }
  }

  const detections = accepted.map((item) => {
    const key = `${item.type}:${item.start}:${item.original}`;
    return {
      key,
      type: item.type,
      label: item.label,
      original: item.original,
      start: item.start,
      end: item.end,
      enabled: !disabledSet.has(key)
    };
  });

  const segments = [];
  let pos = 0;
  for (const det of detections) {
    if (det.start > pos) {
      segments.push({
        text: input.slice(pos, det.start),
        isMask: false,
        key: null,
        type: null,
        label: null,
        original: null
      });
    }
    segments.push({
      text: det.enabled ? MASK_TOKEN : det.original,
      isMask: det.enabled,
      key: det.key,
      type: det.type,
      label: det.label,
      original: det.original
    });
    pos = det.end;
  }

  if (pos < input.length) {
    segments.push({
      text: input.slice(pos),
      isMask: false,
      key: null,
      type: null,
      label: null,
      original: null
    });
  }

  const maskedText = segments.map((s) => s.text).join("");
  return { maskedText, detections, segments };
}
