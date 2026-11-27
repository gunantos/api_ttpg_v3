-- 025_upgrade_payments_qr_string.sql
-- Perbesar qr_string agar menampung paymentContent AINO (maks 4096).
-- Idempoten.
ALTER TABLE payments MODIFY COLUMN qr_string VARCHAR(4096) NULL;
