package cmd

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"syscall"
	"time"

	contentembed "github.com/johnweldon/nats-portal/content"
	"github.com/johnweldon/nats-portal/internal/auth"
	contentpkg "github.com/johnweldon/nats-portal/internal/content"
	"github.com/johnweldon/nats-portal/internal/mounts"
	"github.com/johnweldon/nats-portal/internal/natsclient"
	"github.com/johnweldon/nats-portal/internal/render"
	"github.com/johnweldon/nats-portal/internal/server"
)

const (
	exitOK      = 0
	exitRuntime = 1
	exitConfig  = 2
	exitUsage   = 64
)

// Execute dispatches to the correct subcommand based on argv.
// Returns the process exit code.
func Execute(args []string) int {
	if len(args) > 0 && args[0] == "init" {
		return runInit(args[1:])
	}
	return runServe(args)
}

func runServe(args []string) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	var (
		natsCtx    = fs.String("context", "", "NATS context name (loads ~/.config/nats/context/<name>.json)")
		natsURL    = fs.String("server", "", "NATS server URL (overrides context url; e.g. nats://host:4222)")
		creds      = fs.String("creds", "", "path to NATS user .creds file (JWT bundle)")
		nkey       = fs.String("nkey", "", "path to NATS nkey seed file")
		user       = fs.String("user", "", "NATS username (paired with -password)")
		password   = fs.String("password", "", "NATS password")
		token      = fs.String("token", "", "NATS bearer token")
		port       = fs.Int("port", 0, "TCP port; 0 = ephemeral (OS picks)")
		contentDir = fs.String("content-dir", "", "override content directory (default: ./content if present)")
		verbose    = fs.Bool("v", false, "verbose: slog at DEBUG (default INFO)")
	)
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	configureLogger(*verbose)

	overrideDir := resolveContentDir(*contentDir)

	layered, err := contentpkg.NewLayered(overrideDir, contentembed.FS)
	if err != nil {
		fmt.Fprintf(os.Stderr, "content fs: %v\n", err)
		return exitConfig
	}
	watcher, err := contentpkg.NewWatcher(layered.OverrideDir())
	if err != nil {
		fmt.Fprintf(os.Stderr, "watcher: %v\n", err)
		return exitConfig
	}
	defer watcher.Close()

	session, err := auth.New()
	if err != nil {
		fmt.Fprintf(os.Stderr, "session: %v\n", err)
		return exitRuntime
	}

	auth, err := natsclient.ResolveAuth(*natsCtx, *natsURL, *creds, *nkey, *user, *password, *token)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nats auth: %v\n", err)
		return exitConfig
	}
	natsCli := natsclient.New(auth)
	defer natsCli.Close()
	if natsCli.Available() {
		slog.Info(
			"NATS configured",
			"url", auth.URL,
			"mode", auth.Mode(),
		)
	} else {
		slog.Info("NATS offline (no -context/-server/NATS_URL set)")
	}

	ln, err := loopbackListener(*port)
	if err != nil {
		fmt.Fprintf(os.Stderr, "bind: %v\n", err)
		return exitConfig
	}

	manifest, err := mounts.LoadManifest(layered)
	if err != nil {
		fmt.Fprintf(os.Stderr, "load %s: %v\n", mounts.ManifestFile, err)
		return exitConfig
	}
	registry, err := mounts.NewRegistry(manifest)
	if err != nil {
		fmt.Fprintf(os.Stderr, "mount registry: %v\n", err)
		return exitConfig
	}
	if manifest != nil {
		slog.Info("dynamic mounts loaded", "count", len(registry.Entries()))
	}

	srv := &server.Server{
		Layered:  layered,
		Watcher:  watcher,
		Renderer: render.NewRenderer(),
		Session:  session,
		NATS:     natsCli,
		Probe:    natsclient.NewProbeCache(),
		Mounts:   registry,
		ListenAt: ln.Addr().String(),
	}

	url := fmt.Sprintf("http://%s/_/login#%s", ln.Addr().String(), session.LaunchToken())
	fmt.Fprintln(os.Stderr, "open this URL in your browser:")
	fmt.Fprintln(os.Stderr, "  "+url)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	httpsrv := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		// Wire the signal-cancelable context into every connection
		// so SSE handlers select-ing on r.Context() exit immediately
		// when the user hits Ctrl-C, instead of blocking httpsrv.Shutdown
		// for the full grace timeout.
		BaseContext: func(_ net.Listener) context.Context { return ctx },
	}

	errCh := make(chan error, 1)
	go func() { errCh <- httpsrv.Serve(ln) }()

	select {
	case <-ctx.Done():
		fmt.Fprintln(os.Stderr, "shutting down…")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := httpsrv.Shutdown(shutdownCtx); err != nil {
			// Graceful shutdown didn't complete in time. Force-close
			// remaining connections so the binary exits promptly.
			_ = httpsrv.Close()
		}
		return exitOK
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return exitOK
		}
		fmt.Fprintf(os.Stderr, "serve: %v\n", err)
		return exitRuntime
	}
}

func configureLogger(verbose bool) {
	level := slog.LevelInfo
	if verbose {
		level = slog.LevelDebug
	}
	h := slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level})
	slog.SetDefault(slog.New(h))
}

// resolveContentDir picks the override directory. Explicit -content-dir
// wins. Otherwise: if ./content exists in cwd, use it; else no override.
func resolveContentDir(flagVal string) string {
	if flagVal != "" {
		return flagVal
	}
	const defaultDir = "./content"
	if info, err := os.Stat(defaultDir); err == nil && info.IsDir() {
		return defaultDir
	}
	return ""
}

// loopbackListener opens a TCP listener on 127.0.0.1:<port> only.
// Returns an error if the requested host (always 127.0.0.1 here) cannot be
// validated as loopback. Centralizes the "must be loopback" check so future
// callers can't accidentally bind to a public interface.
func loopbackListener(port int) (net.Listener, error) {
	host := "127.0.0.1"
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return nil, fmt.Errorf("invalid bind host %q: %w", host, err)
	}
	if !addr.IsLoopback() {
		return nil, errors.New("bind host must be loopback (127.0.0.1)")
	}
	return net.Listen("tcp", fmt.Sprintf("%s:%d", host, port))
}
