package store

import (
	"context"
	"maps"
	"sync"

	"github.com/team-delta-golden-path/hush/internal/card"
)

// Memory is for running without AWS.
type Memory struct {
	mu        sync.Mutex
	cards     map[string]card.Card
	feed      []string
	charges   map[string]Charge
	delivered int
}

func NewMemory() *Memory {
	return &Memory{cards: map[string]card.Card{}, charges: map[string]Charge{}}
}

func (m *Memory) Create(_ context.Context, c card.Card) (card.Card, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if saved, ok := m.cards[c.ID]; ok {
		return saved, false, nil
	}
	m.feed = append(m.feed, c.ID)
	c.No = len(m.feed)
	m.cards[c.ID] = c
	return c, true, nil
}

func (m *Memory) Get(_ context.Context, id string) (card.Card, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.cards[id]
	if !ok {
		return c, ErrMissing
	}
	return c, nil
}

func (m *Memory) Advance(_ context.Context, id string, from, to card.State, at int64) (card.Card, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.cards[id]
	if !ok {
		return c, false, ErrMissing
	}
	if c.State != from {
		return c, false, nil
	}
	c.Times = maps.Clone(c.Times)
	c.State, c.Times[to], c.WaitingOn = to, at, ""
	m.cards[id] = c
	if to == card.Delivered {
		m.delivered++
	}
	return c, true, nil
}

func (m *Memory) Hold(_ context.Context, id, service string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.cards[id]
	if !ok {
		return ErrMissing
	}
	c.WaitingOn = service
	m.cards[id] = c
	return nil
}

func (m *Memory) Recent(_ context.Context, limit int) ([]card.Card, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var found []card.Card
	for i := len(m.feed) - 1; i >= 0 && len(found) < limit; i-- {
		found = append(found, m.cards[m.feed[i]])
	}
	return found, nil
}

func (m *Memory) Totals(context.Context) (Totals, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return Totals{len(m.feed), m.delivered}, nil
}

func (m *Memory) Record(_ context.Context, c Charge) (Charge, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if saved, ok := m.charges[c.Order]; ok {
		return saved, nil
	}
	m.charges[c.Order] = c
	return c, nil
}
