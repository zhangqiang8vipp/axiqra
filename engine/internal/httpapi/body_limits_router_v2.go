package httpapi

// Per-endpoint request body ceilings for the extended routes registered in
// router_v2.go, migrated from unbounded json.NewDecoder(req.Body).Decode and
// io.ReadAll(io.LimitReader(...)) calls to decodeRequiredJSONBody /
// readBoundedRawBody. Values mirror the router-level mutation limit middleware
// (compactMutationBodyBytes = 64 KiB for metadata-only writes, 1 MiB default
// for content-bearing writes), except where the route is exempt from that
// middleware (POST /ingest/obsidian).
const (
	patCreateBodyMaxBytes          = compactMutationBodyBytes // POST /pats
	spaceACLGrantBodyMaxBytes      = compactMutationBodyBytes // POST /spaces/{id}/acl
	documentProposalBodyMaxBytes   = 1 << 20                  // POST /documents/{id}/proposals
	conflictResolveBodyMaxBytes    = compactMutationBodyBytes // POST /conflicts/{id}/resolve
	documentRelationBodyMaxBytes   = compactMutationBodyBytes // POST /documents/{id}/relations
	memoryRememberBodyMaxBytes     = 1 << 20                  // POST /memories
	annotationCreateBodyMaxBytes   = 1 << 20                  // POST /annotations
	verificationCreateBodyMaxBytes = 1 << 20                  // POST /verifications
	invitationCreateBodyMaxBytes   = compactMutationBodyBytes // POST /invitations
	invitationAcceptBodyMaxBytes   = compactMutationBodyBytes // POST /invitations/accept
	ingestURLBodyMaxBytes          = 1 << 20                  // POST /ingest/url
	obsidianIngestMaxBytes         = 50 << 20                 // POST /ingest/obsidian (exempt, raw ZIP)
	chatSessionCreateBodyMaxBytes  = 1 << 20                  // POST /chat/sessions
)
