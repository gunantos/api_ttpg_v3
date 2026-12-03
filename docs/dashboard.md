# Dashboard TTPG (Admin Console)

Dashboard diakses lewat `GET /admin` (cookie `ttpg_token`) atau tombol Dashboard di sidebar. UI memakai **Tailwind CSS** + **Chart.js 4.4.1** (`internal/admin/admin.html`).

## Menu

- **Dashboard** — ringkasan request, boarding, akun
- **Log Request**, **Device**, **Boarding Data**
- **Laporan & Monitoring**:
  - Penginapan → `/penginapan/reports/summary`
  - Bus Masuk → `/bus/reports/retribusi`
  - Bus Parkir → `/bus/parkir/reports/retribusi`
  - Performa & Log → `/activity/logs`

## Filter global

`reportFrom`, `reportTo` (default 30 hari terakhir), `reportGroup` (opsi menyesuaikan view), tombol **Terapkan**, **Ekspor CSV**, **Ekspor XLSX**. Ekspor memakai `fetch` dengan header `Authorization: Bearer <ttpg_token>` lalu Blob download.

## Data yang ditampilkan

| View | KPI | Grafik |
|---|---|---|
| Penginapan | Pendapatan lunas, total tamu, check-in, okupansi | bar nominal per grup |
| Bus Masuk | Entry, lunas, gratis 24 jam, nominal | doughnut status |
| Bus Parkir | Entry, lunas, hari mengendap, nominal | bar entry & durasi |
| Performa | sukses/gagal request | doughnut + tabel aktivitas |

Semua endpoint laporan mengembalikan format standar `{success,message,data,pagination}` dengan `data.summary` + `data.data`.

Catatan: halaman `admin.html` di-embed dalam binary — rebuild/restart server diperlukan setelah mengubahnya.
