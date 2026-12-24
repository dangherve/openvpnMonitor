package main

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"time"
)

func recordError(ctx context.Context, db *sql.DB, server, name string, instance instanceConfig) error {
	_, err := db.ExecContext(ctx, `INSERT INTO instances
        (server, name, protocol, stale_timeout, status, checked_at, error_message)
        VALUES (?, ?, ?, ?, 'error', ?, 'Status unavailable or invalid')
        ON DUPLICATE KEY UPDATE protocol=VALUES(protocol), stale_timeout=VALUES(stale_timeout),
        status='error', checked_at=VALUES(checked_at), error_message=VALUES(error_message)`,
		server, name, instance.Protocol, instance.StaleTimeout, time.Now().Unix())
	return err
}

func nullableAddress(address string) any {
	if address == "" {
		return nil
	}
	return address
}

func saveSnapshot(ctx context.Context, db *sql.DB, server, name string, instance instanceConfig, s snapshot) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Create the owned instance if necessary, then lock it for the transaction.
	_, err = tx.ExecContext(ctx, `INSERT INTO instances
        (server, name, protocol, stale_timeout, status, checked_at)
        VALUES (?, ?, ?, ?, 'error', ?) ON DUPLICATE KEY UPDATE name=name`,
		server, name, instance.Protocol, instance.StaleTimeout, time.Now().Unix())
	if err != nil {
		return err
	}
	var previous sql.NullInt64
	err = tx.QueryRowContext(ctx, "SELECT snapshot_at FROM instances WHERE server=? AND name=? FOR UPDATE",
		server, name).Scan(&previous)
	if err != nil {
		return err
	}
	if previous.Valid && previous.Int64 > s.Timestamp {
		return fmt.Errorf("snapshot timestamp moved backwards")
	}

	upsert, err := tx.PrepareContext(ctx, `INSERT INTO clients
        (server, instance, common_name, virtual_ipv4, virtual_ipv6, real_address, connected,
         connected_since, first_seen, last_seen, disconnected_at, bytes_received, bytes_sent)
        VALUES (?, ?, ?, ?, ?, ?, 1, ?, ?, ?, NULL, ?, ?)
        ON DUPLICATE KEY UPDATE virtual_ipv4=VALUES(virtual_ipv4), virtual_ipv6=VALUES(virtual_ipv6),
        real_address=VALUES(real_address), connected=1, connected_since=VALUES(connected_since),
        last_seen=VALUES(last_seen), disconnected_at=NULL, bytes_received=VALUES(bytes_received),
        bytes_sent=VALUES(bytes_sent)`)
	if err != nil {
		return err
	}
	defer upsert.Close()
	for _, c := range s.Clients {
		// Pass unsigned counters as decimal strings; database/sql does not accept
		// uint64 values with the high bit set on all drivers.
		_, err = upsert.ExecContext(ctx, server, name, c.Name, nullableAddress(c.IPv4),
			nullableAddress(c.IPv6), c.RealAddress, c.ConnectedSince, s.Timestamp, s.Timestamp,
			strconv.FormatUint(c.Received, 10), strconv.FormatUint(c.Sent, 10))
		if err != nil {
			return err
		}
	}

	active, err := tx.QueryContext(ctx, "SELECT common_name FROM clients WHERE server=? AND instance=? AND connected=1",
		server, name)
	if err != nil {
		return err
	}
	var disconnected []string
	for active.Next() {
		var commonName string
		if err := active.Scan(&commonName); err != nil {
			active.Close()
			return err
		}
		if _, online := s.Clients[commonName]; !online {
			disconnected = append(disconnected, commonName)
		}
	}
	err = active.Err()
	active.Close() // Close result set before executing additional statements.
	if err != nil {
		return err
	}
	for _, commonName := range disconnected {
		_, err := tx.ExecContext(ctx, `UPDATE clients SET connected=0, disconnected_at=?
            WHERE server=? AND instance=? AND common_name=? AND connected=1`,
			s.Timestamp, server, name, commonName)
		if err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE instances SET protocol=?, stale_timeout=?, status='ok',
        snapshot_at=?, checked_at=?, error_message=NULL WHERE server=? AND name=?`,
		instance.Protocol, instance.StaleTimeout, s.Timestamp, time.Now().Unix(), server, name)
	if err != nil {
		return err
	}
	return tx.Commit()
}
