package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// runMain makes the test binary behave as the exporter, so that a test can
// look at the exit code of the whole process.
const runMain = "SHELLY_EXPORTER_TEST_RUN_MAIN"

func TestMain(m *testing.M) {
	if os.Getenv(runMain) == "1" {
		main()
		return
	}
	os.Exit(m.Run())
}

// exporter returns a command that runs the exporter with no devices at addr.
func exporter(t *testing.T, addr string) (*exec.Cmd, *strings.Builder) {
	t.Helper()
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(cfg, []byte("listenAddress: "+addr+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, os.Args[0], "-config", cfg) // #nosec G204 -- this test binary
	cmd.Env = append(os.Environ(), runMain+"=1")
	out := &strings.Builder{}
	cmd.Stdout, cmd.Stderr = out, out
	return cmd, out
}

// freeAddress returns a loopback address that was free a moment ago.
func freeAddress(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	return addr
}

func waitUntilHealthy(t *testing.T, addr string) {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		resp, err := http.Get("http://" + addr + "/health")
		if err != nil {
			continue
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			return
		}
	}
	t.Fatal("the exporter did not become healthy")
}

func TestOccupiedPortExitsUnsuccessfully(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()

	cmd, out := exporter(t, l.Addr().String())
	err = cmd.Run()
	exit := new(exec.ExitError)
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("err = %v, want exit code 1\n%s", err, out)
	}
	if !strings.Contains(out.String(), "HTTP server failed") || !strings.Contains(out.String(), l.Addr().String()) {
		t.Errorf("want a message that names the address, got:\n%s", out)
	}
}

func TestTerminateExitsSuccessfully(t *testing.T) {
	addr := freeAddress(t)
	cmd, out := exporter(t, addr)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waitUntilHealthy(t, addr)
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("exit = %v, want success\n%s", err, out)
	}
}

// A request that is being answered when the stop comes still gets its reply.
func TestServeFinishesOpenRequests(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	srv := &http.Server{
		Addr:              freeAddress(t),
		ReadHeaderTimeout: time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			close(started)
			<-release
			_, _ = fmt.Fprint(w, "done")
		}),
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	served := make(chan error, 1)
	go func() { served <- serve(ctx, srv) }()

	reply := make(chan string, 1)
	go func() {
		for {
			resp, err := http.Get("http://" + srv.Addr)
			if err != nil {
				time.Sleep(10 * time.Millisecond) // not listening yet
				continue
			}
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			reply <- string(body)
			return
		}
	}()

	<-started
	stop()
	close(release)
	if got := <-reply; got != "done" {
		t.Errorf("reply = %q, want done", got)
	}
	if err := <-served; err != nil {
		t.Errorf("serve = %v, want nil", err)
	}
}
