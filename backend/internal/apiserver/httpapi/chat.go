package httpapi

import (
	"context"

	"github.com/mmoldabe-dev/QOR/backend/internal/gen/api"
	chatapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/chat/app"
	chat "github.com/mmoldabe-dev/QOR/backend/internal/modules/chat/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/idempotency"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/pagination"
)

func toChatMessage(m chat.Message) api.ChatMessage {
	return api.ChatMessage{Id: m.ID, FundId: m.FundID, AuthorMemberId: m.AuthorMemberID, Body: m.Body, CreatedAt: m.CreatedAt}
}

func (s *Server) ListChatMessages(ctx context.Context, request api.ListChatMessagesRequestObject) (api.ListChatMessagesResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	after, err := decodeCursor(request.Params.Cursor)
	if err != nil {
		return nil, err
	}
	var cursor *chatapp.Cursor
	if after != nil {
		cursor = &chatapp.Cursor{At: after.At, ID: after.ID}
	}
	page, err := s.svc.Chat.List(ctx, id, request.FundId, cursor, pagination.Limit(request.Params.Limit))
	if err != nil {
		return nil, err
	}
	out := api.ChatMessagePage{Items: make([]api.ChatMessage, 0, len(page.Items))}
	for _, m := range page.Items {
		out.Items = append(out.Items, toChatMessage(m))
	}
	if page.NextCursor != nil {
		next := pagination.Cursor{At: page.NextCursor.At, ID: page.NextCursor.ID}.Encode()
		out.NextCursor = &next
	}
	return api.ListChatMessages200JSONResponse(out), nil
}

func (s *Server) PostChatMessage(ctx context.Context, request api.PostChatMessageRequestObject) (api.PostChatMessageResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	body := request.Body
	if body == nil {
		return nil, apperr.Invalid("request body is required")
	}
	authorize := func(ctx context.Context) error {
		_, err := s.svc.Members.Require(ctx, request.FundId, id)
		return err
	}
	posted, err := idempotency.Do(ctx, s.idem, id, "postChatMessage:"+request.FundId.String(), request.Params.IdempotencyKey, body, authorize,
		func(ctx context.Context) (api.ChatMessage, error) {
			m, err := s.svc.Chat.Post(ctx, id, request.FundId, body.Body)
			return toChatMessage(m), err
		})
	if err != nil {
		return nil, err
	}
	return api.PostChatMessage201JSONResponse(posted), nil
}
