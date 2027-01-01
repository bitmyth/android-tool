package api

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"time"

	"androidtool/internal/adb"
)

// 友好按键名 → Android KEYCODE。
var keyAlias = map[string]string{
	"HOME": "KEYCODE_HOME", "BACK": "KEYCODE_BACK", "MENU": "KEYCODE_MENU",
	"POWER": "KEYCODE_POWER", "WAKEUP": "KEYCODE_WAKEUP", "SLEEP": "KEYCODE_SLEEP",
	"APP_SWITCH": "KEYCODE_APP_SWITCH", "VOLUME_UP": "KEYCODE_VOLUME_UP", "VOLUME_DOWN": "KEYCODE_VOLUME_DOWN",
	"ENTER": "KEYCODE_ENTER", "DEL": "KEYCODE_DEL", "BACKSPACE": "KEYCODE_DEL",
	"FORWARD_DEL": "KEYCODE_FORWARD_DEL", "DELETE": "KEYCODE_FORWARD_DEL",
	"TAB": "KEYCODE_TAB", "SPACE": "KEYCODE_SPACE", "ESCAPE": "KEYCODE_ESCAPE",
	"UP": "KEYCODE_DPAD_UP", "DOWN": "KEYCODE_DPAD_DOWN", "LEFT": "KEYCODE_DPAD_LEFT", "RIGHT": "KEYCODE_DPAD_RIGHT",
	"CENTER": "KEYCODE_DPAD_CENTER", "MOVE_HOME": "KEYCODE_MOVE_HOME", "MOVE_END": "KEYCODE_MOVE_END",
	"PAGE_UP": "KEYCODE_PAGE_UP", "PAGE_DOWN": "KEYCODE_PAGE_DOWN",
	"CTRL": "KEYCODE_CTRL_LEFT", "ALT": "KEYCODE_ALT_LEFT", "SHIFT": "KEYCODE_SHIFT_LEFT", "META": "KEYCODE_META_LEFT",
	"PASTE": "KEYCODE_PASTE", "COPY": "KEYCODE_COPY", "CUT": "KEYCODE_CUT", "SELECT_ALL": "KEYCODE_SELECT_ALL",
	"SEARCH": "KEYCODE_SEARCH", "CAMERA": "KEYCODE_CAMERA", "NOTIFICATION": "KEYCODE_NOTIFICATION",
}

var keycodeRe = regexp.MustCompile(`^KEYCODE_[A-Z0-9_]{1,48}$`)

// resolveKey 把请求里的按键名解析成 KEYCODE；非法名字一律拒绝。
func resolveKey(name string) (string, bool) {
	n := strings.ToUpper(strings.TrimSpace(name))
	if n == "" {
		return "", false
	}
	if code, ok := keyAlias[n]; ok {
		return code, true
	}
	if keycodeRe.MatchString(n) {
		return n, true
	}
	return "", false
}

// handleKey 发送按键；keys 有多个时按组合键发送（Ctrl+A 之类）。
func (s *Server) handleKey(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Key  string   `json:"key"`
		Keys []string `json:"keys"`
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数错误")
		return
	}
	names := req.Keys
	if len(names) == 0 && req.Key != "" {
		names = []string{req.Key}
	}
	if len(names) == 0 || len(names) > 4 {
		writeErr(w, http.StatusBadRequest, "按键数量不合法")
		return
	}
	codes := make([]string, 0, len(names))
	for _, n := range names {
		code, ok := resolveKey(n)
		if !ok {
			writeErr(w, http.StatusBadRequest, "不支持的按键: "+n)
			return
		}
		codes = append(codes, code)
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	var err error
	if len(codes) == 1 {
		err = s.adb.KeyEvent(ctx, codes[0])
	} else {
		err = s.adb.KeyCombination(ctx, codes, 60)
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if len(codes) == 1 {
		s.rec.add(adb.KeyCmd(codes[0]))
	} else {
		s.rec.add(adb.KeyCombinationCmd(codes, 60))
	}
	writeJSON(w, map[string]any{"ok": true, "codes": codes})
}

// inputPoint 把归一化坐标（0–1）按当前分辨率换算成像素坐标。
func (s *Server) inputPoint(r *http.Request, nx, ny float64, fw, fh int) (int, int, error) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	return s.adb.ScreenPoint(ctx, nx, ny, fw, fh)
}

// handleTap 在画面坐标处点击。
func (s *Server) handleTap(w http.ResponseWriter, r *http.Request) {
	var req struct {
		NX float64 `json:"nx"`
		NY float64 `json:"ny"`
		FW int     `json:"fw"`
		FH int     `json:"fh"`
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数错误")
		return
	}
	x, y, err := s.inputPoint(r, req.NX, req.NY, req.FW, req.FH)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if err := s.adb.Tap(ctx, x, y); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.rec.add(adb.TapCmd(x, y))
	writeJSON(w, map[string]any{"ok": true, "x": x, "y": y})
}

// handleSwipe 从一点滑到另一点。
func (s *Server) handleSwipe(w http.ResponseWriter, r *http.Request) {
	var req struct {
		NX1      float64 `json:"nx1"`
		NY1      float64 `json:"ny1"`
		NX2      float64 `json:"nx2"`
		NY2      float64 `json:"ny2"`
		FW       int     `json:"fw"`
		FH       int     `json:"fh"`
		Duration int     `json:"duration"`
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数错误")
		return
	}
	x1, y1, err := s.inputPoint(r, req.NX1, req.NY1, req.FW, req.FH)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	x2, y2, err := s.inputPoint(r, req.NX2, req.NY2, req.FW, req.FH)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	if err := s.adb.Swipe(ctx, x1, y1, x2, y2, req.Duration); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.rec.add(adb.SwipeCmd(x1, y1, x2, y2, req.Duration))
	writeJSON(w, map[string]any{"ok": true})
}

// handleScroll 把滚轮变成一段纵向滑动（上用负值下用正值）。
// android 没有可靠的滚轮注入，滑动列表最通用。
func (s *Server) handleScroll(w http.ResponseWriter, r *http.Request) {
	var req struct {
		NX       float64 `json:"nx"`
		NY       float64 `json:"ny"`
		FW       int     `json:"fw"`
		FH       int     `json:"fh"`
		Delta    float64 `json:"delta"` // 正数=向下滚
		Distance float64 `json:"distance"`
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数错误")
		return
	}
	if req.Distance <= 0 {
		req.Distance = 0.18 // 每次滚轮大约滑动 18% 屏高
	}
	if req.Distance > 0.6 {
		req.Distance = 0.6
	}
	sign := 1.0
	if req.Delta < 0 {
		sign = -1
	}
	half := req.Distance / 2
	x1, y1, err := s.inputPoint(r, req.NX, req.NY-sign*half, req.FW, req.FH)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	x2, y2, err := s.inputPoint(r, req.NX, req.NY+sign*half, req.FW, req.FH)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	if err := s.adb.Swipe(ctx, x1, y1, x2, y2, 140); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.rec.add(adb.SwipeCmd(x1, y1, x2, y2, 140))
	writeJSON(w, map[string]any{"ok": true})
}

// handleText 输入一段文本；adb 的 input text 只支持 ASCII。
func (s *Server) handleText(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Text string `json:"text"`
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数错误")
		return
	}
	if req.Text == "" {
		writeJSON(w, map[string]any{"ok": true})
		return
	}
	if len(req.Text) > 500 {
		req.Text = req.Text[:500]
	}
	if !adb.IsASCII(req.Text) {
		writeErr(w, http.StatusBadRequest, "adb 只支持输入 ASCII 字符，中文/表情请在手机输入法里打字")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if err := s.adb.InputText(ctx, req.Text); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.rec.add(adb.TextCmd(req.Text))
	writeJSON(w, map[string]any{"ok": true})
}
