// Package press draws both sides of a postcard and stores them in the bucket.
package press

import (
	"errors"
	"net/http"
	"time"

	"github.com/team-delta-golden-path/hush/internal/art"
	"github.com/team-delta-golden-path/hush/internal/blob"
	"github.com/team-delta-golden-path/hush/internal/card"
	"github.com/team-delta-golden-path/hush/internal/service"
)

const svg = "image/svg+xml"

func path(id, side string) string { return "cards/" + id + "/" + side + ".svg" }

// Register adds the endpoints.
func Register(s *service.Service, bucket blob.Bucket) {
	s.Handle("POST /prints", func(r *http.Request) (any, error) {
		c, err := service.Decode[card.Card](r)
		if err != nil {
			return nil, err
		}
		front, ok := art.Scene(c.Design, c.Print)
		if !ok || c.ID == "" {
			return nil, &service.Error{Code: http.StatusBadRequest, Message: "That card cannot be printed."}
		}
		time.Sleep(350 * time.Millisecond) // the ink has to dry
		if err := bucket.Put(r.Context(), path(c.ID, "front"), svg, []byte(front)); err != nil {
			return nil, err
		}
		if err := bucket.Put(r.Context(), path(c.ID, "back"), svg, []byte(art.Back(c))); err != nil {
			return nil, err
		}
		s.Log().Info("printed", "card", c.No)
		return struct{}{}, nil
	})

	s.Handle("GET /prints/{id}/{side}", func(r *http.Request) (any, error) {
		side := r.PathValue("side")
		if side != "front" && side != "back" {
			return nil, service.NotFound()
		}
		body, err := bucket.Get(r.Context(), path(r.PathValue("id"), side))
		if errors.Is(err, blob.ErrMissing) {
			return nil, service.NotFound()
		}
		return service.Raw{Type: svg, Body: body}, err
	})
}
