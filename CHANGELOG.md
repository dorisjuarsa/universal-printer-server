# Catatan Rilis (Changelog)

Semua perubahan penting pada **Universal Printer Server** dicatat di dokumen ini.

## [v1.1.0] - 2026-12-28

### Ditambahkan & Ditingkatkan
- **Auto-Firewall di `UniversalPrinterServer-Setup.exe`:** Saat instalasi/update (jika rule belum ada), installer otomatis menawarkan membuka **Windows Firewall** untuk port **`9191`** (Portal Kawan) dan **`9100–9110`** (Sharing Printer TCP) tanpa perlu menjalankan PowerShell secara manual.
- **Auto-Start All Users (`Service` & `Operator`):** Jika `Setup.exe` dijalankan sebagai Administrator, shortcut Desktop, Start Menu, dan **Startup** otomatis dipasang untuk **semua akun Windows** (`C:\ProgramData\...\StartUp\`) sehingga aplikasi langsung berjalan baik saat login `Service` maupun `Operator`.
- **Hot-Rebind HTTP Server Tanpa Restart Manual:** Mengubah **HTTP Bind Address** (`127.0.0.1` ↔ `0.0.0.0`) atau **Port HTTP API** di *Pengaturan Lanjutan* kini langsung diterapkan otomatis secara *live* tanpa perlu menutup dan membuka ulang `.exe`.

## [v1.0.8] - 2026-12-24

### Ditingkatkan
- **Nama Printer Baru Otomatis Unik (Anti-Copy / Anti-Bentrok):** Jika kolom *Nama Printer Baru di PC Kawan* dikosongkan, otomatis diberi nama `<NamaPrinter> (LAN <Port>)` sehingga tidak pernah bentrok atau tertukar dengan printer USB lokal / `(Copy 1)`.
- **Custom Nama Langsung di Portal Kawan:** Di halaman `http://<IP_SERVER>:9191`, PC Client bisa langsung mengganti *Nama di PC ini* sebelum mengunduh `.bat` atau menyalin perintah PowerShell (`?name=...`).
- **Ringkasan `Get-Printer` di Akhir Skrip Connect:** Menampilkan langsung tabel `Name`, `PortName` (`UPS_IP_Port`), dan `DriverName` setelah instalasi selesai.

## [v1.0.7] - 2026-12-24

### Diperbaiki
- **Skrip 1-Klik Connect untuk Nama Printer Berspasi:** Memperbaiki error Windows *"The arguments are invalid"* pada `rundll32 printui.dll,PrintUIEntry` saat mematikan Bidirectional Support untuk nama printer yang mengandung spasi (mis. `L3210 VBOX DORIS`), kini menggunakan argumen kutip ganda + `/q` dan fallback pembersihan bit `PRINTER_ATTRIBUTE_ENABLE_BIDI` di registry.

## [v1.0.6] - 2026-12-24

### Ditambahkan
- **Portal Koneksi Printer LAN (`http://<IP_SERVER>:9191`):** Default bind HTTP diubah ke `0.0.0.0:9191` agar PC lain di jaringan LAN bisa membuka halaman Portal Koneksi Printer secara langsung dan menyambungkan printer dalam **1 klik (~10 detik)** lewat tombol **Download Connect (.bat)** (auto-UAC) atau **Salin 1 Baris PowerShell**.
- **Auto-Export Paket Driver dari Windows DriverStore:** Jika PC Client belum memiliki driver printer, skrip otomatis mengunduh paket `.zip` driver dari Server (`/connect/driver/{port}.zip`) yang diekspor langsung dari `C:\Windows\System32\DriverStore\FileRepository\` (atau override manual di folder `drivers/`), lalu memasangnya via `pnputil` + `Add-PrinterDriver`.
- **Anti-Duplikat / Auto-Update Port:** Menjalankan ulang skrip Connect saat port/IP Server berubah otomatis memperbarui port printer yang sudah ada tanpa membuat printer ganda, sekaligus menonaktifkan `SNMP` dan `Enable Bidirectional Support`.
- **Isolasi Keamanan Loopback vs LAN:** Akses dari IP LAN lain (`192.168.x.x`) hanya diizinkan melihat Portal Connect (Read-Only); Dashboard Admin, perubahan konfigurasi, restart bridge, dan self-update tetap dikunci eksklusif untuk `127.0.0.1`.
- **Tombol Salin `Portal Kawan` di Header Dashboard Server** + pembaruan panduan Firewall (`9191,9100`).

## [v1.0.5] - 2026-12-24

### Ditambahkan
- **Hybrid `UniversalPrinterServer-Setup.exe` (Online + Offline):** Saat dijalankan, installer otomatis memeriksa `version.json` GitHub (timeout 3 detik). Jika tersedia versi lebih baru, user ditawari mengunduh & memasangnya langsung (terverifikasi **SHA-256**), atau tetap memasang versi offline bawaannya.
- **Tombol 1-Klik `Update Sekarang` di Dashboard Web:** Pada modal *Pemindai Versi*, jika tersedia versi baru di Windows, user cukup klik **Update Sekarang** → aplikasi mengunduh `.exe` terbaru, memverifikasi **SHA-256**, menukar binary lama dengan aman, restart otomatis, dan dashboard *reload* ke versi terbaru (endpoint dikunci khusus untuk Dashboard lokal `127.0.0.1`).
- **Otomatisasi SHA-256 & Cache-Buster:** `build.sh` otomatis menuliskan `exe_sha256` ke `version.json`, serta pemindai versi memakai query cache-buster + ikut dipicu saat tombol *Muat Ulang* ditekan.

## [v1.0.4] - 2026-12-24

### Ditambahkan
- **`UniversalPrinterServer-Setup.exe` (Installer GUI Native Windows — Offline Ready):**
  - Otomatis memasang aplikasi dengan rapi ke **`C:\UniversalPrinterServer\`** (dengan fallback aman ke `%LOCALAPPDATA%\UniversalPrinterServer\` jika tidak memiliki izin tulis ke `C:\`), sehingga folder `Downloads` tetap bersih tanpa `config.local.json` dan `logs/` tercecer.
  - **Mode Update / Replace Otomatis:** Jika aplikasi sudah terpasang, installer menampilkan konfirmasi → otomatis menutup proses `UniversalPrinterServer.exe` lama → menimpa `.exe` baru (menjaga `config.local.json` & `logs/` tetap utuh) → menjalankan ulang otomatis.
  - Membuat shortcut **Desktop**, **Start Menu**, serta pilihan opsional **Auto-Start saat Windows dinyalakan**.

## [v1.0.3] - 2026-12-24

### Ditambahkan
- **Menu Panduan Koneksi di Header Dashboard:** Modal panduan interaktif dengan 3 tab (*PC Client Windows TCP 9100+*, *Web LIS Cloudflare HTTPS*, dan *Backend PHP Laravel*), di mana IP LAN komputer & Port TCP aktif otomatis terisi dinamis lengkap dengan tombol **Salin** perintah Firewall, `Test-NetConnection`, dan tips pasang driver tanpa colok USB (`Have Disk...`).

### Diubah
- **Panel Pengaturan Lanjutan Full-Width:** Card *Server HTTP API & TCP Bridge* dan *Uji Kirim Payload Custom* kini tersusun atas-bawah selebar penuh agar lebih lega dibaca.
- **UI Murni Fokus PC Server Printer:** Tombol & modal LAN Relay dihapus dari UI agar tampilan tetap ringkas untuk PC yang tercolok printer fisik.

## [v1.0.2] - 2026-12-23

### Diubah & Ditingkatkan
- **Smart Screen (1 Daftar Printer + List Accordion):** Seluruh pengaturan printer kini menyatu dalam 1 daftar utama — klik baris printer untuk membuka detail accordion dan langsung mengatur **Sharing Kantor (TCP `9100+`)** sekaligus **Alias HTTP API Web LIS (`default`/`label`/`struk`/`dokumen`/custom)** dan salin contoh kode JS tanpa pindah-pindah tab.
- **Tampilan IP Komputer (LAN IP) di Header:** Menampilkan IP jaringan komputer secara otomatis di header atas (klik untuk salin) dan menampilkan alamat `IP:Port` siap pakai di panel Sharing TCP tiap printer.
- **Panel Accordion Ringkas di Bawah:** *Audit Log Cetak Real-Time* dan *Pengaturan Lanjutan & Tes Payload API* ditempatkan sebagai accordion ringkas agar layar utama tetap bersih.

## [v1.0.1] - 2026-12-23

### Ditambahkan
- **Filter Printer Virtual:** Printer software/virtual Windows (`OneNote`, `Microsoft Print to PDF`, `Microsoft XPS Document Writer`, `Fax`, dll.) disembunyikan secara default agar daftar hanya menampilkan printer fisik, dilengkapi opsi *Tampilkan printer virtual*.
- **Dropdown Pilih Printer & Menu Test Print Per Baris:** Pilihan format cetak uji (`RAW Teks`, `Label ZPL`, `Struk ESC/POS`) tersedia langsung di tombol **Test Print** tiap baris printer.
- **Profil / Alias Target Printer API (`default`, `label`, `struk`, `dokumen`):** Web LIS cukup mengirim `"target": "label"` lintas PC.
- **Version Scanner di Header Dashboard:** Pemeriksaan versi terbaru non-blocking (timeout 3 detik) ke `version.json` GitHub.
- **CORS Zero-Config:** Default kosong = izinkan semua domain Web LIS untuk cetak, sementara perubahan konfigurasi tetap dikunci khusus untuk dashboard lokal.

## [v1.0.0] - 2026-12-23

### Rilis Awal
- RAW TCP `9100+` Print Server multi-port tanpa SMB 445 dengan antrean mutex per printer.
- Local HTTP JSON Print API (`http://127.0.0.1:9191`) dengan header CORS & Private Network Access (`Access-Control-Allow-Private-Network: true`).
- Output 3 jalur: OS Spooler RAW (`winspool.drv` / CUPS), Serial/Bluetooth COM, dan LAN TCP Relay.
- System Tray native Windows (pure Go, tanpa CMD hitam) + Embedded Web UI (`embed.FS`) + Audit Log harian.
