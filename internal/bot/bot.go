// Package bot turns Discord interactions (slash commands and button presses)
// into game actions and back into messages.
package bot

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"math/rand/v2"
	"strconv"
	"strings"

	"github.com/bwmarrin/discordgo"

	"github.com/TheGuy711/critterbot/internal/game"
)

func playerOption(description string, required bool) *discordgo.ApplicationCommandOption {
	return &discordgo.ApplicationCommandOption{
		Type: discordgo.ApplicationCommandOptionUser, Name: "player", Description: description, Required: required,
	}
}

var minGift = 1.0

// Commands are the slash commands the bot registers in each server.
var Commands = []*discordgo.ApplicationCommand{
	{Name: "fish", Description: "Cast your rod and try to catch a fish"},
	{Name: "bucket", Description: "See the fish you haven't sold yet"},
	{
		Name: "sell", Description: "Sell your fish for coins",
		Options: []*discordgo.ApplicationCommandOption{{
			Type: discordgo.ApplicationCommandOptionString, Name: "fish",
			Description: "Sell only this kind (leave empty to sell everything)", Autocomplete: true,
		}},
	},
	{Name: "shop", Description: "Buy rods, boosts, pets and one very normal rock"},
	{Name: "travel", Description: "Go to another fishing spot, with different fish"},
	{Name: "daily", Description: "Collect your free coins for today"},
	{Name: "quest", Description: "See today's quest"},
	{
		Name: "balance", Description: "See your coins, rod and boosts",
		Options: []*discordgo.ApplicationCommandOption{playerOption("Look at someone else", false)},
	},
	{
		Name: "profile", Description: "See your fishing life at a glance",
		Options: []*discordgo.ApplicationCommandOption{playerOption("Look at someone else", false)},
	},
	{
		Name: "gift", Description: "Give coins to a friend",
		Options: []*discordgo.ApplicationCommandOption{
			playerOption("Who gets the coins", true),
			{Type: discordgo.ApplicationCommandOptionInteger, Name: "coins", Description: "How many", Required: true, MinValue: &minGift},
		},
	},
	{
		Name: "leaderboard", Description: "See who's on top in this server",
		Options: []*discordgo.ApplicationCommandOption{{
			Type: discordgo.ApplicationCommandOptionString, Name: "by", Description: "What to rank by (coins if empty)",
			Choices: []*discordgo.ApplicationCommandOptionChoice{{Name: "coins", Value: "coins"}, {Name: "fish caught", Value: "caught"}},
		}},
	},
	{Name: "fishdex", Description: "See every fish you've discovered, and your records"},
	{Name: "achievements", Description: "See your badges. Some are secret"},
	{
		Name: "askcod", Description: "Ask " + codName + " a question",
		Options: []*discordgo.ApplicationCommandOption{{
			Type: discordgo.ApplicationCommandOptionString, Name: "question", Description: "Anything at all",
			Required: true, MaxLength: 200,
		}},
	},
	{Name: "help", Description: "How to play"},
}

// Button IDs.
const (
	fishButton   = "fish"
	sellButton   = "sell"
	buyPrefix    = "buy:"
	travelPrefix = "travel:"
)

var rarityColors = map[game.Rarity]int{
	game.Common: 0x8A9A8E, game.Uncommon: 0x3FA66B, game.Rare: 0x3B82C4, game.Legendary: 0xE0A526,
}

const plainColor = 0x2A8FBD

// Bot answers interactions.
type Bot struct{ game *game.Game }

func New(g *game.Game) *Bot { return &Bot{game: g} }

type response = *discordgo.InteractionResponse

// player is who sent an interaction, and where.
type player struct{ guild, user string }

// Handle returns the response to an interaction, or nil if it isn't one the
// bot knows.
func (b *Bot) Handle(ctx context.Context, i *discordgo.Interaction) response {
	switch i.Type {
	case discordgo.InteractionApplicationCommand, discordgo.InteractionMessageComponent,
		discordgo.InteractionApplicationCommandAutocomplete:
	default:
		return nil
	}
	if i.GuildID == "" || i.Member == nil || i.Member.User == nil {
		if i.Type == discordgo.InteractionApplicationCommandAutocomplete {
			return nil
		}
		return whisper("I only work inside a server, not in DMs.")
	}
	p := player{guild: i.GuildID, user: i.Member.User.ID}

	var resp response
	var err error
	switch i.Type {
	case discordgo.InteractionMessageComponent:
		resp, err = b.press(ctx, p, i.MessageComponentData().CustomID)
	case discordgo.InteractionApplicationCommandAutocomplete:
		resp, err = b.suggest(ctx, p, i.ApplicationCommandData())
		if err != nil {
			slog.Error("autocomplete", "guild", p.guild, "error", err)
			return nil
		}
	default:
		resp, err = b.command(ctx, p, i.AppID, i.ApplicationCommandData())
	}
	if err != nil {
		slog.Error("handle interaction", "guild", p.guild, "error", err)
		return whisper("Something went wrong on my side. Try again in a moment.")
	}
	return resp
}

func (b *Bot) press(ctx context.Context, p player, id string) (response, error) {
	if item, ok := strings.CutPrefix(id, buyPrefix); ok {
		return b.buy(ctx, p, item)
	}
	if spot, ok := strings.CutPrefix(id, travelPrefix); ok {
		return b.travelTo(ctx, p, spot)
	}
	switch {
	case id == fishButton:
		return b.fish(ctx, p)
	case id == sellButton:
		return b.sell(ctx, p, "")
	case strings.HasPrefix(id, "catch:"):
		return whisper("The wild creatures have moved on. It's a fishing game now: try /fish."), nil
	}
	return nil, nil
}

func (b *Bot) command(ctx context.Context, p player, appID string, data discordgo.ApplicationCommandInteractionData) (response, error) {
	options := map[string]*discordgo.ApplicationCommandInteractionDataOption{}
	for _, o := range data.Options {
		options[o.Name] = o
	}
	text := func(name string) string {
		if o := options[name]; o != nil {
			return o.StringValue()
		}
		return ""
	}
	target := p.user
	if o := options["player"]; o != nil {
		target = o.UserValue(nil).ID
	}

	switch data.Name {
	case "fish":
		return b.fish(ctx, p)
	case "bucket":
		return b.bucket(ctx, p)
	case "sell":
		return b.sell(ctx, p, text("fish"))
	case "shop":
		return b.shop(ctx, p, "")
	case "travel":
		return b.travel(ctx, p, "")
	case "daily":
		return b.daily(ctx, p)
	case "quest":
		return b.quest(ctx, p)
	case "balance":
		if target == appID && appID != "" {
			return whisper("I have all the coins. I made them. Please don't tell the economy."), nil
		}
		return b.balance(ctx, player{p.guild, target})
	case "profile":
		if target == appID && appID != "" {
			return whisper("Name: Bot. Hobbies: fish. Fears: also fish."), nil
		}
		return b.profile(ctx, player{p.guild, target})
	case "gift":
		amount := 0
		if o := options["coins"]; o != nil {
			amount = int(o.IntValue())
		}
		isBot := data.Resolved != nil && data.Resolved.Users[target] != nil && data.Resolved.Users[target].Bot
		return b.gift(ctx, p, target, amount, target == appID, isBot)
	case "leaderboard":
		return b.leaderboard(ctx, p, text("by"))
	case "fishdex":
		return b.fishdex(ctx, p)
	case "achievements":
		return b.achievements(ctx, p)
	case "askcod":
		return b.askCod(ctx, p, text("question"))
	case "help":
		return help(), nil
	}
	return nil, nil
}

// news lists what an action earned on the side, one per line.
func news(a game.Angler) string {
	var s string
	if a.QuestReward > 0 {
		s += fmt.Sprintf("\n📜 Daily quest complete! +%s", coins(a.QuestReward))
	}
	for _, ach := range a.Unlocked {
		s += fmt.Sprintf("\n🏅 **%s** %s · %s (+%s)", ach.Name, ach.Emoji, ach.Blurb, coins(ach.Coins))
	}
	return s
}

func (b *Bot) fish(ctx context.Context, p player) (response, error) {
	r, err := b.game.Cast(ctx, p.guild, p.user)
	var cooldown *game.CooldownError
	if errors.As(err, &cooldown) {
		return whisper(fmt.Sprintf("Your line is still drying. Cast again in %d s.",
			int(math.Ceil(cooldown.Remaining.Seconds())))), nil
	}
	if err != nil {
		return nil, err
	}

	embed := &discordgo.MessageEmbed{Color: plainColor}
	switch {
	case r.NotFound:
		embed.Title = "🚫 Error 404: fish not found"
		embed.Description = fmt.Sprintf("<@%s> cast into a part of the lake that hasn't been programmed yet.", p.user)
	case r.Oddity != nil:
		embed.Title = fmt.Sprintf("%s %s", r.Oddity.Emoji, r.Oddity.Name)
		embed.Description = fmt.Sprintf("<@%s> caught something! It's not a fish.\n*%s*", p.user, r.Oddity.Blurb)
		if r.Oddity.ID == game.Bottle {
			embed.Description += fmt.Sprintf("\n> %s", pick(bottleNotes))
		}
		embed.Description += fmt.Sprintf("\n\nSold it for %s.", coins(r.Oddity.Coins))
	case len(r.Fish) == 0:
		embed.Title = "💨 It got away!"
		embed.Description = fmt.Sprintf("<@%s> %s", p.user, pick(missLines))
	default:
		s := r.Fish[0].Species
		embed.Title = fmt.Sprintf("%s %s", s.Emoji, s.Name)
		embed.Color = rarityColors[s.Rarity]
		embed.Description = fmt.Sprintf("<@%s> caught a **%s** fish!\n*%s*\n", p.user, strings.ToLower(s.Rarity.String()), s.Blurb)
		if r.CatSaved {
			embed.Description += "\n🐈 It got away, but not from your cat!"
		}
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
		if r.CatAte {
			embed.Description += "\n😼 And then your cat ate it. The whole thing. It looks pleased."
		}
	}
	if r.DuckCoins > 0 {
		embed.Description += fmt.Sprintf("\n🦆 %s %s.", pick(duckLines), coins(r.DuckCoins))
	}
	if r.Hatched {
		embed.Description += "\n\n🥚 **Your Suspicious Rock is shaking...** it was an egg! " +
			"A tiny dragon climbs out. You name it **Pebble** 🐲. It makes you a little luckier, forever."
	}
	embed.Description += news(r.Angler)

	footer := fmt.Sprintf("%s · %s", game.Spots[r.Angler.Spot].Name, game.Rods[r.Angler.Rod].Name)
	for _, boost := range boosts(r.Angler) {
		footer += " · " + boost
	}
	switch {
	case r.Angler.Casts%100 == 0:
		footer += fmt.Sprintf("\nCast number %s. The fish held a meeting about you.", number(r.Angler.Casts))
	case rand.IntN(25) == 0:
		footer += "\n" + pick(quips)
	}
	embed.Footer = &discordgo.MessageEmbedFooter{Text: footer}
	return say(embed, discordgo.Button{Label: "Fish", Style: discordgo.PrimaryButton, CustomID: fishButton}), nil
}

// boosts lists the temporary boosts a player has left.
func boosts(a game.Angler) []string {
	var list []string
	for _, b := range []struct {
		name string
		left int
	}{{"Lucky Bait", a.BaitCasts}, {"Fish Food", a.Food}, {"Quick Reel", a.ReelCasts}} {
		if b.left > 0 {
			list = append(list, fmt.Sprintf("%s: %d casts left", b.name, b.left))
		}
	}
	return list
}

func (b *Bot) bucket(ctx context.Context, p player) (response, error) {
	list, err := b.game.Bucket(ctx, p.guild, p.user)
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

// suggest completes the fish option of /sell with fish the player has.
func (b *Bot) suggest(ctx context.Context, p player, data discordgo.ApplicationCommandInteractionData) (response, error) {
	typed := ""
	for _, o := range data.Options {
		if o.Focused {
			typed = strings.ToLower(o.StringValue())
		}
	}
	list, err := b.game.Bucket(ctx, p.guild, p.user)
	if err != nil {
		return nil, err
	}
	choices := []*discordgo.ApplicationCommandOptionChoice{}
	for _, h := range list {
		// Discord takes at most 25.
		if len(choices) < 25 && strings.Contains(strings.ToLower(h.Species.Name), typed) {
			choices = append(choices, &discordgo.ApplicationCommandOptionChoice{
				Name:  fmt.Sprintf("%s ×%d (%s coins)", h.Species.Name, h.Count, number(h.Value)),
				Value: h.Species.ID,
			})
		}
	}
	return &discordgo.InteractionResponse{
		Type: discordgo.InteractionApplicationCommandAutocompleteResult,
		Data: &discordgo.InteractionResponseData{Choices: choices},
	}, nil
}

func (b *Bot) sell(ctx context.Context, p player, fish string) (response, error) {
	species := ""
	if fish = strings.TrimSpace(fish); fish != "" {
		// Usually an ID from suggest, but people can also type a name.
		for _, s := range game.AllSpecies {
			if s.ID == fish || strings.EqualFold(s.Name, fish) {
				species = s.ID
			}
		}
		if species == "" {
			return whisper("I don't know that fish. Pick one from the list, or leave it empty to sell everything."), nil
		}
	}
	sale, err := b.game.Sell(ctx, p.guild, p.user, species)
	if err != nil {
		return nil, err
	}
	if sale.Count == 0 {
		return whisper("You have no fish like that to sell. Try /fish."), nil
	}
	text := fmt.Sprintf("Sold %d fish for %s", sale.Count, coins(sale.Coins))
	if sale.Bonus > 0 {
		text += fmt.Sprintf(" (🧲 %s extra)", number(sale.Bonus))
	}
	return whisper(fmt.Sprintf("%s. You now have %s.%s", text, coins(sale.Angler.Coins), news(sale.Angler))), nil
}

// shop shows what's for sale, with note on top (such as what was just bought).
func (b *Bot) shop(ctx context.Context, p player, note string) (response, error) {
	a, err := b.game.Angler(ctx, p.guild, p.user)
	if err != nil {
		return nil, err
	}
	var text strings.Builder
	if note != "" {
		text.WriteString(note + "\n\n")
	}
	fmt.Fprintf(&text, "You have %s.\n\n**Rods**\n", coins(a.Coins))
	var rods, items []discordgo.MessageComponent
	for i := a.Rod; i < len(game.Rods); i++ {
		if i > a.Rod+4 {
			text.WriteString("-# Better rods are in the back. Keep fishing.\n")
			break
		}
		rod, price := game.Rods[i], "**yours**"
		if i > a.Rod {
			price = coins(rod.Price)
			rods = append(rods, buyButton(rod.Name, game.RodID(i), a.Coins >= rod.Price))
		}
		fmt.Fprintf(&text, "%s %s · %s\n-# catches %.0f%% of the time, %.1f%% of catches are legendary\n",
			rod.Emoji, rod.Name, price, rod.Catch*100, game.Odds(rod.Luck)[game.Legendary]*100)
	}
	text.WriteString("\n**Everything else**\n")
	for _, item := range game.Items {
		price, name, emoji, blurb := coins(item.Price), item.Name, item.Emoji, item.Blurb
		if a.Owns(item.ID) {
			price = "**yours**"
			if item.ID == game.Rock {
				name, emoji, blurb = rockNow(a)
			}
		} else {
			items = append(items, buyButton(item.Name, item.ID, a.Coins >= item.Price))
		}
		fmt.Fprintf(&text, "%s %s · %s\n-# %s\n", emoji, name, price, blurb)
	}
	resp := private(say(&discordgo.MessageEmbed{Title: "🏪 Tackle shop", Description: text.String(), Color: plainColor}))
	addRows(resp, rods)
	addRows(resp, items)
	return resp, nil
}

// rockNow describes a rock somebody owns.
func rockNow(a game.Angler) (name, emoji, blurb string) {
	switch {
	case a.Dragon:
		return "Pebble", "🐲", "+10% luck. Was never a rock"
	case a.RockLeft <= 10:
		return "Suspicious Rock", "🥚", "it's warm, and something is scratching"
	case a.RockLeft <= 30:
		return "Suspicious Rock", "🥚", "did it just move?"
	}
	return "Suspicious Rock", "🥚", "still a rock"
}

// addRows adds buttons under a message, five to a row, which is Discord's limit.
func addRows(resp response, buttons []discordgo.MessageComponent) {
	for len(buttons) > 0 {
		n := min(5, len(buttons))
		resp.Data.Components = append(resp.Data.Components, discordgo.ActionsRow{Components: buttons[:n]})
		buttons = buttons[n:]
	}
}

func buyButton(name, id string, affordable bool) discordgo.Button {
	return discordgo.Button{
		Label: name, Style: discordgo.SuccessButton, CustomID: buyPrefix + id, Disabled: !affordable,
	}
}

func (b *Bot) buy(ctx context.Context, p player, id string) (response, error) {
	name, a, err := b.game.Buy(ctx, p.guild, p.user, id)
	note := fmt.Sprintf("✅ You bought **%s**!%s", name, news(a))
	if err == nil && id == game.Rock {
		note = "✅ You bought **a rock**. The shopkeeper won't look you in the eye."
	}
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
	return redraw(b.shop(ctx, p, note))
}

// redraw makes a response replace the message whose button was pressed.
func redraw(resp response, err error) (response, error) {
	if err != nil {
		return nil, err
	}
	resp.Type = discordgo.InteractionResponseUpdateMessage
	return resp, nil
}

func (b *Bot) balance(ctx context.Context, p player) (response, error) {
	a, err := b.game.Angler(ctx, p.guild, p.user)
	if err != nil {
		return nil, err
	}
	text := fmt.Sprintf("<@%s> has %s.\n\n%s", p.user, coins(a.Coins), gear(a))
	return say(&discordgo.MessageEmbed{Title: "Balance", Description: text, Color: plainColor}), nil
}

// gear lists everything a player has equipped, one per line.
func gear(a game.Angler) string {
	rod := game.Rods[a.Rod]
	text := fmt.Sprintf("%s %s", rod.Emoji, rod.Name)
	for _, item := range game.Items {
		if !a.Owns(item.ID) {
			continue
		}
		name, emoji := item.Name, item.Emoji
		if item.ID == game.Rock {
			name, emoji, _ = rockNow(a)
		}
		text += fmt.Sprintf("\n%s %s", emoji, name)
	}
	for _, boost := range boosts(a) {
		text += "\n⏳ " + boost
	}
	return text
}

func (b *Bot) fishdex(ctx context.Context, p player) (response, error) {
	list, err := b.game.Fishdex(ctx, p.guild, p.user)
	if err != nil {
		return nil, err
	}
	records := map[string]game.Record{}
	for _, r := range list {
		records[r.Species.ID] = r
	}
	var text strings.Builder
	spot := -1
	for _, s := range game.AllSpecies {
		if s.Spot != spot {
			spot = s.Spot
			fmt.Fprintf(&text, "\n%s **%s**\n", game.Spots[spot].Emoji, game.Spots[spot].Name)
		}
		if r, ok := records[s.ID]; ok {
			fmt.Fprintf(&text, "%s %s · %s · ×%d · best %s\n", s.Emoji, s.Name, s.Rarity, r.Caught, weight(r.BestGrams))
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
		"3. `/shop` sells better rods, boosts and pets.\n" +
		"4. `/travel` unlocks new spots with stranger, more valuable fish.\n\n" +
		"**Free coins:** `/daily`, `/quest`, `/achievements`\n" +
		"**You:** `/balance`, `/profile`, `/fishdex`\n" +
		"**Friends:** `/leaderboard`, `/gift`\n" +
		"**Wisdom:** `/askcod`\n\n" +
		"-# There are secrets. The cod won't talk. The rock might.")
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
	switch {
	case grams < 1000:
		return fmt.Sprintf("%d g", grams)
	case grams < 1_000_000:
		return fmt.Sprintf("%.1f kg", float64(grams)/1000)
	}
	return fmt.Sprintf("%.1f tonnes", float64(grams)/1_000_000)
}

// say posts a message everyone sees, with buttons under it if any are given.
func say(embed *discordgo.MessageEmbed, buttons ...discordgo.MessageComponent) response {
	resp := &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Embeds: []*discordgo.MessageEmbed{embed}, Components: []discordgo.MessageComponent{},
		},
	}
	addRows(resp, buttons)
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
