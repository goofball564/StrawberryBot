package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"sync"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/twitch"
)

// requiredScopes are the Twitch scopes the bot needs to read and send chat over IRC.
var requiredScopes = []string{"chat:read", "chat:edit"}

// validateURL is Twitch's token validation endpoint. It is a variable so tests can override it.
var validateURL = "https://id.twitch.tv/oauth2/validate"

// errInvalidToken means Twitch rejected the access token (expired or revoked).
var errInvalidToken = errors.New("access token is invalid or revoked")

// twitchEndpoint is x/oauth2's Twitch endpoint with the client credentials sent
// in the request body, as Twitch requires (go-twitch's api.AppAccess does the same).
func twitchEndpoint() oauth2.Endpoint {
	e := twitch.Endpoint
	e.AuthStyle = oauth2.AuthStyleInParams
	return e
}

// isRevoked reports whether err means the authorization can no longer be used
// and the user has to log in again.
func isRevoked(err error) bool {
	var re *oauth2.RetrieveError
	if errors.As(err, &re) && re.ErrorCode == "invalid_grant" {
		return true
	}
	return errors.Is(err, errInvalidToken)
}

// Credentials holds the Twitch application's client ID and secret.
type Credentials struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
}

func loadCredentials(path string) (Credentials, error) {
	var c Credentials
	data, err := os.ReadFile(path)
	if err != nil {
		return c, fmt.Errorf("reading credentials: %w", err)
	}
	if err := json.Unmarshal(data, &c); err != nil {
		return c, fmt.Errorf("parsing credentials %s: %w", path, err)
	}
	if c.ClientID == "" || c.ClientSecret == "" {
		return c, fmt.Errorf("credentials %s must set client_id and client_secret", path)
	}
	return c, nil
}

func newOAuthConfig(creds Credentials, redirectURL string) *oauth2.Config {
	return &oauth2.Config{
		ClientID:     creds.ClientID,
		ClientSecret: creds.ClientSecret,
		RedirectURL:  redirectURL,
		Scopes:       requiredScopes,
		Endpoint:     twitchEndpoint(),
	}
}

func loadToken(path string) (*oauth2.Token, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var tok oauth2.Token
	if err := json.Unmarshal(data, &tok); err != nil {
		return nil, err
	}
	return &tok, nil
}

func saveToken(path string, tok *oauth2.Token) error {
	data, err := json.MarshalIndent(tok, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// savingTokenSource wraps a TokenSource and persists the token whenever it changes,
// so rotated refresh tokens are kept across restarts. It is safe for concurrent use:
// the wrapped source (from oauth2.Config.TokenSource) is a ReuseTokenSource, which
// has its own lock, and saving is guarded by mu.
type savingTokenSource struct {
	src  oauth2.TokenSource
	path string

	mu   sync.Mutex
	last string
}

func (s *savingTokenSource) Token() (*oauth2.Token, error) {
	tok, err := s.src.Token()
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if tok.AccessToken != s.last {
		if err := saveToken(s.path, tok); err != nil {
			log.Printf("warning: could not save token: %v", err)
		}
		s.last = tok.AccessToken
	}
	return tok, nil
}

// getTokenSource returns a TokenSource for a valid user token. It reuses the
// token saved at tokenPath when it can, and otherwise runs the browser-based
// Authorization Code Grant flow.
func getTokenSource(ctx context.Context, cfg *oauth2.Config, tokenPath string) (oauth2.TokenSource, error) {
	tok, err := loadToken(tokenPath)
	if err == nil {
		ts := &savingTokenSource{src: cfg.TokenSource(ctx, tok), path: tokenPath, last: tok.AccessToken}
		if _, err := ts.Token(); err == nil {
			return ts, nil
		} else {
			log.Printf("saved token is unusable (%v); starting authorization", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		log.Printf("could not read saved token (%v); starting authorization", err)
	}

	tok, err = authorize(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if err := saveToken(tokenPath, tok); err != nil {
		return nil, fmt.Errorf("saving token: %w", err)
	}
	return &savingTokenSource{src: cfg.TokenSource(ctx, tok), path: tokenPath, last: tok.AccessToken}, nil
}

// authorize runs the Authorization Code Grant flow: it prints a URL for the
// user to open, then waits on a local HTTP server for Twitch's redirect.
func authorize(ctx context.Context, cfg *oauth2.Config) (*oauth2.Token, error) {
	redirect, err := url.Parse(cfg.RedirectURL)
	if err != nil {
		return nil, fmt.Errorf("invalid redirect_url: %w", err)
	}

	stateBytes := make([]byte, 16)
	if _, err := rand.Read(stateBytes); err != nil {
		return nil, err
	}
	state := hex.EncodeToString(stateBytes)

	type result struct {
		code string
		err  error
	}
	results := make(chan result, 1)

	mux := http.NewServeMux()
	path := redirect.Path
	if path == "" {
		path = "/"
	}
	mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		var res result
		switch {
		case q.Get("state") != state:
			res.err = errors.New("state mismatch in OAuth callback")
		case q.Get("error") != "":
			res.err = fmt.Errorf("authorization denied: %s %s", q.Get("error"), q.Get("error_description"))
		case q.Get("code") == "":
			res.err = errors.New("no code in OAuth callback")
		default:
			res.code = q.Get("code")
		}
		if res.err != nil {
			http.Error(w, res.err.Error(), http.StatusBadRequest)
		} else {
			fmt.Fprintln(w, "StrawberryBot is authorized. You can close this tab.")
		}
		select {
		case results <- res:
		default:
		}
	})

	ln, err := net.Listen("tcp", redirect.Host)
	if err != nil {
		return nil, fmt.Errorf("listening on %s: %w", redirect.Host, err)
	}
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	fmt.Printf("\nOpen this URL in your browser and log in as the bot account:\n\n  %s\n\n", cfg.AuthCodeURL(state))

	var res result
	select {
	case res = <-results:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if res.err != nil {
		return nil, res.err
	}

	tok, err := cfg.Exchange(ctx, res.code)
	if err != nil {
		return nil, fmt.Errorf("exchanging code for token: %w", err)
	}
	return tok, nil
}

type validation struct {
	Login  string   `json:"login"`
	UserID string   `json:"user_id"`
	Scopes []string `json:"scopes"`
}

// validate checks the access token with Twitch and returns the account it belongs to.
func validate(ctx context.Context, accessToken string) (validation, error) {
	var v validation
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, validateURL, nil)
	if err != nil {
		return v, err
	}
	req.Header.Set("Authorization", "OAuth "+accessToken)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return v, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return v, errInvalidToken
	}
	if resp.StatusCode != http.StatusOK {
		return v, fmt.Errorf("token validation failed: %s", resp.Status)
	}
	if err := json.NewDecoder(resp.Body).Decode(&v); err != nil {
		return v, err
	}
	for _, s := range requiredScopes {
		if !slices.Contains(v.Scopes, s) {
			return v, fmt.Errorf("token is missing scope %q; delete the token file and re-authorize", s)
		}
	}
	return v, nil
}
