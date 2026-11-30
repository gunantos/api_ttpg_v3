-- 027_create_pusdatin_indexes.sql
-- Index untuk endpoint /pusdatin (filter tanggal, id_po, trayek_id).
-- Jalankan sekali pada DB produksi ttpg; cek SHOW INDEX sebelum menjalankan ulang.
ALTER TABLE terminal_retribusi
  ADD INDEX idx_retribusi_tanggal (tanggal),
  ADD INDEX idx_retribusi_po (id_po),
  ADD INDEX idx_retribusi_trayek (trayek_id);

ALTER TABLE terminal_jadwal
  ADD INDEX idx_jadwal_tanggal (tanggal),
  ADD INDEX idx_jadwal_po (id_po),
  ADD INDEX idx_jadwal_trayek (trayek_id);
