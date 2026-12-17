package httpapi

import (
	"context"

	"github.com/mmoldabe-dev/QOR/backend/internal/gen/api"
	calendarapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/calendar/app"
	calendar "github.com/mmoldabe-dev/QOR/backend/internal/modules/calendar/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/idempotency"
)

func toCalendarEvent(e calendar.Event) api.CalendarEvent {
	return api.CalendarEvent{
		Id: e.ID, FundId: e.FundID, Title: e.Title, StartsAt: e.StartsAt, RemindAt: e.RemindAt,
		Visibility: api.CalendarEventVisibility(e.Visibility), CreatedByMemberId: e.CreatedByMemberID, CreatedAt: e.CreatedAt,
	}
}

func toCalendarEntry(e calendar.Entry) api.CalendarEntry {
	return api.CalendarEntry{
		Id: e.ID, Source: api.CalendarEntrySource(e.Source), RefId: e.RefID, Title: e.Title, StartsAt: e.StartsAt,
		RemindAt: e.RemindAt, Visibility: api.CalendarEntryVisibility(e.Visibility),
	}
}

func (s *Server) GetCalendar(ctx context.Context, request api.GetCalendarRequestObject) (api.GetCalendarResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	entries, err := s.svc.Calendar.Entries(ctx, id, request.FundId, request.Params.From, request.Params.To)
	if err != nil {
		return nil, err
	}
	out := api.CalendarPage{Items: make([]api.CalendarEntry, 0, len(entries))}
	for _, e := range entries {
		out.Items = append(out.Items, toCalendarEntry(e))
	}
	return api.GetCalendar200JSONResponse(out), nil
}

func (s *Server) CreateCalendarEvent(ctx context.Context, request api.CreateCalendarEventRequestObject) (api.CreateCalendarEventResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	body := request.Body
	if body == nil {
		return nil, apperr.Invalid("request body is required")
	}
	visibility := calendar.Personal
	if body.Visibility != nil {
		visibility = calendar.Visibility(*body.Visibility)
	}
	authorize := func(ctx context.Context) error {
		_, err := s.svc.Members.Require(ctx, request.FundId, id)
		return err
	}
	created, err := idempotency.Do(ctx, s.idem, id, "createCalendarEvent:"+request.FundId.String(), request.Params.IdempotencyKey, body, authorize,
		func(ctx context.Context) (api.CalendarEvent, error) {
			e, err := s.svc.Calendar.Create(ctx, id, request.FundId, calendarapp.CreateInput{
				Title: body.Title, StartsAt: body.StartsAt, RemindAt: body.RemindAt, Visibility: visibility,
			})
			return toCalendarEvent(e), err
		})
	if err != nil {
		return nil, err
	}
	return api.CreateCalendarEvent201JSONResponse(created), nil
}

func (s *Server) DeleteCalendarEvent(ctx context.Context, request api.DeleteCalendarEventRequestObject) (api.DeleteCalendarEventResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.svc.Calendar.Delete(ctx, id, request.EventId); err != nil {
		return nil, err
	}
	return api.DeleteCalendarEvent204Response{}, nil
}
