# Integrasi AINO — QRIS MPM & Virtual Account

Dokumen ini menjelaskan integrasi **AINO Payment Gateway** (QRIS MPM + Virtual Account) pada modul penginapan TTPG, mencakup konfigurasi, alur, endpoint, payload, dan pemetaan status.

Kode terkait:

- `internal/payment/aino.go` — implementasi provider (Generate, Query, Finish Notify)
- `internal/payment/payment.go` — interface `Gateway` / `QueryGateway`
- `internal/handler/penginapan_gateway.go` — handler `pay`, `query`, dan webhook
- `migrations/mysql/024_upgrade_payments_aino.sql` — kolom tambahan tabel `payments`
- `migrations/mysql/025_upgrade_payments_qr_string.sql` — perbesar `qr_string` ke 4096

---

## 1. Base URL & Autentikasi

| Environment | Base URL |
|---|---|
| Development | `https://svc-core-go-dev.ainosi.com` |
| Staging | `https://svc-core-go-stg.ainosi.com` |
| Production | `https://apg.ainosi.com` |

- Semua request: `Content-Type: application/json`, `Accept: application/json`
- Autentikasi: **Basic Auth**
  `Authorization: Basic Base64(merchant_code:secret_key)`
- Timeout HTTP client TTPG: **8 detik** per request

---

## 2. Konfigurasi TTPG

Provider dipilih lewat config DB `ttpg_penginapan.configs` (key → value). Semua diisi via `POST /penginapan/configs` atau `PUT /penginapan/configs/:id`.

| Key | Wajib | Keterangan |
|---|---|---|
| `payment_gateway` | ya | Isi `aino` untuk mengaktifkan |
| `aino_merchant_code` | ya | Merchant code dari AINO (bagian kiri Basic auth) |
| `aino_secret_key` | ya | Secret key dari AINO (bagian kanan Basic auth) |
| `aino_env` | tidak | `development` (default) / `staging` / `production` — memilih base URL bila `aino_api_url` kosong. Saat ini produksi memakai `development` karena merchant `QRS1510` belum aktif di `apg.ainosi.com` |
| `aino_api_url` | tidak | Override base URL (mock/test) |
| `payment_gateway_callback_url` | ya | Dikirim sebagai field `callback`; wajib URL HTTPS yang valid, maks 100 karakter |

Contoh:

```http
POST /penginapan/configs
Authorization: Bearer <JWT admin>
Content-Type: application/json

{"key_configs":"payment_gateway","value_configs":"aino"}
```

```http
POST /penginapan/configs
Authorization: Bearer <JWT admin>
Content-Type: application/json

{"key_configs":"aino_merchant_code","value_configs":"merchant-code"}
```

```http
POST /penginapan/configs
Authorization: Bearer <JWT admin>
Content-Type: application/json

{"key_configs":"aino_secret_key","value_configs":"secret-key"}
```

```http
POST /penginapan/configs
Authorization: Bearer <JWT admin>
Content-Type: application/json

{"key_configs":"aino_env","value_configs":"development"}
```

```http
POST /penginapan/configs
Authorization: Bearer <JWT admin>
Content-Type: application/json

{"key_configs":"payment_gateway_callback_url","value_configs":"https://domain-anda.com/penginapan/webhooks/aino"}
```

Cek status konfigurasi:

```http
GET /penginapan/payment-gateway
→ {"success":true,"data":{"provider":"aino","configured":true,"env":"development","webhook_path":"/penginapan/webhooks/aino"}}
```

`configured:false` berarti kredensial belum lengkap — frontend sebaiknya menyembunyikan opsi bayar gateway.

---

## 3. Alur End-to-End

1. Check-in membuat `payment` dengan `status = "pending"`.
2. Frontend memanggil `POST /penginapan/payments/:id/pay`.
   - TTPG memanggil AINO **Generate QRIS/VA** (`POST /payment/v1/request`).
   - TTPG menyimpan `gateway`, `external_id`, `gateway_reference_no`, `payment_type`, `qr_string` atau `va_number`/`va_bank`, `gateway_status = "pending"`, `gateway_expires_at`.
3. Frontend menampilkan QR (`qr_string`) atau nomor VA (`va_number`) ke tamu.
4. Tamu membayar.
5. AINO mengirim **Finish Notify** ke `POST /penginapan/webhooks/aino`.
   - Status `paid` → payment `lunas` + `paid_at`.
6. (Opsional) Frontend memanggil `POST /penginapan/payments/:id/query` untuk memastikan status final.
7. Setelah lunas → buka struk `GET /penginapan/payments/:id/receipt?autoprint=1`.

---

## 4. Generate QRIS/VA

### Endpoint TTPG

```http
POST /penginapan/payments/:id/pay
Authorization: Bearer <JWT>
Content-Type: application/json
```

Body opsional (default QRIS bila kosong):

```json
{"type":"qris"}
```

Virtual Account:

```json
{"type":"va","bank":"bca"}
```

Nilai `bank`: `bca` | `bni` | `bri` | `mandiri`.
Alternatif: kirim `{"payment_type":"va_bni"}` atau e-wallet `{"payment_type":"ewallet_ovo"}`.

### Request ke AINO (dibuat otomatis oleh TTPG)

```http
POST {aino_api_url}/payment/v1/request
Authorization: Basic Base64(merchant_code:secret_key)
Content-Type: application/json

{
  "payment_type": "qr",
  "transaction_details": {
    "order_id": "TPG-PAY-3-1730000000",
    "gross_amount": 180000
  },
  "callback": "https://domain-anda.com/penginapan/webhooks/aino"
}
```

Pemetaan `payment_type`:

| Body TTPG | payment_type AINO |
|---|---|
| `{"type":"qris"}` / kosong | `qr` |
| `{"type":"va","bank":"bca"}` | `va_bca` |
| `{"type":"va","bank":"bni"}` | `va_bni` |
| `{"type":"va","bank":"bri"}` | `va_bri` |
| `{"type":"va","bank":"mandiri"}` | `va_mandiri` |
| `{"payment_type":"ewallet_ovo"}` | `ewallet_ovo` |

### Response AINO

```json
{
  "responseCode": "2004700",
  "responseMessage": "Successful",
  "referenceNo": "61120260208201224",
  "partnerReferenceNo": "TPG-PAY-3-1730000000",
  "expiryDate": "2026-02-08T20:22:24+07:00",
  "paymentType": "qr",
  "amount": {"value": 180000, "currency": "IDR"},
  "additionalInfo": {"callbackUrl": "https://domain-anda.com/penginapan/webhooks/aino"},
  "paymentContent": "00020101021226570011ID.DANA.WWW..."
}
```

`paymentContent` = QR string (untuk `qr`) **atau** nomor VA (untuk `va_*`), maks **4096** karakter.

Response code Generate:

| responseCode | Arti | Tindakan |
|---|---|---|
| `2004700` | Successful | Sukses |
| `4004701` | Invalid Field Format | Gagal — perbaiki parameter |
| `4004702` | Invalid Mandatory Field | Gagal — lengkapi parameter wajib |
| `4044708` | Invalid Merchant | Gagal — cek kredensial merchant |

### Response TTPG

QRIS:

```json
{"success":true,"data":{"payment_id":3,"provider":"aino","external_id":"TPG-PAY-3-1730000000","payment_type":"qr","reference_no":"61120260208201224","qr_string":"000201010212...","gateway_status":"pending","expires_at":"2026-02-08T20:22:24+07:00"}}
```

VA:

```json
{"success":true,"data":{"payment_id":3,"provider":"aino","external_id":"TPG-PAY-3-1730000000","payment_type":"va_bca","reference_no":"61120260208201224","va_number":"8808123456789012","va_bank":"bca","gateway_status":"pending","expires_at":"2026-02-08T20:22:24+07:00"}}
```

- Idempoten: tagihan `pending` yang belum kedaluwarsa dikembalikan tanpa charge ulang.
- `409` bila payment sudah `lunas`/`batal`.
- `502 GATEWAY_ERROR` bila AINO menolak / tidak terjangkau.

---

## 5. Query Payment (Inquiry)

### Endpoint TTPG

```http
POST /penginapan/payments/:id/query
Authorization: Bearer <JWT>
```

TTPG mengirim ke AINO:

```http
POST {aino_api_url}/payment/v1/inquiry
Authorization: Basic Base64(merchant_code:secret_key)
Content-Type: application/json

{
  "order_id": "TPG-PAY-3-1730000000",
  "reference_no": "61120260208201224"
}
```

Response AINO (dua varian yang diterima TTPG):

```json
{
  "responseCode": "2005500",
  "responseMessage": "Successful",
  "referenceNumber": "61120260208201224",
  "partnerReferenceNumber": "TPG-PAY-3-1730000000",
  "amount": {"value": 180000, "currency": "IDR"},
  "transactionStatusDesc": "paid",
  "paidTime": "2026-02-08T20:20:24+07:00"
}
```

```json
{
  "responseCode": "2004700",
  "responseMessage": "Successful",
  "referenceNumber": "61120260208201224",
  "partnerReferenceNumber": "TPG-PAY-3-1730000000",
  "amount": {"value": "1000", "currency": "IDR"},
  "statusCode": "1",
  "statusLabel": "pending"
}
```

Response code Query:

| responseCode | Arti |
|---|---|
| `2005500` | Successful (format spec) |
| `2004700` | Successful (varian environment dev) |
| `4005501` | Invalid Field Format |
| `4005502` | Invalid Mandatory Field |

Pemetaan status (dibaca dari `transactionStatusDesc`, lalu `statusLabel`/`statusCode`):

| Field / kode | Status TTPG |
|---|---|
| `paid` / `00` / `02` / statusCode `3` | lunas |
| `pending` / `01` / statusCode `1` | pending |
| `fail` / `failed` / `05` / `07` / statusCode `4`,`5` | failed |
| `expired` / statusCode `2` | expired |

Response TTPG:

```json
{"success":true,"message":"Status pembayaran diperbarui","data":{"payment_id":3,"provider":"aino","status":"paid","gateway_status":"paid","amount":180000,"paid_at":"2026-02-08T20:20:24+07:00"}}
```

Error TTPG:

- `409 NO_GATEWAY_ORDER` — payment belum punya tagihan gateway.
- `400 QUERY_UNSUPPORTED` — provider tidak mendukung inquiry.
- `502 GATEWAY_ERROR` — AINO gagal / tidak terjangkau.

---

## 6. Finish Notify (Webhook dari AINO)

```http
POST /penginapan/webhooks/aino
Content-Type: application/json
```

Endpoint **public** (tanpa auth), tidak perlu dipanggil frontend.

### Body

| Field | Tipe | Wajib | Keterangan |
|---|---|---|---|
| `referenceNo` | string | ya | Nomor referensi dari AINO |
| `acquireReferenceNo` | string | ya | Nomor referensi issuer/acquirer |
| `orderId` | string | ya | Harus sama dengan `order_id` saat generate (external_id TTPG) |
| `orderDate` | string | ya | `yyyy-MM-dd HH:mm:ss` |
| `paymentType` | string | ya | Contoh `QRIS`, `Virtual Account` |
| `amount` | string | ya | Nominal transaksi |
| `statusCode` | string | ya | `1` pending, `2` expired, `3` paid, `4` failed, `5` canceled |
| `statusLabel` | string | ya | `pending` / `expired` / `paid` / `fail` / `canceled` |

Contoh:

```json
{
  "referenceNo": "61120260208201224",
  "acquireReferenceNo": "ACQ-1",
  "orderId": "TPG-PAY-3-1730000000",
  "orderDate": "2026-02-08 20:22:24",
  "paymentType": "QRIS",
  "amount": "180000",
  "statusCode": "3",
  "statusLabel": "paid"
}
```

### Pemrosesan TTPG

| statusCode | statusLabel | Aksi |
|---|---|---|
| `3` | `paid` | payment `lunas`, `paid_at` diisi (dari `orderDate`) |
| `1` | `pending` | update `gateway_status` saja |
| `2` | `expired` | update `gateway_status` saja |
| `4` | `fail` | update `gateway_status` saja |
| `5` | `canceled` | update `gateway_status` saja |

Validasi:
- `orderId` harus cocok dengan `payments.external_id` → jika tidak: `400 Invalid Order ID`.
- `amount` harus sama dengan `payments.amount` → jika beda: `400 Amount Mismatch`.
- Webhook ganda saat sudah `lunas` → tetap `200` (idempoten).

### Response (format AINO, bukan format standar TTPG)

```json
{"responseCode":"200","responseMessage":"Successful"}
```

Kegagalan:

```json
{"responseCode":"400","responseMessage":"Invalid Order ID"}
```
```json
{"responseCode":"400","responseMessage":"Amount Mismatch"}
```
```json
{"responseCode":"400","responseMessage":"Gateway Not Configured"}
```

> Spec Finish Notify AINO **tidak menyertakan signature**. Pengamanan mengandalkan `orderId` unik (`external_id`) + kecocokan `amount`. Pastikan endpoint webhook hanya dapat diakses dari jaringan yang dipercaya bila memungkinkan.

---

## 7. Pemetaan Status

| Kondisi | `payments.status` | `payments.gateway_status` |
|---|---|---|
| Generate sukses | `pending` | `pending` |
| Finish Notify paid / Query paid | `lunas` | `paid` |
| Finish Notify pending / Query pending | `pending` | `pending` |
| Finish Notify expired | `pending` | `expired` |
| Finish Notify failed/canceled, Query fail | `pending` | `failed` (atau label asli) |

`paid_at` diisi saat status menjadi `lunas`.

---

## 8. Kolom Baru pada `payments`

| Kolom | Tipe | Keterangan |
|---|---|---|
| `gateway_reference_no` | VARCHAR(64) | `referenceNo` dari AINO (dipakai untuk inquiry) |
| `payment_type` | VARCHAR(20) | `qr` / `va_bca` / `va_bni` / `va_bri` / `va_mandiri` / `ewallet_*` |
| `va_number` | VARCHAR(64) | Nomor VA (khusus VA) |
| `va_bank` | VARCHAR(20) | Bank VA (`bca`/`bni`/`bri`/`mandiri`) |

Kolom dibuat otomatis oleh AutoMigrate; untuk DB lama jalankan `migrations/mysql/024_upgrade_payments_aino.sql` dan `025_upgrade_payments_qr_string.sql`.

---

## 9. Troubleshooting

| Gejala | Penyebab | Solusi |
|---|---|---|
| `404 NOT_CONFIGURED` | `payment_gateway` belum `aino` / kredensial kosong | Isi config AINO |
| `502 GATEWAY_ERROR` + `Invalid Merchant` | `aino_merchant_code`/`secret_key` salah | Cek dashboard AINO |
| `502 GATEWAY_ERROR` + `Invalid Mandatory Field` | `payment_gateway_callback_url` kosong / field kurang | Isi callback URL HTTPS |
| `400 Gateway Not Configured` di webhook | Kredensial belum diset saat webhook masuk | Lengkapi config lalu minta AINO kirim ulang |
| `400 Invalid Order ID` | `orderId` webhook ≠ `external_id` | Pastikan AINO memakai `order_id` dari generate |
| `400 Amount Mismatch` | Nominal webhook ≠ `payment.amount` | Cek nominal transaksi |
| `409 NO_GATEWAY_ORDER` saat query | Payment belum di-charge | `POST /payments/:id/pay` dulu |
| QR/VA tidak muncul | Response tidak punya `paymentContent` | Cek log gateway; hubungi AINO |

---

## 10. Contoh cURL

```bash
BASE=http://localhost:3080
TOKEN=<JWT>

# QRIS
curl -s -X POST "$BASE/penginapan/payments/3/pay" \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"type":"qris"}'

# VA BCA
curl -s -X POST "$BASE/penginapan/payments/3/pay" \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"type":"va","bank":"bca"}'

# Inquiry
curl -s -X POST "$BASE/penginapan/payments/3/query" \
  -H "Authorization: Bearer $TOKEN"

# Simulasi Finish Notify
curl -s -X POST "$BASE/penginapan/webhooks/aino" \
  -H "Content-Type: application/json" \
  -d '{"referenceNo":"REF-1","acquireReferenceNo":"ACQ-1","orderId":"TPG-PAY-3-1730000000","orderDate":"2026-02-08 20:22:24","paymentType":"QRIS","amount":"180000","statusCode":"3","statusLabel":"paid"}'
```
