package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"torotoro/internal/adminauth"

	"github.com/jackc/pgx/v5"
)

const (
	sessionCookieName = "__Host-torotoro-admin"
	sessionDuration   = 12 * time.Hour
)

type adminSession struct {
	adminID string
	csrf    string
	key     []byte
}

type sessionResponse struct {
	CSRFToken string `json:"csrfToken"`
}

func (api catalogAPI) login(w http.ResponseWriter, r *http.Request) {
	var credentials struct {
		Login    string `json:"login"`
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &credentials) {
		return
	}
	login, valid := adminauth.NormalizeLogin(credentials.Login)
	if !valid || credentials.Password == "" || len(credentials.Password) > adminauth.MaxPasswordLength {
		apiError(w, http.StatusUnauthorized, "Неверный логин или пароль.", "")
		return
	}
	ctx := r.Context()
	allowed, err := api.allowLogin(ctx, loginPeer(r, api.trustCaddyProxy), login)
	if err != nil {
		handleCatalogError(w, err)
		return
	}
	if !allowed {
		w.Header().Set("Retry-After", "900")
		apiError(w, http.StatusTooManyRequests, "Слишком много попыток. Повторите вход позже.", "")
		return
	}

	var adminID, hash string
	err = api.db.QueryRow(ctx, "SELECT id::text, password_hash FROM admin_accounts WHERE lower(username) = $1", login).Scan(&adminID, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		hash = adminauth.UnknownPasswordHash
	} else if err != nil {
		handleCatalogError(w, err)
		return
	}
	if !adminauth.CheckPassword(credentials.Password, hash) || adminID == "" {
		apiError(w, http.StatusUnauthorized, "Неверный логин или пароль.", "")
		return
	}

	token, csrf := randomToken(), randomToken()
	key := sha256.Sum256([]byte(token))
	expires := time.Now().Add(sessionDuration)
	_, err = api.db.Exec(ctx, `
		INSERT INTO admin_sessions (token_hash, admin_id, csrf_token, expires_at)
		VALUES ($1, $2, $3, $4)`, key[:], adminID, csrf, expires)
	if err != nil {
		handleCatalogError(w, err)
		return
	}
	http.SetCookie(w, sessionCookie(token, expires, int(sessionDuration.Seconds())))
	writeJSON(w, http.StatusOK, sessionResponse{CSRFToken: csrf})
}

func loginPeer(r *http.Request, trustCaddyProxy bool) string {
	if trustCaddyProxy {
		// In the deployment Compose profile the upstream port is bound to the
		// host loopback and Caddy replaces an untrusted forwarded IP.
		forwarded := r.Header.Values("X-Forwarded-For")
		if len(forwarded) == 1 {
			if address, err := netip.ParseAddr(strings.TrimSpace(forwarded[0])); err == nil && address.Zone() == "" {
				return address.Unmap().String()
			}
		}
	}
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return peer
}

func (api catalogAPI) allowLogin(ctx context.Context, peer, login string) (bool, error) {
	allowed, err := api.countLogin(ctx, "peer:", peer, 120)
	if err != nil || !allowed {
		return allowed, err
	}
	if _, err := api.db.Exec(ctx, "DELETE FROM admin_login_attempts WHERE window_started_at < now() - interval '1 day'"); err != nil {
		return false, err
	}
	return api.countLogin(ctx, "login:", login, 8)
}

func (api catalogAPI) countLogin(ctx context.Context, prefix, value string, limit int) (bool, error) {
	hash := sha256.Sum256([]byte(value))
	var count int
	err := api.db.QueryRow(ctx, `
		INSERT INTO admin_login_attempts (key, attempts, window_started_at)
		VALUES ($1, 1, now())
		ON CONFLICT (key) DO UPDATE SET
			attempts = CASE WHEN admin_login_attempts.window_started_at <= now() - interval '15 minutes'
				THEN 1 ELSE least(admin_login_attempts.attempts + 1, $2::integer + 1) END,
			window_started_at = CASE WHEN admin_login_attempts.window_started_at <= now() - interval '15 minutes'
				THEN now() ELSE admin_login_attempts.window_started_at END
		RETURNING attempts`, prefix+hex.EncodeToString(hash[:]), limit).Scan(&count)
	return count <= limit, err
}

func (api catalogAPI) currentSession(w http.ResponseWriter, _ *http.Request, session adminSession) {
	writeJSON(w, http.StatusOK, sessionResponse{CSRFToken: session.csrf})
}

func (api catalogAPI) logout(w http.ResponseWriter, r *http.Request, session adminSession) {
	if _, err := api.db.Exec(r.Context(), "UPDATE admin_sessions SET revoked_at = now() WHERE token_hash = $1", session.key); err != nil {
		handleCatalogError(w, err)
		return
	}
	http.SetCookie(w, sessionCookie("", time.Unix(1, 0), -1))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func (api catalogAPI) protected(mutation bool, next func(http.ResponseWriter, *http.Request, adminSession)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookieName)
		if err != nil || len(cookie.Value) != base64.RawURLEncoding.EncodedLen(32) {
			apiError(w, http.StatusUnauthorized, "Войдите в панель администратора.", "")
			return
		}
		key := sha256.Sum256([]byte(cookie.Value))
		session := adminSession{key: key[:]}
		err = api.db.QueryRow(r.Context(), `
			SELECT admin_id::text, csrf_token FROM admin_sessions
			WHERE token_hash = $1 AND revoked_at IS NULL AND expires_at > now()`, session.key).Scan(&session.adminID, &session.csrf)
		if errors.Is(err, pgx.ErrNoRows) {
			apiError(w, http.StatusUnauthorized, "Войдите в панель администратора.", "")
			return
		}
		if err != nil {
			handleCatalogError(w, err)
			return
		}
		if mutation && subtle.ConstantTimeCompare([]byte(r.Header.Get("X-CSRF-Token")), []byte(session.csrf)) != 1 {
			apiError(w, http.StatusForbidden, "Срок действия запроса истёк. Обновите страницу.", "")
			return
		}
		next(w, r, session)
	}
}

func randomToken() string {
	var entropy [32]byte
	rand.Read(entropy[:])
	return base64.RawURLEncoding.EncodeToString(entropy[:])
}

func sessionCookie(token string, expires time.Time, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name: sessionCookieName, Value: token, Path: "/", Expires: expires, MaxAge: maxAge,
		HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode,
	}
}
