# StrawberryBot

A Twitch chatbot that replies to `!strawberryfact` with a random strawberry fact.

## Setup

1. In the [Twitch developer console](https://dev.twitch.tv/console/apps), set your app's
   OAuth Redirect URL to `http://localhost:3000/callback` (it must match `redirect_url` in `config.json`).
2. `cp credentials.example.json credentials.json` and fill in your client ID and secret.
3. `cp config.example.json config.json` and list the channels to join.
4. `go run ./src`
5. The first time, open the printed URL and log in as the account the bot should chat as.
   The token is saved to `token.json` and refreshed automatically after that.

The bot requests the `chat:read` and `chat:edit` scopes.

Flags: `-credentials`, `-config`, `-token` change the file paths.

## Tokens

Access tokens are refreshed automatically, and the token is re-validated with Twitch every hour.
If the bot exits saying authorization was revoked (for example after a password change or after
disconnecting the app in Twitch's Settings → Connections), delete `token.json` and run it again
to log in.
