# PrismTraj

**PrismTraj** 是一个独立、零外部运行时依赖的 **Agent 轨迹精读与评测分析工作台**（Go 单二进制 + 内嵌 React Web UI）。

既可以一行命令打开本机任意 Agent 会话轨迹（Claude Code、Codex CLI、ATIF、Generic JSONL），也可以直接读取 `PrismBench` 实验目录或 `.zip` 导出包，在同一个工作台里完成 **单条轨迹排查、按步代码改动回放、耗时与 KV Cache 分析、跨轨迹全文检索、性价比帕累托对比、A/B 统计检验与工具/网络漏斗分析**。

---

## 核心能力

### 1. 多格式开箱即读
零外部数据库、零 CGO，Go 1.24 标准库单二进制内置前端静态资源，自动识别以下 6 类轨迹格式：

| 格式 | 识别特征 | 适用场景 |
| --- | --- | --- |
| `prismbench-v1` | `prismbench.export.v1` `.zip`/目录，或本地 `data/runs/<job>` 目录 | 完整实验矩阵直读、O(N) 前缀差分 `llm_trace.jsonl` 还原与三路遥测对齐 |
| `claude-code` | `~/.claude/projects/**/*.jsonl`（含 Subagent 会话） | 本地 Claude Code 会话排查 |
| `codex-cli` | `~/.codex/sessions/**/*.jsonl` | 本地 Codex CLI 会话排查 |
| `atif-v1` | Harbor / Terminal-Bench `trajectory.json` | ATIF 标准轨迹 |
| `trajviewer-v1` | `*.v1.json` / `records.jsonl` | 评估与 RL 常见轨迹导出 |
| `generic-jsonl` | 任意含 `messages[]` 的 JSON / JSONL | 通用 OpenAI / Anthropic 对话记录 |

### 2. 轨迹精读工作区（Trace Workspace）
- **高密度消息流**：支持主对话与子代理（Subagent）切换、上下文压缩（Compaction）与工具集变更分界展示、工具特化卡片（Shell / Edit Diff / Read / Search 等）。
- **键盘流与跨轨迹固定（Pin）**：`j / k` 展开遍历、`← / →` 切换轨迹并保持固定消息位置、`⌘F` 跨折叠搜索、`⌘J` 三形态 Raw JSON 检视。
- **按步代码改动回放（Changes）**：自动解析 `Write`、`Edit`、`apply_patch` 及常见 Shell 写入，提供 PR 风格文件树 + Unified/Split Diff，支持「本步改动 / 累计改动」切换、步进滑块回放、一键复制 `git apply` 补丁，以及与本地 `workspace/` 终态磁盘核验。
- **耗时比例与 KV Cache 诊断**：拆解 Queue / TTFT / Decode / Tool Cold Start / Tool Exec / NetDock Proxy 六段耗时，绘制按对话追踪的 KV Cache 命中率曲线（标出 >30% 缓存骤降点），支持一键导出 Chrome Trace JSON 拖入 [ui.perfetto.dev](https://ui.perfetto.dev)。
- **单轨迹网络与工具漏斗（Tools & Net）**：直接查看当前轨迹各工具调用次数、成功率/错误率、平均与 P95 耗时、未使用声明工具及 NetDock 域名审计，展开工具或域名行可按「全部 / 仅报错」直达对应消息位置。
- **自动诊断（Issues）**：自动定位工具报错、超时、畸形 JSON 参数、网络拦截、API 错误与 KV Cache 击穿，点击直接跳到对应消息与原始记录。

### 3. 跨轨迹全文搜索（`⌘K`）
- 纯 Go 内存倒排索引（支持英文/代码子串、中文 CJK、多词 AND、`"精确短语"`、正则表达式与区分大小写）。
- 覆盖正文、Thinking、工具入参/输出、Tool/NetDock Span、诊断与 Verifier 判分日志，支持按数据集、状态、模型/Harness 等动态轴、块类型、工具名与**仅看报错**联合过滤。
- 点击任意命中片段直接跳转至对应 Trial 的精确消息并高亮关键词。

### 4. 实验对比与漏斗统计（Compare & Charts）
- **性价比散点（Pareto Frontier）**：任意组合 X/Y 指标（费用 / 耗时 / 轮次 / Token / TTFT vs 通过率 / 均分 / 缓存命中率 / 吞吐），自动标出帕累托前沿、10,000 次 Bootstrap 95% 置信区间以及 `Pass@k` / `Pass^k`。
- **A/B 组对比 & 并排看轨迹**：按任务与控制变量自动 1 对 1 配对，计算 Exact McNemar、Paired Bootstrap 与 Wilcoxon 显著性检验，拆出四象限任务列表，点击任意分歧题直接进入左右并排轨迹对比并高亮最早策略分叉轮次。
- **工具与网络漏斗（Tool & NetDock Funnel）**：统计已声明工具 vs 实际调用工具（暴露未使用冗余工具）、工具调用量/错误率/超时/P95 耗时、NetDock 放行/拦截/缓存命中率与域名排行，支持按 Harness / 模型维度分组对比，一键下钻到全文搜索或具体轨迹。

### 5. 结构化导出 + Agent CLI / MCP / Skill（让 Agent 跑高阶分析）
无需在网页里手写复杂统计代码，PrismTraj 把多格式轨迹清洗为 6 张标准宽表（`trials`、`turns`、`tool_calls`、`net_requests`、`file_changes`、`diagnostics` + `manifest.json`），直接交给本地 Python/DuckDB 或 Coding Agent（Claude Code / Codex / Antigravity 等）深度分析：
- **一键导出**：Web 顶栏 / 数据集弹窗点击下载按钮，或调用 `GET /api/v1/datasets/{id}/export`（支持 `.zip` 全量包或 `?table=trials&format=csv|jsonl` 单表下载）。
- **Agent-first CLI**：`prismtraj export`、`summary`、`search`、`pareto`、`ab`、`funnel`、`inspect` 全部输出干净 JSON，便于 Agent 管道调用。
- **内置 MCP Server（stdio）**：纯 Go 零依赖实现，运行 `prismtraj mcp [paths...]` 即可给任意支持 MCP 的 Agent 暴露 `mount_dataset`、`search_trajectories`、`analyze_pareto`、`compare_ab`、`analyze_funnel`、`get_trial_detail`、`export_tables` 等 9 个工具。
- **配套 Agent Skill**：仓库内置 [skills/prismtraj-analyst/SKILL.md](skills/prismtraj-analyst/SKILL.md)，教 Agent 如何结合 CLI/MCP 与导出宽表 + Python 做严谨统计归因，并输出可直达 PrismTraj Web UI 的证据深链。

---

## 快速开始

### 环境要求
- Go `1.24+`
- Node.js `20+` & npm（仅构建前端时需要；编译完成后运行单二进制无需 Node）

### 构建与启动

```bash
# 1. 一键构建前端并嵌入 Go 单二进制（产物：./bin/prismtraj）
make build

# 2. 直接打开任意轨迹文件、实验目录或导出 .zip
./bin/prismtraj --port 8430 --open /path/to/job_dir_or_export.zip

# 同时挂载多个路径
./bin/prismtraj --port 8430 ./run_v1.zip ./run_v2.zip ~/.codex/sessions/.../rollout.jsonl

# 不传路径直接启动（支持页面内打开本地路径或拖拽上传归档/轨迹文件）
./bin/prismtraj --port 8430 --open
```

### 开发模式

```bash
# 终端 1：启动 Go 后端（监听 :8430）
make dev-backend

# 终端 2：启动 Vite 前端热更新（监听 :5173，自动代理 /api 到 :8430）
make dev-web

# 运行全套后端单测（含 race 检测）与前端类型检查
make test
npm run --prefix web typecheck
```

---

## CLI 子命令与 MCP 配置

```text
Usage:
  prismtraj [serve] [flags] [paths...]       启动 Web UI + REST API 服务（默认）
  prismtraj export -o <out> [flags] <paths>  导出标准分析表（jsonl / csv / zip）
  prismtraj summary <paths...>               输出数据集、轴分布与核心指标概览 JSON
  prismtraj search [flags] <paths...>        跨轨迹全文 / 正则 / 仅报错检索
  prismtraj pareto [flags] <paths...>        性价比帕累托前沿、95% CI 与 Pass@k
  prismtraj ab --a k=v --b k=v <paths...>    配对 A/B 显著性检验与策略分叉轮次
  prismtraj funnel [flags] <paths...>        Tool & NetDock 漏斗（支持 --trial 单轨迹）
  prismtraj inspect --trial <id> <paths...>  分页读取单条轨迹详情（summary/messages/changes/timeline/issues）
  prismtraj mcp [paths...]                   启动标准 stdio MCP Server

Serve Flags:
  --port int          HTTP 服务端口（默认 8430）
  --host string       监听地址（默认 127.0.0.1）
  --root string       额外挂载的数据根目录（可选）
  --cache-dir string  上传文件缓存目录（默认 ~/.cache/prismtraj）
  --open              启动后自动打开浏览器
```

### 常用 Agent / 脚本命令示例

```bash
# 导出为 JSONL + trials.csv 目录，供 Python / DuckDB 直接分析
./bin/prismtraj export -o ./out_tables --format jsonl ./runs/job_01

# A/B 显著性对比（JSON 输出）
./bin/prismtraj ab --a harness=claude-code --b harness=codex-cli ./runs/job_01

# 检索全部报错工具调用
./bin/prismtraj search --errors --tool Bash ./runs/job_01

# 查看单条轨迹工具漏斗与每次调用定位
./bin/prismtraj funnel --trial tr_001 ./runs/job_01
```

### MCP Server 配置示例（Claude Code / Codex / Cursor / Antigravity）

```json
{
  "mcpServers": {
    "prismtraj": {
      "command": "/path/to/bin/prismtraj",
      "args": ["mcp", "/optional/path/to/runs_or_job_dir"]
    }
  }
}
```

也可以将仓库中的 `skills/prismtraj-analyst` 复制到你的 Agent Skills 目录，让 Agent 自动按「宏观统计 → 导出宽表 Python 验证 → 微观 `msg_ref` 下钻 → 输出 Web 深链」的标准流程分析实验数据。

---

## REST API 与深链集成

PrismTraj 采用开放接口设计，可零代码耦合接入外部评测系统（如 `PrismBench`）：

### 数据挂载与刷新
- `GET /api/v1/health` — 健康检查与已挂载数据集数
- `GET /api/v1/datasets` — 列出已挂载数据集
- `POST /api/v1/datasets` — 幂等挂载本地目录/文件/`.zip`：`{"path": "/abs/path", "label": "optional"}`
- `POST /api/v1/datasets/upload` — 上传归档或轨迹文件（`multipart/form-data`，字段 `file`，支持可选 `dataset_key` 与 `label`；PrismBench `.zip` 自动按 `job.id` 幂等覆盖）
- `POST /api/v1/datasets/{id}/reload` — 原地重新读取磁盘最新轨迹并重建索引（适合查看运行中的实验）
- `GET /api/v1/datasets/{id}/export` & `GET /api/v1/export` — 导出结构化分析包（默认 `?format=zip` 含 `trials.csv` + 6 张 `.jsonl` 表 + `manifest.json`；或 `?table=trials&format=csv|jsonl` 单表下载）
- `DELETE /api/v1/datasets/{id}` — 卸载数据集

### 轨迹、检索与分析
- `GET /api/v1/datasets/{id}/trials` — 获取轨迹列表与文件树
- `GET /api/v1/trials/{id}/ir` | `/changes` | `/timeline` | `/perfetto.json` | `/issues` | `/raw`
- `POST /api/v1/search` & `GET /api/v1/search?q=...` — 跨轨迹全文与结构化检索
- `POST /api/v1/analytics/pareto` | `/ab-compare` | `/funnel` — 帕累托散点、A/B 检验与工具/网络漏斗

### URL 深链参数
- 单条轨迹：`/?trial=<trial_id>&tab=trace`（`tab` 支持 `trace` | `changes` | `timeline` | `funnel` | `raw`，可选 `&conv=main&at=m/0/5&hl=keyword`）
- 双轨并排对比：`/?view=compare&trialA=<idA>&trialB=<idB>`
- 实验对比面板：`/?view=analytics&sub=pareto`（`sub` 支持 `pareto` | `ab` | `funnel`）
- 全文搜索：`/?view=search&q=<keyword>`

---

## 目录结构

```text
PrismTraj/
├── cmd/prismtraj/          # CLI 入口（serve / export / search / pareto / ab / funnel / inspect / mcp）
├── internal/
│   ├── ir/                 # 统一规范 Trajectory IR 数据模型
│   ├── adapter/            # 6 类格式探测器与适配器
│   ├── index/              # 数据集注册表、幂等上传与原地刷新
│   ├── export/             # 结构化宽表导出（JSONL / CSV / ZIP）
│   ├── mcp/                # 纯 Go stdio MCP Server（9 个 Agent 分析工具）
│   ├── search/             # 纯 Go 跨轨迹全文倒排索引引擎
│   ├── replay/             # 文件活动解析、Myers Diff 与终态核验
│   ├── timeline/           # 耗时拆解、KV Cache 诊断与 Perfetto 导出
│   ├── diagnose/           # 自动问题证据检测
│   ├── analytics/          # Pareto、Bootstrap CI、A/B 检验、Tool/NetDock 漏斗
│   ├── api/                # REST API 与 SPA 静态服务
│   └── webembed/           # go:embed 内嵌前端构建产物
├── web/                    # React 19 + TypeScript + Vite + Tailwind CSS v4 前端
├── skills/prismtraj-analyst/ # 配套 Agent Skill（引导 Agent 使用 CLI/MCP/导出表做深度分析）
└── Makefile                # build / test / dev-backend / dev-web
```

---

## License

MIT
