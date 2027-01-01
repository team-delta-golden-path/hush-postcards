// Package orders takes postcards in and keeps track of them. It is the only service
// that changes a card's record.
package orders

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/team-delta-golden-path/hush/internal/card"
	"github.com/team-delta-golden-path/hush/internal/queue"
	"github.com/team-delta-golden-path/hush/internal/service"
	"github.com/team-delta-golden-path/hush/internal/store"
)

// Job is what goes on the queue: one step to do for one card.
type Job struct {
	Step string `json:"step"` // pay, print or land
	Card string `json:"card"`
}

// The steps, in order.
const (
	Pay   = "pay"
	Print = "print"
	Land  = "land"
)

// Send puts a job on the queue.
func Send(ctx context.Context, q queue.Queue, job Job, delay time.Duration) error {
	body, err := json.Marshal(job)
	if err != nil {
		return err
	}
	return q.Send(ctx, string(body), delay)
}

// Move asks for a card to go from one state to the next.
type Move struct {
	From card.State `json:"from"`
	To   card.State `json:"to"`
}

// Feed is the newest cards and the running totals.
type Feed struct {
	Cards []card.Card `json:"cards"`
	store.Totals
}

const feedSize = 32

// Register adds the endpoints.
func Register(s *service.Service, cards store.Cards, jobs queue.Queue) {
	s.Handle("POST /cards", func(r *http.Request) (any, error) {
		c, err := service.Decode[card.Card](r)
		if err != nil {
			return nil, err
		}
		if err := c.Check(); err != nil {
			return nil, &service.Error{Code: http.StatusUnprocessableEntity, Message: err.Error()}
		}
		c.State, c.WaitingOn, c.Print = card.Posted, "", card.Fingerprint(c.Sealed)
		c.Times = map[card.State]int64{card.Posted: time.Now().UnixMilli()}
		saved, created, err := cards.Create(r.Context(), c)
		if err != nil {
			return nil, err
		}
		// If the app stopped between saving and queueing, asking again finishes the job.
		if saved.State == card.Posted {
			if err := Send(r.Context(), jobs, Job{Pay, saved.ID}, 0); err != nil {
				return nil, err
			}
		}
		s.Log().Info("card posted", "card", saved.No, "design", saved.Design, "new", created)
		return saved, nil
	})

	s.Handle("GET /cards/{id}", func(r *http.Request) (any, error) {
		return found(cards.Get(r.Context(), r.PathValue("id")))
	})

	s.Handle("POST /cards/{id}/advance", func(r *http.Request) (any, error) {
		move, err := service.Decode[Move](r)
		if err != nil {
			return nil, err
		}
		c, moved, err := cards.Advance(r.Context(), r.PathValue("id"), move.From, move.To, time.Now().UnixMilli())
		if moved {
			s.Log().Info("card moved", "card", c.No, "state", c.State)
		}
		return found(c, err)
	})

	s.Handle("POST /cards/{id}/hold", func(r *http.Request) (any, error) {
		hold, err := service.Decode[struct{ Service string }](r)
		if err != nil {
			return nil, err
		}
		return struct{}{}, missing(cards.Hold(r.Context(), r.PathValue("id"), hold.Service))
	})

	s.Handle("GET /feed", func(r *http.Request) (any, error) {
		recent, err := cards.Recent(r.Context(), feedSize)
		if err != nil {
			return nil, err
		}
		totals, err := cards.Totals(r.Context())
		return Feed{recent, totals}, err
	})
}

func found(c card.Card, err error) (any, error) { return c, missing(err) }

func missing(err error) error {
	if errors.Is(err, store.ErrMissing) {
		return service.NotFound()
	}
	return err
}
