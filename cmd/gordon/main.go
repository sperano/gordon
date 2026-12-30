// Command gordon is Gordon's one binary. Its first argument picks the
// mode: receiver (the public webhook intake), worker (decisions, actions
// and reconciliation), web (the embedded web app), migrate (schema and
// role grants, as the schema owner), or mcp-token (an MCP identity's
// token, or a project's ask Session credential, printed).
// Configuration is environment variables; see DEPLOYMENT.md.
package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/sperano/gordon/internal/app"
	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/logging"
	"github.com/sperano/gordon/internal/mcp"
)

// Exit codes.
const (
	exitOK     = 0
	exitFailed = 1
	exitUsage  = 2
)

// modeMCPToken takes the identity.
const modeMCPToken = "mcp-token"

const usage = "usage: gordon receiver|worker|web|migrate|mcp-token <identity>"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	code := run(ctx, os.Args[1:], os.Getenv, os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, env config.Getenv, stdout, stderr io.Writer) int {
	if len(args) == 0 || (len(args) > 1 && args[0] != modeMCPToken) ||
		(args[0] == modeMCPToken && len(args) != 2) {
		fmt.Fprintln(stderr, usage)
		return exitUsage
	}
	boot := logging.New(stdout, slog.LevelInfo).With("mode", args[0])
	var err error
	switch args[0] {
	case "receiver":
		var cfg config.Receiver
		if cfg, err = config.LoadReceiver(env); err == nil {
			err = app.Receiver(ctx, cfg, logger(stdout, cfg.LogLevel, args[0]), nil)
		}
	case "worker":
		var cfg config.Worker
		if cfg, err = config.LoadWorker(env); err == nil {
			err = app.Worker(ctx, cfg, logger(stdout, cfg.LogLevel, args[0]), nil)
		}
	case "web":
		var cfg config.Web
		if cfg, err = config.LoadWeb(env); err == nil {
			err = app.Web(ctx, cfg, logger(stdout, cfg.LogLevel, args[0]), nil)
		}
	case modeMCPToken:
		// The token goes to stdout; the logs to stderr.
		boot = logging.New(stderr, slog.LevelInfo).With("mode", args[0])
		err = mintMCPToken(env, args[1], stdout)
	case "migrate":
		var cfg config.Migrate
		if cfg, err = config.LoadMigrate(env); err == nil {
			err = app.Migrate(ctx, cfg, logger(stdout, cfg.LogLevel, args[0]))
		}
	default:
		fmt.Fprintln(stderr, usage)
		return exitUsage
	}
	if err != nil {
		boot.Error("exiting", "error", err)
		return exitFailed
	}
	return exitOK
}

// mintMCPToken prints identity's MCP token, signed with the configured
// key, on one line: session-<project> is the credential of project's ask
// Session (mcp.Keyring.MintSession), any other name an identity's.
func mintMCPToken(env config.Getenv, identity string, stdout io.Writer) error {
	key, err := config.LoadMCPKey(env)
	if err != nil {
		return err
	}
	keys, err := mcp.NewKeyring(key)
	if err != nil {
		return err
	}
	var token string
	if project, ok := strings.CutPrefix(identity, mcp.SessionTokenPrefix); ok {
		token, err = keys.MintSession(project)
	} else {
		token, err = keys.MintIdentity(identity)
	}
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(stdout, token)
	return err
}

func logger(w io.Writer, level slog.Level, mode string) *slog.Logger {
	return logging.New(w, level).With("mode", mode)
}
