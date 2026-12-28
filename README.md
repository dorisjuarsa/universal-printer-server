# Universal Printer Server

Aplikasi portabel ringan (`UniversalPrinterServer.exe`, **Go + Embedded Web UI + System Tray**, tanpa .NET & tanpa Java) untuk menangani seluruh kebutuhan cetak kantor dan Web LIS/SIMRS:

### Unduh Langsung (Windows 64-bit — `v1.1.0`)
- **Installer 1-Klik Hybrid — Rekomendasi (Online/Offline, Auto-Firewall, Auto-Start All Users ke `C:\UniversalPrinterServer\`):** [Download UniversalPrinterServer-Setup.exe](https://github.com/dorisjuarsa/universal-printer-server/raw/main/dist/UniversalPrinterServer-Setup.exe)
- **Portable `.exe` tunggal (7.9 MB):** [Download UniversalPrinterServer.exe](https://github.com/dorisjuarsa/universal-printer-server/raw/main/dist/UniversalPrinterServer.exe)
- **Paket ZIP lengkap (3.4 MB — termasuk config & README):** [Download UniversalPrinterServer-v1.1.0-windows-amd64.zip](https://github.com/dorisjuarsa/universal-printer-server/raw/main/dist/UniversalPrinterServer-v1.1.0-windows-amd64.zip)
- **Halaman Rilis GitHub:** [Releases](https://github.com/dorisjuarsa/universal-printer-server/releases)

---

1. **Sharing Printer Antar-PC Kantor Tanpa SMB 445 (RAW TCP `9100+`):**
   - Membuka port RAW TCP `9100`, `9101`, `9102`, ... (1 printer fisik = 1 port TCP) untuk printer USB **Dot-Matrix** (Epson LX-310, dll.), **Laser**, dan **Inkjet**.
   - Bebas error Windows File & Printer Sharing (`0x0000011b` / `0x00000709`), dilengkapi antrean mutex per printer agar cetak bersamaan tidak tumpang tindih. Pembatasan akses LAN ditangani langsung oleh Windows Firewall OS.
2. **Local HTTP JSON Print API (`http://127.0.0.1:9191`) — Pengganti QZ Tray untuk Web LIS di Balik Cloudflare (`HTTPS`):**
   - Mendukung header **CORS** (default zero-config: bebas cetak dari semua domain Web LIS, dengan proteksi ubah konfigurasi khusus dashboard lokal) & **Private Network Access (`Access-Control-Allow-Private-Network: true`)** + preflight `OPTIONS 204`.
   - **Profil / Alias Printer API (`default`, `label`, `struk`, `dokumen`):** Kode Web LIS di semua PC cukup mengirim `"target": "label"` (atau kosong untuk `default`), dan aplikasi lokal otomatis mengarahkan ke printer fisik yang terpasang di masing-masing PC!
   - Mendukung semua protokol (**ZPL / Emulasi ZPL, TSPL / EPL, ESC/POS, ESC/P, PCL, RAW**) ke printer lokal:
     - `spooler`: OS Spooler RAW (`winspool.drv` di Windows, CUPS `lp -o raw` di Linux)
     - `serial`: Port Bluetooth / USB-Serial COM (`COM4`, dll.)
3. **Smart Screen Dashboard (1 Daftar Printer + Accordion):**
   - Tampilan **IP LAN Komputer** langsung di header atas (klik untuk salin) + alamat `IP:Port` siap pakai pada tiap printer yang di-share.
   - 1 daftar utama berisi seluruh printer fisik & Bluetooth COM (printer virtual seperti `OneNote`, `Microsoft Print to PDF`, `XPS`, `Fax` disembunyikan default + toggle opsional). Klik baris printer untuk membuka accordion pengaturan **Sharing TCP `9100+`** dan **Alias API Web LIS** sekaligus.
   - **Version Scanner** di header atas (cek pembaruan non-blocking timeout 3 detik ke `version.json` GitHub).

---

## Cara Penggunaan (Windows)

1. **Cara Termudah (Installer):** Klik ganda `UniversalPrinterServer-Setup.exe` → otomatis memasang ke `C:\UniversalPrinterServer\`, membuat shortcut Desktop & Start Menu, dan menjalankannya di System Tray. Untuk update ke versi baru, cukup jalankan `Setup.exe` versi baru — aplikasi lama otomatis ditutup & ditimpa tanpa menghapus `config.local.json`.
2. *(Alternatif Portable)* Ekstrak paket `UniversalPrinterServer-v1.1.0-windows-amd64.zip` ke folder pilihan Anda lalu jalankan `UniversalPrinterServer.exe`.
3. Klik ikon **Universal Printer Server** di System Tray → pilih **`Buka Dashboard (http://127.0.0.1:9191)`** (atau klik ganda ikon tray).
4. Pada daftar printer utama, klik baris printer mana saja untuk membuka **Accordion** pengaturan:
   - **Sharing Kantor (TCP `9100+`):** Centang *Aktifkan*, cek port (`9100`, `9101`, ...), lalu salin alamat `IP:Port` untuk PC lain.
   - **Web LIS / HTTP API:** Pilih alias (`default`, `label`, `struk`, `dokumen`, atau custom) dan klik **Salin Contoh JS**.
   - Klik **Simpan Perubahan** — otomatis tersimpan ke `config.local.json`.

> **Koneksi Cepat PC Client Windows (1-Klik via Portal LAN):**
> Cukup buka **`http://<IP_PC_SERVER>:9191`** dari browser PC kawan → klik **Download Connect (.bat)** atau **Salin PowerShell** → driver otomatis ditarik dari Server, Standard TCP/IP Port (`SNMP=Off`) & `Bidirectional=Off` langsung terpasang otomatis tanpa SMB 445!

---

## Ringkasan HTTP JSON Print API

Default endpoint: `http://127.0.0.1:9191`

| Method & Path | Fungsi |
|---|---|
| `GET /api/health` | Status server, versi, uptime, daftar port TCP aktif, statistik cetak |
| `GET /api/version` / `POST /api/version/check` | Status Version Scanner & cek ulang pembaruan dari GitHub |
| `GET /api/printers` | Daftar printer OS (dengan flag `is_virtual`), COM port, mapping TCP `9100+`, & profil API |
| `POST /api/print/raw` | Kirim payload cetak all-protocol (`text`, `base64`, `hex`) lewat alias profil / `spooler` / `serial` / `tcp` |
| `POST /api/print/test` | Kirim test print aman (`RAW`, `ZPL`, atau `ESCPOS`) |
| `POST /api/bridge/restart` | Restart listener TCP `9100+` & deteksi ulang daftar printer USB/Bluetooth |
| `GET/PUT /api/config` | Baca / simpan konfigurasi lokal ke `config.local.json` (`PUT` khusus Dashboard lokal) |
| `GET/DELETE /api/logs` | Baca / bersihkan tampilan audit log real-time |

### Contoh Request dari Web LIS (Cloudflare HTTPS)

```js
const res = await fetch("http://127.0.0.1:9191/api/print/raw", {
  method: "POST",
  headers: { "Content-Type": "application/json" },
  body: JSON.stringify({
    target: "label",     // Alias dari Tab Pengaturan API (atau nama printer langsung)
    protocol: "ZPL",     // "ZPL" | "TSPL" | "ESCPOS" | "ESCP" | "RAW"
    encoding: "text",    // "text" | "base64" | "hex"
    copies: 1,
    data: "^XA^FO40,30^BCN,70,Y,N,N^FDLAB-20260001^FS^XZ"
  })
});
```

---

## Build dari Source (Ubuntu / Linux → Windows `.exe`)

```bash
chmod +x build.sh
./build.sh
```

Hasil build tersedia di folder `dist/`:
- `dist/UniversalPrinterServer-Setup.exe` (Offline GUI Installer — install & auto-replace ke `C:\UniversalPrinterServer\`)
- `dist/UniversalPrinterServer.exe` (single binary Windows 64-bit, `CGO_ENABLED=0`, `-H=windowsgui`)
- `dist/UniversalPrinterServer-v1.1.0-windows-amd64.zip`

Menjalankan seluruh unit & integration test:

```bash
go test -race -v ./...
```
