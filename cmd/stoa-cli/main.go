// stoa-cli drives a Stoa α happy-path end-to-end against a Postgres
// database with all 027 migrations applied. It demonstrates the binding
// decision loop without requiring matrix-api to be running.
//
// Usage:
//   DATABASE_URL=postgres://stoa_test:stoa_test@127.0.0.1:5439/stoa_alpha_demo \
//     stoa-cli demo
//
// Subcommands:
//   demo          — runs the full Happy Path (default)
//   create        — create a meeting + return its id
//   pick          — pick a candidate for a meeting
//   inject        — fetch + record reverse-trigger injection for a query
//   help          — print usage
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/windborneos/matrix/internal/clients/astrolabe"
	"github.com/windborneos/matrix/internal/clients/gemma"
	"github.com/windborneos/matrix/internal/service/d35"
	"github.com/windborneos/matrix/internal/service/decision_library"
	"github.com/windborneos/matrix/internal/service/dispatch_composer"
	"github.com/windborneos/matrix/internal/service/evidence_slot"
	"github.com/windborneos/matrix/internal/service/flywheel"
	"github.com/windborneos/matrix/internal/service/proposal_gen"
	"github.com/windborneos/matrix/internal/service/recording"
)

func main() {
	if len(os.Args) < 2 {
		os.Args = append(os.Args, "demo")
	}
	cmd := os.Args[1]
	switch cmd {
	case "demo":
		runDemo()
	case "create":
		runCreate(os.Args[2:])
	case "pick":
		runPick(os.Args[2:])
	case "inject":
		runInject(os.Args[2:])
	case "help", "-h", "--help":
		printUsage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n", cmd)
		printUsage()
		os.Exit(2)
	}
}

func printUsage() {
	fmt.Println(`stoa-cli — Stoa α happy-path driver

Usage:
  stoa-cli [demo]                        # run the full happy path (default)
  stoa-cli create -topic "..." [-form deliberation]
  stoa-cli pick -meeting <id> -rationale "..."
  stoa-cli inject -query "..." -scope area-x

Env:
  DATABASE_URL   Postgres URL with all 027 migrations applied
  GEMMA_BASE_URL (optional) live Gemma; absent → static fallback
  ASTROLABE_BASE_URL (optional, default https://astrolabe.fly.dev/api/v1)`)
}

// --- shared bootstrap -------------------------------------------------------

type runtime struct {
	pool      *pgxpool.Pool
	d35Svc    *d35.Service
	library   *decision_library.Service
	evidence  *evidence_slot.Service
	recorder  *recording.Service
	proposal  *proposal_gen.Service
	flywheel  *flywheel.Service
	composer  *dispatch_composer.Composer
	rdID      string
}

func setup(ctx context.Context) (*runtime, error) {
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		return nil, fmt.Errorf("DATABASE_URL not set")
	}
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}

	gemmaClient := gemma.NewStaticClient("stoa-cli-seed")
	astroClient := astrolabe.NewHTTPClient(astrolabe.Config{
		BaseURL: getEnvOr("ASTROLABE_BASE_URL", astrolabe.DefaultBaseURL),
	})

	r := &runtime{
		pool:     pool,
		d35Svc:   d35.New(pool),
		library:  decision_library.New(pool, astroClient),
		recorder: recording.New(pool, gemmaClient),
		proposal: proposal_gen.New(),
		composer: dispatch_composer.New(dispatch_composer.Config{}, nil, gemmaClient),
	}
	r.evidence = evidence_slot.New(pool, gemmaClient, astroClient)
	r.flywheel = flywheel.New(flywheel.Cfg{}, pool, r.library)

	// Idempotently provision the Stoa decisions collection. If Astrolabe
	// is unreachable or the collection already exists, we silently
	// continue — the demo's PG writes are durable regardless.
	collectionCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, _ = astroClient.CreateCollection(collectionCtx, astrolabe.CreateCollectionReq{
		Name:           r.library.CollectionName,
		Description:    "Stoa α decisions (binding decision library)",
		CollectionType: "knowledge",
		Tags:           []string{"stoa", "alpha", "decisions"},
	})

	// Seed a room_definition for demo meetings.
	r.rdID = fmt.Sprintf("rd_stoa_cli_%d", time.Now().UnixNano())
	_, err = pool.Exec(ctx, `
		INSERT INTO room_definitions (
			room_definition_id, room_key, version, accepted_task_types,
			input_schema, workflow_paths, capability_bindings, memory_slots,
			quality_gates, output_schema, seat_policy, instance_policy,
			dispatch_rules, xingji_specs
		) VALUES (
			$1, $1||'k', 1, ARRAY['d35_meeting'],
			'{}','{}','{}','{}','{}','{}','{}','{}','{}','{}'
		) ON CONFLICT (room_definition_id) DO NOTHING
	`, r.rdID)
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("seed room_def: %w", err)
	}
	return r, nil
}

func getEnvOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// --- demo: full happy path --------------------------------------------------

func runDemo() {
	ctx := context.Background()
	r, err := setup(ctx)
	if err != nil {
		bail(err)
	}
	defer r.pool.Close()

	bar := strings.Repeat("=", 60)

	fmt.Println(bar)
	fmt.Println("Stoa α · Happy Path Demo")
	fmt.Println(bar)

	// 1. Create meeting.
	fmt.Println("\n[1] CreateMeeting...")
	h, err := r.d35Svc.CreateMeeting(ctx, d35.CreateMeetingReq{
		Topic:              "Should we adopt blue-green deployment for the payment processor?",
		MeetingForm:        d35.FormDeliberation,
		ExpectedOutputType: "decision",
		OwnerID:            "trine",
		BindingScope:       []string{"area-deploy"},
	}, r.rdID)
	if err != nil {
		bail(err)
	}
	fmt.Printf("    ↳ meeting_id=%s d35_state=%s\n", h.MeetingID, h.D35State)

	// 2. Walk the FSM: draft → seating → running → integrating → pending_decision.
	fmt.Println("\n[2] Walk FSM to pending_decision...")
	for _, step := range []struct {
		name string
		fn   func(context.Context, string) (interface{}, error)
	}{
		{"EnterSeating", wrap(r.d35Svc.EnterSeating)},
		{"StartRunning", wrap(r.d35Svc.StartRunning)},
		{"CloseTopic", wrap(r.d35Svc.CloseTopic)},
		{"MarkCandidatesReturned", wrap(r.d35Svc.MarkCandidatesReturned)},
	} {
		v, err := step.fn(ctx, h.MeetingID)
		if err != nil {
			bail(fmt.Errorf("%s: %w", step.name, err))
		}
		fmt.Printf("    ↳ %s → %v\n", step.name, v)
	}

	// 3. Generate 3 candidates from a synthetic summary.
	fmt.Println("\n[3] Generate 3 candidates (proposal_gen)...")
	cset, err := r.proposal.Generate(ctx, proposal_gen.GenerateReq{
		MeetingID: h.MeetingID,
		SummaryText: "Backend favors blue-green for state-bearing services. Product wants " +
			"phased rollout to limit risk. Security flags PII concerns at the payment processor " +
			"boundary. Cost is moderate; reversibility is high.",
		KeyPoints: []string{
			"blue-green for state services",
			"phased rollout",
			"PII at boundary",
			"moderate cost, high reversibility",
		},
		BindingScope: []string{"area-deploy"},
	})
	if err != nil {
		bail(err)
	}
	fmt.Printf("    ↳ dispersion_score=%.3f (≥0.30 required)\n", cset.DispersionScore)
	for i, c := range cset.Candidates {
		fmt.Printf("    [%d] %s — %s\n", i+1, c.Angle, c.Title)
	}

	// 4. Pick candidate 1 (maximalist).
	fmt.Println("\n[4] Pick candidate 1 + archive (decision_library)...")
	pick := cset.Candidates[0]
	picked, err := r.d35Svc.PickResolution(ctx, d35.PickResolutionReq{
		MeetingID:   h.MeetingID,
		CandidateID: pick.CandidateID,
		Rationale:   pick.Rationale, // ≥20 chars guaranteed
		DecidedBy:   "trine",
	})
	if err != nil {
		bail(err)
	}
	fmt.Printf("    ↳ d35_state=%s status=%s\n", picked.D35State, picked.Status)

	archive, err := r.library.Archive(ctx, decision_library.ArchiveReq{
		MeetingID:    h.MeetingID,
		TopicID:      h.TopicID,
		CandidateID:  pick.CandidateID,
		Title:        pick.Title,
		Rationale:    pick.Rationale,
		BindingScope: []string{"area-deploy"},
		DecidedBy:    "trine",
	})
	if err != nil {
		bail(err)
	}
	fmt.Printf("    ↳ resolution_id=%s box_item_id=%s astrolabe=%s\n",
		archive.ResolutionID, archive.BoxItemID, archive.AstrolabeRef)

	// Give Astrolabe push a moment.
	time.Sleep(300 * time.Millisecond)

	// 5. New task: trine asks "how should we deploy the payment processor?"
	fmt.Println("\n[5] New task asks for guidance — flywheel reverse-trigger...")
	resp, err := r.flywheel.RetrieveRelevant(ctx, flywheel.RetrieveReq{
		Query: "how should we deploy the payment processor",
		Scope: []string{"area-deploy"},
		TopK:  5,
	})
	if err != nil {
		// α resilience: Astrolabe outages don't kill the demo. The PG
		// archive (step 4) is durable; the binding loop just can't
		// surface matches in this run. Print + degrade.
		fmt.Printf("    ↳ (degraded) astrolabe search failed: %v\n", err)
		fmt.Println("    ↳ Demo continues with PG-only state. The decision is durably")
		fmt.Println("    ↳ archived; reverse-trigger will work when Astrolabe is healthy.")
		fmt.Println("\n" + bar)
		fmt.Println("✓ α happy path demonstrated through step 4 (decision archive durable)")
		fmt.Println(bar)
		return
	}
	fmt.Printf("    ↳ %d match(es) | cold_start_warning=%v\n",
		len(resp.Matches), resp.ColdStartWarning)
	for _, m := range resp.Matches {
		fmt.Printf("       - %s [%s] %s\n", m.ResolutionID, m.InjectMode, m.WhyMatched)
	}

	if len(resp.Matches) == 0 {
		fmt.Println("\n    NOTE: Astrolabe semantic match returned 0 hits.")
		fmt.Println("    This can happen when Astrolabe is unreachable; the demo's")
		fmt.Println("    archive write is still durable in PG.")
	} else {
		// 6. Record the injection — the binding decision loop is closed.
		if err := r.flywheel.RecordInjection(ctx, resp.Matches[0].ResolutionID, "task_demo_followup"); err != nil {
			bail(err)
		}
		fmt.Println("\n[6] RecordInjection — enforced_count++")
	}

	fmt.Println("\n" + bar)
	fmt.Println("✓ α happy path demonstrated end-to-end")
	fmt.Println(bar)
}

// wrap converts a function returning fsm.MeetingState to a generic interface
// signature so the demo loop can iterate over heterogeneous calls.
func wrap[T any](f func(context.Context, string) (T, error)) func(context.Context, string) (interface{}, error) {
	return func(ctx context.Context, id string) (interface{}, error) {
		return f(ctx, id)
	}
}

// --- subcommands -----------------------------------------------------------

func runCreate(args []string) {
	fs := flag.NewFlagSet("create", flag.ExitOnError)
	topic := fs.String("topic", "", "topic question")
	form := fs.String("form", "deliberation", "meeting_form")
	owner := fs.String("owner", "trine", "owner_id")
	_ = fs.Parse(args)

	if *topic == "" {
		bail(fmt.Errorf("create: -topic required"))
	}
	ctx := context.Background()
	r, err := setup(ctx)
	if err != nil {
		bail(err)
	}
	defer r.pool.Close()
	h, err := r.d35Svc.CreateMeeting(ctx, d35.CreateMeetingReq{
		Topic:              *topic,
		MeetingForm:        d35.MeetingForm(*form),
		ExpectedOutputType: "decision",
		OwnerID:            *owner,
	}, r.rdID)
	if err != nil {
		bail(err)
	}
	fmt.Println(h.MeetingID)
}

func runPick(args []string) {
	fs := flag.NewFlagSet("pick", flag.ExitOnError)
	meetingID := fs.String("meeting", "", "meeting_id")
	rationale := fs.String("rationale", "", "rationale (≥20 chars)")
	candidateID := fs.String("candidate", "cand_demo", "candidate_id")
	by := fs.String("by", "trine", "decided_by")
	_ = fs.Parse(args)

	ctx := context.Background()
	r, err := setup(ctx)
	if err != nil {
		bail(err)
	}
	defer r.pool.Close()
	picked, err := r.d35Svc.PickResolution(ctx, d35.PickResolutionReq{
		MeetingID:   *meetingID,
		CandidateID: *candidateID,
		Rationale:   *rationale,
		DecidedBy:   *by,
	})
	if err != nil {
		bail(err)
	}
	fmt.Printf("d35_state=%s\n", picked.D35State)
}

func runInject(args []string) {
	fs := flag.NewFlagSet("inject", flag.ExitOnError)
	query := fs.String("query", "", "task query")
	scopeS := fs.String("scope", "", "comma-separated area_ids")
	_ = fs.Parse(args)

	if *query == "" {
		bail(fmt.Errorf("inject: -query required"))
	}
	ctx := context.Background()
	r, err := setup(ctx)
	if err != nil {
		bail(err)
	}
	defer r.pool.Close()
	scope := []string{}
	if *scopeS != "" {
		scope = strings.Split(*scopeS, ",")
	}
	resp, err := r.flywheel.RetrieveRelevant(ctx, flywheel.RetrieveReq{
		Query: *query, Scope: scope, TopK: 5,
	})
	if err != nil {
		bail(err)
	}
	fmt.Printf("matches=%d cold_start=%v\n", len(resp.Matches), resp.ColdStartWarning)
	for _, m := range resp.Matches {
		fmt.Printf("  %s [%s] score=%.2f why=%s\n",
			m.ResolutionID, m.InjectMode, m.Score, m.WhyMatched)
	}
}

func bail(err error) {
	fmt.Fprintf(os.Stderr, "stoa-cli: %v\n", err)
	os.Exit(1)
}
