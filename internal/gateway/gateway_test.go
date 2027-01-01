package gateway

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/team-delta-golden-path/hush/internal/card"
	"github.com/team-delta-golden-path/hush/internal/orders"
	"github.com/team-delta-golden-path/hush/internal/queue"
	"github.com/team-delta-golden-path/hush/internal/service"
	"github.com/team-delta-golden-path/hush/internal/store"
)

func open(t *testing.T) http.Handler {
	t.Helper()
	jobs := queue.NewMemory()
	inner := service.New("orders", "127.0.0.1:9191")
	orders.Register(inner, store.NewMemory(), jobs)
	if err := inner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(inner.Stop)
	g := &Gateway{Orders: inner.URL(), Press: "http://127.0.0.1:9192", Services: []*service.Service{inner}, Closable: []string{"payments"}, Jobs: jobs}
	return g.Handler(t.Context())
}

func request(design string, size int) string {
	return fmt.Sprintf(`{"design":%q,"sealed":%q,"method":"good","key":"0123456789abcdef"}`, design, base64.StdEncoding.EncodeToString(make([]byte, size)))
}

func ask(h http.Handler, method, path, body string, headers ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	for i := 0; i < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestGateway(t *testing.T) {
	h := open(t)
	good := request("vault", card.SealedSize)

	for _, test := range []struct {
		name, method, path, body string
		headers                  []string
		want                     int
	}{
		{"health", "GET", "/healthz", "", nil, 200},
		{"page", "GET", "/", "", nil, 200},
		{"font", "GET", "/static/fonts/dela.woff2", "", nil, 200},
		{"files stay private", "GET", "/static/web.go", "", nil, 404},
		{"art", "GET", "/art/mesh.svg?print=" + strings.Repeat("4f", 32), "", nil, 200},
		{"no such design", "GET", "/art/moon.svg?print=" + strings.Repeat("4f", 32), "", nil, 404},
		{"card", "POST", "/api/cards", good, nil, 200},
		{"art without a fingerprint", "GET", "/art/mesh.svg", "", nil, 404},
		{"not locked", "POST", "/api/cards", request("vault", 0), nil, 422},
		{"too long", "POST", "/api/cards", request("vault", card.SealedSize+1), nil, 422},
		{"card with no such design", "POST", "/api/cards", request("moon", card.SealedSize), nil, 422},
		{"not JSON", "POST", "/api/cards", "hello", nil, 400},
		{"another website", "POST", "/api/cards", good, []string{"Sec-Fetch-Site", "cross-site"}, 403},
		{"unknown card", "GET", "/api/cards/" + strings.Repeat("a", 24), "", nil, 404},
		{"strange card", "GET", "/api/cards/..%2Ffeed", "", nil, 404},
		{"print room closed", "GET", "/api/cards/" + strings.Repeat("a", 24) + "/front.svg", "", nil, 503},
		{"orders cannot be closed", "POST", "/api/services/orders/close", "", nil, 404},
	} {
		if got := ask(h, test.method, test.path, test.body, test.headers...); got.Code != test.want {
			t.Errorf("%s: got %d, want %d: %s", test.name, got.Code, test.want, got.Body)
		}
	}
}

func TestVisitorsAreLimitedOneByOne(t *testing.T) {
	h := open(t)
	send := func(address string) int {
		return ask(h, "POST", "/api/cards", "{}", "X-Forwarded-For", "9.9.9.9, "+address).Code
	}
	for range perVisitor {
		if code := send("1.1.1.1"); code != 400 {
			t.Fatalf("got %d, want 400", code)
		}
	}
	if code := send("1.1.1.1"); code != 429 {
		t.Errorf("got %d, want 429", code)
	}
	if code := send("2.2.2.2"); code != 400 {
		t.Errorf("a different visitor got %d, want 400", code)
	}
}

func TestLivePictureKeepsCardsPrivate(t *testing.T) {
	h := open(t)
	ask(h, "POST", "/api/cards", request("mesh", card.SealedSize))
	server := httptest.NewServer(h)
	defer server.Close()
	reply, err := http.Get(server.URL + "/api/live")
	if err != nil {
		t.Fatal(err)
	}
	defer reply.Body.Close()
	raw := make([]byte, 4096)
	n, _ := reply.Body.Read(raw)
	news := string(raw[:n])
	if !strings.Contains(news, `"design":"mesh"`) {
		t.Fatalf("the card is missing: %s", news)
	}
	for _, private := range []string{"AAAAAAAA", "sealed", `"id"`} {
		if strings.Contains(news, private) {
			t.Errorf("the public feed contains %q", private)
		}
	}
}
