package adb

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ScreenRecordStart 在手机上后台起一路 screenrecord，返回它的 pid。
// 屏幕熄灭时 screenrecord 会报 INVALID_LAYER_STACK，所以先唤醒屏幕。
func (a *ADB) ScreenRecordStart(ctx context.Context, remote string, limitSec, bitrate int) (int, *bool, error) {
	remote = normalizeRemote(remote)
	awake := true
	out, _ := a.Shell(ctx, "dumpsys power | grep -m1 'mWakefulness='")
	if strings.Contains(out, "Asleep") || strings.Contains(out, "Dozing") {
		awake = false
		a.Shell(ctx, "input keyevent KEYCODE_WAKEUP")
		time.Sleep(500 * time.Millisecond)
	}

	if limitSec <= 0 {
		limitSec = 180
	}
	if bitrate <= 0 {
		bitrate = 8000000
	}
	cmd := fmt.Sprintf(
		"rm -f %s; nohup screenrecord --time-limit %d --bit-rate %d %s >/dev/null 2>&1 & echo $!",
		shq(remote), limitSec, bitrate, shq(remote),
	)
	out, err := a.Shell(ctx, cmd)
	if err != nil {
		return 0, &awake, err
	}
	pid := parseInt(out)
	if pid <= 0 {
		return 0, &awake, errors.New("screenrecord 没有启动起来（手机可能不允许录屏）")
	}
	// 稍等一下，确认进程还在：立刻退出通常是屏幕状态或权限问题
	time.Sleep(600 * time.Millisecond)
	if _, err := a.Shell(ctx, "kill -0 "+strconv.Itoa(pid)); err != nil {
		msg := strings.TrimSpace(firstLines(out, 2))
		if msg == "" {
			msg = "录制进程启动后立即退出，请确认屏幕已点亮、手机允许录屏"
		}
		return 0, &awake, errors.New(msg)
	}
	return pid, &awake, nil
}

// ScreenRecordAlive 判断录制进程是否还在。
func (a *ADB) ScreenRecordAlive(ctx context.Context, pid int) bool {
	if pid <= 0 {
		return false
	}
	_, err := a.Shell(ctx, "kill -0 "+strconv.Itoa(pid)+" 2>/dev/null")
	return err == nil
}

// ScreenRecordStop 给录制进程发 SIGINT，screenrecord 收到后才会写完 moov 并落盘。
func (a *ADB) ScreenRecordStop(ctx context.Context, pid int, remote string) error {
	if pid <= 0 {
		return errors.New("没有正在进行的录制")
	}
	if _, err := a.Shell(ctx, "kill -INT "+strconv.Itoa(pid)+" 2>/dev/null"); err != nil {
		return err
	}
	// 等文件稳定（screenrecord 收尾通常 <1s）
	last := int64(-1)
	for i := 0; i < 20; i++ {
		time.Sleep(250 * time.Millisecond)
		size, _ := a.Stat(ctx, remote)
		if size > 0 && size == last {
			return nil
		}
		last = size
	}
	return nil
}
