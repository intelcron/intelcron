package domain

import (
	"errors"
	"strings"
	"time"
)

// SSOSignInLifetime is how long a started SSO sign-in may take at the identity provider.
const SSOSignInLifetime = 10 * time.Minute

// SSOAttempt is an SSO sign-in in progress (ADR-0010: Authorization Code flow with PKCE, state and nonce).
// State and browser binding are stored only as hashes.
type SSOAttempt struct {
	StateHash    []byte
	BrowserHash  []byte
	Nonce        string
	CodeVerifier string
	ReturnURL    string
	ExpiresAt    time.Time
}

// SSOClaims are the verified ID token claims IntelCron uses.
type SSOClaims struct {
	Subject       string
	Email         string
	EmailVerified bool
	Name          string
}

// SSO errors; each maps to a message on the sign-in page.
var (
	ErrSSOFailed           = errors.New("single sign-on failed; try again")
	ErrSSOCancelled        = errors.New("single sign-on was cancelled")
	ErrSSONoEmail          = errors.New("the identity provider did not share an email address")
	ErrSSOEmailUnverified  = errors.New("the identity provider has not verified the email")
	ErrSSOOtherIdentity    = errors.New("this account is already linked to another single sign-on identity")
	ErrPasswordSignInAdmin = errors.New("sign in with single sign-on; only Admins may use a password")
)

// SSOMatch says what to do with the user an SSO sign-in belongs to.
type SSOMatch int

const (
	// SSOUseExisting signs in the user already linked to this subject.
	SSOUseExisting SSOMatch = iota
	// SSOLinkExisting links this subject to the user with the same (verified) email, then signs them in.
	SSOLinkExisting
	// SSOCreate creates a new Viewer for a verified email nobody has yet (docs/PRODUCT.md, User).
	SSOCreate
)

// MatchSSOUser decides which user an SSO sign-in belongs to: the user linked to the subject, else, when the
// identity provider verified the email, the user with that email if they have no other SSO identity, else a
// new Viewer. An unverified email never links or creates a user: anyone could otherwise take an address
// before its owner is invited (docs/PRODUCT.md, User). Errors: ErrUserDeactivated, ErrSSONoEmail,
// ErrSSOEmailUnverified, ErrSSOOtherIdentity.
func MatchSSOUser(bySubject, byEmail *User, c SSOClaims) (SSOMatch, error) {
	switch {
	case bySubject != nil:
		if !bySubject.Active {
			return 0, ErrUserDeactivated
		}
		return SSOUseExisting, nil
	case NormalizeEmail(c.Email) == "" || CheckEmail(NormalizeEmail(c.Email)) != nil:
		return 0, ErrSSONoEmail
	case !c.EmailVerified:
		return 0, ErrSSOEmailUnverified
	case byEmail == nil:
		return SSOCreate, nil
	case byEmail.OIDCSubject != "":
		return 0, ErrSSOOtherIdentity
	case !byEmail.Active:
		return 0, ErrUserDeactivated
	default:
		return SSOLinkExisting, nil
	}
}

// SSODisplayName is the display name for a user created by SSO: the name claim, else the email.
func SSODisplayName(c SSOClaims) string {
	name, err := CheckDisplayName(c.Name, NormalizeEmail(c.Email))
	if err != nil {
		return NormalizeEmail(c.Email)
	}
	return name
}

// SafeReturnPath keeps a return URL only when it is a path in IntelCron itself ("/queries?x=1"), so a
// sign-in can never send the browser to another site; anything else becomes "/".
func SafeReturnPath(p string) string {
	isPath := strings.HasPrefix(p, "/")
	// "//host" and "/\\host" are read by browsers as another host.
	otherHost := strings.HasPrefix(p, "//") || strings.HasPrefix(p, "/\\")
	if !isPath || otherHost || strings.ContainsAny(p, "\r\n\t") || len(p) > 2000 {
		return "/"
	}
	return p
}

// PasswordSignInAllowed applies INTELCRON_LOCAL_SIGNIN: with adminsOnly, only Admins may use a password.
func PasswordSignInAllowed(role Role, adminsOnly bool) bool {
	return !adminsOnly || role == Admin
}
