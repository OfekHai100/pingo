package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"pinger/backend/internal/auth"
	"pinger/backend/internal/db"
	"pinger/backend/internal/domain"
	"pinger/backend/internal/ping"
)

func cloneInt64Ptr(v *int64) *int64 {
	if v == nil {
		return nil
	}
	out := *v
	return &out
}

func mergeOneBeforeWithMonitoredData(oneBefore *domain.OneBefore, monitoredByIP map[string]domain.OneBefore) *domain.OneBefore {
	if oneBefore == nil {
		return nil
	}

	address := strings.TrimSpace(oneBefore.Address)
	if address == "" {
		return nil
	}

	merged := *oneBefore
	merged.Address = address
	merged.IsMonitored = false
	merged.IsFlapping = false
	merged.Status = ""
	merged.TargetID = nil
	merged.DeviceID = nil
	merged.DeviceName = ""

	if monitored, ok := monitoredByIP[address]; ok {
		merged.IsMonitored = true
		merged.IsFlapping = monitored.IsFlapping
		merged.Status = monitored.Status
		merged.TargetID = cloneInt64Ptr(monitored.TargetID)
		merged.DeviceID = cloneInt64Ptr(monitored.DeviceID)
		merged.DeviceName = monitored.DeviceName
	}
	return &merged
}

func buildRouteHopDetails(hops []string, monitoredByIP map[string]domain.OneBefore) []domain.OneBefore {
	details := make([]domain.OneBefore, 0, len(hops))
	for _, hop := range hops {
		address := strings.TrimSpace(hop)

		detail := domain.OneBefore{
			Address:     address,
			IsMonitored: false,
			IsFlapping:  false,
		}
		if address != "" {
			if monitored, ok := monitoredByIP[address]; ok {
				detail.IsMonitored = true
				detail.IsFlapping = monitored.IsFlapping
				detail.Status = monitored.Status
				detail.TargetID = cloneInt64Ptr(monitored.TargetID)
				detail.DeviceID = cloneInt64Ptr(monitored.DeviceID)
				detail.DeviceName = monitored.DeviceName
			}
		}
		details = append(details, detail)
	}
	return details
}

func deriveOneBeforeFromHops(hops []string, destinationIP string, monitoredByIP map[string]domain.OneBefore) *domain.OneBefore {
	if len(hops) == 0 {
		return nil
	}

	trimmedDestination := strings.TrimSpace(destinationIP)
	for _, hop := range hops {
		if strings.TrimSpace(hop) == trimmedDestination {
			// Route reached destination, so there is no "one before failure" hop.
			return nil
		}
	}

	address := strings.TrimSpace(hops[len(hops)-1])
	if address == "" {
		return nil
	}
	info := &domain.OneBefore{
		Address:     address,
		IsFlapping:  false,
		IsMonitored: false,
	}
	if monitored, ok := monitoredByIP[address]; ok {
		info.IsMonitored = true
		info.IsFlapping = monitored.IsFlapping
		info.Status = monitored.Status
		info.TargetID = cloneInt64Ptr(monitored.TargetID)
		info.DeviceID = cloneInt64Ptr(monitored.DeviceID)
		info.DeviceName = monitored.DeviceName
	}
	return info
}

type routeMonitoringMetadataStore interface {
	MonitoredHopMetaForUser(ctx context.Context, userID int64, isAdmin bool, ips []string) (map[string]domain.OneBefore, error)
}

func loadRouteMonitoringMetadata(
	c *gin.Context,
	store routeMonitoringMetadataStore,
	userID int64,
	isAdmin bool,
	hops []string,
) (map[string]domain.OneBefore, error) {
	metadataCtx, metadataCancel := dbReadContext(c)
	defer metadataCancel()
	return store.MonitoredHopMetaForUser(metadataCtx, userID, isAdmin, hops)
}

func isValidDeviceType(v string) bool {
	switch v {
	case "Router", "Switch", "Firewall", "Server", "End Device":
		return true
	default:
		return false
	}
}

func deviceAuditPayload(device *domain.Device) map[string]interface{} {
	if device == nil {
		return nil
	}

	return map[string]interface{}{
		"panel_id":                   device.PanelID,
		"name":                       device.Name,
		"ip":                         device.IP,
		"type":                       device.Type,
		"is_critical":                device.IsCritical,
		"notifications_muted":        device.NotificationsMuted,
		"notifications_muted_always": device.NotificationsMutedAlways,
		"notifications_muted_until":  device.NotificationsMutedUntil,
		"target_id":                  device.TargetID,
		"sort_order":                 device.SortOrder,
	}
}

// deviceAuditInfoPayload mirrors deviceAuditPayload's shape but reads from a
// db.DeviceAuditInfo — the lightweight pre-operation snapshot fetched for
// bulk device operations (see GetDevicesAuditInfo).
func deviceAuditInfoPayload(info db.DeviceAuditInfo) map[string]interface{} {
	return map[string]interface{}{
		"panel_id":                   info.PanelID,
		"name":                       info.Name,
		"ip":                         info.IP,
		"type":                       info.Type,
		"is_critical":                info.IsCritical,
		"notifications_muted":        info.NotificationsMuted,
		"notifications_muted_always": info.NotificationsMutedAlways,
		"notifications_muted_until":  info.NotificationsMutedUntil,
		"target_id":                  info.TargetID,
		"sort_order":                 info.SortOrder,
	}
}

func listDevicesHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		// ?search= mode: devices owned by the caller matching name/IP, across
		// all of their dashboards. Backs the topology "link existing device" picker.
		if _, ok := c.GetQuery("search"); ok {
			userID := auth.GetUserID(c)
			dbCtx, cancel := dbReadContext(c)
			defer cancel()
			devices, err := store.SearchUserDevices(dbCtx, userID, c.Query("search"))
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to search devices"})
				return
			}
			c.JSON(http.StatusOK, devices)
			return
		}

		// ?ip= mode: return all of the caller's devices sharing the given target.
		if ipStr := c.Query("ip"); ipStr != "" {
			address, err := normalizeTargetAddress(ipStr)
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "כתובת יעד לא תקינה"})
				return
			}
			userID := auth.GetUserID(c)
			dbCtx, cancel := dbReadContext(c)
			defer cancel()
			devices, err := store.ListDevicesByIP(dbCtx, userID, address)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list devices"})
				return
			}
			c.JSON(http.StatusOK, devices)
			return
		}

		panelIDStr := c.Query("panel_id")
		if panelIDStr == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "panel_id or ip required"})
			return
		}
		panelID, err := strconv.ParseInt(panelIDStr, 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "פאנל לא נמצא"})
			return
		}

		dbCtx, cancel := dbReadContext(c)
		defer cancel()

		devices, err := store.ListDevicesByPanel(dbCtx, panelID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list devices"})
			return
		}
		c.JSON(http.StatusOK, devices)
	}
}

func getDeviceHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "מזהה לא תקין"})
			return
		}

		dbCtx, cancel := dbReadContext(c)
		defer cancel()

		device, err := store.GetDevice(dbCtx, id)
		if err != nil {
			if err == pgx.ErrNoRows {
				c.JSON(http.StatusNotFound, gin.H{"error": "מכשיר לא נמצא"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת המכשיר"})
			return
		}

		if !applyDeviceAccess(c, dbCtx, store, device) {
			return
		}

		c.JSON(http.StatusOK, device)
	}
}

type createDeviceRequest struct {
	PanelID    int64  `json:"panel_id" binding:"required"`
	Name       string `json:"name" binding:"required"`
	IP         string `json:"ip" binding:"required"`
	Type       string `json:"type" binding:"required"`
	IsCritical bool   `json:"is_critical"`
	// Optional copy-source metadata — set when pasting a copied device
	CopiedFromDeviceID      *int64 `json:"copied_from_device_id"`
	CopiedFromPanelID       *int64 `json:"copied_from_panel_id"`
	CopiedFromPanelName     string `json:"copied_from_panel_name"`
	CopiedFromDashboardID   *int64 `json:"copied_from_dashboard_id"`
	CopiedFromDashboardName string `json:"copied_from_dashboard_name"`
}

func createDeviceHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req createDeviceRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "בקשה לא תקינה"})
			return
		}
		req.Name = strings.TrimSpace(req.Name)
		if req.Name == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "שם הוא שדה חובה"})
			return
		}
		address, err := normalizeTargetAddress(req.IP)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "כתובת יעד לא תקינה"})
			return
		}
		req.IP = address
		if !isValidDeviceType(req.Type) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "סוג מכשיר לא תקין"})
			return
		}
		dashboardID, err := store.GetPanelDashboardID(c.Request.Context(), req.PanelID)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "פאנל לא נמצא"})
			return
		}
		ownerID, err := store.GetDashboardOwner(c.Request.Context(), dashboardID)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "פאנל לא נמצא"})
			return
		}

		userID := auth.GetUserID(c)
		if ownerID != userID {
			c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה ליצור מכשיר בפאנל של משתמש אחר"})
			return
		}

		nameExists, err := store.DeviceNameExistsInPanel(c.Request.Context(), req.PanelID, req.Name, 0)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בבדיקת שם המכשיר"})
			return
		}
		if nameExists {
			c.JSON(http.StatusConflict, gin.H{"error": "כבר קיים מכשיר בשם זה בפאנל"})
			return
		}

		ipExists, err := store.DeviceIPExistsInPanel(c.Request.Context(), req.PanelID, req.IP, 0)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בבדיקת כתובת ה-IP"})
			return
		}
		if ipExists {
			c.JSON(http.StatusConflict, gin.H{"error": "כבר קיים מכשיר עם כתובת IP זו בפאנל"})
			return
		}

		dev := &domain.Device{
			PanelID:    req.PanelID,
			UserID:     userID,
			Name:       req.Name,
			Type:       req.Type,
			IsCritical: req.IsCritical,
		}

		created, err := store.CreateDevice(c.Request.Context(), dev, req.IP)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה ביצירת המכשיר"})
			return
		}

		auditPayload := deviceAuditPayload(created)
		if req.CopiedFromPanelID != nil {
			auditPayload["copied_from_panel_id"] = *req.CopiedFromPanelID
			auditPayload["copied_from_panel_name"] = req.CopiedFromPanelName
			if req.CopiedFromDashboardID != nil {
				auditPayload["copied_from_dashboard_id"] = *req.CopiedFromDashboardID
			}
			auditPayload["copied_from_dashboard_name"] = req.CopiedFromDashboardName
			if req.CopiedFromDeviceID != nil {
				auditPayload["copied_from_device_id"] = *req.CopiedFromDeviceID
			}
		}
		writeAuditLog(c, store, "device", created.ID, "create", nil, auditPayload)

		c.JSON(http.StatusCreated, created)
	}
}

type updateDeviceRequest struct {
	Name               string `json:"name" binding:"required"`
	Type               string `json:"type" binding:"required"`
	IsCritical         bool   `json:"is_critical"`
	NotificationsMuted *bool  `json:"notifications_muted,omitempty"`
	IP                 string `json:"ip,omitempty"`
	PanelID            *int64 `json:"panel_id,omitempty"`
}

func updateDeviceHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "מזהה לא תקין"})
			return
		}

		var req updateDeviceRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "בקשה לא תקינה"})
			return
		}

		req.Name = strings.TrimSpace(req.Name)
		if req.Name == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "שם הוא שדה חובה"})
			return
		}
		if req.IP != "" {
			address, err := normalizeTargetAddress(req.IP)
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "כתובת יעד לא תקינה"})
				return
			}
			req.IP = address
		}
		if !isValidDeviceType(req.Type) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "סוג מכשיר לא תקין"})
			return
		}

		// Ownership check
		ownerID, err := store.GetDeviceOwner(c.Request.Context(), id)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "מכשיר לא נמצא"})
			return
		}
		userID := auth.GetUserID(c)
		if ownerID != userID {
			c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
			return
		}

		dbCtx, cancel := dbReadContext(c)

		previousDevice, err := store.GetDevice(dbCtx, id)
		cancel()
		if err != nil {
			if err == pgx.ErrNoRows {
				c.JSON(http.StatusNotFound, gin.H{"error": "מכשיר לא נמצא"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת המכשיר"})
			return
		}

		var ipPtr *string
		if req.IP != "" {
			ipPtr = &req.IP
		}

		var panelIDPtr *int64
		if req.PanelID != nil {
			panelID := *req.PanelID
			dashboardID, err := store.GetPanelDashboardID(c.Request.Context(), panelID)
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "פאנל לא נמצא"})
				return
			}
			panelOwner, err := store.GetDashboardOwner(c.Request.Context(), dashboardID)
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "פאנל לא נמצא"})
				return
			}
			if panelOwner != userID {
				c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה להעביר מכשיר לפאנל של משתמש אחר"})
				return
			}
			panelIDPtr = &panelID
		}

		targetPanelID := previousDevice.PanelID
		if panelIDPtr != nil {
			targetPanelID = *panelIDPtr
		}
		nameExists, err := store.DeviceNameExistsInPanel(c.Request.Context(), targetPanelID, req.Name, id)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בבדיקת שם המכשיר"})
			return
		}
		if nameExists {
			c.JSON(http.StatusConflict, gin.H{"error": "כבר קיים מכשיר בשם זה בפאנל"})
			return
		}

		if ipPtr != nil {
			ipExists, err := store.DeviceIPExistsInPanel(c.Request.Context(), targetPanelID, *ipPtr, id)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בבדיקת כתובת ה-IP"})
				return
			}
			if ipExists {
				c.JSON(http.StatusConflict, gin.H{"error": "כבר קיים מכשיר עם כתובת IP זו בפאנל"})
				return
			}
		}

		if err := store.UpdateDeviceWithIP(
			c.Request.Context(),
			id,
			req.Name,
			req.Type,
			req.IsCritical,
			req.NotificationsMuted,
			ipPtr,
			panelIDPtr,
		); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בעדכון המכשיר"})
			return
		}

		updatedReadCtx, updatedCancel := dbReadContext(c)
		updatedDevice, err := store.GetDevice(updatedReadCtx, id)
		updatedCancel()
		if err != nil {
			nextPayload := map[string]interface{}{
				"panel_id":            previousDevice.PanelID,
				"name":                req.Name,
				"ip":                  previousDevice.IP,
				"type":                req.Type,
				"is_critical":         req.IsCritical,
				"notifications_muted": previousDevice.NotificationsMuted,
				"target_id":           previousDevice.TargetID,
			}
			if panelIDPtr != nil {
				nextPayload["panel_id"] = *panelIDPtr
			}
			if ipPtr != nil {
				nextPayload["ip"] = *ipPtr
			}
			if req.NotificationsMuted != nil {
				nextPayload["notifications_muted"] = *req.NotificationsMuted
			}

			writeAuditLog(c, store, "device", id, "update", deviceAuditPayload(previousDevice), nextPayload)
			c.JSON(http.StatusOK, gin.H{"ok": true})
			return
		}

		writeAuditLog(c, store, "device", id, "update", deviceAuditPayload(previousDevice), deviceAuditPayload(updatedDevice))

		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

func updateDeviceNotificationsHandler(store *db.Store) gin.HandlerFunc {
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

		ownerID, err := store.GetDeviceOwner(c.Request.Context(), id)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "מכשיר לא נמצא"})
			return
		}
		userID := auth.GetUserID(c)
		if ownerID != userID {
			c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
			return
		}

		dbCtx, cancel := dbReadContext(c)
		previousDevice, err := store.GetDevice(dbCtx, id)
		cancel()
		if err != nil {
			if err == pgx.ErrNoRows {
				c.JSON(http.StatusNotFound, gin.H{"error": "מכשיר לא נמצא"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת המכשיר"})
			return
		}

		if err := store.SetDeviceNotificationsMuted(c.Request.Context(), id, mutedAlways, mutedUntil); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בעדכון ההתראות"})
			return
		}

		nextPayload := deviceAuditPayload(previousDevice)
		if nextPayload == nil {
			nextPayload = map[string]interface{}{}
		}
		nextPayload["notifications_muted"] = *req.NotificationsMuted
		nextPayload["notifications_muted_always"] = mutedAlways
		nextPayload["notifications_muted_until"] = mutedUntil

		writeAuditLog(c, store, "device", id, "update", deviceAuditPayload(previousDevice), nextPayload)

		c.JSON(http.StatusOK, gin.H{
			"ok":                         true,
			"notifications_muted":        *req.NotificationsMuted,
			"notifications_muted_always": mutedAlways,
			"notifications_muted_until":  mutedUntil,
		})
	}
}

func deleteDeviceHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "מזהה לא תקין"})
			return
		}

		ownerID, err := store.GetDeviceOwner(c.Request.Context(), id)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "מכשיר לא נמצא"})
			return
		}
		userID := auth.GetUserID(c)
		if ownerID != userID {
			c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
			return
		}

		dbCtx, cancel := dbReadContext(c)
		defer cancel()

		device, err := store.GetDevice(dbCtx, id)
		if err != nil {
			if err == pgx.ErrNoRows {
				c.JSON(http.StatusNotFound, gin.H{"error": "מכשיר לא נמצא"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת המכשיר"})
			return
		}

		if err := store.DeleteDevice(c.Request.Context(), id); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה במחיקת המכשיר"})
			return
		}

		writeAuditLog(c, store, "device", id, "delete", deviceAuditPayload(device), nil)

		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

type reorderPanelDevicesRequest struct {
	SourcePanelID   int64   `json:"source_panel_id" binding:"required"`
	TargetPanelID   int64   `json:"target_panel_id" binding:"required"`
	MovedDeviceID   int64   `json:"moved_device_id" binding:"required"`
	SourceDeviceIDs []int64 `json:"source_device_ids"`
	TargetDeviceIDs []int64 `json:"target_device_ids"`
}

func reorderPanelDevicesHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req reorderPanelDevicesRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "בקשה לא תקינה"})
			return
		}

		sourceDashboardID, err := store.GetPanelDashboardID(c.Request.Context(), req.SourcePanelID)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "פאנל מקור לא נמצא"})
			return
		}
		targetDashboardID, err := store.GetPanelDashboardID(c.Request.Context(), req.TargetPanelID)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "פאנל יעד לא נמצא"})
			return
		}

		userID := auth.GetUserID(c)

		sourceOwnerID, err := store.GetDashboardOwner(c.Request.Context(), sourceDashboardID)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "פאנל מקור לא נמצא"})
			return
		}
		if sourceOwnerID != userID {
			c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
			return
		}

		targetOwnerID, err := store.GetDashboardOwner(c.Request.Context(), targetDashboardID)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "פאנל יעד לא נמצא"})
			return
		}
		if targetOwnerID != userID {
			c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
			return
		}

		dbCtx, cancel := dbReadContext(c)

		previousDevice, err := store.GetDevice(dbCtx, req.MovedDeviceID)
		cancel()
		if err != nil {
			if err == pgx.ErrNoRows {
				c.JSON(http.StatusNotFound, gin.H{"error": "מכשיר לא נמצא"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת המכשיר"})
			return
		}

		if req.SourcePanelID != req.TargetPanelID {
			nameExists, err := store.DeviceNameExistsInPanel(c.Request.Context(), req.TargetPanelID, previousDevice.Name, req.MovedDeviceID)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בבדיקת שם המכשיר"})
				return
			}
			if nameExists {
				c.JSON(http.StatusConflict, gin.H{"error": "כבר קיים מכשיר בשם זה בפאנל"})
				return
			}

			ipExists, err := store.DeviceIPExistsInPanel(c.Request.Context(), req.TargetPanelID, previousDevice.IP, req.MovedDeviceID)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בבדיקת כתובת ה-IP"})
				return
			}
			if ipExists {
				c.JSON(http.StatusConflict, gin.H{"error": "כבר קיים מכשיר עם כתובת IP זו בפאנל"})
				return
			}
		}

		if err := store.ReorderPanelDevices(
			c.Request.Context(),
			req.SourcePanelID,
			req.TargetPanelID,
			req.MovedDeviceID,
			req.SourceDeviceIDs,
			req.TargetDeviceIDs,
		); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}

		updatedReadCtx, updatedCancel := dbReadContext(c)
		updatedDevice, err := store.GetDevice(updatedReadCtx, req.MovedDeviceID)
		updatedCancel()
		if err != nil {
			writeAuditLog(c, store, "device", req.MovedDeviceID, "update",
				deviceAuditPayload(previousDevice),
				map[string]interface{}{
					"panel_id":    req.TargetPanelID,
					"name":        previousDevice.Name,
					"ip":          previousDevice.IP,
					"type":        previousDevice.Type,
					"is_critical": previousDevice.IsCritical,
					"target_id":   previousDevice.TargetID,
				},
			)
			c.JSON(http.StatusOK, gin.H{"ok": true})
			return
		}

		writeAuditLog(c, store, "device", req.MovedDeviceID, "update",
			deviceAuditPayload(previousDevice),
			deviceAuditPayload(updatedDevice),
		)

		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

type bulkDevicesRequest struct {
	DeviceIDs []int64 `json:"device_ids" binding:"required"`
}

type bulkMoveDevicesRequest struct {
	DeviceIDs     []int64 `json:"device_ids" binding:"required"`
	TargetPanelID int64   `json:"target_panel_id" binding:"required"`
}

type bulkUpdateDeviceTypeRequest struct {
	DeviceIDs []int64 `json:"device_ids" binding:"required"`
	Type      string  `json:"type" binding:"required"`
}

func bulkDeleteDevicesHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req bulkDevicesRequest
		if err := c.ShouldBindJSON(&req); err != nil || len(req.DeviceIDs) == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "בקשה לא תקינה"})
			return
		}

		userID := auth.GetUserID(c)
		if err := store.CheckDevicesOwnedBy(c.Request.Context(), req.DeviceIDs, userID); err != nil {
			c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
			return
		}

		// Capture pre-delete metadata for the audit trail before the devices
		// are gone.
		infos, err := store.GetDevicesAuditInfo(c.Request.Context(), req.DeviceIDs)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת המכשירים"})
			return
		}

		if err := store.DeleteDevicesBulk(c.Request.Context(), req.DeviceIDs); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה במחיקת המכשיר"})
			return
		}

		for _, info := range infos {
			writeAuditLog(c, store, "device", info.ID, "delete", deviceAuditInfoPayload(info), nil)
		}

		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

func bulkMoveDevicesHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req bulkMoveDevicesRequest
		if err := c.ShouldBindJSON(&req); err != nil || len(req.DeviceIDs) == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "בקשה לא תקינה"})
			return
		}

		userID := auth.GetUserID(c)
		if err := store.CheckDevicesOwnedBy(c.Request.Context(), req.DeviceIDs, userID); err != nil {
			c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
			return
		}

		targetDashboardID, err := store.GetPanelDashboardID(c.Request.Context(), req.TargetPanelID)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "פאנל יעד לא נמצא"})
			return
		}
		targetOwnerID, err := store.GetDashboardOwner(c.Request.Context(), targetDashboardID)
		if err != nil || targetOwnerID != userID {
			c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
			return
		}

		// Capture pre-move metadata (source panel) for the audit trail.
		infos, err := store.GetDevicesAuditInfo(c.Request.Context(), req.DeviceIDs)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת המכשירים"})
			return
		}

		if err := store.BulkMoveDevicesToPanel(c.Request.Context(), req.DeviceIDs, req.TargetPanelID); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בהעברת המכשירים"})
			return
		}

		for _, info := range infos {
			// action_type "update" (not "move") so this entry is visible
			// through ListCRUDHistory, which only surfaces create/update/delete.
			writeAuditLog(c, store, "device", info.ID, "update",
				map[string]interface{}{"panel_id": info.PanelID},
				map[string]interface{}{"panel_id": req.TargetPanelID},
			)
		}

		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

func bulkUpdateDeviceTypeHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req bulkUpdateDeviceTypeRequest
		if err := c.ShouldBindJSON(&req); err != nil || len(req.DeviceIDs) == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "בקשה לא תקינה"})
			return
		}
		if !isValidDeviceType(req.Type) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "סוג מכשיר לא תקין"})
			return
		}

		userID := auth.GetUserID(c)
		if err := store.CheckDevicesOwnedBy(c.Request.Context(), req.DeviceIDs, userID); err != nil {
			c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
			return
		}

		infos, err := store.GetDevicesAuditInfo(c.Request.Context(), req.DeviceIDs)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת המכשירים"})
			return
		}

		if err := store.BulkUpdateDeviceType(c.Request.Context(), req.DeviceIDs, req.Type); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בעדכון סוג המכשירים"})
			return
		}

		for _, info := range infos {
			writeAuditLog(c, store, "device", info.ID, "update",
				map[string]interface{}{"type": info.Type},
				map[string]interface{}{"type": req.Type},
			)
		}

		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

func getTargetSnapshotHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "מזהה לא תקין"})
			return
		}

		ctx, cancel := dbReadContext(c)
		defer cancel()

		if !assertTargetVisible(c, ctx, store, id) {
			return
		}

		target, err := store.GetTarget(ctx, id)
		if err != nil {
			if err == pgx.ErrNoRows {
				c.JSON(http.StatusNotFound, gin.H{"error": "target not found"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to get target"})
			return
		}

		if target.OneBefore != nil && target.OneBefore.Address != "" {
			userID := auth.GetUserID(c)
			role, _ := c.Get(auth.CtxRole)
			isAdmin := role == "admin"
			monitoredByIP, err := store.MonitoredHopMetaForUser(ctx, userID, isAdmin, []string{target.OneBefore.Address})
			if err == nil {
				target.OneBefore = mergeOneBeforeWithMonitoredData(target.OneBefore, monitoredByIP)
			}
		}

		c.JSON(http.StatusOK, target)
	}
}

func getTargetRouteHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "מזהה לא תקין"})
			return
		}

		ctx, cancel := dbReadContext(c)

		if !assertTargetVisible(c, ctx, store, id) {
			cancel()
			return
		}

		target, err := store.GetTarget(ctx, id)
		cancel()
		if err != nil {
			if err == pgx.ErrNoRows {
				c.JSON(http.StatusNotFound, gin.H{"error": "target not found"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to get target"})
			return
		}

		const (
			traceMaxHops         = 20
			traceTimeoutPerHopMs = 600
		)
		hops, err := ping.TraceRoute(c.Request.Context(), target.IP, traceMaxHops, traceTimeoutPerHopMs)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to trace route"})
			return
		}
		if hops == nil {
			hops = []string{}
		}
		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)
		isAdmin := role == "admin"
		// Traceroute can take tens of seconds. Use a fresh database deadline
		// afterward; reusing the pre-trace context makes every metadata lookup
		// fail once its five-second deadline has elapsed.
		monitoredByIP, err := loadRouteMonitoringMetadata(c, store, userID, isAdmin, hops)
		if err != nil {
			// Do not manufacture "unmonitored" results when metadata lookup
			// fails. An explicit error is safer than false diagnostic data.
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to resolve route monitoring metadata"})
			return
		}
		hopDetails := buildRouteHopDetails(hops, monitoredByIP)
		oneBefore := deriveOneBeforeFromHops(hops, target.IP, monitoredByIP)

		c.JSON(http.StatusOK, gin.H{
			"target_id":   target.ID,
			"ip":          target.IP,
			"hops":        hops,
			"hop_details": hopDetails,
			"one_before":  oneBefore,
		})
	}
}

// getCriticalTargetIDsHandler returns all target IDs for which the caller has at
// least one device marked is_critical. Used by the Network Health view to build
// the Grafana critical_targets variable.
func getCriticalTargetIDsHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID := auth.GetUserID(c)
		dbCtx, cancel := dbReadContext(c)
		defer cancel()
		ids, err := store.GetCriticalTargetIDs(dbCtx, userID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to query critical targets"})
			return
		}
		if ids == nil {
			ids = []int64{}
		}
		c.JSON(http.StatusOK, gin.H{"target_ids": ids})
	}
}

// getMutedTargetIDsHandler returns all target IDs for which the caller has at
// least one currently-muted device. Used by the Network Health view to build a
// Grafana scope_targets exclusion regex.
func getMutedTargetIDsHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID := auth.GetUserID(c)
		dbCtx, cancel := dbReadContext(c)
		defer cancel()
		ids, err := store.GetMutedTargetIDs(dbCtx, userID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to query muted targets"})
			return
		}
		if ids == nil {
			ids = []int64{}
		}
		c.JSON(http.StatusOK, gin.H{"target_ids": ids})
	}
}
