<?php
return [
    'server' => 'fr',
    'timezone' => 'Europe/Paris', // OpenVPN's local timezone for status version 1.
    'database' => [
        'dsn' => 'mysql:host=localhost;dbname=openvpn_monitor;charset=utf8mb4',
        'user' => 'openvpn_collector',
        'password' => 'CHANGE_ME',
    ],
    'instances' => [
        'tcpFR' => [
            'path' => '/var/log/openvpn/tcp-status.log',
            'protocol' => 'tcp',
            'stale_timeout' => 60,
        ],
        'udpFR' => [
            'path' => '/var/log/openvpn/udp-status.log',
            'protocol' => 'udp',
            'stale_timeout' => 60,
        ],
    ],
];
