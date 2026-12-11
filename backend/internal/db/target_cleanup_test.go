package db

import (
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"pinger/backend/internal/config"
	"pinger/backend/internal/metrics"
)

func TestStoreDeleteTargetOwnsPrometheusTargetMetricsCleanup(t *testing.T) {
	t.Parallel()

	if !functionCalls(t, "targets.go", "DeleteTarget", "DeleteTargetMetrics") {
		t.Fatal("Store.DeleteTarget must call metrics.DeleteTargetMetrics after deleting the target")
	}
	if functionCalls(t, "target_cleanup.go", "finalizeTargetCleanup", "DeleteTargetMetrics") {
		t.Fatal("finalizeTargetCleanup must call Store.DeleteTarget instead of deleting metrics directly")
	}
	if !functionCalls(t, "target_cleanup.go", "finalizeTargetCleanup", "DeleteTarget") {
		t.Fatal("finalizeTargetCleanup must route orphan target deletion through Store.DeleteTarget")
	}
}

func TestDeletePathsFinalizeOrphanTargetMetricsCleanup(t *testing.T) {
	t.Parallel()

	required := map[string]string{
		"devices.go:UpdateDeviceWithIP": "finalizeTargetCleanup",
		"devices.go:DeleteDevice":       "finalizeTargetCleanup",
		"panels.go:DeletePanel":         "finalizeTargetCleanup",
		"dashboards.go:DeleteDashboard": "finalizeTargetCleanup",
	}

	for location, callName := range required {
		fileName, funcName := splitFunctionLocation(t, location)
		if !functionCalls(t, fileName, funcName, callName) {
			t.Fatalf("%s must call %s so orphaned target Prometheus series are deleted", location, callName)
		}
	}
}

func TestDeleteTargetRemovesPrometheusMetrics(t *testing.T) {
	dsn := os.Getenv("PINGER_TEST_DB_DSN")
	if dsn == "" {
		t.Skip("set PINGER_TEST_DB_DSN to run PostgreSQL-backed target deletion test")
	}

	t.Cleanup(resetPerTargetMetricsForTest)
	resetPerTargetMetricsForTest()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	store := MustOpen(config.DBConfig{
		DSN:                      dsn,
		MaxConns:                 4,
		MinConns:                 0,
		MaxConnLifetimeMinutes:   30,
		MaxConnIdleTimeMinutes:   5,
		HealthCheckPeriodMinutes: 1,
	})
	defer store.Close()
	store.RunMigrations(ctx)

	ip := testTargetIP()
	target, err := store.CreateTarget(ctx, ip)
	if err != nil {
		t.Fatalf("create target: %v", err)
	}

	idStr := strconv.FormatInt(target.ID, 10)
	metrics.TargetStatus.WithLabelValues(idStr, target.IP).Set(2)
	if count := collectMetricCount(metrics.TargetStatus); count != 1 {
		t.Fatalf("status metric count before delete = %d, want 1", count)
	}

	deleted, err := store.DeleteTarget(ctx, target.ID)
	if err != nil {
		t.Fatalf("delete target: %v", err)
	}
	if !deleted {
		t.Fatal("delete target reported no deleted row")
	}

	if count := collectMetricCount(metrics.TargetStatus); count != 0 {
		t.Fatalf("status metric count after delete = %d, want 0", count)
	}
}

func testTargetIP() string {
	n := time.Now().UnixNano()
	return fmt.Sprintf("198.51.%d.%d", (n/254)%254, (n%254)+1)
}

func resetPerTargetMetricsForTest() {
	metrics.TargetStatus.Reset()
	metrics.TargetRTT.Reset()
}

func collectMetricCount(collector prometheus.Collector) int {
	ch := make(chan prometheus.Metric)
	go func() {
		collector.Collect(ch)
		close(ch)
	}()

	count := 0
	for range ch {
		count++
	}
	return count
}

func splitFunctionLocation(t *testing.T, location string) (string, string) {
	t.Helper()

	for index, r := range location {
		if r == ':' {
			return location[:index], location[index+1:]
		}
	}
	t.Fatalf("invalid function location %q", location)
	return "", ""
}

func functionCalls(t *testing.T, fileName, funcName, callName string) bool {
	t.Helper()

	fileSet := token.NewFileSet()
	path := filepath.Join(".", fileName)
	file, err := parser.ParseFile(fileSet, path, nil, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}

	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != funcName {
			continue
		}

		found := false
		ast.Inspect(fn.Body, func(node ast.Node) bool {
			if found {
				return false
			}
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			if selector, ok := call.Fun.(*ast.SelectorExpr); ok && selector.Sel.Name == callName {
				found = true
				return false
			}
			if ident, ok := call.Fun.(*ast.Ident); ok && ident.Name == callName {
				found = true
				return false
			}
			return true
		})
		return found
	}

	t.Fatalf("function %s not found in %s", funcName, fileName)
	return false
}
