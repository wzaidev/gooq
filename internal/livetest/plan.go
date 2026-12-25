package livetest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/wzaidev/gooq/common"
)

const (
	PlanVersion = 1

	GroupOperationFetchInfo = "fetch_info"
	GroupOperationSendText  = "send_text"
	QZoneOperationHomeFeeds = "home_feeds"

	SignerLagrangeV2 = "lagrange_v2"
	SignerLegacy     = "legacy"
	SignerPure       = "pure"
)

const maxPlanBytes = 1 << 20

var (
	envNamePattern        = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	experimentNamePattern = regexp.MustCompile(`^[[:alnum:]_.-]{1,64}$`)
)

// Plan is the complete effective configuration for one acceptance arm. Text is
// used only to construct the approved outgoing message and is never copied to a
// Report. Signer secrets and its URL are read from named environment variables,
// rather than embedded in the plan.
type Plan struct {
	Version     int             `json:"version"`
	ExpectedUIN int64           `json:"expected_uin"`
	Session     SessionPlan     `json:"session"`
	AppInfo     common.AppInfo  `json:"app_info"`
	Signer      SignerPlan      `json:"signer"`
	Targets     TargetsPlan     `json:"targets"`
	Timeouts    TimeoutPlan     `json:"timeouts,omitempty"`
	Experiment  *ExperimentPlan `json:"experiment,omitempty"`
}

type SessionPlan struct {
	Path string `json:"path"`
}

type SignerPlan struct {
	Kind     string `json:"kind"`
	URLEnv   string `json:"url_env"`
	TokenEnv string `json:"token_env,omitempty"`
}

type TargetsPlan struct {
	Private PrivateTarget `json:"private"`
	Group   *GroupTarget  `json:"group,omitempty"`
	QZone   *QZoneTarget  `json:"qzone,omitempty"`
}

type PrivateTarget struct {
	UIN  int64  `json:"uin"`
	Text string `json:"text"`
}

type GroupTarget struct {
	UIN       int64  `json:"uin"`
	Operation string `json:"operation"`
	Text      string `json:"text,omitempty"`
}

type QZoneTarget struct {
	UIN       int64  `json:"uin"`
	Operation string `json:"operation"`
}

type TimeoutPlan struct {
	LoginMS     int `json:"login_ms,omitempty"`
	OperationMS int `json:"operation_ms,omitempty"`
	EventWaitMS int `json:"event_wait_ms,omitempty"`
	CleanupMS   int `json:"cleanup_ms,omitempty"`
}

// ExperimentPlan describes the single changed variable in this effective arm.
// The runner never executes a second arm (and therefore never repeats a send).
// To compare arms, use separate plan files and separate explicit invocations.
type ExperimentPlan struct {
	Name    string             `json:"name"`
	Changes []ExperimentChange `json:"changes"`
}

type ExperimentChange struct {
	Variable  string `json:"variable"`
	Baseline  string `json:"baseline"`
	Candidate string `json:"candidate"`
}

// ParsePlan strictly decodes and validates one JSON plan. It performs no file,
// signer, session, or network access beyond reading the supplied bytes.
func ParsePlan(data []byte) (Plan, error) {
	if len(data) == 0 || len(data) > maxPlanBytes {
		return Plan{}, errors.New("livetest: plan must be between 1 byte and 1 MiB")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var plan Plan
	if err := decoder.Decode(&plan); err != nil {
		return Plan{}, fmt.Errorf("livetest: decode plan: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			return Plan{}, errors.New("livetest: plan contains multiple JSON values")
		}
		return Plan{}, fmt.Errorf("livetest: decode trailing plan data: %w", err)
	}
	if err := plan.Validate(); err != nil {
		return Plan{}, err
	}
	return plan, nil
}

// Validate checks all destinations and safety invariants without contacting any
// service. In particular, an experiment has exactly one declared change and its
// candidate must be the effective value in this plan.
func (p Plan) Validate() error {
	if p.Version != PlanVersion {
		return errors.New("livetest: unsupported plan version")
	}
	if p.ExpectedUIN <= 0 {
		return errors.New("livetest: expected_uin must be positive")
	}
	if p.Session.Path == "" || !filepath.IsAbs(p.Session.Path) {
		return errors.New("livetest: session.path must be a non-empty absolute path")
	}
	if err := validateAppInfo(p.AppInfo); err != nil {
		return err
	}
	if p.Signer.Kind != SignerLagrangeV2 && p.Signer.Kind != SignerLegacy && p.Signer.Kind != SignerPure {
		return errors.New("livetest: signer.kind must be lagrange_v2, legacy, or pure")
	}
	if p.Signer.Kind == SignerPure && (p.Signer.URLEnv != "" || p.Signer.TokenEnv != "") {
		return errors.New("livetest: pure signer does not use url_env or token_env")
	}
	if p.Signer.Kind != SignerPure && !envNamePattern.MatchString(p.Signer.URLEnv) {
		return errors.New("livetest: signer.url_env must be an environment variable name")
	}
	if p.Signer.TokenEnv != "" && !envNamePattern.MatchString(p.Signer.TokenEnv) {
		return errors.New("livetest: signer.token_env must be an environment variable name")
	}
	if p.Signer.Kind == SignerLegacy && p.Signer.TokenEnv == "" {
		return errors.New("livetest: authenticated legacy signer requires token_env")
	}
	if err := validatePrivateTarget(p.Targets.Private, p.ExpectedUIN); err != nil {
		return err
	}
	if p.Targets.Group != nil {
		if err := validateGroupTarget(*p.Targets.Group); err != nil {
			return err
		}
	}
	if p.Targets.QZone != nil {
		if p.Targets.QZone.UIN <= 0 {
			return errors.New("livetest: qzone target UIN must be positive")
		}
		if p.Targets.QZone.Operation != QZoneOperationHomeFeeds {
			return errors.New("livetest: qzone operation must be home_feeds")
		}
	}
	if err := validateTimeouts(p.Timeouts); err != nil {
		return err
	}
	if p.Experiment != nil {
		if err := p.validateExperiment(*p.Experiment); err != nil {
			return err
		}
	}
	return nil
}

func validateAppInfo(info common.AppInfo) error {
	switch strings.ToLower(info.OS) {
	case "windows", "mac", "macos", "linux":
	default:
		return errors.New("livetest: app_info OS is unsupported")
	}
	if info.Kernel == "" || info.VendorOS == "" || info.CurrentVersion == "" ||
		info.PTVersion == "" || info.PackageName == "" || info.WTLoginSDK == "" {
		return errors.New("livetest: app_info string fields must be non-empty")
	}
	if info.AppID <= 0 || info.SubAppID <= 0 || info.AppClientVersion <= 0 ||
		info.SSOVersion <= 0 || info.NTLoginType <= 0 {
		return errors.New("livetest: app_info numeric identity fields must be positive")
	}
	return nil
}

func validatePrivateTarget(target PrivateTarget, selfUIN int64) error {
	if target.UIN <= 0 || target.UIN == selfUIN {
		return errors.New("livetest: private target must be a different positive UIN")
	}
	return validateMessageText(target.Text, "private")
}

func validateGroupTarget(target GroupTarget) error {
	if target.UIN <= 0 {
		return errors.New("livetest: group target UIN must be positive")
	}
	switch target.Operation {
	case GroupOperationFetchInfo:
		if target.Text != "" {
			return errors.New("livetest: fetch_info group operation must not contain text")
		}
	case GroupOperationSendText:
		if err := validateMessageText(target.Text, "group"); err != nil {
			return err
		}
	default:
		return errors.New("livetest: group operation must be fetch_info or send_text")
	}
	return nil
}

func validateMessageText(text, target string) error {
	if text == "" || strings.TrimSpace(text) == "" || !utf8.ValidString(text) || len(text) > 1024 {
		return fmt.Errorf("livetest: %s text must be valid non-empty UTF-8 of at most 1024 bytes", target)
	}
	if strings.ContainsRune(text, '\x00') {
		return fmt.Errorf("livetest: %s text must not contain NUL", target)
	}
	return nil
}

func validateTimeouts(timeouts TimeoutPlan) error {
	for _, value := range []int{timeouts.LoginMS, timeouts.OperationMS, timeouts.EventWaitMS, timeouts.CleanupMS} {
		if value < 0 || value > 120000 {
			return errors.New("livetest: timeouts must be between 0 and 120000 ms")
		}
	}
	return nil
}

func (p Plan) validateExperiment(experiment ExperimentPlan) error {
	if !experimentNamePattern.MatchString(experiment.Name) {
		return errors.New("livetest: experiment name must match [A-Za-z0-9_.-]{1,64}")
	}
	if len(experiment.Changes) != 1 {
		return errors.New("livetest: experiment must contain exactly one variable change")
	}
	change := experiment.Changes[0]
	if change.Baseline == "" || change.Candidate == "" || change.Baseline == change.Candidate {
		return errors.New("livetest: experiment baseline and candidate must be different and non-empty")
	}
	actual, ok := p.experimentValue(change.Variable)
	if !ok {
		return errors.New("livetest: experiment variable is not allowed or its target is absent")
	}
	if actual != change.Candidate {
		return errors.New("livetest: experiment candidate must equal the effective plan value")
	}
	return nil
}

func (p Plan) experimentValue(variable string) (string, bool) {
	switch variable {
	case "signer.kind":
		return p.Signer.Kind, true
	case "app_info.currentVersion":
		return p.AppInfo.CurrentVersion, true
	case "group.operation":
		if p.Targets.Group == nil {
			return "", false
		}
		return p.Targets.Group.Operation, true
	case "qzone.uin":
		if p.Targets.QZone == nil {
			return "", false
		}
		return strconv.FormatInt(p.Targets.QZone.UIN, 10), true
	default:
		return "", false
	}
}
