package wiki

import (
	"context"
	"errors"
	"fmt"
	"net/http/cookiejar"
	"net/url"
	"slices"
	"strings"
	"time"
)

// isLoggedIn returns the current authentication state
func (c *Client) isLoggedIn() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.loggedIn
}

// checkExistingSession verifies if we're already logged in via existing cookies
// Returns true if already authenticated, false otherwise
func (c *Client) checkExistingSession(ctx context.Context) bool {
	params := url.Values{}
	params.Set("action", "query")
	params.Set("meta", "userinfo")

	resp, err := c.apiRequest(ctx, params)
	if err != nil {
		return false
	}

	query, ok := resp["query"].(map[string]interface{})
	if !ok {
		return false
	}

	userinfo, ok := query["userinfo"].(map[string]interface{})
	if !ok {
		return false
	}

	// If user ID is 0, we're not logged in (anonymous)
	userID, ok := userinfo["id"].(float64)
	if !ok || userID == 0 {
		return false
	}

	// We have a valid session
	name, _ := userinfo["name"].(string)
	c.logger.Debug("Found existing session", "user", name, "id", int(userID))
	return true
}

// resetCookies clears all cookies to allow fresh login
func (c *Client) resetCookies() {
	jar, _ := cookiejar.New(nil)
	c.httpClient.Jar = jar
	c.loggedIn = false
	c.csrfToken = ""
	c.tokenExpiry = time.Time{}
	c.logger.Debug("Cookies reset for fresh login")
}

// login authenticates with the wiki using bot password
func (c *Client) login(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.loggedIn && time.Now().Before(c.tokenExpiry) {
		return nil
	}

	if !c.config.HasCredentials() {
		return coded(ConfigCodeMissing, "no credentials configured. Set MEDIAWIKI_USERNAME and MEDIAWIKI_PASSWORD environment variables")
	}

	// Check if we already have a valid session from cookies
	// This prevents the "Cannot log in when using BotPasswordSessionProvider" error
	if c.checkExistingSession(ctx) {
		c.loggedIn = true
		c.tokenExpiry = time.Now().Add(60 * time.Minute) // Trust the existing session longer
		c.logger.Info("Using existing session")
		return nil
	}

	// No valid session — clear leftover cookies from RestoreSession so the
	// login token request and login call share a clean session. Stale cookies
	// would otherwise cause "Unable to continue login. Your session most
	// likely timed out." from the wiki.
	c.resetCookies()

	conflict, err := c.loginAttempt(ctx)
	if conflict {
		// A BotPasswordSessionProvider conflict is retryable once with fresh cookies.
		c.logger.Warn("BotPasswordSessionProvider conflict detected, resetting cookies")
		c.resetCookies()
		return c.loginFresh(ctx)
	}
	if err != nil {
		return err
	}

	c.markLoggedIn("Successfully logged in")
	return nil
}

// loginAttempt performs one login round trip (token fetch + login action).
// It reports conflict=true when the wiki signals a BotPasswordSessionProvider
// conflict, either as a request error or in the login result.
func (c *Client) loginAttempt(ctx context.Context) (conflict bool, err error) {
	loginToken, err := c.fetchLoginToken(ctx)
	if err != nil {
		return false, err
	}

	login, err := c.performLoginRequest(ctx, loginToken)
	if err != nil {
		if strings.Contains(err.Error(), "BotPasswordSessionProvider") {
			return true, err
		}
		return false, fmt.Errorf("login failed: %w", err)
	}

	if err := c.checkLoginResult(login); err != nil {
		return isBotPasswordSessionConflict(login), err
	}
	return false, nil
}

// loginFresh performs login with guaranteed fresh cookies (no retry)
func (c *Client) loginFresh(ctx context.Context) error {
	loginToken, err := c.fetchLoginToken(ctx)
	if err != nil {
		return err
	}

	login, err := c.performLoginRequest(ctx, loginToken)
	if err != nil {
		return fmt.Errorf("login failed: %w", err)
	}

	if err := c.checkLoginResult(login); err != nil {
		return err
	}

	c.markLoggedIn("Successfully logged in with fresh session")
	return nil
}

// fetchLoginToken requests a fresh login token from the wiki.
func (c *Client) fetchLoginToken(ctx context.Context) (string, error) {
	params := url.Values{}
	params.Set("action", "query")
	params.Set("meta", "tokens")
	params.Set("type", "login")

	// Some wikis answer a POSTed token query with a token the login then rejects as NeedToken.
	resp, err := c.apiGetRequest(ctx, params)
	if err != nil {
		return "", fmt.Errorf("failed to get login token: %w", err)
	}
	query, ok := resp["query"].(map[string]interface{})
	if !ok {
		return "", coded(APICodeBadResponse, "unexpected response format")
	}
	tokens, ok := query["tokens"].(map[string]interface{})
	if !ok {
		return "", coded(APICodeBadResponse, "no tokens in response")
	}
	loginToken, ok := tokens["logintoken"].(string)
	if !ok {
		return "", coded(APICodeBadResponse, "no login token in response")
	}
	return loginToken, nil
}

// performLoginRequest sends the login action and returns the login response map.
func (c *Client) performLoginRequest(ctx context.Context, loginToken string) (map[string]interface{}, error) {
	params := url.Values{}
	params.Set("action", "login")
	params.Set("lgname", c.config.Username)
	params.Set("lgpassword", c.config.Password)
	params.Set("lgtoken", loginToken)

	resp, err := c.apiRequest(ctx, params)
	if err != nil {
		return nil, err
	}
	login, ok := resp["login"].(map[string]interface{})
	if !ok {
		return nil, coded(APICodeBadResponse, "unexpected login response")
	}
	return login, nil
}

// checkLoginResult returns nil when the login result is "Success", otherwise a
// descriptive error including the wiki's reason if present.
func (c *Client) checkLoginResult(login map[string]interface{}) error {
	result, ok := login["result"].(string)
	if !ok {
		return coded(APICodeBadResponse, "login result not a string")
	}
	if result == "Success" {
		return nil
	}
	msg := fmt.Sprintf("login failed: %s", result)
	if reason := login["reason"]; reason != nil {
		msg = fmt.Sprintf("login failed: %s - %v", result, reason)
	}
	if slices.Contains([]string{"Failed", "WrongPass", "WrongBotPass"}, result) {
		if hint := botUsernameHint(c.config.Username); hint != "" {
			msg = strings.TrimSuffix(msg, ".") + ". " + hint
		}
	}
	return WithCode(AuthCodeInvalidCredentials, errors.New(msg))
}

// botUsernameHint returns advice when the username lacks a bot-name suffix:
// "User@Bot", or "name@example.com#Bot" when usernames are email addresses.
func botUsernameHint(username string) string {
	if strings.Contains(username, "#") || endsInBotName(username) {
		return ""
	}
	return "Check that MEDIAWIKI_USERNAME is the full login name shown on Special:BotPasswords, " +
		"including the bot name: WikiUser@BotName, or name@example.com#BotName when wiki usernames are email addresses"
}

// endsInBotName reports whether username is "User@Bot". What follows the "@" of
// an email address has a dot in it, and is no bot name.
func endsInBotName(username string) bool {
	at := strings.LastIndex(username, "@")
	if at <= 0 {
		return false
	}
	bot := username[at+1:]
	return bot != "" && !strings.Contains(bot, ".")
}

// isBotPasswordSessionConflict reports whether the login result's reason names a
// BotPasswordSessionProvider conflict (retryable with fresh cookies).
func isBotPasswordSessionConflict(login map[string]interface{}) bool {
	reason := login["reason"]
	if reason == nil {
		return false
	}
	return strings.Contains(fmt.Sprintf("%v", reason), "BotPasswordSessionProvider")
}

// markLoggedIn records a successful login and refreshes the token expiry.
func (c *Client) markLoggedIn(logMsg string) {
	c.loggedIn = true
	c.tokenExpiry = time.Now().Add(60 * time.Minute)
	c.logger.Info(logMsg, "username", c.config.Username)
}

// getCSRFToken gets a CSRF token for editing
func (c *Client) getCSRFToken(ctx context.Context) (string, error) {
	c.mu.RLock()
	if c.csrfToken != "" && time.Now().Before(c.tokenExpiry) {
		token := c.csrfToken
		c.mu.RUnlock()
		return token, nil
	}
	c.mu.RUnlock()

	if err := c.login(ctx); err != nil {
		return "", err
	}

	params := url.Values{}
	params.Set("action", "query")
	params.Set("meta", "tokens")
	params.Set("type", "csrf")

	resp, err := c.apiRequest(ctx, params)
	if err != nil {
		return "", fmt.Errorf("failed to get CSRF token: %w", err)
	}

	query, ok := resp["query"].(map[string]interface{})
	if !ok {
		return "", coded(APICodeBadResponse, "unexpected response format: missing query")
	}
	tokens, ok := query["tokens"].(map[string]interface{})
	if !ok {
		return "", coded(APICodeBadResponse, "unexpected response format: missing tokens")
	}
	csrfToken, ok := tokens["csrftoken"].(string)
	if !ok {
		return "", coded(APICodeBadResponse, "unexpected response format: missing csrftoken")
	}

	c.mu.Lock()
	c.csrfToken = csrfToken
	c.tokenExpiry = time.Now().Add(60 * time.Minute)
	c.mu.Unlock()

	return csrfToken, nil
}

// invalidateCSRFToken clears the cached CSRF token so the next write
// operation fetches a fresh one. MediaWiki can invalidate CSRF tokens
// after use, so we must not reuse them across edit requests.
func (c *Client) invalidateCSRFToken() {
	c.mu.Lock()
	c.csrfToken = ""
	c.mu.Unlock()
}

// EnsureLoggedIn ensures the client is logged in (for wikis requiring auth for read)
func (c *Client) EnsureLoggedIn(ctx context.Context) error {
	// Anonymous access: no credentials configured, skip authentication.
	// Public wikis allow read operations without login.
	if !c.config.HasCredentials() {
		return nil
	}

	c.mu.RLock()
	loggedIn := c.loggedIn && time.Now().Before(c.tokenExpiry)
	c.mu.RUnlock()

	if loggedIn {
		return nil
	}

	return c.login(ctx)
}
