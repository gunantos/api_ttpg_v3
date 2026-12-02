package handler

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/andtho89/ttpg/internal/config"
	"github.com/andtho89/ttpg/internal/db"
	"github.com/andtho89/ttpg/internal/models"
	"github.com/andtho89/ttpg/internal/payment"
)

func busConfig(key string) string {
	if db.BusDB == nil {
		return ""
	}
	var row models.BusConfig
	if err := db.BusDB.Where("key_configs = ?", key).First(&row).Error; err != nil {
		return ""
	}
	return strings.TrimSpace(row.ValueConfigs)
}

func busConfigInt(key string, fallback int) int {
	v := busConfig(key)
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return fallback
	}
	return n
}

func busWIB() *time.Location {
	return time.FixedZone("WIB", 7*60*60)
}

func busRandomToken() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

func busGateway() (payment.Gateway, error) {
	provider := strings.ToLower(busConfig("payment_gateway"))
	if provider == "" {
		provider = "aino"
	}
	s := payment.Settings{
		CallbackURL:  busConfig("payment_gateway_callback_url"),
		Env:          busConfig("aino_env"),
		BaseURL:      busConfig("aino_api_url"),
		MerchantCode: busConfig("aino_merchant_code"),
		ServerKey:    busConfig("aino_secret_key"),
	}
	return payment.New(provider, s)
}

func busPhotoDir(kind string) string {
	return filepath.Join(config.C.UploadDir, "bus", kind)
}

func busSavePhotoBytes(kind string, data []byte, ext string) (string, error) {
	if ext == "" {
		ext = "jpg"
	}
	dir := busPhotoDir(kind)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	name := fmt.Sprintf("%d_%s.%s", time.Now().Unix(), busRandomToken()[:8], ext)
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
		return "", err
	}
	return name, nil
}

func busSaveUpload(fh *multipart.FileHeader, kind string) (string, error) {
	f, err := fh.Open()
	if err != nil {
		return "", err
	}
	defer f.Close()
	head := make([]byte, 512)
	n, _ := f.Read(head)
	ext := ""
	switch http.DetectContentType(head[:n]) {
	case "image/jpeg":
		ext = "jpg"
	case "image/png":
		ext = "png"
	case "image/webp":
		ext = "webp"
	default:
		return "", fmt.Errorf("format foto harus JPG, PNG, atau WebP")
	}
	if fh.Size > 5<<20 {
		return "", fmt.Errorf("ukuran foto maksimal 5MB")
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	dir := busPhotoDir(kind)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	name := fmt.Sprintf("%d_%s.%s", time.Now().Unix(), busRandomToken()[:8], ext)
	out, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		return "", err
	}
	defer out.Close()
	if _, err := io.Copy(out, io.LimitReader(f, 5<<20)); err != nil {
		return "", err
	}
	return name, nil
}

func busHTTPGet(url, user, pass string) ([]byte, error) {
	if url == "" {
		return nil, fmt.Errorf("URL kamera belum dikonfigurasi")
	}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	if user != "" {
		req.SetBasicAuth(user, pass)
	}
	resp, err := (&http.Client{Timeout: 8 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("kamera HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 8<<20))
}

func busCameraANPRJSON() (string, error) {
	url := busConfig("hikvision_anpr_url")
	user := busConfig("hikvision_anpr_user")
	pass := busConfig("hikvision_anpr_pass")
	if url == "" {
		return "", nil
	}
	raw, err := busHTTPGet(url, user, pass)
	if err != nil {
		return "", err
	}
	var obj map[string]interface{}
	if err := json.Unmarshal(raw, &obj); err != nil {
		return "", nil
	}
	for _, k := range []string{"ai_nopol", "plateNo", "licensePlate", "nopol", "plate_number"} {
		if v, ok := obj[k]; ok {
			s := strings.TrimSpace(fmt.Sprint(v))
			if s != "" && s != "<nil>" {
				return strings.ToUpper(s), nil
			}
		}
	}
	return "", nil
}

func busCameraPhoto(kind, urlKey, userKey, passKey string) (string, error) {
	url := busConfig(urlKey)
	user := busConfig(userKey)
	pass := busConfig(passKey)
	if url == "" {
		return "", nil
	}
	raw, err := busHTTPGet(url, user, pass)
	if err != nil {
		return "", err
	}
	ext := "jpg"
	switch http.DetectContentType(raw) {
	case "image/png":
		ext = "png"
	case "image/webp":
		ext = "webp"
	}
	return busSavePhotoBytes(kind, raw, ext)
}

func busGateOpen(entryID int, token string) string {
	url := busConfig("gate_open_url")
	if url == "" {
		return "gate_open_url belum dikonfigurasi"
	}
	body, _ := json.Marshal(map[string]interface{}{
		"token": token, "entry_id": entryID, "action": "open",
	})
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err.Error()
	}
	req.Header.Set("Content-Type", "application/json")
	if t := busConfig("gate_token"); t != "" {
		req.Header.Set("Authorization", "Bearer "+t)
	}
	resp, err := (&http.Client{Timeout: 8 * time.Second}).Do(req)
	if err != nil {
		return err.Error()
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	return fmt.Sprintf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
}

func busLogEvent(entryID int, event, token, hasil string) {
	if db.BusDB == nil {
		return
	}
	row := models.BusGateEvent{IDEntry: entryID, Event: event, Token: token, Hasil: hasil}
	_ = db.BusDB.Create(&row).Error
}
