# Sistem Bus Masuk Terminal

Dokumen ini menjelaskan modul **bus masuk terminal** (DB `ttpg_bus_masuk`) — mulai dari entry, aturan retribusi 24 jam, pembayaran (tunai/emoney AIONO/QRIS AINO), kamera ANPR Hikvision, QR token internal, perintah buka palang, hingga struk 88mm.

## 1. Arsitektur

| DB | Peran |
|---|---|
| `ttpg` (`MAIN_DSN`, `db.DB`) | `tbl_bus`, `terminal_trayek_main`, `tbl_tujuan` (dibaca, tidak diubah) |
| `ttpg_bus_masuk` (`BUS_DSN`, `db.BusDB`) | `bus_entries`, `bus_payments`, `bus_configs`, `bus_gate_events` |
| `ttpg_users` | JWT petugas + aturan `api_url` |

Server tetap berjalan bila `BUS_DSN` gagal konek (log warning); endpoint bus menjawab `503`. AutoMigrate dijalankan saat start.

Data bus tidak bisa di-JOIN lintas DB → `id_bus`, `asal`, `tujuan`, `trayek` di-**snapshot** ke baris `bus_entries` saat entry.

## 2. Tabel

- `bus_entries`: `id`, `id_bus`, `nopol`, `ai_nopol`, `sumber_nopol`, `terdaftar`, `keterangan`, `asal(_id)`, `tujuan(_id)`, `trayek_main_id`, `trayek_kode`, `jam_masuk`, `jam_keluar`, `status`, `status_bayar`, `metode_bayar`, `token_qr` (unique), `nopol_photo`, `bus_photo`, `petugas`
- `bus_payments`: `id`, `id_entry`, `external_id`, `metode`, `nominal`, `status`, `gateway`, `gateway_reference_no`, `nomor_kartu`, `qr_string`, `raw_callback`, `expires_at`, `paid_at`
- `bus_configs`: `key_configs` (unique), `value_configs`
- `bus_gate_events`: `id`, `id_entry`, `event`, `token`, `hasil`

Migration: `migrations/mysql/026_create_ttpg_bus_masuk.sql`.

## 3. Alur

1. Bus datang → mainless gate `POST /bus/entries/start` (JSON: `nopol?`, `ai_nopol?`, `petugas?`, `device_id?`; multipart opsional `nopol_photo`, `bus_photo`).
2. Bila ada `device_id` dan nopol kosong → server panggil ANPR (`hikvision_anpr_url`) untuk baca `ai_nopol`. Foto diambil dari `hikvision_anpr_photo_url` dan `hikvision_body_photo_url` (Basic auth dari config), disimpan ke `$UPLOAD_DIR/bus/{anpr,body}` dengan nama `<unix>_<rand>.<ext>` (JPG/PNG/WebP, ≤5MB untuk multipart).
3. `ai_nopol` dipakai sebagai `nopol`; lookup `tbl_bus`. Ketemu → `terdaftar=true` + snapshot asal/tujuan/trayek. Tidak ketemu → tetap diproses, `terdaftar=false`, `keterangan="tidak terdaftar"`.
4. Hitung retribusi:
   - `rolling` (default): ada entry `lunas`/`gratis_24j` untuk nopol dalam 24 jam WIB → **gratis** (`status_bayar=gratis_24j`).
   - `calendar`: ada entry lunas pada **hari kalender WIB sama** → **gratis**.
   - `setiap_masuk`: selalu `belum_bayar`.
5. Entry dibuat + `token_qr` hex 32 karakter (selalu valid).
6. Bayar (tunai / emoney / QRIS) → `status_bayar=lunas`.
7. Struk 88mm dicetak (juga saat gratis) berisi bukti bayar + QR token.
8. Token discan petugas/`mainless` → `POST /bus/gate/scan` atau `POST /bus/entries/:id/scan` → server **perintahkan gate buka** (`gate_open_url` + `gate_token`) → `bus_gate_events` tercatat.
9. Keluar: tap/scan token lagi → `POST /bus/entries/:id/exit` → isi `jam_keluar`, `status=keluar`, **tanpa biaya tambahan**.

## 4. Pembayaran

| Metode | Endpoint / alur |
|---|---|
| Tunai | `POST /bus/entries/:id/pay/cash` → payment `paid`, entry `lunas` |
| Emoney AIONO | Device mainless tap kartu → `POST /bus/webhooks/payment` (public) dengan `{entry_id|token, method:"emoney", amount, card_no, status:"paid"}` → `lunas`, `nomor_kartu` tersimpan; `raw_callback` disimpan apa adanya |
| QRIS AINO | `POST /bus/entries/:id/pay/qris` → charge AINO `/payment/v1/request` → `qr_string` → Finish Notify `POST /bus/webhooks/aino` (public, format AINO `{responseCode,responseMessage}`, tanpa signature, validasi `orderId` + `amount`) → `lunas`. Alternatif: mainless tap QRIS → push ke `/bus/webhooks/payment` dengan `method:"qris"` |
| Cek status | `POST /bus/entries/:id/pay/query` → AINO `/payment/v1/inquiry` → `paid` → lunas |

Idempoten: tagihan QRIS `pending` belum kedaluwarsa dikembalikan ulang tanpa charge baru. Webhook ganda → `200 Successful`.

## 5. Kamera Hikvision (ISAPI configurable)

| Key config | Fungsi |
|---|---|
| `hikvision_anpr_url` | Endpoint JSON/ANPR → field `ai_nopol`, `plateNo`, `licensePlate`, `nopol`, `plate_number` (dibaca urut) |
| `hikvision_anpr_user`, `hikvision_anpr_pass` | Basic auth kamera ANPR |
| `hikvision_anpr_photo_url` | Snapshot foto plat (JPEG/PNG/WebP) |
| `hikvision_body_user`, `hikvision_body_pass` | Basic auth kamera body |
| `hikvision_body_photo_url` | Snapshot foto body bus |

IP/user/pass **diisi manual** oleh operator lewat `POST /bus/config`. `POST /bus/camera/capture` dipakai untuk uji tanpa membuat entry.

## 6. Gate / mainless (placeholder)

Payload masih placeholder; field tambahan diterima dan disimpan di `raw_callback`:

```json
{"event":"bus_arrival","nopol":"B 1234 ABC","device_id":"GATE-1","timestamp":"2026-11-27T08:00:00+07:00"}
```
```json
{"event":"payment_success","entry_id":1,"method":"emoney","amount":"10000","card_no":"EMONY-1","status":"paid","paid_at":"2026-11-27T08:01:00+07:00"}
```

Perintah buka: `POST gate_open_url`, header `Authorization: Bearer <gate_token>`, body `{"token":"...","entry_id":1,"action":"open"}`. Hasil command disimpan di `bus_gate_events.hasil`.

## 7. Konfigurasi (`POST /bus/config`)

```json
{"key_configs":"tarif","value_configs":"10000"}
{"key_configs":"mode_24j","value_configs":"rolling"}
```

Key lain: `payment_gateway` (default `aino`), `aino_merchant_code`, `aino_secret_key`, `aino_env`, `aino_api_url`, `payment_gateway_callback_url`, `gate_open_url`, `gate_token`, `mainless_webhook_secret`, key kamera (§5). Semua tarif/timezone **WIB (UTC+7)**.

## 8. Endpoint

Public (tanpa auth): `POST /bus/webhooks/payment`, `POST /bus/webhooks/aino`, `GET /bus/receipt/:id?autoprint=1` (HTML 88mm).

Protected (`auth.AuthMiddleware()` — JWT/Basic/API key):

| Method | Path | Keterangan |
|---|---|---|
| POST | `/bus/entries/start` | Entry baru + snap kamera + keputusan 24 jam |
| POST | `/bus/entries/:id/scan` | Verifikasi token + perintah buka gate |
| POST | `/bus/gate/scan` | Verifikasi token-only (dipanggil mainless) |
| POST | `/bus/entries/:id/exit` | Catat jam keluar |
| POST | `/bus/entries/:id/pay/cash` | Konfirmasi tunai |
| POST | `/bus/entries/:id/pay/qris` | Charge AINO |
| POST | `/bus/entries/:id/pay/query` | Inquiry AINO |
| GET | `/bus/entries` | List (`nopol`, `status`, `status_bayar`, `limit`) |
| GET | `/bus/entries/:id` | Detail + payments |
| GET | `/bus/entries/:id/photos/:kind` | Foto `anpr`/`body` (JWT, fetch-blob) |
| GET | `/bus/payments` | List pembayaran |
| GET | `/bus/status/:nopol` | Status entry terakhir |
| GET | `/bus/gate/:id/events` | Log gate |
| GET/POST | `/bus/config` | Config bus (upsert by key) |
| POST | `/bus/camera/capture` | Uji kamera ANPR + foto |

## 9. Struk 88mm

Header:
```
DISHUB PROVINSI DKI JAKARTA
TERMINAL TERPADU PULOGEBANG
Bukti Pembayaran Retribusi Bus
```
Isi: No. Entry · Nopol + status terdaftar · Asal → Tujuan · Jam masuk (WIB) · Metode · Total retribusi · **QR token** (qrcodejs CDN, fallback teks token bila CDN tidak tersedia). `?autoprint=1` → `window.print()`.

## 10. Testing

```bash
bash scripts/testing/reset.sh
PORT=3082 ... BUS_DSN=.../ttpg_bus_masuk go run main.go
BASE=http://127.0.0.1:3082 bash scripts/testing/test_bus_masuk.sh
```

37 assert: entry terdaftar/tidak terdaftar, tiga mode 24 jam, bayar tunai, push emoney, inquiry, scan gate valid/salah, exit, struk 88mm, dll.

## 11. Catatan

- File bus lama (`internal/handler/bus_*.go`, migration `021`–`023`) **tidak dipakai** (dead code, hardcode Rp10.000/Midtrans, FK salah).
- Merchant AINO `QRS1510` saat ini hanya berfungsi di dev/staging; production menolak (`Payment Channel in merchant not found`) sampai kredensial/channel production tersedia.
