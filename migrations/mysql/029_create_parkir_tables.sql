-- 029_create_parkir_tables.sql
-- Modul bus parkir ngendap — tabel dengan prefix parkir_ di DB ttpg_bus_masuk.
CREATE TABLE IF NOT EXISTS parkir_entries (
  id INT(11) NOT NULL AUTO_INCREMENT,
  id_bus INT(11) NULL,
  id_po VARCHAR(50) NOT NULL DEFAULT '',
  nopol VARCHAR(20) NOT NULL,
  ai_nopol VARCHAR(20) NOT NULL DEFAULT '',
  sumber_nopol VARCHAR(10) NOT NULL DEFAULT 'manual',
  terdaftar TINYINT(1) NOT NULL DEFAULT 0,
  keterangan VARCHAR(250) NOT NULL DEFAULT '',
  asal_id INT(11) NULL,
  asal VARCHAR(100) NOT NULL DEFAULT '',
  tujuan_id INT(11) NULL,
  tujuan VARCHAR(100) NOT NULL DEFAULT '',
  trayek_main_id INT(11) NULL,
  trayek_kode VARCHAR(35) NOT NULL DEFAULT '',
  jam_masuk DATETIME(3) NOT NULL,
  jam_keluar DATETIME(3) NULL,
  durasi_menit INT(11) NOT NULL DEFAULT 0,
  status VARCHAR(10) NOT NULL DEFAULT 'masuk',
  status_bayar VARCHAR(20) NOT NULL DEFAULT 'belum_bayar',
  metode_bayar VARCHAR(20) NOT NULL DEFAULT '',
  token_qr VARCHAR(100) NOT NULL,
  nopol_photo VARCHAR(250) NOT NULL DEFAULT '',
  bus_photo VARCHAR(250) NOT NULL DEFAULT '',
  petugas VARCHAR(100) NOT NULL DEFAULT '',
  created_at DATETIME(3) NULL,
  updated_at DATETIME(3) NULL,
  PRIMARY KEY (id),
  UNIQUE KEY uq_parkir_entries_token (token_qr),
  KEY idx_parkir_entries_nopol (nopol),
  KEY idx_parkir_entries_status (status),
  KEY idx_parkir_entries_jam (jam_masuk)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS parkir_payments (
  id INT(11) NOT NULL AUTO_INCREMENT,
  id_entry INT(11) NOT NULL,
  external_id VARCHAR(100) NOT NULL DEFAULT '',
  metode VARCHAR(20) NOT NULL DEFAULT '',
  nominal INT(11) NOT NULL DEFAULT 0,
  status VARCHAR(20) NOT NULL DEFAULT 'pending',
  gateway VARCHAR(20) NOT NULL DEFAULT '',
  gateway_reference_no VARCHAR(64) NOT NULL DEFAULT '',
  nomor_kartu VARCHAR(50) NOT NULL DEFAULT '',
  qr_string TEXT NULL,
  raw_callback TEXT NULL,
  expires_at DATETIME(3) NULL,
  paid_at DATETIME(3) NULL,
  created_at DATETIME(3) NULL,
  updated_at DATETIME(3) NULL,
  PRIMARY KEY (id),
  KEY idx_parkir_payments_entry (id_entry),
  KEY idx_parkir_payments_external (external_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS parkir_gate_events (
  id INT(11) NOT NULL AUTO_INCREMENT,
  id_entry INT(11) NOT NULL,
  event VARCHAR(20) NOT NULL DEFAULT '',
  token VARCHAR(100) NOT NULL DEFAULT '',
  hasil TEXT NULL,
  created_at DATETIME(3) NULL,
  PRIMARY KEY (id),
  KEY idx_parkir_gate_events_entry (id_entry)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

INSERT IGNORE INTO bus_configs (key_configs,value_configs,created_at,updated_at) VALUES
  ('parkir_tarif','10000',NOW(),NOW()),
  ('parkir_mode_24j','rolling',NOW(),NOW());
