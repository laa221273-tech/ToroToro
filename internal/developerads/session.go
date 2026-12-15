package developerads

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
	"time"

	"github.com/jackc/pgx/v5"

	"torotoro/internal/adminauth"
)

const sessionCookieName = "__Host-torotoro-ts-ad"
const sessionDuration = 12 * time.Hour

type session struct {
	accountID int64
	csrfToken string
	tokenHash [sha256.Size]byte
}

func (s service) login(w http.ResponseWriter, r *http.Request) {
	var credentials struct {
		Login    string `json:"login"`
		Password string `json:"password"`
	}
	if !readJSON(w, r, &credentials) {
		return
	}
	login, valid := adminauth.NormalizeLogin(credentials.Login)
	if !valid || credentials.Password == "" || len(credentials.Password) > adminauth.MaxPasswordLength {
		apiError(w, http.StatusUnauthorized, "Неверный логин или пароль.")
		return
	}
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		peer = r.RemoteAddr
	}
	allowed, err := s.allowLogin(r.Context(), peer, login)
	if err != nil {
		internalError(w, err)
		return
	}
	if !allowed {
		w.Header().Set("Retry-After", "900")
		apiError(w, http.StatusTooManyRequests, "Слишком много попыток. Повторите вход позже.")
		return
	}

	var account int64
	var hash string
	err = s.db.QueryRow(r.Context(), "SELECT id, password_hash FROM ts_ad_accounts WHERE username = $1", login).Scan(&account, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		hash = adminauth.UnknownPasswordHash
	} else if err != nil {
		internalError(w, err)
		return
	}
	if !adminauth.CheckPassword(credentials.Password, hash) || account == 0 {
		apiError(w, http.StatusUnauthorized, "Неверный логин или пароль.")
		return
	}

	token, csrf := randomToken(), randomToken()
	key := sha256.Sum256([]byte(token))
	expires := time.Now().Add(sessionDuration)
	if _, err := s.db.Exec(r.Context(), "DELETE FROM ts_ad_sessions WHERE expires_at <= now()"); err != nil {
		internalError(w, err)
		return
	}
	_, err = s.db.Exec(r.Context(), `
		INSERT INTO ts_ad_sessions (token_hash, account_id, csrf_token, expires_at)
		VALUES ($1, $2, $3, $4) `, key[:], account, csrf, expires)
	if err != nil {
		internalError(w, err)
		return
	}
	http.SetCookie(w, sessionCookie(token, expires, int(sessionDuration.Seconds())))
	writeJSON(w, http.StatusOK, map[string]string{"csrfToken": csrf})
}

func (s service) allowLogin(ctx context.Context, address, login string) (bool, error) {
	if _, err := s.db.Exec(ctx, "DELETE FROM ts_ad_login_attempts WHERE window_started_at < now() - interval '1 day'"); err != nil {
		return false, err
	}
	allowed, err := s.countLogin(ctx, "peer:", address, 60)
	if err != nil || !allowed {
		return allowed, err
	}
	return s.countLogin(ctx, "login:", login, 8)
}

func (s service) countLogin(ctx context.Context, prefix, value string, limit int) (bool, error) {
	hash := sha256.Sum256([]byte(value))
	var count int
	err := s.db.QueryRow(ctx, `
		INSERT INTO ts_ad_login_attempts (key, attempts, window_started_at)
		VALUES ($1, 1, now())
		ON CONFLICT (key) DO UPDATE SET
			attempts = CASE WHEN ts_ad_login_attempts.window_started_at <= now() - interval '15 minutes'
				THEN 1 ELSE least(ts_ad_login_attempts.attempts + 1, $2::integer + 1) END,
			window_started_at = CASE WHEN ts_ad_login_attempts.window_started_at <= now() - interval '15 minutes'
				THEN now() ELSE ts_ad_login_attempts.window_started_at END
		RETURNING attempts `, prefix+hex.EncodeToString(hash[:]), limit).Scan(&count)
	return count <= limit, err
}

func (s service) protected(mutation bool, next func(http.ResponseWriter, *http.Request, session)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookieName)
		if err != nil || len(cookie.Value) != base64.RawURLEncoding.EncodedLen(32) {
			apiError(w, http.StatusUnauthorized, "Войдите в панель T&S.")
			return
		}
		current := session{tokenHash: sha256.Sum256([]byte(cookie.Value))}
		err = s.db.QueryRow(r.Context(), `
			SELECT account_id, csrf_token FROM ts_ad_sessions
			WHERE token_hash = $1 AND expires_at > now() `, current.tokenHash[:]).Scan(&current.accountID, &current.csrfToken)
		if errors.Is(err, pgx.ErrNoRows) {
			apiError(w, http.StatusUnauthorized, "Войдите в панель T&S.")
			return
		}
		if err != nil {
			internalError(w, err)
			return
		}
		if mutation && subtle.ConstantTimeCompare([]byte(r.Header.Get("X-CSRF-Token")), []byte(current.csrfToken)) != 1 {
			apiError(w, http.StatusForbidden, "Срок действия запроса истёк. Обновите страницу.")
			return
		}
		next(w, r, current)
	}
}

func (s service) currentSession(w http.ResponseWriter, _ *http.Request, current session) {
	writeJSON(w, http.StatusOK, map[string]string{"csrfToken": current.csrfToken})
}

func (s service) logout(w http.ResponseWriter, r *http.Request, current session) {
	if _, err := s.db.Exec(r.Context(), "DELETE FROM ts_ad_sessions WHERE token_hash = $1", current.tokenHash[:]); err != nil {
		internalError(w, err)
		return
	}
	http.SetCookie(w, sessionCookie("", time.Unix(1, 0), -1))
	w.WriteHeader(http.StatusNoContent)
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
