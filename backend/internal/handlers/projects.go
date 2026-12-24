package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/ujjwalanand678/ai_video/backend/internal/adapters"
	"github.com/ujjwalanand678/ai_video/backend/internal/database"
	"github.com/ujjwalanand678/ai_video/backend/internal/media"
	"github.com/ujjwalanand678/ai_video/backend/internal/orchestrator"
	"github.com/ujjwalanand678/ai_video/backend/internal/services"
	"github.com/ujjwalanand678/ai_video/backend/internal/worker"
)

// ProjectHandler serves projects, cross-model video continuation, real FFmpeg
// trimming, and multi-clip merging.
type ProjectHandler struct {
	db          *database.DB
	storageRoot string
	registry    *adapters.Registry
	engine      *orchestrator.Engine
	pkSvc       *services.ProviderKeyService
}

// NewProjectHandler builds the handler.
func NewProjectHandler(db *database.DB, storageRoot string, registry *adapters.Registry, pkSvc *services.ProviderKeyService) *ProjectHandler {
	return &ProjectHandler{
		db:          db,
		storageRoot: storageRoot,
		registry:    registry,
		engine:      orchestrator.New(registry),
		pkSvc:       pkSvc,
	}
}

func (h *ProjectHandler) resolveVideoDiskPath(videoURL string) (string, error) {
	rel := strings.TrimPrefix(strings.TrimSpace(videoURL), "/")
	rel = strings.TrimPrefix(rel, "media/")
	root := filepath.Clean(h.storageRoot)
	full := filepath.Clean(filepath.Join(root, rel))
	if !strings.HasPrefix(full+string(os.PathSeparator), root+string(os.PathSeparator)) {
		return "", fmt.Errorf("invalid media path")
	}
	return full, nil
}

// ListProjects returns all projects owned by the caller.
func (h *ProjectHandler) ListProjects(c *gin.Context) {
	type projectRow struct {
		ID                 string    `json:"id"`
		Name               string    `json:"name"`
		Description        string    `json:"description"`
		DefaultAspectRatio string    `json:"default_aspect_ratio"`
		DefaultResolution  string    `json:"default_resolution"`
		CreatedAt          time.Time `json:"created_at"`
		UpdatedAt          time.Time `json:"updated_at"`
	}
	out := []projectRow{}
	rows, err := h.db.Pool.Query(c.Request.Context(), `
		SELECT id::text, name, description, default_aspect_ratio, default_resolution, created_at, updated_at
		FROM projects WHERE user_id = $1 ORDER BY updated_at DESC`, userID(c))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load projects"})
		return
	}
	defer rows.Close()
	for rows.Next() {
		var p projectRow
		if err := rows.Scan(&p.ID, &p.Name, &p.Description, &p.DefaultAspectRatio, &p.DefaultResolution, &p.CreatedAt, &p.UpdatedAt); err == nil {
			out = append(out, p)
		}
	}
	c.JSON(http.StatusOK, gin.H{"projects": out})
}

// CreateProject creates a new workspace project.
func (h *ProjectHandler) CreateProject(c *gin.Context) {
	var body struct {
		Name               string `json:"name"`
		Description        string `json:"description"`
		DefaultAspectRatio string `json:"default_aspect_ratio"`
		DefaultResolution  string `json:"default_resolution"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || strings.TrimSpace(body.Name) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "project name is required"})
		return
	}
	if body.DefaultAspectRatio != "16:9" && body.DefaultAspectRatio != "9:16" && body.DefaultAspectRatio != "1:1" {
		body.DefaultAspectRatio = "16:9"
	}
	if body.DefaultResolution != "480p" && body.DefaultResolution != "720p" && body.DefaultResolution != "1080p" {
		body.DefaultResolution = "720p"
	}
	var id string
	var createdAt time.Time
	err := h.db.Pool.QueryRow(c.Request.Context(), `
		INSERT INTO projects (user_id, name, description, default_aspect_ratio, default_resolution)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id::text, created_at`,
		userID(c), strings.TrimSpace(body.Name), strings.TrimSpace(body.Description), body.DefaultAspectRatio, body.DefaultResolution,
	).Scan(&id, &createdAt)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to create project"})
		return
	}
	c.JSON(http.StatusCreated, gin.H{
		"id":                   id,
		"name":                 strings.TrimSpace(body.Name),
		"description":          strings.TrimSpace(body.Description),
		"default_aspect_ratio": body.DefaultAspectRatio,
		"default_resolution":   body.DefaultResolution,
		"created_at":           createdAt,
	})
}

// GetProject returns a single project owned by the caller along with its ordered video segments.
func (h *ProjectHandler) GetProject(c *gin.Context) {
	uid := userID(c)
	projectID := c.Param("id")
	ctx := c.Request.Context()

	var p struct {
		ID                 string    `json:"id"`
		Name               string    `json:"name"`
		Description        string    `json:"description"`
		DefaultAspectRatio string    `json:"default_aspect_ratio"`
		DefaultResolution  string    `json:"default_resolution"`
		CreatedAt          time.Time `json:"created_at"`
		UpdatedAt          time.Time `json:"updated_at"`
	}
	err := h.db.Pool.QueryRow(ctx, `
		SELECT id::text, name, description, default_aspect_ratio, default_resolution, created_at, updated_at
		FROM projects WHERE id = $1 AND user_id = $2`, projectID, uid).
		Scan(&p.ID, &p.Name, &p.Description, &p.DefaultAspectRatio, &p.DefaultResolution, &p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "project not found"})
		return
	}

	type segmentRow struct {
		ID             string    `json:"id"`
		VideoID        string    `json:"video_id"`
		ParentVideoID  *string   `json:"parent_video_id,omitempty"`
		SequenceOrder  int       `json:"sequence_order"`
		VideoURL       string    `json:"video_url"`
		PosterURL      string    `json:"poster_url"`
		Duration       int       `json:"duration"`
		AspectRatio    string    `json:"aspect_ratio"`
		ProviderUsed   string    `json:"provider_used"`
		Prompt         string    `json:"prompt"`
		ModelID        string    `json:"model_id"`
		ContinuityNote string    `json:"continuity_note"`
		CreatedAt      time.Time `json:"created_at"`
	}
	segments := []segmentRow{}
	rows, qErr := h.db.Pool.Query(ctx, `
		SELECT s.id::text, s.video_id::text, s.parent_video_id::text, s.sequence_order,
		       v.video_url, v.poster_url, v.duration, v.aspect_ratio, v.provider_used,
		       s.prompt, s.model_id, s.continuity_note, s.created_at
		FROM video_segments s
		JOIN videos v ON v.id = s.video_id
		WHERE s.project_id = $1 AND s.user_id = $2
		ORDER BY s.sequence_order ASC, s.created_at ASC`, projectID, uid)
	if qErr == nil {
		defer rows.Close()
		for rows.Next() {
			var s segmentRow
			if scanErr := rows.Scan(&s.ID, &s.VideoID, &s.ParentVideoID, &s.SequenceOrder,
				&s.VideoURL, &s.PosterURL, &s.Duration, &s.AspectRatio, &s.ProviderUsed,
				&s.Prompt, &s.ModelID, &s.ContinuityNote, &s.CreatedAt); scanErr == nil {
				segments = append(segments, s)
			}
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"project":  p,
		"segments": segments,
	})
}

// UpdateProject modifies name, description, or defaults on a project owned by the caller.
func (h *ProjectHandler) UpdateProject(c *gin.Context) {
	uid := userID(c)
	projectID := c.Param("id")
	var body struct {
		Name               *string `json:"name"`
		Description        *string `json:"description"`
		DefaultAspectRatio *string `json:"default_aspect_ratio"`
		DefaultResolution  *string `json:"default_resolution"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}

	ctx := c.Request.Context()
	var name, desc, aspect, res string
	err := h.db.Pool.QueryRow(ctx, `
		SELECT name, description, default_aspect_ratio, default_resolution
		FROM projects WHERE id = $1 AND user_id = $2`, projectID, uid).
		Scan(&name, &desc, &aspect, &res)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "project not found"})
		return
	}
	if body.Name != nil && strings.TrimSpace(*body.Name) != "" {
		name = strings.TrimSpace(*body.Name)
	}
	if body.Description != nil {
		desc = strings.TrimSpace(*body.Description)
	}
	if body.DefaultAspectRatio != nil && (*body.DefaultAspectRatio == "16:9" || *body.DefaultAspectRatio == "9:16" || *body.DefaultAspectRatio == "1:1") {
		aspect = *body.DefaultAspectRatio
	}
	if body.DefaultResolution != nil && (*body.DefaultResolution == "480p" || *body.DefaultResolution == "720p" || *body.DefaultResolution == "1080p") {
		res = *body.DefaultResolution
	}

	var updatedAt time.Time
	err = h.db.Pool.QueryRow(ctx, `
		UPDATE projects
		SET name = $3, description = $4, default_aspect_ratio = $5, default_resolution = $6, updated_at = CURRENT_TIMESTAMP
		WHERE id = $1 AND user_id = $2
		RETURNING updated_at`, projectID, uid, name, desc, aspect, res).Scan(&updatedAt)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to update project"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"id":                   projectID,
		"name":                 name,
		"description":          desc,
		"default_aspect_ratio": aspect,
		"default_resolution":   res,
		"updated_at":           updatedAt,
	})
}

// AddProjectSegment adds an existing user video into a project's ordered timeline.
func (h *ProjectHandler) AddProjectSegment(c *gin.Context) {
	uid := userID(c)
	projectID := c.Param("id")
	var body struct {
		VideoID string `json:"video_id"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || strings.TrimSpace(body.VideoID) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "video_id is required"})
		return
	}
	ctx := c.Request.Context()
	var exists bool
	if err := h.db.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM projects WHERE id = $1 AND user_id = $2)`, projectID, uid).Scan(&exists); err != nil || !exists {
		c.JSON(http.StatusNotFound, gin.H{"error": "project not found"})
		return
	}
	var providerUsed, prompt string
	if err := h.db.Pool.QueryRow(ctx, `
		SELECT v.provider_used, COALESCE(j.prompt, '')
		FROM videos v LEFT JOIN jobs j ON j.id = v.job_id
		WHERE v.id = $1 AND v.user_id = $2`, body.VideoID, uid).Scan(&providerUsed, &prompt); err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "video not found"})
		return
	}
	var nextOrder int
	_ = h.db.Pool.QueryRow(ctx, `SELECT COALESCE(MAX(sequence_order), -1) + 1 FROM video_segments WHERE project_id = $1`, projectID).Scan(&nextOrder)
	var segID string
	err := h.db.Pool.QueryRow(ctx, `
		INSERT INTO video_segments (project_id, user_id, video_id, sequence_order, prompt, model_id)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id::text`, projectID, uid, body.VideoID, nextOrder, prompt, providerUsed).Scan(&segID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to add segment"})
		return
	}
	_, _ = h.db.Pool.Exec(ctx, `UPDATE projects SET updated_at = CURRENT_TIMESTAMP WHERE id = $1`, projectID)
	c.JSON(http.StatusCreated, gin.H{
		"id":             segID,
		"project_id":     projectID,
		"video_id":       body.VideoID,
		"sequence_order": nextOrder,
	})
}

// DeleteProject deletes a project owned by the caller (segments cascade).
func (h *ProjectHandler) DeleteProject(c *gin.Context) {
	uid := userID(c)
	projectID := c.Param("id")
	tag, err := h.db.Pool.Exec(c.Request.Context(), `DELETE FROM projects WHERE id = $1 AND user_id = $2`, projectID, uid)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to delete project"})
		return
	}
	if tag.RowsAffected() == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "project not found"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"deleted": true, "id": projectID})
}

// DeleteProjectSegment removes a single segment from a project timeline without deleting the video asset.
func (h *ProjectHandler) DeleteProjectSegment(c *gin.Context) {
	uid := userID(c)
	projectID := c.Param("id")
	segmentID := c.Param("segment_id")
	tag, err := h.db.Pool.Exec(c.Request.Context(), `
		DELETE FROM video_segments WHERE id = $1 AND project_id = $2 AND user_id = $3`,
		segmentID, projectID, uid)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to remove segment"})
		return
	}
	if tag.RowsAffected() == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "segment not found"})
		return
	}
	_, _ = h.db.Pool.Exec(c.Request.Context(), `UPDATE projects SET updated_at = CURRENT_TIMESTAMP WHERE id = $1 AND user_id = $2`, projectID, uid)
	c.JSON(http.StatusOK, gin.H{"deleted": true, "id": segmentID})
}

// ReorderProjectSegments updates sequence_order for a project's timeline transactionally.
func (h *ProjectHandler) ReorderProjectSegments(c *gin.Context) {
	uid := userID(c)
	projectID := c.Param("id")
	var body struct {
		SegmentIDs []string `json:"segment_ids"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || len(body.SegmentIDs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "segment_ids is required"})
		return
	}
	ctx := c.Request.Context()
	tx, err := h.db.Pool.Begin(ctx)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to start reorder transaction"})
		return
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	for idx, segID := range body.SegmentIDs {
		if _, err := tx.Exec(ctx, `
			UPDATE video_segments SET sequence_order = $1
			WHERE id = $2 AND project_id = $3 AND user_id = $4`,
			idx, segID, projectID, uid); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to reorder segments"})
			return
		}
	}
	_, _ = tx.Exec(ctx, `UPDATE projects SET updated_at = CURRENT_TIMESTAMP WHERE id = $1 AND user_id = $2`, projectID, uid)
	if err := tx.Commit(ctx); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to commit reorder"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"project_id": projectID, "segment_ids": body.SegmentIDs})
}

// TrimVideo trims an existing user video using real FFmpeg and saves a new asset.
func (h *ProjectHandler) TrimVideo(c *gin.Context) {
	uid := userID(c)
	videoID := c.Param("id")
	var body struct {
		StartMS int `json:"start_ms"`
		EndMS   int `json:"end_ms"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid trim parameters"})
		return
	}
	if body.StartMS < 0 || (body.EndMS > 0 && body.EndMS <= body.StartMS) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "end_ms must be greater than start_ms"})
		return
	}

	ctx := c.Request.Context()
	var srcURL, aspect, prompt string
	err := h.db.Pool.QueryRow(ctx, `
		SELECT v.video_url, v.aspect_ratio, COALESCE(j.prompt, '')
		FROM videos v LEFT JOIN jobs j ON j.id = v.job_id
		WHERE v.id = $1 AND v.user_id = $2`, videoID, uid).
		Scan(&srcURL, &aspect, &prompt)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "video not found"})
		return
	}
	srcPath, err := h.resolveVideoDiskPath(srcURL)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid source path"})
		return
	}

	hexID, _ := randomHex(6)
	stem := fmt.Sprintf("trim_%d_%s", time.Now().UTC().Unix(), hexID)
	outPath := filepath.Join(h.storageRoot, "processed", stem+".mp4")
	durMS, err := media.TrimClip(ctx, srcPath, body.StartMS, body.EndMS, outPath)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	posterURL := ""
	posterPath := filepath.Join(h.storageRoot, "posters", stem+".jpg")
	if pErr := media.ExtractLastFrame(ctx, outPath, posterPath); pErr == nil {
		posterURL = "/media/posters/" + stem + ".jpg"
	}

	newPrompt := strings.TrimSpace(prompt) + " (trimmed)"
	newVideoURL := "/media/processed/" + stem + ".mp4"
	newID, newJobID, createdAt, err := h.insertDerivedVideo(ctx, uid, videoID, "", "video_edit", newPrompt, newVideoURL, posterURL, durMS, aspect, "local-ffmpeg/trim", map[string]any{
		"start_ms": body.StartMS, "end_ms": body.EndMS, "parent_video_id": videoID,
	})
	if err != nil {
		_ = os.Remove(outPath)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to save trimmed video"})
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"id":            newID,
		"job_id":        newJobID,
		"video_url":     newVideoURL,
		"poster_url":    posterURL,
		"duration":      durMS,
		"aspect_ratio":  aspect,
		"provider_used": "local-ffmpeg/trim",
		"prompt":        newPrompt,
		"created_at":    createdAt,
	})
}

// MergeClips concatenates ordered user videos via real FFmpeg concat filter.
func (h *ProjectHandler) MergeClips(c *gin.Context) {
	uid := userID(c)
	var body struct {
		VideoIDs   []string `json:"video_ids"`
		Title      string   `json:"title"`
		Aspect     string   `json:"aspect_ratio"`
		Resolution string   `json:"resolution"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || len(body.VideoIDs) < 2 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "select at least 2 videos to merge"})
		return
	}
	if len(body.VideoIDs) > 10 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "maximum 10 clips per merge"})
		return
	}
	if body.Aspect != "16:9" && body.Aspect != "9:16" && body.Aspect != "1:1" {
		body.Aspect = "16:9"
	}
	if body.Resolution != "480p" && body.Resolution != "720p" && body.Resolution != "1080p" {
		body.Resolution = "720p"
	}

	ctx := c.Request.Context()
	clipPaths := make([]string, 0, len(body.VideoIDs))
	for _, vid := range body.VideoIDs {
		var vURL string
		if err := h.db.Pool.QueryRow(ctx, `SELECT video_url FROM videos WHERE id = $1 AND user_id = $2`, vid, uid).Scan(&vURL); err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": fmt.Sprintf("video %s not found", vid)})
			return
		}
		diskPath, err := h.resolveVideoDiskPath(vURL)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid video path"})
			return
		}
		if _, statErr := os.Stat(diskPath); statErr != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "video file missing on disk"})
			return
		}
		clipPaths = append(clipPaths, diskPath)
	}

	w, hPx := media.ResolutionDims(body.Resolution, body.Aspect)
	hexID, _ := randomHex(6)
	stem := fmt.Sprintf("merge_%d_%s", time.Now().UTC().Unix(), hexID)
	outPath := filepath.Join(h.storageRoot, "processed", stem+".mp4")

	durMS, err := media.ConcatClips(ctx, clipPaths, w, hPx, 24, outPath)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	posterURL := ""
	posterPath := filepath.Join(h.storageRoot, "posters", stem+".jpg")
	if pErr := worker.RunFFmpeg(ctx, 20*time.Second, "-y", "-i", outPath, "-frames:v", "1", posterPath); pErr == nil {
		posterURL = "/media/posters/" + stem + ".jpg"
	}

	title := strings.TrimSpace(body.Title)
	if title == "" {
		title = fmt.Sprintf("Merged sequence (%d clips)", len(clipPaths))
	}
	newVideoURL := "/media/processed/" + stem + ".mp4"
	projectID := strings.TrimSpace(c.Param("id"))
	if projectID == "default" {
		projectID = ""
	}
	newID, newJobID, createdAt, err := h.insertDerivedVideo(ctx, uid, body.VideoIDs[0], projectID, "video_edit", title, newVideoURL, posterURL, durMS, body.Aspect, "local-ffmpeg/merge", map[string]any{
		"merged_video_ids": body.VideoIDs, "resolution": body.Resolution,
	})
	if err != nil {
		_ = os.Remove(outPath)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to save merged video"})
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"id":            newID,
		"job_id":        newJobID,
		"video_url":     newVideoURL,
		"poster_url":    posterURL,
		"duration":      durMS,
		"aspect_ratio":  body.Aspect,
		"provider_used": "local-ffmpeg/merge",
		"prompt":        title,
		"created_at":    createdAt,
	})
}

// ExtendVideo implements cross-model video continuation: extracts the final
// frame from the source video, preserves prompt/aspect/style, orchestrates a
// compatible free model (with safe fallback), concatenates the segments with
// FFmpeg, and records lineage + switching history.
func (h *ProjectHandler) ExtendVideo(c *gin.Context) {
	uid := userID(c)
	parentID := c.Param("id")
	var body struct {
		Prompt            string `json:"prompt"`
		ModelID           string `json:"model_id"`
		AutoSwitch        *bool  `json:"auto_switch"`
		AllowPaidOverride bool   `json:"allow_paid_override"`
		DurationSec       int    `json:"duration_sec"`
		Resolution        string `json:"resolution"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	if body.DurationSec <= 0 {
		body.DurationSec = 5
	}
	if body.Resolution != "480p" && body.Resolution != "720p" && body.Resolution != "1080p" {
		body.Resolution = "720p"
	}
	autoSwitch := true
	if body.AutoSwitch != nil {
		autoSwitch = *body.AutoSwitch
	}

	ctx := c.Request.Context()
	var prevURL, prevPrompt, prevAspect, prevProvider string
	err := h.db.Pool.QueryRow(ctx, `
		SELECT v.video_url, COALESCE(j.prompt, ''), v.aspect_ratio, v.provider_used
		FROM videos v LEFT JOIN jobs j ON j.id = v.job_id
		WHERE v.id = $1 AND v.user_id = $2`, parentID, uid).
		Scan(&prevURL, &prevPrompt, &prevAspect, &prevProvider)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "source video not found"})
		return
	}
	prevDiskPath, err := h.resolveVideoDiskPath(prevURL)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid source video path"})
		return
	}

	hexID, _ := randomHex(6)
	frameStem := fmt.Sprintf("frame_%d_%s", time.Now().UTC().Unix(), hexID)
	frameRel := "/uploads/frames/" + frameStem + ".jpg"
	frameDiskPath := filepath.Join(h.storageRoot, "uploads", "frames", frameStem+".jpg")
	if err := media.ExtractLastFrame(ctx, prevDiskPath, frameDiskPath); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": fmt.Sprintf("extract final frame: %v", err)})
		return
	}

	contPrompt := strings.TrimSpace(body.Prompt)
	if contPrompt == "" {
		contPrompt = strings.TrimSpace(prevPrompt)
	} else if prevPrompt != "" && !strings.Contains(strings.ToLower(contPrompt), strings.ToLower(prevPrompt[:minInt(len(prevPrompt), 24)])) {
		contPrompt = strings.TrimSpace(prevPrompt) + " — continuing: " + contPrompt
	}

	keyLookup := adapters.KeyStateLookup{}
	if h.pkSvc != nil {
		if items, lErr := h.pkSvc.List(ctx, uid); lErr == nil {
			for _, it := range items {
				keyLookup[it.Provider] = struct {
					Configured bool
					Source     string
					Hint       string
				}{Configured: it.Configured, Source: it.Source, Hint: it.Hint}
			}
		}
	}

	segJobID := fmt.Sprintf("ext_%d_%s", time.Now().UTC().Unix(), hexID)
	tempDir := filepath.Join(h.storageRoot, "temp")
	execOut, err := h.engine.Execute(ctx, orchestrator.ExecutionInput{
		Request: adapters.GenerationRequest{
			GenerationID:   segJobID,
			JobID:          segJobID,
			UserID:         uid,
			Operation:      adapters.OpVideoExtension,
			Prompt:         contPrompt,
			ReferenceFrame: frameRel,
			AspectRatio:    prevAspect,
			Resolution:     body.Resolution,
			DurationSec:    body.DurationSec,
			OutputDir:      tempDir,
		},
		PreferredModel:    body.ModelID,
		AutoSwitch:        autoSwitch,
		AllowPaidOverride: body.AllowPaidOverride,
		MaxAttempts:       3,
		KeyLookup:      keyLookup,
		KeyResolver: func(rctx context.Context, ruid, providerKeyID string) string {
			if h.pkSvc == nil {
				return ""
			}
			return h.pkSvc.ResolveKey(rctx, ruid, providerKeyID)
		},
	})
	if err != nil {
		resp := gin.H{"error": err.Error()}
		if execOut != nil {
			resp["attempts"] = execOut.Attempts
			resp["switches"] = execOut.Switches
		}
		c.JSON(http.StatusBadGateway, resp)
		return
	}
	if execOut != nil && execOut.Result != nil && strings.HasPrefix(execOut.Result.VideoPath, tempDir) {
		defer func() { _ = os.Remove(execOut.Result.VideoPath) }()
	}

	w, hPx := media.ResolutionDims(body.Resolution, prevAspect)
	outStem := fmt.Sprintf("cont_%d_%s", time.Now().UTC().Unix(), hexID)
	outPath := filepath.Join(h.storageRoot, "processed", outStem+".mp4")
	durMS, err := media.ConcatClips(ctx, []string{prevDiskPath, execOut.Result.VideoPath}, w, hPx, 24, outPath)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": fmt.Sprintf("merge continuation segment: %v", err)})
		return
	}

	posterURL := ""
	posterPath := filepath.Join(h.storageRoot, "posters", outStem+".jpg")
	if pErr := worker.RunFFmpeg(ctx, 20*time.Second, "-y", "-i", outPath, "-frames:v", "1", posterPath); pErr == nil {
		posterURL = "/media/posters/" + outStem + ".jpg"
	}

	continuityNote := fmt.Sprintf("Continued from %s using %s via extracted final frame.", prevProvider, execOut.SelectedID)
	if prevProvider != execOut.SelectedID {
		continuityNote += " Cross-model continuation cannot guarantee identical character pose or motion state."
	}

	newVideoURL := "/media/processed/" + outStem + ".mp4"
	newID, newJobID, createdAt, err := h.insertDerivedVideo(ctx, uid, parentID, "", "video_edit", contPrompt, newVideoURL, posterURL, durMS, prevAspect, execOut.SelectedID, map[string]any{
		"parent_video_id": parentID,
		"reference_frame": frameRel,
		"previous_model":  prevProvider,
		"current_model":   execOut.SelectedID,
		"continuity_note": continuityNote,
		"fallback_used":   execOut.FallbackUsed,
	})
	if err != nil {
		_ = os.Remove(outPath)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to persist continued video"})
		return
	}

	// Auto-append extended clip to the parent video's project timeline when present.
	var parentProjID string
	if pErr := h.db.Pool.QueryRow(ctx, `
		SELECT project_id::text FROM video_segments WHERE video_id = $1 AND user_id = $2 ORDER BY created_at DESC LIMIT 1`,
		parentID, uid).Scan(&parentProjID); pErr == nil && parentProjID != "" {
		var nextOrder int
		_ = h.db.Pool.QueryRow(ctx, `SELECT COALESCE(MAX(sequence_order), -1) + 1 FROM video_segments WHERE project_id = $1`, parentProjID).Scan(&nextOrder)
		_, _ = h.db.Pool.Exec(ctx, `
			INSERT INTO video_segments (project_id, user_id, job_id, video_id, parent_video_id, sequence_order, start_frame_url, prompt, model_id, continuity_note)
			VALUES ($1, $2, $3::uuid, $4::uuid, $5::uuid, $6, $7, $8, $9, $10)`,
			parentProjID, uid, newJobID, newID, parentID, nextOrder, "/media"+frameRel, contPrompt, execOut.SelectedID, continuityNote)
		_, _ = h.db.Pool.Exec(ctx, `UPDATE projects SET updated_at = CURRENT_TIMESTAMP WHERE id = $1`, parentProjID)
	}

	// Persist attempts, switches, and daily provider usage for full audit trail.
	for _, a := range execOut.Attempts {
		_, _ = h.db.Pool.Exec(ctx, `
			INSERT INTO generation_attempts (generation_id, job_id, user_id, provider_id, model_id, attempt_number, status, error_class, error_message, actual_cost_usd, started_at, finished_at)
			VALUES ($1::uuid, $1::uuid, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
			newJobID, uid, a.ProviderID, a.ModelID, a.AttemptNumber, a.Status, string(a.ErrorClass), a.ErrorMessage, a.CostUSD, a.StartedAt, a.FinishedAt)

		okInc, failInc := 0, 0
		if a.Status == "COMPLETED" {
			okInc = 1
		} else {
			failInc = 1
		}
		_, _ = h.db.Pool.Exec(ctx, `
			INSERT INTO provider_usage (user_id, provider_id, model_id, usage_date, requests_count, success_count, failure_count, estimated_cost_usd)
			VALUES ($1, $2, $3, CURRENT_DATE, 1, $4, $5, $6)
			ON CONFLICT (user_id, provider_id, model_id, usage_date) DO UPDATE SET
				requests_count = provider_usage.requests_count + 1,
				success_count = provider_usage.success_count + EXCLUDED.success_count,
				failure_count = provider_usage.failure_count + EXCLUDED.failure_count,
				estimated_cost_usd = provider_usage.estimated_cost_usd + EXCLUDED.estimated_cost_usd,
				updated_at = CURRENT_TIMESTAMP`,
			uid, a.ProviderID, a.ModelID, okInc, failInc, a.CostUSD)
	}
	for _, s := range execOut.Switches {
		_, _ = h.db.Pool.Exec(ctx, `
			INSERT INTO model_switches (generation_id, job_id, user_id, from_provider, from_model, to_provider, to_model, reason, error_class, automatic)
			VALUES ($1::uuid, $1::uuid, $2, $3, $4, $5, $6, $7, $8, $9)`,
			newJobID, uid, s.FromProvider, s.FromModel, s.ToProvider, s.ToModel, s.Reason, string(s.ErrorClass), s.Automatic)
	}

	c.JSON(http.StatusCreated, gin.H{
		"id":              newID,
		"job_id":          newJobID,
		"parent_video_id": parentID,
		"video_url":       newVideoURL,
		"poster_url":      posterURL,
		"reference_frame": "/media" + frameRel,
		"duration":        durMS,
		"aspect_ratio":    prevAspect,
		"previous_model":  prevProvider,
		"provider_used":   execOut.SelectedID,
		"fallback_used":   execOut.FallbackUsed,
		"continuity_note": continuityNote,
		"attempts":        execOut.Attempts,
		"switches":        execOut.Switches,
		"prompt":          contPrompt,
		"created_at":      createdAt,
	})
}

func (h *ProjectHandler) insertDerivedVideo(
	ctx context.Context,
	uid, parentVideoID, projectID, jobType, prompt, videoURL, posterURL string,
	durMS int, aspect, providerUsed string,
	settings map[string]any,
) (videoID, jobID string, createdAt time.Time, err error) {
	rawSettings, _ := json.Marshal(settings)
	tx, err := h.db.Pool.Begin(ctx)
	if err != nil {
		return "", "", time.Time{}, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	err = tx.QueryRow(ctx, `
		INSERT INTO jobs (user_id, type, status, progress, credits_cost, prompt, settings, provider_id, model_id, parent_video_id, project_id)
		VALUES ($1, $2::job_type_enum, 'COMPLETED', 100, 0, $3, $4, $5, $5, NULLIF($6,'')::uuid, NULLIF($7,'')::uuid)
		RETURNING id::text`,
		uid, jobType, prompt, rawSettings, providerUsed, parentVideoID, projectID,
	).Scan(&jobID)
	if err != nil {
		return "", "", time.Time{}, err
	}
	_, _ = tx.Exec(ctx, `UPDATE jobs SET generation_id = id WHERE id = $1::uuid`, jobID)

	err = tx.QueryRow(ctx, `
		INSERT INTO videos (user_id, job_id, video_url, poster_url, duration, aspect_ratio, provider_used)
		VALUES ($1, $2::uuid, $3, $4, $5, $6, $7)
		RETURNING id::text, created_at`,
		uid, jobID, videoURL, posterURL, durMS, aspect, providerUsed,
	).Scan(&videoID, &createdAt)
	if err != nil {
		return "", "", time.Time{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", "", time.Time{}, err
	}
	return videoID, jobID, createdAt, nil
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
