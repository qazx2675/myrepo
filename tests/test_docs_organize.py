#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""docs_organize 단위·통합 테스트 (표준 라이브러리만 사용)."""

import http.server
import importlib.machinery
import importlib.util
import json
import os
import re
import shutil
import subprocess
import tempfile
import threading
import unittest

ROOT_DIR = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
SCRIPT_PATH = os.path.join(ROOT_DIR, "docs_organize")


def _load_module():
    loader = importlib.machinery.SourceFileLoader("docs_organize_mod", SCRIPT_PATH)
    spec = importlib.util.spec_from_loader(loader.name, loader)
    mod = importlib.util.module_from_spec(spec)
    loader.exec_module(mod)
    return mod


d = _load_module()


class TestDocsOrganize(unittest.TestCase):
    def setUp(self):
        self.tmpdir = tempfile.mkdtemp()

    def tearDown(self):
        shutil.rmtree(self.tmpdir, ignore_errors=True)

    def test_helpers_output_path_chunks_and_cleanup(self):
        self.assertEqual("/tmp/report.md", d.default_output_path("/tmp/report.txt"))
        self.assertEqual("memo.md", d.default_output_path("memo"))
        self.assertEqual("/tmp/readme_organized.md", d.default_output_path("/tmp/readme.md"))

        self.assertEqual("# 제목\n\n내용\n", d.clean_markdown_output("```markdown\n# 제목\n\n내용\n```"))
        self.assertEqual("# 제목\n", d.clean_markdown_output("```md\n# 제목\n```"))

        long_txt = "첫번째 문단입니다.\n\n두번째 문단입니다.\n\n세번째 문단입니다."
        chunks = d.split_text_chunks(long_txt, 20)
        self.assertEqual(3, len(chunks))
        self.assertEqual("첫번째 문단입니다.", chunks[0])

        self.assertEqual(4096, d.compute_auto_num_ctx("sys", "short", 0))
        self.assertEqual(8192, d.compute_auto_num_ctx("sys", "가" * 2000, 0))
        self.assertEqual(6144, d.compute_auto_num_ctx("sys", "short", 6144))

    def test_encoding_and_binary_rejection(self):
        cp949_file = os.path.join(self.tmpdir, "kor_cp949.txt")
        with open(cp949_file, "wb") as f:
            f.write("서버 점검 보고서\n메모리 정상".encode("cp949"))
        txt, enc = d.read_text_file(cp949_file)
        self.assertIn("서버 점검 보고서", txt)
        self.assertEqual("cp949", enc)

        bin_file = os.path.join(self.tmpdir, "bad.bin")
        with open(bin_file, "wb") as f:
            f.write(b"PK\x03\x04\x00\x00binary")
        with self.assertRaises(d.DocsOrganizeError):
            d.read_text_file(bin_file)

        empty_file = os.path.join(self.tmpdir, "empty.txt")
        with open(empty_file, "w", encoding="utf-8") as f:
            f.write("   \n\t\n")
        with self.assertRaises(d.DocsOrganizeError):
            d.read_text_file(empty_file)

    def test_cli_streaming_and_chunking_with_mock_ollama(self):
        recorded = []

        class MockChatHandler(http.server.BaseHTTPRequestHandler):
            def do_POST(self):
                length = int(self.headers.get("Content-Length", "0"))
                body = json.loads(self.rfile.read(length).decode("utf-8"))
                recorded.append(body)
                if body.get("stream"):
                    lines = [
                        json.dumps({"message": {"role": "assistant", "thinking": "구조 분석 중"}, "done": False}),
                        json.dumps({"message": {"role": "assistant", "content": "```markdown\n## 정리 결과\n\n"}, "done": False}),
                        json.dumps({"message": {"role": "assistant", "content": "- 항목 1\n- 항목 2\n```"}, "done": False}),
                        json.dumps({"message": {"role": "assistant", "content": ""}, "done": True, "eval_count": 40, "eval_duration": 2000000000}),
                    ]
                    raw = ("\n".join(lines) + "\n").encode("utf-8")
                else:
                    raw = json.dumps({
                        "message": {"role": "assistant", "content": "## 비스트리밍 결과\n\n- 확인 완료"},
                        "done": True,
                        "eval_count": 20,
                        "eval_duration": 1000000000,
                    }, ensure_ascii=False).encode("utf-8")
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(raw)))
                self.end_headers()
                self.wfile.write(raw)

            def log_message(self, fmt, *args):
                return

        server = http.server.HTTPServer(("127.0.0.1", 0), MockChatHandler)
        port = server.server_address[1]
        t = threading.Thread(target=server.serve_forever, daemon=True)
        t.start()
        try:
            # 1) 기본 실행: ./docs_organize sample.txt -> sample.md 생성
            src = os.path.join(self.tmpdir, "sample.txt")
            with open(src, "w", encoding="utf-8") as f:
                f.write("장애 조치 내역\n1. httpd 재시작\n2. 정상 확인\n")

            res = subprocess.run(
                [SCRIPT_PATH, src, "--host", "127.0.0.1:%d" % port],
                stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
            )
            self.assertEqual(0, res.returncode, res.stderr + res.stdout)
            out_md = os.path.join(self.tmpdir, "sample.md")
            self.assertTrue(os.path.isfile(out_md))
            with open(out_md, "r", encoding="utf-8") as f:
                md_text = f.read()
            self.assertEqual("## 정리 결과\n\n- 항목 1\n- 항목 2\n", md_text)
            self.assertEqual("muse-glimmer-1.5:local-6c-r", recorded[0]["model"])
            self.assertEqual("low", recorded[0]["think"])
            self.assertEqual(6, recorded[0]["options"]["num_thread"])
            self.assertEqual(1.0, recorded[0]["options"]["temperature"])
            self.assertEqual(64, recorded[0]["options"]["top_k"])
            self.assertEqual(0.95, recorded[0]["options"]["top_p"])
            self.assertIn("20.00 tok/s", res.stderr)

            # 2) 분할 청킹 + --no-stream + --stdout
            long_src = os.path.join(self.tmpdir, "long_doc.txt")
            with open(long_src, "w", encoding="utf-8") as f:
                f.write(("가나다라마바사아자차\n" * 5) + "\n\n" + ("카타파하가나다라마바\n" * 5))
            custom_out = os.path.join(self.tmpdir, "out_long.md")
            res2 = subprocess.run(
                [
                    SCRIPT_PATH, long_src,
                    "-o", custom_out,
                    "--host", "127.0.0.1:%d" % port,
                    "--chunk-chars", "60",
                    "--no-stream", "--stdout",
                ],
                stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
            )
            self.assertEqual(0, res2.returncode, res2.stderr)
            self.assertTrue(os.path.isfile(custom_out))
            self.assertTrue(res2.stdout.startswith("# long_doc\n\n"))
            self.assertGreaterEqual(len(recorded), 3)

            # 3) --dry-run (네트워크 호출 없음)
            before_cnt = len(recorded)
            res_dry = subprocess.run(
                [SCRIPT_PATH, src, "--dry-run"],
                stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
            )
            self.assertEqual(0, res_dry.returncode, res_dry.stderr)
            self.assertIn("--dry-run", res_dry.stdout)
            self.assertEqual(before_cnt, len(recorded))
        finally:
            server.shutdown()
            server.server_close()

    def test_http400_think_fallback(self):
        attempts = []

        class FallbackHandler(http.server.BaseHTTPRequestHandler):
            def do_POST(self):
                length = int(self.headers.get("Content-Length", "0"))
                body = json.loads(self.rfile.read(length).decode("utf-8"))
                attempts.append(body.get("think"))
                if "think" in body:
                    err = b'{"error":"model does not support thinking"}'
                    self.send_response(400)
                    self.send_header("Content-Length", str(len(err)))
                    self.end_headers()
                    self.wfile.write(err)
                    return
                ok = json.dumps({"message": {"content": "# 폴백 성공"}, "done": True}, ensure_ascii=False).encode("utf-8")
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(ok)))
                self.end_headers()
                self.wfile.write(ok)

            def log_message(self, fmt, *args):
                return

        server = http.server.HTTPServer(("127.0.0.1", 0), FallbackHandler)
        port = server.server_address[1]
        t = threading.Thread(target=server.serve_forever, daemon=True)
        t.start()
        try:
            src = os.path.join(self.tmpdir, "note.txt")
            with open(src, "w", encoding="utf-8") as f:
                f.write("간단 메모")
            res = subprocess.run(
                [SCRIPT_PATH, src, "--host", "127.0.0.1:%d" % port, "--no-stream"],
                stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
            )
            self.assertEqual(0, res.returncode, res.stderr)
            self.assertEqual(["low", None], attempts)
            self.assertIn("think 없이 재시도", res.stderr)
            with open(os.path.join(self.tmpdir, "note.md"), "r", encoding="utf-8") as f:
                self.assertEqual("# 폴백 성공\n", f.read())
        finally:
            server.shutdown()
            server.server_close()

    def test_python36_syntax_compatibility(self):
        with open(SCRIPT_PATH, "r", encoding="utf-8") as f:
            src = f.read()
        self.assertNotIn("from __future__ import annotations", src)
        self.assertNotIn("dataclasses", src)
        self.assertNotIn(".removeprefix(", src)
        self.assertNotIn(".removesuffix(", src)
        self.assertNotIn("capture_output=", src)
        self.assertIsNone(re.search(r"[^=!<>]:=[^=]", src))


if __name__ == "__main__":
    unittest.main(verbosity=2)
