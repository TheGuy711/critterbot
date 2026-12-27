# critterbot

A Discord fishing game to play with your friends. Catch fish, sell them for
coins, and spend the coins on better rods, pets and trips to stranger waters.

| Command | What it does |
| --- | --- |
| `/fish` | Cast your rod (every 15 seconds) |
| `/bucket` | See the fish you haven't sold |
| `/sell [fish]` | Sell one kind of fish, or everything |
| `/shop` | Buy rods, boosts, pets and a rock |
| `/travel` | Unlock and visit five fishing spots |
| `/daily` | Free coins, more for each day in a row |
| `/quest` | A small goal every day |
| `/balance [player]` | Coins, rod and boosts |
| `/profile [player]` | Everything about a player |
| `/gift` | Give coins to a friend |
| `/leaderboard [by]` | Richest players, or most fish caught |
| `/fishdex` | Every fish you've discovered, and your records |
| `/achievements` | Badges, some of them secret |
| `/askcod` | Ask the Wise Cod a question |
| `/help` | How to play |

A better rod lands more fish and attracts rarer ones. Each spot has its own
fish, worth more the farther you go. Coins are play money and only exist in the
game. Each server is its own world. There are easter eggs; reading the code
spoils them.

## Run it

You need [Go](https://go.dev/dl/) and a Discord account.

1. Get the code:

   ```sh
   git clone https://github.com/TheGuy711/critterbot
   cd critterbot
   ```

2. Create an application at <https://discord.com/developers/applications> and
   copy its token from the **Bot** page.
3. `cp .env.example .env` and put the token in `.env`.
4. `go run .` and open the invite link it prints.

Progress is saved in `critterbot.db` (SQLite). The bot can't read messages; it
only sees its own commands and buttons.

## Code

- `internal/game`: the rules and save file. No Discord code. All fish, prices
  and odds are in `catalog.go`.
- `internal/bot`: commands and buttons. The jokes are in `jokes.go`.
- `main.go`: connects to Discord.

`go test ./...` runs everything without a Discord account.

## Ideas for later

Trading fish, server-wide events, fishing contests, and drawn art instead of
emoji.
