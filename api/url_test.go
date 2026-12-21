package api

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestMergeQueryParams(t *testing.T) {
	tests := []struct {
		name     string
		link     string
		incoming url.Values
		want     string
	}{
		{
			name:     "no incoming params keeps link untouched",
			link:     "https://www.doutorfinancas.pt/ferramentas/simulador-salario-liquido-2026/",
			incoming: url.Values{},
			want:     "https://www.doutorfinancas.pt/ferramentas/simulador-salario-liquido-2026/",
		},
		{
			name:     "forwards param to destination",
			link:     "https://www.doutorfinancas.pt/ferramentas/simulador-salario-liquido-2026/",
			incoming: url.Values{"p": []string{"1"}},
			want:     "https://www.doutorfinancas.pt/ferramentas/simulador-salario-liquido-2026/?p=1",
		},
		{
			name:     "merges with existing destination params",
			link:     "https://example.pt/page?utm_source=newsletter",
			incoming: url.Values{"p": []string{"1"}},
			want:     "https://example.pt/page?utm_source=newsletter&p=1",
		},
		{
			name:     "keeps destination param order and escaping untouched",
			link:     "https://example.pt/page?sig=abc&z=1&a=2&q=hello%20world",
			incoming: url.Values{"p": []string{"1"}},
			want:     "https://example.pt/page?sig=abc&z=1&a=2&q=hello%20world&p=1",
		},
		{
			name:     "does not drop an unparseable destination query",
			link:     "https://example.pt/page?b=1;c=2",
			incoming: url.Values{"p": []string{"1"}},
			want:     "https://example.pt/page?b=1;c=2&p=1",
		},
		{
			name:     "semicolon separated destination key still wins on conflict",
			link:     "https://example.pt/page?b=1;c=2",
			incoming: url.Values{"b": []string{"intruso"}, "p": []string{"1"}},
			want:     "https://example.pt/page?b=1;c=2&p=1",
		},
		{
			name:     "key after a semicolon separator also wins on conflict",
			link:     "https://example.pt/page?b=1;c=2",
			incoming: url.Values{"c": []string{"intruso"}},
			want:     "https://example.pt/page?b=1;c=2",
		},
		{
			name:     "empty destination key wins on conflict",
			link:     "https://example.pt/page?=owner",
			incoming: url.Values{"": []string{"visitor"}, "p": []string{"1"}},
			want:     "https://example.pt/page?=owner&p=1",
		},
		{
			name:     "empty destination key after a semicolon wins on conflict",
			link:     "https://example.pt/page?b=1;=owner",
			incoming: url.Values{"": []string{"visitor"}},
			want:     "https://example.pt/page?b=1;=owner",
		},
		{
			name:     "empty field does not reserve the empty key",
			link:     "https://example.pt/page?a=1&&b=2",
			incoming: url.Values{"": []string{"visitor"}},
			want:     "https://example.pt/page?a=1&&b=2&=visitor",
		},
		{
			name:     "percent encoded destination key wins on conflict",
			link:     "https://example.pt/page?a%20b=1",
			incoming: url.Values{"a b": []string{"intruso"}, "p": []string{"1"}},
			want:     "https://example.pt/page?a%20b=1&p=1",
		},
		{
			name:     "keeps valueless destination key as-is",
			link:     "https://example.pt/page?empty",
			incoming: url.Values{"p": []string{"1"}},
			want:     "https://example.pt/page?empty&p=1",
		},
		{
			name:     "returns link untouched when every incoming key conflicts",
			link:     "https://example.pt/page?p=destino",
			incoming: url.Values{"p": []string{"1"}},
			want:     "https://example.pt/page?p=destino",
		},
		{
			name:     "destination param wins on conflict",
			link:     "https://example.pt/page?utm_source=newsletter",
			incoming: url.Values{"utm_source": []string{"coverflex"}, "p": []string{"1"}},
			want:     "https://example.pt/page?utm_source=newsletter&p=1",
		},
		{
			name:     "keeps fragment",
			link:     "https://example.pt/page#resultados",
			incoming: url.Values{"p": []string{"1"}},
			want:     "https://example.pt/page?p=1#resultados",
		},
		{
			name:     "forwards repeated values",
			link:     "https://example.pt/page",
			incoming: url.Values{"p": []string{"1", "2"}},
			want:     "https://example.pt/page?p=1&p=2",
		},
		{
			name:     "encodes special characters",
			link:     "https://example.pt/page",
			incoming: url.Values{"q": []string{"salário líquido"}},
			want:     "https://example.pt/page?q=sal%C3%A1rio+l%C3%ADquido",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, mergeQueryParams(tt.link, tt.incoming))
		})
	}
}
