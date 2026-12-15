package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

// errUsage means the arguments were wrong and the usage text was already printed.
var errUsage = errors.New("usage")

// terminal is where a command reads and writes, so tests can replace it.
type terminal struct {
	in  io.Reader
	out io.Writer
	err io.Writer
}

const usage = `Usage:
  mercy-registry [serve] [--listen :5000] [--root DIR] [--credentials FILE]
                 [--max-upload 4GiB] [--min-free 2GiB]
  mercy-registry hash-password USER    reads the password on standard input
  mercy-registry gc [--root DIR] [--untagged] [--grace 24h]
  mercy-registry version

Each serve flag has an environment variable: MERCY_REGISTRY_LISTEN, MERCY_REGISTRY_ROOT,
MERCY_REGISTRY_CREDENTIALS, MERCY_REGISTRY_MAX_UPLOAD and MERCY_REGISTRY_MIN_FREE.
A flag beats its environment variable. Sizes look like 4GiB, 500MB or plain bytes.
`

// run is main without the process: it returns the exit code.
func run(ctx context.Context, args []string, getenv func(string) string, t terminal) int {
	cmd, rest := "serve", args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, rest = args[0], args[1:]
	}
	var err error
	switch cmd {
	case "serve":
		err = serveCommand(ctx, rest, getenv, t)
	case "hash-password":
		err = hashPasswordCommand(rest, t)
	case "gc":
		err = gcCommand(rest, t)
	case "version":
		fmt.Fprintln(t.out, "mercy-registry", version)
	case "help":
		fmt.Fprint(t.out, usage)
	default:
		fmt.Fprintf(t.err, "mercy-registry: unknown command %q\n\n%s", cmd, usage)
		return 2
	}
	switch {
	case err == nil:
		return 0
	case errors.Is(err, errUsage):
		return 2
	}
	fmt.Fprintln(t.err, "mercy-registry:", err)
	return 1
}
