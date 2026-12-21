package main

import (
	"flag"
	"fmt"
)

const (
	defaultRoot      = "/var/lib/mercy-registry"
	defaultMaxUpload = 4 << 30
	defaultMinFree   = 2 << 30
)

type config struct {
	listen      string
	root        string
	credentials string
	maxUpload   int64
	minFree     int64
}

// parseServeFlags reads the flags. Each flag's default is its environment variable when that is
// set, so a flag on the command line beats the environment.
func parseServeFlags(args []string, getenv func(string) string, t terminal) (config, error) {
	fs := flag.NewFlagSet("mercy-registry serve", flag.ContinueOnError)
	fs.SetOutput(t.err)
	fs.Usage = func() { fmt.Fprint(t.err, usage) }

	env := func(name, fallback string) string {
		if v := getenv("MERCY_REGISTRY_" + name); v != "" {
			return v
		}
		return fallback
	}
	maxUpload, minFree := sizeFlag{defaultMaxUpload}, sizeFlag{defaultMinFree}
	for name, f := range map[string]*sizeFlag{"MAX_UPLOAD": &maxUpload, "MIN_FREE": &minFree} {
		if v := env(name, ""); v != "" {
			if err := f.Set(v); err != nil {
				return config{}, fmt.Errorf("MERCY_REGISTRY_%s: %w", name, err)
			}
		}
	}

	var c config
	fs.StringVar(&c.listen, "listen", env("LISTEN", ":5000"), "address to listen on")
	fs.StringVar(&c.root, "root", env("ROOT", defaultRoot), "directory that holds the data")
	fs.StringVar(&c.credentials, "credentials", env("CREDENTIALS", ""), "file of user:hash lines, without it the registry is read-only")
	fs.Var(&maxUpload, "max-upload", "largest upload, such as 4GiB")
	fs.Var(&minFree, "min-free", "refuse uploads when less disk than this is free, such as 2GiB")
	if err := fs.Parse(args); err != nil {
		return config{}, errUsage
	}
	if fs.NArg() > 0 {
		return config{}, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	c.maxUpload, c.minFree = maxUpload.bytes, minFree.bytes
	return c, nil
}
