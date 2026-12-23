package cmd

import (
	"errors"
	"fmt"

	"github.com/HorizenOfficial/vela-nova/wallet/app"
	"github.com/HorizenOfficial/vela/pkg/common"
)

// A polling timeout leaves the outcome of an already submitted request unknown.
func confirmationError(operation string, requestID common.RequestIdType, err error) error {
	if errors.Is(err, app.ErrPollingTimeout) {
		return fmt.Errorf("%s: request submitted but not confirmed (%w). Request ID: %s. Check its status before retrying", operation, err, requestID)
	}
	return fmt.Errorf("%s failed: %w", operation, err)
}
