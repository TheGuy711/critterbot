package bot

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/bwmarrin/discordgo"

	"github.com/TheGuy711/critterbot/internal/game"
)

func (b *Bot) travel(ctx context.Context, p player, note string) (response, error) {
	a, err := b.game.Angler(ctx, p.guild, p.user)
	if err != nil {
		return nil, err
	}
	var text strings.Builder
	if note != "" {
		text.WriteString(note + "\n\n")
	}
	fmt.Fprintf(&text, "You have %s.\n\n", coins(a.Coins))
	var buttons []discordgo.MessageComponent
	for i, spot := range game.Spots {
		status, button := "unlocked", discordgo.Button{
			Label: spot.Name, Style: discordgo.PrimaryButton, CustomID: travelPrefix + strconv.Itoa(i),
		}
		switch {
		case i == a.Spot:
			status, button.Disabled = "**you are here**", true
		case !a.CanVisit(i):
			status = coins(spot.Price)
			button.Label = "Unlock " + spot.Name
			button.Style, button.Disabled = discordgo.SuccessButton, a.Coins < spot.Price
		}
		buttons = append(buttons, button)
		fmt.Fprintf(&text, "%s **%s** · %s\n-# %s\n", spot.Emoji, spot.Name, status, spot.Blurb)
	}
	return private(say(&discordgo.MessageEmbed{
		Title: "🗺️ Where to?", Description: text.String(), Color: plainColor,
		Footer: &discordgo.MessageEmbedFooter{Text: "Farther away, the fish are worth more"},
	}, buttons...)), nil
}

func (b *Bot) travelTo(ctx context.Context, p player, id string) (response, error) {
	i, err := strconv.Atoi(id)
	if err != nil {
		i = -1 // no such spot
	}
	unlocked, a, err := b.game.Travel(ctx, p.guild, p.user, i)
	var poor *game.TooPoorError
	var note string
	switch {
	case errors.As(err, &poor):
		note = fmt.Sprintf("You need %s more to go there.", coins(poor.Missing))
	case errors.Is(err, game.ErrNoSuchItem):
		note = "That place isn't on the map."
	case err != nil:
		return nil, err
	case unlocked:
		note = fmt.Sprintf("🎉 You unlocked **%s** and went straight there!%s", game.Spots[i].Name, news(a))
	default:
		note = fmt.Sprintf("You're now at **%s**.", game.Spots[i].Name)
	}
	return redraw(b.travel(ctx, p, note))
}

func (b *Bot) daily(ctx context.Context, p player) (response, error) {
	got, a, err := b.game.Daily(ctx, p.guild, p.user)
	next := fmt.Sprintf("<t:%d:R>", b.game.NextDay().Unix())
	if errors.Is(err, game.ErrClaimed) {
		return whisper("You already got today's coins. More " + next + "."), nil
	}
	if err != nil {
		return nil, err
	}
	text := fmt.Sprintf("<@%s> got %s!\n🔥 Streak: %d", p.user, coins(got), a.Streak)
	if a.Streak < 7 {
		text += " · come back tomorrow for more"
	}
	return say(&discordgo.MessageEmbed{
		Title: "🎁 Daily coins", Description: text + news(a), Color: plainColor,
	}), nil
}

func (b *Bot) quest(ctx context.Context, p player) (response, error) {
	a, err := b.game.Angler(ctx, p.guild, p.user)
	if err != nil {
		return nil, err
	}
	q := a.Quest.Quest()
	filled := 10 * a.Quest.Progress / q.Goal
	text := fmt.Sprintf("**%s**\n%s%s %d/%d\n\n", fmt.Sprintf(q.Text, q.Goal),
		strings.Repeat("🟦", filled), strings.Repeat("⬜", 10-filled), a.Quest.Progress, q.Goal)
	if a.Quest.Done() {
		text += "✅ Done!"
	} else {
		text += "Reward: " + coins(a.QuestCoins())
	}
	text += fmt.Sprintf("\nNew quest <t:%d:R>.", b.game.NextDay().Unix())
	return private(say(&discordgo.MessageEmbed{Title: "📜 Today's quest", Description: text, Color: plainColor})), nil
}

func (b *Bot) profile(ctx context.Context, p player) (response, error) {
	a, err := b.game.Angler(ctx, p.guild, p.user)
	if err != nil {
		return nil, err
	}
	dex, err := b.game.Fishdex(ctx, p.guild, p.user)
	if err != nil {
		return nil, err
	}
	caught := 0
	for _, r := range dex {
		caught += r.Caught
	}
	badges := ""
	for _, ach := range game.Achievements {
		if a.Has(ach.ID) {
			badges += ach.Emoji
		}
	}
	if badges == "" {
		badges = "none yet"
	}
	spot := game.Spots[a.Spot]
	text := fmt.Sprintf("<@%s>, %s\n\n%s\n🎣 %s casts, %s fish caught\n📖 %d of %d species\n🧹 %d of %d kinds of junk\n%s At %s\n\n**Gear**\n%s\n\n**Badges**\n%s",
		p.user, title(caught), coins(a.Coins), number(a.Casts), number(caught), len(dex), len(game.AllSpecies),
		len(a.Oddities), len(game.Oddities), spot.Emoji, spot.Name, gear(a), badges)
	return say(&discordgo.MessageEmbed{Title: "Profile", Description: text, Color: plainColor}), nil
}

// title is what the fish call someone who has caught this many.
func title(caught int) string {
	switch {
	case caught == 0:
		return "friend of all fish"
	case caught < 25:
		return "a mild inconvenience to fish"
	case caught < 100:
		return "known to local fish"
	case caught < 500:
		return "wanted in three ponds"
	case caught < 2000:
		return "the reason fish swim in schools"
	}
	return "whom fish do not name"
}

func (b *Bot) gift(ctx context.Context, p player, to string, amount int, toMe, toBot bool) (response, error) {
	switch {
	case toMe:
		a, err := b.game.Award(ctx, p.guild, p.user, game.BotBribe)
		if err != nil {
			return nil, err
		}
		return whisper("I can't be bought. Not with coins, anyway. Do you have any shrimp?" + news(a)), nil
	case toBot:
		return whisper("That's a bot. It would only spend them on electricity."), nil
	case to == p.user:
		return whisper("You hand yourself the coins. You thank yourself. It's a beautiful moment, and nothing happened."), nil
	}
	a, err := b.game.Gift(ctx, p.guild, p.user, to, amount)
	var poor *game.TooPoorError
	switch {
	case errors.As(err, &poor):
		return whisper(fmt.Sprintf("You're %s short of being that generous.", coins(poor.Missing))), nil
	case errors.Is(err, game.ErrBadGift):
		return whisper("Give at least 1 coin."), nil
	case err != nil:
		return nil, err
	}
	text := fmt.Sprintf("<@%s> gave <@%s> %s!", p.user, to, coins(amount))
	if amount == 1 {
		text += " Don't spend it all in one place."
	}
	return say(&discordgo.MessageEmbed{Title: "💝 A gift", Description: text + news(a), Color: plainColor}), nil
}

func (b *Bot) leaderboard(ctx context.Context, p player, by string) (response, error) {
	heading, list, err := "Richest", []game.Rank(nil), error(nil)
	if by == "caught" {
		heading = "Most fish caught"
		list, err = b.game.MostCaught(ctx, p.guild)
	} else {
		list, err = b.game.Richest(ctx, p.guild)
	}
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return whisper("Nobody is on the board yet. That could be you: try /fish."), nil
	}
	var text strings.Builder
	for i, r := range list {
		place := fmt.Sprintf("**%d.**", i+1)
		if i < 3 {
			place = []string{"🥇", "🥈", "🥉"}[i]
		}
		score := number(r.Score) + " fish"
		if by != "caught" {
			score = coins(r.Score)
		}
		fmt.Fprintf(&text, "%s <@%s> · %s\n", place, r.UserID, score)
	}
	return say(&discordgo.MessageEmbed{Title: "🏆 " + heading, Description: text.String(), Color: plainColor}), nil
}

func (b *Bot) achievements(ctx context.Context, p player) (response, error) {
	a, err := b.game.Angler(ctx, p.guild, p.user)
	if err != nil {
		return nil, err
	}
	var text strings.Builder
	have := 0
	for _, ach := range game.Achievements {
		switch {
		case a.Has(ach.ID):
			have++
			fmt.Fprintf(&text, "%s **%s** · %s\n", ach.Emoji, ach.Name, ach.Blurb)
		case ach.Secret:
			text.WriteString("🔒 ??? · it's a secret\n")
		default:
			fmt.Fprintf(&text, "⬜ %s · %s · %s\n", ach.Name, ach.Blurb, coins(ach.Coins))
		}
	}
	return private(say(&discordgo.MessageEmbed{
		Title: "🏅 Achievements", Description: text.String(), Color: plainColor,
		Footer: &discordgo.MessageEmbedFooter{Text: fmt.Sprintf("%d of %d", have, len(game.Achievements))},
	})), nil
}

func (b *Bot) askCod(ctx context.Context, p player, question string) (response, error) {
	answer, achievement := askCod(question)
	var a game.Angler
	if achievement != "" {
		var err error
		if a, err = b.game.Award(ctx, p.guild, p.user, achievement); err != nil {
			return nil, err
		}
	}
	return say(&discordgo.MessageEmbed{
		Title: "🐟 " + codName,
		// One line, so a question can't break out of the quote.
		Description: fmt.Sprintf("> %s\n\n%s%s", strings.Join(strings.Fields(question), " "), answer, news(a)),
		Color:       plainColor,
	}), nil
}
