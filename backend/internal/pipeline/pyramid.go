package pipeline

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"novelfilm/internal/domain"
	"novelfilm/internal/llm"
	"novelfilm/internal/store"
)

// BatchIndexRequest controls incremental L1 chapter compression over a chapter range.
type BatchIndexRequest struct {
	StartIndex    int  `json:"start_index"`    // 1-indexed inclusive (default 1)
	EndIndex      int  `json:"end_index"`      // 1-indexed inclusive (default min(start+29, total))
	OnlyUnindexed bool `json:"only_unindexed"` // Skip chapters already indexed (checkpoint resume)
	Concurrency   int  `json:"concurrency"`    // Worker goroutines (default 3, max 5)
}

// BatchIndexResult summarizes an L1 chapter indexing run.
type BatchIndexResult struct {
	TotalTargeted int `json:"total_targeted"`
	IndexedNow    int `json:"indexed_now"`
	Skipped       int `json:"skipped"`
	Failed        int `json:"failed"`
}

// PlanArcsRequest configures Step 2 cross-chapter mega-arc & beat planning.
type PlanArcsRequest struct {
	StartIndex        int    `json:"start_index"`
	EndIndex          int    `json:"end_index"`
	TargetDurationSec int    `json:"target_duration_sec"`
	ExtraInstruction  string `json:"extra_instruction"`
}

// IndexSingleChapter produces a compact L1 structured event card (~150 chars + threads + foreshadowing)
// for one chapter and persists it immediately.
func (s *Service) IndexSingleChapter(ctx context.Context, projectID, chapterID string) (domain.Chapter, error) {
	ch, err := s.store.GetChapter(projectID, chapterID)
	if err != nil {
		return domain.Chapter{}, err
	}
	settings := s.store.GetSettings()
	model := firstNonEmpty(settings.Routing.FastModel, settings.Routing.BibleModel, "deepseek-v4.1-flash")

	var out struct {
		Summary             string   `json:"summary"`
		TimeSpan            string   `json:"time_span"`
		Locations           []string `json:"locations"`
		KeyEvents           []string `json:"key_events"`
		CharactersMentioned []string `json:"characters_mentioned"`
		CharacterStates     []string `json:"character_states"`
		EventThreads        []string `json:"event_threads"`
		Foreshadowing       []string `json:"foreshadowing"`
		Payoffs             []string `json:"payoffs"`
	}

	prompt := fmt.Sprintf(`请将以下小说单章压缩为极简高信息密度的「L1 章节事件卡」（供长篇影视跨章大事件梳理复用）。

章节：第 %d 章 · %s
正文：
%s

严格仅输出合法 JSON：
{
  "summary": "120~180字高密度剧情梗概，写清核心冲突与结果",
  "time_span": "本章时间跨度或节点（如：崇祯某年秋夜/三日后）",
  "locations": ["主要地点1", "地点2"],
  "key_events": ["关键事件1", "关键事件2"],
  "characters_mentioned": ["出场人物1", "人物2"],
  "character_states": ["人物状态变化，如：主角受伤/升任百户/与某人结仇"],
  "event_threads": ["所属跨章主线标签，如：辽东守城战线、京城朝堂暗算线"],
  "foreshadowing": ["本章新埋下的伏笔或未解悬念（无则空数组）"],
  "payoffs": ["本章回收的前文伏笔或矛盾爆发（无则空数组）"]
}`, ch.Index, ch.Title, truncateRunes(ch.Content, 8500))

	_, err = s.llm.ChatJSON(ctx, settings, llm.ChatOptions{
		Model:       model,
		Temperature: 0.15,
		MaxTokens:   1400,
		JSONMode:    true,
		Messages: []llm.Message{
			{Role: "system", Content: "你是专业长篇网文剧情分析师，擅长以 20:1 压缩比提炼结构化事件卡、人物状态变化与跨章伏笔线索。必须严格输出合法 JSON。"},
			{Role: "user", Content: prompt},
		},
	}, &out)
	if err != nil {
		return domain.Chapter{}, fmt.Errorf("第 %d 章 L1 索引失败: %w", ch.Index, err)
	}

	ch.Summary = strings.TrimSpace(out.Summary)
	ch.TimeSpan = strings.TrimSpace(out.TimeSpan)
	ch.Locations = nonNilStrings(out.Locations)
	ch.KeyEvents = nonNilStrings(out.KeyEvents)
	ch.CharactersMentioned = nonNilStrings(out.CharactersMentioned)
	ch.CharacterStates = nonNilStrings(out.CharacterStates)
	ch.EventThreads = nonNilStrings(out.EventThreads)
	ch.Foreshadowing = nonNilStrings(out.Foreshadowing)
	ch.Payoffs = nonNilStrings(out.Payoffs)
	ch.Indexed = true
	ch.UpdatedAt = time.Now().UTC()

	return s.store.UpsertChapter(projectID, ch)
}

// BatchIndexChapters runs concurrent L1 Map indexing across a chapter range with instant per-chapter caching.
func (s *Service) BatchIndexChapters(ctx context.Context, projectID string, req BatchIndexRequest) (BatchIndexResult, error) {
	allMeta, err := s.store.ListChaptersMeta(projectID)
	if err != nil {
		return BatchIndexResult{}, err
	}
	if len(allMeta) == 0 {
		return BatchIndexResult{}, fmt.Errorf("项目尚未导入小说章节")
	}

	startIdx := req.StartIndex
	if startIdx <= 0 {
		startIdx = 1
	}
	endIdx := req.EndIndex
	if endIdx <= 0 {
		endIdx = startIdx + 29
	}
	if endIdx > len(allMeta) {
		endIdx = len(allMeta)
	}
	if startIdx > endIdx {
		return BatchIndexResult{}, fmt.Errorf("起止章节范围无效：%d ~ %d", startIdx, endIdx)
	}

	conc := req.Concurrency
	if conc <= 0 {
		conc = 3
	}
	if conc > 5 {
		conc = 5
	}

	var queue []domain.Chapter
	res := BatchIndexResult{}
	for _, ch := range allMeta {
		if ch.Index < startIdx || ch.Index > endIdx {
			continue
		}
		res.TotalTargeted++
		if req.OnlyUnindexed && ch.Indexed && strings.TrimSpace(ch.Summary) != "" {
			res.Skipped++
			continue
		}
		queue = append(queue, ch)
	}

	if len(queue) == 0 {
		s.emit("pipeline.progress", projectID, fmt.Sprintf("第 %d~%d 章已全部完成 L1 索引缓存（跳过 %d 章）", startIdx, endIdx, res.Skipped), map[string]any{
			"stage": "batch_index",
		})
		return res, nil
	}

	s.emit("pipeline.progress", projectID, fmt.Sprintf("开始并发构建 L1 章节事件卡：第 %d~%d 章（待索引 %d 章，并发 %d）", startIdx, endIdx, len(queue), conc), map[string]any{
		"stage": "batch_index",
		"total": len(queue),
	})

	var (
		doneCnt atomic.Int32
		okCnt   atomic.Int32
		failCnt atomic.Int32
		sem     = make(chan struct{}, conc)
		wg      sync.WaitGroup
	)

	for _, ch := range queue {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		go func(target domain.Chapter) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			_, iErr := s.IndexSingleChapter(ctx, projectID, target.ID)
			d := int(doneCnt.Add(1))
			if iErr != nil {
				failCnt.Add(1)
				s.emit("pipeline.progress", projectID, fmt.Sprintf("L1 索引进度 %d/%d（第 %d 章失败：%v）", d, len(queue), target.Index, iErr), map[string]any{
					"stage": "batch_index",
					"done":  d,
					"total": len(queue),
				})
				return
			}
			okCnt.Add(1)
			s.emit("pipeline.progress", projectID, fmt.Sprintf("L1 索引进度 %d/%d：已完成「%s」", d, len(queue), target.Title), map[string]any{
				"stage": "batch_index",
				"done":  d,
				"total": len(queue),
			})
		}(ch)
	}
	wg.Wait()

	res.IndexedNow = int(okCnt.Load())
	res.Failed = int(failCnt.Load())
	_, _ = s.store.RefreshProjectStats(projectID)
	s.emit("bible.updated", projectID, fmt.Sprintf("L1 章节索引完成：成功 %d 章，跳过 %d 章，失败 %d 章", res.IndexedNow, res.Skipped, res.Failed), map[string]any{
		"stage": "batch_index_done",
	})
	return res, nil
}

// BuildStageBlocks aggregates L1 chapter cards into L2 macro stage blocks (default 15 chapters/block)
// so models can see 100+ chapter mega-arcs within a tiny context window.
func (s *Service) BuildStageBlocks(ctx context.Context, projectID string, blockSize int) ([]domain.StageBlock, error) {
	allMeta, err := s.store.ListChaptersMeta(projectID)
	if err != nil {
		return nil, err
	}
	if blockSize <= 0 {
		blockSize = 15
	}
	if blockSize < 3 {
		blockSize = 3
	}

	var indexed []domain.Chapter
	for _, ch := range allMeta {
		if ch.Indexed || strings.TrimSpace(ch.Summary) != "" {
			indexed = append(indexed, ch)
		}
	}
	if len(indexed) == 0 {
		return nil, fmt.Errorf("请先对目标章节区间执行「L1 批量章节索引」后再聚合 L2 阶段鸟瞰卡")
	}

	settings := s.store.GetSettings()
	model := firstNonEmpty(settings.Routing.FastModel, settings.Routing.BibleModel, "deepseek-v4.1-flash")

	blocks := make([]domain.StageBlock, 0)
	totalGroups := (len(indexed) + blockSize - 1) / blockSize
	for g := 0; g < totalGroups; g++ {
		lo := g * blockSize
		hi := lo + blockSize
		if hi > len(indexed) {
			hi = len(indexed)
		}
		group := indexed[lo:hi]
		s.emit("pipeline.progress", projectID, fmt.Sprintf("正在生成 L2 阶段鸟瞰卡 %d/%d（第 %d~%d 章）", g+1, totalGroups, group[0].Index, group[len(group)-1].Index), map[string]any{
			"stage": "build_stages",
		})

		digest := formatL1CardsForPrompt(group)
		var out struct {
			Title         string   `json:"title"`
			Summary       string   `json:"summary"`
			MajorEvents   []string `json:"major_events"`
			EventThreads  []string `json:"event_threads"`
			KeyCharacters []string `json:"key_characters"`
		}
		prompt := fmt.Sprintf(`请将以下第 %d~%d 章的 L1 章节事件卡聚合为一张 350 字以内的「L2 阶段鸟瞰卡片」，突出跨章大事件走向、主要人物命运转折与主线线索。

%s

严格输出 JSON：
{
  "title": "本阶段高度概括标题",
  "summary": "250~350字阶段总览",
  "major_events": ["重大事件1", "重大事件2"],
  "event_threads": ["持续推进的大事件主线标签"],
  "key_characters": ["核心活跃人物"]
}`, group[0].Index, group[len(group)-1].Index, digest)

		_, err := s.llm.ChatJSON(ctx, settings, llm.ChatOptions{
			Model:       model,
			Temperature: 0.2,
			MaxTokens:   1500,
			JSONMode:    true,
			Messages: []llm.Message{
				{Role: "system", Content: "你是资深总编审，擅长将几十章细碎剧情聚合为清晰的阶段鸟瞰卡片，识别跨章大事件线索。仅输出合法 JSON。"},
				{Role: "user", Content: prompt},
			},
		}, &out)
		if err != nil {
			return nil, fmt.Errorf("聚合 L2 阶段卡 %d 失败: %w", g+1, err)
		}

		ids := make([]string, 0, len(group))
		for _, ch := range group {
			ids = append(ids, ch.ID)
		}
		blocks = append(blocks, domain.StageBlock{
			ID:              store.NewID("stg"),
			Order:           g + 1,
			StartChapterIdx: group[0].Index,
			EndChapterIdx:   group[len(group)-1].Index,
			ChapterIDs:      ids,
			Title:           firstNonEmpty(strings.TrimSpace(out.Title), fmt.Sprintf("阶段 %d（第%d~%d章）", g+1, group[0].Index, group[len(group)-1].Index)),
			Summary:         strings.TrimSpace(out.Summary),
			MajorEvents:     nonNilStrings(out.MajorEvents),
			EventThreads:    nonNilStrings(out.EventThreads),
			KeyCharacters:   nonNilStrings(out.KeyCharacters),
			UpdatedAt:       time.Now().UTC(),
		})
	}

	saved, err := s.store.SaveStages(projectID, blocks)
	if err != nil {
		return nil, err
	}
	s.emit("bible.updated", projectID, fmt.Sprintf("已生成 %d 张 L2 阶段鸟瞰卡，覆盖 %d 章", len(saved), len(indexed)), map[string]any{
		"stage_count": len(saved),
	})
	return saved, nil
}

// PlanStoryArcs uses L2 StageBlocks + L1 Chapter Cards (never raw novel text) to identify
// cross-chapter mega-arcs (spanning dozens or 100+ chapters), causal chains, and episode beats
// with core/compress/skip chapter roles, then runs deterministic Go validation.
func (s *Service) PlanStoryArcs(ctx context.Context, projectID string, req PlanArcsRequest) ([]domain.StoryArc, error) {
	proj, err := s.store.GetProject(projectID)
	if err != nil {
		return nil, err
	}
	allMeta, err := s.store.ListChaptersMeta(projectID)
	if err != nil {
		return nil, err
	}
	if len(allMeta) == 0 {
		return nil, fmt.Errorf("请先导入小说章节")
	}

	startIdx := req.StartIndex
	if startIdx <= 0 {
		startIdx = 1
	}
	endIdx := req.EndIndex
	if endIdx <= 0 || endIdx > len(allMeta) {
		endIdx = len(allMeta)
	}

	var scope []domain.Chapter
	indexedCount := 0
	for _, ch := range allMeta {
		if ch.Index >= startIdx && ch.Index <= endIdx {
			scope = append(scope, ch)
			if ch.Indexed || strings.TrimSpace(ch.Summary) != "" {
				indexedCount++
			}
		}
	}
	if len(scope) == 0 {
		return nil, fmt.Errorf("所选章节区间（%d~%d）为空", startIdx, endIdx)
	}

	// If few chapters are unindexed, hydrate concise previews so short novels work even without running L1 first.
	var l1Buf strings.Builder
	if indexedCount > 0 {
		var indexedScope []domain.Chapter
		for _, ch := range scope {
			if ch.Indexed || strings.TrimSpace(ch.Summary) != "" {
				indexedScope = append(indexedScope, ch)
			}
		}
		l1Buf.WriteString(formatL1CardsForPrompt(indexedScope))
	} else {
		for _, ch := range scope {
			full, gErr := s.store.GetChapter(projectID, ch.ID)
			if gErr == nil {
				fmt.Fprintf(&l1Buf, "- 第%d章《%s》：%s\n", full.Index, full.Title, truncateRunes(full.Content, 320))
			}
		}
	}

	stages, _ := s.store.ListStages(projectID)
	bible, _ := s.store.GetBible(projectID)
	targetDur := req.TargetDurationSec
	if targetDur <= 0 {
		targetDur = 120
	}

	settings := s.store.GetSettings()
	model := firstNonEmpty(settings.Routing.BibleModel, settings.Routing.ScriptModel, "deepseek-v4.1-flash")
	s.emit("pipeline.progress", projectID, fmt.Sprintf("正在使用 %s 基于金字塔摘要规划跨章大事件与大章节大纲（第 %d~%d 章）", model, startIdx, endIdx), map[string]any{
		"stage": "plan_arcs",
	})

	var stageSection strings.Builder
	if len(stages) > 0 {
		stageSection.WriteString("\n=== L2 阶段鸟瞰卡 ===\n")
		for _, stg := range stages {
			fmt.Fprintf(&stageSection, "[阶段%d 第%d~%d章] %s：%s | 主线=%s\n",
				stg.Order, stg.StartChapterIdx, stg.EndChapterIdx, stg.Title, stg.Summary, strings.Join(stg.EventThreads, "、"))
		}
	}

	prompt := fmt.Sprintf(`你是资深长篇网文影视总策划与剧本统筹。请基于以下作品的 L1/L2 压缩摘要，识别完整的「跨章大事件（StoryArc）」，切分出影视大章节单元与单元下的分集剧本大纲（Beat Sheet）。

项目：%s（题材：%s，单集目标时长：约 %d 秒）
规划章节范围：第 %d 章 ～ 第 %d 章
额外规划要求：%s

=== 故事总档案 ===
%s
%s
=== L1 章节事件卡 ===
%s

核心要求：
1. **尊重跨多章大事件完整性**：如果一个重大事件横跨 10 章甚至 50 章，请将其划入同一个大章节（StoryArc），绝不要在冲突高潮中间拦腰截断！
2. **人物-事件-时间逻辑因果链**：为每个大章节梳理清晰的 causal_chain（何时 → 何人 → 触发何事 → 导致何结果）。
3. **支持跳章与原著分级**：在每个分集大纲（beats）的 chapter_roles 中，按原著章号标明：
   - "core"（核心必拍：需要精读原文还原的高能戏）
   - "compress"（压缩带过：只需读 150 字摘要用几秒画面或一句台词带过）
   - "skip"（支线/注水删减）
4. 每集大纲必须给出：hook（前5秒强视觉钩子）、core_conflict（本集核心冲突）、cliffhanger（集尾悬念卡点）。

请严格仅输出合法 JSON：
{
  "arcs": [
    {
      "title": "大章节/大事件标题",
      "sub_title": "核心主题或副标题",
      "start_chapter_idx": 1,
      "end_chapter_idx": 12,
      "event_threads": ["主线标签1"],
      "core_characters": ["主角", "关键反派"],
      "summary": "大章节整体剧情与情绪弧线概述",
      "causal_chain": [
        "1. [时间] 人物A触发事件X → 导致结果Y",
        "2. [时间] 因果推进..."
      ],
      "beats": [
        {
          "episode_number": 1,
          "title": "第1集剧名",
          "target_duration_sec": %d,
          "time_marker": "时间节点",
          "hook": "开场5秒视觉钩子",
          "core_conflict": "本集核心冲突",
          "cliffhanger": "集尾卡点悬念",
          "summary": "本集剧情概要与删改说明",
          "chapter_roles": [
            { "chapter_index": 1, "role": "core" },
            { "chapter_index": 2, "role": "compress" }
          ]
        }
      ]
    }
  ]
}`, proj.Title, proj.Genre, targetDur, startIdx, endIdx, req.ExtraInstruction,
		truncateRunes(formatBibleForPrompt(bible), 3000),
		stageSection.String(),
		truncateRunes(l1Buf.String(), 15000),
		targetDur)

	var gen struct {
		Arcs []struct {
			Title           string   `json:"title"`
			SubTitle        string   `json:"sub_title"`
			StartChapterIdx int      `json:"start_chapter_idx"`
			EndChapterIdx   int      `json:"end_chapter_idx"`
			EventThreads    []string `json:"event_threads"`
			CoreCharacters  []string `json:"core_characters"`
			Summary         string   `json:"summary"`
			CausalChain     []string `json:"causal_chain"`
			Beats           []struct {
				EpisodeNumber     int    `json:"episode_number"`
				Title             string `json:"title"`
				TargetDurationSec int    `json:"target_duration_sec"`
				TimeMarker        string `json:"time_marker"`
				Hook              string `json:"hook"`
				CoreConflict      string `json:"core_conflict"`
				Cliffhanger       string `json:"cliffhanger"`
				Summary           string `json:"summary"`
				ChapterRoles      []struct {
					ChapterIndex int    `json:"chapter_index"`
					Role         string `json:"role"`
				} `json:"chapter_roles"`
			} `json:"beats"`
		} `json:"arcs"`
	}

	_, err = s.llm.ChatJSON(ctx, settings, llm.ChatOptions{
		Model:       model,
		Temperature: 0.3,
		MaxTokens:   6500,
		JSONMode:    true,
		Messages: []llm.Message{
			{Role: "system", Content: "你是资深网文影视化总策划，擅长从长篇摘要中识别跨多章大事件边界、梳理严密因果链并拆解高节奏分集大纲。仅输出合法 JSON。"},
			{Role: "user", Content: prompt},
		},
	}, &gen)
	if err != nil {
		return nil, fmt.Errorf("跨章大事件大纲规划失败: %w", err)
	}
	if len(gen.Arcs) == 0 {
		return nil, fmt.Errorf("大模型未返回有效的大章节规划，请重试")
	}

	byIndex := make(map[int]domain.Chapter, len(allMeta))
	for _, ch := range allMeta {
		byIndex[ch.Index] = ch
	}

	// Preserve existing locked arcs and append/merge new planned arcs.
	existingArcs, _ := s.store.ListArcs(projectID)
	var keptLocked []domain.StoryArc
	nextEpNum := 1
	for _, a := range existingArcs {
		if a.Status == "locked" {
			keptLocked = append(keptLocked, a)
			for _, b := range a.Beats {
				if b.EpisodeNumber >= nextEpNum {
					nextEpNum = b.EpisodeNumber + 1
				}
			}
		}
	}

	now := time.Now().UTC()
	newArcs := make([]domain.StoryArc, 0, len(keptLocked)+len(gen.Arcs))
	newArcs = append(newArcs, keptLocked...)

	for i, ga := range gen.Arcs {
		sIdx := ga.StartChapterIdx
		eIdx := ga.EndChapterIdx
		if sIdx <= 0 {
			sIdx = startIdx
		}
		if eIdx < sIdx {
			eIdx = sIdx
		}

		chIDSet := make(map[string]bool)
		chIDs := make([]string, 0)
		addChID := func(idx int) {
			if ch, ok := byIndex[idx]; ok && !chIDSet[ch.ID] {
				chIDSet[ch.ID] = true
				chIDs = append(chIDs, ch.ID)
			}
		}
		for idx := sIdx; idx <= eIdx; idx++ {
			addChID(idx)
		}

		beats := make([]domain.ArcBeat, 0, len(ga.Beats))
		for _, gb := range ga.Beats {
			epNo := gb.EpisodeNumber
			if epNo <= 0 {
				epNo = nextEpNum
			}
			if epNo >= nextEpNum {
				nextEpNum = epNo + 1
			}
			dur := gb.TargetDurationSec
			if dur <= 0 {
				dur = targetDur
			}
			roles := make([]domain.ArcChapterRole, 0, len(gb.ChapterRoles))
			for _, cr := range gb.ChapterRoles {
				role := strings.TrimSpace(cr.Role)
				if role != "core" && role != "compress" && role != "skip" {
					role = "core"
				}
				ch, ok := byIndex[cr.ChapterIndex]
				if !ok {
					continue
				}
				addChID(ch.Index)
				roles = append(roles, domain.ArcChapterRole{
					ChapterID:    ch.ID,
					ChapterIndex: ch.Index,
					ChapterTitle: ch.Title,
					Role:         role,
				})
			}
			beats = append(beats, domain.ArcBeat{
				ID:                store.NewID("beat"),
				EpisodeNumber:     epNo,
				Title:             firstNonEmpty(strings.TrimSpace(gb.Title), fmt.Sprintf("第%d集", epNo)),
				TargetDurationSec: dur,
				ChapterRoles:      roles,
				Hook:              strings.TrimSpace(gb.Hook),
				CoreConflict:      strings.TrimSpace(gb.CoreConflict),
				Cliffhanger:       strings.TrimSpace(gb.Cliffhanger),
				TimeMarker:        strings.TrimSpace(gb.TimeMarker),
				Summary:           strings.TrimSpace(gb.Summary),
			})
		}

		arc := domain.StoryArc{
			ID:              store.NewID("arc"),
			ProjectID:       projectID,
			Order:           len(keptLocked) + i + 1,
			Title:           firstNonEmpty(strings.TrimSpace(ga.Title), fmt.Sprintf("大章节 %d", i+1)),
			SubTitle:        strings.TrimSpace(ga.SubTitle),
			StartChapterIdx: sIdx,
			EndChapterIdx:   eIdx,
			ChapterIDs:      chIDs,
			EventThreads:    nonNilStrings(ga.EventThreads),
			CoreCharacters:  nonNilStrings(ga.CoreCharacters),
			Summary:         strings.TrimSpace(ga.Summary),
			CausalChain:     nonNilStrings(ga.CausalChain),
			Beats:           beats,
			Status:          "draft",
			UpdatedAt:       now,
		}
		arc.ValidationIssues = ValidateArc(arc, allMeta)
		newArcs = append(newArcs, arc)
	}

	// Cross-arc overlap/gap checks
	ValidateArcSet(newArcs, allMeta)

	saved, err := s.store.SaveArcs(projectID, newArcs)
	if err != nil {
		return nil, err
	}
	_, _ = s.store.RefreshProjectStats(projectID)
	s.emit("bible.updated", projectID, fmt.Sprintf("已完成 %d 个跨章大事件规划（覆盖第 %d~%d 章）", len(saved), startIdx, endIdx), map[string]any{
		"arc_count": len(saved),
	})
	return saved, nil
}

// ValidateArc is a zero-cost deterministic Go logic & timeline validator for a single StoryArc.
func ValidateArc(arc domain.StoryArc, allChapters []domain.Chapter) []domain.ArcValidationIssue {
	issues := make([]domain.ArcValidationIssue, 0)
	maxIdx := len(allChapters)

	if arc.StartChapterIdx <= 0 || arc.EndChapterIdx < arc.StartChapterIdx {
		issues = append(issues, domain.ArcValidationIssue{
			Severity: "high",
			Code:     "invalid_range",
			Message:  fmt.Sprintf("章节起止范围异常（%d ~ %d）", arc.StartChapterIdx, arc.EndChapterIdx),
		})
	}
	if maxIdx > 0 && arc.EndChapterIdx > maxIdx {
		issues = append(issues, domain.ArcValidationIssue{
			Severity: "medium",
			Code:     "range_out_of_bounds",
			Message:  fmt.Sprintf("结束章号 %d 超出当前已导入总章数 %d", arc.EndChapterIdx, maxIdx),
		})
	}
	if len(arc.CausalChain) == 0 {
		issues = append(issues, domain.ArcValidationIssue{
			Severity: "low",
			Code:     "missing_causal_chain",
			Message:  "尚未梳理本大章的人物-事件-时间因果链",
		})
	}
	if len(arc.Beats) == 0 {
		issues = append(issues, domain.ArcValidationIssue{
			Severity: "high",
			Code:     "empty_beats",
			Message:  "本大章尚未拆分任何分集大纲（Beats）",
		})
		return issues
	}

	seenEp := make(map[int]bool)
	coveredCoreOrCompress := make(map[int]bool)
	for _, b := range arc.Beats {
		if seenEp[b.EpisodeNumber] {
			issues = append(issues, domain.ArcValidationIssue{
				Severity: "high",
				Code:     "duplicate_episode",
				Message:  fmt.Sprintf("分集号 第%d集 存在重复", b.EpisodeNumber),
			})
		}
		seenEp[b.EpisodeNumber] = true

		coreCount := 0
		for _, r := range b.ChapterRoles {
			if r.Role == "core" {
				coreCount++
				coveredCoreOrCompress[r.ChapterIndex] = true
			} else if r.Role == "compress" {
				coveredCoreOrCompress[r.ChapterIndex] = true
			}
		}
		if len(b.ChapterRoles) == 0 {
			issues = append(issues, domain.ArcValidationIssue{
				Severity: "medium",
				Code:     "beat_no_chapters",
				Message:  fmt.Sprintf("第%d集《%s》未绑定原著章节", b.EpisodeNumber, b.Title),
			})
		} else if coreCount == 0 {
			issues = append(issues, domain.ArcValidationIssue{
				Severity: "low",
				Code:     "beat_no_core_chapter",
				Message:  fmt.Sprintf("第%d集《%s》全是压缩/删减章，缺少核心必拍章", b.EpisodeNumber, b.Title),
			})
		}
		if strings.TrimSpace(b.Hook) == "" {
			issues = append(issues, domain.ArcValidationIssue{
				Severity: "low",
				Code:     "missing_hook",
				Message:  fmt.Sprintf("第%d集《%s》缺少开场 5 秒视觉钩子", b.EpisodeNumber, b.Title),
			})
		}
	}

	// Report skipped/uncovered chapters inside this arc range as info/low reminder.
	if arc.EndChapterIdx >= arc.StartChapterIdx && arc.EndChapterIdx-arc.StartChapterIdx <= 120 {
		var uncovered []int
		for idx := arc.StartChapterIdx; idx <= arc.EndChapterIdx; idx++ {
			if !coveredCoreOrCompress[idx] {
				uncovered = append(uncovered, idx)
			}
		}
		if len(uncovered) > 0 && len(uncovered) < (arc.EndChapterIdx-arc.StartChapterIdx+1) {
			issues = append(issues, domain.ArcValidationIssue{
				Severity: "low",
				Code:     "uncovered_chapters",
				Message:  fmt.Sprintf("本大章区间内有 %d 章未被分集覆盖（属于主动跳章/删减，可确认是否遗漏关键伏笔）", len(uncovered)),
			})
		}
	}
	return issues
}

// ValidateArcSet appends cross-arc overlap warnings in place.
func ValidateArcSet(arcs []domain.StoryArc, allChapters []domain.Chapter) {
	for i := range arcs {
		arcs[i].ValidationIssues = ValidateArc(arcs[i], allChapters)
	}
	for i := 0; i < len(arcs); i++ {
		for j := i + 1; j < len(arcs); j++ {
			if arcs[i].StartChapterIdx <= arcs[j].EndChapterIdx && arcs[j].StartChapterIdx <= arcs[i].EndChapterIdx {
				msg := fmt.Sprintf("与大章节《%s》（第%d~%d章）存在章节区间重叠（若为双线并叙可忽略）",
					arcs[j].Title, arcs[j].StartChapterIdx, arcs[j].EndChapterIdx)
				arcs[i].ValidationIssues = append(arcs[i].ValidationIssues, domain.ArcValidationIssue{
					Severity: "low",
					Code:     "arc_overlap",
					Message:  msg,
				})
			}
		}
	}
}

// GenerateEpisodeFromBeat expands a Step 2 ArcBeat into a Step 3 screenplay using the O(1)
// Three-Layer Memory Pack (Global+Arc Causal Chain + Rolling StateLedger + Core/Compress Chapters),
// then runs zero-cost Go ScriptLinter and links the episode back onto the beat.
func (s *Service) GenerateEpisodeFromBeat(ctx context.Context, projectID, arcID, beatID, extraInstruction string) (domain.Episode, error) {
	proj, err := s.store.GetProject(projectID)
	if err != nil {
		return domain.Episode{}, err
	}
	arcs, err := s.store.ListArcs(projectID)
	if err != nil {
		return domain.Episode{}, err
	}

	var targetArc *domain.StoryArc
	var targetBeat *domain.ArcBeat
	arcIdx, beatIdx := -1, -1
	for i := range arcs {
		if arcs[i].ID == arcID {
			targetArc = &arcs[i]
			arcIdx = i
			for j := range arcs[i].Beats {
				if arcs[i].Beats[j].ID == beatID {
					targetBeat = &arcs[i].Beats[j]
					beatIdx = j
					break
				}
			}
			break
		}
	}
	if targetArc == nil || targetBeat == nil {
		return domain.Episode{}, fmt.Errorf("未找到目标大章节或分集大纲")
	}

	bible, _ := s.store.GetBible(projectID)
	ledger, _ := s.store.GetLedger(projectID)

	// Assemble O(1) Three-Layer Memory Pack
	var coreChapters []domain.Chapter
	var compressSummaries []string
	var sourceChIDs []string

	for _, role := range targetBeat.ChapterRoles {
		if role.Role == "skip" {
			continue
		}
		sourceChIDs = append(sourceChIDs, role.ChapterID)
		ch, cErr := s.store.GetChapter(projectID, role.ChapterID)
		if cErr != nil {
			continue
		}
		if role.Role == "compress" {
			sum := firstNonEmpty(ch.Summary, truncateRunes(ch.Content, 200))
			compressSummaries = append(compressSummaries, fmt.Sprintf("- [压缩带过·第%d章 %s]：%s", ch.Index, ch.Title, sum))
		} else {
			coreChapters = append(coreChapters, ch)
		}
	}
	if len(coreChapters) == 0 && len(compressSummaries) == 0 {
		// Fallback to arc's first chapter if beat has no explicit chapter roles
		if len(targetArc.ChapterIDs) > 0 {
			if ch, cErr := s.store.GetChapter(projectID, targetArc.ChapterIDs[0]); cErr == nil {
				coreChapters = append(coreChapters, ch)
				sourceChIDs = append(sourceChIDs, ch.ID)
			}
		}
	}

	targetDur := targetBeat.TargetDurationSec
	if targetDur <= 0 {
		targetDur = 120
	}

	settings := s.store.GetSettings()
	model := firstNonEmpty(settings.Routing.ScriptModel, settings.Routing.BibleModel, "deepseek-v4.1-flash")
	s.emit("pipeline.progress", projectID, fmt.Sprintf("正在使用 %s 按大纲+三层记忆包编写第 %d 集《%s》", model, targetBeat.EpisodeNumber, targetBeat.Title), map[string]any{
		"stage":          "generate_episode_from_beat",
		"episode_number": targetBeat.EpisodeNumber,
	})

	var materialBuf strings.Builder
	if len(compressSummaries) > 0 {
		materialBuf.WriteString("【需压缩带过的原著章节（仅用简短镜头或台词交代，不展开水戏）】\n")
		materialBuf.WriteString(strings.Join(compressSummaries, "\n") + "\n\n")
	}
	if len(coreChapters) > 0 {
		materialBuf.WriteString("【核心必拍原著正文（精细视听化改编）】\n")
		materialBuf.WriteString(buildChapterBundle(coreChapters, 11000))
	}

	prompt := fmt.Sprintf(`请严格依据以下「三层记忆包」与本集分集大纲，编写第 %d 集《%s》的标准影视视听分场剧本。

项目：%s（题材：%s，画风：%s，目标时长：约 %d 秒）
导演额外指令：%s

=== 第一层记忆：世界观、人物设定与本大章主线 ===
%s
当前所属大章节：《%s》— %s
本大章因果链：
%s

=== 第二层记忆：截至本集前的滚雪球状态账本（必须衔接，禁止吃设定）===
%s

=== 本集分集大纲（Beat Sheet）===
- 集标题：%s
- 时间节点：%s
- 开场 5 秒钩子：%s
- 核心冲突：%s
- 集尾卡点悬念：%s
- 改编梗概：%s

=== 第三层记忆：本集精准原著素材 ===
%s

写作要求：
1. 强制“去文学化”：严禁写大量“他心想/暗自思忖”等无法拍摄的心理独白，必须转化为动作、微表情、道具细节与精炼对白。
2. 对白总字数请控制在目标时长合理区间内（按每秒约 4.2 字口播节奏估算）。
3. 严格仅输出如下 JSON：
{
  "title": "本集剧名",
  "logline": "一句话核心戏剧冲突梗概",
  "scenes": [
    {
      "scene_no": 1,
      "heading": "第1场 内景 场景名 夜",
      "location": "场景名",
      "characters": ["出场角色1", "出场角色2"],
      "action": "具体可拍摄的画面动作与调度描写",
      "dialogues": [
        { "character": "角色名", "emotion": "情绪/动作提示", "line": "精炼台词" }
      ],
      "sound_notes": "环境音/BGM/关键音效"
    }
  ],
  "script_markdown": "完整标准影视剧本 Markdown 文本"
}`,
		targetBeat.EpisodeNumber, targetBeat.Title,
		proj.Title, proj.Genre, proj.VisualStyle, targetDur, extraInstruction,
		truncateRunes(formatBibleForPrompt(bible), 2600),
		targetArc.Title, targetArc.Summary,
		strings.Join(targetArc.CausalChain, "\n"),
		formatLedgerForPrompt(ledger),
		targetBeat.Title, targetBeat.TimeMarker, targetBeat.Hook, targetBeat.CoreConflict, targetBeat.Cliffhanger, targetBeat.Summary,
		materialBuf.String(),
	)

	var gen struct {
		Title          string               `json:"title"`
		Logline        string               `json:"logline"`
		Scenes         []domain.ScriptScene `json:"scenes"`
		ScriptMarkdown string               `json:"script_markdown"`
	}
	_, err = s.llm.ChatJSON(ctx, settings, llm.ChatOptions{
		Model:       model,
		Temperature: 0.4,
		MaxTokens:   6000,
		JSONMode:    true,
		Messages: []llm.Message{
			{Role: "system", Content: "你是顶级长篇小说影视化编剧，擅长在严格衔接前文状态账本与伏笔的基础上，将原著转化为节奏紧凑、画面感极强的分场剧本。仅返回合法 JSON。"},
			{Role: "user", Content: prompt},
		},
	}, &gen)
	if err != nil {
		return domain.Episode{}, fmt.Errorf("按大纲生成分集剧本失败: %w", err)
	}

	title := firstNonEmpty(strings.TrimSpace(gen.Title), targetBeat.Title)
	md := strings.TrimSpace(gen.ScriptMarkdown)
	if md == "" && len(gen.Scenes) > 0 {
		md = renderScenesToMarkdown(targetBeat.EpisodeNumber, title, gen.Logline, gen.Scenes)
	}

	ep := domain.Episode{
		ID:               store.NewID("ep"),
		ProjectID:        projectID,
		ArcID:            targetArc.ID,
		BeatID:           targetBeat.ID,
		Number:           targetBeat.EpisodeNumber,
		Title:            title,
		SourceChapterIDs: sourceChIDs,
		Logline:          firstNonEmpty(strings.TrimSpace(gen.Logline), targetBeat.Summary),
		TargetDuration:   targetDur,
		ScriptMarkdown:   md,
		Scenes:           nonNilScenes(gen.Scenes),
		ReviewNotes:      []domain.ConsistencyIssue{},
		Status:           "draft",
		CreatedAt:        time.Now().UTC(),
		UpdatedAt:        time.Now().UTC(),
	}
	// Run zero-cost deterministic Go ScriptLinter immediately!
	ep.LintIssues, ep.EstimatedDurationSec = LintEpisodeScript(ep)

	saved, err := s.store.UpsertEpisode(projectID, ep)
	if err != nil {
		return domain.Episode{}, err
	}

	// Link generated episode ID back to the beat in StoryArc
	arcs[arcIdx].Beats[beatIdx].LinkedEpisodeID = saved.ID
	_, _ = s.store.SaveArcs(projectID, arcs)
	_, _ = s.store.RefreshProjectStats(projectID)

	s.emit("episode.updated", projectID, fmt.Sprintf("第 %d 集《%s》剧本已生成（预估 %ds，规则预检 %d 条提醒）", saved.Number, saved.Title, saved.EstimatedDurationSec, len(saved.LintIssues)), map[string]any{
		"episode_id": saved.ID,
	})
	return saved, nil
}

// LintEpisodeScript is a zero-cost deterministic Go rule checker for screenplays:
// estimates spoken duration (4.2 chars/sec), detects excessive internal monologue phrases,
// and checks scene heading completeness. (No era red-line restrictions.)
func LintEpisodeScript(ep domain.Episode) ([]domain.ScriptLintIssue, int) {
	issues := make([]domain.ScriptLintIssue, 0)

	dialogueChars := 0
	for _, sc := range ep.Scenes {
		for _, d := range sc.Dialogues {
			dialogueChars += countWords(d.Line)
		}
	}
	// Fallback estimate from script_markdown dialogue quotes if Scenes is empty
	if dialogueChars == 0 && ep.ScriptMarkdown != "" {
		dialogueChars = countWords(ep.ScriptMarkdown) / 3
	}

	// Spoken pace ~4.2 Chinese chars/sec + ~35% visual action/pause breathing room
	spokenSec := float64(dialogueChars) / 4.2
	actionBuffer := float64(len(ep.Scenes)) * 6.0
	if actionBuffer < 12 {
		actionBuffer = 12
	}
	estSec := int(math.Round(spokenSec + actionBuffer))

	if len(ep.Scenes) == 0 && !strings.Contains(ep.ScriptMarkdown, "场") {
		issues = append(issues, domain.ScriptLintIssue{
			Severity: "medium",
			Code:     "missing_scene_heading",
			Message:  "剧本缺少标准场次标题（如：第1场 内景 地点 夜），建议补充场次划分便于拆镜",
		})
	}

	if ep.TargetDuration > 0 {
		upper := int(float64(ep.TargetDuration) * 1.35)
		lower := int(float64(ep.TargetDuration) * 0.55)
		if estSec > upper {
			issues = append(issues, domain.ScriptLintIssue{
				Severity: "medium",
				Code:     "duration_over_budget",
				Message:  fmt.Sprintf("按 4.2 字/秒口播+动作估算本集约 %d 秒，超出目标时长（%d 秒）较多，建议精简台词或拆分为两集", estSec, ep.TargetDuration),
			})
		} else if estSec < lower && dialogueChars > 0 {
			issues = append(issues, domain.ScriptLintIssue{
				Severity: "low",
				Code:     "duration_under_budget",
				Message:  fmt.Sprintf("预估时长约 %d 秒，明显短于目标时长（%d 秒），可适当补充冲突戏份或视觉细节", estSec, ep.TargetDuration),
			})
		}
	}

	// Detect non-visual internal monologue phrasing
	monologueKeywords := []string{"心中暗想", "暗自思忖", "心里想着", "内心暗道", "心头暗惊", "暗想道", "心中思索"}
	hits := 0
	var matched []string
	text := ep.ScriptMarkdown
	for _, sc := range ep.Scenes {
		text += "\n" + sc.Action
	}
	for _, kw := range monologueKeywords {
		if c := strings.Count(text, kw); c > 0 {
			hits += c
			matched = append(matched, kw)
		}
	}
	if hits >= 2 {
		issues = append(issues, domain.ScriptLintIssue{
			Severity: "medium",
			Code:     "internal_monologue_heavy",
			Message:  fmt.Sprintf("检测到 %d 处难以直接拍摄的内心独白措辞（%s），建议改写为动作、微表情或道具特写", hits, strings.Join(matched, "、")),
		})
	}

	return issues, estSec
}

// UpdateLedgerFromEpisode incrementally updates the project's rolling StateLedger
// based on an episode's events, character state changes, and newly planted / resolved foreshadowing.
func (s *Service) UpdateLedgerFromEpisode(ctx context.Context, projectID, epID string) (domain.StateLedger, error) {
	ep, err := s.store.GetEpisode(projectID, epID)
	if err != nil {
		return domain.StateLedger{}, err
	}
	ledger, err := s.store.GetLedger(projectID)
	if err != nil {
		return domain.StateLedger{}, err
	}

	settings := s.store.GetSettings()
	model := firstNonEmpty(settings.Routing.FastModel, settings.Routing.ReviewModel, "deepseek-v4.1-flash")
	s.emit("pipeline.progress", projectID, fmt.Sprintf("正在根据第 %d 集更新滚雪球状态账本与伏笔清单", ep.Number), map[string]any{
		"stage":      "update_ledger",
		"episode_id": ep.ID,
	})

	prompt := fmt.Sprintf(`请根据以下刚完成的第 %d 集剧本，增量更新「滚雪球状态账本」，确保下一集编剧能精准衔接人物状态、结尾画面与伏笔。

=== 当前状态账本 ===
%s

=== 第 %d 集《%s》剧本 ===
%s

严格输出合法 JSON：
{
  "last_episode_ending": "150字以内的本集结尾画面与悬念摘要（用于下一集无缝衔接）",
  "character_states": [
    {
      "name": "角色名",
      "location": "本集结束时所在地点",
      "status": "当前状态（身份/伤势/情绪/立场）",
      "costume": "当前穿着造型",
      "relationships": "关键人际变化",
      "inventory": "随身关键道具"
    }
  ],
  "new_foreshadowing": ["本集新埋下的伏笔或未解悬念"],
  "resolved_foreshadowing": ["本集已经回收/揭晓的旧伏笔关键词"]
}`, ep.Number, formatLedgerForPrompt(ledger), ep.Number, ep.Title, truncateRunes(ep.ScriptMarkdown, 9000))

	var upd struct {
		LastEpisodeEnding     string                        `json:"last_episode_ending"`
		CharacterStates       []domain.CharacterLedgerState `json:"character_states"`
		NewForeshadowing      []string                      `json:"new_foreshadowing"`
		ResolvedForeshadowing []string                      `json:"resolved_foreshadowing"`
	}
	_, err = s.llm.ChatJSON(ctx, settings, llm.ChatOptions{
		Model:       model,
		Temperature: 0.15,
		MaxTokens:   2000,
		JSONMode:    true,
		Messages: []llm.Message{
			{Role: "system", Content: "你是影视剧本连续性统筹，负责维护跨几十集的滚雪球状态账本与伏笔回收清单。仅返回合法 JSON。"},
			{Role: "user", Content: prompt},
		},
	}, &upd)
	if err != nil {
		return domain.StateLedger{}, fmt.Errorf("更新状态账本失败: %w", err)
	}

	if ep.Number >= ledger.LastEpisodeNumber {
		ledger.LastEpisodeNumber = ep.Number
	}
	if strings.TrimSpace(upd.LastEpisodeEnding) != "" {
		ledger.LastEpisodeEnding = strings.TrimSpace(upd.LastEpisodeEnding)
	}

	// Merge character states by normalized name
	byName := make(map[string]domain.CharacterLedgerState, len(ledger.CharacterStates))
	order := make([]string, 0, len(ledger.CharacterStates)+len(upd.CharacterStates))
	seen := make(map[string]bool)
	for _, cs := range ledger.CharacterStates {
		k := normalizeKey(cs.Name)
		if k == "" {
			continue
		}
		byName[k] = cs
		order = append(order, k)
		seen[k] = true
	}
	for _, inc := range upd.CharacterStates {
		k := normalizeKey(inc.Name)
		if k == "" {
			continue
		}
		if old, ok := byName[k]; ok {
			old.Location = firstNonEmpty(inc.Location, old.Location)
			old.Status = firstNonEmpty(inc.Status, old.Status)
			old.Costume = firstNonEmpty(inc.Costume, old.Costume)
			old.Relationships = firstNonEmpty(inc.Relationships, old.Relationships)
			old.Inventory = firstNonEmpty(inc.Inventory, old.Inventory)
			byName[k] = old
		} else {
			byName[k] = inc
			if !seen[k] {
				order = append(order, k)
				seen[k] = true
			}
		}
	}
	mergedStates := make([]domain.CharacterLedgerState, 0, len(order))
	for _, k := range order {
		mergedStates = append(mergedStates, byName[k])
	}
	ledger.CharacterStates = mergedStates

	// Mark resolved foreshadowing
	for i := range ledger.OpenForeshadowing {
		if ledger.OpenForeshadowing[i].Resolved {
			continue
		}
		descLower := strings.ToLower(ledger.OpenForeshadowing[i].Description)
		for _, r := range upd.ResolvedForeshadowing {
			rk := strings.ToLower(strings.TrimSpace(r))
			if rk != "" && (strings.Contains(descLower, rk) || strings.Contains(rk, descLower)) {
				ledger.OpenForeshadowing[i].Resolved = true
				ledger.OpenForeshadowing[i].ResolvedAt = fmt.Sprintf("第%d集", ep.Number)
				break
			}
		}
	}

	// Append newly planted foreshadowing (deduplicated)
	for _, nf := range upd.NewForeshadowing {
		nf = strings.TrimSpace(nf)
		if nf == "" {
			continue
		}
		dup := false
		for _, ex := range ledger.OpenForeshadowing {
			if strings.EqualFold(strings.TrimSpace(ex.Description), nf) {
				dup = true
				break
			}
		}
		if !dup {
			ledger.OpenForeshadowing = append(ledger.OpenForeshadowing, domain.ForeshadowItem{
				ID:          store.NewID("fsh"),
				Description: nf,
				PlantedAt:   fmt.Sprintf("第%d集", ep.Number),
				Resolved:    false,
			})
		}
	}

	saved, err := s.store.SaveLedger(projectID, ledger)
	if err != nil {
		return domain.StateLedger{}, err
	}
	s.emit("episode.updated", projectID, fmt.Sprintf("状态账本已更新至第 %d 集（追踪 %d 角色、%d 条伏笔）", saved.LastEpisodeNumber, len(saved.CharacterStates), len(saved.OpenForeshadowing)), map[string]any{
		"episode_id": ep.ID,
	})
	return saved, nil
}

func formatL1CardsForPrompt(chapters []domain.Chapter) string {
	sorted := make([]domain.Chapter, len(chapters))
	copy(sorted, chapters)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Index < sorted[j].Index })

	var b strings.Builder
	for _, ch := range sorted {
		fmt.Fprintf(&b, "- 第%d章《%s》", ch.Index, ch.Title)
		if ch.TimeSpan != "" {
			fmt.Fprintf(&b, " [%s]", ch.TimeSpan)
		}
		if len(ch.Locations) > 0 {
			fmt.Fprintf(&b, " @%s", strings.Join(ch.Locations, "/"))
		}
		fmt.Fprintf(&b, "：%s", ch.Summary)
		if len(ch.EventThreads) > 0 {
			fmt.Fprintf(&b, " | 主线:%s", strings.Join(ch.EventThreads, "、"))
		}
		if len(ch.CharacterStates) > 0 {
			fmt.Fprintf(&b, " | 状态:%s", strings.Join(ch.CharacterStates, "；"))
		}
		if len(ch.Foreshadowing) > 0 {
			fmt.Fprintf(&b, " | 伏笔:%s", strings.Join(ch.Foreshadowing, "；"))
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func formatLedgerForPrompt(l domain.StateLedger) string {
	var b strings.Builder
	if l.LastEpisodeNumber > 0 {
		fmt.Fprintf(&b, "上一集（第 %d 集）结尾衔接：%s\n", l.LastEpisodeNumber, firstNonEmpty(l.LastEpisodeEnding, "无"))
	}
	if len(l.CharacterStates) > 0 {
		b.WriteString("人物当前实时状态：\n")
		for _, c := range l.CharacterStates {
			fmt.Fprintf(&b, "- %s：位置=%s；状态=%s；穿着=%s；关系=%s；道具=%s\n",
				c.Name, c.Location, c.Status, c.Costume, c.Relationships, c.Inventory)
		}
	}
	openCount := 0
	for _, f := range l.OpenForeshadowing {
		if !f.Resolved {
			if openCount == 0 {
				b.WriteString("尚未回收的跨章伏笔清单：\n")
			}
			openCount++
			fmt.Fprintf(&b, "- [%s] %s\n", f.PlantedAt, f.Description)
		}
	}
	if b.Len() == 0 {
		return "（状态账本尚为空，这是本剧开篇第一集）"
	}
	_ = utf8.RuneCountInString("")
	return b.String()
}
