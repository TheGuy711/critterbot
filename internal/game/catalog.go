package game

import (
	"math"
	"time"
)

// This file is the game's data: change numbers here to rebalance it.

// Rarity decides how often a fish bites.
type Rarity int

const (
	Common Rarity = iota
	Uncommon
	Rare
	Legendary
)

func (r Rarity) String() string {
	return [...]string{"Common", "Uncommon", "Rare", "Legendary"}[r]
}

// baseWeights are the odds of each rarity with a luck of 1.
var baseWeights = [...]float64{Common: 60, Uncommon: 27, Rare: 10, Legendary: 3}

// Odds returns the chance of each rarity (adding up to 1) once a fish bites.
// Luck makes everything above Common more likely, the good stuff most.
func Odds(luck float64) [4]float64 {
	w := baseWeights
	w[Uncommon] *= math.Sqrt(luck)
	w[Rare] *= luck
	w[Legendary] *= luck
	total := w[0] + w[1] + w[2] + w[3]
	for i := range w {
		w[i] /= total
	}
	return w
}

// Species is a kind of fish. IDs are stored in the save file, so never change
// or reuse one.
type Species struct {
	ID     string
	Name   string
	Emoji  string
	Rarity Rarity
	Value  int // coins for one of average size
	Grams  int // average weight
	Blurb  string
}

// AllSpecies lists every fish in the order commands show them. Discord allows
// at most 25 choices in /sell, so keep it to 25 species.
var AllSpecies = []Species{
	{"puddle-guppy", "Puddle Guppy", "🐟", Common, 5, 40, "Has never seen the sea. Has opinions about it."},
	{"sleepy-carp", "Sleepy Carp", "🐟", Common, 8, 2500, "You didn't catch it. It just didn't notice."},
	{"soda-shrimp", "Soda Shrimp", "🦐", Common, 7, 30, "Fizzes when shaken. Please don't."},
	{"grumpy-crab", "Grumpy Crab", "🦀", Common, 10, 600, "Technically not a fish. Do not bring it up."},
	{"button-perch", "Button Perch", "🐠", Common, 9, 350, "Two holes or four, depending on its age."},

	{"marble-trout", "Swirly Trout", "🐠", Uncommon, 22, 1800, "No two have the same swirl. They check."},
	{"balloon-puffer", "Balloon Puffer", "🐡", Uncommon, 28, 900, "Popular at parties. Hates parties."},
	{"ink-tutor", "Ink Tutor", "🦑", Uncommon, 32, 3200, "Writes your homework. Gets a C."},
	{"clockwork-eel", "Clockwork Eel", "🐍", Uncommon, 25, 2100, "Wind it up and it swims in circles."},

	{"moonlit-koi", "Moonlit Koi", "🎏", Rare, 85, 4200, "Only surfaces when nobody is making a wish."},
	{"thunder-shark", "Thunder Shark", "🦈", Rare, 125, 95000, "You hear it five seconds after you see it."},
	{"librarian-octopus", "Librarian Octopus", "🐙", Rare, 100, 7500, "Eight arms, eight overdue notices."},

	{"solar-lionfish", "Solar Lionfish", "🦁", Legendary, 600, 12000, "Its mane is made of sunlight. It knows how good it looks."},
	{"island-turtle", "Island Turtle", "🐢", Legendary, 520, 900000, "Someone has built a small café on its shell."},
}

var speciesByID = func() map[string]Species {
	m := make(map[string]Species, len(AllSpecies))
	for _, s := range AllSpecies {
		m[s.ID] = s
	}
	return m
}()

// Rod is one step of the rod ladder. A player's rod is stored as its index in
// Rods, so only ever add rods to the end.
type Rod struct {
	Name  string
	Emoji string
	Price int
	Catch float64 // chance that a cast lands a fish
	Luck  float64 // see Odds
}

var Rods = []Rod{
	{"Twig Rod", "🌿", 0, 0.50, 1},
	{"Bamboo Rod", "🎋", 150, 0.60, 1.25},
	{"Steel Rod", "🔩", 750, 0.70, 1.6},
	{"Carbon Rod", "🖤", 3_000, 0.80, 2.2},
	{"Storm Rod", "⚡", 12_000, 0.88, 3},
	{"Starlight Rod", "🌟", 50_000, 0.95, 4.5},
}

const (
	CastWait     = 15 * time.Second
	FastCastWait = 5 * time.Second // with a Quick Reel

	BaitLuck       = 2.0 // multiplies the rod's luck
	DoubleHookOdds = 0.20
)

// Item is a shop item other than a rod.
type Item struct {
	ID    string
	Name  string
	Emoji string
	Price int
	Casts int // how many casts it lasts; 0 means forever
	Blurb string
}

const (
	LuckyBait  = "bait"
	QuickReel  = "reel"
	DoubleHook = "hook"
)

var Items = []Item{
	{LuckyBait, "Lucky Bait", "🍀", 75, 10, "double luck for 10 casts"},
	{QuickReel, "Quick Reel", "⏩", 200, 20, "only 5 seconds between casts, for 20 casts"},
	{DoubleHook, "Double Hook", "🪝", 2_000, 0, "20% chance to catch two at once, forever"},
}

// pickSpecies chooses a fish: first a rarity by the odds, then any fish of
// that rarity. rand returns numbers in [0, 1).
func pickSpecies(rand func() float64, luck float64) Species {
	roll := rand()
	rarity := Common // also covers rounding at the very end of the range
	for r, chance := range Odds(luck) {
		if roll < chance {
			rarity = Rarity(r)
			break
		}
		roll -= chance
	}
	var pool []Species
	for _, s := range AllSpecies {
		if s.Rarity == rarity {
			pool = append(pool, s)
		}
	}
	return pool[int(rand()*float64(len(pool)))]
}
