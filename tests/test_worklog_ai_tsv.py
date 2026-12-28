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
                host="127.0.0.1:%d" % port, model="muse-glimmer-1.5:local-6c",
                threads=6, num_ctx=8192, start_row=2,
            )
            self.assertEqual(3, len(rows))
            # 요청 옵션 확인
            self.assertEqual(6, MockOllamaHandler.requests[0]["options"]["num_thread"])
            self.assertEqual(8192, MockOllamaHandler.requests[0]["options"]["num_ctx"])
            self.assertEqual("json", MockOllamaHandler.requests[0]["format"])
            # 1행: AI 정상 선택 + 과거에 있음 표시 (Mock AI가 공백 없는 "가상서버" 반환 -> 정확히 일치하지 않으므로 안전하게 OO 유지)
            self.assertEqual("OO", rows[0][1])
            self.assertEqual("서버운영", rows[0][2])
            self.assertEqual("120", rows[0][5])
            self.assertIn("과거에 있음", rows[0][9])
            # 2행: 잘못된 candidate_id -> 규칙 폴백 + 과거 최빈 처리시간 30분 + OO 유지 + 임의 인프라 차단
            self.assertEqual("OO", rows[1][1])
            self.assertEqual("서버운영", rows[1][2])
            self.assertEqual("OS 패치", rows[1][3])
            self.assertEqual("30", rows[1][5])
            self.assertIn("AI잘못된후보(규칙폴백)", rows[1][9])
            # 3행: 첨부에 없음
            self.assertEqual("확인 필요", rows[2][2])
            self.assertIn("첨부에 없음", rows[2][9])

            out_tsv = os.path.join(self.tmpdir, "out.tsv")
            w.write_tsv(rows, out_tsv, include_status=True, encoding="utf-8-sig")
            with open(out_tsv, "rb") as f:
                raw_bytes = f.read()
            self.assertTrue(raw_bytes.startswith(b"\xef\xbb\xbf"))
            lines = raw_bytes.decode("utf-8-sig").splitlines()
            self.assertEqual(4, len(lines))
            self.assertEqual(10, len(lines[0].split("\t")))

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
            self.assertEqual(10, len(line.split("\t")))
        # REQ9000003(row index 3 in Excel): XLOOKUP 수식 D3 -> D3
        self.assertIn("=XLOOKUP(D3,기준표!B:B,기준표!D:D)", lines[2])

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
