package handler

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/andtho89/ttpg/internal/db"
	"github.com/andtho89/ttpg/internal/models"
	"github.com/andtho89/ttpg/internal/payment"
	"github.com/andtho89/ttpg/internal/pkg/response"
	"github.com/gin-gonic/gin"
)

func parkirTarif() int { return busConfigInt("parkir_tarif", 10000) }

func parkirLogEvent(entryID int, event, token, hasil string) {
	if db.BusDB == nil {
		return
	}
	_ = db.BusDB.Create(&models.ParkirGateEvent{IDEntry: entryID, Event: event, Token: token, Hasil: hasil}).Error
}

func parkirFreeEntry(nopol string) (bool, int) {
	mode := strings.ToLower(strings.TrimSpace(busConfig("parkir_mode_24j")))
	if mode == "" {
		mode = "rolling"
	}
	if mode == "setiap_masuk" || db.BusDB == nil {
		return false, 0
	}
	var last models.ParkirEntry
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

func parkirMarkPaid(entryID int, method string, amount int, externalID, reference, cardNo, raw string, paidAt *time.Time) error {
	if db.BusDB == nil {
		return fmt.Errorf("database bus masuk belum tersedia")
	}
	if paidAt == nil {
		now := time.Now().In(busWIB())
		paidAt = &now
	}
	var pay models.ParkirPayment
	err := db.BusDB.Where("id_entry = ?", entryID).Order("id desc").First(&pay).Error
	if err != nil {
		pay = models.ParkirPayment{
			IDEntry: entryID, ExternalID: externalID, Metode: method, Nominal: amount,
			Status: "paid", GatewayReference: reference, NomorKartu: cardNo, RawCallback: raw, PaidAt: paidAt,
		}
		if err := db.BusDB.Create(&pay).Error; err != nil {
			return err
		}
	} else {
		if err := db.BusDB.Model(&models.ParkirPayment{}).Where("id = ?", pay.ID).Updates(map[string]any{
			"status": "paid", "paid_at": paidAt, "metode": method, "nominal": amount,
			"gateway_reference_no": reference, "nomor_kartu": cardNo, "external_id": externalID, "raw_callback": raw,
		}).Error; err != nil {
			return err
		}
	}
	return db.BusDB.Model(&models.ParkirEntry{}).Where("id = ?", entryID).Updates(map[string]any{
		"status_bayar": "lunas", "metode_bayar": method,
	}).Error
}

func parkirEntryByID(id int) (*models.ParkirEntry, error) {
	var e models.ParkirEntry
	if err := db.BusDB.First(&e, id).Error; err != nil {
		return nil, err
	}
	return &e, nil
}

func ParkirEntryStart(c *gin.Context) {
	if db.BusDB == nil {
		response.Error(c, http.StatusServiceUnavailable, "Database bus masuk belum tersedia", nil)
		return
	}
	var body struct {
		Nopol    string `json:"nopol"`
		AINopol  string `json:"ai_nopol"`
		Petugas  string `json:"petugas"`
		DeviceID string `json:"device_id"`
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
		detected, ap, bp := busCameraCaptureAll()
		if ai == "" && detected != "" {
			ai = detected
		}
		if nopolPhoto == "" {
			nopolPhoto = ap
		}
		if busPhoto == "" {
			busPhoto = bp
		}
	}
	if nopol == "" && ai != "" {
		nopol, sumber = ai, "anpr"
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
	free, sisa := parkirFreeEntry(nopol)
	statusBayar := "belum_bayar"
	if free {
		statusBayar = "gratis_24j"
	}
	entry := models.ParkirEntry{
		IDBus: idBus, IDPO: idPO, Nopol: nopol, AINopol: ai, SumberNopol: sumber,
		Terdaftar: &terdaftar, Keterangan: keterangan,
		AsalID: asalID, Asal: asal, TujuanID: tujuanID, Tujuan: tujuan,
		TrayekMainID: trayekID, TrayekKode: trayekKode,
		JamMasuk: time.Now().In(busWIB()), Status: "masuk", StatusBayar: statusBayar,
		TokenQR: busRandomToken(), NopolPhoto: nopolPhoto, BusPhoto: busPhoto, Petugas: body.Petugas,
	}
	if err := db.BusDB.Create(&entry).Error; err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal menyimpan entry parkir", nil)
		return
	}
	_ = db.BusDB.Model(&models.ParkirEntry{}).Where("id = ?", entry.ID).Update("terdaftar", terdaftar).Error
	parkirLogEvent(entry.ID, "start", entry.TokenQR, fmt.Sprintf("nopol=%s terdaftar=%v", nopol, terdaftar))
	response.Success(c, http.StatusOK, "Entry bus parkir berhasil dicatat", gin.H{
		"entry_id": entry.ID, "token_qr": entry.TokenQR, "nopol": entry.Nopol,
		"ai_nopol": entry.AINopol, "terdaftar": terdaftar, "keterangan": entry.Keterangan,
		"asal": entry.Asal, "tujuan": entry.Tujuan, "jam_masuk": entry.JamMasuk,
		"status_bayar": entry.StatusBayar, "butuh_bayar": !free, "tarif": parkirTarif(),
		"sisa_24j_menit": sisa, "nopol_photo": entry.NopolPhoto, "bus_photo": entry.BusPhoto,
		"receipt_url": "/bus/parkir/receipt/" + strconv.Itoa(entry.ID),
	}, nil)
}

func parkirTokenEntry(token string) (*models.ParkirEntry, error) {
	var e models.ParkirEntry
	if err := db.BusDB.Where("token_qr = ?", strings.TrimSpace(token)).First(&e).Error; err != nil {
		return nil, err
	}
	return &e, nil
}

func ParkirScan(c *gin.Context) {
	if db.BusDB == nil {
		response.Error(c, http.StatusServiceUnavailable, "Database bus masuk belum tersedia", nil)
		return
	}
	var body struct{ Token string `json:"token"` }
	_ = c.ShouldBindJSON(&body)
	if body.Token == "" {
		body.Token = c.PostForm("token")
	}
	entry, err := parkirTokenEntry(body.Token)
	if err != nil {
		response.Error(c, http.StatusForbidden, "QR token tidak valid", nil)
		return
	}
	hasil := busGateOpen(entry.ID, entry.TokenQR)
	parkirLogEvent(entry.ID, "open", entry.TokenQR, hasil)
	response.Success(c, http.StatusOK, "Token valid, palang diperintahkan buka", gin.H{
		"entry_id": entry.ID, "nopol": entry.Nopol, "izin_masuk": true, "gate_result": hasil,
	}, nil)
}

func ParkirExit(c *gin.Context) {
	if db.BusDB == nil {
		response.Error(c, http.StatusServiceUnavailable, "Database bus masuk belum tersedia", nil)
		return
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		response.Error(c, http.StatusBadRequest, "id tidak valid", nil)
		return
	}
	entry, err := parkirEntryByID(id)
	if err != nil {
		response.Error(c, http.StatusNotFound, "Entry tidak ditemukan", nil)
		return
	}
	if entry.Status == "keluar" {
		response.Error(c, http.StatusConflict, "Bus sudah tercatat keluar", nil)
		return
	}
	now := time.Now().In(busWIB())
	durasi := int(now.Sub(entry.JamMasuk).Minutes())
	if durasi < 0 {
		durasi = 0
	}
	if err := db.BusDB.Model(&models.ParkirEntry{}).Where("id = ?", id).Updates(map[string]any{
		"jam_keluar": now, "status": "keluar", "durasi_menit": durasi,
	}).Error; err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal mencatat keluar", nil)
		return
	}
	parkirLogEvent(id, "exit", entry.TokenQR, now.Format("2006-01-02 15:04:05"))
	response.Success(c, http.StatusOK, "Bus parkir tercatat keluar", gin.H{
		"entry_id": id, "nopol": entry.Nopol, "jam_keluar": now,
		"durasi_menit": durasi, "durasi_hari": (durasi + 1439) / 1440,
		"status": "keluar", "biaya_tambahan": 0,
	}, nil)
}

func ParkirPayCash(c *gin.Context) {
	if db.BusDB == nil {
		response.Error(c, http.StatusServiceUnavailable, "Database bus masuk belum tersedia", nil)
		return
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		response.Error(c, http.StatusBadRequest, "id tidak valid", nil)
		return
	}
	entry, err := parkirEntryByID(id)
	if err != nil {
		response.Error(c, http.StatusNotFound, "Entry tidak ditemukan", nil)
		return
	}
	if entry.StatusBayar == "lunas" || entry.StatusBayar == "gratis_24j" {
		response.Error(c, http.StatusConflict, "Entry sudah lunas/gratis", nil)
		return
	}
	if err := parkirMarkPaid(id, "tunai", parkirTarif(), "", "", "", "", nil); err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal menyimpan pembayaran", nil)
		return
	}
	parkirLogEvent(id, "paid_cash", entry.TokenQR, strconv.Itoa(parkirTarif()))
	response.Success(c, http.StatusOK, "Pembayaran tunai tercatat", gin.H{"entry_id": id, "status": "lunas", "nominal": parkirTarif()}, nil)
}

func ParkirPayQRIS(c *gin.Context) {
	if db.BusDB == nil {
		response.Error(c, http.StatusServiceUnavailable, "Database bus masuk belum tersedia", nil)
		return
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		response.Error(c, http.StatusBadRequest, "id tidak valid", nil)
		return
	}
	entry, err := parkirEntryByID(id)
	if err != nil {
		response.Error(c, http.StatusNotFound, "Entry tidak ditemukan", nil)
		return
	}
	if entry.StatusBayar == "lunas" || entry.StatusBayar == "gratis_24j" {
		response.Error(c, http.StatusConflict, "Entry sudah lunas/gratis", nil)
		return
	}
	var pay models.ParkirPayment
	if err := db.BusDB.Where("id_entry = ? AND status = 'pending'", id).Order("id desc").First(&pay).Error; err == nil && pay.ExternalID != "" && pay.QRString != "" {
		response.Success(c, http.StatusOK, "Tagihan QRIS sudah ada", gin.H{"entry_id": id, "external_id": pay.ExternalID, "qr_string": pay.QRString}, nil)
		return
	}
	gw, err := busGateway()
	if err != nil {
		response.Error(c, http.StatusNotFound, "Payment gateway belum dikonfigurasi", nil)
		return
	}
	tarif := parkirTarif()
	extID := "PARKIR-" + strconv.Itoa(id) + "-" + strconv.FormatInt(time.Now().Unix(), 10)
	res, err := gw.Charge(payment.ChargeRequest{ExternalID: extID, Amount: tarif, Description: "Retribusi parkir bus #" + strconv.Itoa(id), Type: "qris"})
	if err != nil {
		response.Error(c, http.StatusBadGateway, "Gagal membuat tagihan QRIS", []response.ErrorItem{{Code: "GATEWAY_ERROR", Detail: err.Error()}})
		return
	}
	pay = models.ParkirPayment{IDEntry: id, ExternalID: res.ExternalID, Metode: "qris", Nominal: tarif, Status: "pending", Gateway: res.Provider, GatewayReference: res.ReferenceNo, QRString: res.QRString, ExpiresAt: res.ExpiresAt}
	if err := db.BusDB.Create(&pay).Error; err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal menyimpan tagihan", nil)
		return
	}
	parkirLogEvent(id, "pay_qris", entry.TokenQR, extID)
	response.Success(c, http.StatusOK, "Tagihan QRIS dibuat", gin.H{"entry_id": id, "payment_id": pay.ID, "external_id": res.ExternalID, "reference_no": res.ReferenceNo, "qr_string": res.QRString, "expires_at": res.ExpiresAt}, nil)
}

func ParkirPayQuery(c *gin.Context) {
	if db.BusDB == nil {
		response.Error(c, http.StatusServiceUnavailable, "Database bus masuk belum tersedia", nil)
		return
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		response.Error(c, http.StatusBadRequest, "id tidak valid", nil)
		return
	}
	var pay models.ParkirPayment
	if err := db.BusDB.Where("id_entry = ?", id).Order("id desc").First(&pay).Error; err != nil || pay.ExternalID == "" {
		response.Error(c, http.StatusConflict, "Entry belum memiliki tagihan gateway", nil)
		return
	}
	gw, err := busGateway()
	if err != nil {
		response.Error(c, http.StatusNotFound, "Payment gateway belum dikonfigurasi", nil)
		return
	}
	qg, ok := gw.(payment.QueryGateway)
	if !ok {
		response.Error(c, http.StatusBadRequest, "Provider tidak mendukung inquiry", nil)
		return
	}
	res, err := qg.Query(payment.QueryRequest{ExternalID: pay.ExternalID, ReferenceNo: pay.GatewayReference})
	if err != nil {
		response.Error(c, http.StatusBadGateway, "Gagal inquiry pembayaran", []response.ErrorItem{{Code: "GATEWAY_ERROR", Detail: err.Error()}})
		return
	}
	if res.Status == "paid" {
		if err := parkirMarkPaid(id, "qris", pay.Nominal, pay.ExternalID, res.ReferenceNo, "", "", res.PaidAt); err != nil {
			response.Error(c, http.StatusInternalServerError, "Gagal menyimpan hasil inquiry", nil)
			return
		}
	}
	response.Success(c, http.StatusOK, "Status pembayaran diperbarui", gin.H{"entry_id": id, "status": res.Status, "gateway_status": res.RawStatus, "amount": res.Amount}, nil)
}

func ParkirWebhookPayment(c *gin.Context) {
	if db.BusDB == nil {
		c.JSON(http.StatusOK, gin.H{"responseCode": "400", "responseMessage": "Not configured"})
		return
	}
	raw, _ := io.ReadAll(io.LimitReader(c.Request.Body, 1<<20))
	var body struct {
		EntryID     int         `json:"entry_id"`
		Token       string      `json:"token"`
		ExternalID  string      `json:"external_id"`
		Method      string      `json:"method"`
		Amount      json.Number `json:"amount"`
		CardNo      string      `json:"card_no"`
		ReferenceNo string      `json:"reference_no"`
		Status      string      `json:"status"`
		PaidAt      string      `json:"paid_at"`
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	_ = dec.Decode(&body)
	if body.EntryID == 0 && body.Token != "" {
		if e, err := parkirTokenEntry(body.Token); err == nil {
			body.EntryID = e.ID
		}
	}
	if body.EntryID == 0 && body.ExternalID != "" {
		var pay models.ParkirPayment
		if db.BusDB.Where("external_id = ?", body.ExternalID).First(&pay).Error == nil {
			body.EntryID = pay.IDEntry
		}
	}
	if body.EntryID == 0 {
		c.JSON(http.StatusOK, gin.H{"responseCode": "400", "responseMessage": "Invalid Order ID"})
		return
	}
	status := strings.ToLower(body.Status)
	if status != "paid" && status != "success" && status != "settlement" && status != "lunas" {
		c.JSON(http.StatusOK, gin.H{"responseCode": "200", "responseMessage": "Successful"})
		return
	}
	method := strings.ToLower(body.Method)
	if method == "" {
		method = "emoney"
	}
	amount, _ := strconv.Atoi(string(body.Amount))
	var paidAt *time.Time
	for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, strings.TrimSpace(body.PaidAt)); err == nil {
			paidAt = &t
			break
		}
	}
	if err := parkirMarkPaid(body.EntryID, method, amount, body.ExternalID, body.ReferenceNo, body.CardNo, string(raw), paidAt); err != nil {
		c.JSON(http.StatusOK, gin.H{"responseCode": "400", "responseMessage": "Failed Update"})
		return
	}
	parkirLogEvent(body.EntryID, "webhook_payment", body.Token, method)
	c.JSON(http.StatusOK, gin.H{"responseCode": "200", "responseMessage": "Successful"})
}

func ParkirWebhookAino(c *gin.Context) {
	if db.BusDB == nil {
		c.JSON(http.StatusOK, gin.H{"responseCode": "400", "responseMessage": "Not configured"})
		return
	}
	raw, _ := io.ReadAll(io.LimitReader(c.Request.Body, 1<<20))
	gw, err := busGateway()
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"responseCode": "400", "responseMessage": "Gateway Not Configured"})
		return
	}
	res, err := gw.VerifyWebhook(c.Request, raw)
	if err != nil || res.ExternalID == "" {
		c.JSON(http.StatusOK, gin.H{"responseCode": "400", "responseMessage": "Invalid Payload"})
		return
	}
	var pay models.ParkirPayment
	if err := db.BusDB.Where("external_id = ?", res.ExternalID).First(&pay).Error; err != nil {
		c.JSON(http.StatusOK, gin.H{"responseCode": "400", "responseMessage": "Invalid Order ID"})
		return
	}
	if res.Amount > 0 && res.Amount != pay.Nominal {
		c.JSON(http.StatusOK, gin.H{"responseCode": "400", "responseMessage": "Amount Mismatch"})
		return
	}
	if res.Status == "paid" {
		if err := parkirMarkPaid(pay.IDEntry, "qris", pay.Nominal, pay.ExternalID, res.RawStatus, "", string(raw), res.PaidAt); err != nil {
			c.JSON(http.StatusOK, gin.H{"responseCode": "400", "responseMessage": "Failed Update"})
			return
		}
		parkirLogEvent(pay.IDEntry, "webhook_aino", "", res.RawStatus)
	}
	c.JSON(http.StatusOK, gin.H{"responseCode": "200", "responseMessage": "Successful"})
}

func ParkirEntryList(c *gin.Context) {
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
	var rows []models.ParkirEntry
	if err := q.Find(&rows).Error; err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal mengambil entry parkir", nil)
		return
	}
	response.Success(c, http.StatusOK, "Data entry bus parkir", rows, nil)
}

func ParkirEntryGet(c *gin.Context) {
	if db.BusDB == nil {
		response.Error(c, http.StatusServiceUnavailable, "Database bus masuk belum tersedia", nil)
		return
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		response.Error(c, http.StatusBadRequest, "id tidak valid", nil)
		return
	}
	entry, err := parkirEntryByID(id)
	if err != nil {
		response.Error(c, http.StatusNotFound, "Entry tidak ditemukan", nil)
		return
	}
	var pays []models.ParkirPayment
	_ = db.BusDB.Where("id_entry = ?", id).Order("id desc").Find(&pays).Error
	response.Success(c, http.StatusOK, "Detail entry parkir", gin.H{"entry": entry, "payments": pays}, nil)
}

func ParkirEntryPhoto(c *gin.Context) {
	if db.BusDB == nil {
		response.Error(c, http.StatusServiceUnavailable, "Database bus masuk belum tersedia", nil)
		return
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		response.Error(c, http.StatusBadRequest, "id tidak valid", nil)
		return
	}
	entry, err := parkirEntryByID(id)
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
	c.File(filepath.Join(busPhotoDir(kind), name))
}

func ParkirPayments(c *gin.Context) {
	if db.BusDB == nil {
		response.Error(c, http.StatusServiceUnavailable, "Database bus masuk belum tersedia", nil)
		return
	}
	var rows []models.ParkirPayment
	q := db.BusDB.Order("id desc").Limit(100)
	if v := strings.TrimSpace(c.Query("id_entry")); v != "" {
		q = q.Where("id_entry = ?", v)
	}
	if err := q.Find(&rows).Error; err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal mengambil pembayaran", nil)
		return
	}
	response.Success(c, http.StatusOK, "Data pembayaran bus parkir", rows, nil)
}

func ParkirStatus(c *gin.Context) {
	if db.BusDB == nil {
		response.Error(c, http.StatusServiceUnavailable, "Database bus masuk belum tersedia", nil)
		return
	}
	nopol := strings.ToUpper(strings.TrimSpace(c.Param("nopol")))
	var e models.ParkirEntry
	if err := db.BusDB.Where("nopol = ?", nopol).Order("id desc").First(&e).Error; err != nil {
		response.Error(c, http.StatusNotFound, "Entry tidak ditemukan", nil)
		return
	}
	response.Success(c, http.StatusOK, "Status bus parkir", gin.H{"entry_id": e.ID, "nopol": e.Nopol, "jam_masuk": e.JamMasuk, "jam_keluar": e.JamKeluar, "durasi_menit": e.DurasiMenit, "status": e.Status, "status_bayar": e.StatusBayar, "token_qr": e.TokenQR}, nil)
}

func ParkirGateEvents(c *gin.Context) {
	if db.BusDB == nil {
		response.Error(c, http.StatusServiceUnavailable, "Database bus masuk belum tersedia", nil)
		return
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		response.Error(c, http.StatusBadRequest, "id tidak valid", nil)
		return
	}
	var rows []models.ParkirGateEvent
	if err := db.BusDB.Where("id_entry = ?", id).Order("id desc").Find(&rows).Error; err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal mengambil log gate", nil)
		return
	}
	response.Success(c, http.StatusOK, "Log gate parkir", rows, nil)
}

func ParkirUpdateNopol(c *gin.Context) {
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
	baru := strings.ToUpper(strings.TrimSpace(req.Nopol))
	if len(baru) < 3 {
		response.Error(c, http.StatusBadRequest, "nopol terlalu pendek", nil)
		return
	}
	entry, err := parkirEntryByID(id)
	if err != nil {
		response.Error(c, http.StatusNotFound, "Entry tidak ditemukan", nil)
		return
	}
	lama := entry.Nopol
	snap, err := busLookup(baru)
	terdaftar := err == nil && snap != nil
	updates := map[string]any{
		"nopol": baru, "sumber_nopol": "manual", "terdaftar": terdaftar, "keterangan": "",
		"id_bus": nil, "id_po": "", "asal_id": nil, "asal": "", "tujuan_id": nil, "tujuan": "", "trayek_main_id": nil, "trayek_kode": "",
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
	if err := db.BusDB.Model(&models.ParkirEntry{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal mengubah nopol", nil)
		return
	}
	parkirLogEvent(id, "edit_nopol", entry.TokenQR, lama+" -> "+baru)
	response.Success(c, http.StatusOK, "Nopol berhasil dikoreksi", gin.H{"entry_id": id, "nopol_lama": lama, "nopol_baru": baru, "terdaftar": terdaftar}, nil)
}

func ParkirReceipt(c *gin.Context) {
	if db.BusDB == nil {
		response.Error(c, http.StatusServiceUnavailable, "Database bus masuk belum tersedia", nil)
		return
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		response.Error(c, http.StatusBadRequest, "id tidak valid", nil)
		return
	}
	entry, err := parkirEntryByID(id)
	if err != nil {
		response.Error(c, http.StatusNotFound, "Entry tidak ditemukan", nil)
		return
	}
	var pay models.ParkirPayment
	_ = db.BusDB.Where("id_entry = ?", id).Order("id desc").First(&pay).Error
	nominal := parkirTarif()
	if pay.ID > 0 {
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
	token := html.EscapeString(entry.TokenQR)
	autoprint := ""
	if c.Query("autoprint") == "1" {
		autoprint = "window.print();"
	}
	rute := strings.TrimSpace(entry.Asal + " -> " + entry.Tujuan)
	if rute == "" {
		rute = "-"
	}
	page := `<!DOCTYPE html><html><head><meta charset="utf-8"><title>Bukti Pembayaran Retribusi Parkir Bus</title>
<style>@page{size:88mm auto;margin:0}body{font-family:"DejaVu Sans",sans-serif;font-size:10px;margin:0;padding:6px;width:88mm}
.header{text-align:center;border-bottom:1px solid #333;padding-bottom:5px;margin-bottom:6px}.header b{font-size:12px}
.title{margin-top:4px;font-weight:bold;font-size:11px}.row{display:flex;justify-content:space-between;margin:3px 0}
.total{border-top:1px solid #333;padding-top:5px;margin-top:6px;font-weight:bold}.qr{text-align:center;margin-top:8px}
.qr small{display:block;word-break:break-all;font-size:8px;margin-top:4px}.footer{text-align:center;font-size:8px;margin-top:8px}</style></head><body>
<div class="header"><b>DISHUB PROVINSI DKI JAKARTA</b><br><b>TERMINAL TERPADU PULOGEBANG</b><div class="title">Bukti Pembayaran Retribusi Parkir Bus</div></div>
<div class="row"><span>No. Entry</span><span>` + strconv.Itoa(entry.ID) + `</span></div>
<div class="row"><span>Nopol</span><span>` + html.EscapeString(entry.Nopol) + `</span></div>
<div class="row"><span>Status</span><span>` + status + `</span></div>
<div class="row"><span>Rute</span><span>` + html.EscapeString(rute) + `</span></div>
<div class="row"><span>Jam Masuk</span><span>` + entry.JamMasuk.In(busWIB()).Format("02-01-2006 15:04:05 WIB") + `</span></div>
<div class="row"><span>Durasi</span><span>` + strconv.Itoa(entry.DurasiMenit) + ` menit (` + strconv.Itoa((entry.DurasiMenit+1439)/1440) + ` hari)</span></div>
<div class="total"><div class="row"><span>Total Retribusi</span><span>Rp ` + strconv.Itoa(nominal) + `</span></div></div>
<div class="qr"><div id="qrcode"></div><small>` + token + `</small></div>
<div class="footer">Tunjukkan QR ke petugas gate. Terima kasih.</div>
<script src="https://cdnjs.cloudflare.com/ajax/libs/qrcodejs/1.0.0/qrcode.min.js"></script>
<script>if(window.QRCode){new QRCode(document.getElementById("qrcode"),{text:"` + token + `",width:120,height:120,correctLevel:QRCode.CorrectLevel.H})} ` + autoprint + `</script></body></html>`
	response.Success(c, http.StatusOK, "Struk retribusi parkir bus", page, nil)
}

type parkirReportSummary struct {
	TotalEntry   int   `json:"total_entry"`
	TotalLunas   int   `json:"total_lunas"`
	TotalGratis  int   `json:"total_gratis_24j"`
	TotalBelum   int   `json:"total_belum_bayar"`
	TotalNominal int64 `json:"total_nominal"`
	TotalHari    int   `json:"total_hari_mengendap"`
	RataDurasi   int   `json:"rata_durasi_menit"`
}

type parkirReportRow struct {
	Key          string `json:"key"`
	TotalEntry   int    `json:"total_entry"`
	TotalLunas   int    `json:"total_lunas"`
	TotalGratis  int    `json:"total_gratis_24j"`
	TotalBelum   int    `json:"total_belum_bayar"`
	TotalNominal int64  `json:"total_nominal"`
	TotalHari    int    `json:"total_hari_mengendap"`
	RataDurasi   int    `json:"rata_durasi_menit"`
}

func ParkirReport(c *gin.Context) {
	if db.BusDB == nil {
		response.Error(c, http.StatusServiceUnavailable, "Database bus masuk belum tersedia", nil)
		return
	}
	where := ""
	args := []any{}
	if v := strings.TrimSpace(c.Query("tanggal_from")); v != "" {
		t, err := time.Parse("2006-01-02", v)
		if err != nil {
			response.Error(c, http.StatusBadRequest, "tanggal_from harus YYYY-MM-DD", nil)
			return
		}
		where += " AND e.jam_masuk >= ?"
		args = append(args, t.Format("2006-01-02 00:00:00"))
	}
	if v := strings.TrimSpace(c.Query("tanggal_to")); v != "" {
		t, err := time.Parse("2006-01-02", v)
		if err != nil {
			response.Error(c, http.StatusBadRequest, "tanggal_to harus YYYY-MM-DD", nil)
			return
		}
		where += " AND e.jam_masuk < ?"
		args = append(args, t.AddDate(0, 0, 1).Format("2006-01-02 00:00:00"))
	}
	if v := strings.TrimSpace(c.Query("nopol")); v != "" {
		where += " AND UPPER(e.nopol) = ?"
		args = append(args, strings.ToUpper(v))
	}
	if v := strings.TrimSpace(c.Query("id_po")); v != "" {
		where += " AND e.id_po = ?"
		args = append(args, v)
	}
	if v := strings.TrimSpace(c.Query("trayek_id")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			response.Error(c, http.StatusBadRequest, "trayek_id harus angka positif", nil)
			return
		}
		where += " AND e.trayek_main_id = ?"
		args = append(args, n)
	}
	if v := strings.TrimSpace(c.Query("status_bayar")); v != "" {
		where += " AND e.status_bayar = ?"
		args = append(args, v)
	}
	groupBy := strings.ToLower(strings.TrimSpace(c.Query("group_by")))
	if groupBy == "" {
		groupBy = "nopol"
	}
	switch groupBy {
	case "nopol", "po", "trayek", "metode", "status", "none":
	default:
		response.Error(c, http.StatusBadRequest, "group_by harus nopol/po/trayek/metode/status/none", nil)
		return
	}
	page, limit := 1, 100
	if v := strings.TrimSpace(c.Query("page")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			response.Error(c, http.StatusBadRequest, "page harus angka positif", nil)
			return
		}
		page = n
	}
	if v := strings.TrimSpace(c.Query("limit")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 1000 {
			response.Error(c, http.StatusBadRequest, "limit harus 1-1000", nil)
			return
		}
		limit = n
	}
	from := " FROM ttpg_bus_masuk.parkir_entries e LEFT JOIN (SELECT id_entry, MAX(metode) AS metode, SUM(nominal) AS total_bayar FROM ttpg_bus_masuk.parkir_payments WHERE status='paid' GROUP BY id_entry) p ON p.id_entry=e.id WHERE 1=1" + where
	agg := "COUNT(*) AS total_entry, COALESCE(SUM(CASE WHEN e.status_bayar='lunas' THEN 1 ELSE 0 END),0) AS lunas, " +
		"COALESCE(SUM(CASE WHEN e.status_bayar='gratis_24j' THEN 1 ELSE 0 END),0) AS gratis, " +
		"COALESCE(SUM(CASE WHEN e.status_bayar='belum_bayar' THEN 1 ELSE 0 END),0) AS belum, " +
		"COALESCE(SUM(p.total_bayar),0) AS nominal, " +
		"CAST(COALESCE(SUM(CASE WHEN e.jam_keluar IS NOT NULL THEN CEIL(e.durasi_menit/1440) ELSE 0 END),0) AS SIGNED) AS total_hari, " +
		"CAST(COALESCE(AVG(e.durasi_menit),0) AS SIGNED) AS rata "
	var summary parkirReportSummary
	if err := db.DB.QueryRow("SELECT "+agg+from, args...).Scan(&summary.TotalEntry, &summary.TotalLunas, &summary.TotalGratis, &summary.TotalBelum, &summary.TotalNominal, &summary.TotalHari, &summary.RataDurasi); err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal menghitung laporan parkir", nil)
		return
	}
	keyExpr := "e.nopol"
	switch groupBy {
	case "po":
		keyExpr = "COALESCE(e.id_po,'')"
	case "trayek":
		keyExpr = "COALESCE(e.trayek_kode,'')"
	case "metode":
		keyExpr = "COALESCE(NULLIF(e.metode_bayar,''),p.metode,'')"
	case "status":
		keyExpr = "e.status_bayar"
	case "none":
		keyExpr = "''"
	}
	groupSQL := ""
	if groupBy != "none" {
		groupSQL = " GROUP BY grp"
	}
	rowArgs := append([]any{}, args...)
	rowArgs = append(rowArgs, limit, (page-1)*limit)
	rows, err := db.DB.Query("SELECT "+keyExpr+" AS grp, "+agg+from+groupSQL+" ORDER BY total_entry DESC, grp ASC LIMIT ? OFFSET ?", rowArgs...)
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal mengambil laporan parkir", nil)
		return
	}
	defer rows.Close()
	data := make([]parkirReportRow, 0)
	exportRows := make([][]any, 0)
	for rows.Next() {
		var r parkirReportRow
		var key sql.NullString
		if err := rows.Scan(&key, &r.TotalEntry, &r.TotalLunas, &r.TotalGratis, &r.TotalBelum, &r.TotalNominal, &r.TotalHari, &r.RataDurasi); err != nil {
			break
		}
		if key.Valid {
			r.Key = key.String
		}
		data = append(data, r)
		exportRows = append(exportRows, []any{r.Key, r.TotalEntry, r.TotalLunas, r.TotalGratis, r.TotalBelum, r.TotalNominal, r.RataDurasi})
	}
	totalRows := 0
	if groupBy == "none" {
		if summary.TotalEntry > 0 {
			totalRows = 1
		}
	} else {
		_ = db.DB.QueryRow("SELECT COUNT(*) FROM (SELECT "+keyExpr+" AS grp"+from+groupSQL+") t", args...).Scan(&totalRows)
	}
	if ReportExport(c, c.Query("format"), "laporan-parkir-bus", "Bus Parkir", []string{"Group", "Total Entry", "Lunas", "Gratis", "Belum Bayar", "Nominal", "Rata Durasi (menit)"}, exportRows) {
		return
	}
	totalPages := 0
	if totalRows > 0 {
		totalPages = (totalRows + limit - 1) / limit
	}
	response.Success(c, http.StatusOK, "Laporan retribusi bus parkir", gin.H{"group_by": groupBy, "summary": summary, "data": data}, &response.Pagination{Page: page, Limit: limit, Total: totalRows, TotalPages: totalPages})
}
