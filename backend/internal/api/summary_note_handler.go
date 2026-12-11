package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"pinger/backend/internal/auth"
	"pinger/backend/internal/db"
)

func listSummaryNotesHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		from, to, ok := parseSummaryWindow(c)
		if !ok {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid from/to parameters"})
			return
		}

		ctx, cancel := dbReadContext(c)
		defer cancel()

		entries, err := store.GetSummaryNotesInRange(ctx, from, to)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load notes"})
			return
		}
		if entries == nil {
			entries = []db.SummaryNoteEntry{}
		}
		c.JSON(http.StatusOK, entries)
	}
}

func getSummaryNoteHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		from, to, ok := parseSummaryWindow(c)
		if !ok {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid from/to parameters"})
			return
		}

		ctx, cancel := dbReadContext(c)
		defer cancel()

		note, err := store.GetSummaryNote(ctx, from, to)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load note"})
			return
		}

		c.JSON(http.StatusOK, gin.H{"content": note.Content})
	}
}

func upsertSummaryNoteHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID := auth.GetUserID(c)

		from, to, ok := parseSummaryWindow(c)
		if !ok {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid from/to parameters"})
			return
		}

		var body struct {
			Content string `json:"content"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
			return
		}

		ctx, cancel := dbReadContext(c)
		defer cancel()

		if err := store.UpsertSummaryNote(ctx, from, to, body.Content, userID); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to save note"})
			return
		}

		c.JSON(http.StatusOK, gin.H{"content": body.Content})
	}
}
