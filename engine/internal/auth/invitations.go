package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/axiqra/engine/internal/domain"
	"github.com/axiqra/engine/internal/security"
)

const (
	invitationMaxUsesLimit  = 10000
	invitationMaxTTLHours   = 8760
	invitationTokenMaxBytes = 4096
	invitationDefaultRole   = "viewer"
	invitationRoleList      = "owner, admin, editor, commenter, viewer, publisher, member"
	invitationResourceList  = "space, workspace, org_group"
)

type invitationInput struct {
	resourceType string
	resourceID   uuid.UUID
	role         string
	maxUses      int
	ttlHours     int
}

func invitationBadRequest(msg string) error {
	return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, msg, nil)
}

func invitationForbidden(msg string) error {
	return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, msg, nil)
}

func normalizeInvitationInput(pc *domain.PrincipalContext, resourceType string, resourceID uuid.UUID, role string, maxUses, ttlHours int) (invitationInput, error) {
	var in invitationInput
	if pc == nil {
		return in, domain.NewError(http.StatusUnauthorized, domain.ErrUnauthorized, "unauthenticated", nil)
	}
	resourceType = strings.ToLower(strings.TrimSpace(resourceType))
	switch resourceType {
	case "space", "workspace", "org_group":
	default:
		return in, invitationBadRequest("resource_type must be one of " + invitationResourceList)
	}
	if resourceID == uuid.Nil {
		return in, invitationBadRequest("resource_id is required")
	}
	role = strings.ToLower(strings.TrimSpace(role))
	if role == "" {
		role = invitationDefaultRole
	}
	if _, ok := RoleRank[role]; !ok {
		return in, invitationBadRequest("role must be one of " + invitationRoleList)
	}
	if maxUses > invitationMaxUsesLimit {
		return in, invitationBadRequest("max_uses must be at most 10000")
	}
	if ttlHours > invitationMaxTTLHours {
		return in, invitationBadRequest("ttl_hours must be at most 8760")
	}
	if maxUses <= 0 {
		maxUses = 1
	}
	if ttlHours <= 0 {
		ttlHours = 72
	}
	return invitationInput{
		resourceType: resourceType,
		resourceID:   resourceID,
		role:         role,
		maxUses:      maxUses,
		ttlHours:     ttlHours,
	}, nil
}

func (s *Service) authorizeInvitation(ctx context.Context, pc *domain.PrincipalContext, in invitationInput) error {
	switch in.resourceType {
	case "space":
		callerRole, err := s.AuthorizeSpace(ctx, pc, in.resourceID, "admin")
		if err != nil {
			return err
		}
		if RoleRank[in.role] > RoleRank[callerRole] {
			return invitationForbidden("cannot invite with a role higher than your own")
		}
		return nil
	case "workspace":
		callerRole, err := s.WorkspaceRole(ctx, pc, in.resourceID)
		if err != nil {
			return err
		}
		if callerRole != "owner" && callerRole != "admin" {
			return invitationForbidden("insufficient workspace permission (need admin)")
		}
		if RoleRank[in.role] > RoleRank[callerRole] {
			return invitationForbidden("cannot invite with a role higher than your own")
		}
		return nil
	default:
		_, err := s.RequireTenantAdmin(ctx, pc)
		return err
	}
}

// CreateOrgGroup creates a unit/team group inside a tenant.
func (s *Service) CreateOrgGroup(ctx context.Context, pc *domain.PrincipalContext, groupType, slug, name, desc string, parentID *uuid.UUID) (uuid.UUID, error) {
	id := domain.NewID()
	err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO org_groups (id, tenant_id, parent_group_id, group_type, slug, name, description)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
		`, id, pc.TenantID, parentID, groupType, slug, name, desc)
		return err
	})
	return id, err
}

// CreateInvitation generates a time-limited, usage-limited, revocable invite token
// after validating inputs and enforcing the caller's role ceiling.
func (s *Service) CreateInvitation(ctx context.Context, pc *domain.PrincipalContext, resourceType string, resourceID uuid.UUID, role string, maxUses, ttlHours int) (uuid.UUID, string, error) {
	in, err := normalizeInvitationInput(pc, resourceType, resourceID, role, maxUses, ttlHours)
	if err != nil {
		return uuid.Nil, "", err
	}
	if s == nil || s.appPool == nil {
		return uuid.Nil, "", domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil)
	}
	if err := s.authorizeInvitation(ctx, pc, in); err != nil {
		return uuid.Nil, "", err
	}
	id := domain.NewID()
	plain := "aq_inv_" + domain.RandomHex(20)
	hash := security.SHA256Hex(plain)
	exp := time.Now().UTC().Add(time.Duration(in.ttlHours) * time.Hour)
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO workspace_invitations (id, tenant_id, resource_type, resource_id, role, token_hash, max_uses, created_by, expires_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		`, id, pc.TenantID, in.resourceType, in.resourceID, in.role, hash, in.maxUses, pc.EffectiveUserID(), exp)
		return err
	})
	return id, plain, err
}

// AcceptInvitation atomically redeems an invite token and grants ACL to the joining user.
func (s *Service) AcceptInvitation(ctx context.Context, joiningPrincipalID uuid.UUID, rawToken string) (uuid.UUID, error) {
	if len(rawToken) > invitationTokenMaxBytes {
		return uuid.Nil, invitationBadRequest("token must be at most 4096 bytes")
	}
	if s == nil || s.adminPool == nil {
		return uuid.Nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil)
	}
	hash := security.SHA256Hex(rawToken)
	var invID, tenantID, resID uuid.UUID
	var resType, role string
	var maxUses, usedCount int
	var exp time.Time

	tx, err := s.adminPool.Begin(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	err = tx.QueryRow(ctx, `
		SELECT id, tenant_id, resource_type, resource_id, role, max_uses, used_count, expires_at
		FROM workspace_invitations
		WHERE token_hash = $1 AND revoked_at IS NULL
		FOR UPDATE
	`, hash).Scan(&invID, &tenantID, &resType, &resID, &role, &maxUses, &usedCount, &exp)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "invitation invalid or revoked", nil)
	}
	if err != nil {
		return uuid.Nil, err
	}
	if exp.Before(time.Now().UTC()) || usedCount >= maxUses {
		return uuid.Nil, domain.NewError(http.StatusConflict, domain.ErrConflict, "invitation expired or exhausted", nil)
	}
	_, _ = tx.Exec(ctx, `SELECT set_config('app.current_tenant_id', $1, true)`, tenantID.String())
	_, _ = tx.Exec(ctx, `UPDATE workspace_invitations SET used_count = used_count + 1 WHERE id = $1`, invID)

	grantID := domain.NewID()
	if resType == "org_group" {
		_, err = tx.Exec(ctx, `
			INSERT INTO org_group_members (tenant_id, group_id, principal_id, role)
			VALUES ($1, $2, $3, 'member') ON CONFLICT DO NOTHING
		`, tenantID, resID, joiningPrincipalID)
	} else {
		_, err = tx.Exec(ctx, `
			INSERT INTO acl_grants (id, tenant_id, subject_type, subject_id, resource_type, resource_id, role, effect, grant_source, grant_status)
			VALUES ($1, $2, 'user', $3, $4, $5, $6, 'allow', 'invitation', 'active')
		`, grantID, tenantID, joiningPrincipalID, resType, resID, role)
	}
	if err != nil {
		return uuid.Nil, err
	}
	if resType != "org_group" {
		switch resType {
		case "space":
			_, _ = tx.Exec(ctx, `UPDATE spaces SET authorization_epoch = authorization_epoch + 1, updated_at = NOW() WHERE id = $1`, resID)
		case "workspace":
			_, _ = tx.Exec(ctx, `UPDATE workspaces SET authorization_epoch = authorization_epoch + 1, updated_at = NOW() WHERE id = $1`, resID)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return uuid.Nil, err
	}
	return resID, nil
}
