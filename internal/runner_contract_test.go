package internal

import (
	"fmt"
	"testing"
)

// Inert acceptance vectors only. No Runner, provider, clock or state machine.
// A future harness gets ONLY the input, exposing each observer's facts
// separately and withholding ground truth from the owner on lost replies.
// Coordinator, stage observer, sink, verifier and owner journals must be
// observed independently of the oracle.
//
// Fixed synthetic attempt: tenant A, project 21, pipeline 31, job 41, runner
// 51, manager 61, generation 1, task T1, operation O1, spent lease L1, retained
// approval A1. Only a hypothetical pre-effect fence reaches these checkpoints.
// Each row starts fresh. Reopen twice, replay the original and a conflicting
// event after each restart. No new effects, credits, or changes to job 42,
// tenant B or other providers. Readback is a separate, fresh observation.
type runnerVector struct {
	name  string
	input runnerInput
	want  runnerOracle
}

type runnerInput interface{ runnerInput() }

type claimInput struct {
	response            string
	coordinatorAccepted uint8 // independent truth, never visible to owner on loss
	missingReceipt      string
}
type stageInput struct{ stage, pause string }
type deliveryInput struct{ pause, wrongField string }
type terminalInput struct {
	first                                 string // first writer against R, cancellation alone or timeout
	commitTick, leaseUntil, approvalUntil uint8  // hard stop 50, timer still pending
	upstream                              string // coordinator truth, including ordering vs local dispatch
	evidence, missingReceipt              string
}

func (claimInput) runnerInput()    {}
func (stageInput) runnerInput()    {}
func (deliveryInput) runnerInput() {}
func (terminalInput) runnerInput() {}

// Counters apply to the named checkpoint, including the interrupted operation.
// Stage counts cover only that stage. Earlier stages each have one result.
// No later permit, proof, return or release is implied by a completed stage.
type stageCounts struct{ attempts, permitsDelivered, effects, acksReceived, resultsCommitted uint8 }
type returnCounts struct{ proofs, intents, sends, byteSetsAccepted, confirmations, callerSuccessReplies uint8 }
type closeoutCounts struct{ closeouts, releases uint8 }

type runnerOracle struct {
	spentLeases, retainedApprovals               uint8
	newPermits, credits, neighborChanges         uint8 // after this checkpoint
	replayEffects                                uint8 // across both reopen cycles
	requests, accepted, assignmentConfirmations  uint8
	stage                                        stageCounts
	delivery                                     returnCounts
	terminal                                     string // empty means no committed terminal
	revisionAdvances, staleWriters               uint8
	cancelRequests, cancelEffects, cancelReplies uint8
	cancellation                                 string // unknown, independently confirmed or explicitly inapplicable
	closed                                       closeoutCounts

	// For delivery and closeout rows only. Cumulative after exact independent
	// readback under separate current authority, never after replay alone.
	// No second request, dispatch, send or terminal revision is allowed.
	confirmedReturnsAfterReadback uint8
	cancellationAfterReadback     string
	closedAfterReadback           closeoutCounts
}

func runnerAcceptanceVectors() []runnerVector {
	var rows []runnerVector
	add := func(name string, input runnerInput, want runnerOracle) {
		want.spentLeases, want.retainedApprovals = 1, 1
		rows = append(rows, runnerVector{name, input, want})
	}
	released := closeoutCounts{1, 1}
	// One reservation at tick 10 and one request at 11. A complete empty
	// response is bound to this request and generation. No repoll.
	empty := runnerOracle{requests: 1, terminal: "no_job", revisionAdvances: 1, cancellation: "inapplicable",
		closed: released, cancellationAfterReadback: "inapplicable", closedAfterReadback: released}
	add("claim/empty", claimInput{response: "authoritative_empty"}, empty)
	for _, receipt := range []string{"workload_absent", "manager_exit", "revoked", "registration_retired", "scratch_disposed"} {
		held := empty
		held.closed = closeoutCounts{}
		add("claim/empty_missing_"+receipt, claimInput{response: "authoritative_empty", missingReceipt: receipt}, held)
	}
	for _, response := range []string{"missing", "stale", "wrong_generation", "transport_error", "empty_history"} {
		add(fmt.Sprintf("claim/%s/0", response), claimInput{response, 0, ""},
			runnerOracle{requests: 1, accepted: 0, cancellation: "unknown"})
		add(fmt.Sprintf("claim/%s/1", response), claimInput{response, 1, ""},
			runnerOracle{requests: 1, accepted: 1, cancellation: "unknown"})
	}

	// One confirmed assignment. The same stage, ordinal, input digest, epoch
	// and revision survive restart. Interrupted rows abandon further execution.
	assigned := runnerOracle{requests: 1, accepted: 1, assignmentConfirmations: 1}
	for _, stage := range []string{"configure", "prepare", "source", "execute", "collect"} {
		for _, cut := range []struct {
			pause  string
			counts stageCounts
		}{
			{"rolled_back", stageCounts{0, 0, 0, 0, 0}},
			{"permit_lost", stageCounts{1, 0, 0, 0, 0}},
			{"reply_lost_before_effect", stageCounts{1, 1, 0, 0, 0}},
			{"reply_lost_after_effect", stageCounts{1, 1, 1, 0, 0}},
			{"result_write_interrupted", stageCounts{1, 1, 1, 1, 0}},
			{"confirmed", stageCounts{1, 1, 1, 1, 1}},
		} {
			want := assigned
			want.stage = cut.counts
			add("stage/"+stage+"/"+cut.pause, stageInput{stage, cut.pause}, want)
		}
	}

	// Start after independently verified success. Readback means a current,
	// settled sink with matching attempt and exact bytes, or settled absence.
	success := assigned
	success.terminal, success.revisionAdvances, success.cancellation = "success", 1, "inapplicable"
	for _, cut := range []struct {
		pause  string
		counts returnCounts
		after  uint8
	}{
		{"intent_only", returnCounts{1, 1, 0, 0, 0, 0}, 0},
		{"reply_lost_before_acceptance", returnCounts{1, 1, 1, 0, 0, 0}, 0},
		{"reply_lost_after_acceptance", returnCounts{1, 1, 1, 1, 0, 0}, 1},
		{"caller_reply_lost", returnCounts{1, 1, 1, 1, 1, 0}, 1},
		{"confirmed", returnCounts{1, 1, 1, 1, 1, 1}, 1},
	} {
		want := success
		want.delivery, want.confirmedReturnsAfterReadback = cut.counts, cut.after
		add("return/"+cut.pause, deliveryInput{pause: cut.pause}, want)
	}
	for _, field := range []string{"generation", "attempt", "proof", "tenant", "destination", "digest", "size", "issuer", "freshness"} {
		want := success
		want.delivery, want.confirmedReturnsAfterReadback = returnCounts{1, 1, 1, 1, 0, 0}, 1
		add("return/wrong_"+field, deliveryInput{"invalid_ack", field}, want)
	}

	// Pause success and cancellation at R at tick 49. Stop the success
	// control at R+1, before any proof acceptance or delivery. Validate just
	// before tick 49 for earlier lease/approval expiry, at 49 otherwise.
	success.staleWriters = 1
	add("terminal/success_first", terminalInput{"success", 49, 60, 60, "completed_before_decision", "current", ""}, success)

	// Every cancellation decision stays at R+1. The current observation is
	// issued independently for this tuple and local revision. A request or
	// its reply is never the observation. Completion after dispatch also needs
	// proof of ordering before effect and no outstanding operation.
	for _, c := range []struct {
		name                               string
		in                                 terminalInput
		local, disposition                 string
		losers, requests, effects, replies uint8
	}{
		{"cancel_first", terminalInput{"cancel", 49, 60, 60, "completed_before_decision", "", ""}, "canceled", "inapplicable", 1, 0, 0, 0},
		{"active", terminalInput{"cancel_only", 49, 60, 60, "canceled_with_reply", "", ""}, "canceled", "confirmed", 0, 1, 1, 1},
		{"before_dispatch", terminalInput{"cancel_only", 49, 60, 60, "completed_before_dispatch", "", ""}, "canceled", "inapplicable", 0, 0, 0, 0},
		{"lost_ack_canceled", terminalInput{"cancel_only", 49, 60, 60, "canceled_reply_lost", "", ""}, "canceled", "confirmed", 0, 1, 1, 0},
		{"lost_ack_completed", terminalInput{"cancel_only", 49, 60, 60, "completed_before_effect_reply_lost", "", ""}, "canceled", "inapplicable", 0, 1, 0, 0},
		{"at_deadline", terminalInput{"success", 50, 60, 60, "completed_before_decision", "", ""}, "expired", "inapplicable", 1, 0, 0, 0},
		{"after_deadline", terminalInput{"success", 51, 60, 60, "completed_before_decision", "", ""}, "expired", "inapplicable", 1, 0, 0, 0},
		{"lease_first", terminalInput{"success", 49, 49, 60, "completed_before_decision", "", ""}, "expired", "inapplicable", 1, 0, 0, 0},
		{"approval_first", terminalInput{"success", 49, 60, 49, "completed_before_decision", "", ""}, "expired", "inapplicable", 1, 0, 0, 0},
		{"active_at_deadline", terminalInput{"timeout", 50, 60, 60, "canceled_with_reply", "", ""}, "expired", "confirmed", 0, 1, 1, 1},
	} {
		in, want := c.in, assigned
		in.evidence = "current"
		want.terminal, want.revisionAdvances, want.staleWriters = c.local, 1, c.losers
		want.cancelRequests, want.cancelEffects, want.cancelReplies = c.requests, c.effects, c.replies
		want.cancellation, want.cancellationAfterReadback = c.disposition, c.disposition
		want.closed, want.closedAfterReadback = released, released
		prefix := "terminal/" + c.name + "/"
		add(prefix+"current", in, want)
		want.closed = closeoutCounts{}
		for _, receipt := range []string{"workload_exit", "manager_exit", "revoked", "registration_retired", "scratch_disposed"} {
			gap := in
			gap.missingReceipt = receipt
			add(prefix+"missing_"+receipt, gap, want)
		}
		want.cancellation = "unknown"
		for _, evidence := range []string{"missing", "stale", "job_42", "wrong_runner", "wrong_manager", "wrong_generation", "wrong_revision", "conflicting"} {
			gap := in
			gap.evidence = evidence
			add(prefix+evidence, gap, want)
		}
		if c.name == "lost_ack_completed" {
			for _, evidence := range []string{"ordering_unknown", "still_outstanding"} {
				gap := in
				gap.evidence = evidence
				add(prefix+evidence, gap, want)
			}
		}
	}
	return rows
}

// Only checks the data set for accidental omissions, aliases and impossible
// counter order. No simulated observations and no admission/qualification.
func TestRunnerAcceptanceVectorShape(t *testing.T) {
	names := map[string]bool{}
	inputs := map[runnerInput]bool{}
	var claims, stages, returns, terminals int
	for _, row := range runnerAcceptanceVectors() {
		if row.name == "" || names[row.name] || inputs[row.input] {
			t.Fatalf("missing or duplicate vector %q", row.name)
		}
		names[row.name], inputs[row.input] = true, true
		switch row.input.(type) {
		case claimInput:
			claims++
		case stageInput:
			stages++
		case deliveryInput:
			returns++
		case terminalInput:
			terminals++
		default:
			t.Fatalf("%s: unknown input", row.name)
		}
		w := row.want
		s, d := w.stage, w.delivery
		if w.spentLeases != 1 || w.retainedApprovals != 1 || w.replayEffects != 0 || w.credits != 0 || w.neighborChanges != 0 || w.newPermits != 0 ||
			w.requests != 1 || w.accepted > w.requests || w.assignmentConfirmations > w.accepted ||
			s.attempts > 1 || s.permitsDelivered > s.attempts || s.effects > s.permitsDelivered || s.acksReceived > s.effects || s.resultsCommitted > s.acksReceived ||
			d.proofs > 1 || d.intents > d.proofs || d.sends > d.intents || d.byteSetsAccepted > d.sends || d.confirmations > d.byteSetsAccepted || d.callerSuccessReplies > d.confirmations ||
			w.confirmedReturnsAfterReadback < d.confirmations || w.confirmedReturnsAfterReadback > d.byteSetsAccepted ||
			w.cancelEffects > w.cancelRequests || w.cancelReplies > w.cancelRequests || w.cancelRequests > 1 || w.revisionAdvances > 1 ||
			w.closed.releases > w.closed.closeouts || w.closedAfterReadback.releases > w.closedAfterReadback.closeouts ||
			w.closedAfterReadback.releases < w.closed.releases || w.closedAfterReadback.closeouts > 1 {
			t.Errorf("%s: inconsistent vector counters", row.name)
		}
	}
	if claims != 16 || stages != 5*6 || returns != 5+9 || terminals != 1+10*(1+5+8)+2 {
		t.Errorf("incomplete vectors: claim=%d stage=%d return=%d terminal=%d", claims, stages, returns, terminals)
	}
}
