# Worklog Autofill Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans rules for each task. The jev-plan-router skill selects the model for each task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make a Windows tool that changes incident summaries into new rows of the team worklog Excel file.

**Architecture:** The Chrome extension "인시던트 이어보기" reads incidents, extracts the work text, and copies a text block. The user pastes this block into a local Go tool. The tool suggests a reference row, fills the `OO` slots, lets the user correct each row, and writes a new Excel file through Excel COM.

**Tech Stack:** Go 1.26+ (`github.com/go-ole/go-ole` only), embedded HTML/JS/CSS without a framework, Chrome Extension Manifest V3, Node 24 `node:test`, Python 3.12 mock server.

**Spec:** `docs/흐름도_예시.html` (approved mockup) and the "Decisions" section below.

## Decisions

1. The tool processes incidents only. Free-text entry is out of scope.
2. The user types `date incident-number` lines in the extension. The extension searches by number only. The date goes to the Excel output without change of meaning.
3. The extension looks for the work text in the detail page first. If it finds none, it shows `확인 필요`. A checkbox on that incident makes the extension look in the comments.
4. The reference workbook has columns A `구분`, B `세부내용`, C `작업내용`. Column C contains `OO` where a value changes.
5. After the user selects a `구분`, only the `세부내용` values of that `구분` are available.
6. The output workbook contains the header and the new rows only. It keeps the header and format of the past worklog.
7. `처리시간` stays empty. `인프라구분` is always `OO`. An infra slot in a sentence always stays `OO`.
8. A cell that contains `OO` or `확인 필요` has a yellow fill. A missing value for a full cell is `확인 필요`.
9. The tool reads the past worklog once and again on request. It stores confirmed choices on the PC and uses them for later suggestions.
10. A duplicate incident number causes a warning. It does not block the output.

## Global Constraints

- The tool and the extension make no request to an external host. The tool listens on `127.0.0.1` only.
- The tool opens user workbooks read-only and never saves them. It never overwrites an output file.
- All workbook access uses Excel COM, because DRM can encrypt the files. Macros stay disabled (`AutomationSecurity = 3`) and links are not updated.
- The tool stores no incident body and no comment. It stores the one-line work text, the selected row, and the incident numbers.
- All user-visible text is Korean. All examples and tests use synthetic data.
- Do not add `vendor/`. Commit the built `worklog-autofill.exe`.
- The extension keeps its current permissions. It adds none.
- A list that contains numbers only, and the current `이름⇥부서⇥인시던트` output, continue to work as in v1.3.0.
- Do not change `C:\통합\incident-scroll-viewer` (v1.2.0 copy). Work in the worktree `C:\통합\wt-incident`, which starts at `origin/incident-scroll-viewer` (v1.3.0).

## Contract: summary text v1

The extension writes this text. The tool reads it. Line order is fixed. A value never contains a line break. The extension joins several lines with ` / `.

```
[업무량요약 v1]
날짜: 2026-12-18
인시던트: REQ-1001
제목: web01 재설치 요청
요청자: 홍길동
부서: 개발1팀
작업내용: web01 등 12대 Rocky 8.10 재설치 완료
출처: 상세
---
날짜: 확인 필요
인시던트: REQ-1002
제목:
요청자:
부서:
작업내용: 확인 필요
출처: 없음
```

`출처` is one of `상세`, `코멘트`, `없음`. The tool shows `제목` as help for the user. The tool does not use it to fill a cell. An empty `요청자` or `부서` becomes `확인 필요` in the tool.

## Review Focus

1. **A date matches the wrong incident.** The input `2026-12-18 REQ-1002` must select REQ-1002, although REQ-1001 contains `2026-12-18`. (Task 1, Task 2)
2. **A request looks like completed work.** `web01 재설치 부탁드립니다` must give `확인 필요`, not a work text. (Task 1)
3. **Two different counts exist in one text.** `12대 중 3대 재설치 완료` must leave the count slot as `OO`. (Task 3)
4. **A cell value starts with `=`, `+`, `-` or `@`.** Excel must store it as text, not as a formula. (Task 5)
5. **`OO` is part of a word.** `BOOT 설정 OO대` has one slot, not two. (Task 3)

## File Structure

Extension, in `C:\통합\wt-incident\incident-scroll-viewer\`:

| File | Responsibility |
|---|---|
| `extension/worklog.js` (new) | Pure functions: line parse, work text search, summary format |
| `extension/content.js` | Field learning, item UI, copy button |
| `extension/manifest.json` | Version 1.4.0, loads `worklog.js` before `content.js` |
| `test/worklog.test.js` (new) | Node tests |

Tool, in `C:\통합\업무량자동완성\` (package `main`):

| File | Responsibility |
|---|---|
| `summary.go` | Parse summary text v1 |
| `template.go` | Find `OO` slots, infer slot kinds, fill sentences |
| `match.go` | Rank reference rows |
| `store.go` | Load and save `worklog-data.json` |
| `excel.go` | Excel COM: read tables, write the result |
| `server.go`, `main.go`, `dialog.go` | Local server, start and stop, native file dialog |
| `web/index.html`, `web/app.js`, `web/style.css` | Screen |
| `testdata/summary_v1.txt` | Contract sample, equal to the block above |

---

### Task 1: Extension pure functions (agy)

**Files:** Create `extension/worklog.js`, `test/worklog.test.js`.

**Interfaces — Produces:** global `ISVWorklog`, also `module.exports` when `module` exists.
- `parseLine(line: string, today: Date) -> {date: string, cells: string[]} | null`. `date` is `YYYY-MM-DD` or `''`.
- `findWork(text: string) -> string`. Empty string when no completed work exists.
- `formatSummary(items: {date,no,title,user,dept,work,src}[]) -> string`. Produces contract v1.

- [ ] **Step 1: Write the failing tests** in `test/worklog.test.js` with these cases:

```js
const t = new Date(2026, 11, 22);
// parseLine: input -> [date, cells]
'2026-12-18 REQ-1001'            -> ['2026-12-18', ['REQ-1001']]
'2026-12-18\tREQ-1001'           -> ['2026-12-18', ['REQ-1001']]
'2026.12.5 REQ-1001'             -> ['2026-12-05', ['REQ-1001']]
'2026. 12. 5. REQ-1001'          -> ['2026-12-05', ['REQ-1001']]
'2026-12-18 (금)\tREQ-1001'      -> ['2026-12-18', ['REQ-1001']]
'12/18 REQ-1001'                 -> ['2026-12-18', ['REQ-1001']]
'12월 18일 REQ-1001'             -> ['2026-12-18', ['REQ-1001']]
'2026년 12월 18일 REQ-1001'      -> ['2026-12-18', ['REQ-1001']]
'2026-02-31 REQ-1001'            -> ['', ['REQ-1001']]      // invalid date is removed from the search
'REQ-1001'                       -> ['', ['REQ-1001']]
'REQ-1001\t2026-12-18'           -> ['', ['REQ-1001', '2026-12-18']] // old behavior
'web 서버 점검 요청'              -> ['', ['web 서버 점검 요청']]      // title search still works
'날짜\t인시던트번호', '', '   '    -> null
// findWork: input -> output
'작업내용: web01 등 12대 재설치'               -> 'web01 등 12대 재설치'
'조치 : 메모리 교체'                          -> '메모리 교체'
'작업내용\nweb01 재설치 완료'                 -> 'web01 재설치 완료'
'안녕하세요\nweb01 등 12대 재설치 완료했습니다' -> 'web01 등 12대 재설치 완료했습니다'
'web01 재설치 부탁드립니다'                    -> ''
'재설치 완료 예정입니다'                       -> ''
'작업내용:'                                   -> ''
'a01 디스크 교체 완료\na02 재기동 완료'         -> 'a01 디스크 교체 완료 / a02 재기동 완료'
```

Also assert that `formatSummary` for the two contract items equals the contract block exactly. Also assert that a value with `\n` becomes one line with ` / `, and that a value `---` cannot create a new block.

- [ ] **Step 2:** Run `node --test test/worklog.test.js`. Expected: FAIL, module not found.
- [ ] **Step 3: Implement.** `findWork` looks for a labeled line first. A label is `작업|조치|처리|수행` + optional `내용|결과|사항` + `:`. If the label is alone, use the next nonblank line. If there is no labeled line, use lines that contain an action word and a completion word. Reject lines with `요청|부탁|예정|문의|가능|바랍니다|?`, except a labeled line. Keep a maximum of three lines. Limit the result to 300 characters.
- [ ] **Step 4:** Run the same command. Expected: PASS.
- [ ] **Step 5:** Commit `feat(incident): 업무량 요약 순수 함수 추가`.

### Task 2: Extension screen and learning (agy)

**Files:** Modify `extension/content.js`, `extension/manifest.json`, `test/mock/list.html`, `test/mock/server.py`, `README.md`, `TEAM_GUIDE.md`. Rebuild `incident-scroll-viewer-extension.zip`.

**Interfaces — Consumes:** `ISVWorklog` from Task 1. **Produces:** button `.isv-wcopy`, preview `.isv-wout`, checkbox `.isv-wchk`, status text `.isv-wtxt`.

- [ ] **Step 1: Update the filter.** `parseFilter` uses `ISVWorklog.parseLine`. Each filter row holds `{date, cells}`. `applyFilter` searches `cells` only. The label shows the date and the number.
- [ ] **Step 2: Add two optional learning steps** after `dept`: `work` (작업내용 칸) and `cmt` (코멘트 영역). Both have `[건너뛰기]`. Save them as `cfg.fields.work` and `cfg.fields.cmt`. Old settings without these keys must work. Rename the button `사용자·부서 학습` to `항목 학습`.
- [ ] **Step 3: Extract.** For each item, the detail text excludes the comment area. The comment area is the learned area, or else elements whose class or id matches `/cmt|comment|reply|댓글|코멘트/i`. Block elements, `<br>`, and table rows become line breaks. Order: learned `work` value, then `findWork(detail text)`. A learned value with one line is used as it is, but not an empty expression such as `-` or `없음`. A learned value with two or more lines goes through `findWork`, because the user can select the whole body.
- [ ] **Step 4: Show the result** at the top of each item in the filtered list: `작업내용: …` with the source. If the detail page has no work text, show yellow `확인 필요` and the checkbox `코멘트에서 작업내용 확인`. When the user sets the checkbox, run `findWork(comment text)`. Keep the checkbox state through a refresh and a new filter run.
- [ ] **Step 5: Add `[업무량용 복사]`** and a read-only preview to the filter box. Include each input line once and in input order. Skip duplicates. An incident that was not found has the typed number, empty fields, `작업내용: 확인 필요`, and `출처: 없음`.
- [ ] **Step 6: Extend the mock** so that REQ-1001 has its work text in the body, REQ-1002 has it only in a comment, and REQ-1003 has none. Put the date `2026-12-18` in the body of REQ-1001.
- [ ] **Step 7: Check in the browser** with `python test/mock/server.py` and `list.html?harness=1`. Input: `2026-12-18 REQ-1002`, `2026-12-19 REQ-1001`, `2026-12-20 REQ-1003`. Expected: the order is 1002, 1001, 1003. REQ-1002 changes from `확인 필요` to source `코멘트` after the checkbox. REQ-1003 stays `확인 필요`. The preview equals contract v1. A numbers-only list and the old three-column output give the v1.3.0 result. The console has no errors.
- [ ] **Step 8:** Set version 1.4.0, update both documents, rebuild the zip, commit `feat(incident): v1.4.0 날짜+번호 입력, 업무량용 요약 복사`.

### Task 3: Summary parser and sentence slots

**Files:** Create `go.mod`, `summary.go`, `template.go`, `summary_test.go`, `template_test.go`, `testdata/summary_v1.txt`.

**Interfaces — Produces:**
```go
type Incident struct{ Date, No, Title, User, Dept, Work, Src string } // JSON: date,no,title,user,dept,work,src; missing or "확인 필요" -> ""
func ParseSummary(text string) (items []Incident, warnings []string, err error)
type SlotKind string // "target","count","infra","paren","other"
type Slot struct{ Kind SlotKind; Marker string } // JSON: kind,marker
func SplitTemplate(tpl string) (parts []string, slots []Slot) // len(parts)==len(slots)+1
func Render(parts []string, slots []Slot, values []string) string // "" or infra -> Marker
func ExtractValues(work string, slots []Slot) []string
```

- [ ] **Step 1: Write the failing tests.**
  - `ParseSummary` reads `testdata/summary_v1.txt` into two incidents. It accepts CRLF and text before the first header. Text without the header line `[업무량요약 v1]` returns an error with the Korean text `업무량요약 v1 형식이 아닙니다`. A block without an incident number gives a warning and no item. An invalid date becomes `""`.
  - `SplitTemplate("OO 등 OO대 OO인프라 OS재설치 (OO)")` gives kinds `target,count,infra,paren`. `"BOOT 설정 OO대"` gives one `count` slot. `"OO대상 점검"` does not give `count`. `ㅇㅇ` and `○○` are also markers.
  - `ExtractValues` with those four slots:

| Work text | target | count | infra | paren |
|---|---|---|---|---|
| `web01 등 12대 Rocky 8.10 재설치 완료` | web01 | 12 | | Rocky 8.10 |
| `web01, web02 재설치 완료` | web01 | 2 | | |
| `web01 등 재설치 완료` | web01 | | | |
| `12대 중 3대 재설치 완료` | | | | |
| `rocky8 재설치 완료` | | | | rocky8 |
| `10.0.0.5 점검 완료` | 10.0.0.5 | 1 | | |
| `db03 교체 완료 (메모리)` | db03 | 1 | | 메모리 |

  - `Render` with row 1 gives `web01 등 12대 OO인프라 OS재설치 (Rocky 8.10)`.
- [ ] **Step 2:** Run `go test ./...`. Expected: FAIL, undefined functions.
- [ ] **Step 3: Implement.** A marker is two or more of `O`, `○`, `ㅇ` without a Latin letter or digit next to it. An OS name with a version is a `paren` value and is never a `target`. An incident number is never a `target`.
- [ ] **Step 4:** Run `go test ./...`. Expected: PASS.
- [ ] **Step 5:** Commit `feat: 요약 해석과 OO 자리 채우기`.

### Task 4: Suggestion and learning store

**Files:** Create `match.go`, `store.go`, `match_test.go`, `store_test.go`.

**Interfaces — Consumes:** Task 3. **Produces:**
```go
type RefRow struct{ Gubun, Detail, Template string }          // JSON: gubun,detail,template
type HistRow struct{ Gubun, Detail, Work, No string }          // JSON: gubun,detail,work,no
type Learned struct{ Work, Gubun, Detail, Template string }    // JSON: work,gubun,detail,template
type Suggestion struct{ Row int; Score float64; Unsure bool }  // JSON: row,score,unsure; Row -1 = none
func Suggest(work string, refs []RefRow, hist []HistRow, learned []Learned) Suggestion
type Data struct{ RefPath, HistPath string; Refs []RefRow; Hist []HistRow; Learned []Learned; Known []string }
type Store struct{ /* path, mutex, data */ }
func OpenStore(path string) (*Store, error)
func (s *Store) Snapshot() Data
func (s *Store) Update(fn func(*Data)) error // atomic: temp file + rename
```

- [ ] **Step 1: Write the failing tests.** Reference rows: (인시던트관리, 하드웨어 교체), (인시던트관리, 장애 점검), (서비스 요청관리, OS 재설치), (서비스 요청관리, 계정 생성), each with an `OO` template.
  - `web01 등 12대 Rocky 8.10 재설치 완료` selects OS 재설치.
  - Empty text and `감사합니다` return `Row -1`.
  - `디스크 불량 조치` selects 하드웨어 교체 after `Learned` contains `디스크 불량 조치 완료` for that row.
  - Two equal scores set `Unsure`.
  - A learned row that is not in the reference table is ignored.
  - `Store` keeps data after a reopen. A damaged JSON file is renamed to `*.broken-<timestamp>`, and the store starts empty. `Learned` keeps the newest 2,000 entries, and one work text has one entry.
- [ ] **Step 2:** Run `go test ./...`. Expected: FAIL.
- [ ] **Step 3: Implement.** Normalize: lower case, remove spaces, digits, markers, and host names. Compare character bigrams. The reference score is the largest of three shares: `Detail` words, `Detail` bigrams, and `Template` bigrams found in the text. The history and learned scores use the Dice coefficient. Weights: reference 0.9, history 1.0, learned 1.1. A score below 0.25 gives no suggestion. A lead below 0.05 or a score below 0.6 sets `Unsure`. History frequency decides between equal scores.
- [ ] **Step 4:** Run `go test ./...`. Expected: PASS.
- [ ] **Step 5:** Commit `feat: 기준표 행 제안과 학습 저장`.

### Task 5: Excel input and output

**Files:** Create `excel.go`, `excel_test.go` (build tag `excel`). Take `withExcel`, `getDisp`, `callDisp`, `getVal` from `origin/sop:excel_com.go`.

**Interfaces — Consumes:** `RefRow`, `HistRow`. **Produces:**
```go
type OutRow struct{ Date, Gubun, Detail, Work, User, Dept, No string; Unsure bool } // JSON: date,gubun,detail,work,user,dept,no,unsure
func ReadReference(path string) ([]RefRow, error)
func ReadHistory(path string) ([]HistRow, error)
func WriteResult(histPath, outDir string, rows []OutRow, now time.Time) (string, error)
```

- [ ] **Step 1: Write the failing tests.** The tests make synthetic workbooks through COM in `t.TempDir()`.
  - `ReadReference` skips the header row, fills merged or blank A cells from the cell above, skips rows with a blank B and C, and removes equal rows.
  - `ReadHistory` reads by column position, not by header name (changed in v0.1.1). In the first 20 rows of each sheet, a row with at least 7 of the 9 cells filled is the title row. Columns A–I are read as date, infrastructure type, category, detail, work content, processing time, requester, department, and incident number, in this order. Sheets whose column A has no dates are skipped.
  - `ReadHistory` reads 5,000 rows in less than 10 seconds.
  - `WriteResult` makes `업무량_YYYYMMDD_HHMMSS.xlsx`. If the name exists, it adds `_2`. The header text, column widths, and first data row format equal the past workbook. The file contains the new rows only and one sheet. `처리시간` is empty. `인프라구분` is `OO`. The date is a real Excel date. Cells with `OO` or `확인 필요` have fill color `#FFF1A8`. If `Unsure` is true, `구분`, `세부내용` and `작업내용` also have this color. Other cells do not get this color.
  - A work text `=1+1` has `HasFormula = false` and the value `=1+1`.
  - If `histPath` is empty, the output uses a plain header with the nine column names.
  - The SHA-256 of each input file is the same before and after. No new `EXCEL.EXE` process stays after the tests.
- [ ] **Step 2:** Run `go test -tags excel ./...`. Expected: FAIL.
- [ ] **Step 3: Implement.** Open with `ReadOnly=true`, `UpdateLinks=0`. Read blocks with `Value2`, not cell by cell. For the output, copy the sheet to a new workbook, turn the filter off, remove the old data rows, then write the new rows. Never call `Save` on a source workbook. Do not touch an Excel process that the user started.
- [ ] **Step 4:** Run `go test -tags excel ./...`. Expected: PASS.
- [ ] **Step 5:** Commit `feat: 엑셀 읽기와 새 행 파일 생성`.

### Task 6: Local server and screen

**Files:** Create `main.go`, `server.go`, `dialog.go`, `server_test.go`, `web/index.html`, `web/app.js`, `web/style.css`.

**Interfaces — Consumes:** Tasks 3 to 5. **Produces:** `func NewServer(st *Store, xl ExcelAPI, token, host, outDir string) http.Handler`, where `ExcelAPI` has the three functions of Task 5, and these endpoints:

| Endpoint | Result |
|---|---|
| `GET /api/state` | reference rows, file paths, row counts |
| `POST /api/pick {kind}` | opens the native file dialog, then reads the file. `kind` is `ref` or `hist` |
| `POST /api/reload {kind}` | reads the stored path again |
| `POST /api/parse {text}` | incidents, warnings, and for each: suggestion, slots, values, `duplicate` |
| `POST /api/slots {work, template}` | slots and values after a row change |
| `POST /api/generate {rows}` | writes the file, stores learned rows and incident numbers, returns the path |
| `POST /api/open` | opens the last output file only |
| `POST /api/heartbeat`, `POST /api/closing` | stop control as in the SOP tool |

- [ ] **Step 1: Write the failing tests** with a fake `ExcelAPI`: a missing or wrong `X-Token` gives 403. A wrong `Host` or `Origin` gives 403. A body above 2 MB gives 413. A GET on a POST endpoint gives 405. Each response has `Content-Security-Policy: default-src 'self'`, `X-Content-Type-Options: nosniff`, and `Cache-Control: no-store`. `/api/generate` stores a learned entry only for a row that has a work text and a selected reference row. `/api/generate` with no rows gives 400. An error from Excel gives a Korean message and stores nothing. A number that occurs in `Known`, in history, or twice in the pasted text sets `duplicate`.
- [ ] **Step 2:** Run `go test ./...`. Expected: FAIL.
- [ ] **Step 3: Implement the server.** Make a random 32-byte token at each start. Put it in the URL fragment. The page sends it in `X-Token`. The data file is `worklog-data.json` next to the exe. The output folder is the exe folder.
- [ ] **Step 4: Implement the screen** from section 5 of the mockup, in three steps: `1 파일` (reference and past worklog), `2 붙여넣기`, `3 확인 후 엑셀 만들기`. Each row has date, `구분`, `세부내용`, one input per slot without the infra slot, 요청자, 부서, and a live sentence preview. If several templates have the same `구분` and `세부내용`, the list shows the template too. Mark `Unsure` rows with `추정` and a `[맞음]` button. The mark goes away when the user presses the button or selects a row. `/api/generate` does not learn from a row that is still `Unsure`. Put all external text in the page with `textContent`, never `innerHTML`. A yellow field never blocks the output. A message shows the number of `확인 필요` rows before the output.
- [ ] **Step 5:** Run `go test ./...`. Expected: PASS.
- [ ] **Step 6:** Commit `feat: 로컬 화면과 API`.

### Task 7: Full check and package

**Files:** Create `build.ps1`, `README.md`, `ARCHITECTURE.md`, `CHANGELOG.md`, `사용법.md`, `.gitignore`. Build `worklog-autofill.exe`.

- [ ] **Step 1: Make the build.** `build.ps1` runs `go vet`, `go test`, and `go build -trimpath -ldflags "-s -w -H windowsgui"`.
- [ ] **Step 2: Do the full flow** with synthetic files: extension mock, copy, paste, correct one row, make the file. Open the result through COM and compare each cell with the expected value.
- [ ] **Step 3: Check learning.** Paste the same text again. The corrected row is now the suggestion, and the duplicate warning shows.
- [ ] **Step 4: Check the network.** While the tool runs, it has only `127.0.0.1` sockets.
- [ ] **Step 5: Review security** of `server.go`, `excel.go`, and the extension changes. Correct each confirmed defect and add a test for it.
- [ ] **Step 6: Write the documents.** Include the steps to undo: delete the exe and `worklog-data.json`, and load the v1.3.0 extension again.
- [ ] **Step 7:** Commit `docs: 사용법과 배포 파일`.

## Not verified by this plan

The real incident site, the company DRM agent, and the real reference workbook are not available here. The user must check these three items on the company PC.
