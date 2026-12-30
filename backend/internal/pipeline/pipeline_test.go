package pipeline

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"novelfilm/internal/domain"
	"novelfilm/internal/llm"
	"novelfilm/internal/store"
)

func TestSplitChaptersChineseAndFallback(t *testing.T) {
	raw := "第一章 初遇\n雨夜长安，灯火微明。\n\n第二章 变故\n青铜镜泛起微光。"
	chs := SplitChapters(raw, true, 3500)
	if len(chs) != 2 {
		t.Fatalf("expected 2 chapters, got %d", len(chs))
	}
	if chs[0].Title != "第一章 初遇" || !strings.Contains(chs[0].Content, "雨夜长安") {
		t.Fatalf("unexpected chapter 1: %+v", chs[0])
	}
	if chs[1].Index != 2 {
		t.Fatalf("expected index 2, got %d", chs[1].Index)
	}

	plain := strings.Repeat("这是一段没有章节标题的长小说文本。\n", 40)
	chunks := SplitChapters(plain, false, 120)
	if len(chunks) < 2 {
		t.Fatalf("expected multiple fallback chunks, got %d", len(chunks))
	}
}

func TestPipelineFullFlowAndLockedBiblePreservation(t *testing.T) {
	mockLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		prompt := ""
		if len(req.Messages) > 1 {
			prompt = req.Messages[1].Content
		}

		var content string
		switch {
		case strings.Contains(prompt, "Story Bible（设定与防穿帮库）"):
			content = `{"worldview":"盛唐赛博悬疑","tone_and_style":"冷雨暗调","characters":[{"name":"沈清秋","role":"protagonist","personality":"AI新性格","visual_prompt":"AI new prompt"},{"name":"陆沉舟","role":"protagonist","personality":"深沉冷静","visual_prompt":"30yo scholar with scar"}],"locations":[{"name":"听雨轩","category":"interior","atmosphere":"压抑","lighting":"油灯暖光","visual_prompt":"ancient pawnshop in rain"}],"props":[{"name":"太初镜","owner":"沈清秋","description":"星轨青铜镜"}],"timeline":[{"order":1,"time_marker":"子时","location":"听雨轩","description":"携镜夜访"}]}`
		case strings.Contains(prompt, "标准分集剧本"):
			content = `{"title":"雨夜青铜镜","logline":"女录事携异宝夜访当铺","scenes":[{"scene_no":1,"heading":"第1场 内景 听雨轩 夜","location":"听雨轩","characters":["沈清秋","陆沉舟"],"action":"暴雨敲窗，沈清秋推门入内。","dialogues":[{"character":"沈清秋","emotion":"冷峻","line":"这不是典当，是还债。"}],"sound_notes":"雨声、铜铃"}],"script_markdown":"# 第1集 雨夜青铜镜\n\n## 第1场 内景 听雨轩 夜"}`
		case strings.Contains(prompt, "防穿帮连续性审稿官"):
			content = `{"summary":"整体连贯性良好，有一处细节可加强","issues":[{"severity":"low","category":"prop","description":"未明确红绳细节","suggestion":"补写红绳解开特写"}]}`
		case strings.Contains(prompt, "专业分镜脚本"):
			content = `{"shots":[{"scene_heading":"第1场 内景 听雨轩 夜","shot_size":"近景","camera_angle":"平视","camera_movement":"推镜","duration_sec":4.5,"visual_desc":"沈清秋推开听雨轩木门，雨水滴落","character_names":["沈清秋"],"location_name":"听雨轩","dialogue":"这不是典当，是还债。","audio_sfx":"雨声与铜铃","image_prompt":"Shen Qingqiu pushing open wooden pawnshop door in heavy rain","video_prompt":"Slow push-in on Shen Qingqiu entering rain-soaked pawnshop"}]}`
		case strings.Contains(prompt, "重新设计以下单个影视分镜镜头"):
			content = `{"shot_size":"特写","camera_angle":"仰拍","camera_movement":"缓推","duration_sec":5.0,"visual_desc":"雨水顺竹笠滴落特写","image_prompt":"Extreme closeup of raindrops dripping from bamboo hat","video_prompt":"Slow motion raindrops falling"}`
		default:
			content = `{"summary":"雨夜携镜夜访","key_events":["推门","亮出青铜镜"],"characters_mentioned":["沈清秋","陆沉舟"]}`
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model": "mock-domestic",
			"choices": []map[string]any{
				{"message": map[string]any{"role": "assistant", "content": content}},
			},
		})
	}))
	defer mockLLM.Close()

	st, err := store.NewFileStore(t.TempDir(), mockLLM.URL, "test-key")
	if err != nil {
		t.Fatalf("NewFileStore: %v", err)
	}
	svc := NewService(st, llm.NewClient(), nil)

	proj, chapters, err := svc.CreateSampleProject()
	if err != nil {
		t.Fatalf("CreateSampleProject: %v", err)
	}
	if len(chapters) != 3 {
		t.Fatalf("expected 3 sample chapters, got %d", len(chapters))
	}

	// Pre-lock a character to verify ExtractStoryBible never overwrites locked cards.
	_, err = st.SaveBible(proj.ID, domain.StoryBible{
		ProjectID: proj.ID,
		Characters: []domain.CharacterCard{
			{
				ID:           "char-locked-1",
				Name:         "沈清秋",
				Personality:  "用户锁定性格",
				VisualPrompt: "LOCKED_PROMPT",
				PortraitURL:  "/media/test/locked.png",
				Locked:       true,
			},
		},
	})
	if err != nil {
		t.Fatalf("SaveBible: %v", err)
	}

	ctx := context.Background()
	chSum, err := svc.SummarizeChapter(ctx, proj.ID, chapters[0].ID)
	if err != nil || chSum.Summary == "" {
		t.Fatalf("SummarizeChapter failed: %v", err)
	}

	bible, err := svc.ExtractStoryBible(ctx, proj.ID, nil)
	if err != nil {
		t.Fatalf("ExtractStoryBible: %v", err)
	}
	if len(bible.Characters) != 2 {
		t.Fatalf("expected 2 merged characters, got %d", len(bible.Characters))
	}
	if bible.Characters[0].VisualPrompt != "LOCKED_PROMPT" || bible.Characters[0].Personality != "用户锁定性格" {
		t.Fatalf("locked character was overwritten: %+v", bible.Characters[0])
	}

	ep, err := svc.GenerateEpisode(ctx, proj.ID, GenerateEpisodeRequest{
		ChapterIDs:    []string{chapters[0].ID},
		EpisodeNumber: 1,
	})
	if err != nil || ep.Title != "雨夜青铜镜" {
		t.Fatalf("GenerateEpisode failed: err=%v ep=%+v", err, ep)
	}

	reviewed, err := svc.ReviewEpisode(ctx, proj.ID, ep.ID)
	if err != nil || reviewed.Status != "reviewed" || len(reviewed.ReviewNotes) != 1 {
		t.Fatalf("ReviewEpisode failed: err=%v ep=%+v", err, reviewed)
	}

	shots, err := svc.GenerateStoryboard(ctx, proj.ID, ep.ID, 6, "")
	if err != nil || len(shots) != 1 {
		t.Fatalf("GenerateStoryboard failed: err=%v len=%d", err, len(shots))
	}
	if shots[0].ShotCode != "E01-S01" || len(shots[0].CharacterIDs) != 1 || shots[0].LocationID == "" {
		t.Fatalf("expected linked character/location IDs on shot: %+v", shots[0])
	}

	rerolled, err := svc.RerollShot(ctx, proj.ID, shots[0].ID, "加强特写")
	if err != nil || rerolled.ShotSize != "特写" {
		t.Fatalf("RerollShot failed: err=%v shot=%+v", err, rerolled)
	}
}
