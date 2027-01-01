//! Walk the operands and search every file, several at a time.

use std::ffi::{OsStr, OsString};
use std::fs::File;
use std::io::{self, IsTerminal, Write};
use std::os::unix::ffi::OsStrExt;
use std::os::unix::fs::MetadataExt;
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicBool, AtomicUsize, Ordering};
use std::sync::{Condvar, Mutex, MutexGuard, OnceLock};

use globset::{GlobBuilder, GlobMatcher};
use grep_regex::{RegexMatcher, RegexMatcherBuilder};
use grep_searcher::{
    BinaryDetection, Searcher, SearcherBuilder, Sink, SinkContext, SinkFinish, SinkMatch,
};
use ignore::{WalkBuilder, WalkState};
use regex_automata::{hybrid::dfa::DFA, meta, util::syntax, Anchored, Input, MatchKind};

use crate::args::{Args, Binary, Color, Name, Syntax};
use crate::{ere, fallback};

const NFS_MAGIC: i64 = 0x6969;
const NFS_THREADS: usize = 8;
const SPILL: usize = 1 << 20;

/// Finds match positions inside one line, leftmost-longest like grep.
/// Built only when match positions are printed; compiling it costs startup time.
struct Spans {
    first: meta::Regex,
    longest: Option<DFA>,
}

impl Spans {
    fn each(&self, line: &[u8], cache: &mut Option<regex_automata::hybrid::dfa::Cache>, mut f: impl FnMut(usize, usize)) {
        let mut at = 0;
        while at <= line.len() {
            let Some(m) = self.first.find(Input::new(line).range(at..)) else { break };
            let (start, mut end) = (m.start(), m.end());
            if let Some(dfa) = &self.longest {
                let cache = cache.get_or_insert_with(|| dfa.create_cache());
                let input = Input::new(line).range(start..).anchored(Anchored::Yes);
                if let Ok(Some(h)) = dfa.try_search_fwd(cache, &input) {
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
}

struct Ctx {
    args: Args,
    matcher: RegexMatcher,
    spans: Option<Spans>,
    include: Vec<GlobMatcher>,
    exclude: Vec<GlobMatcher>,
    exclude_dir: Vec<GlobMatcher>,
    color: bool,
    names: bool,
    stdout_id: Option<(u64, u64)>,
    /// true once any output block was written (for "--" between context groups)
    out: Mutex<bool>,
    order: Order,
    /// grep 3.5+ reports binary matches on stderr
    binary_on_stderr: OnceLock<bool>,
    matched: AtomicBool,
    errored: AtomicBool,
}

impl Ctx {
    fn error(&self, path: &[u8], msg: &str) {
        self.errored.store(true, Ordering::Relaxed);
        if !self.args.no_messages {
            let mut err = io::stderr().lock();
            let _ = err.write_all(b"rgrep: ");
            let _ = err.write_all(path);
            let _ = writeln!(err, ": {msg}");
        }
    }

    fn io_error(&self, path: &[u8], e: &io::Error) {
        let text = e.to_string();
        // the static (musl) build words a few errors differently from grep on RHEL
        let text = match e.raw_os_error() {
            Some(libc::EIO) => "Input/output error",
            Some(libc::ETIMEDOUT) => "Connection timed out",
            _ => text.split(" (os error").next().unwrap_or(&text),
        };
        self.error(path, text);
    }

    fn name_allowed(&self, path: &Path) -> bool {
        let name = path.file_name().unwrap_or(path.as_os_str());
        !self.exclude.iter().any(|g| g.is_match(name))
            && (self.include.is_empty() || self.include.iter().any(|g| g.is_match(name)))
    }
}

/// Keeps the output of operand files in command line order. A worker hands over
/// its finished output and goes on; whoever completes the next file writes all
/// that became ready. Only very large outputs (and a large backlog) make one wait.
#[derive(Default)]
struct Order {
    state: Mutex<Pending>,
    changed: Condvar,
}

#[derive(Default)]
struct Pending {
    next: usize,
    ready: std::collections::BTreeMap<usize, Vec<u8>>,
    bytes: usize,
    waiting: usize,
}

/// Finished but not yet printable output that may pile up behind a slow file.
const BACKLOG: usize = 64 << 20;

impl Order {
    fn lock(&self) -> MutexGuard<'_, Pending> {
        self.state.lock().unwrap_or_else(|p| p.into_inner())
    }

    fn sleep<'a>(&self, mut s: MutexGuard<'a, Pending>) -> MutexGuard<'a, Pending> {
        s.waiting += 1;
        let mut s = self.changed.wait(s).unwrap_or_else(|p| p.into_inner());
        s.waiting -= 1;
        s
    }

    /// Blocks until `ticket` is the file being printed.
    fn wait(&self, ticket: usize) {
        let mut s = self.lock();
        while s.next < ticket {
            s = self.sleep(s);
        }
    }

    /// File `ticket` is done; `rest` is its output that is not written yet.
    fn finish(&self, ctx: &Ctx, ticket: usize, rest: Vec<u8>) {
        let mut s = self.lock();
        while s.bytes > BACKLOG && s.next < ticket {
            s = self.sleep(s);
        }
        s.bytes += rest.len();
        s.ready.insert(ticket, rest);
        let mut moved = false;
        while let Some(buf) = {
            let next = s.next;
            s.ready.remove(&next)
        } {
            s.next += 1;
            s.bytes -= buf.len();
            moved = true;
            if !buf.is_empty() {
                let mut printed = ctx.out.lock().unwrap_or_else(|p| p.into_inner());
                write_block(ctx, &mut printed, true, &buf);
            }
        }
        if moved && s.waiting > 0 {
            self.changed.notify_all();
        }
    }
}

/// Writes output of one file; `first` marks the start of that file's output.
fn write_block(ctx: &Ctx, printed: &mut bool, first: bool, buf: &[u8]) {
    let mut w = io::stdout().lock();
    let a = &ctx.args;
    let lines = !(a.count || a.files_with || a.files_without);
    let mut res = Ok(());
    if first && *printed && a.context && lines && !a.only {
        res = w.write_all(if ctx.color { b"\x1b[36m\x1b[K--\x1b[m\x1b[K\n" } else { b"--\n" });
    }
    res = res.and_then(|_| w.write_all(buf)).and_then(|_| w.flush());
    if res.is_err() {
        exit_quietly();
    }
    *printed = true;
}

/// Output of one file, written as one block; very large output keeps the lock.
struct Out<'a> {
    ctx: &'a Ctx,
    buf: Vec<u8>,
    held: Option<MutexGuard<'a, bool>>,
    ticket: Option<usize>,
    /// flush once this much is buffered
    spill: usize,
}

impl<'a> Out<'a> {
    fn new(ctx: &'a Ctx) -> Self {
        Out { ctx, buf: Vec::new(), held: None, ticket: None, spill: SPILL }
    }

    fn flush(&mut self) {
        if self.buf.is_empty() {
            return;
        }
        let ctx = self.ctx;
        if let Some(t) = self.ticket {
            ctx.order.wait(t);
        }
        let first = self.held.is_none();
        let held = self.held.get_or_insert_with(|| ctx.out.lock().unwrap_or_else(|p| p.into_inner()));
        write_block(ctx, held, first, &self.buf);
        self.buf.clear();
    }

    fn colored(&mut self, code: &str, text: &[u8]) {
        if self.ctx.color {
            let _ = write!(self.buf, "\x1b[{code}m\x1b[K");
            self.buf.extend_from_slice(text);
            self.buf.extend_from_slice(b"\x1b[m\x1b[K");
        } else {
            self.buf.extend_from_slice(text);
        }
    }

    fn prefix(&mut self, name: &[u8], line: Option<u64>, byte: u64, sep: u8) {
        if self.ctx.names {
            self.colored("35", name);
            self.colored("36", &[sep]);
        }
        if let (true, Some(n)) = (self.ctx.args.line_number, line) {
            self.colored("32", n.to_string().as_bytes());
            self.colored("36", &[sep]);
        }
        if self.ctx.args.byte_offset {
            self.colored("32", byte.to_string().as_bytes());
            self.colored("36", &[sep]);
        }
    }
}

fn exit_quietly() -> ! {
    std::process::exit(2)
}

struct FileSink<'a, 'b> {
    ctx: &'a Ctx,
    name: &'b [u8],
    out: Out<'a>,
    count: u64,
    binary: bool,
    cache: &'b mut Option<regex_automata::hybrid::dfa::Cache>,
}

impl FileSink<'_, '_> {
    fn line(&mut self, mut line: &[u8], number: Option<u64>, byte: u64, sep: u8) {
        let newline = line.last() == Some(&b'\n');
        if newline {
            line = &line[..line.len() - 1];
        }
        let a = &self.ctx.args;
        // matches are highlighted on selected lines, and on context lines under -v
        let highlight = (sep == b':') != a.invert;
        if a.only {
            if a.invert || sep != b':' {
                return;
            }
            let mut found = Vec::new();
            if let Some(spans) = &self.ctx.spans {
                spans.each(line, self.cache, |s, e| found.push((s, e)));
            }
            for (s, e) in found {
                self.out.prefix(self.name, number, byte + s as u64, sep);
                self.out.colored("01;31", &line[s..e]);
                self.out.buf.push(b'\n');
            }
        } else {
            self.out.prefix(self.name, number, byte, sep);
            if self.ctx.color && highlight {
                let mut found = Vec::new();
                if let Some(spans) = &self.ctx.spans {
                    spans.each(line, self.cache, |s, e| found.push((s, e)));
                }
                let mut last = 0;
                for (s, e) in found {
                    self.out.buf.extend_from_slice(&line[last..s]);
                    self.out.colored("01;31", &line[s..e]);
                    last = e;
                }
                self.out.buf.extend_from_slice(&line[last..]);
            } else {
                self.out.buf.extend_from_slice(line);
            }
            self.out.buf.push(b'\n');
        }
        if self.out.buf.len() >= self.out.spill {
            self.out.flush();
        }
    }

    /// Lines that only need to be counted or reported once.
    fn quiet_mode(&self) -> bool {
        let a = &self.ctx.args;
        a.quiet || a.files_with || a.files_without || a.count
    }

    fn binary_message(&mut self) {
        if *self.ctx.binary_on_stderr.get_or_init(fallback::real_grep_uses_stderr) {
            self.out.flush();
            let who = match self.ctx.args.name {
                Name::Rgrep => "rgrep",
                _ => "grep",
            };
            let mut err = io::stderr().lock();
            let _ = write!(err, "{who}: ");
            let _ = err.write_all(self.name);
            let _ = writeln!(err, ": binary file matches");
            return;
        }
        self.out.buf.extend_from_slice(b"Binary file ");
        self.out.buf.extend_from_slice(self.name);
        self.out.buf.extend_from_slice(b" matches\n");
    }
}

impl Sink for FileSink<'_, '_> {
    type Error = io::Error;

    fn matched(&mut self, _: &Searcher, m: &SinkMatch<'_>) -> Result<bool, io::Error> {
        let mut number = m.line_number();
        let mut byte = m.absolute_byte_offset();
        for line in m.lines() {
            if self.ctx.args.max_count.is_some_and(|max| self.count >= max) {
                return Ok(false);
            }
            self.count += 1;
            let a = &self.ctx.args;
            if a.quiet {
                self.ctx.matched.store(true, Ordering::Relaxed);
                return Ok(false);
            }
            if a.files_with || a.files_without {
                return Ok(false);
            }
            if !a.count {
                if self.binary {
                    self.binary_message();
                    return Ok(false);
                }
                self.line(line, number, byte, b':');
            }
            number = number.map(|n| n + 1);
            byte += line.len() as u64;
        }
        Ok(true)
    }

    fn context(&mut self, _: &Searcher, c: &SinkContext<'_>) -> Result<bool, io::Error> {
        if !self.quiet_mode() && !self.binary {
            self.line(c.bytes(), c.line_number(), c.absolute_byte_offset(), b'-');
        }
        Ok(true)
    }

    fn context_break(&mut self, _: &Searcher) -> Result<bool, io::Error> {
        if !self.quiet_mode() && !self.binary && !self.ctx.args.only {
            self.out.colored("36", b"--");
            self.out.buf.push(b'\n');
        }
        Ok(true)
    }

    fn binary_data(&mut self, _: &Searcher, _: u64) -> Result<bool, io::Error> {
        self.binary = self.ctx.args.binary == Binary::Report;
        Ok(true)
    }

    fn finish(&mut self, _: &Searcher, f: &SinkFinish) -> Result<(), io::Error> {
        // -I: a binary file has no match at all, even if text came first
        if self.ctx.args.binary == Binary::Skip && f.binary_byte_offset().is_some() {
            self.count = 0;
            self.out.buf.clear();
        }
        Ok(())
    }
}

/// Per-thread state.
struct Worker {
    searcher: Searcher,
    cache: Option<regex_automata::hybrid::dfa::Cache>,
}

impl Worker {
    fn new(a: &Args) -> Self {
        let binary = match a.binary {
            Binary::Report => BinaryDetection::convert(b'\x00'),
            Binary::Skip => BinaryDetection::quit(b'\x00'),
            Binary::Text => BinaryDetection::none(),
        };
        let searcher = SearcherBuilder::new()
            .line_number(a.line_number)
            .invert_match(a.invert)
            .before_context(if a.only { 0 } else { a.before })
            .after_context(if a.only { 0 } else { a.after })
            .binary_detection(binary)
            .bom_sniffing(false)
            .build();
        Worker { searcher, cache: None }
    }

    fn search(&mut self, ctx: &Ctx, name: &[u8], source: Source, ticket: Option<usize>) -> Vec<u8> {
        let a = &ctx.args;
        let mut sink = FileSink {
            ctx, name, out: Out::new(ctx), count: 0, binary: false, cache: &mut self.cache,
        };
        sink.out.ticket = ticket;
        // `tail -f log | grep x` must show lines as they come
        let stream = match &source {
            Source::Stdin => true,
            Source::File(f) => f.metadata().is_ok_and(|m| !m.is_file()),
        };
        if a.line_buffered || io::stdout().is_terminal() {
            sink.out.spill = 1;
        } else if stream {
            sink.out.spill = 4096;
        }
        let res = if a.max_count == Some(0) {
            Ok(())
        } else {
            match source {
                Source::File(f) => self.searcher.search_file(&ctx.matcher, &f, &mut sink),
                Source::Stdin => self.searcher.search_reader(&ctx.matcher, io::stdin().lock(), &mut sink),
            }
        };
        let found = sink.count > 0;
        // -I: a file that turns out to be binary counts as having no match
        // like grep, a read error still gets its -c count and -L listing
        if let Err(e) = res {
            sink.out.flush();
            ctx.io_error(name, &e);
        }
        if a.quiet {
            return Vec::new();
        }
        if a.files_with || a.files_without {
            if found == a.files_with {
                sink.out.colored("35", name);
                sink.out.buf.push(b'\n');
            }
        } else if a.count {
            if ctx.names {
                sink.out.colored("35", name);
                sink.out.colored("36", b":");
            }
            let _ = writeln!(sink.out.buf, "{}", sink.count);
        }
        if found {
            ctx.matched.store(true, Ordering::Relaxed);
        }
        // a file in a command line list that has not written yet is printed in turn
        if sink.out.ticket.is_some() && sink.out.held.is_none() {
            return std::mem::take(&mut sink.out.buf);
        }
        sink.out.flush();
        Vec::new()
    }

    /// Opens and searches one file. `listed` is true for command line operands.
    fn path(&mut self, ctx: &Ctx, path: &Path, display: &[u8], listed: bool, ticket: Option<usize>) -> Vec<u8> {
        let file = match File::open(path) {
            Ok(f) => f,
            Err(e) => {
                ctx.io_error(display, &e);
                return Vec::new();
            }
        };
        match file.metadata() {
            Ok(m) => {
                if m.is_dir() {
                    ctx.error(display, "Is a directory");
                    return Vec::new();
                }
                if !listed && !m.is_file() {
                    return Vec::new();
                }
                if ctx.stdout_id == Some((m.dev(), m.ino())) && !ctx.args.quiet && !ctx.args.count {
                    ctx.error(display, "input file is also the output");
                    return Vec::new();
                }
            }
            Err(e) => {
                ctx.io_error(display, &e);
                return Vec::new();
            }
        }
        self.search(ctx, display, Source::File(file), ticket)
    }
}

enum Source {
    File(File),
    Stdin,
}

fn locale_is_unicode() -> bool {
    for key in ["LC_ALL", "LC_CTYPE", "LANG"] {
        if let Some(v) = std::env::var_os(key) {
            if !v.is_empty() {
                return v.to_string_lossy().to_ascii_lowercase().contains("utf");
            }
        }
    }
    false
}

/// One regex for all patterns, in Rust syntax.
fn build_pattern(a: &Args, unicode: bool) -> Result<String, String> {
    let mut parts = Vec::new();
    for p in &a.patterns {
        let t = if a.syntax == Syntax::Fixed {
            let mut t = String::new();
            p.chars().for_each(|c| ere::push_literal(&mut t, c));
            t
        } else {
            ere::translate(p, unicode, a.syntax == Syntax::Basic)?
        };
        parts.push(t);
    }
    // an empty pattern list (empty -f file) matches nothing
    if parts.is_empty() {
        return Ok(r"[^\s\S]".into());
    }
    let mut all = if parts.len() == 1 {
        parts.pop().unwrap()
    } else {
        parts.iter().map(|p| format!("(?:{p})")).collect::<Vec<_>>().join("|")
    };
    if a.whole_line {
        all = format!("^(?:{all})$");
    } else if a.word {
        all = format!(r"\b{{start-half}}(?:{all})\b{{end-half}}");
    }
    Ok(all)
}

fn build_matchers(a: &Args, color: bool) -> Result<(RegexMatcher, Option<Spans>), String> {
    let unicode = locale_is_unicode();
    let pattern = build_pattern(a, unicode)?;
    let matcher = RegexMatcherBuilder::new()
        .multi_line(true)
        .unicode(unicode)
        .case_insensitive(a.ignore_case)
        .octal(false)
        .size_limit(1 << 30)
        .dfa_size_limit(1 << 26)
        .line_terminator(Some(b'\n'))
        .build(&pattern)
        .map_err(|e| e.to_string())?;

    if !(a.only || color) {
        return Ok((matcher, None));
    }
    let syn = syntax::Config::new()
        .unicode(unicode)
        .utf8(false)
        .multi_line(true)
        .case_insensitive(a.ignore_case);
    let first = meta::Regex::builder()
        .syntax(syn)
        .configure(meta::Regex::config().utf8_empty(false))
        .build(&pattern)
        .map_err(|e| e.to_string())?;
    // Patterns the DFA cannot handle fall back to the leftmost-first end.
    let longest = DFA::builder()
        .syntax(syn)
        .configure(DFA::config().match_kind(MatchKind::All).unicode_word_boundary(true))
        .build(&pattern)
        .ok();
    Ok((matcher, Some(Spans { first, longest })))
}

fn globs(list: &[String]) -> Result<Vec<GlobMatcher>, String> {
    list.iter()
        .map(|g| {
            GlobBuilder::new(g)
                .backslash_escape(true)
                .build()
                .map(|g| g.compile_matcher())
                .map_err(|e| e.to_string())
        })
        .collect()
}

fn on_nfs(path: &OsStr) -> bool {
    // "dir/." makes autofs mount the directory before it is asked about
    let mut p = path.as_bytes().to_vec();
    if Path::new(path).is_dir() {
        p.extend_from_slice(b"/.");
    }
    let Ok(c) = std::ffi::CString::new(p) else { return false };
    let mut st: libc::statfs = unsafe { std::mem::zeroed() };
    unsafe { libc::statfs(c.as_ptr(), &mut st) == 0 && st.f_type as i64 == NFS_MAGIC }
}

/// How many files to read at once.
fn threads(a: &Args, paths: &[OsString]) -> usize {
    if a.sort {
        return 1;
    }
    if a.threads > 0 {
        return a.threads.min(256);
    }
    if paths.iter().any(|p| on_nfs(p)) {
        return NFS_THREADS;
    }
    std::thread::available_parallelism().map_or(1, |n| n.get()).min(64)
}

/// grep shows "dir/name", and plain "name" for `-r` without operands.
fn display_of(path: &Path, implicit: bool) -> &[u8] {
    let b = path.as_os_str().as_bytes();
    if implicit {
        b.strip_prefix(b"./").unwrap_or(b)
    } else {
        b
    }
}

const PSEUDO: [&str; 3] = ["/proc", "/sys", "/dev"];

fn walk(ctx: &Ctx, root: &Path, implicit: bool, threads: usize) {
    let a = &ctx.args;
    let exclude_dir = ctx.exclude_dir.clone();
    // pseudo file systems are skipped only when met below another folder
    let root_abs: PathBuf = std::fs::canonicalize(root).unwrap_or_else(|_| root.to_path_buf());
    let pseudo: Vec<PathBuf> = PSEUDO
        .iter()
        .filter(|p| a.name == Name::Rgrep && !root_abs.starts_with(p))
        .filter_map(|p| {
            let below = Path::new(p).strip_prefix(&root_abs).ok()?;
            Some(root.join(below))
        })
        .collect();

    let mut b = WalkBuilder::new(root);
    b.standard_filters(false).follow_links(a.follow).threads(threads);
    b.filter_entry(move |e| {
        if e.depth() == 0 || !e.file_type().is_some_and(|t| t.is_dir()) {
            return true;
        }
        !exclude_dir.iter().any(|g| g.is_match(e.file_name())) && !pseudo.iter().any(|p| p == e.path())
    });
    if a.sort {
        b.sort_by_file_name(|x, y| x.cmp(y));
    }

    let stop = || a.quiet && ctx.matched.load(Ordering::Relaxed);
    let visit = |worker: &mut Worker, item: Result<ignore::DirEntry, ignore::Error>| {
        match item {
            Ok(e) => {
                if e.file_type().is_some_and(|t| t.is_file()) && ctx.name_allowed(e.path()) {
                    worker.path(ctx, e.path(), display_of(e.path(), implicit), false, None);
                }
            }
            Err(err) => walk_error(ctx, root, implicit, &err),
        }
    };

    if threads == 1 {
        // serial walk: keeps readdir (or --sort) order, like grep
        let mut worker = Worker::new(a);
        for item in b.build() {
            if stop() {
                break;
            }
            visit(&mut worker, item);
        }
        return;
    }
    b.build_parallel().run(|| {
        let mut worker = Worker::new(a);
        Box::new(move |item| {
            if stop() {
                return WalkState::Quit;
            }
            visit(&mut worker, item);
            WalkState::Continue
        })
    });
}

fn walk_error(ctx: &Ctx, root: &Path, implicit: bool, err: &ignore::Error) {
    match err {
        ignore::Error::WithPath { path, err } => {
            let name = display_of(path, implicit);
            match err.io_error() {
                Some(e) => ctx.io_error(name, e),
                None => ctx.error(name, &err.to_string()),
            }
        }
        ignore::Error::WithDepth { err, .. } => walk_error(ctx, root, implicit, err),
        ignore::Error::Loop { child, .. } => {
            ctx.error(display_of(child, implicit), "warning: recursive directory loop")
        }
        other => ctx.error(root.as_os_str().as_bytes(), &other.to_string()),
    }
}

/// An `Err` means nothing was read or printed yet, so the real grep can take over.
pub fn run(mut args: Args) -> Result<i32, String> {
    let color = match args.color {
        Color::Always => true,
        Color::Never => false,
        Color::Auto => io::stdout().is_terminal() && std::env::var_os("TERM").is_some_and(|t| t != "dumb"),
    };
    let (matcher, spans) = build_matchers(&args, color)?;

    let mut paths = std::mem::take(&mut args.paths);
    let implicit = paths.is_empty() && args.recursive;
    if paths.is_empty() {
        paths.push(OsString::from(if args.recursive { "." } else { "-" }));
    }
    let many = paths.len() > 1
        || (args.recursive && paths.iter().any(|p| Path::new(p).is_dir()));
    let names = args.with_name.unwrap_or(many);

    let stdout_id = {
        let mut st: libc::stat = unsafe { std::mem::zeroed() };
        (unsafe { libc::fstat(1, &mut st) } == 0 && st.st_mode & libc::S_IFMT == libc::S_IFREG)
            .then(|| (st.st_dev as u64, st.st_ino as u64))
    };
    let ctx = Ctx {
        include: globs(&args.include)?,
        exclude: globs(&args.exclude)?,
        exclude_dir: globs(&args.exclude_dir)?,
        args,
        matcher,
        spans,
        color,
        names,
        stdout_id,
        out: Mutex::new(false),
        order: Order::default(),
        binary_on_stderr: OnceLock::new(),
        matched: AtomicBool::new(false),
        errored: AtomicBool::new(false),
    };
    let n = threads(&ctx.args, &paths);
    let stop = || ctx.args.quiet && ctx.matched.load(Ordering::Relaxed);
    // Several plain files (`grep x *.log`) are read in parallel, printed in order.
    let next = AtomicUsize::new(0);
    let plain = |p: &OsString| p != "-" && !Path::new(p).is_dir();
    let mut start = 0;
    while start < paths.len() && !stop() {
        let end = start + paths[start..].iter().take_while(|p| plain(p)).count();
        if end - start > 1 && n > 1 {
            let (ctx, paths, next) = (&ctx, &paths, &next);
            next.store(start, Ordering::Relaxed);
            let base = ctx.order.lock().next;
            std::thread::scope(|scope| {
                for _ in 0..n.min(end - start) {
                    scope.spawn(move || {
                        let mut worker = Worker::new(&ctx.args);
                        loop {
                            let i = next.fetch_add(1, Ordering::Relaxed);
                            if i >= end {
                                break;
                            }
                            let (path, ticket) = (Path::new(&paths[i]), base + i - start);
                            let mut rest = Vec::new();
                            if !(ctx.args.quiet && ctx.matched.load(Ordering::Relaxed)) && ctx.name_allowed(path) {
                                rest = worker.path(ctx, path, paths[i].as_bytes(), true, Some(ticket));
                            }
                            ctx.order.finish(ctx, ticket, rest);
                        }
                    });
                }
            });
            start = end;
            continue;
        }
        let p = &paths[start];
        start += 1;
        let mut worker = Worker::new(&ctx.args);
        if p == "-" && !implicit {
            let label = ctx.args.label.clone();
            worker.search(&ctx, label.as_bytes(), Source::Stdin, None);
            continue;
        }
        let path = Path::new(p);
        if ctx.args.recursive && path.is_dir() {
            let name = path.file_name().unwrap_or(path.as_os_str());
            if !ctx.exclude_dir.iter().any(|g| g.is_match(name)) {
                walk(&ctx, path, implicit, n);
            }
        } else if path.is_dir() {
            ctx.error(p.as_bytes(), "Is a directory");
        } else if ctx.name_allowed(path) {
            worker.path(&ctx, path, p.as_bytes(), true, None);
        }
    }

    let matched = ctx.matched.load(Ordering::Relaxed);
    Ok(if ctx.errored.load(Ordering::Relaxed) && !(ctx.args.quiet && matched) {
        2
    } else if matched {
        0
    } else {
        1
    })
}
