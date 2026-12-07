// Command intop is a read-only terminal viewer for Nango log operations.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"runtime/debug"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"golang.org/x/term"

	"github.com/w512/intop/internal/config"
	"github.com/w512/intop/internal/demo"
	"github.com/w512/intop/internal/live"
	"github.com/w512/intop/internal/ui"
)

// version is set by the release build (-ldflags "-X main.version=...").
// For `go install` builds it falls back to the module version.
var version = "dev"

func currentVersion() string {
	if version != "dev" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return strings.TrimPrefix(info.Main.Version, "v")
	}
	return version
}

const usage = `intop — read-only terminal viewer for Nango logs and connections

Usage:
  intop [flags]          Nango Cloud, key from INTOP_API_KEY or a prompt
  intop --demo [flags]   local fictional data, no account needed

The key is an Environment API key with the environment:logs:read scope
(add environment:connections:list for the Connections tab). Variables are
also read from a .env file in the current directory:

  INTOP_API_KEY        the key
  INTOP_MCP_URL        Management MCP endpoint (default https://mcp.nango.dev/mcp)
  INTOP_DASHBOARD_URL  dashboard for the O key (default https://app.nango.dev)

Press ? in intop for the keys.

Flags:
`

func main() {
	var (
		demoMode    = flag.Bool("demo", false, "use local fictional data; no account or key needed")
		interval    = flag.Duration("interval", 5*time.Second, "auto-refresh interval (minimum 2s)")
		pageSize    = flag.Int("page-size", 100, "operations per request (1–500)")
		envFile     = flag.String("env-file", ".env", "file with INTOP_* variables; missing file is fine")
		seed        = flag.Uint64("seed", 0, "demo: random seed; 0 picks one from the clock")
		flaky       = flag.Bool("flaky", false, "demo: fail about one request in five to show stale-data handling")
		showVersion = flag.Bool("version", false, "print the version and exit")
	)
	flag.Usage = func() {
		fmt.Fprint(flag.CommandLine.Output(), usage)
		flag.PrintDefaults()
	}
	flag.Parse()

	if *showVersion {
		fmt.Println("intop", currentVersion())
		return
	}
	if *pageSize < 1 || *pageSize > 500 {
		fail(2, "--page-size must be between 1 and 500")
	}

	cfg := ui.Config{Interval: *interval, PageSize: *pageSize}

	if *demoMode {
		s := *seed
		if s == 0 {
			s = uint64(time.Now().UnixNano())
		}
		cfg.Source = demo.New(demo.Options{Seed: s, Latency: 150 * time.Millisecond, Flaky: *flaky, Live: true})
		run(cfg)
		return
	}

	if err := config.LoadDotEnv(*envFile); err != nil {
		fail(2, err.Error())
	}
	key := strings.TrimSpace(os.Getenv("INTOP_API_KEY"))
	if key == "" {
		key = promptKey()
	}
	endpoint := strings.TrimSpace(os.Getenv("INTOP_MCP_URL"))
	if endpoint == "" {
		endpoint = live.DefaultEndpoint
	}

	fmt.Fprintf(os.Stderr, "Connecting to %s…\n", endpoint)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	src, err := live.Connect(ctx, live.Options{Endpoint: endpoint, APIKey: key, Version: currentVersion()})
	cancel()
	if err != nil {
		fail(1, err.Error())
	}
	defer src.Close()

	cfg.Source = src
	cfg.Notice = keyNotice(src.Capabilities())
	cfg.DashboardURL = strings.TrimSpace(os.Getenv("INTOP_DASHBOARD_URL"))
	if cfg.DashboardURL == "" {
		cfg.DashboardURL = "https://app.nango.dev"
	}
	run(cfg)
}

func run(cfg ui.Config) {
	if _, err := tea.NewProgram(ui.New(cfg)).Run(); err != nil {
		fail(1, err.Error())
	}
}

// promptKey asks for the key without echoing it. Without a terminal there
// is nobody to ask.
func promptKey() string {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		fail(2, "set INTOP_API_KEY (or put it in .env), or run the demo: intop --demo")
	}
	fmt.Fprint(os.Stderr, "Nango Environment API key (input hidden, needs environment:logs:read): ")
	b, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	if err != nil {
		fail(1, "read key: "+err.Error())
	}
	key := strings.TrimSpace(string(b))
	if key == "" {
		fail(2, "no key entered; run the demo with: intop --demo")
	}
	return key
}

// keyNotice warns when the key can do more than intop needs.
func keyNotice(c live.Capabilities) string {
	var parts []string
	if len(c.ExtraTools) > 0 {
		shown := c.ExtraTools
		if len(shown) > 4 {
			shown = append(shown[:4:4], fmt.Sprintf("+%d more", len(c.ExtraTools)-4))
		}
		parts = append(parts, "this API key also allows "+strings.Join(shown, ", ")+
			"; intop only reads, use a key with just environment:logs:read and environment:connections:list")
	}
	if !c.Connections {
		parts = append(parts, "no environment:connections:list scope, the Connections tab is unavailable")
	}
	return strings.Join(parts, " · ")
}

func fail(code int, msg string) {
	fmt.Fprintln(os.Stderr, "intop:", msg)
	os.Exit(code)
}
