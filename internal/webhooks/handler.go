package webhooks

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/autox-my/mill/internal/domain"
	"github.com/autox-my/mill/internal/ingest"
)

const (
	maxBodyBytes     = 1 << 20 // 1 MiB
	sourceForgejo    = "forgejo"
	sourcePulse      = "pulse"
	defaultPulseRepo = "homelab/pulse"
	envForgejoSecret = "MILL_WEBHOOK_FORGEJO_SECRET"
	envPulseSecret   = "MILL_WEBHOOK_PULSE_SECRET"
	pulseIDPrefix    = "PULSE-"
	pulseIDHexLen    = 12
	ciIDPrefix       = "CI-"
	ciHarnessForgejo = "forgejo-actions"
)

var (
	signatureHeaders = []string{
		"X-Forgejo-Signature",
		"X-Hub-Signature-256",
		"X-Pulse-Signature",
		"X-Mill-Signature",
	}
	deliveryHeaders = []string{
		"X-Forgejo-Delivery",
		"X-GitHub-Delivery",
		"X-Pulse-Delivery",
		"X-Delivery-ID",
	}
)

// SliceStore defines the slice persistence operations required by webhook handlers.
type SliceStore interface {
	CreateSlice(ctx context.Context, sl domain.Slice) error
	GetSlice(ctx context.Context, id string) (domain.Slice, error)
	UpdateSliceState(ctx context.Context, id string, next domain.SliceState, verdict domain.Verdict, risk domain.RiskLevel, now time.Time) (domain.Slice, error)
	RecordRun(ctx context.Context, ev domain.RunEvent) (domain.RunEvent, error)
}

// Config configures the webhook HTTP handler.
type Config struct {
	Store         SliceStore
	Deliveries    DeliveryStore
	ForgejoSecret string
	PulseSecret   string
}

// LoadConfigFromEnv loads webhook secrets from environment variables (Twelve-Factor config).
func LoadConfigFromEnv(st SliceStore, deliveries DeliveryStore) Config {
	return Config{
		Store:         st,
		Deliveries:    deliveries,
		ForgejoSecret: strings.TrimSpace(os.Getenv(envForgejoSecret)),
		PulseSecret:   strings.TrimSpace(os.Getenv(envPulseSecret)),
	}
}

type server struct {
	store         SliceStore
	deliveries    DeliveryStore
	forgejoSecret string
	pulseSecret   string
}

// NewHandler constructs an HTTP handler exposing POST /webhooks/{name} for forgejo and pulse.
func NewHandler(cfg Config) http.Handler {
	s := &server{
		store:         cfg.Store,
		deliveries:    cfg.Deliveries,
		forgejoSecret: cfg.ForgejoSecret,
		pulseSecret:   cfg.PulseSecret,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /webhooks/{name}", s.handleWebhook)
	return mux
}

type deliveryDeleter interface {
	DeleteDelivery(ctx context.Context, source, deliveryID string) error
}

type statusCaptureWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusCaptureWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (s *server) releaseDelivery(ctx context.Context, env UntrustedEnvelope) {
	if del, ok := s.deliveries.(deliveryDeleter); ok {
		_ = del.DeleteDelivery(ctx, env.Source, env.DeliveryID)
	}
}

func repoMatchesSlice(webhookRepo, sliceRepo string) bool {
	wr := strings.TrimSpace(webhookRepo)
	if wr == "" || wr == "unknown/repo" {
		return true
	}
	return strings.EqualFold(wr, strings.TrimSpace(sliceRepo))
}
func (s *server) secretForSource(source string) (string, bool) {
	switch source {
	case sourceForgejo:
		return s.forgejoSecret, true
	case sourcePulse:
		return s.pulseSecret, true
	default:
		return "", false
	}
}

func (s *server) handleWebhook(w http.ResponseWriter, r *http.Request) {
	source := strings.ToLower(strings.TrimSpace(r.PathValue("name")))
	secret, known := s.secretForSource(source)
	if !known {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "unknown webhook source"})
		return
	}
	if s.store == nil || s.deliveries == nil || secret == "" {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "webhook endpoint is not configured"})
		return
	}

	rawBody, ok := readLimitedBody(w, r)
	if !ok {
		return
	}
	if !verifyRequestAuth(r, secret, rawBody) {
		w.Header().Set("WWW-Authenticate", "Bearer")
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}

	var obj map[string]any
	if err := json.Unmarshal(rawBody, &obj); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
		return
	}

	now := time.Now().UTC()
	deliveryID := extractDeliveryID(r, source, rawBody)
	eventType := extractEventType(r, source, obj)
	env := WrapUntrusted(source, deliveryID, eventType, rawBody, now)

	inserted, err := s.deliveries.RecordDelivery(r.Context(), DeliveryRecord{
		DeliveryID: env.DeliveryID,
		Source:     env.Source,
		EventType:  env.EventType,
		Status:     "received",
		ReceivedAt: env.ReceivedAt,
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "record delivery failed"})
		return
	}
	if !inserted {
		writeJSON(w, http.StatusOK, map[string]string{
			"status":      "duplicate",
			"delivery_id": env.DeliveryID,
		})
		return
	}

	capture := &statusCaptureWriter{ResponseWriter: w, status: http.StatusOK}
	if source == sourceForgejo {
		s.handleForgejoEvent(capture, r, env)
	} else {
		s.handlePulseEvent(capture, r, env)
	}
	if capture.status >= http.StatusInternalServerError {
		s.releaseDelivery(r.Context(), env)
	}
}

func readLimitedBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "payload exceeds 1 MiB limit"})
			return nil, false
		}
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "failed to read request body"})
		return nil, false
	}
	return body, true
}

func verifyRequestAuth(r *http.Request, secret string, rawBody []byte) bool {
	if tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok && tok != "" {
		if subtle.ConstantTimeCompare([]byte(tok), []byte(secret)) == 1 {
			return true
		}
	}
	for _, hdr := range signatureHeaders {
		sig := strings.TrimSpace(r.Header.Get(hdr))
		if sig != "" && verifyHMACSignature(secret, rawBody, sig) {
			return true
		}
	}
	return false
}

func verifyHMACSignature(secret string, rawBody []byte, headerVal string) bool {
	sigHex := strings.TrimSpace(headerVal)
	if len(sigHex) >= 7 && strings.EqualFold(sigHex[:7], "sha256=") {
		sigHex = sigHex[7:]
	}
	gotMAC, err := hex.DecodeString(sigHex)
	if err != nil || len(gotMAC) != sha256.Size {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(rawBody)
	expectedMAC := mac.Sum(nil)
	return subtle.ConstantTimeCompare(gotMAC, expectedMAC) == 1
}

func extractDeliveryID(r *http.Request, source string, rawBody []byte) string {
	for _, hdr := range deliveryHeaders {
		if v := strings.TrimSpace(r.Header.Get(hdr)); v != "" {
			return v
		}
	}
	sum := sha256.Sum256(append([]byte(source+":"), rawBody...))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func extractEventType(r *http.Request, source string, payload map[string]any) string {
	if source == sourceForgejo {
		for _, hdr := range []string{"X-Forgejo-Event", "X-GitHub-Event"} {
			if v := strings.TrimSpace(r.Header.Get(hdr)); v != "" {
				return strings.ToLower(v)
			}
		}
	}
	if source == sourcePulse {
		if v := strings.TrimSpace(r.Header.Get("X-Pulse-Event")); v != "" {
			return strings.ToLower(v)
		}
	}
	for _, key := range []string{"event", "event_type", "type"} {
		if v, ok := payload[key].(string); ok && strings.TrimSpace(v) != "" {
			return strings.ToLower(strings.TrimSpace(v))
		}
	}
	return "unknown"
}

type forgejoPRPayload struct {
	Action      string `json:"action"`
	PullRequest struct {
		Number int    `json:"number"`
		Title  string `json:"title"`
		Merged bool   `json:"merged"`
		Head   struct {
			Ref   string `json:"ref"`
			Label string `json:"label"`
		} `json:"head"`
	} `json:"pull_request"`
	Repository struct {
		FullName string `json:"full_name"`
		Name     string `json:"name"`
	} `json:"repository"`
}

func (s *server) handleForgejoEvent(w http.ResponseWriter, r *http.Request, env UntrustedEnvelope) {
	if isForgejoCIEvent(env.EventType) {
		s.handleForgejoCI(w, r, env)
		return
	}
	if env.EventType == "push" {
		s.handleForgejoPush(w, r, env)
		return
	}
	if env.EventType != "pull_request" {
		writeJSON(w, http.StatusOK, map[string]string{
			"status":      "ignored",
			"delivery_id": env.DeliveryID,
		})
		return
	}
	var payload forgejoPRPayload
	if err := json.Unmarshal(env.RawPayload, &payload); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid pull_request payload"})
		return
	}

	action := strings.ToLower(strings.TrimSpace(payload.Action))
	ref := strings.TrimSpace(payload.PullRequest.Head.Ref)
	if ref == "" {
		ref = strings.TrimSpace(payload.PullRequest.Head.Label)
	}
	sliceID, _ := ingest.ExtractSliceIDFromBranch(ref)
	repo := SanitizeString(firstNonEmpty(payload.Repository.FullName, payload.Repository.Name), 160)

	if action == "closed" && payload.PullRequest.Merged {
		s.handleForgejoMerged(w, r, env, sliceID, repo)
		return
	}
	if action == "opened" || action == "reopened" {
		s.handleForgejoOpened(w, r, env, payload, ref, sliceID)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"status":      "ignored",
		"delivery_id": env.DeliveryID,
	})
}

type forgejoCIPayload struct {
	Action      string `json:"action"`
	State       string `json:"state"`
	Description string `json:"description"`
	TargetURL   string `json:"target_url"`
	SHA         string `json:"sha"`
	Run         struct {
		ID        int64  `json:"id"`
		Title     string `json:"title"`
		PrettyRef string `json:"prettyref"`
		Status    string `json:"status"`
		HTMLURL   string `json:"html_url"`
	} `json:"run"`
	WorkflowRun struct {
		ID           int64  `json:"id"`
		DisplayTitle string `json:"display_title"`
		Name         string `json:"name"`
		HeadBranch   string `json:"head_branch"`
		Conclusion   string `json:"conclusion"`
		HTMLURL      string `json:"html_url"`
		HeadCommit   struct {
			Message string `json:"message"`
		} `json:"head_commit"`
	} `json:"workflow_run"`
	Commit struct {
		Commit struct {
			Message string `json:"message"`
		} `json:"commit"`
	} `json:"commit"`
	Branches []struct {
		Name string `json:"name"`
	} `json:"branches"`
	Repository struct {
		FullName string `json:"full_name"`
		Name     string `json:"name"`
	} `json:"repository"`
}

type forgejoCIEvent struct {
	repo          string
	branch        string
	title         string
	commitMessage string
	runURL        string
	runKey        string
	verdict       domain.Verdict
}

func isForgejoCIEvent(eventType string) bool {
	switch eventType {
	case "action_run_failure", "action_run_recover", "action_run_success", "workflow_run", "status":
		return true
	default:
		return false
	}
}

func parseForgejoCIEvent(eventType string, raw []byte) (forgejoCIEvent, bool, error) {
	var p forgejoCIPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return forgejoCIEvent{}, false, err
	}
	verdict, ok := mapForgejoCIVerdict(eventType, p)
	if !ok {
		return forgejoCIEvent{}, false, nil
	}
	repo := SanitizeString(firstNonEmpty(p.Repository.FullName, p.Repository.Name, "unknown/repo"), 160)
	branch := firstNonEmpty(p.Run.PrettyRef, p.WorkflowRun.HeadBranch)
	if branch == "" && len(p.Branches) > 0 {
		branch = strings.TrimSpace(p.Branches[0].Name)
	}
	title := firstNonEmpty(p.Run.Title, p.WorkflowRun.DisplayTitle, p.WorkflowRun.Name, p.Description)
	commitMsg := firstNonEmpty(p.WorkflowRun.HeadCommit.Message, p.Commit.Commit.Message)
	runURL := firstNonEmpty(p.Run.HTMLURL, p.WorkflowRun.HTMLURL, p.TargetURL)
	runKey := fmt.Sprintf("%s:%d:%d:%s", eventType, p.Run.ID, p.WorkflowRun.ID, strings.TrimSpace(p.SHA))
	return forgejoCIEvent{
		repo:          repo,
		branch:        SanitizeString(branch, 160),
		title:         SanitizeTitle(title),
		commitMessage: SanitizeString(commitMsg, maxTitleRunes),
		runURL:        SanitizeString(runURL, 240),
		runKey:        runKey,
		verdict:       verdict,
	}, true, nil
}

func mapForgejoCIVerdict(eventType string, p forgejoCIPayload) (domain.Verdict, bool) {
	switch eventType {
	case "action_run_failure":
		return domain.VerdictRed, true
	case "action_run_recover", "action_run_success":
		return domain.VerdictGreen, true
	case "workflow_run":
		if strings.ToLower(strings.TrimSpace(p.Action)) != "completed" {
			return "", false
		}
		return mapConclusionToVerdict(p.WorkflowRun.Conclusion)
	case "status":
		return mapConclusionToVerdict(p.State)
	default:
		return "", false
	}
}

func mapConclusionToVerdict(raw string) (domain.Verdict, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "failure", "error", "timed_out", "cancelled":
		return domain.VerdictRed, true
	case "success":
		return domain.VerdictGreen, true
	default:
		return "", false
	}
}

func resolveCISliceID(ev forgejoCIEvent) string {
	if id, ok := ingest.ExtractSliceIDFromBranch(ev.branch); ok {
		return id
	}
	if id, ok := ingest.ExtractSliceIDFromText(ev.title); ok {
		return id
	}
	if id, ok := ingest.ExtractSliceIDFromText(ev.commitMessage); ok {
		return id
	}
	return ""
}

func buildCINotes(eventType string, ev forgejoCIEvent) string {
	parts := []string{eventType}
	if ev.branch != "" {
		parts = append(parts, "branch="+ev.branch)
	}
	if ev.title != "" {
		parts = append(parts, ev.title)
	}
	if ev.runURL != "" {
		parts = append(parts, ev.runURL)
	}
	return SanitizeString(strings.Join(parts, " · "), 400)
}

func ciFollowUpSliceID(repo, refSliceID, runKey, deliveryID string) string {
	seed := firstNonEmpty(runKey, deliveryID)
	sum := sha256.Sum256([]byte(repo + "|" + refSliceID + "|" + seed))
	return ciIDPrefix + hex.EncodeToString(sum[:])[:pulseIDHexLen]
}

func (s *server) handleForgejoCI(w http.ResponseWriter, r *http.Request, env UntrustedEnvelope) {
	ev, actionable, err := parseForgejoCIEvent(env.EventType, env.RawPayload)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid forgejo ci payload"})
		return
	}
	if !actionable {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ignored", "delivery_id": env.DeliveryID})
		return
	}

	sliceID := resolveCISliceID(ev)
	if sliceID != "" {
		sl, err := s.store.GetSlice(r.Context(), sliceID)
		if err == nil {
			if !repoMatchesSlice(ev.repo, sl.Repo) {
				writeJSON(w, http.StatusOK, map[string]string{
					"status":      "ignored",
					"delivery_id": env.DeliveryID,
					"reason":      "repository mismatch",
				})
				return
			}
			s.handleForgejoCIExistingSlice(w, r, env, sl, ev)
			return
		}
		if !errors.Is(err, domain.ErrNotFound) {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "lookup slice failed"})
			return
		}
	}

	if ev.verdict != domain.VerdictRed {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ignored", "delivery_id": env.DeliveryID})
		return
	}
	s.handleForgejoCIUnmatchedFailure(w, r, env, sliceID, ev)
}

func (s *server) handleForgejoCIExistingSlice(w http.ResponseWriter, r *http.Request, env UntrustedEnvelope, sl domain.Slice, ev forgejoCIEvent) {
	runEv := domain.RunEvent{
		SliceID:   sl.ID,
		Harness:   ciHarnessForgejo,
		Phase:     "ci",
		Verdict:   ev.verdict,
		Notes:     buildCINotes(env.EventType, ev),
		CreatedAt: env.ReceivedAt,
	}
	if _, err := s.store.RecordRun(r.Context(), runEv); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "record ci run failed"})
		return
	}
	if _, err := s.store.UpdateSliceState(r.Context(), sl.ID, "", ev.verdict, domain.NormalizeRisk(sl.Risk), env.ReceivedAt); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "update slice verdict failed"})
		return
	}

	resp := map[string]string{
		"status":      "recorded",
		"delivery_id": env.DeliveryID,
		"slice_id":    sl.ID,
		"verdict":     string(ev.verdict),
	}
	if ev.verdict == domain.VerdictRed && sl.State == domain.StateMerged {
		followID := ciFollowUpSliceID(ev.repo, sl.ID, ev.runKey, env.DeliveryID)
		title := SanitizeTitle(fmt.Sprintf("[ci-red] %s: %s", sl.ID, firstNonEmpty(ev.title, "post-merge CI failure")))
		err := s.store.CreateSlice(r.Context(), domain.Slice{
			ID:          followID,
			Repo:        ev.repo,
			Title:       title,
			Branch:      ev.branch,
			State:       domain.StateSpec,
			LastVerdict: domain.VerdictRed,
			Risk:        domain.RiskHigh,
		})
		if err == nil || errors.Is(err, domain.ErrAlreadyExists) {
			resp["followup_slice_id"] = followID
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *server) handleForgejoCIUnmatchedFailure(w http.ResponseWriter, r *http.Request, env UntrustedEnvelope, refSliceID string, ev forgejoCIEvent) {
	newID := ciFollowUpSliceID(ev.repo, refSliceID, ev.runKey, env.DeliveryID)
	label := firstNonEmpty(refSliceID, ev.branch, ev.repo)
	title := SanitizeTitle(fmt.Sprintf("[ci-red] %s: %s", label, firstNonEmpty(ev.title, "CI workflow failed")))
	err := s.store.CreateSlice(r.Context(), domain.Slice{
		ID:          newID,
		Repo:        ev.repo,
		Title:       title,
		Branch:      ev.branch,
		State:       domain.StateSpec,
		LastVerdict: domain.VerdictRed,
		Risk:        domain.RiskHigh,
	})
	if err != nil && !errors.Is(err, domain.ErrAlreadyExists) {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "create ci failure slice failed"})
		return
	}
	_, _ = s.store.RecordRun(r.Context(), domain.RunEvent{
		SliceID:   newID,
		Harness:   ciHarnessForgejo,
		Phase:     "ci",
		Verdict:   domain.VerdictRed,
		Notes:     buildCINotes(env.EventType, ev),
		CreatedAt: env.ReceivedAt,
	})
	writeJSON(w, http.StatusOK, map[string]string{
		"status":      "created",
		"delivery_id": env.DeliveryID,
		"slice_id":    newID,
		"verdict":     string(domain.VerdictRed),
	})
}

type forgejoPushPayload struct {
	Ref        string `json:"ref"`
	HeadCommit struct {
		Message string `json:"message"`
	} `json:"head_commit"`
	Commits []struct {
		Message string `json:"message"`
	} `json:"commits"`
	Repository struct {
		FullName      string `json:"full_name"`
		Name          string `json:"name"`
		DefaultBranch string `json:"default_branch"`
	} `json:"repository"`
}

func isDefaultBranchRef(ref, defaultBranch string) bool {
	r := strings.TrimSpace(ref)
	if r == "refs/heads/main" || r == "refs/heads/master" {
		return true
	}
	db := strings.TrimSpace(defaultBranch)
	return db != "" && r == "refs/heads/"+db
}

func (s *server) handleForgejoPush(w http.ResponseWriter, r *http.Request, env UntrustedEnvelope) {
	var payload forgejoPushPayload
	if err := json.Unmarshal(env.RawPayload, &payload); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid push payload"})
		return
	}
	if !isDefaultBranchRef(payload.Ref, payload.Repository.DefaultBranch) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ignored", "delivery_id": env.DeliveryID})
		return
	}

	seen := make(map[string]bool)
	var mergedIDs []string
	messages := make([]string, 0, len(payload.Commits)+1)
	if msg := strings.TrimSpace(payload.HeadCommit.Message); msg != "" {
		messages = append(messages, msg)
	}
	for _, c := range payload.Commits {
		if msg := strings.TrimSpace(c.Message); msg != "" {
			messages = append(messages, msg)
		}
	}
	repo := SanitizeString(firstNonEmpty(payload.Repository.FullName, payload.Repository.Name), 160)
	for _, msg := range messages {
		for _, sliceID := range ingest.ExtractSliceIDsFromText(msg) {
			if seen[sliceID] {
				continue
			}
			seen[sliceID] = true
			merged, err := s.advanceSliceToMerged(r.Context(), sliceID, repo, env.ReceivedAt)
			if err == nil && merged {
				mergedIDs = append(mergedIDs, sliceID)
			}
		}
	}
	if len(mergedIDs) == 0 {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ignored", "delivery_id": env.DeliveryID})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":      "merged",
		"delivery_id": env.DeliveryID,
		"slice_ids":   mergedIDs,
	})
}

func (s *server) advanceSliceToMerged(ctx context.Context, sliceID, webhookRepo string, now time.Time) (bool, error) {
	sl, err := s.store.GetSlice(ctx, sliceID)
	if err != nil {
		return false, err
	}
	if !repoMatchesSlice(webhookRepo, sl.Repo) {
		return false, fmt.Errorf("%w: repository %q does not match slice repo %q", domain.ErrInvalidTransition, webhookRepo, sl.Repo)
	}
	if sl.State == domain.StateMerged {
		return false, nil
	}
	if strings.TrimSpace(sl.BlockReason) != "" {
		return false, fmt.Errorf("%w: slice %s is blocked (%s)", domain.ErrInvalidTransition, sl.ID, sl.BlockReason)
	}
	var path []domain.SliceState
	switch sl.State {
	case domain.StateClaimed:
		path = []domain.SliceState{domain.StateGreen, domain.StateMerged}
	case domain.StateGreen, domain.StateInReview, domain.StateReadyForHuman:
		path = []domain.SliceState{domain.StateMerged}
	default:
		return false, domain.InvalidTransitionError(sl.State, domain.StateMerged)
	}
	for _, st := range path {
		verdict := domain.Verdict("")
		if st == domain.StateGreen || st == domain.StateMerged {
			verdict = domain.VerdictGreen
		}
		if _, err := s.store.UpdateSliceState(ctx, sliceID, st, verdict, "", now); err != nil {
			return false, err
		}
	}
	return true, nil
}

func (s *server) handleForgejoMerged(w http.ResponseWriter, r *http.Request, env UntrustedEnvelope, sliceID, webhookRepo string) {
	if sliceID == "" {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ignored", "delivery_id": env.DeliveryID})
		return
	}
	merged, err := s.advanceSliceToMerged(r.Context(), sliceID, webhookRepo, env.ReceivedAt)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) || errors.Is(err, domain.ErrInvalidTransition) || errors.Is(err, domain.ErrDepsNotMet) {
			writeJSON(w, http.StatusOK, map[string]string{
				"status":      "ignored",
				"delivery_id": env.DeliveryID,
				"slice_id":    sliceID,
				"reason":      err.Error(),
			})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "update slice state failed"})
		return
	}
	if !merged {
		writeJSON(w, http.StatusOK, map[string]string{
			"status":      "ignored",
			"delivery_id": env.DeliveryID,
			"slice_id":    sliceID,
			"reason":      "already merged",
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"status":      "merged",
		"delivery_id": env.DeliveryID,
		"slice_id":    sliceID,
	})
}

func (s *server) handleForgejoOpened(w http.ResponseWriter, r *http.Request, env UntrustedEnvelope, payload forgejoPRPayload, ref, sliceID string) {
	if sliceID == "" {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ignored", "delivery_id": env.DeliveryID})
		return
	}
	if _, err := s.store.GetSlice(r.Context(), sliceID); err == nil {
		writeJSON(w, http.StatusOK, map[string]string{
			"status":      "ignored",
			"delivery_id": env.DeliveryID,
			"slice_id":    sliceID,
		})
		return
	} else if !errors.Is(err, domain.ErrNotFound) {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "lookup slice failed"})
		return
	}

	title := SanitizeTitle(payload.PullRequest.Title)
	if title == "" {
		title = fmt.Sprintf("PR #%d", payload.PullRequest.Number)
	}
	repo := SanitizeString(payload.Repository.FullName, 160)
	if repo == "" {
		repo = SanitizeString(payload.Repository.Name, 160)
	}
	if repo == "" {
		repo = "unknown/repo"
	}

	err := s.store.CreateSlice(r.Context(), domain.Slice{
		ID:     sliceID,
		Repo:   repo,
		Title:  title,
		Branch: SanitizeString(ref, 160),
		State:  domain.StateSpec,
		Risk:   domain.RiskLow,
	})
	if err != nil {
		if errors.Is(err, domain.ErrAlreadyExists) {
			writeJSON(w, http.StatusOK, map[string]string{
				"status":      "ignored",
				"delivery_id": env.DeliveryID,
				"slice_id":    sliceID,
			})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "create slice failed"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"status":      "created",
		"delivery_id": env.DeliveryID,
		"slice_id":    sliceID,
	})
}

type pulsePayload struct {
	Status      string `json:"status"`
	State       string `json:"state"`
	AlertID     string `json:"alert_id"`
	ID          string `json:"id"`
	Fingerprint string `json:"fingerprint"`
	Key         string `json:"key"`
	Alert       string `json:"alert"`
	Title       string `json:"title"`
	Message     string `json:"message"`
	Severity    string `json:"severity"`
	Repo        string `json:"repo"`
}

func (s *server) handlePulseEvent(w http.ResponseWriter, r *http.Request, env UntrustedEnvelope) {
	var payload pulsePayload
	if err := json.Unmarshal(env.RawPayload, &payload); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid pulse payload"})
		return
	}
	if !isPulseFiring(payload) {
		writeJSON(w, http.StatusOK, map[string]string{
			"status":      "ignored",
			"delivery_id": env.DeliveryID,
		})
		return
	}

	sliceID := pulseAlertSliceID(payload, env.DeliveryID)
	rawTitle := firstNonEmpty(payload.Title, payload.Alert, payload.Message, "Pulse alert")
	title := SanitizeTitle("[alert] " + SanitizeString(rawTitle, maxTitleRunes))
	repo := SanitizeString(payload.Repo, 160)
	if repo == "" {
		repo = defaultPulseRepo
	}

	err := s.store.CreateSlice(r.Context(), domain.Slice{
		ID:    sliceID,
		Repo:  repo,
		Title: title,
		State: domain.StateSpec,
		Risk:  mapPulseRisk(payload.Severity),
	})
	if err != nil {
		if errors.Is(err, domain.ErrAlreadyExists) {
			writeJSON(w, http.StatusOK, map[string]string{
				"status":      "ignored",
				"delivery_id": env.DeliveryID,
				"slice_id":    sliceID,
			})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "create alert slice failed"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"status":      "created",
		"delivery_id": env.DeliveryID,
		"slice_id":    sliceID,
	})
}

func isPulseFiring(p pulsePayload) bool {
	state := strings.ToLower(firstNonEmpty(p.Status, p.State))
	switch state {
	case "resolved", "ok", "normal", "recovered", "closed":
		return false
	case "firing", "alerting":
		return true
	case "":
		return strings.TrimSpace(firstNonEmpty(p.Alert, p.Message, p.Title)) != ""
	default:
		return false
	}
}

func pulseAlertSliceID(p pulsePayload, deliveryID string) string {
	key := firstNonEmpty(p.AlertID, p.ID, p.Fingerprint, p.Key, deliveryID)
	sum := sha256.Sum256([]byte(key))
	return pulseIDPrefix + hex.EncodeToString(sum[:])[:pulseIDHexLen]
}

func mapPulseRisk(severity string) domain.RiskLevel {
	switch strings.ToLower(strings.TrimSpace(severity)) {
	case "critical":
		return domain.RiskHigh
	case "warning":
		return domain.RiskMedium
	default:
		return domain.RiskLow
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
