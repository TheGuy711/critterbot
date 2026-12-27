package bot

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"

	"github.com/TheGuy711/critterbot/internal/game"
)

func newBot(t *testing.T) *Bot {
	t.Helper()
	g, err := game.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { g.Close() })
	return New(g)
}

// send decodes JSON shaped like Discord's and returns the bot's response.
func send(t *testing.T, b *Bot, payload string) *discordgo.InteractionResponse {
	t.Helper()
	var i discordgo.Interaction
	if err := json.Unmarshal([]byte(payload), &i); err != nil {
		t.Fatal(err)
	}
	return b.Handle(context.Background(), &i)
}

func command(user, name string) string {
	return `{"type":2,"guild_id":"g","member":{"user":{"id":"` + user + `"}},"data":{"id":"1","name":"` + name + `","type":1}}`
}

func press(user, id string) string {
	return `{"type":3,"guild_id":"g","member":{"user":{"id":"` + user + `"}},"data":{"custom_id":"` + id + `","component_type":2}}`
}

func isWhisper(r *discordgo.InteractionResponse) bool {
	return r != nil && r.Data.Flags&discordgo.MessageFlagsEphemeral != 0
}

func TestExploreThenCatch(t *testing.T) {
	b := newBot(t)
	r := send(t, b, command("ann", "explore"))
	if isWhisper(r) || len(r.Data.Embeds) != 1 || len(r.Data.Components) != 1 {
		t.Fatalf("explore = %+v", r.Data)
	}
	button := r.Data.Components[0].(discordgo.ActionsRow).Components[0].(discordgo.Button)
	if r := send(t, b, command("ann", "explore")); !isWhisper(r) || !strings.Contains(r.Data.Content, "Explore again in") {
		t.Fatalf("second explore = %+v", r.Data)
	}

	// The dice are real here, so let many players try until one succeeds.
	for n := range 500 {
		r := send(t, b, press("p"+strings.Repeat("x", n), button.CustomID))
		if r.Type != discordgo.InteractionResponseUpdateMessage {
			if !isWhisper(r) || !strings.Contains(r.Data.Content, "dodged") {
				t.Fatalf("miss = %+v", r.Data)
			}
			continue
		}
		if !strings.Contains(r.Data.Embeds[0].Description, "Caught by <@p") {
			t.Fatalf("catch = %+v", r.Data.Embeds[0])
		}
		// The button must go: that takes an explicit empty list in the JSON.
		if body, _ := json.Marshal(r.Data); !strings.Contains(string(body), `"components":[]`) {
			t.Fatalf("button not removed: %s", body)
		}
		return
	}
	t.Fatal("nobody caught it in 500 tries")
}

func TestOtherCommands(t *testing.T) {
	b := newBot(t)
	for name, want := range map[string]string{"collection": "/explore", "help": "How to play"} {
		if r := send(t, b, command("ann", name)); !isWhisper(r) || !strings.Contains(r.Data.Content, want) {
			t.Errorf("/%s = %+v", name, r.Data)
		}
	}
	r := send(t, b, command("ann", "creatures"))
	if got := strings.Count(r.Data.Embeds[0].Description, "???"); got != len(game.AllSpecies) {
		t.Errorf("/creatures hides %d species, want all %d", got, len(game.AllSpecies))
	}
	for _, c := range Commands {
		if send(t, b, command("ann", c.Name)) == nil {
			t.Errorf("/%s is registered but has no answer", c.Name)
		}
	}
}

func TestCollectionOfSomeoneElse(t *testing.T) {
	r := send(t, newBot(t), `{"type":2,"guild_id":"g","member":{"user":{"id":"ann"}},
		"data":{"id":"1","name":"collection","type":1,"options":[{"name":"player","type":6,"value":"bob"}]}}`)
	if !strings.Contains(r.Data.Content, "<@bob>") {
		t.Fatalf("got %+v", r.Data)
	}
}

func TestOddInteractions(t *testing.T) {
	b := newBot(t)
	if r := send(t, b, `{"type":2,"user":{"id":"ann"},"data":{"id":"1","name":"explore","type":1}}`); !isWhisper(r) {
		t.Errorf("DM = %+v", r)
	}
	if r := send(t, b, press("ann", "catch:999")); !isWhisper(r) {
		t.Errorf("unknown encounter = %+v", r)
	}
	if r := send(t, b, press("ann", "catch:oops")); !isWhisper(r) {
		t.Errorf("malformed button = %+v", r)
	}
	if r := send(t, b, press("ann", "something-else")); r != nil {
		t.Errorf("foreign button = %+v", r)
	}
}
