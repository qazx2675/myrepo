#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""worklog_ai_tsv.py 및 run_worklog_ai.sh 종합 테스트."""

import http.server
import json
import os
import re
import subprocess
import sys
import tempfile
import threading
import unittest
import zipfile
from xml.sax.saxutils import escape

ROOT_DIR = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
sys.path.insert(0, ROOT_DIR)

import worklog_ai_tsv as w

FIXTURE_DIR = os.environ.get(
    "WORKLOG_FIXTURE_DIR",
    "/home/antigravity/.gemini/jetski/brain/v1/default/jetski_remote_agents_3p_devbox/9c4a19dd-b3a0-4fbd-858e-a8a49a3843d3/scratch/worklog-autofill/testdata",
)


def _col_letter(idx):
    s = ""
    n = idx + 1
    while n > 0:
        n, rem = divmod(n - 1, 26)
        s = chr(ord("A") + rem) + s
    return s


def make_test_xlsx(path, sheets):
    """
    표준 라이브러리 zipfile만으로 테스트용 .xlsx 생성.
    sheets: [(name, state, rows, formulas)]
      - rows: list of list of values (str/int/float)
      - formulas: dict {(row_idx_0, col_idx_0): "=..."}
    """
    shared_strings = []
    shared_map = {}

    def intern(s):
        if s not in shared_map:
            shared_map[s] = len(shared_strings)
            shared_strings.append(s)
        return shared_map[s]

    with zipfile.ZipFile(path, "w", zipfile.ZIP_DEFLATED) as zf:
        zf.writestr(
            "_rels/.rels",
            '<?xml version="1.0" encoding="UTF-8"?>'
            '<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">'
            '<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>'
            '</Relationships>',
        )
        wb_sheets = []
        wb_rels = []
        for idx, (sh_name, state, rows, formulas) in enumerate(sheets, 1):
            rid = "rId%d" % idx
            state_attr = (' state="%s"' % state) if state else ""
            wb_sheets.append(
                '<sheet name="%s" sheetId="%d"%s r:id="%s"/>'
                % (escape(sh_name), idx, state_attr, rid)
            )
            wb_rels.append(
                '<Relationship Id="%s" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet%d.xml"/>'
                % (rid, idx)
            )
            row_xml = []
            for r_idx, row in enumerate(rows):
                cells_xml = []
                for c_idx, val in enumerate(row):
                    ref = "%s%d" % (_col_letter(c_idx), r_idx + 1)
                    f_str = (formulas or {}).get((r_idx, c_idx))
                    if f_str:
                        f_body = f_str[1:] if f_str.startswith("=") else f_str
                        v_part = ("<v>%s</v>" % escape(str(val))) if val != "" else ""
                        cells_xml.append('<c r="%s"><f>%s</f>%s</c>' % (ref, escape(f_body), v_part))
                    elif isinstance(val, (int, float)):
                        cells_xml.append('<c r="%s"><v>%s</v></c>' % (ref, val))
                    elif val is not None and val != "":
                        si = intern(str(val))
                        cells_xml.append('<c r="%s" t="s"><v>%d</v></c>' % (ref, si))
                if cells_xml:
                    row_xml.append('<row r="%d">%s</row>' % (r_idx + 1, "".join(cells_xml)))
            zf.writestr(
                "xl/worksheets/sheet%d.xml" % idx,
                '<?xml version="1.0" encoding="UTF-8"?>'
                '<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">'
                '<sheetData>%s</sheetData></worksheet>' % "".join(row_xml),
            )

        ss_rid = "rId%d" % (len(sheets) + 1)
        wb_rels.append(
            '<Relationship Id="%s" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/sharedStrings" Target="sharedStrings.xml"/>'
            % ss_rid
        )
        zf.writestr(
            "xl/workbook.xml",
            '<?xml version="1.0" encoding="UTF-8"?>'
            '<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" '
            'xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">'
            '<sheets>%s</sheets></workbook>' % "".join(wb_sheets),
        )
        zf.writestr(
            "xl/_rels/workbook.xml.rels",
            '<?xml version="1.0" encoding="UTF-8"?>'
            '<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">'
            '%s</Relationships>' % "".join(wb_rels),
        )
        si_xml = "".join("<si><t>%s</t></si>" % escape(s) for s in shared_strings)
        zf.writestr(
            "xl/sharedStrings.xml",
            '<?xml version="1.0" encoding="UTF-8"?>'
            '<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">%s</sst>' % si_xml,
        )


class MockOllamaHandler(http.server.BaseHTTPRequestHandler):
    requests = []

    def do_POST(self):
        length = int(self.headers.get("Content-Length", "0"))
        body = json.loads(self.rfile.read(length).decode("utf-8"))
        self.__class__.requests.append(body)
        user_msg = body["messages"][1]["content"]
        if "REQ9000001" in user_msg:
            ai_obj = {
                "candidate_id": 0,
                "confidence": "sure",
                "work": "web01 등 12대 OS 재설치 (Rocky 8.10)",
                "infra": "가상서버",
                "reason": "OS 재설치 일치",
            }
        elif "REQ9000002" in user_msg:
            # 의도적으로 잘못된 candidate_id 반환 -> 규칙 폴백 검증
            ai_obj = {"candidate_id": 999, "confidence": "sure", "work": "bad", "infra": "임의인프라"}
        else:
            ai_obj = {"candidate_id": -1, "confidence": "unsure", "work": "", "infra": "OO", "reason": "매칭 없음"}
        resp = json.dumps({"message": {"content": json.dumps(ai_obj, ensure_ascii=False)}}, ensure_ascii=False).encode("utf-8")
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(resp)))
        self.end_headers()
        self.wfile.write(resp)

    def log_message(self, fmt, *args):
        return


class TestWorklogAiTsv(unittest.TestCase):
    def setUp(self):
        self._orig_ref_cache = os.environ.get("REF_CACHE")
        os.environ["REF_CACHE"] = ""
        self.tmpdir = tempfile.mkdtemp()
        self.ref_path = os.path.join(self.tmpdir, "기준표.xlsx")
        self.hist_path = os.path.join(self.tmpdir, "과거업무량.xlsx")
        self.inc_path = os.path.join(self.tmpdir, "인시던트목록.xlsx")

        make_test_xlsx(
            self.ref_path,
            [
                ("안내", "", [["설명", "비고", "내용"]], {}),
                (
                    "기준표",
                    "visible",
                    [
                        ["구분", "세부내용", "작업내용", "처리시간"],
                        ["서버운영", "OS 재설치", "OO 등 OO대 OS 재설치 (OO)", "120"],
                        ["", "OS 패치", "OO 서버 OS 보안 패치", ""],
                        ["계정관리", "LDAP 변경", "OO 인프라 LDAP 계정 변경", "=XLOOKUP(D3,기준표!B:B,기준표!D:D)"],
                        ["구분", "세부내용", "작업내용", "처리시간"],  # 반복 제목 스킵 검증
                        ["모니터링", "임계치 점검", "OO 서버 임계치 점검", ""],
                    ],
                    {(3, 3): "=XLOOKUP(D3,기준표!B:B,기준표!D:D)"},
                ),
            ],
        )
        make_test_xlsx(
            self.hist_path,
            [
                ("통계", "", [["항목", "건수", "a", "b", "c", "d", "e", "f", "g"], ["합계", 1, "", "", "", "", "", "", ""]], {}),
                (
                    "2026-11",
                    "visible",
                    [
                        ["날짜", "인프라구분", "구분", "세부내용", "작업내용", "처리시간", "요청자", "부서", "구분(인시던트)"],
                        [46300, "OO", "서버운영", "OS 패치", "app01 서버 OS 보안 패치", 45, "홍길동", "운영팀", "REQ8000001"],
                        [46301, "OO", "서버운영", "OS 패치", "app02 서버 OS 보안 패치", 30, "홍길동", "운영팀", "REQ8000002"],
                        [46302, "OO", "서버운영", "OS 패치", "app03 서버 OS 보안 패치", 30, "홍길동", "운영팀", "REQ9000001"],
                    ],
                    {},
                ),
            ],
        )
        make_test_xlsx(
            self.inc_path,
            [
                ("숨김", "hidden", [["x"], ["y"], ["", "", "REQ0000000", "", "", "", "", "숨김/팀", "", "", "숨김"]], {}),
                (
                    "목록",
                    "visible",
                    [
                        ["인시던트 목록"],
                        ["우선순위", "상태", "번호", "분류", "등록일", "담당", "접수", "요청자/부서", "제목", "위치", "상세 내용"],
                        ["보통", "완료", "REQ9000001", "서버", "", "", "", "가나다/가상1팀/서버파트", "", "", "안녕하세요.\n가상 서버 web01 등 12대, Rocky 8.10 재설치 부탁드립니다.\n감사합니다."],
                        ["보통", "완료", "REQ9000002", "서버", "", "", "", "라마바／가상2팀", "", "", "web02, web03 서버 OS 보안 패치 요청합니다."],
                        ["보통", "완료", "REQ9000003", "서버", "", "", "", "사아자/가상3팀", "", "", "LDAP 계정 변경 요청\t탭포함\n줄바꿈"],
                    ],
                    {},
                ),
            ],
        )

    def tearDown(self):
        import shutil
        if self._orig_ref_cache is None:
            os.environ.pop("REF_CACHE", None)
        else:
            os.environ["REF_CACHE"] = self._orig_ref_cache
        shutil.rmtree(self.tmpdir, ignore_errors=True)

    def test_load_real_worklog_autofill_fixtures(self):
        for fname in ("incident_openpyxl.xlsx", "incident_libreoffice.xlsx", "incident.csv"):
            fpath = os.path.join(FIXTURE_DIR, fname)
            if not os.path.exists(fpath):
                self.skipTest("fixture missing: %s" % fpath)
            items, _ = w.load_incident_file(fpath)
            nos = [it["no"] for it in items]
            self.assertIn("REQ9000001", nos)
            first = items[0]
            self.assertEqual("가나다", first["user"])
            self.assertEqual("가상1팀/서버파트", first["dept"])
            self.assertIn("Rocky 8.10", first["detail"])

    def test_load_reference_sheet_inheritance_and_formula(self):
        refs = w.load_reference_xlsx(self.ref_path)
        self.assertEqual(4, len(refs))
        self.assertEqual("서버운영", refs[1]["gubun"])  # 빈 A열 상속
        self.assertEqual("OS 패치", refs[1]["detail"])
        self.assertEqual("120", refs[0]["time"])
        self.assertEqual("=XLOOKUP(D3,기준표!B:B,기준표!D:D)", refs[2]["time"])

    def test_load_history_skips_stats_and_computes_mode_minutes(self):
        hist = w.load_history_xlsx(self.hist_path)
        self.assertEqual(3, len(hist))
        matcher = w.WorklogMatcher(w.load_reference_xlsx(self.ref_path), hist)
        self.assertEqual(30, matcher.past_minutes("서버운영", "OS 패치"))
        self.assertIn("req9000001", matcher.hist_nos)

    def test_template_extraction_rules(self):
        # 등 + 대수 + OS 버전
        self.assertEqual(
            "web01 등 12대 OS 재설치 (Rocky 8.10)",
            w.fill_template_from_detail("OO 등 OO대 OS 재설치 (OO)", "가상 서버 web01 등 12대, Rocky 8.10 재설치"),
        )
        # 호스트 2대인데 양식에 등/외 없음 -> OO 유지
        self.assertEqual(
            "OO 서버 OS 보안 패치",
            w.fill_template_from_detail("OO 서버 OS 보안 패치", "web02, web03 서버 OS 보안 패치 요청"),
        )
        # 인프라 자리 -> 항상 OO 유지
        self.assertEqual(
            "OO 인프라 LDAP 계정 변경",
            w.fill_template_from_detail("OO 인프라 LDAP 계정 변경", "가상서버 인프라 LDAP 계정 변경"),
        )
        # 장치명(raid0, eth0, REQ)은 대상 호스트 제외
        self.assertEqual(
            "OO 서버 임계치 점검",
            w.fill_template_from_detail("OO 서버 임계치 점검", "raid0, eth0, REQ1234567 임계치 점검"),
        )
        # 버전 변경(->)이면 괄호 OS만 OO 유지하고, 명확한 대상(web01 등)과 대수(2대)는 채운다
        self.assertEqual(
            "web01 등 2대 OS 재설치 (OO)",
            w.fill_template_from_detail("OO 등 OO대 OS 재설치 (OO)", "web01 등 2대 Rocky 8.8 -> Rocky 8.10"),
        )

    def test_shift_formula_and_targets_parsing(self):
        self.assertEqual("=XLOOKUP(D5,기준표!B:B,기준표!D:D)", w.shift_formula("=XLOOKUP(D3,기준표!B:B,기준표!D:D)", 5))
        self.assertEqual("=INDEX('기준표 시트'!$D$2:$D$10,MATCH(C7,'기준표 시트'!A:A,0))", w.shift_formula("=INDEX('기준표 시트'!$D$2:$D$10,MATCH(C3,'기준표 시트'!A:A,0))", 7))

        targets, warns = w.parse_targets_text("2026-12-28 REQ9000001\n20261229 09:30 REQ9000002\n12/30 REQ9000002\n날짜이상줄", year=2026)
        self.assertEqual(3, len(targets))
        self.assertEqual("2026-12-28", targets[0]["date"])
        self.assertEqual("2026-12-29", targets[1]["date"])
        self.assertEqual("2026-12-30", targets[2]["date"])
        self.assertEqual(1, len(warns))

    def test_clean_evidence_strips_greetings_and_signatures(self):
        raw = "안녕하세요.\nweb01 등 12대 Rocky 8.10 재설치 부탁드립니다.\n감사합니다.\n운영팀 홍길동 책임\nuser@example.com"
        cleaned = w.clean_evidence_text(raw, ["corp.local"])
        self.assertIn("web01", cleaned)
        self.assertNotIn("안녕하세요", cleaned)
        self.assertNotIn("홍길동 책임", cleaned)
        self.assertNotIn("user@example.com", cleaned)

    def test_drm_ole_file_error(self):
        bad = os.path.join(self.tmpdir, "drm.xlsx")
        with open(bad, "wb") as f:
            f.write(w.OLE_MAGIC + "EncryptedPackage".encode("utf-16le"))
        with self.assertRaises(w.WorklogXlsxError) as ctx:
            w.load_incident_file(bad)
        self.assertIn("DRM", str(ctx.exception))

    def test_mock_ollama_ai_and_tsv_output(self):
        MockOllamaHandler.requests = []
        server = http.server.HTTPServer(("127.0.0.1", 0), MockOllamaHandler)
        port = server.server_address[1]
        t = threading.Thread(target=server.serve_forever, daemon=True)
        t.start()
        try:
            refs = w.load_reference_xlsx(self.ref_path)
            hist = w.load_history_xlsx(self.hist_path)
            pool, _ = w.merge_incidents([self.inc_path])
            settings = {"infra": ["가상 서버"], "target": 450, "ignore": ["부탁드립니다"]}
            matcher = w.WorklogMatcher(refs, hist, settings)
            targets = [
                {"date": "2026-12-28", "no": "REQ9000001"},
                {"date": "2026-12-28", "no": "REQ9000002"},
                {"date": "2026-12-28", "no": "REQ9999999"},
            ]
            rows, _ = w.process_targets(
                targets, pool, matcher, mode="ai",
                host="127.0.0.1:%d" % port,
                threads=6, num_ctx=8192, start_row=2,
            )
            self.assertEqual(3, len(rows))
            # 요청 옵션 확인
            req0 = MockOllamaHandler.requests[0]
            self.assertEqual("muse-glimmer-1.5:local-6c-r", req0["model"])
            self.assertEqual("low", req0["think"])
            self.assertEqual(6, req0["options"]["num_thread"])
            self.assertEqual(8192, req0["options"]["num_ctx"])
            self.assertEqual(1.0, req0["options"]["temperature"])
            self.assertEqual(64, req0["options"]["top_k"])
            self.assertEqual(0.95, req0["options"]["top_p"])
            self.assertEqual("json", req0["format"])
            # 1행: AI 정상 선택 + 과거에 있음 표시 (Mock AI가 공백 없는 "가상서버" 반환 -> 정확히 일치하지 않으므로 안전하게 OO 유지)
            self.assertEqual("OO", rows[0][1])
            self.assertEqual("서버운영", rows[0][2])
            self.assertEqual("120", rows[0][5])
            self.assertEqual("", rows[0][9])
            self.assertIn("과거에 있음", rows[0][10])
            # 2행: 잘못된 candidate_id -> 규칙 폴백 + 과거 최빈 처리시간 30분 + OO 유지 + 임의 인프라 차단
            self.assertEqual("OO", rows[1][1])
            self.assertEqual("서버운영", rows[1][2])
            self.assertEqual("OS 패치", rows[1][3])
            self.assertEqual("30", rows[1][5])
            self.assertEqual("", rows[1][9])
            self.assertIn("AI잘못된후보(규칙폴백)", rows[1][10])
            # 3행: 첨부에 없음
            self.assertEqual("확인 필요", rows[2][2])
            self.assertEqual("", rows[2][9])
            self.assertIn("첨부에 없음", rows[2][10])

            out_tsv = os.path.join(self.tmpdir, "out.tsv")
            w.write_tsv(rows, out_tsv, include_status=True, encoding="utf-8-sig")
            with open(out_tsv, "rb") as f:
                raw_bytes = f.read()
            self.assertTrue(raw_bytes.startswith(b"\xef\xbb\xbf"))
            lines = raw_bytes.decode("utf-8-sig").splitlines()
            self.assertEqual(4, len(lines))
            self.assertEqual(11, len(lines[0].split("\t")))
            self.assertEqual(["상태", "참고"], lines[0].split("\t")[9:11])

            out_9 = os.path.join(self.tmpdir, "out9.tsv")
            w.write_tsv(rows, out_9, include_status=False, encoding="utf-8-sig")
            with open(out_9, "r", encoding="utf-8-sig") as f:
                lines9 = f.read().splitlines()
            self.assertEqual(9, len(lines9[0].split("\t")))
        finally:
            server.shutdown()
            server.server_close()

    def test_wrapper_dry_run_and_rule_only(self):
        targets_path = os.path.join(self.tmpdir, "targets.txt")
        out_tsv = os.path.join(self.tmpdir, "rule.tsv")
        with open(targets_path, "w", encoding="utf-8") as f:
            f.write("2026-12-28 REQ9000001\n2026-12-28 REQ9000003\n")

        wrapper = os.path.join(ROOT_DIR, "run_worklog_ai.sh")
        res_dry = subprocess.run(
            ["bash", wrapper, "--dry-run", "--ref", self.ref_path, "--history", self.hist_path,
             "--incident", self.inc_path, "--targets", targets_path],
            stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
        )
        self.assertEqual(0, res_dry.returncode, res_dry.stderr)
        self.assertIn("SYSTEM PROMPT", res_dry.stdout)
        self.assertIn("REQ9000001", res_dry.stdout)

        res_rule = subprocess.run(
            ["bash", wrapper, "--mode", "rule-only", "--ref", self.ref_path, "--history", self.hist_path,
             "--incident", self.inc_path, "--targets", targets_path, "--output", out_tsv],
            stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
        )
        self.assertEqual(0, res_rule.returncode, res_rule.stderr)
        with open(out_tsv, "r", encoding="utf-8-sig") as f:
            lines = f.read().splitlines()
        self.assertEqual(3, len(lines))
        # 탭과 줄바꿈이 sanitization되어 정확히 10열 유지
        for line in lines:
            self.assertEqual(11, len(line.split("\t")))
        # REQ9000003(row index 3 in Excel): XLOOKUP 수식 D3 -> D3
        self.assertIn("=XLOOKUP(D3,기준표!B:B,기준표!D:D)", lines[2])

    def test_compact_detail_for_prompt_keeps_head_keyword_and_tail(self):
        filler = "\n".join("일반 로그 라인 %d: 정상 동작 확인 완료." % i for i in range(400))
        detail = (
            "요청 시작: 가상 서버 점검\n"
            + filler
            + "\n핵심 작업: web01 서버 OS 패치 적용 필요합니다.\n"
            + filler
            + "\n마감 요청: 오늘 중 처리 바랍니다."
        )
        cands = [{"gubun": "서버운영", "detail": "OS 패치"}]
        compacted = w.compact_detail_for_prompt(detail, max_chars=900, cands=cands)
        self.assertIn("원문", compacted)
        self.assertIn("요청 시작", compacted)
        self.assertIn("OS 패치", compacted)
        self.assertLessEqual(len(compacted), 1100)

    def test_20020_cell_incident_xlsx_and_multi_file_merge(self):
        # 1,820 rows x 11 cols = 20,020 cells (실제 대량 파일 시뮬레이션)
        big_inc = os.path.join(self.tmpdir, "인시던트_대용량_1.xlsx")
        inc2 = os.path.join(self.tmpdir, "인시던트_날짜2.xlsx")
        rows = [["대용량 목록"], ["c%d" % i for i in range(11)]]
        long_note = ("상세 로그 항목입니다. " * 20) + "web01 서버 OS 보안 패치 요청합니다."
        for i in range(1818):
            rows.append([
                "보통", "완료", "REQ%07d" % (1000000 + i), "서버", "2026-12-20",
                "담당", "접수", "사용자%d/운영팀" % i, "제목%d" % i, "위치", long_note,
            ])
        make_test_xlsx(big_inc, [("목록", "visible", rows, {})])
        make_test_xlsx(
            inc2,
            [(
                "목록",
                "visible",
                [
                    ["추가 목록"],
                    ["c%d" % i for i in range(11)],
                    # 중복 번호: 빈 상세 내용은 기존 값 유지, 비어 있지 않은 요청자는 덮어쓰기
                    ["보통", "완료", "REQ1000000", "", "", "", "", "새요청자/신규팀", "", "", ""],
                    ["보통", "완료", "REQ2000001", "", "", "", "", "이영희/인프라팀", "", "", "web02 등 3대 OS 재설치 (Rocky 8.10)"],
                ],
                {},
            )],
        )
        # only_cols 검증: A열(0), D열(3) 등은 메모리에서 제외되어 빈 문자열이어야 함
        raw_sheets = w.read_xlsx_sheets(
            big_inc, visible_only=True, keep_formulas=False,
            max_col=w.CSV_COL_DETAIL + 1,
            only_cols=(w.CSV_COL_NO, w.CSV_COL_USER, w.CSV_COL_DETAIL),
        )
        sample_row = raw_sheets[0][1][2]
        self.assertEqual("", sample_row[0])
        self.assertEqual("REQ1000000", sample_row[w.CSV_COL_NO])
        self.assertEqual("", sample_row[3])
        self.assertIn("OS 보안 패치", sample_row[w.CSV_COL_DETAIL])

        pool, order, stats = w.merge_incidents_with_stats([big_inc, inc2])
        self.assertEqual(2, len(stats))
        self.assertEqual(1818, stats[0]["count"])
        self.assertEqual(1, stats[1]["merged"])
        self.assertEqual(1, stats[1]["added"])
        self.assertEqual(1819, len(order))
        merged = pool["req1000000"]
        self.assertEqual("새요청자", merged["user"])
        self.assertIn("OS 보안 패치", merged["detail"])
        self.assertIn("req2000001", pool)

    def test_interactive_script_sh_with_two_incidents_and_pasted_targets(self):
        inc2 = os.path.join(self.tmpdir, "인시던트목록_2.xlsx")
        make_test_xlsx(
            inc2,
            [(
                "목록",
                "visible",
                [
                    ["추가 목록"],
                    ["우선순위", "상태", "번호", "분류", "등록일", "담당", "접수", "요청자/부서", "제목", "위치", "상세 내용"],
                    ["보통", "완료", "REQ9000010", "서버", "", "", "", "김철수/개발팀", "", "", "web09 등 2대 Rocky 8.10 OS 재설치 요청"],
                ],
                {},
            )],
        )
        out_tsv = os.path.join(self.tmpdir, "interactive.tsv")
        # script.sh 대화형 read 순서 (과거업무량 제외):
        # 1) ref (따옴표 감싼 경로 테스트)
        # 2) incident #1, incident #2, 빈 줄(Enter)
        # 3) targets 선택: 2 (직접 붙여넣기) -> 2줄 -> 빈 줄(Enter)
        # 4) settings (Enter = 생략)
        # 5) output TSV 경로
        # 6) mode 선택: 3 (rule-only)
        stdin_data = "\n".join([
            '"%s"' % self.ref_path,
            self.inc_path,
            inc2,
            "",
            "2",
            "2026-12-28 REQ9000001",
            "2026-12-29 REQ9000010",
            "",
            "3",
            "",
        ])
        script_sh = os.path.join(ROOT_DIR, "script.sh")
        res = subprocess.run(
            ["bash", script_sh, "--output", out_tsv],
            input=stdin_data,
            stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
        )
        self.assertEqual(0, res.returncode, res.stderr + res.stdout)
        self.assertIn("과거=제외", res.stderr)
        self.assertIn("인시던트=2개", res.stderr)
        self.assertIn("think=low", res.stderr)
        self.assertIn("[1/3]", res.stderr)
        self.assertIn("[2/3]", res.stderr)
        self.assertIn("[3/3]", res.stderr)
        with open(out_tsv, "r", encoding="utf-8-sig") as f:
            lines = f.read().splitlines()
        self.assertEqual(3, len(lines))
        self.assertIn("REQ9000001", lines[1])
        self.assertIn("REQ9000010", lines[2])
        self.assertEqual(11, len(lines[1].split("\t")))
        self.assertEqual(11, len(lines[2].split("\t")))
        work_dir = os.path.join(self.tmpdir, "interactive_work")
        conv_dir = os.path.join(work_dir, "01_converted_tsv")
        sum_dir = os.path.join(work_dir, "03_final_summary")
        self.assertTrue(os.path.isfile(os.path.join(conv_dir, "기준표.tsv")))
        self.assertFalse(os.path.exists(os.path.join(conv_dir, "과거업무량.tsv")))
        self.assertTrue(os.path.isfile(os.path.join(conv_dir, "인시던트_병합.tsv")))
        inc_tsvs = [n for n in os.listdir(conv_dir) if n.startswith("인시던트_0")]
        self.assertEqual(2, len(inc_tsvs))
        self.assertIn("필터링 합계: 전체 4건 -> 유지 2건 (2건 제외)", res.stderr)
        with open(os.path.join(conv_dir, "인시던트_병합.tsv"), "r", encoding="utf-8-sig") as f:
            merged_txt = f.read()
        self.assertIn("REQ9000001", merged_txt)
        self.assertIn("REQ9000010", merged_txt)
        self.assertNotIn("REQ9000002", merged_txt)
        self.assertNotIn("REQ9000003", merged_txt)
        self.assertTrue(os.path.isfile(os.path.join(sum_dir, "확인필요_목록.tsv")))
        with open(os.path.join(sum_dir, "최종요약.txt"), "r", encoding="utf-8-sig") as f:
            sum_txt = f.read()
            self.assertIn("과거업무량 : (제외됨)", sum_txt)
            self.assertIn("targets필터: 전체 4건 -> 일치 2건 유지, 2건 제외", sum_txt)

    def test_targets_exact_filtering_and_zero_match_file(self):
        inc_a = os.path.join(self.tmpdir, "inc_a.xlsx")
        inc_b = os.path.join(self.tmpdir, "inc_b.xlsx")
        make_test_xlsx(
            inc_a,
            [(
                "목록",
                "visible",
                [
                    ["제목"],
                    ["c%d" % i for i in range(11)],
                    ["보통", "완료", "REQ123", "", "", "", "", "가/팀", "", "", "부분일치 오탐 테스트"],
                    ["보통", "완료", "REQ1234", "", "", "", "", "나/팀", "", "", "web01 서버 OS 보안 패치 요청"],
                    ["보통", "완료", "REQ9999", "", "", "", "", "다/팀", "", "", "본문에 REQ1234 언급만 있는 무관 행"],
                ],
                {},
            )],
        )
        make_test_xlsx(
            inc_b,
            [(
                "목록",
                "visible",
                [
                    ["제목"],
                    ["c%d" % i for i in range(11)],
                    ["보통", "완료", "REQ5555", "", "", "", "", "라/팀", "", "", "일치 0건 파일 테스트"],
                ],
                {},
            )],
        )
        targets_path = os.path.join(self.tmpdir, "targets_filter.txt")
        with open(targets_path, "w", encoding="utf-8") as f:
            f.write("2026-12-28 req1234\n")
        out_tsv = os.path.join(self.tmpdir, "filtered.tsv")
        res = subprocess.run(
            [
                sys.executable, os.path.join(ROOT_DIR, "worklog_ai_tsv.py"),
                "--mode", "rule-only",
                "--ref", self.ref_path,
                "--incident", inc_a, inc_b,
                "--targets", targets_path,
                "--output", out_tsv,
                "--work-dir", os.path.join(self.tmpdir, "filtered_work"),
            ],
            stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
        )
        self.assertEqual(0, res.returncode, res.stderr)
        self.assertIn("필터링 합계: 전체 4건 -> 유지 1건 (3건 제외)", res.stderr)
        conv_dir = os.path.join(self.tmpdir, "filtered_work", "01_converted_tsv")
        with open(os.path.join(conv_dir, "인시던트_01_inc_a.tsv"), "r", encoding="utf-8-sig") as f:
            inc1_txt = f.read()
        self.assertIn("REQ1234", inc1_txt)
        self.assertNotIn("REQ123\t", inc1_txt)
        self.assertNotIn("REQ9999", inc1_txt)
        with open(os.path.join(conv_dir, "인시던트_02_inc_b.tsv"), "r", encoding="utf-8-sig") as f:
            inc2_lines = f.read().splitlines()
        self.assertEqual(1, len(inc2_lines))  # header only (0 matched)
        with open(os.path.join(conv_dir, "인시던트_병합.tsv"), "r", encoding="utf-8-sig") as f:
            merged_lines = f.read().splitlines()
        self.assertEqual(2, len(merged_lines))  # header + REQ1234 only

    def test_full_3stage_ai_pipeline_and_consolidation(self):
        # consolidate_final_row & needs_review_row 단위 검증
        cleaned = w.consolidate_final_row([
            "2026-12-28", "", "서버운영", "OS 패치", "web01\t패치\n완료",
            "30", "홍길동", "운영팀", "REQ1", "", "추정 / AI판단(OS/패치 일치) / 추정 / 과거추정시간",
        ])
        self.assertEqual("OO", cleaned[1])
        self.assertEqual("web01 패치 완료", cleaned[4])
        self.assertEqual("", cleaned[9])
        self.assertEqual("추정 / AI판단(OS/패치 일치) / 과거추정시간", cleaned[10])
        self.assertTrue(w.needs_review_row(cleaned))
        # 과거추정시간 단독이면 확인 필요로 오탐하지 않아야 함
        clean_ok = cleaned[:9] + ["", "AI판단(OS/패치 일치) / 과거추정시간"]
        self.assertFalse(w.needs_review_row(clean_ok))

        MockOllamaHandler.requests = []
        server = http.server.HTTPServer(("127.0.0.1", 0), MockOllamaHandler)
        port = server.server_address[1]
        t = threading.Thread(target=server.serve_forever, daemon=True)
        t.start()
        try:
            targets_path = os.path.join(self.tmpdir, "targets_3stage.txt")
            with open(targets_path, "w", encoding="utf-8") as f:
                f.write("2026-12-28 REQ9000001\n2026-12-28 REQ9000002\n2026-12-28 REQ9999999\n")
            out_dir = os.path.join(self.tmpdir, "dir.with.dot")
            out_tsv = os.path.join(out_dir, "final.tsv")
            script_sh = os.path.join(ROOT_DIR, "script.sh")
            res = subprocess.run(
                [
                    "bash", script_sh, "--mode", "ai",
                    "--host", "127.0.0.1:%d" % port,
                    "--ref", self.ref_path, "--history", self.hist_path,
                    "--incident", self.inc_path, "--targets", targets_path,
                    "--output", out_tsv,
                ],
                stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
            )
            self.assertEqual(0, res.returncode, res.stderr)
            work_dir = os.path.join(out_dir, "final_work")
            # Stage 1: 기준표 수식 보존 확인
            with open(os.path.join(work_dir, "01_converted_tsv", "기준표.tsv"), "r", encoding="utf-8-sig") as f:
                ref_tsv_txt = f.read()
            self.assertIn("=XLOOKUP(D3,기준표!B:B,기준표!D:D)", ref_tsv_txt)
            # Stage 2: AI 로그 JSONL 검증 (첨부없음 1건은 AI 호출 안 함 -> 2줄)
            self.assertTrue(os.path.isfile(os.path.join(work_dir, "02_ai_calls", "system_prompt.txt")))
            with open(os.path.join(work_dir, "02_ai_calls", "ai_log.jsonl"), "r", encoding="utf-8") as f:
                log_recs = [json.loads(line) for line in f if line.strip()]
            self.assertEqual(2, len(log_recs))
            self.assertEqual("ok", log_recs[0]["status"])
            self.assertEqual("REQ9000001", log_recs[0]["no"])
            self.assertEqual("invalid_candidate", log_recs[1]["status"])
            self.assertEqual("REQ9000002", log_recs[1]["no"])
            # Stage 3: 확인필요 목록 및 최종요약 검증
            with open(os.path.join(work_dir, "03_final_summary", "확인필요_목록.tsv"), "r", encoding="utf-8-sig") as f:
                rev_lines = f.read().splitlines()
            self.assertEqual(3, len(rev_lines))  # header + REQ9000002 + REQ9999999
            self.assertIn("REQ9000002", rev_lines[1])
            self.assertIn("REQ9999999", rev_lines[2])
            with open(os.path.join(work_dir, "03_final_summary", "최종요약.txt"), "r", encoding="utf-8-sig") as f:
                sum_txt = f.read()
            self.assertIn("정상=1 / 매칭없음=0 / 잘못된후보(폴백)=1 / 오류(폴백)=0 / 첨부없음=1", sum_txt)
            self.assertIn("전체 3건 | 확정 1건", sum_txt)

            # --no-work-dir 검증
            out_nowork = os.path.join(self.tmpdir, "nowork.tsv")
            res_nw = subprocess.run(
                [
                    "bash", script_sh, "--mode", "rule-only", "--no-work-dir",
                    "--ref", self.ref_path, "--history", self.hist_path,
                    "--incident", self.inc_path, "--targets", targets_path,
                    "--output", out_nowork,
                ],
                stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
            )
            self.assertEqual(0, res_nw.returncode, res_nw.stderr)
            self.assertFalse(os.path.exists(os.path.join(self.tmpdir, "nowork_work")))
        finally:
            server.shutdown()
            server.server_close()

    def test_think_default_and_http400_fallback(self):
        import contextlib
        import io

        recorded = []

        class FallbackHandler(http.server.BaseHTTPRequestHandler):
            def do_POST(self):
                length = int(self.headers.get("Content-Length", "0"))
                body = json.loads(self.rfile.read(length).decode("utf-8"))
                recorded.append(body)
                if "think" in body:
                    err = json.dumps({"error": "model does not support thinking"}).encode("utf-8")
                    self.send_response(400)
                    self.send_header("Content-Type", "application/json")
                    self.send_header("Content-Length", str(len(err)))
                    self.end_headers()
                    self.wfile.write(err)
                    return
                ok_obj = {"candidate_id": 0, "confidence": "sure", "work": "ok", "infra": "OO", "reason": "ok"}
                resp = json.dumps({"message": {"content": json.dumps(ok_obj)}}).encode("utf-8")
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(resp)))
                self.end_headers()
                self.wfile.write(resp)

            def log_message(self, fmt, *args):
                return

        server = http.server.HTTPServer(("127.0.0.1", 0), FallbackHandler)
        port = server.server_address[1]
        t = threading.Thread(target=server.serve_forever, daemon=True)
        t.start()
        try:
            # 1) think="default" -> 요청 JSON에 think 키가 아예 없어야 함 (1회 호출로 성공)
            res_def = w.call_ollama_chat(
                "127.0.0.1:%d" % port, "muse-glimmer-1.5:local-6c",
                "sys", "usr", 6, 8192, 10, think="default",
            )
            self.assertEqual(0, res_def["candidate_id"])
            self.assertEqual(1, len(recorded))
            self.assertNotIn("think", recorded[0])
            self.assertEqual(1.0, recorded[0]["options"]["temperature"])

            # 2) think="low" + HTTP 400 "does not support thinking" -> 경고 출력 후 think 없이 1회 재시도
            recorded.clear()
            err_buf = io.StringIO()
            with contextlib.redirect_stderr(err_buf):
                res_fb = w.call_ollama_chat(
                    "127.0.0.1:%d" % port, "muse-glimmer-1.5:local-6c",
                    "sys", "usr", 6, 8192, 10, think="low",
                )
            self.assertEqual(0, res_fb["candidate_id"])
            self.assertEqual(2, len(recorded))
            self.assertEqual("low", recorded[0]["think"])
            self.assertNotIn("think", recorded[1])
            self.assertIn("fix_glimmer_thinking.sh", err_buf.getvalue())
        finally:
            server.shutdown()
            server.server_close()

    def test_script_sh_think_level_overrides(self):
        script_sh = os.path.join(ROOT_DIR, "script.sh")
        env = os.environ.copy()
        env["THINK_LEVEL"] = "medium"
        res_env = subprocess.run(
            ["bash", script_sh, "--dry-run", "--ref", self.ref_path, "--history", self.hist_path, "--incident", self.inc_path],
            env=env, stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
        )
        self.assertEqual(0, res_env.returncode, res_env.stderr)
        self.assertIn("think=medium", res_env.stderr)
        self.assertIn("모델=muse-glimmer-1.5:local-6c-r", res_env.stderr)

        res_cli = subprocess.run(
            ["bash", script_sh, "--dry-run", "--think", "high", "--ref", self.ref_path, "--history", self.hist_path, "--incident", self.inc_path],
            env=env, stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
        )
        self.assertEqual(0, res_cli.returncode, res_cli.stderr)
        self.assertIn("think=high", res_cli.stderr)

        res_bad = subprocess.run(
            ["bash", script_sh, "--dry-run", "--think", "none", "--ref", self.ref_path, "--history", self.hist_path, "--incident", self.inc_path],
            stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
        )
        self.assertNotEqual(0, res_bad.returncode)

    def test_streaming_on_row_and_max_items_cli(self):
        out_tsv = os.path.join(self.tmpdir, "stream.tsv")
        res = subprocess.run(
            [
                sys.executable, os.path.join(ROOT_DIR, "worklog_ai_tsv.py"),
                "--mode", "rule-only",
                "--ref", self.ref_path, "--history", self.hist_path,
                "--incident", self.inc_path,
                "--max-items", "1",
                "--output", out_tsv,
            ],
            stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
        )
        self.assertEqual(0, res.returncode, res.stderr)
        with open(out_tsv, "r", encoding="utf-8-sig") as f:
            lines = f.read().splitlines()
        self.assertEqual(2, len(lines))  # header + 1 item

        seen = []
        refs = w.load_reference_xlsx(self.ref_path)
        hist = w.load_history_xlsx(self.hist_path)
        pool, _ = w.merge_incidents([self.inc_path])
        matcher = w.WorklogMatcher(refs, hist)
        w.process_targets(
            [{"date": "2026-12-28", "no": "REQ9000001"}, {"date": "2026-12-28", "no": "REQ9000002"}],
            pool, matcher, mode="rule-only", on_row=lambda r: seen.append(r),
        )
        self.assertEqual(2, len(seen))

    def test_compact_prompt_reduction_and_script_knobs(self):
        self.assertEqual("hybrid", w.DEFAULT_MODE)
        self.assertEqual("id-only", w.DEFAULT_PROMPT_MODE)
        self.assertEqual(6, w.DEFAULT_TOP_K)
        self.assertEqual(1500, w.DEFAULT_MAX_DETAIL_CHARS)
        self.assertEqual(8192, w.DEFAULT_NUM_CTX)

        self.assertLess(len(w.ID_ONLY_SYSTEM_PROMPT), len(w.COMPACT_SYSTEM_PROMPT))
        self.assertLess(len(w.COMPACT_SYSTEM_PROMPT), len(w.DEFAULT_SYSTEM_PROMPT) * 0.45)
        self.assertNotIn('"work"', w.ID_ONLY_SYSTEM_PROMPT)
        self.assertNotIn('"infra"', w.ID_ONLY_SYSTEM_PROMPT)
        self.assertNotIn('"reason"', w.ID_ONLY_SYSTEM_PROMPT)
        self.assertNotIn('"reason"', w.COMPACT_SYSTEM_PROMPT)
        self.assertIn('"reason"', w.DEFAULT_SYSTEM_PROMPT)

        inc = {"no": "REQ9000001", "user": "홍길동", "dept": "운영팀", "detail": "web01 OS 패치"}
        cands = [{"id": 0, "gubun": "서버운영", "detail": "OS 패치", "template": "OO 서버 OS 패치", "points": 80, "why": ""}]
        up_id_only = w.build_user_prompt(inc, "web01 OS 패치", cands, [], ["가상 서버"], [], prompt_mode="id-only")
        up_compact = w.build_user_prompt(inc, "web01 OS 패치", cands, [], ["가상 서버"], [], prompt_mode="compact")
        up_full = w.build_user_prompt(inc, "web01 OS 패치", cands, [], ["가상 서버"], [], prompt_mode="full")
        self.assertLess(len(up_id_only), len(up_compact))
        self.assertLess(len(up_compact), len(up_full) * 0.5)
        self.assertNotIn("[과거]", up_id_only)
        self.assertNotIn("[인프라]", up_id_only)
        self.assertNotIn("[제외]", up_id_only)
        self.assertNotIn("홍길동", up_id_only)
        self.assertIn("[인프라] 가상 서버", up_compact)
        self.assertNotIn("[과거]", up_compact)
        self.assertNotIn("[제외]", up_compact)
        self.assertNotIn("홍길동", up_compact)
        self.assertIn("(유사 과거 업무량 없음)", up_full)
        self.assertIn("홍길동", up_full)

        script_sh = os.path.join(ROOT_DIR, "script.sh")
        res_def = subprocess.run(
            ["bash", script_sh, "--dry-run", "--ref", self.ref_path, "--incident", self.inc_path],
            stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
        )
        self.assertEqual(0, res_def.returncode, res_def.stderr)
        self.assertIn("모드=dry-run", res_def.stderr)
        self.assertIn("prompt=id-only / top_k=6 / detail=1500자 / ctx=자동(2048~8192)", res_def.stderr)
        self.assertNotIn('"work"', res_def.stdout.split("--- USER PROMPT ---")[0])

        res_cli = subprocess.run(
            [
                "bash", script_sh, "--dry-run",
                "--prompt-mode", "full", "--top-k", "4", "--max-detail-chars", "600",
                "--ref", self.ref_path, "--incident", self.inc_path,
            ],
            stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
        )
        self.assertEqual(0, res_cli.returncode, res_cli.stderr)
        self.assertIn("prompt=full / top_k=4 / detail=600자 / ctx=자동(2048~8192)", res_cli.stderr)
        self.assertIn('"reason"', res_cli.stdout)

        res_bad = subprocess.run(
            ["bash", script_sh, "--dry-run", "--prompt-mode", "bad", "--ref", self.ref_path, "--incident", self.inc_path],
            stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
        )
        self.assertNotEqual(0, res_bad.returncode)

    def test_hybrid_mode_rule_confirmed_skips_ai_and_ambiguous_calls_ai(self):
        inc_hyb = os.path.join(self.tmpdir, "inc_hybrid.xlsx")
        make_test_xlsx(
            inc_hyb,
            [(
                "목록",
                "visible",
                [
                    ["제목"],
                    ["c%d" % i for i in range(11)],
                    ["보통", "완료", "REQ9000001", "", "", "", "", "가나다/운영팀", "", "", "안녕하세요.\n가상 서버 web01 등 12대, Rocky 8.10 OS 재설치 부탁드립니다.\n감사합니다."],
                    ["보통", "완료", "REQ9000020", "", "", "", "", "홍길동/개발팀", "", "", "서버 점검 작업 요청합니다"],
                ],
                {},
            )],
        )
        targets_path = os.path.join(self.tmpdir, "targets_hybrid.txt")
        with open(targets_path, "w", encoding="utf-8") as f:
            f.write(
                "2026-12-28 REQ9000001\n"
                "2026-12-28 REQ9000020\n"
                "2026-12-29 REQ9000020\n"
                "2026-12-29 REQ9999999\n"
            )

        recorded = []

        class IdOnlyHandler(http.server.BaseHTTPRequestHandler):
            def do_POST(self):
                length = int(self.headers.get("Content-Length", "0"))
                body = json.loads(self.rfile.read(length).decode("utf-8"))
                recorded.append(body)
                ai_obj = {"candidate_id": 1, "confidence": "sure"}
                resp = json.dumps({"message": {"content": json.dumps(ai_obj)}}, ensure_ascii=False).encode("utf-8")
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(resp)))
                self.end_headers()
                self.wfile.write(resp)

            def log_message(self, fmt, *args):
                return

        server = http.server.HTTPServer(("127.0.0.1", 0), IdOnlyHandler)
        port = server.server_address[1]
        t = threading.Thread(target=server.serve_forever, daemon=True)
        t.start()
        try:
            out_tsv = os.path.join(self.tmpdir, "hybrid_out.tsv")
            script_sh = os.path.join(ROOT_DIR, "script.sh")
            # --mode, --prompt-mode 생략 -> 기본값(hybrid + id-only) 검증
            res = subprocess.run(
                [
                    "bash", script_sh,
                    "--host", "127.0.0.1:%d" % port,
                    "--ref", self.ref_path,
                    "--incident", inc_hyb,
                    "--targets", targets_path,
                    "--output", out_tsv,
                ],
                stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
            )
            self.assertEqual(0, res.returncode, res.stderr)
            self.assertIn("모드=hybrid", res.stderr)
            self.assertIn("prompt=id-only", res.stderr)
            self.assertIn("규칙확정", res.stderr)

            # REQ9000001(확실)는 AI 미호출, REQ9000020(애매) 중복 2행은 각각 AI 호출 -> 총 2회
            self.assertEqual(2, len(recorded))
            for req in recorded:
                self.assertEqual(w.ID_ONLY_SYSTEM_PROMPT, req["messages"][0]["content"])
                self.assertIn("REQ9000020", req["messages"][1]["content"])
                self.assertNotIn("REQ9000001", req["messages"][1]["content"])
                self.assertIn(req["options"]["num_ctx"], (2048, 4096, 8192))

            with open(out_tsv, "r", encoding="utf-8-sig") as f:
                lines = f.read().splitlines()
            self.assertEqual(5, len(lines))  # header + 4 targets (중복 행 유지)
            row1 = lines[1].split("\t")
            self.assertEqual("서버운영", row1[2])
            self.assertEqual("OS 재설치", row1[3])
            self.assertEqual("web01 등 12대 OS 재설치 (Rocky 8.10)", row1[4])
            self.assertEqual("", row1[9])
            self.assertIn("규칙확정(", row1[10])
            self.assertNotIn("추정", row1[10])

            row2 = lines[2].split("\t")
            row3 = lines[3].split("\t")
            self.assertEqual("OS 패치", row2[3])
            self.assertEqual("OO 서버 OS 보안 패치", row2[4])
            self.assertEqual("", row2[9])
            self.assertIn("AI판단(ID)", row2[10])
            self.assertIn("중복 2", row2[10])
            self.assertEqual("2026-12-29", row3[0])
            self.assertEqual("", row3[9])
            self.assertIn("AI판단(ID)", row3[10])
            self.assertIn("중복 2", row3[10])

            work_dir = os.path.join(self.tmpdir, "hybrid_out_work")
            with open(os.path.join(work_dir, "02_ai_calls", "ai_log.jsonl"), "r", encoding="utf-8") as f:
                log_recs = [json.loads(line) for line in f if line.strip()]
            self.assertEqual(2, len(log_recs))
            self.assertTrue(all(r["no"] == "REQ9000020" for r in log_recs))
            self.assertTrue(all(r.get("prompt_mode") == "id-only" for r in log_recs))

            with open(os.path.join(work_dir, "03_final_summary", "최종요약.txt"), "r", encoding="utf-8-sig") as f:
                sum_txt = f.read()
            self.assertIn("규칙확정(AI생략)=1 / AI호출=2", sum_txt)
            self.assertIn("첨부없음=1", sum_txt)
        finally:
            server.shutdown()
            server.server_close()

    def test_id_only_mode_ignores_ai_work_and_num_ctx_knobs(self):
        recorded = []

        class HallucinatingWorkHandler(http.server.BaseHTTPRequestHandler):
            def do_POST(self):
                length = int(self.headers.get("Content-Length", "0"))
                body = json.loads(self.rfile.read(length).decode("utf-8"))
                recorded.append(body)
                # "가상 서버"는 matcher.infra_list 및 REQ9000001 원문에 모두 존재하므로
                # id-only 가 infra/reason 을 진짜로 무시하는지 검증할 수 있다.
                ai_obj = {
                    "candidate_id": 0,
                    "confidence": "sure",
                    "work": "HALLUCINATED",
                    "infra": "가상 서버",
                    "reason": "HALLUCINATED_REASON",
                }
                resp = json.dumps({"message": {"content": json.dumps(ai_obj)}}, ensure_ascii=False).encode("utf-8")
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(resp)))
                self.end_headers()
                self.wfile.write(resp)

            def log_message(self, fmt, *args):
                return

        server = http.server.HTTPServer(("127.0.0.1", 0), HallucinatingWorkHandler)
        port = server.server_address[1]
        t = threading.Thread(target=server.serve_forever, daemon=True)
        t.start()
        try:
            refs = w.load_reference_xlsx(self.ref_path)
            pool, _ = w.merge_incidents([self.inc_path])
            matcher = w.WorklogMatcher(refs, [], {"infra": ["가상 서버"]})
            rows, _ = w.process_targets(
                [{"date": "2026-12-28", "no": "REQ9000001"}],
                pool, matcher, mode="ai", prompt_mode="id-only",
                host="127.0.0.1:%d" % port, num_ctx=4096,
            )
            self.assertEqual(1, len(rows))
            self.assertEqual("web01 등 12대 OS 재설치 (Rocky 8.10)", rows[0][4])
            self.assertNotIn("HALLUCINATED", rows[0][4])
            self.assertEqual("OO", rows[0][1])
            self.assertEqual("", rows[0][9])
            self.assertIn("AI판단(ID)", rows[0][10])
            self.assertNotIn("HALLUCINATED", rows[0][10])
            self.assertEqual(4096, recorded[0]["options"]["num_ctx"])
        finally:
            server.shutdown()
            server.server_close()

        script_sh = os.path.join(ROOT_DIR, "script.sh")
        # NUM_CTX="" 기본 -> 8192(기본)
        env_empty = os.environ.copy()
        env_empty["NUM_CTX"] = ""
        res_empty = subprocess.run(
            ["bash", script_sh, "--dry-run", "--ref", self.ref_path, "--incident", self.inc_path],
            env=env_empty, stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
        )
        self.assertEqual(0, res_empty.returncode, res_empty.stderr)
        self.assertIn("ctx=자동(2048~8192)", res_empty.stderr)

        # NUM_CTX=4096 환경변수
        env_ctx = os.environ.copy()
        env_ctx["NUM_CTX"] = "4096"
        res_env = subprocess.run(
            ["bash", script_sh, "--dry-run", "--ref", self.ref_path, "--incident", self.inc_path],
            env=env_ctx, stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
        )
        self.assertEqual(0, res_env.returncode, res_env.stderr)
        self.assertIn("ctx=4096", res_env.stderr)

        # CLI --num-ctx 오버라이드
        res_cli = subprocess.run(
            ["bash", script_sh, "--dry-run", "--num-ctx", "6144", "--ref", self.ref_path, "--incident", self.inc_path],
            env=env_ctx, stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
        )
        self.assertEqual(0, res_cli.returncode, res_cli.stderr)
        self.assertIn("ctx=6144", res_cli.stderr)

        # 앞자리 0(0800, 08) 입력 시 Bash 8진수 오류 없이 통과
        res_leading_zero = subprocess.run(
            ["bash", script_sh, "--dry-run", "--num-ctx", "0800", "--top-k", "08",
             "--ref", self.ref_path, "--incident", self.inc_path],
            stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
        )
        self.assertEqual(0, res_leading_zero.returncode, res_leading_zero.stderr)

        # 잘못된 --num-ctx / NUM_CTX / 누락 값 / --mode 차단
        for bad_args, extra_env in [
            (["--num-ctx", "100"], None),
            (["--num-ctx", "abc"], None),
            (["--num-ctx"], None),
            ([], {"NUM_CTX": "abc"}),
            (["--mode", "bad"], None),
        ]:
            env_use = os.environ.copy()
            if extra_env:
                env_use.update(extra_env)
            res_bad = subprocess.run(
                ["bash", script_sh, "--dry-run", "--ref", self.ref_path, "--incident", self.inc_path] + bad_args,
                env=env_use, stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
            )
            self.assertNotEqual(0, res_bad.returncode, "expected failure for %r %r" % (bad_args, extra_env))

    def test_id_only_and_hybrid_edge_cases(self):
        from unittest import mock

        refs = w.load_reference_xlsx(self.ref_path)
        pool, _ = w.merge_incidents([self.inc_path])
        matcher = w.WorklogMatcher(refs, [], {"infra": ["가상 서버"]})

        # 1) id-only: -1(no_match), 999(invalid_candidate 폴백), unsure
        responses = [
            {"candidate_id": -1, "confidence": "sure"},
            {"candidate_id": 999, "confidence": "sure"},
            {"candidate_id": 0, "confidence": "unsure"},
        ]
        call_idx = [0]

        def fake_caller(*args, **kwargs):
            res = responses[call_idx[0]]
            call_idx[0] += 1
            return res

        stats = {"ai_ok": 0, "ai_no_match": 0, "ai_invalid_candidate": 0, "ai_error": 0,
                 "rule_only": 0, "hybrid_rule": 0, "missing": 0, "elapsed_sec": 0.0}
        rows, _ = w.process_targets(
            [
                {"date": "2026-12-28", "no": "REQ9000001"},
                {"date": "2026-12-28", "no": "REQ9000001"},
                {"date": "2026-12-28", "no": "REQ9000001"},
            ],
            pool, matcher, mode="ai", prompt_mode="id-only", ai_caller=fake_caller, stats_out=stats,
        )
        self.assertEqual(3, call_idx[0])
        self.assertEqual("", rows[0][9])
        self.assertIn("확인 필요", rows[0][10])
        self.assertIn("AI매칭없음", rows[0][10])
        self.assertEqual("", rows[1][9])
        self.assertIn("확인 필요", rows[1][10])
        self.assertIn("AI잘못된후보(규칙폴백)", rows[1][10])
        self.assertEqual("OS 재설치", rows[1][3])
        self.assertEqual("", rows[2][9])
        self.assertTrue(rows[2][10].startswith("추정"))
        self.assertIn("AI판단(ID)", rows[2][10])
        self.assertEqual(1, stats["ai_no_match"])
        self.assertEqual(1, stats["ai_invalid_candidate"])
        self.assertEqual(1, stats["ai_ok"])

        # 2) hybrid 경계: 60 vs 54 -> 규칙확정(AI 미호출), 60 vs 55 -> 애매(AI 호출)
        cand_a = {
            "id": 0,
            "gubun": refs[0]["gubun"],
            "detail": refs[0]["detail"],
            "template": refs[0]["template"],
            "time": refs[0].get("time", ""),
            "points": 60,
            "base_points": 60,
            "why": "",
            "freq": 0,
        }
        cand_b_54 = dict(cand_a, id=1, points=54, base_points=54)
        cand_b_55 = dict(cand_a, id=1, points=55, base_points=55)

        def rank_for_54(clean_text, top_k=6, hist_m=3):
            unsure = cand_b_54["points"] > cand_a["points"] * 0.9
            return clean_text, [cand_a, cand_b_54], [], unsure

        def rank_for_55(clean_text, top_k=6, hist_m=3):
            unsure = cand_b_55["points"] > cand_a["points"] * 0.9
            return clean_text, [cand_a, cand_b_55], [], unsure

        boundary_calls = [0]

        def count_caller(*args, **kwargs):
            boundary_calls[0] += 1
            return {"candidate_id": 0, "confidence": "sure"}

        orig_rank = matcher.rank
        try:
            matcher.rank = rank_for_54
            r54, _ = w.process_targets(
                [{"date": "2026-12-28", "no": "REQ9000001"}],
                pool, matcher, mode="hybrid", prompt_mode="id-only", ai_caller=count_caller,
            )
            self.assertEqual(0, boundary_calls[0])
            self.assertEqual("", r54[0][9])
            self.assertIn("규칙확정(60점)", r54[0][10])

            matcher.rank = rank_for_55
            r55, _ = w.process_targets(
                [{"date": "2026-12-28", "no": "REQ9000001"}],
                pool, matcher, mode="hybrid", prompt_mode="id-only", ai_caller=count_caller,
            )
            self.assertEqual(1, boundary_calls[0])
            self.assertEqual("", r55[0][9])
            self.assertIn("AI판단(ID)", r55[0][10])
        finally:
            matcher.rank = orig_rank

        # 3) hybrid 0 AI 호출 + 중복 규칙확정 행 유지 + ai_log.jsonl 빈 파일 생성/종료
        targets_zero = os.path.join(self.tmpdir, "targets_zero.txt")
        with open(targets_zero, "w", encoding="utf-8") as f:
            f.write("2026-12-28 REQ9000001\n2026-12-29 REQ9000001\n")
        out_zero = os.path.join(self.tmpdir, "hybrid_zero.tsv")
        zero_reqs = []

        class RecordingHandler(http.server.BaseHTTPRequestHandler):
            def do_POST(self):
                length = int(self.headers.get("Content-Length", "0"))
                zero_reqs.append(json.loads(self.rfile.read(length).decode("utf-8")))
                resp = json.dumps({"message": {"content": '{"candidate_id": 0, "confidence": "sure"}'}}).encode("utf-8")
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(resp)))
                self.end_headers()
                self.wfile.write(resp)

            def log_message(self, fmt, *args):
                return

        server = http.server.HTTPServer(("127.0.0.1", 0), RecordingHandler)
        port = server.server_address[1]
        t = threading.Thread(target=server.serve_forever, daemon=True)
        t.start()
        try:
            script_sh = os.path.join(ROOT_DIR, "script.sh")
            res_zero = subprocess.run(
                ["bash", script_sh, "--host", "127.0.0.1:%d" % port,
                 "--ref", self.ref_path, "--incident", self.inc_path,
                 "--targets", targets_zero, "--output", out_zero],
                stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
            )
            self.assertEqual(0, res_zero.returncode, res_zero.stderr)
            self.assertEqual(0, len(zero_reqs))
            zero_work = os.path.join(self.tmpdir, "hybrid_zero_work")
            with open(os.path.join(zero_work, "02_ai_calls", "ai_log.jsonl"), "r", encoding="utf-8") as f:
                self.assertEqual("", f.read())
            with open(os.path.join(zero_work, "03_final_summary", "최종요약.txt"), "r", encoding="utf-8-sig") as f:
                self.assertIn("규칙확정(AI생략)=2 / AI호출=0", f.read())
            with open(out_zero, "r", encoding="utf-8-sig") as f:
                zero_lines = f.read().splitlines()
            self.assertEqual(3, len(zero_lines))
            self.assertIn("중복 2", zero_lines[1])
            self.assertIn("중복 2", zero_lines[2])

            # 4) script.sh --num-ctx 6144 가 실제 Ollama 요청 options.num_ctx 로 전달됨
            out_ctx = os.path.join(self.tmpdir, "ai_ctx.tsv")
            res_ctx = subprocess.run(
                ["bash", script_sh, "--mode", "ai", "--num-ctx", "6144",
                 "--host", "127.0.0.1:%d" % port,
                 "--ref", self.ref_path, "--incident", self.inc_path,
                 "--targets", targets_zero, "--output", out_ctx],
                stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
            )
            self.assertEqual(0, res_ctx.returncode, res_ctx.stderr)
            self.assertEqual(2, len(zero_reqs))
            self.assertTrue(all(r["options"]["num_ctx"] == 6144 for r in zero_reqs))

            # 5) 대화형 모드: step 4 빈 Enter -> RUN_MODE 유지, 잘못된 입력(9) -> WARN 출력 후 유지
            out_inter = os.path.join(self.tmpdir, "inter_keep.tsv")
            env_ai = os.environ.copy()
            env_ai["RUN_MODE"] = "ai"
            user_input = "\n".join([
                self.ref_path,
                self.inc_path,
                "",
                "1", targets_zero,
                "9",  # 4) 실행 모드 잘못된 입력 -> WARN 후 ai 유지
                "",   # 5) 추론 강도 Enter -> low
            ]) + "\n"
            res_inter = subprocess.run(
                ["bash", script_sh, "--host", "127.0.0.1:%d" % port, "--output", out_inter],
                input=user_input, env=env_ai,
                stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
            )
            self.assertEqual(0, res_inter.returncode, res_inter.stderr)
            self.assertIn("[WARN] 알 수 없는 선택(9)", res_inter.stderr)
            self.assertIn("모드=ai", res_inter.stderr)

            out_enter = os.path.join(self.tmpdir, "inter_enter.tsv")
            user_enter = "\n".join([
                self.ref_path,
                self.inc_path,
                "",
                "1", targets_zero,
                "",  # 4) 실행 모드 Enter -> hybrid
                "",  # 5) 추론 강도 Enter -> low
            ]) + "\n"
            res_enter = subprocess.run(
                ["bash", script_sh, "--host", "127.0.0.1:%d" % port, "--output", out_enter],
                input=user_enter,
                stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
            )
            self.assertEqual(0, res_enter.returncode, res_enter.stderr)
            self.assertIn("모드=hybrid", res_enter.stderr)
        finally:
            server.shutdown()
            server.server_close()

        # 6) KeyboardInterrupt 시 ai_log.jsonl 종료 및 부분 Stage 3 요약 저장
        inc_kb = os.path.join(self.tmpdir, "inc_kb.xlsx")
        make_test_xlsx(
            inc_kb,
            [
                (
                    "목록",
                    "visible",
                    [
                        ["인시던트 목록"],
                        ["우선순위", "상태", "번호", "분류", "등록일", "담당", "접수", "요청자/부서", "제목", "위치", "상세 내용"],
                        ["보통", "완료", "REQ9000001", "서버", "", "", "", "가나다/팀", "", "", "가상 서버 web01 등 12대, Rocky 8.10 재설치 부탁드립니다."],
                        ["보통", "완료", "REQ9000020", "서버", "", "", "", "홍길동/팀", "", "", "간단 요청 확인 부탁드립니다."],
                    ],
                    {},
                ),
            ],
        )
        targets_kb = os.path.join(self.tmpdir, "targets_kb.txt")
        with open(targets_kb, "w", encoding="utf-8") as f:
            f.write("2026-12-28 REQ9000001\n2026-12-28 REQ9000020\n")
        out_kb = os.path.join(self.tmpdir, "kb_out.tsv")
        kb_work = os.path.join(self.tmpdir, "kb_work")
        with mock.patch.object(w, "call_ollama_chat", side_effect=KeyboardInterrupt):
            rc = w.main([
                "--mode", "hybrid", "--prompt-mode", "id-only",
                "--ref", self.ref_path, "--incident", inc_kb,
                "--targets", targets_kb, "--output", out_kb, "--work-dir", kb_work,
            ])
        self.assertEqual(130, rc)
        with open(os.path.join(kb_work, "03_final_summary", "최종요약.txt"), "r", encoding="utf-8-sig") as f:
            kb_sum = f.read()
        self.assertIn("규칙확정(AI생략)=1 / AI호출=0", kb_sum)
        self.assertTrue(os.path.isfile(os.path.join(kb_work, "02_ai_calls", "ai_log.jsonl")))

    def test_laya_parallel_and_script_integration(self):
        import socketserver
        import time
        from unittest import mock

        # 1) Ordered payload + _parse_int_id safety
        cands = [
            {"id": 5, "gubun": "G5", "detail": "D5", "template": "T5"},
            {"id": 1, "gubun": "G1", "detail": "D1", "template": "T1"},
            {"id": 0, "gubun": "G0", "detail": "D0", "template": "T0"},
        ]
        pl = w.build_laya_payload("테스트 상세", cands)
        self.assertEqual(["5", "1", "0", "-1"], list(pl["questions"]["pick"]["criteria"].keys()))
        self.assertIsNone(w._parse_int_id(True))
        self.assertIsNone(w._parse_int_id("--1"))
        self.assertEqual(-1, w._parse_int_id("-1"))
        self.assertEqual(5, w._parse_int_id("5"))

        # 2) Threaded mock /v1/systemone server measuring real concurrency
        state = {"active": 0, "peak": 0, "calls": 0, "keys_seen": []}
        lock = threading.Lock()

        class ThreadedHTTPServer(socketserver.ThreadingMixIn, http.server.HTTPServer):
            daemon_threads = True

        class LayaHandler(http.server.BaseHTTPRequestHandler):
            def do_GET(self):
                if self.path == "/health":
                    body = json.dumps({"status": "ok"}).encode("utf-8")
                    self.send_response(200)
                    self.send_header("Content-Type", "application/json")
                    self.send_header("Content-Length", str(len(body)))
                    self.end_headers()
                    self.wfile.write(body)
                    return
                self.send_response(404)
                self.end_headers()

            def do_POST(self):
                length = int(self.headers.get("Content-Length", "0"))
                req = json.loads(self.rfile.read(length).decode("utf-8"))
                crit_keys = list(req["questions"]["pick"]["criteria"].keys())
                with lock:
                    state["active"] += 1
                    state["calls"] += 1
                    state["keys_seen"].append(crit_keys)
                    if state["active"] > state["peak"]:
                        state["peak"] = state["active"]
                try:
                    time.sleep(0.18)
                    st_txt = req["state"]
                    if "NOMATCH" in st_txt:
                        ans = {"choice": "-1", "verdict": "unsure", "answer_confidence": 0.40}
                    elif "UNSURE" in st_txt:
                        ans = {"choice": crit_keys[0], "verdict": "unsure", "answer_confidence": 0.51}
                    else:
                        ans = {"choice": crit_keys[0], "answer_confidence": 0.88}
                    body = json.dumps({"model": "laya-multilingual-fp32", "answers": {"pick": ans}}, ensure_ascii=False).encode("utf-8")
                    self.send_response(200)
                    self.send_header("Content-Type", "application/json")
                    self.send_header("Content-Length", str(len(body)))
                    self.end_headers()
                    self.wfile.write(body)
                finally:
                    with lock:
                        state["active"] -= 1

            def log_message(self, fmt, *args):
                return

        inc_laya = os.path.join(self.tmpdir, "inc_laya.xlsx")
        make_test_xlsx(
            inc_laya,
            [
                (
                    "목록",
                    "visible",
                    [
                        ["인시던트 목록"],
                        ["우선순위", "상태", "번호", "분류", "등록일", "담당", "접수", "요청자/부서", "제목", "위치", "상세 내용"],
                        ["보통", "완료", "REQ9000001", "서버", "", "", "", "가나다/팀", "", "", "가상 서버 web01 등 12대, Rocky 8.10 재설치 부탁드립니다."],
                        ["보통", "완료", "REQ9100001", "서버", "", "", "", "홍길동/팀", "", "", "간단 요청 A 확인"],
                        ["보통", "완료", "REQ9100002", "서버", "", "", "", "홍길동/팀", "", "", "NOMATCH 전혀 무관한 문장"],
                        ["보통", "완료", "REQ9100003", "서버", "", "", "", "홍길동/팀", "", "", "UNSURE 애매한 요청 B"],
                        ["보통", "완료", "REQ9100004", "서버", "", "", "", "홍길동/팀", "", "", "간단 요청 C 확인"],
                    ],
                    {},
                ),
            ],
        )
        targets_laya = os.path.join(self.tmpdir, "targets_laya.txt")
        with open(targets_laya, "w", encoding="utf-8") as f:
            f.write(
                "2026-12-28 REQ9000001\n"
                "2026-12-28 REQ9100001\n"
                "2026-12-28 REQ9100002\n"
                "2026-12-28 REQ9100003\n"
                "2026-12-28 REQ9100004\n"
                "2026-12-29 REQ9100001\n"  # 중복 행 유지
            )

        server = ThreadedHTTPServer(("127.0.0.1", 0), LayaHandler)
        port = server.server_address[1]
        t = threading.Thread(target=server.serve_forever, daemon=True)
        t.start()
        try:
            laya_url = "http://127.0.0.1:%d/v1/systemone" % port
            out_tsv = os.path.join(self.tmpdir, "laya_out.tsv")
            script_sh = os.path.join(ROOT_DIR, "script.sh")
            t0 = time.time()
            res = subprocess.run(
                [
                    "bash", script_sh,
                    "--laya-url", laya_url,
                    "--laya-workers", "4",
                    "--laya-sure-threshold", "0.60",
                    "--ref", self.ref_path,
                    "--incident", inc_laya,
                    "--targets", targets_laya,
                    "--output", out_tsv,
                ],
                stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
            )
            elapsed = time.time() - t0
            self.assertEqual(0, res.returncode, res.stderr)
            self.assertIn("엔진=Laya-FP32-ONNX / workers=4", res.stderr)
            self.assertNotIn("Ollama API", res.stderr)
            # 5 ambiguous rows (including duplicate REQ9100001) called in parallel; REQ9000001 skipped
            self.assertEqual(5, state["calls"])
            self.assertGreaterEqual(state["peak"], 2, "expected true concurrent calls to Laya server")
            # Sequential + subprocess startup would be much slower; peak>=2 above proves concurrency
            self.assertLess(elapsed, 1.50, "expected parallel speedup, got %.3fs" % elapsed)
            self.assertTrue(all(ks[-1] == "-1" for ks in state["keys_seen"]))

            with open(out_tsv, "r", encoding="utf-8-sig") as f:
                lines = f.read().splitlines()
            self.assertEqual(7, len(lines))  # header + 6 rows in FIFO order
            # Verify exact FIFO order & duplicate preservation
            got_nos = [ln.split("\t")[8] for ln in lines[1:]]
            self.assertEqual(
                ["REQ9000001", "REQ9100001", "REQ9100002", "REQ9100003", "REQ9100004", "REQ9100001"],
                got_nos,
            )
            self.assertEqual(["상태", "참고"], lines[0].split("\t")[9:11])
            self.assertEqual("", lines[1].split("\t")[9])
            self.assertIn("규칙확정(", lines[1].split("\t")[10])
            self.assertEqual("", lines[2].split("\t")[9])
            self.assertIn("AI판단(ID)", lines[2].split("\t")[10])
            self.assertIn("중복 2", lines[2].split("\t")[10])
            self.assertEqual("", lines[3].split("\t")[9])
            self.assertIn("AI매칭없음", lines[3].split("\t")[10])
            self.assertEqual("", lines[4].split("\t")[9])
            self.assertTrue(lines[4].split("\t")[10].startswith("추정"))
            self.assertEqual("", lines[6].split("\t")[9])
            self.assertIn("중복 2", lines[6].split("\t")[10])

            work_dir = os.path.join(self.tmpdir, "laya_out_work")
            with open(os.path.join(work_dir, "02_ai_calls", "ai_log.jsonl"), "r", encoding="utf-8") as f:
                logs = [json.loads(ln) for ln in f if ln.strip()]
            self.assertEqual(5, len(logs))
            self.assertTrue(all(r.get("engine") == "laya-onnx" for r in logs))
            self.assertTrue(all(r.get("model") == "laya-multilingual-fp32" for r in logs))

            # --dry-run with --laya-url outputs JSON payload preview
            res_dry = subprocess.run(
                [
                    "bash", script_sh, "--dry-run", "--laya-url", laya_url,
                    "--ref", self.ref_path, "--incident", inc_laya, "--targets", targets_laya,
                ],
                stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
            )
            self.assertEqual(0, res_dry.returncode, res_dry.stderr)
            self.assertIn("laya-multilingual-fp32", res_dry.stdout)

            # Invalid Laya flags rejected
            for bad in (["--laya-workers", "0"], ["--laya-sure-threshold", "1.5"]):
                res_bad = subprocess.run(
                    ["bash", script_sh, "--dry-run", "--laya-url", laya_url, "--ref", self.ref_path, "--incident", inc_laya] + bad,
                    stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
                )
                self.assertNotEqual(0, res_bad.returncode, bad)

            # KeyboardInterrupt in parallel Laya path returns 130 cleanly
            kb_out = os.path.join(self.tmpdir, "laya_kb.tsv")
            kb_work = os.path.join(self.tmpdir, "laya_kb_work")
            with mock.patch.object(w, "call_laya_systemone", side_effect=KeyboardInterrupt):
                rc = w.main([
                    "--mode", "hybrid", "--laya-url", laya_url, "--laya-workers", "4",
                    "--ref", self.ref_path, "--incident", inc_laya,
                    "--targets", targets_laya, "--output", kb_out, "--work-dir", kb_work,
                ])
            self.assertEqual(130, rc)
            self.assertTrue(os.path.isfile(os.path.join(kb_work, "03_final_summary", "최종요약.txt")))
        finally:
            server.shutdown()
            server.server_close()

    def test_date_only_blank_row_status_note_cols_and_incident_progress(self):
        import io as _io

        # 1) parse_targets_text: 날짜만 있는 줄 허용(경고 없음), 잘못된 줄은 여전히 경고 후 스킵
        targets, warns = w.parse_targets_text(
            "2026-12-28\n"
            "2026-12-28 REQ9000001\n"
            "12/29\n"
            "20261230 REQ9000002\n"
            "2026-99-99\n"
            "날짜이상줄\n",
            year=2026,
        )
        self.assertEqual(4, len(targets))
        self.assertEqual(2, len(warns))
        self.assertTrue(targets[0].get("blank"))
        self.assertEqual("", targets[0]["no"])
        self.assertEqual("REQ9000001", targets[1]["no"])
        self.assertTrue(targets[2].get("blank"))
        self.assertEqual("REQ9000002", targets[3]["no"])

        # 2) process_targets: 날짜 한 줄은 11열 모두 완전 빈 줄(\t*10),
        #    상태(10열)=비움, 참고(11열)=추정/AI판단 등, 순차 진행상황은 인시던트 기준 [1/2], [2/2] + "처리 중..." 출력
        refs = w.load_reference_xlsx(self.ref_path)
        pool, _ = w.merge_incidents([self.inc_path])
        matcher = w.WorklogMatcher(refs, [], {})
        prog = _io.StringIO()
        ai_calls = []

        def fake_ai(*args, **kwargs):
            ai_calls.append(1)
            return {"candidate_id": 1, "confidence": "unsure"}

        stats = {}
        rows, _ = w.process_targets(
            targets=targets,
            pool=pool,
            matcher=matcher,
            mode="ai",
            prompt_mode="id-only",
            ai_caller=fake_ai,
            progress_stream=prog,
            stats_out=stats,
        )
        # AI는 실제 인시던트 2건만 호출 (빈 줄 2건 미호출)
        self.assertEqual(2, len(ai_calls))
        self.assertEqual(2, stats["blank"])
        self.assertEqual(4, len(rows))
        # 빈 줄 0, 2번은 11열 모두 완전 공백
        self.assertEqual([""] * 11, rows[0])
        self.assertEqual([""] * 11, rows[2])
        self.assertFalse(w.needs_review_row(rows[0]))
        self.assertFalse(w.needs_review_row(rows[2]))
        # 실제 인시던트 1, 3번은 10열(상태)="" / 11열(참고)="추정 / AI판단(ID)..."
        for r_idx in (1, 3):
            self.assertEqual(11, len(rows[r_idx]))
            self.assertEqual("", rows[r_idx][9])
            self.assertIn("추정", rows[r_idx][10])
            self.assertIn("AI판단(ID)", rows[r_idx][10])

        # 진행 출력은 인시던트 기준 (총 2건: [1/2], [2/2]) 및 순차 시작 "처리 중..." 포함
        prog_txt = prog.getvalue()
        self.assertIn("[1/2] REQ9000001 처리 중...", prog_txt)
        self.assertIn("[1/2] REQ9000001 -> ", prog_txt)
        self.assertIn("완성: 2026-12-28 |", prog_txt)
        self.assertIn("| 참고: 추정 / AI판단(ID)", prog_txt)
        self.assertIn("[2/2] REQ9000002 처리 중...", prog_txt)
        self.assertIn("[2/2] REQ9000002 -> ", prog_txt)
        self.assertNotIn("/4]", prog_txt)

        # 3) TSV 출력 확인: 헤더 11열(상태, 참고), 빈 줄은 탭 10개뿐인 완전 공백 행
        out_tsv = os.path.join(self.tmpdir, "blank_rows.tsv")
        w.write_tsv(rows, out_tsv, include_status=True, encoding="utf-8-sig")
        with open(out_tsv, "r", encoding="utf-8-sig") as f:
            tsv_lines = f.read().splitlines()
        self.assertEqual(5, len(tsv_lines))
        self.assertEqual(w.DEFAULT_OUTPUT_HEADER_11, tsv_lines[0].split("\t"))
        self.assertEqual("\t" * 10, tsv_lines[1])
        self.assertEqual("\t" * 10, tsv_lines[3])

        # 4) --dry-run 은 맨 앞 날짜 빈 줄을 건너뛰고 첫 실제 인시던트로 미리보기 생성
        t_path = os.path.join(self.tmpdir, "targets_leading_blank.txt")
        with open(t_path, "w", encoding="utf-8") as f:
            f.write("2026-12-28\n2026-12-28 REQ9000001\n")
        res_dry = subprocess.run(
            [
                sys.executable, os.path.join(ROOT_DIR, "worklog_ai_tsv.py"),
                "--dry-run", "--ref", self.ref_path, "--incident", self.inc_path, "--targets", t_path,
            ],
            stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
        )
        self.assertEqual(0, res_dry.returncode, res_dry.stderr)
        self.assertIn("[대상 번호: REQ9000001]", res_dry.stdout)

    def test_adv_advisor_mode_in_ai_and_hybrid(self):
        self.assertEqual("medium", w.resolve_adv_think("low", ""))
        self.assertEqual("medium", w.resolve_adv_think("default", ""))
        self.assertEqual("high", w.resolve_adv_think("high", ""))
        self.assertEqual("xhigh", w.resolve_adv_think("low", "xhigh"))

        recorded = []

        class AdvMockHandler(http.server.BaseHTTPRequestHandler):
            def do_POST(self):
                length = int(self.headers.get("Content-Length", "0"))
                body = json.loads(self.rfile.read(length).decode("utf-8"))
                recorded.append(body)
                msg = body["messages"][1]["content"]
                th = body.get("think", "")
                if "REQ9000001" in msg:
                    # 1차 low에서 바로 sure -> 어드바이저 재호출 없어야 함
                    ai_obj = {"candidate_id": 0, "confidence": "sure"}
                elif "REQ9200001" in msg:
                    # 1차 low에서는 unsure -> 어드바이저(medium/high)에서 sure 확정
                    ai_obj = {"candidate_id": 1, "confidence": "unsure" if th == "low" else "sure"}
                else:
                    # 1차 low에서는 -1(매칭없음) -> 어드바이저에서 1 확정
                    ai_obj = {"candidate_id": -1, "confidence": "unsure"} if th == "low" else {"candidate_id": 1, "confidence": "sure"}
                resp = json.dumps({"message": {"content": json.dumps(ai_obj)}}, ensure_ascii=False).encode("utf-8")
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(resp)))
                self.end_headers()
                self.wfile.write(resp)

            def log_message(self, fmt, *args):
                return

        inc_adv = os.path.join(self.tmpdir, "inc_adv.xlsx")
        make_test_xlsx(
            inc_adv,
            [
                (
                    "목록",
                    "visible",
                    [
                        ["인시던트 목록"],
                        ["우선순위", "상태", "번호", "분류", "등록일", "담당", "접수", "요청자/부서", "제목", "위치", "상세 내용"],
                        ["보통", "완료", "REQ9000001", "서버", "", "", "", "가나다/팀", "", "", "가상 서버 web01 등 12대, Rocky 8.10 재설치 부탁드립니다."],
                        ["보통", "완료", "REQ9200001", "서버", "", "", "", "홍길동/팀", "", "", "간단 요청 애매1 확인"],
                        ["보통", "완료", "REQ9200002", "서버", "", "", "", "김철수/팀", "", "", "간단 요청 애매2 확인"],
                    ],
                    {},
                ),
            ],
        )
        t_adv = os.path.join(self.tmpdir, "targets_adv.txt")
        with open(t_adv, "w", encoding="utf-8") as f:
            f.write("2026-12-28 REQ9000001\n2026-12-28 REQ9200001\n2026-12-28 REQ9200002\n")

        server = http.server.HTTPServer(("127.0.0.1", 0), AdvMockHandler)
        port = server.server_address[1]
        t = threading.Thread(target=server.serve_forever, daemon=True)
        t.start()
        try:
            script_sh = os.path.join(ROOT_DIR, "script.sh")
            # 1) 일반(ai) 모드 + --adv (기본 medium)
            out_ai = os.path.join(self.tmpdir, "adv_ai.tsv")
            res_ai = subprocess.run(
                [
                    "bash", script_sh, "--mode", "ai", "--adv",
                    "--host", "127.0.0.1:%d" % port,
                    "--ref", self.ref_path, "--incident", inc_adv,
                    "--targets", t_adv, "--output", out_ai,
                ],
                stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
            )
            self.assertEqual(0, res_ai.returncode, res_ai.stderr)
            self.assertIn("think=low->medium(ADV)", res_ai.stderr)
            self.assertIn("어드바이저 재판단 중... (think=medium)", res_ai.stderr)
            # REQ9000001: low 1회 / REQ9200001: low+medium 2회 / REQ9200002: low+medium 2회 => 총 5회
            self.assertEqual(["low", "low", "medium", "low", "medium"], [r.get("think") for r in recorded])
            with open(out_ai, "r", encoding="utf-8-sig") as f:
                ai_lines = f.read().splitlines()
            self.assertNotIn("어드바이저", ai_lines[1].split("\t")[10])
            self.assertIn("어드바이저(medium)", ai_lines[2].split("\t")[10])
            self.assertIn("어드바이저(medium)", ai_lines[3].split("\t")[10])
            with open(os.path.join(self.tmpdir, "adv_ai_work", "02_ai_calls", "ai_log.jsonl"), "r", encoding="utf-8") as f:
                ai_logs = [json.loads(ln) for ln in f if ln.strip()]
            self.assertEqual([False, True, True], [r.get("adv_used") for r in ai_logs])
            self.assertEqual(["", "unsure", "no_match"], [r.get("adv_trigger") for r in ai_logs])
            with open(os.path.join(self.tmpdir, "adv_ai_work", "03_final_summary", "최종요약.txt"), "r", encoding="utf-8-sig") as f:
                ai_sum = f.read()
            self.assertIn("어드바이저=2", ai_sum)

            # 2) 하이브리드(hybrid) 모드 + --adv --think high (규칙확정 1건 생략, 애매 2건만 low->high)
            recorded[:] = []
            out_hyb = os.path.join(self.tmpdir, "adv_hyb.tsv")
            res_hyb = subprocess.run(
                [
                    "bash", script_sh, "--mode", "hybrid", "--adv", "--think", "high",
                    "--host", "127.0.0.1:%d" % port,
                    "--ref", self.ref_path, "--incident", inc_adv,
                    "--targets", t_adv, "--output", out_hyb,
                ],
                stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
            )
            self.assertEqual(0, res_hyb.returncode, res_hyb.stderr)
            self.assertIn("think=low->high(ADV)", res_hyb.stderr)
            # REQ9000001 규칙확정(AI생략), 애매 2건 각각 low->high => 총 4회
            self.assertEqual(["low", "high", "low", "high"], [r.get("think") for r in recorded])
            with open(out_hyb, "r", encoding="utf-8-sig") as f:
                hyb_lines = f.read().splitlines()
            self.assertIn("규칙확정(", hyb_lines[1].split("\t")[10])
            self.assertIn("어드바이저(high)", hyb_lines[2].split("\t")[10])
            self.assertIn("어드바이저(high)", hyb_lines[3].split("\t")[10])

            # 3) 잘못된 --adv-think 차단
            res_bad = subprocess.run(
                ["bash", script_sh, "--dry-run", "--adv", "--adv-think", "bad", "--ref", self.ref_path, "--incident", inc_adv],
                stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
            )
            self.assertNotEqual(0, res_bad.returncode)
        finally:
            server.shutdown()
            server.server_close()

    def test_script_sh_bare_filename_and_default_targets_txt(self):
        import shutil

        # 스크립트 폴더에 xlsx + targets.txt를 두고, 다른 cwd에서 실행해도 파일명만 입력 + Enter=targets.txt 동작 검증
        bundle_dir = os.path.join(self.tmpdir, "script_dir_case")
        other_cwd = os.path.join(self.tmpdir, "other_cwd")
        os.makedirs(bundle_dir, exist_ok=True)
        os.makedirs(other_cwd, exist_ok=True)
        shutil.copy2(os.path.join(ROOT_DIR, "script.sh"), os.path.join(bundle_dir, "script.sh"))
        shutil.copy2(os.path.join(ROOT_DIR, "worklog_ai_tsv.py"), os.path.join(bundle_dir, "worklog_ai_tsv.py"))
        shutil.copy2(self.ref_path, os.path.join(bundle_dir, "기준표.xlsx"))
        shutil.copy2(self.inc_path, os.path.join(bundle_dir, "인시던트목록.xlsx"))
        with open(os.path.join(bundle_dir, "targets.txt"), "w", encoding="utf-8") as f:
            f.write("2026-12-28 REQ9000001\n")

        # 1) 3번 메뉴에서 Enter만 입력 -> 기본 targets.txt 자동 선택
        out_enter = os.path.join(other_cwd, "bare_enter.tsv")
        inp_enter = "\n".join([
            "기준표.xlsx",
            "인시던트목록.xlsx",
            "",
            "",         # 3) Enter = targets.txt
            "3",        # 4) rule-only
        ]) + "\n"
        res1 = subprocess.run(
            ["bash", os.path.join(bundle_dir, "script.sh"), "--output", out_enter],
            input=inp_enter, cwd=other_cwd,
            stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
        )
        self.assertEqual(0, res1.returncode, res1.stderr)
        self.assertIn("기본 대상 파일 선택됨", res1.stdout)
        self.assertIn("완료 시각:", res1.stderr)
        self.assertIn("총 소요", res1.stderr)
        self.assertEqual("12.3s", w._fmt_elapsed(12.3))
        self.assertEqual("2m 05.0s", w._fmt_elapsed(125.0))
        self.assertEqual("1h 02m 03.4s", w._fmt_elapsed(3723.4))
        with open(out_enter, "r", encoding="utf-8-sig") as f:
            lines1 = f.read().splitlines()
        self.assertEqual(2, len(lines1))  # header + REQ9000001 only (targets.txt 필터 적용됨)
        self.assertEqual("REQ9000001", lines1[1].split("\t")[8])

        # 2) 3번 메뉴에서 1 선택 후 Enter -> 기본 targets.txt 자동 선택
        out_opt1 = os.path.join(other_cwd, "bare_opt1.tsv")
        inp_opt1 = "\n".join([
            "기준표.xlsx",
            "인시던트목록.xlsx",
            "",
            "1",
            "",         # Enter = targets.txt
            "3",        # 4) rule-only
        ]) + "\n"
        res2 = subprocess.run(
            ["bash", os.path.join(bundle_dir, "script.sh"), "--output", out_opt1],
            input=inp_opt1, cwd=other_cwd,
            stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
        )
        self.assertEqual(0, res2.returncode, res2.stderr)
        with open(out_opt1, "r", encoding="utf-8-sig") as f:
            lines2 = f.read().splitlines()
        self.assertEqual(2, len(lines2))
        self.assertEqual("REQ9000001", lines2[1].split("\t")[8])

    def test_auto_sabu1_icdt_interactive_adv_and_auto_num_ctx(self):
        import shutil

        # 1) compute_auto_num_ctx 글 길이/강도별 버킷 검증
        self.assertEqual(2048, w.compute_auto_num_ctx("짧은 시스템", "짧은 요청", think="low"))
        self.assertEqual(4096, w.compute_auto_num_ctx("시스템", "가" * 1600, think="low"))
        self.assertEqual(8192, w.compute_auto_num_ctx("시스템", "가" * 3500, think="high"))

        # 2) 현재 경로에 sabu1.xlsx + ICDT_01.xlsx + ICDT_02.xlsx + targets.txt 배치 ->
        #    대화형에서 자동 선택 + 3번 Enter=targets.txt + 4번 Enter=hybrid + 5번 4=adv-medium + 자동 파일명 저장 검증
        work = os.path.join(self.tmpdir, "auto_work")
        os.makedirs(work, exist_ok=True)
        shutil.copy2(os.path.join(ROOT_DIR, "script.sh"), os.path.join(work, "script.sh"))
        shutil.copy2(os.path.join(ROOT_DIR, "worklog_ai_tsv.py"), os.path.join(work, "worklog_ai_tsv.py"))
        shutil.copy2(self.ref_path, os.path.join(work, "sabu1.xlsx"))
        make_test_xlsx(
            os.path.join(work, "ICDT_01.xlsx"),
            [("목록", "visible", [
                ["인시던트 목록"],
                ["우선순위", "상태", "번호", "분류", "등록일", "담당", "접수", "요청자/부서", "제목", "위치", "상세 내용"],
                ["보통", "완료", "REQ9000001", "서버", "", "", "", "홍길동/팀", "", "", "가상 서버 web01 등 12대, Rocky 8.10 재설치 부탁드립니다."],
            ], {})],
        )
        make_test_xlsx(
            os.path.join(work, "ICDT_02.xlsx"),
            [("목록", "visible", [
                ["인시던트 목록"],
                ["우선순위", "상태", "번호", "분류", "등록일", "담당", "접수", "요청자/부서", "제목", "위치", "상세 내용"],
                ["보통", "완료", "REQ9300002", "서버", "", "", "", "김철수/팀", "", "", "긴급 애매 요청 확인"],
            ], {})],
        )
        with open(os.path.join(work, "targets.txt"), "w", encoding="utf-8") as f:
            f.write("2026-12-28 REQ9000001\n2026-12-28 REQ9300002\n")

        recorded = []

        class AutoAdvHandler(http.server.BaseHTTPRequestHandler):
            def do_POST(self):
                length = int(self.headers.get("Content-Length", "0"))
                body = json.loads(self.rfile.read(length).decode("utf-8"))
                recorded.append(body)
                th = body.get("think", "")
                ai_obj = {"candidate_id": 1, "confidence": "unsure" if th == "low" else "sure"}
                resp = json.dumps({"message": {"content": json.dumps(ai_obj)}}, ensure_ascii=False).encode("utf-8")
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(resp)))
                self.end_headers()
                self.wfile.write(resp)

            def log_message(self, fmt, *args):
                return

        server = http.server.HTTPServer(("127.0.0.1", 0), AutoAdvHandler)
        port = server.server_address[1]
        t = threading.Thread(target=server.serve_forever, daemon=True)
        t.start()
        try:
            # 1) 기준표(sabu1.xlsx) 자동, 2) ICDT_*.xlsx(2개) 자동, 3) Enter=targets.txt, 4) Enter=hybrid, 5) 4=adv-medium
            inp = "\n".join(["", "", "4"]) + "\n"
            res = subprocess.run(
                ["bash", "script.sh", "--host", "127.0.0.1:%d" % port],
                input=inp, cwd=work,
                stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
            )
            self.assertEqual(0, res.returncode, res.stderr + res.stdout)
            self.assertIn("기준표 자동 선택됨: sabu1.xlsx", res.stdout)
            self.assertIn("인시던트목록 자동 선택됨 (2개)", res.stdout)
            self.assertIn("기본 대상 파일 선택됨: targets.txt", res.stdout)
            self.assertIn("think=low->medium(ADV)", res.stderr)
            self.assertIn("ctx=자동(2048~8192)", res.stderr)
            # REQ9000001 규칙확정 생략, REQ9300002 low->medium 2회 호출 + 자동 num_ctx 적용
            self.assertEqual(["low", "medium"], [r.get("think") for r in recorded])
            self.assertEqual(2048, recorded[0]["options"]["num_ctx"])
            self.assertIn(recorded[1]["options"]["num_ctx"], (2048, 4096))
            # 자동 저장된 worklog_result_*.tsv 존재 확인
            tsvs = [n for n in os.listdir(work) if n.startswith("worklog_result_") and n.endswith(".tsv")]
            self.assertEqual(1, len(tsvs))
        finally:
            server.shutdown()
            server.server_close()

    def test_reference_txt_and_persistent_cache_reuse_and_refresh(self):
        import shutil
        # 1) 헤더 포함 + 빈 A열 상속 탭 구분 sabu1.txt 파싱
        txt_with_hdr = os.path.join(self.tmpdir, "ref_hdr.txt")
        with open(txt_with_hdr, "w", encoding="utf-8") as f:
            f.write(
                "구분\t세부내용\t작업내용\t소요시간\n"
                "서버운영\tOS 재설치\tOO 등 OO대 OS 재설치 (OO)\t120\n"
                "\tOS 패치\tOO 서버 OS 보안 패치\t30\n"
                "계정관리\tLDAP 변경\tOO 인프라 LDAP 계정 변경\t=XLOOKUP(D3,기준표!B:B,기준표!D:D)\n"
            )
        refs_hdr = w.load_reference_tsv(txt_with_hdr)
        self.assertEqual(3, len(refs_hdr))
        self.assertEqual("서버운영", refs_hdr[1]["gubun"])
        self.assertEqual("120", refs_hdr[0]["time"])
        self.assertEqual("=XLOOKUP(D3,기준표!B:B,기준표!D:D)", refs_hdr[2]["time"])

        # 2) 헤더 없이 첫 행부터 데이터(숫자 소요시간)인 탭 구분 텍스트 파싱
        txt_no_hdr = os.path.join(self.tmpdir, "ref_nohdr.txt")
        with open(txt_no_hdr, "w", encoding="utf-8") as f:
            f.write(
                "서버운영\t단순점검\t서버 상태 점검\t15\n"
                "\t백업확인\t백업 로그 확인\t20\n"
            )
        refs_nohdr = w.load_reference_tsv(txt_no_hdr)
        self.assertEqual(2, len(refs_nohdr))
        self.assertEqual("단순점검", refs_nohdr[0]["detail"])
        self.assertEqual("서버운영", refs_nohdr[1]["gubun"])

        # 3) script.sh 통합: sabu1.txt 우선 자동선택 -> 캐시 저장 -> 원본 삭제 후 캐시 자동재사용 -> 수정 시 자동갱신
        bundle = os.path.join(self.tmpdir, "ref_cache_bundle")
        os.makedirs(bundle, exist_ok=True)
        shutil.copy2(os.path.join(ROOT_DIR, "script.sh"), os.path.join(bundle, "script.sh"))
        shutil.copy2(os.path.join(ROOT_DIR, "worklog_ai_tsv.py"), os.path.join(bundle, "worklog_ai_tsv.py"))
        sabu_txt = os.path.join(bundle, "sabu1.txt")
        shutil.copy2(txt_with_hdr, sabu_txt)
        # sabu1.xlsx도 같이 있을 때 sabu1.txt가 우선 선택되는지 확인
        shutil.copy2(self.ref_path, os.path.join(bundle, "sabu1.xlsx"))
        shutil.copy2(self.inc_path, os.path.join(bundle, "ICDT_01.xlsx"))
        with open(os.path.join(bundle, "targets.txt"), "w", encoding="utf-8") as f:
            f.write("2026-12-28 REQ9000001\n")

        env = dict(os.environ)
        env.pop("REF_CACHE", None)
        cache_file = os.path.join(bundle, ".worklog_ref_cache.json")

        # Run 1: sabu1.txt 자동 선택 + 캐시 생성
        out1 = os.path.join(bundle, "out1.tsv")
        res1 = subprocess.run(
            ["bash", "script.sh", "--mode", "rule-only", "--output", out1],
            input="\n3\n", cwd=bundle, env=env,
            stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
        )
        self.assertEqual(0, res1.returncode, res1.stderr + res1.stdout)
        self.assertIn("기준표 자동 선택됨: sabu1.txt", res1.stdout)
        self.assertIn("캐시 저장", res1.stderr)
        self.assertTrue(os.path.isfile(cache_file))
        with open(out1, "r", encoding="utf-8-sig") as f:
            row1 = f.read().splitlines()[1]
        self.assertIn("OS 재설치", row1)

        # 원본 sabu1.txt 및 sabu1.xlsx 모두 제거
        os.remove(sabu_txt)
        os.remove(os.path.join(bundle, "sabu1.xlsx"))

        # Run 2: 원본 없이도 캐시 자동 재사용 (기준표 입력 질문 없음)
        out2 = os.path.join(bundle, "out2.tsv")
        res2 = subprocess.run(
            ["bash", "script.sh", "--mode", "rule-only", "--output", out2],
            input="\n3\n", cwd=bundle, env=env,
            stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
        )
        self.assertEqual(0, res2.returncode, res2.stderr + res2.stdout)
        self.assertIn("저장된 기준표 캐시 재사용", res2.stdout)
        self.assertIn("저장된 기준표 캐시 재사용", res2.stderr)
        with open(out2, "r", encoding="utf-8-sig") as f:
            row2 = f.read().splitlines()[1]
        self.assertEqual(row1, row2)

        # Run 3: 수정된 sabu1.txt 배치 -> mtime/size 변경 감지 후 캐시 자동 갱신
        with open(sabu_txt, "w", encoding="utf-8") as f:
            f.write(
                "구분\t세부내용\t작업내용\t소요시간\n"
                "서버운영\tOS 재설치\tOO 등 OO대 OS 재설치 (OO)\t180\n"
            )
        st_now = os.stat(sabu_txt)
        os.utime(sabu_txt, (st_now.st_atime + 5, st_now.st_mtime + 5))
        out3 = os.path.join(bundle, "out3.tsv")
        res3 = subprocess.run(
            ["bash", "script.sh", "--mode", "rule-only", "--output", out3],
            input="\n3\n", cwd=bundle, env=env,
            stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
        )
        self.assertEqual(0, res3.returncode, res3.stderr + res3.stdout)
        self.assertIn("캐시 저장", res3.stderr)
        with open(out3, "r", encoding="utf-8-sig") as f:
            cols3 = f.read().splitlines()[1].split("\t")
        self.assertEqual("180", cols3[5])

        # Run 4: --refresh-ref --ref new_ref.txt 로 강제 갱신
        new_ref = os.path.join(bundle, "new_ref.txt")
        with open(new_ref, "w", encoding="utf-8") as f:
            f.write("서버운영\tOS 재설치\tOO 등 OO대 OS 재설치 (OO)\t240\n")
        out4 = os.path.join(bundle, "out4.tsv")
        res4 = subprocess.run(
            [
                "bash", "script.sh", "--no-prompt", "--mode", "rule-only",
                "--refresh-ref", "--ref", new_ref,
                "--incident", os.path.join(bundle, "ICDT_01.xlsx"),
                "--targets", os.path.join(bundle, "targets.txt"),
                "--output", out4,
            ],
            cwd=bundle, env=env,
            stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
        )
        self.assertEqual(0, res4.returncode, res4.stderr + res4.stdout)
        self.assertIn("캐시 저장", res4.stderr)
        with open(out4, "r", encoding="utf-8-sig") as f:
            cols4 = f.read().splitlines()[1].split("\t")
        self.assertEqual("240", cols4[5])

    def test_python36_syntax_compatibility(self):
        py_path = os.path.join(ROOT_DIR, "worklog_ai_tsv.py")
        with open(py_path, "r", encoding="utf-8") as f:
            src = f.read()
        self.assertNotIn("from __future__ import annotations", src)
        self.assertNotIn("dataclasses", src)
        self.assertNotIn(".removeprefix(", src)
        self.assertNotIn(".removesuffix(", src)
        self.assertNotIn("capture_output=", src)
        self.assertIsNone(re.search(r"[^=!<>]:=[^=]", src))


if __name__ == "__main__":
    unittest.main(verbosity=2)
