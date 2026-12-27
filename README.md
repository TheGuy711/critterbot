# critterbot

A Discord fishing game to play with your friends. Catch fish, sell them for
coins, and spend the coins on better rods and lucky bait.

| Command | What it does |
| --- | --- |
| `/fish` | Cast your rod (every 15 seconds) |
| `/bucket` | See the fish you haven't sold |
| `/sell [fish]` | Sell one kind of fish, or everything |
| `/shop` | Buy rods and boosts |
| `/balance [player]` | Coins, rod and boosts |
| `/fishdex` | Every fish you've discovered, and your records |
| `/help` | How to play |

There are 14 kinds of fish in four rarities, and six rods. A better rod lands
more fish and attracts rarer ones. Boosts double your luck, shorten the wait
between casts, or sometimes hook two fish at once. Coins are play money and
only exist in the game. Each server is its own world.

## Run it

1. Create an application at <https://discord.com/developers/applications> and
   copy its token from the **Bot** page.
2. `cp .env.example .env` and put the token in `.env`.
3. `go run .` and open the invite link it prints.

Progress is saved in `critterbot.db` (SQLite). The bot can't read messages; it
only sees its own commands and buttons.

## Code

- `internal/game`: the rules and save file. No Discord code. All prices and
  odds are in `catalog.go`.
- `internal/bot`: commands and buttons.
- `main.go`: connects to Discord.

`go test ./...` runs everything without a Discord account.

## Ideas for later

A leaderboard, a daily bonus, fishing spots with their own fish, trading, and
drawn art instead of emoji.
