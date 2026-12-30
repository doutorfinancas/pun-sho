package api

import (
	"database/sql/driver"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/doutorfinancas/pun-sho/entity"
	"github.com/doutorfinancas/pun-sho/service"
	"github.com/doutorfinancas/pun-sho/test"
)

const destinationTestID = "8e0ee302-a208-425e-8a8b-2442b6f35873"

func newDestinationTestService(db *gorm.DB, cfg *Config) *service.ShortyService {
	fresh := func() *gorm.DB { return db.Session(&gorm.Session{NewDB: true}) }
	svc := service.NewShortyService(
		zap.NewNop(),
		&entity.ShortyRepository{Repository: test.NewMockRepository(fresh())},
		&entity.ShortyAccessRepository{Repository: test.NewMockRepository(fresh())},
		nil, "https://sho.example", "", 0, nil,
	)
	svc.SetDestinationPolicy(service.NewDestinationPolicy(zap.NewNop(), cfg.DestinationPolicy, cfg.AllowedDestinationHosts))
	return svc
}

func expectInsertShorty(mock sqlmock.Sqlmock, link string) {
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta(`INSERT INTO "shorties"`)).
		WithArgs(
			sqlmock.AnyArg(), link, sqlmock.AnyArg(), sqlmock.AnyArg(),
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
		).
		WillReturnRows(test.GenerateMockRows([]string{"id"}, [][]driver.Value{{destinationTestID}}))
	mock.ExpectCommit()
}

func expectFindShorty(mock sqlmock.Sqlmock, link string) {
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT * FROM "shorties"`)).
		WillReturnRows(test.GenerateMockRows([]string{"id", "public_id", "link"}, [][]driver.Value{{destinationTestID, "f2d9xGt", link}}))
}

func expectUpdateShorty(mock sqlmock.Sqlmock, link string) {
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta(`UPDATE "shorties"`)).
		WithArgs("f2d9xGt", link, sqlmock.AnyArg()).
		WillReturnResult(driver.RowsAffected(1))
	mock.ExpectCommit()
}

func serveAPI(svc *service.ShortyService, method, path, body string) *httptest.ResponseRecorder {
	r := gin.New()
	NewShortenerHandler(svc, nil).Routes(r.Group("/short"))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
	return rec
}

var anyDestinations = []string{
	"https://example.com/a?sig=a%2Fb%20c&z=1",
	"HTTPS://EXAMPLE.COM/",
	"http://192.0.2.1:8443/",
	"gopher://example.com/",
	"javascript:alert(1)",
	"data:text/html,hello",
	"//example.com",
	"https:example.com",
	"https:///example.com",
	"https://user@example.com",
	`https://example.com\@example.org`,
	"https://ex\u0430mple.com/",
	"https://example.com./",
	"www.x.pt",
	"not a url",
}

func TestDestinationPolicy_UnconfiguredAcceptsAnyLink(t *testing.T) {
	gin.SetMode(gin.TestMode)

	for _, link := range append([]string{""}, anyDestinations...) {
		t.Run("create/"+link, func(t *testing.T) {
			mock, db := test.NewMockDB()
			defer test.CheckMockDB(t, mock)
			expectInsertShorty(mock, link)
			body, err := json.Marshal(map[string]string{"link": link, "slug": ""})
			require.NoError(t, err)

			rec := serveAPI(newDestinationTestService(db, &Config{}), http.MethodPost, "/short", string(body))

			assert.Equal(t, http.StatusCreated, rec.Code)
			var got map[string]interface{}
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
			assert.Regexp(t, `^https://sho\.example/s/\w{10}$`, got["short_link"])
			delete(got, "short_link")
			delete(got, "created_at")
			assert.Equal(t, map[string]interface{}{
				"id": destinationTestID, "link": link, "TTL": nil, "redirection_limit": nil,
				"deleted_at": nil, "visits": 0.0, "redirects": 0.0,
			}, got)
		})
	}

	for _, link := range anyDestinations {
		t.Run("update/"+link, func(t *testing.T) {
			mock, db := test.NewMockDB()
			defer test.CheckMockDB(t, mock)
			expectFindShorty(mock, "https://old.example.com")
			mock.ExpectQuery(regexp.QuoteMeta(`"shorty_accesses"`)).WillReturnRows(sqlmock.NewRows([]string{"id"}))
			expectUpdateShorty(mock, link)
			body, err := json.Marshal(map[string]string{"link": link})
			require.NoError(t, err)

			rec := serveAPI(newDestinationTestService(db, &Config{}), http.MethodPatch, "/short/"+destinationTestID, string(body))

			assert.Equal(t, http.StatusOK, rec.Code)
			want, err := json.Marshal(link)
			require.NoError(t, err)
			assert.JSONEq(t, `{"id":"`+destinationTestID+`","link":`+string(want)+`,"TTL":null,"redirection_limit":null,`+
				`"created_at":null,"deleted_at":null,"short_link":"","visits":0,"redirects":0}`, rec.Body.String())
		})
	}
}

func TestDestinationPolicy_EnforcedAPIRefusal(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cfg := &Config{DestinationPolicy: "enforce", AllowedDestinationHosts: "example.com"}
	const body = `{"link":"https://example.org/"}`
	const want = `{"status":"error","message":["destination not allowed"]}`

	t.Run("create", func(t *testing.T) {
		mock, db := test.NewMockDB()
		defer test.CheckMockDB(t, mock)

		rec := serveAPI(newDestinationTestService(db, cfg), http.MethodPost, "/short", body)

		assert.Equal(t, http.StatusBadRequest, rec.Code)
		assert.JSONEq(t, want, rec.Body.String())
	})

	t.Run("update", func(t *testing.T) {
		mock, db := test.NewMockDB()
		defer test.CheckMockDB(t, mock)
		expectFindShorty(mock, "https://example.com")
		mock.ExpectQuery(regexp.QuoteMeta(`"shorty_accesses"`)).WillReturnRows(sqlmock.NewRows([]string{"id"}))

		rec := serveAPI(newDestinationTestService(db, cfg), http.MethodPatch, "/short/"+destinationTestID, body)

		assert.Equal(t, http.StatusBadRequest, rec.Code)
		assert.JSONEq(t, want, rec.Body.String())
	})
}

func TestDestinationPolicy_Forms(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Chdir("..")
	_, err := LoadTemplates(zap.NewNop())
	require.NoError(t, err)

	const refused = "destination not allowed"
	enforce := &Config{DestinationPolicy: "enforce", AllowedDestinationHosts: "example.com"}
	updatePath := "/links/" + destinationTestID

	tests := []struct {
		name         string
		cfg          *Config
		path         string
		limit        string
		wantLocation string
	}{
		{name: "create refused", cfg: enforce, path: "/links"},
		{name: "update refused", cfg: enforce, path: updatePath, limit: "77"},
		{name: "create unconfigured", cfg: &Config{}, path: "/links", wantLocation: "/app/links"},
		{name: "update unconfigured", cfg: &Config{}, path: updatePath, wantLocation: "/app/links/" + destinationTestID},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mock, db := test.NewMockDB()
			defer test.CheckMockDB(t, mock)
			if tt.path == updatePath {
				expectFindShorty(mock, "https://example.com/stored")
				mock.ExpectQuery(regexp.QuoteMeta(`FROM shorty_accesses`)).
					WillReturnRows(test.GenerateMockRows([]string{"visits", "redirects"}, [][]driver.Value{{int64(0), int64(0)}}))
			}
			if tt.wantLocation != "" {
				if tt.path == updatePath {
					expectUpdateShorty(mock, "https://example.org/")
				} else {
					expectInsertShorty(mock, "https://example.org/")
				}
			}

			r := gin.New()
			NewFrontendHandler(zap.NewNop(), newDestinationTestService(db, tt.cfg), nil, nil, "https://sho.example").Routes(r.Group(""))
			req := httptest.NewRequest(http.MethodPost, tt.path, strings.NewReader(url.Values{"link": {"https://example.org/"}, "redirection_limit": {tt.limit}}.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)

			if tt.wantLocation != "" {
				assert.Equal(t, http.StatusFound, rec.Code)
				assert.Equal(t, tt.wantLocation, rec.Header().Get("Location"))
				return
			}
			assert.Equal(t, http.StatusOK, rec.Code)
			assert.Contains(t, rec.Body.String(), refused)
			if tt.path == updatePath {
				assert.Contains(t, rec.Body.String(), `action="/app/links/`+destinationTestID+`"`)
				assert.Contains(t, rec.Body.String(), `value="https://example.org/"`)
				assert.Contains(t, rec.Body.String(), `value="77"`)
			}
		})
	}
}

// ignoreArgs accepts entity.Meta, whose Value method has a pointer receiver that sqlmock's default converter rejects.
type ignoreArgs struct{}

func (ignoreArgs) ConvertValue(interface{}) (driver.Value, error) { return "", nil }

func TestDestinationPolicy_Redirect(t *testing.T) {
	gin.SetMode(gin.TestMode)

	const unknownPage = "https://unknown.example/"
	report := &Config{}
	enforce := &Config{DestinationPolicy: "enforce", AllowedDestinationHosts: "example.com"}

	tests := []struct {
		link        string
		query       string
		wantReport  string
		wantEnforce string
	}{
		{link: "https://example.com/a?sig=a%2Fb%20c&z=1", wantReport: "https://example.com/a?sig=a%2Fb%20c&z=1", wantEnforce: "https://example.com/a?sig=a%2Fb%20c&z=1"},
		{link: "https://example.com/a?b=1", query: "?p=1&b=2", wantReport: "https://example.com/a?b=1&p=1", wantEnforce: "https://example.com/a?b=1&p=1"},
		{link: "https://partner.example.org/", wantReport: "https://partner.example.org/", wantEnforce: "https://partner.example.org/"},
		{link: "gopher://example.com/", wantReport: "gopher://example.com/", wantEnforce: unknownPage},
		{link: "javascript:alert(1)", wantReport: "javascript:alert(1)", wantEnforce: unknownPage},
		{link: "//example.com", wantReport: "//example.com", wantEnforce: unknownPage},
		{link: "https:example.com", wantReport: "https:example.com", wantEnforce: unknownPage},
		{link: "www.x.pt", wantReport: "/s/www.x.pt", wantEnforce: unknownPage},
		{link: "", wantReport: "/s/", wantEnforce: unknownPage},
	}

	for _, tt := range tests {
		for _, mode := range []struct {
			name string
			cfg  *Config
			want string
		}{{"unconfigured", report, tt.wantReport}, {"enforce", enforce, tt.wantEnforce}} {
			t.Run(mode.name+"/"+tt.link+tt.query, func(t *testing.T) {
				mock, db := test.NewMockDBWithConverter(ignoreArgs{})
				defer test.CheckMockDB(t, mock)
				expectFindShorty(mock, tt.link)
				mock.ExpectBegin()
				mock.ExpectQuery(regexp.QuoteMeta(`INSERT INTO "shorty_accesses"`)).
					WillReturnRows(test.GenerateMockRows([]string{"id"}, [][]driver.Value{{destinationTestID}}))
				mock.ExpectCommit()

				r := gin.New()
				NewURLHandler(unknownPage, newDestinationTestService(db, mode.cfg)).Routes(r.Group("/s"))
				rec := httptest.NewRecorder()
				r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/s/f2d9xGt"+tt.query, nil))

				assert.Equal(t, http.StatusFound, rec.Code)
				assert.Equal(t, mode.want, rec.Header().Get("Location"))
				if mode.want == unknownPage {
					assert.Empty(t, rec.Header().Get("Cache-Control"))
				} else {
					assert.Equal(t, "private, max-age=90", rec.Header().Get("Cache-Control"))
				}
			})
		}
	}
}
