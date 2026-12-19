package google

import (
	"errors"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/golang-jwt/jwt/v5"
)

// identity is who Google says the person is.
type identity struct{ sub, email, name string }

// errUnverified: the ID token has no email, or Google does not say it is
// verified. The browser lands on google_error=unverified.
var errUnverified = errors.New("Google says the email is not verified")

// idClaims are the claims of the ID token that hop reads. EmailVerified is
// read as any JSON value, so only the JSON value true counts.
type idClaims struct {
	Nonce         string `json:"nonce"`
	Email         string `json:"email"`
	EmailVerified any    `json:"email_verified"`
	Name          string `json:"name"`
	jwt.RegisteredClaims
}

// readIDToken reads and checks the ID token the token address sent. Its
// signature is not checked: the token came straight from Google's token
// address over https, for the client secret, which Google's OpenID Connect
// guide names as enough. Every error but errUnverified is fixed words, for
// the log.
func (h *Handler) readIDToken(raw, nonce string) (identity, error) {
	var c idClaims
	if _, _, err := jwt.NewParser().ParseUnverified(raw, &c); err != nil {
		return identity{}, errors.New("the ID token could not be read")
	}
	switch {
	case !slices.Contains(h.issuers, c.Issuer):
		return identity{}, errors.New("the ID token is from another issuer")
	case !slices.Contains(c.Audience, h.cfg.ClientID):
		return identity{}, errors.New("the ID token is for another client")
	case c.ExpiresAt == nil || !time.Now().Before(c.ExpiresAt.Add(5*time.Second)):
		return identity{}, errors.New("the ID token has no end, or has ended")
	case !same(c.Nonce, nonce):
		return identity{}, errors.New("the ID token's nonce is not the cookie's")
	case !goodSub(c.Subject):
		return identity{}, errors.New("the ID token's sub is empty or too long")
	}
	verified, _ := c.EmailVerified.(bool)
	if c.Email == "" || utf8.RuneCountInString(c.Email) > 255 || !verified {
		return identity{}, errUnverified
	}
	return identity{sub: c.Subject, email: c.Email, name: c.Name}, nil
}

// goodSub: 1 to 255 characters of printable ASCII, as Google's sub is and as
// the google_sub column (ascii) holds.
func goodSub(sub string) bool {
	if sub == "" || len(sub) > 255 {
		return false
	}
	for i := 0; i < len(sub); i++ {
		if sub[i] < 0x21 || sub[i] > 0x7e {
			return false
		}
	}
	return true
}
