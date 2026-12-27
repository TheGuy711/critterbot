# critterbot

A Discord bot for collecting creatures with your friends. Explore to find a
wild creature, then race to catch it before someone else does or it runs away.

| Command | What it does |
| --- | --- |
| `/explore` | Find a wild creature (every 30 seconds per player) |
| `/collection [player]` | See what you or a friend has caught |
| `/creatures` | See which species you still need |
| `/help` | How to play |

There are 12 original species in four rarities. Rarer ones appear less often
and are harder to catch. Each server is its own world with its own collections.

## Run it

1. Create an application at <https://discord.com/developers/applications> and
   copy its token from the **Bot** page.
2. `cp .env.example .env` and put the token in `.env`.
3. `go run .` and open the invite link it prints.

Progress is saved in `critterbot.db` (SQLite). The bot can't read messages; it
only sees its own commands and buttons.

## Code

- `internal/game`: the rules, creatures and save file. No Discord code.
- `internal/bot`: commands and buttons.
- `main.go`: connects to Discord.

`go test ./...` runs everything without a Discord account.

## Ideas for later

Leveling up, battles, trading, creatures that appear while people chat, and
drawn art instead of emoji.
