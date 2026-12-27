package bot

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/bwmarrin/discordgo"

	"github.com/TheGuy711/critterbot/internal/game"
)

func openBot(t *testing.T, path string) *Bot {
	t.Helper()
	g, err := game.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { g.Close() })
	return New(g)
}

func newBot(t *testing.T) *Bot {
	return openBot(t, filepath.Join(t.TempDir(), "test.db"))
}

// richBot returns a bot whose save file has ann with some coins and fish, and
// extra as her progress.
func richBot(t *testing.T, coins int, extra string) *Bot {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	g, err := game.Open(path) // creates the tables
	if err != nil {
		t.Fatal(err)
	}
	g.Close()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		INSERT INTO anglers VALUES ('g', 'ann', ?, 0, 0, 0, 0, 0, ?);
		INSERT INTO fish (guild_id, user_id, species, grams, value) VALUES
			('g', 'ann', 'sleepy-carp', 2500, 8), ('g', 'ann', 'sleepy-carp', 2600, 9), ('g', 'ann', 'solar-lionfish', 12000, 100);`,
		coins, extra); err != nil {
		t.Fatal(err)
	}
	for _, s := range game.AllSpecies {
		if _, err := db.Exec(`INSERT INTO fishdex VALUES ('g', 'ann', ?, 12345, 42000000)`, s.ID); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	return openBot(t, path)
}

// send decodes JSON shaped like Discord's, checks the response against
// Discord's limits and returns it.
func send(t *testing.T, b *Bot, payload string) response {
	t.Helper()
	var i discordgo.Interaction
	if err := json.Unmarshal([]byte(payload), &i); err != nil {
		t.Fatal(err)
	}
	r := b.Handle(context.Background(), &i)
	if r == nil {
		return nil
	}
	length := func(s string) int { return len(utf16.Encode([]rune(s))) }
	if length(r.Data.Content) > 2000 {
		t.Errorf("message of %d characters", length(r.Data.Content))
	}
	for _, e := range r.Data.Embeds {
		if length(e.Title) > 256 || length(e.Description) > 4096 {
			t.Errorf("embed %q has %d characters", e.Title, length(e.Description))
		}
	}
	if len(r.Data.Components) > 5 {
		t.Errorf("%d rows of buttons", len(r.Data.Components))
	}
	ids := map[string]bool{}
	for _, row := range r.Data.Components {
		buttons := row.(discordgo.ActionsRow).Components
		if len(buttons) < 1 || len(buttons) > 5 {
			t.Errorf("%d buttons in a row", len(buttons))
		}
		for _, c := range buttons {
			id := c.(discordgo.Button).CustomID
			if ids[id] {
				t.Errorf("two buttons with the ID %s", id)
			}
			ids[id] = true
		}
	}
	return r
}

func command(name, options string) string {
	return `{"type":2,"application_id":"me","guild_id":"g","member":{"user":{"id":"ann"}},"data":{"id":"1","type":1,"name":"` + name +
		`","options":[` + options + `],"resolved":{"users":{"bob":{"id":"bob"},"robot":{"id":"robot","bot":true}}}}}`
}

func press(id string) string {
	return `{"type":3,"guild_id":"g","member":{"user":{"id":"ann"}},"data":{"component_type":2,"custom_id":"` + id + `"}}`
}

func giftTo(user string, coins int) string {
	return command("gift", fmt.Sprintf(`{"name":"player","type":6,"value":"%s"},{"name":"coins","type":4,"value":%d}`, user, coins))
}

func ask(question string) string {
	return command("askcod", `{"name":"question","type":3,"value":"`+question+`"}`)
}

func isPrivate(r response) bool {
	return r != nil && r.Data.Flags&discordgo.MessageFlagsEphemeral != 0
}

// text returns everything a response says.
func text(r response) string {
	s := r.Data.Content
	for _, e := range r.Data.Embeds {
		s += e.Title + "\n" + e.Description
		if e.Footer != nil {
			s += "\n" + e.Footer.Text
		}
	}
	return s
}

func wantText(t *testing.T, r response, wants ...string) {
	t.Helper()
	if r == nil {
		t.Fatal("no response")
	}
	for _, want := range wants {
		if !strings.Contains(text(r), want) {
			t.Errorf("%q doesn't contain %q", text(r), want)
		}
	}
}

func TestFishThenWait(t *testing.T) {
	b := newBot(t)
	r := send(t, b, command("fish", ""))
	if isPrivate(r) || len(r.Data.Components) != 1 {
		t.Fatalf("/fish = %+v", r.Data)
	}
	wantText(t, r, "<@ann>", "Backyard Pond · Twig Rod")
	for _, again := range []string{command("fish", ""), press("fish")} {
		if r := send(t, b, again); !isPrivate(r) {
			t.Errorf("casting too soon = %+v", r.Data)
		} else {
			wantText(t, r, "Cast again in")
		}
	}
}

func TestSpecialCastMessages(t *testing.T) {
	wantText(t, send(t, richBot(t, 0, `{"casts":403}`), command("fish", "")), "404", "Fish Not Found")
	wantText(t, send(t, richBot(t, 0, `{"rock_left":1}`), command("fish", "")), "Pebble", "It Was an Egg")
	wantText(t, send(t, richBot(t, 0, `{"casts":199}`), command("fish", "")), "Cast number 200")
}

func TestSellAndBalance(t *testing.T) {
	b := richBot(t, 100, `{}`)
	wantText(t, send(t, b, command("bucket", "")), "Sleepy Carp** ×2", "3 fish worth 117 coins")
	wantText(t, send(t, b, command("sell", `{"name":"fish","type":3,"value":"sleepy-carp"}`)), "Sold 2 fish for 🪙 17", "🪙 117")
	wantText(t, send(t, b, command("sell", `{"name":"fish","type":3,"value":"solar LIONFISH"}`)), "Sold 1 fish", "🪙 217")
	wantText(t, send(t, b, command("sell", `{"name":"fish","type":3,"value":"unicorn"}`)), "don't know that fish")
	wantText(t, send(t, b, press("sell")), "no fish")
	wantText(t, send(t, b, command("bucket", "")), "empty")
	wantText(t, send(t, b, command("balance", "")), "<@ann> has 🪙 217", "Twig Rod")
	wantText(t, send(t, b, command("balance", `{"name":"player","type":6,"value":"bob"}`)), "<@bob> has 🪙 0")
	wantText(t, send(t, b, command("balance", `{"name":"player","type":6,"value":"me"}`)), "economy")

	wantText(t, send(t, richBot(t, 0, `{"magnet":true}`), press("sell")), "Sold 3 fish for 🪙 146", "29 extra")
}

func TestSellSuggestions(t *testing.T) {
	b := richBot(t, 0, `{}`)
	typing := func(s string) []*discordgo.ApplicationCommandOptionChoice {
		r := send(t, b, `{"type":4,"guild_id":"g","member":{"user":{"id":"ann"}},"data":{"id":"1","type":1,"name":"sell","options":[{"name":"fish","type":3,"value":"`+s+`","focused":true}]}}`)
		if r == nil || r.Type != discordgo.InteractionApplicationCommandAutocompleteResult {
			t.Fatalf("typing %q = %+v", s, r)
		}
		return r.Data.Choices
	}
	if got := typing(""); len(got) != 2 {
		t.Errorf("suggests %d kinds, want the 2 she has", len(got))
	}
	if got := typing("LION"); len(got) != 1 || got[0].Value != "solar-lionfish" {
		t.Errorf("typing LION suggests %+v", got)
	}
}

func TestShop(t *testing.T) {
	b := richBot(t, 800, `{}`)
	r := send(t, b, command("shop", ""))
	if !isPrivate(r) {
		t.Error("the shop should be private: its buttons spend your coins")
	}
	enabled := map[string]bool{}
	for _, row := range r.Data.Components {
		for _, c := range row.(discordgo.ActionsRow).Components {
			enabled[c.(discordgo.Button).CustomID] = !c.(discordgo.Button).Disabled
		}
	}
	if !enabled["buy:rod-2"] || enabled["buy:rod-3"] || !enabled["buy:bait"] || enabled["buy:hook"] {
		t.Errorf("with 800 coins the buttons are %v", enabled)
	}

	r = send(t, b, press("buy:rod-2"))
	if r.Type != discordgo.InteractionResponseUpdateMessage {
		t.Error("buying should redraw the shop")
	}
	wantText(t, r, "You bought **Steel Rod**", "🪙 50")
	wantText(t, send(t, b, press("buy:rod-1")), "already have")
	wantText(t, send(t, b, press("buy:bait")), "You need 🪙 25 more")
	wantText(t, send(t, b, press("buy:yacht")), "doesn't sell")
}

func TestBuyEverything(t *testing.T) {
	b := richBot(t, 2_000_000, `{}`)
	for _, item := range game.Items {
		send(t, b, press("buy:"+item.ID))
	}
	for i := 1; i < len(game.Rods); i++ {
		wantText(t, send(t, b, press("buy:"+game.RodID(i))), "You bought")
	}
	for i := 1; i < len(game.Spots); i++ {
		wantText(t, send(t, b, press(fmt.Sprintf("travel:%d", i))), "You unlocked", "you are here")
	}
	wantText(t, send(t, b, press("travel:0")), "You're now at **Backyard Pond**")
	wantText(t, send(t, b, press("travel:x")), "isn't on the map")
	// These are at their longest now.
	for _, name := range []string{"shop", "profile", "balance", "fishdex", "achievements", "travel"} {
		if send(t, b, command(name, "")) == nil {
			t.Errorf("/%s didn't answer", name)
		}
	}
}

func TestGift(t *testing.T) {
	b := richBot(t, 500, `{}`)
	wantText(t, send(t, b, giftTo("bob", 150)), "<@ann> gave <@bob> 🪙 150", "Good Friend")
	wantText(t, send(t, b, giftTo("bob", 1)), "Don't spend it all", "Big Spender")
	wantText(t, send(t, b, giftTo("ann", 5)), "beautiful moment")
	wantText(t, send(t, b, giftTo("robot", 5)), "electricity")
	wantText(t, send(t, b, giftTo("bob", 99999)), "short of being that generous")
	wantText(t, send(t, b, giftTo("bob", -5)), "at least 1")
	wantText(t, send(t, b, giftTo("me", 5)), "shrimp", "Attempted Bribery")
	if strings.Contains(text(send(t, b, giftTo("me", 5))), "Attempted Bribery") {
		t.Error("the bribery badge can be earned twice")
	}
	wantText(t, send(t, b, command("leaderboard", "")), "🥇 <@ann>", "🥈 <@bob> · 🪙 151")
	wantText(t, send(t, b, command("leaderboard", `{"name":"by","type":3,"value":"caught"}`)), "fish")
}

func TestDailyAndQuest(t *testing.T) {
	b := newBot(t)
	wantText(t, send(t, b, command("daily", "")), "🪙 150", "Streak: 1")
	wantText(t, send(t, b, command("daily", "")), "already got")
	wantText(t, send(t, b, command("quest", "")), "0/", "Reward: 🪙 200")
}

func TestAskCod(t *testing.T) {
	b := newBot(t)
	wantText(t, send(t, b, ask("What is the MEANING of life?")), "Forty-two", "Deep Thinker")
	wantText(t, send(t, b, ask("will i win?\\n# big heading")), "> will i win? # big heading\n\n")
	wantText(t, send(t, b, ask("tell me about the lion")), "noon")
}

func TestSecretsStaySecret(t *testing.T) {
	r := send(t, newBot(t), command("achievements", ""))
	for _, a := range game.Achievements {
		if a.Secret == strings.Contains(text(r), a.Name) {
			t.Errorf("%s: secret is %v but it's the other way round in the list", a.Name, a.Secret)
		}
	}
	r = send(t, newBot(t), command("fishdex", ""))
	if got := strings.Count(text(r), "???"); got != len(game.AllSpecies) {
		t.Errorf("fishdex hides %d species, want all %d", got, len(game.AllSpecies))
	}
}

func TestEveryCommandAnswers(t *testing.T) {
	b := newBot(t)
	for _, c := range Commands {
		if send(t, b, command(c.Name, "")) == nil {
			t.Errorf("/%s is registered but has no answer", c.Name)
		}
		if len([]rune(c.Description)) > 100 {
			t.Errorf("/%s: Discord allows 100 characters of description", c.Name)
		}
	}
}

func TestOddInteractions(t *testing.T) {
	b := newBot(t)
	wantText(t, send(t, b, `{"type":2,"user":{"id":"ann"},"data":{"id":"1","name":"fish","type":1}}`), "not in DMs")
	wantText(t, send(t, b, press("catch:1")), "/fish") // a button from the old game
	if r := send(t, b, press("something-else")); r != nil {
		t.Errorf("unknown button = %+v", r)
	}
}

func TestNumber(t *testing.T) {
	for n, want := range map[int]string{0: "0", 999: "999", 1000: "1,000", 1234567: "1,234,567"} {
		if got := number(n); got != want {
			t.Errorf("number(%d) = %s, want %s", n, got, want)
		}
	}
}
