// Command critterbot runs the Discord bot.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/joho/godotenv"

	"github.com/TheGuy711/critterbot/internal/bot"
	"github.com/TheGuy711/critterbot/internal/game"
)

func main() {
	if err := run(); err != nil {
		slog.Error("critterbot stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	_ = godotenv.Load()
	token := os.Getenv("DISCORD_TOKEN")
	if token == "" {
		return errors.New("DISCORD_TOKEN is empty; put your bot's token in .env")
	}
	path := os.Getenv("DATABASE_PATH")
	if path == "" {
		path = "critterbot.db"
	}
	g, err := game.Open(path)
	if err != nil {
		return err
	}
	defer g.Close()
	b := bot.New(g)

	session, err := discordgo.New("Bot " + token)
	if err != nil {
		return err
	}
	// Commands and buttons need no access to people's messages.
	session.Identify.Intents = discordgo.IntentsGuilds

	session.AddHandler(func(s *discordgo.Session, r *discordgo.Ready) {
		slog.Info("connected to Discord", "bot", r.User.Username, "servers", len(r.Guilds))
		fmt.Printf("\nAdd the bot to a server with this link:\n"+
			"https://discord.com/oauth2/authorize?client_id=%s&scope=bot+applications.commands&permissions=0\n\n", r.Application.ID)
	})
	// Discord sends this for every server on connect, and when the bot is
	// added to a new one. Server commands show up at once.
	session.AddHandler(func(s *discordgo.Session, e *discordgo.GuildCreate) {
		if _, err := s.ApplicationCommandBulkOverwrite(s.State.Application.ID, e.ID, bot.Commands); err != nil {
			slog.Error("register commands", "server", e.Name, "error", err)
			return
		}
		slog.Info("ready in server", "server", e.Name)
	})
	session.AddHandler(func(s *discordgo.Session, i *discordgo.InteractionCreate) {
		// Discord drops the interaction if it isn't answered within 3 s.
		ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
		defer cancel()
		resp := b.Handle(ctx, i.Interaction)
		if resp == nil {
			return
		}
		if err := s.InteractionRespond(i.Interaction, resp); err != nil {
			slog.Error("respond", "error", err)
		}
	})

	if err := session.Open(); err != nil {
		return fmt.Errorf("connect to Discord (is the token right?): %w", err)
	}
	defer session.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	slog.Info("running; press Ctrl+C to stop")
	<-ctx.Done()
	slog.Info("stopping")
	return nil
}
