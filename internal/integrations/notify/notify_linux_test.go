//go:build linux

package notify

import (
	"bufio"
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// fakeDaemon records the arguments of org.freedesktop.Notifications.Notify.
type fakeDaemon struct {
	mu    sync.Mutex
	calls []fakeCall
}

type fakeCall struct {
	appName string
	summary string
	body    string
	expire  int32
}

func (f *fakeDaemon) Notify(appName string, _ uint32, _ string, summary, body string, _ []string, _ map[string]dbus.Variant, expire int32) *dbus.Error {
	f.mu.Lock()
	f.calls = append(f.calls, fakeCall{appName: appName, summary: summary, body: body, expire: expire})
	f.mu.Unlock()
	return nil
}

func (f *fakeDaemon) snapshot() []fakeCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]fakeCall(nil), f.calls...)
}

func startSessionBus(t *testing.T) string {
	t.Helper()
	bin, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("dbus-daemon not installed; skipping notify D-Bus test")
	}
	dir, err := os.MkdirTemp("", "ytm-notify-")
	if err != nil {
		t.Fatal(err)
	}
	addr := "unix:path=" + filepath.Join(dir, "bus")
	cmd := exec.Command(bin, "--session", "--nofork", "--nopidfile", "--nosyslog", "--print-address=1", "--address="+addr)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = os.RemoveAll(dir)
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		_ = os.RemoveAll(dir)
		t.Skipf("cannot start dbus-daemon: %v", err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
		_ = os.RemoveAll(dir)
	})

	type lineResult struct {
		line string
		err  error
	}
	lines := make(chan lineResult, 1)
	go func() {
		line, err := bufio.NewReader(stdout).ReadString('\n')
		lines <- lineResult{line: line, err: err}
	}()
	select {
	case r := <-lines:
		if r.err != nil {
			t.Fatalf("dbus-daemon address: %v (stderr: %s)", r.err, stderr.String())
		}
		return strings.TrimSpace(r.line)
	case <-time.After(5 * time.Second):
		t.Fatalf("dbus-daemon did not print an address (stderr: %s)", stderr.String())
		return ""
	}
}

func TestNotifyLinux(t *testing.T) {
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", startSessionBus(t))

	server, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatalf("connect session bus: %v", err)
	}
	t.Cleanup(func() { _ = server.Close() })
	daemon := &fakeDaemon{}
	if err := server.Export(daemon, notificationsPath, notificationsBusName); err != nil {
		t.Fatalf("export fake daemon: %v", err)
	}
	reply, err := server.RequestName(notificationsBusName, dbus.NameFlagDoNotQueue)
	if err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		t.Fatalf("request %s: %v %v", notificationsBusName, reply, err)
	}

	b, err := Open(Options{})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = b.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err = b.Notify(ctx, Notification{Summary: "Now Playing", Body: "Song — Band", Timeout: 5 * time.Second})
	if err != nil {
		t.Fatalf("Notify: %v", err)
	}

	calls := daemon.snapshot()
	if len(calls) != 1 {
		t.Fatalf("calls = %+v, want 1", calls)
	}
	c := calls[0]
	if c.appName != AppName || c.summary != "Now Playing" || c.body != "Song — Band" || c.expire != 5000 {
		t.Errorf("call = %+v", c)
	}
}

func TestOpenWithoutSessionBus(t *testing.T) {
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path="+filepath.Join(t.TempDir(), "missing-bus"))
	if b, err := Open(Options{}); err == nil {
		_ = b.Close()
		t.Fatal("Open succeeded without a session bus")
	}
}
