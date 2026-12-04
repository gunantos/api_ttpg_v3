package handler

import (
	"html"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/andtho89/ttpg/internal/db"
	"github.com/andtho89/ttpg/internal/models"
	"github.com/andtho89/ttpg/internal/pkg/response"
	"github.com/gin-gonic/gin"
)

func busVerifyToken(entryID int, token string) (*models.BusEntry, error) {
	entry, err := busEntryByID(entryID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(token) == "" || token != entry.TokenQR {
		return nil, strconv.ErrSyntax
	}
	return entry, nil
}

func busDoOpen(entry *models.BusEntry) string {
	hasil := busGateOpen(entry.ID, entry.TokenQR)
	busLogEvent(entry.ID, "open", entry.TokenQR, hasil)
	return hasil
}

func BusEntryScan(c *gin.Context) {
	if db.BusDB == nil {
		response.Error(c, http.StatusServiceUnavailable, "Database bus masuk belum tersedia", nil)
		return
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		response.Error(c, http.StatusBadRequest, "id tidak valid", nil)
		return
	}
	var body struct {
		Token string `json:"token"`
	}
	_ = c.ShouldBindJSON(&body)
	if body.Token == "" {
		body.Token = c.PostForm("token")
	}
	entry, err := busVerifyToken(id, body.Token)
	if err != nil {
		response.Error(c, http.StatusForbidden, "QR token tidak valid", nil)
		return
	}
	hasil := busDoOpen(entry)
	busLogEvent(entry.ID, "scan", entry.TokenQR, "valid")
	response.Success(c, http.StatusOK, "Token valid, palang diperintahkan buka", gin.H{
		"entry_id": entry.ID, "nopol": entry.Nopol, "status": entry.Status,
		"status_bayar": entry.StatusBayar, "izin_masuk": true, "gate_result": hasil,
	}, nil)
}

func BusGateScan(c *gin.Context) {
	if db.BusDB == nil {
		response.Error(c, http.StatusServiceUnavailable, "Database bus masuk belum tersedia", nil)
		return
	}
	var body struct {
		Token string `json:"token"`
	}
	_ = c.ShouldBindJSON(&body)
	if body.Token == "" {
		body.Token = c.PostForm("token")
	}
	if body.Token == "" {
		response.Error(c, http.StatusBadRequest, "token wajib diisi", nil)
		return
	}
	var entry models.BusEntry
	if err := db.BusDB.Where("token_qr = ?", body.Token).First(&entry).Error; err != nil {
		response.Error(c, http.StatusForbidden, "QR token tidak valid", nil)
		return
	}
	hasil := busDoOpen(&entry)
	busLogEvent(entry.ID, "scan", entry.TokenQR, "valid")
	response.Success(c, http.StatusOK, "Token valid, palang diperintahkan buka", gin.H{
		"entry_id": entry.ID, "nopol": entry.Nopol, "status": entry.Status,
		"status_bayar": entry.StatusBayar, "izin_masuk": true, "gate_result": hasil,
	}, nil)
}

func BusEntryExit(c *gin.Context) {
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
	if entry.Status == "keluar" {
		response.Error(c, http.StatusConflict, "Bus sudah tercatat keluar", nil)
		return
	}
	now := time.Now().In(busWIB())
	if err := db.BusDB.Model(&models.BusEntry{}).Where("id = ?", id).Updates(map[string]any{
		"jam_keluar": now, "status": "keluar",
	}).Error; err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal mencatat keluar", nil)
		return
	}
	busLogEvent(id, "exit", entry.TokenQR, now.Format("2006-01-02 15:04:05"))
	response.Success(c, http.StatusOK, "Bus tercatat keluar", gin.H{
		"entry_id": id, "nopol": entry.Nopol, "jam_keluar": now, "status": "keluar", "biaya_tambahan": 0,
	}, nil)
}

func BusCameraCapture(c *gin.Context) {
	if db.BusDB == nil {
		response.Error(c, http.StatusServiceUnavailable, "Database bus masuk belum tersedia", nil)
		return
	}
	hik, errHIK := busHIKCapture()
	if errHIK == nil {
		body, bodyMethod := hik.BodyPhoto, "mnpr"
		if rtspBody, err := busBodyPhoto(); err == nil && rtspBody != "" {
			body, bodyMethod = rtspBody, "rtsp"
		}
		response.Success(c, http.StatusOK, "Tangkapan kamera", gin.H{
			"ai_nopol": hik.Nopol, "nopol_photo": hik.NopolPhoto,
			"bus_photo": body, "body_method": bodyMethod,
			"raw_status": hik.RawStatus, "method": "mnpr",
		}, nil)
		return
	}
	ai, err := busCameraANPRJSON()
	if err != nil {
		response.Error(c, http.StatusBadGateway, "Gagal membaca ANPR", []response.ErrorItem{{Code: "CAMERA_ERROR", Detail: errHIK.Error() + "; " + err.Error()}})
		return
	}
	anpr, errA := busCameraPhoto("anpr", "hikvision_anpr_photo_url", "hikvision_anpr_user", "hikvision_anpr_pass")
	body, errB := busBodyPhoto()
	response.Success(c, http.StatusOK, "Tangkapan kamera", gin.H{
		"ai_nopol": ai, "nopol_photo": anpr, "bus_photo": body,
		"anpr_error": errString(errA), "body_error": errString(errB),
		"method": "json",
	}, nil)
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func BusReceipt(c *gin.Context) {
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
	var pay models.BusPayment
	_ = db.BusDB.Where("id_entry = ?", id).Order("id desc").First(&pay).Error
	metode := entry.MetodeBayar
	nominal := busConfigInt("tarif", 10000)
	if pay.ID > 0 {
		metode = pay.Metode
		nominal = pay.Nominal
	}
	status := entry.StatusBayar
	if status == "lunas" {
		status = "LUNAS"
	} else if status == "gratis_24j" {
		status = "GRATIS (masih 24 jam)"
	} else {
		status = "BELUM BAYAR"
	}
	tgl := entry.JamMasuk.In(busWIB()).Format("02-01-2006 15:04:05 WIB")
	rute := strings.TrimSpace(entry.Asal + " → " + entry.Tujuan)
	if rute == "→" {
		rute = "-"
	}
	token := html.EscapeString(entry.TokenQR)
	autoprint := ""
	if c.Query("autoprint") == "1" {
		autoprint = "window.print();"
	}
	page := `<!DOCTYPE html>
<html><head><meta charset="utf-8">
<title>Bukti Pembayaran Retribusi Bus</title>
<style>
@page { size: 88mm auto; margin: 0; }
body { font-family: "DejaVu Sans", sans-serif; font-size: 10px; margin: 0; padding: 6px; width: 88mm; }
.header { text-align: center; border-bottom: 1px solid #333; padding-bottom: 5px; margin-bottom: 6px; }
.header b { font-size: 12px; }
.header .title { margin-top: 4px; font-weight: bold; font-size: 11px; }
.row { display: flex; justify-content: space-between; margin: 3px 0; }
.total { border-top: 1px solid #333; padding-top: 5px; margin-top: 6px; font-weight: bold; }
.qr { text-align: center; margin-top: 8px; }
.qr small { display: block; word-break: break-all; font-size: 8px; margin-top: 4px; }
.footer { text-align: center; font-size: 8px; margin-top: 8px; }
</style></head><body>
<div class="header">
  <b>DISHUB PROVINSI DKI JAKARTA</b><br>
  <b>TERMINAL TERPADU PULOGEBANG</b>
  <div class="title">Bukti Pembayaran Retribusi Bus</div>
</div>
<div class="row"><span>No. Entry</span><span>` + strconv.Itoa(entry.ID) + `</span></div>
<div class="row"><span>Nopol</span><span>` + html.EscapeString(entry.Nopol) + `</span></div>
<div class="row"><span>Status</span><span>` + html.EscapeString(status) + `</span></div>
<div class="row"><span>Terdaftar</span><span>` + map[bool]string{true: "Ya", false: "Tidak (" + html.EscapeString(entry.Keterangan) + ")"}[entry.Terdaftar != nil && *entry.Terdaftar] + `</span></div>
<div class="row"><span>Rute</span><span>` + html.EscapeString(rute) + `</span></div>
<div class="row"><span>Jam Masuk</span><span>` + tgl + `</span></div>
<div class="row"><span>Metode</span><span>` + html.EscapeString(metode) + `</span></div>
<div class="total"><div class="row"><span>Total Retribusi</span><span>Rp ` + strconv.Itoa(nominal) + `</span></div></div>
<div class="qr"><div id="qrcode"></div><small>` + token + `</small></div>
<div class="footer">Simpan bukti ini dan tunjukkan QR ke petugas gate.<br>Terima kasih.</div>
<script src="https://cdnjs.cloudflare.com/ajax/libs/qrcodejs/1.0.0/qrcode.min.js"></script>
<script>
if (window.QRCode) { new QRCode(document.getElementById("qrcode"), { text: "` + token + `", width: 120, height: 120, correctLevel: QRCode.CorrectLevel.H }); }
` + autoprint + `
</script></body></html>`
	response.Success(c, http.StatusOK, "Struk retribusi bus", page, nil)
}
