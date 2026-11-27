package handler

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/andtho89/ttpg/internal/db"
	"github.com/andtho89/ttpg/internal/models"
	"github.com/andtho89/ttpg/internal/payment"
	"github.com/andtho89/ttpg/internal/pkg/response"
	"github.com/gin-gonic/gin"
)

func busMarkPaid(entryID int, method string, amount int, externalID, reference, cardNo, raw string, paidAt *time.Time) error {
	if db.BusDB == nil {
		return fmt.Errorf("database bus masuk belum tersedia")
	}
	if paidAt == nil {
		now := time.Now().In(busWIB())
		paidAt = &now
	}
	updates := map[string]any{
		"status":         "paid",
		"paid_at":        paidAt,
		"metode":         method,
		"nominal":        amount,
		"gateway_reference_no": reference,
		"nomor_kartu":    cardNo,
	}
	if raw != "" {
		updates["raw_callback"] = raw
	}
	if externalID != "" {
		updates["external_id"] = externalID
	}
	var pay models.BusPayment
	if err := db.BusDB.Where("id_entry = ?", entryID).Order("id desc").First(&pay).Error; err != nil {
		pay = models.BusPayment{
			IDEntry: entryID, ExternalID: externalID, Metode: method, Nominal: amount,
			Status: "paid", GatewayReference: reference, NomorKartu: cardNo, RawCallback: raw, PaidAt: paidAt,
		}
		if err := db.BusDB.Create(&pay).Error; err != nil {
			return err
		}
	} else {
		if err := db.BusDB.Model(&models.BusPayment{}).Where("id = ?", pay.ID).Updates(updates).Error; err != nil {
			return err
		}
	}
	return db.BusDB.Model(&models.BusEntry{}).Where("id = ?", entryID).Updates(map[string]any{
		"status_bayar": "lunas", "metode_bayar": method,
	}).Error
}

func busEntryByID(id int) (*models.BusEntry, error) {
	var entry models.BusEntry
	if err := db.BusDB.First(&entry, id).Error; err != nil {
		return nil, err
	}
	return &entry, nil
}

func BusPayCash(c *gin.Context) {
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
	if entry.StatusBayar == "lunas" || entry.StatusBayar == "gratis_24j" {
		response.Error(c, http.StatusConflict, "Entry sudah lunas/gratis", nil)
		return
	}
	tarif := busConfigInt("tarif", 10000)
	if err := busMarkPaid(id, "tunai", tarif, "", "", "", "", nil); err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal menyimpan pembayaran", nil)
		return
	}
	busLogEvent(id, "paid_cash", entry.TokenQR, "tunai "+strconv.Itoa(tarif))
	response.Success(c, http.StatusOK, "Pembayaran tunai tercatat", gin.H{"entry_id": id, "status": "lunas", "nominal": tarif}, nil)
}

func BusPayQRIS(c *gin.Context) {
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
	if entry.StatusBayar == "lunas" || entry.StatusBayar == "gratis_24j" {
		response.Error(c, http.StatusConflict, "Entry sudah lunas/gratis", nil)
		return
	}
	var pay models.BusPayment
	if err := db.BusDB.Where("id_entry = ? AND status = 'pending'", id).Order("id desc").First(&pay).Error; err == nil && pay.ExternalID != "" && pay.QRString != "" {
		response.Success(c, http.StatusOK, "Tagihan QRIS sudah ada", gin.H{
			"entry_id": id, "payment_id": pay.ID, "external_id": pay.ExternalID,
			"qr_string": pay.QRString, "expires_at": pay.ExpiresAt,
		}, nil)
		return
	}
	gw, err := busGateway()
	if err != nil {
		response.Error(c, http.StatusNotFound, "Payment gateway belum dikonfigurasi", nil)
		return
	}
	tarif := busConfigInt("tarif", 10000)
	extID := "BUS-" + strconv.Itoa(id) + "-" + strconv.FormatInt(time.Now().Unix(), 10)
	res, err := gw.Charge(payment.ChargeRequest{
		ExternalID: extID, Amount: tarif,
		Description: "Retribusi bus entry #" + strconv.Itoa(id),
		Type: "qris",
	})
	if err != nil {
		response.Error(c, http.StatusBadGateway, "Gagal membuat tagihan QRIS", []response.ErrorItem{{Code: "GATEWAY_ERROR", Detail: err.Error()}})
		return
	}
	pay = models.BusPayment{
		IDEntry: id, ExternalID: res.ExternalID, Metode: "qris", Nominal: tarif,
		Status: "pending", Gateway: res.Provider, GatewayReference: res.ReferenceNo,
		QRString: res.QRString, ExpiresAt: res.ExpiresAt,
	}
	if err := db.BusDB.Create(&pay).Error; err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal menyimpan tagihan", nil)
		return
	}
	busLogEvent(id, "pay_qris", entry.TokenQR, extID)
	response.Success(c, http.StatusOK, "Tagihan QRIS dibuat", gin.H{
		"entry_id": id, "payment_id": pay.ID, "external_id": res.ExternalID,
		"reference_no": res.ReferenceNo, "qr_string": res.QRString, "expires_at": res.ExpiresAt,
	}, nil)
}

func BusPayQuery(c *gin.Context) {
	if db.BusDB == nil {
		response.Error(c, http.StatusServiceUnavailable, "Database bus masuk belum tersedia", nil)
		return
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		response.Error(c, http.StatusBadRequest, "id tidak valid", nil)
		return
	}
	var pay models.BusPayment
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
	if res.Status == "paid" && pay.Status != "paid" {
		if err := busMarkPaid(id, "qris", pay.Nominal, pay.ExternalID, res.ReferenceNo, "", "", res.PaidAt); err != nil {
			response.Error(c, http.StatusInternalServerError, "Gagal menyimpan hasil inquiry", nil)
			return
		}
		busLogEvent(id, "paid_query", "", res.RawStatus)
	}
	response.Success(c, http.StatusOK, "Status pembayaran diperbarui", gin.H{
		"entry_id": id, "status": res.Status, "gateway_status": res.RawStatus, "amount": res.Amount,
	}, nil)
}

func BusWebhookPayment(c *gin.Context) {
	if db.BusDB == nil {
		c.JSON(http.StatusOK, gin.H{"responseCode": "400", "responseMessage": "Not configured"})
		return
	}
	raw, err := io.ReadAll(io.LimitReader(c.Request.Body, 1<<20))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"responseCode": "400", "responseMessage": "Invalid Body"})
		return
	}
	var body struct {
		Event       string      `json:"event"`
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
		var entry models.BusEntry
		if db.BusDB.Where("token_qr = ?", body.Token).First(&entry).Error == nil {
			body.EntryID = entry.ID
		}
	}
	if body.EntryID == 0 && body.ExternalID != "" {
		var pay models.BusPayment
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
	if err := busMarkPaid(body.EntryID, method, amount, body.ExternalID, body.ReferenceNo, body.CardNo, string(raw), paidAt); err != nil {
		c.JSON(http.StatusOK, gin.H{"responseCode": "400", "responseMessage": "Failed Update"})
		return
	}
	busLogEvent(body.EntryID, "webhook_payment", body.Token, method)
	c.JSON(http.StatusOK, gin.H{"responseCode": "200", "responseMessage": "Successful"})
}

func BusWebhookAino(c *gin.Context) {
	if db.BusDB == nil {
		c.JSON(http.StatusOK, gin.H{"responseCode": "400", "responseMessage": "Not configured"})
		return
	}
	raw, err := io.ReadAll(io.LimitReader(c.Request.Body, 1<<20))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"responseCode": "400", "responseMessage": "Invalid Body"})
		return
	}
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
	var pay models.BusPayment
	if err := db.BusDB.Where("external_id = ?", res.ExternalID).First(&pay).Error; err != nil {
		c.JSON(http.StatusOK, gin.H{"responseCode": "400", "responseMessage": "Invalid Order ID"})
		return
	}
	if res.Amount > 0 && res.Amount != pay.Nominal {
		c.JSON(http.StatusOK, gin.H{"responseCode": "400", "responseMessage": "Amount Mismatch"})
		return
	}
	if res.Status == "paid" {
		if err := busMarkPaid(pay.IDEntry, "qris", pay.Nominal, pay.ExternalID, res.RawStatus, "", string(raw), res.PaidAt); err != nil {
			c.JSON(http.StatusOK, gin.H{"responseCode": "400", "responseMessage": "Failed Update"})
			return
		}
		busLogEvent(pay.IDEntry, "webhook_aino", "", res.RawStatus)
	} else {
		_ = db.BusDB.Model(&models.BusPayment{}).Where("id = ?", pay.ID).Updates(map[string]any{"status": res.Status}).Error
	}
	c.JSON(http.StatusOK, gin.H{"responseCode": "200", "responseMessage": "Successful"})
}
