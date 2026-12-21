package agent_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	memoryhttp "github.com/StephenQiu30/apelles/backend/internal/agent/adapter/http/memory"
	memorypg "github.com/StephenQiu30/apelles/backend/internal/agent/adapter/postgres/memory"
	memoryapp "github.com/StephenQiu30/apelles/backend/internal/agent/application/memory"
	dom "github.com/StephenQiu30/apelles/backend/internal/agent/domain/memory"
	"github.com/gin-gonic/gin"
)

func TestMemoryServiceIsolationRevocationAndCheckpoints(t *testing.T) {
	ctx := t.Context()
	svc := memoryapp.NewService(memorypg.NewStore(nil))

	expired := time.Now().UTC().Add(-time.Hour)
	if _, err := svc.Save(ctx, dom.SaveInput{
		WorkspaceID: "ws-1",
		UserID:      "u-1",
		Scope:       dom.ScopeUser,
		Kind:        dom.KindFact,
		Summary:     "过期的旧记忆",
		ExpiresAt:   &expired,
	}); err != nil {
		t.Fatal(err)
	}
	memA, err := svc.Save(ctx, dom.SaveInput{
		WorkspaceID: "ws-1",
		UserID:      "u-1",
		Scope:       dom.ScopeUser,
		Kind:        dom.KindPreference,
		Summary:     "偏好中文简洁回复",
		Tags:        []string{"style"},
		Importance:  5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Save(ctx, dom.SaveInput{
		WorkspaceID: "ws-1",
		UserID:      "u-2",
		Scope:       dom.ScopeWorkspace,
		Kind:        dom.KindDecision,
		Summary:     "读书会改到周五",
		SourceRefs:  []dom.SourceRef{{SourceID: "doc-b", VersionID: "v2"}},
		Importance:  4,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Save(ctx, dom.SaveInput{
		WorkspaceID: "ws-2",
		UserID:      "u-1",
		Scope:       dom.ScopeUser,
		Kind:        dom.KindFact,
		Summary:     "空间二周日活动",
		Importance:  5,
	}); err != nil {
		t.Fatal(err)
	}

	recalled, err := svc.Recall(ctx, dom.RecallInput{
		WorkspaceID:      "ws-1",
		UserID:           "u-1",
		IncludeWorkspace: true,
	})
	if err != nil || len(recalled) != 2 {
		t.Fatalf("expected 2 active memories in ws-1, got %d (err=%v)", len(recalled), err)
	}

	// Revoking source doc-b/v2 immediately hides dependent workspace memory.
	revokedCount, err := svc.RevokeBySource(ctx, "ws-1", dom.SourceRef{SourceID: "doc-b", VersionID: "v2"})
	if err != nil || revokedCount != 1 {
		t.Fatalf("expected 1 revoked memory, got %d (err=%v)", revokedCount, err)
	}
	recalled, err = svc.Recall(ctx, dom.RecallInput{
		WorkspaceID:      "ws-1",
		UserID:           "u-1",
		Query:            "读书会",
		IncludeWorkspace: true,
	})
	if err != nil || len(recalled) != 0 {
		t.Fatalf("expected revoked memory excluded, got %+v (err=%v)", recalled, err)
	}

	if err := svc.Forget(ctx, "ws-1", "u-1", memA.ID); err != nil {
		t.Fatalf("forget memory: %v", err)
	}

	// Short-term turns and checkpoints with revocation filtering.
	if _, err := svc.AppendTurn(ctx, dom.ShortTermTurn{
		SessionID:   "sess-1",
		WorkspaceID: "ws-1",
		UserID:      "u-1",
		Role:        "user",
		Content:     "本周读书会哪天？",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AppendTurn(ctx, dom.ShortTermTurn{
		SessionID:   "sess-1",
		WorkspaceID: "ws-1",
		UserID:      "u-1",
		Role:        "assistant",
		Content:     "改到周五了。",
		SourceRefs:  []dom.SourceRef{{SourceID: "doc-b", VersionID: "v2"}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveCheckpoint(ctx, dom.SessionCheckpoint{
		SessionID:       "sess-1",
		WorkspaceID:     "ws-1",
		UserID:          "u-1",
		Summary:         "已依据 doc-b v2 确认周五",
		ActiveSkills:    []string{"citation-audit"},
		EvidenceRefs:    []dom.SourceRef{{SourceID: "doc-b", VersionID: "v2"}},
		CoveredMessages: 2,
		TokenEstimate:   25,
	}); err != nil {
		t.Fatal(err)
	}

	fullCtx, err := svc.GetShortTermContext(ctx, "ws-1", "u-1", "sess-1", 10, nil)
	if err != nil || fullCtx.Checkpoint == nil || len(fullCtx.Turns) != 2 {
		t.Fatalf("expected full short-term context, got %+v (err=%v)", fullCtx, err)
	}

	filteredCtx, err := svc.GetShortTermContext(ctx, "ws-1", "u-1", "sess-1", 10, []dom.SourceRef{{SourceID: "doc-b", VersionID: "v2"}})
	if err != nil || filteredCtx.Checkpoint != nil || len(filteredCtx.Turns) != 1 {
		t.Fatalf("expected revoked checkpoint & assistant turn filtered out, got %+v (err=%v)", filteredCtx, err)
	}
}

func TestMemoryInternalHTTPRoutesRequireServiceToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	svc := memoryapp.NewService(memorypg.NewStore(nil))
	memoryhttp.Register(router, svc, "internal-secret")

	// Missing token -> 401
	unauth := httptest.NewRecorder()
	router.ServeHTTP(unauth, httptest.NewRequest(http.MethodPost, "/internal/agent/memories", bytes.NewBufferString(`{}`)))
	if unauth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", unauth.Code)
	}

	// Authorized save + recall
	payload := `{"workspaceId":"ws-1","userId":"u-1","kind":"preference","summary":"使用结构化列表"}`
	req := httptest.NewRequest(http.MethodPost, "/internal/agent/memories", bytes.NewBufferString(payload))
	req.Header.Set("Authorization", "Bearer internal-secret")
	req.Header.Set("Content-Type", "application/json")
	createResp := httptest.NewRecorder()
	router.ServeHTTP(createResp, req)
	if createResp.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", createResp.Code, createResp.Body.String())
	}

	recallReq := httptest.NewRequest(http.MethodPost, "/internal/agent/memories/recall", bytes.NewBufferString(`{"workspaceId":"ws-1","userId":"u-1","query":"列表"}`))
	recallReq.Header.Set("Authorization", "Bearer internal-secret")
	recallReq.Header.Set("Content-Type", "application/json")
	recallResp := httptest.NewRecorder()
	router.ServeHTTP(recallResp, recallReq)
	if recallResp.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", recallResp.Code, recallResp.Body.String())
	}
	var out struct {
		Memories []dom.Record `json:"memories"`
	}
	if err := json.NewDecoder(recallResp.Body).Decode(&out); err != nil || len(out.Memories) != 1 {
		t.Fatalf("unexpected recall output: %+v (err=%v)", out, err)
	}
}
