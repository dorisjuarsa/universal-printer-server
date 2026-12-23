# Universal Printer Server

Aplikasi portabel ringan (`UniversalPrinterServer.exe`, **Go + Embedded Web UI + System Tray**, tanpa .NET & tanpa Java) untuk menangani seluruh kebutuhan cetak kantor dan Web LIS/SIMRS:

1. **Sharing Printer Antar-PC Kantor Tanpa SMB 445 (RAW TCP `9100+`):**
   - Membuka port RAW TCP `9100`, `9101`, `9102`, ... khusus jaringan LAN (dengan Whitelist IP/CIDR) untuk printer USB **Dot-Matrix** (Epson LX-310, dll.), **Laser**, dan **Inkjet**.
   - Bebas error Windows File & Printer Sharing (`0x0000011b` / `0x00000709`), dilengkapi antrean mutex per printer agar cetak bersamaan tidak tumpang tindih.
2. **Local HTTP JSON Print API (`http://127.0.0.1:9191`) — Pengganti QZ Tray untuk Web LIS di Balik Cloudflare (`HTTPS`):**
   - Mendukung header **CORS** & **Private Network Access (`Access-Control-Allow-Private-Network: true`)** + preflight `OPTIONS 204` sehingga situs `https://lis.domain.com` di Chrome/Edge dapat mencetak *silent* (< 0.5 detik, tanpa dialog print browser & tanpa Mixed Content error).
   - Mendukung semua protokol (**ZPL / Emulasi ZPL, TSPL / EPL, ESC/POS, ESC/P, PCL, RAW**) ke 3 jalur output:
     - `spooler`: OS Spooler RAW (`winspool.drv` di Windows, CUPS `lp -o raw` di Linux)
     - `serial`: Port Bluetooth / USB-Serial COM (`COM4`, dll.)
     - `tcp`: **LAN Relay** (browser tetap panggil `http://127.0.0.1:9191`, aplikasi meneruskan via TCP `9100` ke PC/printer lain di LAN!)

---

## Cara Penggunaan (Windows)

1. Ekstrak paket `UniversalPrinterServer-v1.0.0-windows-amd64.zip` ke folder aplikasi (misalnya `C:\Program Files\UniversalPrinterServer\`).
2. Jalankan `UniversalPrinterServer.exe` — aplikasi langsung berjalan senyap di **System Tray** (pojok kanan bawah dekat jam, tanpa jendela CMD hitam).
3. Klik ikon **Universal Printer Server** di System Tray → pilih **`Buka Dashboard (http://127.0.0.1:9191)`** (atau klik ganda ikon tray).
4. Atur:
   - **Tab Printer & TCP 9100+:** Pilih printer lokal → klik **`+ Map TCP`** → **`Simpan & Terapkan Mapping`**.
   - **Tab Akses LAN & Web LIS (CORS):** Tambahkan subnet LAN (mis. `192.168.1.0/24`) dan domain Web LIS Cloudflare (mis. `https://lis.domain.com`) melalui tabel 1 kolom.
   - Semua pengaturan lokal otomatis tersimpan ke `config.local.json` (terpisah dari `config.json`).

> **Tips PC Client Windows (Cetak Kantor via TCP 9100+):**
> Pada *Printer Properties → Ports → Add Port → Standard TCP/IP Port*, masukkan IP PC server dan port `9100` (Protocol: **Raw**). Nonaktifkan **SNMP Status Enabled** dan **Enable Bidirectional Support** agar cetak Dot-Matrix/Laser stabil.

---

## Ringkasan HTTP JSON Print API

Default endpoint: `http://127.0.0.1:9191`

| Method & Path | Fungsi |
|---|---|
| `GET /api/health` | Status server, versi, uptime, daftar port TCP aktif, statistik cetak |
| `GET /api/printers` | Daftar printer OS, COM port Bluetooth/Serial, dan status mapping TCP `9100+` |
| `POST /api/print/raw` | Kirim payload cetak all-protocol (`text`, `base64`, `hex`) ke `spooler`, `serial`, atau `tcp` |
| `POST /api/print/test` | Kirim test print aman (`RAW`, `ZPL`, atau `ESCPOS`) |
| `POST /api/bridge/restart` | Restart listener TCP `9100+` & deteksi ulang daftar printer USB/Bluetooth |
| `GET/PUT /api/config` | Baca / simpan konfigurasi lokal ke `config.local.json` |
| `GET/DELETE /api/logs` | Baca / bersihkan tampilan audit log real-time |

### Contoh Request dari Web LIS (Cloudflare HTTPS)

```js
const res = await fetch("http://127.0.0.1:9191/api/print/raw", {
  method: "POST",
  headers: { "Content-Type": "application/json" },
  body: JSON.stringify({
    target_type: "spooler", // "spooler" | "serial" | "tcp"
    target: "Zebra ZD220 (USB)",
    protocol: "ZPL",
    encoding: "text",       // "text" | "base64" | "hex"
    copies: 1,
    data: "^XA^FO40,30^BCN,70,Y,N,N^FDLAB-20260001^FS^XZ"
  })
});
```

---

## Build dari Source (Ubuntu / Linux → Windows `.exe`)

Pastikan Go 1.24+ dan `zip` terpasang, lalu jalankan:

```bash
chmod +x build.sh
./build.sh v1.0.0
```

Hasil build tersedia di folder `dist/`:
- `dist/UniversalPrinterServer.exe` (single binary Windows 64-bit, `CGO_ENABLED=0`, `-H=windowsgui`)
- `dist/UniversalPrinterServer-v1.0.0-windows-amd64.zip`

Menjalankan unit & integration test:

```bash
go test -v ./...
```
