// Package tgfiles is a thin alias of products/kit/tgfiles, where the code
// moved so the VPN bot can share it. The uploader keeps importing this path
// until its call sites are switched (a mechanical follow-up).
package tgfiles

import "github.com/mrjvadi/products/kit/tgfiles"

type (
	Client = tgfiles.Client
	Rights = tgfiles.Rights
	Me     = tgfiles.Me
)

// Re-exported constants and values.
const (
	ReasonOK         = tgfiles.ReasonOK
	ReasonNotFound   = tgfiles.ReasonNotFound
	ReasonNotAdmin   = tgfiles.ReasonNotAdmin
	ReasonCannotPost = tgfiles.ReasonCannotPost
	ReasonPrivate    = tgfiles.ReasonPrivate
)

// ErrTooLarge is returned by Download for a file over the limit.
var ErrTooLarge = tgfiles.ErrTooLarge

// New builds a client; see kit/tgfiles.
var New = tgfiles.New
