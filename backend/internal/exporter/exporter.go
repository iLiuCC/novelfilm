// Package exporter 提供 NovelFilm 的多格式影视导出能力：
// 标准 Markdown 剧本、JSON 分镜包、Excel 友好 UTF-8 BOM CSV 分镜表、
// AI 提示词合集包与剪辑时间轴 Timeline JSON。
//
// 本包严格只依赖 Go 标准库，零外部依赖。
package exporter

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"novelfilm/internal/domain"
)

// ExportResult 是一次导出的产物：建议文件名、MIME 类型与原始字节内容。
type ExportResult struct {
	FileName    string
	ContentType string
	Data        []byte
}

// 常用 MIME 类型常量，便于 server 层直接写入 Content-Type 响应头。
const (
	ContentTypeMarkdown = "text/markdown; charset=utf-8"
	ContentTypeJSON     = "application/json; charset=utf-8"
	ContentTypeCSV      = "text/csv; charset=utf-8"
	ContentTypeText     = "text/plain; charset=utf-8"
)

// utf8BOM 是 Excel 识别 UTF-8 编码 CSV 所需的字节序标记。
var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// 导出格式标识，与 REST API `?format=` 参数保持一致。
const (
	FormatScriptMarkdown = "script_md"
	FormatStoryboardJSON = "storyboard_json"
	FormatStoryboardCSV  = "storyboard_csv"
	FormatPromptsText    = "prompts_txt"
	FormatTimelineJSON   = "timeline_json"
)

// ---------------------------------------------------------------------------
// 1. Markdown 剧本
// ---------------------------------------------------------------------------

// ExportScriptMarkdown 生成专业影视项目 Markdown 剧本，包含项目元数据、
// 世界观与视觉风格、主要人物表、场景表、逐集标准格式剧本与场次对白。
func ExportScriptMarkdown(proj domain.Project, bible domain.StoryBible, episodes []domain.Episode) ExportResult {
	var b strings.Builder

	title := fallback(proj.Title, "未命名项目")
	b.WriteString("# " + title + " · 影视改编剧本\n\n")

	// --- 项目元数据 ---
	b.WriteString("## 一、项目信息\n\n")
	b.WriteString("| 项目 | 内容 |\n| --- | --- |\n")
	writeMetaRow(&b, "片名", title)
	writeMetaRow(&b, "原著作者", proj.Author)
	writeMetaRow(&b, "题材类型", proj.Genre)
	writeMetaRow(&b, "视觉风格", proj.VisualStyle)
	writeMetaRow(&b, "画幅比例", proj.AspectRatio)
	writeMetaRow(&b, "章节数", strconv.Itoa(proj.ChapterCount))
	writeMetaRow(&b, "分集数", strconv.Itoa(len(episodes)))
	writeMetaRow(&b, "分镜数", strconv.Itoa(proj.ShotCount))
	writeMetaRow(&b, "导出时间", time.Now().Format("2006-01-02 15:04:05"))
	b.WriteString("\n")
	if s := strings.TrimSpace(proj.Synopsis); s != "" {
		b.WriteString("**故事梗概**\n\n" + s + "\n\n")
	}

	// --- 世界观与视觉风格 ---
	b.WriteString("## 二、世界观与视觉风格\n\n")
	if w := strings.TrimSpace(bible.Worldview); w != "" {
		b.WriteString("### 世界观设定\n\n" + w + "\n\n")
	} else {
		b.WriteString("### 世界观设定\n\n_（尚未填写）_\n\n")
	}
	if t := strings.TrimSpace(bible.ToneAndStyle); t != "" {
		b.WriteString("### 基调与风格\n\n" + t + "\n\n")
	}
	if v := strings.TrimSpace(proj.VisualStyle); v != "" {
		b.WriteString("### 视觉风格\n\n" + v + "\n\n")
	}

	// --- 主要人物表 ---
	b.WriteString("## 三、主要人物表\n\n")
	if len(bible.Characters) == 0 {
		b.WriteString("_（尚未抽取人物设定）_\n\n")
	} else {
		b.WriteString("| 姓名 | 定位 | 年龄 | 性别 | 性格 | 外貌 | 服装 | 视觉一致性 Prompt |\n")
		b.WriteString("| --- | --- | --- | --- | --- | --- | --- | --- |\n")
		for _, c := range bible.Characters {
			b.WriteString("| " + mdCell(c.Name) +
				" | " + mdCell(roleLabel(c.Role)) +
				" | " + mdCell(c.Age) +
				" | " + mdCell(c.Gender) +
				" | " + mdCell(c.Personality) +
				" | " + mdCell(c.Appearance) +
				" | " + mdCell(c.Costume) +
				" | " + mdCell(c.VisualPrompt) + " |\n")
		}
		b.WriteString("\n")
		for _, c := range bible.Characters {
			if strings.TrimSpace(c.Background) == "" && len(c.Aliases) == 0 {
				continue
			}
			b.WriteString("- **" + fallback(c.Name, "未命名角色") + "**")
			if len(c.Aliases) > 0 {
				b.WriteString("（别名：" + strings.Join(c.Aliases, "、") + "）")
			}
			if bg := strings.TrimSpace(c.Background); bg != "" {
				b.WriteString("：" + bg)
			}
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}

	// --- 场景表 ---
	b.WriteString("## 四、场景表\n\n")
	if len(bible.Locations) == 0 {
		b.WriteString("_（尚未抽取场景设定）_\n\n")
	} else {
		b.WriteString("| 场景 | 类别 | 氛围 | 光线 | 描述 | 视觉参考 Prompt |\n")
		b.WriteString("| --- | --- | --- | --- | --- | --- |\n")
		for _, l := range bible.Locations {
			b.WriteString("| " + mdCell(l.Name) +
				" | " + mdCell(categoryLabel(l.Category)) +
				" | " + mdCell(l.Atmosphere) +
				" | " + mdCell(l.Lighting) +
				" | " + mdCell(l.Description) +
				" | " + mdCell(l.VisualPrompt) + " |\n")
		}
		b.WriteString("\n")
	}

	// --- 道具表（可选） ---
	if len(bible.Props) > 0 {
		b.WriteString("## 五、关键道具表\n\n")
		b.WriteString("| 道具 | 归属 | 描述 | 视觉参考 Prompt |\n| --- | --- | --- | --- |\n")
		for _, p := range bible.Props {
			b.WriteString("| " + mdCell(p.Name) +
				" | " + mdCell(p.Owner) +
				" | " + mdCell(p.Description) +
				" | " + mdCell(p.VisualPrompt) + " |\n")
		}
		b.WriteString("\n")
	}

	// --- 逐集剧本 ---
	b.WriteString("## 六、分集剧本\n\n")
	if len(episodes) == 0 {
		b.WriteString("_（尚未生成分集剧本）_\n\n")
	}

	eps := sortedEpisodes(episodes)
	for _, ep := range eps {
		b.WriteString(fmt.Sprintf("### 第 %d 集 · %s\n\n", ep.Number, fallback(ep.Title, "未命名")))
		if lg := strings.TrimSpace(ep.Logline); lg != "" {
			b.WriteString("> **一句话梗概**：" + lg + "\n\n")
		}
		meta := []string{}
		if ep.TargetDuration > 0 {
			meta = append(meta, fmt.Sprintf("目标时长 %d 秒", ep.TargetDuration))
		}
		if st := strings.TrimSpace(ep.Status); st != "" {
			meta = append(meta, "状态："+statusLabel(st))
		}
		if len(meta) > 0 {
			b.WriteString("_" + strings.Join(meta, " · ") + "_\n\n")
		}

		if len(ep.Scenes) > 0 {
			for _, sc := range ep.Scenes {
				writeScene(&b, sc)
			}
		} else if md := strings.TrimSpace(ep.ScriptMarkdown); md != "" {
			b.WriteString(md + "\n\n")
		} else {
			b.WriteString("_（本集暂无剧本内容）_\n\n")
		}

		if len(ep.ReviewNotes) > 0 {
			b.WriteString("#### 一致性审稿意见\n\n")
			for _, note := range ep.ReviewNotes {
				b.WriteString(fmt.Sprintf("- **[%s/%s]** %s",
					severityLabel(note.Severity), note.Category, note.Description))
				if s := strings.TrimSpace(note.Suggestion); s != "" {
					b.WriteString(" → 建议：" + s)
				}
				b.WriteString("\n")
			}
			b.WriteString("\n")
		}
		if rs := strings.TrimSpace(ep.ReviewSummary); rs != "" {
			b.WriteString("**审稿小结**：" + rs + "\n\n")
		}
		b.WriteString("---\n\n")
	}

	return ExportResult{
		FileName:    slugify(proj.Title) + "_script.md",
		ContentType: ContentTypeMarkdown,
		Data:        []byte(b.String()),
	}
}

// writeScene 输出单个场次的标准剧本格式（场标题 / 动作 / 对白 / 音效）。
func writeScene(b *strings.Builder, sc domain.ScriptScene) {
	heading := strings.TrimSpace(sc.Heading)
	if heading == "" {
		heading = fmt.Sprintf("第%d场", sc.SceneNo)
		if loc := strings.TrimSpace(sc.Location); loc != "" {
			heading += " " + loc
		}
	}
	b.WriteString("#### " + heading + "\n\n")

	if len(sc.Characters) > 0 {
		b.WriteString("**出场人物**：" + strings.Join(sc.Characters, "、") + "\n\n")
	}
	if act := strings.TrimSpace(sc.Action); act != "" {
		b.WriteString(act + "\n\n")
	}
	for _, d := range sc.Dialogues {
		name := fallback(d.Character, "画外音")
		if em := strings.TrimSpace(d.Emotion); em != "" {
			name += "（" + em + "）"
		}
		b.WriteString("**" + name + "**：" + strings.TrimSpace(d.Line) + "\n\n")
	}
	if sfx := strings.TrimSpace(sc.SoundNotes); sfx != "" {
		b.WriteString("> 音效：" + sfx + "\n\n")
	}
}

// ---------------------------------------------------------------------------
// 2. JSON 分镜包
// ---------------------------------------------------------------------------

// storyboardPackage 是 JSON 分镜包的顶层结构。
type storyboardPackage struct {
	Project    storyboardProject    `json:"project"`
	Episodes   []storyboardEpisode  `json:"episodes"`
	Shots      []storyboardShot     `json:"shots"`
	Statistics storyboardStatistics `json:"statistics"`
	ExportedAt string               `json:"exported_at"`
}

type storyboardProject struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Author      string `json:"author,omitempty"`
	Genre       string `json:"genre,omitempty"`
	VisualStyle string `json:"visual_style,omitempty"`
	AspectRatio string `json:"aspect_ratio,omitempty"`
	Synopsis    string `json:"synopsis,omitempty"`
}

type storyboardEpisode struct {
	ID             string `json:"id"`
	Number         int    `json:"number"`
	Title          string `json:"title"`
	Logline        string `json:"logline,omitempty"`
	TargetDuration int    `json:"target_duration_sec,omitempty"`
	Status         string `json:"status,omitempty"`
	ShotCount      int    `json:"shot_count"`
	TotalDuration  string `json:"total_duration_sec"`
}

type storyboardShot struct {
	ID               string   `json:"id"`
	EpisodeID        string   `json:"episode_id"`
	EpisodeNumber    int      `json:"episode_number"`
	Order            int      `json:"order"`
	ShotCode         string   `json:"shot_code"`
	SceneHeading     string   `json:"scene_heading"`
	ShotSize         string   `json:"shot_size"`
	CameraAngle      string   `json:"camera_angle"`
	CameraMovement   string   `json:"camera_movement"`
	DurationSec      float64  `json:"duration_sec"`
	VisualDesc       string   `json:"visual_desc"`
	CharacterIDs     []string `json:"character_ids"`
	LocationID       string   `json:"location_id,omitempty"`
	Dialogue         string   `json:"dialogue,omitempty"`
	Voiceover        string   `json:"voiceover,omitempty"`
	AudioSFX         string   `json:"audio_sfx,omitempty"`
	ImagePrompt      string   `json:"image_prompt"`
	NegativePrompt   string   `json:"negative_prompt,omitempty"`
	VideoPrompt      string   `json:"video_prompt"`
	SelectedImageURL string   `json:"selected_image_url,omitempty"`
	VideoURL         string   `json:"video_url,omitempty"`
	AudioURL         string   `json:"audio_url,omitempty"`
	Status           string   `json:"status"`
}

type storyboardStatistics struct {
	EpisodeCount  int     `json:"episode_count"`
	ShotCount     int     `json:"shot_count"`
	TotalDuration float64 `json:"total_duration_sec"`
}

// ExportStoryboardJSON 输出结构化美化缩进的 JSON 分镜包。
func ExportStoryboardJSON(proj domain.Project, episodes []domain.Episode, shots []domain.Shot) ExportResult {
	eps := sortedEpisodes(episodes)
	ordered := sortedShots(shots)

	epNumbers := make(map[string]int, len(eps))
	epList := make([]storyboardEpisode, 0, len(eps))
	for _, ep := range eps {
		epNumbers[ep.ID] = ep.Number
		epList = append(epList, storyboardEpisode{
			ID:             ep.ID,
			Number:         ep.Number,
			Title:          ep.Title,
			Logline:        ep.Logline,
			TargetDuration: ep.TargetDuration,
			Status:         ep.Status,
			ShotCount:      countShotsOfEpisode(ordered, ep.ID),
			TotalDuration:  formatSeconds(sumDurationOfEpisode(ordered, ep.ID)),
		})
	}

	shotList := make([]storyboardShot, 0, len(ordered))
	total := 0.0
	for _, s := range ordered {
		total += s.DurationSec
		chars := s.CharacterIDs
		if chars == nil {
			chars = []string{}
		}
		shotList = append(shotList, storyboardShot{
			ID:               s.ID,
			EpisodeID:        s.EpisodeID,
			EpisodeNumber:    epNumbers[s.EpisodeID],
			Order:            s.Order,
			ShotCode:         s.ShotCode,
			SceneHeading:     s.SceneHeading,
			ShotSize:         s.ShotSize,
			CameraAngle:      s.CameraAngle,
			CameraMovement:   s.CameraMovement,
			DurationSec:      s.DurationSec,
			VisualDesc:       s.VisualDesc,
			CharacterIDs:     chars,
			LocationID:       s.LocationID,
			Dialogue:         s.Dialogue,
			Voiceover:        s.Voiceover,
			AudioSFX:         s.AudioSFX,
			ImagePrompt:      s.ImagePrompt,
			NegativePrompt:   s.NegativePrompt,
			VideoPrompt:      s.VideoPrompt,
			SelectedImageURL: s.SelectedImageURL,
			VideoURL:         s.VideoURL,
			AudioURL:         s.AudioURL,
			Status:           s.Status,
		})
	}

	pkg := storyboardPackage{
		Project: storyboardProject{
			ID:          proj.ID,
			Title:       proj.Title,
			Author:      proj.Author,
			Genre:       proj.Genre,
			VisualStyle: proj.VisualStyle,
			AspectRatio: proj.AspectRatio,
			Synopsis:    proj.Synopsis,
		},
		Episodes: epList,
		Shots:    shotList,
		Statistics: storyboardStatistics{
			EpisodeCount:  len(epList),
			ShotCount:     len(shotList),
			TotalDuration: roundSeconds(total),
		},
		ExportedAt: time.Now().Format(time.RFC3339),
	}

	return ExportResult{
		FileName:    slugify(fallback(proj.Title, "project")) + "_storyboard.json",
		ContentType: ContentTypeJSON,
		Data:        marshalPretty(pkg),
	}
}

// ---------------------------------------------------------------------------
// 3. CSV 分镜表（UTF-8 BOM，Excel 友好）
// ---------------------------------------------------------------------------

// storyboardCSVHeader 是 CSV 分镜表的表头列定义。
var storyboardCSVHeader = []string{
	"集号/集名", "镜号", "场次", "景别", "视角", "运镜", "时长(秒)",
	"画面描述", "台词/旁白", "音效", "生图Prompt", "视频Prompt", "预览图URL", "状态",
}

// ExportStoryboardCSV 输出带 UTF-8 BOM 的 Excel 友好 CSV 分镜表。
func ExportStoryboardCSV(proj domain.Project, episodes []domain.Episode, shots []domain.Shot) ExportResult {
	eps := sortedEpisodes(episodes)
	ordered := sortedShots(shots)

	epLabels := make(map[string]string, len(eps))
	for _, ep := range eps {
		epLabels[ep.ID] = fmt.Sprintf("第%d集 %s", ep.Number, fallback(ep.Title, "未命名"))
	}

	var buf bytes.Buffer
	buf.Write(utf8BOM)

	w := csv.NewWriter(&buf)
	w.UseCRLF = true
	_ = w.Write(storyboardCSVHeader)

	for _, s := range ordered {
		label := epLabels[s.EpisodeID]
		if label == "" {
			label = s.EpisodeID
		}
		row := []string{
			label,
			s.ShotCode,
			s.SceneHeading,
			s.ShotSize,
			s.CameraAngle,
			s.CameraMovement,
			formatSeconds(s.DurationSec),
			s.VisualDesc,
			joinDialogue(s.Dialogue, s.Voiceover),
			s.AudioSFX,
			s.ImagePrompt,
			s.VideoPrompt,
			s.SelectedImageURL,
			statusLabel(s.Status),
		}
		_ = w.Write(row)
	}
	w.Flush()

	return ExportResult{
		FileName:    slugify(fallback(proj.Title, "project")) + "_storyboard.csv",
		ContentType: ContentTypeCSV,
		Data:        buf.Bytes(),
	}
}

// joinDialogue 合并台词与旁白为单列，便于 Excel 阅读。
func joinDialogue(dialogue, voiceover string) string {
	parts := make([]string, 0, 2)
	if d := strings.TrimSpace(dialogue); d != "" {
		parts = append(parts, "台词："+d)
	}
	if v := strings.TrimSpace(voiceover); v != "" {
		parts = append(parts, "旁白："+v)
	}
	return strings.Join(parts, " / ")
}

// ---------------------------------------------------------------------------
// 4. AI 提示词合集
// ---------------------------------------------------------------------------

// ExportPromptsText 汇总角色一致性 Prompt、场景参考 Prompt 与全部镜头的
// 生图 / 图生视频 Prompt 清单。
func ExportPromptsText(proj domain.Project, bible domain.StoryBible, shots []domain.Shot) ExportResult {
	var b strings.Builder
	title := fallback(proj.Title, "未命名项目")

	b.WriteString("============================================================\n")
	b.WriteString("NovelFilm AI 提示词合集包\n")
	b.WriteString("项目：" + title + "\n")
	if v := strings.TrimSpace(proj.VisualStyle); v != "" {
		b.WriteString("视觉风格：" + v + "\n")
	}
	if a := strings.TrimSpace(proj.AspectRatio); a != "" {
		b.WriteString("画幅比例：" + a + "\n")
	}
	b.WriteString("导出时间：" + time.Now().Format("2006-01-02 15:04:05") + "\n")
	b.WriteString("============================================================\n\n")

	// --- 角色一致性 Prompt ---
	b.WriteString("【一、角色一致性 Prompt】\n\n")
	if len(bible.Characters) == 0 {
		b.WriteString("（暂无角色设定）\n\n")
	}
	for i, c := range bible.Characters {
		b.WriteString(fmt.Sprintf("%d. %s", i+1, fallback(c.Name, "未命名角色")))
		if r := roleLabel(c.Role); r != "" {
			b.WriteString("（" + r + "）")
		}
		b.WriteString("\n")
		if ap := strings.TrimSpace(c.Appearance); ap != "" {
			b.WriteString("   外貌：" + ap + "\n")
		}
		if cs := strings.TrimSpace(c.Costume); cs != "" {
			b.WriteString("   服装：" + cs + "\n")
		}
		if vp := strings.TrimSpace(c.VisualPrompt); vp != "" {
			b.WriteString("   Prompt：" + vp + "\n")
		}
		if v := strings.TrimSpace(c.VoiceProfile); v != "" {
			b.WriteString("   声音：" + v + "\n")
		}
		b.WriteString("\n")
	}

	// --- 场景参考 Prompt ---
	b.WriteString("【二、场景参考 Prompt】\n\n")
	if len(bible.Locations) == 0 {
		b.WriteString("（暂无场景设定）\n\n")
	}
	for i, l := range bible.Locations {
		b.WriteString(fmt.Sprintf("%d. %s", i+1, fallback(l.Name, "未命名场景")))
		if cat := categoryLabel(l.Category); cat != "" {
			b.WriteString("（" + cat + "）")
		}
		b.WriteString("\n")
		if at := strings.TrimSpace(l.Atmosphere); at != "" {
			b.WriteString("   氛围：" + at + "\n")
		}
		if li := strings.TrimSpace(l.Lighting); li != "" {
			b.WriteString("   光线：" + li + "\n")
		}
		if vp := strings.TrimSpace(l.VisualPrompt); vp != "" {
			b.WriteString("   Prompt：" + vp + "\n")
		}
		b.WriteString("\n")
	}

	// --- 道具参考 Prompt（可选） ---
	if len(bible.Props) > 0 {
		b.WriteString("【三、道具参考 Prompt】\n\n")
		for i, p := range bible.Props {
			b.WriteString(fmt.Sprintf("%d. %s\n", i+1, fallback(p.Name, "未命名道具")))
			if vp := strings.TrimSpace(p.VisualPrompt); vp != "" {
				b.WriteString("   Prompt：" + vp + "\n")
			}
			b.WriteString("\n")
		}
	}

	// --- 镜头 Prompt 清单 ---
	b.WriteString("【四、镜头生图 / 图生视频 Prompt 清单】\n\n")
	ordered := sortedShots(shots)
	if len(ordered) == 0 {
		b.WriteString("（暂无分镜）\n")
	}
	for _, s := range ordered {
		code := fallback(s.ShotCode, fmt.Sprintf("#%d", s.Order))
		b.WriteString("------------------------------------------------------------\n")
		b.WriteString(fmt.Sprintf("[%s] %s | %s | %s | %s | %s\n",
			code,
			fallback(s.SceneHeading, "未标注场次"),
			fallback(s.ShotSize, "-"),
			fallback(s.CameraAngle, "-"),
			fallback(s.CameraMovement, "-"),
			formatSeconds(s.DurationSec)+"s"))
		if vd := strings.TrimSpace(s.VisualDesc); vd != "" {
			b.WriteString("画面：" + vd + "\n")
		}
		b.WriteString("生图 Prompt：" + strings.TrimSpace(s.ImagePrompt) + "\n")
		if np := strings.TrimSpace(s.NegativePrompt); np != "" {
			b.WriteString("负向 Prompt：" + np + "\n")
		}
		b.WriteString("图生视频 Prompt：" + strings.TrimSpace(s.VideoPrompt) + "\n")
		if d := strings.TrimSpace(s.Dialogue); d != "" {
			b.WriteString("台词：" + d + "\n")
		}
		if v := strings.TrimSpace(s.Voiceover); v != "" {
			b.WriteString("旁白：" + v + "\n")
		}
		if sfx := strings.TrimSpace(s.AudioSFX); sfx != "" {
			b.WriteString("音效：" + sfx + "\n")
		}
		b.WriteString("\n")
	}

	return ExportResult{
		FileName:    slugify(title) + "_prompts.txt",
		ContentType: ContentTypeText,
		Data:        []byte(b.String()),
	}
}

// ---------------------------------------------------------------------------
// 5. 剪辑时间轴 Timeline JSON
// ---------------------------------------------------------------------------

// timelineDocument 是剪辑时间轴 JSON 的顶层结构。
type timelineDocument struct {
	Project     timelineProject  `json:"project"`
	FPS         int              `json:"fps"`
	TotalSec    float64          `json:"total_duration_sec"`
	TotalTC     string           `json:"total_duration_tc"`
	VideoTrack  []timelineClip   `json:"video_track"`
	AudioTrack  []timelineClip   `json:"audio_track"`
	SubtitleTrk []timelineSub    `json:"subtitle_track"`
	ExportedAt  string           `json:"exported_at"`
}

type timelineProject struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	AspectRatio string `json:"aspect_ratio,omitempty"`
	VisualStyle string `json:"visual_style,omitempty"`
}

// timelineClip 是视频/音频轨道上的一个片段。
type timelineClip struct {
	Index       int     `json:"index"`
	EpisodeID   string  `json:"episode_id,omitempty"`
	EpisodeNo   int     `json:"episode_number,omitempty"`
	ShotID      string  `json:"shot_id"`
	ShotCode    string  `json:"shot_code"`
	Scene       string  `json:"scene_heading,omitempty"`
	StartSec    float64 `json:"start_sec"`
	EndSec      float64 `json:"end_sec"`
	DurationSec float64 `json:"duration_sec"`
	StartTC     string  `json:"start_tc"`
	EndTC       string  `json:"end_tc"`
	SourceURL   string  `json:"source_url,omitempty"`
	ImageURL    string  `json:"image_url,omitempty"`
	Transition  string  `json:"transition,omitempty"`
	Status      string  `json:"status,omitempty"`
}

// timelineSub 是字幕轨道上的一条字幕。
type timelineSub struct {
	Index    int     `json:"index"`
	ShotCode string  `json:"shot_code"`
	StartSec float64 `json:"start_sec"`
	EndSec   float64 `json:"end_sec"`
	StartTC  string  `json:"start_tc"`
	EndTC    string  `json:"end_tc"`
	Text     string  `json:"text"`
	Kind     string  `json:"kind"` // dialogue | voiceover
}

// ExportTimelineJSON 按镜头顺序累计计算 start_sec / end_sec / start_tc / end_tc
// （HH:MM:SS.mmm），输出可供剪辑软件与后续 FFmpeg 合成参考的时间轴轨道 JSON。
func ExportTimelineJSON(proj domain.Project, episodes []domain.Episode, shots []domain.Shot) ExportResult {
	eps := sortedEpisodes(episodes)
	ordered := sortedShots(shots)

	epNumbers := make(map[string]int, len(eps))
	for _, ep := range eps {
		epNumbers[ep.ID] = ep.Number
	}

	videoTrack := make([]timelineClip, 0, len(ordered))
	audioTrack := make([]timelineClip, 0, len(ordered))
	subtitleTrack := make([]timelineSub, 0, len(ordered))

	cursor := 0.0
	for i, s := range ordered {
		dur := s.DurationSec
		if dur < 0 {
			dur = 0
		}
		start := cursor
		end := cursor + dur
		cursor = end

		startTC := formatTimecode(start)
		endTC := formatTimecode(end)

		videoTrack = append(videoTrack, timelineClip{
			Index:       i + 1,
			EpisodeID:   s.EpisodeID,
			EpisodeNo:   epNumbers[s.EpisodeID],
			ShotID:      s.ID,
			ShotCode:    s.ShotCode,
			Scene:       s.SceneHeading,
			StartSec:    roundSeconds(start),
			EndSec:      roundSeconds(end),
			DurationSec: roundSeconds(dur),
			StartTC:     startTC,
			EndTC:       endTC,
			SourceURL:   firstNonEmpty(s.VideoURL, s.SelectedImageURL),
			ImageURL:    s.SelectedImageURL,
			Transition:  transitionFor(s.CameraMovement),
			Status:      s.Status,
		})

		if hasAudio(s) {
			audioTrack = append(audioTrack, timelineClip{
				Index:       len(audioTrack) + 1,
				EpisodeID:   s.EpisodeID,
				EpisodeNo:   epNumbers[s.EpisodeID],
				ShotID:      s.ID,
				ShotCode:    s.ShotCode,
				Scene:       s.SceneHeading,
				StartSec:    roundSeconds(start),
				EndSec:      roundSeconds(end),
				DurationSec: roundSeconds(dur),
				StartTC:     startTC,
				EndTC:       endTC,
				SourceURL:   s.AudioURL,
				Status:      s.Status,
			})
		}

		if d := strings.TrimSpace(s.Dialogue); d != "" {
			subtitleTrack = append(subtitleTrack, timelineSub{
				Index:    len(subtitleTrack) + 1,
				ShotCode: s.ShotCode,
				StartSec: roundSeconds(start),
				EndSec:   roundSeconds(end),
				StartTC:  startTC,
				EndTC:    endTC,
				Text:     d,
				Kind:     "dialogue",
			})
		}
		if v := strings.TrimSpace(s.Voiceover); v != "" {
			subtitleTrack = append(subtitleTrack, timelineSub{
				Index:    len(subtitleTrack) + 1,
				ShotCode: s.ShotCode,
				StartSec: roundSeconds(start),
				EndSec:   roundSeconds(end),
				StartTC:  startTC,
				EndTC:    endTC,
				Text:     v,
				Kind:     "voiceover",
			})
		}
	}

	doc := timelineDocument{
		Project: timelineProject{
			ID:          proj.ID,
			Title:       proj.Title,
			AspectRatio: proj.AspectRatio,
			VisualStyle: proj.VisualStyle,
		},
		FPS:         24,
		TotalSec:    roundSeconds(cursor),
		TotalTC:     formatTimecode(cursor),
		VideoTrack:  videoTrack,
		AudioTrack:  audioTrack,
		SubtitleTrk: subtitleTrack,
		ExportedAt:  time.Now().Format(time.RFC3339),
	}

	return ExportResult{
		FileName:    slugify(fallback(proj.Title, "project")) + "_timeline.json",
		ContentType: ContentTypeJSON,
		Data:        marshalPretty(doc),
	}
}

// hasAudio 判断镜头是否包含需要进入音频轨道的素材。
func hasAudio(s domain.Shot) bool {
	return strings.TrimSpace(s.AudioURL) != "" ||
		strings.TrimSpace(s.Dialogue) != "" ||
		strings.TrimSpace(s.Voiceover) != "" ||
		strings.TrimSpace(s.AudioSFX) != ""
}

// transitionFor 依据运镜给出剪辑转场建议。
func transitionFor(movement string) string {
	switch strings.TrimSpace(movement) {
	case "推镜", "拉镜":
		return "zoom"
	case "摇镜", "跟拍", "环绕":
		return "pan"
	case "固定":
		return "cut"
	default:
		return "cut"
	}
}

// ---------------------------------------------------------------------------
// 通用辅助函数
// ---------------------------------------------------------------------------

// formatTimecode 将秒数格式化为 HH:MM:SS.mmm。
func formatTimecode(sec float64) string {
	if sec < 0 {
		sec = 0
	}
	totalMs := int64(sec*1000 + 0.5)
	ms := totalMs % 1000
	totalSec := totalMs / 1000
	s := totalSec % 60
	totalMin := totalSec / 60
	m := totalMin % 60
	h := totalMin / 60
	return fmt.Sprintf("%02d:%02d:%02d.%03d", h, m, s, ms)
}

// formatSeconds 以最多两位小数输出秒数，避免 CSV 中出现科学计数法。
func formatSeconds(sec float64) string {
	return strconv.FormatFloat(roundSeconds(sec), 'f', -1, 64)
}

// roundSeconds 将秒数四舍五入到毫秒精度。
func roundSeconds(sec float64) float64 {
	return float64(int64(sec*1000+0.5)) / 1000
}

// sortedEpisodes 返回按集号升序排列的分集副本。
func sortedEpisodes(episodes []domain.Episode) []domain.Episode {
	out := make([]domain.Episode, len(episodes))
	copy(out, episodes)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Number != out[j].Number {
			return out[i].Number < out[j].Number
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// sortedShots 返回按集号、镜头顺序升序排列的镜头副本。
func sortedShots(shots []domain.Shot) []domain.Shot {
	out := make([]domain.Shot, len(shots))
	copy(out, shots)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].EpisodeID != out[j].EpisodeID {
			return out[i].EpisodeID < out[j].EpisodeID
		}
		if out[i].Order != out[j].Order {
			return out[i].Order < out[j].Order
		}
		return out[i].ShotCode < out[j].ShotCode
	})
	return out
}

func countShotsOfEpisode(shots []domain.Shot, episodeID string) int {
	n := 0
	for _, s := range shots {
		if s.EpisodeID == episodeID {
			n++
		}
	}
	return n
}

func sumDurationOfEpisode(shots []domain.Shot, episodeID string) float64 {
	total := 0.0
	for _, s := range shots {
		if s.EpisodeID == episodeID {
			total += s.DurationSec
		}
	}
	return total
}

// marshalPretty 输出带缩进的 JSON，失败时回退为空对象。
func marshalPretty(v any) []byte {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return []byte("{}")
	}
	return append(data, '\n')
}

// mdCell 转义 Markdown 表格单元格中的竖线与换行。
func mdCell(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "-"
	}
	s = strings.ReplaceAll(s, "|", "\\|")
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return s
}

// writeMetaRow 写入一行项目元数据（空值跳过）。
func writeMetaRow(b *strings.Builder, key, value string) {
	v := strings.TrimSpace(value)
	if v == "" {
		return
	}
	b.WriteString("| " + key + " | " + mdCell(v) + " |\n")
}

func fallback(v, def string) string {
	if s := strings.TrimSpace(v); s != "" {
		return s
	}
	return def
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func roleLabel(role string) string {
	switch strings.TrimSpace(role) {
	case "protagonist":
		return "主角"
	case "antagonist":
		return "反派"
	case "supporting":
		return "配角"
	default:
		return strings.TrimSpace(role)
	}
}

func categoryLabel(cat string) string {
	switch strings.TrimSpace(cat) {
	case "interior":
		return "内景"
	case "exterior":
		return "外景"
	case "mixed":
		return "内外景"
	default:
		return strings.TrimSpace(cat)
	}
}

func statusLabel(status string) string {
	switch strings.TrimSpace(status) {
	case "draft":
		return "草稿"
	case "reviewed":
		return "已审稿"
	case "approved":
		return "已定稿"
	case "rendering":
		return "生成中"
	case "ready":
		return "已就绪"
	case "failed":
		return "失败"
	default:
		return strings.TrimSpace(status)
	}
}

func severityLabel(sev string) string {
	switch strings.TrimSpace(sev) {
	case "high":
		return "高"
	case "medium":
		return "中"
	case "low":
		return "低"
	default:
		return strings.TrimSpace(sev)
	}
}

// slugify 生成安全的文件名片段：保留中英文数字与连字符，其余替换为下划线。
func slugify(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "novelfilm"
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r >= 0x4E00 && r <= 0x9FFF:
			b.WriteRune(r)
		case r == '-' || r == '_':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	out := strings.Trim(b.String(), "_-")
	if out == "" {
		return "novelfilm"
	}
	return out
}
