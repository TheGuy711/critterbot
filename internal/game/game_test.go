package game

import (
	"context"
	"errors"
	"math"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

var ctx = context.Background()

// newGame returns a game with a controllable clock and dice. Every roll
// returns *roll.
func newGame(t *testing.T) (g *Game, clock *time.Time, roll *float64) {
	t.Helper()
	g, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { g.Close() })
	now, r := time.UnixMilli(1_800_000_000_000), 0.0
	g.now = func() time.Time { return now }
	g.rand = func() float64 { return r }
	return g, &now, &r
}

func explore(t *testing.T, g *Game, guild, user string) Encounter {
	t.Helper()
	e, err := g.Explore(ctx, guild, user)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func catch(t *testing.T, g *Game, guild, user string, id int64) CatchResult {
	t.Helper()
	r, err := g.Catch(ctx, guild, user, id)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestSpeciesData(t *testing.T) {
	if len(speciesByID) != len(AllSpecies) {
		t.Fatal("two species share an ID")
	}
	perRarity := map[Rarity]int{}
	for _, s := range AllSpecies {
		if s.ID == "" || s.Name == "" || s.Emoji == "" || s.Element == "" || s.Blurb == "" {
			t.Errorf("%+v has an empty field", s)
		}
		perRarity[s.Rarity]++
	}
	total := 0.0
	for r, info := range rarities {
		total += info.weight
		if perRarity[r] == 0 {
			t.Errorf("no %s species", r)
		}
	}
	if math.Abs(total-1) > 1e-9 {
		t.Errorf("rarity weights add up to %v, want 1", total)
	}
}

func TestPickSpeciesFollowsTheWeights(t *testing.T) {
	for roll, want := range map[float64]Rarity{
		0: Common, 0.59: Common, 0.61: Uncommon, 0.86: Uncommon, 0.88: Rare, 0.96: Rare, 0.98: Legendary, 0.9999: Legendary,
	} {
		if got := pickSpecies(func() float64 { return roll }).Rarity; got != want {
			t.Errorf("roll %v gave %s, want %s", roll, got, want)
		}
	}
}

func TestExploreCooldown(t *testing.T) {
	g, clock, _ := newGame(t)
	explore(t, g, "server", "ann")

	*clock = clock.Add(10 * time.Second)
	var cooldown *CooldownError
	if _, err := g.Explore(ctx, "server", "ann"); !errors.As(err, &cooldown) || cooldown.Remaining != ExploreCooldown-10*time.Second {
		t.Fatalf("err = %v, want a cooldown", err)
	}
	explore(t, g, "server", "bob") // cooldowns are per player
	explore(t, g, "other", "ann")  // and per server

	*clock = clock.Add(ExploreCooldown)
	explore(t, g, "server", "ann")
}

func TestCatchGoesToTheCollection(t *testing.T) {
	g, clock, _ := newGame(t)
	e := explore(t, g, "server", "ann")
	r := catch(t, g, "server", "bob", e.ID) // anyone can catch it
	if r.Outcome != Caught || r.CaughtBy != "bob" || !r.NewSpecies {
		t.Fatalf("first catch = %+v", r)
	}
	if r := catch(t, g, "server", "ann", e.ID); r.Outcome != Taken || r.CaughtBy != "bob" {
		t.Fatalf("catching a taken creature = %+v", r)
	}

	*clock = clock.Add(ExploreCooldown)
	if r := catch(t, g, "server", "bob", explore(t, g, "server", "ann").ID); r.Outcome != Caught || r.NewSpecies {
		t.Fatalf("second of the same species = %+v", r)
	}

	list, err := g.Collection(ctx, "server", "bob")
	if err != nil || len(list) != 1 || list[0].Count != 2 || list[0].Species.ID != e.Species.ID {
		t.Fatalf("collection = %+v, %v", list, err)
	}
	for _, who := range [][2]string{{"server", "ann"}, {"other", "bob"}} {
		if list, _ := g.Collection(ctx, who[0], who[1]); len(list) != 0 {
			t.Errorf("%v has %+v, want nothing", who, list)
		}
	}
}

func TestMissesRunOut(t *testing.T) {
	g, _, roll := newGame(t)
	e := explore(t, g, "server", "ann")
	*roll = 0.999
	for left := MaxAttempts - 1; left >= 0; left-- {
		if r := catch(t, g, "server", "ann", e.ID); r.Outcome != Missed || r.AttemptsLeft != left {
			t.Fatalf("got %+v, want a miss with %d left", r, left)
		}
	}
	*roll = 0
	if r := catch(t, g, "server", "ann", e.ID); r.Outcome != NoAttempts {
		t.Fatalf("extra attempt = %+v", r)
	}
	if r := catch(t, g, "server", "bob", e.ID); r.Outcome != Caught {
		t.Fatalf("bob has his own attempts, got %+v", r)
	}
}

func TestCreaturesFlee(t *testing.T) {
	g, clock, _ := newGame(t)
	e := explore(t, g, "server", "ann")
	*clock = clock.Add(EncounterLength)
	if r := catch(t, g, "server", "ann", e.ID); r.Outcome != Fled {
		t.Fatalf("late catch = %+v", r)
	}
}

func TestEncountersStayInTheirServer(t *testing.T) {
	g, _, _ := newGame(t)
	e := explore(t, g, "server", "ann")
	if _, err := g.Catch(ctx, "other", "ann", e.ID); !errors.Is(err, ErrNoEncounter) {
		t.Fatalf("err = %v, want ErrNoEncounter", err)
	}
}

func TestOnlyOnePlayerCatchesIt(t *testing.T) {
	g, _, _ := newGame(t)
	e := explore(t, g, "server", "ann")
	var wg sync.WaitGroup
	outcomes := make([]Outcome, 20)
	for i := range outcomes {
		wg.Go(func() {
			r, err := g.Catch(ctx, "server", string(rune('a'+i)), e.ID)
			if err != nil {
				t.Error(err)
			}
			outcomes[i] = r.Outcome
		})
	}
	wg.Wait()
	caught := 0
	for _, o := range outcomes {
		if o == Caught {
			caught++
		}
	}
	if caught != 1 {
		t.Fatalf("%d players caught the same creature", caught)
	}
}

func TestSecondCopyIsRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "save.db")
	first, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if second, err := Open(path); !errors.Is(err, ErrInUse) {
		if err == nil {
			second.Close()
		}
		t.Fatalf("second copy: err = %v, want ErrInUse", err)
	}
	explore(t, first, "server", "ann") // the first copy is unaffected
	first.Close()
	again, err := Open(path)
	if err != nil {
		t.Fatalf("after the first copy closed: %v", err)
	}
	again.Close()
}

func TestProgressSurvivesARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "save.db")
	g, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	g.rand = func() float64 { return 0 }
	catch(t, g, "server", "ann", explore(t, g, "server", "ann").ID)
	g.Close()

	g, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	if list, err := g.Collection(ctx, "server", "ann"); err != nil || len(list) != 1 {
		t.Fatalf("after restart: %+v, %v", list, err)
	}
}
