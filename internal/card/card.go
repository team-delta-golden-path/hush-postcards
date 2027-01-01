// Package card holds the words every service shares: designs, postcards and their states.
package card

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
)

// State is where a postcard has got to.
type State string

const (
	Posted    State = "posted"    // accepted, waiting for payment
	Paid      State = "paid"      // waiting to be printed
	Printed   State = "printed"   // in the bucket, on its way
	Delivered State = "delivered" // arrived
	Declined  State = "declined"  // the payment was refused
	Lost      State = "lost"      // a step kept failing; the message is in the dead letter queue
)

var order = map[State]int{Posted: 0, Paid: 1, Printed: 2, Delivered: 3, Declined: 9, Lost: 9}

// Reached reports whether s is at or past target.
func (s State) Reached(target State) bool { return order[s] >= order[target] }

// Final reports whether nothing more will happen.
func (s State) Final() bool { return s == Delivered || s == Declined || s == Lost }

// Design is a picture a postcard can have. Every one is drawn from the card's fingerprint.
type Design struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Line    string `json:"line"`
	Key     string `json:"key"`     // how to read the picture
	Pence   int    `json:"pence"`   // pretend money
	Seconds int    `json:"seconds"` // how long delivery takes
}

// Designs are in the order the page shows them.
var Designs = []Design{
	{"vault", "Vault", "Locked before it leaves your browser.", "The 32 ticks on the dial are the 32 bytes of the fingerprint.", 120, 3},
	{"cipher", "Cipher", "Words go in. Only noise comes out.", "Each tile is one character of the fingerprint.", 180, 3},
	{"hash", "Hash", "Change one letter and the whole print changes.", "The 32 bars are the 32 bytes of the fingerprint.", 240, 4},
	{"firewall", "Firewall", "No key, no entry.", "Orange bricks are the ones in the fingerprint. Red bricks are the zeros.", 360, 4},
	{"tunnel", "Tunnel", "A private road through a public place.", "Each ring is turned by one byte of the fingerprint.", 480, 5},
	{"mesh", "Mesh", "Every machine checks every other one.", "The 32 machines are placed by the 32 bytes of the fingerprint.", 610, 5},
}

// FindDesign looks a design up by ID.
func FindDesign(id string) (Design, bool) {
	for _, d := range Designs {
		if d.ID == id {
			return d, true
		}
	}
	return Design{}, false
}

// SealedSize is how long every locked message is: a 12 byte nonce, 1024 bytes of padded
// text and a 16 byte tag. They are all the same size, so the length gives nothing away.
const SealedSize = 12 + 1024 + 16

// Card is one postcard. The words on it, and who it is to and from, are locked in the
// sender's browser with AES-256-GCM. The key is in the part of the link that browsers
// never send, so nothing in this app can read a card.
type Card struct {
	ID        string          `json:"id"`
	No        int             `json:"no"`
	Design    string          `json:"design"`
	Sealed    []byte          `json:"sealed"`
	Print     string          `json:"print"` // the fingerprint: SHA-256 of Sealed, in hex
	Method    string          `json:"method"`
	State     State           `json:"state"`
	WaitingOn string          `json:"waitingOn,omitempty"`
	Times     map[State]int64 `json:"times"` // milliseconds since 1970
}

// The ways to pay. None of them move real money.
const (
	PayGood  = "good"
	PayEmpty = "empty"
)

// Check says what is wrong with a new card, in words for whoever sent it.
func (c *Card) Check() error {
	if _, ok := FindDesign(c.Design); !ok {
		return errors.New("Pick a design first.")
	}
	if len(c.Sealed) != SealedSize {
		return errors.New("That message was not locked properly. Refresh the page and try again.")
	}
	if c.Method != PayGood && c.Method != PayEmpty {
		return errors.New("Pick a way to pay.")
	}
	return nil
}

// Fingerprint is the SHA-256 of a locked message.
func Fingerprint(sealed []byte) string {
	sum := sha256.Sum256(sealed)
	return hex.EncodeToString(sum[:])
}
