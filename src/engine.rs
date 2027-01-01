//! The compiled pattern: Rust regex normally, PCRE2 for -P and back-references.

use std::io::{self, Read};
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::OnceLock;

use grep_matcher::{LineMatchKind, LineTerminator, Match, Matcher, NoCaptures, NoError};
use grep_pcre2::RegexMatcherBuilder as PcreBuilder;
use grep_regex::{RegexMatcher, RegexMatcherBuilder};
use regex_automata::{hybrid::dfa, meta, util::syntax, Anchored, Input, MatchKind};

use crate::args::{Args, Syntax};
use crate::ere;

pub fn locale_is_unicode() -> bool {
    for key in ["LC_ALL", "LC_CTYPE", "LANG"] {
        if let Some(v) = std::env::var_os(key) {
            if !v.is_empty() {
                return v.to_string_lossy().to_ascii_lowercase().contains("utf");
            }
        }
    }
    false
}

/// One regex for all patterns. `Err(ere::BACKREF)` asks for the PCRE2 syntax.
fn pattern(a: &Args, unicode: bool, pcre: bool, warn: bool) -> Result<String, String> {
    let mode = ere::Mode { unicode, bre: a.syntax == Syntax::Basic, bytes: a.bytes, pcre, only: a.only, warn };
    let mut group = 0;
    let mut parts = Vec::new();
    for p in &a.patterns {
        let t = match a.syntax {
            Syntax::Fixed => {
                let mut t = String::new();
                p.chars().for_each(|c| ere::push_literal(&mut t, c, a.bytes));
                t
            }
            Syntax::Perl => p
                .chars()
                .map(|c| if a.bytes && !c.is_ascii() { format!("\\x{:02x}", c as u32) } else { c.to_string() })
                .collect(),
            _ => ere::translate(p, mode, &mut group)?,
        };
        parts.push(t);
    }
    // an empty pattern list (empty -f file) matches nothing
    if parts.is_empty() {
        return Ok(if pcre { "(?!)".into() } else { r"[^\s\S]".into() });
    }
    let mut all = if parts.len() == 1 {
        parts.pop().unwrap_or_default()
    } else {
        parts.iter().map(|p| format!("(?:{p})")).collect::<Vec<_>>().join("|")
    };
    if a.whole_line {
        all = format!("^(?:{all})$");
    } else if a.word && pcre {
        all = format!(r"(?<!\w)(?:{all})(?!\w)");
    } else if a.word {
        all = format!(r"\b{{start-half}}(?:{all})\b{{end-half}}");
    }
    Ok(all)
}

/// Compiling Unicode classes (`\w`, `[[:alpha:]]`) takes milliseconds. On pure
/// ASCII input the C-locale pattern matches the same, so the full one waits
/// until the input really has other bytes.
struct Lazy<T> {
    ascii: Option<T>,
    full: OnceLock<T>,
    pattern: String,
}

impl<T> Lazy<T> {
    fn get(&self, wide: bool, build: impl FnOnce(&str) -> Result<T, String>) -> &T {
        match &self.ascii {
            Some(t) if !wide => t,
            _ => self.full.get_or_init(|| {
                build(&self.pattern).unwrap_or_else(|e| {
                    eprintln!("grep: {e}");
                    std::process::exit(2)
                })
            }),
        }
    }
}

#[derive(Clone, Copy)]
struct Flags {
    ignore_case: bool,
    null_data: bool,
}

fn rust_matcher(pattern: &str, unicode: bool, f: Flags) -> Result<RegexMatcher, String> {
    let mut b = RegexMatcherBuilder::new();
    b.unicode(unicode)
        .case_insensitive(f.ignore_case)
        .octal(false)
        .size_limit(1 << 30)
        .dfa_size_limit(1 << 26);
    if f.null_data {
        // ^ and $ are the ends of a NUL record, and newline is an ordinary byte
        b.multi_line(false).dot_matches_new_line(true);
    } else {
        b.multi_line(true).line_terminator(Some(b'\n'));
    }
    b.build(pattern).map_err(|e| e.to_string())
}

struct SpanSet {
    first: meta::Regex,
    longest: Option<dfa::DFA>,
}

fn span_set(pattern: &str, unicode: bool, f: Flags) -> Result<SpanSet, String> {
    let syn = syntax::Config::new()
        .unicode(unicode)
        .utf8(false)
        .multi_line(!f.null_data)
        .dot_matches_new_line(f.null_data)
        .case_insensitive(f.ignore_case);
    let first = meta::Regex::builder()
        .syntax(syn)
        .configure(meta::Regex::config().utf8_empty(false))
        .build(pattern)
        .map_err(|e| e.to_string())?;
    // Patterns the DFA cannot handle fall back to the leftmost-first end.
    let longest = dfa::DFA::builder()
        .syntax(syn)
        .configure(dfa::DFA::config().match_kind(MatchKind::All).unicode_word_boundary(true))
        .build(pattern)
        .ok();
    Ok(SpanSet { first, longest })
}

/// Per thread scratch space for finding match positions.
#[derive(Default)]
pub struct Cache {
    dfa: [Option<dfa::Cache>; 2],
    /// match positions of the line being printed, kept to save allocations
    pub found: Vec<(usize, usize)>,
}

enum Kind {
    Rust {
        matcher: Lazy<RegexMatcher>,
        spans: Option<Lazy<SpanSet>>,
    },
    Pcre {
        utf: Option<grep_pcre2::RegexMatcher>,
        bytes: grep_pcre2::RegexMatcher,
    },
}

/// `ERROR`, `.*ERROR.*`, `^.*ERROR.*$`: the text every selected line contains.
fn needed_text(a: &Args, full: &str) -> Option<Vec<u8>> {
    if a.ignore_case || a.null_data {
        return None;
    }
    let mut p = full;
    if a.whole_line {
        p = p.strip_prefix("^(?:")?.strip_suffix(")$")?;
    } else if a.word {
        p = p.strip_prefix(r"\b{start-half}(?:")?.strip_suffix(r")\b{end-half}")?;
    }
    p = p.strip_prefix('^').unwrap_or(p);
    let head = p.strip_prefix(".*");
    p = head.unwrap_or(p);
    if !p.ends_with("\\.*") {
        p = p.strip_suffix(".*").unwrap_or(p);
    }
    let mut text = String::new();
    let mut chars = p.chars();
    while let Some(c) = chars.next() {
        match c {
            '\\' => match chars.next() {
                Some(n) if n.is_ascii_punctuation() && n != '<' && n != '>' && n != '`' && n != '\'' => text.push(n),
                _ => return None,
            },
            '.' | '*' | '+' | '?' | '(' | ')' | '|' | '[' | ']' | '{' | '}' | '^' | '$' => return None,
            _ => text.push(c),
        }
    }
    (!text.is_empty() && !text.contains('\n')).then(|| text.into_bytes())
}

pub struct Engine {
    /// lines without this text cannot match
    needle: Option<memchr::memmem::Finder<'static>>,
    /// the pattern is that text and nothing else
    exact: bool,
    /// PCRE2 compiles a Unicode class in microseconds; for a small non-ASCII input
    quick: OnceLock<Option<Box<Engine>>>,
    kind: Kind,
    unicode: bool,
    flags: Flags,
}

impl Engine {
    /// `positions`: match positions are needed (-o or color).
    pub fn build(a: &Args, positions: bool, warn: bool) -> Result<Engine, String> {
        // a pattern of raw bytes matches bytes, but the locale still judges the lines
        let unicode = !a.bytes && locale_is_unicode();
        let flags = Flags { ignore_case: a.ignore_case, null_data: a.null_data };
        if a.syntax == Syntax::Perl {
            if a.patterns.len() > 1 {
                return Err("the -P option only supports a single pattern".into());
            }
            return Self::pcre(a, unicode, flags, warn);
        }
        let full = match pattern(a, unicode, false, warn) {
            Err(e) if e == ere::BACKREF => return Self::pcre(a, unicode, flags, warn),
            other => other?,
        };
        let costly = unicode
            && a.patterns.iter().all(|p| p.is_ascii())
            && [r"\p", r"\P", r"\w", r"\W", r"\s", r"\S", r"\b", r"\B"].iter().any(|c| full.contains(c));
        let small = if costly { Some(pattern(a, false, false, false)?) } else { None };
        let matcher = Lazy {
            ascii: small.as_deref().map(|p| rust_matcher(p, false, flags)).transpose()?,
            full: OnceLock::new(),
            pattern: full.clone(),
        };
        if matcher.ascii.is_none() {
            let _ = matcher.full.set(rust_matcher(&full, unicode, flags)?);
        }
        let spans = if positions {
            let s = Lazy {
                ascii: small.as_deref().map(|p| span_set(p, false, flags)).transpose()?,
                full: OnceLock::new(),
                pattern: full.clone(),
            };
            if s.ascii.is_none() {
                let _ = s.full.set(span_set(&full, unicode, flags)?);
            }
            Some(s)
        } else {
            None
        };
        let needle = needed_text(a, &full);
        let exact = !a.whole_line && !a.word && needle.as_deref().is_some_and(|t| full.as_bytes() == t);
        let needle = needle.map(|t| memchr::memmem::Finder::new(&t).into_owned());
        Ok(Engine { needle, exact, quick: OnceLock::new(), kind: Kind::Rust { matcher, spans }, unicode, flags })
    }

    fn pcre(a: &Args, unicode: bool, flags: Flags, warn: bool) -> Result<Engine, String> {
        let pattern = pattern(a, unicode, true, warn)?;
        let build = |utf: bool| {
            PcreBuilder::new()
                .caseless(flags.ignore_case)
                .utf(utf)
                .ucp(utf)
                .dotall(flags.null_data)
                .jit_if_available(true)
                .build(&pattern)
                .map_err(|e| {
                    let text = e.to_string();
                    match text.split_once(" at offset ").and_then(|(_, t)| t.split_once(": ")) {
                        Some((_, msg)) => msg.to_string(),
                        None => text,
                    }
                })
        };
        let utf = if unicode { Some(build(true)?) } else { None };
        Ok(Engine { needle: None, exact: false, quick: OnceLock::new(), kind: Kind::Pcre { utf, bytes: build(false)? }, unicode, flags })
    }

    /// The matcher that starts fastest on non-ASCII input. It finds lines, not
    /// leftmost-longest positions, so -o and color keep the main one.
    pub fn quick(&self, a: &Args) -> &Engine {
        let quick = self.quick.get_or_init(|| {
            if matches!(&self.kind, Kind::Rust { spans: None, .. }) {
                Self::pcre(a, self.unicode, self.flags, false).ok().map(Box::new)
            } else {
                None
            }
        });
        quick.as_deref().unwrap_or(self)
    }

    /// The text every matching line contains, when there is one.
    pub fn needle(&self) -> Option<&memchr::memmem::Finder<'static>> {
        self.needle.as_ref()
    }

    pub fn line_at_once(&self) -> bool {
        matches!(&self.kind, Kind::Rust { .. }) && !self.flags.null_data
    }

    /// True when input with non-ASCII bytes needs the other matcher.
    pub fn watches_ascii(&self) -> bool {
        matches!(&self.kind, Kind::Rust { matcher, .. } if matcher.ascii.is_some())
    }

    /// Calls `f` with every match inside one line, leftmost-longest like grep.
    pub fn each(&self, line: &[u8], cache: &mut Cache, mut f: impl FnMut(usize, usize)) {
        match &self.kind {
            Kind::Rust { spans: Some(spans), .. } => {
                let wide = spans.ascii.is_some() && !line.is_ascii();
                let set = spans.get(wide, |p| span_set(p, self.unicode, self.flags));
                let slot = usize::from(wide);
                let mut at = 0;
                while at <= line.len() {
                    let Some(m) = set.first.find(Input::new(line).range(at..)) else { break };
                    let (start, mut end) = (m.start(), m.end());
                    if let Some(d) = &set.longest {
                        let cache = cache.dfa[slot].get_or_insert_with(|| d.create_cache());
                        let input = Input::new(line).range(start..).anchored(Anchored::Yes);
                        if let Ok(Some(h)) = d.try_search_fwd(cache, &input) {
                            end = end.max(h.offset());
                        }
                    }
                    if end > start {
                        f(start, end);
                        at = end;
                    } else {
                        at = start + 1;
                    }
                }
            }
            Kind::Rust { spans: None, .. } => {}
            Kind::Pcre { .. } => {
                let view = View { engine: self, wide: &AtomicBool::new(false) };
                let mut at = 0;
                while at <= line.len() {
                    let Ok(Some(m)) = view.find_at(line, at) else { break };
                    if m.end() > m.start() {
                        f(m.start(), m.end());
                        at = m.end();
                    } else {
                        at = m.start() + 1;
                    }
                }
            }
        }
    }

    fn with_pcre<T>(
        &self,
        haystack: &[u8],
        utf: &Option<grep_pcre2::RegexMatcher>,
        bytes: &grep_pcre2::RegexMatcher,
        f: impl FnOnce(&grep_pcre2::RegexMatcher) -> Result<T, grep_pcre2::Error>,
    ) -> T {
        let m = match utf {
            Some(utf) if std::str::from_utf8(haystack).is_ok() => utf,
            _ => bytes,
        };
        f(m).unwrap_or_else(|e| {
            eprintln!("grep: {e}");
            std::process::exit(2)
        })
    }
}

/// The engine as one thread sees it: `wide` says the current input is not ASCII.
#[derive(Clone, Copy)]
pub struct View<'a> {
    pub engine: &'a Engine,
    pub wide: &'a AtomicBool,
}

impl View<'_> {
    fn rust<'m>(&self, matcher: &'m Lazy<RegexMatcher>) -> &'m RegexMatcher {
        let wide = self.wide.load(Ordering::Relaxed);
        matcher.get(wide, |p| rust_matcher(p, self.engine.unicode, self.engine.flags))
    }
}

impl View<'_> {
    /// The next line at or after `at` that has the needed text and matches:
    /// returns a position inside it.
    fn by_needle(&self, needle: &memchr::memmem::Finder, matcher: &RegexMatcher, haystack: &[u8], mut at: usize) -> Option<usize> {
        while let Some(i) = haystack.get(at..).and_then(|h| needle.find(h)) {
            let found = at + i;
            let start = memchr::memrchr(b'\n', &haystack[..found]).map_or(0, |p| p + 1);
            let end = memchr::memchr(b'\n', &haystack[found..]).map_or(haystack.len(), |p| found + p);
            if self.engine.exact || matches!(matcher.is_match(&haystack[start..end]), Ok(true)) {
                return Some(found);
            }
            at = end + 1;
        }
        None
    }
}

impl Matcher for View<'_> {
    type Captures = NoCaptures;
    type Error = NoError;

    fn find_at(&self, haystack: &[u8], at: usize) -> Result<Option<Match>, NoError> {
        match &self.engine.kind {
            Kind::Rust { matcher, .. } => self.rust(matcher).find_at(haystack, at),
            Kind::Pcre { utf, bytes } => {
                Ok(self.engine.with_pcre(haystack, utf, bytes, |m| m.find_at(haystack, at)))
            }
        }
    }

    fn new_captures(&self) -> Result<NoCaptures, NoError> {
        Ok(NoCaptures::new())
    }

    fn shortest_match_at(&self, haystack: &[u8], at: usize) -> Result<Option<usize>, NoError> {
        match &self.engine.kind {
            Kind::Rust { matcher, .. } if self.engine.needle.is_some() => {
                let needle = self.engine.needle.as_ref().map(|n| self.by_needle(n, self.rust(matcher), haystack, at));
                Ok(needle.flatten())
            }
            Kind::Rust { matcher, .. } => self.rust(matcher).shortest_match_at(haystack, at),
            Kind::Pcre { utf, bytes } => {
                Ok(self.engine.with_pcre(haystack, utf, bytes, |m| m.shortest_match_at(haystack, at)))
            }
        }
    }

    fn find_candidate_line(&self, haystack: &[u8]) -> Result<Option<LineMatchKind>, NoError> {
        match &self.engine.kind {
            Kind::Rust { .. } if self.engine.needle.is_some() => Ok(self.shortest_match(haystack)?.map(LineMatchKind::Confirmed)),
            Kind::Rust { matcher, .. } => self.rust(matcher).find_candidate_line(haystack),
            Kind::Pcre { .. } => Ok(self.shortest_match(haystack)?.map(LineMatchKind::Confirmed)),
        }
    }

    fn line_terminator(&self) -> Option<LineTerminator> {
        match &self.engine.kind {
            Kind::Rust { matcher, .. } => self.rust(matcher).line_terminator(),
            Kind::Pcre { .. } => None,
        }
    }
}

/// Raises `wide` before bytes outside ASCII reach the searcher.
pub struct Watch<'a, R> {
    pub inner: R,
    pub wide: &'a AtomicBool,
}

impl<R: Read> Read for Watch<'_, R> {
    fn read(&mut self, buf: &mut [u8]) -> io::Result<usize> {
        let n = self.inner.read(buf)?;
        if !buf[..n].is_ascii() {
            self.wide.store(true, Ordering::Relaxed);
        }
        Ok(n)
    }
}
