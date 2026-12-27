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
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("set up database: %w", err)
	}
	return &Game{db: db, now: time.Now, rand: rand.Float64}, nil
}

func (g *Game) Close() error { return g.db.Close() }

// Angler is a player's gear and money.
type Angler struct {
	Coins      int
	Rod        int // index into Rods
	BaitCasts  int // casts of Lucky Bait left
	ReelCasts  int // casts of Quick Reel left
	DoubleHook bool
	nextCast   time.Time
}

// Luck is the player's current luck, bait included.
func (a Angler) Luck() float64 {
	luck := Rods[a.Rod].Luck
	if a.BaitCasts > 0 {
		luck *= BaitLuck
	}
	return luck
}

// inTx runs fn in a transaction with the player's row loaded, then saves the
// row. If fn returns an error, nothing changes.
func (g *Game) inTx(ctx context.Context, guildID, userID string, fn func(*sql.Tx, *Angler) error) error {
	tx, err := g.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // a no-op after Commit
	a, err := loadAngler(ctx, tx, guildID, userID)
	if err != nil {
		return err
	}
	if err := fn(tx, &a); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO anglers (guild_id, user_id, coins, rod, bait_casts, reel_casts, double_hook, next_cast)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (guild_id, user_id) DO UPDATE SET
			coins = excluded.coins, rod = excluded.rod, bait_casts = excluded.bait_casts,
			reel_casts = excluded.reel_casts, double_hook = excluded.double_hook, next_cast = excluded.next_cast`,
		guildID, userID, a.Coins, a.Rod, a.BaitCasts, a.ReelCasts, a.DoubleHook, a.nextCast.UnixMilli()); err != nil {
		return err
	}
	return tx.Commit()
}

type queryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func loadAngler(ctx context.Context, q queryer, guildID, userID string) (Angler, error) {
	var a Angler
	var next int64
	err := q.QueryRowContext(ctx, `
		SELECT coins, rod, bait_casts, reel_casts, double_hook, next_cast
		FROM anglers WHERE guild_id = ? AND user_id = ?`, guildID, userID).
		Scan(&a.Coins, &a.Rod, &a.BaitCasts, &a.ReelCasts, &a.DoubleHook, &next)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Angler{}, err
	}
	if a.Rod < 0 || a.Rod >= len(Rods) {
		return Angler{}, fmt.Errorf("unknown rod %d in the save file", a.Rod)
	}
	a.nextCast = time.UnixMilli(next)
	return a, nil
}

// Angler returns a player's gear and money. New players have a Twig Rod and
// no coins.
func (g *Game) Angler(ctx context.Context, guildID, userID string) (Angler, error) {
	return loadAngler(ctx, g.db, guildID, userID)
}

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
	Fish       []Fish // empty if it got away; two with a lucky Double Hook
	NewSpecies bool   // the player's first of this species
	NewRecord  bool   // heavier than any of this species they caught before
	Angler     Angler // after the cast
}

// Cast casts the player's rod, or returns a *CooldownError.
func (g *Game) Cast(ctx context.Context, guildID, userID string) (CastResult, error) {
	var r CastResult
	err := g.inTx(ctx, guildID, userID, func(tx *sql.Tx, a *Angler) error {
		now := g.now()
		if now.Before(a.nextCast) {
			return &CooldownError{Remaining: a.nextCast.Sub(now)}
		}
		luck := a.Luck()
		wait := CastWait
		if a.ReelCasts > 0 {
			wait = FastCastWait
			a.ReelCasts--
		}
		a.nextCast = now.Add(wait)
		if a.BaitCasts > 0 {
			a.BaitCasts--
		}
		if g.rand() >= Rods[a.Rod].Catch {
			r.Angler = *a
			return nil
		}

		species := pickSpecies(g.rand, luck)
		count := 1
		if a.DoubleHook && g.rand() < DoubleHookOdds {
			count = 2
		}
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
				Grams:   int(float64(species.Grams) * size),
				Value:   max(1, int(float64(species.Value)*size+0.5)),
			}
			heaviest = max(heaviest, f.Grams)
			r.Fish = append(r.Fish, f)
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
		r.Angler = *a
		return nil
	})
	if err != nil {
		return CastResult{}, err
	}
	return r, nil
}

// Sale is the result of selling fish.
type Sale struct {
	Count   int
	Coins   int
	Balance int
}

// Sell sells all the player's fish of one species, or everything if speciesID
// is empty.
func (g *Game) Sell(ctx context.Context, guildID, userID, speciesID string) (Sale, error) {
	var s Sale
	err := g.inTx(ctx, guildID, userID, func(tx *sql.Tx, a *Angler) error {
		const which = ` FROM fish WHERE guild_id = ?1 AND user_id = ?2 AND (?3 = '' OR species = ?3)`
		if err := tx.QueryRowContext(ctx, `SELECT count(*), coalesce(sum(value), 0)`+which,
			guildID, userID, speciesID).Scan(&s.Count, &s.Coins); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE`+which, guildID, userID, speciesID); err != nil {
			return err
		}
		a.Coins += s.Coins
		s.Balance = a.Coins
		return nil
	})
	if err != nil {
		return Sale{}, err
	}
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

// Buy buys a rod (see RodID) or an Item and returns its name.
func (g *Game) Buy(ctx context.Context, guildID, userID, id string) (name string, err error) {
	err = g.inTx(ctx, guildID, userID, func(_ *sql.Tx, a *Angler) error {
		pay := func(price int) error {
			if a.Coins < price {
				return &TooPoorError{Missing: price - a.Coins}
			}
			a.Coins -= price
			return nil
		}
		if n, ok := strings.CutPrefix(id, "rod-"); ok {
			i, err := strconv.Atoi(n)
			if err != nil || i < 0 || i >= len(Rods) {
				return ErrNoSuchItem
			}
			if i <= a.Rod {
				return ErrOwned
			}
			name = Rods[i].Name
			if err := pay(Rods[i].Price); err != nil {
				return err
			}
			a.Rod = i
			return nil
		}
		for _, item := range Items {
			if item.ID != id {
				continue
			}
			name = item.Name
			if id == DoubleHook && a.DoubleHook {
				return ErrOwned
			}
			if err := pay(item.Price); err != nil {
				return err
			}
			switch id {
			case LuckyBait:
				a.BaitCasts += item.Casts
			case QuickReel:
				a.ReelCasts += item.Casts
			case DoubleHook:
				a.DoubleHook = true
			}
			return nil
		}
		return ErrNoSuchItem
	})
	return name, err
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
