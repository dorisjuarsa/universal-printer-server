(() => {
  const state = {
    health: null,
    printers: [],
    serialPorts: [],
    tcpStatuses: [],
    config: null,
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
      const [health, printersRes, cfgRes] = await Promise.all([
        api("/api/health"),
        api("/api/printers"),
        api("/api/config"),
      ]);
      state.health = health;
      state.printers = printersRes.printers || [];
      state.serialPorts = printersRes.serial_ports || [];
      state.tcpStatuses = printersRes.tcp_mappings || [];
      state.config = cfgRes.config;

      renderHealth();
      renderPrinters();
      renderSerialPorts();
      renderMappings();
      renderSecurity();
      renderTargetDatalists();
      renderSnippet();
    } catch (err) {
      toast(`Gagal memuat status server: ${err.message}`, "err");
      const st = $("#stat-status");
      st.textContent = "Offline";
      st.className = "dot-status offline";
    }
  }

  function renderHealth() {
    const h = state.health;
    if (!h) return;
    $("#badge-version").textContent = `v${h.version}`;
    $("#badge-os").textContent = `${h.os}/${h.arch}`;
    const st = $("#stat-status");
    st.textContent = "Online";
    st.className = "dot-status online";
    $("#stat-api-addr").textContent = `${h.api_address} • Uptime ${formatUptime(h.uptime_seconds)}`;

    const ports = h.active_tcp_ports || [];
    $("#stat-tcp-count").textContent = `${ports.length} Port`;
    $("#stat-tcp-ports").textContent = ports.length ? `Port ${ports.join(", ")}` : "Belum ada port TCP aktif";

    $("#stat-printers-count").textContent = `${state.printers.length} Printer`;
    $("#stat-serial-count").textContent = `${state.serialPorts.length} Serial / Bluetooth COM`;

    $("#stat-jobs-ok").textContent = `${h.stats?.print_ok ?? 0} Sukses`;
    $("#stat-jobs-err").textContent = `${h.stats?.print_error ?? 0} Gagal / Diblokir`;
  }

  function renderPrinters() {
    const tbody = $("#tbody-printers");
    if (!state.printers.length) {
      tbody.innerHTML = `<tr><td colspan="4" class="empty">Tidak ada printer lokal terdeteksi oleh OS. Pastikan driver printer sudah terpasang.</td></tr>`;
      return;
    }
    tbody.innerHTML = state.printers
      .map((p) => {
        const badgeClass = p.online ? "pill-green" : "pill-amber";
        const defBadge = p.is_default ? ` <span class="pill pill-blue">Default</span>` : "";
        return `
          <tr>
            <td>
              <strong>${escapeHtml(p.name)}</strong>${defBadge}
              ${p.driver ? `<div class="muted">${escapeHtml(p.driver)}</div>` : ""}
            </td>
            <td><code>${escapeHtml(p.port || "-")}</code></td>
            <td><span class="pill ${badgeClass}">${escapeHtml(p.status || "Unknown")}</span></td>
            <td class="col-actions">
              <button type="button" class="btn btn-secondary btn-sm" data-test-printer="${escapeHtml(p.name)}">Test Print</button>
              <button type="button" class="btn btn-ghost btn-sm" data-map-printer="${escapeHtml(p.name)}">+ Map TCP</button>
            </td>
          </tr>`;
      })
      .join("");

    tbody.querySelectorAll("[data-test-printer]").forEach((btn) => {
      btn.addEventListener("click", () => runTestPrint("spooler", btn.dataset.testPrinter));
    });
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
            <button type="button" class="btn btn-secondary btn-sm" data-test-serial="${escapeHtml(s.port)}">Test Print</button>
            <button type="button" class="btn btn-ghost btn-sm" data-map-serial="serial:${escapeHtml(s.port)}">+ Map TCP</button>
          </td>
        </tr>`
      )
      .join("");

    tbody.querySelectorAll("[data-test-serial]").forEach((btn) => {
      btn.addEventListener("click", () => runTestPrint("serial", btn.dataset.testSerial));
    });
    tbody.querySelectorAll("[data-map-serial]").forEach((btn) => {
      btn.addEventListener("click", () => addMappingRow(btn.dataset.mapSerial));
    });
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
            <td><input type="text" class="input input-sm map-printer" list="datalist-printers" value="${escapeHtml(m.printer)}" placeholder="Nama printer atau serial:COM4" /></td>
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
    toast(`Port ${nextPort} ditambahkan. Klik "Simpan & Terapkan Mapping" untuk mengaktifkan.`, "info");
  }

  // --- Security (1-Column Tables for IP LAN & CORS Origins) ---
  function renderSecurity() {
    if (!state.config) return;
    renderSingleColumnTable("#tbody-ips", state.config.tcp_bridge.allowed_ips || [], (idx) => {
      state.config.tcp_bridge.allowed_ips.splice(idx, 1);
      renderSecurity();
    });
    renderSingleColumnTable("#tbody-origins", state.config.http_api.cors_allowed_origins || [], (idx) => {
      state.config.http_api.cors_allowed_origins.splice(idx, 1);
      renderSecurity();
    });

    $("#cfg-http-bind").value = state.config.http_api.bind || "127.0.0.1";
    $("#cfg-http-port").value = state.config.http_api.port || 9191;
    $("#cfg-http-apikey").value = state.config.http_api.api_key || "";
  }

  function renderSingleColumnTable(tbodySel, items, onDelete) {
    const tbody = $(tbodySel);
    if (!items.length) {
      tbody.innerHTML = `<tr><td colspan="2" class="empty">Daftar kosong.</td></tr>`;
      return;
    }
    tbody.innerHTML = items
      .map(
        (val, idx) => `
        <tr>
          <td><code>${escapeHtml(val)}</code></td>
          <td><button type="button" class="btn btn-danger-outline btn-sm" data-del-idx="${idx}">Hapus</button></td>
        </tr>`
      )
      .join("");

    tbody.querySelectorAll("[data-del-idx]").forEach((btn) => {
      btn.addEventListener("click", () => onDelete(Number(btn.dataset.delIdx)));
    });
  }

  function renderTargetDatalists() {
    const dlPrinters = $("#datalist-printers");
    const items = [
      ...state.printers.map((p) => p.name),
      ...state.serialPorts.map((s) => `serial:${s.port}`),
    ];
    dlPrinters.innerHTML = items.map((v) => `<option value="${escapeHtml(v)}"></option>`).join("");

    updateTesterDatalist();
  }

  function updateTesterDatalist() {
    const tt = $("#api-target-type").value;
    const dl = $("#datalist-targets");
    if (tt === "spooler") {
      dl.innerHTML = state.printers.map((p) => `<option value="${escapeHtml(p.name)}"></option>`).join("");
      if (!$("#api-target").value && state.printers.length) {
        $("#api-target").value = state.printers[0].name;
      }
    } else if (tt === "serial") {
      dl.innerHTML = state.serialPorts.map((s) => `<option value="${escapeHtml(s.port)}"></option>`).join("");
    } else {
      dl.innerHTML = `<option value="192.168.1.10:9100"></option>`;
    }
  }

  function renderSnippet() {
    const port = state.config?.http_api?.port || 9191;
    const apiKey = state.config?.http_api?.api_key || "";
    const target = state.printers[0]?.name || "Zebra ZD220 (USB)";
    const keyHeader = apiKey ? `\n    "X-API-Key": "${apiKey}",` : "";

    $("#lis-snippet").textContent = `// Panggil langsung dari Web LIS di balik Cloudflare HTTPS (tanpa QZ Tray)
async function cetakLabelLIS(zplText) {
  const res = await fetch("http://127.0.0.1:${port}/api/print/raw", {
    method: "POST",
    headers: {
      "Content-Type": "application/json",${keyHeader}
    },
    body: JSON.stringify({
      target_type: "spooler", // "spooler" | "serial" | "tcp" (LAN Relay)
      target: ${JSON.stringify(target)},
      protocol: "ZPL",        // "ZPL" | "TSPL" | "ESCPOS" | "ESCP" | "RAW"
      encoding: "text",       // "text" | "base64" | "hex"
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

  async function runTestPrint(targetType, target) {
    const testType = $("#quick-test-type").value;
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
    } catch (_) {
      // Ignore transient polling errors
    }
  }

  // --- Wire Events ---
  function initEvents() {
    $("#btn-refresh-all").addEventListener("click", () => {
      loadAll();
      toast("Daftar printer & status diperbarui.", "info");
    });
    $("#btn-restart-bridge").addEventListener("click", restartBridge);
    $("#btn-add-mapping").addEventListener("click", () => addMappingRow(""));
    $("#btn-save-mappings").addEventListener("click", saveConfig);
    $("#btn-save-security").addEventListener("click", saveConfig);

    $("#btn-add-ip").addEventListener("click", () => {
      const inp = $("#input-new-ip");
      const val = inp.value.trim();
      if (!val || !state.config) return;
      if (!state.config.tcp_bridge.allowed_ips.includes(val)) {
        state.config.tcp_bridge.allowed_ips.push(val);
        renderSecurity();
      }
      inp.value = "";
    });
    $("#input-new-ip").addEventListener("keydown", (e) => {
      if (e.key === "Enter") {
        e.preventDefault();
        $("#btn-add-ip").click();
      }
    });

    $("#btn-add-origin").addEventListener("click", () => {
      const inp = $("#input-new-origin");
      const val = inp.value.trim().replace(/\/+$/, "");
      if (!val || !state.config) return;
      if (!state.config.http_api.cors_allowed_origins.includes(val)) {
        state.config.http_api.cors_allowed_origins.push(val);
        renderSecurity();
      }
      inp.value = "";
    });
    $("#input-new-origin").addEventListener("keydown", (e) => {
      if (e.key === "Enter") {
        e.preventDefault();
        $("#btn-add-origin").click();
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
          // ESC @ + "TEST STRUK ESC/POS\n\n\n" + GS V 66 0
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
