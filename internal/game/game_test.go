package game

import (
	"context"
	"database/sql"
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
	bob    = "bob"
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

// change edits a player directly.
func change(t *testing.T, g *Game, user string, fn func(*Angler)) {
	t.Helper()
	if _, err := g.inTx(ctx, server, user, func(_ *sql.Tx, a *Angler) error { fn(a); return nil }); err != nil {
		t.Fatal(err)
	}
}

func give(t *testing.T, g *Game, user string, coins int) {
	t.Helper()
	// Already having Money Bags keeps its reward out of the sums.
	change(t, g, user, func(a *Angler) { a.Badges = append(a.Badges, BigMoney); a.Coins = coins })
}

func buy(t *testing.T, g *Game, user, id string) Angler {
	t.Helper()
	_, a, err := g.Buy(ctx, server, user, id)
	if err != nil {
		t.Fatalf("buy %s: %v", id, err)
	}
	return a
}

func TestCatalog(t *testing.T) {
	if len(speciesByID) != len(AllSpecies) {
		t.Error("two species share an ID")
	}
	type pool struct {
		spot   int
		rarity Rarity
	}
	pools := map[pool]int{}
	for _, s := range AllSpecies {
		if s.ID == "" || s.Name == "" || s.Emoji == "" || s.Blurb == "" || s.Value < 1 || s.Grams < 1 {
			t.Errorf("%+v has an empty field", s)
		}
		pools[pool{s.Spot, s.Rarity}]++
	}
	if len(pools) != len(Spots)*len(baseWeights) {
		t.Error("a spot is missing a rarity")
	}
	for i := 1; i < len(Rods); i++ {
		a, b := Rods[i-1], Rods[i]
		if b.Price <= a.Price || b.Catch <= a.Catch || b.Luck <= a.Luck || b.Catch > MaxCatch {
			t.Errorf("%s isn't a proper step up from %s", b.Name, a.Name)
		}
	}
	ids := map[string]bool{}
	for _, a := range Achievements {
		if ids[a.ID] || a.Name == "" || a.Emoji == "" || a.Blurb == "" || a.Coins < 1 {
			t.Errorf("bad achievement %+v", a)
		}
		ids[a.ID] = true
	}
	ids = map[string]bool{}
	for _, o := range Oddities {
		if ids[o.ID] || o.Name == "" || o.Emoji == "" || o.Blurb == "" {
			t.Errorf("bad oddity %+v", o)
		}
		ids[o.ID] = true
	}
	if !ids[Bottle] {
		t.Error("the bottle is missing")
	}
}

func TestLuckMakesGoodFishLikelier(t *testing.T) {
	before := Odds(1)
	for _, luck := range []float64{1.25, 2, 4.5, 9, 22} {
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
	if n := angler(t, g, ann).Casts; n != 1 {
		t.Errorf("counted %d casts, want 1: waiting isn't casting", n)
	}
	cast(t, g, bob) // waits are per player
	*clock = clock.Add(CastWait)
	cast(t, g, ann)
}

func TestCatchSellAndRemember(t *testing.T) {
	g, clock, roll := newGame(t)
	first := cast(t, g, ann)
	if len(first.Fish) != 1 || !first.NewSpecies || first.NewRecord || !first.Angler.Has(FirstFish) {
		t.Fatalf("first cast = %+v", first)
	}
	*clock = clock.Add(CastWait)
	// Same species (the first in its rarity), but bigger.
	*roll = 0.15
	if r := cast(t, g, ann); r.NewSpecies || !r.NewRecord || len(r.Angler.Unlocked) != 0 {
		t.Fatalf("bigger fish = %+v", r)
	}
	*clock = clock.Add(CastWait)
	*roll = 0.99
	if r := cast(t, g, ann); len(r.Fish) != 0 || r.Oddity != nil {
		t.Fatalf("a bad roll caught %+v", r)
	}

	bucket, err := g.Bucket(ctx, server, ann)
	if err != nil || len(bucket) != 1 || bucket[0].Count != 2 {
		t.Fatalf("bucket = %+v, %v", bucket, err)
	}
	before := angler(t, g, ann).Coins
	if s, err := g.Sell(ctx, server, ann, "island-turtle"); err != nil || s.Count != 0 || s.Angler.Coins != before {
		t.Fatalf("selling fish she doesn't have = %+v, %v", s, err)
	}
	s, err := g.Sell(ctx, server, ann, "")
	if err != nil || s.Count != 2 || s.Coins != bucket[0].Value || s.Angler.Coins != before+s.Coins {
		t.Fatalf("sale = %+v, %v", s, err)
	}
	if again, _ := g.Sell(ctx, server, ann, ""); again.Count != 0 || again.Angler.Coins != s.Angler.Coins {
		t.Fatalf("sold the same fish twice: %+v", again)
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
	if _, _, err := g.Buy(ctx, server, ann, RodID(1)); !errors.As(err, &poor) || poor.Missing != 1 {
		t.Fatalf("err = %v, want 1 coin short", err)
	}
	give(t, g, ann, Rods[2].Price+5)
	if a := buy(t, g, ann, RodID(2)); a.Rod != 2 || a.Coins != 5 { // skipping a rod is fine
		t.Fatalf("after buying = %+v", a)
	}
	for _, i := range []int{0, 1, 2} {
		if _, _, err := g.Buy(ctx, server, ann, RodID(i)); !errors.Is(err, ErrOwned) {
			t.Errorf("buying rod %d again: %v", i, err)
		}
	}
	for _, id := range []string{"rod-99", "rod--1", "rod-x", "yacht", ""} {
		if _, _, err := g.Buy(ctx, server, ann, id); !errors.Is(err, ErrNoSuchItem) {
			t.Errorf("buying %q: %v", id, err)
		}
	}
	if a := angler(t, g, ann); a.Coins != 5 {
		t.Errorf("failed purchases cost coins: %+v", a)
	}
}

func TestBetterRodsAndFoodCatchMore(t *testing.T) {
	g, _, roll := newGame(t)
	*roll = 0.55 // too high for a Twig Rod
	if r := cast(t, g, ann); len(r.Fish) != 0 {
		t.Fatal("the Twig Rod caught it")
	}
	for user, item := range map[string]string{"with a better rod": RodID(1), "with food": FishFood} {
		give(t, g, user, 1000)
		buy(t, g, user, item)
		if r := cast(t, g, user); len(r.Fish) != 1 {
			t.Errorf("%s: missed it", user)
		}
	}
}

func TestEveryItemWorks(t *testing.T) {
	g, _, _ := newGame(t)
	for _, item := range Items {
		give(t, g, item.ID, item.Price)
		before := angler(t, g, item.ID)
		after := buy(t, g, item.ID, item.ID)
		if after.Coins != 0 {
			t.Errorf("%s: %d coins left", item.Name, after.Coins)
		}
		if after.Owns(item.ID) != (item.Casts == 0) {
			t.Errorf("%s: Owns = %v", item.Name, after.Owns(item.ID))
		}
		if item.Casts > 0 && after.BaitCasts+after.ReelCasts+after.Food != before.BaitCasts+before.ReelCasts+before.Food+item.Casts {
			t.Errorf("%s: gave no casts", item.Name)
		}
		give(t, g, item.ID, item.Price)
		_, _, err := g.Buy(ctx, server, item.ID, item.ID)
		if item.Casts > 0 && err != nil || item.Casts == 0 && !errors.Is(err, ErrOwned) {
			t.Errorf("%s a second time: %v", item.Name, err)
		}
	}
}

func TestBoostsAreUsedUp(t *testing.T) {
	g, clock, _ := newGame(t)
	change(t, g, ann, func(a *Angler) {
		a.BaitCasts, a.ReelCasts, a.Food, a.DoubleHook, a.Hat = 2, 1, 1, true, true
	})
	if luck := angler(t, g, ann).Luck(); luck != BaitLuck*HatLuck {
		t.Errorf("luck = %v", luck)
	}
	r := cast(t, g, ann)
	if a := r.Angler; len(r.Fish) != 2 || a.BaitCasts != 1 || a.ReelCasts != 0 || a.Food != 0 {
		t.Fatalf("cast = %+v", r)
	}
	*clock = clock.Add(FastCastWait)
	cast(t, g, ann)
	*clock = clock.Add(FastCastWait)
	if _, err := g.Cast(ctx, server, ann); err == nil {
		t.Error("the Quick Reel didn't run out")
	}
}

func TestPets(t *testing.T) {
	g, clock, roll := newGame(t)
	change(t, g, ann, func(a *Angler) { a.Cat, a.Duck = true, true })
	r := cast(t, g, ann)
	if !r.CatAte || r.DuckCoins != 5 || !r.Angler.Has(CatTax) {
		t.Fatalf("cast = %+v", r)
	}
	if bucket, _ := g.Bucket(ctx, server, ann); len(bucket) != 0 {
		t.Error("the eaten fish is still in the bucket")
	}
	// Higher than the rod's chance, then low enough for the cat.
	*clock = clock.Add(CastWait)
	*roll = 0.5
	rolls := []float64{0.5, 0.9, 0.1} // duck, catch, cat
	g.rand = func() float64 {
		if len(rolls) == 0 {
			return *roll
		}
		n := rolls[0]
		rolls = rolls[1:]
		return n
	}
	if r := cast(t, g, ann); !r.CatSaved || r.CatAte || len(r.Fish) != 1 {
		t.Fatalf("cat save = %+v", r)
	}
}

func TestRockHatches(t *testing.T) {
	g, clock, _ := newGame(t)
	give(t, g, ann, 500)
	buy(t, g, ann, Rock)
	for n := 1; n <= RockCasts; n++ {
		if r := cast(t, g, ann); r.Hatched != (n == RockCasts) {
			t.Fatalf("cast %d: hatched = %v", n, r.Hatched)
		}
		*clock = clock.Add(CastWait)
	}
	if a := angler(t, g, ann); !a.Dragon || !a.Has(Hatched) || !a.Owns(Rock) || a.Luck() != DragonLuck {
		t.Fatalf("after hatching = %+v", a)
	}
}

func TestSpecialCasts(t *testing.T) {
	g, clock, _ := newGame(t)
	change(t, g, ann, func(a *Angler) { a.Casts = 99 })
	if r := cast(t, g, ann); !r.Angler.Has(HundredCasts) {
		t.Error("no badge for 100 casts")
	}
	*clock = clock.Add(CastWait)
	change(t, g, ann, func(a *Angler) { a.Casts = NotFoundCast - 1 })
	if r := cast(t, g, ann); !r.NotFound || len(r.Fish) != 0 || !r.Angler.Has(NotFound) {
		t.Errorf("cast 404 = %+v", r)
	}
}

func TestOddities(t *testing.T) {
	g, clock, _ := newGame(t)
	for i, want := range Oddities {
		// A miss, then an oddity, then which one.
		rolls := []float64{0.99, 0, (float64(i) + 0.5) / float64(len(Oddities))}
		g.rand = func() float64 { n := rolls[0]; rolls = rolls[1:]; return n }
		before := angler(t, g, ann).Coins
		r := cast(t, g, ann)
		if r.Oddity == nil || r.Oddity.ID != want.ID || r.Angler.Has(LitterPicker) != (i == len(Oddities)-1) {
			t.Fatalf("oddity %d = %+v", i, r)
		}
		if i < len(Oddities)-1 && r.Angler.Coins != before+want.Coins {
			t.Errorf("%s paid %d", want.Name, r.Angler.Coins-before)
		}
		*clock = clock.Add(CastWait)
	}
}

func TestTravel(t *testing.T) {
	g, _, _ := newGame(t)
	var poor *TooPoorError
	if _, _, err := g.Travel(ctx, server, ann, Reef); !errors.As(err, &poor) {
		t.Fatalf("travelling without coins: %v", err)
	}
	total := 0
	for _, s := range Spots {
		total += s.Price
	}
	give(t, g, ann, total)
	for i := 1; i < len(Spots); i++ {
		if unlocked, a, err := g.Travel(ctx, server, ann, i); err != nil || !unlocked || a.Spot != i {
			t.Fatalf("spot %d: %v %+v %v", i, unlocked, a, err)
		}
	}
	a := angler(t, g, ann)
	if !a.Has(Traveler) {
		t.Error("no badge for unlocking everything")
	}
	if r := cast(t, g, ann); r.Fish[0].Species.Spot != Moon {
		t.Errorf("caught %s on the Moon", r.Fish[0].Species.Name)
	}
	if unlocked, b, err := g.Travel(ctx, server, ann, Pond); err != nil || unlocked || b.Spot != Pond {
		t.Errorf("going home: %v %+v %v", unlocked, b, err)
	}
	for _, i := range []int{-1, len(Spots)} {
		if _, _, err := g.Travel(ctx, server, ann, i); !errors.Is(err, ErrNoSuchItem) {
			t.Errorf("spot %d: %v", i, err)
		}
	}
}

func TestDailyStreak(t *testing.T) {
	g, clock, _ := newGame(t)
	for day := 1; day <= 8; day++ {
		coins, a, err := g.Daily(ctx, server, ann)
		if err != nil || a.Streak != day || coins != 100+50*min(day, 7) || a.Has(WeekStreak) != (day >= 7) {
			t.Fatalf("day %d: %d coins, %+v, %v", day, coins, a, err)
		}
		if _, _, err := g.Daily(ctx, server, ann); !errors.Is(err, ErrClaimed) {
			t.Fatalf("day %d again: %v", day, err)
		}
		*clock = clock.Add(24 * time.Hour)
	}
	*clock = clock.Add(24 * time.Hour)
	if _, a, _ := g.Daily(ctx, server, ann); a.Streak != 1 {
		t.Errorf("streak after a missed day = %d", a.Streak)
	}
}

func TestQuest(t *testing.T) {
	g, clock, _ := newGame(t)
	for kind := range Quests {
		a := Angler{Extra: Extra{Quest: QuestState{Kind: kind}}}
		a.questProgress((kind+1)%len(Quests), 1000)
		if a.Quest.Progress != 0 {
			t.Errorf("quest %d counted something else", kind)
		}
		a.questProgress(kind, Quests[kind].Goal-1)
		if a.Quest.Done() || a.Coins != 0 {
			t.Errorf("quest %d paid early", kind)
		}
		a.questProgress(kind, 5)
		a.questProgress(kind, 5)
		if !a.Quest.Done() || a.Coins != a.QuestCoins() {
			t.Errorf("quest %d paid %d, want %d once", kind, a.Coins, a.QuestCoins())
		}
	}

	// Real casts count, progress is saved, and a new day starts over.
	change(t, g, ann, func(a *Angler) { a.Quest.Kind = questCatch })
	cast(t, g, ann)
	if q := angler(t, g, ann).Quest; q.Kind != questCatch || q.Progress != 1 {
		t.Errorf("after a catch: %+v", q)
	}
	*clock = clock.Add(24 * time.Hour)
	if q := angler(t, g, ann).Quest; q.Progress != 0 || q.Day != dayNumber(*clock) {
		t.Errorf("the next day: %+v", q)
	}
}

func TestGift(t *testing.T) {
	g, _, _ := newGame(t)
	give(t, g, ann, 200)
	var poor *TooPoorError
	if _, err := g.Gift(ctx, server, ann, bob, 201); !errors.As(err, &poor) {
		t.Errorf("giving too much: %v", err)
	}
	for _, n := range []int{0, -50} {
		if _, err := g.Gift(ctx, server, ann, bob, n); !errors.Is(err, ErrBadGift) {
			t.Errorf("giving %d: %v", n, err)
		}
	}
	if _, err := g.Gift(ctx, server, ann, ann, 10); !errors.Is(err, ErrBadGift) {
		t.Errorf("giving to herself: %v", err)
	}
	a, err := g.Gift(ctx, server, ann, bob, 50)
	if err != nil || a.Coins != 150 || angler(t, g, bob).Coins != 50 {
		t.Fatalf("after a gift: ann %d, bob %d, %v", a.Coins, angler(t, g, bob).Coins, err)
	}
}

func TestLeaderboards(t *testing.T) {
	g, _, _ := newGame(t)
	give(t, g, bob, 500)
	give(t, g, ann, 900)
	cast(t, g, bob)
	rich, err := g.Richest(ctx, server)
	if err != nil || len(rich) != 2 || rich[0].UserID != ann {
		t.Errorf("richest = %+v, %v", rich, err)
	}
	most, err := g.MostCaught(ctx, server)
	if err != nil || len(most) != 1 || most[0] != (Rank{bob, 1}) {
		t.Errorf("most caught = %+v, %v", most, err)
	}
	if other, _ := g.Richest(ctx, "other server"); len(other) != 0 {
		t.Errorf("other server = %+v", other)
	}
}

func TestDoubleClicksCantSpendTwice(t *testing.T) {
	g, _, _ := newGame(t)
	give(t, g, ann, 3*Items[0].Price)
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			var poor *TooPoorError
			if _, _, err := g.Buy(ctx, server, ann, LuckyBait); err != nil && !errors.As(err, &poor) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if a := angler(t, g, ann); a.Coins != 0 || a.BaitCasts != 3*Items[0].Casts {
		t.Fatalf("after 20 clicks with coins for 3 = %+v", a)
	}
}

// Logs what each rod and spot earns, and fails if an upgrade isn't one.
func TestEconomy(t *testing.T) {
	dice := rand.New(rand.NewPCG(1, 2))
	perCast := func(rod Rod, luck float64, spot int) float64 {
		const casts = 200_000
		total := 0
		for range casts {
			if dice.Float64() < rod.Catch {
				total += pickSpecies(dice.Float64, luck, spot).Value
			}
		}
		return float64(total) / casts
	}
	last := 0.0
	for _, rod := range Rods {
		plain, baited := perCast(rod, rod.Luck, Pond), perCast(rod, rod.Luck*BaitLuck, Pond)
		t.Logf("%-14s %6.1f coins a cast, %6.1f with bait", rod.Name, plain, baited)
		if plain <= last {
			t.Errorf("%s earns no more than the rod before it", rod.Name)
		}
		if gain := (baited - plain) * float64(Items[0].Casts); gain < float64(Items[0].Price) {
			t.Errorf("with the %s, bait returns only %.0f for %d coins", rod.Name, gain, Items[0].Price)
		}
		last = plain
	}
	last = 0
	for i, spot := range Spots {
		n := perCast(Rods[3], Rods[3].Luck, i)
		t.Logf("%-16s %6.1f coins a cast with a %s", spot.Name, n, Rods[3].Name)
		if n < 1.5*last {
			t.Errorf("%s is hardly better than the spot before it", spot.Name)
		}
		last = n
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
	give(t, g, ann, 5000)
	buy(t, g, ann, RodID(1))
	buy(t, g, ann, RubberDuck)
	g.Close()

	g, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	if a := angler(t, g, ann); a.Rod != 1 || !a.Duck || a.Coins != 5000-Rods[1].Price-1000 {
		t.Fatalf("after restart: %+v", a)
	}
}

func TestOldSaveFileIsUpgraded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "save.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	// The table as the first fishing version made it.
	if _, err := db.Exec(`
		CREATE TABLE anglers (
			guild_id TEXT NOT NULL, user_id TEXT NOT NULL,
			coins INTEGER NOT NULL CHECK (coins >= 0), rod INTEGER NOT NULL,
			bait_casts INTEGER NOT NULL, reel_casts INTEGER NOT NULL,
			double_hook INTEGER NOT NULL, next_cast INTEGER NOT NULL,
			PRIMARY KEY (guild_id, user_id));
		INSERT INTO anglers VALUES ('server', 'ann', 321, 2, 4, 5, 1, 0)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	for range 2 { // upgrading happens once; opening again is fine
		g, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		if a := angler(t, g, ann); a.Coins != 321 || a.Rod != 2 || a.BaitCasts != 4 || a.ReelCasts != 5 || !a.DoubleHook || a.Spot != Pond {
			t.Errorf("upgraded player = %+v", a)
		}
		g.Close()
	}
}
