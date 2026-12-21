package knowledge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/StephenQiu30/apelles/backend/internal/creation"
)

type ProductionScope = creation.EvidenceScope

var (
	ErrEvidenceDenied      = creation.ErrEvidenceDenied
	ErrEvidenceUnavailable = errors.New("production evidence unavailable")
	ErrEvidenceInvalid     = errors.New("invalid evidence request")
)

type EvidencePin struct {
	SourceID        string `json:"sourceId" binding:"required"`
	SourceVersionID string `json:"sourceVersionId" binding:"required"`
	Locator         string `json:"locator" binding:"required"`
}
type ProductionEvidence struct {
	EvidencePin
	Title   string `json:"title" binding:"required"`
	Kind    string `json:"kind" binding:"required"`
	Excerpt string `json:"excerpt" binding:"required"`
	Current bool   `json:"current" binding:"required"`
}
type EvidenceResult struct {
	State    string               `json:"state" binding:"required" enums:"ready,conflict,no_match,not_ready,failed"`
	Evidence []ProductionEvidence `json:"evidence" binding:"required"`
}
type EvidenceAuthority interface {
	PublishedEvidenceScope(context.Context, string, string, string) (ProductionScope, error)
	AuthorizeEvidence(context.Context, ProductionScope) error
	EvidenceVersions(context.Context, ProductionScope, bool) ([]creation.SourceVersion, error)
	ReadEvidenceSource(context.Context, ProductionScope, string, string) (creation.EvidenceSource, error)
	SetEvidencePurpose(context.Context, ProductionScope, string, string, string, bool) error
	IndexManifest(context.Context) ([]creation.IndexVersion, error)
	IndexSource(context.Context, string, string, string, string) (string, string, error)
}
type ProductionRAG struct {
	authority EvidenceAuthority
	jobs      IndexJobs
	vectors   ProductionVectors
}

func NewProductionRAG(authority EvidenceAuthority, jobs IndexJobs, vectors ProductionVectors) *ProductionRAG {
	return &ProductionRAG{authority: authority, jobs: jobs, vectors: vectors}
}
func scopePurpose(scope ProductionScope) ProductionScope {
	if scope.Purpose == "" {
		scope.Purpose = "production"
	}
	return scope
}
func (r *ProductionRAG) Authorize(ctx context.Context, scope ProductionScope) error {
	scope = scopePurpose(scope)
	if (scope.UserID == "" && !(scope.WorkID != "" && scope.Purpose == "public_browse")) || scope.WorkspaceID == "" || scope.IPID == "" || !slices.Contains([]string{"production", "remix", "public_browse"}, scope.Purpose) {
		return ErrEvidenceDenied
	}
	return r.authority.AuthorizeEvidence(ctx, scope)
}

const chunkRunes = 450
const IndexConfig = "bm25-ngram256-rrf60-v1"

func chunkText(text string) []string {
	runes := []rune(text)
	var chunks []string
	for start := 0; start < len(runes); start += chunkRunes {
		chunks = append(chunks, string(runes[start:min(start+chunkRunes, len(runes))]))
	}
	return chunks
}
func IndexKey(version creation.IndexVersion) string {
	return ConfiguredIndexKey(IndexConfig, version)
}
func ConfiguredIndexKey(config string, version creation.IndexVersion) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{config, version.WorkspaceID, version.IPID, version.SourceID, version.SourceVersionID}, "\x00")))
	return hex.EncodeToString(sum[:])
}

func (r *ProductionRAG) Read(ctx context.Context, scope ProductionScope, pin EvidencePin) (ProductionEvidence, error) {
	scope = scopePurpose(scope)
	if err := r.Authorize(ctx, scope); err != nil {
		return ProductionEvidence{}, err
	}
	n, err := strconv.Atoi(strings.TrimPrefix(pin.Locator, "chunk:"))
	if err != nil || n < 1 || pin.Locator != fmt.Sprintf("chunk:%d", n) || pin.SourceID == "" || pin.SourceVersionID == "" {
		return ProductionEvidence{}, ErrEvidenceInvalid
	}
	src, err := r.authority.ReadEvidenceSource(ctx, scope, pin.SourceID, pin.SourceVersionID)
	if err != nil {
		return ProductionEvidence{}, err
	}
	chunks := chunkText(src.Content)
	if n > len(chunks) {
		return ProductionEvidence{}, ErrEvidenceDenied
	}
	return ProductionEvidence{EvidencePin: pin, Title: src.Title, Kind: src.Kind, Excerpt: chunks[n-1], Current: src.Current}, nil
}

// Search prefilters by exact authorized version keys, then resolves every hit
// against the source of truth. Candidate text never crosses the vector boundary.
func (r *ProductionRAG) Search(ctx context.Context, scope ProductionScope, query string) (EvidenceResult, error) {
	out := EvidenceResult{State: "no_match", Evidence: []ProductionEvidence{}}
	query = strings.TrimSpace(query)
	if query == "" || utf8.RuneCountInString(query) > 1024 {
		return out, ErrEvidenceInvalid
	}
	scope = scopePurpose(scope)
	if err := r.Authorize(ctx, scope); err != nil {
		return out, err
	}
	refs, err := r.authority.EvidenceVersions(ctx, scope, false)
	if err != nil {
		return out, err
	}
	states, err := r.jobs.States(ctx, scope)
	if err != nil {
		return out, err
	}
	keys := []string{}
	byKey := map[string]creation.SourceVersion{}
	for _, src := range refs {
		key := IndexKey(creation.IndexVersion{WorkspaceID: scope.WorkspaceID, IPID: scope.IPID, SourceID: src.SourceID, SourceVersionID: src.SourceVersionID})
		switch states[key] {
		case "ready":
			keys = append(keys, key)
			byKey[key] = src
		case "failed":
			out.State = "failed"
		default:
			if out.State != "failed" {
				out.State = "not_ready"
			}
		}
	}
	if len(keys) == 0 {
		return out, nil
	}
	hits, err := r.vectors.Search(ctx, scope.WorkspaceID, scope.IPID, keys, query)
	if err != nil {
		out.State = "failed"
		return out, ErrEvidenceUnavailable
	}
	for _, hit := range hits {
		src, allowed := byKey[hit.Key]
		if !allowed {
			continue
		}
		item, err := r.Read(ctx, scope, EvidencePin{SourceID: src.SourceID, SourceVersionID: src.SourceVersionID, Locator: hit.Locator})
		if errors.Is(err, ErrEvidenceDenied) {
			continue
		}
		if err != nil {
			return EvidenceResult{}, err
		}
		if !matchesTerms(query, item.Title+" "+item.Excerpt) {
			continue
		}
		out.Evidence = append(out.Evidence, item)
		if len(out.Evidence) == 8 {
			break
		}
	}
	if len(out.Evidence) > 0 {
		out.State = "ready"
		for _, item := range out.Evidence {
			if !item.Current {
				out.State = "conflict"
				break
			}
		}
	}
	return out, nil
}

// Unigram and bigram features work offline for Chinese; word features preserve Latin aliases.
func Terms(text string) []string {
	var terms []string
	var word []rune
	var prev rune
	flush := func() {
		if len(word) > 0 {
			terms = append(terms, string(word))
			word = nil
		}
	}
	for _, c := range strings.ToLower(text) {
		switch {
		case unicode.Is(unicode.Han, c):
			flush()
			if prev != 0 {
				terms = append(terms, string([]rune{prev, c}))
			}
			terms = append(terms, string(c))
			prev = c
		case unicode.IsLetter(c) || unicode.IsDigit(c):
			word = append(word, c)
			prev = 0
		default:
			flush()
			prev = 0
		}
	}
	flush()
	return terms
}
func matchesTerms(query, text string) bool {
	doc := map[string]bool{}
	for _, term := range Terms(text) {
		doc[term] = true
	}
	for _, q := range Terms(query) {
		if doc[q] && (len([]rune(q)) > 1 || utf8.RuneCountInString(query) == 1) {
			return true
		}
	}
	return false
}

func (r *ProductionRAG) PublishedScope(ctx context.Context, work, user, purpose string) (ProductionScope, error) {
	return r.authority.PublishedEvidenceScope(ctx, work, user, purpose)
}
