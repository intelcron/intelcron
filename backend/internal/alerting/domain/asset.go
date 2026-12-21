package domain

import (
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// AssetType is what an Asset is (docs/PRODUCT.md: Asset).
type AssetType string

// The AssetType values.
const (
	AssetIP      AssetType = "ip"
	AssetIPRange AssetType = "ip-range"
	AssetDomain  AssetType = "domain"
)

// Asset is something the Organization owns, used for matching Observables against (docs/PRODUCT.md: Asset).
type Asset struct {
	ID, OrgID string
	Type      AssetType
	// Value is canonical: the IP, "start-end" for a range, the lower-case domain without a trailing dot.
	Value string
	// Start and End are the addresses an IP or IP range covers (both the IP itself for an IP); zero for a domain.
	Start, End   netip.Addr
	Organization string
	Description  string
	Labels       []string
	// Silenced Assets still match, but cause no Asset hit Alerts.
	Silenced bool
	// Matches is how many Observables match the Asset (in lists only, ADR-0021).
	Matches              int
	CreatedBy, UpdatedBy string
	CreatedAt, UpdatedAt time.Time
}

// AssetChange holds the fields to change; nil fields stay as they are.
type AssetChange struct {
	Type                             *AssetType
	Value, Organization, Description *string
	Labels                           *[]string
	Silenced                         *bool
}

// Limits of an Asset's fields.
const (
	MaxAssetOrganizationLength = 200
	MaxAssetDescriptionLength  = 2000
	MaxAssetLabels             = 20
	MaxAssetLabelLength        = 50
	maxDomainLength            = 253
)

// ErrAssetExists reports that the Organization already has an Asset with this type and value.
var ErrAssetExists = errors.New("this Asset already exists")

// A domain: labels of letters, digits and hyphens (not at either end), at least two of them; punycode (xn--) for
// other scripts.
var domainPattern = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// CheckAsset trims and checks an Asset and puts its value in canonical form: an IP (IPv4-mapped IPv6 as IPv4), a
// range "start-end" within one family whose start is not after its end, or a lower-case domain without a trailing
// dot. It also requires an organization name and checks the description and Labels (de-duplicated, ignoring case).
func CheckAsset(a Asset) (Asset, error) {
	a.Value = strings.TrimSpace(a.Value)
	a.Organization = strings.TrimSpace(a.Organization)
	a.Description = strings.TrimSpace(a.Description)
	var err error
	switch a.Type {
	case AssetIP:
		a.Start, err = parseIP(a.Value, "/value")
		a.End = a.Start
		a.Value = a.Start.String()
	case AssetIPRange:
		a.Start, a.End, err = parseRange(a.Value)
		a.Value = a.Start.String() + "-" + a.End.String()
	case AssetDomain:
		a.Value, err = checkDomain(a.Value)
		a.Start, a.End = netip.Addr{}, netip.Addr{}
	default:
		return a, InvalidFieldError{Field: "/type", Reason: "Choose ip, ip-range or domain."}
	}
	if err != nil {
		return a, err
	}
	switch {
	case a.Organization == "":
		return a, InvalidFieldError{Field: "/organization", Reason: "Enter the organization the Asset belongs to."}
	case utf8.RuneCountInString(a.Organization) > MaxAssetOrganizationLength:
		return a, InvalidFieldError{
			Field:  "/organization",
			Reason: fmt.Sprintf("An organization name has at most %d characters.", MaxAssetOrganizationLength),
		}
	case utf8.RuneCountInString(a.Description) > MaxAssetDescriptionLength:
		return a, InvalidFieldError{
			Field:  "/description",
			Reason: fmt.Sprintf("A description has at most %d characters.", MaxAssetDescriptionLength),
		}
	}
	a.Labels, err = checkAssetLabels(a.Labels)
	return a, err
}

// ApplyAssetChange returns a with the change applied and checked.
func ApplyAssetChange(a Asset, c AssetChange) (Asset, error) {
	if c.Type != nil {
		a.Type = *c.Type
	}
	if c.Value != nil {
		a.Value = *c.Value
	}
	if c.Organization != nil {
		a.Organization = *c.Organization
	}
	if c.Description != nil {
		a.Description = *c.Description
	}
	if c.Labels != nil {
		a.Labels = *c.Labels
	}
	if c.Silenced != nil {
		a.Silenced = *c.Silenced
	}
	return CheckAsset(a)
}

// ParseSearchIP returns the IP that s is, if it is one, so a search finds the IP and range Assets covering it.
func ParseSearchIP(s string) (netip.Addr, bool) {
	ip, err := netip.ParseAddr(strings.TrimSpace(s))
	if err != nil || ip.Zone() != "" {
		return netip.Addr{}, false
	}
	return ip.Unmap(), true
}

func parseIP(s, field string) (netip.Addr, error) {
	if s == "" {
		return netip.Addr{}, InvalidFieldError{Field: field, Reason: "Enter an IP address."}
	}
	ip, err := netip.ParseAddr(s)
	if err != nil || ip.Zone() != "" {
		return netip.Addr{}, InvalidFieldError{
			Field:  field,
			Reason: fmt.Sprintf("%q is not an IPv4 or IPv6 address.", s),
		}
	}
	return ip.Unmap(), nil
}

func parseRange(s string) (netip.Addr, netip.Addr, error) {
	from, to, ok := strings.Cut(s, "-")
	if !ok {
		return netip.Addr{}, netip.Addr{}, InvalidFieldError{
			Field:  "/value",
			Reason: "Enter a range as start-end, e.g. 192.0.2.0-192.0.2.255.",
		}
	}
	start, err := parseIP(strings.TrimSpace(from), "/value")
	if err != nil {
		return start, start, err
	}
	end, err := parseIP(strings.TrimSpace(to), "/value")
	if err != nil {
		return start, end, err
	}
	switch {
	case start.Is4() != end.Is4():
		return start, end, InvalidFieldError{
			Field:  "/value",
			Reason: "Start and end of a range are both IPv4 or both IPv6.",
		}
	case end.Less(start):
		return start, end, InvalidFieldError{Field: "/value", Reason: "The start of a range is not after its end."}
	}
	return start, end, nil
}

func checkDomain(s string) (string, error) {
	d := strings.TrimSuffix(strings.ToLower(s), ".")
	switch {
	case d == "":
		return d, InvalidFieldError{Field: "/value", Reason: "Enter a domain."}
	case len(d) > maxDomainLength:
		return d, InvalidFieldError{
			Field:  "/value",
			Reason: fmt.Sprintf("A domain has at most %d characters.", maxDomainLength),
		}
	case isIP(d):
		return d, InvalidFieldError{Field: "/value", Reason: "This is an IP address: choose the type IP."}
	case strings.HasPrefix(d, "*."):
		return d, InvalidFieldError{
			Field:  "/value",
			Reason: "Domains match exactly: enter each subdomain as its own Asset (no wildcards).",
		}
	case !domainPattern.MatchString(d):
		return d, InvalidFieldError{
			Field: "/value",
			Reason: fmt.Sprintf(
				"%q is not a domain: use letters, digits, hyphens and dots (punycode for other scripts).",
				s,
			),
		}
	}
	return d, nil
}

// isIP reports whether s is an IP address or ends in an all-digit label (no top-level domain is numeric).
func isIP(s string) bool {
	if _, err := netip.ParseAddr(s); err == nil {
		return true
	}
	last := s[strings.LastIndex(s, ".")+1:]
	return last != "" && strings.Trim(last, "0123456789") == ""
}

// checkAssetLabels trims Labels, drops empty ones and duplicates (case-insensitive, first spelling kept), and checks
// the limits (as a Query's Labels).
func checkAssetLabels(labels []string) ([]string, error) {
	out := []string{}
	for _, l := range labels {
		l = strings.TrimSpace(l)
		if l == "" || slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, l) }) {
			continue
		}
		if utf8.RuneCountInString(l) > MaxAssetLabelLength {
			return nil, InvalidFieldError{
				Field:  "/labels",
				Reason: fmt.Sprintf("A Label has at most %d characters.", MaxAssetLabelLength),
			}
		}
		out = append(out, l)
	}
	if len(out) > MaxAssetLabels {
		return nil, InvalidFieldError{
			Field:  "/labels",
			Reason: fmt.Sprintf("An Asset has at most %d Labels.", MaxAssetLabels),
		}
	}
	return out, nil
}

// AssetFilter selects a page of the Organization's Assets (filters as in the UI URL, ADR-0009); empty means any.
type AssetFilter struct {
	Types         []AssetType
	Organizations []string
	Labels        []string
	// Silenced is nil for both.
	Silenced *bool
	Search   string
	Sort     string
	Page     int
	PageSize int
}

// Asset list paging (ADR-0009).
const (
	DefaultAssetPageSize = 50
	MaxAssetPageSize     = 200
)

var assetSorts = []string{
	"value.asc", "value.desc", "organization.asc", "organization.desc", "updatedAt.desc", "updatedAt.asc",
}

// CheckAssetFilter fills in the defaults and checks the filter. Errors: InvalidFieldError.
func CheckAssetFilter(f AssetFilter) (AssetFilter, error) {
	for _, t := range f.Types {
		if t != AssetIP && t != AssetIPRange && t != AssetDomain {
			return f, InvalidFieldError{Field: "/type", Reason: "Choose ip, ip-range or domain."}
		}
	}
	f.Search = strings.TrimSpace(f.Search)
	if f.Sort == "" {
		f.Sort = "value.asc"
	}
	switch {
	case !slices.Contains(assetSorts, f.Sort):
		return f, InvalidFieldError{
			Field:  "/sort",
			Reason: "Sort by value, organization or updatedAt, with .asc or .desc.",
		}
	case f.Page < 0:
		return f, InvalidFieldError{Field: "/page", Reason: "Pages start at 1."}
	case f.PageSize < 0 || f.PageSize > MaxAssetPageSize:
		return f, InvalidFieldError{Field: "/pageSize", Reason: "Choose 1 to 200 Assets per page."}
	}
	if f.Page == 0 {
		f.Page = 1
	}
	if f.PageSize == 0 {
		f.PageSize = DefaultAssetPageSize
	}
	return f, nil
}

// AssetFacet is a filter value in use and how many Assets have it.
type AssetFacet struct {
	Value string
	Count int
}

// AssetPage is one page of Assets, how many match the filter, the filter values in use across the Organization, the
// display names of the users who created or changed them, and whether a rescan of the matches is pending.
type AssetPage struct {
	Items                                  []Asset
	Page, PageSize, Total                  int
	Types, Organizations, Labels, Silenced []AssetFacet
	Names                                  map[string]string
	// MatchingPending: an Asset change is not in the matches yet (its rescan has not finished, ADR-0021).
	MatchingPending bool
}

// AssetBulkAction is one action on several Assets at once.
type AssetBulkAction string

// The AssetBulkAction values.
const (
	BulkDelete    AssetBulkAction = "delete"
	BulkSilence   AssetBulkAction = "silence"
	BulkUnsilence AssetBulkAction = "unsilence"
)

// MaxAssetBulk is the most Assets one bulk action changes.
const MaxAssetBulk = 1000
