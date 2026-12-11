package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"pinger/backend/internal/auth"
	"pinger/backend/internal/config"
	"pinger/backend/internal/domain"
	"pinger/backend/internal/reports"
)

func TestReportJobCreateHandlerRejectsWhenReportsDisabled(t *testing.T) {
	gin.SetMode(gin.TestMode)

	disabled := false
	cfg := &config.Config{Report: config.ReportConfig{Enabled: &disabled}}

	r := gin.New()
	handler := reportJobCreateHandler(artifactDownloadStore{}, cfg)
	r.POST("/report-jobs", func(c *gin.Context) {
		c.Set(auth.CtxUserID, int64(1))
		c.Set(auth.CtxRole, "admin")
		handler(c)
	})

	req := httptest.NewRequest(http.MethodPost, "/report-jobs", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, http.StatusServiceUnavailable, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), reports.ErrCodeReportsDisabled) {
		t.Fatalf("body = %s, want error_code %q", rec.Body.String(), reports.ErrCodeReportsDisabled)
	}
}

func TestReportJobRerunHandlerRejectsWhenReportsDisabled(t *testing.T) {
	gin.SetMode(gin.TestMode)

	disabled := false
	cfg := &config.Config{Report: config.ReportConfig{Enabled: &disabled}}

	r := gin.New()
	handler := reportJobRerunHandler(artifactDownloadStore{}, cfg)
	r.POST("/report-jobs/:id/rerun", func(c *gin.Context) {
		c.Set(auth.CtxUserID, int64(1))
		c.Set(auth.CtxRole, "admin")
		handler(c)
	})

	req := httptest.NewRequest(http.MethodPost, "/report-jobs/job-1/rerun", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, http.StatusServiceUnavailable, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), reports.ErrCodeReportsDisabled) {
		t.Fatalf("body = %s, want error_code %q", rec.Body.String(), reports.ErrCodeReportsDisabled)
	}
}

func TestReportJobCreateHandlerProceedsWhenReportsEnabledOmitted(t *testing.T) {
	gin.SetMode(gin.TestMode)

	// Enabled is nil (omitted) — must resolve to enabled and reach the normal
	// validation path (invalid body → 400 invalid_period), never the 503 gate.
	cfg := &config.Config{}

	r := gin.New()
	handler := reportJobCreateHandler(artifactDownloadStore{}, cfg)
	r.POST("/report-jobs", func(c *gin.Context) {
		c.Set(auth.CtxUserID, int64(1))
		c.Set(auth.CtxRole, "admin")
		handler(c)
	})

	req := httptest.NewRequest(http.MethodPost, "/report-jobs", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code == http.StatusServiceUnavailable {
		t.Fatalf("omitted report.enabled must not trigger the disabled gate; got 503: %s", rec.Body.String())
	}
}

type artifactDownloadStore struct {
	reports.PreviewStore
	artifacts []domain.ReportArtifact
	err       error
}

func (s artifactDownloadStore) GetArtifacts(context.Context, string, int64, bool) ([]domain.ReportArtifact, error) {
	return s.artifacts, s.err
}

func TestArtifactDownloadUsesRequestedArtifactStorageKey(t *testing.T) {
	gin.SetMode(gin.TestMode)

	const jobID = "job-1"
	storage := reports.NewStorage(t.TempDir())
	if _, _, err := storage.WriteArtifact(jobID, "analysis.json", []byte(`{"wrong":true}`)); err != nil {
		t.Fatalf("write json artifact: %v", err)
	}
	if _, _, err := storage.WriteArtifact(jobID, "report.xlsx", []byte("xlsx-bytes")); err != nil {
		t.Fatalf("write xlsx artifact: %v", err)
	}

	store := artifactDownloadStore{
		artifacts: []domain.ReportArtifact{
			{
				ID:         "art-json",
				JobID:      jobID,
				Format:     "json",
				StorageKey: jobID + "/analysis.json",
				CreatedAt:  time.Date(2026, 6, 25, 12, 0, 0, 0, time.UTC),
			},
			{
				ID:         "art-xlsx",
				JobID:      jobID,
				Format:     "xlsx",
				StorageKey: jobID + "/report.xlsx",
				CreatedAt:  time.Date(2026, 6, 25, 12, 1, 0, 0, time.UTC),
			},
		},
	}

	r := gin.New()
	handler := artifactDownloadHandler(store, storage)
	r.GET("/report-jobs/:id/artifacts/:artifactId/download", func(c *gin.Context) {
		c.Set(auth.CtxUserID, int64(1))
		c.Set(auth.CtxRole, "admin")
		handler(c)
	})

	req := httptest.NewRequest(http.MethodGet, "/report-jobs/"+jobID+"/artifacts/art-xlsx/download", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := rec.Body.String(); got != "xlsx-bytes" {
		t.Fatalf("body = %q, want xlsx artifact bytes", got)
	}
	if got := rec.Header().Get("Content-Type"); !strings.Contains(got, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet") {
		t.Fatalf("Content-Type = %q, want XLSX type", got)
	}
	if got := rec.Header().Get("Content-Disposition"); !strings.Contains(got, "report.xlsx") {
		t.Fatalf("Content-Disposition = %q, want report.xlsx filename", got)
	}
}

func TestArtifactDownloadRejectsStorageKeyOutsideJob(t *testing.T) {
	gin.SetMode(gin.TestMode)

	const jobID = "job-1"
	storage := reports.NewStorage(t.TempDir())
	store := artifactDownloadStore{
		artifacts: []domain.ReportArtifact{{
			ID:         "art-xlsx",
			JobID:      jobID,
			Format:     "xlsx",
			StorageKey: "other-job/report.xlsx",
			CreatedAt:  time.Date(2026, 6, 25, 12, 1, 0, 0, time.UTC),
		}},
	}

	r := gin.New()
	handler := artifactDownloadHandler(store, storage)
	r.GET("/report-jobs/:id/artifacts/:artifactId/download", func(c *gin.Context) {
		c.Set(auth.CtxUserID, int64(1))
		c.Set(auth.CtxRole, "admin")
		handler(c)
	})

	req := httptest.NewRequest(http.MethodGet, "/report-jobs/"+jobID+"/artifacts/art-xlsx/download", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestZipEntryName_DeduplicatesSharedTitles(t *testing.T) {
	used := map[string]int{}
	first := zipEntryName("דוח שבועי", "xlsx", used)
	second := zipEntryName("דוח שבועי", "xlsx", used)
	third := zipEntryName("דוח שבועי", "xlsx", used)

	if first != "דוח שבועי.xlsx" {
		t.Errorf("first = %q, want \"דוח שבועי.xlsx\"", first)
	}
	if second != "דוח שבועי (2).xlsx" {
		t.Errorf("second = %q, want \"דוח שבועי (2).xlsx\"", second)
	}
	if third != "דוח שבועי (3).xlsx" {
		t.Errorf("third = %q, want \"דוח שבועי (3).xlsx\"", third)
	}
}

func TestZipEntryName_DeduplicationIsCaseInsensitive(t *testing.T) {
	used := map[string]int{}
	first := zipEntryName("Report", "xlsx", used)
	second := zipEntryName("REPORT", "xlsx", used)

	if first == second {
		t.Fatalf("expected distinct names, got %q twice", first)
	}
	if second != "REPORT (2).xlsx" {
		t.Errorf("second = %q, want \"REPORT (2).xlsx\"", second)
	}
}

func TestZipEntryName_BlankTitleFallsBackToReport(t *testing.T) {
	used := map[string]int{}
	name := zipEntryName("", "xlsx", used)
	if name != "report.xlsx" {
		t.Errorf("name = %q, want \"report.xlsx\"", name)
	}
}

func TestZipEntryName_BlankFormatFallsBackToBin(t *testing.T) {
	used := map[string]int{}
	name := zipEntryName("My Report", "", used)
	if name != "My Report.bin" {
		t.Errorf("name = %q, want \"My Report.bin\"", name)
	}
}

func TestSanitizeFilename_StripsIllegalWindowsCharacters(t *testing.T) {
	got := sanitizeFilename(`a/b\c:d*e?f"g<h>i|j`)
	want := "a-b-c-d-e-f-g-h-i-j"
	if got != want {
		t.Errorf("sanitizeFilename = %q, want %q", got, want)
	}
}
