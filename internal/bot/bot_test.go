package bot

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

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

// richBot returns a bot whose save file has ann with some coins and fish.
func richBot(t *testing.T, coins int) *Bot {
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
		INSERT INTO anglers VALUES ('g', 'ann', ?, 0, 0, 0, 0, 0);
		INSERT INTO fish (guild_id, user_id, species, grams, value) VALUES
			('g', 'ann', 'sleepy-carp', 2500, 8), ('g', 'ann', 'sleepy-carp', 2600, 9), ('g', 'ann', 'solar-lionfish', 12000, 1600);`,
		coins); err != nil {
		t.Fatal(err)
	}
	db.Close()
	return openBot(t, path)
}

// send decodes JSON shaped like Discord's and returns the bot's response.
func send(t *testing.T, b *Bot, payload string) response {
	t.Helper()
	var i discordgo.Interaction
	if err := json.Unmarshal([]byte(payload), &i); err != nil {
		t.Fatal(err)
	}
	return b.Handle(context.Background(), &i)
}

func command(name, options string) string {
	return `{"type":2,"guild_id":"g","member":{"user":{"id":"ann"}},"data":{"id":"1","type":1,"name":"` + name + `","options":[` + options + `]}}`
}

func press(id string) string {
	return `{"type":3,"guild_id":"g","member":{"user":{"id":"ann"}},"data":{"component_type":2,"custom_id":"` + id + `"}}`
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
	wantText(t, r, "<@ann>", "Twig Rod")
	for _, again := range []string{command("fish", ""), press("fish")} {
		if r := send(t, b, again); !isPrivate(r) {
			t.Errorf("casting too soon = %+v", r.Data)
		} else {
			wantText(t, r, "Cast again in")
		}
	}
}

func TestSellAndBalance(t *testing.T) {
	b := richBot(t, 100)
	wantText(t, send(t, b, command("bucket", "")), "Sleepy Carp** ×2", "3 fish worth 1,617 coins")
	wantText(t, send(t, b, command("sell", `{"name":"fish","type":3,"value":"sleepy-carp"}`)), "Sold 2 fish for 🪙 17", "🪙 117")
	wantText(t, send(t, b, press("sell")), "Sold 1 fish", "🪙 1,717")
	wantText(t, send(t, b, command("sell", "")), "no fish")
	wantText(t, send(t, b, command("bucket", "")), "empty")
	wantText(t, send(t, b, command("balance", "")), "<@ann> has 🪙 1,717", "Twig Rod")
	wantText(t, send(t, b, command("balance", `{"name":"player","type":6,"value":"bob"}`)), "<@bob> has 🪙 0")
}

func TestShop(t *testing.T) {
	b := richBot(t, 800)
	r := send(t, b, command("shop", ""))
	if !isPrivate(r) {
		t.Error("the shop should be private: its buttons spend your coins")
	}
	enabled := map[string]bool{}
	for _, row := range r.Data.Components {
		buttons := row.(discordgo.ActionsRow).Components
		if len(buttons) > 5 {
			t.Errorf("%d buttons in a row; Discord allows 5", len(buttons))
		}
		for _, c := range buttons {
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

func TestShopWithEverythingOwned(t *testing.T) {
	b := richBot(t, 1_000_000)
	send(t, b, press("buy:hook"))
	r := send(t, b, press("buy:rod-5"))
	body, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	// Discord rejects an empty button row.
	if strings.Contains(string(body), `"components":[]`) || strings.Contains(string(body), `"components":null`) {
		t.Errorf("empty row: %s", body)
	}
}

func TestFishdexHidesTheRest(t *testing.T) {
	r := send(t, newBot(t), command("fishdex", ""))
	if got := strings.Count(text(r), "???"); got != len(game.AllSpecies) {
		t.Errorf("hides %d species, want all %d", got, len(game.AllSpecies))
	}
}

func TestEveryCommandAnswers(t *testing.T) {
	b := newBot(t)
	for _, c := range Commands {
		if send(t, b, command(c.Name, "")) == nil {
			t.Errorf("/%s is registered but has no answer", c.Name)
		}
		if len(c.Description) > 100 {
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
