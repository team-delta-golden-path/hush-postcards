// Package gateway is the front door: the only service the internet can reach. It serves
// the page, checks who is asking for what, and passes requests to the services inside.
package gateway

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/aes"
	"crypto/cipher"
	cryptorand "crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"errors"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"path"
	"strings"
	"sync/atomic"
	"time"

	"github.com/team-delta-golden-path/hush/internal/art"
	"github.com/team-delta-golden-path/hush/internal/card"
	"github.com/team-delta-golden-path/hush/internal/queue"
	"github.com/team-delta-golden-path/hush/internal/service"
	"github.com/team-delta-golden-path/hush/web"
)

const (
	closedFor   = 20 * time.Second
	rushSize    = 20
	perVisitor  = 20 // cards a minute from one address. A whole office can share one.
	perEveryone = 120
)

// Gateway answers the public.
type Gateway struct {
	Environment   string
	Orders, Press string // addresses
	Services      []*service.Service
	Closable      []string // the services visitors may close
	Jobs          queue.Queue

	live     *live
	visitors *limiter
	everyone *limiter
	rushing  atomic.Bool
	log      *slog.Logger
}

// Handler builds the public website. Background work stops with ctx.
func (g *Gateway) Handler(ctx context.Context) http.Handler {
	g.log = slog.With("service", "gateway")
	g.visitors, g.everyone = newLimiter(perVisitor), newLimiter(perEveryone)
	g.live = newLive(g, ctx.Done())
	go g.live.run(ctx)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "ok\n") })
	mux.HandleFunc("GET /{$}", page)
	mux.HandleFunc("GET /c/{id}", page)
	mux.HandleFunc("GET /static/{file...}", static)
	mux.HandleFunc("GET /art/{file}", scene)
	mux.HandleFunc("GET /api/designs", func(w http.ResponseWriter, _ *http.Request) { service.WriteJSON(w, http.StatusOK, card.Designs) })
	mux.HandleFunc("POST /api/cards", g.post)
	mux.HandleFunc("GET /api/cards/{id}", g.read)
	mux.HandleFunc("GET /api/cards/{id}/{file}", g.print)
	mux.HandleFunc("GET /api/live", g.live.serve)
	mux.HandleFunc("POST /api/rush", g.rush)
	mux.HandleFunc("POST /api/services/{name}/close", g.close)
	return headers(http.NewCrossOriginProtection().Handler(mux))
}

func headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// files holds the front end, squeezed once when the app starts.
var files = func() map[string][]byte {
	packed := map[string][]byte{}
	for _, name := range []string{"index.html", "style.css", "app.js", "icon.svg", "fonts/dela.woff2", "fonts/familjen.woff2", "fonts/pen.woff2", "fonts/mono.woff2"} {
		raw, err := web.Files.ReadFile(name)
		if err != nil {
			panic(err)
		}
		packed[name] = squeeze(raw)
	}
	return packed
}()

func squeeze(raw []byte) []byte {
	var out bytes.Buffer
	zip := gzip.NewWriter(&out)
	zip.Write(raw)
	zip.Close()
	return out.Bytes()
}

var contentTypes = map[string]string{
	".html": "text/html; charset=utf-8", ".css": "text/css; charset=utf-8", ".js": "text/javascript; charset=utf-8",
	".svg": "image/svg+xml", ".woff2": "font/woff2",
}

func send(w http.ResponseWriter, r *http.Request, name string, packed []byte) {
	w.Header().Set("Content-Type", contentTypes[path.Ext(name)])
	w.Header().Set("Vary", "Accept-Encoding")
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		w.Header().Set("Content-Encoding", "gzip")
		w.Write(packed)
		return
	}
	unzip, err := gzip.NewReader(bytes.NewReader(packed))
	if err == nil {
		io.Copy(w, unzip)
	}
}

func page(w http.ResponseWriter, r *http.Request) { send(w, r, "index.html", files["index.html"]) }

func static(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	packed, ok := files[name]
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	if strings.HasPrefix(name, "fonts/") {
		w.Header().Set("Cache-Control", "public, max-age=86400")
	}
	send(w, r, name, packed)
}

func scene(w http.ResponseWriter, r *http.Request) {
	design, isSVG := strings.CutSuffix(r.PathValue("file"), ".svg")
	draw := art.Scene
	if r.URL.Query().Has("stamp") {
		draw = art.Stamp
	}
	drawing, ok := draw(design, r.URL.Query().Get("print"))
	if !ok || !isSVG {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=3600")
	send(w, r, "scene.svg", squeeze([]byte(drawing)))
}

func (g *Gateway) post(w http.ResponseWriter, r *http.Request) {
	if !g.visitors.allow(visitor(r)) || !g.everyone.allow("") {
		fail(w, http.StatusTooManyRequests, "That's a lot of post. Give us a minute to catch up.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	request, err := service.Decode[struct {
		Design, Method string
		Sealed         []byte
		Key            string // the same key always means the same card
	}](r)
	if err != nil || len(request.Key) < 16 || len(request.Key) > 100 {
		fail(w, http.StatusBadRequest, "That request could not be read. Refresh the page and try again.")
		return
	}
	saved, err := g.order(r.Context(), card.Card{Design: request.Design, Sealed: request.Sealed, Method: request.Method}, request.Key)
	g.reply(w, saved, err)
}

func (g *Gateway) order(ctx context.Context, c card.Card, key string) (card.Card, error) {
	hash := sha256.Sum256([]byte("hush/" + key))
	c.ID = strings.ToLower(base32.StdEncoding.EncodeToString(hash[:15]))
	return service.Call[card.Card](ctx, http.MethodPost, g.Orders+"/cards", c)
}

func (g *Gateway) read(w http.ResponseWriter, r *http.Request) {
	if !validID(r.PathValue("id")) {
		fail(w, http.StatusNotFound, "We can't find that card.")
		return
	}
	found, err := service.Call[card.Card](r.Context(), http.MethodGet, g.Orders+"/cards/"+r.PathValue("id"), nil)
	g.reply(w, found, err)
}

func (g *Gateway) print(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	side, isSVG := strings.CutSuffix(r.PathValue("file"), ".svg")
	if !validID(id) || !isSVG || (side != "front" && side != "back") {
		http.NotFound(w, r)
		return
	}
	body, err := service.Fetch(r.Context(), http.MethodGet, g.Press+"/prints/"+id+"/"+side, nil)
	if err != nil {
		g.reply(w, nil, err)
		return
	}
	// If a print is opened on its own, it may do nothing.
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; font-src data:; sandbox")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	send(w, r, "print.svg", squeeze(body))
}

func validID(id string) bool {
	return len(id) == 24 && strings.Trim(id, "abcdefghijklmnopqrstuvwxyz234567") == ""
}

func (g *Gateway) reply(w http.ResponseWriter, body any, err error) {
	var problem *service.Error
	switch {
	case err == nil:
		service.WriteJSON(w, http.StatusOK, body)
	case errors.Is(err, service.ErrClosed):
		fail(w, http.StatusServiceUnavailable, "That counter is closed for a moment. Try again shortly.")
	case errors.As(err, &problem) && problem.Code == http.StatusNotFound:
		fail(w, http.StatusNotFound, "We can't find that card.")
	case errors.As(err, &problem) && problem.Code < 500:
		fail(w, problem.Code, problem.Message)
	default:
		g.log.Error("request failed", "error", err)
		fail(w, http.StatusBadGateway, "Something went wrong behind the counter. Your card is safe to send again.")
	}
}

func fail(w http.ResponseWriter, code int, message string) {
	service.WriteJSON(w, code, map[string]string{"error": message})
}

// lockSomething makes a locked message the way a browser does, then forgets the key.
func lockSomething() []byte {
	key, sealed := make([]byte, 32), make([]byte, 12, card.SealedSize)
	cryptorand.Read(key)
	cryptorand.Read(sealed)
	block, err := aes.NewCipher(key)
	if err != nil {
		panic(err)
	}
	lock, err := cipher.NewGCM(block)
	if err != nil {
		panic(err)
	}
	return lock.Seal(sealed, sealed, make([]byte, card.SealedSize-12-16), nil)
}

// rush posts a sack of cards at once, so the queue has something to do.
func (g *Gateway) rush(w http.ResponseWriter, _ *http.Request) {
	if !g.rushing.CompareAndSwap(false, true) {
		fail(w, http.StatusTooManyRequests, "The last sack is still being sorted. Try again in a few seconds.")
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		time.AfterFunc(15*time.Second, func() { g.rushing.Store(false) })
		for range rushSize {
			design := card.Designs[rand.IntN(len(card.Designs))]
			_, err := g.order(ctx, card.Card{Design: design.ID, Sealed: lockSomething(), Method: card.PayGood}, cryptorand.Text())
			if err != nil {
				g.log.Error("rush stopped early", "error", err)
				return
			}
		}
	}()
	service.WriteJSON(w, http.StatusAccepted, map[string]int{"cards": rushSize})
}

func (g *Gateway) close(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	for _, allowed := range g.Closable {
		if allowed != name {
			continue
		}
		for _, s := range g.Services {
			if s.Name == name && s.Open() {
				go s.Close(closedFor)
				service.WriteJSON(w, http.StatusAccepted, map[string]int{"seconds": int(closedFor.Seconds())})
				return
			}
		}
		fail(w, http.StatusConflict, "It's closed already.")
		return
	}
	fail(w, http.StatusNotFound, "There's no counter with that name.")
}

// visitor is who is asking. Traefik adds the address it saw to the end of the header, so
// only the last one can be trusted.
func visitor(r *http.Request) string {
	if seen := r.Header.Values("X-Forwarded-For"); len(seen) > 0 {
		all := strings.Split(seen[len(seen)-1], ",")
		return strings.TrimSpace(all[len(all)-1])
	}
	host, _, _ := strings.Cut(r.RemoteAddr, ":")
	return host
}
