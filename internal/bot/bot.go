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

	"github.com/bwmarrin/discordgo"

	"github.com/TheGuy711/critterbot/internal/game"
)

// Commands are the slash commands the bot registers in each server.
var Commands = []*discordgo.ApplicationCommand{
	{Name: "fish", Description: "Cast your rod and try to catch a fish"},
	{Name: "bucket", Description: "See the fish you haven't sold yet"},
	{
		Name: "sell", Description: "Sell your fish for coins",
		Options: []*discordgo.ApplicationCommandOption{{
			Type: discordgo.ApplicationCommandOptionString, Name: "fish",
			Description: "Sell only this kind (leave empty to sell everything)", Choices: speciesChoices(),
		}},
	},
	{Name: "shop", Description: "Buy better rods, lucky bait and more"},
	{
		Name: "balance", Description: "See your coins, rod and boosts",
		Options: []*discordgo.ApplicationCommandOption{{
			Type: discordgo.ApplicationCommandOptionUser, Name: "player", Description: "Look at someone else",
		}},
	},
	{Name: "fishdex", Description: "See every fish you've discovered, and your records"},
	{Name: "help", Description: "How to play"},
}

func speciesChoices() []*discordgo.ApplicationCommandOptionChoice {
	var choices []*discordgo.ApplicationCommandOptionChoice
	for _, s := range game.AllSpecies {
		choices = append(choices, &discordgo.ApplicationCommandOptionChoice{Name: s.Name, Value: s.ID})
	}
	return choices
}

// Button IDs.
const (
	fishButton = "fish"
	sellButton = "sell"
	buyPrefix  = "buy:"
)

var rarityColors = map[game.Rarity]int{
	game.Common: 0x8A9A8E, game.Uncommon: 0x3FA66B, game.Rare: 0x3B82C4, game.Legendary: 0xE0A526,
}

const plainColor = 0x2A8FBD

// Bot answers interactions.
type Bot struct{ game *game.Game }

func New(g *game.Game) *Bot { return &Bot{game: g} }

type response = *discordgo.InteractionResponse

// Handle returns the response to an interaction, or nil if it isn't one the
// bot knows.
func (b *Bot) Handle(ctx context.Context, i *discordgo.Interaction) response {
	if i.Type != discordgo.InteractionApplicationCommand && i.Type != discordgo.InteractionMessageComponent {
		return nil
	}
	if i.GuildID == "" || i.Member == nil || i.Member.User == nil {
		return whisper("I only work inside a server, not in DMs.")
	}
	guild, user := i.GuildID, i.Member.User.ID

	var resp response
	var err error
	if i.Type == discordgo.InteractionMessageComponent {
		id := i.MessageComponentData().CustomID
		switch {
		case id == fishButton:
			resp, err = b.fish(ctx, guild, user)
		case id == sellButton:
			resp, err = b.sell(ctx, guild, user, "")
		case strings.HasPrefix(id, buyPrefix):
			resp, err = b.buy(ctx, guild, user, strings.TrimPrefix(id, buyPrefix))
		case strings.HasPrefix(id, "catch:"):
			resp = whisper("The wild creatures have moved on. It's a fishing game now: try /fish.")
		}
	} else {
		data := i.ApplicationCommandData()
		var option *discordgo.ApplicationCommandInteractionDataOption
		if len(data.Options) > 0 {
			option = data.Options[0]
		}
		switch data.Name {
		case "fish":
			resp, err = b.fish(ctx, guild, user)
		case "bucket":
			resp, err = b.bucket(ctx, guild, user)
		case "sell":
			species := ""
			if option != nil {
				species = option.StringValue()
			}
			resp, err = b.sell(ctx, guild, user, species)
		case "shop":
			resp, err = b.shop(ctx, guild, user, "")
		case "balance":
			target := user
			if option != nil {
				target = option.UserValue(nil).ID
			}
			resp, err = b.balance(ctx, guild, target)
		case "fishdex":
			resp, err = b.fishdex(ctx, guild, user)
		case "help":
			resp = help()
		}
	}
	if err != nil {
		slog.Error("handle interaction", "guild", guild, "error", err)
		return whisper("Something went wrong on my side. Try again in a moment.")
	}
	return resp
}

func (b *Bot) fish(ctx context.Context, guild, user string) (response, error) {
	r, err := b.game.Cast(ctx, guild, user)
	var cooldown *game.CooldownError
	if errors.As(err, &cooldown) {
		return whisper(fmt.Sprintf("Your line is still drying. Cast again in %d s.",
			int(math.Ceil(cooldown.Remaining.Seconds())))), nil
	}
	if err != nil {
		return nil, err
	}

	embed := &discordgo.MessageEmbed{Color: plainColor}
	if len(r.Fish) == 0 {
		embed.Title = "💨 It got away!"
		embed.Description = fmt.Sprintf("<@%s> felt a tug, and then nothing.", user)
	} else {
		s := r.Fish[0].Species
		embed.Title = fmt.Sprintf("%s %s", s.Emoji, s.Name)
		embed.Color = rarityColors[s.Rarity]
		embed.Description = fmt.Sprintf("<@%s> caught a **%s** fish!\n*%s*\n", user, strings.ToLower(s.Rarity.String()), s.Blurb)
		if len(r.Fish) > 1 {
			embed.Description += "\n🪝 **Double Hook!** Two at once!"
		}
		for _, f := range r.Fish {
			embed.Description += fmt.Sprintf("\n⚖️ %s · worth %s", weight(f.Grams), coins(f.Value))
		}
		if r.NewSpecies {
			embed.Description += "\n✨ New discovery!"
		}
		if r.NewRecord {
			embed.Description += "\n🏆 New personal record!"
		}
	}
	footer := game.Rods[r.Angler.Rod].Name
	if r.Angler.BaitCasts > 0 {
		footer += fmt.Sprintf(" · Lucky Bait: %d casts left", r.Angler.BaitCasts)
	}
	if r.Angler.ReelCasts > 0 {
		footer += fmt.Sprintf(" · Quick Reel: %d casts left", r.Angler.ReelCasts)
	}
	embed.Footer = &discordgo.MessageEmbedFooter{Text: footer}
	return say(embed, discordgo.Button{Label: "Fish", Style: discordgo.PrimaryButton, CustomID: fishButton}), nil
}

func (b *Bot) bucket(ctx context.Context, guild, user string) (response, error) {
	list, err := b.game.Bucket(ctx, guild, user)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return whisper("Your bucket is empty. Try /fish."), nil
	}
	var text strings.Builder
	count, value := 0, 0
	for _, h := range list {
		count += h.Count
		value += h.Value
		fmt.Fprintf(&text, "%s **%s** ×%d · %s\n", h.Species.Emoji, h.Species.Name, h.Count, coins(h.Value))
	}
	return private(say(&discordgo.MessageEmbed{
		Title: "🪣 Your bucket", Description: text.String(), Color: plainColor,
		Footer: &discordgo.MessageEmbedFooter{Text: fmt.Sprintf("%d fish worth %s coins", count, number(value))},
	}, discordgo.Button{Label: "Sell everything", Style: discordgo.SuccessButton, CustomID: sellButton})), nil
}

func (b *Bot) sell(ctx context.Context, guild, user, species string) (response, error) {
	sale, err := b.game.Sell(ctx, guild, user, species)
	if err != nil {
		return nil, err
	}
	if sale.Count == 0 {
		return whisper("You have no fish like that to sell. Try /fish."), nil
	}
	return whisper(fmt.Sprintf("Sold %d fish for %s. You now have %s.",
		sale.Count, coins(sale.Coins), coins(sale.Balance))), nil
}

// shop shows what's for sale, with note on top (such as what was just bought).
func (b *Bot) shop(ctx context.Context, guild, user, note string) (response, error) {
	a, err := b.game.Angler(ctx, guild, user)
	if err != nil {
		return nil, err
	}
	var text strings.Builder
	if note != "" {
		text.WriteString(note + "\n\n")
	}
	fmt.Fprintf(&text, "You have %s.\n\n**Rods**\n", coins(a.Coins))
	var rodButtons, itemButtons []discordgo.MessageComponent
	for i, rod := range game.Rods {
		price := coins(rod.Price)
		switch {
		case i == a.Rod:
			price = "**yours**"
		case i < a.Rod:
			continue
		default:
			rodButtons = append(rodButtons, buyButton(rod.Name, game.RodID(i), a.Coins >= rod.Price))
		}
		fmt.Fprintf(&text, "%s %s · %s\n-# catches %.0f%% of the time, %.1f%% of catches are legendary\n",
			rod.Emoji, rod.Name, price, rod.Catch*100, game.Odds(rod.Luck)[game.Legendary]*100)
	}
	text.WriteString("\n**Boosts**\n")
	for _, item := range game.Items {
		price := coins(item.Price)
		owned := item.ID == game.DoubleHook && a.DoubleHook
		if owned {
			price = "**yours**"
		} else {
			itemButtons = append(itemButtons, buyButton(item.Name, item.ID, a.Coins >= item.Price))
		}
		fmt.Fprintf(&text, "%s %s · %s\n-# %s\n", item.Emoji, item.Name, price, item.Blurb)
	}
	resp := private(say(&discordgo.MessageEmbed{Title: "🏪 Tackle shop", Description: text.String(), Color: plainColor}))
	for _, row := range [][]discordgo.MessageComponent{rodButtons, itemButtons} {
		if len(row) > 0 {
			resp.Data.Components = append(resp.Data.Components, discordgo.ActionsRow{Components: row})
		}
	}
	return resp, nil
}

func buyButton(name, id string, affordable bool) discordgo.Button {
	return discordgo.Button{
		Label: name, Style: discordgo.SuccessButton, CustomID: buyPrefix + id, Disabled: !affordable,
	}
}

func (b *Bot) buy(ctx context.Context, guild, user, id string) (response, error) {
	name, err := b.game.Buy(ctx, guild, user, id)
	note := fmt.Sprintf("✅ You bought **%s**!", name)
	var poor *game.TooPoorError
	switch {
	case errors.As(err, &poor):
		note = fmt.Sprintf("You need %s more for **%s**.", coins(poor.Missing), name)
	case errors.Is(err, game.ErrOwned):
		note = "You already have that, or something better."
	case errors.Is(err, game.ErrNoSuchItem):
		note = "The shop doesn't sell that anymore."
	case err != nil:
		return nil, err
	}
	resp, err := b.shop(ctx, guild, user, note)
	if err != nil {
		return nil, err
	}
	resp.Type = discordgo.InteractionResponseUpdateMessage // redraw the shop in place
	return resp, nil
}

func (b *Bot) balance(ctx context.Context, guild, target string) (response, error) {
	a, err := b.game.Angler(ctx, guild, target)
	if err != nil {
		return nil, err
	}
	rod := game.Rods[a.Rod]
	text := fmt.Sprintf("<@%s> has %s.\n\n%s %s", target, coins(a.Coins), rod.Emoji, rod.Name)
	if a.BaitCasts > 0 {
		text += fmt.Sprintf("\n🍀 Lucky Bait for %d more casts", a.BaitCasts)
	}
	if a.ReelCasts > 0 {
		text += fmt.Sprintf("\n⏩ Quick Reel for %d more casts", a.ReelCasts)
	}
	if a.DoubleHook {
		text += "\n🪝 Double Hook"
	}
	return say(&discordgo.MessageEmbed{Title: "Balance", Description: text, Color: plainColor}), nil
}

func (b *Bot) fishdex(ctx context.Context, guild, user string) (response, error) {
	list, err := b.game.Fishdex(ctx, guild, user)
	if err != nil {
		return nil, err
	}
	records := map[string]game.Record{}
	for _, r := range list {
		records[r.Species.ID] = r
	}
	var text strings.Builder
	for _, s := range game.AllSpecies {
		if r, ok := records[s.ID]; ok {
			fmt.Fprintf(&text, "%s **%s** · %s · caught %d · best %s\n", s.Emoji, s.Name, s.Rarity, r.Caught, weight(r.BestGrams))
		} else {
			fmt.Fprintf(&text, "❔ ??? · %s\n", s.Rarity)
		}
	}
	return private(say(&discordgo.MessageEmbed{
		Title: "📖 Fishdex", Description: text.String(), Color: plainColor,
		Footer: &discordgo.MessageEmbedFooter{Text: fmt.Sprintf("You've discovered %d of %d", len(list), len(game.AllSpecies))},
	})), nil
}

func help() response {
	return whisper("**How to play**\n" +
		"1. `/fish` casts your rod. Sometimes the fish gets away.\n" +
		"2. `/sell` turns your fish into coins. `/bucket` shows what you're holding.\n" +
		"3. `/shop` sells better rods, which catch more fish and rarer ones, plus lucky bait and other boosts.\n\n" +
		"`/balance` shows your coins and gear.\n" +
		"`/fishdex` shows every fish you've discovered and your biggest catches.")
}

func coins(n int) string { return "🪙 " + number(n) }

// number formats 12345 as 12,345.
func number(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func weight(grams int) string {
	if grams < 1000 {
		return fmt.Sprintf("%d g", grams)
	}
	return fmt.Sprintf("%.1f kg", float64(grams)/1000)
}

// say posts a message everyone sees, with buttons under it if any are given.
func say(embed *discordgo.MessageEmbed, buttons ...discordgo.MessageComponent) response {
	resp := &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Embeds: []*discordgo.MessageEmbed{embed}, Components: []discordgo.MessageComponent{},
		},
	}
	if len(buttons) > 0 {
		resp.Data.Components = append(resp.Data.Components, discordgo.ActionsRow{Components: buttons})
	}
	return resp
}

// private makes a response visible only to the player.
func private(resp response) response {
	resp.Data.Flags = discordgo.MessageFlagsEphemeral
	return resp
}

// whisper answers with text only the player sees, without pinging anyone.
func whisper(text string) response {
	return private(&discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{Content: text, AllowedMentions: &discordgo.MessageAllowedMentions{}},
	})
}
