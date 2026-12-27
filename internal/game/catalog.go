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

// Spot is a place to fish. A player's spot is stored as its index in Spots,
// so only ever add spots to the end.
type Spot struct {
	Name  string
	Emoji string
	Price int // to unlock; free to visit after that
	Blurb string
}

const (
	Pond = iota
	Reef
	Trench
	Volcano
	Moon
)

var Spots = []Spot{
	Pond:    {"Backyard Pond", "🏡", 0, "Quiet. Slightly green."},
	Reef:    {"Disco Reef", "🪩", 2_000, "The coral has a dress code."},
	Trench:  {"Midnight Trench", "🌑", 10_000, "Dark. Something down there is humming."},
	Volcano: {"Volcano Lake", "🌋", 40_000, "Bring sunscreen. Bring all the sunscreen."},
	Moon:    {"The Moon", "🌕", 150_000, "There is no water here. The fish don't know that."},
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
	Spot   int // index into Spots
}

// AllSpecies lists every fish in the order commands show them, spot by spot.
// Every spot needs at least one fish of each rarity.
var AllSpecies = []Species{
	{"puddle-guppy", "Puddle Guppy", "🐟", Common, 5, 40, "Has never seen the sea. Has opinions about it.", Pond},
	{"sleepy-carp", "Sleepy Carp", "🐟", Common, 8, 2500, "You didn't catch it. It just didn't notice.", Pond},
	{"soda-shrimp", "Soda Shrimp", "🦐", Common, 7, 30, "Fizzes when shaken. Please don't.", Pond},
	{"grumpy-crab", "Grumpy Crab", "🦀", Common, 10, 600, "Technically not a fish. Do not bring it up.", Pond},
	{"button-perch", "Button Perch", "🐠", Common, 9, 350, "Two holes or four, depending on its age.", Pond},
	{"marble-trout", "Swirly Trout", "🐠", Uncommon, 22, 1800, "No two have the same swirl. They check.", Pond},
	{"balloon-puffer", "Balloon Puffer", "🐡", Uncommon, 28, 900, "Popular at parties. Hates parties.", Pond},
	{"ink-tutor", "Ink Tutor", "🦑", Uncommon, 32, 3200, "Writes your homework. Gets a C.", Pond},
	{"clockwork-eel", "Clockwork Eel", "🐍", Uncommon, 25, 2100, "Wind it up and it swims in circles.", Pond},
	{"moonlit-koi", "Moonlit Koi", "🎏", Rare, 85, 4200, "Only surfaces when nobody is making a wish.", Pond},
	{"thunder-shark", "Thunder Shark", "🦈", Rare, 125, 95000, "You hear it five seconds after you see it.", Pond},
	{"librarian-octopus", "Librarian Octopus", "🐙", Rare, 100, 7500, "Eight arms, eight overdue notices.", Pond},
	{"solar-lionfish", "Solar Lionfish", "🦁", Legendary, 600, 12000, "Its mane is made of sunlight. It knows how good it looks.", Pond},
	{"island-turtle", "Island Turtle", "🐢", Legendary, 520, 900000, "Someone has built a small café on its shell.", Pond},

	{"glitter-sardine", "Glitter Sardine", "✨", Common, 14, 60, "You will be finding glitter for weeks.", Reef},
	{"moonwalk-crab", "Moonwalk Crab", "🦀", Common, 16, 500, "Finally, a crab that goes backwards.", Reef},
	{"vinyl-ray", "Vinyl Ray", "💿", Uncommon, 50, 5400, "Sounds warmer than other rays, apparently.", Reef},
	{"bouncer-grouper", "Bouncer Grouper", "🐟", Rare, 200, 48000, "You're not on the list.", Reef},
	{"disco-whale", "Disco Whale", "🐋", Legendary, 1150, 30000000, "The dance floor is on top. Mind the blowhole.", Reef},

	{"night-light-fish", "Night-Light Fish", "💡", Common, 25, 250, "Afraid of the dark. Moved to the wrong place.", Trench},
	{"whisper-squid", "Whisper Squid", "🦑", Common, 28, 1500, "It said something. You pretended to hear it.", Trench},
	{"anglerfish-angler", "Angler Angler", "🎣", Uncommon, 85, 2800, "It was fishing too. This is awkward.", Trench},
	{"submarine-snail", "Submarine Snail", "🐌", Rare, 340, 26000, "Dives, dives, dives, in about an hour.", Trench},
	{"the-hum", "The Hum", "🎶", Legendary, 1900, 4000000, "So that's what was humming. It's a love song.", Trench},

	{"crispy-minnow", "Crispy Minnow", "🔥", Common, 42, 80, "Pre-cooked for your convenience.", Volcano},
	{"obsidian-clam", "Obsidian Clam", "🐚", Common, 48, 2200, "Sharp dresser. Sharp everything.", Volcano},
	{"salsa-salmon", "Salsa Salmon", "💃", Uncommon, 145, 4600, "Spicy. Also a good dancer.", Volcano},
	{"lava-llamprey", "Lava Llamprey", "🦙", Rare, 580, 88000, "Half lamprey, half llama, all attitude.", Volcano},
	{"retired-dragon", "Retired Dragon", "🐉", Legendary, 3300, 7000000, "Gave up guarding treasure. Took up swimming.", Volcano},

	{"cheese-cod", "Cheese Cod", "🧀", Common, 75, 1200, "Confirms what everyone suspected.", Moon},
	{"low-gravity-guppy", "Low-Gravity Guppy", "🎈", Common, 82, 7, "Tie it down before weighing.", Moon},
	{"astro-lobster", "Astro Lobster", "🦞", Uncommon, 260, 3300, "Small step for lobster. Sideways step for lobsterkind.", Moon},
	{"satellite-dishfish", "Satellite Dishfish", "📡", Rare, 1000, 64000, "Gets 400 channels. All of them are about fish.", Moon},
	{"the-moon-itself", "The Moon's Goldfish", "🌙", Legendary, 5800, 1, "It has been out here alone for so long. It remembers you.", Moon},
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
	{"Moonstone Rod", "🌙", 250_000, 0.97, 6},
	{"Golden Spork", "🥄", 1_000_000, 0.99, 8},
}

const (
	CastWait     = 15 * time.Second
	FastCastWait = 5 * time.Second // with a Quick Reel

	BaitLuck       = 2.0  // Lucky Bait multiplies luck
	HatLuck        = 1.25 // so does the Lucky Hat
	DragonLuck     = 1.1  // and Pebble
	FoodCatch      = 0.15 // Fish Food adds to the catch chance
	MaxCatch       = 0.99
	DoubleHookOdds = 0.20
	MagnetBonus    = 0.25 // extra coins for every sale

	DuckOdds    = 0.10 // the duck finds coins
	CatSaveOdds = 0.15 // the cat grabs a fish that got away
	CatEatOdds  = 0.02 // the cat eats a fish you caught

	RockCasts = 50 // casts until the rock hatches

	OddityOdds = 0.12 // a miss turns out to be an oddity

	NotFoundCast = 404 // this cast is special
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
	FishFood   = "food"
	DoubleHook = "hook"
	LuckyHat   = "hat"
	CoinMagnet = "magnet"
	RubberDuck = "duck"
	HarborCat  = "cat"
	Rock       = "rock"
)

var Items = []Item{
	{LuckyBait, "Lucky Bait", "🍀", 75, 10, "double luck for 10 casts"},
	{FishFood, "Fish Food", "🥫", 60, 15, "+15% catch chance for 15 casts"},
	{QuickReel, "Quick Reel", "⏩", 200, 20, "only 5 seconds between casts, for 20 casts"},
	{DoubleHook, "Double Hook", "🪝", 2_000, 0, "20% chance to catch two at once"},
	{LuckyHat, "Lucky Hat", "🎩", 5_000, 0, "+25% luck. Smells like the last owner"},
	{CoinMagnet, "Coin Magnet", "🧲", 10_000, 0, "+25% coins when you sell"},
	{RubberDuck, "Rubber Duck", "🦆", 1_000, 0, "sometimes finds coins. Always judging you"},
	{HarborCat, "Harbor Cat", "🐈", 8_000, 0, "grabs some fish that get away. Expects a cut"},
	{Rock, "Suspicious Rock", "🥚", 500, 0, "does absolutely nothing. No refunds"},
}

// Oddity is something that isn't a fish. IDs are stored in the save file.
type Oddity struct {
	ID    string
	Name  string
	Emoji string
	Coins int
	Blurb string
}

// Bottle is the oddity that comes with a note.
const Bottle = "bottle"

var Oddities = []Oddity{
	{"boot", "Old Boot", "🥾", 3, "Left foot. The right one is still out there, waiting."},
	{"sock", "Single Sock", "🧦", 2, "So this is where they go."},
	{"cone", "Traffic Cone", "🚧", 12, "Fishing is closed for roadworks."},
	{"remote", "TV Remote", "📺", 15, "You press a button. Somewhere, a stranger's TV turns off."},
	{"rod", "Smaller Fishing Rod", "🎣", 25, "It has already caught something: a smaller fishing rod."},
	{Bottle, "Message in a Bottle", "🍾", 10, "There's a note inside."},
	{"homework", "Someone's Homework", "📄", 8, "The dog didn't eat it after all."},
	{"trophy", "Second Place Trophy", "🥈", 40, "\"World's Best Fisher\", it says, and then \"almost\"."},
	{"umbrella", "Wet Umbrella", "☂️", 6, "It had one job."},
	{"phone", "Ringing Phone", "📞", 20, "You answer. It's for the fish."},
}

// Achievement is a badge with a one-time coin reward. IDs are stored in the
// save file.
type Achievement struct {
	ID     string
	Name   string
	Emoji  string
	Coins  int
	Blurb  string
	Secret bool // hidden until unlocked
}

const (
	FirstFish    = "first-fish"
	HundredCasts = "hundred-casts"
	FirstLegend  = "first-legend"
	BigMoney     = "big-money"
	WeekStreak   = "week-streak"
	Traveler     = "traveler"
	Generous     = "generous"
	FullDex      = "full-dex"
	LitterPicker = "litter-picker"
	NotFound     = "not-found"
	Hatched      = "hatched"
	CatTax       = "cat-tax"
	BotBribe     = "bot-bribe"
	FortyTwo     = "forty-two"
	OneCoin      = "one-coin"
	Spork        = "spork"
)

var Achievements = []Achievement{
	{FirstFish, "Hello, Fish", "🐟", 25, "Catch your first fish", false},
	{HundredCasts, "Getting the Hang of It", "💯", 250, "Cast 100 times", false},
	{FirstLegend, "Main Character", "👑", 500, "Catch a legendary fish", false},
	{BigMoney, "Money Bags", "💰", 1_000, "Hold 10,000 coins at once", false},
	{WeekStreak, "Regular", "📅", 700, "Claim /daily 7 days in a row", false},
	{Generous, "Good Friend", "🎁", 100, "Give someone at least 100 coins", false},
	{Traveler, "Frequent Floater", "🧳", 5_000, "Unlock every fishing spot", false},
	{FullDex, "Marine Biologist", "📖", 25_000, "Discover every fish", false},
	{LitterPicker, "Beach Cleaner", "🧹", 2_000, "Find every kind of junk", false},
	{NotFound, "Fish Not Found", "🚫", 404, "Cast 404 returned an error", true},
	{Hatched, "It Was an Egg", "🐲", 1_000, "You believed in a rock", true},
	{CatTax, "Cat Tax", "😼", 50, "The cat ate your fish and maintained eye contact", true},
	{BotBribe, "Attempted Bribery", "🤖", 10, "You tried to pay the bot", true},
	{FortyTwo, "Deep Thinker", "🌌", 42, "You asked the big question", true},
	{OneCoin, "Big Spender", "🪙", 1, "You gave someone exactly one coin", true},
	{Spork, "Sporked", "🥄", 5_000, "You spent a million coins on a spork", true},
}

// pickSpecies chooses a fish at a spot: first a rarity by the odds, then any
// fish of that rarity. rand returns numbers in [0, 1).
func pickSpecies(rand func() float64, luck float64, spot int) Species {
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
		if s.Rarity == rarity && s.Spot == spot {
			pool = append(pool, s)
		}
	}
	return pool[int(rand()*float64(len(pool)))]
}
