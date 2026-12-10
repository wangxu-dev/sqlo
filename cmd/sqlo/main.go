package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/wangxu-dev/sqlo/internal/db"
	"github.com/wangxu-dev/sqlo/internal/mcp"
	"github.com/wangxu-dev/sqlo/internal/store"
	"github.com/wangxu-dev/sqlo/internal/web"
)

var version = "dev"

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	subcmd := "stdio"
	rest := args
	if len(args) > 0 {
		switch args[0] {
		case "stdio", "web", "version", "help", "-h", "--help":
			subcmd = args[0]
			rest = args[1:]
		}
	}

	switch subcmd {
	case "version":
		fmt.Printf("sqlo %s\n", version)
		return 0
	case "help", "-h", "--help":
		printUsage()
		return 0
	case "stdio":
		return runStdio(rest)
	case "web":
		return runWeb(rest)
	default:
		printUsage()
		return 2
	}
}

func runStdio(args []string) int {
	fs := flag.NewFlagSet("stdio", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dataDir := fs.String("data-dir", defaultDataDir(), "directory for sqlo.db config store")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	st, err := store.Open(*dataDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sqlo: open store: %v\n", err)
		return 1
	}
	defer st.Close()

	eng := db.NewEngine()
	defer eng.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	srv := mcp.NewServer(st, eng, version)
	if err := srv.ServeStdio(ctx); err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintf(os.Stderr, "sqlo: stdio server error: %v\n", err)
		return 1
	}
	return 0
}

func runWeb(args []string) int {
	fs := flag.NewFlagSet("web", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	listen := fs.String("listen", "127.0.0.1:8088", "listen address")
	dataDir := fs.String("data-dir", defaultDataDir(), "directory for sqlo.db config store")
	noOpen := fs.Bool("no-open", false, "do not automatically open browser")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	st, err := store.Open(*dataDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sqlo: open store: %v\n", err)
		return 1
	}
	defer st.Close()

	eng := db.NewEngine()
	defer eng.Close()

	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sqlo: listen %s: %v\n", *listen, err)
		return 1
	}

	url := "http://" + ln.Addr().String()
	fmt.Printf("sqlo web UI: %s\n", url)
	fmt.Printf("Data dir:    %s\n", *dataDir)
	fmt.Println("Press Ctrl+C to stop")

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if !*noOpen {
		go func() {
			timer := time.NewTimer(500 * time.Millisecond)
			defer timer.Stop()
			select {
			case <-timer.C:
				openBrowser(url)
			case <-ctx.Done():
			}
		}()
	}

	webSrv := web.NewServer(st, eng, version, *dataDir)
	httpSrv := &http.Server{
		Handler:           webSrv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		if err != nil {
			fmt.Fprintf(os.Stderr, "sqlo: web server error: %v\n", err)
			return 1
		}
	case <-ctx.Done():
		shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutCtx)
	}
	return 0
}

func defaultDataDir() string {
	if v := os.Getenv("SQLO_DATA_DIR"); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ".sqlo"
	}
	return filepath.Join(home, ".config", "sqlo")
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "linux":
		cmd = exec.Command("xdg-open", url)
	default:
		return
	}
	_ = cmd.Start()
}

func printUsage() {
	fmt.Print(`sqlo — zero-daemon SQL MCP relay & local connection manager

Usage:
  sqlo [stdio] [--data-dir <dir>]
      Start MCP server over stdio (default). Exits when client closes stdin.

  sqlo web [--listen 127.0.0.1:8088] [--data-dir <dir>] [--no-open]
      Start foreground Web UI to manage connections and readonly/readwrite modes.

  sqlo version
      Print version.
`)
}
