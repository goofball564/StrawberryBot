package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"golang.org/x/oauth2"
)

func TestIsRevoked(t *testing.T) {
	cases := []struct {
		err  error
		want bool
	}{
		{&oauth2.RetrieveError{ErrorCode: "invalid_grant"}, true},
		{fmt.Errorf("getting token: %w", &oauth2.RetrieveError{ErrorCode: "invalid_grant"}), true},
		{errInvalidToken, true},
		{&oauth2.RetrieveError{ErrorCode: "server_error"}, false},
		{errors.New("network down"), false},
	}
	for _, c := range cases {
		if got := isRevoked(c.err); got != c.want {
			t.Errorf("isRevoked(%v) = %v, want %v", c.err, got, c.want)
		}
	}
}

func TestValidate(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		body    string
		wantErr string // empty means success
	}{
		{"ok", 200, `{"login":"bot","user_id":"1","scopes":["chat:read","chat:edit"]}`, ""},
		{"revoked", 401, `{"status":401,"message":"invalid access token"}`, errInvalidToken.Error()},
		{"missing scope", 200, `{"login":"bot","scopes":["chat:read"]}`, `missing scope "chat:edit"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "OAuth tok" {
					t.Errorf("Authorization header = %q", r.Header.Get("Authorization"))
				}
				w.WriteHeader(c.status)
				fmt.Fprint(w, c.body)
			}))
			defer srv.Close()
			old := validateURL
			validateURL = srv.URL
			defer func() { validateURL = old }()

			v, err := validate(context.Background(), "tok")
			if c.wantErr == "" {
				if err != nil || v.Login != "bot" {
					t.Fatalf("got %+v, %v", v, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("err = %v, want containing %q", err, c.wantErr)
			}
		})
	}
}
