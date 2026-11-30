#!/usr/bin/env node
// archify2xhtml: archify explainer (*.archify.md) -> Confluence storage format (XHTML) + diagram PNGs.
// Uses the installed archify skill for parsing and diagram rendering. See README.md in this folder.
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { spawnSync } from 'node:child_process';
import { pathToFileURL } from 'node:url';

const USAGE = `사용법: node archify2xhtml.mjs <입력.archify.md> <출력폴더> [옵션]

옵션:
  --name <이름>        출력 XHTML 파일 이름(확장자 제외). 기본: 입력 파일 이름에서 .archify.md 를 뺀 값
  --prefix <접두어>    그림 PNG 파일 이름 앞에 붙일 값. 기본: guide_
  --width <px>         Confluence 본문에 보일 그림 너비. 기본: 900
  --no-png             그림 PNG 를 만들지 않음(XHTML 의 첨부 이름만 넣음)
  --no-number          h2 제목 앞에 "1." 번호를 붙이지 않음
  --toc                결론 아래에 목차(toc) 매크로를 넣음
  --force              이미 있는 XHTML/PNG 를 덮어씀. 기본은 덮어쓰지 않고 멈춤
  --lf                 줄바꿈을 LF 로 씀. 기본은 CRLF(confluence 브랜치 규칙)
  --archify <폴더>     archify 스킬 폴더. 기본: $ARCHIFY_DIR 또는 ~/.claude/skills/archify
  -h, --help           이 안내를 보여 줌

출력:
  <출력폴더>/<이름>.xhtml              Confluence 소스 편집기에 붙여 넣는 본문
  <출력폴더>/<접두어><그림id>.png      페이지에 먼저 첨부할 그림
`;

function die(msg, code = 1) { process.stderr.write('오류: ' + msg + '\n'); process.exit(code); }

// ---------- arguments ----------
const argv = process.argv.slice(2);
const opt = { prefix: 'guide_', width: 900, png: true, number: true, toc: false, crlf: true };
const pos = [];
for (let i = 0; i < argv.length; i++) {
  const a = argv[i];
  const need = () => { if (i + 1 >= argv.length) die(a + ' 다음에 값이 필요합니다.'); return argv[++i]; };
  if (a === '-h' || a === '--help') { process.stdout.write(USAGE); process.exit(0); }
  else if (a === '--name') opt.name = need();
  else if (a === '--prefix') opt.prefix = need();
  else if (a === '--width') { opt.width = Number(need()); if (!(opt.width > 0)) die('--width 는 양수여야 합니다.'); }
  else if (a === '--no-png') opt.png = false;
  else if (a === '--no-number') opt.number = false;
  else if (a === '--toc') opt.toc = true;
  else if (a === '--force') opt.force = true;
  else if (a === '--lf') opt.crlf = false;
  else if (a === '--archify') opt.archify = need();
  else if (a.startsWith('-')) die('알 수 없는 옵션: ' + a + '\n\n' + USAGE);
  else pos.push(a);
}
if (pos.length !== 2) { process.stderr.write(USAGE); process.exit(1); }
const input = path.resolve(pos[0]);
const outDir = path.resolve(pos[1]);
if (!fs.existsSync(input)) die('입력 파일이 없습니다: ' + input);
const archifyDir = path.resolve(opt.archify || process.env.ARCHIFY_DIR || path.join(os.homedir(), '.claude', 'skills', 'archify'));
const parseModule = path.join(archifyDir, 'explainer', 'parse.mjs');
if (!fs.existsSync(parseModule)) die('archify 를 찾지 못했습니다: ' + archifyDir + '\n  --archify <폴더> 또는 ARCHIFY_DIR 로 지정하세요.');
const baseName = opt.name || path.basename(input).replace(/\.archify\.md$/i, '').replace(/\.md$/i, '');
fs.mkdirSync(outDir, { recursive: true });

// ---------- parse with archify's own parser ----------
const { parseExplainer } = await import(pathToFileURL(parseModule).href);
const { parseInline } = await import(pathToFileURL(path.join(archifyDir, 'explainer', 'inline.mjs')).href);
const parsed = parseExplainer(fs.readFileSync(input, 'utf8'), { inputPath: input });
const errors = (parsed.diagnostics || []).filter(d => (d.severity || 'error') === 'error');
if (errors.length) die('archify 원본에 오류가 있습니다(먼저 archify finalize 로 고치세요):\n' + errors.map(d => '  ' + (d.line ? d.line + '행: ' : '') + (d.message || JSON.stringify(d))).join('\n'));
const doc = parsed.document;
const ko = String(doc.meta?.locale || 'ko').toLowerCase().startsWith('ko');
const L = ko
  ? { conclusion: '결론', basis: '기준', no: '번호', step: '단계', desc: '설명', key: '항목', value: '내용', sources: '참고한 소스', commit: '커밋', lines: '행', view: '소스 보기', chartData: '차트 데이터', good: '좋음', caution: '주의', bad: '나쁨' }
  : { conclusion: 'Conclusion', basis: 'Scope', no: 'No.', step: 'Step', desc: 'Description', key: 'Item', value: 'Value', sources: 'Sources', commit: 'commit', lines: 'lines', view: 'View source', chartData: 'Chart data', good: 'Good', caution: 'Caution', bad: 'Bad' };

// ---------- inline markdown -> XHTML ----------
const esc = s => String(s ?? '').replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
function inline(s) {
  // archify 의 문법 그대로 해석한다. source/node/route/block 링크는 Confluence 에 대상이 없으므로 글자만 남긴다.
  const render = tokens => tokens.map(t => {
    if (t.type === 'text') return esc(t.value);
    if (t.type === 'code') return '<code>' + esc(t.value) + '</code>';
    if (t.type === 'strong' || t.type === 'em') return '<' + t.type + '>' + render(t.children) + '</' + t.type + '>';
    return t.reference?.kind === 'web' ? '<a href="' + esc(t.reference.url) + '">' + esc(t.label) + '</a>' : esc(t.label);
  }).join('');
  return render(parseInline(s).tokens).trim();
}
const COLOR = { good: 'Green', caution: 'Yellow', bad: 'Red' };
function status(tone, title) {
  return '<ac:structured-macro ac:name="status"><ac:parameter ac:name="colour">' + COLOR[tone] + '</ac:parameter><ac:parameter ac:name="title">' + esc(title || L[tone]) + '</ac:parameter></ac:structured-macro>';
}
// "text {good:label}" -> text + status lozenge (row labels keep the raw badge; cells are pre-split by archify)
function badgeText(raw) {
  const m = String(raw ?? '').match(/^(.*?)\s*\{(good|caution|bad)(?::([^}]+))?\}\s*$/u);
  return m ? (inline(m[1]) + (m[1].trim() ? ' ' : '') + status(m[2], m[3]?.trim())) : inline(raw);
}
function cell(c) {
  if (typeof c === 'string') return badgeText(c);
  const body = inline(c.text);
  return c.assessment ? body + (body ? ' ' : '') + status(c.assessment, c.verdict) : body;
}
const paras = text => String(text ?? '').split(/\n+/).map(l => l.trim()).filter(Boolean).map(l => '<p>' + inline(l) + '</p>').join('');
const table = (head, rows) => '<table class="wrapped"><tbody><tr>' + head.map(h => '<th>' + h + '</th>').join('') + '</tr>' +
  rows.map(r => '<tr>' + r.map(c => '<td>' + c + '</td>').join('') + '</tr>').join('') + '</tbody></table>';
const cdata = s => '<![CDATA[' + String(s ?? '').replace(/]]>/g, ']]]]><![CDATA[>') + ']]>';
const codeMacro = (text, language, title) => '<ac:structured-macro ac:name="code">' +
  '<ac:parameter ac:name="language">' + esc(language || 'text') + '</ac:parameter>' +
  (title ? '<ac:parameter ac:name="title">' + esc(title) + '</ac:parameter>' : '') +
  '<ac:plain-text-body>' + cdata(text) + '</ac:plain-text-body></ac:structured-macro>';
const MACRO = { note: 'note', info: 'info', tip: 'tip', success: 'tip', warning: 'warning', danger: 'warning', error: 'warning', caution: 'note' };
const pngName = id => opt.prefix + String(id).replace(/[^A-Za-z0-9_.]+/g, '_') + '.png';
const imageTag = (file, alt) => '<p><ac:image ac:width="' + opt.width + '" ac:alt="' + esc(alt) + '"><ri:attachment ri:filename="' + esc(file) + '"/></ac:image></p>' +
  (alt ? '<p><em>' + esc(alt) + '</em></p>' : '');
const mdDir = path.dirname(input);
// 소스 경로는 저장소 맨 위 기준이므로 원본 폴더에서 위로 올라가며 찾는다(.git 이 있는 폴더까지만).
function findUp(rel) {
  for (let dir = mdDir; ; dir = path.dirname(dir)) {
    const p = path.join(dir, rel);
    if (fs.existsSync(p)) return p;
    if (fs.existsSync(path.join(dir, '.git')) || dir === path.dirname(dir)) return null;
  }
}
const readCsv = p => fs.readFileSync(p, 'utf8').split(/\r?\n/).filter(Boolean).map(l => l.split(',').map(x => x.trim().replace(/^"|"$/g, '')));

const diagrams = [];
const attachments = [];
const images = [];
const warnings = [];
let taskId = 0;

function block(b) {
  switch (b.type) {
    case 'prose': return paras(b.text);
    case 'list':
      if (b.checklist) return '<ac:task-list>' + b.items.map(it => '<ac:task><ac:task-id>' + (++taskId) + '</ac:task-id><ac:task-status>incomplete</ac:task-status><ac:task-body>' + inline(it) + '</ac:task-body></ac:task>').join('') + '</ac:task-list>';
      return (b.ordered ? '<ol>' : '<ul>') + b.items.map(it => '<li>' + inline(it) + '</li>').join('') + (b.ordered ? '</ol>' : '</ul>');
    case 'callout': {
      const name = MACRO[b.level] || 'info';
      return '<ac:structured-macro ac:name="' + name + '">' + (b.title ? '<ac:parameter ac:name="title">' + esc(b.title) + '</ac:parameter>' : '') +
        '<ac:rich-text-body>' + paras(b.text) + '</ac:rich-text-body></ac:structured-macro>';
    }
    case 'facts': return table([L.key, L.value], b.entries.map(e => [inline(e.key), badgeText(e.value)]));
    case 'metric': return '<p><strong>' + esc(b.label) + '</strong>: ' + esc(b.value) + (b.unit ? ' ' + esc(b.unit) : '') +
      (b.limit !== undefined ? ' / ' + esc(b.limit) : '') + (b.note ? ' (' + inline(b.note) + ')' : '') + '</p>';
    case 'steps': return table([L.no, L.step, L.desc], b.items.map((s, i) => [String(i + 1), '<strong>' + inline(s.text) + '</strong>', inline(s.detail || '')]));
    case 'comparison': return table([inline(b.labelColumn || ''), ...b.columns.map(inline)], b.rows.map(r => [badgeText(r.label), ...r.cells.map(cell)]));
    case 'snippet': return codeMacro(b.text, b.language, b.title);
    case 'diff': return codeMacro(b.text, 'diff', b.caption || b.title);
    case 'code': {
      const src = (doc.sources || []).find(s => s.id === b.source);
      const p = src?.path && findUp(src.path);
      if (b.text) return codeMacro(b.text, b.language, b.title);
      if (!p) { warnings.push('코드 블록 ' + (b.source || b.id) + ': 소스 파일을 찾지 못해 경로만 넣었습니다.'); return '<p><code>' + esc(src?.path || b.source || '') + '</code></p>'; }
      let lines = fs.readFileSync(p, 'utf8').split(/\r?\n/);
      if (src.revision || doc.meta?.repository?.revision) warnings.push('코드 블록 ' + b.source + ': 지정한 커밋이 아니라 지금 파일의 내용을 넣었습니다.');
      if (src.lines?.length === 2) lines = lines.slice(src.lines[0] - 1, src.lines[1]);
      return codeMacro(lines.join('\n'), b.language, src.title);
    }
    case 'image': {
      const p = path.resolve(mdDir, b.path || '');
      const file = path.basename(b.path || '');
      if (fs.existsSync(p)) { images.push([p, path.join(outDir, file)]); attachments.push(file); }
      else warnings.push('그림 파일이 없습니다: ' + b.path);
      return imageTag(file, b.caption || b.alt || '');
    }
    case 'chart': {
      if (!b.data) { warnings.push('mermaid 차트는 그림으로 바꾸지 못해 원문을 코드 블록으로 넣었습니다.'); return codeMacro(b.text, 'text', b.title); }
      if (!/\.csv$/i.test(b.data.path)) { warnings.push('CSV 가 아닌 차트 데이터는 건너뛰었습니다: ' + b.data.path); return ''; }
      const p = path.resolve(mdDir, b.data.path);
      if (!fs.existsSync(p)) { warnings.push('차트 데이터 파일이 없습니다: ' + b.data.path); return ''; }
      const rows = readCsv(p);
      const head = rows.shift() || [];
      const xi = head.indexOf(b.data.x), yi = b.data.y.map(y => head.indexOf(y));
      return (b.title ? '<p><strong>' + esc(b.title) + '</strong> (' + L.chartData + (b.data.unit ? ', ' + esc(b.data.unit) : '') + ')</p>' : '') +
        table([esc(b.data.x), ...b.data.y.map(esc)], rows.map(r => [esc(r[xi]), ...yi.map(i => esc(r[i]))]));
    }
    case 'diagram': {
      const spec = b.spec || JSON.parse(fs.readFileSync(path.resolve(mdDir, b.source), 'utf8'));
      const title = spec.meta?.title || b.id;
      const file = pngName(b.id);
      diagrams.push({ id: b.id, type: b.diagramType, spec, file, title });
      attachments.push(file);
      return imageTag(file, title);
    }
    default:
      warnings.push('지원하지 않는 블록(' + b.type + ')은 건너뛰었습니다.');
      return '';
  }
}

// ---------- assemble ----------
const out = [];
const a = doc.answer || {};
if (a.summary) out.push('<ac:structured-macro ac:name="info"><ac:parameter ac:name="title">' + L.conclusion + '</ac:parameter><ac:rich-text-body>' + paras(a.summary) + '</ac:rich-text-body></ac:structured-macro>');
if (a.reasons?.length) out.push('<ul>' + a.reasons.map(r => '<li>' + inline(r) + '</li>').join('') + '</ul>');
if (a.scope) out.push('<p><em>' + L.basis + ': ' + inline(a.scope) + '</em></p>');
if (opt.toc) out.push('<ac:structured-macro ac:name="toc"><ac:parameter ac:name="maxLevel">2</ac:parameter></ac:structured-macro>');
(doc.panels || []).forEach((p, i) => {
  out.push('<h2>' + (opt.number ? (i + 1) + '. ' : '') + esc(p.title) + '</h2>');
  for (const b of p.blocks || []) { const x = block(b); if (x) out.push(x); }
});
if (doc.sources?.length) {
  out.push('<h2>' + L.sources + '</h2><ul>' + doc.sources.map(s => {
    const bits = [];
    if (s.path) bits.push('<code>' + esc(s.path) + '</code>' + (s.lines?.length === 2 ? (ko ? ' ' + s.lines.join('~') + L.lines : ' ' + L.lines + ' ' + s.lines.join('-')) : ''));
    const rev = s.path && (s.revision || doc.meta?.repository?.revision);
    if (rev) bits.push(L.commit + ' <code>' + esc(String(rev).slice(0, 8)) + '</code>');
    const link = s.url ? ': <a href="' + esc(s.url) + '">' + L.view + '</a>' : '';
    return '<li>' + esc(s.title || s.id) + (bits.length ? ' (' + bits.join(', ') + ')' : '') + link + '</li>';
  }).join('') + '</ul>');
}
let xhtml = out.join('\n\n') + '\n';

// ---------- well-formedness check (tags balanced, entities valid) ----------
function checkXml(s) {
  const stack = [];
  const re = /<!\[CDATA\[[\s\S]*?\]\]>|<!--[\s\S]*?-->|<(\/?)([A-Za-z][\w:.-]*)((?:\s+[\w:.-]+="[^"]*")*)\s*(\/?)>|<|&(?!(?:[A-Za-z]+|#\d+|#x[0-9A-Fa-f]+);)/g;
  let m;
  while ((m = re.exec(s))) {
    if (m[0].startsWith('<![CDATA[') || m[0].startsWith('<!--')) continue;
    if (m[0] === '<') return '짝이 맞지 않는 < (위치 ' + m.index + ')';
    if (m[0] === '&') return '잘못된 & (위치 ' + m.index + ')';
    if (m[4] === '/') continue;
    if (m[1] === '/') { const top = stack.pop(); if (top !== m[2]) return '닫는 태그 </' + m[2] + '> 가 <' + top + '> 와 맞지 않음 (위치 ' + m.index + ')'; }
    else stack.push(m[2]);
  }
  return stack.length ? '닫히지 않은 태그: ' + stack.join(', ') : null;
}
const bad = checkXml(xhtml);
if (bad) die('만든 XHTML 이 올바르지 않습니다: ' + bad);
if (opt.crlf) xhtml = xhtml.replace(/\r?\n/g, '\r\n');
const xhtmlPath = path.join(outDir, baseName + '.xhtml');
const copies = [...new Map(images.filter(([s, t]) => path.resolve(s) !== path.resolve(t)).map(([s, t]) => [t, s])).entries()];
const targets = [xhtmlPath, ...copies.map(([t]) => t), ...(opt.png ? diagrams.map(d => path.join(outDir, d.file)) : [])];
const dup = targets.filter((t, i) => targets.indexOf(t) !== i);
if (dup.length) die('그림 파일 이름이 겹칩니다(archify 원본의 그림 id 를 바꾸세요): ' + dup.join(', '));
const existing = targets.filter(t => fs.existsSync(t));
if (existing.length && !opt.force) die('이미 있는 파일이라 멈췄습니다(아무것도 바꾸지 않음). 덮어쓰려면 --force 를 붙이세요:\n  ' + existing.join('\n  '));
fs.writeFileSync(xhtmlPath, xhtml);
for (const [t, s] of copies) fs.copyFileSync(s, t);

// ---------- diagrams -> PNG ----------
function findChromeExe() {
  if (process.env.ARCHIFY_CHROME && fs.existsSync(process.env.ARCHIFY_CHROME)) return process.env.ARCHIFY_CHROME;
  const c = [
    'C:/Program Files/Google/Chrome/Application/chrome.exe', 'C:/Program Files (x86)/Google/Chrome/Application/chrome.exe',
    'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe', 'C:/Program Files/Microsoft/Edge/Application/msedge.exe',
    '/usr/bin/google-chrome', '/usr/bin/chromium', '/usr/bin/chromium-browser', '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
  ];
  return c.find(fs.existsSync);
}
function run(args, cwd) {
  const r = spawnSync(process.execPath, args, { cwd, encoding: 'utf8', maxBuffer: 64 << 20 });
  if (r.status !== 0) throw new Error((r.stderr || r.stdout || '').trim().split('\n').slice(-8).join('\n'));
}
function svgSize(svg) {
  const head = svg.slice(0, 4000);
  const w = head.match(/<svg[^>]*?\swidth="([\d.]+)/), h = head.match(/<svg[^>]*?\sheight="([\d.]+)/);
  if (w && h) return [Number(w[1]), Number(h[1])];
  const vb = head.match(/viewBox="[\d.\-]+[ ,]+[\d.\-]+[ ,]+([\d.]+)[ ,]+([\d.]+)"/);
  return vb ? [Number(vb[1]), Number(vb[2])] : [1600, 1000];
}
const made = [];
if (opt.png && diagrams.length) {
  const chrome = findChromeExe();
  if (!chrome) die('Chrome 또는 Edge 를 찾지 못했습니다. ARCHIFY_CHROME 에 실행 파일 경로를 넣거나 --no-png 를 쓰세요.');
  const cli = path.join(archifyDir, 'bin', 'archify.mjs');
  const exportSvg = path.join(archifyDir, 'bin', 'export-svg.mjs');
  for (const d of diagrams) {
    const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'a2x-'));
    try {
      const spec = structuredClone(d.spec);
      spec.meta = { ...(spec.meta || {}), output: 'diagram.html' };
      fs.writeFileSync(path.join(tmp, 'candidate.json'), JSON.stringify(spec, null, 2));
      run([cli, 'deliver', d.type, 'candidate.json', 'diagram.html'], tmp);
      run([exportSvg, 'diagram.html', 'diagram.svg', 'light'], tmp);
      const svg = fs.readFileSync(path.join(tmp, 'diagram.svg'), 'utf8');
      const [w, h] = svgSize(svg).map(Math.ceil);
      const scale = Math.min(2, Math.max(1, 2400 / w));
      fs.writeFileSync(path.join(tmp, 'page.html'), '<!doctype html><html><head><meta charset="utf-8"><style>body{margin:0;background:#fff}svg{display:block;width:' + w + 'px;height:' + h + 'px}' +
        'svg text,svg tspan{font-family:"Malgun Gothic","Apple SD Gothic Neo","Noto Sans KR","Noto Sans CJK KR",sans-serif !important}</style></head><body>' +
        (ko ? svg.replace(/>Legend</g, '>범례<') : svg).replace(/^[\s\S]*?(?=<svg)/, '') + '</body></html>');
      const png = path.join(outDir, d.file);
      if (fs.existsSync(png)) fs.rmSync(png);
      const r = spawnSync(chrome, ['--headless=new', '--disable-gpu', '--hide-scrollbars', '--no-first-run', '--user-data-dir=' + path.join(tmp, 'profile'),
        '--force-device-scale-factor=' + scale.toFixed(3), '--window-size=' + w + ',' + h, '--screenshot=' + png, pathToFileURL(path.join(tmp, 'page.html')).href], { encoding: 'utf8', timeout: 120000 });
      if (!fs.existsSync(png)) throw new Error('Chrome 스크린샷 실패: ' + (r.stderr || r.error || '').toString().trim().split('\n').slice(-3).join(' '));
      const buf = fs.readFileSync(png);
      made.push(d.file + ' (' + buf.readUInt32BE(16) + 'x' + buf.readUInt32BE(20) + ')');
    } catch (e) {
      die('그림 ' + d.id + ' 을 PNG 로 만들지 못했습니다:\n' + e.message);
    } finally {
      fs.rmSync(tmp, { recursive: true, force: true });
    }
  }
}

// ---------- report ----------
const lines = [];
lines.push('XHTML: ' + xhtmlPath + ' (h2 ' + (doc.panels || []).length + '개, XML 검사 통과)');
if (attachments.length) {
  lines.push('첨부할 그림: ' + (opt.png ? (made.length ? made.join(', ') : attachments.join(', ')) : attachments.join(', ') + ' (--no-png: 만들지 않음)'));
}
for (const w of warnings) lines.push('주의: ' + w);
lines.push('');
lines.push('Confluence 에 올리는 순서:');
lines.push('  1. 페이지에 위 PNG 를 먼저 첨부합니다(이름을 바꾸지 마세요).');
lines.push('  2. 편집 > 소스 편집기(<>)를 열고 XHTML 내용을 붙여 넣은 뒤 저장합니다.');
lines.push('');
lines.push('원복 방법:');
if (existing.length) lines.push('  덮어쓴 파일은 git 에 커밋돼 있던 것만 되돌릴 수 있습니다: git checkout -- ' + existing.map(f => '"' + f + '"').join(' '));
const fresh = targets.filter(t => !existing.includes(t));
if (fresh.length) lines.push('  새로 만든 파일은 지우면 됩니다: ' + fresh.map(f => path.basename(f)).join(', '));
lines.push('  Confluence 에 이미 올렸다면 "페이지 기록"에서 이전 버전으로 복원합니다.');
process.stdout.write(lines.join('\n') + '\n');
