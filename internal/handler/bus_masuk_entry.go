package handler

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/andtho89/ttpg/internal/config"
	"github.com/andtho89/ttpg/internal/db"
	"github.com/andtho89/ttpg/internal/models"
	"github.com/andtho89/ttpg/internal/pkg/response"
	"github.com/gin-gonic/gin"
)

type busSnapshot struct {
	IDBus       int
	IDPO        string
	Nopol       string
	AsalID      int
	Asal        string
	TujuanID    int
	Tujuan      string
	TrayekID    int
	TrayekKode  string
}

func busLookup(nopol string) (*busSnapshot, error) {
	if db.DB == nil {
		return nil, fmt.Errorf("database ttpg belum tersedia")
	}
	var s busSnapshot
	err := db.DB.QueryRow(`
		SELECT b.id_bus, COALESCE(b.id_po,''), b.nopol,
		       COALESCE(t.asal,0), COALESCE(ta.tujuan,''),
		       COALESCE(t.tujuan,0), COALESCE(tu.tujuan,''),
		       COALESCE(t.id,0), COALESCE(t.kode_trayek,'')
		FROM tbl_bus b
		LEFT JOIN terminal_trayek_main t ON t.id = b.trayek_main_id
		LEFT JOIN tbl_tujuan ta ON ta.id_tujuan = t.asal
		LEFT JOIN tbl_tujuan tu ON tu.id_tujuan = t.tujuan
		WHERE b.nopol = ? LIMIT 1`, nopol).
		Scan(&s.IDBus, &s.IDPO, &s.Nopol, &s.AsalID, &s.Asal, &s.TujuanID, &s.Tujuan, &s.TrayekID, &s.TrayekKode)
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func busFreeEntry(nopol string) (bool, int) {
	mode := strings.ToLower(busConfig("mode_24j"))
	if mode == "" {
		mode = "rolling"
	}
	if mode == "setiap_masuk" {
		return false, 0
	}
	if db.BusDB == nil {
		return false, 0
	}
	var last models.BusEntry
	q := db.BusDB.Where("nopol = ? AND status_bayar IN ?", nopol, []string{"lunas", "gratis_24j"}).Order("jam_masuk desc")
	switch mode {
	case "calendar":
		now := time.Now().In(busWIB())
		start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, busWIB())
		q = q.Where("jam_masuk >= ? AND jam_masuk < ?", start, start.AddDate(0, 0, 1))
	case "rolling":
		q = q.Where("jam_masuk >= ?", time.Now().In(busWIB()).Add(-24*time.Hour))
	default:
		return false, 0
	}
	if err := q.First(&last).Error; err != nil {
		return false, 0
	}
	if mode == "rolling" {
		left := int((24*time.Hour - time.Since(last.JamMasuk)) / time.Minute)
		if left < 0 {
			return false, 0
		}
		return true, left
	}
	return true, 0
}

func BusEntryStart(c *gin.Context) {
	if db.BusDB == nil {
		response.Error(c, http.StatusServiceUnavailable, "Database bus masuk belum tersedia", nil)
		return
	}
	var body struct {
		Nopol       string `json:"nopol"`
		AINopol     string `json:"ai_nopol"`
		Petugas     string `json:"petugas"`
		DeviceID    string `json:"device_id"`
	}
	_ = c.ShouldBindJSON(&body)
	nopol := strings.ToUpper(strings.TrimSpace(body.Nopol))
	ai := strings.ToUpper(strings.TrimSpace(body.AINopol))
	sumber := "manual"
	nopolPhoto, busPhoto := "", ""
	if fh, err := c.FormFile("nopol_photo"); err == nil {
		if name, err := busSaveUpload(fh, "anpr"); err == nil {
			nopolPhoto = name
		}
	}
	if fh, err := c.FormFile("bus_photo"); err == nil {
		if name, err := busSaveUpload(fh, "body"); err == nil {
			busPhoto = name
		}
	}
	if nopol == "" || strings.TrimSpace(body.DeviceID) != "" {
		detected, detectedAnpr, detectedBody := busCameraCaptureAll()
		if ai == "" && detected != "" {
			ai = detected
		}
		if nopolPhoto == "" {
			nopolPhoto = detectedAnpr
		}
		if busPhoto == "" {
			busPhoto = detectedBody
		}
	}
	if nopol == "" && ai != "" {
		nopol = ai
		sumber = "anpr"
	} else if ai != "" {
		sumber = "anpr"
	}
	if nopol == "" {
		response.Error(c, http.StatusBadRequest, "nopol atau ai_nopol wajib diisi", nil)
		return
	}


	snap, err := busLookup(nopol)
	terdaftar := err == nil && snap != nil
	keterangan := ""
	var idBus, asalID, tujuanID, trayekID *int
	asal, tujuan, trayekKode, idPO := "", "", "", ""
	if terdaftar {
		idBus, asalID, tujuanID, trayekID = &snap.IDBus, &snap.AsalID, &snap.TujuanID, &snap.TrayekID
		asal, tujuan, trayekKode, idPO = snap.Asal, snap.Tujuan, snap.TrayekKode, snap.IDPO
	} else {
		keterangan = "tidak terdaftar"
	}

	free, sisa := busFreeEntry(nopol)
	statusBayar := "belum_bayar"
	if free {
		statusBayar = "gratis_24j"
	}
	now := time.Now().In(busWIB())
	entry := models.BusEntry{
		IDBus: idBus, IDPO: idPO, Nopol: nopol, AINopol: ai, SumberNopol: sumber,
		Terdaftar: &terdaftar, Keterangan: keterangan,
		AsalID: asalID, Asal: asal, TujuanID: tujuanID, Tujuan: tujuan,
		TrayekMainID: trayekID, TrayekKode: trayekKode,
		JamMasuk: now, Status: "masuk", StatusBayar: statusBayar,
		TokenQR: busRandomToken(), NopolPhoto: nopolPhoto, BusPhoto: busPhoto, Petugas: body.Petugas,
	}
	if err := db.BusDB.Create(&entry).Error; err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal menyimpan entry", nil)
		return
	}
	_ = db.BusDB.Model(&models.BusEntry{}).Where("id = ?", entry.ID).Update("terdaftar", terdaftar).Error
	busLogEvent(entry.ID, "start", entry.TokenQR, fmt.Sprintf("nopol=%s terdaftar=%v", nopol, terdaftar))
	response.Success(c, http.StatusOK, "Entry bus berhasil dicatat", gin.H{
		"entry_id": entry.ID, "token_qr": entry.TokenQR, "nopol": entry.Nopol,
		"ai_nopol": entry.AINopol, "sumber_nopol": entry.SumberNopol,
		"terdaftar": terdaftar, "keterangan": entry.Keterangan,
		"asal": entry.Asal, "tujuan": entry.Tujuan, "trayek_kode": entry.TrayekKode,
		"jam_masuk": entry.JamMasuk, "status_bayar": entry.StatusBayar,
		"butuh_bayar": !free, "tarif": busConfigInt("tarif", 10000),
		"sisa_24j_menit": sisa, "nopol_photo": entry.NopolPhoto, "bus_photo": entry.BusPhoto,
		"receipt_url": "/bus/receipt/" + strconv.Itoa(entry.ID),
	}, nil)
}

func BusEntryList(c *gin.Context) {
	if db.BusDB == nil {
		response.Error(c, http.StatusServiceUnavailable, "Database bus masuk belum tersedia", nil)
		return
	}
	limit := 20
	if v := strings.TrimSpace(c.Query("limit")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 200 {
			response.Error(c, http.StatusBadRequest, "limit harus 1-200", nil)
			return
		}
		limit = n
	}
	q := db.BusDB.Order("id desc").Limit(limit)
	if v := strings.TrimSpace(c.Query("nopol")); v != "" {
		q = q.Where("nopol LIKE ?", "%"+v+"%")
	}
	if v := strings.TrimSpace(c.Query("status")); v != "" {
		q = q.Where("status = ?", v)
	}
	if v := strings.TrimSpace(c.Query("status_bayar")); v != "" {
		q = q.Where("status_bayar = ?", v)
	}
	var rows []models.BusEntry
	if err := q.Find(&rows).Error; err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal mengambil entry", nil)
		return
	}
	response.Success(c, http.StatusOK, "Data entry bus", rows, nil)
}

func BusEntryGet(c *gin.Context) {
	if db.BusDB == nil {
		response.Error(c, http.StatusServiceUnavailable, "Database bus masuk belum tersedia", nil)
		return
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		response.Error(c, http.StatusBadRequest, "id tidak valid", nil)
		return
	}
	entry, err := busEntryByID(id)
	if err != nil {
		response.Error(c, http.StatusNotFound, "Entry tidak ditemukan", nil)
		return
	}
	var pays []models.BusPayment
	_ = db.BusDB.Where("id_entry = ?", id).Order("id desc").Find(&pays).Error
	response.Success(c, http.StatusOK, "Detail entry bus", gin.H{"entry": entry, "payments": pays}, nil)
}

func BusEntryPhoto(c *gin.Context) {
	if db.BusDB == nil {
		response.Error(c, http.StatusServiceUnavailable, "Database bus masuk belum tersedia", nil)
		return
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		response.Error(c, http.StatusBadRequest, "id tidak valid", nil)
		return
	}
	entry, err := busEntryByID(id)
	if err != nil {
		response.Error(c, http.StatusNotFound, "Entry tidak ditemukan", nil)
		return
	}
	kind := c.Param("kind")
	name := ""
	if kind == "anpr" {
		name = entry.NopolPhoto
	} else if kind == "body" {
		name = entry.BusPhoto
	} else {
		response.Error(c, http.StatusBadRequest, "kind harus anpr atau body", nil)
		return
	}
	if name == "" || filepath.Base(name) != name {
		response.Error(c, http.StatusNotFound, "Foto tidak ditemukan", nil)
		return
	}
	c.Header("Cache-Control", "private, max-age=86400")
	c.File(filepath.Join(config.C.UploadDir, "bus", kind, name))
}

func BusStatusByNopol(c *gin.Context) {
	if db.BusDB == nil {
		response.Error(c, http.StatusServiceUnavailable, "Database bus masuk belum tersedia", nil)
		return
	}
	nopol := strings.ToUpper(strings.TrimSpace(c.Param("nopol")))
	var entry models.BusEntry
	if err := db.BusDB.Where("nopol = ?", nopol).Order("id desc").First(&entry).Error; err != nil {
		response.Error(c, http.StatusNotFound, "Entry tidak ditemukan", nil)
		return
	}
	response.Success(c, http.StatusOK, "Status bus", gin.H{
		"entry_id": entry.ID, "nopol": entry.Nopol, "jam_masuk": entry.JamMasuk,
		"jam_keluar": entry.JamKeluar, "status": entry.Status,
		"status_bayar": entry.StatusBayar, "terdaftar": entry.Terdaftar,
		"token_qr": entry.TokenQR,
	}, nil)
}

func BusPaymentsList(c *gin.Context) {
	if db.BusDB == nil {
		response.Error(c, http.StatusServiceUnavailable, "Database bus masuk belum tersedia", nil)
		return
	}
	var rows []models.BusPayment
	q := db.BusDB.Order("id desc").Limit(100)
	if v := strings.TrimSpace(c.Query("id_entry")); v != "" {
		q = q.Where("id_entry = ?", v)
	}
	if err := q.Find(&rows).Error; err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal mengambil pembayaran", nil)
		return
	}
	response.Success(c, http.StatusOK, "Data pembayaran bus", rows, nil)
}

func BusGateEvents(c *gin.Context) {
	if db.BusDB == nil {
		response.Error(c, http.StatusServiceUnavailable, "Database bus masuk belum tersedia", nil)
		return
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		response.Error(c, http.StatusBadRequest, "id tidak valid", nil)
		return
	}
	var rows []models.BusGateEvent
	if err := db.BusDB.Where("id_entry = ?", id).Order("id desc").Find(&rows).Error; err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal mengambil log gate", nil)
		return
	}
	response.Success(c, http.StatusOK, "Log gate", rows, nil)
}

func BusEntryUpdateNopol(c *gin.Context) {
	if db.BusDB == nil {
		response.Error(c, http.StatusServiceUnavailable, "Database bus masuk belum tersedia", nil)
		return
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		response.Error(c, http.StatusBadRequest, "id tidak valid", nil)
		return
	}
	var req struct {
		Nopol string `json:"nopol" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "nopol wajib diisi", nil)
		return
	}
	nopolBaru := strings.ToUpper(strings.TrimSpace(req.Nopol))
	if len(nopolBaru) < 3 {
		response.Error(c, http.StatusBadRequest, "nopol terlalu pendek", nil)
		return
	}
	entry, err := busEntryByID(id)
	if err != nil {
		response.Error(c, http.StatusNotFound, "Entry tidak ditemukan", nil)
		return
	}
	nopolLama := entry.Nopol
	snap, err := busLookup(nopolBaru)
	terdaftar := err == nil && snap != nil
	updates := map[string]any{
		"nopol": nopolBaru, "sumber_nopol": "manual",
		"terdaftar": terdaftar, "keterangan": "",
		"id_bus": nil, "id_po": "", "asal_id": nil, "asal": "",
		"tujuan_id": nil, "tujuan": "", "trayek_main_id": nil, "trayek_kode": "",
	}
	if terdaftar {
		updates["id_bus"] = snap.IDBus
		updates["id_po"] = snap.IDPO
		updates["asal_id"] = snap.AsalID
		updates["asal"] = snap.Asal
		updates["tujuan_id"] = snap.TujuanID
		updates["tujuan"] = snap.Tujuan
		updates["trayek_main_id"] = snap.TrayekID
		updates["trayek_kode"] = snap.TrayekKode
	} else {
		updates["keterangan"] = "tidak terdaftar"
	}
	if err := db.BusDB.Model(&models.BusEntry{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal mengubah nopol", nil)
		return
	}
	busLogEvent(id, "edit_nopol", entry.TokenQR, nopolLama+" -> "+nopolBaru)
	updated, _ := busEntryByID(id)
	response.Success(c, http.StatusOK, "Nopol berhasil dikoreksi", gin.H{
		"entry_id": id, "nopol_lama": nopolLama, "nopol_baru": nopolBaru,
		"terdaftar": terdaftar, "keterangan": updated.Keterangan,
		"asal": updated.Asal, "tujuan": updated.Tujuan, "id_po": updated.IDPO,
	}, nil)
}
