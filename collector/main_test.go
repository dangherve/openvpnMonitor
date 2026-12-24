package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestConfig(t *testing.T) {
	data := `server: fr
timezone: UTC
database:
  user: collector
  password: "secret"
instances:
  tcpFR:
    path: /var/log/openvpn/status
    protocol: tcp
`
	path := filepath.Join(t.TempDir(), "collector.yml")
	write := func(data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(data)
	c, location, err := loadConfig(path)
	if err != nil || location != time.UTC || c.PollInterval != 10 || c.Instances["tcpFR"].StaleTimeout != 60 ||
		c.Database.Network != "unix" || c.Database.Address != "/run/mysqld/mysqld.sock" {
		t.Fatalf("defaults: %+v %v", c, err)
	}
	write(data + "poll_interval: 3\n")
	if c, _, err := loadConfig(path); err != nil || c.PollInterval != 3 {
		t.Fatal("custom interval", err)
	}
	for _, bad := range []string{data + "unexpected: true\n", data + "poll_interval: -1\n",
		strings.Replace(data, "protocol: tcp", "protocol: invalid", 1),
		strings.Replace(data, "path: /", "path: ", 1), data + "---\nother: true\n"} {
		write(bad)
		if _, _, err := loadConfig(path); err == nil {
			t.Fatal("accepted invalid config")
		}
	}
}

func TestMonitorOnceConcurrent(t *testing.T) {
	c := config{Instances: map[string]instanceConfig{"tcp": {}, "udp": {}}}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	started := make(chan string, 2)
	release := make(chan struct{})
	result := make(chan bool, 1)
	go func() {
		result <- monitor(ctx, c, true, func(ctx context.Context, name string, _ instanceConfig) error {
			started <- name
			select {
			case <-release:
			case <-ctx.Done():
			}
			if name == "tcp" {
				return errors.New("test failure")
			}
			return nil
		})
	}()
	seen := map[string]bool{}
	for range c.Instances {
		select {
		case name := <-started:
			seen[name] = true
		case <-ctx.Done():
			t.Fatal("workers did not start independently")
		}
	}
	close(release)
	if len(seen) != 2 || <-result {
		t.Fatal("once did not report per-instance failure")
	}
}

func TestMonitorRepeatsAndStops(t *testing.T) {
	c := config{PollInterval: 1, Instances: map[string]instanceConfig{"tcp": {}}}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	calls := 0
	monitor(ctx, c, false, func(context.Context, string, instanceConfig) error {
		calls++
		if calls == 2 {
			cancel()
		}
		return nil
	})
	if calls != 2 {
		t.Fatalf("expected 2 polls, got %d", calls)
	}
}
