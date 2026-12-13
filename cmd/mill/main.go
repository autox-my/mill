// Command mill is the CLI for the headless Slice Board and Run Ledger.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/autox-my/mill/internal/domain"
	"github.com/autox-my/mill/internal/events"
	"github.com/autox-my/mill/internal/httpapi"
	"github.com/autox-my/mill/internal/httpclient"
	"github.com/autox-my/mill/internal/ingest"
	"github.com/autox-my/mill/internal/mcp"
	"github.com/autox-my/mill/internal/observer"
	"github.com/autox-my/mill/internal/store"
	"github.com/autox-my/mill/internal/webhooks"
	"github.com/autox-my/mill/internal/webui"
)

const (
	defaultDBPath   = ".mill/mill.db"
	defaultHTTPAddr = "127.0.0.1:8080"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	return runWithIO(args, os.Stdin, stdout, stderr)
}

type commandFunc func(dbPath string, args []string, stdin io.Reader, stdout, stderr io.Writer) int

func commandTable() map[string]commandFunc {
	return map[string]commandFunc{
		"init": func(dbPath string, _ []string, _ io.Reader, stdout, stderr io.Writer) int {
			return cmdInit(dbPath, stdout, stderr)
		},
		"slice": func(dbPath string, args []string, _ io.Reader, stdout, stderr io.Writer) int {
			return cmdSlice(dbPath, args, stdout, stderr)
		},
		"run": func(dbPath string, args []string, _ io.Reader, stdout, stderr io.Writer) int {
			return cmdRun(dbPath, args, stdout, stderr)
		},
		"stats": func(dbPath string, args []string, _ io.Reader, stdout, stderr io.Writer) int {
			return cmdStats(dbPath, args, stdout, stderr)
		},
		"mcp":     cmdMCP,
		"serve":   cmdServe,
		"ingest":  cmdIngest,
		"improve": cmdImprove,
		"tail":    cmdTail,
	}
}

func runWithIO(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	dbPath, rest, err := extractDBFlag(args)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if len(rest) == 0 {
		printUsage(stderr)
		return 2
	}
	if rest[0] == "-h" || rest[0] == "--help" || rest[0] == "help" {
		printUsage(stdout)
		return 0
	}
	fn, ok := commandTable()[rest[0]]
	if !ok {
		fmt.Fprintf(stderr, "unknown command %q\n", rest[0])
		printUsage(stderr)
		return 2
	}
	return fn(dbPath, rest[1:], stdin, stdout, stderr)
}

func extractDBFlag(args []string) (string, []string, error) {
	dbPath := os.Getenv("MILL_DB")
	if dbPath == "" {
		dbPath = defaultDBPath
	}
	var rest []string
	for i := 0; i < len(args); i++ {
		if args[i] == "--db" {
			if i+1 >= len(args) {
				return "", nil, fmt.Errorf("--db requires a value")
			}
			dbPath = args[i+1]
			i++
			continue
		}
		if strings.HasPrefix(args[i], "--db=") {
			dbPath = strings.TrimPrefix(args[i], "--db=")
			continue
		}
		rest = append(rest, args[i])
	}
	return dbPath, rest, nil
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, "usage: mill [--db <path>] <init|slice|run|stats|mcp|serve|ingest|improve|tail>")
}

type millStore interface {
	httpapi.Store
	Close() error
}

func openLocalStore(dbPath string, stderr io.Writer) (*store.Store, bool) {
	st, err := store.Open(dbPath)
	if err != nil {
		fmt.Fprintf(stderr, "open store: %v\n", err)
		return nil, false
	}
	return st, true
}

func openStore(dbPath string, stderr io.Writer) (millStore, bool) {
	if baseURL := strings.TrimSpace(os.Getenv("MILL_URL")); baseURL != "" {
		c, err := httpclient.New(baseURL, os.Getenv("MILL_API_TOKEN"))
		if err != nil {
			fmt.Fprintf(stderr, "open remote store: %v\n", err)
			return nil, false
		}
		return c, true
	}
	return openLocalStore(dbPath, stderr)
}

func cmdInit(dbPath string, stdout, stderr io.Writer) int {
	st, ok := openLocalStore(dbPath, stderr)
	if !ok {
		return 1
	}
	_ = st.Close()
	fmt.Fprintf(stdout, "initialized mill store at %s\n", dbPath)
	return 0
}

func cmdSlice(dbPath string, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: mill slice <create|list|claim|renew|needs|block|update|wait|run> [flags]")
		return 2
	}
	switch args[0] {
	case "create":
		return cmdSliceCreate(dbPath, args[1:], stdout, stderr)
	case "list":
		return cmdSliceList(dbPath, args[1:], stdout, stderr)
	case "claim":
		return cmdSliceLease(dbPath, args[1:], true, stdout, stderr)
	case "renew":
		return cmdSliceLease(dbPath, args[1:], false, stdout, stderr)
	case "needs":
		return cmdSliceNeeds(dbPath, args[1:], stdout, stderr)
	case "block":
		return cmdSliceBlock(dbPath, args[1:], stdout, stderr)
	case "update":
		return cmdSliceUpdate(dbPath, args[1:], stdout, stderr)
	case "wait":
		return cmdSliceWait(dbPath, args[1:], stdout, stderr)
	case "run":
		return cmdSliceRun(dbPath, args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown slice subcommand %q\n", args[0])
		return 2
	}
}

func cmdSliceCreate(dbPath string, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("slice create", stderr)
	id := fs.String("id", "", "slice id")
	repo := fs.String("repo", "", "repository")
	title := fs.String("title", "", "slice title")
	kind := fs.String("kind", "", "optional slice kind (feature, freshness, maintenance)")
	idempotent := fs.Bool("idempotent", false, "succeed cleanly if slice id already exists")
	claimsCSV := fs.String("claims", "", "comma-separated claim IDs")
	needsCSV := fs.String("needs", "", "comma-separated prerequisite slice IDs")
	branch := fs.String("branch", "", "git branch")
	lockPath := fs.String("lock", "", "intent lock path")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	st, ok := openStore(dbPath, stderr)
	if !ok {
		return 1
	}
	defer st.Close()

	sl := domain.Slice{
		ID:         *id,
		Repo:       *repo,
		Title:      *title,
		Kind:       domain.SliceKind(*kind),
		Claims:     splitCSV(*claimsCSV),
		Needs:      splitCSV(*needsCSV),
		Branch:     *branch,
		IntentLock: *lockPath,
	}
	if err := st.CreateSlice(context.Background(), sl); err != nil {
		if *idempotent && errors.Is(err, domain.ErrAlreadyExists) {
			fmt.Fprintf(stdout, "slice %s already exists\n", sl.ID)
			return 0
		}
		fmt.Fprintf(stderr, "slice create: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "created slice %s\n", sl.ID)
	return 0
}

func cmdSliceList(dbPath string, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("slice list", stderr)
	state := fs.String("state", "", "filter by state")
	kind := fs.String("kind", "", "optional kind filter (feature, freshness, maintenance)")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	var kindFilter domain.SliceKind
	if strings.TrimSpace(*kind) != "" {
		norm, err := domain.NormalizeKind(domain.SliceKind(*kind))
		if err != nil {
			fmt.Fprintf(stderr, "slice list: %v\n", err)
			return 1
		}
		kindFilter = norm
	}

	st, ok := openStore(dbPath, stderr)
	if !ok {
		return 1
	}
	defer st.Close()

	slices, err := st.ListSlices(context.Background(), *state)
	if err != nil {
		fmt.Fprintf(stderr, "slice list: %v\n", err)
		return 1
	}
	if kindFilter != "" {
		filtered := make([]domain.Slice, 0, len(slices))
		for _, sl := range slices {
			if sl.Kind == kindFilter {
				filtered = append(filtered, sl)
			}
		}
		slices = filtered
	}
	if *asJSON {
		return writeJSON(stdout, stderr, slices)
	}
	for _, sl := range slices {
		fmt.Fprintf(stdout, "%s\t%s\t%s\towner=%s\tverdict=%s\trisk=%s\t%s\n",
			sl.ID, sl.State, sl.Repo, sl.Owner, sl.LastVerdict, sl.Risk, sl.Title)
	}
	return 0
}

func cmdSliceLease(dbPath string, args []string, isClaim bool, stdout, stderr io.Writer) int {
	name := "slice renew"
	if isClaim {
		name = "slice claim"
	}
	fs := newFlagSet(name, stderr)
	id := fs.String("id", "", "slice id")
	owner := fs.String("owner", "", "owner id")
	asProfile := fs.String("as", "", "optional agent profile (defaults to MILL_PROFILE)")
	ttl := fs.Duration("ttl", 30*time.Minute, "lease duration")
	next := fs.Bool("next", false, "claim the oldest ready slice (claim only)")
	repo := fs.String("repo", "", "optional repo filter when using --next")
	kind := fs.String("kind", "", "optional kind filter when using --next (feature, freshness, maintenance)")
	waitDur := fs.Duration("wait", 0, "optional duration to wait for a ready slice when using --next")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	st, ok := openStore(dbPath, stderr)
	if !ok {
		return 1
	}
	defer st.Close()

	effOwner := resolveDelegatedOwner(*asProfile, *owner)
	var (
		sl  domain.Slice
		err error
	)
	now := time.Now().UTC()
	if isClaim && *next {
		sl, err = claimNextWithWait(context.Background(), st, *repo, domain.SliceKind(*kind), effOwner, *ttl, *waitDur)
	} else if isClaim {
		sl, err = st.ClaimSlice(context.Background(), *id, effOwner, *ttl, now)
	} else {
		sl, err = st.RenewLease(context.Background(), *id, effOwner, *ttl, now)
	}
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", name, err)
		return 1
	}
	fmt.Fprintf(stdout, "%s\towner=%s\tattempt=%d\texpires=%s\n",
		sl.ID, sl.Owner, sl.Attempt, sl.LeaseExpiresAt.Format(time.RFC3339))
	return 0
}

type kindClaimer interface {
	ClaimNextSliceWithKind(ctx context.Context, repo string, kind domain.SliceKind, owner string, ttl time.Duration, now time.Time) (domain.Slice, error)
}

func claimNextOnce(ctx context.Context, st millStore, repo string, kind domain.SliceKind, owner string, ttl time.Duration) (domain.Slice, error) {
	if kc, ok := st.(kindClaimer); ok && strings.TrimSpace(string(kind)) != "" {
		return kc.ClaimNextSliceWithKind(ctx, repo, kind, owner, ttl, time.Now().UTC())
	}
	return st.ClaimNextSlice(ctx, repo, owner, ttl, time.Now().UTC())
}

func claimNextWithWait(ctx context.Context, st millStore, repo string, kind domain.SliceKind, owner string, ttl, waitDur time.Duration) (domain.Slice, error) {
	sl, err := claimNextOnce(ctx, st, repo, kind, owner, ttl)
	if err == nil || !errors.Is(err, domain.ErrNoReadySlice) || waitDur <= 0 {
		return sl, err
	}
	waitCtx, cancel := context.WithTimeout(ctx, waitDur)
	defer cancel()
	ticker := time.NewTicker(300 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-waitCtx.Done():
			return domain.Slice{}, domain.ErrNoReadySlice
		case <-ticker.C:
			sl, err := claimNextOnce(waitCtx, st, repo, kind, owner, ttl)
			if err == nil || !errors.Is(err, domain.ErrNoReadySlice) {
				return sl, err
			}
		}
	}
}

func cmdSliceUpdate(dbPath string, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("slice update", stderr)
	id := fs.String("id", "", "slice id")
	branch := fs.String("branch", "", "optional git branch to extract slice id (e.g. feature/s-01-foo -> S-01)")
	state := fs.String("state", "", "next state")
	verdict := fs.String("verdict", "", "optional verdict")
	risk := fs.String("risk", "", "optional merge risk (low|medium|high)")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	st, ok := openStore(dbPath, stderr)
	if !ok {
		return 1
	}
	defer st.Close()

	resolvedID := ingest.ResolveSliceID(*id, *branch)
	sl, err := st.UpdateSliceState(context.Background(), resolvedID, domain.SliceState(*state), domain.Verdict(*verdict), domain.RiskLevel(*risk), time.Now().UTC())
	if err != nil {
		fmt.Fprintf(stderr, "slice update: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "%s\tstate=%s\tverdict=%s\trisk=%s\n", sl.ID, sl.State, sl.LastVerdict, sl.Risk)
	return 0
}

func cmdRun(dbPath string, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: mill run <record|list> [flags]")
		return 2
	}
	switch args[0] {
	case "record":
		return cmdRunRecord(dbPath, args[1:], stdout, stderr)
	case "list":
		return cmdRunList(dbPath, args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown run subcommand %q\n", args[0])
		return 2
	}
}

func cmdRunRecord(dbPath string, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("run record", stderr)
	sliceID := fs.String("slice", "", "slice id")
	harness := fs.String("harness", "", "harness name")
	actor := fs.String("actor", "", "optional authorizing human/service actor")
	model := fs.String("model", "", "model name")
	phase := fs.String("phase", "", "sdls phase")
	verdict := fs.String("verdict", "", "verdict")
	duration := fs.Int("duration", 0, "duration seconds")
	tokensIn := fs.Int("tokens-in", 0, "input tokens consumed")
	tokensOut := fs.Int("tokens-out", 0, "output tokens generated")
	costUSD := fs.Float64("cost-usd", 0, "run cost in USD")
	amendments := fs.Int("amendments", 0, "amendment count")
	findings := fs.Int("findings", 0, "footprint findings")
	reqDiff := fs.String("req-diff", "", "req diff direction")
	notes := fs.String("notes", "", "notes")
	var evidence stringListFlag
	fs.Var(&evidence, "evidence", "proof URL or artifact path (repeatable or comma-separated)")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	st, ok := openStore(dbPath, stderr)
	if !ok {
		return 1
	}
	defer st.Close()

	ev, err := st.RecordRun(context.Background(), domain.RunEvent{
		SliceID:           *sliceID,
		Harness:           *harness,
		Actor:             *actor,
		Model:             *model,
		Phase:             *phase,
		Verdict:           domain.Verdict(*verdict),
		DurationSec:       *duration,
		TokensIn:          *tokensIn,
		TokensOut:         *tokensOut,
		CostUSD:           *costUSD,
		Amendments:        *amendments,
		FootprintFindings: *findings,
		ReqDiffDirection:  *reqDiff,
		Notes:             *notes,
		Evidence:          []string(evidence),
	})
	if err != nil {
		fmt.Fprintf(stderr, "run record: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "recorded run #%d for %s (%s %s)\n", ev.ID, ev.SliceID, ev.Phase, ev.Verdict)
	return 0
}

func cmdRunList(dbPath string, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("run list", stderr)
	sliceID := fs.String("slice", "", "filter by slice id")
	limit := fs.Int("limit", 20, "max rows")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	st, ok := openStore(dbPath, stderr)
	if !ok {
		return 1
	}
	defer st.Close()

	runs, err := st.ListRuns(context.Background(), *sliceID, *limit)
	if err != nil {
		fmt.Fprintf(stderr, "run list: %v\n", err)
		return 1
	}
	if *asJSON {
		return writeJSON(stdout, stderr, runs)
	}
	for _, r := range runs {
		fmt.Fprintf(stdout, "#%d\t%s\t%s\t%s\t%s\tamendments=%d\tfindings=%d\n",
			r.ID, r.SliceID, r.Harness, r.Phase, r.Verdict, r.Amendments, r.FootprintFindings)
	}
	return 0
}

func cmdStats(dbPath string, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("stats", stderr)
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	st, ok := openStore(dbPath, stderr)
	if !ok {
		return 1
	}
	defer st.Close()

	summary, err := st.Stats(context.Background())
	if err != nil {
		fmt.Fprintf(stderr, "stats: %v\n", err)
		return 1
	}
	if *asJSON {
		return writeJSON(stdout, stderr, summary)
	}
	cleanPass := "n/a"
	if summary.Pulse.CleanPassRate != nil {
		cleanPass = fmt.Sprintf("%.1f%%", *summary.Pulse.CleanPassRate)
	}
	fmt.Fprintf(stdout, "slices: %d | runs: %d (GREEN=%d, RED=%d) | clean_pass_7d=%s | merged_7d=%d | amendments: %d | findings: %d | tokens: %d | cost=$%.4f | merged=%d avg_cycle=%.0fs\n",
		summary.TotalSlices, summary.TotalRuns, summary.GreenRuns, summary.RedRuns, cleanPass, summary.Pulse.Merged7d, summary.TotalAmendments, summary.TotalFindings,
		summary.TotalTokensIn+summary.TotalTokensOut, summary.TotalCostUSD, summary.CycleTime.MergedCount, summary.CycleTime.AvgSec)
	return 0
}

func cmdMCP(dbPath string, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := newFlagSet("mcp", stderr)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	st, ok := openStore(dbPath, stderr)
	if !ok {
		return 1
	}
	defer st.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	srv := mcp.NewServer(st)
	if err := srv.Serve(ctx, stdin, stdout); err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintf(stderr, "mcp: %v\n", err)
		return 1
	}
	return 0
}

func cmdServe(dbPath string, args []string, _ io.Reader, stdout, stderr io.Writer) int {
	fs := newFlagSet("serve", stderr)
	defaultAddr := strings.TrimSpace(os.Getenv("MILL_ADDR"))
	if defaultAddr == "" {
		defaultAddr = defaultHTTPAddr
	}
	addr := fs.String("addr", defaultAddr, "HTTP listen address")
	defaultTS := envBool("MILL_TAILSCALE_AUTH")
	tailscaleAuth := fs.Bool("tailscale-auth", defaultTS, "trust Tailscale-User-Login headers on loopback (behind tailscale serve)")
	tailscaleUsers := fs.String("tailscale-users", strings.TrimSpace(os.Getenv("MILL_TAILSCALE_USERS")), "optional comma-separated allowlist of Tailscale logins")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	token := strings.TrimSpace(os.Getenv("MILL_API_TOKEN"))
	if token == "" {
		fmt.Fprintln(stderr, "serve: MILL_API_TOKEN is required")
		return 1
	}
	st, ok := openLocalStore(dbPath, stderr)
	if !ok {
		return 1
	}
	defer st.Close()

	whStore, err := webhooks.OpenDeliveryStore(dbPath)
	if err != nil {
		fmt.Fprintf(stderr, "serve: open webhook delivery store: %v\n", err)
		return 1
	}
	defer whStore.Close()

	broker := events.NewBroker(0)
	srv := &http.Server{
		Addr: *addr,
		Handler: httpapi.NewHandlerWithConfig(httpapi.Config{
			Store:                 st,
			APIToken:              token,
			UIHandler:             webui.Handler(),
			WebhookHandler:        webhooks.NewHandler(webhooks.LoadConfigFromEnv(st, whStore)),
			Broker:                broker,
			TrustTailscaleHeaders: *tailscaleAuth,
			TailscaleAllowedUsers: splitCSV(*tailscaleUsers),
		}),
		ReadHeaderTimeout: 10 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	fmt.Fprintf(stdout, "listening on %s\n", *addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintf(stderr, "serve: %v\n", err)
		return 1
	}
	return 0
}

func cmdIngest(dbPath string, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := newFlagSet("ingest", stderr)
	source := fs.String("source", "", "source format (intentgate|req-diff|check)")
	sliceID := fs.String("slice", "", "slice id")
	branch := fs.String("branch", "", "optional git branch to extract slice id (e.g. feature/s-01-foo -> S-01)")
	harness := fs.String("harness", "", "harness name")
	model := fs.String("model", "", "model name")
	phase := fs.String("phase", "verify", "sdls phase")
	duration := fs.Int("duration", 0, "duration seconds")
	filePath := fs.String("file", "", "optional input file path (defaults to stdin)")
	dryRun := fs.Bool("dry-run", false, "parse and print JSON without writing to store")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	raw, err := readIngestInput(*filePath, stdin)
	if err != nil {
		fmt.Fprintf(stderr, "ingest: %v\n", err)
		return 1
	}
	resolvedSlice := ingest.ResolveSliceID(*sliceID, *branch)
	ev, err := ingest.Parse(*source, ingest.Meta{
		SliceID:     resolvedSlice,
		Harness:     *harness,
		Model:       *model,
		Phase:       *phase,
		DurationSec: *duration,
	}, raw)
	if err != nil {
		fmt.Fprintf(stderr, "ingest: %v\n", err)
		return 1
	}
	if *dryRun {
		return writeJSON(stdout, stderr, ev)
	}
	return persistRunEvent(dbPath, ev, stdout, stderr)
}

func readIngestInput(filePath string, stdin io.Reader) ([]byte, error) {
	if strings.TrimSpace(filePath) != "" {
		return os.ReadFile(filePath)
	}
	return io.ReadAll(stdin)
}

func persistRunEvent(dbPath string, ev domain.RunEvent, stdout, stderr io.Writer) int {
	st, ok := openStore(dbPath, stderr)
	if !ok {
		return 1
	}
	defer st.Close()

	recorded, err := st.RecordRun(context.Background(), ev)
	if err != nil {
		fmt.Fprintf(stderr, "ingest record: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "recorded run #%d for %s (%s %s)\n", recorded.ID, recorded.SliceID, recorded.Phase, recorded.Verdict)
	return 0
}

func cmdImprove(dbPath string, args []string, _ io.Reader, stdout, stderr io.Writer) int {
	fs := newFlagSet("improve", stderr)
	sliceID := fs.String("slice", "", "optional slice id filter")
	limit := fs.Int("limit", 100, "max run events to analyze")
	reportOnly := fs.Bool("report-only", false, "output ledger analysis JSON without calling LLM")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	report, ok := buildObserverReport(dbPath, *sliceID, *limit, stderr)
	if !ok {
		return 1
	}
	if *reportOnly {
		return writeJSON(stdout, stderr, report)
	}

	cfg, err := observer.LoadConfigFromEnv()
	if err != nil {
		fmt.Fprintf(stderr, "improve: %v\n", err)
		return 1
	}
	client, err := observer.NewClient(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "improve: %v\n", err)
		return 1
	}
	prop, err := client.Propose(context.Background(), report)
	if err != nil {
		fmt.Fprintf(stderr, "improve: %v\n", err)
		return 1
	}
	return writeJSON(stdout, stderr, prop)
}

func buildObserverReport(dbPath, sliceID string, limit int, stderr io.Writer) (observer.Report, bool) {
	st, ok := openStore(dbPath, stderr)
	if !ok {
		return observer.Report{}, false
	}
	defer st.Close()

	ctx := context.Background()
	runs, err := st.ListRuns(ctx, sliceID, limit)
	if err != nil {
		fmt.Fprintf(stderr, "improve list runs: %v\n", err)
		return observer.Report{}, false
	}
	slices, err := st.ListSlices(ctx, "")
	if err != nil {
		fmt.Fprintf(stderr, "improve list slices: %v\n", err)
		return observer.Report{}, false
	}
	return observer.AnalyzeWithSlices(runs, slices), true
}

func newFlagSet(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	return fs
}

func writeJSON(stdout, stderr io.Writer, v any) int {
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		fmt.Fprintf(stderr, "encode json: %v\n", err)
		return 1
	}
	return 0
}

func envBool(key string) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	return v == "1" || v == "true" || v == "yes"
}

func splitCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	var out []string
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
