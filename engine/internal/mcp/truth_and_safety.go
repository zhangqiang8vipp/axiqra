package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/axiqra/engine/internal/domain"
	"github.com/axiqra/engine/internal/memory"
	"github.com/axiqra/engine/internal/rag"
)

// SanitizeFinding describes a detected secret or sensitive pattern prior to public publishing.
type SanitizeFinding struct {
	Kind        string `json:"kind"`
	Sample      string `json:"sample_masked"`
	Count       int    `json:"count"`
	Replacement string `json:"replacement"`
}

type sanitizeRule struct {
	kind        string
	re          *regexp.Regexp
	replacement string
}

var sanitizeRules = []sanitizeRule{
	{
		kind:        "private_key_block",
		re:          regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----`),
		replacement: "[REDACTED_PRIVATE_KEY]",
	},
	{
		kind:        "api_secret_token",
		re:          regexp.MustCompile(`\b(sk-proj-[A-Za-z0-9_-]{20,}|sk-[A-Za-z0-9_-]{20,}|aq_pat_[A-Za-z0-9]{16,}|ghp_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|AKIA[0-9A-Z]{16})\b`),
		replacement: "[REDACTED_API_KEY]",
	},
	{
		kind:        "database_dsn_with_password",
		re:          regexp.MustCompile(`(postgres(?:ql)?|mysql|redis|mongodb(?:\+srv)?):\/\/[^:\s/]+:[^@\s/]+@[^\s)"']+`),
		replacement: "$1://[REDACTED_CREDENTIALS]@[REDACTED_HOST]",
	},
	{
		kind:        "bearer_token",
		re:          regexp.MustCompile(`(?i)Bearer\s+[A-Za-z0-9._-]{24,}`),
		replacement: "Bearer [REDACTED_TOKEN]",
	},
	{
		kind:        "private_ipv4",
		re:          regexp.MustCompile(`\b(10\.\d{1,3}\.\d{1,3}\.\d{1,3}|192\.168\.\d{1,3}\.\d{1,3}|172\.(?:1[6-9]|2\d|3[0-1])\.\d{1,3}\.\d{1,3})\b`),
		replacement: "[REDACTED_INTERNAL_IP]",
	},
}

func maskSample(s string) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= 10 {
		return "***"
	}
	return string(r[:4]) + "…" + string(r[len(r)-4:])
}

// SanitizeMarkdown scans markdown for secrets/private IPs and returns both the redacted text and an audit receipt.
func SanitizeMarkdown(markdown string) (string, []SanitizeFinding) {
	redacted := markdown
	findings := make([]SanitizeFinding, 0)
	for _, rule := range sanitizeRules {
		matches := rule.re.FindAllString(redacted, -1)
		if len(matches) == 0 {
			continue
		}
		findings = append(findings, SanitizeFinding{
			Kind:        rule.kind,
			Sample:      maskSample(matches[0]),
			Count:       len(matches),
			Replacement: rule.replacement,
		})
		redacted = rule.re.ReplaceAllString(redacted, rule.replacement)
	}
	return redacted, findings
}

func (s *Server) handleCheckContradictions(ctx context.Context, pc *domain.PrincipalContext, raw json.RawMessage) (any, error) {
	var in struct {
		Statement string `json:"statement"`
		SpaceID   string `json:"space_id"`
		TopK      *int   `json:"top_k"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, err
	}
	stmt := strings.TrimSpace(in.Statement)
	if stmt == "" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "statement is required", nil)
	}
	topK, topKErr := parseMCPBound("top_k", in.TopK, 5, 8)
	if topKErr != nil {
		return nil, topKErr
	}
	var spaceIDs []uuid.UUID
	if strings.TrimSpace(in.SpaceID) != "" {
		sp, err := s.resolveSpaceByAnyID(ctx, pc, in.SpaceID)
		if err != nil {
			return nil, err
		}
		spaceIDs = []uuid.UUID{sp.ID}
	}

	evidence := make([]map[string]any, 0)
	if s.ragSvc != nil {
		if res, err := s.ragSvc.Search(ctx, pc, rag.SearchRequest{Query: stmt, SpaceIDs: spaceIDs, TopK: topK}); err == nil {
			for _, h := range res.Hits {
				evidence = append(evidence, map[string]any{
					"type":        "document",
					"document_id": h.DocumentID,
					"title":       h.Title,
					"lines":       fmt.Sprintf("%d-%d", h.StartLine, h.EndLine),
					"excerpt":     truncateRunes(h.Snippet, 320),
					"score":       h.Score,
				})
			}
		}
	}
	if s.memSvc != nil {
		if mems, err := s.memSvc.Recall(ctx, pc, memory.RecallInput{Query: stmt, Limit: 4}); err == nil {
			for _, m := range mems {
				b, _ := json.Marshal(m.Content)
				evidence = append(evidence, map[string]any{
					"type":    "memory",
					"key":     m.CanonicalKey,
					"excerpt": truncateRunes(string(b), 220),
				})
			}
		}
	}
	if len(evidence) == 0 {
		return map[string]any{
			"consistent":     true,
			"checked_items":  0,
			"contradictions": []any{},
			"note":           "No overlapping existing knowledge found.",
		}, nil
	}

	// If LLM is configured, perform semantic contradiction judgment
	if s.llmBaseURL != "" && s.llmAPIKey != "" {
		verdict, err := s.judgeContradictionsWithLLM(ctx, stmt, evidence)
		if err == nil {
			verdict["checked_items"] = len(evidence)
			return verdict, nil
		}
	}

	return map[string]any{
		"consistent":     true,
		"checked_items":  len(evidence),
		"contradictions": []any{},
		"related_items":  evidence,
		"note":           "LLM judge unavailable; returned top semantically overlapping items for manual review.",
	}, nil
}

func (s *Server) judgeContradictionsWithLLM(ctx context.Context, statement string, evidence []map[string]any) (map[string]any, error) {
	evJSON, _ := json.Marshal(evidence)
	model := s.llmModel
	if model == "" {
		model = "gpt-4o-mini"
	}
	reqBody := map[string]any{
		"model":       model,
		"temperature": 0,
		"response_format": map[string]any{
			"type": "json_object",
		},
		"messages": []map[string]string{
			{
				"role": "system",
				"content": `You are a strict Knowledge Base Contradiction Arbiter. Compare the NEW STATEMENT against the EXISTING KNOWLEDGE items.
Only flag REAL factual, architectural, policy, or decision contradictions (ignore minor wording differences or unrelated topics).
Respond ONLY with valid JSON:
{"consistent": boolean, "contradictions": [{"existing_title": string, "document_id": string, "existing_excerpt": string, "conflict_reason": string, "suggested_resolution": string}]}`,
			},
			{
				"role":    "user",
				"content": fmt.Sprintf("NEW STATEMENT:\n%s\n\nEXISTING KNOWLEDGE:\n%s", statement, string(evJSON)),
			},
		},
	}
	b, _ := json.Marshal(reqBody)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(s.llmBaseURL, "/")+"/chat/completions", bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Authorization", "Bearer "+s.llmAPIKey)
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := mcpLLMHTTPClient.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("llm status %d: %s", resp.StatusCode, string(raw))
	}
	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || len(parsed.Choices) == 0 {
		return nil, fmt.Errorf("invalid llm response")
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(parsed.Choices[0].Message.Content), &out); err != nil {
		return nil, err
	}
	return out, nil
}
