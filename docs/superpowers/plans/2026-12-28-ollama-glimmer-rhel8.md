# Ollama + Muse Glimmer 1.5 (RHEL 8.10, 6코어 제한) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build and test `setup_ollama_glimmer.sh`, `check_ollama_temp.sh`, and `README.md` to extract, install/upgrade, pin to 6 physical CPU cores, tune for low heat/load, and verify Ollama + Muse Glimmer 1.5 (4-bit GGUF) on air-gapped RHEL 8.10 (`root`, standard `dnf` repo available).

**Architecture:** Two standalone, POSIX-safe Bash (`#!/usr/bin/env bash`, `set -euo pipefail`) scripts with zero non-standard runtime dependencies, plus a concise Korean `README.md`. Logic inside `setup_ollama_glimmer.sh` is structured into small testable functions that can be sourced safely (guarded with `if [[ "${BASH_SOURCE[0]}" == "$0" ]]`) so an automated bash test script can unit-test core selection, version comparison, archive type detection, GGUF selection, and dry-run rendering without touching `/usr` or `systemd`.

**Tech Stack:** Bash 4.4+ (RHEL 8.10 default), `lscpu`, `tar`, `zstd`, `gzip`, `xz`, `unzip`, `systemd`, `restorecon` (SELinux), `dnf`, `lm_sensors`, `ipmitool`.

**Spec:** `/home/antigravity/docs/superpowers/specs/2026-12-28-ollama-glimmer-rhel8-design.md`

## Global Constraints

- Target OS: RHEL 8.10, `root` privilege (`EUID == 0` required unless `--dry-run`).
- Target hardware: Dual Intel Xeon E5-2637 v2 (2 sockets × 4 physical cores = 8 physical cores / 16 logical threads, DDR3, no GPU, TDP 260W, Tcase 76°C).
- Enforce 6 physical cores via **both** `Modelfile` `PARAMETER num_thread 6` and `systemd` `CPUAffinity=` (no HT sibling pairs; balanced across sockets: 3 on socket 0 + 3 on socket 1).
- Never rely on the ignored `OLLAMA_NUM_THREAD` / `OLLAMA_NUM_THREADS` environment variables.
- Minimum Ollama version for Muse Glimmer 1.5: `0.40.25`.
- `systemd` `override.conf` must include: `OLLAMA_NUM_PARALLEL=1`, `OLLAMA_MAX_LOADED_MODELS=1`, `OLLAMA_KV_CACHE_TYPE=q8_0`, `OLLAMA_KEEP_ALIVE=5m`, `OLLAMA_CONTEXT_LENGTH=8192`, `OLLAMA_NO_CLOUD=1`, `OLLAMA_HOST=127.0.0.1:11434`, `Nice=10`.
- `CPUQuota` is off by default; only added when `--cpu-quota <percent>` is passed.
- Air-gapped RHEL 8.10: standard `dnf` packages (`zstd`, `tar`, `gzip`, `xz`, `unzip`, `lm_sensors`, `ipmitool`, `policycoreutils`) may be installed on prompt or `--yes`; `--skip-dnf` skips all `dnf` calls; `p7zip` (EPEL) is never auto-installed.
- Staging directory defaults to `/var/tmp` (never `/tmp`), disk space checked with `df`, original user archives are never modified or deleted, staging dir cleaned up after `ollama create` unless `--keep-extracted`.
- Temperature thresholds in `check_ollama_temp.sh`: warning `>= 70°C`, critical `>= 75°C` (Tcase max `76°C`).

## Review Focus

1. **Nested top-level folder or multiple `.gguf` files in model archive** (e.g., main 15.7GB `.gguf` alongside `mmproj*.gguf` or `dflash*.gguf`): `select_main_gguf` must exclude `mmproj`/`projector`/`dflash`/`draft` names and pick the largest remaining `.gguf`, while warning the user about skipped companion files.
2. **Spaces or parentheses in user-supplied archive/model paths**: All path handling, `tar`/`unzip`/`Modelfile` `FROM "..."`, and cleanup `rm -rf` must quote variables cleanly and never split on whitespace.
3. **Version string formats from `ollama -v`** (e.g., `ollama version is 0.40.25`, `ollama version is 0.41.0`, `Warning: could not connect...` + version line, or `0.40.21` older build): `extract_ollama_version` and `version_ge` must parse the numeric semver cleanly and reject `< 0.40.25`.
4. **RHEL 8.10 `lscpu -p=CPU,CORE,SOCKET` with HT siblings or non-contiguous core IDs**: `select_physical_cpus` must deduplicate by `(socket, core)` pair (never pick two HT siblings of the same core), interleave round-robin across sockets (3+3 for 2×4 cores), and gracefully handle single-socket or fewer than N cores.
5. **`.7z` archive or missing `zstd`/`unzip` with `--skip-dnf`**: Must fail fast with a clear Korean error naming the exact missing command/package (and noting `p7zip` is EPEL for `.7z`) before modifying `/usr` or extracting anything.

---

### Task 1: Implement `setup_ollama_glimmer.sh`

**Files:**
- Create: `/home/antigravity/setup_ollama_glimmer.sh`
- Test: `/home/antigravity/tests/test_scripts.sh` (test functions via `source`)

**Interfaces:**
- Produces CLI: `setup_ollama_glimmer.sh [--ollama-file PATH] [--model-file PATH] [--model-name NAME] [--threads N] [--num-ctx N] [--host ADDR] [--work-dir DIR] [--keep-alive DUR] [--cpu-quota PCT] [--no-affinity] [--keep-extracted] [--skip-dnf] [--yes] [--skip-ollama] [--force-ollama] [--dry-run] [-h|--help]`
- Produces sourceable helper functions:
  - `detect_archive_type(path: string) -> "tar.zst" | "tar.gz" | "tar.xz" | "tar" | "zip" | "7z" | "gz" | "gguf" | "unknown"`
  - `extract_ollama_version(raw_output: string) -> semver_string`
  - `version_ge(v1: string, v2: string) -> exit 0 if v1 >= v2 else 1`
  - `select_physical_cpus(lscpu_output: string, target_count: int) -> space-separated CPU IDs`
  - `select_main_gguf(search_dir: string) -> prints chosen main gguf path (and logs skipped companion files to stderr)`
  - `render_systemd_unit(ollama_bin: string) -> unit text on stdout`
  - `render_systemd_override(threads: int, cpu_affinity: string, num_ctx: int, host: string, keep_alive: string, cpu_quota: string) -> override.conf text on stdout`
  - `render_modelfile(gguf_path: string, threads: int, num_ctx: int) -> Modelfile text on stdout`

- [ ] **Step 1: Write the failing test script `/home/antigravity/tests/test_scripts.sh`**
  Include tests covering:
  - `detect_archive_type` for `.tar.zst`, `.tgz`, `.tar.gz`, `.tar.xz`, `.zip`, `.7z`, `.gguf`, and unknown extension.
  - `extract_ollama_version` & `version_ge` for `0.40.25`, `0.41.0`, `0.40.21`, `0.5.7`, and noisy warning text.
  - `select_physical_cpus` on a realistic Dual Xeon E5-2637 v2 `lscpu -p=CPU,CORE,SOCKET` mock (2 sockets × 4 cores × 2 HT = 16 lines) asserting 6 unique physical cores, **3 from socket 0 + 3 from socket 1**, zero HT siblings; plus single-socket 4-core fallback test.
  - `select_main_gguf` with a temp directory containing a path with spaces, a large main `.gguf`, plus smaller `mmproj-vision.gguf` and `dflash2-drafter.gguf`.
  - `render_systemd_override` asserting presence of `OLLAMA_NUM_PARALLEL=1`, `OLLAMA_MAX_LOADED_MODELS=1`, `OLLAMA_KV_CACHE_TYPE=q8_0`, `OLLAMA_KEEP_ALIVE=5m`, `OLLAMA_CONTEXT_LENGTH=8192`, `OLLAMA_NO_CLOUD=1`, `OLLAMA_HOST=127.0.0.1:11434`, `Nice=10`, `CPUAffinity=...`, absence of `OLLAMA_NUM_THREAD`, and absence of `CPUQuota` by default / presence when passed.
  - `render_modelfile` asserting quoted `FROM "..."`, `PARAMETER num_thread 6`, `PARAMETER num_ctx 8192`.
  - `--dry-run` end-to-end invocation with dummy `.tar.zst` and `.gguf` files (confirming exit 0 and no `/usr` writes).
  - `--skip-dnf` failure check with a `.7z` file when `7z` is missing.

- [ ] **Step 2: Run test to verify it fails**
  Run: `bash /home/antigravity/tests/test_scripts.sh`
  Expected: FAIL (`setup_ollama_glimmer.sh: No such file or directory`).

- [ ] **Step 3: Implement `/home/antigravity/setup_ollama_glimmer.sh` and `chmod +x`**
  - Strict mode (`set -euo pipefail`), clean Korean logs/prompts, `trap` cleanup for temporary staging dir (respecting `--keep-extracted` and never deleting user source files).
  - Auto-check/install standard RHEL 8.10 packages via `dnf install -y` (prompt unless `--yes`, skip if `--skip-dnf`); detect `.7z` and explain `p7zip` is EPEL without running `dnf`.
  - Handle Ollama install/upgrade: detect existing `/usr/bin/ollama` or `ollama` in `PATH`, compare version against `0.40.25`, support skipping reinstall (`--skip-ollama` or user choice if already `>= 0.40.25`), remove `/usr/lib/ollama` before upgrading per official docs, extract `.tar.zst` via `zstd -dc | tar -xf - -C /usr` (also handle archive with `bin/ollama` directly or nested folder), set executable bits, create `ollama` system user & `/usr/share/ollama`, install `/etc/systemd/system/ollama.service` and `/etc/systemd/system/ollama.service.d/override.conf`, run `restorecon -RF` if present, `systemctl daemon-reload && systemctl enable --now ollama`.
  - Wait for Ollama API readiness (`http://127.0.0.1:<port>/api/tags` or `ollama list`) with timeout and helpful `journalctl -u ollama -n 30` hint on failure.
  - Check free disk space in `--work-dir` (`/var/tmp` default) against archive size (`× 2.2` heuristic warning/prompt for compressed models) before extracting.
  - Extract model archive into staging dir, select main `.gguf` (interactive choice if ambiguous, auto-pick excluding `mmproj`/`dflash`/`draft` when unambiguous), write `Modelfile`, run `ollama create "<model-name>" -f "<modelfile>"`, print verification summary (`ollama -v`, `ollama list`, `CPUAffinity`, `PARAMETER num_thread`, sample `ollama run` command).

- [ ] **Step 4: Run syntax check and tests**
  Run: `bash -n /home/antigravity/setup_ollama_glimmer.sh && bash /home/antigravity/tests/test_scripts.sh`
  Expected: All assertions PASS.

---

### Task 2: Implement `check_ollama_temp.sh`

**Files:**
- Create: `/home/antigravity/check_ollama_temp.sh`
- Modify: `/home/antigravity/tests/test_scripts.sh` (add temperature threshold parser tests)

**Interfaces:**
- Produces CLI: `check_ollama_temp.sh [--warn C] [--crit C] [--watch SEC] [-h|--help]`
  - Default `--warn 70`, `--crit 75` (Dual Xeon E5-2637 v2 Tcase `76°C`).
  - Queries `ipmitool sensor` (filtering temperature rows) and/or `sensors` (`lm_sensors`), parses max CPU/temp reading, prints status (`OK` / `WARN` / `CRIT`), and returns exit code `0` (OK), `1` (WARN), `2` (CRIT), `3` (no sensor tools found).
- Produces sourceable helper: `evaluate_temp_status(temp_c: number, warn_c: number, crit_c: number) -> "OK" | "WARN" | "CRIT"` and `parse_sensor_temps(text: string) -> prints numeric temps`.

- [ ] **Step 1: Add failing tests for `evaluate_temp_status` and `parse_sensor_temps` to `/home/antigravity/tests/test_scripts.sh`**
  - Test `65` -> `OK`, `70` -> `WARN`, `74.5` -> `WARN`, `75` -> `CRIT`, `78` -> `CRIT`.
  - Test parsing sample `ipmitool sensor` (`CPU1 Temp | 62.000 | degrees C | ok`) and `sensors` (`Core 0: +68.0°C (high = +80.0°C, crit = +90.0°C)`) outputs.

- [ ] **Step 2: Run test to verify new tests fail**
  Run: `bash /home/antigravity/tests/test_scripts.sh`
  Expected: FAIL (`check_ollama_temp.sh: No such file or directory`).

- [ ] **Step 3: Implement `/home/antigravity/check_ollama_temp.sh` and `chmod +x`**
  - Support source-guard (`if [[ "${BASH_SOURCE[0]}" == "$0" ]]`), clean Korean output, `--watch [초]` loop with Ctrl+C exit, guidance if `ipmitool`/`lm_sensors` are missing (`dnf install -y lm_sensors ipmitool`).

- [ ] **Step 4: Run syntax check and full test suite**
  Run: `bash -n /home/antigravity/check_ollama_temp.sh && bash /home/antigravity/tests/test_scripts.sh`
  Expected: All tests PASS.

---

### Task 3: Write `README.md` and Final Verification

**Files:**
- Create: `/home/antigravity/README.md`

- [ ] **Step 1: Write `/home/antigravity/README.md`**
  Include:
  - Quick start commands for RHEL 8.10 (`root`): interactive run, CLI-flag run, `--dry-run`, already-installed Ollama re-tune (`--skip-ollama`).
  - Summary of applied 6-core & low-heat settings (and why `PARAMETER num_thread 6` + `CPUAffinity` is used instead of `OLLAMA_NUM_THREAD`).
  - Verification commands (`systemctl show ollama -p CPUAffinity -p Nice -p Environment`, `ollama show <model> --parameters`, `taskset -cp $(pgrep -f ollama | head -n1)`, `./check_ollama_temp.sh --watch 5`).
  - Rollback / uninstall snippet and `.7z` (EPEL) note.

- [ ] **Step 2: Run full static & unit verification**
  Run: `bash -n /home/antigravity/setup_ollama_glimmer.sh /home/antigravity/check_ollama_temp.sh && bash /home/antigravity/tests/test_scripts.sh` (plus `shellcheck` if installed).
  Verify executable bits (`chmod +x`) and check `ls -la /home/antigravity`.
