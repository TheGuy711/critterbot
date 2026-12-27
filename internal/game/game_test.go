package game

import (
	"context"
	"errors"
	"math"
	"math/rand/v2"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

var ctx = context.Background()

const (
	server = "server"
	ann    = "ann"
)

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

func cast(t *testing.T, g *Game, user string) CastResult {
	t.Helper()
	r, err := g.Cast(ctx, server, user)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func angler(t *testing.T, g *Game, user string) Angler {
	t.Helper()
	a, err := g.Angler(ctx, server, user)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func give(t *testing.T, g *Game, user string, coins int) {
	t.Helper()
	if _, err := g.db.Exec(`
		INSERT INTO anglers VALUES (?, ?, ?, 0, 0, 0, 0, 0)
		ON CONFLICT DO UPDATE SET coins = excluded.coins`, server, user, coins); err != nil {
		t.Fatal(err)
	}
}

func buy(t *testing.T, g *Game, user, id string) {
	t.Helper()
	if _, err := g.Buy(ctx, server, user, id); err != nil {
		t.Fatalf("buy %s: %v", id, err)
	}
}

func TestCatalog(t *testing.T) {
	if len(speciesByID) != len(AllSpecies) {
		t.Error("two species share an ID")
	}
	if len(AllSpecies) > 25 {
		t.Error("Discord allows 25 choices in /sell")
	}
	perRarity := map[Rarity]int{}
	for _, s := range AllSpecies {
		if s.ID == "" || s.Name == "" || s.Emoji == "" || s.Blurb == "" || s.Value < 1 || s.Grams < 1 {
			t.Errorf("%+v has an empty field", s)
		}
		perRarity[s.Rarity]++
	}
	if len(perRarity) != len(baseWeights) {
		t.Error("a rarity has no species")
	}
	for i := 1; i < len(Rods); i++ {
		a, b := Rods[i-1], Rods[i]
		if b.Price <= a.Price || b.Catch <= a.Catch || b.Luck <= a.Luck || b.Catch > 1 {
			t.Errorf("%s isn't a proper step up from %s", b.Name, a.Name)
		}
	}
}

func TestLuckMakesGoodFishLikelier(t *testing.T) {
	before := Odds(1)
	for _, luck := range []float64{1.25, 2, 4.5, 9} {
		odds, sum := Odds(luck), 0.0
		for _, o := range odds {
			sum += o
		}
		if math.Abs(sum-1) > 1e-9 {
			t.Errorf("luck %v: odds add up to %v", luck, sum)
		}
		if odds[Legendary] <= before[Legendary] || odds[Rare] <= before[Rare] || odds[Common] >= before[Common] {
			t.Errorf("luck %v gives %v, no better than %v", luck, odds, before)
		}
		before = odds
	}
}

func TestCastWaits(t *testing.T) {
	g, clock, _ := newGame(t)
	cast(t, g, ann)
	*clock = clock.Add(5 * time.Second)
	var cooldown *CooldownError
	if _, err := g.Cast(ctx, server, ann); !errors.As(err, &cooldown) || cooldown.Remaining != CastWait-5*time.Second {
		t.Fatalf("err = %v, want a cooldown", err)
	}
	cast(t, g, "bob") // waits are per player
	*clock = clock.Add(CastWait)
	cast(t, g, ann)
}

func TestCatchSellAndRemember(t *testing.T) {
	g, clock, roll := newGame(t)
	first := cast(t, g, ann)
	if len(first.Fish) != 1 || !first.NewSpecies || first.NewRecord {
		t.Fatalf("first cast = %+v", first)
	}
	*clock = clock.Add(CastWait)
	// Same species (the first in its rarity), but bigger.
	*roll = 0.15
	if r := cast(t, g, ann); r.NewSpecies || !r.NewRecord {
		t.Fatalf("bigger fish = %+v", r)
	}
	*clock = clock.Add(CastWait)
	*roll = 0.99
	if r := cast(t, g, ann); len(r.Fish) != 0 {
		t.Fatalf("a bad roll caught %+v", r.Fish)
	}

	bucket, err := g.Bucket(ctx, server, ann)
	if err != nil || len(bucket) != 1 || bucket[0].Count != 2 {
		t.Fatalf("bucket = %+v, %v", bucket, err)
	}
	if s, err := g.Sell(ctx, server, ann, "island-turtle"); err != nil || s.Count != 0 || s.Balance != 0 {
		t.Fatalf("selling fish she doesn't have = %+v, %v", s, err)
	}
	s, err := g.Sell(ctx, server, ann, "")
	if err != nil || s.Count != 2 || s.Coins != bucket[0].Value || s.Balance != s.Coins {
		t.Fatalf("sale = %+v, %v", s, err)
	}
	if s, _ := g.Sell(ctx, server, ann, ""); s.Count != 0 || s.Balance != angler(t, g, ann).Coins {
		t.Fatalf("sold the same fish twice: %+v", s)
	}
	if dex, _ := g.Fishdex(ctx, server, ann); len(dex) != 1 || dex[0].Caught != 2 {
		t.Fatalf("fishdex after selling = %+v", dex)
	}
	if a, _ := g.Angler(ctx, "other server", ann); a.Coins != 0 {
		t.Fatal("coins leaked into another server")
	}
}

func TestBuyRods(t *testing.T) {
	g, _, _ := newGame(t)
	give(t, g, ann, Rods[1].Price-1)
	var poor *TooPoorError
	if _, err := g.Buy(ctx, server, ann, RodID(1)); !errors.As(err, &poor) || poor.Missing != 1 {
		t.Fatalf("err = %v, want 1 coin short", err)
	}
	give(t, g, ann, Rods[2].Price+5)
	buy(t, g, ann, RodID(2)) // skipping a rod is fine
	if a := angler(t, g, ann); a.Rod != 2 || a.Coins != 5 {
		t.Fatalf("after buying = %+v", a)
	}
	for _, i := range []int{0, 1, 2} {
		if _, err := g.Buy(ctx, server, ann, RodID(i)); !errors.Is(err, ErrOwned) {
			t.Errorf("buying rod %d again: %v", i, err)
		}
	}
	for _, id := range []string{"rod-99", "rod--1", "rod-x", "yacht", ""} {
		if _, err := g.Buy(ctx, server, ann, id); !errors.Is(err, ErrNoSuchItem) {
			t.Errorf("buying %q: %v", id, err)
		}
	}
	if a := angler(t, g, ann); a.Coins != 5 {
		t.Errorf("failed purchases cost coins: %+v", a)
	}
}

func TestBetterRodsCatchMore(t *testing.T) {
	g, _, roll := newGame(t)
	*roll = 0.55 // too high for a Twig Rod, fine for a Bamboo Rod
	if r := cast(t, g, ann); len(r.Fish) != 0 {
		t.Fatal("the Twig Rod caught it")
	}
	give(t, g, "bob", Rods[1].Price)
	buy(t, g, "bob", RodID(1))
	if r := cast(t, g, "bob"); len(r.Fish) != 1 {
		t.Fatal("the Bamboo Rod missed it")
	}
}

func TestItems(t *testing.T) {
	g, clock, _ := newGame(t)
	give(t, g, ann, 10_000)
	for _, item := range Items {
		buy(t, g, ann, item.ID)
	}
	buy(t, g, ann, LuckyBait) // stacks
	if _, err := g.Buy(ctx, server, ann, DoubleHook); !errors.Is(err, ErrOwned) {
		t.Fatalf("second Double Hook: %v", err)
	}
	a := angler(t, g, ann)
	if a.BaitCasts != 20 || a.ReelCasts != 20 || !a.DoubleHook || a.Luck() != BaitLuck {
		t.Fatalf("after shopping = %+v", a)
	}
	r := cast(t, g, ann)
	if len(r.Fish) != 2 || r.Angler.BaitCasts != 19 || r.Angler.ReelCasts != 19 {
		t.Fatalf("cast with everything = %+v", r)
	}
	*clock = clock.Add(FastCastWait)
	cast(t, g, ann)
}

func TestDoubleClicksCantSpendTwice(t *testing.T) {
	g, _, _ := newGame(t)
	give(t, g, ann, 3*Items[0].Price)
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			var poor *TooPoorError
			if _, err := g.Buy(ctx, server, ann, LuckyBait); err != nil && !errors.As(err, &poor) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if a := angler(t, g, ann); a.Coins != 0 || a.BaitCasts != 3*Items[0].Casts {
		t.Fatalf("after 20 clicks with coins for 3 = %+v", a)
	}
}

// Logs what each rod earns, and fails if an upgrade or bait isn't worth it.
func TestEconomy(t *testing.T) {
	dice := rand.New(rand.NewPCG(1, 2))
	perCast := func(rod Rod, luck float64) float64 {
		const casts = 200_000
		total := 0
		for range casts {
			if dice.Float64() < rod.Catch {
				total += pickSpecies(dice.Float64, luck).Value
			}
		}
		return float64(total) / casts
	}
	last := 0.0
	for i, rod := range Rods {
		plain, baited := perCast(rod, rod.Luck), perCast(rod, rod.Luck*BaitLuck)
		toNext := 0
		if i+1 < len(Rods) {
			toNext = int(float64(Rods[i+1].Price) / plain)
		}
		t.Logf("%-14s %5.1f coins a cast, %5.1f with bait; %d casts to afford the next rod", rod.Name, plain, baited, toNext)
		if plain <= last {
			t.Errorf("%s earns no more than the rod before it", rod.Name)
		}
		if gain := (baited - plain) * float64(Items[0].Casts); gain < float64(Items[0].Price) {
			t.Errorf("with the %s, bait returns only %.0f for %d coins", rod.Name, gain, Items[0].Price)
		}
		last = plain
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
	cast(t, first, ann) // the first copy is unaffected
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
	give(t, g, ann, 1000)
	buy(t, g, ann, RodID(1))
	g.Close()

	g, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	if a := angler(t, g, ann); a.Rod != 1 || a.Coins != 1000-Rods[1].Price {
		t.Fatalf("after restart: %+v", a)
	}
}
