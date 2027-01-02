// Android 工具箱：通过 adb 采集手机信息，并提供浏览器界面。
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"androidtool/internal/adb"
	"androidtool/internal/api"
	"androidtool/web"
)

const version = "1.0.0"

func main() {
	addr := flag.String("addr", "127.0.0.1:8765", "HTTP 监听地址，默认只监听本机")
	adbPath := flag.String("adb", "", "adb 可执行文件路径，留空则在 PATH 中查找")
	dataDir := flag.String("data", "data", "数据目录：缓存、导出、拉取的文件都放这里")
	openBrowser := flag.Bool("open", true, "启动后自动打开浏览器")
	flag.Parse()

	absData, err := filepath.Abs(*dataDir)
	if err != nil {
		log.Fatalf("数据目录无效: %v", err)
	}
	for _, sub := range []string{"cache/thumbs", "export", "pulls", "tmp"} {
		if err := os.MkdirAll(filepath.Join(absData, sub), 0o755); err != nil {
			log.Fatalf("创建数据目录失败: %v", err)
		}
	}

	client := adb.New(*adbPath)
	if err := client.Err(); err != nil {
		// adb 不可用不阻止启动，前端会显示具体原因
		log.Printf("警告: %v", err)
	}

	srv := api.New(client, api.Config{DataDir: absData, Version: version, Addr: *addr})
	static, err := web.Handler()
	if err != nil {
		log.Fatalf("加载前端资源失败: %v", err)
	}

	httpServer := &http.Server{
		Addr:              *addr,
		Handler:           srv.Handler(static),
		ReadHeaderTimeout: 15 * time.Second,
	}

	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatalf("端口被占用或无权限: %v", err)
	}

	url := "http://" + displayAddr(ln.Addr().String())
	log.Printf("Android 工具箱 %s 已启动: %s", version, url)
	log.Printf("数据目录: %s", absData)

	if *openBrowser {
		go func() {
			time.Sleep(300 * time.Millisecond)
			openURL(url)
		}()
	}

	go func() {
		if err := httpServer.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("HTTP 服务异常: %v", err)
		}
	}()

	// 等待 Ctrl+C 优雅退出
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
	log.Println("正在退出…")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(ctx)
}

func displayAddr(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	if host == "0.0.0.0" || host == "::" || host == "" {
		host = "127.0.0.1"
	}
	return host + ":" + port
}

func openURL(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		log.Printf("无法自动打开浏览器，请手动访问 %s", url)
	}
}
