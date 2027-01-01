package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/team-delta-golden-path/hush/internal/card"
	"github.com/team-delta-golden-path/hush/internal/orders"
	"github.com/team-delta-golden-path/hush/internal/service"
)

const maxWatchers = 300

// live sends every open page the same picture of the sorting office. It only asks the
// other services for news while somebody is watching.
type live struct {
	gateway *Gateway
	arrived chan struct{}
	done    <-chan struct{} // closed when the app is stopping

	mu       sync.Mutex
	watchers map[chan []byte]bool
}

// snapshot is what a page needs to draw the sorting office. It never includes a
// card's ID or its locked message.
type snapshot struct {
	Environment string           `json:"environment"`
	Services    []service.Status `json:"services"`
	Waiting     int              `json:"waiting"`
	Trouble     []string         `json:"trouble"` // AWS resources that cannot be reached
	Posted      int              `json:"posted"`
	Delivered   int              `json:"delivered"`
	Cards       []summary        `json:"cards"`
}

type summary struct {
	No        int                  `json:"no"`
	Design    string               `json:"design"`
	Print     string               `json:"print"`
	State     card.State           `json:"state"`
	WaitingOn string               `json:"waitingOn,omitempty"`
	Times     map[card.State]int64 `json:"times"`
}

func newLive(g *Gateway, done <-chan struct{}) *live {
	return &live{gateway: g, done: done, arrived: make(chan struct{}, 1), watchers: map[chan []byte]bool{}}
}

func (l *live) run(ctx context.Context) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	news, count := snapshot{Environment: l.gateway.Environment, Trouble: []string{}}, 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-l.arrived:
		}
		if !l.watched() {
			continue
		}
		l.look(ctx, &news, count%3 == 0)
		count++
		if raw, err := json.Marshal(news); err == nil {
			l.tell(raw)
		}
	}
}

func (l *live) look(ctx context.Context, news *snapshot, askQueue bool) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	g := l.gateway

	news.Services = news.Services[:0]
	for _, s := range g.Services {
		news.Services = append(news.Services, s.Status())
	}
	trouble := map[string]bool{}
	for _, name := range news.Trouble {
		trouble[name] = true
	}
	if askQueue {
		waiting, err := g.Jobs.Waiting(ctx)
		if err != nil {
			g.log.Error("cannot see the queue", "error", err)
		} else {
			news.Waiting = waiting
		}
		trouble["queue"] = err != nil
	}
	feed, err := service.Call[orders.Feed](ctx, http.MethodGet, g.Orders+"/feed", nil)
	if err == nil {
		news.Posted, news.Delivered = feed.Posted, feed.Delivered
		news.Cards = make([]summary, len(feed.Cards))
		for i, c := range feed.Cards {
			news.Cards[i] = summary{c.No, c.Design, c.Print, c.State, c.WaitingOn, c.Times}
		}
	}
	trouble["table"] = err != nil && !errors.Is(err, service.ErrClosed)

	news.Trouble = []string{}
	for _, name := range []string{"queue", "table"} {
		if trouble[name] {
			news.Trouble = append(news.Trouble, name)
		}
	}
}

func (l *live) watched() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.watchers) > 0
}

func (l *live) tell(raw []byte) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for watcher := range l.watchers {
		select {
		case watcher <- raw:
		default: // a slow page gets the next one instead
		}
	}
}

func (l *live) serve(w http.ResponseWriter, r *http.Request) {
	inbox := make(chan []byte, 2)
	l.mu.Lock()
	if len(l.watchers) >= maxWatchers {
		l.mu.Unlock()
		fail(w, http.StatusServiceUnavailable, "Too many people are watching.")
		return
	}
	l.watchers[inbox] = true
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		delete(l.watchers, inbox)
		l.mu.Unlock()
	}()
	select {
	case l.arrived <- struct{}{}: // look straight away
	default:
	}

	w.Header().Set("Content-Type", "text/event-stream")
	stream := http.NewResponseController(w)
	stream.Flush()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-l.done:
			return
		case raw := <-inbox:
			stream.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if _, err := fmt.Fprintf(w, "data: %s\n\n", raw); err != nil {
				return
			}
			if stream.Flush() != nil {
				return
			}
		}
	}
}
