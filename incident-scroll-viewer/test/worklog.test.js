'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const { parseLine, findWork, findWorkInfo, rangeWork, pickLearned, formatSummary, pickNo, hasNo, WORK_MAX } = require('../extension/worklog.js');

test('parseLine: 날짜와 검색 셀 분리', () => {
  const t = new Date(2026, 11, 22);
  const cases = [
    ['2026-12-18 REQ-1001', ['2026-12-18', ['REQ-1001']]],
    ['2026-12-18\tREQ-1001', ['2026-12-18', ['REQ-1001']]],
    ['2026.12.5 REQ-1001', ['2026-12-05', ['REQ-1001']]],
    ['2026. 12. 5. REQ-1001', ['2026-12-05', ['REQ-1001']]],
    ['2026-12-18 (금)\tREQ-1001', ['2026-12-18', ['REQ-1001']]],
    ['12/18 REQ-1001', ['2026-12-18', ['REQ-1001']]],
    ['12월 18일 REQ-1001', ['2026-12-18', ['REQ-1001']]],
    ['2026년 12월 18일 REQ-1001', ['2026-12-18', ['REQ-1001']]],
    ['2026-02-31 REQ-1001', ['', ['REQ-1001']]],
    ['REQ-1001', ['', ['REQ-1001']]],
    ['REQ-1001\t2026-12-18', ['', ['REQ-1001', '2026-12-18']]],
    ['web 서버 점검 요청', ['', ['web 서버 점검 요청']]],
    ['"2026-12-18"\t"REQ-1001"', ['2026-12-18', ['REQ-1001']]],
    ['1.5 버전 업데이트', ['', ['1.5 버전 업데이트']]],
    ['20261218 REQ-1', ['2026-12-18', ['REQ-1']]],
    ['2026-12-18 09:30 REQ-1', ['2026-12-18', ['REQ-1']]],
    ['2026-12-18', ['2026-12-18', []]],
    ['12/18', ['2026-12-18', []]]
  ];

  for (const [input, [date, cells]] of cases) {
    assert.deepEqual(parseLine(input, t), { date, cells }, input);
  }

  for (const skip of ['날짜\t인시던트번호', '날짜 인시던트번호', '', '   ']) {
    assert.equal(parseLine(skip, t), null, skip);
  }
});

test('findWork: 완료된 작업내용 추출', () => {
  const cases = [
    ['작업내용: web01 등 12대 재설치', 'web01 등 12대 재설치'],
    ['조치 : 메모리 교체', '메모리 교체'],
    ['작업내용\nweb01 재설치 완료', 'web01 재설치 완료'],
    ['안녕하세요\nweb01 등 12대 재설치 완료했습니다', 'web01 등 12대 재설치 완료했습니다'],
    ['web01 재설치 부탁드립니다', ''],
    ['재설치 완료 예정입니다', ''],
    ['작업내용:', ''],
    ['a01 디스크 교체 완료\na02 재기동 완료', 'a01 디스크 교체 완료 / a02 재기동 완료'],
    ['작업내용\n\n부서\n개발팀', ''],
    ['작업내용 : -', ''],
    ['작업내용: 추후 기재 예정', ''],
    ['작업내용: 확인 요청\nweb01 교체 완료', 'web01 교체 완료'],
    ['재설치가 완료되지 않았습니다', ''],
    ['미완료 재설치', ''],
    ['web01 교체 완료 못했습니다', ''],
    ['작업 완료', ''],
    ['조치 완료했습니다', ''],
    ['web01 재설치 했습니다', 'web01 재설치 했습니다'],
    ['web01 디스크 교체하였습니다', 'web01 디스크 교체하였습니다'],
    ['계정 생성되었습니다', '계정 생성되었습니다'],
    ['요청하신 web01 재설치 완료했습니다', '요청하신 web01 재설치 완료했습니다'],
    ['web01 재설치 요청 완료', ''],
    ['담당자1 : web01 재설치 완료', 'web01 재설치 완료'],
    ['web01 재설치 완료되었습니다. 확인 부탁드립니다', 'web01 재설치 완료되었습니다'],
    ['web01 재설치 완료되었습니다.', 'web01 재설치 완료되었습니다'],
    ['Rocky 8.10 재설치 완료', 'Rocky 8.10 재설치 완료'],
    ['2026-12-18 14:30 web01 재설치 완료', '2026-12-18 14:30 web01 재설치 완료'],
    ['http://a.b/c 설정 변경 완료', 'http://a.b/c 설정 변경 완료'],
    ['1팀장 : web01 재설치 완료', '1팀장 : web01 재설치 완료'],
    ['담당자1:web01 재설치 완료', '담당자1:web01 재설치 완료'],
    ['web01 재설치 완료! 확인 부탁드립니다? a02 교체 완료.', 'web01 재설치 완료! / a02 교체 완료']
  ];

  for (const [input, expected] of cases) {
    assert.equal(findWork(input), expected, input);
  }
});

test('pickLearned: 학습한 작업내용 칸 값 판정', () => {
  const cases = [
    ['현상: a 초과\n원인: 분석 중\n상태 안내: 담당자 확인 예정입니다', ''],
    ['현상: a\n조치: web01 등 12대 Rocky 8.10 재설치 완료', 'web01 등 12대 Rocky 8.10 재설치 완료'],
    ['web01 메모리 교체', 'web01 메모리 교체'],
    ['web01 메모리 교체.', 'web01 메모리 교체'],
    ['-', ''],
    ['없음', ''],
    ['', ''],
    [null, ''],
    ['작업내용: web01 메모리 교체 완료', 'web01 메모리 교체 완료']
  ];

  for (const [input, expected] of cases) {
    assert.equal(pickLearned(input), expected, String(input));
  }
});

test('findWork: 기본은 3건·300자, all 은 학습한 범위용으로 모두(중복 제외·순서 유지)', () => {
  const six = ['a01', 'a02', 'a03', 'a04', 'a05', 'a06'].map((s) => `${s} 디스크 교체 완료했습니다`).join('\n');
  assert.equal(findWork(six), 'a01 디스크 교체 완료했습니다 / a02 디스크 교체 완료했습니다 / a03 디스크 교체 완료했습니다');
  const all = findWork(six, { all: true }).split(' / ');
  assert.equal(all.length, 6);
  assert.equal(all[5], 'a06 디스크 교체 완료했습니다');
  assert.equal(findWork('a01 교체 완료했습니다\na01 교체 완료했습니다\na02 교체 완료했습니다', { all: true }), 'a01 교체 완료했습니다 / a02 교체 완료했습니다');
  assert.equal(findWork('', { all: true }), '');
});

test('findWorkInfo: 라벨 줄이 있어도 나머지 완료 줄을 모두 담는다', () => {
  const t = '담당자1 : a01 교체 완료했습니다\n담당자2 : 조치: a02 로그 정리\n조치내용\na03 재기동\na04 설정 변경 완료\n확인 부탁드립니다';
  assert.equal(findWorkInfo(t).text, 'a01 교체 완료했습니다 / a02 로그 정리 / a03 재기동 / a04 설정 변경 완료');
  assert.equal(findWork('a01 교체 완료\n조치: a02 정리'), 'a02 정리', '범위를 학습하지 않은 글은 예전 그대로');
});

test('findWorkInfo: WORK_MAX 를 넘으면 줄 단위로 끊고 cut 표시', () => {
  assert.equal(WORK_MAX, 500);
  const line = (n) => `서버${String(n).padStart(3, '0')} ` + '설정 변경 완료했습니다 '.repeat(4).trim();
  const text = Array.from({ length: 30 }, (_, i) => line(i)).join('\n');
  const r = findWorkInfo(text);
  assert.ok(r.cut);
  assert.ok(r.text.length <= WORK_MAX);
  assert.ok(r.text.split(' / ').every((s) => /^서버\d{3} 설정 변경 완료했습니다/.test(s)), '줄 중간에서 자르지 않음');
  assert.equal(findWorkInfo('a01 교체 완료했습니다').cut, false);
  // 한 줄이 혼자 최대 길이를 넘으면 그 줄을 자른다
  const one = findWorkInfo('디스크 교체 ' + '가'.repeat(600) + ' 완료했습니다');
  assert.equal(one.text.length, WORK_MAX);
  assert.ok(one.cut);
});

test('pickLearned: 여러 줄 칸은 해당 줄을 모두 담는다(3건 제한 없음)', () => {
  const t = ['a01', 'a02', 'a03', 'a04'].map((s) => `${s} 점검 완료`).join('\n');
  assert.equal(pickLearned(t).split(' / ').length, 4);
});

test('rangeWork: 완료 표현이 없는 범위 글에서 쓸 만한 줄만(내용을 만들지 않음)', () => {
  const rw = (t, o) => rangeWork(t, o).text;
  // 작성자·날짜·시각만 있는 줄, 단추 글자, 이름만 있는 줄은 뺀다
  assert.equal(rw('홍길동\n2026-12-18 10:20\n10:20\n수정\n삭제\n디스크 사용량 정상 범위'), '디스크 사용량 정상 범위');
  assert.equal(rw('김철수 (인프라팀)\n로그 보관 주기 7일'), '로그 보관 주기 7일');
  // 요청·예정·부정·질문 글은 뺀다 → 남는 게 없으면 ''
  assert.equal(rw('서버 상태 확인 부탁드립니다\n내일 재기동 예정입니다\n작업은 완료되지 않았습니다\n교체 가능한가요?'), '');
  // 빈 값·"확인 필요" 값은 뺀다
  assert.equal(rw('현상: 서버3 사용량 82% 초과\n원인: 확인 필요\n비고: -\n요청 사항: 상태 확인 부탁드립니다'), '현상: 서버3 사용량 82% 초과');
  // 한 줄 안의 요청 문장만 빼고 나머지는 남긴다
  assert.equal(rw('로그 정리 진행 중입니다. 확인 부탁드립니다.'), '로그 정리 진행 중입니다');
  // 같은 줄은 한 번만, 순서 유지
  assert.equal(rw('설정 확인 중\n설정 확인 중\n패치 대기'), '설정 확인 중 / 패치 대기');
  // stripAuthor: 코멘트의 "작성자 : " 는 떼고, 안 주면(작업내용 칸) 앞 이름을 그대로 둔다
  assert.equal(rw('담당자1 : 디스크 점검 중', { stripAuthor: true }), '디스크 점검 중');
  assert.equal(rw('현상: 디스크 점검 중'), '현상: 디스크 점검 중');
  assert.equal(rw('담당자1 :\n디스크 점검 중', { stripAuthor: true }), '디스크 점검 중');
  assert.equal(rw(''), '');
  assert.equal(rw(null), '');
  assert.equal(rangeWork(Array.from({ length: 70 }, (_, i) => `설정 확인 중 ${i}번 항목`).join('\n')).cut, true);
});

test('formatSummary: 계약 v1 형식과 줄바꿈/구분선 방어', () => {
  const expected = [
    '[업무량요약 v1]',
    '날짜: 2026-12-18',
    '인시던트: REQ-1001',
    '제목: web01 재설치 요청',
    '요청자: 홍길동',
    '부서: 개발1팀',
    '작업내용: web01 등 12대 Rocky 8.10 재설치 완료',
    '출처: 상세',
    '---',
    '날짜: 확인 필요',
    '인시던트: REQ-1002',
    '제목:',
    '요청자:',
    '부서:',
    '작업내용: 확인 필요',
    '출처: 없음'
  ].join('\n');

  const actual = formatSummary([
    {
      date: '2026-12-18',
      no: 'REQ-1001',
      title: 'web01 재설치 요청',
      user: '홍길동',
      dept: '개발1팀',
      work: 'web01 등 12대 Rocky 8.10 재설치 완료',
      src: '상세'
    },
    {
      date: '',
      no: 'REQ-1002',
      title: '',
      user: '',
      dept: '',
      work: '',
      src: '없음'
    }
  ]);

  assert.equal(actual, expected);

  const safe = formatSummary([
    {
      date: '2026-12-18',
      no: 'REQ-1003',
      title: '첫째 줄\n둘째 줄',
      user: '홍길동',
      dept: '개발1팀',
      work: '---',
      src: '코멘트'
    }
  ]);

  assert.equal(safe.includes('제목: 첫째 줄 / 둘째 줄'), true);
  assert.equal(safe.includes('작업내용: ---'), true);
  assert.equal(safe.split('\n').includes('---'), false);
});

test('pickNo: 우선순위·날짜 제외·parseLine 연동', () => {
  const t = new Date(2026, 11, 22);
  const lineCases = [
    ['2026-12-18 REQ-1002', 'REQ-1002'],
    ['REQ-1002', 'REQ-1002'],
    ['12/18\tREQ-1002\t제목', 'REQ-1002'],
    ['2026-12-18', ''],
    ['12월 18일 INC20260001', 'INC20260001']
  ];
  for (const [line, expected] of lineCases) {
    const parsed = parseLine(line, t);
    assert.equal(pickNo(parsed ? parsed.cells : []), expected, line);
  }

  const cellCases = [
    [['2026-12-18'], ''],
    [['20261218'], ''],
    [['2026/12/18'], ''],
    [['2026.12.18'], ''],
    [['123456', 'INC20260001', 'REQ-9'], 'REQ-9'],
    [['123456', 'INC20260001'], 'INC20260001'],
    [['2026-12-18', '20261218', '12345'], '12345'],
    [['제목 [REQ-1002] 건'], 'REQ-1002'],
    [['SR_1234-A'], 'SR_1234-A'],
    [['abc'], ''],
    [[], '']
  ];
  for (const [cells, expected] of cellCases) {
    assert.equal(pickNo(cells), expected, JSON.stringify(cells));
  }
});

test('hasNo: 토큰 경계·대소문자 무시·정규식 이스케이프', () => {
  assert.equal(hasNo('[REQ-100] 서버 점검', 'REQ-100'), true);
  assert.equal(hasNo('req-100', 'REQ-100'), true);
  assert.equal(hasNo('REQ-1001', 'REQ-100'), false);
  assert.equal(hasNo('XREQ-100', 'REQ-100'), false);
  assert.equal(hasNo('REQ-100_1', 'REQ-100'), false);
  assert.equal(hasNo('REQ-100-1', 'REQ-100'), false);
  assert.equal(hasNo('XREQ-100, REQ-100', 'REQ-100'), true);
  assert.equal(hasNo('REQ+100 완료', 'REQ+100'), true);
  assert.equal(hasNo('REQa100 완료', 'REQ.100'), false);
  assert.equal(hasNo('REQ-100', ''), false);
  assert.equal(hasNo('', 'REQ-100'), false);
});
