// Package coingecko получает курс ZEC к тенге из публичного API CoinGecko (ключ не нужен).
package coingecko

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/rates/domain"
)

const (
	// DefaultURL это эндпоинт простого курса.
	DefaultURL = "https://api.coingecko.com/api/v3/simple/price?ids=zcash&vs_currencies=kzt"
	// Ответ около 40 байт; лимит защищает от чужого тела неограниченного размера.
	maxBodyBytes = 4 << 10
)

type Client struct {
	url  string
	http *http.Client
}

func New(url string, client *http.Client) *Client {
	return &Client{url: url, http: client}
}

// Fetch возвращает каноничную десятичную строку курса. Таймаут задаёт контекст.
func (c *Client) Fetch(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url, nil)
	if err != nil {
		return "", fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("request rate: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("rate provider status %d", res.StatusCode)
	}
	var payload map[string]map[string]json.Number
	dec := json.NewDecoder(io.LimitReader(res.Body, maxBodyBytes))
	// Число остаётся строкой до разбора big.Rat: float64 исказил бы курс.
	dec.UseNumber()
	if err := dec.Decode(&payload); err != nil {
		return "", fmt.Errorf("decode rate: %w", err)
	}
	number, ok := payload["zcash"]["kzt"]
	if !ok {
		return "", errors.New("rate provider response has no zcash.kzt")
	}
	rate, err := domain.ParseRate(number.String())
	if err != nil {
		return "", fmt.Errorf("rate provider value: %w", err)
	}
	return rate, nil
}
