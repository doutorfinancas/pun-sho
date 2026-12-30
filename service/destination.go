package service

import (
	"net"
	"net/url"
	"strings"
	"unicode"

	"go.uber.org/zap"

	"github.com/doutorfinancas/pun-sho/entity"
)

const (
	DestinationPolicyReport  = "report"
	DestinationPolicyEnforce = "enforce"

	schemeHTTP  = "http"
	schemeHTTPS = "https"

	schemeSeparator  = "://"
	wildcardPrefix   = "*."
	maxLoggedHostLen = 253
)

const (
	reasonForbiddenCharacter = "forbidden_character"
	reasonUnparseable        = "unparseable"
	reasonScheme             = "scheme_not_allowed"
	reasonNoHost             = "missing_host"
	reasonUserinfo           = "userinfo"
	reasonNonASCIIHost       = "non_ascii_host"
	reasonTrailingDot        = "trailing_dot"
	reasonPort               = "port_not_allowed"
	reasonHostNotListed      = "host_not_listed"
	reasonNotAbsoluteHTTP    = "not_absolute_http_url"
)

const (
	operationCreate   = "create"
	operationUpdate   = "update"
	operationRedirect = "redirect"
)

// DestinationPolicy decides which destinations a short link may point to.
// Violations are only logged unless the policy enforces.
type DestinationPolicy struct {
	enforce       bool
	restrictHosts bool
	exactHosts    map[string]struct{}
	hostSuffixes  []string
}

// NewDestinationPolicy builds the policy from its raw configuration: the mode, and a comma-separated list of `host` or `*.suffix`.
func NewDestinationPolicy(log *zap.Logger, mode, allowedHosts string) *DestinationPolicy {
	p := &DestinationPolicy{exactHosts: make(map[string]struct{})}

	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", DestinationPolicyReport:
	case DestinationPolicyEnforce:
		p.enforce = true
	default:
		log.Warn("unknown DESTINATION_POLICY, using report")
	}

	for i, raw := range strings.Split(allowedHosts, ",") {
		entry := strings.ToLower(strings.TrimSpace(raw))
		if entry == "" {
			continue
		}

		// set even when the entry is malformed: a list of typos must not turn the host rule off
		p.restrictHosts = true

		host := strings.TrimPrefix(entry, wildcardPrefix)
		if !isHostPattern(host) {
			log.Warn("skipping malformed ALLOWED_DESTINATION_HOSTS entry", zap.Int("index", i))
			continue
		}

		if host != entry {
			p.hostSuffixes = append(p.hostSuffixes, "."+host)
		} else {
			p.exactHosts[host] = struct{}{}
		}
	}

	if p.enforce && !p.restrictHosts {
		log.Warn("DESTINATION_POLICY is enforce but ALLOWED_DESTINATION_HOSTS is empty, any http or https host is accepted")
	}

	return p
}

// violation returns why link is not an acceptable destination, or an empty reason when it is.
// The host is returned for logging whenever it could be determined.
func (p *DestinationPolicy) violation(link string) (reason, host string) {
	u, err := url.Parse(link)
	if err == nil {
		host = u.Hostname()
	} else {
		host = hostForLog(link)
	}

	switch {
	case strings.ContainsFunc(link, isForbiddenRune):
		return reasonForbiddenCharacter, host
	case err != nil:
		return reasonUnparseable, host
	case u.Scheme != schemeHTTP && u.Scheme != schemeHTTPS:
		return reasonScheme, host
	case host == "":
		return reasonNoHost, host
	case u.User != nil:
		return reasonUserinfo, host
	case strings.ContainsFunc(host, func(r rune) bool { return r > unicode.MaxASCII }):
		return reasonNonASCIIHost, host
	case strings.HasSuffix(host, "."):
		return reasonTrailingDot, host
	case u.Port() != "" && u.Port() != "80" && u.Port() != "443":
		return reasonPort, host
	case !p.hostAllowed(host):
		return reasonHostNotListed, host
	}

	return "", host
}

func (p *DestinationPolicy) hostAllowed(host string) bool {
	if !p.restrictHosts {
		return true
	}

	host = strings.ToLower(host)
	if _, ok := p.exactHosts[host]; ok {
		return true
	}

	// "10.0.0.1" must not match "*.0.0.1"
	if net.ParseIP(host) != nil {
		return false
	}

	for _, suffix := range p.hostSuffixes {
		if len(host) > len(suffix) && strings.HasSuffix(host, suffix) {
			return true
		}
	}

	return false
}

func isForbiddenRune(r rune) bool {
	return r == '\\' || unicode.IsSpace(r) || unicode.IsControl(r)
}

func isHostPattern(host string) bool {
	for _, label := range strings.Split(host, ".") {
		if label == "" {
			return false
		}
		for _, r := range label {
			if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' && r != '_' {
				return false
			}
		}
	}

	return true
}

// checkDestination applies the policy to a link about to be stored. The link itself is never logged, it may carry personal data.
func (s *ShortyService) checkDestination(link, operation string, labels []string) error {
	if s.destinationPolicy == nil {
		return nil
	}

	reason, host := s.destinationPolicy.violation(link)
	if reason == "" {
		return nil
	}

	s.logDestinationViolation(reason, host, operation, labels)

	if s.destinationPolicy.enforce {
		return &ValidationError{Message: "destination not allowed"}
	}

	return nil
}

// CanRedirect tells whether a stored link may still be followed. Only its scheme and host are checked, so links older than the policy keep working.
func (s *ShortyService) CanRedirect(sh *entity.Shorty) bool {
	if s.destinationPolicy == nil || isAbsoluteHTTPURL(sh.Link) {
		return true
	}

	s.logDestinationViolation(reasonNotAbsoluteHTTP, hostForLog(sh.Link), operationRedirect, sh.Labels)

	return !s.destinationPolicy.enforce
}

func isAbsoluteHTTPURL(link string) bool {
	u, err := parseOrigin(link)

	return err == nil && (u.Scheme == schemeHTTP || u.Scheme == schemeHTTPS) && u.Hostname() != ""
}

// parseOrigin parses only the scheme and authority: browsers follow paths and queries that url.Parse rejects, such as "/100%".
func parseOrigin(link string) (*url.URL, error) {
	scheme, rest, found := strings.Cut(link, schemeSeparator)
	if !found {
		return url.Parse(link)
	}

	if i := strings.IndexAny(rest, `/\?#`); i >= 0 {
		rest = rest[:i]
	}

	return url.Parse(scheme + schemeSeparator + rest)
}

// hostForLog finds the host even in links that are refused for something outside it.
func hostForLog(link string) string {
	u, err := parseOrigin(strings.TrimSpace(link))
	if err != nil {
		return ""
	}

	return u.Hostname()
}

func (s *ShortyService) logDestinationViolation(reason, host, operation string, labels []string) {
	if len(host) > maxLoggedHostLen {
		host = host[:maxLoggedHostLen]
	}

	s.log.Warn("destination violates the policy",
		zap.String("reason", reason),
		zap.String("host", host),
		zap.String("operation", operation),
		zap.Strings("labels", labels),
		zap.Bool("enforced", s.destinationPolicy.enforce),
	)
}
