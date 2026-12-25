package livetest

import (
	"errors"

	"github.com/wzaidev/gooq/protocol/system"
)

func validMutationDisposition(disposition system.RequestDisposition) bool {
	if disposition.RequestID == 0 {
		return false
	}
	switch disposition.Outcome {
	case system.RequestOutcomeNotWritten:
		return disposition.Write == system.RequestPreWrite && disposition.Response == system.RequestResponseNone
	case system.RequestOutcomeUnknown:
		return disposition.Generation != 0 && disposition.Write != system.RequestPreWrite &&
			disposition.Response != system.RequestResponseDecoded && disposition.Reason != system.RequestReasonNone
	case system.RequestOutcomeResponseDecoded:
		return disposition.Generation != 0 && disposition.Write == system.RequestWriteComplete &&
			disposition.Response == system.RequestResponseDecoded && disposition.Reason == system.RequestReasonNone
	default:
		return false
	}
}

// mutationCorrelationTracker is scoped to one Runner or PCAdapter. Those
// callers serialize their at-most-two mutations, so no global map or lock is
// needed and RequestID reuse cannot silently associate two operations.
type mutationCorrelationTracker struct {
	requestIDs map[uint64]struct{}
}

func (t *mutationCorrelationTracker) admit(disposition system.RequestDisposition) bool {
	if t == nil {
		return true
	}
	if t.requestIDs == nil {
		t.requestIDs = make(map[uint64]struct{})
	}
	if _, exists := t.requestIDs[disposition.RequestID]; exists {
		return false
	}
	t.requestIDs[disposition.RequestID] = struct{}{}
	return true
}

// completeMutation attaches only the disposition returned by this exact backend
// invocation. Missing, duplicate or structurally ambiguous evidence is never
// repaired from TransportAudit history, message metadata, or another request.
func completeMutation(tracker *mutationCorrelationTracker, result ProtocolResult, disposition system.RequestDisposition, callErr error) (ProtocolResult, bool, error) {
	if !validMutationDisposition(disposition) || !tracker.admit(disposition) ||
		(callErr == nil && disposition.Outcome != system.RequestOutcomeResponseDecoded) {
		result.TransportDisposition = nil
		return result, true, errors.Join(callErr, ErrTransportDispositionUnavailable)
	}
	result.TransportDisposition = &disposition
	barrier := disposition.Outcome != system.RequestOutcomeNotWritten &&
		disposition.Outcome != system.RequestOutcomeResponseDecoded
	return result, barrier, callErr
}

func isPreMutationGuardError(err error) bool {
	return errors.Is(err, ErrNetworkDisabled) ||
		errors.Is(err, ErrMutationDisabled) ||
		errors.Is(err, ErrNoReplay) ||
		errors.Is(err, ErrMutationBarrier) ||
		errors.Is(err, ErrTargetNotAllowed) ||
		errors.Is(err, ErrTargetNotListed)
}

// mutationOutcome classifies business and transport evidence independently.
// RESPONSE_DECODED permits business error evaluation; it is not delivery proof.
func mutationOutcome(result ProtocolResult, callErr error) Outcome {
	return mutationOutcomeTracked(nil, result, callErr)
}

func mutationOutcomeTracked(tracker *mutationCorrelationTracker, result ProtocolResult, callErr error) Outcome {
	disposition := result.TransportDisposition
	if disposition == nil && !errors.Is(callErr, ErrTransportDispositionUnavailable) && isPreMutationGuardError(callErr) {
		return outcomeFromError(callErr, false)
	}
	if disposition == nil || !validMutationDisposition(*disposition) || !tracker.admit(*disposition) ||
		errors.Is(callErr, ErrTransportDispositionUnavailable) {
		return Outcome{Status: StatusUnknown, Code: "TRANSPORT_DISPOSITION_UNAVAILABLE"}
	}
	switch disposition.Outcome {
	case system.RequestOutcomeNotWritten:
		if callErr == nil {
			return Outcome{Status: StatusUnknown, Code: "TRANSPORT_DISPOSITION_UNAVAILABLE"}
		}
		return Outcome{Status: StatusNotTested, Code: "NOT_WRITTEN"}
	case system.RequestOutcomeUnknown:
		return Outcome{Status: StatusUnknown, Code: "OUTCOME_UNKNOWN_NO_REPLAY"}
	case system.RequestOutcomeResponseDecoded:
		if callErr == nil {
			return Outcome{Status: StatusPassed, Code: "PROTOCOL_RESPONSE_ONLY"}
		}
		return outcomeFromError(callErr, false)
	default:
		return Outcome{Status: StatusUnknown, Code: "TRANSPORT_DISPOSITION_UNAVAILABLE"}
	}
}
