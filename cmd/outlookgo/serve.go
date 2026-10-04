package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"outlookgo/internal/auth"
	"outlookgo/internal/config"
	"outlookgo/internal/server"
	"strings"
)

type serveOptions struct {
	addr      string
	noBrowser bool
}

func parseServeOptions(args []string) (serveOptions, error) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", "127.0.0.1:8484", "listen address")
	noBrowser := fs.Bool("no-browser", false, "do not open a browser")
	if err := parseInterspersed(fs, args); err != nil {
		return serveOptions{}, err
	}
	return serveOptions{addr: *addr, noBrowser: *noBrowser}, nil
}

// startServe builds the server and prints its startup information. It does not
// block, so callers (and tests) can decide how to run it.
func startServe(opts serveOptions, out io.Writer) (*server.Server, string, error) {
	cfg, err := resolver()
	if err != nil {
		return nil, "", err
	}
	display := opts.addr
	if strings.HasPrefix(display, ":") {
		display = "127.0.0.1" + display
	}
	url := "http://" + display
	server.Version = version
	srv := server.New(cfg)
	fmt.Fprintf(out, "outlookgo %s listening on %s (Ctrl+C to stop)\n", version, url)
	if len(cfg.Accounts) == 0 {
		fmt.Fprintln(out, "no accounts configured yet — open the app and use the sign-in page")
	}
	if !isLoopbackAddr(opts.addr) {
		fmt.Fprintf(out, "warning: listening on a non-loopback address; anyone who can reach %s can use the app API\n", url)
	}
	if !opts.noBrowser && os.Getenv("OUTLOOKGO_NO_BROWSER") == "" {
		_ = auth.OpenBrowser(url)
	}
	return srv, url, nil
}

// cmdMCP serves the Model Context Protocol on stdin/stdout so desktop agents
// (Claude Desktop, Cursor, …) can read the mailbox through this client.
func cmdMCP(args []string) error {
	fs := flag.NewFlagSet("mcp", flag.ExitOnError)
	force := fs.Bool("force", false, "run even when AI access is disabled in the app settings")
	write := fs.Bool("allow-write", false, "expose send/reply/move tools in this session")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if !*force {
		settings := cfg.EffectiveSettings()
		if !settings.MCP.Enabled {
			return fmt.Errorf("AI access is disabled — enable it in the app (Settings → AI access) or pass --force")
		}
	}
	srv := server.New(cfg)
	fmt.Fprintln(os.Stderr, "outlookgo MCP server ready (stdio)")
	return srv.MCPStdio(context.Background(), os.Stdin, os.Stdout, *write, *force)
}
func cmdServe(args []string) error {
	opts, err := parseServeOptions(args)
	if err != nil {
		return err
	}
	srv, _, err := startServe(opts, os.Stdout)
	if err != nil {
		return err
	}
	return srv.Run(context.Background(), opts.addr)
}

// isLoopbackAddr reports whether a listen address only accepts local connections.
func isLoopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return strings.HasPrefix(addr, "127.") || addr == "localhost" || addr == "[::1]"
	}
	if host == "" {
		return false
	}
	return host == "localhost" || host == "::1" || strings.HasPrefix(host, "127.")
}
func requireGraphAccount(acct *config.Account) error {
	if acct.Protocol != config.ProtocolGraph {
		return fmt.Errorf("calendar requires a Microsoft Graph account (account %s uses %s)", acct.Email, acct.Protocol)
	}
	return nil
}
