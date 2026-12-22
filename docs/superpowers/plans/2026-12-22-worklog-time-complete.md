# Worklog Time, Completion, and Learning Implementation Plan (v0.3.0)

> **For agentic workers:** The user chose jev-plan-router. Route each task to a model through the Jev API and dispatch it through the Agent tool, one task at a time. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add the processing time with daily totals, manual rows, grey text completion, an infra list, and learning from tens of thousands of past rows.

**Architecture:** The Go server keeps the settings, the past records, and the search index. The page shows the grid and the grey completion. Excel calculates the time functions and the daily totals with one dynamic array formula.

**Tech Stack:** Go 1.26, go-ole v1.3.0, embedded plain JS and CSS, Excel 2021.

**Spec:** The decisions below. This plan starts after v0.2.0 (`2026-12-22-worklog-csv-grid.md`) is released.

## Decisions from the user (2026-12-22)

| Topic | Decision |
|---|---|
| Daily total below 450 minutes | Show it only. Do not change a time. |
| 처리시간 (column F) | An Excel function goes into the cell. The user writes a function such as `=XLOOKUP(F3,...)`, and each row gets its own row number. |
| Priority | The time beside the three reference columns (4th column) comes first. If it is empty, use the common function from the settings. |
| Reference of the function | The function refers to the reference sheet. The result file contains that sheet. |
| Company Excel | 2021 |
| Daily statistics | Same sheet, at the right of the table. Dynamic array formula. |
| Unit | Minutes, as a number. No Korean text such as `분` in a time cell. |
| Time in the grid | A time cell that the user can edit. |
| Work that is not an incident | The user adds a row directly below the selected row. |
| Number of a manual row | A text box. An empty box gives `-`. |
| Completion sources | (1) phrases that the user registers, (2) past records. Each one has its own on/off setting. |
| Completion cells | 작업내용, 인프라구분, 요청자, 부서 |
| Completion keys | `→` takes all of the grey text. `Ctrl+→` takes one word. |
| Completion from records | The rest of a sentence. If no sentence matches, one word. |
| Registered phrases | The phrase only. No short code. |
| Past records | One file. A new file replaces the old file. Tens of thousands of rows must work. |
| Speed | Tens of thousands of past rows must not make the tool slow (user, 2026-12-22). See Speed Limits. |
| Use of past records | Suggest 구분, 세부내용, and 처리시간. |
| Mixed incidents | One incident can contain more than one kind of work, such as a patch and an LDAP change. A weighted score selects the reference row. |
| Weights | The tool calculates the score. The user can also set a word and its weight in the settings, such as `LDAP 3`. |
| Choices | The highest score is selected. The best candidates stand first in the list with their points. Close scores are shown as `추정`. |
| Score rules | A rule such as "if the text contains `LDAP`, lower OS 패치 by 30 points". One or more strings, any or all of them, lower or raise, on or off. |
| Ignore words | Domains and similar strings that do not count for the score, as in the `gsearch` settings. |
| Settings page | The user approved `docs/설정_예시_v0.3.html` on 2026-12-22. Build this page. |
| Share | Export the settings to a file. Another person can import it. |
| 인프라구분 | A list from the settings plus free input. A selection also replaces the infra marker in the sentence. |

## Assumptions

Tell the user about these. Change them if the user objects.

- The target of 450 minutes is a setting with the default 450. In the result it is in one cell, so the user can change it there.
- Past time comes last: reference time, then common function, then past time. A past time is shown as `추정`.
- In a user function, a cell reference without a sheet name and without `$` before the row gets the current row number. A reference with a sheet name, or with `$` before the row, does not change.
- The grey text appears only when the caret is at the end of the cell. In the middle of a sentence `→` moves the caret, as before.
- The screen cannot calculate a function. The daily total on the screen adds only numbers and shows how many rows Excel will calculate.
- A user function cannot refer to another file.

## Global Constraints

- All constraints and R1 to R10 of `2026-12-22-worklog-csv-grid.md` stay valid.
- No external traffic, no new module, no change of `master`.
- Every visible word is Korean. The user never sees a raw panic, a path of the server, or incident content in an error.
- Do not use Excel functions that 2021 does not have: `LAMBDA`, `BYROW`, `VSTACK`, `HSTACK`, `TOCOL`, `TAKE`, `DROP`, `GROUPBY`.
- Write each test before the code and observe that it fails.
- Synthetic data only. Incident numbers look like `REQ1112222`.

## Speed Limits

Measure with 50,000 synthetic past rows on this PC. A test fails when a limit is exceeded. The test limits are three times these values, because other programs also use the PC.

| Action | Limit |
|---|---|
| Start until the window opens | 1 s. Read the past records and build the index after the window opens. |
| Index ready after the start | 3 s. Until then the page works and shows `과거 기록 준비 중`. |
| Suggestions for 50 incidents | 1 s |
| One grey completion | 5 ms in the server |
| One key in the grid with 200 rows | 16 ms |
| Draft save, settings save | 100 ms. They never write the past records. |
| Export | No additional time because of past records. |
| Memory | 300 MB |

Requests that come before the index is ready wait for it only when they need it. The page builds the suggestions again when the index is ready, and it keeps the edits of the user.

## Review Focus

1. A date with rows that have no time or an error: the total ignores them, and the statistics show how many there are.
2. A function with a wrong syntax: the export still finishes. The cell is empty and yellow, and a warning names the function.
3. Korean IME composition with grey text: no key is taken, and no text is lost.
4. 50,000 past rows: start, search, and draft save stay fast.
5. A line of the target list is removed while a manual row stands below it: the manual row stays.

## File Structure

| File | Change |
|---|---|
| `timefn.go` (new) | Move a user function to a row, check it, read a time value |
| `history.go` (new) | Store `worklog-history.json`, completion index |
| `settings.go` (new) | Settings type, limits, routes |
| `excel.go`, `excel_write.go` | Read the 4th reference column, reference sheet snapshot, and time and people of past rows. Write F, the reference sheet, and the statistics |
| `match.go` | Search through an index instead of all rows |
| `store.go`, `server.go` | Settings, time in rows, completion route |
| `web/complete.js` (new), `web/grid.js`, `web/app.js`, `web/index.html`, `web/style.css` | Time, manual rows, daily strip, settings panel, grey text |

---

### Task 7: Settings and time functions

**Files:** Create `settings.go`, `settings_test.go`, `timefn.go`, `timefn_test.go`. Modify `store.go`, `server.go`.

**Interfaces — Produces:**
- `type Settings struct { Target int; TimeFormula string; Infra, Phrases []string; Weights []Weight; UsePhrases, UseHistory bool }` with JSON names `target, timeFormula, infra, phrases, weights, usePhrases, useHistory`. Defaults: 450, empty, empty, empty, true, true. Old data files without settings get the defaults.
- `type Weight struct { Word string; Value float64 }` with JSON names `word, value`. The value is 0 to 10. 1 is neutral, and 0 ignores the word.
- `func ShiftFormula(formula string, row int) string`
- `func CheckFormula(formula string) error`
- `func ParseMinutes(s string) (int, bool)`
- `GET /api/settings` gives the settings. `POST /api/settings` checks, saves, and gives them back.

- [ ] **Step 1: Failing tests.**
  - `TestShiftFormula` for row 7:

| Input | Output |
|---|---|
| `=XLOOKUP(D3,기준표!B:B,기준표!D:D)` | `=XLOOKUP(D7,기준표!B:B,기준표!D:D)` |
| `=INDEX(기준표!D2:D90,MATCH(D3,기준표!B2:B90,0))` | only `D3` becomes `D7` |
| `=VLOOKUP(D3,'기준 표'!$B$2:$D$90,3,0)` | only `D3` becomes `D7` |
| `=IF(D3="F3",$F$1,F$2)` | only the first `D3` becomes `D7` |
| `=LOG10(F3)` | `=LOG10(F7)` |

  - `TestCheckFormula`: an empty value is correct. These values are errors: no `=` at the start, unequal brackets or quotes, more than 1,000 characters, `[` outside a string, and `WEBSERVICE`, `HYPERLINK`, `RTD`, `CALL`, `REGISTER`, `IMAGE`, `FILTERXML`, or a DDE reference (`|`).
  - `TestParseMinutes`: `30`, ` 30 `, `30분`, `30.0` give 30. `1시간`, `-5`, empty, and `1441` give false.
  - `TestSettings`: defaults, save and load, duplicates and empty lines removed, at most 200 infra values and 1,000 phrases, target 1 to 1440, and token check.
- [ ] **Step 2: Implement.** Scan the formula by character. Skip strings and quoted sheet names. The second half of a range that has a sheet name belongs to that sheet.
- [ ] **Step 3: Commit** `feat: 설정과 시간 함수 처리`

### Task 8: Past records for tens of thousands of rows

**Files:** Create `history.go`, `history_test.go`. Modify `store.go`, `excel.go`, `match.go`, `server.go`, and their tests.

**Interfaces — Produces:**
- `HistRow` gets `Infra string`, `Minutes int`, `User string`, `Dept string`. Learned results also keep `Minutes` when the time was a number.
- `worklog-history.json` keeps the past rows apart from `worklog-data.json`. Existing `hist` data moves to the new file at the first start. `Store.Update` no longer writes past rows.
- `func (m *Matcher) Minutes(gubun, detail string) (int, bool)`: the most frequent past time for this pair. With equal counts, the newest one.
- `type Candidate struct { Row, Points int }` with JSON names `row, points`. `func (m *Matcher) Rank(detail string) []Candidate` gives at most 5 reference rows, best first, with 0 to 100 points.
- `NewMatcher` also takes the weights. `Suggestion.Row` is the first candidate. Rows of `/api/rows` get `candidates`.
- `func NewCompleter(s Settings, hist []HistRow, learned []Learned) *Completer`
- `func (c *Completer) Complete(field, text string) string`: only the text to add. `field` is `work`, `infra`, `user`, or `dept`.
- `POST /api/complete {field, text}` gives `{rest}`.

- [ ] **Step 1: Failing tests.**
  - Migration keeps every row. A broken history file moves aside, and the start continues.
  - `Complete` for `work`: `OS 패` gives `치 진행` from a registered phrase. A phrase comes before a record. The most frequent sentence comes first, then the newest. If the whole text matches nothing, the last word is completed. A space at the end, an empty text, and an exact match give an empty result. Each off switch removes its source. The comparison ignores letter case, and the typed text does not change.
  - `Complete` never returns a host name, an IP address, or an incident number from a past sentence. The rest stops before such a value.
  - `Rank` scores the complete detail text, not only one sentence. The table contains: a text with a patch and an LDAP change where each kind wins in its own case, an equal mix that gives `Unsure`, a greeting that gives no points, and the same word many times that does not win by its count alone.
  - A weight `LDAP 3` moves an equal mix to the LDAP row. A weight 0 removes the effect of the word. Words match without letter case, also with a Korean ending (`LDAP를`).
  - `infra` uses the settings list, then past values. `user` and `dept` use past values.
  - The indexed search finds the same similar past rows as the full search for 500 random synthetic rows.
  - Benchmarks with 50,000 past rows: the values of Speed Limits. Also measure rows that are almost equal, because they make the longest index lists.
- [ ] **Step 2: Implement.** The points of a reference row come from these parts:
  - words of 구분, 세부내용, and the template that occur in the detail text. A rare word counts more than a common one, and a repeated word counts only a little more.
  - the most similar past rows and learned rows, which vote for their pair.
  - the user weight, which multiplies the part of its word.

   Set `Unsure` when the best points are low, or when the second candidate is close. Remove equal rows (same normalized work, 구분, 세부내용) and keep the count and the newest position. Use an index from letter pairs to row numbers, and score only the rows with the most common pairs. Use a sorted list and binary search for completion. Build both once for each change of data, not for each request.
- [ ] **Step 3: Excel test** (`-tags excel`): read a synthetic file with 30,000 rows and record the time. The page heartbeat must not stop the server during this read.
- [ ] **Step 4: Commit** `feat: 과거 기록 수만 줄 학습과 자동완성 색인`

### Task 9: Time, reference sheet, and statistics in Excel

**Files:** Modify `excel.go`, `excel_write.go`, `server.go`, and their tests.

**Interfaces — Produces:**
- `RefRow.Time string`: the 4th column. A number stays a number. A cell with a function keeps its function text.
- `RefSheet{Name string; Top, Left int; Cells [][]string}` in the store: the values of the reference sheet, at most 5,000 rows and 30 columns.
- `OutRow.Time string` and `OutRow.Manual bool`.
- `/api/rows` rows get `time` and `timeFrom` (`ref`, `common`, `past`, or empty). `/api/slots` also gives `time` and `timeFrom`. `/api/generate` rows get `time` and `manual`.

- [ ] **Step 1: Failing pure tests.** Priority reference, common, past. A manual row with an empty number gives `-` without yellow. A manual row does not enter the list of used numbers. Learn from a manual row only when a reference row is chosen.
- [ ] **Step 2: Failing Excel tests.**
  - A number is a number cell with a format without text. A function is written with `Formula2` and has its own row number.
  - The result has the reference sheet with the same name and the same cell positions, values only. If the name exists already, the export stops with a clear message.
  - Statistics start in column K, or two columns after the last used column if K is in use. Titles: `날짜`, `건수`, `합계(분)`, `부족(분)`, `시간 없음`. The target is in its own labelled cell. One formula fills all rows.
  - Values with two dates, one text date, and one `#N/A` time. After a row is added below the table, the statistics include it without a change of the formula.
  - A day below the target is red through conditional formatting.
  - A wrong function gives an empty yellow cell and a warning. The other rows are correct.
- [ ] **Step 3: Implement.** This formula was tested in Excel 2021 on 2026-12-22. Add the last column (rows of the date without a number) in the same way. Replace the addresses with the real ones, and let the range reach 2,000 rows below the title.

```text
=LET(d,A3:A2000,t,F3:F2000,ok,ISNUMBER(d),u,SORT(UNIQUE(FILTER(d,ok))),
 m,IF(ISNUMBER(t),t,0),s,MMULT(--(u=TRANSPOSE(IF(ok,d,0))),m),c,COUNTIFS(d,u),
 CHOOSE({1,2,3,4},u,c,s,IF(s<N1,N1-s,0)))
```

- [ ] **Step 4: Commit** `feat: 처리시간 함수와 날짜별 시간 통계`

### Task 10: Grid: time, manual rows, settings, grey text

**Files:** Create `web/complete.js`. Modify the other files in `web/` and the file list of `TestWebFilesSafe`.

- [ ] **Step 1: Time.** Add an editable 처리시간 cell. A function is shown as `함수` with its text on focus. A past time has the `추정` colour. Above the grid, show one chip for each date: `12-18 380분 · 70분 부족`, and `함수 3건은 엑셀에서 계산` when functions exist.
- [ ] **Step 2: Manual rows.** `[아래에 행 추가]` and `Alt+Enter` add a row below the active row with the same date. All cells can be edited, and the number is a text box. `[삭제]` exists only for manual rows. A manual row keeps its place after the row above it. If that row disappears, it goes after the nearest earlier row. The draft keeps manual rows.
- [ ] **Step 3: Settings page (Task 10a, before the grid).** Follow the approved example, with the two switches and the live score test. In addition: Target minutes, common function with the note `F3처럼 적으면 각 행 번호로 바뀝니다`, infra list (one for each line), phrases (one for each line), weights (one for each line, `LDAP 3`), and two switches. In the 세부내용 list, show the candidates first with their points (`LDAP 변경 · 62점`), then all rows in the order of the reference table.
   - `POST /api/settings/test {settings, text}` gives the ranked candidates with `base`, `points`, and `why`. It does not save anything.
   - The item of a rule is a real pair from the reference table, or a complete 구분. A rule for an unknown item stays and is marked `기준표에 없는 항목`.
   - Export gives `업무량_설정.json` with `kind: "worklog-settings"`, `version: 1`, and only the selected parts. It never contains past records, names of requesters, incident text, or file paths.
   - Import checks the complete file before it changes anything. The size limit is 1 MB. It shows the parts and the counts, then the user selects merge or replace. Merge keeps the values of the user.
   - A common function from an imported file passes `CheckFormula`, is shown to the user, and needs a selected check box.
   - Before an import, the server keeps the old settings as `worklog-settings-backup.json`. `[가져오기 전으로 되돌리기]` restores them.
   - A change is saved at once. The candidates and points of the open rows are calculated again. A row that the user edited keeps its selection and sentence.
   - Settings have a revision, so that a second window gets a message and does not overwrite them.
- [ ] **Step 4: Infra.** The cell offers the list and free input. A change also replaces the infra marker of the sentence, but only if the user did not edit that marker.
- [ ] **Step 5: Grey text.** Show it in the layer behind the input, only at the end of the text and without a selection. Ask the server 80 ms after the last key, and ignore late replies. `→` takes all, `Ctrl+→` takes one word, `Esc` hides it. Do nothing during IME composition. Tab, Enter, ↑, and ↓ keep their meaning.
- [ ] **Step 6: Verify in the browser** with 200 rows and 50,000 synthetic past rows.
  - Test each line of Review Focus and Speed Limits, each key, and both switches.
  - Test reload and resume, a width of 1280 px, and the console.
- [ ] **Step 7: Commit** `feat: 시간·수동 행·설정·회색 자동완성 화면`

### Task 11: Documents, build, and release

- [ ] **Step 1:** Update 사용법.md, README.md, ARCHITECTURE.md, CHANGELOG.md, and the version 0.3.0. State that the past records with names of requesters and departments are stored in the tool folder, and how to delete them.
- [ ] **Step 2:** Run all tests, build with `build.ps1`, and do the complete flow with the real exe. Use two CSV files, a manual row, and a function. Compare the calculated values in Excel.
- [ ] **Step 3:** Commit, then push `worklog-autofill` and `worklog-autofill-dist` without force. Compare the remote hashes.

## Known risks

- The real reference table, the real CSV, DRM files, and the company Excel were not available for a test.
- If DRM blocks the values of the reference file, the reference sheet in the result is also not possible.

## Undo

Use the v0.2.0 exe from `worklog-autofill-dist`. It ignores the new fields. Delete `worklog-history.json` to remove the past records.
