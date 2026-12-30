package media

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"novelfilm/internal/domain"
	"novelfilm/internal/llm"
	"novelfilm/internal/store"
)

// SubmitJobRequest defines input parameters to enqueue a media rendering task.
type SubmitJobRequest struct {
	ProjectID      string           `json:"project_id"`
	TargetType     string           `json:"target_type"` // character | location | shot
	TargetID       string           `json:"target_id"`
	Kind           domain.MediaKind `json:"kind"` // image | video | tts
	Adapter        string           `json:"adapter"`
	Prompt         string           `json:"prompt"`
	NegativePrompt string           `json:"negative_prompt"`
	Params         map[string]any   `json:"params,omitempty"`
}

type queuedItem struct {
	projectID string
	jobID     string
}

// Queue executes asynchronous image, video, and TTS jobs using a configurable worker pool.
type Queue struct {
	store   *store.FileStore
	llm     *llm.Client
	bus     *EventBus
	workers int

	ch     chan queuedItem
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu          sync.Mutex
	bindMu      sync.Mutex
	activeCxl   map[string]context.CancelFunc
	started     bool
	stoppedOnce sync.Once
}

// NewQueue builds a media Queue with the given concurrency.
func NewQueue(st *store.FileStore, llmClient *llm.Client, workers int, bus *EventBus) *Queue {
	if workers <= 0 {
		workers = 3
	}
	return &Queue{
		store:     st,
		llm:       llmClient,
		bus:       bus,
		workers:   workers,
		ch:        make(chan queuedItem, 256),
		activeCxl: make(map[string]context.CancelFunc),
	}
}

// Start launches background worker goroutines.
func (q *Queue) Start(ctx context.Context) {
	q.mu.Lock()
	if q.started {
		q.mu.Unlock()
		return
	}
	q.started = true
	q.ctx, q.cancel = context.WithCancel(ctx)
	q.mu.Unlock()

	for i := 0; i < q.workers; i++ {
		q.wg.Add(1)
		go q.workerLoop()
	}
}

// Stop cancels all active jobs and waits for workers to exit.
func (q *Queue) Stop() {
	q.stoppedOnce.Do(func() {
		q.mu.Lock()
		if q.cancel != nil {
			q.cancel()
		}
		for _, cxl := range q.activeCxl {
			cxl()
		}
		q.mu.Unlock()
		q.wg.Wait()
	})
}

// Submit validates, enriches, persists, and enqueues an asynchronous media job.
func (q *Queue) Submit(req SubmitJobRequest) (domain.MediaJob, error) {
	proj, err := q.store.GetProject(req.ProjectID)
	if err != nil {
		return domain.MediaJob{}, err
	}
	if req.Kind == "" {
		req.Kind = domain.MediaKindImage
	}

	settings := q.store.GetSettings()
	adapter := strings.TrimSpace(req.Adapter)
	if adapter == "" {
		switch req.Kind {
		case domain.MediaKindImage:
			adapter = firstNonEmptyStr(settings.Media.ImageAdapter, "openai_compat")
		case domain.MediaKindVideo:
			adapter = firstNonEmptyStr(settings.Media.VideoAdapter, "mock")
		case domain.MediaKindTTS:
			adapter = firstNonEmptyStr(settings.Media.TTSAdapter, "mock")
		}
	}

	prompt, negPrompt, label, params, err := q.resolveTarget(proj, req)
	if err != nil {
		return domain.MediaJob{}, err
	}
	if req.Params != nil {
		for k, v := range req.Params {
			params[k] = v
		}
	}
	if proj.AspectRatio != "" {
		if _, ok := params["aspect_ratio"]; !ok {
			params["aspect_ratio"] = proj.AspectRatio
		}
	}

	model := ""
	if req.Kind == domain.MediaKindImage {
		model = settings.Routing.ImageModel
	}

	now := time.Now().UTC()
	job := domain.MediaJob{
		ID:             store.NewID("job"),
		ProjectID:      req.ProjectID,
		TargetType:     req.TargetType,
		TargetID:       req.TargetID,
		TargetLabel:    label,
		Kind:           req.Kind,
		Adapter:        adapter,
		Model:          model,
		Prompt:         prompt,
		NegativePrompt: negPrompt,
		Params:         params,
		Status:         domain.JobQueued,
		Progress:       0,
		Message:        "任务已入队，等待执行",
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	saved, err := q.store.UpsertJob(req.ProjectID, job)
	if err != nil {
		return domain.MediaJob{}, err
	}

	// Mark shot as rendering when an image/video job is queued.
	if req.TargetType == "shot" {
		if shot, sErr := q.store.GetShot(req.ProjectID, req.TargetID); sErr == nil {
			shot.Status = "rendering"
			shot.UpdatedAt = now
			_, _ = q.store.UpsertShot(req.ProjectID, shot)
		}
	}

	q.publish("job.updated", req.ProjectID, fmt.Sprintf("任务已提交：%s (%s)", saved.TargetLabel, saved.Kind), map[string]any{
		"job": saved,
	})
	q.enqueue(saved.ProjectID, saved.ID)
	return saved, nil
}

// SubmitEpisodeBatch enqueues media jobs for all shots in an episode that do not yet have that media kind.
func (q *Queue) SubmitEpisodeBatch(projectID, epID string, kind domain.MediaKind, adapter string) ([]domain.MediaJob, error) {
	shots, err := q.store.ListShots(projectID, epID)
	if err != nil {
		return nil, err
	}
	if kind == "" {
		kind = domain.MediaKindImage
	}

	jobs := make([]domain.MediaJob, 0)
	for _, shot := range shots {
		switch kind {
		case domain.MediaKindImage:
			if shot.SelectedImageURL != "" {
				continue
			}
		case domain.MediaKindVideo:
			if shot.VideoURL != "" {
				continue
			}
		case domain.MediaKindTTS:
			if shot.AudioURL != "" || (strings.TrimSpace(shot.Dialogue) == "" && strings.TrimSpace(shot.Voiceover) == "") {
				continue
			}
		}
		j, err := q.Submit(SubmitJobRequest{
			ProjectID:  projectID,
			TargetType: "shot",
			TargetID:   shot.ID,
			Kind:       kind,
			Adapter:    adapter,
		})
		if err != nil {
			return jobs, err
		}
		jobs = append(jobs, j)
	}
	return jobs, nil
}

// Retry resets a failed or canceled job and re-enqueues it.
func (q *Queue) Retry(projectID, jobID string) (domain.MediaJob, error) {
	job, err := q.store.GetJob(projectID, jobID)
	if err != nil {
		return domain.MediaJob{}, err
	}
	job.Status = domain.JobQueued
	job.Progress = 0
	job.Error = ""
	job.Message = "已重新入队重试"
	job.FinishedAt = nil
	job.UpdatedAt = time.Now().UTC()
	saved, err := q.store.UpsertJob(projectID, job)
	if err != nil {
		return domain.MediaJob{}, err
	}
	q.publish("job.updated", projectID, fmt.Sprintf("任务重试：%s", saved.TargetLabel), map[string]any{"job": saved})
	q.enqueue(projectID, saved.ID)
	return saved, nil
}

// Cancel marks a queued or running job as canceled and cancels its running context.
func (q *Queue) Cancel(projectID, jobID string) (domain.MediaJob, error) {
	job, err := q.store.GetJob(projectID, jobID)
	if err != nil {
		return domain.MediaJob{}, err
	}

	q.mu.Lock()
	if cxl, ok := q.activeCxl[jobID]; ok {
		cxl()
	}
	q.mu.Unlock()

	if job.Status == domain.JobSucceeded {
		return job, nil
	}
	now := time.Now().UTC()
	job.Status = domain.JobCanceled
	job.Message = "用户已取消"
	job.FinishedAt = &now
	job.UpdatedAt = now
	saved, err := q.store.UpsertJob(projectID, job)
	if err != nil {
		return domain.MediaJob{}, err
	}
	q.publish("job.updated", projectID, fmt.Sprintf("任务已取消：%s", saved.TargetLabel), map[string]any{"job": saved})
	return saved, nil
}

func (q *Queue) enqueue(projectID, jobID string) {
	select {
	case q.ch <- queuedItem{projectID: projectID, jobID: jobID}:
	default:
		go func() { q.ch <- queuedItem{projectID: projectID, jobID: jobID} }()
	}
}

func (q *Queue) workerLoop() {
	defer q.wg.Done()
	for {
		select {
		case <-q.ctx.Done():
			return
		case item := <-q.ch:
			q.processItem(item)
		}
	}
}

func (q *Queue) processItem(item queuedItem) {
	job, err := q.store.GetJob(item.projectID, item.jobID)
	if err != nil || job.Status == domain.JobCanceled {
		return
	}

	jobCtx, cancel := context.WithTimeout(q.ctx, 180*time.Second)
	q.mu.Lock()
	q.activeCxl[job.ID] = cancel
	q.mu.Unlock()
	defer func() {
		cancel()
		q.mu.Lock()
		delete(q.activeCxl, job.ID)
		q.mu.Unlock()
	}()

	now := time.Now().UTC()
	job.Status = domain.JobRunning
	job.Attempts++
	job.Progress = 10
	job.Message = fmt.Sprintf("开始渲染（适配器：%s）", job.Adapter)
	job.StartedAt = &now
	job.UpdatedAt = now
	job, _ = q.store.UpsertJob(item.projectID, job)
	q.publish("job.updated", item.projectID, job.Message, map[string]any{"job": job})

	onProgress := func(pct int, msg string) {
		job.Progress = pct
		job.Message = msg
		job.UpdatedAt = time.Now().UTC()
		job, _ = q.store.UpsertJob(item.projectID, job)
		q.publish("job.updated", item.projectID, msg, map[string]any{"job": job})
	}

	settings := q.store.GetSettings()
	gen, err := executeMediaAdapter(jobCtx, q.llm, settings, job, onProgress)
	if err != nil {
		// Re-check whether user canceled it.
		if latest, lErr := q.store.GetJob(item.projectID, job.ID); lErr == nil && latest.Status == domain.JobCanceled {
			return
		}
		done := time.Now().UTC()
		job.Status = domain.JobFailed
		job.Error = err.Error()
		job.Message = "渲染失败：" + err.Error()
		job.FinishedAt = &done
		job.UpdatedAt = done
		job, _ = q.store.UpsertJob(item.projectID, job)
		if job.TargetType == "shot" {
			if shot, sErr := q.store.GetShot(item.projectID, job.TargetID); sErr == nil {
				shot.Status = "failed"
				_, _ = q.store.UpsertShot(item.projectID, shot)
			}
		}
		q.publish("job.updated", item.projectID, job.Message, map[string]any{"job": job})
		return
	}

	assetID := store.NewID("asset")
	fileName := fmt.Sprintf("%s_%s%s", job.Kind, assetID, gen.Ext)
	_, publicURL, err := q.store.SaveMediaFile(item.projectID, fileName, gen.Data)
	if err != nil {
		done := time.Now().UTC()
		job.Status = domain.JobFailed
		job.Error = err.Error()
		job.Message = "保存媒体文件失败：" + err.Error()
		job.FinishedAt = &done
		job.UpdatedAt = done
		job, _ = q.store.UpsertJob(item.projectID, job)
		q.publish("job.updated", item.projectID, job.Message, map[string]any{"job": job})
		return
	}

	done := time.Now().UTC()
	asset := domain.MediaAsset{
		ID:        assetID,
		ProjectID: item.projectID,
		Kind:      job.Kind,
		Adapter:   job.Adapter,
		Model:     gen.Model,
		Prompt:    job.Prompt,
		MimeType:  gen.MimeType,
		FileName:  fileName,
		URL:       publicURL,
		Size:      int64(len(gen.Data)),
		CreatedAt: done,
	}

	q.bindAssetToTarget(job, asset)

	job.Status = domain.JobSucceeded
	job.Progress = 100
	job.Message = "渲染完成"
	job.ResultAssetID = asset.ID
	job.ResultURL = asset.URL
	job.Error = ""
	job.FinishedAt = &done
	job.UpdatedAt = done
	job, _ = q.store.UpsertJob(item.projectID, job)
	q.publish("job.updated", item.projectID, fmt.Sprintf("渲染完成：%s", job.TargetLabel), map[string]any{
		"job":   job,
		"asset": asset,
	})
}

func (q *Queue) bindAssetToTarget(job domain.MediaJob, asset domain.MediaAsset) {
	q.bindMu.Lock()
	defer q.bindMu.Unlock()
	switch job.TargetType {
	case "character":
		bible, err := q.store.GetBible(job.ProjectID)
		if err != nil {
			return
		}
		for i := range bible.Characters {
			if bible.Characters[i].ID == job.TargetID {
				if lookID, ok := job.Params["look_id"].(string); ok && lookID != "" {
					for li := range bible.Characters[i].Looks {
						if bible.Characters[i].Looks[li].ID == lookID {
							bible.Characters[i].Looks[li].PortraitAssetID = asset.ID
							bible.Characters[i].Looks[li].PortraitURL = asset.URL
							break
						}
					}
				} else {
					bible.Characters[i].PortraitAssetID = asset.ID
					bible.Characters[i].PortraitURL = asset.URL
				}
				break
			}
		}
		_, _ = q.store.SaveBible(job.ProjectID, bible)
		q.publish("bible.updated", job.ProjectID, fmt.Sprintf("角色定妆照已更新：%s", job.TargetLabel), map[string]any{
			"character_id": job.TargetID,
			"url":          asset.URL,
		})

	case "location":
		bible, err := q.store.GetBible(job.ProjectID)
		if err != nil {
			return
		}
		for i := range bible.Locations {
			if bible.Locations[i].ID == job.TargetID {
				bible.Locations[i].ReferenceAssetID = asset.ID
				bible.Locations[i].ReferenceURL = asset.URL
				break
			}
		}
		_, _ = q.store.SaveBible(job.ProjectID, bible)
		q.publish("bible.updated", job.ProjectID, fmt.Sprintf("场景概念图已更新：%s", job.TargetLabel), map[string]any{
			"location_id": job.TargetID,
			"url":         asset.URL,
		})

	case "shot":
		shot, err := q.store.GetShot(job.ProjectID, job.TargetID)
		if err != nil {
			return
		}
		shot.AssetHistory = append([]domain.MediaAsset{asset}, shot.AssetHistory...)
		switch asset.Kind {
		case domain.MediaKindImage:
			if frame, _ := job.Params["frame"].(string); frame == "end" {
				shot.EndFrameAssetID = asset.ID
				shot.EndFrameURL = asset.URL
			} else {
				shot.SelectedAssetID = asset.ID
				shot.SelectedImageURL = asset.URL
			}
		case domain.MediaKindVideo:
			shot.VideoAssetID = asset.ID
			shot.VideoURL = asset.URL
		case domain.MediaKindTTS:
			shot.AudioAssetID = asset.ID
			shot.AudioURL = asset.URL
		}
		shot.Status = "ready"
		shot.UpdatedAt = time.Now().UTC()
		_, _ = q.store.UpsertShot(job.ProjectID, shot)
		q.publish("storyboard.updated", job.ProjectID, fmt.Sprintf("分镜 %s 素材已就绪", shot.ShotCode), map[string]any{
			"episode_id": shot.EpisodeID,
			"shot_id":    shot.ID,
			"kind":       asset.Kind,
			"url":        asset.URL,
		})
	}
}

func (q *Queue) resolveTarget(proj domain.Project, req SubmitJobRequest) (prompt, negPrompt, label string, params map[string]any, err error) {
	params = make(map[string]any)
	prompt = strings.TrimSpace(req.Prompt)
	negPrompt = strings.TrimSpace(req.NegativePrompt)

	switch req.TargetType {
	case "character":
		bible, bErr := q.store.GetBible(req.ProjectID)
		if bErr != nil {
			return "", "", "", nil, bErr
		}
		for _, c := range bible.Characters {
			if c.ID == req.TargetID {
				label = "角色 · " + c.Name
				if prompt == "" {
					prompt = firstNonEmptyStr(c.VisualPrompt, fmt.Sprintf("Cinematic character portrait of %s, %s, %s, %s", c.Name, c.Appearance, c.Costume, proj.VisualStyle))
				}
				return prompt, negPrompt, label, params, nil
			}
		}
		return "", "", "", nil, fmt.Errorf("未找到角色 %s", req.TargetID)

	case "location":
		bible, bErr := q.store.GetBible(req.ProjectID)
		if bErr != nil {
			return "", "", "", nil, bErr
		}
		for _, l := range bible.Locations {
			if l.ID == req.TargetID {
				label = "场景 · " + l.Name
				if prompt == "" {
					prompt = firstNonEmptyStr(l.VisualPrompt, fmt.Sprintf("Cinematic environment concept art of %s, %s, %s, %s", l.Name, l.Atmosphere, l.Lighting, proj.VisualStyle))
				}
				return prompt, negPrompt, label, params, nil
			}
		}
		return "", "", "", nil, fmt.Errorf("未找到场景 %s", req.TargetID)

	case "shot":
		shot, sErr := q.store.GetShot(req.ProjectID, req.TargetID)
		if sErr != nil {
			return "", "", "", nil, sErr
		}
		label = fmt.Sprintf("分镜 %s", shot.ShotCode)
		params["shot_size"] = shot.ShotSize
		params["camera_movement"] = shot.CameraMovement
		params["duration_sec"] = shot.DurationSec
		if prompt == "" {
			switch req.Kind {
			case domain.MediaKindVideo:
				prompt = firstNonEmptyStr(shot.VideoPrompt, shot.ImagePrompt, shot.VisualDesc)
			case domain.MediaKindTTS:
				prompt = firstNonEmptyStr(shot.Dialogue, shot.Voiceover, shot.VisualDesc)
			default:
				if frame, _ := req.Params["frame"].(string); frame == "end" {
					prompt = firstNonEmptyStr(shot.EndFramePrompt, shot.ImagePrompt, shot.VisualDesc)
					label = fmt.Sprintf("分镜 %s (尾帧)", shot.ShotCode)
				} else {
					prompt = firstNonEmptyStr(shot.ImagePrompt, shot.VisualDesc)
				}
			}
		}
		if negPrompt == "" {
			negPrompt = shot.NegativePrompt
		}
		return prompt, negPrompt, label, params, nil

	default:
		if prompt == "" {
			return "", "", "", nil, fmt.Errorf("target_type 必须为 character / location / shot，或提供 prompt")
		}
		return prompt, negPrompt, req.TargetID, params, nil
	}
}

func (q *Queue) publish(evType, projectID, message string, data map[string]any) {
	if q.bus == nil {
		return
	}
	q.bus.Publish(domain.StudioEvent{
		Type:      evType,
		ProjectID: projectID,
		Message:   message,
		Data:      data,
		Timestamp: time.Now().UTC(),
	})
}
