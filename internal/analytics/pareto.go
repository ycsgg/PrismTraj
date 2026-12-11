package analytics

import (
	"fmt"
	"math"
	"math/rand"
	"sort"
	"strings"

	"github.com/prismtraj/prismtraj/internal/ir"
)

const bootstrapIterations = 10000

// MetricCI holds a sample mean and its 95% bootstrap confidence interval.
type MetricCI struct {
	Mean   float64 `json:"mean"`
	CILow  float64 `json:"ci_low"`
	CIHigh float64 `json:"ci_high"`
}

// ParetoRequest configures a cost-performance scatter / Pareto analysis query.
type ParetoRequest struct {
	DatasetIDs []string          `json:"dataset_ids,omitempty"`
	JobIDs     []string          `json:"job_ids,omitempty"`
	GroupBy    []string          `json:"group_by"`
	XMetric    string            `json:"x_metric"` // cost | duration | turns | tokens | ttft
	YMetric    string            `json:"y_metric"` // pass_rate | avg_score | cache_hit | tps
	Filters    map[string]string `json:"filters,omitempty"`
	Mode       string            `json:"mode,omitempty"` // group (default) | trial
}

// ParetoPoint is a single plotted group or trial point in the scatter chart.
type ParetoPoint struct {
	ID          string             `json:"id"`
	Label       string             `json:"label"`
	Axes        map[string]string  `json:"axes"`
	Count       int                `json:"count"`
	Passed      int                `json:"passed"`
	Failed      int                `json:"failed"`
	Evaluated   int                `json:"evaluated,omitempty"`
	X           float64            `json:"x"`
	Y           float64            `json:"y"`
	IsFrontier  bool               `json:"is_frontier"`
	PassRate    MetricCI           `json:"pass_rate"`
	AvgScore    MetricCI           `json:"avg_score"`
	AvgCost     float64            `json:"avg_cost"`
	Currency    string             `json:"currency"`
	AvgWallMS   float64            `json:"avg_wall_ms"`
	AvgTurns    float64            `json:"avg_turns"`
	AvgTokens   float64            `json:"avg_tokens"`
	AvgTTFTMS   float64            `json:"avg_ttft_ms"`
	AvgTPS      float64            `json:"avg_tps"`
	CacheHitPct float64            `json:"cache_hit_pct"`
	PassAtK     map[string]float64 `json:"pass_at_k,omitempty"`
	PassPowK    map[string]float64 `json:"pass_pow_k,omitempty"`
	TrialIDs    []string           `json:"trial_ids"`
}

// ParetoResponse is returned by POST /api/v1/analytics/pareto.
type ParetoResponse struct {
	XMetric       string              `json:"x_metric"`
	YMetric       string              `json:"y_metric"`
	XHigherBetter bool                `json:"x_higher_better"`
	YHigherBetter bool                `json:"y_higher_better"`
	TotalTrials   int                 `json:"total_trials"`
	AvailableAxes []string            `json:"available_axes"`
	AxisValues    map[string][]string `json:"axis_values"`
	Points        []ParetoPoint       `json:"points"`
	FrontierIDs   []string            `json:"frontier_ids"`
}

func metricHigherBetter(metric string) bool {
	switch metric {
	case "pass_rate", "avg_score", "score", "cache_hit", "tps":
		return true
	default:
		// cost, duration, turns, tokens, ttft -> lower is better
		return false
	}
}

// ComputePareto aggregates trials into groups (or individual trials), computes 95% bootstrap CIs,
// Pass@k / Pass^k, and identifies the non-dominated Pareto frontier.
func ComputePareto(records []*ir.TrialRecord, req ParetoRequest) *ParetoResponse {
	xMetric := req.XMetric
	if xMetric == "" {
		xMetric = "cost"
	}
	yMetric := req.YMetric
	if yMetric == "" {
		yMetric = "pass_rate"
	}
	mode := req.Mode
	if mode == "" {
		mode = "group"
	}

	// Collect available axes & distinct values BEFORE applying req.Filters (after dataset/job filter)
	// so UI dropdowns always show all options in the selected dataset(s).
	dsSet := toSet(req.DatasetIDs)
	jobSet := toSet(req.JobIDs)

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
		for k, v := range sum.Axes {
			if k == "" || v == "" {
				continue
			}
			if axisValSets[k] == nil {
				axisValSets[k] = map[string]bool{}
			}
			axisValSets[k][v] = true
		}
		scoped = append(scoped, rec)
	}

	availableAxes := make([]string, 0, len(axisValSets))
	axisValues := make(map[string][]string, len(axisValSets))
	for k, vs := range axisValSets {
		availableAxes = append(availableAxes, k)
		vals := make([]string, 0, len(vs))
		for v := range vs {
			vals = append(vals, v)
		}
		sort.Strings(vals)
		axisValues[k] = vals
	}
	sortAxesPreferred(availableAxes)

	// Apply req.Filters
	var filtered []*ir.TrialRecord
	for _, rec := range scoped {
		if matchesAxesFilter(rec.IR.Summary, req.Filters) {
			filtered = append(filtered, rec)
		}
	}

	// Default group_by if none specified
	groupBy := req.GroupBy
	if len(groupBy) == 0 && mode == "group" {
		for _, pref := range []string{"model", "harness"} {
			if len(axisValues[pref]) > 0 {
				groupBy = append(groupBy, pref)
			}
		}
		if len(groupBy) == 0 && len(availableAxes) > 0 {
			groupBy = []string{availableAxes[0]}
		}
	}

	// Bucket trials
	type bucket struct {
		id     string
		label  string
		axes   map[string]string
		trials []*ir.TrialRecord
	}
	buckets := map[string]*bucket{}
	var bucketOrder []string

	for _, rec := range filtered {
		sum := rec.IR.Summary
		var key, label string
		axes := map[string]string{}
		if mode == "trial" {
			key = sum.ID
			label = sum.ID
			for k, v := range sum.Axes {
				axes[k] = v
			}
		} else if len(groupBy) == 0 {
			key = "all"
			label = "All Trials"
		} else {
			parts := make([]string, 0, len(groupBy))
			labelParts := make([]string, 0, len(groupBy))
			for _, ax := range groupBy {
				val := sum.Axes[ax]
				if val == "" {
					if ax == "job" {
						val = sum.JobID
					} else {
						val = "—"
					}
				}
				axes[ax] = val
				parts = append(parts, ax+"="+val)
				labelParts = append(labelParts, val)
			}
			key = strings.Join(parts, "|")
			label = strings.Join(labelParts, " · ")
		}

		b, ok := buckets[key]
		if !ok {
			b = &bucket{id: key, label: label, axes: axes}
			buckets[key] = b
			bucketOrder = append(bucketOrder, key)
		}
		b.trials = append(b.trials, rec)
	}
	sort.Strings(bucketOrder)

	xHigher := metricHigherBetter(xMetric)
	yHigher := metricHigherBetter(yMetric)

	points := make([]ParetoPoint, 0, len(bucketOrder))
	for _, key := range bucketOrder {
		b := buckets[key]
		pt := buildParetoPoint(b.id, b.label, b.axes, b.trials, xMetric, yMetric)
		points = append(points, pt)
	}

	// Compute non-dominated Pareto Frontier
	frontierIDs := markParetoFrontier(points, xHigher, yHigher)

	return &ParetoResponse{
		XMetric:       xMetric,
		YMetric:       yMetric,
		XHigherBetter: xHigher,
		YHigherBetter: yHigher,
		TotalTrials:   len(filtered),
		AvailableAxes: availableAxes,
		AxisValues:    axisValues,
		Points:        points,
		FrontierIDs:   frontierIDs,
	}
}

func buildParetoPoint(id, label string, axes map[string]string, recs []*ir.TrialRecord, xMetric, yMetric string) ParetoPoint {
	n := len(recs)
	var passed, failed, evaluated int
	var passVals, scoreVals []float64
	var costSum, wallSum, turnsSum, tokensSum, ttftSum, tpsSum float64
	var ttftCount, tpsCount int
	var totalIn, totalCached int
	currency := ""
	trialIDs := make([]string, 0, n)

	// Per-task counts for Pass@k / Pass^k
	type taskOutcome struct {
		n int
		c int
	}
	byTask := map[string]*taskOutcome{}

	for _, rec := range recs {
		sum := rec.IR.Summary
		trialIDs = append(trialIDs, sum.ID)

		isGraded := false
		isPass := false
		switch sum.DisplayStatus {
		case ir.StatusPassed:
			passed++
			isGraded = true
			isPass = true
		case ir.StatusFailed, ir.StatusAbandoned:
			failed++
			isGraded = true
			isPass = false
		case ir.StatusEvaluated:
			evaluated++
		}
		if isGraded {
			if isPass {
				passVals = append(passVals, 100.0)
			} else {
				passVals = append(passVals, 0.0)
			}
			tk := sum.TaskID
			if tk == "" {
				tk = sum.ID
			}
			to, ok := byTask[tk]
			if !ok {
				to = &taskOutcome{}
				byTask[tk] = to
			}
			to.n++
			if isPass {
				to.c++
			}
		}

		if sum.Score != nil {
			scoreVals = append(scoreVals, *sum.Score)
		} else if isGraded {
			if isPass {
				scoreVals = append(scoreVals, 1.0)
			} else {
				scoreVals = append(scoreVals, 0.0)
			}
		}

		m := sum.Metrics
		costSum += m.CostNative
		if m.Currency != "" {
			if currency == "" {
				currency = m.Currency
			} else if currency != m.Currency {
				currency = "MIXED"
			}
		}
		wallSum += float64(m.WallMS)
		turnsSum += float64(m.Turns)
		tokensSum += float64(m.InputTokens + m.OutputTokens)
		totalIn += m.InputTokens
		totalCached += m.CachedTokens
		if m.AvgTTFTMS > 0 {
			ttftSum += m.AvgTTFTMS
			ttftCount++
		}
		if m.TPS > 0 {
			tpsSum += m.TPS
			tpsCount++
		}
	}
	if currency == "" {
		currency = "USD"
	}

	nf := float64(maxInt(n, 1))
	avgCost := roundTo(costSum/nf, 6)
	avgWall := roundTo(wallSum/nf, 1)
	avgTurns := roundTo(turnsSum/nf, 2)
	avgTokens := roundTo(tokensSum/nf, 0)
	avgTTFT := 0.0
	if ttftCount > 0 {
		avgTTFT = roundTo(ttftSum/float64(ttftCount), 1)
	}
	avgTPS := 0.0
	if tpsCount > 0 {
		avgTPS = roundTo(tpsSum/float64(tpsCount), 1)
	}
	cacheHitPct := 0.0
	if totalIn > 0 {
		cacheHitPct = roundTo((float64(totalCached)/float64(totalIn))*100.0, 2)
	}

	passCI := BootstrapMeanCI(passVals, 42)
	scoreCI := BootstrapMeanCI(scoreVals, 43)

	// Pass@k and Pass^k when repeated runs exist (minN >= 2 or maxN >= 2)
	maxRepeats := 0
	for _, to := range byTask {
		if to.n > maxRepeats {
			maxRepeats = to.n
		}
	}
	var passAtK, passPowK map[string]float64
	if maxRepeats >= 2 {
		passAtK = map[string]float64{}
		passPowK = map[string]float64{}
		for _, k := range []int{1, 2, 3, 5} {
			if k > maxRepeats {
				continue
			}
			var sumAt, sumPow float64
			var cnt int
			for _, to := range byTask {
				if to.n < k {
					continue
				}
				sumAt += unbiasedPassAtK(to.n, to.c, k)
				sumPow += passPowKFormula(to.n, to.c, k)
				cnt++
			}
			if cnt > 0 {
				ks := fmt.Sprintf("%d", k)
				passAtK[ks] = roundTo((sumAt/float64(cnt))*100.0, 2)
				passPowK[ks] = roundTo((sumPow/float64(cnt))*100.0, 2)
			}
		}
	}

	pt := ParetoPoint{
		ID:          id,
		Label:       label,
		Axes:        axes,
		Count:       n,
		Passed:      passed,
		Failed:      failed,
		Evaluated:   evaluated,
		PassRate:    passCI,
		AvgScore:    scoreCI,
		AvgCost:     avgCost,
		Currency:    currency,
		AvgWallMS:   avgWall,
		AvgTurns:    avgTurns,
		AvgTokens:   avgTokens,
		AvgTTFTMS:   avgTTFT,
		AvgTPS:      avgTPS,
		CacheHitPct: cacheHitPct,
		PassAtK:     passAtK,
		PassPowK:    passPowK,
		TrialIDs:    trialIDs,
	}
	pt.X = extractPointMetric(pt, xMetric)
	pt.Y = extractPointMetric(pt, yMetric)
	return pt
}

func extractPointMetric(pt ParetoPoint, metric string) float64 {
	switch metric {
	case "cost":
		return pt.AvgCost
	case "duration":
		return roundTo(pt.AvgWallMS/1000.0, 3) // seconds for clean chart axis
	case "turns":
		return pt.AvgTurns
	case "tokens":
		return pt.AvgTokens
	case "ttft":
		return pt.AvgTTFTMS
	case "pass_rate":
		return pt.PassRate.Mean
	case "avg_score", "score":
		return pt.AvgScore.Mean
	case "cache_hit":
		return pt.CacheHitPct
	case "tps":
		return pt.AvgTPS
	default:
		return pt.AvgCost
	}
}

// markParetoFrontier marks all non-dominated points and returns their IDs ordered along the X axis.
func markParetoFrontier(points []ParetoPoint, xHigher, yHigher bool) []string {
	const eps = 1e-12
	dominates := func(a, b ParetoPoint) bool {
		var aBetterOrEqX, aBetterOrEqY, aStrictX, aStrictY bool
		if xHigher {
			aBetterOrEqX = a.X >= b.X-eps
			aStrictX = a.X > b.X+eps
		} else {
			aBetterOrEqX = a.X <= b.X+eps
			aStrictX = a.X < b.X-eps
		}
		if yHigher {
			aBetterOrEqY = a.Y >= b.Y-eps
			aStrictY = a.Y > b.Y+eps
		} else {
			aBetterOrEqY = a.Y <= b.Y+eps
			aStrictY = a.Y < b.Y-eps
		}
		return aBetterOrEqX && aBetterOrEqY && (aStrictX || aStrictY)
	}

	var frontier []ParetoPoint
	for i := range points {
		dominated := false
		for j := range points {
			if i == j {
				continue
			}
			if dominates(points[j], points[i]) {
				dominated = true
				break
			}
		}
		if !dominated {
			points[i].IsFrontier = true
			frontier = append(frontier, points[i])
		}
	}

	sort.Slice(frontier, func(i, j int) bool {
		if frontier[i].X != frontier[j].X {
			return frontier[i].X < frontier[j].X
		}
		return frontier[i].Y < frontier[j].Y
	})
	ids := make([]string, 0, len(frontier))
	for _, fp := range frontier {
		ids = append(ids, fp.ID)
	}
	return ids
}

// BootstrapMeanCI computes the sample mean and a deterministic 10,000-resample 95% percentile CI.
func BootstrapMeanCI(vals []float64, seed int64) MetricCI {
	n := len(vals)
	if n == 0 {
		return MetricCI{}
	}
	mean := sliceMean(vals)
	if n == 1 {
		m := roundTo(mean, 4)
		return MetricCI{Mean: m, CILow: m, CIHigh: m}
	}
	// Check if all values are identical (fast path)
	allSame := true
	for _, v := range vals[1:] {
		if v != vals[0] {
			allSame = false
			break
		}
	}
	if allSame {
		m := roundTo(mean, 4)
		return MetricCI{Mean: m, CILow: m, CIHigh: m}
	}

	rng := rand.New(rand.NewSource(seed))
	means := make([]float64, bootstrapIterations)
	nf := float64(n)
	for b := 0; b < bootstrapIterations; b++ {
		var s float64
		for i := 0; i < n; i++ {
			s += vals[rng.Intn(n)]
		}
		means[b] = s / nf
	}
	sort.Float64s(means)
	lowIdx := int(math.Floor(0.025 * float64(bootstrapIterations)))
	highIdx := int(math.Floor(0.975 * float64(bootstrapIterations)))
	if highIdx >= bootstrapIterations {
		highIdx = bootstrapIterations - 1
	}
	return MetricCI{
		Mean:   roundTo(mean, 4),
		CILow:  roundTo(means[lowIdx], 4),
		CIHigh: roundTo(means[highIdx], 4),
	}
}

// unbiasedPassAtK computes 1 - C(n-c, k) / C(n, k) stably in log/product space.
func unbiasedPassAtK(n, c, k int) float64 {
	if n <= 0 || k <= 0 {
		return 0
	}
	if n-c < k {
		return 1.0
	}
	prod := 1.0
	for i := 0; i < k; i++ {
		prod *= float64(n-c-i) / float64(n-i)
	}
	return 1.0 - prod
}

// passPowKFormula computes (c/n)^k representing reliability across k independent attempts.
func passPowKFormula(n, c, k int) float64 {
	if n <= 0 || k <= 0 {
		return 0
	}
	return math.Pow(float64(c)/float64(n), float64(k))
}

func sliceMean(vals []float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	var s float64
	for _, v := range vals {
		s += v
	}
	return s / float64(len(vals))
}

func roundTo(v float64, decimals int) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	pow := math.Pow10(decimals)
	return math.Round(v*pow) / pow
}

func toSet(items []string) map[string]bool {
	if len(items) == 0 {
		return nil
	}
	m := make(map[string]bool, len(items))
	for _, s := range items {
		if s != "" {
			m[s] = true
		}
	}
	return m
}

func matchesAxesFilter(sum ir.TrialSummary, filters map[string]string) bool {
	for k, v := range filters {
		if v == "" || v == "all" {
			continue
		}
		if k == "job" {
			if sum.JobID != v {
				return false
			}
			continue
		}
		if sum.Axes[k] != v {
			return false
		}
	}
	return true
}

func sortAxesPreferred(axes []string) {
	prio := map[string]int{
		"model":       1,
		"harness":     2,
		"net_profile": 3,
		"context":     4,
		"toolset":     5,
		"mcp":         6,
		"prompt":      7,
		"benchmark":   8,
	}
	sort.Slice(axes, func(i, j int) bool {
		pi, pj := prio[axes[i]], prio[axes[j]]
		if pi == 0 {
			pi = 99
		}
		if pj == 0 {
			pj = 99
		}
		if pi != pj {
			return pi < pj
		}
		return axes[i] < axes[j]
	})
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
