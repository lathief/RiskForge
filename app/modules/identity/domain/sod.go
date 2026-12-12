package domain

import (
	"fmt"
	"sort"
	"strings"
)

const (
	MinPasswordLength = 12
	MaxPasswordLength = 72 // bcrypt limit
)

// FieldError describes one invalid field on a user management request.
type FieldError struct {
	Field   string
	Issue   string
	Message string
}

// ValidationError collects input validation failures (mapped to 422 INPUT_VALIDATION_ERROR).
type ValidationError struct {
	Fields []FieldError
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("identity validation failed: %d problem(s)", len(e.Fields))
}

// SoDConflictError reports a Segregation of Duties conflict in role assignment (mapped to 409).
type SoDConflictError struct {
	Message string
}

func (e *SoDConflictError) Error() string { return e.Message }

// ValidatePassword checks minimum/maximum length and rejects NUL bytes.
func ValidatePassword(plain string) []FieldError {
	switch {
	case plain == "":
		return []FieldError{{Field: "password", Issue: "required"}}
	case strings.ContainsRune(plain, '\x00'):
		return []FieldError{{Field: "password", Issue: "invalid_format"}}
	case len(plain) < MinPasswordLength:
		return []FieldError{{Field: "password", Issue: "too_short", Message: "password must be at least 12 characters"}}
	case len(plain) > MaxPasswordLength:
		return []FieldError{{Field: "password", Issue: "too_long", Message: "password must be at most 72 bytes"}}
	}
	return nil
}

// ParseAndValidateRoles parses role codes, rejects duplicates/unknowns, and enforces SoD.
// Returns sorted deduplicated roles.
func ParseAndValidateRoles(raw []string) ([]Role, error) {
	if len(raw) == 0 {
		return nil, &ValidationError{Fields: []FieldError{{Field: "roles", Issue: "required"}}}
	}
	seen := make(map[Role]bool, len(raw))
	var fields []FieldError
	roles := make([]Role, 0, len(raw))
	for i, code := range raw {
		r, err := ParseRole(code)
		if err != nil {
			fields = append(fields, FieldError{Field: fmt.Sprintf("roles[%d]", i), Issue: "invalid_value"})
			continue
		}
		if seen[r] {
			fields = append(fields, FieldError{Field: fmt.Sprintf("roles[%d]", i), Issue: "duplicate"})
			continue
		}
		seen[r] = true
		roles = append(roles, r)
	}
	if len(fields) > 0 {
		return nil, &ValidationError{Fields: fields}
	}
	if err := CheckRoleSoD(roles); err != nil {
		return nil, err
	}
	sort.Slice(roles, func(i, j int) bool { return roles[i] < roles[j] })
	return roles, nil
}

// CheckRoleSoD enforces Segregation of Duties across roles:
//   - Maker-checker: RISK_ANALYST and RISK_APPROVER cannot be combined.
//   - Governance boundary: ADMIN cannot hold RISK_ANALYST or RISK_APPROVER.
//   - Audit independence: AUDITOR cannot be combined with ADMIN, RISK_ANALYST, or RISK_APPROVER.
func CheckRoleSoD(roles []Role) error {
	has := make(map[Role]bool, len(roles))
	for _, r := range roles {
		has[r] = true
	}
	switch {
	case has[RoleRiskAnalyst] && has[RoleRiskApprover]:
		return &SoDConflictError{Message: "RISK_ANALYST and RISK_APPROVER cannot be assigned to the same user (maker-checker SoD)"}
	case has[RoleAdmin] && has[RoleRiskApprover]:
		return &SoDConflictError{Message: "ADMIN and RISK_APPROVER cannot be assigned to the same user"}
	case has[RoleAdmin] && has[RoleRiskAnalyst]:
		return &SoDConflictError{Message: "ADMIN and RISK_ANALYST cannot be assigned to the same user"}
	case has[RoleAuditor] && (has[RoleAdmin] || has[RoleRiskAnalyst] || has[RoleRiskApprover]):
		return &SoDConflictError{Message: "AUDITOR must remain read-only and cannot be combined with ADMIN, RISK_ANALYST, or RISK_APPROVER"}
	}
	return nil
}

// HasApproverRole reports whether any role in roles grants approval:act.
func HasApproverRole(roles []Role) bool {
	for _, r := range roles {
		if RoleHas(r, PermApprovalAct) {
			return true
		}
	}
	return false
}

// ParseAndValidateApprovalScopes parses scope codes and verifies the user holds an approver role
// when scopes are non-empty.
func ParseAndValidateApprovalScopes(roles []Role, raw []string) ([]ApprovalScope, error) {
	if len(raw) == 0 {
		return []ApprovalScope{}, nil
	}
	seen := make(map[ApprovalScope]bool, len(raw))
	var fields []FieldError
	scopes := make([]ApprovalScope, 0, len(raw))
	for i, code := range raw {
		s, ok := ParseApprovalScope(code)
		if !ok {
			fields = append(fields, FieldError{Field: fmt.Sprintf("approval_scopes[%d]", i), Issue: "invalid_value"})
			continue
		}
		if seen[s] {
			fields = append(fields, FieldError{Field: fmt.Sprintf("approval_scopes[%d]", i), Issue: "duplicate"})
			continue
		}
		seen[s] = true
		scopes = append(scopes, s)
	}
	if len(fields) > 0 {
		return nil, &ValidationError{Fields: fields}
	}
	if !HasApproverRole(roles) {
		return nil, &SoDConflictError{Message: "approval scopes require an approver role (RISK_APPROVER)"}
	}
	sort.Slice(scopes, func(i, j int) bool { return scopes[i] < scopes[j] })
	return scopes, nil
}
