//! Command line in the shape of GNU egrep.

use std::ffi::OsString;
use std::io::Read;
use std::os::unix::ffi::{OsStrExt, OsStringExt};

#[derive(Clone, Copy, PartialEq, Debug)]
pub enum Binary { Report, Skip, Text }

/// Regex dialect.
#[derive(Clone, Copy, PartialEq, Debug)]
pub enum Syntax { Basic, Extended, Fixed, Perl }

/// Which command we were started as: `grep` and `egrep` behave like the original.
#[derive(Clone, Copy, PartialEq, Debug)]
pub enum Name { Rgrep, Grep, Egrep, Fgrep }

impl Name {
    pub fn from_argv0(argv0: &std::ffi::OsStr) -> Name {
        match std::path::Path::new(argv0).file_name().and_then(|n| n.to_str()) {
            Some("grep") => Name::Grep,
            Some("egrep") => Name::Egrep,
            Some("fgrep") => Name::Fgrep,
            _ => Name::Rgrep,
        }
    }

    pub fn syntax(self) -> Syntax {
        match self {
            Name::Grep => Syntax::Basic,
            Name::Rgrep | Name::Egrep => Syntax::Extended,
            Name::Fgrep => Syntax::Fixed,
        }
    }
}

#[derive(Clone, Copy, PartialEq)]
pub enum Color { Auto, Always, Never }

pub struct Args {
    pub name: Name,
    pub syntax: Syntax,
    pub patterns: Vec<String>,
    pub paths: Vec<OsString>,
    pub recursive: bool,
    pub follow: bool,
    pub ignore_case: bool,
    pub invert: bool,
    pub line_number: bool,
    pub byte_offset: bool,
    pub word: bool,
    pub whole_line: bool,
    pub only: bool,
    pub files_with: bool,
    pub files_without: bool,
    pub count: bool,
    pub with_name: Option<bool>,
    pub quiet: bool,
    pub no_messages: bool,
    pub before: usize,
    pub after: usize,
    pub context: bool,
    pub max_count: Option<u64>,
    pub binary: Binary,
    pub include: Vec<String>,
    pub exclude: Vec<String>,
    pub exclude_dir: Vec<String>,
    pub color: Color,
    pub sort: bool,
    pub line_buffered: bool,
    pub threads: usize,
    pub label: String,
    /// patterns and input are plain bytes (C locale, or a pattern that is not UTF-8);
    /// every pattern char then stands for one byte
    pub bytes: bool,
    /// -z: records end with NUL
    pub null_data: bool,
    /// -Z: a NUL follows file names
    pub null_name: bool,
    /// -T
    pub align_tabs: bool,
    pub group_separator: Option<Vec<u8>>,
    pub skip_dirs: bool,
    pub skip_devices: bool,
}

pub const USAGE: &str = "rgrep - 색인 없이 여러 파일을 동시에 읽는 grep·egrep 대체 도구

사용법: rgrep [옵션] <패턴> [파일...]          (옵션은 egrep 과 같음)
폴더 전체:  rgrep -r [옵션] <패턴> [폴더...]   (폴더를 안 쓰면 현재 폴더)
표준 입력:  명령 | rgrep [옵션] <패턴>
링크 걸기:  rgrep --link [폴더]                (grep·egrep 이름으로, 기본 /usr/local/bin)

  예) rgrep -rn 'error|fail' /var/log
      rgrep -ri --include='*.conf' timeout /etc
      rgrep -j 16 -r 'Xid' /user/계정/log

[옵션 표]
  옵션                   기본값        설명
  ---------------------  ------------  ------------------------------------------
  -r, -R                 false         하위 폴더까지 (-R 은 링크도 따라감)
  -i                     false         대소문자 무시
  -v                     false         맞지 않는 줄
  -n / -b                false         줄 번호 / 바이트 위치
  -w / -x                false         낱말 단위 / 줄 전체
  -F / -E / -G           -E            글자 그대로 / 확장 / 기본 정규식
  -o                     false         맞은 부분만
  -l / -L                false         맞은 / 안 맞은 파일 이름만
  -c                     false         파일별 건수
  -h / -H                (자동)        파일 이름 숨김 / 표시
  -q / -s                false         출력 없음 / 오류 메시지 숨김
  -A N, -B N, -C N       0             뒤 / 앞 / 앞뒤 N 줄
  -m N                   (없음)        파일당 최대 N 줄
  -e <패턴> / -f <파일>  (없음)        패턴 여러 개 / 파일에서 읽기
  -a / -I                (알림)        바이너리를 글자로 / 건너뜀
  --include=GLOB         (없음)        이 이름의 파일만
  --exclude=GLOB         (없음)        이 이름의 파일 제외
  --exclude-dir=GLOB     (없음)        이 이름의 폴더 제외
  --color[=WHEN]         never         auto|always|never
  -j N                   NFS 8, 그 외  동시에 읽는 파일 수 (환경변수 RGREP_JOBS 도 가능)
                         CPU 수
  --sort                 false         파일 이름 순서로 출력 (한 개씩 읽어 느림)
  --link / --unlink      -             grep·egrep 링크 만들기 / 지우기
  -V, --version          -             버전

grep·egrep 이름으로 실행하면 그 문법과 동작을 따릅니다 (-h 도 원래 뜻).
원래 grep 은 실행하지 않습니다. -P 와 역참조도 직접 처리합니다.";

fn s(v: &OsString) -> Result<String, String> {
    v.to_str().map(str::to_owned).ok_or_else(|| "pattern is not valid UTF-8".to_string())
}

/// The word of -d / -D: "skip" or one of `other`.
fn action(v: &OsString, option: &str, other: &[&'static str]) -> Result<&'static str, String> {
    if v == "skip" {
        return Ok("skip");
    }
    other
        .iter()
        .find(|o| v == **o)
        .copied()
        .ok_or_else(|| format!("invalid argument '{}' for '{option}'", v.to_string_lossy()))
}

fn num(v: &str, what: &str) -> Result<usize, String> {
    v.parse().map_err(|_| format!("{v}: invalid {what}"))
}

fn add_patterns(out: &mut Vec<Vec<u8>>, text: &[u8]) {
    out.extend(text.split(|&b| b == b'\n').map(<[u8]>::to_vec));
}

fn locale_is_utf8() -> bool {
    for key in ["LC_ALL", "LC_CTYPE", "LANG"] {
        if let Some(v) = std::env::var_os(key) {
            if !v.is_empty() {
                let v = v.to_string_lossy().to_ascii_lowercase();
                return v.contains("utf-8") || v.contains("utf8");
            }
        }
    }
    false
}

fn read_input(name: &OsString) -> Result<Vec<u8>, String> {
    let mut data = Vec::new();
    let res = if name == "-" {
        std::io::stdin().lock().read_to_end(&mut data)
    } else {
        std::fs::File::open(name).and_then(|mut f| f.read_to_end(&mut data))
    };
    res.map_err(|e| {
        let text = e.to_string();
        format!("{}: {}", name.to_string_lossy(), text.split(" (os error").next().unwrap_or(&text))
    })?;
    Ok(data)
}

fn read_pattern_file(out: &mut Vec<Vec<u8>>, name: &OsString) -> Result<(), String> {
    let data = read_input(name)?;
    if !data.is_empty() {
        add_patterns(out, data.strip_suffix(b"\n").unwrap_or(&data));
    }
    Ok(())
}

const LONG: &[&str] = &[
    "after-context", "basic-regexp", "before-context", "binary", "binary-files", "byte-offset", "color",
    "colour", "context", "count", "dereference-recursive", "devices", "directories",
    "extended-regexp", "exclude", "exclude-from", "exclude-dir", "file", "files-with-matches",
    "files-without-match", "fixed-strings", "group-separator", "help", "ignore-case", "include",
    "initial-tab", "invert-match", "label", "line-buffered", "line-number", "line-regexp", "max-count",
    "no-filename", "no-group-separator", "no-ignore-case", "no-messages", "null", "null-data",
    "only-matching", "perl-regexp", "quiet", "recursive", "regexp", "silent", "sort", "text", "threads",
    "unix-byte-offsets", "version", "with-filename", "word-regexp",
];

/// Like getopt_long: any unambiguous beginning of a long option is that option.
fn long_name(given: String) -> Result<String, String> {
    if LONG.contains(&given.as_str()) {
        return Ok(given);
    }
    let found: Vec<&&str> = LONG.iter().filter(|n| n.starts_with(&given)).collect();
    match found[..] {
        [one] => Ok((*one).to_string()),
        _ if found.iter().all(|n| **n == "color" || **n == "colour") && !found.is_empty() => Ok("color".to_string()),
        [] => Err(format!("unrecognized option '--{given}'")),
        _ => {
            let all: String = found.iter().map(|n| format!(" '--{n}'")).collect();
            Err(format!("option '--{given}' is ambiguous; possibilities:{all}"))
        }
    }
}

pub enum Parsed { Run(Box<Args>), Help, Version }

pub fn parse(who: Name, argv: Vec<OsString>) -> Result<Parsed, String> {
    // `-h` is "no file name" in egrep; alone it can only be a call for help
    if who == Name::Rgrep && argv.len() == 1 && argv[0] == "-h" {
        return Ok(Parsed::Help);
    }
    let mut chosen: Option<Syntax> = (who == Name::Egrep).then_some(Syntax::Extended);
    if who == Name::Fgrep {
        chosen = Some(Syntax::Fixed);
    }
    // grep refuses two different matchers; rgrep alone lets the last one win
    let mut choose = |new: Syntax| -> Result<(), String> {
        if who != Name::Rgrep && chosen.is_some_and(|old| old != new) {
            return Err("conflicting matchers specified".into());
        }
        chosen = Some(new);
        Ok(())
    };
    let mut a = Args {
        name: who, syntax: who.syntax(), patterns: Vec::new(), paths: Vec::new(), recursive: false, follow: false,
        ignore_case: false, invert: false, line_number: false, byte_offset: false, word: false,
        whole_line: false, only: false, files_with: false, files_without: false,
        count: false, line_buffered: false, with_name: None, quiet: false, no_messages: false, before: 0, after: 0,
        context: false, max_count: None, binary: Binary::Report, include: Vec::new(),
        exclude: Vec::new(), exclude_dir: Vec::new(), color: Color::Never, sort: false,
        threads: 0, label: "(standard input)".into(), bytes: false, null_data: false, null_name: false,
        align_tabs: false, group_separator: Some(b"--".to_vec()), skip_dirs: false, skip_devices: false,
    };
    let mut have_pattern = false;
    let mut patterns = Vec::new();
    let mut rest = Vec::new();
    let mut it = argv.into_iter();
    let (mut before, mut after, mut both) = (None, None, None);

    while let Some(arg) = it.next() {
        let b = arg.as_bytes();
        if b == b"--" {
            rest.extend(it.by_ref());
            break;
        }
        if b.len() < 2 || b[0] != b'-' {
            rest.push(arg);
            continue;
        }
        if b[1] == b'-' {
            let (name, attached) = match b.iter().position(|&x| x == b'=') {
                Some(p) => (
                    String::from_utf8_lossy(&b[2..p]).into_owned(),
                    Some(OsString::from_vec(b[p + 1..].to_vec())),
                ),
                None => (String::from_utf8_lossy(&b[2..]).into_owned(), None),
            };
            let name = long_name(name)?;
            let mut val = || -> Result<OsString, String> {
                match attached.clone() {
                    Some(v) => Ok(v),
                    None => it.next().ok_or_else(|| format!("option --{name} requires an argument")),
                }
            };
            match name.as_str() {
                "recursive" => a.recursive = true,
                "dereference-recursive" => { a.recursive = true; a.follow = true; }
                "ignore-case" => a.ignore_case = true,
                "no-ignore-case" => a.ignore_case = false,
                "invert-match" => a.invert = true,
                "line-number" => a.line_number = true,
                "byte-offset" => a.byte_offset = true,
                "word-regexp" => a.word = true,
                "line-regexp" => a.whole_line = true,
                "fixed-strings" => choose(Syntax::Fixed)?,
                "extended-regexp" => choose(Syntax::Extended)?,
                "basic-regexp" => choose(Syntax::Basic)?,
                "only-matching" => a.only = true,
                "files-with-matches" => (a.files_with, a.files_without) = (true, false),
                "files-without-match" => (a.files_with, a.files_without) = (false, true),
                "count" => a.count = true,
                "with-filename" => a.with_name = Some(true),
                "no-filename" => a.with_name = Some(false),
                "quiet" | "silent" => a.quiet = true,
                "no-messages" => a.no_messages = true,
                "text" => a.binary = Binary::Text,
                "line-buffered" => a.line_buffered = true,
                "sort" => a.sort = true,
                "help" => return Ok(Parsed::Help),
                "version" => return Ok(Parsed::Version),
                "perl-regexp" => choose(Syntax::Perl)?,
                "null-data" => a.null_data = true,
                "null" => a.null_name = true,
                "initial-tab" => a.align_tabs = true,
                "binary" | "unix-byte-offsets" => {}
                "no-group-separator" => a.group_separator = None,
                "group-separator" => a.group_separator = Some(val()?.into_vec()),
                "devices" => a.skip_devices = action(&val()?, "--devices", &["read"])? == "skip",
                "exclude-from" => {
                    let data = read_input(&val()?)?;
                    a.exclude.extend(data.split(|&b| b == b'\n').filter(|l| !l.is_empty()).map(|l| String::from_utf8_lossy(l).into_owned()));
                }
                "color" | "colour" => {
                    a.color = match attached.as_ref().map(|v| v.to_string_lossy().into_owned()).as_deref() {
                        None | Some("auto") => Color::Auto,
                        Some("always") => Color::Always,
                        Some("never") => Color::Never,
                        Some(v) => return Err(format!("invalid --color value: {v}")),
                    }
                }
                "regexp" => { add_patterns(&mut patterns, val()?.as_bytes()); have_pattern = true; }
                "file" => { read_pattern_file(&mut patterns, &val()?)?; have_pattern = true; }
                "after-context" => after = Some(num(&s(&val()?)?, "context length argument")?),
                "before-context" => before = Some(num(&s(&val()?)?, "context length argument")?),
                "context" => both = Some(num(&s(&val()?)?, "context length argument")?),
                "max-count" => a.max_count = Some(num(&s(&val()?)?, "max count")? as u64),
                "include" => a.include.push(s(&val()?)?),
                "exclude" => a.exclude.push(s(&val()?)?),
                "exclude-dir" => a.exclude_dir.push(s(&val()?)?.trim_end_matches('/').to_string()),
                "label" => a.label = s(&val()?)?,
                "threads" => a.threads = num(&s(&val()?)?, "thread count")?,
                "binary-files" => {
                    a.binary = match s(&val()?)?.as_str() {
                        "binary" => Binary::Report,
                        "text" => Binary::Text,
                        "without-match" => Binary::Skip,
                        v => return Err(format!("unknown binary-files type: {v}")),
                    }
                }
                "directories" => match action(&val()?, "--directories", &["read", "recurse"])? {
                    "recurse" => a.recursive = true,
                    v => a.skip_dirs = v == "skip",
                },
                _ => return Err(format!("unrecognized option '--{name}'")),
            }
            continue;
        }
        // short options, possibly bundled; -NUM is context
        let mut k = 1;
        while k < b.len() {
            let c = b[k];
            k += 1;
            if c.is_ascii_digit() {
                let mut n = (c - b'0') as usize;
                while k < b.len() && b[k].is_ascii_digit() {
                    n = n.saturating_mul(10) + (b[k] - b'0') as usize;
                    k += 1;
                }
                both = Some(n);
                continue;
            }
            if b"efABCmdDj".contains(&c) {
                let v = if k < b.len() {
                    OsString::from_vec(b[k..].to_vec())
                } else {
                    it.next().ok_or_else(|| format!("option requires an argument -- '{}'", c as char))?
                };
                k = b.len();
                match c {
                    b'e' => { add_patterns(&mut patterns, v.as_bytes()); have_pattern = true; }
                    b'f' => { read_pattern_file(&mut patterns, &v)?; have_pattern = true; }
                    b'A' => after = Some(num(&s(&v)?, "context length argument")?),
                    b'B' => before = Some(num(&s(&v)?, "context length argument")?),
                    b'C' => both = Some(num(&s(&v)?, "context length argument")?),
                    b'm' => a.max_count = Some(num(&s(&v)?, "max count")? as u64),
                    b'd' => match action(&v, "--directories", &["read", "recurse"])? {
                        "recurse" => a.recursive = true,
                        x => a.skip_dirs = x == "skip",
                    },
                    b'D' => a.skip_devices = action(&v, "--devices", &["read"])? == "skip",
                    _ => a.threads = num(&s(&v)?, "thread count")?,
                }
                continue;
            }
            match c {
                b'r' => a.recursive = true,
                b'R' => { a.recursive = true; a.follow = true; }
                b'i' | b'y' => a.ignore_case = true,
                b'v' => a.invert = true,
                b'n' => a.line_number = true,
                b'b' => a.byte_offset = true,
                b'w' => a.word = true,
                b'x' => a.whole_line = true,
                b'F' => choose(Syntax::Fixed)?,
                b'E' => choose(Syntax::Extended)?,
                b'G' => choose(Syntax::Basic)?,
                b'o' => a.only = true,
                b'l' => (a.files_with, a.files_without) = (true, false),
                b'L' => (a.files_with, a.files_without) = (false, true),
                b'c' => a.count = true,
                b'H' => a.with_name = Some(true),
                b'h' => a.with_name = Some(false),
                b'q' => a.quiet = true,
                b's' => a.no_messages = true,
                b'a' => a.binary = Binary::Text,
                b'I' => a.binary = Binary::Skip,
                b'P' => choose(Syntax::Perl)?,
                b'z' => a.null_data = true,
                b'Z' => a.null_name = true,
                b'T' => a.align_tabs = true,
                b'U' | b'u' => {}
                b'V' => return Ok(Parsed::Version),
                _ => return Err(format!("invalid option -- '{}'", c as char)),
            }
        }
    }

    if a.threads == 0 {
        if let Some(v) = std::env::var_os("RGREP_JOBS").filter(|v| !v.is_empty()) {
            a.threads = num(&v.to_string_lossy(), "RGREP_JOBS value")?;
        }
    }
    let mut rest = rest.into_iter();
    a.syntax = chosen.unwrap_or(who.syntax());
    if !have_pattern {
        let p = rest.next().ok_or_else(|| "Usage".to_string())?;
        add_patterns(&mut patterns, p.as_bytes());
    }
    a.paths = rest.collect();
    a.bytes = !locale_is_utf8() || patterns.iter().any(|p| std::str::from_utf8(p).is_err());
    a.patterns = patterns
        .into_iter()
        .map(|p| match (a.bytes, String::from_utf8(p)) {
            (false, Ok(p)) => p,
            (_, Ok(p)) => p.into_bytes().into_iter().map(char::from).collect(),
            (_, Err(e)) => e.into_bytes().into_iter().map(char::from).collect(),
        })
        .collect();
    a.context = before.or(after).or(both).is_some();
    a.before = before.or(both).unwrap_or(0);
    a.after = after.or(both).unwrap_or(0);
    Ok(Parsed::Run(Box::new(a)))
}
