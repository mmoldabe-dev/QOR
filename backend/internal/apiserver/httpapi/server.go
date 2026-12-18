// Package httpapi связывает сгенерированный по OpenAPI сервер со сценариями модулей.
package httpapi

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/gen/api"
	fundsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/app"
	fundsdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/domain"
	membershipapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/app"
	membership "github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/idempotency"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/pagination"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/wshub"
	"github.com/mmoldabe-dev/QOR/backend/internal/services"
)

const basePath = "/api/v1"

type Server struct {
	unimplemented
	svc    *services.Services
	idem   *idempotency.Store
	hub    *wshub.Hub
	rates  RateSource
	logger *slog.Logger
	origin string
	// Secure у cookie включён всегда: имя с префиксом __Host- этого требует.
}

type Options struct {
	Services *services.Services
	Hub      *wshub.Hub
	Rates    RateSource
	Logger   *slog.Logger
	Origin   string
}

func New(o Options) *Server {
	return &Server{svc: o.Services, idem: idempotency.NewStore(o.Services.DB), hub: o.Hub, rates: o.Rates, logger: o.Logger, origin: o.Origin}
}

var _ api.StrictServerInterface = (*Server)(nil)

// Mount регистрирует маршруты API в роутере. Защитные middleware стоят на уровне роутера, чтобы
// отклонять небезопасные запросы до разбора параметров.
func (s *Server) Mount(r chi.Router) {
	r.Group(func(g chi.Router) {
		g.Use(withRequestInfo, limitBody, csrf(s.origin))
		strict := api.NewStrictHandlerWithOptions(s, []api.StrictMiddlewareFunc{s.authenticate}, api.StrictHTTPServerOptions{
			RequestErrorHandlerFunc:  requestErrorHandler,
			ResponseErrorHandlerFunc: errorHandler(s.logger),
		})
		api.HandlerWithOptions(strict, api.ChiServerOptions{
			BaseURL:          basePath,
			BaseRouter:       g,
			ErrorHandlerFunc: requestErrorHandler,
		})
		// Повторная регистрация заменяет заглушку строгого интерфейса: WebSocket требует доступа к соединению.
		g.Get(basePath+"/ws", s.serveWS)
	})
}

// authenticate проверяет сессию для всех операций, кроме register, login и logout.
func (s *Server) authenticate(next api.StrictHandlerFunc, operationID string) api.StrictHandlerFunc {
	switch operationID {
	case "Register", "Login", "Logout", "GetZecKztRate":
		return next
	}
	return func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error) {
		token := sessionToken(r)
		if token == "" {
			return nil, errUnauthenticated
		}
		user, err := s.svc.Identity.Authenticate(ctx, token)
		if err != nil {
			return nil, err
		}
		w.Header().Set("Cache-Control", "no-store")
		return next(withUser(ctx, user), w, r, request)
	}
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func cookieHeader(token string, expires time.Time) *string {
	cookie := http.Cookie{
		Name: sessionCookie, Value: token, Path: "/", Expires: expires,
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
	}
	if token == "" {
		cookie.MaxAge = -1
	}
	value := cookie.String()
	return &value
}

func toUser(id uuid.UUID, email, name string) api.User {
	return api.User{Id: id, Email: api.Email(email), Name: name}
}

func (s *Server) Register(ctx context.Context, request api.RegisterRequestObject) (api.RegisterResponseObject, error) {
	if request.Body == nil || request.Body.Password == nil {
		return nil, apperr.Invalid("email, name and password are required")
	}
	user, session, err := s.svc.Identity.Register(ctx, string(request.Body.Email), request.Body.Name, *request.Body.Password, requestIP(ctx))
	if err != nil {
		return nil, err
	}
	return api.Register201JSONResponse{Body: toUser(user.ID, user.Email, user.Name), Headers: api.Register201ResponseHeaders{SetCookie: cookieHeader(session.Token, session.ExpiresAt)}}, nil
}

func (s *Server) Login(ctx context.Context, request api.LoginRequestObject) (api.LoginResponseObject, error) {
	if request.Body == nil || request.Body.Password == nil {
		return nil, apperr.Invalid("email and password are required")
	}
	user, session, err := s.svc.Identity.Login(ctx, string(request.Body.Email), *request.Body.Password, requestIP(ctx))
	if err != nil {
		return nil, err
	}
	return api.Login200JSONResponse{Body: toUser(user.ID, user.Email, user.Name), Headers: api.Login200ResponseHeaders{SetCookie: cookieHeader(session.Token, session.ExpiresAt)}}, nil
}

func (s *Server) Logout(ctx context.Context, _ api.LogoutRequestObject) (api.LogoutResponseObject, error) {
	if token := requestToken(ctx); token != "" {
		if err := s.svc.Identity.Logout(ctx, token); err != nil {
			return nil, err
		}
	}
	return api.Logout204Response{Headers: api.Logout204ResponseHeaders{SetCookie: cookieHeader("", time.Unix(0, 0))}}, nil
}

func (s *Server) GetMe(ctx context.Context, _ api.GetMeRequestObject) (api.GetMeResponseObject, error) {
	user, err := currentUser(ctx)
	if err != nil {
		return nil, err
	}
	return api.GetMe200JSONResponse(toUser(user.ID, user.Email, user.Name)), nil
}

func toFund(f fundsdomain.Fund) api.Fund {
	out := api.Fund{
		CreatedAt: f.CreatedAt, EndsAt: f.EndsAt, Id: f.ID, MyRole: api.Role(f.MyRole), Name: f.Name,
		Status: api.FundStatus(f.Status), Threshold: f.Threshold, Type: api.FundType(f.Type),
	}
	return out
}

// withKeygen добавляет в фонд в статусе keygen id церемонии, если пользователь её участник.
func (s *Server) withKeygen(ctx context.Context, userID uuid.UUID, out api.Fund) (api.Fund, error) {
	if out.Status != api.FundStatus(fundsdomain.StatusKeygen) {
		return out, nil
	}
	id, ok, err := s.svc.Keygen.LiveSessionFor(ctx, out.Id, userID)
	if err != nil {
		return out, err
	}
	if ok {
		out.KeygenSessionId = &id
	}
	return out, nil
}

func (s *Server) ListFunds(ctx context.Context, request api.ListFundsRequestObject) (api.ListFundsResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	after, err := decodeCursor(request.Params.Cursor)
	if err != nil {
		return nil, err
	}
	var cursor *fundsapp.Cursor
	if after != nil {
		cursor = &fundsapp.Cursor{At: after.At, ID: after.ID}
	}
	page, err := s.svc.Funds.List(ctx, id, cursor, pagination.Limit(request.Params.Limit))
	if err != nil {
		return nil, err
	}
	out := api.FundPage{Items: make([]api.Fund, 0, len(page.Items))}
	for _, f := range page.Items {
		item, err := s.withKeygen(ctx, id, toFund(f))
		if err != nil {
			return nil, err
		}
		out.Items = append(out.Items, item)
	}
	if page.NextCursor != nil {
		next := pagination.Cursor{At: page.NextCursor.At, ID: page.NextCursor.ID}.Encode()
		out.NextCursor = &next
	}
	return api.ListFunds200JSONResponse(out), nil
}

func decodeCursor(value *string) (*pagination.Cursor, error) {
	if value == nil || *value == "" {
		return nil, nil
	}
	return pagination.Decode(*value)
}

func (s *Server) CreateFund(ctx context.Context, request api.CreateFundRequestObject) (api.CreateFundResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	if request.Body == nil {
		return nil, apperr.Invalid("request body is required")
	}
	in := fundsapp.CreateInput{Name: request.Body.Name, Threshold: request.Body.Threshold, EndsAt: request.Body.EndsAt}
	if request.Body.Type != nil {
		in.Type = fundsdomain.Type(*request.Body.Type)
	}
	fund, err := idempotency.Do(ctx, s.idem, id, "createFund", request.Params.IdempotencyKey, request.Body, nil,
		func(ctx context.Context) (api.Fund, error) {
			created, err := s.svc.Funds.Create(ctx, id, in)
			return toFund(created), err
		})
	if err != nil {
		return nil, err
	}
	return api.CreateFund201JSONResponse(fund), nil
}

func (s *Server) GetFund(ctx context.Context, request api.GetFundRequestObject) (api.GetFundResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	fund, err := s.svc.Funds.Get(ctx, id, request.FundId)
	if err != nil {
		return nil, err
	}
	out, err := s.withKeygen(ctx, id, toFund(fund))
	if err != nil {
		return nil, err
	}
	return api.GetFund200JSONResponse(out), nil
}

func (s *Server) UpdateFund(ctx context.Context, request api.UpdateFundRequestObject) (api.UpdateFundResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	if request.Body == nil {
		return nil, apperr.Invalid("request body is required")
	}
	fund, err := s.svc.Funds.Update(ctx, id, request.FundId, fundsapp.UpdateInput{Name: request.Body.Name, EndsAt: request.Body.EndsAt})
	if err != nil {
		return nil, err
	}
	return api.UpdateFund200JSONResponse(toFund(fund)), nil
}

func (s *Server) VerifyAudit(ctx context.Context, request api.VerifyAuditRequestObject) (api.VerifyAuditResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	member, err := s.svc.Members.Require(ctx, request.FundId, id)
	if err != nil {
		return nil, err
	}
	if member.Role != membership.Owner && member.Role != membership.Admin {
		return nil, apperr.ErrForbidden
	}
	result, err := s.svc.Audit.Verify(ctx, "fund:"+request.FundId.String())
	if err != nil {
		return nil, err
	}
	out := api.AuditVerification{Valid: result.Valid, Entries: result.Entries}
	if !result.Valid {
		out.BrokenSeq = &result.BrokenSeq
	}
	return api.VerifyAudit200JSONResponse(out), nil
}

func toMember(m membership.Member) api.Member {
	return api.Member{Id: m.ID, IsSigner: m.IsSigner(), JoinedAt: m.JoinedAt, Name: m.Name, Role: api.Role(m.Role), UserId: m.UserID}
}

func (s *Server) ListMembers(ctx context.Context, request api.ListMembersRequestObject) (api.ListMembersResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	after, err := decodeCursor(request.Params.Cursor)
	if err != nil {
		return nil, err
	}
	var cursor *membershipapp.Cursor
	if after != nil {
		cursor = &membershipapp.Cursor{At: after.At, ID: after.ID}
	}
	page, err := s.svc.Members.List(ctx, id, request.FundId, cursor, pagination.Limit(request.Params.Limit))
	if err != nil {
		return nil, err
	}
	out := api.MemberPage{Items: make([]api.Member, 0, len(page.Items))}
	for _, m := range page.Items {
		out.Items = append(out.Items, toMember(m))
	}
	if page.NextCursor != nil {
		next := pagination.Cursor{At: page.NextCursor.At, ID: page.NextCursor.ID}.Encode()
		out.NextCursor = &next
	}
	return api.ListMembers200JSONResponse(out), nil
}

func (s *Server) UpdateMember(ctx context.Context, request api.UpdateMemberRequestObject) (api.UpdateMemberResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	if request.Body == nil {
		return nil, apperr.Invalid("request body is required")
	}
	member, err := s.svc.Members.UpdateRole(ctx, id, request.FundId, request.MemberId, membership.Role(request.Body.Role))
	if err != nil {
		return nil, err
	}
	return api.UpdateMember200JSONResponse(toMember(member)), nil
}

func (s *Server) CreateInvite(ctx context.Context, request api.CreateInviteRequestObject) (api.CreateInviteResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	if request.Body == nil {
		return nil, apperr.Invalid("request body is required")
	}
	if err := idempotency.ValidateKey(request.Params.IdempotencyKey); err != nil {
		return nil, err
	}
	invite, err := s.svc.Members.CreateInvite(ctx, id, request.FundId, membership.Role(request.Body.Role), request.Params.IdempotencyKey)
	if err != nil {
		return nil, err
	}
	noStore := "no-store"
	return api.CreateInvite201JSONResponse{
		Body:    api.Invite{ExpiresAt: invite.ExpiresAt, FundId: invite.FundID, Id: invite.ID, Role: api.InviteRole(invite.Role), Token: invite.Token},
		Headers: api.CreateInvite201ResponseHeaders{CacheControl: &noStore},
	}, nil
}

func (s *Server) AcceptInvite(ctx context.Context, request api.AcceptInviteRequestObject) (api.AcceptInviteResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	if request.Body == nil {
		return nil, apperr.Invalid("request body is required")
	}
	member, err := s.svc.Members.Accept(ctx, id, request.Body.Token)
	if err != nil {
		return nil, err
	}
	return api.AcceptInvite200JSONResponse{FundId: member.FundID, Member: toMember(member)}, nil
}
