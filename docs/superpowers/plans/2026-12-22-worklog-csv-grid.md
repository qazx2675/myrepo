# Worklog v0.2: CSV Input and One-Line Grid Implementation Plan

> **For agentic workers:** Execute this plan with the `jev-plan-router` skill, task by task. Steps use checkbox (`- [ ]`) syntax.

**Goal:** Build the worklog Excel file from incident CSV files and a "date number" list. A one-line grid makes 40 to 50 rows fast to edit.

**Architecture:** The browser sends the raw bytes of each CSV file to the local Go server. The server keeps one merged pool of incidents in memory and joins it with the target list. The browser owns the edited rows, saves them as a draft, and sends the final sentences to the existing Excel writer.

**Tech Stack:** Go 1.26, go-ole v1.3.0, plain HTML/CSS/JavaScript (no framework, no new dependency).

**Spec:** The decisions below and the clickable example `docs/수정_예시_v0.2.html`. The example defines the behaviour of the grid. Do not copy its fake data.

## Decisions from the user (2026-12-22)

| Subject | Decision |
|---|---|
| Input | CSV files replace the extension paste. The paste function is removed. |
| Files | CSV only. Two or more files. Duplicate numbers between files are merged without a question. |
| CSV layout | Read by column position only. C = incident number, H = `name/department`, K = detail text. Ignore header names. Data starts at row 3. |
| Target list | A text box holds `date number`, one per line. Its order and its duplicates define the output rows. |
| Markers | `OO`, `OOO`, `O.O`, `O.O.O` and the same shapes with `○` and `ㅇ`. A single `O` is normal text. |
| Editing | The whole sentence is always an editable one-line input. The user can also delete a marker. |
| Bulk editing | Keyboard movement as in Excel, and a filter for rows that need a check. |
| Infra | The marker before `인프라` and the 인프라구분 column stay `OO` by default. Both are editable. |
| Autofill | Fill a marker from column K only when the value is certain. Show it in a different colour. |
| Detail text | Show the full column K text of the active row in a fixed side panel. |
| Number not in CSV | Keep the row in its position and show `확인 필요`. Fill it when a later CSV contains the number. |
| Same number twice | Each row is edited separately. |
| Markers left | Tell the user the count, permit the export, and make the cells yellow. |
| Execution | The user approved execution with `jev-plan-router` on 2026-12-22. |
| Draft | Save edits automatically, continue after a restart, and delete the draft after a successful export. |

## Assumptions

1. For a duplicate number, the file attached later wins. An empty value never replaces a filled value.
2. Column H splits at the first `/`. The rest is the department, including more `/` characters.
3. Tab does not stop at the infra marker. A click edits it. An infra marker does not make a row "needs check".
4. A new 구분/세부내용 replaces the sentence. If the user edited the old sentence, `[되돌리기]` restores it.
5. A row does not leave the filtered view while the user edits it.

## Global Constraints

- The tool runs on an air-gapped Windows PC. No external request, CDN, or new Go module.
- Keep the loopback server, token, Host and Origin checks, and the Content-Security-Policy as they are.
- Put external text into the page only through `textContent` or `value`.
- Never change the source Excel or CSV files.
- All text that the user sees is Korean.
- Error messages do not contain folder paths or incident contents.
- The incident number format is `REQ1112222` (REQ and 7 digits, no hyphen). It is never a host name or a value for a marker.
- Test data is synthetic. Do not commit `worklog-data*`, `worklog-draft*`, or output files.
- Column order of the output file does not change. 처리시간 stays empty.

## Review Focus

1. A quoted column K with line breaks and commas must stay one record (Task 1).
2. An empty row 1 or 2 must still count, so that data starts at the true row 3 (Task 1).
3. A Korean CP949 file and a file encrypted by company DRM must give correct text or a clear message, never broken letters (Task 1).
4. A CSV attached after the user edited rows must not remove those edits (Task 5).
5. Korean IME composition must not move the cursor on Enter or Tab (Task 5).
6. A restart must not change rows to `CSV에 없음` (Task 4).

## Known failures of the SOP tool and cross-checker

These failures occurred in the two earlier local-web tools. They must not occur here. "Keep" means that the current code already prevents the failure and a test must protect it.

| # | Earlier failure | Source | Here |
|---|---|---|---|
| R1 | The server stopped by itself while the window was in the background or minimized. | SOP `bc977f64`, cross-checker `36e3e0fa` | Keep the 10-minute limit, the web lock, and the grace time after sleep. **Add** `--disable-background-timer-throttling` and `--disable-renderer-backgrounding`. |
| R2 | The server stopped during a long Excel job. | SOP `bc977f64` | Keep the `busy` check in `shouldExit`. |
| R3 | A panic gave only "통신 오류". | SOP `bc977f64` | **Add** a recover step that returns a JSON error with status 500 and clears `busy`. A panic in a worker goroutine must not stop the process. |
| R4 | The first start could not connect to 127.0.0.1 behind the company proxy. | cross-checker `652b0a1c`, `1bc549ce` | **Add** `--no-proxy-server`. Also search Edge and Chrome under `%ProgramFiles%`, `%ProgramFiles(x86)%` and `%LocalAppData%`. |
| R5 | The page opened before the server listened, or the exit of the browser process stopped the server. | cross-checker `afe90d61` | Keep `net.Listen` before the window. Do not connect the server life to the browser process. |
| R6 | The page stayed disconnected after one failed request. | cross-checker `36e3e0fa` | Keep the repeated heartbeat. **Add** a retry for a failed draft save, and tell the user until it succeeds. |
| R7 | An old process or old page stayed in use after an update. | cross-checker `36e3e0fa` | Keep the random port, the token, and `no-store`. Show the version in the page. |
| R8 | Two windows can write the same file. | new risk of the draft file | **Add** a revision to the draft. A save with an old revision gives 409 and does not overwrite. |
| R9 | Old input stayed when the data changed. | cross-checker `36e3e0fa` | Rows use number plus occurrence as their key. Late replies are ignored by sequence number. |
| R10 | The output file was open in Excel, or Excel waited behind a dialog. | SOP user guide | Keep the unique file name and the message after 60 seconds. |

## File Structure

| File | Change |
|---|---|
| `csvlist.go`, `csvlist_test.go` | New. Decode, parse, and merge CSV files. |
| `targets.go`, `targets_test.go` | New. Parse the target list. |
| `draft.go`, `draft_test.go` | New. Read, write, and delete `worklog-draft.json`. |
| `template.go`, `match.go` and tests | Dotted markers, version values, matching on long text. |
| `server.go`, `excel.go`, `excel_write.go` and tests | New routes, row type, editable infra value. |
| `web/index.html`, `web/app.js`, `web/style.css` | New input section and grid. |
| `web/grid.js` | New. Grid rows, highlight layer, keyboard, side panel. |
| `summary.go`, `summary_test.go`, `testdata/summary_v1.txt` | Delete. Move `needCheck` to `excel.go` and `Incident` out. |

---

### Task 1: Read and merge CSV files

**Files:** Create `csvlist.go`, `csvlist_test.go`.

**Interfaces — Produces:**
- `type CSVItem struct { No, User, Dept, Detail string }` with JSON names `no`, `user`, `dept`, `detail`
- `func decodeText(b []byte) (string, error)`
- `func parseCSV(text string) [][]string`
- `func ReadIncidentCSV(b []byte) (items []CSVItem, skipped int, err error)`
- `func splitUserDept(h string) (user, dept string)`
- `type Pool struct` with `Add(name string, items []CSVItem) (added, merged int)`, `Get(no string) (CSVItem, bool)`, `Files() []PoolFile`, `Clear()`

- [ ] **Step 1: Write failing tests**
  - `TestDecodeText`: UTF-8, UTF-8 with BOM, UTF-16LE with BOM, and CP949 bytes of `홍길동/인프라팀` all give the same text. Bytes with NUL and no BOM give an error.
  - `TestParseCSVKeepsRows`: `"\r\n제목,x\r\n..."` keeps the empty first row. A quoted field with `,`, `""`, and a line break stays one field.
  - `TestReadIncidentCSV`: rows 1 and 2 are ignored even when row 2 looks like data. Row 3 gives C, H, and K. Rows without a number increase `skipped`. `="REQ1112222"` gives `REQ1112222`. A file with no row that has a number gives an error.
  - `TestSplitUserDept`: `홍길동/인프라팀/서버파트` → `홍길동`, `인프라팀/서버파트`. `홍길동` → `홍길동`, empty. The full-width `／` works too.
  - `TestPoolMerge`: the later file wins, an empty later value does not replace, and number comparison ignores case and outer spaces (`incKey`).
- [ ] **Step 2: Run** `go test -run 'Decode|ParseCSV|Incident|Split.*Dept|Pool' ./...` — expected: FAIL, undefined names.
- [ ] **Step 3: Implement.** Decode order: BOM, valid UTF-8, then code page 949 through `MultiByteToWideChar` in `kernel32.dll` with `MB_ERR_INVALID_CHARS`. Write a small quote-aware parser, because `encoding/csv` drops empty lines and would move row 3. Use a tab as the separator when row 3 has tabs and no commas. Protect `Pool` with a mutex.
- [ ] **Step 4: Run** the same command — expected: PASS.
- [ ] **Step 5: Commit** `feat: 인시던트 목록 CSV 읽기와 합치기`

The error for unreadable bytes is: `CSV 내용을 읽을 수 없습니다. 보안(DRM)이 걸린 파일이면 해제한 뒤 다시 첨부하세요`.

### Task 2: Parse the target list

**Files:** Create `targets.go`, `targets_test.go`.

**Interfaces — Produces:**
- `type Target struct { Date, No string }`
- `func ParseTargets(text string, now time.Time) (items []Target, warnings []string)`

- [ ] **Step 1: Write failing tests** in `TestParseTargets`: tab or spaces between values, either order of date and number, order and duplicates unchanged, empty lines ignored. `2026-12-18`, `2026.12.18`, `2026/12/18`, `20261218`, and `12/18` (current year) give `2026-12-18`. A time after the date is ignored. A line with only a number keeps the row with an empty date and adds a warning with the line number. An impossible date such as `2026-02-30` does the same. A line without a number adds a warning and no row.
- [ ] **Step 2: Run** `go test -run ParseTargets ./...` — expected: FAIL.
- [ ] **Step 3: Implement** `ParseTargets`. The number is the first token that is not a date or a time.
- [ ] **Step 4: Run** again — expected: PASS.
- [ ] **Step 5: Commit** `feat: 날짜와 인시던트번호 목록 읽기`

### Task 3: Dotted markers and values from long text

**Files:** Modify `template.go`, `match.go`, and their tests.

**Interfaces — Produces:**
- `KindVersion SlotKind = "version"` for a marker that contains a dot
- `func ExtractDetail(detail string, slots []Slot) []string`
- `type Matcher struct`, `func NewMatcher(refs []RefRow, hist []HistRow, learned []Learned) *Matcher`, `func (m *Matcher) Suggest(detail string) (Suggestion, string)`. The string is the normalized segment that won.

- [ ] **Step 1: Write failing tests**
  - `TestSplitTemplate`: add `O.O`, `O.O.O`, `OO.OO`, `○.○`, and `vO.O` as one marker each. `OO.` keeps its dot outside the marker. `O`, `OS`, and `I/O` give no marker.
  - `TestNeedsYellow`: a sentence with `O.O` is yellow.
  - `TestExtractDetail`: one host gives the target. Two different hosts give an empty target, unless `등` or `외` follows the marker. One version `8.10` fills `O.O`. Two versions, or `8.8 → 8.10`, give an empty value. An IP address is not a version. The infra value is always empty.
  - `TestMatcherLongText`: a greeting, a request line, and a closing line select the same reference row as the request line alone.
  - Keep all existing `Suggest` tests green for a single line.
- [ ] **Step 2: Run** `go test -run 'Template|Yellow|Extract|Match|Suggest' ./...` — expected: FAIL for the new cases only.
- [ ] **Step 3: Implement.** Split the detail text at line breaks and sentence ends. Score at most 40 segments and use the best one. Calculate the character pairs of the reference, history, and learned rows once in `NewMatcher`. Extract values from the full text on one line, because the host and the request can be on different lines.
- [ ] **Step 4: Run** again — expected: PASS. Add `BenchmarkMatcher` with 50 details, 100 reference rows, and 5,000 history rows. Target: below 2 seconds in total.
- [ ] **Step 5: Commit** `feat: O.O 자리와 상세 내용 기준 제안`

### Task 4: Server routes, draft, and export

**Files:** Create `draft.go`, `draft_test.go`. Modify `server.go`, `main.go`, `excel.go`, `excel_write.go`, `.gitignore`, and tests. Delete the `summary` files.

**Interfaces — Consumes:** Tasks 1 to 3. **Produces:**

| Route | Request | Reply |
|---|---|---|
| `POST /api/csv?name=…` | raw bytes, maximum 20 MB | `{files, total, merged, skipped}` |
| `POST /api/csv/clear` | `{}` | `{files, total}` |
| `POST /api/rows` | `{text}` | `{rows, warnings, missing}` |
| `POST /api/slots` | `{detail, template}` | `{parts, slots, values, text}` |
| `GET /api/draft` | none | `{text, items, rows, rev}`, or `null` |
| `POST /api/draft` | `{text, rows, rev}` | `{rev}`, or 409 |
| `POST /api/draft/clear` | `{}` | `{}` |
| `POST /api/generate` | `{rows}` | as now |

- A row from `/api/rows` is `{date, no, user, dept, detail, found, ref, suggestion, parts, slots, values, text, dupPast, dupList}`.
- A row for `/api/generate` is `{date, no, infra, user, dept, detail, gubun, ref, text, unsure}`.
- `OutRow` gets the field `Infra string`. An empty value becomes `OO`.

- [ ] **Step 1: Write failing tests**
  - `TestServerCSV`: two uploads merge. A 21 MB body gives 413. A bad file gives 400 and does not change the pool. The other routes keep their 2 MB limit, except `/api/draft` and `/api/generate`, which permit 20 MB.
  - `TestServerRows`: order and duplicates are kept. A missing number gives `found:false`. After a second upload, the same request gives `found:true`.
  - `TestServerGenerate`: the exact `text` of the user reaches the writer, also after a deleted marker. `infra` reaches the writer. Line breaks become spaces. A reference row that no longer exists gives 400.
  - `TestServerLearnedIsNormalized`: the data file does not contain the host name or the original detail sentence.
  - `TestServerDraftRestart`: save a draft, make a new server on the same folder, and call `GET /api/draft`. `/api/rows` with the same text then gives `found:true`.
  - `TestServerPanic`: a panic in a fake Excel function and in a row worker gives 500 with a JSON `error`. The next request works, and `busy` is false.
  - `TestDraftRevision`: two servers on one folder. The save with the old revision gives 409, and the file keeps the newer content.
  - `TestLaunchArgs`: the arguments contain `--no-proxy-server`, `--disable-background-timer-throttling`, `--disable-renderer-backgrounding`, and the separate profile folder.
  - `TestDraft`: save, reopen, clear, and a broken file. A failed export keeps the draft. A successful export deletes it.
- [ ] **Step 2: Run** `go test ./...` — expected: FAIL.
- [ ] **Step 3: Implement.** Move the atomic write code of `Store.Update` to `func writeFileAtomic(path string, b []byte) error` and use it for both files. Put `worklog-draft.json` next to `worklog-data.json`. The draft contains only the incidents of the target list, not the full CSV pool. On save, the server puts these incidents into `items` (`[]CSVItem`). On `GET /api/draft`, it adds `items` to an empty pool under the name `이어서 수정`. Treat `rows` as raw JSON on the server. Learn only the normalized winning segment (maximum 300 characters). `store.go` promises not to store incident text. Remove `/api/parse`, `pasteHint`, and the `summary` files.
- [ ] **Step 4: Run** `go vet ./... && go test ./...`, then `go test -tags excel ./...` on a PC with Excel — expected: PASS. Check that `인프라구분` contains the edited value and that `O.O` cells are yellow.
- [ ] **Step 5: Commit** `feat: CSV 기반 행 만들기, 자동 저장, 수정한 문장 그대로 출력`

### Task 5: Input section and one-line grid

**Files:** Modify `web/index.html`, `web/app.js`, `web/style.css`. Create `web/grid.js`.

**Interfaces — Consumes:** the routes of Task 4.

- [ ] **Step 1: Input section.** Add a multi-file input (`accept=".csv"`) with drag and drop, the file list with counts, the merged count, and `[첨부 비우기]`. Add the target text box. Build the rows 400 ms after the last change of the text box or files. Remove the paste card.
- [ ] **Step 2: Grid.** One line for each row: number, 날짜, 번호, 인프라, 구분, 세부내용, 작업내용, 요청자, 부서, 표시. The 표시 column shows `추정` with `[맞음]`, `CSV에 없음`, `같은 번호 N`, `과거에 있음`, and `[되돌리기]`. Draw the marker colours in a layer behind the input, as in the example. Keep the font, padding, and horizontal scroll of both layers equal.
- [ ] **Step 3: Keyboard.** Use the behaviour of the example:

| Key | Action |
|---|---|
| Tab / Shift+Tab in 작업내용 | Select the next or previous marker, also in other rows. When no marker is left, the browser default applies. |
| Enter / Shift+Enter, ↓ / ↑ | Go to the same column in the next or previous row. In 작업내용, select the first marker. |
| Enter, ↓, ↑ in a list | Enter goes to the next row. The arrows change the list value. |
| Any key during IME composition | No movement. |

- [ ] **Step 4: Keep edits.** Identify a row by number and occurrence. After a new CSV or a list change, keep each field that the user edited and fill only the other fields. Removing a line removes its row.
- [ ] **Step 5: Side panel, filter, and count.** The panel follows the active row and shows the full column K text. A row needs a check in these cases:
  - The number is not in the CSV files, or the row has no reference row.
  - A field is empty, or the date is not valid.
  - A non-infra marker is left, or the row is `추정`.

   Apply the filter when the box changes, not on each key.
- [ ] **Step 6: Draft.** Save 500 ms after an edit and when the page becomes hidden. At start, load the draft and show `이어서 수정합니다` with `[새로 시작]`. `[새로 시작]` asks for confirmation. When a save fails, show an error and try again every 5 seconds. For 409, stop saving and show `다른 창에서 수정 중입니다. 이 창을 닫고 그 창에서 이어서 하세요`. Show the version in the page.
- [ ] **Step 7: Verify in the browser** with synthetic CSV files, 50 rows, and 200 rows. Check each line of Review Focus and R1 to R10, a sentence longer than the input, a width of 1280 px, and that the console has no error. Run `go test -run WebFiles ./...`.
- [ ] **Step 8: Commit** `feat: 한 줄 표에서 작업내용 대량 수정`

### Task 6: Documents, build, and release

**Files:** Modify `사용법.md`, `README.md`, `ARCHITECTURE.md`, `CHANGELOG.md`, `docs/계획서_한글.md` (link only), version in `main.go`.

- [ ] **Step 1:** Rewrite 사용법 for the CSV flow. State that the draft file contains names, departments, and detail text, where it is, and when it is deleted. State that the tool no longer needs the extension.
- [ ] **Step 2:** Set the version to 0.2.0 and run `build.ps1`. Start the new exe with `-no-window -port 18080 -data <temporary folder>` and run the full flow: two CSV files, 47 targets with duplicates, edit, restart, continue, and export. Open the output through Excel and compare the row order with the target list.
- [ ] **Step 3:** Commit and push `worklog-autofill`, then update `worklog-autofill-dist` (exe, 사용법, README). Do a fetch and a fast-forward check. Do not force-push. Do not change `master` or `incident-scroll-viewer`.

## Known risks

| Risk | Handling |
|---|---|
| The real CSV was not available. | Columns are constants in one place (`csvlist.go`). The upload shows the first incident as a sample so that a wrong column is visible at once. |
| Company DRM can encrypt a downloaded CSV. | The tool shows the clear message of Task 1. Reading such a file is not in this version. |
| Column K contains a request, not the completed work. | More rows can be `추정` than before. The user confirms them and the tool learns the choice. |

## Undo

The previous version stays in `worklog-autofill-dist` commit `0fab36d3` (v0.1.1). An old `worklog-data.json` works in both versions.
