package doc

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/axiqra/engine/internal/domain"
)

// Annotation represents a quote-anchored discussion note on a knowledge document.
type Annotation struct {
	ID                uuid.UUID   `json:"id"`
	DocumentID        uuid.UUID   `json:"document_id"`
	ParentID          *uuid.UUID  `json:"parent_id,omitempty"`
	HeadingPath       string      `json:"heading_path"`
	QuoteExact        string      `json:"quote_exact"`
	QuotePrefix       string      `json:"quote_prefix"`
	QuoteSuffix       string      `json:"quote_suffix"`
	LineHint          int         `json:"line_hint"`
	BodyMarkdown      string      `json:"body_markdown"`
	Mentions          []uuid.UUID `json:"mentions"`
	Status            string      `json:"status"` // open | resolved | orphaned
	AuthorPrincipalID uuid.UUID   `json:"author_principal_id"`
	CreatedAt         time.Time   `json:"created_at"`
}

// VerificationRecord tracks knowledge freshness verification windows.
type VerificationRecord struct {
	DocumentID         uuid.UUID `json:"document_id"`
	VerifyIntervalDays int       `json:"verify_interval_days"`
	VerifiedBy         uuid.UUID `json:"verified_by"`
	VerifiedAt         time.Time `json:"verified_at"`
	VerifiedUntil      time.Time `json:"verified_until"`
	Notes              string    `json:"notes"`
}

// AddAnnotation creates a quote-anchored annotation on a readable document.
func (s *Service) AddAnnotation(ctx context.Context, pc *domain.PrincipalContext, in Annotation) (*Annotation, error) {
	d, err := s.Get(ctx, pc, in.DocumentID)
	if err != nil {
		return nil, err
	}
	if _, err := s.authSvc.AuthorizeSpace(ctx, pc, d.SpaceID, "commenter"); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.BodyMarkdown) == "" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "annotation body is required", nil)
	}
	in.ID = domain.NewID()
	in.Status = "open"
	in.AuthorPrincipalID = pc.ActorID
	if in.Mentions == nil {
		in.Mentions = []uuid.UUID{}
	}
	err = s.pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			INSERT INTO document_annotations (
				id, tenant_id, document_id, parent_id, heading_path, quote_exact, quote_prefix, quote_suffix,
				line_hint, body_markdown, mentions, status, author_principal_id
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, 'open', $12)
			RETURNING created_at
		`, in.ID, pc.TenantID, in.DocumentID, in.ParentID, in.HeadingPath, in.QuoteExact, in.QuotePrefix, in.QuoteSuffix,
			in.LineHint, in.BodyMarkdown, in.Mentions, in.AuthorPrincipalID).Scan(&in.CreatedAt)
	})
	return &in, err
}

// ReanchorAnnotations checks open annotations against current document Markdown;
// marks annotations whose quote_exact disappeared as 'orphaned' without losing history.
func (s *Service) ReanchorAnnotations(ctx context.Context, pc *domain.PrincipalContext, docID uuid.UUID) (anchored int, orphaned int, err error) {
	d, err := s.Get(ctx, pc, docID)
	if err != nil {
		return 0, 0, err
	}
	err = s.pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, quote_exact FROM document_annotations WHERE document_id = $1 AND status = 'open'
		`, docID)
		if err != nil {
			return err
		}
		type item struct {
			id    uuid.UUID
			quote string
		}
		var list []item
		for rows.Next() {
			var it item
			if rows.Scan(&it.id, &it.quote) == nil {
				list = append(list, it)
			}
		}
		rows.Close()
		for _, it := range list {
			if it.quote == "" || strings.Contains(d.ContentMarkdown, it.quote) {
				anchored++
			} else {
				_, _ = tx.Exec(ctx, `UPDATE document_annotations SET status = 'orphaned', updated_at = NOW() WHERE id = $1`, it.id)
				orphaned++
			}
		}
		return nil
	})
	return anchored, orphaned, err
}

// VerifyDocument records or refreshes knowledge freshness verification.
func (s *Service) VerifyDocument(ctx context.Context, pc *domain.PrincipalContext, docID uuid.UUID, intervalDays int, notes string) (*VerificationRecord, error) {
	d, err := s.Get(ctx, pc, docID)
	if err != nil {
		return nil, err
	}
	if _, err := s.authSvc.AuthorizeSpace(ctx, pc, d.SpaceID, "editor"); err != nil {
		return nil, err
	}
	if intervalDays <= 0 {
		intervalDays = 90
	}
	now := time.Now().UTC()
	until := now.Add(time.Duration(intervalDays) * 24 * time.Hour)
	rec := &VerificationRecord{
		DocumentID:         docID,
		VerifyIntervalDays: intervalDays,
		VerifiedBy:         pc.EffectiveUserID(),
		VerifiedAt:         now,
		VerifiedUntil:      until,
		Notes:              notes,
	}
	err = s.pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO verification_records (id, tenant_id, document_id, verify_interval_days, verified_by, verified_at, verified_until, notes)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
			ON CONFLICT (document_id) DO UPDATE
			SET verify_interval_days = EXCLUDED.verify_interval_days,
			    verified_by = EXCLUDED.verified_by,
			    verified_at = EXCLUDED.verified_at,
			    verified_until = EXCLUDED.verified_until,
			    notes = EXCLUDED.notes
		`, domain.NewID(), pc.TenantID, docID, intervalDays, rec.VerifiedBy, now, until, notes)
		return err
	})
	return rec, err
}

// ListStaleDocuments returns documents whose verification window has expired.
func (s *Service) ListStaleDocuments(ctx context.Context, pc *domain.PrincipalContext) ([]VerificationRecord, error) {
	var out []VerificationRecord
	err := s.pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT document_id, verify_interval_days, verified_by, verified_at, verified_until, notes
			FROM verification_records
			WHERE verified_until < NOW()
			ORDER BY verified_until ASC
			LIMIT 50
		`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r VerificationRecord
			if rows.Scan(&r.DocumentID, &r.VerifyIntervalDays, &r.VerifiedBy, &r.VerifiedAt, &r.VerifiedUntil, &r.Notes) == nil {
				out = append(out, r)
			}
		}
		return rows.Err()
	})
	return out, err
}
