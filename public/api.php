<?php
declare(strict_types=1);

require __DIR__ . '/../includes/database.php';
header('Content-Type: application/json; charset=utf-8');
header('Cache-Control: no-store');
header('X-Content-Type-Options: nosniff');

try {
    $config = require '/etc/openvpn-monitor/web.php';
    $db = openDatabase($config['database']);
    // Keep the two SELECTs on the same consistent InnoDB snapshot.
    $db->exec('SET TRANSACTION ISOLATION LEVEL REPEATABLE READ');
    $db->beginTransaction();
    $instances = $db->query('SELECT * FROM instances ORDER BY server, name')->fetchAll();
    $clients = $db->query('SELECT * FROM clients ORDER BY common_name, server, instance')->fetchAll();
    $db->commit();
    $now = time();
    $indexed = [];
    foreach ($instances as &$instance) {
        $instance['state'] = $instance['status'] === 'error' ? 'error' : 'available';
        if ($now - (int)$instance['checked_at'] > (int)$instance['stale_timeout']
            || (int)$instance['checked_at'] > $now + 5
            || ($instance['state'] === 'available' && (
                $instance['snapshot_at'] === null
                || $now - (int)$instance['snapshot_at'] > (int)$instance['stale_timeout']
                || (int)$instance['snapshot_at'] > $now + 5
            ))) {
            $instance['state'] = 'unknown';
        }
        $indexed[$instance['server']][$instance['name']] = $instance['state'];
    }
    unset($instance);
    foreach ($config['instances'] ?? [] as $server => $names) {
        foreach ($names as $name) {
            if (!isset($indexed[$server][$name])) {
                $instances[] = ['server' => (string)$server, 'name' => $name,
                    'state' => 'unknown', 'snapshot_at' => null, 'checked_at' => null];
                $indexed[$server][$name] = 'unknown';
            }
        }
    }
    foreach ($clients as &$client) {
        $available = ($indexed[$client['server']][$client['instance']] ?? '') === 'available';
        $client['state'] = !$available ? 'unknown' : ((int)$client['connected'] ? 'online' : 'offline');
        if (empty($config['show_real_address'])) {
            unset($client['real_address']);
        }
    }
    unset($client);
    echo json_encode([
        'generated_at' => $now,
        'refresh_interval' => max(5, (int)($config['refresh_interval'] ?? 10)),
        'instances' => $instances,
        'clients' => $clients,
    ], JSON_THROW_ON_ERROR | JSON_INVALID_UTF8_SUBSTITUTE);
} catch (Throwable $exception) {
    error_log('OpenVPN Monitor: ' . $exception->getMessage());
    http_response_code(503);
    echo json_encode(['error' => 'Monitoring database unavailable']);
}
