//! Walk the operands and search every file, several at a time.

use std::ffi::{OsStr, OsString};
use std::fs::File;
use std::io::{self, IsTerminal, Read, Write};
use std::os::unix::ffi::OsStrExt;
use std::os::unix::fs::{DirEntryExt, MetadataExt};
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicBool, AtomicU64, AtomicUsize, Ordering};
use std::sync::mpsc::sync_channel;
use std::sync::{Condvar, Mutex, MutexGuard, OnceLock};

use globset::{GlobBuilder, GlobMatcher};
use grep_matcher::Matcher as _;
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

/// The system's error text as grep on RHEL prints it.
fn plain_error(e: &io::Error) -> String {
    let text = e.to_string();
        // the static (musl) build words a few errors differently from grep on RHEL
        let text = match e.raw_os_error() {
            Some(libc::EIO) => "Input/output error",
            Some(libc::ETIMEDOUT) => "Connection timed out",
            _ => text.split(" (os error").next().unwrap_or(&text),
        };
        text.to_string()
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
    /// split large files and search the pieces in parallel: thread count, piece size
    chunks: Option<(usize, usize)>,
    matched: AtomicBool,
    errored: AtomicBool,
}

impl Ctx {
    fn error(&self, path: &[u8], msg: &str) {
        self.errored.store(true, Ordering::Relaxed);
        if !self.args.no_messages {
            let mut err = io::stderr().lock();
            let who: &[u8] = if self.args.name == Name::Rgrep { b"rgrep: " } else { b"grep: " };
            let _ = err.write_all(who);
            let _ = err.write_all(path);
            let _ = writeln!(err, ": {msg}");
        }
    }

    fn io_error(&self, path: &[u8], e: &io::Error) {
        self.error(path, &plain_error(e));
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
    if let Err(e) = res {
        let text = e.to_string();
        let _ = writeln!(io::stderr(), "grep: write error: {}", text.split(" (os error").next().unwrap_or(&text));
        std::process::exit(2);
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
    /// earlier files of the same batch end here in `buf`
    start: usize,
}

impl<'a> Out<'a> {
    fn new(ctx: &'a Ctx) -> Self {
        Out { ctx, buf: Vec::new(), held: None, ticket: None, spill: SPILL, start: 0 }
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
        self.start = 0;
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

struct FileSink<'a, 'b> {
    ctx: &'a Ctx,
    name: &'b [u8],
    out: Out<'a>,
    count: u64,
    binary: bool,
    /// set for a piece of a large file: where it starts
    piece: bool,
    base_line: u64,
    base_byte: u64,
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
            turn(self.ctx, self.out.ticket);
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
        let mut number = m.line_number().map(|n| n + self.base_line);
        let mut byte = m.absolute_byte_offset() + self.base_byte;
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
                    // pieces of one file: the message is printed once, at the end
                    if !self.piece {
                        self.binary_message();
                    }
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
            self.out.buf.truncate(self.out.start);
        }
        Ok(())
    }
}

fn newlines(data: &[u8]) -> u64 {
    memchr::memchr_iter(b'\n', data).count() as u64
}

/// `-c` on a piece of whole lines: jump from match to match without reporting lines.
fn count_lines(matcher: &RegexMatcher, data: &[u8], invert: bool) -> u64 {
    let (mut pos, mut found) = (0, 0u64);
    while pos < data.len() {
        let Ok(Some(at)) = matcher.shortest_match_at(data, pos) else { break };
        // an empty match after the final newline is not a line
        if at >= data.len() && data.ends_with(b"\n") && at > pos && data[at - 1] == b'\n' {
            break;
        }
        found += 1;
        pos = match memchr::memchr(b'\n', &data[at..]) {
            Some(i) => at + i + 1,
            None => break,
        };
    }
    if invert {
        let lines = newlines(data) + u64::from(data.last() != Some(&b'\n'));
        lines - found
    } else {
        found
    }
}

/// Waits until the output has reached this file, so that messages stay in order.
fn turn(ctx: &Ctx, ticket: Option<usize>) {
    if let Some(t) = ticket {
        ctx.order.wait(t);
    }
}

/// A run of whole lines from a large file.
struct Piece {
    index: usize,
    data: Vec<u8>,
    line: u64,
    byte: u64,
    /// a NUL byte was seen here or earlier
    binary: bool,
}

trait ContainsNul {
    fn contains_nul(&self) -> bool;
}

impl ContainsNul for Vec<u8> {
    fn contains_nul(&self) -> bool {
        memchr::memchr(0, self).is_some()
    }
}

/// Files from this size are split. `RGREP_CHUNK` (bytes) is for tests.
const PIECE: usize = 4 << 20;
const BIG: u64 = 32 << 20;

fn test_chunk() -> Option<usize> {
    std::env::var("RGREP_CHUNK").ok()?.parse().ok().filter(|&n| n > 0)
}

/// Whether the original grep is at least as fast for this command line; then it
/// runs instead. Splitting and parallel reading pay only for folders, large
/// files and slow (NFS) storage.
pub fn leave_to_grep(a: &Args) -> bool {
    // `grep -v ''` selects nothing and prints nothing, not even a -c count
    if a.invert && a.patterns.iter().any(|p| p.is_empty()) {
        return true;
    }
    if std::env::var_os("RGREP_NO_DELEGATE").is_some() || a.sort || a.jobs_given {
        return false;
    }
    // grep stops at the first match when its output goes to /dev/null
    if stdout_is_null() {
        return true;
    }
    let cpus = std::thread::available_parallelism().map_or(1, |n| n.get());
    if a.recursive {
        // one thread cannot beat grep
        return threads(a, &a.paths) == 1;
    }
    if a.paths.iter().all(|p| p == "-") {
        return true;
    }
    let big = a.paths.iter().take(64).any(|p| std::fs::metadata(p).is_ok_and(|m| m.is_file() && m.len() >= BIG));
    let nfs = a.paths.first().is_some_and(|p| on_nfs(p));
    if big {
        let splittable = !(a.context || a.quiet || a.files_with || a.files_without || a.line_buffered)
            && a.max_count.is_none();
        a.paths.len() == 1 && (!splittable || (cpus == 1 && !nfs))
    } else {
        a.paths.len() == 1 || !nfs
    }
}

/// Per-thread state.
struct Worker {
    searcher: Searcher,
    cache: Option<regex_automata::hybrid::dfa::Cache>,
    /// output of earlier files that goes out with the next one
    pending: Vec<u8>,
}

impl Worker {
    fn new(a: &Args) -> Self {
        Self::with(a, match a.binary {
            Binary::Report => BinaryDetection::convert(b'\x00'),
            Binary::Skip => BinaryDetection::quit(b'\x00'),
            Binary::Text => BinaryDetection::none(),
        })
    }

    fn with(a: &Args, binary: BinaryDetection) -> Self {
        let searcher = SearcherBuilder::new()
            .line_number(a.line_number)
            .invert_match(a.invert)
            .before_context(if a.only { 0 } else { a.before })
            .after_context(if a.only { 0 } else { a.after })
            .binary_detection(binary)
            .bom_sniffing(false)
            .build();
        Worker { searcher, cache: None, pending: Vec::new() }
    }

    fn search(&mut self, ctx: &Ctx, name: &[u8], source: Source, ticket: Option<usize>) -> Vec<u8> {
        let a = &ctx.args;
        let mut sink = FileSink {
            ctx, name, out: Out::new(ctx), count: 0, binary: false, piece: false,
            base_line: 0, base_byte: 0, cache: &mut self.cache,
        };
        sink.out.ticket = ticket;
        sink.out.buf = std::mem::take(&mut self.pending);
        sink.out.start = sink.out.buf.len();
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
        let count = sink.count;
        // -I: a file that turns out to be binary counts as having no match
        // like grep, a read error still gets its -c count and -L listing
        if let Err(e) = res {
            if let Some(t) = ticket {
                ctx.order.wait(t);
            }
            sink.out.flush();
            ctx.io_error(name, &e);
        }
        Self::summary(ctx, name, &mut sink, count)
    }

    /// The -c / -l / -L line of a finished file, and handing over the output.
    fn summary(ctx: &Ctx, name: &[u8], sink: &mut FileSink, count: u64) -> Vec<u8> {
        let a = &ctx.args;
        let found = count > 0;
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
            let _ = writeln!(sink.out.buf, "{count}");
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

    /// One large file: read it in order, search the pieces in parallel, print in order.
    fn chunked(ctx: &Ctx, name: &[u8], mut file: File, threads: usize, size: usize) {
        let a = &ctx.args;
        let base = ctx.order.lock().next;
        let total = AtomicU64::new(0);
        let binary_match = AtomicBool::new(false);
        let (send, recv) = sync_channel::<Piece>(threads);
        let recv = Mutex::new(recv);
        // searched buffers come back to be filled again
        let (give_back, spare) = std::sync::mpsc::channel::<Vec<u8>>();
        let mut failed = None;
        std::thread::scope(|scope| {
            for _ in 0..threads {
                let (recv, total, binary_match) = (&recv, &total, &binary_match);
                let give_back = give_back.clone();
                scope.spawn(move || {
                    let mut worker = Worker::with(a, BinaryDetection::none());
                    loop {
                        let got = recv.lock().unwrap_or_else(|p| p.into_inner()).recv();
                        let Ok(p) = got else { break };
                        let mut sink = FileSink {
                            ctx, name, out: Out::new(ctx), count: 0,
                            binary: p.binary && a.binary == Binary::Report, piece: true,
                            base_line: p.line, base_byte: p.byte, cache: &mut worker.cache,
                        };
                        sink.out.spill = usize::MAX;
                        if p.binary && a.binary == Binary::Skip {
                        } else if a.count {
                            sink.count = count_lines(&ctx.matcher, &p.data, a.invert);
                        } else {
                            // the sink never fails and the data is in memory
                            let _ = worker.searcher.search_slice(&ctx.matcher, &p.data, &mut sink);
                        }
                        total.fetch_add(sink.count, Ordering::Relaxed);
                        if sink.binary && sink.count > 0 {
                            binary_match.store(true, Ordering::Relaxed);
                        }
                        let out = std::mem::take(&mut sink.out.buf);
                        let _ = give_back.send(p.data);
                        ctx.order.finish(ctx, base + p.index, out);
                    }
                });
            }
            let (mut carry, mut index, mut line, mut byte, mut binary) = (Vec::new(), 0, 0u64, 0u64, false);
            loop {
                let mut next: Vec<u8> = spare.try_recv().unwrap_or_default();
                next.clear();
                let mut data = std::mem::replace(&mut carry, next);
                data.reserve(size);
                let old = data.len();
                let read = match (&mut file).take(size as u64).read_to_end(&mut data) {
                    Ok(n) => n,
                    Err(e) => {
                        failed = Some(e);
                        0
                    }
                };
                if read > 0 {
                    // cut after the last whole line; the rest starts the next piece
                    match data[old..].iter().rposition(|&b| b == b'\n') {
                        Some(i) => carry.extend_from_slice(&data[old + i + 1..]),
                        None => {
                            carry = data;
                            continue;
                        }
                    }
                    data.truncate(data.len() - carry.len());
                }
                if data.is_empty() {
                    break;
                }
                let bytes = data.len() as u64;
                if a.binary != Binary::Text && data.contains_nul() {
                    binary = true;
                    data.iter_mut().filter(|b| **b == 0).for_each(|b| *b = b'\n');
                }
                let lines = if a.line_number { newlines(&data) } else { 0 };
                if send.send(Piece { index, data, line, byte, binary }).is_err() {
                    break;
                }
                index += 1;
                line += lines;
                byte += bytes;
                if read == 0 {
                    break;
                }
            }
            drop(send);
        });
        if let Some(e) = failed {
            ctx.io_error(name, &e);
        }
        let mut cache = None;
        let mut sink = FileSink {
            ctx, name, out: Out::new(ctx), count: 0, binary: false, piece: false,
            base_line: 0, base_byte: 0, cache: &mut cache,
        };
        if binary_match.load(Ordering::Relaxed) && !a.count {
            sink.binary_message();
        }
        Self::summary(ctx, name, &mut sink, total.load(Ordering::Relaxed));
    }

    fn turn_and_flush(&mut self, ctx: &Ctx, ticket: Option<usize>) {
        turn(ctx, ticket);
        if !self.pending.is_empty() {
            let mut out = Out::new(ctx);
            out.ticket = ticket;
            out.buf = std::mem::take(&mut self.pending);
            out.flush();
        }
    }

    /// Opens and searches one file. `listed` is true for command line operands.
    fn path(&mut self, ctx: &Ctx, path: &Path, display: &[u8], listed: bool, ticket: Option<usize>) -> Vec<u8> {
        let file = match File::open(path) {
            Ok(f) => f,
            Err(e) => {
                self.turn_and_flush(ctx, ticket);
                ctx.io_error(display, &e);
                return Vec::new();
            }
        };
        match file.metadata() {
            Ok(m) => {
                if m.is_dir() {
                    self.turn_and_flush(ctx, ticket);
                    ctx.error(display, "Is a directory");
                    return Vec::new();
                }
                if !listed && !m.is_file() {
                    return Vec::new();
                }
                let same = ctx.stdout_id == Some((m.dev(), m.ino()));
                if same && !ctx.args.quiet && !ctx.args.count {
                    self.turn_and_flush(ctx, ticket);
                    ctx.error(display, "input file is also the output");
                    return Vec::new();
                }
                if let Some((threads, size)) = ctx.chunks {
                    let big = if test_chunk().is_some() { size as u64 } else { BIG };
                    if listed && ticket.is_none() && !same && m.is_file() && m.len() >= big {
                        Self::chunked(ctx, display, file, threads, size);
                        return Vec::new();
                    }
                }
            }
            Err(e) => {
                self.turn_and_flush(ctx, ticket);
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

fn fs_type(path: &OsStr) -> Option<i64> {
    // "dir/." makes autofs mount the directory before it is asked about
    let mut p = path.as_bytes().to_vec();
    if Path::new(path).is_dir() {
        p.extend_from_slice(b"/.");
    }
    let c = std::ffi::CString::new(p).ok()?;
    let mut st: libc::statfs = unsafe { std::mem::zeroed() };
    (unsafe { libc::statfs(c.as_ptr(), &mut st) } == 0).then_some(st.f_type as i64)
}

fn on_nfs(path: &OsStr) -> bool {
    fs_type(path) == Some(NFS_MAGIC)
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

/// `grep -r`/`egrep -r`: same output order as grep. One thread lists the folders
/// the way grep does, the others read the files, and the output waits its turn.
fn walk_in_order(ctx: &Ctx, root: &Path, implicit: bool, threads: usize) {
    enum Job {
        Files(usize, Vec<PathBuf>),
        Fail(usize, PathBuf, String),
    }
    struct Lister<'a> {
        ctx: &'a Ctx,
        send: std::sync::mpsc::SyncSender<Job>,
        ticket: usize,
        batch: Vec<PathBuf>,
        size: usize,
        above: Vec<(u64, u64)>,
    }
    impl Lister<'_> {
        fn hand_out(&mut self) {
            if !self.batch.is_empty() {
                let files = std::mem::take(&mut self.batch);
                let _ = self.send.send(Job::Files(self.ticket, files));
                self.ticket += 1;
            }
        }

        fn fail(&mut self, path: &Path, text: String) {
            self.hand_out();
            let _ = self.send.send(Job::Fail(self.ticket, path.to_path_buf(), text));
            self.ticket += 1;
        }

        fn dir(&mut self, dir: &Path) {
            let (ctx, a) = (self.ctx, &self.ctx.args);
            if a.quiet && ctx.matched.load(Ordering::Relaxed) {
                return;
            }
            let id = std::fs::metadata(dir).map(|m| (m.dev(), m.ino()));
            if let (true, Ok(id)) = (a.follow, &id) {
                if self.above.contains(id) {
                    return self.fail(dir, "warning: recursive directory loop".into());
                }
            }
            let mut entries = Vec::new();
            match std::fs::read_dir(dir) {
                Ok(list) => {
                    for e in list {
                        match e {
                            Ok(e) => entries.push(e),
                            Err(e) => self.fail(dir, plain_error(&e)),
                        }
                    }
                }
                Err(e) => return self.fail(dir, plain_error(&e)),
            }
            // like grep (gnulib fts): very large local folders are read in inode order
            if entries.len() > 10_000 && !sorted_by_server(dir) {
                entries.sort_by_key(|e| e.ino());
            }
            self.above.extend(id.ok());
            for e in entries {
                let path = e.path();
                let mut kind = match e.file_type() {
                    Ok(k) => k,
                    Err(err) => {
                        self.fail(&path, plain_error(&err));
                        continue;
                    }
                };
                if kind.is_symlink() {
                    if !a.follow {
                        continue;
                    }
                    kind = match std::fs::metadata(&path) {
                        Ok(m) => m.file_type(),
                        Err(err) => {
                            self.fail(&path, plain_error(&err));
                            continue;
                        }
                    };
                }
                if kind.is_dir() {
                    let name = e.file_name();
                    if !ctx.exclude_dir.iter().any(|g| g.is_match(&name)) {
                        self.dir(&path);
                    }
                } else if kind.is_file() && ctx.name_allowed(&path) {
                    self.batch.push(path);
                    if self.batch.len() >= self.size {
                        self.hand_out();
                    }
                }
            }
            self.above.pop();
        }
    }

    let (send, recv) = sync_channel::<Job>(threads * 4);
    let recv = Mutex::new(recv);
    let base = ctx.order.lock().next;
    std::thread::scope(|scope| {
        for _ in 0..threads {
            let recv = &recv;
            scope.spawn(move || {
                let mut worker = Worker::new(&ctx.args);
                loop {
                    let job = recv.lock().unwrap_or_else(|p| p.into_inner()).recv();
                    match job {
                        Ok(Job::Files(t, paths)) => {
                            for path in paths {
                                if ctx.args.quiet && ctx.matched.load(Ordering::Relaxed) {
                                    break;
                                }
                                let rest = worker.path(ctx, &path, display_of(&path, implicit), false, Some(t));
                                // a skipped file leaves the pending output where it is
                                worker.pending.extend(rest);
                            }
                            ctx.order.finish(ctx, t, std::mem::take(&mut worker.pending));
                        }
                        Ok(Job::Fail(t, path, text)) => {
                            ctx.order.wait(t);
                            ctx.error(display_of(&path, implicit), &text);
                            ctx.order.finish(ctx, t, Vec::new());
                        }
                        Err(_) => break,
                    }
                }
            });
        }
        // "--" between files needs one block per file
        let size = if ctx.args.context { 1 } else { 64 };
        let mut lister = Lister { ctx, send, ticket: base, batch: Vec::new(), size, above: Vec::new() };
        lister.dir(root);
        lister.hand_out();
    });
}

fn sorted_by_server(path: &Path) -> bool {
    const TMPFS_MAGIC: i64 = 0x0102_1994;
    let t = fs_type(path.as_os_str());
    t == Some(NFS_MAGIC) || t == Some(TMPFS_MAGIC)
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

fn stdout_is_null() -> bool {
    let mut st: libc::stat = unsafe { std::mem::zeroed() };
    (unsafe { libc::fstat(1, &mut st) } == 0)
        && st.st_mode & libc::S_IFMT == libc::S_IFCHR
        && st.st_rdev == libc::makedev(1, 3)
}

/// `>&-`: the Rust runtime puts /dev/null (read-write) in place of a closed stdout.
pub fn stdout_was_closed() -> bool {
    stdout_is_null() && unsafe { libc::fcntl(1, libc::F_GETFL) } & libc::O_ACCMODE == libc::O_RDWR
}

/// An `Err` means nothing was read or printed yet, so the real grep can take over.
pub fn run(mut args: Args) -> Result<i32, String> {
    let color = match args.color {
        Color::Always => true,
        Color::Never => false,
        Color::Auto => io::stdout().is_terminal() && std::env::var_os("TERM").is_some_and(|t| t != "dumb"),
    };
    let (matcher, spans) = build_matchers(&args, color)?;
    // -o/-w/-x with a pattern that can match nothing has corner cases only grep knows
    if (args.only || args.word || args.whole_line) && matches!(matcher.is_match(b""), Ok(true)) {
        return Err("지원하지 않는 패턴입니다.".into());
    }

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
    let n = threads(&args, &paths);
    let splittable = !(args.context || args.quiet || args.files_with || args.files_without || args.line_buffered)
        && args.max_count.is_none()
        && !io::stdout().is_terminal();
    let chunks = (n > 1 && splittable).then(|| (n, test_chunk().unwrap_or(PIECE)));
    let ctx = Ctx {
        chunks,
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
                if ctx.args.name != Name::Rgrep && n > 1 && !ctx.args.sort {
                    walk_in_order(&ctx, path, implicit, n);
                } else {
                    walk(&ctx, path, implicit, n);
                }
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
