package texts

// ReasonKey is the message saying why a channel is out of reach.
func ReasonKey(reason string) string {
	switch reason {
	case "removed", "not_admin", "no_post_right", "no_edit_right", "no_delete_right":
		return "reason." + reason
	}
	return "reason.other"
}

// FixKey is the message saying what to do about a lost channel.
func FixKey(reason string) string {
	if reason == "removed" {
		return "fix.removed"
	}
	return "fix.rights"
}
