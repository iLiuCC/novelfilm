package exporter

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"strings"
	"testing"

	"novelfilm/internal/domain"
)

// ---------------------------------------------------------------------------
// 测试夹具
// ---------------------------------------------------------------------------

func testProject() domain.Project {
	return domain.Project{
		ID:             "proj-1",
		Title:          "长夜将明",
		Author:         "林墨",
		Genre:          "悬疑 / 年代",
		VisualStyle:    "冷调胶片质感，低饱和青灰，颗粒感 35mm",
		AspectRatio:    "2.39:1",
		Synopsis:       "民国年间，一名落魄账房在茶馆里发现了一本记满死期的账簿。",
		ChapterCount:   3,
		CharacterCount: 2,
		LocationCount:  2,
		EpisodeCount:   2,
		ShotCount:      4,
	}
}

func testBible() domain.StoryBible {
	return domain.StoryBible{
		ProjectID:    "proj-1",
		Worldview:    "民国二十年的江南小城，梅雨连绵，人心浮动。",
		ToneAndStyle: "克制、压抑、暗流涌动",
		Characters: []domain.CharacterCard{
			{
				ID:           "char-1",
				Name:         "沈砚",
				Aliases:      []string{"老沈", "账房先生"},
				Role:         "protagonist",
				Age:          "三十余岁",
				Gender:       "男",
				Personality:  "沉默寡言，心思缜密",
				Background:   "曾是钱庄账房，因一场大火流落街头。",
				Appearance:   "清瘦，左眉有一道旧疤，眼神锐利",
				Costume:      "洗得发白的藏青长衫",
				VisualPrompt: "民国男子，清瘦，左眉旧疤，藏青长衫，冷调胶片",
				VoiceProfile: "低沉沙哑",
				Locked:       true,
			},
			{
				ID:           "char-2",
				Name:         "白露",
				Role:         "supporting",
				Age:          "二十出头",
				Gender:       "女",
				Personality:  "外柔内刚",
				Appearance:   "齐耳短发，素色旗袍",
				VisualPrompt: "民国女子，齐耳短发，素色旗袍，冷调胶片",
			},
		},
		Locations: []domain.LocationCard{
			{
				ID:           "loc-1",
				Name:         "破旧茶馆",
				Category:     "interior",
				Atmosphere:   "潮湿、昏暗、木头发霉的气味",
				Lighting:     "昏黄吊灯，窗外雨光",
				Description:  "临街的两层木结构茶馆，桌椅斑驳。",
				VisualPrompt: "民国茶馆内景，昏黄吊灯，雨夜，木桌斑驳",
			},
			{
				ID:           "loc-2",
				Name:         "雨夜长街",
				Category:     "exterior",
				Atmosphere:   "空旷、湿冷",
				Lighting:     "路灯昏黄，地面积水反光",
				VisualPrompt: "民国雨夜长街，路灯昏黄，积水反光",
			},
		},
		Props: []domain.PropCard{
			{
				ID:           "prop-1",
				Name:         "死期账簿",
				Owner:        "沈砚",
				Description:  "线装蓝布封皮账簿，内页记满人名与日期。",
				VisualPrompt: "线装蓝布封皮账簿，泛黄内页，特写",
			},
		},
	}
}

func testEpisodes() []domain.Episode {
	return []domain.Episode{
		{
			ID:             "ep-2",
			ProjectID:      "proj-1",
			Number:         2,
			Title:          "账簿",
			Logline:        "沈砚翻开账簿，看见了自己的名字。",
			TargetDuration: 120,
			Status:         "reviewed",
			Scenes: []domain.ScriptScene{
				{
					SceneNo:    1,
					Heading:    "第1场 内景 破旧茶馆 夜",
					Location:   "破旧茶馆",
					Characters: []string{"沈砚", "白露"},
					Action:     "雨水顺着屋檐滴落。沈砚在灯下翻开账簿，指尖停在一行字上。",
					Dialogues: []domain.DialogueLine{
						{Character: "白露", Emotion: "轻声", Line: "这上面写的是谁？"},
						{Character: "沈砚", Emotion: "沙哑", Line: "是我。"},
					},
					SoundNotes: "雨声、木门吱呀声",
				},
			},
			ReviewNotes: []domain.ConsistencyIssue{
				{
					Severity:    "high",
					Category:    "prop",
					Description: "账簿封皮颜色与前文不一致",
					Suggestion:  "统一为蓝布封皮",
				},
			},
			ReviewSummary: "整体连贯，需修正道具细节。",
		},
		{
			ID:             "ep-1",
			ProjectID:      "proj-1",
			Number:         1,
			Title:          "雨夜来客",
			Logline:        "一个雨夜，陌生人推开了茶馆的门。",
			TargetDuration: 90,
			Status:         "approved",
			ScriptMarkdown: "## 第1场 内景 破旧茶馆 夜\n\n雨声敲打着窗棂。",
		},
	}
}

func testShots() []domain.Shot {
	return []domain.Shot{
		{
			ID:               "shot-3",
			ProjectID:        "proj-1",
			EpisodeID:        "ep-1",
			Order:            2,
			ShotCode:         "E01-S02",
			SceneHeading:     "第1场 内景 破旧茶馆 夜",
			ShotSize:         "近景",
			CameraAngle:      "过肩",
			CameraMovement:   "推镜",
			DurationSec:      4.5,
			VisualDesc:       "白露侧身站在门边，雨水打湿了肩头。",
			CharacterIDs:     []string{"char-2"},
			LocationID:       "loc-1",
			Dialogue:         "你找谁？",
			AudioSFX:         "雨声",
			ImagePrompt:      "民国女子，齐耳短发，素色旗袍，门边，雨夜",
			NegativePrompt:   "多余手指，畸形",
			VideoPrompt:      "镜头缓慢推近，女子侧身回头",
			SelectedImageURL: "/media/proj-1/e01s02.png",
			Status:           "ready",
		},
		{
			ID:             "shot-1",
			ProjectID:      "proj-1",
			EpisodeID:      "ep-1",
			Order:          1,
			ShotCode:       "E01-S01",
			SceneHeading:   "第1场 内景 破旧茶馆 夜",
			ShotSize:       "大远景",
			CameraAngle:    "俯拍",
			CameraMovement: "固定",
			DurationSec:    3.25,
			VisualDesc:     "雨夜长街，茶馆的灯还亮着。",
			LocationID:     "loc-2",
			Voiceover:      "那年梅雨，下了整整四十天。",
			ImagePrompt:    "民国雨夜长街，路灯昏黄，茶馆灯火",
			VideoPrompt:    "固定机位，雨丝斜落",
			Status:         "draft",
		},
		{
			ID:             "shot-2",
			ProjectID:      "proj-1",
			EpisodeID:      "ep-2",
			Order:          1,
			ShotCode:       "E02-S01",
			SceneHeading:   "第1场 内景 破旧茶馆 夜",
			ShotSize:       "特写",
			CameraAngle:    "平视",
			CameraMovement: "摇镜",
			DurationSec:    2.0,
			VisualDesc:     "账簿内页，一行名字被红笔圈出。",
			CharacterIDs:   []string{"char-1"},
			LocationID:     "loc-1",
			Dialogue:       "是我。",
			AudioSFX:       "翻页声",
			ImagePrompt:    "线装账簿特写，泛黄内页，红笔圈注",
			VideoPrompt:    "镜头自左向右轻摇，停在红圈上",
			VideoURL:       "/media/proj-1/e02s01.mp4",
			AudioURL:       "/media/proj-1/e02s01.wav",
			Status:         "ready",
		},
	}
}

// ---------------------------------------------------------------------------
// 1. ExportScriptMarkdown
// ---------------------------------------------------------------------------

func TestExportScriptMarkdown(t *testing.T) {
	res := ExportScriptMarkdown(testProject(), testBible(), testEpisodes())

	if res.FileName != "长夜将明_script.md" {
		t.Errorf("FileName = %q, want %q", res.FileName, "长夜将明_script.md")
	}
	if res.ContentType != ContentTypeMarkdown {
		t.Errorf("ContentType = %q, want %q", res.ContentType, ContentTypeMarkdown)
	}
	if len(res.Data) == 0 {
		t.Fatal("Data 为空")
	}

	md := string(res.Data)
	mustContain := []string{
		"# 长夜将明 · 影视改编剧本",
		"## 一、项目信息",
		"| 片名 | 长夜将明 |",
		"| 原著作者 | 林墨 |",
		"| 视觉风格 | 冷调胶片质感",
		"| 画幅比例 | 2.39:1 |",
		"**故事梗概**",
		"## 二、世界观与视觉风格",
		"民国二十年的江南小城",
		"克制、压抑、暗流涌动",
		"## 三、主要人物表",
		"| 姓名 | 定位 | 年龄 | 性别 | 性格 | 外貌 | 服装 | 视觉一致性 Prompt |",
		"| 沈砚 | 主角 |",
		"| 白露 | 配角 |",
		"别名：老沈、账房先生",
		"## 四、场景表",
		"| 破旧茶馆 | 内景 |",
		"| 雨夜长街 | 外景 |",
		"## 五、关键道具表",
		"| 死期账簿 | 沈砚 |",
		"## 六、分集剧本",
		"### 第 1 集 · 雨夜来客",
		"### 第 2 集 · 账簿",
		"> **一句话梗概**：沈砚翻开账簿，看见了自己的名字。",
		"目标时长 120 秒",
		"状态：已审稿",
		"#### 第1场 内景 破旧茶馆 夜",
		"**出场人物**：沈砚、白露",
		"**白露（轻声）**：这上面写的是谁？",
		"**沈砚（沙哑）**：是我。",
		"> 音效：雨声、木门吱呀声",
		"#### 一致性审稿意见",
		"**[高/prop]** 账簿封皮颜色与前文不一致 → 建议：统一为蓝布封皮",
		"**审稿小结**：整体连贯，需修正道具细节。",
		"雨声敲打着窗棂。",
	}
	for _, want := range mustContain {
		if !strings.Contains(md, want) {
			t.Errorf("Markdown 缺少片段: %q", want)
		}
	}

	// 分集必须按集号升序输出：第 1 集出现在第 2 集之前。
	if i1, i2 := strings.Index(md, "### 第 1 集"), strings.Index(md, "### 第 2 集"); i1 < 0 || i2 < 0 || i1 > i2 {
		t.Errorf("分集未按集号升序输出: idx1=%d idx2=%d", i1, i2)
	}
}

func TestExportScriptMarkdownEmpty(t *testing.T) {
	res := ExportScriptMarkdown(domain.Project{}, domain.StoryBible{}, nil)
	md := string(res.Data)

	if res.FileName != "novelfilm_script.md" {
		t.Errorf("FileName = %q, want %q", res.FileName, "novelfilm_script.md")
	}
	for _, want := range []string{
		"# 未命名项目 · 影视改编剧本",
		"_（尚未填写）_",
		"_（尚未抽取人物设定）_",
		"_（尚未抽取场景设定）_",
		"_（尚未生成分集剧本）_",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("空数据 Markdown 缺少占位片段: %q", want)
		}
	}
	if strings.Contains(md, "## 五、关键道具表") {
		t.Error("无道具时不应输出道具表章节")
	}
}

func TestExportScriptMarkdownEscapesTablePipes(t *testing.T) {
	bible := testBible()
	bible.Characters[0].Personality = "沉默|寡言\n心思缜密"
	res := ExportScriptMarkdown(testProject(), bible, nil)
	md := string(res.Data)

	if !strings.Contains(md, `沉默\|寡言 心思缜密`) {
		t.Error("表格单元格中的竖线与换行未被正确转义")
	}
}

// ---------------------------------------------------------------------------
// 2. ExportStoryboardJSON
// ---------------------------------------------------------------------------

func TestExportStoryboardJSON(t *testing.T) {
	res := ExportStoryboardJSON(testProject(), testEpisodes(), testShots())

	if res.FileName != "长夜将明_storyboard.json" {
		t.Errorf("FileName = %q", res.FileName)
	}
	if res.ContentType != ContentTypeJSON {
		t.Errorf("ContentType = %q", res.ContentType)
	}
	if !bytes.Contains(res.Data, []byte("\n  \"project\"")) {
		t.Error("JSON 未做美化缩进")
	}

	var pkg storyboardPackage
	if err := json.Unmarshal(res.Data, &pkg); err != nil {
		t.Fatalf("JSON 解析失败: %v", err)
	}

	if pkg.Project.Title != "长夜将明" || pkg.Project.AspectRatio != "2.39:1" {
		t.Errorf("project 字段错误: %+v", pkg.Project)
	}
	if len(pkg.Episodes) != 2 {
		t.Fatalf("episodes 数量 = %d, want 2", len(pkg.Episodes))
	}
	if pkg.Episodes[0].Number != 1 || pkg.Episodes[1].Number != 2 {
		t.Errorf("episodes 未按集号升序: %+v", pkg.Episodes)
	}
	if pkg.Episodes[0].ShotCount != 2 {
		t.Errorf("第1集 shot_count = %d, want 2", pkg.Episodes[0].ShotCount)
	}
	if pkg.Episodes[0].TotalDuration != "7.75" {
		t.Errorf("第1集 total_duration_sec = %q, want 7.75", pkg.Episodes[0].TotalDuration)
	}
	if pkg.Episodes[1].ShotCount != 1 || pkg.Episodes[1].TotalDuration != "2" {
		t.Errorf("第2集统计错误: %+v", pkg.Episodes[1])
	}

	if len(pkg.Shots) != 3 {
		t.Fatalf("shots 数量 = %d, want 3", len(pkg.Shots))
	}
	// 排序：ep-1 的 order 1、order 2，然后 ep-2 的 order 1。
	wantCodes := []string{"E01-S01", "E01-S02", "E02-S01"}
	for i, want := range wantCodes {
		if pkg.Shots[i].ShotCode != want {
			t.Errorf("shots[%d].shot_code = %q, want %q", i, pkg.Shots[i].ShotCode, want)
		}
	}
	if pkg.Shots[0].EpisodeNumber != 1 || pkg.Shots[2].EpisodeNumber != 2 {
		t.Errorf("episode_number 映射错误: %+v", pkg.Shots)
	}
	if pkg.Shots[0].CharacterIDs == nil {
		t.Error("character_ids 应为空数组而非 null")
	}
	if pkg.Shots[1].SelectedImageURL != "/media/proj-1/e01s02.png" {
		t.Errorf("selected_image_url = %q", pkg.Shots[1].SelectedImageURL)
	}
	if pkg.Shots[2].VideoURL != "/media/proj-1/e02s01.mp4" {
		t.Errorf("video_url = %q", pkg.Shots[2].VideoURL)
	}

	if pkg.Statistics.EpisodeCount != 2 || pkg.Statistics.ShotCount != 3 {
		t.Errorf("statistics 计数错误: %+v", pkg.Statistics)
	}
	if pkg.Statistics.TotalDuration != 9.75 {
		t.Errorf("statistics.total_duration_sec = %v, want 9.75", pkg.Statistics.TotalDuration)
	}
	if pkg.ExportedAt == "" {
		t.Error("exported_at 为空")
	}
}

func TestExportStoryboardJSONEmpty(t *testing.T) {
	res := ExportStoryboardJSON(domain.Project{Title: "空项目"}, nil, nil)

	var pkg storyboardPackage
	if err := json.Unmarshal(res.Data, &pkg); err != nil {
		t.Fatalf("JSON 解析失败: %v", err)
	}
	if len(pkg.Episodes) != 0 || len(pkg.Shots) != 0 {
		t.Errorf("空数据应输出空数组: %+v", pkg)
	}
	if pkg.Statistics.ShotCount != 0 || pkg.Statistics.TotalDuration != 0 {
		t.Errorf("空数据统计错误: %+v", pkg.Statistics)
	}
	if !bytes.Contains(res.Data, []byte(`"episodes": []`)) {
		t.Error("episodes 应为 [] 而非 null")
	}
}

// ---------------------------------------------------------------------------
// 3. ExportStoryboardCSV
// ---------------------------------------------------------------------------

func TestExportStoryboardCSV(t *testing.T) {
	res := ExportStoryboardCSV(testProject(), testEpisodes(), testShots())

	if res.FileName != "长夜将明_storyboard.csv" {
		t.Errorf("FileName = %q", res.FileName)
	}
	if res.ContentType != ContentTypeCSV {
		t.Errorf("ContentType = %q", res.ContentType)
	}
	if !bytes.HasPrefix(res.Data, utf8BOM) {
		t.Fatal("CSV 缺少 UTF-8 BOM")
	}

	body := res.Data[len(utf8BOM):]
	r := csv.NewReader(bytes.NewReader(body))
	r.FieldsPerRecord = -1
	records, err := r.ReadAll()
	if err != nil {
		t.Fatalf("CSV 解析失败: %v", err)
	}
	if len(records) != 4 {
		t.Fatalf("CSV 行数 = %d, want 4（表头 + 3 镜）", len(records))
	}

	wantHeader := []string{
		"集号/集名", "镜号", "场次", "景别", "视角", "运镜", "时长(秒)",
		"画面描述", "台词/旁白", "音效", "生图Prompt", "视频Prompt", "预览图URL", "状态",
	}
	if len(records[0]) != len(wantHeader) {
		t.Fatalf("表头列数 = %d, want %d", len(records[0]), len(wantHeader))
	}
	for i, want := range wantHeader {
		if records[0][i] != want {
			t.Errorf("表头[%d] = %q, want %q", i, records[0][i], want)
		}
	}

	// 第一行数据：E01-S01（ep-1 order 1）
	row := records[1]
	if row[0] != "第1集 雨夜来客" {
		t.Errorf("集号/集名 = %q", row[0])
	}
	if row[1] != "E01-S01" {
		t.Errorf("镜号 = %q", row[1])
	}
	if row[6] != "3.25" {
		t.Errorf("时长(秒) = %q, want 3.25", row[6])
	}
	if row[8] != "旁白：那年梅雨，下了整整四十天。" {
		t.Errorf("台词/旁白 = %q", row[8])
	}
	if row[13] != "草稿" {
		t.Errorf("状态 = %q, want 草稿", row[13])
	}

	// 第二行：E01-S02，同时含台词与音效
	row = records[2]
	if row[1] != "E01-S02" || row[6] != "4.5" {
		t.Errorf("E01-S02 行错误: %v", row)
	}
	if row[8] != "台词：你找谁？" {
		t.Errorf("台词/旁白 = %q", row[8])
	}
	if row[9] != "雨声" {
		t.Errorf("音效 = %q", row[9])
	}
	if row[12] != "/media/proj-1/e01s02.png" {
		t.Errorf("预览图URL = %q", row[12])
	}
	if row[13] != "已就绪" {
		t.Errorf("状态 = %q, want 已就绪", row[13])
	}

	// 第三行：E02-S01，台词与旁白同时存在
	row = records[3]
	if row[0] != "第2集 账簿" {
		t.Errorf("集号/集名 = %q", row[0])
	}
	if row[8] != "台词：是我。" {
		t.Errorf("台词/旁白 = %q", row[8])
	}
}

func TestExportStoryboardCSVEmpty(t *testing.T) {
	res := ExportStoryboardCSV(domain.Project{Title: "空项目"}, nil, nil)

	if !bytes.HasPrefix(res.Data, utf8BOM) {
		t.Fatal("空 CSV 仍应带 UTF-8 BOM")
	}
	r := csv.NewReader(bytes.NewReader(res.Data[len(utf8BOM):]))
	records, err := r.ReadAll()
	if err != nil {
		t.Fatalf("CSV 解析失败: %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("空数据应只有表头，实际 %d 行", len(records))
	}
}

func TestExportStoryboardCSVQuotesSpecialChars(t *testing.T) {
	shots := []domain.Shot{{
		ID:          "s1",
		EpisodeID:   "ep-1",
		Order:       1,
		ShotCode:    "E01-S01",
		VisualDesc:  "他说：\"别动\",然后转身\n走进雨里",
		ImagePrompt: "a,b,c",
		Status:      "draft",
	}}
	res := ExportStoryboardCSV(testProject(), testEpisodes(), shots)

	r := csv.NewReader(bytes.NewReader(res.Data[len(utf8BOM):]))
	records, err := r.ReadAll()
	if err != nil {
		t.Fatalf("CSV 解析失败: %v", err)
	}
	if len(records) != 2 {
		t.Fatalf("行数 = %d, want 2", len(records))
	}
	if records[1][7] != "他说：\"别动\",然后转身\n走进雨里" {
		t.Errorf("含引号/逗号/换行的字段未正确转义: %q", records[1][7])
	}
	if records[1][10] != "a,b,c" {
		t.Errorf("含逗号的 Prompt 未正确转义: %q", records[1][10])
	}
}

// ---------------------------------------------------------------------------
// 4. ExportPromptsText
// ---------------------------------------------------------------------------

func TestExportPromptsText(t *testing.T) {
	res := ExportPromptsText(testProject(), testBible(), testShots())

	if res.FileName != "长夜将明_prompts.txt" {
		t.Errorf("FileName = %q", res.FileName)
	}
	if res.ContentType != ContentTypeText {
		t.Errorf("ContentType = %q", res.ContentType)
	}

	txt := string(res.Data)
	mustContain := []string{
		"NovelFilm AI 提示词合集包",
		"项目：长夜将明",
		"视觉风格：冷调胶片质感",
		"画幅比例：2.39:1",
		"【一、角色一致性 Prompt】",
		"1. 沈砚（主角）",
		"   外貌：清瘦，左眉有一道旧疤，眼神锐利",
		"   服装：洗得发白的藏青长衫",
		"   Prompt：民国男子，清瘦，左眉旧疤，藏青长衫，冷调胶片",
		"   声音：低沉沙哑",
		"2. 白露（配角）",
		"【二、场景参考 Prompt】",
		"1. 破旧茶馆（内景）",
		"   氛围：潮湿、昏暗、木头发霉的气味",
		"   光线：昏黄吊灯，窗外雨光",
		"   Prompt：民国茶馆内景，昏黄吊灯，雨夜，木桌斑驳",
		"2. 雨夜长街（外景）",
		"【三、道具参考 Prompt】",
		"1. 死期账簿",
		"【四、镜头生图 / 图生视频 Prompt 清单】",
		"[E01-S01] 第1场 内景 破旧茶馆 夜 | 大远景 | 俯拍 | 固定 | 3.25s",
		"生图 Prompt：民国雨夜长街，路灯昏黄，茶馆灯火",
		"图生视频 Prompt：固定机位，雨丝斜落",
		"旁白：那年梅雨，下了整整四十天。",
		"[E01-S02] 第1场 内景 破旧茶馆 夜 | 近景 | 过肩 | 推镜 | 4.5s",
		"负向 Prompt：多余手指，畸形",
		"台词：你找谁？",
		"音效：雨声",
		"[E02-S01] 第1场 内景 破旧茶馆 夜 | 特写 | 平视 | 摇镜 | 2s",
	}
	for _, want := range mustContain {
		if !strings.Contains(txt, want) {
			t.Errorf("提示词合集缺少片段: %q", want)
		}
	}

	// 镜头清单按集号 + 顺序排列
	if i1, i2, i3 := strings.Index(txt, "[E01-S01]"), strings.Index(txt, "[E01-S02]"), strings.Index(txt, "[E02-S01]"); !(i1 < i2 && i2 < i3) {
		t.Errorf("镜头 Prompt 顺序错误: %d %d %d", i1, i2, i3)
	}
}

func TestExportPromptsTextEmpty(t *testing.T) {
	res := ExportPromptsText(domain.Project{}, domain.StoryBible{}, nil)
	txt := string(res.Data)

	for _, want := range []string{
		"项目：未命名项目",
		"（暂无角色设定）",
		"（暂无场景设定）",
		"（暂无分镜）",
	} {
		if !strings.Contains(txt, want) {
			t.Errorf("空数据提示词合集缺少占位片段: %q", want)
		}
	}
	if strings.Contains(txt, "【三、道具参考 Prompt】") {
		t.Error("无道具时不应输出道具 Prompt 章节")
	}
}

// ---------------------------------------------------------------------------
// 5. ExportTimelineJSON
// ---------------------------------------------------------------------------

func TestExportTimelineJSON(t *testing.T) {
	res := ExportTimelineJSON(testProject(), testEpisodes(), testShots())

	if res.FileName != "长夜将明_timeline.json" {
		t.Errorf("FileName = %q", res.FileName)
	}
	if res.ContentType != ContentTypeJSON {
		t.Errorf("ContentType = %q", res.ContentType)
	}

	var doc timelineDocument
	if err := json.Unmarshal(res.Data, &doc); err != nil {
		t.Fatalf("JSON 解析失败: %v", err)
	}

	if doc.Project.Title != "长夜将明" || doc.Project.AspectRatio != "2.39:1" {
		t.Errorf("project 字段错误: %+v", doc.Project)
	}
	if doc.FPS != 24 {
		t.Errorf("fps = %d, want 24", doc.FPS)
	}
	if doc.TotalSec != 9.75 {
		t.Errorf("total_duration_sec = %v, want 9.75", doc.TotalSec)
	}
	if doc.TotalTC != "00:00:09.750" {
		t.Errorf("total_duration_tc = %q, want 00:00:09.750", doc.TotalTC)
	}

	if len(doc.VideoTrack) != 3 {
		t.Fatalf("video_track 长度 = %d, want 3", len(doc.VideoTrack))
	}

	// 累计时间轴：3.25 -> 7.75 -> 9.75
	wantStarts := []float64{0, 3.25, 7.75}
	wantEnds := []float64{3.25, 7.75, 9.75}
	wantStartTC := []string{"00:00:00.000", "00:00:03.250", "00:00:07.750"}
	wantEndTC := []string{"00:00:03.250", "00:00:07.750", "00:00:09.750"}
	for i, clip := range doc.VideoTrack {
		if clip.StartSec != wantStarts[i] || clip.EndSec != wantEnds[i] {
			t.Errorf("video_track[%d] 时间错误: %v-%v, want %v-%v",
				i, clip.StartSec, clip.EndSec, wantStarts[i], wantEnds[i])
		}
		if clip.StartTC != wantStartTC[i] || clip.EndTC != wantEndTC[i] {
			t.Errorf("video_track[%d] 时间码错误: %q-%q, want %q-%q",
				i, clip.StartTC, clip.EndTC, wantStartTC[i], wantEndTC[i])
		}
		if clip.Index != i+1 {
			t.Errorf("video_track[%d].index = %d, want %d", i, clip.Index, i+1)
		}
	}

	// 首镜无视频 URL，回退到预览图；第三镜有视频 URL。
	if doc.VideoTrack[0].SourceURL != "" {
		t.Errorf("video_track[0].source_url = %q, want 空", doc.VideoTrack[0].SourceURL)
	}
	if doc.VideoTrack[1].SourceURL != "/media/proj-1/e01s02.png" {
		t.Errorf("video_track[1].source_url = %q", doc.VideoTrack[1].SourceURL)
	}
	if doc.VideoTrack[2].SourceURL != "/media/proj-1/e02s01.mp4" {
		t.Errorf("video_track[2].source_url = %q", doc.VideoTrack[2].SourceURL)
	}
	if doc.VideoTrack[1].Transition != "zoom" {
		t.Errorf("推镜转场 = %q, want zoom", doc.VideoTrack[1].Transition)
	}
	if doc.VideoTrack[0].Transition != "cut" {
		t.Errorf("固定机位转场 = %q, want cut", doc.VideoTrack[0].Transition)
	}
	if doc.VideoTrack[2].EpisodeNo != 2 {
		t.Errorf("video_track[2].episode_number = %d, want 2", doc.VideoTrack[2].EpisodeNo)
	}

	// 音频轨道：三个镜头都含音频信息
	if len(doc.AudioTrack) != 3 {
		t.Fatalf("audio_track 长度 = %d, want 3", len(doc.AudioTrack))
	}
	if doc.AudioTrack[2].SourceURL != "/media/proj-1/e02s01.wav" {
		t.Errorf("audio_track[2].source_url = %q", doc.AudioTrack[2].SourceURL)
	}
	if doc.AudioTrack[0].StartTC != "00:00:00.000" || doc.AudioTrack[0].EndTC != "00:00:03.250" {
		t.Errorf("audio_track[0] 时间码错误: %q-%q", doc.AudioTrack[0].StartTC, doc.AudioTrack[0].EndTC)
	}

	// 字幕轨道：E01-S01 旁白、E01-S02 台词、E02-S01 台词
	if len(doc.SubtitleTrk) != 3 {
		t.Fatalf("subtitle_track 长度 = %d, want 3", len(doc.SubtitleTrk))
	}
	if doc.SubtitleTrk[0].Kind != "voiceover" || doc.SubtitleTrk[0].Text != "那年梅雨，下了整整四十天。" {
		t.Errorf("subtitle_track[0] 错误: %+v", doc.SubtitleTrk[0])
	}
	if doc.SubtitleTrk[1].Kind != "dialogue" || doc.SubtitleTrk[1].Text != "你找谁？" {
		t.Errorf("subtitle_track[1] 错误: %+v", doc.SubtitleTrk[1])
	}
	if doc.SubtitleTrk[1].StartTC != "00:00:03.250" || doc.SubtitleTrk[1].EndTC != "00:00:07.750" {
		t.Errorf("subtitle_track[1] 时间码错误: %+v", doc.SubtitleTrk[1])
	}
	if doc.SubtitleTrk[2].ShotCode != "E02-S01" {
		t.Errorf("subtitle_track[2].shot_code = %q", doc.SubtitleTrk[2].ShotCode)
	}
}

func TestExportTimelineJSONEmpty(t *testing.T) {
	res := ExportTimelineJSON(domain.Project{Title: "空项目"}, nil, nil)

	var doc timelineDocument
	if err := json.Unmarshal(res.Data, &doc); err != nil {
		t.Fatalf("JSON 解析失败: %v", err)
	}
	if doc.TotalSec != 0 || doc.TotalTC != "00:00:00.000" {
		t.Errorf("空时间轴总时长错误: %v / %q", doc.TotalSec, doc.TotalTC)
	}
	if len(doc.VideoTrack) != 0 || len(doc.AudioTrack) != 0 || len(doc.SubtitleTrk) != 0 {
		t.Errorf("空时间轴轨道应为空: %+v", doc)
	}
	if !bytes.Contains(res.Data, []byte(`"video_track": []`)) {
		t.Error("video_track 应为 [] 而非 null")
	}
}

func TestExportTimelineJSONSkipsSilentShotAudio(t *testing.T) {
	shots := []domain.Shot{
		{
			ID:          "s1",
			EpisodeID:   "ep-1",
			Order:       1,
			ShotCode:    "E01-S01",
			DurationSec: 1.5,
			Status:      "draft",
		},
	}
	res := ExportTimelineJSON(testProject(), testEpisodes(), shots)

	var doc timelineDocument
	if err := json.Unmarshal(res.Data, &doc); err != nil {
		t.Fatalf("JSON 解析失败: %v", err)
	}
	if len(doc.VideoTrack) != 1 {
		t.Fatalf("video_track 长度 = %d, want 1", len(doc.VideoTrack))
	}
	if len(doc.AudioTrack) != 0 {
		t.Errorf("无音频信息的镜头不应进入 audio_track: %+v", doc.AudioTrack)
	}
	if len(doc.SubtitleTrk) != 0 {
		t.Errorf("无台词/旁白的镜头不应进入 subtitle_track: %+v", doc.SubtitleTrk)
	}
}

// ---------------------------------------------------------------------------
// 辅助函数单测
// ---------------------------------------------------------------------------

func TestFormatTimecode(t *testing.T) {
	cases := []struct {
		sec  float64
		want string
	}{
		{0, "00:00:00.000"},
		{-1, "00:00:00.000"},
		{1.5, "00:00:01.500"},
		{59.999, "00:00:59.999"},
		{60, "00:01:00.000"},
		{3599.5, "00:59:59.500"},
		{3600, "01:00:00.000"},
		{3661.25, "01:01:01.250"},
		{86399.999, "23:59:59.999"},
	}
	for _, c := range cases {
		if got := formatTimecode(c.sec); got != c.want {
			t.Errorf("formatTimecode(%v) = %q, want %q", c.sec, got, c.want)
		}
	}
}

func TestFormatSeconds(t *testing.T) {
	cases := []struct {
		sec  float64
		want string
	}{
		{0, "0"},
		{2, "2"},
		{3.25, "3.25"},
		{4.5, "4.5"},
		{1.23456, "1.235"},
	}
	for _, c := range cases {
		if got := formatSeconds(c.sec); got != c.want {
			t.Errorf("formatSeconds(%v) = %q, want %q", c.sec, got, c.want)
		}
	}
}

func TestSlugify(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"长夜将明", "长夜将明"},
		{"My Project!", "My_Project"},
		{"  ", "novelfilm"},
		{"a/b\\c", "a_b_c"},
		{"---", "novelfilm"},
	}
	for _, c := range cases {
		if got := slugify(c.in); got != c.want {
			t.Errorf("slugify(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestSortedShotsStableAndNonMutating(t *testing.T) {
	shots := testShots()
	original := append([]domain.Shot(nil), shots...)

	ordered := sortedShots(shots)
	if len(ordered) != len(shots) {
		t.Fatalf("长度不一致: %d vs %d", len(ordered), len(shots))
	}
	for i := range shots {
		if shots[i].ID != original[i].ID {
			t.Fatalf("sortedShots 修改了入参切片")
		}
	}
	if ordered[0].ShotCode != "E01-S01" || ordered[2].ShotCode != "E02-S01" {
		t.Errorf("排序结果错误: %v", []string{ordered[0].ShotCode, ordered[1].ShotCode, ordered[2].ShotCode})
	}
}

func TestSortedEpisodesNonMutating(t *testing.T) {
	eps := testEpisodes()
	ordered := sortedEpisodes(eps)
	if eps[0].Number != 2 {
		t.Fatal("sortedEpisodes 修改了入参切片")
	}
	if ordered[0].Number != 1 || ordered[1].Number != 2 {
		t.Errorf("排序结果错误: %d, %d", ordered[0].Number, ordered[1].Number)
	}
}

func TestLabelHelpers(t *testing.T) {
	if got := roleLabel("protagonist"); got != "主角" {
		t.Errorf("roleLabel = %q", got)
	}
	if got := roleLabel("unknown"); got != "unknown" {
		t.Errorf("roleLabel 未知值应原样返回: %q", got)
	}
	if got := categoryLabel("exterior"); got != "外景" {
		t.Errorf("categoryLabel = %q", got)
	}
	if got := statusLabel("ready"); got != "已就绪" {
		t.Errorf("statusLabel = %q", got)
	}
	if got := severityLabel("high"); got != "高" {
		t.Errorf("severityLabel = %q", got)
	}
}

func TestTransitionFor(t *testing.T) {
	cases := map[string]string{
		"推镜": "zoom",
		"拉镜": "zoom",
		"摇镜": "pan",
		"跟拍": "pan",
		"环绕": "pan",
		"固定": "cut",
		"":   "cut",
		"未知": "cut",
	}
	for in, want := range cases {
		if got := transitionFor(in); got != want {
			t.Errorf("transitionFor(%q) = %q, want %q", in, got, want)
		}
	}
}
