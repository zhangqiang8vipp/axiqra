package httpapi

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/axiqra/engine/internal/domain"
)

// TestRouterV2HandlersUseBoundedDecoders guards the router_v2.go cleanup: every
// extended-route handler must decode through decodeRequiredJSONBody (or read
// raw bodies through readBoundedRawBody) so malformed bodies return 400 and
// oversized bodies return 413 instead of being truncated or parsed past the
// endpoint ceiling.
func TestRouterV2HandlersUseBoundedDecoders(t *testing.T) {
	src, err := os.ReadFile("router_v2.go")
	if err != nil {
		t.Fatalf("read router_v2.go: %v", err)
	}
	text := string(src)
	forbidden := []string{
		"json.NewDecoder(",
		"io.ReadAll(io.LimitReader(req.Body, 50*1024*1024))",
		"io.ReadAll(io.LimitReader(req.Body, 256*1024))",
		`"io"`,
	}
	for _, needle := range forbidden {
		if strings.Contains(text, needle) {
			t.Errorf("router_v2.go still contains %q", needle)
		}
	}
	if got := strings.Count(text, "decodeRequiredJSONBody("); got != 16 {
		t.Errorf("router_v2.go decodeRequiredJSONBody count = %d, want 16", got)
	}
	if got := strings.Count(text, "readBoundedRawBody("); got != 1 {
		t.Errorf("router_v2.go readBoundedRawBody count = %d, want 1", got)
	}
	for _, want := range []string{
		"decodeRequiredJSONBody(req.Body, patCreateBodyMaxBytes, &in)",
		"decodeRequiredJSONBody(req.Body, spaceACLGrantBodyMaxBytes, &in)",
		"decodeRequiredJSONBody(req.Body, documentProposalBodyMaxBytes, &in)",
		"decodeRequiredJSONBody(req.Body, conflictResolveBodyMaxBytes, &in)",
		"decodeRequiredJSONBody(req.Body, documentRelationBodyMaxBytes, &in)",
		"decodeRequiredJSONBody(req.Body, memoryRememberBodyMaxBytes, &in)",
		"decodeRequiredJSONBody(req.Body, annotationCreateBodyMaxBytes, &in)",
		"decodeRequiredJSONBody(req.Body, verificationCreateBodyMaxBytes, &in)",
		"decodeRequiredJSONBody(req.Body, invitationCreateBodyMaxBytes, &in)",
		"decodeRequiredJSONBody(req.Body, invitationAcceptBodyMaxBytes, &in)",
		"decodeRequiredJSONBody(req.Body, ingestURLBodyMaxBytes, &in)",
		"decodeRequiredJSONBody(req.Body, chatSessionCreateBodyMaxBytes, &in)",
		"readBoundedRawBody(req.Body, obsidianIngestMaxBytes)",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("router_v2.go missing %q", want)
		}
	}
}

func TestRouterV2BodyLimitConstants(t *testing.T) {
	limits := map[string]struct{ got, want int64 }{
		"patCreate":          {patCreateBodyMaxBytes, compactMutationBodyBytes},
		"spaceACLGrant":      {spaceACLGrantBodyMaxBytes, compactMutationBodyBytes},
		"documentProposal":   {documentProposalBodyMaxBytes, 1 << 20},
		"conflictResolve":    {conflictResolveBodyMaxBytes, compactMutationBodyBytes},
		"documentRelation":   {documentRelationBodyMaxBytes, compactMutationBodyBytes},
		"memoryRemember":     {memoryRememberBodyMaxBytes, 1 << 20},
		"annotationCreate":   {annotationCreateBodyMaxBytes, 1 << 20},
		"verificationCreate": {verificationCreateBodyMaxBytes, 1 << 20},
		"invitationCreate":   {invitationCreateBodyMaxBytes, compactMutationBodyBytes},
		"invitationAccept":   {invitationAcceptBodyMaxBytes, compactMutationBodyBytes},
		"ingestURL":          {ingestURLBodyMaxBytes, 1 << 20},
		"obsidianIngest":     {obsidianIngestMaxBytes, 50 << 20},
		"chatSessionCreate":  {chatSessionCreateBodyMaxBytes, 1 << 20},
	}
	for name, tc := range limits {
		if tc.got != tc.want {
			t.Errorf("%s limit = %d, want %d", name, tc.got, tc.want)
		}
	}
}

func TestRouterV2JSONBodyLimitsAtBoundary(t *testing.T) {
	limits := map[string]int64{
		"patCreate":          patCreateBodyMaxBytes,
		"spaceACLGrant":      spaceACLGrantBodyMaxBytes,
		"documentProposal":   documentProposalBodyMaxBytes,
		"conflictResolve":    conflictResolveBodyMaxBytes,
		"documentRelation":   documentRelationBodyMaxBytes,
		"memoryRemember":     memoryRememberBodyMaxBytes,
		"annotationCreate":   annotationCreateBodyMaxBytes,
		"verificationCreate": verificationCreateBodyMaxBytes,
		"invitationCreate":   invitationCreateBodyMaxBytes,
		"invitationAccept":   invitationAcceptBodyMaxBytes,
		"ingestURL":          ingestURLBodyMaxBytes,
		"chatSessionCreate":  chatSessionCreateBodyMaxBytes,
	}
	for name, limit := range limits {
		prefix, suffix := `{"name":"`, `"}`
		pad := int(limit) - len(prefix) - len(suffix)
		exact := prefix + strings.Repeat("a", pad) + suffix
		var ok struct {
			Name string `json:"name"`
		}
		if err := decodeRequiredJSONBody(strings.NewReader(exact), limit, &ok); err != nil {
			t.Errorf("%s: body at exact limit %d bytes rejected: %v", name, limit, err)
		}
		var over struct {
			Name string `json:"name"`
		}
		err := decodeRequiredJSONBody(strings.NewReader(exact+" "), limit, &over)
		var appErr *domain.AppError
		if !errors.As(err, &appErr) || appErr.HTTPStatus != http.StatusRequestEntityTooLarge || appErr.Message != "request body too large" {
			t.Errorf("%s: body over limit %d bytes err = %v, want 413 request body too large", name, limit, err)
		}
		var malformed struct {
			Name string `json:"name"`
		}
		err = decodeRequiredJSONBody(strings.NewReader(`{"name":`), limit, &malformed)
		if !errors.As(err, &appErr) || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != "invalid JSON" {
			t.Errorf("%s: malformed body err = %v, want 400 invalid JSON", name, err)
		}
	}
}

func TestReadBoundedRawBody(t *testing.T) {
	t.Run("under and exact limit", func(t *testing.T) {
		got, err := readBoundedRawBody(strings.NewReader("abc"), 3)
		if err != nil || string(got) != "abc" {
			t.Fatalf("got %q err %v, want abc nil", got, err)
		}
		got, err = readBoundedRawBody(strings.NewReader("ab"), 3)
		if err != nil || string(got) != "ab" {
			t.Fatalf("got %q err %v, want ab nil", got, err)
		}
	})
	t.Run("over limit returns 413 instead of truncating", func(t *testing.T) {
		_, err := readBoundedRawBody(strings.NewReader("abcd"), 3)
		var appErr *domain.AppError
		if !errors.As(err, &appErr) || appErr.HTTPStatus != http.StatusRequestEntityTooLarge || appErr.Message != "request body too large" {
			t.Fatalf("err = %v, want 413 request body too large", err)
		}
	})
	t.Run("nil reader", func(t *testing.T) {
		_, err := readBoundedRawBody(nil, 3)
		var appErr *domain.AppError
		if !errors.As(err, &appErr) || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != "invalid request body" {
			t.Fatalf("err = %v, want 400 invalid request body", err)
		}
	})
	t.Run("broken reader", func(t *testing.T) {
		_, err := readBoundedRawBody(brokenReader{}, 3)
		var appErr *domain.AppError
		if !errors.As(err, &appErr) || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != "invalid request body" {
			t.Fatalf("err = %v, want 400 invalid request body", err)
		}
	})
	t.Run("router max bytes reader surfaces as 413", func(t *testing.T) {
		rec := httptest.NewRecorder()
		capped := http.MaxBytesReader(rec, io.NopCloser(strings.NewReader("abcdefgh")), 2)
		_, err := readBoundedRawBody(capped, 1<<20)
		var appErr *domain.AppError
		if !errors.As(err, &appErr) || appErr.HTTPStatus != http.StatusRequestEntityTooLarge || appErr.Message != "request body too large" {
			t.Fatalf("err = %v, want 413 request body too large", err)
		}
	})
	t.Run("endpoint raw limits at boundary", func(t *testing.T) {
		for name, limit := range map[string]int64{
			"obsidianIngest": obsidianIngestMaxBytes,
		} {
			exact := strings.Repeat("z", int(limit))
			got, err := readBoundedRawBody(strings.NewReader(exact), limit)
			if err != nil || len(got) != int(limit) {
				t.Errorf("%s: exact %d-byte body got len=%d err=%v", name, limit, len(got), err)
			}
			_, err = readBoundedRawBody(strings.NewReader(exact+"z"), limit)
			var appErr *domain.AppError
			if !errors.As(err, &appErr) || appErr.HTTPStatus != http.StatusRequestEntityTooLarge || appErr.Message != "request body too large" {
				t.Errorf("%s: over-limit body err = %v, want 413 request body too large", name, err)
			}
		}
	})
}
