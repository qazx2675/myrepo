//! POSIX BRE (GNU grep) and ERE (GNU egrep) -> Rust regex syntax.

/// `unicode` is false in the C/POSIX locale, where classes are ASCII only.
pub fn translate(pat: &str, unicode: bool, bre: bool) -> Result<String, String> {
    let c: Vec<char> = pat.chars().collect();
    let mut out = String::new();
    let mut i = 0;
    let mut groups: Vec<usize> = Vec::new(); // start of each open group in `out`
    let mut atom: Option<usize> = None; // start of the last atom in `out`
    let mut quantified = false;

    while i < c.len() {
        let mut ch = c[i];
        // In BRE the special meaning of ( ) { } + ? | is spelled with a backslash
        // and the bare character is literal; swap so that one parser serves both.
        if bre {
            if ch == '\\' && c.get(i + 1).is_some_and(|n| "(){}+?|".contains(*n)) {
                i += 1;
                ch = c[i];
            } else if "(){}+?|".contains(ch)
                || (ch == '*' && atom.is_none())
                || (ch == '^' && !(i == 0 || bre_branch_start(&c, i)))
                || (ch == '$' && !(i + 1 == c.len() || bre_branch_end(&c, i)))
            {
                atom = Some(out.len());
                push_literal(&mut out, ch);
                quantified = false;
                i += 1;
                continue;
            }
        }
        match ch {
            '\\' => {
                let Some(&n) = c.get(i + 1) else {
                    return Err("trailing backslash (\\)".into());
                };
                i += 2;
                let start = out.len();
                let mut is_atom = true;
                match n {
                    '<' => { out.push_str(r"\b{start}"); is_atom = false; }
                    '>' => { out.push_str(r"\b{end}"); is_atom = false; }
                    'b' => { out.push_str(r"\b"); is_atom = false; }
                    'B' => { out.push_str(r"\B"); is_atom = false; }
                    '`' => { out.push('^'); is_atom = false; }
                    '\'' => { out.push('$'); is_atom = false; }
                    'w' | 'W' | 's' | 'S' => { out.push('\\'); out.push(n); }
                    '1'..='9' => {
                        return Err("back-references (\\1 ...) are not supported; use egrep for this pattern".into())
                    }
                    _ => push_literal(&mut out, n),
                }
                atom = if is_atom { Some(start) } else { None };
                quantified = false;
                continue;
            }
            '[' => {
                let start = out.len();
                i = bracket(&c, i, unicode, &mut out)?;
                atom = Some(start);
                quantified = false;
                continue;
            }
            '(' => {
                groups.push(out.len());
                out.push_str("(?:");
                atom = None;
                quantified = false;
            }
            ')' => {
                if let Some(start) = groups.pop() {
                    out.push(')');
                    atom = Some(start);
                } else if bre {
                    return Err("Unmatched ) or \\)".into());
                } else {
                    atom = Some(out.len());
                    out.push_str(r"\)"); // unmatched ) is literal in GNU egrep
                }
                quantified = false;
            }
            '|' | '^' | '$' => {
                out.push(ch);
                atom = None;
                quantified = false;
            }
            '*' | '+' | '?' | '{' => {
                let (quant, next) = if ch == '{' {
                    match interval(&c, i, bre) {
                        Some(x) => x,
                        None if bre => return Err("Unmatched \\{".into()),
                        None => {
                            if atom.is_none() {
                                return Err("{ at start of expression".into());
                            }
                            atom = Some(out.len());
                            out.push_str(r"\{");
                            quantified = false;
                            i += 1;
                            continue;
                        }
                    }
                } else {
                    (ch.to_string(), i + 1)
                };
                match atom {
                    // nothing to repeat: grep versions differ, so let it decide
                    None => return Err(format!("{ch} at start of expression")),
                    Some(start) => {
                        if quantified {
                            out.insert_str(start, "(?:");
                            out.push(')');
                        }
                        out.push_str(&quant);
                        quantified = true;
                    }
                }
                i = next;
                continue;
            }
            '.' => {
                atom = Some(out.len());
                out.push('.');
                quantified = false;
            }
            _ => {
                atom = Some(out.len());
                push_literal(&mut out, ch);
                quantified = false;
            }
        }
        i += 1;
    }
    if !groups.is_empty() {
        return Err("Unmatched ( or \\(".into());
    }
    Ok(out)
}

/// `{n}`, `{n,}`, `{n,m}`, `{,m}`; anything else is a literal brace.
fn interval(c: &[char], at: usize, bre: bool) -> Option<(String, usize)> {
    let close = at + c[at..].iter().position(|&x| x == '}')?;
    let end = if bre {
        if c[close - 1] != '\\' {
            return None;
        }
        close - 1
    } else {
        close
    };
    let body: String = c.get(at + 1..end)?.iter().collect();
    let mut parts = body.splitn(2, ',');
    let lo = parts.next()?;
    let hi = parts.next();
    let digits = |s: &str| s.chars().all(|d| d.is_ascii_digit());
    if !digits(lo) || !hi.map_or(true, digits) || (lo.is_empty() && hi.map_or(true, str::is_empty)) {
        return None;
    }
    let lo = if lo.is_empty() { "0" } else { lo };
    let q = match hi {
        None => format!("{{{lo}}}"),
        Some(h) => format!("{{{lo},{h}}}"),
    };
    Some((q, close + 1))
}

fn bre_branch_start(c: &[char], i: usize) -> bool {
    i >= 2 && c[i - 2] == '\\' && (c[i - 1] == '(' || c[i - 1] == '|')
}

fn bre_branch_end(c: &[char], i: usize) -> bool {
    c.get(i + 1) == Some(&'\\') && matches!(c.get(i + 2), Some(')' | '|'))
}

pub fn push_literal(out: &mut String, ch: char) {
    if "\\.+*?()|[]{}^$#&-~".contains(ch) {
        out.push('\\');
    }
    out.push(ch);
}

fn class(name: &str, unicode: bool) -> Option<&'static str> {
    Some(match (name, unicode) {
        ("alpha", true) => r"\p{Alphabetic}",
        ("alpha", false) => "A-Za-z",
        ("alnum", true) => r"\p{Alphabetic}0-9",
        ("alnum", false) => "A-Za-z0-9",
        ("digit", _) => "0-9",
        ("xdigit", _) => "0-9A-Fa-f",
        ("upper", true) => r"\p{Uppercase}",
        ("upper", false) => "A-Z",
        ("lower", true) => r"\p{Lowercase}",
        ("lower", false) => "a-z",
        ("space", true) => r"\s",
        ("space", false) => r"\t\n\x0b\x0c\r ",
        ("blank", _) => r"\t ",
        ("punct", true) => r"\p{P}$+<=>^`|\~",
        ("punct", false) => r"!-/:-@\[-`\{-\~",
        ("cntrl", _) => r"\x00-\x1f\x7f",
        ("print", true) => r"\P{C}",
        ("print", false) => " -\\~",
        ("graph", true) => r"[\P{C}--\s]",
        ("graph", false) => r"!-\~",
        _ => return None,
    })
}

/// Copies a bracket expression starting at `c[at] == '['`; returns the next index.
fn bracket(c: &[char], at: usize, unicode: bool, out: &mut String) -> Result<usize, String> {
    let bad = || "Unmatched [, [^, [:, [., or [=".to_string();
    let mut i = at + 1;
    out.push('[');
    if c.get(i) == Some(&'^') {
        out.push('^');
        i += 1;
    }
    let first = i;
    let lit = |out: &mut String, ch: char| {
        if "\\[]&~-^".contains(ch) {
            out.push('\\');
        }
        out.push(ch);
    };
    loop {
        let &ch = c.get(i).ok_or_else(bad)?;
        if ch == ']' && i != first {
            out.push(']');
            return Ok(i + 1);
        }
        if ch == '[' && matches!(c.get(i + 1), Some(':' | '.' | '=')) {
            let kind = c[i + 1];
            let mut j = i + 2;
            while j + 1 < c.len() && !(c[j] == kind && c[j + 1] == ']') {
                j += 1;
            }
            if j + 1 >= c.len() {
                return Err(bad());
            }
            let name: String = c[i + 2..j].iter().collect();
            if kind == ':' {
                out.push_str(class(&name, unicode).ok_or_else(|| format!("invalid character class: {name}"))?);
            } else {
                name.chars().for_each(|x| lit(out, x));
            }
            i = j + 2;
            continue;
        }
        // range a-z
        if c.get(i + 1) == Some(&'-') && c.get(i + 2).is_some_and(|&x| x != ']') {
            let hi = c[i + 2];
            if hi < ch {
                return Err("Invalid range end".into());
            }
            lit(out, ch);
            out.push('-');
            lit(out, hi);
            i += 3;
            continue;
        }
        lit(out, ch);
        i += 1;
    }
}
