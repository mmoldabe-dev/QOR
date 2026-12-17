package apiserver

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	walletfake "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/adapters/fake"
	wallet "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/domain"
)

// devMount добавляет ручки имитации сети для локального стенда: пополнение фонда и исход
// отправленной транзакции. Без zcash-svc это единственный способ получить деньги и подтверждения.
// Монтируется только при APP_ENV=local и FakePaymentProvider.
func devMount(provider *walletfake.Provider) func(chi.Router) {
	return func(r chi.Router) {
		r.Post("/dev/funds/{fund_id}/deposit", func(w http.ResponseWriter, req *http.Request) {
			fundID, err := uuid.Parse(chi.URLParam(req, "fund_id"))
			var body struct {
				AmountZat int64  `json:"amount_zat"`
				MemberID  string `json:"member_id"`
			}
			if err != nil || json.NewDecoder(http.MaxBytesReader(w, req.Body, 1<<10)).Decode(&body) != nil || body.AmountZat <= 0 {
				http.Error(w, "fund_id and positive amount_zat are required", http.StatusBadRequest)
				return
			}
			sum := sha256.Sum256([]byte(uuid.NewString()))
			txid := hex.EncodeToString(sum[:])
			holder := "stand"
			if body.MemberID != "" {
				holder = body.MemberID // адрес участника: так имитируется его собственный перевод (например, возврат займа)
			}
			address, err := provider.MemberAddress(req.Context(), fundID.String(), holder)
			if err == nil {
				err = provider.SimulateDeposit(req.Context(), fundID.String(), address, txid, wallet.Zatoshi(body.AmountZat))
			}
			if err == nil {
				err = provider.SimulateDepositConfirmed(req.Context(), fundID.String(), address, txid, wallet.Zatoshi(body.AmountZat), 3)
			}
			devReply(w, map[string]string{"txid": txid}, err)
		})
		r.Post("/dev/tx/{txid}/{outcome}", func(w http.ResponseWriter, req *http.Request) {
			txid := chi.URLParam(req, "txid")
			var err error
			switch chi.URLParam(req, "outcome") {
			case "confirm":
				err = provider.SimulateTxConfirmed(req.Context(), txid, 3)
			case "fail":
				err = provider.SimulateTxFailed(req.Context(), txid)
			default:
				http.NotFound(w, req)
				return
			}
			devReply(w, map[string]string{"txid": txid}, err)
		})
	}
}

func devReply(w http.ResponseWriter, body any, err error) {
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, wallet.ErrNotFound) {
			status = http.StatusNotFound
		}
		http.Error(w, err.Error(), status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(body)
}
