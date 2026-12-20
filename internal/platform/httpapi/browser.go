package httpapi

import (
	"net/http"
	"strings"

	"dtros.panel/backend/internal/auth"
)

// 只有显式选用同源浏览器模式时才读写刷新 Cookie。业务请求始终验证 Bearer。
func browserMode(r *http.Request) bool {
	v := r.Header.Get("X-DTROS-Session")
	return v == "session" || v == "remember"
}
func refreshCookie(r *http.Request) *http.Cookie {
	c := &http.Cookie{Name: "dtros_user", Path: "/api/v1/auth/refresh", HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: r.TLS != nil}
	admin := strings.HasPrefix(r.URL.Path, "/api/v1/admin/")
	if admin {
		c.Name = "dtros_admin"
		c.Path = "/api/v1/admin/auth/refresh"
	}
	if r.Header.Get("X-DTROS-Session") == "remember" {
		c.MaxAge = 30 * 24 * 3600
		if admin {
			c.MaxAge = 8 * 3600
		}
	}
	return c
}
func refreshValue(r *http.Request, body string) string {
	if !browserMode(r) {
		return body
	}
	cookie, err := r.Cookie(refreshCookie(r).Name)
	if err != nil || body != "" {
		return ""
	}
	return cookie.Value
}
func (api IdentityAPI) browserResponse(w http.ResponseWriter, r *http.Request, data any) any {
	if !browserMode(r) {
		return data
	}
	c := refreshCookie(r)
	c.Secure = c.Secure || api.SecureCookie
	if tokens, ok := data.(auth.Tokens); ok {
		c.Value = tokens.Refresh
		tokens.Refresh = ""
		http.SetCookie(w, c)
		return tokens
	}
	if strings.HasSuffix(r.URL.Path, "/auth/logout") || strings.HasSuffix(r.URL.Path, "/auth/logout-all") {
		c.MaxAge = -1
		http.SetCookie(w, c)
	}
	return data
}
