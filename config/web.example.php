<?php
return [
    'database' => [
        'dsn' => 'mysql:host=localhost;dbname=openvpn_monitor;charset=utf8mb4',
        'user' => 'openvpn_reader',
        'password' => 'CHANGE_ME',
    ],
    'refresh_interval' => 10,
    'show_real_address' => false,
    // Expected instances are displayed even before their first replicated update.
    'instances' => [
        'fr' => ['tcpFR', 'udpFR'],
        'ca' => ['tcpCA', 'udpCA'],
    ],
];
