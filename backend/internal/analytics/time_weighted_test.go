package analytics

import (
	"math"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func dur(s float64) float64 { return s }

func intPtr(v int) *int         { return &v }
func f64Ptr(v float64) *float64 { return &v }

func th(lossPct, jitterMs float64) *Thresholds {
	return &Thresholds{
		LossPct:     lossPct,
		BadLossPct:  lossPct * 2,
		JitterMs:    jitterMs,
		BadJitterMs: jitterMs * 2,
		SuccessPct:  80,
	}
}

// caps30 uses a 30 s UP interval (cap = 33 s) and same for FLICKERING;
// DOWN cap = 60 s.  All deterministic — no random jitter.
var caps30 = CapsFromConfig(30, 30, 60)

// ---------------------------------------------------------------------------
// §2.3 — Empty range (no samples): all time is NO_DATA
// ---------------------------------------------------------------------------

func TestAnalyze_EmptyRange_ZeroDuration(t *testing.T) {
	t.Parallel()
	base := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	agg := Analyze(nil, caps30, base, base) // rangeEnd == rangeStart
	if agg.ObservedSeconds != 0 || agg.NoDataSeconds != 0 {
		t.Errorf("zero-duration range: got obs=%.1f nd=%.1f, want 0,0",
			agg.ObservedSeconds, agg.NoDataSeconds)
	}
	if agg.SampleCount != 0 {
		t.Errorf("SampleCount = %d, want 0", agg.SampleCount)
	}
}

func TestAnalyze_EmptyRange_NoSamples(t *testing.T) {
	t.Parallel()
	base := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	end := base.Add(3600 * time.Second)
	agg := Analyze(nil, caps30, base, end)

	if agg.ObservedSeconds != 0 {
		t.Errorf("ObservedSeconds = %.1f, want 0", agg.ObservedSeconds)
	}
	if want := 3600.0; agg.NoDataSeconds != want {
		t.Errorf("NoDataSeconds = %.1f, want %.1f", agg.NoDataSeconds, want)
	}
	if agg.SampleCount != 0 {
		t.Errorf("SampleCount = %d, want 0", agg.SampleCount)
	}
	if agg.AvgLatencyMs != nil {
		t.Error("AvgLatencyMs should be nil for empty range")
	}
	if agg.BreachCount != nil {
		t.Error("BreachCount should be nil for empty range (no thresholds)")
	}
}

// ---------------------------------------------------------------------------
// Single sample — final sample with no successor
// ---------------------------------------------------------------------------

func TestAnalyze_SingleSample_CappedAtMaxUp(t *testing.T) {
	t.Parallel()
	// cap = 30 × 1.1 = 33 s
	base := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	end := base.Add(300 * time.Second)
	lat := 5
	samples := []Sample{
		{At: base, Status: "UP", LatencyMs: &lat},
	}
	agg := Analyze(samples, caps30, base, end)

	if agg.SampleCount != 1 {
		t.Fatalf("SampleCount = %d, want 1", agg.SampleCount)
	}
	wantObs := 33.0
	if agg.ObservedSeconds != wantObs {
		t.Errorf("ObservedSeconds = %.1f, want %.1f", agg.ObservedSeconds, wantObs)
	}
	wantND := 300.0 - wantObs
	if agg.NoDataSeconds != wantND {
		t.Errorf("NoDataSeconds = %.1f, want %.1f", agg.NoDataSeconds, wantND)
	}
	if agg.UpSeconds != wantObs {
		t.Errorf("UpSeconds = %.1f, want %.1f", agg.UpSeconds, wantObs)
	}
	if agg.AvgLatencyMs == nil || *agg.AvgLatencyMs != 5.0 {
		t.Errorf("AvgLatencyMs = %v, want 5.0", agg.AvgLatencyMs)
	}
	if agg.FirstSample == nil || !agg.FirstSample.Equal(base) {
		t.Errorf("FirstSample = %v, want %v", agg.FirstSample, base)
	}
	if agg.LastSample == nil || !agg.LastSample.Equal(base) {
		t.Errorf("LastSample = %v, want %v", agg.LastSample, base)
	}
}

func TestAnalyze_SingleSample_LastInRange_CappedByRangeEnd(t *testing.T) {
	t.Parallel()
	// Range is only 10 s; cap would be 33 s, but range_end wins.
	base := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	end := base.Add(10 * time.Second)
	samples := []Sample{{At: base, Status: "UP"}}
	agg := Analyze(samples, caps30, base, end)

	if agg.ObservedSeconds != 10.0 {
		t.Errorf("ObservedSeconds = %.1f, want 10.0", agg.ObservedSeconds)
	}
	if agg.NoDataSeconds != 0 {
		t.Errorf("NoDataSeconds = %.1f, want 0", agg.NoDataSeconds)
	}
}

// ---------------------------------------------------------------------------
// Adaptive UP / FLICKERING / DOWN cadence
// ---------------------------------------------------------------------------

func TestAnalyze_AdaptiveCadence_ThreeStatuses(t *testing.T) {
	t.Parallel()
	// caps: UP cap=33s, FLICK cap=33s, DOWN cap=60s
	base := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	// place samples close enough that all are within cap → no NO_DATA between them
	s := func(offset int, status string) Sample {
		return Sample{At: base.Add(time.Duration(offset) * time.Second), Status: status}
	}
	// UP at 0s, FLICKERING at 30s, DOWN at 60s; range ends at 120s
	samples := []Sample{s(0, "UP"), s(30, "FLICKERING"), s(60, "DOWN")}
	end := base.Add(120 * time.Second)

	agg := Analyze(samples, caps30, base, end)

	// Sample 0 (UP,  T+0):    gap to next = 30s < cap 33s → observedEnd = T+30
	// Sample 1 (FLICK,T+30):  gap to next = 30s < cap 33s → observedEnd = T+60
	// Sample 2 (DOWN, T+60):  last sample, cap=60s → capEnd=T+120 == rangeEnd → observedEnd = T+120
	// NO_DATA: none between samples; none after
	wantObs := 30.0 + 30.0 + 60.0
	if agg.ObservedSeconds != wantObs {
		t.Errorf("ObservedSeconds = %.1f, want %.1f", agg.ObservedSeconds, wantObs)
	}
	if agg.NoDataSeconds != 0 {
		t.Errorf("NoDataSeconds = %.1f, want 0", agg.NoDataSeconds)
	}
	if agg.UpSeconds != 30.0 {
		t.Errorf("UpSeconds = %.1f, want 30.0", agg.UpSeconds)
	}
	if agg.FlickerSeconds != 30.0 {
		t.Errorf("FlickerSeconds = %.1f, want 30.0", agg.FlickerSeconds)
	}
	if agg.DownSeconds != 60.0 {
		t.Errorf("DownSeconds = %.1f, want 60.0", agg.DownSeconds)
	}
	if agg.SampleCount != 3 {
		t.Errorf("SampleCount = %d, want 3", agg.SampleCount)
	}
}

func TestAnalyze_LongGap_ProducesNoData(t *testing.T) {
	t.Parallel()
	// caps30: UP cap = 33s
	// Two UP samples 200s apart → each owns 33s, 134s gap is NO_DATA
	base := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	end := base.Add(400 * time.Second)
	samples := []Sample{
		{At: base, Status: "UP"},
		{At: base.Add(200 * time.Second), Status: "UP"},
	}
	agg := Analyze(samples, caps30, base, end)

	// Sample 0: capEnd=T+33, nextAt=T+200 → obs=33s; NO_DATA T+33..T+200 = 167s
	// Sample 1: capEnd=T+233, rangeEnd=T+400 → obs=33s; NO_DATA T+233..T+400 = 167s
	wantObs := 66.0
	wantND := 400.0 - 66.0
	if agg.ObservedSeconds != wantObs {
		t.Errorf("ObservedSeconds = %.1f, want %.1f", agg.ObservedSeconds, wantObs)
	}
	if agg.NoDataSeconds != wantND {
		t.Errorf("NoDataSeconds = %.1f, want %.1f", agg.NoDataSeconds, wantND)
	}
}

func TestAnalyze_DownCap_LargerThanUpCap(t *testing.T) {
	t.Parallel()
	// DOWN cap = 60s, UP cap = 33s
	// DOWN sample at T+0 with next sample at T+50 < 60 → owns full 50s
	base := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	end := base.Add(100 * time.Second)
	samples := []Sample{
		{At: base, Status: "DOWN"},
		{At: base.Add(50 * time.Second), Status: "UP"},
	}
	agg := Analyze(samples, caps30, base, end)

	// DOWN sample: capEnd=T+60, nextAt=T+50 → observedEnd=T+50 (min)
	// UP sample: last, capEnd=T+50+33=T+83, rangeEnd=T+100 → observedEnd=T+83
	if agg.DownSeconds != 50.0 {
		t.Errorf("DownSeconds = %.1f, want 50.0", agg.DownSeconds)
	}
	wantUpSecs := 33.0
	if agg.UpSeconds != wantUpSecs {
		t.Errorf("UpSeconds = %.1f, want %.1f", agg.UpSeconds, wantUpSecs)
	}
	wantND := 100.0 - 50.0 - 33.0
	if agg.NoDataSeconds != wantND {
		t.Errorf("NoDataSeconds = %.1f, want %.1f", agg.NoDataSeconds, wantND)
	}
}

// ---------------------------------------------------------------------------
// Duplicate and out-of-order timestamps
// ---------------------------------------------------------------------------

func TestFilterSort_DuplicateTimestamps_KeepsFirst(t *testing.T) {
	t.Parallel()
	base := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	lat1, lat2 := 10, 20
	samples := []Sample{
		{At: base, Status: "UP", LatencyMs: &lat1},
		{At: base, Status: "DOWN", LatencyMs: &lat2}, // duplicate — should be discarded
	}
	end := base.Add(100 * time.Second)
	agg := Analyze(samples, caps30, base, end)

	if agg.SampleCount != 1 {
		t.Fatalf("SampleCount = %d, want 1 (duplicate removed)", agg.SampleCount)
	}
	if agg.UpSeconds == 0 {
		t.Error("first sample (UP) should be kept")
	}
	if agg.DownSeconds != 0 {
		t.Error("second duplicate sample (DOWN) should be discarded")
	}
	if agg.AvgLatencyMs == nil || *agg.AvgLatencyMs != 10.0 {
		t.Errorf("AvgLatencyMs = %v, want 10.0 (first sample kept)", agg.AvgLatencyMs)
	}
}

func TestFilterSort_OutOfOrder_SortedCorrectly(t *testing.T) {
	t.Parallel()
	base := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	// Provide samples in reverse order; result should be same as sorted order.
	samples := []Sample{
		{At: base.Add(60 * time.Second), Status: "DOWN"},
		{At: base.Add(30 * time.Second), Status: "FLICKERING"},
		{At: base, Status: "UP"},
	}
	end := base.Add(90 * time.Second)
	agg := Analyze(samples, caps30, base, end)

	// Sorted order: UP@T+0, FLICK@T+30, DOWN@T+60
	// UP owns T+0..T+30 (next sample); FLICK owns T+30..T+60; DOWN owns T+60..T+90 (rangeEnd)
	if agg.UpSeconds != 30.0 {
		t.Errorf("UpSeconds = %.1f, want 30.0", agg.UpSeconds)
	}
	if agg.FlickerSeconds != 30.0 {
		t.Errorf("FlickerSeconds = %.1f, want 30.0", agg.FlickerSeconds)
	}
	if agg.DownSeconds != 30.0 {
		t.Errorf("DownSeconds = %.1f, want 30.0", agg.DownSeconds)
	}
}

// ---------------------------------------------------------------------------
// Null metrics and quality edge cases
// ---------------------------------------------------------------------------

func TestAnalyze_NilMetrics_ProduceNilStats(t *testing.T) {
	t.Parallel()
	base := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	end := base.Add(100 * time.Second)
	// Sample with nil latency, loss, jitter
	samples := []Sample{{At: base, Status: "UP"}}
	agg := Analyze(samples, caps30, base, end)

	if agg.AvgLatencyMs != nil {
		t.Errorf("AvgLatencyMs should be nil, got %v", *agg.AvgLatencyMs)
	}
	if agg.AvgLossPct != nil {
		t.Errorf("AvgLossPct should be nil")
	}
	if agg.AvgJitterMs != nil {
		t.Errorf("AvgJitterMs should be nil")
	}
}

func TestAnalyze_ZeroLatency_Excluded(t *testing.T) {
	t.Parallel()
	// §11: LatencyMs == 0 must be excluded from latency stats
	base := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	end := base.Add(100 * time.Second)
	zero := 0
	samples := []Sample{{At: base, Status: "UP", LatencyMs: &zero}}
	agg := Analyze(samples, caps30, base, end)

	if agg.AvgLatencyMs != nil {
		t.Errorf("AvgLatencyMs should be nil when only 0-ms latencies present, got %.1f", *agg.AvgLatencyMs)
	}
}

func TestAnalyze_EmptyQuality_TreatedAsGood(t *testing.T) {
	t.Parallel()
	// §5: empty quality string → GOOD
	base := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	end := base.Add(100 * time.Second)
	samples := []Sample{{At: base, Status: "UP", Quality: ""}}
	agg := Analyze(samples, caps30, base, end)

	if agg.DegradedSeconds != 0 || agg.BadSeconds != 0 {
		t.Errorf("empty quality should count as GOOD, got deg=%.1f bad=%.1f",
			agg.DegradedSeconds, agg.BadSeconds)
	}
	if agg.GoodSeconds == 0 {
		t.Error("GoodSeconds should be non-zero for empty-quality sample")
	}
}

// ---------------------------------------------------------------------------
// Threshold breach metrics
// ---------------------------------------------------------------------------

func TestAnalyze_UnknownThresholds_BreachMetricsNil(t *testing.T) {
	t.Parallel()
	// §13: all samples with nil Thresholds → breach metrics must stay nil
	base := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	end := base.Add(100 * time.Second)
	loss := 50.0
	samples := []Sample{{At: base, Status: "UP", LossPct: &loss, Thresholds: nil}}
	agg := Analyze(samples, caps30, base, end)

	if agg.BreachCount != nil {
		t.Errorf("BreachCount should be nil when all thresholds unknown, got %d", *agg.BreachCount)
	}
	if agg.BreachDuration != nil {
		t.Errorf("BreachDuration should be nil when all thresholds unknown")
	}
}

func TestAnalyze_KnownThresholds_BreachCounted(t *testing.T) {
	t.Parallel()
	base := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	end := base.Add(90 * time.Second)
	highLoss := 60.0 // exceeds 20% threshold → breach
	lowLoss := 5.0   // below 20% threshold → no breach
	samples := []Sample{
		{At: base, Status: "UP", LossPct: &highLoss, Thresholds: th(20, 50)},
		{At: base.Add(30 * time.Second), Status: "UP", LossPct: &lowLoss, Thresholds: th(20, 50)},
		{At: base.Add(60 * time.Second), Status: "UP", LossPct: &highLoss, Thresholds: th(20, 50)},
	}
	agg := Analyze(samples, caps30, base, end)

	if agg.BreachCount == nil {
		t.Fatal("BreachCount should not be nil when thresholds are known")
	}
	if *agg.BreachCount != 2 {
		t.Errorf("BreachCount = %d, want 2", *agg.BreachCount)
	}
	// BreachDuration: samples 0 and 2 each own 30s
	if agg.BreachDuration == nil || *agg.BreachDuration != 60.0 {
		t.Errorf("BreachDuration = %v, want 60.0", agg.BreachDuration)
	}
}

// ---------------------------------------------------------------------------
// Latency percentiles
// ---------------------------------------------------------------------------

func TestAnalyze_Latency_P50P95Max(t *testing.T) {
	t.Parallel()
	base := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	// 10 UP samples, each 30s apart, latencies 10,20,...,100
	// caps: UP cap=33s, so each sample owns 30s (gap to next < cap)
	var samples []Sample
	for i := 0; i < 10; i++ {
		lat := (i + 1) * 10
		samples = append(samples, Sample{
			At:        base.Add(time.Duration(i*30) * time.Second),
			Status:    "UP",
			LatencyMs: intPtr(lat),
		})
	}
	end := base.Add(300*time.Second + 33*time.Second)
	agg := Analyze(samples, caps30, base, end)

	if agg.AvgLatencyMs == nil || *agg.AvgLatencyMs != 55.0 {
		t.Errorf("AvgLatencyMs = %v, want 55.0", agg.AvgLatencyMs)
	}
	// Sorted latencies: 10,20,30,40,50,60,70,80,90,100
	// P50 nearest-rank: ceil(0.5×10)-1 = 4 → 50
	if agg.P50LatencyMs == nil || *agg.P50LatencyMs != 50 {
		t.Errorf("P50LatencyMs = %v, want 50", agg.P50LatencyMs)
	}
	// P95 nearest-rank: ceil(0.95×10)-1 = 9 → 100
	if agg.P95LatencyMs == nil || *agg.P95LatencyMs != 100 {
		t.Errorf("P95LatencyMs = %v, want 100", agg.P95LatencyMs)
	}
	if agg.MaxLatencyMs == nil || *agg.MaxLatencyMs != 100 {
		t.Errorf("MaxLatencyMs = %v, want 100", agg.MaxLatencyMs)
	}
}

// ---------------------------------------------------------------------------
// §5 invariant: status seconds sum == observed seconds
// ---------------------------------------------------------------------------

func TestAnalyze_StatusSum_EqualsObserved(t *testing.T) {
	t.Parallel()
	base := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	end := base.Add(600 * time.Second)
	samples := []Sample{
		{At: base, Status: "UP"},
		{At: base.Add(30 * time.Second), Status: "FLICKERING"},
		{At: base.Add(60 * time.Second), Status: "DOWN"},
		{At: base.Add(120 * time.Second), Status: "UNKNOWN"},
		{At: base.Add(180 * time.Second), Status: "UP"},
	}
	agg := Analyze(samples, caps30, base, end)

	statusSum := agg.UpSeconds + agg.DownSeconds + agg.FlickerSeconds + agg.UnknownSeconds
	if math.Abs(statusSum-agg.ObservedSeconds) > 1e-9 {
		t.Errorf("status sum %.6f ≠ ObservedSeconds %.6f", statusSum, agg.ObservedSeconds)
	}
	qualitySum := agg.GoodSeconds + agg.DegradedSeconds + agg.BadSeconds
	if math.Abs(qualitySum-agg.ObservedSeconds) > 1e-9 {
		t.Errorf("quality sum %.6f ≠ ObservedSeconds %.6f", qualitySum, agg.ObservedSeconds)
	}
	if math.Abs(agg.ObservedSeconds+agg.NoDataSeconds-600.0) > 1e-9 {
		t.Errorf("obs+nodata=%.6f, want 600.0", agg.ObservedSeconds+agg.NoDataSeconds)
	}
}

// ---------------------------------------------------------------------------
// CoverageRatio and Availability
// ---------------------------------------------------------------------------

func TestAggregate_CoverageRatio(t *testing.T) {
	t.Parallel()
	base := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	end := base.Add(100 * time.Second)
	// Single sample: 33s observed out of 100s → coverage ≈ 0.33
	samples := []Sample{{At: base, Status: "UP"}}
	agg := Analyze(samples, caps30, base, end)

	got := agg.CoverageRatio()
	want := 33.0 / 100.0
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("CoverageRatio = %.4f, want %.4f", got, want)
	}
}

func TestAggregate_Availability_NoData(t *testing.T) {
	t.Parallel()
	agg := Aggregate{PeriodStart: time.Now(), PeriodEnd: time.Now().Add(time.Hour)}
	if agg.Availability() != -1 {
		t.Errorf("Availability with no observed seconds should return -1 (NO_DATA)")
	}
}

func TestAggregate_Availability_AllUp(t *testing.T) {
	t.Parallel()
	agg := Aggregate{ObservedSeconds: 100, UpSeconds: 100}
	if agg.Availability() != 1.0 {
		t.Errorf("Availability = %.4f, want 1.0", agg.Availability())
	}
}

// ---------------------------------------------------------------------------
// Cross-midnight: AnalyzeByDay splits at midnight
// ---------------------------------------------------------------------------

func TestAnalyzeByDay_CrossMidnight_UTC(t *testing.T) {
	t.Parallel()
	// Sample at 23:55 UTC on 2026-06-10; range spans into 2026-06-11.
	// UP sample at 23:55, cap=33s → owns until 23:55:33.
	// After midnight (00:00:00 on 2026-06-11) the interval has already ended.
	loc := time.UTC
	day1Start := time.Date(2026, 6, 10, 23, 50, 0, 0, loc)
	day2End := time.Date(2026, 6, 11, 0, 10, 0, 0, loc)

	samples := []Sample{
		{At: time.Date(2026, 6, 10, 23, 55, 0, 0, loc), Status: "UP"},
		{At: time.Date(2026, 6, 11, 0, 5, 0, 0, loc), Status: "DOWN"},
	}
	buckets := AnalyzeByDay(samples, caps30, day1Start, day2End, loc)

	if len(buckets) != 2 {
		t.Fatalf("expected 2 day buckets, got %d", len(buckets))
	}
	day1 := buckets[0]
	day2 := buckets[1]

	// Day 1 (23:50..24:00): UP sample at 23:55, next sample at 00:05 but cap is 33s →
	// observedEnd = min(23:55:33, 24:00:00, 00:05:00) = 23:55:33
	// UpSeconds for day1 = 33s
	if day1.UpSeconds != 33.0 {
		t.Errorf("day1 UpSeconds = %.1f, want 33.0", day1.UpSeconds)
	}
	if day1.SampleCount != 1 {
		t.Errorf("day1 SampleCount = %d, want 1", day1.SampleCount)
	}

	// Day 2 (00:00..00:10): DOWN sample at 00:05, cap=60s → observedEnd=min(00:06:00,00:10:00)=00:06:00
	// DownSeconds = 60s, NoData before 00:05 = 300s
	if day2.SampleCount != 1 {
		t.Errorf("day2 SampleCount = %d, want 1", day2.SampleCount)
	}
	if day2.DownSeconds != 60.0 {
		t.Errorf("day2 DownSeconds = %.1f, want 60.0", day2.DownSeconds)
	}
	// Day 2 NO_DATA:
	//   00:00:00..00:05:00 = 300s (tail of the gap between S0's cap-end and S1)
	//   00:06:00..00:10:00 = 240s (after S1's DOWN cap)
	//   total = 540s
	if day2.NoDataSeconds != 540.0 {
		t.Errorf("day2 NoDataSeconds = %.1f, want 540.0", day2.NoDataSeconds)
	}
}

// ---------------------------------------------------------------------------
// Israel DST spring-forward: 2026-03-27 — the day has only 23 hours
// ---------------------------------------------------------------------------

func TestAnalyzeByHour_DSTSpringForward_Jerusalem(t *testing.T) {
	t.Parallel()
	loc, err := time.LoadLocation("Asia/Jerusalem")
	if err != nil {
		t.Skip("Asia/Jerusalem timezone not available:", err)
	}

	// 2026-03-27: clocks spring forward at 02:00 local → 03:00 local.
	// Day has 23 hours.  AnalyzeByHour should produce 23 buckets.
	dayStart := time.Date(2026, 3, 27, 0, 0, 0, 0, loc)
	dayEnd := dayStart.AddDate(0, 0, 1) // next midnight

	buckets := AnalyzeByHour(nil, caps30, dayStart, dayEnd, loc)

	if len(buckets) != 23 {
		t.Errorf("DST spring-forward day: expected 23 hourly buckets, got %d", len(buckets))
	}

	// Total NO_DATA should equal the full 23-hour day
	totalSecs := dayEnd.Sub(dayStart).Seconds()
	var totalND float64
	for _, b := range buckets {
		totalND += b.NoDataSeconds
	}
	if math.Abs(totalND-totalSecs) > 1e-6 {
		t.Errorf("total NoDataSeconds = %.1f, want %.1f (full 23-hour day)", totalND, totalSecs)
	}
}

// ---------------------------------------------------------------------------
// Samples outside the requested range are excluded
// ---------------------------------------------------------------------------

func TestAnalyze_SamplesOutsideRange_Excluded(t *testing.T) {
	t.Parallel()
	base := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	rangeStart := base.Add(100 * time.Second)
	rangeEnd := base.Add(200 * time.Second)

	// One sample before range, one inside, one at rangeEnd (excluded — half-open)
	inside := base.Add(150 * time.Second)
	samples := []Sample{
		{At: base, Status: "UP"},     // before range
		{At: inside, Status: "DOWN"}, // inside range
		{At: rangeEnd, Status: "UP"}, // at rangeEnd — excluded
	}
	agg := Analyze(samples, caps30, rangeStart, rangeEnd)

	if agg.SampleCount != 1 {
		t.Errorf("SampleCount = %d, want 1 (only sample inside range)", agg.SampleCount)
	}
	if agg.DownSeconds == 0 {
		t.Error("DOWN sample inside range should contribute DownSeconds")
	}
	if agg.UpSeconds != 0 {
		t.Error("UP samples outside range should not contribute")
	}
}

// ---------------------------------------------------------------------------
// CapsFromConfig fallbacks
// ---------------------------------------------------------------------------

func TestCapsFromConfig_Fallbacks(t *testing.T) {
	t.Parallel()
	// Zero interval_up → falls back to 30s default
	c := CapsFromConfig(0, 0, 0)
	if c.MaxUpSeconds != 33.0 {
		t.Errorf("MaxUpSeconds = %.1f, want 33.0 (30×1.1)", c.MaxUpSeconds)
	}
	if c.MaxFlickeringSeconds != 33.0 {
		t.Errorf("MaxFlickeringSeconds = %.1f, want 33.0", c.MaxFlickeringSeconds)
	}

	// Standard config: 10s UP, 5s FLICK, max 60s DOWN
	c2 := CapsFromConfig(10, 5, 60)
	if c2.MaxUpSeconds != 11.0 {
		t.Errorf("MaxUpSeconds = %.1f, want 11.0 (10×1.1)", c2.MaxUpSeconds)
	}
	if c2.MaxFlickeringSeconds != 5.5 {
		t.Errorf("MaxFlickeringSeconds = %.1f, want 5.5 (5×1.1)", c2.MaxFlickeringSeconds)
	}
	if c2.MaxDownSeconds != 60.0 {
		t.Errorf("MaxDownSeconds = %.1f, want 60.0", c2.MaxDownSeconds)
	}
}

// ---------------------------------------------------------------------------
// Partial period: sample near rangeEnd, observed interval capped by rangeEnd
// ---------------------------------------------------------------------------

func TestAnalyze_PartialPeriod_LastSampleCappedByRangeEnd(t *testing.T) {
	t.Parallel()
	// Range is only 5s after the last sample → cap wins at 5s, not 33s
	base := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	end := base.Add(5 * time.Second)
	samples := []Sample{{At: base, Status: "UP"}}
	agg := Analyze(samples, caps30, base, end)

	if agg.ObservedSeconds != 5.0 {
		t.Errorf("ObservedSeconds = %.1f, want 5.0 (capped by rangeEnd)", agg.ObservedSeconds)
	}
	if agg.NoDataSeconds != 0 {
		t.Errorf("NoDataSeconds = %.1f, want 0", agg.NoDataSeconds)
	}
}

// ---------------------------------------------------------------------------
// AnalyzeWithPreSample
// ---------------------------------------------------------------------------

func TestAnalyzeWithPreSample_NilPreIsIdenticalToAnalyze(t *testing.T) {
	t.Parallel()
	base := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	end := base.Add(10 * time.Minute)
	samples := []Sample{
		{At: base.Add(2 * time.Minute), Status: "UP"},
		{At: base.Add(7 * time.Minute), Status: "DOWN"},
	}
	want := Analyze(samples, caps30, base, end)
	got := AnalyzeWithPreSample(samples, nil, caps30, base, end)

	if math.Abs(got.UpSeconds-want.UpSeconds) > 1e-9 {
		t.Errorf("UpSeconds: with nil pre = %.6f, plain Analyze = %.6f", got.UpSeconds, want.UpSeconds)
	}
	if math.Abs(got.NoDataSeconds-want.NoDataSeconds) > 1e-9 {
		t.Errorf("NoDataSeconds: with nil pre = %.6f, plain Analyze = %.6f", got.NoDataSeconds, want.NoDataSeconds)
	}
	if got.SampleCount != want.SampleCount {
		t.Errorf("SampleCount: with nil pre = %d, plain Analyze = %d", got.SampleCount, want.SampleCount)
	}
}

// TestAnalyzeWithPreSample_ClipsFirstInterval verifies that a pre-range UP
// sample at T0-10s (cap=33s) contributes 23s of UP from T0 (not NO_DATA).
func TestAnalyzeWithPreSample_ClipsFirstInterval(t *testing.T) {
	t.Parallel()
	rangeStart := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	rangeEnd := rangeStart.Add(10 * time.Minute)
	caps := caps30 // cap=33s for UP

	pre := &Sample{At: rangeStart.Add(-10 * time.Second), Status: "UP"}
	// First in-range sample at +5min; no gap between pre's cap-end and rangeStart
	samples := []Sample{{At: rangeStart.Add(5 * time.Minute), Status: "UP"}}

	agg := AnalyzeWithPreSample(samples, pre, caps, rangeStart, rangeEnd)

	// pre covers rangeStart to rangeStart+23s (33s cap − 10s already elapsed)
	const wantPreUp = 23.0
	// real sample covers rangeStart+5min to rangeStart+5min+33s
	const wantSampleUp = 33.0
	wantTotalUp := wantPreUp + wantSampleUp
	if math.Abs(agg.UpSeconds-wantTotalUp) > 0.5 {
		t.Errorf("UpSeconds = %.2f, want ~%.2f", agg.UpSeconds, wantTotalUp)
	}
	// Pre-sample must NOT count toward SampleCount.
	if agg.SampleCount != 1 {
		t.Errorf("SampleCount = %d, want 1 (pre-sample excluded)", agg.SampleCount)
	}
}

// TestAnalyzeWithPreSample_PreNotCountedWhenCapExpired checks that when the
// pre-sample's cap has fully expired before rangeStart, its status does not
// bleed into the range (gap is NO_DATA).
func TestAnalyzeWithPreSample_PreNotCountedWhenCapExpired(t *testing.T) {
	t.Parallel()
	rangeStart := time.Date(2026, 6, 10, 1, 0, 0, 0, time.UTC)
	rangeEnd := rangeStart.Add(time.Minute)
	caps := caps30 // cap=33s

	// Pre-sample 2 minutes before range — cap=33s expired long ago.
	pre := &Sample{At: rangeStart.Add(-2 * time.Minute), Status: "UP"}
	agg := AnalyzeWithPreSample(nil, pre, caps, rangeStart, rangeEnd)

	if agg.ObservedSeconds != 0 {
		t.Errorf("ObservedSeconds = %.1f, want 0 (expired pre cap)", agg.ObservedSeconds)
	}
	if math.Abs(agg.NoDataSeconds-60.0) > 1e-9 {
		t.Errorf("NoDataSeconds = %.1f, want 60 (full minute)", agg.NoDataSeconds)
	}
	if agg.SampleCount != 0 {
		t.Errorf("SampleCount = %d, want 0", agg.SampleCount)
	}
}

// ---------------------------------------------------------------------------
// AnalyzeByHourWithPreSample
// ---------------------------------------------------------------------------

// TestAnalyzeByHourWithPreSample_FirstBucketClipped verifies that a
// pre-range sample's contribution appears in the first hour bucket.
func TestAnalyzeByHourWithPreSample_FirstBucketClipped(t *testing.T) {
	t.Parallel()
	loc := time.UTC
	dayStart := time.Date(2026, 6, 10, 0, 0, 0, 0, loc)
	dayEnd := dayStart.AddDate(0, 0, 1)
	caps := caps30

	// Pre-sample 10s before midnight; cap=33s → 23s bleeds into hour-0.
	pre := &Sample{At: dayStart.Add(-10 * time.Second), Status: "UP"}
	hourly := AnalyzeByHourWithPreSample(nil, pre, caps, dayStart, dayEnd, loc)

	if len(hourly) != 24 {
		t.Fatalf("expected 24 hourly buckets, got %d", len(hourly))
	}
	h0 := hourly[0]

	if math.Abs(h0.UpSeconds-23.0) > 0.5 {
		t.Errorf("hour-0 UpSeconds = %.2f, want ~23 (from pre-sample bleed-in)", h0.UpSeconds)
	}
	if h0.SampleCount != 0 {
		t.Errorf("hour-0 SampleCount = %d, want 0 (pre-sample not counted)", h0.SampleCount)
	}
}

// TestAnalyzeByHourWithPreSample_SumEqualsDaily verifies that the sum of
// hourly time-accounting fields equals the daily aggregate within ε.
func TestAnalyzeByHourWithPreSample_SumEqualsDaily(t *testing.T) {
	t.Parallel()
	loc := time.UTC
	dayStart := time.Date(2026, 6, 10, 0, 0, 0, 0, loc)
	dayEnd := dayStart.AddDate(0, 0, 1)
	// One sample per hour, alternating UP/DOWN, 1-h cap.
	caps := CapsFromConfig(3600, 3600, 3600)
	var samples []Sample
	for h := 0; h < 24; h++ {
		status := "UP"
		if h%2 == 1 {
			status = "DOWN"
		}
		samples = append(samples, Sample{At: dayStart.Add(time.Duration(h) * time.Hour), Status: status})
	}

	daily := AnalyzeWithPreSample(samples, nil, caps, dayStart, dayEnd)
	hourly := AnalyzeByHourWithPreSample(samples, nil, caps, dayStart, dayEnd, loc)

	var sumUp, sumDown, sumObs, sumND float64
	var sumSC int
	for _, ha := range hourly {
		sumUp += ha.UpSeconds
		sumDown += ha.DownSeconds
		sumObs += ha.ObservedSeconds
		sumND += ha.NoDataSeconds
		sumSC += ha.SampleCount
	}

	const eps = 1e-3
	check := func(name string, got, want float64) {
		t.Helper()
		if math.Abs(got-want) > eps {
			t.Errorf("%s: hourly sum=%.6f, daily=%.6f", name, got, want)
		}
	}
	check("UpSeconds", sumUp, daily.UpSeconds)
	check("DownSeconds", sumDown, daily.DownSeconds)
	check("ObservedSeconds", sumObs, daily.ObservedSeconds)
	check("NoDataSeconds", sumND, daily.NoDataSeconds)
	if sumSC != daily.SampleCount {
		t.Errorf("SampleCount: hourly sum=%d, daily=%d", sumSC, daily.SampleCount)
	}
}
