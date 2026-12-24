package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"edge-manager/internal/api"
)

type Panel struct {
	Mode, Password, Listen, Instance string
	Demo                             bool
	admin                            adminAuth
}

const (
	sessionLifetime  = 12 * time.Hour
	sessionIdle      = 30 * time.Minute
	maxSessions      = 32
	loginWindow      = 10 * time.Minute
	maxLoginFailures = 5
	maxLoginClients  = 2048
)

type adminSession struct {
	issued   time.Time
	lastSeen time.Time
}

type loginAttempt struct {
	failures int
	until    time.Time
}

type adminAuth struct {
	mu       sync.Mutex
	sessions map[[32]byte]adminSession
	attempts map[string]loginAttempt
}

func (a *Panel) Required() bool { return !a.Demo || a.Password != "" }

func SecretEqual(a, b string) bool {
	x, y := sha256.Sum256([]byte(a)), sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(x[:], y[:]) == 1
}

func clientAddress(r *http.Request) string {
	host, _, e := net.SplitHostPort(r.RemoteAddr)
	if e != nil {
		return "unknown"
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.String()
	}
	return "unknown"
}

// A private panel can be accessed by several SSH forwarding ports in the same
// browser. HTTP cookies are not port-scoped, so different instances use
// distinct cookie names based on their actual listener.
func (a *Panel) CookieName() string {
	h := sha256.Sum256([]byte(a.Mode + "|" + a.Listen + "|" + a.Instance))
	return "edge_session_" + hex.EncodeToString(h[:8])
}

func (a *Panel) cookie(r *http.Request, value string, maxAge int) *http.Cookie {
	return &http.Cookie{Name: a.CookieName(), Value: value, Path: "/", HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteStrictMode, MaxAge: maxAge}
}

func sessionKey(r *http.Request, name string) ([32]byte, bool) {
	c, e := r.Cookie(name)
	if e != nil || len(c.Value) != 43 {
		return [32]byte{}, false
	}
	raw, e := base64.RawURLEncoding.DecodeString(c.Value)
	if e != nil || len(raw) != 32 {
		return [32]byte{}, false
	}
	return sha256.Sum256(raw), true
}

func (a *Panel) hasSession(r *http.Request) bool {
	key, ok := sessionKey(r, a.CookieName())
	if !ok {
		return false
	}
	now := time.Now()
	a.admin.mu.Lock()
	defer a.admin.mu.Unlock()
	s, ok := a.admin.sessions[key]
	if !ok {
		return false
	}
	if now.Sub(s.issued) >= sessionLifetime || now.Sub(s.lastSeen) >= sessionIdle {
		delete(a.admin.sessions, key)
		return false
	}
	// Background polling is not an administrator action. Only a browser action
	// or an API request explicitly marked as user activity resets the idle timer.
	if r.Header.Get("X-Edge-Activity") == "1" || !safeMethod(r.Method) || !strings.HasPrefix(r.URL.Path, "/api/") {
		s.lastSeen = now
		a.admin.sessions[key] = s
	}
	return true
}

func (a *Panel) invalidateSession(r *http.Request) {
	if key, ok := sessionKey(r, a.CookieName()); ok {
		a.admin.mu.Lock()
		delete(a.admin.sessions, key)
		a.admin.mu.Unlock()
	}
}

func (a *Panel) newSession(r *http.Request) (string, error) {
	var raw [32]byte
	if _, e := rand.Read(raw[:]); e != nil {
		return "", e
	}
	key := sha256.Sum256(raw[:])
	now := time.Now()
	a.admin.mu.Lock()
	defer a.admin.mu.Unlock()
	if a.admin.sessions == nil {
		a.admin.sessions = make(map[[32]byte]adminSession)
	}
	if old, ok := sessionKey(r, a.CookieName()); ok {
		delete(a.admin.sessions, old)
	}
	var oldestKey [32]byte
	var oldest time.Time
	for k, s := range a.admin.sessions {
		if now.Sub(s.issued) >= sessionLifetime || now.Sub(s.lastSeen) >= sessionIdle {
			delete(a.admin.sessions, k)
			continue
		}
		if oldest.IsZero() || s.issued.Before(oldest) {
			oldest = s.issued
			oldestKey = k
		}
	}
	if len(a.admin.sessions) >= maxSessions {
		delete(a.admin.sessions, oldestKey)
	}
	a.admin.sessions[key] = adminSession{issued: now, lastSeen: now}
	return base64.RawURLEncoding.EncodeToString(raw[:]), nil
}

// Rate limiting is keyed only by the actual TCP peer. Forwarded addresses
// are deliberately ignored because the panel is accessed through SSH/WireGuard.
func (a *Panel) checkCredentials(r *http.Request, user, password string) (bool, time.Duration) {
	now := time.Now()
	ip := clientAddress(r)
	a.admin.mu.Lock()
	defer a.admin.mu.Unlock()
	if a.admin.attempts == nil {
		a.admin.attempts = make(map[string]loginAttempt)
	}
	for key, entry := range a.admin.attempts {
		if !now.Before(entry.until) {
			delete(a.admin.attempts, key)
		}
	}
	attempt := a.admin.attempts[ip]
	if attempt.failures >= maxLoginFailures {
		return false, time.Until(attempt.until)
	}
	if a.Password != "" && SecretEqual(user, "admin") && SecretEqual(password, a.Password) {
		delete(a.admin.attempts, ip)
		return true, 0
	}
	if attempt.failures == 0 && len(a.admin.attempts) >= maxLoginClients {
		return false, loginWindow
	}
	if attempt.failures == 0 {
		attempt.until = now.Add(loginWindow)
	}
	attempt.failures++
	if attempt.failures == maxLoginFailures {
		attempt.until = now.Add(loginWindow)
		log.Printf("admin authentication rate limited (%s)", ip)
	}
	a.admin.attempts[ip] = attempt
	if attempt.failures >= maxLoginFailures {
		return false, loginWindow
	}
	log.Printf("admin authentication failed (%s)", ip)
	return false, 0
}

func authFailure(w http.ResponseWriter, retry time.Duration) {
	if retry > 0 {
		seconds := int(retry/time.Second) + 1
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
		api.Send(w, http.StatusTooManyRequests, map[string]string{"error": fmt.Sprintf("登录失败次数过多，请在 %d 分钟后重试。", (seconds+59)/60)})
		return
	}
	api.Send(w, http.StatusUnauthorized, map[string]string{"error": "用户名或密码错误，或登录已失效。"})
}

func safeMethod(method string) bool { return method == http.MethodGet || method == http.MethodHead }
func sameOriginRequest(r *http.Request) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		u, e := url.Parse(origin)
		if e != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
			return false
		}
		scheme := "http"
		if r.TLS != nil {
			scheme = "https"
		}
		if u.Scheme != scheme || !strings.EqualFold(u.Host, r.Host) {
			return false
		}
	}
	return true
}

func (a *Panel) managementHostAllowed(r *http.Request) bool {
	if a.Listen == "" {
		// In-process handlers have no listener, while the executable always
		// sets one before serving requests.
		return true
	}
	bound, _, err := net.SplitHostPort(a.Listen)
	if err != nil {
		return false
	}
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		host = strings.Trim(r.Host, "[]")
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.Equal(net.ParseIP(bound)))
}

func setSecurityHeaders(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self'; script-src 'self'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'; object-src 'none'")
	h.Set("Cache-Control", "no-store")
	if r.TLS != nil {
		h.Set("Strict-Transport-Security", "max-age=31536000")
	}
}

func (a *Panel) Protect(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		setSecurityHeaders(w, r)
		if !a.managementHostAllowed(r) {
			api.Send(w, http.StatusForbidden, map[string]string{"error": "请使用本机地址或节点 WireGuard 地址访问管理端"})
			return
		}
		isAPI := strings.HasPrefix(r.URL.Path, "/api/")
		if (!safeMethod(r.Method) || isAPI) && !sameOriginRequest(r) {
			api.Send(w, 403, map[string]string{"error": "不允许跨站访问管理接口"})
			return
		}
		if !safeMethod(r.Method) && r.Header.Get("X-Edge-Request") != "1" {
			api.Send(w, 403, map[string]string{"error": "无效的管理请求"})
			return
		}
		// Public assets contain UI code only. All application data requires an
		// authenticated session or an explicitly supplied API Basic credential.
		if safeMethod(r.Method) {
			switch r.URL.Path {
			case "/login", "/login.html":
				if !a.Required() || a.hasSession(r) {
					http.Redirect(w, r, "/", http.StatusSeeOther)
					return
				}
				h.ServeHTTP(w, r)
				return
			case "/login.js", "/style.css", "/logo.svg":
				h.ServeHTTP(w, r)
				return
			}
		}
		if r.Method == http.MethodPost && r.URL.Path == "/api/auth/login" {
			h.ServeHTTP(w, r)
			return
		}
		if !a.Required() || a.hasSession(r) {
			h.ServeHTTP(w, r)
			return
		}
		if isAPI && r.URL.Path != "/api/auth/logout" && r.Header.Get("Sec-Fetch-Site") == "" && r.Header.Get("Origin") == "" {
			// Keep credential-based API/CLI compatibility without showing a browser
			// Basic Auth pop-up or allowing cached browser credentials to
			// silently restore an expired or signed-out UI session.
			if u, p, ok := r.BasicAuth(); ok {
				valid, retry := a.checkCredentials(r, u, p)
				if valid {
					h.ServeHTTP(w, r)
					return
				}
				authFailure(w, retry)
				return
			}
		}
		http.SetCookie(w, a.cookie(r, "", -1))
		if isAPI {
			api.Send(w, 401, map[string]string{"error": "登录已失效，请重新登录"})
			return
		}
		if safeMethod(r.Method) {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		authFailure(w, 0)
	})
}

func (a *Panel) Login(w http.ResponseWriter, r *http.Request) {
	if !a.Required() {
		api.Send(w, 200, map[string]bool{"ok": true})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	var v struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if e := api.Decode(r, &v); e != nil {
		api.Fail(w, errors.New("登录请求格式无效"))
		return
	}
	valid, retry := a.checkCredentials(r, v.Username, v.Password)
	if !valid {
		authFailure(w, retry)
		return
	}
	token, e := a.newSession(r)
	if e != nil {
		api.Send(w, 500, map[string]string{"error": "无法创建登录会话"})
		return
	}
	http.SetCookie(w, a.cookie(r, token, 0))
	log.Printf("admin signed in (%s)", clientAddress(r))
	api.Send(w, 200, map[string]bool{"ok": true})
}

func (a *Panel) Logout(w http.ResponseWriter, r *http.Request) {
	a.invalidateSession(r)
	http.SetCookie(w, a.cookie(r, "", -1))
	log.Printf("admin signed out (%s)", clientAddress(r))
	api.Send(w, 200, map[string]bool{"ok": true})
}

// Serve the source panel over a loopback SSH forward and the node panel over
// its own WireGuard IP (or a local loopback). A wildcard listener is rejected.
func ValidatePanelListen(mode, listen, nodeIP string, demo bool) error {
	host, port, e := net.SplitHostPort(listen)
	if e != nil {
		return errors.New("管理监听地址必须是 IP:端口")
	}
	n, e := strconv.Atoi(port)
	if e != nil || n < 1 || n > 65535 {
		return errors.New("管理监听端口无效")
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return errors.New("管理监听使用明确的 IP 地址")
	}
	if ip.IsLoopback() {
		return nil
	}
	if !demo && mode == "node" && ip.IsPrivate() && ip.Equal(net.ParseIP(nodeIP)) {
		return nil
	}
	return errors.New("管理端仅允许本机回环或节点自己的 WireGuard 地址，请通过 SSH 隧道或 WireGuard 访问")
}
