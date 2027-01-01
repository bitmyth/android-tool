package api

import (
	"bufio"
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// recorder 记录投屏页发出的操作命令，形成可保存、可重放的 adb shell 脚本。
// 只保留「input ...」这类可重复执行的命令，外加 sleep 还原操作间隔。
type recorder struct {
	mu      sync.Mutex
	active  bool
	started time.Time
	serial  string
	w, h    int
	lines   []string
	lastAt  time.Time
	steps   int
}

func (r *recorder) start(serial string, w, h int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.active = true
	r.started = time.Now()
	r.serial = serial
	r.w, r.h = w, h
	r.lines = nil
	r.lastAt = time.Time{}
	r.steps = 0
}

func (r *recorder) stop() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.active = false
}

func (r *recorder) reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.active = false
	r.lines = nil
	r.steps = 0
	r.lastAt = time.Time{}
}

// add 追加一条命令；距上一条超过 0.4 秒时补一条 sleep，重放时保持原有节奏。
func (r *recorder) add(cmd string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.active || cmd == "" {
		return
	}
	now := time.Now()
	if !r.lastAt.IsZero() {
		gap := now.Sub(r.lastAt).Seconds()
		if gap >= 0.4 {
			if gap > 5 {
				gap = 5
			}
			r.lines = append(r.lines, fmt.Sprintf("sleep %.1f", gap))
		}
	}
	r.lastAt = now
	r.lines = append(r.lines, cmd)
	r.steps++
}

type recordState struct {
	Recording bool     `json:"recording"`
	StartedAt string   `json:"startedAt"`
	Serial    string   `json:"serial"`
	W         int      `json:"w"`
	H         int      `json:"h"`
	Steps     int      `json:"steps"`
	Total     int      `json:"total"`
	Lines     []string `json:"lines"`
}

func (r *recorder) snapshot(since int) recordState {
	r.mu.Lock()
	defer r.mu.Unlock()
	st := recordState{
		Recording: r.active,
		Serial:    r.serial,
		W:         r.w,
		H:         r.h,
		Steps:     r.steps,
		Total:     len(r.lines),
		Lines:     []string{},
	}
	if !r.started.IsZero() {
		st.StartedAt = r.started.Format("2006-01-02 15:04:05")
	}
	if since < 0 {
		since = 0
	}
	if since < len(r.lines) {
		st.Lines = append([]string{}, r.lines[since:]...)
	}
	return st
}

// script 渲染成可直接 `sh` 执行的脚本：注释头 + adb shell 命令 + sleep。
func (r *recorder) script() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	b.WriteString("# Android 工具箱 · 投屏操作录制\n")
	if !r.started.IsZero() {
		b.WriteString("# 录制时间: " + r.started.Format("2006-01-02 15:04:05") + "\n")
	}
	if r.serial != "" {
		b.WriteString("# 设备: " + r.serial + "\n")
	}
	if r.w > 0 && r.h > 0 {
		b.WriteString(fmt.Sprintf("# 分辨率: %dx%d（像素坐标，换设备或改分辨率后需要重新换算）\n", r.w, r.h))
	}
	b.WriteString(fmt.Sprintf("# 操作数: %d\n\n", r.steps))
	for _, line := range r.lines {
		if strings.HasPrefix(line, "sleep ") {
			b.WriteString(line + "\n")
			continue
		}
		b.WriteString("adb shell " + line + "\n")
	}
	return b.String()
}

// ---- HTTP 接口 ----

func (s *Server) handleRecordStart(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	wd, hd, err := s.adb.ScreenDims(ctx)
	if err != nil {
		wd, hd = 0, 0
	}
	s.rec.start(s.adb.Serial(), wd, hd)
	writeJSON(w, map[string]any{"ok": true, "w": wd, "h": hd, "serial": s.adb.Serial()})
}

func (s *Server) handleRecordStop(w http.ResponseWriter, r *http.Request) {
	s.rec.stop()
	writeJSON(w, map[string]any{"ok": true, "total": s.rec.snapshot(0).Total})
}

func (s *Server) handleRecordReset(w http.ResponseWriter, r *http.Request) {
	s.rec.reset()
	writeJSON(w, map[string]any{"ok": true})
}

func (s *Server) handleRecordState(w http.ResponseWriter, r *http.Request) {
	since, _ := strconv.Atoi(r.URL.Query().Get("since"))
	writeJSON(w, s.rec.snapshot(since))
}

func (s *Server) handleRecordScript(w http.ResponseWriter, r *http.Request) {
	text := ""
	name := "record-" + time.Now().Format("20060102-150405") + ".sh"
	if f := r.URL.Query().Get("file"); f != "" {
		body, err := s.readRecording(f)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		text = body
		name = sanitizeScriptName(f) + ".sh"
	} else {
		text = s.rec.script()
	}
	w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	}
	_, _ = w.Write([]byte(text))
}

// recordingsDir 返回录制脚本存放目录。
func (s *Server) recordingsDir() (string, error) {
	return s.ensureData(filepath.Join("recordings"))
}

var scriptNameRe = regexp.MustCompile(`[^a-zA-Z0-9_.\-]+`)

func sanitizeScriptName(name string) string {
	name = strings.TrimSuffix(strings.TrimSpace(name), ".sh")
	name = scriptNameRe.ReplaceAllString(name, "_")
	name = strings.Trim(name, "_")
	if name == "" {
		name = "record"
	}
	if len(name) > 60 {
		name = name[:60]
	}
	return name
}

func (s *Server) readRecording(name string) (string, error) {
	dir, err := s.recordingsDir()
	if err != nil {
		return "", err
	}
	base := sanitizeScriptName(filepath.Base(name))
	p := filepath.Join(dir, base+".sh")
	b, err := os.ReadFile(p)
	if err != nil {
		return "", fmt.Errorf("读取脚本失败: %w", err)
	}
	return string(b), nil
}

func (s *Server) handleRecordSave(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
		Text string `json:"text"`
	}
	_ = readJSON(r, &req)
	dir, err := s.recordingsDir()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	name := sanitizeScriptName(req.Name)
	if strings.TrimSpace(req.Name) == "" {
		name = "record-" + time.Now().Format("20060102-150405")
	}
	text := req.Text
	if text == "" {
		text = s.rec.script()
	}
	p := filepath.Join(dir, name+".sh")
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, map[string]any{"ok": true, "name": name, "file": p})
}

func (s *Server) handleRecordFiles(w http.ResponseWriter, r *http.Request) {
	dir, err := s.recordingsDir()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	type item struct {
		Name    string `json:"name"`
		Size    int64  `json:"size"`
		Mtime   string `json:"mtime"`
		Steps   int    `json:"steps"`
		Seconds int    `json:"seconds"`
	}
	out := []item{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sh") {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		steps, secs := countScriptSteps(string(b))
		out = append(out, item{
			Name:    strings.TrimSuffix(e.Name(), ".sh"),
			Size:    fi.Size(),
			Mtime:   fi.ModTime().Format("2006-01-02 15:04"),
			Steps:   steps,
			Seconds: secs,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Mtime > out[j].Mtime })
	writeJSON(w, map[string]any{"files": out})
}

func (s *Server) handleRecordDelete(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if err := readJSON(r, &req); err != nil || strings.TrimSpace(req.Name) == "" {
		writeErr(w, http.StatusBadRequest, "参数错误")
		return
	}
	dir, err := s.recordingsDir()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	p := filepath.Join(dir, sanitizeScriptName(req.Name)+".sh")
	if err := os.Remove(p); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

// 允许重放的 input 子命令白名单。
var replayVerbRe = regexp.MustCompile(`^input (tap|swipe|keyevent|keycombination|text|draganddrop|motionevent|scroll)\b`)
var metaCharsRe = regexp.MustCompile("[;&|$`<>()\\r\\n]")

// normalizeStep 把一行脚本规整成可执行的 shell 命令。
// 返回 kind: cmd（要执行）、sleep（要等待）、skip（注释/空行）。
func normalizeStep(line string) (kind string, value string, arg float64) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return "skip", "", 0
	}
	if strings.HasPrefix(line, "sleep ") {
		v, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimPrefix(line, "sleep ")), 64)
		if err != nil || v < 0 {
			return "skip", "", 0
		}
		if v > 10 {
			v = 10
		}
		return "sleep", "", v
	}
	cmd := line
	if strings.HasPrefix(cmd, "adb shell ") {
		cmd = strings.TrimSpace(strings.TrimPrefix(cmd, "adb shell "))
	} else if strings.HasPrefix(cmd, "adb -s ") {
		if i := strings.Index(cmd, " input "); i >= 0 {
			cmd = strings.TrimSpace(cmd[i+1:])
		}
	}
	if !replayVerbRe.MatchString(cmd) || metaCharsRe.MatchString(cmd) {
		return "skip", "", 0
	}
	return "cmd", cmd, 0
}

func countScriptSteps(text string) (steps int, seconds int) {
	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		kind, _, arg := normalizeStep(sc.Text())
		switch kind {
		case "cmd":
			steps++
		case "sleep":
			seconds += int(arg)
		}
	}
	return steps, seconds
}

// handleRecordReplay 逐行执行脚本，用 NDJSON 推送进度。
func (s *Server) handleRecordReplay(w http.ResponseWriter, r *http.Request) {
	var req struct {
		File  string   `json:"file"`
		Lines []string `json:"lines"`
		Delay int      `json:"delay"` // 每条命令之间的最小间隔（毫秒）
	}
	_ = readJSON(r, &req)

	var text string
	if strings.TrimSpace(req.File) != "" {
		body, err := s.readRecording(req.File)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		text = body
	} else if len(req.Lines) > 0 {
		text = strings.Join(req.Lines, "\n")
	} else {
		text = s.rec.script() // 没给脚本就重放当前录制内容
	}

	type step struct {
		kind string
		cmd  string
		arg  float64
	}
	var steps []step
	sc := bufio.NewScanner(strings.NewReader(text))
	sc.Buffer(make([]byte, 1024*1024), 1024*1024)
	for sc.Scan() {
		k, v, a := normalizeStep(sc.Text())
		if k == "skip" {
			continue
		}
		steps = append(steps, step{kind: k, cmd: v, arg: a})
	}
	if len(steps) == 0 {
		writeErr(w, http.StatusBadRequest, "脚本里没有可执行的命令")
		return
	}

	delay := req.Delay
	if delay < 0 {
		delay = 0
	}
	if delay > 2000 {
		delay = 2000
	}

	select {
	case s.replaySem <- struct{}{}:
		defer func() { <-s.replaySem }()
	default:
		writeErr(w, http.StatusConflict, "已有脚本在重放，请等它跑完")
		return
	}

	st := newStreamer(w)
	st.send(map[string]any{"type": "start", "total": len(steps)})
	for i, sp := range steps {
		if r.Context().Err() != nil {
			return
		}
		if sp.kind == "sleep" {
			time.Sleep(time.Duration(sp.arg * float64(time.Second)))
			st.progress(i+1, len(steps), fmt.Sprintf("sleep %.1fs", sp.arg))
			continue
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		_, err := s.adb.Shell(ctx, sp.cmd)
		cancel()
		if err != nil {
			st.fail(fmt.Errorf("第 %d 步失败（%s）: %v", i+1, sp.cmd, err))
			return
		}
		st.progress(i+1, len(steps), sp.cmd)
		if delay > 0 {
			time.Sleep(time.Duration(delay) * time.Millisecond)
		}
	}
	cmds := 0
	for _, sp := range steps {
		if sp.kind == "cmd" {
			cmds++
		}
	}
	st.done(map[string]any{"steps": cmds})
}
