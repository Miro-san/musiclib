package httpapi

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"example.com/musiclib/internal/app"
	"example.com/musiclib/internal/storage"
)

const defaultServeListen = "127.0.0.1:8787"

const serveUsage = "usage: musiclib serve --db <目录库> [--listen 127.0.0.1:8787] [--web-dir <前端构建目录>]"

// Run starts the read-only Gallery HTTP server. It only listens on a loopback
// address, opens the catalog read-only (OpenReadModel: mode=ro&immutable=1,
// never creates/migrates/writes) and exits 0 on SIGINT/SIGTERM.
func Run(args []string, stdout, stderr io.Writer) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return RunContext(ctx, args, stdout, stderr)
}

// RunContext is Run with an explicit context (cancelled by callers/tests).
func RunContext(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}
	fs := flag.NewFlagSet("musiclib serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var dbPath, listen, webDir string
	fs.StringVar(&dbPath, "db", "", "已有目录库 SQLite 文件路径（只读打开，不会创建或迁移）")
	fs.StringVar(&listen, "listen", defaultServeListen, "监听地址（仅回环，默认 127.0.0.1:8787）")
	fs.StringVar(&webDir, "web-dir", "", "可选：已构建的前端目录（例如 web/dist）")
	fs.Usage = func() { fmt.Fprintln(stderr, serveUsage) }
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return app.ExitOK
		}
		fmt.Fprintln(stderr, serveUsage)
		return app.ExitUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "参数错误: 未识别的多余参数: %s\n%s\n", strings.Join(fs.Args(), " "), serveUsage)
		return app.ExitUsage
	}
	if strings.TrimSpace(dbPath) == "" {
		fmt.Fprintf(stderr, "参数错误: 需要 --db <目录库>（只读打开；不会创建或迁移）\n%s\n", serveUsage)
		return app.ExitUsage
	}
	if _, err := validateListenAddr(listen); err != nil {
		fmt.Fprintf(stderr, "参数错误: %v\n", err)
		return app.ExitUsage
	}

	rm, err := storage.OpenReadModel(ctx, dbPath)
	if err != nil {
		fmt.Fprintf(stderr, "环境错误: %v\n", err)
		return app.ExitRuntime
	}
	defer rm.Close()

	got, err := rm.SchemaVersion(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "环境错误: %v\n", err)
		return app.ExitRuntime
	}
	want, err := storage.ExpectedSchemaVersion()
	if err != nil {
		fmt.Fprintf(stderr, "环境错误: %v\n", err)
		return app.ExitRuntime
	}
	if got != want {
		fmt.Fprintf(stderr, "环境错误: 数据库 schema 版本为 %d，当前程序需要 %d；请先通过受支持的迁移流程升级数据库（只读 Gallery 不会隐式迁移）。\n", got, want)
		return app.ExitRuntime
	}

	ln, err := net.Listen("tcp", listen)
	if err != nil {
		fmt.Fprintf(stderr, "环境错误: 监听 %q 失败: %v\n", listen, err)
		return app.ExitRuntime
	}
	defer ln.Close()
	// ListenAddr may have used port 0; validate the Host header against the
	// actual bound loopback address/port.
	actualListen := ln.Addr().String()
	handler, err := NewServer(Config{
		ListenAddr: actualListen,
		WebDir:     webDir,
		Gallery:    app.NewGalleryService(rm),
		Logger:     stderr,
	})
	if err != nil {
		fmt.Fprintf(stderr, "启动失败: %v\n", err)
		return app.ExitRuntime
	}

	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(ln) }()
	fmt.Fprintf(stdout, "MusicLib Gallery 只读服务已启动: http://%s（只读；数据库: %s；Ctrl+C 退出）\n", actualListen, dbPath)

	select {
	case <-ctx.Done():
		shCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(shCtx)
		return app.ExitOK
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			fmt.Fprintf(stderr, "环境错误: 服务异常退出: %v\n", err)
			return app.ExitRuntime
		}
		return app.ExitOK
	}
}
