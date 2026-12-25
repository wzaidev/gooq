package friend

import (
	"context"
	"errors"
	"fmt"

	"github.com/wzaidev/gooq/protocol/service"
)

const maxPaginationPages = 1000

const (
	paginationRepeatedCursor = "repeated pagination cursor"
	paginationPageLimit      = "pagination page limit exceeded"
	paginationContextDone    = "pagination operation ended"
)

// PaginationError reports an incomplete multi-page operation. Pages is the
// number of pages successfully decoded before the error was detected. No
// partial friend list is returned with this error.
type PaginationError struct {
	Operation string
	Pages     int
	Reason    string
	Err       error
}

func (e *PaginationError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %s after %d pages: %v", e.Operation, e.Reason, e.Pages, e.Err)
	}
	return fmt.Sprintf("%s: %s after %d pages", e.Operation, e.Reason, e.Pages)
}

// Pagination marks an incomplete multi-page operation for cache facades that
// intentionally suppress ordinary loader failures.
func (e *PaginationError) Pagination() {}

// Unwrap preserves context cancellation and deadline errors for errors.Is.
func (e *PaginationError) Unwrap() error { return e.Err }

func beginPagination(ctx context.Context) (context.Context, context.CancelFunc, error) {
	if ctx == nil {
		return nil, nil, errors.New("service: nil context")
	}
	// Use the standard request timeout as the whole-operation budget too. An
	// earlier caller-supplied deadline still takes precedence.
	operationCtx, cancel := context.WithTimeout(ctx, service.DefaultTimeout)
	return operationCtx, cancel, nil
}

func paginationContextError(ctx context.Context, operation string, pages int) error {
	return &PaginationError{Operation: operation, Pages: pages, Reason: paginationContextDone, Err: ctx.Err()}
}
