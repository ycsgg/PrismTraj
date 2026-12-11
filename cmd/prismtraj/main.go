package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/prismtraj/prismtraj/internal/api"
	"github.com/prismtraj/prismtraj/internal/index"
)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "export", "summary", "search", "pareto", "ab", "funnel", "inspect", "mcp", "tool", "help", "-h", "--help":
			os.Exit(runSubcommand(os.Args[1], os.Args[2:]))
		case "serve":
			os.Args = append([]string{os.Args[0]}, os.Args[2:]...)
		}
	}

	host := flag.String("host", "127.0.0.1", "HTTP listen host")
	port := flag.Int("port", 8430, "HTTP listen port")
	root := flag.String("root", "", "Optional read-only runs/trajectories directory to mount on startup")
	cacheDir := flag.String("cache-dir", "", "Directory for uploads and local cache (defaults to ~/.cache/prismtraj)")
	openBrowser := flag.Bool("open", false, "Open PrismTraj in the default browser after startup")
	showVersion := flag.Bool("version", false, "Print version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Printf("prismtraj %s\n", api.Version)
		return
	}

	mgr, err := index.NewManager(*cacheDir)
	if err != nil {
		log.Fatalf("init index manager: %v", err)
	}

	var mountTargets []string
	if strings.TrimSpace(*root) != "" {
		mountTargets = append(mountTargets, strings.TrimSpace(*root))
	}
	mountTargets = append(mountTargets, flag.Args()...)

	for _, target := range mountTargets {
		ds, err := mgr.MountPath(target, "", "")
		if err != nil {
			log.Printf("[warn] failed to mount %q: %v", target, err)
			continue
		}
		log.Printf("[mounted] %s (%s · %d job(s) · %d trial(s)) from %s",
			ds.Label, ds.Format, ds.JobCount, ds.TrialCount, ds.SourcePath)
	}

	srv, err := api.NewServer(mgr)
	if err != nil {
		log.Fatalf("init api server: %v", err)
	}

	addr := fmt.Sprintf("%s:%d", *host, *port)
	httpServer := &http.Server{
		Addr:              addr,
		Handler:           srv,
		ReadHeaderTimeout: 15 * time.Second,
	}

	url := fmt.Sprintf("http://%s", addr)
	log.Printf("PrismTraj %s listening at %s", api.Version, url)

	if *openBrowser {
		go func() {
			time.Sleep(300 * time.Millisecond)
			openURL(url)
		}()
	}

	errCh := make(chan error, 1)
	go func() {
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case sig := <-sigCh:
		log.Printf("received %s, shutting down...", sig)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(ctx)
	case err := <-errCh:
		log.Fatalf("server error: %v", err)
	}
}

func openURL(u string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", u)
	case "linux":
		cmd = exec.Command("xdg-open", u)
	case "windows":
		cmd = exec.Command("cmd", "/c", "start", u)
	default:
		return
	}
	_ = cmd.Start()
}
