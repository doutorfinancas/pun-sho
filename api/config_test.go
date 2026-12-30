package api

import (
	"testing"

	"github.com/Netflix/go-env"
	"github.com/stretchr/testify/assert"
)

func TestConfig_GetConfiguredSocialBots(t *testing.T) {
	tests := []struct {
		name              string
		allowedSocialBots string
		expected          []string
	}{
		{
			name:              "Empty configuration should return empty slice",
			allowedSocialBots: "",
			expected:          []string{},
		},
		{
			name:              "Single bot configuration",
			allowedSocialBots: "facebookexternalhit",
			expected:          []string{"facebookexternalhit"},
		},
		{
			name:              "Multiple bots configuration",
			allowedSocialBots: "facebookexternalhit,googlebot,linkedinbot",
			expected:          []string{"facebookexternalhit", "googlebot", "linkedinbot"},
		},
		{
			name:              "Configuration with spaces should be trimmed",
			allowedSocialBots: " facebookexternalhit , googlebot , linkedinbot ",
			expected:          []string{"facebookexternalhit", "googlebot", "linkedinbot"},
		},
		{
			name:              "Configuration with empty values should be filtered",
			allowedSocialBots: "facebookexternalhit,,googlebot,",
			expected:          []string{"facebookexternalhit", "googlebot"},
		},
		{
			name:              "Instagram bots configuration",
			allowedSocialBots: "instagram,instagrambot",
			expected:          []string{"instagram", "instagrambot"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := &Config{
				AllowedSocialBots: tt.allowedSocialBots,
			}
			result := config.GetConfiguredSocialBots()
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestConfig_LoadsDestinationPolicyAndTokensFromEnv(t *testing.T) {
	config := &Config{}

	err := env.Unmarshal(env.EnvSet{
		"AUTH_TOKEN":                "current",
		"AUTH_TOKEN_NEXT":           "next",
		"DESTINATION_POLICY":        "enforce",
		"ALLOWED_DESTINATION_HOSTS": "example.com",
	}, config)

	assert.NoError(t, err)
	assert.Equal(t, "current", config.Token)
	assert.Equal(t, "next", config.NextToken)
	assert.Equal(t, "enforce", config.DestinationPolicy)
	assert.Equal(t, "example.com", config.AllowedDestinationHosts)
}
