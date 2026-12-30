package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"novelfilm/internal/config"
	"novelfilm/internal/domain"
	"novelfilm/internal/exporter"
	"novelfilm/internal/llm"
	"novelfilm/internal/media"
	"novelfilm/internal/pipeline"
	"novelfilm/internal/store"
)

// Server exposes NovelFilm REST API, SSE event stream, and local media hosting.
type Server struct {
	cfg   config.Config
	store *store.FileStore
	llm   *llm.Client
	pipe  *pipeline.Service
	queue *media.Queue
	bus   *media.EventBus
	mux   *http.ServeMux
}

// New constructs a Server with all routes registered.
func New(
	cfg config.Config,
	st *store.FileStore,
	llmClient *llm.Client,
	pipe *pipeline.Service,
	queue *media.Queue,
	bus *media.EventBus,
) *Server {
	s := &Server{
		cfg:   cfg,
		store: st,
		llm:   llmClient,
		pipe:  pipe,
		queue: queue,
		bus:   bus,
		mux:   http.NewServeMux(),
	}
	s.registerRoutes()
	return s
}

// Handler wraps the router with CORS and panic recovery middleware.
func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, Accept")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		defer func() {
			if rec := recover(); rec != nil {
				writeError(w, http.StatusInternalServerError, fmt.Sprintf("internal error: %v", rec))
			}
		}()
		s.mux.ServeHTTP(w, r)
	})
}

func (s *Server) registerRoutes() {
	// Health & Settings
	s.mux.HandleFunc("GET /api/health", s.handleHealth)
	s.mux.HandleFunc("GET /api/settings", s.handleGetSettings)
	s.mux.HandleFunc("PUT /api/settings", s.handleUpdateSettings)
	s.mux.HandleFunc("POST /api/settings/test", s.handleTestSettings)
	s.mux.HandleFunc("POST /api/settings/models", s.handleFetchModels)

	// Projects
	s.mux.HandleFunc("GET /api/projects", s.handleListProjects)
	s.mux.HandleFunc("POST /api/projects", s.handleCreateProject)
	s.mux.HandleFunc("POST /api/projects/sample", s.handleCreateSampleProject)
	s.mux.HandleFunc("GET /api/projects/{id}", s.handleGetProject)
	s.mux.HandleFunc("PUT /api/projects/{id}", s.handleUpdateProject)
	s.mux.HandleFunc("DELETE /api/projects/{id}", s.handleDeleteProject)

	// Chapters & L1/L2 Pyramid Index
	s.mux.HandleFunc("GET /api/projects/{id}/chapters", s.handleListChapters)
	s.mux.HandleFunc("GET /api/projects/{id}/chapters/{chapterId}", s.handleGetChapter)
	s.mux.HandleFunc("POST /api/projects/{id}/chapters/import", s.handleImportChapters)
	s.mux.HandleFunc("POST /api/projects/{id}/chapters/batch-index", s.handleBatchIndexChapters)
	s.mux.HandleFunc("PUT /api/projects/{id}/chapters/{chapterId}", s.handleUpdateChapter)
	s.mux.HandleFunc("DELETE /api/projects/{id}/chapters/{chapterId}", s.handleDeleteChapter)
	s.mux.HandleFunc("POST /api/projects/{id}/chapters/{chapterId}/summarize", s.handleSummarizeChapter)
	s.mux.HandleFunc("GET /api/projects/{id}/stages", s.handleListStages)
	s.mux.HandleFunc("POST /api/projects/{id}/stages/build", s.handleBuildStages)

	// Step 2: Cross-Chapter Mega-Arcs & Episode Beat Sheets
	s.mux.HandleFunc("GET /api/projects/{id}/arcs", s.handleListArcs)
	s.mux.HandleFunc("POST /api/projects/{id}/arcs/plan", s.handlePlanArcs)
	s.mux.HandleFunc("PUT /api/projects/{id}/arcs/{arcId}", s.handleUpdateArc)
	s.mux.HandleFunc("DELETE /api/projects/{id}/arcs/{arcId}", s.handleDeleteArc)
	s.mux.HandleFunc("POST /api/projects/{id}/arcs/{arcId}/beats/{beatId}/generate-episode", s.handleGenerateEpisodeFromBeat)

	// Step 3: Rolling State Ledger & Script Linter
	s.mux.HandleFunc("GET /api/projects/{id}/ledger", s.handleGetLedger)
	s.mux.HandleFunc("PUT /api/projects/{id}/ledger", s.handleUpdateLedger)
	s.mux.HandleFunc("POST /api/projects/{id}/episodes/{epId}/update-ledger", s.handleUpdateLedgerFromEpisode)
	s.mux.HandleFunc("POST /api/projects/{id}/episodes/{epId}/lint", s.handleLintEpisode)

	// Story Bible
	s.mux.HandleFunc("GET /api/projects/{id}/bible", s.handleGetBible)
	s.mux.HandleFunc("PUT /api/projects/{id}/bible", s.handleUpdateBible)
	s.mux.HandleFunc("POST /api/projects/{id}/bible/extract", s.handleExtractBible)
	s.mux.HandleFunc("GET /api/projects/{id}/bible/diff", s.handleBibleDiff)
	s.mux.HandleFunc("POST /api/projects/{id}/bible/upload", s.handleUploadBibleAsset)

	// Episodes
	s.mux.HandleFunc("GET /api/projects/{id}/episodes", s.handleListEpisodes)
	s.mux.HandleFunc("POST /api/projects/{id}/episodes", s.handleCreateEpisode)
	s.mux.HandleFunc("POST /api/projects/{id}/episodes/generate", s.handleGenerateEpisode)
	s.mux.HandleFunc("PUT /api/projects/{id}/episodes/{epId}", s.handleUpdateEpisode)
	s.mux.HandleFunc("DELETE /api/projects/{id}/episodes/{epId}", s.handleDeleteEpisode)
	s.mux.HandleFunc("POST /api/projects/{id}/episodes/{epId}/polish", s.handlePolishEpisode)
	s.mux.HandleFunc("POST /api/projects/{id}/episodes/{epId}/review", s.handleReviewEpisode)

	// Storyboard Shots
	s.mux.HandleFunc("GET /api/projects/{id}/episodes/{epId}/shots", s.handleListShots)
	s.mux.HandleFunc("POST /api/projects/{id}/episodes/{epId}/shots", s.handleCreateShot)
	s.mux.HandleFunc("POST /api/projects/{id}/episodes/{epId}/shots/generate", s.handleGenerateStoryboard)
	s.mux.HandleFunc("PUT /api/projects/{id}/shots/{shotId}", s.handleUpdateShot)
	s.mux.HandleFunc("DELETE /api/projects/{id}/shots/{shotId}", s.handleDeleteShot)
	s.mux.HandleFunc("POST /api/projects/{id}/shots/{shotId}/reroll", s.handleRerollShot)
	s.mux.HandleFunc("POST /api/projects/{id}/shots/{shotId}/split", s.handleSplitShot)
	s.mux.HandleFunc("POST /api/projects/{id}/shots/{shotId}/upload", s.handleUploadShotAsset)

	// Async Media Queue & Events
	s.mux.HandleFunc("GET /api/projects/{id}/jobs", s.handleListJobs)
	s.mux.HandleFunc("POST /api/projects/{id}/jobs", s.handleSubmitJob)
	s.mux.HandleFunc("POST /api/projects/{id}/episodes/{epId}/jobs/batch", s.handleSubmitBatchJobs)
	s.mux.HandleFunc("POST /api/projects/{id}/jobs/{jobId}/retry", s.handleRetryJob)
	s.mux.HandleFunc("POST /api/projects/{id}/jobs/{jobId}/cancel", s.handleCancelJob)
	s.mux.HandleFunc("GET /api/events", s.handleEventsSSE)

	// Static media files & Exports
	s.mux.HandleFunc("GET /media/{projectId}/{fileName}", s.handleServeMedia)
	s.mux.HandleFunc("GET /api/projects/{id}/export", s.handleExport)
}

/* ==================== Health & Settings ==================== */

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"version": config.Version,
	})
}

func (s *Server) handleGetSettings(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.store.GetSettings().Sanitized())
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var in domain.AppSettings
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	saved, err := s.store.SaveSettings(in)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, saved.Sanitized())
}

func (s *Server) handleTestSettings(w http.ResponseWriter, r *http.Request) {
	settings := s.store.GetSettings()
	msg, err := s.llm.TestConnection(r.Context(), settings)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": msg})
}

func (s *Server) handleFetchModels(w http.ResponseWriter, r *http.Request) {
	settings := s.store.GetSettings()
	models, err := s.llm.FetchModels(r.Context(), settings)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	settings.Models = models
	saved, err := s.store.SaveSettings(settings)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"models":   models,
		"settings": saved.Sanitized(),
	})
}

/* ==================== Projects ==================== */

func (s *Server) handleListProjects(w http.ResponseWriter, _ *http.Request) {
	list, err := s.store.ListProjects()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"projects": list})
}

func (s *Server) handleCreateProject(w http.ResponseWriter, r *http.Request) {
	var in domain.Project
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	if strings.TrimSpace(in.Title) == "" {
		writeError(w, http.StatusBadRequest, "项目名称不能为空")
		return
	}
	if strings.TrimSpace(in.AspectRatio) == "" {
		in.AspectRatio = "16:9"
	}
	if strings.TrimSpace(in.VisualStyle) == "" {
		in.VisualStyle = "电影写实质感，高对比光影，35mm 胶片美学"
	}
	saved, err := s.store.SaveProject(in)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, saved)
}

func (s *Server) handleCreateSampleProject(w http.ResponseWriter, _ *http.Request) {
	proj, chapters, err := s.pipe.CreateSampleProject()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"project":  proj,
		"chapters": chapters,
	})
}

func (s *Server) handleGetProject(w http.ResponseWriter, r *http.Request) {
	proj, err := s.store.GetProject(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, proj)
}

func (s *Server) handleUpdateProject(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := s.store.GetProject(id); err != nil {
		writeStoreError(w, err)
		return
	}
	var in domain.Project
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	in.ID = id
	saved, err := s.store.SaveProject(in)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteProject(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteProject(r.PathValue("id")); err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

/* ==================== Chapters ==================== */

func (s *Server) handleListChapters(w http.ResponseWriter, r *http.Request) {
	pid := r.PathValue("id")
	if r.URL.Query().Get("meta_only") == "1" || r.URL.Query().Get("meta_only") == "true" {
		list, err := s.store.ListChaptersMeta(pid)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"chapters": list})
		return
	}
	list, err := s.store.ListChapters(pid)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"chapters": list})
}

func (s *Server) handleGetChapter(w http.ResponseWriter, r *http.Request) {
	ch, err := s.store.GetChapter(r.PathValue("id"), r.PathValue("chapterId"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ch)
}

func (s *Server) handleBatchIndexChapters(w http.ResponseWriter, r *http.Request) {
	var req pipeline.BatchIndexRequest
	_ = decodeJSON(r, &req)
	res, err := s.pipe.BatchIndexChapters(r.Context(), r.PathValue("id"), req)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleListStages(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListStages(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"stages": list})
}

func (s *Server) handleBuildStages(w http.ResponseWriter, r *http.Request) {
	var req struct {
		BlockSize int `json:"block_size"`
	}
	_ = decodeJSON(r, &req)
	list, err := s.pipe.BuildStageBlocks(r.Context(), r.PathValue("id"), req.BlockSize)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"stages": list})
}

func (s *Server) handleListArcs(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListArcs(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"arcs": list})
}

func (s *Server) handlePlanArcs(w http.ResponseWriter, r *http.Request) {
	var req pipeline.PlanArcsRequest
	_ = decodeJSON(r, &req)
	list, err := s.pipe.PlanStoryArcs(r.Context(), r.PathValue("id"), req)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"arcs": list})
}

func (s *Server) handleUpdateArc(w http.ResponseWriter, r *http.Request) {
	pid := r.PathValue("id")
	var in domain.StoryArc
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	in.ID = r.PathValue("arcId")
	in.ProjectID = pid
	chapters, _ := s.store.ListChaptersMeta(pid)
	in.ValidationIssues = pipeline.ValidateArc(in, chapters)
	saved, err := s.store.UpsertArc(pid, in)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	_, _ = s.store.RefreshProjectStats(pid)
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteArc(w http.ResponseWriter, r *http.Request) {
	pid := r.PathValue("id")
	if err := s.store.DeleteArc(pid, r.PathValue("arcId")); err != nil {
		writeStoreError(w, err)
		return
	}
	_, _ = s.store.RefreshProjectStats(pid)
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleGenerateEpisodeFromBeat(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ExtraInstruction string `json:"extra_instruction"`
	}
	_ = decodeJSON(r, &req)
	ep, err := s.pipe.GenerateEpisodeFromBeat(r.Context(), r.PathValue("id"), r.PathValue("arcId"), r.PathValue("beatId"), req.ExtraInstruction)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, ep)
}

func (s *Server) handleGetLedger(w http.ResponseWriter, r *http.Request) {
	ledger, err := s.store.GetLedger(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ledger)
}

func (s *Server) handleUpdateLedger(w http.ResponseWriter, r *http.Request) {
	pid := r.PathValue("id")
	var in domain.StateLedger
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	saved, err := s.store.SaveLedger(pid, in)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleUpdateLedgerFromEpisode(w http.ResponseWriter, r *http.Request) {
	ledger, err := s.pipe.UpdateLedgerFromEpisode(r.Context(), r.PathValue("id"), r.PathValue("epId"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ledger)
}

func (s *Server) handleLintEpisode(w http.ResponseWriter, r *http.Request) {
	pid := r.PathValue("id")
	ep, err := s.store.GetEpisode(pid, r.PathValue("epId"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	issues, estSec := pipeline.LintEpisodeScript(ep)
	ep.LintIssues = issues
	ep.EstimatedDurationSec = estSec
	saved, err := s.store.UpsertEpisode(pid, ep)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleImportChapters(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RawText            string `json:"raw_text"`
		AutoSplit          *bool  `json:"auto_split"`
		MaxCharsPerChapter int    `json:"max_chars_per_chapter"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	autoSplit := true
	if req.AutoSplit != nil {
		autoSplit = *req.AutoSplit
	}
	chapters, err := s.pipe.ImportChapters(r.PathValue("id"), req.RawText, autoSplit, req.MaxCharsPerChapter)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"chapters": chapters})
}

func (s *Server) handleUpdateChapter(w http.ResponseWriter, r *http.Request) {
	var in domain.Chapter
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	in.ID = r.PathValue("chapterId")
	in.ProjectID = r.PathValue("id")
	saved, err := s.store.UpsertChapter(in.ProjectID, in)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	_, _ = s.store.RefreshProjectStats(in.ProjectID)
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteChapter(w http.ResponseWriter, r *http.Request) {
	pid := r.PathValue("id")
	if err := s.store.DeleteChapter(pid, r.PathValue("chapterId")); err != nil {
		writeStoreError(w, err)
		return
	}
	_, _ = s.store.RefreshProjectStats(pid)
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleSummarizeChapter(w http.ResponseWriter, r *http.Request) {
	ch, err := s.pipe.SummarizeChapter(r.Context(), r.PathValue("id"), r.PathValue("chapterId"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ch)
}

/* ==================== Story Bible ==================== */

func (s *Server) handleGetBible(w http.ResponseWriter, r *http.Request) {
	bible, err := s.store.GetBible(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, bible)
}

func (s *Server) handleUpdateBible(w http.ResponseWriter, r *http.Request) {
	pid := r.PathValue("id")
	var in domain.StoryBible
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	saved, err := s.store.SaveBible(pid, in)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	_, _ = s.store.RefreshProjectStats(pid)
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleExtractBible(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ChapterIDs []string `json:"chapter_ids"`
	}
	_ = decodeJSON(r, &req)
	bible, err := s.pipe.ExtractStoryBible(r.Context(), r.PathValue("id"), req.ChapterIDs)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, bible)
}

func (s *Server) handleBibleDiff(w http.ResponseWriter, r *http.Request) {
	diff, err := s.pipe.ComputeAssetDiff(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, diff)
}

func (s *Server) handleUploadBibleAsset(w http.ResponseWriter, r *http.Request) {
	pid := r.PathValue("id")
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "invalid multipart form: "+err.Error())
		return
	}
	targetType := strings.TrimSpace(r.FormValue("target_type")) // character | location
	targetID := strings.TrimSpace(r.FormValue("target_id"))
	lookID := strings.TrimSpace(r.FormValue("look_id"))
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing file field")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 64<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ext := strings.ToLower(filepath.Ext(header.Filename))
	if ext == "" {
		ext = ".png"
	}
	assetID := store.NewID("upl")
	fileName := fmt.Sprintf("bible_%s%s", assetID, ext)
	_, publicURL, err := s.store.SaveMediaFile(pid, fileName, data)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	bible, err := s.store.GetBible(pid)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	switch targetType {
	case "character":
		for i := range bible.Characters {
			if bible.Characters[i].ID == targetID {
				if lookID != "" {
					for li := range bible.Characters[i].Looks {
						if bible.Characters[i].Looks[li].ID == lookID {
							bible.Characters[i].Looks[li].PortraitAssetID = assetID
							bible.Characters[i].Looks[li].PortraitURL = publicURL
							break
						}
					}
				} else {
					bible.Characters[i].PortraitAssetID = assetID
					bible.Characters[i].PortraitURL = publicURL
				}
				break
			}
		}
	case "location":
		for i := range bible.Locations {
			if bible.Locations[i].ID == targetID {
				bible.Locations[i].ReferenceAssetID = assetID
				bible.Locations[i].ReferenceURL = publicURL
				break
			}
		}
	}
	saved, err := s.store.SaveBible(pid, bible)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"url": publicURL, "bible": saved})
}

/* ==================== Episodes ==================== */

func (s *Server) handleListEpisodes(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListEpisodes(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"episodes": list})
}

func (s *Server) handleCreateEpisode(w http.ResponseWriter, r *http.Request) {
	pid := r.PathValue("id")
	var in domain.Episode
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	in.ProjectID = pid
	if in.Status == "" {
		in.Status = "draft"
	}
	saved, err := s.store.UpsertEpisode(pid, in)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	_, _ = s.store.RefreshProjectStats(pid)
	writeJSON(w, http.StatusCreated, saved)
}

func (s *Server) handleGenerateEpisode(w http.ResponseWriter, r *http.Request) {
	var req pipeline.GenerateEpisodeRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	ep, err := s.pipe.GenerateEpisode(r.Context(), r.PathValue("id"), req)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, ep)
}

func (s *Server) handleUpdateEpisode(w http.ResponseWriter, r *http.Request) {
	pid := r.PathValue("id")
	var in domain.Episode
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	in.ID = r.PathValue("epId")
	in.ProjectID = pid
	saved, err := s.store.UpsertEpisode(pid, in)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	_, _ = s.store.RefreshProjectStats(pid)
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteEpisode(w http.ResponseWriter, r *http.Request) {
	pid := r.PathValue("id")
	if err := s.store.DeleteEpisode(pid, r.PathValue("epId")); err != nil {
		writeStoreError(w, err)
		return
	}
	_, _ = s.store.RefreshProjectStats(pid)
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handlePolishEpisode(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Instruction string `json:"instruction"`
	}
	_ = decodeJSON(r, &req)
	ep, err := s.pipe.PolishEpisode(r.Context(), r.PathValue("id"), r.PathValue("epId"), req.Instruction)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ep)
}

func (s *Server) handleReviewEpisode(w http.ResponseWriter, r *http.Request) {
	ep, err := s.pipe.ReviewEpisode(r.Context(), r.PathValue("id"), r.PathValue("epId"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ep)
}

/* ==================== Storyboard Shots ==================== */

func (s *Server) handleListShots(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListShots(r.PathValue("id"), r.PathValue("epId"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	list = pipeline.AnnotateShotTimings(list)
	writeJSON(w, http.StatusOK, map[string]any{"shots": list})
}

func (s *Server) handleCreateShot(w http.ResponseWriter, r *http.Request) {
	pid := r.PathValue("id")
	epID := r.PathValue("epId")
	var in domain.Shot
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	in.ProjectID = pid
	in.EpisodeID = epID
	if in.Status == "" {
		in.Status = "draft"
	}
	if in.DurationSec <= 0 {
		in.DurationSec = 4
	}
	saved, err := s.store.UpsertShot(pid, in)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	_, _ = s.store.RefreshProjectStats(pid)
	writeJSON(w, http.StatusCreated, saved)
}

func (s *Server) handleGenerateStoryboard(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ShotCountHint    int    `json:"shot_count_hint"`
		ByScene          bool   `json:"by_scene"`
		ShotsPerScene    int    `json:"shots_per_scene"`
		ExtraInstruction string `json:"extra_instruction"`
	}
	_ = decodeJSON(r, &req)
	var (
		shots []domain.Shot
		err   error
	)
	if req.ByScene {
		shots, err = s.pipe.GenerateStoryboardByScenes(r.Context(), r.PathValue("id"), r.PathValue("epId"), req.ShotsPerScene, req.ExtraInstruction)
	} else {
		shots, err = s.pipe.GenerateStoryboard(r.Context(), r.PathValue("id"), r.PathValue("epId"), req.ShotCountHint, req.ExtraInstruction)
	}
	if err != nil {
		writeStoreError(w, err)
		return
	}
	shots = pipeline.AnnotateShotTimings(shots)
	writeJSON(w, http.StatusOK, map[string]any{"shots": shots})
}

func (s *Server) handleSplitShot(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Parts       int    `json:"parts"`
		Instruction string `json:"instruction"`
	}
	_ = decodeJSON(r, &req)
	shots, err := s.pipe.SplitShot(r.Context(), r.PathValue("id"), r.PathValue("shotId"), req.Parts, req.Instruction)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"shots": shots})
}

func (s *Server) handleUploadShotAsset(w http.ResponseWriter, r *http.Request) {
	pid := r.PathValue("id")
	shotID := r.PathValue("shotId")
	if err := r.ParseMultipartForm(128 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "invalid multipart form: "+err.Error())
		return
	}
	slot := strings.TrimSpace(r.FormValue("slot")) // image | end_frame | video | audio
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing file field")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 128<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ext := strings.ToLower(filepath.Ext(header.Filename))
	if ext == "" {
		ext = ".png"
	}
	if slot == "" {
		switch ext {
		case ".mp4", ".webm", ".mov":
			slot = "video"
		case ".mp3", ".wav", ".ogg", ".m4a":
			slot = "audio"
		default:
			slot = "image"
		}
	}

	assetID := store.NewID("upl")
	fileName := fmt.Sprintf("shot_%s_%s%s", slot, assetID, ext)
	_, publicURL, err := s.store.SaveMediaFile(pid, fileName, data)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	shot, err := s.store.GetShot(pid, shotID)
	if err != nil {
		writeStoreError(w, err)
		return
	}

	kind := domain.MediaKindImage
	if slot == "video" {
		kind = domain.MediaKindVideo
	} else if slot == "audio" {
		kind = domain.MediaKindTTS
	}
	ct := mime.TypeByExtension(ext)
	if ct == "" {
		ct = "application/octet-stream"
	}
	asset := domain.MediaAsset{
		ID:        assetID,
		ProjectID: pid,
		Kind:      kind,
		Adapter:   "local_upload",
		MimeType:  ct,
		FileName:  fileName,
		URL:       publicURL,
		Size:      int64(len(data)),
		CreatedAt: time.Now().UTC(),
	}
	shot.AssetHistory = append([]domain.MediaAsset{asset}, shot.AssetHistory...)
	switch slot {
	case "end_frame":
		shot.EndFrameAssetID = assetID
		shot.EndFrameURL = publicURL
	case "video":
		shot.VideoAssetID = assetID
		shot.VideoURL = publicURL
	case "audio":
		shot.AudioAssetID = assetID
		shot.AudioURL = publicURL
	default:
		shot.SelectedAssetID = assetID
		shot.SelectedImageURL = publicURL
	}
	shot.Status = "ready"
	shot.UpdatedAt = time.Now().UTC()
	saved, err := s.store.UpsertShot(pid, shot)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	saved.EstimatedSpeechSec, saved.TimingWarnings = pipeline.AnalyzeShotTiming(saved)
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleUpdateShot(w http.ResponseWriter, r *http.Request) {
	pid := r.PathValue("id")
	var in domain.Shot
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	in.ID = r.PathValue("shotId")
	in.ProjectID = pid
	saved, err := s.store.UpsertShot(pid, in)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteShot(w http.ResponseWriter, r *http.Request) {
	pid := r.PathValue("id")
	if err := s.store.DeleteShot(pid, r.PathValue("shotId")); err != nil {
		writeStoreError(w, err)
		return
	}
	_, _ = s.store.RefreshProjectStats(pid)
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleRerollShot(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Instruction string `json:"instruction"`
	}
	_ = decodeJSON(r, &req)
	shot, err := s.pipe.RerollShot(r.Context(), r.PathValue("id"), r.PathValue("shotId"), req.Instruction)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, shot)
}

/* ==================== Async Media Jobs & SSE ==================== */

func (s *Server) handleListJobs(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListJobs(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"jobs": list})
}

func (s *Server) handleSubmitJob(w http.ResponseWriter, r *http.Request) {
	var req media.SubmitJobRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	req.ProjectID = r.PathValue("id")
	job, err := s.queue.Submit(req)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, job)
}

func (s *Server) handleSubmitBatchJobs(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Kind    domain.MediaKind `json:"kind"`
		Adapter string           `json:"adapter"`
	}
	_ = decodeJSON(r, &req)
	jobs, err := s.queue.SubmitEpisodeBatch(r.PathValue("id"), r.PathValue("epId"), req.Kind, req.Adapter)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"jobs": jobs, "count": len(jobs)})
}

func (s *Server) handleRetryJob(w http.ResponseWriter, r *http.Request) {
	job, err := s.queue.Retry(r.PathValue("id"), r.PathValue("jobId"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (s *Server) handleCancelJob(w http.ResponseWriter, r *http.Request) {
	job, err := s.queue.Cancel(r.PathValue("id"), r.PathValue("jobId"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (s *Server) handleEventsSSE(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	projectFilter := strings.TrimSpace(r.URL.Query().Get("project_id"))
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch, unsub := s.bus.Subscribe()
	defer unsub()

	fmt.Fprint(w, ": connected\n\n")
	flusher.Flush()

	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		case ev, open := <-ch:
			if !open {
				return
			}
			if projectFilter != "" && ev.ProjectID != "" && ev.ProjectID != projectFilter {
				continue
			}
			b, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, string(b))
			flusher.Flush()
		}
	}
}

/* ==================== Media Static Files & Export ==================== */

func (s *Server) handleServeMedia(w http.ResponseWriter, r *http.Request) {
	fullPath, err := s.store.ResolveMediaPath(r.PathValue("projectId"), r.PathValue("fileName"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if ct := mime.TypeByExtension(strings.ToLower(filepath.Ext(fullPath))); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("Cache-Control", "public, max-age=3600")
	http.ServeFile(w, r, fullPath)
}

func (s *Server) handleExport(w http.ResponseWriter, r *http.Request) {
	pid := r.PathValue("id")
	proj, err := s.store.GetProject(pid)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	bible, _ := s.store.GetBible(pid)
	episodes, _ := s.store.ListEpisodes(pid)
	episodeFilter := strings.TrimSpace(r.URL.Query().Get("episode_id"))
	if episodeFilter != "" {
		filtered := make([]domain.Episode, 0, 1)
		for _, ep := range episodes {
			if ep.ID == episodeFilter {
				filtered = append(filtered, ep)
			}
		}
		episodes = filtered
	}
	shots, _ := s.store.ListShots(pid, episodeFilter)

	format := strings.TrimSpace(r.URL.Query().Get("format"))
	if format == "" {
		format = "script_md"
	}

	var res exporter.ExportResult
	switch format {
	case "script_md":
		res = exporter.ExportScriptMarkdown(proj, bible, episodes)
	case "storyboard_json":
		res = exporter.ExportStoryboardJSON(proj, episodes, shots)
	case "storyboard_csv":
		res = exporter.ExportStoryboardCSV(proj, episodes, shots)
	case "prompts_txt":
		res = exporter.ExportPromptsText(proj, bible, shots)
	case "timeline_json":
		res = exporter.ExportTimelineJSON(proj, episodes, shots)
	default:
		writeError(w, http.StatusBadRequest, "unsupported export format: "+format)
		return
	}

	w.Header().Set("Content-Type", res.ContentType)
	encoded := url.PathEscape(res.FileName)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="export%s"; filename*=UTF-8''%s`, filepath.Ext(res.FileName), encoded))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(res.Data)
}

/* ==================== Helpers ==================== */

func decodeJSON(r *http.Request, dst any) error {
	if r.Body == nil {
		return nil
	}
	defer r.Body.Close()
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		if err.Error() == "EOF" {
			return nil
		}
		return err
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg})
}

func writeStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, store.ErrInvalidID), errors.Is(err, store.ErrInvalidPath):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}
