<?php
declare(strict_types=1);

require __DIR__ . '/../includes/database.php';

$cases = [
    'default socket' => [
        [],
        'mysql:unix_socket=/run/mysqld/mysqld.sock;dbname=openvpn_monitor;charset=utf8mb4',
    ],
    'remote MariaDB' => [
        ['host' => 'db.example.test', 'port' => 3307, 'name' => 'custom_database'],
        'mysql:host=db.example.test;port=3307;dbname=custom_database;charset=utf8mb4',
    ],
    'default TCP port' => [
        ['host' => 'db.example.test'],
        'mysql:host=db.example.test;port=3306;dbname=openvpn_monitor;charset=utf8mb4',
    ],
    'localhost TCP' => [
        ['host' => 'localhost', 'port' => 3308],
        'mysql:host=127.0.0.1;port=3308;dbname=openvpn_monitor;charset=utf8mb4',
    ],
    'IPv6 TCP' => [
        ['host' => '2001:db8::1', 'port' => 3308],
        'mysql:host=[2001:db8::1];port=3308;dbname=openvpn_monitor;charset=utf8mb4',
    ],
    'custom socket' => [
        ['socket' => '/tmp/custom.sock', 'name' => 'custom_database'],
        'mysql:unix_socket=/tmp/custom.sock;dbname=custom_database;charset=utf8mb4',
    ],
    'legacy DSN' => [
        ['dsn' => 'mysql:host=localhost;dbname=legacy;charset=utf8mb4'],
        'mysql:host=localhost;dbname=legacy;charset=utf8mb4',
    ],
];

foreach ($cases as $description => [$config, $expected]) {
    if (databaseDsn($config) !== $expected) {
        throw new RuntimeException("Failed: $description");
    }
    echo "PASS: $description\n";
}

$invalid = [
    ['dsn' => 'mysql:host=localhost', 'host' => 'db.example.test'],
    ['host' => 'db.example.test', 'socket' => '/tmp/mysql.sock'],
    ['host' => 'db.example.test', 'port' => 0],
    ['host' => 'db.example.test', 'port' => 65536],
    ['host' => 'db.example.test', 'port' => 'invalid'],
    ['host' => 'db;host'],
    ['name' => 'test;dbname=other'],
    ['socket' => 'relative.sock'],
    ['socket' => '/tmp/mysql.sock', 'tls_ca' => '/tmp/ca.pem'],
];
foreach ($invalid as $config) {
    try {
        databaseDsn($config);
    } catch (InvalidArgumentException $exception) {
        continue;
    }
    throw new RuntimeException('Accepted invalid database configuration');
}

echo "PASS: rejected invalid/ambiguous configurations\n";
