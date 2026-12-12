package domain

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidatePassword(t *testing.T) {
	assert.Empty(t, ValidatePassword("valid-password-123"))
	assert.Equal(t, "required", ValidatePassword("")[0].Issue)
	assert.Equal(t, "too_short", ValidatePassword("short")[0].Issue)
	assert.Equal(t, "too_long", ValidatePassword(strings.Repeat("a", 73))[0].Issue)
	assert.Equal(t, "invalid_format", ValidatePassword("valid-pass\x00word")[0].Issue)
}

func TestParseAndValidateRolesEnforcesSoD(t *testing.T) {
	roles, err := ParseAndValidateRoles([]string{"RISK_ANALYST"})
	require.NoError(t, err)
	assert.Equal(t, []Role{RoleRiskAnalyst}, roles)

	// Allowed non-conflicting combinations
	roles, err = ParseAndValidateRoles([]string{"METRICS_SCRAPER", "API_CONSUMER"})
	require.NoError(t, err)
	assert.Equal(t, []Role{RoleAPIConsumer, RoleMetricsScraper}, roles)

	// SoD conflicts
	conflicts := [][]string{
		{"RISK_ANALYST", "RISK_APPROVER"},
		{"ADMIN", "RISK_APPROVER"},
		{"ADMIN", "RISK_ANALYST"},
		{"AUDITOR", "ADMIN"},
		{"AUDITOR", "RISK_ANALYST"},
		{"AUDITOR", "RISK_APPROVER"},
	}
	for _, c := range conflicts {
		_, err := ParseAndValidateRoles(c)
		var sod *SoDConflictError
		require.ErrorAs(t, err, &sod, "expected SoD conflict for %v", c)
	}

	// Validation errors
	for _, bad := range [][]string{{}, {"UNKNOWN"}, {"ADMIN", "ADMIN"}} {
		_, err := ParseAndValidateRoles(bad)
		var verr *ValidationError
		require.ErrorAs(t, err, &verr, "expected ValidationError for %v", bad)
	}
}

func TestParseAndValidateApprovalScopes(t *testing.T) {
	scopes, err := ParseAndValidateApprovalScopes([]Role{RoleRiskApprover}, []string{"HEAD_OF_RISK", "RISK_LEAD"})
	require.NoError(t, err)
	assert.Equal(t, []ApprovalScope{ScopeHeadOfRisk, ScopeRiskLead}, scopes)

	// Empty scopes allowed for non-approvers
	scopes, err = ParseAndValidateApprovalScopes([]Role{RoleRiskAnalyst}, nil)
	require.NoError(t, err)
	assert.Empty(t, scopes)

	// Non-empty scopes forbidden for non-approvers
	_, err = ParseAndValidateApprovalScopes([]Role{RoleRiskAnalyst}, []string{"RISK_LEAD"})
	var sod *SoDConflictError
	require.ErrorAs(t, err, &sod)

	// Unknown or duplicate scope -> ValidationError
	_, err = ParseAndValidateApprovalScopes([]Role{RoleRiskApprover}, []string{"CEO"})
	var verr *ValidationError
	require.ErrorAs(t, err, &verr)

	_, err = ParseAndValidateApprovalScopes([]Role{RoleRiskApprover}, []string{"RISK_LEAD", "RISK_LEAD"})
	require.ErrorAs(t, err, &verr)
}
