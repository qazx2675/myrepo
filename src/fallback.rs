//! The original GNU grep: used for what rgrep does not do itself, and for `--link`.

use std::ffi::OsString;
use std::os::unix::process::CommandExt;
use std::path::{Path, PathBuf};
use std::process::Command;

use crate::args::Name;

const GUARD: &str = "RGREP_FALLBACK";

/// A grep that is not this program (a link or copy of rgrep is skipped).
fn real_grep() -> Option<PathBuf> {
    let me = std::env::current_exe().ok().and_then(|p| p.canonicalize().ok());
    std::env::var_os("RGREP_REAL_GREP")
        .map(PathBuf::from)
        .into_iter()
        .chain(["/usr/bin/grep", "/bin/grep", "/usr/bin/grep.real"].map(PathBuf::from))
        .find(|p| p.canonicalize().is_ok_and(|c| Some(c) != me))
}

/// Replaces this process with the real grep. Returns only when that fails.
pub fn exec(name: Name, argv: &[OsString]) -> Option<String> {
    if std::env::var_os(GUARD).is_some() {
        return None;
    }
    let grep = real_grep()?;
    let mut cmd = Command::new(grep);
    cmd.arg0("grep").env(GUARD, "1");
    let explicit = argv.iter().take_while(|a| *a != "--").any(|a| {
        let s = a.to_string_lossy();
        if s.starts_with("--") {
            ["--fixed-strings", "--basic-regexp", "--extended-regexp", "--perl-regexp"].contains(&s.as_ref())
        } else {
            s.starts_with('-') && s[1..].chars().take_while(|c| !"efABCmdDj".contains(*c)).any(|c| "EFGP".contains(c))
        }
    });
    match name {
        Name::Egrep => {
            cmd.arg("-E");
        }
        Name::Fgrep => {
            cmd.arg("-F");
        }
        Name::Rgrep if !explicit => {
            cmd.arg("-E");
        }
        _ => {}
    }
    let err = cmd.args(argv).exec();
    Some(err.to_string())
}

/// GNU grep 3.5 moved "binary file matches" from stdout to stderr.
pub fn real_grep_uses_stderr() -> bool {
    let Some(grep) = real_grep() else { return false };
    let Ok(out) = Command::new(grep).arg("--version").output() else { return false };
    let text = String::from_utf8_lossy(&out.stdout);
    let version = text.lines().next().and_then(|l| l.split_whitespace().last()).unwrap_or("");
    let mut parts = version.split('.').map(|p| p.parse::<u32>().unwrap_or(0));
    (parts.next().unwrap_or(0), parts.next().unwrap_or(0)) >= (3, 5)
}

const LINKS: [&str; 2] = ["grep", "egrep"];

/// `--link` / `--unlink`: only ever creates or removes our own symlinks.
pub fn link(dir: &Path, remove: bool) -> Result<(), String> {
    let me = std::env::current_exe()
        .and_then(|p| p.canonicalize())
        .map_err(|e| e.to_string())?;
    let ours = |p: &Path| p.canonicalize().is_ok_and(|c| c == me);
    let is_link = |p: &Path| p.symlink_metadata().is_ok_and(|m| m.file_type().is_symlink());
    if !remove {
        // check both first so that we never stop half way
        for name in LINKS {
            let p = dir.join(name);
            if p.symlink_metadata().is_ok() && !(is_link(&p) && ours(&p)) {
                return Err(format!("{} 이(가) 이미 있어서 아무것도 바꾸지 않았습니다.", p.display()));
            }
        }
    }
    for name in LINKS {
        let p = dir.join(name);
        if remove {
            if is_link(&p) && ours(&p) {
                std::fs::remove_file(&p).map_err(|e| format!("{}: {e}", p.display()))?;
                println!("지움: {}", p.display());
            }
        } else if !is_link(&p) {
            std::os::unix::fs::symlink(&me, &p).map_err(|e| format!("{}: {e}", p.display()))?;
            println!("링크: {} -> {}", p.display(), me.display());
        }
    }
    println!("csh 에서는 rehash 를 한 번 실행하세요.");
    Ok(())
}
