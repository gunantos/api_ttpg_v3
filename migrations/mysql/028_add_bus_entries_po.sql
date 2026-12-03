-- 028_add_bus_entries_po.sql
-- Snapshot id_po untuk laporan retribusi bus (DB ttpg_bus_masuk).
ALTER TABLE bus_entries ADD COLUMN id_po VARCHAR(50) NOT NULL DEFAULT '' AFTER id_bus;
