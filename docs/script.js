(() => {
  'use strict';

  const prefersReduced = window.matchMedia('(prefers-reduced-motion: reduce)').matches;

  /* ---------- Theme ---------- */
  const root = document.documentElement;
  const toggle = document.getElementById('theme-toggle');
  function applyTheme(t) {
    if (t === 'light') root.setAttribute('data-theme', 'light');
    else root.removeAttribute('data-theme');
    if (toggle) {
      toggle.setAttribute('aria-pressed', t === 'light' ? 'true' : 'false');
      toggle.setAttribute('aria-label', t === 'light' ? 'Switch to dark theme' : 'Switch to light theme');
      const sun = toggle.querySelector('.icon--sun');
      const moon = toggle.querySelector('.icon--moon');
      if (sun) sun.style.display = t === 'light' ? 'block' : 'none';
      if (moon) moon.style.display = t === 'light' ? 'none' : 'block';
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
      if (copyStatus) copyStatus.textContent = ok ? 'Copied to clipboard.' : 'Copy failed — select the text manually.';
      setTimeout(() => {
        btn.classList.remove('is-copied');
        btn.textContent = prev;
        if (copyStatus) copyStatus.textContent = '';
      }, 1400);
    });
  });

  /* ---------- Classifier ---------- */
  // Mirror of main.go protectReason, in the exact order the code runs them.
  const systemPorts = {
    135:'Windows RPC endpoint mapper',137:'NetBIOS name service',138:'NetBIOS datagram service',139:'NetBIOS session service',
    445:'SMB file sharing',593:'RPC over HTTP',1900:'SSDP/UPnP discovery',2869:'Windows ICS / UPnP host',
    3389:'Remote Desktop (RDP)',3702:'WS-Discovery',5040:'Windows Connected Devices Platform',5353:'mDNS responder',
    5355:'LLMNR responder',5357:'WSDAPI (HTTP.sys)',5985:'WinRM over HTTP',5986:'WinRM over HTTPS',7680:'Windows Delivery Optimization'
  };
  const systemProcs = new Set(['system','system idle process','registry','memory compression','smss.exe','csrss.exe','wininit.exe','winlogon.exe','services.exe','lsass.exe','svchost.exe','fontdrvhost.exe','dwm.exe','spoolsv.exe','audiodg.exe','msmpeng.exe','nissrv.exe']);
  const systemUsers = new Set(['system','nt authority\\system','s-1-5-18','local service','nt authority\\local service','s-1-5-19','network service','nt authority\\network service','s-1-5-20','root']);

  const form = document.getElementById('classifier');
  if (form) {
    const el = (id) => document.getElementById(id);
    const portIn = el('c-port'), pidIn = el('c-pid'), nameIn = el('c-name'), userIn = el('c-user');
    const errEl = el('c-error');
    const v = {
      mark: el('v-mark'), port: el('v-port'), pid: el('v-pid'), proc: el('v-proc'),
      user: el('v-user'), state: el('v-state'), rule: el('v-rule'), why: el('v-why'), raw: el('v-raw'),
      verdict: el('verdict')
    };

    function protectReason(port, pidRaw, name, user) {
      // returns { protected, rule, reason, raw }
      const pidEmpty = String(pidRaw).trim() === '';
      const pid = pidEmpty ? 0 : parseInt(pidRaw, 10);
      if (!port || isNaN(port) || port < 1 || port > 65535) {
        return { protected: true, rule: 'input', reason: 'enter a port between 1 and 65535', raw: 'invalid port' };
      }
      // rule 1: no visible owner PID
      if (pidEmpty || isNaN(pid) || pid <= 0) {
        return { protected: true, rule: 1, reason: 'owner PID is not visible (run as Administrator for details)', raw: 'owner PID is not visible (run as Administrator for details)' };
      }
      // rule 1b: gkport itself / its parent shell — not knowable from a browser.
      // (skipped, reported, not silently omitted)
      // rule 2: privileged
      if (port < 1024) {
        return { protected: true, rule: 2, reason: `port ${port} is a privileged port reserved for OS services`, raw: `port ${port} is a privileged port reserved for OS services` };
      }
      // rule 3: known Windows service port
      if (systemPorts[port]) {
        return { protected: true, rule: 3, reason: systemPorts[port], raw: systemPorts[port] };
      }
      // rule 4: blank process name
      const nameTrim = String(name).trim();
      if (nameTrim === '') {
        return { protected: true, rule: 4, reason: 'the owning process runs as a Windows service and is not readable without Administrator rights', raw: 'the owning process runs as a Windows service and is not readable without Administrator rights' };
      }
      // rule 5: system process name
      const nameKey = nameTrim.toLowerCase();
      if (systemProcs.has(nameKey)) {
        const why = nameKey === 'svchost.exe' ? 'Windows service host' : nameTrim;
        return { protected: true, rule: 5, reason: `system process (${nameTrim})`, raw: why };
      }
      // rule 6: system account
      const userKey = String(user).trim().toLowerCase();
      if (systemUsers.has(userKey)) {
        const acct = systemUsers.get(userKey);
        return { protected: true, rule: 6, reason: `it is owned by the ${acct} account`, raw: `it is owned by the ${acct} account` };
      }
      return { protected: false, rule: 0, reason: 'safe to kill', raw: '""' };
    }

    function render() {
      const port = parseInt(portIn.value, 10);
      const pidRaw = pidIn.value;
      const name = nameIn.value;
      const user = userIn.value;
      const r = protectReason(port, pidRaw, name, user);
      const isProtected = r.protected;
      v.verdict.classList.toggle('verdict--protected', isProtected);
      v.verdict.classList.toggle('verdict--safe', !isProtected);
      v.mark.textContent = isProtected ? '⚠' : '✓';
      v.port.textContent = isNaN(port) ? '—' : String(port);
      v.pid.textContent = String(pidRaw).trim() === '' ? '—' : String(pidRaw).trim();
      v.proc.textContent = String(name).trim() === '' ? '(blank)' : String(name).trim();
      v.user.textContent = String(user).trim() === '' ? '(blank)' : String(user).trim();
      v.state.textContent = isProtected ? 'DENIED' : 'KILLABLE';
      if (r.rule === 'input') {
        v.rule.textContent = 'not a valid port';
        v.why.textContent = r.reason;
      } else if (isProtected) {
        v.rule.textContent = `rule ${r.rule} matched`;
        v.why.textContent = r.reason.charAt(0).toUpperCase() + r.reason.slice(1) + '.';
      } else {
        v.rule.textContent = 'passes rules 1–6';
        v.why.textContent = 'Nothing matched. The port is yours to kill.';
      }
      v.raw.textContent = r.raw;
      if (errEl) errEl.textContent = '';
    }

    form.addEventListener('submit', (e) => {
      e.preventDefault();
      render();
    });
    [portIn, pidIn, nameIn, userIn].forEach((i) => i && i.addEventListener('input', render));
    const resetBtn = el('c-reset');
    if (resetBtn) {
      resetBtn.addEventListener('click', () => {
        portIn.value = '3000'; pidIn.value = '14512'; nameIn.value = 'node.exe'; userIn.value = 'DESKTOP\\dev';
        render();
      });
    }
    document.querySelectorAll('.preset').forEach((b) => {
      b.addEventListener('click', () => {
        portIn.value = b.dataset.port || '';
        pidIn.value = b.dataset.pid || '';
        nameIn.value = b.dataset.name || '';
        userIn.value = b.dataset.user || '';
        render();
      });
    });
    render();
  }

  /* ---------- Ledger entrance (only if motion allowed) ---------- */
  if (prefersReduced) {
    document.querySelectorAll('.ledger tbody tr').forEach((r) => { r.style.animation = 'none'; });
  }
})();
