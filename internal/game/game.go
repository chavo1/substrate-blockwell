// Package game is a deterministic 3D falling-block engine.
//
// It has no goroutines, timers or clocks: state only changes when a caller
// applies an action. That is what makes it safe to freeze at any instant.
package game

import (
	"errors"
	"fmt"
	"math/rand/v2"
)

// Well dimensions. Y points up; layer 0 is the floor.
const (
	Width  = 5
	Depth  = 5
	Height = 12

	layersPerLevel = 5
	maxLevel       = 12
)

// Vec is an integer position in the well.
type Vec struct {
	X int `json:"x"`
	Y int `json:"y"`
	Z int `json:"z"`
}

func (a Vec) add(b Vec) Vec { return Vec{a.X + b.X, a.Y + b.Y, a.Z + b.Z} }

// Cell is one settled cube. Color is 1-based and matches the piece kind.
type Cell struct {
	Vec
	Color int `json:"c"`
}

// Piece is a falling tetracube: a kind, an origin and rotated offsets.
type Piece struct {
	Kind int   `json:"kind"`
	Pos  Vec   `json:"pos"`
	Offs []Vec `json:"offs"`
}

func (p Piece) cells() []Vec {
	out := make([]Vec, len(p.Offs))
	for i, o := range p.Offs {
		out[i] = p.Pos.add(o)
	}
	return out
}

// shapes holds the eight tetracubes. The last three only exist in 3D.
var shapes = [][]Vec{
	{{-1, 0, 0}, {0, 0, 0}, {1, 0, 0}, {2, 0, 0}}, // I
	{{0, 0, 0}, {1, 0, 0}, {0, 0, 1}, {1, 0, 1}},  // O
	{{-1, 0, 0}, {0, 0, 0}, {1, 0, 0}, {0, 0, 1}}, // T
	{{-1, 0, 0}, {0, 0, 0}, {1, 0, 0}, {1, 0, 1}}, // L
	{{-1, 0, 0}, {0, 0, 0}, {0, 0, 1}, {1, 0, 1}}, // S
	{{0, 0, 0}, {1, 0, 0}, {0, 0, 1}, {0, 1, 0}},  // tripod
	{{0, 0, 0}, {1, 0, 0}, {0, 0, 1}, {0, 1, 1}},  // right screw
	{{0, 0, 0}, {1, 0, 0}, {0, 0, 1}, {1, 1, 0}},  // left screw
}

// Action is a player or gravity input.
type Action string

// Supported actions. Tick is gravity, and it is sent by the client.
const (
	MoveXNeg Action = "x-"
	MoveXPos Action = "x+"
	MoveZNeg Action = "z-"
	MoveZPos Action = "z+"
	RotateX  Action = "rx"
	RotateY  Action = "ry"
	RotateZ  Action = "rz"
	Tick     Action = "tick"
	Drop     Action = "drop"
)

// ErrUnknownAction is returned for an action the engine does not know.
var ErrUnknownAction = errors.New("unknown action")

// Game is a whole game. Every field is exported so it round-trips as JSON.
type Game struct {
	Seed    uint64                    `json:"seed"`
	Drawn   int                       `json:"drawn"` // pieces drawn, enough to replay the RNG
	Well    [Height][Depth][Width]int `json:"well"`
	Current Piece                     `json:"current"`
	Next    int                       `json:"next"`
	Score   int                       `json:"score"`
	Layers  int                       `json:"layers"`
	Over    bool                      `json:"over"`

	bag []int
	rng *rand.Rand
}

// New starts a game. The same seed always yields the same pieces.
func New(seed uint64) *Game {
	g := &Game{Seed: seed}
	g.Next = g.draw()
	g.spawn()
	return g
}

// Restore rebuilds the unexported RNG state after decoding a saved game.
func (g *Game) Restore() error {
	if g.Drawn < 2 || g.Drawn > 1_000_000 || g.Next < 0 || g.Next >= len(shapes) ||
		g.Current.Kind < 0 || g.Current.Kind >= len(shapes) || len(g.Current.Offs) != 4 {
		return errors.New("saved game is not valid")
	}
	if !g.Over && !g.fits(g.Current) {
		return errors.New("saved piece does not fit the well")
	}
	n := g.Drawn
	g.Drawn, g.rng, g.bag = 0, nil, nil
	for range n {
		g.draw()
	}
	return nil
}

// draw deals from a shuffled bag, so no piece is ever missing for long.
func (g *Game) draw() int {
	if g.rng == nil {
		g.rng = rand.New(rand.NewPCG(g.Seed, 0x5b5))
	}
	if len(g.bag) == 0 {
		g.bag = g.rng.Perm(len(shapes))
	}
	k := g.bag[0]
	g.bag = g.bag[1:]
	g.Drawn++
	return k
}

func (g *Game) spawn() {
	kind := g.Next
	g.Next = g.draw()
	top := 0
	for _, o := range shapes[kind] {
		top = max(top, o.Y)
	}
	g.Current = Piece{
		Kind: kind,
		Pos:  Vec{Width / 2, Height - 1 - top, Depth / 2},
		Offs: append([]Vec(nil), shapes[kind]...),
	}
	g.Over = !g.fits(g.Current)
}

func (g *Game) fits(p Piece) bool {
	for _, c := range p.cells() {
		if c.X < 0 || c.X >= Width || c.Z < 0 || c.Z >= Depth || c.Y < 0 || c.Y >= Height {
			return false
		}
		if g.Well[c.Y][c.Z][c.X] != 0 {
			return false
		}
	}
	return true
}

// Apply runs one action. Illegal moves are ignored, as in any block game.
func (g *Game) Apply(a Action) error {
	switch a {
	case MoveXNeg, MoveXPos, MoveZNeg, MoveZPos, RotateX, RotateY, RotateZ, Tick, Drop:
	default:
		return fmt.Errorf("%w: %q", ErrUnknownAction, a)
	}
	if g.Over {
		return nil
	}
	switch a {
	case MoveXNeg:
		g.move(Vec{X: -1})
	case MoveXPos:
		g.move(Vec{X: 1})
	case MoveZNeg:
		g.move(Vec{Z: -1})
	case MoveZPos:
		g.move(Vec{Z: 1})
	case RotateX, RotateY, RotateZ:
		g.rotate(a)
	case Tick:
		if !g.move(Vec{Y: -1}) {
			g.lock()
		}
	case Drop:
		for g.move(Vec{Y: -1}) {
			g.Score += 2
		}
		g.lock()
	}
	return nil
}

func (g *Game) move(d Vec) bool {
	p := g.Current
	p.Pos = p.Pos.add(d)
	if !g.fits(p) {
		return false
	}
	g.Current = p
	return true
}

func (g *Game) rotate(a Action) {
	p := g.Current
	p.Offs = make([]Vec, len(g.Current.Offs))
	for i, o := range g.Current.Offs {
		switch a {
		case RotateX:
			p.Offs[i] = Vec{o.X, -o.Z, o.Y}
		case RotateY:
			p.Offs[i] = Vec{o.Z, o.Y, -o.X}
		case RotateZ:
			p.Offs[i] = Vec{-o.Y, o.X, o.Z}
		}
	}
	// Try the rotation in place, then nudged off a wall, floor or ceiling.
	origin := p.Pos
	for _, k := range []Vec{{}, {X: 1}, {X: -1}, {Z: 1}, {Z: -1}, {Y: -1}, {Y: 1}, {X: 2}, {X: -2}, {Z: 2}, {Z: -2}, {Y: -2}, {Y: 2}} {
		p.Pos = origin.add(k)
		if g.fits(p) {
			g.Current = p
			return
		}
	}
}

func (g *Game) lock() {
	for _, c := range g.Current.cells() {
		g.Well[c.Y][c.Z][c.X] = g.Current.Kind + 1
	}
	level := g.Level()
	if n := g.clearLayers(); n > 0 {
		g.Score += []int{0, 100, 300, 600, 1000}[n] * level
		g.Layers += n
	}
	g.spawn()
}

func (g *Game) clearLayers() int {
	kept := 0
	for y := range Height {
		full := true
		for z := range Depth {
			for x := range Width {
				full = full && g.Well[y][z][x] != 0
			}
		}
		if !full {
			g.Well[kept] = g.Well[y]
			kept++
		}
	}
	for y := kept; y < Height; y++ {
		g.Well[y] = [Depth][Width]int{}
	}
	return Height - kept
}

// Level rises with cleared layers and sets the gravity interval.
func (g *Game) Level() int { return min(1+g.Layers/layersPerLevel, maxLevel) }

// TickMillis is how long the client should wait between gravity ticks.
func (g *Game) TickMillis() int { return 1300 - (g.Level()-1)*100 }

// Cells lists the settled cubes.
func (g *Game) Cells() []Cell {
	out := []Cell{}
	for y := range Height {
		for z := range Depth {
			for x := range Width {
				if c := g.Well[y][z][x]; c != 0 {
					out = append(out, Cell{Vec{x, y, z}, c})
				}
			}
		}
	}
	return out
}

// Falling returns the current piece's cubes and where they would land.
func (g *Game) Falling() (piece, ghost []Vec) {
	p := g.Current
	piece = p.cells()
	for {
		q := p
		q.Pos.Y--
		if !g.fits(q) {
			return piece, p.cells()
		}
		p = q
	}
}

// NextShape returns the unrotated cubes of the next piece.
func (g *Game) NextShape() []Vec { return shapes[g.Next] }
