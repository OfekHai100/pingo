package api

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"pinger/backend/internal/auth"
	"pinger/backend/internal/db"
	"pinger/backend/internal/domain"
)

type updateNoteRequest struct {
	Note string `json:"note"`
}

func derefNote(n *string) string {
	if n == nil {
		return ""
	}
	return *n
}

func updateDashboardNoteHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "מזהה לא תקין"})
			return
		}
		var req updateNoteRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "בקשה לא תקינה"})
			return
		}

		dbCtx, cancel := dbReadContext(c)
		dashboard, err := store.GetDashboardWithPanelsAndDevices(dbCtx, id)
		cancel()
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "לוח בקרה לא נמצא"})
			return
		}
		if auth.GetUserID(c) != dashboard.UserID {
			c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
			return
		}
		if err := store.SetDashboardNote(c.Request.Context(), id, req.Note); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בעדכון ההערה"})
			return
		}
		writeAuditLog(c, store, "dashboard", id, "update",
			map[string]interface{}{"name": dashboard.Name, "note": derefNote(dashboard.Note)},
			map[string]interface{}{"name": dashboard.Name, "note": req.Note},
		)
		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

func updatePanelNoteHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "מזהה לא תקין"})
			return
		}
		var req updateNoteRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "בקשה לא תקינה"})
			return
		}

		dbCtx, cancel := dbReadContext(c)
		panel, err := store.GetPanelWithDevices(dbCtx, id)
		cancel()
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "פאנל לא נמצא"})
			return
		}
		ownerID, err := store.GetPanelOwner(c.Request.Context(), id)
		if err != nil || auth.GetUserID(c) != ownerID {
			c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
			return
		}
		if err := store.SetPanelNote(c.Request.Context(), id, req.Note); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בעדכון ההערה"})
			return
		}
		writeAuditLog(c, store, "panel", id, "update",
			map[string]interface{}{"name": panel.Name, "dashboard_id": panel.DashboardID, "note": derefNote(panel.Note)},
			map[string]interface{}{"name": panel.Name, "dashboard_id": panel.DashboardID, "note": req.Note},
		)
		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

func updateDeviceNoteHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "מזהה לא תקין"})
			return
		}
		var req updateNoteRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "בקשה לא תקינה"})
			return
		}

		ownerID, err := store.GetDeviceOwner(c.Request.Context(), id)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "מכשיר לא נמצא"})
			return
		}
		if auth.GetUserID(c) != ownerID {
			c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
			return
		}

		dbCtx, cancel := dbReadContext(c)
		device, err := store.GetDevice(dbCtx, id)
		cancel()
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת המכשיר"})
			return
		}

		if err := store.SetDeviceNote(c.Request.Context(), id, req.Note); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בעדכון ההערה"})
			return
		}
		writeAuditLog(c, store, "device", id, "update",
			map[string]interface{}{"name": device.Name, "panel_id": device.PanelID, "note": derefNote(device.Note)},
			map[string]interface{}{"name": device.Name, "panel_id": device.PanelID, "note": req.Note},
		)
		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

type updateNotificationsRequest struct {
	NotificationsMuted      *bool      `json:"notifications_muted"`
	NotificationsMutedUntil *time.Time `json:"notifications_muted_until,omitempty"`
}

func allDevicesNotificationsMuted(devices []domain.Device) bool {
	if len(devices) == 0 {
		return false
	}
	for _, device := range devices {
		if !device.NotificationsMuted {
			return false
		}
	}
	return true
}

func resolveNotificationsUpdate(req updateNotificationsRequest, now time.Time) (bool, *time.Time, error) {
	if req.NotificationsMuted == nil {
		return false, nil, fmt.Errorf("notifications_muted is required")
	}

	if req.NotificationsMutedUntil != nil {
		if !*req.NotificationsMuted {
			return false, nil, fmt.Errorf("notifications_muted_until requires notifications_muted=true")
		}
		if !req.NotificationsMutedUntil.After(now) {
			return false, nil, fmt.Errorf("notifications_muted_until must be in the future")
		}
		maxUntil := now.AddDate(1, 0, 0)
		if req.NotificationsMutedUntil.After(maxUntil) {
			return false, nil, fmt.Errorf("notifications_muted_until cannot be more than 1 year in the future")
		}
		until := req.NotificationsMutedUntil.UTC()
		return false, &until, nil
	}

	if *req.NotificationsMuted {
		return true, nil, nil
	}

	return false, nil, nil
}

func listDashboardsHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID := auth.GetUserID(c)
		dashboards, err := store.ListDashboardsByUser(c.Request.Context(), userID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת לוחות הבקרה"})
			return
		}
		c.JSON(http.StatusOK, dashboards)
	}
}

func getDashboardHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "מזהה לא תקין"})
			return
		}

		dbCtx, cancel := dbReadContext(c)
		defer cancel()

		dashboard, err := store.GetDashboardWithPanelsAndDevices(dbCtx, id)
		if err != nil {
			if err == pgx.ErrNoRows {
				c.JSON(http.StatusNotFound, gin.H{"error": "לוח בקרה לא נמצא"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת לוח הבקרה"})
			return
		}

		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)
		if dashboard.UserID != userID && role != "admin" {
			accessLevel, allowedPanelIDs, err2 := store.GetUserDashboardAccessLevel(dbCtx, id, userID)
			if err2 != nil || accessLevel == "none" {
				c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
				return
			}
			if accessLevel == "panel" {
				allowed := make(map[int64]struct{}, len(allowedPanelIDs))
				for _, pid := range allowedPanelIDs {
					allowed[pid] = struct{}{}
				}
				filtered := dashboard.Panels[:0]
				for _, p := range dashboard.Panels {
					if _, ok := allowed[p.ID]; ok {
						filtered = append(filtered, p)
					}
				}
				dashboard.Panels = filtered
			}
			dashboard.IsShared = true
		}

		c.JSON(http.StatusOK, dashboard)
	}
}

func getDashboardSnapshotHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "מזהה לא תקין"})
			return
		}

		atRaw := strings.TrimSpace(c.Query("at"))
		if atRaw == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "שדה 'at' חסר"})
			return
		}
		at, err := time.Parse(time.RFC3339, atRaw)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "ערך 'at' לא תקין"})
			return
		}
		at = at.UTC()
		if at.After(time.Now().UTC().Add(30 * time.Second)) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "ערך 'at' לא יכול להיות בעתיד"})
			return
		}

		dbCtx, cancel := dbReadContext(c)
		defer cancel()

		dashboard, err := store.GetDashboardSnapshotAt(dbCtx, id, at)
		if err != nil {
			if err == pgx.ErrNoRows {
				c.JSON(http.StatusNotFound, gin.H{"error": "לוח בקרה לא נמצא"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת תמונת המצב"})
			return
		}

		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)
		if dashboard.UserID != userID && role != "admin" {
			accessLevel, allowedPanelIDs, err2 := store.GetUserDashboardAccessLevel(dbCtx, id, userID)
			if err2 != nil || accessLevel == "none" {
				c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
				return
			}
			if accessLevel == "panel" {
				allowed := make(map[int64]struct{}, len(allowedPanelIDs))
				for _, pid := range allowedPanelIDs {
					allowed[pid] = struct{}{}
				}
				filtered := dashboard.Panels[:0]
				for _, p := range dashboard.Panels {
					if _, ok := allowed[p.ID]; ok {
						filtered = append(filtered, p)
					}
				}
				dashboard.Panels = filtered
			}
			dashboard.IsShared = true
		}

		c.JSON(http.StatusOK, dashboard)
	}
}

type createDashboardRequest struct {
	Name string `json:"name" binding:"required"`
}

func dashboardNameConflictResponse(c *gin.Context) {
	c.JSON(http.StatusConflict, gin.H{"error": "לוח בקרה עם שם זה כבר קיים"})
}

func panelNameConflictResponse(c *gin.Context) {
	c.JSON(http.StatusConflict, gin.H{"error": "פאנל עם שם זה כבר קיים בלוח בקרה זה"})
}

func createDashboardHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req createDashboardRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "בקשה לא תקינה"})
			return
		}
		req.Name = strings.TrimSpace(req.Name)
		if req.Name == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "שם הוא שדה חובה"})
			return
		}

		userID := auth.GetUserID(c)

		if exists, err := store.DashboardNameExistsForUser(c.Request.Context(), userID, req.Name, 0); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה ביצירת לוח הבקרה"})
			return
		} else if exists {
			c.JSON(http.StatusConflict, gin.H{"error": "לוח בקרה עם שם זה כבר קיים"})
			return
		}

		dashboard, err := store.CreateDashboard(c.Request.Context(), userID, req.Name)
		if err != nil {
			if errors.Is(err, db.ErrDashboardNameConflict) {
				dashboardNameConflictResponse(c)
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה ביצירת לוח הבקרה"})
			return
		}

		writeAuditLog(c, store, "dashboard", dashboard.ID, "create", nil, map[string]interface{}{
			"name":    dashboard.Name,
			"user_id": dashboard.UserID,
		})

		c.JSON(http.StatusCreated, dashboard)
	}
}

type updateDashboardRequest struct {
	Name string `json:"name" binding:"required"`
}

func updateDashboardHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "מזהה לא תקין"})
			return
		}

		var req updateDashboardRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "בקשה לא תקינה"})
			return
		}
		req.Name = strings.TrimSpace(req.Name)
		if req.Name == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "שם הוא שדה חובה"})
			return
		}

		dbCtx, cancel := dbReadContext(c)
		defer cancel()

		dashboard, err := store.GetDashboardWithPanelsAndDevices(dbCtx, id)
		if err != nil {
			if err == pgx.ErrNoRows {
				c.JSON(http.StatusNotFound, gin.H{"error": "לוח בקרה לא נמצא"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת לוח הבקרה"})
			return
		}

		userID := auth.GetUserID(c)
		if dashboard.UserID != userID {
			c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
			return
		}

		if exists, err := store.DashboardNameExistsForUser(c.Request.Context(), userID, req.Name, id); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בעדכון לוח הבקרה"})
			return
		} else if exists {
			c.JSON(http.StatusConflict, gin.H{"error": "לוח בקרה עם שם זה כבר קיים"})
			return
		}

		if err := store.UpdateDashboard(c.Request.Context(), id, req.Name); err != nil {
			if errors.Is(err, db.ErrDashboardNameConflict) {
				dashboardNameConflictResponse(c)
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בעדכון לוח הבקרה"})
			return
		}

		writeAuditLog(c, store, "dashboard", id, "update",
			map[string]interface{}{
				"name":    dashboard.Name,
				"user_id": dashboard.UserID,
			},
			map[string]interface{}{
				"name":    req.Name,
				"user_id": dashboard.UserID,
			},
		)

		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

func deleteDashboardHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "מזהה לא תקין"})
			return
		}

		dbCtx, cancel := dbReadContext(c)
		defer cancel()

		dashboard, err := store.GetDashboardWithPanelsAndDevices(dbCtx, id)
		if err != nil {
			if err == pgx.ErrNoRows {
				c.JSON(http.StatusNotFound, gin.H{"error": "לוח בקרה לא נמצא"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת לוח הבקרה"})
			return
		}

		userID := auth.GetUserID(c)
		if dashboard.UserID != userID {
			c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
			return
		}

		if err := store.DeleteDashboard(c.Request.Context(), id); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה במחיקת לוח הבקרה"})
			return
		}

		writeAuditLog(c, store, "dashboard", id, "delete",
			map[string]interface{}{
				"name":    dashboard.Name,
				"user_id": dashboard.UserID,
			},
			nil,
		)

		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

func updateDashboardNotificationsHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "מזהה לא תקין"})
			return
		}

		var req updateNotificationsRequest
		if err := c.ShouldBindJSON(&req); err != nil || req.NotificationsMuted == nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "בקשה לא תקינה"})
			return
		}
		mutedAlways, mutedUntil, err := resolveNotificationsUpdate(req, time.Now().UTC())
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "בקשה לא תקינה"})
			return
		}

		dbCtx, cancel := dbReadContext(c)
		defer cancel()

		dashboard, err := store.GetDashboardWithPanelsAndDevices(dbCtx, id)
		if err != nil {
			if err == pgx.ErrNoRows {
				c.JSON(http.StatusNotFound, gin.H{"error": "לוח בקרה לא נמצא"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת לוח הבקרה"})
			return
		}

		userID := auth.GetUserID(c)
		if dashboard.UserID != userID {
			c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
			return
		}

		devices := make([]domain.Device, 0)
		for _, panel := range dashboard.Panels {
			devices = append(devices, panel.Devices...)
		}
		previousMuted := allDevicesNotificationsMuted(devices)

		if err := store.SetDashboardNotificationsMuted(c.Request.Context(), id, mutedAlways, mutedUntil); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בעדכון ההתראות"})
			return
		}

		writeAuditLog(c, store, "dashboard", id, "update",
			map[string]interface{}{
				"name":                dashboard.Name,
				"user_id":             dashboard.UserID,
				"notifications_muted": previousMuted,
				"device_count":        len(devices),
			},
			map[string]interface{}{
				"name":                       dashboard.Name,
				"user_id":                    dashboard.UserID,
				"notifications_muted":        *req.NotificationsMuted,
				"notifications_muted_always": mutedAlways,
				"notifications_muted_until":  mutedUntil,
				"device_count":               len(devices),
			},
		)

		c.JSON(http.StatusOK, gin.H{
			"ok":                         true,
			"notifications_muted":        *req.NotificationsMuted,
			"notifications_muted_always": mutedAlways,
			"notifications_muted_until":  mutedUntil,
			"device_count":               len(devices),
		})
	}
}

type bulkPanelsRequest struct {
	PanelIDs []int64 `json:"panel_ids" binding:"required"`
}

func bulkDeletePanelsHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req bulkPanelsRequest
		if err := c.ShouldBindJSON(&req); err != nil || len(req.PanelIDs) == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "בקשה לא תקינה"})
			return
		}

		userID := auth.GetUserID(c)
		if err := store.CheckPanelsOwnedBy(c.Request.Context(), req.PanelIDs, userID); err != nil {
			c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
			return
		}

		// Capture pre-delete metadata for the audit trail before the panels
		// are gone.
		infos, err := store.GetPanelsAuditInfo(c.Request.Context(), req.PanelIDs)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת הפאנלים"})
			return
		}

		if err := store.DeletePanelsBulk(c.Request.Context(), req.PanelIDs); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה במחיקת הפאנל"})
			return
		}

		for _, info := range infos {
			writeAuditLog(c, store, "panel", info.ID, "delete",
				map[string]interface{}{
					"dashboard_id": info.DashboardID,
					"name":         info.Name,
				},
				nil,
			)
		}

		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

type bulkMovePanelsRequest struct {
	PanelIDs          []int64 `json:"panel_ids" binding:"required"`
	TargetDashboardID int64   `json:"target_dashboard_id" binding:"required"`
}

func bulkMovePanelsHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req bulkMovePanelsRequest
		if err := c.ShouldBindJSON(&req); err != nil || len(req.PanelIDs) == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "בקשה לא תקינה"})
			return
		}

		userID := auth.GetUserID(c)
		if err := store.CheckPanelsOwnedBy(c.Request.Context(), req.PanelIDs, userID); err != nil {
			c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
			return
		}

		targetOwnerID, err := store.GetDashboardOwner(c.Request.Context(), req.TargetDashboardID)
		if err != nil || targetOwnerID != userID {
			c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה ללוח הבקרה היעד"})
			return
		}

		// Capture pre-move metadata (source dashboard) for the audit trail.
		infos, err := store.GetPanelsAuditInfo(c.Request.Context(), req.PanelIDs)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת הפאנלים"})
			return
		}

		if err := store.MovePanelsToDashboardBulk(c.Request.Context(), req.PanelIDs, req.TargetDashboardID); err != nil {
			if errors.Is(err, db.ErrPanelNameConflict) {
				panelNameConflictResponse(c)
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בהעברת הפאנל"})
			return
		}

		for _, info := range infos {
			// action_type "update" (not "move") so this entry is visible
			// through ListCRUDHistory, which only surfaces
			// create/update/delete.
			writeAuditLog(c, store, "panel", info.ID, "update",
				map[string]interface{}{
					"dashboard_id": info.DashboardID,
					"name":         info.Name,
				},
				map[string]interface{}{
					"dashboard_id": req.TargetDashboardID,
				},
			)
		}

		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

func listPanelsHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID := auth.GetUserID(c)
		panels, err := store.ListPanelsForUser(c.Request.Context(), userID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת הפאנלים"})
			return
		}
		if panels == nil {
			panels = []db.PanelListItem{}
		}
		c.JSON(http.StatusOK, panels)
	}
}

func getPanelHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "מזהה לא תקין"})
			return
		}

		dbCtx, cancel := dbReadContext(c)
		defer cancel()

		panel, err := store.GetPanelWithDevices(dbCtx, id)
		if err != nil {
			if err == pgx.ErrNoRows {
				c.JSON(http.StatusNotFound, gin.H{"error": "פאנל לא נמצא"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת הפאנל"})
			return
		}

		c.JSON(http.StatusOK, panel)
	}
}

type createPanelRequest struct {
	DashboardID int64  `json:"dashboard_id" binding:"required"`
	Name        string `json:"name" binding:"required"`
}

func createPanelHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req createPanelRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "בקשה לא תקינה"})
			return
		}
		req.Name = strings.TrimSpace(req.Name)
		if req.Name == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "שם הוא שדה חובה"})
			return
		}

		// Verify dashboard ownership
		ownerID, err := store.GetDashboardOwner(c.Request.Context(), req.DashboardID)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "לוח בקרה לא נמצא"})
			return
		}
		userID := auth.GetUserID(c)
		if ownerID != userID {
			c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
			return
		}

		if exists, err := store.PanelNameExistsInDashboard(c.Request.Context(), req.DashboardID, req.Name, 0); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה ביצירת הפאנל"})
			return
		} else if exists {
			c.JSON(http.StatusConflict, gin.H{"error": "פאנל עם שם זה כבר קיים בלוח בקרה זה"})
			return
		}

		panel, err := store.CreatePanel(c.Request.Context(), req.DashboardID, req.Name)
		if err != nil {
			if errors.Is(err, db.ErrPanelNameConflict) {
				panelNameConflictResponse(c)
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה ביצירת הפאנל"})
			return
		}

		writeAuditLog(c, store, "panel", panel.ID, "create", nil, map[string]interface{}{
			"dashboard_id": panel.DashboardID,
			"name":         panel.Name,
		})

		c.JSON(http.StatusCreated, panel)
	}
}

type updatePanelRequest struct {
	Name string `json:"name" binding:"required"`
}

type copyPanelRequest struct {
	TargetDashboardID int64 `json:"target_dashboard_id" binding:"required"`
}

type reorderDashboardPanelsRequest struct {
	PanelIDs []int64 `json:"panel_ids"`
}

func updatePanelHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "מזהה לא תקין"})
			return
		}

		var req updatePanelRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "בקשה לא תקינה"})
			return
		}
		req.Name = strings.TrimSpace(req.Name)
		if req.Name == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "שם הוא שדה חובה"})
			return
		}

		dbCtx, cancel := dbReadContext(c)
		defer cancel()

		panel, err := store.GetPanelWithDevices(dbCtx, id)
		if err != nil {
			if err == pgx.ErrNoRows {
				c.JSON(http.StatusNotFound, gin.H{"error": "פאנל לא נמצא"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת הפאנל"})
			return
		}

		ownerID, err := store.GetDashboardOwner(c.Request.Context(), panel.DashboardID)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "פאנל לא נמצא"})
			return
		}
		userID := auth.GetUserID(c)
		if ownerID != userID {
			c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
			return
		}

		if exists, err := store.PanelNameExistsInDashboard(c.Request.Context(), panel.DashboardID, req.Name, id); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בעדכון הפאנל"})
			return
		} else if exists {
			c.JSON(http.StatusConflict, gin.H{"error": "פאנל עם שם זה כבר קיים בלוח בקרה זה"})
			return
		}

		if err := store.UpdatePanel(c.Request.Context(), id, req.Name); err != nil {
			if errors.Is(err, db.ErrPanelNameConflict) {
				panelNameConflictResponse(c)
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בעדכון הפאנל"})
			return
		}

		writeAuditLog(c, store, "panel", id, "update",
			map[string]interface{}{
				"dashboard_id": panel.DashboardID,
				"name":         panel.Name,
			},
			map[string]interface{}{
				"dashboard_id": panel.DashboardID,
				"name":         req.Name,
			},
		)

		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

func deletePanelHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "מזהה לא תקין"})
			return
		}

		dbCtx, cancel := dbReadContext(c)
		defer cancel()

		panel, err := store.GetPanelWithDevices(dbCtx, id)
		if err != nil {
			if err == pgx.ErrNoRows {
				c.JSON(http.StatusNotFound, gin.H{"error": "פאנל לא נמצא"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת הפאנל"})
			return
		}

		ownerID, err := store.GetDashboardOwner(c.Request.Context(), panel.DashboardID)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "פאנל לא נמצא"})
			return
		}
		userID := auth.GetUserID(c)
		if ownerID != userID {
			c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
			return
		}

		if err := store.DeletePanel(c.Request.Context(), id); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה במחיקת הפאנל"})
			return
		}

		writeAuditLog(c, store, "panel", id, "delete",
			map[string]interface{}{
				"dashboard_id": panel.DashboardID,
				"name":         panel.Name,
			},
			nil,
		)

		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

func updatePanelNotificationsHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "מזהה לא תקין"})
			return
		}

		var req updateNotificationsRequest
		if err := c.ShouldBindJSON(&req); err != nil || req.NotificationsMuted == nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "בקשה לא תקינה"})
			return
		}
		mutedAlways, mutedUntil, err := resolveNotificationsUpdate(req, time.Now().UTC())
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "בקשה לא תקינה"})
			return
		}

		dbCtx, cancel := dbReadContext(c)
		defer cancel()

		panel, err := store.GetPanelWithDevices(dbCtx, id)
		if err != nil {
			if err == pgx.ErrNoRows {
				c.JSON(http.StatusNotFound, gin.H{"error": "פאנל לא נמצא"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת הפאנל"})
			return
		}

		ownerID, err := store.GetDashboardOwner(c.Request.Context(), panel.DashboardID)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "פאנל לא נמצא"})
			return
		}
		userID := auth.GetUserID(c)
		if ownerID != userID {
			c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
			return
		}

		previousMuted := allDevicesNotificationsMuted(panel.Devices)
		if err := store.SetPanelNotificationsMuted(c.Request.Context(), id, mutedAlways, mutedUntil); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בעדכון ההתראות"})
			return
		}

		writeAuditLog(c, store, "panel", id, "update",
			map[string]interface{}{
				"dashboard_id":        panel.DashboardID,
				"name":                panel.Name,
				"notifications_muted": previousMuted,
				"device_count":        len(panel.Devices),
			},
			map[string]interface{}{
				"dashboard_id":               panel.DashboardID,
				"name":                       panel.Name,
				"notifications_muted":        *req.NotificationsMuted,
				"notifications_muted_always": mutedAlways,
				"notifications_muted_until":  mutedUntil,
				"device_count":               len(panel.Devices),
			},
		)

		c.JSON(http.StatusOK, gin.H{
			"ok":                         true,
			"notifications_muted":        *req.NotificationsMuted,
			"notifications_muted_always": mutedAlways,
			"notifications_muted_until":  mutedUntil,
			"device_count":               len(panel.Devices),
		})
	}
}

func updatePanelCriticalHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "מזהה לא תקין"})
			return
		}

		var req struct {
			IsCritical bool `json:"is_critical"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "בקשה לא תקינה"})
			return
		}

		dbCtx, cancel := dbReadContext(c)
		defer cancel()

		panel, err := store.GetPanelWithDevices(dbCtx, id)
		if err != nil {
			if err == pgx.ErrNoRows {
				c.JSON(http.StatusNotFound, gin.H{"error": "פאנל לא נמצא"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת הפאנל"})
			return
		}

		ownerID, err := store.GetDashboardOwner(c.Request.Context(), panel.DashboardID)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "פאנל לא נמצא"})
			return
		}
		if auth.GetUserID(c) != ownerID {
			c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
			return
		}

		prevCriticalCount := 0
		for _, d := range panel.Devices {
			if d.IsCritical {
				prevCriticalCount++
			}
		}
		if err := store.SetPanelCritical(c.Request.Context(), id, req.IsCritical); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בעדכון סטטוס קריטי"})
			return
		}

		writeAuditLog(c, store, "panel", id, "update",
			map[string]interface{}{
				"dashboard_id":   panel.DashboardID,
				"name":           panel.Name,
				"critical_count": prevCriticalCount,
				"device_count":   len(panel.Devices),
			},
			map[string]interface{}{
				"dashboard_id": panel.DashboardID,
				"name":         panel.Name,
				"is_critical":  req.IsCritical,
				"device_count": len(panel.Devices),
			},
		)

		c.JSON(http.StatusOK, gin.H{"ok": true, "is_critical": req.IsCritical, "device_count": len(panel.Devices)})
	}
}

func copyPanelHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		sourcePanelID, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "מזהה לא תקין"})
			return
		}

		var req copyPanelRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "בקשה לא תקינה"})
			return
		}

		dbCtx, cancel := dbReadContext(c)
		defer cancel()

		sourcePanel, err := store.GetPanelWithDevices(dbCtx, sourcePanelID)
		if err != nil {
			if err == pgx.ErrNoRows {
				c.JSON(http.StatusNotFound, gin.H{"error": "פאנל לא נמצא"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת הפאנל"})
			return
		}

		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)

		// Verify the user can read the source panel: owner, admin, or has share access.
		sourceOwnerID, err := store.GetDashboardOwner(c.Request.Context(), sourcePanel.DashboardID)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "פאנל לא נמצא"})
			return
		}
		if sourceOwnerID != userID && role != "admin" {
			accessLevel, allowedPanelIDs, err := store.GetUserDashboardAccessLevel(c.Request.Context(), sourcePanel.DashboardID, userID)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בבדיקת הרשאות"})
				return
			}
			canRead := false
			switch accessLevel {
			case "full":
				canRead = true
			case "panel":
				for _, pid := range allowedPanelIDs {
					if pid == sourcePanelID {
						canRead = true
						break
					}
				}
			}
			if !canRead {
				c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
				return
			}
		}

		// The target dashboard must be owned by the user.
		targetOwnerID, err := store.GetDashboardOwner(c.Request.Context(), req.TargetDashboardID)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "לוח בקרה יעד לא נמצא"})
			return
		}
		if targetOwnerID != userID {
			c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
			return
		}

		copiedPanel, err := store.CopyPanelToDashboard(
			c.Request.Context(),
			sourcePanelID,
			req.TargetDashboardID,
		)
		if err != nil {
			if err == pgx.ErrNoRows {
				c.JSON(http.StatusNotFound, gin.H{"error": "פאנל לא נמצא"})
				return
			}
			if errors.Is(err, db.ErrPanelNameConflict) {
				panelNameConflictResponse(c)
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בהעתקת הפאנל"})
			return
		}

		srcDashName, _ := store.GetDashboardName(c.Request.Context(), sourcePanel.DashboardID)
		srcOwner, _ := store.GetUserByID(c.Request.Context(), sourceOwnerID)
		srcOwnerUsername := ""
		if srcOwner != nil {
			srcOwnerUsername = srcOwner.Username
		}

		writeAuditLog(c, store, "panel", copiedPanel.ID, "create", nil, map[string]interface{}{
			"dashboard_id":                copiedPanel.DashboardID,
			"name":                        copiedPanel.Name,
			"copied_from_panel_id":        sourcePanel.ID,
			"copied_from_panel_name":      sourcePanel.Name,
			"copied_from_dashboard_id":    sourcePanel.DashboardID,
			"copied_from_dashboard_name":  srcDashName,
			"copied_from_dashboard_owner": srcOwnerUsername,
		})

		for i := range copiedPanel.Devices {
			payload := deviceAuditPayload(&copiedPanel.Devices[i])
			payload["copied_from_panel_id"] = sourcePanel.ID
			payload["copied_from_panel_name"] = sourcePanel.Name
			payload["copied_from_dashboard_id"] = sourcePanel.DashboardID
			payload["copied_from_dashboard_name"] = srcDashName
			payload["copied_from_dashboard_owner"] = srcOwnerUsername
			writeAuditLog(c, store, "device", copiedPanel.Devices[i].ID, "create", nil, payload)
		}

		c.JSON(http.StatusCreated, copiedPanel)
	}
}

func reorderDashboardPanelsHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "מזהה לא תקין"})
			return
		}

		var req reorderDashboardPanelsRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "בקשה לא תקינה"})
			return
		}

		dbCtx, cancel := dbReadContext(c)
		defer cancel()

		dashboard, err := store.GetDashboardWithPanelsAndDevices(dbCtx, id)
		if err != nil {
			if err == pgx.ErrNoRows {
				c.JSON(http.StatusNotFound, gin.H{"error": "לוח בקרה לא נמצא"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת לוח הבקרה"})
			return
		}

		userID := auth.GetUserID(c)
		if dashboard.UserID != userID {
			c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
			return
		}

		previousOrder := make([]int64, 0, len(dashboard.Panels))
		for _, panel := range dashboard.Panels {
			previousOrder = append(previousOrder, panel.ID)
		}

		if err := store.ReorderDashboardPanels(c.Request.Context(), id, req.PanelIDs); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "בקשה לא תקינה"})
			return
		}

		writeAuditLog(c, store, "dashboard", id, "update",
			map[string]interface{}{
				"name":      dashboard.Name,
				"panel_ids": previousOrder,
			},
			map[string]interface{}{
				"name":      dashboard.Name,
				"panel_ids": req.PanelIDs,
			},
		)

		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}
