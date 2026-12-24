package main

import (
	"context"
	"database/sql/driver"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestSaveSnapshotTransaction(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	result := sqlmock.NewResult(0, 1)
	instance := instanceConfig{Protocol: "tcp", StaleTimeout: 60}
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO instances").WithArgs("fr", "tcpFR", "tcp", int64(60), sqlmock.AnyArg()).WillReturnResult(result)
	mock.ExpectQuery("SELECT snapshot_at FROM instances").WithArgs("fr", "tcpFR").
		WillReturnRows(sqlmock.NewRows([]string{"snapshot_at"}).AddRow(stamp - 10))
	upsert := mock.ExpectPrepare("INSERT INTO clients")
	upsert.ExpectExec().WithArgs("fr", "tcpFR", "fixe", "10.8.0.2", nil, "192.0.2.1:1234",
		connected, stamp, stamp, "18446744073709551615", "456").WillReturnResult(result)
	mock.ExpectQuery("SELECT common_name FROM clients").WithArgs("fr", "tcpFR").
		WillReturnRows(sqlmock.NewRows([]string{"common_name"}).AddRow("fixe").AddRow("laptop"))
	mock.ExpectExec("UPDATE clients SET connected=0").WithArgs(stamp, "fr", "tcpFR", "laptop").
		WillReturnResult(result)
	mock.ExpectExec("UPDATE instances SET protocol=").WithArgs("tcp", int64(60), stamp, sqlmock.AnyArg(), "fr", "tcpFR").
		WillReturnResult(result)
	mock.ExpectCommit()
	s := snapshot{Timestamp: stamp, Clients: map[string]client{"fixe": {
		Name: "fixe", IPv4: "10.8.0.2", RealAddress: "192.0.2.1:1234",
		Received: ^uint64(0), Sent: 456, ConnectedSince: connected,
	}}}
	if err := saveSnapshot(context.Background(), db, "fr", "tcpFR", instance, s); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSnapshotFailure(t *testing.T) {
	for _, tc := range []struct {
		name     string
		previous driver.Value
		fail     bool
	}{
		{"older snapshot", stamp + 1, false},
		{"database write failure", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			instance := instanceConfig{Protocol: "udp", StaleTimeout: 60}
			mock.ExpectBegin()
			mock.ExpectExec("INSERT INTO instances").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectQuery("SELECT snapshot_at FROM instances").WillReturnRows(
				sqlmock.NewRows([]string{"snapshot_at"}).AddRow(tc.previous))
			if tc.fail {
				mock.ExpectPrepare("INSERT INTO clients").WillReturnError(errors.New("database failure"))
			}
			mock.ExpectRollback()
			s := snapshot{Timestamp: stamp, Clients: map[string]client{}}
			if err := saveSnapshot(context.Background(), db, "ca", "udpCA", instance, s); err == nil {
				t.Fatal("expected rollback")
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestInvalidStatusLeavesClientsUntouched(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	instance := instanceConfig{Path: "/nonexistent/openvpn-monitor/status", Protocol: "tcp", StaleTimeout: 60}
	mock.ExpectExec("INSERT INTO instances").WithArgs("fr", "tcpFR", "tcp", int64(60), sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 1))
	c := config{Server: "fr"}
	if err := collect(context.Background(), db, c, nil, "tcpFR", instance); err == nil {
		t.Fatal("expected status read failure")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
