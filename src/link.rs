//! `rgrep --link`: use rgrep under the names grep and egrep.

use std::path::Path;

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
