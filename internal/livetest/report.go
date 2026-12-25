package livetest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/wzaidev/gooq/client"
)

const ReportSchemaVersion = 1

var (
	reportTokenPattern = regexp.MustCompile(`^[[:alnum:]_.-]{1,128}$`)
	reportUINPattern   = regexp.MustCompile(`^\*{4}[0-9]{0,4}$`)
)

type Report struct {
	SchemaVersion           int                     `json:"schema_version"`
	StartedAt               string                  `json:"started_at"`
	CompletedAt             string                  `json:"completed_at"`
	NetworkEnabled          bool                    `json:"network_enabled"`
	Plan                    RedactedPlan            `json:"plan"`
	Login                   Outcome                 `json:"login"`
	Protocol                ProtocolOutcomes        `json:"protocol"`
	InboundEvent            Outcome                 `json:"inbound_event"`
	RecipientConfirmation   Outcome                 `json:"recipient_confirmation"`
	Unregister              Outcome                 `json:"unregister"`
	Close                   Outcome                 `json:"close"`
	IntegrationDependencies []IntegrationDependency `json:"integration_dependencies,omitempty"`
}

type RedactedPlan struct {
	ExpectedUIN string               `json:"expected_uin"`
	AppClient   int32                `json:"app_client_version"`
	SignerKind  string               `json:"signer_kind"`
	Private     RedactedTarget       `json:"private"`
	Group       *RedactedGroupTarget `json:"group,omitempty"`
	QZone       *RedactedQZoneTarget `json:"qzone,omitempty"`
	Experiment  *RedactedExperiment  `json:"experiment,omitempty"`
}

type RedactedTarget struct {
	UIN string `json:"uin"`
}

type RedactedGroupTarget struct {
	UIN       string `json:"uin"`
	Operation string `json:"operation"`
}

type RedactedQZoneTarget struct {
	UIN       string `json:"uin"`
	Operation string `json:"operation"`
}

type RedactedExperiment struct {
	Name     string `json:"name"`
	Variable string `json:"variable"`
}

type ProtocolOutcomes struct {
	Account     Outcome `json:"account"`
	FriendList  Outcome `json:"friend_list"`
	GroupList   Outcome `json:"group_list"`
	PrivateText Outcome `json:"private_text"`
	Group       Outcome `json:"group"`
	QZone       Outcome `json:"qzone"`
}

type IntegrationDependency struct {
	Code string `json:"code"`
}

func NewReport(plan Plan, started time.Time) Report {
	report := Report{
		SchemaVersion: ReportSchemaVersion,
		StartedAt:     started.UTC().Format(time.RFC3339Nano),
		Plan: RedactedPlan{
			ExpectedUIN: maskUIN(plan.ExpectedUIN),
			AppClient:   plan.AppInfo.AppClientVersion,
			SignerKind:  plan.Signer.Kind,
			Private:     RedactedTarget{UIN: maskUIN(plan.Targets.Private.UIN)},
		},
		Login:                 Outcome{Status: StatusNotTested, Code: "NOT_RUN"},
		InboundEvent:          Outcome{Status: StatusNotTested, Code: "NO_MATCHING_EVENT"},
		RecipientConfirmation: Outcome{Status: StatusNotTested, Code: "RECIPIENT_NOT_OBSERVED"},
		Unregister:            Outcome{Status: StatusNotTested, Code: "NOT_RUN"},
		Close:                 Outcome{Status: StatusNotTested, Code: "NOT_RUN"},
		Protocol: ProtocolOutcomes{
			Account:     Outcome{Status: StatusNotTested, Code: "NOT_RUN"},
			FriendList:  Outcome{Status: StatusNotTested, Code: "NOT_RUN"},
			GroupList:   Outcome{Status: StatusNotTested, Code: "NOT_RUN"},
			PrivateText: Outcome{Status: StatusNotTested, Code: "NOT_RUN"},
			Group:       Outcome{Status: StatusNotTested, Code: "NOT_CONFIGURED"},
			QZone:       Outcome{Status: StatusNotTested, Code: "NOT_CONFIGURED"},
		},
	}
	if plan.Targets.Group != nil {
		report.Plan.Group = &RedactedGroupTarget{
			UIN: maskUIN(plan.Targets.Group.UIN), Operation: plan.Targets.Group.Operation,
		}
		report.Protocol.Group.Code = "NOT_RUN"
	}
	if plan.Targets.QZone != nil {
		report.Plan.QZone = &RedactedQZoneTarget{
			UIN: maskUIN(plan.Targets.QZone.UIN), Operation: plan.Targets.QZone.Operation,
		}
		report.Protocol.QZone.Code = "NOT_RUN"
	}
	if plan.Experiment != nil && len(plan.Experiment.Changes) == 1 {
		report.Plan.Experiment = &RedactedExperiment{
			Name: plan.Experiment.Name, Variable: plan.Experiment.Changes[0].Variable,
		}
	}
	return report
}

func maskUIN(uin int64) string {
	digits := strconv.FormatInt(uin, 10)
	if len(digits) <= 4 {
		return "****"
	}
	return "****" + digits[len(digits)-4:]
}

// RedactedJSON serializes only the structured report model. As a final guard it
// constrains every free-form symbolic field and refuses recipient PASSED unless
// the explicit recipient-observer evidence marker is present.
func RedactedJSON(report Report) ([]byte, error) {
	report.sanitize()
	var output bytes.Buffer
	encoder := json.NewEncoder(&output)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(report); err != nil {
		return nil, fmt.Errorf("livetest: encode redacted report: %w", err)
	}
	return bytes.TrimSuffix(output.Bytes(), []byte("\n")), nil
}

func (r *Report) sanitize() {
	r.StartedAt = reportTime(r.StartedAt)
	r.CompletedAt = reportTime(r.CompletedAt)
	r.Plan.ExpectedUIN = reportUIN(r.Plan.ExpectedUIN)
	r.Plan.Private.UIN = reportUIN(r.Plan.Private.UIN)
	if r.Plan.Group != nil {
		r.Plan.Group.UIN = reportUIN(r.Plan.Group.UIN)
	}
	if r.Plan.QZone != nil {
		r.Plan.QZone.UIN = reportUIN(r.Plan.QZone.UIN)
	}
	for _, outcome := range []*Outcome{
		&r.Login, &r.Protocol.Account, &r.Protocol.FriendList, &r.Protocol.GroupList,
		&r.Protocol.PrivateText, &r.Protocol.Group, &r.Protocol.QZone,
		&r.InboundEvent, &r.RecipientConfirmation, &r.Unregister, &r.Close,
	} {
		outcome.Code = reportToken(outcome.Code)
		switch outcome.Status {
		case StatusNotTested, StatusPassed, StatusFailed, StatusUnknown, StatusSkipped:
		default:
			outcome.Status = StatusUnknown
		}
		if outcome.Count < 0 {
			outcome.Count = 0
		}
		if outcome != &r.RecipientConfirmation {
			outcome.Evidence = ""
		}
	}
	if r.RecipientConfirmation.Status == StatusPassed && r.RecipientConfirmation.Evidence != "recipient_observer" {
		r.RecipientConfirmation.Status = StatusNotTested
		r.RecipientConfirmation.Code = "RECIPIENT_NOT_OBSERVED"
		r.RecipientConfirmation.Evidence = ""
	}
	if r.RecipientConfirmation.Status != StatusPassed {
		r.RecipientConfirmation.Evidence = ""
	}
	r.Plan.SignerKind = reportToken(r.Plan.SignerKind)
	if r.Plan.Group != nil {
		r.Plan.Group.Operation = reportToken(r.Plan.Group.Operation)
	}
	if r.Plan.QZone != nil {
		r.Plan.QZone.Operation = reportToken(r.Plan.QZone.Operation)
	}
	if r.Plan.Experiment != nil {
		r.Plan.Experiment.Name = reportToken(r.Plan.Experiment.Name)
		r.Plan.Experiment.Variable = reportToken(r.Plan.Experiment.Variable)
	}
	for index := range r.IntegrationDependencies {
		r.IntegrationDependencies[index].Code = reportToken(r.IntegrationDependencies[index].Code)
	}
}

func reportToken(value string) string {
	if value == "" {
		return ""
	}
	if !reportTokenPattern.MatchString(value) || strings.Contains(value, "..") {
		return "REDACTED"
	}
	return value
}

func reportUIN(value string) string {
	if !reportUINPattern.MatchString(value) {
		return "****"
	}
	return value
}

func reportTime(value string) string {
	if value == "" {
		return ""
	}
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return ""
	}
	return parsed.UTC().Format(time.RFC3339Nano)
}

func outcomeFromError(err error, uncertain bool) Outcome {
	if err == nil {
		return Outcome{Status: StatusPassed, Code: "OK"}
	}
	var integration *IntegrationError
	if errors.As(err, &integration) {
		return Outcome{Status: StatusFailed, Code: reportToken(integration.Code)}
	}
	switch {
	case errors.Is(err, ErrNetworkDisabled):
		return Outcome{Status: StatusSkipped, Code: "NETWORK_DISABLED"}
	case errors.Is(err, ErrMutationDisabled):
		return Outcome{Status: StatusSkipped, Code: "MUTATION_DISABLED"}
	case errors.Is(err, ErrNoReplay):
		return Outcome{Status: StatusSkipped, Code: "NO_REPLAY"}
	case errors.Is(err, ErrMutationBarrier):
		return Outcome{Status: StatusSkipped, Code: "MUTATION_BARRIER"}
	case errors.Is(err, ErrTargetNotAllowed):
		return Outcome{Status: StatusFailed, Code: "TARGET_NOT_ALLOWED"}
	case errors.Is(err, ErrTargetNotListed):
		return Outcome{Status: StatusFailed, Code: "TARGET_NOT_LISTED"}
	}
	var sendError *client.MessageSendError
	if errors.As(err, &sendError) {
		return Outcome{Status: StatusFailed, Code: "PROTOCOL_REJECTED"}
	}
	if uncertain {
		return Outcome{Status: StatusUnknown, Code: "OUTCOME_UNKNOWN_NO_REPLAY"}
	}
	return Outcome{Status: StatusFailed, Code: "OPERATION_FAILED"}
}

func addIntegrationDependencies(report *Report, err error) {
	var integration *IntegrationError
	if !errors.As(err, &integration) {
		return
	}
	code := reportToken(integration.Code)
	for _, existing := range report.IntegrationDependencies {
		if existing.Code == code {
			return
		}
	}
	report.IntegrationDependencies = append(report.IntegrationDependencies, IntegrationDependency{Code: code})
	sort.Slice(report.IntegrationDependencies, func(i, j int) bool {
		return report.IntegrationDependencies[i].Code < report.IntegrationDependencies[j].Code
	})
}
