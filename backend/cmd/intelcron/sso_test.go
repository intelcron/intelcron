package main

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	identitypg "github.com/intelcron/intelcron/internal/identity/adapters/postgres"
	identitycmd "github.com/intelcron/intelcron/internal/identity/app/command"
	"github.com/intelcron/intelcron/internal/platform/config"
)

// fakeIDP is a minimal OIDC identity provider for tests: discovery, JWKS, and a token endpoint that checks
// the client, the PKCE verifier and issues RS256-signed ID tokens. The test plays the browser and the user:
// it reads the authorization request and calls approve instead of a login form.
type fakeIDP struct {
	t      *testing.T
	srv    *httptest.Server
	key    *rsa.PrivateKey
	mu     sync.Mutex
	codes  map[string]pendingCode
	nextID int
}

type pendingCode struct {
	challenge string
	claims    map[string]any
}

const (
	testClientID     = "intelcron"
	testClientSecret = "test-client-secret"
)

func newFakeIDP(t *testing.T) *fakeIDP {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeIDP{t: t, key: key, codes: map[string]pendingCode{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{
			"issuer":                                f.srv.URL,
			"authorization_endpoint":                f.srv.URL + "/authorize",
			"token_endpoint":                        f.srv.URL + "/token",
			"jwks_uri":                              f.srv.URL + "/jwks",
			"response_types_supported":              []string{"code"},
			"subject_types_supported":               []string{"public"},
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("GET /jwks", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{"keys": []map[string]string{{
			"kty": "RSA", "alg": "RS256", "use": "sig", "kid": "k1",
			"n": b64(key.N.Bytes()), "e": b64(big.NewInt(int64(key.E)).Bytes()),
		}}})
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		id, secret, ok := r.BasicAuth()
		if !ok {
			id, secret = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
		}
		f.mu.Lock()
		p, found := f.codes[r.PostForm.Get("code")]
		delete(f.codes, r.PostForm.Get("code"))
		f.mu.Unlock()
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		switch {
		case id != testClientID || secret != testClientSecret:
			w.WriteHeader(http.StatusUnauthorized)
			writeJSON(w, map[string]string{"error": "invalid_client"})
			return
		case !found || b64(sum[:]) != p.challenge:
			w.WriteHeader(http.StatusBadRequest)
			writeJSON(w, map[string]string{"error": "invalid_grant"})
			return
		}
		writeJSON(
			w,
			map[string]any{
				"access_token": "at",
				"token_type":   "Bearer",
				"expires_in":   300,
				"id_token":     f.sign(p.claims),
			},
		)
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

// approve plays the user signing in at the identity provider: it checks the authorization request and
// returns the code for the callback. tweak may change the ID token claims.
func (f *fakeIDP) approve(authURL, sub, email string, verified bool, tweak func(map[string]any)) (code, state string) {
	f.t.Helper()
	u, err := url.Parse(authURL)
	if err != nil || !strings.HasPrefix(authURL, f.srv.URL+"/authorize?") {
		f.t.Fatalf("not an authorization request: %q", authURL)
	}
	q := u.Query()
	if q.Get("response_type") != "code" || q.Get("client_id") != testClientID ||
		q.Get("code_challenge_method") != "S256" ||
		q.Get("code_challenge") == "" ||
		q.Get("nonce") == "" ||
		q.Get("state") == "" ||
		!strings.Contains(q.Get("scope"), "openid") {
		f.t.Fatalf("authorization request lacks PKCE, nonce, state or scope: %v", q)
	}
	now := time.Now()
	claims := map[string]any{
		"iss": f.srv.URL, "aud": testClientID, "sub": sub, "iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
		"nonce": q.Get("nonce"), "email": email, "email_verified": verified, "name": "SSO " + sub,
	}
	if tweak != nil {
		tweak(claims)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	code = "code-" + strconv.Itoa(f.nextID)
	f.codes[code] = pendingCode{challenge: q.Get("code_challenge"), claims: claims}
	return code, q.Get("state")
}

func (f *fakeIDP) sign(claims map[string]any) string {
	header, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT", "kid": "k1"})
	payload, _ := json.Marshal(claims)
	input := b64(header) + "." + b64(payload)
	sum := sha256.Sum256([]byte(input))
	sig, err := rsa.SignPKCS1v15(rand.Reader, f.key, crypto.SHA256, sum[:])
	if err != nil {
		f.t.Fatal(err)
	}
	return input + "." + b64(sig)
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// navigate does a GET like a browser that does not follow redirects; it returns the status, Location and
// the cookies set (name=value).
func navigate(t *testing.T, rawURL string, cookies ...string) (int, string, map[string]string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, rawURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(cookies) > 0 {
		req.Header.Set("Cookie", strings.Join(cookies, "; "))
	}
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	set := map[string]string{}
	for _, ck := range resp.Cookies() {
		set[ck.Name] = ck.Name + "=" + ck.Value
	}
	return resp.StatusCode, resp.Header.Get("Location"), set
}

// TestSSOSignIn runs I3 end to end with a fake identity provider: auth config, the Authorization Code flow
// with PKCE/state/nonce, first sign-in as Viewer, linking by verified email, refusals (cancelled, other
// browser, reused state, bad nonce/audience/expiry, unverified email of a new or existing user, deactivated)
// and admins-only password sign-in.
func TestSSOSignIn(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Docker (testcontainers); skipped with -short")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	idp := newFakeIDP(t)
	const publicURL = "https://intelcron.example.org"
	pool, base := startAPI(ctx, t, config.Config{
		SecureCookies: true,
		PublicURL:     publicURL,
		AppName:       "Acme Exposure Watch",
		LocalSignIn:   "admins",
		OIDC: config.OIDC{
			Issuer:       idp.srv.URL,
			ClientID:     testClientID,
			ClientSecret: testClientSecret,
			Scopes:       []string{"openid", "email", "profile"},
			Name:         "Acme SSO",
		},
	})
	anon := &client{t: t, base: base}
	pw := "correct horse battery staple"

	if resp, body := anon.do(http.MethodGet, "/auth-config", nil); resp.StatusCode != http.StatusOK ||
		body["passwordSignIn"] != "admins" || body["sso"].(map[string]any)["name"] != "Acme SSO" ||
		body["appName"] != "Acme Exposure Watch" {
		t.Fatalf("auth-config: %d %v", resp.StatusCode, body)
	}

	// The first Admin, with a password (break-glass), as after install.
	token, _, err := identitycmd.CreateAdmin{
		Store: identitypg.New(pool),
		Now:   time.Now,
	}.Handle(
		ctx,
		"Acme CTI",
		"ada@example.org",
		"Ada Admin",
	)
	if err != nil {
		t.Fatal(err)
	}
	resp, _ := anon.do(http.MethodPost, "/password-setup", map[string]string{"token": token, "password": pw})
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("admin password: %d", resp.StatusCode)
	}

	// signIn runs the browser flow and returns where it ended and the session cookie (if any).
	signIn := func(returnURL, sub, email string, verified bool, tweak func(map[string]any)) (string, string) {
		t.Helper()
		status, authURL, set := navigate(t, base+"/sessions/oidc?returnUrl="+url.QueryEscape(returnURL))
		binding := set["__Host-intelcron_sso"]
		if status != http.StatusFound || binding == "" {
			t.Fatalf("start: %d %q %v", status, authURL, set)
		}
		code, state := idp.approve(authURL, sub, email, verified, tweak)
		_, location, set := navigate(
			t,
			base+"/sessions/oidc/callback?code="+code+"&state="+url.QueryEscape(state),
			binding,
		)
		return location, set["__Host-intelcron_session"]
	}
	me := func(session string) map[string]any {
		t.Helper()
		_, body := (&client{t: t, base: base, cookie: session}).do(http.MethodGet, "/me", nil)
		return body
	}

	// A new person whose email the identity provider has not verified gets no account.
	if location, session := signIn("/", "dan-sub", "dan@example.org", false, nil); location !=
		publicURL+"/sign-in?ssoError=email-unverified" || session != "" {
		t.Errorf("unverified email of a new person: %q session=%v", location, session != "")
	}

	// First sign-in of a new person: a Viewer, back at the return path.
	location, session := signIn("/queries?tab=runs", "carol-sub", "Carol@Example.org", true, nil)
	if location != publicURL+"/queries?tab=runs" || session == "" {
		t.Fatalf("first SSO sign-in: %q session=%v", location, session != "")
	}
	carol := me(session)
	if carol["role"] != "viewer" || carol["email"] != "carol@example.org" || carol["displayName"] != "SSO carol-sub" {
		t.Errorf("new SSO user: %v", carol)
	}
	// Again: the same user, found by subject (even with another email at the identity provider).
	if _, session = signIn("/", "carol-sub", "carol.new@example.org", false, nil); me(session)["id"] != carol["id"] {
		t.Error("second sign-in must find the same user by subject")
	}

	// An existing account is linked by verified email: Ada keeps her Admin role.
	location, _ = signIn(
		"/",
		"ada-sub",
		"ada@example.org",
		false,
		nil,
	)
	if location != publicURL+"/sign-in?ssoError=email-unverified" {
		t.Errorf("unverified email of an existing account: %q", location)
	}
	_, session = signIn("https://evil.example/", "ada-sub", "ada@example.org", true, nil)
	if ada := me(session); ada["role"] != "admin" || ada["email"] != "ada@example.org" {
		t.Errorf("linked existing user: %v", ada)
	}
	location, _ = signIn(
		"https://evil.example/",
		"other-sub",
		"ada@example.org",
		true,
		nil,
	)
	if location != publicURL+"/sign-in?ssoError=other-identity" {
		t.Errorf("second identity for a linked account: %q", location)
	}

	// Tokens that must be refused.
	for name, tweak := range map[string]func(map[string]any){
		"wrong nonce":    func(c map[string]any) { c["nonce"] = "other" },
		"wrong audience": func(c map[string]any) { c["aud"] = "another-client" },
		"expired":        func(c map[string]any) { c["exp"] = time.Now().Add(-time.Hour).Unix() },
		"wrong issuer":   func(c map[string]any) { c["iss"] = "https://evil.example" },
	} {
		location, session = signIn(
			"/",
			"eve-sub",
			"eve@example.org",
			true,
			tweak,
		)
		if location != publicURL+"/sign-in?ssoError=failed" ||
			session != "" {
			t.Errorf("%s: %q session=%v", name, location, session != "")
		}
	}

	// Callback misuse: another browser (no binding cookie), a reused state, a cancelled sign-in.
	_, authURL, set := navigate(t, base+"/sessions/oidc")
	code, state := idp.approve(authURL, "mallory-sub", "mallory@example.org", true, nil)
	_, location, _ = navigate(
		t,
		base+"/sessions/oidc/callback?code="+code+"&state="+url.QueryEscape(state),
	)
	if location != publicURL+"/sign-in?ssoError=failed" {
		t.Errorf("callback in another browser: %q", location)
	}
	_, location, _ = navigate(
		t,
		base+"/sessions/oidc/callback?code="+code+"&state="+url.QueryEscape(state),
		set["__Host-intelcron_sso"],
	)
	if location != publicURL+"/sign-in?ssoError=failed" {
		t.Errorf("reused state: %q", location)
	}
	_, authURL, set = navigate(t, base+"/sessions/oidc")
	_, state = idp.approve(authURL, "x", "x@example.org", true, nil)
	_, location, _ = navigate(
		t,
		base+"/sessions/oidc/callback?error=access_denied&state="+url.QueryEscape(state),
		set["__Host-intelcron_sso"],
	)
	if location != publicURL+"/sign-in?ssoError=cancelled" {
		t.Errorf("cancelled: %q", location)
	}

	// Admins-only password sign-in; the Users list shows how each user signs in; deactivated SSO users are refused.
	resp, body := anon.do(http.MethodPost, "/sessions", map[string]string{"email": "ada@example.org", "password": pw})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("Admin password sign-in: %d %v", resp.StatusCode, body)
	}
	admin := &client{t: t, base: base, cookie: strings.SplitN(resp.Header.Get("Set-Cookie"), ";", 2)[0]}
	_, invited := admin.do(http.MethodPost, "/users", map[string]string{"email": "dan@example.org", "role": "analyst"})
	danToken := strings.TrimPrefix(
		invited["setupLink"].(map[string]any)["url"].(string),
		publicURL+"/setup-password#token=",
	)
	resp, _ = anon.do(
		http.MethodPost,
		"/password-setup",
		map[string]string{"token": danToken, "password": pw},
	)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("Dan's password: %d", resp.StatusCode)
	}
	resp, body = anon.do(
		http.MethodPost,
		"/sessions",
		map[string]string{"email": "dan@example.org", "password": pw},
	)
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("Analyst password sign-in with admins-only: %d %v", resp.StatusCode, body)
	}
	_, list := admin.do(http.MethodGet, "/users", nil)
	methods := map[string]string{}
	for _, u := range list["items"].([]any) {
		m := u.(map[string]any)
		methods[m["email"].(string)] = toJSON(m["signInMethods"]) + " " + m["status"].(string)
	}
	if methods["ada@example.org"] != `["password","sso"] active` || methods["carol@example.org"] != `["sso"] active` ||
		methods["dan@example.org"] != `["password"] active` {
		t.Errorf("sign-in methods: %v", methods)
	}
	resp, _ = admin.do(
		http.MethodPatch,
		"/users/"+carol["id"].(string),
		map[string]bool{"active": false},
	)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("deactivate Carol: %d", resp.StatusCode)
	}
	location, _ = signIn(
		"/",
		"carol-sub",
		"carol@example.org",
		true,
		nil,
	)
	if location != publicURL+"/sign-in?ssoError=deactivated" {
		t.Errorf("deactivated SSO user: %q", location)
	}
}
