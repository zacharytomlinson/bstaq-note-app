package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func run(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("bstaq-note-app", flag.ContinueOnError)
	path := flags.String("db", "notes.db", "SQLite database file")
	domain := flags.String("domain", "", "organization email domain (required)")
	lease := flags.Duration("lease", 15*time.Minute, "editing lease duration")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 1 || flags.Arg(0) != "init" {
		return errors.New("expected command: init")
	}
	s, err := openStore(ctx, *path, *domain, *lease)
	if err != nil {
		return err
	}
	return s.pool.Close()
}
func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
