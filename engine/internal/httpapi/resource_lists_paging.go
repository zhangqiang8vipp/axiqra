package httpapi

import (
	"encoding/base64"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/axiqra/engine/internal/auth"
	"github.com/axiqra/engine/internal/domain"
)

const timeIDCursorMaxBytes = 256

type timeIDCursor struct {
	at time.Time
	id uuid.UUID
}

func encodeTimeIDCursor(c timeIDCursor) string {
	raw := "v1|" + strconv.FormatInt(c.at.UTC().UnixNano(), 10) + "|" + c.id.String()
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func decodeTimeIDCursor(raw string) (timeIDCursor, bool) {
	var out timeIDCursor
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > timeIDCursorMaxBytes {
		return out, false
	}
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return out, false
	}
	rest, ok := strings.CutPrefix(string(b), "v1|")
	if !ok {
		return out, false
	}
	nanoPart, idPart, ok := strings.Cut(rest, "|")
	if !ok || nanoPart == "" || idPart == "" || strings.Contains(idPart, "|") {
		return out, false
	}
	nano, err := strconv.ParseInt(nanoPart, 10, 64)
	if err != nil || nano < 0 {
		return out, false
	}
	id, err := uuid.Parse(idPart)
	if err != nil || id == uuid.Nil {
		return out, false
	}
	out.at = time.Unix(0, nano).UTC()
	out.id = id
	return out, true
}

func parseTimeIDListQuery(q url.Values, def, max int) (int, *timeIDCursor, error) {
	limit, err := parseBoundedLimit(q.Get("limit"), def, max)
	if err != nil {
		return 0, nil, err
	}
	if raw := strings.TrimSpace(q.Get("cursor")); raw != "" {
		c, ok := decodeTimeIDCursor(raw)
		if !ok {
			return 0, nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid cursor", nil)
		}
		return limit, &c, nil
	}
	return limit, nil, nil
}

func keysetListResponse(key string, items any, total int64, hasMore bool, nextCursor string) map[string]any {
	if !hasMore || nextCursor == "" {
		nextCursor = ""
	}
	return map[string]any{
		key:           items,
		"total":       total,
		"has_more":    hasMore,
		"next_cursor": nextCursor,
	}
}

func (r *Router) listPATs(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	limit, cursor, err := parseTimeIDListQuery(req.URL.Query(), auth.PATListDefaultLimit, auth.PATListMaxLimit)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	if r.svc.Auth == nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil))
		return
	}
	opts := auth.PATListOptions{Limit: limit}
	if cursor != nil {
		opts.BeforeAt = cursor.at
		opts.BeforeID = cursor.id
	}
	page, err := r.svc.Auth.ListPATsPage(req.Context(), pc, opts)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	nextCursor := ""
	if page.HasMore && len(page.PATs) > 0 {
		last := page.PATs[len(page.PATs)-1]
		nextCursor = encodeTimeIDCursor(timeIDCursor{at: last.CreatedAt, id: last.ID})
	}
	domain.WriteJSON(w, http.StatusOK, keysetListResponse("pats", page.PATs, page.Total, page.HasMore, nextCursor))
}
