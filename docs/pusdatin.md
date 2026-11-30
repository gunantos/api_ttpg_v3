# API Pusdatin — Kedatangan & Keberangkatan Bus

Dokumen ini menjelaskan endpoint `GET /pusdatin/kedatangan` dan `GET /pusdatin/keberangkatan` untuk mengambil data operasional terminal dari DB `ttpg`.

- **Kedatangan** → `ttpg.terminal_retribusi` (544.880 baris)
- **Keberangkatan** → `ttpg.terminal_jadwal` (545.372 baris)

Keduanya memakai format response standar `{success, message, data, pagination}` dan autentikasi **API key khusus pusdatin**.

Versi dokumen siap cetak: [`pusdatin-api.docx`](pusdatin-api.docx) (Word) dan [`pusdatin-api.pdf`](pusdatin-api.pdf) (PDF). Kedua file di repo **sengaja meredaksi secret key** — key asli tersimpan di `ttpg_users.user.secret_key` (`pusdatin`) dan tidak boleh masuk repository.

---

## 1. Autentikasi

Key dibuat sebagai user khusus di `ttpg_users` (bukan superkey `API_KEY`):

| Item | Nilai |
|---|---|
| User | `pusdatin` (`ttpg_users.user.id = 1011`) |
| Secret key | `<key khusus, 32 karakter hex — disimpan hanya di DB>` |
| Header | `X-API-Key: <secret>` (alias `X-ttpg-key`) |
| Rule | `api_url` id 130 (`/pusdatin/kedatangan`) & 131 (`/pusdatin/keberangkatan`), `method=get`, `authorization=api_key` |
| Izin | `user.allowed` dan `access.id_api` memuat `130;131`, `block='n'`, `allow='y'` |

Superkey env `API_KEY` tetap dapat mengakses (perilaku `AuthMiddleware` yang sudah ada). User lain tanpa izin akan mendapat `403`.

Error auth: `401` untuk key kosong/salah, `403` untuk skema/akses tidak sesuai.

---

## 2. Endpoint

### `GET /pusdatin/kedatangan`

Sumber: `terminal_retribusi`.

### `GET /pusdatin/keberangkatan`

Sumber: `terminal_jadwal`.

### Query parameter

| Param | Tipe | Keterangan |
|---|---|---|
| `tanggal_from` | `YYYY-MM-DD` | Filter `tanggal >= 00:00:00` pada tanggal tersebut |
| `tanggal_to` | `YYYY-MM-DD` | Filter `tanggal < 00:00:00` hari berikutnya (inclusive) |
| `id_po` | string | Filter persis `id_po` |
| `trayek_id` | int > 0 | Filter persis `trayek_id` |
| `nopol` | string | Filter `UPPER(tbl_bus.nopol) = UPPER(nopol)` (via `kode` bus) |
| `page` | int ≥ 1 | Default `1` |
| `limit` | 1–1000 | Default `100` |

> Tidak ada filter tanggal → query melakukan scan pada ratusan ribu baris (index tersedia, tetapi tetap sebaiknya gunakan rentang tanggal).

---

## 3. Contoh request & response

```http
GET /pusdatin/kedatangan?tanggal_from=2026-11-20&tanggal_to=2026-11-21&id_po=PO009&page=1&limit=100
X-API-Key: <secret>
```

```json
{
  "success": true,
  "message": "Data kedatangan bus",
  "data": [
    {
      "id": 11,
      "kode": "B000300",
      "tanggal": "2020-02-05 00:00:00",
      "jam": "11:15:00",
      "status": "1",
      "pnp": 5,
      "retribusi_bus": 0,
      "id_po": "PO009",
      "nama_po": "ARIMBI",
      "trayek_id": 3,
      "kode_trayek": "0000000000",
      "asal_id": 18,
      "asal": "Jakarta Timur",
      "asal_nama_terminal": "...",
      "tujuan_id": 643,
      "tujuan": "Merak",
      "tujuan_nama_terminal": "...",
      "rute": "...",
      "nopol": ""
    }
  ],
  "pagination": {"page": 1, "limit": 100, "total": 1537, "total_pages": 16}
}
```

Semua field hasil join **flat di root** — tidak ada objek `po`, `trayek`, atau `bus`.

Keberangkatan menambahkan field `jadwal` dan `gate`, tanpa `retribusi_bus`:

```json
{"id":10,"kode":"B000300","tanggal":"2020-02-03 00:00:00","jam":"09:30:00",
 "status":"2","pnp":0,"jadwal":"1","gate":"1","id_po":"PO009","nama_po":"ARIMBI",
 "trayek_id":3,"kode_trayek":"0000000000","asal_id":18,"asal":"Jakarta Timur",
 "asal_nama_terminal":"...","tujuan_id":643,"tujuan":"Merak",
 "tujuan_nama_terminal":"...","rute":"...","nopol":""}
```

---

## 4. Relasi & join

| Field | Join |
|---|---|
| `id_po`, `nama_po` | `terminal_retribusi.id_po` / `terminal_jadwal.id_po` → `tbl_po.id_po` |
| `trayek_id`, `kode_trayek`, `rute` | `trayek_id` → `terminal_trayek_main.id` |
| `asal_id`, `asal`, `asal_nama_terminal` | `terminal_trayek_main.asal` → `tbl_tujuan.id_tujuan` |
| `tujuan_id`, `tujuan`, `tujuan_nama_terminal` | `terminal_trayek_main.tujuan` → `tbl_tujuan.id_tujuan` |
| `nopol` | `kode` → `tbl_bus.kode` (index `kode`) |

Semua join memakai `LEFT JOIN` — baris tidak hilang bila master tidak ditemukan. Field hasil join yang kosong dikembalikan sebagai string kosong / `0`; `nopol` berupa string kosong bila bus dengan `kode` tersebut tidak ada.

---

## 5. Urutan & pagination

- Urutan: `tanggal DESC`, `jam DESC`, `id DESC`.
- `total` dihitung dengan filter yang sama (tanpa `LIMIT`).
- `total_pages = ceil(total / limit)`; `total = 0` → `total_pages = 0` dan `data = []`.

---

## 6. Kode error

| HTTP | Penyebab |
|---|---|
| 400 | `tanggal_from`/`tanggal_to` bukan `YYYY-MM-DD`; `trayek_id` bukan angka positif; `page` bukan angka positif; `limit` di luar 1–1000 |
| 401 | Header API key tidak ada / tidak valid |
| 403 | Skema bukan `api_key` atau user tidak memiliki izin rule 130/131 |
| 500 | Query DB gagal |
| 503 | `db.DB` (DB `ttpg`) tidak tersedia |

---

## 7. Performa & index

Migration `migrations/mysql/027_create_pusdatin_indexes.sql` menambahkan index pada DB produksi:

- `terminal_retribusi`: `idx_retribusi_tanggal`, `idx_retribusi_po`, `idx_retribusi_trayek`
- `terminal_jadwal`: `idx_jadwal_tanggal`, `idx_jadwal_po`, `idx_jadwal_trayek`

`EXPLAIN` filter tanggal memakai `idx_retribusi_tanggal` (bukan full scan). `tbl_bus.kode` sudah memiliki index `kode`.

---

## 8. Testing

```bash
cd scripts/testing
./reset.sh                       # seed terminal_retribusi & terminal_jadwal + user pusdatin lokal
# server test :3082 dengan DSN lokal
BASE=http://127.0.0.1:3082 ./test_pusdatin.sh
# ekspektasi: PASS=35 FAIL=0
```

Yang diuji: auth 401/403, join PO/trayek/asal/tujuan/nopol **dalam format flat**, filter tanggal/from/to/id_po/trayek_id/nopol, pagination, field khusus keberangkatan, validasi parameter, dan superkey.

Jangan arahkan test ke DB produksi (`192.168.110.3`).

---

## 9. Catatan

- Key pusdatin **jangan** disimpan di repo/log aplikasi; hanya di `ttpg_users.user.secret_key`.
- `ttpg_users.logs` mencatat `api_key` yang dipakai (dipotong 40 karakter) — perilaku auth existing.
- File: `internal/handler/pusdatin.go`, `internal/routes/routes.go`, `migrations/mysql/027_create_pusdatin_indexes.sql`.
