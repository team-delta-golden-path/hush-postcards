package courier_test

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/team-delta-golden-path/hush/internal/blob"
	"github.com/team-delta-golden-path/hush/internal/card"
	"github.com/team-delta-golden-path/hush/internal/courier"
	"github.com/team-delta-golden-path/hush/internal/orders"
	"github.com/team-delta-golden-path/hush/internal/payments"
	"github.com/team-delta-golden-path/hush/internal/press"
	"github.com/team-delta-golden-path/hush/internal/queue"
	"github.com/team-delta-golden-path/hush/internal/service"
	"github.com/team-delta-golden-path/hush/internal/store"
)

// ledger counts how often an order was really charged.
type ledger struct {
	store.Ledger
	calls chan string
}

func (l ledger) Record(ctx context.Context, c store.Charge) (store.Charge, error) {
	l.calls <- c.Order
	return l.Ledger.Record(ctx, c)
}

type brokenBucket struct{ blob.Memory }

func (*brokenBucket) Put(context.Context, string, string, []byte) error {
	return errors.New("no space")
}

type office struct {
	table                    *store.Memory
	jobs                     *queue.Memory
	bucket                   blob.Bucket
	charges                  chan string
	orders, payments, press_ *service.Service
	courier                  *service.Service
}

func open(t *testing.T, bucket blob.Bucket) *office {
	t.Helper()
	o := &office{table: store.NewMemory(), jobs: queue.NewMemory(), bucket: bucket, charges: make(chan string, 100)}
	start := func(name string) *service.Service {
		probe, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		address := probe.Addr().String()
		probe.Close()
		s := service.New(name, address)
		if err := s.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Stop)
		return s
	}
	o.orders, o.payments, o.press_, o.courier = start("orders"), start("payments"), start("press"), start("courier")
	orders.Register(o.orders, o.table, o.jobs)
	payments.Register(o.payments, ledger{o.table, o.charges})
	press.Register(o.press_, bucket)

	ctx, cancel := context.WithCancel(context.Background())
	worker := courier.Courier{Service: o.courier, Jobs: o.jobs, Orders: o.orders.URL(), Payments: o.payments.URL(), Press: o.press_.URL()}
	done := make(chan struct{})
	go func() { worker.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return o
}

func (o *office) post(t *testing.T, id, method string) card.Card {
	t.Helper()
	c, err := service.Call[card.Card](t.Context(), http.MethodPost, o.orders.URL()+"/cards",
		card.Card{ID: id, Design: "vault", Sealed: make([]byte, card.SealedSize), Method: method})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (o *office) until(t *testing.T, id string, limit time.Duration, good func(card.Card) bool) card.Card {
	t.Helper()
	var c card.Card
	for deadline := time.Now().Add(limit); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if c, _ = o.table.Get(t.Context(), id); good(c) {
			return c
		}
	}
	t.Fatalf("card %s is stuck: %+v", id, c)
	return c
}

func is(state card.State) func(card.Card) bool {
	return func(c card.Card) bool { return c.State == state }
}

func TestCardIsDelivered(t *testing.T) {
	t.Parallel()
	o := open(t, &blob.Memory{})
	first := o.post(t, "one", card.PayGood)
	if again := o.post(t, "one", card.PayGood); again.No != first.No {
		t.Errorf("asking twice made cards %d and %d", first.No, again.No)
	}
	c := o.until(t, "one", 10*time.Second, is(card.Delivered))
	if journey := c.Times[card.Delivered] - c.Times[card.Printed]; journey < 2900 {
		t.Errorf("the journey took %d ms, want about 3000", journey)
	}
	back, err := o.bucket.Get(t.Context(), "cards/one/back.svg")
	if err != nil || !strings.Contains(string(back), c.Print[:4]) {
		t.Errorf("the print is missing: %v", err)
	}
	if totals, _ := o.table.Totals(t.Context()); totals.Posted != 1 || totals.Delivered != 1 {
		t.Errorf("totals are %+v", totals)
	}
}

func TestEmptyCardIsDeclined(t *testing.T) {
	t.Parallel()
	o := open(t, &blob.Memory{})
	o.post(t, "poor", card.PayEmpty)
	o.until(t, "poor", 5*time.Second, is(card.Declined))
	if _, err := o.bucket.Get(t.Context(), "cards/poor/front.svg"); !errors.Is(err, blob.ErrMissing) {
		t.Error("a declined card was printed")
	}
}

func TestClosedServiceHoldsCardsWithoutLosingThem(t *testing.T) {
	t.Parallel()
	o := open(t, &blob.Memory{})
	o.payments.Close(14 * time.Second) // longer than five tries would last
	o.post(t, "held", card.PayGood)
	o.until(t, "held", 5*time.Second, func(c card.Card) bool { return c.WaitingOn == "payments" })
	c := o.until(t, "held", 25*time.Second, is(card.Delivered))
	if c.WaitingOn != "" {
		t.Error("still says it is waiting")
	}
	if len(o.charges) != 1 {
		t.Errorf("charged %d times", len(o.charges))
	}
}

func TestStoppedCourierLeavesWorkOnTheQueue(t *testing.T) {
	t.Parallel()
	o := open(t, &blob.Memory{})
	o.courier.Close(7 * time.Second)
	time.Sleep(5200 * time.Millisecond) // let it finish the look it had started
	o.post(t, "later", card.PayGood)
	time.Sleep(700 * time.Millisecond)
	if c, _ := o.table.Get(t.Context(), "later"); c.State != card.Posted {
		t.Errorf("moved to %s while the courier was stopped", c.State)
	}
	o.until(t, "later", 12*time.Second, is(card.Delivered))
}

func TestCardThatCannotBePrintedIsLost(t *testing.T) {
	t.Parallel()
	o := open(t, &brokenBucket{})
	o.post(t, "jam", card.PayGood)
	o.until(t, "jam", 45*time.Second, is(card.Lost))
}

func TestRepeatedMessagesDoNoHarm(t *testing.T) {
	t.Parallel()
	o := open(t, &blob.Memory{})
	o.post(t, "twice", card.PayGood)
	for range 3 {
		orders.Send(t.Context(), o.jobs, orders.Job{Step: orders.Pay, Card: "twice"}, 0)
	}
	o.until(t, "twice", 15*time.Second, is(card.Delivered))
	time.Sleep(time.Second)
	if totals, _ := o.table.Totals(t.Context()); totals.Delivered != 1 {
		t.Errorf("delivered %d times", totals.Delivered)
	}
}
