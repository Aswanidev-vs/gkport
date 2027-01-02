(() => {
  'use strict';

  /* ---------- Theme ---------- */
  const root = document.documentElement;
  const toggle = document.getElementById('theme-toggle');
  function applyTheme(t) {
    root.setAttribute('data-theme', t);
    if (toggle) {
      toggle.setAttribute('aria-pressed', t === 'light' ? 'true' : 'false');
      toggle.setAttribute('aria-label', t === 'light' ? 'Switch to dark theme' : 'Switch to light theme');
    }
    try { localStorage.setItem('gkport-theme', t); } catch (e) { /* ignore */ }
  }
  let saved = 'dark';
  try { saved = localStorage.getItem('gkport-theme') || 'dark'; } catch (e) { /* ignore */ }
  applyTheme(saved === 'light' ? 'light' : 'dark');
  if (toggle) {
    toggle.addEventListener('click', () => {
      applyTheme(root.getAttribute('data-theme') === 'light' ? 'dark' : 'light');
    });
  }

  /* ---------- Copy buttons ---------- */
  const copyStatus = document.getElementById('copy-status');
  document.querySelectorAll('.copy').forEach((btn) => {
    btn.addEventListener('click', async () => {
      const val = btn.getAttribute('data-copy') || '';
      let ok = false;
      try { await navigator.clipboard.writeText(val); ok = true; } catch (e) { ok = false; }
      if (!ok) {
        try {
          const ta = document.createElement('textarea');
          ta.value = val; ta.setAttribute('readonly', ''); ta.style.position = 'absolute'; ta.style.left = '-9999px';
          document.body.appendChild(ta); ta.select(); ok = document.execCommand('copy'); document.body.removeChild(ta);
        } catch (e) { ok = false; }
      }
      btn.classList.add('is-copied');
      const prev = btn.textContent;
      btn.textContent = ok ? 'copied' : 'failed';
      if (copyStatus) copyStatus.textContent = ok ? 'Copied command to clipboard.' : 'Copy failed — select the command manually.';
      setTimeout(() => {
        btn.classList.remove('is-copied');
        btn.textContent = prev;
        if (copyStatus) copyStatus.textContent = '';
      }, 1400);
    });
  });

  /* ---------- Protection logic: exact mirror of config.go / types.go ---------- */
  // Mirrors protectReason() in config.go and the three maps in types.go.
  // Rule 1b (PID == gkport or its parent shell) depends on live OS PIDs and
  // cannot be evaluated in a browser; it is documented in the Safety Model.
  const protectedPorts = {
    135: 'Windows RPC endpoint mapper', 137: 'NetBIOS name service',
    138: 'NetBIOS datagram service', 139: 'NetBIOS session service',
    445: 'SMB file sharing', 593: 'RPC over HTTP',
    1900: 'SSDP/UPnP discovery', 2869: 'Windows ICS / UPnP host',
    3389: 'Remote Desktop (RDP)', 3702: 'WS-Discovery',
    5040: 'Windows Connected Devices Platform', 5353: 'mDNS responder',
    5355: 'LLMNR responder', 5357: 'WSDAPI (HTTP.sys)',
    5985: 'WinRM over HTTP', 5986: 'WinRM over HTTPS',
    7680: 'Windows Delivery Optimization'
  };
  const systemProcessNames = {
    'system': 'Windows kernel',
    'system idle process': 'Windows idle process',
    'registry': 'Windows registry',
    'memory compression': 'Windows memory manager',
    'smss.exe': 'Windows session manager',
    'csrss.exe': 'Windows client/server runtime',
    'wininit.exe': 'Windows start-up',
    'winlogon.exe': 'Windows logon',
    'services.exe': 'Windows service control manager',
    'lsass.exe': 'Windows local security authority',
    'svchost.exe': 'Windows service host',
    'fontdrvhost.exe': 'Windows font driver host',
    'dwm.exe': 'Windows desktop window manager',
    'spoolsv.exe': 'Windows print spooler',
    'audiodg.exe': 'Windows audio device graph',
    'msmpeng.exe': 'Windows Defender',
    'nissrv.exe': 'Windows Defender network inspection'
  };
  const systemUsers = {
    'system': 'SYSTEM',
    'nt authority\\system': 'SYSTEM',
    's-1-5-18': 'SYSTEM',
    'local service': 'LOCAL SERVICE',
    'nt authority\\local service': 'LOCAL SERVICE',
    's-1-5-19': 'LOCAL SERVICE',
    'network service': 'NETWORK SERVICE',
    'nt authority\\network service': 'NETWORK SERVICE',
    's-1-5-20': 'NETWORK SERVICE',
    'root': 'root'
  };

  function classify(row) {
    const port = Number(row.port);
    const pid = Number(row.pid) || 0;
    const name = String(row.name || '').trim();
    const user = String(row.user || '').trim();
    if (pid <= 0) {
      return { protected: true, rule: 1, reason: 'owner PID is not visible (run as Administrator for details)' };
    }
    if (port < 1024) {
      return { protected: true, rule: 2, reason: `port ${port} is a privileged port reserved for OS services` };
    }
    if (Object.prototype.hasOwnProperty.call(protectedPorts, port)) {
      return { protected: true, rule: 3, reason: protectedPorts[port] };
    }
    if (name === '') {
      return { protected: true, rule: 4, reason: 'the owning process runs as a Windows service and is not readable without Administrator rights' };
    }
    const nameKey = name.toLowerCase();
    if (Object.prototype.hasOwnProperty.call(systemProcessNames, nameKey)) {
      return { protected: true, rule: 5, reason: systemProcessNames[nameKey] };
    }
    const userKey = user.toLowerCase();
    if (Object.prototype.hasOwnProperty.call(systemUsers, userKey)) {
      return { protected: true, rule: 6, reason: `it is owned by the ${systemUsers[userKey]} account` };
    }
    return { protected: false, rule: 0, reason: '' };
  }

  const esc = (s) => String(s).replace(/[&<>"']/g, (c) => (
    { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]
  ));

  /* ---------- Deterministic sample data ---------- */
  const SNAPSHOT_A = [
    { port: 80, pid: 4, name: 'System', user: 'NT AUTHORITY\\SYSTEM', cmdline: '' },
    { port: 135, pid: 2148, name: 'svchost.exe', user: 'NT AUTHORITY\\SYSTEM', cmdline: 'C:\\Windows\\System32\\svchost.exe -k RPCSS' },
    { port: 445, pid: 4, name: 'System', user: 'NT AUTHORITY\\SYSTEM', cmdline: '' },
    { port: 1900, pid: 3692, name: 'svchost.exe', user: 'NT AUTHORITY\\LOCAL SERVICE', cmdline: 'C:\\Windows\\System32\\svchost.exe -k LocalServiceNetworkRestricted' },
    { port: 3000, pid: 14512, name: 'node.exe', user: 'DESKTOP\\dev', cmdline: 'node C:\\dev\\my-app\\node_modules\\.bin\\vite' },
    { port: 3001, pid: 14880, name: 'node.exe', user: 'DESKTOP\\dev', cmdline: 'node C:\\dev\\my-app\\node_modules\\esbuild\\bin\\esbuild' },
    { port: 3389, pid: 1180, name: 'svchost.exe', user: 'NT AUTHORITY\\NETWORK SERVICE', cmdline: 'C:\\Windows\\System32\\svchost.exe -k NetworkService' },
    { port: 5173, pid: 9200, name: 'node.exe', user: 'DESKTOP\\dev', cmdline: 'node C:\\dev\\ui\\node_modules\\.bin\\vite --port 5173' },
    { port: 8080, pid: 6504, name: 'python.exe', user: 'DESKTOP\\dev', cmdline: 'python -m http.server 8080' },
    { port: 8787, pid: 7024, name: 'code.exe', user: 'DESKTOP\\dev', cmdline: 'code --remote ssh-remote+dev' },
    { port: 49670, pid: 0, name: '', user: '', cmdline: '' },
    { port: 50312, pid: 9844, name: 'python.exe', user: 'DESKTOP\\dev', cmdline: 'python C:\\dev\\worker\\server.py' }
  ];
  // Snapshot B: deterministic changes for the simulated rescan button.
  const SNAPSHOT_B = SNAPSHOT_A
    .filter((r) => r.port !== 3001)
    .map((r) => (r.port === 5173 ? { ...r, pid: 9344, cmdline: 'node C:\\dev\\ui\\node_modules\\.bin\\vite --port 5173 --strictPort' } : r))
    .concat([{ port: 4200, pid: 11028, name: 'ng.exe', user: 'DESKTOP\\dev', cmdline: 'ng serve --port 4200' }])
    .sort((a, b) => a.port - b.port);

  const HERO_PORTS = [3000, 5173, 8080, 135, 445, 1900];

  function renderDetail(el, row) {
    if (!el) return;
    if (!row) {
      el.className = 'detail';
      el.innerHTML = '<p class="detail__rule">Select a row to inspect its safety verdict.</p>';
      return;
    }
    const v = classify(row);
    const ruleText = v.protected
      ? `rule ${v.rule} matched — first refusal wins`
      : 'passes rules 1–6 — no refusal matched';
    const why = v.protected
      ? `<code>${esc(v.reason)}</code>`
      : '<code>""</code> — nothing matched. The port is yours to kill.';
    el.className = `detail ${v.protected ? 'detail--protected' : 'detail--safe'}`;
    el.innerHTML = `
      <div class="detail__top">
        <span class="detail__id">PORT ${esc(row.port)} · ${esc(row.name || '(unknown)')}</span>
        <span class="detail__verdict">${v.protected ? 'DENIED' : 'KILLABLE'}</span>
      </div>
      <dl class="detail__grid">
        <div><dt>PID</dt><dd>${esc(row.pid > 0 ? row.pid : '(hidden)')}</dd></div>
        <div><dt>PROCESS</dt><dd>${esc(row.name || '(unknown)')}</dd></div>
        <div><dt>USER</dt><dd>${esc(row.user || '(unreadable)')}</dd></div>
        <div><dt>COMMAND LINE</dt><dd title="${esc(row.cmdline)}">${esc(row.cmdline || '(unavailable)')}</dd></div>
      </dl>
      <p class="detail__rule">${esc(ruleText)}</p>
      <p class="detail__reason">${why}</p>`;
  }

  /* ---------- Mobile nav ---------- */
  const navToggle = document.getElementById('nav-toggle');
  const mobileNav = document.getElementById('mobile-nav');
  if (navToggle && mobileNav) {
    navToggle.addEventListener('click', () => {
      const open = navToggle.getAttribute('aria-expanded') === 'true';
      navToggle.setAttribute('aria-expanded', open ? 'false' : 'true');
      mobileNav.hidden = open;
    });
    mobileNav.querySelectorAll('a').forEach((link) => {
      link.addEventListener('click', () => {
        navToggle.setAttribute('aria-expanded', 'false');
        mobileNav.hidden = true;
      });
    });
  }

  /* ---------- Crisp inline shield mark (replaces raw emoji in interactive UI) ---------- */
  const SHIELD_SVG = '<svg class="r-shield" viewBox="0 0 24 24" width="13" height="13" aria-hidden="true" focusable="false"><path d="M12 3l7 4v5c0 4.8-3.3 8.1-7 9.5-3.7-1.4-7-4.7-7-9.5V7l7-4z"/></svg>';

  /* ---------- Hero inspection display ---------- */
  const heroRowsEl = document.getElementById('hero-rows');
  const heroDetailEl = document.getElementById('hero-detail');
  const heroCountsEl = document.getElementById('hero-counts');
  const heroData = HERO_PORTS.map((p) => SNAPSHOT_A.find((r) => r.port === p));

  function renderHero(selectedPort) {
    if (heroRowsEl) {
      heroRowsEl.innerHTML = '';
      heroData.forEach((row) => {
        const v = classify(row);
        const li = document.createElement('li');
        const btn = document.createElement('button');
        btn.type = 'button';
        btn.className = `inspect-row${v.protected ? ' is-protected' : ''}`;
        btn.dataset.port = String(row.port);
        btn.setAttribute('aria-current', row.port === selectedPort ? 'true' : 'false');
        btn.setAttribute('aria-label', `Port ${row.port}, ${row.name || 'unknown owner'}, ${v.protected ? 'protected, ' + v.reason : 'killable'}`);
        btn.innerHTML = `
          <span class="r-mark" aria-hidden="true">${row.port === selectedPort ? '&gt;' : (v.protected ? SHIELD_SVG : '')}</span>
          <span class="r-port">${esc(row.port)}</span>
          <span class="r-pid">${esc(row.pid > 0 ? row.pid : '?')}</span>
          <span class="r-name" title="${esc(row.name)}">${esc(row.name || '(unknown)')}</span>
          <span class="r-user" title="${esc(row.user)}">${esc(row.user || '?')}</span>
          <span class="r-state">${v.protected ? 'DENIED' : 'KILLABLE'}</span>`;
        btn.addEventListener('click', () => renderHero(row.port));
        li.appendChild(btn);
        heroRowsEl.appendChild(li);
      });
    }
    const killable = heroData.filter((r) => !classify(r).protected).length;
    if (heroCountsEl) {
      heroCountsEl.textContent = `${killable} killable · ${heroData.length - killable} protected — select a row for the verdict`;
    }
    renderDetail(heroDetailEl, heroData.find((r) => r.port === selectedPort) || heroData[0]);
  }
  renderHero(3000);

  /* ---------- Simulated proof table ---------- */
  const pRows = document.getElementById('p-rows');
  const pDetail = document.getElementById('p-detail');
  const pCounts = document.getElementById('p-counts');
  const pEmpty = document.getElementById('p-empty');
  const pStatus = document.getElementById('p-scan-status');
  const pSnapshot = document.getElementById('p-snapshot');
  const pFilter = document.getElementById('p-filter');
  const pSort = document.getElementById('p-sort');
  const pRescan = document.getElementById('p-rescan');
  const pClear = document.getElementById('p-clear');
  const segBtns = document.querySelectorAll('.seg__btn');
  const sortHeaders = {
    port: document.getElementById('h-port'),
    pid: document.getElementById('h-pid'),
    name: document.getElementById('h-name')
  };

  let snapshot = 'A';
  let data = SNAPSHOT_A;
  let verdictFilter = 'all';
  let selectedPort = 3000;

  function currentRows() {
    const q = (pFilter ? pFilter.value : '').trim().toLowerCase();
    const key = pSort ? pSort.value : 'port';
    const rows = data.filter((r) => {
      const v = classify(r);
      if (verdictFilter === 'killable' && v.protected) return false;
      if (verdictFilter === 'protected' && !v.protected) return false;
      if (!q) return true;
      return [String(r.port), String(r.pid || ''), r.name, r.user, r.cmdline]
        .some((field) => field.toLowerCase().includes(q));
    });
    rows.sort((a, b) => {
      if (key === 'pid') return a.pid - b.pid || a.port - b.port;
      if (key === 'name') return (a.name || '').toLowerCase().localeCompare((b.name || '').toLowerCase()) || a.port - b.port;
      return a.port - b.port;
    });
    return rows;
  }

  function renderProof() {
    const rows = currentRows();
    if (pRows) {
      pRows.innerHTML = '';
      rows.forEach((row) => {
        const v = classify(row);
        const isSel = row.port === selectedPort;
        const tr = document.createElement('tr');
        tr.className = `${v.protected ? 'is-protected' : ''}${isSel ? ' is-selected' : ''}`.trim();
        tr.dataset.port = String(row.port);
        tr.innerHTML = `
          <td class="mark" aria-hidden="true">${isSel ? '&gt;' : (v.protected ? SHIELD_SVG : '')}</td>
          <td class="cell-port"><button type="button" class="rowbtn" aria-current="${isSel ? 'true' : 'false'}" aria-label="Inspect port ${esc(row.port)}, ${esc(row.name || 'unknown owner')}, ${v.protected ? 'protected' : 'killable'}">${esc(row.port)}</button></td>
          <td class="cell-pid">${esc(row.pid > 0 ? row.pid : '?')}</td>
          <td class="cell-name" title="${esc(row.name)}">${esc(row.name || '(unknown)')}</td>
          <td class="cell-user" title="${esc(row.user)}">${esc(row.user || '?')}</td>
          <td class="cell-state">${v.protected ? 'DENIED' : 'KILLABLE'}</td>`;
        const select = () => {
          selectedPort = row.port;
          renderProof();
        };
        tr.querySelector('.rowbtn').addEventListener('click', select);
        tr.addEventListener('click', select);
        pRows.appendChild(tr);
      });
    }
    if (pEmpty) pEmpty.hidden = rows.length > 0;
    if (pCounts) {
      const killable = data.filter((r) => !classify(r).protected).length;
      pCounts.textContent = `${rows.length} of ${data.length} rows · ${killable} killable · ${data.length - killable} protected`;
    }
    Object.entries(sortHeaders).forEach(([k, th]) => {
      if (th) th.classList.toggle('is-sorted', (pSort ? pSort.value : 'port') === k);
    });
    const active = data.find((r) => r.port === selectedPort);
    renderDetail(pDetail, active);
  }

  if (pFilter) pFilter.addEventListener('input', renderProof);
  if (pSort) pSort.addEventListener('change', renderProof);
  if (pClear) {
    pClear.addEventListener('click', () => {
      if (pFilter) pFilter.value = '';
      verdictFilter = 'all';
      segBtns.forEach((b) => {
        const on = b.dataset.verdict === 'all';
        b.classList.toggle('is-active', on);
        b.setAttribute('aria-pressed', on ? 'true' : 'false');
      });
      renderProof();
      if (pFilter) pFilter.focus();
    });
  }
  segBtns.forEach((b) => {
    b.addEventListener('click', () => {
      verdictFilter = b.dataset.verdict || 'all';
      segBtns.forEach((other) => {
        const on = other === b;
        other.classList.toggle('is-active', on);
        other.setAttribute('aria-pressed', on ? 'true' : 'false');
      });
      renderProof();
    });
  });
  if (pRescan) {
    pRescan.addEventListener('click', () => {
      snapshot = snapshot === 'A' ? 'B' : 'A';
      data = snapshot === 'A' ? SNAPSHOT_A : SNAPSHOT_B;
      if (pSnapshot) pSnapshot.textContent = `SNAPSHOT ${snapshot} / SAMPLE DATA`;
      if (pStatus) {
        pStatus.textContent = snapshot === 'B'
          ? 'Simulated rescan: port 3001 cleared, port 4200 appeared, port 5173 owner changed to PID 9344.'
          : 'Simulated rescan: restored snapshot A (12 deterministic sample rows).';
      }
      renderProof();
    });
  }
  /* ---------- Kill telemetry dashboard ---------- */
  const reducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
  const dashSection = document.getElementById('dashboard');

  function animateNumber(el, target, suffix, duration) {
    if (!el) return;
    if (reducedMotion) { el.textContent = target + (suffix || ''); return; }
    const start = performance.now();
    const step = (now) => {
      const t = Math.min(1, (now - start) / duration);
      const eased = 1 - Math.pow(1 - t, 3);
      el.textContent = Math.round(target * eased) + (suffix || '');
      if (t < 1) requestAnimationFrame(step);
    };
    requestAnimationFrame(step);
  }

  function runDashboard() {
    document.querySelectorAll('.stat__val').forEach((el) => {
      const target = Number(el.dataset.count || 0);
      const suffix = el.dataset.suffix || '';
      animateNumber(el, target, suffix, 1200);
    });
    document.querySelectorAll('.bars').forEach((list) => {
      const items = Array.from(list.querySelectorAll('li'));
      const max = Math.max(...items.map((li) => Number(li.dataset.bar || 0)), 1);
      items.forEach((li, i) => {
        const val = Number(li.dataset.bar || 0);
        const fill = li.querySelector('.bars__fill');
        const valEl = li.querySelector('.bars__val');
        if (fill) {
          const pct = (val / max) * 100;
          if (reducedMotion) fill.style.width = pct + '%';
          else setTimeout(() => { fill.style.width = pct + '%'; }, 120 + i * 90);
        }
        animateNumber(valEl, val, '', 900 + i * 80);
      });
    });
  }

  const FEED_ENTRIES = [
    { port: 3000, proc: 'node.exe', verdict: 'KILLABLE' },
    { port: 5173, proc: 'node.exe', verdict: 'KILLABLE' },
    { port: 8080, proc: 'python.exe', verdict: 'KILLABLE' },
    { port: 445, proc: 'System', verdict: 'DENIED' },
    { port: 3001, proc: 'node.exe', verdict: 'KILLABLE' },
    { port: 135, proc: 'svchost.exe', verdict: 'DENIED' },
    { port: 8787, proc: 'code.exe', verdict: 'KILLABLE' },
    { port: 1900, proc: 'svchost.exe', verdict: 'DENIED' },
  ];
  const feedEl = document.getElementById('dash-feed');
  let feedIndex = 0;
  function pushFeed() {
    if (!feedEl) return;
    const e = FEED_ENTRIES[feedIndex % FEED_ENTRIES.length];
    feedIndex++;
    const li = document.createElement('li');
    const t = new Date().toLocaleTimeString('en-GB', { hour12: false });
    li.innerHTML = `<span class="feed__port">:${esc(e.port)}</span><span class="feed__proc">${esc(e.proc)}</span><span class="feed__verdict ${e.verdict === 'DENIED' ? 't-warn' : 't-accent'}">${esc(e.verdict)}</span><span class="feed__time">${esc(t)}</span>`;
    feedEl.insertBefore(li, feedEl.firstChild);
    while (feedEl.children.length > 8) feedEl.removeChild(feedEl.lastChild);
  }
  if (feedEl) {
    FEED_ENTRIES.slice(0, 4).reverse().forEach(() => pushFeed());
    if (!reducedMotion) setInterval(pushFeed, 2400);
  }

  if (dashSection) {
    if ('IntersectionObserver' in window) {
      const io = new IntersectionObserver((entries) => {
        entries.forEach((en) => {
          if (en.isIntersecting) { runDashboard(); io.unobserve(en.target); }
        });
      }, { threshold: 0.25 });
      io.observe(dashSection);
    } else {
      runDashboard();
    }
  }

  renderProof();
})();
