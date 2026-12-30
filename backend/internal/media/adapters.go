package media

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"html"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"novelfilm/internal/domain"
	"novelfilm/internal/llm"
)

type generatedMedia struct {
	Data     []byte
	MimeType string
	Ext      string
	Model    string
}

type progressFn func(pct int, msg string)

func executeMediaAdapter(
	ctx context.Context,
	llmClient *llm.Client,
	settings domain.AppSettings,
	job domain.MediaJob,
	onProgress progressFn,
) (generatedMedia, error) {
	switch job.Kind {
	case domain.MediaKindImage:
		return runImageAdapter(ctx, llmClient, settings, job, onProgress)
	case domain.MediaKindVideo:
		return runVideoAdapter(ctx, settings, job, onProgress)
	case domain.MediaKindTTS:
		return runTTSAdapter(ctx, settings, job, onProgress)
	default:
		return generatedMedia{}, fmt.Errorf("unsupported media kind: %s", job.Kind)
	}
}

func runImageAdapter(ctx context.Context, llmClient *llm.Client, settings domain.AppSettings, job domain.MediaJob, onProgress progressFn) (generatedMedia, error) {
	adapter := strings.TrimSpace(job.Adapter)
	if adapter == "" {
		adapter = settings.Media.ImageAdapter
	}
	if adapter == "" {
		adapter = "openai_compat"
	}

	switch adapter {
	case "windows_tts":
		onProgress(40, "正在使用 Windows 中文语音引擎合成真实人声对白...")
		wav, wErr := synthesizeWindowsTTS(ctx, job.Prompt, settings.Media.TTSVoice)
		if wErr != nil {
			// Graceful fallback if SAPI is unavailable in restricted env
			onProgress(70, fmt.Sprintf("本地语音不可用（%v），自动回退为试听音轨", wErr))
			wav = generateMockWAV(1.2)
		}
		return generatedMedia{
			Data:     wav,
			MimeType: "audio/wav",
			Ext:      ".wav",
			Model:    "windows-sapi-zh-cn",
		}, nil

	case "mock":
		onProgress(35, "正在渲染电影级分镜预览图（本地 Mock 渲染器）")
		select {
		case <-ctx.Done():
			return generatedMedia{}, ctx.Err()
		case <-time.After(180 * time.Millisecond):
		}
		svg := renderCinematicSVG(job, false)
		return generatedMedia{
			Data:     []byte(svg),
			MimeType: "image/svg+xml",
			Ext:      ".svg",
			Model:    "novelfilm-storyboard-svg",
		}, nil

	case "webhook":
		return callWebhookAdapter(ctx, settings.Media.ImageEndpoint, settings.Media.ImageAPIKey, job, "image/png", ".png", onProgress)

	case "openai_compat":
		eff := settings
		if strings.TrimSpace(settings.Media.ImageEndpoint) != "" {
			eff.BaseURL = strings.TrimSpace(settings.Media.ImageEndpoint)
		}
		if strings.TrimSpace(settings.Media.ImageAPIKey) != "" {
			eff.APIKey = strings.TrimSpace(settings.Media.ImageAPIKey)
		}
		model := strings.TrimSpace(job.Model)
		if model == "" {
			model = settings.Routing.ImageModel
		}
		if model == "" {
			model = "gpt-image-2.6"
		}
		size := "1024x1024"
		if ar, ok := job.Params["aspect_ratio"].(string); ok {
			switch ar {
			case "16:9", "2.39:1":
				size = "1536x1024"
			case "9:16":
				size = "1024x1536"
			}
		}
		onProgress(25, fmt.Sprintf("正在调用 %s 生成视觉画面...", model))
		res, err := llmClient.GenerateImage(ctx, eff, model, job.Prompt, size)
		if err != nil {
			return generatedMedia{}, err
		}
		ext := extFromMime(res.MimeType, ".png")
		return generatedMedia{
			Data:     res.Data,
			MimeType: res.MimeType,
			Ext:      ext,
			Model:    res.Model,
		}, nil

	default:
		return generatedMedia{}, fmt.Errorf("unknown image adapter %q", adapter)
	}
}

func runVideoAdapter(ctx context.Context, settings domain.AppSettings, job domain.MediaJob, onProgress progressFn) (generatedMedia, error) {
	adapter := strings.TrimSpace(job.Adapter)
	if adapter == "" {
		adapter = settings.Media.VideoAdapter
	}
	if adapter == "" {
		adapter = "mock"
	}

	switch adapter {
	case "windows_tts":
		onProgress(40, "正在使用 Windows 中文语音引擎合成真实人声对白...")
		wav, wErr := synthesizeWindowsTTS(ctx, job.Prompt, settings.Media.TTSVoice)
		if wErr != nil {
			// Graceful fallback if SAPI is unavailable in restricted env
			onProgress(70, fmt.Sprintf("本地语音不可用（%v），自动回退为试听音轨", wErr))
			wav = generateMockWAV(1.2)
		}
		return generatedMedia{
			Data:     wav,
			MimeType: "audio/wav",
			Ext:      ".wav",
			Model:    "windows-sapi-zh-cn",
		}, nil

	case "mock":
		onProgress(40, "正在生成动态分镜视频预览卡（本地 Mock 适配器）")
		select {
		case <-ctx.Done():
			return generatedMedia{}, ctx.Err()
		case <-time.After(220 * time.Millisecond):
		}
		svg := renderCinematicSVG(job, true)
		return generatedMedia{
			Data:     []byte(svg),
			MimeType: "image/svg+xml",
			Ext:      ".svg",
			Model:    "novelfilm-motion-preview-mock",
		}, nil

	case "webhook":
		return callWebhookAdapter(ctx, settings.Media.VideoEndpoint, settings.Media.VideoAPIKey, job, "video/mp4", ".mp4", onProgress)

	default:
		return generatedMedia{}, fmt.Errorf("unknown video adapter %q (supported: mock, webhook)", adapter)
	}
}

func runTTSAdapter(ctx context.Context, settings domain.AppSettings, job domain.MediaJob, onProgress progressFn) (generatedMedia, error) {
	adapter := strings.TrimSpace(job.Adapter)
	if adapter == "" {
		adapter = settings.Media.TTSAdapter
	}
	if adapter == "" {
		adapter = "mock"
	}

	switch adapter {
	case "windows_tts":
		onProgress(40, "正在使用 Windows 中文语音引擎合成真实人声对白...")
		wav, wErr := synthesizeWindowsTTS(ctx, job.Prompt, settings.Media.TTSVoice)
		if wErr != nil {
			// Graceful fallback if SAPI is unavailable in restricted env
			onProgress(70, fmt.Sprintf("本地语音不可用（%v），自动回退为试听音轨", wErr))
			wav = generateMockWAV(1.2)
		}
		return generatedMedia{
			Data:     wav,
			MimeType: "audio/wav",
			Ext:      ".wav",
			Model:    "windows-sapi-zh-cn",
		}, nil

	case "mock":
		onProgress(50, "正在合成试听配音音轨（本地 Mock WAV）")
		select {
		case <-ctx.Done():
			return generatedMedia{}, ctx.Err()
		case <-time.After(150 * time.Millisecond):
		}
		wav := generateMockWAV(1.2)
		return generatedMedia{
			Data:     wav,
			MimeType: "audio/wav",
			Ext:      ".wav",
			Model:    "novelfilm-tts-mock",
		}, nil

	case "openai_compat":
		baseURL := strings.TrimRight(firstNonEmptyStr(settings.Media.TTSEndpoint, settings.BaseURL), "/")
		apiKey := firstNonEmptyStr(settings.Media.TTSAPIKey, settings.APIKey)
		voice := firstNonEmptyStr(settings.Media.TTSVoice, "alloy")
		payload := map[string]any{
			"model": "tts-1",
			"voice": voice,
			"input": job.Prompt,
		}
		raw, _ := json.Marshal(payload)
		endpoint := baseURL + "/audio/speech"
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
		if err != nil {
			return generatedMedia{}, err
		}
		req.Header.Set("Content-Type", "application/json")
		if apiKey != "" {
			req.Header.Set("Authorization", "Bearer "+apiKey)
		}
		onProgress(35, "正在调用 OpenAI 兼容 TTS 生成配音...")
		resp, err := (&http.Client{Timeout: 120 * time.Second}).Do(req)
		if err != nil {
			return generatedMedia{}, err
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		if err != nil {
			return generatedMedia{}, err
		}
		if resp.StatusCode >= 300 {
			return generatedMedia{}, fmt.Errorf("tts http %d: %s", resp.StatusCode, string(data))
		}
		ct := resp.Header.Get("Content-Type")
		if ct == "" {
			ct = "audio/mpeg"
		}
		return generatedMedia{
			Data:     data,
			MimeType: ct,
			Ext:      extFromMime(ct, ".mp3"),
			Model:    "tts-1",
		}, nil

	case "webhook":
		return callWebhookAdapter(ctx, settings.Media.TTSEndpoint, settings.Media.TTSAPIKey, job, "audio/mpeg", ".mp3", onProgress)

	default:
		return generatedMedia{}, fmt.Errorf("unknown tts adapter %q", adapter)
	}
}

func callWebhookAdapter(ctx context.Context, endpoint, apiKey string, job domain.MediaJob, defaultMime, defaultExt string, onProgress progressFn) (generatedMedia, error) {
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" {
		return generatedMedia{}, fmt.Errorf("未配置 %s Webhook 接口地址，请先在「模型与适配器设置」中填写或切换为 mock/openai_compat", job.Kind)
	}

	client := &http.Client{Timeout: 120 * time.Second}
	reqBody, _ := json.Marshal(map[string]any{
		"job_id":          job.ID,
		"project_id":      job.ProjectID,
		"kind":            job.Kind,
		"target_type":     job.TargetType,
		"target_id":       job.TargetID,
		"prompt":          job.Prompt,
		"negative_prompt": job.NegativePrompt,
		"params":          job.Params,
	})

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(reqBody))
	if err != nil {
		return generatedMedia{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	onProgress(20, "已向外部媒体 Webhook 提交任务...")
	resp, err := client.Do(req)
	if err != nil {
		return generatedMedia{}, fmt.Errorf("webhook 提交失败: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if resp.StatusCode >= 300 {
		return generatedMedia{}, fmt.Errorf("webhook http %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}

	var parsed struct {
		Status    string `json:"status"`
		TaskID    string `json:"task_id"`
		StatusURL string `json:"status_url"`
		URL       string `json:"url"`
		B64Data   string `json:"b64_data"`
		MimeType  string `json:"mime_type"`
		Progress  int    `json:"progress"`
		Error     string `json:"error"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return generatedMedia{}, fmt.Errorf("webhook 响应非合法 JSON: %w", err)
	}

	// Optional async polling loop when webhook returns task_id / status_url.
	if parsed.B64Data == "" && parsed.URL == "" && strings.TrimSpace(parsed.StatusURL) != "" {
		for attempt := 0; attempt < 60; attempt++ {
			select {
			case <-ctx.Done():
				return generatedMedia{}, ctx.Err()
			case <-time.After(3 * time.Second):
			}
			pollReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, parsed.StatusURL, nil)
			if apiKey != "" {
				pollReq.Header.Set("Authorization", "Bearer "+apiKey)
			}
			pResp, pErr := client.Do(pollReq)
			if pErr != nil {
				continue
			}
			pRaw, _ := io.ReadAll(io.LimitReader(pResp.Body, 4<<20))
			pResp.Body.Close()
			_ = json.Unmarshal(pRaw, &parsed)
			if parsed.Progress > 0 {
				onProgress(parsed.Progress, fmt.Sprintf("外部媒体渲染中 (%d%%)...", parsed.Progress))
			}
			st := strings.ToLower(parsed.Status)
			if st == "failed" || st == "error" {
				return generatedMedia{}, fmt.Errorf("外部渲染失败: %s", firstNonEmptyStr(parsed.Error, string(pRaw)))
			}
			if parsed.URL != "" || parsed.B64Data != "" || st == "succeeded" || st == "completed" {
				break
			}
		}
	}

	mime := firstNonEmptyStr(parsed.MimeType, defaultMime)
	if parsed.B64Data != "" {
		b, err := base64.StdEncoding.DecodeString(parsed.B64Data)
		if err != nil {
			return generatedMedia{}, fmt.Errorf("解码 webhook b64_data 失败: %w", err)
		}
		return generatedMedia{Data: b, MimeType: mime, Ext: extFromMime(mime, defaultExt), Model: "webhook"}, nil
	}
	if parsed.URL != "" {
		dlReq, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.URL, nil)
		if err != nil {
			return generatedMedia{}, err
		}
		dlResp, err := client.Do(dlReq)
		if err != nil {
			return generatedMedia{}, fmt.Errorf("下载 webhook 媒体文件失败: %w", err)
		}
		defer dlResp.Body.Close()
		b, err := io.ReadAll(io.LimitReader(dlResp.Body, 64<<20))
		if err != nil {
			return generatedMedia{}, err
		}
		if ct := dlResp.Header.Get("Content-Type"); ct != "" {
			mime = strings.Split(ct, ";")[0]
		}
		return generatedMedia{Data: b, MimeType: mime, Ext: extFromMime(mime, defaultExt), Model: "webhook"}, nil
	}
	return generatedMedia{}, fmt.Errorf("webhook 未返回 url 或 b64_data")
}

// renderCinematicSVG generates a stylized widescreen cinema storyboard/concept card locally.
func renderCinematicSVG(job domain.MediaJob, isVideo bool) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(job.TargetID + job.Prompt))
	seed := h.Sum32()

	palettes := [][3]string{
		{"#0d1522", "#1e3a5f", "#f59e0b"},
		{"#1a1219", "#4a1e3a", "#fb7185"},
		{"#0d1b18", "#184e43", "#2dd4bf"},
		{"#17141f", "#362863", "#a78bfa"},
		{"#1c140e", "#543118", "#fbbf24"},
	}
	p := palettes[int(seed)%len(palettes)]

	label := firstNonEmptyStr(job.TargetLabel, job.TargetID)
	tag := "KEYFRAME · STORYBOARD"
	if job.TargetType == "character" {
		tag = "CHARACTER PORTRAIT"
	} else if job.TargetType == "location" {
		tag = "ENVIRONMENT CONCEPT"
	}
	if isVideo {
		tag = "MOTION VIDEO PREVIEW"
	}

	shotMeta := ""
	if ss, ok := job.Params["shot_size"].(string); ok && ss != "" {
		shotMeta = ss
	}
	if cm, ok := job.Params["camera_movement"].(string); ok && cm != "" {
		if shotMeta != "" {
			shotMeta += " · " + cm
		} else {
			shotMeta = cm
		}
	}
	if shotMeta == "" {
		shotMeta = "16:9 CINEMASCOPE"
	}

	caption := truncateStr(strings.ReplaceAll(job.Prompt, "\n", " "), 84)
	cx := 280 + int(seed%400)
	cy := 140 + int((seed/7)%140)

	motionBadge := ""
	if isVideo {
		motionBadge = `<g transform="translate(450,210)">
  <circle cx="30" cy="30" r="30" fill="#00000088" stroke="` + p[2] + `" stroke-width="2.5"/>
  <polygon points="24,18 46,30 24,42" fill="` + p[2] + `"/>
</g>`
	}

	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 960 540" width="960" height="540">
  <defs>
    <linearGradient id="bg" x1="0" y1="0" x2="1" y2="1">
      <stop offset="0%%" stop-color="%s"/>
      <stop offset="60%%" stop-color="%s"/>
      <stop offset="100%%" stop-color="#07090e"/>
    </linearGradient>
    <radialGradient id="glow" cx="50%%" cy="50%%" r="55%%">
      <stop offset="0%%" stop-color="%s" stop-opacity="0.42"/>
      <stop offset="100%%" stop-color="%s" stop-opacity="0"/>
    </radialGradient>
  </defs>
  <rect width="960" height="540" fill="url(#bg)"/>
  <circle cx="%d" cy="%d" r="240" fill="url(#glow)"/>
  <path d="M0 390 Q240 310 480 370 T960 340 L960 540 L0 540 Z" fill="#05070c" opacity="0.72"/>
  <path d="M0 430 Q300 380 620 420 T960 400 L960 540 L0 540 Z" fill="#030508" opacity="0.9"/>
  <rect x="0" y="0" width="960" height="46" fill="#000000aa"/>
  <rect x="0" y="476" width="960" height="64" fill="#000000cc"/>
  <line x1="320" y1="46" x2="320" y2="476" stroke="#ffffff14" stroke-dasharray="4 6"/>
  <line x1="640" y1="46" x2="640" y2="476" stroke="#ffffff14" stroke-dasharray="4 6"/>
  <line x1="0" y1="190" x2="960" y2="190" stroke="#ffffff12" stroke-dasharray="4 6"/>
  <line x1="0" y1="332" x2="960" y2="332" stroke="#ffffff12" stroke-dasharray="4 6"/>
  %s
  <rect x="24" y="11" width="12" height="24" rx="2" fill="%s"/>
  <text x="48" y="29" fill="#f8fafc" font-family="Segoe UI, PingFang SC, sans-serif" font-size="16" font-weight="700">%s</text>
  <text x="936" y="29" text-anchor="end" fill="%s" font-family="Consolas, monospace" font-size="13" font-weight="600">%s · %s</text>
  <text x="28" y="512" fill="#e2e8f0" font-family="Segoe UI, PingFang SC, sans-serif" font-size="14">%s</text>
</svg>`,
		p[0], p[1], p[2], p[0], cx, cy, motionBadge,
		p[2], html.EscapeString(label), p[2], html.EscapeString(tag), html.EscapeString(shotMeta), html.EscapeString(caption))
}

// generateMockWAV synthesizes a gentle 16-bit PCM WAV chime so browser <audio> plays cleanly.
func generateMockWAV(durationSec float64) []byte {
	const sampleRate = 22050
	numSamples := int(float64(sampleRate) * durationSec)
	dataSize := numSamples * 2

	buf := bytes.NewBuffer(make([]byte, 0, 44+dataSize))
	buf.WriteString("RIFF")
	_ = binary.Write(buf, binary.LittleEndian, uint32(36+dataSize))
	buf.WriteString("WAVEfmt ")
	_ = binary.Write(buf, binary.LittleEndian, uint32(16))
	_ = binary.Write(buf, binary.LittleEndian, uint16(1)) // PCM
	_ = binary.Write(buf, binary.LittleEndian, uint16(1)) // Mono
	_ = binary.Write(buf, binary.LittleEndian, uint32(sampleRate))
	_ = binary.Write(buf, binary.LittleEndian, uint32(sampleRate*2))
	_ = binary.Write(buf, binary.LittleEndian, uint16(2))
	_ = binary.Write(buf, binary.LittleEndian, uint16(16))
	buf.WriteString("data")
	_ = binary.Write(buf, binary.LittleEndian, uint32(dataSize))

	for i := 0; i < numSamples; i++ {
		t := float64(i) / float64(sampleRate)
		env := math.Exp(-3.2 * t)
		sample := 0.25 * env * (math.Sin(2*math.Pi*440*t) + 0.5*math.Sin(2*math.Pi*660*t))
		_ = binary.Write(buf, binary.LittleEndian, int16(sample*32767))
	}
	return buf.Bytes()
}

// synthesizeWindowsTTS uses Windows built-in System.Speech (Microsoft Huihui zh-CN) to generate
// real spoken Chinese WAV audio with zero external dependencies or API keys.
func synthesizeWindowsTTS(ctx context.Context, text, voiceHint string) ([]byte, error) {
	if runtime.GOOS != "windows" {
		return nil, fmt.Errorf("windows_tts is only supported on Windows")
	}
	clean := strings.TrimSpace(text)
	if clean == "" {
		clean = "暂无台词"
	}
	tmpDir := os.TempDir()
	outPath := filepath.Join(tmpDir, fmt.Sprintf("novelfilm_tts_%d.wav", time.Now().UnixNano()))
	defer os.Remove(outPath)

	textB64 := base64.StdEncoding.EncodeToString([]byte(clean))
	voiceB64 := base64.StdEncoding.EncodeToString([]byte(strings.TrimSpace(voiceHint)))
	outB64 := base64.StdEncoding.EncodeToString([]byte(outPath))

	script := fmt.Sprintf(`
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Speech
$synth = New-Object System.Speech.Synthesis.SpeechSynthesizer
$hint = [System.Text.Encoding]::UTF8.GetString([System.Convert]::FromBase64String('%s'))
$voices = $synth.GetInstalledVoices()
$picked = $null
if ($hint) {
  $picked = $voices | Where-Object { $_.VoiceInfo.Name -like "*$hint*" -or $_.VoiceInfo.Culture.Name -like "*$hint*" } | Select-Object -First 1
}
if (-not $picked) {
  $picked = $voices | Where-Object { $_.VoiceInfo.Culture.Name -like "zh*" } | Select-Object -First 1
}
if ($picked) { $synth.SelectVoice($picked.VoiceInfo.Name) }
$synth.Rate = 0
$outFile = [System.Text.Encoding]::UTF8.GetString([System.Convert]::FromBase64String('%s'))
$txt = [System.Text.Encoding]::UTF8.GetString([System.Convert]::FromBase64String('%s'))
$synth.SetOutputToWaveFile($outFile)
$synth.Speak($txt)
$synth.Dispose()
`, voiceB64, outB64, textB64)

	cmd := exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-Command", script)
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("powershell tts: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		return nil, err
	}
	if len(data) < 64 {
		return nil, fmt.Errorf("empty wav output")
	}
	return data, nil
}

func extFromMime(mime, fallback string) string {
	m := strings.ToLower(strings.TrimSpace(strings.Split(mime, ";")[0]))
	switch m {
	case "image/png":
		return ".png"
	case "image/jpeg", "image/jpg":
		return ".jpg"
	case "image/webp":
		return ".webp"
	case "image/svg+xml":
		return ".svg"
	case "video/mp4":
		return ".mp4"
	case "video/webm":
		return ".webm"
	case "audio/mpeg", "audio/mp3":
		return ".mp3"
	case "audio/wav", "audio/x-wav":
		return ".wav"
	default:
		return fallback
	}
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func truncateStr(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}
