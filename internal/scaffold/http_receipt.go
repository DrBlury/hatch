package scaffold

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

var (
	recordIDPattern  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)
	requestIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)
)

// ValidRecordID recognizes one safe path segment from a generated record.
func ValidRecordID(value string) bool { return recordIDPattern.MatchString(value) }

// ValidRequestID also permits periods and colons in APIWeaver trace identifiers.
func ValidRequestID(value string) bool { return requestIDPattern.MatchString(value) }

// SubmissionPath returns the HTTP collection for the built-in asynchronous workflow.
func (p Project) SubmissionPath() string {
	if p.ScenarioPath() != "" {
		return "/operations"
	}
	if !p.Submissions() {
		return ""
	}
	if p.Orders() {
		return "/orders"
	}
	return "/examples"
}

// ReceiptPath accepts an ID or a Location belonging to this project. The caller
// constructs the address from local settings, never from a response host.
func (p Project) ReceiptPath(input string) (string, error) {
	base := p.SubmissionPath()
	if base == "" {
		return "", errors.New("this service has no order, job or operation receipts")
	}
	prefix := base + "/"
	key := strings.TrimPrefix(input, prefix)
	if !ValidRecordID(key) {
		return "", fmt.Errorf("use a record ID or a %s<id> path", prefix)
	}
	return prefix + key, nil
}
