package main

import (
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"gopkg.in/yaml.v3"
)

type databaseConfig struct {
	Network  string `yaml:"network"`
	Address  string `yaml:"address"` // Legacy combined address.
	Host     string `yaml:"host"`
	Port     *int   `yaml:"port"`
	Socket   string `yaml:"socket"`
	Name     string `yaml:"name"`
	User     string `yaml:"user"`
	Password string `yaml:"password"`
	TLS      bool   `yaml:"tls"`
}

type instanceConfig struct {
	Path         string `yaml:"path"`
	Protocol     string `yaml:"protocol"`
	StaleTimeout int64  `yaml:"stale_timeout"`
}

type config struct {
	Server       string                    `yaml:"server"`
	Timezone     string                    `yaml:"timezone"`
	PollInterval int64                     `yaml:"poll_interval"`
	Database     databaseConfig            `yaml:"database"`
	Instances    map[string]instanceConfig `yaml:"instances"`
}

var identifier = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,64}$`)

func loadConfig(path string) (config, *time.Location, error) {
	c := config{
		PollInterval: 10,
		Database: databaseConfig{
			Name: "openvpn_monitor",
		},
	}
	file, err := os.Open(path)
	if err != nil {
		return c, nil, fmt.Errorf("open config: %w", err)
	}
	defer file.Close()
	decoder := yaml.NewDecoder(file)
	decoder.KnownFields(true)
	if err := decoder.Decode(&c); err != nil {
		// YAML errors can include config values (including passwords).
		return c, nil, fmt.Errorf("invalid YAML configuration")
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return c, nil, fmt.Errorf("expected one YAML document")
	}
	if !identifier.MatchString(c.Server) || len(c.Instances) == 0 {
		return c, nil, fmt.Errorf("invalid server identifier or no local instances configured")
	}
	if c.PollInterval < 1 || c.PollInterval > 86400 {
		return c, nil, fmt.Errorf("poll_interval must be between 1 and 86400 seconds")
	}
	if c.Timezone == "" {
		return c, nil, fmt.Errorf("timezone is required")
	}
	location, err := time.LoadLocation(c.Timezone)
	if err != nil {
		return c, nil, fmt.Errorf("invalid timezone: %w", err)
	}
	if err := c.Database.resolveAddress(); err != nil {
		return c, nil, err
	}
	for name, instance := range c.Instances {
		if instance.StaleTimeout == 0 {
			instance.StaleTimeout = 60
		}
		if !identifier.MatchString(name) || !filepath.IsAbs(instance.Path) ||
			(instance.Protocol != "tcp" && instance.Protocol != "udp") ||
			instance.StaleTimeout < 10 || instance.StaleTimeout > 4294967295 {
			return c, nil, fmt.Errorf("invalid instance configuration: %s", name)
		}
		c.Instances[name] = instance
	}
	return c, location, nil
}

// resolveAddress accepts explicit host/port or socket, while preserving the
// v0.2 network/address format. No connection settings means the old Unix default.
func (c *databaseConfig) resolveAddress() error {
	if c.Name == "" || c.User == "" {
		return fmt.Errorf("database name and user are required")
	}
	explicitTCP := c.Host != "" || c.Port != nil
	if c.Address != "" && (explicitTCP || c.Socket != "") {
		return fmt.Errorf("database address cannot be combined with host, port or socket")
	}
	if explicitTCP && c.Socket != "" {
		return fmt.Errorf("database socket cannot be combined with host or port")
	}
	if c.Network == "" {
		if explicitTCP {
			c.Network = "tcp"
		} else {
			c.Network = "unix"
		}
	}
	switch c.Network {
	case "unix":
		if explicitTCP || c.TLS {
			return fmt.Errorf("unix database connections cannot use host, port or TLS")
		}
		if c.Socket != "" {
			c.Address = c.Socket
		}
		if c.Address == "" {
			c.Address = "/run/mysqld/mysqld.sock"
		}
		if !filepath.IsAbs(c.Address) {
			return fmt.Errorf("unix database connections require an absolute socket path")
		}
	case "tcp":
		if c.Socket != "" {
			return fmt.Errorf("TCP database connections cannot use a Unix socket")
		}
		if c.Address == "" {
			host := c.Host
			if host == "" {
				host = "127.0.0.1"
			}
			port := 3306
			if c.Port != nil {
				port = *c.Port
			}
			if port < 1 || port > 65535 || !validDatabaseHost(host) {
				return fmt.Errorf("invalid database host or port")
			}
			c.Address = net.JoinHostPort(host, strconv.Itoa(port))
		} else {
			host, port, err := net.SplitHostPort(c.Address)
			// The previous driver also accepted a host without an explicit port.
			if err != nil && validDatabaseHost(c.Address) {
				c.Address = net.JoinHostPort(c.Address, "3306")
				return nil
			}
			n, portErr := strconv.Atoi(port)
			if err != nil || portErr != nil || n < 1 || n > 65535 || !validDatabaseHost(host) {
				return fmt.Errorf("invalid legacy TCP database address")
			}
		}
	default:
		return fmt.Errorf("database network must be unix or tcp")
	}
	return nil
}

func validDatabaseHost(host string) bool {
	// Use a bare IPv6 address; net.JoinHostPort adds the brackets.
	return net.ParseIP(host) != nil ||
		(host != "" && !strings.ContainsAny(host, ":[]; /\\\t\r\n\x00"))
}

func (c databaseConfig) driverConfig() *mysql.Config {
	d := mysql.NewConfig()
	d.User = c.User
	d.Passwd = c.Password
	d.Net = c.Network
	d.Addr = c.Address
	d.DBName = c.Name
	d.Params = map[string]string{"charset": "utf8mb4"}
	d.Timeout = 5 * time.Second
	d.ReadTimeout = 10 * time.Second
	d.WriteTimeout = 10 * time.Second
	if c.TLS {
		d.TLSConfig = "true"
	}
	return d
}
