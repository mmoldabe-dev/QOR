package grpc

import (
	"context"
	"errors"
	"io"

	zcashv1 "github.com/mmoldabe-dev/QOR/backend/internal/gen/zcash/v1"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/domain"
)

// WatchTransactions открывает поток событий после afterCursor. Канал закрывается при
// отмене ctx, обрыве, конце потока или нарушении контракта; вызывающий переподключается
// с последним сохранённым курсором. Поток долгоживущий, поэтому таймаута на него нет;
// повторов тоже нет: переподключение и курсор принадлежат наблюдателю.
func (p *Provider) WatchTransactions(ctx context.Context, afterCursor string) (<-chan domain.TransactionEvent, error) {
	const method = "WatchTransactions"
	streamCtx, cancel := context.WithCancel(ctx)
	stream, err := p.client.WatchTransactions(streamCtx, &zcashv1.WatchTransactionsRequest{AfterCursor: afterCursor})
	if err != nil {
		cancel()
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		return nil, newError(method, err)
	}

	out := make(chan domain.TransactionEvent)
	go func() {
		defer close(out)
		// Отмена контекста потока освобождает ресурсы gRPC-стрима при любом выходе.
		defer cancel()
		for {
			msg, err := stream.Recv()
			if err != nil {
				if ctx.Err() == nil && !errors.Is(err, io.EOF) {
					p.opts.Logger.Warn("zcash-svc event stream broken", "error", newError(method, err))
				}
				return
			}
			event, err := eventFromProto(method, msg.GetEvent())
			if err != nil {
				p.opts.Logger.Warn("zcash-svc event stream closed", "error", err)
				return
			}
			select {
			case out <- event:
			case <-streamCtx.Done():
				return
			}
		}
	}()
	return out, nil
}
