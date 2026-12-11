package prombridge

// prompb.go encodes and decodes the Prometheus remote-read binary protocol
// using google.golang.org/protobuf/encoding/protowire (already vendored).
//
// Field numbers mirror prometheus/prometheus/prompb (stable since Prometheus 1.x).

import (
	"encoding/binary"
	"fmt"
	"math"

	"google.golang.org/protobuf/encoding/protowire"
)

// MatcherType mirrors prompb.LabelMatcher_Type.
type MatcherType int32

const (
	MatcherEQ  MatcherType = 0 // =
	MatcherNEQ MatcherType = 1 // !=
	MatcherRE  MatcherType = 2 // =~
	MatcherNRE MatcherType = 3 // !~
)

// PBLabel is a name/value label pair.
type PBLabel struct {
	Name  string
	Value string
}

// PBMatcher is one label matcher in a remote-read query.
type PBMatcher struct {
	Type  MatcherType
	Name  string
	Value string
}

// PBQuery is one query inside a ReadRequest.
type PBQuery struct {
	StartMs  int64
	EndMs    int64
	Matchers []PBMatcher
	StepMs   int64 // from ReadHints.step_ms (0 if absent)
}

// PBReadRequest is the decoded body of a Prometheus remote-read POST.
type PBReadRequest struct {
	Queries []PBQuery
}

// PBSample is a (value, timestamp_ms) pair.
type PBSample struct {
	Value     float64
	Timestamp int64
}

// PBTimeSeries is one labelled time series.
type PBTimeSeries struct {
	Labels  []PBLabel
	Samples []PBSample
}

// PBQueryResult holds the TimeSeries for one query.
type PBQueryResult struct {
	TimeSeries []PBTimeSeries
}

// PBReadResponse is the response body for a Prometheus remote-read reply.
type PBReadResponse struct {
	Results []PBQueryResult
}

// ---------------------------------------------------------------------------
// Decode
// ---------------------------------------------------------------------------

// DecodeReadRequest parses a binary-encoded ReadRequest.
func DecodeReadRequest(b []byte) (*PBReadRequest, error) {
	req := &PBReadRequest{}
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return nil, fmt.Errorf("prompb: bad tag: %w", protowire.ParseError(n))
		}
		b = b[n:]
		switch {
		case num == 1 && typ == protowire.BytesType: // queries
			v, n := protowire.ConsumeBytes(b)
			if n < 0 {
				return nil, fmt.Errorf("prompb: bad query bytes: %w", protowire.ParseError(n))
			}
			b = b[n:]
			q, err := decodeQuery(v)
			if err != nil {
				return nil, err
			}
			req.Queries = append(req.Queries, *q)
		default:
			n := protowire.ConsumeFieldValue(num, typ, b)
			if n < 0 {
				return nil, fmt.Errorf("prompb: skip field %d: %w", num, protowire.ParseError(n))
			}
			b = b[n:]
		}
	}
	return req, nil
}

func decodeQuery(b []byte) (*PBQuery, error) {
	q := &PBQuery{}
	var hints []byte
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return nil, fmt.Errorf("prompb query: bad tag: %w", protowire.ParseError(n))
		}
		b = b[n:]
		switch {
		case num == 1 && typ == protowire.VarintType: // start_timestamp_ms
			v, n := protowire.ConsumeVarint(b)
			if n < 0 {
				return nil, fmt.Errorf("prompb query: bad start: %w", protowire.ParseError(n))
			}
			b = b[n:]
			q.StartMs = int64(v)
		case num == 2 && typ == protowire.VarintType: // end_timestamp_ms
			v, n := protowire.ConsumeVarint(b)
			if n < 0 {
				return nil, fmt.Errorf("prompb query: bad end: %w", protowire.ParseError(n))
			}
			b = b[n:]
			q.EndMs = int64(v)
		case num == 3 && typ == protowire.BytesType: // matchers
			v, n := protowire.ConsumeBytes(b)
			if n < 0 {
				return nil, fmt.Errorf("prompb query: bad matcher: %w", protowire.ParseError(n))
			}
			b = b[n:]
			m, err := decodeMatcher(v)
			if err != nil {
				return nil, err
			}
			q.Matchers = append(q.Matchers, *m)
		case num == 4 && typ == protowire.BytesType: // hints
			v, n := protowire.ConsumeBytes(b)
			if n < 0 {
				return nil, fmt.Errorf("prompb query: bad hints: %w", protowire.ParseError(n))
			}
			b = b[n:]
			hints = v
		default:
			n := protowire.ConsumeFieldValue(num, typ, b)
			if n < 0 {
				return nil, fmt.Errorf("prompb query: skip field %d: %w", num, protowire.ParseError(n))
			}
			b = b[n:]
		}
	}
	if len(hints) > 0 {
		q.StepMs = decodeHintsStep(hints)
	}
	return q, nil
}

func decodeHintsStep(b []byte) int64 {
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return 0
		}
		b = b[n:]
		if num == 1 && typ == protowire.VarintType { // step_ms
			v, n := protowire.ConsumeVarint(b)
			if n < 0 {
				return 0
			}
			return int64(v)
		}
		n = protowire.ConsumeFieldValue(num, typ, b)
		if n < 0 {
			return 0
		}
		b = b[n:]
	}
	return 0
}

func decodeMatcher(b []byte) (*PBMatcher, error) {
	m := &PBMatcher{}
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return nil, fmt.Errorf("prompb matcher: bad tag: %w", protowire.ParseError(n))
		}
		b = b[n:]
		switch {
		case num == 1 && typ == protowire.VarintType: // type
			v, n := protowire.ConsumeVarint(b)
			if n < 0 {
				return nil, fmt.Errorf("prompb matcher: bad type: %w", protowire.ParseError(n))
			}
			b = b[n:]
			m.Type = MatcherType(v)
		case num == 2 && typ == protowire.BytesType: // name
			v, n := protowire.ConsumeBytes(b)
			if n < 0 {
				return nil, fmt.Errorf("prompb matcher: bad name: %w", protowire.ParseError(n))
			}
			b = b[n:]
			m.Name = string(v)
		case num == 3 && typ == protowire.BytesType: // value
			v, n := protowire.ConsumeBytes(b)
			if n < 0 {
				return nil, fmt.Errorf("prompb matcher: bad value: %w", protowire.ParseError(n))
			}
			b = b[n:]
			m.Value = string(v)
		default:
			n := protowire.ConsumeFieldValue(num, typ, b)
			if n < 0 {
				return nil, fmt.Errorf("prompb matcher: skip field %d: %w", num, protowire.ParseError(n))
			}
			b = b[n:]
		}
	}
	return m, nil
}

// ---------------------------------------------------------------------------
// Encode
// ---------------------------------------------------------------------------

// EncodeReadResponse serialises a ReadResponse into the Prometheus wire format.
func EncodeReadResponse(resp *PBReadResponse) []byte {
	var buf []byte
	for _, result := range resp.Results {
		buf = protowire.AppendTag(buf, 1, protowire.BytesType)
		buf = protowire.AppendBytes(buf, encodeQueryResult(&result))
	}
	return buf
}

func encodeQueryResult(qr *PBQueryResult) []byte {
	var buf []byte
	for i := range qr.TimeSeries {
		buf = protowire.AppendTag(buf, 1, protowire.BytesType)
		buf = protowire.AppendBytes(buf, encodeTimeSeries(&qr.TimeSeries[i]))
	}
	return buf
}

func encodeTimeSeries(ts *PBTimeSeries) []byte {
	var buf []byte
	for i := range ts.Labels {
		buf = protowire.AppendTag(buf, 1, protowire.BytesType)
		buf = protowire.AppendBytes(buf, encodeLabel(&ts.Labels[i]))
	}
	for i := range ts.Samples {
		buf = protowire.AppendTag(buf, 2, protowire.BytesType)
		buf = protowire.AppendBytes(buf, encodeSample(&ts.Samples[i]))
	}
	return buf
}

func encodeLabel(l *PBLabel) []byte {
	var buf []byte
	buf = protowire.AppendTag(buf, 1, protowire.BytesType)
	buf = protowire.AppendBytes(buf, []byte(l.Name))
	buf = protowire.AppendTag(buf, 2, protowire.BytesType)
	buf = protowire.AppendBytes(buf, []byte(l.Value))
	return buf
}

func encodeSample(s *PBSample) []byte {
	var b8 [8]byte
	binary.LittleEndian.PutUint64(b8[:], math.Float64bits(s.Value))
	var buf []byte
	// field 1 = value (fixed64 little-endian, wire type 1)
	buf = protowire.AppendTag(buf, 1, protowire.Fixed64Type)
	buf = append(buf, b8[:]...)
	// field 2 = timestamp (varint, wire type 0) — encode as zigzag int64
	buf = protowire.AppendTag(buf, 2, protowire.VarintType)
	buf = protowire.AppendVarint(buf, uint64(s.Timestamp))
	return buf
}
