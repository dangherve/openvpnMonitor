package main

import (
	"context"
	"database/sql"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/go-sql-driver/mysql"
)

func collect(ctx context.Context, db *sql.DB, c config, location *time.Location, name string, instance instanceConfig) error {
	s, err := readSnapshot(instance.Path, location, instance.StaleTimeout)
	if err == nil {
		operation, cancel := context.WithTimeout(ctx, 30*time.Second)
		err = saveSnapshot(operation, db, c.Server, name, instance, s)
		cancel()
	}
	if err == nil || ctx.Err() != nil {
		return err
	}

	// Keep previous client records and successful snapshot timestamp intact on
	// failure. Use a fresh, bounded context in case the previous query timed out.
	operation, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if recordErr := recordError(operation, db, c.Server, name, instance); recordErr != nil {
		return fmt.Errorf("%w; cannot record error: %v", err, recordErr)
	}
	return err
}

func monitor(ctx context.Context, c config, once bool, run func(context.Context, string, instanceConfig) error) bool {
	var workers sync.WaitGroup
	var failed atomic.Bool
	for name, instance := range c.Instances {
		workers.Add(1)
		go func(name string, instance instanceConfig) {
			defer workers.Done()
			for ctx.Err() == nil {
				if err := run(ctx, name, instance); err != nil && ctx.Err() == nil {
					failed.Store(true)
					log.Printf("%s: %v", name, err)
				}
				if once {
					return
				}
				// Schedule the next cycle after this one finishes; never overlap
				// polls for the same instance.
				timer := time.NewTimer(time.Duration(c.PollInterval) * time.Second)
				select {
				case <-ctx.Done():
					timer.Stop()
					return
				case <-timer.C:
				}
			}
		}(name, instance)
	}
	workers.Wait()
	return !failed.Load()
}

func run() int {
	path := flag.String("config", "/etc/openvpn-monitor/collector.yml", "collector YAML configuration")
	once := flag.Bool("once", false, "collect each instance once and exit")
	flag.Parse()
	if flag.NArg() != 0 {
		log.Print("unexpected positional arguments; use --config")
		return 1
	}
	c, location, err := loadConfig(*path)
	if err != nil {
		log.Print(err)
		return 1
	}
	connector, err := mysql.NewConnector(c.Database.driverConfig())
	if err != nil {
		log.Print("invalid database connection settings")
		return 1
	}
	db := sql.OpenDB(connector)
	defer db.Close()
	db.SetMaxOpenConns(len(c.Instances))
	db.SetMaxIdleConns(len(c.Instances))
	db.SetConnMaxLifetime(3 * time.Minute)
	db.SetConnMaxIdleTime(time.Minute)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log.Printf("monitoring %d instance(s) on %s", len(c.Instances), c.Server)
	// Do not require a successful initial ping: a persistent service must
	// recover automatically when MariaDB becomes available again.
	ok := monitor(ctx, c, *once, func(ctx context.Context, name string, instance instanceConfig) error {
		return collect(ctx, db, c, location, name, instance)
	})
	if *once && (!ok || ctx.Err() != nil) {
		return 1
	}
	return 0
}

func main() {
	os.Exit(run())
}
