package app_test

import (
	"context"
	"errors"
	"sync"

	walletdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/domain"
)

var errUnavailable = errors.New("provider unavailable")

// call это один вызов провайдера: по ним проверяем, что повторы идут с тем же RequestID.
type call struct {
	op        string
	requestID string // RequestID сборки и отправки, PackageID отмены, txid запроса статуса
}

// flakyProvider оборачивает настоящий FakePaymentProvider и по команде теста ломает вызовы.
type flakyProvider struct {
	walletdomain.PaymentProvider

	mu            sync.Mutex
	buildFailures int   // сколько ближайших сборок упадут временной ошибкой
	buildErr      error // если задана, сборка возвращает её, не дойдя до провайдера
	buildFailIDs  map[string]bool
	// buildFee подменяет комиссию в ответе сборки, buildEmpty обнуляет данные пакета.
	buildFee   *walletdomain.Zatoshi
	buildEmpty bool
	// cancelErr возвращается из отмены, не дойдя до провайдера; onCancel вызывается перед отменой.
	cancelErr      error
	onCancel       func()
	cancelFailures int
	aggregateErr   error // если задана, отправка возвращает её, не дойдя до провайдера
	// aggregateLost: сколько ближайших отправок дойдут до провайдера, но ответ потеряется.
	aggregateLost int
	calls         []call
}

func (p *flakyProvider) record(op, id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, call{op: op, requestID: id})
}

func (p *flakyProvider) callsOf(op string) []call {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []call
	for _, c := range p.calls {
		if c.op == op {
			out = append(out, c)
		}
	}
	return out
}

func (p *flakyProvider) BuildSigningPackage(ctx context.Context, req walletdomain.BuildSigningPackageRequest) (walletdomain.SigningPackage, error) {
	p.record("build", req.RequestID)
	p.mu.Lock()
	if p.buildFailures > 0 {
		p.buildFailures--
		p.mu.Unlock()
		return walletdomain.SigningPackage{}, errUnavailable
	}
	buildErr, sick := p.buildErr, p.buildFailIDs[req.RequestID]
	fee, empty := p.buildFee, p.buildEmpty
	p.mu.Unlock()
	if sick {
		return walletdomain.SigningPackage{}, errUnavailable
	}
	if buildErr != nil {
		return walletdomain.SigningPackage{}, buildErr
	}
	pkg, err := p.PaymentProvider.BuildSigningPackage(ctx, req)
	if err != nil {
		return pkg, err
	}
	if fee != nil {
		pkg.Fee = *fee
	}
	if empty {
		pkg.Data, pkg.VerificationPayload = nil, nil
	}
	return pkg, nil
}

func (p *flakyProvider) CancelSigningPackage(ctx context.Context, fundID, packageID string) error {
	p.record("cancel", packageID)
	p.mu.Lock()
	hook, cancelErr := p.onCancel, p.cancelErr
	if p.cancelFailures > 0 {
		p.cancelFailures--
		p.mu.Unlock()
		return errUnavailable
	}
	p.mu.Unlock()
	if hook != nil {
		hook()
	}
	if cancelErr != nil {
		return cancelErr
	}
	return p.PaymentProvider.CancelSigningPackage(ctx, fundID, packageID)
}

func (p *flakyProvider) AggregateAndBroadcast(ctx context.Context, req walletdomain.AggregateRequest) (walletdomain.AggregateResult, error) {
	p.record("aggregate", req.RequestID)
	p.mu.Lock()
	aggregateErr := p.aggregateErr
	lost := p.aggregateLost > 0
	if lost {
		p.aggregateLost--
	}
	p.mu.Unlock()
	if aggregateErr != nil {
		return walletdomain.AggregateResult{}, aggregateErr
	}
	result, err := p.PaymentProvider.AggregateAndBroadcast(ctx, req)
	if err == nil && lost {
		return walletdomain.AggregateResult{}, errUnavailable
	}
	return result, err
}

func (p *flakyProvider) TransactionStatus(ctx context.Context, txid string) (walletdomain.TransactionStatus, error) {
	p.record("status", txid)
	return p.PaymentProvider.TransactionStatus(ctx, txid)
}

func (p *flakyProvider) set(fn func(*flakyProvider)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	fn(p)
}
