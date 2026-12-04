# Panduan Lengkap API Bus Masuk Terminal

Dokumen ini adalah panduan penggunaan **modul bus masuk terminal** (database `ttpg_bus_masuk`): instalasi, autentikasi, seluruh endpoint dengan contoh request/response, alur entry–bayar–gate–keluar, konfigurasi kamera/gateway, webhook, struk 88mm, kode error, testing, dan troubleshooting.

> Format response mengikuti standar proyek: `{success, message, data, pagination?, errors?}` — kecuali webhook AINO yang memakai format `{responseCode, responseMessage}`.

---

## Daftar Isi

1. [Ringkasan & arsitektur](#1-ringkasan--arsitektur)
2. [Persiapan & konfigurasi awal](#2-persiapan--konfigurasi-awal)
3. [Autentikasi](#3-autentikasi)
4. [Referensi endpoint](#4-referensi-endpoint)
5. [Alur penggunaan](#5-alur-penggunaan)
6. [Aturan retribusi 24 jam](#6-aturan-retribusi-24-jam)
7. [Integrasi kamera Hikvision (ANPR)](#7-integrasi-kamera-hikvision-anpr)
8. [Integrasi gate / mainless](#8-integrasi-gate--mainless)
9. [Pembayaran & webhook](#9-pembayaran--webhook)
10. [Struk 88mm & QR token](#10-struk-88mm--qr-token)
11. [Tabel konfigurasi (`bus_configs`)](#11-tabel-konfigurasi-bus_configs)
12. [Kode error](#12-kode-error)
13. [Contoh cURL end-to-end](#13-contoh-curl-end-to-end)
14. [Testing](#14-testing)
15. [Troubleshooting](#15-troubleshooting)
16. [Catatan produksi](#16-catatan-produksi)

---

## 1. Ringkasan & arsitektur

### Database

| DB | Peran |
|---|---|
| `ttpg` (`MAIN_DSN`, `db.DB`) | Master: `tbl_bus`, `terminal_trayek_main`, `tbl_tujuan` — **dibaca saja** |
| `ttpg_bus_masuk` (`BUS_DSN`, `db.BusDB`) | Transaksi: `bus_entries`, `bus_payments`, `bus_configs`, `bus_gate_events` |
| `ttpg_users` (`USERS_DSN`) | Autentikasi petugas & aturan `api_url` |

Server tetap berjalan walau `BUS_DSN` gagal konek (log warning); endpoint bus menjawab `503`. Tabel dibuat otomatis via AutoMigrate saat start; skema kanonik: `migrations/mysql/026_create_ttpg_bus_masuk.sql`.

Karena MySQL tidak bisa `JOIN` lintas database, data bus (`id_bus`, `asal`, `tujuan`, `trayek`) di-**snapshot** ke baris `bus_entries` saat entry. Perubahan master setelahnya tidak mengubah entry lama.

### Tabel

| Tabel | Kolom utama |
|---|---|
| `bus_entries` | `id`, `id_bus`, `nopol`, `ai_nopol`, `sumber_nopol` (`anpr`/`manual`), `terdaftar`, `keterangan`, `asal`, `asal_id`, `tujuan`, `tujuan_id`, `trayek_kode`, `jam_masuk`, `jam_keluar`, `status` (`masuk`/`keluar`), `status_bayar` (`belum_bayar`/`gratis_24j`/`lunas`), `metode_bayar`, `token_qr` (unique), `nopol_photo`, `bus_photo`, `petugas` |
| `bus_payments` | `id`, `id_entry`, `external_id`, `metode`, `nominal`, `status`, `gateway`, `gateway_reference_no`, `nomor_kartu`, `qr_string`, `raw_callback`, `expires_at`, `paid_at` |
| `bus_configs` | `id_configs`, `key_configs` (unique), `value_configs` |
| `bus_gate_events` | `id`, `id_entry`, `event`, `token`, `hasil`, `created_at` |

### Alur singkat

```
Bus datang
  → mainless/gate: POST /bus/entries/start
  → server: tangkap kamera ANPR + body (Hikvision ISAPI)
  → lookup nopol di tbl_bus (boleh "tidak terdaftar")
  → hitung aturan 24 jam (WIB)
  → entry dibuat + QR token unik
  → bayar: tunai / emoney AIONO (push) / QRIS AINO
  → struk 88mm dicetak (bukti bayar + QR token)
  → token discan petugas → server perintahkan gate buka
  → bus keluar: tap/scan token lagi (tanpa biaya)
```

---

## 2. Persiapan & konfigurasi awal

### 2.1 Env

| Env | Default | Keterangan |
|---|---|---|
| `BUS_DSN` | `api2:…@tcp(192.168.110.3:3306)/ttpg_bus_masuk?parseTime=true` | Database modul bus masuk |
| `UPLOAD_DIR` | `uploads` | Foto disimpan di `$UPLOAD_DIR/bus/anpr` dan `$UPLOAD_DIR/bus/body` |
| `MAIN_DSN` | …/`ttpg` | Master bus/trayek/tujuan |
| `USERS_DSN` | …/`ttpg_users` | Auth |

Contoh menjalankan server lokal untuk bus (port 3082):

```bash
go build -o ttpg_server .
PORT=3082 \
AUTH_DSN='api2:andtho1989@tcp(127.0.0.1:13306)/ttpg_auth?parseTime=true' \
MAIN_DSN='api2:andtho1989@tcp(127.0.0.1:13306)/ttpg?parseTime=true' \
PENGINAPAN_DSN='api2:andtho1989@tcp(127.0.0.1:13306)/ttpg_penginapan?parseTime=true' \
USERS_DSN='api2:andtho1989@tcp(127.0.0.1:13306)/ttpg_users?parseTime=true' \
BUS_DSN='api2:andtho1989@tcp(127.0.0.1:13306)/ttpg_bus_masuk?parseTime=true' \
MONGO_URI='mongodb://127.0.0.1:27017' \
UPLOAD_DIR='uploads' ./ttpg_server &
```

### 2.2 Migrasi

```bash
mysql -u api2 -p ttpg_bus_masuk < migrations/mysql/026_create_ttpg_bus_masuk.sql
```

### 2.3 Seed config minimum

Semua config disimpan di tabel `bus_configs` dan diubah lewat `POST /bus/config` (JWT). Nilai awal yang disarankan:

| Key | Nilai | Wajib |
|---|---|---|
| `tarif` | `10000` | ya |
| `mode_24j` | `rolling` (`rolling`\|`calendar`\|`setiap_masuk`) | ya |
| `payment_gateway` | `aino` | untuk QRIS |
| `aino_merchant_code`, `aino_secret_key`, `aino_env`, `aino_api_url` | dari AINO | untuk QRIS |
| `payment_gateway_callback_url` | `https://<domain>/bus/webhooks/aino` | untuk QRIS |
| `gate_open_url`, `gate_token` | dari vendor gate | untuk buka palang |
| `hikvision_*` | IP/user/pass/URL | untuk ANPR & foto |

Contoh upsert:

```bash
curl -X POST http://localhost:3082/bus/config \
  -H 'X-API-Key: 12345' -H 'Content-Type: application/json' \
  -d '{"key_configs":"tarif","value_configs":"10000"}'
```

Semua perhitungan waktu memakai **WIB (UTC+7)**.

---

## 3. Autentikasi

Endpoint bus masuk (kecuali webhook & struk) berada di bawah `auth.AuthMiddleware()` — sama seperti endpoint lain di proyek ini.

| Cara | Header | Keterangan |
|---|---|---|
| API key super | `X-API-Key: <env API_KEY>` | Default `12345` (production dapat berbeda) |
| API key user | `X-API-Key: <user.secret_key>` | Dari `ttpg_users.user`, user aktif |
| JWT | `Authorization: Bearer <token>` | Dari `POST /auth`, berlaku 7 hari |
| Basic | `Authorization: Basic base64(username:password)` | User `ttpg_users.user` (bcrypt) |

Endpoint **tanpa auth**:

- `POST /bus/webhooks/payment`
- `POST /bus/webhooks/aino`
- `GET /bus/receipt/:id?autoprint=1`

Bila ada baris `api_url` untuk path bus di `ttpg_users`, berlaku aturan skema/izin seperti endpoint lain (403 bila tidak sesuai). Tanpa baris `api_url`, semua skema auth di atas diterima.

---

## 4. Referensi endpoint

### 4.1 `POST /bus/entries/start` — Buat entry

**Auth:** JWT/API key. **Content-Type:** `application/json` (data) atau `multipart/form-data` (foto).

| Field | Tipe | Wajib | Keterangan |
|---|---|---|---|
| `nopol` | string | tidak | Nomor polisi; bila kosong, diambil dari `ai_nopol` kamera ANPR |
| `ai_nopol` | string | tidak | Nopol hasil ANPR (di-uppercase) |
| `petugas` | string | tidak | Nama/id petugas |
| `device_id` | string | tidak | Bila diisi dan `nopol` kosong → server panggil kamera ANPR |
| `nopol_photo` | file | tidak | Multipart, JPG/PNG/WebP ≤5MB |
| `bus_photo` | file | tidak | Multipart, JPG/PNG/WebP ≤5MB |

> Catatan: field data dibaca dari **JSON body**. Jika mengirim multipart, `nopol` tidak dibaca dari form — isi `nopol` lewat `ai_nopol`/`device_id` (ANPR) atau kirim JSON tanpa multipart. Foto normalnya sudah diambil server dari kamera, sehingga multipart jarang diperlukan.

Request:

```http
POST /bus/entries/start
X-API-Key: 12345
Content-Type: application/json

{"nopol":"B 1234 ABC","petugas":"loket-1"}
```

Response 200:

```json
{
  "success": true,
  "message": "Entry bus berhasil dicatat",
  "data": {
    "entry_id": 1,
    "token_qr": "c2ea43b909510a1c57d6b29136006659",
    "nopol": "B 1234 ABC",
    "ai_nopol": "",
    "sumber_nopol": "manual",
    "terdaftar": true,
    "keterangan": "",
    "asal": "Jakarta",
    "tujuan": "Bekasi",
    "trayek_kode": "T01-JKT-BKS",
    "jam_masuk": "2026-11-27T08:00:00+07:00",
    "status_bayar": "belum_bayar",
    "butuh_bayar": true,
    "tarif": 10000,
    "sisa_24j_menit": 0,
    "nopol_photo": "1764200000_ab12cd34.jpg",
    "bus_photo": "1764200001_ef56gh78.jpg",
    "receipt_url": "/bus/receipt/1"
  }
}
```

Nopol tidak terdaftar tetap diproses:

```json
{"terdaftar": false, "keterangan": "tidak terdaftar", "asal": "", "tujuan": ""}
```

Error: `400` nopol/ai_nopol kosong; `503` DB belum tersedia.

---

### 4.2 `POST /bus/entries/:id/pay/cash` — Bayar tunai

**Auth:** JWT/API key. Tanpa body.

Response 200:

```json
{"success":true,"data":{"entry_id":1,"status":"lunas","nominal":10000}}
```

Error: `409` entry sudah `lunas`/`gratis_24j`; `404` entry tidak ditemukan.

---

### 4.3 `POST /bus/entries/:id/pay/qris` — Buat tagihan QRIS AINO

**Auth:** JWT/API key. Tanpa body.

Response 200 (QRIS baru):

```json
{
  "success": true,
  "data": {
    "entry_id": 1,
    "payment_id": 1,
    "external_id": "BUS-1-1764200000",
    "reference_no": "61120260208201224",
    "qr_string": "00020101021226570011ID.DANA.WWW...",
    "expires_at": "2026-11-27T08:10:00Z"
  }
}
```

Idempoten: bila sudah ada payment `pending` dengan `external_id` dan `qr_string`, data lama dikembalikan (message "Tagihan QRIS sudah ada") tanpa charge ulang.

Error: `404` gateway belum dikonfigurasi; `409` sudah lunas; `502 GATEWAY_ERROR`.

---

### 4.4 `POST /bus/entries/:id/pay/query` — Inquiry AINO

**Auth:** JWT/API key. Tanpa body.

Response 200:

```json
{"success":true,"data":{"entry_id":1,"status":"paid","gateway_status":"paid","amount":10000}}
```

`paid` → payment & entry menjadi `lunas` + `paid_at`.

Error: `409` belum ada tagihan gateway; `400` provider tidak mendukung inquiry; `502 GATEWAY_ERROR`.

---

### 4.5 `POST /bus/webhooks/payment` — Push sukses emoney/QRIS dari mainless

**Public.** Format respons AINO: `{"responseCode":"200","responseMessage":"Successful"}`.

Body (contoh emoney):

```json
{
  "event": "payment_success",
  "entry_id": 1,
  "method": "emoney",
  "amount": "10000",
  "card_no": "EMONY-1",
  "reference_no": "REF-123",
  "status": "paid",
  "paid_at": "2026-11-27T08:01:00+07:00"
}
```

| Field | Keterangan |
|---|---|
| `entry_id` **atau** `token` **atau** `external_id` | Penentu entry. Cukup salah satu |
| `method` | `emoney` / `qris` / `cash`; default `emoney` |
| `amount` | Nominal (string/angka) |
| `status` | `paid`/`success`/`settlement`/`lunas` → lunas; lainnya diabaikan (200) |
| `card_no`, `reference_no`, `paid_at`, field lain | Disimpan (`nomor_kartu`, `gateway_reference_no`, `paid_at`, `raw_callback`) |

Respons kegagalan tetap HTTP 200:

```json
{"responseCode":"400","responseMessage":"Invalid Order ID"}
```

---

### 4.6 `POST /bus/webhooks/aino` — Finish Notify AINO

**Public.** Tanpa signature — validasi via `orderId` (= `external_id`) dan `amount`.

Body:

```json
{
  "referenceNo": "61120260208201224",
  "acquireReferenceNo": "ACQ-1",
  "orderId": "BUS-1-1764200000",
  "orderDate": "2026-11-27 08:01:00",
  "paymentType": "QRIS",
  "amount": "10000",
  "statusCode": "3",
  "statusLabel": "paid"
}
```

`statusCode`: `1` pending · `2` expired · `3` paid · `4` failed · `5` canceled. `3` → lunas + `paid_at` (dari `orderDate`); lainnya → `gateway_status` saja.

Respons: `200 Successful` · `400 Invalid Payload` · `400 Invalid Order ID` · `400 Amount Mismatch` · `400 Gateway Not Configured`. Webhook ganda → `200 Successful` (idempoten).

---

### 4.7 `POST /bus/entries/:id/scan` — Scan token (entry tertentu)

**Auth:** JWT/API key.

```http
POST /bus/entries/1/scan
X-API-Key: 12345
Content-Type: application/json

{"token":"c2ea43b909510a1c57d6b29136006659"}
```

Response 200:

```json
{"success":true,"data":{"entry_id":1,"nopol":"B 1234 ABC","status":"masuk","status_bayar":"lunas","izin_masuk":true,"gate_result":"HTTP 200: OK"}}
```

`gate_result` adalah hasil perintah buka palang. Token **selalu valid** (tidak kedaluwarsa). Error `403` bila token tidak cocok.

---

### 4.8 `POST /bus/gate/scan` — Scan token-only (dipanggil mainless)

**Auth:** JWT/API key. Body `{"token":"<hex32>"}`. Respons sama seperti 4.7. Error `400` bila token kosong, `403` bila tidak ditemukan.

---

### 4.9 `POST /bus/entries/:id/exit` — Catat keluar

**Auth:** JWT/API key. Tanpa body.

```json
{"success":true,"data":{"entry_id":1,"nopol":"B 1234 ABC","jam_keluar":"2026-11-27T10:00:00+07:00","status":"keluar","biaya_tambahan":0}}
```

Hanya mengisi `jam_keluar` + `status=keluar`; **tidak ada pemotongan biaya**. Error `409` bila sudah keluar.

---

### 4.10 Endpoint monitoring & config

| Endpoint | Auth | Query/Param | Respons singkat |
|---|---|---|---|
| `GET /bus/entries` | JWT | `nopol` (LIKE), `status`, `status_bayar`, `limit` (1–200, default 20) | Array entry terbaru |
| `GET /bus/entries/:id` | JWT | `id` | `{entry, payments}` |
| `PUT /bus/entries/:id/nopol` | JWT | body `{"nopol":"..."}` | Koreksi nopol + re-snapshot PO/trayek/asal/tujuan; `sumber_nopol` jadi `manual`, event `edit_nopol` tercatat |
| `GET /bus/entries/:id/photos/:kind` | JWT | `kind` = `anpr`\|`body` | Bytes gambar (`Cache-Control: private`) |
| `GET /bus/payments` | JWT | `id_entry` | Array payment (maks 100) |
| `GET /bus/status/:nopol` | JWT | nopol (encode spasi `%20`) | Entry terakhir + jam/status |
| `GET /bus/gate/:id/events` | JWT | `id` = entry id | Riwayat event gate |
| `GET /bus/config` | JWT | — | Array `{key_configs,value_configs}` — nilai `aino_secret_key`, `gate_token`, `*_secret` ditampilkan sebagai `[REDACTED]` |
| `POST /bus/config` | JWT | body `{key_configs,value_configs}` | Upsert config by key |
| `POST /bus/camera/capture` | JWT | — | `{ai_nopol,nopol_photo,bus_photo,anpr_error,body_error}` |
| `GET /bus/reports/retribusi` | JWT | `tanggal_from`, `tanggal_to`, `nopol`, `id_po`, `trayek_id`, `status_bayar`, `group_by`, `page`, `limit` | Ringkasan + baris per grup, `pagination` |
| `GET /bus/receipt/:id` | Public | `?autoprint=1` | HTML struk 88mm |

Contoh:

```bash
curl -s 'http://localhost:3082/bus/entries?nopol=B%201234&limit=10' -H 'X-API-Key: 12345'
curl -s 'http://localhost:3082/bus/status/B%201234%20ABC' -H 'X-API-Key: 12345'
curl -s 'http://localhost:3082/bus/entries/1/photos/anpr' -H 'X-API-Key: 12345' -o anpr.jpg
curl -s -X POST http://localhost:3082/bus/camera/capture -H 'X-API-Key: 12345'
```

### 4.11 Koreksi nopol — `PUT /bus/entries/:id/nopol`

Dipakai bila hasil ANPR salah / nopol perlu diubah petugas. Body `{"nopol":"b 1234 abc"}` (di-uppercase). Server:
- mengubah `nopol`, `sumber_nopol = "manual"`;
- mengulang lookup `tbl_bus` — bila ketemu, `id_bus`, `id_po`, `asal(_id)`, `tujuan(_id)`, `trayek(_id)` di-snapshot ulang; bila tidak, `terdaftar=false`, `keterangan="tidak terdaftar"`;
- mencatat event `edit_nopol` dengan format `"nopolLama -> nopolBaru"` di `bus_gate_events`.

```bash
curl -s -X PUT http://localhost:3082/bus/entries/65/nopol \
  -H 'X-API-Key: 12345' -H 'Content-Type: application/json' \
  -d '{"nopol":"B 1234 ABC"}'
# {"success":true,"data":{"nopol_lama":"B 9999 ZZZ","nopol_baru":"B 1234 ABC","terdaftar":true,"asal":"Jakarta",...}}
```

Error: `400` nopol kosong/terlalu pendek, `404` entry tidak ditemukan, `503` DB belum tersedia.

### 4.12 Laporan retribusi — `GET /bus/reports/retribusi`

Laporan agregat dari `bus_entries` + pembayaran `lunas`. Filter & pengelompokan:

| Parameter | Tipe | Keterangan |
|---|---|---|
| `tanggal_from` | `YYYY-MM-DD` | Filter `jam_masuk >= tanggal 00:00:00` (WIB) |
| `tanggal_to` | `YYYY-MM-DD` | Filter `jam_masuk < hari berikutnya 00:00:00` (inclusive) |
| `nopol` | string | Filter nopol exact (uppercase) |
| `id_po` | string | Filter PO hasil snapshot saat entry |
| `trayek_id` | int > 0 | Filter trayek |
| `status_bayar` | string | `belum_bayar` / `gratis_24j` / `lunas` |
| `group_by` | `nopol` (default) / `po` / `trayek` / `metode` / `status` / `none` | Pengelompokan baris; `none` = satu baris total |
| `page`, `limit` | int | `page` ≥ 1 (default 1), `limit` 1–1000 (default 100) |

Ringkasan (`summary`): `total_entry`, `total_lunas`, `total_gratis_24j`, `total_belum_bayar`, `total_nominal` (rupiah, dari payment `lunas`). Tiap baris memuat field yang sama dengan `key` (nilai grup). `pagination.total` = jumlah grup, bukan jumlah entry.

```bash
curl -s 'http://localhost:3082/bus/reports/retribusi?tanggal_from=2026-11-27&tanggal_to=2026-11-30&group_by=metode&limit=10' -H 'X-API-Key: 12345'
```

```json
{"success":true,"message":"Laporan retribusi bus","data":{
 "group_by":"metode",
 "summary":{"total_entry":527,"total_lunas":36,"total_gratis_24j":0,"total_belum_bayar":491,"total_nominal":36000},
 "data":[{"key":"tunai","total_entry":36,"total_lunas":36,"total_gratis_24j":0,"total_belum_bayar":0,"total_nominal":36000}]},
 "pagination":{"page":1,"limit":10,"total":3,"total_pages":1}}
```

Error: `400` untuk format tanggal salah, `group_by` tidak dikenal, atau `page`/`limit` invalid; `503` bila DB bus belum tersedia.

---

## 5. Alur penggunaan

### 5.1 Entry dengan bayar tunai

1. `POST /bus/entries/start` → simpan `entry_id`, `token_qr`, `butuh_bayar=true`.
2. Tampilkan struk (Section 10) → petugas terima uang.
3. `POST /bus/entries/:id/pay/cash` → `lunas`.
4. Petugas scan token → `POST /bus/gate/scan` → palang buka.
5. Saat keluar → `POST /bus/entries/:id/exit`.

### 5.2 Entry dengan QRIS AINO

1. `POST /bus/entries/start`.
2. `POST /bus/entries/:id/pay/qris` → `qr_string` ditampilkan/dicetak untuk discan tamu.
3. AINO kirim Finish Notify ke `POST /bus/webhooks/aino` → `lunas`.
4. (Opsional) `POST /bus/entries/:id/pay/query` untuk cek manual.
5. Cetak struk, scan token → gate buka, exit seperti biasa.

### 5.3 Entry dengan kartu emoney AIONO

1. `POST /bus/entries/start`.
2. Device mainless membaca kartu; setelah sukses mengirim `POST /bus/webhooks/payment` dengan `method:"emoney"`, `card_no`, `amount`, `status:"paid"`.
3. Server mencatat `lunas`, menyimpan nomor kartu & `raw_callback`.
4. Cetak struk, scan token → gate buka.

### 5.4 Entry gratis (masih dalam 24 jam)

- `POST /bus/entries/start` mengembalikan `status_bayar:"gratis_24j"`, `butuh_bayar:false`, `sisa_24j_menit` > 0.
- **Tetap** dibuat entry + token + struk 88mm.
- Tidak perlu memanggil endpoint bayar; langsung scan token → gate buka.

### 5.5 Nopol tidak ditemukan di `tbl_bus`

- Entry tetap dibuat dengan `terdaftar:false`, `keterangan:"tidak terdaftar"`, `asal/tujuan` kosong.
- Petugas memastikan nopol (boleh hasil ANPR salah) sudah dikoreksi lewat field `nopol` saat entry.
- Alur pembayaran & gate sama.

---

## 6. Aturan retribusi 24 jam

Diambil dari `bus_configs.mode_24j` (default `rolling`). Semua waktu WIB.

| Mode | Aturan |
|---|---|
| `rolling` | Jika ada entry terakhir dengan `status_bayar` `lunas`/`gratis_24j` untuk nopol yang sama dalam **24 jam sejak `jam_masuk`** → gratis. `sisa_24j_menit` dikembalikan. |
| `calendar` | Jika ada entry lunas pada **hari kalender WIB yang sama** → gratis (`sisa_24j_menit = 0`). |
| `setiap_masuk` | Setiap kedatangan selalu `belum_bayar`, abaikan riwayat. |

Entry yang masih `pending`/`batal` **tidak** dihitung sebagai pembayaran. Tarif diambil dari `bus_configs.tarif` (default 10000).

Bila mode tidak dikenal, server memperlakukan sebagai `rolling`.

---

## 7. Integrasi kamera Hikvision (ANPR)

Server yang memanggil kamera saat gate trigger; operator mengisi IP/user/pass manual lewat `POST /bus/config`. Kamera yang terpasang: **Hikvision DS-TCG406-E** (`ANPR HAMBALAT 1`), memakai **Digest authentication** (bukan Basic).

| Key | Fungsi |
|---|---|
| `hikvision_anpr_url` | **Base URL** kamera, cth `http://192.168.220.254`. Server memanggil `GET <base>/ISAPI/Traffic/MNPR/channels/<channel>` (MNPR = Manual Number Plate Recognition) |
| `hikvision_anpr_channel` | Channel MNPR, default `1` |
| `hikvision_anpr_user` / `hikvision_anpr_pass` | Kredensial kamera (Digest auth) — **jangan** disimpan di repo |
| `hikvision_anpr_photo_url`, `hikvision_body_photo_url`, `hikvision_body_user`, `hikvision_body_pass` | Fallback lama (URL JSON/snapshot dengan Basic auth) bila base URL ANPR tidak terisi |
| `body_camera_rtsp_url` (alias lama: `hikvision_body_rtsp_url`) | URL RTSP **kamera body merek lain** (bukan Hikvision), cth `rtsp://172.23.10.117:554/snl/live/1/1`. Server mengambil **1 frame** memakai `ffmpeg` (`FFMPEG_PATH`, fallback `ffmpeg`/`/usr/bin/ffmpeg`/`/usr/local/bin/ffmpeg`/`~/.local/bin/ffmpeg`, `-rtsp_transport tcp`) dan memprioritaskannya sebagai `bus_photo` (respons `body_method:"rtsp"`); bila gagal, fallback ke `detectionPicture` MNPR (`body_method:"mnpr"`) |
| `body_camera_rtsp_user` / `body_camera_rtsp_pass` (alias: `hikvision_body_rtsp_*`) | Kredensial RTSP; disisipkan ke URL sebagai userinfo (`rtsp://user:pass@host/...`) |

Respons MNPR berupa `multipart/mixed`: XML `EventNotificationAlert` dengan `<eventType>ANPR</eventType>` dan `<licensePlate>…`, plus gambar JPEG (`detectionPicture` = scene/body; bila ada gambar kedua bernama plate/closeup disimpan sebagai foto plat). Server otomatis menyimpan gambar ke `$UPLOAD_DIR/bus/{anpr,body}` dengan nama `<unix>_<rand8>.<ext>`.

Jika plat terbaca `unknown` (tidak ada kendaraan di frame), `ai_nopol` dikembalikan kosong dengan `raw_status:"UNKNOWN"` — petugas dapat mengisi `nopol` manual; foto tetap tersimpan. Untuk fallback lama: bila URL JSON terkonfigurasi, server membaca key `ai_nopol`/`plateNo`/`licensePlate`/`nopol`/`plate_number`.

Foto bisa diakses hanya lewat `GET /bus/entries/:id/photos/:kind` (JWT) — **jangan** dijadikan `<img src>` langsung; gunakan fetch-blob.

Uji kamera tanpa entry:

```bash
curl -s -X POST http://localhost:3082/bus/camera/capture -H 'X-API-Key: 12345'
# {"success":true,"data":{"ai_nopol":"","nopol_photo":"","bus_photo":"1796...jpg","raw_status":"UNKNOWN","method":"mnpr"}}
```

Konfigurasi produksi yang dipakai: base URL ANPR `http://192.168.220.254`, user `admin`, channel `1`; kamera body (merek China, bukan Hikvision) via RTSP generik `rtsp://172.23.10.117:554/snl/live/1/1` dengan user `admin` (password hanya di DB `bus_configs`). Bila RTSP gagal (mis. port 554 belum dibuka), server otomatis memakai `detectionPicture` dari MNPR sebagai foto body. `GET /bus/config` merahasiakan nilai key yang mengandung `secret`/`password`/`pass`/`token`/`api_key`/`rtsp` menjadi `[REDACTED]`.

---

## 8. Integrasi gate / mainless

Payload masih **placeholder fleksibel** — field tambahan diterima dan disimpan di `bus_payments.raw_callback`. Sesuaikan setelah sample JSON asli tersedia.

### 8.1 Trigger kedatangan

```json
{"event":"bus_arrival","nopol":"B 1234 ABC","device_id":"GATE-1","timestamp":"2026-11-27T08:00:00+07:00"}
```

Diteruskan sebagai `POST /bus/entries/start`.

### 8.2 Push pembayaran sukses

```json
{"event":"payment_success","entry_id":1,"method":"emoney","amount":"10000","card_no":"EMONY-1","status":"paid","paid_at":"2026-11-27T08:01:00+07:00"}
```

Diteruskan ke `POST /bus/webhooks/payment` (boleh tanpa auth).

### 8.3 Perintah buka palang

Server mengirim:

```http
POST <gate_open_url>
Authorization: Bearer <gate_token>
Content-Type: application/json

{"token":"<hex32>","entry_id":1,"action":"open"}
```

Hasil command (status HTTP + body) disimpan di `bus_gate_events.hasil` dan dikembalikan di `gate_result`. Bila `gate_open_url` kosong, `gate_result = "gate_open_url belum dikonfigurasi"`.

---

## 9. Pembayaran & webhook

| Metode | Cara | Status akhir |
|---|---|---|
| Tunai | Petugas panggil `/pay/cash` | `lunas` |
| Emoney AIONO | Device mainless push `/webhooks/payment` dengan `method:"emoney"` | `lunas`, `nomor_kartu` tersimpan |
| QRIS AINO (server charge) | `/pay/qris` → tamu scan `qr_string` → AINO Finish Notify `/webhooks/aino` | `lunas` |
| QRIS AINO (mainless tap) | Device tap QRIS → push `/webhooks/payment` dengan `method:"qris"` | `lunas` |
| Cek manual | `/pay/query` → AINO inquiry | `paid` → lunas |

- Gateway: `payment_gateway` (default `aino`), kredensial `aino_*` di `bus_configs`.
- `payment_gateway_callback_url` wajib HTTPS (maks 100 karakter) dan dikirim ke AINO sebagai `callback`.
- Webhook AINO **tanpa signature** — validasi oleh `orderId` + `amount`.
- Webhook ganda aman (idempoten).
- AINO merchant `QRS1510`: QRIS berhasil di dev/staging; production menolak (`Payment Channel in merchant not found`) sampai channel production tersedia.

---

## 10. Struk 88mm & QR token

Endpoint: `GET /bus/receipt/:id?autoprint=1` (public). Ukuran kertas `@page { size: 88mm auto; margin: 0 }`.

Header wajib:

```
DISHUB PROVINSI DKI JAKARTA
TERMINAL TERPADU PULOGEBANG
Bukti Pembayaran Retribusi Bus
```

Field:

| Field | Sumber |
|---|---|
| No. Entry | `bus_entries.id` |
| Nopol | `bus_entries.nopol` |
| Status | `lunas` → "LUNAS"; `gratis_24j` → "GRATIS (masih 24 jam)"; lain → "BELUM BAYAR" |
| Terdaftar | `Ya` / `Tidak (<keterangan>)` |
| Rute | `asal → tujuan` (dari snapshot trayek) |
| Jam masuk | `jam_masuk` WIB |
| Metode | `metode_bayar` / payment terakhir |
| Total retribusi | `bus_payments.nominal` atau config `tarif` |
| QR token | `bus_entries.token_qr` — dirender via `qrcodejs` CDN; bila CDN gagal, token tetap tampil sebagai teks |

`?autoprint=1` memanggil `window.print()`. Struk dicetak **setelah bayar**, dan juga saat entry gratis 24 jam.

QR token adalah **token unik internal** (hex 32), **selalu valid**, dipakai petugas/mainless untuk scan gate dan exit. Bukan QRIS.

---

## 11. Tabel konfigurasi (`bus_configs`)

Semua diubah lewat `POST /bus/config` `{key_configs, value_configs}` (upsert). Dibaca ulang setiap request (tanpa restart). `GET /bus/config` menyembunyikan nilai kunci yang mengandung `secret`/`password`/`token`/`api_key` menjadi `[REDACTED]`.

| Key | Default | Keterangan |
|---|---|---|
| `tarif` | `10000` | Tarif retribusi (rupiah) |
| `mode_24j` | `rolling` | `rolling` / `calendar` / `setiap_masuk` |
| `payment_gateway` | `aino` | Provider QRIS |
| `aino_merchant_code` | — | Basic auth AINO |
| `aino_secret_key` | — | Basic auth AINO |
| `aino_env` | — | `development`/`staging`/`production` |
| `aino_api_url` | — | Override base URL (mock/test) |
| `payment_gateway_callback_url` | — | HTTPS, maks 100 char |
| `gate_open_url` | — | URL command buka palang |
| `gate_token` | — | Bearer token gate |
| `hikvision_anpr_url` | — | Endpoint ANPR |
| `hikvision_anpr_user` / `hikvision_anpr_pass` | — | Basic auth ANPR |
| `hikvision_anpr_photo_url` | — | Snapshot foto plat |
| `hikvision_body_photo_url` | — | Snapshot foto body |
| `hikvision_body_user` / `hikvision_body_pass` | — | Basic auth fallback kamera body (ISAPI lama) |

Contoh mengubah mode:

```bash
curl -s -X POST http://localhost:3082/bus/config \
  -H 'X-API-Key: 12345' -H 'Content-Type: application/json' \
  -d '{"key_configs":"mode_24j","value_configs":"calendar"}'
```

---

## 12. Kode error

| HTTP | `errors[].code` / pesan | Arti |
|---|---|---|
| 400 | `VALIDATION_ERROR` / "id tidak valid" | Parameter tidak valid |
| 400 | "nopol atau ai_nopol wajib diisi" | Entry tanpa nopol & ANPR kosong |
| 400 | `QUERY_UNSUPPORTED` | Provider tidak punya inquiry |
| 401 | unauthorized | Auth gagal/token kedaluwarsa |
| 403 | "QR token tidak valid" | Token tidak cocok |
| 403 | aturan `api_url` | Skema/akses tidak diizinkan |
| 404 | "Entry tidak ditemukan" | ID entry tidak ada |
| 404 | "Payment gateway belum dikonfigurasi" | Gateway belum dikonfigurasi |
| 409 | `PAYMENT_PAID`/"Entry sudah lunas/gratis" | Bayar ulang |
| 409 | "Bus sudah tercatat keluar" | Exit ganda |
| 409 | `NO_GATEWAY_ORDER` | Belum ada tagihan untuk inquiry |
| 502 | `GATEWAY_ERROR` | AINO/gagal charge/inquiry |
| 503 | "Database bus masuk belum tersedia" | `BUS_DSN` gagal konek |

Webhook AINO selalu **HTTP 200** dengan `responseCode` `200`/`400` (lihat §4.6).

---

## 13. Contoh cURL end-to-end

```bash
BASE=http://localhost:3082
KEY=12345
H="-H X-API-Key:$KEY"

# 1. Config awal
curl -s -X POST $BASE/bus/config $H -H 'Content-Type: application/json' -d '{"key_configs":"tarif","value_configs":"10000"}'
curl -s -X POST $BASE/bus/config $H -H 'Content-Type: application/json' -d '{"key_configs":"mode_24j","value_configs":"rolling"}'

# 2. Entry
ENTRY=$(curl -s -X POST $BASE/bus/entries/start $H -H 'Content-Type: application/json' \
  -d '{"nopol":"B 1234 ABC","petugas":"loket-1"}')
echo "$ENTRY"
ID=$(echo "$ENTRY" | python3 -c 'import sys,json;print(json.load(sys.stdin)["data"]["entry_id"])')
TOKEN=$(echo "$ENTRY" | python3 -c 'import sys,json;print(json.load(sys.stdin)["data"]["token_qr"])')

# 3. Bayar tunai
curl -s -X POST $BASE/bus/entries/$ID/pay/cash $H

# 4. Cetak struk
curl -s "$BASE/bus/receipt/$ID?autoprint=1" -o struk.html

# 5. Scan gate
curl -s -X POST $BASE/bus/gate/scan $H -H 'Content-Type: application/json' -d "{\"token\":\"$TOKEN\"}"

# 6. Keluar
curl -s -X POST $BASE/bus/entries/$ID/exit $H

# 7. Monitoring
curl -s "$BASE/bus/status/B%201234%20ABC" $H
curl -s "$BASE/bus/gate/$ID/events" $H
```

---

## 14. Testing

```bash
cd scripts/testing
./reset.sh
# jalankan server kedua di :3082 dengan BUS_DSN lokal (lihat §2.1)
BASE=http://127.0.0.1:3082 ./test_bus_masuk.sh
# ekspektasi: PASS=37 FAIL=0
```

Yang diuji: entry terdaftar/tidak terdaftar, snapshot asal/tujuan, bayar tunai, push emoney, inquiry, scan gate valid/salah, exit, tiga mode 24 jam, status/payments/log gate, struk 88mm.

Jangan jalankan test terhadap DB produksi (`192.168.110.3`).

---

## 15. Troubleshooting

| Gejala | Penyebab | Solusi |
|---|---|---|
| Endpoint bus balas 503 | `BUS_DSN` gagal konek | Perbaiki DSN / pastikan DB `ttpg_bus_masuk` ada |
| `terdaftar:false` pada nopol valid | Nopol di `tbl_bus` beda format (spasi/kasus) | Samakan format; server sudah uppercase |
| `ai_nopol` kosong | `hikvision_anpr_url` kosong/response bukan JSON | Isi config; cek `POST /bus/camera/capture` |
| Foto tidak muncul | Config URL snapshot kosong | Isi `hikvision_*_photo_url`; cek `anpr_error`/`body_error` |
| Gate tidak buka | `gate_open_url`/`gate_token` kosong | Isi config; lihat `gate_result` & `/bus/gate/:id/events` |
| QRIS `502 Invalid Merchant` | Kredensial/channel AINO production | Pakai dev/staging atau minta provisioning production |
| Webhook AINO `Amount Mismatch` | `amount` ≠ `bus_payments.nominal` | Samakan nominal transaksi |
| Entry gratis padahal harus bayar | Mode `calendar`/`rolling` | Set `mode_24j=setiap_masuk` |
| Struk QR kosong | CDN `qrcodejs` terblokir | Token tetap tampil sebagai teks; izinkan CDN atau self-host |

---

## 16. Catatan produksi

- DB produksi `ttpg_bus_masuk` sudah dibuat; tabel dibuat via AutoMigrate; config awal (`tarif=10000`, `mode_24j=rolling`, `payment_gateway=aino`, kredensial AINO, callback `/bus/webhooks/aino`) sudah di-seed.
- Kredensial AINO `QRS1510` saat ini **hanya berfungsi di dev/staging**; production menolak sampai channel/credentials production disediakan.
- Konfigurasi aktif: `aino_env=development` dan `aino_api_url` kosong → server memakai base URL development `https://svc-core-go-dev.ainosi.com`. Callback tetap `/bus/webhooks/aino` (config `payment_gateway_callback_url`), bukan `/payment/v1/finishNotify` milik service lain.
- Referensi config service eksternal memakai `HTTPTimeoutSec=8` — sudah sesuai timeout client AINO di `internal/payment/aino.go`. `PollIntervalMs=2000` belum dipakai; pengecekan status tersedia lewat `POST /bus/entries/:id/pay/query`.
- Payload mainless/gate masih placeholder — sesuaikan dengan JSON asli begitu tersedia; field tambahan otomatis masuk `raw_callback`.
- File bus lama (`internal/handler/bus_entry.go` dll + migration `021`–`023`) **tidak dipakai** (dead code, hardcode Rp10.000/Midtrans, FK salah).
- Roadmap & status fitur: [`docs/roadmap.md`](roadmap.md). Dokumentasi API umum: [`docs/api.md`](api.md).
