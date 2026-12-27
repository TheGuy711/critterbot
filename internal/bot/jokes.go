package bot

import (
	"math/rand/v2"
	"strings"

	"github.com/TheGuy711/critterbot/internal/game"
)

func pick(lines []string) string { return lines[rand.IntN(len(lines))] }

var missLines = []string{
	"felt a tug, and then nothing.",
	"caught some water. It got away too.",
	"was outsmarted by something with a brain the size of a pea.",
	"blinked at exactly the wrong moment.",
	"heard faint laughter from below the surface.",
	"caught seaweed and pretended that was the plan.",
	"hooked their own sleeve. A powerful fighter.",
	"lost the fish but gained a life lesson. The lesson is also gone.",
}

// Notes found inside the Message in a Bottle.
var bottleNotes = []string{
	"Help, I'm stuck on an island. Actually it's quite nice. Never mind.",
	"IOU one fish. Signed, the fish.",
	"If you can read this, you are holding the bottle correctly.",
	"Please stop. We have families. Signed, the pond.",
	"Buy the rock.",
	"We have been trying to reach you about your boat's extended warranty.",
	"The answer you seek is /askcod. The question is your problem.",
	"This note was longer, but it got wet.",
	"Day 412. The duck still suspects nothing.",
	"Cast number 404 is going to be weird. You didn't hear it from me.",
}

var duckLines = []string{
	"The duck dives in and comes back with",
	"Quack. The duck has found",
	"The duck won't say where it got",
	"The duck slides across the table",
}

// Little remarks that sometimes appear under a cast.
var quips = []string{
	"The fish have started a group chat about you.",
	"Fun fact: this fact is not fun.",
	"Somewhere, a fish is telling its kids about the one that got away. It's you.",
	"The water is wet today. Again.",
	"You could also go outside. There are fish there, allegedly.",
	"A crab is watching. It approves, sideways.",
	"No worms were hired for this cast. They unionized.",
	"This message will self-destruct. It won't, but imagine.",
}

const codName = "The Wise Cod"

var codAnswers = []string{
	"Yes. Next question.",
	"No. And I'm disappointed you asked.",
	"Signs point to fish.",
	"Ask again after I've eaten.",
	"I have consulted the currents. They're busy.",
	"Absolutely. Unless it isn't.",
	"My lawyer, a lobster, told me not to answer that.",
	"In my cod opinion, go for it.",
	"The odds are good, but the cods are better.",
	"That depends. How many fins do you have?",
	"Blub. (It's a yes.)",
	"Blub. (It's a no.)",
	"I knew you'd ask that. I still didn't prepare.",
	"Only on Tuesdays.",
}

// askCod answers a question. The second result is an achievement to award, or
// empty.
func askCod(question string) (answer, achievement string) {
	q := strings.ToLower(question)
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(q, w) {
				return true
			}
		}
		return false
	}
	switch {
	case has("meaning of life", "life, the universe", "42"):
		return "Forty-two. I'd explain, but the fish left before I could.", game.FortyTwo
	case has("cheat", "hack", "free coins", "infinite"):
		return "I will pretend you said \"buy better bait\".", ""
	case has("rock"):
		return "I know nothing about the rock. Nobody told me to say that. Keep it near you.", ""
	case has("secret", "easter egg"):
		return "There are secrets. There is also a rock. These facts are unrelated.", ""
	case has("lion"):
		return "He's in the pond. He'd like you to know the lighting is best at noon.", ""
	case has("love", "crush", "girlfriend", "boyfriend", "marry"):
		return "There are plenty of fish in the sea. I'm one of them, and I'm not available.", ""
	case has("homework", "exam", "test"):
		return "Study. Failing that, hire the Ink Tutor. Failing that, you will also get a C.", ""
	case has("are you real", "are you a bot", "are you ai", "are you alive"):
		return "I'm a cod. Codded in Go.", ""
	case has("who made you", "who created you", "your creator"):
		return "Someone who should have been doing something else.", ""
	case has("cod"):
		return "Please. I'm working.", ""
	}
	return pick(codAnswers), ""
}
