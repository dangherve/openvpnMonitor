package main

import (
	"context"
	"errors"
	"fmt"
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

func TestDatabaseConnectionConfig(t *testing.T) {
	const base = `server: fr
timezone: UTC
database:
  user: custom_collector
  password: "test:password@with;symbols"
  name: custom_database
%s
instances:
  tcpFR:
    path: /var/log/openvpn/status
    protocol: tcp
`
	for _, tc := range []struct {
		name, settings, network, address, tls string
	}{
		{"default socket", "", "unix", "/run/mysqld/mysqld.sock", ""},
		{"explicit socket", "  socket: /var/lib/mysql/custom.sock", "unix", "/var/lib/mysql/custom.sock", ""},
		{"remote TCP", "  host: db.example.test\n  port: 3307\n  tls: true", "tcp", "db.example.test:3307", "true"},
		{"default TCP port", "  host: db.example.test", "tcp", "db.example.test:3306", ""},
		{"IPv6", "  host: \"2001:db8::1\"\n  port: 3308", "tcp", "[2001:db8::1]:3308", ""},
		{"legacy TCP", "  network: tcp\n  address: db.example.test:3333", "tcp", "db.example.test:3333", ""},
		{"legacy TCP host only", "  network: tcp\n  address: db.example.test", "tcp", "db.example.test:3306", ""},
		{"legacy Unix", "  network: unix\n  address: /tmp/mysql.sock", "unix", "/tmp/mysql.sock", ""},
		{"explicit TCP default", "  network: tcp", "tcp", "127.0.0.1:3306", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "collector.yml")
			if err := os.WriteFile(path, []byte(fmt.Sprintf(base, tc.settings)), 0600); err != nil {
				t.Fatal(err)
			}
			c, _, err := loadConfig(path)
			if err != nil {
				t.Fatal(err)
			}
			d := c.Database.driverConfig()
			if d.Net != tc.network || d.Addr != tc.address || d.DBName != "custom_database" ||
				d.User != "custom_collector" || d.Passwd != "test:password@with;symbols" || d.TLSConfig != tc.tls {
				t.Fatal("database configuration was not passed through correctly")
			}
		})
	}
	for _, bad := range []string{
		"  host: db.example.test\n  socket: /tmp/mysql.sock",
		"  network: unix\n  port: 3307",
		"  network: tcp\n  address: db.example.test:3306\n  host: other.example.test",
		"  host: db.example.test\n  port: 0",
		"  host: db.example.test\n  port: 65536",
		"  host: bad;host",
		"  socket: relative.sock",
		"  socket: /tmp/mysql.sock\n  tls: true",
	} {
		path := filepath.Join(t.TempDir(), "collector.yml")
		if err := os.WriteFile(path, []byte(fmt.Sprintf(base, bad)), 0600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := loadConfig(path); err == nil {
			t.Errorf("accepted invalid database config: %s", bad)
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
