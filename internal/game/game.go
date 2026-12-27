// Package game holds the rules: casting for fish, selling them and spending
// the coins. It knows nothing about Discord beyond opaque guild (server) and
// user IDs. Each server is its own world.
package game

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"time"

	"modernc.org/sqlite" // also registers the "sqlite" database driver
	sqlite3 "modernc.org/sqlite/lib"
)

//go:embed schema.sql
var schema string

// Game is safe for concurrent use.
type Game struct {
	db   *sql.DB
	now  func() time.Time
	rand func() float64 // in [0, 1)
}

// ErrInUse means another copy of the bot has the save file open.
var ErrInUse = errors.New("the save file is in use: another copy of the bot is already running")

// Open opens (or creates) the save file at path and locks it until Close.
// Two copies of the bot would both answer every command, so the second one
// gets ErrInUse. The lock goes away by itself if the program crashes.
func Open(path string) (*Game, error) {
	db, err := sql.Open("sqlite", path+"?_pragma=locking_mode(EXCLUSIVE)")
	if err != nil {
		return nil, err
	}
	// One connection means one transaction at a time, so pressing a button
	// twice quickly can't spend the same coins or sell the same fish twice.
	db.SetMaxOpenConns(1)
	// In exclusive mode the lock taken here is kept after the commit.
	if _, err := db.Exec("BEGIN EXCLUSIVE; COMMIT"); err != nil {
		db.Close()
		var sqliteErr *sqlite.Error
		if errors.As(err, &sqliteErr) && sqliteErr.Code()&0xff == sqlite3.SQLITE_BUSY {
			return nil, ErrInUse
		}
		return nil, fmt.Errorf("open save file: %w", err)
	}
	if err := setUp(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("set up database: %w", err)
	}
	return &Game{db: db, now: time.Now, rand: rand.Float64}, nil
}

func setUp(db *sql.DB) error {
	if _, err := db.Exec(schema); err != nil {
		return err
	}
	// Save files from the first fishing version don't have this column.
	var hasExtra bool
	if err := db.QueryRow(`SELECT count(*) > 0 FROM pragma_table_info('anglers') WHERE name = 'extra'`).Scan(&hasExtra); err != nil {
		return err
	}
	if !hasExtra {
		_, err := db.Exec(`ALTER TABLE anglers ADD COLUMN extra TEXT NOT NULL DEFAULT '{}'`)
		return err
	}
	return nil
}

func (g *Game) Close() error { return g.db.Close() }

// CooldownError says how long until the player can cast again.
type CooldownError struct{ Remaining time.Duration }

func (e *CooldownError) Error() string {
	return fmt.Sprintf("can't cast for another %s", e.Remaining)
}

// Fish is one fish a player caught.
type Fish struct {
	Species Species
	Grams   int
	Value   int
}

// CastResult is what came of one cast.
type CastResult struct {
	Fish       []Fish  // empty if it got away; two with a lucky Double Hook
	Oddity     *Oddity // something that isn't a fish
	NewSpecies bool    // the player's first of this species
	NewRecord  bool    // heavier than any of this species they caught before

	DuckCoins int  // the duck found this many
	CatSaved  bool // it got away, but not from the cat
	CatAte    bool // Fish was caught and then eaten
	Hatched   bool // the rock hatched
	NotFound  bool // cast number 404

	Angler Angler // after the cast
}

// Cast casts the player's rod, or returns a *CooldownError.
func (g *Game) Cast(ctx context.Context, guildID, userID string) (CastResult, error) {
	var r CastResult
	a, err := g.inTx(ctx, guildID, userID, func(tx *sql.Tx, a *Angler) error {
		return g.cast(ctx, tx, guildID, userID, a, &r)
	})
	if err != nil {
		return CastResult{}, err
	}
	r.Angler = a
	return r, nil
}

func (g *Game) cast(ctx context.Context, tx *sql.Tx, guildID, userID string, a *Angler, r *CastResult) error {
	now := g.now()
	if now.Before(a.nextCast) {
		return &CooldownError{Remaining: a.nextCast.Sub(now)}
	}
	luck, chance := a.Luck(), a.CatchChance()
	wait := CastWait
	if a.ReelCasts > 0 {
		wait = FastCastWait
		a.ReelCasts--
	}
	a.nextCast = now.Add(wait)
	a.BaitCasts = max(0, a.BaitCasts-1)
	a.Food = max(0, a.Food-1)

	a.Casts++
	a.questProgress(questCast, 1)
	if a.Casts == 100 {
		a.award(HundredCasts)
	}
	if a.RockLeft > 0 {
		a.RockLeft--
		if a.RockLeft == 0 {
			a.Dragon, r.Hatched = true, true
			a.award(Hatched)
		}
	}
	if a.Casts == NotFoundCast {
		r.NotFound = true
		a.award(NotFound)
		return nil
	}
	if a.Duck && g.rand() < DuckOdds {
		r.DuckCoins = 5 + int(g.rand()*21)
		a.Coins += r.DuckCoins
	}

	caught := g.rand() < chance
	if !caught && a.Cat && g.rand() < CatSaveOdds {
		caught, r.CatSaved = true, true
	}
	if !caught {
		if g.rand() < OddityOdds {
			odd := Oddities[int(g.rand()*float64(len(Oddities)))]
			r.Oddity = &odd
			a.Coins += odd.Coins
			if !slices.Contains(a.Oddities, odd.ID) {
				a.Oddities = append(a.Oddities, odd.ID)
			}
			if len(a.Oddities) == len(Oddities) {
				a.award(LitterPicker)
			}
		}
		return nil
	}

	species := pickSpecies(g.rand, luck, a.Spot)
	count := 1
	if a.DoubleHook && g.rand() < DoubleHookOdds {
		count = 2
	}
	r.CatAte = a.Cat && !r.CatSaved && g.rand() < CatEatOdds
	var best sql.NullInt64
	if err := tx.QueryRowContext(ctx,
		`SELECT max(best_grams) FROM fishdex WHERE guild_id = ? AND user_id = ? AND species = ?`,
		guildID, userID, species.ID).Scan(&best); err != nil {
		return err
	}
	heaviest := 0
	for range count {
		// 60% to 140% of the average size, and priced to match.
		size := 0.6 + 0.8*g.rand()
		f := Fish{
			Species: species,
			Grams:   max(1, int(float64(species.Grams)*size)),
			Value:   max(1, int(float64(species.Value)*size+0.5)),
		}
		heaviest = max(heaviest, f.Grams)
		r.Fish = append(r.Fish, f)
		if r.CatAte {
			continue
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO fish (guild_id, user_id, species, grams, value) VALUES (?, ?, ?, ?, ?)`,
			guildID, userID, species.ID, f.Grams, f.Value); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO fishdex (guild_id, user_id, species, caught, best_grams) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (guild_id, user_id, species) DO UPDATE SET
			caught = caught + excluded.caught, best_grams = max(best_grams, excluded.best_grams)`,
		guildID, userID, species.ID, count, heaviest); err != nil {
		return err
	}
	r.NewSpecies = !best.Valid
	r.NewRecord = best.Valid && int64(heaviest) > best.Int64

	a.questProgress(questCatch, count)
	if species.Rarity >= Rare {
		a.questProgress(questRare, count)
	}
	a.award(FirstFish)
	if species.Rarity == Legendary {
		a.award(FirstLegend)
	}
	if r.CatAte {
		a.award(CatTax)
	}
	if r.NewSpecies {
		var found int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM fishdex WHERE guild_id = ? AND user_id = ?`,
			guildID, userID).Scan(&found); err != nil {
			return err
		}
		if found == len(AllSpecies) {
			a.award(FullDex)
		}
	}
	return nil
}

// Sale is the result of selling fish.
type Sale struct {
	Count  int
	Coins  int // Bonus included
	Bonus  int // from the Coin Magnet
	Angler Angler
}

// Sell sells all the player's fish of one species, or everything if speciesID
// is empty.
func (g *Game) Sell(ctx context.Context, guildID, userID, speciesID string) (Sale, error) {
	var s Sale
	a, err := g.inTx(ctx, guildID, userID, func(tx *sql.Tx, a *Angler) error {
		const which = ` FROM fish WHERE guild_id = ?1 AND user_id = ?2 AND (?3 = '' OR species = ?3)`
		if err := tx.QueryRowContext(ctx, `SELECT count(*), coalesce(sum(value), 0)`+which,
			guildID, userID, speciesID).Scan(&s.Count, &s.Coins); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE`+which, guildID, userID, speciesID); err != nil {
			return err
		}
		if a.Magnet {
			s.Bonus = int(float64(s.Coins) * MagnetBonus)
			s.Coins += s.Bonus
		}
		a.Coins += s.Coins
		a.questProgress(questSell, s.Coins)
		return nil
	})
	if err != nil {
		return Sale{}, err
	}
	s.Angler = a
	return s, nil
}

// RodID is the ID to pass to Buy for Rods[i].
func RodID(i int) string { return "rod-" + strconv.Itoa(i) }

var (
	ErrNoSuchItem = errors.New("no such item")
	ErrOwned      = errors.New("already have that or better")
)

// TooPoorError says how many coins are missing.
type TooPoorError struct{ Missing int }

func (e *TooPoorError) Error() string { return fmt.Sprintf("%d coins short", e.Missing) }

func (a *Angler) pay(price int) error {
	if a.Coins < price {
		return &TooPoorError{Missing: price - a.Coins}
	}
	a.Coins -= price
	return nil
}

// Buy buys a rod (see RodID) or an Item and returns its name.
func (g *Game) Buy(ctx context.Context, guildID, userID, id string) (name string, a Angler, err error) {
	a, err = g.inTx(ctx, guildID, userID, func(_ *sql.Tx, a *Angler) error {
		if n, ok := strings.CutPrefix(id, "rod-"); ok {
			i, err := strconv.Atoi(n)
			if err != nil || i < 0 || i >= len(Rods) {
				return ErrNoSuchItem
			}
			if i <= a.Rod {
				return ErrOwned
			}
			name = Rods[i].Name
			if err := a.pay(Rods[i].Price); err != nil {
				return err
			}
			a.Rod = i
			if i == len(Rods)-1 {
				a.award(Spork)
			}
			return nil
		}
		for _, item := range Items {
			if item.ID != id {
				continue
			}
			name = item.Name
			if a.Owns(id) {
				return ErrOwned
			}
			if err := a.pay(item.Price); err != nil {
				return err
			}
			switch id {
			case LuckyBait:
				a.BaitCasts += item.Casts
			case QuickReel:
				a.ReelCasts += item.Casts
			case FishFood:
				a.Food += item.Casts
			case DoubleHook:
				a.DoubleHook = true
			case LuckyHat:
				a.Hat = true
			case CoinMagnet:
				a.Magnet = true
			case RubberDuck:
				a.Duck = true
			case HarborCat:
				a.Cat = true
			case Rock:
				a.RockLeft = RockCasts
			default:
				return fmt.Errorf("item %q has a price but no effect", id)
			}
			return nil
		}
		return ErrNoSuchItem
	})
	return name, a, err
}

// Travel moves the player to a spot, paying to unlock it the first time.
func (g *Game) Travel(ctx context.Context, guildID, userID string, spot int) (unlocked bool, a Angler, err error) {
	if spot < 0 || spot >= len(Spots) {
		return false, Angler{}, ErrNoSuchItem
	}
	a, err = g.inTx(ctx, guildID, userID, func(_ *sql.Tx, a *Angler) error {
		if !a.CanVisit(spot) {
			if err := a.pay(Spots[spot].Price); err != nil {
				return err
			}
			a.Visited |= 1 << spot
			unlocked = true
			if a.spotsUnlocked() == len(Spots) {
				a.award(Traveler)
			}
		}
		a.Spot = spot
		return nil
	})
	return unlocked, a, err
}

// ErrClaimed means the player already took today's bonus.
var ErrClaimed = errors.New("daily bonus already claimed")

// Daily gives the once-a-day bonus, which grows with a streak of up to 7 days.
func (g *Game) Daily(ctx context.Context, guildID, userID string) (coins int, a Angler, err error) {
	a, err = g.inTx(ctx, guildID, userID, func(_ *sql.Tx, a *Angler) error {
		today := dayNumber(g.now())
		switch a.DailyDay {
		case today:
			return ErrClaimed
		case today - 1:
			a.Streak++
		default:
			a.Streak = 1
		}
		a.DailyDay = today
		coins = 100 + 50*min(a.Streak, 7)
		a.Coins += coins
		if a.Streak >= 7 {
			a.award(WeekStreak)
		}
		return nil
	})
	return coins, a, err
}

// ErrBadGift means the amount or the receiver makes no sense.
var ErrBadGift = errors.New("can't give that")

// Gift moves coins between two players and returns the giver.
func (g *Game) Gift(ctx context.Context, guildID, fromID, toID string, amount int) (Angler, error) {
	if amount < 1 || fromID == toID {
		return Angler{}, ErrBadGift
	}
	return g.inTx(ctx, guildID, fromID, func(tx *sql.Tx, from *Angler) error {
		if err := from.pay(amount); err != nil {
			return err
		}
		if amount == 1 {
			from.award(OneCoin)
		}
		if amount >= 100 {
			from.award(Generous)
		}
		to, err := g.load(ctx, tx, guildID, toID)
		if err != nil {
			return err
		}
		to.Coins += amount
		return save(ctx, tx, guildID, toID, &to)
	})
}

// Award gives a player an achievement for something that happened outside the
// rules, such as an easter egg.
func (g *Game) Award(ctx context.Context, guildID, userID, achievement string) (Angler, error) {
	return g.inTx(ctx, guildID, userID, func(_ *sql.Tx, a *Angler) error {
		a.award(achievement)
		return nil
	})
}

// Rank is one line of a leaderboard.
type Rank struct {
	UserID string
	Score  int
}

// Richest returns the 10 players with the most coins.
func (g *Game) Richest(ctx context.Context, guildID string) ([]Rank, error) {
	return g.ranks(ctx, `
		SELECT user_id, coins FROM anglers
		WHERE guild_id = ? AND coins > 0 ORDER BY coins DESC, user_id LIMIT 10`, guildID)
}

// MostCaught returns the 10 players who have caught the most fish.
func (g *Game) MostCaught(ctx context.Context, guildID string) ([]Rank, error) {
	return g.ranks(ctx, `
		SELECT user_id, sum(caught) AS total FROM fishdex
		WHERE guild_id = ? GROUP BY user_id ORDER BY total DESC, user_id LIMIT 10`, guildID)
}

func (g *Game) ranks(ctx context.Context, query, guildID string) ([]Rank, error) {
	rows, err := g.db.QueryContext(ctx, query, guildID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Rank
	for rows.Next() {
		var r Rank
		if err := rows.Scan(&r.UserID, &r.Score); err != nil {
			return nil, err
		}
		list = append(list, r)
	}
	return list, rows.Err()
}

// Held sums up one species in a player's bucket.
type Held struct {
	Species Species
	Count   int
	Value   int
}

// Bucket returns the unsold fish a player has, in AllSpecies order.
func (g *Game) Bucket(ctx context.Context, guildID, userID string) ([]Held, error) {
	found, err := g.perSpecies(ctx, `
		SELECT species, count(*), sum(value) FROM fish
		WHERE guild_id = ? AND user_id = ? GROUP BY species`, guildID, userID)
	if err != nil {
		return nil, err
	}
	var list []Held
	for _, s := range AllSpecies {
		if n, ok := found[s.ID]; ok {
			list = append(list, Held{Species: s, Count: n[0], Value: n[1]})
		}
	}
	return list, nil
}

// Record is a player's history with one species, sold fish included.
type Record struct {
	Species   Species
	Caught    int
	BestGrams int
}

// Fishdex returns every species a player has ever caught, in AllSpecies order.
func (g *Game) Fishdex(ctx context.Context, guildID, userID string) ([]Record, error) {
	found, err := g.perSpecies(ctx, `
		SELECT species, caught, best_grams FROM fishdex
		WHERE guild_id = ? AND user_id = ?`, guildID, userID)
	if err != nil {
		return nil, err
	}
	var list []Record
	for _, s := range AllSpecies {
		if n, ok := found[s.ID]; ok {
			list = append(list, Record{Species: s, Caught: n[0], BestGrams: n[1]})
		}
	}
	return list, nil
}

func (g *Game) perSpecies(ctx context.Context, query string, args ...any) (map[string][2]int, error) {
	rows, err := g.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	found := map[string][2]int{}
	for rows.Next() {
		var id string
		var n [2]int
		if err := rows.Scan(&id, &n[0], &n[1]); err != nil {
			return nil, err
		}
		found[id] = n
	}
	return found, rows.Err()
}
