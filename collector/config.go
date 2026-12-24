package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/go-sql-driver/mysql"
	"gopkg.in/yaml.v3"
)

type databaseConfig struct {
	Network  string `yaml:"network"`
	Address  string `yaml:"address"`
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
			Network: "unix",
			Name:    "openvpn_monitor",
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
	if c.Database.Address == "" {
		switch c.Database.Network {
		case "unix":
			c.Database.Address = "/run/mysqld/mysqld.sock"
		case "tcp":
			c.Database.Address = "127.0.0.1:3306"
		}
	}
	if (c.Database.Network != "unix" && c.Database.Network != "tcp") ||
		c.Database.Name == "" || c.Database.User == "" {
		return c, nil, fmt.Errorf("invalid database configuration")
	}
	if c.Database.Network == "unix" && (!filepath.IsAbs(c.Database.Address) || c.Database.TLS) {
		return c, nil, fmt.Errorf("unix database connections require an absolute socket path and no TLS")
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
