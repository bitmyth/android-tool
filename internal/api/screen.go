package api

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"os/exec"
	"strconv"
	"sync"
	"time"

	"androidtool/internal/thumb"
)

var (
	ffmpegOnce sync.Once
	ffmpegBin  string
)

// ffmpegPath 探测本机 ffmpeg；找不到时只能用轮询截屏模式。
func ffmpegPath() string {
	ffmpegOnce.Do(func() {
		if p, err := exec.LookPath("ffmpeg"); err == nil {
			ffmpegBin = p
		}
	})
	return ffmpegBin
}

// acquireScreen 保证同一时刻只有一路投屏在采屏，避免把 adb 链路打满。
func (s *Server) acquireScreen() bool {
	select {
	case s.screenSem <- struct{}{}:
		return true
	default:
		return false
	}
}

func (s *Server) releaseScreen() { <-s.screenSem }

// captureScreenJPEG 截一张屏，缩放为 maxW 宽的 JPEG。
func (s *Server) captureScreenJPEG(ctx context.Context, maxW, quality int) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	png, err := s.adb.Screenshot(ctx)
	if err != nil {
		return nil, err
	}
	img, _, err := image.Decode(bytes.NewReader(png))
	if err != nil {
		return nil, fmt.Errorf("解码截图失败: %w", err)
	}
	return thumb.Resize(img, maxW, quality)
}

func screenParams(r *http.Request) (width, quality, fps int, mode string) {
	q := r.URL.Query()
	width, _ = strconv.Atoi(q.Get("w"))
	quality, _ = strconv.Atoi(q.Get("q"))
	fps, _ = strconv.Atoi(q.Get("fps"))
	mode = q.Get("mode")
	if mode != "quality" && mode != "smooth" {
		mode = "auto"
	}
	return clampInt(width, 180, 1440, 540),
		clampInt(quality, 30, 95, 72),
		clampInt(fps, 1, 10, 4),
		mode
}

// jpegQuality 把 30–95 的"质量"折算成 ffmpeg 的 -q:v（1–31，越小越清晰）。
func jpegQuality(quality int) int {
	return 31 - (clampInt(quality, 30, 95, 72)-30)*20/65
}

// handleScreenMeta 汇报投屏能力，前端据此决定默认模式。
func (s *Server) handleScreenMeta(w http.ResponseWriter, r *http.Request) {
	bin := ffmpegPath()
	writeJSON(w, map[string]any{
		"ffmpeg":     bin,
		"smooth":     bin != "",
		"quality":    "screencap 轮询（纯标准库，随设备截屏速度，通常 0.3–1.5fps）",
		"smoothHint": "screenrecord H.264 + 本机 ffmpeg 转码，约 25fps",
	})
}

// handleScreenFrame 返回当前屏幕的一帧 JPEG。
func (s *Server) handleScreenFrame(w http.ResponseWriter, r *http.Request) {
	width, quality, _, _ := screenParams(r)
	if !s.acquireScreen() {
		writeErr(w, http.StatusTooManyRequests, "投屏进行中，请稍后再试")
		return
	}
	defer s.releaseScreen()

	frame, err := s.captureScreenJPEG(r.Context(), width, quality)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Length", strconv.Itoa(len(frame)))
	if r.URL.Query().Get("download") == "1" {
		name := time.Now().Format("screen-20060102-150405") + ".jpg"
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	}
	_, _ = w.Write(frame)
}

// handleScreenStream 以 MJPEG（multipart/x-mixed-replace）持续推送屏幕画面。
// 先用一张 screencap 立即出图，再尽量切到 screenrecord H.264 的实时流；
// 实时流不可用或结束时用轮询截屏兜底，客户端不需要重连。
func (s *Server) handleScreenStream(w http.ResponseWriter, r *http.Request) {
	width, quality, fps, mode := screenParams(r)
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "当前服务不支持流式输出")
		return
	}
	if mode == "auto" {
		if ffmpegPath() != "" {
			mode = "smooth"
		} else {
			mode = "quality"
		}
	}
	if !s.acquireScreen() {
		writeErr(w, http.StatusConflict, "已有投屏连接在运行")
		return
	}
	defer s.releaseScreen()

	ctx := r.Context()
	prime, err := s.captureScreenJPEG(ctx, width, quality)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}

	w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary=frame")
	w.Header().Set("Cache-Control", "no-store, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	writePart := newPartWriter(w, flusher)
	if err := writePart(prime); err != nil {
		return
	}

	if mode == "smooth" && ffmpegPath() != "" {
		if !s.streamSmooth(ctx, writePart, width, quality) || ctx.Err() != nil {
			return
		}
	}
	s.streamPoll(ctx, writePart, width, quality, fps)
}

func newPartWriter(w http.ResponseWriter, flusher http.Flusher) func([]byte) error {
	return func(body []byte) error {
		if _, err := fmt.Fprintf(w, "--frame\r\nContent-Type: image/jpeg\r\nContent-Length: %d\r\n\r\n", len(body)); err != nil {
			return err
		}
		if _, err := w.Write(body); err != nil {
			return err
		}
		if _, err := w.Write([]byte("\r\n")); err != nil {
			return err
		}
		flusher.Flush()
		return nil
	}
}

// streamPoll 轮询 screencap：设备截一张、服务端缩一张、推一帧。
func (s *Server) streamPoll(ctx context.Context, writePart func([]byte) error, width, quality, fps int) {
	interval := time.Second / time.Duration(fps)
	fails := 0
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		start := time.Now()
		next, err := s.captureScreenJPEG(ctx, width, quality)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			if fails++; fails > 5 {
				return
			}
			time.Sleep(400 * time.Millisecond)
			continue
		}
		fails = 0
		if err := writePart(next); err != nil {
			return
		}
		if wait := interval - time.Since(start); wait > 0 {
			time.Sleep(wait)
		}
	}
}

// streamSmooth 用设备 screenrecord 的 H.264 + 本机 ffmpeg 转 JPEG，接近实时。
// 返回 true 表示实时流本轮跑过（哪怕只出过一帧），false 表示这条路走不通、该交给轮询。
func (s *Server) streamSmooth(ctx context.Context, writePart func([]byte) error, width, quality int) bool {
	worked := false
	for ctx.Err() == nil {
		frames, cleanup, ok := s.startSmooth(ctx, width, quality)
		if !ok {
			return worked
		}
		n := 0
		for frame := range frames {
			if ctx.Err() != nil {
				break
			}
			if err := writePart(frame); err != nil {
				cleanup()
				return true
			}
			n++
		}
		cleanup()
		if n == 0 {
			return worked
		}
		worked = true
		time.Sleep(200 * time.Millisecond) // screenrecord 到期退出，重新拉流
	}
	return worked
}

// startSmooth 启动一轮 screenrecord + ffmpeg，通过 channel 吐出 JPEG 帧。
// 取帧协程在通道满时丢帧，避免阻塞拖慢整条链路；通道关闭表示这一轮结束。
func (s *Server) startSmooth(ctx context.Context, width, quality int) (<-chan []byte, func(), bool) {
	bin := ffmpegPath()
	if bin == "" {
		return nil, func() {}, false
	}
	h264, err := s.adb.ExecOut(ctx, "screenrecord --output-format=h264 --bit-rate 4000000 --time-limit 0 -")
	if err != nil {
		return nil, func() {}, false
	}
	// -probesize/-analyzeduration 压到很小可把首帧延迟从 2.5s 降到 0.5~1.9s；
	// 但再小（32 字节）会让 ffmpeg 丢掉起始的 SPS/IDR，报 "Missing reference picture" 解不出画面
	ff := exec.CommandContext(ctx, bin,
		"-hide_banner", "-loglevel", "error",
		"-f", "h264", "-probesize", "100000", "-analyzeduration", "0", "-i", "pipe:0",
		"-an",
		"-vf", fmt.Sprintf("scale=%d:-2", width),
		"-q:v", strconv.Itoa(jpegQuality(quality)),
		"-f", "mjpeg", "-",
	)
	ff.Stdin = h264
	out, err := ff.StdoutPipe()
	if err != nil {
		h264.Close()
		return nil, func() {}, false
	}
	if err := ff.Start(); err != nil {
		h264.Close()
		return nil, func() {}, false
	}

	frames := make(chan []byte, 4)
	go func() {
		defer close(frames)
		reader := bufio.NewReaderSize(out, 1<<20)
		for {
			frame, err := readJPEG(reader)
			if err != nil {
				return
			}
			select {
			case frames <- frame:
			default: // 通道满，丢这一帧，保持低延迟
			}
		}
	}()

	cleanup := func() {
		if ff.Process != nil {
			_ = ff.Process.Kill()
		}
		_ = ff.Wait()
		_ = h264.Close()
	}
	return frames, cleanup, true
}

// readJPEG 从连续的 MJPEG 字节流里切出一帧（FFD8 … FFD9）。
func readJPEG(r *bufio.Reader) ([]byte, error) {
	buf := make([]byte, 0, 64<<10)
	for { // 找 SOI
		b, err := r.ReadByte()
		if err != nil {
			return nil, err
		}
		if b != 0xFF {
			continue
		}
		b2, err := r.ReadByte()
		if err != nil {
			return nil, err
		}
		if b2 == 0xD8 {
			buf = append(buf, 0xFF, 0xD8)
			break
		}
	}
	for { // 读到 EOI
		b, err := r.ReadByte()
		if err != nil {
			return nil, err
		}
		buf = append(buf, b)
		if b != 0xFF {
			continue
		}
		b2, err := r.ReadByte()
		if err != nil {
			return nil, err
		}
		buf = append(buf, b2)
		if b2 == 0xD9 {
			return buf, nil
		}
	}
}
