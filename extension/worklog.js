// 인시던트 이어보기 - 업무량 요약 순수 함수
(() => {
  'use strict';

  const HEADER_CELL = /^(날짜|일자|작업일|처리일|인시던트|인시던트번호|요청번호|번호|제목|요청자|부서|작업내용|비고)$/;
  const LABEL_INLINE = /^(?:작업|조치|처리|수행)(?:내용|결과|사항)?\s*:\s*(.+)$/;
  const LABEL_ONLY = /^(?:작업|조치|처리|수행)(?:내용|결과|사항)?\s*:?\s*$/;
  const FIELD_LABEL = /^(?:번호|인시던트|인시던트번호|요청번호|제목|상태|등록자|요청자|부서|등록일|완료일|처리일|작업일|날짜|일자|담당자|첨부|첨부파일|코멘트|댓글|비고|작업|조치|처리|수행)(?:내용|결과|사항)?\s*:?$/;
  const EMPTY_VALUE = /^(?:-|—|–|없음|해당\s*없음|n\/a|na|미정|none|\.+)$/i;
  const REJECT_LABEL_VAL = /(?:예정|추후|부탁|바랍니다|확인\s*요청)/;
  const POLITE_PREFIX = /(?:요청|문의|부탁)(?:하신|주신)/g;
  const REJECT_WORK = /(?:요청|부탁|예정|문의|가능|바랍니다|\?)/;
  const NEGATE_WORK = /(?:미완료|완료\s*(?:되지\s*않|못|안|전)|되지\s*않았|하지\s*못|못\s*했|못\s*함|안\s*됨|안\s*됐|불가)/;
  const ACTION_WORD = /(?:재설치|설치|교체|재기동|재시작|리부팅|점검|변경|수정|적용|패치|업데이트|업그레이드|증설|축소|추가|삭제|제거|생성|복구|복원|백업|이전|이관|배포|반영|설정|구성|초기화|차단|허용|오픈|개방|등록|해제|중지|중단|시작|기동|실행|정리)/;
  const DONE_WORD = /(?:완료|처리했|처리함|조치했|조치함|적용했|적용함|변경했|변경함|교체했|교체함|설치했|설치함|수정했|수정함|복구했|복구함|반영했|반영함|마쳤|끝났|정상화|(?:했|하였|되었|됐)(?:습니다|어요|다|음)?)/;
  const AUTHOR_PREFIX = /^([^:]{1,20}?)\s*:\s+(.+)$/;
  const VALID_SRC = new Set(['상세', '코멘트', '없음']);

  function stripQuotes(s) {
    return s.replace(/^"(.*)"$/, '$1').trim();
  }

  // 연·월·일이 실제 달력 날짜인지 확인하고 YYYY-MM-DD로 만든다.
  function formatDate(y, m, d) {
    if (m < 1 || m > 12 || d < 1 || d > 31) return '';
    const dt = new Date(y, m - 1, d);
    if (dt.getFullYear() !== y || dt.getMonth() !== m - 1 || dt.getDate() !== d) return '';
    return `${String(y).padStart(4, '0')}-${String(m).padStart(2, '0')}-${String(d).padStart(2, '0')}`;
  }

  // 줄 맨 앞의 날짜 표현을 찾아 { date, rest }로 분리한다.
  function splitLeadingDate(line, year) {
    const tail = '(?:\\s*\\([월화수목금토일a-zA-Z]+\\))?(?:\\s+\\d{1,2}:\\d{2}(?::\\d{2})?)?(?:\\s+(.*))?$';
    const patterns = [
      { re: new RegExp(`^(\\d{4})\\s*[-./]\\s*(\\d{1,2})\\s*[-./]\\s*(\\d{1,2})\\.?${tail}`), hasYear: true },
      { re: new RegExp(`^(\\d{4})\\s*년\\s*(\\d{1,2})\\s*월\\s*(\\d{1,2})\\s*일${tail}`), hasYear: true },
      { re: new RegExp(`^(\\d{4})(\\d{2})(\\d{2})${tail}`), hasYear: true },
      { re: new RegExp(`^(\\d{1,2})\\s*/\\s*(\\d{1,2})${tail}`), hasYear: false },
      { re: new RegExp(`^(\\d{1,2})\\s*월\\s*(\\d{1,2})\\s*일${tail}`), hasYear: false }
    ];

    for (const p of patterns) {
      const m = line.match(p.re);
      if (!m) continue;
      if (p.hasYear) {
        return { date: formatDate(Number(m[1]), Number(m[2]), Number(m[3])), rest: (m[4] || '').trim() };
      }
      return { date: formatDate(year, Number(m[1]), Number(m[2])), rest: (m[3] || '').trim() };
    }
    return null;
  }

  // 입력 줄 하나를 날짜와 검색 셀 목록으로 나눈다.
  function parseLine(line, today) {
    const raw = String(line == null ? '' : line).trim();
    if (!raw) return null;

    const rawCells = raw.split('\t').map((s) => stripQuotes(s.trim())).filter(Boolean);
    if (rawCells.length === 0) return null;
    const headerTokens = rawCells.flatMap((c) => c.split(/\s+/)).filter(Boolean);
    if (headerTokens.length > 0 && headerTokens.every((c) => HEADER_CELL.test(c))) return null;

    const normalized = rawCells.join('\t');
    const baseDate = today instanceof Date && !Number.isNaN(today.getTime()) ? today : new Date();
    const lead = splitLeadingDate(normalized, baseDate.getFullYear());
    const date = lead ? lead.date : '';
    const rest = lead ? lead.rest : normalized;

    const cells = rest.split('\t').map((s) => stripQuotes(s.trim())).filter(Boolean);
    if (!date && cells.length === 0) return null;
    return { date, cells };
  }

  function isUsableLabelValue(val) {
    if (!val) return false;
    if (EMPTY_VALUE.test(val)) return false;
    if (REJECT_LABEL_VAL.test(val)) return false;
    if (NEGATE_WORK.test(val)) return false;
    return true;
  }

  function stripAuthorPrefix(line) {
    const m = line.match(AUTHOR_PREFIX);
    if (!m) return line;
    if (/^\d/.test(m[1].trim())) return line;
    return m[2].trim();
  }

  // 본문이나 코멘트에서 완료된 작업내용을 뽑는다.
  function findWork(text) {
    const lines = String(text == null ? '' : text)
      .split(/\r?\n/)
      .map((s) => s.trim());

    const labeled = [];
    for (let i = 0; i < lines.length; i++) {
      const cur = lines[i];
      if (!cur) continue;
      const inline = cur.match(LABEL_INLINE);
      if (inline) {
        const val = inline[1].trim();
        if (isUsableLabelValue(val)) labeled.push(val);
        continue;
      }
      if (LABEL_ONLY.test(cur)) {
        for (let j = i + 1; j < lines.length; j++) {
          if (lines[j]) {
            if (!FIELD_LABEL.test(lines[j]) && isUsableLabelValue(lines[j])) {
              labeled.push(lines[j]);
              i = j;
            }
            break;
          }
        }
      }
    }

    let picked = labeled;
    if (picked.length === 0) {
      picked = [];
      for (const rawLine of lines) {
        if (!rawLine) continue;
        const stripped = stripAuthorPrefix(rawLine);
        if (!stripped) continue;
        for (const sent of stripped.split(/(?<=[.!?])\s+/)) {
          const cur = sent.trim().replace(/\.+$/, '');
          if (!cur) continue;
          if (NEGATE_WORK.test(cur)) continue;
          if (REJECT_WORK.test(cur.replace(POLITE_PREFIX, ''))) continue;
          if (ACTION_WORD.test(cur) && DONE_WORD.test(cur)) {
            picked.push(cur);
          }
        }
      }
    }

    return picked.slice(0, 3).join(' / ').slice(0, 300);
  }

  // 학습한 작업내용 칸의 원문을 검증해 한 줄 값으로 뽑는다.
  function pickLearned(text) {
    if (text == null) return '';
    const lines = String(text)
      .split(/\r?\n/)
      .map((s) => s.trim())
      .filter(Boolean);
    if (lines.length === 0) return '';
    if (lines.length >= 2) return findWork(text);
    const line = lines[0];
    if (LABEL_INLINE.test(line) || LABEL_ONLY.test(line)) return findWork(text);
    return isUsableLabelValue(line) ? line.replace(/\.+$/, '') : '';
  }

  // 줄바꿈을 ' / '로 합쳐 한 줄 값으로 정리한다.
  function cleanVal(v) {
    return String(v == null ? '' : v)
      .split(/\r?\n/)
      .map((s) => s.trim())
      .filter(Boolean)
      .join(' / ');
  }

  function kv(label, val) {
    return val ? `${label}: ${val}` : `${label}:`;
  }

  // 업무량요약 v1 형식의 텍스트로 합친다.
  function formatSummary(items) {
    const list = Array.isArray(items) ? items : [];
    const header = '[업무량요약 v1]';
    if (list.length === 0) return header;

    const blocks = list.map((item) => {
      const it = item || {};
      const date = cleanVal(it.date) || '확인 필요';
      const no = cleanVal(it.no);
      const title = cleanVal(it.title);
      const user = cleanVal(it.user);
      const dept = cleanVal(it.dept);
      const work = cleanVal(it.work) || '확인 필요';
      const rawSrc = cleanVal(it.src);
      const src = VALID_SRC.has(rawSrc) ? rawSrc : '없음';

      return [
        kv('날짜', date),
        kv('인시던트', no),
        kv('제목', title),
        kv('요청자', user),
        kv('부서', dept),
        kv('작업내용', work),
        kv('출처', src)
      ].join('\n');
    });

    return `${header}\n${blocks.join('\n---\n')}`;
  }

  // 줄에서 검색할 인시던트 번호 하나를 우선순위에 따라 고른다(날짜 모양 토큰 제외).
  const DATE_TOKEN_RE = /(?<![A-Za-z0-9_-])(?:\d{4}[-./_]\d{1,2}[-./_]\d{1,2}|(?:19|20)\d{2}(?:0[1-9]|1[0-2])(?:0[1-9]|[12]\d|3[01]))(?![A-Za-z0-9_-])/g;
  const NO_PATTERNS = [
    /REQ[\w-]*\d/i,
    /[A-Za-z]{2,}[-_]?\d[\w-]*/,
    /\d{4,}[\w-]*/
  ];

  function pickNo(cells) {
    if (!Array.isArray(cells) || cells.length === 0) return '';
    const tokens = [];
    for (const cell of cells) {
      const cleaned = String(cell == null ? '' : cell).replace(DATE_TOKEN_RE, ' ');
      const found = cleaned.match(/[A-Za-z0-9_-]+/g);
      if (found) tokens.push(...found);
    }
    for (const re of NO_PATTERNS) {
      for (const tok of tokens) {
        if (re.test(tok)) return tok;
      }
    }
    return '';
  }

  // 글자 안에 인시던트 번호가 독립된 토큰(앞뒤가 영숫자·_·- 아님)으로 있는지 확인한다.
  function hasNo(text, no) {
    const rawNo = String(no == null ? '' : no);
    const rawText = String(text == null ? '' : text);
    if (!rawNo || !rawText) return false;
    const esc = rawNo.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
    const re = new RegExp('(?:^|[^A-Za-z0-9_-])' + esc + '(?=$|[^A-Za-z0-9_-])', 'i');
    return re.test(rawText);
  }

  const api = { parseLine, findWork, pickLearned, formatSummary, pickNo, hasNo };
  if (typeof module !== 'undefined' && module.exports) module.exports = api;
  if (typeof globalThis !== 'undefined') globalThis.ISVWorklog = api;
  else if (typeof window !== 'undefined') window.ISVWorklog = api;
})();
