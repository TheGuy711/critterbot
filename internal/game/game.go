// Package game holds the rules: finding creatures, catching them and looking
// at what you've caught. It knows nothing about Discord beyond opaque guild
// (server) and user IDs. Each server is its own world.
package game

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"math/rand/v2"
	"time"

	"modernc.org/sqlite" // also registers the "sqlite" database driver
	sqlite3 "modernc.org/sqlite/lib"
)

const (
	ExploreCooldown = 30 * time.Second
	EncounterLength = 2 * time.Minute
	MaxAttempts     = 3 // per player, per encounter
	maxWildLevel    = 5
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
	// One connection means one transaction at a time, so two players pressing
	// Catch together can't both get the creature.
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

// CooldownError says how long until the player can explore again.
type CooldownError struct{ Remaining time.Duration }

func (e *CooldownError) Error() string {
	return fmt.Sprintf("can't explore for another %s", e.Remaining)
}

// Encounter is a wild creature that anyone in the server can try to catch.
type Encounter struct {
	ID        int64
	Species   Species
	Level     int
	ExpiresAt time.Time
}

// Explore finds a wild creature, or returns a *CooldownError.
func (g *Game) Explore(ctx context.Context, guildID, userID string) (Encounter, error) {
	tx, err := g.db.BeginTx(ctx, nil)
	if err != nil {
		return Encounter{}, err
	}
	defer tx.Rollback() //nolint:errcheck // a no-op after Commit

	now := g.now()
	var last int64
	err = tx.QueryRowContext(ctx,
		`SELECT last_explore FROM players WHERE guild_id = ? AND user_id = ?`, guildID, userID).Scan(&last)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Encounter{}, err
	}
	if ready := time.UnixMilli(last).Add(ExploreCooldown); err == nil && now.Before(ready) {
		return Encounter{}, &CooldownError{Remaining: ready.Sub(now)}
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO players (guild_id, user_id, last_explore) VALUES (?, ?, ?)
		ON CONFLICT (guild_id, user_id) DO UPDATE SET last_explore = excluded.last_explore`,
		guildID, userID, now.UnixMilli()); err != nil {
		return Encounter{}, err
	}

	e := Encounter{
		Species:   pickSpecies(g.rand),
		Level:     1 + int(g.rand()*maxWildLevel),
		ExpiresAt: now.Add(EncounterLength),
	}
	res, err := tx.ExecContext(ctx,
		`INSERT INTO encounters (guild_id, species, level, expires_at) VALUES (?, ?, ?, ?)`,
		guildID, e.Species.ID, e.Level, e.ExpiresAt.UnixMilli())
	if err != nil {
		return Encounter{}, err
	}
	if e.ID, err = res.LastInsertId(); err != nil {
		return Encounter{}, err
	}
	return e, tx.Commit()
}

// Outcome is what happened when a player pressed Catch.
type Outcome int

const (
	Caught     Outcome = iota
	Missed             // it dodged; AttemptsLeft says how many tries remain
	NoAttempts         // this player already used all their tries
	Taken              // someone caught it first; see CaughtBy
	Fled               // it ran away
)

// CatchResult describes one attempt.
type CatchResult struct {
	Outcome      Outcome
	Encounter    Encounter
	AttemptsLeft int
	CaughtBy     string // user ID, for Caught and Taken
	NewSpecies   bool   // for Caught: the player's first of this species
}

// ErrNoEncounter means the encounter doesn't exist in this server.
var ErrNoEncounter = errors.New("no such encounter")

// Catch makes one attempt at catching a wild creature.
func (g *Game) Catch(ctx context.Context, guildID, userID string, encounterID int64) (CatchResult, error) {
	tx, err := g.db.BeginTx(ctx, nil)
	if err != nil {
		return CatchResult{}, err
	}
	defer tx.Rollback() //nolint:errcheck // a no-op after Commit

	var speciesID string
	var expires int64
	var caughtBy sql.NullString
	r := CatchResult{Encounter: Encounter{ID: encounterID}}
	err = tx.QueryRowContext(ctx,
		`SELECT species, level, expires_at, caught_by FROM encounters WHERE id = ? AND guild_id = ?`,
		encounterID, guildID).Scan(&speciesID, &r.Encounter.Level, &expires, &caughtBy)
	if errors.Is(err, sql.ErrNoRows) {
		return CatchResult{}, ErrNoEncounter
	}
	if err != nil {
		return CatchResult{}, err
	}
	species, ok := speciesByID[speciesID]
	if !ok {
		return CatchResult{}, fmt.Errorf("unknown species %q in the database", speciesID)
	}
	r.Encounter.Species = species
	r.Encounter.ExpiresAt = time.UnixMilli(expires)

	if caughtBy.Valid {
		r.Outcome, r.CaughtBy = Taken, caughtBy.String
		return r, nil
	}
	now := g.now()
	if !now.Before(r.Encounter.ExpiresAt) {
		r.Outcome = Fled
		return r, nil
	}

	var used int
	err = tx.QueryRowContext(ctx,
		`SELECT used FROM attempts WHERE encounter_id = ? AND user_id = ?`, encounterID, userID).Scan(&used)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return CatchResult{}, err
	}
	if used >= MaxAttempts {
		r.Outcome = NoAttempts
		return r, nil
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO attempts (encounter_id, user_id, used) VALUES (?, ?, 1)
		ON CONFLICT (encounter_id, user_id) DO UPDATE SET used = used + 1`, encounterID, userID); err != nil {
		return CatchResult{}, err
	}
	if g.rand() >= species.Rarity.CatchChance() {
		r.Outcome, r.AttemptsLeft = Missed, MaxAttempts-used-1
		return r, tx.Commit()
	}

	var owned int
	if err := tx.QueryRowContext(ctx,
		`SELECT count(*) FROM creatures WHERE guild_id = ? AND user_id = ? AND species = ?`,
		guildID, userID, speciesID).Scan(&owned); err != nil {
		return CatchResult{}, err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE encounters SET caught_by = ? WHERE id = ?`, userID, encounterID); err != nil {
		return CatchResult{}, err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO creatures (guild_id, user_id, species, level, caught_at) VALUES (?, ?, ?, ?, ?)`,
		guildID, userID, speciesID, r.Encounter.Level, now.UnixMilli()); err != nil {
		return CatchResult{}, err
	}
	r.Outcome, r.CaughtBy, r.NewSpecies = Caught, userID, owned == 0
	return r, tx.Commit()
}

// Owned sums up one species in a player's collection.
type Owned struct {
	Species   Species
	Count     int
	BestLevel int
}

// Collection returns what a player has caught, in AllSpecies order.
func (g *Game) Collection(ctx context.Context, guildID, userID string) ([]Owned, error) {
	rows, err := g.db.QueryContext(ctx, `
		SELECT species, count(*), max(level) FROM creatures
		WHERE guild_id = ? AND user_id = ? GROUP BY species`, guildID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	found := map[string]Owned{}
	for rows.Next() {
		var id string
		var o Owned
		if err := rows.Scan(&id, &o.Count, &o.BestLevel); err != nil {
			return nil, err
		}
		found[id] = o
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var list []Owned
	for _, s := range AllSpecies {
		if o, ok := found[s.ID]; ok {
			o.Species = s
			list = append(list, o)
		}
	}
	return list, nil
}
