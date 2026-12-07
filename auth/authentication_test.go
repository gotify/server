package auth

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gotify/server/v3/auth/password"
	gerror "github.com/gotify/server/v3/error"
	"github.com/gotify/server/v3/mode"
	"github.com/gotify/server/v3/model"
	"github.com/gotify/server/v3/test/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
)

func TestSuite(t *testing.T) {
	suite.Run(t, new(AuthenticationSuite))
}

type AuthenticationSuite struct {
	suite.Suite
	auth *Auth
	DB   *testdb.Database
}

func (s *AuthenticationSuite) SetupSuite() {
	mode.Set(mode.TestDev)
	s.DB = testdb.NewDB(s.T())
	s.auth = &Auth{DB: s.DB, LocalAuthEnabled: true, CrossOrigin: http.NewCrossOriginProtection()}

	now := time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC)
	timeNow = func() time.Time { return now }

	elevated := now.Add(time.Hour)
	expired := now.Add(-time.Hour)

	pw, err := password.CreatePassword("pw", 5)
	require.NoError(s.T(), err)

	s.DB.CreateUser(&model.User{
		Name:         "existing",
		Pass:         pw,
		Admin:        false,
		Applications: []model.Application{{Token: "apptoken", Name: "backup server1", Description: "irrelevant"}},
		Clients: []model.Client{
			{Token: "clienttoken", Name: "android phone1"},
			{Token: "clienttoken_elevated", Name: "elevated phone1", ElevatedUntil: &elevated},
			{Token: "clienttoken_expired", Name: "expired phone1", ElevatedUntil: &expired},
		},
	})

	s.DB.CreateUser(&model.User{
		Name:         "admin",
		Pass:         pw,
		Admin:        true,
		Applications: []model.Application{{Token: "apptoken_admin", Name: "backup server2", Description: "irrelevant"}},
		Clients: []model.Client{
			{Token: "clienttoken_admin", Name: "android phone2"},
			{Token: "clienttoken_admin_elevated", Name: "elevated phone2", ElevatedUntil: &elevated},
		},
	})

	// client whose user does not exist anymore
	s.DB.CreateClient(&model.Client{Token: "clienttoken_orphan_elevated", Name: "orphan phone", UserID: 999, ElevatedUntil: &elevated})
}

func (s *AuthenticationSuite) TearDownSuite() {
	timeNow = time.Now
	s.DB.Close()
}

func (s *AuthenticationSuite) TestQueryToken() {
	// not existing token
	s.assertQueryRequest("token", "ergerogerg", s.auth.RequireApplicationToken, 401)
	s.assertQueryRequest("token", "ergerogerg", s.auth.RequireClient, 401)
	s.assertQueryRequest("token", "ergerogerg", s.auth.RequireAdmin, 401)
	s.assertQueryRequest("token", "ergerogerg", s.auth.RequireElevatedClient, 401)

	// not existing key
	s.assertQueryRequest("tokenx", "clienttoken", s.auth.RequireApplicationToken, 401)
	s.assertQueryRequest("tokenx", "clienttoken", s.auth.RequireClient, 401)
	s.assertQueryRequest("tokenx", "clienttoken", s.auth.RequireAdmin, 401)
	s.assertQueryRequest("tokenx", "clienttoken", s.auth.RequireElevatedClient, 401)

	// apptoken
	s.assertQueryRequest("token", "apptoken", s.auth.RequireApplicationToken, 200)
	s.assertQueryRequest("token", "apptoken", s.auth.RequireClient, 401)
	s.assertQueryRequest("token", "apptoken", s.auth.RequireAdmin, 401)
	s.assertQueryRequest("token", "apptoken", s.auth.RequireElevatedClient, 401)
	s.assertQueryRequest("token", "apptoken_admin", s.auth.RequireApplicationToken, 200)
	s.assertQueryRequest("token", "apptoken_admin", s.auth.RequireClient, 401)
	s.assertQueryRequest("token", "apptoken_admin", s.auth.RequireAdmin, 401)
	s.assertQueryRequest("token", "apptoken_admin", s.auth.RequireElevatedClient, 401)

	// clienttoken (non-admin, not elevated)
	s.assertQueryRequest("token", "clienttoken", s.auth.RequireApplicationToken, 401)
	s.assertQueryRequest("token", "clienttoken", s.auth.RequireClient, 200)
	s.assertQueryRequest("token", "clienttoken", s.auth.RequireAdmin, 403)
	s.assertQueryRequest("token", "clienttoken", s.auth.RequireElevatedClient, 403)

	// clienttoken_elevated (non-admin, elevated)
	s.assertQueryRequest("token", "clienttoken_elevated", s.auth.RequireApplicationToken, 401)
	s.assertQueryRequest("token", "clienttoken_elevated", s.auth.RequireClient, 200)
	s.assertQueryRequest("token", "clienttoken_elevated", s.auth.RequireAdmin, 403)
	s.assertQueryRequest("token", "clienttoken_elevated", s.auth.RequireElevatedClient, 200)

	// clienttoken_expired (non-admin, elevation expired)
	s.assertQueryRequest("token", "clienttoken_expired", s.auth.RequireApplicationToken, 401)
	s.assertQueryRequest("token", "clienttoken_expired", s.auth.RequireClient, 200)
	s.assertQueryRequest("token", "clienttoken_expired", s.auth.RequireAdmin, 403)
	s.assertQueryRequest("token", "clienttoken_expired", s.auth.RequireElevatedClient, 403)

	// clienttoken_admin (not elevated)
	s.assertQueryRequest("token", "clienttoken_admin", s.auth.RequireApplicationToken, 401)
	s.assertQueryRequest("token", "clienttoken_admin", s.auth.RequireClient, 200)
	s.assertQueryRequest("token", "clienttoken_admin", s.auth.RequireAdmin, 403)
	s.assertQueryRequest("token", "clienttoken_admin", s.auth.RequireElevatedClient, 403)

	// clienttoken_admin_elevated
	s.assertQueryRequest("token", "clienttoken_admin_elevated", s.auth.RequireApplicationToken, 401)
	s.assertQueryRequest("token", "clienttoken_admin_elevated", s.auth.RequireClient, 200)
	s.assertQueryRequest("token", "clienttoken_admin_elevated", s.auth.RequireAdmin, 200)
	s.assertQueryRequest("token", "clienttoken_admin_elevated", s.auth.RequireElevatedClient, 200)
}

func (s *AuthenticationSuite) assertQueryRequest(key, value string, f fMiddleware, code int) (ctx *gin.Context) {
	recorder := httptest.NewRecorder()
	ctx, _ = gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest("GET", fmt.Sprintf("/?%s=%s", key, value), nil)
	f(ctx)
	assert.Equal(s.T(), code, recorder.Code)
	return ctx
}

func (s *AuthenticationSuite) TestNothingProvided() {
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest("GET", "/", nil)
	s.auth.RequireApplicationToken(ctx)
	assert.Equal(s.T(), 401, recorder.Code)
}

func (s *AuthenticationSuite) TestOrphanedClientToken() {
	s.assertHeaderRequest("X-Gotify-Key", "clienttoken_orphan_elevated", s.auth.RequireAdmin, 403)
	s.assertHeaderRequest("X-Gotify-Key", "clienttoken_orphan_elevated", s.auth.OptionalAdmin, 403)
}

func (s *AuthenticationSuite) TestHeaderApiKeyToken() {
	// not existing token
	s.assertHeaderRequest("X-Gotify-Key", "ergerogerg", s.auth.RequireApplicationToken, 401)
	s.assertHeaderRequest("X-Gotify-Key", "ergerogerg", s.auth.RequireClient, 401)
	s.assertHeaderRequest("X-Gotify-Key", "ergerogerg", s.auth.RequireAdmin, 401)
	s.assertHeaderRequest("X-Gotify-Key", "ergerogerg", s.auth.RequireElevatedClient, 401)

	// not existing key
	s.assertHeaderRequest("X-Gotify-Keyx", "clienttoken", s.auth.RequireApplicationToken, 401)
	s.assertHeaderRequest("X-Gotify-Keyx", "clienttoken", s.auth.RequireClient, 401)
	s.assertHeaderRequest("X-Gotify-Keyx", "clienttoken", s.auth.RequireAdmin, 401)
	s.assertHeaderRequest("X-Gotify-Keyx", "clienttoken", s.auth.RequireElevatedClient, 401)

	// apptoken
	s.assertHeaderRequest("X-Gotify-Key", "apptoken", s.auth.RequireApplicationToken, 200)
	s.assertHeaderRequest("X-Gotify-Key", "apptoken", s.auth.RequireClient, 401)
	s.assertHeaderRequest("X-Gotify-Key", "apptoken", s.auth.RequireAdmin, 401)
	s.assertHeaderRequest("X-Gotify-Key", "apptoken", s.auth.RequireElevatedClient, 401)
	s.assertHeaderRequest("X-Gotify-Key", "apptoken_admin", s.auth.RequireApplicationToken, 200)
	s.assertHeaderRequest("X-Gotify-Key", "apptoken_admin", s.auth.RequireClient, 401)
	s.assertHeaderRequest("X-Gotify-Key", "apptoken_admin", s.auth.RequireAdmin, 401)
	s.assertHeaderRequest("X-Gotify-Key", "apptoken_admin", s.auth.RequireElevatedClient, 401)

	// clienttoken (non-admin, not elevated)
	s.assertHeaderRequest("X-Gotify-Key", "clienttoken", s.auth.RequireApplicationToken, 401)
	s.assertHeaderRequest("X-Gotify-Key", "clienttoken", s.auth.RequireClient, 200)
	s.assertHeaderRequest("X-Gotify-Key", "clienttoken", s.auth.RequireAdmin, 403)
	s.assertHeaderRequest("X-Gotify-Key", "clienttoken", s.auth.RequireElevatedClient, 403)

	// clienttoken_elevated (non-admin, elevated)
	s.assertHeaderRequest("X-Gotify-Key", "clienttoken_elevated", s.auth.RequireApplicationToken, 401)
	s.assertHeaderRequest("X-Gotify-Key", "clienttoken_elevated", s.auth.RequireClient, 200)
	s.assertHeaderRequest("X-Gotify-Key", "clienttoken_elevated", s.auth.RequireAdmin, 403)
	s.assertHeaderRequest("X-Gotify-Key", "clienttoken_elevated", s.auth.RequireElevatedClient, 200)

	// clienttoken_admin (not elevated)
	s.assertHeaderRequest("X-Gotify-Key", "clienttoken_admin", s.auth.RequireApplicationToken, 401)
	s.assertHeaderRequest("X-Gotify-Key", "clienttoken_admin", s.auth.RequireClient, 200)
	s.assertHeaderRequest("X-Gotify-Key", "clienttoken_admin", s.auth.RequireAdmin, 403)
	s.assertHeaderRequest("X-Gotify-Key", "clienttoken_admin", s.auth.RequireElevatedClient, 403)

	// clienttoken_admin_elevated
	s.assertHeaderRequest("X-Gotify-Key", "clienttoken_admin_elevated", s.auth.RequireApplicationToken, 401)
	s.assertHeaderRequest("X-Gotify-Key", "clienttoken_admin_elevated", s.auth.RequireClient, 200)
	s.assertHeaderRequest("X-Gotify-Key", "clienttoken_admin_elevated", s.auth.RequireAdmin, 200)
	s.assertHeaderRequest("X-Gotify-Key", "clienttoken_admin_elevated", s.auth.RequireElevatedClient, 200)
}

func (s *AuthenticationSuite) TestAuthorizationHeaderApiKeyToken() {
	// not existing token
	s.assertHeaderRequest("Authorization", "Bearer ergerogerg", s.auth.RequireApplicationToken, 401)
	s.assertHeaderRequest("Authorization", "Bearer ergerogerg", s.auth.RequireClient, 401)
	s.assertHeaderRequest("Authorization", "Bearer ergerogerg", s.auth.RequireAdmin, 401)
	s.assertHeaderRequest("Authorization", "Bearer ergerogerg", s.auth.RequireElevatedClient, 401)

	// no authentication schema
	s.assertHeaderRequest("Authorization", "ergerogerg", s.auth.RequireApplicationToken, 401)
	s.assertHeaderRequest("Authorization", "ergerogerg", s.auth.RequireClient, 401)
	s.assertHeaderRequest("Authorization", "ergerogerg", s.auth.RequireAdmin, 401)
	s.assertHeaderRequest("Authorization", "ergerogerg", s.auth.RequireElevatedClient, 401)

	// wrong authentication schema
	s.assertHeaderRequest("Authorization", "ApiKeyx clienttoken", s.auth.RequireApplicationToken, 401)
	s.assertHeaderRequest("Authorization", "ApiKeyx clienttoken", s.auth.RequireClient, 401)
	s.assertHeaderRequest("Authorization", "ApiKeyx clienttoken", s.auth.RequireAdmin, 401)
	s.assertHeaderRequest("Authorization", "ApiKeyx clienttoken", s.auth.RequireElevatedClient, 401)

	// Authorization Bearer apptoken
	s.assertHeaderRequest("Authorization", "Bearer apptoken", s.auth.RequireApplicationToken, 200)
	s.assertHeaderRequest("Authorization", "Bearer apptoken", s.auth.RequireClient, 401)
	s.assertHeaderRequest("Authorization", "Bearer apptoken", s.auth.RequireAdmin, 401)
	s.assertHeaderRequest("Authorization", "Bearer apptoken", s.auth.RequireElevatedClient, 401)
	s.assertHeaderRequest("Authorization", "Bearer apptoken_admin", s.auth.RequireApplicationToken, 200)
	s.assertHeaderRequest("Authorization", "Bearer apptoken_admin", s.auth.RequireClient, 401)
	s.assertHeaderRequest("Authorization", "Bearer apptoken_admin", s.auth.RequireAdmin, 401)
	s.assertHeaderRequest("Authorization", "Bearer apptoken_admin", s.auth.RequireElevatedClient, 401)

	// Authorization Bearer clienttoken (non-admin, not elevated)
	s.assertHeaderRequest("Authorization", "Bearer clienttoken", s.auth.RequireApplicationToken, 401)
	s.assertHeaderRequest("Authorization", "Bearer clienttoken", s.auth.RequireClient, 200)
	s.assertHeaderRequest("Authorization", "Bearer clienttoken", s.auth.RequireAdmin, 403)
	s.assertHeaderRequest("Authorization", "Bearer clienttoken", s.auth.RequireElevatedClient, 403)

	// Authorization Bearer clienttoken_elevated (non-admin, elevated)
	s.assertHeaderRequest("Authorization", "Bearer clienttoken_elevated", s.auth.RequireApplicationToken, 401)
	s.assertHeaderRequest("Authorization", "Bearer clienttoken_elevated", s.auth.RequireClient, 200)
	s.assertHeaderRequest("Authorization", "Bearer clienttoken_elevated", s.auth.RequireAdmin, 403)
	s.assertHeaderRequest("Authorization", "Bearer clienttoken_elevated", s.auth.RequireElevatedClient, 200)

	// Authorization bearer clienttoken_admin (not elevated)
	s.assertHeaderRequest("Authorization", "bearer clienttoken_admin", s.auth.RequireApplicationToken, 401)
	s.assertHeaderRequest("Authorization", "bearer clienttoken_admin", s.auth.RequireClient, 200)
	s.assertHeaderRequest("Authorization", "bearer clienttoken_admin", s.auth.RequireAdmin, 403)
	s.assertHeaderRequest("Authorization", "bearer clienttoken_admin", s.auth.RequireElevatedClient, 403)

	// Authorization Bearer clienttoken_admin_elevated
	s.assertHeaderRequest("Authorization", "Bearer clienttoken_admin_elevated", s.auth.RequireApplicationToken, 401)
	s.assertHeaderRequest("Authorization", "Bearer clienttoken_admin_elevated", s.auth.RequireClient, 200)
	s.assertHeaderRequest("Authorization", "Bearer clienttoken_admin_elevated", s.auth.RequireAdmin, 200)
	s.assertHeaderRequest("Authorization", "Bearer clienttoken_admin_elevated", s.auth.RequireElevatedClient, 200)
}

func (s *AuthenticationSuite) TestBasicAuth() {
	s.assertHeaderRequest("Authorization", "Basic ergerogerg", s.auth.RequireApplicationToken, 401)
	s.assertHeaderRequest("Authorization", "Basic ergerogerg", s.auth.RequireClient, 401)
	s.assertHeaderRequest("Authorization", "Basic ergerogerg", s.auth.RequireAdmin, 401)
	s.assertHeaderRequest("Authorization", "Basic ergerogerg", s.auth.RequireElevatedClient, 401)

	// user existing:pw
	s.assertHeaderRequest("Authorization", "Basic ZXhpc3Rpbmc6cHc=", s.auth.RequireApplicationToken, 403)
	s.assertHeaderRequest("Authorization", "Basic ZXhpc3Rpbmc6cHc=", s.auth.RequireClient, 200)
	s.assertHeaderRequest("Authorization", "Basic ZXhpc3Rpbmc6cHc=", s.auth.RequireAdmin, 403)
	s.assertHeaderRequest("Authorization", "Basic ZXhpc3Rpbmc6cHc=", s.auth.RequireElevatedClient, 200)

	// user admin:pw
	s.assertHeaderRequest("Authorization", "Basic YWRtaW46cHc=", s.auth.RequireApplicationToken, 403)
	s.assertHeaderRequest("Authorization", "Basic YWRtaW46cHc=", s.auth.RequireClient, 200)
	s.assertHeaderRequest("Authorization", "Basic YWRtaW46cHc=", s.auth.RequireAdmin, 200)
	s.assertHeaderRequest("Authorization", "Basic YWRtaW46cHc=", s.auth.RequireElevatedClient, 200)

	// user admin:pwx
	s.assertHeaderRequest("Authorization", "Basic YWRtaW46cHd4", s.auth.RequireApplicationToken, 401)
	s.assertHeaderRequest("Authorization", "Basic YWRtaW46cHd4", s.auth.RequireClient, 401)
	s.assertHeaderRequest("Authorization", "Basic YWRtaW46cHd4", s.auth.RequireAdmin, 401)
	s.assertHeaderRequest("Authorization", "Basic YWRtaW46cHd4", s.auth.RequireElevatedClient, 401)

	// user notexisting:pw
	s.assertHeaderRequest("Authorization", "Basic bm90ZXhpc3Rpbmc6cHc=", s.auth.RequireApplicationToken, 401)
	s.assertHeaderRequest("Authorization", "Basic bm90ZXhpc3Rpbmc6cHc=", s.auth.RequireClient, 401)
	s.assertHeaderRequest("Authorization", "Basic bm90ZXhpc3Rpbmc6cHc=", s.auth.RequireAdmin, 401)
	s.assertHeaderRequest("Authorization", "Basic bm90ZXhpc3Rpbmc6cHc=", s.auth.RequireElevatedClient, 401)
}

func (s *AuthenticationSuite) TestBasicAuthDisabled() {
	s.auth.LocalAuthEnabled = false
	defer func() { s.auth.LocalAuthEnabled = true }()

	s.assertHeaderRequest("Authorization", "Basic YWRtaW46cHc=", s.auth.RequireApplicationToken, 403)
	s.assertHeaderRequest("Authorization", "Basic YWRtaW46cHc=", s.auth.RequireClient, 403)
	s.assertHeaderRequest("Authorization", "Basic YWRtaW46cHc=", s.auth.RequireAdmin, 403)
	s.assertHeaderRequest("Authorization", "Basic YWRtaW46cHc=", s.auth.RequireElevatedClient, 403)
	s.assertHeaderRequest("Authorization", "Basic YWRtaW46cHc=", s.auth.OptionalAdmin, 403)
}

func (s *AuthenticationSuite) TestOptionalAdminAuth() {
	ctx := s.assertQueryRequest("token", "ergerogerg", s.auth.OptionalAdmin, 200)
	assert.Nil(s.T(), TryGetUserID(ctx))
	ctx = s.assertQueryRequest("token", "apptoken_admin", s.auth.OptionalAdmin, 200)
	assert.Nil(s.T(), TryGetUserID(ctx))

	// nothing provided
	ctx = s.assertRequest(s.auth.OptionalAdmin, 200)
	assert.Nil(s.T(), TryGetUserID(ctx))

	// user existing:pw (non-admin)
	s.assertHeaderRequest("Authorization", "Basic ZXhpc3Rpbmc6cHc=", s.auth.OptionalAdmin, 403)

	// clienttoken (non-admin, not elevated)
	s.assertQueryRequest("token", "clienttoken", s.auth.OptionalAdmin, 403)
	s.assertHeaderRequest("X-Gotify-Key", "clienttoken", s.auth.OptionalAdmin, 403)
	s.assertHeaderRequest("Authorization", "Bearer clienttoken", s.auth.OptionalAdmin, 403)

	// clienttoken_elevated (non-admin, elevated)
	s.assertQueryRequest("token", "clienttoken_elevated", s.auth.OptionalAdmin, 403)
	s.assertHeaderRequest("X-Gotify-Key", "clienttoken_elevated", s.auth.OptionalAdmin, 403)
	s.assertHeaderRequest("Authorization", "Bearer clienttoken_elevated", s.auth.OptionalAdmin, 403)

	// user admin:pw (basic auth counts as elevated)
	ctx = s.assertHeaderRequest("Authorization", "Basic YWRtaW46cHc=", s.auth.OptionalAdmin, 200)
	assert.Equal(s.T(), uint(2), *TryGetUserID(ctx))

	// clienttoken_admin (not elevated)
	s.assertQueryRequest("token", "clienttoken_admin", s.auth.OptionalAdmin, 403)
	s.assertHeaderRequest("X-Gotify-Key", "clienttoken_admin", s.auth.OptionalAdmin, 403)
	s.assertHeaderRequest("Authorization", "Bearer clienttoken_admin", s.auth.OptionalAdmin, 403)

	// clienttoken_admin_elevated
	ctx = s.assertQueryRequest("token", "clienttoken_admin_elevated", s.auth.OptionalAdmin, 200)
	assert.Equal(s.T(), uint(2), *TryGetUserID(ctx))
	ctx = s.assertHeaderRequest("X-Gotify-Key", "clienttoken_admin_elevated", s.auth.OptionalAdmin, 200)
	assert.Equal(s.T(), uint(2), *TryGetUserID(ctx))
	ctx = s.assertHeaderRequest("Authorization", "Bearer clienttoken_admin_elevated", s.auth.OptionalAdmin, 200)
	assert.Equal(s.T(), uint(2), *TryGetUserID(ctx))
}

func (s *AuthenticationSuite) TestCookieToken() {
	// not existing token
	s.assertCookieRequest("ergerogerg", s.auth.RequireApplicationToken, 401)
	s.assertCookieRequest("ergerogerg", s.auth.RequireClient, 401)
	s.assertCookieRequest("ergerogerg", s.auth.RequireAdmin, 401)
	s.assertCookieRequest("ergerogerg", s.auth.RequireElevatedClient, 401)

	// apptoken
	s.assertCookieRequest("apptoken", s.auth.RequireApplicationToken, 200)
	s.assertCookieRequest("apptoken", s.auth.RequireClient, 401)
	s.assertCookieRequest("apptoken", s.auth.RequireAdmin, 401)
	s.assertCookieRequest("apptoken", s.auth.RequireElevatedClient, 401)

	// clienttoken (non-admin, not elevated)
	s.assertCookieRequest("clienttoken", s.auth.RequireApplicationToken, 401)
	s.assertCookieRequest("clienttoken", s.auth.RequireClient, 200)
	s.assertCookieRequest("clienttoken", s.auth.RequireAdmin, 403)
	s.assertCookieRequest("clienttoken", s.auth.RequireElevatedClient, 403)

	// clienttoken_elevated (non-admin, elevated)
	s.assertCookieRequest("clienttoken_elevated", s.auth.RequireApplicationToken, 401)
	s.assertCookieRequest("clienttoken_elevated", s.auth.RequireClient, 200)
	s.assertCookieRequest("clienttoken_elevated", s.auth.RequireAdmin, 403)
	s.assertCookieRequest("clienttoken_elevated", s.auth.RequireElevatedClient, 200)

	// clienttoken_admin (not elevated)
	s.assertCookieRequest("clienttoken_admin", s.auth.RequireClient, 200)
	s.assertCookieRequest("clienttoken_admin", s.auth.RequireAdmin, 403)
	s.assertCookieRequest("clienttoken_admin", s.auth.RequireElevatedClient, 403)

	// clienttoken_admin_elevated
	s.assertCookieRequest("clienttoken_admin_elevated", s.auth.RequireClient, 200)
	s.assertCookieRequest("clienttoken_admin_elevated", s.auth.RequireAdmin, 200)
	s.assertCookieRequest("clienttoken_admin_elevated", s.auth.RequireElevatedClient, 200)
}

func (s *AuthenticationSuite) assertCookieRequest(token string, f fMiddleware, code int) (ctx *gin.Context) {
	recorder := httptest.NewRecorder()
	ctx, _ = gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest("GET", "/", nil)
	ctx.Request.AddCookie(&http.Cookie{Name: cookieName, Value: token})
	f(ctx)
	assert.Equal(s.T(), code, recorder.Code)
	return ctx
}

func (s *AuthenticationSuite) assertHeaderRequest(key, value string, f fMiddleware, code int) (ctx *gin.Context) {
	recorder := httptest.NewRecorder()
	ctx, _ = gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest("GET", "/", nil)
	ctx.Request.Header.Set(key, value)
	f(ctx)
	assert.Equal(s.T(), code, recorder.Code)
	return ctx
}

func (s *AuthenticationSuite) assertRequest(f fMiddleware, code int) (ctx *gin.Context) {
	recorder := httptest.NewRecorder()
	ctx, _ = gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest("GET", "/", nil)
	f(ctx)
	assert.Equal(s.T(), code, recorder.Code)
	return ctx
}

func (s *AuthenticationSuite) TestCookieCrossOriginProtection() {
	// httptest sets the request host to example.com.
	s.assertCsrfRequest(map[string]string{"Origin": "http://example.com"}, "clienttoken", s.auth.RequireClient, 200)
	s.assertCsrfRequest(map[string]string{"Origin": "https://example.com"}, "clienttoken", s.auth.RequireClient, 200)

	s.assertCsrfRequest(map[string]string{"Origin": "http://evil.com"}, "clienttoken", s.auth.RequireClient, 403)
	s.assertCsrfRequest(map[string]string{"Origin": "https://example.com.evil.com"}, "clienttoken", s.auth.RequireClient, 403)
	s.assertCsrfRequest(map[string]string{"Origin": "null"}, "clienttoken", s.auth.RequireClient, 403)

	s.assertCsrfRequest(nil, "clienttoken", s.auth.RequireClient, 200)

	s.assertCsrfRequest(map[string]string{"Sec-Fetch-Site": "same-origin"}, "clienttoken", s.auth.RequireClient, 200)
	s.assertCsrfRequest(map[string]string{"Sec-Fetch-Site": "none"}, "clienttoken", s.auth.RequireClient, 200)
	s.assertCsrfRequest(map[string]string{"Sec-Fetch-Site": "cross-site"}, "clienttoken", s.auth.RequireClient, 403)
	s.assertCsrfRequest(map[string]string{"Sec-Fetch-Site": "same-site"}, "clienttoken", s.auth.RequireClient, 403)

	s.assertCsrfRequest(map[string]string{"Sec-Fetch-Site": "cross-site"}, "clienttoken_admin_elevated", s.auth.RequireElevatedClient, 403)
	s.assertCsrfRequest(map[string]string{"Sec-Fetch-Site": "same-origin"}, "clienttoken_admin_elevated", s.auth.RequireElevatedClient, 200)
}

func (s *AuthenticationSuite) TestCrossOriginProtectionIgnoredForTokenAuth() {
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest("POST", "/", nil)
	ctx.Request.Header.Set("X-Gotify-Key", "clienttoken")
	ctx.Request.Header.Set("Sec-Fetch-Site", "cross-site")
	s.auth.RequireClient(ctx)
	assert.Equal(s.T(), 200, recorder.Code)

	recorder = httptest.NewRecorder()
	ctx, _ = gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest("POST", "/?token=clienttoken", nil)
	ctx.Request.Header.Set("Sec-Fetch-Site", "cross-site")
	s.auth.RequireClient(ctx)
	assert.Equal(s.T(), 200, recorder.Code)
}

func (s *AuthenticationSuite) TestCrossOriginProtectionAllowsSafeMethods() {
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest("GET", "/", nil)
	ctx.Request.AddCookie(&http.Cookie{Name: cookieName, Value: "clienttoken"})
	ctx.Request.Header.Set("Sec-Fetch-Site", "cross-site")
	s.auth.RequireClient(ctx)
	assert.Equal(s.T(), 200, recorder.Code)
}

func (s *AuthenticationSuite) assertCsrfRequest(headers map[string]string, cookie string, f fMiddleware, code int) {
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest("POST", "/", nil)
	if cookie != "" {
		ctx.Request.AddCookie(&http.Cookie{Name: cookieName, Value: cookie})
	}
	for k, v := range headers {
		ctx.Request.Header.Set(k, v)
	}
	f(ctx)
	assert.Equal(s.T(), code, recorder.Code)
}

type fMiddleware gin.HandlerFunc

func (s *AuthenticationSuite) TestOptionalClientCookie() {
	ctx := s.assertRequest(s.auth.OptionalClientCookie, 200)
	assert.Nil(s.T(), GetClient(ctx))

	ctx = s.assertCookieRequest("clienttoken", s.auth.OptionalClientCookie, 200)
	assert.NotNil(s.T(), GetClient(ctx))

	ctx = s.assertCookieRequest(enhancedTokenPrefix+"garbage", s.auth.OptionalClientCookie, 200)
	assert.Nil(s.T(), GetClient(ctx))

	// only the cookie counts
	ctx = s.assertQueryRequest("token", "clienttoken", s.auth.OptionalClientCookie, 200)
	assert.Nil(s.T(), GetClient(ctx))

	// cross-origin is rejected even without a cookie
	s.assertCsrfRequest(map[string]string{"Sec-Fetch-Site": "cross-site"}, "", s.auth.OptionalClientCookie, 403)
}

type failingUserDB struct {
	Database
	err error
}

func (db *failingUserDB) GetUserByName(name string) (*model.User, error) {
	return nil, db.err
}

func (s *AuthenticationSuite) TestRequireApplicationTokenDBError() {
	a := &Auth{
		DB:               &failingUserDB{Database: s.DB, err: errors.New("db failure")},
		LocalAuthEnabled: true,
		CrossOrigin:      http.NewCrossOriginProtection(),
	}

	r := gin.New()
	r.Use(gerror.Handler())
	r.GET("/test", a.RequireApplicationToken, func(ctx *gin.Context) {
		ctx.Status(200)
	})

	recorder := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/test", nil)
	req.Header.Set("Authorization", "Basic YWRtaW46cHc=")
	r.ServeHTTP(recorder, req)

	assert.Equal(s.T(), 500, recorder.Code)
	var errResp model.Error
	err := json.Unmarshal(recorder.Body.Bytes(), &errResp)
	require.NoError(s.T(), err, "response body should be a single valid JSON object: %s", recorder.Body.String())
	assert.Equal(s.T(), 500, errResp.ErrorCode)
}

func (s *AuthenticationSuite) TestEnhancedTokenInvalidSignatureReturns401() {
	tok := NewEnhancedToken("c")
	signed, err := tok.Sign(timeNow().Unix())
	require.NoError(s.T(), err)
	signedStr := signed.String()

	lastDot := strings.LastIndex(signedStr, ".")
	var mutated string
	if signedStr[lastDot+1] != 'A' {
		mutated = signedStr[:lastDot+1] + "A" + signedStr[lastDot+2:]
	} else {
		mutated = signedStr[:lastDot+1] + "B" + signedStr[lastDot+2:]
	}

	_, parseErr := ParseEnhancedToken(mutated)
	assert.ErrorIs(s.T(), parseErr, errInvalidToken)
	assert.NotErrorIs(s.T(), parseErr, errCannotParseToken)

	_, malformedErr := ParseEnhancedToken(enhancedTokenPrefix + "garbage")
	assert.ErrorIs(s.T(), malformedErr, errCannotParseToken)
	assert.NotErrorIs(s.T(), malformedErr, errInvalidToken)

	s.assertHeaderRequest("X-Gotify-Key", mutated, s.auth.RequireClient, 401)
	s.assertHeaderRequest("X-Gotify-Key", mutated, s.auth.RequireApplicationToken, 401)

	// The application-token path must reject a bad signature as well, so
	// repeat the check with an application-prefixed token.
	appSigned, err := NewEnhancedToken("a").Sign(timeNow().Unix())
	require.NoError(s.T(), err)
	appSignedStr := appSigned.String()
	appLastDot := strings.LastIndex(appSignedStr, ".")
	var appMutated string
	if appSignedStr[appLastDot+1] != 'A' {
		appMutated = appSignedStr[:appLastDot+1] + "A" + appSignedStr[appLastDot+2:]
	} else {
		appMutated = appSignedStr[:appLastDot+1] + "B" + appSignedStr[appLastDot+2:]
	}
	_, appParseErr := ParseEnhancedToken(appMutated)
	assert.ErrorIs(s.T(), appParseErr, errInvalidToken)
	s.assertHeaderRequest("X-Gotify-Key", appMutated, s.auth.RequireApplicationToken, 401)
	ctx := s.assertCookieRequest(mutated, s.auth.OptionalClientCookie, 200)
	assert.Nil(s.T(), GetClient(ctx))
}
