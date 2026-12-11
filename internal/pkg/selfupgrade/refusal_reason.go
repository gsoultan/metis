package selfupgrade

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// unverifiedReason says, in words, why the release asked for was not installed.
func unverifiedReason(tag string, err error) string {
	if errors.Is(err, ErrNotVerified) {
		return fmt.Sprintf("%s was downloaded, but its signature could not be checked, so it was not installed.", tag)
	}
	return fmt.Sprintf("%s could not be downloaded from its release page, so it was not installed. Try again later.", tag)
}

// unverifiedRollbackReason says, in words, why the release running now, which
// an upgrade downloads first so it can go back to it, stopped the upgrade.
func unverifiedRollbackReason(running, target string, err error) string {
	why := "could not be downloaded from its release page"
	if errors.Is(err, ErrNotVerified) {
		why = "was downloaded, but its signature could not be checked"
	}
	return fmt.Sprintf("Before upgrading, the release running now, %s, is downloaded and checked, so the server can go back to it if %s does not come up. %s %s, so the upgrade was not started.",
		running, target, running, why)
}

// sentence makes an error message that is already in words read as a
// sentence: a capital first letter and a full stop.
func sentence(message string) string {
	message = strings.TrimSpace(message)
	if message == "" {
		return message
	}
	first, size := utf8.DecodeRuneInString(message)
	if !startsWithTag(message) {
		message = string(unicode.ToUpper(first)) + message[size:]
	}
	if !strings.HasSuffix(message, ".") {
		message += "."
	}
	return message
}

// startsWithTag is whether message opens with a release tag such as v0.3.0,
// which keeps its lower-case v.
func startsWithTag(message string) bool {
	return len(message) > 1 && message[0] == 'v' && message[1] >= '0' && message[1] <= '9'
}
