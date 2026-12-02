package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/autox-my/mill/internal/domain"
	"github.com/autox-my/mill/internal/events"
	"github.com/autox-my/mill/internal/httpclient"
)

type stringListFlag []string

func (f *stringListFlag) String() string { return strings.Join(*f, ",") }
func (f *stringListFlag) Set(v string) error {
	for _, part := range strings.Split(v, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			*f = append(*f, trimmed)
		}
	}
	return nil
}

func resolveDelegatedOwner(profileFlag, ownerFlag string) string {
	profile := strings.TrimSpace(profileFlag)
	if profile == "" {
		profile = strings.TrimSpace(os.Getenv("MILL_PROFILE"))
	}
	base := strings.TrimSpace(ownerFlag)
	if base == "" {
		base = strings.TrimSpace(os.Getenv("USER"))
	}
	return domain.FormatDelegatedOwner(profile, base)
}

func resolveActor(actorFlag string) string {
	if trimmed := strings.TrimSpace(actorFlag); trimmed != "" {
		return trimmed
	}
	return strings.TrimSpace(os.Getenv("USER"))
}

func resolveHarness(profileFlag string) string {
	if trimmed := strings.TrimSpace(profileFlag); trimmed != "" {
		return trimmed
	}
	if env := strings.TrimSpace(os.Getenv("MILL_PROFILE")); env != "" {
		return env
	}
	return "cli"
}

func cmdSliceNeeds(dbPath string, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("slice needs", stderr)
	id := fs.String("id", "", "slice id")
	needsCSV := fs.String("needs", "", "comma-separated prerequisite slice IDs (empty clears needs)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	st, ok := openStore(dbPath, stderr)
	if !ok {
		return 1
	}
	defer st.Close()

	updated, err := st.SetSliceNeeds(context.Background(), *id, splitCSV(*needsCSV), time.Now().UTC())
	if err != nil {
		fmt.Fprintf(stderr, "slice needs: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "%s\tneeds=%s\n", updated.ID, strings.Join(updated.Needs, ","))
	return 0
}

func cmdSliceBlock(dbPath string, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("slice block", stderr)
	id := fs.String("id", "", "slice id")
	owner := fs.String("owner", "", "optional lease owner releasing the slice")
	asProfile := fs.String("as", "", "optional agent profile (defaults to MILL_PROFILE)")
	reason := fs.String("reason", "", "human-readable blocker reason")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	st, ok := openStore(dbPath, stderr)
	if !ok {
		return 1
	}
	defer st.Close()

	effOwner := ""
	if strings.TrimSpace(*owner) != "" || strings.TrimSpace(*asProfile) != "" {
		effOwner = resolveDelegatedOwner(*asProfile, *owner)
	}
	blocked, err := st.BlockSlice(context.Background(), *id, effOwner, *reason, time.Now().UTC())
	if err != nil {
		fmt.Fprintf(stderr, "slice block: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "%s\tstate=%s\tblock_reason=%s\n", blocked.ID, blocked.State, blocked.BlockReason)
	return 0
}

func cmdSliceWait(dbPath string, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("slice wait", stderr)
	id := fs.String("id", "", "slice id")
	until := fs.String("until", "", "optional target slice state to wait for")
	afterSeq := fs.Int64("after", 0, "optional SSE event sequence cursor")
	timeout := fs.Duration("timeout", 30*time.Minute, "max wait duration")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if strings.TrimSpace(*id) == "" {
		fmt.Fprintln(stderr, "slice wait: --id is required")
		return 2
	}
	if *until != "" && !domain.ValidState(domain.SliceState(*until)) {
		fmt.Fprintf(stderr, "slice wait: %v\n", domain.UnknownStateError(domain.SliceState(*until)))
		return 2
	}

	st, ok := openStore(dbPath, stderr)
	if !ok {
		return 1
	}
	defer st.Close()

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Fast-path: already in target state.
	if *until != "" {
		sl, err := st.GetSlice(ctx, *id)
		if err != nil {
			fmt.Fprintf(stderr, "slice wait: %v\n", err)
			return 1
		}
		if string(sl.State) == *until {
			return printWaitResult(stdout, stderr, *asJSON, events.Event{
				Type: "slice.state", SliceID: sl.ID, Repo: sl.Repo, State: string(sl.State), Verdict: string(sl.LastVerdict),
			})
		}
	}

	if remote, isRemote := st.(*httpclient.Client); isRemote {
		return waitRemoteSSE(ctx, remote, *id, *until, *afterSeq, *asJSON, stdout, stderr)
	}
	return waitLocalPoll(ctx, st, *id, *until, *asJSON, stdout, stderr)
}

func waitRemoteSSE(ctx context.Context, c *httpclient.Client, sliceID, until string, afterSeq int64, asJSON bool, stdout, stderr io.Writer) int {
	var matched *events.Event
	err := c.StreamEvents(ctx, afterSeq, sliceID, "", func(ev events.Event) bool {
		if until == "" || ev.State == until {
			copyEv := ev
			matched = &copyEv
			return false
		}
		return true
	})
	if matched != nil {
		return printWaitResult(stdout, stderr, asJSON, *matched)
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		fmt.Fprintf(stderr, "slice wait: timed out waiting for %s\n", sliceID)
		return 124
	}
	if err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintf(stderr, "slice wait: %v\n", err)
		return 1
	}
	return 130
}

func waitLocalPoll(ctx context.Context, st millStore, sliceID, until string, asJSON bool, stdout, stderr io.Writer) int {
	initial, err := st.GetSlice(ctx, sliceID)
	if err != nil {
		fmt.Fprintf(stderr, "slice wait: %v\n", err)
		return 1
	}
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				fmt.Fprintf(stderr, "slice wait: timed out waiting for %s\n", sliceID)
				return 124
			}
			return 130
		case <-ticker.C:
			cur, err := st.GetSlice(ctx, sliceID)
			if err != nil {
				continue
			}
			changed := cur.State != initial.State || !cur.UpdatedAt.Equal(initial.UpdatedAt)
			if (until != "" && string(cur.State) == until) || (until == "" && changed) {
				return printWaitResult(stdout, stderr, asJSON, events.Event{
					Type: "slice.updated", SliceID: cur.ID, Repo: cur.Repo, State: string(cur.State), Verdict: string(cur.LastVerdict), Timestamp: cur.UpdatedAt,
				})
			}
		}
	}
}

func printWaitResult(stdout, stderr io.Writer, asJSON bool, ev events.Event) int {
	if asJSON {
		return writeJSON(stdout, stderr, ev)
	}
	fmt.Fprintf(stdout, "%s\t%s\tstate=%s\tverdict=%s", ev.SliceID, ev.Type, ev.State, ev.Verdict)
	if ev.Seq > 0 {
		fmt.Fprintf(stdout, "\tseq=%d", ev.Seq)
	}
	fmt.Fprintln(stdout)
	if ev.Seq > 0 {
		fmt.Fprintf(stdout, "next: mill slice wait --id %s --after %d\n", ev.SliceID, ev.Seq)
	}
	return 0
}

func cmdTail(dbPath string, args []string, _ io.Reader, stdout, stderr io.Writer) int {
	fs := newFlagSet("tail", stderr)
	sliceID := fs.String("slice", "", "optional slice id filter")
	repo := fs.String("repo", "", "optional repository filter")
	afterSeq := fs.Int64("after", 0, "optional sequence cursor to replay from")
	asJSON := fs.Bool("json", false, "output NDJSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	st, ok := openStore(dbPath, stderr)
	if !ok {
		return 1
	}
	defer st.Close()

	remote, ok := st.(*httpclient.Client)
	if !ok {
		fmt.Fprintln(stderr, "tail: requires MILL_URL pointing to a running `mill serve` instance")
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	err := remote.StreamEvents(ctx, *afterSeq, *sliceID, *repo, func(ev events.Event) bool {
		if *asJSON {
			b, _ := json.Marshal(ev)
			fmt.Fprintln(stdout, string(b))
			return true
		}
		fmt.Fprintf(stdout, "#%d\t%s\t%s\tstate=%s\tverdict=%s\tactor=%s\n",
			ev.Seq, ev.Type, ev.SliceID, ev.State, ev.Verdict, ev.Actor)
		return true
	})
	if err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintf(stderr, "tail: %v\n", err)
		return 1
	}
	return 0
}

func cmdSliceRun(dbPath string, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("slice run", stderr)
	id := fs.String("id", "", "slice id (or use --next)")
	next := fs.Bool("next", false, "claim the next ready slice automatically")
	repo := fs.String("repo", "", "optional repo filter when using --next")
	owner := fs.String("owner", "", "lease owner (defaults to $USER)")
	asProfile := fs.String("as", "", "harness profile (defaults to MILL_PROFILE)")
	model := fs.String("model", "", "optional model identifier")
	phase := fs.String("phase", "verify", "run phase")
	ttl := fs.Duration("ttl", 15*time.Minute, "lease TTL (renewed automatically every ttl/3)")
	ready := fs.Bool("ready", false, "advance slice to ready_for_human on exit 0 instead of green")
	var evidence stringListFlag
	fs.Var(&evidence, "evidence", "proof URL or artifact path (repeatable or comma-separated)")

	if err := fs.Parse(args); err != nil {
		return 2
	}
	cmdArgs := fs.Args()
	if len(cmdArgs) == 0 {
		fmt.Fprintln(stderr, "slice run: command is required after -- (e.g. mill slice run --id S-01 -- ./scripts/check.sh)")
		return 2
	}
	if !*next && strings.TrimSpace(*id) == "" {
		fmt.Fprintln(stderr, "slice run: either --id or --next is required")
		return 2
	}

	st, ok := openStore(dbPath, stderr)
	if !ok {
		return 1
	}
	defer st.Close()

	effOwner := resolveDelegatedOwner(*asProfile, *owner)
	if effOwner == "" {
		fmt.Fprintln(stderr, "slice run: --owner or $USER is required")
		return 2
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	sl, err := claimForRun(ctx, st, *next, *repo, *id, effOwner, *ttl)
	if err != nil {
		fmt.Fprintf(stderr, "slice run claim: %v\n", err)
		return 1
	}

	renewCtx, stopRenew := context.WithCancel(ctx)
	renewDone := startLeaseRenewer(renewCtx, st, sl.ID, effOwner, *ttl)

	start := time.Now()
	child := exec.CommandContext(ctx, cmdArgs[0], cmdArgs[1:]...)
	child.Stdout = stdout
	child.Stderr = stderr
	runErr := child.Run()
	durSec := int(time.Since(start).Seconds())

	stopRenew()
	<-renewDone

	exitCode, verdict, nextState, notes := classifyRunOutcome(ctx, runErr, *ready)
	_, recErr := st.RecordRun(context.Background(), domain.RunEvent{
		SliceID:     sl.ID,
		Harness:     resolveHarness(*asProfile),
		Actor:       resolveActor(*owner),
		Model:       *model,
		Phase:       *phase,
		Verdict:     verdict,
		DurationSec: durSec,
		Notes:       notes,
		Evidence:    []string(evidence),
	})
	if recErr != nil {
		fmt.Fprintf(stderr, "slice run record: %v\n", recErr)
	}
	if nextState != "" {
		if _, updErr := st.UpdateSliceState(context.Background(), sl.ID, nextState, verdict, "", time.Now().UTC()); updErr != nil {
			fmt.Fprintf(stderr, "slice run update: %v\n", updErr)
		}
	}
	return exitCode
}

func claimForRun(ctx context.Context, st millStore, next bool, repo, id, owner string, ttl time.Duration) (domain.Slice, error) {
	now := time.Now().UTC()
	if next {
		return st.ClaimNextSlice(ctx, repo, owner, ttl, now)
	}
	return st.ClaimSlice(ctx, id, owner, ttl, now)
}

func startLeaseRenewer(ctx context.Context, st millStore, id, owner string, ttl time.Duration) <-chan struct{} {
	done := make(chan struct{})
	interval := ttl / 3
	if interval < 50*time.Millisecond {
		interval = 50 * time.Millisecond
	}
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				_, _ = st.RenewLease(ctx, id, owner, ttl, time.Now().UTC())
			}
		}
	}()
	return done
}

func classifyRunOutcome(ctx context.Context, runErr error, ready bool) (int, domain.Verdict, domain.SliceState, string) {
	if runErr == nil {
		if ready {
			return 0, domain.VerdictGreen, domain.StateReadyForHuman, "command exited 0"
		}
		return 0, domain.VerdictGreen, domain.StateGreen, "command exited 0"
	}
	if ctx.Err() != nil {
		return 130, domain.VerdictUndecidable, "", "command interrupted"
	}
	var exitErr *exec.ExitError
	if errors.As(runErr, &exitErr) {
		code := exitErr.ExitCode()
		return code, domain.VerdictRed, domain.StateRed, fmt.Sprintf("command exited %d", code)
	}
	return 1, domain.VerdictRed, domain.StateRed, runErr.Error()
}
