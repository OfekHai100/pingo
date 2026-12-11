package api

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"pinger/backend/internal/auth"
	"pinger/backend/internal/db"
	"pinger/backend/internal/domain"
)

// ── Reporting week helpers ────────────────────────────────────────────────────
// parseSundayDate and isWeekFinalized are retained for the frontend reporting
// week preset and scheduled-report period validation.

var sundayDateRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// parseSundayDate parses a YYYY-MM-DD string in loc, validates the date is a
// Sunday, and returns midnight on that day in loc.
func parseSundayDate(s string, loc *time.Location) (time.Time, error) {
	if loc == nil {
		loc = time.UTC
	}
	if !sundayDateRe.MatchString(s) {
		return time.Time{}, fmt.Errorf("invalid date format, expected YYYY-MM-DD")
	}
	t, err := time.ParseInLocation("2006-01-02", s, loc)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid date: %s", s)
	}
	if t.Weekday() != time.Sunday {
		return time.Time{}, fmt.Errorf("reporting week must start on a Sunday; %s is a %s", s, t.Weekday())
	}
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc), nil
}

// isWeekFinalized reports whether the Saturday ending the reporting week has
// fully elapsed in loc (i.e. the following Sunday 00:00 has arrived).
func isWeekFinalized(weekStart, now time.Time, loc *time.Location) bool {
	if loc == nil {
		loc = time.UTC
	}
	weekEnd := weekStart.AddDate(0, 0, 7)
	return !now.In(loc).Before(weekEnd)
}

func listRegistrationsHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		users, err := store.ListPendingUsers(c.Request.Context())
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת הרשמות ממתינות"})
			return
		}
		c.JSON(http.StatusOK, users)
	}
}

func approveRegistrationHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "מזהה לא תקין"})
			return
		}

		if err := store.ApproveUser(c.Request.Context(), id); err != nil {
			switch {
			case errors.Is(err, domain.ErrNotFound):
				c.JSON(http.StatusNotFound, gin.H{"error": "משתמש לא נמצא"})
			case errors.Is(err, domain.ErrAlreadyResolved):
				c.JSON(http.StatusConflict, gin.H{"error": "המשתמש כבר אושר"})
			default:
				c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה באישור המשתמש"})
			}
			return
		}

		c.JSON(http.StatusOK, gin.H{"ok": true, "message": "user approved"})
	}
}

func rejectRegistrationHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "מזהה לא תקין"})
			return
		}

		if err := store.RejectRegistration(c.Request.Context(), id); err != nil {
			switch {
			case errors.Is(err, domain.ErrNotFound):
				c.JSON(http.StatusNotFound, gin.H{"error": "הרשמה לא נמצאה"})
			case errors.Is(err, domain.ErrAlreadyResolved):
				c.JSON(http.StatusConflict, gin.H{"error": "ההרשמה כבר טופלה"})
			default:
				c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בדחיית ההרשמה"})
			}
			return
		}

		c.JSON(http.StatusOK, gin.H{"ok": true, "message": "registration rejected"})
	}
}

func listRegistrationHistoryHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		items, err := store.ListRegistrationHistory(c.Request.Context())
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת ההיסטוריה"})
			return
		}
		if items == nil {
			items = []domain.RegistrationHistoryItem{}
		}
		c.JSON(http.StatusOK, items)
	}
}

func listPasswordResetHistoryHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		items, err := store.ListResolvedPasswordResetRequests(c.Request.Context())
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת ההיסטוריה"})
			return
		}
		if items == nil {
			items = []domain.PasswordResetRequest{}
		}
		c.JSON(http.StatusOK, items)
	}
}

func listAdminUsersHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		users, err := store.ListApprovedUsers(c.Request.Context())
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת משתמשים"})
			return
		}
		c.JSON(http.StatusOK, users)
	}
}

type sensitiveActionRequest struct {
	CurrentPassword      string `json:"current_password"`
	PasswordConfirmation string `json:"password_confirmation"`
}

// verifySensitiveAction validates the two-password body and verifies the acting
// admin's credentials. Returns (adminUser, ok): if ok is false the handler has
// already written the response and the caller must return immediately.
func verifySensitiveAction(c *gin.Context, store *db.Store) (*domain.User, bool) {
	var req sensitiveActionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "בקשה לא תקינה"})
		return nil, false
	}
	if req.CurrentPassword == "" || req.PasswordConfirmation == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "שדות הסיסמה הם חובה"})
		return nil, false
	}
	if req.CurrentPassword != req.PasswordConfirmation {
		c.JSON(http.StatusBadRequest, gin.H{"error": "הסיסמאות אינן תואמות"})
		return nil, false
	}

	adminID := auth.GetUserID(c)
	admin, err := store.GetUserByID(c.Request.Context(), adminID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה באימות הזהות"})
		return nil, false
	}

	ok, err := auth.VerifyPassword(admin.PasswordHash, req.CurrentPassword)
	if err != nil || !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "סיסמה שגויה"})
		return nil, false
	}

	return admin, true
}

func promoteUserHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "מזהה לא תקין"})
			return
		}

		if _, ok := verifySensitiveAction(c, store); !ok {
			return
		}

		target, err := store.GetUserByID(c.Request.Context(), id)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				c.JSON(http.StatusNotFound, gin.H{"error": "משתמש לא נמצא"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת המשתמש"})
			return
		}

		if err := store.PromoteApprovedNonAdminUser(c.Request.Context(), id); err != nil {
			switch {
			case errors.Is(err, domain.ErrNotFound):
				c.JSON(http.StatusNotFound, gin.H{"error": "משתמש לא נמצא"})
			case errors.Is(err, domain.ErrAlreadyResolved):
				c.JSON(http.StatusConflict, gin.H{"error": "המשתמש כבר מנהל"})
			default:
				c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בהעלאת המשתמש לרמת מנהל"})
			}
			return
		}

		writeAuditLog(c, store, "user", id, "promote",
			map[string]interface{}{"username": target.Username, "role": "user"},
			map[string]interface{}{"username": target.Username, "role": "admin"},
		)

		c.JSON(http.StatusOK, gin.H{"ok": true, "message": "user promoted to admin"})
	}
}

func deleteAdminUserHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "מזהה לא תקין"})
			return
		}

		if _, ok := verifySensitiveAction(c, store); !ok {
			return
		}

		target, err := store.GetUserByID(c.Request.Context(), id)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				c.JSON(http.StatusNotFound, gin.H{"error": "משתמש לא נמצא"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת המשתמש"})
			return
		}

		if err := store.DeleteNonAdminUser(c.Request.Context(), id); err != nil {
			switch {
			case errors.Is(err, domain.ErrNotFound):
				c.JSON(http.StatusNotFound, gin.H{"error": "משתמש לא נמצא"})
			case errors.Is(err, domain.ErrIsAdmin):
				c.JSON(http.StatusConflict, gin.H{"error": "לא ניתן למחוק משתמש מנהל"})
			default:
				c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה במחיקת המשתמש"})
			}
			return
		}

		writeAuditLog(c, store, "user", id, "delete",
			map[string]interface{}{"username": target.Username, "role": target.Role},
			nil,
		)

		c.JSON(http.StatusOK, gin.H{"ok": true, "message": "user deleted"})
	}
}
