package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"pinger/backend/internal/auth"
	"pinger/backend/internal/domain"
)

// ---------------------------------------------------------------------------
// Mock store
// ---------------------------------------------------------------------------

type mockIncidentStore struct {
	incidents map[int64]*domain.Incident
	dbErr     error
}

func (m *mockIncidentStore) GetIncident(_ context.Context, id, _ int64, _ bool) (*domain.Incident, error) {
	if m.dbErr != nil {
		return nil, m.dbErr
	}
	inc, ok := m.incidents[id]
	if !ok {
		return nil, pgx.ErrNoRows
	}
	return inc, nil
}

func (m *mockIncidentStore) UpdateIncident(_ context.Context, id, userID int64, _ bool, patch domain.IncidentPatch) (*domain.Incident, error) {
	if m.dbErr != nil {
		return nil, m.dbErr
	}
	inc, ok := m.incidents[id]
	if !ok {
		return nil, pgx.ErrNoRows
	}
	now := time.Now().UTC()
	if patch.Acknowledged != nil {
		if *patch.Acknowledged {
			inc.AcknowledgedAt = &now
			inc.AcknowledgedBy = &userID
		} else {
			inc.AcknowledgedAt = nil
			inc.AcknowledgedBy = nil
		}
	}
	if patch.Notes != nil {
		inc.Notes = patch.Notes
	}
	if patch.Resolution != nil {
		inc.Resolution = patch.Resolution
	}
	if patch.ConfirmedCause != nil {
		inc.ConfirmedCause = patch.ConfirmedCause
	}
	inc.UpdatedAt = &now
	inc.UpdatedBy = &userID
	return inc, nil
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func newIncident(id, targetID int64) *domain.Incident {
	now := time.Now().UTC().Add(-10 * time.Minute)
	return &domain.Incident{
		ID:        id,
		TargetID:  targetID,
		Status:    "DOWN",
		StartedAt: now,
	}
}

func ginCtxForIncident(w *httptest.ResponseRecorder, method, path, body string, paramID string) *gin.Context {
	gin.SetMode(gin.TestMode)
	var buf *bytes.Buffer
	if body != "" {
		buf = bytes.NewBufferString(body)
	} else {
		buf = &bytes.Buffer{}
	}
	req, _ := http.NewRequest(method, path, buf)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	c, _ := gin.CreateTestContext(w)
	c.Request = req
	c.Set(auth.CtxUserID, int64(10))
	c.Set(auth.CtxUsername, "alice")
	c.Set(auth.CtxRole, "user")
	c.Params = gin.Params{{Key: "id", Value: paramID}}
	return c
}

// ---------------------------------------------------------------------------
// GET /api/analytics/incidents/:id
// ---------------------------------------------------------------------------

func TestGetIncidentHandler_NotFound(t *testing.T) {
	store := &mockIncidentStore{incidents: map[int64]*domain.Incident{}}
	handler := getIncidentHandler(store)

	w := httptest.NewRecorder()
	c := ginCtxForIncident(w, "GET", "/api/analytics/incidents/99", "", "99")
	handler(c)

	if w.Code != http.StatusNotFound {
		t.Errorf("expected 404, got %d", w.Code)
	}
}

func TestGetIncidentHandler_InvalidID(t *testing.T) {
	store := &mockIncidentStore{}
	handler := getIncidentHandler(store)

	w := httptest.NewRecorder()
	c := ginCtxForIncident(w, "GET", "/api/analytics/incidents/abc", "", "abc")
	handler(c)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", w.Code)
	}
}

func TestGetIncidentHandler_DBError(t *testing.T) {
	store := &mockIncidentStore{dbErr: errors.New("connection lost")}
	handler := getIncidentHandler(store)

	w := httptest.NewRecorder()
	c := ginCtxForIncident(w, "GET", "/api/analytics/incidents/1", "", "1")
	handler(c)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("expected 500, got %d", w.Code)
	}
}

func TestGetIncidentHandler_ReturnsIncident(t *testing.T) {
	inc := newIncident(1, 42)
	store := &mockIncidentStore{incidents: map[int64]*domain.Incident{1: inc}}
	handler := getIncidentHandler(store)

	w := httptest.NewRecorder()
	c := ginCtxForIncident(w, "GET", "/api/analytics/incidents/1", "", "1")
	handler(c)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d (body: %s)", w.Code, w.Body.String())
	}
	var resp incidentResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if resp.ID != 1 || resp.TargetID != 42 || resp.Status != "DOWN" {
		t.Errorf("unexpected response: %+v", resp)
	}
	// Computed evidence fields must be present (read-only)
	if resp.StartedAt == "" {
		t.Error("started_at should be populated")
	}
}

func TestGetIncidentHandler_MissingData(t *testing.T) {
	// Incident with no optional fields set (nil duration, sample_count, etc.)
	inc := newIncident(5, 7)
	store := &mockIncidentStore{incidents: map[int64]*domain.Incident{5: inc}}
	handler := getIncidentHandler(store)

	w := httptest.NewRecorder()
	c := ginCtxForIncident(w, "GET", "/api/analytics/incidents/5", "", "5")
	handler(c)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var resp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	// Optional fields should be null, not absent
	if _, ok := resp["ended_at"]; !ok {
		t.Error("ended_at key should be present (may be null)")
	}
	if _, ok := resp["notes"]; !ok {
		t.Error("notes key should be present (may be null)")
	}
}

// ---------------------------------------------------------------------------
// PATCH /api/analytics/incidents/:id
// ---------------------------------------------------------------------------

func TestPatchIncidentHandler_NotFound(t *testing.T) {
	store := &mockIncidentStore{incidents: map[int64]*domain.Incident{}}
	handler := patchIncidentHandler(store)

	w := httptest.NewRecorder()
	c := ginCtxForIncident(w, "PATCH", "/api/analytics/incidents/99", `{}`, "99")
	handler(c)

	if w.Code != http.StatusNotFound {
		t.Errorf("expected 404, got %d", w.Code)
	}
}

func TestPatchIncidentHandler_Acknowledge(t *testing.T) {
	inc := newIncident(1, 10)
	store := &mockIncidentStore{incidents: map[int64]*domain.Incident{1: inc}}
	handler := patchIncidentHandler(store)

	w := httptest.NewRecorder()
	ack := true
	body, _ := json.Marshal(updateIncidentRequest{Acknowledged: &ack})
	c := ginCtxForIncident(w, "PATCH", "/api/analytics/incidents/1", string(body), "1")
	handler(c)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d (body: %s)", w.Code, w.Body.String())
	}
	var resp incidentResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if resp.AcknowledgedAt == nil {
		t.Error("acknowledged_at should be set after acknowledging")
	}
	if resp.AcknowledgedBy == nil || *resp.AcknowledgedBy != 10 {
		t.Errorf("acknowledged_by should be 10 (alice's userID), got %v", resp.AcknowledgedBy)
	}
}

func TestPatchIncidentHandler_ClearAcknowledgement(t *testing.T) {
	inc := newIncident(1, 10)
	now := time.Now().UTC()
	uid := int64(10)
	inc.AcknowledgedAt = &now
	inc.AcknowledgedBy = &uid
	store := &mockIncidentStore{incidents: map[int64]*domain.Incident{1: inc}}
	handler := patchIncidentHandler(store)

	w := httptest.NewRecorder()
	ack := false
	body, _ := json.Marshal(updateIncidentRequest{Acknowledged: &ack})
	c := ginCtxForIncident(w, "PATCH", "/api/analytics/incidents/1", string(body), "1")
	handler(c)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var resp incidentResponse
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.AcknowledgedAt != nil {
		t.Error("acknowledged_at should be cleared")
	}
}

func TestPatchIncidentHandler_UpdateNotes(t *testing.T) {
	inc := newIncident(1, 10)
	store := &mockIncidentStore{incidents: map[int64]*domain.Incident{1: inc}}
	handler := patchIncidentHandler(store)

	notes := "בדקו את הנתב — מתח נפל"
	w := httptest.NewRecorder()
	body, _ := json.Marshal(updateIncidentRequest{Notes: &notes})
	c := ginCtxForIncident(w, "PATCH", "/api/analytics/incidents/1", string(body), "1")
	handler(c)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var resp incidentResponse
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Notes == nil || *resp.Notes != notes {
		t.Errorf("notes not set correctly: %v", resp.Notes)
	}
}

func TestPatchIncidentHandler_RecordsAuditMetadata(t *testing.T) {
	inc := newIncident(1, 10)
	store := &mockIncidentStore{incidents: map[int64]*domain.Incident{1: inc}}
	handler := patchIncidentHandler(store)

	cause := "ISP outage"
	w := httptest.NewRecorder()
	body, _ := json.Marshal(updateIncidentRequest{ConfirmedCause: &cause})
	c := ginCtxForIncident(w, "PATCH", "/api/analytics/incidents/1", string(body), "1")
	handler(c)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var resp incidentResponse
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	// Actor and timestamp must always be recorded
	if resp.UpdatedAt == nil {
		t.Error("updated_at must be set on every update")
	}
	if resp.UpdatedBy == nil || *resp.UpdatedBy != 10 {
		t.Errorf("updated_by should be 10, got %v", resp.UpdatedBy)
	}
	if resp.ConfirmedCause == nil || *resp.ConfirmedCause != cause {
		t.Errorf("confirmed_cause not set: %v", resp.ConfirmedCause)
	}
}

func TestPatchIncidentHandler_InvalidBody(t *testing.T) {
	store := &mockIncidentStore{incidents: map[int64]*domain.Incident{}}
	handler := patchIncidentHandler(store)

	w := httptest.NewRecorder()
	c := ginCtxForIncident(w, "PATCH", "/api/analytics/incidents/1", `{bad json`, "1")
	handler(c)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", w.Code)
	}
}

func TestPatchIncidentHandler_AdminBypass(t *testing.T) {
	// Admin can see any incident regardless of visibility
	inc := newIncident(1, 99) // target 99
	store := &mockIncidentStore{incidents: map[int64]*domain.Incident{1: inc}}
	handler := patchIncidentHandler(store)

	w := httptest.NewRecorder()
	body, _ := json.Marshal(updateIncidentRequest{Resolution: strPtr("resolved")})
	req, _ := http.NewRequest("PATCH", "/api/analytics/incidents/1", bytes.NewBufferString(string(body)))
	req.Header.Set("Content-Type", "application/json")
	c, _ := gin.CreateTestContext(w)
	c.Request = req
	c.Set(auth.CtxUserID, int64(1))
	c.Set(auth.CtxRole, "admin")
	c.Params = gin.Params{{Key: "id", Value: "1"}}

	handler(c)
	if w.Code != http.StatusOK {
		t.Errorf("admin should be able to update any incident, got %d", w.Code)
	}
}

func strPtr(s string) *string { return &s }

// ---------------------------------------------------------------------------
// Response shape: computed evidence is read-only (present in GET, ignored in PATCH)
// ---------------------------------------------------------------------------

func TestGetIncident_ComputedFieldsReadOnly(t *testing.T) {
	dur := float64(600)
	cnt := 30
	end := time.Now().UTC()
	inc := &domain.Incident{
		ID:              3,
		TargetID:        5,
		Status:          "FLICKERING",
		StartedAt:       end.Add(-10 * time.Minute),
		EndedAt:         &end,
		DurationSeconds: &dur,
		SampleCount:     &cnt,
	}
	store := &mockIncidentStore{incidents: map[int64]*domain.Incident{3: inc}}
	handler := getIncidentHandler(store)

	w := httptest.NewRecorder()
	c := ginCtxForIncident(w, "GET", "/api/analytics/incidents/3", "", "3")
	handler(c)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var resp incidentResponse
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.DurationSeconds == nil || *resp.DurationSeconds != 600 {
		t.Errorf("duration_seconds should be 600, got %v", resp.DurationSeconds)
	}
	if resp.SampleCount == nil || *resp.SampleCount != 30 {
		t.Errorf("sample_count should be 30, got %v", resp.SampleCount)
	}
	if resp.EndedAt == nil {
		t.Error("ended_at should be set")
	}
}
