package api

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"androidtool/internal/adb"
)

// handleVideoCover 返回视频封面（JPEG）。
// 首选 MediaProvider 的缩略图通道（系统直接解首帧，最省流量），
// 拿不到时再用本机 ffmpeg 读本服务的视频流抽一帧兜底。
func (s *Server) handleVideoCover(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	p := strings.TrimSpace(q.Get("path"))
	id := atoi(q.Get("id"))
	w0 := clampInt(atoi(q.Get("w")), 96, 1280, 480)
	if id <= 0 && p == "" {
		writeErr(w, http.StatusBadRequest, "缺少 id 或 path 参数")
		return
	}
	if p != "" && !adb.IsVideoPath(p) {
		writeErr(w, http.StatusBadRequest, "不是视频文件")
		return
	}

	key := fmt.Sprintf("vcover|%d|%s|%s|%d", id, p, q.Get("v"), w0)
	if data, ok := s.thumbs.Get(key); ok {
		writeCover(w, data)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()

	select {
	case s.coverSem <- struct{}{}:
		defer func() { <-s.coverSem }()
	case <-ctx.Done():
		writeErr(w, http.StatusServiceUnavailable, "封面生成繁忙，请稍后再试")
		return
	}

	var raw []byte
	var terr error
	if id > 0 {
		raw, terr = s.adb.VideoThumb(ctx, "", int64(id))
	}
	if len(raw) == 0 && p != "" {
		raw, terr = s.videoFrameFallback(ctx, p, w0)
	}
	if len(raw) == 0 {
		msg := "无法生成封面"
		if terr != nil {
			msg = terr.Error()
		}
		writeErr(w, http.StatusNotFound, msg)
		return
	}

	out := raw
	if img, _, derr := image.Decode(bytes.NewReader(raw)); derr == nil {
		if resized, rerr := thumbResize(img, w0); rerr == nil {
			out = resized
		}
	}
	s.thumbs.Put(key, out)
	writeCover(w, out)
}

func writeCover(w http.ResponseWriter, data []byte) {
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "public, max-age=604800")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	_, _ = w.Write(data)
}

// videoFrameFallback 让本机 ffmpeg 读本服务的视频流抽首帧。
// 走 HTTP 而不是直连 adb，是因为 ffmpeg 需要能随机寻址：
// 相机录的 mp4 的 moov 在文件尾部，只有支持 Range 的输入才能既拿到索引又不必传整个文件。
// 只在系统缩略图通道不可用时使用（要求本机装了 ffmpeg）。
func (s *Server) videoFrameFallback(ctx context.Context, p string, width int) ([]byte, error) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, fmt.Errorf("手机没给封面，本机也没装 ffmpeg")
	}
	base := s.loopbackBase()
	if base == "" {
		return nil, fmt.Errorf("取不到本机服务地址，无法抽帧")
	}

	ctx2, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()

	stream := base + "/api/media/video/stream?path=" + url.QueryEscape(p)
	cmd := exec.CommandContext(ctx2, ff,
		"-hide_banner", "-nostdin", "-v", "error",
		"-i", stream,
		"-frames:v", "1",
		"-vf", fmt.Sprintf("scale=%d:-2", width),
		"-f", "image2pipe", "-vcodec", "mjpeg", "pipe:1",
	)
	// 本机常有全局 http_proxy，ffmpeg 会照着走代理去请求 127.0.0.1，必须绕开
	cmd.Env = noProxyEnv()
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb

	if err := cmd.Run(); err != nil {
		if out.Len() > 0 {
			return out.Bytes(), nil
		}
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("抽帧失败：%s", firstLine(msg))
	}
	if out.Len() == 0 {
		return nil, fmt.Errorf("抽帧失败：ffmpeg 没有输出")
	}
	return out.Bytes(), nil
}

// loopbackBase 拼出本机服务地址（监听 0.0.0.0 时换成本机回环地址）。
func (s *Server) loopbackBase() string {
	addr := strings.TrimSpace(s.cfg.Addr)
	if addr == "" {
		return ""
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "http://" + addr
	}
	if host == "" || host == "0.0.0.0" || host == "::" || host == "[::]" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}

// noProxyEnv 复制当前环境变量并去掉代理设置，让 ffmpeg 直连本机回环。
func noProxyEnv() []string {
	drop := map[string]bool{
		"http_proxy": true, "https_proxy": true, "all_proxy": true,
		"ftp_proxy": true, "no_proxy": true,
	}
	env := make([]string, 0, len(os.Environ())+2)
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if drop[strings.ToLower(k)] {
			continue
		}
		env = append(env, kv)
	}
	return append(env, "no_proxy=*", "NO_PROXY=*")
}

func firstLine(s string) string {
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		return s[:i]
	}
	return s
}
