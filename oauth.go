// User-token OAuth grant flow. A team member visits /slack/install, authorizes
// slacktomat to see their own DMs (user scope im:history), and the resulting
// per-user token is stored so the app can observe messages the manager sends
// directly to that person - not just messages sent to the bot itself.
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"sync"

	"github.com/slack-go/slack"
)

// UserTokensFile stores authorized team members' user tokens as userID -> xoxp token.
const UserTokensFile = "user_tokens.json"

// OAuthCallbackPath is where Slack redirects back after a user authorizes the app.
const OAuthCallbackPath = "/slack/oauth/callback"

// OAuthUserScopes are requested as User Token Scopes so the app can see the
// authorizing user's own DMs. They must also be added under "User Token Scopes"
// in the Slack app config, or Slack will reject the authorize request.
const OAuthUserScopes = "im:history,im:read"

var userTokensMu sync.Mutex

func loadUserTokens() map[string]string {
	userTokensMu.Lock()
	defer userTokensMu.Unlock()

	tokens := map[string]string{}
	data, err := os.ReadFile(UserTokensFile)
	if err != nil {
		return tokens
	}
	if err := json.Unmarshal(data, &tokens); err != nil {
		log.Printf("failed to parse %s: %v", UserTokensFile, err)
	}
	return tokens
}

func saveUserToken(userID, token string) error {
	userTokensMu.Lock()
	defer userTokensMu.Unlock()

	tokens := map[string]string{}
	if data, err := os.ReadFile(UserTokensFile); err == nil {
		_ = json.Unmarshal(data, &tokens)
	}
	tokens[userID] = token

	data, err := json.MarshalIndent(tokens, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(UserTokensFile, data, 0600)
}

// startOAuthServer serves the install link and OAuth callback used to grant
// slacktomat a user token for someone's DMs. clientID/clientSecret come from
// the Slack app's "Basic Information" page; redirectURL must exactly match a
// Redirect URL registered under "OAuth & Permissions".
func startOAuthServer(addr, clientID, clientSecret, redirectURL string) {
	mux := http.NewServeMux()

	mux.HandleFunc("/slack/install", func(w http.ResponseWriter, r *http.Request) {
		authorizeURL := "https://slack.com/oauth/v2/authorize?" + url.Values{
			"client_id":    {clientID},
			"user_scope":   {OAuthUserScopes},
			"redirect_uri": {redirectURL},
		}.Encode()
		http.Redirect(w, r, authorizeURL, http.StatusFound)
	})

	mux.HandleFunc(OAuthCallbackPath, func(w http.ResponseWriter, r *http.Request) {
		code := r.URL.Query().Get("code")
		if code == "" {
			http.Error(w, "missing code", http.StatusBadRequest)
			return
		}

		resp, err := slack.GetOAuthV2Response(http.DefaultClient, clientID, clientSecret, code, redirectURL)
		if err != nil {
			log.Printf("oauth exchange failed: %v", err)
			http.Error(w, "oauth exchange failed", http.StatusInternalServerError)
			return
		}
		if resp.AuthedUser.AccessToken == "" {
			log.Printf("oauth response had no user token (scope=%q)", resp.AuthedUser.Scope)
			http.Error(w, "no user token granted - check User Token Scopes", http.StatusInternalServerError)
			return
		}

		if err := saveUserToken(resp.AuthedUser.ID, resp.AuthedUser.AccessToken); err != nil {
			log.Printf("failed to save user token: %v", err)
			http.Error(w, "failed to save token", http.StatusInternalServerError)
			return
		}

		log.Printf("authorized user token for %s", resp.AuthedUser.ID)
		fmt.Fprintf(w, "Authorized. You can close this tab.")
	})

	log.Printf("oauth server listening on %s (visit /slack/install to authorize a user)", addr)
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatalf("oauth server failed: %v", err)
	}
}
