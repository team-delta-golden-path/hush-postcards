// Package courier takes jobs off the queue and gets the other services to do them. It is
// the only thing that reads the queue.
//
// SQS can deliver a message twice, and the app can stop at any point, so every step is
// safe to repeat: a card only moves on from the state it should be in, and an order is
// only ever charged once.
package courier

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/team-delta-golden-path/hush/internal/card"
	"github.com/team-delta-golden-path/hush/internal/orders"
	"github.com/team-delta-golden-path/hush/internal/payments"
	"github.com/team-delta-golden-path/hush/internal/queue"
	"github.com/team-delta-golden-path/hush/internal/service"
	"github.com/team-delta-golden-path/hush/internal/store"
)

const (
	workers = 3
	recheck = 2 * time.Second // how often to try a closed service again
	giveUp  = 5               // tries before SQS moves a message to the dead letter queue
)

// Courier works through the queue.
type Courier struct {
	Service                 *service.Service
	Jobs                    queue.Queue
	Orders, Payments, Press string // addresses
}

// Run works until ctx is cancelled, then finishes what it is holding.
func (c *Courier) Run(ctx context.Context) {
	for ctx.Err() == nil {
		if !c.Service.Open() {
			pause(ctx, 200*time.Millisecond)
			continue
		}
		messages, err := c.Jobs.Receive(ctx)
		if err != nil {
			if ctx.Err() == nil {
				c.Service.Done(0, err)
				c.Service.Log().Error("cannot read the queue", "error", err)
				pause(ctx, 3*time.Second)
			}
			continue
		}
		var group sync.WaitGroup
		slots := make(chan struct{}, workers)
		for _, m := range messages {
			slots <- struct{}{}
			group.Go(func() {
				defer func() { <-slots }()
				c.handle(context.WithoutCancel(ctx), m)
			})
		}
		group.Wait()
	}
}

func pause(ctx context.Context, length time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(length):
	}
}

// closed says which service could not be reached.
type closed string

func (c closed) Error() string { return string(c) + " is closed" }

func (c *Courier) handle(ctx context.Context, m queue.Message) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	start := time.Now()

	var job orders.Job
	err := json.Unmarshal([]byte(m.Body), &job)
	if err == nil {
		err = c.do(ctx, job)
	}

	var shut closed
	if errors.As(err, &shut) {
		// Nothing is wrong with the message, so it must not use up its tries. Put a fresh
		// copy at the back of the queue before letting go of this one.
		if shut != "orders" {
			service.Call[any](ctx, http.MethodPost, c.Orders+"/cards/"+job.Card+"/hold", map[string]string{"service": string(shut)})
		}
		if err = orders.Send(ctx, c.Jobs, job, recheck); err == nil {
			err = c.Jobs.Delete(ctx, m)
		}
		if err != nil {
			c.Service.Log().Error("could not put a job back", "error", err)
		}
		return
	}
	if err != nil {
		c.Service.Log().Error("job failed", "step", job.Step, "try", m.Tries, "error", err)
		c.Service.Done(0, err)
		if m.Tries >= giveUp {
			c.lose(ctx, job)
		}
		c.Jobs.Retry(ctx, m, time.Duration(m.Tries)*2*time.Second)
		return
	}
	if err := c.Jobs.Delete(ctx, m); err != nil { // it will come back, which is safe
		c.Service.Log().Warn("could not delete a finished job", "error", err)
	}
	c.Service.Done(time.Since(start), nil)
}

func (c *Courier) do(ctx context.Context, job orders.Job) error {
	postcard, err := call[card.Card](ctx, "orders", http.MethodGet, c.Orders+"/cards/"+job.Card, nil)
	if err != nil {
		return err
	}
	if postcard.State.Final() {
		return nil
	}

	switch job.Step {
	case orders.Pay:
		if postcard.State.Reached(card.Printed) {
			return nil
		}
		design, _ := card.FindDesign(postcard.Design)
		charge, err := call[store.Charge](ctx, "payments", http.MethodPost, c.Payments+"/charges",
			payments.Request{Order: postcard.ID, No: postcard.No, Pence: design.Pence, Method: postcard.Method})
		if err != nil {
			return err
		}
		if !charge.Approved {
			return c.move(ctx, job.Card, card.Posted, card.Declined)
		}
		if err := c.move(ctx, job.Card, card.Posted, card.Paid); err != nil {
			return err
		}
		return orders.Send(ctx, c.Jobs, orders.Job{Step: orders.Print, Card: job.Card}, 0)

	case orders.Print:
		if _, err := call[any](ctx, "press", http.MethodPost, c.Press+"/prints", postcard); err != nil {
			return err
		}
		if err := c.move(ctx, job.Card, card.Paid, card.Printed); err != nil {
			return err
		}
		// The journey is a delayed message: SQS holds on to it until the card should arrive.
		design, _ := card.FindDesign(postcard.Design)
		return orders.Send(ctx, c.Jobs, orders.Job{Step: orders.Land, Card: job.Card}, time.Duration(design.Seconds)*time.Second)

	case orders.Land:
		return c.move(ctx, job.Card, card.Printed, card.Delivered)
	}
	return errors.New("unknown step " + job.Step)
}

func (c *Courier) move(ctx context.Context, id string, from, to card.State) error {
	_, err := call[card.Card](ctx, "orders", http.MethodPost, c.Orders+"/cards/"+id+"/advance", orders.Move{From: from, To: to})
	return err
}

func (c *Courier) lose(ctx context.Context, job orders.Job) {
	for _, state := range []card.State{card.Posted, card.Paid, card.Printed} {
		c.move(ctx, job.Card, state, card.Lost)
	}
}

func call[T any](ctx context.Context, name, method, url string, body any) (T, error) {
	reply, err := service.Call[T](ctx, method, url, body)
	if errors.Is(err, service.ErrClosed) {
		return reply, closed(name)
	}
	return reply, err
}
