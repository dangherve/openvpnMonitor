<?php
return [
    'database' => [
        'host' => '127.0.0.1',
        'port' => 3306,
        'name' => 'openvpn_monitor',
        'user' => 'openvpn_reader',
        'password' => 'CHANGE_ME',
        // For a local Unix socket, replace host and port with:
        // 'socket' => '/run/mysqld/mysqld.sock',
        // Optional CA file for certificate-verified TCP TLS:
        // 'tls_ca' => '/etc/ssl/certs/ca-certificates.crt',
    ],
    'refresh_interval' => 10,
    'show_real_address' => false,
    // Expected instances are displayed even before their first replicated update.
    'instances' => [
        'fr' => ['tcpFR', 'udpFR'],
        'ca' => ['tcpCA', 'udpCA'],
    ],
];
