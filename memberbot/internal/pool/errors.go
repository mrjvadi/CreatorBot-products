package pool

import errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"

// invalid is how a request that fails its contract's Validate is refused.
func invalid(err error) error {
	return errorsv1.New(errorsv1.CodeInvalidArgument, err.Error())
}
