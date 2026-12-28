(() => {
  const STANDARD_ALIASES = ["default", "label", "struk", "dokumen"];

  const state = {
    health: null,
    version: null,
    printers: [],
    serialPorts: [],
    tcpStatuses: [],
    config: null,
    showVirtual: false,
    openKeys: new Set(),
    guideTab: "windows",
  };

  const $ = (sel) => document.querySelector(sel);
  const $$ = (sel) => Array.from(document.querySelectorAll(sel));

  function toast(msg, type = "info") {
    const el = document.createElement("div");
    el.className = `toast ${type}`;
    el.textContent = msg;
    $("#toast-container").appendChild(el);
    setTimeout(() => el.remove(), 4200);
  }

  function escapeHtml(str) {
    return String(str ?? "")
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;");
  }

  async function copyText(text, successMsg) {
    try {
      await navigator.clipboard.writeText(text);
      toast(successMsg || "Disalin ke clipboard.", "ok");
    } catch (_) {
      toast("Gagal menyalin otomatis ke clipboard.", "err");
    }
  }

  async function api(path, opts = {}) {
    const headers = { "Content-Type": "application/json", ...(opts.headers || {}) };
    const res = await fetch(path, { ...opts, headers });
    const data = await res.json().catch(() => ({}));
    if (!res.ok || data.ok === false) {
      throw new Error(data.error || `HTTP ${res.status}`);
    }
    return data;
  }

  function formatUptime(sec) {
    if (!sec || sec < 60) return `${sec || 0} dtk`;
    const h = Math.floor(sec / 3600);
    const m = Math.floor((sec % 3600) / 60);
    return h > 0 ? `${h} jam ${m} mnt` : `${m} menit`;
  }

  function formatBytes(n) {
    if (!n) return "0 B";
    if (n < 1024) return `${n} B`;
    if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
    return `${(n / (1024 * 1024)).toFixed(2)} MB`;
  }

  function primaryIP() {
    return state.health?.primary_ip || "127.0.0.1";
  }

  function closeAllDropdowns() {
    $$(".dropdown.open").forEach((el) => el.classList.remove("open"));
  }

  document.addEventListener("click", (e) => {
    if (!e.target.closest(".dropdown")) {
      closeAllDropdowns();
    }
  });

  function nextFreeTCPPort() {
    const used = new Set((state.config?.tcp_bridge?.mappings || []).map((m) => Number(m.port)));
    const apiPort = Number(state.config?.http_api?.port || 9191);
    let port = 9100;
    while (used.has(port) || port === apiPort) port++;
    return port;
  }

  // --- Data Loader ---
  async function loadAll() {
    try {
      const [health, printersRes, cfgRes, verRes] = await Promise.all([
        api("/api/health"),
        api("/api/printers"),
        api("/api/config"),
        api("/api/version").catch(() => null),
      ]);
      state.health = health;
      state.printers = printersRes.printers || [];
      state.serialPorts = printersRes.serial_ports || [];
      state.tcpStatuses = printersRes.tcp_mappings || [];
      state.config = cfgRes.config;
      if (verRes && verRes.version) {
        state.version = verRes.version;
      }

      renderHeaderAndStats();
      renderVersionBadge();
      renderUnifiedPrinters();
      renderAdvancedSettings();
      updateTesterDatalist();

      if ($("#acc-logs").open) {
        loadLogs();
      }
      if (state.version?.state === "checking") {
        setTimeout(loadVersionOnly, 1800);
      }
    } catch (err) {
      toast(`Gagal memuat status server: ${err.message}`, "err");
      const st = $("#stat-status");
      st.textContent = "Offline";
      st.className = "dot-status offline";
    }
  }

  async function loadVersionOnly() {
    try {
      const verRes = await api("/api/version");
      if (verRes.version) {
        state.version = verRes.version;
        renderVersionBadge();
      }
    } catch (_) {}
  }

  function renderHeaderAndStats() {
    const h = state.health;
    if (!h) return;

    const ipBtn = $("#btn-ip-pill");
    const ip = h.primary_ip || "127.0.0.1";
    const allIPs = (h.lan_ips && h.lan_ips.length) ? h.lan_ips.join(", ") : ip;
    ipBtn.textContent = `IP LAN: ${ip}`;
    ipBtn.title = `Klik untuk salin IP • Semua IP terdeteksi: ${allIPs}`;

    const apiPort = state.config?.http_api?.port || 9191;
    const portalURL = `http://${ip}:${apiPort}`;
    const portalBtn = $("#btn-portal-pill");
    if (portalBtn) {
      portalBtn.textContent = `Portal Kawan: ${ip}:${apiPort}`;
      portalBtn.title = `Klik untuk menyalin link ${portalURL} (kirim ke kawan untuk 1-klik Connect Printer)`;
    }

    $("#badge-os").textContent = `${h.os}/${h.arch}`;
    const st = $("#stat-status");
    st.textContent = "Online";
    st.className = "dot-status online";
    $("#stat-api-addr").textContent = `${h.api_address} • Uptime ${formatUptime(h.uptime_seconds)}`;

    const ports = h.active_tcp_ports || [];
    $("#stat-tcp-count").textContent = `${ports.length} Port`;
    $("#stat-tcp-ports").textContent = ports.length
      ? `${ip}:${ports.join(", :")}`
      : "Belum ada port TCP aktif";

    const physCount = state.printers.filter((p) => !p.is_virtual).length;
    $("#stat-printers-count").textContent = `${physCount} Printer Fisik`;
    $("#stat-serial-count").textContent = `${state.serialPorts.length} Serial / Bluetooth COM`;

    $("#stat-jobs-ok").textContent = `${h.stats?.print_ok ?? 0} Sukses`;
    $("#stat-jobs-err").textContent = `${h.stats?.print_error ?? 0} Gagal / Diblokir`;
  }

  function renderVersionBadge() {
    const btn = $("#btn-version-pill");
    const v = state.version;
    const cur = v?.current_version || state.health?.version || "1.1.0";
    if (!v || v.state === "checking") {
      btn.className = "pill pill-btn pill-neutral";
      btn.textContent = `v${cur} • Memindai...`;
      return;
    }
    if (v.state === "update_available") {
      btn.className = "pill pill-btn pill-amber";
      btn.textContent = `Update Tersedia: v${v.latest_version}`;
    } else if (v.state === "latest") {
      btn.className = "pill pill-btn pill-green";
      btn.textContent = `v${cur} • Terbaru`;
    } else {
      btn.className = "pill pill-btn pill-neutral";
      btn.textContent = `v${cur} • Offline`;
    }
  }

  function renderVersionModal() {
    const v = state.version;
    const body = $("#version-modal-body");
    const dlLink = $("#link-download-release");
    const applyBtn = $("#btn-apply-update");
    if (!v) {
      body.innerHTML = `<p class="muted">Status versi belum tersedia.</p>`;
      applyBtn.style.display = "none";
      return;
    }
    dlLink.href = v.download_url || "https://github.com/dorisjuarsa/universal-printer-server/releases";

    const canSelfUpdate = v.state === "update_available" && (state.health?.os === "windows");
    applyBtn.style.display = canSelfUpdate ? "" : "none";
    if (canSelfUpdate) {
      applyBtn.textContent = `Update Sekarang (v${v.latest_version})`;
      applyBtn.disabled = false;
    }

    let badge = `<span class="pill pill-neutral">Offline</span>`;
    if (v.state === "latest") badge = `<span class="pill pill-green">Sudah Terbaru</span>`;
    else if (v.state === "update_available") badge = `<span class="pill pill-amber">Update Tersedia</span>`;
    else if (v.state === "checking") badge = `<span class="pill pill-blue">Memindai...</span>`;

    const highlightsHtml = (v.highlights && v.highlights.length)
      ? `<div style="margin-top:12px;"><strong>Sorotan Rilis (${escapeHtml("v" + (v.latest_version || v.current_version))}):</strong><ul>${v.highlights.map((h) => `<li>${escapeHtml(h)}</li>`).join("")}</ul></div>`
      : "";

    body.innerHTML = `
      <div style="display:flex;align-items:center;justify-content:space-between;gap:10px;flex-wrap:wrap;">
        <div>
          <div><strong>Versi Terpasang:</strong> <code>v${escapeHtml(v.current_version)}</code></div>
          ${v.latest_version ? `<div><strong>Versi Terbaru di GitHub:</strong> <code>v${escapeHtml(v.latest_version)}</code> ${v.released_at ? `<span class="muted">(${escapeHtml(v.released_at)})</span>` : ""}</div>` : ""}
        </div>
        ${badge}
      </div>
      <p class="muted" style="margin-top:10px;">${escapeHtml(v.message || "")}${v.checked_at ? ` • Terakhir dicek: ${escapeHtml(v.checked_at)}` : ""}</p>
      ${highlightsHtml}
      <p class="muted" style="margin-top:12px;">
        <a href="${escapeHtml(v.changelog_url || v.repo_url)}" target="_blank" rel="noopener noreferrer">Lihat CHANGELOG lengkap di GitHub</a>
      </p>
    `;
  }

  // --- Unified Printer Model (OS Printers + Serial COM + Saved LAN Relay / Offline) ---
  function findTCPMappingFor(targetType, target) {
    const mappings = state.config?.tcp_bridge?.mappings || [];
    const key = targetType === "serial" ? `serial:${target}` : target;
    return mappings.find((m) => m.printer.toLowerCase() === key.toLowerCase()) || null;
  }

  function findTCPStatusFor(port) {
    return state.tcpStatuses.find((s) => Number(s.port) === Number(port)) || null;
  }

  function findAPIProfilesFor(targetType, target) {
    const profiles = state.config?.http_api?.profiles || [];
    return profiles.filter(
      (p) =>
        (p.target_type || "spooler").toLowerCase() === targetType.toLowerCase() &&
        (p.target || "").toLowerCase() === target.toLowerCase()
    );
  }

  function buildUnifiedItems() {
    const items = [];
    const seen = new Set();

    // 1. OS Spooler Printers
    state.printers.forEach((p) => {
      const mapping = findTCPMappingFor("spooler", p.name);
      const profiles = findAPIProfilesFor("spooler", p.name);
      const hasConfig = Boolean(mapping || profiles.length);
      if (p.is_virtual && !state.showVirtual && !hasConfig) {
        return;
      }
      const key = `spooler::${p.name}`;
      seen.add(key.toLowerCase());
      items.push({
        key,
        targetType: "spooler",
        target: p.name,
        displayName: p.name,
        portLabel: p.port || "Spooler",
        driver: p.driver || "",
        status: p.status || "Online",
        online: p.online,
        isDefault: p.is_default,
        isVirtual: p.is_virtual,
        mapping,
        profiles,
      });
    });

    // 2. Serial / Bluetooth COM Ports
    state.serialPorts.forEach((s) => {
      const key = `serial::${s.port}`;
      seen.add(key.toLowerCase());
      items.push({
        key,
        targetType: "serial",
        target: s.port,
        displayName: `Serial / Bluetooth (${s.port})`,
        portLabel: s.port,
        driver: s.device || "COM Port",
        status: "COM Siap",
        online: true,
        isSerial: true,
        mapping: findTCPMappingFor("serial", s.port),
        profiles: findAPIProfilesFor("serial", s.port),
      });
    });

    // 3. Saved TCP mappings pointing to currently offline/unplugged printers
    (state.config?.tcp_bridge?.mappings || []).forEach((m) => {
      const isSer = m.printer.toLowerCase().startsWith("serial:");
      const tt = isSer ? "serial" : "spooler";
      const tgt = isSer ? m.printer.slice(7).trim() : m.printer;
      const key = `${tt}::${tgt}`;
      if (seen.has(key.toLowerCase())) return;
      seen.add(key.toLowerCase());
      items.push({
        key,
        targetType: tt,
        target: tgt,
        displayName: tgt,
        portLabel: isSer ? tgt : "Tidak tercolok",
        driver: "Tersimpan di config.local.json",
        status: "Offline",
        online: false,
        mapping: m,
        profiles: findAPIProfilesFor(tt, tgt),
      });
    });

    // 4. Saved API profiles pointing to currently offline local/serial printers
    (state.config?.http_api?.profiles || []).forEach((prof) => {
      if (!prof.target) return;
      const tt = (prof.target_type || "spooler").toLowerCase();
      if (tt === "tcp") return;
      const key = `${tt}::${prof.target}`;
      if (seen.has(key.toLowerCase())) return;
      seen.add(key.toLowerCase());
      items.push({
        key,
        targetType: tt,
        target: prof.target,
        displayName: prof.target,
        portLabel: "Tersimpan",
        driver: "Tersimpan di config.local.json",
        status: "Offline",
        online: false,
        mapping: findTCPMappingFor(tt, prof.target),
        profiles: findAPIProfilesFor(tt, prof.target),
      });
    });

    return items;
  }

  function testDropdownHtml(targetType, target) {
    const safeType = escapeHtml(targetType);
    const safeTarget = escapeHtml(target);
    return `
      <div class="dropdown">
        <button type="button" class="btn btn-secondary btn-sm dropdown-toggle">Test Print ▾</button>
        <div class="dropdown-menu">
          <button type="button" class="dropdown-item" data-run-test="RAW" data-tt="${safeType}" data-target="${safeTarget}">
            <strong>Test RAW Teks</strong>
            <small>Dot-Matrix (LX-310), Laser, Inkjet</small>
          </button>
          <button type="button" class="dropdown-item" data-run-test="ZPL" data-tt="${safeType}" data-target="${safeTarget}">
            <strong>Test Label ZPL</strong>
            <small>Zebra, Xprinter, TSC (Emulasi ZPL)</small>
          </button>
          <button type="button" class="dropdown-item" data-run-test="ESCPOS" data-tt="${safeType}" data-target="${safeTarget}">
            <strong>Test Struk ESC/POS</strong>
            <small>Thermal Struk 58mm / 80mm / Bluetooth</small>
          </button>
        </div>
      </div>`;
  }

  function buildJSSnippetForItem(targetType, target, alias, protocol) {
    const port = state.config?.http_api?.port || 9191;
    const apiKey = state.config?.http_api?.api_key || "";
    const keyHeader = apiKey ? `\n    "X-API-Key": "${apiKey}",` : "";
    const useAlias = Boolean(alias);
    const bodyObj = useAlias
      ? { target: alias, protocol: protocol || "RAW", encoding: "text", copies: 1, data: "ISI_DATA_CETAK" }
      : { target_type: targetType, target, protocol: protocol || "RAW", encoding: "text", copies: 1, data: "ISI_DATA_CETAK" };

    return `await fetch("http://127.0.0.1:${port}/api/print/raw", {\n  method: "POST",\n  headers: {\n    "Content-Type": "application/json",${keyHeader}\n  },\n  body: JSON.stringify(${JSON.stringify(bodyObj, null, 2).replace(/\n/g, "\n  ")}),\n});`;
  }

  function renderUnifiedPrinters() {
    const container = $("#printer-accordion-list");
    const virtualCount = state.printers.filter((p) => p.is_virtual).length;
    const note = $("#virtual-hidden-note");
    note.textContent = (!state.showVirtual && virtualCount > 0)
      ? `(${virtualCount} printer virtual disembunyikan)`
      : "";

    const items = buildUnifiedItems();
    if (!items.length) {
      container.innerHTML = `<div class="empty-box">${
        virtualCount > 0
          ? `Tidak ada printer fisik terdeteksi (${virtualCount} printer virtual disembunyikan). Centang "Tampilkan printer virtual" di kanan atas jika ingin melihatnya.`
          : "Tidak ada printer lokal atau COM port terdeteksi. Pastikan driver printer sudah terpasang lalu klik Muat Ulang."
      }</div>`;
      return;
    }

    const ip = primaryIP();

    container.innerHTML = items
      .map((item) => {
        const isOpen = state.openKeys.has(item.key);
        const mp = item.mapping;
        const live = mp ? findTCPStatusFor(mp.port) : null;

        let tcpBadge = `<span class="pill pill-subtle">TCP: Off</span>`;
        if (mp && mp.enabled) {
          if (live && live.listening) {
            tcpBadge = `<span class="pill pill-green">TCP :${mp.port} Aktif</span>`;
          } else if (live && live.error) {
            tcpBadge = `<span class="pill pill-red" title="${escapeHtml(live.error)}">TCP :${mp.port} Error</span>`;
          } else {
            tcpBadge = `<span class="pill pill-amber">TCP :${mp.port}</span>`;
          }
        }

        const primaryProf = item.profiles[0] || null;
        const apiBadge = item.profiles.length
          ? `<span class="pill pill-blue">API: ${escapeHtml(item.profiles.map((p) => p.alias).join(", "))}</span>`
          : `<span class="pill pill-subtle">API: Nama Langsung</span>`;

        const statusPill = `<span class="pill ${item.online ? "pill-green" : "pill-amber"}">${escapeHtml(item.status)}</span>`;

        const extraBadges = [
          item.isDefault ? `<span class="pill pill-blue">Default OS</span>` : "",
          item.isVirtual ? `<span class="pill pill-neutral">Virtual</span>` : "",
          item.isSerial ? `<span class="pill pill-indigo">Serial/BT</span>` : "",
        ].join("");

        const curAlias = primaryProf ? primaryProf.alias : "";
        const isCustomAlias = curAlias !== "" && !STANDARD_ALIASES.includes(curAlias);
        const curProto = primaryProf ? (primaryProf.protocol || "RAW") : "RAW";

        const tcpEnabled = Boolean(mp && mp.enabled);
        const tcpPortVal = mp ? mp.port : nextFreeTCPPort();
        const tcpLabelVal = mp ? (mp.label || "") : "";

        const tcpBoxHtml = `
            <div class="detail-box">
              <div class="detail-box-title">
                <span>Sharing Kantor (RAW TCP 9100+)</span>
                <label class="checkbox-label" style="font-size:12.5px;">
                  <input type="checkbox" class="acc-tcp-enabled" ${tcpEnabled ? "checked" : ""} />
                  <span>Aktifkan</span>
                </label>
              </div>
              <div class="form-grid-2">
                <div class="field">
                  <label>Port TCP (Unik per Printer)</label>
                  <input type="number" class="input input-sm acc-tcp-port" min="1" max="65535" value="${tcpPortVal}" />
                </div>
                <div class="field">
                  <label>Nama Printer Baru di PC Kawan</label>
                  <input type="text" class="input input-sm acc-tcp-label" value="${escapeHtml(tcpLabelVal)}" placeholder="Mis. HPRT-LAB-DORIS (kosong = otomatis LAN 9100)" />
                </div>
              </div>
              <div class="hint-box">
                <span>Alamat PC Client: <code class="acc-tcp-preview">${escapeHtml(ip)}:${tcpPortVal}</code></span>
                <button type="button" class="btn btn-secondary btn-xs acc-copy-tcp">Salin IP:Port</button>
              </div>
              ${live && live.error ? `<div class="muted" style="color:var(--danger);">Error listener: ${escapeHtml(live.error)}</div>` : ""}
            </div>`;

        return `
          <div class="printer-acc ${isOpen ? "open" : ""}" data-item-key="${escapeHtml(item.key)}" data-tt="${escapeHtml(item.targetType)}" data-target="${escapeHtml(item.target)}">
            <div class="printer-row" role="button" tabindex="0" aria-expanded="${isOpen ? "true" : "false"}">
              <div class="printer-row-left">
                <span class="chev" aria-hidden="true">▸</span>
                <div>
                  <div class="printer-name">
                    <span>${escapeHtml(item.displayName)}</span>
                    ${extraBadges}
                    ${statusPill}
                  </div>
                  <div class="printer-sub">
                    Port: <code>${escapeHtml(item.portLabel)}</code>${item.driver ? ` • ${escapeHtml(item.driver)}` : ""}
                  </div>
                </div>
              </div>

              <div class="printer-row-badges">
                ${tcpBadge}
                ${apiBadge}
              </div>

              <div class="printer-row-actions">
                ${testDropdownHtml(item.targetType, item.target)}
                <button type="button" class="btn btn-ghost btn-sm btn-toggle-acc">${isOpen ? "Tutup ▴" : "Atur ▾"}</button>
              </div>
            </div>

            <div class="printer-detail">
              <div class="detail-grid">
                ${tcpBoxHtml}

                <div class="detail-box">
                  <div class="detail-box-title">
                    <span>Akses Web LIS / HTTP JSON API</span>
                    <span class="pill pill-blue">127.0.0.1:${state.config?.http_api?.port || 9191}</span>
                  </div>
                  <div class="form-grid-2">
                    <div class="field">
                      <label>Alias API (Opsional)</label>
                      <select class="input input-sm acc-api-alias">
                        <option value="" ${curAlias === "" ? "selected" : ""}>Tanpa Alias (Pakai Nama Printer)</option>
                        <option value="default" ${curAlias === "default" ? "selected" : ""}>default — Printer Utama API</option>
                        <option value="label" ${curAlias === "label" ? "selected" : ""}>label — Label / Barcode LIS</option>
                        <option value="struk" ${curAlias === "struk" ? "selected" : ""}>struk — Struk / Antrean Thermal</option>
                        <option value="dokumen" ${curAlias === "dokumen" ? "selected" : ""}>dokumen — Dot-Matrix / Laser</option>
                        <option value="__custom__" ${isCustomAlias ? "selected" : ""}>Custom Alias...</option>
                      </select>
                    </div>
                    <div class="field">
                      <label>Protokol Default</label>
                      <select class="input input-sm acc-api-proto">
                        <option value="RAW" ${curProto === "RAW" ? "selected" : ""}>RAW / Umum</option>
                        <option value="ZPL" ${curProto === "ZPL" ? "selected" : ""}>ZPL / Emulasi ZPL</option>
                        <option value="TSPL" ${curProto === "TSPL" ? "selected" : ""}>TSPL / EPL</option>
                        <option value="ESCPOS" ${curProto === "ESCPOS" ? "selected" : ""}>ESC/POS (Thermal)</option>
                        <option value="ESCP" ${curProto === "ESCP" ? "selected" : ""}>ESC/P (Dot-Matrix)</option>
                      </select>
                    </div>
                  </div>
                  <div class="field acc-custom-alias-wrap" style="${isCustomAlias ? "" : "display:none;"}">
                    <label>Nama Custom Alias (huruf kecil tanpa spasi)</label>
                    <input type="text" class="input input-sm acc-custom-alias" value="${escapeHtml(isCustomAlias ? curAlias : "")}" placeholder="Contoh: farmasi, poli_gigi" />
                  </div>
                  <div class="hint-box">
                    <span>Target di Web LIS: <code class="acc-api-target-preview">${escapeHtml(curAlias || item.target)}</code></span>
                    <button type="button" class="btn btn-secondary btn-xs acc-copy-js">Salin Contoh JS</button>
                  </div>
                </div>
              </div>

              <div class="detail-footer">
                <span class="muted">Menyimpan perubahan ke <code>config.local.json</code> &amp; langsung menerapkan listener TCP.</span>
                <button type="button" class="btn btn-primary btn-sm acc-save-btn">Simpan Perubahan</button>
              </div>
            </div>
          </div>`;
      })
      .join("");

    wireAccordionEvents(container);
  }

  function wireAccordionEvents(container) {
    // Dropdown Test Print inside rows
    container.querySelectorAll(".dropdown-toggle").forEach((btn) => {
      btn.addEventListener("click", (e) => {
        e.stopPropagation();
        const dd = btn.closest(".dropdown");
        const wasOpen = dd.classList.contains("open");
        closeAllDropdowns();
        if (!wasOpen) dd.classList.add("open");
      });
    });

    container.querySelectorAll("[data-run-test]").forEach((btn) => {
      btn.addEventListener("click", (e) => {
        e.stopPropagation();
        closeAllDropdowns();
        runTestPrint(btn.dataset.tt, btn.dataset.target, btn.dataset.runTest);
      });
    });

    container.querySelectorAll(".printer-acc").forEach((acc) => {
      const key = acc.dataset.itemKey;
      const targetType = acc.dataset.tt;
      const target = acc.dataset.target;
      const row = acc.querySelector(".printer-row");
      const toggleBtn = acc.querySelector(".btn-toggle-acc");

      const toggleOpen = () => {
        const open = acc.classList.toggle("open");
        row.setAttribute("aria-expanded", open ? "true" : "false");
        toggleBtn.textContent = open ? "Tutup ▴" : "Atur ▾";
        if (open) state.openKeys.add(key);
        else state.openKeys.delete(key);
      };

      row.addEventListener("click", (e) => {
        if (e.target.closest(".dropdown") || e.target.closest(".btn-toggle-acc")) return;
        toggleOpen();
      });
      row.addEventListener("keydown", (e) => {
        if (e.key === "Enter" || e.key === " ") {
          e.preventDefault();
          toggleOpen();
        }
      });
      toggleBtn.addEventListener("click", (e) => {
        e.stopPropagation();
        toggleOpen();
      });

      // Live TCP IP:Port preview + copy
      const portInput = acc.querySelector(".acc-tcp-port");
      const tcpPreview = acc.querySelector(".acc-tcp-preview");
      const copyTcpBtn = acc.querySelector(".acc-copy-tcp");
      if (portInput && tcpPreview) {
        portInput.addEventListener("input", () => {
          tcpPreview.textContent = `${primaryIP()}:${portInput.value || 9100}`;
        });
      }
      if (copyTcpBtn && tcpPreview) {
        copyTcpBtn.addEventListener("click", () => {
          copyText(tcpPreview.textContent, `Alamat ${tcpPreview.textContent} disalin.`);
        });
      }

      // Live API alias custom toggle & JS copy
      const aliasSel = acc.querySelector(".acc-api-alias");
      const customWrap = acc.querySelector(".acc-custom-alias-wrap");
      const customInp = acc.querySelector(".acc-custom-alias");
      const protoSel = acc.querySelector(".acc-api-proto");
      const apiPreview = acc.querySelector(".acc-api-target-preview");

      const currentAliasValue = () => {
        if (aliasSel.value === "__custom__") {
          return (customInp.value || "").trim().toLowerCase().replace(/\s+/g, "_");
        }
        return aliasSel.value;
      };

      const refreshApiPreview = () => {
        const a = currentAliasValue();
        apiPreview.textContent = a || target;
      };

      aliasSel.addEventListener("change", () => {
        customWrap.style.display = aliasSel.value === "__custom__" ? "" : "none";
        refreshApiPreview();
      });
      customInp.addEventListener("input", refreshApiPreview);

      acc.querySelector(".acc-copy-js").addEventListener("click", () => {
        const snippet = buildJSSnippetForItem(targetType, target, currentAliasValue(), protoSel.value);
        copyText(snippet, "Contoh kode JavaScript Web LIS disalin ke clipboard.");
      });

      // Save this printer's TCP + API config in one click
      acc.querySelector(".acc-save-btn").addEventListener("click", async () => {
        const next = structuredClone(state.config);

        // 1. Update TCP Mapping (for spooler & serial)
        if (targetType !== "tcp") {
          const tcpCheck = acc.querySelector(".acc-tcp-enabled");
          const tcpPort = Number(acc.querySelector(".acc-tcp-port").value) || 9100;
          const tcpLabel = acc.querySelector(".acc-tcp-label").value.trim();
          const mapTarget = targetType === "serial" ? `serial:${target}` : target;

          next.tcp_bridge.mappings = (next.tcp_bridge.mappings || []).filter(
            (m) => m.printer.toLowerCase() !== mapTarget.toLowerCase()
          );
          if (tcpCheck.checked) {
            next.tcp_bridge.enabled = true;
            next.tcp_bridge.mappings.push({
              port: tcpPort,
              printer: mapTarget,
              label: tcpLabel,
              enabled: true,
            });
          }
        }

        // 2. Update API Alias Profile
        const selectedAlias = currentAliasValue();
        const selectedProto = protoSel.value || "RAW";
        if (aliasSel.value === "__custom__" && !selectedAlias) {
          toast("Isi nama Custom Alias terlebih dahulu.", "err");
          return;
        }

        // Remove existing profile assignments currently pointing to THIS printer
        let profiles = (next.http_api.profiles || []).filter((p) => {
          const sameTarget =
            (p.target_type || "spooler").toLowerCase() === targetType.toLowerCase() &&
            (p.target || "").toLowerCase() === target.toLowerCase();
          if (!sameTarget) return true;
          // Keep standard empty slots cleanly if removed
          if (STANDARD_ALIASES.includes(p.alias)) {
            p.target = "";
            return true;
          }
          return false;
        });

        if (selectedAlias) {
          const existingIdx = profiles.findIndex((p) => p.alias.toLowerCase() === selectedAlias.toLowerCase());
          const updatedProf = {
            alias: selectedAlias,
            target_type: targetType,
            target,
            protocol: selectedProto,
          };
          if (existingIdx >= 0) {
            profiles[existingIdx] = updatedProf;
          } else {
            profiles.push(updatedProf);
          }
        }
        next.http_api.profiles = profiles;

        await persistConfig(next, `Pengaturan "${target}" berhasil disimpan & diterapkan.`);
      });
    });
  }

  // --- Advanced Settings Accordion ---
  function renderAdvancedSettings() {
    if (!state.config) return;
    $("#cfg-http-bind").value = state.config.http_api.bind || "127.0.0.1";
    $("#cfg-http-port").value = state.config.http_api.port || 9191;
    $("#cfg-http-apikey").value = state.config.http_api.api_key || "";
    $("#cfg-tcp-bind").value = state.config.tcp_bridge.bind || "0.0.0.0";
    $("#cfg-tcp-idle").value = state.config.tcp_bridge.idle_timeout_ms || 2000;
    $("#cfg-tcp-enabled").checked = Boolean(state.config.tcp_bridge.enabled);

    const origins = state.config.http_api.cors_allowed_origins || [];
    const badge = $("#cors-mode-badge");
    if (!origins.length) {
      badge.className = "pill pill-green";
      badge.textContent = "CORS Bebas (Semua Origin Cetak)";
    } else {
      badge.className = "pill pill-blue";
      badge.textContent = `CORS Dibatasi (${origins.length} Origin)`;
    }

    const tbody = $("#tbody-origins");
    if (!origins.length) {
      tbody.innerHTML = `<tr><td colspan="2" class="empty" style="padding:10px;">Kosong — semua domain Web LIS diizinkan cetak.</td></tr>`;
    } else {
      tbody.innerHTML = origins
        .map(
          (val, idx) => `
          <tr>
            <td><code>${escapeHtml(val)}</code></td>
            <td style="width:76px;text-align:right;"><button type="button" class="btn btn-danger-outline btn-xs" data-del-origin="${idx}">Hapus</button></td>
          </tr>`
        )
        .join("");

      tbody.querySelectorAll("[data-del-origin]").forEach((btn) => {
        btn.addEventListener("click", () => {
          state.config.http_api.cors_allowed_origins.splice(Number(btn.dataset.delOrigin), 1);
          renderAdvancedSettings();
        });
      });
    }
  }

  function updateTesterDatalist() {
    const tt = $("#api-target-type").value;
    const dl = $("#datalist-targets");
    if (tt === "profile") {
      const profiles = state.config?.http_api?.profiles || [];
      dl.innerHTML = profiles
        .map((p) => `<option value="${escapeHtml(p.alias)}">${escapeHtml(p.alias)}${p.target ? " -> " + escapeHtml(p.target) : " (belum diatur)"}</option>`)
        .join("");
    } else if (tt === "spooler") {
      const list = state.showVirtual ? state.printers : state.printers.filter((p) => !p.is_virtual);
      dl.innerHTML = list.map((p) => `<option value="${escapeHtml(p.name)}"></option>`).join("");
    } else {
      dl.innerHTML = state.serialPorts.map((s) => `<option value="${escapeHtml(s.port)}"></option>`).join("");
    }
  }

  // --- Shared Persistence & Actions ---
  async function persistConfig(nextConfig, successMsg) {
    try {
      const res = await api("/api/config", {
        method: "PUT",
        body: JSON.stringify(nextConfig),
      });
      state.config = res.config;
      state.tcpStatuses = res.tcp_mappings || [];
      toast(res.rebound ? (res.message || "HTTP server pindah alamat otomatis.") : (successMsg || res.message || "Konfigurasi disimpan."), "ok");
      if (res.rebound) {
        const curPort = Number(location.port) || 80;
        if (res.new_port && res.new_port !== curPort) {
          setTimeout(() => {
            location.href = `${location.protocol}//${location.hostname}:${res.new_port}/`;
          }, 900);
          return;
        }
        setTimeout(() => loadAll(), 800);
        return;
      }
      if (res.need_app_restart) {
        toast("Bind/Port HTTP API berubah — restart aplikasi dari System Tray agar aktif.", "info");
      }
      await loadAll();
    } catch (err) {
      toast(`Gagal menyimpan: ${err.message}`, "err");
    }
  }

  async function runTestPrint(targetType, target, testType = "RAW") {
    try {
      const res = await api("/api/print/test", {
        method: "POST",
        body: JSON.stringify({
          target_type: targetType,
          target,
          test_type: testType,
        }),
      });
      toast(`Test print ${testType} terkirim ke ${target} (${res.result.bytes} B, ${res.result.duration_ms} ms).`, "ok");
      loadAll();
    } catch (err) {
      toast(`Test print gagal: ${err.message}`, "err");
    }
  }

  async function restartBridge() {
    const btn = $("#btn-restart-bridge");
    btn.disabled = true;
    try {
      const res = await api("/api/bridge/restart", { method: "POST" });
      toast(res.message || "Print Bridge direstart.", "ok");
      await loadAll();
    } catch (err) {
      toast(`Gagal restart Print Bridge: ${err.message}`, "err");
    } finally {
      btn.disabled = false;
    }
  }

  async function loadLogs() {
    try {
      const res = await api("/api/logs?limit=200");
      const logs = res.logs || [];
      $("#badge-log-count").textContent = `${logs.length} entri`;
      const tbody = $("#tbody-logs");
      if (!logs.length) {
        tbody.innerHTML = `<tr><td colspan="8" class="empty">Belum ada aktivitas cetak.</td></tr>`;
        return;
      }
      tbody.innerHTML = logs
        .map((e) => {
          const stClass = e.status === "OK" ? "pill-green" : e.status === "BLOCKED" ? "pill-amber" : "pill-red";
          return `
            <tr>
              <td><code>${escapeHtml(e.timestamp)}</code></td>
              <td>${escapeHtml(e.source)}</td>
              <td><span class="pill pill-neutral">${escapeHtml(e.target_type)}</span> ${escapeHtml(e.target)}</td>
              <td><code>${escapeHtml(e.protocol)}</code></td>
              <td>${formatBytes(e.bytes)}</td>
              <td>${e.duration_ms ?? 0} ms</td>
              <td><span class="pill ${stClass}">${escapeHtml(e.status)}</span></td>
              <td>${escapeHtml(e.message || "-")}</td>
            </tr>`;
        })
        .join("");

      if (res.stats) {
        $("#stat-jobs-ok").textContent = `${res.stats.print_ok} Sukses`;
        $("#stat-jobs-err").textContent = `${res.stats.print_error} Gagal / Diblokir`;
      }
    } catch (_) {}
  }

  // --- Guide Modal Renderer ---
  function renderGuideModal() {
    const body = $("#guide-modal-body");
    const ip = primaryIP();
    const activePorts = state.health?.active_tcp_ports || [];
    const samplePort = activePorts.length ? activePorts[0] : 9100;
    const portsArg = activePorts.length ? activePorts.join(",") : "9100";
    const apiPort = state.config?.http_api?.port || 9191;

    $$(".guide-tab").forEach((b) => {
      b.classList.toggle("active", b.dataset.guideTab === state.guideTab);
    });

    if (state.guideTab === "windows") {
      const fwPorts = Array.from(new Set([apiPort, ...(activePorts.length ? activePorts : [9100])])).join(",");
      const fwCmd = `New-NetFirewallRule -DisplayName "UniversalPrinterServer LAN" -Direction Inbound -Protocol TCP -LocalPort ${fwPorts} -Action Allow`;
      const portalURL = `http://${ip}:${apiPort}`;
      const testCmd = `Test-NetConnection ${ip} -Port ${samplePort}`;
      const portSummary = activePorts.length
        ? activePorts.map((p) => `<code>${escapeHtml(ip)}:${p}</code>`).join(", ")
        : `<code>${escapeHtml(ip)}:9100</code> <span class="muted">(aktifkan Sharing TCP pada printer terlebih dahulu)</span>`;

      body.innerHTML = `
        <div class="guide-section">
          <h4>1. Persiapan di PC Server Ini (${escapeHtml(ip)})</h4>
          <ol class="guide-steps">
            <li>Klik salah satu printer di daftar utama → centang <strong>Aktifkan Sharing TCP</strong> (port: ${portSummary}) → klik <strong>Simpan Perubahan</strong> hingga badge hijau <code>Aktif</code> muncul.</li>
            <li>Izinkan port Portal &amp; TCP di <strong>Windows Firewall</strong> (jalankan sekali di PowerShell <em>Run as Administrator</em>):</li>
          </ol>
          <div class="guide-cmd">
            <pre>${escapeHtml(fwCmd)}</pre>
            <button type="button" class="btn btn-secondary btn-xs" data-copy-cmd="${escapeHtml(fwCmd)}">Salin</button>
          </div>
        </div>

        <div class="guide-section">
          <h4>2. Cara Cepat di PC Client / Kawan — 1-Klik Otomatis (Rekomendasi!)</h4>
          <ol class="guide-steps">
            <li>Dari browser PC kawan, buka alamat <strong>Portal Koneksi Printer</strong>:
              <div class="guide-cmd">
                <pre>${escapeHtml(portalURL)}</pre>
                <button type="button" class="btn btn-secondary btn-xs" data-copy-cmd="${escapeHtml(portalURL)}">Salin Link</button>
              </div>
            </li>
            <li>Klik <strong>Download Connect (.bat)</strong> (lalu klik ganda → <strong>Yes</strong>) <em>atau</em> klik <strong>Salin PowerShell</strong> lalu paste di PowerShell Admin.</li>
            <li>Skrip otomatis menarik paket driver dari PC Server (jika belum ada), membuat Port TCP RAW (<code>SNMP=Off</code>), mematikan <code>Bidirectional Support</code>, dan memasang printer dalam ~10 detik!</li>
          </ol>
          <div class="guide-callout">
            <strong>Anti-Duplikat:</strong> Jika suatu saat port atau IP Server berubah, kawan cukup jalankan ulang <strong>Connect (.bat)</strong> — port printer otomatis diperbarui tanpa membuat printer ganda. <em>(Pratinjau portal dari PC ini: <a href="/connect" target="_blank">/connect</a>)</em>
          </div>
        </div>

        <div class="guide-section">
          <h4>3. Cara Manual (Alternatif Tanpa Skrip)</h4>
          <ol class="guide-steps">
            <li>Tes koneksi (opsional):
              <div class="guide-cmd">
                <pre>${escapeHtml(testCmd)}</pre>
                <button type="button" class="btn btn-secondary btn-xs" data-copy-cmd="${escapeHtml(testCmd)}">Salin</button>
              </div>
            </li>
            <li><code>Win + R</code> → <code>control printers</code> → <strong>Add a printer</strong> → <em>The printer that I want isn't listed</em> → <em>Add a local printer with manual settings</em> → <strong>Standard TCP/IP Port</strong> → IP <code>${escapeHtml(ip)}</code>, Port <code>${samplePort}</code> (Protocol <strong>Raw</strong>, <strong>SNMP = Off</strong>).</li>
            <li>Pilih driver (jika installer <code>.exe</code> memaksa colok USB, ekstrak pakai 7-Zip/WinRAR lalu klik <strong>Have Disk...</strong> pilih file <code>.inf</code>).</li>
            <li>Buka <strong>Printer properties → Ports</strong> → hapus centang <code>Enable bidirectional support</code> → <strong>Apply → OK</strong>.</li>
          </ol>
        </div>
      `;
    } else if (state.guideTab === "weblis") {
      const jsCode = `// Panggil langsung dari Web LIS di balik Cloudflare HTTPS (tanpa QZ Tray)
async function cetakSilentLIS(dataCetak) {
  const res = await fetch("http://127.0.0.1:${apiPort}/api/print/raw", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      target: "label",   // Alias dari accordion printer ("default", "label", "struk", "dokumen")
      protocol: "ZPL",   // "ZPL" | "TSPL" | "ESCPOS" | "ESCP" | "RAW"
      encoding: "text",  // "text" | "base64" | "hex"
      copies: 1,
      data: dataCetak,
    }),
  });
  const json = await res.json();
  if (!res.ok || !json.ok) throw new Error(json.error || "Gagal cetak");
  return json.result;
}`;
      body.innerHTML = `
        <div class="guide-section">
          <h4>Silent Print dari Web LIS (Cloudflare HTTPS → <code>127.0.0.1:${apiPort}</code>)</h4>
          <ol class="guide-steps">
            <li>Jalankan <code>UniversalPrinterServer.exe</code> di PC yang tercolok printer label/struk.</li>
            <li>Klik printer di daftar utama → pilih <strong>Alias API</strong> (mis. <code>label</code> untuk barcode atau <code>struk</code> untuk thermal) → klik <strong>Simpan Perubahan</strong>.</li>
            <li>Panggil endpoint lokal <code>http://127.0.0.1:${apiPort}/api/print/raw</code> dari JavaScript Web LIS Anda (header CORS &amp; Private Network Access sudah aktif otomatis):</li>
          </ol>
          <div class="guide-cmd">
            <pre>${escapeHtml(jsCode)}</pre>
            <button type="button" class="btn btn-secondary btn-xs" data-copy-cmd="${escapeHtml(jsCode)}">Salin</button>
          </div>
          <div class="guide-callout">
            <strong>Kelebihan Alias API:</strong> Kode Web LIS di semua PC cukup mengirim <code>"target": "label"</code> (atau kosong untuk <code>default</code>) tanpa perlu hardcode nama printer Windows yang berbeda-beda di tiap komputer.
          </div>
        </div>
      `;
    } else {
      const phpCode = `<?php
// Cetak RAW (ZPL / TSPL / ESC-POS) langsung dari Backend Laravel ke PC Printer LAN
$host = '${ip}';
$port = ${samplePort};
$payload = "^XA^FO40,30^BCN,70,Y,N,N^FDLAB-20260001^FS^XZ\\r\\n";

$fp = @fsockopen($host, $port, $errno, $errstr, 3);
if (!$fp) {
    throw new \\RuntimeException("Gagal terhubung ke printer ($host:$port): $errstr");
}
fwrite($fp, $payload);
fclose($fp);`;
      body.innerHTML = `
        <div class="guide-section">
          <h4>Cetak Langsung dari Backend PHP / Laravel ke TCP <code>${escapeHtml(ip)}:${samplePort}</code></h4>
          <p class="muted" style="margin-top:0;">Jika server Laravel Anda berada di jaringan LAN yang sama (mis. di balik Cloudflare Tunnel), backend PHP dapat mengirim data ZPL / ESC-POS langsung ke port TCP <code>${samplePort}</code> tanpa perlu lewat browser maupun menginstal aplikasi ini di PC petugas lain.</p>
          <div class="guide-cmd">
            <pre>${escapeHtml(phpCode)}</pre>
            <button type="button" class="btn btn-secondary btn-xs" data-copy-cmd="${escapeHtml(phpCode)}">Salin</button>
          </div>
          <div class="guide-callout">
            <strong>Catatan:</strong> Pastikan <strong>Sharing Kantor (TCP ${samplePort})</strong> pada printer tujuan sudah aktif dan Windows Firewall di PC ini mengizinkan port TCP <code>${samplePort}</code>.
          </div>
        </div>
      `;
    }

    body.querySelectorAll("[data-copy-cmd]").forEach((btn) => {
      btn.addEventListener("click", () => {
        copyText(btn.dataset.copyCmd, "Perintah / kode disalin ke clipboard.");
      });
    });
  }

  // --- Wire Global Events ---
  function initEvents() {
    $("#btn-ip-pill").addEventListener("click", () => {
      const ip = primaryIP();
      copyText(ip, `IP Komputer (${ip}) disalin ke clipboard.`);
    });

    $("#btn-portal-pill")?.addEventListener("click", () => {
      const ip = primaryIP();
      const apiPort = state.config?.http_api?.port || 9191;
      const url = `http://${ip}:${apiPort}`;
      copyText(url, `Link Portal Kawan (${url}) disalin! Kirim ke PC lain di LAN untuk 1-klik Connect Printer.`);
    });

    $("#btn-refresh-all").addEventListener("click", async () => {
      await loadAll();
      api("/api/version/check", { method: "POST" })
        .then((res) => {
          if (res.version) {
            state.version = res.version;
            renderVersionBadge();
          }
        })
        .catch(() => {});
      toast("Daftar printer & status diperbarui.", "info");
    });
    $("#btn-restart-bridge").addEventListener("click", restartBridge);

    $("#chk-show-virtual").addEventListener("change", (e) => {
      state.showVirtual = e.target.checked;
      renderUnifiedPrinters();
      updateTesterDatalist();
    });

    // Advanced settings save
    $("#btn-add-origin").addEventListener("click", () => {
      const inp = $("#input-new-origin");
      const val = inp.value.trim().replace(/\/+$/, "");
      if (!val || !state.config) return;
      if (!state.config.http_api.cors_allowed_origins.includes(val)) {
        state.config.http_api.cors_allowed_origins.push(val);
        renderAdvancedSettings();
      }
      inp.value = "";
    });
    $("#input-new-origin").addEventListener("keydown", (e) => {
      if (e.key === "Enter") {
        e.preventDefault();
        $("#btn-add-origin").click();
      }
    });

    $("#btn-save-advanced").addEventListener("click", async () => {
      if (!state.config) return;
      const next = structuredClone(state.config);
      next.http_api.bind = $("#cfg-http-bind").value;
      next.http_api.port = Number($("#cfg-http-port").value) || 9191;
      next.http_api.api_key = $("#cfg-http-apikey").value.trim();
      next.tcp_bridge.bind = $("#cfg-tcp-bind").value.trim() || "0.0.0.0";
      next.tcp_bridge.idle_timeout_ms = Number($("#cfg-tcp-idle").value) || 2000;
      next.tcp_bridge.enabled = $("#cfg-tcp-enabled").checked;
      await persistConfig(next, "Pengaturan lanjutan disimpan.");
    });

    // Guide Modal
    const guideModal = $("#modal-guide");
    $("#btn-open-guide").addEventListener("click", () => {
      renderGuideModal();
      guideModal.showModal();
    });
    $("#btn-close-guide").addEventListener("click", () => guideModal.close());
    $("#btn-close-guide-foot").addEventListener("click", () => guideModal.close());
    guideModal.addEventListener("click", (e) => {
      if (e.target === guideModal) guideModal.close();
    });
    $$(".guide-tab").forEach((btn) => {
      btn.addEventListener("click", () => {
        state.guideTab = btn.dataset.guideTab;
        renderGuideModal();
      });
    });

    // Version Scanner modal
    const verModal = $("#modal-version");
    $("#btn-version-pill").addEventListener("click", () => {
      renderVersionModal();
      verModal.showModal();
    });
    $("#btn-close-version").addEventListener("click", () => verModal.close());
    verModal.addEventListener("click", (e) => {
      if (e.target === verModal) verModal.close();
    });
    $("#btn-rescan-version").addEventListener("click", async () => {
      const btn = $("#btn-rescan-version");
      btn.disabled = true;
      btn.textContent = "Memindai...";
      try {
        const res = await api("/api/version/check", { method: "POST" });
        state.version = res.version;
        renderVersionBadge();
        renderVersionModal();
        toast(res.version.message || "Pemindaian versi selesai.", "info");
      } catch (err) {
        toast(`Gagal memindai versi: ${err.message}`, "err");
      } finally {
        btn.disabled = false;
        btn.textContent = "Pindai Ulang Sekarang";
      }
    });

    $("#btn-apply-update").addEventListener("click", async () => {
      const targetVer = state.version?.latest_version || "terbaru";
      if (!confirm(`Unduh dan pasang pembaruan ke v${targetVer} sekarang?\n\nAplikasi akan restart otomatis sebentar (~2 detik) dan pengaturan config.local.json Anda tetap aman.`)) {
        return;
      }
      const btn = $("#btn-apply-update");
      btn.disabled = true;
      btn.textContent = "Mengunduh & Memverifikasi SHA-256...";
      try {
        const res = await api("/api/version/apply", { method: "POST" });
        toast(res.message || "Update berhasil — aplikasi sedang restart...", "ok");
        if (res.updated) {
          btn.textContent = "Restarting aplikasi...";
          const pollRestart = setInterval(async () => {
            try {
              const h = await api("/api/health");
              if (h && h.ok) {
                clearInterval(pollRestart);
                location.reload();
              }
            } catch (_) {}
          }, 1500);
          setTimeout(() => {
            clearInterval(pollRestart);
            location.reload();
          }, 12000);
        }
      } catch (err) {
        toast(`Update gagal: ${err.message}`, "err");
        btn.disabled = false;
        btn.textContent = `Update Sekarang (v${targetVer})`;
      }
    });

    // Logs accordion
    $("#acc-logs").addEventListener("toggle", (e) => {
      if (e.target.open) loadLogs();
    });
    $("#btn-refresh-logs").addEventListener("click", loadLogs);
    $("#btn-clear-logs").addEventListener("click", async () => {
      try {
        await api("/api/logs", { method: "DELETE" });
        loadLogs();
        toast("Tampilan log dibersihkan.", "info");
      } catch (err) {
        toast(`Gagal membersihkan log: ${err.message}`, "err");
      }
    });

    // API payload tester
    $("#api-target-type").addEventListener("change", () => {
      $("#api-target").value = "";
      updateTesterDatalist();
    });
    $$("[data-preset]").forEach((btn) => {
      btn.addEventListener("click", () => {
        const p = btn.dataset.preset;
        if (p === "zpl") {
          $("#api-protocol").value = "ZPL";
          $("#api-encoding").value = "text";
          $("#api-data").value = "^XA\n^FO40,30^A0N,28,28^FDLAB-20260001^FS\n^FO40,65^BCN,70,Y,N,N^FDLAB-20260001^FS\n^XZ";
        } else if (p === "tspl") {
          $("#api-protocol").value = "TSPL";
          $("#api-encoding").value = "text";
          $("#api-data").value = 'SIZE 50 mm, 30 mm\nGAP 2 mm, 0 mm\nCLS\nTEXT 20,20,"3",0,1,1,"LAB-20260001"\nBARCODE 20,60,"128",60,1,0,2,2,"LAB-20260001"\nPRINT 1,1\n';
        } else if (p === "escpos") {
          $("#api-protocol").value = "ESCPOS";
          $("#api-encoding").value = "base64";
          $("#api-data").value = "G0BURVNUIFNUU1VLIEVTQy9QT1MKCgodVkIA";
        } else {
          $("#api-protocol").value = "RAW";
          $("#api-encoding").value = "text";
          $("#api-data").value = "UNIVERSAL PRINTER SERVER - RAW TEST OK\r\n\f";
        }
      });
    });

    $("#form-test-api").addEventListener("submit", async (e) => {
      e.preventDefault();
      const out = $("#api-test-output");
      out.textContent = "Mengirim ke printer...";
      try {
        const res = await api("/api/print/raw", {
          method: "POST",
          body: JSON.stringify({
            target_type: $("#api-target-type").value,
            target: $("#api-target").value.trim(),
            protocol: $("#api-protocol").value,
            encoding: $("#api-encoding").value,
            copies: Number($("#api-copies").value) || 1,
            data: $("#api-data").value,
          }),
        });
        out.textContent = `Sukses: ${res.result.bytes} B terkirim ke ${res.result.target} (${res.result.duration_ms} ms).`;
        toast("Payload berhasil dikirim ke printer.", "ok");
        loadAll();
      } catch (err) {
        out.textContent = `Gagal: ${err.message}`;
        toast(`Gagal kirim cetak: ${err.message}`, "err");
      }
    });

    setInterval(() => {
      if ($("#acc-logs").open && $("#chk-autolog").checked) {
        loadLogs();
      }
    }, 3000);
  }

  initEvents();
  loadAll();
})();
