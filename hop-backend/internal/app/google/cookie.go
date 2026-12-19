package google

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// cookie is what the browser carries between the start, the callback and the
// swap: an HS256 JWT signed with JWT_SECRET. After the start it holds the
// state, the nonce and the PKCE verifier; after a good callback, who Google
// says the person is and the SHA-256 of the hand-over, which alone travels in
// the address. Its purpose keeps it from ever being a session.
type cookie struct {
	Purpose  string `json:"purpose"`
	State    string `json:"state,omitempty"`
	Nonce    string `json:"nonce,omitempty"`
	Verifier string `json:"verifier,omitempty"`
	Email    string `json:"email,omitempty"`
	Name     string `json:"name,omitempty"`
	Handover string `json:"handover,omitempty"`
	jwt.RegisteredClaims
}

// setCookie signs c, good for cookieLife, and sets it. false: it answered 500.
func (h *Handler) setCookie(w http.ResponseWriter, c cookie) bool {
	now := time.Now()
	c.IssuedAt, c.ExpiresAt = jwt.NewNumericDate(now), jwt.NewNumericDate(now.Add(cookieLife))
	value, err := jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString([]byte(h.cfg.JWTSecret))
	if err != nil {
		slog.Error("google: signing the cookie", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return false
	}
	http.SetCookie(w, h.httpCookie(value, int(cookieLife/time.Second)))
	return true
}

// clearCookie sets the cookie empty, with Max-Age=0.
func (h *Handler) clearCookie(w http.ResponseWriter) {
	http.SetCookie(w, h.httpCookie("", -1))
}

func (h *Handler) httpCookie(value string, maxAge int) *http.Cookie {
	return &http.Cookie{Name: h.cookieName, Value: value, Path: "/", MaxAge: maxAge,
		Secure: h.secure, HttpOnly: true, SameSite: http.SameSiteLaxMode}
}

// readCookie reads the one cookie of the name, signed with JWT_SECRET, not
// past its end, and of the purpose given. A request with two of the name has
// none: one of them could be planted.
func (h *Handler) readCookie(r *http.Request, purpose string) (*cookie, bool) {
	all := r.CookiesNamed(h.cookieName)
	if len(all) != 1 {
		return nil, false
	}
	var c cookie
	if _, err := jwt.ParseWithClaims(all[0].Value, &c, func(*jwt.Token) (any, error) {
		return []byte(h.cfg.JWTSecret), nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithExpirationRequired()); err != nil {
		return nil, false
	}
	return &c, c.Purpose == purpose
}
