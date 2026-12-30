package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"novelfilm/internal/config"
	"novelfilm/internal/llm"
	"novelfilm/internal/media"
	"novelfilm/internal/pipeline"
	"novelfilm/internal/server"
	"novelfilm/internal/store"
)

func main() {
	cfg := config.Load()

	st, err := store.NewFileStore(cfg.DataDir, cfg.DefaultBaseURL, cfg.DefaultAPIKey)
	if err != nil {
		log.Fatalf("init store failed: %v", err)
	}

	llmClient := llm.NewClient()
	bus := media.NewEventBus()
	pipe := pipeline.NewService(st, llmClient, bus.Publish)
	queue := media.NewQueue(st, llmClient, 3, bus)

	rootCtx, stopRoot := context.WithCancel(context.Background())
	defer stopRoot()
	queue.Start(rootCtx)

	srv := server.New(cfg, st, llmClient, pipe, queue, bus)
	httpSrv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 15 * time.Second,
	}

	settings := st.GetSettings()
	fmt.Printf("NovelFilm Studio Backend v%s 已启动\n", config.Version)
	fmt.Printf("  API 服务地址 : http://%s\n", cfg.Addr)
	fmt.Printf("  数据目录     : %s\n", st.DataDir())
	fmt.Printf("  大模型网关   : %s (API Key: %v)\n", settings.BaseURL, settings.APIKey != "")
	fmt.Printf("  国产模型路由 : Bible=%s | Script=%s | Storyboard=%s | Review=%s | Fast=%s | Image=%s\n",
		settings.Routing.BibleModel,
		settings.Routing.ScriptModel,
		settings.Routing.StoryboardModel,
		settings.Routing.ReviewModel,
		settings.Routing.FastModel,
		settings.Routing.ImageModel,
	)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		fmt.Println("\n正在优雅停机...")
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutCtx)
		stopRoot()
		queue.Stop()
	}()

	if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("http server error: %v", err)
	}
}
