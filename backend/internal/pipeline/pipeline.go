package pipeline

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"novelfilm/internal/domain"
	"novelfilm/internal/llm"
	"novelfilm/internal/store"
)

// EventPublisher emits real-time progress and entity update events.
type EventPublisher func(ev domain.StudioEvent)

// GenerateEpisodeRequest describes parameters for generating an adapted episode script.
type GenerateEpisodeRequest struct {
	ChapterIDs        []string `json:"chapter_ids"`
	EpisodeNumber     int      `json:"episode_number"`
	Title             string   `json:"title"`
	TargetDurationSec int      `json:"target_duration_sec"`
	ExtraInstruction  string   `json:"extra_instruction"`
}

// Service coordinates all novel-to-film AI adaptation stages.
type Service struct {
	store   *store.FileStore
	llm     *llm.Client
	publish EventPublisher
}

// NewService creates a pipeline Service.
func NewService(st *store.FileStore, llmClient *llm.Client, publish EventPublisher) *Service {
	return &Service{
		store:   st,
		llm:     llmClient,
		publish: publish,
	}
}

func (s *Service) emit(eventType, projectID, message string, data map[string]any) {
	if s.publish == nil {
		return
	}
	s.publish(domain.StudioEvent{
		Type:      eventType,
		ProjectID: projectID,
		Message:   message,
		Data:      data,
		Timestamp: time.Now().UTC(),
	})
}

var chapterHeadingRe = regexp.MustCompile(`^(?:#{1,3}\s+.*|第[零一二三四五六七八九十百千万两0-9]+[章回节卷集幕](?:[\s：:·、\-—].*)?|(?i:chapter|episode|part)\s+[0-9ivxlcdm]+(?:[\s：:.\-—].*)?)$`)

// SplitChapters splits raw novel text into structured chapters using heading detection
// and falls back to paragraph-aware chunking by maxChars.
func SplitChapters(rawText string, autoSplit bool, maxChars int) []domain.Chapter {
	text := strings.ReplaceAll(rawText, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = strings.TrimSpace(text)
	if text == "" {
		return []domain.Chapter{}
	}
	if maxChars <= 0 {
		maxChars = 3500
	}

	now := time.Now().UTC()
	var chapters []domain.Chapter

	if autoSplit {
		lines := strings.Split(text, "\n")
		var curTitle string
		var curBuf []string
		foundHeading := false

		flush := func() {
			content := strings.TrimSpace(strings.Join(curBuf, "\n"))
			if content == "" && curTitle == "" {
				return
			}
			title := strings.TrimSpace(strings.TrimLeft(curTitle, "# "))
			if title == "" {
				title = fmt.Sprintf("第%d章", len(chapters)+1)
			}
			chapters = append(chapters, domain.Chapter{
				Index:     len(chapters) + 1,
				Title:     title,
				Content:   content,
				WordCount: countWords(content),
				CreatedAt: now,
				UpdatedAt: now,
			})
		}

		for _, line := range lines {
			trimmed := strings.TrimSpace(line)
			if trimmed != "" && utf8.RuneCountInString(trimmed) <= 64 && chapterHeadingRe.MatchString(trimmed) {
				if foundHeading || len(curBuf) > 0 {
					flush()
				}
				foundHeading = true
				curTitle = trimmed
				curBuf = nil
				continue
			}
			curBuf = append(curBuf, line)
		}
		if foundHeading {
			flush()
			// Sub-split any overly long chapter if it is more than 2x maxChars.
			if len(chapters) > 0 {
				return splitOversizedChapters(chapters, maxChars, now)
			}
		}
	}

	// Fallback: chunk by paragraph boundaries up to maxChars runes.
	chunks := chunkParagraphs(text, maxChars)
	out := make([]domain.Chapter, 0, len(chunks))
	for i, chunk := range chunks {
		out = append(out, domain.Chapter{
			Index:     i + 1,
			Title:     fmt.Sprintf("第%d章", i+1),
			Content:   chunk,
			WordCount: countWords(chunk),
			CreatedAt: now,
			UpdatedAt: now,
		})
	}
	return out
}

func splitOversizedChapters(chapters []domain.Chapter, maxChars int, now time.Time) []domain.Chapter {
	limit := maxChars * 2
	var out []domain.Chapter
	for _, ch := range chapters {
		if utf8.RuneCountInString(ch.Content) <= limit {
			ch.Index = len(out) + 1
			out = append(out, ch)
			continue
		}
		parts := chunkParagraphs(ch.Content, maxChars)
		for idx, p := range parts {
			title := ch.Title
			if len(parts) > 1 {
				title = fmt.Sprintf("%s（%d）", ch.Title, idx+1)
			}
			out = append(out, domain.Chapter{
				Index:     len(out) + 1,
				Title:     title,
				Content:   p,
				WordCount: countWords(p),
				CreatedAt: now,
				UpdatedAt: now,
			})
		}
	}
	return out
}

func chunkParagraphs(text string, maxChars int) []string {
	paras := strings.Split(text, "\n")
	var chunks []string
	var cur strings.Builder
	curRunes := 0

	flush := func() {
		s := strings.TrimSpace(cur.String())
		if s != "" {
			chunks = append(chunks, s)
		}
		cur.Reset()
		curRunes = 0
	}

	for _, p := range paras {
		pRunes := utf8.RuneCountInString(p)
		if curRunes > 0 && curRunes+pRunes+1 > maxChars {
			flush()
		}
		if pRunes > maxChars {
			runes := []rune(p)
			for start := 0; start < len(runes); start += maxChars {
				end := start + maxChars
				if end > len(runes) {
					end = len(runes)
				}
				if curRunes > 0 {
					flush()
				}
				chunks = append(chunks, strings.TrimSpace(string(runes[start:end])))
			}
			continue
		}
		if cur.Len() > 0 {
			cur.WriteByte('\n')
			curRunes++
		}
		cur.WriteString(p)
		curRunes += pRunes
	}
	flush()
	if len(chunks) == 0 {
		return []string{strings.TrimSpace(text)}
	}
	return chunks
}

func countWords(s string) int {
	n := 0
	for _, r := range s {
		if r != ' ' && r != '\n' && r != '\t' && r != '\r' {
			n++
		}
	}
	return n
}

// ImportChapters splits raw text and persists chapters for projectID.
func (s *Service) ImportChapters(projectID, rawText string, autoSplit bool, maxChars int) ([]domain.Chapter, error) {
	if _, err := s.store.GetProject(projectID); err != nil {
		return nil, err
	}
	chapters := SplitChapters(rawText, autoSplit, maxChars)
	if len(chapters) == 0 {
		return nil, fmt.Errorf("小说正文不能为空")
	}
	for i := range chapters {
		chapters[i].ID = store.NewID("ch")
		chapters[i].ProjectID = projectID
	}
	saved, err := s.store.SaveChapters(projectID, chapters)
	if err != nil {
		return nil, err
	}
	_, _ = s.store.RefreshProjectStats(projectID)
	s.emit("pipeline.progress", projectID, fmt.Sprintf("已导入并切分 %d 个章节", len(saved)), map[string]any{
		"stage":         "import_chapters",
		"chapter_count": len(saved),
	})
	return saved, nil
}

// SummarizeChapter uses FastModel to generate summary, key events, and mentioned characters.
func (s *Service) SummarizeChapter(ctx context.Context, projectID, chapterID string) (domain.Chapter, error) {
	ch, err := s.store.GetChapter(projectID, chapterID)
	if err != nil {
		return domain.Chapter{}, err
	}
	settings := s.store.GetSettings()
	model := firstNonEmpty(settings.Routing.FastModel, settings.Routing.BibleModel, "deepseek-v4.1-flash")

	s.emit("pipeline.progress", projectID, fmt.Sprintf("正在使用 %s 生成章节摘要：%s", model, ch.Title), map[string]any{
		"stage":      "summarize_chapter",
		"chapter_id": chapterID,
	})

	var out struct {
		Summary             string   `json:"summary"`
		KeyEvents           []string `json:"key_events"`
		CharactersMentioned []string `json:"characters_mentioned"`
	}
	prompt := fmt.Sprintf("请阅读以下小说章节，提炼影视改编所需的结构化摘要。\n\n章节标题：%s\n正文：\n%s\n\n请仅返回 JSON：\n{\n  \"summary\": \"100-180字剧情梗概\",\n  \"key_events\": [\"关键情节点1\", \"关键情节点2\"],\n  \"characters_mentioned\": [\"出场人物1\", \"出场人物2\"]\n}", ch.Title, truncateRunes(ch.Content, 8000))

	_, err = s.llm.ChatJSON(ctx, settings, llm.ChatOptions{
		Model:       model,
		Temperature: 0.2,
		MaxTokens:   1500,
		JSONMode:    true,
		Messages: []llm.Message{
			{Role: "system", Content: "你是资深影视策划与文学责编，擅长将小说章节提炼为高信息密度的结构化剧情要点。请严格输出合法 JSON。"},
			{Role: "user", Content: prompt},
		},
	}, &out)
	if err != nil {
		return domain.Chapter{}, fmt.Errorf("生成章节摘要失败: %w", err)
	}

	ch.Summary = strings.TrimSpace(out.Summary)
	ch.KeyEvents = nonNilStrings(out.KeyEvents)
	ch.CharactersMentioned = nonNilStrings(out.CharactersMentioned)
	ch.UpdatedAt = time.Now().UTC()
	return s.store.UpsertChapter(projectID, ch)
}

// ExtractStoryBible extracts worldview, characters, locations, props, and timeline from chapters
// while strictly preserving any existing Locked items and generated media URLs.
func (s *Service) ExtractStoryBible(ctx context.Context, projectID string, chapterIDs []string) (domain.StoryBible, error) {
	proj, err := s.store.GetProject(projectID)
	if err != nil {
		return domain.StoryBible{}, err
	}
	chapters, err := s.selectChapters(projectID, chapterIDs)
	if err != nil {
		return domain.StoryBible{}, err
	}
	if len(chapters) == 0 {
		return domain.StoryBible{}, fmt.Errorf("请先导入小说章节再提取 Story Bible")
	}

	existing, err := s.store.GetBible(projectID)
	if err != nil {
		return domain.StoryBible{}, err
	}

	settings := s.store.GetSettings()
	model := firstNonEmpty(settings.Routing.BibleModel, settings.Routing.ScriptModel, "kimi-k3.1-pro")
	s.emit("pipeline.progress", projectID, fmt.Sprintf("正在使用 %s 从 %d 个章节抽取 Story Bible（防穿帮设定库）", model, len(chapters)), map[string]any{
		"stage": "extract_bible",
		"model": model,
	})

	sourceBundle := buildChapterBundle(chapters, 18000)
	userPrompt := fmt.Sprintf(`请从以下小说章节中抽取完整的影视改编《Story Bible（设定与防穿帮库）》。

项目名称：%s
题材：%s
目标视觉风格：%s
画幅：%s

小说正文：
%s

要求：
1. 为每个核心角色生成可直接用于 AI 生图且保持外观一致性的英文 visual_prompt（包含五官、发型、年龄感、服饰细节与画风关键词）。
2. 为每个重要场景生成带光影氛围的英文 visual_prompt。
3. 严格仅输出如下 JSON 结构：
{
  "worldview": "世界观与时代背景设定",
  "tone_and_style": "整体叙事基调与视听美学方向",
  "characters": [
    {
      "name": "角色名",
      "aliases": ["别名"],
      "role": "protagonist | antagonist | supporting",
      "age": "年龄段",
      "gender": "性别",
      "personality": "性格关键词与行为逻辑",
      "background": "人物背景",
      "appearance": "外貌特征（供防穿帮校验）",
      "costume": "标志性服饰",
      "visual_prompt": "Detailed English visual consistency prompt for character portrait",
      "voice_profile": "声线与语速风格"
    }
  ],
  "locations": [
    {
      "name": "场景名",
      "category": "interior | exterior | mixed",
      "atmosphere": "氛围关键词",
      "lighting": "光影与色调",
      "description": "空间结构与细节描述",
      "visual_prompt": "Detailed English environment concept art prompt"
    }
  ],
  "props": [
    {
      "name": "关键道具名",
      "owner": "归属角色",
      "description": "外观与剧情功能",
      "visual_prompt": "Detailed English prop prompt"
    }
  ],
  "timeline": [
    {
      "order": 1,
      "time_marker": "时间节点",
      "location": "发生地点",
      "description": "关键事件",
      "chapter_ref": "章节名"
    }
  ]
}`, proj.Title, proj.Genre, proj.VisualStyle, proj.AspectRatio, sourceBundle)

	var extracted domain.StoryBible
	_, err = s.llm.ChatJSON(ctx, settings, llm.ChatOptions{
		Model:       model,
		Temperature: 0.25,
		MaxTokens:   6000,
		JSONMode:    true,
		Messages: []llm.Message{
			{Role: "system", Content: "你是好莱坞/国产顶级剧集总编剧兼美术指导，擅长从小说中抽取严谨、不穿帮的角色设定、场景美术设定与时间线。必须输出严格合法 JSON。"},
			{Role: "user", Content: userPrompt},
		},
	}, &extracted)
	if err != nil {
		return domain.StoryBible{}, fmt.Errorf("Story Bible 抽取失败: %w", err)
	}

	merged := mergeStoryBible(existing, extracted, projectID)
	saved, err := s.store.SaveBible(projectID, merged)
	if err != nil {
		return domain.StoryBible{}, err
	}
	_, _ = s.store.RefreshProjectStats(projectID)
	s.emit("bible.updated", projectID, fmt.Sprintf("Story Bible 已更新：%d 个角色、%d 个场景、%d 个道具", len(saved.Characters), len(saved.Locations), len(saved.Props)), map[string]any{
		"characters": len(saved.Characters),
		"locations":  len(saved.Locations),
		"props":      len(saved.Props),
	})
	return saved, nil
}

func mergeStoryBible(existing, incoming domain.StoryBible, projectID string) domain.StoryBible {
	out := domain.StoryBible{
		ProjectID:    projectID,
		Worldview:    firstNonEmpty(incoming.Worldview, existing.Worldview),
		ToneAndStyle: firstNonEmpty(incoming.ToneAndStyle, existing.ToneAndStyle),
		Characters:   mergeCharacters(existing.Characters, incoming.Characters),
		Locations:    mergeLocations(existing.Locations, incoming.Locations),
		Props:        mergeProps(existing.Props, incoming.Props),
		Timeline:     mergeTimeline(existing.Timeline, incoming.Timeline),
		UpdatedAt:    time.Now().UTC(),
	}
	return out
}

func mergeCharacters(existing, incoming []domain.CharacterCard) []domain.CharacterCard {
	byName := make(map[string]domain.CharacterCard, len(existing))
	order := make([]string, 0, len(existing)+len(incoming))
	seen := make(map[string]bool)

	for _, c := range existing {
		k := normalizeKey(c.Name)
		if k == "" {
			continue
		}
		if c.ID == "" {
			c.ID = store.NewID("char")
		}
		byName[k] = c
		order = append(order, k)
		seen[k] = true
	}

	for _, inc := range incoming {
		k := normalizeKey(inc.Name)
		if k == "" {
			continue
		}
		if old, ok := byName[k]; ok {
			if old.Locked {
				continue // Strictly preserve user-locked character cards!
			}
			inc.ID = old.ID
			inc.PortraitAssetID = old.PortraitAssetID
			inc.PortraitURL = old.PortraitURL
			inc.Aliases = nonNilStrings(inc.Aliases)
			byName[k] = inc
		} else {
			if inc.ID == "" {
				inc.ID = store.NewID("char")
			}
			inc.Aliases = nonNilStrings(inc.Aliases)
			byName[k] = inc
			if !seen[k] {
				order = append(order, k)
				seen[k] = true
			}
		}
	}

	out := make([]domain.CharacterCard, 0, len(order))
	for _, k := range order {
		out = append(out, byName[k])
	}
	return out
}

func mergeLocations(existing, incoming []domain.LocationCard) []domain.LocationCard {
	byName := make(map[string]domain.LocationCard, len(existing))
	order := make([]string, 0, len(existing)+len(incoming))
	seen := make(map[string]bool)

	for _, l := range existing {
		k := normalizeKey(l.Name)
		if k == "" {
			continue
		}
		if l.ID == "" {
			l.ID = store.NewID("loc")
		}
		byName[k] = l
		order = append(order, k)
		seen[k] = true
	}

	for _, inc := range incoming {
		k := normalizeKey(inc.Name)
		if k == "" {
			continue
		}
		if old, ok := byName[k]; ok {
			if old.Locked {
				continue
			}
			inc.ID = old.ID
			inc.ReferenceAssetID = old.ReferenceAssetID
			inc.ReferenceURL = old.ReferenceURL
			byName[k] = inc
		} else {
			if inc.ID == "" {
				inc.ID = store.NewID("loc")
			}
			byName[k] = inc
			if !seen[k] {
				order = append(order, k)
				seen[k] = true
			}
		}
	}

	out := make([]domain.LocationCard, 0, len(order))
	for _, k := range order {
		out = append(out, byName[k])
	}
	return out
}

func mergeProps(existing, incoming []domain.PropCard) []domain.PropCard {
	byName := make(map[string]domain.PropCard, len(existing))
	order := make([]string, 0, len(existing)+len(incoming))
	seen := make(map[string]bool)

	for _, p := range existing {
		k := normalizeKey(p.Name)
		if k == "" {
			continue
		}
		if p.ID == "" {
			p.ID = store.NewID("prop")
		}
		byName[k] = p
		order = append(order, k)
		seen[k] = true
	}

	for _, inc := range incoming {
		k := normalizeKey(inc.Name)
		if k == "" {
			continue
		}
		if old, ok := byName[k]; ok {
			if old.Locked {
				continue
			}
			inc.ID = old.ID
			byName[k] = inc
		} else {
			if inc.ID == "" {
				inc.ID = store.NewID("prop")
			}
			byName[k] = inc
			if !seen[k] {
				order = append(order, k)
				seen[k] = true
			}
		}
	}

	out := make([]domain.PropCard, 0, len(order))
	for _, k := range order {
		out = append(out, byName[k])
	}
	return out
}

func mergeTimeline(existing, incoming []domain.TimelineEvent) []domain.TimelineEvent {
	src := incoming
	if len(src) == 0 {
		src = existing
	}
	out := make([]domain.TimelineEvent, 0, len(src))
	for i, ev := range src {
		if ev.ID == "" {
			ev.ID = store.NewID("tl")
		}
		if ev.Order <= 0 {
			ev.Order = i + 1
		}
		out = append(out, ev)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Order < out[j].Order })
	return out
}

// GenerateEpisode adapts selected chapters into a structured episode screenplay guided by Story Bible.
func (s *Service) GenerateEpisode(ctx context.Context, projectID string, req GenerateEpisodeRequest) (domain.Episode, error) {
	proj, err := s.store.GetProject(projectID)
	if err != nil {
		return domain.Episode{}, err
	}
	chapters, err := s.selectChapters(projectID, req.ChapterIDs)
	if err != nil {
		return domain.Episode{}, err
	}
	if len(chapters) == 0 {
		return domain.Episode{}, fmt.Errorf("请先选择至少一个小说章节")
	}
	bible, _ := s.store.GetBible(projectID)
	existingEps, _ := s.store.ListEpisodes(projectID)

	epNum := req.EpisodeNumber
	if epNum <= 0 {
		epNum = len(existingEps) + 1
	}
	targetDur := req.TargetDurationSec
	if targetDur <= 0 {
		targetDur = 120
	}

	settings := s.store.GetSettings()
	model := firstNonEmpty(settings.Routing.ScriptModel, settings.Routing.BibleModel, "glm-5.3-flash")
	s.emit("pipeline.progress", projectID, fmt.Sprintf("正在使用 %s 编写第 %d 集分集剧本", model, epNum), map[string]any{
		"stage":          "generate_episode",
		"episode_number": epNum,
		"model":          model,
	})

	bibleDigest := formatBibleForPrompt(bible)
	chapterText := buildChapterBundle(chapters, 14000)

	userPrompt := fmt.Sprintf(`请将以下小说内容改编为影视第 %d 集标准分集剧本。

项目：%s（题材：%s，画风：%s，目标时长：约 %d 秒）
用户指定集标题：%s
额外导演要求：%s

=== Story Bible（必须严格遵守，防止角色 OOC 与设定穿帮）===
%s

=== 原著章节正文 ===
%s

请严格仅输出如下 JSON：
{
  "title": "本集剧名",
  "logline": "一句话核心戏剧冲突梗概",
  "scenes": [
    {
      "scene_no": 1,
      "heading": "第1场 内景 场景名 夜",
      "location": "场景名",
      "characters": ["出场角色1", "出场角色2"],
      "action": "具体可视化的画面动作描写（避免抽象心理独白，转化为肢体、表情、光影动作）",
      "dialogues": [
        { "character": "角色名", "emotion": "情绪/动作提示", "line": "台词内容" }
      ],
      "sound_notes": "环境音/BGM/关键音效"
    }
  ],
  "script_markdown": "完整标准影视剧本 Markdown 文本（含场次标题、动作描写、对白与音效提示）"
}`, epNum, proj.Title, proj.Genre, proj.VisualStyle, targetDur, req.Title, req.ExtraInstruction, bibleDigest, chapterText)

	var gen struct {
		Title          string               `json:"title"`
		Logline        string               `json:"logline"`
		Scenes         []domain.ScriptScene `json:"scenes"`
		ScriptMarkdown string               `json:"script_markdown"`
	}
	_, err = s.llm.ChatJSON(ctx, settings, llm.ChatOptions{
		Model:       model,
		Temperature: 0.45,
		MaxTokens:   6000,
		JSONMode:    true,
		Messages: []llm.Message{
			{Role: "system", Content: "你是资深影视与精品短剧编剧，擅长把小说文学语言转化为强视觉冲突、紧凑节奏、镜头感十足的标准影视剧本。必须输出合法 JSON。"},
			{Role: "user", Content: userPrompt},
		},
	}, &gen)
	if err != nil {
		return domain.Episode{}, fmt.Errorf("生成分集剧本失败: %w", err)
	}

	chapterIDList := make([]string, 0, len(chapters))
	for _, c := range chapters {
		chapterIDList = append(chapterIDList, c.ID)
	}

	title := firstNonEmpty(strings.TrimSpace(gen.Title), strings.TrimSpace(req.Title), fmt.Sprintf("第%d集", epNum))
	md := strings.TrimSpace(gen.ScriptMarkdown)
	if md == "" && len(gen.Scenes) > 0 {
		md = renderScenesToMarkdown(epNum, title, gen.Logline, gen.Scenes)
	}

	ep := domain.Episode{
		ID:               store.NewID("ep"),
		ProjectID:        projectID,
		Number:           epNum,
		Title:            title,
		SourceChapterIDs: chapterIDList,
		Logline:          strings.TrimSpace(gen.Logline),
		TargetDuration:   targetDur,
		ScriptMarkdown:   md,
		Scenes:           nonNilScenes(gen.Scenes),
		ReviewNotes:      []domain.ConsistencyIssue{},
		Status:           "draft",
		CreatedAt:        time.Now().UTC(),
		UpdatedAt:        time.Now().UTC(),
	}
	saved, err := s.store.UpsertEpisode(projectID, ep)
	if err != nil {
		return domain.Episode{}, err
	}
	_, _ = s.store.RefreshProjectStats(projectID)
	s.emit("episode.updated", projectID, fmt.Sprintf("第 %d 集《%s》剧本已生成（%d 场戏）", saved.Number, saved.Title, len(saved.Scenes)), map[string]any{
		"episode_id": saved.ID,
	})
	return saved, nil
}

// PolishEpisode revises an existing episode script according to director/writer instructions.
func (s *Service) PolishEpisode(ctx context.Context, projectID, epID, instruction string) (domain.Episode, error) {
	ep, err := s.store.GetEpisode(projectID, epID)
	if err != nil {
		return domain.Episode{}, err
	}
	bible, _ := s.store.GetBible(projectID)
	settings := s.store.GetSettings()
	model := firstNonEmpty(settings.Routing.ScriptModel, settings.Routing.BibleModel, "glm-5.3-flash")

	s.emit("pipeline.progress", projectID, fmt.Sprintf("正在使用 %s 润色第 %d 集剧本", model, ep.Number), map[string]any{
		"stage":      "polish_episode",
		"episode_id": epID,
	})

	if strings.TrimSpace(instruction) == "" {
		instruction = "增强画面张力与开场钩子，精简冗余台词，保持人物设定与 Story Bible 完全一致。"
	}

	var gen struct {
		Title          string               `json:"title"`
		Logline        string               `json:"logline"`
		Scenes         []domain.ScriptScene `json:"scenes"`
		ScriptMarkdown string               `json:"script_markdown"`
	}
	prompt := fmt.Sprintf("请根据修改意见润色以下影视分集剧本。\n\n修改指令：%s\n\nStory Bible：\n%s\n\n原剧本：\n%s\n\n严格返回 JSON（包含 title, logline, scenes, script_markdown）。",
		instruction, formatBibleForPrompt(bible), truncateRunes(ep.ScriptMarkdown, 12000))

	_, err = s.llm.ChatJSON(ctx, settings, llm.ChatOptions{
		Model:       model,
		Temperature: 0.35,
		MaxTokens:   6000,
		JSONMode:    true,
		Messages: []llm.Message{
			{Role: "system", Content: "你是资深剧本医生（Script Doctor），负责精修对白节奏、强化戏剧冲突并保持设定严格一致。仅返回合法 JSON。"},
			{Role: "user", Content: prompt},
		},
	}, &gen)
	if err != nil {
		return domain.Episode{}, fmt.Errorf("剧本润色失败: %w", err)
	}

	if strings.TrimSpace(gen.Title) != "" {
		ep.Title = strings.TrimSpace(gen.Title)
	}
	if strings.TrimSpace(gen.Logline) != "" {
		ep.Logline = strings.TrimSpace(gen.Logline)
	}
	if len(gen.Scenes) > 0 {
		ep.Scenes = gen.Scenes
	}
	if strings.TrimSpace(gen.ScriptMarkdown) != "" {
		ep.ScriptMarkdown = strings.TrimSpace(gen.ScriptMarkdown)
	} else if len(ep.Scenes) > 0 {
		ep.ScriptMarkdown = renderScenesToMarkdown(ep.Number, ep.Title, ep.Logline, ep.Scenes)
	}
	ep.UpdatedAt = time.Now().UTC()

	saved, err := s.store.UpsertEpisode(projectID, ep)
	if err != nil {
		return domain.Episode{}, err
	}
	s.emit("episode.updated", projectID, fmt.Sprintf("第 %d 集《%s》剧本润色完成", saved.Number, saved.Title), map[string]any{
		"episode_id": saved.ID,
	})
	return saved, nil
}

// ReviewEpisode audits an episode script against the Story Bible to catch OOC & continuity issues.
func (s *Service) ReviewEpisode(ctx context.Context, projectID, epID string) (domain.Episode, error) {
	ep, err := s.store.GetEpisode(projectID, epID)
	if err != nil {
		return domain.Episode{}, err
	}
	bible, _ := s.store.GetBible(projectID)
	settings := s.store.GetSettings()
	model := firstNonEmpty(settings.Routing.ReviewModel, settings.Routing.BibleModel, "kimi-k3.1-pro")

	s.emit("pipeline.progress", projectID, fmt.Sprintf("正在使用 %s 对第 %d 集进行防穿帮一致性审稿", model, ep.Number), map[string]any{
		"stage":      "review_episode",
		"episode_id": epID,
	})

	var review struct {
		Summary string                    `json:"summary"`
		Issues  []domain.ConsistencyIssue `json:"issues"`
	}
	prompt := fmt.Sprintf(`请以“防穿帮连续性审稿官”身份，对照 Story Bible 严格检查以下分集剧本是否存在：
- 角色 OOC（性格/口吻/身份与设定冲突）
- 外貌服饰与道具前后不一致
- 场景空间逻辑与时间线穿帮
- 影视可拍性问题（过多内心独白无法画面化）

Story Bible：
%s

待审分集剧本（第 %d 集 · %s）：
%s

请严格仅输出 JSON：
{
  "summary": "总体审稿评价与通过建议",
  "issues": [
    {
      "severity": "high | medium | low",
      "category": "ooc | timeline | location | prop | continuity",
      "description": "具体穿帮或问题定位",
      "suggestion": "可执行的修改建议"
    }
  ]
}`, formatBibleForPrompt(bible), ep.Number, ep.Title, truncateRunes(ep.ScriptMarkdown, 12000))

	_, err = s.llm.ChatJSON(ctx, settings, llm.ChatOptions{
		Model:       model,
		Temperature: 0.15,
		MaxTokens:   3000,
		JSONMode:    true,
		Messages: []llm.Message{
			{Role: "system", Content: "你是极其严谨的影视剧本连续性审稿官，专门发现人物 OOC、时间线矛盾、道具与场景穿帮。仅输出合法 JSON。"},
			{Role: "user", Content: prompt},
		},
	}, &review)
	if err != nil {
		return domain.Episode{}, fmt.Errorf("一致性审稿失败: %w", err)
	}

	ep.ReviewSummary = strings.TrimSpace(review.Summary)
	if review.Issues == nil {
		ep.ReviewNotes = []domain.ConsistencyIssue{}
	} else {
		ep.ReviewNotes = review.Issues
	}
	ep.Status = "reviewed"
	ep.UpdatedAt = time.Now().UTC()

	saved, err := s.store.UpsertEpisode(projectID, ep)
	if err != nil {
		return domain.Episode{}, err
	}
	s.emit("episode.updated", projectID, fmt.Sprintf("第 %d 集审稿完成，发现 %d 条修改建议", saved.Number, len(saved.ReviewNotes)), map[string]any{
		"episode_id":  saved.ID,
		"issue_count": len(saved.ReviewNotes),
	})
	return saved, nil
}

// GenerateStoryboard breaks an episode script into camera-ready storyboard shots with visual consistency prompts.
func (s *Service) GenerateStoryboard(ctx context.Context, projectID, epID string, shotCountHint int, extraInstruction string) ([]domain.Shot, error) {
	proj, err := s.store.GetProject(projectID)
	if err != nil {
		return nil, err
	}
	ep, err := s.store.GetEpisode(projectID, epID)
	if err != nil {
		return nil, err
	}
	bible, _ := s.store.GetBible(projectID)

	if shotCountHint <= 0 {
		shotCountHint = 8
	}
	if shotCountHint > 30 {
		shotCountHint = 30
	}

	settings := s.store.GetSettings()
	model := firstNonEmpty(settings.Routing.StoryboardModel, settings.Routing.ScriptModel, "deepseek-v4.1-flash")
	s.emit("pipeline.progress", projectID, fmt.Sprintf("正在使用 %s 拆解第 %d 集分镜表（约 %d 镜）", model, ep.Number, shotCountHint), map[string]any{
		"stage":      "generate_storyboard",
		"episode_id": epID,
		"model":      model,
	})

	prompt := fmt.Sprintf(`请将以下影视分集剧本拆解为专业分镜脚本（约 %d 个核心镜头），便于直接进入 AI 生图与图生视频管线。

项目画风：%s
画幅比例：%s
额外导演指令：%s

Story Bible（角色与场景 Visual Prompt 必须保持外观一致性）：
%s

第 %d 集《%s》剧本：
%s

请严格仅输出如下 JSON：
{
  "shots": [
    {
      "scene_heading": "第1场 内景 场景名 夜",
      "shot_size": "特写 | 近景 | 中景 | 全景 | 大远景",
      "camera_angle": "平视 | 仰拍 | 俯拍 | 过肩 | 主观POV",
      "camera_movement": "固定 | 推镜 | 拉镜 | 摇镜 | 跟拍 | 环绕",
      "duration_sec": 4.5,
      "visual_desc": "中文画面构图、人物动作、光影与前景背景层次描述",
      "character_names": ["出场角色名"],
      "location_name": "场景名",
      "dialogue": "人物台词（无则空串）",
      "voiceover": "旁白（无则空串）",
      "audio_sfx": "环境音/音效/配乐提示",
      "image_prompt": "Rich English cinematic keyframe prompt matching character & scene visual consistency, lighting, lens, composition",
      "negative_prompt": "blurry, deformed hands, extra limbs, watermark, text, inconsistent face",
      "video_prompt": "English motion prompt describing camera movement, subject action, atmosphere dynamics"
    }
  ]
}`, shotCountHint, firstNonEmpty(proj.VisualStyle, "电影写实质感"), firstNonEmpty(proj.AspectRatio, "16:9"), extraInstruction, formatBibleForPrompt(bible), ep.Number, ep.Title, truncateRunes(ep.ScriptMarkdown, 12000))

	var gen struct {
		Shots []struct {
			SceneHeading   string   `json:"scene_heading"`
			ShotSize       string   `json:"shot_size"`
			CameraAngle    string   `json:"camera_angle"`
			CameraMovement string   `json:"camera_movement"`
			DurationSec    float64  `json:"duration_sec"`
			VisualDesc     string   `json:"visual_desc"`
			CharacterNames []string `json:"character_names"`
			LocationName   string   `json:"location_name"`
			Dialogue       string   `json:"dialogue"`
			Voiceover      string   `json:"voiceover"`
			AudioSFX       string   `json:"audio_sfx"`
			ImagePrompt    string   `json:"image_prompt"`
			NegativePrompt string   `json:"negative_prompt"`
			VideoPrompt    string   `json:"video_prompt"`
		} `json:"shots"`
	}

	_, err = s.llm.ChatJSON(ctx, settings, llm.ChatOptions{
		Model:       model,
		Temperature: 0.35,
		MaxTokens:   6500,
		JSONMode:    true,
		Messages: []llm.Message{
			{Role: "system", Content: "你是资深电影分镜导演兼 AI 视觉提示词总监，精通景别切换、轴线法则、运镜设计与高质量文生图/图生视频 Prompt 编写。仅返回合法 JSON。"},
			{Role: "user", Content: prompt},
		},
	}, &gen)
	if err != nil {
		return nil, fmt.Errorf("分镜拆解失败: %w", err)
	}
	if len(gen.Shots) == 0 {
		return nil, fmt.Errorf("大模型未返回有效分镜列表，请重试")
	}

	now := time.Now().UTC()
	shots := make([]domain.Shot, 0, len(gen.Shots))
	for i, gs := range gen.Shots {
		charIDs, charPrompts := matchCharacters(bible.Characters, gs.CharacterNames, gs.VisualDesc+" "+gs.Dialogue)
		locID, locPrompt := matchLocation(bible.Locations, gs.LocationName, gs.SceneHeading)

		dur := gs.DurationSec
		if dur <= 0 {
			dur = 4.0
		}

		imgPrompt := enrichPrompt(gs.ImagePrompt, proj.VisualStyle, proj.AspectRatio, charPrompts, locPrompt)
		negPrompt := firstNonEmpty(strings.TrimSpace(gs.NegativePrompt), "blurry, low quality, deformed hands, extra fingers, watermark, text overlay, inconsistent face")
		vidPrompt := firstNonEmpty(strings.TrimSpace(gs.VideoPrompt), fmt.Sprintf("Cinematic %s camera shot, smooth %s movement, %s", gs.ShotSize, gs.CameraMovement, gs.VisualDesc))

		shots = append(shots, domain.Shot{
			ID:             store.NewID("shot"),
			ProjectID:      projectID,
			EpisodeID:      epID,
			Order:          i + 1,
			ShotCode:       fmt.Sprintf("E%02d-S%02d", ep.Number, i+1),
			SceneHeading:   strings.TrimSpace(gs.SceneHeading),
			ShotSize:       firstNonEmpty(strings.TrimSpace(gs.ShotSize), "中景"),
			CameraAngle:    firstNonEmpty(strings.TrimSpace(gs.CameraAngle), "平视"),
			CameraMovement: firstNonEmpty(strings.TrimSpace(gs.CameraMovement), "固定"),
			DurationSec:    dur,
			VisualDesc:     strings.TrimSpace(gs.VisualDesc),
			CharacterIDs:   charIDs,
			LocationID:     locID,
			Dialogue:       strings.TrimSpace(gs.Dialogue),
			Voiceover:      strings.TrimSpace(gs.Voiceover),
			AudioSFX:       strings.TrimSpace(gs.AudioSFX),
			ImagePrompt:    imgPrompt,
			NegativePrompt: negPrompt,
			VideoPrompt:    vidPrompt,
			AssetHistory:   []domain.MediaAsset{},
			Status:         "draft",
			UpdatedAt:      now,
		})
	}

	saved, err := s.store.SaveEpisodeShots(projectID, epID, shots)
	if err != nil {
		return nil, err
	}
	_, _ = s.store.RefreshProjectStats(projectID)
	s.emit("storyboard.updated", projectID, fmt.Sprintf("第 %d 集已拆解生成 %d 个分镜镜头", ep.Number, len(saved)), map[string]any{
		"episode_id": epID,
		"shot_count": len(saved),
	})
	return saved, nil
}

// RerollShot asks AI to redesign a single storyboard shot while preserving its asset history.
func (s *Service) RerollShot(ctx context.Context, projectID, shotID, instruction string) (domain.Shot, error) {
	proj, err := s.store.GetProject(projectID)
	if err != nil {
		return domain.Shot{}, err
	}
	shot, err := s.store.GetShot(projectID, shotID)
	if err != nil {
		return domain.Shot{}, err
	}
	bible, _ := s.store.GetBible(projectID)
	settings := s.store.GetSettings()
	model := firstNonEmpty(settings.Routing.StoryboardModel, settings.Routing.ScriptModel, "deepseek-v4.1-flash")

	if strings.TrimSpace(instruction) == "" {
		instruction = "重新设计更具电影感与视觉冲击力的构图、景别和运镜，并优化中英文生图与视频 Prompt。"
	}

	var gen struct {
		ShotSize       string  `json:"shot_size"`
		CameraAngle    string  `json:"camera_angle"`
		CameraMovement string  `json:"camera_movement"`
		DurationSec    float64 `json:"duration_sec"`
		VisualDesc     string  `json:"visual_desc"`
		Dialogue       string  `json:"dialogue"`
		AudioSFX       string  `json:"audio_sfx"`
		ImagePrompt    string  `json:"image_prompt"`
		NegativePrompt string  `json:"negative_prompt"`
		VideoPrompt    string  `json:"video_prompt"`
	}
	prompt := fmt.Sprintf(`请重新设计以下单个影视分镜镜头。

项目画风：%s，画幅：%s
导演重绘指令：%s

原镜头 [%s]（%s）：
- 景别/角度/运镜：%s / %s / %s
- 画面描述：%s
- 台词：%s
- 原生图 Prompt：%s

Story Bible 视觉约束：
%s

仅返回 JSON（shot_size, camera_angle, camera_movement, duration_sec, visual_desc, dialogue, audio_sfx, image_prompt, negative_prompt, video_prompt）。`,
		proj.VisualStyle, proj.AspectRatio, instruction, shot.ShotCode, shot.SceneHeading,
		shot.ShotSize, shot.CameraAngle, shot.CameraMovement, shot.VisualDesc, shot.Dialogue, shot.ImagePrompt,
		formatBibleForPrompt(bible))

	_, err = s.llm.ChatJSON(ctx, settings, llm.ChatOptions{
		Model:       model,
		Temperature: 0.5,
		MaxTokens:   2000,
		JSONMode:    true,
		Messages: []llm.Message{
			{Role: "system", Content: "你是资深电影分镜导演，擅长单镜视觉升级与 AI 提示词优化。仅返回合法 JSON。"},
			{Role: "user", Content: prompt},
		},
	}, &gen)
	if err != nil {
		return domain.Shot{}, fmt.Errorf("单镜重设计失败: %w", err)
	}

	shot.ShotSize = firstNonEmpty(strings.TrimSpace(gen.ShotSize), shot.ShotSize)
	shot.CameraAngle = firstNonEmpty(strings.TrimSpace(gen.CameraAngle), shot.CameraAngle)
	shot.CameraMovement = firstNonEmpty(strings.TrimSpace(gen.CameraMovement), shot.CameraMovement)
	if gen.DurationSec > 0 {
		shot.DurationSec = gen.DurationSec
	}
	shot.VisualDesc = firstNonEmpty(strings.TrimSpace(gen.VisualDesc), shot.VisualDesc)
	if strings.TrimSpace(gen.Dialogue) != "" {
		shot.Dialogue = strings.TrimSpace(gen.Dialogue)
	}
	if strings.TrimSpace(gen.AudioSFX) != "" {
		shot.AudioSFX = strings.TrimSpace(gen.AudioSFX)
	}
	shot.ImagePrompt = firstNonEmpty(strings.TrimSpace(gen.ImagePrompt), shot.ImagePrompt)
	shot.NegativePrompt = firstNonEmpty(strings.TrimSpace(gen.NegativePrompt), shot.NegativePrompt)
	shot.VideoPrompt = firstNonEmpty(strings.TrimSpace(gen.VideoPrompt), shot.VideoPrompt)
	shot.UpdatedAt = time.Now().UTC()

	saved, err := s.store.UpsertShot(projectID, shot)
	if err != nil {
		return domain.Shot{}, err
	}
	s.emit("storyboard.updated", projectID, fmt.Sprintf("分镜 %s 已完成 AI 重新设计", saved.ShotCode), map[string]any{
		"episode_id": saved.EpisodeID,
		"shot_id":    saved.ID,
	})
	return saved, nil
}

func (s *Service) selectChapters(projectID string, chapterIDs []string) ([]domain.Chapter, error) {
	all, err := s.store.ListChapters(projectID)
	if err != nil {
		return nil, err
	}
	if len(chapterIDs) == 0 {
		return all, nil
	}
	want := make(map[string]bool, len(chapterIDs))
	for _, id := range chapterIDs {
		want[id] = true
	}
	out := make([]domain.Chapter, 0, len(chapterIDs))
	for _, ch := range all {
		if want[ch.ID] {
			out = append(out, ch)
		}
	}
	return out, nil
}

func buildChapterBundle(chapters []domain.Chapter, maxTotalRunes int) string {
	var b strings.Builder
	remaining := maxTotalRunes
	for _, ch := range chapters {
		header := fmt.Sprintf("\n--- %s ---\n", ch.Title)
		b.WriteString(header)
		remaining -= utf8.RuneCountInString(header)
		if remaining <= 200 {
			b.WriteString("[后续章节内容已因长度省略]\n")
			break
		}
		part := truncateRunes(ch.Content, remaining)
		b.WriteString(part + "\n")
		remaining -= utf8.RuneCountInString(part)
	}
	return strings.TrimSpace(b.String())
}

func formatBibleForPrompt(b domain.StoryBible) string {
	var sb strings.Builder
	if b.Worldview != "" {
		sb.WriteString("世界观：" + b.Worldview + "\n")
	}
	if b.ToneAndStyle != "" {
		sb.WriteString("基调风格：" + b.ToneAndStyle + "\n")
	}
	if len(b.Characters) > 0 {
		sb.WriteString("\n角色设定：\n")
		for _, c := range b.Characters {
			fmt.Fprintf(&sb, "- %s（%s，%s）：性格=%s；外貌=%s；服饰=%s；VisualPrompt=%s\n",
				c.Name, c.Role, c.Age, c.Personality, c.Appearance, c.Costume, c.VisualPrompt)
		}
	}
	if len(b.Locations) > 0 {
		sb.WriteString("\n场景设定：\n")
		for _, l := range b.Locations {
			fmt.Fprintf(&sb, "- %s（%s，氛围=%s，光影=%s）：%s；VisualPrompt=%s\n",
				l.Name, l.Category, l.Atmosphere, l.Lighting, l.Description, l.VisualPrompt)
		}
	}
	if len(b.Props) > 0 {
		sb.WriteString("\n关键道具：\n")
		for _, p := range b.Props {
			fmt.Fprintf(&sb, "- %s（归属=%s）：%s\n", p.Name, p.Owner, p.Description)
		}
	}
	if sb.Len() == 0 {
		return "（尚未抽取 Story Bible，请严格依据原著正文保持设定一致）"
	}
	return sb.String()
}

func renderScenesToMarkdown(epNum int, title, logline string, scenes []domain.ScriptScene) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# 第 %d 集 · %s\n\n", epNum, title)
	if logline != "" {
		fmt.Fprintf(&b, "> 梗概：%s\n\n", logline)
	}
	for _, sc := range scenes {
		heading := sc.Heading
		if heading == "" {
			heading = fmt.Sprintf("第%d场 %s", sc.SceneNo, sc.Location)
		}
		fmt.Fprintf(&b, "## %s\n\n", heading)
		if len(sc.Characters) > 0 {
			fmt.Fprintf(&b, "**人物**：%s\n\n", strings.Join(sc.Characters, "、"))
		}
		if sc.Action != "" {
			b.WriteString(sc.Action + "\n\n")
		}
		for _, d := range sc.Dialogues {
			if d.Emotion != "" {
				fmt.Fprintf(&b, "**%s**（%s）：%s\n\n", d.Character, d.Emotion, d.Line)
			} else {
				fmt.Fprintf(&b, "**%s**：%s\n\n", d.Character, d.Line)
			}
		}
		if sc.SoundNotes != "" {
			fmt.Fprintf(&b, "*[音效/音乐：%s]*\n\n", sc.SoundNotes)
		}
	}
	return strings.TrimSpace(b.String())
}

func matchCharacters(cards []domain.CharacterCard, names []string, fallbackText string) ([]string, []string) {
	idSet := make(map[string]bool)
	ids := make([]string, 0)
	prompts := make([]string, 0)

	add := func(c domain.CharacterCard) {
		if c.ID == "" || idSet[c.ID] {
			return
		}
		idSet[c.ID] = true
		ids = append(ids, c.ID)
		if strings.TrimSpace(c.VisualPrompt) != "" {
			prompts = append(prompts, c.Name+": "+strings.TrimSpace(c.VisualPrompt))
		}
	}

	for _, n := range names {
		nk := normalizeKey(n)
		if nk == "" {
			continue
		}
		for _, c := range cards {
			if normalizeKey(c.Name) == nk {
				add(c)
			}
		}
	}
	if len(ids) == 0 && fallbackText != "" {
		for _, c := range cards {
			if c.Name != "" && strings.Contains(fallbackText, c.Name) {
				add(c)
			}
		}
	}
	return ids, prompts
}

func matchLocation(cards []domain.LocationCard, name, heading string) (string, string) {
	nk := normalizeKey(name)
	for _, l := range cards {
		lk := normalizeKey(l.Name)
		if lk == "" {
			continue
		}
		if (nk != "" && (lk == nk || strings.Contains(lk, nk) || strings.Contains(nk, lk))) ||
			(heading != "" && strings.Contains(heading, l.Name)) {
			return l.ID, strings.TrimSpace(l.VisualPrompt)
		}
	}
	return "", ""
}

func enrichPrompt(base, visualStyle, aspectRatio string, charPrompts []string, locPrompt string) string {
	parts := make([]string, 0, 5)
	if s := strings.TrimSpace(base); s != "" {
		parts = append(parts, s)
	}
	if len(charPrompts) > 0 && !strings.Contains(strings.ToLower(base), "consistency") {
		parts = append(parts, "Character reference: "+strings.Join(charPrompts, "; "))
	}
	if locPrompt != "" && len(base) < 220 {
		parts = append(parts, "Environment: "+locPrompt)
	}
	if s := strings.TrimSpace(visualStyle); s != "" {
		parts = append(parts, "Style: "+s)
	}
	if s := strings.TrimSpace(aspectRatio); s != "" {
		parts = append(parts, "Aspect ratio "+s+", cinematic lighting, 35mm film grain")
	}
	return strings.Join(parts, ". ")
}

func normalizeKey(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

func nonNilScenes(in []domain.ScriptScene) []domain.ScriptScene {
	if in == nil {
		return []domain.ScriptScene{}
	}
	return in
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "\n...（已截断）"
}
