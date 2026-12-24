<?php
declare(strict_types=1);

/**
 * Parse a complete OpenVPN multi-client server status snapshot.
 * Version 1 is CSV with separate routing data; 2 is tagged CSV and 3 is TSV.
 * Reject ambiguous or incomplete snapshots before making database changes.
 */
function parseStatus(string $content, DateTimeZone $timezone): array
{
    $lines = preg_split('/\r?\n/', rtrim($content, "\r\n"));
    if (!$lines || end($lines) !== 'END') {
        throw new RuntimeException('Incomplete status snapshot (missing END)');
    }
    if ($lines[0] === 'OpenVPN CLIENT LIST') {
        return parseLegacyStatus($lines, $timezone);
    }
    if (str_starts_with($lines[0], "TITLE\t")) {
        return parseTaggedStatus($lines, "\t", $timezone);
    }
    if (str_starts_with($lines[0], 'TITLE,')) {
        return parseTaggedStatus($lines, ',', $timezone);
    }
    throw new RuntimeException('Unsupported OpenVPN status format');
}

function parseTime(string $value, DateTimeZone $timezone): int
{
    // OpenVPN's ctime representation and the ISO-like form used by newer releases.
    $value = preg_replace('/\s+/', ' ', trim($value));
    foreach (['!D M j H:i:s Y', '!Y-m-d H:i:s'] as $format) {
        $date = DateTimeImmutable::createFromFormat($format, $value, $timezone);
        $errors = DateTimeImmutable::getLastErrors();
        if ($date && (!$errors || (!$errors['warning_count'] && !$errors['error_count']))
            && $date->getTimestamp() > 0) {
            return $date->getTimestamp();
        }
    }
    throw new RuntimeException('Invalid OpenVPN timestamp');
}

function epoch(string $value): int
{
    if (!ctype_digit($value) || strlen($value) > 11 || (int)$value <= 0) {
        throw new RuntimeException('Invalid OpenVPN epoch');
    }
    return (int)$value;
}

function fields(string $line, string $separator): array
{
    // OpenVPN prints fields separated by the configured delimiter, without CSV quoting.
    return explode($separator, $line);
}

function rowFields(array $header, array $values): array
{
    if (count($header) !== count($values) || count(array_unique($header)) !== count($header)) {
        throw new RuntimeException('Invalid OpenVPN status row');
    }
    return array_combine($header, $values);
}

function ipAddress(?string $value, int $flag): ?string
{
    if ($value === null || $value === '' || $value === 'UNDEF') {
        return null;
    }
    if (!filter_var($value, FILTER_VALIDATE_IP, $flag)) {
        throw new RuntimeException('Invalid virtual IP address');
    }
    return $value;
}

function clientFromRow(array $row, DateTimeZone $timezone): array
{
    foreach (['Common Name', 'Real Address', 'Bytes Received', 'Bytes Sent', 'Connected Since'] as $field) {
        if (!array_key_exists($field, $row)) {
            throw new RuntimeException('Missing client field: ' . $field);
        }
    }
    if ($row['Common Name'] === '' || strlen($row['Common Name']) > 255
        || strlen($row['Real Address']) > 255) {
        throw new RuntimeException('Invalid client identity');
    }
    foreach (['Bytes Received', 'Bytes Sent'] as $field) {
        if (!ctype_digit($row[$field]) || strlen($row[$field]) > 20
            || (strlen($row[$field]) === 20 && strcmp($row[$field], '18446744073709551615') > 0)) {
            throw new RuntimeException('Invalid byte counter');
        }
    }
    return [
        'common_name' => $row['Common Name'],
        'real_address' => $row['Real Address'],
        'virtual_ipv4' => ipAddress($row['Virtual Address'] ?? null, FILTER_FLAG_IPV4),
        'virtual_ipv6' => ipAddress($row['Virtual IPv6 Address'] ?? null, FILTER_FLAG_IPV6),
        'bytes_received' => $row['Bytes Received'],
        'bytes_sent' => $row['Bytes Sent'],
        'connected_since' => isset($row['Connected Since (time_t)'])
            ? epoch($row['Connected Since (time_t)']) : parseTime($row['Connected Since'], $timezone),
    ];
}

function addClient(array &$clients, array $client): void
{
    $name = $client['common_name'];
    if (isset($clients[$name])) {
        throw new RuntimeException('Duplicate Common Name in instance; duplicate-cn is unsupported');
    }
    $clients[$name] = $client;
}

function parseTaggedStatus(array $lines, string $separator, DateTimeZone $timezone): array
{
    $clients = [];
    $headers = [];
    $timestamp = null;
    $global = false;
    foreach (array_slice($lines, 1, -1) as $line) {
        $values = fields($line, $separator);
        $type = array_shift($values);
        switch ($type) {
            case 'TIME':
                if ($timestamp !== null || count($values) < 2) {
                    throw new RuntimeException('Invalid TIME row');
                }
                $timestamp = epoch($values[1]);
                break;
            case 'HEADER':
                $section = array_shift($values);
                if (isset($headers[$section])) {
                    throw new RuntimeException('Duplicate status header');
                }
                $headers[$section] = $values;
                break;
            case 'CLIENT_LIST':
                if (!isset($headers[$type])) {
                    throw new RuntimeException('Missing client header');
                }
                addClient($clients, clientFromRow(rowFields($headers[$type], $values), $timezone));
                break;
            case 'ROUTING_TABLE':
                if (!isset($headers[$type])) {
                    throw new RuntimeException('Missing routing header');
                }
                rowFields($headers[$type], $values);
                break;
            case 'GLOBAL_STATS':
                $global = true;
                break;
            default:
                throw new RuntimeException('Unexpected status record: ' . $type);
        }
    }
    if ($timestamp === null || !isset($headers['CLIENT_LIST'], $headers['ROUTING_TABLE']) || !$global
        || array_diff(['Common Name', 'Real Address', 'Virtual Address', 'Bytes Received',
            'Bytes Sent', 'Connected Since'], $headers['CLIENT_LIST'])) {
        throw new RuntimeException('Missing required status sections');
    }
    return ['timestamp' => $timestamp, 'clients' => array_values($clients)];
}

function parseLegacyStatus(array $lines, DateTimeZone $timezone): array
{
    $clients = [];
    $timestamp = null;
    $header = [];
    $section = 'clients';
    foreach (array_slice($lines, 1, -1) as $line) {
        if ($line === 'ROUTING TABLE' && $section === 'clients' && $header) {
            $section = 'routes';
            $header = [];
            continue;
        }
        if ($line === 'GLOBAL STATS' && $section === 'routes' && $header) {
            $section = 'global';
            continue;
        }
        $values = fields($line, ',');
        if ($section === 'clients' && $values[0] === 'Updated' && count($values) === 2 && $timestamp === null) {
            $timestamp = parseTime($values[1], $timezone);
        } elseif ($section === 'clients' && !$header && $values[0] === 'Common Name') {
            if (array_diff(['Common Name', 'Real Address', 'Bytes Received', 'Bytes Sent', 'Connected Since'], $values)) {
                throw new RuntimeException('Invalid legacy client header');
            }
            $header = $values;
        } elseif ($section === 'routes' && !$header && $values[0] === 'Virtual Address') {
            if (array_diff(['Virtual Address', 'Common Name', 'Real Address'], $values)) {
                throw new RuntimeException('Invalid legacy route header');
            }
            $header = $values;
        } elseif ($section === 'clients' && $header) {
            addClient($clients, clientFromRow(rowFields($header, $values), $timezone));
        } elseif ($section === 'routes' && $header) {
            $row = rowFields($header, $values);
            $name = $row['Common Name'];
            $ip = $row['Virtual Address'];
            if (!isset($clients[$name]) || $clients[$name]['real_address'] !== $row['Real Address']) {
                continue;
            }
            // Ignore iroute subnets. Legacy status cannot distinguish iroute host
            // routes from assigned addresses; reject multiple distinct candidates.
            foreach (['virtual_ipv4' => FILTER_FLAG_IPV4, 'virtual_ipv6' => FILTER_FLAG_IPV6] as $key => $flag) {
                if (filter_var($ip, FILTER_VALIDATE_IP, $flag)) {
                    $previous = $clients[$name][$key];
                    if ($previous !== null && $previous !== $ip) {
                        throw new RuntimeException('Ambiguous legacy virtual address; use status-version 3');
                    }
                    $clients[$name][$key] = $ip;
                }
            }
        } elseif ($section !== 'global') {
            throw new RuntimeException('Unexpected legacy status record');
        }
    }
    if ($timestamp === null || $section !== 'global') {
        throw new RuntimeException('Incomplete legacy status sections');
    }
    return ['timestamp' => $timestamp, 'clients' => array_values($clients)];
}
