-- Upgrade payments: dukungan payment gateway AINO (QRIS MPM + VA).
-- AutoMigrate juga menambahkan kolom ini; jalankan manual di produksi bila perlu.
ALTER TABLE payments
  ADD COLUMN gateway_reference_no VARCHAR(64) NULL AFTER external_id,
  ADD KEY idx_payments_gateway_ref (gateway_reference_no),
  ADD COLUMN payment_type VARCHAR(20) NULL AFTER gateway_reference_no,
  ADD COLUMN va_number VARCHAR(64) NULL AFTER payment_type,
  ADD COLUMN va_bank VARCHAR(20) NULL AFTER va_number;
