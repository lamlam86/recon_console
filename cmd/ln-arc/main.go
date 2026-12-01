// Command ln-arc runs the LN-ARC backend: the dual SQLite graph stores,
// the event-driven exploration engine, and the JSON HTTP API consumed by the
// shadcn/ui frontend.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/lamlam86/recon_console/agent"
	"github.com/lamlam86/recon_console/config"
	"github.com/lamlam86/recon_console/selfupdate"
	"github.com/lamlam86/recon_console/server"
)

// version is the build version, injected at release time via
// -ldflags "-X main.version=<tag>". Defaults to "dev" for local builds.
var version = "dev"

const defaultHTTPAddr = "127.0.0.1:8787"

// exitAddrInUse is a permanent startup failure: the listen address is already
// taken, usually by another LN-ARC instance. The supervisor must not retry it —
// restarting cannot free the port, and the endless 1→2→4…60s backoff loop only
// buries the real error. start.sh/start.bat stop on this code.
const exitAddrInUse = 2

const banner = `
  _      _   _       _    ___
 | |    | \ | |     / \  |_ _|
 | |    |  \| |    / _ \  | |
 | |___ | |\  |   / ___ \ | |
 |_____||_| \_|  /_/   \_\___|
`

// printBanner writes the startup banner + version/runtime info to stdout.
func printBanner(addr string) {
	fmt.Print(banner)
	fmt.Println("  AI Autonomous Reconnaissance System")
	fmt.Printf("  Version %s  ·  %s/%s  ·  %s  ·  Listening on %s\n\n",
		version, runtime.GOOS, runtime.GOARCH, runtime.Version(), addr)
}

// main only maps run's result onto the process exit code. The exit code is part
// of the update protocol — the supervising start script reads it to decide
// whether to relaunch us (see selfupdate.ExitRestart) — so the body has to live
// in a function that can *return* rather than os.Exit past its own defers.
func main() {
	os.Exit(run())
}

// listenFailure reports a failed bind and returns the process exit code. A busy
// address is permanent — retrying only repeats the same error — so the
// supervisor is told to stop through exitAddrInUse.
func listenFailure(addr string, err error) int {
	if isAddrInUse(err) {
		log.Printf("[startup] cannot listen on %s: address already in use", addr)
		log.Printf("[startup] another LN-ARC instance is probably running, or another process owns the port")
		log.Printf("[startup] stop the other instance, or use a different address (for example -addr 127.0.0.1:9000)")
		fmt.Fprintf(os.Stderr, "[ln-arc] Port %s is already in use — not restarting.\n", addr)
		return exitAddrInUse
	}
	log.Printf("[startup] cannot listen on %s: %v", addr, err)
	return 1
}

// isAddrInUse reports whether a bind failed because the address is taken. On
// Windows the errno is WSAEADDRINUSE (10048), which is not syscall.EADDRINUSE,
// so match the numeric value and the message text as well as the Unix sentinel.
func isAddrInUse(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, syscall.EADDRINUSE) || errors.Is(err, syscall.Errno(10048)) {
		return true
	}
	return strings.Contains(strings.ToLower(err.Error()), "address already in use")
}

func jwtKeyDir() string {
	if dir := strings.TrimSpace(os.Getenv("LNARC_JWT_KEY_DIR")); dir != "" {
		return dir
	}
	return config.BaseDir()
}

func run() int {
	var (
		addr    = flag.String("addr", defaultHTTPAddr, "HTTP listen address")
		dataDir = flag.String("data", filepath.Join(config.BaseDir(), "data"), "data directory for SQLite stores (default: data/ next to the executable)")
		proxy   = flag.String("proxy", "127.0.0.1:8788", "traffic recording proxy address (empty to disable)")
	)
	flag.Parse()

	// hand the build version to the server package so GET /api/health can report it
	// to the frontend top bar.
	server.BuildVersion = version

	// capture backend logs into the in-memory sink (still to stderr) so the /logs
	// page can show a live log stream. Do this first, to catch startup logs too.
	server.StartLogCapture()

	// Claim the listen address before anything expensive. A second instance must
	// fail here with a clear message instead of opening the database and then
	// dying in a background goroutine after the banner already said "Listening".
	// Binding before Bootstrap also keeps a duplicate start from counting as a
	// failed attempt of a freshly installed build and triggering a needless rollback.
	listenAddr := *addr
	if listenAddr == "" {
		// http.Server.ListenAndServe used ":http" for an empty address; keep that
		// behavior now that the listener is opened explicitly.
		listenAddr = ":http"
	}
	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		return listenFailure(listenAddr, err)
	}
	defer ln.Close()

	printBanner(*addr)

	// Self-update bootstrap: swap in a staged binary, or count a post-swap boot
	// attempt and roll back if the new build keeps dying. Must run before we open
	// the stores — this may end with "exit and let the start script relaunch me",
	// and there is no point paying for that first.
	action, upState := selfupdate.Bootstrap()
	server.SetBootUpdateState(upState)
	if action == selfupdate.Restart {
		return selfupdate.ExitRestart
	}

	// surface which config file the binary reads (absolute, so `go run`'s relative
	// "config.json" — resolved against the CWD — is unambiguous).
	cfgPath := config.Path()
	if abs, e := filepath.Abs(cfgPath); e == nil {
		cfgPath = abs
	}
	if _, e := os.Stat(cfgPath); e == nil {
		log.Printf("[config] Configuration file: %s", cfgPath)
	} else {
		log.Printf("[config] Configuration file: %s (not found — using only LNARC_PG_DSN)", cfgPath)
	}

	sigCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, shutdown := shutdownContext(sigCtx)
	defer shutdown(agent.AbortShutdown)

	mgr, err := server.NewManager(*dataDir, *proxy)
	if err != nil {
		log.Fatalf("open stores: %v", err)
	}
	defer mgr.Close()

	// Surviving this long means a freshly swapped-in build actually works, so drop
	// the upgrade marker and stop counting attempts. Until it fires, every boot
	// increments the count and a build that keeps dying gets rolled back.
	settle := time.AfterFunc(selfupdate.SettleDelay, selfupdate.Settle)
	defer settle.Stop()

	skillDir := config.SkillDir()
	if abs, err := filepath.Abs(skillDir); err == nil {
		skillDir = abs
	}
	log.Printf("[config] Skill directory: %s", skillDir)
	srv := server.New(ctx, mgr, skillDir, *dataDir, jwtKeyDir(), config.BaseDir())
	defer srv.Close()
	srv.WarnIfExposed(*addr)
	httpSrv := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("LN-ARC %s backend listening on %s (data=%s, workers=%d)", version, *addr, *dataDir, mgr.Workers())
		if err := httpSrv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Fatalf("serve: %v", err)
		}
	}()

	// Two ways out: a signal (normal stop → exit 0, the start script stops looping)
	// or a staged update / rollback (→ exit 75, the script relaunches us and the
	// bootstrap above installs the new build).
	code := 0
	select {
	case <-ctx.Done():
	case <-server.RestartRequested():
		code = selfupdate.ExitRestart
		shutdown(agent.AbortShutdown)
	}

	log.Println("shutting down...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	shutdownHTTPServer(httpSrv, shutdownCtx)
	return code
}

func shutdownHTTPServer(httpSrv *http.Server, ctx context.Context) {
	if err := httpSrv.Shutdown(ctx); err != nil {
		log.Printf("[shutdown] graceful HTTP shutdown failed: %v; forcing connections closed", err)
		if closeErr := httpSrv.Close(); closeErr != nil && !errors.Is(closeErr, http.ErrServerClosed) {
			log.Printf("[shutdown] forced HTTP close failed: %v", closeErr)
		}
	}
}

// shutdownContext deliberately does not derive from signalCtx. If it did, the
// parent's plain context.Canceled could win the race before AbortShutdown was
// attached to the child, losing the diagnostic cause in every running Agent.
func shutdownContext(signalCtx context.Context) (context.Context, context.CancelCauseFunc) {
	ctx, shutdown := context.WithCancelCause(context.Background())
	go func() {
		select {
		case <-signalCtx.Done():
			shutdown(agent.AbortShutdown)
		case <-ctx.Done():
		}
	}()
	return ctx, shutdown
}
