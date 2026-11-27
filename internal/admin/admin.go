package admin

import (
	_ "embed"

	"net/http"
	"strings"

	"github.com/andtho89/ttpg/internal/models"
	"github.com/andtho89/ttpg/internal/platform/auth"
	"github.com/gin-gonic/gin"
)

//go:embed admin.html
var adminPage []byte

//go:embed login.html
var loginPage []byte

const tokenCookie = "ttpg_token"

func cookieToken(c *gin.Context) string {
	if v, err := c.Cookie(tokenCookie); err == nil {
		return v
	}
	return ""
}

func validSession(c *gin.Context) (*auth.Claims, bool) {
	tok := cookieToken(c)
	if tok == "" {
		return nil, false
	}
	claims, err := auth.ValidateToken(tok)
	if err != nil {
		return nil, false
	}
	return claims, true
}

func isLoginPath(path string) bool {
	return path == "/admin/login" || path == "/admin/login/"
}

func Serve(c *gin.Context) {
	c.Header("Cache-Control", "no-store, max-age=0")

	if isLoginPath(c.Request.URL.Path) {
		if _, ok := validSession(c); ok {
			c.Redirect(http.StatusFound, "/admin")
			return
		}
		c.Data(http.StatusOK, "text/html; charset=utf-8", loginPage)
		return
	}

	if tok := strings.TrimSpace(c.Query("token")); tok != "" {
		if _, err := auth.ValidateToken(tok); err == nil {
			setTokenCookie(c, tok)
			c.Redirect(http.StatusFound, "/admin")
			return
		}
	}

	if _, ok := validSession(c); !ok {
		c.Redirect(http.StatusFound, "/admin/login")
		return
	}

	c.Data(http.StatusOK, "text/html; charset=utf-8", adminPage)
}

func setTokenCookie(c *gin.Context, token string) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     tokenCookie,
		Value:    token,
		Path:     "/",
		MaxAge:   int(auth.TokenExpiry.Seconds()),
		HttpOnly: false,
		SameSite: http.SameSiteLaxMode,
	})
}

func clearTokenCookie(c *gin.Context) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     tokenCookie,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: false,
		SameSite: http.SameSiteLaxMode,
	})
}

func ShowLoginForm(c *gin.Context) {
	Serve(c)
}

func ProcessLogin(c *gin.Context) {
	username := strings.TrimSpace(c.PostForm("username"))
	password := c.PostForm("password")

	if username == "" || password == "" {
		c.Redirect(http.StatusFound, "/admin/login?error=1&msg="+urlEncode("Username dan password wajib diisi."))
		return
	}

	var user models.TtpgUser
	err := auth.UsersDB.Where("username = ?", username).First(&user).Error
	if err != nil {
		c.Redirect(http.StatusFound, "/admin/login?error=1")
		return
	}

	if user.IsBlock != 0 || (user.IsApproved != nil && *user.IsApproved == 0) {
		c.Redirect(http.StatusFound, "/admin/login?error=1&msg="+urlEncode("Akun Anda tidak aktif atau belum disetujui."))
		return
	}

	if !auth.CheckPassword(user.Password, password) {
		c.Redirect(http.StatusFound, "/admin/login?error=1")
		return
	}

	role := auth.RoleFromUser(&user)
	token, err := auth.GenerateToken(user.ID, role, auth.ParsePOIDs(user.PoIDOrEmpty()))
	if err != nil {
		c.Redirect(http.StatusFound, "/admin/login?error=1&msg="+urlEncode("Gagal membuat sesi. Coba lagi."))
		return
	}

	setTokenCookie(c, token)
	c.Redirect(http.StatusFound, "/admin")
}

func Logout(c *gin.Context) {
	clearTokenCookie(c)
	if strings.Contains(c.GetHeader("Accept"), "text/html") {
		c.Redirect(http.StatusFound, "/admin/login")
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "Logout berhasil"})
}

func urlEncode(s string) string {
	r := strings.NewReplacer(
		" ", "%20",
		"?", "%3F",
		"&", "%26",
		"=", "%3D",
		"#", "%23",
		"+", "%2B",
	)
	return r.Replace(s)
}
