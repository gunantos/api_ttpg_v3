# Roadmap TTPG

Status per 2026-11-27. Fitur yang sudah ada di `README.md` & `docs/api.md`; dokumen ini berisi arah lanjutan dan hal yang masih menunggu input eksternal.

## Selesai

- Auth seragam (`ttpg_users`: JWT/Basic/API key + aturan `api_url`/`access`, log async ter-redaksi), admin console + login cookie, `/docs` interaktif, halaman `/activity`.
- Gate, checkin mandiri, boardingpass (+ foto KTP/tiket), boarding MongoDB dengan paginasi & `FlexInt`.
- Penginapan: kamar/tamu/payment, QRIS statis & gateway Midtrans/Xendit/AINO (QRIS/VA, inquiry, Finish Notify), struk 78mm, hold cash otomatis, WebSocket.
- Vending & digital signage: config bundle, heartbeat, media/screensaver, device monitoring.
- **Bus masuk terminal** (`ttpg_bus_masuk`): entry + snapshot `tbl_bus`/trayek/tujuan, 3 mode 24 jam (WIB), bayar tunai/emoney AINO/QRIS AINO, foto ANPR + body (Hikvision ISAPI configurable), QR token internal, perintah buka gate, exit tanpa biaya, struk 88mm. laporan retribusi (`GET /bus/reports/retribusi`, `group_by` + ringkasan). koreksi nopol (`PUT /bus/entries/:id/nopol` + re-snapshot). Smoke test 51 assert (`scripts/testing/test_bus_masuk.sh`).
- **Pusdatin** (`GET /pusdatin/kedatangan`, `GET /pusdatin/keberangkatan`): API dengan key khusus user `pusdatin`, filter tanggal/PO/trayek/nopol + pagination, join trayek/tujuan/PO/bus, index produksi via migration `027`. Smoke test 35 assert (`scripts/testing/test_pusdatin.sh`), response field join **flat** di root.

## Dalam pengerjaan / menunggu input

| Item | Kebutuhan |
|---|---|
| Kamera Hikvision | IP, user/pass, URL snapshot ANPR & body, contoh response JSON `ai_nopol` — diisi operator lewat `POST /bus/config` |
| Mainless gate | Payload asli trigger masuk, payload push pembayaran sukses (emoney/QRIS), URL + token command buka palang — sekarang masih placeholder fleksibel (`raw_callback` disimpan) |
| AINO production | Merchant `QRS1510` ditolak di `https://apg.ainosi.com` (`Payment Channel in merchant not found`); QRIS jalan di dev/staging. Perlu kredensial/channel production |
| Device emoney AIONO | Konfirmasi format nomor kartu & nominal dari device mainless |
| Aturan akses bus | Baris `api_url` untuk `/bus/*` di `ttpg_users` (bila diperlukan pembatasan per user/PO) |

## Rencana berikutnya

1. **UI petugas bus masuk** — form entry + fallback nopol, preview 2 foto kamera, status 24 jam, tombol cetak struk 88mm, scan token gate.
2. **UI scanner gate/keluar** — scan QR token → buka palang, tap keluar, riwayat `bus_gate_events`.
3. **Sistem parkir** (terpisah dari bus masuk, belum dimulai) — area/kapasitas, tiket parkir, tarif per jam, integrasi palang & ANPR yang sama.
4. ~~Laporan retribusi bus~~ **selesai**: `GET /bus/reports/retribusi` — filter tanggal/nopol/PO/trayek/status, `group_by` nopol/po/trayek/metode/status/none, ringkasan & pagination. Ekspor CSV/XLSX masih belum.
5. **Observability** — health check 5 DB + konektivitas kamera/gate, metrik entry/bayar/gagal gate.
6. **Testing** — perluas smoke bus dengan AINO mock lokal & simulasi push mainless; test integrasi Hikvision/gate setelah payload nyata tersedia.

## Catatan operasional

- DB baru `ttpg_bus_masuk` dibuat otomatis via AutoMigrate saat start; migration kanonik `migrations/mysql/026_create_ttpg_bus_masuk.sql`.
- Selalu jalankan smoke lokal (`scripts/testing/reset.sh`, `test_api.sh`, `test_penginapan.sh`, `test_ws.sh`, `test_bus_masuk.sh`) sebelum deploy; jangan arahkan runtime test ke DB produksi.
- Setiap perubahan endpoint wajib memperbarui `README.md`, `AGENTS.md`, `docs/api.md`, `docs/bus-masuk.md`, dan `internal/docs/api.html`.
