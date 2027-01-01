//! Walk the operands and search every file, several at a time.

use std::ffi::{OsStr, OsString};
use std::fs::File;
use std::io::{self, IsTerminal, Read, Seek, Write};
use std::os::unix::ffi::OsStrExt;
use std::os::fd::FromRawFd;
use std::os::unix::fs::{DirEntryExt, FileExt, MetadataExt};
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicBool, AtomicU64, AtomicUsize, Ordering};
use std::sync::mpsc::sync_channel;
use std::sync::{Condvar, Mutex, MutexGuard, OnceLock};

use globset::{GlobBuilder, GlobMatcher};
use grep_matcher::{LineTerminator, Matcher as _};
use grep_searcher::{
    BinaryDetection, Searcher, SearcherBuilder, Sink, SinkContext, SinkFinish, SinkMatch,
};
use ignore::{WalkBuilder, WalkState};

use crate::args::{Args, Binary, Color, Name, Syntax};
use crate::engine::{Cache, Engine, View, Watch};

const NFS_MAGIC: i64 = 0x6969;
const NFS_THREADS: usize = 8;
const SPILL: usize = 1 << 20;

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
    engine: Engine,
    /// lines are checked to be UTF-8 (UTF-8 locale, without -a and -z)
    utf8: bool,
    /// output goes to /dev/null: like grep, one match per file is enough
    null_out: bool,
    include: Vec<GlobMatcher>,
    exclude: Vec<GlobMatcher>,
    exclude_dir: Vec<GlobMatcher>,
    color: bool,
    names: bool,
    stdout_id: Option<(u64, u64)>,
    /// stdout is a terminal
    tty: bool,
    /// true once any output block was written (for "--" between context groups)
    out: Mutex<bool>,
    order: Order,
    /// the system grep is older than 3.5: binary matches are reported on stdout
    old_grep: OnceLock<bool>,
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
    ready: std::collections::BTreeMap<usize, (Vec<u8>, bool)>,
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
        self.finish_block(ctx, ticket, rest, false);
    }

    /// `joined`: the output continues the context group printed before it.
    fn finish_block(&self, ctx: &Ctx, ticket: usize, rest: Vec<u8>, joined: bool) {
        let mut s = self.lock();
        while s.bytes > BACKLOG && s.next < ticket {
            s = self.sleep(s);
        }
        s.bytes += rest.len();
        s.ready.insert(ticket, (rest, joined));
        let mut moved = false;
        while let Some((buf, joined)) = {
            let next = s.next;
            s.ready.remove(&next)
        } {
            s.next += 1;
            s.bytes -= buf.len();
            moved = true;
            if !buf.is_empty() {
                let mut printed = ctx.out.lock().unwrap_or_else(|p| p.into_inner());
                write_block(ctx, &mut printed, !joined, &buf);
            }
        }
        if moved && s.waiting > 0 {
            self.changed.notify_all();
        }
    }
}

/// stdout was closed when we started (`>&-`).
static CLOSED: AtomicBool = AtomicBool::new(false);

fn separator(color: bool, text: &[u8]) -> Vec<u8> {
    let mut line = Vec::new();
    if color {
        line.extend_from_slice(b"\x1b[36m\x1b[K");
        line.extend_from_slice(text);
        line.extend_from_slice(b"\x1b[m\x1b[K\n");
    } else {
        line.extend_from_slice(text);
        line.push(b'\n');
    }
    line
}

/// Writes output of one file; `first` marks the start of that file's output.
fn write_block(ctx: &Ctx, printed: &mut bool, first: bool, buf: &[u8]) {
    let a = &ctx.args;
    // the descriptor itself: Rust's stdout hides "bad file descriptor"
    let mut w = std::mem::ManuallyDrop::new(unsafe { File::from_raw_fd(1) });
    let lines = !(a.count || a.files_with || a.files_without);
    let mut res = Ok(());
    if first && *printed && a.context && lines {
        if let Some(text) = &a.group_separator {
            res = w.write_all(&separator(ctx.color, text));
        }
    }
    if CLOSED.load(Ordering::Relaxed) {
        res = Err(io::Error::from_raw_os_error(libc::EBADF));
    }
    res = res.and_then(|_| w.write_all(buf));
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
    /// -T: digits that numbers are padded to
    width: usize,
}

impl<'a> Out<'a> {
    fn new(ctx: &'a Ctx) -> Self {
        Out { ctx, buf: Vec::new(), held: None, ticket: None, spill: SPILL, start: 0, width: 0 }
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
            self.buf.extend_from_slice(b"\x1b[");
            self.buf.extend_from_slice(code.as_bytes());
            self.buf.extend_from_slice(b"m\x1b[K");
            self.buf.extend_from_slice(text);
            self.buf.extend_from_slice(b"\x1b[m\x1b[K");
        } else {
            self.buf.extend_from_slice(text);
        }
    }

    /// A line number or byte offset, written without a temporary string.
    fn number(&mut self, n: u64, width: usize) {
        if self.ctx.color {
            self.buf.extend_from_slice(b"\x1b[32m\x1b[K");
        }
        let mut digits = [b' '; 20];
        let mut at = digits.len();
        let mut rest = n;
        loop {
            at -= 1;
            digits[at] = b'0' + (rest % 10) as u8;
            rest /= 10;
            if rest == 0 {
                break;
            }
        }
        let from = at.min(digits.len().saturating_sub(width));
        self.buf.extend_from_slice(&digits[from..]);
        if self.ctx.color {
            self.buf.extend_from_slice(b"\x1b[m\x1b[K");
        }
    }

    fn prefix(&mut self, name: &[u8], line: Option<u64>, byte: u64, sep: u8) {
        let width = self.width;
        if self.ctx.names {
            self.colored("35", name);
            self.colored("36", &[if self.ctx.args.null_name { 0 } else { sep }]);
        }
        if let (true, Some(n)) = (self.ctx.args.line_number, line) {
            self.number(n, width);
            self.colored("36", &[sep]);
        }
        if self.ctx.args.byte_offset {
            self.number(byte, width);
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
    /// where the line printed last ends (for -C0)
    last_end: Option<u64>,
    /// lines of trailing context still to print after the -m limit
    after_left: usize,
    /// set for a piece of a large file: where it starts
    piece: bool,
    base_line: u64,
    base_byte: u64,
    cache: &'b mut Cache,
}

impl FileSink<'_, '_> {
    fn line(&mut self, mut line: &[u8], number: Option<u64>, byte: u64, sep: u8) {
        let ctx = self.ctx;
        let a = &ctx.args;
        let end = if a.null_data { 0 } else { b'\n' };
        if line.last() == Some(&end) {
            line = &line[..line.len() - 1];
        }
        // matches are highlighted on selected lines, and on context lines under -v
        let highlight = (sep == b':') != a.invert;
        let tab = a.align_tabs && (ctx.names || a.line_number || a.byte_offset);
        if a.only {
            if !highlight {
                return;
            }
            let mut found = std::mem::take(&mut self.cache.found);
            ctx.engine.each(line, self.cache, |s, e| found.push((s, e)));
            for &(s, e) in &found {
                self.out.prefix(self.name, number, byte + s as u64, sep);
                if tab {
                    self.out.buf.push(b'\t');
                }
                self.out.colored("01;31", &line[s..e]);
                self.out.buf.push(end);
            }
            found.clear();
            self.cache.found = found;
        } else {
            self.out.prefix(self.name, number, byte, sep);
            if tab && !line.is_empty() {
                self.out.buf.push(b'\t');
            }
            if ctx.color && highlight {
                let mut found = std::mem::take(&mut self.cache.found);
                ctx.engine.each(line, self.cache, |s, e| found.push((s, e)));
                let mut last = 0;
                for &(s, e) in &found {
                    self.out.buf.extend_from_slice(&line[last..s]);
                    self.out.colored("01;31", &line[s..e]);
                    last = e;
                }
                self.out.buf.extend_from_slice(&line[last..]);
                found.clear();
                self.cache.found = found;
            } else {
                self.out.buf.extend_from_slice(line);
            }
            self.out.buf.push(end);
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

    /// -m matches have been found.
    fn full(&self) -> bool {
        self.ctx.args.max_count.is_some_and(|max| self.count >= max)
    }

    fn binary_message(&mut self) {
        if !*self.ctx.old_grep.get_or_init(|| system_grep().0) {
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
            if self.full() {
                // like grep, what follows the last match is printed as context
                if self.after_left == 0 {
                    return Ok(false);
                }
                self.after_left -= 1;
                self.line(line, number, byte, b'-');
                number = number.map(|n| n + 1);
                byte += line.len() as u64;
                continue;
            }
            self.count += 1;
            let a = &self.ctx.args;
            if a.context && !a.count {
                self.after_left = a.after;
            }
            if self.ctx.null_out && !a.quiet {
                return Ok(false);
            }
            if a.quiet {
                self.ctx.matched.store(true, Ordering::Relaxed);
                return Ok(false);
            }
            if a.files_with || a.files_without {
                return Ok(false);
            }
            if !a.count {
                // like grep, a line that is not valid UTF-8 makes the file binary
                if !self.binary && self.ctx.utf8 && !line.is_ascii() && std::str::from_utf8(line).is_err() {
                    self.binary = true;
                }
                if self.binary {
                    // pieces of one file: the message is printed once, at the end
                    if !self.piece {
                        self.binary_message();
                    }
                    return Ok(false);
                }
                // grep separates groups with -A0/-B0/-C0 too; the searcher does not say when
                if a.context && a.before == 0 && a.after == 0 {
                    if self.last_end.is_some_and(|end| end != byte) {
                        if let Some(text) = &a.group_separator {
                            self.out.buf.extend_from_slice(&separator(self.ctx.color, text));
                        }
                    }
                    self.last_end = Some(byte + line.len() as u64);
                }
                self.line(line, number, byte, b':');
            }
            number = number.map(|n| n + 1);
            byte += line.len() as u64;
        }
        Ok(true)
    }

    fn context(&mut self, _: &Searcher, c: &SinkContext<'_>) -> Result<bool, io::Error> {
        if self.full() {
            if self.after_left == 0 {
                return Ok(false);
            }
            self.after_left -= 1;
        }
        if !self.quiet_mode() && !self.binary && !self.ctx.null_out {
            self.line(c.bytes(), c.line_number(), c.absolute_byte_offset(), b'-');
        }
        Ok(true)
    }

    fn context_break(&mut self, _: &Searcher) -> Result<bool, io::Error> {
        if self.full() {
            return Ok(false);
        }
        if !self.quiet_mode() && !self.binary && !self.ctx.null_out {
            if let Some(text) = &self.ctx.args.group_separator {
                self.out.buf.extend_from_slice(&separator(self.ctx.color, text));
            }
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

/// `''`, `.*`, `x*`: nothing to search for, every line is selected.
fn matches_every_line(p: &str, syntax: Syntax) -> bool {
    let mut c = p.chars();
    match (c.next(), c.next(), c.next()) {
        (None, ..) => true,
        (Some(x), Some('*'), None) => syntax != Syntax::Fixed && (x.is_ascii_alphanumeric() || x == '.'),
        _ => false,
    }
}

/// Whether this command line only needs whole lines picked and printed, which
/// `scan` does much faster than the general searcher.
fn simple(ctx: &Ctx) -> bool {
    let a = &ctx.args;
    !(a.context && a.max_count.is_some())
        && !(a.only || ctx.color || a.quiet || a.files_with || a.files_without || a.null_data || a.align_tabs || a.line_buffered || ctx.tty || ctx.null_out)
        && ctx.engine.line_at_once()
}

/// Whether the searcher would treat these bytes as plain text.
fn plain_text(ctx: &Ctx, data: &[u8]) -> bool {
    (ctx.args.binary == Binary::Text || memchr::memchr(0, data).is_none())
        && (!ctx.utf8 || data.is_ascii() || std::str::from_utf8(data).is_ok())
}

/// Picks the selected lines of `data` (whole lines) and writes them out.
fn scan(matcher: View, sink: &mut FileSink, data: &[u8]) {
    let ctx = sink.ctx;
    let a = &ctx.args;
    if a.context && !a.count {
        print_context(matcher, sink, data, 0..data.len(), sink.base_line);
        return;
    }
    let max = a.max_count.unwrap_or(u64::MAX);
    let everything = !a.word && !a.whole_line && a.patterns.iter().any(|p| matches_every_line(p, a.syntax));
    if max == u64::MAX && everything {
        if !a.invert {
            Lines_out { sink, data, number: 0, counted: 0 }.emit(0, data.len(), true);
        }
        return;
    }
    let mut out = Lines_out { sink, data, number: 0, counted: 0 };
    // adjacent selected lines are written in one go
    let (mut run_start, mut run_end) = (0, 0);
    // where the part not yet looked at begins
    let mut pos = 0;
    let mut found = 0u64;
    while pos < data.len() && found < max {
        let Ok(at) = matcher.shortest_match_at(data, pos) else { break };
        let (start, end) = match at {
            Some(at) if !(at >= data.len() && data.ends_with(b"\n") && data[at - 1] == b'\n') => (
                memchr::memrchr(b'\n', &data[pos..at]).map_or(pos, |i| pos + i + 1),
                memchr::memchr(b'\n', &data[at..]).map_or(data.len(), |i| at + i + 1),
            ),
            _ => (data.len(), data.len()),
        };
        if a.invert {
            // every line between the matches
            let mut to = start;
            if max != u64::MAX {
                let mut line = pos;
                while line < start && found < max {
                    line = memchr::memchr(b'\n', &data[line..start]).map_or(start, |i| line + i + 1);
                    found += 1;
                }
                to = line;
            }
            if to > pos {
                out.emit(pos, to, true);
            }
        } else if start < end {
            found += 1;
            if start != run_end {
                if run_end > run_start {
                    out.emit(run_start, run_end, false);
                }
                run_start = start;
            }
            run_end = end;
        }
        if end == pos {
            break;
        }
        pos = end;
    }
    if run_end > run_start {
        out.emit(run_start, run_end, false);
    }
}

/// Writes runs of lines of one buffer, with their file name and numbers.
#[allow(non_camel_case_types)]
struct Lines_out<'s, 'a, 'b, 'd> {
    sink: &'s mut FileSink<'a, 'b>,
    data: &'d [u8],
    /// newlines before `counted`
    number: u64,
    counted: usize,
}

impl Lines_out<'_, '_, '_, '_> {
    fn emit(&mut self, from: usize, to: usize, several: bool) {
        let (sink, data) = (&mut *self.sink, self.data);
        let ctx = sink.ctx;
        let a = &ctx.args;
        let block = &data[from..to];
        let open = block.last() != Some(&b'\n');
        if block.is_empty() {
            return;
        }
        if !(ctx.names || a.line_number || a.byte_offset) {
            // nothing goes in front of a line: copy them as one
            if a.max_count.is_some() || a.count || !several {
                sink.count += newlines(block) + u64::from(open);
            } else {
                sink.count += 1;
            }
            if !a.count {
                let mut rest = block;
                while rest.len() > SPILL {
                    sink.out.buf.extend_from_slice(&rest[..SPILL]);
                    rest = &rest[SPILL..];
                    if sink.out.buf.len() >= sink.out.spill {
                        sink.out.flush();
                    }
                }
                sink.out.buf.extend_from_slice(rest);
                if open {
                    sink.out.buf.push(b'\n');
                }
            }
        } else if a.count {
            sink.count += newlines(block) + u64::from(open);
        } else {
            if a.line_number {
                self.number += newlines(&data[self.counted..from]);
                self.counted = from;
            }
            let mut start = 0;
            let mut number = sink.base_line + self.number;
            let ends = memchr::memchr_iter(b'\n', block).map(|i| i + 1).chain(open.then_some(block.len()));
            // with only the file name in front, it is the same for every line
            if !a.line_number && !a.byte_offset {
                let mark = sink.out.buf.len();
                sink.out.prefix(sink.name, None, 0, b':');
                let front = sink.out.buf.split_off(mark);
                for end in ends {
                    sink.count += 1;
                    sink.out.buf.extend_from_slice(&front);
                    sink.out.buf.extend_from_slice(&block[start..end]);
                    if end == block.len() && open {
                        sink.out.buf.push(b'\n');
                    }
                    start = end;
                    if sink.out.buf.len() >= sink.out.spill {
                        sink.out.flush();
                    }
                }
                return;
            }
            for end in ends {
                number += 1;
                let line = &block[start..end];
                sink.count += 1;
                sink.out.prefix(sink.name, a.line_number.then_some(number), sink.base_byte + (from + start) as u64, b':');
                sink.out.buf.extend_from_slice(line);
                if line.last() != Some(&b'\n') {
                    sink.out.buf.push(b'\n');
                }
                start = end;
                if sink.out.buf.len() >= sink.out.spill {
                    sink.out.flush();
                }
            }
            return;
        }
        if sink.out.buf.len() >= sink.out.spill {
            sink.out.flush();
        }
    }
}

/// `-c` on a piece of whole lines: jump from match to match without reporting lines.
fn count_lines(matcher: View, data: &[u8], invert: bool) -> u64 {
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
        let lines = newlines(data) + u64::from(data.last().is_some_and(|&b| b != b'\n'));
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

/// What follows the first block; nothing when that block was already the end.
struct Rest<R> {
    inner: R,
    ended: bool,
}

impl<R: Read> Read for Rest<R> {
    fn read(&mut self, buf: &mut [u8]) -> io::Result<usize> {
        if self.ended {
            return Ok(0);
        }
        self.inner.read(buf)
    }
}

/// The lines of one part of a large file, as read into a buffer.
struct Part {
    /// file offset of `data[skip]`
    at: u64,
    skip: usize,
    /// the lines that start inside the part; the rest is there for context
    own: std::ops::Range<usize>,
}

/// Reads the lines that start in `from..to` (`to` = MAX: to the end of the file),
/// plus `around.0` whole lines before and `around.1` after them.
fn read_part(file: &File, data: &mut Vec<u8>, from: u64, to: u64, around: (usize, usize)) -> io::Result<Part> {
    const STEP: u64 = 64 << 10;
    // start one byte early to know whether a line begins at `from`; with lines
    // wanted before it, read those at once instead of going back for them
    let mut at = from.saturating_sub(if around.0 > 0 { STEP + 1 } else { 1 });
    data.clear();
    let want = if to == u64::MAX { u64::MAX } else { to - at };
    let mut eof = !read_more(file, data, at, want)?;
    // offset (in the buffer) just past the first newline at or after `i`
    let line_end = |data: &mut Vec<u8>, at: u64, mut i: usize, eof: &mut bool| -> io::Result<usize> {
        loop {
            if let Some(n) = data.get(i..).and_then(|d| memchr::memchr(b'\n', d)) {
                return Ok(i + n + 1);
            }
            if *eof {
                return Ok(data.len());
            }
            i = data.len();
            *eof = !read_more(file, data, at + data.len() as u64, STEP)?;
        }
    };
    // lines before the part: look back until there are enough of them
    let mut start = 0;
    if from > 0 {
        start = line_end(data, at, (from - 1 - at) as usize, &mut eof)?;
    }
    if to != u64::MAX && start as u64 + at >= to {
        data.clear();
        return Ok(Part { at: from, skip: 0, own: 0..0 });
    }
    let mut first = start;
    if around.0 > 0 && from > 0 {
        let mut back = STEP;
        loop {
            let head = &data[..start.min(data.len())];
            // newlines strictly before the part's first line, newest first
            let found = memchr::memrchr_iter(b'\n', &head[..head.len().saturating_sub(1)]).nth(around.0 - 1);
            if let Some(p) = found {
                first = p + 1;
                break;
            }
            if at == 0 {
                first = 0;
                break;
            }
            let step = back.min(at);
            let mut more = Vec::new();
            read_more(file, &mut more, at - step, step)?;
            let grown = more.len();
            more.extend_from_slice(data);
            *data = more;
            at -= step;
            start += grown;
            back *= 2;
        }
    }
    // end of the last line that starts inside the part
    let mut end = if to == u64::MAX {
        data.len()
    } else {
        let last = (to - 1).saturating_sub(at) as usize;
        if last >= data.len() { data.len() } else { line_end(data, at, last, &mut eof)? }
    };
    if to != u64::MAX && (start as u64) + at >= to {
        end = start;
    }
    let mut after = end;
    for _ in 0..around.1 {
        after = line_end(data, at, after, &mut eof)?;
    }
    data.truncate(if around.1 > 0 { after } else { end });
    let first = if around.0 > 0 { first } else { start.min(data.len()) };
    let own = start.min(data.len()) - first..end.clamp(start, data.len().max(start)).min(data.len()) - first;
    Ok(Part { at: at + first as u64, skip: first, own })
}

/// Appends up to `want` bytes from `offset`; false once the file has ended.
fn read_more(file: &File, data: &mut Vec<u8>, offset: u64, want: u64) -> io::Result<bool> {
    let mut reader = At { file, offset };
    let n = (&mut reader).take(want).read_to_end(data)?;
    Ok(n as u64 == want)
}

struct At<'a> {
    file: &'a File,
    offset: u64,
}

impl Read for At<'_> {
    fn read(&mut self, buf: &mut [u8]) -> io::Result<usize> {
        let n = self.file.read_at(buf, self.offset)?;
        self.offset += n as u64;
        Ok(n)
    }
}

/// Hands the line number and the "binary from here" mark from part to part.
#[derive(Default)]
struct Chain {
    state: Mutex<(u64, u64, bool)>,
    changed: Condvar,
}

impl Chain {
    /// Waits for part `k`'s turn; returns its first line's number and the mark.
    fn pass(&self, k: u64, lines: u64, nul: bool) -> (u64, bool) {
        let mut s = self.state.lock().unwrap_or_else(|p| p.into_inner());
        while s.0 != k {
            s = self.changed.wait(s).unwrap_or_else(|p| p.into_inner());
        }
        let line = s.1;
        *s = (k + 1, line + lines, s.2 || nul);
        let binary = s.2;
        self.changed.notify_all();
        (line, binary)
    }
}

/// -A/-B/-C on one part: find the selected lines in the whole buffer, print those
/// of the part's lines that are near one. True when the output goes on from the
/// lines printed just before the part.
fn print_context(matcher: View, sink: &mut FileSink, data: &[u8], own: std::ops::Range<usize>, first_line: u64) -> bool {
    let ctx = sink.ctx;
    let a = &ctx.args;
    let line_start = |at: usize| memchr::memrchr(b'\n', &data[..at]).map_or(0, |i| i + 1);
    let line_after = |at: usize| memchr::memchr(b'\n', &data[at..]).map_or(data.len(), |i| at + i + 1);
    // selected lines, by their start offsets
    let mut selected = Vec::new();
    let (mut pos, mut unmatched_from) = (0, 0);
    while pos < data.len() {
        let Ok(Some(found)) = matcher.shortest_match_at(data, pos) else { break };
        if found >= data.len() && data.ends_with(b"\n") && data[found - 1] == b'\n' {
            break;
        }
        let start = line_start(found);
        if a.invert {
            let mut at = unmatched_from;
            while at < start {
                selected.push(at);
                at = line_after(at);
            }
            unmatched_from = line_after(found);
        } else {
            selected.push(start);
        }
        pos = line_after(found);
    }
    if a.invert {
        let mut at = unmatched_from;
        while at < data.len() {
            selected.push(at);
            at = line_after(at);
        }
    }
    // the ranges around them, merged
    let mut ranges: Vec<std::ops::Range<usize>> = Vec::new();
    for &m in &selected {
        let mut from = m;
        for _ in 0..a.before {
            if from == 0 {
                break;
            }
            from = line_start(from - 1);
        }
        let mut to = line_after(m);
        for _ in 0..a.after {
            if to >= data.len() {
                break;
            }
            to = line_after(to);
        }
        match ranges.last_mut() {
            Some(r) if from <= r.end => r.end = r.end.max(to),
            _ => ranges.push(from..to),
        }
    }
    // line numbers are counted from the part's first line in both directions
    let (mut counted, mut number) = (own.start, first_line);
    let mut number_of = |at: usize| {
        if at >= counted {
            number += newlines(&data[counted..at]);
        } else {
            number -= newlines(&data[at..counted]);
        }
        counted = at;
        number + 1
    };
    let mut marks = selected.iter().copied().peekable();
    let (mut joined, mut last_end) = (false, None);
    for r in ranges {
        let from = r.start.max(own.start);
        let to = r.end.min(own.end);
        if from >= to {
            continue;
        }
        match last_end {
            // the first output: does its group reach back over the start of the part?
            None => joined = r.start < own.start,
            Some(_) => {
                if let Some(text) = &a.group_separator {
                    sink.out.buf.extend_from_slice(&separator(ctx.color, text));
                }
            }
        }
        last_end = Some(to);
        let mut at = from;
        while at < to {
            let next = line_after(at);
            while marks.peek().is_some_and(|&m| m < at) {
                marks.next();
            }
            let chosen = marks.peek() == Some(&at);
            let line = &data[at..next];
            if !sink.binary && ctx.utf8 && !line.is_ascii() && std::str::from_utf8(line.strip_suffix(b"\n").unwrap_or(line)).is_err() {
                sink.binary = true;
            }
            if sink.binary {
                // nothing more is printed; the file is reported once at the end
                sink.count += u64::from(selected.iter().any(|&m| own.contains(&m)));
                return joined;
            }
            let number = a.line_number.then(|| number_of(at));
            sink.count += u64::from(chosen);
            let byte = (sink.base_byte + at as u64).wrapping_sub(own.start as u64);
            sink.line(line, number, byte, if chosen { b':' } else { b'-' });
            at = next;
        }
    }
    // lines selected without output of their own still count
    sink.count += u64::from(sink.count == 0 && selected.iter().any(|&m| own.contains(&m)));
    joined
}

/// Input of `search_lines`.
struct Lines<'a> {
    data: &'a [u8],
    /// the lines to report; the rest is context
    own: std::ops::Range<usize>,
    /// number of lines and offset before them
    line: u64,
    byte: u64,
    binary: bool,
    width: usize,
    context: bool,
}

struct Done {
    count: u64,
    binary_match: bool,
    out: Vec<u8>,
    joined: bool,
}

/// A block of whole lines from a pipe.
struct Block {
    index: usize,
    data: Vec<u8>,
    line: u64,
    byte: u64,
    binary: bool,
}

/// Standard input as a pipe: takes what is there, never holds back a whole line.
#[derive(Default)]
struct Pipe {
    rest: Vec<u8>,
    ended: bool,
}

impl Pipe {
    fn fill(&mut self, data: &mut Vec<u8>) -> io::Result<()> {
        const BLOCK: usize = 1 << 20;
        data.clear();
        data.append(&mut self.rest);
        let mut input = std::mem::ManuallyDrop::new(unsafe { File::from_raw_fd(0) });
        while !self.ended {
            let old = data.len();
            data.reserve(BLOCK);
            let n = (&mut *input).take((data.capacity() - old) as u64).read_to_end_once(data);
            let n = match n {
                Ok(n) => n,
                Err(e) => {
                    self.ended = true;
                    return Err(e);
                }
            };
            if n == 0 {
                self.ended = true;
                break;
            }
            let Some(last) = data[old..].iter().rposition(|&b| b == b'\n') else { continue };
            // stop when full, or when the writer has nothing more right now
            let mut waiting: libc::c_int = 0;
            unsafe { libc::ioctl(0, libc::FIONREAD, &mut waiting) };
            if data.len() >= BLOCK || waiting == 0 {
                self.rest.extend_from_slice(&data[old + last + 1..]);
                data.truncate(old + last + 1);
                break;
            }
        }
        Ok(())
    }
}

/// One `read`, appended to the vector.
trait ReadOnce {
    fn read_to_end_once(&mut self, data: &mut Vec<u8>) -> io::Result<usize>;
}

impl<R> ReadOnce for io::Take<R> {
    fn read_to_end_once(&mut self, data: &mut Vec<u8>) -> io::Result<usize> {
        let spare = data.spare_capacity_mut();
        let len = spare.len().min(self.limit() as usize);
        loop {
            let n = unsafe { libc::read(0, spare.as_mut_ptr().cast(), len) };
            if n >= 0 {
                unsafe { data.set_len(data.len() + n as usize) };
                return Ok(n as usize);
            }
            let e = io::Error::last_os_error();
            if e.kind() != io::ErrorKind::Interrupted {
                return Err(e);
            }
        }
    }
}

/// Files from this size are split. `RGREP_CHUNK` (bytes) is for tests.
const PIECE: usize = 4 << 20;
const BIG: u64 = 32 << 20;

/// Bytes of small files searched before more threads are started.
const INLINE: u64 = 2 << 20;

/// A larger pipe buffer means fewer waits for whoever writes into it.
fn widen_pipe() -> bool {
    let mut st: libc::stat = unsafe { std::mem::zeroed() };
    let pipe = unsafe { libc::fstat(0, &mut st) } == 0 && st.st_mode & libc::S_IFMT == libc::S_IFIFO;
    if pipe {
        unsafe { libc::fcntl(0, libc::F_SETPIPE_SZ, 1 << 20) };
    }
    pipe
}

fn test_chunk() -> Option<usize> {
    std::env::var("RGREP_CHUNK").ok()?.parse().ok().filter(|&n| n > 0)
}

/// Per-thread state.
struct Worker {
    searcher: Searcher,
    cache: Cache,
    /// the input being searched has bytes outside ASCII
    wide: AtomicBool,
    /// the first block of a file, looked at before searching
    head: Vec<u8>,
    /// a whole small file
    data: Vec<u8>,
    /// size of the files searched by this thread
    bytes: u64,
    /// output of earlier files that goes out with the next one
    pending: Vec<u8>,
}

impl Worker {
    fn new(a: &Args) -> Self {
        Self::with(a, match if a.null_data { Binary::Text } else { a.binary } {
            Binary::Report => BinaryDetection::convert(b'\x00'),
            Binary::Skip => BinaryDetection::quit(b'\x00'),
            Binary::Text => BinaryDetection::none(),
        })
    }

    fn with(a: &Args, binary: BinaryDetection) -> Self {
        let searcher = SearcherBuilder::new()
            .line_number(a.line_number)
            .line_terminator(LineTerminator::byte(if a.null_data { 0 } else { b'\n' }))
            .invert_match(a.invert)
            .before_context(a.before)
            .after_context(a.after)
            .binary_detection(binary)
            .bom_sniffing(false)
            .build();
        Worker { searcher, cache: Cache::default(), wide: AtomicBool::new(false), pending: Vec::new(), head: Vec::new(), data: Vec::new(), bytes: 0 }
    }

    fn search(&mut self, ctx: &Ctx, name: &[u8], source: Source, ticket: Option<usize>) -> Vec<u8> {
        let a = &ctx.args;
        let mut sink = FileSink {
            ctx, name, out: Out::new(ctx), count: 0, binary: false, last_end: None, after_left: 0, piece: false,
            base_line: 0, base_byte: 0, cache: &mut self.cache,
        };
        sink.out.ticket = ticket;
        sink.out.buf = std::mem::take(&mut self.pending);
        sink.out.start = sink.out.buf.len();
        if a.align_tabs {
            sink.out.width = match &source {
                Source::File(_, m) => Some(m).filter(|m| m.is_file()).map(|m| m.len()),
                Source::Stdin => stdin_len(),
            }
            .map_or(19, |len| len.to_string().len());
        }
        self.wide.store(false, Ordering::Relaxed);
        let watch = ctx.engine.watches_ascii();
        // a small file is read whole: it may be ruled out or scanned at once
        if let Source::File(f, m) = &source {
            let fits = m.is_file() && a.max_count != Some(0);
            let scanned = fits && simple(ctx) && m.len() < 256 << 10;
            // without the text every match has, a file has no selected line
            let needle = ctx.engine.needle().filter(|_| fits && !a.invert && m.len() < 256 << 10);
            if scanned || needle.is_some() {
                self.data.clear();
                let read = (&mut &*f).read_to_end(&mut self.data);
                if read.is_ok() && needle.is_some_and(|n| n.find(&self.data).is_none()) {
                    return Self::summary(ctx, name, &mut sink, 0);
                }
                let view = View { engine: &ctx.engine, wide: &self.wide };
                let ascii_only = !watch || self.data.is_ascii();
                if scanned && read.is_ok() && ascii_only && plain_text(ctx, &self.data) && view.line_terminator().is_some() {
                    sink.out.spill = SPILL;
                    scan(view, &mut sink, &self.data);
                    let count = sink.count;
                    return Self::summary(ctx, name, &mut sink, count);
                }
                // anything else is left to the searcher, from the start
                if let Err(e) = (&mut &*f).seek(io::SeekFrom::Start(0)) {
                    turn(ctx, ticket);
                    ctx.io_error(name, &e);
                }
            }
        }
        // look at the first block to choose the matcher before compiling anything costly
        let mut read_head = 0;
        let mut engine = &ctx.engine;
        let mut head_error = None;
        if watch && a.max_count != Some(0) {
            self.head.resize(64 << 10, 0);
            let read = match &source {
                Source::File(f, _) => (&mut (&*f)).read(&mut self.head),
                Source::Stdin => io::stdin().lock().read(&mut self.head),
            };
            match read {
                Ok(n) => read_head = n,
                Err(e) => head_error = Some(e),
            }
            if !self.head[..read_head].is_ascii() {
                let large = matches!(&source, Source::File(_, m) if m.len() > 4 << 20);
                if large {
                    self.wide.store(true, Ordering::Relaxed);
                } else {
                    engine = ctx.engine.quick(a);
                }
            }
        }
        let view = View { engine, wide: &self.wide };
        // a pipe that has ended must not be read again (a terminal would wait)
        let ended = watch && read_head == 0 && head_error.is_none();
        let head: &[u8] = &self.head[..read_head];
        // `tail -f log | grep x` must show lines as they come
        let stream = match &source {
            Source::Stdin => true,
            Source::File(_, m) => !m.is_file(),
        };
        if a.line_buffered || ctx.tty {
            sink.out.spill = 1;
        } else if stream {
            sink.out.spill = 4096;
        }
        let res = if a.max_count == Some(0) {
            Ok(())
        } else {
            match source {
                Source::File(f, _) if watch => self.searcher.search_reader(view, Watch { inner: io::Cursor::new(head).chain(Rest { inner: &f, ended }), wide: &self.wide }, &mut sink),
                Source::File(f, _) => self.searcher.search_file(view, &f, &mut sink),
                Source::Stdin if watch => self.searcher.search_reader(view, Watch { inner: io::Cursor::new(head).chain(Rest { inner: io::stdin().lock(), ended }), wide: &self.wide }, &mut sink),
                Source::Stdin => self.searcher.search_reader(view, io::stdin().lock(), &mut sink),
            }
        };
        let res = match head_error {
            Some(e) => Err(e),
            None => res,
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
        if a.quiet || ctx.null_out {
            if found {
                ctx.matched.store(true, Ordering::Relaxed);
            }
            return std::mem::take(&mut sink.out.buf);
        }
        if a.files_with || a.files_without {
            if found == a.files_with {
                sink.out.colored("35", name);
                sink.out.buf.push(if a.null_name { 0 } else { b'\n' });
            }
        } else if a.count {
            if ctx.names {
                sink.out.colored("35", name);
                sink.out.colored("36", if a.null_name { b"\0" } else { b":" });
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

    /// One large file: every thread reads and searches its own part, the output
    /// is printed in the order of the parts.
    fn chunked(ctx: &Ctx, name: &[u8], file: File, len: u64, threads: usize, size: usize) {
        let a = &ctx.args;
        let parts = len.div_ceil(size as u64).max(1);
        let base = ctx.order.lock().next;
        let width = if a.align_tabs { len.to_string().len() } else { 0 };
        let total = AtomicU64::new(0);
        let binary_match = AtomicBool::new(false);
        let next = AtomicU64::new(0);
        let chain = Chain::default();
        let context = a.context && !a.count && !a.only;
        std::thread::scope(|scope| {
            for _ in 0..(threads as u64).min(parts) {
                scope.spawn(|| {
                    let mut worker = Worker::with(a, BinaryDetection::none());
                    let mut data = Vec::new();
                    loop {
                        let k = next.fetch_add(1, Ordering::Relaxed);
                        if k >= parts {
                            break;
                        }
                        // context also needs the lines around the part
                        let around = if context { (a.after + 1, a.before) } else { (0, 0) };
                        let end = if k + 1 == parts { u64::MAX } else { (k + 1) * size as u64 };
                        let part = read_part(&file, &mut data, k * size as u64, end, around).unwrap_or_else(|e| {
                            ctx.io_error(name, &e);
                            data.clear();
                            Part { at: 0, skip: 0, own: 0..0 }
                        });
                        let nul = a.binary != Binary::Text && !a.null_data && memchr::memchr(0, &data).is_some();
                        if nul {
                            data.iter_mut().filter(|b| **b == 0).for_each(|b| *b = b'\n');
                        }
                        let buf = &data[part.skip..];
                        let lines = if a.line_number { newlines(&buf[part.own.clone()]) } else { 0 };
                        // line number of the part's first line, and whether a NUL was seen by now
                        let (line, binary) = chain.pass(k, lines, nul);
                        let binary = binary && a.binary != Binary::Text;
                        let buf = Lines { data: buf, own: part.own.clone(), line, byte: part.at + part.own.start as u64, binary, width, context };
                        let done = worker.search_lines(ctx, name, &ctx.engine, buf);
                        total.fetch_add(done.count, Ordering::Relaxed);
                        if done.binary_match {
                            binary_match.store(true, Ordering::Relaxed);
                        }
                        ctx.order.finish_block(ctx, base + k as usize, done.out, done.joined);
                    }
                });
            }
        });
        Self::split_summary(ctx, name, binary_match.load(Ordering::Relaxed), total.load(Ordering::Relaxed));
    }

    /// The binary notice and the -c line of a file that was searched in parts.
    fn split_summary(ctx: &Ctx, name: &[u8], binary_match: bool, count: u64) {
        let mut cache = Cache::default();
        let mut sink = FileSink {
            ctx, name, out: Out::new(ctx), count: 0, binary: false, last_end: None, after_left: 0, piece: false,
            base_line: 0, base_byte: 0, cache: &mut cache,
        };
        if binary_match && !ctx.args.count {
            sink.binary_message();
        }
        Self::summary(ctx, name, &mut sink, count);
    }

    /// Searches a run of whole lines held in memory; the output is handed back.
    fn search_lines(&mut self, ctx: &Ctx, name: &[u8], engine: &Engine, input: Lines) -> Done {
        let a = &ctx.args;
        let Lines { data, own, line, byte, binary, width, context } = input;
        let mut sink = FileSink {
            ctx, name, out: Out::new(ctx), count: 0,
            binary: binary && a.binary == Binary::Report, last_end: None, after_left: 0, piece: true,
            base_line: line, base_byte: byte, cache: &mut self.cache,
        };
        sink.out.spill = usize::MAX;
        sink.out.width = width;
        let mut joined = false;
        if !(binary && a.binary == Binary::Skip) {
            self.wide.store(engine.watches_ascii() && !data.is_ascii(), Ordering::Relaxed);
            let view = View { engine, wide: &self.wide };
            let lines = &data[own.clone()];
            if a.count && !a.word && !a.whole_line && a.patterns.iter().any(|p| matches_every_line(p, a.syntax)) {
                sink.count = if a.invert || lines.is_empty() { 0 } else { newlines(lines) + u64::from(lines.last() != Some(&b'\n')) };
            } else if a.count && view.line_terminator().is_some() {
                sink.count = count_lines(view, lines, a.invert);
            } else if context && view.line_terminator().is_some() {
                joined = print_context(view, &mut sink, data, own, line);
            } else if view.line_terminator().is_some() && simple(ctx) && !sink.binary && a.max_count.is_none() && plain_text(ctx, lines) {
                scan(view, &mut sink, lines);
            } else {
                // the sink never fails and the data is in memory
                let _ = self.searcher.search_slice(view, lines, &mut sink);
            }
        }
        Done {
            count: sink.count,
            binary_match: sink.binary && sink.count > 0,
            out: std::mem::take(&mut sink.out.buf),
            joined,
        }
    }

    /// A pipe: this thread reads it in blocks of whole lines; once there is a lot
    /// of it, other threads search the blocks. Nothing waits for more input.
    fn stream(&mut self, ctx: &Ctx, name: &[u8]) {
        let a = &ctx.args;
        let width = if a.align_tabs { 19 } else { 0 };
        let base = ctx.order.lock().next;
        let total = AtomicU64::new(0);
        let binary_match = AtomicBool::new(false);
        let (send, recv) = sync_channel::<Block>(8);
        let recv = Mutex::new(recv);
        // searched buffers come back to be filled again
        let (give_back, spare) = std::sync::mpsc::channel::<Vec<u8>>();
        let done = |worker: &mut Worker, engine: &Engine, b: &Block| {
            let len = b.data.len();
            let lines = Lines { data: &b.data, own: 0..len, line: b.line, byte: b.byte, binary: b.binary, width, context: false };
            let done = worker.search_lines(ctx, name, engine, lines);
            total.fetch_add(done.count, Ordering::Relaxed);
            if done.binary_match {
                binary_match.store(true, Ordering::Relaxed);
            }
            ctx.order.finish(ctx, base + b.index, done.out);
        };
        std::thread::scope(|scope| {
            let (done, recv) = (&done, &recv);
            let mut input = Pipe::default();
            let (mut index, mut line, mut byte, mut binary) = (0, 0u64, 0u64, false);
            let mut threads = 0;
            loop {
                let mut data = spare.try_recv().unwrap_or_default();
                if let Err(e) = input.fill(&mut data) {
                    ctx.io_error(name, &e);
                }
                if data.is_empty() {
                    break;
                }
                let bytes = data.len() as u64;
                if a.binary != Binary::Text && memchr::memchr(0, &data).is_some() {
                    binary = true;
                    data.iter_mut().filter(|b| **b == 0).for_each(|b| *b = b'\n');
                }
                let lines = if a.line_number { newlines(&data) } else { 0 };
                let block = Block { index, data, line, byte, binary: binary && a.binary != Binary::Text };
                index += 1;
                line += lines;
                byte += bytes;
                if threads == 0 && byte > INLINE {
                    threads = std::thread::available_parallelism().map_or(1, |n| n.get()).min(16);
                    if a.threads > 0 {
                        threads = a.threads.min(256);
                    }
                    if threads > 1 {
                        for _ in 0..threads {
                            let give_back = give_back.clone();
                            scope.spawn(move || {
                                let mut worker = Worker::with(a, BinaryDetection::none());
                                loop {
                                    let got = recv.lock().unwrap_or_else(|p| p.into_inner()).recv();
                                    let Ok(b) = got else { break };
                                    done(&mut worker, &ctx.engine, &b);
                                    let _ = give_back.send(b.data);
                                }
                            });
                        }
                    }
                }
                if threads > 1 {
                    let _ = send.send(block);
                } else {
                    // little input: compile as little as possible
                    let small = ctx.engine.watches_ascii() && byte <= INLINE && !block.data.is_ascii();
                    let engine = if small { ctx.engine.quick(a) } else { &ctx.engine };
                    done(self, engine, &block);
                }
                if ctx.args.quiet && ctx.matched.load(Ordering::Relaxed) {
                    break;
                }
            }
            drop(send);
        });
        Self::split_summary(ctx, name, binary_match.load(Ordering::Relaxed), total.load(Ordering::Relaxed));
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
        // opening a pipe would block, so look before opening
        if listed && ctx.args.skip_devices && std::fs::metadata(path).is_ok_and(|m| !m.is_file() && !m.is_dir()) {
            return Vec::new();
        }
        let file = match open_file(path) {
            Ok(f) => f,
            Err(e) => {
                self.turn_and_flush(ctx, ticket);
                ctx.io_error(display, &e);
                return Vec::new();
            }
        };
        let meta = match file.metadata() {
            Ok(m) => {
                if m.is_dir() {
                    self.turn_and_flush(ctx, ticket);
                    ctx.error(display, "Is a directory");
                    return Vec::new();
                }
                if !listed && !m.is_file() {
                    return Vec::new();
                }
                self.bytes += m.len();
                let same = ctx.stdout_id == Some((m.dev(), m.ino()));
                if same && !ctx.args.quiet && !ctx.args.count {
                    self.turn_and_flush(ctx, ticket);
                    ctx.error(display, "input file is also the output");
                    return Vec::new();
                }
                if let Some((threads, size)) = ctx.chunks {
                    let big = if test_chunk().is_some() { size as u64 } else { BIG };
                    if listed && ticket.is_none() && !same && m.is_file() && m.len() >= big {
                        Self::chunked(ctx, display, file, m.len(), threads, size);
                        return Vec::new();
                    }
                }
                m
            }
            Err(e) => {
                self.turn_and_flush(ctx, ticket);
                ctx.io_error(display, &e);
                return Vec::new();
            }
        };
        self.search(ctx, display, Source::File(file, meta), ticket)
    }
}

enum Source {
    /// an open file and its size and kind, looked up once
    File(File, std::fs::Metadata),
    Stdin,
}

/// `File::open` without the extra call musl makes to set close-on-exec.
fn open_file(path: &Path) -> io::Result<File> {
    use std::os::fd::FromRawFd;
    use std::os::unix::ffi::OsStrExt;
    let name = std::ffi::CString::new(path.as_os_str().as_bytes())?;
    let flags = libc::O_RDONLY | libc::O_CLOEXEC | libc::O_LARGEFILE | libc::O_NOCTTY;
    loop {
        let fd = unsafe { libc::syscall(libc::SYS_openat, libc::AT_FDCWD, name.as_ptr(), flags) };
        if fd >= 0 {
            return Ok(unsafe { File::from_raw_fd(fd as i32) });
        }
        let e = io::Error::last_os_error();
        if e.kind() != io::ErrorKind::Interrupted {
            return Err(e);
        }
    }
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
    if paths.iter().take(8).any(|p| on_nfs(p)) {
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
        started: bool,
        /// runs a job here; true once there was enough work to start the threads
        inline: &'a mut dyn FnMut(Job) -> bool,
        start: &'a mut dyn FnMut(),
        ticket: usize,
        batch: Vec<PathBuf>,
        size: usize,
        above: Vec<(u64, u64)>,
    }
    impl Lister<'_> {
        fn queue(&mut self, job: Job) {
            if self.started {
                let _ = self.send.send(job);
            } else if (self.inline)(job) {
                self.started = true;
                (self.start)();
            }
        }

        fn hand_out(&mut self) {
            if !self.batch.is_empty() {
                let files = std::mem::take(&mut self.batch);
                self.queue(Job::Files(self.ticket, files));
                self.ticket += 1;
            }
        }

        fn fail(&mut self, path: &Path, text: String) {
            self.hand_out();
            self.queue(Job::Fail(self.ticket, path.to_path_buf(), text));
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

    let (send, recv) = sync_channel::<Job>((threads * 4).max(8));
    let recv = Mutex::new(recv);
    let base = ctx.order.lock().next;
    let run = move |worker: &mut Worker, job: Job| match job {
        Job::Files(t, paths) => {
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
        Job::Fail(t, path, text) => {
            ctx.order.wait(t);
            ctx.error(display_of(&path, implicit), &text);
            ctx.order.finish(ctx, t, Vec::new());
        }
    };
    std::thread::scope(|scope| {
        let recv = &recv;
        let mut start = || {
            for _ in 0..threads {
                scope.spawn(move || {
                    let mut worker = Worker::new(&ctx.args);
                    loop {
                        let job = recv.lock().unwrap_or_else(|p| p.into_inner()).recv();
                        let Ok(job) = job else { break };
                        run(&mut worker, job);
                    }
                });
            }
        };
        // "--" between files needs one block per file
        let size = if ctx.args.context { 1 } else { 64 };
        let nfs = on_nfs(root.as_os_str());
        if nfs {
            start();
        }
        let mut worker = Worker::new(&ctx.args);
        let mut inline = |job| {
            run(&mut worker, job);
            worker.bytes >= INLINE
        };
        let mut lister = Lister {
            ctx, send, started: nfs, inline: &mut inline, start: &mut start,
            ticket: base, batch: Vec::new(), size, above: Vec::new(),
        };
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
fn stdout_was_closed() -> bool {
    stdout_is_null() && unsafe { libc::fcntl(1, libc::F_GETFL) } & libc::O_ACCMODE == libc::O_RDWR
}

fn stdin_len() -> Option<u64> {
    let mut st: libc::stat = unsafe { std::mem::zeroed() };
    (unsafe { libc::fstat(0, &mut st) } == 0 && st.st_mode & libc::S_IFMT == libc::S_IFREG).then(|| st.st_size as u64)
}

/// How the grep of this system behaves, without running it:
/// (binary matches go to stdout, warns about `*` at the start).
fn system_grep() -> (bool, bool) {
    let text = std::fs::read_to_string("/etc/os-release").unwrap_or_default();
    let value = |key: &str| {
        text.lines()
            .find_map(|l| l.strip_prefix(key)?.strip_prefix('='))
            .map(|v| v.trim_matches('"').to_string())
            .unwrap_or_default()
    };
    let redhat = format!("{} {}", value("ID"), value("ID_LIKE")).contains("rhel")
        || (text.is_empty() && Path::new("/etc/redhat-release").exists());
    let major: u32 = value("VERSION_ID").split('.').next().and_then(|v| v.parse().ok()).unwrap_or(6);
    (redhat && major < 9, !redhat || major >= 10)
}

pub fn run(mut args: Args) -> Result<i32, String> {
    // `grep -v ''` selects nothing and reads nothing
    if args.invert && !args.word && !args.whole_line && args.syntax != Syntax::Perl && args.patterns.iter().any(|p| p.is_empty()) {
        return Ok(1);
    }
    let closed = stdout_was_closed();
    CLOSED.store(closed, Ordering::Relaxed);
    let null_out = !closed && stdout_is_null();
    let color = match args.color {
        Color::Always => true,
        Color::Never => false,
        Color::Auto => io::stdout().is_terminal() && std::env::var_os("TERM").is_some_and(|t| t != "dumb"),
    };
    let positions = args.only || color;
    // only the ERE warning needs to know the system, and only for such patterns
    let odd = args.patterns.iter().any(|p| p.contains(['*', '+', '?', '{']));
    let engine = Engine::build(&args, positions, odd && system_grep().1)?;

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
    // context across parts is only done for the line-at-once matcher
    let splittable = !((args.context && (args.only || !engine.line_at_once())) || args.quiet || args.files_with || args.files_without || args.line_buffered)
        && args.max_count.is_none()
        && !args.null_data
        && !null_out
        && !io::stdout().is_terminal();
    // asking how many CPUs there are costs time, so only when it matters
    let big = test_chunk().map_or(BIG, |n| n as u64);
    let need = args.recursive
        || paths.len() > 1
        || (splittable && std::fs::metadata(&paths[0]).is_ok_and(|m| m.is_file() && m.len() >= big));
    let n = if need { threads(&args, &paths) } else { 1 };
    let chunks = (n > 1 && splittable).then(|| (n, test_chunk().unwrap_or(PIECE)));
    let ctx = Ctx {
        chunks,
        include: globs(&args.include)?,
        exclude: globs(&args.exclude)?,
        exclude_dir: globs(&args.exclude_dir)?,
        utf8: crate::engine::locale_is_unicode() && args.binary == Binary::Report && !args.null_data,
        args,
        engine,
        null_out,
        color,
        names,
        stdout_id,
        tty: io::stdout().is_terminal(),
        out: Mutex::new(false),
        order: Order::default(),
        old_grep: OnceLock::new(),
        matched: AtomicBool::new(false),
        errored: AtomicBool::new(false),
    };
    let stop = || ctx.args.quiet && ctx.matched.load(Ordering::Relaxed);
    // Several plain files (`grep x *.log`) are read in parallel, printed in order.
    let next = AtomicUsize::new(0);
    let plain = |p: &OsString| p != "-" && !Path::new(p).is_dir();
    let mut start = 0;
    let mut worker = Worker::new(&ctx.args);
    // starting threads costs more than searching a little; on NFS the waiting is what counts
    let mut enough = None;
    // operands up to here are plain files (looked at once, not for every operand)
    let mut end = 0;
    while start < paths.len() && !stop() {
        if n > 1 && start >= end {
            end = start + paths[start..].iter().take_while(|p| plain(p)).count();
        }
        let threshold = *enough.get_or_insert_with(|| if n > 1 && on_nfs(&paths[start]) { 0 } else { INLINE });
        if n > 1 && end > start + 1 && worker.bytes >= threshold {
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
        if p == "-" && !implicit {
            let piped = widen_pipe();
            if piped && splittable && !ctx.args.context && ctx.args.sort == false {
                let label = ctx.args.label.clone();
                worker.stream(&ctx, label.as_bytes());
                continue;
            }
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
            if !ctx.args.skip_dirs {
                ctx.error(p.as_bytes(), "Is a directory");
            }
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
