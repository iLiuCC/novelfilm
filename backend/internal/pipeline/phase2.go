package pipeline

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"novelfilm/internal/domain"
	"novelfilm/internal/llm"
	"novelfilm/internal/store"
)

// AnalyzeShotTiming is a zero-cost deterministic Go ShotTimingEngine:
// checks speech duration at 4.2 chars/sec, flags shots > 6.5s, and flags dense multi-action shots.
func AnalyzeShotTiming(shot domain.Shot) (float64, []string) {
	warnings := make([]string, 0)
	spokenText := strings.TrimSpace(shot.Dialogue)
	if spokenText == "" {
		spokenText = strings.TrimSpace(shot.Voiceover)
	}
	chars := countWords(spokenText)
	estSpeech := 0.0
	if chars > 0 {
		estSpeech = math.Round((float64(chars)/4.2)*10) / 10
	}

	if shot.DurationSec > 6.5 {
		warnings = append(warnings, fmt.Sprintf("单镜 %.1fs 超过 6 秒视频稳定区间，建议拆分为 2 镜", shot.DurationSec))
	}
	if estSpeech > 0 && estSpeech > shot.DurationSec*1.12 {
		warnings = append(warnings, fmt.Sprintf("台词共 %d 字（按 4.2 字/秒需约 %.1fs），超出设定时长 %.1fs，建议拉长或拆镜", chars, estSpeech, shot.DurationSec))
	}
	descRunes := utf8.RuneCountInString(strings.TrimSpace(shot.VisualDesc))
	if descRunes >= 88 {
		warnings = append(warnings, fmt.Sprintf("画面描述较长（%d 字）可能塞入过多连续动作，AI 视频易变形，建议「智能拆镜」", descRunes))
	}
	return estSpeech, warnings
}

// AnnotateShotTimings refreshes EstimatedSpeechSec and TimingWarnings on a slice of shots.
func AnnotateShotTimings(shots []domain.Shot) []domain.Shot {
	for i := range shots {
		est, warns := AnalyzeShotTiming(shots[i])
		shots[i].EstimatedSpeechSec = est
		shots[i].TimingWarnings = warns
	}
	return shots
}

// ComputeAssetDiff is a zero-cost Go scanner comparing all episode scenes' characters & locations
// against the current StoryBible, returning missing entities so users can add them in 1 click.
func (s *Service) ComputeAssetDiff(projectID string) (domain.AssetDiffResult, error) {
	bible, err := s.store.GetBible(projectID)
	if err != nil {
		return domain.AssetDiffResult{}, err
	}
	episodes, err := s.store.ListEpisodes(projectID)
	if err != nil {
		return domain.AssetDiffResult{}, err
	}

	knownChars := make(map[string]bool)
	for _, c := range bible.Characters {
		if k := normalizeKey(c.Name); k != "" {
			knownChars[k] = true
		}
		for _, a := range c.Aliases {
			if k := normalizeKey(a); k != "" {
				knownChars[k] = true
			}
		}
	}
	knownLocs := make(map[string]bool)
	for _, l := range bible.Locations {
		if k := normalizeKey(l.Name); k != "" {
			knownLocs[k] = true
		}
	}

	missingChars := make([]string, 0)
	seenMissingC := make(map[string]bool)
	missingLocs := make([]string, 0)
	seenMissingL := make(map[string]bool)

	for _, ep := range episodes {
		for _, sc := range ep.Scenes {
			for _, cname := range sc.Characters {
				cname = strings.TrimSpace(cname)
				k := normalizeKey(cname)
				if k != "" && !knownChars[k] && !seenMissingC[k] {
					seenMissingC[k] = true
					missingChars = append(missingChars, cname)
				}
			}
			for _, d := range sc.Dialogues {
				cname := strings.TrimSpace(d.Character)
				k := normalizeKey(cname)
				if k != "" && !knownChars[k] && !seenMissingC[k] {
					seenMissingC[k] = true
					missingChars = append(missingChars, cname)
				}
			}
			lname := strings.TrimSpace(sc.Location)
			lk := normalizeKey(lname)
			if lk != "" && !knownLocs[lk] && !seenMissingL[lk] {
				seenMissingL[lk] = true
				missingLocs = append(missingLocs, lname)
			}
		}
	}

	return domain.AssetDiffResult{
		MissingCharacters: missingChars,
		MissingLocations:  missingLocs,
		TotalEpisodes:     len(episodes),
	}, nil
}

// SplitShot uses AI to break one overloaded shot into 2~3 crisp 3~5s shots, renumbering the episode cleanly.
func (s *Service) SplitShot(ctx context.Context, projectID, shotID string, parts int, instruction string) ([]domain.Shot, error) {
	proj, err := s.store.GetProject(projectID)
	if err != nil {
		return nil, err
	}
	target, err := s.store.GetShot(projectID, shotID)
	if err != nil {
		return nil, err
	}
	ep, err := s.store.GetEpisode(projectID, target.EpisodeID)
	if err != nil {
		return nil, err
	}
	allShots, err := s.store.ListShots(projectID, target.EpisodeID)
	if err != nil {
		return nil, err
	}
	bible, _ := s.store.GetBible(projectID)

	if parts < 2 {
		parts = 2
	}
	if parts > 3 {
		parts = 3
	}

	settings := s.store.GetSettings()
	model := firstNonEmpty(settings.Routing.StoryboardModel, settings.Routing.FastModel, "deepseek-v4.1-flash")
	s.emit("pipeline.progress", projectID, fmt.Sprintf("正在将过载分镜 %s 智能拆分为 %d 个短镜头...", target.ShotCode, parts), map[string]any{
		"stage":   "split_shot",
		"shot_id": shotID,
	})

	prompt := fmt.Sprintf(`以下单个分镜动作或台词过载（AI 视频难以稳定表现），请将其精准拆分为 %d 个连贯的短镜头（每镜 3~5 秒、一镜只做一个主动作、台词按每秒约 4.2 字自然切分，注意景别切换）。

项目画风：%s，画幅：%s
额外拆镜要求：%s

原镜头 [%s]（%s）：
- 景别/视角/运镜：%s / %s / %s，时长 %.1fs
- 画面描述：%s
- 台词：%s
- 音效：%s
- 原生图 Prompt：%s

角色与造型参考：
%s

严格仅输出合法 JSON：
{
  "shots": [
    {
      "shot_size": "特写 | 近景 | 中景 | 全景 | 大远景",
      "camera_angle": "平视 | 仰拍 | 俯拍 | 过肩 | 主观POV",
      "camera_movement": "固定 | 推镜 | 拉镜 | 摇镜 | 跟拍 | 手持晃动",
      "duration_sec": 4.0,
      "visual_desc": "精炼单一主动作的中文画面描写",
      "dialogue": "切分后的对应台词（无则空串）",
      "audio_sfx": "音效提示",
      "image_prompt": "Detailed English start-frame keyframe prompt",
      "end_frame_prompt": "Optional English end-frame prompt for major motion/transition shots (or empty)",
      "video_prompt": "Concise English motion-only video prompt describing subject action, camera movement, and atmosphere dynamics"
    }
  ]
}`, parts, proj.VisualStyle, proj.AspectRatio, instruction, target.ShotCode, target.SceneHeading,
		target.ShotSize, target.CameraAngle, target.CameraMovement, target.DurationSec,
		target.VisualDesc, target.Dialogue, target.AudioSFX, target.ImagePrompt,
		formatBibleLooksForPrompt(bible))

	var gen struct {
		Shots []struct {
			ShotSize       string  `json:"shot_size"`
			CameraAngle    string  `json:"camera_angle"`
			CameraMovement string  `json:"camera_movement"`
			DurationSec    float64 `json:"duration_sec"`
			VisualDesc     string  `json:"visual_desc"`
			Dialogue       string  `json:"dialogue"`
			AudioSFX       string  `json:"audio_sfx"`
			ImagePrompt    string  `json:"image_prompt"`
			EndFramePrompt string  `json:"end_frame_prompt"`
			VideoPrompt    string  `json:"video_prompt"`
		} `json:"shots"`
	}
	_, err = s.llm.ChatJSON(ctx, settings, llm.ChatOptions{
		Model:       model,
		Temperature: 0.3,
		MaxTokens:   3000,
		JSONMode:    true,
		Messages: []llm.Message{
			{Role: "system", Content: "你是专业电影剪辑与分镜导演，擅长把动作/台词过载的长镜头拆分为节奏明快、每镜 3~5 秒、适合图生视频的连续短镜头。仅输出合法 JSON。"},
			{Role: "user", Content: prompt},
		},
	}, &gen)
	if err != nil {
		return nil, fmt.Errorf("智能拆镜失败: %w", err)
	}
	if len(gen.Shots) == 0 {
		return nil, fmt.Errorf("模型未返回拆分后的镜头")
	}

	now := time.Now().UTC()
	rebuilt := make([]domain.Shot, 0, len(allShots)+len(gen.Shots)-1)
	for _, existing := range allShots {
		if existing.ID != shotID {
			rebuilt = append(rebuilt, existing)
			continue
		}
		for _, ns := range gen.Shots {
			dur := ns.DurationSec
			if dur <= 0 {
				dur = 4.0
			}
			sh := domain.Shot{
				ID:               store.NewID("shot"),
				ProjectID:        projectID,
				EpisodeID:        target.EpisodeID,
				SceneHeading:     target.SceneHeading,
				ShotSize:         firstNonEmpty(strings.TrimSpace(ns.ShotSize), target.ShotSize),
				CameraAngle:      firstNonEmpty(strings.TrimSpace(ns.CameraAngle), target.CameraAngle),
				CameraMovement:   firstNonEmpty(strings.TrimSpace(ns.CameraMovement), "固定"),
				DurationSec:      dur,
				VisualDesc:       strings.TrimSpace(ns.VisualDesc),
				CharacterIDs:     append([]string(nil), target.CharacterIDs...),
				CharacterLookIDs: append([]string(nil), target.CharacterLookIDs...),
				LocationID:       target.LocationID,
				Dialogue:         strings.TrimSpace(ns.Dialogue),
				AudioSFX:         firstNonEmpty(strings.TrimSpace(ns.AudioSFX), target.AudioSFX),
				ImagePrompt:      strings.TrimSpace(ns.ImagePrompt),
				EndFramePrompt:   strings.TrimSpace(ns.EndFramePrompt),
				NegativePrompt:   target.NegativePrompt,
				VideoPrompt:      strings.TrimSpace(ns.VideoPrompt),
				AssetHistory:     []domain.MediaAsset{},
				Status:           "draft",
				UpdatedAt:        now,
			}
			rebuilt = append(rebuilt, sh)
		}
	}

	// Renumber all shots in the episode sequentially and recompute timing checks.
	for i := range rebuilt {
		rebuilt[i].Order = i + 1
		rebuilt[i].ShotCode = fmt.Sprintf("E%02d-S%02d", ep.Number, i+1)
	}
	rebuilt = AnnotateShotTimings(rebuilt)

	saved, err := s.store.SaveEpisodeShots(projectID, target.EpisodeID, rebuilt)
	if err != nil {
		return nil, err
	}
	_, _ = s.store.RefreshProjectStats(projectID)
	s.emit("storyboard.updated", projectID, fmt.Sprintf("已将 %s 拆分为 %d 镜（当前全集 %d 镜）", target.ShotCode, len(gen.Shots), len(saved)), map[string]any{
		"episode_id": target.EpisodeID,
		"shot_count": len(saved),
	})
	return saved, nil
}

// GenerateStoryboardByScenes breaks an episode scene-by-scene so a full 120s episode gets
// rich 18~28 shots with consistent character Look Variants and start/end frame prompts.
func (s *Service) GenerateStoryboardByScenes(ctx context.Context, projectID, epID string, shotsPerScene int, extraInstruction string) ([]domain.Shot, error) {
	proj, err := s.store.GetProject(projectID)
	if err != nil {
		return nil, err
	}
	ep, err := s.store.GetEpisode(projectID, epID)
	if err != nil {
		return nil, err
	}
	if len(ep.Scenes) == 0 {
		// Fall back to whole-episode storyboard generator when structured scenes aren't present.
		return s.GenerateStoryboard(ctx, projectID, epID, 12, extraInstruction)
	}

	if shotsPerScene <= 0 {
		shotsPerScene = 5
	}
	if shotsPerScene > 10 {
		shotsPerScene = 10
	}

	bible, _ := s.store.GetBible(projectID)
	settings := s.store.GetSettings()
	model := firstNonEmpty(settings.Routing.StoryboardModel, settings.Routing.ScriptModel, "deepseek-v4.1-flash")

	allShots := make([]domain.Shot, 0, len(ep.Scenes)*shotsPerScene)
	now := time.Now().UTC()

	for idx, sc := range ep.Scenes {
		s.emit("pipeline.progress", projectID, fmt.Sprintf("正在按场次拆镜 (%d/%d)：%s", idx+1, len(ep.Scenes), sc.Heading), map[string]any{
			"stage":      "generate_storyboard_by_scene",
			"episode_id": epID,
			"scene":      idx + 1,
			"total":      len(ep.Scenes),
		})

		var dlgBuf strings.Builder
		for _, d := range sc.Dialogues {
			fmt.Fprintf(&dlgBuf, "- %s（%s）：%s\n", d.Character, d.Emotion, d.Line)
		}

		prompt := fmt.Sprintf(`请将以下【单个场次】拆解为 %d 个电影级分镜镜头（每镜严格控制在 3~5.5 秒、一镜只做一个主动作、台词按 4.2 字/秒切分）。

项目画风：%s，画幅：%s
额外导演指令：%s

可选角色与造型变体（请按当前场次时代与情境，在 look_names 中选用匹配的造型，避免换装穿帮！）：
%s

当前场次：
- 场标题：%s
- 地点：%s
- 出场人物：%s
- 画面动作：%s
- 对白：
%s
- 音效：%s

要求：
- image_prompt 写静态首帧画面（严格贴合该场次实际服装与环境，不要把不符当前场次的服装词混进来）；
- 若该镜有大幅动作/转场，可在 end_frame_prompt 补充尾帧英文描述，否则留空；
- video_prompt 仅写动态变化（主体怎么动、镜头怎么移、环境光影/雨雪/烟尘怎么动）。

仅输出合法 JSON：
{
  "shots": [
    {
      "shot_size": "特写 | 近景 | 中景 | 全景 | 大远景",
      "camera_angle": "平视 | 仰拍 | 俯拍 | 过肩 | 主观POV",
      "camera_movement": "固定 | 推镜 | 拉镜 | 摇镜 | 跟拍 | 手持晃动",
      "duration_sec": 4.0,
      "visual_desc": "单一主动作中文描述",
      "character_names": ["角色名"],
      "look_names": ["对应造型名（可选）"],
      "dialogue": "台词",
      "voiceover": "",
      "audio_sfx": "音效",
      "image_prompt": "Detailed English start-frame prompt",
      "end_frame_prompt": "",
      "negative_prompt": "blurry, deformed hands, extra limbs, watermark, text",
      "video_prompt": "Concise English motion-only video prompt"
    }
  ]
}`, shotsPerScene, firstNonEmpty(proj.VisualStyle, "电影写实质感"), firstNonEmpty(proj.AspectRatio, "16:9"),
			extraInstruction, formatBibleLooksForPrompt(bible),
			sc.Heading, sc.Location, strings.Join(sc.Characters, "、"), sc.Action, dlgBuf.String(), sc.SoundNotes)

		var gen struct {
			Shots []struct {
				ShotSize       string   `json:"shot_size"`
				CameraAngle    string   `json:"camera_angle"`
				CameraMovement string   `json:"camera_movement"`
				DurationSec    float64  `json:"duration_sec"`
				VisualDesc     string   `json:"visual_desc"`
				CharacterNames []string `json:"character_names"`
				LookNames      []string `json:"look_names"`
				Dialogue       string   `json:"dialogue"`
				Voiceover      string   `json:"voiceover"`
				AudioSFX       string   `json:"audio_sfx"`
				ImagePrompt    string   `json:"image_prompt"`
				EndFramePrompt string   `json:"end_frame_prompt"`
				NegativePrompt string   `json:"negative_prompt"`
				VideoPrompt    string   `json:"video_prompt"`
			} `json:"shots"`
		}
		_, err := s.llm.ChatJSON(ctx, settings, llm.ChatOptions{
			Model:       model,
			Temperature: 0.35,
			MaxTokens:   3500,
			JSONMode:    true,
			Messages: []llm.Message{
				{Role: "system", Content: "你是资深电影分镜导演，擅长将单场戏拆为 3~5.5 秒的紧凑短镜头，保持造型一致且视频动效清晰。仅返回合法 JSON。"},
				{Role: "user", Content: prompt},
			},
		}, &gen)
		if err != nil {
			return nil, fmt.Errorf("第 %d 场拆镜失败: %w", idx+1, err)
		}

		locID, _ := matchLocation(bible.Locations, sc.Location, sc.Heading)
		for _, gs := range gen.Shots {
			charIDs, lookIDs, lookPrompts := matchCharactersAndLooks(bible.Characters, gs.CharacterNames, gs.LookNames, gs.VisualDesc+" "+gs.Dialogue)
			dur := gs.DurationSec
			if dur <= 0 {
				dur = 4.0
			}
			imgPrompt := strings.TrimSpace(gs.ImagePrompt)
			if len(lookPrompts) > 0 && !strings.Contains(strings.ToLower(imgPrompt), "look reference") {
				imgPrompt += ". Look reference: " + strings.Join(lookPrompts, "; ")
			}
			order := len(allShots) + 1
			sh := domain.Shot{
				ID:               store.NewID("shot"),
				ProjectID:        projectID,
				EpisodeID:        epID,
				Order:            order,
				ShotCode:         fmt.Sprintf("E%02d-S%02d", ep.Number, order),
				SceneHeading:     sc.Heading,
				ShotSize:         firstNonEmpty(strings.TrimSpace(gs.ShotSize), "中景"),
				CameraAngle:      firstNonEmpty(strings.TrimSpace(gs.CameraAngle), "平视"),
				CameraMovement:   firstNonEmpty(strings.TrimSpace(gs.CameraMovement), "固定"),
				DurationSec:      dur,
				VisualDesc:       strings.TrimSpace(gs.VisualDesc),
				CharacterIDs:     charIDs,
				CharacterLookIDs: lookIDs,
				LocationID:       locID,
				Dialogue:         strings.TrimSpace(gs.Dialogue),
				Voiceover:        strings.TrimSpace(gs.Voiceover),
				AudioSFX:         strings.TrimSpace(gs.AudioSFX),
				ImagePrompt:      imgPrompt,
				EndFramePrompt:   strings.TrimSpace(gs.EndFramePrompt),
				NegativePrompt:   firstNonEmpty(strings.TrimSpace(gs.NegativePrompt), "blurry, deformed hands, extra limbs, watermark, text"),
				VideoPrompt:      strings.TrimSpace(gs.VideoPrompt),
				AssetHistory:     []domain.MediaAsset{},
				Status:           "draft",
				UpdatedAt:        now,
			}
			allShots = append(allShots, sh)
		}
	}

	allShots = AnnotateShotTimings(allShots)
	saved, err := s.store.SaveEpisodeShots(projectID, epID, allShots)
	if err != nil {
		return nil, err
	}
	_, _ = s.store.RefreshProjectStats(projectID)
	s.emit("storyboard.updated", projectID, fmt.Sprintf("第 %d 集已按 %d 场戏拆解完成，共 %d 个分镜镜头", ep.Number, len(ep.Scenes), len(saved)), map[string]any{
		"episode_id": epID,
		"shot_count": len(saved),
	})
	return saved, nil
}

func formatBibleLooksForPrompt(b domain.StoryBible) string {
	var sb strings.Builder
	for _, c := range b.Characters {
		fmt.Fprintf(&sb, "- %s（基础外貌：%s）：默认Prompt=%s\n", c.Name, c.Appearance, c.VisualPrompt)
		for _, lk := range c.Looks {
			fmt.Fprintf(&sb, "  * 造型变体「%s」（服饰：%s）：%s\n", lk.Name, lk.Costume, lk.VisualPrompt)
		}
	}
	if sb.Len() == 0 {
		return "（暂无角色造型库）"
	}
	return sb.String()
}

func matchCharactersAndLooks(cards []domain.CharacterCard, names, lookNames []string, fallback string) ([]string, []string, []string) {
	charIDs, _ := matchCharacters(cards, names, fallback)
	lookIDs := make([]string, 0)
	lookPrompts := make([]string, 0)
	seenLook := make(map[string]bool)

	for _, ln := range lookNames {
		lnk := normalizeKey(ln)
		if lnk == "" {
			continue
		}
		for _, c := range cards {
			for _, lk := range c.Looks {
				if !seenLook[lk.ID] && (normalizeKey(lk.Name) == lnk || strings.Contains(normalizeKey(lk.Name), lnk)) {
					seenLook[lk.ID] = true
					lookIDs = append(lookIDs, lk.ID)
					if strings.TrimSpace(lk.VisualPrompt) != "" {
						lookPrompts = append(lookPrompts, c.Name+"("+lk.Name+"): "+strings.TrimSpace(lk.VisualPrompt))
					}
				}
			}
		}
	}
	return charIDs, lookIDs, lookPrompts
}
