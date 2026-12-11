package analytics

import (
	"fmt"
	"math"
	"math/rand"
	"sort"
	"strings"

	"github.com/prismtraj/prismtraj/internal/ir"
)

// GroupFilter selects a cohort of trials for A/B comparison.
type GroupFilter struct {
	Label     string            `json:"label,omitempty"`
	DatasetID string            `json:"dataset_id,omitempty"`
	JobID     string            `json:"job_id,omitempty"`
	GroupKey  string            `json:"group_key,omitempty"`
	Axes      map[string]string `json:"axes,omitempty"`
}

// ABCompareRequest is the payload for POST /api/v1/analytics/ab-compare.
type ABCompareRequest struct {
	DatasetIDs []string    `json:"dataset_ids,omitempty"`
	GroupA     GroupFilter `json:"group_a"`
	GroupB     GroupFilter `json:"group_b"`
}

// ABMetricRow holds paired statistics for one metric across Group A vs Group B.
type ABMetricRow struct {
	Key          string   `json:"key"`
	Label        string   `json:"label"`
	Unit         string   `json:"unit"`
	HigherBetter bool     `json:"higher_better"`
	MeanA        float64  `json:"mean_a"`
	CIALow       float64  `json:"ci_a_low"`
	CIAHigh      float64  `json:"ci_a_high"`
	MeanB        float64  `json:"mean_b"`
	CIBLow       float64  `json:"ci_b_low"`
	CIBHigh      float64  `json:"ci_b_high"`
	Delta        float64  `json:"delta"`
	DeltaPct     *float64 `json:"delta_pct,omitempty"`
	PValue       float64  `json:"p_value"`
	WilcoxonP    *float64 `json:"wilcoxon_p,omitempty"`
	TestName     string   `json:"test_name"`
	Significant  bool     `json:"significant"`
}

// DivergenceInfo identifies the first assistant turn where Trial A and Trial B diverged in tool choice.
type DivergenceInfo struct {
	Turn    int      `json:"turn"`
	MsgRefA string   `json:"msg_ref_a"`
	MsgRefB string   `json:"msg_ref_b"`
	ToolsA  []string `json:"tools_a"`
	ToolsB  []string `json:"tools_b"`
	Summary string   `json:"summary"`
}

// ABTaskPair represents one matched (A, B) trial pair for the same task and control axes.
type ABTaskPair struct {
	PairKey     string            `json:"pair_key"`
	TaskID      string            `json:"task_id"`
	ControlAxes map[string]string `json:"control_axes"`
	Quadrant    string            `json:"quadrant"` // both_pass | a_only | b_only | both_fail | evaluated
	TrialA      ir.TrialSummary   `json:"trial_a"`
	TrialB      ir.TrialSummary   `json:"trial_b"`
	DeltaScore  float64           `json:"delta_score"`
	DeltaCost   float64           `json:"delta_cost"`
	DeltaWallMS int64             `json:"delta_wall_ms"`
	DeltaTurns  int               `json:"delta_turns"`
	Divergence  *DivergenceInfo   `json:"divergence,omitempty"`
}

// FlipCounts tallies the 4 pass/fail outcome quadrants across matched pairs (plus non-binary evaluated pairs).
type FlipCounts struct {
	BothPass  int `json:"both_pass"`
	AOnly     int `json:"a_only"`
	BOnly     int `json:"b_only"`
	BothFail  int `json:"both_fail"`
	Evaluated int `json:"evaluated,omitempty"`
}

// ABCompareResponse is returned by POST /api/v1/analytics/ab-compare.
type ABCompareResponse struct {
	LabelA       string             `json:"label_a"`
	LabelB       string             `json:"label_b"`
	Currency     string             `json:"currency"`
	MatchedPairs int                `json:"matched_pairs"`
	UnmatchedA   int                `json:"unmatched_a"`
	UnmatchedB   int                `json:"unmatched_b"`
	PassAtKA     map[string]float64 `json:"pass_at_k_a,omitempty"`
	PassPowKA    map[string]float64 `json:"pass_pow_k_a,omitempty"`
	PassAtKB     map[string]float64 `json:"pass_at_k_b,omitempty"`
	PassPowKB    map[string]float64 `json:"pass_pow_k_b,omitempty"`
	Metrics      []ABMetricRow      `json:"metrics"`
	FlipCounts   FlipCounts         `json:"flip_counts"`
	Pairs        []ABTaskPair       `json:"pairs"`
}

// ComputeABCompare pairs trials from Group A and Group B on common task + control axes
// and computes exact McNemar, Paired Bootstrap, Wilcoxon Signed-Rank, and divergence turns.
func ComputeABCompare(records []*ir.TrialRecord, req ABCompareRequest) *ABCompareResponse {
	dsSet := toSet(req.DatasetIDs)

	var cohortA, cohortB []*ir.TrialRecord
	for _, rec := range records {
		if rec == nil || rec.IR == nil {
			continue
		}
		sum := rec.IR.Summary
		if len(dsSet) > 0 && !dsSet[sum.DatasetID] {
			continue
		}
		if matchesGroupFilter(sum, req.GroupA) {
			cohortA = append(cohortA, rec)
		}
		if matchesGroupFilter(sum, req.GroupB) {
			cohortB = append(cohortB, rec)
		}
	}

	labelA := describeGroupFilter(req.GroupA, "Group A")
	labelB := describeGroupFilter(req.GroupB, "Group B")

	// Determine which axes differ between Group A and Group B so we pair on all OTHER control axes.
	varyingAxes := findComparedAxes(req.GroupA, req.GroupB, cohortA, cohortB)

	mapA := map[string][]*ir.TrialRecord{}
	mapB := map[string][]*ir.TrialRecord{}
	controlByPair := map[string]map[string]string{}

	for _, rec := range cohortA {
		pk, ctrl := buildPairKey(rec.IR.Summary, varyingAxes)
		mapA[pk] = append(mapA[pk], rec)
		if _, ok := controlByPair[pk]; !ok {
			controlByPair[pk] = ctrl
		}
	}
	for _, rec := range cohortB {
		pk, ctrl := buildPairKey(rec.IR.Summary, varyingAxes)
		mapB[pk] = append(mapB[pk], rec)
		if _, ok := controlByPair[pk]; !ok {
			controlByPair[pk] = ctrl
		}
	}

	// Deterministic pair ordering
	var matchedKeys []string
	unmatchedA := 0
	for k, listA := range mapA {
		if _, ok := mapB[k]; ok {
			matchedKeys = append(matchedKeys, k)
		} else {
			unmatchedA += len(listA)
		}
	}
	unmatchedB := 0
	for k, listB := range mapB {
		if _, ok := mapA[k]; !ok {
			unmatchedB += len(listB)
		}
	}
	sort.Strings(matchedKeys)

	// Pair records 1-to-1 within each key (ordered by repeat_index, then trial ID)
	pairs := make([]ABTaskPair, 0, len(matchedKeys))
	var flip FlipCounts

	var passA, passB []float64
	var scoreA, scoreB []float64
	var costA, costB []float64
	var durA, durB []float64
	var turnsA, turnsB []float64
	var tokA, tokB []float64
	var cacheA, cacheB []float64
	var tpsA, tpsB []float64
	currency := ""

	for _, pk := range matchedKeys {
		listA := mapA[pk]
		listB := mapB[pk]
		sortByRepeat(listA)
		sortByRepeat(listB)

		nPair := len(listA)
		if len(listB) < nPair {
			nPair = len(listB)
		}
		if len(listA) > nPair {
			unmatchedA += len(listA) - nPair
		}
		if len(listB) > nPair {
			unmatchedB += len(listB) - nPair
		}

		for i := 0; i < nPair; i++ {
			ra, rb := listA[i], listB[i]
			sa, sb := ra.IR.Summary, rb.IR.Summary

			quad := "both_fail"
			if sa.DisplayStatus == ir.StatusEvaluated || sb.DisplayStatus == ir.StatusEvaluated {
				quad = "evaluated"
				flip.Evaluated++
			} else {
				pA := sa.DisplayStatus == ir.StatusPassed
				pB := sb.DisplayStatus == ir.StatusPassed
				switch {
				case pA && pB:
					quad = "both_pass"
					flip.BothPass++
				case pA && !pB:
					quad = "a_only"
					flip.AOnly++
				case !pA && pB:
					quad = "b_only"
					flip.BOnly++
				default:
					quad = "both_fail"
					flip.BothFail++
				}
				passA = append(passA, boolToPct(pA))
				passB = append(passB, boolToPct(pB))
			}

			scA := trialNumericScore(sa)
			scB := trialNumericScore(sb)
			cA := sa.Metrics.CostNative
			cB := sb.Metrics.CostNative
			if currency == "" && sa.Metrics.Currency != "" {
				currency = sa.Metrics.Currency
			}
			if currency == "" && sb.Metrics.Currency != "" {
				currency = sb.Metrics.Currency
			}

			scoreA = append(scoreA, scA)
			scoreB = append(scoreB, scB)
			costA = append(costA, cA)
			costB = append(costB, cB)
			durA = append(durA, float64(sa.Metrics.WallMS))
			durB = append(durB, float64(sb.Metrics.WallMS))
			turnsA = append(turnsA, float64(sa.Metrics.Turns))
			turnsB = append(turnsB, float64(sb.Metrics.Turns))
			tokA = append(tokA, float64(sa.Metrics.InputTokens+sa.Metrics.OutputTokens))
			tokB = append(tokB, float64(sb.Metrics.InputTokens+sb.Metrics.OutputTokens))
			cacheA = append(cacheA, sa.Metrics.CacheHitRate*100.0)
			cacheB = append(cacheB, sb.Metrics.CacheHitRate*100.0)
			if sa.Metrics.TPS > 0 && sb.Metrics.TPS > 0 {
				tpsA = append(tpsA, sa.Metrics.TPS)
				tpsB = append(tpsB, sb.Metrics.TPS)
			}

			pairKeyDisplay := pk
			if nPair > 1 {
				pairKeyDisplay = fmt.Sprintf("%s#r%d", pk, i)
			}

			pairs = append(pairs, ABTaskPair{
				PairKey:     pairKeyDisplay,
				TaskID:      sa.TaskID,
				ControlAxes: controlByPair[pk],
				Quadrant:    quad,
				TrialA:      sa,
				TrialB:      sb,
				DeltaScore:  roundTo(scB-scA, 4),
				DeltaCost:   roundTo(cB-cA, 6),
				DeltaWallMS: sb.Metrics.WallMS - sa.Metrics.WallMS,
				DeltaTurns:  sb.Metrics.Turns - sa.Metrics.Turns,
				Divergence:  detectDivergence(ra, rb),
			})
		}
	}

	if currency == "" {
		currency = "USD"
	}

	// Build paired statistical metric rows
	metrics := make([]ABMetricRow, 0, 8)
	if len(passA) > 0 {
		metrics = append(metrics, buildPassRateRow(passA, passB, flip.AOnly, flip.BOnly))
	}
	metrics = append(metrics,
		buildContinuousRow("score", "Avg Score", "", true, scoreA, scoreB, 101, 4),
		buildContinuousRow("cost", "Avg Cost", "$", false, costA, costB, 102, 6),
		buildContinuousRow("duration", "Avg Duration", "ms", false, durA, durB, 103, 1),
		buildContinuousRow("turns", "Avg Turns", "", false, turnsA, turnsB, 104, 2),
		buildContinuousRow("tokens", "Avg Tokens", "tok", false, tokA, tokB, 105, 0),
		buildContinuousRow("cache_hit", "KV Cache Hit", "%", true, cacheA, cacheB, 106, 2),
	)
	if len(tpsA) > 0 {
		metrics = append(metrics, buildContinuousRow("tps", "Throughput (TPS)", "tok/s", true, tpsA, tpsB, 107, 1))
	}

	// Compute Pass@k / Pass^k for Group A & Group B if repeats >= 2 exist
	passAtKA, passPowKA := computeCohortPassK(cohortA)
	passAtKB, passPowKB := computeCohortPassK(cohortB)

	return &ABCompareResponse{
		LabelA:       labelA,
		LabelB:       labelB,
		Currency:     currency,
		MatchedPairs: len(pairs),
		UnmatchedA:   unmatchedA,
		UnmatchedB:   unmatchedB,
		PassAtKA:     passAtKA,
		PassPowKA:    passPowKA,
		PassAtKB:     passAtKB,
		PassPowKB:    passPowKB,
		Metrics:      metrics,
		FlipCounts:   flip,
		Pairs:        pairs,
	}
}

func buildPassRateRow(a, b []float64, aOnly, bOnly int) ABMetricRow {
	ciA := BootstrapMeanCI(a, 100)
	ciB := BootstrapMeanCI(b, 200)
	delta := roundTo(ciB.Mean-ciA.Mean, 2)
	p := ExactMcNemarPValue(aOnly, bOnly)
	var deltaPct *float64
	if ciA.Mean > 0 {
		dp := roundTo(((ciB.Mean-ciA.Mean)/ciA.Mean)*100.0, 2)
		deltaPct = &dp
	}
	return ABMetricRow{
		Key:          "pass_rate",
		Label:        "Pass Rate",
		Unit:         "%",
		HigherBetter: true,
		MeanA:        roundTo(ciA.Mean, 2),
		CIALow:       roundTo(ciA.CILow, 2),
		CIAHigh:      roundTo(ciA.CIHigh, 2),
		MeanB:        roundTo(ciB.Mean, 2),
		CIBLow:       roundTo(ciB.CILow, 2),
		CIBHigh:      roundTo(ciB.CIHigh, 2),
		Delta:        delta,
		DeltaPct:     deltaPct,
		PValue:       roundTo(p, 5),
		TestName:     "Exact McNemar",
		Significant:  p < 0.05,
	}
}

func buildContinuousRow(key, label, unit string, higherBetter bool, a, b []float64, seed int64, decimals int) ABMetricRow {
	ciA := BootstrapMeanCI(a, seed)
	ciB := BootstrapMeanCI(b, seed+1000)
	diffs := make([]float64, len(a))
	for i := range a {
		diffs[i] = b[i] - a[i]
	}
	pBoot := PairedBootstrapPValue(diffs, seed+2000)
	pWilc := roundTo(WilcoxonSignedRankPValue(diffs), 5)

	delta := roundTo(ciB.Mean-ciA.Mean, decimals)
	var deltaPct *float64
	if math.Abs(ciA.Mean) > 1e-12 {
		dp := roundTo(((ciB.Mean-ciA.Mean)/math.Abs(ciA.Mean))*100.0, 2)
		deltaPct = &dp
	}
	return ABMetricRow{
		Key:          key,
		Label:        label,
		Unit:         unit,
		HigherBetter: higherBetter,
		MeanA:        roundTo(ciA.Mean, decimals),
		CIALow:       roundTo(ciA.CILow, decimals),
		CIAHigh:      roundTo(ciA.CIHigh, decimals),
		MeanB:        roundTo(ciB.Mean, decimals),
		CIBLow:       roundTo(ciB.CILow, decimals),
		CIBHigh:      roundTo(ciB.CIHigh, decimals),
		Delta:        delta,
		DeltaPct:     deltaPct,
		PValue:       roundTo(pBoot, 5),
		WilcoxonP:    &pWilc,
		TestName:     "Paired Bootstrap",
		Significant:  pBoot < 0.05,
	}
}

// ExactMcNemarPValue computes the exact two-sided binomial p-value for discordant pairs (b, c).
func ExactMcNemarPValue(b, c int) float64 {
	n := b + c
	if n == 0 {
		return 1.0
	}
	kMax := b
	if c < kMax {
		kMax = c
	}
	logN, _ := math.Lgamma(float64(n + 1))
	logHalf := math.Log(0.5)
	var tail float64
	for k := 0; k <= kMax; k++ {
		logK, _ := math.Lgamma(float64(k + 1))
		logNK, _ := math.Lgamma(float64(n - k + 1))
		logProb := logN - logK - logNK + float64(n)*logHalf
		tail += math.Exp(logProb)
	}
	p := 2.0 * tail
	if p > 1.0 {
		p = 1.0
	}
	return p
}

// PairedBootstrapPValue computes a deterministic two-sided paired bootstrap p-value under H0: E[d] = 0.
func PairedBootstrapPValue(diffs []float64, seed int64) float64 {
	n := len(diffs)
	if n == 0 {
		return 1.0
	}
	obsMean := sliceMean(diffs)
	if math.Abs(obsMean) <= 1e-12 {
		return 1.0
	}
	// Check variance
	allSame := true
	for _, d := range diffs[1:] {
		if math.Abs(d-diffs[0]) > 1e-12 {
			allSame = false
			break
		}
	}
	if allSame {
		// Every single pair moved in the exact same non-zero direction.
		if n == 1 {
			return 1.0
		}
		// Exact sign-test upper bound 2 * 0.5^n
		p := math.Pow(0.5, float64(n-1))
		if p > 1.0 {
			p = 1.0
		}
		return p
	}

	centered := make([]float64, n)
	for i, d := range diffs {
		centered[i] = d - obsMean
	}
	absObs := math.Abs(obsMean)
	rng := rand.New(rand.NewSource(seed))
	nf := float64(n)
	extreme := 0
	for b := 0; b < bootstrapIterations; b++ {
		var s float64
		for i := 0; i < n; i++ {
			s += centered[rng.Intn(n)]
		}
		if math.Abs(s/nf) >= absObs-1e-12 {
			extreme++
		}
	}
	return float64(extreme+1) / float64(bootstrapIterations+1)
}

// WilcoxonSignedRankPValue computes the two-sided Wilcoxon signed-rank test p-value.
func WilcoxonSignedRankPValue(diffs []float64) float64 {
	type item struct {
		abs  float64
		sign int
	}
	var items []item
	for _, d := range diffs {
		if math.Abs(d) <= 1e-12 {
			continue
		}
		s := 1
		if d < 0 {
			s = -1
		}
		items = append(items, item{abs: math.Abs(d), sign: s})
	}
	n := len(items)
	if n == 0 {
		return 1.0
	}
	sort.Slice(items, func(i, j int) bool { return items[i].abs < items[j].abs })

	// Assign average ranks for ties & track tie correction sum(t^3 - t).
	ranks := make([]float64, n)
	var tieCorrection float64
	hasTies := false
	for i := 0; i < n; {
		j := i + 1
		for j < n && math.Abs(items[j].abs-items[i].abs) <= 1e-12 {
			j++
		}
		count := j - i
		if count > 1 {
			hasTies = true
			tf := float64(count)
			tieCorrection += tf*tf*tf - tf
		}
		avgRank := float64(i+1+j) / 2.0
		for k := i; k < j; k++ {
			ranks[k] = avgRank
		}
		i = j
	}

	var wPlus, wMinus float64
	for i, it := range items {
		if it.sign > 0 {
			wPlus += ranks[i]
		} else {
			wMinus += ranks[i]
		}
	}
	w := math.Min(wPlus, wMinus)

	// Exact DP for small n <= 20 without ties.
	if n <= 20 && !hasTies {
		maxSum := n * (n + 1) / 2
		dp := make([]int64, maxSum+1)
		dp[0] = 1
		for r := 1; r <= n; r++ {
			for s := maxSum; s >= r; s-- {
				dp[s] += dp[s-r]
			}
		}
		wInt := int(math.Floor(w + 1e-9))
		var tail int64
		for s := 0; s <= wInt && s <= maxSum; s++ {
			tail += dp[s]
		}
		total := math.Exp2(float64(n))
		p := 2.0 * float64(tail) / total
		if p > 1.0 {
			p = 1.0
		}
		return p
	}

	// Normal approximation with tie & continuity correction.
	nf := float64(n)
	mean := nf * (nf + 1.0) / 4.0
	variance := (nf*(nf+1.0)*(2.0*nf+1.0) - 0.5*tieCorrection) / 24.0
	if variance <= 0 {
		return 1.0
	}
	z := (math.Abs(w-mean) - 0.5) / math.Sqrt(variance)
	if z < 0 {
		z = 0
	}
	p := math.Erfc(z / math.Sqrt2)
	if p > 1.0 {
		p = 1.0
	}
	return p
}

func matchesGroupFilter(sum ir.TrialSummary, f GroupFilter) bool {
	if f.DatasetID != "" && sum.DatasetID != f.DatasetID {
		return false
	}
	if f.JobID != "" && sum.JobID != f.JobID {
		return false
	}
	if f.GroupKey != "" && sum.GroupKey != f.GroupKey {
		return false
	}
	for k, v := range f.Axes {
		if v == "" || v == "all" {
			continue
		}
		if sum.Axes[k] != v {
			return false
		}
	}
	return true
}

func describeGroupFilter(f GroupFilter, fallback string) string {
	if strings.TrimSpace(f.Label) != "" {
		return strings.TrimSpace(f.Label)
	}
	if len(f.Axes) > 0 {
		keys := make([]string, 0, len(f.Axes))
		for k, v := range f.Axes {
			if v != "" && v != "all" {
				keys = append(keys, k)
			}
		}
		sortAxesPreferred(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, f.Axes[k])
		}
		if len(parts) > 0 {
			return strings.Join(parts, " · ")
		}
	}
	if f.GroupKey != "" {
		return f.GroupKey
	}
	if f.JobID != "" {
		return f.JobID
	}
	return fallback
}

func findComparedAxes(fa, fb GroupFilter, cohortA, cohortB []*ir.TrialRecord) map[string]bool {
	diff := map[string]bool{}
	allKeys := map[string]bool{}
	for k := range fa.Axes {
		allKeys[k] = true
	}
	for k := range fb.Axes {
		allKeys[k] = true
	}
	for k := range allKeys {
		va := fa.Axes[k]
		vb := fb.Axes[k]
		if va != vb {
			diff[k] = true
		}
	}
	// If group_key was used instead of explicit axes, detect axes whose single value differs between A and B.
	if len(diff) == 0 && len(cohortA) > 0 && len(cohortB) > 0 {
		aVals := cohortAxisUniqueValues(cohortA)
		bVals := cohortAxisUniqueValues(cohortB)
		for k, setA := range aVals {
			if k == "benchmark" || k == "task" {
				continue
			}
			setB := bVals[k]
			if len(setA) == 1 && len(setB) == 1 && firstKey(setA) != firstKey(setB) {
				diff[k] = true
			}
		}
	}
	return diff
}

func cohortAxisUniqueValues(recs []*ir.TrialRecord) map[string]map[string]bool {
	out := map[string]map[string]bool{}
	for _, r := range recs {
		for k, v := range r.IR.Summary.Axes {
			if out[k] == nil {
				out[k] = map[string]bool{}
			}
			out[k][v] = true
		}
	}
	return out
}

func firstKey(m map[string]bool) string {
	for k := range m {
		return k
	}
	return ""
}

func buildPairKey(sum ir.TrialSummary, comparedAxes map[string]bool) (string, map[string]string) {
	ctrl := map[string]string{}
	var keys []string
	for k, v := range sum.Axes {
		if comparedAxes[k] || k == "benchmark" || k == "task" {
			continue
		}
		ctrl[k] = v
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := []string{"task=" + sum.TaskID}
	for _, k := range keys {
		parts = append(parts, k+"="+ctrl[k])
	}
	return strings.Join(parts, "|"), ctrl
}

func sortByRepeat(recs []*ir.TrialRecord) {
	sort.SliceStable(recs, func(i, j int) bool {
		if recs[i].IR.Summary.RepeatIndex != recs[j].IR.Summary.RepeatIndex {
			return recs[i].IR.Summary.RepeatIndex < recs[j].IR.Summary.RepeatIndex
		}
		return recs[i].IR.Summary.ID < recs[j].IR.Summary.ID
	})
}

func trialNumericScore(sum ir.TrialSummary) float64 {
	if sum.Score != nil {
		return *sum.Score
	}
	if sum.DisplayStatus == ir.StatusPassed {
		return 1.0
	}
	return 0.0
}

func boolToPct(b bool) float64 {
	if b {
		return 100.0
	}
	return 0.0
}

func computeCohortPassK(recs []*ir.TrialRecord) (map[string]float64, map[string]float64) {
	type taskOutcome struct{ n, c int }
	byTask := map[string]*taskOutcome{}
	maxRepeats := 0
	for _, rec := range recs {
		sum := rec.IR.Summary
		if sum.DisplayStatus != ir.StatusPassed && sum.DisplayStatus != ir.StatusFailed && sum.DisplayStatus != ir.StatusAbandoned {
			continue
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
		if sum.DisplayStatus == ir.StatusPassed {
			to.c++
		}
		if to.n > maxRepeats {
			maxRepeats = to.n
		}
	}
	if maxRepeats < 2 {
		return nil, nil
	}
	passAtK := map[string]float64{}
	passPowK := map[string]float64{}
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
	return passAtK, passPowK
}

type assistantTurnSig struct {
	ref   string
	tools []string
}

// NormalizeSemanticAction maps harness-specific tool names (e.g. Bash vs exec_command vs run_command)
// to harness-agnostic semantic action signatures so cross-harness A/B divergence stays meaningful.
func NormalizeSemanticAction(b ir.ContentBlock) string {
	name := strings.TrimSpace(b.ToolName)
	if name == "" {
		return ""
	}
	low := strings.ToLower(name)
	switch low {
	case "bash", "exec_command", "shell", "shell_command", "run_command", "command_exec", "terminal", "write_stdin":
		cmd := ExtractShellCommand(b.ToolInput, b.ToolInputRaw)
		if cmd != "" {
			if parsed := ParseShellCommands(cmd).Commands; len(parsed) > 0 {
				for _, p := range parsed {
					if !p.IsGlue {
						return "shell:" + p.Command
					}
				}
				return "shell:" + parsed[0].Command
			}
		}
		return "shell"
	case "read", "read_file", "view_file", "cat":
		return "read"
	case "write", "write_file", "write_to_file", "create_file":
		return "write"
	case "edit", "edit_file", "replace_file_content", "multi_replace_file_content", "apply_patch", "str_replace_editor":
		return "edit"
	case "grep", "grep_search", "glob", "find_by_name", "rg", "search_files":
		return "search"
	case "websearch", "web_search", "search_web", "webfetch", "fetch_url":
		return "web"
	case "task", "agent", "invoke_subagent", "subagent":
		return "subagent"
	default:
		return low
	}
}

func extractShellCmdString(b ir.ContentBlock) string {
	if m, ok := b.ToolInput.(map[string]any); ok {
		for _, k := range []string{"command", "CommandLine", "cmd", "script"} {
			if s, ok := m[k].(string); ok && strings.TrimSpace(s) != "" {
				return s
			}
		}
	}
	return ""
}

func extractMainAssistantTurns(rec *ir.TrialRecord) []assistantTurnSig {
	if rec == nil || rec.IR == nil || len(rec.IR.Conversations) == 0 {
		return nil
	}
	mainConv := rec.IR.Conversations[0]
	var out []assistantTurnSig
	for _, seg := range mainConv.Segments {
		for _, m := range seg.Messages {
			if m.Role != "assistant" {
				continue
			}
			var tools []string
			for _, b := range m.Blocks {
				if b.Type == "tool_use" && b.ToolName != "" {
					tools = append(tools, NormalizeSemanticAction(b))
				}
			}
			out = append(out, assistantTurnSig{ref: m.Ref, tools: tools})
		}
	}
	return out
}

func detectDivergence(recA, recB *ir.TrialRecord) *DivergenceInfo {
	turnsA := extractMainAssistantTurns(recA)
	turnsB := extractMainAssistantTurns(recB)
	limit := len(turnsA)
	if len(turnsB) > limit {
		limit = len(turnsB)
	}
	for i := 0; i < limit; i++ {
		var ta, tb []string
		var refA, refB string
		if i < len(turnsA) {
			ta = turnsA[i].tools
			refA = turnsA[i].ref
		}
		if i < len(turnsB) {
			tb = turnsB[i].tools
			refB = turnsB[i].ref
		}
		if !sameStringSlice(ta, tb) {
			descA := formatToolsBrief(ta, i >= len(turnsA))
			descB := formatToolsBrief(tb, i >= len(turnsB))
			if ta == nil {
				ta = []string{}
			}
			if tb == nil {
				tb = []string{}
			}
			return &DivergenceInfo{
				Turn:    i + 1,
				MsgRefA: refA,
				MsgRefB: refB,
				ToolsA:  ta,
				ToolsB:  tb,
				Summary: fmt.Sprintf("T%d: %s vs %s", i+1, descA, descB),
			}
		}
	}
	return nil
}

func sameStringSlice(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func formatToolsBrief(tools []string, ended bool) string {
	if ended {
		return "已结束"
	}
	if len(tools) == 0 {
		return "文本回复"
	}
	if len(tools) > 2 {
		return strings.Join(tools[:2], "+") + fmt.Sprintf("+%d", len(tools)-2)
	}
	return strings.Join(tools, "+")
}
