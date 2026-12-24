package game

import (
	"encoding/json"
	"errors"
	"math/rand/v2"
	"reflect"
	"testing"
)

var all = []Action{MoveXNeg, MoveXPos, MoveZNeg, MoveZPos, RotateX, RotateY, RotateZ, Tick, Drop}

func TestSameSeedSameGame(t *testing.T) {
	a, b := New(7), New(7)
	for i := range 200 {
		act := all[i%len(all)]
		if a.Apply(act) != nil || b.Apply(act) != nil {
			t.Fatal("unexpected error")
		}
	}
	if !reflect.DeepEqual(a.Well, b.Well) || a.Score != b.Score {
		t.Fatal("same seed diverged")
	}
}

// A saved game must continue exactly like one that was never interrupted.
func TestSaveRestoreIsInvisible(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for seed := range uint64(50) {
		live := New(seed)
		for range 300 {
			live.Apply(all[r.IntN(len(all))])
			b, err := json.Marshal(live)
			if err != nil {
				t.Fatal(err)
			}
			var saved Game
			if err := json.Unmarshal(b, &saved); err != nil {
				t.Fatal(err)
			}
			if err := saved.Restore(); err != nil {
				t.Fatal(err)
			}
			next := all[r.IntN(len(all))]
			live.Apply(next)
			saved.Apply(next)
			got, _ := json.Marshal(&saved)
			want, _ := json.Marshal(live)
			if string(got) != string(want) {
				t.Fatalf("seed %d diverged after restore", seed)
			}
		}
	}
}

func TestRestoreRejectsBadSaves(t *testing.T) {
	for name, g := range map[string]*Game{
		"empty":    {},
		"bad next": {Drawn: 2, Next: 99, Current: Piece{Offs: make([]Vec, 4)}},
		"outside":  {Drawn: 2, Current: Piece{Pos: Vec{X: 40}, Offs: make([]Vec, 4)}},
	} {
		if g.Restore() == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

func TestPieceNeverOverlapsOrEscapes(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	g := New(9)
	for range 20000 {
		g.Apply(all[r.IntN(len(all))])
		if g.Over {
			g = New(r.Uint64())
			continue
		}
		if !g.fits(g.Current) {
			t.Fatalf("piece in an illegal position: %+v", g.Current)
		}
	}
}

func TestLayerClears(t *testing.T) {
	g := New(1)
	for z := range Depth {
		for x := range Width {
			g.Well[0][z][x] = 1
		}
	}
	g.Well[1][0][0] = 5
	if n := g.clearLayers(); n != 1 {
		t.Fatalf("cleared %d layers, want 1", n)
	}
	if g.Well[0][0][0] != 5 || g.Well[1][0][0] != 0 {
		t.Fatal("cubes above the cleared layer did not fall")
	}
}

func TestLockScoresAndLevels(t *testing.T) {
	g := New(1)
	g.Layers = layersPerLevel - 1
	for z := range Depth {
		for x := range Width {
			g.Well[0][z][x] = 1
		}
	}
	for x := range 4 {
		g.Well[0][0][x] = 0
	}
	g.Current = Piece{Kind: 0, Pos: Vec{1, 0, 0}, Offs: shapes[0]}
	g.Apply(Tick)
	if g.Score != 100 || g.Level() != 2 || len(g.Cells()) != 0 {
		t.Fatalf("score=%d level=%d cells=%d", g.Score, g.Level(), len(g.Cells()))
	}
}

func TestStackingEndsTheGame(t *testing.T) {
	g := New(2)
	for range 200 {
		g.Apply(Drop)
	}
	if !g.Over {
		t.Fatal("game should be over")
	}
	before := g.Score
	g.Apply(Drop)
	if g.Score != before {
		t.Fatal("a finished game must not change")
	}
}

func TestUnknownAction(t *testing.T) {
	if err := New(1).Apply("fly"); !errors.Is(err, ErrUnknownAction) {
		t.Fatalf("got %v", err)
	}
}
