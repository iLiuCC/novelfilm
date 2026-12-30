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

func TestPyramidMegaArcAndLedgerPipeline(t *testing.T) {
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
		case strings.Contains(prompt, "跨章大事件（StoryArc）"):
			content = `{"arcs":[{"title":"边城保卫战","sub_title":"孤城破局","start_chapter_idx":1,"end_chapter_idx":4,"event_threads":["边城保卫战"],"core_characters":["张铁"],"summary":"横跨四章的守城大事件","causal_chain":["1. 截获密信 → 2. 识破内奸 → 3. 守城反击"],"beats":[{"episode_number":1,"title":"夜半密信","target_duration_sec":120,"time_marker":"秋夜","hook":"火把映出染血密信","core_conflict":"是否封锁城门","cliffhanger":"内奸身份曝光","summary":"核心拍第1章，压缩第2章","chapter_roles":[{"chapter_index":1,"role":"core"},{"chapter_index":2,"role":"compress"}]}]}]}`
		case strings.Contains(prompt, "L2 阶段鸟瞰卡片"):
			content = `{"title":"边城风雨起","summary":"边城危机酝酿，各方势力集结","major_events":["截获密信","城门戒严"],"event_threads":["边城保卫战"],"key_characters":["张铁"]}`
		case strings.Contains(prompt, "L1 章节事件卡"):
			content = `{"summary":"主角抵达边城并察觉内奸阴谋","time_span":"秋夜","locations":["边城"],"key_events":["入城","截获密信"],"characters_mentioned":["张铁"],"character_states":["张铁左臂轻伤"],"event_threads":["边城保卫战"],"foreshadowing":["神秘青铜令牌来源不明"],"payoffs":[]}`
		case strings.Contains(prompt, "三层记忆包"):
			content = `{"title":"夜半密信","logline":"张铁封锁边城揪出内奸","scenes":[{"scene_no":1,"heading":"第1场 外景 边城城门 夜","location":"边城","characters":["张铁"],"action":"张铁按住刀柄，心中暗想此事蹊跷，暗自思忖谁是内奸。","dialogues":[{"character":"张铁","emotion":"沉声","line":"关城门，一只苍蝇也不许放出去！"}],"sound_notes":"狂风、号角"}],"script_markdown":"# 第1集 夜半密信\n\n## 第1场 外景 边城城门 夜\n张铁心中暗想不对劲，暗自思忖内奸就在身边。"}`
		case strings.Contains(prompt, "滚雪球状态账本"):
			content = `{"last_episode_ending":"城门轰然关闭，黑影闪入暗巷","character_states":[{"name":"张铁","location":"边城城楼","status":"左臂包扎、全面戒备","costume":"旧铁甲","inventory":"染血密信"}],"new_foreshadowing":["城墙箭楼暗藏火药"],"resolved_foreshadowing":["青铜令牌"]}`
		default:
			content = `{}`
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model": "mock-fast",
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
	proj, err := st.SaveProject(domain.Project{Title: "边城测试", Genre: "历史战争"})
	if err != nil {
		t.Fatalf("SaveProject: %v", err)
	}

	raw := "第一章 入城\n边城风雪大作，张铁入城。\n第二章 密信\n张铁截获密信。\n第三章 设伏\n夜半设伏。\n第四章 反击\n破敌而出。"
	chs, err := svc.ImportChapters(proj.ID, raw, true, 3500)
	if err != nil || len(chs) != 4 {
		t.Fatalf("ImportChapters: err=%v len=%d", err, len(chs))
	}

	// Verify ListChaptersMeta returns empty Content while GetChapter returns full Content.
	metas, err := st.ListChaptersMeta(proj.ID)
	if err != nil || len(metas) != 4 || metas[0].Content != "" {
		t.Fatalf("expected lightweight meta without body: %+v", metas[0])
	}
	ch1Full, err := st.GetChapter(proj.ID, metas[0].ID)
	if err != nil || !strings.Contains(ch1Full.Content, "边城风雪") {
		t.Fatalf("expected full body from GetChapter: %+v", ch1Full)
	}

	ctx := context.Background()
	idxRes, err := svc.BatchIndexChapters(ctx, proj.ID, BatchIndexRequest{
		StartIndex:    1,
		EndIndex:      4,
		OnlyUnindexed: true,
		Concurrency:   2,
	})
	if err != nil || idxRes.IndexedNow != 4 {
		t.Fatalf("BatchIndexChapters failed: err=%v res=%+v", err, idxRes)
	}

	// Re-run with OnlyUnindexed=true should skip all 4 (checkpoint resume!)
	idxRes2, err := svc.BatchIndexChapters(ctx, proj.ID, BatchIndexRequest{
		StartIndex:    1,
		EndIndex:      4,
		OnlyUnindexed: true,
	})
	if err != nil || idxRes2.Skipped != 4 || idxRes2.IndexedNow != 0 {
		t.Fatalf("expected checkpoint skip 4: %+v", idxRes2)
	}

	stages, err := svc.BuildStageBlocks(ctx, proj.ID, 3)
	if err != nil || len(stages) != 2 {
		t.Fatalf("BuildStageBlocks expected 2 stages, got err=%v len=%d", err, len(stages))
	}

	arcs, err := svc.PlanStoryArcs(ctx, proj.ID, PlanArcsRequest{StartIndex: 1, EndIndex: 4, TargetDurationSec: 120})
	if err != nil || len(arcs) != 1 || len(arcs[0].Beats) != 1 {
		t.Fatalf("PlanStoryArcs failed: err=%v arcs=%+v", err, arcs)
	}

	// Seed an initial foreshadowing to verify ledger resolution
	_, _ = st.SaveLedger(proj.ID, domain.StateLedger{
		ProjectID: proj.ID,
		OpenForeshadowing: []domain.ForeshadowItem{
			{ID: "f1", Description: "神秘青铜令牌来源不明", PlantedAt: "第1章"},
		},
	})

	ep, err := svc.GenerateEpisodeFromBeat(ctx, proj.ID, arcs[0].ID, arcs[0].Beats[0].ID, "")
	if err != nil || ep.ArcID != arcs[0].ID || ep.EstimatedDurationSec <= 0 {
		t.Fatalf("GenerateEpisodeFromBeat failed: err=%v ep=%+v", err, ep)
	}
	// Verify deterministic ScriptLinter caught the 2 internal monologue phrases ("心中暗想", "暗自思忖")
	foundMonologue := false
	for _, li := range ep.LintIssues {
		if li.Code == "internal_monologue_heavy" {
			foundMonologue = true
		}
	}
	if !foundMonologue {
		t.Fatalf("expected ScriptLinter to detect internal_monologue_heavy: %+v", ep.LintIssues)
	}

	ledger, err := svc.UpdateLedgerFromEpisode(ctx, proj.ID, ep.ID)
	if err != nil || ledger.LastEpisodeNumber != 1 || len(ledger.CharacterStates) != 1 {
		t.Fatalf("UpdateLedgerFromEpisode failed: err=%v ledger=%+v", err, ledger)
	}
	if len(ledger.OpenForeshadowing) != 2 || !ledger.OpenForeshadowing[0].Resolved {
		t.Fatalf("expected old foreshadow resolved and new added: %+v", ledger.OpenForeshadowing)
	}
}
