# OpenVPN Monitor

A small Go/PHP/MariaDB dashboard for monitoring multiple OpenVPN server instances.
Designed for autonomous servers in France and Canada, each with TCP and UDP
instances and its own MariaDB database.

## Architecture

Each physical server runs a persistent root Go collector (reads only the local status
files) and a PHP web interface (read-only database user). The collector updates
the database whether or not a browser is open. Replicate the database separately
to give both interfaces a global view; they do not communicate directly.

The dashboard groups connections by certificate Common Name or VPN instance,
shows IPv4/IPv6 addresses, current and last known status, last seen, connection
start time and traffic counters. Addresses can be copied by clicking them.
Unknown means the status is stale, unavailable, or not yet replicated.

## Requirements

- PHP 8.1+ with PDO MySQL for Apache/PHP-FPM.
- Go 1.22+ to build the collector (use a currently supported Go release); only the compiled binary is required at runtime.
- MariaDB 10.6+ (InnoDB).
- OpenVPN running in multi-client server mode with a status file.
- Linux with systemd for continuous collection (or use the CLI in single-run mode).
- Synchronized system clocks on all hosts (NTP).

No Composer, Node.js, PHP CLI, Go runtime, framework or web CDN is needed by the collector at runtime. The web interface still uses PHP.

## Installation

On Debian/Ubuntu, install the PHP packages you need (assuming MariaDB and Apache
are already installed):

```sh
apt install php-mysql
# If using Apache mod_php:
apt install libapache2-mod-php
```

Deploy a copy of this repository to `/opt/openvpn-monitor`. Keep application
files owned by root, not writable by the Apache user or other unprivileged users,
because the collector runs as root. Point Apache exclusively at the
`public/` directory.

### Database

On each independent database, import the schema once as a database administrator
(or provision it through your replication/deployment role):

```sh
mariadb < /opt/openvpn-monitor/database/schema.sql
```

Create separate accounts with unique strong passwords. Example for the
default local TCP connection (127.0.0.1):

```sql
CREATE USER 'openvpn_collector'@'127.0.0.1' IDENTIFIED BY 'REPLACE_COLLECTOR_PASSWORD';
GRANT SELECT, INSERT, UPDATE ON openvpn_monitor.* TO 'openvpn_collector'@'127.0.0.1';

CREATE USER 'openvpn_reader'@'127.0.0.1' IDENTIFIED BY 'REPLACE_READER_PASSWORD';
GRANT SELECT ON openvpn_monitor.* TO 'openvpn_reader'@'127.0.0.1';
```

For a Unix socket connection, use `@'localhost'` instead; for a remote
database, grant access to the actual connecting host rather than a wildcard.
Coordinate database/schema and account provisioning with your replication role
to avoid executing duplicate DDL through bidirectional replication.

### Configuration

```sh
install -d -m 0750 -o root -g www-data /etc/openvpn-monitor
install -m 0600 -o root -g root /opt/openvpn-monitor/config/collector.example.yml /etc/openvpn-monitor/collector.yml
install -m 0640 -o root -g www-data /opt/openvpn-monitor/config/web.example.php /etc/openvpn-monitor/web.php
```

Edit both files to set the database connection and credentials. The collector
example is for France. For Canada set `server` to `ca`, timezone to the host's actual OpenVPN timezone,
and use `tcpCA` and `udpCA` with their actual status paths.
The web example expects all four instances, so unknown instances are visible
before replication is available. The dashboard also discovers any stored
instances automatically.

#### MariaDB connection settings

Both configuration files accept the same explicit connection fields:

| Setting | Meaning |
| --- | --- |
| `host` | MariaDB hostname or IP address (bare IPv6 supported) |
| `port` | TCP port, default 3306 |
| `socket` | Absolute Unix socket path, instead of host and port |
| `name` | Database name, default `openvpn_monitor` |
| `user` | Database username |
| `password` | Database password |

The examples use TCP to `127.0.0.1:3306`. To use a local Unix socket,
replace both `host` and `port` with
`socket: /run/mysqld/mysqld.sock` in YAML, or
`'socket' => '/run/mysqld/mysqld.sock'` in the PHP database array.
If no connection fields are specified, the Unix socket is the default.
For a custom database host, set `host` and `port` independently on each
collector and web application; they need not use the same credentials.

For remote databases, restrict the grants to the connecting host and use a
private network or certificate-verified TLS. The Go collector supports
`tls: true` with the system trust store. The PHP web configuration supports
`'tls_ca' => '/path/to/ca.pem'` for verified TCP TLS. Use a hostname or IP
matching the certificate. The explicit PHP host `localhost` is mapped to
`127.0.0.1` so PDO cannot silently ignore the TCP port; use a socket setting
for local Unix connections.

The existing Go `network`/`address` format and PHP `dsn` format continue
to work. Do not mix the combined legacy address or DSN with the new explicit
connection fields.

`database/schema.sql` creates the default database. If using a custom database
name, adjust the initial CREATE DATABASE and USE statements in your deployment
copy of the schema and grant the collector and web accounts access to that
database. No table schema change is needed.

Each physical collector must use a unique, stable server identifier. Instance
names need only be unique within the server. Use the same Common Name across
VPNs if connections should be grouped as the same machine.

OpenVPN status files can remain root-only. Recommended server configuration:

```conf
status /var/log/openvpn/tcp-status.log 10
status-version 3
```

Set a different file for UDP. Status versions 1, 2 and 3 are supported; version
3 is recommended (tab-separated, explicit virtual IPv4 and IPv6 fields, epoch
timestamps). Version 1 obtains addresses from the routing table, so iroute
host addresses may be indistinguishable from assigned addresses; multiple
different candidate IPs of one family cause an error rather than a guess.
Version 1 uses configured timezone for its local timestamps; versions 2 and 3
use epochs. Keep `stale_timeout` comfortably above the status-writing interval
and expected replication lag. Default: 60 seconds. Duplicate Common Names
within a single instance are deliberately rejected; `duplicate-cn` is not
supported.

### Collector

Build the collector on your development/build machine (or the server if Go is
installed). The pinned modules are the MySQL/MariaDB driver and YAML parser.

```sh
cd /opt/openvpn-monitor
CGO_ENABLED=0 go build -trimpath -o openvpn-monitor-collector ./collector
sudo install -m 0755 -o root -g root openvpn-monitor-collector /usr/local/bin/
```

To build for another Linux architecture, set `GOOS=linux GOARCH=amd64` or
`GOOS=linux GOARCH=arm64` in the build command and copy the resulting binary
to the target server.

Run once before enabling the service. If updating from v0.1, stop and disable
the old timer first (only one collector may own an instance). The MariaDB schema
and web configuration do not change. Replace the old PHP collector settings
with `collector.yml`; remove the obsolete PHP config and timer unit after
a successful migration.

```sh
# On upgrades only, before running the Go collector:
# sudo systemctl disable --now openvpn-monitor.timer
# sudo systemctl stop openvpn-monitor.service
# sudo rm -f /etc/systemd/system/openvpn-monitor.timer

sudo /usr/local/bin/openvpn-monitor-collector --once
sudo install -m 0644 /opt/openvpn-monitor/systemd/openvpn-monitor.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now openvpn-monitor.service
systemctl status openvpn-monitor.service
journalctl -u openvpn-monitor.service
```

By default the collector runs continuously, starting an independent worker for
each instance and pooling database connections across workers. Each worker
polls immediately and then waits `poll_interval` seconds after finishing
(default 10). No overlapping polls occur within a worker. A valid snapshot is
committed in one transaction; a bad, missing or stale file never marks every
client disconnected. Errors are logged and workers retry, including after a
database outage. SIGTERM stops the service gracefully. Use `--config PATH` to
select an alternative configuration; `--once` returns nonzero if any instance
fails. Keep the polling interval and expected replication lag below
`stale_timeout`.

### Apache

Example directory settings within your existing (preferably HTTPS) vhost.
The monitoring data is private network information. Restrict both the UI
and JSON endpoint with your existing Apache authentication or IP allowlist.
The following example denies remote access until you configure the allowlist:

```apache
DocumentRoot /opt/openvpn-monitor/public
<Directory /opt/openvpn-monitor/public>
    Options -Indexes
    AllowOverride None
    Require local
</Directory>
```

The application itself does not implement authentication. Do not expose it
publicly without protecting the entire directory. No credentials or OpenVPN
file paths are accessible through the web document root.

## Replication

Set up your MariaDB synchronization separately. The monitor does not require
a direct VPN between the servers. Each collector modifies only records it owns
(by server and instance); all primary keys are deterministic rather than
auto-incrementing. For bidirectional replication, use row-based logging,
prevent replication loops, coordinate initial provisioning and schema changes,
and restrict/encrypt replication traffic. Never grant public database access.
The collector's row ownership is enforced by its configuration and SQL,
not by per-row MariaDB grants; do not configure two active collectors with
the same instance identity. Test failover and replication before production.

Each interface reads its local database only. If the remote stream is delayed
or lost, remote instance snapshots eventually become unknown. A local
database without replication will only reflect local updates.

## Semantics

- **Online**: present in a fresh, complete snapshot.
- **Offline**: absent from a fresh, complete snapshot, but observed previously.
- **Unknown**: last instance snapshot unavailable or too old, including
  collector/replication failure. Last known addresses are retained.
- **Error** on an instance: recent collection failed.
- A machine is online when any known connection is online, unknown when none
  is online but at least one known connection is unknown, otherwise offline.
- Last seen and disconnect observed are snapshot timestamps, not exact
  disconnect events. A connection that starts and ends between snapshots may
  never be observed. History stores the latest connection per CN/instance,
  not an event log.
- Removing an instance from configuration does not delete its records.
  Its data becomes stale; intentional cleanup is an administrative operation.
- Real (public) client addresses are omitted from the JSON API unless enabled
  in the web config. VPN addresses are always displayed.

## Woodpecker CI

The root `.woodpecker.yml` runs Go tests, vet and Linux builds on pushes,
pull requests and tags. Enable the repository in Woodpecker with a Docker-compatible
agent. Tests and builds share one container and dependency cache. Both steps
log the Woodpecker agent ID and labels, and reuse locally cached images when
available. AMD64 and ARM64 binaries are built in `dist/` in the temporary workflow
workspace. The publish step uploads both binaries and SHA256SUMS over SSH/SCP.

The publish step uses `dangherve/ansible` and its existing SSH configuration
for host `ca`. No additional publication secrets are configured for this temporary setup.
For long-term use, prefer a dedicated, restricted SSH account and Woodpecker
secrets for publication credentials rather than credentials embedded in an image. The SSH
account must have write access to `/var/www/file/openvpnMonitor/` and a
host key is accepted on first connection (`StrictHostKeyChecking=accept-new`).
Changed known keys are rejected, but ephemeral containers may not retain known_hosts.
Restore strict verification with a pinned host key when migrating to secrets.
Pushes to master publish to `latest/`, tags to `versions/<tag>/`, and pushes
to chatgpt publish to `dev/` when `DEV_MODE` is `true` in `.woodpecker.yml`.
Set it to `false` to disable development uploads. Pull requests never publish.
No service deployment is performed.

## API and development

`GET /api.php` provides JSON containing server/instance state, client state,
timestamps (Unix seconds), latest IPs and counters. Protect it the same way as
the dashboard. The dashboard automatically refreshes at the configured interval
(default 10 seconds). A failed API refresh retains known data but marks it unknown.

Run the parser regression tests and syntax checks:

```sh
go test -race ./...
go vet ./...
php tests/database.php
find . -name '*.php' -exec php -l {} \;
node --check public/script.js
```

For a deployment smoke test: observe a client online, disconnect it and check
that the last-known address remains; stop one instance's status updates and
confirm unknown/error instead of offline; reconnect and verify it becomes
online. Repeat on both physical servers and verify replication independently.
