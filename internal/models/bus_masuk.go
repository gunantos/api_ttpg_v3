package models

import "time"

type BusEntry struct {
	ID            int        `gorm:"primaryKey;column:id;type:int(11);autoIncrement" json:"id"`
	IDBus         *int       `gorm:"column:id_bus;type:int(11)" json:"id_bus"`
	IDPO          string     `gorm:"column:id_po;size:50" json:"id_po"`
	Nopol         string     `gorm:"column:nopol;size:20;not null;index:idx_bus_entries_nopol" json:"nopol"`
	AINopol       string     `gorm:"column:ai_nopol;size:20" json:"ai_nopol"`
	SumberNopol   string     `gorm:"column:sumber_nopol;size:10;default:'manual'" json:"sumber_nopol"`
	Terdaftar     *bool      `gorm:"column:terdaftar;type:tinyint(1)" json:"terdaftar"`
	Keterangan    string     `gorm:"column:keterangan;size:250" json:"keterangan"`
	AsalID        *int       `gorm:"column:asal_id;type:int(11)" json:"asal_id"`
	Asal          string     `gorm:"column:asal;size:100" json:"asal"`
	TujuanID      *int       `gorm:"column:tujuan_id;type:int(11)" json:"tujuan_id"`
	Tujuan        string     `gorm:"column:tujuan;size:100" json:"tujuan"`
	TrayekMainID  *int       `gorm:"column:trayek_main_id;type:int(11)" json:"trayek_main_id"`
	TrayekKode    string     `gorm:"column:trayek_kode;size:35" json:"trayek_kode"`
	JamMasuk      time.Time  `gorm:"column:jam_masuk;not null" json:"jam_masuk"`
	JamKeluar     *time.Time `gorm:"column:jam_keluar" json:"jam_keluar"`
	Status        string     `gorm:"column:status;size:10;default:'masuk';index:idx_bus_entries_status" json:"status"`
	StatusBayar   string     `gorm:"column:status_bayar;size:20;default:'belum_bayar'" json:"status_bayar"`
	MetodeBayar   string     `gorm:"column:metode_bayar;size:20" json:"metode_bayar"`
	TokenQR       string     `gorm:"column:token_qr;size:100;not null;uniqueIndex" json:"token_qr"`
	NopolPhoto    string     `gorm:"column:nopol_photo;size:250" json:"nopol_photo"`
	BusPhoto      string     `gorm:"column:bus_photo;size:250" json:"bus_photo"`
	Petugas       string     `gorm:"column:petugas;size:100" json:"petugas"`
	CreatedAt     time.Time  `gorm:"column:created_at;autoCreateTime" json:"created_at"`
	UpdatedAt     time.Time  `gorm:"column:updated_at;autoUpdateTime" json:"updated_at"`
}

func (BusEntry) TableName() string { return "bus_entries" }

type BusPayment struct {
	ID                int        `gorm:"primaryKey;column:id;type:int(11);autoIncrement" json:"id"`
	IDEntry           int        `gorm:"column:id_entry;type:int(11);not null;index:idx_bus_payments_entry" json:"id_entry"`
	ExternalID        string     `gorm:"column:external_id;size:100;index" json:"external_id"`
	Metode            string     `gorm:"column:metode;size:20" json:"metode"`
	Nominal           int        `gorm:"column:nominal;type:int(11);not null" json:"nominal"`
	Status            string     `gorm:"column:status;size:20;default:'pending'" json:"status"`
	Gateway           string     `gorm:"column:gateway;size:20" json:"gateway"`
	GatewayReference  string     `gorm:"column:gateway_reference_no;size:64" json:"gateway_reference_no"`
	NomorKartu        string     `gorm:"column:nomor_kartu;size:50" json:"nomor_kartu"`
	QRString          string     `gorm:"column:qr_string;type:text" json:"qr_string"`
	RawCallback       string     `gorm:"column:raw_callback;type:text" json:"-"`
	ExpiresAt         *time.Time `gorm:"column:expires_at" json:"expires_at"`
	PaidAt            *time.Time `gorm:"column:paid_at" json:"paid_at"`
	CreatedAt         time.Time  `gorm:"column:created_at;autoCreateTime" json:"created_at"`
	UpdatedAt         time.Time  `gorm:"column:updated_at;autoUpdateTime" json:"updated_at"`
}

func (BusPayment) TableName() string { return "bus_payments" }

type BusConfig struct {
	IDConfigs    int       `gorm:"primaryKey;column:id_configs;type:int(11);autoIncrement" json:"id_configs"`
	KeyConfigs   string    `gorm:"column:key_configs;size:250;uniqueIndex" json:"key_configs"`
	ValueConfigs string    `gorm:"column:value_configs;type:text" json:"value_configs"`
	CreatedAt    time.Time `gorm:"column:created_at;autoCreateTime" json:"created_at"`
	UpdatedAt    time.Time `gorm:"column:updated_at;autoUpdateTime" json:"updated_at"`
}

func (BusConfig) TableName() string { return "bus_configs" }

type BusGateEvent struct {
	ID        int       `gorm:"primaryKey;column:id;type:int(11);autoIncrement" json:"id"`
	IDEntry   int       `gorm:"column:id_entry;type:int(11);index:idx_bus_gate_events_entry" json:"id_entry"`
	Event     string    `gorm:"column:event;size:20" json:"event"`
	Token     string    `gorm:"column:token;size:100" json:"token"`
	Hasil     string    `gorm:"column:hasil;type:text" json:"hasil"`
	CreatedAt time.Time `gorm:"column:created_at;autoCreateTime" json:"created_at"`
}

func (BusGateEvent) TableName() string { return "bus_gate_events" }
