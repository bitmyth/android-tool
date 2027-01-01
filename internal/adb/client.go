// Package adb 封装 adb 命令行工具，向上层提供设备、短信、照片、文件、应用等能力。
package adb

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ADB 是一个 adb 客户端，内部持有当前选中的设备序列号。
// 所有命令通过信号量限流，避免并发请求把 adb server 压死。
type ADB struct {
	Path string

	initErr error

	mu     sync.RWMutex
	serial string
	sem    chan struct{}
}

// New 创建 ADB 客户端。path 为空时从 PATH 查找。
// 即使 adb 不可用也会返回可用的对象，错误通过 Err/各方法返回，方便前端展示原因。
func New(path string) *ADB {
	a := &ADB{sem: make(chan struct{}, 6)}
	if path == "" {
		p, err := exec.LookPath("adb")
		if err != nil {
			a.initErr = errors.New("未找到 adb，请安装 Android platform-tools，或用 -adb 指定路径")
			return a
		}
		path = p
	}
	if _, err := os.Stat(path); err != nil {
		a.initErr = fmt.Errorf("adb 不可用: %v", err)
		return a
	}
	a.Path = path
	return a
}

// Err 返回初始化错误（如 adb 未安装）。
func (a *ADB) Err() error { return a.initErr }

func (a *ADB) ready() error {
	if a.initErr != nil {
		return a.initErr
	}
	if a.Path == "" {
		return errors.New("adb 未初始化")
	}
	return nil
}

// Version 返回 adb 版本信息。
func (a *ADB) Version(ctx context.Context) (string, error) {
	out, _, err := a.exec(ctx, "version")
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "Version ") {
			return strings.TrimPrefix(line, "Version "), nil
		}
	}
	first := strings.TrimSpace(firstLine(out))
	return strings.TrimPrefix(first, "Android Debug Bridge version "), nil
}

// Device 是 adb devices 中的一个条目。
type Device struct {
	Serial      string `json:"serial"`
	State       string `json:"state"`
	Model       string `json:"model"`
	Product     string `json:"product"`
	Device      string `json:"device"`
	TransportID string `json:"transportId"`
}

// deviceStates 是 `adb devices` 可能输出的状态值。
var deviceStates = map[string]bool{
	"device": true, "offline": true, "unauthorized": true, "recovery": true,
	"sideload": true, "bootloader": true, "host": true, "authorizing": true,
	"connecting": true, "rescue": true, "disabled": true, "unknown": true,
}

// Devices 列出所有已连接设备（含无线调试条目）。
// 注意：序列号里可能带空格（同一手机多个无线连接时会出现 "xxx (2)"），
// 因此先定位状态字段，前面的部分整体作为序列号。
func (a *ADB) Devices(ctx context.Context) ([]Device, error) {
	out, stderr, err := a.exec(ctx, "devices", "-l")
	if err != nil {
		return nil, fmt.Errorf("%v %s", err, strings.TrimSpace(stderr))
	}
	var list []Device
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "List of devices") || strings.HasPrefix(line, "*") {
			continue
		}
		fields := strings.Fields(line)
		stateIdx := -1
		for i, f := range fields {
			if deviceStates[f] || f == "no" {
				stateIdx = i
				break
			}
		}
		if stateIdx <= 0 {
			continue
		}
		d := Device{
			Serial: strings.Join(fields[:stateIdx], " "),
			State:  fields[stateIdx],
		}
		if d.State == "no" {
			d.State = "unauthorized" // no permissions ...
		}
		for _, f := range fields[stateIdx+1:] {
			k, v, ok := strings.Cut(f, ":")
			if !ok {
				continue
			}
			switch k {
			case "model":
				d.Model = v
			case "product":
				d.Product = v
			case "device":
				d.Device = v
			case "transport_id":
				d.TransportID = v
			}
		}
		list = append(list, d)
	}
	return list, nil
}

// Connect 通过 TCP/IP 连接设备，address 形如 192.168.1.10:5555。
func (a *ADB) Connect(ctx context.Context, address string) (string, error) {
	out, stderr, err := a.exec(ctx, "connect", address)
	msg := strings.TrimSpace(out + " " + stderr)
	if err != nil {
		return msg, fmt.Errorf("连接失败: %s", msg)
	}
	if strings.Contains(msg, "failed") || strings.Contains(msg, "cannot") {
		return msg, errors.New(msg)
	}
	return msg, nil
}

// Disconnect 断开 TCP/IP 设备。
func (a *ADB) Disconnect(ctx context.Context, address string) (string, error) {
	out, stderr, err := a.exec(ctx, "disconnect", address)
	msg := strings.TrimSpace(out + " " + stderr)
	if err != nil {
		return msg, err
	}
	return msg, nil
}

// Serial 返回当前选中设备，未指定时尝试自动选择唯一在线设备。
func (a *ADB) Serial() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.serial
}

// SetSerial 选中设备，传空串表示取消选择。
func (a *ADB) SetSerial(serial string) {
	a.mu.Lock()
	a.serial = serial
	a.mu.Unlock()
}

// resolve 返回可用序列号：优先用户选择，其次唯一在线设备。
func (a *ADB) resolve(ctx context.Context) (string, error) {
	if s := a.Serial(); s != "" {
		return s, nil
	}
	devices, err := a.Devices(ctx)
	if err != nil {
		return "", err
	}
	var online []string
	for _, d := range devices {
		if d.State == "device" {
			online = append(online, d.Serial)
		}
	}
	switch len(online) {
	case 0:
		for _, d := range devices {
			if d.State == "unauthorized" {
				return "", errors.New("设备未授权调试，请在手机上确认「允许 USB 调试」弹窗")
			}
			if d.State == "offline" {
				return "", errors.New("设备离线，请重新插拔数据线或重启 adb")
			}
		}
		return "", errors.New("未检测到设备，请连接手机并开启 USB 调试")
	case 1:
		a.SetSerial(online[0])
		return online[0], nil
	default:
		// 多台设备：优先挑选不带空格的序列号（同一手机多个无线连接会产生 "xxx (2)" 别名）
		picked := online[0]
		for _, s := range online {
			if !strings.Contains(s, " ") {
				picked = s
				break
			}
		}
		a.SetSerial(picked)
		return picked, nil
	}
}

// exec 执行不带 -s 的 adb 子命令。
func (a *ADB) exec(ctx context.Context, args ...string) (string, string, error) {
	if err := a.ready(); err != nil {
		return "", "", err
	}
	cmd := exec.CommandContext(ctx, a.Path, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

// deviceCmd 构造带 -s 的 adb 命令。
func (a *ADB) deviceCmd(ctx context.Context, args ...string) (*exec.Cmd, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	serial, err := a.resolve(ctx)
	if err != nil {
		return nil, err
	}
	full := append([]string{"-s", serial}, args...)
	return exec.CommandContext(ctx, a.Path, full...), nil
}

// Shell 在设备上执行 shell 命令，返回标准输出（同时带上错误信息）。
func (a *ADB) Shell(ctx context.Context, remote string) (string, error) {
	a.sem <- struct{}{}
	defer func() { <-a.sem }()

	cmd, err := a.deviceCmd(ctx, "shell", remote)
	if err != nil {
		return "", err
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	out := stdout.String()
	if runErr != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(out)
		}
		if msg == "" {
			msg = runErr.Error()
		}
		return out, errors.New(msg)
	}
	if s := strings.TrimSpace(stderr.String()); s != "" {
		low := strings.ToLower(s)
		for _, bad := range []string{"permission denial", "exception", "error", "not found", "no such"} {
			if strings.Contains(low, bad) {
				return out, errors.New(strings.TrimSpace(firstLines(s, 3)))
			}
		}
	}
	return out, nil
}

// ExecOut 打开一个二进制安全的输出流（用于 cat 大文件、截屏）。
func (a *ADB) ExecOut(ctx context.Context, remote string) (io.ReadCloser, error) {
	serial, err := a.resolve(ctx)
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, a.Path, "-s", serial, "exec-out", remote)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &cmdReader{pipe: stdout, cmd: cmd, stderr: &stderr}, nil
}

type cmdReader struct {
	pipe   io.ReadCloser
	cmd    *exec.Cmd
	stderr *bytes.Buffer
}

func (c *cmdReader) Read(p []byte) (int, error) { return c.pipe.Read(p) }
func (c *cmdReader) Close() error {
	c.pipe.Close()
	err := c.cmd.Wait()
	if err != nil {
		if msg := strings.TrimSpace(c.stderr.String()); msg != "" {
			return errors.New(msg)
		}
	}
	return err
}

// OpenHead 只读取远端文件的前 n 个字节（用于解析 EXIF，不必拉整张图）。
func (a *ADB) OpenHead(ctx context.Context, remote string, n int64) (io.ReadCloser, error) {
	if n <= 0 {
		n = 1 << 20
	}
	cmd := fmt.Sprintf("head -c %d %s 2>/dev/null", n, shq(normalizeRemote(remote)))
	return a.ExecOut(ctx, cmd)
}

// Push 把本地文件推送到设备。
func (a *ADB) Push(ctx context.Context, local, remote string) (string, error) {
	a.sem <- struct{}{}
	defer func() { <-a.sem }()

	cmd, err := a.deviceCmd(ctx, "push", local, remote)
	if err != nil {
		return "", err
	}
	cmd.Env = append(os.Environ(), "ADB_COMPRESSION=1")
	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		return text, fmt.Errorf("推送失败: %s", text)
	}
	if strings.Contains(text, "error") || strings.Contains(text, "failed") {
		return text, errors.New(text)
	}
	return text, nil
}

// Pull 从设备拉取文件到本地。
func (a *ADB) Pull(ctx context.Context, remote, local string) error {
	a.sem <- struct{}{}
	defer func() { <-a.sem }()

	cmd, err := a.deviceCmd(ctx, "pull", remote, local)
	if err != nil {
		return err
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("拉取 %s 失败: %s", remote, strings.TrimSpace(string(out)))
	}
	return nil
}

// shq 为远端 shell 做单引号转义。
func shq(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func firstLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[:n]
	}
	return strings.Join(lines, " ")
}

// humanSize 把字节数转成人读字符串。
func humanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}

var (
	// getprop 输出格式: [ro.product.model]: [Xiaomi 14]
	propRe = regexp.MustCompile(`^\[([^\]]+)\]: \[(.*)\]$`)
	numRe  = regexp.MustCompile(`-?\d+`)
)

// parseProps 解析 getprop 全量输出。
func parseProps(out string) map[string]string {
	m := make(map[string]string, 128)
	sc := bufio.NewScanner(strings.NewReader(out))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		match := propRe.FindStringSubmatch(strings.TrimSpace(sc.Text()))
		if len(match) == 3 {
			m[match[1]] = match[2]
		}
	}
	return m
}

// parseInt 从字符串里提取第一个整数。
func parseInt(s string) int {
	v := numRe.FindString(s)
	if v == "" {
		return 0
	}
	n, _ := strconv.Atoi(v)
	return n
}

// Stat 返回远端文件大小与修改时间（秒），失败返回 0。
func (a *ADB) Stat(ctx context.Context, path string) (size int64, mtime int64) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out, err := a.Shell(ctx, "stat -c '%s|%Y' "+shq(path)+" 2>/dev/null")
	if err != nil {
		return 0, 0
	}
	parts := strings.Split(strings.TrimSpace(firstLine(out)), "|")
	if len(parts) != 2 {
		return 0, 0
	}
	size, _ = strconv.ParseInt(strings.TrimSpace(parts[0]), 10, 64)
	mtime, _ = strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
	return size, mtime
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
