package graph

import "errors"

// ErrBadID refuses an ID that is not a positive integer.
var ErrBadID = errors.New("an id must be a positive integer")
