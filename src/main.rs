//! rgrep: grep/egrep-compatible parallel search without an index.

mod args;
mod ere;
mod fallback;
mod search;

use std::ffi::OsString;
use std::path::Path;
use std::process::exit;

use args::Name;

/// Something rgrep does not do: let the real grep handle the same command line.
fn give_up(name: Name, argv: &[OsString], why: &str) -> ! {
    let failed = fallback::exec(name, argv);
    if why == "Usage" {
        eprintln!("{}", args::USAGE);
    } else {
        eprintln!("rgrep: {why}");
    }
    if let Some(e) = failed {
        eprintln!("rgrep: 원래 grep 실행 실패: {e}");
    }
    exit(2);
}

fn main() {
    let mut argv: Vec<_> = std::env::args_os().collect();
    let name = argv.first().map_or(Name::Rgrep, |a| Name::from_argv0(a));
    if !argv.is_empty() {
        argv.remove(0);
    }

    if name == Name::Rgrep && argv.first().is_some_and(|a| a == "--link" || a == "--unlink") {
        let dir = argv.get(1).cloned().unwrap_or_else(|| "/usr/local/bin".into());
        if let Err(e) = fallback::link(Path::new(&dir), argv[0] == "--unlink") {
            eprintln!("rgrep: {e}");
            exit(2);
        }
        return;
    }

    // `rgrep ... | head` must end quietly, like grep.
    unsafe { libc::signal(libc::SIGPIPE, libc::SIG_DFL) };

    let args = match args::parse(name, argv.clone()) {
        Ok(args::Parsed::Run(a)) => *a,
        Ok(args::Parsed::Help) => {
            println!("{}", args::USAGE);
            return;
        }
        Ok(args::Parsed::Version) => {
            println!("rgrep {}", env!("CARGO_PKG_VERSION"));
            return;
        }
        Err(e) => give_up(name, &argv, &e),
    };
    // where rgrep cannot be faster, the original grep does the job
    let closed = search::stdout_was_closed();
    let args = if closed || search::leave_to_grep(&args) {
        if closed {
            // hand the closed descriptor on, so that grep reports the write error
            unsafe { libc::close(1) };
        }
        // returns only if there is no grep to run
        let _ = fallback::exec(name, &argv);
        args
    } else {
        args
    };
    match search::run(args) {
        Ok(code) => exit(code),
        Err(e) => give_up(name, &argv, &e),
    }
}
