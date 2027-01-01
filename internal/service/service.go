// Package service is what Hush's services have in common: each listens on its own
// address, answers /healthz, counts its work and can really be shut for a while.
package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"
)

// Service is one of the app's internal services.
type Service struct {
	Name string
	log  *slog.Logger
	addr string
	mux  *http.ServeMux

	mu       sync.Mutex
	server   *http.Server // nil while the service is shut
	reopens  time.Time
	handled  int
	lastTook time.Duration
	failing  bool
	stopped  bool
}

// Status is a service seen from outside.
type Status struct {
	Name      string `json:"name"`
	Open      bool   `json:"open"`
	ReopensIn int    `json:"reopensIn,omitempty"` // milliseconds
	Handled   int    `json:"handled"`
	TookMS    int64  `json:"tookMs"`
	Failing   bool   `json:"failing,omitempty"`
}

// New makes a service that listens on addr. It is only reachable from inside the pod.
func New(name, addr string) *Service {
	s := &Service{Name: name, addr: addr, mux: http.NewServeMux(), log: slog.With("service", name)}
	s.mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "ok\n") })
	return s
}

// Log returns the service's logger.
func (s *Service) Log() *slog.Logger { return s.log }

// URL is the service's base address.
func (s *Service) URL() string { return "http://" + s.addr }

// Handle adds a JSON endpoint and measures it.
func (s *Service) Handle(pattern string, handler func(r *http.Request) (any, error)) {
	s.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		reply, err := handler(r)
		if r.Method != http.MethodGet {
			s.Done(time.Since(start), err)
		}
		if err != nil {
			code := http.StatusInternalServerError
			var problem *Error
			if errors.As(err, &problem) {
				code = problem.Code
			}
			if code >= 500 {
				s.log.Error("request failed", "path", r.Pattern, "error", err)
			}
			WriteJSON(w, code, map[string]string{"error": err.Error()})
			return
		}
		if raw, ok := reply.(Raw); ok {
			w.Header().Set("Content-Type", raw.Type)
			w.Write(raw.Body)
			return
		}
		WriteJSON(w, http.StatusOK, reply)
	})
}

// Done records a finished piece of work.
func (s *Service) Done(took time.Duration, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var problem *Error
	s.failing = err != nil && (!errors.As(err, &problem) || problem.Code >= 500)
	if err == nil {
		s.handled++
		s.lastTook = took
	}
}

// Start begins listening.
func (s *Service) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listen()
}

func (s *Service) listen() error {
	if s.server != nil || s.stopped {
		return nil
	}
	listener, err := net.Listen("tcp", s.addr)
	if err != nil {
		return fmt.Errorf("%s: %w", s.Name, err)
	}
	server := &http.Server{Handler: s.mux, ReadHeaderTimeout: 5 * time.Second}
	s.server, s.reopens = server, time.Time{}
	go server.Serve(listener)
	return nil
}

// Close stops the service for a while, then starts it again. Requests under way are
// finished; new ones are refused, exactly as if the service had gone away.
func (s *Service) Close(length time.Duration) bool {
	s.mu.Lock()
	server := s.server
	if server == nil {
		s.mu.Unlock()
		return false
	}
	s.server, s.reopens = nil, time.Now().Add(length)
	s.mu.Unlock()
	s.log.Warn("closed on purpose", "seconds", length.Seconds())

	shutdown(server)
	time.AfterFunc(length, func() {
		for {
			s.mu.Lock()
			err := s.listen()
			s.mu.Unlock()
			if err == nil {
				s.log.Info("open again")
				return
			}
			s.log.Error("could not reopen", "error", err)
			time.Sleep(time.Second)
		}
	})
	return true
}

// Stop shuts the service for good.
func (s *Service) Stop() {
	s.mu.Lock()
	server := s.server
	s.server, s.stopped = nil, true
	s.mu.Unlock()
	if server != nil {
		shutdown(server)
	}
}

func shutdown(server *http.Server) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	server.Shutdown(ctx)
}

// Open reports whether the service is listening.
func (s *Service) Open() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.server != nil
}

// Status describes the service.
func (s *Service) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	status := Status{Name: s.Name, Open: s.server != nil, Handled: s.handled, TookMS: s.lastTook.Milliseconds(), Failing: s.failing}
	if !status.Open {
		status.ReopensIn = int(max(0, time.Until(s.reopens).Milliseconds()))
	}
	return status
}

// Raw is a reply that is not JSON.
type Raw struct {
	Type string
	Body []byte
}

// Error is a problem with an HTTP status.
type Error struct {
	Code    int
	Message string
}

func (e *Error) Error() string { return e.Message }

// ErrClosed means a service could not be reached at all.
var ErrClosed = errors.New("service is closed")

// NotFound is the error for something that does not exist.
func NotFound() error { return &Error{http.StatusNotFound, "not found"} }

// WriteJSON sends a reply.
func WriteJSON(w http.ResponseWriter, code int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(body)
}

// Decode reads a JSON request.
func Decode[T any](r *http.Request) (T, error) {
	var body T
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		return body, &Error{http.StatusBadRequest, "That request could not be read."}
	}
	return body, nil
}

var client = &http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{MaxIdleConnsPerHost: 8, IdleConnTimeout: time.Minute}}

// Fetch calls another service and returns its reply as it is.
func Fetch(ctx context.Context, method, url string, body any) ([]byte, error) {
	var payload io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		payload = bytes.NewReader(raw)
	}
	request, err := http.NewRequestWithContext(ctx, method, url, payload)
	if err != nil {
		return nil, err
	}
	reply, err := client.Do(request)
	if err != nil {
		var refused *net.OpError
		if errors.As(err, &refused) && refused.Op == "dial" {
			return nil, ErrClosed
		}
		return nil, err
	}
	defer reply.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(reply.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if reply.StatusCode >= 400 {
		var problem struct{ Error string }
		json.Unmarshal(raw, &problem)
		return nil, &Error{reply.StatusCode, problem.Error}
	}
	return raw, nil
}

// Call calls another service and decodes its JSON reply.
func Call[T any](ctx context.Context, method, url string, body any) (T, error) {
	var reply T
	raw, err := Fetch(ctx, method, url, body)
	if err != nil {
		return reply, err
	}
	return reply, json.Unmarshal(raw, &reply)
}
