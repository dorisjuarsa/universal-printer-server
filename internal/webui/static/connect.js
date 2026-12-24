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
          <div class="printer-acc" data-bat-base="${escapeHtml(p.bat_url)}" data-ps-base="${escapeHtml(p.ps1_url)}">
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
                  <div class="inline-controls" style="margin-top:8px;">
                    <label style="font-size:12px;color:var(--muted);font-weight:600;">Nama di PC ini:</label>
                    <input type="text" class="input input-sm portal-custom-name" style="width:240px;" value="${escapeHtml(p.display_name)}" placeholder="Nama printer baru di PC ini" />
                  </div>
                </div>
              </div>
              <div class="printer-row-actions">
                <a class="btn btn-primary btn-sm portal-bat-link" href="${escapeHtml(p.bat_url)}">Download Connect (.bat)</a>
                <button type="button" class="btn btn-secondary btn-sm portal-copy-ps">Salin PowerShell</button>
              </div>
            </div>
          </div>`
        )
        .join("");

      listEl.querySelectorAll(".printer-acc").forEach((card) => {
        const batBase = card.dataset.batBase;
        const psBase = card.dataset.psBase;
        const nameInput = card.querySelector(".portal-custom-name");
        const batLink = card.querySelector(".portal-bat-link");
        const copyBtn = card.querySelector(".portal-copy-ps");

        const buildURLs = () => {
          const nm = nameInput.value.trim();
          const qs = nm ? `?name=${encodeURIComponent(nm)}` : "";
          batLink.href = batBase + qs;
          return psBase + qs;
        };

        nameInput.addEventListener("input", buildURLs);
        buildURLs();

        copyBtn.addEventListener("click", () => {
          const psUrl = buildURLs();
          copyText(`irm '${psUrl}' | iex`, "Perintah PowerShell disalin! Paste di PowerShell (Run as Administrator).");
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
