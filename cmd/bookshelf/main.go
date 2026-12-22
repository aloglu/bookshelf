// Command bookshelf serves a Bookshelf library: the shelf for visitors and
// the admin for its owner, in the browser, from one address.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"
	"time"
	_ "time/tzdata" // the time zones, carried in the program: a Windows computer has none for it to read

	"github.com/aloglu/bookshelf/internal/auth"
	"github.com/aloglu/bookshelf/internal/backup"
	"github.com/aloglu/bookshelf/internal/lookup"
	"github.com/aloglu/bookshelf/internal/server"
	"github.com/aloglu/bookshelf/internal/store"
	"github.com/aloglu/bookshelf/internal/updates"
)

// version is set when releases are built (-ldflags "-X main.version=2.0.0").
var version = "dev"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "bookshelf:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) > 0 && args[0] == "health" {
		return health()
	}
	wantCode := len(args) > 0 && args[0] == "setup-code"
	if wantCode {
		args = args[1:]
	}
	flags := flag.NewFlagSet("bookshelf", flag.ContinueOnError)
	dataDir := flags.String("data-dir", env("BOOKSHELF_DATA_DIR", defaultDataDir()), "the folder Bookshelf keeps your library in")
	host := flags.String("host", env("BOOKSHELF_HOST", ""), "the address to listen on (empty: every address of this computer)")
	port := flags.Int("port", envInt("PORT", 8080), "the port to listen on")
	showVersion := flags.Bool("version", false, "print the version and stop")
	flags.Usage = func() {
		fmt.Fprintf(flags.Output(), `Bookshelf %s

Usage: bookshelf [options]

Settings come from these environment variables (or the options below):
  BOOKSHELF_DATA_DIR        where the library is kept
  PORT                      the port (default: 8080)
  BOOKSHELF_GOOGLE_API_KEY  an optional Google Books key for ISBN lookups
  PUID, PGID                in Docker, the user and group to run as (default 1000)

Commands:
  bookshelf setup-code      make a code to set up a passkey with: the first one,
                            or a new one when all are lost (it works once, for
                            15 minutes, while Bookshelf runs)
  bookshelf health          check that Bookshelf answers (for health checks)

Options:
`, version)
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if *showVersion {
		fmt.Println("bookshelf", version)
		return nil
	}

	if wantCode {
		return setupCode(*dataDir)
	}

	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	if err := dropPrivileges(*dataDir); err != nil {
		return err
	}
	st, err := store.Open(*dataDir)
	if err != nil {
		if errors.Is(err, store.ErrInUse) {
			return fmt.Errorf("%w. Stop the other one (an older container, a second copy of the program, or a test pointed at the same folder) and start again", err)
		}
		return fmt.Errorf("open the library in %s: %w", *dataDir, err)
	}
	defer st.Close()

	backups := backup.New(*dataDir, st, version, log)
	checker := updates.New(version, func() bool { return st.Snapshot().Settings.CheckUpdates }, log)
	srv := &server.Server{Store: st, Auth: auth.New(st, *dataDir), Lookup: lookup.New(os.Getenv("BOOKSHELF_GOOGLE_API_KEY"), version), Backups: backups,
		Updates: checker, DataDir: *dataDir, Version: version, Web: webFS(), Log: log}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go housekeeping(ctx, st, log)
	go backups.Run(ctx) // scheduled backups and the unused-cover cleanup
	go checker.Run(ctx) // whether a newer Bookshelf is out, twice a day

	httpServer := &http.Server{
		Addr:              net.JoinHostPort(*host, strconv.Itoa(*port)),
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       2 * time.Minute, // cover uploads and imports
		WriteTimeout:      5 * time.Minute, // exports and backups
		IdleTimeout:       2 * time.Minute,
	}
	listener, err := net.Listen("tcp", httpServer.Addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w (is another program using port %d?)", httpServer.Addr, err, *port)
	}
	log.Info("Bookshelf is running", "version", version, "address", "http://"+displayHost(*host)+":"+strconv.Itoa(*port), "data", *dataDir)
	if len(st.Snapshot().Passkeys) == 0 {
		log.Info("nobody can sign in yet: run `bookshelf setup-code` for a code to make your passkey with (in Docker: docker exec bookshelf bookshelf setup-code)")
	}

	errs := make(chan error, 1)
	go func() { errs <- httpServer.Serve(listener) }()
	select {
	case err := <-errs:
		return err
	case <-ctx.Done():
	}
	log.Info("stopping")
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return httpServer.Shutdown(shutdown)
}

// setupCode makes a code that lets its owner make a passkey, for the first
// time or when every passkey is lost, and leaves it for the running server.
func setupCode(dataDir string) error {
	code, err := auth.NewCode(dataDir)
	if err != nil {
		return err
	}
	if err := matchOwner(filepath.Join(dataDir, auth.CodeFile), dataDir); err != nil {
		return err
	}
	fmt.Printf("Setup code: %s\n\n", code)
	fmt.Printf("It works once, in the next %d minutes, for the library in %s.\n", int(auth.CodeAge.Minutes()), dataDir)
	fmt.Println("Open Bookshelf at its https address, or at localhost, choose Sign in, and type it there.")
	return nil
}

// health checks that a Bookshelf on this machine answers (the Docker
// image's health check), using the same port setting as the server.
func health() error {
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get("http://127.0.0.1:" + strconv.Itoa(envInt("PORT", 8080)) + "/healthz")
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("answered %s", resp.Status)
	}
	return nil
}

// housekeeping removes expired sessions now and every hour.
func housekeeping(ctx context.Context, st *store.Store, log *slog.Logger) {
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	for {
		if err := st.PruneSessions(ctx); err != nil && ctx.Err() == nil {
			log.Warn("pruning sessions", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func displayHost(host string) string {
	if host == "" || host == "0.0.0.0" || host == "::" {
		return "localhost"
	}
	return host
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	if v, err := strconv.Atoi(os.Getenv(key)); err == nil && v > 0 {
		return v
	}
	return fallback
}

// defaultDataDir is the usual place for a program's data on each system. It
// is deliberately not Bookshelf 1.x's folder (~/.local/share/bookshelf).
func defaultDataDir() string {
	const name = "com.aloglu.bookshelf"
	home, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "windows":
		if d := os.Getenv("APPDATA"); d != "" {
			return filepath.Join(d, name)
		}
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", name)
	}
	if d := os.Getenv("XDG_DATA_HOME"); d != "" {
		return filepath.Join(d, name)
	}
	return filepath.Join(home, ".local", "share", name)
}
