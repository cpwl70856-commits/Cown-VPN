// Command client launches the mywgclient Fyne desktop WireGuard client.
//
// Creating a TUN device typically requires elevated privileges
// (root on Linux/macOS, Administrator on Windows with Wintun installed).
package main

import (
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/user/mywgclient/internal/config"
	"github.com/user/mywgclient/internal/engine"
	"github.com/user/mywgclient/internal/node"
	"github.com/user/mywgclient/internal/ui"
)

func main() {
	cfgPath := flag.String("config", "", "optional WireGuard .conf for headless connect (skips GUI)")
	timeout := flag.Duration("timeout", 20*time.Second, "connect timeout when using -config")
	routeMode := flag.String("route-mode", "split", "headless route mode: split|global")
	flag.Parse()

	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))

	if *cfgPath != "" {
		runHeadless(*cfgPath, *timeout, *routeMode)
		return
	}
	ui.Run()
}

func runHeadless(path string, timeout time.Duration, routeMode string) {
	cfg, err := config.LoadFile(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "config: %v\n", err)
		os.Exit(1)
	}
	n, err := node.FromConfig(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "config: %v\n", err)
		os.Exit(1)
	}
	if routeMode != "global" {
		routeMode = "split"
	}
	text, err := node.Generate(n, routeMode)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sing-box: %v\n", err)
		os.Exit(1)
	}
	slog.Info("connecting", "endpoint", n.Endpoint(), "route_mode", routeMode, "engine", "sing-box")
	sess, err := engine.Start(text)
	if err != nil {
		slog.Error("connect failed", "err", err)
		os.Exit(1)
	}
	defer sess.Stop()
	slog.Info("sing-box started", "version", node.SingBoxVersion)
	_ = timeout

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	select {
	case sig := <-sigCh:
		slog.Info("signal received, stopping sing-box", "signal", sig.String())
	case <-sess.Done():
		slog.Warn("sing-box exited", "log", sess.Logs())
	}
}
