package game

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"math/bits"
	"slices"
	"time"
)

// Angler is a player's gear, money and progress.
type Angler struct {
	Coins      int
	Rod        int // index into Rods
	BaitCasts  int // casts of Lucky Bait left
	ReelCasts  int // casts of Quick Reel left
	DoubleHook bool
	nextCast   time.Time

	Extra

	// What just happened, for the message; not saved.
	Unlocked    []Achievement // earned by this action
	QuestReward int           // coins, if this action finished the daily quest
}

// Extra is saved as JSON, so adding a field needs no database change.
type Extra struct {
	Casts    int  `json:"casts,omitempty"` // ever
	Spot     int  `json:"spot,omitempty"`  // index into Spots
	Visited  uint `json:"visited,omitempty"`
	Food     int  `json:"food,omitempty"` // casts of Fish Food left
	Hat      bool `json:"hat,omitempty"`
	Magnet   bool `json:"magnet,omitempty"`
	Duck     bool `json:"duck,omitempty"`
	Cat      bool `json:"cat,omitempty"`
	RockLeft int  `json:"rock_left,omitempty"` // casts until the rock hatches
	Dragon   bool `json:"dragon,omitempty"`

	DailyDay int64 `json:"daily_day,omitempty"` // day number of the last /daily
	Streak   int   `json:"streak,omitempty"`

	Quest QuestState `json:"quest,omitzero"`

	Badges   []string `json:"badges,omitempty"`   // achievement IDs
	Oddities []string `json:"oddities,omitempty"` // oddity IDs
}

// Luck is the player's current luck, bait included.
func (a Angler) Luck() float64 {
	luck := Rods[a.Rod].Luck
	if a.BaitCasts > 0 {
		luck *= BaitLuck
	}
	if a.Hat {
		luck *= HatLuck
	}
	if a.Dragon {
		luck *= DragonLuck
	}
	return luck
}

// CatchChance is the chance that the next cast lands a fish.
func (a Angler) CatchChance() float64 {
	chance := Rods[a.Rod].Catch
	if a.Food > 0 {
		chance += FoodCatch
	}
	return min(chance, MaxCatch)
}

// Owns reports whether the player has a permanent item already.
func (a Angler) Owns(itemID string) bool {
	switch itemID {
	case DoubleHook:
		return a.DoubleHook
	case LuckyHat:
		return a.Hat
	case CoinMagnet:
		return a.Magnet
	case RubberDuck:
		return a.Duck
	case HarborCat:
		return a.Cat
	case Rock:
		return a.RockLeft > 0 || a.Dragon
	}
	return false
}

// CanVisit reports whether the player has unlocked a spot.
func (a Angler) CanVisit(spot int) bool { return spot == Pond || a.Visited&(1<<spot) != 0 }

func (a Angler) spotsUnlocked() int { return 1 + bits.OnesCount(a.Visited) }

// Has reports whether the player has an achievement.
func (a Angler) Has(achievement string) bool { return slices.Contains(a.Badges, achievement) }

// award gives an achievement and its coins, once.
func (a *Angler) award(id string) {
	if a.Has(id) {
		return
	}
	for _, ach := range Achievements {
		if ach.ID == id {
			a.Badges = append(a.Badges, id)
			a.Coins += ach.Coins
			a.Unlocked = append(a.Unlocked, ach)
		}
	}
}

// ---------- daily quests ----------

// Quest is a kind of daily quest.
type Quest struct {
	Text string // with %d for the goal
	Goal int
}

const (
	questCatch = iota
	questRare
	questSell
	questCast
)

var Quests = []Quest{
	questCatch: {"Catch %d fish", 12},
	questRare:  {"Catch %d rare or legendary fish", 2},
	questSell:  {"Sell fish worth %d coins", 250},
	questCast:  {"Cast %d times", 20},
}

// QuestState is a player's progress on today's quest.
type QuestState struct {
	Day      int64 `json:"day"`
	Kind     int   `json:"kind"`
	Progress int   `json:"progress"`
}

func (q QuestState) Quest() Quest { return Quests[q.Kind] }
func (q QuestState) Done() bool   { return q.Progress >= Quests[q.Kind].Goal }

// QuestCoins is what today's quest pays. It grows with every spot unlocked.
func (a Angler) QuestCoins() int { return 200 * a.spotsUnlocked() }

func (a *Angler) questProgress(kind, n int) {
	if a.Quest.Kind != kind || a.Quest.Done() || n == 0 {
		return
	}
	a.Quest.Progress = min(a.Quest.Progress+n, Quests[kind].Goal)
	if a.Quest.Done() {
		a.QuestReward = a.QuestCoins()
		a.Coins += a.QuestReward
	}
}

// dayNumber counts days in UTC, so a new day starts for everyone at once.
func dayNumber(t time.Time) int64 { return t.Unix() / 86400 }

// NextDay is when the next daily bonus and quest arrive.
func (g *Game) NextDay() time.Time { return time.Unix((dayNumber(g.now())+1)*86400, 0) }

// ---------- loading and saving ----------

type queryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func (g *Game) load(ctx context.Context, q queryer, guildID, userID string) (Angler, error) {
	var a Angler
	var next int64
	extra := "{}"
	err := q.QueryRowContext(ctx, `
		SELECT coins, rod, bait_casts, reel_casts, double_hook, next_cast, extra
		FROM anglers WHERE guild_id = ? AND user_id = ?`, guildID, userID).
		Scan(&a.Coins, &a.Rod, &a.BaitCasts, &a.ReelCasts, &a.DoubleHook, &next, &extra)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Angler{}, err
	}
	if err := json.Unmarshal([]byte(extra), &a.Extra); err != nil {
		return Angler{}, fmt.Errorf("read player: %w", err)
	}
	if a.Rod < 0 || a.Rod >= len(Rods) || a.Spot < 0 || a.Spot >= len(Spots) ||
		a.Quest.Kind < 0 || a.Quest.Kind >= len(Quests) {
		return Angler{}, fmt.Errorf("save file has unknown rod %d, spot %d or quest %d", a.Rod, a.Spot, a.Quest.Kind)
	}
	a.nextCast = time.UnixMilli(next)

	if today := dayNumber(g.now()); a.Quest.Day != today {
		// Everyone gets their own quest, but the same one all day.
		h := fnv.New32a()
		fmt.Fprintf(h, "%s/%s/%d", guildID, userID, today)
		a.Quest = QuestState{Day: today, Kind: int(h.Sum32() % uint32(len(Quests)))}
	}
	return a, nil
}

func save(ctx context.Context, tx *sql.Tx, guildID, userID string, a *Angler) error {
	if a.Coins >= 10_000 {
		a.award(BigMoney)
	}
	extra, err := json.Marshal(a.Extra)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO anglers (guild_id, user_id, coins, rod, bait_casts, reel_casts, double_hook, next_cast, extra)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (guild_id, user_id) DO UPDATE SET
			coins = excluded.coins, rod = excluded.rod, bait_casts = excluded.bait_casts,
			reel_casts = excluded.reel_casts, double_hook = excluded.double_hook,
			next_cast = excluded.next_cast, extra = excluded.extra`,
		guildID, userID, a.Coins, a.Rod, a.BaitCasts, a.ReelCasts, a.DoubleHook, a.nextCast.UnixMilli(), string(extra))
	return err
}

// inTx loads a player, runs fn on them in a transaction and saves them. It
// returns the player as saved. If fn returns an error, nothing changes.
func (g *Game) inTx(ctx context.Context, guildID, userID string, fn func(*sql.Tx, *Angler) error) (Angler, error) {
	tx, err := g.db.BeginTx(ctx, nil)
	if err != nil {
		return Angler{}, err
	}
	defer tx.Rollback() //nolint:errcheck // a no-op after Commit
	a, err := g.load(ctx, tx, guildID, userID)
	if err != nil {
		return Angler{}, err
	}
	if err := fn(tx, &a); err != nil {
		return Angler{}, err
	}
	if err := save(ctx, tx, guildID, userID, &a); err != nil {
		return Angler{}, err
	}
	return a, tx.Commit()
}

// Angler returns a player's gear, money and progress. New players have a Twig
// Rod and no coins.
func (g *Game) Angler(ctx context.Context, guildID, userID string) (Angler, error) {
	return g.load(ctx, g.db, guildID, userID)
}
