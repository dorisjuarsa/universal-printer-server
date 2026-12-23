(() => {
  const state = {
    health: null,
    version: null,
    printers: [],
    serialPorts: [],
    tcpStatuses: [],
    config: null,
    showVirtual: false,
    activeTab: "printers",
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

  function visiblePrinters() {
    if (state.showVirtual) return state.printers;
    return state.printers.filter((p) => !p.is_virtual);
  }

  function closeAllDropdowns() {
    $$(".dropdown.open").forEach((el) => el.classList.remove("open"));
  }

  document.addEventListener("click", (e) => {
    if (!e.target.closest(".dropdown")) {
      closeAllDropdowns();
    }
  });

  // --- Tabs ---
  function initTabs() {
    $$(".tab").forEach((btn) => {
      btn.addEventListener("click", () => {
        const target = btn.dataset.tab;
        state.activeTab = target;
        $$(".tab").forEach((b) => {
          const active = b.dataset.tab === target;
          b.classList.toggle("active", active);
          b.setAttribute("aria-selected", active ? "true" : "false");
        });
        $$(".tab-panel").forEach((p) => {
          p.classList.toggle("active", p.id === `panel-${target}`);
        });
        if (target === "logs") {
          loadLogs();
        }
      });
    });
  }

  // --- Loaders ---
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

      renderHealth();
      renderVersionBadge();
      renderPrinters();
      renderSerialPorts();
      renderMappings();
      renderAPISettings();
      updateTesterDatalist();
      renderSnippet();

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

  function renderVersionBadge() {
    const btn = $("#btn-version-pill");
    const v = state.version;
    const cur = v?.current_version || state.health?.version || "1.0.1";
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
    if (!v) {
      body.innerHTML = `<p class="muted">Status versi belum tersedia.</p>`;
      return;
    }
    dlLink.href = v.download_url || "https://github.com/dorisjuarsa/universal-printer-server/releases";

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

  function renderHealth() {
    const h = state.health;
    if (!h) return;
    $("#badge-os").textContent = `${h.os}/${h.arch}`;
    const st = $("#stat-status");
    st.textContent = "Online";
    st.className = "dot-status online";
    $("#stat-api-addr").textContent = `${h.api_address} • Uptime ${formatUptime(h.uptime_seconds)}`;

    const ports = h.active_tcp_ports || [];
    $("#stat-tcp-count").textContent = `${ports.length} Port`;
    $("#stat-tcp-ports").textContent = ports.length ? `Port ${ports.join(", ")}` : "Belum ada port TCP aktif";

    const physCount = state.printers.filter((p) => !p.is_virtual).length;
    $("#stat-printers-count").textContent = `${physCount} Printer Fisik`;
    $("#stat-serial-count").textContent = `${state.serialPorts.length} Serial / Bluetooth COM`;

    $("#stat-jobs-ok").textContent = `${h.stats?.print_ok ?? 0} Sukses`;
    $("#stat-jobs-err").textContent = `${h.stats?.print_error ?? 0} Gagal / Diblokir`;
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

  function wireDropdowns(container) {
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
      btn.addEventListener("click", () => {
        closeAllDropdowns();
        runTestPrint(btn.dataset.tt, btn.dataset.target, btn.dataset.runTest);
      });
    });
  }

  function renderPrinters() {
    const tbody = $("#tbody-printers");
    const virtualCount = state.printers.filter((p) => p.is_virtual).length;
    const note = $("#virtual-hidden-note");
    if (!state.showVirtual && virtualCount > 0) {
      note.textContent = `(${virtualCount} printer virtual disembunyikan)`;
    } else {
      note.textContent = "";
    }

    const list = visiblePrinters();
    if (!list.length) {
      tbody.innerHTML = `<tr><td colspan="4" class="empty">${
        virtualCount > 0
          ? `Tidak ada printer fisik terdeteksi (${virtualCount} printer virtual disembunyikan). Centang "Tampilkan printer virtual" jika ingin melihatnya.`
          : "Tidak ada printer lokal terdeteksi oleh OS. Pastikan driver printer sudah terpasang."
      }</td></tr>`;
      return;
    }

    tbody.innerHTML = list
      .map((p) => {
        const badgeClass = p.online ? "pill-green" : "pill-amber";
        const defBadge = p.is_default ? ` <span class="pill pill-blue">Default</span>` : "";
        const virtBadge = p.is_virtual ? ` <span class="pill pill-neutral">Virtual</span>` : "";
        return `
          <tr>
            <td>
              <strong>${escapeHtml(p.name)}</strong>${defBadge}${virtBadge}
              ${p.driver ? `<div class="muted">${escapeHtml(p.driver)}</div>` : ""}
            </td>
            <td><code>${escapeHtml(p.port || "-")}</code></td>
            <td><span class="pill ${badgeClass}">${escapeHtml(p.status || "Unknown")}</span></td>
            <td class="col-actions">
              ${testDropdownHtml("spooler", p.name)}
              <button type="button" class="btn btn-ghost btn-sm" data-map-printer="${escapeHtml(p.name)}">+ Map TCP</button>
            </td>
          </tr>`;
      })
      .join("");

    wireDropdowns(tbody);
    tbody.querySelectorAll("[data-map-printer]").forEach((btn) => {
      btn.addEventListener("click", () => addMappingRow(btn.dataset.mapPrinter));
    });
  }

  function renderSerialPorts() {
    const tbody = $("#tbody-serials");
    if (!state.serialPorts.length) {
      tbody.innerHTML = `<tr><td colspan="3" class="empty">Tidak ada COM / Serial Bluetooth port terdeteksi.</td></tr>`;
      return;
    }
    tbody.innerHTML = state.serialPorts
      .map(
        (s) => `
        <tr>
          <td><code>${escapeHtml(s.port)}</code></td>
          <td>${escapeHtml(s.device || "-")}</td>
          <td class="col-actions">
            ${testDropdownHtml("serial", s.port)}
            <button type="button" class="btn btn-ghost btn-sm" data-map-serial="serial:${escapeHtml(s.port)}">+ Map TCP</button>
          </td>
        </tr>`
      )
      .join("");

    wireDropdowns(tbody);
    tbody.querySelectorAll("[data-map-serial]").forEach((btn) => {
      btn.addEventListener("click", () => addMappingRow(btn.dataset.mapSerial));
    });
  }

  function buildPrinterSelectOptions(selectedValue, includeSerialPrefix = true) {
    const list = visiblePrinters();
    const opts = [`<option value="">-- Pilih Printer --</option>`];
    let matched = selectedValue === "";

    list.forEach((p) => {
      const sel = p.name === selectedValue ? " selected" : "";
      if (sel) matched = true;
      const suffix = p.is_virtual ? " [Virtual]" : (p.port ? ` (${p.port})` : "");
      opts.push(`<option value="${escapeHtml(p.name)}"${sel}>${escapeHtml(p.name)}${escapeHtml(suffix)}</option>`);
    });

    if (includeSerialPrefix && state.serialPorts.length) {
      state.serialPorts.forEach((s) => {
        const val = `serial:${s.port}`;
        const sel = val === selectedValue ? " selected" : "";
        if (sel) matched = true;
        opts.push(`<option value="${escapeHtml(val)}"${sel}>Serial/BT: ${escapeHtml(s.port)} ${s.device ? "(" + escapeHtml(s.device) + ")" : ""}</option>`);
      });
    }

    if (selectedValue && !matched) {
      opts.push(`<option value="${escapeHtml(selectedValue)}" selected>${escapeHtml(selectedValue)} (Tersimpan / Tidak Terdeteksi)</option>`);
    }
    return opts.join("");
  }

  function buildSerialSelectOptions(selectedValue) {
    const opts = [`<option value="">-- Pilih COM Port --</option>`];
    let matched = selectedValue === "";
    state.serialPorts.forEach((s) => {
      const sel = s.port === selectedValue ? " selected" : "";
      if (sel) matched = true;
      opts.push(`<option value="${escapeHtml(s.port)}"${sel}>${escapeHtml(s.port)}${s.device ? " (" + escapeHtml(s.device) + ")" : ""}</option>`);
    });
    if (selectedValue && !matched) {
      opts.push(`<option value="${escapeHtml(selectedValue)}" selected>${escapeHtml(selectedValue)} (Manual / Offline)</option>`);
    }
    return opts.join("");
  }

  function renderMappings() {
    if (!state.config) return;
    const tb = state.config.tcp_bridge;
    $("#cfg-tcp-enabled").checked = Boolean(tb.enabled);
    $("#cfg-tcp-bind").value = tb.bind || "0.0.0.0";
    $("#cfg-tcp-idle").value = tb.idle_timeout_ms || 2000;

    const statusByPort = new Map(state.tcpStatuses.map((s) => [s.port, s]));
    const tbody = $("#tbody-mappings");
    const mappings = tb.mappings || [];

    if (!mappings.length) {
      tbody.innerHTML = `<tr><td colspan="6" class="empty">Belum ada mapping port TCP. Klik "+ Tambah Port" atau "+ Map TCP" dari printer di atas.</td></tr>`;
      return;
    }

    tbody.innerHTML = mappings
      .map((m, idx) => {
        const live = statusByPort.get(Number(m.port));
        let statusHtml = `<span class="pill pill-neutral">Belum Disimpan</span>`;
        if (live) {
          if (live.listening) {
            statusHtml = `<span class="pill pill-green">Listening</span>`;
          } else if (live.error) {
            statusHtml = `<span class="pill pill-red" title="${escapeHtml(live.error)}">Error</span>`;
          } else {
            statusHtml = `<span class="pill pill-neutral">Nonaktif</span>`;
          }
        }
        return `
          <tr data-map-idx="${idx}">
            <td><input type="number" class="input input-sm map-port" min="1" max="65535" value="${Number(m.port) || 9100}" /></td>
            <td>
              <select class="input input-sm map-printer">
                ${buildPrinterSelectOptions(m.printer || "", true)}
              </select>
            </td>
            <td><input type="text" class="input input-sm map-label" value="${escapeHtml(m.label || "")}" placeholder="Mis. Loket Dot-Matrix" /></td>
            <td><input type="checkbox" class="map-enabled" ${m.enabled ? "checked" : ""} /></td>
            <td>${statusHtml}</td>
            <td><button type="button" class="btn btn-danger-outline btn-sm map-del">Hapus</button></td>
          </tr>`;
      })
      .join("");

    tbody.querySelectorAll(".map-del").forEach((btn, idx) => {
      btn.addEventListener("click", () => {
        syncMappingsFromDOM();
        state.config.tcp_bridge.mappings.splice(idx, 1);
        renderMappings();
      });
    });
  }

  function syncMappingsFromDOM() {
    const rows = $$("#tbody-mappings tr[data-map-idx]");
    state.config.tcp_bridge.enabled = $("#cfg-tcp-enabled").checked;
    state.config.tcp_bridge.bind = $("#cfg-tcp-bind").value.trim() || "0.0.0.0";
    state.config.tcp_bridge.idle_timeout_ms = Number($("#cfg-tcp-idle").value) || 2000;
    state.config.tcp_bridge.mappings = rows.map((tr) => ({
      port: Number(tr.querySelector(".map-port").value) || 9100,
      printer: tr.querySelector(".map-printer").value.trim(),
      label: tr.querySelector(".map-label").value.trim(),
      enabled: tr.querySelector(".map-enabled").checked,
    }));
  }

  function addMappingRow(printerName = "") {
    if (!state.config) return;
    syncMappingsFromDOM();
    const used = new Set((state.config.tcp_bridge.mappings || []).map((m) => Number(m.port)));
    let nextPort = 9100;
    while (used.has(nextPort)) nextPort++;
    state.config.tcp_bridge.mappings.push({
      port: nextPort,
      printer: printerName,
      label: "",
      enabled: true,
    });
    renderMappings();
    toast(`Port ${nextPort} ditambahkan. Pilih printer lalu klik "Simpan & Terapkan Mapping".`, "info");
  }

  // --- TAB 2: API PROFILES & SETTINGS ---
  function renderAPISettings() {
    if (!state.config) return;
    const profiles = state.config.http_api.profiles || [];
    const tbody = $("#tbody-profiles");

    tbody.innerHTML = profiles
      .map((p, idx) => {
        const tt = p.target_type || "spooler";
        let targetFieldHtml = "";
        if (tt === "spooler") {
          targetFieldHtml = `<select class="input input-sm prof-target">${buildPrinterSelectOptions(p.target || "", false)}</select>`;
        } else if (tt === "serial") {
          targetFieldHtml = `<select class="input input-sm prof-target">${buildSerialSelectOptions(p.target || "")}</select>`;
        } else {
          targetFieldHtml = `<input type="text" class="input input-sm prof-target" value="${escapeHtml(p.target || "")}" placeholder="Contoh: 192.168.1.12:9100" />`;
        }

        const isCore = p.alias === "default";
        return `
          <tr data-prof-idx="${idx}">
            <td><input type="text" class="input input-sm prof-alias" value="${escapeHtml(p.alias)}" ${isCore ? "readonly" : ""} placeholder="mis. label" /></td>
            <td>
              <select class="input input-sm prof-tt">
                <option value="spooler" ${tt === "spooler" ? "selected" : ""}>OS Spooler RAW</option>
                <option value="serial" ${tt === "serial" ? "selected" : ""}>Serial / BT COM</option>
                <option value="tcp" ${tt === "tcp" ? "selected" : ""}>LAN TCP Relay</option>
              </select>
            </td>
            <td>${targetFieldHtml}</td>
            <td>
              <select class="input input-sm prof-proto">
                <option value="RAW" ${p.protocol === "RAW" ? "selected" : ""}>RAW</option>
                <option value="ZPL" ${p.protocol === "ZPL" ? "selected" : ""}>ZPL</option>
                <option value="TSPL" ${p.protocol === "TSPL" ? "selected" : ""}>TSPL</option>
                <option value="ESCPOS" ${p.protocol === "ESCPOS" ? "selected" : ""}>ESC/POS</option>
                <option value="ESCP" ${p.protocol === "ESCP" ? "selected" : ""}>ESC/P</option>
              </select>
            </td>
            <td>
              <div class="inline-controls">
                <button type="button" class="btn btn-secondary btn-sm prof-test">Test</button>
                ${isCore ? "" : `<button type="button" class="btn btn-danger-outline btn-sm prof-del">Hapus</button>`}
              </div>
            </td>
          </tr>`;
      })
      .join("");

    tbody.querySelectorAll("tr[data-prof-idx]").forEach((tr, idx) => {
      tr.querySelector(".prof-tt").addEventListener("change", () => {
        syncProfilesFromDOM();
        state.config.http_api.profiles[idx].target = "";
        renderAPISettings();
      });
      const delBtn = tr.querySelector(".prof-del");
      if (delBtn) {
        delBtn.addEventListener("click", () => {
          syncProfilesFromDOM();
          state.config.http_api.profiles.splice(idx, 1);
          renderAPISettings();
        });
      }
      tr.querySelector(".prof-test").addEventListener("click", () => {
        syncProfilesFromDOM();
        const prof = state.config.http_api.profiles[idx];
        if (!prof.target) {
          toast(`Pilih target printer dulu untuk alias "${prof.alias}".`, "err");
          return;
        }
        runTestPrint(prof.target_type, prof.target, prof.protocol || "RAW");
      });
    });

    $("#cfg-http-bind").value = state.config.http_api.bind || "127.0.0.1";
    $("#cfg-http-port").value = state.config.http_api.port || 9191;
    $("#cfg-http-apikey").value = state.config.http_api.api_key || "";

    const origins = state.config.http_api.cors_allowed_origins || [];
    const modeBadge = $("#cors-mode-badge");
    if (!origins.length) {
      modeBadge.className = "pill pill-green";
      modeBadge.textContent = "Mode Bebas (Semua Origin Cetak)";
    } else {
      modeBadge.className = "pill pill-blue";
      modeBadge.textContent = `Dibatasi (${origins.length} Origin)`;
    }

    const tbodyOrigins = $("#tbody-origins");
    if (!origins.length) {
      tbodyOrigins.innerHTML = `<tr><td colspan="2" class="empty">Kosong — semua domain Web LIS diizinkan mengirim cetak (tanpa perlu setup CORS).</td></tr>`;
    } else {
      tbodyOrigins.innerHTML = origins
        .map(
          (val, idx) => `
          <tr>
            <td><code>${escapeHtml(val)}</code></td>
            <td><button type="button" class="btn btn-danger-outline btn-sm" data-del-origin="${idx}">Hapus</button></td>
          </tr>`
        )
        .join("");

      tbodyOrigins.querySelectorAll("[data-del-origin]").forEach((btn) => {
        btn.addEventListener("click", () => {
          state.config.http_api.cors_allowed_origins.splice(Number(btn.dataset.delOrigin), 1);
          renderAPISettings();
        });
      });
    }
  }

  function syncProfilesFromDOM() {
    const rows = $$("#tbody-profiles tr[data-prof-idx]");
    state.config.http_api.profiles = rows.map((tr) => ({
      alias: tr.querySelector(".prof-alias").value.trim().toLowerCase(),
      target_type: tr.querySelector(".prof-tt").value,
      target: tr.querySelector(".prof-target").value.trim(),
      protocol: tr.querySelector(".prof-proto").value,
    }));
  }

  function updateTesterDatalist() {
    const tt = $("#api-target-type").value;
    const dl = $("#datalist-targets");
    if (tt === "profile") {
      const profiles = state.config?.http_api?.profiles || [];
      dl.innerHTML = profiles
        .map((p) => `<option value="${escapeHtml(p.alias)}">${escapeHtml(p.alias)}${p.target ? " -> " + escapeHtml(p.target) : " (belum diatur)"}</option>`)
        .join("");
      if (!$("#api-target").value) {
        $("#api-target").value = "label";
      }
    } else if (tt === "spooler") {
      dl.innerHTML = visiblePrinters().map((p) => `<option value="${escapeHtml(p.name)}"></option>`).join("");
    } else if (tt === "serial") {
      dl.innerHTML = state.serialPorts.map((s) => `<option value="${escapeHtml(s.port)}"></option>`).join("");
    } else {
      dl.innerHTML = `<option value="192.168.1.10:9100"></option>`;
    }
  }

  function renderSnippet() {
    const port = state.config?.http_api?.port || 9191;
    const apiKey = state.config?.http_api?.api_key || "";
    const keyHeader = apiKey ? `\n    "X-API-Key": "${apiKey}",` : "";

    $("#lis-snippet").textContent = `// Panggil langsung dari Web LIS di balik Cloudflare HTTPS (tanpa QZ Tray)
// Gunakan alias profil ("label", "struk", "dokumen", atau kosong = "default")
// agar kode Web LIS sama di semua PC walau nama printer Windows berbeda!
async function cetakLabelLIS(zplText) {
  const res = await fetch("http://127.0.0.1:${port}/api/print/raw", {
    method: "POST",
    headers: {
      "Content-Type": "application/json",${keyHeader}
    },
    body: JSON.stringify({
      target: "label",     // Alias dari Tab Pengaturan API (atau nama printer langsung)
      protocol: "ZPL",     // "ZPL" | "TSPL" | "ESCPOS" | "ESCP" | "RAW"
      encoding: "text",    // "text" | "base64" | "hex"
      copies: 1,
      data: zplText,
    }),
  });
  const json = await res.json();
  if (!res.ok || !json.ok) throw new Error(json.error || "Gagal cetak");
  return json.result;
}`;
  }

  // --- Actions ---
  async function saveConfig() {
    if (!state.config) return;
    syncMappingsFromDOM();
    syncProfilesFromDOM();
    state.config.http_api.bind = $("#cfg-http-bind").value;
    state.config.http_api.port = Number($("#cfg-http-port").value) || 9191;
    state.config.http_api.api_key = $("#cfg-http-apikey").value.trim();

    try {
      const res = await api("/api/config", {
        method: "PUT",
        body: JSON.stringify(state.config),
      });
      state.config = res.config;
      state.tcpStatuses = res.tcp_mappings || [];
      toast(res.message || "Konfigurasi disimpan.", "ok");
      if (res.need_app_restart) {
        toast("Bind/Port HTTP API berubah — restart aplikasi dari System Tray agar aktif.", "info");
      }
      await loadAll();
    } catch (err) {
      toast(`Gagal menyimpan konfigurasi: ${err.message}`, "err");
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

  // --- Wire Events ---
  function initEvents() {
    $("#btn-refresh-all").addEventListener("click", () => {
      loadAll();
      toast("Daftar printer & status diperbarui.", "info");
    });
    $("#btn-restart-bridge").addEventListener("click", restartBridge);

    $("#chk-show-virtual").addEventListener("change", (e) => {
      state.showVirtual = e.target.checked;
      renderPrinters();
      renderMappings();
      renderAPISettings();
      updateTesterDatalist();
    });

    $("#btn-add-mapping").addEventListener("click", () => addMappingRow(""));
    $("#btn-save-mappings").addEventListener("click", saveConfig);
    $("#btn-save-api").addEventListener("click", saveConfig);

    $("#btn-add-profile").addEventListener("click", () => {
      if (!state.config) return;
      syncProfilesFromDOM();
      state.config.http_api.profiles.push({
        alias: `printer${state.config.http_api.profiles.length + 1}`,
        target_type: "spooler",
        target: "",
        protocol: "RAW",
      });
      renderAPISettings();
    });

    $("#btn-add-origin").addEventListener("click", () => {
      const inp = $("#input-new-origin");
      const val = inp.value.trim().replace(/\/+$/, "");
      if (!val || !state.config) return;
      if (!state.config.http_api.cors_allowed_origins.includes(val)) {
        state.config.http_api.cors_allowed_origins.push(val);
        renderAPISettings();
      }
      inp.value = "";
    });
    $("#input-new-origin").addEventListener("keydown", (e) => {
      if (e.key === "Enter") {
        e.preventDefault();
        $("#btn-add-origin").click();
      }
    });

    // Version Scanner Modal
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
        out.textContent = `Sukses: ${res.result.bytes} byte terkirim ke ${res.result.target} (${res.result.duration_ms} ms).`;
        toast("Payload berhasil dikirim ke printer.", "ok");
        loadAll();
      } catch (err) {
        out.textContent = `Gagal: ${err.message}`;
        toast(`Gagal kirim cetak: ${err.message}`, "err");
      }
    });

    $("#btn-copy-snippet").addEventListener("click", async () => {
      try {
        await navigator.clipboard.writeText($("#lis-snippet").textContent);
        toast("Contoh kode JavaScript disalin ke clipboard.", "ok");
      } catch (_) {
        toast("Gagal menyalin otomatis, silakan blok & salin manual.", "err");
      }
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

    setInterval(() => {
      if (state.activeTab === "logs" && $("#chk-autolog").checked) {
        loadLogs();
      }
    }, 3000);
  }

  initTabs();
  initEvents();
  loadAll();
})();
