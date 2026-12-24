<?php
declare(strict_types=1);

function databaseDsn(array $config): string
{
    // Existing web.php configurations can continue using a PDO DSN.
    if (isset($config['dsn'])) {
        foreach (['host', 'port', 'socket', 'name'] as $key) {
            if (array_key_exists($key, $config)) {
                throw new InvalidArgumentException('Database DSN cannot be combined with explicit connection settings');
            }
        }
        if (!is_string($config['dsn']) || !str_starts_with($config['dsn'], 'mysql:')) {
            throw new InvalidArgumentException('Invalid database DSN');
        }
        return $config['dsn'];
    }

    $name = $config['name'] ?? 'openvpn_monitor';
    if (!is_string($name) || $name === '' || strpbrk($name, ";\0") !== false) {
        throw new InvalidArgumentException('Invalid database name');
    }

    $tcp = array_key_exists('host', $config) || array_key_exists('port', $config);
    if (isset($config['socket']) && $tcp) {
        throw new InvalidArgumentException('Database socket cannot be combined with host or port');
    }
    if (!$tcp) {
        $socket = $config['socket'] ?? '/run/mysqld/mysqld.sock';
        if (!is_string($socket) || !str_starts_with($socket, '/') || strpbrk($socket, ";\0") !== false) {
            throw new InvalidArgumentException('Invalid database socket');
        }
        if (isset($config['tls_ca'])) {
            throw new InvalidArgumentException('Unix socket connections cannot use TLS');
        }
        return "mysql:unix_socket=$socket;dbname=$name;charset=utf8mb4";
    }

    $host = $config['host'] ?? '127.0.0.1';
    $port = filter_var($config['port'] ?? 3306, FILTER_VALIDATE_INT, [
        'options' => ['min_range' => 1, 'max_range' => 65535],
    ]);
    if (!is_string($host) || $host === '' || $port === false) {
        throw new InvalidArgumentException('Invalid database host or port');
    }
    if (filter_var($host, FILTER_VALIDATE_IP, FILTER_FLAG_IPV6)) {
        $host = "[$host]";
    } elseif (strpbrk($host, ":[]; /\\\t\r\n\0") !== false) {
        throw new InvalidArgumentException('Invalid database host');
    }
    // PDO treats localhost as a socket and would silently ignore the TCP port.
    if (strtolower($host) === 'localhost') {
        $host = '127.0.0.1';
    }
    return "mysql:host=$host;port=$port;dbname=$name;charset=utf8mb4";
}

function openDatabase(array $config): PDO
{
    $dsn = databaseDsn($config);
    $options = [
        PDO::ATTR_ERRMODE => PDO::ERRMODE_EXCEPTION,
        PDO::ATTR_DEFAULT_FETCH_MODE => PDO::FETCH_ASSOC,
        PDO::ATTR_EMULATE_PREPARES => false,
    ];
    if (isset($config['tls_ca'])) {
        if (!is_string($config['tls_ca']) || !is_readable($config['tls_ca'])) {
            throw new InvalidArgumentException('Invalid database TLS CA file');
        }
        $options[PDO::MYSQL_ATTR_SSL_CA] = $config['tls_ca'];
        $options[PDO::MYSQL_ATTR_SSL_VERIFY_SERVER_CERT] = true;
    }
    return new PDO($dsn, $config['user'], $config['password'], $options);
}
