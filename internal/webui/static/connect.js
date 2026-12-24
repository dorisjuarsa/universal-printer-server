(() => {
  const $ = (sel) => document.querySelector(sel);

  function toast(msg, type = "info") {
    const el = document.createElement("div");
    el.className = `toast ${type}`;
    el.textContent = msg;
    $("#toast-container").appendChild(el);
    setTimeout(() => el.remove(), 4000);
  }

  function escapeHtml(str) {
    return String(str ?? "")
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;");
  }

  async function copyText(text, msg) {
    try {
      await navigator.clipboard.writeText(text);
      toast(msg || "Disalin ke clipboard.", "ok");
    } catch (_) {
      prompt("Salin perintah berikut:", text);
    }
  }

  async function loadPrinters() {
    const listEl = $("#portal-printer-list");
    try {
      const res = await fetch("/connect/printers");
      const data = await res.json();
      if (!res.ok || !data.ok) {
        throw new Error(data.error || `HTTP ${res.status}`);
      }

      $("#portal-server-ip").textContent = `Server: ${data.server_ip}`;
      const printers = data.printers || [];
      if (!printers.length) {
        listEl.innerHTML = `<div class="empty-box">Belum ada printer yang diaktifkan untuk Sharing TCP 9100+ di PC Server ini.</div>`;
        return;
      }

      listEl.innerHTML = printers
        .map(
          (p) => `
          <div class="printer-acc">
            <div class="printer-row" style="cursor:default;">
              <div class="printer-row-left">
                <div>
                  <div class="printer-name">
                    <span>${escapeHtml(p.display_name)}</span>
                    <span class="pill pill-green">TCP :${p.port} Aktif</span>
                  </div>
                  <div class="printer-sub">
                    Driver: <code>${escapeHtml(p.driver)}</code> • Alamat: <code>${escapeHtml(p.server_ip)}:${p.port}</code>
                  </div>
                </div>
              </div>
              <div class="printer-row-actions">
                <a class="btn btn-primary btn-sm" href="${escapeHtml(p.bat_url)}">Download Connect (.bat)</a>
                <button type="button" class="btn btn-secondary btn-sm" data-copy-ps="${escapeHtml(p.one_liner_ps)}">Salin PowerShell</button>
              </div>
            </div>
          </div>`
        )
        .join("");

      listEl.querySelectorAll("[data-copy-ps]").forEach((btn) => {
        btn.addEventListener("click", () => {
          copyText(btn.dataset.copyPs, "Perintah PowerShell disalin! Paste di PowerShell (Run as Administrator).");
        });
      });
    } catch (err) {
      listEl.innerHTML = `<div class="empty-box" style="color:var(--danger);">Gagal memuat daftar printer: ${escapeHtml(err.message)}</div>`;
    }
  }

  $("#btn-portal-refresh").addEventListener("click", () => {
    loadPrinters();
    toast("Daftar printer diperbarui.", "info");
  });

  loadPrinters();
})();
