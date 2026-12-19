//go:build !linux && !android

package server

import "fmt"

type livePTY struct {
	id string
}

var (
	livePTYMu  struct{ Lock, Unlock func() }
	livePTYMap = map[string]*livePTY{}
)

func init() {
	livePTYMu.Lock = func() {}
	livePTYMu.Unlock = func() {}
}

func startLivePTY(id, title, cmdStr string, args []string, dir string, cols, rows int) (*livePTY, error) {
	return nil, fmt.Errorf("raw /dev/ptmx PTY unsupported on this OS")
}

func (lp *livePTY) snapshot() ptySession          { return ptySession{ID: lp.id} }
func (lp *livePTY) writeInput(data string) error  { return fmt.Errorf("unsupported") }
func (lp *livePTY) resize(cols, rows int) error   { return fmt.Errorf("unsupported") }
func (lp *livePTY) closePTY()                     {}
