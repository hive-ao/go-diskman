// @author Seok Kyun. Choi.
// @since 2026-10-26

// Package cliutil holds what every diskman subcommand shares: the agent
// response envelope and the mapping from errors to exit codes.
package cliutil

import (
	"encoding/json"
	"errors"
	"io"
)

// Code classifies a failure for callers that read the envelope.
type Code string

const (
	// CodeUsage is a wrong flag or argument.
	CodeUsage Code = "usage"
	// CodeRefused is an action agent mode never performs.
	CodeRefused Code = "refused"
	// CodeFailed is an action that was tried and did not work.
	CodeFailed Code = "failed"
	// CodePartial is an action where only some targets succeeded.
	CodePartial Code = "partial"
	// CodeNotAllowed is an irreversible action agent mode performs only when
	// a person listed it in the shared allow file (~/.config/hive-cli/allow.yaml).
	// Same code as the other hive CLIs; exit code as refused.
	CodeNotAllowed Code = "not_allowed"
)

// Process exit codes. They always match the envelope's error code.
const (
	ExitOK      = 0
	ExitFailed  = 1
	ExitUsage   = 2
	ExitPartial = 3
	ExitRefused = 4
)

// Error is an error that carries an envelope code. HumanCommand, when set,
// is a command a person can paste into a terminal to do what was refused.
type Error struct {
	Code         Code
	Message      string
	HumanCommand string
	// Data is what was done before the failure, for example the per-target
	// results of a partly successful action. It is sent with the error.
	Data any
}

// Error returns the message.
func (e *Error) Error() string { return e.Message }

// Usage wraps err as a usage error.
func Usage(err error) error { return &Error{Code: CodeUsage, Message: err.Error()} }

// Refused builds a refusal with the command a person can run instead.
func Refused(message, humanCommand string) error {
	return &Error{Code: CodeRefused, Message: message, HumanCommand: humanCommand}
}

// ExitCode maps err to the process exit code. nil is success; an error that
// is not an *Error counts as a plain failure.
func ExitCode(err error) int {
	if err == nil {
		return ExitOK
	}
	if e, ok := errors.AsType[*Error](err); ok {
		switch e.Code {
		case CodeUsage:
			return ExitUsage
		case CodeRefused, CodeNotAllowed:
			return ExitRefused
		case CodePartial:
			return ExitPartial
		}
	}
	return ExitFailed
}

type errorBody struct {
	Code         Code   `json:"code"`
	Message      string `json:"message"`
	HumanCommand string `json:"human_command,omitempty"`
}

type envelope struct {
	OK       bool       `json:"ok"`
	Data     any        `json:"data,omitempty"`
	Error    *errorBody `json:"error,omitempty"`
	Warnings []string   `json:"warnings,omitempty"`
}

// WriteOK writes a success envelope around data.
func WriteOK(w io.Writer, data any, warnings []string) error {
	return encode(w, envelope{OK: true, Data: data, Warnings: warnings})
}

// WriteError writes a failure envelope for err.
func WriteError(w io.Writer, err error, warnings []string) error {
	body := &errorBody{Code: CodeFailed, Message: err.Error()}
	var data any
	if e, ok := errors.AsType[*Error](err); ok {
		body.Code, body.HumanCommand, data = e.Code, e.HumanCommand, e.Data
	}
	return encode(w, envelope{OK: false, Data: data, Error: body, Warnings: warnings})
}

func encode(w io.Writer, v envelope) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
