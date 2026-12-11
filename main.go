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
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

func run(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("bstaq-note-app", flag.ContinueOnError)
	path := flags.String("db", "", "SQLite database file")
	var domain *string
	flags.Func("domain", "organization email domain (preconfigure or check)", func(value string) error { domain = &value; return nil })
	lease := flags.Duration("lease", 15*time.Minute, "editing lease duration")
	addr := flags.String("listen", "127.0.0.1:8080", "HTTP listen address")
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "Usage: bstaq-note-app [flags] COMMAND [arguments]")
		fmt.Fprintln(flags.Output(), "Commands: init, serve, user-create EMAIL, user-rotate EMAIL, team-create NAME, member-add EMAIL TEAM_ID, member-remove EMAIL TEAM_ID")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	args = flags.Args()
	desktop := len(args) == 0
	if desktop {
		args = []string{"serve"}
	}
	if *path == "" {
		// Honor the original working-directory database on upgrade.
		if _, err := os.Stat("notes.db"); err == nil {
			*path = "notes.db"
		} else if !os.IsNotExist(err) {
			return err
		} else {
			dir, err := os.UserConfigDir()
			if err != nil {
				return err
			}
			dir = filepath.Join(dir, "bstaq-note-app")
			if err = os.MkdirAll(dir, 0700); err != nil {
				return err
			}
			*path = filepath.Join(dir, "notes.db")
		}
	}
	arity := map[string]int{"init": 1, "serve": 1, "user-create": 2, "user-rotate": 2, "team-create": 2, "member-add": 3, "member-remove": 3}
	if len(args) != arity[args[0]] {
		return configError("unknown command or incorrect arguments (see -help)")
	}
	s, err := openStore(ctx, *path, domain, *lease)
	if err != nil {
		return err
	}
	defer s.pool.Close()
	switch args[0] {
	case "init":
		return nil
	case "serve":
		return serve(ctx, *addr, *path, s, desktop)
	case "user-create", "user-rotate":
		var t secret
		if args[0] == "user-rotate" {
			t, err = s.rotateCredential(ctx, args[1])
		} else {
			t, err = s.createUser(ctx, args[1], false)
		}
		if err != nil {
			return err
		}
		_, err = fmt.Println(t.encode())
		return err
	case "team-create":
		t, err := s.createTeam(ctx, args[1])
		if err != nil {
			return err
		}
		_, err = fmt.Println(t.ID)
		return err
	default: // member-add or member-remove
		id, err := positiveID(args[2])
		if err != nil {
			return err
		}
		return s.membership(ctx, args[1], TeamID(id), args[0] == "member-add")
	}
}

func serve(ctx context.Context, addr, dbPath string, s *Store, desktop bool) error {
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	defer listener.Close()
	api := newAPI(s)
	invite, code, err := invitation(ctx, s, dbPath)
	if err != nil {
		return err
	}
	if invite != nil {
		defer os.Remove(invite.file)
		fmt.Fprintf(os.Stderr, "Local setup code file beside the database: %s\n", filepath.Base(invite.file))
	}
	api.invite = invite
	server := &http.Server{Handler: api, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second,
		WriteTimeout: 20 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10}
	stopped := make(chan error, 1)
	go func() { stopped <- server.Serve(listener) }()
	endpoint := listener.Addr().(*net.TCPAddr)
	ip := endpoint.IP
	if ip.IsUnspecified() {
		ip = net.IPv4(127, 0, 0, 1)
	}
	url := "http://" + net.JoinHostPort(ip.String(), strconv.Itoa(endpoint.Port)) + "/"
	fmt.Fprintln(os.Stderr, "Open", url)
	if desktop {
		target := url
		if invite != nil {
			target += "#setup=" + code
		}
		go func() {
			if err := openBrowser(target); err != nil {
				fmt.Fprintln(os.Stderr, "Browser launch failed. Open", url)
			}
		}()
	}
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
		fmt.Fprintln(os.Stderr, operatorDiagnostic(err))
		os.Exit(1)
	}
}

// Only these messages are written verbatim. Driver and OS errors may contain
// paths, bound values or other user-controlled text.
type configError string

func (e configError) Error() string { return string(e) }
func operatorDiagnostic(err error) string {
	var cfg configError
	var errno syscall.Errno
	switch {
	case errors.As(err, &cfg):
		return cfg.Error()
	case errors.Is(err, errDomainConflict), errors.Is(err, errConflict), errors.Is(err, errMissing), errors.Is(err, errInput):
		return err.Error()
	case errors.As(err, &errno):
		return "Operating system: " + errno.Error()
	default:
		return failureDescription(err)
	}
}
