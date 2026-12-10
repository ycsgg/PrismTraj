---
name: prismtraj-analyst
description: Perform deep statistical, behavioral, and root-cause analysis on AI Agent trajectories (PrismBench jobs/exports, Claude Code, Codex CLI, ATIF, JSONL) using the PrismTraj CLI, MCP server, and exported structured tables + Python/DuckDB. Use whenever the user asks to analyze benchmark results, compare models/harnesses, diagnose why trials failed, inspect tool/network bottlenecks, or run custom statistical queries on trajectory data.
---

# PrismTraj Trajectory Analyst

Use `prismtraj` (via **MCP tools** if configured, or **CLI subcommands** directly) to normalize raw trajectory files into clean analytical structures — never hand-parse `llm_trace.jsonl` O(N) prefix diffs or raw harness logs when `prismtraj` can do it losslessly in milliseconds.

## Core Analysis Workflow (Macro → Micro)

### 1. Discover Scope & Axes First
- **MCP**: call `mount_dataset` (if not mounted) → `list_datasets` → `analyze_pareto` (gives `available_axes`, `axis_values`, pass rates, 95% CIs, cost/latency).
- **CLI**:
  ```bash
  prismtraj summary /path/to/job_or_zip
  prismtraj pareto --group-by model,harness /path/to/job_or_zip
  ```

### 2. Run Built-in Rigorous Comparisons Before Writing Custom Scripts
- **A/B statistical comparison** (Exact McNemar for pass rate, Paired Bootstrap + Wilcoxon for continuous metrics, 4-quadrant flips, earliest divergence turn):
  - MCP: `compare_ab`
  - CLI: `prismtraj ab --a harness=claude-code --b harness=codex-cli /path/to/job`
- **Tool & NetDock execution funnel** (unused declared tools, error/timeout rates, P95 latency, NetDock blocked domains, single-trial `call_refs`):
  - MCP: `analyze_funnel`
  - CLI: `prismtraj funnel --group-by harness /path/to/job`
  - Single trial: `prismtraj funnel --trial <trial_id> /path/to/job`
- **Cross-trajectory full-text / regex / error search**:
  - MCP: `search_trajectories` (supports `only_errors: true`, `tool_names`, `block_types`, `trial_ids`, `regex`)
  - CLI: `prismtraj search --errors --tool Bash /path/to/job`

### 3. Export Clean Tables for Custom High-Order Analysis (Python / DuckDB / pandas)
When the user asks for custom aggregations, distributions (P50/P90/P99), correlations, regressions, failure clustering, or custom charts:
1. Export normalized tables to a temp directory:
   - MCP: `export_tables(output_dir="/tmp/pt_analysis", format="jsonl")`
   - CLI: `prismtraj export -o /tmp/pt_analysis --format jsonl /path/to/job`
2. Available files in `output_dir`:
   - `manifest.json` — schema version, `axis_columns`, exact `row_counts`
   - `trials.csv` & `trials.jsonl` — one row per trial (`trial_id`, `task_id`, `display_status`, `passed`, `score`, `turns`, `cost_native`, `wall_ms`, `avg_ttft_ms`, `tps`, `cache_hit_rate`, `tool_calls`, `tool_errors`, `net_requests`, `net_blocked`, `issue_count`, plus `axis_<name>` columns in CSV)
   - `turns.jsonl` — per-LLM-turn `duration_ms`, `ttft_ms`, `queued_ms`, tokens, `cache_hit_pct`, `hit_drop_pct`, `is_thrash_drop`, `tools_called`, `msg_ref`
   - `tool_calls.jsonl` — every tool invocation (`source`: `llm_tool_use` | `tool_trace`, `tool_name`, `duration_ms`, `is_estimated`, `is_error`, `timed_out`, `exit_code`, `preview`, `msg_ref`)
   - `net_requests.jsonl` — every NetDock event (`domain`, `method`, `url`, `action`, `blocked`, `cache_hit`, `duration_ms`, `bytes`, `msg_ref`)
   - `file_changes.jsonl` — mutated/read files (`path`, `status`, `verified_status`, `additions`, `deletions`, `edit_count`)
   - `diagnostics.jsonl` — auto-detected issues (`severity`, `category`, `rule_id`, `title`, `summary`, `msg_ref`)
3. Run Python (`pandas` / `duckdb` / `scipy`) against those exported tables to compute exact numbers and verify every claim quantitatively.

### 4. Drill Down Without Blowing Context Budget
When investigating specific failed/divergent trials:
- Start with `get_trial_detail(trial_id, section="summary")` + `section="issues"` + `section="changes"` (or `prismtraj inspect --trial <id> --section issues`).
- Jump directly to error or divergence `msg_ref` via `get_trial_detail(trial_id, section="messages", msg_ref="m/0/42")` rather than dumping all messages at once.
- When paginating messages, use small windows (`limit: 15`, `max_chars: 1200`).

### 5. Ground Findings with Evidence & Deep-Links
- Always report **sample sizes (`n`)**, **confidence intervals or p-values** when comparing groups, and distinguish **estimated vs observed** tool durations (`is_estimated`).
- Cite exact `trial_id`, `task_id`, `turn`, and `msg_ref` for qualitative examples.
- If a local PrismTraj Web UI is running (default `http://127.0.0.1:8430`), include clickable deep-links in your report so the user can verify visually in one click:
  - Single message: `http://127.0.0.1:8430/?trial=<trial_id>&at=<msg_ref>&tab=trace`
  - Code diff: `http://127.0.0.1:8430/?trial=<trial_id>&tab=changes`
  - Single-trial tool & net funnel: `http://127.0.0.1:8430/?trial=<trial_id>&tab=funnel`
  - Side-by-side compare: `http://127.0.0.1:8430/?view=compare&trialA=<idA>&trialB=<idB>`
