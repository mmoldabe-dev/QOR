package httpapi

import (
	"net/http"
	"net/url"

	"github.com/coder/websocket"

	"github.com/mmoldabe-dev/QOR/backend/internal/platform/wshub"
)

// serveWS открывает WebSocket для события фондов пользователя. Cookie отправляет браузер,
// поэтому origin проверяется строго: иначе чужая страница могла бы слушать события от имени пользователя.
func (s *Server) serveWS(w http.ResponseWriter, r *http.Request) {
	token := sessionToken(r)
	if token == "" {
		writeProblem(w, http.StatusUnauthorized, errUnauthenticated.Code, errUnauthenticated.Message)
		return
	}
	user, err := s.svc.Identity.Authenticate(r.Context(), token)
	if err != nil {
		errorHandler(s.logger)(w, r, err)
		return
	}
	if r.Header.Get("Origin") != s.origin {
		writeProblem(w, http.StatusForbidden, "origin_rejected", "request origin is not trusted")
		return
	}
	memberships, err := s.svc.Members.Memberships(r.Context(), user.ID)
	if err != nil {
		errorHandler(s.logger)(w, r, err)
		return
	}
	hubMemberships := make([]wshub.Membership, 0, len(memberships))
	for _, m := range memberships {
		hubMemberships = append(hubMemberships, wshub.Membership{FundID: m.FundID, MemberID: m.MemberID})
	}

	parsed, err := url.Parse(s.origin)
	if err != nil {
		errorHandler(s.logger)(w, r, err)
		return
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: []string{parsed.Host}})
	if err != nil {
		return // Accept уже ответил клиенту
	}
	s.hub.Serve(r.Context(), conn, user.ID, hubMemberships)
}
