<?php
declare(strict_types=1);
require __DIR__ . '/../includes/openvpn.php';
$utc = new DateTimeZone('UTC');
$stamp = 1700000000;
$connected = 1699999900;
$when = gmdate('Y-m-d H:i:s', $stamp);
$since = gmdate('Y-m-d H:i:s', $connected);

function check(bool $condition, string $description): void
{
    if (!$condition) {
        throw new RuntimeException('FAIL: ' . $description);
    }
    echo 'PASS: ' . $description . PHP_EOL;
}
function rejects(string $text, DateTimeZone $timezone, string $description): void
{
    $rejected = false;
    try {
        parseStatus($text, $timezone);
    } catch (RuntimeException $exception) {
        $rejected = true;
    }
    check($rejected, $description);
}
foreach ([',' => 2, "\t" => 3] as $delimiter => $version) {
    $lines = [
        ['TITLE', 'OpenVPN test'],
        ['TIME', $when, (string)$stamp],
        ['HEADER', 'CLIENT_LIST', 'Common Name', 'Real Address', 'Virtual Address',
            'Virtual IPv6 Address', 'Bytes Received', 'Bytes Sent', 'Connected Since',
            'Connected Since (time_t)', 'Username', 'Client ID', 'Peer ID', 'Data Channel Cipher'],
        ['CLIENT_LIST', 'fixe', '[2001:db8::1]:1234', '10.8.0.2', 'fd00::2', '123', '456',
            $since, (string)$connected, 'UNDEF', '0', '0', 'AES-256-GCM'],
        ['HEADER', 'ROUTING_TABLE', 'Virtual Address', 'Common Name', 'Real Address', 'Last Ref', 'Last Ref (time_t)'],
        ['ROUTING_TABLE', '10.8.0.2', 'fixe', '[2001:db8::1]:1234', $when, (string)$stamp],
        ['GLOBAL_STATS', 'Max bcast/mcast queue length', '0'],
        ['END'],
    ];
    $build = fn(array $records): string => implode("\n", array_map(fn($row) => implode($delimiter, $row), $records)) . "\n";
    $snapshot = parseStatus($build($lines), $utc);
    check($snapshot['timestamp'] === $stamp && count($snapshot['clients']) === 1, "v$version snapshot");
    $client = $snapshot['clients'][0];
    check($client['virtual_ipv4'] === '10.8.0.2' && $client['virtual_ipv6'] === 'fd00::2'
        && $client['connected_since'] === $connected, "v$version IPs and connection epoch");
    $empty = $lines;
    unset($empty[3], $empty[5]);
    check(parseStatus($build($empty), $utc)['clients'] === [], "v$version empty snapshot");
    $broken = $lines;
    array_pop($broken);
    rejects($build($broken), $utc, "v$version incomplete snapshot");
    $duplicate = $lines;
    array_splice($duplicate, 4, 0, [$lines[3]]);
    rejects($build($duplicate), $utc, "v$version duplicate CN");
    $broken = $lines;
    $broken[3][3] = 'not-an-ip';
    rejects($build($broken), $utc, "v$version invalid address");
}
$legacy = "OpenVPN CLIENT LIST\nUpdated,$when\n"
    . "Common Name,Real Address,Bytes Received,Bytes Sent,Connected Since\n"
    . "fixe,192.0.2.1:1234,123,456,$since\n"
    . "ROUTING TABLE\nVirtual Address,Common Name,Real Address,Last Ref\n"
    . "10.8.0.2,fixe,192.0.2.1:1234,$when\n"
    . "fd00::2,fixe,192.0.2.1:1234,$when\n"
    . "10.9.0.0/24,fixe,192.0.2.1:1234,$when\n"
    . "GLOBAL STATS\nMax bcast/mcast queue length,0\nEND\n";
$result = parseStatus($legacy, $utc);
check($result['timestamp'] === $stamp && $result['clients'][0]['virtual_ipv4'] === '10.8.0.2'
    && $result['clients'][0]['virtual_ipv6'] === 'fd00::2', 'v1 routing address join');
check(parseTime('Tue Nov 14 22:13:20 2023', $utc) === $stamp, 'legacy ctime timestamp');
check(parseTime('Thu Jan  4 12:00:00 2024', $utc) === 1704369600, 'legacy single-digit day');
rejects(str_replace("GLOBAL STATS\n", "10.8.0.3,fixe,192.0.2.1:1234,$when\nGLOBAL STATS\n", $legacy),
    $utc, 'v1 ambiguous address');
rejects(str_replace("END\n", '', $legacy), $utc, 'v1 incomplete snapshot');
echo "All parser tests passed.\n";
