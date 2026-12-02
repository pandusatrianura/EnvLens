package contract

import "errors"

var (
	// ErrInvalidContract indicates a malformed or semantically invalid envlens.yaml contract.
	ErrInvalidContract = errors.New("invalid contract")
	// ErrUnsupportedType indicates an unknown variable type in a contract rule.
	ErrUnsupportedType = errors.New("unsupported variable type")
)

// ParseError describes a contract parsing or schema definition failure.
type ParseError struct {
	Field   string
	Message string
	Err     error
}

func (e *ParseError) Error() string {
	if e.Field == "" {
		return e.Message
	}
	return "contract field " + e.Field + ": " + e.Message
}

func (e *ParseError) Unwrap() error {
	return e.Err
}
