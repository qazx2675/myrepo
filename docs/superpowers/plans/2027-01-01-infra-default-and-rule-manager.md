# Worklog v0.31.0: Default Infrastructure Value and One Rule Manager

> **For agentic workers:** Execute this plan with the `jev-plan-router` skill, step by step, in order. The steps change the same files. Do not run two steps at the same time.

**Goal:** Fill the infrastructure cell also when the program cannot judge it, and show that the value needs a check. Put the teaching function and the saved rules in one card. Remove the shared time function from the settings.

**Tech stack:** Go, plain HTML/CSS/JavaScript. No new dependency.

## Decisions from the user (2027-01-01)

| Subject | Decision |
|---|---|
| Difficult judgement | Fill `On-Prem`. This applies to host names without a rule (`was013`), texts without a host, and rows with mixed kinds. |
| Clear judgement | No change: `Cloud`, `Private Cloud`, `On-Prem` by rule. |
| Mark | A small `확인 필요` in the infrastructure cell of the unsure rows only. A click on the mark, or a new value, removes it. The mark does not go into the Excel file and does not block it. |
| Count | `인프라 확인 필요 N건` next to the `엑셀 만들기` button. |
| Spelling | `On-Prem` on the screen and in the Excel file. The program reads `On-Premises` and `온프레미스` as the same value. Original past files do not change. |
| New settings | `온프레미스 표기` and `판단이 어려울 때 넣을 값` in the infrastructure card. The default of both is `On-Prem`. |
| Settings cards 1, 2, 3 | One card. Left: teach. Right: saved rules with the filters 전체, 가르친 글, 점수 규칙, 가중치, 제외 단어. A narrow window shows them one above the other. |
| Processing time | Keep only `날짜별 목표 시간`. Remove the shared function field, and do not apply a stored shared function. A function typed in the time cell of the table still works. Remove only its explanations. |
| Dialog `새 항목 적용` | The height follows the content. The list scrolls only when it is long. |

## Rules for all steps

1. `infraFor` keeps its results (`""`, a value, or `OO`). `fill.go` depends on them. The default value goes into a separate function.
2. The stored settings hold the fixed value `On-Prem`. The program changes it to the configured spelling only when it shows or writes the value. A spelling change then needs no data conversion.
3. An empty or missing new setting becomes `On-Prem`. An old settings file must load.
4. `TimeFormula` stays in the stored data, but nothing applies it and nothing exports it. An import reads an old `formula` key and ignores it, also when the formula is not valid.
5. The server still accepts `timeFrom: "common"`, because old drafts can contain it.
6. When the feature `infra` is off, rows keep `OO` and have no mark.
7. Manual rows, rows that are not in the incident file, and pasted rows (`raw`) do not get the default value.
8. The mark has its own count. It does not change `r.bad`.
9. Keep every `st-*` id and every `data-err` target that `wire()` or `showErr` uses. If you remove an element, remove its code in the same step.
10. `ruleEls` keeps the same order and length as `cur.rules`. A filter hides rules. It does not skip them.
11. Put outside text on the page only with `textContent` or `value`.
12. The repository is public. Do not write names, mail addresses, computer names or internal addresses in code, tests or documents.

## Step 1. Server: infrastructure default, spelling, and shared time function

Files: `hostlearn.go`, `settings.go`, `settings_share.go`, `server.go`, `fill.go`, `complete.go`, `history.go`, `match.go`, `timefn.go`, and their tests.

- [ ] Add `infraOnpremName` and `infraDefault` to `Settings` (JSON keys with the same names). Set the default in `defaultSettings`, `Cfg` and `NormalizeSettings`. Limit: `maxInfraRunes`.
- [ ] Change the constant `infraOnprem` to `On-Prem`. Add `On-Premises`, `On-Prem` and the configured spelling to the aliases. Compare without spaces and without upper/lower case.
- [ ] Add a function that changes `On-Prem` to the configured spelling. Use it for `infraOf`, `infraValues`, the completer, the like fill and the past infrastructure list.
- [ ] Add `infraGuess(names) (value, why)`. `why` is `""`, `none` or `mixed`. Use it in `buildRow`. Add `infraWhy` to the row JSON.
- [ ] In `handleJudge`, a mixed result gives the default value and `infraWhy: "mixed"`. No known host gives an empty value, as now.
- [ ] Do not apply `TimeFormula`. Remove the `common` parameter where it becomes useless.
- [ ] Settings sharing: export and import the two new fields with the part `infra`. Remove the function from the time part.
- [ ] Tests: `was013`, no host, mixed hosts, feature off, custom spelling, old settings file, old shared file with a function, stored function not applied.

## Step 2. Table: mark, count and spelling

Files: `web/pure.js`, `web/grid.js`, `web/app.js`, `web/index.html`, `web/look.css`.

- [ ] `Pure.canonInfra` follows rule 2. `applyConfig` gives it the configured spelling. When the spelling changes, change the open rows too, but not pasted rows.
- [ ] Add `infraWhy` to the row. Carry it through `fromServer`, `mergeRow`, `recToOld`, `rowRec`, `manualRec`, `manualFromRec`, `snapshotRow` and its restore, and `makeAuto`.
- [ ] Every user change of the infrastructure cell clears `infraWhy`: list choice (also the same value again), typing, paste, fill, copy down, clear, like fill.
- [ ] The mark is a button with `data-act`, outside the Tab order. A click clears `infraWhy` and sets `edited.infra`. Undo restores it. The hover text gives the reason.
- [ ] Send an empty infrastructure value for marked rows in the like table.
- [ ] Show the count next to the `엑셀 만들기` button. Hide it at zero.
- [ ] Remove `공통 함수` from the source names and remove the function explanation from the time error text.

## Step 3. Settings: infrastructure fields, time card, dialog size

Files: `web/index.html`, `web/settings.js`, `web/settings.css`, `web/look.css`.

- [ ] Add the two infrastructure fields. Send them in `plain()`. Save them like the target time field, with the error target `infra`.
- [ ] Remove the shared function field, its note, and the function parts of the import dialog. Change `NAMES.time` to `날짜별 목표 시간`.
- [ ] Replace each `On-Premises` text.
- [ ] `st-dImpact`: remove the minimum list height. The dialog follows its content up to the window height.

## Step 4. Settings: one card for teaching and saved rules

Files: `web/index.html`, `web/settings.js`, `web/settings.css`, `web/look.css`.

- [ ] Merge cards 1, 2 and 3 into one wide card with two columns. Use one column in a narrow window.
- [ ] Left: text, result, `이 항목이 맞음`, other item, last teaching with `취소`.
- [ ] Right: filter buttons with counts, then the groups rules, weights and ignored words. Each group has its list and its own form for a direct addition.
- [ ] A taught rule has mode `all`, 100 points, a detail item, and one or two words. This is the shape that the teach button makes. No new stored field is necessary.
- [ ] After a teaching, show the new rule in the list and highlight it. If the filter hides it, change the filter to 가르친 글.
- [ ] Keep all functions: rule switch, delete, weight scope, exceptions, weights of other texts, impact dialog, `기준표에 없는 항목`.
- [ ] Give the other cards new numbers. Correct each text that names a card number.

## Step 5. Documents and version

Files: `CHANGELOG.md`, `사용법.md`, `main.go`.

- [ ] Version 0.31.0. Describe the changes for the user.
- [ ] Correct the infrastructure table and the settings chapters. Remove the function explanations. Correct card numbers.

## Step 6. Test in the browser

- [ ] Mark: reasons, click, list choice, typing, undo, reload of the draft, new suggestion, feature off, changed spelling and default.
- [ ] Settings: each filter, teach, cancel, each add and delete, impact dialog with few and many texts, narrow window.
- [ ] Old data: a stored shared function has no effect and stays stored. An old shared file loads.
- [ ] Table keys from v0.30.0 still work. The console has no error.
- [ ] Make one real Excel file. Check that the column has `On-Prem` and no mark.

## Step 7. Build and publish

- [ ] Run `build.ps1`. Check the diff for personal details.
- [ ] Commit and push to `worklog-autofill`, without force. Update `worklog-autofill-dist` and push. Compare the remote hashes.
- [ ] To go back: source `84f78f9f`, program v0.30.0 in `worklog-autofill-dist` `eb3f1908`.
