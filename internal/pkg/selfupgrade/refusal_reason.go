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

// backupReason says, in words, why the pre-upgrade backup was not taken, and
// what to do about it when the fix is on the host. err is nil for a backup
// that finished but wrote nothing.
func backupReason(err error) string {
	var dump *PgDumpError
	var unreadable *UnreadableBackupError
	switch {
	case err == nil:
		return "The database backup finished but wrote an empty file, so the upgrade was not started."
	case errors.Is(err, ErrNoPgDump):
		return "The database backup could not be taken because pg_dump is not installed on this host, so the upgrade was not started. " +
			"Install the PostgreSQL client tools, at the database server's major version or newer, then ask for the upgrade again."
	case errors.Is(err, ErrNoPgRestore):
		return "The database backup could not be checked because pg_restore is not installed on this host, so the upgrade was not started. " +
			"Install the PostgreSQL client tools, at the database server's major version or newer, then ask for the upgrade again."
	case errors.Is(err, ErrNoPsql):
		return "The upgrade was not started because psql is not installed on this host, and it is what puts the backup back if the new release fails. " +
			"Install the PostgreSQL client tools, at the database server's major version or newer, then ask for the upgrade again."
	case errors.As(err, &unreadable):
		return "The database backup was written but could not be read back in full, so it was not kept and the upgrade was not started. " +
			"Check that the disk holding the backups has room for a copy of the database, then ask for the upgrade again."
	case errors.As(err, &dump):
		if versions, ok := versionMismatch(dump.Output); ok {
			return fmt.Sprintf("The database backup could not be taken because pg_dump on this host is older than the database server (%s), so the upgrade was not started. "+
				"Install the PostgreSQL client tools at the server's major version or newer, then ask for the upgrade again.", versions)
		}
		return "The database backup did not complete, so the upgrade was not started. pg_dump said: " + sentence(pgDumpSaid(dump))
	default:
		return "The database backup did not complete, so the upgrade was not started: " + sentence(err.Error())
	}
}

// maxPgDumpSaid bounds how much of pg_dump's output the page repeats; the
// journal and Cause keep all of it.
const maxPgDumpSaid = 400

// pgDumpSaid is pg_dump's output on one line, without its "pg_dump:" and
// "error:" prefixes, or its exit status when it printed nothing.
func pgDumpSaid(e *PgDumpError) string {
	var parts []string
	for line := range strings.Lines(e.Output) {
		line = strings.TrimSpace(line)
		line = strings.TrimPrefix(line, "pg_dump:")
		line = strings.TrimSpace(line)
		line = strings.TrimPrefix(line, "error:")
		if line = strings.TrimSpace(line); line != "" {
			parts = append(parts, line)
		}
	}
	said := strings.Join(parts, "; ")
	if said == "" {
		said = "it stopped with " + e.Err.Error()
	}
	if len(said) > maxPgDumpSaid {
		cut := maxPgDumpSaid
		for cut > 0 && !utf8.RuneStart(said[cut]) {
			cut--
		}
		said = said[:cut] + "…"
	}
	return said
}

// versionMismatch finds pg_dump refusing a newer server, and the two versions
// it names: "server version: 17.2; pg_dump version: 16.6".
func versionMismatch(output string) (string, bool) {
	if !strings.Contains(output, "server version mismatch") {
		return "", false
	}
	for line := range strings.Lines(output) {
		if _, versions, ok := strings.Cut(line, "server version:"); ok {
			return "server version:" + strings.TrimRight(versions, "\r\n"), true
		}
	}
	return "versions differ", true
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
