package httpapi

import (
	"context"

	"github.com/mmoldabe-dev/QOR/backend/internal/gen/api"
	analyticsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/analytics/app"
)

func (s *Server) GetAnalytics(ctx context.Context, request api.GetAnalyticsRequestObject) (api.GetAnalyticsResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	var bucket analyticsapp.Bucket
	if request.Params.Bucket != nil {
		bucket = analyticsapp.Bucket(*request.Params.Bucket)
	}
	report, err := s.svc.Analytics.Get(ctx, id, request.FundId, request.Params.From, request.Params.To, bucket)
	if err != nil {
		return nil, err
	}
	out := api.Analytics{
		Bucket:        api.AnalyticsBucket(report.Bucket),
		Series:        make([]api.AnalyticsPeriod, len(report.Series)),
		ByMember:      make([]api.AnalyticsMember, len(report.ByMember)),
		TopRecipients: make([]api.AnalyticsRecipient, len(report.TopRecipients)),
	}
	for i, p := range report.Series {
		out.Series[i] = api.AnalyticsPeriod{
			PeriodStart: p.Start, InflowZat: zat(p.InflowZat), OutflowZat: zat(p.OutflowZat), FeesZat: zat(p.FeesZat), BalanceZat: zat(p.BalanceZat),
		}
	}
	for i, m := range report.ByMember {
		out.ByMember[i] = api.AnalyticsMember{MemberId: m.MemberID, DepositsZat: zat(m.DepositsZat)}
	}
	for i, r := range report.TopRecipients {
		out.TopRecipients[i] = api.AnalyticsRecipient{Recipient: r.Address, TotalZat: zat(r.TotalZat), Count: int32(r.Count)}
	}
	return api.GetAnalytics200JSONResponse(out), nil
}
