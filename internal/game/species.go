package game

// Rarity decides how often a species appears and how hard it is to catch.
type Rarity int

const (
	Common Rarity = iota
	Uncommon
	Rare
	Legendary
)

type rarityInfo struct {
	name   string
	weight float64 // share of encounters; the weights add up to 1
	catch  float64 // chance that one attempt succeeds
}

var rarities = map[Rarity]rarityInfo{
	Common:    {"Common", 0.60, 0.75},
	Uncommon:  {"Uncommon", 0.27, 0.55},
	Rare:      {"Rare", 0.10, 0.35},
	Legendary: {"Legendary", 0.03, 0.15},
}

func (r Rarity) String() string       { return rarities[r].name }
func (r Rarity) CatchChance() float64 { return rarities[r].catch }

// Species is a kind of creature. IDs are stored in the database, so never
// change or reuse one.
type Species struct {
	ID      string
	Name    string
	Emoji   string
	Element string
	Rarity  Rarity
	Blurb   string
}

// AllSpecies lists every creature in the order /creatures shows them.
var AllSpecies = []Species{
	{"puddlepip", "Puddlepip", "💧", "Water", Common, "Lives in puddles. Moves out when they dry up, and leaves a bad review."},
	{"thistlehog", "Thistlehog", "🦔", "Plant", Common, "Its spikes are flowers. It is very proud of this."},
	{"cogsnail", "Cogsnail", "🐌", "Metal", Common, "Ticks quietly. Always three minutes late."},
	{"crumbat", "Crumbat", "🦇", "Air", Common, "Sleeps in toasters. Wakes up suddenly."},
	{"pebblimp", "Pebblimp", "🪨", "Earth", Common, "A rock that decided to walk. It has not decided where."},

	{"emberkit", "Emberkit", "🦊", "Fire", Uncommon, "Warm to the touch. Do not let it near your homework."},
	{"lanternewt", "Lanternewt", "🦎", "Light", Uncommon, "Glows brighter when it's telling a lie."},
	{"nimbun", "Nimbun", "🐇", "Air", Uncommon, "Half rabbit, half cloud. Rains when it's sad."},

	{"glimmoth", "Glimmoth", "🦋", "Light", Rare, "Eats moonlight. Leaves crumbs of it everywhere."},
	{"brambear", "Brambear", "🐻", "Plant", Rare, "Grows berries on its back and shares them with nobody."},

	{"fluffernaut", "Fluffernaut", "🧸", "Cosmic", Legendary, "Fell from orbit. Landed softly. Will not discuss it."},
	{"tidewyrm", "Tidewyrm", "🐉", "Water", Legendary, "The sea goes out when it breathes in."},
}

var speciesByID = func() map[string]Species {
	m := make(map[string]Species, len(AllSpecies))
	for _, s := range AllSpecies {
		m[s.ID] = s
	}
	return m
}()

// pickSpecies chooses a species: first a rarity by weight, then any species
// of that rarity. rand returns numbers in [0, 1).
func pickSpecies(rand func() float64) Species {
	roll := rand()
	rarity := Common // also covers rounding at the very end of the range
	for r := Common; r <= Legendary; r++ {
		if roll < rarities[r].weight {
			rarity = r
			break
		}
		roll -= rarities[r].weight
	}
	var pool []Species
	for _, s := range AllSpecies {
		if s.Rarity == rarity {
			pool = append(pool, s)
		}
	}
	return pool[int(rand()*float64(len(pool)))]
}
