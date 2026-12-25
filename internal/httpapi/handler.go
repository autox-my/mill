// Package httpapi exposes a bearer- and cookie-authenticated JSON HTTP API over the mill store.
package httpapi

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
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/autox-my/mill/internal/domain"
	"github.com/autox-my/mill/internal/events"
	"github.com/autox-my/mill/internal/observer"
)

const (
	maxBodyBytes      = 1 << 20 // 1 MiB
	sessionCookieName = "mill_session"
	sessionMaxAgeSec  = 30 * 24 * 3600
)

// Store defines the persistence operations required by the HTTP API.
type Store interface {
	CreateSlice(ctx context.Context, sl domain.Slice) error
	GetSlice(ctx context.Context, id string) (domain.Slice, error)
	ListSlices(ctx context.Context, stateFilter string) ([]domain.Slice, error)
	ClaimSlice(ctx context.Context, id, owner string, ttl time.Duration, now time.Time) (domain.Slice, error)
	ClaimNextSlice(ctx context.Context, repo, owner string, ttl time.Duration, now time.Time) (domain.Slice, error)
	RenewLease(ctx context.Context, id, owner string, ttl time.Duration, now time.Time) (domain.Slice, error)
	SetSliceNeeds(ctx context.Context, id string, needs []string, now time.Time) (domain.Slice, error)
	BlockSlice(ctx context.Context, id, owner, reason string, now time.Time) (domain.Slice, error)
	UpdateSliceState(ctx context.Context, id string, next domain.SliceState, verdict domain.Verdict, risk domain.RiskLevel, now time.Time) (domain.Slice, error)
	RecordRun(ctx context.Context, ev domain.RunEvent) (domain.RunEvent, error)
	ListRuns(ctx context.Context, sliceID string, limit int) ([]domain.RunEvent, error)
	QueryRuns(ctx context.Context, filter domain.RunFilter) ([]domain.RunEvent, error)
	Stats(ctx context.Context) (domain.StatsSummary, error)
}

// Config configures the HTTP API handler.
type Config struct {
	Store                 Store
	APIToken              string
	UIHandler             http.Handler
	WebhookHandler        http.Handler
	Broker                *events.Broker
	TrustTailscaleHeaders bool
	TailscaleAllowedUsers []string
}

type server struct {
	store                 Store
	apiToken              string
	sessionDigest         string
	broker                *events.Broker
	trustTailscaleHeaders bool
	tailscaleAllowedUsers map[string]bool
}

// NewHandler constructs a bearer-authenticated HTTP handler for the mill API.
// If apiToken or store is empty/nil, all requests fail safe with 503 Service Unavailable.
func NewHandler(store Store, apiToken string) http.Handler {
	return NewHandlerWithConfig(Config{
		Store:    store,
		APIToken: apiToken,
	})
}

// NewHandlerWithConfig constructs an HTTP handler with optional embedded UI routes.
func NewHandlerWithConfig(cfg Config) http.Handler {
	broker := cfg.Broker
	if broker == nil {
		broker = events.NewBroker(0)
	}
	allowed := make(map[string]bool, len(cfg.TailscaleAllowedUsers))
	for _, u := range cfg.TailscaleAllowedUsers {
		if trimmed := strings.ToLower(strings.TrimSpace(u)); trimmed != "" {
			allowed[trimmed] = true
		}
	}
	apiToken := strings.TrimSpace(cfg.APIToken)
	s := &server{
		store:                 cfg.Store,
		apiToken:              apiToken,
		sessionDigest:         deriveSessionToken(apiToken),
		broker:                broker,
		trustTailscaleHeaders: cfg.TrustTailscaleHeaders,
		tailscaleAllowedUsers: allowed,
	}

	apiMux := http.NewServeMux()
	apiMux.HandleFunc("GET /slices", s.handleListSlices)
	apiMux.HandleFunc("GET /slices/{id}", s.handleGetSlice)
	apiMux.HandleFunc("GET /slices/{id}/diagnosis", s.handleSliceDiagnosis)
	apiMux.HandleFunc("POST /slices", s.handleCreateSlice)
	apiMux.HandleFunc("POST /slices/claim-next", s.handleClaimNextSlice)
	apiMux.HandleFunc("POST /slices/{id}/claim", s.handleClaimSlice)
	apiMux.HandleFunc("POST /slices/{id}/renew", s.handleRenewLease)
	apiMux.HandleFunc("POST /slices/{id}/needs", s.handleSetSliceNeeds)
	apiMux.HandleFunc("POST /slices/{id}/block", s.handleBlockSlice)
	apiMux.HandleFunc("POST /slices/{id}/update", s.handleUpdateSlice)
	apiMux.HandleFunc("GET /runs", s.handleListRuns)
	apiMux.HandleFunc("GET /api/runs", s.handleListRuns)
	apiMux.HandleFunc("POST /runs", s.handleRecordRun)
	apiMux.HandleFunc("GET /stats", s.handleStats)
	apiMux.HandleFunc("GET /observer/report", s.handleObserverReport)
	apiMux.HandleFunc("GET /events", s.handleStreamEvents)

	rootMux := http.NewServeMux()
	rootMux.HandleFunc("POST /auth/login", s.handleAuthLogin)
	rootMux.HandleFunc("POST /auth/logout", s.handleAuthLogout)
	rootMux.HandleFunc("GET /auth/session", s.handleAuthSession)
	if cfg.UIHandler != nil {
		rootMux.Handle("GET /{$}", cfg.UIHandler)
		rootMux.Handle("GET /assets/", cfg.UIHandler)
	}
	if cfg.WebhookHandler != nil {
		rootMux.Handle("POST /webhooks/", cfg.WebhookHandler)
	}
	rootMux.Handle("/", s.authMiddleware(apiMux))

	return rootMux
}

func deriveSessionToken(apiToken string) string {
	if apiToken == "" {
		return ""
	}
	mac := hmac.New(sha256.New, []byte(apiToken))
	mac.Write([]byte("mill-web-session-v1"))
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *server) isConfigured() bool {
	return s.apiToken != "" && s.store != nil
}

func (s *server) isAuthenticated(r *http.Request) bool {
	_, method := s.authenticate(r)
	return method != ""
}

func (s *server) authenticate(r *http.Request) (user, method string) {
	if tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok && tok != "" {
		if subtle.ConstantTimeCompare([]byte(tok), []byte(s.apiToken)) == 1 {
			return "", "bearer"
		}
	}
	if login, ok := s.tailscaleUser(r); ok {
		return login, "tailscale"
	}
	if cookie, err := r.Cookie(sessionCookieName); err == nil && cookie.Value != "" {
		if subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(s.sessionDigest)) == 1 {
			return "", "cookie"
		}
	}
	return "", ""
}

func (s *server) tailscaleUser(r *http.Request) (string, bool) {
	if !s.trustTailscaleHeaders || !isLoopbackAddr(r.RemoteAddr) {
		return "", false
	}
	login := strings.TrimSpace(r.Header.Get("Tailscale-User-Login"))
	if login == "" {
		return "", false
	}
	if len(s.tailscaleAllowedUsers) > 0 && !s.tailscaleAllowedUsers[strings.ToLower(login)] {
		return "", false
	}
	return login, true
}

func isLoopbackAddr(remoteAddr string) bool {
	host := strings.TrimSpace(remoteAddr)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

func (s *server) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.isConfigured() {
			writeJSON(w, http.StatusServiceUnavailable, errorBody("api server is not configured"))
			return
		}
		_, method := s.authenticate(r)
		if method == "" {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeJSON(w, http.StatusUnauthorized, errorBody("unauthorized"))
			return
		}
		if method == "cookie" && r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeJSON(w, http.StatusForbidden, errorBody("session cookie is read-only; use Bearer token or Tailscale auth for mutations"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	if !s.isConfigured() {
		writeJSON(w, http.StatusServiceUnavailable, errorBody("api server is not configured"))
		return
	}
	var req struct {
		Token string `json:"token"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Token == "" || subtle.ConstantTimeCompare([]byte(req.Token), []byte(s.apiToken)) != 1 {
		writeJSON(w, http.StatusUnauthorized, errorBody("invalid token"))
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    s.sessionDigest,
		Path:     "/",
		MaxAge:   sessionMaxAgeSec,
		HttpOnly: true,
		Secure:   isSecureRequest(r),
		SameSite: http.SameSiteStrictMode,
	})
	writeJSON(w, http.StatusOK, map[string]bool{"authenticated": true})
}

func (s *server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   isSecureRequest(r),
		SameSite: http.SameSiteStrictMode,
	})
	writeJSON(w, http.StatusOK, map[string]bool{"authenticated": false})
}

func (s *server) handleAuthSession(w http.ResponseWriter, r *http.Request) {
	if !s.isConfigured() {
		writeJSON(w, http.StatusServiceUnavailable, errorBody("api server is not configured"))
		return
	}
	user, method := s.authenticate(r)
	if method == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]bool{"authenticated": false})
		return
	}
	resp := map[string]any{
		"authenticated": true,
		"auth_method":   method,
	}
	if user != "" {
		resp["user"] = user
	}
	writeJSON(w, http.StatusOK, resp)
}

func isSecureRequest(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func (s *server) handleListSlices(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	stateFilter := q.Get("state")
	repoFilter := strings.TrimSpace(q.Get("repo"))
	kindRaw := strings.TrimSpace(q.Get("kind"))
	var kindFilter domain.SliceKind
	if kindRaw != "" {
		norm, err := domain.NormalizeKind(domain.SliceKind(kindRaw))
		if err != nil {
			writeError(w, err)
			return
		}
		kindFilter = norm
	}

	items, err := s.store.ListSlices(r.Context(), stateFilter)
	if err != nil {
		writeError(w, err)
		return
	}
	out := make([]domain.Slice, 0, len(items))
	for _, sl := range items {
		if repoFilter != "" && sl.Repo != repoFilter {
			continue
		}
		if kindFilter != "" && sl.Kind != kindFilter {
			continue
		}
		out = append(out, sl)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) handleGetSlice(w http.ResponseWriter, r *http.Request) {
	sl, err := s.store.GetSlice(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sl)
}

func isTruthyParam(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes":
		return true
	default:
		return false
	}
}

func (s *server) handleCreateSlice(w http.ResponseWriter, r *http.Request) {
	var sl domain.Slice
	if !decodeJSON(w, r, &sl) {
		return
	}
	if err := domain.ValidateInitialState(sl.State); err != nil {
		writeError(w, err)
		return
	}
	idempotent := isTruthyParam(r.URL.Query().Get("idempotent"))
	if err := s.store.CreateSlice(r.Context(), sl); err != nil {
		if idempotent && errors.Is(err, domain.ErrAlreadyExists) {
			existing, getErr := s.store.GetSlice(r.Context(), sl.ID)
			if getErr != nil {
				writeError(w, getErr)
				return
			}
			writeJSON(w, http.StatusOK, existing)
			return
		}
		writeError(w, err)
		return
	}
	created, err := s.store.GetSlice(r.Context(), sl.ID)
	if err != nil {
		writeError(w, err)
		return
	}
	s.publishSlice("slice.created", created)
	writeJSON(w, http.StatusCreated, created)
}

type leaseRequest struct {
	Owner      string `json:"owner"`
	TTLSeconds int    `json:"ttl_seconds"`
	TTL        string `json:"ttl"`
}

func (s *server) handleClaimSlice(w http.ResponseWriter, r *http.Request) {
	s.handleLeaseOp(w, r, "slice.claimed", s.store.ClaimSlice)
}

func (s *server) handleRenewLease(w http.ResponseWriter, r *http.Request) {
	s.handleLeaseOp(w, r, "slice.renewed", s.store.RenewLease)
}

type leaseFunc func(ctx context.Context, id, owner string, ttl time.Duration, now time.Time) (domain.Slice, error)

func (s *server) handleLeaseOp(w http.ResponseWriter, r *http.Request, evType string, op leaseFunc) {
	var req leaseRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	ttl, err := parseTTL(req.TTLSeconds, req.TTL)
	if err != nil {
		writeError(w, err)
		return
	}
	updated, err := op(r.Context(), r.PathValue("id"), req.Owner, ttl, time.Now().UTC())
	if err != nil {
		writeError(w, err)
		return
	}
	s.publishSlice(evType, updated)
	writeJSON(w, http.StatusOK, updated)
}

type claimNextRequest struct {
	Repo       string `json:"repo"`
	Kind       string `json:"kind"`
	Owner      string `json:"owner"`
	TTLSeconds int    `json:"ttl_seconds"`
	TTL        string `json:"ttl"`
}

type kindClaimer interface {
	ClaimNextSliceWithKind(ctx context.Context, repo string, kind domain.SliceKind, owner string, ttl time.Duration, now time.Time) (domain.Slice, error)
}

func (s *server) handleClaimNextSlice(w http.ResponseWriter, r *http.Request) {
	var req claimNextRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	ttl, err := parseTTL(req.TTLSeconds, req.TTL)
	if err != nil {
		writeError(w, err)
		return
	}
	var claimed domain.Slice
	if strings.TrimSpace(req.Kind) != "" {
		kc, ok := s.store.(kindClaimer)
		if !ok {
			writeError(w, fmt.Errorf("%w: store does not support kind filtering", domain.ErrInvalidInput))
			return
		}
		claimed, err = kc.ClaimNextSliceWithKind(r.Context(), req.Repo, domain.SliceKind(req.Kind), req.Owner, ttl, time.Now().UTC())
	} else {
		claimed, err = s.store.ClaimNextSlice(r.Context(), req.Repo, req.Owner, ttl, time.Now().UTC())
	}
	if err != nil {
		writeError(w, err)
		return
	}
	s.publishSlice("slice.claimed", claimed)
	writeJSON(w, http.StatusOK, claimed)
}

type needsRequest struct {
	Needs []string `json:"needs"`
}

func (s *server) handleSetSliceNeeds(w http.ResponseWriter, r *http.Request) {
	var req needsRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	updated, err := s.store.SetSliceNeeds(r.Context(), r.PathValue("id"), req.Needs, time.Now().UTC())
	if err != nil {
		writeError(w, err)
		return
	}
	s.publishSlice("slice.needs_updated", updated)
	writeJSON(w, http.StatusOK, updated)
}

type blockRequest struct {
	Owner  string `json:"owner"`
	Reason string `json:"reason"`
}

func (s *server) handleBlockSlice(w http.ResponseWriter, r *http.Request) {
	var req blockRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	updated, err := s.store.BlockSlice(r.Context(), r.PathValue("id"), req.Owner, req.Reason, time.Now().UTC())
	if err != nil {
		writeError(w, err)
		return
	}
	s.broker.Publish(events.Event{
		Type:    "slice.blocked",
		SliceID: updated.ID,
		Repo:    updated.Repo,
		State:   string(updated.State),
		Actor:   req.Owner,
		Message: updated.BlockReason,
	})
	writeJSON(w, http.StatusOK, updated)
}

type updateRequest struct {
	State   domain.SliceState `json:"state"`
	Verdict domain.Verdict    `json:"verdict"`
	Risk    domain.RiskLevel  `json:"risk"`
}

func (s *server) handleUpdateSlice(w http.ResponseWriter, r *http.Request) {
	var req updateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	updated, err := s.store.UpdateSliceState(r.Context(), r.PathValue("id"), req.State, req.Verdict, req.Risk, time.Now().UTC())
	if err != nil {
		writeError(w, err)
		return
	}
	s.publishSlice("slice.updated", updated)
	writeJSON(w, http.StatusOK, updated)
}

func (s *server) handleListRuns(w http.ResponseWriter, r *http.Request) {
	filter, err := parseRunFilter(r.URL.Query())
	if err != nil {
		writeError(w, err)
		return
	}
	runs, err := s.store.QueryRuns(r.Context(), filter)
	if err != nil {
		writeError(w, err)
		return
	}
	if runs == nil {
		runs = []domain.RunEvent{}
	}
	writeJSON(w, http.StatusOK, runs)
}

func parseRunFilter(q url.Values) (domain.RunFilter, error) {
	limit, err := parseNonNegativeInt("limit", q.Get("limit"))
	if err != nil {
		return domain.RunFilter{}, err
	}
	minAmend, err := parseNonNegativeInt("min_amendments", q.Get("min_amendments"))
	if err != nil {
		return domain.RunFilter{}, err
	}
	minFind, err := parseNonNegativeInt("min_footprint_findings", q.Get("min_footprint_findings"))
	if err != nil {
		return domain.RunFilter{}, err
	}
	var sincePtr *time.Time
	if rawSince := strings.TrimSpace(q.Get("since")); rawSince != "" {
		t, err := time.Parse(time.RFC3339Nano, rawSince)
		if err != nil {
			return domain.RunFilter{}, fmt.Errorf("%w: invalid since timestamp %q (expected ISO-8601 / RFC3339)", domain.ErrInvalidInput, rawSince)
		}
		sincePtr = &t
	}
	return domain.NormalizeRunFilter(domain.RunFilter{
		Since:                sincePtr,
		Repo:                 q.Get("repo"),
		SliceID:              q.Get("slice_id"),
		Verdict:              domain.Verdict(q.Get("verdict")),
		MinAmendments:        minAmend,
		MinFootprintFindings: minFind,
		Order:                q.Get("order"),
		Limit:                limit,
	})
}

func parseNonNegativeInt(name, raw string) (int, error) {
	if strings.TrimSpace(raw) == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("%w: invalid %s %q", domain.ErrInvalidInput, name, raw)
	}
	return n, nil
}

func (s *server) handleRecordRun(w http.ResponseWriter, r *http.Request) {
	var ev domain.RunEvent
	if !decodeJSON(w, r, &ev) {
		return
	}
	recorded, err := s.store.RecordRun(r.Context(), ev)
	if err != nil {
		writeError(w, err)
		return
	}
	repo := ""
	if sl, err := s.store.GetSlice(r.Context(), recorded.SliceID); err == nil {
		repo = sl.Repo
	}
	s.broker.Publish(events.Event{
		Type:    "run.recorded",
		SliceID: recorded.SliceID,
		Repo:    repo,
		Verdict: string(recorded.Verdict),
		Actor:   domain.FormatDelegatedOwner(recorded.Harness, recorded.Actor),
		Message: recorded.Notes,
	})
	writeJSON(w, http.StatusCreated, recorded)
}

func (s *server) publishSlice(evType string, sl domain.Slice) {
	s.broker.Publish(events.Event{
		Type:    evType,
		SliceID: sl.ID,
		Repo:    sl.Repo,
		State:   string(sl.State),
		Verdict: string(sl.LastVerdict),
		Actor:   sl.Owner,
	})
}

func (s *server) handleStreamEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSON(w, http.StatusInternalServerError, errorBody("streaming unsupported"))
		return
	}
	q := r.URL.Query()
	afterSeq := parseAfterSeq(q.Get("after"), r.Header.Get("Last-Event-ID"))
	filter := events.Filter{
		SliceID: strings.TrimSpace(q.Get("slice_id")),
		Repo:    strings.TrimSpace(q.Get("repo")),
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	replay, ch, cancel := s.broker.Subscribe(afterSeq, filter)
	defer cancel()

	for _, ev := range replay {
		writeSSEEvent(w, ev)
	}
	flusher.Flush()

	ping := time.NewTicker(20 * time.Second)
	defer ping.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			writeSSEEvent(w, ev)
			flusher.Flush()
		case <-ping.C:
			_, _ = w.Write([]byte(": ping\n\n"))
			flusher.Flush()
		}
	}
}

func parseAfterSeq(queryAfter, headerLastID string) int64 {
	raw := strings.TrimSpace(queryAfter)
	if raw == "" {
		raw = strings.TrimSpace(headerLastID)
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func writeSSEEvent(w http.ResponseWriter, ev events.Event) {
	b, err := json.Marshal(ev)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", ev.Seq, ev.Type, b)
}

func (s *server) handleStats(w http.ResponseWriter, r *http.Request) {
	stats, err := s.store.Stats(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

func (s *server) handleSliceDiagnosis(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sl, err := s.store.GetSlice(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	runs, err := s.store.ListRuns(r.Context(), id, domain.DefaultRunLimit)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, domain.DiagnoseSlice(sl, runs, time.Now().UTC()))
}

func (s *server) handleObserverReport(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	sliceID := q.Get("slice_id")
	limit, err := parseLimit(q.Get("limit"))
	if err != nil {
		writeError(w, err)
		return
	}
	if limit == 0 {
		limit = 100
	} else if limit > domain.MaxRunLimit {
		limit = domain.MaxRunLimit
	}
	runs, err := s.store.ListRuns(r.Context(), sliceID, limit)
	if err != nil {
		writeError(w, err)
		return
	}
	slices, err := s.store.ListSlices(r.Context(), "")
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, observer.AnalyzeWithSlices(runs, slices))
}

func parseTTL(ttlSeconds int, ttlStr string) (time.Duration, error) {
	if strings.TrimSpace(ttlStr) != "" {
		d, err := time.ParseDuration(ttlStr)
		if err != nil {
			return 0, fmt.Errorf("%w: invalid ttl %q", domain.ErrInvalidInput, ttlStr)
		}
		return d, nil
	}
	return domain.ValidateTTLSeconds(ttlSeconds)
}

func parseLimit(raw string) (int, error) {
	if strings.TrimSpace(raw) == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("%w: invalid limit %q", domain.ErrInvalidInput, raw)
	}
	return n, nil
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeJSON(w, http.StatusRequestEntityTooLarge, errorBody("request body exceeds 1 MiB limit"))
			return false
		}
		writeJSON(w, http.StatusBadRequest, errorBody("invalid json body"))
		return false
	}
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeJSON(w, http.StatusRequestEntityTooLarge, errorBody("request body exceeds 1 MiB limit"))
			return false
		}
		writeJSON(w, http.StatusBadRequest, errorBody("invalid json body"))
		return false
	}
	return true
}

func writeError(w http.ResponseWriter, err error) {
	status := statusForError(err)
	if status == http.StatusInternalServerError {
		writeJSON(w, status, errorBody("internal server error"))
		return
	}
	writeJSON(w, status, errorBody(err.Error()))
}

var errorStatusMap = []struct {
	target error
	status int
}{
	{domain.ErrNotFound, http.StatusNotFound},
	{domain.ErrNoReadySlice, http.StatusNotFound},
	{domain.ErrAlreadyExists, http.StatusConflict},
	{domain.ErrAlreadyClaimed, http.StatusConflict},
	{domain.ErrDepsNotMet, http.StatusConflict},
	{domain.ErrInvalidTransition, http.StatusConflict},
	{domain.ErrNotLeaseOwner, http.StatusForbidden},
	{domain.ErrInvalidInput, http.StatusBadRequest},
}

func statusForError(err error) int {
	for _, entry := range errorStatusMap {
		if errors.Is(err, entry.target) {
			return entry.status
		}
	}
	return http.StatusInternalServerError
}

func errorBody(msg string) map[string]string {
	return map[string]string{"error": msg}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
