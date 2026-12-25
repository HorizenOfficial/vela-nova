package cmd

import (
	"context"
	"errors"
	"fmt"

	"github.com/HorizenOfficial/vela-nova/wallet/app"
	"github.com/HorizenOfficial/vela/pkg/common"
)

// An interrupted wait leaves the outcome of the submitted request unknown.
func confirmationError(operation string, requestID common.RequestIdType, err error) error {
	if errors.Is(err, app.ErrPollingTimeout) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%s: request submitted but not confirmed (%w). Request ID: %s. Check its status before retrying", operation, err, requestID)
	}
	return fmt.Errorf("%s failed: %w", operation, err)
}
