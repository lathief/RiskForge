package application

import (
	"context"
	"strings"
	"time"

	"github.com/lathief/RiskForge/app/modules/identity/domain"
	"github.com/lathief/RiskForge/app/platform/tx"
)

const (
	DefaultPerPage = 20
	MaxPerPage     = 100
	MaxPage        = 10000
)

// UserListFilter selects a page of users ordered by username.
type UserListFilter struct {
	Active  *bool
	Role    *domain.Role
	Search  string
	Page    int
	PerPage int
}

// UserPage is one page of users and the total count of matches.
type UserPage struct {
	Items   []domain.User
	Total   int64
	Page    int
	PerPage int
}

// CreateUserInput carries validated input for creating a user.
type CreateUserInput struct {
	Username       string
	Password       string
	Active         bool
	Roles          []string
	ApprovalScopes []string
}

// UpdateUserInput carries partial updates to a user's lifecycle and credentials.
type UpdateUserInput struct {
	Active         *bool
	Password       *string
	Unlock         bool
	RevokeSessions bool
}

// UserAdminRepository persists user administration changes.
type UserAdminRepository interface {
	UserRepository
	FindByIDForUpdate(ctx context.Context, id string) (domain.User, error)
	IsAPIClientUser(ctx context.Context, userID string) (bool, error)
	LockAdmins(ctx context.Context) error
	List(ctx context.Context, f UserListFilter) ([]domain.User, int64, error)
	Insert(ctx context.Context, username, passwordHash string, active bool, roles []domain.Role, scopes []domain.ApprovalScope) (domain.User, error)
	UpdateLifecycle(ctx context.Context, id string, active bool, passwordHash *string, unlock bool, revokeSessions bool, now time.Time) (domain.User, error)
	ReplaceRoles(ctx context.Context, id string, roles []domain.Role, clearScopes bool) (domain.User, error)
	ReplaceApprovalScopes(ctx context.Context, id string, scopes []domain.ApprovalScope) (domain.User, error)
	CountActiveAdmins(ctx context.Context) (int, error)
}

// UserService implements ADMIN user, role, and approval-scope management (FEAT-01) with
// Segregation of Duties enforcement and transactional audit logging.
type UserService struct {
	repo   UserAdminRepository
	hasher PasswordHasher
	tx     tx.Manager
	audit  AuditTrail
	now    func() time.Time
}

func NewUserService(repo UserAdminRepository, hasher PasswordHasher, txm tx.Manager, audit AuditTrail) *UserService {
	return &UserService{repo: repo, hasher: hasher, tx: txm, audit: audit, now: time.Now}
}

func (s *UserService) List(ctx context.Context, f UserListFilter) (UserPage, error) {
	if f.Page < 1 {
		f.Page = 1
	}
	if f.PerPage < 1 {
		f.PerPage = DefaultPerPage
	}
	if f.PerPage > MaxPerPage {
		f.PerPage = MaxPerPage
	}
	f.Search = strings.TrimSpace(f.Search)
	items, total, err := s.repo.List(ctx, f)
	if err != nil {
		return UserPage{}, err
	}
	return UserPage{Items: items, Total: total, Page: f.Page, PerPage: f.PerPage}, nil
}

func (s *UserService) Get(ctx context.Context, id string) (domain.User, error) {
	return s.repo.FindByID(ctx, id)
}

func (s *UserService) Create(ctx context.Context, actorID string, in CreateUserInput) (domain.User, error) {
	username := strings.TrimSpace(in.Username)
	var fields []domain.FieldError
	switch {
	case username == "":
		fields = append(fields, domain.FieldError{Field: "username", Issue: "required"})
	case !domain.IsValidUsername(username):
		fields = append(fields, domain.FieldError{Field: "username", Issue: "invalid_format"})
	case isServiceAccountUsername(username):
		fields = append(fields, domain.FieldError{Field: "username", Issue: "reserved_prefix"})
	}
	fields = append(fields, domain.ValidatePassword(in.Password)...)

	roles, roleErr := domain.ParseAndValidateRoles(in.Roles)
	var verr *domain.ValidationError
	if roleErr != nil {
		if ok := asValidationError(roleErr, &verr); ok {
			fields = append(fields, verr.Fields...)
		}
	}
	if len(fields) > 0 {
		return domain.User{}, &domain.ValidationError{Fields: fields}
	}
	if roleErr != nil {
		return domain.User{}, roleErr // *domain.SoDConflictError
	}

	scopes, err := domain.ParseAndValidateApprovalScopes(roles, in.ApprovalScopes)
	if err != nil {
		return domain.User{}, err
	}

	hash, err := s.hasher.Make(in.Password)
	if err != nil {
		return domain.User{}, err
	}

	var created domain.User
	err = s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		var err error
		created, err = s.repo.Insert(ctx, username, hash, in.Active, roles, scopes)
		if err != nil {
			return err
		}
		if s.audit != nil {
			return s.audit.Record(ctx, AuditEvent{
				Action: "USER_CREATED", AggregateType: "USER", AggregateID: created.ID, ActorID: actorID,
				Data: map[string]any{
					"username":        created.Username,
					"active":          created.Active,
					"roles":           roleCodes(created.Roles),
					"approval_scopes": scopeCodes(created.ApprovalScopes),
				},
			})
		}
		return nil
	})
	return created, err
}

func (s *UserService) Update(ctx context.Context, actorID, userID string, in UpdateUserInput) (domain.User, error) {
	var passwordHash *string
	if in.Password != nil {
		if fields := domain.ValidatePassword(*in.Password); len(fields) > 0 {
			return domain.User{}, &domain.ValidationError{Fields: fields}
		}
		h, err := s.hasher.Make(*in.Password)
		if err != nil {
			return domain.User{}, err
		}
		passwordHash = &h
	}

	now := s.now().UTC()
	var updated domain.User
	err := s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		if in.Active != nil && !*in.Active {
			if err := s.repo.LockAdmins(ctx); err != nil {
				return err
			}
		}
		current, err := s.repo.FindByIDForUpdate(ctx, userID)
		if err != nil {
			return err
		}
		if err := s.rejectServiceAccount(ctx, current); err != nil {
			return err
		}
		nextActive := current.Active
		if in.Active != nil {
			nextActive = *in.Active
		}
		deactivating := current.Active && !nextActive
		if deactivating && current.ID == actorID {
			return ErrSelfModification
		}
		if deactivating && current.Principal().HasRole(domain.RoleAdmin) {
			admins, err := s.repo.CountActiveAdmins(ctx)
			if err != nil {
				return err
			}
			if admins <= 1 {
				return ErrLastAdmin
			}
		}

		revokeSessions := in.RevokeSessions || passwordHash != nil || deactivating
		updated, err = s.repo.UpdateLifecycle(ctx, current.ID, nextActive, passwordHash, in.Unlock, revokeSessions, now)
		if err != nil {
			return err
		}
		if s.audit != nil {
			return s.audit.Record(ctx, AuditEvent{
				Action: "USER_UPDATED", AggregateType: "USER", AggregateID: updated.ID, ActorID: actorID,
				Data: map[string]any{
					"active":              updated.Active,
					"credentials_rotated": passwordHash != nil,
					"unlocked":            in.Unlock,
					"sessions_revoked":    revokeSessions,
				},
			})
		}
		return nil
	})
	return updated, err
}

func (s *UserService) ReplaceRoles(ctx context.Context, actorID, userID string, rawRoles []string) (domain.User, error) {
	roles, err := domain.ParseAndValidateRoles(rawRoles)
	if err != nil {
		return domain.User{}, err
	}

	var updated domain.User
	err = s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		nextHasAdmin := containsRole(roles, domain.RoleAdmin)
		if !nextHasAdmin {
			if err := s.repo.LockAdmins(ctx); err != nil {
				return err
			}
		}
		current, err := s.repo.FindByIDForUpdate(ctx, userID)
		if err != nil {
			return err
		}
		if err := s.rejectServiceAccount(ctx, current); err != nil {
			return err
		}
		if current.ID == actorID && !nextHasAdmin {
			return ErrSelfModification
		}
		if current.Active && current.Principal().HasRole(domain.RoleAdmin) && !nextHasAdmin {
			admins, err := s.repo.CountActiveAdmins(ctx)
			if err != nil {
				return err
			}
			if admins <= 1 {
				return ErrLastAdmin
			}
		}

		clearScopes := !domain.HasApproverRole(roles)
		updated, err = s.repo.ReplaceRoles(ctx, current.ID, roles, clearScopes)
		if err != nil {
			return err
		}
		if s.audit != nil {
			return s.audit.Record(ctx, AuditEvent{
				Action: "USER_ROLES_UPDATED", AggregateType: "USER", AggregateID: updated.ID, ActorID: actorID,
				Data: map[string]any{"roles": roleCodes(updated.Roles)},
			})
		}
		return nil
	})
	return updated, err
}

func (s *UserService) ReplaceApprovalScopes(ctx context.Context, actorID, userID string, rawScopes []string) (domain.User, error) {
	var updated domain.User
	err := s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		current, err := s.repo.FindByIDForUpdate(ctx, userID)
		if err != nil {
			return err
		}
		if err := s.rejectServiceAccount(ctx, current); err != nil {
			return err
		}
		scopes, err := domain.ParseAndValidateApprovalScopes(current.Roles, rawScopes)
		if err != nil {
			return err
		}
		updated, err = s.repo.ReplaceApprovalScopes(ctx, current.ID, scopes)
		if err != nil {
			return err
		}
		if s.audit != nil {
			return s.audit.Record(ctx, AuditEvent{
				Action: "USER_APPROVAL_SCOPES_UPDATED", AggregateType: "USER", AggregateID: updated.ID, ActorID: actorID,
				Data: map[string]any{"approval_scopes": scopeCodes(updated.ApprovalScopes)},
			})
		}
		return nil
	})
	return updated, err
}

func isServiceAccountUsername(username string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(username)), "svc_client_")
}

func (s *UserService) rejectServiceAccount(ctx context.Context, u domain.User) error {
	if isServiceAccountUsername(u.Username) {
		return ErrServiceUserManagedByAPIClient
	}
	managed, err := s.repo.IsAPIClientUser(ctx, u.ID)
	if err != nil {
		return err
	}
	if managed {
		return ErrServiceUserManagedByAPIClient
	}
	return nil
}

func asValidationError(err error, target **domain.ValidationError) bool {
	if v, ok := err.(*domain.ValidationError); ok {
		*target = v
		return true
	}
	return false
}

func containsRole(roles []domain.Role, want domain.Role) bool {
	for _, r := range roles {
		if r == want {
			return true
		}
	}
	return false
}

func roleCodes(roles []domain.Role) []string {
	out := make([]string, 0, len(roles))
	for _, r := range roles {
		out = append(out, string(r))
	}
	return out
}

func scopeCodes(scopes []domain.ApprovalScope) []string {
	out := make([]string, 0, len(scopes))
	for _, s := range scopes {
		out = append(out, string(s))
	}
	return out
}
