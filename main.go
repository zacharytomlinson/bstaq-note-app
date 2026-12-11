package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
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
	addr := flags.String("listen", "127.0.0.1:8080", "HTTP listen address")
	if err := flags.Parse(args); err != nil {
		return err
	}
	args = flags.Args()
	if len(args) == 0 {
		return errors.New("expected init, serve, user-create, user-rotate, team-create, member-add or member-remove")
	}
	s, err := openStore(ctx, *path, *domain, *lease)
	if err != nil {
		return err
	}
	defer s.pool.Close()
	switch args[0] {
	case "init":
		if len(args) == 1 {
			return nil
		}
	case "serve":
		if len(args) == 1 {
			return serve(ctx, *addr, s)
		}
	case "user-create", "user-rotate":
		if len(args) == 2 {
			t, err := s.provision(ctx, args[1], args[0] == "user-rotate")
			if err != nil {
				return err
			}
			_, err = fmt.Println(t.encode())
			return err
		}
	case "team-create":
		if len(args) == 2 {
			t, err := s.createTeam(ctx, args[1])
			if err != nil {
				return err
			}
			_, err = fmt.Println(t.ID)
			return err
		}
	case "member-add", "member-remove":
		if len(args) == 3 {
			id, err := positiveID(args[2])
			if err != nil {
				return err
			}
			return s.membership(ctx, args[1], TeamID(id), args[0] == "member-add")
		}
	}
	return errors.New("unknown command or incorrect arguments")
}

func serve(ctx context.Context, addr string, s *Store) error {
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	server := &http.Server{Handler: newAPI(s), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second,
		WriteTimeout: 20 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10,
		BaseContext: func(net.Listener) context.Context { return ctx }}
	stopped := make(chan error, 1)
	go func() { stopped <- server.Serve(listener) }()
	select {
	case err := <-stopped:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			server.Close()
			return err
		}
		return nil
	}
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
