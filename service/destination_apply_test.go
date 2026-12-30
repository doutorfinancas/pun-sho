package service

import (
	"database/sql/driver"
	"regexp"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zapcore"

	"github.com/doutorfinancas/pun-sho/api/request"
	"github.com/doutorfinancas/pun-sho/entity"
	"github.com/doutorfinancas/pun-sho/test"
)

func TestShortyService_DestinationPolicy(t *testing.T) {
	longHost := strings.Repeat("a", 300) + ".com"
	utm := &request.UTMParams{Source: "s"}

	tests := []struct {
		name       string
		mode       string
		link       string
		utm        *request.UTMParams
		wantStored string
		wantReason string
		wantHost   string
		wantErr    bool
	}{
		{name: "report: allowed", link: "https://example.com/?sig=a%2Fb%20c&z=1", wantStored: "https://example.com/?sig=a%2Fb%20c&z=1"},
		{
			name: "report: violation is stored and logged", link: "https://evil.com/secret-path?id=secret",
			wantStored: "https://evil.com/secret-path?id=secret", wantReason: reasonHostNotListed, wantHost: "evil.com",
		},
		{name: "report: no host to log", link: "www.x.pt/secret", wantStored: "www.x.pt/secret", wantReason: reasonScheme},
		{name: "report: logged host is capped", link: "https://" + longHost, wantStored: "https://" + longHost, wantReason: reasonHostNotListed, wantHost: longHost[:253]},
		{name: "enforce: allowed", mode: "enforce", link: "https://example.com/?sig=a%2Fb%20c&z=1", wantStored: "https://example.com/?sig=a%2Fb%20c&z=1"},
		{name: "enforce: violation is refused", mode: "enforce", link: "https://evil.com/secret", wantReason: reasonHostNotListed, wantHost: "evil.com", wantErr: true},
		{name: "enforce: checks the link with its utm parameters", mode: "enforce", link: "https://example.com/a b", utm: utm, wantStored: "https://example.com/a%20b?utm_source=s"},
	}

	for _, operation := range []string{operationCreate, operationUpdate} {
		for _, tt := range tests {
			t.Run(operation+"/"+tt.name, func(t *testing.T) {
				mock, db := test.NewMockDB()
				defer test.CheckMockDB(t, mock)
				log, logs := observedLogger()
				s := &ShortyService{
					log:               log,
					shortyRepository:  &entity.ShortyRepository{Repository: test.NewMockRepository(db)},
					destinationPolicy: NewDestinationPolicy(log, tt.mode, "example.com"),
				}

				if !tt.wantErr {
					mock.ExpectBegin()
					if operation == operationCreate {
						mock.ExpectQuery(regexp.QuoteMeta(`INSERT INTO "shorties"`)).
							WithArgs(
								sqlmock.AnyArg(), tt.wantStored, sqlmock.AnyArg(), sqlmock.AnyArg(),
								sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
							).
							WillReturnRows(test.GenerateMockRows([]string{"id"}, [][]driver.Value{{uuid.New()}}))
					} else {
						mock.ExpectExec(regexp.QuoteMeta(`UPDATE "shorties"`)).
							WithArgs("test123", tt.wantStored, sqlmock.AnyArg(), sqlmock.AnyArg()).
							WillReturnResult(driver.RowsAffected(1))
					}
					mock.ExpectCommit()
				}

				var err error
				if operation == operationCreate {
					_, err = s.Create(&request.CreateShorty{Link: tt.link, UTM: tt.utm, Labels: []string{"news"}})
				} else {
					m := &entity.Shorty{ID: uuid.New(), PublicID: "test123", Link: "https://old.example.com", Labels: entity.StringArray{"news"}}
					_, err = s.Update(&request.UpdateShorty{Link: tt.link, UTM: tt.utm, Cancel: tt.wantErr}, m)
					if tt.wantErr {
						assert.Equal(t, "https://old.example.com", m.Link)
						assert.Nil(t, m.DeletedAt)
					}
				}

				if tt.wantErr {
					var valErr *ValidationError
					require.ErrorAs(t, err, &valErr)
					assert.Equal(t, "destination not allowed", valErr.Error())
				} else {
					require.NoError(t, err)
				}

				if tt.wantReason == "" {
					assert.Zero(t, logs.Len())
					return
				}
				require.Equal(t, 1, logs.Len())
				entry := logs.All()[0]
				assert.Equal(t, zapcore.WarnLevel, entry.Level)
				assert.Equal(t, map[string]interface{}{
					"reason":    tt.wantReason,
					"host":      tt.wantHost,
					"operation": operation,
					"labels":    []interface{}{"news"},
					"enforced":  tt.mode == "enforce",
				}, entry.ContextMap())
			})
		}
	}
}

func TestShortyService_UpdateWithoutLinkSkipsDestinationPolicy(t *testing.T) {
	mock, db := test.NewMockDB()
	defer test.CheckMockDB(t, mock)
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta(`UPDATE "shorties"`)).WillReturnResult(driver.RowsAffected(1))
	mock.ExpectCommit()

	log, logs := observedLogger()
	s := &ShortyService{
		log:               log,
		shortyRepository:  &entity.ShortyRepository{Repository: test.NewMockRepository(db)},
		destinationPolicy: NewDestinationPolicy(log, "enforce", "example.com"),
	}

	_, err := s.Update(&request.UpdateShorty{Labels: []string{"new"}}, &entity.Shorty{ID: uuid.New(), Link: "gopher://old"})

	require.NoError(t, err)
	assert.Zero(t, logs.Len())
}
