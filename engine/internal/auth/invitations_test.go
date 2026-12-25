package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/axiqra/engine/internal/domain"
)

func expectInvAppError(t *testing.T, err error, status int, msg string) {
	t.Helper()
	var ae *domain.AppError
	if !errors.As(err, &ae) {
		t.Fatalf("err = %v, want *domain.AppError", err)
	}
	if ae.HTTPStatus != status || ae.Message != msg {
		t.Fatalf("err = (%d, %q), want (%d, %q)", ae.HTTPStatus, ae.Message, status, msg)
	}
}

func TestCreateInvitationRejectsInvalidInputBeforeDB(t *testing.T) {
	ctx := context.Background()
	svc := NewService(nil, nil)
	id := uuid.New()
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New()}

	cases := []struct {
		name     string
		pc       *domain.PrincipalContext
		res      string
		resID    uuid.UUID
		role     string
		maxUses  int
		ttlHours int
		status   int
		msg      string
	}{
		{"nil principal", nil, "space", id, "viewer", 1, 24, http.StatusUnauthorized, "unauthenticated"},
		{"bad resource type", pc, "document", id, "viewer", 1, 24, http.StatusBadRequest, "resource_type must be one of space, workspace, org_group"},
		{"zero resource id", pc, "space", uuid.Nil, "viewer", 1, 24, http.StatusBadRequest, "resource_id is required"},
		{"bad role", pc, "space", id, "superuser", 1, 24, http.StatusBadRequest, "role must be one of owner, admin, editor, commenter, viewer, publisher, member"},
		{"max uses over cap", pc, "space", id, "viewer", invitationMaxUsesLimit + 1, 24, http.StatusBadRequest, "max_uses must be at most 10000"},
		{"ttl over cap", pc, "space", id, "viewer", 1, invitationMaxTTLHours + 1, http.StatusBadRequest, "ttl_hours must be at most 8760"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := svc.CreateInvitation(ctx, tc.pc, tc.res, tc.resID, tc.role, tc.maxUses, tc.ttlHours)
			expectInvAppError(t, err, tc.status, tc.msg)
		})
	}
}

func TestCreateInvitationValidInputStopsAtDBGuard(t *testing.T) {
	ctx := context.Background()
	svc := NewService(nil, nil)
	id := uuid.New()
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New()}

	for _, tc := range []struct {
		name, res, role  string
		maxUses, ttl     int
	}{
		{"space viewer", "space", "viewer", 1, 24},
		{"blank role defaults to viewer", "space", "", 0, 0},
		{"workspace negative defaults", "workspace", "editor", -3, -5},
		{"org_group member", "org_group", "member", 5, 10},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := svc.CreateInvitation(ctx, pc, tc.res, id, tc.role, tc.maxUses, tc.ttl)
			expectInvAppError(t, err, http.StatusServiceUnavailable, "db unavailable")
		})
	}
	var nilSvc *Service
	_, _, err := nilSvc.CreateInvitation(ctx, pc, "space", id, "viewer", 1, 24)
	expectInvAppError(t, err, http.StatusServiceUnavailable, "db unavailable")
}

func TestAcceptInvitationTokenBound(t *testing.T) {
	ctx := context.Background()
	svc := NewService(nil, nil)
	joining := uuid.New()

	_, err := svc.AcceptInvitation(ctx, joining, strings.Repeat("t", invitationTokenMaxBytes+1))
	expectInvAppError(t, err, http.StatusBadRequest, "token must be at most 4096 bytes")

	_, err = svc.AcceptInvitation(ctx, joining, strings.Repeat("t", invitationTokenMaxBytes))
	expectInvAppError(t, err, http.StatusServiceUnavailable, "db unavailable")
}
