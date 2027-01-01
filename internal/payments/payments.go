// Package payments is a pretend bank. No real money moves and no card details are asked for.
package payments

import (
	"math/rand/v2"
	"net/http"
	"time"

	"github.com/team-delta-golden-path/hush/internal/card"
	"github.com/team-delta-golden-path/hush/internal/service"
	"github.com/team-delta-golden-path/hush/internal/store"
)

// Request asks for one order to be paid for.
type Request struct {
	Order  string `json:"order"`
	No     int    `json:"no"`
	Pence  int    `json:"pence"`
	Method string `json:"method"`
}

// Register adds the endpoints.
func Register(s *service.Service, ledger store.Ledger) {
	s.Handle("POST /charges", func(r *http.Request) (any, error) {
		request, err := service.Decode[Request](r)
		if err != nil {
			return nil, err
		}
		if request.Order == "" || request.Pence <= 0 {
			return nil, &service.Error{Code: http.StatusBadRequest, Message: "An order and an amount are needed."}
		}
		time.Sleep(time.Duration(220+rand.IntN(200)) * time.Millisecond) // banks think about it

		// The ledger keeps one charge per order, so a repeated message never charges twice.
		charge, err := ledger.Record(r.Context(), store.Charge{
			Order: request.Order, Pence: request.Pence, Approved: request.Method == card.PayGood, Ref: "HU" + request.Order[:min(8, len(request.Order))],
		})
		if err != nil {
			return nil, err
		}
		s.Log().Info("charge", "card", request.No, "approved", charge.Approved, "pence", charge.Pence)
		return charge, nil
	})
}
