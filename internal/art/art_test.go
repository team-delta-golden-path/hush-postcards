package art

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/team-delta-golden-path/hush/internal/card"
)

func wellFormed(t *testing.T, name, svg string) {
	t.Helper()
	if strings.Contains(svg, "NaN") || strings.Contains(svg, "%!") {
		t.Errorf("%s has a broken number", name)
	}
	decoder := xml.NewDecoder(strings.NewReader(svg))
	for {
		if _, err := decoder.Token(); errors.Is(err, io.EOF) {
			return
		} else if err != nil {
			t.Fatalf("%s is not well formed: %v", name, err)
		}
	}
}

func TestPictureComesFromTheFingerprint(t *testing.T) {
	message := bytes.Repeat([]byte{7}, card.SealedSize)
	one := card.Fingerprint(message)
	message[500] ^= 1 // one bit
	two := card.Fingerprint(message)
	for _, design := range card.Designs {
		first, ok := Scene(design.ID, one)
		if !ok {
			t.Fatalf("%s has no scene", design.ID)
		}
		wellFormed(t, design.ID, first)
		again, _ := Scene(design.ID, one)
		other, _ := Scene(design.ID, two)
		if first != again {
			t.Errorf("%s: the same fingerprint drew two different pictures", design.ID)
		}
		if first == other {
			t.Errorf("%s: a changed message drew the same picture", design.ID)
		}
		if inks[design.ID][0] == "" || titleInk[design.ID] == "" {
			t.Errorf("%s has no inks", design.ID)
		}
		wellFormed(t, design.ID+" back", Back(card.Card{Design: design.ID, Sealed: message, Print: two, No: 7}))
	}
}

func TestRefusesWhatItCannotDraw(t *testing.T) {
	good := card.Fingerprint(nil)
	for name, ask := range map[string][2]string{
		"no such design": {"moon", good}, "short": {"vault", good[:62]}, "not hex": {"vault", strings.Repeat("z", 64)}, "empty": {"vault", ""},
	} {
		if _, ok := Scene(ask[0], ask[1]); ok {
			t.Errorf("%s: drew something", name)
		}
	}
}
