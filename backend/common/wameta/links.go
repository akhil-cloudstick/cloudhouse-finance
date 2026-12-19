package wameta

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
)

/* Links customers open from a message (the bill, the offer): <link base>/l/<token>. The token says what it opens and
 * is signed with the app secret, so it cannot be guessed or changed; nothing is stored for it. */

// LinkToken is the signed token for one page: kind (the product's own, e.g. "sb" a retail bill), shop and record id.
func (s *Service) LinkToken(kind string, shopID, id uint) string {
	raw := fmt.Sprintf("%s.%d.%d", kind, shopID, id)
	return base64.RawURLEncoding.EncodeToString([]byte(raw)) + "." + s.linkSig(raw)
}

// LinkURLFor is the full address of a token's page ("" while the product has no public link base).
func (s *Service) LinkURLFor(token string) string {
	if s.cfg.LinkURL == "" {
		return ""
	}
	return s.cfg.LinkURL + "/l/" + token
}

// ParseLink checks a token and says what it opens.
func (s *Service) ParseLink(token string) (kind string, shopID, id uint, ok bool) {
	parts := strings.SplitN(token, ".", 2)
	if len(parts) != 2 {
		return "", 0, 0, false
	}
	b, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return "", 0, 0, false
	}
	raw := string(b)
	if !hmac.Equal([]byte(s.linkSig(raw)), []byte(parts[1])) {
		return "", 0, 0, false
	}
	f := strings.Split(raw, ".")
	if len(f) != 3 {
		return "", 0, 0, false
	}
	sh, err1 := strconv.ParseUint(f[1], 10, 64)
	n, err2 := strconv.ParseUint(f[2], 10, 64)
	if err1 != nil || err2 != nil {
		return "", 0, 0, false
	}
	return f[0], uint(sh), uint(n), true
}

func (s *Service) linkSig(raw string) string {
	key := s.cfg.AppSecret
	if key == "" {
		key = s.cfg.VerifyToken + s.cfg.Product
	}
	m := hmac.New(sha256.New, []byte("wa-link:"+key))
	m.Write([]byte(raw))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))[:16]
}
