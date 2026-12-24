<?php
declare(strict_types=1);

if (PHP_SAPI !== 'cli') {
    http_response_code(404);
    exit;
}
require __DIR__ . '/includes/database.php';
require __DIR__ . '/includes/openvpn.php';

function validateIdentifier(string $value): void
{
    if (!preg_match('/^[a-zA-Z0-9_.-]{1,64}$/D', $value)) {
        throw new RuntimeException('Invalid server or instance identifier');
    }
}

function readSnapshot(string $path, DateTimeZone $timezone, int $timeout): array
{
    $handle = @fopen($path, 'rb');
    if (!$handle) {
        throw new RuntimeException('Cannot read status file');
    }
    try {
        $before = fstat($handle);
        $content = stream_get_contents($handle, 16 * 1024 * 1024 + 1);
        $after = fstat($handle);
        if (!$before || !$after || $content === false || strlen($content) > 16 * 1024 * 1024
            || $before['size'] !== $after['size'] || $before['mtime'] !== $after['mtime']
            || strlen($content) !== $after['size']) {
            throw new RuntimeException('Status file changed during read, or exceeds size limit');
        }
    } finally {
        fclose($handle);
    }
    $snapshot = parseStatus($content, $timezone);
    $now = time();
    if ($snapshot['timestamp'] > $now + 5 || $snapshot['timestamp'] < $now - $timeout) {
        throw new RuntimeException('Status snapshot is stale or clock is incorrect');
    }
    foreach ($snapshot['clients'] as $client) {
        if ($client['connected_since'] > $snapshot['timestamp'] + 5) {
            throw new RuntimeException('Client connection time is newer than snapshot');
        }
    }
    return $snapshot;
}

function recordError(PDO $db, string $server, string $name, array $instance): void
{
    $sql = "INSERT INTO instances
        (server, name, protocol, stale_timeout, status, checked_at, error_message)
        VALUES (?, ?, ?, ?, 'error', ?, 'Status unavailable or invalid')
        ON DUPLICATE KEY UPDATE protocol=VALUES(protocol), stale_timeout=VALUES(stale_timeout),
        status='error', checked_at=VALUES(checked_at), error_message=VALUES(error_message)";
    $db->prepare($sql)->execute([$server, $name, $instance['protocol'], $instance['stale_timeout'], time()]);
}

function saveSnapshot(PDO $db, string $server, string $name, array $instance, array $snapshot): void
{
    $timestamp = $snapshot['timestamp'];
    $db->beginTransaction();
    try {
        // Create the owned instance if necessary, and lock it for this transaction.
        $db->prepare("INSERT INTO instances
            (server, name, protocol, stale_timeout, status, checked_at)
            VALUES (?, ?, ?, ?, 'error', ?) ON DUPLICATE KEY UPDATE name=name")
            ->execute([$server, $name, $instance['protocol'], $instance['stale_timeout'], time()]);
        $lock = $db->prepare('SELECT snapshot_at FROM instances WHERE server=? AND name=? FOR UPDATE');
        $lock->execute([$server, $name]);
        $previous = $lock->fetchColumn();
        if ($previous !== null && $previous !== false && (int)$previous > $timestamp) {
            throw new RuntimeException('Snapshot timestamp moved backwards');
        }

        $upsert = $db->prepare("INSERT INTO clients
            (server, instance, common_name, virtual_ipv4, virtual_ipv6, real_address, connected,
             connected_since, first_seen, last_seen, disconnected_at, bytes_received, bytes_sent)
            VALUES (?, ?, ?, ?, ?, ?, 1, ?, ?, ?, NULL, ?, ?)
            ON DUPLICATE KEY UPDATE virtual_ipv4=VALUES(virtual_ipv4), virtual_ipv6=VALUES(virtual_ipv6),
            real_address=VALUES(real_address), connected=1, connected_since=VALUES(connected_since),
            last_seen=VALUES(last_seen), disconnected_at=NULL, bytes_received=VALUES(bytes_received),
            bytes_sent=VALUES(bytes_sent)");
        $seen = [];
        foreach ($snapshot['clients'] as $client) {
            $seen[$client['common_name']] = true;
            $upsert->execute([
                $server, $name, $client['common_name'], $client['virtual_ipv4'], $client['virtual_ipv6'],
                $client['real_address'], $client['connected_since'], $timestamp, $timestamp,
                $client['bytes_received'], $client['bytes_sent'],
            ]);
        }

        $active = $db->prepare('SELECT common_name FROM clients WHERE server=? AND instance=? AND connected=1');
        $active->execute([$server, $name]);
        $disconnect = $db->prepare('UPDATE clients SET connected=0, disconnected_at=?
            WHERE server=? AND instance=? AND common_name=? AND connected=1');
        foreach ($active->fetchAll(PDO::FETCH_COLUMN) as $commonName) {
            if (!isset($seen[$commonName])) {
                $disconnect->execute([$timestamp, $server, $name, $commonName]);
            }
        }

        $db->prepare("UPDATE instances SET protocol=?, stale_timeout=?, status='ok',
            snapshot_at=?, checked_at=?, error_message=NULL WHERE server=? AND name=?")
            ->execute([$instance['protocol'], $instance['stale_timeout'], $timestamp, time(), $server, $name]);
        $db->commit();
    } catch (Throwable $exception) {
        $db->rollBack();
        throw $exception;
    }
}

try {
    $config = require ($argv[1] ?? '/etc/openvpn-monitor/collector.php');
    validateIdentifier($config['server']);
    $timezone = new DateTimeZone($config['timezone']);
    if (empty($config['instances'])) {
        throw new RuntimeException('No local instances configured');
    }
    foreach ($config['instances'] as $name => $instance) {
        validateIdentifier((string)$name);
        if (!in_array($instance['protocol'], ['tcp', 'udp'], true)
            || !is_int($instance['stale_timeout']) || $instance['stale_timeout'] < 10
            || !str_starts_with($instance['path'], '/')) {
            throw new RuntimeException('Invalid instance configuration: ' . $name);
        }
    }
    $db = openDatabase($config['database']);
    $failed = false;
    foreach ($config['instances'] as $name => $instance) {
        try {
            $snapshot = readSnapshot($instance['path'], $timezone, $instance['stale_timeout']);
            saveSnapshot($db, $config['server'], $name, $instance, $snapshot);
        } catch (Throwable $exception) {
            $failed = true;
            fwrite(STDERR, $name . ': ' . $exception->getMessage() . PHP_EOL);
            try {
                recordError($db, $config['server'], $name, $instance);
            } catch (Throwable $databaseError) {
                fwrite(STDERR, $name . ': cannot record error: ' . $databaseError->getMessage() . PHP_EOL);
            }
        }
    }
    exit($failed ? 1 : 0);
} catch (Throwable $exception) {
    fwrite(STDERR, $exception->getMessage() . PHP_EOL);
    exit(1);
}
