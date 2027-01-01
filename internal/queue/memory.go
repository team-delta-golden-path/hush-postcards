package queue

import (
	"context"
	"strconv"
	"sync"
	"time"
)

const (
	maxTries = 5 // the platform's queues allow the same
	holdFor  = 60 * time.Second
)

// Memory behaves like SQS, for running without AWS.
type Memory struct {
	mu    sync.Mutex
	next  int
	items map[string]*item
	Dead  []string // what SQS would have moved to the dead letter queue
}

type item struct {
	body    string
	tries   int
	visible time.Time
	order   int
}

func NewMemory() *Memory { return &Memory{items: map[string]*item{}} }

func (q *Memory) Send(_ context.Context, body string, delay time.Duration) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.next++
	q.items[strconv.Itoa(q.next)] = &item{body: body, visible: time.Now().Add(delay), order: q.next}
	return nil
}

func (q *Memory) Receive(ctx context.Context) ([]Message, error) {
	deadline := time.Now().Add(5 * time.Second)
	for {
		if found := q.take(6); len(found) > 0 || time.Now().After(deadline) {
			return found, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(40 * time.Millisecond):
		}
	}
}

func (q *Memory) take(limit int) []Message {
	q.mu.Lock()
	defer q.mu.Unlock()
	var found []Message
	for len(found) < limit {
		handle, oldest := "", (*item)(nil)
		for h, i := range q.items {
			if !i.visible.After(time.Now()) && (oldest == nil || i.order < oldest.order) {
				handle, oldest = h, i
			}
		}
		if oldest == nil {
			break
		}
		if oldest.tries == maxTries {
			q.Dead = append(q.Dead, oldest.body)
			delete(q.items, handle)
			continue
		}
		oldest.tries++
		oldest.visible = time.Now().Add(holdFor)
		found = append(found, Message{Body: oldest.body, Tries: oldest.tries, handle: handle})
	}
	return found
}

func (q *Memory) Delete(_ context.Context, m Message) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	delete(q.items, m.handle)
	return nil
}

func (q *Memory) Retry(_ context.Context, m Message, after time.Duration) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if i, ok := q.items[m.handle]; ok {
		i.visible = time.Now().Add(after)
	}
	return nil
}

func (q *Memory) Waiting(context.Context) (int, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.items), nil
}
