CREATE TABLE tbl_tujuan (
  id_tujuan INT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  provinsi VARCHAR(50) NOT NULL DEFAULT '',
  tujuan VARCHAR(100) NOT NULL,
  kawasan VARCHAR(50) NOT NULL DEFAULT '',
  kode_tujuan VARCHAR(20) NOT NULL DEFAULT '',
  nama_terminal VARCHAR(100) NOT NULL DEFAULT '',
  create_date DATETIME NULL,
  update_date DATETIME NULL,
  UNIQUE KEY uq_tujuan (tujuan)
) ENGINE=InnoDB;

CREATE TABLE tbl_po (
  id_po INT NOT NULL PRIMARY KEY,
  nama_po VARCHAR(100) NOT NULL DEFAULT '',
  nama_singkat VARCHAR(50) NOT NULL DEFAULT '',
  pt_po VARCHAR(100) NOT NULL DEFAULT '',
  almt_po VARCHAR(255) NOT NULL DEFAULT '',
  tlp_po VARCHAR(30) NOT NULL DEFAULT '',
  gambar_po VARCHAR(255) NOT NULL DEFAULT '',
  email VARCHAR(100) NOT NULL DEFAULT '',
  kode_perusahaan VARCHAR(30) NOT NULL DEFAULT '',
  no_sk VARCHAR(50) NOT NULL DEFAULT '',
  exp_sk VARCHAR(30) NOT NULL DEFAULT '',
  is_active INT NOT NULL DEFAULT 1,
  create_date DATETIME NULL,
  update_date DATETIME NULL
) ENGINE=InnoDB;

CREATE TABLE terminal_boardingpass (
  id INT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  noreg VARCHAR(50) NOT NULL,
  ticket_id VARCHAR(50) NULL,
  id_po VARCHAR(20) NOT NULL DEFAULT '',
  id_tujuan INT NULL,
  nopol VARCHAR(30) NOT NULL DEFAULT '',
  tanggal_berangkat DATE NOT NULL,
  jam_berangkat TIME NOT NULL,
  nama_pnp VARCHAR(150) NOT NULL DEFAULT '',
  sex_pnp VARCHAR(10) NULL,
  fungsi VARCHAR(30) NULL,
  gate_id INT NULL,
  device_id VARCHAR(100) NULL,
  time_tab DATETIME NULL,
  id_user VARCHAR(50) NULL,
  retribusi INT NOT NULL DEFAULT 0,
  count_scan INT NULL,
  pembelian_dari VARCHAR(100) NULL,
  ktp_photo VARCHAR(250) NULL,
  ticket_photo VARCHAR(250) NULL,
  created DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated DATETIME NULL,
  deleted DATETIME NULL,
  UNIQUE KEY uq_noreg (noreg),
  KEY idx_ticket (ticket_id),
  KEY idx_fungsi_tgl (fungsi, tanggal_berangkat)
) ENGINE=InnoDB;

INSERT INTO tbl_tujuan (provinsi, tujuan, kawasan, kode_tujuan, nama_terminal) VALUES
  ('JK', 'Jakarta', 'JK', 'JKT', 'Terminal Pulogebang'),
  ('BT', 'Bekasi', 'BT', 'BKS', 'Terminal Bekasi'),
  ('JB', 'Bandung', 'JB', 'BDG', 'Terminal Cicaheum'),
  ('JT', 'Semarang', 'JT', 'SMG', 'Terminal Terboyo');

INSERT INTO tbl_po (id_po, nama_po, nama_singkat) VALUES
  (1, 'PO Contoh Utama', 'PO001'),
  (28, 'Damri', 'PO028'),
  (122, 'PO Loket Eksternal', 'PO122');

INSERT INTO terminal_boardingpass
  (noreg, ticket_id, id_po, id_tujuan, nopol, tanggal_berangkat, jam_berangkat,
   nama_pnp, sex_pnp, fungsi, gate_id, device_id, time_tab, retribusi, count_scan,
   pembelian_dari, created, updated)
VALUES
  ('SCAN001', 'TKT-001', 'PO001', 1, 'B 1111 XY', CURDATE(), '08:00:00',
   'Budi Santoso', 'L', 'checkin', NULL, NULL, NULL, 0, 0,
   'loket', NOW(), NOW()),
  ('EXPIRE01', 'TKT-002', 'PO001', 1, 'B 2222 XY', CURDATE(), '09:00:00',
   'Siti Aminah', 'P', 'gatein', 1, '10.0.0.1', DATE_SUB(NOW(), INTERVAL 10 MINUTE), 0, 1,
   'loket', NOW(), NOW()),
  ('MAXSCAN1', 'TKT-003', 'PO001', 1, 'B 3333 XY', CURDATE(), '10:00:00',
   'Andi Wijaya', 'L', 'gatein', 1, '10.0.0.1', NOW(), 0, 5,
   'loket', NOW(), NOW()),
  ('OLDDATE1', 'TKT-004', 'PO001', 1, 'B 4444 XY', DATE_SUB(CURDATE(), INTERVAL 1 DAY), '11:00:00',
   'Rina Marlina', 'P', 'checkin', NULL, NULL, NULL, 0, 0,
   'loket', NOW(), NOW());

CREATE TABLE IF NOT EXISTS tbl_bus (
  id_bus INT(11) NOT NULL AUTO_INCREMENT PRIMARY KEY,
  kode VARCHAR(10) NOT NULL DEFAULT '',
  nopol VARCHAR(20) NOT NULL DEFAULT '',
  id_po VARCHAR(10) NOT NULL DEFAULT '',
  nm_perusahaan VARCHAR(50) NOT NULL DEFAULT '',
  trayek1 VARCHAR(50) NOT NULL DEFAULT '',
  trayek2 VARCHAR(50) NOT NULL DEFAULT '',
  jenis_bus ENUM('ac','eco') NOT NULL DEFAULT 'eco',
  pnp INT(11) NOT NULL DEFAULT 0,
  status CHAR(1) NOT NULL DEFAULT '1',
  trayek_main_id INT(11) NULL,
  UNIQUE KEY uq_bus_kode (kode)
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS terminal_trayek_main (
  id INT(11) NOT NULL AUTO_INCREMENT PRIMARY KEY,
  kode_trayek VARCHAR(35) NOT NULL DEFAULT '',
  asal INT(11) NOT NULL DEFAULT 0,
  tujuan INT(11) NOT NULL DEFAULT 0,
  rute TEXT NULL,
  panjang INT(11) NOT NULL DEFAULT 0,
  status CHAR(1) NOT NULL DEFAULT '1'
) ENGINE=InnoDB;

INSERT IGNORE INTO terminal_trayek_main (id, kode_trayek, asal, tujuan, rute, panjang) VALUES
  (1, 'T01-JKT-BKS', 1, 2, 'Jakarta - Bekasi', 30);

INSERT IGNORE INTO tbl_bus (id_bus, kode, nopol, id_po, nm_perusahaan, trayek1, trayek2, jenis_bus, pnp, status, trayek_main_id) VALUES
  (1, 'BUS001', 'B 1234 ABC', 'PO001', 'PO Contoh Utama', 'Jakarta', 'Bekasi', 'ac', 50, '1', 1);

CREATE TABLE IF NOT EXISTS terminal_retribusi (
  id INT(11) NOT NULL AUTO_INCREMENT PRIMARY KEY,
  trayek_id INT(11) NOT NULL DEFAULT 0,
  id_po VARCHAR(50) NULL,
  kode VARCHAR(150) NULL,
  tanggal DATETIME NULL,
  jam TIME NULL,
  status CHAR(1) NOT NULL DEFAULT '0',
  pnp INT(11) NOT NULL DEFAULT 0,
  retribusi_bus INT(11) NOT NULL DEFAULT 0,
  KEY idx_retribusi_tanggal (tanggal),
  KEY idx_retribusi_po (id_po),
  KEY idx_retribusi_trayek (trayek_id)
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS terminal_jadwal (
  id INT(11) NOT NULL AUTO_INCREMENT PRIMARY KEY,
  trayek_id INT(11) NOT NULL DEFAULT 0,
  id_po VARCHAR(150) NULL,
  kode VARCHAR(10) NULL,
  tanggal DATETIME NULL,
  jam TIME NULL,
  status CHAR(1) NOT NULL DEFAULT '0',
  jadwal CHAR(1) NOT NULL DEFAULT '0',
  gate VARCHAR(25) NULL,
  pnp INT(11) NOT NULL DEFAULT 0,
  KEY idx_jadwal_tanggal (tanggal),
  KEY idx_jadwal_po (id_po),
  KEY idx_jadwal_trayek (trayek_id)
) ENGINE=InnoDB;

INSERT IGNORE INTO terminal_retribusi (id,trayek_id,id_po,kode,tanggal,jam,status,pnp,retribusi_bus) VALUES
  (1,1,'1','BUS001','2026-11-20 08:00:00','08:15:00','1',5,10000),
  (2,1,'1','BUS001','2026-11-21 09:00:00','09:30:00','1',7,10000);
INSERT IGNORE INTO terminal_jadwal (id,trayek_id,id_po,kode,tanggal,jam,status,jadwal,gate,pnp) VALUES
  (1,1,'1','BUS001','2026-11-20 17:00:00','17:15:00','2','1','3',5),
  (2,1,'1','BUS001','2026-11-21 18:00:00','18:30:00','2','2','4',7);
