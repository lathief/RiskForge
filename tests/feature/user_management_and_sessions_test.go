package feature

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/goravel/framework/contracts/http"
	contractstesting "github.com/goravel/framework/contracts/testing/http"
	"github.com/stretchr/testify/suite"

	"github.com/lathief/RiskForge/app/facades"
	auditapp "github.com/lathief/RiskForge/app/modules/audit/application"
	auditinfra "github.com/lathief/RiskForge/app/modules/audit/infrastructure"
	identityapp "github.com/lathief/RiskForge/app/modules/identity/application"
	identityinfra "github.com/lathief/RiskForge/app/modules/identity/infrastructure"
	"github.com/lathief/RiskForge/app/platform/database"
	"github.com/lathief/RiskForge/database/seeders"
	"github.com/lathief/RiskForge/tests"
)

type UserManagementTestSuite struct {
	suite.Suite
	tests.TestCase

	adminToken   string
	auditorToken string
	analystToken string
}

func TestUserManagementTestSuite(t *testing.T) {
	if os.Getenv("DB_HOST") == "" {
		t.Skip("DB_HOST not set; run inside the Compose test project")
	}
	suite.Run(t, new(UserManagementTestSuite))
}

func (s *UserManagementTestSuite) SetupSuite() {
	s.Require().NoError(facades.Artisan().Call("migrate"))
	s.Require().NoError(seeders.SeedDemoUsers(demoPassword))
	s.adminToken = s.loginToken("demo_admin", demoPassword)
	s.auditorToken = s.loginToken("demo_auditor", demoPassword)
	s.analystToken = s.loginToken("demo_analyst", demoPassword)
}

func (s *UserManagementTestSuite) SetupTest() {
	db := facades.DB()
	s.Require().NoError(db.Statement(`TRUNCATE TABLE audit.events`))
	s.Require().NoError(db.Statement(`DELETE FROM identity.users WHERE username LIKE 'phase3_%'`))
	s.Require().NoError(db.Statement(`UPDATE identity.users SET failed_login_attempts = 0, locked_until = NULL WHERE username LIKE 'demo_%'`))
}

func (s *UserManagementTestSuite) TearDownSuite() {
	db := facades.DB()
	_ = db.Statement(`TRUNCATE TABLE audit.events`)
	_ = db.Statement(`DELETE FROM identity.users WHERE username LIKE 'phase3_%'`)
}

func (s *UserManagementTestSuite) req(token string) contractstesting.Request {
	r := s.Http(s.T()).WithHeader("Content-Type", "application/json")
	if token != "" {
		r = r.WithToken(token)
	}
	return r
}

func (s *UserManagementTestSuite) loginRaw(username, password string) contractstesting.Response {
	resp, err := s.req("").Post("/api/v1/auth/login", strings.NewReader(`{"username":"`+username+`","password":"`+password+`"}`))
	s.Require().NoError(err)
	return resp
}

func (s *UserManagementTestSuite) loginToken(username, password string) string {
	resp := s.loginRaw(username, password)
	resp.AssertOk()
	body, err := resp.Json()
	s.Require().NoError(err)
	tok, _ := body["access_token"].(string)
	s.Require().NotEmpty(tok)
	return tok
}

func (s *UserManagementTestSuite) TestOnlyAdminCanManageUsersAnd403IsAudited() {
	resp, err := s.req(s.analystToken).Get("/api/v1/users")
	s.Require().NoError(err)
	resp.AssertForbidden()

	resp, err = s.req(s.auditorToken).Get("/api/v1/users")
	s.Require().NoError(err)
	resp.AssertForbidden()

	var count []int
	s.Require().NoError(facades.DB().Select(&count, `SELECT COUNT(*) FROM audit.events WHERE action = 'ACCESS_DENIED'`))
	s.GreaterOrEqual(count[0], 2, "403 authorization denials must be recorded in audit.events")

	resp, err = s.req(s.adminToken).Get("/api/v1/users?role=RISK_APPROVER")
	s.Require().NoError(err)
	resp.AssertOk()
}

func (s *UserManagementTestSuite) TestUserLifecycleSoDAndApprovalScopes() {
	// Create an approver with RISK_LEAD scope.
	resp, err := s.req(s.adminToken).Post("/api/v1/users", strings.NewReader(
		`{"username":"phase3_approver","password":"strong-password-123","roles":["RISK_APPROVER"],"approval_scopes":["RISK_LEAD"]}`))
	s.Require().NoError(err)
	resp.AssertCreated()
	created, err := resp.Json()
	s.Require().NoError(err)
	userID := created["id"].(string)
	s.Equal("phase3_approver", created["username"])
	s.Equal([]any{"RISK_APPROVER"}, created["roles"])
	s.Equal([]any{"RISK_LEAD"}, created["approval_scopes"])

	// Duplicate username -> 409 USERNAME_TAKEN.
	dup, err := s.req(s.adminToken).Post("/api/v1/users", strings.NewReader(
		`{"username":"PHASE3_APPROVER","password":"strong-password-123","roles":["RISK_ANALYST"]}`))
	s.Require().NoError(err)
	dup.AssertStatus(http.StatusConflict)

	// Maker-checker SoD violation -> 409 ROLE_SOD_CONFLICT.
	sod, err := s.req(s.adminToken).Put("/api/v1/users/"+userID+"/roles", strings.NewReader(
		`{"roles":["RISK_ANALYST","RISK_APPROVER"]}`))
	s.Require().NoError(err)
	sod.AssertStatus(http.StatusConflict)
	sodBody, err := sod.Json()
	s.Require().NoError(err)
	s.Equal("ROLE_SOD_CONFLICT", sodBody["error"].(map[string]any)["code"])

	// Update approval scopes on RISK_APPROVER succeeds.
	scResp, err := s.req(s.adminToken).Put("/api/v1/users/"+userID+"/approval-scopes", strings.NewReader(
		`{"approval_scopes":["HEAD_OF_RISK","RISK_LEAD"]}`))
	s.Require().NoError(err)
	scResp.AssertOk()
	scBody, err := scResp.Json()
	s.Require().NoError(err)
	s.Equal([]any{"HEAD_OF_RISK", "RISK_LEAD"}, scBody["approval_scopes"])

	// Switching role to RISK_ANALYST clears approval scopes.
	roleResp, err := s.req(s.adminToken).Put("/api/v1/users/"+userID+"/roles", strings.NewReader(`{"roles":["RISK_ANALYST"]}`))
	s.Require().NoError(err)
	roleResp.AssertOk()
	roleBody, err := roleResp.Json()
	s.Require().NoError(err)
	s.Empty(roleBody["approval_scopes"])

	// Assigning approval scope to RISK_ANALYST fails with 409 ROLE_SOD_CONFLICT.
	badScope, err := s.req(s.adminToken).Put("/api/v1/users/"+userID+"/approval-scopes", strings.NewReader(`{"approval_scopes":["RISK_LEAD"]}`))
	s.Require().NoError(err)
	badScope.AssertStatus(http.StatusConflict)

	// Admin cannot deactivate or demote themselves -> 409 USER_SELF_MODIFICATION.
	var adminIDs []string
	s.Require().NoError(facades.DB().Select(&adminIDs, `SELECT id::text FROM identity.users WHERE username = 'demo_admin'`))
	selfDeact, err := s.req(s.adminToken).Patch("/api/v1/users/"+adminIDs[0], strings.NewReader(`{"active":false}`))
	s.Require().NoError(err)
	selfDeact.AssertStatus(http.StatusConflict)

	// Verify user management audit trail exists.
	var actions []string
	s.Require().NoError(facades.DB().Select(&actions,
		`SELECT action FROM audit.events WHERE aggregate_type = 'USER' AND aggregate_id = $1 ORDER BY seq ASC`, userID))
	s.Equal([]string{"USER_CREATED", "USER_APPROVAL_SCOPES_UPDATED", "USER_ROLES_UPDATED"}, actions)
}

func (s *UserManagementTestSuite) TestLogoutRefreshRotationAndReuseDetection() {
	resp, err := s.req(s.adminToken).Post("/api/v1/users", strings.NewReader(
		`{"username":"phase3_session","password":"strong-password-123","roles":["RISK_ANALYST"]}`))
	s.Require().NoError(err)
	resp.AssertCreated()

	// Login issues access_token and refresh_token.
	loginResp := s.loginRaw("phase3_session", "strong-password-123")
	loginResp.AssertOk().AssertHeader("Cache-Control", "no-store")
	l1, err := loginResp.Json()
	s.Require().NoError(err)
	access1 := l1["access_token"].(string)
	refresh1 := l1["refresh_token"].(string)
	s.NotEmpty(access1)
	s.NotEmpty(refresh1)

	// Second login creates a second concurrent session.
	l2, err := s.loginRaw("phase3_session", "strong-password-123").AssertOk().Json()
	s.Require().NoError(err)
	access2 := l2["access_token"].(string)

	// Single-session logout revokes access1 immediately while access2 stays active.
	lo1, err := s.req(access1).Post("/api/v1/auth/logout", strings.NewReader(`{}`))
	s.Require().NoError(err)
	lo1.AssertNoContent()

	me1, err := s.req(access1).Get("/api/v1/auth/me")
	s.Require().NoError(err)
	me1.AssertUnauthorized()
	me2, err := s.req(access2).Get("/api/v1/auth/me")
	s.Require().NoError(err)
	me2.AssertOk()

	// Refresh rotates refresh1 -> refresh2 + fresh access token.
	refResp, err := s.req("").Post("/api/v1/auth/refresh", strings.NewReader(`{"refresh_token":"`+refresh1+`"}`))
	s.Require().NoError(err)
	refResp.AssertOk().AssertHeader("Cache-Control", "no-store")
	r2, err := refResp.Json()
	s.Require().NoError(err)
	access3 := r2["access_token"].(string)
	refresh2 := r2["refresh_token"].(string)
	s.NotEqual(refresh1, refresh2)

	me3, err := s.req(access3).Get("/api/v1/auth/me")
	s.Require().NoError(err)
	me3.AssertOk()

	// Reusing the already-rotated refresh1 triggers reuse detection and revokes all sessions.
	reuseResp, err := s.req("").Post("/api/v1/auth/refresh", strings.NewReader(`{"refresh_token":"`+refresh1+`"}`))
	s.Require().NoError(err)
	reuseResp.AssertUnauthorized()

	meAfterReuse, err := s.req(access3).Get("/api/v1/auth/me")
	s.Require().NoError(err)
	meAfterReuse.AssertUnauthorized()
	refAfterReuse, err := s.req("").Post("/api/v1/auth/refresh", strings.NewReader(`{"refresh_token":"`+refresh2+`"}`))
	s.Require().NoError(err)
	refAfterReuse.AssertUnauthorized()
}

func (s *UserManagementTestSuite) TestPerAccountLockoutAndAdminUnlock() {
	resp, err := s.req(s.adminToken).Post("/api/v1/users", strings.NewReader(
		`{"username":"phase3_lockout","password":"strong-password-123","roles":["RISK_ANALYST"]}`))
	s.Require().NoError(err)
	resp.AssertCreated()
	created, err := resp.Json()
	s.Require().NoError(err)
	userID := created["id"].(string)

	// 5 failed attempts trigger per-account lockout.
	for range 5 {
		s.loginRaw("phase3_lockout", "wrong-password-123").AssertUnauthorized()
	}

	// Correct password is rejected while locked (still indistinguishable 401 INVALID_CREDENTIALS).
	lockedResp := s.loginRaw("phase3_lockout", "strong-password-123")
	lockedResp.AssertUnauthorized()
	lockedBody, err := lockedResp.Json()
	s.Require().NoError(err)
	s.Equal("INVALID_CREDENTIALS", lockedBody["error"].(map[string]any)["code"])

	// Admin sees failed_login_attempts & locked_until, then unlocks the account.
	showResp, err := s.req(s.adminToken).Get("/api/v1/users/" + userID)
	s.Require().NoError(err)
	showResp.AssertOk()
	showBody, err := showResp.Json()
	s.Require().NoError(err)
	s.Equal(float64(5), showBody["failed_login_attempts"])
	s.NotNil(showBody["locked_until"])

	unlockResp, err := s.req(s.adminToken).Patch("/api/v1/users/"+userID, strings.NewReader(`{"unlock":true}`))
	s.Require().NoError(err)
	unlockResp.AssertOk()

	// Login succeeds again after unlock.
	s.loginRaw("phase3_lockout", "strong-password-123").AssertOk()

	var lockedEvents []int
	s.Require().NoError(facades.DB().Select(&lockedEvents, `SELECT COUNT(*) FROM audit.events WHERE action = 'AUTH_ACCOUNT_LOCKED' AND aggregate_id = $1`, userID))
	s.GreaterOrEqual(lockedEvents[0], 1)
}

func (s *UserManagementTestSuite) TestConcurrentFailedLoginsEnforceAtomicLockoutThreshold() {
	resp, err := s.req(s.adminToken).Post("/api/v1/users", strings.NewReader(
		`{"username":"phase3_lockout_race","password":"strong-password-123","roles":["RISK_ANALYST"]}`))
	s.Require().NoError(err)
	resp.AssertCreated()
	created, err := resp.Json()
	s.Require().NoError(err)
	userID := created["id"].(string)

	dbMgr := database.NewManager(facades.DB()).WithModule("identity")
	userRepo := identityinfra.NewUserRepository(dbMgr)
	hasher := identityinfra.NewPasswordHasher(facades.Hash(), 32, 2*time.Second)
	authSvc := identityapp.NewAuthService(userRepo, hasher).
		WithSessions(userRepo, dbMgr).
		WithLockout(identityapp.DefaultLockoutConfig())

	const workers = 20
	var wg sync.WaitGroup
	errs := make([]error, workers)
	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, errs[idx] = authSvc.Authenticate(context.Background(), "phase3_lockout_race", "wrong-password-123")
		}(i)
	}
	wg.Wait()
	for _, authErr := range errs {
		s.ErrorIs(authErr, identityapp.ErrInvalidCredentials)
	}

	showResp, err := s.req(s.adminToken).Get("/api/v1/users/" + userID)
	s.Require().NoError(err)
	showResp.AssertOk()
	showBody, err := showResp.Json()
	s.Require().NoError(err)
	s.Equal(float64(5), showBody["failed_login_attempts"], "concurrent burst must not lose updates or exceed lockout threshold")
	s.NotNil(showBody["locked_until"])

	// Even with the right password, the account is locked immediately after the burst.
	s.loginRaw("phase3_lockout_race", "strong-password-123").AssertUnauthorized()
}

func (s *UserManagementTestSuite) TestConcurrentAdminDeactivationPreservesAtLeastOneAdmin() {
	respA, err := s.req(s.adminToken).Post("/api/v1/users", strings.NewReader(
		`{"username":"phase3_admin_a","password":"strong-password-123","roles":["ADMIN"]}`))
	s.Require().NoError(err)
	respA.AssertCreated()
	bodyA, _ := respA.Json()
	idA := bodyA["id"].(string)

	respB, err := s.req(s.adminToken).Post("/api/v1/users", strings.NewReader(
		`{"username":"phase3_admin_b","password":"strong-password-123","roles":["ADMIN"]}`))
	s.Require().NoError(err)
	respB.AssertCreated()
	bodyB, _ := respB.Json()
	idB := bodyB["id"].(string)

	tokA := s.loginToken("phase3_admin_a", "strong-password-123")

	// Deactivate demo_admin so exactly 2 active admins remain (admin_a and admin_b).
	// Deactivating bumps demo_admin's token_version and tokens_valid_after, so restore the
	// account and refresh s.adminToken in Cleanup for subsequent tests in this suite.
	var demoAdminIDs []string
	s.Require().NoError(facades.DB().Select(&demoAdminIDs, `SELECT id::text FROM identity.users WHERE username = 'demo_admin'`))
	s.T().Cleanup(func() {
		_ = facades.DB().Statement(`UPDATE identity.users SET active = TRUE, tokens_valid_after = NULL WHERE username = 'demo_admin'`)
		s.adminToken = s.loginToken("demo_admin", demoPassword)
	})
	deactDemo, err := s.req(tokA).Patch("/api/v1/users/"+demoAdminIDs[0], strings.NewReader(`{"active":false}`))
	s.Require().NoError(err)
	deactDemo.AssertOk()

	dbMgr := database.NewManager(facades.DB()).WithModule("identity")
	userRepo := identityinfra.NewUserRepository(dbMgr)
	hasher := identityinfra.NewPasswordHasher(facades.Hash(), 8, 2*time.Second)
	auditLog := identityinfra.NewAuditLog(auditapp.NewRecorder(auditinfra.NewEventRepository(dbMgr)))
	userSvc := identityapp.NewUserService(userRepo, hasher, dbMgr, auditLog)

	// Admin A and Admin B concurrently try to deactivate each other.
	inactive := false
	errs := make([]error, 2)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, errs[0] = userSvc.Update(context.Background(), idA, idB, identityapp.UpdateUserInput{Active: &inactive})
	}()
	go func() {
		defer wg.Done()
		_, errs[1] = userSvc.Update(context.Background(), idB, idA, identityapp.UpdateUserInput{Active: &inactive})
	}()
	wg.Wait()

	okCount, lastAdminCount := 0, 0
	for _, uErr := range errs {
		switch {
		case uErr == nil:
			okCount++
		case errors.Is(uErr, identityapp.ErrLastAdmin):
			lastAdminCount++
		default:
			s.Failf("unexpected error", "%v", uErr)
		}
	}
	s.Equal(1, okCount, "exactly one deactivation must succeed")
	s.Equal(1, lastAdminCount, "the concurrent peer must be blocked with ErrLastAdmin")

	var activeAdmins []int
	s.Require().NoError(facades.DB().Select(&activeAdmins,
		`SELECT COUNT(*)::int FROM identity.users u JOIN identity.user_roles r ON r.user_id = u.id WHERE u.active = TRUE AND r.role_code = 'ADMIN'`))
	s.Equal(1, activeAdmins[0])
}
