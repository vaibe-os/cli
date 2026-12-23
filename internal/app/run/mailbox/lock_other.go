//go:build !linux && !darwin

package mailbox

func lockJournal(string, string) (func(), error) { return nil, invalid }
