package adb

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

// 屏幕尺寸缓存：注入系统包、改分辨率等操作不频繁，缓存 30 秒足够。
var (
	screenDimMu   sync.Mutex
	screenDimAt   time.Time
	screenDimW    int
	screenDimH    int
	screenDimSeri string
)

// ScreenDims 返回当前逻辑分辨率（优先 wm size 的 Override size，竖屏基准）。
func (a *ADB) ScreenDims(ctx context.Context) (int, int, error) {
	serial := a.Serial()
	screenDimMu.Lock()
	if screenDimW > 0 && screenDimSeri == serial && time.Since(screenDimAt) < 30*time.Second {
		w, h := screenDimW, screenDimH
		screenDimMu.Unlock()
		return w, h, nil
	}
	screenDimMu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := a.Shell(ctx, "wm size")
	if err != nil {
		return 0, 0, err
	}
	w, h := parseWMSize(out)
	if w == 0 || h == 0 {
		return 0, 0, fmt.Errorf("读取屏幕尺寸失败: %s", strings.TrimSpace(out))
	}
	screenDimMu.Lock()
	screenDimW, screenDimH, screenDimAt, screenDimSeri = w, h, time.Now(), serial
	screenDimMu.Unlock()
	return w, h, nil
}

// parseWMSize 解析 `wm size` 输出，优先使用 Override size。
func parseWMSize(out string) (int, int) {
	var physicalW, physicalH, overrideW, overrideH int
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		var target *[2]*int
		switch {
		case strings.HasPrefix(line, "Physical size:"):
			target = &[2]*int{&physicalW, &physicalH}
			line = strings.TrimSpace(strings.TrimPrefix(line, "Physical size:"))
		case strings.HasPrefix(line, "Override size:"):
			target = &[2]*int{&overrideW, &overrideH}
			line = strings.TrimSpace(strings.TrimPrefix(line, "Override size:"))
		default:
			continue
		}
		parts := strings.SplitN(line, "x", 2)
		if len(parts) != 2 {
			continue
		}
		w, errW := strconv.Atoi(strings.TrimSpace(parts[0]))
		h, errH := strconv.Atoi(strings.TrimSpace(parts[1]))
		if errW == nil && errH == nil && w > 0 && h > 0 {
			*target[0], *target[1] = w, h
		}
	}
	if overrideW > 0 && overrideH > 0 {
		return overrideW, overrideH
	}
	return physicalW, physicalH
}

// ScreenPoint 把 0–1 的归一化坐标换算成设备像素坐标。
// fw/fh 是当前画面帧的宽高，用来判断横竖屏（input 的坐标系跟随旋转）。
func (a *ADB) ScreenPoint(ctx context.Context, nx, ny float64, fw, fh int) (int, int, error) {
	w, h, err := a.ScreenDims(ctx)
	if err != nil {
		return 0, 0, err
	}
	if fw > 0 && fh > 0 && fw > fh { // 横屏：交换基准
		w, h = h, w
	}
	nx = clampUnit(nx)
	ny = clampUnit(ny)
	return int(float64(w)*nx + 0.5), int(float64(h)*ny + 0.5), nil
}

func clampUnit(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// TapCmd 生成点击命令文本（录制脚本与执行共用）。
func TapCmd(x, y int) string { return fmt.Sprintf("input tap %d %d", x, y) }

// Tap 点击屏幕某个像素点。
func (a *ADB) Tap(ctx context.Context, x, y int) error {
	_, err := a.Shell(ctx, TapCmd(x, y))
	return err
}

// SwipeCmd 生成滑动命令文本。
func SwipeCmd(x1, y1, x2, y2, duration int) string {
	if duration < 30 {
		duration = 30
	}
	if duration > 5000 {
		duration = 5000
	}
	return fmt.Sprintf("input swipe %d %d %d %d %d", x1, y1, x2, y2, duration)
}

// Swipe 从一点滑动到另一点，duration 为毫秒。
func (a *ADB) Swipe(ctx context.Context, x1, y1, x2, y2, duration int) error {
	_, err := a.Shell(ctx, SwipeCmd(x1, y1, x2, y2, duration))
	return err
}

// KeyCmd 生成单键命令文本。
func KeyCmd(code string) string { return "input keyevent " + code }

// KeyEvent 发送单个按键，参数是 KEYCODE_XXX。
func (a *ADB) KeyEvent(ctx context.Context, code string) error {
	_, err := a.Shell(ctx, KeyCmd(code))
	return err
}

// KeyCombination 发送组合键（例如 Ctrl+A），参数是 KEYCODE_XXX 序列。
func (a *ADB) KeyCombination(ctx context.Context, codes []string, duration int) error {
	if len(codes) == 0 {
		return fmt.Errorf("组合键为空")
	}
	for _, c := range codes {
		if !strings.HasPrefix(c, "KEYCODE_") || strings.ContainsAny(c, " ;|&`$\"'\\") {
			return fmt.Errorf("非法的按键码: %s", c)
		}
	}
	_, err := a.Shell(ctx, KeyCombinationCmd(codes, duration))
	return err
}

// KeyCombinationCmd 生成组合键命令文本（调用方已校验过键码）。
func KeyCombinationCmd(codes []string, duration int) string {
	cmd := "input keycombination"
	if duration > 0 {
		cmd += " -t " + strconv.Itoa(duration)
	}
	cmd += " " + strings.Join(codes, " ")
	return cmd
}

// InputText 通过 input text 输入文本；Android 只支持 ASCII，其余字符会抛异常。
func (a *ADB) InputText(ctx context.Context, text string) error {
	cmd := TextCmd(text)
	if cmd == "" {
		return nil
	}
	_, err := a.Shell(ctx, cmd)
	return err
}

// TextCmd 生成文本输入命令；input text 用 %s 表示空格，整体单引号包裹。
func TextCmd(text string) string {
	if text == "" {
		return ""
	}
	escaped := strings.ReplaceAll(text, " ", "%s")
	escaped = strings.ReplaceAll(escaped, "'", `'\''`)
	return "input text '" + escaped + "'"
}

// IsASCII 判断文本是否只含可被 input text 输入的 ASCII 字符。
func IsASCII(s string) bool {
	for _, r := range s {
		if r > 127 || r < 32 {
			return false
		}
	}
	return true
}
