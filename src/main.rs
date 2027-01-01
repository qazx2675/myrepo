//! rgrep: grep/egrep-compatible parallel search without an index.

mod alloc;
mod args;
mod engine;
mod ere;
mod link;
mod search;

use std::path::Path;
use std::process::exit;

use args::Name;

fn fail(name: Name, why: &str) -> ! {
    match (why, name) {
        ("Usage", Name::Rgrep) => eprintln!("{}", args::USAGE),
        ("Usage", _) => {
            let who = match name {
                Name::Egrep => "egrep",
                Name::Fgrep => "fgrep",
                _ => "grep",
            };
            eprintln!("Usage: {who} [OPTION]... PATTERNS [FILE]...\nTry '{who} --help' for more information.");
        }
        (_, Name::Rgrep) => eprintln!("rgrep: {why}"),
        _ => {
            eprintln!("grep: {why}");
            if why.starts_with("unrecognized option") || why.starts_with("option") || why.starts_with("invalid option") {
                eprintln!("Usage: grep [OPTION]... PATTERNS [FILE]...\nTry 'grep --help' for more information.");
            }
        }
    }
    exit(2);
}

/// musl's allocator takes one lock for all threads; see `alloc`.
#[global_allocator]
static ALLOCATOR: alloc::Cached = alloc::Cached;

fn main() {
    let mut argv: Vec<_> = std::env::args_os().collect();
    let name = argv.first().map_or(Name::Rgrep, |a| Name::from_argv0(a));
    if !argv.is_empty() {
        argv.remove(0);
    }

    if name == Name::Rgrep && argv.first().is_some_and(|a| a == "--link" || a == "--unlink") {
        let dir = argv.get(1).cloned().unwrap_or_else(|| "/usr/local/bin".into());
        if let Err(e) = link::link(Path::new(&dir), argv[0] == "--unlink") {
            eprintln!("rgrep: {e}");
            exit(2);
        }
        return;
    }

    // `rgrep ... | head` must end quietly, like grep.
    unsafe { libc::signal(libc::SIGPIPE, libc::SIG_DFL) };

    let args = match args::parse(name, argv) {
        Ok(args::Parsed::Run(a)) => *a,
        Ok(args::Parsed::Help) => {
            println!("{}", args::USAGE);
            return;
        }
        Ok(args::Parsed::Version) => {
            match name {
                Name::Rgrep => println!("rgrep {}", env!("CARGO_PKG_VERSION")),
                _ => println!("grep (rgrep {}, GNU grep compatible)", env!("CARGO_PKG_VERSION")),
            }
            return;
        }
        Err(e) => fail(name, &e),
    };
    match search::run(args) {
        Ok(code) => exit(code),
        Err(e) => fail(name, &e),
    }
}
