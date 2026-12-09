// Command strawberrybot is a Twitch chatbot that answers !strawberryfact
// with a random strawberry fact.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/adeithe/go-twitch/irc"
	"golang.org/x/oauth2"
)

const (
	command          = "!strawberryfact"
	cooldown         = 5 * time.Second
	validateInterval = 45 * time.Minute // Twitch requires validating OAuth sessions at least hourly
)

var errRevoked = errors.New("authorization was revoked: delete the token file and restart to log in again")

// Config is the bot's non-secret configuration.
type Config struct {
	Channels    []string `json:"channels"`
	RedirectURL string   `json:"redirect_url"`
}

func loadConfig(path string) (Config, error) {
	var c Config
	data, err := os.ReadFile(path)
	if err != nil {
		return c, fmt.Errorf("reading config: %w", err)
	}
	if err := json.Unmarshal(data, &c); err != nil {
		return c, fmt.Errorf("parsing config %s: %w", path, err)
	}
	if c.RedirectURL == "" {
		c.RedirectURL = "http://localhost:3000/callback"
	}
	var channels []string
	for _, ch := range c.Channels {
		ch = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(ch), "#"))
		if ch != "" {
			channels = append(channels, ch)
		}
	}
	if len(channels) == 0 {
		return c, fmt.Errorf("config %s lists no channels", path)
	}
	c.Channels = channels
	return c, nil
}

func main() {
	credsPath := flag.String("credentials", "credentials.json", "file with client_id and client_secret")
	configPath := flag.String("config", "config.json", "file with channels and redirect_url")
	tokenPath := flag.String("token", "token.json", "file where the OAuth token is stored")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, *credsPath, *configPath, *tokenPath); err != nil {
		log.Fatal(err)
	}
}

func run(parent context.Context, credsPath, configPath, tokenPath string) error {
	err := refreshFacts()
	if err != nil {
		return err
	}

	ctx, cancel := context.WithCancelCause(parent)
	defer cancel(nil)

	creds, err := loadCredentials(credsPath)
	if err != nil {
		return err
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		return err
	}

	ts, err := getTokenSource(ctx, newOAuthConfig(creds, cfg.RedirectURL), tokenPath)
	if err != nil {
		return err
	}
	tok, err := ts.Token()
	if err != nil {
		return err
	}
	info, err := validate(ctx, tok.AccessToken)
	if err != nil {
		return err
	}
	log.Printf("authorized as %s", info.Login)

	bot := &bot{conn: &irc.Conn{}, ts: ts, login: info.Login, channels: cfg.Channels, lastFact: map[string]time.Time{}, fail: cancel}
	bot.conn.OnMessage(bot.handleMessage)
	bot.conn.OnServerNotice(func(n irc.ServerNotice) {
		if strings.Contains(n.Message, "Login authentication failed") {
			// Usually the library's own Reconnect (on a server RECONNECT) logging in
			// with the token it stored earlier, which has since expired. The server then
			// drops the connection and handleDisconnect logs in with a fresh token.
			log.Println("IRC login failed (token expired?); will reconnect with a fresh token")
			return
		}
		log.Printf("notice [%s] %s: %s", n.Channel, n.Type, n.Message)
	})
	bot.conn.OnReconnect(func() {
		// The library reconnects on a server RECONNECT but does not rejoin channels.
		// go-twitch offers no hook to give that Reconnect a new token; see the notice handler above.
		if err := bot.conn.Join(bot.channels...); err != nil {
			log.Printf("rejoin after reconnect failed: %v", err)
		}
	})
	bot.conn.OnDisconnect(func() { bot.handleDisconnect(ctx) })

	if err := bot.connect(); err != nil {
		return err
	}
	go bot.validateLoop(ctx)

	<-ctx.Done()
	log.Println("shutting down")
	bot.mu.Lock()
	bot.closing = true
	bot.mu.Unlock()
	bot.conn.Close()
	if cause := context.Cause(ctx); cause != nil && !errors.Is(cause, context.Canceled) {
		return cause
	}
	return nil
}

type bot struct {
	conn     *irc.Conn
	ts       oauth2.TokenSource
	login    string
	channels []string

	mu           sync.Mutex
	lastFact     map[string]time.Time
	reconnecting bool
	closing      bool

	fail context.CancelCauseFunc // stops the bot with an error
}

// validateLoop refreshes and validates the token every hour, as Twitch requires,
// and stops the bot if the authorization has been revoked.
func (b *bot) validateLoop(ctx context.Context) {
	t := time.NewTicker(validateInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		tok, err := b.ts.Token()
		if err == nil {
			_, err = validate(ctx, tok.AccessToken)
		}
		switch {
		case err == nil:
		case isRevoked(err):
			b.fail(errRevoked)
			return
		default:
			log.Printf("token validation failed, will retry: %v", err)
		}
	}
}

// connect logs in with a fresh token and joins every channel.
func (b *bot) connect() error {
	tok, err := b.ts.Token()
	if err != nil {
		return fmt.Errorf("getting token: %w", err)
	}
	if err := b.conn.SetLogin(b.login, tok.AccessToken); err != nil {
		return err
	}
	if err := b.conn.Connect(); err != nil {
		return fmt.Errorf("connecting: %w", err)
	}
	if err := b.conn.Join(b.channels...); err != nil {
		return fmt.Errorf("joining channels: %w", err)
	}
	log.Printf("joined %s", strings.Join(b.channels, ", "))
	return nil
}

func (b *bot) handleMessage(msg irc.ChatMessage) {
	fields := strings.Fields(msg.Text)
	if len(fields) == 0 || !strings.EqualFold(fields[0], command) {
		return
	}

	b.mu.Lock()
	if time.Since(b.lastFact[msg.Channel]) < cooldown {
		b.mu.Unlock()
		return
	}
	b.lastFact[msg.Channel] = time.Now()
	b.mu.Unlock()

	if err := b.conn.Say(msg.Channel, randomFact()); err != nil {
		log.Printf("sending fact to %s failed: %v", msg.Channel, err)
	}
}

// handleDisconnect reconnects with backoff, unless the library already
// reconnected on its own or the bot is shutting down.
func (b *bot) handleDisconnect(ctx context.Context) {
	b.mu.Lock()
	if b.closing || b.reconnecting {
		b.mu.Unlock()
		return
	}
	b.reconnecting = true
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		b.reconnecting = false
		b.mu.Unlock()
	}()

	log.Println("disconnected")
	backoff := 2 * time.Second
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		if b.conn.IsConnected() {
			return // the library reconnected (server RECONNECT)
		}
		if err := b.connect(); err != nil {
			if isRevoked(err) {
				b.fail(errRevoked)
				return
			}
			log.Printf("reconnect failed: %v", err)
			b.conn.Close()
			backoff = min(backoff*2, 2*time.Minute)
			continue
		}
		log.Println("reconnected")
		return
	}
}
