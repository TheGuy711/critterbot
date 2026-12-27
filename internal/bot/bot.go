// Package bot turns Discord interactions (slash commands and button presses)
// into game actions and back into messages.
package bot

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"

	"github.com/TheGuy711/critterbot/internal/game"
)

// Commands are the slash commands the bot registers in each server.
var Commands = []*discordgo.ApplicationCommand{
	{Name: "explore", Description: "Look for a wild creature"},
	{
		Name: "collection", Description: "See the creatures you've caught",
		Options: []*discordgo.ApplicationCommandOption{{
			Type: discordgo.ApplicationCommandOptionUser, Name: "player", Description: "Look at someone else's collection",
		}},
	},
	{Name: "creatures", Description: "See every creature, and which ones you still need"},
	{Name: "help", Description: "How to play"},
}

const catchPrefix = "catch:"

var rarityColors = map[game.Rarity]int{
	game.Common: 0x8A9A8E, game.Uncommon: 0x3FA66B, game.Rare: 0x3B82C4, game.Legendary: 0xE0A526,
}

const plainColor = 0x5B6EE1

// Bot answers interactions.
type Bot struct{ game *game.Game }

func New(g *game.Game) *Bot { return &Bot{game: g} }

// Handle returns the response to an interaction, or nil if it isn't one the
// bot knows.
func (b *Bot) Handle(ctx context.Context, i *discordgo.Interaction) *discordgo.InteractionResponse {
	if i.Type != discordgo.InteractionApplicationCommand && i.Type != discordgo.InteractionMessageComponent {
		return nil
	}
	if i.GuildID == "" || i.Member == nil || i.Member.User == nil {
		return whisper("I only work inside a server, not in DMs.")
	}
	user := i.Member.User.ID

	var resp *discordgo.InteractionResponse
	var err error
	if i.Type == discordgo.InteractionMessageComponent {
		resp, err = b.press(ctx, i.GuildID, user, i.MessageComponentData().CustomID)
	} else {
		data := i.ApplicationCommandData()
		switch data.Name {
		case "explore":
			resp, err = b.explore(ctx, i.GuildID, user)
		case "collection":
			target := user
			if len(data.Options) > 0 {
				target = data.Options[0].UserValue(nil).ID
			}
			resp, err = b.collection(ctx, i.GuildID, user, target)
		case "creatures":
			resp, err = b.creatures(ctx, i.GuildID, user)
		case "help":
			resp = help()
		}
	}
	if err != nil {
		slog.Error("handle interaction", "guild", i.GuildID, "error", err)
		return whisper("Something went wrong on my side. Try again in a moment.")
	}
	return resp
}

func (b *Bot) explore(ctx context.Context, guild, user string) (*discordgo.InteractionResponse, error) {
	e, err := b.game.Explore(ctx, guild, user)
	var cooldown *game.CooldownError
	if errors.As(err, &cooldown) {
		return whisper(fmt.Sprintf("You're still catching your breath. Explore again in %d s.",
			int(math.Ceil(cooldown.Remaining.Seconds())))), nil
	}
	if err != nil {
		return nil, err
	}
	embed := creatureEmbed(e, fmt.Sprintf("A wild %s appeared!", e.Species.Name))
	embed.Description += fmt.Sprintf("\n\nAnyone can catch it. It runs away <t:%d:R>.", e.ExpiresAt.Unix())
	return &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Embeds: []*discordgo.MessageEmbed{embed},
			Components: []discordgo.MessageComponent{discordgo.ActionsRow{Components: []discordgo.MessageComponent{
				discordgo.Button{Label: "Catch", Style: discordgo.SuccessButton, CustomID: catchPrefix + strconv.FormatInt(e.ID, 10)},
			}}},
		},
	}, nil
}

func (b *Bot) press(ctx context.Context, guild, user, customID string) (*discordgo.InteractionResponse, error) {
	rest, ok := strings.CutPrefix(customID, catchPrefix)
	if !ok {
		return nil, nil
	}
	id, err := strconv.ParseInt(rest, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("button id %q: %w", customID, err)
	}
	r, err := b.game.Catch(ctx, guild, user, id)
	if errors.Is(err, game.ErrNoEncounter) {
		return whisper("That creature is long gone."), nil
	}
	if err != nil {
		return nil, err
	}

	name := r.Encounter.Species.Name
	switch r.Outcome {
	case game.Missed:
		if r.AttemptsLeft == 0 {
			return whisper(fmt.Sprintf("%s dodged! That was your last try.", name)), nil
		}
		return whisper(fmt.Sprintf("%s dodged! Tries left: %d.", name, r.AttemptsLeft)), nil
	case game.NoAttempts:
		return whisper(fmt.Sprintf("You're out of tries for this %s. Maybe a friend can get it.", name)), nil
	case game.Fled:
		return finish(creatureEmbed(r.Encounter, name+" ran away")), nil
	}
	// Caught now, or caught earlier by someone whose message update was lost:
	// either way the message should show who has it.
	embed := creatureEmbed(r.Encounter, name+" was caught!")
	embed.Description += fmt.Sprintf("\n\nCaught by <@%s>.", r.CaughtBy)
	if r.NewSpecies {
		embed.Description += " It's their first one!"
	}
	return finish(embed), nil
}

func (b *Bot) collection(ctx context.Context, guild, user, target string) (*discordgo.InteractionResponse, error) {
	list, err := b.game.Collection(ctx, guild, target)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		if target == user {
			return whisper("You haven't caught anything yet. Try /explore."), nil
		}
		return whisper(fmt.Sprintf("<@%s> hasn't caught anything yet.", target)), nil
	}
	var text strings.Builder
	fmt.Fprintf(&text, "<@%s>'s creatures\n\n", target)
	total := 0
	for _, o := range list {
		total += o.Count
		fmt.Fprintf(&text, "%s **%s** ×%d · best level %d · %s\n",
			o.Species.Emoji, o.Species.Name, o.Count, o.BestLevel, o.Species.Rarity)
	}
	return say(&discordgo.MessageEmbed{
		Title: "Collection", Description: text.String(), Color: plainColor,
		Footer: &discordgo.MessageEmbedFooter{
			Text: fmt.Sprintf("%d caught · %d of %d species", total, len(list), len(game.AllSpecies))},
	}), nil
}

func (b *Bot) creatures(ctx context.Context, guild, user string) (*discordgo.InteractionResponse, error) {
	list, err := b.game.Collection(ctx, guild, user)
	if err != nil {
		return nil, err
	}
	have := map[string]bool{}
	for _, o := range list {
		have[o.Species.ID] = true
	}
	var text strings.Builder
	for _, s := range game.AllSpecies {
		if have[s.ID] {
			fmt.Fprintf(&text, "%s **%s** · %s · %s\n", s.Emoji, s.Name, s.Element, s.Rarity)
		} else {
			fmt.Fprintf(&text, "❔ ??? · %s\n", s.Rarity)
		}
	}
	resp := say(&discordgo.MessageEmbed{
		Title: "All creatures", Description: text.String(), Color: plainColor,
		Footer: &discordgo.MessageEmbedFooter{Text: fmt.Sprintf("You've found %d of %d", len(list), len(game.AllSpecies))},
	})
	resp.Data.Flags = discordgo.MessageFlagsEphemeral
	return resp, nil
}

func help() *discordgo.InteractionResponse {
	return whisper(fmt.Sprintf("**How to play**\n"+
		"`/explore` finds a wild creature. Anyone can press **Catch**, so be quick!\n"+
		"You get %d tries at each creature, and it runs away after %d minutes.\n"+
		"Rarer creatures are harder to catch.\n\n"+
		"`/collection` shows what you've caught.\n"+
		"`/creatures` shows which ones you still need.",
		game.MaxAttempts, int(game.EncounterLength/time.Minute)))
}

func creatureEmbed(e game.Encounter, title string) *discordgo.MessageEmbed {
	s := e.Species
	return &discordgo.MessageEmbed{
		Title:       s.Emoji + " " + title,
		Description: fmt.Sprintf("**%s** · %s · level %d\n*%s*", s.Rarity, s.Element, e.Level, s.Blurb),
		Color:       rarityColors[s.Rarity],
	}
}

// say posts a message everyone sees.
func say(embed *discordgo.MessageEmbed) *discordgo.InteractionResponse {
	return &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{Embeds: []*discordgo.MessageEmbed{embed}},
	}
}

// whisper posts a message only the player sees, without pinging anyone.
func whisper(text string) *discordgo.InteractionResponse {
	return &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: text, Flags: discordgo.MessageFlagsEphemeral,
			AllowedMentions: &discordgo.MessageAllowedMentions{},
		},
	}
}

// finish replaces the encounter message and removes its button.
func finish(embed *discordgo.MessageEmbed) *discordgo.InteractionResponse {
	return &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: &discordgo.InteractionResponseData{
			Embeds:     []*discordgo.MessageEmbed{embed},
			Components: []discordgo.MessageComponent{},
		},
	}
}
