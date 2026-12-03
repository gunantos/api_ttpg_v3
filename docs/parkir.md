# API Bus Parkir Ngendap

Modul **bus parkir ngendap** mirror alur bus masuk, tetapi datanya disimpan di DB `ttpg_bus_masuk` dengan tabel berprefix `parkir_`. Kamera ANPR & gate dipakai ulang dari config bus masuk. Tarif flat **per blok 24 jam**, dihitung sebagai `ceil(durasi_menit / 1440)` untuk laporan. Pembayaran saat masuk; exit tanpa biaya tambahan.

## Tabel

- `parkir_entries`: `id`, `id_bus`, `id_po`, `nopol`, `ai_nopol`, `sumber_nopol`, `terdaftar`, `asal/tujuan/trayek`, `jam_masuk`, `jam_keluar`, `durasi_menit`, `status`, `status_bayar`, `metode_bayar`, `token_qr`, `nopol_photo`, `bus_photo`
- `parkir_payments`: pembayaran tunai/emoney/QRIS
- `parkir_gate_events`: log scan/open/exit/edit_nopol

Migration: `migrations/mysql/029_create_parkir_tables.sql`. Config: `parkir_tarif` (default 10000), `parkir_mode_24j` (`rolling|calendar|setiap_masuk`); kamera/gate/AINO memakai key `hikvision_*`, `gate_*`, `aino_*` yang sudah ada.

## Endpoint

Public: `GET /bus/parkir/receipt/:id?autoprint=1` (struk 88mm, header `DISHUB PROVINSI DKI JAKARTA / TERMINAL TERPADU PULOGEBANG / Bukti Pembayaran Retribusi Parkir Bus`), `POST /bus/parkir/webhooks/payment`, `POST /bus/parkir/webhooks/aino`.

Protected (`auth.AuthMiddleware()`):

| Method | Path | Keterangan |
|---|---|---|
| POST | `/bus/parkir/entries/start` | Entry + MNPR kamera + foto + aturan 24 jam |
| POST | `/bus/parkir/gate/scan`, `/bus/parkir/entries/:id/scan` | Verifikasi token + perintah buka gate |
| POST | `/bus/parkir/entries/:id/exit` | `jam_keluar`, `durasi_menit`, `status=keluar` (tanpa biaya) |
| POST | `/bus/parkir/entries/:id/pay/cash\|qris\|query` | Pembayaran & inquiry AINO |
| PUT | `/bus/parkir/entries/:id/nopol` | Koreksi nopol + re-snapshot PO/trayek |
| GET | `/bus/parkir/entries[/:id]`, `/bus/parkir/payments`, `/bus/parkir/status/:nopol`, `/bus/parkir/gate/:id/events` | Monitoring |
| GET | `/bus/parkir/entries/:id/photos/:kind` | Foto `anpr`/`body` (JWT, fetch-blob) |
| GET | `/bus/parkir/reports/retribusi` | Laporan + `?format=csv\|xlsx` |

Contoh entry:
```bash
curl -s -X POST http://localhost:3080/bus/parkir/entries/start \
  -H 'X-API-Key: <key>' -H 'Content-Type: application/json' \
  -d '{"device_id":"GATE-1","petugas":"loket"}'
```

## Laporan

`GET /bus/parkir/reports/retribusi?tanggal_from=...&tanggal_to=...&group_by=nopol|po|trayek|metode|status|none&page=1&limit=100&format=csv|xlsx`

`summary`: `total_entry`, `total_lunas`, `total_gratis_24j`, `total_belum_bayar`, `total_nominal`, `total_hari_mengendap`, `rata_durasi_menit`. Tiap baris memuat field sama + `key`. `pagination.total` = jumlah grup.

## Testing

```bash
cd scripts/testing && ./reset.sh && BASE=http://127.0.0.1:3082 ./test_parkir.sh
# ekspektasi PASS=31 FAIL=0
```
