package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
)

// Semantic CLI exit codes (https://cli.style/#exit-codes-are-api).
const (
	// ExitOK indicates success (--help, --version, clean --preview, empty lists).
	ExitOK = 0
	// ExitRuntime indicates a general runtime or upstream failure (including drift
	// on `sage sync --preview` and failed skills on `sage validate`).
	ExitRuntime = 1
	// ExitUsage indicates invalid flags, arguments, or command usage.
	ExitUsage = 2
	// ExitAuth indicates authentication or filesystem permission failure.
	ExitAuth = 3
	// ExitNotFound indicates a requested resource, profile, ref, or path was not found.
	ExitNotFound = 4
	// ExitConflict indicates a collision, destination conflict, or precondition failure.
	ExitConflict = 5
	// ExitSIGINT indicates the process was interrupted by SIGINT (Ctrl-C).
	ExitSIGINT = 130
	// ExitSIGTERM indicates the process was terminated by SIGTERM.
	ExitSIGTERM = 143
)

// ExitError carries a semantic CLI exit code, a stable machine-readable code
// for `--json` error envelopes, an optional suggested fix command, and whether
// retrying the same command may succeed.
type ExitError struct {
	ExitCode  int
	Code      string
	Message   string
	Run       string
	Retryable bool
	Err       error
}

func (e *ExitError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return fmt.Sprintf("exit status %d", e.ExitCode)
}

func (e *ExitError) Unwrap() error { return e.Err }

func usageError(err error) error {
	if err == nil {
		return nil
	}
	return &ExitError{
		ExitCode: ExitUsage,
		Code:     "INVALID_USAGE",
		Message:  err.Error(),
		Err:      err,
	}
}

func usageErrorf(format string, args ...any) error {
	return usageError(fmt.Errorf(format, args...))
}

func authError(err error, run string) error {
	if err == nil {
		return nil
	}
	return &ExitError{
		ExitCode: ExitAuth,
		Code:     "AUTH_REQUIRED",
		Message:  err.Error(),
		Run:      run,
		Err:      err,
	}
}

func notFoundError(err error, run ...string) error {
	if err == nil {
		return nil
	}
	hint := ""
	if len(run) > 0 {
		hint = run[0]
	}
	return &ExitError{
		ExitCode: ExitNotFound,
		Code:     "NOT_FOUND",
		Message:  err.Error(),
		Run:      hint,
		Err:      err,
	}
}

func notFoundErrorf(format string, args ...any) error {
	return notFoundError(fmt.Errorf(format, args...))
}

func conflictError(err error, run ...string) error {
	if err == nil {
		return nil
	}
	hint := ""
	if len(run) > 0 {
		hint = run[0]
	}
	return &ExitError{
		ExitCode: ExitConflict,
		Code:     "CONFLICT",
		Message:  err.Error(),
		Run:      hint,
		Err:      err,
	}
}

func conflictErrorf(format string, args ...any) error {
	return conflictError(fmt.Errorf(format, args...))
}

type signalCauseError struct {
	sig os.Signal
}

func (e *signalCauseError) Error() string {
	if e.sig == syscall.SIGTERM {
		return "terminated by SIGTERM"
	}
	return "interrupted by SIGINT"
}

// SignalContext returns a context that cancels on SIGINT or SIGTERM and
// preserves the triggering signal as its cancellation cause so callers can
// map SIGINT to exit 130 and SIGTERM to exit 143. After the first signal is
// caught, signal handling resets to the OS default so a second Ctrl-C exits
// immediately. The returned stop function must always be called (typically via
// defer) to release the signal handler and wait for the listener goroutine.
func SignalContext(parent context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancelCause(parent)
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	done := make(chan struct{})
	go func() {
		defer close(done)
		select {
		case sig := <-sigCh:
			signal.Stop(sigCh)
			cancel(&signalCauseError{sig: sig})
		case <-ctx.Done():
			signal.Stop(sigCh)
		}
	}()
	stop := func() {
		signal.Stop(sigCh)
		cancel(nil)
		<-done
	}
	return ctx, stop
}

// ClassifyError maps any returned error (and optional cancellation context)
// onto a semantic *ExitError with exit code 1–5, 130, or 143.
func ClassifyError(ctx context.Context, err error) *ExitError {
	if err == nil {
		return nil
	}

	if sigErr := signalCause(ctx, err); sigErr != nil {
		if sigErr.sig == syscall.SIGTERM {
			return &ExitError{
				ExitCode:  ExitSIGTERM,
				Code:      "TERMINATED",
				Message:   sigErr.Error(),
				Retryable: true,
				Err:       err,
			}
		}
		return &ExitError{
			ExitCode:  ExitSIGINT,
			Code:      "INTERRUPTED",
			Message:   sigErr.Error(),
			Retryable: true,
			Err:       err,
		}
	}

	if exitErr, ok := errors.AsType[*ExitError](err); ok {
		out := *exitErr
		if out.Message == "" {
			out.Message = err.Error()
		}
		if out.ExitCode == 0 {
			out.ExitCode = ExitRuntime
		}
		if out.Code == "" {
			out.Code = defaultErrorCode(out.ExitCode)
		}
		return &out
	}

	if errors.Is(err, context.Canceled) {
		return &ExitError{
			ExitCode:  ExitSIGINT,
			Code:      "INTERRUPTED",
			Message:   "canceled",
			Retryable: true,
			Err:       err,
		}
	}

	if _, ok := errors.AsType[*validationError](err); ok {
		return &ExitError{
			ExitCode: ExitUsage,
			Code:     "INVALID_USAGE",
			Message:  err.Error(),
			Err:      err,
		}
	}

	if isCobraUsageError(err) {
		return &ExitError{
			ExitCode: ExitUsage,
			Code:     "INVALID_USAGE",
			Message:  err.Error(),
			Err:      err,
		}
	}

	if errors.Is(err, os.ErrPermission) {
		return &ExitError{
			ExitCode: ExitAuth,
			Code:     "PERMISSION_DENIED",
			Message:  err.Error(),
			Err:      err,
		}
	}

	// A typed filesystem not-found is never an auth failure, whatever text its
	// message carries, so it is classified before the message-based auth check.
	if errors.Is(err, os.ErrNotExist) {
		return &ExitError{
			ExitCode: ExitNotFound,
			Code:     "NOT_FOUND",
			Message:  err.Error(),
			Err:      err,
		}
	}

	if isAuthError(err) {
		return &ExitError{
			ExitCode: ExitAuth,
			Code:     "AUTH_REQUIRED",
			Message:  err.Error(),
			Run:      "gh auth login",
			Err:      err,
		}
	}

	return &ExitError{
		ExitCode: ExitRuntime,
		Code:     "RUNTIME_ERROR",
		Message:  err.Error(),
		Err:      err,
	}
}

func signalCause(ctx context.Context, err error) *signalCauseError {
	if sigErr, ok := errors.AsType[*signalCauseError](err); ok {
		return sigErr
	}
	if ctx != nil {
		if sigErr, ok := errors.AsType[*signalCauseError](context.Cause(ctx)); ok {
			return sigErr
		}
	}
	return nil
}

func defaultErrorCode(code int) string {
	switch code {
	case ExitUsage:
		return "INVALID_USAGE"
	case ExitAuth:
		return "AUTH_REQUIRED"
	case ExitNotFound:
		return "NOT_FOUND"
	case ExitConflict:
		return "CONFLICT"
	case ExitSIGINT:
		return "INTERRUPTED"
	case ExitSIGTERM:
		return "TERMINATED"
	default:
		return "RUNTIME_ERROR"
	}
}

func isCobraUsageError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	prefixes := []string{
		"unknown command ",
		"unknown flag: ",
		"unknown shorthand flag: ",
		"flag needs an argument: ",
		"invalid argument ",
		"accepts ",
		"requires at least ",
		"required flag(s) ",
		"if any flags in the group ",
		"none of the others can be",
		"bad flag syntax:",
	}
	for _, p := range prefixes {
		if strings.HasPrefix(msg, p) {
			return true
		}
	}
	return false
}

// JSONFlagRequested reports whether args contains `--json` (or `--json=true`)
// before any `--` end-of-flags separator.
func JSONFlagRequested(args []string) bool {
	jsonOn := false
	for _, a := range args {
		if a == "--" {
			break
		}
		switch a {
		case "--json", "--json=true", "--json=1":
			jsonOn = true
		case "--json=false", "--json=0":
			jsonOn = false
		}
	}
	return jsonOn
}

// jsonErrorEnvelope is the structured stderr payload emitted on failure when
// `--json` is active (https://cli.style/#errors-in-machine-form).
type jsonErrorEnvelope struct {
	Error jsonErrorBody `json:"error"`
}

type jsonErrorBody struct {
	Code      string `json:"code"`
	ExitCode  int    `json:"exit_code"`
	Message   string `json:"message"`
	Run       string `json:"run,omitempty"`
	Retryable bool   `json:"retryable"`
}

// HandleError renders err once to w (as structured JSON when `--json` was
// requested in args, otherwise as "Error: <msg>") and returns its semantic exit
// code. A nil error writes nothing and returns ExitOK.
func HandleError(w io.Writer, ctx context.Context, err error, args []string) int {
	if err == nil {
		return ExitOK
	}
	// Last line of defence: any error that still carries a credential-bearing
	// URL (a raw os.Stat/os.ReadFile argument, a git failure echoing its
	// remote) is redacted before it reaches stdout/stderr or the JSON envelope.
	err = redactError(err)
	classified := ClassifyError(ctx, err)
	if w == nil {
		w = os.Stderr
	}
	if JSONFlagRequested(args) {
		env := jsonErrorEnvelope{
			Error: jsonErrorBody{
				Code:      classified.Code,
				ExitCode:  classified.ExitCode,
				Message:   classified.Error(),
				Run:       classified.Run,
				Retryable: classified.Retryable,
			},
		}
		enc := json.NewEncoder(w)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(env)
	} else {
		_, _ = fmt.Fprintln(w, "Error:", classified.Error())
	}
	return classified.ExitCode
}
