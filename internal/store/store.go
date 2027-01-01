// Package store keeps the records of two services in the one table the platform gives
// this app. Orders owns the cards and Payments owns the charges. Neither reads the other's.
package store

import (
	"context"
	"errors"

	"github.com/team-delta-golden-path/hush/internal/card"
)

// ErrMissing means there is no such record.
var ErrMissing = errors.New("record does not exist")

// Cards is what the Orders service needs.
type Cards interface {
	// Create saves a new card and gives it the next number. If the ID is taken it
	// returns the card that is already there, so asking twice is safe.
	Create(ctx context.Context, c card.Card) (saved card.Card, created bool, err error)
	Get(ctx context.Context, id string) (card.Card, error)
	// Advance moves a card on, but only if it is still in the state from. If it is not,
	// it returns the card unchanged.
	Advance(ctx context.Context, id string, from, to card.State, at int64) (now card.Card, moved bool, err error)
	// Hold notes which closed service a card is waiting for.
	Hold(ctx context.Context, id, service string) error
	Recent(ctx context.Context, limit int) ([]card.Card, error)
	Totals(ctx context.Context) (Totals, error)
}

// Totals counts every card there has ever been.
type Totals struct {
	Posted    int `json:"posted"`
	Delivered int `json:"delivered"`
}

// Charge is one pretend payment.
type Charge struct {
	Order    string `json:"order"`
	Pence    int    `json:"pence"`
	Approved bool   `json:"approved"`
	Ref      string `json:"ref"`
}

// Ledger is what the Payments service needs.
type Ledger interface {
	// Record saves a charge once per order. If there is one already, it returns that.
	Record(ctx context.Context, c Charge) (Charge, error)
}
