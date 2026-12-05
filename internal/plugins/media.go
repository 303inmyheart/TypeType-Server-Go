package plugins

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"strconv"
	"strings"
	"time"
)

const mediaTTL = 12 * time.Hour

// signer makes the media links the server hands out for plugin streams: only a URL a plugin returned, signed by
// this server, goes through the plugin media proxy, so it never becomes an open proxy.
type signer struct{ key []byte }

func (s *signer) mac(payload string) string {
	m := hmac.New(sha256.New, s.key)
	m.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// Sign returns the token for raw, served by plugin id, valid for mediaTTL.
func (s *signer) Sign(id, raw string, now time.Time) string {
	payload := "pm1." + base64.RawURLEncoding.EncodeToString([]byte(id)) + "." +
		base64.RawURLEncoding.EncodeToString([]byte(raw)) + "." + strconv.FormatInt(now.Add(mediaTTL).Unix(), 10)
	return payload + "." + s.mac(payload)
}

// Verify returns the plugin id and URL of a token this server signed and that has not expired.
func (s *signer) Verify(token string, now time.Time) (id, raw string, ok bool) {
	i := strings.LastIndexByte(token, '.')
	if i < 0 || len(s.key) == 0 {
		return "", "", false
	}
	payload, mac := token[:i], token[i+1:]
	if !hmac.Equal([]byte(mac), []byte(s.mac(payload))) {
		return "", "", false
	}
	parts := strings.Split(payload, ".")
	if len(parts) != 4 || parts[0] != "pm1" {
		return "", "", false
	}
	exp, err := strconv.ParseInt(parts[3], 10, 64)
	idb, e1 := base64.RawURLEncoding.DecodeString(parts[1])
	rawb, e2 := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || e1 != nil || e2 != nil || now.Unix() > exp {
		return "", "", false
	}
	return string(idb), string(rawb), true
}

func (m *Manager) SignMedia(id, raw string) string { return m.media.Sign(id, raw, time.Now()) }

func (m *Manager) VerifyMedia(token string) (string, string, bool) {
	return m.media.Verify(token, time.Now())
}
