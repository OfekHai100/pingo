package api

import (
	"archive/zip"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"pinger/backend/internal/auth"
	"pinger/backend/internal/config"
	"pinger/backend/internal/domain"
	"pinger/backend/internal/reports"
)

// reportJobStore is the db.Store subset the job handlers require.
// It combines reports.ServiceStore with the reports.PreviewStore (which adds Store).
type reportJobStore interface {
	reports.PreviewStore
}

// jobErrorResponse maps a *reports.JobError to the canonical JSON error shape.
func jobErrorResponse(c *gin.Context, status int, je *reports.JobError) {
	c.JSON(status, gin.H{"error_code": je.Code, "message": je.Message})
}

// ---------------------------------------------------------------------------
// POST /api/report-jobs/preview
// ---------------------------------------------------------------------------

func reportJobPreviewHandler(store reportJobStore, cfg *config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		var inp reports.CreateJobInput
		if err := c.ShouldBindJSON(&inp); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error_code": reports.ErrCodeInvalidPeriod, "message": "invalid request body: " + err.Error()})
			return
		}

		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)
		isAdmin := role == "admin"

		ctx, cancel := reportAnalysisContext(c)
		defer cancel()

		ra, je := reports.QuickPreview(ctx, store, inp, userID, isAdmin)
		if je != nil {
			status := http.StatusBadRequest
			if je.Code == reports.ErrCodeScopeForbidden {
				status = http.StatusForbidden
			}
			jobErrorResponse(c, status, je)
			return
		}
		c.JSON(http.StatusOK, ra)
	}
}

// ---------------------------------------------------------------------------
// POST /api/report-jobs  → 202 Accepted
// ---------------------------------------------------------------------------

func reportJobCreateHandler(store reportJobStore, cfg *config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !cfg.Report.EffectiveEnabled() {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error_code": reports.ErrCodeReportsDisabled, "message": "the report subsystem is disabled (report.enabled=false)"})
			return
		}

		var inp reports.CreateJobInput
		if err := c.ShouldBindJSON(&inp); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error_code": reports.ErrCodeInvalidPeriod, "message": "invalid request body: " + err.Error()})
			return
		}

		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)
		isAdmin := role == "admin"

		ctx, cancel := dbReadContext(c)
		defer cancel()

		job, je := reports.EnqueueJob(ctx, store, inp, userID, isAdmin)
		if je != nil {
			status := http.StatusBadRequest
			if je.Code == reports.ErrCodeScopeForbidden {
				status = http.StatusForbidden
			}
			jobErrorResponse(c, status, je)
			return
		}
		c.JSON(http.StatusAccepted, job)
	}
}

// ---------------------------------------------------------------------------
// GET /api/report-jobs
// ---------------------------------------------------------------------------

func reportJobListHandler(store reportJobStore) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)
		isAdmin := role == "admin"

		ctx, cancel := dbReadContext(c)
		defer cancel()

		jobs, err := store.ListJobs(ctx, userID, isAdmin)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error_code": "internal_error", "message": "failed to list jobs"})
			return
		}
		if jobs == nil {
			jobs = []domain.ReportJob{}
		}
		c.JSON(http.StatusOK, jobs)
	}
}

// ---------------------------------------------------------------------------
// GET /api/report-jobs/:id
// ---------------------------------------------------------------------------

func reportJobDetailHandler(store reportJobStore) gin.HandlerFunc {
	return func(c *gin.Context) {
		jobID := c.Param("id")
		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)
		isAdmin := role == "admin"

		ctx, cancel := dbReadContext(c)
		defer cancel()

		job, err := store.GetJob(ctx, jobID, userID, isAdmin)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				c.JSON(http.StatusNotFound, gin.H{"error_code": "not_found", "message": "job not found"})
			} else {
				c.JSON(http.StatusInternalServerError, gin.H{"error_code": "internal_error", "message": "failed to get job"})
			}
			return
		}
		c.JSON(http.StatusOK, job)
	}
}

// ---------------------------------------------------------------------------
// POST /api/report-jobs/:id/cancel
// ---------------------------------------------------------------------------

func reportJobCancelHandler(store reportJobStore) gin.HandlerFunc {
	return func(c *gin.Context) {
		jobID := c.Param("id")
		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)
		isAdmin := role == "admin"

		ctx, cancel := dbReadContext(c)
		defer cancel()

		if err := store.RequestCancellation(ctx, jobID, userID, isAdmin); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				c.JSON(http.StatusNotFound, gin.H{"error_code": "not_found", "message": "job not found"})
			} else if errors.Is(err, domain.ErrJobNotCancellable) {
				c.JSON(http.StatusConflict, gin.H{
					"error_code": reports.ErrCodeJobNotCancellable,
					"message":    "job is already in a terminal state",
				})
			} else {
				c.JSON(http.StatusInternalServerError, gin.H{"error_code": "internal_error", "message": "failed to request cancellation"})
			}
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

// ---------------------------------------------------------------------------
// POST /api/report-jobs/:id/rerun
// ---------------------------------------------------------------------------

func reportJobRerunHandler(store reportJobStore, cfg *config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !cfg.Report.EffectiveEnabled() {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error_code": reports.ErrCodeReportsDisabled, "message": "the report subsystem is disabled (report.enabled=false)"})
			return
		}

		jobID := c.Param("id")
		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)
		isAdmin := role == "admin"

		ctx, cancel := dbReadContext(c)
		defer cancel()

		newJob, err := store.RerunJob(ctx, jobID, userID, isAdmin)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				c.JSON(http.StatusNotFound, gin.H{"error_code": "not_found", "message": "job not found"})
			} else {
				c.JSON(http.StatusInternalServerError, gin.H{"error_code": "internal_error", "message": "failed to rerun job"})
			}
			return
		}
		c.JSON(http.StatusAccepted, newJob)
	}
}

// ---------------------------------------------------------------------------
// DELETE /api/report-jobs/:id
// ---------------------------------------------------------------------------

func reportJobDeleteHandler(store reportJobStore, storage *reports.Storage) gin.HandlerFunc {
	return func(c *gin.Context) {
		jobID := c.Param("id")
		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)
		isAdmin := role == "admin"

		ctx, cancel := dbReadContext(c)
		defer cancel()

		if err := store.DeleteJob(ctx, jobID, userID, isAdmin); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				c.JSON(http.StatusNotFound, gin.H{"error_code": "not_found", "message": "job not found"})
			} else {
				c.JSON(http.StatusInternalServerError, gin.H{"error_code": "internal_error", "message": "failed to delete job"})
			}
			return
		}
		if storage != nil {
			storage.RemoveAll(jobID)
		}
		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

// ---------------------------------------------------------------------------
// GET /api/report-jobs/:id/artifacts
// ---------------------------------------------------------------------------

func reportJobArtifactsHandler(store reportJobStore) gin.HandlerFunc {
	return func(c *gin.Context) {
		jobID := c.Param("id")
		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)
		isAdmin := role == "admin"

		ctx, cancel := dbReadContext(c)
		defer cancel()

		arts, err := store.GetArtifacts(ctx, jobID, userID, isAdmin)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				c.JSON(http.StatusNotFound, gin.H{"error_code": "not_found", "message": "job not found"})
			} else {
				c.JSON(http.StatusInternalServerError, gin.H{"error_code": "internal_error", "message": "failed to list artifacts"})
			}
			return
		}
		if arts == nil {
			arts = []domain.ReportArtifact{}
		}
		c.JSON(http.StatusOK, arts)
	}
}

// ---------------------------------------------------------------------------
// GET /api/report-jobs/:id/artifacts/:artifactId/download
// ---------------------------------------------------------------------------

// artifactDownloadHandler serves the artifact binary from local storage.
// It requires an initialized Storage; if storage is nil it returns 501.
func artifactDownloadHandler(store reportJobStore, storage *reports.Storage) gin.HandlerFunc {
	return func(c *gin.Context) {
		if storage == nil {
			c.JSON(http.StatusNotImplemented, gin.H{"error_code": "storage_unavailable", "message": "artifact storage not configured"})
			return
		}

		jobID := c.Param("id")
		artifactID := c.Param("artifactId")

		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)
		isAdmin := role == "admin"

		ctx, cancel := dbReadContext(c)
		defer cancel()

		// Verify the caller owns the job.
		arts, err := store.GetArtifacts(ctx, jobID, userID, isAdmin)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				c.JSON(http.StatusNotFound, gin.H{"error_code": "not_found", "message": "job not found"})
			} else {
				c.JSON(http.StatusInternalServerError, gin.H{"error_code": "internal_error", "message": "failed to list artifacts"})
			}
			return
		}

		// Find the requested artifact by ID.
		var found *domain.ReportArtifact
		for i := range arts {
			if arts[i].ID == artifactID {
				found = &arts[i]
				break
			}
		}
		if found == nil {
			c.JSON(http.StatusNotFound, gin.H{"error_code": reports.ErrCodeArtifactNotFound, "message": "artifact not found"})
			return
		}

		filename, ok := artifactFilenameFromStorageKey(jobID, found.StorageKey)
		if !ok {
			c.JSON(http.StatusNotFound, gin.H{"error_code": reports.ErrCodeArtifactNotFound, "message": "artifact file not found"})
			return
		}

		data, readErr := storage.ReadArtifact(jobID, filename)
		if readErr != nil {
			c.JSON(http.StatusNotFound, gin.H{"error_code": reports.ErrCodeArtifactNotFound, "message": "artifact file not found"})
			return
		}

		contentType := artifactContentType(found.Format)
		c.Header("Content-Type", contentType)
		c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
		if found.Checksum != nil {
			c.Header("X-Checksum-SHA256", *found.Checksum)
		}
		c.Header("Last-Modified", found.CreatedAt.UTC().Format(time.RFC1123))
		c.Data(http.StatusOK, contentType, data)
	}
}

// ---------------------------------------------------------------------------
// POST /api/report-jobs/download-zip
// ---------------------------------------------------------------------------

type zipDownloadRequest struct {
	JobIDs []string `json:"job_ids" binding:"required,min=1"`
}

// reportJobsZipDownloadHandler bundles the artifact(s) of each requested job
// into a single zip stream. Requested job IDs the caller cannot see (or that
// have no artifact yet — still queued/running/failed/cancelled) are silently
// skipped rather than failing the whole request: the frontend only ever
// sends IDs from the caller's own already-filtered job list, so this is
// tolerance for a stale client-side selection, not an enumeration surface —
// visibility is still enforced per-job via store.GetJob/GetArtifacts exactly
// as in artifactDownloadHandler above.
func reportJobsZipDownloadHandler(store reportJobStore, storage *reports.Storage) gin.HandlerFunc {
	return func(c *gin.Context) {
		if storage == nil {
			c.JSON(http.StatusNotImplemented, gin.H{"error_code": "storage_unavailable", "message": "artifact storage not configured"})
			return
		}

		var req zipDownloadRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error_code": "invalid_request", "message": "job_ids is required"})
			return
		}
		if len(req.JobIDs) > 100 {
			c.JSON(http.StatusBadRequest, gin.H{"error_code": "invalid_request", "message": "too many jobs requested (max 100)"})
			return
		}

		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)
		isAdmin := role == "admin"

		ctx, cancel := dbReadContext(c)
		defer cancel()

		type plannedEntry struct {
			jobID     string
			filename  string // on-disk filename
			entryName string // name written inside the zip
		}
		var planned []plannedEntry
		usedNames := map[string]int{}

		for _, jobID := range req.JobIDs {
			job, err := store.GetJob(ctx, jobID, userID, isAdmin)
			if err != nil {
				continue
			}
			arts, err := store.GetArtifacts(ctx, jobID, userID, isAdmin)
			if err != nil {
				continue
			}
			for _, art := range arts {
				filename, ok := artifactFilenameFromStorageKey(jobID, art.StorageKey)
				if !ok {
					continue
				}
				planned = append(planned, plannedEntry{
					jobID:     jobID,
					filename:  filename,
					entryName: zipEntryName(job.Title, art.Format, usedNames),
				})
			}
		}

		if len(planned) == 0 {
			c.JSON(http.StatusNotFound, gin.H{"error_code": "not_found", "message": "no downloadable reports found"})
			return
		}

		// Read+write one artifact at a time rather than buffering every file
		// in memory up front — only the metadata pass above (job/artifact
		// rows) happens before we commit to a 200 response.
		c.Header("Content-Type", "application/zip")
		c.Header("Content-Disposition", `attachment; filename="reports.zip"`)
		c.Status(http.StatusOK)

		zw := zip.NewWriter(c.Writer)
		defer zw.Close()
		for _, e := range planned {
			data, readErr := storage.ReadArtifact(e.jobID, e.filename)
			if readErr != nil {
				continue
			}
			w, err := zw.Create(e.entryName)
			if err != nil {
				continue
			}
			_, _ = w.Write(data)
		}
	}
}

// zipEntryName builds a filesystem-safe filename for a job's artifact inside
// the zip, deduplicated against sibling entries already placed (e.g. two
// jobs sharing the same title get "Title.xlsx" and "Title (2).xlsx").
func zipEntryName(title, format string, used map[string]int) string {
	safe := sanitizeFilename(title)
	if safe == "" {
		safe = "report"
	}
	ext := format
	if ext == "" {
		ext = "bin"
	}
	base := safe + "." + ext
	key := strings.ToLower(base)
	used[key]++
	if n := used[key]; n > 1 {
		base = fmt.Sprintf("%s (%d).%s", safe, n, ext)
	}
	return base
}

// sanitizeFilename strips characters that are illegal in Windows filenames
// (this app is deployed exclusively on Windows Server).
func sanitizeFilename(name string) string {
	replacer := strings.NewReplacer(
		`/`, "-", `\`, "-", `:`, "-", `*`, "-", `?`, "-", `"`, "-", `<`, "-", `>`, "-", `|`, "-",
	)
	return strings.TrimSpace(replacer.Replace(name))
}

func artifactFilenameFromStorageKey(jobID, storageKey string) (string, bool) {
	prefix := jobID + "/"
	if !strings.HasPrefix(storageKey, prefix) {
		return "", false
	}
	filename := strings.TrimPrefix(storageKey, prefix)
	if filename == "" || strings.Contains(filename, "/") || strings.Contains(filename, `\`) {
		return "", false
	}
	return filename, true
}

func artifactContentType(format string) string {
	switch strings.ToLower(format) {
	case "json":
		return "application/json"
	case "xlsx":
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	case "csv":
		return "text/csv; charset=utf-8"
	default:
		return "application/octet-stream"
	}
}
