package prombridge

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang/snappy"
)

// ---------------------------------------------------------------------------
// Protobuf round-trip
// ---------------------------------------------------------------------------

func TestProtoReadRequest_RoundTrip(t *testing.T) {
	orig := &PBReadRequest{
		Queries: []PBQuery{
			{
				StartMs: 1000,
				EndMs:   2000,
				StepMs:  60_000,
				Matchers: []PBMatcher{
					{Type: MatcherEQ, Name: "__name__", Value: "pingo_target_status"},
					{Type: MatcherRE, Name: "target_id", Value: "1|2|3"},
				},
			},
		},
	}

	// Encode ReadRequest manually (simulate what Prometheus sends)
	rawReq := encodeReadRequest(orig)
	compressed := snappy.Encode(nil, rawReq)

	// Decode
	decoded, err := snappy.Decode(nil, compressed)
	if err != nil {
		t.Fatalf("snappy decode: %v", err)
	}
	req, err := DecodeReadRequest(decoded)
	if err != nil {
		t.Fatalf("DecodeReadRequest: %v", err)
	}

	if len(req.Queries) != 1 {
		t.Fatalf("expected 1 query, got %d", len(req.Queries))
	}
	q := req.Queries[0]
	if q.StartMs != 1000 || q.EndMs != 2000 {
		t.Errorf("time range mismatch: got [%d, %d]", q.StartMs, q.EndMs)
	}
	if len(q.Matchers) != 2 {
		t.Fatalf("expected 2 matchers, got %d", len(q.Matchers))
	}
	if q.Matchers[0].Name != "__name__" || q.Matchers[0].Value != "pingo_target_status" {
		t.Errorf("unexpected matcher[0]: %+v", q.Matchers[0])
	}
}

func TestProtoReadResponse_Encode(t *testing.T) {
	resp := &PBReadResponse{
		Results: []PBQueryResult{{
			TimeSeries: []PBTimeSeries{{
				Labels: []PBLabel{
					{Name: "__name__", Value: "pingo_target_status"},
					{Name: "target_id", Value: "5"},
				},
				Samples: []PBSample{
					{Value: 2.0, Timestamp: 1_600_000_000_000},
					{Value: 1.0, Timestamp: 1_600_000_060_000},
				},
			}},
		}},
	}

	encoded := EncodeReadResponse(resp)
	if len(encoded) == 0 {
		t.Error("expected non-empty encoded response")
	}
}

// encodeReadRequest encodes a PBReadRequest for testing (mirrors Prometheus client).
func encodeReadRequest(req *PBReadRequest) []byte {
	var buf []byte
	for _, q := range req.Queries {
		qbuf := encodeTestQuery(&q)
		buf = append(buf, 0x0a) // field 1, wire type 2 (bytes)
		buf = appendVarint(buf, uint64(len(qbuf)))
		buf = append(buf, qbuf...)
	}
	return buf
}

func encodeTestQuery(q *PBQuery) []byte {
	var buf []byte
	// field 1: start_timestamp_ms (varint)
	buf = append(buf, 0x08)
	buf = appendVarint(buf, uint64(q.StartMs))
	// field 2: end_timestamp_ms (varint)
	buf = append(buf, 0x10)
	buf = appendVarint(buf, uint64(q.EndMs))
	// field 3: matchers
	for _, m := range q.Matchers {
		mbuf := encodeTestMatcher(&m)
		buf = append(buf, 0x1a)
		buf = appendVarint(buf, uint64(len(mbuf)))
		buf = append(buf, mbuf...)
	}
	// field 4: hints (with step_ms)
	if q.StepMs > 0 {
		hbuf := encodeTestHints(q.StepMs)
		buf = append(buf, 0x22)
		buf = appendVarint(buf, uint64(len(hbuf)))
		buf = append(buf, hbuf...)
	}
	return buf
}

func encodeTestMatcher(m *PBMatcher) []byte {
	var buf []byte
	// field 1: type (varint)
	buf = append(buf, 0x08)
	buf = appendVarint(buf, uint64(m.Type))
	// field 2: name (bytes)
	buf = append(buf, 0x12)
	buf = appendVarint(buf, uint64(len(m.Name)))
	buf = append(buf, []byte(m.Name)...)
	// field 3: value (bytes)
	buf = append(buf, 0x1a)
	buf = appendVarint(buf, uint64(len(m.Value)))
	buf = append(buf, []byte(m.Value)...)
	return buf
}

func encodeTestHints(stepMs int64) []byte {
	var buf []byte
	// field 1: step_ms (varint)
	buf = append(buf, 0x08)
	buf = appendVarint(buf, uint64(stepMs))
	return buf
}

func appendVarint(buf []byte, v uint64) []byte {
	for v >= 0x80 {
		buf = append(buf, byte(v)|0x80)
		v >>= 7
	}
	return append(buf, byte(v))
}

// ---------------------------------------------------------------------------
// Remote-read HTTP handler
// ---------------------------------------------------------------------------

func TestRemoteReadHandler_ReturnsEmptyForUnknownMetric(t *testing.T) {
	gin.SetMode(gin.TestMode)
	store := &mockStore{}

	handler := RemoteReadHandler(store)

	req := &PBReadRequest{
		Queries: []PBQuery{{
			StartMs: time.Now().Add(-time.Hour).UnixMilli(),
			EndMs:   time.Now().UnixMilli(),
			Matchers: []PBMatcher{
				{Type: MatcherEQ, Name: "__name__", Value: "unknown_metric_xyz"},
				{Type: MatcherRE, Name: "target_id", Value: "1"},
			},
		}},
	}
	body := snappy.Encode(nil, encodeReadRequest(req))

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("POST", "/api/internal/remote-read",
		bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/x-protobuf")

	handler(c)

	if w.Code != http.StatusOK {
		t.Errorf("expected 200, got %d (body: %s)", w.Code, w.Body.String())
	}
}

func TestRemoteReadHandler_ServesSamplesForKnownMetric(t *testing.T) {
	gin.SetMode(gin.TestMode)
	now := time.Now().UTC().Truncate(time.Hour)
	store := &mockStore{
		hourlySamples: []BridgeSample{
			{TargetID: 7, Timestamp: now, Value: 2.0},
		},
	}

	handler := RemoteReadHandler(store)

	req := &PBReadRequest{
		Queries: []PBQuery{{
			StartMs: now.Add(-time.Hour).UnixMilli(),
			EndMs:   now.Add(time.Hour).UnixMilli(),
			StepMs:  3_600_000, // 1h → hourly
			Matchers: []PBMatcher{
				{Type: MatcherEQ, Name: "__name__", Value: "pingo_target_status"},
				{Type: MatcherRE, Name: "target_id", Value: "7"},
			},
		}},
	}
	body := snappy.Encode(nil, encodeReadRequest(req))

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("POST", "/api/internal/remote-read",
		bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/x-protobuf")

	handler(c)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d (body: %s)", w.Code, w.Body.String())
	}
	if w.Header().Get("Content-Type") != "application/x-protobuf" {
		t.Errorf("expected application/x-protobuf content-type, got %q", w.Header().Get("Content-Type"))
	}
}

func TestRemoteReadHandler_RejectsBadSnappy(t *testing.T) {
	gin.SetMode(gin.TestMode)
	store := &mockStore{}
	handler := RemoteReadHandler(store)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("POST", "/api/internal/remote-read",
		bytes.NewReader([]byte("not valid snappy data")))

	handler(c)
	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400 for invalid snappy, got %d", w.Code)
	}
}

// ---------------------------------------------------------------------------
// TargetID matcher parsing
// ---------------------------------------------------------------------------

func TestResolveTargetIDsFromMatcher_EQ(t *testing.T) {
	m := PBMatcher{Type: MatcherEQ, Name: "target_id", Value: "42"}
	ids, err := resolveTargetIDsFromMatcher(m)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(ids) != 1 || ids[0] != 42 {
		t.Errorf("expected [42], got %v", ids)
	}
}

func TestResolveTargetIDsFromMatcher_RE(t *testing.T) {
	m := PBMatcher{Type: MatcherRE, Name: "target_id", Value: "1|2|3"}
	ids, err := resolveTargetIDsFromMatcher(m)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(ids) != 3 {
		t.Fatalf("expected 3 IDs, got %v", ids)
	}
}

func TestResolveTargetIDsFromMatcher_REEmptyReturnNil(t *testing.T) {
	m := PBMatcher{Type: MatcherRE, Name: "target_id", Value: ""}
	ids, err := resolveTargetIDsFromMatcher(m)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(ids) != 0 {
		t.Errorf("expected empty IDs for empty regex, got %v", ids)
	}
}

// ---------------------------------------------------------------------------
// Resolution selection for bridge queries
// ---------------------------------------------------------------------------

func TestFetchTimeSeries_UsesRawForFineStep(t *testing.T) {
	store := &mockStore{
		rawSamples: []BridgeSample{{TargetID: 1, Timestamp: time.Now(), Value: 2.0}},
	}
	def := Allowlist["pingo_target_rtt_avg_ms"]
	qr, err := fetchTimeSeries(context.Background(), store, def, ResolutionRaw, []int64{1},
		"pingo_target_rtt_avg_ms", time.Now().Add(-time.Hour), time.Now())
	if err != nil {
		t.Fatalf("fetchTimeSeries: %v", err)
	}
	if len(qr.TimeSeries) != 1 {
		t.Errorf("expected 1 time series, got %d", len(qr.TimeSeries))
	}
}

func TestFetchTimeSeries_ParityWithPrompt8_HourlyAggregates(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Hour)
	store := &mockStore{
		hourlySamples: []BridgeSample{
			{TargetID: 5, Timestamp: now.Add(-2 * time.Hour), Value: 120.5},
			{TargetID: 5, Timestamp: now.Add(-1 * time.Hour), Value: 110.0},
			{TargetID: 5, Timestamp: now, Value: 130.0},
		},
	}
	def := Allowlist["pingo_target_rtt_avg_ms"]
	qr, err := fetchTimeSeries(context.Background(), store, def, ResolutionHourly, []int64{5},
		"pingo_target_rtt_avg_ms", now.Add(-3*time.Hour), now.Add(time.Hour))
	if err != nil {
		t.Fatalf("fetchTimeSeries: %v", err)
	}
	if len(qr.TimeSeries) != 1 {
		t.Fatalf("expected 1 time series, got %d", len(qr.TimeSeries))
	}
	ts := qr.TimeSeries[0]
	if len(ts.Samples) != 3 {
		t.Errorf("expected 3 samples, got %d", len(ts.Samples))
	}
	// Verify target_id label
	var found bool
	for _, lbl := range ts.Labels {
		if lbl.Name == "target_id" && lbl.Value == "5" {
			found = true
		}
	}
	if !found {
		t.Errorf("target_id=5 label not found in time series labels: %v", ts.Labels)
	}
}

func TestFilterTargetIDsByIPMatcherExact(t *testing.T) {
	store := &mockStore{targetIPs: map[int64]string{
		1: "10.0.0.1",
		2: "10.0.0.2",
		3: "10.0.0.3",
	}}

	got, err := filterTargetIDsByIPMatcher(
		context.Background(),
		store,
		[]int64{1, 2, 3},
		PBMatcher{Type: MatcherEQ, Name: "ip", Value: "10.0.0.2"},
	)
	if err != nil {
		t.Fatalf("filterTargetIDsByIPMatcher: %v", err)
	}
	if len(got) != 1 || got[0] != 2 {
		t.Fatalf("filtered target IDs = %v, want [2]", got)
	}
}

func TestFilterTargetIDsByIPMatcherRegex(t *testing.T) {
	store := &mockStore{targetIPs: map[int64]string{
		1: "10.0.0.1",
		2: "10.0.1.1",
		3: "192.168.1.1",
	}}

	got, err := filterTargetIDsByIPMatcher(
		context.Background(),
		store,
		[]int64{1, 2, 3},
		PBMatcher{Type: MatcherRE, Name: "ip", Value: `10\.0\..*`},
	)
	if err != nil {
		t.Fatalf("filterTargetIDsByIPMatcher: %v", err)
	}
	if len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Fatalf("filtered target IDs = %v, want [1 2]", got)
	}
}

func TestExecuteQueryResolvesIPOnlyMatcherForAdminQuery(t *testing.T) {
	now := time.Now().UTC()
	store := &mockStore{
		visibleIDs: map[int64][]int64{
			1: {1, 2, 3},
		},
		targetIPs: map[int64]string{
			1: "10.0.0.1",
			2: "10.0.0.2",
			3: "10.0.0.3",
		},
		rawSamples: []BridgeSample{
			{TargetID: 2, Timestamp: now, Value: 2},
		},
	}
	q := &PBQuery{
		StartMs: now.Add(-time.Hour).UnixMilli(),
		EndMs:   now.Add(time.Hour).UnixMilli(),
		StepMs:  60_000,
		Matchers: []PBMatcher{
			{Type: MatcherEQ, Name: "__name__", Value: "pingo_target_status"},
			{Type: MatcherEQ, Name: "ip", Value: "10.0.0.2"},
		},
	}

	result, err := executeQuery(context.Background(), store, q)
	if err != nil {
		t.Fatalf("executeQuery: %v", err)
	}
	if len(store.requestedIDs) != 1 || store.requestedIDs[0] != 2 {
		t.Fatalf("requested target IDs = %v, want [2]", store.requestedIDs)
	}
	if len(result.TimeSeries) != 1 {
		t.Fatalf("time series = %d, want 1", len(result.TimeSeries))
	}
}
