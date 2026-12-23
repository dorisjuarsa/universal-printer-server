# Catatan Rilis (Changelog)

Semua perubahan penting pada **Universal Printer Server** dicatat di dokumen ini.

## [v1.0.1] - 2026-12-23

### Ditambahkan
- **Filter Printer Virtual:** Printer software/virtual Windows (`OneNote`, `Microsoft Print to PDF`, `Microsoft XPS Document Writer`, `Fax`, dll.) disembunyikan secara default agar daftar hanya menampilkan printer fisik, dilengkapi opsi *Tampilkan printer virtual* jika dibutuhkan.
- **Dropdown Pilih Printer di Mapping TCP `9100+`:** Pemilihan printer tujuan pada mapping port TCP kini menggunakan dropdown daftar printer fisik/COM tanpa perlu mengetik manual.
- **Menu Test Print Per Baris:** Pilihan format cetak uji (`RAW Teks`, `Label ZPL`, `Struk ESC/POS`) kini tersedia langsung pada tombol **Test Print** di tiap baris printer.
- **Profil / Alias Target Printer API (`default`, `label`, `struk`, `dokumen`):** Web LIS di semua PC cukup mengirim `"target": "label"` (atau kosong untuk `default`), dan aplikasi lokal otomatis mengarahkan ke printer fisik yang terpasang di masing-masing PC.
- **Version Scanner di Header Dashboard:** Pemeriksaan versi terbaru non-blocking (timeout 3 detik) ke `version.json` GitHub lengkap dengan jendela catatan rilis dan tautan unduh manual.

### Diubah
- **Pengaturan Akses Lebih Ringkas:** Whitelist IP LAN dihapus dari UI (diserahkan ke Windows Firewall/jaringan LAN), dan Whitelist Origin CORS kini bersifat opsional (**kosong = izinkan semua domain Web LIS untuk cetak**, sementara perubahan konfigurasi tetap dikunci khusus untuk dashboard lokal).

## [v1.0.0] - 2026-12-23

### Rilis Awal
- RAW TCP `9100+` Print Server multi-port tanpa SMB 445 dengan antrean mutex per printer.
- Local HTTP JSON Print API (`http://127.0.0.1:9191`) dengan header CORS & Private Network Access (`Access-Control-Allow-Private-Network: true`) untuk Web LIS di balik Cloudflare HTTPS.
- Output 3 jalur: OS Spooler RAW (`winspool.drv` / CUPS), Serial/Bluetooth COM, dan LAN TCP Relay.
- System Tray native Windows (pure Go, tanpa CMD hitam) + Embedded Web UI (`embed.FS`) + Audit Log harian.
