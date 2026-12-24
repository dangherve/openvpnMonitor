'use strict';

const byId = id => document.getElementById(id);
let data = null;
let view = 'machine';
let timer;
let loading = false;
let selectedMachine = null;

function element(tag, text, className) {
    const node = document.createElement(tag);
    if (text !== undefined) node.textContent = text;
    if (className) node.className = className;
    return node;
}
function key(server, instance) {
    return JSON.stringify([server, instance]);
}
function date(timestamp) {
    return timestamp ? new Date(Number(timestamp) * 1000).toLocaleString() : '—';
}
function stateLabel(state) {
    return {online: 'Online', offline: 'Offline', unknown: 'Unknown', available: 'Available', error: 'Error'}[state] || 'Unknown';
}
function status(state) {
    return element('span', '● ' + stateLabel(state), 'status ' + (state === 'available' ? 'online' : state));
}
function machineState(clients) {
    if (clients.some(client => client.state === 'online')) return 'online';
    return clients.some(client => client.state === 'unknown') ? 'unknown' : 'offline';
}
function groups() {
    const machines = new Map();
    for (const client of data.clients) {
        if (!machines.has(client.common_name)) machines.set(client.common_name, []);
        machines.get(client.common_name).push(client);
    }
    return [...machines.entries()].sort((a, b) => a[0].localeCompare(b[0]));
}
function matches(client) {
    const query = byId('search').value.trim().toLowerCase();
    return [client.common_name, client.virtual_ipv4, client.virtual_ipv6, client.server,
        client.instance, client.real_address].some(value => String(value ?? '').toLowerCase().includes(query));
}
function ipButton(ip, state) {
    const button = element('button', ip, 'ip ' + state);
    button.type = 'button';
    button.title = 'Copy ' + ip;
    button.addEventListener('click', async () => {
        try {
            await navigator.clipboard.writeText(ip);
            button.textContent = 'Copied';
            setTimeout(() => { button.textContent = ip; }, 900);
        } catch {
            // Allow copying on plain HTTP where the Clipboard API may be unavailable.
            const range = document.createRange();
            range.selectNodeContents(button);
            const selection = window.getSelection();
            selection.removeAllRanges();
            selection.addRange(range);
            button.title = 'Selected — use Ctrl+C to copy';
        }
    });
    return button;
}
function machineButton(name) {
    const button = element('button', name, 'machine');
    button.type = 'button';
    button.addEventListener('click', () => {
        selectedMachine = name;
        renderDetail();
        byId('detail').showModal();
    });
    return button;
}
function connectionCell(client, instance) {
    const cell = element('td');
    if (!client) {
        cell.append(element('span', '—', 'muted'));
        if (instance.state !== 'available') cell.append(element('small', 'Unknown'));
        return cell;
    }
    cell.append(status(client.state));
    for (const ip of [client.virtual_ipv4, client.virtual_ipv6]) {
        if (ip) cell.append(ipButton(ip, client.state));
    }
    if (client.state !== 'online') cell.append(element('small', 'Last seen: ' + date(client.last_seen)));
    return cell;
}
function makeTable(headers) {
    const table = element('table');
    const head = table.createTHead().insertRow();
    for (const title of headers) {
        const th = element('th', title);
        th.scope = 'col';
        head.append(th);
    }
    const body = table.createTBody();
    return [table, body];
}
function renderServers() {
    const container = byId('servers');
    container.replaceChildren();
    const servers = new Map();
    for (const instance of data.instances) {
        if (!servers.has(instance.server)) servers.set(instance.server, []);
        servers.get(instance.server).push(instance);
    }
    for (const [name, instances] of servers) {
        const card = element('article', undefined, 'server');
        card.append(element('h2', name));
        for (const instance of instances) {
            const row = element('div', undefined, 'instance');
            const left = element('div');
            left.append(element('strong', instance.name));
            left.append(element('small', 'Snapshot: ' + date(instance.snapshot_at)));
            const count = data.clients.filter(c => c.server === name && c.instance === instance.name && c.state === 'online').length;
            row.append(left, instance.state === 'available'
                ? element('span', count + ' connected', 'online') : status(instance.state));
            card.append(row);
        }
        container.append(card);
    }
}
function render() {
    if (!data) return;
    const machines = groups();
    const filter = byId('state').value;
    const counts = {online: 0, offline: 0, unknown: 0};
    for (const [, clients] of machines) counts[machineState(clients)]++;
    byId('known').textContent = machines.length;
    for (const state of Object.keys(counts)) byId(state === 'unknown' ? 'unknown' : state).textContent = counts[state];
    byId('connections').textContent = data.clients.filter(c => c.state === 'online').length;
    renderServers();
    const output = byId('results');
    output.replaceChildren();
    if (view === 'machine') {
        const [table, body] = makeTable(['Machine', ...data.instances.map(i => i.server + ' / ' + i.name), 'Last seen']);
        for (const [name, clients] of machines) {
            const state = machineState(clients);
            if ((filter !== 'all' && state !== filter) || !clients.some(matches)) continue;
            const row = body.insertRow();
            const first = row.insertCell();
            first.append(machineButton(name), element('small', '● ' + stateLabel(state), state));
            const indexed = new Map(clients.map(c => [key(c.server, c.instance), c]));
            for (const instance of data.instances) {
                row.append(connectionCell(indexed.get(key(instance.server, instance.name)), instance));
            }
            row.insertCell().textContent = date(Math.max(...clients.map(c => Number(c.last_seen))));
        }
        output.append(body.rows.length ? table : element('p', 'No matching machines.', 'empty'));
    } else {
        for (const instance of data.instances) {
            const section = element('section', undefined, 'vpn-group');
            section.append(element('h3', instance.server + ' / ' + instance.name), status(instance.state));
            const [table, body] = makeTable(['Machine', 'VPN address', 'Connected since', 'Last seen']);
            for (const client of data.clients.filter(c => c.server === instance.server && c.instance === instance.name
                && matches(c) && (filter === 'all' || filter === c.state))) {
                const row = body.insertRow();
                row.insertCell().append(machineButton(client.common_name));
                row.append(connectionCell(client, instance));
                row.insertCell().textContent = date(client.connected_since);
                row.insertCell().textContent = date(client.last_seen);
            }
            section.append(body.rows.length ? table : element('p', 'No matching clients.', 'empty'));
            output.append(section);
        }
    }
    if (selectedMachine !== null && byId('detail').open) renderDetail();
}
function renderDetail() {
    const now = data.generated_at;
    byId('detail-title').textContent = selectedMachine;
    const content = byId('detail-content');
    content.replaceChildren();
    for (const client of data.clients.filter(c => c.common_name === selectedMachine)) {
        const block = element('section', undefined, 'detail-block');
        block.append(element('h3', client.server + ' / ' + client.instance), status(client.state));
        const list = element('dl');
        const duration = client.state === 'online' ? Math.max(0, now - Number(client.connected_since)) : null;
        const details = {
            'VPN IPv4': client.virtual_ipv4, 'VPN IPv6': client.virtual_ipv6,
            'Connected since': date(client.connected_since), 'First observed': date(client.first_seen),
            'Last seen': date(client.last_seen), 'Disconnect observed': date(client.disconnected_at),
            'Duration': duration === null ? '—' : Math.floor(duration / 3600) + 'h ' + Math.floor(duration % 3600 / 60) + 'm',
            'Received (bytes)': client.bytes_received, 'Sent (bytes)': client.bytes_sent
        };
        if ('real_address' in client) details['Real address'] = client.real_address;
        for (const [label, value] of Object.entries(details)) {
            list.append(element('dt', label), element('dd', value ?? '—'));
        }
        block.append(list);
        content.append(block);
    }
}
async function refresh() {
    if (loading) return;
    clearTimeout(timer);
    loading = true;
    byId('refresh').disabled = true;
    const controller = new AbortController();
    const timeout = setTimeout(() => controller.abort(), 10000);
    try {
        const response = await fetch('api.php', {cache: 'no-store', signal: controller.signal});
        if (!response.ok) throw new Error('API unavailable');
        data = await response.json();
        byId('error').hidden = true;
        byId('updated').textContent = 'Updated ' + date(data.generated_at);
        render();
    } catch {
        byId('error').textContent = 'Cannot refresh monitoring data. Last known data may be outdated.';
        byId('error').hidden = false;
        if (data) {
            data.instances.forEach(i => { i.state = 'unknown'; });
            data.clients.forEach(c => { c.state = 'unknown'; });
            render();
        }
    } finally {
        clearTimeout(timeout);
        loading = false;
        byId('refresh').disabled = false;
        timer = setTimeout(refresh, (data?.refresh_interval ?? 10) * 1000);
    }
}
for (const mode of ['machine', 'vpn']) {
    byId('by-' + mode).addEventListener('click', () => {
        view = mode;
        for (const name of ['machine', 'vpn']) byId('by-' + name).setAttribute('aria-pressed', String(name === mode));
        render();
    });
}
byId('search').addEventListener('input', render);
byId('state').addEventListener('change', render);
byId('refresh').addEventListener('click', refresh);
byId('close-detail').addEventListener('click', () => byId('detail').close());
byId('detail').addEventListener('close', () => { selectedMachine = null; });
refresh();
