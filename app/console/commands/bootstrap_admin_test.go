package commands

import (
	"context"
	"errors"
	"testing"

	identityapp "github.com/lathief/RiskForge/app/modules/identity/application"
	identitydomain "github.com/lathief/RiskForge/app/modules/identity/domain"
)

type fakeBootstrapRepo struct {
	locked        bool
	activeAdmins  int
	insertedUser  identitydomain.User
	insertedRoles []identitydomain.Role
}

func (f *fakeBootstrapRepo) LockAdmins(context.Context) error {
	f.locked = true
	return nil
}

func (f *fakeBootstrapRepo) CountActiveAdmins(context.Context) (int, error) {
	return f.activeAdmins, nil
}

func (f *fakeBootstrapRepo) Insert(_ context.Context, username, passwordHash string, active bool, roles []identitydomain.Role, scopes []identitydomain.ApprovalScope) (identitydomain.User, error) {
	f.insertedRoles = append([]identitydomain.Role(nil), roles...)
	f.insertedUser = identitydomain.User{
		ID:             "11111111-1111-1111-1111-111111111111",
		Username:       username,
		PasswordHash:   passwordHash,
		Active:         active,
		Roles:          roles,
		ApprovalScopes: scopes,
	}
	f.activeAdmins++
	return f.insertedUser, nil
}

type fakeHasher struct{}

func (fakeHasher) Check(context.Context, string, string) (bool, error) { return true, nil }
func (fakeHasher) Make(raw string) (string, error)                     { return "hash:" + raw, nil }

type fakeTx struct{}

func (fakeTx) WithinTransaction(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

type fakeAudit struct {
	events []identityapp.AuditEvent
}

func (f *fakeAudit) Record(_ context.Context, e identityapp.AuditEvent) error {
	f.events = append(f.events, e)
	return nil
}

func TestBootstrapAdmin_CreatesFirstAdminOnceAndAudits(t *testing.T) {
	repo := &fakeBootstrapRepo{}
	audit := &fakeAudit{}

	user, err := BootstrapAdmin(context.Background(), repo, fakeHasher{}, fakeTx{}, audit, "ops_admin", "StrongPass!2026")
	if err != nil {
		t.Fatalf("expected bootstrap success, got %v", err)
	}
	if !repo.locked {
		t.Fatalf("expected LockAdmins to be acquired inside transaction")
	}
	if user.Username != "ops_admin" || !user.Active || len(user.Roles) != 1 || user.Roles[0] != identitydomain.RoleAdmin {
		t.Fatalf("unexpected bootstrapped user: %+v", user)
	}
	if len(audit.events) != 1 || audit.events[0].Action != "USER_CREATED" || audit.events[0].Data["bootstrap"] != true {
		t.Fatalf("expected bootstrap USER_CREATED audit event, got %+v", audit.events)
	}

	// Second call must refuse because an active ADMIN already exists.
	_, err = BootstrapAdmin(context.Background(), repo, fakeHasher{}, fakeTx{}, audit, "second_admin", "StrongPass!2026")
	if !errors.Is(err, ErrAdminAlreadyExists) {
		t.Fatalf("expected ErrAdminAlreadyExists on second run, got %v", err)
	}
}

func TestBootstrapAdmin_ValidationErrors(t *testing.T) {
	repo := &fakeBootstrapRepo{}
	for _, tc := range []struct {
		name     string
		username string
		password string
	}{
		{"empty username", "", "StrongPass!2026"},
		{"reserved prefix", "svc_client_boot", "StrongPass!2026"},
		{"weak password", "ops_admin", "short"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := BootstrapAdmin(context.Background(), repo, fakeHasher{}, fakeTx{}, nil, tc.username, tc.password)
			var verr *identitydomain.ValidationError
			if !errors.As(err, &verr) {
				t.Fatalf("expected ValidationError, got %v", err)
			}
		})
	}
}
