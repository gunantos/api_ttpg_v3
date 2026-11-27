package payment

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	ainoCodeGenerateSuccess = "2004700"
	ainoCodeQuerySuccess    = "2005500"
)

type Aino struct{ settings Settings }

func NewAino(s Settings) (Gateway, error) {
	if s.BaseURL == "" {
		switch strings.ToLower(strings.TrimSpace(s.Env)) {
		case "production", "prod":
			s.BaseURL = "https://apg.ainosi.com"
		case "staging", "stg":
			s.BaseURL = "https://svc-core-go-stg.ainosi.com"
		default:
			s.BaseURL = "https://svc-core-go-dev.ainosi.com"
		}
	}
	if s.MerchantCode == "" || s.ServerKey == "" {
		return nil, ErrNotConfigured
	}
	return &Aino{settings: s}, nil
}

func init() { Register("aino", NewAino) }

func (g *Aino) Name() string { return "aino" }

func (g *Aino) authHeader() string {
	raw := g.settings.MerchantCode + ":" + g.settings.ServerKey
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(raw))
}

func ainoPaymentType(typeStr, bank string) (string, error) {
	t := strings.ToLower(strings.TrimSpace(typeStr))
	switch t {
	case "", "qris", "qr":
		return "qr", nil
	case "va", "virtual_account":
		b := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(bank), "va_"))
		switch b {
		case "bca", "bni", "bri", "mandiri":
			return "va_" + b, nil
		}
		return "", fmt.Errorf("aino: bank VA tidak dikenal (pilih bca/bni/bri/mandiri)")
	}
	if strings.HasPrefix(t, "va_") {
		switch strings.TrimPrefix(t, "va_") {
		case "bca", "bni", "bri", "mandiri":
			return t, nil
		}
		return "", fmt.Errorf("aino: bank VA tidak dikenal: %s", t)
	}
	if strings.HasPrefix(t, "ewallet_") {
		return t, nil
	}
	return "", fmt.Errorf("aino: tipe pembayaran tidak dikenal: %s", typeStr)
}

func (g *Aino) doJSON(path string, payload any) (int, []byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return 0, nil, err
	}
	httpReq, err := http.NewRequest(http.MethodPost, strings.TrimRight(g.settings.BaseURL, "/")+path, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("Authorization", g.authHeader())

	resp, err := (&http.Client{Timeout: 8 * time.Second}).Do(httpReq)
	if err != nil {
		return 0, nil, fmt.Errorf("aino tidak terjangkau: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, raw, nil
}

func ainoAmountValue(raw json.RawMessage) int {
	s := strings.TrimSpace(string(raw))
	s = strings.Trim(s, `"`)
	if v, err := strconv.Atoi(strings.SplitN(s, ".", 2)[0]); err == nil {
		return v
	}
	return 0
}

func ainoAmountFromRaw(raw json.RawMessage) int {
	if strings.HasPrefix(strings.TrimSpace(string(raw)), "{") {
		var obj struct {
			Value json.RawMessage `json:"value"`
		}
		if err := json.Unmarshal(raw, &obj); err == nil && len(obj.Value) > 0 {
			return ainoAmountValue(obj.Value)
		}
		return 0
	}
	return ainoAmountValue(raw)
}

func (g *Aino) Charge(req ChargeRequest) (*ChargeResult, error) {
	ptype, err := ainoPaymentType(req.Type, req.Bank)
	if err != nil {
		return nil, err
	}
	callback := strings.TrimSpace(g.settings.CallbackURL)
	if callback == "" {
		return nil, fmt.Errorf("aino: callback URL wajib dikonfigurasi (key_configs payment_gateway_callback_url)")
	}
	if len(callback) > 100 {
		return nil, fmt.Errorf("aino: callback URL maksimal 100 karakter")
	}
	if u, err := url.Parse(callback); err != nil || u.Scheme != "https" || u.Host == "" {
		return nil, fmt.Errorf("aino: callback URL wajib HTTPS yang valid")
	}
	payload := map[string]any{
		"payment_type": ptype,
		"transaction_details": map[string]any{
			"order_id":     req.ExternalID,
			"gross_amount": req.Amount,
		},
		"callback": callback,
	}

	status, raw, err := g.doJSON("/payment/v1/request", payload)
	if err != nil {
		return nil, err
	}

	var out struct {
		ResponseCode     string          `json:"responseCode"`
		ResponseMessage  string          `json:"responseMessage"`
		ReferenceNo      string          `json:"referenceNo"`
		PartnerReference string          `json:"partnerReferenceNo"`
		ExpiryDate       string          `json:"expiryDate"`
		PaymentType      string          `json:"paymentType"`
		Amount           json.RawMessage `json:"amount"`
		PaymentContent   string          `json:"paymentContent"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("respons aino tidak valid: %w", err)
	}
	if status != http.StatusOK || out.ResponseCode != ainoCodeGenerateSuccess {
		msg := strings.TrimSpace(out.ResponseMessage)
		if msg == "" {
			msg = strings.TrimSpace(string(raw))
		}
		return nil, fmt.Errorf("aino HTTP %d %s: %s", status, out.ResponseCode, msg)
	}
	if out.PaymentContent == "" {
		return nil, fmt.Errorf("aino tidak mengembalikan paymentContent")
	}

	res := &ChargeResult{
		Provider:    "aino",
		ExternalID:  req.ExternalID,
		ReferenceNo: out.ReferenceNo,
		PaymentType: out.PaymentType,
	}
	if res.ExternalID == "" {
		res.ExternalID = out.PartnerReference
	}
	if res.PaymentType == "" {
		res.PaymentType = ptype
	}
	if strings.HasPrefix(res.PaymentType, "va_") {
		res.VANumber = out.PaymentContent
	} else {
		res.QRString = out.PaymentContent
	}
	if out.ExpiryDate != "" {
		for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05-07:00", "2006-01-02 15:04:05"} {
			if t, err := time.Parse(layout, out.ExpiryDate); err == nil {
				res.ExpiresAt = &t
				break
			}
		}
	}
	return res, nil
}

func ainoMapStatus(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "paid", "success", "settlement", "00", "02":
		return "paid"
	case "pending", "waiting", "01":
		return "pending"
	case "fail", "failed", "cancel", "cancelled", "05", "07":
		return "failed"
	case "expired", "expire":
		return "expired"
	}
	return ""
}

func (g *Aino) Query(req QueryRequest) (*QueryResult, error) {
	if strings.TrimSpace(req.ExternalID) == "" || strings.TrimSpace(req.ReferenceNo) == "" {
		return nil, fmt.Errorf("aino: order_id dan reference_no wajib untuk inquiry")
	}
	payload := map[string]any{
		"order_id":     req.ExternalID,
		"reference_no": req.ReferenceNo,
	}
	status, raw, err := g.doJSON("/payment/v1/inquiry", payload)
	if err != nil {
		return nil, err
	}

	var out struct {
		ResponseCode        string          `json:"responseCode"`
		ResponseMessage     string          `json:"responseMessage"`
		ReferenceNo         string          `json:"referenceNo"`
		ReferenceNumber     string          `json:"referenceNumber"`
		PartnerReferenceNo  string          `json:"partnerReferenceNo"`
		PartnerReferenceNum string          `json:"partnerReferenceNumber"`
		Amount              json.RawMessage `json:"amount"`
		TransactionStatus   string          `json:"transactionStatusDesc"`
		LatestStatus        string          `json:"latestTransactionStatus"`
		StatusCode          string          `json:"statusCode"`
		StatusLabel         string          `json:"statusLabel"`
		PaidTime            string          `json:"paidTime"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("respons aino tidak valid: %w", err)
	}
	if status != http.StatusOK || (out.ResponseCode != ainoCodeQuerySuccess && out.ResponseCode != ainoCodeGenerateSuccess) {
		msg := strings.TrimSpace(out.ResponseMessage)
		if msg == "" {
			msg = strings.TrimSpace(string(raw))
		}
		return nil, fmt.Errorf("aino HTTP %d %s: %s", status, out.ResponseCode, msg)
	}

	ref := out.ReferenceNo
	if ref == "" {
		ref = out.ReferenceNumber
	}
	partner := out.PartnerReferenceNo
	if partner == "" {
		partner = out.PartnerReferenceNum
	}
	if partner == "" {
		partner = req.ExternalID
	}

	rawStatus := out.TransactionStatus
	if rawStatus == "" {
		rawStatus = out.LatestStatus
	}
	if rawStatus == "" {
		rawStatus = out.StatusLabel
	}
	if rawStatus == "" {
		rawStatus = out.StatusCode
	}
	mapped := ainoMapStatus(out.TransactionStatus)
	if mapped == "" {
		mapped = ainoMapStatus(out.LatestStatus)
	}
	if mapped == "" {
		mapped = ainoStatusCodeStatus(out.StatusCode, out.StatusLabel)
	}
	if mapped == "" {
		mapped = ainoMapStatus(rawStatus)
	}

	res := &QueryResult{
		RawStatus:   rawStatus,
		Status:      mapped,
		Amount:      ainoAmountFromRaw(out.Amount),
		ReferenceNo: ref,
	}
	if res.Status == "" {
		res.Status = "pending"
	}
	if out.PaidTime != "" {
		for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05-07:00", "2006-01-02 15:04:05"} {
			if t, err := time.Parse(layout, out.PaidTime); err == nil {
				res.PaidAt = &t
				break
			}
		}
	}
	return res, nil
}

func ainoStatusCodeStatus(code, label string) string {
	switch strings.TrimSpace(code) {
	case "3":
		return "paid"
	case "1":
		return "pending"
	case "2":
		return "expired"
	case "4", "5":
		return "failed"
	}
	switch strings.ToLower(strings.TrimSpace(label)) {
	case "paid", "success", "settlement":
		return "paid"
	case "pending", "waiting":
		return "pending"
	case "expired", "expire":
		return "expired"
	case "fail", "failed", "cancel", "canceled", "cancelled":
		return "failed"
	}
	return ""
}

func (g *Aino) VerifyWebhook(r *http.Request, body []byte) (*WebhookResult, error) {
	var n struct {
		ReferenceNo        string          `json:"referenceNo"`
		AcquireReferenceNo string          `json:"acquireReferenceNo"`
		OrderID            string          `json:"orderId"`
		OrderDate          string          `json:"orderDate"`
		PaymentType        string          `json:"paymentType"`
		Amount             json.RawMessage `json:"amount"`
		StatusCode         string          `json:"statusCode"`
		StatusLabel        string          `json:"statusLabel"`
	}
	if err := json.Unmarshal(body, &n); err != nil {
		return nil, fmt.Errorf("body aino tidak valid: %w", err)
	}
	if strings.TrimSpace(n.OrderID) == "" {
		return nil, fmt.Errorf("body aino tidak memuat orderId")
	}
	rawStatus := strings.TrimSpace(n.StatusLabel)
	if rawStatus == "" {
		rawStatus = strings.TrimSpace(n.StatusCode)
	}
	res := &WebhookResult{
		ExternalID: n.OrderID,
		RawStatus:  rawStatus,
		Status:     ainoStatusCodeStatus(n.StatusCode, n.StatusLabel),
		Amount:     ainoAmountValue(n.Amount),
	}
	if res.Status == "" {
		res.Status = "pending"
	}
	if res.Status == "paid" {
		if t, err := time.Parse("2006-01-02 15:04:05", strings.TrimSpace(n.OrderDate)); err == nil {
			res.PaidAt = &t
		} else {
			now := time.Now()
			res.PaidAt = &now
		}
	}
	return res, nil
}
