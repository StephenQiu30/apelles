package agent_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	pg "github.com/StephenQiu30/apelles/backend/internal/agent/adapter/postgres/agent"
	ug "github.com/StephenQiu30/apelles/backend/internal/agent/adapter/postgres/usage"
	provider "github.com/StephenQiu30/apelles/backend/internal/agent/adapter/provider"
	app "github.com/StephenQiu30/apelles/backend/internal/agent/application/agent"
	k "github.com/StephenQiu30/apelles/backend/internal/agent/application/knowledge"
	usage "github.com/StephenQiu30/apelles/backend/internal/agent/application/usage"
	md "github.com/StephenQiu30/apelles/backend/internal/agent/domain/provider"
	ud "github.com/StephenQiu30/apelles/backend/internal/agent/domain/usage"
)

type localQuestionModel struct {
	mu             sync.Mutex
	requests       []string
	beforeResponse func()
}

func (m *localQuestionModel) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	m.mu.Lock()
	m.requests = append(m.requests, string(body))
	ordinal := len(m.requests)
	hook := m.beforeResponse
	m.mu.Unlock()
	if hook != nil {
		hook()
	}
	var req struct {
		Tools    []md.ToolDefinition
		Messages []md.ModelMessage
	}
	json.Unmarshal(body, &req)
	if len(req.Tools) != 2 || len(req.Messages) == 0 {
		http.Error(w, "missing tools", 400)
		return
	}
	if req.Messages[0].Role != "system" || !strings.Contains(req.Messages[0].Content, "claims") {
		http.Error(w, "missing citation instructions", 400)
		return
	}
	var question string
	for _, message := range req.Messages {
		if message.Role == "user" {
			question = message.Content
		}
	}
	last := req.Messages[len(req.Messages)-1]
	answer := map[string]any{"role": "assistant", "content": `{"claims":[]}`}
	name := ""
	args := map[string]string{}
	if last.Role == "user" {
		name = "search"
		parts := strings.Split(question, "本次问题：")
		args["query"] = parts[len(parts)-1]
	} else {
		var res struct {
			References   []string
			Ref, Excerpt string
		}
		json.Unmarshal([]byte(last.Content), &res)
		switch {
		case len(res.References) > 0:
			name = "read"
			args["ref"] = res.References[0]
		case res.Excerpt != "":
			ref := res.Ref
			if strings.Contains(question, "虚构引用") {
				ref = "unread"
			}
			claims, _ := json.Marshal(map[string]any{"claims": []map[string]string{{"text": res.Excerpt, "quote": res.Excerpt, "ref": ref}}})
			answer["content"] = string(claims)
		}
	}
	reason := "stop"
	if name != "" {
		reason = "tool_calls"
		raw, _ := json.Marshal(args)
		answer["content"] = nil
		answer["tool_calls"] = []md.ToolCall{{ID: fmt.Sprintf("call%d", ordinal), Type: "function", Function: md.CalledFunction{Name: name, Arguments: string(raw)}}}
	}
	out := map[string]any{"id": fmt.Sprintf("loopback-%d", ordinal), "choices": []any{map[string]any{"message": answer, "finish_reason": reason}}}
	if !strings.Contains(question, "未知费用") {
		out["usage"] = map[string]int{"prompt_tokens": 70, "completion_tokens": 20}
	}
	json.NewEncoder(w).Encode(out)
}
func questionSetup(t *testing.T, f *ragFixture) (*app.Questions, *usage.Service, *localQuestionModel) {
	t.Helper()
	m := &localQuestionModel{}
	srv := httptest.NewServer(http.HandlerFunc(m.serve))
	t.Cleanup(srv.Close)
	model := provider.NewClientWithOptions(provider.ClientOptions{Endpoints: map[string]provider.Endpoint{"deepseek": {BaseURL: srv.URL, APIKey: "isolated-model"}}})
	budget := usage.NewServiceWithStore(ug.NewStore(f.pool))
	rate, day := 100, 1000
	if _, err := budget.UpdateConfig(t.Context(), ud.BudgetConfigUpdate{UserPerMinute: &rate, UserDailyQuestions: &day, UserDailyCents: &day}); err != nil {
		t.Fatal(err)
	}
	return app.NewQuestions(t.Context(), pg.NewQuestions(f.pool), f.rag, newTestKnowledgeRunner(t), model, budget, "deepseek", "deepseek-chat"), budget, m
}
func awaitQuestion(t *testing.T, q *app.Questions, s k.ProductionScope, id string) app.QuestionView {
	t.Helper()
	deadline := time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		v, err := q.View(t.Context(), s, id)
		if err != nil {
			t.Fatal(err)
		}
		if v.State != "running" {
			return v
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("question did not finish")
	return app.QuestionView{}
}
func ask(ctx context.Context, q *app.Questions, s k.ProductionScope, key, question, previous string) (app.QuestionSummary, error) {
	return q.Start(ctx, s, app.QuestionRequest{Question: question, RequestKey: key, PreviousID: previous, WorkID: s.WorkID})
}
func TestKnowledgeAnswerEvals(t *testing.T) {
	f := ragSetup(t, false)
	f.sync()
	q, _, m := questionSetup(t, f)
	raw, err := os.ReadFile("testdata/knowledge_questions.json")
	if err != nil {
		t.Fatal(err)
	}
	var samples []struct {
		Question, State, Version, Quote string
		Calls                           int
	}
	if err = json.Unmarshal(raw, &samples); err != nil {
		t.Fatal(err)
	}
	for i, s := range samples {
		id, err := ask(t.Context(), q, f.scope, fmt.Sprint(i), s.Question, "")
		if err != nil {
			t.Fatal(err)
		}
		row := awaitQuestion(t, q, f.scope, id.ID)
		if row.State != s.State || len(row.Attempts) != s.Calls {
			t.Fatalf("sample %s: %+v", s.Question, row)
		}
		if s.Version != "" && (len(row.Claims) != 1 || row.Claims[0].Citation.SourceVersionID != s.Version || !strings.Contains(row.Claims[0].Quote, s.Quote)) {
			t.Fatal(row)
		}
		if s.Version == "" && len(row.Claims) != 0 {
			t.Fatal(row)
		}
		for _, a := range row.Attempts {
			if a.State != "known" || a.Input != 70 || a.Output != 20 || a.Cost != 2 || a.RequestID == "" {
				t.Fatal(a)
			}
		}
		t.Logf("sample %s state=%s version=%s calls=%d input=%d output=%d cents=%d", s.Question, row.State, s.Version, len(row.Attempts), s.Calls*70, s.Calls*20, s.Calls*2)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if strings.Contains(strings.Join(m.requests, "\n"), "INTERNAL_MARKER") {
		t.Fatal("unrelated evidence reached model")
	}
}
func TestKnowledgeAnswerRevisionWithdrawal(t *testing.T) {
	f := ragSetup(t, false)
	f.sync()
	q, _, m := questionSetup(t, f)
	scope := f.scope
	scope.UserID = "guest"
	run := func(key, prev string) app.QuestionView {
		t.Helper()
		r, err := ask(t.Context(), q, scope, key, "阿澜", prev)
		if err != nil {
			t.Fatal(err)
		}
		return awaitQuestion(t, q, scope, r.ID)
	}
	old := run("v1", "")
	if old.State != "answered" {
		t.Fatal(old)
	}
	f.canon("character", "character-2", "阿澜", "阿澜现在名为新月。")
	f.sync()
	next := run("v2", old.ID)
	if len(next.Claims) != 1 || next.Claims[0].Citation.SourceVersionID != "character-2" {
		t.Fatal(next)
	}
	f.grant("character", "character-1", "production", false)
	oldView, err := q.View(t.Context(), scope, old.ID)
	if err != nil || oldView.State != "restricted" || len(oldView.Claims) != 0 || len(oldView.References) != 1 {
		t.Fatalf("history: %+v %v", oldView, err)
	}
	m.mu.Lock()
	m.requests = nil
	m.mu.Unlock()
	follow := run("follow", old.ID)
	if len(follow.Claims) != 1 || follow.Claims[0].Citation.SourceVersionID != "character-2" {
		t.Fatal(follow)
	}
	m.mu.Lock()
	leaked := strings.Contains(strings.Join(m.requests, "\n"), "澜舟")
	m.mu.Unlock()
	if leaked {
		t.Fatal("withdrawn text in follow-up")
	}
	f.exec("DELETE FROM studio_ip_members WHERE user_id='guest'")
	if _, err := q.View(t.Context(), scope, next.ID); !errors.Is(err, k.ErrEvidenceDenied) {
		t.Fatal(err)
	}
}
func TestKnowledgeRunPersistence(t *testing.T) {
	f := ragSetup(t, false)
	f.sync()
	q, _, _ := questionSetup(t, f)
	var wg sync.WaitGroup
	ids := make(chan string, 6)
	for range 6 {
		wg.Go(func() {
			r, err := ask(t.Context(), q, f.scope, "same", "阿澜", "")
			if err != nil {
				t.Error(err)
				return
			}
			ids <- r.ID
		})
	}
	wg.Wait()
	close(ids)
	var id string
	for v := range ids {
		if id != "" && id != v {
			t.Fatal("duplicated run")
		}
		id = v
	}
	if id == "" {
		t.Fatal("missing id")
	}
	if _, err := ask(t.Context(), q, f.scope, "same", "不同的问题", ""); !errors.Is(err, app.ErrQuestionConflict) {
		t.Fatal(err)
	}
	foreign := f.scope
	foreign.WorkspaceID = "elsewhere"
	if _, err := ask(t.Context(), q, foreign, "foreign", "阿澜", ""); !errors.Is(err, k.ErrEvidenceDenied) {
		t.Fatal(err)
	}
	if v := awaitQuestion(t, q, f.scope, id); len(v.Attempts) != 3 {
		t.Fatal(v)
	}
	var count int
	f.pool.QueryRow(t.Context(), "SELECT count(*) FROM knowledge_question_runs").Scan(&count)
	if count != 1 {
		t.Fatal(count)
	}
}
func TestKnowledgeAnswerIndexAndAccessFailure(t *testing.T) {
	f := ragSetup(t, false)
	q, _, _ := questionSetup(t, f)
	first, err := ask(t.Context(), q, f.scope, "pending", "阿澜", "")
	if err != nil {
		t.Fatal(err)
	}
	if v := awaitQuestion(t, q, f.scope, first.ID); v.State != "index_pending" {
		t.Fatal(v)
	}
	f.sync()
	f.vec.down = true
	second, err := ask(t.Context(), q, f.scope, "down", "阿澜", "")
	if err != nil {
		t.Fatal(err)
	}
	if v := awaitQuestion(t, q, f.scope, second.ID); v.State != "index_failed" {
		t.Fatal(v)
	}
}

func TestKnowledgeQuestionSettlement(t *testing.T) {
	f := ragSetup(t, false)
	f.sync()
	q, budget, m := questionSetup(t, f)
	unknown, err := ask(t.Context(), q, f.scope, "unknown", "未知费用", "")
	if err != nil {
		t.Fatal(err)
	}
	v := awaitQuestion(t, q, f.scope, unknown.ID)
	if v.State != "usage_pending" || len(v.Attempts) != 1 || v.Attempts[0].RequestID != "loopback-1" {
		t.Fatal(v)
	}
	recs := budget.ListReconciliations(t.Context())
	if len(recs) != 1 || recs[0].ReservationID != ud.KnowledgeReservationPrefix+v.ID || recs[0].UnknownCents <= 0 {
		t.Fatal(recs)
	}
	if _, err := budget.ResolveReconciliation(t.Context(), recs[0].ID, 3, "loopback receipt"); err != nil {
		t.Fatal(err)
	}
	if _, err := budget.ResolveReconciliation(t.Context(), recs[0].ID, 3, "duplicate"); !errors.Is(err, ud.ErrReconciliationResolved) {
		t.Fatal(err)
	}
	after, err := q.View(t.Context(), f.scope, v.ID)
	if err != nil || after.State != "usage_reconciled" || after.Attempts[0].Cost != 3 || after.Attempts[0].State != "known" {
		t.Fatal(after, err)
	}
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	m.mu.Lock()
	m.beforeResponse = func() { once.Do(func() { close(started) }); <-release }
	m.mu.Unlock()
	slow, err := ask(t.Context(), q, f.scope, "slow", "阿澜", "")
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("model not called")
	}
	if err := q.Cancel(t.Context(), f.scope, slow.ID); err != nil {
		close(release)
		t.Fatal(err)
	}
	close(release)
	cancelled := awaitQuestion(t, q, f.scope, slow.ID)
	if cancelled.State != "cancelled" || len(cancelled.Attempts) != 1 {
		t.Fatal(cancelled)
	}
	hold, err := budget.GetReservation(ud.KnowledgeReservationPrefix + slow.ID)
	if err != nil || (hold.State != ud.StatePendingReconciliation && hold.ActualCents != 2) {
		t.Fatal(hold, err)
	}
	if hold.State == ud.StatePendingReconciliation {
		for _, r := range budget.ListReconciliations(t.Context()) {
			if r.ReservationID == hold.ID {
				if _, err := budget.ResolveReconciliation(t.Context(), r.ID, 2, "late cancelled receipt"); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	if got := budget.GetSummary(t.Context(), f.scope.UserID, true); got.TotalCostCents != 5 || got.UnknownCostCents != 0 {
		t.Fatal(got)
	}
	if _, err := budget.SetPaused(t.Context(), true, "test budget"); err != nil {
		t.Fatal(err)
	}
	paused, err := ask(t.Context(), q, f.scope, "budget", "阿澜", "")
	if err != nil {
		t.Fatal(err)
	}
	if denied := awaitQuestion(t, q, f.scope, paused.ID); denied.State != "budget_denied" || len(denied.Attempts) != 0 {
		t.Fatal(denied)
	}
}
func TestKnowledgeRunRecoverSent(t *testing.T) {
	f := ragSetup(t, false)
	q, budget, _ := questionSetup(t, f)
	store := pg.NewQuestions(f.pool)
	row, _, err := store.Register(t.Context(), f.scope, app.QuestionRequest{Question: "重启", RequestKey: "recovery"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := budget.ReserveNamed(t.Context(), ud.KnowledgeReservationPrefix+row.ID, f.scope.UserID, ud.PurposeAgentChat, 12); err != nil {
		t.Fatal(err)
	}
	if err := store.BeginAttempt(t.Context(), row.ID, app.ModelAttempt{Ordinal: 1, Estimate: 4, Provider: "deepseek", Model: "deepseek-chat", PriceVersion: "v1"}); err != nil {
		t.Fatal(err)
	}
	f.exec("UPDATE knowledge_question_runs SET created_at=now()-interval '3 minutes' WHERE id=$1", row.ID)
	if err := q.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := q.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	recovered, err := q.View(t.Context(), f.scope, row.ID)
	if err != nil || recovered.State != "interrupted" || len(recovered.Attempts) != 1 {
		t.Fatal(recovered, err)
	}
	summary := budget.GetSummary(t.Context(), f.scope.UserID, true)
	if summary.UnknownCostCents != 4 || summary.ActiveRequests != 0 || summary.PendingReconciliations != 1 {
		t.Fatal(summary)
	}
}

// The tool already returned text to Pi when authorization changes. The next
// provider request must still be stopped before it transports that text.
type withdrawAfterRead struct {
	*k.ProductionRAG
	once     sync.Once
	withdraw func()
}

func (w *withdrawAfterRead) Read(ctx context.Context, s k.ProductionScope, pin k.EvidencePin) (k.ProductionEvidence, error) {
	e, err := w.ProductionRAG.Read(ctx, s, pin)
	if err == nil {
		w.once.Do(w.withdraw)
	}
	return e, err
}
func TestKnowledgeAnswerRecheckBeforeProvider(t *testing.T) {
	f := ragSetup(t, false)
	f.sync()
	model := &localQuestionModel{}
	server := httptest.NewServer(http.HandlerFunc(model.serve))
	defer server.Close()
	client := provider.NewClientWithOptions(provider.ClientOptions{Endpoints: map[string]provider.Endpoint{"deepseek": {BaseURL: server.URL, APIKey: "isolated"}}})
	evidence := &withdrawAfterRead{ProductionRAG: f.rag, withdraw: func() { f.grant("character", "character-1", "production", false) }}
	q := app.NewQuestions(t.Context(), pg.NewQuestions(f.pool), evidence, newTestKnowledgeRunner(t), client, usage.NewService(), "deepseek", "deepseek-chat")
	r, err := ask(t.Context(), q, f.scope, "race", "阿澜", "")
	if err != nil {
		t.Fatal(err)
	}
	result := awaitQuestion(t, q, f.scope, r.ID)
	if result.State != "restricted" || len(result.Claims) != 0 || len(result.Attempts) != 2 {
		t.Fatal(result)
	}
	model.mu.Lock()
	defer model.mu.Unlock()
	if strings.Contains(strings.Join(model.requests, "\n"), "别名澜舟") {
		t.Fatal("model received a withdrawn excerpt")
	}
}

func TestKnowledgeSimulationHasNoProviderCharge(t *testing.T) {
	f := ragSetup(t, false)
	f.sync()
	client := provider.NewClientWithOptions(provider.ClientOptions{AllowLocalSimulation: true})
	budget := usage.NewServiceWithStore(ug.NewStore(f.pool))
	store := pg.NewQuestions(f.pool)
	q := app.NewQuestions(t.Context(), store, f.rag, newTestKnowledgeRunner(t), client, budget, "openai", "gpt-4o-mini")
	r, err := ask(t.Context(), q, f.scope, "simulated", "阿澜", "")
	if err != nil {
		t.Fatal(err)
	}
	final := awaitQuestion(t, q, f.scope, r.ID)
	if final.State != "answered" || len(final.Attempts) != 3 {
		t.Fatal(final)
	}
	audit, err := store.Audit(t.Context())
	if err != nil || len(audit) != 1 {
		t.Fatal(audit, err)
	}
	for _, a := range audit[0].Attempts {
		if a.State != "simulated" || a.Cost != 0 || a.Input <= 0 || a.Output <= 0 {
			t.Fatal(a)
		}
	}
	if summary := budget.GetSummary(t.Context(), f.scope.UserID, true); summary.TotalCostCents != 0 || summary.ReservedCostCents != 0 || summary.UnknownCostCents != 0 {
		t.Fatal(summary)
	}
}
