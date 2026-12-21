package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/petrusjohannesmaas/mercy-os/registry/internal/storage"
)

// gcCommand cleans a data directory while the service is stopped, and prints what it removed.
func gcCommand(args []string, t terminal) error {
	fs := flag.NewFlagSet("mercy-registry gc", flag.ContinueOnError)
	fs.SetOutput(t.err)
	root := fs.String("root", defaultRoot, "directory that holds the data")
	untagged := fs.Bool("untagged", false, "also remove manifests that no tag or other manifest needs")
	grace := fs.Duration("grace", gcGrace, "keep anything newer than this")
	if err := fs.Parse(args); err != nil {
		return errUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintln(t.err, "usage: mercy-registry gc [--root DIR] [--untagged] [--grace 24h]")
		return errUsage
	}
	if *grace < 0 {
		return errors.New("--grace must not be negative")
	}
	// Open would create a missing folder, and a mistyped path would look like a clean registry.
	if _, err := os.Stat(filepath.Join(*root, "repositories")); err != nil {
		return fmt.Errorf("%s does not hold a registry: %w", *root, err)
	}
	// Open takes the lock on the directory, so this fails while the service runs.
	store, err := storage.Open(*root, storage.Options{})
	if err != nil {
		return fmt.Errorf("cannot open %s (is the service still running?): %w", *root, err)
	}
	defer store.Close()

	uploads, err := store.CleanUploads(*grace)
	if err != nil {
		return err
	}
	res, err := store.CollectGarbage(storage.GCOptions{Grace: *grace, Untagged: *untagged})
	if err != nil {
		return err
	}
	fmt.Fprintf(t.out, "removed %d abandoned uploads\n", uploads)
	if *untagged {
		fmt.Fprintf(t.out, "removed %d untagged manifests\n", res.Manifests)
	}
	fmt.Fprintf(t.out, "removed %d blobs, freeing %d bytes\n", res.Blobs, res.Bytes)
	return nil
}
