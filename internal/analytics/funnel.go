package analytics

import (
	"math"
	"sort"
	"strings"

	"github.com/prismtraj/prismtraj/internal/ir"
)

// FunnelRequest configures a Tool & NetDock funnel analytics query.
type FunnelRequest struct {
	DatasetIDs []string          `json:"dataset_ids,omitempty"`
	JobIDs     []string          `json:"job_ids,omitempty"`
	TrialIDs   []string          `json:"trial_ids,omitempty"`
	Filters    map[string]string `json:"filters,omitempty"`
	GroupBy    string            `json:"group_by,omitempty"`
}

// FunnelTrialRef is a compact reference to a representative trial for 1-click drill-down.
type FunnelTrialRef struct {
	TrialID       string           `json:"trial_id"`
	Name          string           `json:"name"`
	DisplayStatus ir.DisplayStatus `json:"display_status"`
	Count         int              `json:"count"`
	Errors        int              `json:"errors,omitempty"`
}

// FunnelCallRef points to a concrete invocation inside a single trial for exact message jump.
type FunnelCallRef struct {
	ConvID      string `json:"conv_id"`
	MsgRef      string `json:"msg_ref"`
	Turn        int    `json:"turn,omitempty"`
	Seq         int64  `json:"seq,omitempty"`
	DurationMS  int64  `json:"duration_ms,omitempty"`
	IsEstimated bool   `json:"is_estimated,omitempty"`
	IsError     bool   `json:"is_error,omitempty"`
	ExitCode    *int   `json:"exit_code,omitempty"`
	Action      string `json:"action,omitempty"`
	Preview     string `json:"preview,omitempty"`
}

// UnusedToolStat represents a tool declared in prompts/schemas that was never invoked.
type UnusedToolStat struct {
	Name             string `json:"name"`
	DeclaredInTrials int    `json:"declared_in_trials"`
}

// ToolFunnelRow summarizes execution metrics for one tool name across scoped trials.
type ToolFunnelRow struct {
	Name             string           `json:"name"`
	Calls            int              `json:"calls"`
	Succeeded        int              `json:"succeeded"`
	Errors           int              `json:"errors"`
	Timeouts         int              `json:"timeouts"`
	SelfHealed       int              `json:"self_healed"`
	ErrorRatePct     float64          `json:"error_rate_pct"`
	TimeoutRatePct   float64          `json:"timeout_rate_pct"`
	TrialsUsed       int              `json:"trials_used"`
	TrialCoveragePct float64          `json:"trial_coverage_pct"`
	DeclaredInTrials int              `json:"declared_in_trials"`
	TotalMS          int64            `json:"total_ms"`
	AvgMS            float64          `json:"avg_ms"`
	P95MS            int64            `json:"p95_ms"`
	ColdStartMS      int64            `json:"cold_start_ms"`
	IsEstimated      bool             `json:"is_estimated,omitempty"`
	SampleTrials     []FunnelTrialRef `json:"sample_trials"`
	CallRefs         []FunnelCallRef  `json:"call_refs,omitempty"`
}

// ToolFunnelSummary aggregates tool declaration, invocation, error, timeout, and latency metrics.
type ToolFunnelSummary struct {
	DeclaredToolsCount   int              `json:"declared_tools_count"`
	UsedToolsCount       int              `json:"used_tools_count"`
	UnusedTools          []UnusedToolStat `json:"unused_tools"`
	TotalCalls           int              `json:"total_calls"`
	SucceededCalls       int              `json:"succeeded_calls"`
	ErrorCalls           int              `json:"error_calls"`
	TimeoutCalls         int              `json:"timeout_calls"`
	SelfHealedCalls      int              `json:"self_healed_calls"`
	ErrorRatePct         float64          `json:"error_rate_pct"`
	TimeoutRatePct       float64          `json:"timeout_rate_pct"`
	TotalDurationMS      int64            `json:"total_duration_ms"`
	TotalColdStartMS     int64            `json:"total_cold_start_ms"`
	HasEstimatedDuration bool             `json:"has_estimated_duration,omitempty"`
	Tools                []ToolFunnelRow  `json:"tools"`
}

// NetActionStat aggregates NetDock requests by policy action (allowed, cache_hit, domain_blocked, etc.).
type NetActionStat struct {
	Action    string  `json:"action"`
	Count     int     `json:"count"`
	Pct       float64 `json:"pct"`
	IsBlocked bool    `json:"is_blocked,omitempty"`
}

// NetDomainFunnelRow aggregates NetDock activity for one target domain.
type NetDomainFunnelRow struct {
	Domain        string           `json:"domain"`
	Requests      int              `json:"requests"`
	Allowed       int              `json:"allowed"`
	Blocked       int              `json:"blocked"`
	CacheHits     int              `json:"cache_hits"`
	BlockRatePct  float64          `json:"block_rate_pct"`
	TrialsCount   int              `json:"trials_count"`
	AvgDurationMS float64          `json:"avg_duration_ms"`
	TotalBytes    int64            `json:"total_bytes"`
	Actions       []string         `json:"actions"`
	SampleTrials  []FunnelTrialRef `json:"sample_trials"`
	CallRefs      []FunnelCallRef  `json:"call_refs,omitempty"`
}

// NetFunnelSummary aggregates NetDock request volume, policy enforcement, caching, and domains.
type NetFunnelSummary struct {
	TrialsWithNet   int                  `json:"trials_with_net"`
	TotalRequests   int                  `json:"total_requests"`
	Allowed         int                  `json:"allowed"`
	Blocked         int                  `json:"blocked"`
	CacheHits       int                  `json:"cache_hits"`
	AllowRatePct    float64              `json:"allow_rate_pct"`
	BlockRatePct    float64              `json:"block_rate_pct"`
	CacheHitRatePct float64              `json:"cache_hit_rate_pct"`
	TotalDurationMS int64                `json:"total_duration_ms"`
	TotalBytes      int64                `json:"total_bytes"`
	UniqueDomains   int                  `json:"unique_domains"`
	Actions         []NetActionStat      `json:"actions"`
	Domains         []NetDomainFunnelRow `json:"domains"`
}

// FunnelGroupRow compares Tool & NetDock behavior across values of a chosen axis (e.g. harness or model).
type FunnelGroupRow struct {
	Label              string   `json:"label"`
	Trials             int      `json:"trials"`
	TotalToolCalls     int      `json:"total_tool_calls"`
	AvgToolCalls       float64  `json:"avg_tool_calls"`
	ToolErrors         int      `json:"tool_errors"`
	ToolErrorRatePct   float64  `json:"tool_error_rate_pct"`
	AvgToolMS          float64  `json:"avg_tool_ms"`
	HasEstimatedToolMS bool     `json:"has_estimated_tool_ms,omitempty"`
	NetRequests        int      `json:"net_requests"`
	AvgNetRequests     float64  `json:"avg_net_requests"`
	NetBlocked         int      `json:"net_blocked"`
	NetBlockRatePct    float64  `json:"net_block_rate_pct"`
	NetCacheHits       int      `json:"net_cache_hits"`
	NetCacheHitPct     float64  `json:"net_cache_hit_pct"`
	TopTools           []string `json:"top_tools"`
}

// ShellCommandRow aggregates AST-extracted shell command usage across scoped trials.
type ShellCommandRow struct {
	Command          string           `json:"command"`
	BaseCommand      string           `json:"base_command"`
	IsGlue           bool             `json:"is_glue,omitempty"`
	Occurrences      int              `json:"occurrences"`
	ShellCalls       int              `json:"shell_calls"`
	ShellErrors      int              `json:"shell_errors"`
	ErrorRatePct     float64          `json:"error_rate_pct"`
	TrialsUsed       int              `json:"trials_used"`
	TrialCoveragePct float64          `json:"trial_coverage_pct"`
	SampleTrials     []FunnelTrialRef `json:"sample_trials"`
	CallRefs         []FunnelCallRef  `json:"call_refs,omitempty"`
}

// ShellFunnelSummary aggregates universal AST-parsed shell commands inside shell tool calls.
type ShellFunnelSummary struct {
	TotalShellCalls      int               `json:"total_shell_calls"`
	TotalSubcommands     int               `json:"total_subcommands"`
	UniqueCommands       int               `json:"unique_commands"`
	UniqueDomainCommands int               `json:"unique_domain_commands"`
	GlueSubcommands      int               `json:"glue_subcommands"`
	ParseFallbackCalls   int               `json:"parse_fallback_calls,omitempty"`
	Commands             []ShellCommandRow `json:"commands"`
}

// ToolDockPodRow aggregates real runtime execution metrics for one ToolDock pod.
type ToolDockPodRow struct {
	Pod          string   `json:"pod"`
	Executions   int      `json:"executions"`
	Errors       int      `json:"errors"`
	Timeouts     int      `json:"timeouts"`
	ErrorRatePct float64  `json:"error_rate_pct"`
	TotalMS      int64    `json:"total_ms"`
	AvgMS        float64  `json:"avg_ms"`
	P95MS        int64    `json:"p95_ms"`
	ColdStartMS  int64    `json:"cold_start_ms"`
	TopCommands  []string `json:"top_commands"`
}

// ToolDockCommandRow aggregates real runtime execution metrics for one ToolDock command.
type ToolDockCommandRow struct {
	Name             string           `json:"name"`
	Pod              string           `json:"pod,omitempty"`
	Cmd              string           `json:"cmd"`
	Executions       int              `json:"executions"`
	Succeeded        int              `json:"succeeded"`
	Errors           int              `json:"errors"`
	Timeouts         int              `json:"timeouts"`
	SelfHealed       int              `json:"self_healed"`
	ErrorRatePct     float64          `json:"error_rate_pct"`
	TotalMS          int64            `json:"total_ms"`
	AvgMS            float64          `json:"avg_ms"`
	P95MS            int64            `json:"p95_ms"`
	ColdStartMS      int64            `json:"cold_start_ms"`
	TrialsUsed       int              `json:"trials_used"`
	TrialCoveragePct float64          `json:"trial_coverage_pct"`
	SampleTrials     []FunnelTrialRef `json:"sample_trials"`
	CallRefs         []FunnelCallRef  `json:"call_refs,omitempty"`
}

// ToolDockFunnelSummary aggregates on-demand runtime execution telemetry from tool_trace.jsonl spans.
type ToolDockFunnelSummary struct {
	HasRuntimeTrace      bool                 `json:"has_runtime_trace"`
	TotalExecutions      int                  `json:"total_executions"`
	SucceededExecutions  int                  `json:"succeeded_executions"`
	ErrorExecutions      int                  `json:"error_executions"`
	TimeoutExecutions    int                  `json:"timeout_executions"`
	SelfHealedExecutions int                  `json:"self_healed_executions"`
	ErrorRatePct         float64              `json:"error_rate_pct"`
	TimeoutRatePct       float64              `json:"timeout_rate_pct"`
	TotalDurationMS      int64                `json:"total_duration_ms"`
	TotalColdStartMS     int64                `json:"total_cold_start_ms"`
	UniquePods           int                  `json:"unique_pods"`
	UniqueCommands       int                  `json:"unique_commands"`
	Pods                 []ToolDockPodRow     `json:"pods"`
	Commands             []ToolDockCommandRow `json:"commands"`
}

// FunnelResponse is returned by POST /api/v1/analytics/funnel.
type FunnelResponse struct {
	TotalTrials    int                    `json:"total_trials"`
	AvailableAxes  []string               `json:"available_axes"`
	AxisValues     map[string][]string    `json:"axis_values"`
	GroupBy        string                 `json:"group_by"`
	ToolFunnel     ToolFunnelSummary      `json:"tool_funnel"`
	ShellFunnel    *ShellFunnelSummary    `json:"shell_funnel,omitempty"`
	ToolDockFunnel *ToolDockFunnelSummary `json:"tooldock_funnel,omitempty"`
	NetFunnel      NetFunnelSummary       `json:"net_funnel"`
	ByGroup        []FunnelGroupRow       `json:"by_group"`
}

type shellCmdAgg struct {
	command     string
	baseCommand string
	isGlue      bool
	occurrences int
	shellCalls  int
	shellErrors int
	trialsUsed  map[string]bool
	trialHits   map[string]*FunnelTrialRef
	callRefs    []FunnelCallRef
}

type tdPodAgg struct {
	pod         string
	executions  int
	errors      int
	timeouts    int
	totalMS     int64
	coldStartMS int64
	durations   []int64
	cmdCounts   map[string]int
}

type tdCmdAgg struct {
	name        string
	pod         string
	cmd         string
	executions  int
	errors      int
	timeouts    int
	selfHealed  int
	totalMS     int64
	coldStartMS int64
	durations   []int64
	trialsUsed  map[string]bool
	trialHits   map[string]*FunnelTrialRef
	callRefs    []FunnelCallRef
}

type toolAgg struct {
	name             string
	calls            int
	errors           int
	timeouts         int
	selfHealed       int
	trialsUsed       map[string]bool
	declaredInTrials map[string]bool
	totalMS          int64
	coldStartMS      int64
	isEstimated      bool
	durations        []int64
	trialHits        map[string]*FunnelTrialRef
	spanCallRefs     []FunnelCallRef
	llmCallRefs      []FunnelCallRef
}

type domainAgg struct {
	domain     string
	requests   int
	allowed    int
	blocked    int
	cacheHits  int
	totalMS    int64
	durCount   int
	totalBytes int64
	trials     map[string]bool
	actions    map[string]bool
	trialHits  map[string]*FunnelTrialRef
	callRefs   []FunnelCallRef
}

type groupAgg struct {
	label          string
	trials         int
	toolCalls      int
	toolErrors     int
	toolMS         int64
	toolEst        bool
	netReqs        int
	netBlocked     int
	netCacheHits   int
	toolCallCounts map[string]int
}

// ComputeFunnel aggregates Tool and NetDock execution funnels across scoped trials.
func ComputeFunnel(records []*ir.TrialRecord, req FunnelRequest) *FunnelResponse {
	dsSet := toSet(req.DatasetIDs)
	jobSet := toSet(req.JobIDs)
	trialSet := toSet(req.TrialIDs)

	axisValSets := map[string]map[string]bool{}
	var scoped []*ir.TrialRecord
	for _, rec := range records {
		if rec == nil || rec.IR == nil {
			continue
		}
		sum := rec.IR.Summary
		if len(dsSet) > 0 && !dsSet[sum.DatasetID] {
			continue
		}
		if len(jobSet) > 0 && !jobSet[sum.JobID] {
			continue
		}
		if len(trialSet) > 0 && !trialSet[sum.ID] {
			continue
		}
		for k, v := range sum.Axes {
			if k == "" || v == "" {
				continue
			}
			if axisValSets[k] == nil {
				axisValSets[k] = map[string]bool{}
			}
			axisValSets[k][v] = true
		}
		if !matchesAxesFilter(sum, req.Filters) {
			continue
		}
		scoped = append(scoped, rec)
	}

	availableAxes := make([]string, 0, len(axisValSets))
	axisValues := make(map[string][]string, len(axisValSets))
	for k, set := range axisValSets {
		availableAxes = append(availableAxes, k)
		vals := make([]string, 0, len(set))
		for v := range set {
			vals = append(vals, v)
		}
		sort.Strings(vals)
		axisValues[k] = vals
	}
	sortAxesPreferred(availableAxes)

	groupBy := strings.TrimSpace(req.GroupBy)
	if groupBy == "" {
		// Default to harness or model (whichever has >= 2 distinct values, preferring harness for tool funnel).
		for _, cand := range []string{"harness", "model", "net_profile"} {
			if len(axisValues[cand]) >= 2 {
				groupBy = cand
				break
			}
		}
		if groupBy == "" && len(availableAxes) > 0 {
			for _, ax := range availableAxes {
				if len(axisValues[ax]) >= 2 {
					groupBy = ax
					break
				}
			}
			if groupBy == "" {
				groupBy = availableAxes[0]
			}
		}
	}

	toolsMap := map[string]*toolAgg{}
	getTool := func(name string) *toolAgg {
		t, ok := toolsMap[name]
		if !ok {
			t = &toolAgg{
				name:             name,
				trialsUsed:       map[string]bool{},
				declaredInTrials: map[string]bool{},
				trialHits:        map[string]*FunnelTrialRef{},
			}
			toolsMap[name] = t
		}
		return t
	}

	domainsMap := map[string]*domainAgg{}
	getDomain := func(dom string) *domainAgg {
		if dom == "" {
			dom = "unknown"
		}
		d, ok := domainsMap[dom]
		if !ok {
			d = &domainAgg{
				domain:    dom,
				trials:    map[string]bool{},
				actions:   map[string]bool{},
				trialHits: map[string]*FunnelTrialRef{},
			}
			domainsMap[dom] = d
		}
		return d
	}

	actionCounts := map[string]int{}
	groupsMap := map[string]*groupAgg{}
	getGroup := func(label string) *groupAgg {
		if label == "" {
			label = "—"
		}
		g, ok := groupsMap[label]
		if !ok {
			g = &groupAgg{
				label:          label,
				toolCallCounts: map[string]int{},
			}
			groupsMap[label] = g
		}
		return g
	}

	trialsWithNet := 0
	totalNetReqs := 0
	totalNetAllowed := 0
	totalNetBlocked := 0
	totalNetCacheHits := 0
	var totalNetDurMS int64
	var totalNetBytes int64

	// Layer 1: Universal Shell AST aggregator
	shellCmdsMap := map[string]*shellCmdAgg{}
	getShellCmd := func(sc ExtractedShellCmd) *shellCmdAgg {
		sa, ok := shellCmdsMap[sc.Command]
		if !ok {
			sa = &shellCmdAgg{
				command:     sc.Command,
				baseCommand: sc.BaseCommand,
				isGlue:      sc.IsGlue,
				trialsUsed:  map[string]bool{},
				trialHits:   map[string]*FunnelTrialRef{},
			}
			shellCmdsMap[sc.Command] = sa
		}
		return sa
	}
	totalShellCalls := 0
	totalSubcommands := 0
	glueSubcommands := 0
	parseFallbackCalls := 0

	// Layer 2: On-demand ToolDock runtime execution aggregator (real !Synthetic tool_trace spans only)
	tdPodsMap := map[string]*tdPodAgg{}
	getTDPod := func(pod string) *tdPodAgg {
		p, ok := tdPodsMap[pod]
		if !ok {
			p = &tdPodAgg{
				pod:       pod,
				cmdCounts: map[string]int{},
			}
			tdPodsMap[pod] = p
		}
		return p
	}
	tdCmdsMap := map[string]*tdCmdAgg{}
	getTDCmd := func(name, pod, cmd string) *tdCmdAgg {
		c, ok := tdCmdsMap[name]
		if !ok {
			c = &tdCmdAgg{
				name:       name,
				pod:        pod,
				cmd:        cmd,
				trialsUsed: map[string]bool{},
				trialHits:  map[string]*FunnelTrialRef{},
			}
			tdCmdsMap[name] = c
		}
		return c
	}
	tdTotalExecutions := 0
	tdErrorExecutions := 0
	tdTimeoutExecutions := 0
	tdSelfHealedExecutions := 0
	var tdTotalDurationMS int64
	var tdTotalColdStartMS int64

	recordToolDockExec := func(
		tid string,
		sum ir.TrialSummary,
		convID string,
		msgRef string,
		turn int,
		seq int64,
		pod string,
		cmd string,
		durationMS int64,
		coldStartMS int64,
		timedOut bool,
		selfHealed bool,
		exitCode *int,
		preview string,
		collectCallRefs bool,
	) {
		pod = strings.TrimSpace(pod)
		cmd = strings.TrimSpace(cmd)
		name := cmd
		if pod != "" && cmd != "" {
			name = pod + ":" + cmd
		} else if name == "" && pod != "" {
			name = pod
		}
		if name == "" {
			name = "unknown"
		}
		if cmd == "" {
			cmd = name
		}

		isTimeout := timedOut || (exitCode != nil && *exitCode == 124)
		isErr := isTimeout || (exitCode != nil && *exitCode != 0)

		tdTotalExecutions++
		if isErr {
			tdErrorExecutions++
		}
		if isTimeout {
			tdTimeoutExecutions++
		}
		if selfHealed {
			tdSelfHealedExecutions++
		}
		tdTotalDurationMS += durationMS
		tdTotalColdStartMS += coldStartMS

		ca := getTDCmd(name, pod, cmd)
		ca.executions++
		if isErr {
			ca.errors++
		}
		if isTimeout {
			ca.timeouts++
		}
		if selfHealed {
			ca.selfHealed++
		}
		ca.totalMS += durationMS
		ca.coldStartMS += coldStartMS
		if durationMS > 0 {
			ca.durations = append(ca.durations, durationMS)
		}
		ca.trialsUsed[tid] = true
		ref := ca.trialHits[tid]
		if ref == nil {
			ref = &FunnelTrialRef{
				TrialID:       tid,
				Name:          sum.Name,
				DisplayStatus: sum.DisplayStatus,
			}
			ca.trialHits[tid] = ref
		}
		ref.Count++
		if isErr {
			ref.Errors++
		}
		if collectCallRefs {
			ca.callRefs = append(ca.callRefs, FunnelCallRef{
				ConvID:     convID,
				MsgRef:     msgRef,
				Turn:       turn,
				Seq:        seq,
				DurationMS: durationMS,
				IsError:    isErr,
				ExitCode:   exitCode,
				Preview:    preview,
			})
		}

		if pod != "" {
			pa := getTDPod(pod)
			pa.executions++
			if isErr {
				pa.errors++
			}
			if isTimeout {
				pa.timeouts++
			}
			pa.totalMS += durationMS
			pa.coldStartMS += coldStartMS
			if durationMS > 0 {
				pa.durations = append(pa.durations, durationMS)
			}
			pa.cmdCounts[cmd]++
		}
	}

	for _, rec := range scoped {
		sum := rec.IR.Summary
		tid := sum.ID

		var grp *groupAgg
		if groupBy != "" {
			grp = getGroup(sum.Axes[groupBy])
			grp.trials++
		}

		// 1. Declared tools
		for _, decl := range rec.IR.Tools {
			name := strings.TrimSpace(decl.Name)
			if name == "" {
				continue
			}
			ta := getTool(name)
			ta.declaredInTrials[tid] = true
		}

		// 2. Aggregated per-trial ToolStats
		for _, ts := range rec.IR.ToolStats {
			name := strings.TrimSpace(ts.Name)
			if name == "" {
				continue
			}
			ta := getTool(name)
			ta.calls += ts.Calls
			ta.errors += ts.Errors
			ta.timeouts += ts.Timeouts
			ta.totalMS += ts.TotalMS
			ta.coldStartMS += ts.ColdStartMS
			if ts.IsEstimated {
				ta.isEstimated = true
			}
			if ts.Calls > 0 {
				ta.trialsUsed[tid] = true
				ta.trialHits[tid] = &FunnelTrialRef{
					TrialID:       tid,
					Name:          sum.Name,
					DisplayStatus: sum.DisplayStatus,
					Count:         ts.Calls,
					Errors:        ts.Errors,
				}
			}
			if grp != nil {
				grp.toolCalls += ts.Calls
				grp.toolErrors += ts.Errors
				grp.toolMS += ts.TotalMS
				if ts.IsEstimated {
					grp.toolEst = true
				}
				grp.toolCallCounts[name] += ts.Calls
			}
		}

		// 3. Scan LinkedSpans and LLM tool_use blocks for P95, self-heals, Shell AST breakdown,
		// ToolDock runtime telemetry, call refs, and NetDock spans.
		collectCallRefs := len(scoped) == 1
		callIDError := map[string]bool{}
		for _, conv := range rec.IR.Conversations {
			for _, seg := range conv.Segments {
				for _, msg := range seg.Messages {
					for _, b := range msg.Blocks {
						if b.Type == "tool_result" && b.ToolCallID != "" && b.IsError {
							callIDError[b.ToolCallID] = true
						}
					}
				}
			}
		}

		netSpansSeen := 0
		tdSpansSeen := 0
		for _, conv := range rec.IR.Conversations {
			for _, seg := range conv.Segments {
				for _, msg := range seg.Messages {
					for _, b := range msg.Blocks {
						if b.Type != "tool_use" {
							continue
						}
						tName := strings.TrimSpace(b.ToolName)
						if tName == "" {
							continue
						}
						isErr := callIDError[b.ToolCallID]
						if collectCallRefs {
							if ta, ok := toolsMap[tName]; ok {
								ta.llmCallRefs = append(ta.llmCallRefs, FunnelCallRef{
									ConvID:  conv.ID,
									MsgRef:  msg.Ref,
									Turn:    msg.Turn,
									Seq:     msg.Seq,
									IsError: isErr,
									Preview: previewToolInput(b.ToolInput, b.ToolInputRaw),
								})
							}
						}
						if IsShellToolName(tName) {
							totalShellCalls++
							cmdStr := ExtractShellCommand(b.ToolInput, b.ToolInputRaw)
							if cmdStr != "" {
								parsed := ParseShellCommands(cmdStr)
								if parsed.UsedFallback {
									parseFallbackCalls++
								}
								preview := truncatePreview(cmdStr, 120)
								seenInCall := map[string]bool{}
								for _, sc := range parsed.Commands {
									totalSubcommands++
									if sc.IsGlue {
										glueSubcommands++
									}
									sa := getShellCmd(sc)
									sa.occurrences++
									sa.trialsUsed[tid] = true
									ref := sa.trialHits[tid]
									if ref == nil {
										ref = &FunnelTrialRef{
											TrialID:       tid,
											Name:          sum.Name,
											DisplayStatus: sum.DisplayStatus,
										}
										sa.trialHits[tid] = ref
									}
									ref.Count++
									if !seenInCall[sc.Command] {
										seenInCall[sc.Command] = true
										sa.shellCalls++
										if isErr {
											sa.shellErrors++
											ref.Errors++
										}
										if collectCallRefs {
											sa.callRefs = append(sa.callRefs, FunnelCallRef{
												ConvID:  conv.ID,
												MsgRef:  msg.Ref,
												Turn:    msg.Turn,
												Seq:     msg.Seq,
												IsError: isErr,
												Preview: preview,
											})
										}
									}
								}
							}
						}
					}
					for _, sp := range msg.LinkedSpans {
						switch sp.Stream {
						case "tool":
							tName := sp.Cmd
							if sp.Pod != "" && sp.Cmd != "" {
								tName = sp.Pod + ":" + sp.Cmd
							}
							if tName != "" {
								if ta, ok := toolsMap[tName]; ok {
									if sp.DurationMS > 0 {
										ta.durations = append(ta.durations, sp.DurationMS)
									}
									if sp.SelfHealed {
										ta.selfHealed++
									}
									if collectCallRefs && !sp.Synthetic {
										isErr := sp.TimedOut || (sp.ExitCode != nil && *sp.ExitCode != 0)
										ta.spanCallRefs = append(ta.spanCallRefs, FunnelCallRef{
											ConvID:      conv.ID,
											MsgRef:      msg.Ref,
											Turn:        msg.Turn,
											Seq:         sp.Seq,
											DurationMS:  sp.DurationMS,
											IsEstimated: sp.IsEstimated,
											IsError:     isErr,
											ExitCode:    sp.ExitCode,
											Preview:     previewSpanCmd(sp),
										})
									}
								}
							}
							if isRuntimeToolDockSpan(sum.Format, sp) {
								tdSpansSeen++
								recordToolDockExec(
									tid, sum, conv.ID, msg.Ref, msg.Turn, sp.Seq,
									sp.Pod, sp.Cmd, sp.DurationMS, sp.ColdStartMS,
									sp.TimedOut, sp.SelfHealed, sp.ExitCode,
									previewSpanCmd(sp), collectCallRefs,
								)
							}
						case "net":
							netSpansSeen++
							blocked := isNetBlocked(sp.Action)
							cacheHit := sp.CacheHit || strings.EqualFold(sp.Action, "cache_hit")
							act := normalizeNetAction(sp.Action, blocked, cacheHit)

							totalNetReqs++
							if blocked {
								totalNetBlocked++
							} else {
								totalNetAllowed++
							}
							if cacheHit {
								totalNetCacheHits++
							}
							totalNetDurMS += sp.DurationMS
							totalNetBytes += sp.Bytes
							actionCounts[act]++

							da := getDomain(sp.Domain)
							da.requests++
							if blocked {
								da.blocked++
							} else {
								da.allowed++
							}
							if cacheHit {
								da.cacheHits++
							}
							if sp.DurationMS > 0 {
								da.totalMS += sp.DurationMS
								da.durCount++
							}
							da.totalBytes += sp.Bytes
							da.trials[tid] = true
							da.actions[act] = true
							if collectCallRefs {
								preview := strings.TrimSpace(sp.Method + " " + sp.URL)
								if preview == "" {
									preview = sp.Domain
								}
								da.callRefs = append(da.callRefs, FunnelCallRef{
									ConvID:     conv.ID,
									MsgRef:     msg.Ref,
									Turn:       msg.Turn,
									Seq:        sp.Seq,
									DurationMS: sp.DurationMS,
									IsError:    blocked,
									Action:     act,
									Preview:    truncatePreview(preview, 120),
								})
							}
							ref := da.trialHits[tid]
							if ref == nil {
								ref = &FunnelTrialRef{
									TrialID:       tid,
									Name:          sum.Name,
									DisplayStatus: sum.DisplayStatus,
								}
								da.trialHits[tid] = ref
							}
							ref.Count++
							if blocked {
								ref.Errors++
							}

							if grp != nil {
								grp.netReqs++
								if blocked {
									grp.netBlocked++
								}
								if cacheHit {
									grp.netCacheHits++
								}
							}
						}
					}
				}
			}
		}

		// Fallback to RawSpans real tool_trace events if LinkedSpans didn't capture them.
		if tdSpansSeen == 0 {
			for _, ev := range rec.RawSpans {
				if ev.Stream != "tool" || ev.IsEstimated {
					continue
				}
				if ev.Pod == "" && ev.ColdStartMS == 0 && sum.Format != ir.FormatPrismBenchV1 {
					continue
				}
				tdSpansSeen++
				preview := truncatePreview(ev.Label, 110)
				if preview == "" {
					preview = truncatePreview(ev.Cmd, 110)
				}
				recordToolDockExec(
					tid, sum, ev.ConvID, ev.MsgRef, ev.Turn, ev.Seq,
					ev.Pod, ev.Cmd, ev.DurationMS, ev.ColdStartMS,
					ev.TimedOut, false, ev.ExitCode,
					preview, collectCallRefs,
				)
			}
		}

		// Fallback to RawSpans net events if LinkedSpans didn't capture them (e.g., no LLM anchors).
		if netSpansSeen == 0 {
			for _, ev := range rec.RawSpans {
				if ev.Stream != "net" {
					continue
				}
				netSpansSeen++
				blocked := isNetBlocked(ev.Action)
				cacheHit := ev.CacheHit || strings.EqualFold(ev.Action, "cache_hit")
				act := normalizeNetAction(ev.Action, blocked, cacheHit)

				totalNetReqs++
				if blocked {
					totalNetBlocked++
				} else {
					totalNetAllowed++
				}
				if cacheHit {
					totalNetCacheHits++
				}
				totalNetDurMS += ev.DurationMS
				actionCounts[act]++

				da := getDomain(ev.Domain)
				da.requests++
				if blocked {
					da.blocked++
				} else {
					da.allowed++
				}
				if cacheHit {
					da.cacheHits++
				}
				if ev.DurationMS > 0 {
					da.totalMS += ev.DurationMS
					da.durCount++
				}
				da.trials[tid] = true
				da.actions[act] = true
				ref := da.trialHits[tid]
				if ref == nil {
					ref = &FunnelTrialRef{
						TrialID:       tid,
						Name:          sum.Name,
						DisplayStatus: sum.DisplayStatus,
					}
					da.trialHits[tid] = ref
				}
				ref.Count++
				if blocked {
					ref.Errors++
				}
				if grp != nil {
					grp.netReqs++
					if blocked {
						grp.netBlocked++
					}
					if cacheHit {
						grp.netCacheHits++
					}
				}
			}
		}

		// Final fallback to NetSummary when a trial only has summary counts without individual net spans.
		if netSpansSeen == 0 && rec.IR.NetSummary != nil && rec.IR.NetSummary.Total > 0 {
			ns := rec.IR.NetSummary
			netSpansSeen = ns.Total
			totalNetReqs += ns.Total
			totalNetAllowed += ns.Allowed
			totalNetBlocked += ns.Blocked
			totalNetCacheHits += ns.CacheHits
			if ns.Allowed > 0 {
				actionCounts["allowed"] += ns.Allowed
			}
			if ns.Blocked > 0 {
				actionCounts["domain_blocked"] += ns.Blocked
			}
			for _, dc := range ns.Domains {
				da := getDomain(dc.Domain)
				da.requests += dc.Count
				da.blocked += dc.Blocked
				da.allowed += maxInt(0, dc.Count-dc.Blocked)
				da.trials[tid] = true
				if dc.Blocked > 0 {
					da.actions["domain_blocked"] = true
				}
				if dc.Count > dc.Blocked {
					da.actions["allowed"] = true
				}
				da.trialHits[tid] = &FunnelTrialRef{
					TrialID:       tid,
					Name:          sum.Name,
					DisplayStatus: sum.DisplayStatus,
					Count:         dc.Count,
					Errors:        dc.Blocked,
				}
			}
			if grp != nil {
				grp.netReqs += ns.Total
				grp.netBlocked += ns.Blocked
				grp.netCacheHits += ns.CacheHits
			}
		}

		if netSpansSeen > 0 {
			trialsWithNet++
		}
	}

	// Assemble ToolFunnelSummary
	nTrials := len(scoped)
	toolSummary := ToolFunnelSummary{
		UnusedTools: []UnusedToolStat{},
		Tools:       []ToolFunnelRow{},
	}

	for _, ta := range toolsMap {
		if len(ta.declaredInTrials) > 0 {
			toolSummary.DeclaredToolsCount++
		}
		if ta.calls == 0 {
			if len(ta.declaredInTrials) > 0 {
				toolSummary.UnusedTools = append(toolSummary.UnusedTools, UnusedToolStat{
					Name:             ta.name,
					DeclaredInTrials: len(ta.declaredInTrials),
				})
			}
			continue
		}

		if ta.errors > ta.calls {
			ta.calls = ta.errors
		}
		toolSummary.UsedToolsCount++
		succeeded := maxInt(0, ta.calls-ta.errors)
		toolSummary.TotalCalls += ta.calls
		toolSummary.SucceededCalls += succeeded
		toolSummary.ErrorCalls += ta.errors
		toolSummary.TimeoutCalls += ta.timeouts
		toolSummary.SelfHealedCalls += ta.selfHealed
		toolSummary.TotalDurationMS += ta.totalMS
		toolSummary.TotalColdStartMS += ta.coldStartMS
		if ta.isEstimated {
			toolSummary.HasEstimatedDuration = true
		}

		avgMS := 0.0
		if ta.calls > 0 {
			avgMS = roundTo(float64(ta.totalMS)/float64(ta.calls), 1)
		}
		p95 := percentileInt64(ta.durations, 0.95)
		if p95 == 0 && avgMS > 0 {
			p95 = int64(math.Round(avgMS))
		}
		covPct := 0.0
		if nTrials > 0 {
			covPct = roundTo(float64(len(ta.trialsUsed))/float64(nTrials)*100, 1)
		}

		var callRefs []FunnelCallRef
		if len(ta.spanCallRefs) > 0 {
			callRefs = ta.spanCallRefs
		} else if len(ta.llmCallRefs) > 0 {
			callRefs = ta.llmCallRefs
		}

		toolSummary.Tools = append(toolSummary.Tools, ToolFunnelRow{
			Name:             ta.name,
			Calls:            ta.calls,
			Succeeded:        succeeded,
			Errors:           ta.errors,
			Timeouts:         ta.timeouts,
			SelfHealed:       ta.selfHealed,
			ErrorRatePct:     roundTo(pct(ta.errors, ta.calls), 1),
			TimeoutRatePct:   roundTo(pct(ta.timeouts, ta.calls), 1),
			TrialsUsed:       len(ta.trialsUsed),
			TrialCoveragePct: covPct,
			DeclaredInTrials: len(ta.declaredInTrials),
			TotalMS:          ta.totalMS,
			AvgMS:            avgMS,
			P95MS:            p95,
			ColdStartMS:      ta.coldStartMS,
			IsEstimated:      ta.isEstimated,
			SampleTrials:     topTrialRefs(ta.trialHits, 5),
			CallRefs:         callRefs,
		})
	}

	toolSummary.ErrorRatePct = roundTo(pct(toolSummary.ErrorCalls, toolSummary.TotalCalls), 1)
	toolSummary.TimeoutRatePct = roundTo(pct(toolSummary.TimeoutCalls, toolSummary.TotalCalls), 1)

	sort.Slice(toolSummary.Tools, func(i, j int) bool {
		if toolSummary.Tools[i].Calls != toolSummary.Tools[j].Calls {
			return toolSummary.Tools[i].Calls > toolSummary.Tools[j].Calls
		}
		return toolSummary.Tools[i].Name < toolSummary.Tools[j].Name
	})
	sort.Slice(toolSummary.UnusedTools, func(i, j int) bool {
		if toolSummary.UnusedTools[i].DeclaredInTrials != toolSummary.UnusedTools[j].DeclaredInTrials {
			return toolSummary.UnusedTools[i].DeclaredInTrials > toolSummary.UnusedTools[j].DeclaredInTrials
		}
		return toolSummary.UnusedTools[i].Name < toolSummary.UnusedTools[j].Name
	})

	// Assemble NetFunnelSummary
	netSummary := NetFunnelSummary{
		TrialsWithNet:   trialsWithNet,
		TotalRequests:   totalNetReqs,
		Allowed:         totalNetAllowed,
		Blocked:         totalNetBlocked,
		CacheHits:       totalNetCacheHits,
		AllowRatePct:    roundTo(pct(totalNetAllowed, totalNetReqs), 1),
		BlockRatePct:    roundTo(pct(totalNetBlocked, totalNetReqs), 1),
		CacheHitRatePct: roundTo(pct(totalNetCacheHits, totalNetReqs), 1),
		TotalDurationMS: totalNetDurMS,
		TotalBytes:      totalNetBytes,
		UniqueDomains:   len(domainsMap),
		Actions:         []NetActionStat{},
		Domains:         []NetDomainFunnelRow{},
	}

	for act, cnt := range actionCounts {
		netSummary.Actions = append(netSummary.Actions, NetActionStat{
			Action:    act,
			Count:     cnt,
			Pct:       roundTo(pct(cnt, totalNetReqs), 1),
			IsBlocked: isNetBlocked(act),
		})
	}
	sort.Slice(netSummary.Actions, func(i, j int) bool {
		if netSummary.Actions[i].Count != netSummary.Actions[j].Count {
			return netSummary.Actions[i].Count > netSummary.Actions[j].Count
		}
		return netSummary.Actions[i].Action < netSummary.Actions[j].Action
	})

	for _, da := range domainsMap {
		acts := make([]string, 0, len(da.actions))
		for a := range da.actions {
			acts = append(acts, a)
		}
		sort.Strings(acts)
		avgDur := 0.0
		if da.durCount > 0 {
			avgDur = roundTo(float64(da.totalMS)/float64(da.durCount), 1)
		}
		netSummary.Domains = append(netSummary.Domains, NetDomainFunnelRow{
			Domain:        da.domain,
			Requests:      da.requests,
			Allowed:       da.allowed,
			Blocked:       da.blocked,
			CacheHits:     da.cacheHits,
			BlockRatePct:  roundTo(pct(da.blocked, da.requests), 1),
			TrialsCount:   len(da.trials),
			AvgDurationMS: avgDur,
			TotalBytes:    da.totalBytes,
			Actions:       acts,
			SampleTrials:  topTrialRefs(da.trialHits, 5),
			CallRefs:      da.callRefs,
		})
	}
	sort.Slice(netSummary.Domains, func(i, j int) bool {
		if netSummary.Domains[i].Requests != netSummary.Domains[j].Requests {
			return netSummary.Domains[i].Requests > netSummary.Domains[j].Requests
		}
		return netSummary.Domains[i].Domain < netSummary.Domains[j].Domain
	})

	// Assemble ByGroup comparison rows
	byGroup := make([]FunnelGroupRow, 0, len(groupsMap))
	for _, g := range groupsMap {
		avgCalls := 0.0
		avgNet := 0.0
		if g.trials > 0 {
			avgCalls = roundTo(float64(g.toolCalls)/float64(g.trials), 1)
			avgNet = roundTo(float64(g.netReqs)/float64(g.trials), 1)
		}
		avgToolMS := 0.0
		if g.toolCalls > 0 {
			avgToolMS = roundTo(float64(g.toolMS)/float64(g.toolCalls), 1)
		}
		byGroup = append(byGroup, FunnelGroupRow{
			Label:              g.label,
			Trials:             g.trials,
			TotalToolCalls:     g.toolCalls,
			AvgToolCalls:       avgCalls,
			ToolErrors:         g.toolErrors,
			ToolErrorRatePct:   roundTo(pct(g.toolErrors, g.toolCalls), 1),
			AvgToolMS:          avgToolMS,
			HasEstimatedToolMS: g.toolEst,
			NetRequests:        g.netReqs,
			AvgNetRequests:     avgNet,
			NetBlocked:         g.netBlocked,
			NetBlockRatePct:    roundTo(pct(g.netBlocked, g.netReqs), 1),
			NetCacheHits:       g.netCacheHits,
			NetCacheHitPct:     roundTo(pct(g.netCacheHits, g.netReqs), 1),
			TopTools:           topMapKeys(g.toolCallCounts, 3),
		})
	}
	sort.Slice(byGroup, func(i, j int) bool {
		if byGroup[i].Trials != byGroup[j].Trials {
			return byGroup[i].Trials > byGroup[j].Trials
		}
		return byGroup[i].Label < byGroup[j].Label
	})

	// Assemble Layer 1: ShellFunnelSummary (universal AST breakdown)
	var shellSummary *ShellFunnelSummary
	if totalShellCalls > 0 {
		sRows := make([]ShellCommandRow, 0, len(shellCmdsMap))
		uniqueDomain := 0
		for _, sa := range shellCmdsMap {
			if !sa.isGlue {
				uniqueDomain++
			}
			covPct := 0.0
			if nTrials > 0 {
				covPct = roundTo(float64(len(sa.trialsUsed))/float64(nTrials)*100, 1)
			}
			sRows = append(sRows, ShellCommandRow{
				Command:          sa.command,
				BaseCommand:      sa.baseCommand,
				IsGlue:           sa.isGlue,
				Occurrences:      sa.occurrences,
				ShellCalls:       sa.shellCalls,
				ShellErrors:      sa.shellErrors,
				ErrorRatePct:     roundTo(pct(sa.shellErrors, sa.shellCalls), 1),
				TrialsUsed:       len(sa.trialsUsed),
				TrialCoveragePct: covPct,
				SampleTrials:     topTrialRefs(sa.trialHits, 5),
				CallRefs:         sa.callRefs,
			})
		}
		sort.Slice(sRows, func(i, j int) bool {
			if sRows[i].Occurrences != sRows[j].Occurrences {
				return sRows[i].Occurrences > sRows[j].Occurrences
			}
			if sRows[i].ShellCalls != sRows[j].ShellCalls {
				return sRows[i].ShellCalls > sRows[j].ShellCalls
			}
			return sRows[i].Command < sRows[j].Command
		})
		shellSummary = &ShellFunnelSummary{
			TotalShellCalls:      totalShellCalls,
			TotalSubcommands:     totalSubcommands,
			UniqueCommands:       len(shellCmdsMap),
			UniqueDomainCommands: uniqueDomain,
			GlueSubcommands:      glueSubcommands,
			ParseFallbackCalls:   parseFallbackCalls,
			Commands:             sRows,
		}
	}

	// Assemble Layer 2: ToolDockFunnelSummary (activated ONLY when real runtime tool_trace spans exist)
	var toolDockSummary *ToolDockFunnelSummary
	if tdTotalExecutions > 0 {
		podRows := make([]ToolDockPodRow, 0, len(tdPodsMap))
		for _, pa := range tdPodsMap {
			avgMS := 0.0
			if pa.executions > 0 {
				avgMS = roundTo(float64(pa.totalMS)/float64(pa.executions), 1)
			}
			p95 := percentileInt64(pa.durations, 0.95)
			if p95 == 0 && avgMS > 0 {
				p95 = int64(math.Round(avgMS))
			}
			podRows = append(podRows, ToolDockPodRow{
				Pod:          pa.pod,
				Executions:   pa.executions,
				Errors:       pa.errors,
				Timeouts:     pa.timeouts,
				ErrorRatePct: roundTo(pct(pa.errors, pa.executions), 1),
				TotalMS:      pa.totalMS,
				AvgMS:        avgMS,
				P95MS:        p95,
				ColdStartMS:  pa.coldStartMS,
				TopCommands:  topMapKeys(pa.cmdCounts, 4),
			})
		}
		sort.Slice(podRows, func(i, j int) bool {
			if podRows[i].Executions != podRows[j].Executions {
				return podRows[i].Executions > podRows[j].Executions
			}
			return podRows[i].Pod < podRows[j].Pod
		})

		cmdRows := make([]ToolDockCommandRow, 0, len(tdCmdsMap))
		for _, ca := range tdCmdsMap {
			succeeded := maxInt(0, ca.executions-ca.errors)
			avgMS := 0.0
			if ca.executions > 0 {
				avgMS = roundTo(float64(ca.totalMS)/float64(ca.executions), 1)
			}
			p95 := percentileInt64(ca.durations, 0.95)
			if p95 == 0 && avgMS > 0 {
				p95 = int64(math.Round(avgMS))
			}
			covPct := 0.0
			if nTrials > 0 {
				covPct = roundTo(float64(len(ca.trialsUsed))/float64(nTrials)*100, 1)
			}
			cmdRows = append(cmdRows, ToolDockCommandRow{
				Name:             ca.name,
				Pod:              ca.pod,
				Cmd:              ca.cmd,
				Executions:       ca.executions,
				Succeeded:        succeeded,
				Errors:           ca.errors,
				Timeouts:         ca.timeouts,
				SelfHealed:       ca.selfHealed,
				ErrorRatePct:     roundTo(pct(ca.errors, ca.executions), 1),
				TotalMS:          ca.totalMS,
				AvgMS:            avgMS,
				P95MS:            p95,
				ColdStartMS:      ca.coldStartMS,
				TrialsUsed:       len(ca.trialsUsed),
				TrialCoveragePct: covPct,
				SampleTrials:     topTrialRefs(ca.trialHits, 5),
				CallRefs:         ca.callRefs,
			})
		}
		sort.Slice(cmdRows, func(i, j int) bool {
			if cmdRows[i].Executions != cmdRows[j].Executions {
				return cmdRows[i].Executions > cmdRows[j].Executions
			}
			return cmdRows[i].Name < cmdRows[j].Name
		})

		toolDockSummary = &ToolDockFunnelSummary{
			HasRuntimeTrace:      true,
			TotalExecutions:      tdTotalExecutions,
			SucceededExecutions:  maxInt(0, tdTotalExecutions-tdErrorExecutions),
			ErrorExecutions:      tdErrorExecutions,
			TimeoutExecutions:    tdTimeoutExecutions,
			SelfHealedExecutions: tdSelfHealedExecutions,
			ErrorRatePct:         roundTo(pct(tdErrorExecutions, tdTotalExecutions), 1),
			TimeoutRatePct:       roundTo(pct(tdTimeoutExecutions, tdTotalExecutions), 1),
			TotalDurationMS:      tdTotalDurationMS,
			TotalColdStartMS:     tdTotalColdStartMS,
			UniquePods:           len(tdPodsMap),
			UniqueCommands:       len(tdCmdsMap),
			Pods:                 podRows,
			Commands:             cmdRows,
		}
	}

	return &FunnelResponse{
		TotalTrials:    nTrials,
		AvailableAxes:  availableAxes,
		AxisValues:     axisValues,
		GroupBy:        groupBy,
		ToolFunnel:     toolSummary,
		ShellFunnel:    shellSummary,
		ToolDockFunnel: toolDockSummary,
		NetFunnel:      netSummary,
		ByGroup:        byGroup,
	}
}

func isNetBlocked(action string) bool {
	a := strings.ToLower(strings.TrimSpace(action))
	return a == "domain_blocked" || a == "time_cutoff_filtered" || a == "content_guard_silenced" ||
		strings.Contains(a, "block") || strings.Contains(a, "silenced") || strings.Contains(a, "deny")
}

func normalizeNetAction(action string, blocked, cacheHit bool) string {
	a := strings.TrimSpace(action)
	if a != "" {
		return a
	}
	if blocked {
		return "domain_blocked"
	}
	if cacheHit {
		return "cache_hit"
	}
	return "allowed"
}

func pct(num, den int) float64 {
	if den <= 0 {
		return 0
	}
	return float64(num) / float64(den) * 100.0
}

func percentileInt64(vals []int64, p float64) int64 {
	if len(vals) == 0 {
		return 0
	}
	cp := append([]int64(nil), vals...)
	sort.Slice(cp, func(i, j int) bool { return cp[i] < cp[j] })
	idx := int(math.Ceil(p*float64(len(cp)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(cp) {
		idx = len(cp) - 1
	}
	return cp[idx]
}

func topTrialRefs(m map[string]*FunnelTrialRef, limit int) []FunnelTrialRef {
	if len(m) == 0 {
		return []FunnelTrialRef{}
	}
	list := make([]FunnelTrialRef, 0, len(m))
	for _, r := range m {
		list = append(list, *r)
	}
	// Prioritize trials with errors first, then highest count.
	sort.Slice(list, func(i, j int) bool {
		if list[i].Errors != list[j].Errors {
			return list[i].Errors > list[j].Errors
		}
		if list[i].Count != list[j].Count {
			return list[i].Count > list[j].Count
		}
		return list[i].TrialID < list[j].TrialID
	})
	if len(list) > limit {
		list = list[:limit]
	}
	return list
}

func topMapKeys(m map[string]int, limit int) []string {
	type kv struct {
		k string
		v int
	}
	arr := make([]kv, 0, len(m))
	for k, v := range m {
		if v > 0 {
			arr = append(arr, kv{k, v})
		}
	}
	sort.Slice(arr, func(i, j int) bool {
		if arr[i].v != arr[j].v {
			return arr[i].v > arr[j].v
		}
		return arr[i].k < arr[j].k
	})
	if len(arr) > limit {
		arr = arr[:limit]
	}
	out := make([]string, len(arr))
	for i, x := range arr {
		out[i] = x.k
	}
	return out
}

func previewToolInput(input any, raw string) string {
	if m, ok := input.(map[string]any); ok {
		for _, k := range []string{"command", "cmd", "file_path", "path", "pattern", "query", "url"} {
			if s, ok := m[k].(string); ok && strings.TrimSpace(s) != "" {
				return truncatePreview(s, 110)
			}
		}
	}
	return truncatePreview(raw, 110)
}

// isRuntimeToolDockSpan distinguishes real ToolDock runtime trace spans (tool_trace.jsonl)
// from adapter-extracted wall-clock duration spans (e.g., Codex/AGY local tool timing).
func isRuntimeToolDockSpan(format ir.FormatKind, sp ir.LinkedSpan) bool {
	if sp.Synthetic || sp.Stream != "tool" {
		return false
	}
	if sp.Pod != "" || sp.ColdStartMS > 0 || sp.SelfHealed {
		return true
	}
	return format == ir.FormatPrismBenchV1
}

func previewSpanCmd(sp ir.LinkedSpan) string {
	parts := []string{}
	if sp.Cmd != "" {
		parts = append(parts, sp.Cmd)
	}
	if len(sp.Args) > 0 {
		parts = append(parts, strings.Join(sp.Args, " "))
	}
	return truncatePreview(strings.Join(parts, " "), 110)
}

func truncatePreview(s string, maxRunes int) string {
	s = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", " "), "\n", " "))
	for strings.Contains(s, "  ") {
		s = strings.ReplaceAll(s, "  ", " ")
	}
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + "…"
}
