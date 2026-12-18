package httpapi

import (
	"context"

	"github.com/mmoldabe-dev/QOR/backend/internal/gen/api"
	ratesdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/rates/domain"
)

// RateSource отдаёт справочный курс ZEC к тенге; сбой провайдера скрыт внутри и ошибкой не становится.
type RateSource interface {
	Get(ctx context.Context) ratesdomain.Rate
}

// Курс меняется редко, а клиентов много: короткий публичный кэш снимает лишние обращения.
var rateCacheControl = "public, max-age=60"

func (s *Server) GetZecKztRate(ctx context.Context, _ api.GetZecKztRateRequestObject) (api.GetZecKztRateResponseObject, error) {
	rate := s.rates.Get(ctx)
	return api.GetZecKztRate200JSONResponse{
		Body:    api.ZecKztRate{Rate: rate.Value, Source: api.ZecKztRateSource(rate.Source), UpdatedAt: rate.UpdatedAt},
		Headers: api.GetZecKztRate200ResponseHeaders{CacheControl: &rateCacheControl},
	}, nil
}
