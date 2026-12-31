package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/karma-git/stackbyline/internal/app"
)

func processConfig(t *testing.T, mode, addr string) app.Config {
	t.Helper()
	opt, err := app.ParseStartup([]string{
		"--demo", "--base-url=http://localhost:3000", "--listen=" + addr, "--relay-process=" + mode,
		"--enable-translation", "--translation-url=https://example.invalid/chat/completions",
		"--translation-model=model", "--translation-api-key=fixture",
	}, func(string) (string, bool) { return "", false }, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	return opt.Config
}

func TestBindFailureAndWorker(t *testing.T) {
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	for _, mode := range []string{"web", "all", "worker"} {
		t.Run(mode, func(t *testing.T) {
			cfg := processConfig(t, mode, occupied.Addr().String())
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			called := false
			err := serve(ctx, cfg, http.NotFoundHandler(), func(context.Context) { called = true })
			if mode == "worker" {
				if err != nil || !called {
					t.Fatalf("worker must run jobs without binding the occupied port: %v", err)
				}
			} else if !errors.Is(err, syscall.EADDRINUSE) || called {
				t.Fatalf("expected bind failure before running jobs, got %v", err)
			}
		})
	}
}

// Exercise the real signal handler in a child so a regression cannot kill the
// test runner. Hold the response open until the listener stops accepting.
func TestSIGTERM(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires Unix signals")
	}
	if mode := os.Getenv("STACKBYLINE_TEST_PROCESS"); mode != "" {
		log.SetFlags(0)
		log.SetOutput(os.Stdout)
		cfg := processConfig(t, mode, "127.0.0.1:0")
		ctx, cancel := shutdownContext()
		defer cancel()
		h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.(http.Flusher).Flush()
			if _, err := io.ReadFull(os.Stdin, make([]byte, 1)); err == nil && r.Context().Err() == nil {
				io.WriteString(w, "finished")
			}
		})
		ran := false
		err := serve(ctx, cfg, h, func(ctx context.Context) {
			ran = true
			<-ctx.Done()
		})
		if err != nil || ran != (mode == "all") {
			t.Fatalf("serve %s: jobs=%v, err=%v", mode, ran, err)
		}
		return
	}
	for _, mode := range []string{"web", "all"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestSIGTERM$")
			cmd.Env = []string{"STACKBYLINE_TEST_PROCESS=" + mode}
			cmd.Stderr = os.Stderr
			out, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			release, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if cmd.ProcessState == nil {
					cancel()
					_ = cmd.Wait()
				}
			}()
			var addr string
			if _, err := fmt.Fscanf(bufio.NewReader(out), "serving on %s", &addr); err != nil {
				t.Fatal(err)
			}
			client := http.Client{Timeout: 15 * time.Second}
			res, err := client.Get("http://" + addr)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}
			for {
				if ctx.Err() != nil {
					t.Fatal("listener still accepting requests after SIGTERM")
				}
				conn, err := net.DialTimeout("tcp", addr, time.Second)
				if errors.Is(err, syscall.ECONNREFUSED) {
					break
				}
				// Closing the listener can reset a handshake already in flight.
				// Keep probing until a new connection is actually refused.
				if err != nil && !errors.Is(err, syscall.ECONNRESET) {
					t.Fatal(err)
				}
				if conn != nil {
					conn.Close()
				}
				time.Sleep(10 * time.Millisecond)
			}
			if _, err := release.Write([]byte{1}); err != nil {
				t.Fatal(err)
			}
			body, err := io.ReadAll(res.Body)
			if err != nil || string(body) != "finished" {
				t.Fatalf("draining response: %q, %v", body, err)
			}
			if err := cmd.Wait(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestCheckConfigOffline(t *testing.T) {
	if os.Getenv("STACKBYLINE_TEST_CHECK_CONFIG") == "1" {
		os.Args = []string{"server", "--check-config"}
		main()
		return
	}
	// The same occupied address catches both an accidental bind and a dial.
	ln, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	addr := ln.Addr().String()
	media := t.TempDir() + "/media"
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCheckConfigOffline$")
	cmd.Env = []string{
		"STACKBYLINE_TEST_CHECK_CONFIG=1", "BASE_URL=https://example.test",
		"LISTEN=" + addr, "MEDIA_DIR=" + media, "DATABASE_URL=postgres://fixture@" + addr + "/test",
		"ENABLE_OIDC=true", "OIDC_ISSUER=https://" + addr, "OIDC_CLIENT_ID=test", "OIDC_CLIENT_SECRET=fixture",
	}
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "configuration valid") {
		t.Fatalf("--check-config: %v, %s", err, out)
	}
	if _, err := os.Stat(media); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unexpected media directory: %v", err)
	}
	if err := ln.SetDeadline(time.Now().Add(50 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if conn, err := ln.Accept(); err == nil {
		conn.Close()
		t.Fatal("--check-config opened a connection")
	} else if !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatal(err)
	}
}
