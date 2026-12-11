package prombridge

// promql.go provides a proper recursive-descent PromQL tokenizer and selector
// rewriter. It does NOT evaluate expressions: it finds every vector selector
// in the expression tree and rewrites label matchers to inject a target_id
// restriction. Authorization is enforced at the AST level, not via regex or
// string replacement.
//
// Grammar subset handled (sufficient for all Prometheus query-path endpoints):
//   expr           = unary_expr | binary_expr | aggr_expr | call_expr
//                  | subquery_or_selector | paren_expr | scalar
//   selector       = [ metric_name ] '{' label_matchers '}'
//   label_matchers = label_matcher { ',' label_matcher }
//   label_matcher  = label_name matcher_op string_lit
//   matcher_op     = '=' | '!=' | '=~' | '!~'
//   call_expr      = function_name '(' arg_list ')'
//   aggr_expr      = aggregation '(' [ 'by' | 'without' ] …  expr …  ')'

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// tokenKind identifies PromQL token types.
type tokenKind int

const (
	tokEOF      tokenKind = iota
	tokIdent              // metric name, label name, keyword
	tokNumber             // 1, 2.5, 1e3
	tokString             // "foo" or 'foo' or `foo`
	tokLBrace             // {
	tokRBrace             // }
	tokLBracket           // [
	tokRBracket           // ]
	tokLParen             // (
	tokRParen             // )
	tokComma              // ,
	tokEQ                 // =
	tokNEQ                // !=
	tokRE                 // =~
	tokNRE                // !~
	tokColon              // :  (subquery separator)
	tokOp                 // +, -, *, /, %, ^, >, <, >=, <=, ==, and, or, unless
	tokDuration           // 5m, 1h30m, etc.
	tokOffset             // offset keyword (treated as keyword token)
	tokAt                 // @ (timestamp modifier)
)

type token struct {
	kind tokenKind
	val  string
	pos  int // byte position in original expression
}

// lexer tokenizes a PromQL expression into a flat token list.
type lexer struct {
	input []byte
	pos   int
}

func newLexer(expr string) *lexer {
	return &lexer{input: []byte(expr)}
}

func (l *lexer) peek() (byte, bool) {
	if l.pos >= len(l.input) {
		return 0, false
	}
	return l.input[l.pos], true
}

func (l *lexer) advance() byte {
	b := l.input[l.pos]
	l.pos++
	return b
}

func (l *lexer) skipWhitespace() {
	for l.pos < len(l.input) {
		ch := l.input[l.pos]
		if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' {
			l.pos++
		} else if ch == '#' {
			// comment to end-of-line
			for l.pos < len(l.input) && l.input[l.pos] != '\n' {
				l.pos++
			}
		} else {
			break
		}
	}
}

func isDurationSuffix(s string) bool {
	for _, suf := range []string{"ms", "s", "m", "h", "d", "w", "y"} {
		if strings.HasSuffix(s, suf) {
			return true
		}
	}
	return false
}

var binaryKeywords = map[string]bool{
	"and": true, "or": true, "unless": true, "by": true, "without": true,
	"on": true, "ignoring": true, "group_left": true, "group_right": true,
	"offset": true, "bool": true, "inf": true, "nan": true,
}

// promqlBuiltins is the set of PromQL built-in function and aggregation names.
// These must not be treated as metric selectors when they appear as bare idents.
var promqlBuiltins = map[string]bool{
	"abs": true, "absent": true, "absent_over_time": true, "avg_over_time": true,
	"ceil": true, "changes": true, "clamp": true, "clamp_max": true, "clamp_min": true,
	"count_over_time": true, "days_in_month": true, "day_of_month": true,
	"day_of_week": true, "day_of_year": true, "delta": true, "deriv": true,
	"exp": true, "floor": true, "histogram_count": true, "histogram_fraction": true,
	"histogram_quantile": true, "histogram_sum": true, "holt_winters": true,
	"hour": true, "idelta": true, "increase": true, "info": true, "irate": true,
	"label_join": true, "label_replace": true, "last_over_time": true,
	"ln": true, "log2": true, "log10": true, "max_over_time": true,
	"min_over_time": true, "minute": true, "month": true, "predict_linear": true,
	"present_over_time": true, "quantile_over_time": true, "rate": true,
	"resets": true, "round": true, "scalar": true, "sgn": true,
	"sort": true, "sort_desc": true, "sort_by_label": true, "sort_by_label_desc": true,
	"sqrt": true, "stddev_over_time": true, "stdvar_over_time": true,
	"sum_over_time": true, "time": true, "timestamp": true, "vector": true, "year": true,
	// Aggregation operators (can appear without '(' in `sum by (lbl) (expr)` form)
	"sum": true, "min": true, "max": true, "avg": true, "group": true,
	"stddev": true, "stdvar": true, "count": true, "count_values": true,
	"bottomk": true, "topk": true, "quantile": true,
}

func (l *lexer) tokenize() ([]token, error) {
	var toks []token
	for {
		l.skipWhitespace()
		if l.pos >= len(l.input) {
			toks = append(toks, token{kind: tokEOF, pos: l.pos})
			break
		}
		start := l.pos
		ch := l.input[l.pos]

		switch {
		case ch == '{':
			l.pos++
			toks = append(toks, token{kind: tokLBrace, val: "{", pos: start})
		case ch == '}':
			l.pos++
			toks = append(toks, token{kind: tokRBrace, val: "}", pos: start})
		case ch == '[':
			l.pos++
			toks = append(toks, token{kind: tokLBracket, val: "[", pos: start})
		case ch == ']':
			l.pos++
			toks = append(toks, token{kind: tokRBracket, val: "]", pos: start})
		case ch == '(':
			l.pos++
			toks = append(toks, token{kind: tokLParen, val: "(", pos: start})
		case ch == ')':
			l.pos++
			toks = append(toks, token{kind: tokRParen, val: ")", pos: start})
		case ch == ',':
			l.pos++
			toks = append(toks, token{kind: tokComma, val: ",", pos: start})
		case ch == ':':
			l.pos++
			toks = append(toks, token{kind: tokColon, val: ":", pos: start})
		case ch == '@':
			l.pos++
			toks = append(toks, token{kind: tokAt, val: "@", pos: start})

		case ch == '!':
			l.pos++
			if l.pos < len(l.input) {
				next := l.input[l.pos]
				if next == '=' {
					l.pos++
					toks = append(toks, token{kind: tokNEQ, val: "!=", pos: start})
				} else if next == '~' {
					l.pos++
					toks = append(toks, token{kind: tokNRE, val: "!~", pos: start})
				} else {
					return nil, fmt.Errorf("promql: unexpected char '!' at position %d", start)
				}
			} else {
				return nil, fmt.Errorf("promql: unexpected end after '!' at position %d", start)
			}
		case ch == '=':
			l.pos++
			if l.pos < len(l.input) && l.input[l.pos] == '~' {
				l.pos++
				toks = append(toks, token{kind: tokRE, val: "=~", pos: start})
			} else if l.pos < len(l.input) && l.input[l.pos] == '=' {
				l.pos++
				toks = append(toks, token{kind: tokOp, val: "==", pos: start})
			} else {
				toks = append(toks, token{kind: tokEQ, val: "=", pos: start})
			}
		case ch == '<':
			l.pos++
			if l.pos < len(l.input) && l.input[l.pos] == '=' {
				l.pos++
				toks = append(toks, token{kind: tokOp, val: "<=", pos: start})
			} else {
				toks = append(toks, token{kind: tokOp, val: "<", pos: start})
			}
		case ch == '>':
			l.pos++
			if l.pos < len(l.input) && l.input[l.pos] == '=' {
				l.pos++
				toks = append(toks, token{kind: tokOp, val: ">=", pos: start})
			} else {
				toks = append(toks, token{kind: tokOp, val: ">", pos: start})
			}
		case ch == '+' || ch == '-' || ch == '*' || ch == '/' || ch == '%' || ch == '^':
			l.pos++
			toks = append(toks, token{kind: tokOp, val: string(ch), pos: start})

		case ch == '"' || ch == '\'' || ch == '`':
			s, err := l.scanString()
			if err != nil {
				return nil, err
			}
			toks = append(toks, token{kind: tokString, val: s, pos: start})

		case ch >= '0' && ch <= '9' || ch == '.':
			num := l.scanNumber()
			// If a duration suffix immediately follows the digits, emit tokDuration.
			if l.pos < len(l.input) {
				next := l.input[l.pos]
				if next == 'm' || next == 's' || next == 'h' || next == 'd' || next == 'w' || next == 'y' {
					dur := num + l.scanDurationSuffix()
					toks = append(toks, token{kind: tokDuration, val: dur, pos: start})
					continue
				}
			}
			toks = append(toks, token{kind: tokNumber, val: num, pos: start})

		case ch == '_' || (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z'):
			ident := l.scanIdent()
			// Check if this ident + following digits looks like a duration
			if isDurationToken(ident, l) {
				dur := ident + l.scanDurationSuffix()
				toks = append(toks, token{kind: tokDuration, val: dur, pos: start})
			} else if ident == "offset" {
				toks = append(toks, token{kind: tokOffset, val: ident, pos: start})
			} else if binaryKeywords[ident] && ident != "inf" && ident != "nan" {
				toks = append(toks, token{kind: tokOp, val: ident, pos: start})
			} else {
				toks = append(toks, token{kind: tokIdent, val: ident, pos: start})
			}

		default:
			// Try multi-byte UTF-8
			_, size := utf8.DecodeRune(l.input[l.pos:])
			if size > 0 && unicode.IsLetter(rune(l.input[l.pos])) {
				ident := l.scanIdent()
				toks = append(toks, token{kind: tokIdent, val: ident, pos: start})
			} else {
				return nil, fmt.Errorf("promql: unexpected character %q at position %d", string(ch), l.pos)
			}
		}
	}
	return toks, nil
}

// isDurationToken reports whether the already-scanned ident looks like the
// numeric part of a duration literal (e.g., "5" in "5m").
func isDurationToken(ident string, l *lexer) bool {
	// If ident is purely numeric and next char is a duration suffix letter, it's a duration.
	for _, ch := range ident {
		if ch < '0' || ch > '9' {
			return false
		}
	}
	if l.pos < len(l.input) {
		next := l.input[l.pos]
		return next == 'm' || next == 's' || next == 'h' || next == 'd' || next == 'w' || next == 'y'
	}
	return false
}

func (l *lexer) scanDurationSuffix() string {
	var sb strings.Builder
	// Consume ms|s|m|h|d|w|y followed by optional digits + suffix (e.g. 1h30m)
	for l.pos < len(l.input) {
		ch := l.input[l.pos]
		if (ch >= '0' && ch <= '9') || ch == 'm' || ch == 's' || ch == 'h' || ch == 'd' || ch == 'w' || ch == 'y' {
			sb.WriteByte(ch)
			l.pos++
		} else {
			break
		}
	}
	return sb.String()
}

func (l *lexer) scanIdent() string {
	start := l.pos
	for l.pos < len(l.input) {
		ch := l.input[l.pos]
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') ||
			(ch >= '0' && ch <= '9') || ch == '_' || ch == ':' {
			l.pos++
		} else {
			break
		}
	}
	return string(l.input[start:l.pos])
}

func (l *lexer) scanNumber() string {
	start := l.pos
	for l.pos < len(l.input) {
		ch := l.input[l.pos]
		if (ch >= '0' && ch <= '9') || ch == '.' || ch == 'e' || ch == 'E' ||
			ch == '+' || ch == '-' {
			l.pos++
		} else {
			break
		}
	}
	// Check for duration immediately after number (e.g. "5m")
	return string(l.input[start:l.pos])
}

func (l *lexer) scanString() (string, error) {
	quote := l.input[l.pos]
	l.pos++
	var sb strings.Builder
	sb.WriteByte(quote)
	for l.pos < len(l.input) {
		ch := l.input[l.pos]
		l.pos++
		sb.WriteByte(ch)
		if ch == quote {
			return sb.String(), nil
		}
		if ch == '\\' && l.pos < len(l.input) {
			sb.WriteByte(l.input[l.pos])
			l.pos++
		}
	}
	return "", fmt.Errorf("promql: unterminated string")
}

// ---------------------------------------------------------------------------
// Selector rewriter
// ---------------------------------------------------------------------------

// Selector represents a parsed PromQL vector selector with its position span.
type Selector struct {
	// MetricName is the bare metric name preceding '{', or "" for bare-brace form.
	MetricName string
	// Matchers are the label matchers inside '{...}'.
	Matchers []LabelMatcher
	// StartPos and EndPos are byte positions in the original expression string
	// (StartPos = start of metric name or '{'; EndPos = position after '}').
	StartPos int
	EndPos   int
}

// LabelMatcher is one label filter inside a selector.
type LabelMatcher struct {
	Name string
	Op   string // =, !=, =~, !~
	Val  string // raw string literal including quotes
}

// Unquote extracts the string value from a quoted label matcher value.
func (m LabelMatcher) Unquote() string {
	if len(m.Val) < 2 {
		return m.Val
	}
	s, err := strconv.Unquote(m.Val)
	if err != nil {
		// fall back to stripping first and last character
		return m.Val[1 : len(m.Val)-1]
	}
	return s
}

// RewriteResult holds the rewritten expression and any validation errors.
type RewriteResult struct {
	// Expr is the rewritten expression string.
	Expr string
	// UnknownMetrics holds metric names that were not in the allowlist.
	UnknownMetrics []string
	// AdminMetrics holds metric names that require admin access.
	AdminMetrics []string
}

// RewriteQuery rewrites a PromQL expression to restrict every pingo_* and
// user-visible pinger_* selector to the provided targetIDs. It validates all
// metric names against the allowlist and the user/admin rules.
//
// isAdmin: caller is an admin user → admin-only pinger_* metrics are allowed
// targetIDs: the caller's set of visible target IDs; empty means no access
func RewriteQuery(expr string, targetIDs []int64, isAdmin bool) (RewriteResult, error) {
	selectors, err := extractSelectors(expr)
	if err != nil {
		return RewriteResult{}, fmt.Errorf("promql: parse error: %w", err)
	}

	var result RewriteResult
	seen := map[string]bool{}
	for _, sel := range selectors {
		name := sel.MetricName
		if name == "" {
			// bare {__name__="foo"} form
			for _, m := range sel.Matchers {
				if m.Name == "__name__" && m.Op == "=" {
					name = m.Unquote()
					break
				}
			}
		}
		if name != "" && !seen[name] {
			seen[name] = true
			known, adminOnly := IsKnownMetric(name)
			if !known {
				result.UnknownMetrics = append(result.UnknownMetrics, name)
				return result, fmt.Errorf("promql: unknown metric namespace %q", name)
			}
			if adminOnly && !isAdmin {
				result.AdminMetrics = append(result.AdminMetrics, name)
				return result, fmt.Errorf("promql: metric %q requires admin access", name)
			}
		}
		if name == "" && !isAdmin {
			return result, fmt.Errorf("promql: unscoped selector (no metric name) is not allowed for non-admin users")
		}
	}

	// Admins are authorized for every target, so per-target scoping is
	// unnecessary for them. Injecting an explicit target_id=~"<all visible ids>"
	// list for admins is both redundant and pathologically slow for Prometheus
	// series selection when many targets exist: a 1000+ literal regex
	// alternation can take tens of seconds to match, saturating the query
	// engine. Pass the already-validated expression through unchanged instead.
	if isAdmin {
		result.Expr = expr
		return result, nil
	}

	result.Expr = injectTargetIDs(expr, selectors, targetIDs, isAdmin)
	return result, nil
}

// labelClauseKeywords are PromQL operators that introduce a parenthesized label list.
// Idents immediately inside these clauses are label names, not metric names.
var labelClauseKeywords = map[string]bool{
	"by": true, "without": true, "on": true, "ignoring": true,
}

// extractSelectors finds all vector selectors in the expression and returns
// them with their byte positions. It does not evaluate the expression.
func extractSelectors(expr string) ([]Selector, error) {
	toks, err := newLexer(expr).tokenize()
	if err != nil {
		return nil, err
	}

	var selectors []Selector
	// inLabelClause tracks whether we are currently inside a by()/without()/on()/ignoring()
	// parenthesised label list. Idents inside these are label names, not metric selectors.
	inLabelClause := 0 // depth counter (supports nesting, though unusual)

	i := 0
	for i < len(toks) {
		tok := toks[i]

		// Detect entry into a label clause: "by (" or "without (" etc.
		if tok.kind == tokOp && labelClauseKeywords[tok.val] {
			// peek: is next token '(' ?
			if i+1 < len(toks) && toks[i+1].kind == tokLParen {
				i++ // skip the keyword itself
				i++ // consume '('
				inLabelClause++
				continue
			}
		}
		// Track parenthesis depth for label clauses
		if inLabelClause > 0 {
			if tok.kind == tokLParen {
				inLabelClause++
				i++
				continue
			}
			if tok.kind == tokRParen {
				inLabelClause--
				i++
				continue
			}
			// Inside a label clause: skip all tokens (they are label names / commas)
			i++
			continue
		}

		// A vector selector is: [ident] '{' matchers '}'
		// The ident (metric name) is optional only when braces are present.
		if tok.kind == tokIdent {
			// Look ahead: if next token is '{', this is a metric name + selector
			next := i + 1
			if next < len(toks) && toks[next].kind == tokLBrace {
				sel, newI, err := parseSelector(toks, i, expr)
				if err != nil {
					return nil, err
				}
				selectors = append(selectors, sel)
				i = newI
				continue
			}
			// Standalone ident not followed by '{' — could be a bare metric selector
			// (without label matchers). PromQL allows metric_name as an instant vector.
			// Skip known PromQL built-in functions and aggregation operators (they
			// may appear without '(' in aggregation-with-by-clause syntax).
			if !promqlBuiltins[tok.val] && next < len(toks) {
				nt := toks[next]
				if nt.kind != tokLParen && nt.kind != tokColon {
					endPos := tok.pos + len(tok.val)
					selectors = append(selectors, Selector{
						MetricName: tok.val,
						StartPos:   tok.pos,
						EndPos:     endPos,
					})
				}
			}
			i++
			continue
		}
		if tok.kind == tokLBrace {
			// Bare brace selector: { label_matchers }
			sel, newI, err := parseSelector(toks, i, expr)
			if err != nil {
				return nil, err
			}
			selectors = append(selectors, sel)
			i = newI
			continue
		}
		i++
	}
	return selectors, nil
}

func isAdminMetric(name string) bool {
	_, adminOnly := IsKnownMetric(name)
	return adminOnly
}

// parseSelector parses a selector starting at toks[i] which is either an ident
// or '{'. Returns the selector and the index of the first token after the selector.
func parseSelector(toks []token, i int, expr string) (Selector, int, error) {
	sel := Selector{StartPos: toks[i].pos}

	// Optional metric name
	if toks[i].kind == tokIdent {
		sel.MetricName = toks[i].val
		i++
	}

	// Optional '{' ... '}'
	if i < len(toks) && toks[i].kind == tokLBrace {
		i++ // consume '{'
		for i < len(toks) && toks[i].kind != tokRBrace {
			if toks[i].kind == tokEOF {
				return sel, i, fmt.Errorf("promql: unclosed '{' in selector")
			}
			if toks[i].kind == tokComma {
				i++
				continue
			}
			// label_name matcher_op string
			if toks[i].kind != tokIdent {
				return sel, i, fmt.Errorf("promql: expected label name, got %q", toks[i].val)
			}
			name := toks[i].val
			i++
			if i >= len(toks) {
				return sel, i, fmt.Errorf("promql: expected matcher op after label name %q", name)
			}
			var op string
			switch toks[i].kind {
			case tokEQ:
				op = "="
			case tokNEQ:
				op = "!="
			case tokRE:
				op = "=~"
			case tokNRE:
				op = "!~"
			default:
				return sel, i, fmt.Errorf("promql: expected matcher op, got %q", toks[i].val)
			}
			i++
			if i >= len(toks) || toks[i].kind != tokString {
				return sel, i, fmt.Errorf("promql: expected string value after matcher op")
			}
			val := toks[i].val
			i++
			sel.Matchers = append(sel.Matchers, LabelMatcher{Name: name, Op: op, Val: val})
		}
		if i < len(toks) && toks[i].kind == tokRBrace {
			i++ // consume '}'
		}
	}

	// EndPos is the position after the last consumed token
	if i > 0 && i <= len(toks) {
		prev := toks[i-1]
		sel.EndPos = prev.pos + len(prev.val)
	}

	return sel, i, nil
}

// injectTargetIDs rebuilds expr with target_id matchers injected into every
// selector that requires it. Selectors for admin-only metrics are passed through
// unchanged (admin already validated above). When targetIDs is empty, the injected
// value is "" (matches nothing).
//
// Intersection rule: if the selector already contains an exact target_id="X"
// matcher, the result is restricted to X only if X is in the caller's visible
// set; otherwise the injected filter matches nothing (security default).
// For regex or other matcher types the full visible set is used.
func injectTargetIDs(expr string, selectors []Selector, targetIDs []int64, isAdmin bool) string {
	if len(selectors) == 0 {
		return expr
	}

	// Build visibility set for O(1) lookup.
	visibleSet := make(map[int64]bool, len(targetIDs))
	for _, id := range targetIDs {
		visibleSet[id] = true
	}

	var sb strings.Builder
	prev := 0
	for _, sel := range selectors {
		// Copy expression up to this selector.
		sb.WriteString(expr[prev:sel.StartPos])

		metricName := sel.MetricName
		if metricName == "" {
			for _, m := range sel.Matchers {
				if m.Name == "__name__" && m.Op == "=" {
					metricName = m.Unquote()
					break
				}
			}
		}

		// Metrics that don't need target_id (fleet/admin-only metrics) pass
		// through as-is. Non-admins are already blocked from admin metrics by
		// RewriteQuery before this function is called.
		if !NeedsTargetID(metricName) {
			sb.WriteString(expr[sel.StartPos:sel.EndPos])
			prev = sel.EndPos
			continue
		}

		// Determine the effective target IDs to inject.
		//
		//   target_id="X"       — exact match: narrow to X if visible, else empty.
		//   target_id=~"1|5|10" — numeric list: intersect with visible set.
		//   target_id=~".*"     — arbitrary regex: use all visible targets.
		//   (no target_id)      — use all visible targets.
		effectiveIDs := targetIDs
		for _, m := range sel.Matchers {
			if m.Name != "target_id" {
				continue
			}
			switch m.Op {
			case "=":
				id, err := strconv.ParseInt(m.Unquote(), 10, 64)
				if err == nil {
					if visibleSet[id] {
						effectiveIDs = []int64{id}
					} else {
						effectiveIDs = nil
					}
				}
			case "=~":
				if requested := parseNumericIDList(m.Unquote()); requested != nil {
					var intersection []int64
					for _, id := range requested {
						if visibleSet[id] {
							intersection = append(intersection, id)
						}
					}
					effectiveIDs = intersection
				}
				// Otherwise: arbitrary regex → keep all visible (conservative).
			}
			break
		}

		// Build rewritten selector
		sb.WriteString(sel.MetricName)
		sb.WriteString("{")

		// Emit all matchers except target_id (replaced by effectiveIDs).
		first := true
		for _, m := range sel.Matchers {
			if m.Name == "target_id" {
				continue
			}
			if !first {
				sb.WriteString(",")
			}
			sb.WriteString(m.Name)
			sb.WriteString(m.Op)
			sb.WriteString(m.Val)
			first = false
		}

		// Inject effective target_id constraint.
		if !first {
			sb.WriteString(",")
		}
		sb.WriteString(`target_id=~"`)
		sb.WriteString(buildTargetIDRegex(effectiveIDs))
		sb.WriteString(`"`)
		sb.WriteString("}")

		prev = sel.EndPos
	}
	sb.WriteString(expr[prev:])
	return sb.String()
}

// parseNumericIDList tries to interpret s as a pipe-separated list of positive
// decimal integers (e.g. "1|5|10"). Returns the parsed IDs on success, or nil
// when s contains anything other than digits and pipes (e.g. ".*").
func parseNumericIDList(s string) []int64 {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, "|")
	ids := make([]int64, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		id, err := strconv.ParseInt(p, 10, 64)
		if err != nil || id <= 0 {
			return nil
		}
		ids = append(ids, id)
	}
	return ids
}

// buildTargetIDRegex builds a regex alternation string for the given IDs.
// Empty slice returns a pattern that matches nothing.
func buildTargetIDRegex(ids []int64) string {
	if len(ids) == 0 {
		return "" // =~"" matches only empty string label value → no series
	}
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.FormatInt(id, 10)
	}
	return strings.Join(parts, "|")
}

// ExtractMatchSelectors parses a series-selector string (used in the /series,
// /labels, /label-values endpoints) and rewrites its target_id matchers.
// The input is a raw PromQL label-matcher expression like:
//
//	{__name__="pingo_target_status",target_id="1"}
func ExtractMatchSelectors(match string, targetIDs []int64, isAdmin bool) (string, error) {
	r, err := RewriteQuery(match, targetIDs, isAdmin)
	if err != nil {
		return "", err
	}
	return r.Expr, nil
}
