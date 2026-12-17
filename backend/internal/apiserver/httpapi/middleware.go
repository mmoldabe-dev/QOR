package httpapi

import (
	"context"
	"net/http"
	"strings"

	"github.com/google/uuid"

	identity "github.com/mmoldabe-dev/QOR/backend/internal/modules/identity/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
)

const (
	sessionCookie = "__Host-qor_session"
	csrfHeader    = "X-CSRF-Protection"
	maxBodyBytes  = 64 << 10
	// maxCryptoBodyBytes для маршрутов с пакетами DKG, commitments и долями подписи: по контракту
	// одно поле OpaqueBytes до 1 MiB, а во втором раунде DKG пакетов по числу участников.
	maxCryptoBodyBytes = 8 << 20
)

type ctxKey int

const (
	userKey ctxKey = iota + 1
	requestKey
)

type requestInfo struct{ ip, token string }

func withUser(ctx context.Context, user identity.User) context.Context {
	return context.WithValue(ctx, userKey, user)
}

// currentUser возвращает пользователя, прошедшего проверку сессии.
func currentUser(ctx context.Context) (identity.User, error) {
	user, ok := ctx.Value(userKey).(identity.User)
	if !ok {
		return identity.User{}, errUnauthenticated
	}
	return user, nil
}

func userID(ctx context.Context) (uuid.UUID, error) {
	user, err := currentUser(ctx)
	return user.ID, err
}

// withRequestInfo кладёт IP и токен сессии в контекст: строгие обработчики видят только контекст.
func withRequestInfo(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		info := requestInfo{ip: clientIP(r), token: sessionToken(r)}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestKey, info)))
	})
}

func requestIP(ctx context.Context) string {
	info, _ := ctx.Value(requestKey).(requestInfo)
	return info.ip
}

func requestToken(ctx context.Context) string {
	info, _ := ctx.Value(requestKey).(requestInfo)
	return info.token
}

var errUnauthenticated = apperr.New(apperr.Unauthenticated, "unauthenticated", "authentication is required")

// csrf защищает небезопасные методы: нужен заголовок X-CSRF-Protection: 1 и точный Origin.
// Cookie с SameSite=Lax и пользовательский заголовок вместе закрывают CSRF-запросы с чужих сайтов.
func csrf(origin string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.Method {
			case http.MethodGet, http.MethodHead, http.MethodOptions:
				next.ServeHTTP(w, r)
				return
			}
			if r.Header.Get(csrfHeader) != "1" || r.Header.Get("Origin") != origin {
				writeProblem(w, http.StatusForbidden, "csrf_rejected", "request origin is not trusted")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// limitBody ограничивает размер тела, чтобы запрос не занимал память сервера.
func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		limit := int64(maxBodyBytes)
		if carriesCryptoPayload(r.URL.Path) {
			limit = maxCryptoBodyBytes
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		next.ServeHTTP(w, r)
	})
}

func carriesCryptoPayload(path string) bool {
	return strings.HasPrefix(path, basePath+"/keygen/") || strings.HasPrefix(path, basePath+"/signing/") || strings.HasSuffix(path, "/votes")
}

func sessionToken(r *http.Request) string {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return ""
	}
	return cookie.Value
}
