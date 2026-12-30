package service

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"github.com/doutorfinancas/pun-sho/entity"
)

func observedLogger() (*zap.Logger, *observer.ObservedLogs) {
	core, logs := observer.New(zapcore.DebugLevel)
	return zap.New(core), logs
}

func TestDestinationPolicy_Violation(t *testing.T) {
	const list = "good.com,*.good.com,EXACT.example.com"

	tests := []struct {
		name  string
		hosts string
		link  string
		want  string
	}{
		{name: "https", link: "https://example.com/a?b=c#d"},
		{name: "http", link: "http://example.com"},
		{name: "upper case", link: "HTTPS://EXAMPLE.COM/Path"},
		{name: "port 80", link: "http://example.com:80/"},
		{name: "port 443", link: "https://example.com:443/"},
		{name: "ip without a list", link: "https://192.0.2.1/"},
		{name: "ipv6 without a list", link: "https://[2001:db8::1]/"},
		{name: "non-ascii path", link: "https://example.com/salário"},
		{name: "escaped query", link: "https://example.com/?sig=a%2Fb%20c&z=1"},

		{name: "gopher", link: "gopher://example.com/", want: reasonScheme},
		{name: "ftp", link: "ftp://example.com/", want: reasonScheme},
		{name: "javascript", link: "javascript:alert(1)", want: reasonScheme},
		{name: "javascript with authority", link: "javascript://example.com/%0Aalert(1)", want: reasonScheme},
		{name: "data", link: "data:text/html,hello", want: reasonScheme},
		{name: "scheme relative", link: "//evil.com", want: reasonScheme},
		{name: "no scheme", link: "www.x.pt", want: reasonScheme},
		{name: "empty", link: "", want: reasonScheme},
		{name: "no slashes", link: "https:evil.com", want: reasonNoHost},
		{name: "three slashes", link: "https:///evil.com", want: reasonNoHost},
		{name: "port only", link: "https://:443/", want: reasonNoHost},
		{name: "userinfo", link: "https://good.com@evil.com", want: reasonUserinfo},
		{name: "empty userinfo", link: "https://@evil.com", want: reasonUserinfo},
		{name: "backslash in host", link: `https://good.com\@evil.com`, want: reasonForbiddenCharacter},
		{name: "backslash in path", link: `https://good.com/\evil.com`, want: reasonForbiddenCharacter},
		{name: "leading space", link: " https://example.com", want: reasonForbiddenCharacter},
		{name: "inner space", link: "https://example.com/a b", want: reasonForbiddenCharacter},
		{name: "non-breaking space", link: "https://example.com/a\u00a0b", want: reasonForbiddenCharacter},
		{name: "newline", link: "https://example.com/\nX: y", want: reasonForbiddenCharacter},
		{name: "null byte", link: "https://example.com/\x00", want: reasonForbiddenCharacter},
		{name: "unicode look-alike host", link: "https://g\u043e\u043ed.com/", want: reasonNonASCIIHost},
		{name: "escaped unicode host", link: "https://g%D0%BEod.com/", want: reasonNonASCIIHost},
		{name: "trailing dot", link: "https://good.com./", want: reasonTrailingDot},
		{name: "odd port", link: "https://good.com:8443/", want: reasonPort},
		{name: "bad escape", link: "https://good.com/%zz", want: reasonUnparseable},

		{name: "listed host", hosts: list, link: "https://good.com/"},
		{name: "listed subdomain", hosts: list, link: "https://a.b.good.com/"},
		{name: "listed host in upper case", hosts: list, link: "https://WWW.GOOD.COM/"},
		{name: "upper case entry", hosts: list, link: "https://exact.example.com/"},
		{name: "exact entry does not match a subdomain", hosts: list, link: "https://a.exact.example.com/", want: reasonHostNotListed},
		{name: "wildcard never matches the apex", hosts: "*.good.com", link: "https://good.com/", want: reasonHostNotListed},
		{name: "listed name as a prefix", hosts: list, link: "https://good.com.evil.com", want: reasonHostNotListed},
		{name: "listed name without a label boundary", hosts: list, link: "https://evilgood.com", want: reasonHostNotListed},
		{name: "empty first label", hosts: "*.good.com", link: "https://.good.com/", want: reasonHostNotListed},
		{name: "ip with a list", hosts: list, link: "https://192.0.2.1/", want: reasonHostNotListed},
		{name: "listed ip", hosts: "192.0.2.1", link: "https://192.0.2.1/"},
		{name: "ip never matches a wildcard", hosts: "*.0.2.1", link: "https://192.0.2.1/", want: reasonHostNotListed},
		{name: "userinfo with a listed host", hosts: list, link: "https://evil.com@good.com", want: reasonUserinfo},
		{name: "blank list is no list", hosts: " , ,", link: "https://example.com/"},
		{name: "a list with only malformed entries still restricts", hosts: "https://good.com", link: "https://good.com/", want: reasonHostNotListed},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := NewDestinationPolicy(zap.NewNop(), DestinationPolicyEnforce, tt.hosts)

			got, _ := p.violation(tt.link)

			assert.Equal(t, tt.want, got)
		})
	}
}

func TestNewDestinationPolicy(t *testing.T) {
	const enforceWithoutList = "DESTINATION_POLICY is enforce but ALLOWED_DESTINATION_HOSTS is empty, any http or https host is accepted"
	const malformed = "skipping malformed ALLOWED_DESTINATION_HOSTS entry"

	tests := []struct {
		name         string
		mode         string
		hosts        string
		wantEnforce  bool
		wantWarnings []string
		wantIndexes  []int64
	}{
		{name: "unset means report"},
		{name: "report", mode: "report"},
		{name: "unknown means report", mode: "enforced", wantWarnings: []string{"unknown DESTINATION_POLICY, using report"}},
		{name: "enforce without a list", mode: "enforce", wantEnforce: true, wantWarnings: []string{enforceWithoutList}},
		{name: "enforce with a list", mode: " Enforce ", hosts: "example.com", wantEnforce: true},
		{
			name:         "malformed entries are reported by index",
			hosts:        "example.com,https://a.com,*,*.,a..com,.a.com,a.com.,a.*.com,exámple.com,a.com:443,,*.example.com",
			wantWarnings: []string{malformed, malformed, malformed, malformed, malformed, malformed, malformed, malformed, malformed},
			wantIndexes:  []int64{1, 2, 3, 4, 5, 6, 7, 8, 9},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			log, logs := observedLogger()

			p := NewDestinationPolicy(log, tt.mode, tt.hosts)

			assert.Equal(t, tt.wantEnforce, p.enforce)

			var warnings []string
			var indexes []int64
			for _, e := range logs.All() {
				warnings = append(warnings, e.Message)
				for k, v := range e.ContextMap() {
					assert.Equal(t, "index", k, "only the index may be logged")
					indexes = append(indexes, v.(int64))
				}
			}
			assert.Equal(t, tt.wantWarnings, warnings)
			assert.Equal(t, tt.wantIndexes, indexes)
		})
	}
}

func TestShortyService_CanRedirect(t *testing.T) {
	tests := []struct {
		link     string
		want     bool
		wantHost string
	}{
		{link: "https://example.com/a?b=c", want: true},
		{link: "HTTP://EXAMPLE.COM", want: true},
		{link: "https://partner.example.org/not-listed", want: true},
		{link: "https://partner.example.org:8443/", want: true},
		{link: "https://example.com/100%", want: true},
		{link: "https://example.com/a b", want: true},
		{link: "https://example.com?u=http://x y", want: true},
		{link: "gopher://example.com/", wantHost: "example.com"},
		{link: "javascript:alert(1)"},
		{link: "javascript://example.com/%0Aalert(1)", wantHost: "example.com"},
		{link: "data:text/html,https://example.com"},
		{link: "//example.com", wantHost: "example.com"},
		{link: "https:example.com"},
		{link: "https:///example.com"},
		{link: `https://\example.com`},
		{link: " https://example.com", wantHost: "example.com"},
		{link: "www.x.pt/https://example.com"},
		{link: ""},
	}

	for _, mode := range []string{DestinationPolicyReport, DestinationPolicyEnforce} {
		for _, tt := range tests {
			t.Run(mode+"/"+tt.link, func(t *testing.T) {
				log, logs := observedLogger()
				s := &ShortyService{log: log, destinationPolicy: NewDestinationPolicy(log, mode, "example.com")}

				got := s.CanRedirect(&entity.Shorty{Link: tt.link, Labels: entity.StringArray{"news"}})

				assert.Equal(t, tt.want || mode == DestinationPolicyReport, got)
				if tt.want {
					assert.Zero(t, logs.Len())
					return
				}
				assert.Equal(t, 1, logs.Len())
				assert.Equal(t, map[string]interface{}{
					"reason":    reasonNotAbsoluteHTTP,
					"host":      tt.wantHost,
					"operation": operationRedirect,
					"labels":    []interface{}{"news"},
					"enforced":  mode == DestinationPolicyEnforce,
				}, logs.All()[0].ContextMap())
			})
		}
	}
}

func TestDestinationPolicy_ViolationHost(t *testing.T) {
	tests := map[string]string{
		"https://example.com/secret/50%":      "example.com",
		"https://example.com/#50%":            "example.com",
		"https://example.com \n":              "example.com",
		"https://user:secret@example.com/50%": "example.com",
		`https://good.com\@evil.com/secret`:   "good.com",
		"https://example.com:8443/secret":     "example.com",
		"mailto:someone@example.com":          "",
		"www.x.pt/secret":                     "",
		"https://exa mple.com/secret":         "",
	}

	for link, want := range tests {
		t.Run(link, func(t *testing.T) {
			reason, host := NewDestinationPolicy(zap.NewNop(), "", "").violation(link)

			assert.NotEmpty(t, reason)
			assert.Equal(t, want, host)
		})
	}
}

func TestShortyService_CanRedirectWithoutPolicy(t *testing.T) {
	assert.True(t, (&ShortyService{}).CanRedirect(&entity.Shorty{Link: "gopher://example.com"}))
}
