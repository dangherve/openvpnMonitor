# OpenVPN Monitor

A small PHP/MariaDB dashboard for monitoring multiple OpenVPN server instances.
Designed for autonomous servers in France and Canada, each with TCP and UDP
instances and its own MariaDB database.

## Architecture

Each physical server runs a root PHP CLI collector (reads only the local status
files) and a PHP web interface (read-only database user). The collector updates
the database whether or not a browser is open. Replicate the database separately
to give both interfaces a global view; they do not communicate directly.

The dashboard groups connections by certificate Common Name or VPN instance,
shows IPv4/IPv6 addresses, current and last known status, last seen, connection
start time and traffic counters. Addresses can be copied by clicking them.
Unknown means the status is stale, unavailable, or not yet replicated.

## Requirements

- PHP 8.1+ with PDO MySQL (CLI and Apache/PHP-FPM).
- MariaDB 10.6+ (InnoDB).
- OpenVPN running in multi-client server mode with a status file.
- Linux with systemd for scheduled collection (or run the CLI with another scheduler).
- Synchronized system clocks on all hosts (NTP).

No Composer, Node.js, framework or web CDN is needed at runtime.

## Installation

On Debian/Ubuntu, install the PHP packages you need (assuming MariaDB and Apache
are already installed):

```sh
apt install php-cli php-mysql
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

Create separate local accounts with unique strong passwords. Example for a
database on the same host as PHP:

```sql
CREATE USER 'openvpn_collector'@'localhost' IDENTIFIED BY 'REPLACE_COLLECTOR_PASSWORD';
GRANT SELECT, INSERT, UPDATE ON openvpn_monitor.* TO 'openvpn_collector'@'localhost';

CREATE USER 'openvpn_reader'@'localhost' IDENTIFIED BY 'REPLACE_READER_PASSWORD';
GRANT SELECT ON openvpn_monitor.* TO 'openvpn_reader'@'localhost';
```

Coordinate database/schema and account provisioning with your replication role
to avoid executing duplicate DDL through bidirectional replication.

### Configuration

```sh
install -d -m 0750 -o root -g www-data /etc/openvpn-monitor
install -m 0600 -o root -g root /opt/openvpn-monitor/config/collector.example.php /etc/openvpn-monitor/collector.php
install -m 0640 -o root -g www-data /opt/openvpn-monitor/config/web.example.php /etc/openvpn-monitor/web.php
```

Edit both files to set credentials. The collector example is for France. For
Canada set `server` to `ca`, timezone to the host's actual OpenVPN timezone,
and use `tcpCA` and `udpCA` with their actual status paths.
The web example expects all four instances, so unknown instances are visible
before replication is available. The dashboard also discovers any stored
instances automatically.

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
supported in this initial version.

### Collector

Run once before enabling the timer:

```sh
sudo php /opt/openvpn-monitor/collector.php
sudo install -m 0644 /opt/openvpn-monitor/systemd/openvpn-monitor.{service,timer} /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now openvpn-monitor.timer
systemctl list-timers openvpn-monitor.timer
journalctl -u openvpn-monitor.service
```

The collector runs about every 10 seconds after the previous run completes.
It works per instance with one transaction for a valid snapshot. A bad,
missing or stale file never marks every client disconnected. Errors are logged
to the journal; the other instances continue to be collected.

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

## API and development

`GET /api.php` provides JSON containing server/instance state, client state,
timestamps (Unix seconds), latest IPs and counters. Protect it the same way as
the dashboard. The dashboard automatically refreshes at the configured interval
(default 10 seconds). A failed API refresh retains known data but marks it unknown.

Run the parser regression tests and syntax checks:

```sh
php tests/parser.php
find . -name '*.php' -exec php -l {} \;
node --check public/script.js
```

For a deployment smoke test: observe a client online, disconnect it and check
that the last-known address remains; stop one instance's status updates and
confirm unknown/error instead of offline; reconnect and verify it becomes
online. Repeat on both physical servers and verify replication independently.
