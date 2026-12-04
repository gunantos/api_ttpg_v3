package handler

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type hikCapture struct {
	Nopol      string
	NopolPhoto string
	BodyPhoto  string
	RawStatus  string
}

func hikDigestParams(header string) map[string]string {
	out := map[string]string{}
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(header)), "digest") {
		return out
	}
	re := regexp.MustCompile(`([a-zA-Z0-9_-]+)\s*=\s*(?:"([^"]*)"|([^,\s]*))`)
	for _, m := range re.FindAllStringSubmatch(header, -1) {
		k := strings.ToLower(m[1])
		v := m[2]
		if v == "" {
			v = m[3]
		}
		out[k] = v
	}
	return out
}

func hikDigestHeader(method, uri, user, pass, challenge string) string {
	p := hikDigestParams(challenge)
	realm := p["realm"]
	nonce := p["nonce"]
	qop := p["qop"]
	opaque := p["opaque"]
	ha1 := fmt.Sprintf("%x", md5.Sum([]byte(user+":"+realm+":"+pass)))
	ha2 := fmt.Sprintf("%x", md5.Sum([]byte(method+":"+uri)))
	cnonceBytes := make([]byte, 8)
	_, _ = rand.Read(cnonceBytes)
	cnonce := hex.EncodeToString(cnonceBytes)
	nc := "00000001"
	var response string
	if strings.Contains(qop, "auth") {
		response = fmt.Sprintf("%x", md5.Sum([]byte(ha1+":"+nonce+":"+nc+":"+cnonce+":auth:"+ha2)))
		return fmt.Sprintf(`Digest username="%s", realm="%s", nonce="%s", uri="%s", response="%s", qop=auth, nc=%s, cnonce="%s", opaque="%s"`,
			user, realm, nonce, uri, response, nc, cnonce, opaque)
	}
	response = fmt.Sprintf("%x", md5.Sum([]byte(ha1+":"+nonce+":"+ha2)))
	return fmt.Sprintf(`Digest username="%s", realm="%s", nonce="%s", uri="%s", response="%s", opaque="%s"`,
		user, realm, nonce, uri, response, opaque)
}

func busHIKGet(rawURL, user, pass string, timeout time.Duration) (*http.Response, error) {
	client := &http.Client{Timeout: timeout}
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusUnauthorized {
		return resp, nil
	}
	challenge := resp.Header.Get("WWW-Authenticate")
	resp.Body.Close()
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(challenge)), "digest") {
		return nil, fmt.Errorf("kamera tidak mendukung digest auth")
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	req2, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req2.Header.Set("Authorization", hikDigestHeader(http.MethodGet, u.RequestURI(), user, pass, challenge))
	return client.Do(req2)
}

func busHIKParse(body io.Reader, contentType string) hikCapture {
	var out hikCapture
	_, params, err := mime.ParseMediaType(contentType)
	if err != nil || params["boundary"] == "" {
		return out
	}
	mr := multipart.NewReader(body, params["boundary"])
	reType := regexp.MustCompile(`(?s)<eventType>(.*?)</eventType>`)
	rePlate := regexp.MustCompile(`(?s)<licensePlate>(.*?)</licensePlate>`)
	imgIndex := 0
	for {
		part, err := mr.NextPart()
		if err != nil {
			break
		}
		raw, _ := io.ReadAll(io.LimitReader(part, 10<<20))
		ct := strings.ToLower(part.Header.Get("Content-Type"))
		name := strings.ToLower(part.FileName())
		if strings.Contains(ct, "xml") {
			if m := reType.FindSubmatch(raw); len(m) > 1 && strings.EqualFold(strings.TrimSpace(string(m[1])), "anpr") {
				if pm := rePlate.FindSubmatch(raw); len(pm) > 1 {
					plate := strings.ToUpper(strings.TrimSpace(string(pm[1])))
					if plate != "" && !strings.EqualFold(plate, "unknown") {
						out.Nopol = plate
					} else {
						out.RawStatus = plate
					}
				}
			}
			continue
		}
		if !strings.HasPrefix(ct, "image/") {
			continue
		}
		imgIndex++
		kind := "body"
		if strings.Contains(name, "plate") || strings.Contains(name, "closeup") || imgIndex == 2 {
			kind = "anpr"
		}
		ext := "jpg"
		switch http.DetectContentType(raw) {
		case "image/png":
			ext = "png"
		case "image/webp":
			ext = "webp"
		}
		file, err := busSavePhotoBytes(kind, raw, ext)
		if err != nil {
			continue
		}
		if kind == "anpr" && out.NopolPhoto == "" {
			out.NopolPhoto = file
		}
		if kind == "body" && out.BodyPhoto == "" {
			out.BodyPhoto = file
		}
	}
	return out
}

func busHIKCapture() (hikCapture, error) {
	base := strings.TrimSpace(busConfig("hikvision_anpr_url"))
	user := strings.TrimSpace(busConfig("hikvision_anpr_user"))
	pass := strings.TrimSpace(busConfig("hikvision_anpr_pass"))
	if base == "" || user == "" {
		return hikCapture{}, fmt.Errorf("kamera ANPR belum dikonfigurasi")
	}
	channel := strings.TrimSpace(busConfig("hikvision_anpr_channel"))
	if channel == "" {
		channel = "1"
	}
	if _, err := strconv.Atoi(channel); err != nil {
		channel = "1"
	}
	target := strings.TrimRight(base, "/") + "/ISAPI/Traffic/MNPR/channels/" + channel
	resp, err := busHIKGet(target, user, pass, 20*time.Second)
	if err != nil {
		return hikCapture{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return hikCapture{}, fmt.Errorf("MNPR HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return busHIKParse(resp.Body, resp.Header.Get("Content-Type")), nil
}

func busCameraCaptureAll() (string, string, string) {
	ai, anpr, body := "", "", ""
	if hik, err := busHIKCapture(); err == nil {
		ai, anpr, body = hik.Nopol, hik.NopolPhoto, hik.BodyPhoto
	} else {
		ai, _ = busCameraANPRJSON()
		anpr, _ = busCameraPhoto("anpr", "hikvision_anpr_photo_url", "hikvision_anpr_user", "hikvision_anpr_pass")
	}
	if rtspBody, err := busBodyPhoto(); err == nil && rtspBody != "" {
		body = rtspBody
	}
	return ai, anpr, body
}

func busConfigFirst(keys ...string) string {
	for _, key := range keys {
		if v := strings.TrimSpace(busConfig(key)); v != "" {
			return v
		}
	}
	return ""
}

func busRTSPURL() (string, error) {
	raw := busConfigFirst("body_camera_rtsp_url", "hikvision_body_rtsp_url")
	if raw == "" {
		return "", fmt.Errorf("body_camera_rtsp_url belum dikonfigurasi")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	user := busConfigFirst("body_camera_rtsp_user", "hikvision_body_rtsp_user")
	pass := busConfigFirst("body_camera_rtsp_pass", "hikvision_body_rtsp_pass")
	if user != "" {
		u.User = url.UserPassword(user, pass)
	}
	return u.String(), nil
}

func busRTSPFrame() ([]byte, error) {
	target, err := busRTSPURL()
	if err != nil {
		return nil, err
	}
	bin := os.Getenv("FFMPEG_PATH")
	if bin == "" {
		for _, candidate := range []string{"ffmpeg", "/usr/bin/ffmpeg", "/usr/local/bin/ffmpeg", "/home/andtho89/.local/bin/ffmpeg"} {
			if _, err := exec.LookPath(candidate); err == nil {
				bin = candidate
				break
			}
		}
	}
	if bin == "" {
		bin = "ffmpeg"
	}
	dir, err := os.MkdirTemp("", "ttpg-rtsp-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	out := filepath.Join(dir, "frame.jpg")
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin,
		"-v", "error", "-rtsp_transport", "tcp", "-i", target,
		"-frames:v", "1", "-q:v", "3", "-y", out)
	cmd.Stdout = nil
	cmd.Stderr = nil
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("gagal mengambil frame RTSP: %w", err)
	}
	raw, err := os.ReadFile(out)
	if err != nil || len(raw) == 0 {
		return nil, fmt.Errorf("frame RTSP kosong")
	}
	return raw, nil
}

func busBodyPhoto() (string, error) {
	if raw, err := busRTSPFrame(); err == nil {
		ext := "jpg"
		switch http.DetectContentType(raw) {
		case "image/png":
			ext = "png"
		case "image/webp":
			ext = "webp"
		}
		if name, err := busSavePhotoBytes("body", raw, ext); err == nil {
			return name, nil
		}
	}
	return busCameraPhoto("body", "hikvision_body_photo_url", "hikvision_body_user", "hikvision_body_pass")
}
