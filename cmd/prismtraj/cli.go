package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/prismtraj/prismtraj/internal/analytics"
	"github.com/prismtraj/prismtraj/internal/api"
	"github.com/prismtraj/prismtraj/internal/index"
	"github.com/prismtraj/prismtraj/internal/ir"
	"github.com/prismtraj/prismtraj/internal/mcp"
	"github.com/prismtraj/prismtraj/internal/search"
	"github.com/prismtraj/prismtraj/internal/tools"
)

type kvFlags map[string]string

func (k kvFlags) String() string { return "" }
func (k kvFlags) Set(v string) error {
	parts := strings.SplitN(v, "=", 2)
	if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" {
		return fmt.Errorf("expected key=value, got %q", v)
	}
	k[strings.TrimSpace(parts[0])] = strings.TrimSpace(parts[1])
	return nil
}

func runSubcommand(cmd string, args []string) int {
	switch cmd {
	case "export":
		return cmdExport(args)
	case "summary":
		return cmdSummary(args)
	case "search":
		return cmdSearch(args)
	case "pareto":
		return cmdPareto(args)
	case "ab":
		return cmdAB(args)
	case "funnel":
		return cmdFunnel(args)
	case "inspect":
		return cmdInspect(args)
	case "mcp":
		return cmdMCP(args)
	case "tool":
		return cmdTool(args)
	case "help", "-h", "--help":
		printCLIUsage(os.Stdout)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "unknown subcommand %q\n\n", cmd)
		printCLIUsage(os.Stderr)
		return 2
	}
}

func printCLIUsage(w io.Writer) {
	fmt.Fprintf(w, `PrismTraj %s — Agent Trajectory Inspector, Exporter & MCP Server

Usage:
  prismtraj [serve] [flags] [paths...]       Start Web UI + REST API server (default)
  prismtraj export -o <out> [flags] <paths>  Export normalized tables (JSONL / CSV / ZIP)
  prismtraj summary <paths...>               Print dataset/job/axes/metrics overview JSON
  prismtraj search [flags] <paths...>        Cross-trajectory full-text / regex / error search
  prismtraj pareto [flags] <paths...>        Cost-performance scatter, 95%% CI, Pass@k/Pass^k
  prismtraj ab --a k=v --b k=v <paths...>    Paired A/B significance test & divergence turns
  prismtraj funnel [flags] <paths...>        Tool & NetDock execution funnel (+ single-trial call_refs)
  prismtraj inspect --trial <id> <paths...>  Inspect one trial (summary/messages/changes/timeline/issues)
  prismtraj mcp [paths...]                   Run Model Context Protocol (MCP) server over stdio
  prismtraj tool list|call [flags] [paths]   Invoke single-source AI analysis tools locally or via --server

Examples:
  prismtraj --port 8430 --open ./runs/job_01
  prismtraj export -o ./analysis_tables --format jsonl ./runs/job_01
  prismtraj search --errors --tool Bash ./runs/job_01
  prismtraj ab --a harness=claude-code --b harness=codex-cli ./runs/job_01
  prismtraj funnel --trial tr_001 ./runs/job_01
  prismtraj mcp ./runs/job_01
`, api.Version)
}

func loadManagerForPaths(paths []string) (*index.Manager, error) {
	if len(paths) == 0 {
		return nil, fmt.Errorf("at least one trajectory path, directory, or .zip is required")
	}
	tmpCache, err := os.MkdirTemp("", "prismtraj-cli-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpCache)

	mgr, err := index.NewManager(tmpCache)
	if err != nil {
		return nil, err
	}
	mounted := 0
	for _, p := range paths {
		if _, err := mgr.MountPath(expandCLIHome(strings.TrimSpace(p)), "", ""); err != nil {
			fmt.Fprintf(os.Stderr, "[warn] failed to mount %q: %v\n", p, err)
			continue
		}
		mounted++
	}
	if mounted == 0 {
		return nil, fmt.Errorf("no valid trajectory datasets mounted from %v", paths)
	}
	return mgr, nil
}

func emitJSON(v any) int {
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		fmt.Fprintf(os.Stderr, "encode json: %v\n", err)
		return 1
	}
	return 0
}

func cmdExport(args []string) int {
	fs := flag.NewFlagSet("export", flag.ContinueOnError)
	out := fs.String("o", "", "Output directory (for jsonl/csv) or .zip file path (for zip)")
	format := fs.String("format", "jsonl", "Export format: jsonl | csv | zip")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	outPath := expandCLIHome(strings.TrimSpace(*out))
	if outPath == "" {
		fmt.Fprintln(os.Stderr, "error: -o <output_dir_or_zip> is required")
		return 2
	}
	mgr, err := loadManagerForPaths(fs.Args())
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	tables, _ := mgr.ExportTables(nil)
	fmtLower := strings.ToLower(strings.TrimSpace(*format))
	if strings.HasSuffix(strings.ToLower(outPath), ".zip") {
		fmtLower = "zip"
	}
	if fmtLower == "zip" {
		if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return 1
		}
		f, err := os.Create(outPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return 1
		}
		if err := tables.WriteZip(f); err != nil {
			_ = f.Close()
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return 1
		}
		_ = f.Close()
		absOut, _ := filepath.Abs(outPath)
		return emitJSON(map[string]any{
			"output_path": absOut,
			"format":      "zip",
			"row_counts": map[string]int{
				"trials":       len(tables.Trials),
				"turns":        len(tables.Turns),
				"tool_calls":   len(tables.ToolCalls),
				"net_requests": len(tables.NetRequests),
				"file_changes": len(tables.FileChanges),
				"diagnostics":  len(tables.Diagnostics),
			},
		})
	}
	manifest, err := tables.WriteDirectory(outPath, fmtLower)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	absOut, _ := filepath.Abs(outPath)
	return emitJSON(map[string]any{
		"output_dir": absOut,
		"manifest":   manifest,
	})
}

func cmdSummary(args []string) int {
	fs := flag.NewFlagSet("summary", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	mgr, err := loadManagerForPaths(fs.Args())
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	recs := mgr.ListAllTrialRecords()
	pareto := analytics.ComputePareto(recs, analytics.ParetoRequest{XMetric: "cost", YMetric: "pass_rate"})
	return emitJSON(map[string]any{
		"datasets":       mgr.ListDatasets(),
		"total_trials":   len(recs),
		"available_axes": pareto.AvailableAxes,
		"axis_values":    pareto.AxisValues,
	})
}

func cmdSearch(args []string) int {
	fs := flag.NewFlagSet("search", flag.ContinueOnError)
	q := fs.String("q", "", "Search query (AND terms, quoted phrases, or regex)")
	isRegex := fs.Bool("regex", false, "Treat query as regular expression")
	caseSens := fs.Bool("case", false, "Case-sensitive search")
	onlyErrors := fs.Bool("errors", false, "Only return error/blocked hits")
	status := fs.String("status", "", "Filter trial status: passed | failed | issues")
	tool := fs.String("tool", "", "Comma-separated tool names")
	block := fs.String("block", "", "Comma-separated block types: text,thinking,tool_use,tool_result,tool_span,net,diagnostic,verifier")
	trial := fs.String("trial", "", "Comma-separated trial IDs")
	limit := fs.Int("limit", 30, "Max hits to return")
	offset := fs.Int("offset", 0, "Offset for pagination")
	axes := kvFlags{}
	fs.Var(axes, "axis", "Axis filter key=value (repeatable)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	mgr, err := loadManagerForPaths(fs.Args())
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	req := search.SearchRequest{
		Query:         *q,
		Regex:         *isRegex,
		CaseSensitive: *caseSens,
		OnlyErrors:    *onlyErrors,
		Status:        *status,
		Axes:          axes,
		Limit:         *limit,
		Offset:        *offset,
	}
	if s := strings.TrimSpace(*tool); s != "" {
		req.ToolNames = splitCSV(s)
	}
	if s := strings.TrimSpace(*block); s != "" {
		req.BlockTypes = splitCSV(s)
	}
	if s := strings.TrimSpace(*trial); s != "" {
		req.TrialIDs = splitCSV(s)
	}
	resp, err := mgr.Search(req)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	return emitJSON(resp)
}

func cmdPareto(args []string) int {
	fs := flag.NewFlagSet("pareto", flag.ContinueOnError)
	groupBy := fs.String("group-by", "", "Comma-separated axes to group by (e.g. model,harness)")
	xMetric := fs.String("x", "cost", "X metric: cost | duration | turns | tokens | ttft")
	yMetric := fs.String("y", "pass_rate", "Y metric: pass_rate | avg_score | cache_hit | tps")
	mode := fs.String("mode", "group", "Mode: group | trial")
	filters := kvFlags{}
	fs.Var(filters, "filter", "Axis filter key=value (repeatable)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	mgr, err := loadManagerForPaths(fs.Args())
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	req := analytics.ParetoRequest{
		GroupBy: splitCSV(*groupBy),
		XMetric: *xMetric,
		YMetric: *yMetric,
		Mode:    *mode,
		Filters: filters,
	}
	return emitJSON(analytics.ComputePareto(mgr.ListAllTrialRecords(), req))
}

func cmdAB(args []string) int {
	fs := flag.NewFlagSet("ab", flag.ContinueOnError)
	groupAStr := fs.String("a", "", "Group A axes as k=v[,k2=v2]")
	groupBStr := fs.String("b", "", "Group B axes as k=v[,k2=v2]")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	axesA, err := parseKVList(*groupAStr)
	if err != nil || len(axesA) == 0 {
		fmt.Fprintf(os.Stderr, "error: --a k=v[,k2=v2] is required (%v)\n", err)
		return 2
	}
	axesB, err := parseKVList(*groupBStr)
	if err != nil || len(axesB) == 0 {
		fmt.Fprintf(os.Stderr, "error: --b k=v[,k2=v2] is required (%v)\n", err)
		return 2
	}
	mgr, err := loadManagerForPaths(fs.Args())
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	resp := analytics.ComputeABCompare(mgr.ListAllTrialRecords(), analytics.ABCompareRequest{
		GroupA: analytics.GroupFilter{Axes: axesA},
		GroupB: analytics.GroupFilter{Axes: axesB},
	})
	return emitJSON(resp)
}

func cmdFunnel(args []string) int {
	fs := flag.NewFlagSet("funnel", flag.ContinueOnError)
	trial := fs.String("trial", "", "Optional comma-separated trial IDs for single-trial funnel")
	groupBy := fs.String("group-by", "", "Optional axis for group breakdown")
	filters := kvFlags{}
	fs.Var(filters, "filter", "Axis filter key=value (repeatable)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	mgr, err := loadManagerForPaths(fs.Args())
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	req := analytics.FunnelRequest{
		TrialIDs: splitCSV(*trial),
		GroupBy:  *groupBy,
		Filters:  filters,
	}
	return emitJSON(analytics.ComputeFunnel(mgr.ListAllTrialRecords(), req))
}

func cmdInspect(args []string) int {
	fs := flag.NewFlagSet("inspect", flag.ContinueOnError)
	trialID := fs.String("trial", "", "Trial ID to inspect (required)")
	section := fs.String("section", "summary", "Section: summary | conversations | messages | changes | timeline | issues")
	convID := fs.String("conv", "", "Conversation ID (for messages section)")
	msgRef := fs.String("ref", "", "Exact msg_ref (e.g. m/0/12)")
	offset := fs.Int("offset", 0, "Message offset")
	limit := fs.Int("limit", 20, "Max messages")
	maxChars := fs.Int("max-chars", 1200, "Max chars per message block")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if strings.TrimSpace(*trialID) == "" {
		fmt.Fprintln(os.Stderr, "error: --trial <trial_id> is required")
		return 2
	}
	mgr, err := loadManagerForPaths(fs.Args())
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	rec, ok := mgr.GetTrial(*trialID)
	if !ok {
		fmt.Fprintf(os.Stderr, "error: trial %q not found\n", *trialID)
		return 1
	}
	switch strings.ToLower(strings.TrimSpace(*section)) {
	case "summary":
		return emitJSON(map[string]any{
			"summary":     rec.IR.Summary,
			"outcome":     rec.IR.Outcome,
			"tool_stats":  rec.IR.ToolStats,
			"net_summary": rec.IR.NetSummary,
			"issue_count": len(rec.IR.Diagnostics),
		})
	case "conversations":
		convs := make([]map[string]any, 0, len(rec.IR.Conversations))
		for _, c := range rec.IR.Conversations {
			convs = append(convs, map[string]any{
				"id": c.ID, "title": c.Title, "is_main": c.IsMain,
				"parent_conv_id": c.ParentConvID, "spawn_msg_ref": c.SpawnMsgRef,
				"collect_msg_ref": c.CollectMsgRef, "message_count": c.MessageCount,
			})
		}
		return emitJSON(map[string]any{"trial_id": rec.IR.Summary.ID, "conversations": convs})
	case "issues":
		return emitJSON(map[string]any{"trial_id": rec.IR.Summary.ID, "issues": rec.IR.Diagnostics})
	case "timeline":
		tl, _ := mgr.GetTimeline(rec.IR.Summary.ID)
		return emitJSON(tl)
	case "changes":
		ch, _ := mgr.GetChanges(rec.IR.Summary.ID)
		return emitJSON(ch)
	case "messages":
		var target *ir.Conversation
		for i := range rec.IR.Conversations {
			c := &rec.IR.Conversations[i]
			if *convID != "" && c.ID == *convID {
				target = c
				break
			}
			if *convID == "" && c.IsMain {
				target = c
				break
			}
		}
		if target == nil && len(rec.IR.Conversations) > 0 {
			target = &rec.IR.Conversations[0]
		}
		if *msgRef != "" {
			for _, c := range rec.IR.Conversations {
				for _, seg := range c.Segments {
					for _, m := range seg.Messages {
						if m.Ref == *msgRef && (*convID == "" || c.ID == *convID) {
							return emitJSON(map[string]any{"trial_id": rec.IR.Summary.ID, "conv_id": c.ID, "message": m})
						}
					}
				}
			}
			fmt.Fprintf(os.Stderr, "error: msg_ref %q not found\n", *msgRef)
			return 1
		}
		var flat []ir.Message
		if target != nil {
			for _, seg := range target.Segments {
				flat = append(flat, seg.Messages...)
			}
		}
		start := *offset
		if start < 0 {
			start = 0
		}
		if start > len(flat) {
			start = len(flat)
		}
		end := start + *limit
		if *limit <= 0 {
			end = start + 20
		}
		if end > len(flat) {
			end = len(flat)
		}
		sliced := make([]ir.Message, 0, end-start)
		for _, m := range flat[start:end] {
			cp := m
			cp.Blocks = make([]ir.ContentBlock, len(m.Blocks))
			for i, b := range m.Blocks {
				b.Text = clipRunes(b.Text, *maxChars)
				b.Content = clipRunes(b.Content, *maxChars)
				b.ToolInputRaw = clipRunes(b.ToolInputRaw, *maxChars)
				cp.Blocks[i] = b
			}
			sliced = append(sliced, cp)
		}
		return emitJSON(map[string]any{
			"trial_id":       rec.IR.Summary.ID,
			"total_messages": len(flat),
			"offset":         start,
			"messages":       sliced,
		})
	default:
		fmt.Fprintf(os.Stderr, "error: unknown section %q\n", *section)
		return 2
	}
}

func cmdMCP(args []string) int {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	cacheDir := fs.String("cache-dir", "", "Optional cache directory")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	// MCP requires stdout to carry ONLY JSON-RPC frames; direct logs to stderr.
	log.SetOutput(os.Stderr)

	mgr, err := index.NewManager(*cacheDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "init index manager: %v\n", err)
		return 1
	}
	for _, p := range fs.Args() {
		ds, err := mgr.MountPath(expandCLIHome(strings.TrimSpace(p)), "", "")
		if err != nil {
			fmt.Fprintf(os.Stderr, "[warn] failed to mount %q: %v\n", p, err)
			continue
		}
		fmt.Fprintf(os.Stderr, "[prismtraj-mcp] mounted %s (%d trial(s))\n", ds.Label, ds.TrialCount)
	}

	srv := mcp.NewServer(mgr, api.Version)
	if err := srv.ServeStdio(os.Stdin, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "mcp server error: %v\n", err)
		return 1
	}
	return 0
}

func cmdTool(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: prismtraj tool <list|call> [flags]")
		return 2
	}
	sub := args[0]
	rest := args[1:]

	switch sub {
	case "list":
		fs := flag.NewFlagSet("tool list", flag.ContinueOnError)
		format := fs.String("format", "native", "Schema format: native | mcp | openai | anthropic")
		scope := fs.String("scope", "curate", "Scope: read | curate (read+curate) | all")
		if err := fs.Parse(rest); err != nil {
			return 2
		}
		reg := tools.NewRegistry(nil)
		scopes := tools.ReadAndCurateScopes()
		switch strings.ToLower(*scope) {
		case "read":
			scopes = tools.ReadOnlyScopes()
		case "all":
			scopes = tools.AllScopes()
		}
		switch strings.ToLower(*format) {
		case "mcp":
			return emitJSON(reg.MCPTools(scopes))
		case "openai":
			return emitJSON(reg.OpenAITools(scopes))
		case "anthropic":
			return emitJSON(reg.AnthropicTools(scopes))
		default:
			return emitJSON(reg.Specs(scopes))
		}

	case "call":
		// Parse flags in ANY position (before or after <tool_name>) so Go's flag package
		// never silently drops trailing --args / --server flags!
		argsJSON := "{}"
		serverURL := ""
		var pos []string
		for i := 0; i < len(rest); i++ {
			tok := rest[i]
			switch {
			case tok == "--args" || tok == "-args":
				if i+1 >= len(rest) {
					fmt.Fprintln(os.Stderr, "error: --args requires a JSON string value")
					return 2
				}
				i++
				argsJSON = rest[i]
			case strings.HasPrefix(tok, "--args="):
				argsJSON = strings.TrimPrefix(tok, "--args=")
			case tok == "--server" || tok == "-server":
				if i+1 >= len(rest) {
					fmt.Fprintln(os.Stderr, "error: --server requires a URL value")
					return 2
				}
				i++
				serverURL = rest[i]
			case strings.HasPrefix(tok, "--server="):
				serverURL = strings.TrimPrefix(tok, "--server=")
			case strings.HasPrefix(tok, "-"):
				fmt.Fprintf(os.Stderr, "error: unknown flag %q (usage: prismtraj tool call [--server URL] [--args '{...}'] <tool_name> [paths...])\n", tok)
				return 2
			default:
				pos = append(pos, tok)
			}
		}
		if len(pos) == 0 {
			fmt.Fprintln(os.Stderr, "usage: prismtraj tool call [--server URL] [--args '{...}'] <tool_name> [paths...]")
			return 2
		}
		toolName := pos[0]
		paths := pos[1:]

		if strings.TrimSpace(serverURL) != "" {
			if len(paths) > 0 {
				fmt.Fprintf(os.Stderr, "error: unexpected extra arguments %v when using --server\n", paths)
				return 2
			}
			base := strings.TrimRight(strings.TrimSpace(serverURL), "/")
			resp, err := http.Post(base+"/api/v1/tools/"+toolName, "application/json", bytes.NewBufferString(argsJSON))
			if err != nil {
				fmt.Fprintf(os.Stderr, "http call failed: %v\n", err)
				return 1
			}
			defer resp.Body.Close()
			body, _ := io.ReadAll(resp.Body)
			os.Stdout.Write(body)
			if len(body) > 0 && body[len(body)-1] != '\n' {
				fmt.Fprintln(os.Stdout)
			}
			if resp.StatusCode >= 400 {
				return 1
			}
			return 0
		}

		mgr, err := loadManagerForPaths(paths)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return 1
		}
		reg := tools.NewRegistry(mgr)
		res := reg.Call(toolName, json.RawMessage(argsJSON), tools.AllScopes())
		if res.IsError {
			fmt.Fprintf(os.Stderr, "tool error: %s\n", res.ErrorText)
			return 1
		}
		return emitJSON(map[string]any{"data": res.Data, "meta": res.Meta})

	default:
		fmt.Fprintf(os.Stderr, "unknown tool subcommand %q (use list | call)\n", sub)
		return 2
	}
}

func splitCSV(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func parseKVList(s string) (map[string]string, error) {
	out := map[string]string{}
	for _, item := range splitCSV(s) {
		parts := strings.SplitN(item, "=", 2)
		if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" {
			return nil, fmt.Errorf("expected key=value, got %q", item)
		}
		out[strings.TrimSpace(parts[0])] = strings.TrimSpace(parts[1])
	}
	return out, nil
}

func clipRunes(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return s
	}
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + fmt.Sprintf("… [truncated %d chars]", len(r)-maxRunes)
}

func expandCLIHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			if p == "~" {
				return home
			}
			return filepath.Join(home, p[2:])
		}
	}
	return p
}
