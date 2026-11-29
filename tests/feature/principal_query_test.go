package feature

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"sync"

	"github.com/lathief/RiskForge/app/facades"
	"github.com/lathief/RiskForge/app/platform/logging"
)

// syncBuffer is a bytes.Buffer safe for the logger and the test to share.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) Bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]byte(nil), b.buf.Bytes()...)
}

// queriesOf sends GET path with token and a known request id, and returns the statements of
// query.log that carry that id.
func (s *IdentityTestSuite) queriesOf(path, token, requestID string) []map[string]any {
	buf := &syncBuffer{}
	previous := logging.Default()
	logging.SetDefault(logging.NewWithWriters(logging.Config{AppName: "RiskForge"},
		map[string]io.Writer{logging.TypeQuery: buf}))
	defer logging.SetDefault(previous)

	resp, err := s.request().WithToken(token).WithHeader("X-Request-ID", requestID).Get(path)
	s.Require().NoError(err)
	resp.AssertOk()

	var out []map[string]any
	sc := bufio.NewScanner(bytes.NewReader(buf.Bytes()))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var m map[string]any
		s.Require().NoError(json.Unmarshal(sc.Bytes(), &m))
		if m["requestID"] == requestID {
			out = append(out, m)
		}
	}
	return out
}

// REL-08: loading the caller of an authenticated request is one statement, not three (user,
// roles, approval scopes). /auth/me reads nothing else, so it shows the cost of authentication.
func (s *IdentityTestSuite) TestTheCallerIsLoadedWithOneQuery() {
	queries := s.queriesOf("/api/v1/auth/me", s.tokens["demo_approver_1"], "principal-one-query-0001")
	s.Require().Len(queries, 1, "one statement per authenticated request: %v", queries)
	s.Contains(queries[0]["sql"], "identity.user_roles")
	s.Contains(queries[0]["sql"], "identity.user_approval_scopes")
}

// The single statement returns the same caller as the three did: every role, every scope, in
// order, and none for a user that has none.
func (s *IdentityTestSuite) TestTheSingleQueryReturnsEveryRoleAndScope() {
	me := func(user string) map[string]any {
		body, err := s.get("/api/v1/auth/me", s.tokens[user]).AssertOk().Json()
		s.Require().NoError(err)
		return body
	}
	s.Equal([]any{"RISK_LEAD"}, me("demo_approver_1")["approval_scopes"])
	s.Equal([]any{}, me("demo_analyst")["approval_scopes"], "no scope is an empty list, not null")

	// A second role and a second scope, added straight in the tables, appear on the next
	// request: the caller is read every time (ADR 0020).
	id := s.userID("demo_approver_1")
	s.Require().NoError(facades.DB().Statement(
		`INSERT INTO identity.user_approval_scopes (user_id, scope_code) VALUES ($1::uuid, 'HEAD_OF_RISK')`, id))
	s.Require().NoError(facades.DB().Statement(
		`INSERT INTO identity.user_roles (user_id, role_code) VALUES ($1::uuid, 'AUDITOR')`, id))
	defer func() {
		_ = facades.DB().Statement(`DELETE FROM identity.user_approval_scopes WHERE user_id = $1::uuid AND scope_code = 'HEAD_OF_RISK'`, id)
		_ = facades.DB().Statement(`DELETE FROM identity.user_roles WHERE user_id = $1::uuid AND role_code = 'AUDITOR'`, id)
	}()

	body := me("demo_approver_1")
	s.Equal([]any{"HEAD_OF_RISK", "RISK_LEAD"}, body["approval_scopes"], "sorted, both present")
	roles, ok := body["roles"].([]any)
	s.Require().True(ok, "roles is a list: %v", body["roles"])
	s.Contains(roles, "AUDITOR")
	s.Contains(roles, "RISK_APPROVER")
	s.Len(roles, 2, "each role once: the scopes do not multiply the roles")
}

func (s *IdentityTestSuite) userID(username string) string {
	var ids []string
	s.Require().NoError(facades.DB().Select(&ids, "SELECT id::text FROM identity.users WHERE username = $1", username))
	s.Require().Len(ids, 1)
	return ids[0]
}
