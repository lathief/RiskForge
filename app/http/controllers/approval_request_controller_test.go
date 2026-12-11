package controllers

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/goravel/framework/contracts/http"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lathief/RiskForge/app/http/ctxkeys"
	"github.com/lathief/RiskForge/app/modules/approval/application"
	"github.com/lathief/RiskForge/app/modules/approval/domain"
	identitydomain "github.com/lathief/RiskForge/app/modules/identity/domain"
	policyapp "github.com/lathief/RiskForge/app/modules/policy/application"
	policydomain "github.com/lathief/RiskForge/app/modules/policy/domain"
)

type stubAbortableResponse struct{}

func (stubAbortableResponse) Render() error { return nil }
func (stubAbortableResponse) Abort() error  { return nil }

type stubRequest struct {
	http.ContextRequest
	routes map[string]string
}

func (r *stubRequest) Route(key string) string { return r.routes[key] }

type stubResponse struct {
	http.ContextResponse
	status int
	body   []byte
}

func (r *stubResponse) Json(code int, obj any) http.AbortableResponse {
	r.status = code
	r.body, _ = json.Marshal(obj)
	return stubAbortableResponse{}
}

type baseHTTPContext interface {
	http.Context
}

type stubHTTPContext struct {
	baseHTTPContext
	ctx    context.Context
	values map[any]any
	req    *stubRequest
	resp   *stubResponse
}

func newStubHTTPContext(routes map[string]string) *stubHTTPContext {
	return &stubHTTPContext{
		ctx: context.Background(),
		values: map[any]any{
			ctxkeys.RequestID: "req-test-001",
			ctxkeys.Principal: identitydomain.Principal{UserID: "maker-1"},
		},
		req:  &stubRequest{routes: routes},
		resp: &stubResponse{},
	}
}

func (c *stubHTTPContext) Context() context.Context       { return c.ctx }
func (c *stubHTTPContext) Value(key any) any              { return c.values[key] }
func (c *stubHTTPContext) Request() http.ContextRequest   { return c.req }
func (c *stubHTTPContext) Response() http.ContextResponse { return c.resp }

type noopTx struct{}

func (noopTx) WithinTransaction(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

type stubApprovalRequests struct {
	application.RequestRepository
	insertErr error
	req       domain.Request
	findErr   error
}

func (s *stubApprovalRequests) InsertRequest(_ context.Context, _ application.NewRequest) (string, error) {
	if s.insertErr != nil {
		return "", s.insertErr
	}
	return s.req.ID, nil
}

func (s *stubApprovalRequests) FindRequest(_ context.Context, _ string, _ bool) (domain.Request, error) {
	if s.findErr != nil {
		return domain.Request{}, s.findErr
	}
	return s.req, nil
}

type stubApprovalWorkflows struct {
	application.Repository
	ver domain.Version
}

func (s *stubApprovalWorkflows) FindCurrentVersion(_ context.Context, _, _ string) (domain.Version, error) {
	return s.ver, nil
}

type stubApprovalPolicies struct {
	application.PolicyGateway
	policy application.SubmittedPolicy
}

func (s *stubApprovalPolicies) Find(_ context.Context, _ string) (application.SubmittedPolicy, error) {
	return s.policy, nil
}

func (s *stubApprovalPolicies) Submit(_ context.Context, _, _ string) (application.SubmittedPolicy, error) {
	return s.policy, nil
}

type stubApprovalAudit struct{}

func (stubApprovalAudit) Record(_ context.Context, _ application.AuditEvent) error { return nil }

type stubPolicyComparer struct {
	err error
}

func (s *stubPolicyComparer) Compare(_ context.Context, _, _ string) (policyapp.Comparison, error) {
	return policyapp.Comparison{}, s.err
}

func TestApprovalRequestControllerSubmitReturnsConflictOnErrRequestExists(t *testing.T) {
	const versionID = "22222222-2222-4222-8222-222222222222"
	svc := application.NewRequestService(
		&stubApprovalRequests{insertErr: application.ErrRequestExists},
		&stubApprovalWorkflows{ver: domain.Version{ID: "wf-ver-1", Number: 1}},
		&stubApprovalPolicies{policy: application.SubmittedPolicy{
			VersionID: versionID, ProductCode: "KTA_DEMO", PolicyScope: "DEFAULT",
			Number: 1, Status: "PENDING_APPROVAL", Checksum: "abc123", SubmittedBy: "maker-1",
		}},
		stubApprovalAudit{},
		noopTx{},
	)
	ctrl := &ApprovalRequestController{service: svc}
	ctx := newStubHTTPContext(map[string]string{"version_id": versionID})

	ctrl.Submit(ctx)

	assert.Equal(t, http.StatusConflict, ctx.resp.status)
	var got struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal(ctx.resp.body, &got))
	assert.Equal(t, codeStateConflict, got.Error.Code)
}

func TestApprovalRequestControllerSubmitUsesSubmittedVersionWithoutPostCommitRead(t *testing.T) {
	const (
		versionID = "22222222-2222-4222-8222-222222222222"
		requestID = "33333333-3333-4333-8333-333333333333"
	)
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	svc := application.NewRequestService(
		&stubApprovalRequests{req: domain.Request{
			ID: requestID, Status: domain.RequestPending, CurrentStep: 1,
			PolicyVersionID: versionID, PolicyVersionNumber: 2, ProductCode: "KTA_DEMO",
			PolicyScope: "DEFAULT", PolicyChecksum: "deadbeef",
			WorkflowVersionID: "wf-ver-1", WorkflowVersionNumber: 1,
			SubmittedBy: "maker-1", SubmittedAt: now,
		}},
		&stubApprovalWorkflows{ver: domain.Version{ID: "wf-ver-1", Number: 1}},
		&stubApprovalPolicies{policy: application.SubmittedPolicy{
			VersionID: versionID, PackageID: "pkg-1", ProductCode: "KTA_DEMO", PolicyScope: "DEFAULT",
			Number: 2, Status: "PENDING_APPROVAL", Description: "frozen draft",
			DictionarySchemaVersion: 4, Checksum: "deadbeef", Snapshot: []byte(`{"b":2,"a":1}`),
			SubmittedBy: "maker-1", SubmittedAt: &now, CreatedBy: "maker-1", CreatedAt: now, UpdatedAt: now,
		}},
		stubApprovalAudit{},
		noopTx{},
	)
	// policies is intentionally nil: Submit must not issue a post-commit GetVersion query.
	ctrl := &ApprovalRequestController{service: svc, policies: nil}
	ctx := newStubHTTPContext(map[string]string{"version_id": versionID})

	ctrl.Submit(ctx)

	assert.Equal(t, http.StatusOK, ctx.resp.status)
	var got struct {
		ID              string          `json:"id"`
		Status          string          `json:"status"`
		Checksum        string          `json:"checksum"`
		Snapshot        json.RawMessage `json:"snapshot"`
		ApprovalRequest struct {
			ID string `json:"id"`
		} `json:"approval_request"`
	}
	require.NoError(t, json.Unmarshal(ctx.resp.body, &got))
	assert.Equal(t, versionID, got.ID)
	assert.Equal(t, "PENDING_APPROVAL", got.Status)
	assert.Equal(t, "deadbeef", got.Checksum)
	assert.Equal(t, `{"a":1,"b":2}`, string(got.Snapshot), "snapshot must be canonicalized")
	assert.Equal(t, requestID, got.ApprovalRequest.ID)
}

func TestApprovalRequestControllerReviewMapsCompareErrorsThroughPolicyServiceError(t *testing.T) {
	const (
		requestID = "33333333-3333-4333-8333-333333333333"
		versionID = "22222222-2222-4222-8222-222222222222"
	)
	cases := []struct {
		name       string
		compareErr error
		wantStatus int
		wantCode   string
	}{
		{
			name:       "version not found",
			compareErr: policyapp.ErrVersionNotFound,
			wantStatus: http.StatusNotFound,
			wantCode:   codePolicyVersionNotFound,
		},
		{
			name:       "policy not found",
			compareErr: policyapp.ErrPolicyNotFound,
			wantStatus: http.StatusNotFound,
			wantCode:   codePolicyNotFound,
		},
		{
			name: "validation error",
			compareErr: &policydomain.ValidationError{
				Fields: []policydomain.FieldError{{Field: "version_id", Issue: "invalid_format"}},
			},
			wantStatus: http.StatusUnprocessableEntity,
			wantCode:   "INPUT_VALIDATION_ERROR",
		},
		{
			name:       "unexpected error",
			compareErr: errors.New("database unreachable"),
			wantStatus: http.StatusInternalServerError,
			wantCode:   "INTERNAL_ERROR",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := application.NewRequestService(
				&stubApprovalRequests{req: domain.Request{ID: requestID, PolicyVersionID: versionID}},
				&stubApprovalWorkflows{},
				&stubApprovalPolicies{},
				stubApprovalAudit{},
				noopTx{},
			)
			ctrl := &ApprovalRequestController{
				service:  svc,
				policies: &stubPolicyComparer{err: tc.compareErr},
			}
			ctx := newStubHTTPContext(map[string]string{"request_id": requestID})

			ctrl.Review(ctx)

			assert.Equal(t, tc.wantStatus, ctx.resp.status)
			var got struct {
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			require.NoError(t, json.Unmarshal(ctx.resp.body, &got))
			assert.Equal(t, tc.wantCode, got.Error.Code)
		})
	}
}
