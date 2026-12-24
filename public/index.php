<!doctype html>
<html lang="en">
<head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width, initial-scale=1">
    <title>OpenVPN Monitor</title>
    <link rel="stylesheet" href="style.css">
    <script src="script.js" defer></script>
</head>
<body>
<main>
    <header class="topbar">
        <div>
            <h1>OpenVPN Monitor</h1>
            <p class="muted">VPN clients across your servers</p>
        </div>
        <div class="refresh">
            <span id="updated" role="status">Connecting…</span>
            <button id="refresh" type="button">Refresh</button>
        </div>
    </header>
    <p id="error" class="error" role="alert" hidden></p>
    <section id="servers" class="server-grid" aria-label="VPN servers"></section>
    <section class="summary" aria-label="Network summary">
        <div><span>Known machines</span><strong id="known">—</strong></div>
        <div><span>Online</span><strong id="online" class="online">—</strong></div>
        <div><span>Offline</span><strong id="offline">—</strong></div>
        <div><span>Unknown</span><strong id="unknown" class="unknown">—</strong></div>
        <div><span>Active connections</span><strong id="connections">—</strong></div>
    </section>
    <section class="panel">
        <div class="toolbar">
            <div class="tabs" role="group" aria-label="Display mode">
                <button id="by-machine" type="button" aria-pressed="true">By machine</button>
                <button id="by-vpn" type="button" aria-pressed="false">By VPN</button>
            </div>
            <div class="filters">
                <label class="sr-only" for="search">Search clients</label>
                <input id="search" type="search" placeholder="Search name or IP">
                <label class="sr-only" for="state">Connection state</label>
                <select id="state">
                    <option value="all">All states</option>
                    <option value="online">Online</option>
                    <option value="offline">Offline</option>
                    <option value="unknown">Unknown</option>
                </select>
            </div>
        </div>
        <div id="results" class="results" aria-live="off">
            <p class="empty">Waiting for connection data…</p>
        </div>
    </section>
    <footer><span class="legend online">● Online</span><span class="legend offline">● Offline</span>
        <span class="legend unknown">● Unknown / stale</span>
        <span class="muted">Offline addresses are last known, not current.</span></footer>
</main>
<dialog id="detail">
    <div class="dialog-head"><h2 id="detail-title">Connection details</h2><button id="close-detail" type="button">Close</button></div>
    <div id="detail-content"></div>
</dialog>
</body>
</html>
