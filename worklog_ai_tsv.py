#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""
worklog-autofill(v0.6.3) 규칙 기반 3개 .xlsx 파싱 + Ollama(Glimmer 1.5) 실행 + TSV 출력 스크립트.

특징:
- Python 3.6+ 표준 라이브러리만 사용 (폐쇄망 RHEL 8.10에서 openpyxl/pandas 설치 불필요).
- 입력 .xlsx 3개:
    1) 기준표.xlsx      : A 구분, B 세부내용, C 작업내용 템플릿(OO 등), D 처리시간(선택)
    2) 과거업무량.xlsx  : A~I (날짜, 인프라구분, 구분, 세부내용, 작업내용, 처리시간, 요청자, 부서, 구분(인시던트))
    3) 인시던트목록.xlsx: 3번째 줄부터 C(번호), H(이름/부서), K(상세 내용)
- 6코어 CPU / num_ctx 8192 환경에 맞춰 인시던트 1건마다 상위 후보만 추려 AI 호출.
- AI 오류나 모호한 결과는 "틀린 값보다 OO/확인 필요" 원칙에 따라 안전하게 검증·폴백.
"""

import argparse
import collections
from concurrent.futures import ThreadPoolExecutor
import csv
import datetime
import io
import json
import math
import os
import posixpath
import re
import sys
import time
import urllib.error
import urllib.request
import xml.etree.ElementTree as ET
import zipfile

# ---------------------------------------------------------------------------
# Constants (worklog-autofill v0.6.3와 동일)
# ---------------------------------------------------------------------------
CSV_COL_NO = 2      # C열 인시던트번호 (0-based)
CSV_COL_USER = 7    # H열 이름/부서
CSV_COL_DETAIL = 10 # K열 상세 내용
CSV_FIRST_ROW = 2   # 3번째 줄부터 데이터 (0-based)

HEADER_SCAN_ROWS = 20
MIN_HEADER_CELLS = 7
BELOW_SCAN_ROWS = 200
MAX_MINUTES = 1440
MAX_FORMULA_LEN = 1000
MAX_DETAIL_RUNES = 20000
MAX_SEGMENTS = 200
MAX_UNPACKED_BYTES = 256 * 1024 * 1024
NEED_CHECK = "확인 필요"

DEFAULT_TARGET_MIN = 450
DEFAULT_MODEL = "muse-glimmer-1.5:local-6c-r"
DEFAULT_HOST = "127.0.0.1:11434"
DEFAULT_THREADS = 6
DEFAULT_NUM_CTX = 8192
DEFAULT_TIMEOUT = 3600
# 추론 강도: "low" | "medium" | "high" | "xhigh" | "default" (default=요청에서 think 필드 생략)
DEFAULT_THINK = "low"
DEFAULT_SAMPLE_TEMP = 1.0
DEFAULT_SAMPLE_TOP_K = 64
DEFAULT_SAMPLE_TOP_P = 0.95
VALID_THINK_LEVELS = ("low", "medium", "high", "xhigh")
DEFAULT_ADV_THINK = "medium"
DEFAULT_MODE = "hybrid"
DEFAULT_PROMPT_MODE = "id-only"
DEFAULT_TOP_K = 6
DEFAULT_LAYA_WORKERS = 4
DEFAULT_LAYA_SURE_THRESHOLD = 0.60
LAYA_MODEL_LABEL = "laya-multilingual-fp32"
DEFAULT_HIST_M = 5
DEFAULT_MAX_DETAIL_CHARS = 1500
DEFAULT_OUTPUT_HEADER_9 = [
    "날짜", "인프라구분", "구분", "세부내용", "작업내용",
    "처리시간", "요청자", "부서", "구분(인시던트)",
]
DEFAULT_OUTPUT_HEADER_11 = DEFAULT_OUTPUT_HEADER_9 + ["상태", "참고"]
DEFAULT_OUTPUT_HEADER_10 = DEFAULT_OUTPUT_HEADER_11

OLE_MAGIC = b"\xD0\xCF\x11\xE0\xA1\xB1\x1A\xE1"
DENY_FUNCS = set([
    "WEBSERVICE", "HYPERLINK", "RTD", "CALL", "REGISTER",
    "IMAGE", "FILTERXML", "EXEC", "EVALUATE",
])

OS_NAMES = set([
    "rocky", "rhel", "centos", "ubuntu", "almalinux", "alma",
    "debian", "sles", "suse", "redhat",
])

RE_XLSX_ESC = re.compile(r"_x([0-9A-Fa-f]{4})_")
RE_DATE_YMD = re.compile(r"^(\d{4})[-./](\d{1,2})[-./](\d{1,2})\.?$")
RE_DATE_8 = re.compile(r"^(\d{4})(\d{2})(\d{2})$")
RE_DATE_MD = re.compile(r"^(\d{1,2})[-./](\d{1,2})\.?$")
RE_TIME_ONLY = re.compile(r"^\d{1,2}:\d{2}(:\d{2})?$")
RE_INC_NO = re.compile(r"^REQ-?\d{3,}$", re.IGNORECASE)
RE_INC_ANY = re.compile(r"(^|[^A-Za-z0-9])(REQ-?\d{3,})", re.IGNORECASE)
RE_DATE_NUM = re.compile(
    r"^(?:\d{2,4}\s*[-./]\s*)?\d{1,2}\s*[-./]\s*\d{1,2}\.?(?:$|[\sT(（]|[월화수목금토일])"
)
RE_DATE_KOR = re.compile(r"^(?:\d{2,4}\s*년\s*)?\d{1,2}\s*월\s*\d{1,2}\s*일")

RE_OS = re.compile(
    r"(?:^|[^A-Za-z0-9])((?:rocky|rhel|centos|ubuntu|almalinux|alma|debian|sles|suse|redhat|oracle|esxi|windows(?:\s*server)?)(?:\s*linux)?\s*v?\d+(?:\.\d+)*)",
    re.IGNORECASE,
)
RE_IP = re.compile(r"\d{1,3}(?:\.\d{1,3}){3}")
RE_TOKEN = re.compile(r"[A-Za-z][A-Za-z0-9]*(?:-[A-Za-z0-9]+)*")
RE_COUNT = re.compile(r"(?:^|[^0-9A-Za-z.])(\d+)\s*대")
RE_ETC = re.compile(r"(?:^|[^가-힣])(등|외)(?:[^가-힣]|$|[을를의])")
RE_PAREN = re.compile(r"\(([^()]*)\)")
RE_DIGIT_RUN = re.compile(r"\d{2,}|^[A-Za-z]{2,}\d$|-[A-Za-z]*\d$")
RE_INC_STRICT = re.compile(r"^(?:[A-Z]+-\d+|(?:req)-?\d{3,})$", re.IGNORECASE)
RE_NOT_HOST = re.compile(
    r"^(?:raid|nvme|sata|sas|ddr|vlan|eth|ens|eno|enp|bond|lun|vmnic|vmk|vmhba|ssd|hdd|mlx|ext|xfs|kb|cve|ipv|x|v|ver|el|port|disk|slot|bay|cpu|gpu|dimm|psu|fan|nic|hba|bios|usb|pci|pcie|sd|md|rev|step|http|tls|ipmi|idrac|ilo|python|java|php|mysql|cuda|gen)-?\d",
    re.IGNORECASE,
)
RE_HOST_PART = re.compile(r"^[A-Za-z]*\d{2,}$")
RE_EMAIL = re.compile(r"[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+")
RE_URL = re.compile(r"https?://[^\s]+", re.IGNORECASE)
RE_VER = re.compile(r"\d+(?:\.\d+)+")
RE_DATE_WORD = re.compile(
    r"일시|날짜|일자|기간|일정|예정|작업일|요청일|납기|마감|까지|부터|오전|오후|[월화수목금토일]요일|\([월화수목금토일]\)"
)
RE_UNIT_AFTER = re.compile(
    r"^(?:[일월년시분초배개건명원]|\s*(?:%|[KMGTP]i?B|[KMGT]?bps|[GMK]Hz|℃))"
)
RE_TICKET = re.compile(r"(?:^|[^A-Za-z0-9])([A-Z]{2,}-\d{3,})")
RE_UNDER = re.compile(r"[A-Za-z][A-Za-z0-9]*(?:_[A-Za-z0-9]+)*_[A-Za-z]*\d[\w.-]*")
RE_PHONE = re.compile(r"(?:\+82[-\s]?)?\d{2,4}[-.)\s]\s?\d{3,4}[-.\s]\d{4}")

SURNAMES = (
    "김이박최정강조윤임한오서신권황안송류유전홍고문양손배백허남심노하곽성차주우구민진지엄채원천방공현함변염추도소석선설마길연위표명기반왕금옥육인맹제모탁국여어은편용"
)
RE_GREET = re.compile(
    r"안녕하(?:세요|십니까)|(?:감사합|감사드립|고맙습)니다|감사(?:드려요|해요|하겠습니다)|"
    r"수고(?:하세요|하십시오|하십니다|하셨습니다|가? ?많으십니다)|좋은 하루 (?:되세요|보내세요|되십시오)|"
    r"(?:best|kind) regards|thank you|thanks",
    re.IGNORECASE,
)
RE_THANK = re.compile(r"^(?:감사|고맙|수고|best|kind|thank)", re.IGNORECASE)
RE_ASK = re.compile(r"요청|부탁|바랍|바라|주세요|주십시오|니다|필요|예정|문의|해 ?주")
RE_BOW = re.compile(r"(?:드림|올림|배상)[\s.,]*$")
RE_ORG = re.compile(r"팀|파트|그룹|부서|센터|본부|담당|책임|선임|수석|대리|과장|차장|부장|사원|매니저")
RE_NAME = re.compile(
    r"(?:팀|파트|그룹|부서|센터|본부|담당)(?:의|장|자)?[\s/,]*["
    + SURNAMES
    + r"][가-힣]{2}\s*(?:사원|대리|과장|차장|부장|책임|선임|수석|매니저|프로|팀장|파트장|님)?\s*(?:입니다)?[\s/,]*$"
)

DEFAULT_SYSTEM_PROMPT = (
    "당신은 IT 인프라 운영팀의 업무량 엑셀 자동 분류·문장 작성 도우미입니다.\n"
    "반드시 worklog-autofill 규칙을 엄격히 지키고, 추측하지 마세요. 틀린 값보다 OO(빈 자리)를 남기는 것이 낫습니다.\n\n"
    "[핵심 규칙]\n"
    "1. 항목 선택: 반드시 제공된 [기준표 후보]의 id 중 하나만 선택하세요. 목록에 없는 구분/세부내용을 새로 지어내지 마세요.\n"
    "   적합한 후보가 없으면 candidate_id=-1, confidence=\"unsure\" 로 답하세요.\n"
    "   1위가 애매하거나 서로 다른 작업(예: OS 패치 + LDAP 변경)이 섞여 있으면 confidence=\"unsure\" 로 답하세요.\n"
    "2. 인사말/서명/이메일/전화번호/제외 단어는 근거에서 제외하세요.\n"
    "3. 선택한 후보의 작업내용 양식 문장을 그대로 유지하고, 확실한 채울 자리(OO, OOO, O.O, O.O.O, ○, ㅇ)만 치환하세요.\n"
    "   - 알파벳 O 하나는 일반 글자입니다.\n"
    "   - [인프라 자리] (OO 인프라 등): 항상 OO로 두세요. [허용 인프라 목록] 중 하나가 상세 내용에 명확할 때만 infra 필드에 적으세요.\n"
    "   - [대상 자리] (문장 앞 OO, OO 서버, OO 등/외): 호스트명/IP만 넣고 raid/nvme/eth/vlan/kb/cve/REQ 등은 제외. 호스트 2대 이상 또는 범위인데 양식에 등/외가 없으면 OO 유지.\n"
    "   - [버전 자리] (O.O, OO.OO, vO.O): 버전 숫자가 딱 하나일 때만 채우고 IP/날짜/시각/단위 숫자는 제외.\n"
    "   - [대수 자리] (OO대, 대상/대비 제외): 대수가 하나로 명확할 때만 채움(외/충돌 시 OO 유지).\n"
    "   - [괄호 안 자리] ((OO)): Rocky 8.10 등 단일 OS명+버전만 채움(버전 변경 A->B면 OO 유지).\n"
    "4. 날짜/요청자/부서/번호/처리시간은 스크립트가 고정하므로 임의로 생성하지 마세요.\n"
    "5. 오직 JSON 객체 하나만 출력하세요(설명문·코드블록 금지).\n"
    '   스키마: {"candidate_id": <정수 또는 -1>, "confidence": "sure"|"unsure", "work": "<한 줄 작업내용>", "infra": "<허용목록 값 또는 OO>", "reason": "<짧은 근거>"}'
)

COMPACT_SYSTEM_PROMPT = (
    "IT업무량 분류기. 추측금지, 틀린값보다 OO 유지.\n"
    "규칙:\n"
    "1) 후보 id만 선택(없으면 -1, unsure). 애매/복합작업=unsure.\n"
    "2) 인사/서명/연락처/제외단어 무시.\n"
    "3) 양식 문장 유지, 확실한 마커(OO,OOO,O.O,○,ㅇ)만 치환(단독 O 제외).\n"
    "   - OO인프라: OO유지(허용목록 일치 시 infra만 기입).\n"
    "   - 대상: 호스트/IP만(raid/nvme/eth/vlan/kb/cve/REQ 제외). 다수/범위+등/외없음=OO.\n"
    "   - 버전/대수/(OO): 단일 명확값만(A->B, 외/충돌, IP/날짜/단위=OO).\n"
    "4) 생각 짧게, JSON 객체 1개만 출력(설명·코드블록 금지).\n"
    '스키마:{"candidate_id":정수|-1,"confidence":"sure"|"unsure","work":"한줄","infra":"OO또는허용값"}'
)

ID_ONLY_SYSTEM_PROMPT = (
    "IT업무량 분류기. 추측금지.\n"
    "규칙:\n"
    "1) [후보]의 id 중 가장 맞는 1개만 선택. 적합한 후보가 없으면 -1, confidence=\"unsure\".\n"
    "2) 1위가 애매하거나 서로 다른 작업이 섞였으면 confidence=\"unsure\".\n"
    "3) 인사말·서명·연락처·제외단어는 무시.\n"
    "4) 생각 짧게, JSON 객체 1개만 출력(설명·코드블록 금지).\n"
    '스키마:{"candidate_id":정수|-1,"confidence":"sure"|"unsure"}'
)


def default_system_prompt_for(prompt_mode):
    if prompt_mode == "id-only":
        return ID_ONLY_SYSTEM_PROMPT
    if prompt_mode == "compact":
        return COMPACT_SYSTEM_PROMPT
    return DEFAULT_SYSTEM_PROMPT

# ---------------------------------------------------------------------------
# Basic helpers
# ---------------------------------------------------------------------------
def is_marker_rune(ch):
    return ch in ("O", "○", "ㅇ")


def is_ascii_alnum(ch):
    return ("0" <= ch <= "9") or ("a" <= ch <= "z") or ("A" <= ch <= "Z")


def is_hangul(ch):
    return "가" <= ch <= "힣"


def after_count_ok(rest):
    if not rest or not is_hangul(rest[0]):
        return True
    return rest[0] in "를을는은이가의도에와과만"


def after_etc_ok(rest):
    if not rest or not is_hangul(rest[0]):
        return True
    return rest[0] in "을를의"


def etc_after(rest):
    t = rest.lstrip(" ")
    return bool(t) and t[0] in ("등", "외") and after_etc_ok(t[1:])


def server_after(rest):
    t = rest.lstrip(" ")
    if not t.startswith("서버"):
        return False
    return after_count_ok(t[2:])


def blank_span(s, a, b):
    return s[:a] + (" " * (b - a)) + s[b:]


def blank_all_re(s, pattern):
    return pattern.sub(lambda m: " " * len(m.group(0)), s)


def norm_header(s):
    s = (s or "").replace("（", "(").replace("）", ")")
    return "".join(s.split())


def one_line(s):
    return " ".join((s or "").split())


def tsv_cell(s):
    if s is None:
        return ""
    text = str(s).replace("\r\n", " ").replace("\r", " ").replace("\n", " ").replace("\t", " ")
    return text.strip()


def cell_at(row, idx):
    if 0 <= idx < len(row):
        return row[idx]
    return ""


def pair_key(gubun, detail):
    return one_line(gubun).lower() + "\x00" + one_line(detail).lower()


def inc_key(no):
    return (no or "").strip().lower()


def clean_no(s):
    s = (s or "").strip()
    if s.startswith('="') and s.endswith('"') and len(s) >= 3:
        s = s[2:-1]
    return s.strip()


def split_user_dept(h):
    h = (h or "").replace("／", "/")
    if "/" in h:
        idx = h.index("/")
        return h[:idx].strip(), h[idx + 1:].strip()
    return h.strip(), ""


def clean_detail(s):
    s = (s or "").replace("\r\n", "\n").replace("\r", "\n")
    return s.strip()


def unescape_xlsx(s):
    if "_x" not in s:
        return s

    def repl(m):
        code = int(m.group(1), 16)
        if code == 0 or (0xD800 <= code <= 0xDFFF):
            return m.group(0)
        return chr(code)

    return RE_XLSX_ESC.sub(repl, s)


# ---------------------------------------------------------------------------
# Pure-stdlib XLSX / CSV reader (Python 3.6+)
# ---------------------------------------------------------------------------
def _local_name(tag):
    if "}" in tag:
        return tag.rsplit("}", 1)[1]
    return tag


def _attr(elem, name):
    for k, v in elem.attrib.items():
        if _local_name(k) == name:
            return v
    return ""


def _part_key(name):
    cleaned = posixpath.normpath("/" + name.replace("\\", "/")).lstrip("/")
    return cleaned.lower()


def _column_of(ref):
    n = 0
    for ch in ref[:4]:
        low = ch.lower()
        if not ("a" <= low <= "z"):
            break
        n = n * 26 + (ord(low) - ord("a") + 1)
    return n - 1


def _format_number_str(raw):
    text = (raw or "").strip()
    if not text:
        return ""
    try:
        val = float(text)
    except ValueError:
        return text
    if math.isnan(val) or math.isinf(val):
        return text
    if val.is_integer() and abs(val) < 1e15:
        return str(int(val))
    return format(val, ".12g")


def _extract_text_from_xml_elem(elem):
    """<si> 또는 <is> 요소에서 발음 표시(<rPh>)를 제외하고 <t> 텍스트를 모은다."""
    out = []

    def walk(node, in_rph):
        tag = _local_name(node.tag)
        if tag == "rPh":
            return
        if tag == "t" and not in_rph:
            if node.text:
                out.append(node.text)
        for child in node:
            walk(child, in_rph)
            if tag == "t" and not in_rph and child.tail:
                out.append(child.tail)

    walk(elem, False)
    return unescape_xlsx("".join(out))


class WorklogXlsxError(Exception):
    pass


def _open_xlsx_bytes(data):
    if data.startswith(OLE_MAGIC):
        low = data
        if "EncryptedPackage".encode("utf-16le") in low:
            raise WorklogXlsxError("암호나 보안(DRM)이 걸린 엑셀 파일입니다. 해제한 뒤 다시 실행하세요.")
        if ("Workbook".encode("utf-16le") in low) or ("Book".encode("utf-16le") in low):
            raise WorklogXlsxError("구형 엑셀(.xls) 형식입니다. .xlsx 로 다시 저장한 뒤 실행하세요.")
        raise WorklogXlsxError("파일 내용을 읽을 수 없습니다. 보안(DRM)이 걸려 있는지 확인하세요.")
    try:
        zf = zipfile.ZipFile(io.BytesIO(data), "r")
    except zipfile.BadZipFile:
        raise WorklogXlsxError("엑셀(.xlsx) 파일이 손상되었거나 ZIP 형식이 아닙니다.")
    parts = {}
    for info in zf.infolist():
        if info.flag_bits & 1:
            zf.close()
            raise WorklogXlsxError("암호가 걸린 엑셀(.xlsx) 파일입니다. 암호를 해제하세요.")
        parts[_part_key(info.filename)] = info
    return zf, parts


def _read_part(zf, parts, name, budget):
    info = parts.get(_part_key(name))
    if info is None:
        return None
    if info.file_size > budget[0]:
        raise WorklogXlsxError("압축을 푼 엑셀 내용이 너무 큽니다(256MB 초과).")
    raw = zf.read(info)
    budget[0] -= len(raw)
    if budget[0] < 0:
        raise WorklogXlsxError("압축을 푼 엑셀 내용이 너무 큽니다(256MB 초과).")
    return raw


def _parse_rels(zf, parts, part_name, budget):
    d, base = posixpath.split(part_name)
    rels_path = ((d + "/") if d else "") + "_rels/" + base + ".rels"
    raw = _read_part(zf, parts, rels_path, budget)
    if raw is None:
        return []
    root = ET.fromstring(raw)
    out = []
    for elem in root:
        if _local_name(elem.tag) == "Relationship":
            target = _attr(elem, "Target").replace("\\", "/")
            if not target.startswith("/"):
                target = ((d + "/") if d else "") + target
            kind = posixpath.basename(_attr(elem, "Type"))
            out.append((_attr(elem, "Id"), kind, _part_key(target)))
    return out


def _read_shared_strings(zf, parts, shared_path, budget):
    if not shared_path:
        return []
    raw = _read_part(zf, parts, shared_path, budget)
    if raw is None:
        return []
    strings = []
    for _, elem in ET.iterparse(io.BytesIO(raw), events=("end",)):
        if _local_name(elem.tag) == "si":
            strings.append(_extract_text_from_xml_elem(elem))
            elem.clear()
    return strings


def read_xlsx_sheets(path, visible_only=False, keep_formulas=False, max_col=None, only_cols=None):
    """
    xlsx의 각 시트를 [(sheet_name, rows, formulas)] 리스트로 반환한다.
    rows: List[List[str]] (1행부터 빈 행 포함해 실제 행 번호에 맞춤, 0-based index)
    formulas: Dict[Tuple[int, int], str] (keep_formulas=True일 때 (row_idx, col_idx) -> "=...")
    only_cols: 필요한 0-based 열 번호 집합/튜플 (지정하면 그 외 열은 즉시 버려 메모리 절약)
    """
    only_col_set = set(only_cols) if only_cols is not None else None
    with open(path, "rb") as f:
        data = f.read()
    zf, parts = _open_xlsx_bytes(data)
    budget = [MAX_UNPACKED_BYTES]
    try:
        top_rels = _parse_rels(zf, parts, "", budget)
        book_path = ""
        for _, kind, target in top_rels:
            if kind == "officeDocument":
                book_path = target
                break
        if book_path.endswith(".bin"):
            raise WorklogXlsxError("바이너리 엑셀(.xlsb) 형식은 지원하지 않습니다. .xlsx로 저장하세요.")
        if not book_path or book_path not in parts:
            raise WorklogXlsxError("유효한 엑셀(.xlsx) 구조가 아닙니다.")

        book_raw = _read_part(zf, parts, book_path, budget)
        book_root = ET.fromstring(book_raw)
        entries = []
        for elem in book_root.iter():
            if _local_name(elem.tag) == "sheet":
                state = _attr(elem, "state")
                if visible_only and state not in ("", "visible"):
                    continue
                entries.append((_attr(elem, "name"), _attr(elem, "id")))

        rels = _parse_rels(zf, parts, book_path, budget)
        by_id = {}
        shared_path = ""
        for rid, kind, target in rels:
            by_id[rid] = (kind, target)
            if kind == "sharedStrings":
                shared_path = target
        shared = _read_shared_strings(zf, parts, shared_path, budget)

        result = []
        for sh_name, rid in entries:
            info = by_id.get(rid)
            if not info or info[0] != "worksheet":
                continue
            ws_raw = _read_part(zf, parts, info[1], budget)
            if ws_raw is None:
                continue
            rows_map = {}
            formulas = {}
            max_row_idx = -1
            row_idx = -1
            col_cursor = -1

            for event, elem in ET.iterparse(io.BytesIO(ws_raw), events=("start", "end")):
                tag = _local_name(elem.tag)
                if event == "start" and tag == "row":
                    r_attr = _attr(elem, "r")
                    if r_attr.isdigit():
                        row_idx = int(r_attr) - 1
                    else:
                        row_idx += 1
                    col_cursor = -1
                elif event == "end" and tag == "c":
                    ref = _attr(elem, "r")
                    col_idx = _column_of(ref) if ref else (col_cursor + 1)
                    col_cursor = col_idx
                    if (max_col is not None and col_idx > max_col) or (
                        only_col_set is not None and col_idx not in only_col_set
                    ):
                        elem.clear()
                        continue
                    kind = _attr(elem, "t")
                    f_text = ""
                    v_text = ""
                    is_text = ""
                    for child in elem:
                        ctag = _local_name(child.tag)
                        if ctag == "f" and child.text:
                            f_text = child.text.strip()
                        elif ctag == "v" and child.text:
                            v_text = child.text
                        elif ctag == "is":
                            is_text = _extract_text_from_xml_elem(child)
                    if kind == "s":
                        try:
                            s_idx = int(v_text.strip())
                            val = shared[s_idx] if 0 <= s_idx < len(shared) else ""
                        except ValueError:
                            val = ""
                    elif kind == "inlineStr":
                        val = is_text
                    elif kind == "b":
                        val = "TRUE" if v_text.strip() == "1" else ("FALSE" if v_text.strip() == "0" else "")
                    elif kind == "e":
                        val = ""
                    elif kind in ("", "n"):
                        val = _format_number_str(v_text)
                    else:
                        val = unescape_xlsx(v_text)

                    if val or (keep_formulas and f_text):
                        row_dict = rows_map.setdefault(row_idx, {})
                        row_dict[col_idx] = val
                        if row_idx > max_row_idx:
                            max_row_idx = row_idx
                        if keep_formulas and f_text:
                            formulas[(row_idx, col_idx)] = "=" + f_text if not f_text.startswith("=") else f_text
                    elem.clear()

            rows = []
            if max_row_idx >= 0:
                for r in range(max_row_idx + 1):
                    rdict = rows_map.get(r)
                    if not rdict:
                        rows.append([])
                    else:
                        width = max(rdict.keys()) + 1
                        rows.append([rdict.get(c, "") for c in range(width)])
            result.append((sh_name, rows, formulas))
        return result
    finally:
        zf.close()


# ---------------------------------------------------------------------------
# Template & Marker Rules (template.go 포트)
# ---------------------------------------------------------------------------
def marker_spans(text):
    spans = []
    n = len(text)
    i = 0
    while i < n:
        if not is_marker_rune(text[i]):
            i += 1
            continue
        j = i
        while j < n and is_marker_rune(text[j]):
            j += 1
        dotted = False
        while j + 1 < n and text[j] == "." and is_marker_rune(text[j + 1]):
            j += 1
            while j < n and is_marker_rune(text[j]):
                j += 1
            dotted = True
        before_ok = (i == 0) or (not is_ascii_alnum(text[i - 1]))
        if dotted and not before_ok and text[i - 1] in ("v", "V") and (i == 1 or not is_ascii_alnum(text[i - 2])):
            before_ok = True
        after_ok = (j == n) or (not is_ascii_alnum(text[j]))
        if (dotted or (j - i) >= 2) and before_ok and after_ok:
            spans.append((i, j))
        i = j
    return spans


def _slot_kind(text, start, end):
    marker = text[start:end]
    rest = text[end:]
    if "." in marker:
        return "version"
    if rest.lstrip(" ").startswith("인프라"):
        return "infra"
    if rest and rest[0] == "대":
        return "count" if after_count_ok(rest[1:]) else "other"
    open_cnt = 0
    for ch in text[:start]:
        if ch in ("(", "（"):
            open_cnt += 1
        elif ch in (")", "）"):
            open_cnt -= 1
    if open_cnt > 0:
        return "paren"
    if etc_after(rest):
        return "target"
    if text[:start].strip() == "":
        return "target"
    return "other"


def split_template(tpl):
    parts = []
    slots = []
    prev = 0
    has_target = False
    for start, end in marker_spans(tpl):
        parts.append(tpl[prev:start])
        kind = _slot_kind(tpl, start, end)
        if kind == "other" and not has_target and server_after(tpl[end:]):
            kind = "target"
        has_target = has_target or (kind == "target")
        slots.append({
            "kind": kind,
            "marker": tpl[start:end],
            "etc": etc_after(tpl[end:]),
        })
        prev = end
    parts.append(tpl[prev:])
    return parts, slots


def render_template(parts, slots, values):
    out = []
    for i, p in enumerate(parts):
        out.append(p)
        if i < len(slots):
            v = values[i] if i < len(values) else ""
            if not v or slots[i]["kind"] == "infra":
                v = slots[i]["marker"]
            out.append(v)
    return "".join(out)


def scan_os(work):
    masked_chars = list(work)
    vals = []
    ambiguous = False
    for m in RE_OS.finditer(work):
        a, b = m.start(1), m.end(1)
        v = work[a:b]
        norm_v = v.replace(" ", "").lower()
        if not any(o.replace(" ", "").lower() == norm_v for o in vals):
            vals.append(v)
        tail = work[b:].strip()
        for arrow in ("→", "->", "=>", "에서"):
            if tail.startswith(arrow):
                ambiguous = True
        for idx in range(a, b):
            masked_chars[idx] = " "
    if not vals:
        return "", False, work
    masked = "".join(masked_chars)
    if len(vals) > 1 or ambiguous:
        return "", True, masked
    return vals[0], True, masked


def scan_hosts(s):
    hits = []
    rng = False
    cur_chars = list(s)
    changed = False
    for m in RE_IP.finditer(s):
        a, b = m.start(), m.end()
        if a > 0 and (is_ascii_alnum(s[a - 1]) or s[a - 1] == "."):
            continue
        if b < len(s) and (("0" <= s[b] <= "9") or (s[b] == "." and b + 1 < len(s) and "0" <= s[b + 1] <= "9")):
            continue
        parts = s[a:b].split(".")
        if all(int(p) <= 255 for p in parts):
            hits.append((a, s[a:b]))
            for idx in range(a, b):
                cur_chars[idx] = " "
            changed = True
    cur = "".join(cur_chars) if changed else s
    for m in RE_TOKEN.finditer(cur):
        a, b = m.start(), m.end()
        if a > 0 and is_ascii_alnum(cur[a - 1]):
            continue
        if b + 1 < len(cur) and cur[b] == "." and "0" <= cur[b + 1] <= "9":
            continue
        tok = cur[a:b]
        if (not RE_DIGIT_RUN.search(tok)) or RE_INC_STRICT.match(tok) or RE_NOT_HOST.match(tok):
            continue
        subparts = tok.split("-")
        if len(subparts) > 1:
            first = -1
            cnt = 0
            for idx, p in enumerate(subparts):
                if RE_HOST_PART.match(p):
                    if first < 0:
                        first = idx
                    cnt += 1
            if cnt >= 2:
                rng = True
                tok = "-".join(subparts[:first + 1])
        hits.append((a, tok))
    hits.sort(key=lambda x: x[0])
    return [h[1] for h in hits], rng


def _distinct(seq):
    out = []
    seen = set()
    for item in seq:
        if item not in seen:
            seen.add(item)
            out.append(item)
    return out


def only_version(s):
    found = []
    for m in RE_VER.finditer(s):
        a, b = m.start(), m.end()
        v = s[a:b]
        comps = v.split(".")
        if len(comps) > 3:
            continue
        if a > 0:
            p = s[a - 1]
            if p in (".", ",", "/", "_") or (p == "-" and a > 1 and is_ascii_alnum(s[a - 2])):
                continue
            if is_ascii_alnum(p):
                if not (p in ("v", "V") and (a == 1 or not is_ascii_alnum(s[a - 2]))):
                    continue
        if b < len(s) and (is_ascii_alnum(s[b]) or s[b] == "_"):
            continue
        if RE_UNIT_AFTER.match(s[b:]):
            continue
        nums = [int(c) for c in comps]
        year = (len(comps[0]) == 4) and (1900 <= nums[0] <= 2100)
        if year:
            continue
        shaped = (
            (len(comps) == 2 and 1 <= nums[0] <= 12 and 1 <= nums[1] <= 31)
            or (len(comps) == 3 and len(comps[0]) == 2 and 1 <= nums[1] <= 12 and 1 <= nums[2] <= 31)
        )
        if shaped:
            ctx = s[max(0, a - 6):a] + " " + s[b:min(len(s), b + 5)]
            if RE_DATE_WORD.search(ctx):
                continue
        found.append(v)
    uniq = _distinct(found)
    return uniq[0] if len(uniq) == 1 else ""


def extract_detail_values(detail, slots):
    d = detail.replace("\r\n", " ").replace("\n", " ").replace("\r", " ").replace("\t", " ")
    d = blank_all_re(blank_all_re(d, RE_URL), RE_EMAIL)
    vals = [""] * len(slots)
    os_paren, _, masked = scan_os(d)
    names_raw, host_rng = scan_hosts(masked)
    names = _distinct(names_raw)
    rng = host_rng or (len(names) >= 2 and "부터" in masked) or any(ch in masked for ch in "~∼〜")
    target = names_raw[0] if names_raw else ""

    etc = False
    oe = False
    for m in RE_ETC.finditer(masked):
        if m.group(1) == "등":
            etc = True
        else:
            oe = True

    counts = []
    for m in RE_COUNT.finditer(masked):
        if not after_count_ok(masked[m.end():]):
            continue
        val = int(m.group(1))
        if val > 0:
            counts.append(str(val))
    counts = _distinct(counts)
    count = ""
    n = len(names)
    if oe or len(counts) > 1:
        count = ""
    elif len(counts) == 1:
        if etc or rng or n == 0 or str(n) == counts[0]:
            count = counts[0]
    elif n > 0 and not etc and not rng:
        count = str(n)

    for i, sl in enumerate(slots):
        kind = sl["kind"]
        if kind == "target":
            if not sl["etc"] and (len(names) >= 2 or host_rng):
                vals[i] = ""
            else:
                vals[i] = target
        elif kind == "version":
            vals[i] = only_version(d)
        elif kind == "count":
            vals[i] = count
        elif kind == "paren":
            vals[i] = os_paren
    return vals


def fill_template_from_detail(tpl, detail):
    parts, slots = split_template(tpl)
    if not slots:
        return tpl
    vals = extract_detail_values(detail, slots)
    return render_template(parts, slots, vals)


# ---------------------------------------------------------------------------
# Time / Formula Rules (timefn.go 포트)
# ---------------------------------------------------------------------------
def _read_word(s, i):
    n = len(s)
    while i < n and (s[i].isalnum() or s[i] in ("_", ".", "$")):
        i += 1
    return i


def _skip_quoted(s, i, q):
    n = len(s)
    i += 1
    while i < n:
        if s[i] == q:
            if i + 1 < n and s[i + 1] == q:
                i += 2
                continue
            return i + 1, True
        i += 1
    return n, False


def _split_cell(w):
    i = 0
    if i < len(w) and w[i] == "$":
        i += 1
    c0 = i
    while i < len(w) and (("A" <= w[i] <= "Z") or ("a" <= w[i] <= "z")):
        i += 1
    if i == c0 or i - c0 > 3:
        return None
    col_num = 0
    for ch in w[c0:i].upper():
        col_num = col_num * 26 + (ord(ch) - ord("A") + 1)
    if col_num > 16384:
        return None
    col = w[:i]
    row_abs = False
    if i < len(w) and w[i] == "$":
        row_abs = True
        i += 1
    r0 = i
    while i < len(w) and ("0" <= w[i] <= "9"):
        i += 1
    if i != len(w) or i == r0 or i - r0 > 7:
        return None
    rnum = int(w[r0:])
    if rnum < 1 or rnum > 1048576:
        return None
    return col, row_abs, w[r0:]


def shift_formula(formula, row):
    n = len(formula)
    out = []
    row_text = str(row)

    def keep_ref(idx):
        j = _read_word(formula, idx)
        if j < n and formula[j] == ":":
            j = _read_word(formula, j + 1)
        out.append(formula[idx:j])
        return j

    i = 0
    while i < n:
        ch = formula[i]
        if ch == '"':
            end, _ = _skip_quoted(formula, i, '"')
            out.append(formula[i:end])
            i = end
        elif ch == "'":
            end, _ = _skip_quoted(formula, i, "'")
            out.append(formula[i:end])
            i = end
            if i < n and formula[i] == "!":
                out.append("!")
                i = keep_ref(i + 1)
        elif ch == "[":
            j = i
            while j < n and formula[j] != "]":
                j += 1
            if j < n:
                j += 1
            out.append(formula[i:j])
            i = j
        elif ch.isalnum() or ch in ("_", ".", "$"):
            j = _read_word(formula, i)
            w = formula[i:j]
            nxt = formula[j] if j < n else ""
            if nxt == "!":
                out.append(w)
                out.append("!")
                i = keep_ref(j + 1)
            elif nxt in ("(", "["):
                out.append(w)
                i = j
            else:
                parsed = _split_cell(w)
                if parsed and not parsed[1]:
                    out.append(parsed[0] + row_text)
                else:
                    out.append(w)
                i = j
        else:
            out.append(ch)
            i += 1
    return "".join(out)


def parse_minutes(s):
    text = (s or "").strip()
    if text.endswith("분"):
        text = text[:-1].strip()
    # 전각 숫자 변환
    chars = []
    for ch in text:
        if "０" <= ch <= "９":
            chars.append(chr(ord(ch) - ord("０") + ord("0")))
        else:
            chars.append(ch)
    text = "".join(chars)
    if "." in text:
        head, tail = text.split(".", 1)
        if not tail or tail.strip("0") != "":
            return None
        text = head
    if not text or len(text) > 6 or not text.isdigit():
        return None
    val = int(text)
    if 0 <= val <= MAX_MINUTES:
        return val
    return None


def formula_sheets(formula):
    out = []
    n = len(formula)
    i = 0
    while i < n:
        ch = formula[i]
        if ch == '"':
            i, _ = _skip_quoted(formula, i, '"')
        elif ch == "'":
            end, ok = _skip_quoted(formula, i, "'")
            if ok and end < n and formula[end] == "!":
                name = formula[i + 1:end - 1].replace("''", "'")
                if name and name not in out:
                    out.append(name)
            i = end
        elif ch.isalnum() or ch in ("_", ".", "$"):
            j = _read_word(formula, i)
            if j < n and formula[j] == "!":
                name = formula[i:j]
                if name and name not in out:
                    out.append(name)
            i = j
        else:
            i += 1
    return out


def check_formula(formula):
    f = (formula or "").strip()
    if not f:
        return True
    if not f.startswith("=") or len(f) > MAX_FORMULA_LEN:
        return False
    depth = 0
    n = len(f)
    i = 0
    while i < n:
        ch = f[i]
        if ch == '"':
            end, ok = _skip_quoted(f, i, '"')
            if not ok:
                return False
            i = end
        elif ch == "'":
            end, ok = _skip_quoted(f, i, "'")
            if not ok:
                return False
            if "[" in f[i:end] or "]" in f[i:end]:
                return False
            i = end
        elif ch in ("[", "]", "|"):
            return False
        elif ch == "(":
            depth += 1
            i += 1
        elif ch == ")":
            depth -= 1
            if depth < 0:
                return False
            i += 1
        elif ch.isalnum() or ch in ("_", ".", "$"):
            j = _read_word(f, i)
            k = j
            while k < n and f[k] == " ":
                k += 1
            if k < n and f[k] == "(":
                name = f[i:j].upper()
                if name.startswith("_XLFN."):
                    name = name[6:]
                if name.startswith("_XLWS."):
                    name = name[6:]
                if name in DENY_FUNCS:
                    return False
            i = j
        else:
            i += 1
    return depth == 0


def ref_time_cell(formula, value):
    f = (formula or "").strip()
    if not f.startswith("=") or not check_formula(f):
        m = parse_minutes(value)
        return str(m) if m is not None else ""
    if formula_sheets(f):
        return f
    m = parse_minutes(value)
    if m is not None:
        return str(m)
    try:
        float((value or "").strip())
        return ""
    except ValueError:
        return f


def choose_time(ref_row, common_formula, past_minutes_fn, excel_row):
    """우선순위: 기준표 D열 -> 공통 함수 -> 과거 최빈(최신) 시간 -> 빈 칸."""
    raw = ""
    src = ""
    if ref_row and ref_row.get("time"):
        raw = ref_row["time"]
        src = "ref"
    elif common_formula:
        raw = common_formula
        src = "common"
    elif ref_row and past_minutes_fn:
        pm = past_minutes_fn(ref_row["gubun"], ref_row["detail"])
        if pm is not None and pm > 0:
            raw = str(pm)
            src = "past"
    if raw.startswith("="):
        raw = shift_formula(raw, excel_row)
    return raw, src


# ---------------------------------------------------------------------------
# Evidence / Noise filtering & Matching (text.go + rules.go + match.go)
# ---------------------------------------------------------------------------
def split_segments(s):
    segs = []
    cur = []

    def flush():
        t = "".join(cur).strip()
        if t and len(segs) < MAX_SEGMENTS:
            segs.append(t)
        del cur[:]

    n = len(s)
    for i, ch in enumerate(s):
        if ch in ("\n", "\r", "!", "?", "。", "！", "？"):
            flush()
        elif ch == "." and (i + 1 == n or not is_ascii_alnum(s[i + 1])):
            flush()
        elif ch == " " and i >= 2 and s[i - 2:i] in ("니다", "세요", "시오"):
            flush()
        else:
            cur.append(ch)
    flush()
    return segs


def is_signature(s, closed):
    if len(s) > 80:
        return False
    if RE_BOW.search(s) or RE_NAME.search(s):
        return True
    contact = ("@" in s) or bool(RE_PHONE.search(s))
    return (closed or (contact and bool(RE_ORG.search(s)))) and (not RE_ASK.search(s))


def clean_evidence_text(detail, ignore_words=None):
    if len(detail) > MAX_DETAIL_RUNES:
        detail = detail[:MAX_DETAIL_RUNES]
    work = detail
    for w in sorted([x for x in (ignore_words or []) if x], key=len, reverse=True):
        pattern = re.compile(re.escape(w), re.IGNORECASE)
        work = pattern.sub(" ", work)
    kept = []
    closed = False
    for line in split_segments(work):
        text = RE_GREET.sub(" ", line).strip()
        if not text.strip(" ,.~^-"):
            closed = closed or (len(kept) > 0 and bool(RE_THANK.search(line)))
            continue
        if is_signature(text, closed):
            continue
        closed = False
        kept.append(text)
    return "\n".join(kept) if kept else work.strip()


def _strip_ids(s):
    s = blank_all_re(s, RE_EMAIL)
    s = blank_all_re(s, RE_URL)
    _, has_os, masked = scan_os(s)
    chars = list(masked)
    for m in RE_INC_ANY.finditer(masked):
        for idx in range(m.start(2), m.end(2)):
            chars[idx] = " "
    masked = "".join(chars)
    chars = list(masked)
    for m in RE_TICKET.finditer(masked):
        for idx in range(m.start(1), m.end(1)):
            chars[idx] = " "
    masked = blank_all_re("".join(chars), RE_PHONE)
    # 마커 OO 제거
    chars = list(masked)
    for a, b in marker_spans(masked):
        for idx in range(a, b):
            chars[idx] = " "
    return "".join(chars), has_os


def extract_units(text):
    """한글 2음절(가중치 1) + 영문 낱말(가중치 2) 단위 딕셔너리 {token: base_weight} 반환."""
    cleaned, has_os = _strip_ids(text)
    units = {}
    hangul_run = []
    latin_run = []
    seen_os = False

    def flush_hangul():
        if len(hangul_run) >= 2:
            for i in range(len(hangul_run) - 1):
                units["h:" + hangul_run[i] + hangul_run[i + 1]] = 1.0
        del hangul_run[:]

    def flush_latin():
        nonlocal seen_os, has_os
        if not latin_run:
            return
        tok = "".join(latin_run).lower()
        del latin_run[:]
        letters = "".join(c for c in tok if not ("0" <= c <= "9"))
        if len(letters) < 2:
            if not letters or len(tok) < 2 or len(tok) > 4 or tok[0] == "v" or tok[0] <= "9":
                return
            key = tok
        else:
            key = letters
        units["l:" + key] = 2.0
        if key == "os":
            seen_os = True
        if tok.rstrip("0123456789") in OS_NAMES:
            has_os = True

    for ch in cleaned:
        if is_ascii_alnum(ch):
            flush_hangul()
            latin_run.append(ch)
        elif is_hangul(ch):
            flush_latin()
            hangul_run.append(ch)
        else:
            flush_hangul()
            flush_latin()
    flush_hangul()
    flush_latin()
    if has_os and not seen_os:
        units["l:os"] = 2.0
    return units


class WorklogMatcher(object):
    def __init__(self, refs, history, settings=None):
        self.refs = refs
        self.history = history
        self.settings = settings or {}
        self.ignore = [w for w in self.settings.get("ignore", []) if w]
        self.weights = {}
        for item in self.settings.get("weights", []):
            w = one_line(item.get("word", "")).lower()
            if w:
                self.weights[w] = float(item.get("value", 1.0))
        self.rules = [r for r in self.settings.get("rules", []) if r.get("on", True)]
        self.infra_list = [one_line(x) for x in self.settings.get("infra", []) if one_line(x)]
        self.time_formula = (self.settings.get("timeFormula") or "").strip()
        self.target_min = int(self.settings.get("target") or DEFAULT_TARGET_MIN)

        # IDF 계산 (기준표)
        self.ref_units = []
        df = collections.Counter()
        for r in refs:
            u = {}
            u.update(extract_units(r["detail"]))
            u.update(extract_units(r["template"]))
            gu = extract_units(r["gubun"])
            for k, v in gu.items():
                u.setdefault(k, v * 0.25)
            self.ref_units.append((u, extract_units(r["detail"]), extract_units(r["template"]), gu))
            for k in u:
                df[k] += 1
        n_ref = max(len(refs), 1)
        self.ref_idf = {}
        for k, cnt in df.items():
            self.ref_idf[k] = min(0.2 + math.log(float(n_ref) / float(cnt)), 3.2)

        # 과거 업무량 색인 + 최빈 처리시간 + 기존 번호 집합 + 사전 가중치 벡터
        self.hist_nos = set()
        self.hist_times = collections.defaultdict(list)  # pair_key -> [(idx, minutes)]
        self.hist_freq = collections.Counter()
        self.hist_units = []
        hdf = collections.Counter()
        for idx, h in enumerate(history):
            if h["no"]:
                self.hist_nos.add(inc_key(h["no"]))
            pk = pair_key(h["gubun"], h["detail"])
            self.hist_freq[pk] += 1
            if h["minutes"] > 0:
                self.hist_times[pk].append((idx, h["minutes"]))
            hu = extract_units(h["work"])
            self.hist_units.append(hu)
            for k in hu:
                hdf[k] += 1
        n_hist = max(len(history), 1)
        self.hist_idf = {}
        for k, cnt in hdf.items():
            self.hist_idf[k] = min(0.2 + math.log(float(n_hist) / float(cnt)), 3.2)
        self.hist_totals = []
        for hu in self.hist_units:
            self.hist_totals.append(sum(base * self.hist_idf.get(k, 1.5) for k, base in hu.items()))

    def _unit_mul(self, unit_key, raw_detail_low):
        if not self.weights:
            return 1.0
        token = unit_key[2:]
        best_mul = 1.0
        matched_len = -1
        for w, val in self.weights.items():
            if token in w or (len(w) >= 2 and w in token):
                if w in raw_detail_low and len(w) > matched_len:
                    matched_len = len(w)
                    best_mul = val
        return best_mul

    def past_minutes(self, gubun, detail):
        pk = pair_key(gubun, detail)
        entries = self.hist_times.get(pk)
        if not entries:
            return None
        counts = collections.Counter()
        last_idx = {}
        for idx, mins in entries:
            counts[mins] += 1
            last_idx[mins] = idx
        best = max(counts.keys(), key=lambda m: (counts[m], last_idx[m]))
        return best

    def _rule_hits(self, ref_row, text_low):
        hits = []
        for r in self.rules:
            g = one_line(r.get("gubun", "")).lower()
            d = one_line(r.get("detail", "")).lower()
            if g != one_line(ref_row["gubun"]).lower():
                continue
            if d and d != one_line(ref_row["detail"]).lower():
                continue
            words = [w for w in r.get("words", []) if w]
            if not words:
                continue
            found = [w for w in words if w.lower() in text_low]
            mode = r.get("mode", "any")
            if (mode == "all" and len(found) < len(words)) or (not found):
                continue
            hits.append((found, int(r.get("points", 0))))
        return hits

    def _hist_similarity(self, q_units, q_low):
        if not q_units or not self.hist_units:
            return []
        q_w = {}
        q_total = 0.0
        for k, base in q_units.items():
            w = base * self.hist_idf.get(k, 1.5)
            mul = self._unit_mul(k, q_low)
            q_w[k] = w * mul
            q_total += w * min(mul, 1.0)
        q_keys = q_w.keys()
        scored = []
        for idx, hu in enumerate(self.hist_units):
            if not hu:
                continue
            shared = 0.0
            for k in hu:
                if k in q_keys:
                    shared += q_w[k]
            if shared > 0:
                sim = 2.0 * shared / (q_total + self.hist_totals[idx])
                scored.append((sim, idx))
        scored.sort(key=lambda x: x[0], reverse=True)
        return scored

    def rank(self, detail, top_k=DEFAULT_TOP_K, hist_m=DEFAULT_HIST_M):
        clean_detail_text = clean_evidence_text(detail, self.ignore)
        text_low = clean_detail_text.lower()
        q_units = extract_units(clean_detail_text)
        hist_scored = self._hist_similarity(q_units, text_low)

        # (구분, 세부내용)별 가장 비슷한 과거 유사도
        best_hist_by_pair = {}
        for sim, idx in hist_scored:
            if sim < 0.4:
                continue
            h = self.history[idx]
            pk = pair_key(h["gubun"], h["detail"])
            if sim > best_hist_by_pair.get(pk, 0.0):
                best_hist_by_pair[pk] = sim

        candidates = []
        for r_idx, r in enumerate(self.refs):
            _, det_u, tpl_u, gub_u = self.ref_units[r_idx]

            def part_ratio(ref_u):
                if not ref_u:
                    return 0.0
                all_w = 0.0
                have_w = 0.0
                for k, base in ref_u.items():
                    w = base * self.ref_idf.get(k, 1.0)
                    all_w += w
                    if k in q_units:
                        have_w += w * self._unit_mul(k, text_low)
                return have_w / all_w if all_w > 0 else 0.0

            s_ref = 0.85 * max(part_ratio(det_u), part_ratio(tpl_u)) + 0.08 * part_ratio(gub_u)
            pk = pair_key(r["gubun"], r["detail"])
            s_hist = best_hist_by_pair.get(pk, 0.0)
            strength = max(s_ref, s_hist)
            base_pts = 100.0 * (1.0 - math.exp(-1.53 * min(strength, 5.0)))
            hits = self._rule_hits(r, text_low)
            rule_pts = sum(p for _, p in hits)
            total_pts = max(0.0, min(100.0, base_pts + rule_pts))
            why = []
            for words, pts in hits:
                sign = "+" if pts > 0 else ""
                why.append("%s %s%d" % ("/".join(words), sign, pts))
            candidates.append({
                "id": r_idx,
                "gubun": r["gubun"],
                "detail": r["detail"],
                "template": r["template"],
                "time": r.get("time", ""),
                "points": int(round(total_pts)),
                "base_points": int(round(base_pts)),
                "why": ", ".join(why),
                "freq": self.hist_freq.get(pk, 0),
            })

        candidates.sort(key=lambda c: (c["points"], c["base_points"], c["freq"]), reverse=True)
        limit = len(candidates) if len(candidates) <= 25 else top_k
        top_cands = candidates[:limit]

        # 추정 여부 판단 (match.go 기준: 60점 미만 or 1~2위 격차 10% 이내)
        unsure = True
        if top_cands and top_cands[0]["points"] >= 60:
            unsure = False
            if len(top_cands) > 1 and top_cands[1]["points"] > top_cands[0]["points"] * 0.9:
                unsure = True

        # 유사 과거 예시 M건
        examples = []
        seen_ex = set()
        for sim, idx in hist_scored:
            if sim < 0.25 or len(examples) >= hist_m:
                break
            h = self.history[idx]
            sig = (h["gubun"], h["detail"], h["work"])
            if sig in seen_ex:
                continue
            seen_ex.add(sig)
            examples.append(h)

        return clean_detail_text, top_cands, examples, unsure


# ---------------------------------------------------------------------------
# File loaders for the 3 xlsx files + targets + settings
# ---------------------------------------------------------------------------
def is_date_like(s):
    text = (s or "").strip()
    if not text:
        return False
    try:
        val = float(text)
        return 30000.0 <= val < 80000.0
    except ValueError:
        pass
    return bool(RE_DATE_NUM.match(text) or RE_DATE_KOR.match(text))


def _same_header(row, head):
    for i, h in enumerate(head):
        if norm_header(cell_at(row, i)) != h:
            return False
    return True


def load_reference_xlsx(path):
    sheets = read_xlsx_sheets(path, visible_only=False, keep_formulas=True, max_col=4)
    first_rows = None
    chosen = None
    for _, rows, formulas in sheets:
        # D열 수식 병합
        merged = []
        for r_idx, row in enumerate(rows):
            a = cell_at(row, 0).strip()
            b = cell_at(row, 1).strip()
            c = cell_at(row, 2).strip()
            d_val = cell_at(row, 3).strip()
            d_form = formulas.get((r_idx, 3), "")
            d = ref_time_cell(d_form, d_val)
            merged.append([a, b, c, d])
        # 처음 20행 중 A, B, C가 모두 찬 첫 줄 탐색
        parsed = _parse_reference_rows(merged, allow_no_header_by_time=False)
        if first_rows is None:
            first_rows = parsed
        if any(split_template(r["template"])[1] for r in parsed):
            chosen = parsed
            break
    out = chosen if chosen is not None else (first_rows or [])
    if not out:
        raise WorklogXlsxError("기준표(%s)에서 A(구분)/B(세부내용)/C(작업내용) 행을 찾지 못했습니다." % os.path.basename(path))
    return out


def _parse_reference_rows(merged, allow_no_header_by_time=False):
    start = len(merged)
    head = None
    for r_idx, line in enumerate(merged[:HEADER_SCAN_ROWS]):
        if line[0] and line[1] and line[2]:
            _, slots = split_template(line[2])
            is_time_data = bool(allow_no_header_by_time and re.match(r"^\d+(?:\.\d+)?$", line[3]))
            if slots or is_time_data:
                start = r_idx
            else:
                start = r_idx + 1
                head = [norm_header(line[0]), norm_header(line[1]), norm_header(line[2])]
            break
    parsed = []
    seen = {}
    gubun = ""
    detail = ""
    for line in merged[start:]:
        a, b, c, d = line[0], line[1], line[2], line[3]
        if head is not None and _same_header(line[:3], head):
            continue
        if a:
            gubun = a
            detail = ""
        if not b and not c:
            continue
        if b:
            detail = b
        key = (gubun, detail, c)
        if key not in seen:
            seen[key] = len(parsed)
            parsed.append({"gubun": gubun, "detail": detail, "template": c, "time": d})
        elif not parsed[seen[key]]["time"] and d:
            parsed[seen[key]]["time"] = d
    return parsed


def load_reference_tsv(path):
    """탭 구분 텍스트 기준표(sabu1.txt / .tsv)를 읽어 refs 리스트 반환."""
    raw = None
    for enc in ("utf-8-sig", "cp949", "euc-kr"):
        try:
            with open(path, "r", encoding=enc) as f:
                raw = f.read()
            break
        except UnicodeDecodeError:
            continue
    if raw is None:
        with open(path, "r", encoding="utf-8-sig", errors="replace") as f:
            raw = f.read()

    merged = []
    for raw_line in raw.splitlines():
        if not raw_line.strip():
            continue
        cols = raw_line.split("\t")
        a = cols[0].strip() if len(cols) > 0 else ""
        b = cols[1].strip() if len(cols) > 1 else ""
        c = cols[2].strip() if len(cols) > 2 else ""
        d_val = cols[3].strip() if len(cols) > 3 else ""
        if d_val.startswith("="):
            d = ref_time_cell(d_val, "")
        else:
            d = ref_time_cell("", d_val)
        merged.append([a, b, c, d])
    out = _parse_reference_rows(merged, allow_no_header_by_time=True)
    if not out:
        raise WorklogXlsxError("기준표(%s)에서 탭 구분 A(구분)/B(세부내용)/C(작업내용) 행을 찾지 못했습니다." % os.path.basename(path))
    return out


def load_reference_file(path):
    """확장자에 따라 기준표(.txt/.tsv 또는 .xlsx)를 자동 로드."""
    low = (path or "").lower()
    if low.endswith(".txt") or low.endswith(".tsv"):
        return load_reference_tsv(path)
    return load_reference_xlsx(path)


def load_reference_cache(cache_path):
    """저장된 기준표 캐시 JSON(.worklog_ref_cache.json)을 읽어 (refs, meta) 반환."""
    if not cache_path or not os.path.isfile(cache_path):
        return None, {}
    try:
        with open(cache_path, "r", encoding="utf-8-sig") as f:
            data = json.load(f)
    except (OSError, ValueError):
        return None, {}
    if not isinstance(data, dict) or not isinstance(data.get("refs"), list) or not data["refs"]:
        return None, {}
    refs = []
    for item in data["refs"]:
        if not isinstance(item, dict):
            continue
        refs.append({
            "gubun": str(item.get("gubun", "")),
            "detail": str(item.get("detail", "")),
            "template": str(item.get("template", "")),
            "time": str(item.get("time", "")),
        })
    if not refs:
        return None, {}
    return refs, data


def save_reference_cache(cache_path, refs, source_path=""):
    """파싱된 기준표(refs)를 재사용 가능한 JSON 캐시로 저장."""
    if not cache_path or not refs:
        return
    src_abs = os.path.abspath(source_path) if source_path else ""
    src_name = os.path.basename(source_path) if source_path else ""
    src_mtime = 0.0
    src_size = 0
    if source_path and os.path.isfile(source_path):
        try:
            st = os.stat(source_path)
            src_mtime = float(st.st_mtime)
            src_size = int(st.st_size)
        except OSError:
            pass
    payload = {
        "version": 1,
        "source_name": src_name,
        "source_path": src_abs,
        "source_mtime": src_mtime,
        "source_size": src_size,
        "saved_at": datetime.datetime.now().strftime("%Y-%m-%d %H:%M:%S"),
        "refs": refs,
    }
    parent = os.path.dirname(os.path.abspath(cache_path))
    if parent:
        os.makedirs(parent, exist_ok=True)
    tmp_path = cache_path + ".tmp.%d" % os.getpid()
    with open(tmp_path, "w", encoding="utf-8") as f:
        json.dump(payload, f, ensure_ascii=False, indent=2)
    os.replace(tmp_path, cache_path)


def load_reference_with_cache(ref_path="", cache_path="", force_refresh=False):
    """
    기준표(.txt/.tsv/.xlsx)를 캐시와 함께 로드한다. 반환: (refs, info_msg)
    - ref_path가 있고 cache_path가 동일(이름/크기/mtime)이면 캐시 즉시 재사용.
    - ref_path가 바뀌었거나 캐시가 없으면 파싱 후 cache_path에 영구 저장.
    - ref_path가 비어 있으면 저장된 cache_path를 그대로 재사용.
    """
    cached_refs, meta = load_reference_cache(cache_path) if cache_path else (None, {})
    if ref_path:
        if ref_path.lower().endswith(".json"):
            j_refs, j_meta = load_reference_cache(ref_path)
            if not j_refs:
                raise WorklogXlsxError("기준표 캐시 JSON을 읽을 수 없습니다: %s" % ref_path)
            return j_refs, "캐시 재사용(%s, %d행)" % (os.path.basename(ref_path), len(j_refs))
        if cached_refs and not force_refresh and os.path.isfile(ref_path):
            try:
                st = os.stat(ref_path)
                if (
                    meta.get("source_name") == os.path.basename(ref_path)
                    and int(meta.get("source_size", -1)) == int(st.st_size)
                    and abs(float(meta.get("source_mtime", -1.0)) - float(st.st_mtime)) < 1e-3
                ):
                    return cached_refs, "캐시 재사용(%s, %d행)" % (meta.get("source_name") or os.path.basename(cache_path), len(cached_refs))
            except OSError:
                pass
        refs = load_reference_file(ref_path)
        if cache_path:
            try:
                save_reference_cache(cache_path, refs, source_path=ref_path)
                return refs, "기준표 로드 및 캐시 저장(%s -> %s, %d행)" % (
                    os.path.basename(ref_path), os.path.basename(cache_path), len(refs)
                )
            except OSError:
                return refs, "기준표 로드(%s, %d행)" % (os.path.basename(ref_path), len(refs))
        return refs, "기준표 로드(%s, %d행)" % (os.path.basename(ref_path), len(refs))
    if cached_refs:
        src_lbl = meta.get("source_name") or os.path.basename(cache_path)
        return cached_refs, "저장된 기준표 캐시 재사용(원본 %s, %d행)" % (src_lbl, len(cached_refs))
    raise WorklogXlsxError("기준표(--ref) 또는 저장된 기준표 캐시(--ref-cache)가 필요합니다.")


def _find_history_header(rows):
    for r_idx, line in enumerate(rows[:HEADER_SCAN_ROWS]):
        filled = sum(1 for i in range(9) if cell_at(line, i).strip() != "")
        a = cell_at(line, 0).strip()
        if filled >= MIN_HEADER_CELLS and a and not is_date_like(a):
            return r_idx
    return -1


def load_history_xlsx(path):
    sheets = read_xlsx_sheets(path, visible_only=False, keep_formulas=False, max_col=9)
    out = []
    found_sheet = False
    for _, rows, _ in sheets:
        h_idx = _find_history_header(rows)
        if h_idx < 0:
            continue
        below = rows[h_idx + 1:h_idx + 1 + BELOW_SCAN_ROWS]
        has_data = False
        has_date = False
        for line in below:
            if any(cell_at(line, i).strip() != "" for i in range(9)):
                has_data = True
            if is_date_like(cell_at(line, 0)):
                has_date = True
        if has_data and not has_date:
            continue
        found_sheet = True
        head = [norm_header(cell_at(rows[h_idx], i)) for i in range(9)]
        for line in rows[h_idx + 1:]:
            if _same_header(line, head):
                continue
            date_s = cell_at(line, 0).strip()
            infra = cell_at(line, 1).strip()
            gubun = cell_at(line, 2).strip()
            detail = cell_at(line, 3).strip()
            work = cell_at(line, 4).strip()
            time_s = cell_at(line, 5).strip()
            user = cell_at(line, 6).strip()
            dept = cell_at(line, 7).strip()
            no = cell_at(line, 8).strip()
            if not (gubun or detail or work or no):
                continue
            mins = parse_minutes(time_s) or 0
            out.append({
                "date": date_s, "infra": infra, "gubun": gubun, "detail": detail,
                "work": work, "minutes": mins, "user": user, "dept": dept, "no": no,
            })
    if not found_sheet:
        raise WorklogXlsxError(
            "과거 업무량(%s)에서 A~I열 업무량 표를 찾지 못했습니다." % os.path.basename(path)
        )
    return out


def _decode_csv_bytes(data):
    if data.startswith(b"\xef\xbb\xbf"):
        return data[3:].decode("utf-8")
    if data.startswith(b"\xff\xfe"):
        return data[2:].decode("utf-16le")
    if data.startswith(b"\xfe\xff"):
        return data[2:].decode("utf-16be")
    try:
        return data.decode("utf-8")
    except UnicodeDecodeError:
        return data.decode("cp949")


def _load_incident_csv_bytes(data, filter_keys=None, stats_out=None):
    text = _decode_csv_bytes(data)
    reader = csv.reader(io.StringIO(text))
    rows = list(reader)
    if len(rows) > CSV_FIRST_ROW and len(rows[CSV_FIRST_ROW]) == 1 and "\t" in rows[CSV_FIRST_ROW][0]:
        rows = list(csv.reader(io.StringIO(text), delimiter="\t"))
    items = []
    scanned = 0
    for line in rows[CSV_FIRST_ROW:]:
        no = clean_no(cell_at(line, CSV_COL_NO))
        if not no:
            continue
        scanned += 1
        if filter_keys is not None and inc_key(no) not in filter_keys:
            continue
        user, dept = split_user_dept(cell_at(line, CSV_COL_USER))
        detail = clean_detail(cell_at(line, CSV_COL_DETAIL))
        items.append({"no": no, "user": user, "dept": dept, "detail": detail})
    if stats_out is not None:
        stats_out["scanned"] = scanned
        stats_out["dropped"] = scanned - len(items)
    return items, ""


def load_incident_file(path, filter_keys=None, stats_out=None):
    with open(path, "rb") as f:
        data = f.read()
    is_zip = data.startswith(b"PK\x03\x04") or data.startswith(b"PK\x05\x06")
    if not is_zip and not data.startswith(OLE_MAGIC):
        local_stats = {}
        items, sheet_name = _load_incident_csv_bytes(data, filter_keys=filter_keys, stats_out=local_stats)
        if local_stats.get("scanned", 0) == 0:
            raise WorklogXlsxError("인시던트 파일(%s)의 C열에서 번호를 찾지 못했습니다." % os.path.basename(path))
        if stats_out is not None:
            stats_out.update(local_stats)
        return items, sheet_name

    sheets = read_xlsx_sheets(
        path,
        visible_only=True,
        keep_formulas=False,
        max_col=CSV_COL_DETAIL + 1,
        only_cols=(CSV_COL_NO, CSV_COL_USER, CSV_COL_DETAIL),
    )
    chosen_items = None
    chosen_sheet = ""
    chosen_scanned = 0
    for sh_name, rows, _ in sheets:
        items = []
        scanned = 0
        has_real = False
        for line in rows[CSV_FIRST_ROW:]:
            no = clean_no(cell_at(line, CSV_COL_NO))
            if not no:
                continue
            scanned += 1
            if RE_INC_NO.match(no):
                has_real = True
            if filter_keys is not None and inc_key(no) not in filter_keys:
                continue
            user, dept = split_user_dept(cell_at(line, CSV_COL_USER))
            detail = clean_detail(cell_at(line, CSV_COL_DETAIL))
            items.append({"no": no, "user": user, "dept": dept, "detail": detail})
        if scanned > 0 and (has_real or chosen_items is None):
            chosen_items = items
            chosen_scanned = scanned
            chosen_sheet = sh_name if len(sheets) >= 2 else ""
        if has_real:
            break
    if chosen_items is None or chosen_scanned == 0:
        raise WorklogXlsxError(
            "인시던트 파일(%s)의 3번째 줄 이후 C열에서 번호를 찾지 못했습니다." % os.path.basename(path)
        )
    if stats_out is not None:
        stats_out["scanned"] = chosen_scanned
        stats_out["dropped"] = chosen_scanned - len(chosen_items)
    return chosen_items, chosen_sheet


def merge_incidents_with_stats(paths, on_file=None, filter_keys=None):
    """복수 인시던트 파일 병합 (뒤 파일 우선, 빈 값은 기존 값 유지) + 파일별 통계 반환."""
    active_keys = None
    if filter_keys is not None:
        active_keys = set(inc_key(k) for k in filter_keys if inc_key(k))
    pool = {}
    order = []
    stats = []
    for idx, p in enumerate(paths, 1):
        f_meta = {}
        items, sheet_name = load_incident_file(p, filter_keys=active_keys, stats_out=f_meta)
        if on_file is not None:
            on_file(idx, p, items, sheet_name)
        added = 0
        merged = 0
        max_len = 0
        for it in items:
            max_len = max(max_len, len(it["detail"]))
            k = inc_key(it["no"])
            if not k:
                continue
            if k in pool:
                old = pool[k]
                pool[k] = {
                    "no": it["no"],
                    "user": it["user"] or old["user"],
                    "dept": it["dept"] or old["dept"],
                    "detail": it["detail"] or old["detail"],
                }
                merged += 1
            else:
                pool[k] = it
                order.append(k)
                added += 1
        scanned = f_meta.get("scanned", len(items))
        dropped = f_meta.get("dropped", scanned - len(items))
        stats.append({
            "path": p,
            "sheet": sheet_name,
            "scanned": scanned,
            "dropped": dropped,
            "count": len(items),
            "added": added,
            "merged": merged,
            "max_detail_chars": max_len,
        })
    return pool, order, stats


def merge_incidents(paths, filter_keys=None):
    pool, order, _ = merge_incidents_with_stats(paths, filter_keys=filter_keys)
    return pool, order


def _valid_date(y, m, d):
    try:
        dt = datetime.date(y, m, d)
        return dt.strftime("%Y-%m-%d")
    except ValueError:
        return ""


def parse_targets_text(text, year=None):
    if year is None:
        year = datetime.date.today().year
    text = text.lstrip("\ufeff").replace("\r\n", "\n").replace("\r", "\n")
    items = []
    warnings = []
    for line_no, raw in enumerate(text.split("\n"), 1):
        toks = raw.split()
        if not toks:
            continue
        no = ""
        date_s = ""
        bad_date = False
        for tok in toks:
            if RE_TIME_ONLY.match(tok):
                continue
            m = RE_DATE_YMD.match(tok)
            if m:
                d = _valid_date(int(m.group(1)), int(m.group(2)), int(m.group(3)))
                if d and not date_s:
                    date_s = d
                elif not d:
                    bad_date = True
                continue
            m = RE_DATE_8.match(tok)
            if m:
                y = int(m.group(1))
                if 1905 <= y <= 2100:
                    d = _valid_date(y, int(m.group(2)), int(m.group(3)))
                    if d:
                        if not date_s:
                            date_s = d
                        continue
            m = RE_DATE_MD.match(tok)
            if m:
                d = _valid_date(year, int(m.group(1)), int(m.group(2)))
                if d and not date_s:
                    date_s = d
                elif not d:
                    bad_date = True
                continue
            if (not no) or (RE_INC_NO.match(tok) and not RE_INC_NO.match(no)):
                no = tok
        if not no and date_s:
            items.append({"date": date_s, "no": "", "blank": True})
            continue
        if not no or not any("0" <= c <= "9" for c in no):
            warnings.append("%d번째 줄: 인시던트번호가 없어 건너뜁니다." % line_no)
            continue
        if not date_s and bad_date:
            warnings.append("%d번째 줄: 날짜 형식이 올바르지 않아 비워 둡니다." % line_no)
        items.append({"date": date_s, "no": no})
    return items, warnings


def load_settings(path):
    if not path:
        return {}
    with open(path, "r", encoding="utf-8-sig") as f:
        return json.load(f)


# ---------------------------------------------------------------------------
# Prompt builder & Ollama API client
# ---------------------------------------------------------------------------
def compact_detail_for_prompt(detail_text, max_chars=DEFAULT_MAX_DETAIL_CHARS, cands=None):
    """
    긴 한국어 상세 내용(예: 수천~2만 자)이 num_ctx 8192를 넘지 않도록
    앞부분 + 후보 키워드 매칭 줄 + 뒷부분(요청 본문 위치)을 보존해 발췌한다.
    """
    text = (detail_text or "").strip()
    if max_chars <= 0 or len(text) <= max_chars:
        return text

    lines = [ln.strip() for ln in text.split("\n") if ln.strip()]
    if len(lines) <= 2:
        head_len = int(max_chars * 0.6)
        tail_len = max(max_chars - head_len - 40, 120)
        omitted = len(text) - head_len - tail_len
        if omitted <= 0:
            return text[:max_chars]
        return text[:head_len] + ("\n[...중간 %d자 생략됨...]\n" % omitted) + text[-tail_len:]

    # 후보 구분/세부내용 키워드 추출
    keywords = set()
    for c in (cands or [])[:5]:
        for fld in (c.get("gubun", ""), c.get("detail", "")):
            for tok in re.split(r"[\s/,()·\-_]+", fld):
                tok = tok.strip().lower()
                if len(tok) >= 2:
                    keywords.add(tok)

    chosen_idx = set()
    # 앞 3줄, 뒤 3줄 우선 포함
    for i in range(min(3, len(lines))):
        chosen_idx.add(i)
    for i in range(max(0, len(lines) - 3), len(lines)):
        chosen_idx.add(i)

    # 키워드가 많이 포함된 줄 추가
    scored_mid = []
    for i, ln in enumerate(lines):
        if i in chosen_idx:
            continue
        low = ln.lower()
        hits = sum(1 for kw in keywords if kw in low)
        if hits > 0:
            scored_mid.append((hits, -i, i))
    scored_mid.sort(reverse=True)
    for _, _, i in scored_mid:
        chosen_idx.add(i)

    ordered = sorted(chosen_idx)
    out = []
    used = 0
    prev = -1
    for i in ordered:
        ln = lines[i]
        gap = (prev >= 0 and i > prev + 1)
        marker = "[...생략...]\n" if gap else ""
        remain = max_chars - used - len(marker) - 1
        if remain <= 30:
            if not out or out[-1] != "[...중간 내용 생략됨...]":
                out.append("[...중간 내용 생략됨...]")
            break
        if len(ln) > remain:
            ln = ln[:remain] + "..."
        if marker:
            out.append("[...생략...]")
            used += len("[...생략...]") + 1
        out.append(ln)
        used += len(ln) + 1
        prev = i
    omitted_total = max(len(text) - used, 0)
    header = "[※ 원문 %d자 중 핵심 발췌(규칙 채점·슬롯 추출은 전체 원문 기준)]\n" % len(text)
    if omitted_total > 0:
        return header + "\n".join(out)
    return "\n".join(out)


def build_user_prompt(
    incident,
    clean_detail_text,
    cands,
    examples,
    infra_list,
    ignore_list,
    max_detail_chars=DEFAULT_MAX_DETAIL_CHARS,
    prompt_mode=DEFAULT_PROMPT_MODE,
):
    prompt_detail = compact_detail_for_prompt(clean_detail_text, max_chars=max_detail_chars, cands=cands)
    if prompt_mode in ("id-only", "compact"):
        parts = [
            "[번호] %s" % incident["no"],
            "[상세]\n%s" % (prompt_detail or "(빈 내용)"),
        ]
        cand_lines = []
        for c in cands:
            line = "%d|%s|%s|%s|%d" % (c["id"], c["gubun"], c["detail"], c["template"], c["points"])
            if c["why"]:
                line += "|%s" % c["why"]
            cand_lines.append(line)
        parts.append("[후보 id|구분|세부|양식|점수]\n%s" % ("\n".join(cand_lines) if cand_lines else "(없음)"))
        if examples:
            ex_lines = [
                "%s|%s|%s|%s" % (h["gubun"], h["detail"], h["work"], str(h["minutes"]) if h["minutes"] > 0 else "")
                for h in examples
            ]
            parts.append("[과거]\n%s" % "\n".join(ex_lines))
        if prompt_mode == "compact" and infra_list:
            parts.append("[인프라] %s" % ", ".join(infra_list))
        if ignore_list:
            parts.append("[제외] %s" % ", ".join(ignore_list))
        return "\n".join(parts)

    cand_lines = []
    for c in cands:
        why_txt = c["why"] if c["why"] else "-"
        cand_lines.append(
            "- id=%d | %s | %s | %s | 점수=%d | 규칙=%s"
            % (c["id"], c["gubun"], c["detail"], c["template"], c["points"], why_txt)
        )
    if not cand_lines:
        cand_lines.append("(후보 없음)")

    ex_lines = []
    for h in examples:
        mins = str(h["minutes"]) if h["minutes"] > 0 else ""
        ex_lines.append("- %s | %s | %s | %s" % (h["gubun"], h["detail"], h["work"], mins))
    if not ex_lines:
        ex_lines.append("(유사 과거 업무량 없음)")

    infra_txt = ", ".join(infra_list) if infra_list else "(없음 — 항상 OO 유지)"
    ignore_txt = ", ".join(ignore_list) if ignore_list else "(없음)"

    return (
        "아래 인시던트를 worklog-autofill 규칙에 따라 분류하고 작업내용 한 줄을 작성하세요.\n\n"
        "[인시던트 정보]\n"
        "- 번호: %s\n"
        "- 요청자/부서: %s / %s\n"
        "- 상세 내용(인사말·서명 제거):\n%s\n\n"
        "[기준표 후보 (id | 구분 | 세부내용 | 작업내용 양식 | 점수 | 규칙)]\n%s\n\n"
        "[유사 과거 업무량 참고 (구분 | 세부내용 | 작업내용 | 처리시간)]\n%s\n\n"
        "[허용 인프라 목록]\n%s\n\n"
        "[제외 단어]\n%s\n\n"
        "JSON 객체 하나만 응답하세요."
        % (
            incident["no"],
            incident["user"],
            incident["dept"],
            prompt_detail or "(빈 내용)",
            "\n".join(cand_lines),
            "\n".join(ex_lines),
            infra_txt,
            ignore_txt,
        )
    )


def normalize_api_host(host):
    return host.replace("0.0.0.0", "127.0.0.1").replace("[::]", "127.0.0.1")


def _extract_json_obj(raw_text):
    text = (raw_text or "").strip()
    if not text:
        raise ValueError("empty response")
    try:
        obj = json.loads(text)
        if isinstance(obj, dict):
            return obj
    except ValueError:
        pass
    # 코드블록/부가설명 섞여 있을 때 첫 균형 잡힌 JSON 객체 추출
    start = text.find("{")
    if start < 0:
        raise ValueError("no json object found")
    depth = 0
    in_str = False
    esc = False
    for i in range(start, len(text)):
        ch = text[i]
        if in_str:
            if esc:
                esc = False
            elif ch == "\\":
                esc = True
            elif ch == '"':
                in_str = False
        else:
            if ch == '"':
                in_str = True
            elif ch == "{":
                depth += 1
            elif ch == "}":
                depth -= 1
                if depth == 0:
                    return json.loads(text[start:i + 1])
    raise ValueError("unterminated json object")


def call_ollama_chat(
    host,
    model,
    system_prompt,
    user_prompt,
    threads,
    num_ctx,
    timeout,
    think=DEFAULT_THINK,
    temperature=DEFAULT_SAMPLE_TEMP,
    sample_top_k=DEFAULT_SAMPLE_TOP_K,
    sample_top_p=DEFAULT_SAMPLE_TOP_P,
):
    norm_host = normalize_api_host(host)
    url = "http://%s/api/chat" % norm_host
    options = {
        "num_thread": int(threads),
        "num_ctx": int(num_ctx),
        "temperature": float(temperature),
        "top_k": int(sample_top_k),
        "top_p": float(sample_top_p),
    }
    payload = {
        "model": model,
        "stream": False,
        "format": "json",
        "messages": [
            {"role": "system", "content": system_prompt},
            {"role": "user", "content": user_prompt},
        ],
        "options": options,
    }
    think_norm = str(think).strip().lower() if think is not None else ""
    if think_norm in VALID_THINK_LEVELS:
        payload["think"] = think_norm

    def _post(obj):
        data = json.dumps(obj, ensure_ascii=False).encode("utf-8")
        req = urllib.request.Request(
            url,
            data=data,
            headers={"Content-Type": "application/json"},
            method="POST",
        )
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            return resp.read().decode("utf-8")

    try:
        body = _post(payload)
    except urllib.error.HTTPError as exc:
        err_body = ""
        try:
            err_body = exc.read().decode("utf-8", errors="replace")
        except Exception:
            err_body = ""
        if exc.code == 400 and "think" in payload and "does not support thinking" in err_body.lower():
            sys.stderr.write(
                "\n[WARN] 모델(%s)이 think=%s 옵션을 지원하지 않습니다. "
                "bash fix_glimmer_thinking.sh 로 :local-6c-r 태그를 먼저 생성하거나 --think default 를 지정하세요. "
                "(이번 요청은 think 없이 1회 재시도합니다)\n" % (model, payload["think"])
            )
            sys.stderr.flush()
            payload.pop("think", None)
            body = _post(payload)
        else:
            raise

    parsed = json.loads(body)
    content = parsed.get("message", {}).get("content", "")
    return _extract_json_obj(content)


def _parse_int_id(val):
    if isinstance(val, bool):
        return None
    if isinstance(val, int):
        return val
    if isinstance(val, str):
        s = val.strip()
        if re.match(r"^-?[0-9]+$", s):
            return int(s)
    return None


def build_laya_payload(state_text, cands):
    """Build ordered /v1/systemone request payload matching laya-runner Go server."""
    criteria = collections.OrderedDict()
    for c in cands:
        desc = "%s / %s / %s" % (c.get("gubun", ""), c.get("detail", ""), c.get("template", ""))
        criteria[str(c["id"])] = desc
    criteria["-1"] = "해당 없음 (후보에 맞는 항목 없음)"
    return {
        "model": LAYA_MODEL_LABEL,
        "state": state_text,
        "questions": {
            "pick": {
                "type": "choice",
                "instructions": "인시던트 상세 내용을 읽고 가장 알맞은 기준표 후보 번호 하나를 선택하세요.",
                "criteria": criteria,
            }
        },
    }


def call_laya_systemone(laya_url, state_text, cands, timeout=60, sure_threshold=DEFAULT_LAYA_SURE_THRESHOLD):
    """Laya FP32 ONNX (laya-runner serve) /v1/systemone HTTP 호출 (Python stdlib urllib 전용)."""
    if not cands:
        return {"candidate_id": -1, "confidence": "unsure", "laya_detail": {}}
    payload = build_laya_payload(state_text, cands)
    req = urllib.request.Request(
        laya_url,
        data=json.dumps(payload, ensure_ascii=False).encode("utf-8"),
        headers={"Content-Type": "application/json"},
        method="POST",
    )
    with urllib.request.urlopen(req, timeout=timeout) as resp:
        parsed = json.loads(resp.read().decode("utf-8"))
    ans = parsed.get("answers", {}).get("pick", {})
    cid = _parse_int_id(ans.get("choice", -1))
    if cid is None:
        cid = -1
    verdict = ans.get("verdict", "")
    if verdict not in ("sure", "unsure"):
        top_p = ans.get("answer_confidence", 0.0)
        verdict = "sure" if float(top_p) >= sure_threshold else "unsure"
    return {"candidate_id": cid, "confidence": verdict, "laya_detail": ans}


def _validate_infra(ai_infra, clean_detail_text, allowed_infra):
    cand = one_line(ai_infra)
    if not cand or cand == "OO":
        return "OO"
    low_detail = (clean_detail_text or "").lower()
    for item in allowed_infra:
        if cand == item and item.lower() in low_detail:
            return item
    return "OO"


def resolve_adv_think(think, adv_think=""):
    """--adv 어드바이저 재판단 추론 강도 결정: --adv-think 우선, 없으면 --think(medium/high/xhigh), 기본 medium."""
    if adv_think:
        return adv_think
    if think in ("medium", "high", "xhigh"):
        return think
    return DEFAULT_ADV_THINK


def _adv_trigger_reason(ai_res, cand_by_id):
    """1차 low 응답이 어드바이저 재판단 대상(애매)인지 판정. 확정이면 빈 문자열 반환."""
    if not isinstance(ai_res, dict):
        return "invalid_candidate"
    cid = _parse_int_id(ai_res.get("candidate_id", -1))
    if cid == -1:
        return "no_match"
    if not (isinstance(cid, int) and cid in cand_by_id):
        return "invalid_candidate"
    if ai_res.get("confidence") != "sure":
        return "unsure"
    return ""


def compute_auto_num_ctx(system_prompt, user_prompt, think="low", max_ctx=DEFAULT_NUM_CTX):
    """프롬프트 글자 길이(한글/영문 비율)와 추론 강도에 따라 2048/4096/8192 버킷으로 num_ctx 자동 산출."""
    combined = (system_prompt or "") + "\n" + (user_prompt or "")
    non_ascii = sum(1 for ch in combined if ord(ch) > 127)
    ascii_cnt = len(combined) - non_ascii
    est_in = int(non_ascii * 1.3 + ascii_cnt * 0.4) + 128
    if think == "low":
        headroom = 768
    elif think == "medium":
        headroom = 1536
    else:
        headroom = 2560
    need = est_in + headroom
    for bucket in (2048, 4096, 8192):
        if bucket >= max_ctx:
            return max_ctx
        if need <= bucket:
            return bucket
    return max_ctx


def process_targets(
    targets,
    pool,
    matcher,
    mode=DEFAULT_MODE,
    host=DEFAULT_HOST,
    model=DEFAULT_MODEL,
    threads=DEFAULT_THREADS,
    num_ctx=0,
    timeout=DEFAULT_TIMEOUT,
    top_k=DEFAULT_TOP_K,
    hist_m=DEFAULT_HIST_M,
    start_row=2,
    system_prompt=None,
    ai_caller=None,
    max_detail_chars=DEFAULT_MAX_DETAIL_CHARS,
    on_row=None,
    progress_stream=None,
    think=DEFAULT_THINK,
    temperature=DEFAULT_SAMPLE_TEMP,
    sample_top_k=DEFAULT_SAMPLE_TOP_K,
    sample_top_p=DEFAULT_SAMPLE_TOP_P,
    ai_log_fp=None,
    stats_out=None,
    prompt_mode=DEFAULT_PROMPT_MODE,
    laya_url="",
    laya_workers=DEFAULT_LAYA_WORKERS,
    laya_sure_threshold=DEFAULT_LAYA_SURE_THRESHOLD,
    adv=False,
    adv_think="",
):
    eff_engine = "laya-onnx" if laya_url else "ollama"
    eff_prompt_mode = "id-only" if laya_url else prompt_mode
    eff_model = LAYA_MODEL_LABEL if laya_url else model
    use_adv = bool(adv and not laya_url and mode in ("ai", "hybrid"))
    eff_adv_think = resolve_adv_think(think, adv_think) if use_adv else ""
    eff_think = ("low->%s" % eff_adv_think) if use_adv else ("n/a" if laya_url else think)
    if system_prompt is None:
        system_prompt = default_system_prompt_for(eff_prompt_mode)
    if ai_caller is None:
        ai_caller = call_ollama_chat

    if stats_out is not None:
        stats_out.setdefault("hybrid_rule", 0)
        stats_out.setdefault("ai_ok", 0)
        stats_out.setdefault("ai_no_match", 0)
        stats_out.setdefault("ai_invalid_candidate", 0)
        stats_out.setdefault("ai_error", 0)
        stats_out.setdefault("adv_calls", 0)
        stats_out.setdefault("rule_only", 0)
        stats_out.setdefault("missing", 0)
        stats_out.setdefault("blank", 0)
        stats_out.setdefault("elapsed_sec", 0.0)

    def _is_blank_target(tgt):
        return bool(tgt.get("blank") or not tgt.get("no"))

    no_counts = collections.Counter(inc_key(t["no"]) for t in targets if not _is_blank_target(t))
    inc_indices = []
    inc_seq = 0
    for t in targets:
        if _is_blank_target(t):
            inc_indices.append(0)
        else:
            inc_seq += 1
            inc_indices.append(inc_seq)
    inc_total = inc_seq
    out_rows = []
    prompt_previews = []

    def _finalize_item(ctx, ai_res=None, ai_exc=None):
        idx = ctx["idx"]
        inc_idx = ctx["inc_idx"]
        tgt = ctx["tgt"]
        inc = ctx["inc"]
        excel_row = ctx["excel_row"]
        notes = ctx["notes"]
        t0 = ctx["t0"]

        if ctx.get("blank"):
            row_out = [""] * 11
            out_rows.append(row_out)
            if stats_out is not None:
                stats_out["blank"] += 1
            if on_row is not None:
                on_row(row_out)
            return

        if inc is None:
            notes.insert(0, "첨부에 없음")
            row_out = consolidate_final_row([
                tgt["date"], "OO", NEED_CHECK, NEED_CHECK, NEED_CHECK,
                "", "", "", tgt["no"], "", " / ".join(notes),
            ])
            out_rows.append(row_out)
            if stats_out is not None:
                stats_out["missing"] += 1
            if on_row is not None:
                on_row(row_out)
            if progress_stream is not None:
                progress_stream.write(
                    "[%d/%d] %s -> 첨부에 없음\n"
                    "       완성: %s | %s | %s | %s | - | - | 참고: %s\n"
                    % (inc_idx, inc_total, tgt["no"], row_out[0] or "-", row_out[2], row_out[3], row_out[4], row_out[10] or "-")
                )
                progress_stream.flush()
            return

        clean_text = ctx["clean_text"]
        cands = ctx["cands"]
        cand_by_id = ctx["cand_by_id"]
        top_cand = ctx["top_cand"]
        chosen_ref = ctx["chosen_ref"]
        infra = ctx["infra"]
        work = ctx["work"]
        confidence = ctx["confidence"]
        row_src = ctx["row_src"]
        sent_prompt = ctx["sent_prompt"]
        ai_status = ""
        ai_raw = None
        ai_error = ""

        if ctx["needs_ai"]:
            if ai_exc is not None:
                if top_cand and top_cand["points"] >= 25:
                    chosen_ref = top_cand
                    work = fill_template_from_detail(chosen_ref["template"], inc["detail"])
                ai_error = one_line(str(ai_exc))
                notes.insert(0, "AI오류(규칙폴백: %s)" % ai_error[:60])
                ai_status = "error"
                if stats_out is not None:
                    stats_out["ai_error"] += 1
            else:
                ai_raw = ai_res
                cid = _parse_int_id(ai_res.get("candidate_id", -1)) if isinstance(ai_res, dict) else None
                if isinstance(cid, int) and cid in cand_by_id:
                    chosen_ref = cand_by_id[cid]
                    confidence = "sure" if ai_res.get("confidence") == "sure" else "unsure"
                    if eff_prompt_mode == "id-only":
                        work = fill_template_from_detail(chosen_ref["template"], inc["detail"])
                        infra = "OO"
                        notes.append("AI판단(ID)")
                    else:
                        reason = one_line(ai_res.get("reason", ""))
                        ai_work = one_line(ai_res.get("work", ""))
                        work = ai_work if ai_work else fill_template_from_detail(chosen_ref["template"], inc["detail"])
                        infra = _validate_infra(ai_res.get("infra", "OO"), clean_text, matcher.infra_list)
                        notes.append("AI판단" + ("(" + reason + ")" if reason else ""))
                    ai_status = "ok"
                    if stats_out is not None:
                        stats_out["ai_ok"] += 1
                elif cid == -1:
                    notes.insert(0, NEED_CHECK)
                    notes.append("AI매칭없음")
                    ai_status = "no_match"
                    if stats_out is not None:
                        stats_out["ai_no_match"] += 1
                else:
                    # 유효하지 않은 id -> 규칙 1위 안전 폴백
                    if top_cand and top_cand["points"] >= 25:
                        chosen_ref = top_cand
                        work = fill_template_from_detail(chosen_ref["template"], inc["detail"])
                    notes.insert(0, NEED_CHECK)
                    notes.append("AI잘못된후보(규칙폴백)")
                    ai_status = "invalid_candidate"
                    if stats_out is not None:
                        stats_out["ai_invalid_candidate"] += 1

        if chosen_ref is not None:
            gubun = chosen_ref["gubun"]
            detail_cat = chosen_ref["detail"]
            time_val, time_src = choose_time(chosen_ref, matcher.time_formula, matcher.past_minutes, excel_row)
            if confidence == "unsure" and "추정" not in notes:
                notes.insert(0, "추정")
            if not time_val:
                notes.append("시간 없음")
            elif time_src == "past":
                notes.append("과거추정시간")
        else:
            gubun = NEED_CHECK
            detail_cat = NEED_CHECK
            time_val, _ = choose_time(None, matcher.time_formula, None, excel_row)
            if NEED_CHECK not in notes:
                notes.insert(0, NEED_CHECK)

        if split_template(work)[1]:
            notes.append("OO남음")

        row_out = consolidate_final_row([
            tgt["date"],
            infra or "OO",
            gubun,
            detail_cat,
            work,
            time_val,
            inc["user"],
            inc["dept"],
            tgt["no"],
            "",
            " / ".join(notes),
        ])
        elapsed = time.time() - t0
        if stats_out is not None:
            stats_out["elapsed_sec"] += elapsed
        if ai_log_fp is not None and ai_status:
            log_rec = {
                "idx": idx + 1,
                "inc_idx": inc_idx,
                "excel_row": excel_row,
                "date": tgt["date"],
                "no": tgt["no"],
                "engine": eff_engine,
                "model": eff_model,
                "think": eff_think,
                "prompt_mode": eff_prompt_mode,
                "num_ctx": ctx.get("used_num_ctx", num_ctx),
                "elapsed_sec": round(elapsed, 2),
                "status": ai_status,
                "error": ai_error,
                "user_prompt": sent_prompt,
                "ai_raw": ai_raw,
            }
            if use_adv:
                log_rec["adv_used"] = bool(ctx.get("adv_used"))
                log_rec["adv_think"] = eff_adv_think
                log_rec["adv_trigger"] = ctx.get("adv_trigger", "")
                if ctx.get("adv_used"):
                    log_rec["low_raw"] = ctx.get("low_raw")
            ai_log_fp.write(json.dumps(log_rec, ensure_ascii=False) + "\n")
            ai_log_fp.flush()

        out_rows.append(row_out)
        if on_row is not None:
            on_row(row_out)
        if progress_stream is not None:
            src_tag = (", %s" % row_src) if row_src else ""
            time_disp = row_out[5] if row_out[5] else "-"
            who_disp = "/".join(x for x in (row_out[6], row_out[7]) if x) or "-"
            note_disp = row_out[10] if row_out[10] else "-"
            progress_stream.write(
                "[%d/%d] %s -> %s / %s (%.1fs%s, 원문 %d자)\n"
                "       완성: %s | %s | %s | %s | %s | %s | 참고: %s\n"
                % (
                    inc_idx, inc_total, tgt["no"], gubun, detail_cat, elapsed, src_tag, len(inc["detail"]),
                    row_out[0] or "-", row_out[2], row_out[3], row_out[4], time_disp, who_disp, note_disp,
                )
            )
            progress_stream.flush()

    def _prepare_item(idx, tgt):
        t0 = time.time()
        excel_row = start_row + idx
        inc_idx = inc_indices[idx]
        if _is_blank_target(tgt):
            return {
                "idx": idx,
                "inc_idx": 0,
                "tgt": tgt,
                "blank": True,
                "inc": None,
                "excel_row": excel_row,
                "notes": [],
                "t0": t0,
                "needs_ai": False,
            }

        k = inc_key(tgt["no"])
        notes = []
        if no_counts[k] > 1:
            notes.append("중복 %d" % no_counts[k])
        if k in matcher.hist_nos:
            notes.append("과거에 있음")

        inc = pool.get(k)
        if inc is None:
            return {
                "idx": idx,
                "inc_idx": inc_idx,
                "tgt": tgt,
                "blank": False,
                "inc": None,
                "excel_row": excel_row,
                "notes": notes,
                "t0": t0,
                "needs_ai": False,
            }

        clean_text, cands, examples, rule_unsure = matcher.rank(inc["detail"], top_k=top_k, hist_m=hist_m)
        cand_by_id = dict((c["id"], c) for c in cands)
        top_cand = cands[0] if cands else None

        ctx = {
            "idx": idx,
            "inc_idx": inc_idx,
            "tgt": tgt,
            "blank": False,
            "inc": inc,
            "excel_row": excel_row,
            "notes": notes,
            "t0": t0,
            "clean_text": clean_text,
            "cands": cands,
            "examples": examples,
            "cand_by_id": cand_by_id,
            "top_cand": top_cand,
            "chosen_ref": None,
            "infra": "OO",
            "work": NEED_CHECK,
            "confidence": "unsure",
            "row_src": "",
            "sent_prompt": "",
            "needs_ai": False,
            "laya_state": "",
        }

        if mode == "dry-run":
            if laya_url:
                laya_state = compact_detail_for_prompt(clean_text, max_chars=max_detail_chars, cands=cands)
                payload_txt = json.dumps(build_laya_payload(laya_state, cands), ensure_ascii=False, indent=2)
                prompt_previews.append((tgt["no"], "(Laya FP32 ONNX /v1/systemone — 시스템 프롬프트 미사용)", payload_txt))
            else:
                user_prompt = build_user_prompt(
                    inc, clean_text, cands, examples, matcher.infra_list, matcher.ignore,
                    max_detail_chars=max_detail_chars, prompt_mode=eff_prompt_mode,
                )
                prompt_previews.append((tgt["no"], system_prompt, user_prompt))
            ctx["chosen_ref"] = top_cand
            if top_cand:
                ctx["work"] = fill_template_from_detail(top_cand["template"], inc["detail"])
            notes.append("미리보기(규칙)")
            ctx["confidence"] = "unsure" if rule_unsure else "sure"
        elif mode == "rule-only":
            ctx["row_src"] = "규칙"
            if top_cand and top_cand["points"] >= 25:
                ctx["chosen_ref"] = top_cand
                ctx["work"] = fill_template_from_detail(top_cand["template"], inc["detail"])
                ctx["confidence"] = "unsure" if rule_unsure else "sure"
                notes.append("규칙판단(%d점)" % top_cand["points"])
            else:
                notes.insert(0, NEED_CHECK)
            if stats_out is not None:
                stats_out["rule_only"] += 1
        elif mode == "hybrid" and top_cand is not None and not rule_unsure:
            ctx["chosen_ref"] = top_cand
            ctx["work"] = fill_template_from_detail(top_cand["template"], inc["detail"])
            ctx["confidence"] = "sure"
            notes.append("규칙확정(%d점)" % top_cand["points"])
            ctx["row_src"] = "규칙확정"
            if stats_out is not None:
                stats_out["hybrid_rule"] += 1
        else:
            ctx["row_src"] = "Laya" if laya_url else "AI"
            ctx["needs_ai"] = True
            if laya_url:
                laya_state = compact_detail_for_prompt(clean_text, max_chars=max_detail_chars, cands=cands)
                ctx["laya_state"] = laya_state
                ctx["sent_prompt"] = laya_state
            else:
                user_prompt = build_user_prompt(
                    inc, clean_text, cands, examples, matcher.infra_list, matcher.ignore,
                    max_detail_chars=max_detail_chars, prompt_mode=eff_prompt_mode,
                )
                ctx["sent_prompt"] = user_prompt
        return ctx

    use_parallel = bool(laya_url and mode in ("ai", "hybrid") and laya_workers > 1)
    if use_parallel:
        pending = collections.deque()
        max_pending = max(laya_workers * 2, 4)
        executor = ThreadPoolExecutor(max_workers=laya_workers)
        try:
            def _drain_one():
                p_ctx, fut = pending.popleft()
                if fut is None:
                    _finalize_item(p_ctx)
                    return
                try:
                    res = fut.result()
                    _finalize_item(p_ctx, ai_res=res)
                except (urllib.error.URLError, ValueError, OSError, KeyError, TypeError) as exc:
                    _finalize_item(p_ctx, ai_exc=exc)

            for idx, tgt in enumerate(targets):
                ctx = _prepare_item(idx, tgt)
                if ctx.get("needs_ai"):
                    fut = executor.submit(
                        call_laya_systemone,
                        laya_url,
                        ctx["laya_state"],
                        ctx["cands"],
                        timeout,
                        laya_sure_threshold,
                    )
                    pending.append((ctx, fut))
                else:
                    pending.append((ctx, None))
                while len(pending) >= max_pending:
                    _drain_one()
            while pending:
                _drain_one()
        except KeyboardInterrupt:
            while pending:
                _, fut = pending.popleft()
                if fut is not None:
                    fut.cancel()
            executor.shutdown(wait=False)
            raise
        else:
            executor.shutdown(wait=True)
        return out_rows, prompt_previews

    def _call_one_ai(ctx, use_think):
        if laya_url:
            return call_laya_systemone(
                laya_url, ctx["laya_state"], ctx["cands"],
                timeout=timeout, sure_threshold=laya_sure_threshold,
            )
        req_ctx = num_ctx if (num_ctx and num_ctx > 0) else compute_auto_num_ctx(
            system_prompt, ctx["sent_prompt"], think=use_think
        )
        ctx["used_num_ctx"] = req_ctx
        if ai_caller is call_ollama_chat:
            return ai_caller(
                host, model, system_prompt, ctx["sent_prompt"], threads, req_ctx, timeout,
                think=use_think, temperature=temperature,
                sample_top_k=sample_top_k, sample_top_p=sample_top_p,
            )
        return ai_caller(host, model, system_prompt, ctx["sent_prompt"], threads, req_ctx, timeout)

    for idx, tgt in enumerate(targets):
        ctx = _prepare_item(idx, tgt)
        if ctx.get("needs_ai"):
            pass1_think = "low" if use_adv else think
            pass1_label = "AI-low" if use_adv else ctx["row_src"]
            if progress_stream is not None:
                progress_stream.write(
                    "[%d/%d] %s 처리 중... (%s, 원문 %d자)\n"
                    % (ctx["inc_idx"], inc_total, tgt["no"], pass1_label, len(ctx["inc"]["detail"]))
                )
                progress_stream.flush()
            try:
                ai_res = _call_one_ai(ctx, pass1_think)
                if use_adv:
                    trigger = _adv_trigger_reason(ai_res, ctx["cand_by_id"])
                    if trigger:
                        ctx["adv_used"] = True
                        ctx["adv_trigger"] = trigger
                        ctx["adv_think"] = eff_adv_think
                        ctx["low_raw"] = ai_res
                        if stats_out is not None:
                            stats_out["adv_calls"] += 1
                        if progress_stream is not None:
                            trig_kor = {
                                "unsure": "추정",
                                "no_match": "매칭없음",
                                "invalid_candidate": "잘못된후보",
                            }.get(trigger, trigger)
                            progress_stream.write(
                                "[%d/%d] %s 애매(%s) -> 어드바이저 재판단 중... (think=%s)\n"
                                % (ctx["inc_idx"], inc_total, tgt["no"], trig_kor, eff_adv_think)
                            )
                            progress_stream.flush()
                        try:
                            adv_res = _call_one_ai(ctx, eff_adv_think)
                            ai_res = adv_res
                            ctx["row_src"] = "AI->ADV(%s)" % eff_adv_think
                            ctx["notes"].append("어드바이저(%s)" % eff_adv_think)
                        except (urllib.error.URLError, ValueError, OSError, KeyError, TypeError) as adv_exc:
                            ctx["row_src"] = "AI-low(ADV오류)"
                            ctx["notes"].append("어드바이저오류(low유지: %s)" % one_line(str(adv_exc))[:40])
                _finalize_item(ctx, ai_res=ai_res)
            except (urllib.error.URLError, ValueError, OSError, KeyError, TypeError) as exc:
                _finalize_item(ctx, ai_exc=exc)
        else:
            _finalize_item(ctx)

    return out_rows, prompt_previews


def write_tsv(rows, output_path, include_status=True, encoding="utf-8-sig"):
    header = DEFAULT_OUTPUT_HEADER_11 if include_status else DEFAULT_OUTPUT_HEADER_9
    col_count = 11 if include_status else 9
    buf = io.StringIO()
    buf.write("\t".join(header) + "\n")
    for r in rows:
        buf.write("\t".join(tsv_cell(c) for c in r[:col_count]) + "\n")
    content = buf.getvalue()
    if output_path == "-":
        sys.stdout.write(content)
    else:
        with open(output_path, "w", encoding=encoding, newline="") as f:
            f.write(content)


def summarize_daily_minutes(rows, target_min):
    totals = collections.defaultdict(int)
    formula_cnt = collections.Counter()
    for r in rows:
        if not any(r):
            continue
        d = r[0] or "(날짜없음)"
        t = r[5]
        if t.startswith("="):
            formula_cnt[d] += 1
        else:
            m = parse_minutes(t)
            if m is not None:
                totals[d] += m
    all_dates = sorted(set(list(totals.keys()) + list(formula_cnt.keys())))
    lines = []
    for d in all_dates:
        mins = totals[d]
        gap = target_min - mins
        extra = (" · 함수 %d건 별도" % formula_cnt[d]) if formula_cnt[d] else ""
        if gap > 0:
            lines.append("  %s: %d분 (%d분 부족)%s" % (d, mins, gap, extra))
        else:
            lines.append("  %s: %d분 (목표 %d분 달성)%s" % (d, mins, target_min, extra))
    return lines


def _safe_filename_stem(path):
    base = os.path.splitext(os.path.basename(path))[0]
    cleaned = re.sub(r'[\\/:*?"<>|\s]+', "_", base).strip("._")
    return cleaned or "file"


def _dedupe_notes(notes):
    out = []
    seen = set()
    for item in notes:
        tok = tsv_cell(item)
        if not tok or tok in seen:
            continue
        seen.add(tok)
        out.append(tok)
    return out


def _row_note_text(row_out):
    if len(row_out) > 10:
        return row_out[10]
    if len(row_out) == 10:
        return row_out[9]
    return ""


def consolidate_final_row(row_out):
    """3단계 최종 정리: 셀 정제, 기본 인프라(OO) 보장, 참고(11열) 태그 중복 제거."""
    cols = [tsv_cell(c) for c in row_out[:11]]
    if len(row_out) == 10 and cols[9]:
        # 구 10열 형식 입력 호환: 10열(상태)은 비우고 11열(참고)로 이동
        cols = cols[:9] + ["", cols[9]]
    while len(cols) < 11:
        cols.append("")
    if not any(cols):
        return cols
    if not cols[1]:
        cols[1] = "OO"
    if cols[10]:
        cols[10] = " / ".join(_dedupe_notes(cols[10].split(" / ")))
    return cols


def needs_review_row(row_out):
    """확인필요_목록.tsv 추출 대상 여부 (과거추정시간 오탐 방지를 위해 토큰 단위 비교)."""
    if not any(row_out):
        return False
    status = _row_note_text(row_out)
    if not status:
        return False
    tokens = [tok.strip() for tok in status.split(" / ") if tok.strip()]
    for tok in tokens:
        if tok in (
            NEED_CHECK, "추정", "첨부에 없음", "OO남음",
            "AI매칭없음", "AI잘못된후보(규칙폴백)", "시간 없음",
        ):
            return True
        if tok.startswith("AI오류(") or tok.startswith("중복 "):
            return True
    return False


def _write_generic_tsv(path, header, rows_iter, encoding="utf-8-sig"):
    parent = os.path.dirname(os.path.abspath(path))
    if parent:
        os.makedirs(parent, exist_ok=True)
    with open(path, "w", encoding=encoding, newline="") as f:
        f.write("\t".join(header) + "\n")
        for r in rows_iter:
            f.write("\t".join(tsv_cell(c) for c in r) + "\n")


def export_stage1_tsvs(work_dir, refs, history, pool, inc_order, incident_tsv_paths=None, encoding="utf-8-sig"):
    """1단계: 파싱된 기준표·(선택)과거업무량·병합 인시던트를 TSV 파일로 저장."""
    conv_dir = os.path.join(work_dir, "01_converted_tsv")
    os.makedirs(conv_dir, exist_ok=True)
    ref_tsv = os.path.join(conv_dir, "기준표.tsv")
    hist_tsv = ""
    merged_inc_tsv = os.path.join(conv_dir, "인시던트_병합.tsv")

    _write_generic_tsv(
        ref_tsv,
        ["구분", "세부내용", "작업내용", "처리시간"],
        ((r["gubun"], r["detail"], r["template"], r["time"]) for r in refs),
        encoding=encoding,
    )
    if history:
        hist_tsv = os.path.join(conv_dir, "과거업무량.tsv")
        _write_generic_tsv(
            hist_tsv,
            DEFAULT_OUTPUT_HEADER_9,
            (
                (
                    h["date"], h["infra"], h["gubun"], h["detail"], h["work"],
                    ("" if not h["minutes"] else str(h["minutes"])),
                    h["user"], h["dept"], h["no"],
                )
                for h in history
            ),
            encoding=encoding,
        )
    _write_generic_tsv(
        merged_inc_tsv,
        ["인시던트번호", "요청자", "부서", "상세 내용"],
        ((pool[k]["no"], pool[k]["user"], pool[k]["dept"], pool[k]["detail"]) for k in inc_order),
        encoding=encoding,
    )
    return {
        "dir": conv_dir,
        "ref": ref_tsv,
        "history": hist_tsv,
        "incidents": list(incident_tsv_paths or []),
        "incident_merged": merged_inc_tsv,
    }


def _count_status_metrics(rows):
    metrics = {
        "total": 0,
        "blank": 0,
        "confirmed": 0,
        "estimated": 0,
        "need_check": 0,
        "missing": 0,
        "duplicate": 0,
        "in_history": 0,
        "oo_left": 0,
        "no_time": 0,
        "review_rows": 0,
    }
    for r in rows:
        if not any(r):
            metrics["blank"] += 1
            continue
        metrics["total"] += 1
        status = _row_note_text(r)
        tokens = [tok.strip() for tok in status.split(" / ") if tok.strip()]
        is_need = (NEED_CHECK in tokens or r[2] == NEED_CHECK)
        is_est = ("추정" in tokens)
        if is_need:
            metrics["need_check"] += 1
        elif is_est:
            metrics["estimated"] += 1
        else:
            metrics["confirmed"] += 1
        if "첨부에 없음" in tokens:
            metrics["missing"] += 1
        if any(tok.startswith("중복 ") for tok in tokens):
            metrics["duplicate"] += 1
        if "과거에 있음" in tokens:
            metrics["in_history"] += 1
        if "OO남음" in tokens:
            metrics["oo_left"] += 1
        if "시간 없음" in tokens:
            metrics["no_time"] += 1
        if needs_review_row(r):
            metrics["review_rows"] += 1
    return metrics


def _fmt_elapsed(sec):
    sec = max(0.0, float(sec))
    if sec < 60.0:
        return "%.1fs" % sec
    mins, rem = divmod(sec, 60.0)
    if mins < 60.0:
        return "%dm %04.1fs" % (int(mins), rem)
    hrs, mins = divmod(mins, 60.0)
    return "%dh %02dm %04.1fs" % (int(hrs), int(mins), rem)


def write_stage3_outputs(
    work_dir,
    rows,
    start_row,
    target_min,
    run_mode,
    model,
    think,
    output_path,
    stage1_paths,
    ai_log_path,
    stage2_stats,
    interrupted=False,
    encoding="utf-8-sig",
    ref_cnt=0,
    hist_cnt=0,
    inc_cnt=0,
    filter_stats=None,
    started_at="",
    finished_at="",
    total_elapsed_sec=None,
):
    """3단계: 확인필요_목록.tsv 및 최종요약.txt 생성."""
    sum_dir = os.path.join(work_dir, "03_final_summary")
    os.makedirs(sum_dir, exist_ok=True)
    review_path = os.path.join(sum_dir, "확인필요_목록.tsv")
    summary_path = os.path.join(sum_dir, "최종요약.txt")

    review_rows = []
    for idx, r in enumerate(rows):
        if needs_review_row(r):
            review_rows.append([str(start_row + idx)] + r[:11])
    _write_generic_tsv(
        review_path,
        ["원본행"] + DEFAULT_OUTPUT_HEADER_11,
        review_rows,
        encoding=encoding,
    )

    m = _count_status_metrics(rows)
    daily = summarize_daily_minutes(rows, target_min)
    end_ts = finished_at or datetime.datetime.now().strftime("%Y-%m-%d %H:%M:%S")
    elapsed_suffix = (" (총 소요 %s)" % _fmt_elapsed(total_elapsed_sec)) if total_elapsed_sec is not None else ""
    hist_line = (
        "  - 과거업무량 : %d행 (%s)" % (hist_cnt, stage1_paths.get("history", ""))
        if hist_cnt > 0 or stage1_paths.get("history")
        else "  - 과거업무량 : (제외됨)"
    )
    lines = ["=== 업무량 정리 파이프라인 최종 요약 ==="]
    if started_at:
        lines.append("시작 시각 : %s" % started_at)
    lines.extend([
        "완료 시각 : %s%s" % (end_ts, elapsed_suffix),
        "실행 모드 : %s%s" % (run_mode, " (중단됨 - 완료분 저장)" if interrupted else ""),
        "모델/추론 : %s / think=%s" % (model, think),
        "",
        "[1/3] .xlsx -> .tsv 변환",
        "  - 기준표     : %d행 (%s)" % (ref_cnt, stage1_paths.get("ref", "")),
        hist_line,
    ])
    for p in stage1_paths.get("incidents", []):
        lines.append("  - 인시던트   : %s" % p)
    if filter_stats and filter_stats.get("filtered"):
        lines.append(
            "  - targets필터: 전체 %d건 -> 일치 %d건 유지, %d건 제외 (무관 행 폐기)"
            % (filter_stats.get("scanned", 0), filter_stats.get("kept", 0), filter_stats.get("dropped", 0))
        )
    lines.append("  - 병합결과   : %d건 (%s)" % (inc_cnt, stage1_paths.get("incident_merged", "")))
    lines.append("")
    lines.append("[2/3] 하이브리드/AI 프롬프트 호출")
    adv_calls = stage2_stats.get("adv_calls", 0)
    adv_suffix = (" / 어드바이저=%d" % adv_calls) if (adv_calls > 0 or "->" in str(think)) else ""
    if run_mode == "hybrid":
        ai_calls = (
            stage2_stats.get("ai_ok", 0)
            + stage2_stats.get("ai_no_match", 0)
            + stage2_stats.get("ai_invalid_candidate", 0)
            + stage2_stats.get("ai_error", 0)
        )
        lines.append(
            "  - 규칙확정(AI생략)=%d / AI호출=%d (정상=%d, 매칭없음=%d, 잘못된후보=%d, 오류=%d)%s / 첨부없음=%d / 소요=%.1fs"
            % (
                stage2_stats.get("hybrid_rule", 0),
                ai_calls,
                stage2_stats.get("ai_ok", 0),
                stage2_stats.get("ai_no_match", 0),
                stage2_stats.get("ai_invalid_candidate", 0),
                stage2_stats.get("ai_error", 0),
                adv_suffix,
                stage2_stats.get("missing", 0),
                stage2_stats.get("elapsed_sec", 0.0),
            )
        )
        lines.append("  - 호출 로그  : %s" % (ai_log_path or "(미저장)"))
    elif run_mode == "ai":
        lines.append(
            "  - 정상=%d / 매칭없음=%d / 잘못된후보(폴백)=%d / 오류(폴백)=%d%s / 첨부없음=%d / 소요=%.1fs"
            % (
                stage2_stats.get("ai_ok", 0),
                stage2_stats.get("ai_no_match", 0),
                stage2_stats.get("ai_invalid_candidate", 0),
                stage2_stats.get("ai_error", 0),
                adv_suffix,
                stage2_stats.get("missing", 0),
                stage2_stats.get("elapsed_sec", 0.0),
            )
        )
        lines.append("  - 호출 로그  : %s" % (ai_log_path or "(미저장)"))
    else:
        lines.append("  - rule-only 모드 (AI 미호출, 규칙 처리 %d건 / 첨부없음 %d건)" % (stage2_stats.get("rule_only", 0), stage2_stats.get("missing", 0)))

    blank_suffix = (" | 빈줄 %d건" % m["blank"]) if m.get("blank", 0) > 0 else ""
    lines.extend([
        "",
        "[3/3] 최종 정리 통계",
        "  - 전체 %d건 | 확정 %d건 | 추정 %d건 | 확인 필요 %d건%s" % (m["total"], m["confirmed"], m["estimated"], m["need_check"], blank_suffix),
        "  - 첨부에 없음 %d | 중복 %d | 과거에 있음 %d | OO남음 %d | 시간 없음 %d"
        % (m["missing"], m["duplicate"], m["in_history"], m["oo_left"], m["no_time"]),
        "  - 최종 결과 TSV : %s" % output_path,
        "  - 확인 필요 TSV : %s (%d건)" % (review_path, len(review_rows)),
        "  - 최종 요약 TXT : %s" % summary_path,
    ])
    if daily:
        lines.append("")
        lines.append("날짜별 처리시간 요약 (목표 %d분):" % target_min)
        lines.extend(daily)

    summary_text = "\n".join(lines) + "\n"
    with open(summary_path, "w", encoding="utf-8-sig") as f:
        f.write(summary_text)
    return summary_text, len(review_rows), review_path, summary_path


def load_system_prompt(path, prompt_mode=DEFAULT_PROMPT_MODE):
    if not path:
        return default_system_prompt_for(prompt_mode)
    with open(path, "r", encoding="utf-8-sig") as f:
        return f.read().strip()


def build_arg_parser():
    p = argparse.ArgumentParser(
        description="worklog-autofill 규칙 기반 3단계 파이프라인 (.xlsx->targets 필터링 .tsv 변환 -> 하이브리드/AI 호출 -> 정리/최종 결과)"
    )
    p.add_argument("--ref", default="", help="기준표.xlsx 또는 캐시 JSON 경로 (A 구분, B 세부내용, C 작업내용, D 처리시간; --ref-cache가 있으면 생략 가능)")
    p.add_argument("--ref-cache", default="", help="기준표 영구 캐시 JSON 경로 (최초 1회 로드 시 자동 저장 후 이후 재사용)")
    p.add_argument("--refresh-ref", action="store_true", help="저장된 기준표 캐시를 무시하고 --ref .xlsx를 다시 읽어 캐시 갱신")
    p.add_argument("--history", default="", help="(선택) 과거업무량.xlsx 경로 (생략 시 제외)")
    p.add_argument("--incident", required=True, nargs="+", help="인시던트목록.xlsx 경로 (3행부터 C/H/K열, 2개 이상 가능)")
    p.add_argument("--targets", default="", help="날짜 인시던트번호 목록 텍스트 파일 (날짜 한 줄은 빈 행 유지, 지정 시 C열 정확 일치 행만 유지)")
    p.add_argument("--settings", default="", help="worklog-autofill 설정 내보내기 JSON (업무량_설정.json)")
    p.add_argument("--system-prompt-file", default="", help="커스텀 시스템 프롬프트 텍스트 파일")
    p.add_argument(
        "--prompt-mode",
        choices=["id-only", "compact", "full"],
        default=DEFAULT_PROMPT_MODE,
        help="프롬프트 모드 (기본: id-only=ID+confidence만 AI 출력·문장은 파이썬 치환, compact=초단축+work출력, full=상세+reason)",
    )
    p.add_argument("--output", default="worklog_result.tsv", help="최종 결과 TSV 경로 (- 지정 시 표준출력)")
    p.add_argument("--work-dir", default="", help="단계별 산출물 저장 폴더 (01_converted_tsv / 02_ai_calls / 03_final_summary)")
    p.add_argument("--encoding", default="utf-8-sig", help="출력 인코딩 (기본: utf-8-sig, 엑셀 한글 호환)")
    p.add_argument("--no-status-col", action="store_true", help="10~11번째 상태·참고 열을 빼고 A~I 9열만 출력")
    p.add_argument("--start-row", type=int, default=2, help="TSV를 붙여넣을 엑셀 시작 행 번호 (수식 행 보정용, 기본: 2)")
    p.add_argument(
        "--mode",
        choices=["hybrid", "ai", "rule-only"],
        default=DEFAULT_MODE,
        help="실행 모드 (기본: hybrid=점수 확실 시 규칙 즉시 확정·애매한 건만 AI 호출, ai=전체 AI, rule-only=규칙만)",
    )
    p.add_argument("--dry-run", action="store_true", help="AI를 호출하지 않고 첫 건 프롬프트/요청 미리보기만 출력")
    p.add_argument("--laya-url", default="", help="Laya Go 서버 /v1/systemone URL (지정 시 Ollama 대신 Laya FP32 ONNX 병렬 호출)")
    p.add_argument("--laya-workers", type=int, default=DEFAULT_LAYA_WORKERS, help="Laya 병렬 HTTP 요청 워커 수 (기본: 4)")
    p.add_argument("--laya-sure-threshold", type=float, default=DEFAULT_LAYA_SURE_THRESHOLD, help="Laya sure 판정 top 확률 임계값 (기본: 0.60)")
    p.add_argument("--host", default=DEFAULT_HOST, help="Ollama 주소 (기본: 127.0.0.1:11434)")
    p.add_argument("--model", default=DEFAULT_MODEL, help="Ollama 모델명 (기본: muse-glimmer-1.5:local-6c-r)")
    p.add_argument("--think", choices=["low", "medium", "high", "xhigh", "default"], default=DEFAULT_THINK, help="추론 강도 (기본: low, default=think 필드 생략)")
    p.add_argument("--adv", action="store_true", help="어드바이저 모드: 1차 전체 low 실행 후 애매한 건(unsure/매칭없음/잘못된후보)만 설정 깊이(--adv-think 또는 --think, 기본 medium)로 재판단 (ai·hybrid 모두 지원)")
    p.add_argument("--adv-think", choices=["", "medium", "high", "xhigh", "default"], default="", help="--adv 재판단 추론 강도 (기본: --think가 medium/high/xhigh면 해당 값, 아니면 medium)")
    p.add_argument("--temperature", type=float, default=DEFAULT_SAMPLE_TEMP, help="샘플링 temperature (기본: 1.0, Muse Glimmer 1.5에서 0은 무한루프 위험)")
    p.add_argument("--sample-top-k", type=int, default=DEFAULT_SAMPLE_TOP_K, help="샘플링 top_k (기본: 64, 후보 개수 --top-k와 별개)")
    p.add_argument("--sample-top-p", type=float, default=DEFAULT_SAMPLE_TOP_P, help="샘플링 top_p (기본: 0.95)")
    p.add_argument("--threads", type=int, default=DEFAULT_THREADS, help="num_thread (기본: 6)")
    p.add_argument("--num-ctx", type=int, default=0, help="num_ctx (기본: 0=글 길이에 따라 2048/4096/8192 자동 조정, 고정 시 256 이상 지정)")
    p.add_argument("--timeout", type=int, default=DEFAULT_TIMEOUT, help="건당 Ollama 응답 대기 초 (기본: 3600, 60분)")
    p.add_argument("--top-k", type=int, default=DEFAULT_TOP_K, help="프롬프트에 포함할 기준표 후보 수 (기본: 6)")
    p.add_argument("--hist-m", type=int, default=DEFAULT_HIST_M, help="프롬프트에 포함할 유사 과거 예시 수 (기본: 5)")
    p.add_argument("--max-detail-chars", type=int, default=DEFAULT_MAX_DETAIL_CHARS, help="AI 프롬프트에 넣을 상세 내용 최대 글자 수 (기본: 1500, 0=제한없음)")
    p.add_argument("--max-items", type=int, default=0, help="처리 건수 상한 (테스트/대량 방지용, 기본: 0=제한없음)")
    p.add_argument("--default-date", default="", help="--targets 미지정 시 채울 기본 날짜 (예: 2026-12-28)")
    return p


def main(argv=None):
    args = build_arg_parser().parse_args(argv)
    if args.num_ctx != 0 and args.num_ctx < 256:
        sys.stderr.write("[ERROR] --num-ctx 값은 0(자동) 또는 256 이상의 정수여야 합니다: %s\n" % args.num_ctx)
        return 1
    if args.top_k < 1:
        sys.stderr.write("[ERROR] --top-k 값은 1 이상의 정수여야 합니다: %s\n" % args.top_k)
        return 1
    if args.max_detail_chars < 0:
        sys.stderr.write("[ERROR] --max-detail-chars 값은 0 이상의 정수여야 합니다: %s\n" % args.max_detail_chars)
        return 1
    if args.laya_workers < 1:
        sys.stderr.write("[ERROR] --laya-workers 값은 1 이상의 정수여야 합니다: %s\n" % args.laya_workers)
        return 1
    if args.laya_sure_threshold < 0.0 or args.laya_sure_threshold > 1.0:
        sys.stderr.write("[ERROR] --laya-sure-threshold 값은 0.0~1.0 범위여야 합니다: %s\n" % args.laya_sure_threshold)
        return 1
    work_dir = args.work_dir.strip() if args.work_dir else ""
    incident_tsv_paths = []
    conv_dir = os.path.join(work_dir, "01_converted_tsv") if work_dir else ""

    run_start_t = time.time()
    run_start_ts = datetime.datetime.now().strftime("%Y-%m-%d %H:%M:%S")
    sys.stderr.write("\n[1/3] .xlsx -> .tsv 변환 및 규칙 데이터 로드 중...\n")

    targets = None
    target_keys = None
    if args.targets:
        try:
            with open(args.targets, "r", encoding="utf-8-sig") as f:
                targets, warns = parse_targets_text(f.read())
        except OSError as exc:
            sys.stderr.write("[ERROR] 대상 파일 읽기 실패: %s\n" % exc)
            return 1
        for w in warns:
            sys.stderr.write("[WARN] %s\n" % w)
        if args.max_items and args.max_items > 0:
            targets = targets[:args.max_items]
        target_keys = set(inc_key(t["no"]) for t in targets if inc_key(t["no"]))
        inc_target_cnt = sum(1 for t in targets if t.get("no"))
        blank_cnt = len(targets) - inc_target_cnt
        blank_note = (" / 날짜 빈줄 %d건" % blank_cnt) if blank_cnt > 0 else ""
        sys.stderr.write(
            "[INFO] targets 필터 준비: 대상 %d건 (고유 번호 %d개%s) — C열 정확 일치 행만 유지하고 나머지 무관 행은 모두 제외합니다.\n"
            % (inc_target_cnt, len(target_keys), blank_note)
        )

    def _export_one_inc(idx, src_path, items, _sheet_name):
        if not conv_dir:
            return
        stem = _safe_filename_stem(src_path)
        dst = os.path.join(conv_dir, "인시던트_%02d_%s.tsv" % (idx, stem))
        _write_generic_tsv(
            dst,
            ["인시던트번호", "요청자", "부서", "상세 내용"],
            ((it["no"], it["user"], it["dept"], it["detail"]) for it in items),
            encoding=args.encoding,
        )
        incident_tsv_paths.append(dst)

    try:
        refs, ref_info = load_reference_with_cache(
            ref_path=args.ref,
            cache_path=args.ref_cache,
            force_refresh=args.refresh_ref,
        )
        if args.ref_cache or not args.ref:
            sys.stderr.write("[INFO] 기준표: %s\n" % ref_info)
        history = load_history_xlsx(args.history) if args.history else []
        pool, inc_order, inc_stats = merge_incidents_with_stats(
            args.incident, on_file=_export_one_inc, filter_keys=target_keys,
        )
        settings = load_settings(args.settings)
        system_prompt = load_system_prompt(args.system_prompt_file, prompt_mode=args.prompt_mode)
    except (OSError, WorklogXlsxError, ValueError) as exc:
        sys.stderr.write("[ERROR] %s\n" % exc)
        return 1

    total_scanned = 0
    total_kept = 0
    total_dropped = 0
    for st in inc_stats:
        total_scanned += st.get("scanned", st["count"])
        total_kept += st["count"]
        total_dropped += st.get("dropped", 0)
        sh_info = (", 시트: %s" % st["sheet"]) if st["sheet"] else ""
        if target_keys is not None:
            sys.stderr.write(
                "[INFO] 인시던트 필터링: %s (전체 %d건 -> 일치 %d건, 제외 %d건 / 신규 %d, 병합 %d, 최대 상세길이 %d자%s)\n"
                % (
                    os.path.basename(st["path"]),
                    st.get("scanned", st["count"]), st["count"], st.get("dropped", 0),
                    st["added"], st["merged"], st["max_detail_chars"], sh_info,
                )
            )
        else:
            sys.stderr.write(
                "[INFO] 인시던트 파일: %s (%d건 읽음, 신규 %d, 병합 %d, 최대 상세길이 %d자%s)\n"
                % (os.path.basename(st["path"]), st["count"], st["added"], st["merged"], st["max_detail_chars"], sh_info)
            )

    filter_stats = {
        "filtered": target_keys is not None,
        "scanned": total_scanned,
        "kept": total_kept,
        "dropped": total_dropped,
    }
    if target_keys is not None:
        sys.stderr.write(
            "[INFO] [1/3] 필터링 합계: 전체 %d건 -> 유지 %d건 (%d건 제외)\n"
            % (total_scanned, total_kept, total_dropped)
        )

    stage1_paths = {}
    if work_dir:
        try:
            stage1_paths = export_stage1_tsvs(
                work_dir, refs, history, pool, inc_order,
                incident_tsv_paths=incident_tsv_paths, encoding=args.encoding,
            )
            sys.stderr.write("[INFO] 변환 TSV 저장 폴더: %s\n" % stage1_paths["dir"])
        except OSError as exc:
            sys.stderr.write("[ERROR] 변환 TSV 저장 실패: %s\n" % exc)
            return 1

    if targets is None:
        targets = [{"date": args.default_date, "no": pool[k]["no"]} for k in inc_order]
        if args.max_items and args.max_items > 0:
            targets = targets[:args.max_items]

    inc_target_cnt = sum(1 for t in targets if t.get("no"))
    blank_cnt = len(targets) - inc_target_cnt
    blank_info = (" (+빈줄 %d건)" % blank_cnt) if blank_cnt > 0 else ""
    hist_summary = ("%d행" % len(history)) if args.history else "제외"
    sys.stderr.write(
        "[INFO] [1/3] 완료: 기준표 %d행 / 과거 업무량 %s / 병합 인시던트 %d건 / 처리 대상 %d건%s\n"
        % (len(refs), hist_summary, len(pool), inc_target_cnt, blank_info)
    )

    matcher = WorklogMatcher(refs, history, settings)
    run_mode = "dry-run" if args.dry_run else args.mode
    if not args.targets and run_mode in ("ai", "hybrid") and inc_target_cnt >= 100:
        sys.stderr.write(
            "[WARN] --targets 미지정으로 전체 %d건을 %s 처리합니다. "
            "대상만 추린 targets.txt 지정 또는 --mode rule-only 먼저 실행을 권장합니다.\n" % (inc_target_cnt, run_mode)
        )
    if args.dry_run:
        if args.laya_url:
            sys.stderr.write("\n[2/3] Laya FP32 ONNX 요청 미리보기 생성 중 (DRY-RUN, 서버 미호출)...\n")
        else:
            sys.stderr.write("\n[2/3] AI 프롬프트 미리보기 생성 중 (DRY-RUN, Ollama 미호출)...\n")
        dry_targets = [t for t in targets if t.get("no")][:1]
        _, previews = process_targets(
            targets=dry_targets,
            pool=pool,
            matcher=matcher,
            mode="dry-run",
            host=args.host,
            model=args.model,
            threads=args.threads,
            num_ctx=args.num_ctx,
            timeout=args.timeout,
            top_k=args.top_k,
            hist_m=args.hist_m,
            start_row=args.start_row,
            system_prompt=system_prompt,
            max_detail_chars=args.max_detail_chars,
            think=args.think,
            temperature=args.temperature,
            sample_top_k=args.sample_top_k,
            sample_top_p=args.sample_top_p,
            prompt_mode=args.prompt_mode,
            laya_url=args.laya_url,
            laya_workers=args.laya_workers,
            laya_sure_threshold=args.laya_sure_threshold,
        )
        if previews:
            no, sp, up = previews[0]
            preview_txt = "[대상 번호: %s]\n\n--- SYSTEM PROMPT ---\n%s\n\n--- USER PROMPT ---\n%s\n" % (no, sp, up)
        else:
            preview_txt = "(처리할 대상이 없습니다)\n"
        if work_dir:
            ai_dir = os.path.join(work_dir, "02_ai_calls")
            os.makedirs(ai_dir, exist_ok=True)
            sys_path = os.path.join(ai_dir, "system_prompt.txt")
            prev_path = os.path.join(ai_dir, "prompt_preview.txt")
            with open(sys_path, "w", encoding="utf-8") as f:
                f.write(system_prompt + "\n")
            with open(prev_path, "w", encoding="utf-8") as f:
                f.write(preview_txt)
            sys.stderr.write("[INFO] 프롬프트 미리보기 저장: %s\n" % prev_path)
        sys.stdout.write(preview_txt)
        sys.stderr.write("[3/3] DRY-RUN 완료 (실제 AI 호출 및 최종 TSV 생성은 생략됨)\n")
        return 0

    eff_model_label = LAYA_MODEL_LABEL if args.laya_url else args.model
    eff_adv_active = bool(args.adv and not args.laya_url and run_mode in ("ai", "hybrid"))
    eff_adv_think = resolve_adv_think(args.think, args.adv_think) if eff_adv_active else ""
    eff_think_label = ("low->%s(ADV)" % eff_adv_think) if eff_adv_active else ("n/a" if args.laya_url else args.think)
    eff_ctx_label = str(args.num_ctx) if args.num_ctx > 0 else "자동(2048~8192)"
    if run_mode == "hybrid":
        if args.laya_url:
            sys.stderr.write(
                "\n[2/3] 하이브리드 실행 중 (확실=규칙 즉시 확정 / 애매=%s 병렬 호출, workers=%d, sure>=%.2f, top_k=%d, detail=%d자, 인시던트 %d건%s)...\n"
                % (LAYA_MODEL_LABEL, args.laya_workers, args.laya_sure_threshold, args.top_k, args.max_detail_chars, inc_target_cnt, blank_info)
            )
        else:
            sys.stderr.write(
                "\n[2/3] 하이브리드 실행 중 (확실=규칙 즉시 확정 / 애매=%s AI 호출, think=%s, prompt=%s, top_k=%d, detail=%d자, ctx=%s, 인시던트 %d건%s)...\n"
                % (args.model, eff_think_label, args.prompt_mode, args.top_k, args.max_detail_chars, eff_ctx_label, inc_target_cnt, blank_info)
            )
    elif run_mode == "ai":
        if args.laya_url:
            sys.stderr.write(
                "\n[2/3] Laya FP32 ONNX 병렬 호출 중 (%s, workers=%d, sure>=%.2f, top_k=%d, detail=%d자, 인시던트 %d건%s)...\n"
                % (LAYA_MODEL_LABEL, args.laya_workers, args.laya_sure_threshold, args.top_k, args.max_detail_chars, inc_target_cnt, blank_info)
            )
        else:
            sys.stderr.write(
                "\n[2/3] AI 프롬프트 호출 중 (%s, think=%s, prompt=%s, top_k=%d, detail=%d자, ctx=%s, 인시던트 %d건%s)...\n"
                % (args.model, eff_think_label, args.prompt_mode, args.top_k, args.max_detail_chars, eff_ctx_label, inc_target_cnt, blank_info)
            )
    else:
        sys.stderr.write("\n[2/3] AI 호출 생략 (rule-only 규칙 기반 매칭 실행, 인시던트 %d건%s)...\n" % (inc_target_cnt, blank_info))

    include_status = not args.no_status_col
    header = DEFAULT_OUTPUT_HEADER_11 if include_status else DEFAULT_OUTPUT_HEADER_9
    col_count = 11 if include_status else 9
    if args.output != "-":
        out_parent = os.path.dirname(os.path.abspath(args.output))
        if out_parent:
            os.makedirs(out_parent, exist_ok=True)
    out_fp = sys.stdout if args.output == "-" else open(args.output, "w", encoding=args.encoding, newline="")

    ai_log_fp = None
    ai_log_path = ""
    if work_dir and run_mode in ("ai", "hybrid"):
        ai_dir = os.path.join(work_dir, "02_ai_calls")
        os.makedirs(ai_dir, exist_ok=True)
        with open(os.path.join(ai_dir, "system_prompt.txt"), "w", encoding="utf-8") as f:
            f.write(("(Laya FP32 ONNX /v1/systemone)\n" if args.laya_url else system_prompt + "\n"))
        ai_log_path = os.path.join(ai_dir, "ai_log.jsonl")
        ai_log_fp = open(ai_log_path, "w", encoding="utf-8")

    stage2_stats = {}
    rows_acc = []
    interrupted = False
    try:
        out_fp.write("\t".join(header) + "\n")
        out_fp.flush()

        def write_one(row_out):
            rows_acc.append(row_out)
            out_fp.write("\t".join(tsv_cell(c) for c in row_out[:col_count]) + "\n")
            out_fp.flush()

        show_progress = sys.stderr
        process_targets(
            targets=targets,
            pool=pool,
            matcher=matcher,
            mode=run_mode,
            host=args.host,
            model=args.model,
            threads=args.threads,
            num_ctx=args.num_ctx,
            timeout=args.timeout,
            top_k=args.top_k,
            hist_m=args.hist_m,
            start_row=args.start_row,
            system_prompt=system_prompt,
            max_detail_chars=args.max_detail_chars,
            on_row=write_one,
            progress_stream=show_progress,
            think=args.think,
            temperature=args.temperature,
            sample_top_k=args.sample_top_k,
            sample_top_p=args.sample_top_p,
            ai_log_fp=ai_log_fp,
            stats_out=stage2_stats,
            prompt_mode=args.prompt_mode,
            laya_url=args.laya_url,
            laya_workers=args.laya_workers,
            laya_sure_threshold=args.laya_sure_threshold,
            adv=args.adv,
            adv_think=args.adv_think,
        )
    except KeyboardInterrupt:
        interrupted = True
        sys.stderr.write("\n[WARN] 사용자 중단(Ctrl+C) 감지 — 지금까지 완료된 결과는 TSV에 저장되었습니다.\n")
    finally:
        if ai_log_fp is not None:
            ai_log_fp.close()
        if out_fp is not sys.stdout:
            out_fp.close()

    run_end_ts = datetime.datetime.now().strftime("%Y-%m-%d %H:%M:%S")
    total_elapsed = time.time() - run_start_t
    sys.stderr.write(
        "\n[3/3] 결과 정리 및 최종 결과 생성 완료 (완료 시각: %s, 총 소요 %s)\n"
        % (run_end_ts, _fmt_elapsed(total_elapsed))
    )
    if work_dir:
        summary_text, review_cnt, review_path, summary_path = write_stage3_outputs(
            work_dir=work_dir,
            rows=rows_acc,
            start_row=args.start_row,
            target_min=matcher.target_min,
            run_mode=run_mode,
            model=eff_model_label,
            think=eff_think_label,
            output_path=args.output,
            stage1_paths=stage1_paths,
            ai_log_path=ai_log_path,
            stage2_stats=stage2_stats,
            interrupted=interrupted,
            encoding=args.encoding,
            ref_cnt=len(refs),
            hist_cnt=len(history),
            inc_cnt=len(pool),
            filter_stats=filter_stats,
            started_at=run_start_ts,
            finished_at=run_end_ts,
            total_elapsed_sec=total_elapsed,
        )
        sys.stderr.write(summary_text)
    else:
        m = _count_status_metrics(rows_acc)
        sys.stderr.write(
            "[INFO] 최종 결과 TSV: %s (전체 %d건 | 확정 %d | 추정 %d | 확인 필요 %d | 첨부없음 %d | OO남음 %d)\n"
            % (args.output, m["total"], m["confirmed"], m["estimated"], m["need_check"], m["missing"], m["oo_left"])
        )
        sys.stderr.write(
            "[INFO] 실행 완료 시각: %s (시작 %s, 총 소요 %s)\n"
            % (run_end_ts, run_start_ts, _fmt_elapsed(total_elapsed))
        )
        if rows_acc:
            daily = summarize_daily_minutes(rows_acc, matcher.target_min)
            if daily:
                sys.stderr.write("[INFO] 날짜별 처리시간 요약 (목표 %d분):\n%s\n" % (matcher.target_min, "\n".join(daily)))
    return 130 if interrupted else 0


if __name__ == "__main__":
    sys.exit(main())
